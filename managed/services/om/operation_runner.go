// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package om

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// Default poll cadence and lease TTL; the TTL comfortably exceeds the interval so a sole leader
// renewing each tick keeps its epoch.
const (
	defaultRunnerInterval = 2 * time.Second
	defaultRunnerLeaseTTL = 30 * time.Second
)

// agentReconnectGrace is how long a check waits for a pmm-agent that is not connected, which spans its restart.
const agentReconnectGrace = time.Minute

// reasonOperationTimedOut is the error code a checking or running operation carries when it is failed
// for outliving its kind's deadline.
const reasonOperationTimedOut = "operation_timed_out"

// Runner renews the leader lease each tick and drives every checking and running operation one phase,
// letting the version and epoch fences, not the loop, keep a deposed leader from acting.
type Runner struct {
	db        *reform.DB
	l         *logrus.Entry
	registry  *OperationRegistry
	checks    CheckProvider
	executors StepExecutorProvider
	scans     ScanRequester
	effects   OperationEffects
	verifier  VerifyProvider
	ha        haChecker
	who       string
	interval  time.Duration
	leaseTTL  time.Duration
	// agents returns by node whether its pmm-agent is connected, and agentsGone since when, by check subject, a checking
	// operation that waits for a scan lacks one.
	agents     func() (map[string]bool, error)
	agentsGone map[string]map[string]time.Time
	// waits returns what an operation waits for, which a check that runs out of time is failed with; nil leaves it out.
	waits func(ctx context.Context, op *models.OmOperation) operationWait
}

// NewRunner builds a Runner that drives operations on a default two-second tick under a thirty-second
// lease; WithLeader and WithTiming adjust the leadership gate and the cadence.
func NewRunner(
	db *reform.DB, l *logrus.Entry, registry *OperationRegistry,
	checks CheckProvider, executors StepExecutorProvider, scans ScanRequester, effects OperationEffects,
) *Runner {
	return &Runner{
		db:        db,
		l:         l,
		registry:  registry,
		checks:    checks,
		executors: executors,
		scans:     scans,
		effects:   effects,
		who:       defaultLeaseHolder(),
		interval:  defaultRunnerInterval,
		leaseTTL:  defaultRunnerLeaseTTL,

		agentsGone: make(map[string]map[string]time.Time),
	}
}

// WithAgents lets the Runner end the check of a kind with AgentNodes that waits for a pmm-agent that is not connected.
func (r *Runner) WithAgents(agents func() (map[string]bool, error)) *Runner {
	r.agents = agents
	return r
}

// WithWaits lets the Runner record what a check that ran out of time waited for.
func (r *Runner) WithWaits(waits func(ctx context.Context, op *models.OmOperation) operationWait) *Runner {
	r.waits = waits
	return r
}

// WithLeader gates ticks on an HA leadership check and names this driver as the lease holder; without
// one the Runner treats itself as the leader and the DB epoch fence remains the only guard.
func (r *Runner) WithLeader(ha haChecker, who string) *Runner {
	r.ha = ha
	if who != "" {
		r.who = who
	}
	return r
}

// WithVerifier attaches the gate that confirms a kind's out-of-band prerequisite before it awaits
// confirmation; without one a kind that declares RequiresVerify cannot leave checking.
func (r *Runner) WithVerifier(verifier VerifyProvider) *Runner {
	r.verifier = verifier
	return r
}

// WithTiming sets the poll interval and the leader-lease TTL; the TTL must comfortably exceed the
// interval so a sole leader renewing each tick keeps its epoch.
func (r *Runner) WithTiming(interval, leaseTTL time.Duration) *Runner {
	r.interval = interval
	r.leaseTTL = leaseTTL
	return r
}

// Run drives operations on the configured interval until the context is cancelled.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Tick(ctx)
		}
	}
}

// Tick renews the lease and advances every checking and running operation once; it is exported so a
// test can drive one pass deterministically without the ticker.
func (r *Runner) Tick(ctx context.Context) {
	if r.ha != nil && !r.ha.IsLeader() {
		clear(r.agentsGone)
		return
	}
	epoch, err := r.renewLease(ctx)
	if err != nil {
		clear(r.agentsGone)
		r.l.WithError(err).Warn("failed to renew leader lease")
		return
	}
	r.failExpired(ctx, epoch)
	r.cancelUnconfirmed(ctx)
	r.driveChecking(ctx)
	r.driveRunning(ctx, epoch)
	r.driveCancelling(ctx, epoch)
	r.abandonFailed(ctx)
}

// abandonFailed ends the failed operations of the kinds that ask for it, releasing their locks and clearing the attention
// they raised.
func (r *Runner) abandonFailed(ctx context.Context) {
	names := r.registry.abandonedOnFailure()
	if len(names) == 0 {
		return
	}
	rows, err := r.db.WithContext(ctx).SelectAllFrom(models.OmOperationTable,
		"WHERE status = 'failed' AND kind = ANY($1) ORDER BY created_at", pq.Array(names))
	if err != nil {
		r.l.WithError(err).Warn("failed to list failed operations to end")
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		op := row.(*models.OmOperation) //nolint:forcetypeassert
		kind, _ := r.registry.Kind(op.Kind)
		_, err = abandonOperation(ctx, r.db, op, op.Version, kind)
		if err != nil {
			r.l.WithField("operation_id", op.ID).WithError(err).Warn("failed to end a failed operation")
		}
	}
}

// failExpired fails every checking or running operation past its deadline, so a kind's deadline is
// enforced and a stuck operation reaches a terminal state instead of checking or running forever.
func (r *Runner) failExpired(ctx context.Context, epoch int64) {
	rows, err := r.db.WithContext(ctx).SelectAllFrom(models.OmOperationTable,
		"WHERE status IN ('checking', 'running') AND deadline_at IS NOT NULL AND deadline_at < now() ORDER BY created_at")
	if err != nil {
		r.l.WithError(err).Warn("failed to list operations past their deadline")
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		op := row.(*models.OmOperation) //nolint:forcetypeassert
		timeoutErr := r.failOneExpired(ctx, op, epoch)
		if timeoutErr != nil {
			r.l.WithField("operation_id", op.ID).WithError(timeoutErr).Warn("failed to time out an operation past its deadline")
		}
	}
}

// cancelUnconfirmed cancels, for each kind with an approval window, an operation that waited for confirmation past
// it or failed in checking that long ago, running the kind's terminal hook so what it held for the confirmation goes.
func (r *Runner) cancelUnconfirmed(ctx context.Context) {
	for _, kind := range r.registry.withApprovalWindow() {
		rows, err := r.db.WithContext(ctx).SelectAllFrom(models.OmOperationTable,
			"WHERE kind = $1 AND ((status = 'awaiting_confirmation' AND deadline_at < now()) OR "+
				"(status = 'failed' AND finished_at < now() - make_interval(secs => $2) AND "+
				"NOT EXISTS (SELECT 1 FROM om_locks WHERE om_locks.operation_id = om_operations.id))) ORDER BY created_at",
			kind.Kind, kind.ApprovalWindow.Seconds())
		if err != nil {
			r.l.WithError(err).Warn("failed to list operations past their approval window")
			return
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				return
			}
			op := row.(*models.OmOperation) //nolint:forcetypeassert
			_, err = cancelOperation(ctx, r.db, op, op.Version, approvalExpiredBy, kind)
			if err != nil {
				r.l.WithField("operation_id", op.ID).WithError(err).Warn("failed to cancel an operation past its approval window")
			}
		}
	}
}

// failOneExpired times out one operation: a checking operation fails like a blocking rule, and a
// running operation fails like a failed step, keeping its locks and raising attention on its cluster.
func (r *Runner) failOneExpired(ctx context.Context, op *models.OmOperation, epoch int64) error {
	switch op.Status {
	case models.OmOperationChecking:
		block := RuleResult{Reason: reasonOperationTimedOut}
		if r.waits != nil {
			block.Wait = new(r.waits(ctx, op))
		}
		_, err := failChecking(ctx, r.db, op, block)
		return err
	case models.OmOperationRunning:
		return r.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			if op.ClusterID != nil {
				kind, _ := r.registry.Kind(op.Kind)
				return failRunningOperation(tx, op, kind, reasonOperationTimedOut, epoch)
			}
			_, err := tx.Exec(
				"UPDATE om_operations SET status = 'failed', error_code = $1, version = version + 1 "+
					"WHERE id = $2 AND status = 'running' AND EXISTS (SELECT 1 FROM om_leader_lease WHERE epoch = $3)",
				reasonOperationTimedOut, op.ID, epoch)
			return err
		})
	default:
		return nil
	}
}

// renewLease takes or renews the leader lease and returns the current epoch.
func (r *Runner) renewLease(ctx context.Context) (int64, error) {
	var epoch int64
	err := r.db.WithContext(ctx).QueryRow(
		"SELECT om_acquire_leader_lease($1, make_interval(secs => $2))", r.who, r.leaseTTL.Seconds()).Scan(&epoch)
	if err != nil {
		return 0, fmt.Errorf("failed to acquire leader lease: %w", err)
	}
	return epoch, nil
}

// driveChecking advances every checking or verify_pending operation one phase, logging and skipping anything it cannot.
func (r *Runner) driveChecking(ctx context.Context) {
	for _, status := range []models.OmOperationStatus{models.OmOperationChecking, models.OmOperationVerifyPending} {
		ops, err := r.operationsIn(ctx, status)
		if err != nil {
			r.l.WithError(err).Warn("failed to list checking operations")
			return
		}
		for _, op := range ops {
			if ctx.Err() != nil {
				return
			}
			r.driveOneChecking(ctx, op)
		}
		if status == models.OmOperationChecking {
			maps.DeleteFunc(r.agentsGone, func(id string, _ map[string]time.Time) bool {
				return !slices.ContainsFunc(ops, func(op *models.OmOperation) bool { return op.ID == id })
			})
		}
	}
}

// endUnreachable fails a check that waits for a scan of hosts whose pmm-agent stayed away for the grace period, and
// reports whether it did.
func (r *Runner) endUnreachable(ctx context.Context, op *models.OmOperation, kind OperationKind) (bool, error) {
	if r.agents == nil || kind.AgentNodes == nil {
		return false, nil
	}
	connected, err := r.agents()
	if err != nil {
		return false, err
	}
	nodes, now := kind.AgentNodes(op), time.Now()
	since := make(map[string]time.Time, len(nodes))
	var gone []string
	for subject, node := range nodes {
		if connected[node] {
			continue
		}
		from, waiting := r.agentsGone[op.ID][subject]
		if !waiting {
			from = now
		}
		since[subject] = from
		if now.Sub(from) >= agentReconnectGrace {
			gone = append(gone, subject)
		}
	}
	r.agentsGone[op.ID] = since
	if len(gone) == 0 {
		return false, nil
	}
	reason, path := pbmReasonNoAgentConnected, ""
	if len(gone) < len(nodes) {
		reason, path = hostStepRefusalTargetUnavailable, slices.Min(gone)
	}
	_, err = failChecking(ctx, r.db, op, RuleResult{Reason: reason, Path: path})
	return err == nil, err
}

// driveOneChecking resolves an operation's kind and check inputs and runs its checking phase.
func (r *Runner) driveOneChecking(ctx context.Context, op *models.OmOperation) {
	log := r.l.WithField("operation_id", op.ID)
	waits := false
	defer func() {
		if !waits {
			delete(r.agentsGone, op.ID)
		}
	}()
	kind, ok := r.registry.Kind(op.Kind)
	if !ok {
		log.Warnf("operation kind '%s' is not registered; skipping", op.Kind)
		return
	}
	checkSet, facts, ages, subjectFacts, err := r.checks.CheckInputs(ctx, op, kind)
	if err != nil {
		log.WithError(err).Warn("failed to gather check inputs")
		return
	}
	outcome, err := driveChecking(ctx, r.db, op, kind, checkSet, facts, ages, subjectFacts, r.scans, r.checks, r.verifier)
	if err != nil {
		log.WithError(err).Warn("failed to drive checking operation")
		return
	}
	if outcome == CheckRescanRequested {
		ended, err := r.endUnreachable(ctx, op, kind)
		if err != nil {
			log.WithError(err).Warn("failed to end a check that waits for a pmm-agent")
			return
		}
		waits = !ended
		if ended {
			outcome = CheckFailed
		}
	}
	log.WithField("outcome", string(outcome)).Debug("drove checking operation")
}

// leaderEpochKey is the context key of the epoch the Runner leads in.
type leaderEpochKey struct{}

// withLeaderEpoch tells a step's executor the epoch the Runner leads in, which is later than the step's after a takeover.
func withLeaderEpoch(ctx context.Context, epoch int64) context.Context {
	return context.WithValue(ctx, leaderEpochKey{}, epoch)
}

// leaderEpochOf returns the epoch the Runner leads in, and whether there is one.
func leaderEpochOf(ctx context.Context) (int64, bool) {
	epoch, ok := ctx.Value(leaderEpochKey{}).(int64)
	return epoch, ok
}

// driveRunning advances every running operation, dispatching its steps in order until one blocks.
func (r *Runner) driveRunning(ctx context.Context, epoch int64) {
	ops, err := r.operationsIn(ctx, models.OmOperationRunning)
	if err != nil {
		r.l.WithError(err).Warn("failed to list running operations")
		return
	}
	for _, op := range ops {
		if ctx.Err() != nil {
			return
		}
		r.driveOneRunning(ctx, op, epoch)
	}
}

// driveOneRunning dispatches a running operation's steps one tick at a time until the operation
// finishes, a step fails, the fence trips, or the per-tick step budget is spent.
func (r *Runner) driveOneRunning(ctx context.Context, op *models.OmOperation, epoch int64) {
	log := r.l.WithField("operation_id", op.ID)
	kind, ok := r.registry.Kind(op.Kind)
	if !ok {
		log.Warnf("operation kind '%s' is not registered; skipping", op.Kind)
		return
	}
	executor, err := r.executors.Executor(op, kind)
	if err != nil {
		log.WithError(err).Warn("failed to resolve step executor")
		return
	}
	ctx = withLeaderEpoch(ctx, epoch)
	budget := len(kind.Steps(op)) + 1
	for range budget {
		if ctx.Err() != nil {
			return
		}
		outcome, err := driveRunning(ctx, r.db, op.ID, kind, executor, epoch)
		if err != nil {
			log.WithError(err).Warn("failed to drive running operation")
			return
		}
		if outcome != RunStepSucceeded {
			if outcome == RunOperationSucceeded && kind.AfterSucceeded != nil && r.effects != nil {
				kind.AfterSucceeded(ctx, op, r.effects)
			}
			log.WithField("outcome", string(outcome)).Debug("paused running operation")
			return
		}
	}
}

// driveCancelling finalises every cancelling operation, so a cancel of a running operation reaches a
// terminal state rather than stalling in cancelling.
func (r *Runner) driveCancelling(ctx context.Context, epoch int64) {
	ops, err := r.operationsIn(ctx, models.OmOperationCancelling)
	if err != nil {
		r.l.WithError(err).Warn("failed to list cancelling operations")
		return
	}
	for _, op := range ops {
		if ctx.Err() != nil {
			return
		}
		r.driveOneCancelling(ctx, op, epoch)
	}
}

// driveOneCancelling resolves an operation's kind and finalises its cancellation.
func (r *Runner) driveOneCancelling(ctx context.Context, op *models.OmOperation, epoch int64) {
	log := r.l.WithField("operation_id", op.ID)
	kind, ok := r.registry.Kind(op.Kind)
	if !ok {
		log.Warnf("operation kind '%s' is not registered; skipping", op.Kind)
		return
	}
	err := r.reprobeInFlightSteps(ctx, op, kind, epoch)
	if err != nil {
		log.WithError(err).Warn("failed to re-probe a cancelling operation's steps")
		return
	}
	outcome, err := driveCancelling(ctx, r.db, op, kind)
	if err != nil {
		log.WithError(err).Warn("failed to drive cancelling operation")
		return
	}
	log.WithField("outcome", string(outcome)).Debug("drove cancelling operation")
}

// reprobeInFlightSteps re-probes an operation's in-flight steps so a step left dispatching after an
// executor error resolves instead of pinning a cancellation open forever; it dispatches no new steps.
func (r *Runner) reprobeInFlightSteps(ctx context.Context, op *models.OmOperation, kind OperationKind, epoch int64) error {
	executor, err := r.executors.Executor(op, kind)
	if err != nil {
		return err
	}
	_, steps, err := getOperation(r.db.Querier, op.ID)
	if err != nil {
		return err
	}
	ctx = withLeaderEpoch(ctx, epoch)
	pending := nonTerminalStepByPlan(steps)
	for _, plan := range kind.Steps(op) {
		step, ok := pending[plan.stepKey()]
		if !ok {
			continue
		}
		_, err := reprobeStep(ctx, r.db, op, plan, step, executor, kind, epoch)
		if err != nil {
			return err
		}
	}
	return nil
}

// operationsIn returns the operations currently in a status, oldest first so an older operation is
// driven before a newer one.
func (r *Runner) operationsIn(ctx context.Context, status models.OmOperationStatus) ([]*models.OmOperation, error) {
	rows, err := r.db.WithContext(ctx).SelectAllFrom(models.OmOperationTable, "WHERE status = $1 ORDER BY created_at", string(status))
	if err != nil {
		return nil, fmt.Errorf("failed to select operations: %w", err)
	}
	operations := make([]*models.OmOperation, len(rows))
	for i, row := range rows {
		operations[i] = row.(*models.OmOperation) //nolint:forcetypeassert
	}
	return operations, nil
}

// defaultLeaseHolder names this process in the leader lease, falling back when the host is unknown.
func defaultLeaseHolder() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "pmm-managed"
	}
	return host
}

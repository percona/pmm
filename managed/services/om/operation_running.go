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
	"strconv"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// StepPlan is one planned dispatch in a kind's catalogue; the real catalogue and on-host execution
// are E0-T3, and a fake executor stands in for tests.
type StepPlan struct {
	Phase      string
	Step       string
	TargetKind models.OmStepTargetKind
	TargetID   string
}

// idempotencyKey is the canonical encoding of (operation, target_kind, target_id, phase, step,
// attempt) that keys a dispatch; a recovery re-sends the same key rather than opening attempt+1.
func (p StepPlan) idempotencyKey(operationID string, attempt int32) string {
	return strings.Join([]string{operationID, string(p.TargetKind), p.TargetID, p.Phase, p.Step, strconv.Itoa(int(attempt))}, "/")
}

// StepKey identifies a step by its target and position, so per-target steps that share a phase and
// name - a teardown's stop, remove and forget on each member - are tracked as distinct dispatches.
type StepKey struct {
	TargetKind models.OmStepTargetKind
	TargetID   string
	Phase      string
	Step       string
}

// stepKey is the key for a planned dispatch.
func (p StepPlan) stepKey() StepKey {
	return StepKey{TargetKind: p.TargetKind, TargetID: p.TargetID, Phase: p.Phase, Step: p.Step}
}

// recordedStepKey is the key for an already-recorded step.
func recordedStepKey(s *models.OmOperationStep) StepKey {
	return StepKey{TargetKind: s.TargetKind, TargetID: s.TargetID, Phase: s.Phase, Step: s.Step}
}

// StepExecutor runs a planned step and returns its typed result; E0-T3 provides the real one.
type StepExecutor interface {
	Run(ctx context.Context, plan StepPlan, idempotencyKey string) (StepResultKind, []byte, error)
}

// RunOutcome is how one running-phase tick ended.
type RunOutcome string

// Running-phase outcomes.
const (
	RunStepSucceeded       RunOutcome = "step_succeeded"
	RunStepPending         RunOutcome = "step_pending"
	RunStepFailed          RunOutcome = "step_failed"
	RunFenced              RunOutcome = "fenced"
	RunOperationSucceeded  RunOutcome = "operation_succeeded"
	RunOperationCancelled  RunOutcome = "operation_cancelled"
	RunCancelDeferred      RunOutcome = "cancel_deferred"
	RunOperationRolledBack RunOutcome = "operation_rolled_back"
)

// driveRunning advances a running operation by one tick: it dispatches the next step whose newest attempt has
// not succeeded through the fence and records its result, or finalises the operation when every step is done.
func driveRunning(ctx context.Context, db *reform.DB, operationID string, kind OperationKind, executor StepExecutor, cachedEpoch int64) (RunOutcome, error) {
	op, steps, err := getOperation(db.Querier, operationID)
	if err != nil {
		return "", err
	}
	plans := kind.Steps(op)
	err = ensureDistinctStepKeys(kind.Kind, plans)
	if err != nil {
		return "", err
	}
	latest := latestSteps(steps)
	for _, plan := range plans {
		step := latest[plan.stepKey()]
		var outcome RunOutcome
		switch {
		case step == nil || step.Status == models.OmStepFailed:
			outcome, err = driveStep(ctx, db, op, plan, steps, executor, kind, cachedEpoch)
		case step.Status == models.OmStepSucceeded:
			continue
		case step.Status == models.OmStepPlanned:
			outcome, err = dispatchPlannedStep(ctx, db, op, plan, step, steps, executor, kind, cachedEpoch)
		default:
			outcome, err = reprobeStep(ctx, db, op, plan, step, executor, kind, cachedEpoch)
		}
		if err != nil {
			return "", err
		}
		return outcome, nil
	}
	err = finalizeSucceeded(ctx, db, op, kind)
	if err != nil {
		return "", err
	}
	return RunOperationSucceeded, nil
}

// ensureDistinctStepKeys rejects a catalogue whose plans collide on a step key: a collision would let
// one target's success mark another target's identically named step done, the multi-target skip bug.
func ensureDistinctStepKeys(kindName string, plans []StepPlan) error {
	seen := make(map[StepKey]bool, len(plans))
	for _, plan := range plans {
		key := plan.stepKey()
		if seen[key] {
			return fmt.Errorf("operation kind '%s' planned a duplicate step %s/%s for target %s/%s",
				kindName, plan.Phase, plan.Step, plan.TargetKind, plan.TargetID)
		}
		seen[key] = true
	}
	return nil
}

// latestSteps indexes each step key's newest attempt, the one that says whether the step is done.
func latestSteps(steps []*models.OmOperationStep) map[StepKey]*models.OmOperationStep {
	latest := make(map[StepKey]*models.OmOperationStep, len(steps))
	for _, s := range steps {
		key := recordedStepKey(s)
		current, ok := latest[key]
		if !ok || s.Attempt > current.Attempt {
			latest[key] = s
		}
	}
	return latest
}

// nextAttempt returns one past the highest attempt recorded for a plan's step key, so a resumed run
// re-dispatches a failed step under a fresh idempotency key instead of colliding with the old one.
func nextAttempt(steps []*models.OmOperationStep, key StepKey) int32 {
	var highest int32
	for _, s := range steps {
		if recordedStepKey(s) == key && s.Attempt > highest {
			highest = s.Attempt
		}
	}
	return highest + 1
}

// nonTerminalStepByPlan indexes the in-flight steps (dispatched, running or unknown) by their step
// key, so the driver re-probes an already-dispatched step rather than opening a second one.
func nonTerminalStepByPlan(steps []*models.OmOperationStep) map[StepKey]*models.OmOperationStep {
	pending := make(map[StepKey]*models.OmOperationStep)
	for _, s := range steps {
		if s.Status == models.OmStepSucceeded || s.Status == models.OmStepFailed || s.Status == models.OmStepPlanned {
			continue
		}
		pending[recordedStepKey(s)] = s
	}
	return pending
}

// reprobeStep re-runs an in-flight step under its own idempotency key unless a newer leader stamped it, leaving an
// inconclusive result pending, succeeding on Ok and failing the run on a failure.
func reprobeStep(
	ctx context.Context,
	db *reform.DB,
	op *models.OmOperation,
	plan StepPlan,
	step *models.OmOperationStep,
	executor StepExecutor,
	kind OperationKind,
	cachedEpoch int64,
) (RunOutcome, error) {
	if step.Epoch > cachedEpoch {
		return RunFenced, nil
	}
	result, resultJSON, err := executor.Run(ctx, plan, step.IdempotencyKey)
	if err != nil {
		return "", err
	}
	if mapStepResult(result) == models.OmStepUnknown {
		// Persist the run reference the executor recorded so the next probe reaches it; an already
		// unknown step rewrites it in place, since a re-probe can advance to a new dispatch.
		err = db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			if step.Status == models.OmStepUnknown {
				return updateUnknownStepResult(tx.Querier, step.ID, resultJSON)
			}
			_, e := recordStepResult(tx.Querier, step.ID, step.Status, result, resultJSON)
			return e
		})
		if err != nil {
			return "", err
		}
		return RunStepPending, nil
	}
	moved := false
	err = db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var resolveErr error
		if step.Status == models.OmStepUnknown {
			moved, resolveErr = resolveUnknownStep(tx.Querier, step.ID, mapStepResult(result) == models.OmStepSucceeded, resultJSON)
		} else {
			moved, resolveErr = recordStepResult(tx.Querier, step.ID, step.Status, result, resultJSON)
		}
		if resolveErr != nil {
			return resolveErr
		}
		if moved && mapStepResult(result) == models.OmStepFailed && result != StepResultRolledBack {
			return failRunningOperation(tx, op, kind, string(result), cachedEpoch)
		}
		if moved && result == StepResultRolledBack {
			return rollBackRunningOperation(tx, op, kind)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !moved {
		return RunStepPending, nil
	}
	if mapStepResult(result) == models.OmStepSucceeded {
		return RunStepSucceeded, nil
	}
	if result == StepResultRolledBack {
		return RunOperationRolledBack, nil
	}
	return RunStepFailed, nil
}

// driveStep dispatches one step under the fence, runs it through the executor outside the transaction
// (a PL/pgSQL commit cannot self-commit before the executor call), and records the mapped result.
func driveStep(
	ctx context.Context, db *reform.DB, op *models.OmOperation, plan StepPlan,
	steps []*models.OmOperationStep, executor StepExecutor, kind OperationKind, cachedEpoch int64,
) (RunOutcome, error) {
	attempt := nextAttempt(steps, plan.stepKey())
	key := plan.idempotencyKey(op.ID, attempt)
	step := &models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: attempt, IdempotencyKey: key, Status: models.OmStepDispatching,
	}
	dispatched := false
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		ok, err := fencedDispatch(tx, op.ID, op.Version, cachedEpoch, step)
		dispatched = ok
		return err
	})
	if err != nil {
		return "", err
	}
	if !dispatched {
		return RunFenced, nil
	}
	return runDispatchedStep(ctx, db, op, plan, step.ID, key, executor, kind, cachedEpoch)
}

// dispatchPlannedStep dispatches a reopened step's planned attempt through the fence, or a new attempt when the
// planned one carries an earlier leader's epoch, which the run contract refuses.
func dispatchPlannedStep(
	ctx context.Context, db *reform.DB, op *models.OmOperation, plan StepPlan, step *models.OmOperationStep,
	steps []*models.OmOperationStep, executor StepExecutor, kind OperationKind, cachedEpoch int64,
) (RunOutcome, error) {
	if step.Epoch != cachedEpoch {
		return driveStep(ctx, db, op, plan, steps, executor, kind, cachedEpoch)
	}
	dispatched := false
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		ok, err := fencedDispatchPlanned(tx, op.ID, op.Version, cachedEpoch, step.ID)
		dispatched = ok
		return err
	})
	if err != nil {
		return "", err
	}
	if !dispatched {
		return RunFenced, nil
	}
	return runDispatchedStep(ctx, db, op, plan, step.ID, step.IdempotencyKey, executor, kind, cachedEpoch)
}

// runDispatchedStep runs a dispatching step through the executor outside the transaction and records the mapped
// result, failing or rolling back the operation when the step does.
func runDispatchedStep(
	ctx context.Context, db *reform.DB, op *models.OmOperation, plan StepPlan, stepID, key string,
	executor StepExecutor, kind OperationKind, cachedEpoch int64,
) (RunOutcome, error) {
	result, resultJSON, err := executor.Run(ctx, plan, key)
	if err != nil {
		return "", err
	}
	switch mapStepResult(result) {
	case models.OmStepSucceeded:
		_, err = recordStepResult(db.Querier, stepID, models.OmStepDispatching, result, resultJSON)
		if err != nil {
			return "", err
		}
		return RunStepSucceeded, nil
	case models.OmStepUnknown:
		_, err = recordStepResult(db.Querier, stepID, models.OmStepDispatching, result, resultJSON)
		if err != nil {
			return "", err
		}
		return RunStepPending, nil
	default:
		if result == StepResultRolledBack {
			err = db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
				_, e := recordStepResult(tx.Querier, stepID, models.OmStepDispatching, result, resultJSON)
				if e != nil {
					return e
				}
				return rollBackRunningOperation(tx, op, kind)
			})
			if err != nil {
				return "", err
			}
			return RunOperationRolledBack, nil
		}
		return failStep(ctx, db, op, kind, stepID, result, resultJSON, cachedEpoch)
	}
}

// failStep records a step's non-success result and fails its operation in one transaction, so a step
// failure can never leave the operation running with the step already recorded failed.
func failStep(
	ctx context.Context, db *reform.DB, op *models.OmOperation, kind OperationKind,
	stepID string, result StepResultKind, resultJSON []byte, epoch int64,
) (RunOutcome, error) {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := recordStepResult(tx.Querier, stepID, models.OmStepDispatching, result, resultJSON)
		if err != nil {
			return err
		}
		return failRunningOperation(tx, op, kind, string(result), epoch)
	})
	if err != nil {
		return "", fmt.Errorf("failed to fail step: %w", err)
	}
	return RunStepFailed, nil
}

// finalizeTerminal applies the cleanup every terminal outcome shares: it releases the operation's
// locks, deletes its administrator secret and stamps finished_at, in the caller's transaction.
func finalizeTerminal(q *reform.Querier, operationID string) error {
	err := releaseLocks(q, operationID)
	if err != nil {
		return err
	}
	err = deleteAdministratorSecret(q, operationID)
	if err != nil {
		return err
	}
	_, err = q.Exec("UPDATE om_operations SET finished_at = now() WHERE id = $1", operationID)
	if err != nil {
		return fmt.Errorf("failed to stamp finished_at: %w", err)
	}
	return nil
}

// finalizeSucceeded moves a running operation to succeeded, runs its onSucceeded hook and applies the
// shared terminal cleanup, all in one transaction.
func finalizeSucceeded(ctx context.Context, db *reform.DB, op *models.OmOperation, kind OperationKind) error {
	return db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		moved, err := advanceStatus(tx.Querier, op.ID, models.OmOperationRunning, models.OmOperationSucceeded, op.Version)
		if err != nil {
			return err
		}
		if !moved {
			return nil
		}
		if kind.OnSucceeded != nil {
			err = kind.OnSucceeded(tx, op)
			if err != nil {
				return err
			}
		}
		return finalizeTerminal(tx.Querier, op.ID)
	})
}

// driveCancelling finalises a cancelling operation once no step is still in flight, moving it to
// cancelled through the shared terminal cleanup so locks are never released under a running step.
func driveCancelling(ctx context.Context, db *reform.DB, op *models.OmOperation, kind OperationKind) (RunOutcome, error) {
	deferred := false
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var inflight int
		err := tx.QueryRow(
			"SELECT count(*) FROM om_operation_steps WHERE operation_id = $1 AND status NOT IN ('succeeded', 'failed', 'planned')",
			op.ID).Scan(&inflight)
		if err != nil {
			return err
		}
		if inflight > 0 {
			deferred = true
			return nil
		}
		moved, err := advanceStatus(tx.Querier, op.ID, models.OmOperationCancelling, models.OmOperationCancelled, op.Version)
		if err != nil {
			return err
		}
		if !moved {
			return nil
		}
		err = finalizeTerminal(tx.Querier, op.ID)
		if err != nil {
			return err
		}
		if kind.OnTerminal != nil {
			return kind.OnTerminal(tx, op)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("failed to finalize cancelling operation: %w", err)
	}
	if deferred {
		return RunCancelDeferred, nil
	}
	return RunOperationCancelled, nil
}

// rollBackRunningOperation moves a running operation to rolled_back with the shared terminal cleanup
// and onTerminal in the caller's transaction, so the step record and the transition commit together.
func rollBackRunningOperation(tx *reform.TX, op *models.OmOperation, kind OperationKind) error {
	res, err := tx.Exec(
		"UPDATE om_operations SET status = 'rolled_back', version = version + 1 WHERE id = $1 AND status = 'running'",
		op.ID)
	if err != nil {
		return err
	}
	moved, err := res.RowsAffected()
	if err != nil || moved == 0 {
		return err
	}
	err = finalizeTerminal(tx.Querier, op.ID)
	if err != nil {
		return err
	}
	if kind.OnTerminal != nil {
		return kind.OnTerminal(tx, op)
	}
	return nil
}

// failRunningOperation moves a running operation to failed, raises operation_failed on its cluster and runs onFailed,
// so the step's failure both stops the run and surfaces to the shared attention gate.
func failRunningOperation(tx *reform.TX, op *models.OmOperation, kind OperationKind, reason string, epoch int64) error {
	res, err := tx.Exec(
		"UPDATE om_operations SET status = 'failed', error_code = $1, version = version + 1 "+
			"WHERE id = $2 AND status = 'running' AND EXISTS (SELECT 1 FROM om_leader_lease WHERE epoch = $3)",
		reason, op.ID, epoch)
	if err != nil {
		return err
	}
	moved, err := res.RowsAffected()
	if err != nil || moved == 0 {
		return err
	}
	var raised bool
	err = tx.QueryRow(
		"SELECT om_attention_upsert($1::uuid, 'operation_failed', 'cluster', $1::uuid, '', '{}'::jsonb, '{}'::jsonb, now())",
		*op.ClusterID).Scan(&raised)
	if err != nil || kind.OnFailed == nil {
		return err
	}
	return kind.OnFailed(tx, op)
}

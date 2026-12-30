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
	"errors"
	"fmt"
	"strconv"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// driveChecking runs a checking operation's check set and routes it: a blocking rule fails it, a
// confirming kind awaits confirmation, else the start gate runs it; a stale report requests a rescan.
func driveChecking(
	ctx context.Context, db *reform.DB, op *models.OmOperation, kind OperationKind, checkSet CheckSet,
	facts map[string]any, ages map[string]time.Duration, subjectFacts map[string]map[string]any, scanRequester ScanRequester, checks CheckProvider,
	verifier VerifyProvider,
) (StartOutcome, error) {
	if op.ClusterID == nil && !kind.ClusterLess {
		return "", errors.New("driver needs a cluster-scoped operation")
	}
	if kind.SealPlan != nil {
		outcome, err := kind.SealPlan(op, facts, subjectFacts)
		if err != nil {
			return "", err
		}
		switch {
		case outcome.Pending:
			return requestRescan(op, scanRequester)
		case outcome.Changed:
			return resealPlan(ctx, db, op, outcome.Params)
		}
	}
	if kind.Replan != nil {
		params, err := kind.Replan(ctx, op)
		if err != nil {
			return "", fmt.Errorf("failed to plan again: %w", err)
		}
		if params != nil {
			return resealPlan(ctx, db, op, params)
		}
	}
	if op.RescanRequestedAt != nil {
		if awaitingFreshReport(checkSet, facts, ages, time.Since(*op.RescanRequestedAt)) {
			return requestRescan(op, scanRequester)
		}
		err := clearRescanRequestedAt(ctx, db, op.ID)
		if err != nil {
			return "", err
		}
	}
	digest, err := computeReportDigest(checkSet, facts)
	if err != nil {
		return "", err
	}
	if staleOrMissing(checkSet, facts, ages) {
		return requestRescan(op, scanRequester)
	}
	if op.ReportDigest != nil {
		stale, err := reportStale(checkSet, *op.ReportDigest, facts, ages)
		if err != nil {
			return "", err
		}
		if stale {
			return requestRescan(op, scanRequester)
		}
	}
	block := runBlockingRules(checkSet, CheckContext{ClusterID: clusterScope(op), Facts: facts, SubjectFacts: subjectFacts})
	if block.Blocked {
		return failChecking(ctx, db, op, block)
	}
	if kind.RequiresVerify != nil && kind.RequiresVerify(op) {
		if op.Status == models.OmOperationChecking {
			return enterVerifyPending(ctx, db, op, kind)
		}
		verified, verifyErr := runVerify(ctx, verifier, op)
		if verifyErr != nil {
			return "", verifyErr
		}
		if !verified {
			return CheckVerifyPending, nil
		}
	}
	if kind.Confirms(op.Trigger) {
		return awaitConfirmation(ctx, db, op, digest, kind.confirmPhrase(op), kind.ApprovalWindow)
	}
	recheck := recheckReadiness(ctx, checks, op, kind)
	return startGate(ctx, db, op, op.Status, op.Version, nil, kind, lockSubjects(kind.LockSet(op)), recheck)
}

// recheckReadiness re-reads the operation's check inputs and reports whether readiness has drifted,
// gone missing or aged out since it was judged, so the start gate returns a stale plan to checking.
func recheckReadiness(ctx context.Context, checks CheckProvider, op *models.OmOperation, kind OperationKind) Recheck {
	return func(tx *reform.TX) (bool, error) {
		if kind.PlanStale != nil {
			stale, err := kind.PlanStale(ctx, tx, op)
			if err != nil || stale {
				return stale, err
			}
		}
		set, facts, ages, subjectFacts, err := checks.CheckInputs(ctx, op, kind)
		if err != nil {
			return false, err
		}
		if staleOrMissing(set, facts, ages) {
			return true, nil
		}
		if op.ReportDigest != nil {
			stale, err := reportStale(set, *op.ReportDigest, facts, ages)
			if err != nil {
				return false, err
			}
			if stale {
				return true, nil
			}
		}
		return runBlockingRules(set, CheckContext{ClusterID: clusterScope(op), Facts: facts, SubjectFacts: subjectFacts}).Blocked, nil
	}
}

// staleOrMissing reports whether a fact the check set declares is absent or over its max age, so the
// driver requests a fresh scan and stays checking instead of judging readiness on stale or missing input.
func staleOrMissing(checkSet CheckSet, facts map[string]any, ages map[string]time.Duration) bool {
	for _, declared := range checkSet.Facts {
		_, present := facts[declared.Name]
		if !present {
			return true
		}
		if declared.MaxAge > 0 && ages[declared.Name] > declared.MaxAge {
			return true
		}
	}
	return false
}

// clusterScope returns an operation's cluster id, or the empty string for a cluster-less install.
func clusterScope(op *models.OmOperation) string {
	if op.ClusterID == nil {
		return ""
	}
	return *op.ClusterID
}

// awaitingFreshReport reports whether a declared fact is still absent or was collected before the operation's rescan
// request, so the driver waits for the scan it requested rather than judging an earlier reading.
func awaitingFreshReport(checkSet CheckSet, facts map[string]any, ages map[string]time.Duration, sinceResume time.Duration) bool {
	for _, declared := range checkSet.Facts {
		_, present := facts[declared.Name]
		if !present {
			return true
		}
		if ages[declared.Name] > sinceResume {
			return true
		}
	}
	return false
}

// clearRescanRequestedAt drops the operation's rescan request once a reading collected after it has arrived,
// so later checking ticks judge the refreshed facts under their normal max age.
func clearRescanRequestedAt(ctx context.Context, db *reform.DB, operationID string) error {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, execErr := tx.Exec("UPDATE om_operations SET rescan_requested_at = NULL WHERE id = $1", operationID)
		return execErr
	})
	if err != nil {
		return fmt.Errorf("failed to clear rescan request: %w", err)
	}
	return nil
}

// requestRescan issues a scan request for a stale or over-age report and leaves the operation checking; the report's
// key names the operation version, and checkScans paces the requests made under it.
func requestRescan(op *models.OmOperation, scanRequester ScanRequester) (StartOutcome, error) {
	key := op.ID + ":" + strconv.Itoa(int(op.Version))
	err := scanRequester.RequestScan(op.ID, checkProfile(op), key)
	if err != nil {
		return "", fmt.Errorf("failed to request rescan: %w", err)
	}
	return CheckRescanRequested, nil
}

// checkScanFloor is the least time between two scan requests for one report or refresh step, so fast-ending scans
// do not push other runs out of om_inventory's bounded run history.
const checkScanFloor = 30 * time.Second

// checkScanForget is how long a report's last scan request is kept once the driver stops asking for it.
const checkScanForget = 10 * time.Minute

// checkScanRequester requests an operation's check scan and returns the run om_inventory recorded under the key.
type checkScanRequester interface {
	requestCheckScan(operationID, profile, idempotencyKey string) (*scanRun, error)
}

// checkScans paces the driver's check scans to one request per report every checkScanFloor at most; a key's run never
// reruns, so when the run under the report's key has ended and the driver still asks, it asks under a new key.
type checkScans struct {
	scans checkScanRequester
	now   func() time.Time
	last  map[string]checkScan
}

// checkScan is the request made last for a report: its key and when.
type checkScan struct {
	key string
	at  time.Time
}

// newCheckScans paces the check scans requested through scans; the runner's single loop calls it.
func newCheckScans(scans checkScanRequester) *checkScans {
	return &checkScans{scans: scans, now: time.Now, last: make(map[string]checkScan)}
}

// RequestScan requests the report's scan unless a request for it went out less than checkScanFloor ago, and asks
// again at once under <report key>/<unix seconds> when the run recorded under the key has ended.
func (c *checkScans) RequestScan(operationID, profile, reportKey string) error {
	now := c.now()
	last, known := c.last[reportKey]
	if known && now.Sub(last.at) < checkScanFloor {
		return nil
	}
	key := reportKey
	if known {
		key = last.key
	}
	run, err := c.scans.requestCheckScan(operationID, profile, key)
	if err != nil {
		return err
	}
	if run.Status != scanRunRunning {
		key = fmt.Sprintf("%s/%d", reportKey, now.Unix())
		_, err = c.scans.requestCheckScan(operationID, profile, key)
		if err != nil {
			return err
		}
	}
	for forgotten, request := range c.last {
		if now.Sub(request.at) > checkScanForget {
			delete(c.last, forgotten)
		}
	}
	c.last[reportKey] = checkScan{key: key, at: now}
	return nil
}

// runVerify runs a kind's verification gate, erroring when a kind requires one but none is configured.
func runVerify(ctx context.Context, verifier VerifyProvider, op *models.OmOperation) (bool, error) {
	if verifier == nil {
		return false, errors.New("operation requires verification but no verifier is configured")
	}
	return verifier.Verify(ctx, op)
}

// resealPlan writes a kind's rewritten params and bumps the plan revision, keeping the operation's
// current status so the next tick scans the newly sealed subjects; the confirm CAS fences a confirm raised before it.
func resealPlan(ctx context.Context, db *reform.DB, op *models.OmOperation, params []byte) (StartOutcome, error) {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := tx.Exec(
			"UPDATE om_operations SET params = $1, params_revision = params_revision + 1, version = version + 1 "+
				"WHERE id = $2 AND status = $3 AND version = $4",
			params, op.ID, string(op.Status), op.Version)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("failed to reseal plan: %w", err)
	}
	return CheckRescanRequested, nil
}

// enterVerifyPending moves a checking operation whose checks passed to verify_pending and runs the kind's
// OnVerifyPending hook once, so an operator-facing credential is minted only after the gate is cleared.
func enterVerifyPending(ctx context.Context, db *reform.DB, op *models.OmOperation, kind OperationKind) (StartOutcome, error) {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		res, execErr := tx.Exec(
			"UPDATE om_operations SET status = 'verify_pending', version = version + 1 "+
				"WHERE id = $1 AND status = 'checking' AND version = $2",
			op.ID, op.Version)
		if execErr != nil {
			return execErr
		}
		moved, execErr := res.RowsAffected()
		if execErr != nil {
			return execErr
		}
		if moved == 0 || kind.OnVerifyPending == nil {
			return nil
		}
		return kind.OnVerifyPending(tx, op)
	})
	if err != nil {
		return "", fmt.Errorf("failed to enter verify_pending: %w", err)
	}
	return CheckVerifyPending, nil
}

// failChecking moves a checking or verify_pending operation to failed with a stable error code naming the block, and
// the subject the block names, when it names one, as the error's path.
func failChecking(ctx context.Context, db *reform.DB, op *models.OmOperation, block RuleResult) (StartOutcome, error) {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := tx.Exec(
			"UPDATE om_operations SET status = 'failed', error_code = $1, version = version + 1, finished_at = now(), "+
				"error_fields = $5 WHERE id = $2 AND status = $3 AND version = $4",
			block.Reason, op.ID, string(op.Status), op.Version, encodeJSON(checkFailureFields{Path: block.Path, Versions: block.Versions, Wait: block.Wait}))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("failed to fail checking operation: %w", err)
	}
	return CheckFailed, nil
}

// awaitConfirmation seals the reviewed report digest and any confirm phrase, due within the window when one is set,
// and moves a checking or verify_pending operation to awaiting_confirmation; the confirm CAS fences the digest.
func awaitConfirmation(
	ctx context.Context, db *reform.DB, op *models.OmOperation, digest, phrase string, window time.Duration,
) (StartOutcome, error) {
	var phrasePtr *string
	if phrase != "" {
		phrasePtr = &phrase
	}
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := tx.Exec(
			"UPDATE om_operations SET status = 'awaiting_confirmation', report_digest = $1, confirm_phrase = $2, version = version + 1, "+
				"deadline_at = COALESCE($6, deadline_at) WHERE id = $3 AND status = $4 AND version = $5",
			digest, phrasePtr, op.ID, string(op.Status), op.Version, deadlineFromNow(window))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("failed to await confirmation: %w", err)
	}
	return AwaitingConfirmation, nil
}

// lockSubjects returns the cluster/member/replica-set resource ids a lock set names, for the
// attention gate; node locks are cross-cluster and are not attention subjects.
func lockSubjects(resources []LockResource) []string {
	subjects := make([]string, 0, len(resources))
	for _, r := range resources {
		if r.Kind == "cluster" || r.Kind == "member" || r.Kind == "replica_set" {
			subjects = append(subjects, r.ID)
		}
	}
	return subjects
}

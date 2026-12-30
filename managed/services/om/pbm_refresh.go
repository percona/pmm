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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// pbmRefreshWait bounds how long the refresh step waits for a reading collected after its scan request.
const pbmRefreshWait = 5 * time.Minute

// pbmSummaryRefreshWait bounds how long an operation that is otherwise done waits for the new reading of the backup state.
const pbmSummaryRefreshWait = time.Minute

// pbmSummaryRefreshKinds are the kinds that change what PBM lists or runs, whose refresh step reads the cluster's backup state
// alone and never fails them.
var pbmSummaryRefreshKinds = []string{backupRunKind, backupDeleteKind, restoreRunKind}

// pbmReasonStateNotRefreshed ends a refresh step that got no fresh reading.
const pbmReasonStateNotRefreshed = "state_not_refreshed"

// runRefreshStep scans the cluster and succeeds once the stepped members, and after an install the cluster's backup
// read, have readings collected since the scan started; a configure succeeds by pbmConfigureSettled instead.
func (e *pbmStepExecutor) runRefreshStep(ctx context.Context, idempotencyKey string, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	subjects, reader := e.refreshSubjects(params)
	if len(subjects) == 0 {
		return pbmStepResult(StepResultOk, ref)
	}
	now := time.Now()
	wait := pbmRefreshWait
	configure := e.op.Kind == pbmConfigureKind && params.Configure != nil
	if configure {
		if ref.AppliedAt == nil {
			applyReader, appliedAt, err := e.applyFinished(params)
			if err != nil {
				return "", nil, err
			}
			ref.AppliedAt, ref.Reader = &appliedAt, applyReader
		}
		if now.Sub(*ref.AppliedAt) < pbmSettleDelay {
			return pbmStepResult(StepResultTimedOut, ref)
		}
		ref.Reader, wait = cmp.Or(ref.Reader, reader), pbmSettleWait
		reader = ref.Reader
	}
	if reader != "" {
		subjects = append(subjects, CheckSubject{Kind: subjectKindCluster, Key: params.ClusterID})
	}
	if ref.RequestedAt != nil && e.resumedSince(*ref.RequestedAt) {
		ref = pbmStepRef{Dispatch: ref.Dispatch + 1, AppliedAt: ref.AppliedAt, Reader: ref.Reader}
	}
	if ref.RequestedAt == nil {
		ref.RequestedAt = &now
	}
	waited := now.Sub(*ref.RequestedAt) > wait
	if ref.RunID == "" {
		key := fmt.Sprintf("%s/%d", idempotencyKey, ref.Dispatch)
		run, err := e.scans.startClusterScan(ctx, params.ClusterID, scanProfileManaged, key, reader)
		if err != nil {
			// The same key returns the run a lost answer or a refused request recorded, so the retry keeps it.
			return e.refreshPending(ref, waited, err)
		}
		ref.RunID, ref.ScanStartedAt, ref.ScanRequestedAt = run.RunID, &run.StartedAt, &now
	}
	run, err := e.scans.getScanRun(ctx, ref.RunID)
	if err != nil {
		return e.refreshPending(ref, waited, err)
	}
	// om_inventory stores a scan's readings when it ends, so a running scan has none to read yet.
	if run.Status == scanRunRunning && !waited {
		return pbmStepResult(StepResultTimedOut, ref)
	}
	if configure {
		return e.settle(ctx, params, ref, run.Status != scanRunRunning, waited, now)
	}
	fresh, err := e.collectedSince(ctx, subjects, *ref.ScanStartedAt)
	if err != nil {
		return e.refreshPending(ref, waited, err)
	}
	if fresh {
		return pbmStepResult(StepResultOk, ref)
	}
	if run.Status != scanRunRunning && run.Status != scanRunSuccess {
		cause := fmt.Errorf("scan %s ended %s", run.RunID, run.Status)
		if !waited && (ref.ScanRequestedAt == nil || now.Sub(*ref.ScanRequestedAt) >= checkScanFloor) {
			// om_inventory fails a scan that observed no subject and leaves out one it could not read, as while a
			// pmm-agent reconnects, so ask for another.
			ref.Dispatch++
			ref.RunID, ref.ScanStartedAt, ref.ScanRequestedAt = "", nil, nil
		}
		return e.refreshPending(ref, waited, cause)
	}
	return e.refreshPending(ref, waited, fmt.Errorf("scan %s is %s with no reading collected since it started", run.RunID, run.Status))
}

// runSummaryRefresh reads the cluster's backup state again through one member, so that its summary counts what the operation
// did; it never fails, and ends without a reading when the scan brings none or pbmSummaryRefreshWait is over.
func (e *pbmStepExecutor) runSummaryRefresh(ctx context.Context, idempotencyKey string, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	if e.op.DeadlineAt != nil {
		// The work is done and this step ends by itself, so the operation must not run out of time here.
		err := clearDeadline(e.db.Querier, e.op.ID)
		if err != nil {
			return "", nil, err
		}
	}
	now := time.Now()
	if ref.RequestedAt == nil {
		ref.RequestedAt, ref.Reader = &now, e.summaryReader(ctx, params)
	}
	if ref.Reader == "" {
		return e.summaryNotRefreshed(ctx, ref, errors.New("no member can read the backup state"))
	}
	waited := now.Sub(*ref.RequestedAt) >= pbmSummaryRefreshWait
	if ref.RunID == "" {
		run, err := e.scans.startPbmScan(ctx, params.ClusterID, idempotencyKey, ref.Reader)
		if err != nil {
			return e.summaryPending(ctx, ref, waited, err)
		}
		ref.RunID, ref.ScanStartedAt = run.RunID, &run.StartedAt
		return pbmStepResult(StepResultTimedOut, ref)
	}
	run, err := e.scans.getScanRun(ctx, ref.RunID)
	if err != nil {
		return e.summaryPending(ctx, ref, waited, err)
	}
	if run.Status == scanRunRunning && !waited {
		return pbmStepResult(StepResultTimedOut, ref)
	}
	facts, collectedAt, err := e.reader.Observation(ctx, subjectKindCluster, params.ClusterID, scanProfileManaged)
	if err != nil {
		return e.summaryPending(ctx, ref, waited, err)
	}
	if len(facts) == 0 || collectedAt.Before(*ref.ScanStartedAt) {
		return e.summaryNotRefreshed(ctx, ref, fmt.Errorf("scan %s is %s with no reading collected since it started", run.RunID, run.Status))
	}
	if factString(facts, factPbmClusterState) == pbmStateUnreadable {
		return e.summaryNotRefreshed(ctx, ref, fmt.Errorf("scan %s could not read PBM", run.RunID))
	}
	return pbmStepResult(StepResultOk, ref)
}

// summaryReader returns the host of the stepped member that last read the cluster's backup state, else of a secondary, or empty
// when there is none.
func (e *pbmStepExecutor) summaryReader(ctx context.Context, params pbmParams) string {
	facts, _, err := e.reader.Observation(ctx, subjectKindCluster, params.ClusterID, scanProfileManaged)
	if err == nil && factString(facts, factPbmClusterState) == pbmStateRead {
		last := factString(facts, factPbmClusterReader)
		if slices.ContainsFunc(params.Members, func(member pbmMember) bool { return member.HostStep && member.Host == last }) {
			return last
		}
	}
	targets := e.stepTargets(ctx, params)
	if len(targets) == 0 {
		return ""
	}
	return params.Members[targets[0]].Host
}

// summaryPending keeps the refresh waiting on cause, or ends it without a reading once the wait is over.
func (e *pbmStepExecutor) summaryPending(ctx context.Context, ref pbmStepRef, waited bool, cause error) (StepResultKind, []byte, error) {
	if waited || ctx.Err() != nil {
		return e.summaryNotRefreshed(ctx, ref, cause)
	}
	e.l.WithField("operation_id", e.op.ID).WithError(cause).Debug("the backup state is not read again yet")
	return pbmStepResult(StepResultTimedOut, ref)
}

// summaryNotRefreshed ends the refresh without a reading, with the reason that makes the scan scheduler read the state at its next
// tick; an executor that is shutting down leaves the step to the next one.
func (e *pbmStepExecutor) summaryNotRefreshed(ctx context.Context, ref pbmStepRef, cause error) (StepResultKind, []byte, error) {
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	e.l.WithField("operation_id", e.op.ID).WithError(cause).Warn("the backup state was not read again; the next managed scan reads it")
	ref.Reason = pbmReasonStateNotRefreshed
	return pbmStepResult(StepResultOk, ref)
}

// refreshSubjects returns the stepped members to read again and, after an install or a configure, the member whose
// pmm-agent reads the cluster's backup state.
func (e *pbmStepExecutor) refreshSubjects(params pbmParams) ([]CheckSubject, string) {
	subjects := make([]CheckSubject, 0, len(params.Members)+1)
	reader := ""
	readsCluster := e.op.Kind == pbmInstallKind || e.op.Kind == pbmConfigureKind
	for _, member := range params.Members {
		if !member.HostStep {
			continue
		}
		subjects = append(subjects, CheckSubject{Kind: subjectKindMember, Key: member.MemberID})
		if reader == "" && readsCluster {
			reader = member.Host
		}
	}
	return subjects, reader
}

// resumedSince reports whether the operation was resumed after at, from the deadline a resume restarts.
func (e *pbmStepExecutor) resumedSince(at time.Time) bool {
	return e.op.DeadlineAt != nil && e.op.DeadlineAt.Add(-pbmConfigureDeadline(e.op)).After(at)
}

// refreshPending keeps the refresh step waiting on cause, or fails it once the wait is over.
func (e *pbmStepExecutor) refreshPending(ref pbmStepRef, waited bool, cause error) (StepResultKind, []byte, error) {
	if !waited {
		e.l.WithField("operation_id", e.op.ID).WithError(cause).Debug("the backup state is not refreshed yet")
		return pbmStepResult(StepResultTimedOut, ref)
	}
	return e.refreshFailed(ref, cause)
}

// refreshFailed fails the refresh step, logging its cause once.
func (e *pbmStepExecutor) refreshFailed(ref pbmStepRef, cause error) (StepResultKind, []byte, error) {
	e.l.WithField("operation_id", e.op.ID).WithError(cause).Warn("failed to refresh the backup state")
	ref.Reason = pbmReasonStateNotRefreshed
	if ref.Resync {
		ref.Reason = pbmReasonResyncNotFinished
	} else if len(ref.Nodes) > 0 {
		ref.Reason = pbmReasonAgentsNotOk
	}
	return pbmStepResult(StepResultFailed, ref)
}

// collectedSince reports whether every subject has a managed reading collected at or after since.
func (e *pbmStepExecutor) collectedSince(ctx context.Context, subjects []CheckSubject, since time.Time) (bool, error) {
	for _, subject := range subjects {
		facts, collectedAt, err := e.reader.Observation(ctx, subject.Kind, subject.Key, scanProfileManaged)
		if err != nil {
			return false, err
		}
		if len(facts) == 0 || collectedAt.Before(since) {
			return false, nil
		}
	}
	return true, nil
}

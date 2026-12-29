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
	"fmt"
	"time"
)

// pbmRefreshWait bounds how long the refresh step waits for a reading collected after its scan request.
const pbmRefreshWait = 5 * time.Minute

// pbmReasonStateNotRefreshed ends a refresh step that got no fresh reading in time.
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

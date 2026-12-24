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
	"time"
)

// pbmRefreshWait bounds how long the refresh step waits for a reading collected after its scan request.
const pbmRefreshWait = 5 * time.Minute

// pbmRefreshRequestFloor is the least time between a scan request and the next one after that scan failed, so scans
// that fail fast do not push other runs out of om_inventory's bounded run history.
const pbmRefreshRequestFloor = 30 * time.Second

// pbmReasonStateNotRefreshed ends a refresh step that got no fresh reading in time.
const pbmReasonStateNotRefreshed = "state_not_refreshed"

// runRefreshStep scans the cluster and succeeds once the stepped members, and after an install the cluster's backup
// read, have readings collected since the scan started.
func (e *pbmStepExecutor) runRefreshStep(ctx context.Context, idempotencyKey string, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	subjects := make([]CheckSubject, 0, len(params.Members)+1)
	reader := ""
	for _, member := range params.Members {
		if member.HostStep {
			subjects = append(subjects, CheckSubject{Kind: subjectKindMember, Key: member.MemberID})
			if reader == "" && e.op.Kind == pbmInstallKind {
				reader = member.Host
			}
		}
	}
	if len(subjects) == 0 {
		return pbmStepResult(StepResultOk, ref)
	}
	if reader != "" {
		subjects = append(subjects, CheckSubject{Kind: subjectKindCluster, Key: params.ClusterID})
	}
	now := time.Now()
	if ref.RequestedAt != nil && e.resumedSince(*ref.RequestedAt) {
		ref = pbmStepRef{Dispatch: ref.Dispatch + 1}
	}
	if ref.RequestedAt == nil {
		ref.RequestedAt = &now
	}
	waited := now.Sub(*ref.RequestedAt) > pbmRefreshWait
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
	fresh, err := e.collectedSince(ctx, subjects, *ref.ScanStartedAt)
	if err != nil {
		return e.refreshPending(ref, waited, err)
	}
	if fresh {
		return pbmStepResult(StepResultOk, ref)
	}
	if run.Status != scanRunRunning && run.Status != scanRunSuccess && run.Status != scanRunPartial {
		cause := fmt.Errorf("scan %s ended %s", run.RunID, run.Status)
		if !waited && (ref.ScanRequestedAt == nil || now.Sub(*ref.ScanRequestedAt) >= pbmRefreshRequestFloor) {
			// om_inventory fails a scan that observed no subject, as while the pmm-agents reconnect, so ask for another.
			ref.Dispatch++
			ref.RunID, ref.ScanStartedAt, ref.ScanRequestedAt = "", nil, nil
		}
		return e.refreshPending(ref, waited, cause)
	}
	return e.refreshPending(ref, waited, fmt.Errorf("scan %s is %s with no reading collected since it started", run.RunID, run.Status))
}

// resumedSince reports whether the operation was resumed after at, from the deadline a resume restarts.
func (e *pbmStepExecutor) resumedSince(at time.Time) bool {
	return e.op.DeadlineAt != nil && e.op.DeadlineAt.Add(-pbmDeadline).After(at)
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

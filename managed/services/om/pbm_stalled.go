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
	"errors"
	"fmt"
	"slices"

	"github.com/lib/pq"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Why work is refused while PBM names an operation as running that gave no sign of life.
const (
	pbmReasonResyncStalled  = "pbm_resync_stalled"
	pbmReasonDeleteStalled  = "pbm_delete_stalled"
	pbmReasonRestoreStalled = "pbm_restore_stalled"
	pbmReasonOtherStalled   = "pbm_operation_stalled"
)

// pbmStalledProblems says what each stalled operation may have left.
var pbmStalledProblems = map[string]string{
	pbmReasonResyncStalled:  "PBM was reading the storage anew and gave no sign of life since, so its list of backups may lack some",
	pbmReasonDeleteStalled:  "a delete that PMM cannot match to one of its own gave no sign of life in PBM, so a backup may lack some of its files",
	pbmReasonRestoreStalled: "a restore gave no sign of life in PBM, so the cluster may be only partly restored",
	pbmReasonOtherStalled:   "an operation gave no sign of life in PBM",
}

// pbmDeletes are the operations by which PBM deletes files from the storage.
var pbmDeletes = []string{pbmRunningDelete, "deletePitr", "cleanup"}

// pbmStalledReason returns the reason to refuse work for a stalled operation of the type.
func pbmStalledReason(opType string) string {
	switch {
	case opType == pbmRunningResync:
		return pbmReasonResyncStalled
	case slices.Contains(pbmDeletes, opType):
		return pbmReasonDeleteStalled
	case opType == pbmLockRestore:
		return pbmReasonRestoreStalled
	}
	return pbmReasonOtherStalled
}

// pbmStalledText says what a stalled operation may have left and what to do, which begins with first or, when that is empty, with
// the failed operation that would hold up the settings.
func pbmStalledText(reason, first string) string {
	first = cmp.Or(first, "abandon the cluster's failed operation if one is open, then ")
	todo := "check the cluster and pbm-agent on its members; once nothing runs any more, apply the cluster's backup settings again, even if " +
		"they are unchanged"
	if reason == pbmReasonResyncStalled || reason == pbmReasonDeleteStalled {
		todo = "apply the cluster's backup settings again, even if they are unchanged: PBM then reads the storage anew and shows each " +
			"backup that lacks files with an error"
	}
	return fmt.Sprintf("%s; %s%s", pbmStalledProblems[reason], first, todo)
}

// backupDeleteReached is the SQL condition that a send of the delete step s may have reached PBM; a failure that om_backup
// reported for its host step proves that no send under that key deleted anything.
const backupDeleteReached = "(s.result->>'send_lost' = 'true' OR (s.result->'sent' IS NOT NULL " +
	"AND (s.status <> 'failed' OR COALESCE(s.result->>'reason', '') = '' OR COALESCE(s.result->>'submission_id', '') = '')))"

// ownStalledDelete reports whether a stalled delete on a cluster can be one PMM sent: PMM did not see that one end, and nothing
// since proves that PBM dropped its lock, as a finished backup or restore, an applied configuration or another delete does.
func ownStalledDelete(q *reform.Querier, clusterID string) (bool, error) {
	var own bool
	err := q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations o JOIN om_operation_steps s ON s.operation_id = o.id AND s.step = $2 "+
		"WHERE o.cluster_id = $1 AND o.kind = $3 AND "+backupDeleteReached+" "+
		"AND (o.status <> 'succeeded' OR EXISTS (SELECT 1 FROM om_operation_steps v WHERE v.operation_id = o.id AND v.step = $4 "+
		"AND v.status = 'succeeded' AND v.result->>'stalled_delete' = 'true')) "+
		"AND NOT EXISTS (SELECT 1 FROM om_operation_steps v WHERE v.operation_id = o.id AND v.step = $4 "+
		"AND v.result->>'delete_over' = 'true' AND COALESCE(v.finished_at, now()) > COALESCE(s.finished_at, s.dispatched_at)) "+
		"AND NOT EXISTS (SELECT 1 FROM om_backups b WHERE b.cluster_id = $1 AND b.restore_to IS NOT NULL "+
		"AND CASE WHEN b.origin = $6 THEN b.started_at + $7 * interval '1 second' ELSE b.first_seen_at END "+
		"> COALESCE(s.finished_at, s.dispatched_at)) "+
		"AND NOT EXISTS (SELECT 1 FROM om_restores r WHERE r.cluster_id = $1 AND r.state = $8 "+
		"AND r.finished_at > COALESCE(s.finished_at, s.dispatched_at)) "+
		"AND NOT EXISTS (SELECT 1 FROM om_operations l WHERE l.cluster_id = $1 AND l.id <> o.id AND l.kind = ANY($5) "+
		"AND l.status = 'succeeded' AND l.finished_at > COALESCE(s.finished_at, s.dispatched_at) "+
		"AND (l.kind <> $9 OR EXISTS (SELECT 1 FROM om_operation_steps a WHERE a.operation_id = l.id AND a.step = $10 "+
		"AND a.status = 'succeeded'))))",
		clusterID, backupDeleteStep, backupDeleteKind, backupDeleteVerifyStep, pq.Array([]string{pbmConfigureKind, backupDeleteKind}),
		models.OmBackupFound, backupClockSkew.Seconds(), models.OmRestoreDone, pbmConfigureKind, pbmConfigApplyStep).Scan(&own)
	if err != nil {
		return false, fmt.Errorf("failed to read whether a delete of cluster %s stalled: %w", clusterID, err)
	}
	return own, nil
}

// pbmHeldUpBy returns the operation of a cluster read that holds up other work, or nil; a stalled delete that PMM sent does not,
// as the backup's record says that files may be gone.
func pbmHeldUpBy(q *reform.Querier, clusterID string, clusterFacts map[string]any) (*omv1.PbmRunningOp, error) {
	running := pbmRunning(clusterFacts)
	if running == nil || !running.Stalled || running.Type != pbmRunningDelete {
		return running, nil
	}
	own, err := ownStalledDelete(q, clusterID)
	if err != nil || own {
		return nil, err
	}
	return running, nil
}

// deadRestore is a restore of PMM's that is over and whose lock may still be there.
type deadRestore struct {
	*models.OmRestore

	// command is the id of its command, when PMM kept it.
	command string
}

// holds reports whether a lock is the restore's, by the id PMM kept or the one PBM has.
func (d *deadRestore) holds(state *restoreState, lock restoreLock) bool {
	return d != nil && ((d.command != "" && lock.ID == d.command) || state.holds(*d.PbmName, lock))
}

// ownDeadRestore returns the restore that PMM sent to a cluster last, another operation aside, if it is over and every agent that
// may have run it was restarted, or nil; one that did not start counts only when it left its lock.
func ownDeadRestore(q *reform.Querier, clusterID, butOperationID string) (*deadRestore, error) {
	restore := &models.OmRestore{}
	err := q.SelectOneTo(restore, "WHERE cluster_id = $1 AND operation_id <> $2 AND pbm_name IS NOT NULL "+
		"AND (state <> $3 OR progress->>'restarted' = 'true') "+
		"ORDER BY (SELECT o.created_at FROM om_operations o WHERE o.id = operation_id) DESC LIMIT 1",
		clusterID, butOperationID, models.OmRestoreNotStarted)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the last restore of cluster %s: %w", clusterID, err)
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return nil, err
	}
	over := []models.OmRestoreState{models.OmRestoreLost, models.OmRestoreFailed, models.OmRestoreNotStarted}
	if progress.Restarted && slices.Contains(over, restore.State) {
		return &deadRestore{OmRestore: restore, command: progress.OwnCommand}, nil
	}
	return nil, nil //nolint:nilnil
}

// leaveOutOwn drops a stalled operation that PMM sent from PBM's status: a delete, which it notes on the step, and for another
// restore the one that is surely over.
func (e *pbmStepExecutor) leaveOutOwn(found *pbmHostStepResult, clusterID string, ref *pbmStepRef) error {
	ref.StalledDelete = false
	if found.Running == nil || !found.Running.Stalled {
		return nil
	}
	if found.Running.Type == pbmLockRestore && slices.Contains([]string{restoreCheckKind, restoreRunKind}, e.op.Kind) {
		restore, err := ownDeadRestore(e.db.Querier, clusterID, e.op.ID)
		if err != nil {
			return fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
		}
		// PBM names no backup before a restore has read it; a restore compares the lock's id before it sends.
		named := found.Running.Name != ""
		if restore != nil && (!named || (found.Running.Name == restore.BackupName && restore.State != models.OmRestoreNotStarted)) {
			found.Running = nil
		}
		return nil
	}
	if found.Running.Type != pbmRunningDelete {
		return nil
	}
	own, err := ownStalledDelete(e.db.Querier, clusterID)
	if err != nil {
		return fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
	}
	if own {
		found.Running, ref.StalledDelete = nil, true
	}
	return nil
}

// stalledWork returns the reason for which a dead lock of PBM rules out a restore, or empty.
func (r *restoreRun) stalledWork(state *restoreState) (string, error) {
	for _, lock := range state.Locks {
		if lock.Type == pbmRunningResync {
			return pbmReasonResyncStalled, nil
		}
		if lock.Type == pbmLockRestore {
			restore, err := ownDeadRestore(r.db.Querier, r.params.ClusterID, r.op.ID)
			if err != nil {
				return "", fmt.Errorf("%s %s: %w", r.op.Kind, r.op.ID, err)
			}
			if !restore.holds(state, lock) {
				return pbmReasonRestoreStalled, nil
			}
			continue
		}
		if !slices.Contains(pbmDeletes, lock.Type) {
			continue
		}
		if lock.Type == pbmRunningDelete {
			own, err := ownStalledDelete(r.db.Querier, r.params.ClusterID)
			if err != nil {
				return "", fmt.Errorf("%s %s: %w", r.op.Kind, r.op.ID, err)
			}
			if own {
				continue
			}
		}
		return pbmReasonDeleteStalled, nil
	}
	return "", nil
}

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
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// openPbmWork is a backup-agent operation of a cluster that has not ended.
type openPbmWork struct {
	id, kind string
	status   models.OmOperationStatus
}

// openPbmWorkBut lists the cluster's open backup-agent operations but one.
func openPbmWorkBut(tx *reform.TX, clusterID, operationID string) ([]openPbmWork, error) {
	rows, err := tx.Query("SELECT id, kind, status FROM om_operations WHERE kind = ANY($1) AND cluster_id = $2 AND id::text <> $3 "+
		"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') ORDER BY created_at", pq.Array(pbmKinds), clusterID, operationID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the open backup-agent operations of cluster %s: %w", clusterID, err)
	}
	defer rows.Close() //nolint:errcheck
	var open []openPbmWork
	for rows.Next() {
		var work openPbmWork
		err = rows.Scan(&work.id, &work.kind, &work.status)
		if err != nil {
			return nil, fmt.Errorf("failed to read an open backup-agent operation: %w", err)
		}
		open = append(open, work)
	}
	return open, rows.Err()
}

// refuseOpenLift refuses to end a restore with its write block kept while a lift of the block is open.
func refuseOpenLift(tx *reform.TX, restore *models.OmOperation) error {
	clusterID := pbmParamsOf(restore).ClusterID
	open, err := openPbmWorkBut(tx, clusterID, restore.ID)
	if err != nil {
		return err
	}
	for _, work := range open {
		if work.kind == allowWritesKind {
			return busyClusterError(clusterID, work.kind+" operation", work.id, work.status)
		}
	}
	return nil
}

// replaceableRestores returns the cluster's failed restores, which a new one may replace, and refuses while any other
// backup-agent work is open or one of them may still write.
func replaceableRestores(tx *reform.TX, clusterID, operationID string) ([]string, error) {
	open, err := openPbmWorkBut(tx, clusterID, operationID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(open))
	for _, work := range open {
		if work.kind != restoreRunKind || work.status != models.OmOperationFailed {
			return nil, busyClusterError(clusterID, work.kind+" operation", work.id, work.status)
		}
		restore, err := findRestore(tx.Querier, work.id)
		if err != nil {
			return nil, err
		}
		if !restore.Settled() {
			return nil, status.Errorf(codes.FailedPrecondition, "restore %s on cluster %s may still run; resume it, or abandon it, first",
				work.id, clusterID)
		}
		ids = append(ids, work.id)
	}
	return ids, nil
}

// unsettledRestoreStates are the states of a restore that may still run or start.
var unsettledRestoreStates = []string{
	string(models.OmRestoreSending), string(models.OmRestoreRunning), string(models.OmRestoreUnfenced), string(models.OmRestoreUnknown),
}

// abandonedUnsettled returns the cluster's latest abandoned restore that may still run or start, or empty; a restore that was
// done since then saw that nothing of the kind was left.
func abandonedUnsettled(q *reform.Querier, clusterID string) (string, error) {
	var id string
	err := q.QueryRow("SELECT r.operation_id FROM om_restores r JOIN om_operations o ON o.id = r.operation_id WHERE r.cluster_id = $1 "+
		"AND o.status = 'abandoned' AND r.state = ANY($2) AND NOT EXISTS (SELECT 1 FROM om_restores d WHERE d.cluster_id = r.cluster_id "+
		"AND d.state = $3 AND d.finished_at > r.updated_at) ORDER BY o.created_at DESC LIMIT 1", clusterID, pq.Array(unsettledRestoreStates),
		string(models.OmRestoreDone)).Scan(&id)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", fmt.Errorf("failed to look for an abandoned restore of cluster %s: %w", clusterID, err)
	}
	return id, nil
}

// restoreRunBeforeLocks replaces the cluster's failed restores: their locks, PMM's write block and the monitoring they turned off
// become the new one's in the transaction that starts it, so nothing gets in between.
func restoreRunBeforeLocks(tx *reform.TX, op *models.OmOperation) error {
	clusterID := pbmParamsOf(op).ClusterID
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	replaced, err := replaceableRestores(tx, clusterID, op.ID)
	if err != nil {
		return err
	}
	err = takeOverLogins(tx, clusterID, op.ID)
	if err != nil {
		return err
	}
	for _, id := range replaced {
		_, err = tx.Exec("UPDATE om_operations SET status = $1, superseded_by = $2, version = version + 1 WHERE id = $3",
			models.OmOperationAbandoned, op.ID, id)
		if err != nil {
			return fmt.Errorf("failed to replace restore %s: %w", id, err)
		}
		err = finalizeTerminal(tx.Querier, id)
		if err != nil {
			return err
		}
	}
	if len(replaced) > 0 {
		err = clearOperationFailed(tx.Querier, clusterID)
		if err != nil {
			return err
		}
	}
	err = takeOverWriteBlock(tx, clusterID, op.ID, replaced)
	if err != nil {
		return err
	}
	return takeOverMonitoring(tx, clusterID, op.ID)
}

// takeOverWriteBlock makes PMM's write block of a cluster the new restore's, which also stays until a person lifts it when that
// holds for the restore it was for, or when that one is replaced and can have changed data.
func takeOverWriteBlock(tx *reform.TX, clusterID, operationID string, replaced []string) error {
	block, err := findWriteBlock(tx.Querier, clusterID)
	if err != nil || block == nil {
		return err
	}
	earlier, err := findRestore(tx.Querier, block.OperationID)
	if err != nil {
		return err
	}
	before, err := restoreProgressOf(earlier)
	if err != nil {
		return err
	}
	restore, err := findRestore(tx.Querier, operationID)
	if err != nil {
		return err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return err
	}
	progress.KeepBlock = before.KeepBlock || (slices.Contains(replaced, earlier.OperationID) && !earlier.Untouched())
	progress.LateSwitchUntil = before.LateSwitchUntil
	if block.OnSince == nil && (before.SwitchSent || before.PendingSwitchUntil != nil) {
		progress.PendingSwitchUntil, err = writeBlockSettled(tx, block)
		if err != nil {
			return err
		}
		if progress.PendingSwitchUntil == nil {
			progress.PendingSwitchUntil = new(time.Now().UTC().Add(writeBlockSettleFor))
		}
	}
	restore.Progress = encodeJSON(progress)
	err = tx.Update(restore)
	if err != nil {
		return fmt.Errorf("failed to take over whether the write block of restore %s stays: %w", earlier.OperationID, err)
	}
	block.OperationID = operationID
	err = tx.Update(block)
	if err != nil {
		return fmt.Errorf("failed to take over the write block of cluster %s: %w", clusterID, err)
	}
	return nil
}

// takeOverLogins passes on who could log in before the restore that left the cluster half done, as that one can have taken the
// logins that the next one is to bring back.
func takeOverLogins(tx *reform.TX, clusterID, operationID string) error {
	partly, err := clusterAttentionSince(tx.Querier, clusterID, AttentionRestoreIncomplete)
	if err != nil || partly == nil {
		return err
	}
	from, err := partlyRestoredBy(tx.Querier, clusterID, operationID)
	if err != nil || from == "" {
		return err
	}
	earlier, err := findRestore(tx.Querier, from)
	if err != nil {
		return err
	}
	before, err := restoreProgressOf(earlier)
	if err != nil || len(before.LoggedIn) == 0 {
		return err
	}
	restore, err := findRestore(tx.Querier, operationID)
	if err != nil {
		return err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return err
	}
	progress.LoggedIn, progress.Inherited = before.LoggedIn, true
	restore.Progress = encodeJSON(progress)
	err = tx.Update(restore)
	if err != nil {
		return fmt.Errorf("failed to take over the logins of restore %s: %w", from, err)
	}
	return nil
}

// takeOverMonitoring moves the monitoring agents that earlier restores of the cluster turned off to the new one.
func takeOverMonitoring(tx *reform.TX, clusterID, operationID string) error {
	rows, err := tx.SelectAllFrom(models.OmRestoreTable, "WHERE cluster_id = $1 AND (agents_off IS NOT NULL OR operation_id = $2)", clusterID, operationID)
	if err != nil {
		return fmt.Errorf("failed to list the restores of cluster %s: %w", clusterID, err)
	}
	var own *models.OmRestore
	var off []string
	for _, row := range rows {
		restore := row.(*models.OmRestore) //nolint:forcetypeassert
		ids, err := agentsOff(restore)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !slices.Contains(off, id) {
				off = append(off, id)
			}
		}
		if restore.OperationID == operationID {
			own = restore
			continue
		}
		restore.AgentsOff = nil
		err = tx.Update(restore)
		if err != nil {
			return fmt.Errorf("failed to hand over the monitoring of restore %s: %w", restore.OperationID, err)
		}
	}
	if own == nil || off == nil {
		return nil
	}
	own.AgentsOff = encodeJSON(off)
	err = tx.Update(own)
	if err != nil {
		return fmt.Errorf("failed to take over the monitoring of cluster %s: %w", clusterID, err)
	}
	return nil
}

// refuseOtherWork refuses a person's resume or abandon of a restore while other work counts on it as it is: a check for the next
// restore, that restore, or, for a resume, the lift of the write block.
func refuseOtherWork(tx *reform.TX, op *models.OmOperation, action ResolveAction) error {
	if op.StartedAt == nil && action == ResolveAbandon {
		return nil
	}
	clusterID := pbmParamsOf(op).ClusterID
	open, err := openPbmWorkBut(tx, clusterID, op.ID)
	if err != nil {
		return err
	}
	for _, work := range open {
		if action == ResolveAbandon && work.kind == allowWritesKind {
			continue
		}
		return busyClusterError(clusterID, work.kind+" operation", work.id, work.status)
	}
	return nil
}

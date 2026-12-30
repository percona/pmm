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
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// restoreRunKind restores a backup to its cluster.
const restoreRunKind = "restore.run"

// allowWritesKind lifts the block of application writes that PMM left on a cluster after a restore.
const allowWritesKind = "cluster.allow_writes"

// allowWritesStep lifts the block, on the replica set.
const allowWritesStep = "allow_writes"

// allowWritesApprovalWindow is how long the lift waits for its confirmation, as the restore cannot be ended meanwhile.
const allowWritesApprovalWindow = time.Hour

// allowWritesRetryAfter is how long PMM waits after a lift before it opens another one by itself.
const allowWritesRetryAfter = 5 * time.Minute

// restoreRunProfile is the scan profile of a restore, whose reading of a member's elevation the lift uses too.
const restoreRunProfile = restoreRunKind + "_check"

// Actions of the write_block host step.
const (
	writeBlockRead = "read"
	writeBlockOff  = "off"
)

// writeBlockModeOff is MongoDB's mode without a write block; the modes above it block.
const writeBlockModeOff = 1

// Reasons a write_block host step ends with.
const (
	writeBlockReasonUnavailable = "write_block_unavailable"
	writeBlockReasonFailed      = "write_block_failed"
	pbmReasonLoginFailed        = "login_failed"
	pbmReasonNoConnection       = "no_connection"
	pbmReasonClusterUnreadable  = "cluster_unreadable"
)

// writeBlockSettleFor is how long after the last step of a restore ended its switch of the write block can still reach the host.
const writeBlockSettleFor = 20 * time.Minute

// writeBlockByHand lifts a write block without PMM.
const writeBlockByHand = "db.adminCommand({ setUserWriteBlockMode: 1, global: false })"

// factPbmClusterWriteBlockMode is the cluster's write block mode a scan read, null when it could not.
const factPbmClusterWriteBlockMode = "pbm.cluster.write_block_mode"

// writeBlockLoginReasons are the reasons to try the write_block step again as PMM's automation user.
var writeBlockLoginReasons = []string{pbmReasonLoginFailed, pbmReasonNoConnection, writeBlockReasonUnavailable}

// writeBlockUntouchedReasons are the reasons a switch of the write block ends with when it surely changed nothing.
var writeBlockUntouchedReasons = []string{
	pbmReasonLoginFailed, pbmReasonNoConnection, writeBlockReasonUnavailable, restoreFindingNoPrimary, "no_mongosh", "no_tmpfs",
	"no_credentials",
}

// writeBlockLogin is who a write_block step logs in as instead of the backup agent's user.
type writeBlockLogin struct {
	Username   string `json:"username"`
	MongodPort uint16 `json:"mongod_port"`
}

// writeBlockResult is what a write_block step found and left; a mode is nil on a MongoDB that has none.
type writeBlockResult struct {
	ModeBefore *int `json:"mode_before"`
	Mode       *int `json:"mode"`
	CanSwitch  bool `json:"can_switch"`
	// AuthEnforced is a boolean, null when the step could not read it, and missing from an older PMM Extensions.
	AuthEnforced json.RawMessage `json:"auth_enforced"`
}

// partial reports whether a client that logs in may write past the block, as the cluster does not enforce authentication.
func (r writeBlockResult) partial() bool {
	return string(r.AuthEnforced) == "false"
}

// authUnread reports whether the step could not find out whether the cluster enforces authentication.
func (r writeBlockResult) authUnread() bool {
	enforced := string(r.AuthEnforced)
	return enforced != "true" && enforced != "false"
}

// blocksNow reports whether a mode a write_block step gave is one that blocks writes.
func blocksNow(mode *int) bool {
	return mode != nil && *mode != writeBlockModeOff
}

// AllowWritesKind returns the kind that lifts PMM's write block; it takes no lock, as a failed restore holds both.
func AllowWritesKind() OperationKind {
	return OperationKind{
		Kind:             allowWritesKind,
		AbandonOnFailure: true,
		Deadline:         pbmDeadline,
		ApprovalWindow:   allowWritesApprovalWindow,
		Attention:        AttentionPolicy{ExemptAll: true},
		AuthMethods:      []string{"admin"},
		ConfirmsFor:      func(trigger models.OmOperationTrigger) bool { return trigger == models.OmTriggerUser },
		LockSet:          func(*models.OmOperation) []LockResource { return nil },
		Steps: func(op *models.OmOperation) []StepPlan {
			return []StepPlan{pbmRunStep(pbmParamsOf(op), allowWritesStep)}
		},
		CheckSet: func(*models.OmOperation) CheckSet { return CheckSet{} },
		Subjects: func(*models.OmOperation) []CheckSubject { return nil },
	}
}

// AllowWrites records an operation that, once confirmed, lifts the write block PMM left on a cluster, or returns the one
// already open; it is admin-only.
func (s *Service) AllowWrites(ctx context.Context, req *omv1.AllowWritesRequest) (*omv1.AllowWritesResponse, error) {
	clusterID := req.GetClusterId()
	var operationID string
	mayBeWriting := false
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := findPbmCluster(tx, clusterID)
		if err != nil {
			return err
		}
		block, err := findWriteBlock(tx.Querier, clusterID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		if block == nil {
			return status.Errorf(codes.FailedPrecondition, "PMM does not block writes on cluster %s", clusterID)
		}
		restore, _, err := getOperation(tx.Querier, block.OperationID)
		if err != nil {
			return operationReadError(err)
		}
		record, err := findRestore(tx.Querier, block.OperationID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		unsettled, err := abandonedUnsettled(tx.Querier, clusterID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		mayBeWriting = !record.Settled() || unsettled != ""
		operationID, err = openAllowWrites(tx.Querier, clusterID)
		if err != nil || operationID != "" {
			return err
		}
		err = refuseAllowWrites(tx, clusterID)
		if err != nil {
			return err
		}
		operationID, err = recordPbmOperation(tx, allowWritesKind, models.OmTriggerUser, pbmParamsOf(restore), pbmDeadline)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &omv1.AllowWritesResponse{OperationId: operationID, RestoreMayBeWriting: mayBeWriting}, nil
}

// openAllowWrites returns the cluster's open lift of a write block, or empty when there is none.
func openAllowWrites(q *reform.Querier, clusterID string) (string, error) {
	var id string
	err := q.QueryRow("SELECT id FROM om_operations WHERE cluster_id = $1 AND kind = $2 "+
		"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned') LIMIT 1", clusterID, allowWritesKind).Scan(&id)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", status.Errorf(codes.Internal, "failed to look for an open lift of the write block: %s", err)
	}
	return id, nil
}

// refuseAllowWrites refuses while anything but a failed restore works on the cluster, and locks that restore's row, so
// that nobody resumes or ends it meanwhile.
func refuseAllowWrites(tx *reform.TX, clusterID string) error {
	var id, kind string
	var opStatus models.OmOperationStatus
	err := tx.QueryRow("SELECT id, kind, status FROM om_operations o WHERE cluster_id = $1 "+
		"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned') AND NOT (kind = $2 AND status = 'failed') "+
		"AND (kind = $2 OR kind = ANY($3) OR EXISTS (SELECT 1 FROM om_locks l WHERE l.operation_id = o.id AND l.resource_id = $1::text "+
		"AND l.mode = 'exclusive')) LIMIT 1", clusterID, restoreRunKind, pq.Array(pbmKinds)).Scan(&id, &kind, &opStatus)
	if err == nil {
		return busyClusterError(clusterID, kind+" operation", id, opStatus)
	}
	if !errors.Is(err, reform.ErrNoRows) {
		return status.Errorf(codes.Internal, "failed to look for the cluster's open operations: %s", err)
	}
	_, err = tx.Exec("SELECT 1 FROM om_operations WHERE cluster_id = $1 AND kind = $2 AND status = 'failed' FOR UPDATE",
		clusterID, restoreRunKind)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to lock the failed restore: %s", err)
	}
	return nil
}

// findWriteBlock returns PMM's write block of a cluster, or nil when PMM has none there.
func findWriteBlock(q *reform.Querier, clusterID string) (*models.OmWriteBlock, error) {
	block := &models.OmWriteBlock{}
	err := q.FindByPrimaryKeyTo(block, clusterID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the write block of cluster %s: %w", clusterID, err)
	}
	return block, nil
}

// writeBlockState returns what PMM knows of its write block on a cluster, nil for none.
func writeBlockState(block *models.OmWriteBlock) omv1.WriteBlockState {
	switch {
	case block == nil:
		return omv1.WriteBlockState_WRITE_BLOCK_STATE_OFF
	case block.OnSince == nil:
		return omv1.WriteBlockState_WRITE_BLOCK_STATE_UNKNOWN
	}
	return omv1.WriteBlockState_WRITE_BLOCK_STATE_ON
}

// refuseWriteBlocked refuses to give up a cluster on which PMM's write block is still on, as only PMM knows that it is its own.
func refuseWriteBlocked(tx *reform.TX, clusterID string) error {
	block, err := findWriteBlock(tx.Querier, clusterID)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if block == nil {
		return nil
	}
	if block.OnSince == nil {
		err = refuseLateSwitch(tx, block)
		if err != nil {
			return err
		}
	}
	return status.Errorf(codes.FailedPrecondition,
		"PMM's write block is on for cluster %s since a restore; allow writes first", clusterID)
}

// refuseLateSwitch says what to wait for while a restore's switch of a write block can still reach the host.
func refuseLateSwitch(tx *reform.TX, block *models.OmWriteBlock) error {
	settled, err := writeBlockSettled(tx, block)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if settled != nil && !settled.After(time.Now()) {
		return nil
	}
	restore, _, err := getOperation(tx.Querier, block.OperationID)
	if err != nil {
		return operationReadError(err)
	}
	until := "20 minutes after the restore ends"
	if settled != nil {
		until = settled.UTC().Format(time.RFC3339)
	}
	text := fmt.Sprintf("restore %s was about to block the writes of applications on cluster %s, and the block can still take effect late; "+
		"PMM waits for that until %s", block.OperationID, block.ClusterID, until)
	if restore.Status == models.OmOperationFailed {
		text += "; resume or abandon the failed restore first"
	}
	return status.Error(codes.FailedPrecondition, text)
}

// writeBlockSettled returns the time after which the switch of a write block cannot reach the host, nil while that is not known.
func writeBlockSettled(tx *reform.TX, block *models.OmWriteBlock) (*time.Time, error) {
	restore, err := findRestore(tx.Querier, block.OperationID)
	if err != nil {
		return nil, err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return nil, err
	}
	known := later(progress.PendingSwitchUntil, progress.LateSwitchUntil)
	if known != nil && !progress.SwitchSent {
		return known, nil
	}
	// A failed restore has no end of its own while it can be resumed, but its steps have.
	var ended *time.Time
	err = tx.QueryRow("SELECT CASE WHEN EXISTS (SELECT 1 FROM om_operation_steps WHERE operation_id = o.id "+
		"AND status IN ('dispatching', 'running', 'unknown')) THEN o.finished_at "+
		"ELSE COALESCE((SELECT MAX(finished_at) FROM om_operation_steps WHERE operation_id = o.id), o.finished_at) END "+
		"FROM om_operations o WHERE o.id = $1", block.OperationID).Scan(&ended)
	if err != nil {
		return nil, fmt.Errorf("failed to read when restore %s ended: %w", block.OperationID, err)
	}
	if ended == nil {
		return nil, nil //nolint:nilnil
	}
	return new(ended.Add(writeBlockSettleFor)), nil
}

// later returns the later of two times, either of which may be unknown.
func later(a, b *time.Time) *time.Time {
	if a == nil || (b != nil && b.After(*a)) {
		return b
	}
	return a
}

// forgetWriteBlock records that PMM's write block of a cluster is off.
func forgetWriteBlock(tx *reform.TX, clusterID string) error {
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM om_write_blocks WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to forget the write block of cluster %s: %w", clusterID, err)
	}
	return clearOnCluster(tx.Querier, clusterID, AttentionWritesBlocked)
}

// forgetLiftedBlock forgets a write block that a lift switched off, but not one that its restore's switch can still turn on.
func forgetLiftedBlock(tx *reform.TX, clusterID string) error {
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	block, err := findWriteBlock(tx.Querier, clusterID)
	if err != nil || block == nil {
		return err
	}
	if block.OnSince == nil {
		_, err = letBlockGo(tx, block.OperationID)
		if err != nil {
			return err
		}
		return settleIntendedBlock(tx, block, time.Now(), false)
	}
	return forgetSeenBlock(tx, block, time.Now())
}

// letBlockGo records that the write block of a restore does not have to stay, as it was lifted, and returns the restore's progress.
func letBlockGo(tx *reform.TX, operationID string) (*restoreProgress, error) {
	restore, err := findRestore(tx.Querier, operationID)
	if err != nil {
		return nil, err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil || !progress.KeepBlock {
		return progress, err
	}
	progress.KeepBlock = false
	restore.Progress = encodeJSON(progress)
	err = tx.Update(restore)
	if err != nil {
		return nil, fmt.Errorf("failed to record that the write block of restore %s was lifted: %w", operationID, err)
	}
	return progress, nil
}

// forgetSeenBlock forgets a write block that was on and is off at a time, unless a switch without an answer can still
// turn it on, for which its record stays as one that PMM has not seen on.
func forgetSeenBlock(tx *reform.TX, block *models.OmWriteBlock, at time.Time) error {
	progress, err := letBlockGo(tx, block.OperationID)
	if err != nil {
		return err
	}
	settled := progress.LateSwitchUntil
	unanswered := progress.SwitchSent || progress.PendingSwitchUntil != nil
	if unanswered {
		settled, err = writeBlockSettled(tx, block)
		if err != nil {
			return err
		}
	}
	if (settled == nil && !unanswered) || (settled != nil && at.After(*settled)) {
		return forgetWriteBlock(tx, block.ClusterID)
	}
	block.IntendedAt, block.OnSince = at, nil
	err = tx.Update(block)
	if err != nil {
		return fmt.Errorf("failed to keep the record of the write block of cluster %s: %w", block.ClusterID, err)
	}
	return clearOnCluster(tx.Querier, block.ClusterID, AttentionWritesBlocked)
}

// runAllowWritesStep lifts PMM's write block; one that is gone already leaves nothing to do.
func (e *pbmStepExecutor) runAllowWritesStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	block, err := findWriteBlock(e.db.Querier, params.ClusterID)
	if err != nil {
		return "", nil, err
	}
	if block == nil {
		return pbmStepResult(StepResultOk, ref)
	}
	kind, found, err := e.writeBlock(ctx, idempotencyKey, epoch, params, &ref, writeBlockOff)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return pbmStepResult(kind, ref)
	}
	err = e.inTransaction(ctx, func(tx *reform.TX) error { return forgetLiftedBlock(tx, params.ClusterID) })
	if err != nil {
		return "", nil, err
	}
	return pbmStepResult(StepResultOk, ref)
}

// writeBlock reads or switches the cluster's write block as the backup agent's user, and as PMM's automation user when
// that one cannot; without a result the returned kind is the step's.
func (e *pbmStepExecutor) writeBlock(
	ctx context.Context, key string, epoch int64, params pbmParams, ref *pbmStepRef, action string,
) (StepResultKind, *writeBlockResult, error) {
	req := extensionsPbmHostStepRequest{StepKind: pbmHostStepWriteBlock, Params: extensionsPbmHostStepParams{Action: action}}
	if ref.Automation {
		password, err := e.automationPassword(params)
		if err != nil {
			return "", nil, err
		}
		req.Params.Login, req.Secret = &writeBlockLogin{Username: params.AutomationUsername}, &password
	}
	kind, found, err := e.readBackup(ctx, key, epoch, params, ref, req, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if found != nil {
		return kind, found.WriteBlock, nil
	}
	if ref.SubmissionID == "" && !ref.Automation && params.AutomationSecretID != "" && slices.Contains(writeBlockLoginReasons, ref.Reason) {
		ref.Automation, ref.FailedReads, ref.ReadAt, ref.FailingSince, ref.Reason = true, 0, nil, nil, ""
		return StepResultTimedOut, nil, nil
	}
	return kind, nil, nil
}

// reconcileWriteBlocks compares PMM's write blocks with the mode the latest scan read: it forgets one a person lifted, and
// raises writes_blocked for one that is on while no restore runs, which the end of a restore raised already if PMM saw it on.
func (s *ScanScheduler) reconcileWriteBlocks(ctx context.Context) {
	if s.reader == nil {
		return
	}
	rows, err := s.db.SelectAllFrom(models.OmWriteBlockTable, "")
	if err != nil {
		s.l.WithError(err).Warn("failed to list the write blocks")
		return
	}
	for _, row := range rows {
		clusterID := row.(*models.OmWriteBlock).ClusterID //nolint:forcetypeassert
		err = s.reconcileWriteBlock(ctx, clusterID)
		if err != nil {
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to reconcile a write block")
		}
	}
}

// reconcileWriteBlock settles one cluster's write block from a read made after PMM last changed it.
func (s *ScanScheduler) reconcileWriteBlock(ctx context.Context, clusterID string) error {
	facts, _, err := s.reader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return err
	}
	mode, known := facts[factPbmClusterWriteBlockMode].(float64)
	at, read := factTime(facts, factPbmClusterAttemptedAt)
	return s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := lockBackupRecords(tx, clusterID)
		if err != nil {
			return err
		}
		block, err := findWriteBlock(tx.Querier, clusterID)
		if err != nil || block == nil {
			return err
		}
		var running bool
		err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations WHERE cluster_id = $1 AND kind = $2 AND status = 'running')",
			clusterID, restoreRunKind).Scan(&running)
		if err != nil {
			return fmt.Errorf("failed to look for a running restore: %w", err)
		}
		if running {
			return nil
		}
		if !known || !read {
			if block.OnSince == nil {
				return nil
			}
			// PMM switched it on, and nothing says that it is off.
			return raiseOnCluster(tx.Querier, clusterID, AttentionWritesBlocked, *block.OnSince)
		}
		if block.OnSince == nil {
			return settleIntendedBlock(tx, block, at, mode != writeBlockModeOff)
		}
		switch {
		case !at.After(*block.OnSince):
			return nil
		case mode == writeBlockModeOff:
			return forgetSeenBlock(tx, block, at)
		}
		return raiseOnCluster(tx.Querier, clusterID, AttentionWritesBlocked, *block.OnSince)
	})
}

// writesBlockedElsewhere reports whether a current scan read a write block that is not PMM's; one that began before PMM's last
// restore or lift ended may have read PMM's own.
func writesBlockedElsewhere(q *reform.Querier, clusterID string, facts map[string]any, now time.Time) (bool, error) {
	mode, known := facts[factPbmClusterWriteBlockMode].(float64)
	at, read := factTime(facts, factPbmClusterAttemptedAt)
	if !known || !read || mode == writeBlockModeOff || now.Sub(at) > pbmStaleAfter {
		return false, nil
	}
	var own bool
	err := q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_write_blocks WHERE cluster_id = $1) OR EXISTS (SELECT 1 FROM om_operations "+
		"WHERE cluster_id = $1 AND kind IN ($2, $3) AND (status IN ('queued', 'running', 'cancelling') OR finished_at >= $4))",
		clusterID, restoreRunKind, allowWritesKind, at).Scan(&own)
	if err != nil {
		return false, fmt.Errorf("failed to look for PMM's write block on cluster %s: %w", clusterID, err)
	}
	return !own, nil
}

// settleIntendedBlock settles a write block that PMM meant to switch on and has not seen on, from a read at a time.
func settleIntendedBlock(tx *reform.TX, block *models.OmWriteBlock, at time.Time, on bool) error {
	if !at.After(block.IntendedAt) {
		return nil
	}
	if on {
		block.OnSince = &at
		err := tx.Update(block)
		if err != nil {
			return fmt.Errorf("failed to record the write block of cluster %s: %w", block.ClusterID, err)
		}
		return raiseOnCluster(tx.Querier, block.ClusterID, AttentionWritesBlocked, at)
	}
	settled, err := writeBlockSettled(tx, block)
	if err != nil {
		return err
	}
	if settled == nil || !at.After(*settled) {
		return nil
	}
	return forgetWriteBlock(tx, block.ClusterID)
}

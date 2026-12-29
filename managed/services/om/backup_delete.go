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
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// backupDeleteKind deletes one backup from a managed cluster's storage.
const backupDeleteKind = "backup.delete"

// backupTypeIncremental is the type of a backup that others may build on.
const backupTypeIncremental = "incremental"

// backupDeletableTypes are the types of the backups that no other backup needs.
var backupDeletableTypes = []string{backupTypeLogical, "physical", "external"}

// backupDeleteWait bounds how long a delete waits for PBM to stop listing the backup.
const backupDeleteWait = 10 * time.Minute

// backupDeleteBegins is how long PBM may take to begin a delete that was sent.
const backupDeleteBegins = time.Minute

// Steps of a delete, each on the replica set.
const (
	backupDeleteCheckStep  = "backup_delete_check"
	backupDeleteStep       = "backup_delete"
	backupDeleteVerifyStep = "backup_delete_verify"
)

// Reasons a delete ends with.
const (
	backupReasonStillRunning     = "backup_running"
	backupReasonPitrBase         = "pitr_base"
	backupReasonDeleteRefused    = "delete_refused"
	backupReasonNotDeleted       = "delete_not_done"
	backupReasonDeleteRunning    = "delete_still_running"
	backupReasonRecordChanged    = "backup_record_changed"
	backupReasonNotDeletableType = "backup_type_changed"
	backupReasonNewerGone        = "newer_backup_gone"
	backupReasonKept             = "backup_kept"
)

// backupRefusedReasons are the reasons a delete fails with when PBM refuses the backup, however often it was sent.
var backupRefusedReasons = []string{
	backupReasonStillRunning, backupReasonPitrBase, backupReasonDeleteRefused, pbmReasonNotConfigured,
}

// backupNotSentReasons are the reasons that prove only that this send deleted nothing: an earlier one may be what PBM is
// busy with, or have ended.
var backupNotSentReasons = []string{pbmReasonPbmBusy, "no_connection", "no_tmpfs"}

// pbmRunningDelete is the running operation type PBM reports while it deletes backups.
const pbmRunningDelete = "delete"

// backupDeleteParams is a delete's sealed plan: the record and the name PBM knows the backup by.
type backupDeleteParams struct {
	BackupID string `json:"backup_id"`
	Name     string `json:"name"`
	// ReliesOn are the names of the newer backups for which the clock deletes this one.
	ReliesOn []string `json:"relies_on,omitempty"`
}

// BackupDeleteKind returns the kind that checks what PBM lists one backup as, deletes it through one member and waits
// until PBM no longer lists it, holding only the cluster's backup lock.
func BackupDeleteKind() OperationKind {
	return OperationKind{
		Kind:           backupDeleteKind,
		Resumable:      true,
		Deadline:       pbmDeadline,
		Attention:      AttentionPolicy{ExemptAll: true},
		AuthMethods:    []string{"admin"},
		LockSet:        pbmLockSet,
		Steps:          backupDeleteSteps,
		CheckSet:       func(op *models.OmOperation) CheckSet { return pbmConfigureCheckSet(pbmParamsOf(op)) },
		Subjects:       pbmSubjects,
		ReopenOnResume: backupDeleteReopenOnResume,
		BeforeResolve:  backupDeleteBeforeResolve,
		OnSucceeded:    backupDeleteOnSucceeded,
		OnFailed:       backupDeleteOnFailed,
		OnTerminal:     backupDeleteOnTerminal,
	}
}

// backupDeleteSteps checks the backup in PBM's list, deletes it, reads PBM until the backup is gone, then reads the backup
// state again.
func backupDeleteSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	return []StepPlan{
		pbmRunStep(params, backupDeleteCheckStep), pbmRunStep(params, backupDeleteStep), pbmRunStep(params, backupDeleteVerifyStep),
		pbmRunStep(params, pbmRefreshStep),
	}
}

// backupDeleteReopenOnResume checks the backup again whenever the delete is sent again, which it is too when the wait for
// it failed, as PBM may have deleted nothing.
func backupDeleteReopenOnResume(q *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
	var verified models.OmStepStatus
	err := q.QueryRow("SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1",
		op.ID, backupDeleteVerifyStep).Scan(&verified)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%s %s: failed to read the verify step: %w", op.Kind, op.ID, err)
	}
	if verified != "" && verified != models.OmStepFailed {
		return nil, nil
	}
	params := pbmParamsOf(op)
	keys := []StepKey{pbmRunStep(params, backupDeleteCheckStep).stepKey()}
	if verified == models.OmStepFailed {
		keys = append(keys, pbmRunStep(params, backupDeleteStep).stepKey())
	}
	return keys, nil
}

// backupDeleteBeforeResolve locks the cluster before a person's action locks the delete, as whoever ends a delete for a new
// backup does.
func backupDeleteBeforeResolve(tx *reform.TX, op *models.OmOperation, _ ResolveAction) error {
	return lockBackupRecords(tx, pbmParamsOf(op).ClusterID)
}

// backupDeleteOnSucceeded marks the record deleted, which keeps it out of the list until PBM lists the backup again, and
// drops its restore checks.
func backupDeleteOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	err := changeDeletedBackup(tx, op, func(backup *models.OmBackup) {
		backup.Status, backup.DeletedAt, backup.MissingSince = models.OmBackupDeleted, new(models.Now()), nil
	})
	if err != nil {
		return err
	}
	return dropOrphanedRestoreChecks(tx, pbmParamsOf(op).ClusterID)
}

// backupDeleteOnFailed keeps the record held, as a resume can still delete the backup, and marks it when the delete was sent.
func backupDeleteOnFailed(tx *reform.TX, op *models.OmOperation) error {
	return changeDeletedBackup(tx, op, func(*models.OmBackup) {})
}

// backupDeleteOnTerminal frees the record of a delete that was given up; one that was sent leaves its mark on it.
func backupDeleteOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	return changeDeletedBackup(tx, op, func(backup *models.OmBackup) { backup.DeleteOperationID = nil })
}

// changeDeletedBackup changes the record a delete holds, under the cluster's lock, and marks it when the delete may have
// removed files of the backup.
func changeDeletedBackup(tx *reform.TX, op *models.OmOperation, change func(*models.OmBackup)) error {
	params := pbmParamsOf(op)
	if params.Delete == nil {
		return fmt.Errorf("%s %s: no sealed backup", op.Kind, op.ID)
	}
	err := lockBackupRecords(tx, params.ClusterID)
	if err != nil {
		return err
	}
	backup, err := models.FindOmBackupByID(tx.Querier, params.Delete.BackupID)
	if err != nil {
		return fmt.Errorf("%s %s: failed to read the backup's record: %w", op.Kind, op.ID, err)
	}
	change(backup)
	var reached bool
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operation_steps s WHERE s.operation_id = $1 AND s.step = $2 AND "+backupDeleteReached+")",
		op.ID, backupDeleteStep).Scan(&reached)
	if err != nil {
		return fmt.Errorf("%s %s: failed to read the delete step: %w", op.Kind, op.ID, err)
	}
	if reached {
		err = setBackupWarning(backup, backupWarningDeleteSent, true)
		if err != nil {
			return err
		}
	}
	return saveBackup(tx, backup)
}

// DeleteBackup records a checking operation that deletes a backup from its cluster's storage, or returns the one already
// open for it; it is admin-only.
func (s *Service) DeleteBackup(ctx context.Context, req *omv1.DeleteBackupRequest) (*omv1.DeleteBackupResponse, error) {
	operationID, err := s.startDelete(ctx, req.GetBackupId(), models.OmTriggerUser, func(*reform.TX) ([]string, error) { return nil, nil })
	if err != nil {
		return nil, err
	}
	return &omv1.DeleteBackupResponse{OperationId: operationID}, nil
}

// startDelete records a checking operation that deletes a backup, or returns the one already open for it; check can refuse it
// once the cluster is locked, and returns the newer backups that PBM must still list.
func (s *Service) startDelete(
	ctx context.Context, backupID string, trigger models.OmOperationTrigger, check func(*reform.TX) ([]string, error),
) (string, error) {
	var existing, clusterID string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, backup, err := refuseBackupDelete(tx, s.settingsRegistry, backupID)
		if err != nil {
			return err
		}
		existing, clusterID = pointer.GetString(backup.DeleteOperationID), backup.ClusterID
		return nil
	})
	if err != nil || existing != "" {
		return existing, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return "", err
	}
	var operationID string
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, backup, err := refuseBackupDelete(tx, s.settingsRegistry, backupID)
		if err != nil {
			return err
		}
		if backup.DeleteOperationID != nil {
			operationID = *backup.DeleteOperationID
			return nil
		}
		reliesOn, err := check(tx)
		if err != nil {
			return err
		}
		params, err := sealPbmAgents(tx, cluster, targets, backupNotDeletableError(cluster.ID))
		if err != nil {
			return err
		}
		params.Delete = &backupDeleteParams{BackupID: backup.ID, Name: backup.Name, ReliesOn: reliesOn}
		operationID, err = recordPbmOperation(tx, backupDeleteKind, trigger, params, pbmDeadline)
		if err != nil {
			return err
		}
		backup.DeleteOperationID = &operationID
		err = saveBackup(tx, backup)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return operationID, nil
}

// refuseBackupDelete locks the backup's cluster and refuses a backup PMM cannot delete; one an open delete holds is
// returned with that delete's id.
func refuseBackupDelete(
	tx *reform.TX, reg *models.OmSettingsRegistry, backupID string,
) (*models.OmCluster, *models.OmBackup, error) {
	backup, err := findListedBackup(tx.Querier, backupID)
	if err != nil {
		return nil, nil, err
	}
	cluster, err := findPbmCluster(tx, backup.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	// Read again under the cluster's lock, which every writer of its records holds.
	backup, err = findListedBackup(tx.Querier, backupID)
	if err != nil {
		return nil, nil, err
	}
	_, err = refuseBackupOff(tx.Querier, reg, cluster.ID, backupNotDeletableError(cluster.ID))
	if err != nil || backup.DeleteOperationID != nil {
		return cluster, backup, err
	}
	configuredAt, err := pbmConfiguredAt(tx.Querier, cluster.ID)
	if err != nil {
		return nil, nil, status.Error(codes.Internal, err.Error())
	}
	_, err = openPbmOperation(tx, cluster.ID, "")
	if err != nil {
		return nil, nil, err
	}
	err = refusePbmBusyCluster(tx, cluster.ID)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case backup.Status == models.OmBackupRunning:
		return nil, nil, status.Errorf(codes.FailedPrecondition, "backup %s is still running", backup.Name)
	case configuredAt == nil:
		return nil, nil, status.Errorf(codes.FailedPrecondition, "PBM on cluster %s has no backup storage applied yet", cluster.ID)
	case backup.Status == models.OmBackupMissing:
		return nil, nil, status.Errorf(codes.FailedPrecondition, "PBM does not list backup %s in the cluster's storage", backup.Name)
	case backup.LastSeenAt == nil || !backup.LastSeenAt.After(*configuredAt):
		return nil, nil, status.Errorf(codes.FailedPrecondition, "PMM has not seen backup %s since the backup settings of cluster %s "+
			"changed; the next scan checks it", backup.Name, cluster.ID)
	case backup.BackupType == backupTypeIncremental:
		return nil, nil, status.Errorf(codes.FailedPrecondition, "backup %s is incremental, and PBM deletes an incremental "+
			"backup together with every backup that builds on it, so PMM does not delete it", backup.Name)
	}
	err = refuseSharedFoundBackup(tx, backup, backupSharedNotDeleted)
	if err != nil {
		return nil, nil, enactError(err)
	}
	return cluster, backup, nil
}

// backupSharedNotDeleted is what PMM does with a found backup that may be another cluster's instead of deleting it.
const backupSharedNotDeleted = "does not delete it; delete it with the pbm CLI if it is this cluster's"

// refuseSharedFoundBackup refuses, with a pbmRefusalError that ends with what PMM does instead, a backup PMM did not take
// while a location PBM on its cluster can work on overlaps one of another cluster, whose backup it may be.
func refuseSharedFoundBackup(tx *reform.TX, backup *models.OmBackup, instead string) error {
	if backup.Origin != models.OmBackupFound {
		return nil
	}
	err := lockBackupLocations(tx.Querier)
	if err != nil {
		return err
	}
	own, locations, err := ownAndAllLocations(tx.Querier, backup.ClusterID)
	if err != nil {
		return err
	}
	for _, location := range own {
		other := sharedLocation(backup.ClusterID, location.storage, locations)
		if other != nil {
			return &pbmRefusalError{reason: pbmReasonLocationShared, text: fmt.Sprintf(
				"PMM cannot tell which cluster backup %s belongs to, as the storage path of cluster %s overlaps a path of %s so PMM %s",
				backup.Name, backup.ClusterID, other.owner(), instead)}
		}
	}
	return nil
}

// pbmConfiguredAt returns when PMM last changed the configuration of a cluster's backup agent, or nil when none it
// applied is in place.
func pbmConfiguredAt(q *reform.Querier, clusterID string) (*time.Time, error) {
	state, err := currentAcceptedState(q, clusterID)
	if err != nil || state == nil || state.Backup.Config == nil || state.Backup.Config.AppliedAt == nil {
		return nil, err
	}
	at := *state.Backup.Config.AppliedAt
	var ended sql.NullTime
	err = q.QueryRow("SELECT max(o.finished_at) FROM om_operations o WHERE o.cluster_id = $1 AND o.kind = $2 "+
		"AND EXISTS (SELECT 1 FROM om_operation_steps p WHERE p.operation_id = o.id AND p.step = $3)",
		clusterID, pbmConfigureKind, pbmConfigApplyStep).Scan(&ended)
	if err != nil {
		return nil, fmt.Errorf("failed to read when PBM was configured: %w", err)
	}
	if ended.Valid && ended.Time.After(at) {
		at = ended.Time.UTC()
	}
	return &at, nil
}

// findListedBackup returns a backup's record unless PMM deleted the backup.
func findListedBackup(q *reform.Querier, backupID string) (*models.OmBackup, error) {
	notFound := status.Errorf(codes.NotFound, "backup %s was not found", backupID)
	if !models.IsUUID(backupID) {
		return nil, notFound
	}
	backup, err := models.FindOmBackupByID(q, backupID)
	if errors.Is(err, models.ErrNotFound) || (err == nil && backup.DeletedAt != nil) {
		return nil, notFound
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return backup, nil
}

// backupNotDeletableError refuses a delete on a cluster PMM has not installed the backup agent on.
func backupNotDeletableError(clusterID string) error {
	return status.Errorf(codes.FailedPrecondition,
		"backups of cluster %s can be deleted only once PMM has installed PBM on it", clusterID)
}

// runBackupDeleteCheckStep reads what PBM lists and passes only a backup of a type that stands alone, or one that an
// earlier delete of this operation may have removed.
func (e *pbmStepExecutor) runBackupDeleteCheckStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Delete == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	ref.Backup = params.Delete.Name
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return pbmStepResult(kind, ref)
	}
	i := slices.IndexFunc(found.Snapshots, func(snapshot backupSnapshot) bool { return snapshot.Name == ref.Backup })
	sent := false
	if i < 0 {
		sent, err = e.deleteSent()
		if err != nil {
			return "", nil, err
		}
	}
	switch {
	case !found.Configured:
		ref.Reason = pbmReasonNotConfigured
	case backupListChanging(found) && !found.Running.Stalled:
		return pbmStepResult(StepResultTimedOut, ref)
	case backupListChanging(found):
		ref.Reason = pbmReasonResyncStalled
	case sent:
		// The verify step waits for a delete that PBM still runs.
		ref.Gone = true
	case backupPbmBusy(found) != "":
		ref.Reason = backupPbmBusy(found)
	case backupIsStalled(found, ref.Backup) && !countStall(&ref, true):
		// An agent that is only slow may still write to the backup.
		return pbmStepResult(StepResultTimedOut, ref)
	case i < 0:
		ref.Reason = backupReasonMissing
	case !slices.Contains(backupDeletableTypes, found.Snapshots[i].Type):
		ref.Reason = backupReasonNotDeletableType
	case !listsDone(found, params.Delete.ReliesOn):
		ref.Reason = backupReasonNewerGone
	}
	if ref.Reason != "" {
		kind = StepResultFailed
	}
	return pbmStepResult(kind, ref)
}

// listsDone reports whether PBM lists each of the backups as done.
func listsDone(found *pbmHostStepResult, names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool {
		return !slices.ContainsFunc(found.Snapshots, func(snapshot backupSnapshot) bool {
			return snapshot.Name == name && snapshot.Status == backupPbmDone
		})
	})
}

// deleteSent reports whether an ended attempt of the delete step may have reached PBM.
func (e *pbmStepExecutor) deleteSent() (bool, error) {
	var sent bool
	err := e.db.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operation_steps WHERE operation_id = $1 AND step = $2 "+
		"AND (result->'sent' IS NOT NULL OR result->>'send_lost' = 'true'))", e.op.ID, backupDeleteStep).Scan(&sent)
	if err != nil {
		return false, fmt.Errorf("%s %s: failed to read the delete step: %w", e.op.Kind, e.op.ID, err)
	}
	return sent, nil
}

// runBackupDeleteStep deletes the backup through one member of the cluster that owns it, unless an earlier send did, and
// fails only when no send can have deleted it, as the next step reads what PBM lists.
func (e *pbmStepExecutor) runBackupDeleteStep(
	ctx context.Context, stepID, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Delete == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	if ref.SubmissionID != "" {
		return e.observeDelete(ctx, params, ref)
	}
	if ref.Sent == nil {
		checked, err := e.endedStepRef(backupDeleteCheckStep, models.OmStepSucceeded)
		if err != nil {
			return "", nil, err
		}
		if checked.Gone {
			return pbmStepResult(StepResultOk, ref)
		}
	}
	if len(ref.Targets) == 0 {
		ref.Backup, ref.Targets = params.Delete.Name, e.stepTargets(ctx, params)
	}
	if len(ref.Targets) == 0 {
		return "", nil, fmt.Errorf("%s %s: no member to delete the backup through", e.op.Kind, e.op.ID)
	}
	member := params.Members[ref.Targets[ref.Dispatch%len(ref.Targets)]]
	measured, err := e.measuredElevation(ctx, member.MemberID)
	if err != nil {
		return "", nil, err
	}
	before := ref
	sent := backupSendRef{SentAt: time.Now().UTC()}
	if ref.Sent != nil {
		sent = *ref.Sent
	}
	sent.Sends++
	ref.Sent = &sent
	resent, owned := sent.Sends > 1, false
	err = e.inTransaction(ctx, func(tx *reform.TX) error {
		var err error
		owned, err = e.ownsBackup(tx, params, member)
		if err != nil || !owned {
			return err
		}
		backup, err := models.FindOmBackupByID(tx.Querier, params.Delete.BackupID)
		if err != nil {
			return err
		}
		err = refuseSharedFoundBackup(tx, backup, backupSharedNotDeleted)
		if err != nil {
			return err
		}
		if e.op.Trigger == models.OmTriggerPolicy {
			err = refuseKeptBackup(tx, backup)
			if err != nil {
				return err
			}
		}
		return e.recordStepRef(tx.Querier, stepID, ref)
	})
	refusal, refused := errors.AsType[*pbmRefusalError](err)
	refusedFor := ""
	switch {
	case refused:
		refusedFor = refusal.reason
	case err != nil:
		return "", nil, err
	case !owned:
		refusedFor = backupReasonRecordChanged
	}
	if refusedFor != "" {
		ref.Reason = refusedFor
		if resent || ref.SendLost {
			return pbmStepResult(StepResultOk, ref)
		}
		ref.Sent = nil
		return pbmStepResult(StepResultFailed, ref)
	}
	sending := ref
	kind, err := e.submitBackupStep(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepDeleteBackup, Measured: measured, Params: extensionsPbmHostStepParams{Name: params.Delete.Name},
	})
	if err != nil {
		return "", nil, e.forgetUnsent(stepID, sending, before, err)
	}
	if ref.SubmissionID == "" {
		kind = refusedDelete(kind, &ref, before.Dispatch)
	}
	return pbmStepResult(kind, ref)
}

// refusedDelete keeps on the reference what the sends before one that om_backup refused may have done, and returns how
// the step ends: a refusal other than an absent member passes when one of them may have reached PBM.
func refusedDelete(kind StepResultKind, ref *pbmStepRef, dispatch int) StepResultKind {
	if ref.Reason == pbmReasonDispatchRefused {
		// The next step reads whether PBM got it.
		if kind == StepResultBlocked {
			return StepResultOk
		}
		return kind
	}
	resent, moved := ref.Sent.Sends > 1, ref.Dispatch != dispatch
	ref.SendLost = ref.SendLost || (resent && moved)
	if !resent || moved {
		ref.Sent = nil
	}
	unavailable := ref.Reason == hostStepRefusalTargetUnavailable || ref.Reason == pbmReasonNoAgentConnected
	if (resent || ref.SendLost) && !unavailable && kind != StepResultTimedOut {
		return StepResultOk
	}
	return kind
}

// observeDelete reads the outcome of a delete om_backup accepted, which covers every send under its key.
func (e *pbmStepExecutor) observeDelete(ctx context.Context, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	secret, err := e.scrubPassword(params)
	if err != nil {
		return "", nil, err
	}
	kind, reason, _, err := e.observeSubmission(ctx, ref.SubmissionID, secret)
	if err != nil {
		return "", nil, err
	}
	ref.Reason = reason
	unsent := kind == StepResultBlocked || slices.Contains(backupNotSentReasons, reason)
	if kind == StepResultFailed || kind == StepResultBlocked {
		if (unsent && ref.SendLost) || (!unsent && !slices.Contains(backupRefusedReasons, reason)) {
			kind = StepResultOk
		}
	}
	return pbmStepResult(kind, ref)
}

// ownsBackup reports whether the record the delete holds still names the backup and the member is still one, on its node,
// of the cluster that owns the record, under the cluster's lock.
func (e *pbmStepExecutor) ownsBackup(tx *reform.TX, params pbmParams, member pbmMember) (bool, error) {
	err := lockBackupRecords(tx, params.ClusterID)
	if err != nil {
		return false, err
	}
	var owned bool
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_backups b JOIN om_cluster_members m ON m.cluster_id = b.cluster_id "+
		"WHERE b.id = $1 AND b.name = $2 AND b.delete_operation_id = $3 AND b.deleted_at IS NULL "+
		"AND b.backup_type <> 'incremental' AND m.id = $4 AND m.node_id = $5 AND m.removed_at IS NULL)",
		params.Delete.BackupID, params.Delete.Name, e.op.ID, member.MemberID, member.NodeID).Scan(&owned)
	if err != nil {
		return false, fmt.Errorf("%s %s: failed to check who owns the backup: %w", e.op.Kind, e.op.ID, err)
	}
	return owned, nil
}

// ownedTargets returns the members of the targets that are still the cluster's, or none when the record is not.
func (e *pbmStepExecutor) ownedTargets(ctx context.Context, params pbmParams, targets []int) ([]int, error) {
	owned := make([]int, 0, len(targets))
	err := e.inTransaction(ctx, func(tx *reform.TX) error {
		for _, target := range targets {
			ok, err := e.ownsBackup(tx, params, params.Members[target])
			if err != nil {
				return err
			}
			if ok {
				owned = append(owned, target)
			}
		}
		return nil
	})
	return owned, err
}

// runBackupDeleteVerifyStep reads PBM through the cluster's members until it no longer lists the backup, since a delete
// may return before its end or after failing on the storage.
func (e *pbmStepExecutor) runBackupDeleteVerifyStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Delete == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	if ref.Since == nil {
		ref.Backup, ref.Since = params.Delete.Name, new(time.Now().UTC())
	}
	if len(ref.Targets) == 0 {
		ref.Targets = e.stepTargets(ctx, params)
	}
	owned, err := e.ownedTargets(ctx, params, ref.Targets)
	if err != nil {
		return "", nil, err
	}
	if len(owned) < len(ref.Targets) {
		// A read through a member that left may be of another cluster's PBM.
		ref.Targets, ref.SubmissionID = owned, ""
		ref.Dispatch++
	}
	if len(owned) == 0 {
		ref.Reason = backupReasonRecordChanged
		return pbmStepResult(StepResultFailed, ref)
	}
	age := time.Since(*ref.Since)
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, backupReadInterval(age), 0)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return pbmStepResult(kind, ref)
	}
	listed := slices.ContainsFunc(found.Snapshots, func(snapshot backupSnapshot) bool { return snapshot.Name == ref.Backup })
	if found.Configured && found.Running == nil && !ref.StalledDelete && age >= backupDeleteBegins {
		ref.DeleteOver = true
	}
	over := countStall(&ref, listed && backupPbmBusy(found) == "")
	switch {
	case !found.Configured:
		ref.Reason, kind = pbmReasonNotConfigured, StepResultFailed
	case backupListChanging(found) && found.Running.Stalled && age >= backupDeleteWait:
		ref.Reason, kind = pbmReasonResyncStalled, StepResultFailed
	case backupListChanging(found):
		kind = StepResultTimedOut
	case listed && (over || age >= backupDeleteWait):
		ref.Reason, kind = backupReasonNotDeleted, StepResultFailed
	case listed:
		kind = StepResultTimedOut
	case found.Running == nil || found.Running.Type != pbmRunningDelete:
	case age >= backupDeleteWait:
		ref.Reason, kind = backupReasonDeleteRunning, StepResultFailed
	default:
		// One delete by hand removes several backups, so PBM may drop this one from its list long before it ends.
		kind = StepResultTimedOut
	}
	return pbmStepResult(kind, ref)
}

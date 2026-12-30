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
	"fmt"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// backupRunKind takes a logical backup of a managed replica set.
const backupRunKind = "backup.run"

// backupTypeLogical is the backup type PMM takes.
const backupTypeLogical = "logical"

// backupRunDeadline bounds a backup's checking and running; a backup that stops making progress fails much sooner.
const backupRunDeadline = 6 * time.Hour

// Steps of a backup, each on the replica set.
const (
	backupPreflightStep = "backup_preflight"
	backupStartStep     = "backup_start"
	backupObserveStep   = "backup_observe"
	backupManifestStep  = "backup_manifest"
)

// backupRunParams is a backup's sealed plan: its type, the storage path the applied configuration keeps the cluster's
// backups at, and the policy rule whose retention it is kept by, if any.
type backupRunParams struct {
	Type   string `json:"type"`
	Prefix string `json:"prefix"`
	RuleID string `json:"rule_id,omitempty"`
}

// BackupRunKind returns the kind that takes a logical backup through one member, watches it to its end and records what
// it holds, holding only the cluster's backup lock; PBM finishes a backup that PMM stops watching.
func BackupRunKind() OperationKind {
	return OperationKind{
		Kind:        backupRunKind,
		Resumable:   true,
		Deadline:    backupRunDeadline,
		Attention:   AttentionPolicy{ExemptAll: true},
		AuthMethods: []string{"admin"},
		LockSet:     pbmLockSet,
		Steps:       backupRunSteps,
		CheckSet:    func(op *models.OmOperation) CheckSet { return pbmConfigureCheckSet(pbmParamsOf(op)) },
		Subjects:    pbmSubjects,
	}
}

// backupRunSteps checks PBM is ready, starts the backup, watches it to its end, records its namespaces, then reads the backup
// state again.
func backupRunSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	return []StepPlan{
		pbmRunStep(params, backupPreflightStep),
		pbmRunStep(params, backupStartStep),
		pbmRunStep(params, backupObserveStep),
		pbmRunStep(params, backupManifestStep),
		pbmRunStep(params, pbmRefreshStep),
	}
}

// backupStart is what a backup is started for.
type backupStart struct {
	// ruleID is the policy rule whose retention the backup is kept by, empty for none.
	ruleID string
	// run is the due time the backup is for, nil for a backup that a person asks for.
	run *models.OmBackupScheduleRun
	// now returns the time that counts for run.
	now func() time.Time
}

// RunBackup records a checking operation that takes a logical backup of a managed cluster, or returns the one already
// open; it is admin-only.
func (s *Service) RunBackup(ctx context.Context, req *omv1.RunBackupRequest) (*omv1.RunBackupResponse, error) {
	operationID, err := s.startBackup(ctx, req.GetClusterId(), backupStart{ruleID: req.GetRuleId()})
	if err != nil {
		return nil, err
	}
	return &omv1.RunBackupResponse{OperationId: operationID}, nil
}

// startBackup records a checking operation that takes a logical backup of a managed cluster, or returns the one already
// open for the same purpose; a scheduled one ends the failed backup and delete that are still open.
func (s *Service) startBackup(ctx context.Context, clusterID string, start backupStart) (string, error) {
	var existing string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		_, existing, _, err = refuseBackupRun(tx, s.settingsRegistry, clusterID, start)
		return err
	})
	if err != nil || existing != "" {
		return existing, err
	}
	idleAt, err := s.refuseUnreadyBackup(ctx, clusterID)
	if err != nil {
		return "", err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return "", err
	}
	var operationID string
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, existing, failed, err := refuseBackupRun(tx, s.settingsRegistry, clusterID, start)
		if err != nil || existing != "" {
			operationID = existing
			return err
		}
		params, err := sealPbmAgents(tx, cluster, targets, backupNotInstalledError(clusterID))
		if err != nil {
			return err
		}
		state, err := currentAcceptedState(tx.Querier, clusterID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		prefix, err := appliedBackupPrefix(tx.Querier, clusterID, state.Backup.Config)
		if err != nil {
			return status.Error(codes.FailedPrecondition, err.Error())
		}
		err = refuseSharedLocations(tx.Querier, clusterID)
		if err != nil {
			return enactError(err)
		}
		params.Run = &backupRunParams{Type: backupTypeLogical, Prefix: prefix, RuleID: start.ruleID}
		trigger := models.OmTriggerUser
		if start.run != nil {
			trigger = models.OmTriggerSchedule
		}
		operationID, err = recordPbmOperation(tx, backupRunKind, trigger, params, backupRunDeadline)
		if err != nil || start.run == nil {
			return err
		}
		err = s.supersedeFailed(tx, failed, operationID, idleAt, start)
		if err != nil {
			return err
		}
		return claimBackupRun(tx, start.run.ID, operationID, start.now)
	})
	if err != nil {
		return "", err
	}
	return operationID, nil
}

// refuseBackupRun locks the cluster and refuses a backup PMM's records alone rule out, or returns the open one, or for a
// scheduled backup the failed operations it may end.
func refuseBackupRun(
	tx *reform.TX, reg *models.OmSettingsRegistry, clusterID string, start backupStart,
) (*models.OmCluster, string, []string, error) {
	cluster, err := findPbmCluster(tx, clusterID)
	if err != nil {
		return nil, "", nil, err
	}
	settings, err := refuseBackupOff(tx.Querier, reg, clusterID, backupNotInstalledError(clusterID))
	if err != nil {
		return nil, "", nil, err
	}
	enabled, err := settingBool(settings, backupEnabledKey)
	if err != nil {
		return nil, "", nil, status.Error(codes.Internal, err.Error())
	}
	if !enabled {
		return nil, "", nil, status.Errorf(codes.FailedPrecondition, "backup is not enabled for cluster %s", clusterID)
	}
	var failed []string
	if start.run != nil {
		failed, err = supersedableBackups(tx, clusterID)
		if err != nil {
			return nil, "", nil, err
		}
	} else {
		existing, err := openBackupFor(tx, settings, clusterID, start.ruleID)
		if err != nil || existing != "" {
			return cluster, existing, nil, err
		}
	}
	err = refusePartlyRestored(tx.Querier, clusterID)
	if err != nil {
		return nil, "", nil, err
	}
	return cluster, "", failed, refusePbmBusyCluster(tx, clusterID, failed...)
}

// openBackupFor returns the cluster's open backup, refusing a rule that is not of the cluster's policy and an open
// backup that is not kept by the rule asked for.
func openBackupFor(tx *reform.TX, settings []models.OmEffectiveSetting, clusterID, ruleID string) (string, error) {
	if ruleID != "" {
		i := slices.IndexFunc(settings, func(setting models.OmEffectiveSetting) bool { return setting.Key == backupPolicyKey })
		if i < 0 {
			return "", status.Errorf(codes.Internal, "setting %s is not registered", backupPolicyKey)
		}
		var policyID string
		err := json.Unmarshal(settings[i].Value, &policyID)
		if err != nil {
			return "", status.Errorf(codes.Internal, "failed to read the backup policy of cluster %s: %s", clusterID, err)
		}
		rules, err := models.FindOmBackupPolicyRules(tx.Querier, []string{ruleID})
		if err != nil {
			return "", status.Error(codes.Internal, err.Error())
		}
		rule := rules[ruleID]
		if rule == nil || rule.RemovedAt != nil || rule.PolicyID != policyID {
			return "", status.Error(codes.InvalidArgument, "rule_id is not a rule of the cluster's backup policy")
		}
	}
	existing, err := openPbmOperation(tx, clusterID, backupRunKind)
	if err != nil || existing == "" || ruleID == "" {
		return existing, err
	}
	op, _, err := getOperation(tx.Querier, existing)
	if err != nil {
		return "", status.Error(codes.Internal, err.Error())
	}
	run := pbmParamsOf(op).Run
	if run == nil || run.RuleID != ruleID {
		return "", busyClusterError(clusterID, backupRunKind+" operation", existing, op.Status)
	}
	return existing, nil
}

// supersedableBackups returns the cluster's failed backup and delete that are still open, refusing any other open
// backup-agent operation.
func supersedableBackups(tx *reform.TX, clusterID string) ([]string, error) {
	open, err := openPbmWorkBut(tx, clusterID, "")
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	var failed []string
	for _, work := range open {
		if work.status != models.OmOperationFailed || (work.kind != backupRunKind && work.kind != backupDeleteKind) {
			return nil, busyClusterError(clusterID, work.kind+" operation", work.id, work.status)
		}
		failed = append(failed, work.id)
	}
	return failed, nil
}

// supersedeFailed abandons failed operations in favor of a new one, unless PBM was not seen idle after what one of them sent
// it, and lets another due time whose operation failed before its backup began wait again.
func (s *Service) supersedeFailed(tx *reform.TX, failed []string, operationID string, idleAt time.Time, start backupStart) error {
	for _, id := range failed {
		err := s.abandonFailed(tx, id, idleAt)
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE om_operations SET superseded_by = $1 WHERE id = $2", operationID, id)
		if err != nil {
			return status.Errorf(codes.Internal, "failed to record what ended operation %s: %s", id, err)
		}
		at := start.now()
		_, err = tx.Exec("UPDATE om_backup_schedule_runs SET state = $1, reason = $2, detail = $3, updated_at = $4 "+
			"WHERE operation_id = $5 AND state = $6 AND start_by > $4 AND id <> $8 "+
			"AND NOT EXISTS (SELECT 1 FROM om_operation_steps WHERE operation_id = $5 AND step = $7)",
			models.OmBackupRunWaiting, backupRunAttemptFailed, backupAttemptFailedText, at, id, models.OmBackupRunStarted, backupStartStep, start.run.ID)
		if err != nil {
			return status.Errorf(codes.Internal, "failed to try the scheduled backup of operation %s again: %s", id, err)
		}
	}
	return nil
}

// abandonFailed abandons a failed backup or delete, refusing one that has not failed, and with errPbmNotRead one that reached
// PBM when PBM was not seen idle since, last at idleAt.
func (s *Service) abandonFailed(tx *reform.TX, id string, idleAt time.Time) error {
	op, _, err := getOperation(tx.Querier, id)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	var sent *time.Time
	err = tx.QueryRow("SELECT MAX(COALESCE(finished_at, dispatched_at)) FROM om_operation_steps WHERE operation_id = $1 "+
		"AND EXISTS (SELECT 1 FROM om_operation_steps WHERE operation_id = $1 AND step IN ($2, $3))",
		id, backupStartStep, backupDeleteStep).Scan(&sent)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to read the steps of operation %s: %s", id, err)
	}
	if sent != nil && !idleAt.After(*sent) {
		return fmt.Errorf("cluster %s: %s operation %s failed but may still run in PBM, and %w; wait for the next read, or abandon it",
			pbmParamsOf(op).ClusterID, op.Kind, id, errPbmNotRead)
	}
	kind, err := s.kindFor(op)
	if err != nil {
		return err
	}
	moved, err := abandonOperationIn(tx, op, op.Version, kind)
	if err != nil {
		return enactError(err)
	}
	if !moved {
		return operationNotMoved(op.Status)
	}
	return nil
}

// refuseUnreadyBackup refuses a backup while the cluster's settings are not applied, or its latest read shows PBM busy or
// without storage, and returns when PMM read it idle: the zero time for a stale read, as the first step reads PBM again.
func (s *Service) refuseUnreadyBackup(ctx context.Context, clusterID string) (time.Time, error) {
	if s.pbmFactReader == nil {
		return time.Time{}, status.Error(codes.Unavailable, "the backup fact reader is not wired")
	}
	summary, reads, err := buildPbmSummary(ctx, s.pbmFactReader, s.db.Querier, clusterID, time.Now())
	if err != nil {
		return time.Time{}, enactError(err)
	}
	err = s.refuseUnappliedSettings(ctx, clusterID, reads, "backed up")
	if err != nil {
		return time.Time{}, err
	}
	if summary.State != pbmStateRead || summary.ReadAt == nil || summary.Stale {
		return time.Time{}, nil
	}
	if summary.Running != nil && summary.Running.Stalled {
		return time.Time{}, status.Errorf(codes.FailedPrecondition, "cluster %s: %s", clusterID, pbmStalledText(pbmStalledReason(summary.Running.Type), ""))
	}
	if summary.Running != nil {
		return time.Time{}, status.Errorf(codes.FailedPrecondition, "PBM on cluster %s is running a %s", clusterID, summary.Running.Type)
	}
	for _, agent := range summary.Agents {
		if agent.StorageError && !pbmIsArbiter(agent.Role) {
			return time.Time{}, status.Errorf(codes.FailedPrecondition, "the backup agents of cluster %s cannot reach the storage", clusterID)
		}
	}
	facts, _, err := s.pbmFactReader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return time.Time{}, enactError(err)
	}
	if factBool(facts, factPbmClusterStorageNotInitialized) {
		return time.Time{}, status.Errorf(codes.FailedPrecondition, "PBM on cluster %s has not initialized its storage; check that "+
			"the bucket exists, then apply the backup settings again", clusterID)
	}
	return summary.ReadAt.AsTime(), nil
}

// refuseUnappliedSettings refuses what is to be done to a cluster, as a participle, while its backup settings are not
// applied to PBM.
func (s *Service) refuseUnappliedSettings(ctx context.Context, clusterID string, reads pbmMemberReads, done string) error {
	locations, err := readBackupLocations(s.db.Querier)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	keys, err := readStorageKeyStore(s.db.Querier)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	configure, err := pbmConfigureState(ctx, s.db.Querier, s.l, s.settingsRegistry, s.pbmFactReader, clusterID, reads, locations, keys)
	if err != nil {
		return enactError(err)
	}
	switch configure.State {
	case pbmConfigureApplied:
	case pbmConfigureNone:
		return status.Errorf(codes.FailedPrecondition, "PBM on cluster %s has no backup storage applied yet", clusterID)
	case pbmConfigureCannotApply:
		refusal := status.Errorf(codes.FailedPrecondition,
			"the backup settings of cluster %s cannot be applied: %s", clusterID, configure.Detail)
		if configure.Reason == pbmReasonLocationShared {
			return &sharedPathError{refusal}
		}
		return refusal
	default:
		if configure.Reason == pbmReasonConfigUnknown || configure.Reason == pbmReasonKeyChangeUnfinished {
			return status.Errorf(codes.FailedPrecondition, "cluster %s cannot be %s: %s", clusterID, done, configure.Detail)
		}
		if configure.State != pbmConfigurePendingApply {
			op, _, err := getOperation(s.db.Querier, configure.OperationId)
			if err != nil {
				return operationReadError(err)
			}
			if pbmCleansUpKeys(pbmParamsOf(op)) {
				return status.Errorf(codes.FailedPrecondition, "cluster %s cannot be %s: the removal of a replaced storage key has not ended; "+
					"finish or abandon operation %s first", clusterID, done, op.ID)
			}
		}
		return status.Errorf(codes.FailedPrecondition,
			"the backup settings of cluster %s are not applied to PBM yet; apply them first", clusterID)
	}
	return nil
}

// backupNotInstalledError refuses a backup of a cluster PMM has not installed the backup agent on.
func backupNotInstalledError(clusterID string) error {
	return status.Errorf(codes.FailedPrecondition,
		"backups of cluster %s can be taken only once PMM has installed PBM on it", clusterID)
}

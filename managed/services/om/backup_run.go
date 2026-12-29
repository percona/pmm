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
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// backupRunKind takes an on-demand logical backup of a managed replica set.
const backupRunKind = "backup.run"

// backupTypeLogical is the backup type PMM takes.
const backupTypeLogical = "logical"

// backupRunDeadline bounds a backup's checking and running; a backup that stops making progress fails much sooner.
const backupRunDeadline = 6 * time.Hour

// Steps of an on-demand backup, each on the replica set.
const (
	backupPreflightStep = "backup_preflight"
	backupStartStep     = "backup_start"
	backupObserveStep   = "backup_observe"
	backupManifestStep  = "backup_manifest"
)

// backupRunParams is an on-demand backup's sealed plan: its type and the storage path the applied configuration keeps
// the cluster's backups at.
type backupRunParams struct {
	Type   string `json:"type"`
	Prefix string `json:"prefix"`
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

// RunBackup records a checking operation that takes a logical backup of a managed cluster, or returns the one already
// open; it is admin-only.
func (s *Service) RunBackup(ctx context.Context, req *omv1.RunBackupRequest) (*omv1.RunBackupResponse, error) {
	clusterID := req.GetClusterId()
	var existing string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		_, existing, err = refuseBackupRun(tx, s.settingsRegistry, clusterID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return &omv1.RunBackupResponse{OperationId: existing}, nil
	}
	err = s.refuseUnreadyBackup(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return nil, err
	}
	var operationID string
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var cluster *models.OmCluster
		var err error
		cluster, operationID, err = refuseBackupRun(tx, s.settingsRegistry, clusterID)
		if err != nil || operationID != "" {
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
		params.Run = &backupRunParams{Type: backupTypeLogical, Prefix: prefix}
		operationID, err = recordPbmOperation(tx, backupRunKind, models.OmTriggerUser, params, backupRunDeadline)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &omv1.RunBackupResponse{OperationId: operationID}, nil
}

// refuseBackupRun locks the cluster and refuses a backup PMM's records alone rule out, or returns the open one.
func refuseBackupRun(tx *reform.TX, reg *models.OmSettingsRegistry, clusterID string) (*models.OmCluster, string, error) {
	cluster, err := findPbmCluster(tx, clusterID)
	if err != nil {
		return nil, "", err
	}
	settings, err := refuseBackupOff(tx.Querier, reg, clusterID, backupNotInstalledError(clusterID))
	if err != nil {
		return nil, "", err
	}
	enabled, err := settingBool(settings, backupEnabledKey)
	if err != nil {
		return nil, "", status.Error(codes.Internal, err.Error())
	}
	if !enabled {
		return nil, "", status.Errorf(codes.FailedPrecondition, "backup is not enabled for cluster %s", clusterID)
	}
	existing, err := openPbmOperation(tx, clusterID, backupRunKind)
	if err != nil || existing != "" {
		return cluster, existing, err
	}
	err = refusePartlyRestored(tx.Querier, clusterID)
	if err != nil {
		return nil, "", err
	}
	return cluster, "", refusePbmBusyCluster(tx, clusterID)
}

// refuseUnreadyBackup refuses a backup while the cluster's backup settings are not applied, or while its latest read
// shows that PBM is busy or cannot use its storage; a stale read refuses nothing, as the first step reads PBM again.
func (s *Service) refuseUnreadyBackup(ctx context.Context, clusterID string) error {
	if s.pbmFactReader == nil {
		return status.Error(codes.Unavailable, "the backup fact reader is not wired")
	}
	summary, reads, err := buildPbmSummary(ctx, s.pbmFactReader, s.db.Querier, clusterID, time.Now())
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	err = s.refuseUnappliedSettings(ctx, clusterID, reads, "backed up")
	if err != nil {
		return err
	}
	if summary.State != pbmStateRead || summary.ReadAt == nil || summary.Stale {
		return nil
	}
	if summary.Running != nil && summary.Running.Stalled {
		return status.Errorf(codes.FailedPrecondition, "cluster %s: %s", clusterID, pbmStalledText(pbmStalledReason(summary.Running.Type), ""))
	}
	if summary.Running != nil {
		return status.Errorf(codes.FailedPrecondition, "PBM on cluster %s is running a %s", clusterID, summary.Running.Type)
	}
	for _, agent := range summary.Agents {
		if agent.StorageError && !pbmIsArbiter(agent.Role) {
			return status.Errorf(codes.FailedPrecondition, "the backup agents of cluster %s cannot reach the storage", clusterID)
		}
	}
	facts, _, err := s.pbmFactReader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if factBool(facts, factPbmClusterStorageNotInitialized) {
		return status.Errorf(codes.FailedPrecondition, "PBM on cluster %s has not initialized its storage; check that "+
			"the bucket exists, then apply the backup settings again", clusterID)
	}
	return nil
}

// refuseUnappliedSettings refuses what is to be done to a cluster, as a participle, while its backup settings are not
// applied to PBM.
func (s *Service) refuseUnappliedSettings(ctx context.Context, clusterID string, reads pbmMemberReads, done string) error {
	locations, err := readBackupLocations(s.db.Querier)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	configure, err := pbmConfigureState(ctx, s.db.Querier, s.l, s.settingsRegistry, s.pbmFactReader, clusterID, reads, locations)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	switch configure.State {
	case pbmConfigureApplied:
	case pbmConfigureNone:
		return status.Errorf(codes.FailedPrecondition, "PBM on cluster %s has no backup storage applied yet", clusterID)
	case pbmConfigureCannotApply:
		return status.Errorf(codes.FailedPrecondition,
			"the backup settings of cluster %s cannot be applied: %s", clusterID, configure.Detail)
	default:
		if configure.Reason == pbmReasonConfigUnknown {
			return status.Errorf(codes.FailedPrecondition, "cluster %s cannot be %s: %s", clusterID, done, configure.Detail)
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

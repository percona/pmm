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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	goversion "github.com/hashicorp/go-version"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// pbmConfigureParams is a configure's sealed plan: the cluster-scope change it writes at Confirm, if any, the
// configuration it applies and, for a filesystem storage, the directory as set, which every member must share.
type pbmConfigureParams struct {
	Proposal         *backupStorageProposal      `json:"proposal,omitempty"`
	Desired          models.AcceptedBackupConfig `json:"desired"`
	StorageDirectory string                      `json:"storage_directory,omitempty"`
}

// backupStorageProposal is the cluster-scope storage change a configure writes at Confirm; keys sent with it wait in a
// pending secret the operation holds.
type backupStorageProposal struct {
	Storage             json.RawMessage `json:"storage,omitempty"`
	RemoveStorage       bool            `json:"remove_storage,omitempty"`
	RemoveKeys          bool            `json:"remove_keys,omitempty"`
	DropKeys            bool            `json:"drop_keys,omitempty"`
	CredentialsSecretID string          `json:"credentials_secret_id,omitempty"`
}

// PbmSummary configure states, beside the cluster's read state.
const (
	pbmConfigureNone             = "none"
	pbmConfigureChecking         = "checking"
	pbmConfigureAwaitingApproval = "awaiting_approval"
	pbmConfigureApplying         = "applying"
	pbmConfigureApplied          = "applied"
	pbmConfigurePendingApply     = "pending_apply"
	pbmConfigureCannotApply      = "cannot_apply"
	pbmConfigureFailed           = "failed"
)

// pbmReasonMembersUnread is why a checking operation or an applied configure state names members PMM has not read.
const pbmReasonMembersUnread = "members_unread"

// pbmReasonConfigUnknown is why settings wait to be applied though they may be the ones PMM applied last.
const pbmReasonConfigUnknown = "config_unknown"

// pbmConfigUnknownText is the text of pbmReasonConfigUnknown.
const pbmConfigUnknownText = "an earlier change of the backup settings did not finish but may have reached PBM, so PMM does " +
	"not know which settings PBM has; apply the backup settings again"

// pbmApprovalWindow is how long a configure waits for its confirmation before it is cancelled and its keys deleted.
const pbmApprovalWindow = 24 * time.Hour

// pbmReasonNotRenderable is why settings that resolve to a complete storage still give no configuration PMM renders.
const pbmReasonNotRenderable = "not_renderable"

// pbmRefusalError is why the settings give no configuration PMM can apply: a reason code and a text naming no value.
type pbmRefusalError struct {
	reason string
	text   string
}

// Error returns the refusal's text.
func (r *pbmRefusalError) Error() string { return r.text }

// GRPCStatus refuses a request with the refusal's text as FailedPrecondition.
func (r *pbmRefusalError) GRPCStatus() *status.Status {
	return status.New(codes.FailedPrecondition, r.text)
}

// Impact lines the plan of a configure shows.
const (
	pbmImpactFsCheck = "Before PBM gets the configuration, PMM checks that the backup agents on all members share one " +
		"storage directory and can write in what the others create there, making and removing small files and directories " +
		"named .pmm-storage-check.* in it."
	pbmImpactCheck     = "PBM stores the new configuration and then checks the storage from every backup agent."
	pbmImpactCheckOnly = "PMM applies the same configuration again, and PBM checks the storage from every backup agent."
	pbmImpactLocation  = "Backups in the previous storage stay there; PMM lists them again only when that storage is configured again."
	pbmImpactPrefix    = "The storage path of this cluster was fixed at its first backup; the path template and a rename do not change it."
	pbmImpactKeys      = "PMM stores the keys on each member for pbm-agent and restarts pbm-agent there, one member at a time. They " +
		"are not written to PBM's configuration."
	pbmImpactKeysOnHosts = "PMM stores the keys on %s for pbm-agent and restarts pbm-agent there, one member at a time. They are not " +
		"written to PBM's configuration."
	pbmImpactKeysUnsure = "PMM does not know whether the keys are in place on %s. Where they are not, it stores them again and restarts " +
		"pbm-agent."
	pbmImpactKeysOnly = "PBM's configuration stays as it is. Each backup agent checks the storage as it starts, and PMM stops at the " +
		"first member the storage refuses."
	pbmImpactKeysCleanedUp = "PMM removes what an earlier change of the storage key left on the members, one at a time. pbm-agent restarts " +
		"only on a member whose earlier key has to be used again. The backup settings and MongoDB stay as they are."
	pbmImpactKeysRemoved = "PMM removes its storage keys from each member and restarts pbm-agent there, one member at a time."
)

// Secret states the plan of a configure gives a storage key, never its value.
const (
	pbmSecretStateSet       = "set"
	pbmSecretStateChanged   = "changed"
	pbmSecretStateUnchanged = "unchanged"
	pbmSecretStateRemoved   = "removed"
)

// pbmLocationKeys are the configuration keys that place the storage.
var pbmLocationKeys = []string{
	"storage.type", "storage.s3.bucket", "storage.s3.prefix", "storage.s3.endpointUrl", "storage.s3.region",
	"storage.filesystem.path",
}

// PbmConfigureKind returns the kind that, once confirmed, writes a cluster's proposed backup settings, applies them to
// the backup agents PMM installed and waits until PBM has read the storage, holding only the cluster's backup lock.
func PbmConfigureKind(reg *models.OmSettingsRegistry) OperationKind {
	return OperationKind{
		Kind:           pbmConfigureKind,
		Resumable:      true,
		Deadline:       pbmDeadline,
		DeadlineOf:     pbmConfigureDeadline,
		ApprovalWindow: pbmApprovalWindow,
		Attention:      AttentionPolicy{ExemptAll: true},
		AuthMethods:    []string{"admin"},
		ConfirmsFor:    func(models.OmOperationTrigger) bool { return true },
		LockSet:        pbmLockSet,
		Steps:          pbmConfigureSteps,
		CheckSet:       func(op *models.OmOperation) CheckSet { return pbmConfigureCheckSet(pbmParamsOf(op)) },
		Subjects:       pbmSubjects,
		OnEnterRunning: func(tx *reform.TX, op *models.OmOperation) error {
			return pbmConfigureOnEnterRunning(tx, reg, op)
		},
		ReopenOnResume: pbmConfigureReopenOnResume,
		OnSucceeded: func(tx *reform.TX, op *models.OmOperation) error {
			err := pbmConfigureOnSucceeded(tx, op)
			if err != nil {
				return err
			}
			err = syncBackupSchedules(tx.Querier, reg, models.Now)
			if err != nil {
				return err
			}
			params := pbmParamsOf(op)
			if !pbmAppliesConfig(params) {
				return nil
			}
			return models.UnjudgeOmBackupSchedulesOf(tx, params.ClusterID)
		},
		OnTerminal: pbmConfigureOnTerminal,
	}
}

// pbmConfigureDeadline bounds a backup-agent operation's running, with the time of a storage key step added for each member that has one.
func pbmConfigureDeadline(op *models.OmOperation) time.Duration {
	keys := pbmParamsOf(op).Keys
	if keys == nil {
		return pbmDeadline
	}
	return pbmDeadline + time.Duration(len(keys.Members))*pbmStorageKeyStepLimit
}

// pbmConfigureReopenOnResume reopens the apply when the refresh failed on the storage, so PBM reads it anew, and for a
// filesystem storage the verify and shared-directory check whenever the apply runs again, so it follows fresh ones.
func pbmConfigureReopenOnResume(q *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
	reapply, err := pbmRefreshFailedOnStorage(q, op)
	if err != nil {
		return nil, err
	}
	recheck := false
	if pbmFilesystemPlan(pbmParamsOf(op)) {
		applied, err := pbmLatestStepSucceeded(q, op, pbmConfigApplyStep)
		if err != nil {
			return nil, err
		}
		recheck = reapply || !applied
	}
	var keys []StepKey
	for _, plan := range pbmConfigureSteps(op) {
		switch plan.Step {
		case pbmVerifyStep, pbmFsCheckStep:
			if recheck {
				keys = append(keys, plan.stepKey())
			}
		case pbmConfigApplyStep:
			if reapply {
				keys = append(keys, plan.stepKey())
			}
		}
	}
	return keys, nil
}

// pbmRefreshFailedOnStorage reports whether a configure's newest refresh failed with storage_unreachable.
func pbmRefreshFailedOnStorage(q *reform.Querier, op *models.OmOperation) (bool, error) {
	stepStatus, ref, err := pbmLatestRefresh(q, op)
	return stepStatus == models.OmStepFailed && ref.Reason == pbmReasonStorageUnreachable, err
}

// pbmLatestRefresh returns the status and the reference of a configure's newest refresh, or empty values when none began.
func pbmLatestRefresh(q *reform.Querier, op *models.OmOperation) (models.OmStepStatus, pbmStepRef, error) {
	var stepStatus models.OmStepStatus
	var result []byte
	err := q.QueryRow(
		"SELECT status, result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1",
		op.ID, pbmRefreshStep).Scan(&stepStatus, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return "", pbmStepRef{}, nil
	}
	if err != nil {
		return "", pbmStepRef{}, fmt.Errorf("%s %s: failed to read the refresh step: %w", op.Kind, op.ID, err)
	}
	var ref pbmStepRef
	if len(result) == 0 {
		return stepStatus, ref, nil
	}
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return "", pbmStepRef{}, fmt.Errorf("%s %s: failed to read the refresh step: %w", op.Kind, op.ID, err)
	}
	return stepStatus, ref, nil
}

// pbmLatestStepSucceeded reports whether the newest attempt of an operation's step succeeded.
func pbmLatestStepSucceeded(q *reform.Querier, op *models.OmOperation, step string) (bool, error) {
	var stepStatus models.OmStepStatus
	err := q.QueryRow("SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1",
		op.ID, step).Scan(&stepStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s %s: failed to read the %s step: %w", op.Kind, op.ID, step, err)
	}
	return stepStatus == models.OmStepSucceeded, nil
}

// ConfigurePbm records a checking operation that, once confirmed, applies a managed cluster's backup settings to the
// backup agents PMM installed on it, or only cleans up after a change of its storage key, or returns the open one.
func (s *Service) ConfigurePbm(ctx context.Context, req *omv1.ConfigurePbmRequest) (*omv1.ConfigurePbmResponse, error) {
	clusterID := req.GetClusterId()
	if clusterID == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}
	operationID, _, err := s.triggerPbmConfigure(ctx, clusterID, nil, req.GetCleanUpStorageKeys())
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.ConfigurePbmResponse{OperationId: operationID}, nil
}

// triggerPbmConfigure seals a configure of the cluster, with the storage change it proposes or as a clean-up of its storage keys,
// and returns the operation and the settings as they stand; a change that changes nothing records none.
func (s *Service) triggerPbmConfigure(
	ctx context.Context, clusterID string, change *backupStorageChange, cleanUp bool,
) (string, []models.OmEffectiveSetting, error) {
	reuseOpen := change == nil
	var existing string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := findPbmCluster(tx, clusterID)
		if err != nil {
			return err
		}
		existing, err = refusePbmConfigure(tx, s.settingsRegistry, clusterID, reuseOpen, cleanUp)
		return err
	})
	if err != nil || existing != "" {
		return existing, nil, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return "", nil, err
	}
	reads := s.readPbmConfigure(ctx, clusterID)
	if cleanUp {
		reads.cleanUp = true
		store, err := readStorageKeyStore(s.db.Querier)
		if err != nil {
			return "", nil, enactError(err)
		}
		reads.scans, err = s.memberKeyScans(ctx, store, clusterID)
		if err != nil {
			return "", nil, enactError(err)
		}
	}
	var operationID string
	var settings []models.OmEffectiveSetting
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, err := findPbmCluster(tx, clusterID)
		if err != nil {
			return err
		}
		operationID, err = refusePbmConfigure(tx, s.settingsRegistry, clusterID, reuseOpen, cleanUp)
		if err != nil || operationID != "" {
			return err
		}
		target := models.ClusterSettingTarget(clusterID)
		err = models.LockOmSettingScope(tx.Querier, target)
		if err != nil {
			return err
		}
		var proposal *backupStorageProposal
		var credentials *backupStorageCredentials
		if change != nil {
			plan, err := planBackupStorageChange(tx.Querier, s.settingsRegistry, target, *change)
			if err != nil {
				return err
			}
			changes, err := backupStoragePlanChanges(tx.Querier, target, plan)
			if err != nil {
				return err
			}
			if !changes {
				settings, err = models.GetOmSettings(tx.Querier, s.settingsRegistry, target)
				return err
			}
			proposal, credentials = proposalOf(plan), plan.credentials
		}
		params, err := sealPbmAgents(tx, cluster, targets, pbmNotInstalledError(clusterID))
		if err != nil {
			return err
		}
		operationID, err = insertPbmConfigure(tx, s.settingsRegistry, params, proposal, credentials, reads)
		if err != nil {
			return err
		}
		settings, err = models.GetOmSettings(tx.Querier, s.settingsRegistry, target)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return operationID, settings, nil
}

// refusePbmConfigure refuses a configure on a cluster whose backup agent is not PMM's, while backup is switched off,
// or while another backup-agent operation or the backup lock is busy; with reuseOpen it returns the open configure of the same sort.
func refusePbmConfigure(tx *reform.TX, reg *models.OmSettingsRegistry, clusterID string, reuseOpen, cleanUp bool) (string, error) {
	err := refusePbmConfigureGate(tx.Querier, reg, clusterID)
	if err != nil {
		return "", err
	}
	kind := ""
	if reuseOpen {
		kind = pbmConfigureKind
	}
	existing, err := openPbmOperation(tx, clusterID, kind)
	if err != nil {
		return "", err
	}
	if existing == "" {
		return "", refusePbmBusyCluster(tx, clusterID)
	}
	op, _, err := getOperation(tx.Querier, existing)
	if err != nil {
		return "", err
	}
	if pbmCleansUpKeys(pbmParamsOf(op)) != cleanUp {
		return "", busyClusterError(clusterID, pbmConfigureKind+" operation", op.ID, op.Status)
	}
	return existing, nil
}

// refusePbmConfigureGate refuses a configure unless PMM owns the cluster's backup agent and backup is allowed.
func refusePbmConfigureGate(q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string) error {
	_, err := refuseBackupOff(q, reg, clusterID, pbmNotInstalledError(clusterID))
	return err
}

// refuseBackupNotOwned refuses with notOwned unless PMM owns the cluster's backup agent.
func refuseBackupNotOwned(q *reform.Querier, clusterID string, notOwned error) error {
	owner, err := acceptedBackupOwner(q, clusterID)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if owner != backupOwnerOperations {
		return notOwned
	}
	return nil
}

// refuseBackupOff refuses with notOwned unless PMM owns the cluster's backup agent, and while backup is switched off;
// it returns the cluster's settings.
func refuseBackupOff(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, notOwned error,
) ([]models.OmEffectiveSetting, error) {
	err := refuseBackupNotOwned(q, clusterID, notOwned)
	if err != nil {
		return nil, err
	}
	settings, err := models.GetOmSettings(q, reg, models.ClusterSettingTarget(clusterID))
	if err != nil {
		return nil, err
	}
	allowed, err := settingBool(settings, backupAllowedKey)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if !allowed {
		return nil, status.Error(codes.FailedPrecondition, "backup is switched off for this PMM")
	}
	return settings, nil
}

// settingBool returns a registered boolean setting from a scope's effective settings.
func settingBool(settings []models.OmEffectiveSetting, key string) (bool, error) {
	for _, setting := range settings {
		if setting.Key != key {
			continue
		}
		var v bool
		err := json.Unmarshal(setting.Value, &v)
		if err != nil {
			return false, fmt.Errorf("setting %s does not hold a boolean: %w", key, err)
		}
		return v, nil
	}
	return false, fmt.Errorf("setting %s is not registered", key)
}

// pbmNotInstalledError refuses a configure of a cluster PMM has not installed the backup agent on.
func pbmNotInstalledError(clusterID string) error {
	return status.Errorf(codes.FailedPrecondition,
		"the backup storage of cluster %s can change only once PMM has installed PBM on it", clusterID)
}

// sealPbmAgents seals the members PMM installed the backup agent on, the target release and the replica set, or returns
// notInstalled when PMM installed none.
func sealPbmAgents(
	tx *reform.TX, cluster *models.OmCluster, targets map[string]pbmTarget, notInstalled error,
) (pbmParams, error) {
	params := pbmParams{ClusterID: cluster.ID, ClusterName: cluster.Name}
	var err error
	params.ReplicaSetID, params.ReplicaSetName, err = clusterLiveReplicaSet(tx, cluster.ID)
	if err != nil {
		return params, err
	}
	params.PbmVersion, err = pbmTargetVersion(tx.Querier, cluster.ID, notInstalled)
	if err != nil {
		return params, err
	}
	withItems, err := pbmItemMembers(tx.Querier, cluster.ID, pbmItemPurpose)
	if err != nil {
		return params, err
	}
	err = sealPbmMembers(tx, &params, targets, withItems)
	if err != nil {
		return params, err
	}
	if len(pbmMemberSteps(params, pbmConfigApplyStep)) == 0 {
		return params, notInstalled
	}
	params.PbmSecretID, err = currentPbmSecret(tx, cluster.ID, params.ReplicaSetID)
	return params, err
}

// encodeJSON encodes a value decoded from JSON or built of strings, which always encodes.
func encodeJSON(v any) []byte {
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return encoded
}

// insertPbmConfigure records the configure checking on a scan requested as it begins, holding sent keys as its pending
// secret, and seals the configuration the proposal makes the cluster's with what it does to the storage keys on the members.
func insertPbmConfigure(
	tx *reform.TX, reg *models.OmSettingsRegistry, params pbmParams, proposal *backupStorageProposal,
	credentials *backupStorageCredentials, reads pbmConfigureReads,
) (string, error) {
	params.Configure = &pbmConfigureParams{Proposal: proposal}
	operationID, err := recordPbmOperation(tx, pbmConfigureKind, models.OmTriggerUser, params, pbmDeadline)
	if err != nil {
		return "", err
	}
	if credentials != nil {
		proposal.CredentialsSecretID, err = models.StoreOmPendingSettingSecret(
			tx.Querier, reg, params.ClusterID, operationID, backupCredentialsKey, credentials)
		if err != nil {
			return "", err
		}
	}
	rendered, res, err := pbmRenderProposed(tx.Querier, reg, params, proposal, withScopeLock)
	if err != nil {
		return "", err
	}
	params.Configure.Desired, err = pbmConfigOf(rendered)
	if err != nil {
		return "", err
	}
	params.Keys, err = planStorageKeys(tx, params, rendered, res.scope, reads)
	if err != nil {
		return "", err
	}
	if res.storage.Type == storageTypeFilesystem && res.storage.Filesystem != nil {
		err = refuseUncheckedFsMembers(params)
		if err != nil {
			return "", err
		}
		params.Configure.StorageDirectory = res.storage.Filesystem.Path
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to seal the backup-agent plan: %s", err)
	}
	_, err = tx.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", encoded, operationID)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to seal the backup-agent plan: %s", err)
	}
	return operationID, nil
}

// refuseUncheckedFsMembers refuses a filesystem configure while a monitored data-bearing member has no PBM installed by
// PMM, as no step could check that its backup agent sees the shared directory.
func refuseUncheckedFsMembers(params pbmParams) error {
	var hosts []string
	for _, member := range params.Members {
		if !member.HostStep {
			hosts = append(hosts, member.Host)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	return status.Errorf(codes.FailedPrecondition, "PMM did not install PBM on %s, so it cannot check that a backup "+
		"agent there sees the shared directory a filesystem storage needs; if that server has left the replica set, "+
		"remove its service from PMM, otherwise uninstall PBM from this cluster through PMM, remove any pbm-agent there "+
		"that PMM did not install, and install PBM again; then try again", strings.Join(hosts, ", "))
}

// proposalOf turns a cluster-scope storage plan into the proposal a configure writes at Confirm.
func proposalOf(plan backupStoragePlan) *backupStorageProposal {
	proposal := &backupStorageProposal{Storage: plan.values[backupStorageKey], DropKeys: plan.dropKeys}
	for _, key := range plan.removals {
		switch key {
		case backupStorageKey:
			proposal.RemoveStorage = true
		case backupCredentialsKey:
			proposal.RemoveKeys = true
		}
	}
	return proposal
}

// backupStoragePlanChanges reports whether a storage plan changes what its scope stores.
func backupStoragePlanChanges(q *reform.Querier, target models.OmSettingTarget, plan backupStoragePlan) (bool, error) {
	if plan.credentials != nil {
		return true, nil
	}
	stored, err := models.OmStoredSettings(q, target)
	if err != nil {
		return false, err
	}
	for key, value := range plan.values {
		if !jsonEqual(stored[key], value) {
			return true, nil
		}
	}
	for _, key := range plan.removals {
		if stored[key] != nil {
			return true, nil
		}
	}
	return plan.dropKeys && stored[backupCredentialsKey] != nil, nil
}

// jsonEqual reports whether two JSON values hold the same data, whatever their spacing and key order.
func jsonEqual(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return string(encodeJSON(x)) == string(encodeJSON(y))
}

// pbmTargetVersion returns the PBM release the cluster's latest succeeded install installed, or notInstalled.
func pbmTargetVersion(q *reform.Querier, clusterID string, notInstalled error) (string, error) {
	var raw []byte
	err := q.QueryRow(
		"SELECT params FROM om_operations WHERE cluster_id = $1 AND kind = $2 AND status = $3 "+
			"ORDER BY finished_at DESC NULLS LAST, created_at DESC LIMIT 1",
		clusterID, pbmInstallKind, models.OmOperationSucceeded).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notInstalled
	}
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to read the backup agent's release: %s", err)
	}
	var params pbmParams
	err = json.Unmarshal(raw, &params)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to read the backup agent's release: %s", err)
	}
	return params.PbmVersion, nil
}

// pbmRenderProposed renders the configuration a cluster takes with the proposal applied over its stored settings and
// returns the resolution it rendered from; an input that cannot be rendered is refused with a pbmRefusalError.
func pbmRenderProposed(
	q *reform.Querier, reg *models.OmSettingsRegistry, params pbmParams, proposal *backupStorageProposal, lock scopeLock,
) (pbmRendered, backupStorageResolution, error) {
	rendered, res, prefix, err := pbmRender(q, reg, params, proposal, lock)
	if err != nil {
		return pbmRendered{}, res, err
	}
	if lock {
		err = lockBackupLocations(q)
		if err != nil {
			return pbmRendered{}, res, err
		}
	}
	locations, err := readBackupLocations(q)
	if err != nil {
		return pbmRendered{}, res, err
	}
	storage, _ := rendered.Document["storage"].(map[string]any)
	err = refuseSharedLocation(params.ClusterID, storage, locations, prefix != "")
	if err != nil {
		return pbmRendered{}, res, err
	}
	return rendered, res, nil
}

// pbmRender is pbmRenderProposed without the check that no other cluster uses the storage path; it also returns the path
// the first backup fixed.
func pbmRender(
	q *reform.Querier, reg *models.OmSettingsRegistry, params pbmParams, proposal *backupStorageProposal, lock scopeLock,
) (pbmRendered, backupStorageResolution, string, error) {
	res, err := proposedBackupStorage(q, reg, params.ClusterID, proposal, lock)
	if errors.Is(err, errBackupStorageChanged) {
		return pbmRendered{}, res, "", &pbmRefusalError{reason: pbmReasonSettingsChanged, text: err.Error()}
	}
	if err != nil {
		return pbmRendered{}, res, "", err
	}
	if !res.complete {
		return pbmRendered{}, res, "", &pbmRefusalError{reason: res.reason, text: fmt.Sprintf(
			"the backup storage of cluster %s is not complete: %s", params.ClusterID, incompleteStorage(res))}
	}
	vars, err := pbmPathVarsOf(q, params.ClusterID)
	if err != nil {
		return pbmRendered{}, res, "", err
	}
	prefix, err := fixedBackupPrefix(q, params.ClusterID)
	if err != nil {
		return pbmRendered{}, res, "", err
	}
	rendered, err := renderPbmConfig(pbmRenderInput{
		Storage: res.storage, CredentialsSecretID: res.credentialsSecretID, Vars: vars, PbmVersion: params.PbmVersion,
		FixedPrefix: prefix,
	})
	if err != nil {
		return pbmRendered{}, res, "", &pbmRefusalError{reason: pbmReasonNotRenderable, text: err.Error()}
	}
	return rendered, res, prefix, nil
}

// incompleteStorage names why a resolved storage cannot be applied, never with a value.
func incompleteStorage(res backupStorageResolution) string {
	switch res.reason {
	case backupStorageNotSet:
		return "no storage is set"
	case backupCredentialsNotSet:
		return "the storage keys are not set"
	case backupTypedKeysClosed:
		return "typed storage keys are not available yet"
	case backupStorageInvalid:
		return "the stored storage is invalid: " + res.invalid
	case backupNotManaged:
		return "the cluster is not managed"
	default:
		return res.reason
	}
}

// proposedBackupStorage resolves a cluster's storage with the proposal applied in memory over its cluster scope;
// call it in a transaction.
func proposedBackupStorage(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, proposal *backupStorageProposal, lock scopeLock,
) (backupStorageResolution, error) {
	if proposal == nil {
		return resolveBackupStorage(q, reg, clusterID, lock)
	}
	managed, err := clusterManaged(q, clusterID)
	if err != nil || !managed {
		return backupStorageResolution{reason: backupNotManaged}, err
	}
	target := models.ClusterSettingTarget(clusterID)
	if lock {
		err = models.LockOmSettingScope(q, target)
		if err != nil {
			return backupStorageResolution{}, err
		}
	}
	stored, err := models.OmStoredSettings(q, target)
	if err != nil {
		return backupStorageResolution{}, err
	}
	rawStorage := stored[backupStorageKey]
	keysID, err := models.OmScopeSecretRef(q, target, backupCredentialsKey, stored[backupCredentialsKey])
	if err != nil {
		return backupStorageResolution{}, err
	}
	if proposal.Storage != nil {
		rawStorage = proposal.Storage
	}
	if proposal.RemoveStorage {
		rawStorage = nil
	}
	if proposal.RemoveKeys || proposal.DropKeys {
		keysID = ""
	}
	if proposal.CredentialsSecretID != "" {
		keysID = proposal.CredentialsSecretID
	}
	if rawStorage != nil {
		return resolvedStorage(reg, models.OmSettingSourceCluster, target, rawStorage, keysID), nil
	}
	parent, ok, err := models.OmSourceTarget(q, clusterID, models.OmSettingSourceProject)
	if err != nil {
		return backupStorageResolution{}, err
	}
	if !ok {
		parent = models.GlobalSettingTarget()
	}
	return resolveBackupStorageAt(q, reg, clusterID, parent, lock)
}

// pbmPathVarsOf reads the cluster's live names and ids a storage path template may use.
func pbmPathVarsOf(q *reform.Querier, clusterID string) (pbmPathVars, error) {
	vars := pbmPathVars{ClusterID: clusterID}
	err := q.QueryRow(
		"SELECT c.name, c.project_id, p.name, COALESCE((SELECT r.name FROM om_replica_sets r "+
			"WHERE r.cluster_id = c.id AND r.removed_at IS NULL ORDER BY r.created_at LIMIT 1), '') "+
			"FROM om_clusters c JOIN om_projects p ON p.id = c.project_id WHERE c.id = $1",
		clusterID).Scan(&vars.ClusterName, &vars.ProjectID, &vars.ProjectName, &vars.ReplSet)
	if err != nil {
		return pbmPathVars{}, fmt.Errorf("failed to read the names of cluster %s: %w", clusterID, err)
	}
	return vars, nil
}

// pbmConfigOf returns a rendered configuration as PMM records it: the document, which holds no storage key, the id of the typed
// key and both digests.
func pbmConfigOf(r pbmRendered) (models.AcceptedBackupConfig, error) {
	version, err := r.version()
	if err != nil {
		return models.AcceptedBackupConfig{}, err
	}
	observable, err := r.observable()
	if err != nil {
		return models.AcceptedBackupConfig{}, err
	}
	return models.AcceptedBackupConfig{
		Version: version, Observable: observable, Document: pbmPublicDocument(r.Document, ""), KeyRef: r.KeyRef,
	}, nil
}

// pbmConfigCatalogue returns the PBM keys a recorded configuration writes, sorted.
func pbmConfigCatalogue(config models.AcceptedBackupConfig) []string {
	keys := pbmLeafKeys("", config.Document)
	slices.Sort(keys)
	return keys
}

// pbmTypedKeyPaths are the configuration keys that stand for the two halves of a typed storage key in what a configure changes.
var pbmTypedKeyPaths = []string{"storage.s3.credentials.access-key-id", "storage.s3.credentials.secret-access-key"}

// pbmConfigSecretIDs returns the id of the storage key of a recorded configuration by configuration key, whether the members or
// PBM hold it.
func pbmConfigSecretIDs(config models.AcceptedBackupConfig) map[string]string {
	if config.KeyRef == "" {
		return config.SecretIDs
	}
	ids := make(map[string]string, len(pbmTypedKeyPaths))
	for _, path := range pbmTypedKeyPaths {
		ids[path] = config.KeyRef
	}
	return ids
}

// pbmConfigureOnEnterRunning restarts the deadline, re-runs the refusals, refuses a plan whose inputs changed since it
// was proposed, writes the proposal, promoting the keys it holds, and keeps the access key id of the key that hosts get.
func pbmConfigureOnEnterRunning(tx *reform.TX, reg *models.OmSettingsRegistry, op *models.OmOperation) error {
	err := restartDeadline(tx, op.ID, pbmConfigureDeadline(op))
	if err != nil {
		return err
	}
	params := pbmParamsOf(op)
	if params.Configure == nil {
		return status.Errorf(codes.Internal, "%s %s has no sealed configuration", op.Kind, op.ID)
	}
	_, err = findPbmCluster(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = refusePbmConfigureGate(tx.Querier, reg, params.ClusterID)
	if err != nil {
		return err
	}
	target := models.ClusterSettingTarget(params.ClusterID)
	err = models.LockOmSettingScope(tx.Querier, target)
	if err != nil {
		return err
	}
	stale, refusal, err := pbmConfigureStale(tx.Querier, reg, params, params.Configure.Proposal, withScopeLock)
	if err != nil {
		return err
	}
	if refusal != nil && refusal.reason == pbmReasonLocationShared {
		return refusal
	}
	if stale {
		return status.Error(codes.FailedPrecondition,
			"the backup settings changed since this was proposed; cancel it, then configure PBM again")
	}
	err = writeBackupStorageProposal(tx, reg, target, op.ID, params.Configure.Proposal)
	if err != nil || params.Keys == nil || params.Keys.Action != storageKeyPut {
		return err
	}
	return keepStorageKeyID(tx.Querier, params.Keys.KeyRef)
}

// pbmConfigureStale reports whether the configuration the settings give differs from the sealed one or cannot be
// rendered, with the refusal in the second case.
func pbmConfigureStale(
	q *reform.Querier, reg *models.OmSettingsRegistry, params pbmParams, proposal *backupStorageProposal, lock scopeLock,
) (bool, *pbmRefusalError, error) {
	rendered, _, err := pbmRenderProposed(q, reg, params, proposal, lock)
	if refusal, refused := errors.AsType[*pbmRefusalError](err); refused {
		return true, refusal, nil
	}
	if err != nil {
		return false, nil, err
	}
	version, err := rendered.version()
	if err != nil {
		return false, nil, err
	}
	return version != params.Configure.Desired.Version, nil, nil
}

// writeBackupStorageProposal writes a configure's proposal at the cluster scope as one settings change by the
// operation, promoting its pending keys with their id.
func writeBackupStorageProposal(
	tx *reform.TX, reg *models.OmSettingsRegistry, target models.OmSettingTarget, operationID string,
	proposal *backupStorageProposal,
) error {
	if proposal == nil {
		return nil
	}
	write := models.OmSettingsChange{Values: map[string]json.RawMessage{}}
	if proposal.Storage != nil {
		write.Values[backupStorageKey] = proposal.Storage
	}
	if proposal.RemoveStorage {
		write.Removals = append(write.Removals, backupStorageKey)
	}
	if proposal.RemoveKeys {
		write.Removals = append(write.Removals, backupCredentialsKey)
	}
	if proposal.DropKeys {
		dropped, err := models.DropOmSettingOverride(tx.Querier, target, backupCredentialsKey)
		if err != nil {
			return err
		}
		if dropped {
			write.Dropped = []string{backupCredentialsKey}
		}
	}
	if proposal.CredentialsSecretID != "" {
		write.Promoted = map[string]models.OmPendingSettingSecret{
			backupCredentialsKey: {ID: proposal.CredentialsSecretID, OperationID: operationID},
		}
	}
	if len(write.Values) == 0 && len(write.Removals) == 0 && len(write.Dropped) == 0 && len(write.Promoted) == 0 {
		return nil
	}
	principal := encodeJSON(map[string]string{"operation_id": operationID})
	return models.ApplyOmSettingsChange(tx, reg, target, principal, settingsPrincipal, write)
}

// pbmConfigureOnSucceeded records the configuration the operation applied in the cluster's accepted state.
func pbmConfigureOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	params := pbmParamsOf(op)
	if params.Configure == nil {
		return nil
	}
	config := params.Configure.Desired
	now := time.Now().UTC()
	config.AppliedAt, config.OperationID = &now, op.ID
	if !pbmAppliesConfig(params) {
		state, err := currentAcceptedState(tx.Querier, params.ClusterID)
		if err != nil {
			return err
		}
		if state != nil && state.Backup.Config != nil {
			config.AppliedAt = state.Backup.Config.AppliedAt
		}
	}
	return setBackupConfig(tx, params.ClusterID, &config, op.ID)
}

// pbmConfigureOnTerminal deletes the keys a configure held pending, which only its Confirm would have promoted.
func pbmConfigureOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	return models.DeleteOmPendingSettingSecrets(tx.Querier, op.ID)
}

// setBackupConfig appends an accepted-state version recording the configuration PMM applied, while PMM owns the
// cluster's backup agent.
func setBackupConfig(tx *reform.TX, clusterID string, config *models.AcceptedBackupConfig, operationID string) error {
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		return fmt.Errorf("failed to lock the cluster: %w", err)
	}
	state, err := currentAcceptedState(tx.Querier, clusterID)
	if err != nil || state == nil || state.Backup.Owner != backupOwnerOperations {
		return err
	}
	state.Backup.Config = config
	encoded, err := models.MarshalAcceptedState(state)
	if err != nil {
		return err
	}
	_, err = models.AppendClusterState(tx, clusterID, models.AcceptedStateSchemaVersion, encoded, operationID)
	return err
}

// GetBackupConfigurePlan returns the change a configure operation applies, computed when it is read; it is admin-only,
// since it shows the storage location.
func (s *Service) GetBackupConfigurePlan(
	ctx context.Context, req *omv1.GetBackupConfigurePlanRequest,
) (*omv1.GetBackupConfigurePlanResponse, error) {
	operationID := req.GetOperationId()
	notFound := status.Errorf(codes.NotFound, "configure operation %s was not found", operationID)
	if !models.IsUUID(operationID) {
		return nil, notFound
	}
	var resp *omv1.GetBackupConfigurePlanResponse
	var params pbmParams
	var keyKnown bool
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		op, _, err := getOperation(tx.Querier, operationID)
		if errors.Is(err, models.ErrNotFound) {
			return notFound
		}
		if err != nil {
			return err
		}
		params = pbmParamsOf(op)
		if op.Kind != pbmConfigureKind || params.Configure == nil {
			return notFound
		}
		state, err := currentAcceptedState(tx.Querier, params.ClusterID)
		if err != nil {
			return err
		}
		backup := models.AcceptedBackup{}
		if state != nil {
			backup = state.Backup
		}
		proposal := params.Configure.Proposal
		if op.StartedAt != nil {
			proposal = nil
		}
		stale, _, err := pbmConfigureStale(tx.Querier, s.settingsRegistry, params, proposal, withoutScopeLock)
		if err != nil {
			return err
		}
		desired := params.Configure.Desired
		unsettled, err := unsettledConfigs(tx.Querier, params.ClusterID, backup.Config, &op.ID)
		if err != nil {
			return err
		}
		known, possible := backup.Config, slices.Clone(unsettled)
		if len(unsettled) > 0 && known != nil {
			known, possible = nil, append(possible, *known)
		}
		hasKey := func(config models.AcceptedBackupConfig) bool { return config.KeyRef == desired.KeyRef }
		keyKnown = slices.ContainsFunc(unsettled, hasKey) || (backup.Config != nil && hasKey(*backup.Config))
		changes := pbmConfigChanges(known, possible, desired)
		resp = &omv1.GetBackupConfigurePlanResponse{
			OperationId:      op.ID,
			ClusterId:        params.ClusterID,
			ConfiguredBefore: backup.Config != nil,
			Changes:          changes,
			CurrentUnknown:   len(unsettled) > 0,
			Impact:           pbmConfigureImpact(backup, unsettled, desired, params, pbmNothingChanges(changes)),
			PbmVersion:       params.PbmVersion,
			Stale:            stale,
		}
		return nil
	})
	if err != nil {
		return nil, enactError(err)
	}
	if !pbmPutsKey(params) {
		return resp, nil
	}
	if !keyKnown {
		resp.Impact = append(resp.Impact, pbmImpactKeys)
		return resp, nil
	}
	impact, err := s.storedKeyImpact(ctx, params, time.Now())
	if err != nil {
		return nil, err
	}
	resp.Impact = append(resp.Impact, impact...)
	return resp, nil
}

// storedKeyImpact returns what a configure does on the members with a storage key PMM applied before: the hosts that get it
// again and those where only the step can tell.
func (s *Service) storedKeyImpact(ctx context.Context, params pbmParams, now time.Time) ([]string, error) {
	store, err := readStorageKeyStore(s.db.Querier)
	if err != nil {
		return nil, err
	}
	readCtx, cancel := context.WithTimeout(ctx, pbmWaitingReadWait)
	defer cancel()
	scans, err := s.memberKeyScans(readCtx, store, params.ClusterID)
	if err != nil {
		return nil, err
	}
	key, err := readClusterStorageKey(s.db.Querier, store, params.ClusterID, &models.AcceptedBackupConfig{KeyRef: params.Keys.KeyRef}, scans, now)
	if err != nil {
		return nil, err
	}
	var again, unsure []string
	for _, member := range params.Members {
		if !slices.Contains(params.Keys.Members, member.MemberID) {
			continue
		}
		i := slices.IndexFunc(key.members, func(m memberStorageKey) bool { return m.member.ID == member.MemberID })
		switch {
		case i < 0 || key.members[i].state == omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN || key.members[i].unknownSince != nil:
			unsure = append(unsure, member.Host)
		case key.members[i].state != omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE || key.members[i].replacedLeft ||
			key.members[i].noDropIn:
			again = append(again, member.Host)
		}
	}
	var impact []string
	if len(again) > 0 {
		impact = append(impact, fmt.Sprintf(pbmImpactKeysOnHosts, pbmNamedHosts(again)))
	}
	if len(unsure) > 0 {
		impact = append(impact, fmt.Sprintf(pbmImpactKeysUnsure, pbmNamedHosts(unsure)))
	}
	return impact, nil
}

// pbmConfigChanges lists each configuration key whose value changes and each storage key's state, sorted by key; a key only
// a configuration PBM may have holds, given while the applied one is not known, is listed as removed.
func pbmConfigChanges(
	applied *models.AcceptedBackupConfig, possible []models.AcceptedBackupConfig, desired models.AcceptedBackupConfig,
) []*omv1.BackupConfigureChange {
	before := models.AcceptedBackupConfig{}
	if applied != nil {
		before = *applied
	}
	paths := map[string]bool{}
	wasIDs, willIDs := pbmConfigSecretIDs(before), pbmConfigSecretIDs(desired)
	for _, keys := range [][]string{
		pbmConfigCatalogue(before), pbmConfigCatalogue(desired), slices.Collect(maps.Keys(wasIDs)), slices.Collect(maps.Keys(willIDs)),
	} {
		for _, key := range keys {
			paths[key] = true
		}
	}
	removed := map[string]bool{}
	for _, config := range possible {
		for _, key := range slices.AppendSeq(pbmConfigCatalogue(config), maps.Keys(pbmConfigSecretIDs(config))) {
			if !paths[key] {
				paths[key], removed[key] = true, true
			}
		}
	}
	changes := make([]*omv1.BackupConfigureChange, 0, len(paths))
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if removed[path] {
			change := &omv1.BackupConfigureChange{Path: path}
			if pbmSecretKey(path) {
				change.SecretState = pbmSecretStateRemoved
			}
			changes = append(changes, change)
			continue
		}
		if pbmSecretKey(path) {
			changes = append(changes, &omv1.BackupConfigureChange{
				Path: path, SecretState: pbmSecretState(wasIDs[path], willIDs[path]),
			})
			continue
		}
		was, will := pbmLeafJSON(before.Document, path), pbmLeafJSON(desired.Document, path)
		if was != will {
			changes = append(changes, &omv1.BackupConfigureChange{Path: path, OldValue: was, NewValue: will})
		}
	}
	return changes
}

// pbmNothingChanges reports whether a plan lists nothing but storage keys that stay, for which the dialog shows no table.
func pbmNothingChanges(changes []*omv1.BackupConfigureChange) bool {
	return !slices.ContainsFunc(changes, func(change *omv1.BackupConfigureChange) bool { return change.SecretState != pbmSecretStateUnchanged })
}

// pbmSecretState names how a storage key changes between two secret ids.
func pbmSecretState(was, will string) string {
	switch {
	case was == "":
		return pbmSecretStateSet
	case will == "":
		return pbmSecretStateRemoved
	case was == will:
		return pbmSecretStateUnchanged
	default:
		return pbmSecretStateChanged
	}
}

// pbmLeafJSON returns a configuration leaf as JSON text, or empty when the document does not set it.
func pbmLeafJSON(document map[string]any, key string) string {
	value := pbmLeaf(document, key)
	if value == nil {
		return ""
	}
	return string(encodeJSON(value))
}

// pbmConfigureImpact returns what applying a configuration over the cluster's accepted backup, or over one PBM may hold
// instead, does, one sentence each; what storing a storage key does is left out, as that depends on the members.
func pbmConfigureImpact(
	accepted models.AcceptedBackup, unsettled []models.AcceptedBackupConfig, desired models.AcceptedBackupConfig, params pbmParams,
	nothingChanges bool,
) []string {
	if pbmCleansUpKeys(params) {
		return []string{pbmImpactKeysCleanedUp}
	}
	var impact []string
	if pbmLeaf(desired.Document, "storage.type") == storageTypeFilesystem {
		impact = append(impact, pbmImpactFsCheck)
	}
	switch {
	case !pbmAppliesConfig(params):
		impact = append(impact, pbmImpactKeysOnly)
	case nothingChanges:
		impact = append(impact, pbmImpactCheckOnly)
	default:
		impact = append(impact, pbmImpactCheck)
	}
	before := slices.Clone(unsettled)
	if accepted.Config != nil {
		before = append(before, *accepted.Config)
	}
	if slices.ContainsFunc(before, func(config models.AcceptedBackupConfig) bool { return pbmLocationChanges(config, desired) }) {
		impact = append(impact, pbmImpactLocation)
	}
	if accepted.Prefix != nil {
		impact = append(impact, pbmImpactPrefix)
	}
	if params.Keys != nil && !pbmPutsKey(params) {
		impact = append(impact, pbmImpactKeysRemoved)
	}
	return impact
}

// pbmLocationChanges reports whether a configuration moves the storage to another place.
func pbmLocationChanges(applied, desired models.AcceptedBackupConfig) bool {
	for _, key := range pbmLocationKeys {
		if pbmLeafJSON(applied.Document, key) != pbmLeafJSON(desired.Document, key) {
			return true
		}
	}
	return false
}

// pbmConfigureState returns how far a cluster's backup settings are applied: from its open configure, else by
// what PMM applied, what PBM may hold instead, what the settings give, the member reads, all locations and the storage keys on all hosts; it takes no locks.
func pbmConfigureState(
	ctx context.Context, q *reform.Querier, l *logrus.Entry, reg *models.OmSettingsRegistry, reader factObservationReader,
	clusterID string, reads pbmMemberReads, locations []backupLocation, keys storageKeyStore,
) (*omv1.PbmConfigureState, error) {
	var operationID string
	err := q.QueryRow(
		"SELECT id FROM om_operations WHERE cluster_id = $1 AND kind = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1",
		clusterID, pbmConfigureKind).Scan(&operationID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("failed to read the cluster's configure operation: %w", err)
	}
	state, err := currentAcceptedState(q, clusterID)
	if err != nil {
		return nil, err
	}
	out := &omv1.PbmConfigureState{State: pbmConfigureNone}
	var applied *models.AcceptedBackupConfig
	if state != nil {
		applied = state.Backup.Config
	}
	if applied != nil {
		out.OperationId = applied.OperationID
		out.AppliedAt = optTimestamp(applied.AppliedAt)
	}
	if operationID != "" {
		op, _, err := getOperation(q, operationID)
		if err != nil {
			return nil, err
		}
		out.State, out.OperationId = pbmOpenConfigureState(op.Status), op.ID
		err = pbmOpenConfigureCause(ctx, q, l, reader, op, out)
		if err != nil {
			l.WithField("operation_id", op.ID).WithError(err).Warn("failed to read why the backup configure is where it is")
		}
		return out, nil
	}
	if state == nil || state.Backup.Owner != backupOwnerOperations {
		return out, nil
	}
	version, refusal, err := pbmEffectiveVersion(q, reg, clusterID, locations)
	if err != nil {
		return nil, err
	}
	unsettled, err := unsettledConfigs(q, clusterID, applied, nil)
	if err != nil {
		return nil, err
	}
	key, err := readClusterStorageKey(q, keys, clusterID, applied, reads.keys, time.Now())
	if err != nil {
		return nil, err
	}
	switch {
	case refusal != nil && (applied != nil || refusal.reason != backupStorageNotSet):
		out.State, out.Reason, out.Detail = pbmConfigureCannotApply, refusal.reason, refusal.text
	case version != "" && len(unsettled) > 0:
		out.State, out.Reason, out.Detail = pbmConfigurePendingApply, pbmReasonConfigUnknown, pbmConfigUnknownText
	case version != "" && applied != nil && key.changeUnfinished():
		out.State, out.Reason, out.Detail = pbmConfigurePendingApply, pbmReasonKeyChangeUnfinished, pbmKeyChangeUnfinishedText
	case applied != nil && version == applied.Version:
		out.State = pbmConfigureApplied
		out.Reason, out.Detail = key.gap()
		if out.Reason != "" {
			break
		}
		hosts, err := pbmAppliedUnread(q, reads, applied.OperationID)
		if err != nil {
			l.WithField("operation_id", applied.OperationID).WithError(err).Warn("failed to read the members the backup configure left unread")
		}
		if len(hosts) > 0 {
			out.Reason = pbmReasonMembersUnread
			out.Detail = fmt.Sprintf("PBM was configured, but PMM could not read the members on %s; the next scan checks them",
				pbmNamedHosts(hosts))
		}
	case version != "":
		out.State = pbmConfigurePendingApply
		if key.want == "" {
			break
		}
		exists, err := storageKeyExists(q, key.want)
		if err != nil {
			return nil, err
		}
		if !exists {
			out.Reason, out.Detail = pbmReasonKeyReplaced, pbmKeyReplacedText
		}
	}
	return out, nil
}

// pbmOpenConfigureCause sets why an open configure is where it is: what it waits for, or the code and text it failed with.
func pbmOpenConfigureCause(
	ctx context.Context, q *reform.Querier, l *logrus.Entry, reader factObservationReader, op *models.OmOperation,
	out *omv1.PbmConfigureState,
) error {
	if op.Status == models.OmOperationFailed {
		cause := pbmFailureOf(q, l, op)
		out.Reason = cause.reason
		if cause.detail != nil {
			out.Detail = *cause.detail
		}
		return nil
	}
	wait, err := pbmWaitingOf(ctx, q, reader, op, time.Now())
	if err != nil {
		return err
	}
	out.Reason, out.Detail = wait.Reason, wait.text(op.Kind)
	if wait.Reason == waitReasonUnanswered {
		out.Reason = pbmReasonMembersUnread
	}
	return nil
}

// pbmCheckUnread returns what checkUnread finds for the members a backup-agent operation's check asks.
func pbmCheckUnread(ctx context.Context, reader factObservationReader, op *models.OmOperation, now time.Time) ([]string, bool, error) {
	var members []pbmMember
	for _, member := range pbmParamsOf(op).Members {
		if member.HostStep {
			members = append(members, member)
		}
	}
	return checkUnread(ctx, reader, op, members, nil, now)
}

// checkingSince returns when an operation's check began, resumed or was asked for again.
func checkingSince(op *models.OmOperation) time.Time {
	if op.RescanRequestedAt != nil {
		return *op.RescanRequestedAt
	}
	return op.CreatedAt
}

// checkWaitsLong reports whether an operation's check has waited long enough to say what it waits for.
func checkWaitsLong(op *models.OmOperation, now time.Time) bool {
	return now.Sub(checkingSince(op)) >= pbmCheckSilentWait
}

// checkUnread returns the hosts of the asked members with no reading within the facts' max age and since the check began, and
// whether they can be named: a member, one of the others its scans cover too, has answered since, or only one is asked.
func checkUnread(
	ctx context.Context, reader factObservationReader, op *models.OmOperation, asked []pbmMember, others []string, now time.Time,
) ([]string, bool, error) {
	since := checkingSince(op)
	oldest := now.Add(-pbmFactMaxAge)
	if since.After(oldest) {
		oldest = since
	}
	// A scan stores every member it read at its end, dated when it began; one that read none leaves no mark.
	answeredAt := func(memberID string) (time.Time, error) {
		facts, collectedAt, err := reader.Observation(ctx, subjectKindMember, memberID, checkProfile(op))
		if err != nil {
			return time.Time{}, fmt.Errorf("failed to read the check of member %s: %w", memberID, err)
		}
		if len(facts) == 0 || collectedAt.Before(since) {
			return time.Time{}, nil
		}
		return collectedAt, nil
	}
	var hosts []string
	answered := len(asked) == 1
	for _, member := range asked {
		at, err := answeredAt(member.MemberID)
		if err != nil {
			return nil, false, err
		}
		answered = answered || !at.IsZero()
		if at.Before(oldest) {
			hosts = append(hosts, member.Host)
		}
	}
	for _, memberID := range others {
		if answered {
			break
		}
		at, err := answeredAt(memberID)
		if err != nil {
			return nil, false, err
		}
		answered = !at.IsZero()
	}
	if !answered {
		return nil, false, nil
	}
	return hosts, true, nil
}

// pbmAppliedUnread returns the hosts of the members the configure that applied the settings could not read, that are
// still data members and that no scan has read since it ended, by the summary's member reads.
func pbmAppliedUnread(q *reform.Querier, reads pbmMemberReads, operationID string) ([]string, error) {
	var result, params []byte
	var finishedAt *time.Time
	err := q.QueryRow(
		"SELECT s.result, o.params, o.finished_at FROM om_operation_steps s JOIN om_operations o ON o.id = s.operation_id "+
			"WHERE s.operation_id = $1 AND s.step = $2 AND s.status = $3 ORDER BY s.attempt DESC LIMIT 1",
		operationID, pbmRefreshStep, models.OmStepSucceeded).Scan(&result, &params, &finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the refresh of configure %s: %w", operationID, err)
	}
	var ref pbmStepRef
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return nil, fmt.Errorf("failed to read the refresh of configure %s: %w", operationID, err)
	}
	if len(ref.Unread) == 0 || finishedAt == nil {
		return nil, nil
	}
	op := &models.OmOperation{Params: params}
	var hosts []string
	for _, member := range pbmParamsOf(op).Members {
		if !slices.Contains(ref.Unread, member.Host) || !slices.Contains(reads.memberIDs, member.MemberID) {
			continue
		}
		readAt, read := reads.readAt[member.MemberID]
		if !read || readAt.Before(*finishedAt) {
			hosts = append(hosts, member.Host)
		}
	}
	return hosts, nil
}

// pbmOpenConfigureState names the configure state an open configure operation's status gives.
func pbmOpenConfigureState(opStatus models.OmOperationStatus) string {
	switch opStatus {
	case models.OmOperationChecking:
		return pbmConfigureChecking
	case models.OmOperationAwaitingConfirmation:
		return pbmConfigureAwaitingApproval
	case models.OmOperationFailed:
		return pbmConfigureFailed
	default:
		return pbmConfigureApplying
	}
}

// pbmEffectiveVersion returns the version of the configuration the cluster's settings give, or why they give none
// PMM can apply; it is empty with no refusal before PMM installed PBM.
func pbmEffectiveVersion(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, locations []backupLocation,
) (string, *pbmRefusalError, error) {
	version, err := pbmTargetVersion(q, clusterID, pbmNotInstalledError(clusterID))
	if status.Code(err) == codes.FailedPrecondition {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	rendered, _, prefix, err := pbmRender(q, reg, pbmParams{ClusterID: clusterID, PbmVersion: version}, nil, withoutScopeLock)
	if err == nil {
		storage, _ := rendered.Document["storage"].(map[string]any)
		err = refuseSharedLocation(clusterID, storage, locations, prefix != "")
	}
	refusal, refused := errors.AsType[*pbmRefusalError](err)
	if refused && refusal.reason != pbmReasonSettingsChanged {
		return "", refusal, nil
	}
	if err != nil {
		return "", nil, err
	}
	effective, err := rendered.version()
	return effective, nil, err
}

// pbmSameRelease reports whether a package version is the given PBM release, ignoring a distribution suffix.
func pbmSameRelease(packageVersion, release string) bool {
	have, err := goversion.NewVersion(packageVersion)
	if err != nil {
		return false
	}
	want, err := goversion.NewVersion(release)
	if err != nil {
		return false
	}
	return have.Core().Equal(want.Core())
}

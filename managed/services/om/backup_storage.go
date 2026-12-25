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
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// errTypedKeysClosed refuses typed storage keys while they are closed.
var errTypedKeysClosed = status.Error(codes.FailedPrecondition,
	"typed storage keys are not available yet; use credential source host")

// backupStorageChange is one UpdateBackupStorage request, checked and in stored form.
type backupStorageChange struct {
	storage *backupStorage
	// storageJSON is storage as backup.storage stores it, validated before the change opens its transaction.
	storageJSON      json.RawMessage
	inheritStorage   bool
	credentials      *backupStorageCredentials
	clearCredentials bool
}

// UpdateBackupStorage sets, replaces or removes a scope's backup storage and its typed keys in one change, which a
// cluster's configure operation writes once confirmed.
func (s *Service) UpdateBackupStorage(ctx context.Context, req *omv1.UpdateBackupStorageRequest) (*omv1.UpdateBackupStorageResponse, error) {
	target, err := s.settingScope(req.ProjectId, req.ClusterId)
	if err != nil {
		return nil, err
	}
	change, err := backupStorageChangeOf(req, typedKeysOpen(s.settingsRegistry))
	if err != nil {
		return nil, err
	}
	settings, operationID, err := s.enactBackupStorage(ctx, target, change)
	if err != nil {
		return nil, err
	}
	settings = slices.DeleteFunc(settings, func(setting models.OmEffectiveSetting) bool {
		return setting.Key != backupStorageKey && setting.Key != backupCredentialsKey
	})
	resp := &omv1.UpdateBackupStorageResponse{Settings: omSettingsToProto(settings, true)}
	if operationID != "" {
		resp.OperationId = &operationID
	}
	return resp, nil
}

// backupStorageChangeOf checks what a request alone decides; its refusals name fields, never values.
func backupStorageChangeOf(req *omv1.UpdateBackupStorageRequest, typedKeys bool) (backupStorageChange, error) {
	change := backupStorageChange{inheritStorage: req.GetInheritStorage(), clearCredentials: req.GetClearCredentials()}
	switch {
	case req.Storage == nil && !change.inheritStorage && req.Credentials == nil && !change.clearCredentials:
		return change, status.Error(codes.InvalidArgument, "set one of storage, inherit_storage, credentials or clear_credentials")
	case req.Storage != nil && change.inheritStorage:
		return change, status.Error(codes.InvalidArgument, "set only one of storage or inherit_storage")
	case req.Credentials != nil && (change.inheritStorage || change.clearCredentials):
		return change, status.Error(codes.InvalidArgument, "credentials cannot be set with inherit_storage or clear_credentials")
	}
	if req.Credentials != nil || req.GetStorage().GetCredentialSource() == omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_PMM {
		if !typedKeys {
			return change, errTypedKeysClosed
		}
	}
	if req.Storage != nil {
		storage := backupStorageFromProto(req.Storage)
		raw, err := json.Marshal(storage)
		if err != nil {
			return change, status.Errorf(codes.Internal, "failed to marshal the backup storage: %s", err)
		}
		err = validateBackupStorage(typedKeys)(raw)
		if err != nil {
			return change, status.Errorf(codes.InvalidArgument, "settings: value for '%s' is invalid: %s", backupStorageKey, err)
		}
		change.storage, change.storageJSON = &storage, raw
	}
	if req.Credentials != nil {
		creds := newBackupStorageCredentials(req.Credentials.GetAccessKeyId(), req.Credentials.GetSecretAccessKey())
		err := creds.validate()
		if err != nil {
			return change, status.Errorf(codes.InvalidArgument, "settings: value for '%s' is invalid: %s", backupCredentialsKey, err)
		}
		change.credentials = &creds
	}
	return change, nil
}

// backupStorageFromProto maps a requested storage to backup.storage's stored form.
func backupStorageFromProto(p *omv1.BackupStorage) backupStorage {
	s := backupStorage{PathTemplate: p.GetPathTemplate()}
	switch p.GetType() {
	case omv1.BackupStorageType_BACKUP_STORAGE_TYPE_S3:
		s.Type = storageTypeS3
	case omv1.BackupStorageType_BACKUP_STORAGE_TYPE_S3_COMPATIBLE:
		s.Type = storageTypeS3Compatible
	case omv1.BackupStorageType_BACKUP_STORAGE_TYPE_FILESYSTEM:
		s.Type = storageTypeFilesystem
	case omv1.BackupStorageType_BACKUP_STORAGE_TYPE_UNSPECIFIED:
	}
	switch p.GetCredentialSource() {
	case omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_HOST:
		s.CredentialSource = credentialSourceHost
	case omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_PMM:
		s.CredentialSource = credentialSourcePMM
	case omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_UNSPECIFIED:
	}
	if p.S3 != nil {
		s.S3 = &backupStorageS3{Endpoint: p.S3.GetEndpoint(), Region: p.S3.GetRegion(), Bucket: p.S3.GetBucket()}
	}
	if p.Filesystem != nil {
		s.Filesystem = &backupStorageFilesystem{Path: p.Filesystem.GetPath()}
	}
	return s
}

// enactBackupStorage writes a global or project storage change at once and makes a cluster's the proposal of a
// configure operation; it returns the scope's settings as they then stand and the configure, if any.
func (s *Service) enactBackupStorage(
	ctx context.Context, target models.OmSettingTarget, change backupStorageChange,
) ([]models.OmEffectiveSetting, string, error) {
	clusterID := target.ClusterID()
	if clusterID != "" {
		operationID, settings, err := s.triggerPbmConfigure(ctx, clusterID, &change)
		if err != nil {
			return nil, "", enactError(err)
		}
		return settings, operationID, nil
	}
	var settings []models.OmEffectiveSetting
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := lockLiveProject(tx, target.ProjectID())
		if err != nil {
			return err
		}
		err = models.LockOmSettingScope(tx.Querier, target)
		if err != nil {
			return err
		}
		plan, err := planBackupStorageChange(tx.Querier, s.settingsRegistry, target, change)
		if err != nil {
			return err
		}
		write := models.OmSettingsChange{Values: plan.values, Removals: plan.removals}
		if plan.credentials != nil {
			write.Secrets = map[string]models.OmSecretValue{backupCredentialsKey: plan.credentials}
		}
		if plan.dropKeys {
			dropped, err := models.DropOmSettingOverride(tx.Querier, target, backupCredentialsKey)
			if err != nil {
				return err
			}
			if dropped {
				write.Dropped = []string{backupCredentialsKey}
			}
		}
		if len(write.Values) > 0 || len(write.Secrets) > 0 || len(write.Removals) > 0 || len(write.Dropped) > 0 {
			err = models.ApplyOmSettingsChange(tx, s.settingsRegistry, target, nil, settingsPrincipal, write)
			if err != nil {
				return err
			}
		}
		settings, err = models.GetOmSettings(tx.Querier, s.settingsRegistry, target)
		return err
	})
	if err != nil {
		return nil, "", enactError(err)
	}
	return settings, "", nil
}

// enactError maps a storage change's failure to its gRPC status: a refusal keeps its code, anything else is Internal.
func enactError(err error) error {
	_, ok := status.FromError(err)
	if ok {
		return err
	}
	return status.Error(codes.Internal, err.Error())
}

// lockLiveProject share-locks a project scope's row, which a project delete locks too, and refuses a removed project.
func lockLiveProject(tx *reform.TX, projectID string) error {
	if projectID == "" {
		return nil
	}
	var one int
	err := tx.QueryRow("SELECT 1 FROM om_projects WHERE id = $1 AND removed_at IS NULL FOR SHARE", projectID).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return status.Error(codes.InvalidArgument, "project_id is not a live project")
	case err != nil:
		return status.Errorf(codes.Internal, "failed to lock project %s: %s", projectID, err)
	default:
		return nil
	}
}

// backupStoragePlan is what a storage change writes at its scope.
type backupStoragePlan struct {
	values map[string]json.RawMessage
	// credentials are new typed keys, unwrapped only by the secret write.
	credentials *backupStorageCredentials
	removals    []string
	// dropKeys deletes the scope's typed keys while their key is not registered.
	dropKeys bool
}

// planBackupStorageChange turns a change into what its scope writes, keeping typed keys bound to the storage they
// were typed for and leaving no keys behind a storage that does not use them.
func planBackupStorageChange(
	q *reform.Querier, reg *models.OmSettingsRegistry, target models.OmSettingTarget, change backupStorageChange,
) (backupStoragePlan, error) {
	plan := backupStoragePlan{values: map[string]json.RawMessage{}}
	removeKeys := func() {
		if typedKeysOpen(reg) {
			plan.removals = append(plan.removals, backupCredentialsKey)
		} else {
			plan.dropKeys = true
		}
	}

	if change.inheritStorage {
		plan.removals = append(plan.removals, backupStorageKey)
		removeKeys()
		return plan, nil
	}
	current, err := scopeBackupStorage(q, target)
	if err != nil {
		return plan, err
	}

	if change.storage == nil {
		scopeUsesKeys := current != nil && current.CredentialSource == credentialSourcePMM
		switch {
		case change.credentials != nil && !scopeUsesKeys:
			return plan, status.Error(codes.InvalidArgument, "credentials need this scope's storage to have credential source pmm")
		case change.credentials != nil:
			plan.credentials = change.credentials
			return plan, nil
		case scopeUsesKeys:
			return plan, status.Error(codes.InvalidArgument,
				"clear_credentials would leave this scope's storage with credential source pmm without keys")
		default:
			removeKeys()
			return plan, nil
		}
	}

	plan.values[backupStorageKey] = change.storageJSON
	if change.storage.CredentialSource != credentialSourcePMM {
		if change.credentials != nil {
			return plan, status.Error(codes.InvalidArgument, "credentials need credential source pmm")
		}
		removeKeys()
		return plan, nil
	}
	if change.credentials != nil {
		plan.credentials = change.credentials
		return plan, nil
	}
	scopeKeys, err := models.OmScopeSecretID(q, target, backupCredentialsKey)
	if err != nil {
		return plan, err
	}
	if change.clearCredentials || scopeKeys == "" {
		return plan, status.Error(codes.InvalidArgument, "credential source pmm needs keys at the same scope")
	}
	field := keysTargetChange(current, *change.storage)
	if field != "" {
		return plan, status.Errorf(codes.InvalidArgument, "%s changed; send new credentials for the new storage", field)
	}
	return plan, nil
}

// keysTargetChange names the first field that moves a storage away from the one its scope's keys were typed for,
// or "" when the keys still apply.
func keysTargetChange(current *backupStorage, next backupStorage) string {
	if current == nil || current.CredentialSource != credentialSourcePMM {
		return "credential_source"
	}
	var was, will backupStorageS3
	if current.S3 != nil {
		was = *current.S3
	}
	if next.S3 != nil {
		will = *next.S3
	}
	switch {
	case current.Type != next.Type:
		return "type"
	case was.Endpoint != will.Endpoint:
		return "s3.endpoint"
	case was.Region != will.Region:
		return "s3.region"
	case was.Bucket != will.Bucket:
		return "s3.bucket"
	default:
		return ""
	}
}

// scopeBackupStorage reads the storage a scope sets itself, or nil when it inherits one.
func scopeBackupStorage(q *reform.Querier, target models.OmSettingTarget) (*backupStorage, error) {
	raw, err := models.OmStoredSetting(q, target, backupStorageKey)
	if err != nil || raw == nil {
		return nil, err
	}
	storage, err := decodeBackupStorage(raw)
	if err != nil {
		return nil, fmt.Errorf("the stored backup storage does not decode: %w", err)
	}
	return &storage, nil
}

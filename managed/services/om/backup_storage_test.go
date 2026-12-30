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
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/interceptors"
)

// The canary is a key that must never leave om_secrets in clear text.
const (
	canaryAccessKeyID     = "AKIABK2CANARY0000001"
	canarySecretAccessKey = "bk2-canary-secret-9f8e7d6c5b4a39281706f5e4d3c2b1a0"
)

// backupStorageService returns a service with the backup settings keys, typed keys open.
func backupStorageService(t *testing.T) *Service {
	t.Helper()
	return backupStorageServiceOn(t, parallelTestDB(t), true)
}

// backupStorageServiceOn returns a service on db with the backup settings keys, typed keys open or closed.
func backupStorageServiceOn(t *testing.T, db *reform.DB, typedKeys bool) *Service {
	t.Helper()
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(reg, typedKeys))
	return &Service{db: db, l: logrus.WithField("test", t.Name()), settingsRegistry: reg}
}

// newProject creates a project and returns its id.
func newProject(t *testing.T, db *reform.DB) string {
	t.Helper()
	project, err := models.CreateOmProject(db.Querier, "p-"+uuid.NewString()[:8], nil)
	require.NoError(t, err)
	return project.ID
}

// assertKeysOnlyEncrypted checks that no canary value is stored anywhere but in an encrypted om_secrets row.
func assertKeysOnlyEncrypted(t *testing.T, svc *Service) {
	t.Helper()
	var secrets int
	require.NoError(t, svc.db.QueryRow("SELECT count(*) FROM om_secrets").Scan(&secrets))
	assert.Positive(t, secrets, "the om_secrets check reads stored rows")
	for _, query := range []string{
		"SELECT count(*) FROM om_secrets WHERE payload::text LIKE '%' || $1 || '%'",
		"SELECT count(*) FROM om_settings WHERE value::text LIKE '%' || $1 || '%'",
		"SELECT count(*) FROM om_operations WHERE params::text LIKE '%' || $1 || '%' OR principal::text LIKE '%' || $1 || '%'",
	} {
		for _, canary := range []string{canaryAccessKeyID, canarySecretAccessKey} {
			var n int
			require.NoError(t, svc.db.QueryRow(query, canary).Scan(&n))
			assert.Equal(t, 0, n, query)
		}
	}
}

// leaveKeysUnderHost stores a host storage over a project's keys directly, as no change through the RPC leaves them.
func leaveKeysUnderHost(t *testing.T, db *reform.DB, projectID string) {
	t.Helper()
	raw, err := json.Marshal(backupStorageFromProto(hostStorageProto))
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_settings SET value = $1 WHERE project_id = $2 AND key = $3", raw, projectID, backupStorageKey)
	require.NoError(t, err)
}

var (
	pmmStorageProto = &omv1.BackupStorage{
		Type:             omv1.BackupStorageType_BACKUP_STORAGE_TYPE_S3_COMPATIBLE,
		S3:               &omv1.BackupStorageS3{Endpoint: "https://minio.lab:9000", Bucket: "pmm"},
		CredentialSource: omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_PMM,
	}
	hostStorageProto = &omv1.BackupStorage{
		Type:             omv1.BackupStorageType_BACKUP_STORAGE_TYPE_S3,
		S3:               &omv1.BackupStorageS3{Region: "us-east-1", Bucket: "pmm"},
		CredentialSource: omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_HOST,
	}
	fsStorageProto = &omv1.BackupStorage{
		Type:       omv1.BackupStorageType_BACKUP_STORAGE_TYPE_FILESYSTEM,
		Filesystem: &omv1.BackupStorageFilesystem{Path: "/mnt/pbm"},
	}
	canaryCredentials = &omv1.BackupStorageCredentials{AccessKeyId: canaryAccessKeyID, SecretAccessKey: canarySecretAccessKey}
)

func otherCredentials(id string) *omv1.BackupStorageCredentials {
	return &omv1.BackupStorageCredentials{AccessKeyId: "AKIA" + id, SecretAccessKey: "other-" + id}
}

// projectKeysSecretID returns the id of the project's typed keys row, or "" when it has none.
func projectKeysSecretID(t *testing.T, svc *Service, projectID string) string {
	t.Helper()
	id, err := models.OmScopeSecretID(svc.db.Querier, models.ProjectSettingTarget(projectID), backupCredentialsKey)
	require.NoError(t, err)
	return id
}

func countProjectSecrets(t *testing.T, svc *Service, projectID string) int {
	t.Helper()
	var n int
	require.NoError(t, svc.db.QueryRow("SELECT count(*) FROM om_secrets WHERE project_id = $1", projectID).Scan(&n))
	return n
}

// projectStorage returns the storage the project sets itself, or nil.
func projectStorage(t *testing.T, svc *Service, projectID string) *backupStorage {
	t.Helper()
	storage, err := scopeBackupStorage(svc.db.Querier, models.ProjectSettingTarget(projectID))
	require.NoError(t, err)
	return storage
}

func TestUpdateBackupStorage(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	update := func(req *omv1.UpdateBackupStorageRequest) (*omv1.UpdateBackupStorageResponse, error) {
		return svc.UpdateBackupStorage(ctx, req)
	}
	forProject := func(projectID string, req *omv1.UpdateBackupStorageRequest) *omv1.UpdateBackupStorageRequest {
		req.ProjectId = &projectID
		return req
	}
	refused := func(t *testing.T, err error, code codes.Code, msg string) {
		t.Helper()
		require.Error(t, err)
		assert.Equal(t, status.Error(code, msg), err)
	}

	t.Run("a request that asks nothing or contradicts itself", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{}))
		refused(t, err, codes.InvalidArgument, "set one of storage, inherit_storage, credentials or clear_credentials")
		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto, InheritStorage: true}))
		refused(t, err, codes.InvalidArgument, "set only one of storage or inherit_storage")
		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Credentials: canaryCredentials, ClearCredentials: true}))
		refused(t, err, codes.InvalidArgument, "credentials cannot be set with inherit_storage or clear_credentials")
		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Credentials: canaryCredentials, InheritStorage: true}))
		refused(t, err, codes.InvalidArgument, "credentials cannot be set with inherit_storage or clear_credentials")
	})

	t.Run("a storage whose stored form is too large is refused before anything is written", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		escaped := &omv1.BackupStorage{
			Type:       omv1.BackupStorageType_BACKUP_STORAGE_TYPE_FILESYSTEM,
			Filesystem: &omv1.BackupStorageFilesystem{Path: "/" + strings.Repeat("<", 1000)},
		}
		_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: escaped}))
		refused(t, err, codes.InvalidArgument, "settings: value for 'backup.storage' is invalid: the value must be at most 4096 bytes")
		assert.Equal(t, 0, countSettingsChanges(t, svc, projectID))
	})

	t.Run("a pmm storage with keys writes both in one change", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		before := countSettingsChanges(t, svc, projectID)

		resp, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials}))
		require.NoError(t, err)
		assert.Equal(t, before+1, countSettingsChanges(t, svc, projectID))
		require.Len(t, resp.GetSettings(), 2)
		storage := findSetting(resp.GetSettings(), backupStorageKey)
		assert.True(t, storage.GetAdminOnly())
		assert.True(t, storage.GetConvergesOntoHosts())
		assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_PROJECT, storage.GetSource())
		assert.Equal(t, "https://minio.lab:9000", storage.GetValue().GetStructValue().GetFields()["s3"].GetStructValue().GetFields()["endpoint"].GetStringValue())
		keys := findSetting(resp.GetSettings(), backupCredentialsKey)
		assert.True(t, keys.GetSecret())
		assert.True(t, keys.GetIsSet())
		assert.Nil(t, keys.GetValue())

		firstID := projectKeysSecretID(t, svc, projectID)
		require.NotEmpty(t, firstID)
		var stored []byte
		require.NoError(t, svc.db.QueryRow("SELECT value FROM om_settings WHERE project_id = $1 AND key = $2", projectID, backupCredentialsKey).Scan(&stored))
		assert.JSONEq(t, `{"secret_id":"`+firstID+`"}`, string(stored))
		secret, err := models.FindOmSecretByID(svc.db.Querier, firstID)
		require.NoError(t, err)
		var payload backupCredentialsPayload
		require.NoError(t, json.Unmarshal([]byte(secret.Payload), &payload))
		assert.Equal(t, canarySecretAccessKey, payload.SecretAccessKey)
		assertKeysOnlyEncrypted(t, svc)

		t.Run("a rotation keeps one row", func(t *testing.T) {
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Credentials: otherCredentials("ROTATED")}))
			require.NoError(t, err)
			assert.Equal(t, 1, countProjectSecrets(t, svc, projectID))
			assert.NotEqual(t, firstID, projectKeysSecretID(t, svc, projectID), "a rotation stores a new row")
		})

		t.Run("a pmm storage without keys keeps the scope's keys while its bucket stays", func(t *testing.T) {
			keysID := projectKeysSecretID(t, svc, projectID)
			changed := cloneStorage(pmmStorageProto)
			changed.PathTemplate = "{cluster_id}"
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: changed}))
			require.NoError(t, err)
			assert.Equal(t, keysID, projectKeysSecretID(t, svc, projectID))
		})

		t.Run("a pmm storage at another type, endpoint, region or bucket needs new keys", func(t *testing.T) {
			keysID := projectKeysSecretID(t, svc, projectID)
			for field, change := range map[string]func(*omv1.BackupStorage){
				"type": func(s *omv1.BackupStorage) {
					s.Type = omv1.BackupStorageType_BACKUP_STORAGE_TYPE_S3
					s.S3 = &omv1.BackupStorageS3{Region: "us-east-1", Bucket: "pmm"}
				},
				"s3.endpoint": func(s *omv1.BackupStorage) { s.S3.Endpoint = "https://other.lab:9000" },
				"s3.region":   func(s *omv1.BackupStorage) { s.S3.Region = "eu-1" },
				"s3.bucket":   func(s *omv1.BackupStorage) { s.S3.Bucket = "pmm-other" },
			} {
				changed := cloneStorage(pmmStorageProto)
				change(changed)
				_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: changed}))
				refused(t, err, codes.InvalidArgument, field+" changed; send new credentials for the new storage")
			}
			assert.Equal(t, keysID, projectKeysSecretID(t, svc, projectID))

			changed := cloneStorage(pmmStorageProto)
			changed.S3.Bucket = "pmm-other"
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: changed, Credentials: otherCredentials("MOVED")}))
			require.NoError(t, err)
			assert.NotEqual(t, keysID, projectKeysSecretID(t, svc, projectID))
			assert.Equal(t, 1, countProjectSecrets(t, svc, projectID))
		})

		t.Run("clearing the keys of a pmm storage is refused", func(t *testing.T) {
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{ClearCredentials: true}))
			refused(t, err, codes.InvalidArgument, "clear_credentials would leave this scope's storage with credential source pmm without keys")
			_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, ClearCredentials: true}))
			refused(t, err, codes.InvalidArgument, "credential source pmm needs keys at the same scope")
			assert.NotEmpty(t, projectKeysSecretID(t, svc, projectID))
		})

		t.Run("switching to host deletes the keys", func(t *testing.T) {
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto, Credentials: canaryCredentials}))
			refused(t, err, codes.InvalidArgument, "credentials need credential source pmm")

			_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto}))
			require.NoError(t, err)
			assert.Equal(t, credentialSourceHost, projectStorage(t, svc, projectID).CredentialSource)
			assert.Empty(t, projectKeysSecretID(t, svc, projectID))
			assert.Equal(t, 0, countProjectSecrets(t, svc, projectID))

			_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Credentials: canaryCredentials}))
			refused(t, err, codes.InvalidArgument, "credentials need this scope's storage to have credential source pmm")
			before := countSettingsChanges(t, svc, projectID)
			_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{ClearCredentials: true}))
			require.NoError(t, err)
			assert.Equal(t, before, countSettingsChanges(t, svc, projectID), "clearing absent keys records nothing")
		})

		t.Run("inheriting removes the storage and its keys", func(t *testing.T) {
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials}))
			require.NoError(t, err)
			resp, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{InheritStorage: true}))
			require.NoError(t, err)
			assert.Nil(t, projectStorage(t, svc, projectID))
			assert.Equal(t, 0, countProjectSecrets(t, svc, projectID))
			assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_DEFAULT, findSetting(resp.GetSettings(), backupStorageKey).GetSource())
			assert.False(t, findSetting(resp.GetSettings(), backupCredentialsKey).GetIsSet())
			params := lastSettingsChangeParams(t, svc, projectID)
			assert.Equal(t, "delete", params["verb"])
			assert.Equal(t, []any{backupStorageKey, backupCredentialsKey}, params["keys"])
		})

		t.Run("keys left under another credential source do not carry to a pmm storage", func(t *testing.T) {
			_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials}))
			require.NoError(t, err)
			leaveKeysUnderHost(t, svc.db, projectID)
			_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto}))
			refused(t, err, codes.InvalidArgument, "credential_source changed; send new credentials for the new storage")
			assertKeysOnlyEncrypted(t, svc)
		})
	})

	t.Run("a pmm storage needs keys at its own scope", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		_, err := update(&omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("GLOBAL")})
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := update(&omv1.UpdateBackupStorageRequest{InheritStorage: true})
			assert.NoError(t, err)
		})

		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto}))
		refused(t, err, codes.InvalidArgument, "credential source pmm needs keys at the same scope")
		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Credentials: canaryCredentials}))
		refused(t, err, codes.InvalidArgument, "credentials need this scope's storage to have credential source pmm")
	})

	t.Run("a filesystem storage deletes the scope's keys", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		_, err := update(&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto, Credentials: canaryCredentials})
		require.NoError(t, err)
		target := models.ProjectSettingTarget(projectID)
		id, err := models.OmScopeSecretID(svc.db.Querier, target, backupCredentialsKey)
		require.NoError(t, err)
		require.NotEmpty(t, id)

		_, err = update(&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: fsStorageProto})
		require.NoError(t, err)
		id, err = models.OmScopeSecretID(svc.db.Querier, target, backupCredentialsKey)
		require.NoError(t, err)
		assert.Empty(t, id)
		var n int
		require.NoError(t, svc.db.QueryRow("SELECT count(*) FROM om_secrets WHERE project_id = $1", projectID).Scan(&n))
		assert.Equal(t, 0, n)
	})

	t.Run("invalid values are refused without quoting them", func(t *testing.T) {
		projectID := newProject(t, svc.db)
		bad := cloneStorage(hostStorageProto)
		bad.S3.Bucket = "Secret-Looking-Bucket"
		_, err := update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: bad}))
		refused(t, err, codes.InvalidArgument, "settings: value for 'backup.storage' is invalid: "+
			"s3.bucket must be a DNS-compliant bucket name of 3-63 lower-case letters, digits, dots and hyphens, not an IP address")

		for _, req := range []*omv1.UpdateBackupStorageRequest{
			{Credentials: &omv1.BackupStorageCredentials{AccessKeyId: strings.Repeat("A", 129) + "CANARY", SecretAccessKey: "s"}},
			{Credentials: &omv1.BackupStorageCredentials{AccessKeyId: "A", SecretAccessKey: strings.Repeat("s", 257) + "CANARY"}},
			{Storage: &omv1.BackupStorage{}},
		} {
			err := req.Validate()
			require.Error(t, err, "the request validator refuses it")
			assert.NotContains(t, err.Error(), "CANARY")
		}

		spaced := &omv1.BackupStorageCredentials{AccessKeyId: "AKIA CANARY", SecretAccessKey: canarySecretAccessKey}
		_, err = update(forProject(projectID, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: spaced}))
		refused(t, err, codes.InvalidArgument, "settings: value for 'backup.storage.credentials' is invalid: "+
			"access_key_id must be 1-128 printable ASCII characters without spaces, double quotes or backslashes, and not start with a single quote")
	})

	t.Run("the cluster must be managed", func(t *testing.T) {
		unknown := uuid.NewString()
		_, err := update(&omv1.UpdateBackupStorageRequest{ClusterId: &unknown, Storage: hostStorageProto})
		refused(t, err, codes.NotFound, "managed cluster "+unknown+" was not found")

		clusterID := lockCluster(t, svc.db.Querier)
		_, err = svc.db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, clusterID)
		require.NoError(t, err)
		_, err = update(&omv1.UpdateBackupStorageRequest{ClusterId: &clusterID, Storage: hostStorageProto})
		refused(t, err, codes.FailedPrecondition, "cluster "+clusterID+" is monitored, not a managed cluster")
		storage, err := scopeBackupStorage(svc.db.Querier, models.ClusterSettingTarget(clusterID))
		require.NoError(t, err)
		assert.Nil(t, storage)
	})
}

func TestUpdateBackupStorageTypedKeysClosed(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := backupStorageServiceOn(t, db, false)
	open := backupStorageServiceOn(t, db, true)
	ctx := t.Context()
	projectID := newProject(t, svc.db)

	_, err := svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: hostStorageProto, Credentials: canaryCredentials})
	assert.Equal(t, errTypedKeysClosed, err)
	_, err = svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto})
	assert.Equal(t, status.Error(codes.FailedPrecondition, "typed storage keys are not available yet; use credential source host"), err)

	resp, err := svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: hostStorageProto})
	require.NoError(t, err)
	require.Len(t, resp.GetSettings(), 1, "the keys setting is not registered")
	assert.Equal(t, credentialSourceHost, projectStorage(t, svc, projectID).CredentialSource)

	_, err = svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, InheritStorage: true})
	require.NoError(t, err)
	assert.Nil(t, projectStorage(t, svc, projectID))

	// storedKeys returns a cluster whose pmm storage and keys were stored while typed keys were open.
	storedKeys := func(t *testing.T) string {
		t.Helper()
		projectID := newProject(t, db)
		_, err := open.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto, Credentials: canaryCredentials})
		require.NoError(t, err)
		require.Equal(t, 1, countProjectSecrets(t, svc, projectID))
		return projectID
	}
	keysGone := func(t *testing.T, projectID string) {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_settings WHERE project_id = $1 AND key = $2", projectID, backupCredentialsKey).Scan(&n))
		assert.Equal(t, 0, n, "the keys row is deleted")
		assert.Equal(t, 0, countProjectSecrets(t, svc, projectID), "the keys secret is deleted")
	}

	t.Run("a storage that uses no keys deletes stored keys and records it", func(t *testing.T) {
		for name, tc := range map[string]struct {
			req    *omv1.UpdateBackupStorageRequest
			params map[string]any
		}{
			"inherit_storage": {
				req:    &omv1.UpdateBackupStorageRequest{InheritStorage: true},
				params: map[string]any{"verb": "delete", "keys": []any{backupStorageKey, backupCredentialsKey}},
			},
			"host": {
				req: &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto},
				params: map[string]any{
					"verb": "update", "keys": []any{backupStorageKey}, "removed_keys": []any{backupCredentialsKey},
				},
			},
			"filesystem": {
				req: &omv1.UpdateBackupStorageRequest{Storage: fsStorageProto},
				params: map[string]any{
					"verb": "update", "keys": []any{backupStorageKey}, "removed_keys": []any{backupCredentialsKey},
				},
			},
		} {
			t.Run(name, func(t *testing.T) {
				projectID := storedKeys(t)
				tc.req.ProjectId = &projectID
				_, err := svc.UpdateBackupStorage(ctx, tc.req)
				require.NoError(t, err)
				keysGone(t, projectID)
				params := lastSettingsChangeParams(t, svc, projectID)
				for key, want := range tc.params {
					assert.Equal(t, want, params[key], key)
				}
				assert.Equal(t, tc.params["removed_keys"], params["removed_keys"])
			})
		}
	})

	t.Run("clear_credentials deletes stored keys a pmm storage does not use", func(t *testing.T) {
		projectID := storedKeys(t)
		_, err := svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, ClearCredentials: true})
		assert.Equal(t, status.Error(codes.InvalidArgument,
			"clear_credentials would leave this scope's storage with credential source pmm without keys"), err)
		assert.Equal(t, 1, countProjectSecrets(t, svc, projectID))

		leaveKeysUnderHost(t, db, projectID)
		before := countSettingsChanges(t, svc, projectID)
		_, err = svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, ClearCredentials: true})
		require.NoError(t, err)
		keysGone(t, projectID)
		assert.Equal(t, before+1, countSettingsChanges(t, svc, projectID))
		params := lastSettingsChangeParams(t, svc, projectID)
		assert.Equal(t, "delete", params["verb"])
		assert.Equal(t, []any{backupCredentialsKey}, params["keys"])

		_, err = svc.UpdateBackupStorage(ctx, &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, ClearCredentials: true})
		require.NoError(t, err)
		assert.Equal(t, before+1, countSettingsChanges(t, svc, projectID), "clearing absent keys records nothing")
	})
}

func TestEnactBackupStorageFailsAsInternal(t *testing.T) {
	t.Parallel()
	inherit := backupStorageChange{inheritStorage: true}
	enact := func(
		t *testing.T, typedKeys bool, target models.OmSettingTarget, change backupStorageChange, prepare func(sqlmock.Sqlmock),
	) error {
		t.Helper()
		db, mock := mockDB(t)
		reg := models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(reg, typedKeys))
		svc := &Service{db: db, l: logrus.WithField("test", t.Name()), settingsRegistry: reg}
		mock.ExpectBegin()
		prepare(mock)
		mock.ExpectRollback()
		_, _, err := svc.enactBackupStorage(t.Context(), target, change)
		return err
	}
	lockScope := func(mock sqlmock.Sqlmock) {
		mock.ExpectExec(regexp.QuoteMeta("SELECT pg_advisory_xact_lock($1, hashtext($2))")).WillReturnResult(sqlmock.NewResult(0, 0))
	}

	t.Run("locking the project", func(t *testing.T) {
		err := enact(t, true, models.ProjectSettingTarget("p-1"), inherit, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT 1 FROM om_projects WHERE id = $1 AND removed_at IS NULL FOR SHARE")).
				WithArgs("p-1").WillReturnError(errConnectionReset)
		})
		assert.Equal(t, status.Error(codes.Internal, "failed to lock project p-1: connection reset"), err)
	})

	t.Run("locking the scope", func(t *testing.T) {
		err := enact(t, true, models.GlobalSettingTarget(), inherit, func(mock sqlmock.Sqlmock) {
			failNext(mock, "SELECT pg_advisory_xact_lock($1, hashtext($2))")
		})
		assert.Equal(t, status.Error(codes.Internal, "failed to lock the settings scope: connection reset"), err)
	})

	t.Run("dropping keys whose key is not registered", func(t *testing.T) {
		err := enact(t, false, models.GlobalSettingTarget(), inherit, func(mock sqlmock.Sqlmock) {
			lockScope(mock)
			failNext(mock, "DELETE FROM om_settings WHERE key = $1")
		})
		assert.Equal(t, status.Error(codes.Internal, "failed to delete setting: connection reset"), err)
	})

	t.Run("writing the storage", func(t *testing.T) {
		host, err := backupStorageChangeOf(&omv1.UpdateBackupStorageRequest{Storage: hostStorageProto}, true)
		require.NoError(t, err)
		err = enact(t, true, models.GlobalSettingTarget(), host, func(mock sqlmock.Sqlmock) {
			lockScope(mock)
			noSettings := func() {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT key, value FROM om_settings WHERE cluster_id IS NULL AND project_id IS NULL")).
					WillReturnRows(sqlmock.NewRows([]string{"key", "value"}))
			}
			noSettings()
			noSettings()
			mock.ExpectExec(regexp.QuoteMeta("UPDATE om_settings SET value = $1")).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO "om_settings"`)).WillReturnError(errConnectionReset)
		})
		assert.Equal(t, status.Error(codes.Internal, "failed to insert setting: connection reset"), err)
	})
}

func TestEnactBackupStorageRefusesARemovedProject(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	projectID := newProject(t, svc.db)
	require.NoError(t, models.DeleteOmProject(svc.db.Querier, projectID))

	change, err := backupStorageChangeOf(&omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials}, true)
	require.NoError(t, err)
	_, _, err = svc.enactBackupStorage(t.Context(), models.ProjectSettingTarget(projectID), change)
	assert.Equal(t, status.Error(codes.InvalidArgument, "project_id is not a live project"), err)
	var n int
	require.NoError(t, svc.db.QueryRow("SELECT count(*) FROM om_secrets WHERE project_id = $1", projectID).Scan(&n))
	assert.Equal(t, 0, n, "no keys are stored for a removed project")
}

func TestEnactBackupStorageWaitsForTheScopeLock(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	projectID := newProject(t, svc.db)
	target := models.ProjectSettingTarget(projectID)
	_, err := svc.UpdateBackupStorage(t.Context(), &omv1.UpdateBackupStorageRequest{
		ProjectId: &projectID, Storage: pmmStorageProto, Credentials: canaryCredentials,
	})
	require.NoError(t, err)

	tx, err := svc.db.Begin()
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	require.NoError(t, models.LockOmSettingScope(tx.Querier, target))

	done := make(chan error, 1)
	go func() {
		_, err := svc.UpdateBackupStorage(t.Context(), &omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto})
		done <- err
	}()
	select {
	case err := <-done:
		require.FailNow(t, "the change did not wait for the scope lock", "%v", err)
	case <-time.After(300 * time.Millisecond):
	}

	_, err = models.DropOmSettingOverride(tx.Querier, target, backupCredentialsKey)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, status.Error(codes.InvalidArgument, "credential source pmm needs keys at the same scope"), <-done,
		"the waiting change plans against the keys the first transaction removed")
}

func TestUpdateSettingsRefusesBackupStorage(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()

	for key, value := range map[string]any{
		backupCredentialsKey: map[string]any{"access_key_id": canaryAccessKeyID, "secret_access_key": canarySecretAccessKey},
		backupStorageKey:     map[string]any{"type": "filesystem", "filesystem": map[string]any{"path": "/mnt/pbm"}},
	} {
		values, err := structpb.NewStruct(map[string]any{key: value, backupEnabledKey: true})
		require.NoError(t, err)
		_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
		require.Error(t, err, key)
		assert.NotContains(t, err.Error(), "CANARY")
	}

	values, err := structpb.NewStruct(map[string]any{backupCredentialsKey: map[string]any{"access_key_id": "x"}})
	require.NoError(t, err)
	_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	assert.Equal(t, status.Error(codes.InvalidArgument,
		"setting backup.storage.credentials is secret, and UpdateSettings takes no secret; use UpdateBackupStorage"), err)
	_, err = svc.DeleteSettingOverride(ctx, &omv1.DeleteSettingOverrideRequest{Key: backupStorageKey})
	assert.Equal(t, status.Error(codes.InvalidArgument, "setting backup.storage changes only through its operation"), err)

	values, err = structpb.NewStruct(map[string]any{backupEnabledKey: true})
	require.NoError(t, err)
	_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	require.NoError(t, err)
}

// TestBackupStorageRequestLog runs the RPCs through the request-logging interceptor at debug level.
func TestBackupStorageRequestLog(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	projectID := newProject(t, svc.db)
	hooks := logrus.StandardLogger().ReplaceHooks(make(logrus.LevelHooks))
	hook := logrustest.NewGlobal()
	level := logrus.GetLevel()
	logrus.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() {
		logrus.SetLevel(level)
		logrus.StandardLogger().ReplaceHooks(hooks)
	})

	call := func(method string, req any, handler grpc.UnaryHandler) error {
		passThrough := func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			return handler(ctx, req)
		}
		info := &grpc.UnaryServerInfo{FullMethod: "/om.v1.OmService/" + method}
		_, err := interceptors.UnaryAdd(passThrough)(t.Context(), req, info, handler)
		return err
	}
	logged := func() string {
		var b strings.Builder
		for _, entry := range hook.AllEntries() {
			b.WriteString(entry.Message)
			b.WriteString("\n")
		}
		hook.Reset()
		return b.String()
	}

	err := call("UpdateBackupStorage",
		&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto, Credentials: canaryCredentials},
		func(ctx context.Context, req any) (any, error) {
			return svc.UpdateBackupStorage(ctx, req.(*omv1.UpdateBackupStorageRequest))
		})
	require.NoError(t, err)
	out := logged()
	assert.Contains(t, out, "Request:")
	assert.Contains(t, out, "***REDACTED***")
	assert.NotContains(t, out, canaryAccessKeyID)
	assert.NotContains(t, out, canarySecretAccessKey)

	err = call("UpdateBackupStorage",
		&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: hostStorageProto, Credentials: canaryCredentials},
		func(ctx context.Context, req any) (any, error) {
			return svc.UpdateBackupStorage(ctx, req.(*omv1.UpdateBackupStorageRequest))
		})
	require.Error(t, err)
	out = logged()
	assert.Contains(t, out, "credentials need credential source pmm")
	assert.NotContains(t, out, canarySecretAccessKey)

	leaky := cloneStorage(pmmStorageProto)
	leaky.CredentialSource = omv1.BackupCredentialSource_BACKUP_CREDENTIAL_SOURCE_HOST
	leaky.S3.Endpoint = "https://" + canaryAccessKeyID + ":" + canarySecretAccessKey + "@minio.lab:9000/?secret_key=" + canarySecretAccessKey +
		"&access_key=" + canaryAccessKeyID
	err = call("UpdateBackupStorage",
		&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: leaky},
		func(ctx context.Context, req any) (any, error) {
			return svc.UpdateBackupStorage(ctx, req.(*omv1.UpdateBackupStorageRequest))
		})
	require.Error(t, err)
	out = logged()
	assert.Contains(t, out, "s3.endpoint must be an http or https URL")
	assert.NotContains(t, out, canaryAccessKeyID)
	assert.NotContains(t, out, canarySecretAccessKey)

	keys, err := structpb.NewStruct(map[string]any{backupCredentialsKey: map[string]any{
		"access_key_id": canaryAccessKeyID, "secret_access_key": canarySecretAccessKey,
	}})
	require.NoError(t, err)
	err = call("UpdateSettings", &omv1.UpdateSettingsRequest{ProjectId: &projectID, Values: keys},
		func(ctx context.Context, req any) (any, error) {
			return svc.UpdateSettings(ctx, req.(*omv1.UpdateSettingsRequest))
		})
	require.Error(t, err)
	out = logged()
	assert.Contains(t, out, "use UpdateBackupStorage")
	assert.Contains(t, out, backupCredentialsKey)
	assert.NotContains(t, out, canaryAccessKeyID)
	assert.NotContains(t, out, canarySecretAccessKey)
}

func countSettingsChanges(t *testing.T, svc *Service, projectID string) int {
	t.Helper()
	var n int
	require.NoError(t, svc.db.QueryRow(
		"SELECT count(*) FROM om_operations WHERE kind = 'settings_change' AND params->>'project_id' = $1", projectID).Scan(&n))
	return n
}

func lastSettingsChangeParams(t *testing.T, svc *Service, projectID string) map[string]any {
	t.Helper()
	var raw []byte
	require.NoError(t, svc.db.QueryRow(
		"SELECT params FROM om_operations WHERE kind = 'settings_change' AND params->>'project_id' = $1 "+
			"ORDER BY created_at DESC LIMIT 1",
		projectID).Scan(&raw))
	var params map[string]any
	require.NoError(t, json.Unmarshal(raw, &params))
	return params
}

// cloneStorage returns a deep copy of a storage, so a test can change it.
func cloneStorage(s *omv1.BackupStorage) *omv1.BackupStorage {
	return proto.Clone(s).(*omv1.BackupStorage)
}

// setSetting writes one setting through the API at a scope; both ids nil is the global one.
func setSetting(ctx context.Context, svc *Service, projectID, clusterID *string, key string, value any) error {
	values, err := structpb.NewStruct(map[string]any{key: value})
	if err != nil {
		return err
	}
	_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{ProjectId: projectID, ClusterId: clusterID, Values: values})
	return err
}

// startBlocked runs f and checks that it waits.
func startBlocked(t *testing.T, f func() error) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		require.FailNow(t, "the call did not wait", "%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	return done
}

// TestSettingsWriteLocksTheClusterFirst has a release's locks, the cluster and then its settings, meet settings writes.
func TestSettingsWriteLocksTheClusterFirst(t *testing.T) { //nolint:tparallel
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	_, clusterID := projectCluster(t, svc.db)

	for name, write := range map[string]func() error{
		"update": func() error { return setSetting(ctx, svc, nil, &clusterID, backupEnabledKey, false) },
		"delete": func() error {
			_, err := svc.DeleteSettingOverride(ctx, &omv1.DeleteSettingOverrideRequest{ClusterId: &clusterID, Key: backupEnabledKey})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, setSetting(ctx, svc, nil, &clusterID, backupEnabledKey, true))
			var written <-chan error
			require.NoError(t, svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
				require.NoError(t, refuseClusterPbmWork(tx, clusterID))
				written = startBlocked(t, write)
				return deleteClusterBackupSettings(tx, clusterID)
			}))
			assert.NoError(t, <-written)
		})
	}
}

func TestSettingsWriteWaitsForTheProjectDelete(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	projectID := newProject(t, svc.db)

	var written <-chan error
	require.NoError(t, svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		require.NoError(t, models.DeleteOmProject(tx.Querier, projectID))
		written = startBlocked(t, func() error { return setSetting(ctx, svc, &projectID, nil, backupEnabledKey, true) })
		return nil
	}))
	assert.Equal(t, status.Errorf(codes.InvalidArgument, "invalid argument: project '%s' is not a live project", projectID), <-written)
}

func TestFirstSettingsWritesOfOneKeyWait(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()

	var written <-chan error
	require.NoError(t, svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		target := models.GlobalSettingTarget()
		require.NoError(t, models.LockOmSettingScope(tx.Querier, target))
		require.NoError(t, models.ApplyOmSettingsChange(tx, svc.settingsRegistry, target, nil, settingsPrincipal, models.OmSettingsChange{
			Values: map[string]json.RawMessage{backupEnabledKey: json.RawMessage("true")},
		}))
		written = startBlocked(t, func() error { return setSetting(ctx, svc, nil, nil, backupEnabledKey, false) })
		return nil
	}))
	assert.NoError(t, <-written)
}

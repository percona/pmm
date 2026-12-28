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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// managedCluster is a managed cluster as import leaves it: a replica set, two data-bearing members, and
// the automation user's owned item and its current cluster-scoped secret.
type managedCluster struct {
	clusterID    string
	replicaSetID string
	memberIDs    []string
	secretID     string
	itemID       string
}

func newManagedCluster(t *testing.T, db *reform.DB, origin models.OmClusterOrigin) managedCluster {
	t.Helper()
	creatorID := uuid.New().String()
	require.NoError(t, db.Insert(&models.OmOperation{
		ID: creatorID, Kind: importKind, KindVersion: 1, Status: models.OmOperationSucceeded,
		Version: 1, ParamsRevision: 1, Trigger: models.OmTriggerUser,
		Principal: []byte(`{}`), Params: []byte(`{}`), ErrorFields: []byte("{}"),
	}))
	clusterID := uuid.New().String()
	require.NoError(t, models.CreateOmCluster(db.Querier, &models.OmCluster{
		ID: clusterID, Name: "rs0", Kind: models.OmClusterReplicaSet,
		Origin: origin, Status: models.OmClusterManaged, CreatedBy: creatorID,
	}, ""))
	replicaSetID := uuid.New().String()
	require.NoError(t, db.Insert(&models.OmReplicaSet{
		ID: replicaSetID, ClusterID: clusterID, Name: "rs0", Role: models.OmReplicaSetRolePlain,
	}))
	memberIDs := make([]string, 0, 2)
	for i, host := range []string{"node-a", "node-b"} {
		memberID := uuid.New().String()
		rsMember := int32(i)
		require.NoError(t, db.Insert(&models.OmClusterMember{
			ID: memberID, ClusterID: clusterID, ReplicaSetRef: &replicaSetID,
			Process: models.OmMemberMongod, Host: host, RSMemberID: &rsMember,
			State: models.OmMemberAccepted, AddedByOperation: creatorID,
		}))
		memberIDs = append(memberIDs, memberID)
	}
	secretID := uuid.New().String()
	username := automationUsername
	require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
		ID: secretID, Purpose: importSecretAutomation, ClusterID: &clusterID, ReplicaSetRef: &replicaSetID,
		Generation: models.OmSecretCurrent, Username: &username, Payload: "automation-pw",
	}))
	itemID := uuid.New().String()
	require.NoError(t, db.Insert(&models.OmOwnedItem{
		ID: itemID, ClusterID: clusterID, ReplicaSetRef: &replicaSetID, Kind: "user",
		NaturalKey: username, Action: models.OmOwnedCreated, Purpose: importSecretAutomation,
		State: models.OmOwnedPresent, OnRelease: models.OmOnReleaseRemove, SecretID: &secretID,
		CreatedByOperation: creatorID,
	}))
	return managedCluster{clusterID, replicaSetID, memberIDs, secretID, itemID}
}

// insertReleaseOp records a running release operation bound to the cluster, as the driver does after the
// trigger seals it, so a finalize hook has the operation to settle under.
func insertReleaseOp(t *testing.T, db *reform.DB, origin models.OmClusterOrigin, clusterID string) *models.OmOperation {
	t.Helper()
	params := []byte(`{"cluster_id":"` + clusterID + `","origin":"` + string(origin) + `"}`)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: releaseKind, KindVersion: 1, ClusterID: &clusterID,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1, Trigger: models.OmTriggerUser,
		Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func raiseClusterAttention(t *testing.T, db *reform.DB, clusterID string) {
	t.Helper()
	_, err := db.Exec(
		"SELECT om_attention_upsert($1, $2, $3, $4, $5, $6, $7, $8)",
		clusterID, "operation_failed", "cluster", clusterID, "", []byte("{}"), []byte("{}"), time.Now())
	require.NoError(t, err)
}

func runReleaseOnSucceeded(t *testing.T, db *reform.DB, op *models.OmOperation) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return releaseOnSucceeded(tx, op)
	}))
}

func TestReleaseOnEnterRunningCannotLockTheCluster(t *testing.T) {
	tx, mock := mockTx(t)
	failNext(mock, "SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE")

	err := releaseOnEnterRunning(tx, &models.OmOperation{ID: "op-1", Params: []byte(`{"cluster_id": "c-1"}`)})
	require.Error(t, err)
	assert.Equal(t, "failed to lock cluster c-1: connection reset", err.Error())
}

func TestReleaseOnSucceededTombstonesImportedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newManagedCluster(t, db, models.OmClusterImported)
	op := insertReleaseOp(t, db, models.OmClusterImported, fixture.clusterID)
	raiseClusterAttention(t, db, fixture.clusterID)

	runReleaseOnSucceeded(t, db, op)

	var itemState string
	require.NoError(t, db.QueryRow("SELECT state FROM om_owned_items WHERE id = $1", fixture.itemID).Scan(&itemState))
	assert.Equal(t, string(models.OmOwnedRemoved), itemState, "the automation user owned item is settled")

	var secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE id = $1", fixture.secretID).Scan(&secrets))
	assert.Equal(t, 0, secrets, "the automation secret is deleted")

	var clusterStatus string
	var removedAt *time.Time
	require.NoError(t, db.QueryRow(
		"SELECT status, removed_at FROM om_clusters WHERE id = $1", fixture.clusterID).Scan(&clusterStatus, &removedAt))
	assert.Equal(t, string(models.OmClusterRemoved), clusterStatus)
	assert.NotNil(t, removedAt, "an imported cluster is tombstoned so the sweep re-adds it as monitored")

	var liveMembers int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1 AND removed_at IS NULL", fixture.clusterID).Scan(&liveMembers))
	assert.Equal(t, 0, liveMembers, "members are tombstoned")

	var attention int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_attention WHERE cluster_id = $1", fixture.clusterID).Scan(&attention))
	assert.Equal(t, 0, attention, "the cluster's attention is cleared")
}

func TestReleaseOnSucceededHandsInstalledToMonitored(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newManagedCluster(t, db, models.OmClusterInstalled)
	op := insertReleaseOp(t, db, models.OmClusterInstalled, fixture.clusterID)

	runReleaseOnSucceeded(t, db, op)

	var clusterStatus, origin string
	var removedAt *time.Time
	require.NoError(t, db.QueryRow(
		"SELECT status, origin, removed_at FROM om_clusters WHERE id = $1", fixture.clusterID).Scan(&clusterStatus, &origin, &removedAt))
	assert.Equal(t, string(models.OmClusterMonitored), clusterStatus, "an installed cluster is handed back to monitored")
	assert.Equal(t, string(models.OmClusterInstalled), origin, "its origin stays installed")
	assert.Nil(t, removedAt, "its rows are kept, not tombstoned")

	var liveMembers int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1 AND removed_at IS NULL", fixture.clusterID).Scan(&liveMembers))
	assert.Equal(t, 2, liveMembers, "the members stay live")

	var itemState string
	require.NoError(t, db.QueryRow("SELECT state FROM om_owned_items WHERE id = $1", fixture.itemID).Scan(&itemState))
	assert.Equal(t, string(models.OmOwnedRemoved), itemState, "the automation user is still settled")
}

func TestReleaseOnSucceededKeepsKeepItems(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newManagedCluster(t, db, models.OmClusterInstalled)
	op := insertReleaseOp(t, db, models.OmClusterInstalled, fixture.clusterID)
	keepID := uuid.New().String()
	require.NoError(t, db.Insert(&models.OmOwnedItem{
		ID: keepID, ClusterID: fixture.clusterID, Kind: "marker", NaturalKey: "install",
		Action: models.OmOwnedCreated, Purpose: "marker", State: models.OmOwnedPresent,
		OnRelease: models.OmOnReleaseKeep, CreatedByOperation: op.ID,
	}))

	runReleaseOnSucceeded(t, db, op)

	var keepState string
	require.NoError(t, db.QueryRow("SELECT state FROM om_owned_items WHERE id = $1", keepID).Scan(&keepState))
	assert.Equal(t, string(models.OmOwnedPresent), keepState, "a keep item survives the release")

	var removeState string
	require.NoError(t, db.QueryRow("SELECT state FROM om_owned_items WHERE id = $1", fixture.itemID).Scan(&removeState))
	assert.Equal(t, string(models.OmOwnedRemoved), removeState, "a remove item is settled")
}

// seedClusterBackupSettings stores the cluster's backup settings, typed keys included, and one setting of another
// feature, returning the keys' secret id.
func seedClusterBackupSettings(t *testing.T, db *reform.DB, clusterID string) string {
	t.Helper()
	secretID := uuid.New().String()
	keysKey := "backup.storage.credentials"
	require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
		ID: secretID, Purpose: "setting", Discriminator: &keysKey, ClusterID: &clusterID,
		Generation: models.OmSecretCurrent, Payload: `{"access_key_id":"AKIASEED","secret_access_key":"seed"}`,
	}))
	for key, value := range map[string]string{
		"backup.storage": `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":"pmm"}`,
		keysKey:          `{"secret_id":"` + secretID + `"}`,
		"backup.enabled": `true`,
		"other.key":      `1`,
	} {
		require.NoError(t, db.Insert(&models.OmSetting{Key: key, ClusterID: &clusterID, Value: []byte(value), UpdatedBy: "t"}))
	}
	return secretID
}

// assertBackupSettingsDropped checks the cluster keeps no backup setting and no typed keys, and keeps its other settings.
func assertBackupSettingsDropped(t *testing.T, db *reform.DB, clusterID, secretID string) {
	t.Helper()
	var backupRows, otherRows, secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_settings WHERE cluster_id = $1 AND key LIKE 'backup.%'", clusterID).Scan(&backupRows))
	assert.Equal(t, 0, backupRows, "the cluster's backup settings are deleted")
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_settings WHERE cluster_id = $1 AND key = 'other.key'", clusterID).Scan(&otherRows))
	assert.Equal(t, 1, otherRows, "another feature's setting stays")
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE id = $1", secretID).Scan(&secrets))
	assert.Equal(t, 0, secrets, "the typed keys are deleted")
}

func TestDeleteClusterBackupSettingsFails(t *testing.T) {
	tx, mock := mockTx(t)
	failNext(mock, "DELETE FROM om_settings WHERE cluster_id = $1 AND key LIKE 'backup.%'")

	err := deleteClusterBackupSettings(tx, "c-1")
	require.EqualError(t, err, "failed to delete the backup settings of cluster c-1: connection reset")
}

func TestReleaseOnSucceededLocksTheClusterFirst(t *testing.T) {
	tx, mock := mockTx(t)
	failNext(mock, "SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE")

	err := releaseOnSucceeded(tx, &models.OmOperation{Params: []byte(`{"cluster_id":"c-1"}`)})
	require.EqualError(t, err, "failed to lock cluster c-1: connection reset")
}

func TestReleaseOnSucceededDropsBackupSettings(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newManagedCluster(t, db, models.OmClusterInstalled)
	secretID := seedClusterBackupSettings(t, db, fixture.clusterID)
	global := "backup.enabled"
	require.NoError(t, db.Insert(&models.OmSetting{Key: global, Value: []byte(`true`), UpdatedBy: "t"}))
	op := insertReleaseOp(t, db, models.OmClusterInstalled, fixture.clusterID)

	runReleaseOnSucceeded(t, db, op)

	assertBackupSettingsDropped(t, db, fixture.clusterID, secretID)

	reg := models.NewOmSettingsRegistry()
	scopes := []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster}
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "backup.storage", Scopes: scopes}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "backup.storage.credentials", Scopes: scopes, Secret: true}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: global, Default: []byte(`false`), Scopes: scopes}))
	settings, err := models.GetOmSettings(db.Querier, reg, models.ClusterSettingTarget(fixture.clusterID))
	require.NoError(t, err)
	got := make(map[string]models.OmEffectiveSetting, len(settings))
	for _, setting := range settings {
		got[setting.Key] = setting
	}
	assert.Equal(t, models.OmSettingSourceDefault, got["backup.storage"].Source, "a later import reads no old storage")
	assert.Nil(t, got["backup.storage"].Value)
	assert.False(t, got["backup.storage.credentials"].IsSet, "a later import reads no old keys")
	assert.Equal(t, models.OmSettingSourceGlobal, got[global].Source, "the global setting stays")
}

func TestReleaseOnSucceededDropsRestoreChecks(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newManagedCluster(t, db, models.OmClusterInstalled)
	insertReport(t, db, fixture.clusterID, uuid.NewString())

	runReleaseOnSucceeded(t, db, insertReleaseOp(t, db, models.OmClusterInstalled, fixture.clusterID))

	assert.Empty(t, restoreCheckIDs(t, db))
}

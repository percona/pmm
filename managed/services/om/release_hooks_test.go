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
	db := lockTestDB(t)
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
	db := lockTestDB(t)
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
	db := lockTestDB(t)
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

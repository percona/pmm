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
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func importOpForConfirm(t *testing.T, db *reform.DB, origin, clusterID string, members []importMember) *models.OmOperation {
	t.Helper()
	params, err := json.Marshal(importParams{
		Route: importRouteAdminCreds, Origin: origin,
		ReplicaSetName: "rs0", ReplicaSetID: uuid.New().String(),
		ClusterID: clusterID, Members: members,
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: importKind, KindVersion: 1,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func insertReusedCluster(t *testing.T, db *reform.DB, clusterID string) {
	t.Helper()
	require.NoError(t, models.CreateOmCluster(db.Querier, &models.OmCluster{
		ID: clusterID, Name: "rs0", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterMonitored, CreatedBy: "migration",
	}, ""))
	require.NoError(t, db.Insert(&models.OmReplicaSet{
		ID: uuid.New().String(), ClusterID: clusterID, Name: "rs0", Role: models.OmReplicaSetRolePlain,
	}))
}

func storeOperationAdminSecret(t *testing.T, db *reform.DB, op *models.OmOperation) {
	t.Helper()
	username := "opadmin"
	expires := time.Now().Add(time.Hour)
	require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
		Purpose: importSecretAdministrator, OperationID: &op.ID, ExpiresAt: &expires,
		Generation: models.OmSecretCurrent, Username: &username, Payload: "admin-pw",
	}))
}

func storeOperationTLSSecrets(t *testing.T, db *reform.DB, op *models.OmOperation) {
	t.Helper()
	for _, purpose := range []string{importSecretTLSCA, importSecretTLSClient} {
		require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
			Purpose: purpose, OperationID: &op.ID,
			Generation: models.OmSecretCurrent, Payload: "tls-material",
		}))
	}
}

func runImportEnterRunning(t *testing.T, db *reform.DB, op *models.OmOperation) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnEnterRunning(tx, op)
	}))
}

func TestImportOnEnterRunningAdoptsTheCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	op := importOpForConfirm(t, db, importOriginImported, clusterID, []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0},
		{MemberID: uuid.New().String(), Host: "node-b", RSMemberID: 1},
		{MemberID: uuid.New().String(), Host: "node-c", RSMemberID: 2, IsArbiter: true},
	})
	runImportEnterRunning(t, db, op)

	var name, origin, clusterStatus string
	require.NoError(t, db.QueryRow(
		"SELECT name, origin, status FROM om_clusters WHERE id = $1", clusterID).Scan(&name, &origin, &clusterStatus))
	assert.Equal(t, "rs0", name)
	assert.Equal(t, string(models.OmClusterImported), origin)
	assert.Equal(t, string(models.OmClusterImporting), clusterStatus)

	var replicaSets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_replica_sets WHERE cluster_id = $1 AND name = 'rs0'", clusterID).Scan(&replicaSets))
	assert.Equal(t, 1, replicaSets)

	var memberCount, accepted int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1", clusterID).Scan(&memberCount))
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1 AND state = 'accepted'", clusterID).Scan(&accepted))
	assert.Equal(t, 3, memberCount, "every member, arbiter included, is adopted")
	assert.Equal(t, 3, accepted, "members are adopted as accepted")

	var pendingSecrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = 'automation' AND generation = 'pending'",
		op.ID).Scan(&pendingSecrets))
	assert.Equal(t, 1, pendingSecrets, "the automation credential is provisioned pending")

	var boundCluster string
	require.NoError(t, db.QueryRow(
		"SELECT cluster_id FROM om_operations WHERE id = $1", op.ID).Scan(&boundCluster))
	assert.Equal(t, clusterID, boundCluster, "the operation is linked to the cluster it created")
}

func TestImportOnEnterRunningShowCommandReusesTheShownPassword(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	operationID := uuid.New().String()
	params, err := json.Marshal(importParams{
		Route: importRouteShowCommand, Origin: importOriginImported,
		ReplicaSetName: "rs0", ReplicaSetID: uuid.New().String(), ClusterID: clusterID,
		Members: []importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}},
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: operationID, Kind: importKind, KindVersion: 1,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	username := automationUsername
	require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
		Purpose: importSecretAutomation, OperationID: &operationID, Generation: models.OmSecretPending,
		Username: &username, Payload: "shown-pw",
	}))

	runImportEnterRunning(t, db, op)

	var clusterSecretID string
	require.NoError(t, db.QueryRow(
		"SELECT id FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND generation = $3 AND cluster_id IS NOT NULL",
		operationID, importSecretAutomation, models.OmSecretPending).Scan(&clusterSecretID))
	secret, err := models.FindOmSecretByID(db.Querier, clusterSecretID)
	require.NoError(t, err)
	assert.Equal(t, "shown-pw", string(secret.Payload), "the cluster-scoped secret reuses the password the command showed")

	var opScoped int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND cluster_id IS NULL",
		operationID, importSecretAutomation).Scan(&opScoped))
	assert.Equal(t, 0, opScoped, "the operation-scoped secret is dropped once the cluster-scoped one holds the password")
}

func TestImportOnEnterRunningIsIdempotent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	op := importOpForConfirm(t, db, importOriginImported, clusterID,
		[]importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}})

	runImportEnterRunning(t, db, op)
	runImportEnterRunning(t, db, op)

	var clusters, members, secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_clusters WHERE id = $1", clusterID).Scan(&clusters))
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1", clusterID).Scan(&members))
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = 'automation'", op.ID).Scan(&secrets))
	assert.Equal(t, 1, clusters, "a re-run creates no second cluster")
	assert.Equal(t, 1, members, "a re-run creates no second member")
	assert.Equal(t, 1, secrets, "a re-run creates no second automation secret")
}

func TestImportOnEnterRunningReuseBindsWithoutCreating(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	insertReusedCluster(t, db, clusterID)
	op := importOpForConfirm(t, db, importOriginInstalled, clusterID, nil)

	runImportEnterRunning(t, db, op)

	var clusters int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_clusters WHERE name = 'rs0'").Scan(&clusters))
	assert.Equal(t, 1, clusters, "a reuse binds the migrated cluster and creates no second one")
	var boundCluster string
	require.NoError(t, db.QueryRow(
		"SELECT cluster_id FROM om_operations WHERE id = $1", op.ID).Scan(&boundCluster))
	assert.Equal(t, clusterID, boundCluster, "the operation is linked to the reused cluster")
}

func TestImportOnSucceededManagesTheClusterAndAdoptsTheUser(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	op := importOpForConfirm(t, db, importOriginImported, clusterID,
		[]importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}})
	runImportEnterRunning(t, db, op)
	storeOperationAdminSecret(t, db, op)
	storeOperationTLSSecrets(t, db, op)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnSucceeded(tx, op)
	}))

	var clusterStatus string
	require.NoError(t, db.QueryRow("SELECT status FROM om_clusters WHERE id = $1", clusterID).Scan(&clusterStatus))
	assert.Equal(t, string(models.OmClusterManaged), clusterStatus)

	var generation string
	var secretOpID *string
	require.NoError(t, db.QueryRow(
		"SELECT generation, operation_id FROM om_secrets WHERE cluster_id = $1 AND purpose = 'automation'",
		clusterID).Scan(&generation, &secretOpID))
	assert.Equal(t, string(models.OmSecretCurrent), generation, "the automation secret is promoted to current")
	assert.Nil(t, secretOpID, "and loses its operation scope")

	var owned int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_owned_items WHERE cluster_id = $1 AND kind = 'user' AND purpose = 'automation' AND state = 'present'",
		clusterID).Scan(&owned))
	assert.Equal(t, 1, owned, "the automation user is recorded as owned, to remove on release")

	var adminSecrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = 'administrator'", op.ID).Scan(&adminSecrets))
	assert.Equal(t, 0, adminSecrets, "the administrator secret is deleted on success")

	var tlsSecrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose IN ('tls_ca', 'tls_client')", op.ID).Scan(&tlsSecrets))
	assert.Equal(t, 0, tlsSecrets, "the operation's TLS secrets are deleted on success")
}

func TestImportOnTerminalTombstonesImportedRows(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	op := importOpForConfirm(t, db, importOriginImported, clusterID,
		[]importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}})
	runImportEnterRunning(t, db, op)
	storeOperationTLSSecrets(t, db, op)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnTerminal(tx, op)
	}))

	var clusterStatus string
	var removedAt *time.Time
	require.NoError(t, db.QueryRow(
		"SELECT status, removed_at FROM om_clusters WHERE id = $1", clusterID).Scan(&clusterStatus, &removedAt))
	assert.Equal(t, string(models.OmClusterRemoved), clusterStatus)
	assert.NotNil(t, removedAt)

	var liveMembers, liveReplicaSets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1 AND removed_at IS NULL", clusterID).Scan(&liveMembers))
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_replica_sets WHERE cluster_id = $1 AND removed_at IS NULL", clusterID).Scan(&liveReplicaSets))
	assert.Equal(t, 0, liveMembers, "members are tombstoned")
	assert.Equal(t, 0, liveReplicaSets, "the replica set is tombstoned")

	var automationSecrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = 'automation'", op.ID).Scan(&automationSecrets))
	assert.Equal(t, 0, automationSecrets, "the operation's automation secret is deleted")

	var tlsSecrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose IN ('tls_ca', 'tls_client')", op.ID).Scan(&tlsSecrets))
	assert.Equal(t, 0, tlsSecrets, "the operation's TLS secrets are deleted")
}

func TestImportOnTerminalPreservesTheReusedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	insertReusedCluster(t, db, clusterID)
	op := importOpForConfirm(t, db, importOriginInstalled, clusterID, nil)
	runImportEnterRunning(t, db, op)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnTerminal(tx, op)
	}))

	var clusterStatus string
	var removedAt *time.Time
	require.NoError(t, db.QueryRow(
		"SELECT status, removed_at FROM om_clusters WHERE id = $1", clusterID).Scan(&clusterStatus, &removedAt))
	assert.Equal(t, string(models.OmClusterMonitored), clusterStatus, "a reused cluster is left monitored, not tombstoned")
	assert.Nil(t, removedAt)
}

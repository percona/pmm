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

func TestImportOnEnterRunningAdoptsTheCluster(t *testing.T) {
	db := lockTestDB(t)
	clusterID := uuid.New().String()
	members := []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0},
		{MemberID: uuid.New().String(), Host: "node-b", RSMemberID: 1},
		{MemberID: uuid.New().String(), Host: "node-c", RSMemberID: 2, IsArbiter: true},
	}
	op := importOpForConfirm(t, db, importOriginImported, clusterID, members)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnEnterRunning(tx, op)
	}))

	var name, origin, status string
	require.NoError(t, db.QueryRow(
		"SELECT name, origin, status FROM om_clusters WHERE id = $1", clusterID).Scan(&name, &origin, &status))
	assert.Equal(t, "rs0", name)
	assert.Equal(t, string(models.OmClusterImported), origin)
	assert.Equal(t, string(models.OmClusterImporting), status)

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

	var boundCluster string
	require.NoError(t, db.QueryRow(
		"SELECT cluster_id FROM om_operations WHERE id = $1", op.ID).Scan(&boundCluster))
	assert.Equal(t, clusterID, boundCluster, "the operation is linked to the cluster it created")
}

func TestImportOnEnterRunningIsIdempotent(t *testing.T) {
	db := lockTestDB(t)
	clusterID := uuid.New().String()
	op := importOpForConfirm(t, db, importOriginImported, clusterID,
		[]importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}})

	for range 2 {
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return importOnEnterRunning(tx, op)
		}))
	}

	var clusters, members int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_clusters WHERE id = $1", clusterID).Scan(&clusters))
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1", clusterID).Scan(&members))
	assert.Equal(t, 1, clusters, "a re-run creates no second cluster")
	assert.Equal(t, 1, members, "a re-run creates no second member")
}

func TestImportOnEnterRunningReuseBindsWithoutCreating(t *testing.T) {
	db := lockTestDB(t)
	clusterID := uuid.New().String()
	require.NoError(t, models.CreateOmCluster(db.Querier, &models.OmCluster{
		ID: clusterID, Name: "rs0", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterMonitored, CreatedBy: "migration",
	}, ""))
	op := importOpForConfirm(t, db, importOriginInstalled, clusterID, nil)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnEnterRunning(tx, op)
	}))

	var clusters int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_clusters WHERE name = 'rs0'").Scan(&clusters))
	assert.Equal(t, 1, clusters, "a reuse binds the migrated cluster and creates no second one")
	var boundCluster string
	require.NoError(t, db.QueryRow(
		"SELECT cluster_id FROM om_operations WHERE id = $1", op.ID).Scan(&boundCluster))
	assert.Equal(t, clusterID, boundCluster, "the operation is linked to the reused cluster")
}

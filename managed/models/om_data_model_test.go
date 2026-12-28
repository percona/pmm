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

package models_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/testdb"
)

func omTestDB(t *testing.T) *reform.DB {
	t.Helper()
	t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, filepath.Join(t.TempDir(), "encryption.key"))
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	return reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
}

func newCluster(t *testing.T, q *reform.Querier) string {
	t.Helper()
	c := &models.OmCluster{
		ID: uuid.New().String(), Name: "rs0", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterInstalling, CreatedBy: "tester",
	}
	require.NoError(t, q.Insert(c))
	return c.ID
}

func newOperation(t *testing.T, q *reform.Querier, clusterID *string) string {
	t.Helper()
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "install", KindVersion: 1, ClusterID: clusterID,
		Status: models.OmOperationRunning, Trigger: models.OmTriggerUser, Principal: []byte(`{"kind":"user"}`),
	}
	require.NoError(t, q.Insert(op))
	return op.ID
}

func newReplicaSet(t *testing.T, q *reform.Querier, clusterID, rsID string) string {
	t.Helper()
	rs := &models.OmReplicaSet{
		ID: uuid.New().String(), ClusterID: clusterID, Name: "rs0", ReplicaSetID: &rsID,
		Role: models.OmReplicaSetRolePlain,
	}
	require.NoError(t, q.Insert(rs))
	return rs.ID
}

func TestOmAppendClusterState(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)

	var v1 *models.OmClusterState
	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		s, err := models.AppendClusterState(tx, clusterID, 1, []byte(`{"fcv":"7.0"}`), opID)
		v1 = s
		return err
	})
	require.NoError(t, err)
	assert.Equal(t, int32(1), v1.Version)

	cluster := &models.OmCluster{ID: clusterID}
	require.NoError(t, db.Reload(cluster))
	require.NotNil(t, cluster.StateVersion)
	assert.Equal(t, int32(1), *cluster.StateVersion)

	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		s, err := models.AppendClusterState(tx, clusterID, 1, []byte(`{"fcv":"7.0"}`), opID)
		if err == nil {
			assert.Equal(t, int32(2), s.Version)
		}
		return err
	})
	require.NoError(t, err)

	t.Run("rejects update and delete", func(t *testing.T) {
		_, err := db.Exec("UPDATE om_cluster_states SET schema_version = 9 WHERE cluster_id = $1 AND version = 1", clusterID)
		require.Error(t, err)
		_, err = db.Exec("DELETE FROM om_cluster_states WHERE cluster_id = $1 AND version = 1", clusterID)
		require.Error(t, err)
	})
}

func TestLinkInstalledMember(t *testing.T) {
	db := omTestDB(t)
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "node00"})
	require.NoError(t, err)
	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)
	addr, port := node.NodeID, uint16(27017)
	service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "node00-mongod", NodeID: node.NodeID, Address: &addr, Port: &port,
	})
	require.NoError(t, err)
	exporter, err := models.CreateAgent(db.Querier, models.MongoDBExporterType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID, ServiceID: service.ServiceID, SkipConnectionCheck: true,
	})
	require.NoError(t, err)

	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)
	rsRef := newReplicaSet(t, db.Querier, clusterID, "rs0-id")
	rsMemberID := int32(0)
	member := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rsRef, Process: models.OmMemberMongod,
		Host: "node00", RSMemberID: &rsMemberID, State: models.OmMemberAccepted, AddedByOperation: opID,
	}
	require.NoError(t, db.Insert(member))

	require.NoError(t, models.LinkInstalledMember(db.Querier, clusterID, "node00", node.NodeID, service.ServiceID, exporter.AgentID))

	require.NoError(t, db.Reload(member))
	require.NotNil(t, member.NodeID)
	assert.Equal(t, node.NodeID, *member.NodeID)
	require.NotNil(t, member.ServiceID)
	assert.Equal(t, service.ServiceID, *member.ServiceID)
	require.NotNil(t, member.ExporterAgentID)
	assert.Equal(t, exporter.AgentID, *member.ExporterAgentID)

	t.Run("leaves an already-linked member and an unknown host untouched", func(t *testing.T) {
		require.NoError(t, models.LinkInstalledMember(db.Querier, clusterID, "node00", node.NodeID, service.ServiceID, exporter.AgentID))
		require.NoError(t, models.LinkInstalledMember(db.Querier, clusterID, "no-such-host", node.NodeID, service.ServiceID, exporter.AgentID))
		require.NoError(t, db.Reload(member))
		assert.Equal(t, node.NodeID, *member.NodeID)
	})

	t.Run("refuses a service another live member holds", func(t *testing.T) {
		otherID := newCluster(t, db.Querier)
		otherRef := newReplicaSet(t, db.Querier, otherID, "rs1-id")
		other := &models.OmClusterMember{
			ID: uuid.New().String(), ClusterID: otherID, ReplicaSetRef: &otherRef, Process: models.OmMemberMongod,
			Host: "node00", RSMemberID: &rsMemberID, State: models.OmMemberAccepted, AddedByOperation: newOperation(t, db.Querier, &otherID),
		}
		require.NoError(t, db.Insert(other))

		err := models.LinkInstalledMember(db.Querier, otherID, "node00", node.NodeID, service.ServiceID, exporter.AgentID)
		require.ErrorIs(t, err, models.ErrOmServiceLinked)
		require.NoError(t, db.Reload(other))
		assert.Nil(t, other.NodeID)
	})

	t.Run("reports a failed update", func(t *testing.T) {
		hideOmTable(t, db, "om_cluster_members")
		err := models.LinkInstalledMember(db.Querier, clusterID, "node00", node.NodeID, service.ServiceID, exporter.AgentID)
		assertUndefinedTable(t, err, "failed to link the member of cluster "+clusterID+" on host node00: ")
	})
}

// hideOmTable renames a table so that every statement on it fails.
func hideOmTable(t *testing.T, db *reform.DB, table string) {
	t.Helper()
	_, err := db.Exec("ALTER TABLE " + table + " RENAME TO " + table + "_hidden")
	require.NoError(t, err)
}

func assertUndefinedTable(t *testing.T, err error, prefix string) {
	t.Helper()
	var pqErr *pq.Error
	require.ErrorAs(t, err, &pqErr)
	assert.Equal(t, "undefined_table", pqErr.Code.Name())
	assert.Equal(t, prefix+pqErr.Error(), err.Error())
}

func TestFindOmClusterIDByInstallRun(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return models.InsertInstallMarker(tx, uuid.New().String(), clusterID, opID, "run-123")
	}))

	found, err := models.FindOmClusterIDByInstallRun(db.Querier, "run-123")
	require.NoError(t, err)
	assert.Equal(t, clusterID, found)

	_, err = models.FindOmClusterIDByInstallRun(db.Querier, "run-456")
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = db.Exec("UPDATE om_owned_items SET state = 'removed' WHERE cluster_id = $1", clusterID)
	require.NoError(t, err)
	found, err = models.FindOmClusterIDByInstallRun(db.Querier, "run-123")
	require.NoError(t, err)
	assert.Equal(t, clusterID, found, "an uninstalled cluster is found too")

	hideOmTable(t, db, "om_owned_items")
	_, err = models.FindOmClusterIDByInstallRun(db.Querier, "run-123")
	assertUndefinedTable(t, err, "failed to find the cluster of install run run-123: ")
}

func TestReopenOmBootstrapRun(t *testing.T) {
	db := omTestDB(t)
	require.NoError(t, models.MarkOmBootstrapRunRegistered(db.Querier, "run-123"))
	require.NoError(t, models.MarkOmBootstrapRunRegistered(db.Querier, "run-456"))

	require.NoError(t, models.ReopenOmBootstrapRun(db.Querier, "run-123"))
	registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
	require.NoError(t, err)
	assert.Equal(t, map[string]struct{}{"run-456": {}}, registered)

	hideOmTable(t, db, "om_bootstrap_run_configs")
	assertUndefinedTable(t, models.ReopenOmBootstrapRun(db.Querier, "run-123"), "failed to reopen OM bootstrap run run-123: ")
}

func TestLockOmClusterStatus(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		clusterStatus, err := models.LockOmClusterStatus(tx, clusterID)
		require.NoError(t, err)
		assert.Equal(t, models.OmClusterInstalling, clusterStatus)

		return db.InTransactionContext(t.Context(), nil, func(other *reform.TX) error {
			_, err := other.Exec("SET LOCAL lock_timeout = '100ms'")
			require.NoError(t, err)
			_, err = other.Exec("UPDATE om_clusters SET status = 'removing' WHERE id = $1", clusterID)
			return err
		})
	})
	var pqErr *pq.Error
	require.ErrorAs(t, err, &pqErr)
	assert.Equal(t, "lock_not_available", pqErr.Code.Name(), "the uninstall waits for the holder")

	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := models.LockOmClusterStatus(tx, uuid.New().String())
		return err
	})
	require.ErrorIs(t, err, models.ErrNotFound)

	hideOmTable(t, db, "om_clusters")
	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := models.LockOmClusterStatus(tx, clusterID)
		return err
	})
	assertUndefinedTable(t, err, "failed to lock cluster "+clusterID+": ")
}

func TestInsertInstallMarker(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)
	markerID := uuid.New().String()

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return models.InsertInstallMarker(tx, markerID, clusterID, opID, "run-123")
	})
	require.NoError(t, err)

	var kind, naturalKey, onRelease, state string
	var spec []byte
	require.NoError(t, db.QueryRow(
		"SELECT kind, natural_key, on_release, state, spec FROM om_owned_items WHERE id = $1", markerID).Scan(
		&kind, &naturalKey, &onRelease, &state, &spec))
	assert.Equal(t, "marker", kind)
	assert.Equal(t, "install", naturalKey)
	assert.Equal(t, "keep", onRelease)
	assert.Equal(t, "present", state)
	assert.JSONEq(t, `{"run_id":"run-123"}`, string(spec))

	t.Run("is idempotent on the marker id", func(t *testing.T) {
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return models.InsertInstallMarker(tx, markerID, clusterID, opID, "run-123")
		})
		require.NoError(t, err)
		var count int
		require.NoError(t, db.QueryRow(
			"SELECT count(*) FROM om_owned_items WHERE cluster_id = $1 AND kind = 'marker'", clusterID).Scan(&count))
		assert.Equal(t, 1, count)
	})
}

func TestOmSecretEncryptedAtRest(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	rsID := newReplicaSet(t, db.Querier, clusterID, "rs0-id")

	const sentinel = "s3ntinel-automation-password"
	secret := &models.OmSecret{
		Purpose: "automation", ClusterID: &clusterID, ReplicaSetRef: &rsID,
		Generation: models.OmSecretCurrent, Payload: sentinel,
	}
	require.NoError(t, models.CreateOmSecret(db.Querier, secret))
	require.NotEmpty(t, secret.ID)
	assert.Equal(t, sentinel, string(secret.Payload))

	var raw string
	row := db.QueryRow("SELECT payload FROM om_secrets WHERE id = $1", secret.ID)
	require.NoError(t, row.Scan(&raw))
	assert.NotEqual(t, sentinel, raw)
	assert.NotContains(t, raw, sentinel)

	back, err := models.FindOmSecretByID(db.Querier, secret.ID)
	require.NoError(t, err)
	assert.Equal(t, sentinel, string(back.Payload))
}

func TestOmOwnedItemSecretClearedOnSecretDelete(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)

	secret := &models.OmSecret{
		Purpose: "automation", ClusterID: &clusterID,
		Generation: models.OmSecretCurrent, Payload: "pw",
	}
	require.NoError(t, models.CreateOmSecret(db.Querier, secret))

	item := &models.OmOwnedItem{
		ID: uuid.New().String(), ClusterID: clusterID, Kind: "database", NaturalKey: "db0",
		Action: models.OmOwnedCreated, Purpose: "test", State: models.OmOwnedPresent,
		Spec: []byte(`{}`), OnRelease: models.OmOnReleaseKeep, SecretID: &secret.ID,
		CreatedByOperation: opID, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, db.Insert(item))

	_, err := db.Exec("DELETE FROM om_secrets WHERE id = $1", secret.ID)
	require.NoError(t, err)

	require.NoError(t, db.Reload(item))
	assert.Nil(t, item.SecretID)
}

func TestOmCrossClusterReferenceRejected(t *testing.T) {
	db := omTestDB(t)
	clusterA := newCluster(t, db.Querier)
	clusterB := newCluster(t, db.Querier)
	opB := newOperation(t, db.Querier, &clusterB)
	rsA := newReplicaSet(t, db.Querier, clusterA, "rsA-id")

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		m := &models.OmClusterMember{
			ID: uuid.New().String(), ClusterID: clusterB, ReplicaSetRef: &rsA,
			Process: models.OmMemberMongod, Host: "node-x:27017", RSMemberID: new(int32(0)),
			State: models.OmMemberAccepted, AddedByOperation: opB,
		}
		return tx.Insert(m)
	})
	require.Error(t, err)
}

func TestOmLiveUniqueness(t *testing.T) {
	db := omTestDB(t)

	t.Run("mongo_cluster_id is live-unique", func(t *testing.T) {
		id := "shard-cluster-1"
		c1 := &models.OmCluster{ID: uuid.New().String(), Name: "a", Kind: models.OmClusterSharded, Origin: models.OmClusterInstalled, Status: models.OmClusterManaged, CreatedBy: "t", MongoClusterID: &id}
		require.NoError(t, db.Insert(c1))
		c2 := &models.OmCluster{ID: uuid.New().String(), Name: "b", Kind: models.OmClusterSharded, Origin: models.OmClusterImported, Status: models.OmClusterManaged, CreatedBy: "t", MongoClusterID: &id}
		require.Error(t, db.Insert(c2))
	})

	t.Run("replica_set_id is live-unique", func(t *testing.T) {
		cl := newCluster(t, db.Querier)
		_ = newReplicaSet(t, db.Querier, cl, "dup-rs-id")
		rs2 := &models.OmReplicaSet{ID: uuid.New().String(), ClusterID: cl, Name: "rs1", ReplicaSetID: new("dup-rs-id"), Role: models.OmReplicaSetRoleShard}
		require.Error(t, db.Insert(rs2))
	})
}

func TestOmLockConflictCarriesDetail(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	op1 := newOperation(t, db.Querier, &clusterID)
	op2 := newOperation(t, db.Querier, &clusterID)

	_, err := db.Exec("SELECT om_acquire_locks($1::uuid, ARRAY[ARRAY['cluster', $2, 'exclusive']]::text[][])", op1, clusterID)
	require.NoError(t, err)

	_, err = db.Exec("SELECT om_acquire_locks($1::uuid, ARRAY[ARRAY['cluster', $2, 'exclusive']]::text[][])", op2, clusterID)
	require.Error(t, err)
	var pqErr *pq.Error
	require.ErrorAs(t, err, &pqErr)
	assert.Equal(t, "55P03", string(pqErr.Code))
	assert.Contains(t, pqErr.Detail, "holder_operation_id="+op1)
	assert.Contains(t, pqErr.Detail, "requested_mode=exclusive")
}

func TestOmLeaderLease(t *testing.T) {
	db := omTestDB(t)
	acquire := func(who string) int64 {
		var epoch int64
		row := db.QueryRow("SELECT om_acquire_leader_lease($1, '30 seconds'::interval)", who)
		require.NoError(t, row.Scan(&epoch))
		return epoch
	}
	takeover := acquire("node-a")
	assert.Equal(t, int64(2), takeover)
	assert.Equal(t, int64(2), acquire("node-a"))
	assert.Equal(t, int64(3), acquire("node-b"))
}

func TestOmServiceClustersByServiceID(t *testing.T) {
	db := omTestDB(t)
	q := db.Querier

	require.NoError(t, q.Insert(&models.Node{NodeID: "N1", NodeType: models.GenericNodeType, NodeName: "n1"}))
	require.NoError(t, q.Insert(&models.Service{ServiceID: "S1", ServiceType: models.MongoDBServiceType, ServiceName: "svc1", NodeID: "N1"}))
	require.NoError(t, q.Insert(&models.Service{ServiceID: "S3", ServiceType: models.MongoDBServiceType, ServiceName: "svc3", NodeID: "N1"}))

	clusterID := newCluster(t, q)
	opID := newOperation(t, q, &clusterID)
	rsRef := newReplicaSet(t, q, clusterID, uuid.New().String())

	newMember := func(host string, rsMemberID int32, serviceID *string, removed bool) *models.OmClusterMember {
		m := &models.OmClusterMember{
			ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rsRef,
			Process: models.OmMemberMongod, Host: host, RSMemberID: &rsMemberID,
			State: models.OmMemberAccepted, ServiceID: serviceID, AddedByOperation: opID,
		}
		if removed {
			removedAt := time.Now()
			m.RemovedAt = &removedAt
		}
		return m
	}

	svc1 := "S1"
	svc3 := "S3"
	require.NoError(t, q.Insert(newMember("node1:27017", 0, &svc1, false)))
	require.NoError(t, q.Insert(newMember("node2:27017", 1, nil, false)))
	require.NoError(t, q.Insert(newMember("node3:27017", 2, &svc3, true)))

	got, err := models.ServiceClustersByServiceID(q)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, models.ServiceCluster{
		ClusterID: clusterID, Origin: models.OmClusterInstalled, Kind: models.OmClusterReplicaSet,
		Status: models.OmClusterInstalling, ProjectID: models.DefaultOmProjectID,
	}, got[svc1])
	_, hasRemoved := got[svc3]
	assert.False(t, hasRemoved)
}

func TestManagedMemberClusters(t *testing.T) {
	db := omTestDB(t)
	q := db.Querier

	require.NoError(t, q.Insert(&models.Node{NodeID: "N1", NodeType: models.GenericNodeType, NodeName: "n1"}))
	for _, id := range []string{"S1", "S2", "S3", "S4"} {
		require.NoError(t, q.Insert(&models.Service{ServiceID: id, ServiceType: models.MongoDBServiceType, ServiceName: "svc" + id, NodeID: "N1"}))
	}

	tester := "tester"
	project, err := models.CreateOmProject(q, "team-a", &tester)
	require.NoError(t, err)

	managedID := uuid.New().String()
	mongoID := uuid.New().String()
	require.NoError(t, q.Insert(&models.OmCluster{
		ID: managedID, Name: "managed-rs", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterManaged,
		CreatedBy: tester, ProjectID: project.ID, MongoClusterID: &mongoID,
	}))
	managedOp := newOperation(t, q, &managedID)
	managedRS := newReplicaSet(t, q, managedID, uuid.New().String())

	installingID := newCluster(t, q)
	installingOp := newOperation(t, q, &installingID)
	installingRS := newReplicaSet(t, q, installingID, uuid.New().String())

	member := func(clusterID, rsRef, host string, rsMemberID int32, serviceID *string, opID string, removed bool) *models.OmClusterMember {
		m := &models.OmClusterMember{
			ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rsRef,
			Process: models.OmMemberMongod, Host: host, RSMemberID: &rsMemberID,
			State: models.OmMemberAccepted, ServiceID: serviceID, AddedByOperation: opID,
		}
		if removed {
			removedAt := time.Now()
			m.RemovedAt = &removedAt
		}
		return m
	}

	s1, s3, s4 := "S1", "S3", "S4"
	require.NoError(t, q.Insert(member(managedID, managedRS, "node1:27017", 0, &s1, managedOp, false)))
	require.NoError(t, q.Insert(member(managedID, managedRS, "node2:27017", 1, nil, managedOp, false)))
	require.NoError(t, q.Insert(member(managedID, managedRS, "node3:27017", 2, &s3, managedOp, true)))
	require.NoError(t, q.Insert(member(installingID, installingRS, "node4:27017", 0, &s4, installingOp, false)))

	got, err := models.ManagedMemberClusters(q)
	require.NoError(t, err)
	assert.Equal(t, map[string]models.ManagedMember{"S1": {ClusterID: managedID, ProjectID: project.ID}}, got)
}

func TestOmClusterCleanupAbandoned(t *testing.T) {
	db := omTestDB(t)
	q := db.Querier

	id := newCluster(t, q)
	c := &models.OmCluster{ID: id}
	require.NoError(t, q.Reload(c))
	assert.False(t, c.CleanupAbandoned)

	c.CleanupAbandoned = true
	require.NoError(t, q.Update(c))

	reloaded := &models.OmCluster{ID: id}
	require.NoError(t, q.Reload(reloaded))
	assert.True(t, reloaded.CleanupAbandoned)
}

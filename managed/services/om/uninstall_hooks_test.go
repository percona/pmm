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
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeOperationEffects struct {
	settled [][]string
}

func (f *fakeOperationEffects) SettleRemovedNodes(_ context.Context, nodeIDs []string) {
	f.settled = append(f.settled, nodeIDs)
}

func TestUninstallOnEnterRunningRefusesPbm(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	enter := func(clusterID string) (string, error) {
		op := &models.OmOperation{ID: lockOperation(t, db.Querier, clusterID), Params: []byte(`{"cluster_id":"` + clusterID + `"}`)}
		return op.ID, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return uninstallOnEnterRunning(tx, op)
		})
	}
	clusterStatus := func(clusterID string) string {
		var st string
		require.NoError(t, db.QueryRow("SELECT status FROM om_clusters WHERE id = $1", clusterID).Scan(&st))
		return st
	}

	t.Run("an open backup-agent operation", func(t *testing.T) {
		clusterID := lockCluster(t, db.Querier)
		opID := insertPbmOperation(t, db, clusterID, pbmUninstallKind, models.OmOperationChecking)

		_, err := enter(clusterID)
		require.Error(t, err)
		assert.Equal(t, "cluster "+clusterID+" is busy with pbm.uninstall operation "+opID, status.Convert(err).Message())
	})

	t.Run("an installed backup agent", func(t *testing.T) {
		clusterID := lockCluster(t, db.Querier)
		insertPbmPackageItem(t, db, clusterID)

		_, err := enter(clusterID)
		require.Error(t, err)
		assert.Equal(t, "PMM installed Percona Backup for MongoDB on cluster "+clusterID+"; uninstall PBM first",
			status.Convert(err).Message())
	})

	t.Run("a released cluster whose backup agent was handed over moves to removing", func(t *testing.T) {
		clusterID := lockCluster(t, db.Querier)
		insertPbmPackageItem(t, db, clusterID)
		_, err := db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, clusterID)
		require.NoError(t, err)

		_, err = enter(clusterID)
		require.NoError(t, err)
		assert.Equal(t, string(models.OmClusterRemoving), clusterStatus(clusterID))
	})

	t.Run("no backup agent restarts the deadline and moves the cluster to removing", func(t *testing.T) {
		clusterID := lockCluster(t, db.Querier)

		opID, err := enter(clusterID)
		require.NoError(t, err)
		assert.Equal(t, string(models.OmClusterRemoving), clusterStatus(clusterID))
		var deadline time.Time
		require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", opID).Scan(&deadline))
		assert.WithinDuration(t, time.Now().Add(uninstallDeadline), deadline, time.Minute, "a late confirm gets the whole deadline")
	})

	t.Run("a deadline it cannot restart", func(t *testing.T) {
		tx, mock := mockTx(t)
		mock.ExpectExec(regexp.QuoteMeta("SELECT 1 FROM om_clusters")).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(regexp.QuoteMeta("FROM om_operations")).WillReturnRows(sqlmock.NewRows([]string{"id", "kind"}))
		mock.ExpectQuery(regexp.QuoteMeta("FROM om_locks")).WillReturnRows(sqlmock.NewRows([]string{"operation_id"}))
		mock.ExpectQuery(regexp.QuoteMeta(`FROM "om_write_blocks"`)).WillReturnRows(sqlmock.NewRows([]string{"cluster_id"}))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT status FROM om_clusters")).
			WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(string(models.OmClusterMonitored)))
		failNext(mock, "UPDATE om_operations SET deadline_at")

		err := uninstallOnEnterRunning(tx, &models.OmOperation{ID: "op-1", Params: []byte(`{"cluster_id": "c-1"}`)})
		require.Error(t, err)
		assert.Equal(t, "failed to restart the deadline of operation op-1: connection reset", err.Error())
	})
}

func TestUninstallOnSucceededDropsBackupSettings(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	for _, finish := range []struct {
		name string
		hook func(tx *reform.TX, op *models.OmOperation) error
	}{
		{"succeeded", uninstallOnSucceeded},
		{"abandoned after the teardown began", uninstallOnTerminal},
	} {
		t.Run(finish.name, func(t *testing.T) {
			fixture := newManagedCluster(t, db, models.OmClusterInstalled)
			secretID := seedClusterBackupSettings(t, db, fixture.clusterID)
			started := time.Now()
			op := &models.OmOperation{
				ID: lockOperation(t, db.Querier, fixture.clusterID), StartedAt: &started,
				Params: []byte(`{"cluster_id":"` + fixture.clusterID + `"}`),
			}

			require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return finish.hook(tx, op)
			}))

			assertBackupSettingsDropped(t, db, fixture.clusterID, secretID)
		})
	}
}

func TestUninstallAfterSucceededSettlesMemberNodes(t *testing.T) {
	params, err := json.Marshal(uninstallParams{
		ClusterID: "c1", ClusterName: "rs",
		Members: []uninstallMember{
			{MemberID: "m1", Host: "host-a", NodeID: "node-1"},
			{MemberID: "m2", Host: "host-b", NodeID: "node-2"},
		},
	})
	require.NoError(t, err)
	op := &models.OmOperation{Kind: uninstallKind, Params: params}
	fx := &fakeOperationEffects{}

	uninstallAfterSucceeded(t.Context(), op, fx)

	require.Len(t, fx.settled, 1, "it settles the member nodes once")
	assert.Equal(t, []string{"node-1", "node-2"}, fx.settled[0])
}

func TestUninstallAfterSucceededSkipsAMemberWithoutANode(t *testing.T) {
	params, err := json.Marshal(uninstallParams{
		ClusterID: "c1", ClusterName: "rs",
		Members: []uninstallMember{{MemberID: "m1", Host: "host-a"}},
	})
	require.NoError(t, err)
	op := &models.OmOperation{Kind: uninstallKind, Params: params}
	fx := &fakeOperationEffects{}

	uninstallAfterSucceeded(t.Context(), op, fx)

	assert.Empty(t, fx.settled, "no node means no settle call")
}

func TestDeregisterClusterServices(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := uuid.New().String()
	opID := uuid.New().String()

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "node00-dereg"})
	require.NoError(t, err)
	port := uint16(27017)
	address := "127.0.0.1"
	service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "node00-mongod-dereg", NodeID: node.NodeID, Address: &address, Port: &port,
	})
	require.NoError(t, err)

	require.NoError(t, db.Insert(&models.OmCluster{
		ID: clusterID, Name: "rs0-dereg", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterManaged, CreatedBy: opID,
	}))
	require.NoError(t, db.Insert(&models.OmOperation{
		ID: opID, Kind: installKind, KindVersion: 1, ClusterID: &clusterID,
		Status: models.OmOperationSucceeded, Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}))
	rs := &models.OmReplicaSet{ID: uuid.New().String(), ClusterID: clusterID, Name: "rs0-dereg", Role: models.OmReplicaSetRolePlain}
	require.NoError(t, db.Insert(rs))
	rsMemberID := int32(0)
	member := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rs.ID, Process: models.OmMemberMongod,
		Host: "node00-dereg", RSMemberID: &rsMemberID, ServiceID: &service.ServiceID,
		State: models.OmMemberAccepted, AddedByOperation: opID,
	}
	require.NoError(t, db.Insert(member))

	run := func() error {
		return db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return deregisterClusterServices(tx, clusterID)
		})
	}

	require.NoError(t, run())
	_, err = models.FindServiceByID(db.Querier, service.ServiceID)
	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err), "the member's service was deregistered")

	require.NoError(t, run(), "a re-run skips the already-removed service")
}

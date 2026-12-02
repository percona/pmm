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

package inventory

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	commonv1 "github.com/percona/pmm/api/common"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/management/common"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/managed/utils/tests"
	"github.com/percona/pmm/utils/logger"
)

// setup returns vmdb for the custom-label tests (currently skipped via t.Skip).
func setup(t *testing.T) (*ServicesService, *AgentsService, *NodesService, func(t *testing.T), context.Context, *mockPrometheusService) {
	t.Helper()

	uuid.SetRand(&tests.IDReader{})

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	r := &mockAgentsRegistry{}
	r.Test(t)

	vmdb := &mockPrometheusService{}
	vmdb.Test(t)

	state := &mockAgentsStateUpdater{}
	state.Test(t)

	cc := &mockConnectionChecker{}
	cc.Test(t)

	vc := &mockVersionCache{}
	vc.Test(t)

	as := &mockAgentService{}
	as.Test(t)

	sib := &mockServiceInfoBroker{}
	sib.Test(t)

	gc := &mockGrafanaClient{}
	gc.Test(t)

	mgmtServices := &common.MgmtServices{
		BackupService:  nil, // FIXME: &backup.mockBackupService{} is not public
		RestoreService: nil, // FIXME: &backup.mockRestoreService{} does not exist
	}

	teardown := func(t *testing.T) {
		t.Helper()
		uuid.SetRand(nil)

		require.NoError(t, sqlDB.Close())

		r.AssertExpectations(t)
		vmdb.AssertExpectations(t)
		state.AssertExpectations(t)
		cc.AssertExpectations(t)
		sib.AssertExpectations(t)
		gc.AssertExpectations(t)
	}

	return NewServicesService(db, r, state, vmdb, vc, mgmtServices),
		NewAgentsService(db, r, state, vmdb, cc, sib, as),
		NewNodesService(db, r, state, vmdb, gc),
		teardown,
		logger.Set(t.Context(), t.Name()),
		vmdb
}

func TestServices(t *testing.T) {
	t.Run("BasicMySQL", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		actualMySQLService, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)
		expectedService := &inventoryv1.MySQLService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-mysql",
			NodeId:      models.PMMServerNodeID,
			Address:     "127.0.0.1",
			Port:        3306,
		}
		assert.Equal(t, expectedService, actualMySQLService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("RDSServiceRemoving", func(t *testing.T) {
		ss, as, ns, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")
		as.vmdb.(*mockPrometheusService).On("RequestConfigurationUpdate")
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test", InstanceId: "test-instance-id"})
		require.NoError(t, err)

		rdsAgent, err := as.AddRDSExporter(ctx, &inventoryv1.AddRDSExporterParams{
			PmmAgentId:   "pmm-server",
			NodeId:       node.NodeId,
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			AwsSecretKey: "EXAMPLE_SECRET_KEY",
			PushMetrics:  true,
		})
		require.NoError(t, err)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		mySQLService, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql-socket",
			NodeID:      node.NodeId,
			Socket:      new("/var/run/mysqld/mysqld.sock"),
		})
		require.NoError(t, err)

		mySQLAgent, err := as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
			PmmAgentId: "pmm-server",
			ServiceId:  mySQLService.ServiceId,
			Username:   "username",
		})
		require.NoError(t, err)

		err = ss.Remove(ctx, mySQLService.ServiceId, true)
		require.NoError(t, err)

		_, err = ss.Get(ctx, mySQLService.ServiceId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Service with ID "%s" not found.`, mySQLService.ServiceId)), err)

		_, err = as.Get(ctx, rdsAgent.GetRdsExporter().AgentId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Agent with ID %s not found.`, rdsAgent.GetRdsExporter().AgentId)), err)

		_, err = as.Get(ctx, mySQLAgent.GetMysqldExporter().AgentId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Agent with ID %s not found.`, mySQLAgent.GetMysqldExporter().AgentId)), err)

		_, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: node.NodeId})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Node with ID "%s" not found.`, node.NodeId)), err)
	})

	t.Run("RDSServiceChangesUpdateRDSExporterState", func(t *testing.T) {
		ss, as, ns, teardown, ctx, vmdb := setup(t)
		defer teardown(t)

		as.r.(*mockAgentsRegistry).On("IsConnected", mock.Anything).Return(false)
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{RunsOnNodeId: models.PMMServerNodeID})
		require.NoError(t, err)
		pmmAgentID := pmmAgent.GetPmmAgent().AgentId

		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test", InstanceId: "test-instance-id"})
		require.NoError(t, err)

		// Adding the rds_exporter, then adding, changing and removing the Service on its Node.
		ss.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Times(4)
		_, err = as.AddRDSExporter(ctx, &inventoryv1.AddRDSExporterParams{
			PmmAgentId:   pmmAgentID,
			NodeId:       node.NodeId,
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			AwsSecretKey: "EXAMPLE_SECRET_KEY",
		})
		require.NoError(t, err)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		mySQLService, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      node.NodeId,
			Address:     new("test"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)

		vmdb.On("RequestConfigurationUpdate").Once()
		_, err = ss.ChangeService(ctx, &models.ChangeStandardLabelsParams{
			ServiceID:   mySQLService.ServiceId,
			Environment: new("prod"),
		}, nil)
		require.NoError(t, err)

		err = ss.Remove(ctx, mySQLService.ServiceId, false)
		require.NoError(t, err)
	})

	t.Run("AzureServiceRemoving", func(t *testing.T) {
		ss, as, ns, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		as.vmdb.(*mockPrometheusService).On("RequestConfigurationUpdate")
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server").Times(0)
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		node, err := ns.AddRemoteAzureDatabaseNode(ctx, &inventoryv1.AddRemoteAzureNodeParams{NodeName: "test1", Region: "test-region", Address: "test"})
		require.NoError(t, err)

		azureAgent, err := as.AddAzureDatabaseExporter(ctx, &inventoryv1.AddAzureDatabaseExporterParams{
			PmmAgentId:    "pmm-server",
			NodeId:        node.NodeId,
			PushMetrics:   true,
			AzureClientId: "test",
		})
		require.NoError(t, err)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		mySQLService, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql-socket",
			NodeID:      node.NodeId,
			Socket:      new("/var/run/mysqld/mysqld.sock"),
		})
		require.NoError(t, err)

		mySQLAgent, err := as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
			PmmAgentId: "pmm-server",
			ServiceId:  mySQLService.ServiceId,
			Username:   "username",
		})
		require.NoError(t, err)

		err = ss.Remove(ctx, mySQLService.ServiceId, true)
		require.NoError(t, err)

		_, err = ss.Get(ctx, mySQLService.ServiceId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Service with ID "%s" not found.`, mySQLService.ServiceId)), err)

		_, err = as.Get(ctx, azureAgent.GetAzureDatabaseExporter().AgentId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Agent with ID %s not found.`, azureAgent.GetAzureDatabaseExporter().AgentId)), err)

		_, err = as.Get(ctx, mySQLAgent.GetMysqldExporter().AgentId)
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Agent with ID %s not found.`, mySQLAgent.GetMysqldExporter().AgentId)), err)

		_, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: node.NodeId})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf(`Node with ID "%s" not found.`, node.NodeId)), err)
	})

	t.Run("BasicMySQLWithSocket", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		actualMySQLService, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql-socket",
			NodeID:      models.PMMServerNodeID,
			Socket:      new("/var/run/mysqld/mysqld.sock"),
		})
		require.NoError(t, err)
		expectedService := &inventoryv1.MySQLService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-mysql-socket",
			NodeId:      models.PMMServerNodeID,
			Socket:      "/var/run/mysqld/mysqld.sock",
		}
		assert.Equal(t, expectedService, actualMySQLService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("MySQLSocketAddressConflict", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		_, err = ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql-socket-conflict",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Socket:      new("/var/run/mysqld/mysqld.sock"),
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and address cannot be specified together.`), err)
	})

	t.Run("MySQLSocketAndPort", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		_, err = ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql-invalid-port",
			NodeID:      models.PMMServerNodeID,
			Port:        new(uint16(3306)),
			Socket:      new("/var/run/mysqld/mysqld.sock"),
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and port cannot be specified together.`), err)
	})

	t.Run("BasicMongoDB", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		actualMongoDBService, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		expectedMongoDBService := &inventoryv1.MongoDBService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-mongo",
			NodeId:      models.PMMServerNodeID,
			Address:     "127.0.0.1",
			Port:        27017,
		}
		assert.Equal(t, expectedMongoDBService, actualMongoDBService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedMongoDBService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedMongoDBService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("PostgreSQL", func(t *testing.T) {
		t.Run("Basic", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			actualPostgreSQLService, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-postgres",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(5432)),
			})
			require.NoError(t, err)
			expectedPostgreSQLService := &inventoryv1.PostgreSQLService{
				ServiceId:    "00000000-0000-4000-8000-000000000005",
				ServiceName:  "test-postgres",
				DatabaseName: "postgres",
				NodeId:       models.PMMServerNodeID,
				Address:      "127.0.0.1",
				Port:         5432,
			}
			assert.Equal(t, expectedPostgreSQLService, actualPostgreSQLService)

			actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			require.NoError(t, err)
			assert.Equal(t, expectedPostgreSQLService, actualService)

			actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
			require.NoError(t, err)
			require.Len(t, actualServices, 2)
			assert.Equal(t, expectedPostgreSQLService, actualServices[1])

			err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
			require.NoError(t, err)
			actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
			assert.Nil(t, actualService)
		})

		t.Run("WithSocket", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			actualPostgreSQLService, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-postgres",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/var/run/postgresql"),
			})
			require.NoError(t, err)
			expectedPostgreSQLService := &inventoryv1.PostgreSQLService{
				ServiceId:    "00000000-0000-4000-8000-000000000005",
				ServiceName:  "test-postgres",
				DatabaseName: "postgres",
				NodeId:       models.PMMServerNodeID,
				Socket:       "/var/run/postgresql",
			}
			assert.Equal(t, expectedPostgreSQLService, actualPostgreSQLService)

			actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			require.NoError(t, err)
			assert.Equal(t, expectedPostgreSQLService, actualService)

			actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
			require.NoError(t, err)
			require.Len(t, actualServices, 2)
			assert.Equal(t, expectedPostgreSQLService, actualServices[1])

			err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
			require.NoError(t, err)
			actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
			assert.Nil(t, actualService)
		})

		t.Run("WithSocketAddressConflict", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-postgres",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/var/run/postgresql"),
				Address:     new("127.0.0.1"),
				Port:        new(uint16(5432)),
			})

			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Socket and address cannot be specified together."), err)
		})

		t.Run("WithSocketAndPort", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-postgres",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/var/run/postgresql"),
				Port:        new(uint16(5432)),
			})

			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Socket and port cannot be specified together."), err)
		})
	})

	t.Run("Valkey", func(t *testing.T) {
		t.Run("Basic", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			actualValkeyService, err := ss.AddValkey(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-valkey",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(6379)),
			})
			require.NoError(t, err)
			expectedValkeyService := &inventoryv1.ValkeyService{
				ServiceId:   "00000000-0000-4000-8000-000000000005",
				ServiceName: "test-valkey",
				NodeId:      models.PMMServerNodeID,
				Address:     "127.0.0.1",
				Port:        6379,
			}
			assert.Equal(t, expectedValkeyService, actualValkeyService)

			actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			require.NoError(t, err)
			assert.Equal(t, expectedValkeyService, actualService)

			actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
			require.NoError(t, err)
			require.Len(t, actualServices, 2)
			assert.Equal(t, expectedValkeyService, actualServices[1])

			err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
			require.NoError(t, err)
			actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
			assert.Nil(t, actualService)
		})

		t.Run("WithSocket", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			actualValkeyService, err := ss.AddValkey(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-valkey",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/tmp/valkey.sock"),
			})
			require.NoError(t, err)
			expectedValkeyService := &inventoryv1.ValkeyService{
				ServiceId:   "00000000-0000-4000-8000-000000000005",
				ServiceName: "test-valkey",
				NodeId:      models.PMMServerNodeID,
				Socket:      "/tmp/valkey.sock",
			}
			assert.Equal(t, expectedValkeyService, actualValkeyService)

			actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			require.NoError(t, err)
			assert.Equal(t, expectedValkeyService, actualService)

			actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
			require.NoError(t, err)
			require.Len(t, actualServices, 2)
			assert.Equal(t, expectedValkeyService, actualServices[1])

			err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
			require.NoError(t, err)
			actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
			assert.Nil(t, actualService)
		})

		t.Run("WithSocketAddressConflict", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddValkey(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-valkey",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/tmp/valkey.sock"),
				Address:     new("127.0.0.1"),
				Port:        new(uint16(6379)),
			})

			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Socket and address cannot be specified together."), err)
		})

		t.Run("WithSocketAndPort", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddValkey(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-valkey",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/tmp/valkey.sock"),
				Port:        new(uint16(6379)),
			})

			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Socket and port cannot be specified together."), err)
		})
	})

	t.Run("BasicProxySQL", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		actualProxySQLService, err := ss.AddProxySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-proxysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(6033)),
		})
		require.NoError(t, err)
		expectedProxySQLService := &inventoryv1.ProxySQLService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-proxysql",
			NodeId:      models.PMMServerNodeID,
			Address:     "127.0.0.1",
			Port:        6033,
		}
		assert.Equal(t, expectedProxySQLService, actualProxySQLService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedProxySQLService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedProxySQLService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("BasicProxySQLWithSocket", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		actualProxySQLService, err := ss.AddProxySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-proxysql-socket",
			NodeID:      models.PMMServerNodeID,
			Socket:      new("/tmp/proxysql.sock"),
		})
		require.NoError(t, err)
		expectedService := &inventoryv1.ProxySQLService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-proxysql-socket",
			NodeId:      models.PMMServerNodeID,
			Socket:      "/tmp/proxysql.sock",
		}
		assert.Equal(t, expectedService, actualProxySQLService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("ProxySQLSocketAddressConflict", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		_, err = ss.AddProxySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-proxysql-socket-conflict",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Socket:      new("/tmp/proxysql.sock"),
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and address cannot be specified together.`), err)
	})

	t.Run("ProxySQLSocketAndPort", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		_, err = ss.AddProxySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-proxysql-invalid-port",
			NodeID:      models.PMMServerNodeID,
			Port:        new(uint16(6033)),
			Socket:      new("/tmp/proxysql.sock"),
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and port cannot be specified together.`), err)
	})

	t.Run("BasicHAProxyService", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		actualHAProxyService, err := ss.AddHAProxyService(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-haproxy-service",
			NodeID:      models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedHAProxyService := &inventoryv1.HAProxyService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-haproxy-service",
			NodeId:      models.PMMServerNodeID,
		}
		assert.Equal(t, expectedHAProxyService, actualHAProxyService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedHAProxyService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedHAProxyService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("BasicExternalService", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualServices, err := ss.List(ctx, models.ServiceFilters{})
		require.NoError(t, err)
		require.Len(t, actualServices, 1) // PMM Server PostgreSQL

		actualExternalService, err := ss.AddExternalService(ctx, &models.AddDBMSServiceParams{
			ServiceName:   "test-external-service",
			NodeID:        models.PMMServerNodeID,
			ExternalGroup: "external",
		})
		require.NoError(t, err)
		expectedExternalService := &inventoryv1.ExternalService{
			ServiceId:   "00000000-0000-4000-8000-000000000005",
			ServiceName: "test-external-service",
			NodeId:      models.PMMServerNodeID,
			Group:       "external",
		}
		assert.Equal(t, expectedExternalService, actualExternalService)

		actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		require.NoError(t, err)
		assert.Equal(t, expectedExternalService, actualService)

		actualServices, err = ss.List(ctx, models.ServiceFilters{NodeID: models.PMMServerNodeID})
		require.NoError(t, err)
		require.Len(t, actualServices, 2)
		assert.Equal(t, expectedExternalService, actualServices[1])

		err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, actualService)
	})

	t.Run("GetEmptyID", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		actualNode, err := ss.Get(ctx, "")
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Service ID.`), err)
		assert.Nil(t, actualNode)
	})

	t.Run("AddNameNotUnique", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		_, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)

		_, err = ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		tests.AssertGRPCError(t, status.New(codes.AlreadyExists, `Service with name "test-mysql" already exists.`), err)
	})

	t.Run("AddNodeNotFound", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		_, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      "no-such-id",
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Node with ID "no-such-id" not found.`), err)
	})

	t.Run("RemoveNotFound", func(t *testing.T) {
		ss, _, _, teardown, ctx, _ := setup(t)
		defer teardown(t)

		err := ss.Remove(ctx, "no-such-id", false)
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "no-such-id" not found.`), err)
	})

	t.Run("MongoDB", func(t *testing.T) {
		t.Run("WithSocket", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			actualMongoDBService, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-mongodb-socket",
				NodeID:      models.PMMServerNodeID,
				Socket:      new("/tmp/mongodb-27017.sock"),
			})
			require.NoError(t, err)
			expectedService := &inventoryv1.MongoDBService{
				ServiceId:   "00000000-0000-4000-8000-000000000005",
				ServiceName: "test-mongodb-socket",
				NodeId:      models.PMMServerNodeID,
				Socket:      "/tmp/mongodb-27017.sock",
			}
			assert.Equal(t, expectedService, actualMongoDBService)

			actualService, err := ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			require.NoError(t, err)
			assert.Equal(t, expectedService, actualService)

			actualServices, err = ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 2)
			assert.Equal(t, expectedService, actualServices[1])

			err = ss.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
			require.NoError(t, err)
			actualService, err = ss.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
			assert.Nil(t, actualService)
		})

		t.Run("SocketAddressConflict", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-mongodb-socket-conflict",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Socket:      new("/tmp/mongodb-27017.sock"),
			})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and address cannot be specified together.`), err)
		})

		t.Run("SocketAndPort", func(t *testing.T) {
			ss, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			actualServices, err := ss.List(ctx, models.ServiceFilters{})
			require.NoError(t, err)
			require.Len(t, actualServices, 1) // PMM Server PostgreSQL

			_, err = ss.AddProxySQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-mongodb-invalid-port",
				NodeID:      models.PMMServerNodeID,
				Port:        new(uint16(27017)),
				Socket:      new("/tmp/mongodb-27017.sock"),
			})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Socket and port cannot be specified together.`), err)
		})
	})

	t.Run("AddCustomLabels", func(t *testing.T) {
		t.Run("No Service ID", func(t *testing.T) {
			t.Skip("TODO: fix")
			s, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			response, err := s.ChangeService(ctx, &models.ChangeStandardLabelsParams{}, nil)
			assert.Nil(t, response)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Empty Service ID."), err)
		})

		t.Run("Add a label", func(t *testing.T) {
			t.Skip("FIXME: fix")
			s, _, _, teardown, ctx, vmdb := setup(t)
			defer teardown(t)

			vmdb.Mock.On("RequestConfigurationUpdate").Once().Return()

			service, err := models.AddNewService(s.db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: "test-mysql",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
			})
			require.NoError(t, err)

			response, err := s.ChangeService(
				ctx,
				&models.ChangeStandardLabelsParams{
					ServiceID: service.ServiceID,
				},
				&commonv1.StringMap{
					Values: map[string]string{
						"newKey":  "newValue",
						"newKey2": "newValue2",
					},
				},
			)
			assert.NotNil(t, response)
			require.NoError(t, err)

			service, err = models.FindServiceByID(s.db.Querier, service.ServiceID)
			require.NoError(t, err)
			assert.NotNil(t, service)

			labels, err := service.GetCustomLabels()
			require.NoError(t, err)
			assert.Len(t, labels, 2)
			assert.Equal(t, "newValue", labels["newKey"])
			assert.Equal(t, "newValue2", labels["newKey2"])
		})

		t.Run("Replace a label", func(t *testing.T) {
			t.Skip("FIXME: fix")
			s, _, _, teardown, ctx, vmdb := setup(t)
			defer teardown(t)

			vmdb.Mock.On("RequestConfigurationUpdate").Once().Return()

			service, err := models.AddNewService(s.db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: "test-mysql",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
				CustomLabels: map[string]string{
					"newKey":  "newValue",
					"newKey2": "newValue2",
				},
			})
			require.NoError(t, err)

			_, err = s.ChangeService(
				ctx,
				&models.ChangeStandardLabelsParams{
					ServiceID: service.ServiceID,
				},
				&commonv1.StringMap{
					Values: map[string]string{
						"newKey2": "newValue-replaced",
					},
				},
			)

			require.NoError(t, err)

			service, err = models.FindServiceByID(s.db.Querier, service.ServiceID)
			require.NoError(t, err)
			assert.NotNil(t, service)

			labels, err := service.GetCustomLabels()
			require.NoError(t, err)
			assert.Len(t, labels, 2)
			assert.Equal(t, "newValue", labels["newKey"])
			assert.Equal(t, "newValue-replaced", labels["newKey2"])
		})
	})

	t.Run("RemoveCustomLabels", func(t *testing.T) {
		t.Run("No Service ID", func(t *testing.T) {
			s, _, _, teardown, ctx, _ := setup(t)
			defer teardown(t)

			service, err := s.ChangeService(ctx, &models.ChangeStandardLabelsParams{}, nil)
			assert.Nil(t, service)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Empty Service ID."), err)
		})

		t.Run("Remove a label", func(t *testing.T) {
			t.Skip("FIXME: fix")
			s, _, _, teardown, ctx, vmdb := setup(t)
			defer teardown(t)

			vmdb.Mock.On("RequestConfigurationUpdate").Once().Return()

			service, err := models.AddNewService(s.db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: "test-mysql",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
				CustomLabels: map[string]string{
					"newKey":  "newValue",
					"newKey2": "newValue2",
					"newKey3": "newValue3",
				},
			})
			require.NoError(t, err)

			_, err = s.ChangeService(
				ctx,
				&models.ChangeStandardLabelsParams{
					ServiceID: service.ServiceID,
				},
				nil,
			)
			require.NoError(t, err)

			service, err = models.FindServiceByID(s.db.Querier, service.ServiceID)
			require.NoError(t, err)
			assert.NotNil(t, service)

			labels, err := service.GetCustomLabels()
			require.NoError(t, err)
			assert.Len(t, labels, 1)
			assert.Equal(t, "newValue3", labels["newKey3"])
		})
	})
}

func TestRDSExporterLookup(t *testing.T) {
	t.Parallel()
	testdb.SetupEncryption(t)

	row := func(t *testing.T, str reform.Struct) []driver.Value {
		t.Helper()

		values := make([]driver.Value, 0, len(str.Values()))
		for _, v := range str.Values() {
			// A nil pointer is NULL; calling a value-receiver Value on it would panic.
			if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
				values = append(values, nil)
				continue
			}
			if valuer, ok := v.(driver.Valuer); ok {
				var err error
				v, err = valuer.Value()
				require.NoError(t, err)
			}
			values = append(values, v)
		}
		return values
	}

	newDB := func(t *testing.T) (*reform.DB, sqlmock.Sqlmock) {
		t.Helper()

		sqlDB, sqlMock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			assert.NoError(t, sqlMock.ExpectationsWereMet())
			sqlMock.ExpectClose()
			assert.NoError(t, sqlDB.Close())
		})

		return reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), sqlMock
	}

	expectNode := func(t *testing.T, sqlMock sqlmock.Sqlmock, nodeType models.NodeType) {
		t.Helper()

		node := &models.Node{NodeID: "node1", NodeType: nodeType, NodeName: "node1"}
		sqlMock.ExpectQuery(`FROM "nodes" WHERE "nodes"."node_id" = \$1`).
			WithArgs("node1").
			WillReturnRows(sqlmock.NewRows(models.NodeTable.Columns()).AddRow(row(t, node)...))
	}

	expectAgentsQuery := func(sqlMock sqlmock.Sqlmock) *sqlmock.ExpectedQuery {
		return sqlMock.ExpectQuery(`FROM "agents" WHERE node_id = \$1 AND agent_type = \$2`).
			WithArgs("node1", models.RDSExporterType)
	}

	rdsExporter := func(id, pmmAgentID string) *models.Agent {
		return &models.Agent{
			AgentID:    id,
			AgentType:  models.RDSExporterType,
			PMMAgentID: &pmmAgentID,
			NodeID:     new("node1"),
		}
	}

	t.Run("rds_exporters of the Node", func(t *testing.T) {
		t.Parallel()

		db, sqlMock := newDB(t)
		expectNode(t, sqlMock, models.RemoteRDSNodeType)
		agentRows := sqlmock.NewRows(models.AgentTable.Columns()).
			AddRow(row(t, rdsExporter("rds1", "pmm-agent1"))...).
			AddRow(row(t, rdsExporter("rds2", "pmm-agent2"))...)
		expectAgentsQuery(sqlMock).WillReturnRows(agentRows)

		pmmAgentIDs, err := rdsExporterPMMAgentIDs(db.Querier, "node1")
		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-agent1", "pmm-agent2"}, pmmAgentIDs)
	})

	t.Run("Node without rds_exporter", func(t *testing.T) {
		t.Parallel()

		db, sqlMock := newDB(t)
		expectNode(t, sqlMock, models.GenericNodeType)
		expectAgentsQuery(sqlMock).WillReturnRows(sqlmock.NewRows(models.AgentTable.Columns()))

		pmmAgentIDs, err := rdsExporterPMMAgentIDs(db.Querier, "node1")
		require.NoError(t, err)
		assert.Empty(t, pmmAgentIDs)
	})

	t.Run("a failed lookup rolls back the added Service", func(t *testing.T) {
		t.Parallel()

		db, sqlMock := newDB(t)
		state := &mockAgentsStateUpdater{}
		state.Test(t)
		t.Cleanup(func() { state.AssertExpectations(t) })
		ss := NewServicesService(db, nil, state, nil, nil, nil)

		sqlMock.ExpectBegin()
		sqlMock.ExpectQuery(`FROM "services" WHERE "services"."service_id" = \$1`).
			WillReturnRows(sqlmock.NewRows(models.ServiceTable.Columns()))
		sqlMock.ExpectQuery(`FROM "services" WHERE "services"."service_name" = \$1`).
			WillReturnRows(sqlmock.NewRows(models.ServiceTable.Columns()))
		expectNode(t, sqlMock, models.RemoteRDSNodeType)
		sqlMock.ExpectQuery(`INSERT INTO "services"`).
			WillReturnRows(sqlmock.NewRows([]string{"service_id"}).AddRow("service1"))
		expectNode(t, sqlMock, models.RemoteRDSNodeType)
		expectAgentsQuery(sqlMock).WillReturnError(errors.New("connection lost"))
		sqlMock.ExpectRollback()

		_, err := ss.AddPostgreSQL(t.Context(), &models.AddDBMSServiceParams{
			ServiceName: "test-postgresql",
			NodeID:      "node1",
			Address:     new("test"),
			Port:        new(uint16(5432)),
		})
		require.ErrorContains(t, err, "connection lost")
	})
}

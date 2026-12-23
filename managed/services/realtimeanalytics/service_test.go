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

package realtimeanalytics

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	grpc_middleware "github.com/grpc-ecosystem/go-grpc-middleware"
	grpc_validator "github.com/grpc-ecosystem/go-grpc-middleware/validator"
	grpc_gateway "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/interceptors"
	"github.com/percona/pmm/managed/utils/testdb"
)

func getServiceQueries(serviceID, serviceName string, count int) []*rtav1.QueryData {
	data := make([]*rtav1.QueryData, count)
	for i := range count {
		data[i] = &rtav1.QueryData{
			ServiceId:              serviceID,
			ServiceName:            serviceName,
			QueryId:                fmt.Sprintf("static-query-%d", i),
			QueryText:              `{ find: "mycollection", filter: { status: "active" } }`,
			QueryExecutionDuration: durationpb.New(time.Duration(15 * i)),
			QueryCollectTime:       timestamppb.Now(),
			QueryRawJson:           `{ find: "mycollection", filter: { status: "active" } }`,
			ClientAddress:          "127.0.0.1:5060",
			Payload: &rtav1.QueryData_MongoDbPayload{
				MongoDbPayload: &rtav1.QueryMongoDBData{
					DbInstanceAddress:  "c4486b1ebd30:27017",
					DatabaseName:       "mydb",
					ClientAppName:      "myapp",
					Collection:         "mycollection",
					Operation:          "find",
					OperationStartTime: timestamppb.Now(),
					Username:           "test-user",
					PlanSummary:        "COLLSCAN",
				},
			},
		}
	}

	return data
}

func TestListServices(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test node and mongodbService
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	mongodbService, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "test-mongodb",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "test-cluster",
	})
	require.NoError(t, err)

	_, err = models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: "test-mysql",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
	})
	require.NoError(t, err)

	_, err = models.AddNewService(db.Querier, models.ExternalServiceType, &models.AddDBMSServiceParams{
		ServiceName: "test-external",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	pmmAgent.Version = new("3.7.0")
	err = db.Update(pmmAgent)
	require.NoError(t, err)

	_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  mongodbService.ServiceID,
		Username:   "qan-user",
		Password:   "qan-pass",
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	stateUpdater := newMockAgentsStateUpdater(t)
	store := NewStore()
	svc := NewService(db, registry, stateUpdater, store)

	t.Run("list all supported services", func(t *testing.T) {
		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{})
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Len(t, resp.Mongodb, 1)
		assert.Equal(t, mongodbService.ServiceID, resp.Mongodb[0].ServiceId)
	})

	t.Run("filter by supported mongodbService type", func(t *testing.T) {
		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{
			ServiceType: inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
		})
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.Len(t, resp.Mongodb, 1)
		assert.Equal(t, mongodbService.ServiceID, resp.Mongodb[0].ServiceId)
	})

	t.Run("filter by unsupported mongodbService type", func(t *testing.T) {
		_, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{
			ServiceType: inventoryv1.ServiceType_SERVICE_TYPE_EXTERNAL_SERVICE,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not support Real-Time Analytics")
	})

	t.Run("skip mongodbService with unsupported pmm-agent version", func(t *testing.T) {
		// Create mongodbService with old agent version
		node2, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node-2",
		})
		require.NoError(t, err)
		service2, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-old",
			NodeID:      node2.NodeID,
			Address:     new("127.0.0.2"),
			Port:        new(uint16(27017)),
			Cluster:     "cluster-2",
		})
		require.NoError(t, err)
		pmmAgent2, err := models.CreatePMMAgent(db.Querier, node2.NodeID, nil)
		require.NoError(t, err)

		pmmAgent2.Version = new("3.6.0")
		err = db.Update(pmmAgent2)
		require.NoError(t, err)

		_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent2.AgentID,
			ServiceID:  service2.ServiceID,
			Username:   "qan-user",
			Password:   "qan-pass",
		})
		require.NoError(t, err)

		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{})
		require.NoError(t, err)
		require.NotNil(t, resp)
		// Only the first mongodbService should be listed
		require.Len(t, resp.Mongodb, 1)
		assert.Equal(t, mongodbService.ServiceID, resp.Mongodb[0].ServiceId)
	})

	t.Run("skip PMM Server's own PostgreSQL", func(t *testing.T) {
		node3, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node-3",
		})
		require.NoError(t, err)
		pmmAgent3, err := models.CreatePMMAgent(db.Querier, node3.NodeID, nil)
		require.NoError(t, err)
		pmmAgent3.Version = new("3.12.0")
		err = db.Update(pmmAgent3)
		require.NoError(t, err)

		var userPostgreSQL *models.Service
		for _, name := range []string{"test-postgresql", models.PMMServerPostgreSQLServiceName} {
			service, err := models.AddNewService(db.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: name,
				NodeID:      node3.NodeID,
				Address:     new("127.0.0.3"),
				Port:        new(uint16(5432)),
			})
			require.NoError(t, err)
			_, err = models.CreateAgent(db.Querier, models.PostgresExporterType, &models.CreateAgentParams{
				PMMAgentID: pmmAgent3.AgentID,
				ServiceID:  service.ServiceID,
				Username:   "pmm",
				Password:   "pmm-pass",
			})
			require.NoError(t, err)
			if name == "test-postgresql" {
				userPostgreSQL = service
			}
		}

		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{
			ServiceType: inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
		})
		require.NoError(t, err)
		require.Len(t, resp.Postgresql, 1)
		assert.Equal(t, userPostgreSQL.ServiceID, resp.Postgresql[0].ServiceId)
	})

	t.Run("list MySQL services only on pmm-agent 3.12.0 or later", func(t *testing.T) {
		serviceIDs := make(map[string]string)
		for _, v := range []string{"3.11.0", "3.12.0-rc"} {
			nodeMySQL, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
				NodeName: "test-node-mysql-" + v,
			})
			require.NoError(t, err)

			serviceMySQL, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: "mysql-" + v,
				NodeID:      nodeMySQL.NodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
			})
			require.NoError(t, err)

			pmmAgentMySQL, err := models.CreatePMMAgent(db.Querier, nodeMySQL.NodeID, nil)
			require.NoError(t, err)

			pmmAgentMySQL.Version = new(v)
			err = db.Update(pmmAgentMySQL)
			require.NoError(t, err)

			_, err = models.CreateAgent(db.Querier, models.MySQLdExporterType, &models.CreateAgentParams{
				PMMAgentID: pmmAgentMySQL.AgentID,
				ServiceID:  serviceMySQL.ServiceID,
				Username:   "exporter-user",
				Password:   "exporter-pass",
			})
			require.NoError(t, err)

			serviceIDs[v] = serviceMySQL.ServiceID
		}

		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{
			ServiceType: inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
		})
		require.NoError(t, err)
		require.Len(t, resp.Mysql, 1)
		assert.Equal(t, serviceIDs["3.12.0-rc"], resp.Mysql[0].ServiceId)
	})
}

func TestListSessions(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test data
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "test-mongodb",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "test-cluster",
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	// Create a MongoDB Realtime Agent
	rtaAgent, err := models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service.ServiceID,
		Username:   "test-user",
		Password:   "test-pass",
		Disabled:   false,
		RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
	})
	require.NoError(t, err)

	// Create service with mock registry and store
	stateUpdater := newMockAgentsStateUpdater(t)
	store := NewStore()

	t.Run("list running sessions", func(t *testing.T) {
		registry := newMockAgentsRegistry(t)
		registry.On("IsConnected", pmmAgent.AgentID).Return(true)
		svc := NewService(db, registry, stateUpdater, store)

		rtaAgent.Status = inventoryv1.AgentStatus_name[int32(inventoryv1.AgentStatus_AGENT_STATUS_RUNNING)]
		err = models.UpdateAgent(db.Querier, rtaAgent)
		require.NoError(t, err)

		resp, err := svc.ListSessions(t.Context(), &rtav1.ListSessionsRequest{})
		require.NoError(t, err)
		require.Len(t, resp.Sessions, 1)

		assert.Equal(t, service.ServiceID, resp.Sessions[0].ServiceId)
		assert.Equal(t, service.ServiceName, resp.Sessions[0].ServiceName)
		assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE, resp.Sessions[0].ServiceType)
		assert.Equal(t, "test-cluster", resp.Sessions[0].ClusterName)
		assert.Equal(t, rtav1.SessionStatus_SESSION_STATUS_RUNNING, resp.Sessions[0].Status)
		assert.NotNil(t, resp.Sessions[0].StartTime)
	})

	t.Run("filter sessions by cluster", func(t *testing.T) {
		registry := newMockAgentsRegistry(t)
		registry.On("IsConnected", pmmAgent.AgentID).Return(true)
		svc := NewService(db, registry, stateUpdater, store)

		resp, err := svc.ListSessions(t.Context(), &rtav1.ListSessionsRequest{ClusterName: "test-cluster"})
		require.NoError(t, err)
		require.Len(t, resp.Sessions, 1)

		resp, err = svc.ListSessions(t.Context(), &rtav1.ListSessionsRequest{ClusterName: "absent-cluster"})
		require.NoError(t, err)
		require.Empty(t, resp.Sessions)
	})

	t.Run("show disconnected agents with unknown status", func(t *testing.T) {
		registry := newMockAgentsRegistry(t)
		registry.On("IsConnected", pmmAgent.AgentID).Return(false)
		svc := NewService(db, registry, stateUpdater, store)

		resp, err := svc.ListSessions(t.Context(), &rtav1.ListSessionsRequest{})
		require.NoError(t, err)
		require.Len(t, resp.Sessions, 1)
		assert.Equal(t, rtav1.SessionStatus_SESSION_STATUS_UNSPECIFIED, resp.Sessions[0].Status)
	})

	t.Run("report agent on pmm-agent without the collector as error", func(t *testing.T) {
		nodeOld, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node-old",
		})
		require.NoError(t, err)

		pmmAgentOld, err := models.CreatePMMAgent(db.Querier, nodeOld.NodeID, nil)
		require.NoError(t, err)

		// 3.9.1 was released without the MySQL collector.
		pmmAgentOld.Version = new("3.9.1")
		err = db.Update(pmmAgentOld)
		require.NoError(t, err)

		serviceMySQL, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mysql-old",
			NodeID:      nodeOld.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
			Cluster:     "old-cluster",
		})
		require.NoError(t, err)

		_, err = models.CreateAgent(db.Querier, models.RTAMySQLAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgentOld.AgentID,
			ServiceID:  serviceMySQL.ServiceID,
			Username:   "test-user",
			Password:   "test-pass",
		})
		require.NoError(t, err)

		registry := newMockAgentsRegistry(t)
		registry.On("IsConnected", pmmAgentOld.AgentID).Return(true)
		svc := NewService(db, registry, stateUpdater, store)

		resp, err := svc.ListSessions(t.Context(), &rtav1.ListSessionsRequest{ClusterName: "old-cluster"})
		require.NoError(t, err)
		require.Len(t, resp.Sessions, 1)
		assert.Equal(t, rtav1.SessionStatus_SESSION_STATUS_ERROR, resp.Sessions[0].Status)
		assert.Equal(t, fmt.Sprintf("Service %s (id %s) has pmm-agent with version 3.9.1 not supporting Real-Time Analytics; "+
			"pmm-agent 3.12.0 or later is required.", serviceMySQL.ServiceName, serviceMySQL.ServiceID), resp.Sessions[0].StatusMessage)
	})
}

// insertRTAAgent inserts a MongoDB RTA agent without the checks of models.CreateAgent, which refuses a second one for a service.
func insertRTAAgent(t *testing.T, db *reform.DB, agent *models.Agent) {
	t.Helper()

	agent.AgentType = models.RTAMongoDBAgentType
	require.NoError(t, db.Insert(agent))
}

func TestStartSession(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test data
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	pmmAgent.Version = new("3.7.0")
	err = db.Update(pmmAgent)
	require.NoError(t, err)

	// Create MongoDB service with QAN agent (needed for credentials)
	service1, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongodb-1",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "cluster-1",
	})
	require.NoError(t, err)

	// Create QAN agent to provide credentials
	_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service1.ServiceID,
		Username:   "qan-user",
		Password:   "qan-pass",
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	registry.On("IsConnected", pmmAgent.AgentID).Return(true)

	stateUpdater := newMockAgentsStateUpdater(t)
	stateUpdater.On("RequestStateUpdate", mock.Anything, pmmAgent.AgentID).Return()

	store := NewStore()
	svc := NewService(db, registry, stateUpdater, store)

	t.Run("start session for single service", func(t *testing.T) {
		resp, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service1.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)
		assert.NotNil(t, resp.Session.StartTime)

		// Verify RTA agent was created
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service1.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.False(t, agents[0].Disabled)
	})

	t.Run("idempotent start session", func(t *testing.T) {
		// Enable twice
		resp1, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service1.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp1)
		assert.NotNil(t, resp1.Session.StartTime)

		resp2, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service1.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp2)
		assert.NotNil(t, resp2.Session.StartTime)
		assert.Equal(t, resp1.Session.StartTime, resp2.Session.StartTime)

		// Should still have only one agent
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service1.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
	})

	t.Run("start session for existing disabled agent", func(t *testing.T) {
		// Create second service in same cluster
		service2, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-2",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.2"),
			Port:        new(uint16(27017)),
			Cluster:     "cluster-1",
		})
		require.NoError(t, err)

		// Create a MongoDB Realtime Agent
		_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service2.ServiceID,
			Username:   "test-user",
			Password:   "test-pass",
			Disabled:   true,
			RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
		})
		require.NoError(t, err)

		resp, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service2.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)
		assert.NotNil(t, resp.Session.StartTime)

		// Verify RTA agent was created
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service2.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.False(t, agents[0].Disabled)
	})

	t.Run("restart keeps the credentials of the agent", func(t *testing.T) {
		service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-own-user",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.6"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = models.CreateAgent(db.Querier, models.MongoDBExporterType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
			Username:   "exporter",
			Password:   "exporter-pass",
		})
		require.NoError(t, err)
		// An RTA agent added with pmm-admin inventory add agent and a user of its own.
		_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
			Username:   "rta",
			Password:   "rta-pass",
			Disabled:   true,
		})
		require.NoError(t, err)

		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
		require.NoError(t, err)

		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.False(t, agents[0].Disabled)
		assert.Equal(t, "rta", agents[0].Username.Reveal())
		assert.Equal(t, "rta-pass", agents[0].Password.Reveal())
	})

	t.Run("concurrent starts create one agent", func(t *testing.T) {
		service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-concurrent",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.4"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
			Username:   "qan-user",
			Password:   "qan-pass",
		})
		require.NoError(t, err)

		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				_, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
				assert.NoError(t, err)
			})
		}
		wg.Wait()

		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		assert.Len(t, agents, 1)
	})

	t.Run("error on non-existent service", func(t *testing.T) {
		_, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: "absent-service",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("error on non-supported service type", func(t *testing.T) {
		service2, err := models.AddNewService(db.Querier, models.ExternalServiceType, &models.AddDBMSServiceParams{
			ServiceName: "external-1",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service2.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Convert(err).Code())
		assert.Equal(t, status.Convert(err).Message(), fmt.Sprintf("Service %s of type %s does not support Real-Time Analytics",
			service2.ServiceID, service2.ServiceType))
	})

	t.Run("error on PMM Server's own PostgreSQL", func(t *testing.T) {
		service, err := models.AddNewService(db.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
			ServiceName: models.PMMServerPostgreSQLServiceName,
			NodeID:      node.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)
		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Convert(err).Code())
	})

	t.Run("no other agents available for RTA service", func(t *testing.T) {
		service3, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "external-psmdb-1",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.2"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: service3.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Convert(err).Code())
		assert.Equal(t, status.Convert(err).Message(), fmt.Sprintf("Service %s of type %s doesn't have agents to retrieve credentials and pmm-agent ID",
			service3.ServiceID, service3.ServiceType))
	})

	t.Run("pmm-agent doesn't support RTA", func(t *testing.T) {
		// Create test data
		nodeOld, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node-2",
		})
		require.NoError(t, err)

		pmmAgentOld, err := models.CreatePMMAgent(db.Querier, nodeOld.NodeID, nil)
		require.NoError(t, err)

		pmmAgentOld.Version = new("3.6.0")
		err = db.Update(pmmAgentOld)
		require.NoError(t, err)

		// Create MongoDB service with QAN agent (needed for credentials)
		serviceOld, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-old",
			NodeID:      nodeOld.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
			Cluster:     "cluster-2",
		})
		require.NoError(t, err)

		// Create QAN agent to provide credentials
		_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgentOld.AgentID,
			ServiceID:  serviceOld.ServiceID,
			Username:   "qan-user",
			Password:   "qan-pass",
		})
		require.NoError(t, err)

		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: serviceOld.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Convert(err).Code())
		assert.Equal(t, fmt.Sprintf("Service %s (id %s) has pmm-agent with version 3.6.0 not supporting Real-Time Analytics; "+
			"pmm-agent 3.7.0 or later is required.", serviceOld.ServiceName, serviceOld.ServiceID), status.Convert(err).Message())
	})

	t.Run("existing RTA agent on pmm-agent that doesn't support RTA", func(t *testing.T) {
		// Starting a session must fail rather than enable an agent its pmm-agent cannot run.
		nodeOld, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node-3",
		})
		require.NoError(t, err)

		pmmAgentOld, err := models.CreatePMMAgent(db.Querier, nodeOld.NodeID, nil)
		require.NoError(t, err)

		// 3.8.0 ships the MongoDB RTA collector but not the MySQL one.
		pmmAgentOld.Version = new("3.8.0")
		err = db.Update(pmmAgentOld)
		require.NoError(t, err)

		serviceMySQL, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mysql-old",
			NodeID:      nodeOld.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
			Cluster:     "cluster-3",
		})
		require.NoError(t, err)

		_, err = models.CreateAgent(db.Querier, models.RTAMySQLAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgentOld.AgentID,
			ServiceID:  serviceMySQL.ServiceID,
			Username:   "test-user",
			Password:   "test-pass",
			Disabled:   true,
			RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
		})
		require.NoError(t, err)

		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{
			ServiceId: serviceMySQL.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Convert(err).Code())
		assert.Equal(t, fmt.Sprintf("Service %s (id %s) has pmm-agent with version 3.8.0 not supporting Real-Time Analytics; "+
			"pmm-agent 3.12.0 or later is required.", serviceMySQL.ServiceName, serviceMySQL.ServiceID), status.Convert(err).Message())

		// The agent must remain disabled.
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: serviceMySQL.ServiceID,
			AgentType: new(models.RTAMySQLAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.True(t, agents[0].Disabled)
	})

	t.Run("MySQL needs pmm-agent 3.12.0", func(t *testing.T) {
		for i, tc := range []struct {
			version string
			wantErr bool
		}{
			{version: "3.11.0", wantErr: true},
			{version: "3.12.0-rc"},
			{version: "3.12.0"},
		} {
			nodeMySQL, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
				NodeName: fmt.Sprintf("test-node-mysql-%d", i),
			})
			require.NoError(t, err)

			pmmAgentMySQL, err := models.CreatePMMAgent(db.Querier, nodeMySQL.NodeID, nil)
			require.NoError(t, err)

			pmmAgentMySQL.Version = new(tc.version)
			err = db.Update(pmmAgentMySQL)
			require.NoError(t, err)

			serviceMySQL, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
				ServiceName: fmt.Sprintf("mysql-%d", i),
				NodeID:      nodeMySQL.NodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
			})
			require.NoError(t, err)

			_, err = models.CreateAgent(db.Querier, models.MySQLdExporterType, &models.CreateAgentParams{
				PMMAgentID: pmmAgentMySQL.AgentID,
				ServiceID:  serviceMySQL.ServiceID,
				Username:   "exporter-user",
				Password:   "exporter-pass",
			})
			require.NoError(t, err)

			if !tc.wantErr {
				registry.On("IsConnected", pmmAgentMySQL.AgentID).Return(true).Once()
				stateUpdater.On("RequestStateUpdate", mock.Anything, pmmAgentMySQL.AgentID).Return().Once()
			}

			_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: serviceMySQL.ServiceID})

			agents, findErr := models.FindAgents(db.Querier, models.AgentFilters{
				ServiceID: serviceMySQL.ServiceID,
				AgentType: new(models.RTAMySQLAgentType),
			})
			require.NoError(t, findErr)

			if !tc.wantErr {
				require.NoError(t, err, tc.version)
				require.Len(t, agents, 1, tc.version)
				continue
			}

			assert.Equal(t, codes.FailedPrecondition, status.Convert(err).Code())
			assert.Equal(t, fmt.Sprintf("Service %s (id %s) has pmm-agent with version %s not supporting Real-Time Analytics; "+
				"pmm-agent 3.12.0 or later is required.", serviceMySQL.ServiceName, serviceMySQL.ServiceID, tc.version), status.Convert(err).Message())
			assert.Empty(t, agents)
		}
	})
}

func TestStartSessionWithSeveralAgents(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "test-node"})
	require.NoError(t, err)

	addPMMAgent := func() string {
		pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
		require.NoError(t, err)
		pmmAgent.Version = new("3.7.0")
		require.NoError(t, db.Update(pmmAgent))

		return pmmAgent.AgentID
	}
	first, second := addPMMAgent(), addPMMAgent()

	running := inventoryv1.AgentStatus_AGENT_STATUS_RUNNING.String()
	failing := inventoryv1.AgentStatus_AGENT_STATUS_INITIALIZATION_ERROR.String()

	for _, tc := range []struct {
		name string
		// The agent of the lower ID comes first.
		agents       []models.Agent
		disconnected []string
		wantEnabled  int
		wantRestart  bool
		stateUpdates []string
	}{
		{
			name:        "running one stays when the lower ID is stopped",
			agents:      []models.Agent{{PMMAgentID: &first, Disabled: true}, {PMMAgentID: &first, Status: running}},
			wantEnabled: 1,
		},
		{
			name:         "running one stays when the lower ID fails",
			agents:       []models.Agent{{PMMAgentID: &first, Status: failing}, {PMMAgentID: &first, Status: running}},
			wantEnabled:  1,
			stateUpdates: []string{first},
		},
		{
			name:        "enabled one stays when the lower ID is stopped",
			agents:      []models.Agent{{PMMAgentID: &first, Disabled: true}, {PMMAgentID: &first, Status: failing}},
			wantEnabled: 1,
		},
		{
			name:         "one of two running ones stays",
			agents:       []models.Agent{{PMMAgentID: &first, Status: running}, {PMMAgentID: &first, Status: running}},
			stateUpdates: []string{first},
		},
		{
			name:         "one of two running ones on different pmm-agents stays",
			agents:       []models.Agent{{PMMAgentID: &first, Status: running}, {PMMAgentID: &second, Status: running}},
			stateUpdates: []string{second},
		},
		{
			name:         "one of two stopped ones starts",
			agents:       []models.Agent{{PMMAgentID: &first, Disabled: true}, {PMMAgentID: &first, Disabled: true}},
			wantRestart:  true,
			stateUpdates: []string{first},
		},
		{
			name:         "one on a connected pmm-agent stays when the lower ID is on a disconnected one",
			agents:       []models.Agent{{PMMAgentID: &first, Status: running}, {PMMAgentID: &second, Status: running}},
			disconnected: []string{first},
			wantEnabled:  1,
			stateUpdates: []string{first},
		},
		{
			name:         "stopped one on a connected pmm-agent starts when the enabled one is on a disconnected one",
			agents:       []models.Agent{{PMMAgentID: &first, Status: running}, {PMMAgentID: &second, Disabled: true}},
			disconnected: []string{first},
			wantEnabled:  1,
			wantRestart:  true,
			stateUpdates: []string{first, second},
		},
		{
			name:         "enabled one stays when both pmm-agents are disconnected",
			agents:       []models.Agent{{PMMAgentID: &first, Disabled: true}, {PMMAgentID: &second, Status: running}},
			disconnected: []string{first, second},
			wantEnabled:  1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
				ServiceName: t.Name(),
				NodeID:      node.NodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(27017)),
			})
			require.NoError(t, err)

			before := make([]*models.Agent, 0, len(tc.agents))
			for i, agent := range tc.agents {
				agent.AgentID = fmt.Sprintf("%s-%d", service.ServiceID, i)
				agent.ServiceID = &service.ServiceID
				insertRTAAgent(t, db, &agent)

				row, err := models.FindAgentByID(db.Querier, agent.AgentID)
				require.NoError(t, err)
				before = append(before, row)
			}

			registry := newMockAgentsRegistry(t)
			for _, agent := range tc.agents {
				registry.On("IsConnected", *agent.PMMAgentID).Return(!slices.Contains(tc.disconnected, *agent.PMMAgentID))
			}
			stateUpdater := newMockAgentsStateUpdater(t)
			for _, pmmAgentID := range tc.stateUpdates {
				stateUpdater.On("RequestStateUpdate", mock.Anything, pmmAgentID).Return().Once()
			}

			resp, err := NewService(db, registry, stateUpdater, NewStore()).StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
			require.NoError(t, err)

			for i, agent := range before {
				after, err := models.FindAgentByID(db.Querier, agent.AgentID)
				require.NoError(t, err)
				assert.Equal(t, i != tc.wantEnabled, after.Disabled, "agent %d", i)

				if i != tc.wantEnabled {
					continue
				}
				assert.WithinDuration(t, after.CreatedAt, resp.Session.StartTime.AsTime(), time.Millisecond)
				if tc.wantRestart {
					assert.True(t, after.CreatedAt.After(agent.CreatedAt), "start time")
				} else {
					assert.Equal(t, agent.CreatedAt, after.CreatedAt)
				}
			}
		})
	}
}

func TestStopSession(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test data
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	// Create MongoDB services
	service1, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongodb-1",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "cluster-1",
	})
	require.NoError(t, err)

	service2, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongodb-2",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "cluster-2",
	})
	require.NoError(t, err)

	// Create a MongoDB Realtime Agents
	_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service1.ServiceID,
		Username:   "test-user",
		Password:   "test-pass",
		Disabled:   false,
		RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
	})
	require.NoError(t, err)

	_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service2.ServiceID,
		Username:   "test-user",
		Password:   "test-pass",
		Disabled:   false,
		RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	stateUpdater := newMockAgentsStateUpdater(t)
	stateUpdater.On("RequestStateUpdate", mock.Anything, pmmAgent.AgentID).Return()

	store := NewStore()
	svc := NewService(db, registry, stateUpdater, store)

	t.Run("stop session for single service", func(t *testing.T) {
		resp, err := svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: service1.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)

		// Verify RTA agent was disabled
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service1.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.True(t, agents[0].Disabled)
	})

	t.Run("idempotent stop session", func(t *testing.T) {
		// Enable twice
		resp, err := svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: service2.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)

		resp, err = svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: service2.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)

		// Should still have only one agent
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service2.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		require.True(t, agents[0].Disabled)
	})

	t.Run("stop disables every agent of the service", func(t *testing.T) {
		service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-duplicates",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.5"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		for _, agentID := range []string{"rta-1", "rta-2"} {
			insertRTAAgent(t, db, &models.Agent{AgentID: agentID, PMMAgentID: &pmmAgent.AgentID, ServiceID: &service.ServiceID})
		}

		_, err = svc.StopSession(t.Context(), &rtav1.StopSessionRequest{ServiceId: service.ServiceID})
		require.NoError(t, err)

		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 2)
		assert.True(t, agents[0].Disabled)
		assert.True(t, agents[1].Disabled)
	})

	t.Run("error on non-existent service", func(t *testing.T) {
		_, err = svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: "absent-service",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("stop non-existent session is a no-op", func(t *testing.T) {
		// Create a new service without RTA agent
		service3, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-3",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.3"),
			Port:        new(uint16(27017)),
			Cluster:     "cluster-3",
		})
		require.NoError(t, err)

		_, err = models.CreateAgent(db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service3.ServiceID,
			Username:   "qan-user",
			Password:   "qan-pass",
		})
		require.NoError(t, err)

		// Call disable on service that has no RTA agent yet
		resp, err := svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: service3.ServiceID,
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)

		// Verify no agent was created (disable non-existent is a no-op)
		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service3.ServiceID,
			AgentType: new(models.RTAMongoDBAgentType),
		})
		require.NoError(t, err)
		require.Empty(t, agents, "No agent should be created when disabling non-existent agent")
	})

	t.Run("error on non-supported service type", func(t *testing.T) {
		service2, err := models.AddNewService(db.Querier, models.ExternalServiceType, &models.AddDBMSServiceParams{
			ServiceName: "external-1",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = svc.StopSession(t.Context(), &rtav1.StopSessionRequest{
			ServiceId: service2.ServiceID,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Convert(err).Code())
		assert.Equal(t, status.Convert(err).Message(), fmt.Sprintf("Service %s of type %s does not support Real-Time Analytics",
			service2.ServiceID, service2.ServiceType))
	})
}

func TestSearchQueries(t *testing.T) {
	t.Parallel()

	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test data
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	// Create MongoDB service with QAN agent (needed for credentials)
	service1, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongodb-1",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "cluster-1",
	})
	require.NoError(t, err)

	service2, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongodb-2",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "cluster-2",
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	stateUpdater := newMockAgentsStateUpdater(t)
	store := NewStore()
	svc := NewService(db, registry, stateUpdater, store)

	// Populate store with static query data for service1
	store.Set(service1.ServiceID, getServiceQueries(service1.ServiceID, service1.ServiceName, 2))

	// Populate store with static query data for service2
	store.Set(service2.ServiceID, getServiceQueries(service2.ServiceID, service2.ServiceName, 1))

	t.Run("search all queries for service1", func(t *testing.T) {
		t.Parallel()

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{service1.ServiceID},
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)
		require.Len(t, resp.Queries, 2)

		assert.Equal(t, "static-query-1", resp.Queries[0].QueryId)
		assert.Equal(t, service1.ServiceID, resp.Queries[0].ServiceId)
		assert.Equal(t, service1.ServiceName, resp.Queries[0].ServiceName)

		assert.Equal(t, "static-query-0", resp.Queries[1].QueryId)
		assert.Equal(t, service1.ServiceID, resp.Queries[1].ServiceId)
		assert.Equal(t, service1.ServiceName, resp.Queries[1].ServiceName)
	})

	t.Run("search all queries for service2", func(t *testing.T) {
		t.Parallel()

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{service2.ServiceID},
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)
		require.Len(t, resp.Queries, 1)
		assert.Equal(t, "static-query-0", resp.Queries[0].QueryId)
		assert.Equal(t, service2.ServiceID, resp.Queries[0].ServiceId)
		assert.Equal(t, service2.ServiceName, resp.Queries[0].ServiceName)
	})

	t.Run("search all queries for both services", func(t *testing.T) {
		t.Parallel()

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{service1.ServiceID, service2.ServiceID},
		})
		require.NoError(t, err)
		assert.NotNil(t, resp)
		require.Len(t, resp.Queries, 3)
		assert.Equal(t, "static-query-1", resp.Queries[0].QueryId)
		assert.Equal(t, service1.ServiceID, resp.Queries[0].ServiceId)
		assert.Equal(t, service1.ServiceName, resp.Queries[0].ServiceName)

		assert.Equal(t, "static-query-0", resp.Queries[1].QueryId)
		assert.Equal(t, service1.ServiceID, resp.Queries[1].ServiceId)
		assert.Equal(t, service1.ServiceName, resp.Queries[1].ServiceName)

		assert.Equal(t, "static-query-0", resp.Queries[2].QueryId)
		assert.Equal(t, service2.ServiceID, resp.Queries[2].ServiceId)
		assert.Equal(t, service2.ServiceName, resp.Queries[2].ServiceName)
	})

	t.Run("skips a service whose session failed", func(t *testing.T) {
		t.Parallel()

		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "failed-node"})
		require.NoError(t, err)
		pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
		require.NoError(t, err)
		service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-failed",
			NodeID:      node.NodeID,
			Address:     new("127.0.0.7"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		rtaAgent, err := models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
		})
		require.NoError(t, err)
		// The queries of the last collection before it failed stay in the store until they expire.
		store.Set(service.ServiceID, getServiceQueries(service.ServiceID, service.ServiceName, 1))
		rtaAgent.Status = inventoryv1.AgentStatus_AGENT_STATUS_WAITING.String()
		require.NoError(t, db.Update(rtaAgent))

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{service1.ServiceID, service.ServiceID},
		})
		require.NoError(t, err)
		require.Len(t, resp.Queries, 2)
		assert.Equal(t, service1.ServiceID, resp.Queries[0].ServiceId)
		assert.Equal(t, service1.ServiceID, resp.Queries[1].ServiceId)
	})

	t.Run("search all queries for absent service", func(t *testing.T) {
		t.Parallel()

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{"absent-service"},
		})
		require.NoError(t, err)
		assert.Empty(t, resp.Queries)
	})

	t.Run("one of the services is absent", func(t *testing.T) {
		t.Parallel()

		ctx := grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{})
		// A removed service must not hide the queries of the others.
		store.Set("absent-service", getServiceQueries("absent-service", "removed", 1))
		resp, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
			ServiceIds: []string{service1.ServiceID, "absent-service"},
		})
		require.NoError(t, err)
		require.Len(t, resp.Queries, 2)
		assert.Equal(t, service1.ServiceID, resp.Queries[0].ServiceId)
		assert.Equal(t, service1.ServiceID, resp.Queries[1].ServiceId)
	})
}

var lis *bufconn.Listener

func bufDialer(context.Context, string) (net.Conn, error) {
	return lis.Dial()
}

func getTestClient(t *testing.T) rtav1.CollectorServiceClient {
	t.Helper()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(bufDialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("Failed to dial bufnet: %v", err)
	}

	client := rtav1.NewCollectorServiceClient(conn)
	t.Cleanup(func() {
		require.NoError(t, conn.Close())
	})

	return client
}

func TestService_Collect(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	// Create test data
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "test-mongodb",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
		Cluster:     "test-cluster",
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	// Create a MongoDB Realtime Agent
	_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service.ServiceID,
		Username:   "test-user",
		Password:   "test-pass",
		Disabled:   false,
		RTAOptions: models.RTAOptions{CollectInterval: new(2 * time.Second)},
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	stateUpdater := newMockAgentsStateUpdater(t)
	store := NewStore()
	svc := NewService(db, registry, stateUpdater, store)
	// // Create in-memory listener for testing
	const bufSize = 1024 * 1024

	lis = bufconn.Listen(bufSize)

	// Create and start server
	grpcMetrics := interceptors.NewServerMetricsWithExtension(&interceptors.GRPCMetricsExtension{})
	s := grpc.NewServer(
		grpc.StreamInterceptor(grpc_middleware.ChainStreamServer(
			interceptors.Stream(grpcMetrics.StreamServerInterceptor()),
			interceptors.StreamServiceEnabledInterceptor(),
			grpc_validator.StreamServerInterceptor(),
		)),
	)
	rtav1.RegisterCollectorServiceServer(s, svc)

	serveError := make(chan error)
	go func() {
		serveError <- s.Serve(lis)
	}()
	t.Cleanup(func() {
		s.GracefulStop()
		require.NoError(t, <-serveError)
	})

	time.Sleep(1 * time.Second) // Give server time to start

	client := getTestClient(t)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	streamCtx := agentv1.AddAgentConnectMetadata(ctx, &agentv1.AgentConnectMetadata{
		ID:      pmmAgent.AgentID,
		Version: "1.0.0",
	})

	stream, err := client.Collect(streamCtx)
	require.NoError(t, err)

	err = stream.Send(&rtav1.CollectRequest{
		Queries: getServiceQueries("service-1", "mongodb-1", 3),
	})
	require.NoError(t, err)

	// Close and receive response
	_, err = stream.CloseAndRecv()
	require.NoError(t, err)

	storeqQs := store.Get("service-1")

	queryIDs := make([]string, len(storeqQs))
	for i, q := range storeqQs {
		queryIDs[i] = q.QueryId
	}

	assert.Contains(t, queryIDs, "static-query-0")
	assert.Contains(t, queryIDs, "static-query-1")
	assert.Contains(t, queryIDs, "static-query-2")

	for i := range storeqQs {
		assert.Equal(t, "service-1", storeqQs[i].ServiceId)
		assert.Equal(t, "mongodb-1", storeqQs[i].ServiceName)
	}
}

func TestGetProtoServiceType(t *testing.T) {
	t.Parallel()

	assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE, getProtoServiceType(models.MySQLServiceType))
	assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE, getProtoServiceType(models.MongoDBServiceType))
	assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE, getProtoServiceType(models.PostgreSQLServiceType))

	// Service types that cannot run RTA carry no technology rather than a wrong one.
	assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED, getProtoServiceType(models.ExternalServiceType))
}

func TestPostgreSQLSession(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)

	pmmAgent.Version = new("3.10.1")
	err = db.Update(pmmAgent)
	require.NoError(t, err)

	service, err := models.AddNewService(db.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: "postgresql-1",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(5432)),
	})
	require.NoError(t, err)

	_, err = models.CreateAgent(db.Querier, models.PostgresExporterType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  service.ServiceID,
		Username:   "pmm",
		Password:   "pmm-pass",
	})
	require.NoError(t, err)

	registry := newMockAgentsRegistry(t)
	registry.On("IsConnected", pmmAgent.AgentID).Return(true).Maybe()
	stateUpdater := newMockAgentsStateUpdater(t)
	stateUpdater.On("RequestStateUpdate", mock.Anything, pmmAgent.AgentID).Return().Maybe()
	svc := NewService(db, registry, stateUpdater, NewStore())

	t.Run("pmm-agent too old", func(t *testing.T) {
		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{})
		require.NoError(t, err)
		assert.Empty(t, resp.Postgresql)

		_, err = svc.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	pmmAgent.Version = new("3.12.0")
	err = db.Update(pmmAgent)
	require.NoError(t, err)

	t.Run("list services", func(t *testing.T) {
		resp, err := svc.ListServices(t.Context(), &rtav1.ListServicesRequest{
			ServiceType: inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
		})
		require.NoError(t, err)
		require.Len(t, resp.Postgresql, 1)
		assert.Equal(t, service.ServiceID, resp.Postgresql[0].ServiceId)
	})

	t.Run("start session", func(t *testing.T) {
		resp, err := svc.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
		require.NoError(t, err)
		assert.Equal(t, inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE, resp.Session.ServiceType)

		agents, err := models.FindAgents(db.Querier, models.AgentFilters{
			ServiceID: service.ServiceID,
			AgentType: new(models.RTAPostgreSQLAgentType),
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)
		assert.Equal(t, "pmm", agents[0].Username.Reveal())
		assert.Equal(t, 2*time.Second, *agents[0].RTAOptions.CollectInterval)
	})
}

func TestAccessRoles(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "test-node"})
	require.NoError(t, err)
	pmmAgent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)
	pmmAgent.Version = new("3.7.0")
	require.NoError(t, db.Update(pmmAgent))

	services := make(map[string]*models.Service)
	store := NewStore()
	for _, env := range []string{"prod", "dev"} {
		service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
			ServiceName: "mongodb-" + env,
			NodeID:      node.NodeID,
			Environment: env,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		_, err = models.CreateAgent(db.Querier, models.RTAMongoDBAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
		})
		require.NoError(t, err)
		store.Set(service.ServiceID, getServiceQueries(service.ServiceID, service.ServiceName, 1))
		services[env] = service
	}

	registry := newMockAgentsRegistry(t)
	registry.On("IsConnected", pmmAgent.AgentID).Return(true)
	svc := NewService(db, registry, newMockAgentsStateUpdater(t), store)

	// A Viewer whose access role is limited to the prod environment, as the auth server passes it on.
	filters, err := json.Marshal([]string{`{environment="prod"}`})
	require.NoError(t, err)
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("x-proxy-filter", base64.StdEncoding.EncodeToString(filters)))
	ctx = grpc.NewContextWithServerTransportStream(ctx, &grpc_gateway.ServerTransportStream{})

	listed, err := svc.ListServices(ctx, &rtav1.ListServicesRequest{})
	require.NoError(t, err)
	require.Len(t, listed.Mongodb, 1)
	assert.Equal(t, services["prod"].ServiceID, listed.Mongodb[0].ServiceId)

	sessions, err := svc.ListSessions(ctx, &rtav1.ListSessionsRequest{})
	require.NoError(t, err)
	require.Len(t, sessions.Sessions, 1)
	assert.Equal(t, services["prod"].ServiceID, sessions.Sessions[0].ServiceId)

	queries, err := svc.SearchQueries(ctx, &rtav1.SearchQueriesRequest{
		ServiceIds: []string{services["prod"].ServiceID, services["dev"].ServiceID},
	})
	require.NoError(t, err)
	require.Len(t, queries.Queries, 1)
	assert.Equal(t, services["prod"].ServiceID, queries.Queries[0].ServiceId)

	// Without the header the caller has full access.
	queries, err = svc.SearchQueries(grpc.NewContextWithServerTransportStream(t.Context(), &grpc_gateway.ServerTransportStream{}),
		&rtav1.SearchQueriesRequest{ServiceIds: []string{services["prod"].ServiceID, services["dev"].ServiceID}})
	require.NoError(t, err)
	assert.Len(t, queries.Queries, 2)
}

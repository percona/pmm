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
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/api/common"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/env"
	"github.com/percona/pmm/managed/utils/tests"
)

// countCalls returns how many times the given method was called on the mock so far.
func countCalls(m *mockPrometheusService, method string) int {
	var calls int
	for _, call := range m.Calls {
		if call.Method == method {
			calls++
		}
	}

	return calls
}

func TestAgents(t *testing.T) {
	t.Run("Basic", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		var (
			pmmAgentID                   string
			ms                           *inventoryv1.MySQLService
			ps                           *inventoryv1.PostgreSQLService
			valkey                       *inventoryv1.ValkeyService
			expectedNodeExporter         *inventoryv1.NodeExporter
			expectedMySQLdExporter       *inventoryv1.MySQLdExporter
			expectedMongoDBExporter      *inventoryv1.MongoDBExporter
			expectedQANMySQLSlowlogAgent *inventoryv1.QANMySQLSlowlogAgent
			expectedPostgresExporter     *inventoryv1.PostgresExporter
			expectedExternalExporter     *inventoryv1.ExternalExporter
			expectedValkeyExporter       *inventoryv1.ValkeyExporter
		)

		t.Run("AddPMMAgent", func(t *testing.T) {
			as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
			actualAgents, err := as.List(ctx, models.AgentFilters{})
			require.NoError(t, err)
			require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

			as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
			as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
			as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
				mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
				mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
				mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
			as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
				mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
				mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
				mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
			as.vmdb.(*mockPrometheusService).On("RequestConfigurationUpdate").Return()

			pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
				RunsOnNodeId: models.PMMServerNodeID,
			})

			pmmAgentID = pmmAgent.GetPmmAgent().AgentId
			require.NoError(t, err)
			expectedPMMAgent := &inventoryv1.PMMAgent{
				AgentId:      "00000000-0000-4000-8000-000000000005",
				RunsOnNodeId: models.PMMServerNodeID,
				Connected:    true,
			}
			assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())
		})

		t.Run("AddNodeExporter", func(t *testing.T) {
			actualNodeExporter, err := as.AddNodeExporter(ctx, &inventoryv1.AddNodeExporterParams{
				PmmAgentId:   pmmAgentID,
				CustomLabels: map[string]string{"cluster": "test-cluster", "environment": "test-env"},
			})
			require.NoError(t, err)
			expectedNodeExporter := &inventoryv1.NodeExporter{
				AgentId:    "00000000-0000-4000-8000-000000000006",
				PmmAgentId: "00000000-0000-4000-8000-000000000005",
				Status:     inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
				CustomLabels: map[string]string{
					"cluster":     "test-cluster",
					"environment": "test-env",
				},
			}
			assert.Equal(t, expectedNodeExporter, actualNodeExporter.GetNodeExporter())
		})

		t.Run("ChangeNodeExporterAndRemoveCustomLabels", func(t *testing.T) {
			actualNodeExporter, err := as.ChangeNodeExporter(
				ctx,
				"00000000-0000-4000-8000-000000000006",
				&inventoryv1.ChangeNodeExporterParams{
					Enable: new(false),
					// passing an empty map to remove custom labels
					CustomLabels: &common.StringMap{},
					MetricsResolutions: &common.MetricsResolutions{
						Hr: durationpb.New(10 * time.Second),
					},
				},
			)
			require.NoError(t, err)
			expectedNodeExporter = &inventoryv1.NodeExporter{
				AgentId:    "00000000-0000-4000-8000-000000000006",
				PmmAgentId: "00000000-0000-4000-8000-000000000005",
				Disabled:   true,
				Status:     inventoryv1.AgentStatus_AGENT_STATUS_DONE,
				MetricsResolutions: &common.MetricsResolutions{
					Hr: durationpb.New(10 * time.Second),
				},
			}
			assert.Equal(t, expectedNodeExporter, actualNodeExporter.GetNodeExporter())

			actualAgent, err := as.Get(ctx, "00000000-0000-4000-8000-000000000006")
			require.NoError(t, err)
			assert.Equal(t, expectedNodeExporter, actualAgent.(*inventoryv1.NodeExporter))

			// the disabled collectors did not change, so no synchronous rebuild was needed
			as.vmdb.(*mockPrometheusService).AssertNotCalled(t, "ForceConfigurationUpdate", ctx)
		})

		// A collector added to the disabled set has to leave the scrape config before node_exporter
		// restarts without it, so the configuration is rebuilt synchronously.
		t.Run("ChangeNodeExporterDisableCollectors", func(t *testing.T) {
			vmdb := as.vmdb.(*mockPrometheusService)
			vmdb.On("ForceConfigurationUpdate", ctx).Return(nil).Once()

			actualNodeExporter, err := as.ChangeNodeExporter(
				ctx,
				"00000000-0000-4000-8000-000000000006",
				&inventoryv1.ChangeNodeExporterParams{
					DisableCollectors: []string{"diskstats"},
				},
			)
			require.NoError(t, err)
			assert.Equal(t, []string{"diskstats"}, actualNodeExporter.GetNodeExporter().DisabledCollectors)
			vmdb.AssertNumberOfCalls(t, "ForceConfigurationUpdate", 1)
		})

		// The change is committed before the rebuild, so a failing rebuild must neither fail the request
		// nor skip the exporter restart; the asynchronous update picks the configuration up instead.
		t.Run("ChangeNodeExporterDisableCollectorsWithFailingConfigurationUpdate", func(t *testing.T) {
			vmdb := as.vmdb.(*mockPrometheusService)
			vmdb.On("ForceConfigurationUpdate", ctx).Return(errors.New("VictoriaMetrics is not ready")).Once()
			requestsBefore := countCalls(vmdb, "RequestConfigurationUpdate")

			actualNodeExporter, err := as.ChangeNodeExporter(
				ctx,
				"00000000-0000-4000-8000-000000000006",
				&inventoryv1.ChangeNodeExporterParams{
					DisableCollectors: []string{"diskstats", "meminfo"},
				},
			)
			require.NoError(t, err)
			assert.Equal(t, []string{"diskstats", "meminfo"}, actualNodeExporter.GetNodeExporter().DisabledCollectors)
			assert.Equal(t, requestsBefore+1, countCalls(vmdb, "RequestConfigurationUpdate"))
			as.state.(*mockAgentsStateUpdater).AssertCalled(t, "RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
		})

		// Re-enabling a collector needs the opposite order, so it is left to the asynchronous update
		// that agents.Handler.stateChanged triggers once the exporter is back up.
		t.Run("ChangeNodeExporterEnableCollectorsBack", func(t *testing.T) {
			vmdb := as.vmdb.(*mockPrometheusService)

			actualNodeExporter, err := as.ChangeNodeExporter(
				ctx,
				"00000000-0000-4000-8000-000000000006",
				&inventoryv1.ChangeNodeExporterParams{
					DisableCollectors: []string{},
				},
			)
			require.NoError(t, err)
			assert.Empty(t, actualNodeExporter.GetNodeExporter().DisabledCollectors)
			vmdb.AssertNumberOfCalls(t, "ForceConfigurationUpdate", 2)

			// clearing the list stores an empty slice, not nil; the subtests below reuse this expectation
			expectedNodeExporter.DisabledCollectors = []string{}
		})

		// One request can disable a collector and re-enable another at the same time. The re-enabled one
		// may not come back into collect[] while the running exporter still has it disabled, so what the
		// forced rebuild reads is the union of the old and the new set, not the new set alone.
		t.Run("ChangeNodeExporterMixedCollectorChange", func(t *testing.T) {
			vmdb := as.vmdb.(*mockPrometheusService)
			agentID := "00000000-0000-4000-8000-000000000006"

			vmdb.On("ForceConfigurationUpdate", ctx).Return(nil).Once()

			_, err := as.ChangeNodeExporter(ctx, agentID, &inventoryv1.ChangeNodeExporterParams{
				DisableCollectors: []string{"diskstats", "meminfo"},
			})
			require.NoError(t, err)

			var disabledAtRebuild []string
			vmdb.On("ForceConfigurationUpdate", ctx).Return(nil).Once().Run(func(mock.Arguments) {
				agent, err := models.FindAgentByID(as.db.Querier, agentID)
				require.NoError(t, err)
				disabledAtRebuild = agent.ExporterOptions.DisabledCollectors
			})

			actualNodeExporter, err := as.ChangeNodeExporter(ctx, agentID, &inventoryv1.ChangeNodeExporterParams{
				DisableCollectors: []string{"meminfo", "loadavg"},
			})
			require.NoError(t, err)

			assert.ElementsMatch(t, []string{"diskstats", "meminfo", "loadavg"}, disabledAtRebuild)
			assert.Equal(t, []string{"meminfo", "loadavg"}, actualNodeExporter.GetNodeExporter().DisabledCollectors)

			// leave the agent the way the surrounding subtests expect to find it
			_, err = as.ChangeNodeExporter(ctx, agentID, &inventoryv1.ChangeNodeExporterParams{
				DisableCollectors: []string{},
			})
			require.NoError(t, err)
		})

		// The widened set is committed before the requested change is applied, so a change that fails
		// afterwards has to put the agent back where it was instead of leaving it on the union.
		t.Run("ChangeNodeExporterRestoresWidenedCollectorsOnFailure", func(t *testing.T) {
			vmdb := as.vmdb.(*mockPrometheusService)
			agentID := "00000000-0000-4000-8000-000000000006"

			vmdb.On("ForceConfigurationUpdate", ctx).Return(nil).Once()
			forcedBefore := countCalls(vmdb, "ForceConfigurationUpdate")
			requestsBefore := countCalls(vmdb, "RequestConfigurationUpdate")

			// the widen succeeds, then models.ApplyAgentChange rejects the label name and rolls the
			// requested change back
			_, err := as.ChangeNodeExporter(ctx, agentID, &inventoryv1.ChangeNodeExporterParams{
				DisableCollectors: []string{"diskstats"},
				CustomLabels:      &common.StringMap{Values: map[string]string{"invalid-label": "value"}},
			})
			require.Error(t, err)
			assert.Equal(t, codes.InvalidArgument, status.Code(err))

			assert.Equal(t, forcedBefore+1, countCalls(vmdb, "ForceConfigurationUpdate"))

			agent, err := models.FindAgentByID(as.db.Querier, agentID)
			require.NoError(t, err)
			assert.Empty(t, agent.ExporterOptions.DisabledCollectors)

			// the union reached the scrape config, so it has to be rebuilt from the restored set
			assert.Equal(t, requestsBefore+1, countCalls(vmdb, "RequestConfigurationUpdate"))
		})

		t.Run("AddMySQLExporter", func(t *testing.T) {
			var err error
			ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
			ms, err = ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-mysql",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(3306)),
			})
			require.NoError(t, err)

			actualAgent, err := as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
				PmmAgentId:        pmmAgentID,
				ServiceId:         ms.ServiceId,
				Username:          "username",
				ConnectionTimeout: durationpb.New(11 * time.Second),
			})
			require.NoError(t, err)
			expectedMySQLdExporter = &inventoryv1.MySQLdExporter{
				AgentId:           "00000000-0000-4000-8000-000000000008",
				PmmAgentId:        "00000000-0000-4000-8000-000000000005",
				ServiceId:         ms.ServiceId,
				Username:          "username",
				Status:            inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
				ConnectionTimeout: durationpb.New(11 * time.Second),
			}
			assert.Equal(t, expectedMySQLdExporter, actualAgent.GetMysqldExporter())

			exporter, err := as.Get(ctx, "00000000-0000-4000-8000-000000000008")
			require.NoError(t, err)
			assert.Equal(t, expectedMySQLdExporter, exporter.(*inventoryv1.MySQLdExporter))
		})

		t.Run("AddMongoDBExporter", func(t *testing.T) {
			ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-mongo",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(27017)),
			})
			require.NoError(t, err)

			actualAgent, err := as.AddMongoDBExporter(ctx, &inventoryv1.AddMongoDBExporterParams{
				PmmAgentId:                     pmmAgentID,
				ServiceId:                      ms.ServiceId,
				Username:                       "username",
				StatsCollections:               nil,
				CollectionsLimit:               0, // no limit
				EnableDiagnosticDataHistograms: true,
			})
			require.NoError(t, err)
			expectedMongoDBExporter = &inventoryv1.MongoDBExporter{
				AgentId:                        "00000000-0000-4000-8000-00000000000a",
				PmmAgentId:                     pmmAgentID,
				ServiceId:                      ms.ServiceId,
				Username:                       "username",
				Status:                         inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
				EnableDiagnosticDataHistograms: true,
			}
			assert.Equal(t, expectedMongoDBExporter, actualAgent.GetMongodbExporter())

			exporter, err := as.Get(ctx, "00000000-0000-4000-8000-00000000000a")
			require.NoError(t, err)
			assert.Equal(t, expectedMongoDBExporter, exporter.(*inventoryv1.MongoDBExporter))
		})

		t.Run("AddQANMySQLSlowlogAgent", func(t *testing.T) {
			actualAgent, err := as.AddQANMySQLSlowlogAgent(ctx, &inventoryv1.AddQANMySQLSlowlogAgentParams{
				PmmAgentId: pmmAgentID,
				ServiceId:  ms.ServiceId,
				Username:   "username",
			})
			require.NoError(t, err)
			expectedQANMySQLSlowlogAgent = &inventoryv1.QANMySQLSlowlogAgent{
				AgentId:    "00000000-0000-4000-8000-00000000000b",
				PmmAgentId: pmmAgentID,
				ServiceId:  ms.ServiceId,
				Username:   "username",
				Status:     inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
			}
			assert.Equal(t, expectedQANMySQLSlowlogAgent, actualAgent.GetQanMysqlSlowlogAgent())

			exporter, err := as.Get(ctx, "00000000-0000-4000-8000-00000000000b")
			require.NoError(t, err)
			assert.Equal(t, expectedQANMySQLSlowlogAgent, exporter.(*inventoryv1.QANMySQLSlowlogAgent))
		})

		t.Run("AddPostgreSQLExporter", func(t *testing.T) {
			var err error
			ps, err = ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-postgres",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(5432)),
			})
			require.NoError(t, err)

			actualAgent, err := as.AddPostgresExporter(ctx, &inventoryv1.AddPostgresExporterParams{
				PmmAgentId:        pmmAgentID,
				ServiceId:         ps.ServiceId,
				Username:          "username",
				ConnectionTimeout: durationpb.New(13 * time.Second),
			})
			require.NoError(t, err)
			expectedPostgresExporter = &inventoryv1.PostgresExporter{
				AgentId:           "00000000-0000-4000-8000-00000000000d",
				PmmAgentId:        pmmAgentID,
				ServiceId:         ps.ServiceId,
				Username:          "username",
				Status:            inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
				ConnectionTimeout: durationpb.New(13 * time.Second),
			}
			assert.Equal(t, expectedPostgresExporter, actualAgent.GetPostgresExporter())

			exporter, err := as.Get(ctx, "00000000-0000-4000-8000-00000000000d")
			require.NoError(t, err)
			assert.Equal(t, expectedPostgresExporter, exporter.(*inventoryv1.PostgresExporter))
		})

		t.Run("AddExternalExporter", func(t *testing.T) {
			actualAgent, err := as.AddExternalExporter(ctx, &inventoryv1.AddExternalExporterParams{
				RunsOnNodeId: models.PMMServerNodeID,
				ServiceId:    ps.ServiceId,
				Username:     "username",
				ListenPort:   9222,
			})
			require.NoError(t, err)
			expectedExternalExporter = &inventoryv1.ExternalExporter{
				AgentId:      "00000000-0000-4000-8000-00000000000e",
				RunsOnNodeId: models.PMMServerNodeID,
				ServiceId:    ps.ServiceId,
				Username:     "username",
				Scheme:       "http",
				MetricsPath:  "/metrics",
				ListenPort:   9222,
				Status:       inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
			}
			assert.Equal(t, expectedExternalExporter, actualAgent.GetExternalExporter())
		})

		t.Run("AddValkeyExporter", func(t *testing.T) {
			var err error
			valkey, err = ss.AddValkey(ctx, &models.AddDBMSServiceParams{
				ServiceName: "test-valkey",
				NodeID:      models.PMMServerNodeID,
				Address:     new("127.0.0.1"),
				Port:        new(uint16(6379)),
			})
			require.NoError(t, err)

			actualAgent, err := as.AddValkeyExporter(ctx, &inventoryv1.AddValkeyExporterParams{
				PmmAgentId: pmmAgentID,
				ServiceId:  valkey.ServiceId,
				Username:   "username",
				Password:   "password",
			})
			require.NoError(t, err)
			expectedValkeyExporter = &inventoryv1.ValkeyExporter{
				AgentId:    "00000000-0000-4000-8000-000000000010",
				PmmAgentId: pmmAgentID,
				ServiceId:  valkey.ServiceId,
				Username:   "username",
				Status:     inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
			}
			assert.Equal(t, expectedValkeyExporter, actualAgent.GetValkeyExporter())

			exporter, err := as.Get(ctx, "00000000-0000-4000-8000-000000000010")
			require.NoError(t, err)
			assert.Equal(t, expectedValkeyExporter, exporter.(*inventoryv1.ValkeyExporter))
		})

		var actualAgents []inventoryv1.Agent
		t.Run("ListAllAgents", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{})
			require.NoError(t, err)
			for i, a := range actualAgents {
				t.Logf("%d: %T %s", i, a, a)
			}
			require.Len(t, actualAgents, 12)

			// TODO: fix protobuf equality https://jira.percona.com/browse/PMM-6743
			assert.Equal(t, pmmAgentID, actualAgents[3].(*inventoryv1.PMMAgent).AgentId)
			assert.Equal(t, expectedNodeExporter.AgentId, actualAgents[4].(*inventoryv1.NodeExporter).AgentId)
			assert.Equal(t, expectedMySQLdExporter.AgentId, actualAgents[5].(*inventoryv1.MySQLdExporter).AgentId)
			assert.Equal(t, expectedMongoDBExporter.AgentId, actualAgents[6].(*inventoryv1.MongoDBExporter).AgentId)
			assert.Equal(t, expectedQANMySQLSlowlogAgent.AgentId, actualAgents[7].(*inventoryv1.QANMySQLSlowlogAgent).AgentId)
			assert.Equal(t, expectedPostgresExporter.AgentId, actualAgents[8].(*inventoryv1.PostgresExporter).AgentId)
			assert.Equal(t, expectedExternalExporter.AgentId, actualAgents[9].(*inventoryv1.ExternalExporter).AgentId)
		})

		t.Run("FilterByServiceID", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{ServiceID: ms.ServiceId})
			require.NoError(t, err)
			require.Len(t, actualAgents, 2)
			assert.Equal(t, expectedMySQLdExporter, actualAgents[0])
			assert.Equal(t, expectedQANMySQLSlowlogAgent, actualAgents[1])
		})

		t.Run("FilterByPMMAgent", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{PMMAgentID: pmmAgentID})
			require.NoError(t, err)
			require.Len(t, actualAgents, 6)
			assert.Equal(t, expectedNodeExporter, actualAgents[0])
			assert.Equal(t, expectedMySQLdExporter, actualAgents[1])
			assert.Equal(t, expectedMongoDBExporter, actualAgents[2])
			assert.Equal(t, expectedQANMySQLSlowlogAgent, actualAgents[3])
			assert.Equal(t, expectedPostgresExporter, actualAgents[4])
		})

		t.Run("FilterByNode", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{NodeID: models.PMMServerNodeID})
			require.NoError(t, err)
			require.Len(t, actualAgents, 2)
			assert.Equal(t, expectedNodeExporter, actualAgents[1])
		})

		t.Run("FilterByAgentType", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{AgentType: new(models.ExternalExporterType)})
			require.NoError(t, err)
			require.Len(t, actualAgents, 1)
			assert.Equal(t, expectedExternalExporter, actualAgents[0])
		})

		t.Run("FilterByMultipleFields", func(t *testing.T) {
			actualAgents, err := as.List(ctx, models.AgentFilters{PMMAgentID: pmmAgentID, NodeID: models.PMMServerNodeID})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `expected at most one param: pmm_agent_id, node_id or service_id`), err)
			assert.Nil(t, actualAgents)
		})

		t.Run("RemovePMMAgent", func(t *testing.T) {
			as.r.(*mockAgentsRegistry).On("Kick", ctx, "00000000-0000-4000-8000-000000000005").Return(true)
			err := as.Remove(ctx, "00000000-0000-4000-8000-000000000005", true)
			require.NoError(t, err)
			actualAgent, err := as.Get(ctx, "00000000-0000-4000-8000-000000000005")
			tests.AssertGRPCError(t, status.New(codes.NotFound, "Agent with ID 00000000-0000-4000-8000-000000000005 not found."), err)
			assert.Nil(t, actualAgent)

			actualAgents, err = as.List(ctx, models.AgentFilters{})
			require.NoError(t, err)
			require.Len(t, actualAgents, 5) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN, External exporter
		})
	})

	t.Run("GetEmptyID", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		actualNode, err := as.Get(ctx, "")
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Agent ID.`), err)
		assert.Nil(t, actualNode)
	})

	t.Run("AddPMMAgent", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(false)
		actualAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    false,
		}
		assert.Equal(t, expectedPMMAgent, actualAgent.GetPmmAgent())

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000006").Return(true)
		actualAgent, err = as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent = &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000006",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, actualAgent.GetPmmAgent())
	})

	t.Run("AddPmmAgentNotFound", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := as.AddNodeExporter(ctx, &inventoryv1.AddNodeExporterParams{
			PmmAgentId: "no-such-id",
		})
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Agent with ID no-such-id not found.`), err)
	})

	t.Run("AddRDSExporter", func(t *testing.T) {
		_, as, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{
			NodeName:     "rds1",
			Address:      "rds-mysql57",
			InstanceId:   "rds-mysql57-instance",
			NodeModel:    "db.t3.micro",
			Region:       "us-east-1",
			Az:           "us-east-1b",
			CustomLabels: map[string]string{"foo": "bar"},
		})
		require.NoError(t, err)
		expectedNode := &inventoryv1.RemoteRDSNode{
			NodeId:       "00000000-0000-4000-8000-000000000005",
			NodeName:     "rds1",
			Address:      "rds-mysql57",
			InstanceId:   "rds-mysql57-instance",
			NodeModel:    "db.t3.micro",
			Region:       "us-east-1",
			Az:           "us-east-1b",
			CustomLabels: map[string]string{"foo": "bar"},
		}
		assert.Equal(t, expectedNode, node)

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")

		agent, err := as.AddRDSExporter(ctx, &inventoryv1.AddRDSExporterParams{
			PmmAgentId:   "pmm-server",
			NodeId:       node.NodeId,
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			AwsSecretKey: "EXAMPLE_SECRET_KEY",
			CustomLabels: map[string]string{"baz": "qux"},
		})
		require.NoError(t, err)
		expectedAgent := &inventoryv1.RDSExporter{
			AgentId:      "00000000-0000-4000-8000-000000000006",
			PmmAgentId:   "pmm-server",
			NodeId:       "00000000-0000-4000-8000-000000000005",
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			CustomLabels: map[string]string{"baz": "qux"},
			Status:       inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedAgent, agent.GetRdsExporter())

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")

		changedAgent, err := as.ChangeRDSExporter(ctx, "00000000-0000-4000-8000-000000000006", &inventoryv1.ChangeRDSExporterParams{})
		require.NoError(t, err)
		expectedAgent = &inventoryv1.RDSExporter{
			AgentId:      "00000000-0000-4000-8000-000000000006",
			PmmAgentId:   "pmm-server",
			NodeId:       "00000000-0000-4000-8000-000000000005",
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			CustomLabels: map[string]string{"baz": "qux"},
			Status:       inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedAgent, changedAgent.GetRdsExporter())

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")

		changedAgent, err = as.ChangeRDSExporter(ctx, "00000000-0000-4000-8000-000000000006", &inventoryv1.ChangeRDSExporterParams{})
		require.NoError(t, err)
		expectedAgent = &inventoryv1.RDSExporter{
			AgentId:      "00000000-0000-4000-8000-000000000006",
			PmmAgentId:   "pmm-server",
			NodeId:       "00000000-0000-4000-8000-000000000005",
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			CustomLabels: map[string]string{"baz": "qux"},
			Status:       inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedAgent, changedAgent.GetRdsExporter())
	})

	t.Run("AddExternalExporter", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.vmdb.(*mockPrometheusService).On("RequestConfigurationUpdate").Return()

		service, err := ss.AddExternalService(ctx, &models.AddDBMSServiceParams{
			ServiceName:   "External service",
			NodeID:        models.PMMServerNodeID,
			ExternalGroup: "external",
		})
		require.NoError(t, err)
		require.NotNil(t, service)

		agent, err := as.AddExternalExporter(ctx, &inventoryv1.AddExternalExporterParams{
			RunsOnNodeId: models.PMMServerNodeID,
			ServiceId:    service.ServiceId,
			Username:     "username",
			ListenPort:   12345,
		})
		require.NoError(t, err)
		expectedExternalExporter := &inventoryv1.ExternalExporter{
			AgentId:      "00000000-0000-4000-8000-000000000006",
			RunsOnNodeId: models.PMMServerNodeID,
			ServiceId:    service.ServiceId,
			Username:     "username",
			Scheme:       "http",
			MetricsPath:  "/metrics",
			ListenPort:   12345,
			Status:       inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedExternalExporter, agent.GetExternalExporter())

		actualAgent, err := as.Get(ctx, "00000000-0000-4000-8000-000000000006")
		require.NoError(t, err)
		assert.Equal(t, expectedExternalExporter, actualAgent)
	})

	t.Run("AddServiceNotFound", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		_, err = as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
			PmmAgentId: pmmAgent.GetPmmAgent().AgentId,
			ServiceId:  "no-such-id",
		})
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Service with ID "no-such-id" not found.`), err)
	})

	t.Run("RemoveNotFound", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		err := as.Remove(ctx, "no-such-id", false)
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Agent with ID no-such-id not found.`), err)
	})

	t.Run("PushMetricsMongodbExporter", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())
		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)
		actualAgent, err := as.AddMongoDBExporter(ctx, &inventoryv1.AddMongoDBExporterParams{
			PmmAgentId:  pmmAgent.GetPmmAgent().AgentId,
			ServiceId:   ms.ServiceId,
			Username:    "username",
			PushMetrics: true,
		})
		require.NoError(t, err)
		expectedMongoDBExporter := &inventoryv1.MongoDBExporter{
			AgentId:            "00000000-0000-4000-8000-000000000007",
			PmmAgentId:         pmmAgent.GetPmmAgent().AgentId,
			ServiceId:          ms.ServiceId,
			Username:           "username",
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedMongoDBExporter, actualAgent.GetMongodbExporter())
	})

	t.Run("PushMetricsNodeExporter", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())

		actualNodeExporter, err := as.AddNodeExporter(ctx, &inventoryv1.AddNodeExporterParams{
			PmmAgentId:  pmmAgent.GetPmmAgent().AgentId,
			PushMetrics: true,
		})
		require.NoError(t, err)
		expectedNodeExporter := &inventoryv1.NodeExporter{
			AgentId:            "00000000-0000-4000-8000-000000000006",
			PmmAgentId:         "00000000-0000-4000-8000-000000000005",
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedNodeExporter, actualNodeExporter.GetNodeExporter())
	})

	t.Run("PushMetricsPostgresSQLExporter", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())
		ps, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-postgres",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)

		actualAgent, err := as.AddPostgresExporter(ctx, &inventoryv1.AddPostgresExporterParams{
			PmmAgentId:  pmmAgent.GetPmmAgent().AgentId,
			ServiceId:   ps.ServiceId,
			Username:    "username",
			PushMetrics: true,
		})
		require.NoError(t, err)
		expectedPostgresExporter := &inventoryv1.PostgresExporter{
			AgentId:            "00000000-0000-4000-8000-000000000007",
			PmmAgentId:         pmmAgent.GetPmmAgent().AgentId,
			ServiceId:          ps.ServiceId,
			Username:           "username",
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedPostgresExporter, actualAgent.GetPostgresExporter())
	})

	t.Run("PushMetricsMySQLExporter", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)
		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		s, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)

		actualAgent, err := as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
			PmmAgentId:  pmmAgent.GetPmmAgent().AgentId,
			ServiceId:   s.ServiceId,
			Username:    "username",
			PushMetrics: true,
		})
		require.NoError(t, err)
		expectedMySQLdExporter := &inventoryv1.MySQLdExporter{
			AgentId:            "00000000-0000-4000-8000-000000000007",
			PmmAgentId:         "00000000-0000-4000-8000-000000000005",
			ServiceId:          s.ServiceId,
			Username:           "username",
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedMySQLdExporter, actualAgent.GetMysqldExporter())
	})

	t.Run("PushMetricsRdsExporter", func(t *testing.T) {
		_, as, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{
			NodeName:     "rds1",
			Address:      "rds-mysql57",
			InstanceId:   "rds-mysql57-instance",
			NodeModel:    "db.t3.micro",
			Region:       "us-east-1",
			Az:           "us-east-1b",
			CustomLabels: map[string]string{"foo": "bar"},
		})
		require.NoError(t, err)
		expectedNode := &inventoryv1.RemoteRDSNode{
			NodeId:       "00000000-0000-4000-8000-000000000005",
			NodeName:     "rds1",
			Address:      "rds-mysql57",
			InstanceId:   "rds-mysql57-instance",
			NodeModel:    "db.t3.micro",
			Region:       "us-east-1",
			Az:           "us-east-1b",
			CustomLabels: map[string]string{"foo": "bar"},
		}
		assert.Equal(t, expectedNode, node)

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")

		agent, err := as.AddRDSExporter(ctx, &inventoryv1.AddRDSExporterParams{
			PmmAgentId:   "pmm-server",
			NodeId:       node.NodeId,
			AwsAccessKey: "EXAMPLE_ACCESS_KEY",
			AwsSecretKey: "EXAMPLE_SECRET_KEY",
			CustomLabels: map[string]string{"baz": "qux"},
			PushMetrics:  true,
		})
		require.NoError(t, err)
		expectedAgent := &inventoryv1.RDSExporter{
			AgentId:            "00000000-0000-4000-8000-000000000006",
			PmmAgentId:         "pmm-server",
			NodeId:             "00000000-0000-4000-8000-000000000005",
			AwsAccessKey:       "EXAMPLE_ACCESS_KEY",
			CustomLabels:       map[string]string{"baz": "qux"},
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedAgent, agent.GetRdsExporter())
	})

	t.Run("PushMetricsExternalExporter", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "pmm-server")

		service, err := ss.AddExternalService(ctx, &models.AddDBMSServiceParams{
			ServiceName:   "External service",
			NodeID:        models.PMMServerNodeID,
			ExternalGroup: "external",
		})
		require.NoError(t, err)
		require.NotNil(t, service)

		agent, err := as.AddExternalExporter(ctx, &inventoryv1.AddExternalExporterParams{
			RunsOnNodeId: models.PMMServerNodeID,
			ServiceId:    service.ServiceId,
			Username:     "username",
			ListenPort:   12345,
			PushMetrics:  true,
		})
		require.NoError(t, err)
		expectedExternalExporter := &inventoryv1.ExternalExporter{
			AgentId:            "00000000-0000-4000-8000-000000000006",
			RunsOnNodeId:       models.PMMServerNodeID,
			ServiceId:          service.ServiceId,
			Username:           "username",
			Scheme:             "http",
			MetricsPath:        "/metrics",
			ListenPort:         12345,
			PushMetricsEnabled: true,
			Status:             inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
		}
		assert.Equal(t, expectedExternalExporter, agent.GetExternalExporter())

		actualAgent, err := as.Get(ctx, "00000000-0000-4000-8000-000000000006")
		require.NoError(t, err)
		assert.Equal(t, expectedExternalExporter, actualAgent)
	})

	t.Run("AddRTAMongoDBAgent", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil)

		// Add PMM Agent
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())

		// Add MongoDB Service
		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo-rta",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		// Add RTA MongoDB Agent
		actualAgent, err := as.AddRTAMongoDBAgent(ctx, &inventoryv1.AddRTAMongoDBAgentParams{
			PmmAgentId: pmmAgent.GetPmmAgent().AgentId,
			ServiceId:  ms.ServiceId,
			Username:   "username",
			RtaOptions: &inventoryv1.RTAOptions{
				CollectInterval: durationpb.New(3 * time.Second),
			},
		})
		require.NoError(t, err)

		expectedRTAMongoDBAgent := &inventoryv1.RTAMongoDBAgent{
			AgentId:    "00000000-0000-4000-8000-000000000007",
			PmmAgentId: pmmAgent.GetPmmAgent().AgentId,
			ServiceId:  ms.ServiceId,
			Username:   "username",
			Status:     inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN,
			RtaOptions: &inventoryv1.RTAOptions{
				CollectInterval: durationpb.New(3 * time.Second),
			},
		}
		assert.Equal(t, expectedRTAMongoDBAgent, actualAgent.GetRtaMongodbAgent())
	})
}

// internalPgQANAgent returns the QAN agent of PMM's internal PostgreSQL created by the fixtures.
// It is looked up instead of named by a predicted ID, because the fixture IDs shift as soon as an
// agent is added to models.setupPMMServerAgents ahead of it.
func internalPgQANAgent(t *testing.T, as *AgentsService) *models.Agent {
	t.Helper()

	agent, err := models.FindInternalPgQANAgent(as.db.Querier)
	require.NoError(t, err)

	return agent
}

func TestChangeQANPostgreSQLPgStatementsAgentWithEnvVar(t *testing.T) {
	// PMM_ENABLE_INTERNAL_PG_QAN is read twice on a real server: once by the fixtures, which create
	// the QAN agent of PMM's internal PostgreSQL enabled or disabled accordingly, and once by the
	// guard under test. Subtests therefore decide on the variable before calling setup(t), so that
	// the stored state and the pinned state agree the way they do on a server, and so that an
	// ambient value in the developer's or CI environment cannot change what the fixtures create.

	t.Run("RejectDisablingWhilePinnedEnabled", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "true")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		require.False(t, agent.Disabled, "the fixtures create the agent enabled when the variable is true")

		_, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable:   new(false),
			LogLevel: inventoryv1.LogLevel_LOG_LEVEL_DEBUG.Enum(),
		})
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition,
			"QAN for PMM's internal PostgreSQL server is set to true via an environment variable."), err)

		// A rejected request must not leave any of the requested changes behind.
		stored, err := models.FindAgentByID(as.db.Querier, agent.AgentID)
		require.NoError(t, err)
		assert.False(t, stored.Disabled)
		assert.Nil(t, stored.LogLevel)
	})

	t.Run("RejectEnablingWhilePinnedDisabled", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "false")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		require.True(t, agent.Disabled)

		_, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable:   new(true),
			LogLevel: inventoryv1.LogLevel_LOG_LEVEL_DEBUG.Enum(),
		})
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition,
			"QAN for PMM's internal PostgreSQL server is set to false via an environment variable."), err)

		stored, err := models.FindAgentByID(as.db.Querier, agent.AgentID)
		require.NoError(t, err)
		assert.True(t, stored.Disabled)
		assert.Nil(t, stored.LogLevel)
	})

	t.Run("AllowRequestThatDoesNotChangeTheEnabledState", func(t *testing.T) {
		// Nothing reconciles the stored state with the variable after the fixtures ran, so an
		// operator who adds PMM_ENABLE_INTERNAL_PG_QAN=true to an existing installation ends up with
		// a disabled agent and a variable that says enabled. A request echoing the current state
		// back, as a UI PATCH does, changes nothing and must not take unrelated parameters down
		// with it.
		tests.UnsetEnv(t, env.EnableInternalPgQAN)
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		require.True(t, agent.Disabled)

		t.Setenv(env.EnableInternalPgQAN, "true")
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID)

		changed, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable:   new(false),
			LogLevel: inventoryv1.LogLevel_LOG_LEVEL_DEBUG.Enum(),
		})
		require.NoError(t, err)
		assert.True(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)
		assert.Equal(t, inventoryv1.LogLevel_LOG_LEVEL_DEBUG, changed.GetQanPostgresqlPgstatementsAgent().LogLevel)
	})

	t.Run("AllowMovingTowardsThePinnedState", func(t *testing.T) {
		tests.UnsetEnv(t, env.EnableInternalPgQAN)
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		require.True(t, agent.Disabled)

		t.Setenv(env.EnableInternalPgQAN, "true")
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID)

		// The variable pins a state, it does not forbid reaching it.
		changed, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable: new(true),
		})
		require.NoError(t, err)
		assert.False(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)
	})

	t.Run("AllowParametersUnrelatedToTheEnabledState", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "true")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID)

		changed, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			LogLevel:       inventoryv1.LogLevel_LOG_LEVEL_DEBUG.Enum(),
			MaxQueryLength: new(int32(2048)),
		})
		require.NoError(t, err)
		assert.Equal(t, inventoryv1.LogLevel_LOG_LEVEL_DEBUG, changed.GetQanPostgresqlPgstatementsAgent().LogLevel)
		assert.Equal(t, int32(2048), changed.GetQanPostgresqlPgstatementsAgent().MaxQueryLength)
		assert.False(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)
	})

	t.Run("RejectRequestThroughParamsOfAnotherAgentType", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "true")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)

		// The inventory API picks the Change*Agent method from the request payload and not from the
		// type of the agent being changed, so any of them can be pointed at the internal QAN agent.
		// The type precheck gets there first and refuses the request for any agent, internal or
		// not, so the env guard below it is never consulted -- what this pins is that the internal
		// agent cannot be reached through another type's params, and that nothing is applied. The
		// variable is still set because the fixtures read it to decide the agent's initial state,
		// which the assertions below depend on.
		changed, err := as.ChangeQANPostgreSQLPgStatMonitorAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatMonitorAgentParams{
			Enable:   new(false),
			LogLevel: inventoryv1.LogLevel_LOG_LEVEL_DEBUG.Enum(),
		})
		assert.Nil(t, changed)
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, fmt.Sprintf("Agent with ID %s has type %s, expected %s.",
			agent.AgentID, models.QANPostgreSQLPgStatementsAgentType, models.QANPostgreSQLPgStatMonitorAgentType)), err)

		stored, err := models.FindAgentByID(as.db.Querier, agent.AgentID)
		require.NoError(t, err)
		assert.False(t, stored.Disabled)
		assert.Nil(t, stored.LogLevel)
	})

	t.Run("AllowRemotePostgreSQLUnderPMMServersAgent", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "true")
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// RDS and Azure discovery attach the QAN agent of a remote PostgreSQL instance to PMM
		// Server's own pmm-agent, so agent type and pmm-agent alone do not identify the internal
		// QAN agent. QAN for such an instance has nothing to do with PMM's own database and stays
		// switchable while the variable is set.
		ps, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "remote-postgres",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)

		// One state update for adding the QAN agent, another one for changing it.
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID).Times(2)

		added, err := as.AddQANPostgreSQLPgStatementsAgent(ctx, &inventoryv1.AddQANPostgreSQLPgStatementsAgentParams{
			PmmAgentId:          models.PMMServerAgentID,
			ServiceId:           ps.ServiceId,
			Username:            "username",
			SkipConnectionCheck: true,
		})
		require.NoError(t, err)

		changed, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, added.GetQanPostgresqlPgstatementsAgent().AgentId,
			&inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
				Enable: new(false),
			})
		require.NoError(t, err)
		assert.True(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)
	})

	t.Run("AllowOtherAgentTypesOfPMMServer", func(t *testing.T) {
		t.Setenv(env.EnableInternalPgQAN, "true")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// The postgres_exporter of PMM's internal PostgreSQL, running under the same pmm-agent as
		// the QAN agent that the variable pins. The variable covers QAN only.
		pgExporters, err := models.FindAgents(as.db.Querier, models.AgentFilters{
			PMMAgentID: models.PMMServerAgentID,
			AgentType:  new(models.PostgresExporterType),
		})
		require.NoError(t, err)
		require.Len(t, pgExporters, 1)

		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID)

		changed, err := as.ChangePostgresExporter(ctx, pgExporters[0].AgentID, &inventoryv1.ChangePostgresExporterParams{
			Enable: new(false),
		})
		require.NoError(t, err)
		assert.True(t, changed.GetPostgresExporter().Disabled)
	})

	t.Run("RejectWhenValueIsNotABool", func(t *testing.T) {
		// pmm-managed-init refuses to start PMM Server on an unparsable value, so reaching the guard
		// with one means that validation was bypassed. The intent to pin the state is clear even
		// though the value is not, so the change is refused rather than silently unpinned.
		t.Setenv(env.EnableInternalPgQAN, "not-a-bool")
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		require.True(t, agent.Disabled)

		_, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable: new(true),
		})
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition,
			`QAN for PMM's internal PostgreSQL server is configured via an environment variable: `+
				`invalid value 'not-a-bool' for environment variable PMM_ENABLE_INTERNAL_PG_QAN: `+
				`strconv.ParseBool: parsing "not-a-bool": invalid syntax.`), err)

		stored, err := models.FindAgentByID(as.db.Querier, agent.AgentID)
		require.NoError(t, err)
		assert.True(t, stored.Disabled)
	})

	t.Run("AllowAnyChangeWhenVariableNotSet", func(t *testing.T) {
		tests.UnsetEnv(t, env.EnableInternalPgQAN)
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agent := internalPgQANAgent(t, as)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, models.PMMServerAgentID).Times(2)

		changed, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable: new(true),
		})
		require.NoError(t, err)
		assert.False(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)

		changed, err = as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agent.AgentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{
			Enable: new(false),
		})
		require.NoError(t, err)
		assert.True(t, changed.GetQanPostgresqlPgstatementsAgent().Disabled)
	})
}

// TestChangeAgentExpectedTypes pins the expectedType argument that every Change*Agent method hands
// to executeAgentChange. That argument restates what the method's own type assertion on the result
// already says, and the compiler cannot tie the two together: a wrong constant turns every valid
// request to that method into InvalidArgument while the suite stays green.
//
// Each method is pointed at an agent of a known different type, and the rejection names the type the
// method expects -- which is the value under test. Doing it in the reject direction keeps one shared
// probe agent from the fixtures instead of building an agent of all seventeen types, and fails on
// exactly the same drift. No mocks: the type check is the first thing executeAgentChange does, so
// nothing reaches the registry or the state updater.
func TestChangeAgentExpectedTypes(t *testing.T) {
	_, as, _, teardown, ctx, _ := setup(t) //nolint:dogsled
	t.Cleanup(func() { teardown(t) })

	probe := func(t *testing.T, agentType models.AgentType) *models.Agent {
		t.Helper()

		agents, err := models.FindAgents(as.db.Querier, models.AgentFilters{
			PMMAgentID: models.PMMServerAgentID,
			AgentType:  &agentType,
		})
		require.NoError(t, err)
		require.Len(t, agents, 1)

		return agents[0]
	}

	for _, tc := range []struct {
		want   models.AgentType
		change func(agentID string) error
	}{
		{
			want: models.NodeExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeNodeExporter(ctx, agentID, &inventoryv1.ChangeNodeExporterParams{})
				return err
			},
		},
		{
			want: models.MySQLdExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeMySQLdExporter(ctx, agentID, &inventoryv1.ChangeMySQLdExporterParams{})
				return err
			},
		},
		{
			want: models.MongoDBExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{})
				return err
			},
		},
		{
			want: models.QANMySQLPerfSchemaAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANMySQLPerfSchemaAgent(ctx, agentID, &inventoryv1.ChangeQANMySQLPerfSchemaAgentParams{})
				return err
			},
		},
		{
			want: models.QANMySQLSlowlogAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANMySQLSlowlogAgent(ctx, agentID, &inventoryv1.ChangeQANMySQLSlowlogAgentParams{})
				return err
			},
		},
		{
			want: models.PostgresExporterType,
			change: func(agentID string) error {
				_, err := as.ChangePostgresExporter(ctx, agentID, &inventoryv1.ChangePostgresExporterParams{})
				return err
			},
		},
		{
			want: models.ValkeyExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeValkeyExporter(ctx, agentID, &inventoryv1.ChangeValkeyExporterParams{})
				return err
			},
		},
		{
			want: models.QANMongoDBProfilerAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANMongoDBProfilerAgent(ctx, agentID, &inventoryv1.ChangeQANMongoDBProfilerAgentParams{})
				return err
			},
		},
		{
			want: models.QANMongoDBMongologAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANMongoDBMongologAgent(ctx, agentID, &inventoryv1.ChangeQANMongoDBMongologAgentParams{})
				return err
			},
		},
		{
			want: models.ProxySQLExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeProxySQLExporter(ctx, agentID, &inventoryv1.ChangeProxySQLExporterParams{})
				return err
			},
		},
		{
			want: models.QANPostgreSQLPgStatementsAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANPostgreSQLPgStatementsAgent(ctx, agentID, &inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams{})
				return err
			},
		},
		{
			want: models.QANPostgreSQLPgStatMonitorAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeQANPostgreSQLPgStatMonitorAgent(ctx, agentID, &inventoryv1.ChangeQANPostgreSQLPgStatMonitorAgentParams{})
				return err
			},
		},
		{
			want: models.RDSExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeRDSExporter(ctx, agentID, &inventoryv1.ChangeRDSExporterParams{})
				return err
			},
		},
		{
			want: models.ExternalExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeExternalExporter(ctx, agentID, &inventoryv1.ChangeExternalExporterParams{})
				return err
			},
		},
		{
			want: models.AzureDatabaseExporterType,
			change: func(agentID string) error {
				_, err := as.ChangeAzureDatabaseExporter(ctx, agentID, &inventoryv1.ChangeAzureDatabaseExporterParams{})
				return err
			},
		},
		{
			want: models.NomadAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeNomadAgent(ctx, agentID, &inventoryv1.ChangeNomadAgentParams{})
				return err
			},
		},
		{
			want: models.RTAMongoDBAgentType,
			change: func(agentID string) error {
				_, err := as.ChangeRTAMongoDBAgent(ctx, agentID, &inventoryv1.ChangeRTAMongoDBAgentParams{})
				return err
			},
		},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			// The fixtures give PMM Server one node_exporter and one postgres_exporter; either
			// serves as an agent of the wrong type for every method but its own.
			probeType := models.NodeExporterType
			if tc.want == models.NodeExporterType {
				probeType = models.PostgresExporterType
			}
			agent := probe(t, probeType)

			err := tc.change(agent.AgentID)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, fmt.Sprintf(
				"Agent with ID %s has type %s, expected %s.", agent.AgentID, probeType, tc.want,
			)), err)
		})
	}
}

func TestChangeAgentRejectsAgentOfAnotherType(t *testing.T) {
	t.Run("PostgresExporterThroughNodeExporterParams", func(t *testing.T) {
		_, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// Pointing a Change*Agent method at an agent of a different type used to commit the change
		// and then fail the type assertion in the caller, so the agent ended up modified, pmm-agent
		// was never told and the client got codes.Internal. The request is now refused instead.
		pgExporters, err := models.FindAgents(as.db.Querier, models.AgentFilters{
			PMMAgentID: models.PMMServerAgentID,
			AgentType:  new(models.PostgresExporterType),
		})
		require.NoError(t, err)
		require.Len(t, pgExporters, 1)

		_, err = as.ChangeNodeExporter(ctx, pgExporters[0].AgentID, &inventoryv1.ChangeNodeExporterParams{
			Enable: new(false),
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, fmt.Sprintf("Agent with ID %s has type %s, expected %s.",
			pgExporters[0].AgentID, models.PostgresExporterType, models.NodeExporterType)), err)

		stored, err := models.FindAgentByID(as.db.Querier, pgExporters[0].AgentID)
		require.NoError(t, err)
		assert.False(t, stored.Disabled)
	})

	t.Run("PostgresExporterThroughNodeExporterDisableCollectors", func(t *testing.T) {
		_, as, _, teardown, ctx, vmdb := setup(t)
		t.Cleanup(func() { teardown(t) })

		// The disabled-collector widening commits ahead of executeAgentChange, so it has to skip an
		// agent of another type too, or the refused request would still reach the stored row and the
		// scrape config.
		pgExporters, err := models.FindAgents(as.db.Querier, models.AgentFilters{
			PMMAgentID: models.PMMServerAgentID,
			AgentType:  new(models.PostgresExporterType),
		})
		require.NoError(t, err)
		require.Len(t, pgExporters, 1)

		_, err = as.ChangeNodeExporter(ctx, pgExporters[0].AgentID, &inventoryv1.ChangeNodeExporterParams{
			DisableCollectors: []string{"diskstats"},
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, fmt.Sprintf("Agent with ID %s has type %s, expected %s.",
			pgExporters[0].AgentID, models.PostgresExporterType, models.NodeExporterType)), err)

		assert.Zero(t, countCalls(vmdb, "ForceConfigurationUpdate"))
		assert.Zero(t, countCalls(vmdb, "RequestConfigurationUpdate"))

		stored, err := models.FindAgentByID(as.db.Querier, pgExporters[0].AgentID)
		require.NoError(t, err)
		assert.Equal(t, pgExporters[0].ExporterOptions.DisabledCollectors, stored.ExporterOptions.DisabledCollectors)
	})
}

func TestChangeRTAMongoDBAgent(t *testing.T) {
	t.Run("update RTA options ", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", models.PMMServerAgentID).Return(true)
		actualAgents, err := as.List(ctx, models.AgentFilters{})
		require.NoError(t, err)
		require.Len(t, actualAgents, 4) // PMM Server's pmm-agent, node_exporter, postgres_exporter, PostgreSQL QAN

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005")

		// Add PMM Agent
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		expectedPMMAgent := &inventoryv1.PMMAgent{
			AgentId:      "00000000-0000-4000-8000-000000000005",
			RunsOnNodeId: models.PMMServerNodeID,
			Connected:    true,
		}
		assert.Equal(t, expectedPMMAgent, pmmAgent.GetPmmAgent())

		// Add MongoDB Service
		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo-rta",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		// Add RTA MongoDB Agent with default RTA options
		rtaAgent, err := as.AddRTAMongoDBAgent(ctx, &inventoryv1.AddRTAMongoDBAgentParams{
			PmmAgentId:          pmmAgent.GetPmmAgent().AgentId,
			ServiceId:           ms.ServiceId,
			Username:            "username",
			SkipConnectionCheck: true,
		})
		require.NoError(t, err)
		assert.Equal(t, durationpb.New(2*time.Second), rtaAgent.GetRtaMongodbAgent().RtaOptions.CollectInterval)

		resp, err := as.ChangeRTAMongoDBAgent(ctx, rtaAgent.GetRtaMongodbAgent().AgentId, &inventoryv1.ChangeRTAMongoDBAgentParams{
			RtaOptions: &inventoryv1.RTAOptions{
				CollectInterval: durationpb.New(5 * time.Second),
			},
		})
		require.NoError(t, err)
		assert.Equal(t, durationpb.New(5*time.Second), resp.GetRtaMongodbAgent().RtaOptions.CollectInterval)
	})
}

// addPMMAgentAndRTAService adds a pmm-agent, without a reported version when pmmAgentVersion is empty, and a service, and returns their IDs.
func addPMMAgentAndRTAService(
	ctx context.Context, t *testing.T, ss *ServicesService, as *AgentsService, pmmAgentVersion string, serviceType models.ServiceType,
) (string, string) {
	t.Helper()

	as.r.(*mockAgentsRegistry).On("IsConnected", mock.Anything).Return(true)
	// A refused RTA agent never triggers a state update.
	as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, mock.Anything).Maybe()

	pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
		RunsOnNodeId: models.PMMServerNodeID,
	})
	require.NoError(t, err)
	pmmAgentID := pmmAgent.GetPmmAgent().AgentId

	if pmmAgentVersion != "" {
		row, err := models.FindAgentByID(as.db.Querier, pmmAgentID)
		require.NoError(t, err)
		row.Version = new(pmmAgentVersion)
		require.NoError(t, as.db.Update(row))
	}

	params := &models.AddDBMSServiceParams{
		ServiceName: "test-rta",
		NodeID:      models.PMMServerNodeID,
		Address:     new("127.0.0.1"),
	}
	if serviceType == models.MySQLServiceType {
		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		params.Port = new(uint16(3306))
		ms, err := ss.AddMySQL(ctx, params)
		require.NoError(t, err)
		return pmmAgentID, ms.ServiceId
	}

	params.Port = new(uint16(27017))
	ms, err := ss.AddMongoDB(ctx, params)
	require.NoError(t, err)
	return pmmAgentID, ms.ServiceId
}

// addRTAAgent adds an RTA agent for a service of the given type and returns its ID.
func addRTAAgent(ctx context.Context, as *AgentsService, pmmAgentID, serviceID string, serviceType models.ServiceType, skipConnectionCheck bool) (string, error) {
	if serviceType == models.MySQLServiceType {
		res, err := as.AddRTAMySQLAgent(ctx, &inventoryv1.AddRTAMySQLAgentParams{
			PmmAgentId:          pmmAgentID,
			ServiceId:           serviceID,
			Username:            "username",
			SkipConnectionCheck: skipConnectionCheck,
		})

		return res.GetRtaMysqlAgent().GetAgentId(), err
	}

	res, err := as.AddRTAMongoDBAgent(ctx, &inventoryv1.AddRTAMongoDBAgentParams{
		PmmAgentId:          pmmAgentID,
		ServiceId:           serviceID,
		Username:            "username",
		SkipConnectionCheck: skipConnectionCheck,
	})

	return res.GetRtaMongodbAgent().GetAgentId(), err
}

func TestAddRTAAgentPMMAgentVersion(t *testing.T) {
	for _, tc := range []struct {
		name            string
		serviceType     models.ServiceType
		pmmAgentVersion string
		wantErr         string
	}{
		{name: "MySQL on 3.9.1 is refused", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.9.1", wantErr: "3.12.0"},
		{name: "MySQL on 3.8.0 is refused", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.8.0", wantErr: "3.12.0"},
		{name: "MySQL on 3.10.1 is refused", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.10.1", wantErr: "3.12.0"},
		{name: "MySQL on 3.11.0 is refused", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.11.0", wantErr: "3.12.0"},
		{name: "MySQL on 3.12.0-rc is accepted", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.12.0-rc"},
		{name: "MySQL on 3.12.0 is accepted", serviceType: models.MySQLServiceType, pmmAgentVersion: "3.12.0"},
		{name: "MySQL on not yet connected pmm-agent is accepted", serviceType: models.MySQLServiceType},
		{name: "MongoDB on 3.6.0 is refused", serviceType: models.MongoDBServiceType, pmmAgentVersion: "3.6.0", wantErr: "3.7.0"},
		{name: "MongoDB on 3.8.0 is accepted", serviceType: models.MongoDBServiceType, pmmAgentVersion: "3.8.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss, as, _, teardown, ctx, _ := setup(t)
			t.Cleanup(func() { teardown(t) })

			pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, tc.pmmAgentVersion, tc.serviceType)

			_, err := addRTAAgent(ctx, as, pmmAgentID, serviceID, tc.serviceType, true)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}

			tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, fmt.Sprintf(
				"Service test-rta (id %s) has pmm-agent with version %s not supporting Real-Time Analytics; pmm-agent %s or later is required.",
				serviceID, tc.pmmAgentVersion, tc.wantErr,
			)), err)

			agents, err := models.FindAgents(as.db.Querier, models.AgentFilters{ServiceID: serviceID})
			require.NoError(t, err)
			assert.Empty(t, agents)
		})
	}
}

func TestAddSecondRTAAgent(t *testing.T) {
	alreadyExists := func(serviceID, agentID string) *status.Status {
		return status.Newf(codes.AlreadyExists,
			"Service test-rta (id %s) already has Real-Time Analytics agent %s. Change or enable it instead of adding another.", serviceID, agentID)
	}

	for _, tc := range []struct {
		name        string
		serviceType models.ServiceType
		agentType   models.AgentType
		disabled    bool
	}{
		{name: "MySQL, first agent enabled", serviceType: models.MySQLServiceType, agentType: models.RTAMySQLAgentType},
		{name: "MySQL, first agent disabled", serviceType: models.MySQLServiceType, agentType: models.RTAMySQLAgentType, disabled: true},
		{name: "MongoDB, first agent enabled", serviceType: models.MongoDBServiceType, agentType: models.RTAMongoDBAgentType},
		{name: "MongoDB, first agent disabled", serviceType: models.MongoDBServiceType, agentType: models.RTAMongoDBAgentType, disabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss, as, _, teardown, ctx, _ := setup(t)
			t.Cleanup(func() { teardown(t) })

			pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, "3.12.0", tc.serviceType)
			firstID, err := addRTAAgent(ctx, as, pmmAgentID, serviceID, tc.serviceType, true)
			require.NoError(t, err)

			if tc.disabled {
				row, err := models.FindAgentByID(as.db.Querier, firstID)
				require.NoError(t, err)
				row.Disabled = true
				require.NoError(t, as.db.Update(row))
			}

			_, err = addRTAAgent(ctx, as, pmmAgentID, serviceID, tc.serviceType, true)
			tests.AssertGRPCError(t, alreadyExists(serviceID, firstID), err)

			agents, err := models.FindAgents(as.db.Querier, models.AgentFilters{ServiceID: serviceID})
			require.NoError(t, err)
			require.Len(t, agents, 1)
			assert.Equal(t, firstID, agents[0].AgentID)
			assert.Equal(t, tc.disabled, agents[0].Disabled)

			require.NoError(t, as.Remove(ctx, firstID, false))

			secondID, err := addRTAAgent(ctx, as, pmmAgentID, serviceID, tc.serviceType, true)
			require.NoError(t, err)
			assert.NotEqual(t, firstID, secondID)
		})
	}

	t.Run("two adds at the same time", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, "3.12.0", models.MySQLServiceType)

		// The slow check keeps the transaction of the first add open while the second add runs.
		as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).After(300 * time.Millisecond).Return(nil).Once()
		as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name())).Return(nil).Once()

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Go(func() {
				_, errs[i] = addRTAAgent(ctx, as, pmmAgentID, serviceID, models.MySQLServiceType, false)
			})
		}
		wg.Wait()

		agents, err := models.FindAgents(as.db.Querier, models.AgentFilters{ServiceID: serviceID})
		require.NoError(t, err)
		require.Len(t, agents, 1)

		refused := slices.DeleteFunc(errs, func(err error) bool { return err == nil })
		require.Len(t, refused, 1)
		tests.AssertGRPCError(t, alreadyExists(serviceID, agents[0].AgentID), refused[0])
	})
}

func TestEnableRTAAgent(t *testing.T) {
	enableMySQL := func(ctx context.Context, as *AgentsService, agentID string) error {
		_, err := as.ChangeRTAMySQLAgent(ctx, agentID, &inventoryv1.ChangeRTAMySQLAgentParams{
			Enable:   new(true),
			LogLevel: new(inventoryv1.LogLevel_LOG_LEVEL_DEBUG),
		})

		return err
	}
	enableMongoDB := func(ctx context.Context, as *AgentsService, agentID string) error {
		_, err := as.ChangeRTAMongoDBAgent(ctx, agentID, &inventoryv1.ChangeRTAMongoDBAgentParams{
			Enable:   new(true),
			LogLevel: new(inventoryv1.LogLevel_LOG_LEVEL_DEBUG),
		})

		return err
	}
	enableMySQLdExporter := func(ctx context.Context, as *AgentsService, agentID string) error {
		_, err := as.ChangeMySQLdExporter(ctx, agentID, &inventoryv1.ChangeMySQLdExporterParams{
			Enable:   new(true),
			LogLevel: new(inventoryv1.LogLevel_LOG_LEVEL_DEBUG),
		})

		return err
	}

	// Inserts the agents without the checks of models.CreateAgent, which refuses a second RTA agent for a service.
	insertAgents := func(t *testing.T, as *AgentsService, pmmAgentID, serviceID string, agentType models.AgentType, disabled, otherDisabled bool) {
		t.Helper()

		for _, agent := range []*models.Agent{{AgentID: "agent", Disabled: disabled}, {AgentID: "other", Disabled: otherDisabled}} {
			agent.AgentType = agentType
			agent.PMMAgentID = &pmmAgentID
			agent.ServiceID = &serviceID
			require.NoError(t, as.db.Insert(agent))
		}
	}

	refused := func(serviceID string) *status.Status {
		return status.Newf(codes.FailedPrecondition,
			"Service %s already has enabled Real-Time Analytics agent other. Disable or remove it before enabling agent agent.", serviceID)
	}

	for _, tc := range []struct {
		name          string
		serviceType   models.ServiceType
		agentType     models.AgentType
		enable        func(ctx context.Context, as *AgentsService, agentID string) error
		disabled      bool
		otherDisabled bool
		wantRefused   bool
	}{
		{
			name:        "MySQL, another one is enabled",
			serviceType: models.MySQLServiceType, agentType: models.RTAMySQLAgentType, enable: enableMySQL,
			disabled: true, wantRefused: true,
		},
		{
			name:        "MySQL, no other is enabled",
			serviceType: models.MySQLServiceType, agentType: models.RTAMySQLAgentType, enable: enableMySQL,
			disabled: true, otherDisabled: true,
		},
		{
			name:        "MySQL, both are enabled already",
			serviceType: models.MySQLServiceType, agentType: models.RTAMySQLAgentType, enable: enableMySQL,
		},
		{
			name:        "MongoDB, another one is enabled",
			serviceType: models.MongoDBServiceType, agentType: models.RTAMongoDBAgentType, enable: enableMongoDB,
			disabled: true, wantRefused: true,
		},
		{
			name:        "MongoDB, no other is enabled",
			serviceType: models.MongoDBServiceType, agentType: models.RTAMongoDBAgentType, enable: enableMongoDB,
			disabled: true, otherDisabled: true,
		},
		{
			name:        "MongoDB, both are enabled already",
			serviceType: models.MongoDBServiceType, agentType: models.RTAMongoDBAgentType, enable: enableMongoDB,
		},
		{
			name:        "two agents of another type",
			serviceType: models.MySQLServiceType, agentType: models.MySQLdExporterType, enable: enableMySQLdExporter,
			disabled: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss, as, _, teardown, ctx, _ := setup(t)
			t.Cleanup(func() { teardown(t) })

			pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, "3.12.0", tc.serviceType)
			insertAgents(t, as, pmmAgentID, serviceID, tc.agentType, tc.disabled, tc.otherDisabled)

			err := tc.enable(ctx, as, "agent")

			agent, findErr := models.FindAgentByID(as.db.Querier, "agent")
			require.NoError(t, findErr)

			if tc.wantRefused {
				tests.AssertGRPCError(t, refused(serviceID), err)
				assert.True(t, agent.Disabled)
				assert.Nil(t, agent.LogLevel)

				return
			}

			require.NoError(t, err)
			assert.False(t, agent.Disabled)
			assert.Equal(t, new("debug"), agent.LogLevel)
		})
	}

	t.Run("waits for a session that starts", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, "3.12.0", models.MySQLServiceType)
		insertAgents(t, as, pmmAgentID, serviceID, models.RTAMySQLAgentType, true, true)

		var (
			wg        sync.WaitGroup
			enableErr error
		)
		err := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			err := models.LockRTASessions(tx.Querier, serviceID)
			if err != nil {
				return err
			}

			wg.Go(func() { enableErr = enableMySQL(ctx, as, "agent") })
			// Long enough for a change that takes no lock to read the agents before this transaction commits.
			time.Sleep(300 * time.Millisecond)

			other, err := models.FindAgentByID(tx.Querier, "other")
			if err != nil {
				return err
			}
			other.Disabled = false

			return tx.Update(other)
		})
		require.NoError(t, err)
		wg.Wait()

		tests.AssertGRPCError(t, refused(serviceID), enableErr)
	})

	t.Run("a log level change does not undo a session start", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		pmmAgentID, serviceID := addPMMAgentAndRTAService(ctx, t, ss, as, "3.12.0", models.MySQLServiceType)
		insertAgents(t, as, pmmAgentID, serviceID, models.RTAMySQLAgentType, false, false)

		var (
			wg        sync.WaitGroup
			changeErr error
		)
		err := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			err := models.LockRTASessions(tx.Querier, serviceID)
			if err != nil {
				return err
			}

			agent, err := models.FindAgentByID(tx.Querier, "agent")
			if err != nil {
				return err
			}
			agent.Disabled = true
			err = tx.Update(agent)
			if err != nil {
				return err
			}

			wg.Go(func() {
				_, changeErr = as.ChangeRTAMySQLAgent(ctx, "agent", &inventoryv1.ChangeRTAMySQLAgentParams{
					LogLevel: new(inventoryv1.LogLevel_LOG_LEVEL_DEBUG),
				})
			})
			// Long enough for a change that takes no lock to read the agent before this transaction commits.
			time.Sleep(300 * time.Millisecond)

			return nil
		})
		require.NoError(t, err)
		wg.Wait()
		require.NoError(t, changeErr)

		agent, err := models.FindAgentByID(as.db.Querier, "agent")
		require.NoError(t, err)
		assert.True(t, agent.Disabled)
		assert.Equal(t, new("debug"), agent.LogLevel)
	})
}

func TestChangeMongoDBExporterEnvironmentVariableNames(t *testing.T) {
	// Adds a pmm-agent, a MongoDB service and a mongodb_exporter with the given environment
	// variable names, and returns the exporter's agent ID.
	addMongoDBExporter := func(t *testing.T, ss *ServicesService, as *AgentsService, ctx context.Context, envVarNames []string) string {
		t.Helper()

		as.r.(*mockAgentsRegistry).On("IsConnected", mock.Anything).Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, mock.Anything)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo-env-vars",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		agent, err := as.AddMongoDBExporter(ctx, &inventoryv1.AddMongoDBExporterParams{
			PmmAgentId:               pmmAgent.GetPmmAgent().AgentId,
			ServiceId:                ms.ServiceId,
			Username:                 "username",
			EnvironmentVariableNames: envVarNames,
			SkipConnectionCheck:      true,
		})
		require.NoError(t, err)
		assert.Equal(t, envVarNames, agent.GetMongodbExporter().EnvironmentVariableNames)

		return agent.GetMongodbExporter().AgentId
	}

	t.Run("Set", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, nil)

		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"KRB5_KTNAME", "KRB5_CONFIG"}},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"KRB5_KTNAME", "KRB5_CONFIG"}, resp.GetMongodbExporter().EnvironmentVariableNames)

		agent, err := as.Get(ctx, agentID)
		require.NoError(t, err)
		assert.Equal(t, []string{"KRB5_KTNAME", "KRB5_CONFIG"}, agent.(*inventoryv1.MongoDBExporter).EnvironmentVariableNames)
	})

	t.Run("Replace", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, []string{"KRB5_KTNAME"})

		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"KRB5_CONFIG"}},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"KRB5_CONFIG"}, resp.GetMongodbExporter().EnvironmentVariableNames)
	})

	t.Run("RemoveWithEmptyArray", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, []string{"KRB5_KTNAME"})

		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{},
		})
		require.NoError(t, err)
		assert.Empty(t, resp.GetMongodbExporter().EnvironmentVariableNames)
	})

	t.Run("KeepWhenNotSet", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, []string{"KRB5_KTNAME"})

		// Another parameter is changed, environment variable names must be left untouched.
		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			Enable: new(false),
		})
		require.NoError(t, err)
		assert.True(t, resp.GetMongodbExporter().Disabled)
		assert.Equal(t, []string{"KRB5_KTNAME"}, resp.GetMongodbExporter().EnvironmentVariableNames)
	})

	t.Run("RejectsReservedNameRegardlessOfCaseOrPadding", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", mock.Anything).Return(true)

		// AddMongoDBExporter below fails validation before it ever calls RequestStateUpdate, so
		// unlike the subtests above, no expectation is set up for it here.
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo-env-vars-reserved",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		// Padded and mixed-case: a caller bypassing pmm-admin's own trimming must still be rejected.
		_, err = as.AddMongoDBExporter(ctx, &inventoryv1.AddMongoDBExporterParams{
			PmmAgentId:               pmmAgent.GetPmmAgent().AgentId,
			ServiceId:                ms.ServiceId,
			Username:                 "username",
			EnvironmentVariableNames: []string{" mongodb_uri "},
			SkipConnectionCheck:      true,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("RejectsMalformedNameWithInvalidArgument", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", mock.Anything).Return(true)

		// AddMongoDBExporter below fails validation before it ever calls RequestStateUpdate, so
		// unlike the subtests above, no expectation is set up for it here.
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ms, err := ss.AddMongoDB(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mongo-env-vars-malformed",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(27017)),
		})
		require.NoError(t, err)

		// Not reserved, but syntactically invalid: this fails inside models.CreateAgent, several
		// layers below the reserved-name check, and must still surface as InvalidArgument rather
		// than the codes.Unknown a plain, unwrapped error would produce.
		_, err = as.AddMongoDBExporter(ctx, &inventoryv1.AddMongoDBExporterParams{
			PmmAgentId:               pmmAgent.GetPmmAgent().AgentId,
			ServiceId:                ms.ServiceId,
			Username:                 "username",
			EnvironmentVariableNames: []string{"KRB5-KTNAME"},
			SkipConnectionCheck:      true,
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("RetainsAGrandfatheredReservedNameOnReplace", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, []string{"KRB5_KTNAME"})

		// Simulate an exporter that stored the reserved name before this check existed: the
		// mongodb-specific reserved-name check lives above models.CreateAgent/ChangeAgent, so it
		// cannot be exercised through SetEnvironmentVariableNames directly.
		agent, err := models.FindAgentByID(as.db.Querier, agentID)
		require.NoError(t, err)
		require.NoError(t, agent.SetEnvironmentVariableNames([]string{"MONGODB_URI"}))
		require.NoError(t, models.UpdateAgent(as.db.Querier, agent))

		// Resending the grandfathered name alongside a new, valid one must not fail: the caller
		// only intended to add KRB5_CONFIG, and this field is full-replace.
		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"MONGODB_URI", "KRB5_CONFIG"}},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"MONGODB_URI", "KRB5_CONFIG"}, resp.GetMongodbExporter().EnvironmentVariableNames)
	})

	t.Run("GrandfatheringIsCaseSensitive", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, []string{"KRB5_KTNAME"})

		// A lowercase "mongodb_uri" is a different OS environment variable from the reserved
		// "MONGODB_URI"; simulate an exporter that stored it before this check existed.
		agent, err := models.FindAgentByID(as.db.Querier, agentID)
		require.NoError(t, err)
		require.NoError(t, agent.SetEnvironmentVariableNames([]string{"mongodb_uri"}))
		require.NoError(t, models.UpdateAgent(as.db.Querier, agent))

		// Resending the exact stored name must still succeed: it is grandfathered.
		resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"mongodb_uri"}},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"mongodb_uri"}, resp.GetMongodbExporter().EnvironmentVariableNames)

		// Switching case to the actual reserved name must not be let through by grandfathering:
		// it is a genuinely different, newly-selected name, not the one already stored.
		_, err = as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"MONGODB_URI"}},
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("ConcurrentClearInvalidatesAnInFlightGrandfatheredReplace", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMongoDBExporter(t, ss, as, ctx, nil)

		// Simulate an exporter that stored the reserved name before this check existed.
		agent, err := models.FindAgentByID(as.db.Querier, agentID)
		require.NoError(t, err)
		require.NoError(t, agent.SetEnvironmentVariableNames([]string{"MONGODB_URI"}))
		require.NoError(t, models.UpdateAgent(as.db.Querier, agent))

		// Hold the agent's row locked on a separate connection, standing in for a concurrent
		// request that is about to clear MONGODB_URI.
		lockTx, err := as.db.Begin()
		require.NoError(t, err)
		t.Cleanup(func() { _ = lockTx.Rollback() })

		locked, err := models.FindAgentByIDForUpdate(lockTx.Querier, agentID)
		require.NoError(t, err)

		// Start a Change that resends the grandfathered MONGODB_URI; it must block on the lock
		// above before it can read the row, not decide from a read taken before the block.
		type result struct {
			resp *inventoryv1.ChangeAgentResponse
			err  error
		}
		done := make(chan result, 1)
		go func() {
			resp, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
				EnvironmentVariableNames: &common.StringArray{Values: []string{"MONGODB_URI"}},
			})
			done <- result{resp, err}
		}()

		// Wait until the Change above is actually blocked waiting for the lock, rather than
		// racing it with a fixed sleep.
		require.Eventually(t, func() bool {
			var waiting int
			err := as.db.Querier.QueryRow(
				"SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'",
			).Scan(&waiting)
			return err == nil && waiting > 0
		}, 5*time.Second, 10*time.Millisecond, "Change never blocked on the locked row")

		// Now clear MONGODB_URI, as the concurrent request holding the lock would, and release it.
		require.NoError(t, locked.SetEnvironmentVariableNames(nil))
		require.NoError(t, models.UpdateAgent(lockTx.Querier, locked))
		require.NoError(t, lockTx.Commit())

		// The blocked Change must see the row as it is after that commit, not as it was when it
		// started: MONGODB_URI is no longer grandfathered, so resending it must now be rejected.
		select {
		case r := <-done:
			require.Error(t, r.err)
			assert.Equal(t, codes.InvalidArgument, status.Code(r.err))
		case <-time.After(5 * time.Second):
			t.Fatal("ChangeMongoDBExporter did not return after the lock was released")
		}
	})

	t.Run("RejectsUngrandfatheredReservedNameOnReplace", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// An exporter that never had MONGODB_URI stored must still be rejected for submitting it
		// on a later Change: grandfathering only preserves pre-existing state, not new violations.
		agentID := addMongoDBExporter(t, ss, as, ctx, nil)
		_, err := as.ChangeMongoDBExporter(ctx, agentID, &inventoryv1.ChangeMongoDBExporterParams{
			EnvironmentVariableNames: &common.StringArray{Values: []string{"MONGODB_URI"}},
		})
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}

func TestChangeAgentConnectionCheck(t *testing.T) {
	// Adds a pmm-agent, a PostgreSQL service and a postgres_exporter (without connection check)
	// and returns the exporter's agent ID. Expects stateUpdates calls to RequestStateUpdate:
	// one is made here (AddPostgresExporter), plus one per successful change.
	addPostgresExporter := func(t *testing.T, ss *ServicesService, as *AgentsService, ctx context.Context, stateUpdates int) string {
		t.Helper()

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005").Times(stateUpdates)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ps, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-postgres",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)

		exporter, err := as.AddPostgresExporter(ctx, &inventoryv1.AddPostgresExporterParams{
			PmmAgentId:          pmmAgent.GetPmmAgent().AgentId,
			ServiceId:           ps.ServiceId,
			Username:            "username",
			SkipConnectionCheck: true,
		})
		require.NoError(t, err)

		return exporter.GetPostgresExporter().AgentId
	}

	// Adds a pmm-agent, a MySQL service and a mysqld_exporter (without connection check) and returns the exporter's agent ID.
	addMysqldExporter := func(t *testing.T, ss *ServicesService, as *AgentsService, ctx context.Context, stateUpdates int) string {
		t.Helper()

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005").Times(stateUpdates)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		ms, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)

		exporter, err := as.AddMySQLdExporter(ctx, &inventoryv1.AddMySQLdExporterParams{
			PmmAgentId:          pmmAgent.GetPmmAgent().AgentId,
			ServiceId:           ms.ServiceId,
			Username:            "username",
			SkipConnectionCheck: true,
		})
		require.NoError(t, err)

		return exporter.GetMysqldExporter().AgentId
	}

	connectionCheckCall := func(as *AgentsService, ctx context.Context) *mock.Call {
		return as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name()))
	}

	t.Run("CheckRunsOnCredentialChange", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addPostgresExporter(t, ss, as, ctx, 2)

		connectionCheckCall(as, ctx).Return(nil).Once()

		resp, err := as.ChangePostgresExporter(ctx, agentID, &inventoryv1.ChangePostgresExporterParams{
			Username: new("new-username"),
		})
		require.NoError(t, err)
		assert.Equal(t, "new-username", resp.GetPostgresExporter().Username)
	})

	t.Run("RollbackOnFailedCheck", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addPostgresExporter(t, ss, as, ctx, 1)

		checkErr := status.Error(codes.FailedPrecondition, "Connection check failed: FATAL: password authentication failed.")
		connectionCheckCall(as, ctx).Return(checkErr).Once()

		_, err := as.ChangePostgresExporter(ctx, agentID, &inventoryv1.ChangePostgresExporterParams{
			Username: new("wrong-username"),
			Password: new("wrong-password"),
		})
		tests.AssertGRPCError(t, status.Convert(checkErr), err)

		// The change must be rolled back.
		agent, err := as.Get(ctx, agentID)
		require.NoError(t, err)
		assert.Equal(t, "username", agent.(*inventoryv1.PostgresExporter).Username)
	})

	t.Run("NoCheckForUnrelatedChange", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addPostgresExporter(t, ss, as, ctx, 2)

		// No CheckConnectionToService or GetInfoFromService expectations:
		// changing only labels must not trigger a connection check.
		resp, err := as.ChangePostgresExporter(ctx, agentID, &inventoryv1.ChangePostgresExporterParams{
			CustomLabels: &common.StringMap{Values: map[string]string{"environment": "test"}},
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"environment": "test"}, resp.GetPostgresExporter().CustomLabels)
	})

	t.Run("SkipConnectionCheckHonored", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addPostgresExporter(t, ss, as, ctx, 2)

		// No CheckConnectionToService or GetInfoFromService expectations:
		// the explicit skip flag must bypass the check.
		resp, err := as.ChangePostgresExporter(ctx, agentID, &inventoryv1.ChangePostgresExporterParams{
			Username:            new("new-username"),
			Password:            new("new-password"),
			SkipConnectionCheck: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, "new-username", resp.GetPostgresExporter().Username)
	})

	t.Run("MysqldOmittedSkipRunsCheck", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMysqldExporter(t, ss, as, ctx, 2)

		connectionCheckCall(as, ctx).Return(nil).Once()

		// SkipConnectionCheck left nil (omitted) -> GetSkipConnectionCheck() == false -> check runs.
		resp, err := as.ChangeMySQLdExporter(ctx, agentID, &inventoryv1.ChangeMySQLdExporterParams{
			Username: new("new-username"), // AffectsConnection() == true
		})
		require.NoError(t, err)
		assert.Equal(t, "new-username", resp.GetMysqldExporter().Username)
	})

	t.Run("MysqldExplicitFalseSkipRunsCheck", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		agentID := addMysqldExporter(t, ss, as, ctx, 2)

		connectionCheckCall(as, ctx).Return(nil).Once()

		// Explicit false must behave identically to omitted: the check still runs.
		resp, err := as.ChangeMySQLdExporter(ctx, agentID, &inventoryv1.ChangeMySQLdExporterParams{
			Username:            new("new-username"),
			SkipConnectionCheck: new(false),
		})
		require.NoError(t, err)
		assert.Equal(t, "new-username", resp.GetMysqldExporter().Username)
	})
}

// TestAddAgentConnectionCheck locks in the Add-side connection-check behavior that
// executeAgentAdd centralizes: exporters run the check AND fetch service info, while
// QAN agents run only the check. The service-info broker is deliberately left
// unregistered on the QAN path so an unexpected GetInfoFromService call would fail.
func TestAddAgentConnectionCheck(t *testing.T) {
	connectionCheckCall := func(as *AgentsService, ctx context.Context) *mock.Call {
		return as.cc.(*mockConnectionChecker).On("CheckConnectionToService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name()))
	}

	serviceInfoCall := func(as *AgentsService, ctx context.Context) *mock.Call {
		return as.sib.(*mockServiceInfoBroker).On("GetInfoFromService", ctx,
			mock.AnythingOfType(reflect.TypeFor[*reform.TX]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Service]().Name()),
			mock.AnythingOfType(reflect.TypeFor[*models.Agent]().Name()))
	}

	t.Run("QANRunsCheckWithoutServiceInfo", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005").Once()

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ss.vc.(*mockVersionCache).On("RequestSoftwareVersionsUpdate").Once()
		ms, err := ss.AddMySQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-mysql",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)

		// Only the connection check is expected. GetInfoFromService is intentionally not
		// registered, so a call to it would panic as an unexpected mock invocation.
		connectionCheckCall(as, ctx).Return(nil).Once()

		_, err = as.AddQANMySQLPerfSchemaAgent(ctx, &inventoryv1.AddQANMySQLPerfSchemaAgentParams{
			PmmAgentId: pmmAgent.GetPmmAgent().AgentId,
			ServiceId:  ms.ServiceId,
			Username:   "username",
		})
		require.NoError(t, err)

		as.sib.(*mockServiceInfoBroker).AssertNotCalled(t, "GetInfoFromService")
	})

	t.Run("ExporterRunsCheckWithServiceInfo", func(t *testing.T) {
		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005").Once()

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{
			RunsOnNodeId: models.PMMServerNodeID,
		})
		require.NoError(t, err)

		ps, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-postgres",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)

		// Exporters trigger both the connection check and the service-info fetch.
		connectionCheckCall(as, ctx).Return(nil).Once()
		serviceInfoCall(as, ctx).Return(nil).Once()

		_, err = as.AddPostgresExporter(ctx, &inventoryv1.AddPostgresExporterParams{
			PmmAgentId: pmmAgent.GetPmmAgent().AgentId,
			ServiceId:  ps.ServiceId,
			Username:   "username",
		})
		require.NoError(t, err)
	})
}

func TestChangeAgentRTACredentials(t *testing.T) {
	// Adds a PostgreSQL service with a postgres_exporter and an RTA agent with the given credentials,
	// changes the exporter's password and returns the RTA agent afterwards.
	run := func(t *testing.T, rtaUsername, rtaPassword string) *models.Agent {
		t.Helper()

		ss, as, _, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000005").Return(true)
		as.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, "00000000-0000-4000-8000-000000000005").Times(2)

		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{RunsOnNodeId: models.PMMServerNodeID})
		require.NoError(t, err)
		service, err := ss.AddPostgreSQL(ctx, &models.AddDBMSServiceParams{
			ServiceName: "test-postgres",
			NodeID:      models.PMMServerNodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(5432)),
		})
		require.NoError(t, err)
		exporter, err := as.AddPostgresExporter(ctx, &inventoryv1.AddPostgresExporterParams{
			PmmAgentId:          pmmAgent.GetPmmAgent().AgentId,
			ServiceId:           service.ServiceId,
			Username:            "username",
			Password:            "old-password",
			SkipConnectionCheck: true,
		})
		require.NoError(t, err)
		rta, err := models.CreateAgent(as.db.Querier, models.RTAPostgreSQLAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.GetPmmAgent().AgentId,
			ServiceID:  service.ServiceId,
			Username:   rtaUsername,
			Password:   rtaPassword,
			Disabled:   true,
		})
		require.NoError(t, err)

		_, err = as.ChangePostgresExporter(ctx, exporter.GetPostgresExporter().AgentId, &inventoryv1.ChangePostgresExporterParams{
			Password:            new("new-password"),
			SkipConnectionCheck: new(true),
		})
		require.NoError(t, err)

		rta, err = models.FindAgentByID(as.db.Querier, rta.AgentID)
		require.NoError(t, err)

		return rta
	}

	t.Run("CopiedCredentialsFollow", func(t *testing.T) {
		// Starting a session copied the exporter's credentials into the RTA agent.
		rta := run(t, "username", "old-password")
		assert.Equal(t, "new-password", rta.Password.Reveal())
	})

	t.Run("OwnCredentialsStay", func(t *testing.T) {
		// Added with pmm-admin inventory add agent and a user of its own.
		rta := run(t, "rta", "rta-password")
		assert.Equal(t, "rta", rta.Username.Reveal())
		assert.Equal(t, "rta-password", rta.Password.Reveal())
	})
}

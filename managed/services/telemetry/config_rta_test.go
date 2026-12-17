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

package telemetry

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	telemetryv1 "github.com/percona/platform/gen/telemetry/generic"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/realtimeanalytics"
	"github.com/percona/pmm/managed/utils/testdb"
)

type stubRegistry struct{}

func (stubRegistry) IsConnected(string) bool { return true }

type stubUpdater struct{}

func (stubUpdater) RequestStateUpdate(context.Context, string) {}

func rtaItem(t *testing.T, telemetry []Config, id string) Config {
	t.Helper()

	idx := slices.IndexFunc(telemetry, func(c Config) bool { return c.ID == id })
	require.NotEqual(t, -1, idx, "%s datapoint is missing", id)

	return telemetry[idx]
}

func rtaReport(t *testing.T, sqlDB *sql.DB, item Config) []*telemetryv1.GenericReport_Metric {
	t.Helper()

	logger, _ := test.NewNullLogger()
	metrics, err := fetchMetricsFromDB(t.Context(), logger.WithField("test", t.Name()), 5*time.Second, sqlDB, item)
	require.NoError(t, err)

	return removeEmpty(metrics)
}

func rtaValues(metrics []*telemetryv1.GenericReport_Metric, key string) []string {
	var values []string
	for _, m := range metrics {
		if m.Key == key {
			values = append(values, m.Value)
		}
	}

	return values
}

// Not parallel: testdb.Open recreates the database TestRunTelemetryService also uses.
func TestDefaultConfigReportsRTA(t *testing.T) {
	logger, _ := test.NewNullLogger()
	cfg := ServiceConfig{l: logger.WithField("test", t.Name())}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)
	q := db.Querier
	rta := realtimeanalytics.NewService(db, stubRegistry{}, stubUpdater{}, realtimeanalytics.NewStore())

	node, err := models.CreateNode(q, models.GenericNodeType, &models.CreateNodeParams{NodeName: "rta-node", Address: "127.0.0.1"})
	require.NoError(t, err)
	pmmAgent, err := models.CreatePMMAgent(q, node.NodeID, nil)
	require.NoError(t, err)
	pmmAgent.Version = new("3.12.0")
	require.NoError(t, q.Update(pmmAgent))

	addService := func(name string, serviceType models.ServiceType, exporterType models.AgentType, version string, port uint16) *models.Service {
		service, err := models.AddNewService(q, serviceType, &models.AddDBMSServiceParams{
			ServiceName: name,
			NodeID:      node.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(port),
		})
		require.NoError(t, err)
		service.Version = new(version)
		require.NoError(t, q.Update(service))

		_, err = models.CreateAgent(q, exporterType, &models.CreateAgentParams{
			PMMAgentID: pmmAgent.AgentID,
			ServiceID:  service.ServiceID,
			Username:   "user",
			Password:   "password",
		})
		require.NoError(t, err)

		return service
	}
	mysql1 := addService("mysql1", models.MySQLServiceType, models.MySQLdExporterType, "8.4.6-6", 3306)
	mysql2 := addService("mysql2", models.MySQLServiceType, models.MySQLdExporterType, "8.0.43-34", 3307)
	pg1 := addService("pg1", models.PostgreSQLServiceType, models.PostgresExporterType, "17.6", 5432)
	pg2 := addService("pg2", models.PostgreSQLServiceType, models.PostgresExporterType, "14.19", 5433)
	mongo1 := addService("mongo1", models.MongoDBServiceType, models.MongoDBExporterType, "8.0.19-7", 27017)

	counts := func(prefix, total, enabled, disabled string) []*telemetryv1.GenericReport_Metric {
		return []*telemetryv1.GenericReport_Metric{
			{Key: prefix + "_total_count", Value: total},
			{Key: prefix + "_enabled", Value: enabled},
			{Key: prefix + "_disabled", Value: disabled},
		}
	}
	report := func(t *testing.T, ids ...string) []*telemetryv1.GenericReport_Metric {
		t.Helper()

		var metrics []*telemetryv1.GenericReport_Metric
		for _, id := range ids {
			metrics = append(metrics, rtaReport(t, sqlDB, rtaItem(t, telemetry, id))...)
		}

		return metrics
	}
	mongoCounts := []string{"RTAMongoAgentsRegisteredTotalCount", "RTAMongoAgentsEnabled", "RTAMongoAgentsDisabled"}

	t.Run("no sessions", func(t *testing.T) {
		assert.Equal(t, counts("rta_mysql_agents", "0", "0", "0"), report(t, "RTAMySQLAgents"))
		assert.Equal(t, counts("rta_postgresql_agents", "0", "0", "0"), report(t, "RTAPostgreSQLAgents"))
		assert.Equal(t, counts("rta_mongo_agents", "0", "0", "0"), report(t, mongoCounts...))
		assert.Empty(t, report(t, "RTAAgentsEnabledDetail"))
	})

	t.Run("sessions", func(t *testing.T) {
		start := func(service *models.Service) {
			_, err := rta.StartSession(t.Context(), &rtav1.StartSessionRequest{ServiceId: service.ServiceID})
			require.NoError(t, err)
		}
		stop := func(service *models.Service) {
			_, err := rta.StopSession(t.Context(), &rtav1.StopSessionRequest{ServiceId: service.ServiceID})
			require.NoError(t, err)
		}
		rtaAgent := func(service *models.Service) *models.Agent {
			agents, err := models.FindAgents(q, models.AgentFilters{ServiceID: service.ServiceID})
			require.NoError(t, err)
			agents = slices.DeleteFunc(agents, func(a *models.Agent) bool {
				return !slices.Contains(models.GetRTAAgentTypes(), a.AgentType)
			})
			require.Len(t, agents, 1)

			return agents[0]
		}

		start(mysql1)
		start(pg1)
		start(mongo1)
		start(pg2)
		stop(pg2)
		// StartSession on a stopped agent writes created_at in the process time zone, so the
		// second session of mysql2 comes from the inventory API, which keeps created_at.
		start(mysql2)
		stop(mysql2)
		_, err := models.ApplyAgentChange(q, rtaAgent(mysql2), &models.ChangeAgentParams{Enabled: new(true)})
		require.NoError(t, err)

		// A status report moves updated_at, which must not shorten the session age.
		time.Sleep(1100 * time.Millisecond)
		running := rtaAgent(mysql1)
		running.Status = inventoryv1.AgentStatus_AGENT_STATUS_RUNNING.String()
		require.NoError(t, models.UpdateAgent(q, running))
		time.Sleep(1100 * time.Millisecond)

		assert.Equal(t, counts("rta_mysql_agents", "2", "2", "0"), report(t, "RTAMySQLAgents"))
		assert.Equal(t, counts("rta_postgresql_agents", "2", "1", "1"), report(t, "RTAPostgreSQLAgents"))
		assert.Equal(t, counts("rta_mongo_agents", "1", "1", "0"), report(t, mongoCounts...))

		detail := report(t, "RTAAgentsEnabledDetail")
		rowKeys := []string{
			"rta_agent_running_type",
			"rta_agent_running_db_version",
			"rta_agent_session_age_sec",
			"rta_agent_collect_interval",
			"rta_agent_running_status",
		}
		keys := make([]string, 0, len(detail))
		for _, m := range detail {
			keys = append(keys, m.Key)
		}
		assert.Equal(t, slices.Concat(rowKeys, rowKeys, rowKeys, rowKeys), keys)

		assert.Equal(t,
			[]string{"rta-mongodb-agent", "rta-mysql-agent", "rta-mysql-agent", "rta-postgresql-agent"},
			rtaValues(detail, "rta_agent_running_type"))
		assert.Equal(t, []string{"8.0.19-7", "8.4.6-6", "8.0.43-34", "17.6"}, rtaValues(detail, "rta_agent_running_db_version"))
		assert.Equal(t, []string{"2", "2", "2", "2"}, rtaValues(detail, "rta_agent_collect_interval"))
		assert.Equal(t,
			[]string{
				inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN.String(),
				inventoryv1.AgentStatus_AGENT_STATUS_RUNNING.String(),
				inventoryv1.AgentStatus_AGENT_STATUS_DONE.String(),
				inventoryv1.AgentStatus_AGENT_STATUS_UNKNOWN.String(),
			},
			rtaValues(detail, "rta_agent_running_status"))

		ages := rtaValues(detail, "rta_agent_session_age_sec")
		require.Len(t, ages, 4)
		for i, value := range ages {
			age, err := strconv.Atoi(value)
			require.NoError(t, err)
			assert.GreaterOrEqual(t, age, 0, "session %d", i)
			assert.LessOrEqual(t, age, 5, "session %d", i)
		}
		mysql1Age, err := strconv.Atoi(ages[1])
		require.NoError(t, err)
		assert.GreaterOrEqual(t, mysql1Age, 2)
	})

	t.Run("no rta_agent_session_sec", func(t *testing.T) {
		for _, item := range telemetry {
			if !strings.HasPrefix(item.ID, "RTA") {
				continue
			}
			for _, data := range item.Data {
				assert.NotEqual(t, "rta_agent_session_sec", data.MetricName, item.ID)
			}
		}
	})

	t.Run("summaries", func(t *testing.T) {
		for _, id := range []string{"RTAMySQLAgents", "RTAPostgreSQLAgents", "RTAAgentsEnabledDetail"} {
			summary := rtaItem(t, telemetry, id).Summary
			assert.NotEmpty(t, summary, id)
			assert.NotContains(t, summary, "PMM-", id)
		}
	})
}

func TestDefaultConfigRTAVictoriaMetricsItems(t *testing.T) {
	logger, _ := test.NewNullLogger()
	cfg := ServiceConfig{l: logger.WithField("test", t.Name())}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	value := func(metric string) ConfigData { return ConfigData{MetricName: metric, Value: "1"} }
	versions := func(engine, label string) []ConfigData {
		return []ConfigData{
			{MetricName: "rta_" + engine + "_active_24h_db_version", Label: label},
			value("rta_" + engine + "_active_24h_db_version_services"),
		}
	}

	for _, tc := range []struct {
		id        string
		agentType string
		data      []ConfigData
	}{
		{"RTAMongoServicesActive24h", "rta-mongodb-agent", []ConfigData{value("rta_mongo_services_active_24h")}},
		{"RTAMySQLServicesActive24h", "rta-mysql-agent", []ConfigData{value("rta_mysql_services_active_24h")}},
		{"RTAPostgreSQLServicesActive24h", "rta-postgresql-agent", []ConfigData{value("rta_postgresql_services_active_24h")}},
		{"RTAMongoSessionsPeak24h", "rta-mongodb-agent", []ConfigData{value("rta_mongo_sessions_peak_24h")}},
		{"RTAMySQLSessionsPeak24h", "rta-mysql-agent", []ConfigData{value("rta_mysql_sessions_peak_24h")}},
		{"RTAPostgreSQLSessionsPeak24h", "rta-postgresql-agent", []ConfigData{value("rta_postgresql_sessions_peak_24h")}},
		{"RTAMySQLServicesStartFailed24h", "rta-mysql-agent", []ConfigData{value("rta_mysql_services_start_failed_24h")}},
		{"RTAPostgreSQLServicesStartFailed24h", "rta-postgresql-agent", []ConfigData{value("rta_postgresql_services_start_failed_24h")}},
		{"RTAMongoActiveDBVersions24h", "rta-mongodb-agent", versions("mongo", "mongodb")},
		{"RTAMySQLActiveDBVersions24h", "rta-mysql-agent", versions("mysql", "version")},
		{"RTAPostgreSQLActiveDBVersions24h", "rta-postgresql-agent", versions("postgresql", "short_version")},
	} {
		t.Run(tc.id, func(t *testing.T) {
			item := rtaItem(t, telemetry, tc.id)
			assert.Equal(t, string(dsVM), item.Source)
			assert.Equal(t, tc.data, item.Data)
			assert.Contains(t, item.Query, `pmm_managed_inventory_agents{agent_type="`+tc.agentType+`", disabled="0"}`)
			assert.NotEmpty(t, item.Summary)
			assert.NotContains(t, item.Summary, "PMM-")
		})
	}

	for _, item := range telemetry {
		assert.NotContains(t, item.ID, "WaitingOrError")
		assert.NotEqual(t, "RTAMongoServicesStartFailed24h", item.ID)
	}
}

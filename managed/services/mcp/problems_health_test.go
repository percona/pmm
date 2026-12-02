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

package mcp

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	templatesPath = "/v1/alerting/templates"
	pgSettingsKey = "pg_settings_max_connections"
	agentsKey     = "pmm_managed_inventory_agents"
	replicaKey    = "mysql_slave_status_source_server_id"
	datasourceURL = "/graph/api/datasources/name/Metrics"
)

func loadTemplates(t *testing.T) map[string]alertTemplate {
	t.Helper()

	raw, err := os.ReadFile("testdata/problems_templates.json")
	require.NoError(t, err)
	var resp struct {
		Templates []alertTemplate `json:"templates"`
	}
	require.NoError(t, json.Unmarshal(raw, &resp))
	out := map[string]alertTemplate{}
	for _, tpl := range resp.Templates {
		out[tpl.Name] = tpl
	}
	return out
}

func problemsHealthRoutes() map[string]fixture {
	routes := problemsRoutes()
	routes["GET "+templatesPath] = fixture{file: "problems_templates.json"}
	routes["GET "+datasourceURL] = fixture{file: "datasource_metrics.json"}
	routes[vmQuery+" ?"+agentsKey] = fixture{file: "vm_empty.json"}
	routes[vmQuery+" ?"+replicaKey] = fixture{file: "vm_empty.json"}
	routes[vmQuery+" ?"+pgSettingsKey] = fixture{file: "problems_vm_pg_connections.json"}
	routes[serviceListKey] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"service_id":"svc-pg","service_name":"pg-orders-02","service_type":"postgresql","node_id":"pg-node-id","node_name":"pg-node"},
		 "value":[1789387200,"1789387140"]}]}}`)}
	return routes
}

const pgOrdersURL = "https://pmm.example.com/graph/d/postgresql-instance-summary?var-service_name=pg-orders-02"

func TestHealthQuery(t *testing.T) {
	t.Parallel()

	templates := loadTemplates(t)
	require.Len(t, templates, 5)

	t.Run("bool comparison", func(t *testing.T) {
		t.Parallel()

		query, isBool, ok, err := healthQuery(templates["pmm_agent_down"])
		require.NoError(t, err)
		assert.True(t, ok)
		assert.True(t, isBool)
		assert.Equal(t, templates["pmm_agent_down"].Expr, query)
		assert.Contains(t, query, "== bool 0")
	})

	t.Run("plain expression", func(t *testing.T) {
		t.Parallel()

		tpl := templates["pmm_mysql_replication_sql_running"]
		query, isBool, ok, err := healthQuery(tpl)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.False(t, isBool)
		assert.Equal(t, tpl.Expr, query)
	})

	t.Run("one query and a math condition", func(t *testing.T) {
		t.Parallel()

		tpl := templates["pmm_postgresql_too_many_connections"]
		query, isBool, ok, err := healthQuery(tpl)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.False(t, isBool)
		assert.Equal(t, "("+tpl.Queries[0].Expr+") > 80", query)
		assert.Contains(t, query, "pg_stat_activity_count")
	})

	t.Run("two queries are ignored", func(t *testing.T) {
		t.Parallel()

		_, _, ok, err := healthQuery(templates["pmm_clickhouse_down"])
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("a ClickHouse query is ignored", func(t *testing.T) {
		t.Parallel()

		_, _, ok, err := healthQuery(templates["pmm_qan_slow_queries"])
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("a missing parameter is an error", func(t *testing.T) {
		t.Parallel()

		_, _, _, err := healthQuery(alertTemplate{Name: "x", Expr: "up > [[ .missing ]]"})
		require.ErrorContains(t, err, "failed to fill expression placeholders")
	})
}

func TestProblemsHealthFromTemplates(t *testing.T) {
	t.Parallel()

	got, fake := callProblems(t, problemsHealthRoutes())

	assert.Empty(t, got.Skipped)
	assert.Equal(t, []Problem{{
		Severity: "warning",
		Service:  "pg-orders-02",
		Node:     "pg-node",
		What:     "PostgreSQL connections in use (92)",
		Source:   "health",
		URL:      pgOrdersURL,
	}}, problemsFrom(got, "health"))

	reqs := fake.requestsTo(templatesPath)
	require.Len(t, reqs, 1)
	assert.Contains(t, reqs[0].query, "page_size=1000")
}

func TestProblemsHealthBoolOnlyFiringSamples(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes[vmQuery+" ?"+agentsKey] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"node_name":"n1"},"value":[1782379897,"1"]},
		{"metric":{"node_name":"n2"},"value":[1782379897,"0"]}]}}`)}
	got, _ := callProblems(t, routes)

	health := problemsFrom(got, "health")
	var nodes []string
	for _, p := range health {
		if p.What == "PMM agent down" {
			nodes = append(nodes, p.Node)
		}
	}
	assert.Equal(t, []string{"n1"}, nodes)
}

func TestProblemsHealthBaselineZeroIsNotAProblem(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes[vmQuery+" ?"+replicaKey] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"service_name":"mysql-replica-1"},"value":[1782379897,"0"]},
		{"metric":{"service_name":"mysql-replica-2"},"value":[1782379897,"7"]}]}}`)}
	got, _ := callProblems(t, routes)

	var replicas []Problem
	for _, p := range problemsFrom(got, "health") {
		if p.Service == "mysql-replica-1" || p.Service == "mysql-replica-2" {
			replicas = append(replicas, p)
		}
	}
	require.Len(t, replicas, 1)
	assert.Equal(t, "mysql-replica-2", replicas[0].Service)
	assert.Equal(t, "MySQL replication running SQL", replicas[0].What)
}

const thresholdTemplates = `{"templates":[
	{"name":"t_threshold","summary":"Threshold exceeded","severity":"SEVERITY_WARNING",
	 "expr":"threshold_metric > [[ .threshold ]]",
	 "params":[{"name":"threshold","type":"PARAM_TYPE_FLOAT","float":{"default":80}}]},
	{"name":"t_bool","summary":"Bool threshold exceeded","severity":"SEVERITY_WARNING",
	 "expr":"bool_metric > bool [[ .threshold ]]",
	 "params":[{"name":"threshold","type":"PARAM_TYPE_FLOAT","float":{"default":80}}]}]}`

func TestProblemsHealthThresholdTemplateShowsValue(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes["GET "+templatesPath] = fixture{body: []byte(thresholdTemplates)}
	routes[vmQuery+" ?threshold_metric"] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"service_name":"svc-a"},"value":[1782379897,"90"]}]}}`)}
	routes[vmQuery+" ?bool_metric"] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"service_name":"svc-b"},"value":[1782379897,"1"]},
		{"metric":{"service_name":"svc-c"},"value":[1782379897,"0"]}]}}`)}
	got, _ := callProblems(t, routes)

	assert.Equal(t, []Problem{
		{Severity: "warning", Service: "svc-a", What: "Threshold exceeded (90)", Source: "health"},
		{Severity: "warning", Service: "svc-b", What: "Bool threshold exceeded", Source: "health"},
	}, problemsFrom(got, "health"))
}

const multiSampleTemplates = `{"templates":[
	{"name":"t_rows","summary":"Many tables","severity":"SEVERITY_WARNING","expr":"rows_metric"},
	{"name":"t_threshold","summary":"Threshold exceeded","severity":"SEVERITY_WARNING",
	 "expr":"threshold_metric > [[ .threshold ]]",
	 "params":[{"name":"threshold","type":"PARAM_TYPE_FLOAT","float":{"default":80}}]}]}`

func multiSampleRoutes(rows, threshold string) map[string]fixture {
	routes := problemsHealthRoutes()
	routes["GET "+templatesPath] = fixture{body: []byte(multiSampleTemplates)}
	routes[vmQuery+" ?rows_metric"] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[` + rows + `]}}`)}
	routes[vmQuery+" ?threshold_metric"] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[` + threshold + `]}}`)}
	return routes
}

func TestProblemsHealthOneRowPerServiceAndNode(t *testing.T) {
	t.Parallel()

	rows := `{"metric":{"service_name":"pg-a","node_name":"n1","relname":"t1"},"value":[1782379897,"1"]},
		{"metric":{"service_name":"pg-a","node_name":"n1","relname":"t2"},"value":[1782379897,"1"]},
		{"metric":{"service_name":"pg-a","node_name":"n1","relname":"t3"},"value":[1782379897,"1"]},
		{"metric":{"service_name":"pg-a","node_name":"n1","relname":"t4"},"value":[1782379897,"1"]},
		{"metric":{"service_name":"pg-b","node_name":"n1","relname":"t1"},"value":[1782379897,"1"]}`
	got, _ := callProblems(t, multiSampleRoutes(rows, ""))

	assert.Equal(t, []Problem{
		{Severity: "warning", Service: "pg-a", Node: "n1", What: "Many tables", Source: "health"},
		{Severity: "warning", Service: "pg-b", Node: "n1", What: "Many tables", Source: "health"},
	}, problemsFrom(got, "health"))
}

func TestProblemsHealthValueOnlyForASingleSample(t *testing.T) {
	t.Parallel()

	threshold := `{"metric":{"service_name":"svc-a","relname":"t1"},"value":[1782379897,"90"]},
		{"metric":{"service_name":"svc-a","relname":"t2"},"value":[1782379897,"95"]},
		{"metric":{"service_name":"svc-b","relname":"t1"},"value":[1782379897,"91"]}`
	got, _ := callProblems(t, multiSampleRoutes("", threshold))

	assert.Equal(t, []Problem{
		{Severity: "warning", Service: "svc-a", What: "Threshold exceeded", Source: "health"},
		{Severity: "warning", Service: "svc-b", What: "Threshold exceeded (91)", Source: "health"},
	}, problemsFrom(got, "health"))
}

func TestProblemsHealthDedupWithAlert(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes["GET "+rulesPath] = fixture{body: []byte(`{"status":"success","data":{"groups":[{"name":"PG","file":"Alerts","folderUid":"alerts","rules":[
		{"state":"firing","name":"PostgreSQL too many connections","folderUid":"alerts","uid":"pg-conn","alerts":[
			{"labels":{"alertname":"PostgreSQL too many connections","node_name":"pg-node","service_name":"pg-orders-02","severity":"warning","template_name":"pmm_postgresql_too_many_connections"},
			 "annotations":{"summary":"PG connections"},"state":"Alerting","activeAt":"2026-09-14T11:00:00Z"}]}]}]}}`)}
	got, _ := callProblems(t, routes)

	assert.Empty(t, problemsFrom(got, "health"))
	alerts := problemsFrom(got, "alert")
	require.Len(t, alerts, 1)
	assert.Equal(t, "PG connections", alerts[0].What)
}

func TestProblemsHealthQueryErrorSkipsTemplate(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes[vmQuery+" ?"+pgSettingsKey] = fixture{status: http.StatusUnprocessableEntity, body: []byte("cannot parse query\n")}
	routes[vmQuery+" ?"+agentsKey] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"node_name":"n1"},"value":[1782379897,"1"]}]}}`)}
	got, _ := callProblems(t, routes)

	assert.Empty(t, got.Skipped)
	health := problemsFrom(got, "health")
	require.Len(t, health, 1)
	assert.Equal(t, "n1", health[0].Node)
}

func TestProblemsHealthTemplatesFailureSkipsHealth(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes["GET "+templatesPath] = fixture{file: "error_500.json", status: http.StatusInternalServerError}
	got, _ := callProblems(t, routes)

	assert.Equal(t, []string{"health"}, got.Skipped)
	assert.Empty(t, problemsFrom(got, "health"))
	assert.NotEmpty(t, problemsFrom(got, "alert"))
}

func TestProblemsHealthLooksUpDatasourceOnce(t *testing.T) {
	t.Parallel()

	_, fake := callProblems(t, problemsHealthRoutes())

	assert.Len(t, fake.requestsTo(datasourceURL), 1)
	assert.Len(t, fake.requestsTo(vmAPI+"query"), 4)
	assert.Equal(t, 1, listQueries(fake))
}

func TestProblemsHealthLinks(t *testing.T) {
	t.Parallel()

	replicas := `{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"service_name":"mysql-prod-01","service_type":"mysql","node_name":"n1"},"value":[1782379897,"1"]},
		{"metric":{},"value":[1782379897,"1"]}]}}`
	agents := `{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"node_name":"n1"},"value":[1782379897,"1"]}]}}`
	linkOf := func(got ProblemsResult) map[string]string {
		out := map[string]string{}
		for _, p := range problemsFrom(got, "health") {
			out[p.Service+"@"+p.Node] = p.URL
		}
		return out
	}

	t.Run("from the labels or the service list", func(t *testing.T) {
		t.Parallel()

		routes := problemsHealthRoutes()
		routes[vmQuery+" ?"+replicaKey] = fixture{body: []byte(replicas)}
		routes[vmQuery+" ?"+agentsKey] = fixture{body: []byte(agents)}
		got, fake := callProblems(t, routes)

		assert.Equal(t, map[string]string{
			"mysql-prod-01@n1":     "https://pmm.example.com/graph/d/mysql-instance-summary?var-service_name=mysql-prod-01",
			"pg-orders-02@pg-node": pgOrdersURL,
			"@n1":                  "",
			"@":                    "",
		}, linkOf(got))
		assert.Equal(t, 1, listQueries(fake))
	})

	t.Run("no service list when the labels name the type", func(t *testing.T) {
		t.Parallel()

		routes := problemsHealthRoutes()
		routes[vmQuery+" ?"+pgSettingsKey] = fixture{file: "vm_empty.json"}
		routes[vmQuery+" ?"+replicaKey] = fixture{body: []byte(replicas)}
		got, fake := callProblems(t, routes)

		assert.Equal(t, map[string]string{
			"mysql-prod-01@n1": "https://pmm.example.com/graph/d/mysql-instance-summary?var-service_name=mysql-prod-01",
			"@":                "",
		}, linkOf(got))
		assert.Zero(t, listQueries(fake))
	})
}

func TestProblemsHealthDatasourceFailureSkipsHealth(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes["GET "+datasourceURL] = fixture{file: "error_500.json", status: http.StatusInternalServerError}
	got, fake := callProblems(t, routes)

	assert.Equal(t, []string{"health"}, got.Skipped)
	assert.Empty(t, fake.requestsTo(vmAPI+"query"))
}

func TestProblemsHealthEveryQueryFailingSkipsHealth(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	for _, key := range []string{pgSettingsKey, agentsKey, replicaKey} {
		routes[vmQuery+" ?"+key] = fixture{status: http.StatusUnprocessableEntity, body: []byte("cannot parse query\n")}
	}
	got, _ := callProblems(t, routes)

	assert.Equal(t, []string{"health"}, got.Skipped)
	assert.Empty(t, problemsFrom(got, "health"))
}

func TestProblemsHealthDedupKeepsOtherNode(t *testing.T) {
	t.Parallel()

	routes := problemsHealthRoutes()
	routes["GET "+rulesPath] = fixture{body: []byte(`{"status":"success","data":{"groups":[{"name":"PG","file":"Alerts","folderUid":"alerts","rules":[
		{"state":"firing","name":"PostgreSQL too many connections","folderUid":"alerts","uid":"pg-conn","alerts":[
			{"labels":{"alertname":"PostgreSQL too many connections","node_name":"other-node","service_name":"pg-orders-02","severity":"warning","template_name":"pmm_postgresql_too_many_connections"},
			 "annotations":{"summary":"PG connections"},"state":"Alerting","activeAt":"2026-09-14T11:00:00Z"}]}]}]}}`)}
	got, _ := callProblems(t, routes)

	health := problemsFrom(got, "health")
	require.Len(t, health, 1)
	assert.Equal(t, "pg-node", health[0].Node)
	assert.Len(t, problemsFrom(got, "alert"), 1)
}

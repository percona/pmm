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
	"slices"
	"strings"
	"testing"
	"time"

	telemetryv1 "github.com/percona/platform/gen/telemetry/generic"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"
	"gopkg.in/yaml.v3"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/envvars"
	"github.com/percona/pmm/managed/utils/interceptors"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestServiceConfigUnmarshal(t *testing.T) {
	input := `
enabled: true
saas_hostname: "check.localhost"
datasources:
  VM:
    enabled: true
    timeout: 2s
    address: http://localhost:80/victoriametrics/
  QANDB_SELECT:
    enabled: true
    timeout: 2s
  PMMDB_SELECT:
    enabled: true
    timeout: 2s
    use_separate_credentials: true
    separate_credentials:
      username: pmm-managed
      password: pmm-managed
  GRAFANADB_SELECT:
    enabled: true
    timeout: 2s
    use_separate_credentials: true
    separate_credentials:
      username: grafana
      password: grafana
  ENV_VARS:
    enabled: true
reporting:
  send: true
  send_on_start: true
  interval: 10s
  retry_backoff: 1s
  retry_count: 2
  send_timeout: 10s
`
	var actual ServiceConfig
	err := yaml.Unmarshal([]byte(input), &actual)
	require.NoError(t, err)
	expected := ServiceConfig{
		Enabled:      true,
		SaasHostname: "check.localhost",
		Reporting: ReportingConfig{
			Send:         true,
			SendOnStart:  true,
			Interval:     time.Second * 10,
			RetryBackoff: time.Second * 1,
			RetryCount:   2,
			SendTimeout:  time.Second * 10,
		},
		DataSources: DataSources{
			VM: &DSConfigVM{
				Enabled: true,
				Timeout: time.Second * 2,
				Address: "http://localhost:80/victoriametrics/",
			},
			QanDBSelect: &DSConfigQAN{
				Enabled: true,
				Timeout: time.Second * 2,
			},
			PmmDBSelect: &DSConfigPMMDB{
				Enabled:                true,
				Timeout:                time.Second * 2,
				UseSeparateCredentials: true,
				SeparateCredentials: struct {
					Username string `yaml:"username"`
					Password string `yaml:"password"`
				}{
					Username: "pmm-managed",
					Password: "pmm-managed",
				},
			},
			GrafanaDBSelect: &DSConfigGrafanaDB{
				Enabled:                true,
				Timeout:                time.Second * 2,
				UseSeparateCredentials: true,
				SeparateCredentials: struct {
					Username string `yaml:"username"`
					Password string `yaml:"password"`
				}{
					Username: "grafana",
					Password: "grafana",
				},
			},
			EnvVars: &DSConfigEnvVars{
				Enabled: true,
			},
		},
	}
	assert.Equal(t, expected, actual)
	logger, _ := test.NewNullLogger()
	err = actual.Init(logger.WithField("test", t.Name()))
	require.NoError(t, err)
}

func TestInitDisableStartDelay(t *testing.T) {
	for _, tc := range []struct {
		value       string
		sendOnStart bool
	}{
		{value: "1", sendOnStart: true},
		{value: "false", sendOnStart: false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv(envDisableStartDelay, tc.value)

			logger, _ := test.NewNullLogger()
			cfg := ServiceConfig{
				SaasHostname: "check.localhost",
				Reporting:    ReportingConfig{SendOnStart: !tc.sendOnStart},
			}
			require.NoError(t, cfg.Init(logger.WithField("test", t.Name())))
			assert.Equal(t, tc.sendOnStart, cfg.Reporting.SendOnStart)
		})
	}
}

// Only the Helm charts set PMM_INSTALL_METHOD, and kubelet sets KUBERNETES_SERVICE_HOST in every
// Pod, so this pair of presence flags is what separates a Kubernetes deployment from a Docker one.
func TestDefaultConfigReportsKubernetesDeployment(t *testing.T) {
	logger, _ := test.NewNullLogger()
	logEntry := logger.WithField("test", t.Name())
	cfg := ServiceConfig{l: logEntry}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	byID := make(map[string]Config, len(telemetry))
	for _, each := range telemetry {
		byID[each.ID] = each
	}

	helm, ok := byID["PMMServerInstalledWithHelm"]
	require.True(t, ok, "PMMServerInstalledWithHelm datapoint is missing")
	assert.Equal(t, string(dsEnvVars), helm.Source)
	assert.Equal(t, []ConfigData{{MetricName: "pmm_server_installed_with_helm", Column: "PMM_INSTALL_METHOD"}}, helm.Data)
	require.NotNil(t, helm.Transform)
	assert.Equal(t, StripValuesTransform, helm.Transform.Type, "the annotation value must not be reported")

	inKubernetes, ok := byID["PMMServerInKubernetes"]
	require.True(t, ok, "PMMServerInKubernetes datapoint is missing")
	assert.Equal(t, string(dsEnvVars), inKubernetes.Source)
	assert.Equal(t, []ConfigData{{MetricName: "pmm_server_in_kubernetes", Column: "KUBERNETES_SERVICE_HOST"}}, inKubernetes.Data)
	require.NotNil(t, inKubernetes.Transform)
	assert.Equal(t, StripValuesTransform, inKubernetes.Transform.Type, "the cluster address must not be reported")

	dataSource := NewDataSourceEnvVars(DSConfigEnvVars{Enabled: true}, logEntry)

	// report yields what a datapoint contributes to the telemetry report from the current
	// environment, transformed the way prepareReport transforms it.
	report := func(t *testing.T, config Config) []*telemetryv1.GenericReport_Metric {
		t.Helper()

		metrics, err := dataSource.FetchMetrics(t.Context(), config)
		require.NoError(t, err)
		metrics, err = transformExportValues(&config, metrics)
		require.NoError(t, err)

		return metrics
	}

	// t.Setenv cannot unset a variable, but the datasource skips unset and empty values alike.
	t.Run("Helm on Kubernetes without HA", func(t *testing.T) {
		t.Setenv("PMM_INSTALL_METHOD", "Helm")
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.96.0.1")
		t.Setenv("PMM_HA_ENABLE", "")

		assert.Equal(t, []*telemetryv1.GenericReport_Metric{{Key: "pmm_server_installed_with_helm", Value: "1"}}, report(t, helm))
		assert.Equal(t, []*telemetryv1.GenericReport_Metric{{Key: "pmm_server_in_kubernetes", Value: "1"}}, report(t, inKubernetes))

		// The Kubernetes signal must stand on its own, without implying the HA feature.
		haEnabled, ok := byID["PMMServerHAEnabled"]
		require.True(t, ok, "PMMServerHAEnabled datapoint is missing")
		metrics, err := dataSource.FetchMetrics(t.Context(), haEnabled)
		require.NoError(t, err)
		assert.Empty(t, metrics)
	})

	t.Run("Kubernetes without Helm", func(t *testing.T) {
		t.Setenv("PMM_INSTALL_METHOD", "")
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.96.0.1")

		assert.Empty(t, report(t, helm))
		assert.Equal(t, []*telemetryv1.GenericReport_Metric{{Key: "pmm_server_in_kubernetes", Value: "1"}}, report(t, inKubernetes))
	})

	t.Run("Docker", func(t *testing.T) {
		t.Setenv("PMM_INSTALL_METHOD", "")
		t.Setenv("KUBERNETES_SERVICE_HOST", "")

		assert.Empty(t, report(t, helm))
		assert.Empty(t, report(t, inKubernetes))
	})

	t.Run("environment values are never reported", func(t *testing.T) {
		t.Setenv("PMM_INSTALL_METHOD", "Helm cluster-name.example.com")
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.96.0.1")

		for _, metric := range append(report(t, helm), report(t, inKubernetes)...) {
			assert.Equal(t, "1", metric.Value, "%s must report presence only", metric.Key)
		}
	})
}

// Not parallel: testdb.Open recreates the database TestRunTelemetryService also uses.
func TestDefaultConfigReportsMongoOpsEnabled(t *testing.T) {
	logger, _ := test.NewNullLogger()
	logEntry := logger.WithField("test", t.Name())
	cfg := ServiceConfig{l: logEntry}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	idx := slices.IndexFunc(telemetry, func(c Config) bool { return c.ID == "PMMServerMongoOpsEnabled" })
	require.NotEqual(t, -1, idx, "PMMServerMongoOpsEnabled datapoint is missing")
	mongoOps := telemetry[idx]
	assert.Equal(t, string(dsPMMDBSelect), mongoOps.Source)
	assert.Equal(t, []ConfigData{{MetricName: "pmm_server_mongo_ops_enabled", Column: "mongo_ops_enabled"}}, mongoOps.Data)

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)

	report := func(t *testing.T) []*telemetryv1.GenericReport_Metric {
		t.Helper()

		metrics, err := fetchMetricsFromDB(t.Context(), logEntry, 5*time.Second, sqlDB, mongoOps)
		require.NoError(t, err)

		return metrics
	}
	enabled := func(value string) []*telemetryv1.GenericReport_Metric {
		return []*telemetryv1.GenericReport_Metric{{Key: "pmm_server_mongo_ops_enabled", Value: value}}
	}

	t.Run("never switched", func(t *testing.T) {
		assert.Equal(t, enabled("0"), report(t))
	})

	t.Run("switched on", func(t *testing.T) {
		_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableOM: new(true)})
		require.NoError(t, err)

		assert.Equal(t, enabled("1"), report(t))
	})

	t.Run("switched off", func(t *testing.T) {
		_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableOM: new(false)})
		require.NoError(t, err)

		assert.Equal(t, enabled("0"), report(t))
	})

	// The path server.UpdateSettingsFromEnv takes at startup.
	t.Run("PMM_ENABLE_OM", func(t *testing.T) {
		envSettings, errs, _ := envvars.ParseEnvVars([]string{"PMM_ENABLE_OM=true"})
		require.Empty(t, errs)
		_, err := models.UpdateSettings(sqlDB, envSettings)
		require.NoError(t, err)

		assert.Equal(t, enabled("1"), report(t))
	})
}

// Not parallel: testdb.Open recreates the database TestRunTelemetryService also uses.
func TestDefaultConfigReportsAdvisorUsage(t *testing.T) {
	logger, _ := test.NewNullLogger()
	logEntry := logger.WithField("test", t.Name())
	cfg := ServiceConfig{l: logEntry}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	q := reform.NewDB(sqlDB, postgresql.Dialect, nil).Querier
	now := models.Now()

	for _, c := range []*models.AdvisorCheck{
		{Name: "mysql_version", Source: models.BuiltinCheckSource, Disabled: true},
		{Name: "postgresql_version", Source: models.BuiltinCheckSource},
		{Name: "custom_telemetry_canary", Source: models.UserCheckSource, Disabled: true},
	} {
		c.Queries, c.CreatedAt, c.UpdatedAt = []byte("[]"), now, now
		_, err = models.CreateAdvisorCheck(q, c)
		require.NoError(t, err)
	}
	_, err = models.ChangeAdvisorCheckDisabledServices(t.Context(), q, "postgresql_version", []string{"svc-1"})
	require.NoError(t, err)

	for _, r := range []*models.AdvisorRun{
		{TriggeredBy: models.CheckTriggeredByScheduler, Status: models.AdvisorRunStatusCompleted, StartedAt: now.Add(-time.Hour), FindingsCount: 3, ErrorsCount: 1},
		{TriggeredBy: models.CheckTriggeredByUser, Status: models.AdvisorRunStatusAborted, StartedAt: now.Add(-time.Hour)},
		// outside the 24-hour window
		{TriggeredBy: models.CheckTriggeredByScheduler, Status: models.AdvisorRunStatusCompleted, StartedAt: now.Add(-48 * time.Hour), FindingsCount: 5},
	} {
		require.NoError(t, models.CreateAdvisorRun(t.Context(), q, r))
	}

	_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
		EnableAdvisorNotifications:        new(true),
		AdvisorNotificationEmailAddresses: []string{"dba@example.com", "ops@example.com"},
	})
	require.NoError(t, err)

	// the migration seeds one enabled schedule that emails the settings' recipients
	expected := map[string]map[string]string{
		"AdvisorsChecksDisabled": {"advisor_checks_disabled": `["mysql_version"]`},
		"AdvisorRuns": {
			"advisor_runs_24h":               "2",
			"advisor_runs_by_user_24h":       "1",
			"advisor_runs_scheduled_24h":     "1",
			"advisor_runs_not_completed_24h": "1",
			"advisor_findings_24h":           "3",
			"advisor_run_errors_24h":         "1",
		},
		"AdvisorSchedules": {
			"advisor_schedules_count":        "1",
			"advisor_schedules_enabled":      "1",
			"advisor_schedules_custom_email": "0",
			"advisor_schedules_email_off":    "0",
		},
		"AdvisorChecks": {
			"advisor_user_checks_count":                       "1",
			"advisor_builtin_checks_disabled_count":           "1",
			"advisor_checks_disabled_for_some_services_count": "1",
		},
		"AdvisorNotificationSettings": {
			"pmm_server_advisor_notifications_enabled":         "1",
			"pmm_server_advisor_notification_recipients_count": "2",
		},
		"AdvisorHistoryRetention": {"pmm_server_advisor_history_retention": "2592000000000000"},
	}
	for id, want := range expected {
		t.Run(id, func(t *testing.T) {
			idx := slices.IndexFunc(telemetry, func(c Config) bool { return c.ID == id })
			require.NotEqual(t, -1, idx, "%s datapoint is missing", id)

			metrics, err := fetchMetricsFromDB(t.Context(), logEntry, 5*time.Second, sqlDB, telemetry[idx])
			require.NoError(t, err)

			got := make(map[string]string, len(metrics))
			for _, m := range metrics {
				got[m.Key] = m.Value
			}
			assert.Equal(t, want, got)
		})
	}
}

func TestDefaultConfigReportsAPIUsage(t *testing.T) {
	logger, _ := test.NewNullLogger()
	cfg := ServiceConfig{l: logger.WithField("test", t.Name())}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	idx := slices.IndexFunc(telemetry, func(c Config) bool { return c.ID == "APIUsageMetrics" })
	require.NotEqual(t, -1, idx, "APIUsageMetrics datapoint is missing")
	apiUsage := telemetry[idx]
	assert.Equal(t, string(dsVM), apiUsage.Source)

	expr, err := parser.NewParser(parser.Options{}).ParseExpr(apiUsage.Query)
	require.NoError(t, err)

	var dataLabels []string
	for _, data := range apiUsage.Data {
		if data.Label != "" {
			dataLabels = append(dataLabels, data.Label)
		}
	}

	// In HA, every replica's pmm-managed is scraped with its own instance label, so any label
	// outside data would split one report item into one item per replica.
	agg, ok := expr.(*parser.AggregateExpr)
	require.True(t, ok, "query must aggregate: %s", apiUsage.Query)
	assert.Equal(t, parser.ItemType(parser.SUM), agg.Op)
	assert.False(t, agg.Without)
	assert.ElementsMatch(t, dataLabels, agg.Grouping)

	// Sum the raw counter: a function such as rate() would change what the value means.
	selector, ok := agg.Expr.(*parser.VectorSelector)
	require.True(t, ok, "query must sum a plain selector: %s", apiUsage.Query)

	// Only the job matcher: qan-api2 exports a metric with the same name but without
	// caller_origin, and any other matcher would drop part of the usage.
	var metricName string
	matchers := make([]string, 0, len(selector.LabelMatchers))
	for _, m := range selector.LabelMatchers {
		if m.Name == model.MetricNameLabel {
			metricName = m.Value
			continue
		}
		matchers = append(matchers, m.String())
	}
	assert.Equal(t, []string{`job="pmm-managed"`}, matchers)

	grpcMetrics := interceptors.NewServerMetricsWithExtension(&interceptors.GRPCMetricsExtension{})
	registry := prometheus.NewRegistry()
	registry.MustRegister(grpcMetrics)

	// UnaryAdd sets caller_origin, as in main.go.
	interceptor := interceptors.UnaryAdd(grpcMetrics.UnaryServerInterceptor())
	info := &grpc.UnaryServerInfo{FullMethod: "/server.v1.ServerService/Version"}
	handler := func(context.Context, any) (any, error) { return struct{}{}, nil }
	gatewayCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("grpcgateway-referer", "https://pmm-server/"))

	// A CounterVec exports no series until a call is recorded.
	for _, ctx := range []context.Context{t.Context(), gatewayCtx} {
		_, err = interceptor(ctx, nil, info, handler)
		require.NoError(t, err)
	}

	families, err := registry.Gather()
	require.NoError(t, err)

	var series []map[string]string
	for _, family := range families {
		if family.GetName() != metricName {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := make(map[string]string)
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			series = append(series, labels)
		}
	}
	require.NotEmpty(t, series, "pmm-managed does not expose %s", metricName)

	origins := make([]string, 0, len(series))
	for _, labels := range series {
		origins = append(origins, labels["caller_origin"])
		for _, label := range dataLabels {
			// The job label comes from the VictoriaMetrics scrape config, not from pmm-managed.
			if label != "job" {
				assert.Contains(t, labels, label)
			}
		}
	}
	assert.ElementsMatch(t, []string{"external", "internal"}, origins)
}

var nodeTypes = []string{
	string(models.GenericNodeType),
	string(models.ContainerNodeType),
	string(models.RemoteNodeType),
	string(models.RemoteRDSNodeType),
	string(models.RemoteAzureDatabaseNodeType),
}

func loadDefaultEntry(t *testing.T, id string) Config {
	t.Helper()

	logger, _ := test.NewNullLogger()
	cfg := ServiceConfig{l: logger.WithField("test", t.Name())}

	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	idx := slices.IndexFunc(telemetry, func(c Config) bool { return c.ID == id })
	require.NotEqual(t, -1, idx, "%s datapoint is missing", id)
	return telemetry[idx]
}

func TestDefaultConfigReportsNodeTypeForVersionKeys(t *testing.T) {
	for _, tc := range []struct {
		id          string
		versionKey  string
		nodeTypeKey string
		query       string
	}{
		{"MySQLVersion", "mysql_version", "mysql_node_type", `mysql_version_info{service_type="mysql"}`},
		{"PostgresDBVersion", "postgresql_version", "postgresql_node_type", `pg_static{service_name!="pmm-server-postgresql", service_type="postgresql"}`},
		{"MongoDBVersion", "mongodb_version", "mongodb_node_type", `mongodb_version_info{service_type="mongodb"}`},
		{"ProxysqlVersion", "proxysql_version", "proxysql_node_type", `proxysql_info`},
		{"HAProxyVersion", "haproxy_version", "haproxy_node_type", `haproxy_process_build_info`},
		{"ValkeyRedisDBVersion", "redis_version", "valkey_redis_node_type", `redis_instance_info`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			entry := loadDefaultEntry(t, tc.id)

			assert.Equal(t, tc.query, entry.Query)
			assert.True(t, slices.ContainsFunc(entry.Data, func(d ConfigData) bool { return d.MetricName == tc.versionKey }))
			assert.Contains(t, entry.Data, ConfigData{MetricName: tc.nodeTypeKey, Label: "node_type", AllowedValues: nodeTypes})
			assert.Contains(t, entry.Summary, "registered node type")
		})
	}
}

func TestNodeTypeListMatchesInventory(t *testing.T) {
	var expected []string
	for value, name := range inventoryv1.NodeType_name {
		if inventoryv1.NodeType(value) == inventoryv1.NodeType_NODE_TYPE_UNSPECIFIED {
			continue
		}
		expected = append(expected, strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(name, "NODE_TYPE_"), "_NODE")))
	}
	assert.ElementsMatch(t, expected, nodeTypes)
}

func TestVersionItemsCarryNodeType(t *testing.T) {
	entry := loadDefaultEntry(t, "MySQLVersion")

	metrics := fetchFromFakeVM(t, entry, []model.Metric{
		{"service_type": "mysql", "version": "8.0.36-28", "node_type": "remote_rds"},
		{"service_type": "mysql", "version": "8.4.3", "node_type": "team-a"},
		{"service_type": "mysql", "version": "8.4.4"},
	})

	values := valuesByKey(metrics)
	assert.ElementsMatch(t, []string{"8.0.36-28", "8.4.3", "8.4.4"}, values["mysql_version"])
	assert.ElementsMatch(t, []string{"remote_rds", "other", "none"}, values["mysql_node_type"])
}

var externalSignatures = []struct{ metric, technology string }{
	{"mysql_up", "mysql"},
	{"pg_up", "postgresql"},
	{"mongodb_up", "mongodb"},
	{"redis_up", "valkey_redis"},
	{"proxysql_up", "proxysql"},
	{"haproxy_process_build_info", "haproxy"},
	{"ClickHouseMetrics_Query", "clickhouse"},
	{"kafka_brokers", "kafka"},
	{"elasticsearch_exporter_build_info", "elasticsearch"},
	{"opensearch_cluster_status", "opensearch"},
	{"cassandra_stats", "cassandra"},
	{"mssql_up", "sqlserver"},
	{"oracledb_up", "oracle"},
	{"memcached_up", "memcached"},
	{"pgbouncer_up", "pgbouncer"},
	{"node_exporter_build_info", "node"},
	{"blackbox_exporter_build_info", "blackbox"},
	{"jmx_exporter_build_info", "jvm"},
}

func unparen(expr parser.Expr) parser.Expr {
	for {
		paren, ok := expr.(*parser.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.Expr
	}
}

func selectorMatchers(selector *parser.VectorSelector) []string {
	matchers := make([]string, 0, len(selector.LabelMatchers))
	for _, m := range selector.LabelMatchers {
		if m.Name != model.MetricNameLabel {
			matchers = append(matchers, m.String())
		}
	}
	return matchers
}

func orOperands(t *testing.T, expr parser.Expr) []parser.Expr {
	t.Helper()

	expr = unparen(expr)
	or, ok := expr.(*parser.BinaryExpr)
	if !ok || or.Op != parser.ItemType(parser.LOR) {
		return []parser.Expr{expr}
	}
	require.NotNil(t, or.VectorMatching)
	assert.True(t, or.VectorMatching.On, "or must match on service_id: %s", or)
	assert.Equal(t, []string{"service_id"}, or.VectorMatching.MatchingLabels)
	return append(orOperands(t, or.LHS), orOperands(t, or.RHS)...)
}

// assertLiveValues checks that expr is `group by (service_id, <label>) (up{service_type="external"} == 1)`.
func assertLiveValues(t *testing.T, expr parser.Expr, label string) {
	t.Helper()

	group, ok := unparen(expr).(*parser.AggregateExpr)
	require.True(t, ok, "live %s values must be a group: %s", label, expr)
	assert.Equal(t, parser.ItemType(parser.GROUP), group.Op)
	assert.False(t, group.Without)
	assert.Equal(t, []string{"service_id", label}, group.Grouping)

	up, ok := unparen(group.Expr).(*parser.BinaryExpr)
	require.True(t, ok, "live %s values must filter up: %s", label, group.Expr)
	assert.Equal(t, parser.ItemType(parser.EQLC), up.Op)
	assert.False(t, up.ReturnBool)
	selector, ok := unparen(up.LHS).(*parser.VectorSelector)
	require.True(t, ok, "comparison must take a plain selector: %s", up)
	assert.Equal(t, "up", selector.Name)
	assert.Equal(t, []string{`service_type="external"`}, selectorMatchers(selector))
	assert.Equal(t, "1", unparen(up.RHS).String())
}

// conflictValues checks that expr is `count by (service_id) (<values>) > 1` and returns <values>.
func conflictValues(t *testing.T, expr parser.Expr) parser.Expr {
	t.Helper()

	conflicts, ok := unparen(expr).(*parser.BinaryExpr)
	require.True(t, ok, "conflicts must be a comparison: %s", expr)
	assert.Equal(t, parser.ItemType(parser.GTR), conflicts.Op)
	assert.False(t, conflicts.ReturnBool)
	assert.Equal(t, "1", unparen(conflicts.RHS).String())

	count, ok := unparen(conflicts.LHS).(*parser.AggregateExpr)
	require.True(t, ok, "conflicts must count per service: %s", conflicts.LHS)
	assert.Equal(t, parser.ItemType(parser.COUNT), count.Op)
	assert.False(t, count.Without)
	assert.Equal(t, []string{"service_id"}, count.Grouping)
	return count.Expr
}

func TestDefaultConfigReportsExternalServices(t *testing.T) {
	entry := loadDefaultEntry(t, "ExternalServices")

	technologies := make([]string, 0, len(externalSignatures))
	for _, s := range externalSignatures {
		technologies = append(technologies, s.technology)
	}

	assert.Equal(t, string(dsVM), entry.Source)
	assert.Equal(t, &ConfigTransform{Type: JSONTransform, Metric: "external_services"}, entry.Transform)
	require.Equal(t, []ConfigData{
		{MetricName: "1", Label: "node_type", AllowedValues: nodeTypes},
		{MetricName: "2", Label: "technology", AllowedValues: technologies},
	}, entry.Data)

	expr, err := parser.NewParser(parser.Options{}).ParseExpr(entry.Query)
	require.NoError(t, err)

	top, ok := unparen(expr).(*parser.AggregateExpr)
	require.True(t, ok, "query must aggregate: %s", entry.Query)
	assert.Equal(t, parser.ItemType(parser.GROUP), top.Op)
	assert.False(t, top.Without)
	assert.Equal(t, []string{"service_id", "node_type", "technology"}, top.Grouping)

	join, ok := unparen(top.Expr).(*parser.BinaryExpr)
	require.True(t, ok, "group must take a binary expression: %s", top.Expr)
	assert.Equal(t, parser.ItemType(parser.MUL), join.Op)
	require.NotNil(t, join.VectorMatching)
	assert.True(t, join.VectorMatching.On)
	assert.Equal(t, []string{"service_id"}, join.VectorMatching.MatchingLabels)
	assert.Equal(t, parser.CardManyToOne, join.VectorMatching.Card)
	assert.Equal(t, []string{"node_type"}, join.VectorMatching.Include)

	nodeTypeOperands := orOperands(t, join.RHS)
	require.Len(t, nodeTypeOperands, 2, "node type must come from one agreeing value or from other: %s", join.RHS)

	single, ok := nodeTypeOperands[0].(*parser.BinaryExpr)
	require.True(t, ok, "single node type must be an unless expression: %s", nodeTypeOperands[0])
	assert.Equal(t, parser.ItemType(parser.LUNLESS), single.Op)
	require.NotNil(t, single.VectorMatching)
	assert.True(t, single.VectorMatching.On)
	assert.Equal(t, []string{"service_id"}, single.VectorMatching.MatchingLabels)
	assertLiveValues(t, single.LHS, "node_type")
	assertLiveValues(t, conflictValues(t, single.RHS), "node_type")

	conflict, ok := nodeTypeOperands[1].(*parser.Call)
	require.True(t, ok, "conflicting node types must be relabelled: %s", nodeTypeOperands[1])
	require.Equal(t, "label_replace", conflict.Func.Name)
	require.Len(t, conflict.Args, 5)
	assertLiveValues(t, conflictValues(t, conflict.Args[0]), "node_type")
	conflictArgs := make([]string, 0, len(conflict.Args)-1)
	for _, arg := range conflict.Args[1:] {
		literal, ok := unparen(arg).(*parser.StringLiteral)
		require.True(t, ok, "label_replace must take string literals: %s", conflict)
		conflictArgs = append(conflictArgs, literal.Val)
	}
	assert.Equal(t, []string{"node_type", "other", "", ""}, conflictArgs)

	type branch struct {
		grouping  []string
		metric    string
		matchers  []string
		args      []string
		live      bool
		conflicts bool
	}

	external := []string{`service_type="external"`}
	want := make([]branch, 0, len(externalSignatures)+2)
	for _, s := range externalSignatures {
		want = append(want, branch{
			grouping: []string{"service_id"},
			metric:   s.metric,
			matchers: external,
			args:     []string{"technology", s.technology, "", ""},
		})
	}
	want = append(want,
		branch{
			grouping:  []string{"service_id", "external_group"},
			metric:    "up",
			matchers:  []string{`service_type="external"`, `external_group=~"` + strings.Join(entry.Data[1].AllowedValues, "|") + `"`},
			args:      []string{"technology", "$1", "external_group", "(.*)"},
			live:      true,
			conflicts: true,
		},
		branch{
			grouping: []string{"service_id"},
			metric:   "up",
			matchers: external,
			args:     []string{"technology", "other", "", ""},
		},
	)

	operands := orOperands(t, join.LHS)
	got := make([]branch, 0, len(operands))
	for _, operand := range operands {
		call, ok := operand.(*parser.Call)
		require.True(t, ok, "or operand must call label_replace: %s", operand)
		require.Equal(t, "label_replace", call.Func.Name)
		require.Len(t, call.Args, 5)

		// A branch whose label can take several values per service drops the services whose live series disagree on it,
		// so they fall through to the next branch.
		values := unparen(call.Args[0])
		unless, conflicts := values.(*parser.BinaryExpr)
		if conflicts {
			assert.Equal(t, parser.ItemType(parser.LUNLESS), unless.Op)
			require.NotNil(t, unless.VectorMatching)
			assert.True(t, unless.VectorMatching.On)
			assert.Equal(t, []string{"service_id"}, unless.VectorMatching.MatchingLabels)
			values = unparen(unless.LHS)
			assertLiveValues(t, conflictValues(t, unless.RHS), "external_group")
		}

		group, ok := values.(*parser.AggregateExpr)
		require.True(t, ok, "label_replace must take an aggregation: %s", operand)
		assert.Equal(t, parser.ItemType(parser.GROUP), group.Op)
		assert.False(t, group.Without)

		// A branch that reads its label from up uses only the series whose last scrape succeeded.
		selected := unparen(group.Expr)
		comparison, live := selected.(*parser.BinaryExpr)
		if live {
			assert.Equal(t, parser.ItemType(parser.EQLC), comparison.Op)
			assert.False(t, comparison.ReturnBool)
			assert.Equal(t, "1", unparen(comparison.RHS).String())
			selected = unparen(comparison.LHS)
		}

		selector, ok := selected.(*parser.VectorSelector)
		require.True(t, ok, "group must take a plain selector: %s", operand)

		args := make([]string, 0, len(call.Args)-1)
		for _, arg := range call.Args[1:] {
			literal, ok := unparen(arg).(*parser.StringLiteral)
			require.True(t, ok, "label_replace must take string literals: %s", operand)
			args = append(args, literal.Val)
		}

		got = append(got, branch{
			grouping:  group.Grouping,
			metric:    selector.Name,
			matchers:  selectorMatchers(selector),
			args:      args,
			live:      live,
			conflicts: conflicts,
		})
	}
	assert.Equal(t, want, got)
}

func TestExternalServicesJSON(t *testing.T) {
	entry := loadDefaultEntry(t, "ExternalServices")

	metrics, err := transformToJSON(&entry, fetchFromFakeVM(t, entry, []model.Metric{
		{"node_type": "remote", "technology": "kafka"},
		{"technology": "other"},
	}))
	require.NoError(t, err)
	assert.Equal(t, []*telemetryv1.GenericReport_Metric{
		{Key: "external_services", Value: `{"v":[{"1":"remote","2":"kafka"},{"1":"none","2":"other"}]}`},
	}, metrics)
}

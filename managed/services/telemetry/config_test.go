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

func TestDefaultConfigReportsMCP(t *testing.T) {
	t.Parallel()

	logger, _ := test.NewNullLogger()
	cfg := ServiceConfig{l: logger.WithField("test", t.Name())}
	telemetry, err := cfg.loadMetricsConfig("")
	require.NoError(t, err)

	byID := make(map[string]Config, len(telemetry))
	for _, each := range telemetry {
		byID[each.ID] = each
	}

	calls, ok := byID["MCPToolCalls"]
	require.True(t, ok, "MCPToolCalls datapoint is missing")
	assert.Equal(t, string(dsVM), calls.Source)
	assert.Equal(t, "sum by (tool, code) (increase(pmm_managed_mcp_tool_calls_total[24h]))", calls.Query)
	require.NotNil(t, calls.Transform)
	assert.Equal(t, JSONTransform, calls.Transform.Type)
	assert.Equal(t, "mcp_tool_calls_24h", calls.Transform.Metric)
	assert.Equal(t, []ConfigData{{MetricName: "1", Label: "tool"}, {MetricName: "2", Label: "code"}, {MetricName: "3", Value: "1"}}, calls.Data)

	// The VM datasource's metrics for two series, as the report carries them.
	metrics, err := transformToJSON(&calls, []*telemetryv1.GenericReport_Metric{
		{Key: "1", Value: "pmm_top_queries"},
		{Key: "2", Value: "ok"},
		{Key: "3", Value: "12"},
		{Key: "1", Value: "pmm_get_explain"},
		{Key: "2", Value: "timeout"},
		{Key: "3", Value: "1"},
	})
	require.NoError(t, err)
	assert.Equal(t, []*telemetryv1.GenericReport_Metric{{
		Key:   "mcp_tool_calls_24h",
		Value: `{"v":[{"1":"pmm_top_queries","2":"ok","3":"12"},{"1":"pmm_get_explain","2":"timeout","3":"1"}]}`,
	}}, metrics)

	enabled, ok := byID["PMMServerMCPEnabled"]
	require.True(t, ok, "PMMServerMCPEnabled datapoint is missing")
	assert.Equal(t, string(dsPMMDBSelect), enabled.Source)
	assert.Equal(t, "(CASE WHEN settings->'mcp'->>'enabled' = 'true' THEN '1' ELSE '0' END) AS mcp_enabled FROM settings", enabled.Query)
	assert.Equal(t, []ConfigData{{MetricName: "pmm_server_mcp_enabled", Column: "mcp_enabled"}}, enabled.Data)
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

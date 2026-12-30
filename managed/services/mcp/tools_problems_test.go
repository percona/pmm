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
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const (
	insightsPath  = "/v1/advisors/insights"
	templatesPath = "/v1/alerting/templates"
	settingsPath  = "/v1/server/settings/readonly"

	// The route of the query on which services PMM has.
	presentKey = vmQuery + " ?count by (service_id) (last_over_time({__name__"
)

// sample is one series of an instant query answer.
type sample struct {
	labels map[string]string
	value  string
}

func samplesBody(t *testing.T, samples ...sample) []byte {
	t.Helper()

	result := make([]any, 0, len(samples))
	for _, s := range samples {
		result = append(result, map[string]any{"metric": s.labels, "value": []any{1789387200, s.value}})
	}
	return mustJSON(t, map[string]any{"status": "success", "data": map[string]any{"resultType": "vector", "result": result}})
}

// reportRow is a row of a QAN report; the total has no dimension.
type reportRow struct {
	dimension   string
	fingerprint string
	calls       int
	load, avg   float64
}

func problemReport(t *testing.T, rows ...reportRow) []byte {
	t.Helper()

	out := make([]any, 0, len(rows))
	for i, r := range rows {
		out = append(out, map[string]any{
			"rank": i, "dimension": r.dimension, "fingerprint": r.fingerprint, "num_queries": r.calls, "load": r.load,
			"metrics": map[string]any{
				"num_queries": map[string]any{"stats": map[string]any{"sum": r.calls}},
				"load":        map[string]any{"stats": map[string]any{"sum_per_sec": r.load}},
				"query_time":  map[string]any{"stats": map[string]any{"avg": r.avg, "sum": r.avg * float64(r.calls)}},
			},
		})
	}
	return mustJSON(t, map[string]any{"total_rows": len(rows) - 1, "offset": 0, "limit": 10, "rows": out})
}

// insight is an Advisor result of the given check, service and status, checked at the hour of testNow's day.
func insight(check, serviceID, serviceName, status string, hour int) map[string]any {
	return map[string]any{
		"check_name": check, "summary": check + " summary", "service_id": serviceID, "service_name": serviceName, "node_name": "demo-node",
		"severity": "SEVERITY_ERROR", "status": status, "checked_at": time.Date(2026, 9, 14, hour, 0, 0, 0, time.UTC).Format(time.RFC3339),
	}
}

func insightsBody(t *testing.T, insights ...map[string]any) []byte {
	t.Helper()

	return mustJSON(t, map[string]any{"results": append([]map[string]any{}, insights...)})
}

// problemsRoutes serves a PMM where nothing needs attention and access control is off.
func problemsRoutes(t *testing.T) map[string]fixture {
	t.Helper()

	return withRoutes(inventoryRoutes(), map[string]fixture{
		"GET " + rulesPath:                 {body: rulesBody(t)},
		"GET " + amAlertsPath:              {body: []byte(`[]`)},
		"GET " + silencesPath:              {body: []byte(`[]`)},
		"GET " + insightsPath:              {body: insightsBody(t)},
		"GET " + templatesPath:             {body: []byte(`{"templates":[]}`)},
		"GET " + settingsPath:              {body: []byte(`{"settings":{}}`)},
		"POST /v1/qan/metrics:getReport":   {body: problemReport(t, reportRow{})},
		vmQuery + " ?count by (service_id": {body: samplesBody(t)},
		presentKey:                         {body: samplesBody(t, sample{map[string]string{"service_id": "svc-1"}, "1"}, sample{map[string]string{"service_id": "svc-2"}, "1"})},
	})
}

// problemsFake is a fake PMM with problemsRoutes and extra. A query of several alert templates gets the answers that the
// routes have for each of them.
func problemsFake(t *testing.T, extra map[string]fixture) *fakePMM {
	t.Helper()

	fake := newFakePMM(t, withRoutes(problemsRoutes(t), extra))
	fake.handle(func(rw http.ResponseWriter, req *http.Request, _ []byte) bool {
		parts := templatePart.FindAllStringSubmatch(req.URL.Query().Get("query"), -1)
		if req.URL.Path != vmAPI+"query" || len(parts) == 0 {
			return false
		}
		var all []sample
		for _, part := range parts {
			single := req.Clone(req.Context())
			single.URL.RawQuery = url.Values{"query": {part[1]}}.Encode()
			fake.mu.Lock()
			fx, ok := fake.route(single)
			fake.mu.Unlock()
			if !ok || fx.status != 0 {
				fake.reply(rw, req, fx)
				return true
			}
			var answer struct {
				Data struct {
					Result []struct {
						Metric map[string]string `json:"metric"`
						Value  []any             `json:"value"`
					} `json:"result"`
				} `json:"data"`
			}
			err := json.Unmarshal(fx.body, &answer)
			if err != nil {
				t.Errorf("the answer to %s is not JSON: %s", part[1], err)
			}
			for _, series := range answer.Data.Result {
				labels := map[string]string{templateLabel: part[2]}
				maps.Copy(labels, series.Metric)
				all = append(all, sample{labels, fmt.Sprint(series.Value[1])})
			}
		}
		fake.reply(rw, req, fixture{body: samplesBody(t, all...)})
		return true
	})
	return fake
}

// templatePart matches one alert template in a query of several: its expression and its name.
var templatePart = regexp.MustCompile(`(?s)label_set\(\((.*?)\n\), "alert_template", "([^"]+)"\)`)

// serveReports answers the report on services, and the recent and the baseline report on the queries of a service.
func serveReports(t *testing.T, fake *fakePMM, services, recent, baseline []byte) {
	t.Helper()

	fake.handle(func(rw http.ResponseWriter, req *http.Request, body []byte) bool {
		if req.URL.Path != "/v1/qan/metrics:getReport" {
			return false
		}
		var b qan_service.GetReportBody
		err := json.Unmarshal(body, &b)
		if err != nil {
			t.Errorf("the body of a report is not JSON: %s", err)
		}
		out := baseline
		switch {
		case b.GroupBy == groupByServiceName:
			out = services
		case time.Time(b.PeriodStartTo).Equal(testNow):
			out = recent
		}
		fake.reply(rw, req, fixture{body: out})
		return true
	})
}

func callProblems(t *testing.T, fake *fakePMM, args map[string]any) (problemsResult, string) {
	t.Helper()

	got, text, isErr := callAs[problemsResult](t, newQANService(t, fake, false), "pmm_problems", args)
	require.False(t, isErr, text)
	return got, text
}

// problemKeys names each problem as "<source> <service or node>: <what>".
func problemKeys(problems []problem) []string {
	out := make([]string, 0, len(problems))
	for _, p := range problems {
		target := p.ServiceName
		if target == "" {
			target = p.NodeName
		}
		out = append(out, p.Source+" "+target+": "+p.What)
	}
	return out
}

func labelsOf(id, name string, extra ...string) map[string]string {
	out := map[string]string{"service_id": id, "service_name": name, "node_name": "demo-node"}
	for i := 0; i < len(extra); i += 2 {
		out[extra[i]] = extra[i+1]
	}
	return out
}

func TestProblemsTool(t *testing.T) {
	t.Parallel()

	since := testNow.Add(-time.Hour)

	t.Run("Nothing", func(t *testing.T) {
		t.Parallel()

		fake := problemsFake(t, nil)
		got, text := callProblems(t, fake, nil)
		assert.Equal(t, problemsResult{Problems: []problem{}, Page: page{Limit: problemsDefaultLimit}}, got)
		assert.Equal(t, "No problems found.", text)
		fake.assertForwardedAuth(t)
	})

	t.Run("EverySource", func(t *testing.T) {
		t.Parallel()

		fake := problemsFake(t, map[string]fixture{
			"GET " + rulesPath: {body: rulesBody(t,
				firingAlert{rule: "Replica lags", labels: labelsOf("svc-1", "shop-mysql", "severity", "critical"), activeAt: since},
				firingAlert{rule: "Not yet", labels: labelsOf("svc-1", "shop-mysql", "severity", "critical"), activeAt: since, pending: true},
				firingAlert{rule: "Not any more", labels: labelsOf("svc-1", "shop-mysql", "severity", "critical"), activeAt: since, recovering: true},
			)},
			"GET " + templatesPath: {body: []byte(`{"templates":[{"name":"t_conn","summary":"Many connections","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN",
				"expr":"used_connections > [[ .threshold ]]","params":[{"name":"threshold","unit":"PARAM_UNIT_PERCENTAGE","float":{"default":80}}]}]}`)},
			vmQuery + " ?used_connections > 80": {body: samplesBody(t, sample{map[string]string{"service_name": "shop-postgres"}, "92.25"})},
			"GET " + insightsPath:               {body: insightsBody(t, insight("mysql_version", "svc-1", "shop-mysql", insightFailed, 9))},
		})
		serveReports(t, fake,
			problemReport(t, reportRow{load: 1}, reportRow{dimension: "shop-mysql", load: 1}),
			problemReport(t, reportRow{load: 1}, reportRow{"QID-A", "SELECT a FROM t WHERE id = ?", 30, 0.5, 0.42}),
			problemReport(t, reportRow{load: 1}, reportRow{"QID-A", "SELECT a FROM t WHERE id = ?", 100, 0.1, 0.1}),
		)
		got, text := callProblems(t, fake, nil)

		qan := "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?"
		require.Len(t, got.Problems, 4)
		assert.True(t, strings.HasPrefix(got.Problems[2].PMMURL, qan), got.Problems[2].PMMURL)
		queryURL, err := url.Parse(got.Problems[2].PMMURL)
		require.NoError(t, err)
		assert.Equal(t, "QID-A", queryURL.Query().Get("filter_by"))
		assert.Equal(t, "shop-mysql", queryURL.Query().Get("var-service_name"))
		assert.Equal(t, ms(testNow.Add(-75*time.Minute)), queryURL.Query().Get("from"), "the link shows both windows")
		assert.Equal(t, ms(testNow), queryURL.Query().Get("to"))
		assert.Equal(t, problemsResult{
			Problems: []problem{
				{
					Severity: "critical", Source: "alert", What: "Replica lags fired", ServiceID: "svc-1", ServiceName: "shop-mysql", NodeName: "demo-node",
					Since: &since, PMMURL: "https://pmm.example.com/graph/alerting/grafana/rule-000/view",
				},
				{
					Severity: "error", Source: "advisor", What: "mysql_version summary", ServiceID: "svc-1", ServiceName: "shop-mysql", NodeName: "demo-node",
					PMMURL: "https://pmm.example.com/pmm-ui/advisors/insights?check=mysql_version&service=shop-mysql",
				},
				{
					Severity: "warning", Source: "query", ServiceID: "svc-1", ServiceName: "shop-mysql", NodeName: "demo-node", Value: new(0.42), QueryID: "QID-A",
					What:  "A query is 4.2 times slower than in the hour before: 0.42s per call in the last 15 minutes, 0.1s before",
					Query: "SELECT a FROM t WHERE id = ?", PMMURL: got.Problems[2].PMMURL,
				},
				{
					Severity: "warning", Source: "health", What: "Many connections (92.25%)", ServiceID: "svc-2", ServiceName: "shop-postgres", NodeName: "demo-node",
					Value: new(92.25), PMMURL: "https://pmm.example.com/graph/d/postgresql-instance-summary?var-service_name=shop-postgres",
				},
			},
			Page: page{Total: 4, Limit: problemsDefaultLimit},
		}, got)

		assert.Contains(t, text, "- critical | alert | Replica lags fired | service=shop-mysql | node=demo-node | since 2026-09-14T11:00:00Z | ")
		assert.Contains(t, text, "| queryid=QID-A | [View in PMM ↗]("+got.Problems[2].PMMURL+")\n  SELECT a FROM t WHERE id = ?\n")
		fake.assertForwardedAuth(t)
	})

	t.Run("OrderWithinSeverity", func(t *testing.T) {
		t.Parallel()

		// By their text alone the order would be the opposite, and the Advisor check has the newest time.
		advisor := insight("1", "svc-1", "shop-mysql", insightFailed, 12)
		advisor["severity"] = "SEVERITY_WARNING"
		fake := problemsFake(t, map[string]fixture{
			"GET " + insightsPath: {body: insightsBody(t, advisor)},
			"GET " + rulesPath:    {body: rulesBody(t, firingAlert{rule: "Z", labels: labelsOf("svc-1", "shop-mysql", "severity", "warning"), activeAt: since})},
			"GET " + templatesPath: {body: []byte(`{"templates":[{"name":"t_conn","summary":"2 connections left","severity":"SEVERITY_WARNING",
				"source":"TEMPLATE_SOURCE_BUILT_IN","expr":"used_connections > 80"}]}`)},
			vmQuery + " ?used_connections > 80": {body: samplesBody(t, sample{map[string]string{"service_name": "shop-mysql"}, "92.25"})},
		})
		serveReports(t, fake,
			problemReport(t, reportRow{load: 1}, reportRow{dimension: "shop-mysql", load: 1}),
			problemReport(t, reportRow{load: 1}, reportRow{"QID-A", "SELECT 1", 30, 0.5, 0.42}),
			problemReport(t, reportRow{load: 1}, reportRow{"QID-A", "SELECT 1", 100, 0.1, 0.1}),
		)
		got, _ := callProblems(t, fake, nil)

		sources := make([]string, 0, len(got.Problems))
		for _, p := range got.Problems {
			sources = append(sources, p.Severity+" "+p.Source)
		}
		assert.Equal(t, []string{"warning alert", "warning query", "warning health", "warning advisor"}, sources)
	})

	t.Run("Pages", func(t *testing.T) {
		t.Parallel()

		fake := problemsFake(t, map[string]fixture{"GET " + rulesPath: {body: rulesBody(t,
			firingAlert{rule: "A", labels: map[string]string{"severity": "info"}, activeAt: since},
			firingAlert{rule: "B", labels: map[string]string{"severity": "Critical"}, activeAt: since},
			firingAlert{rule: "C", labels: map[string]string{"severity": "warning"}, activeAt: since},
			firingAlert{rule: "D", labels: map[string]string{"severity": "warning"}, activeAt: since.Add(time.Minute)},
		)}})
		got, _ := callProblems(t, fake, map[string]any{"limit": 2})
		assert.Equal(t, []string{"alert : B fired", "alert : D fired"}, problemKeys(got.Problems), "newer first within a severity")
		assert.Equal(t, 4, got.Page.Total)
		assert.True(t, got.Page.Truncated)

		got, _ = callProblems(t, fake, map[string]any{"limit": 2, "offset": 2})
		assert.Equal(t, []string{"alert : C fired", "alert : A fired"}, problemKeys(got.Problems))
		assert.Equal(t, severityNotice, got.Problems[1].Severity)

		_, text, isErr := callAs[problemsResult](t, newQANService(t, fake, false), "pmm_problems", map[string]any{"limit": problemsMaxLimit + 1})
		assert.True(t, isErr)
		assertToolError(t, text, codeInvalidInput, "limit must be")
	})

	t.Run("OneService", func(t *testing.T) {
		t.Parallel()

		fake := problemsFake(t, map[string]fixture{
			"GET " + rulesPath: {body: rulesBody(t,
				firingAlert{rule: "A", labels: labelsOf("svc-1", "shop-mysql"), activeAt: since},
				firingAlert{rule: "B", labels: labelsOf("svc-2", "shop-postgres"), activeAt: since},
			)},
			"GET " + templatesPath: {body: []byte(`{"templates":[{"name":"t","summary":"Down","severity":"SEVERITY_CRITICAL","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"is_down"}]}`)},
			vmQuery + " ?is_down":  {body: samplesBody(t, sample{labelsOf("svc-1", "shop-mysql"), "1"}, sample{labelsOf("svc-2", "shop-postgres"), "1"})},
		})
		got, _ := callProblems(t, fake, map[string]any{"service_name": "shop-postgres"})
		assert.Equal(t, []string{"health shop-postgres: Down", "alert shop-postgres: B fired"}, problemKeys(got.Problems))

		reports := fake.requestsTo("/v1/qan/metrics:getReport")
		require.Len(t, reports, 1, "a service that is named needs no report on the services")
		assert.Contains(t, string(reports[0].body), `"shop-postgres"`)

		_, text, isErr := callAs[problemsResult](t, newQANService(t, fake, false), "pmm_problems", map[string]any{"service_name": "nope"})
		assert.True(t, isErr)
		assertToolError(t, text, codeNotFound, "")
	})
}

func TestProblemsSkipped(t *testing.T) {
	t.Parallel()

	forbidden := fixture{file: "error_403.json", status: http.StatusForbidden}
	alert := fixture{body: rulesBody(t, firingAlert{rule: "A", labels: labelsOf("svc-1", "shop-mysql"), activeAt: testNow})}

	for name, tc := range map[string]struct {
		routes map[string]fixture
		want   []skippedSource
	}{
		"AdvisorsForbidden": {map[string]fixture{"GET " + insightsPath: forbidden}, []skippedSource{{sourceAdvisor, skippedNotAllowed}}},
		"TemplatesFail":     {map[string]fixture{"GET " + templatesPath: failed}, []skippedSource{{sourceHealth, skippedFailed}}},
		"ReportsHang":       {map[string]fixture{"POST /v1/qan/metrics:getReport": {block: true}}, []skippedSource{{sourceQuery, skippedTimeout}}},
		"MetricsDown":       {map[string]fixture{"GET /graph/api/datasources/name/Metrics": failed}, []skippedSource{{sourceHealth, skippedFailed}}},
		"AccessUnknown": {
			map[string]fixture{"GET " + settingsPath: failed, "GET " + insightsPath: {body: insightsBody(t, insight("c", "svc-1", "shop-mysql", insightFailed, 9))}},
			[]skippedSource{{sourceAlert, skippedFailed}, {sourceAdvisor, skippedFailed}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := newQANService(t, problemsFake(t, withRoutes(map[string]fixture{"GET " + rulesPath: alert}, tc.routes)), false)
			s.problemSourceTimeout = 300 * time.Millisecond
			got, text, isErr := callAs[problemsResult](t, s, "pmm_problems", nil)
			require.False(t, isErr, text)
			assert.Equal(t, tc.want, got.Skipped)
			for _, skipped := range tc.want {
				assert.Contains(t, text, "Skipped: "+skipped.Source+" ("+skipped.Reason+")")
			}
			if tc.want[0].Source != sourceAlert {
				assert.Equal(t, []string{"alert shop-mysql: A fired"}, problemKeys(got.Problems), "the other sources still answer")
			}
		})
	}

	t.Run("Everything", func(t *testing.T) {
		t.Parallel()

		fake := problemsFake(t, nil)
		failWhen(fake, func(*http.Request) bool { return true })
		_, text, isErr := callAs[problemsResult](t, newQANService(t, fake, false), "pmm_problems", nil)
		assert.True(t, isErr)
		assertToolError(t, text, codePMMUnavailable, "")
	})
}

// TestProblemsAccessRoles pins that alerts and Advisor results, which PMM serves unfiltered, follow the caller's Access Roles.
func TestProblemsAccessRoles(t *testing.T) {
	t.Parallel()

	routes := func(on bool, up ...sample) map[string]fixture {
		return map[string]fixture{
			"GET " + settingsPath: {body: fmt.Appendf(nil, `{"settings":{"enable_access_control":%t}}`, on)},
			"GET " + rulesPath: {body: rulesBody(t,
				firingAlert{rule: "A", labels: labelsOf("svc-1", "shop-mysql"), activeAt: testNow},
				firingAlert{rule: "B", labels: labelsOf("svc-2", "shop-postgres"), activeAt: testNow},
				firingAlert{rule: "C", labels: map[string]string{"service_name": "shop-postgres"}, activeAt: testNow},
				firingAlert{rule: "D", labels: map[string]string{"node_name": "demo-node"}, activeAt: testNow},
				firingAlert{rule: "E", activeAt: testNow},
			)},
			"GET " + insightsPath:              {body: insightsBody(t, insight("c", "svc-2", "shop-postgres", insightFailed, 9))},
			vmQuery + " ?count by (service_id": {body: samplesBody(t, up...)},
			presentKey:                         {body: samplesBody(t, up...)},
		}
	}
	mysql := sample{labelsOf("svc-1", "shop-mysql"), "1"}
	postgres := sample{labelsOf("svc-2", "shop-postgres"), "1"}
	node := sample{map[string]string{"node_name": "demo-node"}, "1"}
	server := sample{map[string]string{}, "1"}
	all := []string{
		"advisor shop-postgres: c summary", "alert : E fired", "alert demo-node: D fired",
		"alert shop-postgres: C fired", "alert shop-mysql: A fired", "alert shop-postgres: B fired",
	}

	got, _ := callProblems(t, problemsFake(t, routes(false)), nil)
	assert.ElementsMatch(t, all, problemKeys(got.Problems), "access control is off")
	assert.Empty(t, got.Skipped)

	got, _ = callProblems(t, problemsFake(t, routes(true, mysql, postgres, node, server)), nil)
	assert.ElementsMatch(t, all, problemKeys(got.Problems), "a role that sees everything")
	assert.Empty(t, got.Skipped)

	got, text := callProblems(t, problemsFake(t, routes(true, mysql)), nil)
	assert.Equal(t, []string{"alert shop-mysql: A fired"}, problemKeys(got.Problems))
	assert.Equal(t, []skippedSource{{sourceAlert, skippedHidden}, {sourceAdvisor, skippedHidden}}, got.Skipped)
	assert.NotContains(t, text, "postgres")

	got, _ = callProblems(t, problemsFake(t, routes(true, mysql)), map[string]any{"service_name": "shop-mysql"})
	assert.Equal(t, []string{"alert shop-mysql: A fired"}, problemKeys(got.Problems))
	assert.Empty(t, got.Skipped, "what is hidden is not about this service")
}

func TestProblemsAlerts(t *testing.T) {
	t.Parallel()

	const template = `{"templates":[{"name":"t_down","summary":"Down","severity":"SEVERITY_CRITICAL","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"is_down"}]}`
	alert := firingAlert{rule: "A", labels: labelsOf("svc-1", "shop-mysql", "template_name", "t_down"), activeAt: testNow}
	routes := map[string]fixture{
		"GET " + rulesPath:     {body: rulesBody(t, alert)},
		"GET " + templatesPath: {body: []byte(template)},
		vmQuery + " ?is_down":  {body: samplesBody(t, sample{labelsOf("svc-1", "shop-mysql"), "1"}, sample{labelsOf("svc-2", "shop-postgres"), "1"})},
	}
	got, _ := callProblems(t, problemsFake(t, routes), nil)
	assert.Equal(t, []string{"health shop-postgres: Down", "alert shop-mysql: A fired"}, problemKeys(got.Problems), "the alert already says it")

	labels := map[string]string{"alertname": "A", "grafana_folder": "Alerts", ruleUIDLabel: "rule-000"}
	maps.Copy(labels, alert.labels)
	silenced := withRoutes(routes, map[string]fixture{
		"GET " + amAlertsPath: {body: mustJSON(t, []any{map[string]any{"labels": labels, "status": map[string]any{"state": "suppressed", "silencedBy": []string{"s1"}}}})},
		"GET " + silencesPath: {body: []byte(`[{"id":"s1","endsAt":"2026-09-15T00:00:00Z","status":{"state":"active"}}]`)},
	})
	got, _ = callProblems(t, problemsFake(t, silenced), nil)
	assert.Equal(t, []string{"health shop-postgres: Down"}, problemKeys(got.Problems), "neither the silenced alert nor its template")

	got, _ = callProblems(t, problemsFake(t, withRoutes(silenced, map[string]fixture{"GET " + amAlertsPath: failed})), nil)
	assert.Equal(t, []string{"health shop-postgres: Down", "alert shop-mysql: A fired"}, problemKeys(got.Problems), "alerts show while silences can't be read")
}

// serveInsights answers with the insights, newest first, of the status and service that a request asks for, size on a page.
func serveInsights(t *testing.T, fake *fakePMM, size int, insights ...map[string]any) {
	t.Helper()

	fake.handle(func(rw http.ResponseWriter, req *http.Request, _ []byte) bool {
		if req.URL.Path != insightsPath {
			return false
		}
		q := req.URL.Query()
		assert.Equal(t, testNow.Format(time.RFC3339Nano), q.Get("to"))
		assert.Equal(t, "1000", q.Get("page_size"))
		var found []map[string]any
		for _, in := range insights {
			if in["status"] == q.Get("status") && (q.Get("service_id") == "" || q.Get("service_id") == in["service_id"]) {
				found = append(found, in)
			}
		}
		slices.SortStableFunc(found, func(a, b map[string]any) int {
			return strings.Compare(b["checked_at"].(string), a["checked_at"].(string))
		})
		page, err := strconv.Atoi(q.Get("page_index"))
		if err != nil {
			t.Errorf("the page is not a number: %s", err)
		}
		pages := (len(found) + size - 1) / size
		from, to := min(page*size, len(found)), min((page+1)*size, len(found))
		fake.reply(rw, req, fixture{body: mustJSON(t, map[string]any{"total_pages": pages, "results": append([]map[string]any{}, found[from:to]...)})})
		return true
	})
}

func TestProblemsAdvisors(t *testing.T) {
	t.Parallel()

	mysql := func(check, status string, hour int) map[string]any {
		return insight(check, "svc-1", "shop-mysql", status, hour)
	}
	postgres := func(check, status string, hour int) map[string]any {
		return insight(check, "svc-2", "shop-postgres", status, hour)
	}
	finding := func(summary string, in map[string]any) map[string]any {
		in["summary"] = summary
		return in
	}
	cut := []skippedSource{{sourceAdvisor, skippedHistory}}

	for name, tc := range map[string]struct {
		insights []map[string]any
		size     int
		service  string
		want     []string
		skipped  []skippedSource
		requests int
	}{
		"LatestResult": {
			insights: []map[string]any{
				mysql("fixed", insightOK, 11), mysql("again", insightFailed, 10), mysql("fixed", insightFailed, 9), postgres("fixed", insightFailed, 9),
				mysql("again", insightOK, 8), postgres("fixed", insightOK, 7), finding("stale", mysql("again", insightFailed, 6)),
			},
			want: []string{"advisor shop-mysql: again summary", "advisor shop-postgres: fixed summary"}, requests: 2,
		},
		"EveryFindingOfTheRun": {
			insights: []map[string]any{
				finding("first", mysql("c", insightFailed, 10)), finding("second", mysql("c", insightFailed, 10)), finding("before", mysql("c", insightFailed, 9)),
			},
			want: []string{"advisor shop-mysql: first", "advisor shop-mysql: second"}, requests: 2,
		},
		"PassOnALaterPage": {
			insights: []map[string]any{mysql("a", insightOK, 11), mysql("b", insightOK, 10), mysql("c", insightOK, 9), mysql("c", insightFailed, 8)},
			size:     1, requests: 4,
		},
		"StopsAtTheOldestFailure": {
			insights: []map[string]any{
				mysql("a", insightOK, 11), mysql("c", insightFailed, 10), mysql("a", insightOK, 9), mysql("a", insightOK, 8), mysql("a", insightOK, 7),
			},
			size: 1, want: []string{"advisor shop-mysql: c summary"}, requests: 3,
		},
		"TooManyPasses": {
			insights: []map[string]any{
				mysql("a", insightOK, 11), mysql("b", insightFailed, 10), mysql("a", insightOK, 9), mysql("a", insightOK, 8), mysql("a", insightOK, 7),
				mysql("a", insightOK, 6), mysql("c", insightOK, 5), mysql("c", insightFailed, 4),
			},
			size: 1, want: []string{"advisor shop-mysql: b summary"}, skipped: cut, requests: 2 + maxInsightPages,
		},
		"TooManyFailures": {
			insights: []map[string]any{
				mysql("a", insightFailed, 11), mysql("a", insightFailed, 10), mysql("a", insightFailed, 9), mysql("a", insightFailed, 8),
				mysql("a", insightFailed, 7), mysql("b", insightFailed, 6),
			},
			size: 1, want: []string{"advisor shop-mysql: a summary"}, skipped: cut, requests: maxInsightPages + 1,
		},
		"RemovedService": {
			insights: []map[string]any{insight("c", "svc-gone", "old-mysql", insightFailed, 10), mysql("c", insightFailed, 9)},
			want:     []string{"advisor shop-mysql: c summary"}, requests: 2,
		},
		"OneService": {
			insights: []map[string]any{mysql("c", insightFailed, 10), postgres("c", insightFailed, 9)},
			service:  "shop-postgres", want: []string{"advisor shop-postgres: c summary"}, requests: 2,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := problemsFake(t, nil)
			serveInsights(t, fake, cmp.Or(tc.size, 100), tc.insights...)
			got, _ := callProblems(t, fake, map[string]any{"service_name": tc.service})
			assert.ElementsMatch(t, tc.want, problemKeys(got.Problems))
			assert.Equal(t, tc.skipped, got.Skipped)
			requests := fake.requestsTo(insightsPath)
			assert.Len(t, requests, tc.requests)
			if tc.service != "" {
				assert.Equal(t, "svc-2", queryOf(t, requests[0]).Get("service_id"))
			}
		})
	}

	t.Run("ServicesUnknown", func(t *testing.T) {
		t.Parallel()

		for name, present := range map[string]fixture{"Fails": failed, "Empty": {body: samplesBody(t)}} {
			fake := problemsFake(t, map[string]fixture{presentKey: present})
			serveInsights(t, fake, 100, insight("c", "svc-gone", "old-mysql", insightFailed, 10))
			got, _ := callProblems(t, fake, nil)
			assert.Equal(t, []string{"advisor old-mysql: c summary"}, problemKeys(got.Problems), name)
		}
	})
}

func TestAlertTemplateExpression(t *testing.T) {
	t.Parallel()

	query := func(expr string) []templateQuery { return []templateQuery{{RefID: "A", Expr: expr}} }
	math := func(expr string) []templateExpression {
		return []templateExpression{{RefID: "C", Type: "math", Expression: expr}}
	}
	for name, tc := range map[string]struct {
		template alertTemplate
		want     string
	}{
		"Plain":         {alertTemplate{Expr: " up == bool 0 "}, "up == bool 0"},
		"Condition":     {alertTemplate{Queries: query("up"), Expressions: math("$A > [[ .t ]]"), Condition: "C"}, "(up\n) > [[ .t ]]"},
		"OtherQuery":    {alertTemplate{Queries: query("up"), Expressions: math("$B > 1"), Condition: "C"}, ""},
		"OtherRef":      {alertTemplate{Queries: query("up"), Expressions: math("$A > 1"), Condition: "D"}, ""},
		"NoComparison":  {alertTemplate{Queries: query("up"), Expressions: math("$A"), Condition: "C"}, ""},
		"TwoReferences": {alertTemplate{Queries: query("up"), Expressions: math("$A > $B"), Condition: "C"}, ""},
		"NotMath":       {alertTemplate{Queries: query("up"), Expressions: []templateExpression{{RefID: "C", Type: "reduce", Expression: "$A > 1"}}, Condition: "C"}, ""},
		"TwoQueries":    {alertTemplate{Queries: append(query("up"), query("up")...), Expressions: math("$A > 1"), Condition: "C"}, ""},
		"ClickHouse": {
			alertTemplate{Queries: []templateQuery{{RefID: "A", Expr: "SELECT 1", Datasource: datasourceClickHouse}}, Expressions: math("$A > 1"), Condition: "C"}, "",
		},
	} {
		assert.Equal(t, tc.want, tc.template.expression(), name)
	}

	_, err := alertTemplate{}.fillParams("up > [[ .missing ]]")
	require.ErrorContains(t, err, "failed to fill expression placeholders")
	got, err := alertTemplate{Params: []templateParam{{Name: "t", Float: &struct {
		Default *float64 `json:"default"`
	}{new(1e6)}}}}.fillParams("up > [[ .t ]]")
	require.NoError(t, err)
	assert.Equal(t, "up > 1000000", got)
}

func TestProblemsHealth(t *testing.T) {
	t.Parallel()

	const templates = `{"templates":[
		{"name":"t_bool","summary":"Bool","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"bool_metric > bool [[ .t ]]",
		 "params":[{"name":"t","float":{"default":80}}]},
		{"name":"t_rows","summary":"Rows","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"rows_metric > [[ .t ]]",
		 "params":[{"name":"t","unit":"PARAM_UNIT_SECONDS","float":{"default":10}}]},
		{"name":"t_broken","summary":"Broken","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"broken_metric"},
		{"name":"t_missing","summary":"Missing","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN","expr":"missing_metric > [[ .t ]]"},
		{"name":"t_clickhouse","summary":"ClickHouse","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_BUILT_IN","condition":"C",
		 "queries":[{"ref_id":"A","expr":"SELECT 1","datasource":"DATASOURCE_TYPE_CLICKHOUSE"}],"expressions":[{"ref_id":"C","type":"math","expression":"$A > 1"}]},
		{"name":"t_mine","summary":"Mine","severity":"SEVERITY_WARNING","source":"TEMPLATE_SOURCE_USER_API","expr":"mine_metric"}]}`
	routes := map[string]fixture{
		"GET " + templatesPath:      {body: []byte(templates)},
		vmQuery + " ?bool_metric":   {body: samplesBody(t, sample{map[string]string{"node_name": "n1"}, "1"}, sample{map[string]string{"node_name": "n2"}, "0"})},
		vmQuery + " ?rows_metric":   {body: samplesBody(t, sample{labelsOf("svc-1", "shop-mysql", "table", "a"), "20"}, sample{labelsOf("svc-1", "shop-mysql", "table", "b"), "30"}, sample{labelsOf("svc-2", "shop-postgres"), "12"})},
		vmQuery + " ?broken_metric": {status: http.StatusUnprocessableEntity, body: []byte("cannot parse query\n")},
		vmQuery + " ?mine_metric":   {body: samplesBody(t, sample{map[string]string{"node_name": "n1"}, "1"})},
	}
	fake := problemsFake(t, routes)
	got, _ := callProblems(t, fake, nil)
	assert.Equal(t, []string{"health n1: Bool", "health shop-mysql: Rows", "health shop-postgres: Rows (12 s)"}, problemKeys(got.Problems))
	assert.Nil(t, got.Problems[0].Value)
	assert.Nil(t, got.Problems[1].Value, "two tables, no single value")
	assert.Equal(t, new(12.0), got.Problems[2].Value)
	assert.Equal(t, []skippedSource{{sourceHealth, "partly checked: 2 of 4 alert templates could not be evaluated"}}, got.Skipped)
	assert.Empty(t, queriesWith(fake, "mine_metric"), "only PMM's own templates are evaluated")
	assert.Len(t, queriesWith(fake, templateLabel), 4, "one query for all three, then one for each")

	for _, metric := range []string{"bool_metric", "rows_metric"} {
		routes[vmQuery+" ?"+metric] = failed
	}
	got, _ = callProblems(t, problemsFake(t, routes), nil)
	assert.Equal(t, []skippedSource{{sourceHealth, skippedFailed}}, got.Skipped)
}

func TestProblemsHealthBatches(t *testing.T) {
	t.Parallel()

	templates := make([]map[string]any, 0, templatesPerQuery+1)
	routes := map[string]fixture{}
	want := make([]string, 0, templatesPerQuery+1)
	for i := range templatesPerQuery + 1 {
		metric := fmt.Sprintf("metric_%02d", i)
		templates = append(templates, map[string]any{
			"name": metric, "summary": metric, "severity": "SEVERITY_WARNING", "source": templateBuiltIn, "expr": metric + " == bool 0 # a comment",
		})
		routes[vmQuery+" ?"+metric] = fixture{body: samplesBody(t, sample{map[string]string{"node_name": "n1"}, "1"})}
		want = append(want, "health n1: "+metric)
	}
	routes["GET "+templatesPath] = fixture{body: mustJSON(t, map[string]any{"templates": templates})}

	fake := problemsFake(t, routes)
	got, _ := callProblems(t, fake, nil)
	assert.Equal(t, want, problemKeys(got.Problems))
	assert.Empty(t, got.Skipped)
	assert.Len(t, queriesWith(fake, templateLabel), 2)

	routes[vmQuery+" ?metric_03"] = failed
	fake = problemsFake(t, routes)
	got, _ = callProblems(t, fake, nil)
	assert.Equal(t, want[templatesPerQuery:], problemKeys(got.Problems))
	assert.Equal(t, []skippedSource{{sourceHealth, "partly checked: 10 of 11 alert templates could not be evaluated"}}, got.Skipped)
	assert.Len(t, queriesWith(fake, templateLabel), 2, "a PMM that is down is not asked again for each template")
}

func TestProblemsSlowerQueries(t *testing.T) {
	t.Parallel()

	const sql = "SELECT a FROM t WHERE id = ?"
	services := problemReport(t, reportRow{load: 1}, reportRow{dimension: "shop-mysql", load: 1})
	total := reportRow{load: 1}

	for name, tc := range map[string]struct {
		recent, before reportRow
		listed         bool
	}{
		"Slower":         {reportRow{"Q", sql, 10, 0.01, 0.2}, reportRow{"Q", sql, 10, 0.01, 0.1}, true},
		"NotTwice":       {reportRow{"Q", sql, 10, 0.01, 0.19}, reportRow{"Q", sql, 10, 0.01, 0.1}, false},
		"FewCallsNow":    {reportRow{"Q", sql, 9, 0.01, 0.2}, reportRow{"Q", sql, 10, 0.01, 0.1}, false},
		"FewCallsBefore": {reportRow{"Q", sql, 10, 0.01, 0.2}, reportRow{"Q", sql, 9, 0.01, 0.1}, false},
		"LittleLoad":     {reportRow{"Q", sql, 10, 0.009, 0.2}, reportRow{"Q", sql, 10, 0.01, 0.1}, false},
		"New":            {reportRow{"Q", sql, 10, 0.01, 0.2}, reportRow{"P", sql, 10, 0.01, 0.1}, false},
		"NoTimeBefore":   {reportRow{"Q", sql, 10, 0.01, 0.2}, reportRow{"Q", sql, 10, 0.01, 0}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := problemsFake(t, nil)
			serveReports(t, fake, services, problemReport(t, total, tc.recent), problemReport(t, total, tc.before))
			got, _ := callProblems(t, fake, nil)
			assert.Empty(t, got.Skipped)
			if !tc.listed {
				assert.Empty(t, got.Problems)
				return
			}
			require.Len(t, got.Problems, 1)
			assert.Equal(t, "Q", got.Problems[0].QueryID)

			var bodies []qan_service.GetReportBody
			for _, r := range fake.requestsTo("/v1/qan/metrics:getReport") {
				var b qan_service.GetReportBody
				require.NoError(t, json.Unmarshal(r.body, &b))
				bodies = append(bodies, b)
			}
			require.Len(t, bodies, 3)
			assert.EqualValues(t, slowerServices, bodies[0].Limit)
			assert.True(t, time.Time(bodies[1].PeriodStartFrom).Equal(testNow.Add(-slowerRecent)))
			assert.True(t, time.Time(bodies[2].PeriodStartFrom).Equal(testNow.Add(-slowerRecent-slowerBaseline)))
			assert.True(t, time.Time(bodies[2].PeriodStartTo).Equal(testNow.Add(-slowerRecent)))
			assert.JSONEq(t, `[{"key":"queryid","value":["Q"]},{"key":"service_name","value":["shop-mysql"]}]`, string(mustJSON(t, bodies[2].Labels)))
		})
	}
}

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
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const insightsPath = "/v1/advisors/insights"

func problemsRoutes() map[string]fixture {
	return map[string]fixture{
		"GET " + rulesPath:      {file: "problems_alerts.json"},
		"GET " + insightsPath:   {file: "problems_insights.json"},
		"GET " + templatesPath:  {body: []byte(`{"templates":[]}`)},
		"POST " + qanReportPath: {file: "report_by_service_empty.json"},
	}
}

func callProblems(t *testing.T, routes map[string]fixture) (ProblemsResult, *fakePMM) {
	t.Helper()

	fake := newFakePMM(t, routes)
	got, text, isErr := callAs[ProblemsResult](t, newQANService(t, fake, false), "pmm_problems", nil)
	require.False(t, isErr, text)
	return got, fake
}

func problemsFrom(got ProblemsResult, source string) []Problem {
	var out []Problem
	for _, p := range got.Problems {
		if p.Source == source {
			out = append(out, p)
		}
	}
	return out
}

func TestProblemsAlertsOnlyFiring(t *testing.T) {
	t.Parallel()

	got, _ := callProblems(t, problemsRoutes())

	alerts := problemsFrom(got, "alert")
	require.Len(t, alerts, 1)
	p := alerts[0]
	assert.Equal(t, "critical", p.Severity)
	assert.Equal(t, "mysql-prod-01", p.Service)
	assert.Equal(t, "host-a", p.Node)
	assert.Equal(t, "Replication lag 340 s", p.What)
	require.NotNil(t, p.Since)
	assert.True(t, p.Since.Equal(time.Date(2026, 9, 14, 11, 0, 0, 0, time.UTC)))
	assert.Contains(t, p.URL, "mysql-lag")
}

func TestProblemsAdvisorsLatestPerCheckAndService(t *testing.T) {
	t.Parallel()

	got, fake := callProblems(t, problemsRoutes())

	advisors := problemsFrom(got, "advisor")
	require.Len(t, advisors, 2)
	byService := map[string]Problem{}
	for _, p := range advisors {
		byService[p.Service] = p
	}
	mysql := byService["mysql-prod-01"]
	require.NotNil(t, mysql.Since)
	assert.True(t, mysql.Since.Equal(time.Date(2026, 9, 14, 11, 0, 0, 0, time.UTC)))
	assert.Equal(t, "warning", mysql.Severity)
	assert.Equal(t, "MySQL 5.7 is outdated", mysql.What)
	assert.Equal(t, "pg_fsync", byService["pg-prod-01"].What)

	reqs := fake.requestsTo(insightsPath)
	require.Len(t, reqs, 1)
	assert.Contains(t, reqs[0].query, "status=ADVISOR_CHECK_RESULT_STATUS_FAILED")
	assert.Contains(t, reqs[0].query, "page_size=500")
}

func TestProblemsAdvisors403Skipped(t *testing.T) {
	t.Parallel()

	routes := problemsRoutes()
	routes["GET "+insightsPath] = fixture{file: "error_403.json", status: http.StatusForbidden}
	got, _ := callProblems(t, routes)

	assert.Equal(t, []string{"advisors"}, got.Skipped)
	require.Len(t, got.Problems, 1)
	assert.Equal(t, "alert", got.Problems[0].Source)
}

func TestProblemsOrder(t *testing.T) {
	t.Parallel()

	at := func(h int) *time.Time {
		v := time.Date(2026, 9, 14, h, 0, 0, 0, time.UTC)
		return &v
	}
	in := []Problem{
		{Severity: "warning", What: "w10", Since: at(10)},
		{Severity: "critical", What: "c09", Since: at(9)},
		{Severity: "notice", What: "n"},
		{Severity: "warning", What: "w11", Since: at(11)},
	}
	sortProblems(in)

	whats := make([]string, 0, len(in))
	for _, p := range in {
		whats = append(whats, p.What)
	}
	assert.Equal(t, []string{"c09", "w11", "w10", "n"}, whats)
}

func TestNormalizeSeverity(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"SEVERITY_ALERT":   "critical",
		"emergency":        "critical",
		"Critical":         "critical",
		"error":            "error",
		"SEVERITY_WARNING": "warning",
		"info":             "notice",
		"":                 "notice",
	} {
		assert.Equal(t, want, normalizeSeverity(in), in)
	}
}

func TestProblemsOrderTieBreaks(t *testing.T) {
	t.Parallel()

	in := []Problem{
		{Severity: "warning", Service: "b", Node: "a", What: "x"},
		{Severity: "warning", Service: "a", Node: "b", What: "x"},
		{Severity: "warning", Service: "a", Node: "a", What: "z"},
		{Severity: "warning", Service: "a", Node: "a", What: "y"},
	}
	sortProblems(in)

	keys := make([]string, 0, len(in))
	for _, p := range in {
		keys = append(keys, p.Service+p.Node+p.What)
	}
	assert.Equal(t, []string{"aay", "aaz", "abx", "bax"}, keys)
}

func TestProblemsAdvisorsKeepNodeScopedChecks(t *testing.T) {
	t.Parallel()

	body := `{"results":[
		{"check_name":"os_swap","summary":"Swap on a","node_name":"node-a","severity":"SEVERITY_WARNING","checked_at":"2026-09-14T10:00:00Z"},
		{"check_name":"os_swap","summary":"Swap on b","node_name":"node-b","severity":"SEVERITY_WARNING","checked_at":"2026-09-14T10:00:00Z"}]}`
	routes := problemsRoutes()
	routes["GET "+insightsPath] = fixture{body: []byte(body)}
	got, _ := callProblems(t, routes)

	advisors := problemsFrom(got, "advisor")
	require.Len(t, advisors, 2)
	assert.Equal(t, "node-a", advisors[0].Node)
	assert.Equal(t, "node-b", advisors[1].Node)
}

func TestProblemsAdvisorsLink(t *testing.T) {
	t.Parallel()

	got, _ := callProblems(t, problemsRoutes())

	for _, p := range problemsFrom(got, "advisor") {
		assert.Equal(t, "https://pmm.example.com/pmm-ui/advisors/insights", p.URL)
	}
}

func TestAdvisorsURLRelativeWithoutBase(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/pmm-ui/advisors/insights", advisorsURL(""))
	assert.Equal(t, "https://h/pmm-ui/advisors/insights", advisorsURL("https://h/"))
}

// problemsWithin calls Problems as the test caller with a parent context that ends after parentTimeout.
func problemsWithin(t *testing.T, routes map[string]fixture, sourceTimeout, parentTimeout time.Duration) (ProblemsResult, error) {
	t.Helper()

	s := newQANService(t, newFakePMM(t, routes), false)
	s.problemSourceTimeout = sourceTimeout
	ctx, cancel := context.WithTimeout(t.Context(), parentTimeout)
	defer cancel()
	return s.Problems(ctx, http.Header{"Authorization": {testToken}})
}

func TestProblemsSlowSourceSkipped(t *testing.T) {
	t.Parallel()

	routes := problemsRoutes()
	routes["GET "+templatesPath] = fixture{block: true}
	routes["GET "+insightsPath] = fixture{file: "error_403.json", status: http.StatusForbidden}
	got, err := problemsWithin(t, routes, 100*time.Millisecond, 10*time.Second)

	require.NoError(t, err)
	assert.Equal(t, []string{"health", "advisors"}, got.Skipped)
	require.Len(t, got.Problems, 1)
	assert.Equal(t, "alert", got.Problems[0].Source)
	assert.Equal(t, "mysql-prod-01", got.Problems[0].Service)
}

func TestProblemsParentDeadline(t *testing.T) {
	t.Parallel()

	routes := problemsRoutes()
	routes["POST "+qanReportPath] = fixture{block: true}
	got, err := problemsWithin(t, routes, 10*time.Second, 100*time.Millisecond)

	require.Error(t, err)
	assert.Equal(t, ProblemsResult{}, got)
}

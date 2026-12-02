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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const qanReportPath = "/v1/qan/metrics:getReport"

// qanProblemsFake routes the services report, and the recent and baseline reports of a service by their window.
func qanProblemsFake(t *testing.T, services string) *fakePMM {
	t.Helper()

	return qanProblemsFakeRecent(t, services, readFixture(t, "problems_qan_recent.json"))
}

// qanProblemsFakeRecent is qanProblemsFake with the given recent report.
func qanProblemsFakeRecent(t *testing.T, services string, recent []byte) *fakePMM {
	t.Helper()

	fake := newFakePMM(t, problemsRoutes())
	fake.handle(func(rw http.ResponseWriter, req *http.Request, body []byte) bool {
		if req.URL.Path != qanReportPath {
			return false
		}
		var b qan_service.GetReportBody
		require.NoError(t, json.Unmarshal(body, &b))
		out := readFixture(t, services)
		if b.GroupBy == groupByQuery {
			out = readFixture(t, "problems_qan_base.json")
			if time.Time(b.PeriodStartTo).Equal(testNow) {
				out = recent
			}
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write(out)
		return true
	})
	return fake
}

func callQANProblems(t *testing.T, fake *fakePMM) ProblemsResult {
	t.Helper()

	got, text, isErr := callAs[ProblemsResult](t, newQANService(t, fake, false), "pmm_problems", nil)
	require.False(t, isErr, text)
	return got
}

func TestProblemsQANRegression(t *testing.T) {
	t.Parallel()

	fake := qanProblemsFake(t, "problems_qan_services.json")
	got := callQANProblems(t, fake)

	assert.Empty(t, got.Skipped)
	qan := problemsFrom(got, "qan")
	require.Len(t, qan, 1)
	p := qan[0]
	assert.Equal(t, "warning", p.Severity)
	assert.Equal(t, "mysql-prod-01", p.Service)
	assert.Nil(t, p.Since)
	assert.Contains(t, p.What, "4.2× slower than the previous hour")
	assert.Contains(t, p.What, "SELECT id, total FROM orders WHERE customer_id = ? AND statu…")
	assert.Contains(t, p.URL, "filter_by=q1")

	var services, recent, base int
	for _, r := range fake.requestsTo(qanReportPath) {
		b := unmarshalBody[qan_service.GetReportBody](t, r)
		switch {
		case b.GroupBy == "service_name":
			services++
			assert.EqualValues(t, 10, b.Limit)
			assert.Equal(t, "-load", b.OrderBy)
		case time.Time(b.PeriodStartTo).Equal(testNow):
			recent++
			assert.True(t, time.Time(b.PeriodStartFrom).Equal(testNow.Add(-qanRecent)))
		default:
			base++
			assert.True(t, time.Time(b.PeriodStartFrom).Equal(testNow.Add(-qanRecent-qanBaseline)))
		}
		if b.GroupBy == groupByQuery {
			assert.EqualValues(t, 50, b.Limit)
			require.Len(t, b.Labels, 1)
			assert.Equal(t, "service_name", b.Labels[0].Key)
			assert.Equal(t, []string{"mysql-prod-01"}, b.Labels[0].Value)
		}
	}
	assert.Equal(t, []int{1, 1, 1}, []int{services, recent, base})
}

func TestProblemsQANLoadShare(t *testing.T) {
	t.Parallel()

	recent := func(total, load string) []byte {
		return []byte(`{"rows":[` +
			`{"rank":0,"dimension":"","fingerprint":"","num_queries":100,"load":` + total + `,"metrics":{}},` +
			`{"rank":1,"dimension":"q1","fingerprint":"SELECT 1","num_queries":30,"load":` + load + `,"metrics":{"query_time":{"stats":{"avg":0.42}}}}]}`)
	}

	for name, tc := range map[string]struct {
		total, load string
		listed      bool
	}{
		"below one percent":       {"1", "0.0099", false},
		"exactly one percent":     {"1", "0.01", true},
		"above one percent":       {"1", "0.5", true},
		"zero total load":         {"0", "0", false},
		"load without total load": {"0", "0.5", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := callQANProblems(t, qanProblemsFakeRecent(t, "problems_qan_services.json", recent(tc.total, tc.load)))

			assert.Empty(t, got.Skipped)
			qan := problemsFrom(got, "qan")
			if !tc.listed {
				assert.Empty(t, qan)
				return
			}
			require.Len(t, qan, 1)
			assert.Contains(t, qan[0].What, "4.2× slower than the previous hour")
		})
	}
}

func TestProblemsQANNoData(t *testing.T) {
	t.Parallel()

	got := callQANProblems(t, qanProblemsFake(t, "report_by_service_empty.json"))

	assert.Empty(t, got.Skipped)
	assert.Empty(t, problemsFrom(got, "qan"))
}

func TestProblemsQANFailureSkipped(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, problemsRoutes())
	fake.handle(func(rw http.ResponseWriter, req *http.Request, _ []byte) bool {
		if req.URL.Path != qanReportPath {
			return false
		}
		rw.WriteHeader(http.StatusInternalServerError)
		_, _ = rw.Write(readFixture(t, "error_500.json"))
		return true
	})
	got := callQANProblems(t, fake)

	assert.Equal(t, []string{"qan"}, got.Skipped)
	assert.NotEmpty(t, problemsFrom(got, "alert"))
}

func TestTruncate(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "abc", truncate("abc", 3))
	assert.Equal(t, "ab…", truncate("abcd", 2))
	assert.Equal(t, "éé…", truncate("ééé", 2))
}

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

package aiagents

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	maxOverviewHours = 24 * 30
	topAgents        = 5
	hourBucketsUpTo  = 48
)

const seriesSpansSQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {step} SECOND)) AS t,
       uniqExact(TraceId) AS runs, uniqExactIf(TraceId, StatusCode = 'Error') AS errors,
       sum(toFloat64OrZero(SpanAttributes['gen_ai.usage.cost'])) AS cost
FROM otel.otel_traces
WHERE {range} AND ` + genAISpans + `
  AND ServiceName NOT IN {exclude} AND NOT startsWith(ServiceName, 'llm-gateway')
GROUP BY t`

const seriesGatewaySQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {step} SECOND)) AS t, 0 AS runs, 0 AS errors,
       sum(toFloat64OrZero(SpanAttributes['gen_ai.cost.total_cost'])) AS cost
FROM otel.otel_traces
WHERE {range} AND startsWith(ServiceName, 'llm-gateway') AND SpanName = 'litellm_request'
GROUP BY t`

const seriesClaudeCodeSQL = `
SELECT toUnixTimestamp(toStartOfInterval(TimeUnix, INTERVAL {step} SECOND)) AS t, 0 AS runs, 0 AS errors,
       sum(Value) AS cost
FROM otel.otel_metrics_sum
WHERE {mrange} AND MetricName = 'claude_code.cost.usage'
GROUP BY t`

// SeriesPoint is one bucket of a time series.
type SeriesPoint struct {
	T       string  `json:"t"`
	CostUSD float64 `json:"cost_usd"`
	Runs    int64   `json:"runs"`
	Errors  int64   `json:"errors"`
}

// bucketStep is one hour up to two days, else one day, so charts keep a readable number of bars.
func bucketStep(hours int) time.Duration {
	if hours <= hourBucketsUpTo {
		return time.Hour
	}
	return 24 * time.Hour //nolint:mnd
}

// mergeSeries adds up the rows of every source per bucket and fills the buckets without data with zeros.
func mergeSeries(from, to time.Time, step time.Duration, rows []chRow) []SeriesPoint {
	byT := map[int64]*SeriesPoint{}
	for _, r := range rows {
		t := int64(r.f("t"))
		p, ok := byT[t]
		if !ok {
			p = &SeriesPoint{}
			byT[t] = p
		}
		p.Runs += int64(r.f("runs"))
		p.Errors += int64(r.f("errors"))
		p.CostUSD += r.f("cost")
	}
	out := []SeriesPoint{}
	for t := from.UTC().Truncate(step); t.Before(to); t = t.Add(step) {
		p := SeriesPoint{T: rfc3339(t)}
		if v, ok := byT[t.Unix()]; ok {
			p.Runs, p.Errors, p.CostUSD = v.Runs, v.Errors, round4(v.CostUSD)
		}
		out = append(out, p)
	}
	return out
}

func (s *Service) series(ctx context.Context, from, to time.Time, step time.Duration) []SeriesPoint {
	r := windowReplacer(from, to)
	stepSec := strconv.FormatInt(int64(step.Seconds()), 10)
	var rows []chRow
	for _, q := range []string{seriesSpansSQL, seriesGatewaySQL, seriesClaudeCodeSQL} {
		res, err := queryClickHouse(ctx, s.otel, strings.ReplaceAll(r.Replace(q), "{step}", stepSec))
		if err != nil {
			s.l.Warnf("Overview series: %v.", err)
			continue
		}
		rows = append(rows, res...)
	}
	return mergeSeries(from, to, step, rows)
}

// TopAgent is one of the busiest agents of the overview.
type TopAgent struct {
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Runs      int64   `json:"runs"`
	CostUSD   float64 `json:"cost_usd"`
	ErrorRate float64 `json:"error_rate"`
}

// overviewTotals is the inventory summed up.
type overviewTotals struct {
	counts                  map[string]int
	runs, errors            int64
	cost, gateway, reported float64
	top                     []TopAgent
}

// sumInventory sums the inventory: agent counts, runs, errors, cost by source and the busiest agents.
func sumInventory(inv []InventoryAgent) overviewTotals {
	t := overviewTotals{counts: map[string]int{kindGoverned: 0, kindObserved: 0, statusBlocked: 0}, top: []TopAgent{}}
	for _, a := range inv {
		t.counts[a.Kind]++
		if a.Status == statusBlocked {
			t.counts[statusBlocked]++
		}
		t.runs += a.Runs
		t.errors += a.Errors
		t.cost += a.CostUSD
		t.gateway += a.CostGatewayUSD
		t.reported += a.CostReportedUSD
		if a.Runs > 0 || a.CostUSD > 0 {
			t.top = append(t.top, TopAgent{Name: a.Name, Kind: a.Kind, Runs: a.Runs, CostUSD: a.CostUSD, ErrorRate: a.ErrorRate})
		}
	}
	sort.SliceStable(t.top, func(i, j int) bool {
		if t.top[i].Runs != t.top[j].Runs {
			return t.top[i].Runs > t.top[j].Runs
		}
		return t.top[i].CostUSD > t.top[j].CostUSD
	})
	if len(t.top) > topAgents {
		t.top = t.top[:topAgents]
	}
	t.cost, t.gateway, t.reported = round4(t.cost), round4(t.gateway), round4(t.reported)
	return t
}

func (s *Service) overview(w http.ResponseWriter, r *http.Request, _ []string) {
	hours := 24
	v, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err == nil {
		hours = max(1, min(v, maxOverviewHours))
	}
	ctx := r.Context()
	to := time.Now()
	from := to.Add(-time.Duration(hours) * time.Hour)
	inv, err := s.inventoryWindow(ctx, from, to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tot := sumInventory(inv)
	firing, err := models.ListAIAgentAlerts(s.db.Querier, true, maxAlerts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pending, err := models.PendingAIAgentApprovals(s.db.Querier)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var pendingTotal int
	for _, n := range pending {
		pendingTotal += n
	}
	_, totals, err := s.DataActions(ctx, hours, "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"window_hours": hours,
		"agents": map[string]int{
			"governed": tot.counts[kindGoverned], "observed": tot.counts[kindObserved], "blocked": tot.counts[statusBlocked],
		},
		"runs": tot.runs, "errors": tot.errors, "cost_usd": tot.cost,
		"cost_gateway_usd": tot.gateway, "cost_reported_usd": tot.reported,
		"firing_alerts": len(firing), "pending_approvals": pendingTotal,
		"data_actions": map[string]int{"reads": totals.Reads, "writes": totals.Writes + totals.DDL},
		"series":       s.series(ctx, from, to, bucketStep(hours)),
		"top_agents":   tot.top,
	})
}

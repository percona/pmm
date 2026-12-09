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
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/percona/pmm/managed/models"
)

// Services that are part of the stack itself, not agents; "seed" loads the demo's help center. Any service named
// llm-gateway* is left out too: a LiteLLM proxy writes GenAI client spans for the calls it forwards.
var notAgents = []string{"llm-gateway", "pmm-agent-governance", "agent-platform", "seed"}

// The scripted demo agents the governed ones replaced.
var legacyAgents = []string{"rag-assistant", "sql-analyst", "claude-code"}

// pmm-agent tags its own SQL with agent='<component>' too (pgstatmonitor, connectionchecker, ...): those are PMM, not AI.
var pmmComponents = []string{"pgstat", "connectionchecker", "serviceinfobroker", "mysql", "mongo", "postgres", "pmm"}

const maxObservedDays = 30

const observedTracesSQL = `
SELECT ServiceName AS name, 'traces' AS source, count() AS events,
       toUnixTimestamp(min(Timestamp)) AS first_seen, toUnixTimestamp(max(Timestamp)) AS last_seen,
       if(countIf(SpanName LIKE 'invoke_agent%') > 0, 'OpenTelemetry GenAI agent', 'OpenTelemetry GenAI client') AS kind
FROM otel.otel_traces
WHERE Timestamp > now() - INTERVAL {days} DAY
  AND (SpanName LIKE 'invoke_agent%' OR SpanAttributes['gen_ai.operation.name'] != '')
  AND ServiceName NOT IN {exclude} AND NOT startsWith(ServiceName, 'llm-gateway')
GROUP BY name`

const observedMetricsSQL = `
SELECT ServiceName AS name, 'metrics' AS source, count() AS events,
       toUnixTimestamp(min(TimeUnix)) AS first_seen, toUnixTimestamp(max(TimeUnix)) AS last_seen,
       if(countIf(MetricName LIKE 'claude_code.%') > 0, 'Claude Code', 'OpenTelemetry GenAI metrics') AS kind
FROM otel.otel_metrics_sum
WHERE TimeUnix > now() - INTERVAL {days} DAY AND (MetricName LIKE 'claude_code.%' OR MetricName LIKE 'gen_ai.%')
  AND ServiceName NOT IN {exclude} AND NOT startsWith(ServiceName, 'llm-gateway')
GROUP BY name`

const observedQANSQL = `
SELECT labels.value[indexOf(labels.key, 'agent')] AS name, 'qan' AS source, sum(num_queries) AS events,
       toUnixTimestamp(min(period_start)) AS first_seen, toUnixTimestamp(max(period_start)) AS last_seen,
       'SQL tagged agent=' AS kind
FROM pmm.metrics
WHERE period_start > now() - INTERVAL {days} DAY AND has(labels.key, 'agent')
GROUP BY name`

// ObservedAgent is an agent PMM sees in its telemetry (traces, OTLP metrics, QAN tags) but does not govern.
type ObservedAgent struct {
	Name string `json:"name"`
	// Sources are traces, metrics or qan.
	Sources []string `json:"sources"`
	// Kinds say what the telemetry shows it is: "Claude Code", "OpenTelemetry GenAI agent", ...
	Kinds     []string `json:"kinds"`
	Events    int64    `json:"events"`
	FirstSeen float64  `json:"first_seen"`
	LastSeen  float64  `json:"last_seen"`
}

// Observed returns the agents seen in the last days (1 to 30) that PMM does not govern, most recently seen first.
// Nothing is stored: an agent shows up as soon as it sends data and drops out with the retention.
func (s *Service) Observed(ctx context.Context, days int) ([]ObservedAgent, error) {
	days = max(1, min(days, maxObservedDays))
	quoted := make([]string, len(notAgents))
	for i, n := range notAgents {
		quoted[i] = "'" + n + "'"
	}
	r := strings.NewReplacer("{days}", strconv.Itoa(days), "{exclude}", "("+strings.Join(quoted, ", ")+")")
	sources := []struct {
		name string
		db   *sql.DB
		sql  string
	}{
		{"traces", s.otel, observedTracesSQL},
		{"metrics", s.otel, observedMetricsSQL},
		{"QAN", s.qan, observedQANSQL},
	}
	var rows []chRow
	var errs []error
	for _, q := range sources {
		res, err := queryClickHouse(ctx, q.db, r.Replace(q.sql))
		if err != nil {
			s.l.Warnf("Observed agents: %s unavailable: %v.", q.name, err)
			errs = append(errs, fmt.Errorf("%s: %w", q.name, err))
			continue
		}
		rows = append(rows, res...)
	}
	if len(errs) == len(sources) {
		return nil, errors.Join(errs...)
	}
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil, err
	}
	governed := map[string]bool{}
	for _, a := range agents {
		governed[a.Name] = true
	}
	return observedAgents(rows, governed), nil
}

// observedAgents merges the rows of each source by agent name, leaving out governed agents and the stack itself.
func observedAgents(rows []chRow, governed map[string]bool) []ObservedAgent {
	skip := func(name, source string) bool {
		if name == "" || governed[name] || slices.Contains(notAgents, name) || slices.Contains(legacyAgents, name) {
			return true
		}
		if source == "qan" {
			for _, p := range pmmComponents {
				if strings.HasPrefix(name, p) {
					return true
				}
			}
		}
		return false
	}
	var order []string
	byName := map[string]*ObservedAgent{}
	for _, r := range rows {
		name, source := r.str("name"), r.str("source")
		if skip(name, source) {
			continue
		}
		a, ok := byName[name]
		if !ok {
			a = &ObservedAgent{Name: name, Sources: []string{}, Kinds: []string{}, FirstSeen: r.f("first_seen"), LastSeen: r.f("last_seen")}
			byName[name] = a
			order = append(order, name)
		}
		a.Sources = append(a.Sources, source)
		if kind := r.str("kind"); !slices.Contains(a.Kinds, kind) {
			a.Kinds = append(a.Kinds, kind)
		}
		a.Events += int64(r.f("events"))
		a.FirstSeen = min(a.FirstSeen, r.f("first_seen"))
		a.LastSeen = max(a.LastSeen, r.f("last_seen"))
	}
	out := make([]ObservedAgent, 0, len(order))
	for _, n := range order {
		out = append(out, *byName[n])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out
}

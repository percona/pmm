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
	"strconv"
	"strings"
	"time"
)

const maxUsageDays = 90

// Claude Code sends user.email only for a Claude account login; with an API key the setup adds it as a resource
// attribute. Without either, the person is unknown: "" here, left out of people but counted in the totals.
const (
	ccUser = `if(Attributes['user.email'] != '', Attributes['user.email'], ResourceAttributes['user.email'])`
	ccTeam = `ResourceAttributes['team']`
	ccRepo = `ResourceAttributes['repo']`
	ccFrom = `FROM otel.otel_metrics_sum WHERE MetricName LIKE 'claude_code.%' AND {mrange}`
	ccLogs = `FROM otel.logs WHERE Timestamp >= fromUnixTimestamp({from}) AND Timestamp < fromUnixTimestamp({to})`
	ccEv   = `LogAttributes['event.name']`
)

func ccSum(metric, cond string) string {
	if cond != "" {
		cond = " AND " + cond
	}
	return "sumIf(Value, MetricName = 'claude_code." + metric + "'" + cond + ")"
}

var usageQueries = map[string]string{
	"people": `SELECT ` + ccUser + ` AS user, any(` + ccTeam + `) AS team,
  uniqExactIf(Attributes['session.id'], Attributes['session.id'] != '') AS sessions,
  ` + ccSum("cost.usage", "") + ` AS cost_usd, ` + ccSum("token.usage", "") + ` AS tokens,
  ` + ccSum("lines_of_code.count", "Attributes['type'] = 'added'") + ` AS lines_added,
  ` + ccSum("commit.count", "") + ` AS commits, ` + ccSum("active_time.total", "") + ` / 60 AS active_minutes
  ` + ccFrom + ` GROUP BY user HAVING user != '' ORDER BY cost_usd DESC LIMIT 500`,
	"totals": `SELECT ` + ccSum("cost.usage", "") + ` AS cost_usd, uniqExactIf(Attributes['session.id'], Attributes['session.id'] != '') AS sessions,
  uniqExactIf(` + ccUser + `, ` + ccUser + ` != '') AS people, countIf(` + ccUser + ` = '' AND MetricName = 'claude_code.cost.usage') > 0 AS unknown_people
  ` + ccFrom,
	"teams": `SELECT ` + ccTeam + ` AS team, uniqExactIf(` + ccUser + `, ` + ccUser + ` != '') AS people, ` + ccSum("cost.usage", "") + ` AS cost_usd
  ` + ccFrom + ` GROUP BY team ORDER BY cost_usd DESC LIMIT 200`,
	"repos": `SELECT ` + ccRepo + ` AS repo, uniqExactIf(` + ccUser + `, ` + ccUser + ` != '') AS people, ` + ccSum("cost.usage", "") + ` AS cost_usd
  ` + ccFrom + ` GROUP BY repo ORDER BY cost_usd DESC LIMIT 200`,
	"series": `SELECT toUnixTimestamp(toStartOfInterval(TimeUnix, INTERVAL {step} SECOND)) AS t,
  ` + ccSum("cost.usage", "") + ` AS cost_usd, uniqExactIf(Attributes['session.id'], Attributes['session.id'] != '') AS sessions
  ` + ccFrom + ` GROUP BY t ORDER BY t`,
	"models": `SELECT Attributes['model'] AS model, sum(Value) AS cost_usd
  FROM otel.otel_metrics_sum WHERE MetricName = 'claude_code.cost.usage' AND {mrange} AND Attributes['model'] != ''
  GROUP BY model ORDER BY cost_usd DESC LIMIT 50`,
	"tools": `SELECT LogAttributes['tool_name'] AS name, count() AS calls ` + ccLogs + `
  AND ` + ccEv + ` = 'tool_result' AND LogAttributes['tool_name'] != '' GROUP BY name ORDER BY calls DESC LIMIT 50`,
	"skills": `SELECT LogAttributes['skill.name'] AS name, count() AS calls ` + ccLogs + `
  AND ` + ccEv + ` = 'skill_activated' AND LogAttributes['skill.name'] != '' GROUP BY name ORDER BY calls DESC LIMIT 50`,
	"mcp": `SELECT if(LogAttributes['mcp_server_name'] != '', LogAttributes['mcp_server_name'],
    splitByString('__', LogAttributes['tool_name'])[2]) AS name, count() AS calls ` + ccLogs + `
  AND ` + ccEv + ` = 'tool_result' AND (startsWith(LogAttributes['tool_name'], 'mcp__') OR LogAttributes['mcp_server_name'] != '')
  GROUP BY name ORDER BY calls DESC LIMIT 50`,
}

// usageTotals is the cost, sessions and known people of every coding agent session, people without an e-mail too.
func usageTotals(rows []chRow) map[string]any {
	var r chRow
	if len(rows) > 0 {
		r = rows[0]
	}
	return map[string]any{
		"cost_usd": round4(r.f("cost_usd")), "sessions": int64(r.f("sessions")), "people": int64(r.f("people")),
		"unknown_people": r.f("unknown_people") > 0,
	}
}

// usageRows turns query rows into JSON objects with the given numeric and text columns.
func usageRows(rows []chRow, text []string, ints []string, floats []string) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		m := map[string]any{}
		for _, k := range text {
			m[k] = r.str(k)
		}
		for _, k := range ints {
			m[k] = int64(r.f(k))
		}
		for _, k := range floats {
			m[k] = round4(r.f(k))
		}
		out = append(out, m)
	}
	return out
}

// Usage returns how coding agents (Claude Code) were used in the last days, by person, team and repository.
func (s *Service) Usage(ctx context.Context, days int) map[string]any {
	to := time.Now()
	from := to.Add(-time.Duration(days) * 24 * time.Hour)
	step := bucketStep(days * 24) //nolint:mnd
	r := windowReplacer(from, to)
	extra := strings.NewReplacer("{from}", strconv.FormatInt(from.Unix(), 10), "{to}", strconv.FormatInt(to.Unix(), 10),
		"{step}", strconv.FormatInt(int64(step.Seconds()), 10))
	rows := map[string][]chRow{}
	for name, q := range usageQueries {
		res, err := queryClickHouse(ctx, s.otel, extra.Replace(r.Replace(q)))
		if err != nil {
			s.l.Warnf("Coding agent usage: %s unavailable: %v.", name, err)
		}
		rows[name] = res
	}
	byT := map[int64]chRow{}
	for _, row := range rows["series"] {
		byT[int64(row.f("t"))] = row
	}
	series := []map[string]any{}
	for t := from.UTC().Truncate(step); t.Before(to); t = t.Add(step) {
		row := byT[t.Unix()]
		series = append(series, map[string]any{"t": rfc3339(t), "cost_usd": round4(row.f("cost_usd")), "sessions": int64(row.f("sessions"))})
	}
	return map[string]any{
		"days":   days,
		"totals": usageTotals(rows["totals"]),
		"people": usageRows(rows["people"], []string{"user", "team"}, []string{"sessions", "tokens", "lines_added", "commits"}, []string{"cost_usd", "active_minutes"}),
		"teams":  usageRows(rows["teams"], []string{"team"}, []string{"people"}, []string{"cost_usd"}),
		"repos":  usageRows(rows["repos"], []string{"repo"}, []string{"people"}, []string{"cost_usd"}),
		"series": series,
		"models": usageRows(rows["models"], []string{"model"}, nil, []string{"cost_usd"}),
		"tools":  usageRows(rows["tools"], []string{"name"}, []string{"calls"}, nil),
		"skills": usageRows(rows["skills"], []string{"name"}, []string{"calls"}, nil),
		"mcp":    usageRows(rows["mcp"], []string{"name"}, []string{"calls"}, nil),
	}
}

func (s *Service) usage(w http.ResponseWriter, r *http.Request, _ []string) {
	days := 30
	v, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err == nil {
		days = max(1, min(v, maxUsageDays))
	}
	writeJSON(w, http.StatusOK, s.Usage(r.Context(), days))
}

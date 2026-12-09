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

//nolint:mnd // the thresholds are the Python prototype's tuned values, kept literal so both read alike
package aiagents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/utils/sqlrows"
)

const agentSQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {b} SECOND)) AS t, ServiceName AS ent, count() AS n,
       countIf(StatusCode = 'Error') AS err, quantile(0.95)(Duration) / 1e6 AS p95,
       countIf(SpanAttributes['support.escalated'] != '') AS esc_n,
       countIf(SpanAttributes['support.escalated'] = 'true') AS esc,
       countIf(SpanAttributes['rag.retrieval_hit_rate'] != '') AS hit_n,
       sumIf(toFloat64OrZero(SpanAttributes['rag.retrieval_hit_rate']), SpanAttributes['rag.retrieval_hit_rate'] != '') AS hit_sum,
       groupUniqArray(SpanAttributes['agent.prompt_version']) AS pvs,
       topKIf(1)(substring(StatusMessage, 1, 160), StatusCode = 'Error') AS top_err
FROM otel.otel_traces
WHERE SpanName LIKE 'invoke_agent%' AND {range}
GROUP BY t, ent ORDER BY t`

const gatewaySQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {b} SECOND)) AS t,
       if(SpanAttributes['litellm.model_group'] != '', concat('model:', SpanAttributes['litellm.model_group']),
          concat('mcp:', splitByChar('-', replaceOne(SpanAttributes['gen_ai.request.model'], 'MCP: ', ''))[1])) AS ent,
       count() AS n, countIf(StatusCode = 'Error' AND NOT {refused}) AS err, quantile(0.95)(Duration) / 1e6 AS p95,
       topKIf(1)(substring(StatusMessage, 1, 160), StatusCode = 'Error' AND NOT {refused}) AS top_err
FROM otel.otel_traces
WHERE ServiceName = 'llm-gateway' AND SpanName = 'litellm_request' AND {range}
  AND (SpanAttributes['litellm.model_group'] != '' OR startsWith(SpanAttributes['gen_ai.request.model'], 'MCP: '))
GROUP BY t, ent ORDER BY t`

// Refusals are the gateway doing its job (budget, block), not a failing model; they count against the key's agent.
const refusedSQL = `(positionCaseInsensitive(StatusMessage, 'budget') > 0 OR positionCaseInsensitive(StatusMessage, 'blocked') > 0` +
	` OR positionCaseInsensitive(StatusMessage, 'Authentication Error') > 0)`

const keysSQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {b} SECOND)) AS t,
       SpanAttributes['metadata.user_api_key_alias'] AS ent, count() AS n,
       countIf(StatusCode = 'Error' AND {refused}) AS refused,
       countIf(StatusCode = 'Error' AND positionCaseInsensitive(StatusMessage, 'budget') > 0) AS budget,
       topKIf(1)(substring(StatusMessage, 1, 160), StatusCode = 'Error' AND {refused}) AS top_err
FROM otel.otel_traces
WHERE ServiceName = 'llm-gateway' AND SpanName = 'litellm_request' AND {range}
  AND SpanAttributes['metadata.user_api_key_alias'] != ''
GROUP BY t, ent ORDER BY t`

const sqlEvalSQL = `
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL {b} SECOND)) AS t, LogAttributes['agent'] AS ent,
       count() AS n, avg(toFloat64OrZero(LogAttributes['score'])) AS score,
       groupUniqArray(LogAttributes['prompt_version']) AS pvs
FROM otel.logs WHERE LogAttributes['event.name'] = 'sql.eval' AND {range}
GROUP BY t, ent ORDER BY t`

// A new prompt version that writes worse SQL than the old ones is a cause on its own, even when the scores over time
// are too noisy for a change point.
const versionsSQL = `
SELECT LogAttributes['agent'] AS ent, LogAttributes['prompt_version'] AS pv, count() AS n,
       avg(toFloat64OrZero(LogAttributes['score'])) AS mean, varPop(toFloat64OrZero(LogAttributes['score'])) AS var,
       toUnixTimestamp(min(Timestamp)) AS first, toUnixTimestamp(max(Timestamp)) AS last
FROM otel.logs WHERE LogAttributes['event.name'] = 'sql.eval' AND LogAttributes['prompt_version'] != '' AND {range}
GROUP BY ent, pv`

const recallSQL = `
SELECT toUnixTimestamp(Timestamp) AS t, toFloat64OrZero(LogAttributes['recall_at_10']) AS recall,
       LogAttributes['ef_search'] AS ef, LogAttributes['index_present'] AS idx
FROM otel.logs WHERE LogAttributes['event.name'] = 'vector.recall' AND {range}
ORDER BY t`

const changesSQL = `
SELECT toUnixTimestamp64Milli(Timestamp) / 1000 AS t, LogAttributes['event.name'] AS ev, LogAttributes['agent'] AS agent,
       LogAttributes['action'] AS action, LogAttributes['actor'] AS actor, LogAttributes['result'] AS result,
       LogAttributes['tool'] AS tool,
       LogAttributes['detail'] AS detail, LogAttributes['database'] AS db, LogAttributes['kind'] AS kind,
       LogAttributes['object'] AS obj, LogAttributes['change'] AS chg, LogAttributes['old'] AS old, LogAttributes['new'] AS new
FROM otel.logs
WHERE {range} AND ((LogAttributes['event.name'] = 'agent.audit' AND LogAttributes['action'] NOT IN ('mcp.call', 'retire'))
                   OR LogAttributes['event.name'] = 'db.change')
ORDER BY t`

const (
	auditChangeLimit = 10000
	// Two watchers (the side-car and pmm-managed) may log the same change on their own schedules.
	duplicateChangeWindow = 60.0
)

// Deeper layers are more likely to be the cause when several go bad together.
var depth = map[string]float64{
	"agent": 1, "agent SQL": 1.5, "gateway": 2, "model": 2, "mcp": 2, "database": 3, "vector store": 3,
}

type signalDef struct {
	name, layer, label, bad string
	minDelta, floor, ratio  float64
	unit                    string
}

// Proportions (unit %) are tested as counts, so one failed task out of one does not read as a 100% error rate.
var signalDefs = []signalDef{
	{"errors", "agent", "task error rate", "up", 0.25, 0.05, 0, "%"},
	{"latency", "agent", "task p95 latency", "up", 3000, 300, 2.5, "ms"},
	{"escalations", "agent", "hand-offs to a human", "up", 0.25, 0.05, 0, "%"},
	{"retrieval", "agent", "right article retrieved", "down", 0.25, 0.05, 0, "%"},
	{"refusals", "agent", "calls refused (budget or block)", "up", 0.4, 0.05, 0, "%"},
	{"model_errors", "model", "model error rate", "up", 0.15, 0.05, 0, "%"},
	{"model_latency", "model", "model p95 latency", "up", 3000, 300, 2.0, "ms"},
	{"mcp_errors", "mcp", "MCP tool error rate", "up", 0.25, 0.05, 0, "%"},
	{"mcp_latency", "mcp", "MCP tool p95 latency", "up", 1000, 100, 3.0, "ms"},
	// the SQL an agent writes is its own output (prompt and model), so it sits above the model, not in the database
	{"sql_score", "agent SQL", "SQL quality score", "down", 15, 3, 0, ""},
	{"sql_version", "agent SQL", "SQL quality score", "down", 15, 3, 0, ""},
	{"recall", "vector store", "vector search recall@10", "down", 0.2, 0.02, 0, ""},
}

var signalByName = func() map[string]signalDef {
	m := make(map[string]signalDef, len(signalDefs))
	for _, s := range signalDefs {
		m[s.name] = s
	}
	return m
}()

// Which anomaly of an agent best describes what its users feel.
var symptomRank = map[string]int{"errors": 5, "refusals": 4, "escalations": 3, "retrieval": 2, "latency": 1}

// IncidentReport is what the root cause analysis found in a window.
type IncidentReport struct {
	Window    IncidentWindow `json:"window"`
	Incidents []Incident     `json:"incidents"`
	Changes   []ChangeEvent  `json:"changes"`
	// Notes lists the data sources the analysis could not read.
	Notes    []string `json:"notes"`
	Markdown string   `json:"markdown"`
}

// IncidentWindow is the analyzed time range, in Unix seconds, and the bucket of its series.
type IncidentWindow struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Hours   float64 `json:"hours"`
	BucketS int     `json:"bucket_s"`
}

// Incident is a group of related anomalies with their most likely root cause.
type Incident struct {
	ID             string          `json:"id"`
	Started        float64         `json:"started"`
	Status         string          `json:"status"`
	Resolved       *float64        `json:"resolved"`
	Severity       string          `json:"severity"`
	Title          string          `json:"title"`
	Symptom        string          `json:"symptom"`
	RootCause      RootCause       `json:"root_cause"`
	Candidates     []RootCandidate `json:"candidates"`
	AffectedAgents []string        `json:"affected_agents"`
	Evidence       []Evidence      `json:"evidence"`
	Timeline       []TimelineEvent `json:"timeline"`
}

// RootCause is the top-ranked candidate of an incident.
type RootCause struct {
	Layer      string  `json:"layer"`
	Entity     string  `json:"entity"`
	Signal     string  `json:"signal"`
	Summary    string  `json:"summary"`
	Change     *string `json:"change"`
	Confidence string  `json:"confidence"`
	Fix        string  `json:"fix"`
}

// RootCandidate is one ranked root cause candidate.
type RootCandidate struct {
	Layer  string  `json:"layer"`
	Entity string  `json:"entity"`
	Signal string  `json:"signal"`
	Change *string `json:"change"`
	Score  float64 `json:"score"`
}

// Evidence describes one anomaly of an incident.
type Evidence struct {
	Text  string  `json:"text"`
	Layer string  `json:"layer"`
	Score float64 `json:"score"`
}

// TimelineEvent is a change, anomaly or recovery; only changes have an actor.
type TimelineEvent struct {
	T     float64 `json:"t"`
	Type  string  `json:"type"`
	Text  string  `json:"text"`
	Actor *string `json:"actor,omitempty"`
}

// ChangeEvent is a change seen in the window.
type ChangeEvent struct {
	T     float64 `json:"t"`
	Text  string  `json:"text"`
	Actor string  `json:"actor"`
	Kind  string  `json:"kind"`
}

// chRow is one result row by column name, as ClickHouse returned it.
type chRow map[string]any

func (r chRow) str(k string) string {
	switch v := r[k].(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

// num reads a number; ok is false for a missing value or NaN.
func (r chRow) num(k string) (float64, bool) {
	var f float64
	switch v := r[k].(type) {
	case nil:
		return 0, false
	case float64:
		f = v
	case float32:
		f = float64(v)
	case json.Number:
		var err error
		f, err = v.Float64()
		if err != nil {
			return 0, false
		}
	case string:
		var err error
		f, err = strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, false
		}
	default:
		rv := reflect.ValueOf(v)
		switch {
		case rv.CanInt():
			f = float64(rv.Int())
		case rv.CanUint():
			f = float64(rv.Uint())
		case rv.CanFloat():
			f = rv.Float()
		default:
			return 0, false
		}
	}
	if math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

func (r chRow) f(k string) float64 {
	f, _ := r.num(k)
	return f
}

// list reads an array column without its empty values; a JSON array in a string is an array too.
func (r chRow) list(k string) []string {
	var raw []string
	switch v := r[k].(type) {
	case []string:
		raw = v
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				raw = append(raw, s)
			} else if x != nil {
				raw = append(raw, fmt.Sprint(x))
			}
		}
	case string:
		if strings.HasPrefix(v, "[") {
			if json.Unmarshal([]byte(v), &raw) != nil {
				return nil
			}
		} else {
			raw = []string{v}
		}
	}
	var out []string
	for _, s := range raw {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func first1(l []string) []string {
	if len(l) > 1 {
		return l[:1]
	}
	return l
}

// rcaInput holds the query results the analysis works on.
type rcaInput struct {
	agent, gateway, keys, sqlEval, recall, changes, versions []chRow
}

type rcaQuery struct {
	name string
	sql  string
	dst  *[]chRow
}

func bucketFor(hours float64) int {
	switch {
	case hours <= 3:
		return 120
	case hours <= 12:
		return 300
	default:
		return 600
	}
}

func timeRange(start, end float64) string {
	return fmt.Sprintf("Timestamp >= fromUnixTimestamp64Milli(toInt64(%d)) AND Timestamp < fromUnixTimestamp64Milli(toInt64(%d))",
		int64(start*1000), int64(end*1000))
}

func (in *rcaInput) queries(start, end float64, bucket int) []rcaQuery {
	r := strings.NewReplacer("{b}", strconv.Itoa(bucket), "{range}", timeRange(start, end), "{refused}", refusedSQL)
	return []rcaQuery{
		{"agent traces", r.Replace(agentSQL), &in.agent},
		{"gateway traces", r.Replace(gatewaySQL), &in.gateway},
		{"gateway keys", r.Replace(keysSQL), &in.keys},
		{"SQL evals", r.Replace(sqlEvalSQL), &in.sqlEval},
		{"recall probe", r.Replace(recallSQL), &in.recall},
		{"change events", r.Replace(changesSQL), &in.changes},
		{"prompt versions", r.Replace(versionsSQL), &in.versions},
	}
}

func queryClickHouse(ctx context.Context, db *sql.DB, query string) ([]chRow, error) {
	if db == nil {
		return nil, errors.New("ClickHouse is not configured")
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	cols, data, err := sqlrows.ReadRows(rows)
	if err != nil {
		return nil, err
	}
	out := make([]chRow, 0, len(data))
	for _, d := range data {
		r := make(chRow, len(cols))
		for i, c := range cols {
			r[c] = d[i]
		}
		out = append(out, r)
	}
	return out, nil
}

// Incidents finds the incidents of the hours before end (zero end is now), groups related anomalies and ranks their
// root causes.
func (s *Service) Incidents(ctx context.Context, hours float64, end time.Time) (*IncidentReport, error) {
	hours = math.Max(0.5, math.Min(hours, 24))
	if end.IsZero() {
		end = time.Now()
	}
	e := float64(end.UnixNano()) / 1e9
	start, b := e-hours*3600, bucketFor(hours)

	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil, err
	}

	var in rcaInput
	notes := []string{}
	for _, q := range in.queries(start, e, b) {
		rows, err := queryClickHouse(ctx, s.otel, q.sql)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s unavailable: %v", q.name, err))
			continue
		}
		*q.dst = rows
	}
	audit, err := models.ListAIAgentAudit(s.db.Querier, auditChangeLimit, time.UnixMilli(int64(start*1000)), end)
	if err != nil {
		notes = append(notes, fmt.Sprintf("audit log unavailable: %v", err))
	}
	in.changes = mergeChanges(in.changes, auditChangeRows(audit))
	return analyze(&in, newAgentDeps(agents), hours, e, b, notes), nil
}

// auditChangeRows turns audit log entries into rows shaped like the change events in otel.logs.
func auditChangeRows(audit []*models.AIAgentAudit) []chRow {
	var out []chRow
	for _, a := range audit {
		t := float64(a.TS.UnixMicro()) / 1e6
		if a.Action == "db.change" {
			var d map[string]any
			if json.Unmarshal([]byte(a.Detail), &d) != nil {
				continue
			}
			attr := func(k string) string {
				if s, ok := d[k].(string); ok {
					return s
				}
				return ""
			}
			out = append(out, chRow{
				"t": t, "ev": "db.change", "db": attr("database"), "kind": attr("kind"), "obj": attr("object"),
				"chg": attr("change"), "old": attr("old"), "new": attr("new"),
			})
			continue
		}
		if a.Action == "mcp.call" || a.Action == "retire" {
			continue
		}
		out = append(out, chRow{
			"t": t, "ev": "agent.audit", "agent": a.Agent, "action": a.Action, "actor": a.Actor, "result": a.Result,
			"tool": a.Tool, "detail": a.Detail,
		})
	}
	return out
}

func changeIdentity(r chRow) string {
	keys := []string{"agent", "action", "actor", "result", "tool"}
	if r.str("ev") == "db.change" {
		keys = []string{"db", "kind", "obj", "chg", "old", "new"}
	}
	parts := []string{r.str("ev")}
	for _, k := range keys {
		parts = append(parts, r.str(k))
	}
	detail := r.str("detail")
	if len(detail) > 1000 {
		detail = detail[:1000]
	}
	if r.str("ev") != "db.change" {
		parts = append(parts, detail)
	}
	return strings.Join(parts, "\x00")
}

// mergeChanges adds the audit log's change events to those from otel.logs, without the ones both hold.
func mergeChanges(otel, audit []chRow) []chRow {
	seen := make(map[string][]float64, len(otel))
	for _, r := range otel {
		id := changeIdentity(r)
		seen[id] = append(seen[id], r.f("t"))
	}
	out := append([]chRow(nil), otel...)
	for _, r := range audit {
		id, t := changeIdentity(r), r.f("t")
		dup := false
		for _, st := range seen[id] {
			if math.Abs(st-t) <= duplicateChangeWindow {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].f("t") < out[j].f("t") })
	return out
}

// agentDeps is what each governed agent calls ("model:x", "db:shop", "mcp:app_db", "vector:docs").
type agentDeps map[string]map[string]bool

func newAgentDeps(agents []*models.AIAgent) agentDeps {
	d := make(agentDeps, len(agents))
	for _, a := range agents {
		m := make(map[string]bool, len(a.Info.Depends))
		for _, x := range a.Info.Depends {
			m[x] = true
		}
		d[a.Name] = m
	}
	return d
}

// extra is what a change point carries besides its numbers: the top error or prompt versions, or for refusals
// whether a budget was hit.
type extra struct {
	list   []string
	dict   bool
	budget float64
}

type point struct {
	t     float64
	v     float64
	ok    bool
	k, n  float64
	extra extra
}

type anomaly struct {
	onset, before, after, worst, z float64
	// recovered is 0 while the signal is still bad.
	recovered                                 float64
	extra                                     extra
	signal, layer, label, entity, agent, name string
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func mad(xs []float64) float64 {
	m := median(xs)
	d := make([]float64, len(xs))
	for i, x := range xs {
		d[i] = math.Abs(x - m)
	}
	return median(d)
}

func extreme(xs []float64, bad string) float64 {
	w := xs[0]
	for _, x := range xs[1:] {
		if (bad == "up" && x > w) || (bad != "up" && x < w) {
			w = x
		}
	}
	return w
}

// pyRound rounds half to even on the exact binary value, as Python's round does.
func pyRound(x float64, digits int) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', digits, 64), 64)
	return f
}

// episodes walks the runs of scored points: in each run the point with the highest key is the onset, recovery returns
// the index where the signal came back (-1 while it is still bad), and the next run is searched after that.
func episodes[S any](scored []*S, key func(*S) float64, recovery func(k int) int, emit func(k, rec int)) {
	for i := 0; i < len(scored); {
		if scored[i] == nil {
			i++
			continue
		}
		j, k := i, i
		for j+1 < len(scored) && scored[j+1] != nil {
			j++
			if key(scored[j]) > key(scored[k]) {
				k = j
			}
		}
		rec := recovery(k)
		emit(k, rec)
		if rec < 0 {
			return
		}
		if rec > j {
			i = rec
		} else {
			i = j + 1
		}
	}
}

func signOf(bad string) float64 {
	if bad == "up" {
		return 1
	}
	return -1
}

// detect finds change points in a series of values: where the median after a point moved in the bad direction by
// more than the noise of the median before it, and when it came back.
func detect(points []point, bad string, minDelta, floor, ratio float64, minBefore, minAfter int) []anomaly {
	const before, after = 30, 4
	var pts []point
	var vals []float64
	for _, p := range points {
		if p.ok {
			pts, vals = append(pts, p), append(vals, p.v)
		}
	}
	sign := signOf(bad)
	type score struct{ d, z, mb, ma, noise float64 }
	scored := make([]*score, len(pts))
	for i := range pts {
		b, a := vals[max(0, i-before):i], vals[i:min(len(vals), i+after)]
		if len(b) < minBefore || len(a) < minAfter {
			continue
		}
		mb, ma := median(b), median(a)
		noise := math.Max(1.4826*mad(b), floor)
		d := sign * (ma - mb)
		ok := d >= math.Max(minDelta, 3*noise)
		if ok && ratio != 0 && bad == "up" {
			ok = ma >= mb*ratio
		}
		if ok {
			scored[i] = &score{d: d, z: d / noise, mb: mb, ma: ma, noise: noise}
		}
	}
	// recovered once three points in a row are within half the threshold of the median before
	recovery := func(k int) int {
		s := scored[k]
		limit := math.Max(minDelta, 3*s.noise) / 2
		run := 0
		for m := k + 1; m < len(pts); m++ {
			run++
			if sign*(vals[m]-s.mb) >= limit {
				run = 0
			}
			if run == 3 {
				return m - 2
			}
		}
		return -1
	}
	var found []anomaly
	episodes(scored, func(s *score) float64 { return s.d }, recovery, func(k, rec int) {
		s := scored[k]
		an := anomaly{onset: pts[k].t, before: s.mb, after: s.ma, worst: extreme(vals[k:], bad), z: pyRound(s.z, 1), extra: pts[k].extra}
		if rec >= 0 {
			an.worst, an.recovered = extreme(vals[k:rec], bad), pts[rec].t
		}
		found = append(found, an)
	})
	return found
}

// detectRate finds change points in a series of counts (k of n): a two-proportion z-test between the tasks before a
// point and the first tasks after it.
func detectRate(points []point, bad string, minDelta float64) []anomaly {
	const before, maxAfter, minNB, minNA, zMin = 30, 12, 10.0, 5.0, 3.0
	var pts []point
	for _, p := range points {
		if p.n != 0 {
			pts = append(pts, p)
		}
	}
	sign := signOf(bad)
	window := func(i, span int, need float64) (float64, float64) {
		var k, n float64
		for j := i; j < len(pts) && j < i+span && n < need; j++ {
			k, n = k+pts[j].k, n+pts[j].n
		}
		return k, n
	}
	type score struct{ z, mb, ma float64 }
	scored := make([]*score, len(pts))
	for i := range pts {
		var kb, nb float64
		for _, p := range pts[max(0, i-before):i] {
			kb, nb = kb+p.k, nb+p.n
		}
		ka, na := window(i, maxAfter, minNA)
		if nb < minNB || na < minNA {
			continue
		}
		pb, pa := kb/nb, ka/na
		d := sign * (pa - pb)
		pool := (kb + ka) / (nb + na)
		z := zScore(d, math.Sqrt(pool*(1-pool)*(1/nb+1/na)))
		if d >= minDelta && z >= zMin {
			scored[i] = &score{z: z, mb: pb, ma: pa}
		}
	}
	// a short window, so a quiet spell does not borrow the good tasks that come after the fix
	recovery := func(k int) int {
		for m := k + 1; m < len(pts); m++ {
			km, nm := window(m, 3, 3)
			if nm >= 3 && sign*(km/nm-scored[k].mb) < minDelta/2 {
				return m
			}
		}
		return -1
	}
	var found []anomaly
	episodes(scored, func(s *score) float64 { return s.z }, recovery, func(k, rec int) {
		s := scored[k]
		span := pts[k:]
		an := anomaly{onset: pts[k].t, before: s.mb, after: s.ma, z: pyRound(math.Min(s.z, 99), 1), extra: pts[k].extra}
		if rec >= 0 {
			span, an.recovered = pts[k:rec], pts[rec].t
		}
		rates := make([]float64, 0, len(span))
		for _, p := range span {
			rates = append(rates, p.k/p.n)
		}
		an.worst = extreme(rates, bad)
		found = append(found, an)
	})
	return found
}

// zScore is d over its standard error; a zero error means no spread at all, which is decisive when d is positive.
func zScore(d, se float64) float64 {
	switch {
	case se != 0:
		return d / se
	case d > 0:
		return 99
	default:
		return 0
	}
}

type promptVersion struct {
	pv                       string
	n, mean, vr, first, last float64
}

// pooled returns the count, mean and population variance of several versions' scores taken together.
func pooled(vs []*promptVersion) (float64, float64, float64) {
	var n, mean, vr float64
	for _, v := range vs {
		n += v.n
		mean += v.n * v.mean
	}
	mean /= n
	for _, v := range vs {
		vr += v.n * (v.vr + (v.mean-mean)*(v.mean-mean))
	}
	return n, mean, vr / n
}

// versionAnomalies compares the newest prompt version of each agent with the versions before it (Welch's t on the
// eval scores).
func versionAnomalies(rows []chRow, end float64, bucket int) []anomaly {
	var order []string
	byAgent := map[string][]*promptVersion{}
	for _, r := range rows {
		ent := r.str("ent")
		if _, ok := byAgent[ent]; !ok {
			order = append(order, ent)
		}
		byAgent[ent] = append(byAgent[ent], &promptVersion{
			pv: r.str("pv"), n: r.f("n"), mean: r.f("mean"), vr: r.f("var"), first: r.f("first"), last: r.f("last"),
		})
	}
	var out []anomaly
	for _, agent := range order {
		vs := byAgent[agent]
		if len(vs) < 2 {
			continue
		}
		newest := vs[0]
		for _, v := range vs[1:] {
			if v.first > newest.first {
				newest = v
			}
		}
		old := slices.DeleteFunc(slices.Clone(vs), func(v *promptVersion) bool { return v == newest })
		nOld, mOld, varOld := pooled(old)
		if newest.n < 10 || nOld < 10 {
			continue
		}
		d := mOld - newest.mean
		t := zScore(d, math.Sqrt(varOld/nOld+newest.vr/newest.n))
		if d < signalByName["sql_version"].minDelta || t < 3 {
			continue
		}
		pvs := make([]string, len(old))
		for i, v := range old {
			pvs[i] = v.pv
		}
		an := anomaly{
			onset: newest.first, before: mOld, after: newest.mean, worst: newest.mean, z: pyRound(math.Min(t, 99), 1),
			signal: "sql_version", layer: "agent SQL",
			label:  fmt.Sprintf("SQL quality score of prompt %s (vs %s)", newest.pv, strings.Join(pvs, ", ")),
			entity: "sql:" + agent, agent: agent, name: agent,
		}
		if newest.last < end-600 {
			an.recovered = newest.last + float64(bucket)
		}
		out = append(out, an)
	}
	return out
}

// series keeps each entity's points in the order the entities first appear.
type series struct {
	ents []string
	pts  map[string][]point
}

func (s *series) add(ent string, p point) {
	if s.pts == nil {
		s.pts = map[string][]point{}
	}
	if _, ok := s.pts[ent]; !ok {
		s.ents = append(s.ents, ent)
	}
	s.pts[ent] = append(s.pts[ent], p)
}

type signalSeries struct {
	sig    string
	series *series
}

func valuePoint(r chRow, k string) point {
	v, ok := r.num(k)
	return point{t: math.Trunc(r.f("t")), v: v, ok: ok}
}

func ratePoint(r chRow, k, n string) point {
	return point{t: math.Trunc(r.f("t")), k: r.f(k), n: r.f(n)}
}

func buildSignals(in *rcaInput) []signalSeries {
	s := map[string]*series{}
	for _, d := range signalDefs {
		s[d.name] = &series{}
	}
	for _, r := range in.agent {
		ent := r.str("ent")
		p := ratePoint(r, "err", "n")
		p.extra.list = first1(r.list("top_err"))
		s["errors"].add(ent, p)
		s["latency"].add(ent, valuePoint(r, "p95"))
		s["escalations"].add(ent, ratePoint(r, "esc", "esc_n"))
		s["retrieval"].add(ent, ratePoint(r, "hit_sum", "hit_n"))
	}
	for _, r := range in.keys {
		p := ratePoint(r, "refused", "n")
		p.extra = extra{dict: true, budget: r.f("budget"), list: first1(r.list("top_err"))}
		s["refusals"].add(r.str("ent"), p)
	}
	for _, r := range in.gateway {
		ent := r.str("ent")
		var errSig, latSig string
		switch {
		case strings.HasPrefix(ent, "model:"):
			errSig, latSig = "model_errors", "model_latency"
		case strings.HasPrefix(ent, "mcp:"):
			errSig, latSig = "mcp_errors", "mcp_latency"
		default:
			continue
		}
		p := ratePoint(r, "err", "n")
		p.extra.list = first1(r.list("top_err"))
		s[errSig].add(ent, p)
		s[latSig].add(ent, valuePoint(r, "p95"))
	}
	for _, r := range in.sqlEval {
		p := valuePoint(r, "score")
		p.extra.list = r.list("pvs")
		s["sql_score"].add(r.str("ent"), p)
	}
	recall := &series{}
	recall.ents = []string{"docs (pgvector)"}
	recall.pts = map[string][]point{"docs (pgvector)": nil}
	for _, r := range in.recall {
		recall.pts["docs (pgvector)"] = append(recall.pts["docs (pgvector)"], valuePoint(r, "recall"))
	}
	s["recall"] = recall
	var out []signalSeries
	for _, d := range signalDefs {
		if d.name == "sql_version" {
			continue
		}
		out = append(out, signalSeries{d.name, s[d.name]})
	}
	return out
}

func entityOf(sig, ent string) (string, string) {
	switch signalByName[sig].layer {
	case "agent":
		return "agent:" + ent, ent
	case "agent SQL":
		return "sql:" + ent, ent
	case "vector store":
		return "vector:docs", ""
	default:
		return ent, ""
	}
}

type change struct {
	t                                                         float64
	kind, text, actor, agent, object, old, new, chg, database string
	previous                                                  string
	entities                                                  map[string]bool
	minor, probe                                              bool
}

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func intersects(a, b map[string]bool) bool {
	for x := range a {
		if b[x] {
			return true
		}
	}
	return false
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// pyStr formats a decoded JSON value the way Python's str() shows it.
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "True"
		}
		return "False"
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

// buildChanges returns the change events with the entities they touch: audit actions, database changes, and what the
// evals and traces saw change even when no one logged it (ef_search, the HNSW index, a new prompt version).
func buildChanges(in *rcaInput) []*change {
	var out []*change
	for _, r := range in.changes {
		if r.str("ev") == "db.change" {
			out = append(out, dbChange(r))
			continue
		}
		out = append(out, auditChanges(r)...)
	}
	out = append(out, recallProbeChanges(in.recall)...)
	out = append(out, tracePromptChanges(in.agent)...)
	out = dropConfirmedProbes(out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out
}

func dbChange(r chRow) *change {
	t := r.f("t")
	obj, kind, db, old, nw, chg := r.str("obj"), r.str("kind"), r.str("db"), r.str("old"), r.str("new"), r.str("chg")
	if kind == "model" {
		text := fmt.Sprintf("gateway: model %s now %s", obj, or(nw, "removed"))
		if old != "" {
			text += " (was " + old + ")"
		}
		return &change{
			t: t, kind: "gateway.model", actor: "gateway", entities: set("model:" + obj), text: text,
			object: obj, old: old, new: nw, chg: chg,
		}
	}
	ents := set("db:" + db)
	if (kind == "setting" && (strings.HasPrefix(obj, "hnsw.") || strings.HasPrefix(obj, "ivfflat."))) ||
		(kind == "index" && strings.Contains(old+nw, "docs")) {
		ents["vector:docs"] = true
	}
	verb := chg
	switch chg {
	case "added":
		verb = "set"
	case "removed":
		verb = "reset to default"
		if kind == "index" {
			verb = "removed"
		}
	}
	text := fmt.Sprintf("%s: setting %s %s (%s → %s)", db, obj, verb, or(old, "default"), or(nw, "default"))
	if kind == "index" {
		text = fmt.Sprintf("%s: index %s %s", db, obj, verb)
	}
	return &change{
		t: t, kind: "db." + kind, text: text, entities: ents, actor: "database",
		object: obj, old: old, new: nw, chg: chg, database: db,
	}
}

func auditChanges(r chRow) []*change {
	t, action, agent, actor := r.f("t"), r.str("action"), r.str("agent"), r.str("actor")
	detail := map[string]any{}
	if s := r.str("detail"); s != "" {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		if dec.Decode(&detail) != nil {
			detail = map[string]any{}
		}
	}
	var out []*change
	switch action {
	case "config":
		if pv, ok := detail["prompt_version"]; ok {
			out = append(out, &change{
				t: t, kind: "prompt", text: fmt.Sprintf("%s: prompt version set to %s", agent, pyStr(pv)),
				entities: set("agent:"+agent, "sql:"+agent), actor: actor, agent: agent, new: pyStr(pv),
			})
		}
		if _, ok := detail["burst_until"]; ok {
			out = append(out, &change{
				t: t, kind: "traffic", text: agent + ": traffic burst started", entities: set("agent:" + agent),
				actor: actor, agent: agent, minor: true,
			})
		}
	case "block", "unblock", "budget":
		what := map[string]string{"block": "blocked", "unblock": "unblocked"}[action]
		if action == "budget" {
			mb, ok := detail["max_budget"]
			if !ok {
				mb = "?"
			}
			what = fmt.Sprintf("budget set to %s USD", pyStr(mb))
		}
		out = append(out, &change{
			t: t, kind: action, text: agent + ": " + what, entities: set("agent:" + agent), actor: actor, agent: agent,
		})
	case "approve", "reject", "approval.execute":
		out = append(out, &change{
			t: t, kind: "approval", text: strings.TrimSpace(fmt.Sprintf("%s: %s %s", agent, r.str("tool"), r.str("result"))),
			entities: set("agent:" + agent), actor: actor, agent: agent, minor: true,
		})
	}
	return out
}

func recallProbeChanges(rows []chRow) []*change {
	var out []*change
	var prev [2]string
	for i, r := range rows {
		cur := [2]string{r.str("ef"), r.str("idx")}
		if i > 0 && cur[0] != prev[0] {
			out = append(out, &change{
				t: r.f("t"), kind: "probe", text: fmt.Sprintf("vector search ef_search %s → %s (seen by the recall probe)", prev[0], cur[0]),
				entities: set("vector:docs"), actor: "recall probe", probe: true,
			})
		}
		if i > 0 && cur[1] != prev[1] {
			state := "back"
			if cur[1] == "false" || cur[1] == "False" || cur[1] == "0" {
				state = "gone"
			}
			out = append(out, &change{
				t: r.f("t"), kind: "probe", text: "HNSW index on docs " + state + " (seen by the recall probe)",
				entities: set("vector:docs"), actor: "recall probe", probe: true,
			})
		}
		prev = cur
	}
	return out
}

func tracePromptChanges(rows []chRow) []*change {
	var out []*change
	seen := map[string]map[string]bool{}
	for _, r := range rows {
		a, pvs := r.str("ent"), r.list("pvs")
		if s, ok := seen[a]; ok {
			var fresh []string
			for _, pv := range pvs {
				if !s[pv] && !slices.Contains(fresh, pv) {
					fresh = append(fresh, pv)
				}
			}
			sort.Strings(fresh)
			for _, pv := range fresh {
				out = append(out, &change{
					t: r.f("t"), kind: "prompt", text: fmt.Sprintf("%s: prompt version %s first seen in traces", a, pv),
					entities: set("agent:"+a, "sql:"+a), actor: "traces", agent: a, new: pv, probe: true,
				})
			}
		}
		if seen[a] == nil {
			seen[a] = map[string]bool{}
		}
		for _, pv := range pvs {
			seen[a][pv] = true
		}
	}
	return out
}

// dropConfirmedProbes leaves out what a probe saw when a logged change says the same; the probes run every minute or so.
func dropConfirmedProbes(changes []*change) []*change {
	confirmed := func(c *change) bool {
		for _, g := range changes {
			if !g.probe && math.Abs(c.t-g.t) <= 180 && intersects(c.entities, g.entities) &&
				(c.kind == g.kind || strings.HasPrefix(g.kind, "db.")) {
				return true
			}
		}
		return false
	}
	out := make([]*change, 0, len(changes))
	for _, c := range changes {
		if !c.probe || !confirmed(c) {
			out = append(out, c)
		}
	}
	return out
}

func related(a, b *anomaly, deps agentDeps) bool {
	if a.entity == b.entity {
		return true
	}
	for _, p := range [][2]*anomaly{{a, b}, {b, a}} {
		x, y := p[0], p[1]
		if x.agent != "" && (deps[x.agent][y.entity] || y.agent == x.agent) {
			return true
		}
	}
	return false
}

func touches(c *change, a *anomaly, deps agentDeps) bool {
	if c.entities[a.entity] {
		return true
	}
	return a.agent != "" && intersects(c.entities, deps[a.agent])
}

func fixFor(root *anomaly, c *change) string {
	if c != nil {
		switch k := c.kind; {
		case k == "db.setting":
			stmt := fmt.Sprintf("ALTER SYSTEM SET %s = '%s'; SELECT pg_reload_conf();", c.object, c.old)
			if c.chg == "added" {
				stmt = fmt.Sprintf("ALTER SYSTEM RESET %s; SELECT pg_reload_conf();", c.object)
			}
			return fmt.Sprintf("Undo the setting change on %s: `%s`", c.database, stmt)
		case k == "db.index" && c.chg == "removed" && c.old != "":
			return fmt.Sprintf("Recreate the index on %s: `%s;`", c.database, c.old)
		case k == "probe" && strings.Contains(c.text, "ef_search"):
			return "Reset the vector search setting: `ALTER SYSTEM RESET hnsw.ef_search; SELECT pg_reload_conf();`"
		case k == "probe" && strings.Contains(c.text, "index"):
			return "Recreate the HNSW index on docs (vector search falls back to an exact scan without it)."
		case k == "gateway.model":
			if c.old != "" {
				return fmt.Sprintf("Compare the agents before and after the model behind %s changed; "+
					"point %s back to %s in the gateway if the new model is worse.", c.object, c.object, c.old)
			}
			return "Check the model now behind " + c.object + "."
		case k == "prompt":
			if c.previous != "" {
				return fmt.Sprintf("Roll %s back to prompt %s in AI > Agents", c.agent, c.previous)
			}
			return fmt.Sprintf("Roll %s back to its previous prompt version in AI > Agents", c.agent)
		case k == "block":
			return fmt.Sprintf("Unblock %s in AI > Agents if the block was not intended.", c.agent)
		case k == "budget":
			return fmt.Sprintf("Raise %s's budget in AI > Agents.", c.agent)
		case k == "traffic":
			return c.agent + " sent a burst of tasks: lower its rate limit, or give the model more capacity."
		}
	}
	ent := root.entity
	switch root.signal {
	case "refusals":
		if root.extra.budget != 0 {
			return root.agent + " hit its budget: raise it in AI > Agents, or find what made it spend more."
		}
		return fmt.Sprintf("The gateway refuses %s (blocked key): unblock it in AI > Agents if that is not intended.", root.agent)
	case "model_errors", "model_latency":
		if !root.extra.dict && len(root.extra.list) > 0 && root.extra.list[0] != "" {
			return fmt.Sprintf("Check the model server behind %s (last error: %s)", nameOf(ent), root.extra.list[0])
		}
		return fmt.Sprintf("Check the model server behind %s.", nameOf(ent))
	case "mcp_errors", "mcp_latency":
		return fmt.Sprintf("Check the MCP server %s and the database it reaches.", nameOf(ent))
	case "sql_score":
		return fmt.Sprintf("Open QAN filtered on agent=%s and compare the plans of its new queries with the old ones.", root.agent)
	case "recall":
		return "Check the vector index and the search settings (hnsw.ef_search) on the docs table."
	}
	return fmt.Sprintf("Look at %s in the AI agents dashboards around %s UTC.", ent, hhmm(root.onset))
}

func fmtValue(sig string, v float64) string {
	switch signalByName[sig].unit {
	case "%":
		return strconv.FormatFloat(v*100, 'f', 0, 64) + "%"
	case "ms":
		if v >= 1000 {
			return strconv.FormatFloat(v/1000, 'f', 1, 64) + " s"
		}
		return strconv.FormatFloat(v, 'f', 0, 64) + " ms"
	}
	if v < 10 {
		return strconv.FormatFloat(v, 'g', 3, 64)
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func hhmm(t float64) string {
	if t == 0 {
		return ""
	}
	return time.Unix(int64(t), 0).UTC().Format("15:04")
}

func went(a *anomaly) string {
	return fmt.Sprintf("%s of %s went from %s to %s", a.label, a.name, fmtValue(a.signal, a.before), fmtValue(a.signal, a.after))
}

type candidate struct {
	a        *anomaly
	change   *change
	score    float64
	explains int
}

// groupIncidents joins related anomalies into incidents and ranks the root cause candidates of each.
func groupIncidents(anomalies []*anomaly, changes []*change, bucket int, deps agentDeps, agentNames []string) []Incident {
	groups := relatedGroups(anomalies, deps)
	incidents := make([]Incident, 0, len(groups))
	for _, g := range groups {
		incidents = append(incidents, buildIncident(g, changes, float64(bucket), deps, agentNames))
	}
	sort.SliceStable(incidents, func(i, j int) bool {
		oi, oj := incidents[i].Status == "ongoing", incidents[j].Status == "ongoing"
		if oi != oj {
			return oi
		}
		return incidents[i].Started > incidents[j].Started
	})
	return incidents
}

// relatedGroups sorts the anomalies by onset and unions those within 20 minutes that touch the same agent or one it
// depends on.
func relatedGroups(anomalies []*anomaly, deps agentDeps) [][]*anomaly {
	sort.SliceStable(anomalies, func(i, j int) bool { return anomalies[i].onset < anomalies[j].onset })
	parent := make([]int, len(anomalies))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for i, a := range anomalies {
		for j := i + 1; j < len(anomalies) && anomalies[j].onset-a.onset <= 1200; j++ {
			b := anomalies[j]
			// an anomaly that was over before the next began belongs to another episode
			if a.recovered != 0 && a.recovered <= b.onset {
				continue
			}
			if related(a, b, deps) {
				parent[find(j)] = find(i)
			}
		}
	}
	var roots []int
	byRoot := map[int][]*anomaly{}
	for i, a := range anomalies {
		r := find(i)
		if _, ok := byRoot[r]; !ok {
			roots = append(roots, r)
		}
		byRoot[r] = append(byRoot[r], a)
	}
	groups := make([][]*anomaly, 0, len(roots))
	for _, r := range roots {
		groups = append(groups, byRoot[r])
	}
	return groups
}

// nearestChange is the change shortly before (or in the bucket of) an anomaly that touches it; minor ones come last.
func nearestChange(a *anomaly, changes []*change, bk float64, deps agentDeps) *change {
	var near []*change
	for _, c := range changes {
		if a.onset-1200 <= c.t && c.t <= a.onset+2*bk && touches(c, a, deps) {
			near = append(near, c)
		}
	}
	// the onset is the start of a bucket, so a change inside that bucket still came first
	dist := func(c *change) float64 {
		if c.t <= a.onset+bk {
			return math.Max(0, a.onset-c.t)
		}
		return 9e9
	}
	sort.SliceStable(near, func(i, j int) bool {
		if near[i].minor != near[j].minor {
			return !near[i].minor
		}
		return dist(near[i]) < dist(near[j])
	})
	if len(near) == 0 {
		return nil
	}
	return near[0]
}

// rankCandidates scores each anomaly of a group as the root cause, best first.
func rankCandidates(g []*anomaly, first float64, changes []*change, bk float64, deps agentDeps) []candidate {
	cands := make([]candidate, 0, len(g))
	for _, a := range g {
		ch := nearestChange(a, changes, bk, deps)
		explains := 0
		for _, b := range g {
			if b != a && b.agent != "" && deps[b.agent][a.entity] {
				explains++
			}
		}
		// a root cause comes early, sits deep, is strong, explains the other anomalies, and often follows a change
		score := depth[a.layer] + 2*math.Max(0, 1-(a.onset-first)/600) + math.Min(a.z, 10)/5 + float64(min(explains, 3))
		switch {
		case ch != nil && !ch.minor:
			score += 3
		case ch != nil:
			score++
		}
		cands = append(cands, candidate{a: a, change: ch, score: pyRound(score, 2), explains: explains})
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	return cands
}

func confidenceOf(g []*anomaly, top candidate, first, bk float64) string {
	deepest := 0.0
	for _, a := range g {
		deepest = math.Max(deepest, depth[a.layer])
	}
	strong := 0
	for _, ok := range []bool{
		top.change != nil && !top.change.minor, top.a.onset-first <= bk, depth[top.a.layer] == deepest, top.explains >= 2,
	} {
		if ok {
			strong++
		}
	}
	switch {
	case strong >= 3:
		return "high"
	case strong == 2:
		return "medium"
	default:
		return "low"
	}
}

// symptomOf is the anomaly that best describes what the agents' users feel, or the root when no agent is hit.
func symptomOf(g []*anomaly, root *anomaly) *anomaly {
	var best *anomaly
	for _, a := range g {
		if a.layer != "agent" {
			continue
		}
		if best == nil || symptomRank[a.signal] > symptomRank[best.signal] ||
			(symptomRank[a.signal] == symptomRank[best.signal] && a.z > best.z) {
			best = a
		}
	}
	if best == nil {
		return root
	}
	return best
}

func incidentTimeline(g []*anomaly, changes []*change, first, bk float64, deps agentDeps) []TimelineEvent {
	winHi := 0.0
	for _, a := range g {
		end := a.onset
		if a.recovered != 0 {
			end = a.recovered
		}
		winHi = math.Max(winHi, end)
	}
	winLo, winHi := first-1200, winHi+bk
	timeline := []TimelineEvent{}
	for _, c := range changes {
		if c.t < winLo || c.t > winHi || c.minor {
			continue
		}
		if slices.ContainsFunc(g, func(a *anomaly) bool { return touches(c, a, deps) }) {
			timeline = append(timeline, TimelineEvent{T: c.t, Type: "change", Text: c.text, Actor: new(c.actor)})
		}
	}
	for _, a := range g {
		timeline = append(timeline, TimelineEvent{T: a.onset, Type: "anomaly", Text: went(a)})
		if a.recovered != 0 {
			timeline = append(timeline, TimelineEvent{T: a.recovered, Type: "recovered", Text: a.label + " of " + a.name + " back to normal"})
		}
	}
	typeOrder := map[string]int{"change": 0, "anomaly": 1, "recovered": 2}
	sort.SliceStable(timeline, func(i, j int) bool {
		if timeline[i].T != timeline[j].T {
			return timeline[i].T < timeline[j].T
		}
		return typeOrder[timeline[i].Type] < typeOrder[timeline[j].Type]
	})
	return timeline
}

func evidenceOf(cands []candidate) []Evidence {
	evidence := make([]Evidence, 0, len(cands))
	for _, c := range cands {
		a := c.a
		line := fmt.Sprintf("%s of %s: %s → %s (worst %s) from %s UTC", a.label, a.name, fmtValue(a.signal, a.before),
			fmtValue(a.signal, a.after), fmtValue(a.signal, a.worst), hhmm(a.onset))
		if a.recovered != 0 {
			line += ", recovered " + hhmm(a.recovered)
		} else {
			line += ", still bad"
		}
		if (a.extra.dict || strings.HasSuffix(a.signal, "errors")) && len(a.extra.list) > 0 {
			line += "; error: " + a.extra.list[0]
		}
		evidence = append(evidence, Evidence{Text: line, Layer: a.layer, Score: c.score})
	}
	return evidence
}

func buildIncident(g []*anomaly, changes []*change, bk float64, deps agentDeps, agentNames []string) Incident {
	first := g[0].onset
	for _, a := range g[1:] {
		first = math.Min(first, a.onset)
	}
	cands := rankCandidates(g, first, changes, bk, deps)
	top := cands[0]
	root, ch := top.a, top.change
	symptom := symptomOf(g, root)

	hit, affected := map[string]bool{}, map[string]bool{}
	for _, a := range g {
		if a.agent != "" {
			affected[a.agent] = true
			if a.layer == "agent" {
				hit[a.agent] = true
			}
		}
	}
	for _, name := range agentNames {
		if deps[name][root.entity] {
			affected[name] = true
		}
	}
	agents := sortedKeys(affected)

	why := went(root) + " at " + hhmm(root.onset) + " UTC"
	var changeText *string
	if ch != nil {
		why = fmt.Sprintf("%s at %s UTC, then %s", ch.text, hhmm(ch.t), went(root))
		changeText = new(ch.text)
	}
	candidates := make([]RootCandidate, 0, min(5, len(cands)))
	for _, c := range cands[:min(5, len(cands))] {
		rc := RootCandidate{Layer: c.a.layer, Entity: c.a.name, Signal: c.a.label, Score: c.score}
		if c.change != nil {
			rc.Change = new(c.change.text)
		}
		candidates = append(candidates, rc)
	}
	severity := "warning"
	if symptom.signal == "errors" || symptom.signal == "refusals" || symptom.signal == "escalations" || len(agents) > 1 {
		severity = "critical"
	}
	title := capitalize(symptom.label) + " of " + symptom.name
	if symptom.layer == "agent" && len(hit) > 1 {
		title += fmt.Sprintf(" and %d more agent(s)", len(hit)-1)
	}
	inc := Incident{
		ID:       fmt.Sprintf("%d-%s-%s", int64(first), root.signal, root.name),
		Started:  first,
		Status:   "ongoing",
		Severity: severity,
		Title:    title,
		Symptom: fmt.Sprintf("%s of %s: %s → %s from %s UTC", symptom.label, symptom.name,
			fmtValue(symptom.signal, symptom.before), fmtValue(symptom.signal, symptom.after), hhmm(symptom.onset)),
		RootCause: RootCause{
			Layer: root.layer, Entity: root.name, Signal: root.label, Summary: why, Change: changeText,
			Confidence: confidenceOf(g, top, first, bk), Fix: fixFor(root, ch),
		},
		Candidates:     candidates,
		AffectedAgents: agents,
		Evidence:       evidenceOf(cands),
		Timeline:       incidentTimeline(g, changes, first, bk, deps),
	}
	if !slices.ContainsFunc(g, func(a *anomaly) bool { return a.recovered == 0 }) {
		resolved := 0.0
		for _, a := range g {
			resolved = math.Max(resolved, a.recovered)
		}
		inc.Status, inc.Resolved = "resolved", &resolved
	}
	return inc
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// nameOf is an entity without its kind ("model:mac-agent" is "mac-agent").
func nameOf(ent string) string {
	if _, name, ok := strings.Cut(ent, ":"); ok {
		return name
	}
	return ent
}

func detectAnomalies(in *rcaInput, end float64, bucket int) []*anomaly {
	var anomalies []*anomaly
	for _, ss := range buildSignals(in) {
		def := signalByName[ss.sig]
		for _, ent := range ss.series.ents {
			pts := ss.series.pts[ent]
			if ent == "" || len(pts) < 7 {
				continue
			}
			var found []anomaly
			if def.unit == "%" {
				found = detectRate(pts, def.bad, def.minDelta)
			} else {
				minBefore, minAfter := 4, 3
				if def.layer == "agent" {
					minBefore, minAfter = 8, 4
				}
				found = detect(pts, def.bad, def.minDelta, def.floor, def.ratio, minBefore, minAfter)
			}
			for _, a := range found {
				a.entity, a.agent = entityOf(ss.sig, ent)
				a.signal, a.layer, a.label, a.name = ss.sig, def.layer, def.label, nameOf(ent)
				anomalies = append(anomalies, &a)
			}
		}
	}
	for _, a := range versionAnomalies(in.versions, end, bucket) {
		anomalies = append(anomalies, &a)
	}
	return anomalies
}

// setPreviousVersions gives each prompt change the version before it, for the rollback advice.
func setPreviousVersions(changes []*change, versionRows []chRow) {
	lastPV := map[string]string{}
	for _, c := range changes {
		if c.kind == "prompt" {
			c.previous = lastPV[c.agent]
			lastPV[c.agent] = c.new
		}
	}
	rows := slices.Clone(versionRows)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].f("first") < rows[j].f("first") })
	versions := map[string][]string{}
	for _, r := range rows {
		versions[r.str("ent")] = append(versions[r.str("ent")], r.str("pv"))
	}
	for _, c := range changes {
		if c.kind != "prompt" || c.previous != "" {
			continue
		}
		for _, v := range versions[c.agent] {
			if v != c.new {
				c.previous = v
			}
		}
	}
}

// analyze is the root cause analysis of the query results of one window.
func analyze(in *rcaInput, deps agentDeps, hours, end float64, bucket int, notes []string) *IncidentReport {
	changes := buildChanges(in)
	setPreviousVersions(changes, in.versions)
	anomalies := detectAnomalies(in, end, bucket)
	agentNames := make([]string, 0, len(deps))
	for name := range deps {
		agentNames = append(agentNames, name)
	}
	sort.Strings(agentNames)
	incidents := groupIncidents(anomalies, changes, bucket, deps, agentNames)
	out := []ChangeEvent{}
	for _, c := range changes {
		if !c.minor {
			out = append(out, ChangeEvent{T: c.t, Text: c.text, Actor: c.actor, Kind: c.kind})
		}
	}
	if notes == nil {
		notes = []string{}
	}
	return &IncidentReport{
		Window:    IncidentWindow{Start: end - hours*3600, End: end, Hours: hours, BucketS: bucket},
		Incidents: incidents,
		Changes:   out,
		Notes:     notes,
		Markdown:  incidentsMarkdown(incidents, hours),
	}
}

func incidentsMarkdown(incidents []Incident, hours float64) string {
	h := strconv.FormatFloat(hours, 'g', 6, 64)
	if len(incidents) == 0 {
		return fmt.Sprintf("## No incidents in the last %s h\n\nNo agent, gateway, database or vector-search signal moved "+
			"out of its normal range.", h)
	}
	md := []string{fmt.Sprintf("## %d incident(s) in the last %s h", len(incidents), h), ""}
	for _, i := range incidents {
		rc := i.RootCause
		agents := strings.Join(i.AffectedAgents, ", ")
		if agents == "" {
			agents = "-"
		}
		md = append(md,
			fmt.Sprintf("### %s (%s, since %s UTC)", i.Title, i.Status, hhmm(i.Started)), "",
			"- **Symptom:** "+i.Symptom,
			fmt.Sprintf("- **Root cause (%s confidence):** %s / %s: %s", rc.Confidence, rc.Layer, rc.Entity, rc.Summary),
			"- **Fix:** "+rc.Fix,
			"- **Affected agents:** "+agents, "", "**Timeline (UTC):**")
		for _, e := range i.Timeline {
			md = append(md, fmt.Sprintf("- %s %s: %s", hhmm(e.T), e.Type, e.Text))
		}
		md = append(md, "")
	}
	return strings.Join(md, "\n")
}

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
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	evalsSetting       = "evals"
	sqlEvalInterval    = 30 * time.Second
	sqlEvalWindowMin   = 5
	recallEvalInterval = time.Minute
	changeInterval     = 20 * time.Second
	latestScoresMaxAge = 5 * time.Minute
	evalQueryTimeout   = 10 * time.Second
	recallQueryTimeout = 20 * time.Second
)

// EvalsConfig says what the evals look at. Recall is off until a probe is configured, since it needs a vector table
// and a set of questions with known embeddings.
type EvalsConfig struct {
	// SQLDatabases are scored from pg_stat_monitor; empty means every database the agents use.
	SQLDatabases []string `json:"sql_databases,omitempty"`
	// ChangeDatabases are watched for settings and index changes; empty means every database the agents use.
	ChangeDatabases []string     `json:"change_databases,omitempty"`
	Recall          *RecallProbe `json:"recall,omitempty"`
}

// RecallProbe compares approximate (HNSW) with exact nearest neighbours for stored questions.
type RecallProbe struct {
	Database        string `json:"database"`
	Table           string `json:"table"`
	Column          string `json:"column"`
	QuestionsTable  string `json:"questions_table"`
	QuestionsColumn string `json:"questions_column"`
	Questions       int    `json:"questions,omitempty"`
}

func (p *RecallProbe) valid() bool {
	for _, v := range []string{p.Table, p.Column, p.QuestionsTable, p.QuestionsColumn} {
		if !identRE.MatchString(v) {
			return false
		}
	}
	return p.Database != ""
}

type sqlScore struct {
	TS             float64        `json:"ts"`
	Agent          string         `json:"agent"`
	Tool           string         `json:"tool"`
	PromptVersion  string         `json:"prompt_version"`
	QueryID        string         `json:"queryid"`
	Score          int            `json:"score"`
	Reasons        []string       `json:"reasons"`
	MeanMS         float64        `json:"mean_ms"`
	Calls          int64          `json:"calls"`
	Query          string         `json:"query"`
	SuggestedIndex map[string]any `json:"suggested_index"`
}

type evalState struct {
	mu        sync.Mutex
	scores    map[string]*sqlScore
	recall    map[string]any
	status    map[string]string
	snapshots map[string]map[string]string
}

func newEvalState() *evalState {
	st := &evalState{scores: map[string]*sqlScore{}, snapshots: map[string]map[string]string{}, status: map[string]string{}}
	for _, k := range []string{"sql_eval", "recall_eval", "db_changes", "gateway_changes"} {
		st.status[k] = "not run yet"
	}
	return st
}

func (s *Service) evalsConfig() EvalsConfig {
	var c EvalsConfig
	if _, err := models.GetAIAgentSetting(s.db.Querier, evalsSetting, &c); err != nil {
		s.l.Warnf("Failed to read the evals config: %v.", err)
	}
	return c
}

// agentDatabases are the databases agents depend on ("db:<name>") or were given.
func (s *Service) agentDatabases() []string {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var res []string
	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			res = append(res, d)
		}
	}
	for _, a := range agents {
		for _, d := range a.Info.Depends {
			if name, ok := strings.CutPrefix(d, "db:"); ok {
				add(name)
			}
		}
		for _, d := range a.Info.Databases {
			add(d)
		}
	}
	sort.Strings(res)
	return res
}

func (s *Service) runEvals(ctx context.Context) {
	loops := []struct {
		name     string
		interval time.Duration
		fn       func(context.Context) (string, error)
	}{
		{"sql_eval", sqlEvalInterval, s.sqlEvalOnce},
		{"recall_eval", recallEvalInterval, s.recallEvalOnce},
		{"db_changes", changeInterval, s.dbChangeOnce},
		{"gateway_changes", changeInterval, s.gatewayChangeOnce},
	}
	for _, loop := range loops {
		go func() {
			t := time.NewTimer(3 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				res, err := loop.fn(ctx)
				now := time.Now().UTC().Format("15:04:05")
				s.ev.mu.Lock()
				if err != nil {
					s.ev.status[loop.name] = fmt.Sprintf("failed at %s: %s", now, truncate(firstLine(err.Error()), 200))
				} else {
					s.ev.status[loop.name] = fmt.Sprintf("ok at %s UTC, %s", now, res)
				}
				s.ev.mu.Unlock()
				if err != nil {
					s.l.Debugf("Eval %s failed: %v.", loop.name, err)
				}
				t.Reset(loop.interval)
			}
		}()
	}
}

// evalExec runs read-only SQL for the evals; admin connects as the governance admin role, which may read user tables.
func (s *Service) evalExec(ctx context.Context, database, statement string, admin bool, args ...string) (*ExecResult, error) {
	return s.evalExecTimeout(ctx, evalQueryTimeout, database, statement, admin, args...)
}

func (s *Service) evalExecTimeout(ctx context.Context, timeout time.Duration, database, statement string, admin bool, args ...string) (*ExecResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	return s.exec(ctx, ExecRequest{
		Database: database, Statement: statement, Args: args, Admin: admin, ReadOnly: true,
		Timeout: timeout, MaxRows: 1000,
	})
}

func cellString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func cellFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	case int64:
		return float64(x)
	}
	return 0
}

const agentQueryStatsSQL = `SELECT queryid::text, comments, max(query), sum(calls)::bigint, sum(total_exec_time),
       sum(shared_blks_hit + shared_blks_read)::bigint
FROM pg_stat_monitor
WHERE comments LIKE '%prompt_version=%' AND query NOT ILIKE 'EXPLAIN%' AND datname = current_database()
  AND bucket_start_time >= now() - make_interval(mins => $1::int)
GROUP BY queryid, comments`

var (
	commentKVRE = regexp.MustCompile(`(\w[\w.\-]*)='([^']*)'`)
	typedParam  = regexp.MustCompile(`(?i)\b(interval|date|timestamptz|timestamp|time)\s+(\$\d+)`)
)

func parseComments(text string) map[string]string {
	res := map[string]string{}
	for _, m := range commentKVRE.FindAllStringSubmatch(text, -1) {
		v, err := url.QueryUnescape(m[2])
		if err != nil {
			v = m[2]
		}
		res[m[1]] = v
	}
	return res
}

type queryStats struct {
	query  string
	calls  int64
	total  float64
	blocks int64
}

type planAnalysis struct {
	seqScans []struct {
		relation string
		rows     int64
	}
	sorts []struct {
		rows       int64
		underLimit bool
	}
	suggested map[string]any
}

// score is the SQL quality score of a query shape: 100 minus penalties for big sequential scans, big sorts without a
// limit, many buffers per call and slow calls.
func score(st queryStats, a *planAnalysis) (int, []string) {
	s, reasons := 100, []string{}
	if a != nil {
		var big []string
		for _, x := range a.seqScans {
			if x.rows > 10000 {
				big = append(big, fmt.Sprintf("%s (~%d rows)", x.relation, x.rows))
			}
		}
		if len(big) > 0 {
			s -= 40
			reasons = append(reasons, "seq scan on "+strings.Join(big, ", "))
		}
		var maxSort int64
		for _, x := range a.sorts {
			if x.rows > 10000 && !x.underLimit {
				maxSort = max(maxSort, x.rows)
			}
		}
		if maxSort > 0 {
			s -= 10
			reasons = append(reasons, fmt.Sprintf("sort of ~%d rows without limit pushdown", maxSort))
		}
	}
	calls := float64(max(st.calls, 1))
	if float64(st.blocks)/calls > 1000 {
		s -= 20
		reasons = append(reasons, fmt.Sprintf("%.0f shared blocks per call", float64(st.blocks)/calls))
	}
	if st.total/calls > 50 {
		s -= 15
		reasons = append(reasons, fmt.Sprintf("mean time %.1f ms", st.total/calls))
	}
	return max(s, 0), reasons
}

// sorts lists the plan's sorts with the rows they sort and whether a Limit right above bounds them.
func sorts(root map[string]any) []struct {
	rows       int64
	underLimit bool
} {
	var res []struct {
		rows       int64
		underLimit bool
	}
	var walk func(n, parent map[string]any)
	walk = func(n, parent map[string]any) {
		if t := n["Node Type"]; t == "Sort" || t == "Incremental Sort" {
			rows := planRows(n)
			if kids := children(n); len(kids) > 0 {
				rows = 0
				for _, c := range kids {
					rows = max(rows, planRows(c))
				}
			}
			res = append(res, struct {
				rows       int64
				underLimit bool
			}{int64(rows), parent != nil && parent["Node Type"] == "Limit"})
		}
		for _, c := range children(n) {
			walk(c, n)
		}
	}
	if top := planNode(root); top != nil {
		walk(top, nil)
	}
	return res
}

func (s *Service) analyzeQuery(ctx context.Context, database, query string) (*planAnalysis, error) {
	q := typedParam.ReplaceAllString(strings.TrimRight(strings.TrimSpace(stripComments(query)), ";"), "${2}::${1}")
	res, err := s.evalExec(ctx, database, explainStatement(q), true)
	if err != nil {
		return nil, err
	}
	root, err := parsePlan(firstText(res))
	if err != nil {
		return nil, err
	}
	scans, suggested := seqScans(root)
	a := &planAnalysis{sorts: sorts(root), suggested: suggested}
	for _, sc := range scans {
		rows := int64(sc.PlanRows)
		if r, err := s.evalExec(ctx, database, `SELECT GREATEST(reltuples, 0)::bigint FROM pg_class WHERE oid = to_regclass($1)`,
			false, sc.Qualified); err == nil && len(r.Rows) > 0 && len(r.Rows[0]) > 0 {
			rows = max(rows, int64(cellFloat(r.Rows[0][0])))
		}
		a.seqScans = append(a.seqScans, struct {
			relation string
			rows     int64
		}{sc.Relation, rows})
	}
	return a, nil
}

func (s *Service) sqlEvalOnce(ctx context.Context) (string, error) {
	cfg := s.evalsConfig()
	dbs := cfg.SQLDatabases
	if len(dbs) == 0 {
		dbs = s.agentDatabases()
	}
	type key struct{ db, queryid, agent, tool, pv string }
	groups := map[key]*queryStats{}
	var order []key
	var lastErr error
	for _, db := range dbs {
		res, err := s.evalExec(ctx, db, agentQueryStatsSQL, false, strconv.Itoa(sqlEvalWindowMin))
		if err != nil {
			lastErr = err
			continue
		}
		for _, row := range res.Rows {
			if len(row) < 6 {
				continue
			}
			c := parseComments(cellString(row[1]))
			if c["agent"] == "" {
				continue
			}
			k := key{db, cellString(row[0]), c["agent"], c["tool"], c["prompt_version"]}
			g, ok := groups[k]
			if !ok {
				g = &queryStats{query: cellString(row[2])}
				groups[k] = g
				order = append(order, k)
			}
			g.calls += int64(cellFloat(row[3]))
			g.total += cellFloat(row[4])
			g.blocks += int64(cellFloat(row[5]))
		}
	}
	if len(groups) == 0 && lastErr != nil {
		return "", lastErr
	}
	plans := map[string]*planAnalysis{}
	now := float64(time.Now().UnixNano()) / 1e9
	for _, k := range order {
		g := groups[k]
		pk := k.db + "/" + k.queryid
		a, done := plans[pk]
		if !done {
			var err error
			if a, err = s.analyzeQuery(ctx, k.db, g.query); err != nil {
				s.l.Debugf("EXPLAIN failed for queryid %s: %v.", k.queryid, err)
				a = nil
			}
			plans[pk] = a
		}
		sc, reasons := score(*g, a)
		var suggested map[string]any
		if a == nil {
			reasons = append(reasons, "plan unavailable")
		} else {
			suggested = a.suggested
		}
		meanMS := math.Round(g.total/float64(max(g.calls, 1))*100) / 100
		rec := &sqlScore{
			TS: now, Agent: k.agent, Tool: k.tool, PromptVersion: k.pv, QueryID: k.queryid, Score: sc, Reasons: reasons,
			MeanMS: meanMS, Calls: g.calls, Query: truncateRunes(stripComments(g.query), 300), SuggestedIndex: suggested,
		}
		s.ev.mu.Lock()
		s.ev.scores[strings.Join([]string{k.queryid, k.agent, k.tool, k.pv}, "\x00")] = rec
		s.ev.mu.Unlock()
		s.emitEvent(ctx, "sql.eval",
			fmt.Sprintf("SQL eval %s/%s %s queryid %s: score %d", k.agent, k.tool, k.pv, k.queryid, sc),
			map[string]string{
				"agent": k.agent, "tool": k.tool, "prompt_version": k.pv, "queryid": k.queryid,
				"score": strconv.Itoa(sc), "reasons": strings.Join(reasons, "; "),
				"mean_ms": strconv.FormatFloat(meanMS, 'f', -1, 64), "calls": strconv.FormatInt(g.calls, 10),
			})
	}
	return fmt.Sprintf("%d queries scored", len(groups)), nil
}

func (s *Service) recallEvalOnce(ctx context.Context) (string, error) {
	p := s.evalsConfig().Recall
	if p == nil {
		return "no recall probe configured", nil
	}
	if !p.valid() {
		return "", fmt.Errorf("invalid recall probe configuration")
	}
	n := p.Questions
	if n <= 0 {
		n = 20
	}
	questions, err := s.evalExec(ctx, p.Database, fmt.Sprintf(
		`SELECT %[2]s::text FROM %[1]s WHERE %[2]s IS NOT NULL ORDER BY id LIMIT %[3]d`, p.QuestionsTable, p.QuestionsColumn, n), true)
	if err != nil {
		return "", err
	}
	// One statement per question (an HNSW scan rescanned with a per-row embedding returns wrong neighbours); "+ 0" keeps
	// the exact list off the index.
	q := fmt.Sprintf(`SELECT
  (SELECT string_agg(d.id::text, ',') FROM (SELECT id FROM %[1]s ORDER BY %[2]s <=> $1::vector LIMIT 10) d),
  (SELECT string_agg(d.id::text, ',') FROM (SELECT id FROM %[1]s ORDER BY (%[2]s <=> $1::vector) + 0 LIMIT 10) d),
  current_setting('hnsw.ef_search', true)`,
		p.Table, p.Column)
	res := &ExecResult{}
	for _, row := range questions.Rows {
		if len(row) == 0 {
			continue
		}
		r, err := s.evalExecTimeout(ctx, recallQueryTimeout, p.Database, q, true, cellString(row[0]))
		if err != nil {
			return "", err
		}
		res.Rows = append(res.Rows, r.Rows...)
	}
	var sum float64
	for _, row := range res.Rows {
		ann := map[string]bool{}
		for _, id := range strings.Split(cellString(row[0]), ",") {
			ann[id] = true
		}
		hit := 0
		for _, id := range strings.Split(cellString(row[1]), ",") {
			if id != "" && ann[id] {
				hit++
			}
		}
		sum += float64(hit) / 10
	}
	if len(res.Rows) == 0 {
		return "recall@10 None", nil
	}
	recall := math.Round(sum/float64(len(res.Rows))*10000) / 10000
	// the setting exists only once pgvector is loaded in the session, so it is read in the same statement
	ef := -1
	if len(res.Rows[0]) > 2 {
		if v, err := strconv.Atoi(cellString(res.Rows[0][2])); err == nil {
			ef = v
		}
	}
	present := false
	if r, err := s.evalExec(ctx, p.Database, `SELECT count(*) FROM pg_indexes WHERE tablename = $1 AND indexdef ILIKE '%USING hnsw%'`,
		false, p.Table); err == nil && len(r.Rows) > 0 {
		present = cellFloat(r.Rows[0][0]) > 0
	}
	var efValue any = ef
	if ef < 0 {
		efValue = nil
	}
	s.ev.mu.Lock()
	s.ev.recall = map[string]any{
		"recall_at_10": recall, "questions": len(res.Rows), "ef_search": efValue, "index_present": present,
		"ts": float64(time.Now().UnixNano()) / 1e9,
	}
	s.ev.mu.Unlock()
	presence := "absent"
	if present {
		presence = "present"
	}
	efText := "None"
	if ef >= 0 {
		efText = strconv.Itoa(ef)
	}
	s.emitEvent(ctx, "vector.recall",
		fmt.Sprintf("vector recall@10 %s (ef_search %s, hnsw index %s)", strconv.FormatFloat(recall, 'f', -1, 64), efText, presence),
		map[string]string{
			"recall_at_10": strconv.FormatFloat(recall, 'f', -1, 64), "ef_search": strconv.Itoa(ef),
			"index_present": strconv.FormatBool(present),
		})
	return "recall@10 " + strconv.FormatFloat(recall, 'f', -1, 64), nil
}

// schemaSnapshot keys settings changed from their defaults and every user index, so two snapshots diff into changes.
func (s *Service) schemaSnapshot(ctx context.Context, db string, clusterSettings bool) (map[string]string, error) {
	snap := map[string]string{}
	queries := []struct {
		prefix, sql string
	}{
		{"setting:", `SELECT name, setting FROM pg_settings WHERE source IN ('database', 'user')`},
		{"index:", `SELECT schemaname || '.' || indexname, indexdef FROM pg_indexes
			WHERE schemaname NOT IN ('pg_catalog', 'information_schema')`},
	}
	if clusterSettings {
		queries = append([]struct{ prefix, sql string }{{"setting:", `SELECT name, setting FROM pg_file_settings
			WHERE sourcefile LIKE '%postgresql.auto.conf' AND error IS NULL`}}, queries...)
	}
	for _, q := range queries {
		res, err := s.evalExec(ctx, db, q.sql, true)
		if err != nil {
			return nil, err
		}
		for _, row := range res.Rows {
			if len(row) >= 2 {
				snap[q.prefix+cellString(row[0])] = cellString(row[1])
			}
		}
	}
	return snap, nil
}

func changeVerb(old, cur *string) string {
	switch {
	case old == nil:
		return "added"
	case cur == nil:
		return "removed"
	default:
		return "changed"
	}
}

func orDash(v *string) string {
	if v == nil || *v == "" {
		return "-"
	}
	return *v
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// diff turns two snapshots into db.change events, the change timeline the RCA reads.
func diff(prev, snap map[string]string, event func(key string, old, cur *string)) int {
	if prev == nil {
		return 0
	}
	keys := map[string]bool{}
	for k := range prev {
		keys[k] = true
	}
	for k := range snap {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	n := 0
	for _, k := range sorted {
		var old, cur *string
		if v, ok := prev[k]; ok {
			old = &v
		}
		if v, ok := snap[k]; ok {
			cur = &v
		}
		if deref(old) == deref(cur) && (old == nil) == (cur == nil) {
			continue
		}
		event(k, old, cur)
		n++
	}
	return n
}

func (s *Service) dbChangeOnce(ctx context.Context) (string, error) {
	cfg := s.evalsConfig()
	dbs := cfg.ChangeDatabases
	if len(dbs) == 0 {
		dbs = s.agentDatabases()
	}
	n := 0
	for i, db := range dbs {
		// ALTER SYSTEM is cluster-wide: read it from the first database only
		snap, err := s.schemaSnapshot(ctx, db, i == 0)
		if err != nil {
			return "", err
		}
		s.ev.mu.Lock()
		prev := s.ev.snapshots[db]
		s.ev.snapshots[db] = snap
		s.ev.mu.Unlock()
		n += diff(prev, snap, func(key string, old, cur *string) {
			kind, obj, _ := strings.Cut(key, ":")
			change := changeVerb(old, cur)
			s.emitEvent(ctx, "db.change", fmt.Sprintf("%s: %s %s %s: %s -> %s", db, kind, obj, change, orDash(old), orDash(cur)),
				map[string]string{
					"database": db, "kind": kind, "object": obj, "change": change, "old": deref(old), "new": deref(cur),
				})
		})
	}
	return fmt.Sprintf("%d changes", n), nil
}

// gatewayChangeOnce watches the model behind each gateway model name; a swap there changes every agent using the name.
func (s *Service) gatewayChangeOnce(ctx context.Context) (string, error) {
	routes, err := s.gw.ModelRoutes(ctx)
	if err != nil {
		return "", err
	}
	snap := make(map[string]string, len(routes))
	for name, route := range routes {
		snap["model:"+name] = route
	}
	s.ev.mu.Lock()
	prev, seen := s.ev.snapshots["gateway"]
	s.ev.snapshots["gateway"] = snap
	s.ev.mu.Unlock()
	if !seen {
		prev = nil
	}
	n := diff(prev, snap, func(key string, old, cur *string) {
		change := changeVerb(old, cur)
		obj := strings.TrimPrefix(key, "model:")
		s.emitEvent(ctx, "db.change", fmt.Sprintf("gateway: %s %s: %s -> %s", key, change, orDash(old), orDash(cur)),
			map[string]string{
				"database": "gateway", "kind": "model", "object": obj, "change": change, "old": deref(old), "new": deref(cur),
			})
	})
	return fmt.Sprintf("%d changes", n), nil
}

// emitEvent writes an event where PMM keeps agents' telemetry, so dashboards and the RCA read it with the rest.
func (s *Service) emitEvent(ctx context.Context, name, body string, attrs map[string]string) {
	if s.otel == nil {
		return
	}
	la := map[string]string{"event.name": name}
	for k, v := range attrs {
		la[k] = v
	}
	tx, err := s.otel.BeginTx(ctx, nil)
	if err != nil {
		s.l.Debugf("Event %s not written: %v.", name, err)
		return
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO otel.logs (Timestamp, ServiceName, SeverityText, SeverityNumber, Body,
		LogAttributes, ResourceAttributes, ScopeName)`)
	if err == nil {
		_, err = stmt.ExecContext(ctx, time.Now(), "pmm-managed", "INFO", uint8(9), body, la, //nolint:mnd
			map[string]string{"service.name": "pmm-managed"}, "pmm-ai-agents")
	}
	if err == nil {
		err = tx.Commit()
	} else {
		_ = tx.Rollback()
	}
	if err != nil {
		s.l.Debugf("Event %s not written: %v.", name, err)
	}
}

func (s *Service) evalsView(w http.ResponseWriter, _ *http.Request, _ []string) {
	cutoff := float64(time.Now().Add(-latestScoresMaxAge).UnixNano()) / 1e9
	s.ev.mu.Lock()
	scores := make([]*sqlScore, 0, len(s.ev.scores))
	for _, r := range s.ev.scores {
		if r.TS >= cutoff {
			scores = append(scores, r)
		}
	}
	recall := s.ev.recall
	status := make(map[string]string, len(s.ev.status))
	for k, v := range s.ev.status {
		status[k] = v
	}
	s.ev.mu.Unlock()
	sort.Slice(scores, func(i, j int) bool {
		a, b := scores[i], scores[j]
		if a.Agent != b.Agent {
			return a.Agent < b.Agent
		}
		if a.PromptVersion != b.PromptVersion {
			return a.PromptVersion < b.PromptVersion
		}
		return a.Score < b.Score
	})
	var r any = map[string]any{}
	if recall != nil {
		r = recall
	}
	writeJSON(w, http.StatusOK, map[string]any{"sql": scores, "recall": r, "status": status})
}

func (s *Service) getEvalsConfig(w http.ResponseWriter, _ *http.Request, _ []string) {
	writeJSON(w, http.StatusOK, s.evalsConfig())
}

func (s *Service) setEvalsConfig(w http.ResponseWriter, r *http.Request, _ []string) {
	var c EvalsConfig
	if err := readJSON(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if c.Recall != nil && !c.Recall.valid() {
		writeError(w, http.StatusBadRequest, "recall: database, and table, column, questions_table, questions_column as plain identifiers")
		return
	}
	if err := models.SetAIAgentSetting(s.db.Querier, evalsSetting, c); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(s.actor(r), "*", "evals.config", "", "ok", c)
	writeJSON(w, http.StatusOK, c)
}

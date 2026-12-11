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
	"crypto/subtle"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/version"
)

const (
	gatewaySecretEnv    = "PMM_AI_AGENTS_GATEWAY_SECRET" //nolint:gosec
	gatewaySecretHeader = "X-Pmm-Gateway-Secret"         //nolint:gosec
	agentKeyHeader      = "X-Litellm-Api-Key"
	explainTimeout      = 5 * time.Second
	topQueriesWindow    = 15 * time.Minute
	defaultTopQueries   = 5
	maxTopQueries       = 50
	// Over-fetching leaves enough rows once PMM's own monitoring queries are filtered out.
	topQueriesOverfetch = 8
	auditArgRunes       = 500
)

// sqlExecutor is what the app_db tools need from the DBExecutor.
type sqlExecutor interface {
	Exec(ctx context.Context, r ExecRequest) (*ExecResult, error)
}

// refusal is a tool answer with its own status instead of "ok".
type refusal struct {
	status, message string
}

func (r *refusal) Error() string { return r.message }

type topQueriesIn struct {
	Limit     *int   `json:"limit,omitempty"`
	ActingFor string `json:"acting_for,omitempty" jsonschema:"the end user this call is made for, when the agent acts for one"`
}

type explainIn struct {
	Query     string `json:"query"`
	ActingFor string `json:"acting_for,omitempty" jsonschema:"the end user this call is made for, when the agent acts for one"`
}

type createIndexIn struct {
	Table     string `json:"table"`
	Column    string `json:"column"`
	ActingFor string `json:"acting_for,omitempty" jsonschema:"the end user this call is made for, when the agent acts for one"`
}

type runSQLIn struct {
	SQL       string `json:"sql"`
	ActingFor string `json:"acting_for,omitempty" jsonschema:"the end user this call is made for, when the agent acts for one"`
}

// AppDBMCPHandler returns the app_db MCP server agents reach through the LLM gateway, which checks their keys and grants.
func (s *Service) AppDBMCPHandler() http.Handler {
	secret := os.Getenv(gatewaySecretEnv)
	server := mcp.NewServer(&mcp.Implementation{Name: "pmm-agent-governance", Version: version.Version}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name: "top_queries",
		Description: "Top queries of the shop database by total time over the last 15 minutes (PMM QAN, " +
			"pg_stat_monitor fallback).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in topQueriesIn) (*mcp.CallToolResult, map[string]any, error) {
		limit := defaultTopQueries
		if in.Limit != nil {
			limit = max(1, min(*in.Limit, maxTopQueries))
		}
		args := map[string]any{"limit": limit}
		return nil, s.guarded(req, secret, "top_queries", args, in.ActingFor, func(a *models.AIAgent) (map[string]any, error) { //nolint:contextcheck
			return s.topQueries(ctx, a, limit)
		}), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "explain",
		Description: "EXPLAIN (FORMAT JSON) a single SELECT; $n placeholders use GENERIC_PLAN. Returns the plan, " +
			"seq-scanned relations and a suggested index.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in explainIn) (*mcp.CallToolResult, map[string]any, error) {
		args := map[string]any{"query": truncateRunes(in.Query, auditArgRunes)}
		return nil, s.guarded(req, secret, "explain", args, in.ActingFor, func(a *models.AIAgent) (map[string]any, error) { //nolint:contextcheck
			return s.explain(ctx, a, in.Query)
		}), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "create_index",
		Description: "Request CREATE INDEX CONCURRENTLY on table(column). Never runs directly: creates an approval " +
			"for a DBA and returns its id.",
	}, func(_ context.Context, req *mcp.CallToolRequest, in createIndexIn) (*mcp.CallToolResult, map[string]any, error) {
		args := map[string]any{"table": in.Table, "column": in.Column}
		return nil, s.guarded(req, secret, "create_index", args, in.ActingFor, func(a *models.AIAgent) (map[string]any, error) { //nolint:contextcheck
			if !identRE.MatchString(in.Table) || !identRE.MatchString(in.Column) {
				return nil, &refusal{"invalid_arguments", "invalid table or column identifier"}
			}
			apArgs := map[string]any{"table": in.Table, "column": in.Column}
			if db := agentDatabase(a); db != "" {
				apArgs["database"] = db
			}
			id, err := models.CreateAIAgentApproval(s.db.Querier, a.Name, "create_index", apArgs, actingForOf(in.ActingFor, ""))
			if err != nil {
				return nil, err
			}
			return map[string]any{"status": "pending_approval", "approval_id": id}, nil
		}), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "run_sql",
		Description: "Run one SQL statement on the development copy of the shop database " +
			"(PostgreSQL 17, database shop_dev: customers, products, orders, schema_migrations). Reads return up to 100 " +
			"rows. Inserts, small updates and deletes, CREATE and ALTER ... ADD run directly. Destructive statements " +
			"(DROP, TRUNCATE, ALTER ... DROP, DELETE or UPDATE without WHERE or touching many rows) and writes to tables " +
			"the DBA requires approval for never run directly: " +
			"they become a pending approval for a human DBA and the tool returns its id.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in runSQLIn) (*mcp.CallToolResult, map[string]any, error) {
		args := map[string]any{"sql": truncateRunes(in.SQL, auditArgRunes)}
		return nil, s.guarded(req, secret, "run_sql", args, in.ActingFor, func(a *models.AIAgent) (map[string]any, error) { //nolint:contextcheck
			return s.runSQL(ctx, a, in.SQL, traceparent(req), actingForOf(in.ActingFor, in.SQL))
		}), nil
	})

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// The gateway calls with its own Host; the gateway secret, not the address, proves where a call comes from.
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		a, err := s.caller(secret, req.Header)
		if err != nil || a == nil {
			rw.Header().Set("Content-Type", "application/json")
			rw.Header().Set("WWW-Authenticate", "Bearer")
			rw.WriteHeader(http.StatusUnauthorized)
			_, _ = rw.Write([]byte(`{"error":"MCP calls must come through the LLM gateway with a known agent key"}`))
			return
		}
		h.ServeHTTP(rw, req)
	})
}

func bearer(v string) string {
	if len(v) >= 7 && strings.EqualFold(v[:7], "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return strings.TrimSpace(v)
}

// caller is the agent behind a call: the gateway adds its secret and forwards the agent's own key, which maps to one
// agent, so a key without the secret cannot bypass the gateway's MCP grants.
func (s *Service) caller(secret string, h http.Header) (*models.AIAgent, error) {
	if secret == "" || subtle.ConstantTimeCompare([]byte(h.Get(gatewaySecretHeader)), []byte(secret)) != 1 {
		return nil, nil //nolint:nilnil
	}
	return models.FindAIAgentByLLMKey(s.db.Querier, bearer(h.Get(agentKeyHeader)))
}

func traceparent(req *mcp.CallToolRequest) string {
	if req.Extra == nil {
		return ""
	}
	if tp := req.Extra.Header.Get("Traceparent"); traceparentRE.MatchString(tp) {
		return tp
	}
	return ""
}

// actingForOf is the end user a call is made for: the tool argument, else the user tag of the statement's comment.
func actingForOf(arg, statement string) string {
	if v := strings.TrimSpace(arg); v != "" {
		return truncate(unquoteValue(v), maxActingForLen)
	}
	return truncate(sqlCommentTags(statement)["user"], maxActingForLen)
}

// guarded runs a tool for its caller when the agent may call it, and audits the call.
func (s *Service) guarded(
	req *mcp.CallToolRequest, secret, tool string, args map[string]any, actingForArg string,
	fn func(a *models.AIAgent) (map[string]any, error),
) map[string]any {
	var h http.Header
	if req.Extra != nil {
		h = req.Extra.Header
	}
	a, err := s.caller(secret, h)
	if err != nil || a == nil {
		return map[string]any{"status": "unauthenticated", "message": "unknown caller"}
	}

	start := time.Now()
	out := toolOutcome(a, tool, fn)
	if out["status"] == "error" {
		s.l.Warnf("Tool %s failed for %s: %s.", tool, a.Name, out["message"])
	}
	sql, _ := args["sql"].(string)
	detail := map[string]any{
		"args": args, "duration_ms": round2(float64(time.Since(start).Microseconds()) / 1000), //nolint:mnd
		"database": agentDatabase(a),
	}
	if v := actingForOf(actingForArg, sql); v != "" {
		detail["acting_for"] = v
	}
	if id := traceIDOf(traceparent(req)); id != "" {
		detail["trace_id"] = id
	}
	if n, ok := out["rowcount"]; ok {
		detail["rows"] = n
	}
	if m, ok := out["message"]; ok {
		detail["message"] = m
	}
	if id, ok := out["approval_id"]; ok {
		detail["approval_id"] = id
	}
	status, _ := out["status"].(string)
	s.audit(a.Name, a.Name, "mcp.call", tool, status, detail)
	return out
}

func toolOutcome(a *models.AIAgent, tool string, fn func(a *models.AIAgent) (map[string]any, error)) map[string]any {
	if a.Blocked {
		return map[string]any{"status": "blocked", "message": "agent blocked by the DBA"}
	}
	if !slices.Contains(a.Permissions, tool) {
		return map[string]any{"status": "not_permitted", "message": "not permitted"}
	}
	res, err := fn(a)
	if err != nil {
		if r, ok := errors.AsType[*refusal](err); ok {
			return map[string]any{"status": r.status, "message": r.message}
		}
		return map[string]any{"status": "error", "message": fmt.Sprintf("%s failed: %s", tool, firstLine(err.Error()))}
	}
	out := map[string]any{"status": "ok"}
	maps.Copy(out, res)
	return out
}

func agentDatabase(a *models.AIAgent) string {
	if dbs := agentDatabases(a); len(dbs) > 0 {
		return dbs[0]
	}
	return ""
}

func (s *Service) exec(ctx context.Context, r ExecRequest) (*ExecResult, error) {
	ex, ok := s.dbExecutor().(sqlExecutor)
	if !ok {
		return nil, errors.New("no database executor is set up")
	}
	return ex.Exec(ctx, r)
}

// agentWorkload tells agents' SQL from PMM's own monitoring queries, which are noise for an agent reviewing it.
func agentWorkload(query, comments string) bool {
	return strings.Contains(query+" "+comments, "prompt_version")
}

func round2(f float64) float64 {
	return math.Round(f*100) / 100 //nolint:mnd
}

// firstText is the first cell of a result as text, as EXPLAIN (FORMAT JSON) returns its plan.
func firstText(r *ExecResult) string {
	if len(r.Rows) == 0 || len(r.Rows[0]) == 0 {
		return ""
	}
	s, _ := r.Rows[0][0].(string)
	return s
}

func (s *Service) topQueries(ctx context.Context, a *models.AIAgent, limit int) (map[string]any, error) {
	rows, err := s.qanTop(ctx, limit*topQueriesOverfetch)
	if err != nil {
		s.l.Infof("QAN top queries failed (%v), falling back to pg_stat_monitor.", err)
	}
	if res := filterWorkload(rows, limit); len(res) != 0 {
		return map[string]any{"queries": res}, nil
	}
	if err == nil {
		s.l.Info("QAN returned no rows, falling back to pg_stat_monitor.")
	}
	rows, err = s.pgsmTop(ctx, agentDatabase(a), limit*topQueriesOverfetch)
	if err != nil {
		return nil, err
	}
	return map[string]any{"queries": nonNilRows(filterWorkload(rows, limit))}, nil
}

func nonNilRows(rows []map[string]any) []map[string]any {
	if rows == nil {
		return []map[string]any{}
	}
	return rows
}

func filterWorkload(rows []map[string]any, limit int) []map[string]any {
	var res []map[string]any
	for _, r := range rows {
		q, _ := r["query"].(string)
		c, _ := r["comments"].(string)
		if agentWorkload(q, c) {
			res = append(res, r)
		}
		if len(res) == limit {
			break
		}
	}
	return res
}

// qanTop reads the top queries of every service from QAN, with the comments PMM stored as labels.
func (s *Service) qanTop(ctx context.Context, limit int) ([]map[string]any, error) {
	if s.qan == nil {
		return nil, errors.New("no QAN database")
	}
	rows, err := s.qan.QueryContext(ctx, `SELECT queryid, any(fingerprint), toInt64(sum(num_queries)),
		sum(m_query_time_sum), any(`+"`labels.key`"+`), any(`+"`labels.value`"+`)
		FROM metrics WHERE period_start >= ? AND queryid != ''
		GROUP BY queryid ORDER BY sum(m_query_time_sum) DESC LIMIT ?`,
		time.Now().Add(-topQueriesWindow).UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck
	var res []map[string]any
	for rows.Next() {
		var queryID, fingerprint string
		var calls int64
		var seconds float64
		var keys, values []string
		err := rows.Scan(&queryID, &fingerprint, &calls, &seconds, &keys, &values)
		if err != nil {
			return nil, err
		}
		var comments any
		if len(keys) != 0 {
			pairs := make([]string, 0, len(keys))
			for i, k := range keys {
				if i < len(values) {
					pairs = append(pairs, k+"='"+values[i]+"'")
				}
			}
			comments = strings.Join(pairs, ",")
		}
		res = append(res, map[string]any{
			"queryid": queryID, "query": fingerprint, "comments": comments, "calls": calls,
			"total_ms": round2(seconds * float64(time.Second/time.Millisecond)), "source": "pmm-qan",
		})
	}
	return res, rows.Err()
}

func (s *Service) pgsmTop(ctx context.Context, database string, limit int) ([]map[string]any, error) {
	r, err := s.exec(ctx, ExecRequest{
		Database: database,
		Statement: `SELECT queryid::text, max(query), max(comments), sum(calls)::bigint, sum(total_exec_time)::float8
			FROM pg_stat_monitor WHERE datname = current_database()
			GROUP BY queryid ORDER BY sum(total_exec_time) DESC LIMIT $1`,
		Args:     []string{strconv.Itoa(limit)},
		ReadOnly: true,
		MaxRows:  uint32(limit), //nolint:gosec
	})
	if err != nil {
		return nil, err
	}
	res := make([]map[string]any, 0, len(r.Rows))
	for _, row := range r.Rows {
		queryID, query, comments, calls, totalMS := row[0], row[1], row[2], row[3], row[4]
		c, _ := calls.(float64)
		ms, _ := totalMS.(float64)
		res = append(res, map[string]any{
			"queryid": queryID, "query": query, "comments": comments, "calls": int64(c),
			"total_ms": round2(ms), "source": "pg_stat_monitor",
		})
	}
	return res, nil
}

func (s *Service) explain(ctx context.Context, a *models.AIAgent, query string) (map[string]any, error) {
	q, err := singleSelect(query)
	if err != nil {
		return nil, &refusal{"invalid_query", err.Error()}
	}
	req := ExecRequest{Database: agentDatabase(a), Role: a.Info.DBRole, ReadOnly: true, Timeout: explainTimeout}
	req.Statement = explainStatement(q)
	r, err := s.exec(ctx, req)
	if err != nil {
		return nil, err
	}
	root, err := parsePlan(firstText(r))
	if err != nil {
		return nil, err
	}

	scans, suggested := seqScans(root)
	tableRows := make([]float64, len(scans))
	if len(scans) != 0 {
		names := make([]string, len(scans))
		for i, sc := range scans {
			names[i] = sc.Qualified
		}
		req.ServiceID = r.ServiceID
		req.Statement = `SELECT COALESCE((SELECT GREATEST(reltuples, 0)::bigint FROM pg_class WHERE oid = to_regclass(n)), 0)
			FROM unnest($1::text[]) WITH ORDINALITY AS t(n, i) ORDER BY i`
		req.Args = []string{pgTextArray(names)}
		// Table sizes only refine the estimate, so without them the plan rows stand.
		tr, err := s.exec(ctx, req)
		if err == nil {
			for i := range tableRows {
				tableRows[i] = cell(&tr.PostgreSQLExecuteResult, i, 0)
			}
		}
	}

	seq := make([]map[string]any, len(scans))
	for i, sc := range scans {
		seq[i] = map[string]any{
			"relation": sc.Relation, "estimated_rows": max(sc.PlanRows, tableRows[i]), "plan_rows": sc.PlanRows, "filter": sc.Filter,
		}
	}
	var suggestedIndex any
	if suggested != nil {
		suggestedIndex = suggested
	}
	return map[string]any{
		"query": q, "plan": root, "seq_scans": seq, "suggested_index": suggestedIndex,
		"total_cost": planNode(root)["Total Cost"],
	}, nil
}

func (s *Service) runSQL(ctx context.Context, a *models.AIAgent, statement, tp, actingFor string) (map[string]any, error) {
	kind, reason, q := classify(statement)
	if kind == sqlRefused {
		return nil, &refusal{"invalid_query", reason}
	}
	database := agentDatabase(a)
	if database == "" {
		return nil, fmt.Errorf("agent %s has no database", a.Name)
	}
	if kind == sqlDestructive {
		return s.holdSQL(a, q, database, "", reason, actingFor)
	}
	if kind == sqlWrite {
		access, err := GetDBAccess(s.db.Querier)
		if err != nil {
			return nil, err
		}
		if table := heldTable(q, access.ApprovalTables); table != "" {
			return s.holdSQL(a, q, database, "", "Writes to "+table+" need approval", actingFor)
		}
	}
	var serviceID string
	if kind == sqlWrite && deleteUpdateRE.MatchString(q) {
		r, err := s.exec(ctx, ExecRequest{
			Database: database, Role: a.Info.DBRole, Statement: "EXPLAIN (FORMAT JSON) " + q, ReadOnly: true, Timeout: explainTimeout,
		})
		if err != nil {
			return nil, err
		}
		serviceID = r.ServiceID
		root, err := parsePlan(firstText(r))
		if err != nil {
			return nil, err
		}
		if rows := estimatedRows(root); rows > blastRadiusRows {
			first := strings.ToUpper(strings.Fields(q)[0])
			return s.holdSQL(a, q, database, serviceID,
				fmt.Sprintf("%s would touch about %d rows (more than %d)", first, rows, blastRadiusRows), actingFor)
		}
	}

	tags := [][2]string{{"agent", a.Name}, {"tool", "run_sql"}, {"prompt_version", "v1"}}
	if actingFor != "" {
		tags = append(tags, [2]string{"user", actingFor})
	}
	if tp != "" {
		tags = append(tags, [2]string{"traceparent", tp})
	}
	r, err := s.exec(ctx, ExecRequest{
		ServiceID: serviceID,
		Database:  database,
		Role:      a.Info.DBRole,
		Statement: sqlComment(tags...) + q,
		ReadOnly:  kind == sqlRead,
		MaxRows:   defaultMaxRows,
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"kind": kind, "statement": q, "rowcount": r.RowsAffected}
	if r.Columns != nil {
		rows := r.Rows
		if rows == nil {
			rows = [][]any{}
		}
		out["columns"] = r.Columns
		out["rows"] = rows
	}
	return out, nil
}

// holdSQL turns a statement that must not run directly into a pending approval.
func (s *Service) holdSQL(a *models.AIAgent, q, database, serviceID, reason, actingFor string) (map[string]any, error) {
	args := map[string]any{"sql": q, "database": database, "reason": reason}
	if serviceID != "" {
		args["service_id"] = serviceID
	}
	id, err := models.CreateAIAgentApproval(s.db.Querier, a.Name, "run_sql", args, actingFor)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":      "pending_approval",
		"approval_id": id,
		"message":     fmt.Sprintf("not executed: %s. A DBA must approve request %d in PMM.", reason, id),
	}, nil
}

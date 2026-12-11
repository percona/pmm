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
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	actionRead  = "read"
	actionWrite = "write"
	actionDDL   = "ddl"

	decisionAuto     = "auto"
	decisionApproved = "approved"
	decisionRejected = "rejected"
	decisionPending  = "pending"
	decisionBlocked  = "blocked"

	sourcePMMTools = "pmm-tools"
	sourceQAN      = "qan"

	maxDataActions = 500
	maxActionHours = 24 * 30
)

const qanAgentActionsSQL = `
SELECT labels.value[indexOf(labels.key, 'agent')] AS agent,
       labels.value[indexOf(labels.key, 'user')] AS acting_for,
       labels.value[indexOf(labels.key, 'tool')] AS tool,
       queryid, any(database) AS database, any(fingerprint) AS statement,
       anyIf(labels.value[indexOf(labels.key, 'traceparent')], has(labels.key, 'traceparent')) AS traceparent,
       toUnixTimestamp(max(period_start)) AS last, sum(num_queries) AS calls,
       sum(m_rows_sent_sum + m_rows_affected_sum) AS rows, sum(m_query_time_sum) AS time_s
FROM pmm.metrics
WHERE period_start >= fromUnixTimestamp({from}) AND has(labels.key, 'agent')
GROUP BY agent, acting_for, tool, queryid
ORDER BY last DESC
LIMIT 1000`

var (
	leadingCommentRE = regexp.MustCompile(`(?s)^\s*/\*(.*?)\*/`)
	firstWordRE      = regexp.MustCompile(`^\s*([A-Za-z]+)`)
)

// DataAction is one thing an agent did in a database: a call of PMM's database tools, or a query QAN saw.
type DataAction struct {
	Time      string `json:"time"`
	Agent     string `json:"agent"`
	ActingFor string `json:"acting_for"`
	Tool      string `json:"tool"`
	Database  string `json:"database"`
	Kind      string `json:"kind"`
	Statement string `json:"statement"`
	// Rows and DurationMS are nil when the source does not say.
	Rows       *int64   `json:"rows"`
	DurationMS *float64 `json:"duration_ms"`
	Decision   string   `json:"decision"`
	DecidedBy  string   `json:"decided_by"`
	ApprovalID *int64   `json:"approval_id"`
	TraceID    string   `json:"trace_id"`
	QueryID    string   `json:"queryid"`
	Source     string   `json:"source"`

	at time.Time
}

// DataActionTotals counts the actions by kind and by the decisions that need attention.
type DataActionTotals struct {
	Reads    int `json:"reads"`
	Writes   int `json:"writes"`
	DDL      int `json:"ddl"`
	Pending  int `json:"pending"`
	Rejected int `json:"rejected"`
}

// sqlCommentTags returns the tags of a statement's leading sqlcommenter comment, such as agent, tool and user.
func sqlCommentTags(statement string) map[string]string {
	m := leadingCommentRE.FindStringSubmatch(statement)
	if m == nil {
		return map[string]string{}
	}
	return parseComments(m[1])
}

// actionKind tells reads from writes and schema or privilege changes by the statement's first keyword.
func actionKind(statement string) string {
	q := stripComments(statement)
	m := firstWordRE.FindStringSubmatch(q)
	if m == nil {
		return actionRead
	}
	switch strings.ToLower(m[1]) {
	case "insert", "update", "delete", "merge", "copy", "call", "do":
		return actionWrite
	case "create", "alter", "drop", "truncate", "grant", "revoke", "comment", "reindex", "vacuum", "cluster", "rename":
		return actionDDL
	case "with":
		if cteDMLRE.MatchString(maskLiterals(q)) || strings.Contains(strings.ToLower(maskLiterals(q)), "insert") {
			return actionWrite
		}
	}
	return actionRead
}

func traceIDOf(traceparent string) string {
	parts := strings.Split(traceparent, "-")
	if len(parts) == 4 && len(parts[1]) == 32 {
		return parts[1]
	}
	return ""
}

type auditDetail struct {
	Args       map[string]any `json:"args"`
	ApprovalID *int64         `json:"approval_id"`
	ActingFor  string         `json:"acting_for"`
	Database   string         `json:"database"`
	Rows       *float64       `json:"rows"`
	DurationMS *float64       `json:"duration_ms"`
	TraceID    string         `json:"trace_id"`
}

// dataActionFromAudit turns an audited call of PMM's database tools into a data action; approvals gives the decisions.
func dataActionFromAudit(e *models.AIAgentAudit, approvals map[int64]*models.AIAgentApproval) (DataAction, bool) {
	if e.Action != "mcp.call" {
		return DataAction{}, false
	}
	var d auditDetail
	_ = json.Unmarshal([]byte(e.Detail), &d)
	str := func(k string) string {
		v, _ := d.Args[k].(string)
		return v
	}
	a := DataAction{
		Time: rfc3339(e.TS), at: e.TS, Agent: e.Agent, Tool: e.Tool, ActingFor: unquoteValue(d.ActingFor), Database: d.Database,
		DurationMS: d.DurationMS, TraceID: d.TraceID, Source: sourcePMMTools, ApprovalID: d.ApprovalID,
	}
	switch e.Tool {
	case "run_sql":
		a.Statement = str("sql")
		a.Kind = actionKind(a.Statement)
	case "create_index":
		a.Statement = fmt.Sprintf("CREATE INDEX ON %s (%s)", str("table"), str("column"))
		a.Kind = actionDDL
	case "explain":
		a.Statement = "EXPLAIN " + str("query")
		a.Kind = actionRead
	default:
		a.Statement = e.Tool
		a.Kind = actionRead
	}
	if a.ActingFor == "" {
		a.ActingFor = sqlCommentTags(a.Statement)["user"]
	}
	if d.Rows != nil {
		a.Rows = new(int64(*d.Rows))
	}
	switch e.Result {
	case "ok", "error":
		a.Decision = decisionAuto
	case "pending_approval":
		a.Decision = decisionPending
		if d.ApprovalID != nil {
			if ap := approvals[*d.ApprovalID]; ap != nil {
				a.Decision = approvalDecision(ap.Status)
				a.DecidedBy = ap.DecidedBy
				if a.ActingFor == "" {
					a.ActingFor = unquoteValue(ap.ActingFor)
				}
			}
		}
	default:
		a.Decision = decisionBlocked
	}
	return a, true
}

func approvalDecision(status string) string {
	switch status {
	case models.AIApprovalApproved, models.AIApprovalExecuted, models.AIApprovalFailed:
		return decisionApproved
	case models.AIApprovalRejected:
		return decisionRejected
	default:
		return decisionPending
	}
}

// dataActionFromQAN turns a QAN row of an agent's tagged SQL into a data action; PMM's own tools are left to the
// audit log, which knows more about them.
func dataActionFromQAN(r chRow) (DataAction, bool) {
	agent, tool := unquoteValue(r.str("agent")), unquoteValue(r.str("tool"))
	if skipAgent(agent, "qan") || slices.Contains(MCPTools, tool) {
		return DataAction{}, false
	}
	at := unixTime(r.f("last"))
	a := DataAction{
		Time: rfc3339(at), at: at, Agent: agent, ActingFor: unquoteValue(r.str("acting_for")), Tool: tool, Database: r.str("database"),
		Statement: r.str("statement"), Decision: decisionAuto, QueryID: r.str("queryid"),
		TraceID: traceIDOf(r.str("traceparent")), Source: sourceQAN,
	}
	if rows, ok := r.num("rows"); ok {
		a.Rows = new(int64(rows))
	}
	if calls := r.f("calls"); calls > 0 {
		a.DurationMS = new(round2(r.f("time_s") / calls * 1000)) //nolint:mnd
	}
	a.Kind = actionKind(a.Statement)
	return a, true
}

// filterDataActions keeps the actions of one agent and kind (empty is any), newest first, and counts them.
func filterDataActions(actions []DataAction, agent, kind string) ([]DataAction, DataActionTotals) {
	out := []DataAction{}
	var t DataActionTotals
	for _, a := range actions {
		if (agent != "" && a.Agent != agent) || (kind != "" && a.Kind != kind) {
			continue
		}
		switch a.Kind {
		case actionRead:
			t.Reads++
		case actionWrite:
			t.Writes++
		case actionDDL:
			t.DDL++
		}
		switch a.Decision {
		case decisionPending:
			t.Pending++
		case decisionRejected:
			t.Rejected++
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	if len(out) > maxDataActions {
		out = out[:maxDataActions]
	}
	return out, t
}

// DataActions returns what agents did in databases in the last hours.
func (s *Service) DataActions(ctx context.Context, hours int, agent, kind string) ([]DataAction, DataActionTotals, error) {
	from := time.Now().Add(-time.Duration(hours) * time.Hour)
	approvals := map[int64]*models.AIAgentApproval{}
	aps, err := models.ListAIAgentApprovals(s.db.Querier, "", 1000) //nolint:mnd
	if err != nil {
		return nil, DataActionTotals{}, err
	}
	for _, ap := range aps {
		approvals[ap.ID] = ap
	}
	var actions []DataAction
	for _, e := range s.auditSince(from) {
		if a, ok := dataActionFromAudit(e, approvals); ok {
			actions = append(actions, a)
		}
	}
	rows, err := queryClickHouse(ctx, s.qan, strings.ReplaceAll(qanAgentActionsSQL, "{from}", strconv.FormatInt(from.Unix(), 10)))
	if err != nil {
		s.l.Warnf("Data actions without QAN: %v.", err)
	}
	for _, r := range rows {
		if a, ok := dataActionFromQAN(r); ok {
			actions = append(actions, a)
		}
	}
	out, totals := filterDataActions(actions, agent, kind)
	return out, totals, nil
}

func (s *Service) dataActions(w http.ResponseWriter, r *http.Request, _ []string) {
	hours := 24
	v, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err == nil {
		hours = max(1, min(v, maxActionHours))
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != actionRead && kind != actionWrite && kind != actionDDL {
		writeError(w, http.StatusBadRequest, "kind must be read, write or ddl")
		return
	}
	actions, totals, err := s.DataActions(r.Context(), hours, r.URL.Query().Get("agent"), kind)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actions, "totals": totals})
}

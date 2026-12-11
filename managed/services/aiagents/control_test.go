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
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	prom "github.com/prometheus/client_golang/prometheus"
	promtestutil "github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestSQLCommentTags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, statement string
		want            map[string]string
	}{
		{
			"sqlcommenter", "/* agent='data-assistant',tool='run_sql',user='alice%40example.com' */ SELECT 1",
			map[string]string{"agent": "data-assistant", "tool": "run_sql", "user": "alice@example.com"},
		},
		{"leading space", "  /*user='bob'*/\nUPDATE t SET a = 1", map[string]string{"user": "bob"}},
		{"no comment", "SELECT 1 /* user='x' */", map[string]string{}},
		{"empty", "", map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, sqlCommentTags(tc.statement))
		})
	}
	assert.Equal(t, "carol", actingForOf("", "/* user='carol' */ SELECT 1"))
	assert.Equal(t, "dave", actingForOf(" dave ", "/* user='carol' */ SELECT 1"))
}

func TestActionKind(t *testing.T) {
	t.Parallel()
	for stmt, want := range map[string]string{
		"SELECT * FROM orders":                         actionRead,
		"/* agent='a' */ select 1":                     actionRead,
		"WITH x AS (SELECT 1) SELECT * FROM x":         actionRead,
		"WITH d AS (DELETE FROM t RETURNING *) SELECT": actionWrite,
		"insert into t values (1)":                     actionWrite,
		"UPDATE t SET a = 'drop table'":                actionWrite,
		"DELETE FROM t WHERE id = 1":                   actionWrite,
		"CREATE INDEX i ON t (a)":                      actionDDL,
		"ALTER TABLE t ADD COLUMN b int":               actionDDL,
		"drop table t":                                 actionDDL,
		"TRUNCATE t":                                   actionDDL,
		"GRANT SELECT ON t TO r":                       actionDDL,
		"":                                             actionRead,
	} {
		assert.Equal(t, want, actionKind(stmt), stmt)
	}
}

func TestFrameworkLabel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                        string
		service, sdk, lang, harness string
		scopes                      []string
		claude                      bool
		want                        string
	}{
		{name: "claude code metrics", service: "team-claude", claude: true, want: "Claude Code"},
		{name: "known harness by service name", service: "cursor", want: "Cursor"},
		{name: "openai v2 instrumentation", service: "bot", lang: "python", scopes: []string{"opentelemetry.instrumentation.openai_v2"}, want: "OpenAI SDK (Python)"},
		{
			name: "langgraph beats langchain", service: "bot", lang: "python",
			scopes: []string{"openinference.instrumentation.langchain", "langgraph"}, want: "LangGraph (Python)",
		},
		{name: "crewai", service: "crew", scopes: []string{"openinference.instrumentation.crewai"}, want: "CrewAI"},
		{name: "node sdk only", service: "bot", sdk: "opentelemetry", lang: "nodejs", want: "OpenTelemetry (Node.js)"},
		{name: "registered harness without telemetry", service: "bot", harness: "openai-sdk", want: "OpenAI-compatible SDK"},
		{name: "nothing known", service: "bot", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, frameworkLabel(tc.service, tc.sdk, tc.lang, tc.scopes, tc.claude, tc.harness))
		})
	}
}

func TestMergeTelemetry(t *testing.T) {
	t.Parallel()
	res := mergeTelemetry(
		[]chRow{{
			"name": "support-bot", "runs": uint64(10), "errors": uint64(2), "cost": 0.0, "models": []string{"mac-agent"},
			"tools": []string{"search_docs", "mcp__pmm__list_services"}, "users": []string{"alice"}, "scopes": []string{"openai"},
			"first_seen": uint32(100), "last_seen": uint32(200), "sdk_language": "python",
		}},
		[]chRow{
			{
				"name": "support-bot", "calls": uint64(30), "errors": uint64(1), "blocked": uint64(1), "cost": 1.5,
				"models": []string{"mac-agent"}, "mcp_servers": []string{"app_db"}, "users": []string{"bob"}, "first_seen": uint32(50), "last_seen": uint32(150),
			},
			{"name": "gw-only", "calls": uint64(4), "errors": uint64(1), "cost": 0.25, "first_seen": uint32(10), "last_seen": uint32(20)},
		},
		[]chRow{{"name": "team-claude", "cost": 3.0, "sessions": uint64(7), "models": []string{"claude-x"}, "team": "pmm", "first_seen": uint32(1), "last_seen": uint32(2)}},
	)
	require.Len(t, res, 3)
	sb := res["support-bot"]
	assert.Equal(t, int64(10), sb.Runs, "the agent's own spans count its runs")
	assert.Equal(t, int64(2), sb.Errors)
	assert.InDelta(t, 1.5, sb.CostUSD, 1e-9)
	assert.Equal(t, int64(30), sb.GatewayCalls)
	assert.Equal(t, int64(1), sb.GatewayBlocked)
	assert.Equal(t, []string{"app_db", "pmm"}, sb.MCPServers)
	assert.Equal(t, []string{"alice", "bob"}, sb.Users)
	assert.Equal(t, time.Unix(50, 0).UTC(), sb.FirstSeen)
	assert.Equal(t, time.Unix(200, 0).UTC(), sb.LastSeen)
	assert.Equal(t, int64(4), res["gw-only"].Runs, "gateway calls are the runs of an agent without spans")
	assert.True(t, res["team-claude"].ClaudeCode)
	assert.Equal(t, int64(7), res["team-claude"].Runs)
	assert.Equal(t, "pmm", res["team-claude"].Team)
}

func TestBuildInventory(t *testing.T) {
	t.Parallel()
	spend := 2.5
	inv := buildInventory(inventoryInput{
		governed: []*models.AIAgent{
			{Name: "dba-agent", LLMKey: "sk-1", MaxBudget: 5, Permissions: []string{"run_sql"}, Info: models.AIAgentInfo{Model: "m", DBRole: "agent_dba", Harness: "openai-sdk"}},
			{Name: "blocked-bot", LLMKey: "sk-2", Blocked: true, MaxBudget: 1},
			{Name: "doorless", MaxBudget: 1},
		},
		telemetry: map[string]*agentTelemetry{
			"dba-agent":     {Name: "dba-agent", Runs: 4, Errors: 1, CostUSD: 0.123456, GatewayCalls: 3, LastSeen: time.Unix(1000, 0)},
			"claude-dev":    {Name: "claude-dev", Runs: 2, ClaudeCode: true, MCPServers: []string{"pmm"}, Users: []string{"x"}},
			"llm-gateway-2": {Name: "llm-gateway-2", Runs: 9},
		},
		observed: []ObservedAgent{{Name: "qan-only", LastSeen: 500}},
		claims:   map[string]Claim{"claude-dev": {Owner: "ana", Team: "dev"}},
		spends:   map[string]*float64{"dba-agent": &spend},
		dbTools:  map[string]int{},
	})
	byName := map[string]InventoryAgent{}
	for _, a := range inv {
		byName[a.Name] = a
	}
	require.Len(t, inv, 5, "the gateway itself is not an agent")

	dba := byName["dba-agent"]
	assert.Equal(t, kindGoverned, dba.Kind)
	assert.Equal(t, statusActive, dba.Status)
	assert.Equal(t, Doors{Gateway: true, Database: true}, dba.Doors)
	assert.InDelta(t, 0.25, dba.ErrorRate, 1e-9)
	assert.InDelta(t, 0.1235, dba.CostUSD, 1e-9)
	assert.Equal(t, &spend, dba.SpendUSD)
	assert.Equal(t, "OpenAI-compatible SDK", dba.Framework)
	assert.True(t, dba.Verified)
	assert.Equal(t, "1970-01-01T00:16:40Z", *dba.LastSeen)

	assert.True(t, dba.Registered)
	assert.True(t, byName["doorless"].Registered, "registered without a door: observed, but still removable")
	assert.False(t, byName["claude-dev"].Registered)
	assert.Equal(t, statusBlocked, byName["blocked-bot"].Status)
	assert.Equal(t, kindObserved, byName["doorless"].Kind, "registered but using no door")
	assert.Equal(t, statusIdle, byName["doorless"].Status)

	cc := byName["claude-dev"]
	assert.Equal(t, kindObserved, cc.Kind)
	assert.Equal(t, Doors{Database: true}, cc.Doors, "it calls PMM's MCP server")
	assert.Equal(t, "ana", cc.Owner)
	assert.Equal(t, "dev", cc.Team)
	assert.Equal(t, "Claude Code", cc.Framework)
	assert.Equal(t, []string{"x"}, cc.ActingForUsers)

	q := byName["qan-only"]
	assert.Equal(t, kindObserved, q.Kind)
	assert.NotNil(t, q.LastSeen)
	assert.Equal(t, []string{}, q.Models)
}

func TestDataActions(t *testing.T) {
	t.Parallel()
	approvalID := int64(7)
	detail := func(v map[string]any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	ts := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	approvals := map[int64]*models.AIAgentApproval{7: {ID: 7, Status: models.AIApprovalExecuted, DecidedBy: "dba", ActingFor: "erin"}}

	a, ok := dataActionFromAudit(&models.AIAgentAudit{
		TS: ts, Agent: "data-assistant", Action: "mcp.call", Tool: "run_sql", Result: "ok",
		Detail: detail(map[string]any{"args": map[string]any{"sql": "/* user='alice' */ SELECT 1"}, "rows": 3, "duration_ms": 1.5, "database": "shop", "trace_id": "abc"}),
	}, approvals)
	require.True(t, ok)
	assert.Equal(t, DataAction{
		Time: "2026-12-01T10:00:00Z", Agent: "data-assistant", ActingFor: "alice", Tool: "run_sql", Database: "shop", Kind: actionRead,
		Statement: "/* user='alice' */ SELECT 1", Rows: new(int64(3)), DurationMS: new(1.5), Decision: decisionAuto, TraceID: "abc", Source: sourcePMMTools, at: ts,
	}, a)

	a, ok = dataActionFromAudit(&models.AIAgentAudit{
		TS: ts, Agent: "dba-agent", Action: "mcp.call", Tool: "run_sql", Result: "pending_approval",
		Detail: detail(map[string]any{"args": map[string]any{"sql": "DROP TABLE t"}, "approval_id": 7}),
	}, approvals)
	require.True(t, ok)
	assert.Equal(t, actionDDL, a.Kind)
	assert.Equal(t, decisionApproved, a.Decision)
	assert.Equal(t, "dba", a.DecidedBy)
	assert.Equal(t, "erin", a.ActingFor)
	assert.Equal(t, &approvalID, a.ApprovalID)

	a, _ = dataActionFromAudit(&models.AIAgentAudit{
		TS: ts, Agent: "x", Action: "mcp.call", Tool: "create_index", Result: "blocked",
		Detail: detail(map[string]any{"args": map[string]any{"table": "t", "column": "c"}}),
	}, nil)
	assert.Equal(t, decisionBlocked, a.Decision)
	assert.Nil(t, a.Rows, "unknown, not zero")
	assert.Nil(t, a.DurationMS)
	b, err := json.Marshal(a)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"rows":null,"duration_ms":null`)
	assert.Equal(t, "CREATE INDEX ON t (c)", a.Statement)

	_, ok = dataActionFromAudit(&models.AIAgentAudit{Action: "block"}, nil)
	assert.False(t, ok)

	q, ok := dataActionFromQAN(chRow{
		"agent": "support-bot", "acting_for": "bob", "tool": "search", "queryid": "Q1", "database": "shop",
		"statement": "INSERT INTO t VALUES ($1)", "traceparent": "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01",
		"last": uint32(1000), "calls": uint64(4), "rows": uint64(4), "time_s": 0.02,
	})
	require.True(t, ok)
	assert.Equal(t, actionWrite, q.Kind)
	assert.Equal(t, "0123456789abcdef0123456789abcdef", q.TraceID)
	require.NotNil(t, q.DurationMS)
	assert.InDelta(t, 5.0, *q.DurationMS, 1e-9)
	assert.Equal(t, new(int64(4)), q.Rows)
	assert.Equal(t, sourceQAN, q.Source)
	_, ok = dataActionFromQAN(chRow{"agent": "dba-agent", "tool": "run_sql"})
	assert.False(t, ok, "PMM's own tools come from the audit log")
	_, ok = dataActionFromQAN(chRow{"agent": "pgstatmonitor", "tool": ""})
	assert.False(t, ok)

	actions, totals := filterDataActions([]DataAction{
		{Agent: "a", Kind: actionRead, Decision: decisionAuto, at: ts},
		{Agent: "a", Kind: actionWrite, Decision: decisionPending, at: ts.Add(time.Minute)},
		{Agent: "b", Kind: actionDDL, Decision: decisionRejected, at: ts},
	}, "a", "")
	assert.Equal(t, DataActionTotals{Reads: 1, Writes: 1, Pending: 1}, totals)
	require.Len(t, actions, 2)
	assert.Equal(t, actionWrite, actions[0].Kind, "newest first")
}

func TestUsedObjects(t *testing.T) {
	t.Parallel()
	got := usedObjects([]string{
		"/* agent='a' */ SELECT * FROM public.orders o JOIN customers c ON c.id = o.customer_id",
		"UPDATE orders SET status = 'from x' FROM customers WHERE orders.id = $1",
		"INSERT INTO audit_log SELECT * FROM orders",
		"DELETE FROM \"Carts\" WHERE id = ?",
		"TRUNCATE staging",
	})
	assert.Equal(t, []RoleUse{
		{Object: "Carts", Commands: []string{"DELETE"}},
		{Object: "audit_log", Commands: []string{"INSERT"}},
		{Object: "customers", Commands: []string{"SELECT"}},
		{Object: "orders", Commands: []string{"SELECT", "UPDATE"}},
		{Object: "public.orders", Commands: []string{"SELECT"}},
		{Object: "staging", Commands: []string{"TRUNCATE"}},
	}, got)
}

func TestRoleFindings(t *testing.T) {
	t.Parallel()
	facts := &RoleFacts{
		Exists: true, CanLogin: true, Superuser: true, BypassRLS: true, CreateRole: true,
		Grants: []RoleGrant{
			{Object: "public.orders", Privileges: []string{"DELETE", "INSERT", "SELECT", "UPDATE"}},
			{Object: "public.customers", Privileges: []string{"SELECT"}},
			{Object: "public.notes", Privileges: []string{"SELECT"}},
			{Object: "schema public", Privileges: []string{"CREATE", "USAGE"}},
			{Object: "role pg_write_all_data", Privileges: []string{"MEMBER"}},
			{Object: "role app_readers", Privileges: []string{"MEMBER"}},
		},
		Owned: []string{"public.scratch"},
	}
	used := []RoleUse{{Object: "orders", Commands: []string{"SELECT", "UPDATE"}}, {Object: "public.customers", Commands: []string{"SELECT"}}}
	got := roleFindings("agent_dba", facts, used, true)
	assert.Equal(t, []RoleFinding{
		{severityCritical, "The role is a superuser: it can read, change and drop anything.", `ALTER ROLE "agent_dba" NOSUPERUSER`},
		{severityCritical, "The role bypasses row-level security.", `ALTER ROLE "agent_dba" NOBYPASSRLS`},
		{severityCritical, "The role is a member of pg_write_all_data and has all of its privileges.", `REVOKE "pg_write_all_data" FROM "agent_dba"`},
		{severityWarning, "The agent is blocked, but its role can still log in.", `ALTER ROLE "agent_dba" NOLOGIN`},
		{Severity: severityWarning, Text: "The role can create roles (CREATEROLE); remove it with ALTER ROLE ... NOCREATEROLE."},
		{Severity: severityWarning, Text: "The role owns 1 table(s) (public.scratch), so it can alter or drop them whatever it is granted."},
		{severityWarning, "DELETE, INSERT on public.orders is granted but was not used in the last 7 days.", `REVOKE DELETE, INSERT ON "public"."orders" FROM "agent_dba"`},
		{severityWarning, "The role can create objects in schema public.", `REVOKE CREATE ON SCHEMA "public" FROM "agent_dba"`},
		{severityInfo, "SELECT on public.notes is granted but was not used in the last 7 days.", `REVOKE SELECT ON "public"."notes" FROM "agent_dba"`},
		{severityInfo, "The role is a member of app_readers and has all of its privileges.", `REVOKE "app_readers" FROM "agent_dba"`},
	}, got)

	for _, f := range got {
		if f.FixSQL != "" {
			_, err := allowedRoleStatement(f.FixSQL, "agent_dba")
			require.NoError(t, err, "every suggested fix passes the allow-list: %s", f.FixSQL)
		}
	}
	assert.Equal(t, []RoleFinding{}, roleFindings("r", &RoleFacts{Exists: true}, nil, false))
}

func TestAllowedRoleStatement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		stmt, want, err string
	}{
		{stmt: "REVOKE DELETE ON public.orders FROM agent_dba;", want: "REVOKE DELETE ON public.orders FROM agent_dba"},
		{stmt: "  revoke  select,  update on table \"public\".\"orders\" from \"agent_dba\" ", want: `revoke select, update on table "public"."orders" from "agent_dba"`},
		{stmt: "REVOKE ALL PRIVILEGES ON orders FROM agent_dba", want: "REVOKE ALL PRIVILEGES ON orders FROM agent_dba"},
		{stmt: "REVOKE CREATE ON SCHEMA public FROM agent_dba", want: "REVOKE CREATE ON SCHEMA public FROM agent_dba"},
		{stmt: "REVOKE pg_write_all_data FROM agent_dba", want: "REVOKE pg_write_all_data FROM agent_dba"},
		{stmt: "ALTER ROLE agent_dba NOLOGIN", want: "ALTER ROLE agent_dba NOLOGIN"},
		{stmt: "alter role \"agent_dba\" with nosuperuser", want: `alter role "agent_dba" with nosuperuser`},
		{stmt: "ALTER ROLE agent_dba NOBYPASSRLS", want: "ALTER ROLE agent_dba NOBYPASSRLS"},
		{stmt: "ALTER ROLE agent_dba LOGIN", err: "only REVOKE"},
		{stmt: "ALTER ROLE agent_dba SUPERUSER", err: "only REVOKE"},
		{stmt: "ALTER ROLE other NOLOGIN", err: "role agent_dba only"},
		{stmt: "REVOKE DELETE ON orders FROM other", err: "role agent_dba only"},
		{stmt: "GRANT DELETE ON orders TO agent_dba", err: "only REVOKE"},
		{stmt: "REVOKE DELETE ON orders FROM agent_dba; DROP TABLE orders", err: "only one statement"},
		{stmt: "REVOKE DELETE ON orders FROM agent_dba -- x", err: "only one statement"},
		{stmt: "DROP ROLE agent_dba", err: "only REVOKE"},
		{stmt: "REVOKE DELETE ON orders FROM AGENT_DBA", want: "REVOKE DELETE ON orders FROM AGENT_DBA"},
		{stmt: `REVOKE DELETE ON orders FROM "AGENT_DBA"`, err: "role agent_dba only"},
	} {
		t.Run(tc.stmt, func(t *testing.T) {
			t.Parallel()
			got, err := allowedRoleStatement(tc.stmt, "agent_dba")
			if tc.err != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestAlertCandidates(t *testing.T) {
	t.Parallel()
	cfg := defaultAlertSettings()
	f := func(v float64) *float64 { return &v }
	got := alertCandidates(cfg, []alertAgent{
		{Name: "near", Governed: true, Budget: 5, Spend: f(4.5)},
		{Name: "over", Governed: true, Budget: 5, Spend: f(5)},
		{Name: "fine", Governed: true, Budget: 5, Spend: f(1), Runs: 10, Errors: 1},
		{Name: "unknown-spend", Governed: true, Budget: 5},
		{Name: "flaky", Governed: true, Runs: 5, Errors: 1},
		{Name: "few-runs", Governed: true, Runs: 4, Errors: 4},
		{Name: "refused", Governed: true, BlockedCalls: 2},
		{Name: "newcomer", Seen: true},
		{Name: "announced", Seen: true, Announced: true},
		{Name: "claimed", Seen: true, Claimed: true},
		{Name: "gone", Seen: false},
	})
	type key struct{ rule, agent, severity string }
	keys := make([]key, 0, len(got))
	for _, c := range got {
		keys = append(keys, key{c.Rule, c.Agent, c.Severity})
	}
	assert.Equal(t, []key{
		{ruleBudget, "near", severityWarning},
		{ruleBudget, "over", severityCritical},
		{ruleErrorRate, "flaky", severityWarning},
		{ruleBlockedCall, "refused", severityWarning},
		{ruleNewAgent, "newcomer", severityInfo},
	}, keys)
	assert.Equal(t, "near used 90% of its budget", got[0].Title)
	assert.Equal(t, "1 of 5 runs failed in the last 15 minutes; the threshold is 20%.", got[2].Detail)
	assert.Equal(t, "flaky: 20% of runs failed in the last 15 minutes", got[2].Title)

	cfg.NewAgents, cfg.BlockedCalls = false, false
	assert.Empty(t, alertCandidates(cfg, []alertAgent{{Name: "refused", BlockedCalls: 1}, {Name: "newcomer", Seen: true}}))
}

func TestReconcileAlerts(t *testing.T) {
	t.Parallel()
	firing := []*models.AIAgentAlert{
		{ID: 1, Rule: ruleBudget, Agent: "a", Severity: severityWarning, Title: "a used 85% of its budget"},
		{ID: 2, Rule: ruleErrorRate, Agent: "b", Severity: severityWarning, Title: "t", Detail: "d"},
		{ID: 3, Rule: ruleNewAgent, Agent: "quiet", Severity: severityInfo},
		{ID: 4, Rule: ruleNewAgent, Agent: "claimed-now", Severity: severityInfo},
		{ID: 5, Rule: ruleBlockedCall, Agent: "c", Severity: severityWarning, Title: "t", Detail: "d"},
	}
	ch := reconcileAlerts(firing, []alertCandidate{
		{Rule: ruleBudget, Agent: "a", Severity: severityCritical, Title: "a used 100% of its budget"},
		{Rule: ruleBlockedCall, Agent: "c", Severity: severityWarning, Title: "t", Detail: "d"},
		{Rule: ruleErrorRate, Agent: "d", Severity: severityWarning, Title: "new"},
		{Rule: ruleErrorRate, Agent: "d", Severity: severityWarning, Title: "duplicate"},
	}, map[string]bool{"quiet": true})
	assert.Equal(t, []alertCandidate{{Rule: ruleErrorRate, Agent: "d", Severity: severityWarning, Title: "new"}}, ch.create)
	assert.Equal(t, map[int64]alertCandidate{1: {Rule: ruleBudget, Agent: "a", Severity: severityCritical, Title: "a used 100% of its budget"}}, ch.update)
	assert.Equal(t, []int64{2, 4}, ch.resolve, "a new_agent alert stays until the agent is claimed")
}

func TestWriteAuditCSV(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	require.NoError(t, writeAuditCSV(&b, []*models.AIAgentAudit{
		{
			TS: time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("x", 3600)), Actor: "admin", Agent: "bot", Action: "block", Result: "ok",
			Detail: `{"gateway":"ok, done","note":"say \"hi\""}`,
		},
		{TS: time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC), Actor: "bot", Agent: "bot", Action: "mcp.call", Tool: "run_sql", Result: "blocked", Detail: "line1\nline2"},
	}))
	assert.Equal(t, "time,actor,agent,action,tool,result,detail\n"+
		`2026-12-01T09:00:00Z,admin,bot,block,,ok,"{""gateway"":""ok, done"",""note"":""say \""hi\""""}"`+"\n"+
		"2026-12-01T11:00:00Z,bot,bot,mcp.call,run_sql,blocked,\"line1\nline2\"\n", b.String())
}

func TestWebhookPayload(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 10, 0, 0, 500_000_000, time.UTC)
	rec := map[string]any{"agent": "bot", "action": "block"}

	b, err := webhookPayload(exportFormatJSON, exportAudit, rec, now)
	require.NoError(t, err)
	assert.JSONEq(t, `{"source":"pmm-ai-agents","type":"audit","time":"2026-12-01T10:00:00Z","event":{"agent":"bot","action":"block"}}`, string(b))

	b, err = webhookPayload(exportFormatSplunkHEC, exportAlert, rec, now)
	require.NoError(t, err)
	assert.JSONEq(t, `{"time":1796119200.5,"host":"pmm-server","source":"pmm-ai-agents","sourcetype":"pmm:ai-agents:alert",
		"event":{"agent":"bot","action":"block"}}`, string(b))

	assert.Equal(t, "Splunk tok", webhookAuthorization(exportFormatSplunkHEC, "tok"))
	assert.Equal(t, "Bearer tok", webhookAuthorization(exportFormatJSON, "tok"))
	assert.Empty(t, webhookAuthorization(exportFormatJSON, ""))
}

func TestWebhookExporter(t *testing.T) {
	t.Parallel()
	got := make(chan *http.Request, 4)
	bodies := make(chan []byte, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r
		bodies <- b
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	cfg := ExportSettings{WebhookURL: srv.URL, Format: exportFormatSplunkHEC, Token: "hec", Events: ExportEvents{Audit: true}}
	w := newWebhookExporter(logrus.WithField("test", t.Name()), func() ExportSettings { return cfg })
	w.send(exportAlert, map[string]any{"rule": "budget"})
	w.send(exportAudit, map[string]any{"action": "block"})
	select {
	case r := <-got:
		assert.Equal(t, "Splunk hec", r.Header.Get("Authorization"))
		var body map[string]any
		require.NoError(t, json.Unmarshal(<-bodies, &body))
		assert.Equal(t, "pmm:ai-agents:audit", body["sourcetype"], "alerts are off, so only the audit event arrives")
	case <-time.After(5 * time.Second):
		t.Fatal("no webhook call")
	}
	select {
	case <-got:
		t.Fatal("an alert was exported although alerts are off")
	case <-time.After(200 * time.Millisecond):
	}

	status, err := w.post(t.Context(), ExportSettings{WebhookURL: srv.URL + "/x", Format: exportFormatJSON}, exportTest, map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

func TestMergeSeries(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	to := from.Add(3 * time.Hour)
	h := func(hour int) uint32 { return uint32(time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC).Unix()) }
	got := mergeSeries(from, to, time.Hour, []chRow{
		{"t": h(10), "runs": uint64(2), "errors": uint64(1), "cost": 0.5},
		{"t": h(10), "runs": 0, "errors": 0, "cost": 0.25},
		{"t": h(12), "runs": uint64(1), "errors": 0, "cost": 0.0},
	})
	assert.Equal(t, []SeriesPoint{
		{T: "2026-12-01T10:00:00Z", CostUSD: 0.75, Runs: 2, Errors: 1},
		{T: "2026-12-01T11:00:00Z"},
		{T: "2026-12-01T12:00:00Z", Runs: 1},
		{T: "2026-12-01T13:00:00Z"},
	}, got)
	assert.Equal(t, time.Hour, bucketStep(48))
	assert.Equal(t, 24*time.Hour, bucketStep(49))
}

func TestApplyExportUpdate(t *testing.T) {
	t.Parallel()
	s := func(v string) *string { return &v }
	e, err := applyExportUpdate(ExportSettings{Format: exportFormatJSON, Token: "old"}, &exportUpdate{WebhookURL: s("https://hec.example/services/collector"), Format: s(exportFormatSplunkHEC), Token: s("")})
	require.NoError(t, err)
	assert.Equal(t, ExportSettings{WebhookURL: "https://hec.example/services/collector", Format: exportFormatSplunkHEC, Token: "old"}, e, "an empty token keeps the stored one")
	_, err = applyExportUpdate(e, &exportUpdate{Format: s("xml")})
	require.Error(t, err)
	_, err = applyExportUpdate(e, &exportUpdate{WebhookURL: s("ftp://x")})
	require.Error(t, err)
	require.NoError(t, validateMaskingRules(models.DefaultAIMaskingRules()))
	require.Error(t, validateMaskingRules([]models.AIMaskingRule{{Name: "bad", Pattern: "("}}))
}

func TestSQLTables(t *testing.T) {
	t.Parallel()
	u := func(pairs ...string) []tableUse {
		var res []tableUse
		for i := 0; i < len(pairs); i += 2 {
			res = append(res, tableUse{Table: pairs[i], Command: pairs[i+1]})
		}
		return res
	}
	for _, tc := range []struct {
		stmt string
		want []tableUse
	}{
		{"SELECT id FROM orders WHERE created_at > $1", u("orders", cmdSelect)},
		{"select extract(year from created_at), substring(name from 1 for 3) from public.orders o", u("public.orders", cmdSelect)},
		{
			"SELECT * FROM a x, b AS y JOIN c ON c.id = y.id LEFT JOIN LATERAL (SELECT 1 FROM d) z ON true",
			u("a", cmdSelect, "b", cmdSelect, "c", cmdSelect, "d", cmdSelect),
		},
		{"SELECT * FROM generate_series(1, 10) g, unnest($1::int[]) AS v(x)", nil},
		{
			"WITH recent AS (SELECT * FROM orders WHERE id > ?), totals AS MATERIALIZED (SELECT 1) SELECT * FROM recent JOIN totals ON true",
			u("orders", cmdSelect),
		},
		{
			"/* agent='x',user='a@b.c' */ UPDATE orders SET status = 'from x' FROM customers c WHERE orders.customer_id = c.id",
			u("orders", cmdUpdate, "customers", cmdSelect),
		},
		{
			"INSERT INTO shop.audit_log (a, b) SELECT a, b FROM orders ON CONFLICT (a) DO UPDATE SET b = EXCLUDED.b",
			u("shop.audit_log", cmdInsert, "orders", cmdSelect),
		},
		{`DELETE FROM ONLY "Carts" USING sessions s WHERE "Carts".sid = s.id`, u("Carts", cmdDelete, "sessions", cmdSelect)},
		{"SELECT * FROM orders FOR UPDATE", u("orders", cmdSelect)},
		{"SELECT a IS DISTINCT FROM b FROM t", u("t", cmdSelect)},
		{"CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_orders_created_at ON public.orders (created_at)", u("public.orders", cmdDDL)},
		{"CREATE TABLE IF NOT EXISTS t2 (id int, created_at timestamptz)", u("t2", cmdDDL)},
		{"ALTER TABLE orders ADD COLUMN note text", u("orders", cmdDDL)},
		{"DROP TABLE IF EXISTS a, b", u("a", cmdDDL, "b", cmdDDL)},
		{"TRUNCATE TABLE staging", u("staging", cmdTruncate)},
		{"SELECT 'FROM fake' AS x -- FROM comment\n FROM real_t", u("real_t", cmdSelect)},
		{"SELECT (SELECT max(id) FROM inner_t) FROM outer_t", u("inner_t", cmdSelect, "outer_t", cmdSelect)},
		{
			"MERGE INTO target t USING source s ON t.id = s.id WHEN MATCHED THEN UPDATE SET v = s.v",
			u("target", cmdUpdate, "source", cmdSelect),
		},
		{"", nil},
	} {
		t.Run(tc.stmt, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, sqlTables(tc.stmt))
		})
	}
}

func TestHeldTable(t *testing.T) {
	t.Parallel()
	policy := []string{"public.orders"}
	assert.Equal(t, "orders", heldTable("UPDATE orders SET status = 'refunded' WHERE id = 42", policy))
	assert.Equal(t, "public.orders", heldTable("insert into public.orders (id) values (1)", policy))
	assert.Equal(t, "ORDERS", heldTable(`DELETE FROM "ORDERS" WHERE id = 1`, []string{"public.ORDERS"}), "quoted names keep their case")
	assert.Empty(t, heldTable("UPDATE customers SET name = 'x' FROM orders WHERE orders.id = 1", policy), "orders is only read")
	assert.Empty(t, heldTable("UPDATE sales.orders SET a = 1", policy), "another schema's orders")
	assert.Empty(t, heldTable("SELECT id FROM orders", policy))
	assert.Empty(t, heldTable("UPDATE orders SET a = 1", nil))

	got, err := normalizeApprovalTables([]string{" Public.Orders ", "refunds", "public.orders"})
	require.NoError(t, err)
	assert.Equal(t, []string{"public.orders", "refunds"}, got)
	_, err = normalizeApprovalTables([]string{"orders; drop table x"})
	require.Error(t, err)
}

func TestApplyMCPGrants(t *testing.T) {
	t.Parallel()
	a := &models.AIAgent{Name: "refund-assistant", Permissions: []string{"explain"}, Info: models.AIAgentInfo{
		Depends: []string{"model:mac-agent", "db:shop"}, MCPGrants: map[string][]string{"pmm": {"list_services"}},
	}}
	info, perms := applyMCPGrants(a, []string{"run_sql", "top_queries"}, map[string][]string{"github": {"search", "read"}, appDBServer: {"x"}})
	assert.Equal(t, []string{"top_queries", "run_sql"}, perms)
	assert.Equal(t, map[string][]string{
		"pmm": {"list_services"}, "github": {"read", "search"}, appDBServer: {"top_queries", "run_sql"},
	}, info.MCPGrants)
	assert.Equal(t, []string{"model:mac-agent", "db:shop", "mcp:app_db"}, info.Depends)
	assert.Equal(t, map[string][]string{"pmm": {"list_services"}}, a.Info.MCPGrants, "the agent itself is not changed")

	a.Info = info
	info, perms = applyMCPGrants(a, nil, map[string][]string{"github": nil, "pmm": {}})
	assert.Empty(t, perms)
	assert.Nil(t, info.MCPGrants)
	assert.Equal(t, []string{"model:mac-agent", "db:shop"}, info.Depends)
	assert.Equal(t, []string{"nope"}, invalidTools([]string{"run_sql", "nope"}))
}

func TestQualifyUses(t *testing.T) {
	t.Parallel()
	facts := &RoleFacts{
		Grants: []RoleGrant{
			{Object: "public.customers", Privileges: []string{"SELECT"}},
			{Object: "sales.orders", Privileges: []string{"SELECT"}},
			{Object: "archive.orders", Privileges: []string{"SELECT"}},
			{Object: "schema public", Privileges: []string{"USAGE"}},
		},
		Owned: []string{"crm.leads"},
	}
	got := qualifyUses([]RoleUse{
		{Object: "customers", Commands: []string{"SELECT"}},
		{Object: "public.customers", Commands: []string{"UPDATE"}},
		{Object: "orders", Commands: []string{"SELECT"}},
		{Object: "LEADS", Commands: []string{"INSERT"}},
		{Object: "sales.orders", Commands: []string{"DELETE"}},
	}, facts)
	assert.Equal(t, []RoleUse{
		{Object: "crm.leads", Commands: []string{"INSERT"}},
		{Object: "public.customers", Commands: []string{"SELECT", "UPDATE"}},
		{Object: "public.orders", Commands: []string{"SELECT"}},
		{Object: "sales.orders", Commands: []string{"DELETE"}},
	}, got, "orders is ambiguous between two schemas, so it reads as public's")

	findings := roleFindings("r", &RoleFacts{Exists: true, Grants: []RoleGrant{
		{Object: "public.customers", Privileges: []string{"SELECT"}},
		{Object: "public.products", Privileges: []string{"SELECT"}},
	}}, qualifyUses([]RoleUse{{Object: "customers", Commands: []string{"SELECT"}}}, facts), false)
	require.Len(t, findings, 1)
	assert.Equal(t, "SELECT on public.products is granted but was not used in the last 7 days.", findings[0].Text)

	assert.Equal(t, []RoleUse{{Object: "public.t", Commands: []string{"SELECT"}}},
		qualifyUses([]RoleUse{{Object: "t", Commands: []string{"SELECT"}}}, nil))
}

func TestInspectError(t *testing.T) {
	t.Parallel()
	denied := errors.New(`pq: permission denied for database shop_dev`)
	err := inspectError(denied, false, "shop-pg", "svc-1", "shop_dev")
	require.ErrorIs(t, err, denied)
	assert.Contains(t, err.Error(), "no admin connection is set for that service: add one for service svc-1 (or *)")
	assert.Equal(t, denied, inspectError(denied, true, "shop-pg", "svc-1", "shop_dev"), "the admin connection itself failed")
	other := errors.New("timeout")
	assert.Equal(t, other, inspectError(other, false, "shop-pg", "svc-1", "shop_dev"))
}

func TestNormalizeTools(t *testing.T) {
	t.Parallel()
	tools, servers := normalizeTools(
		[]string{"create_index", "app_db-create_index", "pmm-pmm_create_index", "mcp__pmm__list_services", "search_docs", "web-search", "pmm_status"},
		[]string{"github"},
	)
	assert.Equal(t, []string{"create_index", "list_services", "pmm_status", "search_docs", "web-search"}, tools)
	assert.Equal(t, []string{"app_db", "github", "pmm"}, servers)

	tools, servers = normalizeTools(nil, nil)
	assert.Equal(t, []string{}, tools)
	assert.Equal(t, []string{}, servers)
}

func TestUsageTotals(t *testing.T) {
	t.Parallel()
	assert.Equal(t, map[string]any{"cost_usd": 12.3457, "sessions": int64(9), "people": int64(3), "unknown_people": true},
		usageTotals([]chRow{{"cost_usd": 12.345678, "sessions": uint64(9), "people": uint64(3), "unknown_people": uint8(1)}}))
	assert.Equal(t, map[string]any{"cost_usd": 0.0, "sessions": int64(0), "people": int64(0), "unknown_people": false}, usageTotals(nil))
}

func TestGatewayDoorAndCostSource(t *testing.T) {
	t.Parallel()
	zero, spent := 0.0, 12.5
	inv := buildInventory(inventoryInput{
		governed: []*models.AIAgent{
			{Name: "claude-code-runners", LLMKey: "sk-unused", MaxBudget: 5000, Info: models.AIAgentInfo{Harness: "claude-code"}},
			{Name: "spender", LLMKey: "sk-2", MaxBudget: 50},
			{Name: "both", LLMKey: "sk-3", MaxBudget: 50},
		},
		telemetry: map[string]*agentTelemetry{
			"claude-code-runners": {Name: "claude-code-runners", Runs: 3, ClaudeCode: true, ReportedCostUSD: 2, CostUSD: 2},
			"both":                {Name: "both", Runs: 1, GatewayCalls: 1, GatewayCostUSD: 1, ReportedCostUSD: 0.5, CostUSD: 1.5},
		},
		spends: map[string]*float64{"claude-code-runners": &zero, "spender": &spent},
	})
	byName := map[string]InventoryAgent{}
	for _, a := range inv {
		byName[a.Name] = a
	}
	cc := byName["claude-code-runners"]
	assert.Equal(t, Doors{}, cc.Doors, "a key that is never used is no gateway door")
	assert.Equal(t, kindObserved, cc.Kind)
	assert.True(t, cc.Registered)
	assert.Equal(t, "reported", cc.CostSource)
	assert.True(t, byName["spender"].Doors.Gateway, "lifetime spend at the gateway counts")
	assert.Equal(t, kindGoverned, byName["spender"].Kind)
	assert.Empty(t, byName["spender"].CostSource)
	b := byName["both"]
	assert.Equal(t, "mixed", b.CostSource)
	assert.InDelta(t, 1.0, b.CostGatewayUSD, 1e-9)
	assert.InDelta(t, 0.5, b.CostReportedUSD, 1e-9)

	tot := sumInventory(inv)
	assert.InDelta(t, 3.5, tot.cost, 1e-9)
	assert.InDelta(t, 1.0, tot.gateway, 1e-9)
	assert.InDelta(t, 2.5, tot.reported, 1e-9)
	assert.Equal(t, map[string]int{kindGoverned: 2, kindObserved: 1, statusBlocked: 0}, tot.counts)
}

func TestTelemetryCostAndDevelopers(t *testing.T) {
	t.Parallel()
	res := mergeTelemetry(
		[]chRow{{"name": "bot", "runs": uint64(1), "cost": 0.25, "users": []string{"alice"}}},
		[]chRow{{"name": "bot", "calls": uint64(2), "cost": 1.0}},
		[]chRow{{"name": "claude-dev", "cost": 3.0, "sessions": uint64(2), "users": []string{"dev@pinecrest.example"}}},
	)
	assert.InDelta(t, 1.25, res["bot"].CostUSD, 1e-9)
	assert.InDelta(t, 1.0, res["bot"].GatewayCostUSD, 1e-9)
	assert.InDelta(t, 0.25, res["bot"].ReportedCostUSD, 1e-9)
	assert.Equal(t, "mixed", res["bot"].costSource())
	assert.Equal(t, []string{"dev@pinecrest.example"}, res["claude-dev"].Users, "Claude Code acts for its developer")
	assert.Equal(t, "reported", res["claude-dev"].costSource())
}

func TestUsedObjectsSkipsCatalogs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []RoleUse{{Object: "orders", Commands: []string{"SELECT"}}}, usedObjects([]string{
		"SELECT * FROM information_schema.tables t JOIN pg_catalog.pg_class c ON true",
		"SELECT relname FROM pg_stat_user_tables",
		"SELECT id FROM orders",
	}))
}

func TestBudgetMetrics(t *testing.T) {
	t.Parallel()
	spent, zero := 1.25, 0.0
	agents := []*models.AIAgent{
		{Name: "spender", LLMKey: "sk-1", MaxBudget: 5},
		{Name: "db-only", MaxBudget: 3, Info: models.AIAgentInfo{DBRole: "agent_db"}},
		{Name: "busy", LLMKey: "sk-3", MaxBudget: 0},
		{Name: "unused-key", LLMKey: "sk-4", MaxBudget: 5000},
	}
	money := agentMoneyOf(agents,
		map[string]*float64{"spender": &spent, "unused-key": &zero, "busy": &zero},
		map[string]*agentTelemetry{"busy": {Name: "busy", GatewayCalls: 2}})
	assert.Equal(t, map[string]agentMoney{
		"spender": {budget: new(5.0), spend: &spent},
		"db-only": {},
		"busy":    {spend: &zero},
	}, money, "an agent that uses no door is not governed")

	s := &Service{}
	s.setMoney(money)
	reg := prom.NewPedanticRegistry()
	require.NoError(t, reg.Register(s))
	require.NoError(t, promtestutil.GatherAndCompare(reg, strings.NewReader(`
# HELP ai_agent_budget_usd Most the AI agent's key may spend at the LLM gateway, in USD.
# TYPE ai_agent_budget_usd gauge
ai_agent_budget_usd{agent="spender"} 5
# HELP ai_agent_spend_usd What the AI agent's key spent at the LLM gateway over its lifetime, in USD.
# TYPE ai_agent_spend_usd gauge
ai_agent_spend_usd{agent="busy"} 0
ai_agent_spend_usd{agent="spender"} 1.25
`), "ai_agent_budget_usd", "ai_agent_spend_usd"))

	empty := &Service{}
	n, err := promtestutil.GatherAndCount(func() *prom.Registry { r := prom.NewRegistry(); r.MustRegister(empty); return r }())
	require.NoError(t, err)
	assert.Zero(t, n, "nothing until the evaluator has read the gateway")
}

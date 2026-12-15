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
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// genAISpans selects the spans agents write: GenAI semantic conventions, and Claude Code's own spans.
const genAISpans = `(SpanName LIKE 'invoke_agent%' OR SpanName LIKE 'execute_tool%' OR SpanAttributes['gen_ai.operation.name'] != ''
  OR startsWith(SpanName, 'claude_code.'))`

// Agents' own spans carry the end user as enduser.id; Claude Code works for the developer in user.email.
const agentSpansSQL = `
SELECT ServiceName AS name,
       uniqExact(TraceId) AS runs,
       uniqExactIf(TraceId, StatusCode = 'Error') AS errors,
       sum(toFloat64OrZero(SpanAttributes['gen_ai.usage.cost'])) AS cost,
       groupUniqArrayIf(20)(if(SpanAttributes['gen_ai.request.model'] != '', SpanAttributes['gen_ai.request.model'], SpanAttributes['model']),
         SpanAttributes['gen_ai.request.model'] != '' OR (SpanName = 'claude_code.llm_request' AND SpanAttributes['model'] != '')) AS models,
       groupUniqArrayIf(50)(SpanAttributes['gen_ai.tool.name'], SpanAttributes['gen_ai.tool.name'] != '') AS tools,
       groupUniqArrayIf(20)(if(SpanAttributes['anthropic.mcp.server.name'] != '', SpanAttributes['anthropic.mcp.server.name'], SpanAttributes['mcp.server.name']),
         SpanAttributes['anthropic.mcp.server.name'] != '' OR SpanAttributes['mcp.server.name'] != '') AS mcp_servers,
       groupUniqArrayIf(100)(multiIf(SpanAttributes['enduser.id'] != '', SpanAttributes['enduser.id'],
         SpanAttributes['user.email'] != '', SpanAttributes['user.email'], ResourceAttributes['user.email']),
         SpanAttributes['enduser.id'] != '' OR (startsWith(SpanName, 'claude_code.')
           AND (SpanAttributes['user.email'] != '' OR ResourceAttributes['user.email'] != ''))) AS users,
       toUnixTimestamp(min(Timestamp)) AS first_seen, toUnixTimestamp(max(Timestamp)) AS last_seen,
       anyIf(ResourceAttributes['telemetry.sdk.name'], ResourceAttributes['telemetry.sdk.name'] != '') AS sdk_name,
       anyIf(ResourceAttributes['telemetry.sdk.language'], ResourceAttributes['telemetry.sdk.language'] != '') AS sdk_language,
       groupUniqArrayIf(20)(ScopeName, ScopeName != '') AS scopes,
       anyIf(ResourceAttributes['team'], ResourceAttributes['team'] != '') AS team
FROM otel.otel_traces
WHERE {range} AND ` + genAISpans + `
  AND ServiceName NOT IN {exclude} AND NOT startsWith(ServiceName, 'llm-gateway')
GROUP BY name`

// gatewayAgentSQL is the agent of a gateway call: a person's key PMM issued is aliased "<agent>:<email>"; a key the
// customer made themselves counts for its LiteLLM team when it has one.
const gatewayAgentSQL = `multiIf(position(SpanAttributes['metadata.user_api_key_alias'], ':') > 0,
  splitByChar(':', SpanAttributes['metadata.user_api_key_alias'])[1],
  SpanAttributes['metadata.user_api_key_team_alias'] != '', SpanAttributes['metadata.user_api_key_team_alias'],
  SpanAttributes['metadata.user_api_key_alias'])`

// gatewayPersonSQL is the person of a gateway call: the end user the agent names, else the user the key belongs to.
// Claude Code fills the request's user field with a JSON of device and session ids, which is no person.
const gatewayPersonSQL = `multiIf(SpanAttributes['enduser.id'] != '', SpanAttributes['enduser.id'],
  SpanAttributes['gen_ai.request.user'] != '' AND NOT startsWith(SpanAttributes['gen_ai.request.user'], '{'), SpanAttributes['gen_ai.request.user'],
  SpanAttributes['metadata.user_api_key_user_email'] != '', SpanAttributes['metadata.user_api_key_user_email'],
  SpanAttributes['metadata.user_api_key_user_id'] != '', SpanAttributes['metadata.user_api_key_user_id'],
  startsWith(SpanAttributes['metadata.user_api_key_end_user_id'], '{'), '',
  SpanAttributes['metadata.user_api_key_end_user_id'])`

// LiteLLM writes one litellm_request span per call it forwards, with the key's alias, the cost and the end user.
const gatewaySpansSQL = `
SELECT ` + gatewayAgentSQL + ` AS name,
       count() AS calls,
       countIf(StatusCode = 'Error') AS errors,
       countIf(StatusCode = 'Error' AND positionCaseInsensitive(StatusMessage, 'blocked') > 0) AS blocked,
       sum(toFloat64OrZero(SpanAttributes['gen_ai.cost.total_cost'])) AS cost,
       groupUniqArrayIf(20)(SpanAttributes['litellm.model_group'],
         SpanAttributes['litellm.model_group'] != '' AND NOT startsWith(SpanAttributes['gen_ai.request.model'], 'MCP: ')) AS models,
       groupUniqArrayIf(20)(splitByChar('-', substring(SpanAttributes['gen_ai.request.model'], 6))[1],
         startsWith(SpanAttributes['gen_ai.request.model'], 'MCP: ')) AS mcp_servers,
       groupUniqArrayIf(100)(` + gatewayPersonSQL + `, ` + gatewayPersonSQL + ` != '') AS users,
       toUnixTimestamp(min(Timestamp)) AS first_seen, toUnixTimestamp(max(Timestamp)) AS last_seen
FROM otel.otel_traces
WHERE {range} AND startsWith(ServiceName, 'llm-gateway') AND SpanName = 'litellm_request'
  AND SpanAttributes['metadata.user_api_key_alias'] != ''
GROUP BY name`

const claudeCodeMetricsSQL = `
SELECT ServiceName AS name,
       sumIf(Value, MetricName = 'claude_code.cost.usage') AS cost,
       uniqExactIf(Attributes['session.id'], Attributes['session.id'] != '') AS sessions,
       groupUniqArrayIf(20)(Attributes['model'], Attributes['model'] != '') AS models,
       groupUniqArrayIf(100)(if(Attributes['user.email'] != '', Attributes['user.email'], ResourceAttributes['user.email']),
         Attributes['user.email'] != '' OR ResourceAttributes['user.email'] != '') AS users,
       toUnixTimestamp(min(TimeUnix)) AS first_seen, toUnixTimestamp(max(TimeUnix)) AS last_seen,
       anyIf(ResourceAttributes['team'], ResourceAttributes['team'] != '') AS team
FROM otel.otel_metrics_sum
WHERE {mrange} AND MetricName LIKE 'claude_code.%'
  AND ServiceName NOT IN {exclude} AND NOT startsWith(ServiceName, 'llm-gateway')
GROUP BY name`

// agentTelemetry is what traces, the gateway's spans and Claude Code's metrics say about one agent in a window.
type agentTelemetry struct {
	Name            string
	Runs, Errors    int64
	GatewayCostUSD  float64
	ReportedCostUSD float64
	Models          []string
	GatewayModels   []string
	Tools           []string
	MCPServers      []string
	Users           []string
	Scopes          []string
	SDKName         string
	SDKLanguage     string
	Team            string
	ClaudeCode      bool
	GatewayCalls    int64
	GatewayBlocked  int64
	FirstSeen       time.Time
	LastSeen        time.Time
}

func excludeList() string {
	quoted := make([]string, len(notAgents))
	for i, n := range notAgents {
		quoted[i] = "'" + n + "'"
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

func windowReplacer(from, to time.Time) *strings.Replacer {
	return strings.NewReplacer(
		"{range}", fmt.Sprintf("Timestamp >= fromUnixTimestamp(%d) AND Timestamp < fromUnixTimestamp(%d)", from.Unix(), to.Unix()),
		"{mrange}", fmt.Sprintf("TimeUnix >= fromUnixTimestamp(%d) AND TimeUnix < fromUnixTimestamp(%d)", from.Unix(), to.Unix()),
		"{exclude}", excludeList(),
	)
}

func unixTime(f float64) time.Time {
	if f <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(f), 0).UTC()
}

func addUnique(dst []string, src ...string) []string {
	for _, v := range src {
		if v != "" && !slices.Contains(dst, v) {
			dst = append(dst, v)
		}
	}
	return dst
}

func (t *agentTelemetry) seen(first, last time.Time) {
	if !first.IsZero() && (t.FirstSeen.IsZero() || first.Before(t.FirstSeen)) {
		t.FirstSeen = first
	}
	if last.After(t.LastSeen) {
		t.LastSeen = last
	}
}

func (t *agentTelemetry) addSpans(r chRow) {
	t.Runs += int64(r.f("runs"))
	t.Errors += int64(r.f("errors"))
	t.reported(r.f("cost"))
	t.Models = addUnique(t.Models, r.list("models")...)
	t.Tools = addUnique(t.Tools, r.list("tools")...)
	t.MCPServers = addUnique(t.MCPServers, r.list("mcp_servers")...)
	t.Users = addUnique(t.Users, r.list("users")...)
	t.Scopes = addUnique(t.Scopes, r.list("scopes")...)
	t.SDKName, t.SDKLanguage = r.str("sdk_name"), r.str("sdk_language")
	if t.Team == "" {
		t.Team = r.str("team")
	}
	for _, sc := range t.Scopes {
		if strings.Contains(sc, "claude_code") {
			t.ClaudeCode = true
		}
	}
	t.seen(unixTime(r.f("first_seen")), unixTime(r.f("last_seen")))
}

func (t *agentTelemetry) reported(cost float64) {
	t.ReportedCostUSD += cost
}

// cost is the larger of the gateway's charge and the agent's own report: a call both count must count once, and a
// subscription call the gateway prices at $0 still has the API-price cost the agent reports.
func (t *agentTelemetry) cost() float64 {
	return max(t.GatewayCostUSD, t.ReportedCostUSD)
}

// costSource says where an agent's cost comes from: "gateway", "reported", "mixed", or "" without cost.
func (t *agentTelemetry) costSource() string {
	switch {
	case t.GatewayCostUSD > 0 && t.ReportedCostUSD > 0:
		return "mixed"
	case t.GatewayCostUSD > 0:
		return "gateway"
	case t.ReportedCostUSD > 0:
		return "reported"
	default:
		return ""
	}
}

func (t *agentTelemetry) addGateway(r chRow) {
	t.GatewayCalls += int64(r.f("calls"))
	t.GatewayBlocked += int64(r.f("blocked"))
	t.GatewayCostUSD += r.f("cost")
	t.GatewayModels = addUnique(t.GatewayModels, r.list("models")...)
	t.MCPServers = addUnique(t.MCPServers, r.list("mcp_servers")...)
	t.Users = addUnique(t.Users, r.list("users")...)
	// An agent that writes no spans of its own still runs: each gateway call is one.
	if t.Runs == 0 {
		t.Runs = int64(r.f("calls"))
		t.Errors = int64(r.f("errors"))
	}
	t.seen(unixTime(r.f("first_seen")), unixTime(r.f("last_seen")))
}

func (t *agentTelemetry) addClaudeCode(r chRow) {
	t.ClaudeCode = true
	t.reported(r.f("cost"))
	t.Models = addUnique(t.Models, r.list("models")...)
	t.Users = addUnique(t.Users, r.list("users")...)
	if t.Runs == 0 {
		t.Runs = int64(r.f("sessions"))
	}
	if t.Team == "" {
		t.Team = r.str("team")
	}
	t.seen(unixTime(r.f("first_seen")), unixTime(r.f("last_seen")))
}

func (t *agentTelemetry) finish() {
	for _, tool := range t.Tools {
		// Claude Code names an MCP tool mcp__<server>__<tool>.
		if rest, ok := strings.CutPrefix(tool, "mcp__"); ok {
			if server, _, ok := strings.Cut(rest, "__"); ok {
				t.MCPServers = addUnique(t.MCPServers, server)
			}
		}
	}
	// The gateway names the models it served; the agent's own telemetry may name them its own way, such as Claude
	// Code's "claude-sonnet-5[1m]" for a model the gateway serves as claude-sonnet-5.
	if len(t.GatewayModels) > 0 {
		t.Models = slices.Clone(t.GatewayModels)
	}
	sort.Strings(t.Models)
	sort.Strings(t.Tools)
	sort.Strings(t.MCPServers)
	sort.Strings(t.Users)
}

// mergeTelemetry combines the rows of the three sources by agent name.
func mergeTelemetry(spans, gateway, claude []chRow) map[string]*agentTelemetry {
	res := map[string]*agentTelemetry{}
	add := func(rows []chRow, fn func(*agentTelemetry, chRow)) {
		for _, r := range rows {
			name := r.str("name")
			if name == "" {
				continue
			}
			t, ok := res[name]
			if !ok {
				t = &agentTelemetry{Name: name}
				res[name] = t
			}
			fn(t, r)
		}
	}
	add(spans, (*agentTelemetry).addSpans)
	add(gateway, (*agentTelemetry).addGateway)
	add(claude, (*agentTelemetry).addClaudeCode)
	for _, t := range res {
		t.finish()
	}
	return res
}

// telemetry returns what PMM's telemetry says about each agent between from and to; a source that fails is left out,
// and only when every source fails is that an error.
func (s *Service) telemetry(ctx context.Context, from, to time.Time) (map[string]*agentTelemetry, error) {
	r := windowReplacer(from, to)
	var spans, gateway, claude []chRow
	var errs []error
	for _, q := range []struct {
		name string
		sql  string
		dst  *[]chRow
	}{
		{"agent spans", agentSpansSQL, &spans},
		{"gateway spans", gatewaySpansSQL, &gateway},
		{"Claude Code metrics", claudeCodeMetricsSQL, &claude},
	} {
		rows, err := queryClickHouse(ctx, s.otel, r.Replace(q.sql))
		if err != nil {
			s.l.Warnf("Agent telemetry: %s unavailable: %v.", q.name, err)
			errs = append(errs, fmt.Errorf("%s: %w", q.name, err))
			continue
		}
		*q.dst = rows
	}
	if len(errs) == 3 { //nolint:mnd
		return nil, errors.Join(errs...)
	}
	return mergeTelemetry(spans, gateway, claude), nil
}

// frameworkScopes maps instrumentation scope or SDK name fragments to the framework they reveal, most specific first.
var frameworkScopes = []struct{ fragment, label string }{
	{"claude_code", "Claude Code"},
	{"langgraph", "LangGraph"},
	{"langchain", "LangChain"},
	{"crewai", "CrewAI"},
	{"llama_index", "LlamaIndex"},
	{"llamaindex", "LlamaIndex"},
	{"autogen", "AutoGen"},
	{"semantic_kernel", "Semantic Kernel"},
	{"semantickernel", "Semantic Kernel"},
	{"openai_agents", "OpenAI Agents SDK"},
	{"openai-agents", "OpenAI Agents SDK"},
	{"pydantic_ai", "Pydantic AI"},
	{"strands", "Strands Agents"},
	{"google.adk", "Google ADK"},
	{"google_genai", "Google GenAI SDK"},
	{"google.genai", "Google GenAI SDK"},
	{"vertexai", "Vertex AI SDK"},
	{"bedrock", "AWS Bedrock"},
	{"botocore", "AWS Bedrock"},
	{"anthropic", "Anthropic SDK"},
	{"openai", "OpenAI SDK"},
	{"vercel", "Vercel AI SDK"},
}

var sdkLanguages = map[string]string{
	"python": "Python", "nodejs": "Node.js", "go": "Go", "java": "Java", "dotnet": ".NET", "ruby": "Ruby",
	"rust": "Rust", "php": "PHP", "cpp": "C++", "erlang": "Erlang", "swift": "Swift", "webjs": "JavaScript",
}

// knownHarnesses maps service names that coding agents use by default to their label.
var knownHarnesses = map[string]string{
	"claude-code": "Claude Code", "cursor": "Cursor", "codex": "Codex CLI", "codex-cli": "Codex CLI",
	"gemini-cli": "Gemini CLI", "copilot": "GitHub Copilot", "aider": "Aider", "goose": "Goose",
}

// frameworkLabel is a short human name of what an agent is built with, from its telemetry, else from the harness it
// was registered with.
func frameworkLabel(service, sdkName, sdkLanguage string, scopes []string, claudeCode bool, harness string) string {
	if claudeCode {
		return "Claude Code"
	}
	if l, ok := knownHarnesses[strings.ToLower(service)]; ok {
		return l
	}
	lang := sdkLanguages[strings.ToLower(sdkLanguage)]
	withLang := func(label string) string {
		if lang == "" || label == "Claude Code" {
			return label
		}
		return label + " (" + lang + ")"
	}
	names := make([]string, 0, len(scopes)+1)
	for _, sc := range scopes {
		names = append(names, strings.ToLower(sc))
	}
	names = append(names, strings.ToLower(sdkName))
	for _, f := range frameworkScopes {
		for _, n := range names {
			if strings.Contains(n, f.fragment) {
				return withLang(f.label)
			}
		}
	}
	if lang != "" {
		return "OpenTelemetry (" + lang + ")"
	}
	switch harness {
	case "claude-code":
		return "Claude Code"
	case "openai-sdk":
		return "OpenAI-compatible SDK"
	case "":
		return ""
	default:
		return "OpenTelemetry"
	}
}

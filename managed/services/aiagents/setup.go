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
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Harnesses are the agent runtimes PMM can write a setup for.
var Harnesses = map[string]string{
	"claude-code": "Claude Code",
	"openai-sdk":  "OpenAI-compatible SDK (Python, JS, LangChain, ...)",
	"other":       "Other agent framework with OpenTelemetry",
}

var agentName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

// Setup is what an admin gets after adding an agent: its environment and a prompt an AI assistant can follow to wire
// the agent to PMM. The two tokens in it are shown once.
type Setup struct {
	Agent     string            `json:"agent"`
	Harness   string            `json:"harness"`
	Env       map[string]string `json:"env"`
	Prompt    string            `json:"prompt"`
	Dashboard string            `json:"dashboard"`
}

type guideParams struct {
	agent, harness, gatewayKey, pmmToken, model, team, repo, dbRole string
	pmmURL, gatewayURL                                              string
}

func guide(p guideParams) *Setup {
	var attrs []string
	for _, kv := range [][2]string{{"team", p.team}, {"repo", p.repo}} {
		if kv[1] != "" {
			attrs = append(attrs, kv[0]+"="+kv[1])
		}
	}
	env := map[string]string{
		"OTEL_SERVICE_NAME":           p.agent,
		"OTEL_EXPORTER_OTLP_ENDPOINT": p.pmmURL + "/otlp",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_EXPORTER_OTLP_HEADERS":  "Authorization=Bearer " + p.pmmToken,
	}
	if len(attrs) > 0 {
		env["OTEL_RESOURCE_ATTRIBUTES"] = strings.Join(attrs, ",")
	}
	var how, keyVar string
	if p.harness == "claude-code" {
		for k, v := range map[string]string{
			"ANTHROPIC_BASE_URL": p.gatewayURL, "ANTHROPIC_AUTH_TOKEN": p.gatewayKey, "ANTHROPIC_MODEL": p.model,
			"ANTHROPIC_DEFAULT_HAIKU_MODEL": p.model, "ANTHROPIC_DEFAULT_SONNET_MODEL": p.model,
			"ANTHROPIC_DEFAULT_OPUS_MODEL": p.model, "CLAUDE_CODE_ENABLE_TELEMETRY": "1",
			"OTEL_METRICS_EXPORTER": "otlp", "OTEL_LOGS_EXPORTER": "otlp",
			// Claude Code sends no traces without both, and the Runs page builds a run only from traces.
			"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA": "1", "OTEL_TRACES_EXPORTER": "otlp",
		} {
			env[k] = v
		}
		how = "Claude Code reads these at start: put them in the `env` block of `.claude/settings.json` (or the shell " +
			"that starts it). It then sends its model calls through PMM's gateway, and its usage metrics, events and " +
			"traces (one per run, for PMM's Runs page) to PMM; prompts stay out unless OTEL_LOG_USER_PROMPTS=1."
		keyVar = "ANTHROPIC_AUTH_TOKEN"
	} else {
		env["OPENAI_BASE_URL"] = p.gatewayURL + "/v1"
		env["OPENAI_API_KEY"] = p.gatewayKey
		env["AGENT_MODEL"] = p.model
		env["OTEL_TRACES_EXPORTER"] = "otlp"
		how = "Point the OpenAI-compatible client at OPENAI_BASE_URL with OPENAI_API_KEY, model AGENT_MODEL. Instrument it " +
			"with OpenTelemetry (for Python: opentelemetry-instrumentation-openai-v2) and wrap each task in a span named " +
			fmt.Sprintf("`invoke_agent %s` with the attribute gen_ai.agent.name=%s, and each tool call in ", p.agent, p.agent) +
			"`execute_tool <tool>`."
		keyVar = "OPENAI_API_KEY"
	}
	role := p.dbRole
	if role == "" {
		role = "agent_" + strings.ReplaceAll(p.agent, "-", "_")
	}
	harness := Harnesses[p.harness]
	if harness == "" {
		harness = p.harness
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	dashboard, dashboardName := "/graph/d/ai-agent-details?var-agent="+p.agent, "Agent details"
	if p.harness == "claude-code" {
		dashboard, dashboardName = "/graph/d/claude-code-usage?var-service="+p.agent, "Coding agents"
	}
	lines := []string{
		fmt.Sprintf("Connect the AI agent `%s` (%s) to Percona Monitoring and Management (PMM).", p.agent, harness),
		"",
		"1. Set these environment variables where the agent starts (keep the two tokens secret):",
	}
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("   %s=%s", k, env[k]))
	}
	lines = append(lines,
		"2. "+how,
		"3. PMM's certificate may be self-signed: if TLS fails, add PMM's CA to the agent's trust store (for Node: "+
			"NODE_EXTRA_CA_CERTS=<pmm-ca.pem>, set before the process starts) rather than turning verification off.",
		fmt.Sprintf("4. If the agent runs SQL, start every statement it sends with the comment "+
			"/* agent='%s',tool='<tool>',prompt_version='<version>' */, so PMM's Query Analytics "+
			"groups the agent's queries by agent, tool and prompt version.", p.agent),
		fmt.Sprintf("5. Give the agent its own database user, for example `CREATE ROLE %s LOGIN PASSWORD '...'` with only the "+
			"grants it needs. When an admin blocks the agent in PMM, PMM disables this user.", role),
		fmt.Sprintf("6. Check: `curl -s -H \"Authorization: Bearer $%s\" %s/v1/models` lists the model, and after "+
			"the first task the agent `%s` shows data in PMM > AI agents > Agents and in the %s dashboard.",
			keyVar, p.gatewayURL, p.agent, dashboardName),
	)
	return &Setup{
		Agent:     p.agent,
		Harness:   p.harness,
		Env:       env,
		Prompt:    strings.Join(lines, "\n"),
		Dashboard: p.pmmURL + dashboard,
	}
}

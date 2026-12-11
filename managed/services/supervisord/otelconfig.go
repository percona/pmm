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

package supervisord

import (
	"fmt"
	"strings"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/otel"
)

// postgresHeaderPattern matches the header PostgreSQL repeats on DETAIL, HINT and similar lines joined to their entry.
const postgresHeaderPattern = `(?m)^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)? \S+ \[\d+\] (?:\S+@\S+ )?` +
	`(DETAIL|HINT|CONTEXT|STATEMENT|QUERY|LOCATION):`

// genAIContentKeys matches the span attributes that carry GenAI prompt and response content.
const genAIContentKeys = `^((gen_ai\.prompt|gen_ai\.completion|llm\.input_messages|llm\.output_messages)(\..*)?` +
	`|gen_ai\.input\.messages|gen_ai\.output\.messages|gen_ai\.system_instructions` +
	`|gen_ai\.tool\.call\.arguments|gen_ai\.tool\.call\.result|input\.value|output\.value)$`

// genAIStructuredKeys are the content attributes that may hold a map or a list rather than text.
var genAIStructuredKeys = []string{
	"gen_ai.input.messages", "gen_ai.output.messages", "gen_ai.system_instructions", "gen_ai.tool.call.arguments",
	"gen_ai.tool.call.result", "gen_ai.prompt", "gen_ai.completion", "input.value", "output.value",
}

// genAIEventNames matches the span events that carry GenAI content.
const genAIEventNames = `^gen_ai\.`

// ottlString is s as an OTTL string literal inside a single-quoted YAML scalar; the collector reads $$ as $.
func ottlString(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, "$", "$$"), "'", "''") + `"`
}

// genAIMessageEvents matches the GenAI log events that are nothing but a prompt or a response.
const genAIMessageEvents = `^gen_ai\.((user|system|assistant|tool)\.message|choice)$`

// genAILogEvent is true for a log record that is a GenAI event, named in the record or in its event.name attribute.
func genAILogEvent(pattern string) string {
	p := ottlString(pattern)
	return `IsMatch(attributes["event.name"], ` + p + `) or IsMatch(event_name, ` + p + `)`
}

// claudeCodePrompt is true for Claude Code's user_prompt event, whose prompt attribute holds the prompt text.
const claudeCodePrompt = `attributes["event.name"] == "user_prompt" or event_name == "claude_code.user_prompt"`

// genAIContent is the collector config that enforces the content policy, and the processors it adds to each pipeline.
type genAIContent struct {
	yaml         string
	traces, logs []string
}

func enabledRules(policy models.AIContentPolicy) []models.AIMaskingRule {
	var rules []models.AIMaskingRule
	for _, r := range policy.MaskingRules {
		if r.Enabled && r.Pattern != "" {
			rules = append(rules, r)
		}
	}
	return rules
}

// genAIContentProcessors returns the processors that enforce the content policy on traces and logs. With content off
// they delete GenAI content attributes, span events and message log events, and Claude Code's prompt text; with content
// on they apply the enabled masking rules to the same content.
func genAIContentProcessors(policy models.AIContentPolicy) genAIContent {
	keys := ottlString(genAIContentKeys)
	events := ottlString(genAIEventNames)
	if !policy.StoreContent {
		return genAIContent{
			yaml: `  filter/genai_content:
    error_mode: ignore
    traces:
      spanevent:
        - 'IsMatch(name, ` + events + `)'
  transform/genai_content:
    error_mode: ignore
    trace_statements:
      - context: span
        statements:
          - 'delete_matching_keys(attributes, ` + keys + `)'
  filter/genai_logs:
    error_mode: ignore
    logs:
      log_record:
        - '` + genAILogEvent(genAIMessageEvents) + `'
  transform/genai_logs:
    error_mode: ignore
    log_statements:
      - context: log
        statements:
          - 'delete_matching_keys(attributes, ` + keys + `)'
          - 'delete_key(attributes, "prompt") where ` + claudeCodePrompt + `'
          - 'set(body, "") where ` + genAILogEvent(genAIEventNames) + `'
`,
			traces: []string{"filter/genai_content", "transform/genai_content"},
			logs:   []string{"filter/genai_logs", "transform/genai_logs"},
		}
	}
	rules := enabledRules(policy)
	if len(rules) == 0 {
		return genAIContent{}
	}
	mask := func(target, rule string, r models.AIMaskingRule) string {
		return `          - '` + rule + `(` + target + `, ` + ottlString(r.Pattern) + `, ` + ottlString(r.Replacement) + `)`
	}
	var b strings.Builder
	// Structured content (messages, tool arguments and results) becomes its JSON text first, which the clickhouse
	// exporter stores anyway, so that the rules reach the strings nested in it.
	asJSON := func(target, cond string) string {
		if cond != "" {
			cond = " and (" + cond + ")"
		}
		return `          - 'set(` + target + `, String(` + target + `)) where (IsMap(` + target + `) or IsList(` + target + `))` + cond + "'\n"
	}
	// The cache holds a copy of only the content attributes, so the rules never touch the other attributes.
	cached := func(context string) {
		b.WriteString(`      - context: ` + context + `
        statements:
`)
		for _, k := range genAIStructuredKeys {
			b.WriteString(asJSON(`attributes[`+ottlString(k)+`]`, ""))
		}
		b.WriteString(`          - 'merge_maps(cache, attributes, "upsert")'
          - 'keep_matching_keys(cache, ` + keys + `)'
`)
		for _, r := range rules {
			b.WriteString(mask(`cache, "value"`, "replace_all_patterns", r) + "'\n")
		}
		b.WriteString(`          - 'merge_maps(attributes, cache, "upsert")'
`)
	}
	b.WriteString(`  transform/genai_content:
    error_mode: ignore
    trace_statements:
`)
	cached("span")
	b.WriteString(`      - context: spanevent
        statements:
`)
	spanEvent := `IsMatch(name, ` + events + `)`
	for _, k := range genAIStructuredKeys {
		b.WriteString(asJSON(`attributes[`+ottlString(k)+`]`, spanEvent))
	}
	for _, r := range rules {
		b.WriteString(mask(`attributes, "value"`, "replace_all_patterns", r) + ` where ` + spanEvent + `'` + "\n")
	}
	b.WriteString(`  transform/genai_logs:
    error_mode: ignore
    log_statements:
`)
	cached("log")
	event := genAILogEvent(genAIEventNames)
	b.WriteString(asJSON("body", event))
	for _, r := range rules {
		b.WriteString(mask(`attributes["prompt"]`, "replace_pattern", r) + ` where ` + claudeCodePrompt + `'` + "\n")
		b.WriteString(mask(`body`, "replace_pattern", r) + ` where ` + event + `'` + "\n")
	}
	return genAIContent{yaml: b.String(), traces: []string{"transform/genai_content"}, logs: []string{"transform/genai_logs"}}
}

// buildOtelCollectorConfigYAML returns the server-side otel-collector config YAML.
// OTLP receives logs, traces, and metrics; serverLogs adds filelog receivers for PMM Server's own logs to the logs
// pipeline. Separate ClickHouse exporter instances apply TTL per signal; content is the GenAI content policy of traces.
// LogRetentionDays, spanRetentionDays, metricsRetentionDays control exporter TTL (table-level TTL also set in PMM DDL).
func buildOtelCollectorConfigYAML(endpoint, username, password string, logRetentionDays, spanRetentionDays, metricsRetentionDays int, serverLogs otel.ServerLogs, content models.AIContentPolicy) string { //nolint:lll
	if endpoint == "" {
		endpoint = "127.0.0.1:9000"
	}
	if username == "" {
		username = "default"
	}
	if logRetentionDays <= 0 {
		logRetentionDays = 7
	}
	if spanRetentionDays <= 0 {
		spanRetentionDays = 7
	}
	if metricsRetentionDays <= 0 {
		metricsRetentionDays = 90
	}
	chEndpoint := "tcp://" + endpoint
	logsTTL := fmt.Sprintf("%dh", logRetentionDays*24)        //nolint:mnd
	tracesTTL := fmt.Sprintf("%dh", spanRetentionDays*24)     //nolint:mnd
	metricsTTL := fmt.Sprintf("%dh", metricsRetentionDays*24) //nolint:mnd

	// Exporter blocks: component type is "clickhouse"; multiple instances use type/name keys (e.g. clickhouse/logs).
	// Underscore-only keys like "clickhouse_logs" are invalid — the loader treats them as unknown types.
	// create_schema false — PMM-managed applies DDL (otel.logs, otel.otel_traces, otel.otel_metrics_sum, ...).
	exporters := fmt.Sprintf(`exporters:
  clickhouse/logs:
    endpoint: %s
    database: otel
    username: %s
    password: %s
    logs_table_name: logs
    create_schema: false
    ttl: %s
    timeout: 5s
    retry_on_failure:
      enabled: true
      initial_interval: 5s
      max_interval: 30s
      max_elapsed_time: 300s
  clickhouse/traces:
    endpoint: %s
    database: otel
    username: %s
    password: %s
    traces_table_name: otel_traces
    create_schema: false
    ttl: %s
    timeout: 5s
    retry_on_failure:
      enabled: true
      initial_interval: 5s
      max_interval: 30s
      max_elapsed_time: 300s
  clickhouse/metrics:
    endpoint: %s
    database: otel
    username: %s
    password: %s
    create_schema: false
    ttl: %s
    timeout: 5s
    metrics_tables:
      sum:
        name: otel_metrics_sum
    retry_on_failure:
      enabled: true
      initial_interval: 5s
      max_interval: 30s
      max_elapsed_time: 300s
`, chEndpoint, quoteYAMLString(username), quoteYAMLString(password), logsTTL,
		chEndpoint, quoteYAMLString(username), quoteYAMLString(password), tracesTTL,
		chEndpoint, quoteYAMLString(username), quoteYAMLString(password), metricsTTL)

	logsReceivers := "[" + strings.Join(append([]string{"otlp"}, serverLogs.ReceiverIDs...), ", ") + "]"
	gc := genAIContentProcessors(content)
	pipeline := func(processors ...string) string { return "[" + strings.Join(processors, ", ") + "]" }
	tracesProcessors := pipeline(append(append([]string{"memory_limiter"}, gc.traces...), "batch")...)
	logsProcessors := pipeline(append(append([]string{"memory_limiter", "transform"}, gc.logs...), "batch")...)

	// OTTL statements cannot be wrapped.
	//nolint:lll
	return `# Managed by pmm-managed. DO NOT EDIT.
extensions:
  ` + otel.ServerLogStorage + `:
    directory: ` + otelCollectorStorageDir + `
receivers:
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
      http:
        endpoint: 0.0.0.0:4318
` + serverLogs.ReceiversYAML + `processors:
  memory_limiter:
    check_interval: 1s
    limit_mib: 512
  transform:
    error_mode: ignore
    log_statements:
      - set(resource.attributes["pmm_source"], resource.attributes["node_name"]) where resource.attributes["node_name"] != nil
      - set(resource.attributes["service.name"], resource.attributes["service_name"]) where resource.attributes["service.name"] == nil and resource.attributes["service_name"] != nil
      - set(resource.attributes["service.name"], resource.attributes["node_name"]) where resource.attributes["service.name"] == nil and resource.attributes["node_name"] != nil
      - replace_pattern(log.body, "` + strings.ReplaceAll(postgresHeaderPattern, `\`, `\\`) + `", "$$1:") where log.attributes["log.preset"] == "postgres"
` + gc.yaml + `  batch:
    timeout: 1s
    send_batch_size: 1024
    send_batch_max_size: 2048
` + exporters + `
service:
  extensions: [` + otel.ServerLogStorage + `]
  pipelines:
    logs:
      receivers: ` + logsReceivers + `
      processors: ` + logsProcessors + `
      exporters: [clickhouse/logs]
    traces:
      receivers: [otlp]
      processors: ` + tracesProcessors + `
      exporters: [clickhouse/traces]
    metrics:
      receivers: [otlp]
      processors: [memory_limiter, batch]
      exporters: [clickhouse/metrics]
`
}

// quoteYAMLString doubles single quotes for YAML single-quoted style when needed.
func quoteYAMLString(s string) string {
	if s == "" || (!strings.Contains(s, "'") && !strings.Contains(s, "\n")) {
		return "'" + s + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

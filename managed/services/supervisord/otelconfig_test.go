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
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/otel"
)

func TestBuildOtelCollectorConfigYAML(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, models.AIContentPolicy{})

	require.Contains(t, yaml, "receivers:")
	require.Contains(t, yaml, "processors:")
	require.Contains(t, yaml, "exporters:")
	require.Contains(t, yaml, "service:")

	require.Contains(t, yaml, "otlp:")
	require.Contains(t, yaml, "endpoint: 0.0.0.0:4317")
	require.Contains(t, yaml, "endpoint: 0.0.0.0:4318")

	require.Contains(t, yaml, "clickhouse/logs:")
	require.Contains(t, yaml, "clickhouse/traces:")
	require.Contains(t, yaml, "clickhouse/metrics:")
	require.Contains(t, yaml, "logs_table_name: logs")
	require.Contains(t, yaml, "traces_table_name: otel_traces")
	require.Contains(t, yaml, "otel_metrics_sum")
	require.Contains(t, yaml, "create_schema: false")

	require.Contains(t, yaml, "pipelines:")
	require.Contains(t, yaml, "exporters: [clickhouse/logs]")
	require.Contains(t, yaml, "exporters: [clickhouse/traces]")
	require.Contains(t, yaml, "exporters: [clickhouse/metrics]")
	require.Contains(t, yaml, "ttl: 168h", "logs and traces 7d")
	require.Contains(t, yaml, "ttl: 2160h", "metrics 90d")
}

func TestBuildOtelCollectorConfigYAML_CustomParams(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("ch-host:9000", "myuser", "mypass", 14, 3, 30, otel.ServerLogs{}, models.AIContentPolicy{})

	require.Contains(t, yaml, "endpoint: tcp://ch-host:9000")
	require.Contains(t, yaml, "username: 'myuser'")
	require.Contains(t, yaml, "password: 'mypass'")
	require.True(t, strings.Contains(yaml, "ttl: 336h") || strings.Contains(yaml, "ttl: 72h"))
}

func TestBuildOtelCollectorConfigYAML_Defaults(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("", "", "", 0, 0, 0, otel.ServerLogs{}, models.AIContentPolicy{})

	require.Contains(t, yaml, "endpoint: tcp://127.0.0.1:9000")
	require.Contains(t, yaml, "username: 'default'")
}

func TestBuildOtelCollectorConfigYAML_ServiceName(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, models.AIContentPolicy{})

	fromService := `set(resource.attributes["service.name"], resource.attributes["service_name"]) where resource.attributes["service.name"] == nil and resource.attributes["service_name"] != nil`
	fromNode := `set(resource.attributes["service.name"], resource.attributes["node_name"]) where resource.attributes["service.name"] == nil and resource.attributes["node_name"] != nil`
	require.Contains(t, yaml, fromService)
	require.Contains(t, yaml, fromNode)
	require.Less(t, strings.Index(yaml, fromService), strings.Index(yaml, fromNode), "service_name wins over node_name")
}

func TestBuildOtelCollectorConfigYAML_PostgresHeaders(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, models.AIContentPolicy{})
	assert.Contains(t, yaml, `replace_pattern(log.body, "(?m)^\\d{4}-\\d{2}-\\d{2} \\d{2}:\\d{2}:\\d{2}(?:\\.\\d+)? \\S+ \\[\\d+\\] (?:\\S+@\\S+ )?(DETAIL|HINT|CONTEXT|STATEMENT|QUERY|LOCATION):", "$$1:") where log.attributes["log.preset"] == "postgres"`)

	// OTTL's replace_pattern uses Go's regexp, so this is what the collector does to a joined entry.
	body := "execute <unnamed>: SELECT pg_database_size($1)\n" +
		"2026-10-17 21:59:31.311 GMT [349071] DETAIL:  Parameters: $1 = 'shop'\n" +
		"2026-10-17 21:59:31.311 GMT [349071] pmm@postgres HINT:  See the server log.\n" +
		"\t\tFROM pg_database 2026-10-17 12:00:00 GMT [1] LOG:  not a header"
	assert.Equal(t, "execute <unnamed>: SELECT pg_database_size($1)\n"+
		"DETAIL:  Parameters: $1 = 'shop'\n"+
		"HINT:  See the server log.\n"+
		"\t\tFROM pg_database 2026-10-17 12:00:00 GMT [1] LOG:  not a header",
		regexp.MustCompile(postgresHeaderPattern).ReplaceAllString(body, "$1:"))
}

type renderedOtelConfig struct {
	Extensions map[string]map[string]any `yaml:"extensions"`
	Receivers  map[string]any            `yaml:"receivers"`
	Service    struct {
		Extensions []string `yaml:"extensions"`
		Pipelines  map[string]struct {
			Receivers []string `yaml:"receivers"`
		} `yaml:"pipelines"`
	} `yaml:"service"`
}

func TestBuildOtelCollectorConfigYAML_ServerLogs(t *testing.T) {
	t.Parallel()

	t.Run("with receivers", func(t *testing.T) {
		t.Parallel()
		serverLogs := otel.ServerLogs{
			ReceiversYAML: "  filelog/srv_x:\n    include: ['/srv/logs/x.log']\n",
			ReceiverIDs:   []string{"filelog/srv_x"},
		}
		var cfg renderedOtelConfig
		require.NoError(t, yaml.Unmarshal([]byte(buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, serverLogs, models.AIContentPolicy{})), &cfg))

		assert.Equal(t, []string{"otlp", "filelog/srv_x"}, cfg.Service.Pipelines["logs"].Receivers)
		assert.Equal(t, []string{"otlp"}, cfg.Service.Pipelines["traces"].Receivers)
		assert.Contains(t, cfg.Receivers, "filelog/srv_x")
		assert.Contains(t, cfg.Receivers, "otlp")
		assert.Equal(t, []string{otel.ServerLogStorage}, cfg.Service.Extensions)
		assert.Equal(t, "/srv/otelcol/storage", cfg.Extensions[otel.ServerLogStorage]["directory"])
	})

	t.Run("without receivers", func(t *testing.T) {
		t.Parallel()
		var cfg renderedOtelConfig
		require.NoError(t, yaml.Unmarshal([]byte(buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, models.AIContentPolicy{})), &cfg))

		assert.Equal(t, []string{"otlp"}, cfg.Service.Pipelines["logs"].Receivers)
		assert.Equal(t, []string{otel.ServerLogStorage}, cfg.Service.Extensions)
	})
}

func TestWriteOtelCollectorConfig_Unchanged(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o600))

	written, err := writeOtelCollectorConfig(path, []byte("a: 1\n"), func(string) error {
		t.Fatal("validator called for an unchanged config")
		return nil
	})
	require.NoError(t, err)
	assert.False(t, written)
}

func TestWriteOtelCollectorConfig_Changed(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o600))

	var validated string
	written, err := writeOtelCollectorConfig(path, []byte("a: 2\n"), func(p string) error {
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		validated = string(b)
		return nil
	})
	require.NoError(t, err)
	assert.True(t, written)
	assert.Equal(t, "a: 2\n", validated, "the validator sees the new config")
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "a: 2\n", string(b))
	assert.NoFileExists(t, path+".new")
}

func TestWriteOtelCollectorConfig_Missing(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")

	written, err := writeOtelCollectorConfig(path, []byte("a: 1\n"), func(string) error { return nil })
	require.NoError(t, err)
	assert.True(t, written)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "a: 1\n", string(b))
}

func TestWriteOtelCollectorConfig_InvalidKeepsOld(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o600))

	invalid := errors.New("invalid config")
	written, err := writeOtelCollectorConfig(path, []byte("a: 2\n"), func(string) error { return invalid })
	require.ErrorIs(t, err, invalid)
	assert.False(t, written)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "a: 1\n", string(b))
	assert.NoFileExists(t, path+".new")
}

func TestQuoteYAMLString(t *testing.T) {
	t.Parallel()

	require.Equal(t, "'simple'", quoteYAMLString("simple"))
	require.Equal(t, "''''", quoteYAMLString("'"))
	require.Equal(t, "'a''b'", quoteYAMLString("a'b"))
}

func TestBuildOtelCollectorConfigYAML_ValidYAMLStructure(t *testing.T) {
	t.Parallel()

	yaml := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, models.AIContentPolicy{})

	require.Contains(t, yaml, "receivers:")
	require.Contains(t, yaml, "processors:")
	require.Contains(t, yaml, "exporters:")
	require.Contains(t, yaml, "service:")
}

// fakeRecordingSupervisorctl returns a supervisorctl stand-in that records its arguments and exits with the code in the
// returned file ("0" by default).
func fakeRecordingSupervisorctl(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	code := filepath.Join(dir, "code")
	require.NoError(t, os.WriteFile(code, []byte("0"), 0o600))
	script := filepath.Join(dir, "supervisorctl")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\nexit $(cat "+code+")\n"), 0o700))
	return script, calls, code
}

func TestRestartOtelCollectorIfPending(t *testing.T) {
	t.Parallel()

	script, calls, code := fakeRecordingSupervisorctl(t)
	s := &Service{supervisorctlPath: script, l: logrus.WithField("test", t.Name())}

	s.restartOtelCollectorIfPending(true)
	assert.NoFileExists(t, calls, "nothing pending, no restart")

	s.otelRestartPending = true
	s.restartOtelCollectorIfPending(false)
	assert.NoFileExists(t, calls, "a disabled collector is not started")
	assert.True(t, s.otelRestartPending)

	require.NoError(t, os.WriteFile(code, []byte("1"), 0o600))
	s.restartOtelCollectorIfPending(true)
	assert.True(t, s.otelRestartPending, "a failed restart is retried on the next update")

	require.NoError(t, os.WriteFile(code, []byte("0"), 0o600))
	s.restartOtelCollectorIfPending(true)
	assert.False(t, s.otelRestartPending)

	b, err := os.ReadFile(calls)
	require.NoError(t, err)
	assert.Equal(t, "restart otel-collector\nrestart otel-collector\n", string(b))
}

func TestBuildOtelCollectorConfigYAML_GenAIContent(t *testing.T) {
	t.Parallel()

	type statementGroup struct {
		Context    string   `yaml:"context"`
		Statements []string `yaml:"statements"`
	}
	type contentConfig struct {
		Processors struct {
			Filter *struct {
				ErrorMode string `yaml:"error_mode"`
				Traces    struct {
					SpanEvent []string `yaml:"spanevent"`
				} `yaml:"traces"`
			} `yaml:"filter/genai_content"`
			Transform *struct {
				ErrorMode       string           `yaml:"error_mode"`
				TraceStatements []statementGroup `yaml:"trace_statements"`
			} `yaml:"transform/genai_content"`
			FilterLogs *struct {
				Logs struct {
					LogRecord []string `yaml:"log_record"`
				} `yaml:"logs"`
			} `yaml:"filter/genai_logs"`
			TransformLogs *struct {
				ErrorMode     string           `yaml:"error_mode"`
				LogStatements []statementGroup `yaml:"log_statements"`
			} `yaml:"transform/genai_logs"`
		} `yaml:"processors"`
		Service struct {
			Pipelines map[string]struct {
				Processors []string `yaml:"processors"`
			} `yaml:"pipelines"`
		} `yaml:"service"`
	}
	render := func(t *testing.T, p models.AIContentPolicy) (contentConfig, string) {
		t.Helper()
		raw := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, p)
		var cfg contentConfig
		require.NoError(t, yaml.Unmarshal([]byte(raw), &cfg))
		return cfg, raw
	}
	keys := `"^((gen_ai\\.prompt|gen_ai\\.completion|llm\\.input_messages|llm\\.output_messages)(\\..*)?` +
		`|gen_ai\\.input\\.messages|gen_ai\\.output\\.messages|gen_ai\\.system_instructions` +
		`|gen_ai\\.tool\\.call\\.arguments|gen_ai\\.tool\\.call\\.result|input\\.value|output\\.value)$$"`

	t.Run("content off deletes content attributes and events", func(t *testing.T) {
		t.Parallel()
		cfg, _ := render(t, models.AIContentPolicy{MaskingRules: models.DefaultAIMaskingRules()})

		assert.Equal(t, []string{"memory_limiter", "filter/genai_content", "transform/genai_content", "batch"},
			cfg.Service.Pipelines["traces"].Processors)
		assert.Equal(t, []string{"memory_limiter", "batch"}, cfg.Service.Pipelines["metrics"].Processors)
		require.NotNil(t, cfg.Processors.Filter)
		assert.Equal(t, []string{`IsMatch(name, "^gen_ai\\.")`}, cfg.Processors.Filter.Traces.SpanEvent)
		require.NotNil(t, cfg.Processors.Transform)
		assert.Equal(t, []statementGroup{{Context: "span", Statements: []string{"delete_matching_keys(attributes, " + keys + ")"}}},
			cfg.Processors.Transform.TraceStatements)

		assert.Equal(t, []string{"memory_limiter", "transform", "filter/genai_logs", "transform/genai_logs", "batch"},
			cfg.Service.Pipelines["logs"].Processors)
		require.NotNil(t, cfg.Processors.FilterLogs)
		assert.Equal(t, []string{
			`IsMatch(attributes["event.name"], "^gen_ai\\.((user|system|assistant|tool)\\.message|choice)$$") or ` +
				`IsMatch(event_name, "^gen_ai\\.((user|system|assistant|tool)\\.message|choice)$$")`,
		}, cfg.Processors.FilterLogs.Logs.LogRecord, "message events are content only, so they go")
		require.NotNil(t, cfg.Processors.TransformLogs)
		assert.Equal(t, "ignore", cfg.Processors.TransformLogs.ErrorMode)
		assert.Equal(t, []statementGroup{{Context: "log", Statements: []string{
			"delete_matching_keys(attributes, " + keys + ")",
			`delete_key(attributes, "prompt") where attributes["event.name"] == "user_prompt" or event_name == "claude_code.user_prompt"`,
			`set(body, "") where IsMatch(attributes["event.name"], "^gen_ai\\.") or IsMatch(event_name, "^gen_ai\\.")`,
		}}}, cfg.Processors.TransformLogs.LogStatements, "other GenAI events, such as token usage, stay without their content")
	})

	t.Run("content on masks content with the enabled rules", func(t *testing.T) {
		t.Parallel()
		cfg, raw := render(t, models.AIContentPolicy{StoreContent: true, MaskingRules: []models.AIMaskingRule{
			{Name: "email", Pattern: `[a-z]+@[a-z.]+`, Replacement: "<email>", Enabled: true},
			{Name: "off", Pattern: `secret`, Replacement: "x", Enabled: false},
			{Name: "quotes", Pattern: `it's "\d+"$`, Replacement: "[$1]", Enabled: true},
		}})

		assert.Equal(t, []string{"memory_limiter", "transform/genai_content", "batch"}, cfg.Service.Pipelines["traces"].Processors)
		assert.Equal(t, []string{"memory_limiter", "transform", "transform/genai_logs", "batch"}, cfg.Service.Pipelines["logs"].Processors)
		assert.Nil(t, cfg.Processors.Filter)
		assert.Nil(t, cfg.Processors.FilterLogs)
		event := `IsMatch(attributes["event.name"], "^gen_ai\\.") or IsMatch(event_name, "^gen_ai\\.")`
		cc := `attributes["event.name"] == "user_prompt" or event_name == "claude_code.user_prompt"`
		email := `"[a-z]+@[a-z.]+", "<email>")`
		quotes := `"it's \"\\d+\"$$", "[$$1]")`
		toJSON := func(target, cond string) string {
			if cond != "" {
				cond = " and (" + cond + ")"
			}
			return "set(" + target + ", String(" + target + ")) where (IsMap(" + target + ") or IsList(" + target + "))" + cond
		}
		structured := func(cond string) []string {
			res := make([]string, 0, len(genAIStructuredKeys))
			for _, k := range []string{
				"gen_ai.input.messages", "gen_ai.output.messages", "gen_ai.system_instructions", "gen_ai.tool.call.arguments",
				"gen_ai.tool.call.result", "gen_ai.prompt", "gen_ai.completion", "input.value", "output.value",
			} {
				res = append(res, toJSON(`attributes["`+k+`"]`, cond))
			}
			return res
		}
		cached := append(structured(""),
			`merge_maps(cache, attributes, "upsert")`,
			"keep_matching_keys(cache, "+keys+")",
			`replace_all_patterns(cache, "value", `+email,
			`replace_all_patterns(cache, "value", `+quotes,
			`merge_maps(attributes, cache, "upsert")`,
		)
		require.NotNil(t, cfg.Processors.TransformLogs)
		assert.Equal(t, []statementGroup{{Context: "log", Statements: append(slices.Clone(cached),
			toJSON("body", event),
			`replace_pattern(attributes["prompt"], `+email+` where `+cc,
			`replace_pattern(body, `+email+` where `+event,
			`replace_pattern(attributes["prompt"], `+quotes+` where `+cc,
			`replace_pattern(body, `+quotes+` where `+event,
		)}}, cfg.Processors.TransformLogs.LogStatements, "a structured body becomes JSON text, then the rules mask it")
		require.NotNil(t, cfg.Processors.Transform)
		spanEvent := `IsMatch(name, "^gen_ai\\.")`
		assert.Equal(t, []statementGroup{
			{Context: "span", Statements: cached},
			{Context: "spanevent", Statements: append(structured(spanEvent),
				`replace_all_patterns(attributes, "value", `+email+` where `+spanEvent,
				`replace_all_patterns(attributes, "value", `+quotes+` where `+spanEvent,
			)},
		}, cfg.Processors.Transform.TraceStatements)
		assert.NotContains(t, raw, "secret")
	})

	t.Run("content on without rules keeps content as it is", func(t *testing.T) {
		t.Parallel()
		cfg, _ := render(t, models.AIContentPolicy{StoreContent: true})

		assert.Equal(t, []string{"memory_limiter", "batch"}, cfg.Service.Pipelines["traces"].Processors)
		assert.Equal(t, []string{"memory_limiter", "transform", "batch"}, cfg.Service.Pipelines["logs"].Processors)
		assert.Nil(t, cfg.Processors.Transform)
		assert.Nil(t, cfg.Processors.TransformLogs)
	})
}

// collectorBinary is otelcol-contrib for the tests that run it, such as /usr/local/percona/pmm/tools/otelcol-contrib
// inside PMM Server; they are skipped without one.
func collectorBinary(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("PMM_TEST_OTELCOL_CONTRIB")
	if bin == "" {
		t.Skip("PMM_TEST_OTELCOL_CONTRIB is not set to an otelcol-contrib binary")
	}
	return bin
}

func TestGenAIContentConfigValidates(t *testing.T) {
	t.Parallel()
	bin := collectorBinary(t)
	for name, p := range map[string]models.AIContentPolicy{
		"off": {MaskingRules: models.DefaultAIMaskingRules()},
		"on":  {StoreContent: true, MaskingRules: models.DefaultAIMaskingRules()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config.yaml")
			raw := buildOtelCollectorConfigYAML("127.0.0.1:9000", "default", "clickhouse", 7, 7, 90, otel.ServerLogs{}, p)
			require.NoError(t, os.WriteFile(path, []byte(raw), 0o600))
			require.NoError(t, validateOtelCollectorConfigWith(bin, path))
		})
	}
}

// TestGenAIContentMasking runs the collector with the content processors and checks what it exports.
func TestGenAIContentMasking(t *testing.T) {
	t.Parallel()
	bin := collectorBinary(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "out.json")
	gc := genAIContentProcessors(models.AIContentPolicy{StoreContent: true, MaskingRules: models.DefaultAIMaskingRules()})
	port := freePort(t)
	cfg := `receivers:
  otlp:
    protocols:
      http:
        endpoint: 127.0.0.1:` + port + `
processors:
` + gc.yaml + `exporters:
  file:
    path: ` + out + `
service:
  telemetry:
    metrics:
      level: none
  pipelines:
    logs:
      receivers: [otlp]
      processors: [` + strings.Join(gc.logs, ", ") + `]
      exporters: [file]
    traces:
      receivers: [otlp]
      processors: [` + strings.Join(gc.traces, ", ") + `]
      exporters: [file]
`
	cfgPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(cfg), 0o600))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, bin, "--config="+cfgPath)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() })

	str := func(v string) string { return `{"stringValue":` + strconv.Quote(v) + `}` }
	kv := func(k, v string) string { return `{"key":"` + k + `","value":` + v + `}` }
	kvlist := func(kvs ...string) string { return `{"kvlistValue":{"values":[` + strings.Join(kvs, ",") + `]}}` }
	array := func(vs ...string) string { return `{"arrayValue":{"values":[` + strings.Join(vs, ",") + `]}}` }
	nested := kvlist(
		kv("index", `{"intValue":"0"}`),
		kv("message", kvlist(
			kv("content", str("Refund sent to bruno.ferreira16161@example.com")),
			kv("tool_calls", array(kvlist(kv("arguments", str(`{"to":"27d3b64dd23645ca@mail.pinecrest.example"}`))))),
		)),
	)
	logs := `{"resourceLogs":[{"resource":{},"scopeLogs":[{"scope":{"name":"opentelemetry.instrumentation.openai_v2"},"logRecords":[` +
		`{"timeUnixNano":"1","attributes":[` + kv("event.name", str("gen_ai.choice")) + `],"body":` + nested + `},` +
		`{"timeUnixNano":"2","eventName":"gen_ai.user.message","body":` + kvlist(kv("content", str("I am ana@shop.example"))) + `},` +
		`{"timeUnixNano":"3","attributes":[` + kv("event.name", str("app.log")) + `],"body":` + str("kept: ops@shop.example") + `}` +
		`]}]}]}`
	traces := `{"resourceSpans":[{"resource":{},"scopeSpans":[{"scope":{"name":"x"},"spans":[{"traceId":"0123456789abcdef0123456789abcdef",` +
		`"spanId":"0123456789abcdef","name":"execute_tool send_refund","kind":1,"startTimeUnixNano":"1","endTimeUnixNano":"2","attributes":[` +
		kv("gen_ai.tool.call.arguments", kvlist(kv("to", str("carl@shop.example")), kv("cc", array(str("dina@shop.example"))))) + `,` +
		kv("server.address", str("10.0.0.1")) + `,` + kv("user.email", str("kept@shop.example")) + `],"events":[{"timeUnixNano":"1",` +
		`"name":"gen_ai.user.message","attributes":[` + kv("content", str("from eve@shop.example")) + `]}]}]}]}]}`

	post := func(path, body string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+port+path, strings.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil
	}
	require.Eventually(t, func() bool { return post("/v1/logs", logs) == nil }, 30*time.Second, 200*time.Millisecond)
	require.NoError(t, post("/v1/traces", traces))

	var exported string
	require.Eventually(t, func() bool {
		b, _ := os.ReadFile(out)
		exported = string(b)
		return strings.Contains(exported, "resourceLogs") && strings.Contains(exported, "resourceSpans")
	}, 30*time.Second, 200*time.Millisecond)
	for _, raw := range []string{
		"bruno.ferreira16161@example.com", "27d3b64dd23645ca@mail.pinecrest.example", "ana@shop.example",
		"carl@shop.example", "dina@shop.example", "eve@shop.example",
	} {
		assert.NotContains(t, exported, raw, "content is masked, nested or not")
	}
	assert.Contains(t, exported, "<email>")
	assert.Contains(t, exported, "kept: ops@shop.example", "a log that is not a GenAI event is left alone")
	assert.Contains(t, exported, "kept@shop.example", "an attribute that is not content is left alone")
	assert.Contains(t, exported, "10.0.0.1")
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	require.NoError(t, l.Close())
	return port
}

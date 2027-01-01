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

package otel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

var testParams = ServerConfigParams{
	ClickHouseAddr:    "127.0.0.1:9000",
	Database:          "otel",
	Username:          "otel_writer",
	Password:          "otel_writer",
	ReceiverEndpoint:  "127.0.0.1:4318",
	TelemetryEndpoint: "127.0.0.1:4319",
	QueueDir:          "/srv/otelcol/server-queue",
	QueueBytes:        1 << 30,
	LogsRetentionDays: 7,
}

// parsedConfig returns the rendered config as a YAML parser sees it.
func parsedConfig(t *testing.T, p ServerConfigParams) map[string]any {
	t.Helper()

	b, err := ServerCollectorConfig(p)
	require.NoError(t, err)
	var res map[string]any
	require.NoError(t, yaml.Unmarshal(b, &res))
	return res
}

// lookup returns the value at the path of keys.
func lookup(t *testing.T, cfg map[string]any, path ...string) any {
	t.Helper()

	var v any = cfg
	for _, key := range path {
		m, ok := v.(map[string]any)
		require.True(t, ok, "no map above %s", key)
		require.Contains(t, m, key)
		v = m[key]
	}
	return v
}

func TestServerCollectorConfigGolden(t *testing.T) {
	t.Parallel()

	actual, err := ServerCollectorConfig(testParams)
	require.NoError(t, err)
	expected, err := os.ReadFile(filepath.Join("testdata", "server-config.golden.yaml"))
	require.NoError(t, err)
	assert.Equal(t, string(expected), string(actual))
}

func TestServerCollectorConfigEscapesSecrets(t *testing.T) {
	t.Parallel()

	p := testParams
	p.Password = `p$a'"#ss${env:HOME}`
	assert.Equal(t, `p$$a'"#ss$${env:HOME}`, lookup(t, parsedConfig(t, p), "exporters", "clickhouse", "password"))
}

func TestServerCollectorConfigMaskRules(t *testing.T) {
	t.Parallel()

	p := testParams
	assert.Empty(t, lookup(t, parsedConfig(t, p), "processors", "pmm_mask"))

	p.MaskNames = []string{"badge_no", "123"}
	p.MaskPatterns = []string{`^EMP-\d{6}$`, `${env:HOME}: "x"`}
	assert.Equal(t, map[string]any{
		"names":    []any{"badge_no", "123"},
		"patterns": []any{`^EMP-\d{6}$$`, `$${env:HOME}: "x"`},
	}, lookup(t, parsedConfig(t, p), "processors", "pmm_mask"))
}

// The collector must read each pattern that PMM accepts as it is.
func TestServerCollectorConfigMaskPatternsRoundTrip(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{
		"\nEMP-[0-9]{6}", " a\nb", "\n", " \n ", "a\n", "a\n\n", "\ta\nb", "a\r\nb", "\r", "\n  a\n b", "\n- a: b", "#a\nb", "a\u2028b", "\u0085a\nb", "\ufeffa\nb",
		"\x01\nb", "\x7f", " a ", "- a", "a: b", "a #b", `"a`, "'a", "%a", "@a", "`a", "&a", "*a|b", "!a", "|a", ">a", "{a}", "[a]", "null", "true", "1", "0x1F", "~", "=", "ż😀\na",
		strings.Repeat("a b ", 100) + "\n" + strings.Repeat(" ", 90) + "a",
	} {
		p := testParams
		p.MaskPatterns, p.Password = []string{pattern}, pattern
		cfg := parsedConfig(t, p)
		assert.Equal(t, []any{pattern}, lookup(t, cfg, "processors", "pmm_mask", "patterns"), "%q", pattern)
		assert.Equal(t, pattern, lookup(t, cfg, "exporters", "clickhouse", "password"), "%q", pattern)
	}
}

func TestServerCollectorConfigHasNoGRPC(t *testing.T) {
	t.Parallel()

	protocols := lookup(t, parsedConfig(t, testParams), "receivers", "otlp", "protocols")
	assert.Len(t, protocols, 1)
	assert.Contains(t, protocols, "http")
}

func TestServerCollectorConfigLimitsRequestSize(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 4194304, lookup(t, parsedConfig(t, testParams), "receivers", "otlp", "protocols", "http", "max_request_body_size"))
}

func TestServerCollectorConfigDelivery(t *testing.T) {
	t.Parallel()

	cfg := parsedConfig(t, testParams)
	assert.Equal(t, false, lookup(t, cfg, "exporters", "clickhouse", "async_insert"))
	assert.Equal(t, 0, lookup(t, cfg, "exporters", "clickhouse", "retry_on_failure", "max_elapsed_time"))
	assert.Equal(t, "file_storage", lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "storage"))
	assert.Equal(t, "bytes", lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "sizer"))
	assert.Equal(t, 4, lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "num_consumers"))
	assert.Equal(t, map[string]any{"sizer": "bytes", "min_size": 1048576, "max_size": 33554432, "flush_timeout": "5s"},
		lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "batch"))
	assert.Equal(t, []any{
		"memory_limiter", "resource/identity", "transform/identity", "transform/timestamp", "filter/retention",
		"pmm_mask",
	}, lookup(t, cfg, "service", "pipelines", "logs", "processors"))
}

func TestServerCollectorConfigTimestampWindow(t *testing.T) {
	t.Parallel()

	p := testParams
	p.LogsRetentionDays = 3
	cfg := parsedConfig(t, p)
	assert.Equal(t, []any{`log.time < Now() - Duration("72h")`}, lookup(t, cfg, "processors", "filter/retention", "log_conditions"))

	groups, ok := lookup(t, cfg, "processors", "transform/timestamp", "log_statements").([]any)
	require.True(t, ok)
	require.Len(t, groups, 1)
	group, ok := groups[0].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, group["statements"],
		`set(log.attributes["pmm.original_timestamp"], String(log.time_unix_nano)) where log.time > Now() + Duration("24h")`)
}

// The collector drops a record above the maximum of a batch, after it told the sender that all is well.
func TestBatchHoldsTheLargestRequest(t *testing.T) {
	t.Parallel()

	escaped, err := json.Marshal("\x1b")
	require.NoError(t, err)
	assert.Greater(t, batchMaxBytes, (len(escaped)-len(`""`))*maxRequestBodySize)
}

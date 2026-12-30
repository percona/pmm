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

// Package presettest runs the built-in log parser presets on real log lines, with the parsing library of the collector.
// It is a module of its own, so that the library does not become a dependency of PMM.
package presettest

import (
	"context"
	"encoding"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	// Registers the operators.
	_ "github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/adapter"
	"github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/entry"
	"github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/operator"
	"github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/pipeline"
	"github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"go.yaml.in/yaml/v3"
)

const (
	presetsDir = "../../../managed/services/otel/presets"
	tableFile  = "../../../utils/logoperators/testdata/3.14.0.txt"

	pathAttr = "log.file.path"
	lineAttr = "test.first_line"
)

var (
	update = flag.Bool("update", false, "write expected.json from the output; read the difference before you commit it")

	// A syslog time has no year, so the collector takes the current or the last one.
	yearless = regexp.MustCompile(`^(<\d+>)?[A-Z][a-z]{2} [ \d]\d \d{2}:`)
)

type record struct {
	// In UTC.
	Timestamp      string         `json:"timestamp,omitempty"`
	SeverityNumber int            `json:"severity_number"`
	SeverityText   string         `json:"severity_text"`
	Body           any            `json:"body"`
	Attributes     map[string]any `json:"attributes,omitempty"`
}

func TestMain(m *testing.M) {
	// A preset that depends on the time zone of the host fails its test.
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	time.Local = loc
	os.Exit(m.Run())
}

func TestPresetsParseSamples(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(presetsDir, "builtin", "*.yml"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	samples, err := os.ReadDir(filepath.Join(presetsDir, "testdata"))
	require.NoError(t, err)

	presets := make([]string, 0, len(files))
	for _, f := range files {
		presets = append(presets, strings.TrimSuffix(filepath.Base(f), ".yml"))
	}
	dirs := make([]string, 0, len(samples))
	for _, s := range samples {
		dirs = append(dirs, s.Name())
	}
	require.Equal(t, presets, dirs, "every preset needs samples")

	for _, name := range presets {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(presetsDir, "testdata", name)
			got := parse(t, readOperators(t, name), readSample(t, name))
			b, err := json.MarshalIndent(got, "", "  ")
			require.NoError(t, err)

			if name == "journald" {
				assert.NotContains(t, string(b), "_CMDLINE")
				assert.NotContains(t, string(b), "made-up-password")
			}

			expected := filepath.Join(dir, "expected.json")
			if *update {
				require.NoError(t, os.WriteFile(expected, append(b, '\n'), 0o644))
			}
			want, err := os.ReadFile(expected)
			require.NoError(t, err)
			// JSONEq would compare large numbers as floats.
			assert.Equal(t, string(want), string(b)+"\n")
		})
	}
}

// Ansible writes the header of a task before it runs the task.
func TestSlowAnsibleTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := parse(t, readOperators(t, "ansible"), newEntries("TASK [x] ***"), newEntries("fatal: [localhost]: FAILED! => {}", "...ignoring"))
		assert.Equal(t, []record{
			{SeverityNumber: 9, SeverityText: "info", Body: "TASK [x] ***\nfatal: [localhost]: FAILED! => {}\n...ignoring", Attributes: map[string]any{}},
		}, got)
	})
}

// readOperators returns the operators of a preset as pmm-managed sends them for a source with the time zone of the sample.
func readOperators(t *testing.T, name string) []any {
	t.Helper()

	b, err := os.ReadFile(filepath.Join(presetsDir, "builtin", name+".yml"))
	require.NoError(t, err)
	var preset struct {
		Operators []any `yaml:"operators"`
	}
	require.NoError(t, yaml.Unmarshal(b, &preset))

	zone, err := os.ReadFile(filepath.Join(presetsDir, "testdata", name, "time_zone"))
	if os.IsNotExist(err) {
		return preset.Operators
	}
	require.NoError(t, err)
	for _, op := range preset.Operators {
		if ts, ok := op.(map[string]any)["timestamp"].(map[string]any); ok {
			ts["location"] = strings.TrimSpace(string(zone))
		}
	}
	return preset.Operators
}

// readSample returns the records that the receiver makes of input.log: one per journal entry, or one per line. file_log
// skips empty lines and, with the preserve_leading_whitespaces that our sources set, trims only the end of a line.
func readSample(t *testing.T, name string) []*entry.Entry {
	t.Helper()

	b, err := os.ReadFile(filepath.Join(presetsDir, "testdata", name, "input.log"))
	require.NoError(t, err)
	entries := newEntries(strings.Split(string(b), "\n")...)
	if name == "journald" {
		for _, e := range entries {
			var body map[string]any
			require.NoError(t, json.Unmarshal([]byte(e.Body.(string)), &body))
			e.Body = body
		}
	}
	return entries
}

func newEntries(lines ...string) []*entry.Entry {
	entries := make([]*entry.Entry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r\n")
		if line == "" {
			continue
		}
		e := entry.New()
		e.Body = line
		e.Attributes = map[string]any{pathAttr: "/var/log/sample.log", lineAttr: line}
		entries = append(entries, e)
	}
	return entries
}

// parse runs the operators on the entries, with a minute between two batches, and fails if they log a warning or an error,
// or lose the path of the file.
func parse(t *testing.T, operators []any, batches ...[]*entry.Entry) []record {
	t.Helper()

	var cfg struct {
		Operators []operator.Config `mapstructure:"operators"`
	}
	require.NoError(t, confmap.NewFromStringMap(map[string]any{"operators": operators}).Unmarshal(&cfg))

	core, logs := observer.New(zapcore.WarnLevel)
	output := testutil.NewFakeOutput(t)
	entries := 0
	for _, batch := range batches {
		entries += len(batch)
	}
	output.Received = make(chan *entry.Entry, entries)
	p, err := pipeline.Config{Operators: cfg.Operators, DefaultOutput: output}.Build(component.TelemetrySettings{Logger: zap.New(core)})
	require.NoError(t, err)

	require.NoError(t, p.Start(testutil.NewUnscopedMockPersister()))
	for i, batch := range batches {
		if i > 0 {
			time.Sleep(time.Minute)
		}
		require.NoError(t, p.Operators()[0].ProcessBatch(context.Background(), batch))
	}
	// Stop sends what recombine holds.
	require.NoError(t, p.Stop())
	close(output.Received)

	for _, l := range logs.All() {
		assert.Fail(t, "The collector would log this.", "%s %v", l.Message, l.ContextMap())
	}

	records := make([]record, 0, entries)
	for e := range output.Received {
		r := record{SeverityNumber: int(e.Severity), SeverityText: e.SeverityText, Body: e.Body, Attributes: e.Attributes}
		line, ok := e.Attributes[lineAttr].(string)
		require.True(t, ok)
		assert.Equal(t, "/var/log/sample.log", e.Attributes[pathAttr])
		assert.Empty(t, e.Resource)
		delete(e.Attributes, lineAttr)
		delete(e.Attributes, pathAttr)

		if !e.Timestamp.IsZero() {
			r.Timestamp = e.Timestamp.UTC().Format(time.RFC3339Nano)
			if yearless.MatchString(line) {
				r.Timestamp = "YYYY" + r.Timestamp[4:]
			}
		}
		records = append(records, r)
	}
	return records
}

// A new version of the collector can add a key that holds a field or an expression. The table in utils/logoperators
// refuses it until somebody has looked at it, and this test says that there is one.
func TestOperatorTable(t *testing.T) {
	leftOut := []string{
		"csv_parser.body", "json_parser.body", "key_value_parser.body", "regex_parser.body", "syslog_parser.body",
		"csv_parser.header_attribute",
		"regex_parser.cache", "regex_parser.cache.size",
		"recombine.source_identifier", "recombine.max_log_size", "recombine.max_batch_size",
		"router.routes.attributes",
	}

	b, err := os.ReadFile(tableFile)
	require.NoError(t, err)
	table := strings.Fields(string(b))

	want := slices.Clone(leftOut)
	for _, line := range table {
		if strings.Contains(line, ".") {
			continue
		}
		builder, ok := operator.Lookup(line)
		require.True(t, ok, line)
		want = append(want, line)
		want = append(want, keys(line, reflect.TypeOf(builder()))...)
	}
	// want has the keys that are left out twice: from the list and from the collector.
	got := slices.Concat(table, leftOut, leftOut)
	assert.ElementsMatch(t, want, got)
}

func keys(prefix string, typ reflect.Type) []string {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || reflect.PointerTo(typ).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return nil
	}

	var res []string
	for f := range typ.Fields() {
		tag, ok := f.Tag.Lookup("mapstructure")
		if !ok {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if strings.Contains(options, "squash") {
			res = append(res, keys(prefix, f.Type)...)
			continue
		}
		res = append(res, prefix+"."+name)
		res = append(res, keys(prefix+"."+name, f.Type)...)
	}
	return res
}

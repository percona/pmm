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

package maskprocessor

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/processor/processortest"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/percona/pmm/build/otelcol/maskprocessor/mask"
)

const (
	marker = "Zq9vXyW7kP"
	leak   = "token=" + marker
)

// process sends logs through a processor with this config.
func process(t *testing.T, cfg *Config, ld plog.Logs) plog.Logs {
	t.Helper()

	factory := NewFactory()
	next := &consumertest.LogsSink{}
	p, err := factory.CreateLogs(t.Context(), processortest.NewNopSettings(factory.Type()), cfg, next)
	require.NoError(t, err)
	require.NoError(t, p.Start(t.Context(), componenttest.NewNopHost()))
	require.NoError(t, p.ConsumeLogs(t.Context(), ld))
	require.NoError(t, p.Shutdown(t.Context()))
	require.Len(t, next.AllLogs(), 1)
	return next.AllLogs()[0]
}

// newLogs returns logs with one record.
func newLogs() (plog.Logs, plog.LogRecord) {
	ld := plog.NewLogs()
	return ld, ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
}

func asJSON(t *testing.T, ld plog.Logs) string {
	t.Helper()

	b, err := (&plog.JSONMarshaler{}).MarshalLogs(ld)
	require.NoError(t, err)
	return string(b)
}

func TestEveryField(t *testing.T) {
	t.Parallel()

	for name, set := range map[string]func(rl plog.ResourceLogs, sl plog.ScopeLogs, lr plog.LogRecord){
		"resource attribute": func(rl plog.ResourceLogs, _ plog.ScopeLogs, _ plog.LogRecord) {
			rl.Resource().Attributes().PutStr("a", leak)
		},
		"resource schema": func(rl plog.ResourceLogs, _ plog.ScopeLogs, _ plog.LogRecord) { rl.SetSchemaUrl("https://x/?" + leak) },
		"scope name":      func(_ plog.ResourceLogs, sl plog.ScopeLogs, _ plog.LogRecord) { sl.Scope().SetName(leak) },
		"scope version":   func(_ plog.ResourceLogs, sl plog.ScopeLogs, _ plog.LogRecord) { sl.Scope().SetVersion(leak) },
		"scope attribute": func(_ plog.ResourceLogs, sl plog.ScopeLogs, _ plog.LogRecord) {
			sl.Scope().Attributes().PutStr("a", leak)
		},
		"scope schema": func(_ plog.ResourceLogs, sl plog.ScopeLogs, _ plog.LogRecord) { sl.SetSchemaUrl("https://x/?" + leak) },
		"text":         func(_ plog.ResourceLogs, _ plog.ScopeLogs, lr plog.LogRecord) { lr.Body().SetStr(leak) },
		"attribute":    func(_ plog.ResourceLogs, _ plog.ScopeLogs, lr plog.LogRecord) { lr.Attributes().PutStr("a", leak) },
		"attribute with name": func(_ plog.ResourceLogs, _ plog.ScopeLogs, lr plog.LogRecord) {
			lr.Attributes().PutStr("token", marker)
		},
		"severity":   func(_ plog.ResourceLogs, _ plog.ScopeLogs, lr plog.LogRecord) { lr.SetSeverityText(leak) },
		"event name": func(_ plog.ResourceLogs, _ plog.ScopeLogs, lr plog.LogRecord) { lr.SetEventName(leak) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ld, lr := newLogs()
			set(ld.ResourceLogs().At(0), ld.ResourceLogs().At(0).ScopeLogs().At(0), lr)
			require.Contains(t, asJSON(t, ld), marker)
			masked := asJSON(t, process(t, &Config{}, ld))
			assert.NotContains(t, masked, marker)
			assert.Contains(t, masked, mask.Mark)
		})
	}
}

// Every record, scope and resource of a request is masked, not only the first one.
func TestEveryRecord(t *testing.T) {
	t.Parallel()

	ld := plog.NewLogs()
	for range 2 {
		rl := ld.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("a", leak)
		for range 2 {
			sl := rl.ScopeLogs().AppendEmpty()
			sl.Scope().SetName(leak)
			for range 2 {
				sl.LogRecords().AppendEmpty().Body().SetStr(leak)
			}
		}
	}
	masked := asJSON(t, process(t, &Config{}, ld))
	assert.NotContains(t, masked, marker)
	assert.Equal(t, 14, strings.Count(masked, "token="+mask.Mark))
}

func TestValues(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ value, want any }{
		"text under a name": {map[string]any{"password": "x", "user": "bob"}, map[string]any{"password": mask.Mark, "user": "bob"}},
		"number":            {map[string]any{"pin_token": int64(4711), "n": int64(1)}, map[string]any{"pin_token": mask.Mark, "n": int64(1)}},
		"list":              {map[string]any{"password": []any{"x", "y"}}, map[string]any{"password": mask.Mark}},
		"map":               {map[string]any{"password": map[string]any{"new": "x"}}, map[string]any{"password": mask.Mark}},
		"deeper": {
			map[string]any{"a": []any{map[string]any{"DB_PASS": []any{"x"}, "b": 1.5}}},
			map[string]any{"a": []any{map[string]any{"DB_PASS": mask.Mark, "b": 1.5}}},
		},
		"name and value": {
			map[string]any{"env": []any{map[string]any{"name": "DB_PASSWORD", "value": "x"}}},
			map[string]any{"env": []any{map[string]any{"name": "DB_PASSWORD", "value": mask.Mark}}},
		},
		"command":            {[]any{"mysql", "--password", "x", "-h", "db"}, []any{"mysql", "--password", mask.Mark}},
		"command, attached":  {[]any{"mysql", "-px", "db"}, []any{"mysql", "-p" + mask.Mark}},
		"list of texts":      {[]any{leak, "ok", true, map[string]any{"a": leak}}, []any{"token=" + mask.Mark, "ok", true, map[string]any{"a": "token=" + mask.Mark}}},
		"JSON in a text":     {`{"password":"x","user":"bob"}`, `{"password":"[REDACTED]","user":"bob"}`},
		"binary text":        {[]byte("a " + leak), "a token=" + mask.Mark},
		"binary":             {[]byte{0xff, 0, 1}, []byte{0xff, 0, 1}},
		"binary, with text":  {[]byte("\xff " + leak), "\uFFFD token=" + mask.Mark},
		"binary in a map":    {map[string]any{"a": []byte(leak)}, map[string]any{"a": "token=" + mask.Mark}},
		"nothing":            {map[string]any{"password": "", "token": nil}, map[string]any{"password": "", "token": nil}},
		"no secret":          {map[string]any{"a": []any{int64(1), 2.5, "x", nil}, "b": false}, map[string]any{"a": []any{int64(1), 2.5, "x", nil}, "b": false}},
		"name of the admin":  {map[string]any{"Badge_No": int64(4711)}, map[string]any{"Badge_No": mask.Mark}},
		"pattern, in a text": {"used ACME-12 twice", "used " + mask.Mark + " twice"},
		"pattern, a number":  {int64(987654321), mask.Mark + "4321"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ld, lr := newLogs()
			require.NoError(t, lr.Body().FromRaw(tc.value))
			require.NoError(t, lr.Attributes().PutEmpty("a").FromRaw(tc.value))
			res := process(t, &Config{Names: []string{"badge_no"}, Patterns: []string{`ACME-\d+`, `^98765`}}, ld)
			lr = res.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
			assert.Equal(t, tc.want, lr.Body().AsRaw())
			a, _ := lr.Attributes().Get("a")
			assert.Equal(t, tc.want, a.AsRaw())
		})
	}
}

// The rules of an admin must not change the attributes that PMM finds the logs by. A value that has another form than those of
// PMM is masked as anywhere else, so a sender can't store a secret under these names.
func TestAttributesOfPMM(t *testing.T) {
	t.Parallel()

	const id, number = "4f3c1d20-8b1e-4c1a-9d3b-123456789012", "1234567"
	resource := map[string]any{
		"pmm.node_id": id, "pmm.service_id": id, "pmm.log_source_id": id, "pmm.sent_node_id": "pmm-server", "pmm.identity_verified": "true",
	}
	record := map[string]any{"log.file.record_number": number, "pmm.original_timestamp": "1798675200000000000"}
	send := func(resource, record map[string]any) (map[string]any, map[string]any) {
		ld, lr := newLogs()
		require.NoError(t, ld.ResourceLogs().At(0).Resource().Attributes().FromRaw(resource))
		require.NoError(t, lr.Attributes().FromRaw(record))
		cfg := &Config{Names: []string{"node_id", "record_number"}, Patterns: []string{`[0-9]{6}`, `true|server`}}
		rl := process(t, cfg, ld).ResourceLogs().At(0)
		return rl.Resource().Attributes().AsRaw(), rl.ScopeLogs().At(0).LogRecords().At(0).Attributes().AsRaw()
	}

	gotResource, gotRecord := send(resource, record)
	assert.Equal(t, resource, gotResource)
	assert.Equal(t, record, gotRecord)

	_, gotRecord = send(nil, map[string]any{"log.file.record_number": int64(1234567)})
	assert.Equal(t, map[string]any{"log.file.record_number": int64(1234567)}, gotRecord)

	// The names mean something only in their place.
	gotResource, gotRecord = send(record, resource)
	for _, m := range []map[string]any{gotResource, gotRecord} {
		for name, v := range m {
			assert.Contains(t, v, mask.Mark, name)
		}
	}

	for _, value := range []any{leak, "badge 123456", id + " 123456", id + "\n", "123456", int64(123456), "4111111111111111", number + "a", map[string]any{"a": "123456"}} {
		if value == "123456" || value == int64(123456) {
			// This is a good number of a record.
			gotResource, _ = send(map[string]any{"pmm.node_id": value, "pmm.service_id": value}, nil)
			gotRecord = nil
		} else {
			gotResource, gotRecord = send(map[string]any{"pmm.node_id": value, "pmm.service_id": value},
				map[string]any{"log.file.record_number": value, "pmm.original_timestamp": value})
		}
		for _, m := range []map[string]any{gotResource, gotRecord} {
			for name, v := range m {
				assert.Contains(t, fmt.Sprint(v), mask.Mark, "%s: %v", name, value)
			}
		}
	}
}

// The name of a command and its arguments can be two attributes.
func TestSplitCommands(t *testing.T) {
	t.Parallel()

	ld, lr := newLogs()
	fields := map[string]any{
		"process.executable.path": "/usr/bin/mysql", "process.command_args": []any{"-uroot", "-p" + leak, "app"},
		"run": map[string]any{"cmd": []any{"curl"}, "args": "-u bob:" + leak + " http://a", "n": int64(1)},
		"b":   []any{map[string]any{"command": "redis-cli", "params": []any{"-a", int64(12345), map[string]any{"a": "b"}}}},
	}
	require.NoError(t, lr.Attributes().FromRaw(fields))
	require.NoError(t, lr.Body().FromRaw(map[string]any{"args": []any{[]any{"a"}, "-p" + leak}, "command": []any{"mysql"}}))
	got := process(t, &Config{}, ld).ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
	assert.Equal(t, map[string]any{
		"process.executable.path": "/usr/bin/mysql", "process.command_args": []any{"-uroot", "-p" + mask.Mark},
		"run": map[string]any{"cmd": []any{"curl"}, "args": "-u " + mask.Mark, "n": int64(1)},
		"b":   []any{map[string]any{"command": "redis-cli", "params": []any{"-a", mask.Mark}}},
	}, got.Attributes().AsRaw())
	assert.Equal(t, map[string]any{"args": []any{[]any{"a"}, "-p" + mask.Mark}, "command": []any{"mysql"}}, got.Body().AsRaw())
}

// OTLP can have a name twice, which JSON of this test can't.
func TestRepeatedNames(t *testing.T) {
	t.Parallel()

	const id = "4f3c1d20-8b1e-4c1a-9d3b-123456789012"
	ld, err := (&plog.JSONUnmarshaler{}).UnmarshalLogs([]byte(`{"resourceLogs":[{"resource":{"attributes":[
		{"key":"pmm.node_id","value":{"stringValue":"` + id + `"}},
		{"key":"command","value":{"stringValue":"mysql"}},
		{"key":"args","value":{"arrayValue":{"values":[{"stringValue":"-v"},{"stringValue":"-p` + leak + `"}]}}},
		{"key":"args","value":{"arrayValue":{"values":[{"stringValue":"x"}]}}},
		{"key":"args","value":{"stringValue":"-p` + leak + `"}}
	]},"scopeLogs":[{"logRecords":[{"body":{"stringValue":"a"}}]}]}]}`))
	require.NoError(t, err)
	attributes := process(t, &Config{}, ld).ResourceLogs().At(0).Resource().Attributes()
	var got []any
	for _, v := range attributes.All() {
		got = append(got, v.AsRaw())
	}
	assert.Equal(t, []any{id, "mysql", []any{"-v", "-p" + mask.Mark}, []any{"x"}, "-p" + mask.Mark}, got)
}

func TestNesting(t *testing.T) {
	t.Parallel()

	ld, lr := newLogs()
	v := lr.Body()
	for range 10000 {
		v = v.SetEmptySlice().AppendEmpty()
	}
	v.SetStr(leak)
	masked := asJSON(t, process(t, &Config{}, ld))
	assert.NotContains(t, masked, marker)
	assert.Contains(t, masked, mask.Mark)
}

// brokenMasker panics at one text.
type brokenMasker struct{ *mask.Masker }

func (m brokenMasker) Text(s string) string {
	if strings.Contains(s, "panic") {
		panic("broken")
	}
	return m.Masker.Text(s)
}

func TestPanic(t *testing.T) {
	t.Parallel()

	m, err := mask.New(mask.Config{})
	require.NoError(t, err)
	core, logged := observer.New(zap.ErrorLevel)
	p := &maskProcessor{masker: brokenMasker{m}, logger: zap.New(core)}

	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("a", "panic "+marker)
	rl.SetSchemaUrl(marker)
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().SetName("panic " + marker)
	sl.Scope().SetVersion(marker)
	sl.Scope().Attributes().PutStr("a", marker)
	sl.SetSchemaUrl(marker)
	for _, text := range []string{"panic", "fine"} {
		lr := sl.LogRecords().AppendEmpty()
		lr.SetTimestamp(1)
		lr.Body().SetStr(text)
		lr.Attributes().PutStr("a", text+" value")
		lr.SetSeverityText(text)
		lr.SetEventName(text)
	}
	res, err := p.processLogs(t.Context(), ld)
	require.NoError(t, err)
	text := asJSON(t, res)
	assert.NotContains(t, text, marker)
	assert.NotContains(t, text, "panic")

	records := res.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords()
	require.Equal(t, 2, records.Len())
	assert.Equal(t, mask.Mark, records.At(0).Body().Str())
	assert.Equal(t, pcommon.Timestamp(1), records.At(0).Timestamp())
	assert.Equal(t, "fine", records.At(1).Body().Str())
	assert.Equal(t, 1, records.At(1).Attributes().Len())

	require.Equal(t, 3, logged.Len())
	for _, entry := range logged.All() {
		assert.Equal(t, "Failed to mask, so the content is not stored", entry.Message)
	}
}

func TestConfig(t *testing.T) {
	t.Parallel()

	factory := NewFactory()
	assert.Equal(t, component.MustNewType("pmm_mask"), factory.Type())
	assert.Equal(t, &Config{}, factory.CreateDefaultConfig())
	require.NoError(t, (&Config{Names: []string{"badge_no"}, Patterns: []string{"a+"}}).Validate())
	require.EqualError(t, (&Config{Patterns: []string{"a("}}).Validate(), "pattern 'a(': missing closing )")
	_, err := factory.CreateLogs(t.Context(), processortest.NewNopSettings(factory.Type()), &Config{Names: []string{"a"}}, consumertest.NewNop())
	require.EqualError(t, err, "name 'a': should be 2 to 64 letters, digits, '_', '-' or '.'")
}

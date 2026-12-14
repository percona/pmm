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

package checks

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/pi/check"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/pi/starlark"
)

func TestVersion(t *testing.T) {
	script := strings.TrimSpace(`
def check_context(rows, context):
    v = parse_version(rows[0].get("version"))
    print("v =", v)

    s = format_version_num(v["num"])
    print("s =", s)

    return [{
        "summary": s,
        "severity": "warning",
        "labels": {
            "major": str(v["major"]),
            "minor": str(v["minor"]),
            "patch": str(v["patch"]),
            "rest":  str(v["rest"]),
            "num":   str(v["num"]),
        }
    }]
	`)
	funcs, err := GetFuncsForVersion(1)
	require.NoError(t, err)
	env, err := starlark.NewEnv(t.Name(), script, funcs)
	require.NoError(t, err)

	input := []map[string]any{
		{"version": int64(1)},
	}
	res, err := env.Run("type", input, nil, t.Log)
	expectedErr := strings.TrimSpace(`
failed to execute function check_context: parse_version: expected string argument, got int64 (1)
Traceback (most recent call last):
  TestVersion:2:22: in check_context
  <builtin>: in parse_version
	`) + "\n"
	require.EqualError(t, err, expectedErr)
	assert.Empty(t, res)

	input = []map[string]any{
		{"version": "foo"},
	}
	res, err = env.Run("foo", input, nil, t.Log)
	expectedErr = strings.TrimSpace(`
failed to execute function check_context: parse_version: failed to parse "foo"
Traceback (most recent call last):
  TestVersion:2:22: in check_context
  <builtin>: in parse_version
	`) + "\n"
	require.Error(t, err, expectedErr)
	assert.Empty(t, res)

	input = []map[string]any{
		{"version": "5.7.20-19-log"},
	}
	res, err = env.Run("valid", input, nil, t.Log)
	require.NoError(t, err)
	expected := []check.Result{{
		Summary:  "5.7.20",
		Severity: common.Warning,
		Labels: map[string]string{
			"major": "5",
			"minor": "7",
			"patch": "20",
			"rest":  "-19-log",
			"num":   "50720",
		},
	}}
	assert.Equal(t, expected, res)
}

func TestAdditionalContext(t *testing.T) {
	t.Parallel()
	predeclaredFuncs, err := GetFuncsForVersion(1)
	require.NoError(t, err)
	contextFuncs := GetAdditionalContext()

	testCases := []struct {
		name   string
		script string
		err    string
		result []check.Result
	}{
		{
			name: "too many args",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private(1, 2))
    }]
	`),
			err: strings.TrimSpace(`
failed to execute function check_context: ip_is_private: expected 1 argument, got 2
Traceback (most recent call last):
  TestAdditionalContext/too_many_args:7:55: in check_context
  <builtin>: in ip_is_private
	`) + "\n",
			result: nil,
		},
		{
			name: "invalid arg",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("some-address"))
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: None",
			}},
		},
		{
			name: "invalid arg type",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private(1))
    }]
	`),
			err: strings.TrimSpace(`
failed to execute function check_context: ip_is_private: expected string argument, got int64 (1)
Traceback (most recent call last):
  TestAdditionalContext/invalid_arg_type:7:55: in check_context
  <builtin>: in ip_is_private
		`) + "\n",
			result: nil,
		},
		{
			name: "valid argument",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("127.0.0.1"))
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: True",
			}},
		},
		{
			name: "valid ipv6 argument",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("0:0:0:0:0:0:0:1"))
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: True",
			}},
		},
		{
			name: "public ip address",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("1.1.1.1")),
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: False",
			}},
		},
		{
			name: "private network",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("10.0.0.0/9"))
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: True",
			}},
		},
		{
			name: "public network",
			script: strings.TrimSpace(`
def check_context(rows, context):
    ip_is_private = context.get("ip_is_private", fail)

    return [{
        "summary": "IP Address Check",
		"severity": "warning",
		"description": "is_private: {}".format(ip_is_private("192.88.99.0/24"))
    }]
	`),
			err: "",
			result: []check.Result{{
				Summary:     "IP Address Check",
				Severity:    common.Warning,
				Description: "is_private: False",
			}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env, err := starlark.NewEnv(t.Name(), tc.script, predeclaredFuncs)
			require.NoError(t, err)
			res, err := env.Run(tc.name, nil, contextFuncs, t.Log)
			if res != nil {
				require.NoError(t, err)
				assert.Equal(t, tc.result, res)
			} else {
				require.Error(t, err, tc.err)
				assert.Empty(t, res)
			}
		})
	}
}

func TestIPIsPrivate(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		arg      string
		expected any
	}{
		{arg: "10.1.2.3", expected: true},
		{arg: "8.8.8.8", expected: false},
		{arg: "::1", expected: true},
		{arg: "0.0.0.0/0", expected: false},
		{arg: "10.0.0.0/8", expected: true},
		{arg: "10.0.0.0/7", expected: false},
		{arg: "172.16.0.0/11", expected: false},
		{arg: "192.168.1.0/24", expected: true},
		{arg: "203.0.113.0/24", expected: false},
		{arg: "fc00::/7", expected: true},
		{arg: "fd00::/8", expected: true},
		{arg: "::/0", expected: false},
		{arg: "%", expected: nil},
		{arg: "10.0.0.0/255.0.0.0", expected: nil},
	}

	for _, tc := range testCases {
		t.Run(tc.arg, func(t *testing.T) {
			t.Parallel()
			res, err := ipIsPrivate(tc.arg)
			require.NoError(t, err)
			assert.Equal(t, tc.expected, res)
		})
	}
}

// runDateScript runs expr in a check script with the clock fixed to 2026-11-13T01:30:00+02:00, which is 2026-11-12 in UTC.
func runDateScript(t *testing.T, expr string) (string, error) {
	t.Helper()

	fixed, err := time.Parse(time.RFC3339, "2026-11-13T01:30:00+02:00")
	require.NoError(t, err)

	script := "def check_context(rows, context):\n" +
		"    current_date = context.get(\"current_date\", fail)\n" +
		"    days_until = context.get(\"days_until\", fail)\n" +
		"    return [{\"summary\": str(" + expr + "), \"severity\": \"warning\"}]\n"

	funcs, err := GetFuncsForVersion(2)
	require.NoError(t, err)
	env, err := starlark.NewEnv(t.Name(), script, funcs)
	require.NoError(t, err)

	res, err := env.Run("date", nil, additionalContext(func() time.Time { return fixed }), t.Log)
	if err != nil {
		return "", err
	}
	require.Len(t, res, 1)

	return res[0].Summary, nil
}

func TestCurrentDate(t *testing.T) {
	t.Parallel()

	got, err := runDateScript(t, "current_date()")
	require.NoError(t, err)
	assert.Equal(t, "2026-11-12", got)

	_, err = runDateScript(t, `current_date("2026-11-12")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected 0 arguments, got 1")
}

func TestDaysUntil(t *testing.T) {
	t.Parallel()

	for date, expected := range map[string]string{
		"2026-11-12": "0",
		"2026-11-13": "1",
		"2026-11-11": "-1",
		"2027-05-14": "183",
		"2026-04-30": "-196",
	} {
		t.Run(date, func(t *testing.T) {
			t.Parallel()
			got, err := runDateScript(t, `days_until("`+date+`")`)
			require.NoError(t, err)
			assert.Equal(t, expected, got)
		})
	}

	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		_, err := runDateScript(t, `days_until("2026-13-01")`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `days_until: failed to parse '2026-13-01': parsing time "2026-13-01": month out of range`)
	})

	t.Run("not a string", func(t *testing.T) {
		t.Parallel()
		_, err := runDateScript(t, `days_until(1)`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected string argument")
	})

	t.Run("wrong arg count", func(t *testing.T) {
		t.Parallel()
		_, err := runDateScript(t, `days_until("2026-11-12", 1)`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected 1 argument, got 2")
	})
}

func TestFlattenDiagnosticData(t *testing.T) {
	t.Parallel()

	t.Run("8.0 sharded-cluster member", func(t *testing.T) {
		t.Parallel()

		res, err := flattenDiagnosticData(map[string]any{
			"start":  int64(1),
			"router": map[string]any{"serverStatus": "router", "connPoolStats": "router"},
			"common": map[string]any{"serverStatus": "common", "systemMetrics": "common"},
			"shard":  map[string]any{"serverStatus": "shard", "replSetGetStatus": "shard"},
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"start":            int64(1),
			"serverStatus":     "shard",
			"connPoolStats":    "router",
			"systemMetrics":    "common",
			"replSetGetStatus": "shard",
		}, res)
	})

	t.Run("flat document", func(t *testing.T) {
		t.Parallel()

		data := map[string]any{"serverStatus": map[string]any{"host": "rs101"}, "shard": "rs1"}
		res, err := flattenDiagnosticData(data)
		require.NoError(t, err)
		assert.Equal(t, data, res)
	})

	t.Run("not a dict", func(t *testing.T) {
		t.Parallel()

		_, err := flattenDiagnosticData("data")
		require.EqualError(t, err, "expected dict argument, got string (data)")
	})

	t.Run("wrong number of arguments", func(t *testing.T) {
		t.Parallel()

		_, err := flattenDiagnosticData()
		require.EqualError(t, err, "expected 1 argument, got 0")
	})
}

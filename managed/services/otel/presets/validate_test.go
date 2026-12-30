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

package presets

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/percona/pmm/utils/logoperators"
)

func TestBuiltInsLoad(t *testing.T) {
	presets, err := BuiltIn()
	require.NoError(t, err)

	names := make([]string, 0, len(presets))
	for _, p := range presets {
		names = append(names, p.Name)
		assert.NotEmpty(t, p.Description, p.Name)
		assert.Equal(t, "3.14.0", p.MinAgentVersion, p.Name)
		assert.Equal(t, p.Name != "journald", p.Selectable, p.Name)
	}
	assert.ElementsMatch(t, []string{
		"syslog", "json", "raw", "journald",
		"mysql_error", "syslog_mysql_systemd", "postgres",
		"nginx_access", "nginx_error", "grafana", "pmm_managed", "pmm_agent", "clickhouse_server",
		"otel_collector", "supervisord", "victoriametrics", "hclog", "ansible",
	}, names)
}

// Without send_quiet, the collector logs an error for every line that does not match. The log of the collector goes to
// pmm-agent.log too, where each such error would be the next line that does not match.
func TestBuiltInsAreQuiet(t *testing.T) {
	presets, err := BuiltIn()
	require.NoError(t, err)

	for _, p := range presets {
		var operators []map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(p.OperatorsYAML), &operators), p.Name)
		require.NotEmpty(t, operators, p.Name)
		for i, op := range operators {
			assert.Equal(t, "send_quiet", op["on_error"], "%s: operator %d", p.Name, i)
		}
	}
}

// A user can clone every built-in preset, except one that uses filter or router.
func TestBuiltInsCanBeCloned(t *testing.T) {
	presets, err := BuiltIn()
	require.NoError(t, err)

	for _, p := range presets {
		if p.Name == "nginx_error" {
			require.EqualError(t, CheckCustom(p.OperatorsYAML), "operator 0: type 'filter' is not allowed")
			continue
		}
		require.NoError(t, CheckCustom(p.OperatorsYAML), p.Name)
	}
}

func TestParsePreset(t *testing.T) {
	const valid = "name: x\ndescription: X.\nmin_agent_version: 3.14.0\nselectable: true\noperators:\n  - type: noop\n    on_error: send_quiet\n"
	p, err := parsePreset("x.yml", []byte(valid))
	require.NoError(t, err)
	assert.Equal(t, Preset{Name: "x", Description: "X.", OperatorsYAML: "- type: noop\n  on_error: send_quiet\n", MinAgentVersion: "3.14.0", Selectable: true}, p)

	for name, tc := range map[string]struct{ file, content, want string }{
		"other name":    {"y.yml", valid, "y.yml: the name is 'x'"},
		"unknown key":   {"x.yml", valid + "foo: bar\n", "x.yml: yaml: unmarshal errors:\n  line 8: field foo not found in type presets.presetFile"},
		"no agent":      {"x.yml", strings.Replace(valid, "min_agent_version: 3.14.0\n", "", 1), "x.yml: invalid min_agent_version ''"},
		"bad operators": {"x.yml", strings.Replace(valid, "noop", "file_output", 1), "x.yml: operator 0: type 'file_output' is not allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parsePreset(tc.file, []byte(tc.content))
			require.EqualError(t, err, tc.want)
		})
	}
}

// stubCollector is a collector that runs a shell script. The script finds its configuration in $config.
func stubCollector(t *testing.T, script string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "otelcol")
	script = "#!/bin/sh\n[ \"$1\" = validate ] || exit 3\nconfig=${2#--config=}\n" + script
	require.NoError(t, os.WriteFile(path, []byte(script), 0o700))
	return path
}

func TestValidatorEscapesDollar(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "config")
	t.Setenv("PMM_TEST_SECRET", "s3cret")
	collector := stubCollector(t, "cp -p \"$config\" "+saved+"\necho \"$PMM_TEST_SECRET$config\" > "+saved+".run\n")

	operators := "- type: add\n  field: body.x\n  value: ${file:/etc/hostname}\n" +
		"- type: regex_parser\n  regex: '^(?P<a>.*)$'\n" +
		"- type: severity_parser\n  parse_from: body.a\n  mapping: {error: ['$x'], '$y': 1}\n"
	require.NoError(t, NewValidator(collector).Validate(context.Background(), operators))

	b, err := os.ReadFile(saved)
	require.NoError(t, err)
	config := string(b)
	assert.Contains(t, config, "$${file:/etc/hostname}")
	assert.NotContains(t, strings.ReplaceAll(config, "$$", ""), "$")

	var parsed struct {
		Receivers map[string]struct {
			Operators []map[string]any `yaml:"operators"`
		} `yaml:"receivers"`
	}
	require.NoError(t, yaml.Unmarshal(b, &parsed))
	require.Len(t, parsed.Receivers["file_log"].Operators, 3)
	assert.Equal(t, "^(?P<a>.*)$$", parsed.Receivers["file_log"].Operators[1]["regex"])

	info, err := os.Stat(saved)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	b, err = os.ReadFile(saved + ".run")
	require.NoError(t, err)
	path := strings.TrimSpace(string(b))
	assert.True(t, filepath.IsAbs(path), "the collector sees the environment of pmm-managed: %s", path)
	assert.NoFileExists(t, path)
}

func TestValidatorErrors(t *testing.T) {
	t.Run("message of the collector", func(t *testing.T) {
		collector := stubCollector(t, "echo 'some output'\necho 'Error: line 1' >&2\necho 'line 2' >&2\nexit 1\n")
		require.EqualError(t, NewValidator(collector).Validate(context.Background(), "- type: noop\n"),
			"the collector refuses the operators: line 1\nline 2")
	})

	t.Run("no collector", func(t *testing.T) {
		err := NewValidator("/nonexistent/otelcol").Validate(context.Background(), "- type: noop\n")
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.NotContains(t, err.Error(), "refuses")
	})

	t.Run("killed collector", func(t *testing.T) {
		require.EqualError(t, NewValidator(stubCollector(t, "kill -9 $$\n")).Validate(context.Background(), "- type: noop\n"),
			"failed to run the collector: signal: killed")
	})

	t.Run("timeout", func(t *testing.T) {
		v := &validator{path: stubCollector(t, "exec sleep 60\n"), timeout: 100 * time.Millisecond}
		start := time.Now()
		require.ErrorIs(t, v.Validate(context.Background(), "- type: noop\n"), context.DeadlineExceeded)
		assert.Less(t, time.Since(start), 30*time.Second)
	})

	t.Run("not YAML", func(t *testing.T) {
		require.ErrorContains(t, NewValidator("/nonexistent/otelcol").Validate(context.Background(), "- [x"), "not valid YAML")
		require.EqualError(t, NewValidator("/nonexistent/otelcol").Validate(context.Background(), ""), "no operators")
	})
}

// contractCollector returns the real collector. The workflow otelcol.yml builds it, and
// fails if one of these tests is skipped.
func contractCollector(t *testing.T) string {
	t.Helper()

	path := os.Getenv("PMM_OTEL_CONTRACT_BINARY")
	if path == "" {
		t.Skip("PMM_OTEL_CONTRACT_BINARY is not set.")
	}
	_, err := exec.LookPath(path)
	require.NoError(t, err)
	return path
}

func TestContractValidator(t *testing.T) {
	v := NewValidator(contractCollector(t))

	for name, operators := range map[string]string{
		"valid":            "- type: regex_parser\n  regex: '^(?P<a>.*)$'\n",
		"provider is text": "- type: add\n  field: body.x\n  value: ${file:/etc/hostname}\n",
		"template is text": "- type: add\n  field: body.x\n  value: '{{ .server_auth_b64 }}'\n",
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, v.Validate(context.Background(), operators))
		})
	}

	for name, tc := range map[string]struct{ operators, want string }{
		"regex":      {"- type: regex_parser\n  regex: '(?P<x'\n", "invalid named capture: `(?P<x`"},
		"type":       {"- type: no_such_operator\n", "unsupported type 'no_such_operator'"},
		"layout":     {"- type: time_parser\n  parse_from: attributes.t\n  layout: '%Q9'\n", "invalid strptime layout"},
		"expression": {"- type: noop\n  if: 'body matches ('\n", "failed to compile expression 'body matches ('"},
	} {
		t.Run(name, func(t *testing.T) {
			err := v.Validate(context.Background(), tc.operators)
			require.ErrorContains(t, err, "the collector refuses the operators: ")
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestContractBuiltIns(t *testing.T) {
	v := NewValidator(contractCollector(t))
	presets, err := BuiltIn()
	require.NoError(t, err)

	for _, p := range presets {
		t.Run(p.Name, func(t *testing.T) {
			require.NoError(t, logoperators.Check(p.OperatorsYAML, logoperators.Node))
			require.NoError(t, v.Validate(context.Background(), p.OperatorsYAML))
		})
	}
}

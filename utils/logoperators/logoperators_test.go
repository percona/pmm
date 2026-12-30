// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package logoperators

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// releaseInWork names the testdata file that must equal the operator table. After a release, copy the file under the
// name of the next one and leave the released file as it is: older agents check presets with that table.
const releaseInWork = "3.14.0"

func TestCheckRejects(t *testing.T) {
	const severities = ": use trace, debug, info, warn, error or fatal, or one of them with a number from 2 to 4"
	const yamlFeatures = "anchors, aliases, merge keys and tags are not allowed"
	for name, tc := range map[string]struct{ yaml, want string }{
		"unknown op":        {"- type: router\n", "operator 0: type 'router' is not allowed"},
		"file":              {"- type: file\n  path: /tmp/x\n", "operator 0: type 'file' is not allowed"},
		"file output":       {"- type: file_output\n  path: /tmp/x\n", "operator 0: type 'file_output' is not allowed"},
		"stdout output":     {"- type: stdout\n", "operator 0: type 'stdout' is not allowed"},
		"container":         {"- type: container\n", "operator 0: type 'container' is not allowed"},
		"copy":              {"- type: copy\n  from: body\n  to: attributes.x\n", "operator 0: type 'copy' is not allowed"},
		"retain":            {"- type: retain\n  fields: [attributes.x]\n", "operator 0: type 'retain' is not allowed"},
		"second op":         {"- type: noop\n  on_error: send_quiet\n- type: stdout\n", "operator 1: type 'stdout' is not allowed"},
		"unknown key":       {"- type: add\n  field: body.x\n  value: y\n  write_to: z\n", "operator 0: key 'write_to' is not allowed for type 'add'"},
		"key in other case": {"- type: move\n  from: body.x\n  To: body.y\n", "operator 0: key 'To' is not allowed for type 'move'"},
		"key with a path":   {"- type: noop\n  'timestamp::parse_from': resource.x\n", "operator 0: key 'timestamp::parse_from' is not allowed for type 'noop'"},
		"unknown nested key": {
			"- type: json_parser\n  timestamp:\n    parse_from: body.x\n    foo: bar\n",
			"operator 0: key 'timestamp.foo' is not allowed for type 'json_parser'",
		},
		"source_identifier": {
			"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  source_identifier: attributes.x\n",
			"operator 0: key 'source_identifier' is not allowed for type 'recombine'",
		},
		"max_log_size": {
			"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  max_log_size: 1GiB\n",
			"operator 0: key 'max_log_size' is not allowed for type 'recombine'",
		},
		"max_batch_size": {
			"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  max_batch_size: 0\n",
			"operator 0: key 'max_batch_size' is not allowed for type 'recombine'",
		},

		"cache of a parser": {
			"- type: regex_parser\n  regex: '(?P<x>.*)'\n  cache: {size: 65535}\n",
			"operator 0: key 'cache' is not allowed for type 'regex_parser'",
		},
		"body of a parser": {
			"- type: json_parser\n  body: attributes.x\n",
			"operator 0: key 'body' is not allowed for type 'json_parser'",
		},

		"expr add":           {"- type: add\n  field: body.x\n  value: EXPR(body.y)\n", "operator 0: 'EXPR(' is not allowed in 'EXPR(body.y)'"},
		"expr in a list":     {"- type: add\n  field: body.x\n  value: [a, {b: EXPR(body.y)}]\n", "operator 0: 'EXPR(' is not allowed in 'EXPR(body.y)'"},
		"expr in a map key":  {"- type: add\n  field: body.x\n  value: {EXPR(body.y): a}\n", "operator 0: 'EXPR(' is not allowed in 'EXPR(body.y)'"},
		"env in expr":        {"- type: recombine\n  combine_field: body\n  is_first_entry: env(\"HOME\") == \"\"\n", "operator 0: 'env(' is not allowed in 'env(\"HOME\") == \"\"'"},
		"env with space":     {"- type: recombine\n  combine_field: body\n  is_first_entry: env (\"HOME\") == \"\"\n", "operator 0: 'env (' is not allowed in 'env (\"HOME\") == \"\"'"},
		"os_env_func":        {"- type: recombine\n  combine_field: body\n  is_last_entry: os_env_func(\"HOME\") == \"\"\n", "operator 0: 'os_env_func' is not allowed in 'os_env_func(\"HOME\") == \"\"'"},
		"env expansion":      {"- type: add\n  field: body.x\n  value: ${env:PMM_AGENT_SERVER_PASSWORD}\n", "operator 0: '${' is not allowed in '${env:PMM_AGENT_SERVER_PASSWORD}'"},
		"expansion in a key": {"- type: severity_parser\n  parse_from: body.x\n  mapping: {'${/etc/hostname}': x}\n", "operator 0: '${' is not allowed in '${/etc/hostname}'"},
		"expansion in regex": {"- type: regex_parser\n  regex: '${file:/etc/hostname}'\n", "operator 0: '${' is not allowed in '${file:/etc/hostname}'"},
		"expression list":    {"- type: noop\n  if: ['true']\n", "operator 0: key 'if' must be text"},

		"to resource":          {"- type: move\n  from: body.x\n  to: resource.x\n", "operator 0: field 'resource.x' must be under body or attributes"},
		"to $resource":         {"- type: move\n  from: body.x\n  to: $resource.x\n", "operator 0: field '$resource.x' must be under body or attributes"},
		"to $$resource":        {"- type: move\n  from: body.x\n  to: $$resource.x\n", "operator 0: field '$$resource.x' must be under body or attributes"},
		"to $body":             {"- type: move\n  from: body.x\n  to: $body.x\n", "operator 0: field '$body.x' must be under body or attributes"},
		"from resource":        {"- type: move\n  from: resource[\"pmm.node_id\"]\n  to: attributes.x\n", "operator 0: field 'resource[\"pmm.node_id\"]' must be under body or attributes"},
		"resource in quotes":   {"- type: remove\n  field: \"resource['x']\"\n", "operator 0: field 'resource['x']' must be under body or attributes"},
		"resource in brackets": {"- type: remove\n  field: \"['resource']['x']\"\n", "operator 0: field '['resource']['x']' must be under body or attributes"},
		"all of resource":      {"- type: remove\n  field: resource\n", "operator 0: field 'resource' must be under body or attributes"},
		"parse_to resource":    {"- type: json_parser\n  parse_to: resource\n", "operator 0: field 'resource' must be under body or attributes"},
		"all attributes":       {"- type: remove\n  field: attributes\n", "operator 0: field 'attributes' must name a key"},
		"all, in brackets":     {"- type: remove\n  field: \"['attributes']\"\n", "operator 0: field '['attributes']' must name a key"},
		"empty field":          {"- type: remove\n  field: ''\n", "operator 0: field '' must be under body or attributes"},
		"unclosed field":       {"- type: remove\n  field: attributes['x\n", "operator 0: field 'attributes['x' is not valid"},
		"field list":           {"- type: remove\n  field: [attributes.x]\n", "operator 0: key 'field' must be text"},
		"nested field":         {"- type: regex_parser\n  regex: '(?P<t>.*)'\n  timestamp:\n    parse_from: resource.t\n    layout: '%Y'\n", "operator 0: field 'resource.t' must be under body or attributes"},
		"deeper nested field":  {"- type: json_parser\n  trace:\n    span_id:\n      parse_from: resource.t\n", "operator 0: field 'resource.t' must be under body or attributes"},
		"block is text":        {"- type: json_parser\n  timestamp: x\n", "operator 0: key 'timestamp' must be a map"},
		"remove file key":      {"- type: remove\n  field: attributes[\"log.file.path_resolved\"]\n", "operator 0: field 'attributes[\"log.file.path_resolved\"]' is set by pmm-agent"},
		"add file key":         {"- type: add\n  field: attributes[\"log.file.path\"]\n  value: x\n", "operator 0: field 'attributes[\"log.file.path\"]' is set by pmm-agent"},
		"file key, quotes":     {"- type: remove\n  field: \"attributes['log.file.path']\"\n", "operator 0: field 'attributes['log.file.path']' is set by pmm-agent"},
		"file key, brackets":   {"- type: remove\n  field: \"['attributes']['log.file.path']\"\n", "operator 0: field '['attributes']['log.file.path']' is set by pmm-agent"},
		"file key, dots":       {"- type: remove\n  field: attributes.log.file.path\n", "operator 0: field 'attributes.log.file.path' is set by pmm-agent"},
		"file key, mixed":      {"- type: remove\n  field: attributes.log[\"file.path\"]\n", "operator 0: field 'attributes.log[\"file.path\"]' is set by pmm-agent"},

		"file key in a header":   {"- type: csv_parser\n  on_error: send_quiet\n  header: 'log.file.path|b'\n  delimiter: '|'\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"header is a list":       {"- type: csv_parser\n  header: [a, b]\n", "operator 0: key 'header' must be text"},
		"header_attribute":       {"- type: csv_parser\n  header_attribute: h\n", "operator 0: key 'header_attribute' is not allowed for type 'csv_parser'"},
		"file key in a value":    {"- type: add\n  field: attributes.x\n  value: {log.file.path: y}\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key deep in there": {"- type: add\n  field: attributes.x\n  value: [{a: {log.file.name: y}}]\n", "operator 0: 'log.file.' is not allowed in 'log.file.name'"},
		"file key after ::":      {"- type: add\n  field: attributes.x\n  value: {'y::log.file.path': z}\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key after : and :": {"- type: add\n  field: attributes.x\n  value: {'y:': {':log.file.path': z}}\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},

		"file key in a nested field":  {"- type: add\n  field: attributes.x['log.file.path']\n  value: y\n- type: flatten\n  field: attributes.x\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key in a nested move":   {"- type: move\n  from: body\n  to: attributes.x[\"log.file.name\"]\n- type: flatten\n  field: attributes.x\n", "operator 0: 'log.file.' is not allowed in 'log.file.name'"},
		"file key deeper in a field":  {"- type: json_parser\n  parse_to: attributes.x.y['log.file.path'].z\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key in body":            {"- type: move\n  from: body.a\n  to: body['log.file.path']\n- type: move\n  from: body\n  to: attributes.x\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key in a nested body":   {"- type: add\n  field: body.x['log.file.path']\n  value: y\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key in the last column": {"- type: csv_parser\n  on_error: send_quiet\n  header: 'b,log.file.path'\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key, header_delimiter":  {"- type: csv_parser\n  on_error: send_quiet\n  header: bxlog.file.path\n  header_delimiter: x\n  delimiter: ';'\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key, null delimiters":   {"- type: csv_parser\n  on_error: send_quiet\n  header: 'b,log.file.path'\n  header_delimiter: null\n  delimiter: ~\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},
		"file key, empty delimiter":   {"- type: csv_parser\n  on_error: send_quiet\n  header: 'b;log.file.path'\n  header_delimiter: ''\n  delimiter: ';'\n", "operator 0: 'log.file.' is not allowed in 'log.file.path'"},

		"huge range":                   {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: [{min: 0, max: 2000000000}]}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"huge range, no list":          {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: 0, max: 1000}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"huge range, reversed":         {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: 1000, max: 0}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"negative range":               {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: -1, max: 1}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"range without max":            {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: 1}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"range with another key":       {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: 1, x: 2}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"range of text":                {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: {min: a, max: b}}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"list in a list":               {"- type: severity_parser\n  parse_from: body.x\n  mapping: {info: [[{min: 0, max: 2000000000}]]}\n", "operator 0: key 'mapping' must have text, numbers or ranges within 0 to 999"},
		"huge range in a parser":       {"- type: json_parser\n  severity:\n    parse_from: body.x\n    mapping: {info: [{min: 0, max: 2000000000}]}\n", "operator 0: key 'severity.mapping' must have text, numbers or ranges within 0 to 999"},
		"huge range after ::":          {"- type: severity_parser\n  parse_from: body.x\n  mapping: {'info::min': 0, 'info::max': 2000000000}\n", "operator 0: 'info::min' in 'mapping' is no severity" + severities},
		"unknown severity":             {"- type: severity_parser\n  parse_from: body.x\n  mapping: {warning: [WARN, W]}\n", "operator 0: 'warning' in 'mapping' is no severity" + severities},
		"severity with 5":              {"- type: severity_parser\n  parse_from: body.x\n  mapping: {error5: E}\n", "operator 0: 'error5' in 'mapping' is no severity" + severities},
		"unknown severity in a parser": {"- type: json_parser\n  severity:\n    parse_from: body.x\n    mapping: {critical: CRIT}\n", "operator 0: 'critical' in 'severity.mapping' is no severity" + severities},
		"unknown preset":               {"- type: severity_parser\n  parse_from: body.x\n  preset: nonsense\n", "operator 0: key 'preset' must be none, otel or default"},
		"unknown preset in a parser":   {"- type: json_parser\n  severity:\n    parse_from: body.x\n    preset: [none]\n", "operator 0: key 'severity.preset' must be none, otel or default"},
		"no on_error":                  {"- type: regex_parser\n  regex: '(?P<x>a)'\n", "operator 0: key 'on_error' is missing for type 'regex_parser'"},
		"on_error send":                {"- type: noop\n  on_error: send\n", "operator 0: key 'on_error' must be send_quiet or drop_quiet"},
		"on_error drop":                {"- type: noop\n  on_error: drop\n", "operator 0: key 'on_error' must be send_quiet or drop_quiet"},
		"on_error is a list":           {"- type: noop\n  on_error: [send_quiet]\n", "operator 0: key 'on_error' must be send_quiet or drop_quiet"},
		"add nothing":                  {"- type: add\n  field: body.x\n  on_error: send_quiet\n", "operator 0: key 'value' is missing for type 'add'"},
		"add null":                     {"- type: add\n  field: body.x\n  value: null\n", "operator 0: key 'value' must not be null"},
		"add an empty value":           {"- type: add\n  field: body.x\n  value:\n", "operator 0: key 'value' must not be null"},
		"mapping is a list":            {"- type: severity_parser\n  parse_from: body.x\n  mapping: [a]\n", "operator 0: key 'mapping' must be a map"},
		"flush without a unit":         {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: 3\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"flush in text without a unit": {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: '3'\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"flush of 4ns":                 {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: 4ns\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"flush of 0":                   {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: 0s\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"negative flush":               {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: -5s\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"flush is null":                {"- type: recombine\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: null\n", "operator 0: key 'force_flush_period' must be a duration with a unit, 100ms or more"},
		"huge max_octets":              {"- type: syslog_parser\n  protocol: rfc5424\n  enable_octet_counting: true\n  max_octets: 100000000000\n", "operator 0: key 'max_octets' must be a number from 0 to 65536"},
		"max_octets over the limit":    {"- type: syslog_parser\n  protocol: rfc5424\n  max_octets: 65537\n", "operator 0: key 'max_octets' must be a number from 0 to 65536"},
		"negative max_octets":          {"- type: syslog_parser\n  protocol: rfc5424\n  max_octets: -1\n", "operator 0: key 'max_octets' must be a number from 0 to 65536"},
		"max_octets in text":           {"- type: syslog_parser\n  protocol: rfc5424\n  max_octets: '100000000000'\n", "operator 0: key 'max_octets' must be a number from 0 to 65536"},
		"max_octets is a list":         {"- type: syslog_parser\n  protocol: rfc5424\n  max_octets: [1]\n", "operator 0: key 'max_octets' must be a number from 0 to 65536"},
		"scope name of nothing":        {"- type: scope_name_parser\n  on_error: send_quiet\n", "operator 0: key 'parse_from' is missing for type 'scope_name_parser'"},
		"scope name of null":           {"- type: scope_name_parser\n  parse_from: null\n", "operator 0: field 'null' must be under body or attributes"},
		"scope name in a parser":       {"- type: json_parser\n  scope_name: {}\n", "operator 0: key 'scope_name.parse_from' is missing for type 'json_parser'"},
		"scope name is null":           {"- type: json_parser\n  scope_name:\n", "operator 0: key 'scope_name' must be a map"},
		"add to nothing":               {"- type: add\n  value: x\n", "operator 0: key 'field' is missing for type 'add'"},
		"map in a map":                 {"- type: add\n  field: attributes.x\n  value: {a: {b: 1}}\n", "operator 0: key 'value' must not have a map in a map"},
		"map in a map with ::":         {"- type: add\n  field: attributes.x\n  value: {'a::b': 1}\n", "operator 0: key 'value' must not have a map in a map"},
		"two outputs":                  {"- type: noop\n  output: [a, b]\n", "operator 0: key 'output' must name one operator"},
		"one output twice":             {"- type: noop\n  output: a,a\n", "operator 0: key 'output' must name one operator"},

		"anchor":           {"- type: add\n  field: body.x\n  value: &a y\n", yamlFeatures},
		"alias":            {"- &a\n  type: noop\n- *a\n", yamlFeatures},
		"merge key":        {"- type: noop\n  <<: {id: x}\n", yamlFeatures},
		"tag":              {"- type: !!str file\n", yamlFeatures},
		"custom tag":       {"- type: add\n  field: body.x\n  value: !foo y\n", yamlFeatures},
		"duplicate key":    {"- type: noop\n  id: a\n  id: b\n", "operator 0: key 'id' is set twice"},
		"duplicate type":   {"- type: noop\n  type: stdout\n", "operator 0: key 'type' is set twice"},
		"nested duplicate": {"- type: add\n  field: body.x\n  value: {a: 1, a: 2}\n", "operator 0: key 'a' is set twice"},
		"two documents":    {"- type: noop\n---\n- type: stdout\n", "only one YAML document is allowed"},

		"empty":       {"", "no operators"},
		"empty list":  {"[]\n", "no operators"},
		"null":        {"null\n", "no operators"},
		"not a list":  {"type: noop\n", "the operators must be a YAML list"},
		"not a map":   {"- noop\n", "operator 0: must be a map with a 'type'"},
		"no type":     {"- id: x\n", "operator 0: must be a map with a 'type'"},
		"type a list": {"- type: [noop]\n", "operator 0: must be a map with a 'type'"},
	} {
		t.Run(name, func(t *testing.T) {
			require.EqualError(t, Check(tc.yaml, Custom), tc.want)
		})
	}

	t.Run("invalid YAML", func(t *testing.T) {
		require.ErrorContains(t, Check("- type: [unclosed", Custom), "the operators are not valid YAML: ")
	})
}

// Each of these expressions reads an environment variable in the collector 0.167.0, except where a comment says that it
// does not compile there.
func TestCheckRejectsEnvironment(t *testing.T) {
	for _, expr := range []string{
		`env("HOME")=="V"`,
		`env ("HOME")=="V"`,
		"env\u00a0(\"HOME\")==\"V\"",
		"env\v(\"HOME\")==\"V\"",
		"env\u2003(\"HOME\")==\"V\"",
		"env\u0085(\"HOME\")==\"V\"",
		`env/*x*/("HOME")=="V"`,
		"env//x\n(\"HOME\")==\"V\"",
		// Does not compile.
		"env#x\n(\"HOME\")==\"V\"",
		`"HOME"|env()=="V"`,
		`("HOME" | env())=="V"`,
		// Does not compile.
		`(env)("HOME")=="V"`,
		`let f=os_env_func; f("HOME")=="V"`,
		`$env.os_env_func("HOME")=="V"`,
		`$env?.os_env_func("HOME")=="V"`,
		`let m=$env; let f=m["os_env"+"_func"]; f("HOME")=="V"`,
		`let f=$env["\x6fs_env_func"]; f("HOME")=="V"`,
		`any(["os_env_func"], let f=$env[#]; f("HOME")=="V")`,
		`{"a":os_env_func}.a("HOME")=="V"`,
	} {
		t.Run(expr, func(t *testing.T) {
			// strconv.Quote writes a YAML double-quoted string, except for \v and the like that both know.
			for _, operators := range []string{
				"- type: noop\n  if: " + strconv.Quote(expr) + "\n",
				"- type: filter\n  expr: " + strconv.Quote(expr) + "\n",
				"- type: router\n  routes:\n    - expr: " + strconv.Quote(expr) + "\n      output: x\n",
			} {
				require.ErrorContains(t, Check(operators, Node), "operator 0: '")
				require.ErrorContains(t, Check(operators, Node), "' is not allowed in '")
			}
		})
	}
}

func TestCheckNodeLevel(t *testing.T) {
	filter := "- type: filter\n  on_error: send_quiet\n  expr: 'body matches \"^GET \"'\n"
	require.NoError(t, Check(filter, Node))
	require.EqualError(t, Check(filter, Custom), "operator 0: type 'filter' is not allowed")
	require.EqualError(t, Check("- type: filter\n  on_error: send_quiet\n  expr: 'env(\"HOME\") != \"\"'\n", Node), "operator 0: 'env(' is not allowed in 'env(\"HOME\") != \"\"'")
	require.EqualError(t, Check("- type: filter\n  on_error: send_quiet\n  expr: 'os_env_func (\"HOME\") != \"\"'\n", Node),
		"operator 0: 'os_env_func' is not allowed in 'os_env_func (\"HOME\") != \"\"'")
	require.NoError(t, Check("- type: filter\n  on_error: send_quiet\n  expr: 'body contains \"getenv(\"'\n", Node))
	require.EqualError(t, Check("- type: file\n  path: /tmp/x\n", Node), "operator 0: type 'file' is not allowed")

	require.NoError(t, Check("- type: router\n  routes:\n    - expr: 'body == \"\"'\n      output: [a, b]\n  default: c\n", Node))
	require.EqualError(t, Check("- type: router\n  routes:\n    - expr: 'true'\n      output: a\n      attributes: {log.file.path: x}\n", Node),
		"operator 0: key 'routes.attributes' is not allowed for type 'router'")
	require.EqualError(t, Check("- type: router\n  routes: {expr: 'true'}\n", Node), "operator 0: key 'routes' must be a list")
	require.EqualError(t, Check("- type: router\n  routes: [x]\n", Node), "operator 0: key 'routes' must be a list of maps")
}

func TestCheckAcceptsLiteralBraces(t *testing.T) {
	require.NoError(t, Check("- type: add\n  on_error: send_quiet\n  field: body.x\n  value: '{{ .server_auth_b64 }}'\n", Custom))
}

func TestCheckAccepts(t *testing.T) {
	for name, operators := range map[string]string{
		"parse_to attributes": "- type: json_parser\n  on_error: send_quiet\n  parse_to: attributes\n",
		"parse_to body":       "- type: json_parser\n  on_error: send_quiet\n  parse_to: body\n",
		"drop_field":          "- type: json_parser\n  on_error: send_quiet\n  parse_from: body.x\n  drop_field: true\n",
		"text with getenv(":   "- type: noop\n  on_error: send_quiet\n  if: 'body contains \"getenv(\"'\n",
		"attribute env":       "- type: noop\n  on_error: send_quiet\n  if: 'attributes.env == \"prod\"'\n",
		"env as a key":        "- type: noop\n  on_error: send_quiet\n  if: 'attributes[\"env\"] in [\"a\"]'\n",
		"env( in a regex":     "- type: regex_parser\n  on_error: send_quiet\n  regex: '^/opt/env/(?P<x>.*)$'\n",
		"field in brackets":   "- type: remove\n  on_error: send_quiet\n  field: \"['attributes']['a.b']\"\n",
		"attribute log":       "- type: remove\n  on_error: send_quiet\n  field: attributes.log\n",
		"attribute log.files": "- type: remove\n  on_error: send_quiet\n  field: attributes[\"log.files\"]\n",
		"nested blocks": "- type: regex_parser\n  on_error: send_quiet\n  id: x\n  if: 'body != nil'\n  regex: '(?P<t>.*)'\n" +
			"  timestamp: {parse_from: attributes.t, layout_type: gotime, layout: '2006', location: Europe/Prague, drop_field: true}\n" +
			"  severity: {parse_from: attributes.s, preset: none, overwrite_text: true, mapping: {error: [a, 5xx, {min: 1, max: 2}]}}\n",
		"mapping":             "- type: severity_parser\n  on_error: send_quiet\n  parse_from: body.x\n  mapping: {info: [{min: 0, max: 999}, 2xx, 7, a], error: 5xx}\n",
		"severities":          "- type: severity_parser\n  on_error: send_quiet\n  parse_from: body.x\n  preset: default\n  mapping: {trace: a, debug2: b, INFO3: c, warn4: d, fatal: e}\n",
		"empty text":          "- type: add\n  on_error: send_quiet\n  field: body.x\n  value: ''\n",
		"shortest flush":      "- type: recombine\n  on_error: send_quiet\n  combine_field: body\n  is_first_entry: 'true'\n  force_flush_period: 100ms\n",
		"one output":          "- type: noop\n  on_error: send_quiet\n  output: x\n- type: noop\n  on_error: send_quiet\n  id: x\n",
		"csv header":          "- type: csv_parser\n  on_error: send_quiet\n  header: a,log.level\n",
		"file key as a value": "- type: add\n  on_error: send_quiet\n  field: attributes.x\n  value: {a: log.file.path}\n",
		"column dialog.file":  "- type: csv_parser\n  on_error: send_quiet\n  header: 'dialog.file.name,b'\n",
		"key catalog.file":    "- type: add\n  on_error: send_quiet\n  field: attributes.x\n  value: {catalog.file.id: 1}\n",
		"value with lists":    "- type: add\n  on_error: send_quiet\n  field: attributes.x\n  value: {a: [1, {b: 2}], c: []}\n",
		"scope name":          "- type: scope_name_parser\n  on_error: send_quiet\n  parse_from: body.x\n- type: json_parser\n  on_error: send_quiet\n  scope_name: {parse_from: attributes.x}\n",
		"largest max_octets":  "- type: syslog_parser\n  on_error: send_quiet\n  protocol: rfc5424\n  enable_octet_counting: true\n  max_octets: 65536\n",
		"field dialog.file":   "- type: remove\n  on_error: send_quiet\n  field: attributes.x['dialog.file.name']\n",
		"recombine":           "- type: recombine\n  on_error: send_quiet\n  combine_field: body\n  is_first_entry: 'body matches \"^x\"'\n  force_flush_period: 5s\n",
		"JSON":                `[{"type":"noop","on_error":"drop_quiet"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, Check(operators, Custom))
			require.NoError(t, Check(operators, Node))
		})
	}
}

func TestEscapeDollars(t *testing.T) {
	assert.Equal(t, "a$$b $${file:/etc/hostname} $$$$", EscapeDollars("a$b ${file:/etc/hostname} $$"))
}

// The table of a released version never changes: an older pmm-agent checks the presets with it (D99 of the OTEL spec).
func TestTableOfRelease(t *testing.T) {
	b, err := os.ReadFile("testdata/" + releaseInWork + ".txt")
	require.NoError(t, err)

	table := make([]string, 0, len(operatorTypes))
	for typ, op := range operatorTypes {
		table = append(table, typ)
		table = append(table, keyPaths(typ, op.keys)...)
	}
	slices.Sort(table)
	assert.Equal(t, strings.Fields(string(b)), table)
}

func keyPaths(prefix string, keys map[string]key) []string {
	res := make([]string, 0, len(keys))
	for name, k := range keys {
		res = append(res, prefix+"."+name)
		res = append(res, keyPaths(prefix+"."+name, k.keys)...)
	}
	return res
}

// pmm-managed offers a built-in preset to every agent from its min_agent_version on, so the table of that version must
// know its operators.
func TestBuiltInPresetsMatchTheirRelease(t *testing.T) {
	files, err := filepath.Glob("../../managed/services/otel/presets/builtin/*.yml")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			b, err := os.ReadFile(file)
			require.NoError(t, err)
			var preset struct {
				MinAgentVersion string           `yaml:"min_agent_version"`
				Operators       []map[string]any `yaml:"operators"`
			}
			require.NoError(t, yaml.Unmarshal(b, &preset))

			b, err = os.ReadFile("testdata/" + preset.MinAgentVersion + ".txt")
			require.NoError(t, err)
			table := strings.Fields(string(b))
			for _, op := range preset.Operators {
				typ, _ := op["type"].(string)
				assert.Contains(t, table, typ)
				assert.Subset(t, table, usedKeys(typ, op, operatorTypes[typ].keys))
			}
		})
	}
}

func usedKeys(prefix string, m map[string]any, known map[string]key) []string {
	res := make([]string, 0, len(m))
	for name, value := range m {
		path := prefix + "." + name
		res = append(res, path)
		if known[name].kind == block {
			nested, _ := value.(map[string]any)
			res = append(res, usedKeys(path, nested, known[name].keys)...)
		}
	}
	return res
}

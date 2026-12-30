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

import "maps"

type kind int

const (
	// Any value.
	plain kind = iota
	// Any value but null and a map in a map. No key in it may name a file attribute.
	data
	// Text.
	text
	// The id of one operator.
	oneID
	// A duration.
	duration
	// The size of the longest message.
	octets
	// What to do with a record that an operator can't process. The collector logs an error for each one, except with the
	// quiet values. Its log is collected too, so each error could be the next record that fails.
	quiet
	// The values that stand for a severity without a mapping. The collector takes an unknown name for the default.
	severityPreset
	// The values that stand for each severity.
	severityMapping
	// A field of the record, such as attributes.x.
	field
	// A field, or all attributes.
	rootField
	// A bare expression.
	expression
	// A map with keys of its own.
	block
	// A list of such maps.
	blockList
)

type key struct {
	kind kind
	// The collector doesn't notice that the key is missing, and panics, logs an error or does nothing at each record.
	required bool
	// Of a block or blockList.
	keys map[string]key
}

type operatorType struct {
	// Only built-in presets may use it.
	nodeOnly bool
	keys     map[string]key
}

// operatorTypes lists the operator types a preset may use and the keys of each, from the Config structs of
// github.com/open-telemetry/opentelemetry-collector-contrib/pkg/stanza 0.167.0. The collector ignores a key it doesn't
// know, so a key that isn't here is refused: it could mean something to a newer collector.
//
// Left out on purpose:
//   - container writes resource attributes, file_output and stdout write outside of the record;
//   - retain deletes all other attributes, log.file.path too, without naming them;
//   - copy and the body key of a parser don't copy a map in the record: two fields then share it. A few more operators
//     can put such a map into itself, which overflows the stack, or double the record again and again;
//   - source_identifier, max_log_size and max_batch_size of recombine: pmm-agent sets the limits, and the default
//     identifier keeps the lines of each file apart;
//   - attributes of a router's route could set log.file.path;
//   - cache of regex_parser keeps up to 65535 whole records in memory;
//   - header_attribute of csv_parser takes the names of attributes from the record.
var operatorTypes = map[string]operatorType{
	"regex_parser": {keys: parser(map[string]key{"regex": {}})},
	"json_parser":  {keys: parser(map[string]key{"parse_ints": {}})},
	"csv_parser": {keys: parser(map[string]key{
		"header": {kind: text}, "header_delimiter": {}, "delimiter": {}, "lazy_quotes": {}, "ignore_quotes": {},
	})},
	"key_value_parser": {keys: parser(map[string]key{"delimiter": {}, "pair_delimiter": {}})},
	"syslog_parser": {keys: parser(map[string]key{
		"protocol": {}, "location": {}, "enable_octet_counting": {}, "allow_skip_pri_header": {}, "allow_rfc3339_timestamp": {},
		"allow_second_fractions": {}, "non_transparent_framing_trailer": {}, "max_octets": {kind: octets},
	})},

	"time_parser":       {keys: transformer(timestampKeys)},
	"severity_parser":   {keys: transformer(severityKeys)},
	"trace_parser":      {keys: transformer(traceKeys)},
	"scope_name_parser": {keys: transformer(scopeNameKeys)},

	"move":    {keys: transformer(map[string]key{"from": {kind: field}, "to": {kind: field}})},
	"remove":  {keys: transformer(map[string]key{"field": {kind: field}})},
	"flatten": {keys: transformer(map[string]key{"field": {kind: field}})},
	"add":     {keys: transformer(map[string]key{"field": {kind: field, required: true}, "value": {kind: data, required: true}})},
	"noop":    {keys: transformer(nil)},
	"recombine": {keys: transformer(map[string]key{
		"is_first_entry": {kind: expression}, "is_last_entry": {kind: expression}, "combine_field": {kind: field}, "combine_with": {},
		"overwrite_with": {}, "force_flush_period": {kind: duration}, "max_unmatched_batch_size": {}, "max_sources": {},
	})},

	"filter": {nodeOnly: true, keys: transformer(map[string]key{"expr": {kind: expression}, "drop_ratio": {}})},
	"router": {nodeOnly: true, keys: map[string]key{
		"id": {}, "type": {}, "default": {},
		"routes": {kind: blockList, keys: map[string]key{"expr": {kind: expression}, "output": {}}},
	}},
}

var (
	parseFromKeys = map[string]key{"parse_from": {kind: field}}
	scopeNameKeys = map[string]key{"parse_from": {kind: field, required: true}}
	timestampKeys = map[string]key{
		"parse_from": {kind: field}, "layout": {}, "layout_type": {}, "location": {}, "time_zone_locations": {}, "drop_field": {},
	}
	severityKeys = map[string]key{
		"parse_from": {kind: field}, "preset": {kind: severityPreset}, "mapping": {kind: severityMapping}, "overwrite_text": {}, "drop_field": {},
	}
	traceKeys = map[string]key{
		"trace_id":    {kind: block, keys: parseFromKeys},
		"span_id":     {kind: block, keys: parseFromKeys},
		"trace_flags": {kind: block, keys: parseFromKeys},
	}
)

// transformer adds the keys that every operator but router has.
func transformer(keys map[string]key) map[string]key {
	res := map[string]key{"id": {}, "type": {}, "output": {kind: oneID}, "on_error": {kind: quiet, required: true}, "if": {kind: expression}}
	maps.Copy(res, keys)
	return res
}

// parser adds the keys that every operator that splits a field into several has.
func parser(keys map[string]key) map[string]key {
	res := transformer(map[string]key{
		"parse_from": {kind: field},
		"parse_to":   {kind: rootField},
		"drop_field": {},
		"timestamp":  {kind: block, keys: timestampKeys},
		"severity":   {kind: block, keys: severityKeys},
		"trace":      {kind: block, keys: traceKeys},
		"scope_name": {kind: block, keys: scopeNameKeys},
	})
	maps.Copy(res, keys)
	return res
}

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

// Package logoperators has the rules for the operators of a log parser preset. An operator is one step that the
// OpenTelemetry Collector's file_log and journald receivers run on a log record. pmm-managed checks a preset with these
// rules before it stores or sends one, and pmm-agent checks again what it receives, so that no preset can read the
// environment, write a file or name an attribute that says which file a record comes from. The rules can't stop a parser
// that finds such a name in the data it reads, so pmm-agent must keep the file path where a preset can't change it.
package logoperators

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Level says whose operators are checked.
type Level int

const (
	// Custom is for a preset that a user writes.
	Custom Level = iota
	// Node is for what pmm-agent accepts from the server. It also has the types that only built-in presets use.
	Node
)

// filePrefix starts the names of the attributes that file_log sets, such as log.file.path.
const filePrefix = "log.file."

const (
	// The highest number in a range of a severity mapping is enough for HTTP statuses.
	maxRange = 999
	// The shortest time after which recombine sends what it holds.
	minDuration = 100 * time.Millisecond
	// The syslog parser makes a buffer of this size. Its default is 8192.
	maxOctets = 65536
)

var errYAMLFeature = errors.New("anchors, aliases, merge keys and tags are not allowed")

// envRE finds the ways to read the environment in an expression: a call of env, with spaces or a comment before the
// bracket too, and the function behind it, by its name or through $env, the map of everything an expression can use.
// It can refuse a harmless text in an expression, such as body contains "env (".
var envRE = regexp.MustCompile(`os_env_func|\$env|\benv[^\w"'.]*[(/#]`)

// severityRE has the names that the collector knows. It reads them in any case, and gives severity 0 to the values of a name
// that it doesn't know.
var severityRE = regexp.MustCompile(`^(?i:trace|debug|info|warn|error|fatal)[234]?$`)

// Check returns an error if the operators, a YAML list, break a rule at this level. The error names the operator, counted
// from 0, and the value. Check does not know whether the collector accepts the operators: a regular expression, for
// example, can still be wrong.
func Check(operatorsYAML string, level Level) error {
	operators, err := parse(operatorsYAML)
	if err != nil {
		return err
	}
	for i, op := range operators {
		err := checkOperator(op, level)
		if err != nil {
			return fmt.Errorf("operator %d: %w", i, err)
		}
	}
	return nil
}

// EscapeDollars makes the collector read s as plain text: it replaces ${...} in its configuration, and reads $$ as $.
func EscapeDollars(s string) string {
	return strings.ReplaceAll(s, "$", "$$")
}

func parse(operatorsYAML string) ([]*yaml.Node, error) {
	decoder := yaml.NewDecoder(strings.NewReader(operatorsYAML))
	var doc yaml.Node
	err := decoder.Decode(&doc)
	if errors.Is(err, io.EOF) {
		return nil, errors.New("no operators")
	}
	if err != nil {
		return nil, fmt.Errorf("the operators are not valid YAML: %w", err)
	}
	err = decoder.Decode(new(yaml.Node))
	if !errors.Is(err, io.EOF) {
		return nil, errors.New("only one YAML document is allowed")
	}
	if usesYAMLFeature(&doc) {
		return nil, errYAMLFeature
	}

	root := doc.Content[0]
	if root.Tag == "!!null" || root.Kind == yaml.SequenceNode && len(root.Content) == 0 {
		return nil, errors.New("no operators")
	}
	if root.Kind != yaml.SequenceNode {
		return nil, errors.New("the operators must be a YAML list")
	}
	return root.Content, nil
}

// usesYAMLFeature finds what could make two YAML readers see two different documents.
func usesYAMLFeature(n *yaml.Node) bool {
	return n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 || n.Tag == "!!merge" ||
		slices.ContainsFunc(n.Content, usesYAMLFeature)
}

func checkOperator(op *yaml.Node, level Level) error {
	typ := ""
	if op.Kind == yaml.MappingNode {
		for i := 0; i < len(op.Content); i += 2 {
			if op.Content[i].Value == "type" && op.Content[i+1].Kind == yaml.ScalarNode {
				typ = op.Content[i+1].Value
				break
			}
		}
	}
	if typ == "" {
		return errors.New("must be a map with a 'type'")
	}

	allowed, ok := operatorTypes[typ]
	if !ok || allowed.nodeOnly && level != Node {
		return fmt.Errorf("type '%s' is not allowed", typ)
	}
	err := checkStrings(op)
	if err != nil {
		return err
	}
	err = checkKeys(op, typ, "", allowed.keys)
	if err != nil {
		return err
	}
	if typ == "csv_parser" {
		return checkHeader(op)
	}
	return nil
}

// checkStrings checks every string of an operator, the keys of its maps too.
func checkStrings(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		for _, s := range []string{"EXPR(", "${"} {
			if strings.Contains(n.Value, s) {
				return fmt.Errorf("'%s' is not allowed in '%s'", s, n.Value)
			}
		}
	}

	seen := make(map[string]struct{})
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && child.Kind == yaml.ScalarNode {
			if _, ok := seen[child.Value]; ok {
				return fmt.Errorf("key '%s' is set twice", child.Value)
			}
			seen[child.Value] = struct{}{}
		}
		err := checkStrings(child)
		if err != nil {
			return err
		}
	}
	return nil
}

func checkKeys(m *yaml.Node, typ, prefix string, allowed map[string]key) error {
	seen := make(map[string]struct{})
	for i := 0; i < len(m.Content); i += 2 {
		path := prefix + m.Content[i].Value
		k, ok := allowed[m.Content[i].Value]
		if !ok {
			return fmt.Errorf("key '%s' is not allowed for type '%s'", path, typ)
		}
		seen[m.Content[i].Value] = struct{}{}
		err := checkValue(m.Content[i+1], typ, path, k)
		if err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(allowed)) {
		if _, ok := seen[name]; !ok && allowed[name].required {
			return fmt.Errorf("key '%s' is missing for type '%s'", prefix+name, typ)
		}
	}
	return nil
}

func checkValue(value *yaml.Node, typ, path string, k key) error {
	switch k.kind {
	case plain:
		return nil

	case text, field, rootField, expression:
		if value.Kind != yaml.ScalarNode {
			return fmt.Errorf("key '%s' must be text", path)
		}
		if k.kind == text {
			return nil
		}
		if k.kind != expression {
			return checkField(value.Value, k.kind == rootField)
		}
		if match := envRE.FindString(value.Value); match != "" {
			return fmt.Errorf("'%s' is not allowed in '%s'", match, value.Value)
		}
		return nil

	case oneID:
		// Each further operator gets a copy of the record, so a few operators could make millions of one line. The collector
		// splits text at commas.
		if value.Kind != yaml.ScalarNode || strings.Contains(value.Value, ",") {
			return fmt.Errorf("key '%s' must name one operator", path)
		}
		return nil

	case duration:
		// The collector reads a number without a unit as nanoseconds, and panics below 5 of them.
		d, err := time.ParseDuration(value.Value)
		if err != nil || d < minDuration {
			return fmt.Errorf("key '%s' must be a duration with a unit, %s or more", path, minDuration)
		}
		return nil

	case octets:
		var n int
		err := value.Decode(&n)
		if err != nil || n < 0 || n > maxOctets {
			return fmt.Errorf("key '%s' must be a number from 0 to %d", path, maxOctets)
		}
		return nil

	case quiet:
		return checkOneOf(value, path, "send_quiet", "drop_quiet")

	case severityPreset:
		return checkOneOf(value, path, "none", "otel", "default")

	case severityMapping:
		return checkMapping(value, path)

	case data:
		return checkData(value, path)

	case block:
		if value.Kind != yaml.MappingNode {
			return fmt.Errorf("key '%s' must be a map", path)
		}
		return checkKeys(value, typ, path+".", k.keys)

	case blockList:
		if value.Kind != yaml.SequenceNode {
			return fmt.Errorf("key '%s' must be a list", path)
		}
		for _, item := range value.Content {
			if item.Kind != yaml.MappingNode {
				return fmt.Errorf("key '%s' must be a list of maps", path)
			}
			err := checkKeys(item, typ, path+".", k.keys)
			if err != nil {
				return err
			}
		}
		return nil

	default:
		return fmt.Errorf("key '%s' has an unknown kind", path)
	}
}

func checkOneOf(value *yaml.Node, path string, allowed ...string) error {
	if !slices.Contains(allowed, value.Value) {
		last := len(allowed) - 1
		return fmt.Errorf("key '%s' must be %s or %s", path, strings.Join(allowed[:last], ", "), allowed[last])
	}
	return nil
}

// checkMapping checks the names of a severity mapping, and its ranges, because the collector writes out every number of a
// range. It makes a range of info::min and info::max too, but these are no names.
func checkMapping(mapping *yaml.Node, path string) error {
	if mapping.Kind != yaml.MappingNode {
		return fmt.Errorf("key '%s' must be a map", path)
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		severity, value := mapping.Content[i].Value, mapping.Content[i+1]
		if !severityRE.MatchString(severity) {
			return fmt.Errorf("'%s' in '%s' is no severity: use trace, debug, info, warn, error or fatal, or one of them with a number from 2 to 4",
				severity, path)
		}
		items := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			items = value.Content
		}
		for _, item := range items {
			if item.Kind != yaml.ScalarNode && !isSmallRange(item) {
				return fmt.Errorf("key '%s' must have text, numbers or ranges within 0 to %d", path, maxRange)
			}
		}
	}
	return nil
}

func isSmallRange(n *yaml.Node) bool {
	var limits map[string]int
	err := n.Decode(&limits)
	if err != nil || len(limits) != 2 {
		return false
	}
	for _, name := range []string{"min", "max"} {
		limit, ok := limits[name]
		if !ok || limit < 0 || limit > maxRange {
			return false
		}
	}
	return true
}

func checkData(value *yaml.Node, path string) error {
	if value.Tag == "!!null" {
		return fmt.Errorf("key '%s' must not be null", path)
	}
	err := checkMapKeys(value)
	if err == nil && hasNestedMap(value) {
		return fmt.Errorf("key '%s' must not have a map in a map", path)
	}
	return err
}

// checkMapKeys checks the keys of all maps in a value, because flatten makes attributes of them. The collector joins the
// keys of nested maps with :: and splits the result there, so a name can also start after a colon.
func checkMapKeys(n *yaml.Node) error {
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			err := checkNames(strings.Split(child.Value, ":"))
			if err != nil {
				return err
			}
		}
		err := checkMapKeys(child)
		if err != nil {
			return err
		}
	}
	return nil
}

// hasNestedMap finds a map in a map, also one that the collector makes of a key with ::. All records would share the inner
// one, so a value that an operator writes there would appear in other records too.
func hasNestedMap(n *yaml.Node) bool {
	if n.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i < len(n.Content); i += 2 {
		if strings.Contains(n.Content[i].Value, "::") || n.Content[i+1].Kind == yaml.MappingNode {
			return true
		}
	}
	return false
}

// checkNames checks the keys of a field, because flatten and move can turn each of them into an attribute.
func checkNames(names []string) error {
	for _, name := range names {
		err := checkName(name)
		if err != nil {
			return err
		}
	}
	return nil
}

// checkHeader checks the columns of a csv_parser, which become attributes. It splits the header as the collector does.
func checkHeader(op *yaml.Node) error {
	header, fieldDelimiter, headerDelimiter := "", ",", ""
	for i := 0; i < len(op.Content); i += 2 {
		value := op.Content[i+1]
		if value.Tag == "!!null" || value.Value == "" {
			continue
		}
		switch op.Content[i].Value {
		case "header":
			header = value.Value
		case "delimiter":
			fieldDelimiter = value.Value
		case "header_delimiter":
			headerDelimiter = value.Value
		}
	}
	return checkNames(strings.Split(header, cmp.Or(headerDelimiter, fieldDelimiter)))
}

func checkName(s string) error {
	if strings.HasPrefix(s, filePrefix) {
		return fmt.Errorf("'%s' is not allowed in '%s'", filePrefix, s)
	}
	return nil
}

func checkField(s string, rootAllowed bool) error {
	parts, err := splitField(s)
	if err != nil {
		return fmt.Errorf("field '%s' is not valid", s)
	}
	switch parts[0] {
	case "body":
		return checkNames(parts[1:])
	case "attributes":
		if len(parts) == 1 {
			if rootAllowed {
				return nil
			}
			return fmt.Errorf("field '%s' must name a key", s)
		}
		// file_log writes log.file.path and the like as one key. A path of several keys can't reach that one, but reads the
		// same to a user.
		if strings.HasPrefix(strings.Join(parts[1:], ".")+".", filePrefix) {
			return fmt.Errorf("field '%s' is set by pmm-agent", s)
		}
		return checkNames(parts[1:])
	default:
		return fmt.Errorf("field '%s' must be under body or attributes", s)
	}
}

var errField = errors.New("invalid field")

// splitField splits a field such as attributes.a['b.c'] into its keys, as the collector does (fromJSONDot in
// pkg/stanza/entry/field.go). It always returns at least one key.
func splitField(s string) ([]string, error) {
	var parts []string
	for rest, first := s, true; first || rest != ""; first = false {
		if strings.HasPrefix(rest, "[") {
			if len(rest) < 2 || rest[1] != '\'' && rest[1] != '"' {
				return nil, errField
			}
			name, after, ok := strings.Cut(rest[2:], rest[1:2]+"]")
			if !ok || strings.Contains(name, rest[1:2]) {
				return nil, errField
			}
			parts = append(parts, name)
			if after != "" && after[0] != '.' && after[0] != '[' {
				return nil, errField
			}
			rest = after
			continue
		}

		if !first {
			// Skip the dot.
			rest = rest[1:]
		}
		end := strings.IndexAny(rest, ".[")
		if end < 0 {
			end = len(rest)
		}
		parts = append(parts, rest[:end])
		rest = rest[end:]
	}
	return parts, nil
}

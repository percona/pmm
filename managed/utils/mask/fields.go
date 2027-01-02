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

package mask

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// maxDepth is how deep maps and lists are read. A value below is masked as a whole.
const maxDepth = 32

// IsSecretName returns true if the whole value of a field with this name is a secret.
func (m *Masker) IsSecretName(name string) bool {
	low := lower(name)
	return slices.ContainsFunc(m.fields, func(r rule) bool { return has(low, r.words) && r.re.MatchString(name) })
}

// SecretFields returns which fields of a map have a secret as their value. Texts are the values that are a text.
// It also finds the value in {"name": "DB_PASSWORD", "value": "x"}.
func (m *Masker) SecretFields(names, texts []string) []bool {
	var named bool
	for i, n := range names {
		switch lower(n) {
		case "name", "key", "variable_name", "k":
			named = named || m.IsSecretName(texts[i])
		}
	}
	res := make([]bool, len(names))
	for i, n := range names {
		low := lower(n)
		res[i] = m.IsSecretName(n) || named && (low == "v" || strings.Contains(low, "value"))
	}
	return res
}

var (
	// A name without them, such as command_line and commandLine, is read by the next ones.
	fieldSigns = strings.NewReplacer("_", "", "-", "")
	// Fields that can have the name of a command, and those with its arguments.
	commandField  = regexp.MustCompile(`(?i:command|cmd|entrypoint|exe|exec|executable|program|binary|comm|path|name|file)$`)
	argumentField = regexp.MustCompile(argumentName + `$`)
)

// Arguments returns the new words of the fields with the arguments of a command, such as "args", when they have a secret that
// shows only with the command in another field: {"command": ["mysql"], "args": ["-px"]}. The function returns the words of a
// field: one for a text, and none for a value that is neither a text nor a list.
func (m *Masker) Arguments(names []string, words func(i int) []string) map[int][]string {
	// An object that isn't a command can have any number of these names, and the commands are read again with each field of
	// arguments. The arguments are hidden when there are too many pairs, or when long commands are read more than a few times.
	const maxPairs, maxTimes, maxRead = 200, 4, 2000

	var commands, arguments []int
	// How long the commands are, how many fields of arguments have a text, and what they have of the commands themselves.
	var length, filled, own int
	texts := make([]string, len(names))
	for i, name := range names {
		name = fieldSigns.Replace(name)
		isCommand, isArgument := commandField.MatchString(name), argumentField.MatchString(name)
		if isCommand || isArgument {
			texts[i] = strings.Join(words(i), " ")
		}
		if isCommand {
			commands = append(commands, i)
			length += len(texts[i])
		}
		if isArgument {
			arguments = append(arguments, i)
			if texts[i] != "" {
				filled++
			}
			if isCommand {
				own += len(texts[i])
			}
		}
	}
	hide := len(commands)*len(arguments) > maxPairs || filled*length-own > max(maxTimes*length, maxRead)

	res := make(map[int][]string)
	for _, i := range arguments {
		if texts[i] == "" {
			continue
		}
		if hide {
			res[i] = []string{Mark}
			continue
		}
		var command strings.Builder
		for _, c := range commands {
			if c != i {
				command.WriteString(texts[c] + " ")
			}
		}
		end := m.argumentStart(command.String(), texts[i])
		if end < len(texts[i]) {
			res[i] = cut(words(i), end)
		}
	}
	return res
}

// argumentStart returns where the secret starts that the arguments of a command have because of it, or their length.
func (m *Masker) argumentStart(command, arguments string) int {
	l := m.line(command + arguments)
	marked := max(l.markedStart()-len(command), 0)
	if marked >= m.line(arguments).markedStart() {
		// The arguments show this secret without the command.
		marked = len(arguments)
	}
	option := l.optionStart() - len(command)
	if option < 0 {
		// The secret of an option ends with the text that has it, but the arguments can have one too.
		option = len(arguments)
		for _, c := range l.commands {
			if c.name.MatchString(command) {
				option = min(option, c.secretStart(arguments))
			}
		}
	}
	return min(marked, option)
}

// cut masks the items from a place in their text on, in which a blank stands between two items.
func cut(items []string, at int) []string {
	for i, item := range items {
		if at <= len(item) && (at < len(item) || i+1 == len(items)) {
			return append(slices.Clone(items[:i]), item[:at]+Mark)
		}
		// The blank between two items belongs to the next one.
		at = max(at-len(item)-1, 0)
	}
	return items
}

// List returns the items of a list without secrets, with an empty text for each map and list in it.
// The result is shorter when a secret is an item of its own, as in ["--password", "x", "-v"]: its last item is the mask then.
func (m *Masker) List(items []string) []string {
	return m.list(items, 0)
}

func (m *Masker) list(items []string, depth int) []string {
	named := len(items)
	for i, item := range items {
		if i+1 < len(items) && !strings.ContainsAny(item, " =:") && m.IsSecretName(item) {
			named = i + 1
			break
		}
	}
	res := make([]string, named, len(items))
	// An item with a secret of its own and a JSON text aren't a part of a command.
	text, other := make([]string, named), make([]string, named)
	for i := range named {
		res[i] = m.text(items[i], depth)
		text[i], other[i] = res[i], res[i]
		isJSON := jsonStart(res[i]) < len(res[i])
		if isJSON {
			text[i] = strings.Repeat("\x00", len(res[i]))
		}
		if isJSON || strings.Contains(res[i], Mark) {
			other[i] = strings.Repeat("\x00", len(res[i]))
		}
	}

	if named > 1 {
		command := m.line(strings.Join(text, " "))
		end := min(m.line(strings.Join(other, " ")).markedStart(), command.optionStart())
		if end < len(command.s) {
			return cut(res, end)
		}
	}
	if named < len(items) {
		res = append(res, Mark)
	}
	return res
}

// jsonText replaces values in a valid JSON text and leaves the rest of it as it is.
type jsonText struct {
	m *Masker
	s string
	// out has s with its new values up to done.
	out  strings.Builder
	done int
}

func (m *Masker) json(s string, depth int) string {
	j := &jsonText{m: m, s: s}
	start := j.next(0)
	j.value(span{start, j.end(start)}, depth)
	return j.out.String() + s[j.done:]
}

func (j *jsonText) replace(v span, text string) {
	j.out.WriteString(j.s[j.done:v.start])
	j.out.WriteString(quote(text))
	j.done = v.end
}

func (j *jsonText) value(v span, depth int) {
	switch c := j.s[v.start]; {
	case (c == '{' || c == '[') && depth >= maxDepth:
		j.replace(v, Mark)
	case c == '{':
		j.object(v, depth+1)
	case c == '[':
		j.array(v, nil, depth+1)
	default:
		text := j.text(v)
		masked := j.m.text(text, depth+1)
		if masked != text {
			j.replace(v, masked)
		}
	}
}

func (j *jsonText) object(v span, depth int) {
	var names, texts []string
	var values []span
	for i := j.next(v.start + 1); j.s[i] != '}'; {
		n := span{i, j.end(i)}
		names = append(names, j.text(n))
		// Behind the colon.
		i = j.next(j.next(n.end) + 1)
		value := span{i, j.end(i)}
		values = append(values, value)
		var text string
		if j.s[i] == '"' {
			text = j.text(value)
		}
		texts = append(texts, text)
		i = j.next(value.end)
		if j.s[i] == ',' {
			i = j.next(i + 1)
		}
	}
	arguments := j.m.Arguments(names, func(i int) []string { return j.words(values[i]) })
	for i, secret := range j.m.SecretFields(names, texts) {
		switch raw := j.s[values[i].start:values[i].end]; {
		case !secret && arguments[i] != nil:
			j.arguments(values[i], arguments[i], depth)
		case !secret:
			j.value(values[i], depth)
		case raw != "null" && raw != `""` && raw != quote(Mark):
			j.replace(values[i], Mark)
		}
	}
}

// words returns the words of a command in a value: one for a text, and none for a value that is neither a text nor a list.
func (j *jsonText) words(v span) []string {
	switch j.s[v.start] {
	case '"':
		return []string{j.text(v)}
	case '[':
		_, texts := j.items(v)
		return texts
	default:
		return nil
	}
}

// arguments masks a value whose new words are known.
func (j *jsonText) arguments(v span, words []string, depth int) {
	switch {
	case j.s[v.start] == '"':
		j.replace(v, j.m.text(words[0], depth+1))
	case depth >= maxDepth:
		j.replace(v, Mark)
	default:
		j.array(v, words, depth+1)
	}
}

// items returns the values of a list and their texts, an empty one for an object or a list.
func (j *jsonText) items(v span) ([]span, []string) {
	var values []span
	var texts []string
	for i := j.next(v.start + 1); j.s[i] != ']'; {
		value := span{i, j.end(i)}
		values = append(values, value)
		var text string
		if j.s[i] != '{' && j.s[i] != '[' {
			text = j.text(value)
		}
		texts = append(texts, text)
		i = j.next(value.end)
		if j.s[i] == ',' {
			i = j.next(i + 1)
		}
	}
	return values, texts
}

// array masks a list. Its new words are nil when it isn't the arguments of a command in another field.
func (j *jsonText) array(v span, words []string, depth int) {
	values, texts := j.items(v)
	if words == nil {
		words = texts
	}
	masked := j.m.list(words, depth)
	for i, text := range masked {
		value := values[i]
		if i+1 == len(masked) {
			value.end = values[len(values)-1].end
		}
		switch {
		case text != texts[i]:
			j.replace(value, text)
		case value != values[i]:
			// The mask of the sender, with items behind it.
			j.replace(value, Mark)
		case j.s[value.start] == '{' || j.s[value.start] == '[':
			j.value(value, depth)
		}
	}
}

// next returns the position of the next character that isn't a blank.
func (j *jsonText) next(i int) int {
	for i < len(j.s) && (j.s[i] == ' ' || j.s[i] == '\t' || j.s[i] == '\r' || j.s[i] == '\n') {
		i++
	}
	return i
}

// end returns the end of the value or name that starts at i.
func (j *jsonText) end(i int) int {
	switch j.s[i] {
	case '"':
		for i++; j.s[i] != '"'; i++ {
			if j.s[i] == '\\' {
				i++
			}
		}
		return i + 1
	case '{', '[':
		var open int
		for ; ; i++ {
			switch j.s[i] {
			case '"':
				i = j.end(i) - 1
			case '{', '[':
				open++
			case '}', ']':
				open--
				if open == 0 {
					return i + 1
				}
			}
		}
	default:
		for i < len(j.s) && !strings.ContainsRune(" \t\r\n,]}", rune(j.s[i])) {
			i++
		}
		return i
	}
}

// text returns a text without its quotes and escapes, and any other value as it is.
func (j *jsonText) text(v span) string {
	raw := j.s[v.start:v.end]
	if raw[0] != '"' {
		return raw
	}
	if !strings.Contains(raw, `\`) {
		return raw[1 : len(raw)-1]
	}
	var res string
	err := json.Unmarshal([]byte(raw), &res)
	if err != nil {
		return raw
	}
	return res
}

func quote(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(s)
	if err != nil {
		return `"` + Mark + `"`
	}
	return strings.TrimSuffix(b.String(), "\n")
}

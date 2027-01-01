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
	for _, n := range m.names {
		for i := 0; ; i++ {
			j := strings.Index(low[i:], n.word)
			if j < 0 {
				break
			}
			i += j
			if n.matches(name, low, i, i+len(n.word)) {
				return true
			}
		}
	}
	return false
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

var fieldSigns = strings.NewReplacer("_", "", "-", "")

// fieldWord returns the last part of a field's name without signs: process.command_args is commandargs.
func fieldWord(name string) string {
	return fieldSigns.Replace(lower(name[strings.LastIndexByte(name, '.')+1:]))
}

// Arguments returns the new words of the fields with the arguments of a command, such as "args", when they have a secret that
// shows only with the command in another field: {"command": ["mysql"], "args": ["-px"]}. The function returns the words of a
// field: one for a text, and none for a value that is neither a text nor a list.
func (m *Masker) Arguments(names []string, words func(i int) []string) map[int][]string {
	// An object that isn't a command can have any number of these names.
	const maxFields, maxCommandLength = 4, 4096

	// A path or a name can be the one of something else, such as a container.
	var commands, titles, arguments []int
	for i, name := range names {
		if len(name) > maxNameLength {
			continue
		}
		word := fieldWord(name)
		switch word {
		case "command", "cmd", "entrypoint", "exe", "exec", "executable", "program", "binary", "comm":
			commands = append(commands, i)
		case "path", "name", "file":
			if strings.HasSuffix(lower(name), "executable.name") {
				commands = append(commands, i)
			} else {
				titles = append(titles, i)
			}
		}
		switch word {
		case "args", "argv", "arg", "arguments", "commandargs", "cmdargs", "cmdline", "commandline", "command", "cmd", "params", "parameters", "options", "opts", "flags":
			arguments = append(arguments, i)
		}
	}
	if len(arguments) == 0 {
		return nil
	}

	all := slices.Concat(commands, titles)
	res := make(map[int][]string)
	for _, a := range arguments[:min(len(arguments), maxFields)] {
		items := words(a)
		if len(items) == 0 {
			continue
		}
		fields := all
		if slices.Contains(commands, a) && !strings.HasPrefix(items[0], "-") {
			// This field has a command of its own.
			fields = commands
		}
		for _, c := range fields[:min(len(fields), maxFields)] {
			text := strings.Join(words(c), " ")
			if c == a || text == "" || len(text) > maxCommandLength {
				continue
			}
			cut := m.cutArguments(text, items)
			if cut != nil {
				items, res[a] = cut, cut
			}
		}
	}
	return res
}

// accountArgument matches an argument such as root:x@db1 or --uri=root:x@db1.
var accountArgument = regexp.MustCompile(`^(?:--?[\w-]{1,64}=)?[\w.%+-]{1,64}:[^\s@/][^@\n]{0,512}@`)

// firstArgument returns where the first secret is that only a command shows in a text of these items. A password with blanks
// gets other signs for this, because it is one argument.
func firstArgument(command string, items []string) int {
	res := append([]string{command}, items...)
	for i, item := range res[1:] {
		if accountArgument.MatchString(item) {
			res[i+1] = strings.ReplaceAll(item, " ", "_")
		}
	}
	return commandMasker.firstSecret(strings.Join(res, " "))
}

// cutArguments returns the items up to the secret that they have because of the command, or nil when they have none.
func (m *Masker) cutArguments(command string, items []string) []string {
	// How far the end of the command reaches: "AUTH" and "ACL" make the next words a secret.
	const near = 1024

	alone := strings.Join(items, " ")
	text := command + " " + alone
	start := len(command) + 1
	end := min(len(text), start+near)
	at := m.firstSecret(text[:end])
	if at == end || at >= start+m.firstSecret(text[start:end]) {
		// Another secret in front doesn't hide the one of an option.
		at = firstArgument(command, items)
	}
	switch {
	case at == len(text):
		return nil
	case at < start:
		return []string{Mark}
	default:
		return cut(items, at-start)
	}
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
		if i+1 < len(items) && len(item) <= maxNameLength && !strings.ContainsAny(item, " =:") && m.IsSecretName(item) {
			named = i + 1
			break
		}
	}
	res := make([]string, named, len(items))
	for i := range named {
		res[i] = m.text(items[i], depth)
	}

	// A command with an item for each word.
	if named > 1 {
		command := strings.Join(res, " ")
		at := min(m.firstSecret(command), firstArgument(res[0], res[1:]))
		if at < len(command) {
			return cut(res, at)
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

// span is where a value starts and ends.
type span struct{ start, end int }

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

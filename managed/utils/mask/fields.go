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
		at := m.firstSecret(command)
		if at < len(command) {
			for i, item := range res {
				if at <= len(item) && (at < len(item) || i+1 == named) {
					res[i] = item[:at] + Mark
					return res[:i+1]
				}
				// The blank between two items belongs to the next one.
				at = max(at-len(item)-1, 0)
			}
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
		j.array(v, depth+1)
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
	for i, secret := range j.m.SecretFields(names, texts) {
		switch raw := j.s[values[i].start:values[i].end]; {
		case !secret:
			j.value(values[i], depth)
		case raw != "null" && raw != `""` && raw != quote(Mark):
			j.replace(values[i], Mark)
		}
	}
}

func (j *jsonText) array(v span, depth int) {
	var texts []string
	var values []span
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
	masked := j.m.list(texts, depth)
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

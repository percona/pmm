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

// Package mask removes secrets from logs. It has only the standard library, because PMM's collector is built with a copy.
package mask

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"
)

// Mark is stored in place of a secret.
const Mark = "[REDACTED]"

const (
	maxRules         = 50
	maxPatternLength = 500
)

var ruleName = regexp.MustCompile(`^[A-Za-z0-9_.-]{2,64}$`)

// Config has the rules of an admin. The built-in ones always apply.
type Config struct {
	// Names of fields whose whole value is a secret, in any case.
	Names []string
	// Patterns are regular expressions of Go. Only the match is masked.
	Patterns []string
}

// Masker masks secrets. It's safe for concurrent use.
type Masker struct {
	rules    []rule
	fields   []rule
	fixed    []rule
	commands []command
	// The patterns of the admin.
	patterns []*regexp.Regexp
}

// New returns a Masker with the built-in rules and those of cfg.
func New(cfg Config) (*Masker, error) {
	if len(cfg.Names)+len(cfg.Patterns) > maxRules {
		return nil, fmt.Errorf("should be at most %d names and patterns together", maxRules)
	}
	m := &Masker{rules: builtInRules, fields: []rule{secretField}, fixed: fixedTexts, commands: commands}
	names := make([]string, len(cfg.Names))
	for i, n := range cfg.Names {
		if !ruleName.MatchString(n) {
			return nil, fmt.Errorf("name '%s': should be 2 to 64 letters, digits, '_', '-' or '.'", short(n))
		}
		names[i] = regexp.QuoteMeta(n)
	}
	if len(names) > 0 {
		words := lower(strings.Join(cfg.Names, "|"))
		name := `(?i:` + strings.Join(names, "|") + `)`
		m.rules = slices.Concat(m.rules, adminRules(words, name))
		m.fields = append(m.fields[:1:1], part("name of the admin", words, before+name+`(?:[^\w-]|$)`))
	}

	for _, p := range cfg.Patterns {
		re, err := compile(p)
		if err != nil {
			return nil, fmt.Errorf("pattern '%s': %w", short(p), err)
		}
		m.patterns = append(m.patterns, re)
	}
	return m, nil
}

// short returns s for an error message.
func short(s string) string {
	const length = 50
	if r := []rune(s); len(r) > length {
		return string(r[:length]) + "..."
	}
	return s
}

// compile returns the expression of a pattern, or an error that an admin can read.
func compile(pattern string) (*regexp.Regexp, error) {
	if utf8.RuneCountInString(pattern) > maxPatternLength {
		return nil, fmt.Errorf("should be up to %d characters", maxPatternLength)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		var syntaxErr *syntax.Error
		if errors.As(err, &syntaxErr) && syntaxErr.Code != syntax.ErrMissingParen {
			return nil, fmt.Errorf("%s: `%s`", syntaxErr.Code, syntaxErr.Expr)
		}
		return nil, errors.New(string(syntax.ErrMissingParen))
	}
	if re.MatchString("") {
		return nil, errors.New("should not match an empty text")
	}
	return re, nil
}

// Text returns s without secrets. The fields of a JSON text stay.
func (m *Masker) Text(s string) string {
	return m.text(s, 0)
}

func (m *Masker) text(s string, depth int) string {
	if s == "" {
		return s
	}
	l := m.line(s)
	// JSON can have words with escapes, such as "p\u0061ssword" or ":\/\/".
	if len(l.rules) == 0 && len(l.commands) == 0 && len(m.patterns) == 0 && !strings.Contains(s, `\u`) && !strings.Contains(s, `\/`) {
		return s
	}
	object := jsonStart(s)
	if object == 0 {
		return m.json(s, depth)
	}
	end := min(l.markedStart(), l.optionStart())
	if end > object {
		return m.line(s[:object]).hide(m.patterns, object) + m.json(s[object:], depth)
	}
	return l.hide(m.patterns, end)
}

// jsonStart returns where the JSON text starts that s ends with, or the length of s when there is none.
func jsonStart(s string) int {
	start := strings.IndexByte(s, '{')
	list := strings.TrimLeft(s, " \t\r\n")
	if strings.HasPrefix(list, "[") && json.Valid([]byte(list)) {
		start = len(s) - len(list)
	}
	if start < 0 || !json.Valid([]byte(s[start:])) {
		return len(s)
	}
	if strings.Trim(s[:start], " \t\r\n") == "" {
		return 0
	}
	return start
}

// line is a free text with the rules that can match it.
type line struct {
	s string
	// What the rules read: a fixed text has other characters of the same length here.
	readable string
	rules    []rule
	commands []command
}

func (m *Masker) line(s string) line {
	low := lower(s)
	l := line{s: s, readable: s}
	for _, r := range m.rules {
		if has(low, r.words) {
			l.rules = append(l.rules, r)
		}
	}
	for _, c := range m.commands {
		if has(low, c.words) {
			l.commands = append(l.commands, c)
		}
	}
	if len(l.rules) == 0 {
		return l
	}
	for _, r := range m.fixed {
		if !has(low, r.words) {
			continue
		}
		text := []byte(l.readable)
		for _, loc := range r.re.FindAllStringSubmatchIndex(l.readable, -1) {
			fixed := group(loc)
			clear(text[fixed.start:fixed.end])
		}
		l.readable = string(text)
	}
	return l
}

// has returns true if one of the words is in a text in lower case.
func has(low string, words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(low, word) })
}

// span is where a part of a text starts and ends.
type span struct{ start, end int }

// group returns the first group of a match, or the whole match when it has none.
func group(loc []int) span {
	for i := 2; i < len(loc); i += 2 {
		if loc[i] >= 0 {
			return span{loc[i], loc[i+1]}
		}
	}
	return span{loc[0], loc[1]}
}

// markedStart returns where the first part starts that a rule hides up to the end, or the length of the line.
func (l line) markedStart() int {
	end := len(l.s)
	for _, r := range l.rules {
		if !r.rest {
			continue
		}
		loc := r.re.FindStringSubmatchIndex(l.readable)
		if loc != nil {
			end = min(end, group(loc).start)
		}
	}
	return withText(l.s, end)
}

// optionStart returns where the first secret of a command starts, or the length of the line. An account such as x.go:1;x@db1
// can look like a fixed text, so commands read the original line.
func (l line) optionStart() int {
	end := len(l.s)
	for _, c := range l.commands {
		// Few lines with the name of a command have one of its options, and this is quicker to see.
		if !c.option.MatchString(l.s) {
			continue
		}
		loc := c.name.FindStringSubmatchIndex(l.s)
		if loc != nil {
			name := group(loc)
			end = min(end, name.end+c.secretStart(l.s[name.end:]))
		}
	}
	return withText(l.s, end)
}

// secretStart returns where the secret of the first option starts in the arguments of the command, or their length.
func (c command) secretStart(arguments string) int {
	loc := c.option.FindStringSubmatchIndex(arguments)
	if loc == nil {
		return len(arguments)
	}
	return group(loc).start
}

// withText returns the length of s when nothing but quotes and brackets follows at i, as in "wrong password:".
func withText(s string, i int) int {
	if strings.Trim(s[i:], " \t\r\n\"'})]\\") == "" {
		return len(s)
	}
	return i
}

// hide returns the line without the complete secrets in it, and without everything behind end.
func (l line) hide(patterns []*regexp.Regexp, end int) string {
	var hidden []span
	for _, r := range l.rules {
		if r.rest {
			continue
		}
		for _, loc := range r.re.FindAllStringSubmatchIndex(l.readable, -1) {
			hidden = append(hidden, group(loc))
		}
	}
	for _, re := range patterns {
		for _, loc := range re.FindAllStringIndex(l.s, -1) {
			hidden = append(hidden, span{loc[0], loc[1]})
		}
	}
	if end < len(l.s) {
		hidden = append(hidden, span{end, len(l.s)})
	}
	slices.SortFunc(hidden, func(a, b span) int { return a.start - b.start })

	var b strings.Builder
	done := 0
	for i := 0; i < len(hidden); {
		next := hidden[i]
		for i++; i < len(hidden) && hidden[i].start <= next.end; i++ {
			next.end = max(next.end, hidden[i].end)
		}
		if next.start == next.end {
			continue
		}
		b.WriteString(l.s[done:next.start])
		b.WriteString(Mark)
		done = next.end
	}
	return b.String() + l.s[done:]
}

// lower returns s with the ASCII letters in lower case, so that its length stays the same.
func lower(s string) string {
	for i := range len(s) {
		if s[i] < 'A' || s[i] > 'Z' {
			continue
		}
		b := []byte(s)
		for ; i < len(b); i++ {
			if b[i] >= 'A' && b[i] <= 'Z' {
				b[i] += 'a' - 'A'
			}
		}
		return string(b)
	}
	return s
}

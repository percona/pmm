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
	// Patterns are regular expressions of Go. A match is masked with everything behind it.
	Patterns []string
}

// Masker masks secrets. It's safe for concurrent use.
type Masker struct {
	names    []name
	rules    []rule
	triggers triggers
	// All patterns of the admin in one, nil without any.
	custom *regexp.Regexp
}

// New returns a Masker with the built-in rules and those of cfg.
func New(cfg Config) (*Masker, error) {
	if len(cfg.Names)+len(cfg.Patterns) > maxRules {
		return nil, fmt.Errorf("should be at most %d names and patterns together", maxRules)
	}
	m := &Masker{names: builtInNames}
	for _, n := range cfg.Names {
		if !ruleName.MatchString(n) {
			return nil, fmt.Errorf("name '%s': should be 2 to 64 letters, digits, '_', '-' or '.'", short(n))
		}
		m.names = append(slices.Clip(m.names), name{word: lower(n), matches: isWholeName})
	}

	patterns := make([]string, len(cfg.Patterns))
	for i, p := range cfg.Patterns {
		expr, err := parsePattern(p)
		if err != nil {
			return nil, fmt.Errorf("pattern '%s': %w", short(p), err)
		}
		patterns[i] = "(?:" + expr + ")"
	}
	if len(patterns) > 0 {
		re, err := regexp.Compile(strings.Join(patterns, "|"))
		if err != nil {
			return nil, fmt.Errorf("patterns together: %w", err)
		}
		m.custom = re
	}

	for _, n := range m.names {
		m.rules = append(m.rules, rule{words: []string{n.word}, find: n.find})
	}
	m.rules = append(m.rules, rule{words: []string{"name", "key"}, find: m.findNamedValue})
	m.rules = append(m.rules, commandRules...)
	m.rules = append(m.rules, builtInRules...)
	m.triggers = newTriggers(m.rules)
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

// parsePattern returns p in the notation of the regexp package, which can stand next to other patterns.
func parsePattern(p string) (string, error) {
	if utf8.RuneCountInString(p) > maxPatternLength {
		return "", fmt.Errorf("should be up to %d characters", maxPatternLength)
	}
	parsed, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		var syntaxErr *syntax.Error
		if errors.As(err, &syntaxErr) && syntaxErr.Code != syntax.ErrMissingParen {
			return "", fmt.Errorf("%s: `%s`", syntaxErr.Code, syntaxErr.Expr)
		}
		return "", errors.New(string(syntax.ErrMissingParen))
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return "", err
	}
	if re.MatchString("") {
		return "", errors.New("should not match an empty text")
	}
	removeNames(parsed)
	return parsed.String(), nil
}

// removeNames removes the names of groups, because two patterns can use the same one.
func removeNames(re *syntax.Regexp) {
	re.Name = ""
	for _, sub := range re.Sub {
		removeNames(sub)
	}
}

// Text returns s without secrets. Fields of a JSON text stay, but in free text everything behind the first secret goes.
func (m *Masker) Text(s string) string {
	return m.text(s, 0)
}

func (m *Masker) text(s string, depth int) string {
	if s == "" || !m.canHoldSecret(s) {
		return s
	}
	object := jsonStart(s)
	if object == 0 {
		return m.json(s, depth)
	}

	at := m.firstSecret(s)
	switch {
	case at > object:
		return s[:object] + m.json(s[object:], depth)
	case s[at:] == "" || s[at:] == Mark:
		return s
	default:
		return s[:at] + Mark
	}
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

// canHoldSecret returns false only for a text without any trigger word.
func (m *Masker) canHoldSecret(s string) bool {
	// JSON can have a name with escapes such as "p\u0061ssword".
	if m.custom != nil || strings.Contains(s, `\u`) {
		return true
	}
	for i := 0; i+1 < len(s); i++ {
		for _, t := range m.triggers.at(s, i) {
			if t.matches(s, i) {
				return true
			}
		}
	}
	return false
}

// firstSecret returns where the first secret of a free text starts, or its length when there is none.
func (m *Masker) firstSecret(s string) int {
	end := len(s)
	if m.custom != nil {
		loc := m.custom.FindStringIndex(s)
		if loc != nil {
			end = loc[0]
		}
	}

	var low string
	// Where each trigger looks for its word again.
	var next []int
	for i := 0; i+1 < len(s); i++ {
		for _, t := range m.triggers.at(s, i) {
			if i >= end && (!t.inFront || i > end+maxDSNLength) || !t.matches(s, i) {
				continue
			}
			if next == nil {
				low, next = lower(s), make([]int, m.triggers.count)
			}
			if i < next[t.index] {
				continue
			}
			var at int
			at, next[t.index] = t.find(s, low, i)
			if at >= 0 && at < end && !isKept(s, at) {
				end = at
			}
		}
	}
	return end
}

// trigger is one trigger word of a rule.
type trigger struct {
	word    string
	index   int
	find    finder
	inFront bool
}

func (t *trigger) matches(s string, i int) bool {
	return len(s)-i >= len(t.word) && strings.EqualFold(s[i:i+len(t.word)], t.word)
}

// triggers find all trigger words of a text in one go, by the first two characters of a word.
type triggers struct {
	count int
	// The index of a list for each pair of characters, 0 for a pair that starts no word.
	pairs [1 << 12]uint16
	lists [][]trigger
}

func newTriggers(rules []rule) triggers {
	res := triggers{lists: make([][]trigger, 1)}
	for _, r := range rules {
		for i, word := range r.words {
			// A rule that looks in front reads the line once for all its words.
			if i == 0 || !r.inFront {
				res.count++
			}
			t := trigger{word: word, index: res.count - 1, find: r.find, inFront: r.inFront}
			for _, first := range []byte{word[0], upper(word[0])} {
				for _, second := range []byte{word[1], upper(word[1])} {
					res.add(pair(first, second), t)
				}
			}
		}
	}
	return res
}

func (t *triggers) add(p int, trig trigger) {
	if t.pairs[p] == 0 {
		t.pairs[p] = uint16(len(t.lists)) //nolint:gosec
		t.lists = append(t.lists, nil)
	}
	list := &t.lists[t.pairs[p]]
	// A sign has no upper case, so its pair comes twice.
	last := len(*list) - 1
	if last < 0 || (*list)[last].index != trig.index || (*list)[last].word != trig.word {
		*list = append(*list, trig)
	}
}

func pair(a, b byte) int {
	const bits = 6

	return int(a%(1<<bits))<<bits | int(b%(1<<bits))
}

func upper(c byte) byte {
	if isLower(c) {
		return c - 'a' + 'A'
	}
	return c
}

// at returns the triggers whose word can start at i.
func (t *triggers) at(s string, i int) []trigger {
	return t.lists[t.pairs[pair(s[i], s[i+1])]]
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

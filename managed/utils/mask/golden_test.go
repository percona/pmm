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
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "write testdata/golden.jsonl with the output of the rules")

// golden is a line of the test files and how it is stored.
type golden struct {
	Line   string `json:"line"`
	Stored string `json:"stored"`
}

func readGolden(tb testing.TB, dir string) []golden {
	tb.Helper()

	b, err := os.ReadFile(filepath.Join(dir, "golden.jsonl"))
	require.NoError(tb, err)
	var res []golden
	for line := range bytes.Lines(b) {
		var g golden
		require.NoError(tb, json.Unmarshal(line, &g))
		res = append(res, g)
	}
	require.NotEmpty(tb, res)
	return res
}

// hidesAtLeast returns true if each piece of a line that masked shows is also in old, in the same order.
func hidesAtLeast(masked, old string) bool {
	pieces := strings.Split(masked, Mark)
	if len(pieces) == 1 {
		return masked == old
	}
	last := len(pieces) - 1
	old, ok := strings.CutPrefix(old, pieces[0])
	if !ok || !strings.HasSuffix(old, pieces[last]) {
		return false
	}
	old = strings.TrimSuffix(old, pieces[last])
	for _, piece := range pieces[1:last] {
		_, old, ok = strings.Cut(old, piece)
		if !ok {
			return false
		}
	}
	return true
}

func TestHidesAtLeast(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		masked, old string
		want        bool
	}{
		{"a b c", "a b c", true},
		{"a " + Mark, "a b c", true},
		{"a " + Mark + " c", "a b c", true},
		{Mark + " b " + Mark, "a b c", true},
		{"a " + Mark, "a b " + Mark, true},
		{"a " + Mark, "a " + Mark + " c", true},
		{Mark, "", true},
		{"a b c", "a b " + Mark, false},
		{"a b " + Mark, "a " + Mark, false},
		{"a " + Mark + " c", "a " + Mark, false},
		{Mark + " c", "a b " + Mark, false},
		{"a " + Mark + " c " + Mark + " b " + Mark, "a b c d", false},
		{"", "a", false},
	} {
		assert.Equal(t, tc.want, hidesAtLeast(tc.masked, tc.old), "'%s' and '%s'", tc.masked, tc.old)
	}
}

// TestGolden shows in the diff of a change how each line of the test files is stored after it.
func TestGolden(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	var want []golden
	seen := make(map[string]bool)
	for _, name := range []string{"must-mask.txt", "tokens.txt", "must-keep.txt", "cut-anyway.txt", "known-gaps.txt"} {
		for _, line := range lines(t, name) {
			if !seen[line] {
				seen[line] = true
				want = append(want, golden{Line: line, Stored: m.Text(line)})
			}
		}
	}
	if *update {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		for _, g := range want {
			require.NoError(t, e.Encode(g))
		}
		require.NoError(t, os.WriteFile(filepath.Join("testdata", "golden.jsonl"), b.Bytes(), 0o600))
	}
	assert.Equal(t, want, readGolden(t, "testdata"), "run go test ./managed/utils/mask/ -run TestGolden -update")
}

// TestGoldenOfBase fails for a line that shows more than with the rules of the base branch, or that is gone.
// A line in accepted.txt passes: a reason, a tab and the line.
func TestGoldenOfBase(t *testing.T) {
	t.Parallel()

	dir := os.Getenv("PMM_TEST_MASK_BASE")
	if dir == "" {
		t.Skip("PMM_TEST_MASK_BASE is not the testdata of the base branch")
	}
	stored := make(map[string]string)
	for _, g := range readGolden(t, "testdata") {
		stored[g.Line] = g.Stored
	}
	accepted := readAccepted(t, "testdata")
	for line, reason := range readAccepted(t, dir) {
		// What was accepted in an earlier change doesn't count for this one.
		if accepted[line] == reason {
			delete(accepted, line)
		}
	}
	for _, g := range readGolden(t, dir) {
		if accepted[g.Line] != "" {
			continue
		}
		now, ok := stored[g.Line]
		if assert.True(t, ok, "the line is gone: %s", g.Line) {
			assert.True(t, hidesAtLeast(now, g.Stored), "the line shows more: %s\nbefore: %s\nnow:    %s", g.Line, g.Stored, now)
		}
	}
}

// readAccepted returns the reason for each line in accepted.txt.
func readAccepted(tb testing.TB, dir string) map[string]string {
	tb.Helper()

	f, err := os.Open(filepath.Join(dir, "accepted.txt"))
	require.NoError(tb, err)
	defer f.Close()

	res := make(map[string]string)
	s := bufio.NewScanner(f)
	for s.Scan() {
		reason, line, ok := strings.Cut(s.Text(), "\t")
		require.True(tb, ok && reason != "" && line != "", "no reason: %s", s.Text())
		res[line] = reason
	}
	require.NoError(tb, s.Err())
	return res
}

// secretForms are 140 forms of a secret with signs that could end it, or make it look like something else.
func secretForms() []string {
	res := []string{
		"hunter2", "ab hunter2", "12 hunter2", "12hunter2", "a:hunter2", "a=hunter2", "true hunter2", "null hunter2", "x.go:12hunter2", "\u00e9 hunter2", "\u0130hunter2",
		"a\thunter2", "//hunter2", "::hunter2", "3306/hunter2", "10:20:30hunter2",
	}
	for sign := range strings.FieldsSeq("/ \\ \" ' { } < > ! : ; , @ # $ & ( ) = | ` [ ] % * ? ^ ~ . + -") {
		res = append(res, sign+"hunter2", "ab"+sign+"hunter2", "1"+sign+"hunter2", sign+sign+"hunter2")
	}
	return res
}

// TestGenerated puts each form of a secret into each line that must be masked, with other texts around it. The lines of
// tokens.txt aren't here: a token ends at the first sign that it can't have, and the text behind it stays.
func TestGenerated(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	forms := secretForms()
	require.Len(t, forms, 140)
	around := [][2]string{
		{"", ""},
		{"2026-12-31T10:00:01Z [Note] ", ""},
		{"\u0130 ", " from 10.0.0.1:3306"},
		{"user=bob ", " db=app"},
		{"see http://h:80/x ", " then ok@h"},
		{"at main.go:12] ", " (using password: YES)"},
	}
	for _, line := range lines(t, "must-mask.txt") {
		t.Run(line, func(t *testing.T) {
			t.Parallel()

			for _, form := range forms {
				for _, a := range around[:min(len(around), rounds)] {
					text := a[0] + strings.ReplaceAll(line, "hunter2", form) + a[1]
					assert.NotContains(t, m.Text(text), "hunter2", text)
				}
			}
		})
	}
}

// TestOneRuleLess proves that no rule shows what another one hides.
func TestOneRuleLess(t *testing.T) {
	t.Parallel()

	all := newMasker(t, Config{})
	texts := readGolden(t, "testdata")
	for i, r := range builtInRules {
		less := &Masker{rules: slices.Delete(slices.Clone(builtInRules), i, i+1), fields: all.fields}
		for _, text := range texts {
			assert.True(t, hidesAtLeast(text.Stored, less.Text(text.Line)), "the rule '%s' shows more of: %s", r.name, text.Line)
		}
	}
}

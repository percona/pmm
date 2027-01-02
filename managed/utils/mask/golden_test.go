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
	for _, name := range []string{"must-mask.txt", "tokens.txt", "formats.txt", "must-keep.txt", "cut-anyway.txt", "known-gaps.txt"} {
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

// Each line of formats.txt has a name, a command or a token that a rule looks for, so that the golden file has all of them.
func TestFormats(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, line := range lines(t, "formats.txt") {
		stored := m.Text(line)
		assert.Contains(t, stored, Mark, line)
		assert.NotContains(t, stored, "hunter2", line)
	}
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

// TestSigns puts each sign in front of each line that must be masked: a log can have any of them there.
func TestSigns(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	signs := []string{" ", "\t", "\n", `\n`, `\t`, `\"`, `\u0026`, "%3D", "\x1b[31m", `\u001b[0m`}
	for sign := range strings.FieldsSeq("! \" # $ % & ' ( ) * + , - . / : ; < = > ? @ [ ] ^ ` { | } ~") {
		signs = append(signs, sign, "a "+sign, "a"+sign)
	}
	for _, line := range lines(t, "must-mask.txt") {
		for _, sign := range signs {
			assert.NotContains(t, m.Text(sign+line), "hunter2", "'%s' in front", sign)
			assert.NotContains(t, m.Text("x\n"+sign+line+" x"), "hunter2", "'%s' in front", sign)
		}
	}
}

// TestFamilies checks commands, names and statements in the forms that logs have them in.
func TestFamilies(t *testing.T) {
	t.Parallel()

	hidden := func(t *testing.T, m *Masker, text string) {
		t.Helper()
		assert.NotContains(t, m.Text(text), "hunter2")
	}
	m := newMasker(t, Config{Names: []string{"badge_no"}})

	t.Run("commands", func(t *testing.T) {
		t.Parallel()

		for command := range strings.FieldsSeq("mysql mysqldump mysqladmin mysqlbackup mysqloptimize mysqlanalyze mysqlrepair mysqld_safe mysql_upgrade mysqlsh mysql-9.1 " +
			"mariadb mariadb-dump mariadb-backup mariadb_upgrade mariabackup xtrabackup mongo mongosh mongofiles mongoreplay mongodump sshpass pt-kill") {
			for _, form := range []string{
				"%s -phunter2", "%s -u root -p hunter2 app", "/usr/bin/%s -uroot -phunter2", `sh -c "%s -phunter2"`, "`%s -phunter2`", "$(%s -phunter2)", "cmd=%s -phunter2",
				"{%s -phunter2}", "a;%s -phunter2", "!%s -phunter2", "x-%s -phunter2", "\x1b[1m%s\x1b[0m -phunter2", "%s.exe -phunter2", `C:\bin\%s.exe -phunter2`, "%s \\\n -phunter2",
				`["%s","-uroot","-phunter2"]`, `["/usr/bin/%s", "-p", "hunter2"]`, "run ['%s', '-phunter2']", "[%s -phunter2]", "[%s, -phunter2]", `["%s" "-phunter2"]`,
				`{"cmd":"%s","args":["-phunter2"]}`, `{"entry_point":"%s","command_line":"-uroot -phunter2"}`, `{"Entrypoint":["%s"],"commandLine":["-p","hunter2"]}`,
				`{"args":["-phunter2"],"exe_path":"/bin/%s"}`, `x {"cmd":"%s","args":["-phunter2"]} y`, `{exe="%s", args=["-phunter2"]}`, `{cmd:[%s] args:[-phunter2]}`,
			} {
				hidden(t, m, strings.ReplaceAll(form, "%s", command))
			}
		}
	})

	t.Run("names", func(t *testing.T) {
		t.Parallel()

		behind := []string{"", "[0]", "[x]", "['a']", "()", "(x)", "<x>", "{x}", "/x", ":x", "#1", ".value", ".0", ".x[0]", "*", "?"}
		for _, name := range []string{"password", "pass", "PWD", "userPw", "api_key", "TLS_KEY", "badge_no", "user.badge_no"} {
			for _, front := range []string{"", "x.", "x-", "x/", "x:", "$", "@"} {
				for _, b := range behind {
					hidden(t, m, asJSON(t, map[string]string{front + name + b: "hunter2"}))
					hidden(t, m, asJSON(t, map[string]string{"name": front + name + b, "value": "hunter2"}))
				}
				for _, text := range []string{"log[" + front + name + "]", "user['" + front + name + "']", "f(" + front + name + ")"} {
					hidden(t, m, asJSON(t, map[string]string{text: "hunter2"}))
					hidden(t, m, text+"=hunter2")
					hidden(t, m, text+": hunter2")
					hidden(t, m, text+":: hunter2")
				}
			}
		}
		for _, text := range []string{"badge_no.value=hunter2", "badge_no.value: hunter2", `"badge_no.value":"hunter2`, "--badge_no.value hunter2", `["badge_no.value","hunter2"] x`} {
			hidden(t, m, text)
		}
		assert.Equal(t, "badge_no2=1 badge_no_x=1 badge_no-x=1", m.Text("badge_no2=1 badge_no_x=1 badge_no-x=1"))
		for _, name := range []string{"badge_no2", "badge_no_x", "badge_no-x", "compassion", "passenger", "author", "authors[0]", "keys"} {
			assert.False(t, m.IsSecretName(name), name)
		}
	})

	t.Run("statements", func(t *testing.T) {
		t.Parallel()

		for _, statement := range []string{
			"CREATE USER a identified by 'hunter2'", "CREATE USER a IDENTIFIED WITH x AS 'hunter2'", "ALTER ROLE a PASSWORD 'hunter2'", "SET PASSWORD FOR a = 'hunter2'",
			"ACL SETUSER app on >hunter2", "CONFIG SET requirepass hunter2", "AUTH app hunter2", "sentinel auth-pass m hunter2",
		} {
			for _, blank := range []string{"\t", "\n", "\r\n", `\n`, `\t`, " \\\n", "\\\n ", `\ `} {
				hidden(t, m, strings.ReplaceAll(statement, " ", blank))
			}
			words := strings.Fields(statement)
			for i := 1; i < len(words); i++ {
				command, arguments := words[:i], words[i:]
				hidden(t, m, asJSON(t, map[string]any{"command": command, "args": arguments}))
				hidden(t, m, asJSON(t, map[string]any{"command": strings.Join(command, " "), "args": strings.Join(arguments, " ")}))
			}
		}
	})

	t.Run("addresses", func(t *testing.T) {
		t.Parallel()

		for _, user := range []string{"root", "1app", "9", "a.b", "a$b", "app@10.0.0.1", "app@'%'", "(app)", `DOM\app`, ""} {
			for _, front := range []string{
				"", " ", "&{DSN:", "{DataSource:", "{", "`", "<", "|", ";", "$", "=>", "->", ":=", "%3D", `\u003d`, "\x1b[32m", `\u001b[0m`, "--dsn=", "2026-12-31 10:00:01 ", "2026-12-31T10:00:01.123Z ",
			} {
				for _, host := range []string{"tcp(db1:3306)/app", "TCP(db1)/", "unix(/tmp/x.sock)/", "udp(h)/", "tcp6([::1]:3306)/x", "cloudsql(p:r:i)/", "(db1:3306)/app", "/app"} {
					hidden(t, m, front+user+":hunter2@"+host)
					hidden(t, m, front+user+":ab:hunter2 x@"+host)
				}
			}
		}
		for _, text := range []string{"redis://a: hunter2@db1", "redis://a:a b hunter2@db1", `redis://a:a"hunter2@db1`, `redis://a:" hunter2@db1`, "redis://a[1:a hunter2@db1", "redis://a:33061 hunter2@db1", "redis://a@'%': hunter2@db1"} {
			hidden(t, m, text)
		}
	})
}

// TestOneRuleLess proves that no rule shows what another one hides, and that the golden file has a line for each rule: the
// check against the base branch sees only what is in that file.
func TestOneRuleLess(t *testing.T) {
	t.Parallel()

	texts := readGolden(t, "testdata")
	check := func(name string, mayShow bool, remove func(m *Masker)) {
		less := newMasker(t, Config{})
		remove(less)
		var changed bool
		for _, text := range texts {
			stored := less.Text(text.Line)
			// Without a fixed text, more is hidden, and without a rule, more is shown.
			changed = changed || mayShow && stored != text.Stored || !hidesAtLeast(stored, text.Stored)
			if !mayShow {
				assert.True(t, hidesAtLeast(text.Stored, stored), "the rule '%s' shows more of: %s", name, text.Line)
			}
		}
		assert.True(t, changed, "no line of the golden file needs '%s'", name)
	}
	for i, r := range builtInRules {
		check(r.name, false, func(m *Masker) { m.rules = slices.Delete(slices.Clone(m.rules), i, i+1) })
	}
	for i, c := range commands {
		check(c.words[0], false, func(m *Masker) { m.commands = slices.Delete(slices.Clone(m.commands), i, i+1) })
	}
	for i, r := range fixedTexts {
		check(r.name, true, func(m *Masker) { m.fixed = slices.Delete(slices.Clone(m.fixed), i, i+1) })
	}
	// A field can have a value that isn't a text, which only its name marks.
	check("field", true, func(m *Masker) { m.fields = nil })
}

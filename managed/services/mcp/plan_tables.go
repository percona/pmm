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

package mcp

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// This file finds the tables a MySQL statement touches from its EXPLAIN FORMAT=JSON
// plan, so a schema can be fetched from a queryid alone. Format 1 names a table by
// its alias and carries no schema, so the real names come from Note 1003 (the
// rewritten statement SHOW WARNINGS returns after the EXPLAIN); format 2 carries
// the real name, schema and alias on every table. MariaDB has neither the note nor the
// schema, so there the names come from the statement itself.

// planTable is one table entry of a plan.
type planTable struct {
	Schema  string
	Name    string
	Derived bool
}

// decodeMySQLPlan decodes a MySQL JSON plan, its numbers as json.Number. As pmm-agent decodes MySQL's plan into a map
// and encodes it again, every object's keys arrive sorted, and a map loses no order of theirs.
func decodeMySQLPlan(plan []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(plan))
	dec.UseNumber()
	var root any
	err := dec.Decode(&root)
	if err != nil {
		return nil, fmt.Errorf("cannot parse the plan: %w", err)
	}
	object, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("the plan is not a JSON object")
	}
	_, err = dec.Token()
	if !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after JSON value")
	}
	return object, nil
}

// planTables lists the table entries of a MySQL JSON plan, format 1 or 2, in plan order, an object's keys taken in
// sorted order.
func planTables(plan []byte) ([]planTable, error) {
	root, err := decodeMySQLPlan(plan)
	if err != nil {
		return nil, err
	}
	var out []planTable
	collectPlanTables(root, &out)
	return out, nil
}

func collectPlanTables(v any, out *[]planTable) {
	switch v := v.(type) {
	case map[string]any:
		name, _ := v["table_name"].(string)
		if name != "" {
			schema, _ := v["schema_name"].(string)
			_, materialized := v["materialized_from_subquery"]
			_, hasInputs := v["inputs"]
			*out = append(*out, planTable{Schema: schema, Name: name, Derived: materialized || (schema == "" && hasInputs)})
		}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			collectPlanTables(v[key], out)
		}
	case []any:
		for _, c := range v {
			collectPlanTables(c, out)
		}
	}
}

// aliasMap returns the tables that statementTables finds in Note 1003.
func aliasMap(plan []byte) map[string][]tableRef {
	var envelope struct {
		Warnings []struct {
			Code    any    `json:"Code"`
			Message string `json:"Message"`
		} `json:"warnings"`
	}
	err := json.Unmarshal(plan, &envelope)
	if err != nil {
		return map[string][]tableRef{}
	}
	for _, w := range envelope.Warnings {
		if fmt.Sprint(w.Code) == "1003" {
			return statementTables(w.Message)
		}
	}
	return map[string][]tableRef{}
}

// noteToken is a word, a quoted identifier or a punctuation mark of a statement.
type noteToken struct {
	text   string
	quoted bool
	punct  bool
	// inDoubleQuotes is the text of a double-quoted string, which with ANSI_QUOTES is a name.
	inDoubleQuotes string
}

// asName is the token at a place where only a name can stand, so where double quotes don't quote a string.
func (t noteToken) asName() noteToken {
	if t.inDoubleQuotes != "" {
		return noteToken{text: t.inDoubleQuotes, quoted: true}
	}
	return t
}

func (t noteToken) isWord(w string) bool {
	return !t.quoted && !t.punct && strings.EqualFold(t.text, w)
}

func (t noteToken) isPunct(p string) bool {
	return t.punct && t.text == p
}

// isClause reports whether a word ends a list of tables.
func (t noteToken) isClause() bool {
	return !t.quoted && !t.punct && slices.Contains(noteClauses, strings.ToLower(t.text))
}

// opensTables reports whether a parenthesis after the token can list tables, as in FROM (a, b).
func (t noteToken) opensTables() bool {
	return t.isWord("from") || t.isWord("join") || t.isWord("straight_join") || t.isPunct(",") || t.isPunct("(")
}

// isAlias reports whether a token that follows a table is its alias.
func (t noteToken) isAlias() bool {
	return t.quoted || !t.punct && !t.isClause() && !slices.Contains(noteTableWords, strings.ToLower(t.text))
}

// isIdent reports whether a token can name a table.
func (t noteToken) isIdent() bool {
	return t.quoted || !t.punct && !slices.Contains(noteReserved, strings.ToLower(t.text))
}

// noteReserved are the words that can follow FROM, JOIN or a parenthesis there without being a table's name,
// noteClauses those that end a list of tables, and noteTableWords the others that can follow a table in one.
var (
	noteReserved = []string{"select", "with", "values", "table", "dual"}
	noteClauses  = []string{
		"where", "group", "having", "order", "limit", "union", "except", "intersect", "minus", "for", "lock", "set", "window",
		"procedure", "into", "values", "value", "select", "returning", "offset", "fetch",
	}
	noteTableWords = []string{
		"join", "inner", "cross", "left", "right", "full", "outer", "natural", "straight_join", "semi", "anti", "on", "using",
		"use", "force", "ignore", "partition", "as",
	}
)

// tokenizeNote splits a statement into tokens, leaving out numbers and comments. A string
// is one punctuation token, so that what follows it can't pass for what precedes it.
func tokenizeNote(s string) []noteToken {
	marks := sqlMarks(s, true, false)
	var out []noteToken
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case marks[i] == stringMark:
			end := i
			for end < len(s) && marks[end] == stringMark {
				end++
			}
			out = append(out, noteToken{text: string(c), punct: true, inDoubleQuotes: doubleQuotedName(s[i:end])})
			i = end
		case marks[i] == commentMark || c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '#':
			i++
		case strings.HasPrefix(s[i:], "/*"), strings.HasPrefix(s[i:], "*/"), strings.HasPrefix(s[i:], "--"):
			i += 2
		case c == '`':
			name, next, ok := backtickName(s, marks, i)
			if !ok {
				return nil
			}
			out = append(out, noteToken{text: name, quoted: true})
			i = next
		case isNameByte(c):
			end := i
			for end < len(s) && isNameByte(s[end]) && marks[end] != commentMark && marks[end] != stringMark {
				end++
			}
			// A name can start with a digit, as 2fa_codes does.
			if isDigit(c) && numberEnd(s, i) >= end {
				i = numberEnd(s, i)
				continue
			}
			out = append(out, noteToken{text: s[i:end]})
			i = end
		default:
			out = append(out, noteToken{text: string(c), punct: true})
			i++
		}
	}
	return out
}

// backtickName returns the name quoted in backticks from s[i] and the index after it, or false when a string or a comment
// starts inside it.
func backtickName(s string, marks []byte, i int) (string, int, bool) {
	var b strings.Builder
	for i++; i < len(s); i++ {
		if marks[i] != 0 {
			return "", 0, false
		}
		if s[i] != '`' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 < len(s) && s[i+1] == '`' {
			b.WriteByte('`')
			i++
			continue
		}
		break
	}
	return b.String(), i + 1, true
}

// isNameByte reports whether c can be part of an unquoted MySQL name, which can hold letters of any alphabet.
func isNameByte(c byte) bool {
	return isIdentByte(c) || c >= utf8.RuneSelf
}

// doubleQuotedName returns the name that a double-quoted string is with ANSI_QUOTES, or "" when quoted is not one such
// string, or holds a backslash, which only a string takes for an escape.
func doubleQuotedName(quoted string) string {
	name, opens := strings.CutPrefix(quoted, `"`)
	name, closes := strings.CutSuffix(name, `"`)
	if !opens || !closes || strings.Contains(name, `\`) || strings.Contains(strings.ReplaceAll(name, `""`, ""), `"`) {
		return ""
	}
	return strings.ReplaceAll(name, `""`, `"`)
}

// noteLevel is what tells, within one parenthesis of a statement, where its tables are.
type noteLevel struct {
	// query is set once a SELECT or DELETE started, so that the FROM of a function such as EXTRACT(YEAR FROM ...) is not
	// read as a clause.
	query bool
	// tables is set in a list of tables, where a comma introduces the next one.
	tables bool
	// with is set from a WITH to its SELECT, and recursive when it is WITH RECURSIVE.
	with, recursive bool
	// cte is the CTE that the parenthesis defines, and ctes those that a WITH in it has defined so far.
	cte  string
	ctes []string
}

// statementTables returns the tables of a statement, as an application wrote it or as MySQL rewrites it, by alias or
// name: the FROM entries of a SELECT or DELETE, the JOIN and STRAIGHT_JOIN entries, and the tables of an UPDATE, INSERT
// or REPLACE. The parts of a statement can give one alias to several tables.
func statementTables(statement string) map[string][]tableRef {
	toks := dropNonTables(tokenizeNote(statement))
	out := map[string][]tableRef{}
	// levels holds the state of the statement and of each open parenthesis.
	levels := []noteLevel{{}}
	for i := range toks {
		table := false
		level := &levels[len(levels)-1]
		switch {
		case toks[i].isPunct("("):
			inner := noteLevel{tables: level.tables && toks[i-1].opensTables()}
			if level.with {
				inner.cte = cteBefore(toks, i)
			}
			if level.recursive && inner.cte != "" {
				level.ctes = append(level.ctes, inner.cte)
			}
			levels = append(levels, inner)
		case toks[i].isPunct(")") && len(levels) > 1:
			levels = levels[:len(levels)-1]
			// Only from here on does the name stand for the CTE: in its own query it is a table.
			if level.cte != "" {
				outer := &levels[len(levels)-1]
				outer.ctes = append(outer.ctes, level.cte)
			}
		case toks[i].isPunct(","):
			table = level.tables
		case toks[i].isWord("with"):
			level.with = true
			level.recursive = i+1 < len(toks) && toks[i+1].isWord("recursive")
		case toks[i].isWord("select") || toks[i].isWord("delete"):
			*level = noteLevel{query: true, cte: level.cte, ctes: level.ctes}
		case toks[i].isWord("from"):
			table = level.query
			level.tables = table
		case toks[i].isWord("join"):
			table = true
			level.tables = true
		case toks[i].isWord("straight_join"):
			// SELECT STRAIGHT_JOIN is an option, not a join.
			table = level.tables
		// The UPDATE of FOR UPDATE and of ON DUPLICATE KEY UPDATE names no table.
		case toks[i].isWord("update"):
			table = i == 0 || !toks[i-1].isWord("for") && !toks[i-1].isWord("key")
			level.tables = table
		case i == 0 && toks[i].isInsert():
			table = true
		case toks[i].isClause():
			level.tables = false
		}
		if !table {
			continue
		}
		key, ref, ok := tableAfter(toks, i)
		if !ok || ref.database == "" && slices.ContainsFunc(levels, func(l noteLevel) bool { return slices.Contains(l.ctes, ref.name) }) {
			continue
		}
		if !slices.Contains(out[key], ref) {
			out[key] = append(out[key], ref)
		}
	}
	return out
}

// dropNonTables leaves out the names around the tables of a statement that name none: those of an index hint, and the
// targets of a DELETE FROM ... USING, which are aliases of the tables after USING.
func dropNonTables(toks []noteToken) []noteToken {
	out := make([]noteToken, 0, len(toks))
	for i := 0; i < len(toks); {
		i = skipIndexHints(toks, i)
		if i == len(toks) {
			break
		}
		out = append(out, toks[i])
		i++
		if out[len(out)-1].isWord("from") {
			i = skipDeleteTargets(toks, i)
		}
	}
	return out
}

// skipIndexHints returns the index past the hints such as FORCE INDEX FOR ORDER BY (a, b) that start at toks[i], or i when
// none does.
func skipIndexHints(toks []noteToken, i int) int {
	for i+1 < len(toks) && (toks[i].isWord("use") || toks[i].isWord("force") || toks[i].isWord("ignore")) &&
		(toks[i+1].isWord("index") || toks[i+1].isWord("key")) {
		for i < len(toks) && !toks[i].isPunct(")") {
			i++
		}
		i = min(i+1, len(toks))
	}
	return i
}

// skipDeleteTargets returns the index past the a, b.* USING that starts at toks[i], after a FROM, or i when none does.
func skipDeleteTargets(toks []noteToken, i int) int {
	afterName := false
	for j := i; j < len(toks); j++ {
		if afterName && toks[j].isWord("using") {
			return j + 1
		}
		// The * of b.* stands for a name.
		isName := !toks[j].asName().punct || toks[j].isPunct("*")
		if isName == afterName || !isName && !toks[j].isPunct(".") && !toks[j].isPunct(",") {
			return i
		}
		afterName = isName
	}
	return i
}

// isInsert reports whether a word starts an INSERT or a REPLACE.
func (t noteToken) isInsert() bool {
	return t.isWord("insert") || t.isWord("replace")
}

// cteBefore returns the name of the CTE whose query the parenthesis toks[i] opens, as in t AS ( and t (a, b) AS (, or "".
func cteBefore(toks []noteToken, i int) string {
	j := i - 2 //nolint:mnd
	if j < 0 || !toks[i-1].isWord("as") {
		return ""
	}
	if toks[j].isPunct(")") {
		for j > 0 && !toks[j].isPunct("(") {
			j--
		}
		j--
	}
	if j < 0 || !toks[j].asName().isIdent() {
		return ""
	}
	return toks[j].asName().text
}

// addStatementTables adds the tables of a statement that its plan doesn't show, such as a view, which the plan replaces
// with the tables behind it, in name order.
func addStatementTables(tables []tableRef, statement map[string][]tableRef, database string) []tableRef {
	for _, key := range slices.Sorted(maps.Keys(statement)) {
		tables = addTables(tables, statement[key], database)
	}
	return tables
}

// addTables adds the refs that tables lacks, those without a database in the one given.
func addTables(tables, refs []tableRef, database string) []tableRef {
	for _, ref := range refs {
		ref.database = cmp.Or(ref.database, database)
		if !slices.Contains(tables, ref) {
			tables = append(tables, ref)
		}
	}
	return tables
}

// tableAfter reads the table that toks[i], a keyword or a comma, introduces, with the alias or name it goes by; ok is false when
// toks[i] is followed by no table or by a column of one.
func tableAfter(toks []noteToken, i int) (string, tableRef, bool) {
	j := i + 1
	for (toks[i].isWord("update") || toks[i].isInsert()) && j < len(toks) && toks[j].isModifier() {
		j++
	}
	for j+1 < len(toks) && toks[j].isPunct("(") && (toks[j+1].asName().isIdent() || toks[j+1].isPunct("(")) {
		j++
	}
	if j >= len(toks) || !toks[j].asName().isIdent() {
		return "", tableRef{}, false
	}
	ref := tableRef{name: toks[j].asName().text}
	j++
	// Any word can follow the dot of a name.
	if j+1 < len(toks) && toks[j].isPunct(".") && !toks[j+1].asName().punct {
		ref.database, ref.name = ref.name, toks[j+1].asName().text
		j += 2
	}
	// A name that ends in a dot is a column of the table, and one before a parenthesis a function such as JSON_TABLE.
	if j < len(toks) && (toks[j].isPunct(".") || toks[j].isPunct("(") && !toks[i].isInsert()) {
		return "", tableRef{}, false
	}
	j = skipPartitionList(toks, j)
	if j < len(toks) && toks[j].isWord("as") {
		j++
	}
	key := ref.name
	if j < len(toks) && toks[j].asName().isAlias() {
		key = toks[j].asName().text
	}
	return key, ref, true
}

// isModifier reports whether a word can stand between UPDATE, INSERT or REPLACE and the table.
func (t noteToken) isModifier() bool {
	return t.isWord("low_priority") || t.isWord("high_priority") || t.isWord("delayed") || t.isWord("ignore") || t.isWord("into")
}

// skipPartitionList returns the index past the PARTITION (`p0`,…) list that MySQL prints between a table and its
// alias when the statement selects partitions, or j when toks[j] starts none.
func skipPartitionList(toks []noteToken, j int) int {
	if j+1 >= len(toks) || !toks[j].isWord("partition") || !toks[j+1].punct || toks[j+1].text != "(" {
		return j
	}
	for j < len(toks) && (!toks[j].punct || toks[j].text != ")") {
		j++
	}
	return j + 1
}

// resolveTables turns plan entries into tables, and names that cannot be turned
// into one are returned unresolved. Only names from tables are returned.
func resolveTables(tables []planTable, aliases map[string][]tableRef, database string) ([]tableRef, []string) {
	var resolved []tableRef
	var unresolved []string
	for _, t := range tables {
		var refs []tableRef
		switch {
		case t.Derived:
		case t.Schema != "":
			refs = []tableRef{{database: t.Schema, name: t.Name}}
		// MySQL's own names, such as <union1,2>, carry no schema; a base table may be named <…> too.
		case strings.HasPrefix(t.Name, "<"):
		default:
			refs = aliases[t.Name]
		}
		resolved = addTables(resolved, refs, database)
		if len(refs) == 0 && !slices.Contains(unresolved, t.Name) {
			unresolved = append(unresolved, t.Name)
		}
	}
	return resolved, unresolved
}

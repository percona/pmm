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
)

// This file finds the tables a MySQL statement touches from its EXPLAIN FORMAT=JSON
// plan, so a schema can be fetched from a queryid alone. Format 1 names a table by
// its alias and carries no schema, so the real names come from Note 1003 (the
// rewritten statement SHOW WARNINGS returns after the EXPLAIN); format 2 carries
// the real name, schema and alias on every table. MariaDB has neither the note nor the
// schema, so there the names come from the explained statement itself.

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

// aliasMap maps the alias, or the table name when there is none, of each table
// statementTables finds in Note 1003 to its table. An alias or name that stands for two
// different tables in the note is left out: it cannot be told apart.
func aliasMap(plan []byte) map[string]tableRef {
	var envelope struct {
		Warnings []struct {
			Code    any    `json:"Code"`
			Message string `json:"Message"`
		} `json:"warnings"`
	}
	err := json.Unmarshal(plan, &envelope)
	if err != nil {
		return map[string]tableRef{}
	}
	for _, w := range envelope.Warnings {
		if fmt.Sprint(w.Code) == "1003" {
			return statementTables(w.Message)
		}
	}
	return map[string]tableRef{}
}

// noteToken is a word, a quoted identifier or a punctuation mark of a note.
type noteToken struct {
	text   string
	quoted bool
	punct  bool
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

func (t noteToken) isIdent() bool {
	return t.quoted || (!t.punct && !t.isWord("select"))
}

// noteClauses are the words that end a list of tables, and noteTableWords the others that can follow a table in one.
var (
	noteClauses = []string{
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
			if i == 0 || marks[i-1] != stringMark {
				out = append(out, noteToken{text: string(c), punct: true})
			}
			i++
		case marks[i] != 0 || c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '#':
			return nil
		case strings.HasPrefix(s[i:], "/*"), strings.HasPrefix(s[i:], "*/"), strings.HasPrefix(s[i:], "--"):
			i += 2
		case c == '`':
			var b strings.Builder
			i++
			for i < len(s) {
				if marks[i] != 0 {
					return nil
				}
				if s[i] == '`' {
					if i+1 < len(s) && s[i+1] == '`' {
						b.WriteByte('`')
						i += 2
						continue
					}
					break
				}
				b.WriteByte(s[i])
				i++
			}
			i++
			out = append(out, noteToken{text: b.String(), quoted: true})
		case isIdentByte(c):
			j := i
			for j < len(s) && isIdentByte(s[j]) && marks[j] == 0 {
				j++
			}
			out = append(out, noteToken{text: s[i:j]})
			i = j
		default:
			out = append(out, noteToken{text: string(c), punct: true})
			i++
		}
	}
	return out
}

// statementTables returns the tables of a statement, as an application wrote it or as MySQL rewrites it, by alias or
// name: the FROM entries of a SELECT or DELETE, the JOIN and STRAIGHT_JOIN entries, the tables of an UPDATE, and the INTO
// table of an INSERT or REPLACE.
func statementTables(statement string) map[string]tableRef {
	toks := tokenizeNote(statement)

	ctes := map[string]bool{}
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].isIdent() && toks[i+1].isWord("as") && toks[i+2].text == "(" && toks[i+2].punct {
			ctes[toks[i].text] = true
		}
	}

	out := map[string]tableRef{}
	ambiguous := map[string]bool{}
	// levels holds the state of the statement and of each open parenthesis.
	levels := []noteLevel{{}}
	for i := range toks {
		table := false
		level := &levels[len(levels)-1]
		switch {
		case toks[i].isPunct("("):
			levels = append(levels, noteLevel{tables: level.tables && toks[i-1].opensTables()})
		case toks[i].isPunct(")") && len(levels) > 1:
			levels = levels[:len(levels)-1]
		case toks[i].isPunct(","):
			table = level.tables
		case toks[i].isWord("select") || toks[i].isWord("delete"):
			*level = noteLevel{query: true}
		case toks[i].isWord("from"):
			table = level.query
			level.tables = table
		case toks[i].isWord("join") || toks[i].isWord("straight_join"):
			// SELECT STRAIGHT_JOIN is an option, not a join.
			table = level.tables
		// The UPDATE of FOR UPDATE and of ON DUPLICATE KEY UPDATE names no table.
		case toks[i].isWord("update"):
			table = i == 0 || !toks[i-1].isWord("for") && !toks[i-1].isWord("key")
			level.tables = table
		case toks[i].isWord("into"):
			table = toks[0].isWord("insert") || toks[0].isWord("replace")
			level.tables = false
		case toks[i].isClause():
			level.tables = false
		}
		if !table {
			continue
		}
		key, ref, ok := tableAfter(toks, i, ctes)
		if !ok {
			continue
		}
		prev, seen := out[key]
		if seen && prev != ref {
			ambiguous[key] = true
		}
		out[key] = ref
	}
	for key := range ambiguous {
		delete(out, key)
	}
	return out
}

// noteLevel is what tells, within one parenthesis of a statement, where its tables are.
type noteLevel struct {
	// query is set once a SELECT or DELETE started, so that the FROM of a function such as EXTRACT(YEAR FROM ...) is not
	// read as a clause.
	query bool
	// tables is set in a list of tables, where a comma introduces the next one.
	tables bool
}

// addStatementTables adds the tables of a statement that its plan doesn't show, such as a view, which the plan replaces
// with the tables behind it, in name order.
func addStatementTables(tables []tableRef, statement map[string]tableRef, database string) []tableRef {
	for _, key := range slices.Sorted(maps.Keys(statement)) {
		ref := statement[key]
		ref.database = cmp.Or(ref.database, database)
		if !slices.Contains(tables, ref) {
			tables = append(tables, ref)
		}
	}
	return tables
}

// tableAfter reads the table that toks[i], a keyword or a comma, introduces, with the alias or name it goes by; ok is false when
// toks[i] is followed by no table, by a column of one, or by a CTE.
func tableAfter(toks []noteToken, i int, ctes map[string]bool) (string, tableRef, bool) {
	j := i + 1
	for toks[i].isWord("update") && j < len(toks) && (toks[j].isWord("low_priority") || toks[j].isWord("ignore")) {
		j++
	}
	for j+1 < len(toks) && toks[j].isPunct("(") && (toks[j+1].isIdent() || toks[j+1].isPunct("(")) {
		j++
	}
	if j >= len(toks) || !toks[j].isIdent() || toks[j].isWord("dual") {
		return "", tableRef{}, false
	}
	ref := tableRef{name: toks[j].text}
	j++
	if j+1 < len(toks) && toks[j].punct && toks[j].text == "." && toks[j+1].isIdent() {
		ref.database, ref.name = ref.name, toks[j+1].text
		j += 2
	}
	// A name that ends in a dot is a column of the table, and one before a parenthesis a function such as JSON_TABLE.
	if j < len(toks) && (toks[j].isPunct(".") || toks[j].isPunct("(") && !toks[i].isWord("into")) {
		return "", tableRef{}, false
	}
	if ref.database == "" && ctes[ref.name] {
		return "", tableRef{}, false
	}
	j = skipPartitionList(toks, j)
	if j < len(toks) && toks[j].isWord("as") {
		j++
	}
	key := ref.name
	if j < len(toks) && toks[j].isAlias() {
		key = toks[j].text
	}
	return key, ref, true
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
func resolveTables(tables []planTable, aliases map[string]tableRef, database string) ([]tableRef, []string) {
	var resolved []tableRef
	var unresolved []string
	for _, t := range tables {
		var ref tableRef
		ok := false
		switch {
		case t.Derived:
		case t.Schema != "":
			ref, ok = tableRef{database: t.Schema, name: t.Name}, true
		// MySQL's own names, such as <union1,2>, carry no schema; a base table may be named <…> too.
		case strings.HasPrefix(t.Name, "<"):
		default:
			ref, ok = aliases[t.Name]
			if ok && ref.database == "" {
				ref.database = database
			}
		}
		switch {
		case !ok:
			if !slices.Contains(unresolved, t.Name) {
				unresolved = append(unresolved, t.Name)
			}
		case !slices.Contains(resolved, ref):
			resolved = append(resolved, ref)
		}
	}
	return resolved, unresolved
}

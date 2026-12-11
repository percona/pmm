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

package aiagents

import (
	"slices"
	"strings"
)

// Commands a statement runs on a table; DDL stands for CREATE, ALTER, DROP and CREATE INDEX.
const (
	cmdSelect   = "SELECT"
	cmdInsert   = "INSERT"
	cmdUpdate   = "UPDATE"
	cmdDelete   = "DELETE"
	cmdTruncate = "TRUNCATE"
	cmdDDL      = "DDL"
)

// tableUse is one table a statement touches and how.
type tableUse struct {
	Table   string
	Command string
}

type sqlToken struct {
	text   string
	ident  bool
	quoted bool
}

func (t sqlToken) is(words ...string) bool {
	return t.ident && !t.quoted && slices.Contains(words, strings.ToLower(t.text))
}

// skipComment returns where the comment starting at i ends, or -1 when no comment starts there.
func skipComment(q string, i int) int {
	switch {
	case strings.HasPrefix(q[i:], "--"):
		if end := strings.IndexByte(q[i:], '\n'); end >= 0 {
			return i + end
		}
		return len(q)
	case strings.HasPrefix(q[i:], "/*"):
		if end := strings.Index(q[i+2:], "*/"); end >= 0 {
			return i + end + 4 //nolint:mnd
		}
		return len(q)
	}
	return -1
}

// skipLiteral returns where the string literal starting at i ends; ” inside it is a quote.
func skipLiteral(q string, i int) int {
	for i++; i < len(q); i++ {
		if q[i] != '\'' {
			continue
		}
		if i+1 < len(q) && q[i+1] == '\'' {
			i++
			continue
		}
		return i + 1
	}
	return len(q)
}

// skipWord returns where the identifier, number or placeholder starting at i ends.
func skipWord(q string, i int, extra byte) int {
	j := i + 1
	for j < len(q) && (isWordByte(q[j]) || q[j] == extra) {
		j++
	}
	return j
}

// tokenizeSQL splits a statement into identifiers and keywords, quoted identifiers and single punctuation characters;
// comments are left out, and string literals, numbers and placeholders become placeholders.
func tokenizeSQL(q string) []sqlToken {
	var res []sqlToken
	for i := 0; i < len(q); {
		if end := skipComment(q, i); end >= 0 {
			i = end
			continue
		}
		c := q[i]
		switch {
		case c == '\'':
			i = skipLiteral(q, i)
			res = append(res, sqlToken{text: "?"})
		case c == '"':
			end := strings.IndexByte(q[i+1:], '"')
			if end < 0 {
				return res
			}
			res = append(res, sqlToken{text: q[i+1 : i+1+end], ident: true, quoted: true})
			i += end + 2 //nolint:mnd
		case isIdentStart(c):
			j := skipWord(q, i, '$')
			res = append(res, sqlToken{text: q[i:j], ident: true})
			i = j
		case c == '$' || c == '?' || (c >= '0' && c <= '9'):
			i = skipWord(q, i, '.')
			res = append(res, sqlToken{text: "?"})
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		default:
			res = append(res, sqlToken{text: string(c)})
			i++
		}
	}
	return res
}

// Keywords that can follow a table where an alias could, so they are never read as one.
var notAlias = []string{
	"where", "join", "inner", "left", "right", "full", "cross", "natural", "on", "using", "group", "order", "limit",
	"offset", "having", "window", "union", "intersect", "except", "returning", "set", "values", "select", "for", "lateral",
	"fetch", "default", "do", "tablesample", "with", "outer", "from", "as",
}

// tableParser walks the tokens of one statement and records the tables it uses.
type tableParser struct {
	toks []sqlToken
	pos  int
	ctes []string
	uses []tableUse
}

func (p *tableParser) peek(off int) sqlToken {
	if p.pos+off < len(p.toks) {
		return p.toks[p.pos+off]
	}
	return sqlToken{}
}

// table reads a possibly schema-qualified table name at the current position; it returns "" for a subquery, a CTE
// name or, unless a column list may follow the name, a function call.
func (p *tableParser) table(columnList bool) string {
	for p.peek(0).is("only", "lateral") {
		p.pos++
	}
	t := p.peek(0)
	if !t.ident || (!t.quoted && slices.Contains(notAlias, strings.ToLower(t.text))) {
		return ""
	}
	name := identName(t)
	n := 1
	if p.peek(1).text == "." && p.peek(2).ident { //nolint:mnd
		name += "." + identName(p.peek(2)) //nolint:mnd
		n = 3
	}
	if (p.peek(n).text == "(" && !columnList) || p.peek(n).text == "." {
		return ""
	}
	p.pos += n
	if !strings.Contains(name, ".") && slices.Contains(p.ctes, name) {
		return ""
	}
	return name
}

func identName(t sqlToken) string {
	if t.quoted {
		return t.text
	}
	return strings.ToLower(t.text)
}

func (p *tableParser) add(table, cmd string) {
	if table == "" {
		return
	}
	u := tableUse{Table: table, Command: cmd}
	if !slices.Contains(p.uses, u) {
		p.uses = append(p.uses, u)
	}
}

// skipAlias moves past "[AS] alias [(columns)]" after a table.
func (p *tableParser) skipAlias() {
	if p.peek(0).is("as") {
		p.pos++
	}
	t := p.peek(0)
	if t.ident && (t.quoted || !slices.Contains(notAlias, strings.ToLower(t.text))) {
		p.pos++
	}
}

// fromList reads "t1 [alias], t2 [alias] ..." after FROM, USING or a comma.
func (p *tableParser) fromList() {
	for {
		p.add(p.table(false), cmdSelect)
		p.skipAlias()
		if p.peek(0).text != "," {
			return
		}
		p.pos++
	}
}

// ddlTarget reads the table after CREATE/ALTER/DROP/TRUNCATE TABLE, skipping IF [NOT] EXISTS.
func (p *tableParser) ddlTarget(cmd string) {
	for p.peek(0).is("if", "not", "exists", "only") {
		p.pos++
	}
	for {
		p.add(p.table(true), cmd)
		if p.peek(0).text != "," {
			return
		}
		p.pos++
	}
}

// collectCTEs finds the names "WITH [RECURSIVE] a AS (...), b AS [NOT] [MATERIALIZED] (...)" defines.
func (p *tableParser) collectCTEs() {
	for i := range p.toks {
		if !p.toks[i].is("with") && p.toks[i].text != "," {
			continue
		}
		j := i + 1
		if j < len(p.toks) && p.toks[j].is("recursive") {
			j++
		}
		if j+2 >= len(p.toks) || !p.toks[j].ident || !p.toks[j+1].is("as") {
			continue
		}
		if next := p.toks[j+2]; next.text == "(" || next.is("not", "materialized") {
			p.ctes = append(p.ctes, identName(p.toks[j]))
		}
	}
}

// sqlTables returns the tables a statement reads or changes, and how: the target of INSERT, UPDATE, DELETE and
// TRUNCATE, tables that DDL changes, and every table read in FROM, JOIN and USING. Function calls, subqueries, CTE
// names, columns and keywords are left out.
func sqlTables(statement string) []tableUse {
	p := &tableParser{toks: tokenizeSQL(statement)}
	p.collectCTEs()
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		prev := sqlToken{}
		if p.pos > 0 {
			prev = p.toks[p.pos-1]
		}
		p.pos++
		switch {
		case t.is("from") && !prev.is("distinct", "delete") && p.fromIsTable():
			p.fromList()
		case t.is("join"):
			p.add(p.table(false), cmdSelect)
		case t.is("using") && p.peek(0).text != "(":
			p.fromList()
		case t.is("into") && prev.is("insert"):
			p.add(p.table(true), cmdInsert)
		case t.is("into") && prev.is("merge"):
			p.add(p.table(false), cmdUpdate)
		case t.is("update") && !prev.is("do", "for", "key", "no", "on"):
			p.add(p.table(false), cmdUpdate)
		case t.is("from") && prev.is("delete"):
			p.add(p.table(false), cmdDelete)
		case t.is("truncate"):
			if p.peek(0).is("table") {
				p.pos++
			}
			p.ddlTarget(cmdTruncate)
		case t.is("table") && prev.is("create", "alter", "drop", "temp", "temporary", "unlogged", "foreign"):
			p.ddlTarget(cmdDDL)
		case t.is("on") && p.indexStatement():
			p.add(p.table(true), cmdDDL)
		}
	}
	return p.uses
}

// fromIsTable tells FROM that names tables from the FROM of EXTRACT, SUBSTRING, TRIM and similar calls: inside
// parentheses, it names tables only when the parentheses hold a query.
func (p *tableParser) fromIsTable() bool {
	depth := 0
	for i := p.pos - 2; i >= 0; i-- { //nolint:mnd
		switch p.toks[i].text {
		case ")":
			depth++
		case "(":
			if depth == 0 {
				return false
			}
			depth--
		default:
			if depth == 0 && p.toks[i].is("select", "delete", "update") {
				return true
			}
		}
	}
	return false
}

// indexStatement tells the ON of CREATE INDEX ... ON table from other ONs.
func (p *tableParser) indexStatement() bool {
	for i := p.pos - 2; i >= 0; i-- { //nolint:mnd
		if p.toks[i].is("index") {
			return i > 0 && p.toks[i-1].is("create", "unique")
		}
		if p.toks[i].text == "(" || p.toks[i].text == ")" || p.toks[i].is("join", "conflict") {
			return false
		}
	}
	return false
}

// writesTo reports the tables a statement changes, with or without their schema.
func writesTo(statement string) []string {
	var res []string
	for _, u := range sqlTables(statement) {
		if u.Command != cmdSelect {
			res = addUnique(res, u.Table)
		}
	}
	return res
}

// heldTable returns the first table the statement changes that the approval policy lists, or "".
func heldTable(statement string, approvalTables []string) string {
	for _, t := range writesTo(statement) {
		for _, c := range approvalTables {
			if tableMatches(t, c) {
				return t
			}
		}
	}
	return ""
}

// tableMatches tells whether a table a statement names matches a configured "schema.table"; a name without a schema
// matches that table in any schema.
func tableMatches(used, configured string) bool {
	used, configured = strings.ToLower(used), strings.ToLower(configured)
	if used == configured {
		return true
	}
	_, table, ok := strings.Cut(configured, ".")
	return ok && !strings.Contains(used, ".") && used == table
}

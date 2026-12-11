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
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Statement kinds of run_sql.
const (
	sqlRead        = "read"
	sqlWrite       = "write"
	sqlDestructive = "destructive"
	sqlRefused     = "refused"
)

// maxIdentifierLength is PostgreSQL's NAMEDATALEN - 1.
const maxIdentifierLength = 63

// blastRadiusRows is how many rows a DELETE or UPDATE may be expected to touch before it needs a human approval.
const blastRadiusRows = 1000

var (
	identRE           = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	leadingCommentsRE = regexp.MustCompile(`(?s)^\s*(?:/\*.*?\*/\s*|--[^\n]*\n\s*)*`)
	literalRE         = regexp.MustCompile(`'(?:[^']|'')*'`)
	selectStartRE     = regexp.MustCompile(`(?is)^(select|with)\b`)
	explainWriteRE    = regexp.MustCompile(`(?is)\b(insert|update|delete|merge|truncate|drop|alter|create)\b`)
	dmlRE             = regexp.MustCompile(`(?i)\b(insert|update|delete|merge|truncate|drop|alter|create|grant|revoke|copy|vacuum|reindex|cluster|call|do)\b`)
	dropRE            = regexp.MustCompile(`(?i)\bdrop\b`)
	cteDMLRE          = regexp.MustCompile(`(?i)\b(delete|update|merge)\b`)
	whereRE           = regexp.MustCompile(`(?i)\bwhere\b`)
	deleteUpdateRE    = regexp.MustCompile(`(?i)^(delete|update)\b`)
	placeholderRE     = regexp.MustCompile(`\$\d+`)
	traceparentRE     = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

	readFirst  = map[string]bool{"select": true, "with": true, "show": true, "explain": true, "values": true, "table": true}
	writeFirst = map[string]bool{
		"insert": true, "update": true, "delete": true, "create": true, "alter": true, "comment": true, "grant": true, "revoke": true,
	}
	filterKeywords = map[string]bool{
		"and": true, "or": true, "not": true, "is": true, "null": true, "true": true, "false": true, "any": true, "all": true,
		"like": true, "ilike": true, "in": true, "between": true, "array": true,
	}
)

func stripComments(q string) string {
	return strings.TrimSpace(leadingCommentsRE.ReplaceAllString(q, ""))
}

func maskLiterals(q string) string {
	return literalRE.ReplaceAllString(q, "''")
}

// classify returns the kind of a run_sql statement, why, and the statement without leading comments and trailing ";".
func classify(statement string) (string, string, string) {
	q := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(stripComments(statement)), ";"))
	masked := maskLiterals(q)
	if q == "" {
		return sqlRefused, "empty statement", q
	}
	if strings.Contains(masked, ";") {
		return sqlRefused, "one statement per call", q
	}
	first := strings.ToLower(strings.Fields(masked)[0])
	switch {
	case readFirst[first] && !dmlRE.MatchString(masked):
		return sqlRead, "read-only statement", q
	case first == "drop" || first == "truncate":
		return sqlDestructive, strings.ToUpper(first) + " removes data", q
	case first == "alter" && dropRE.MatchString(masked):
		return sqlDestructive, "ALTER ... DROP removes a column, constraint or object", q
	}
	if m := cteDMLRE.FindStringSubmatch(masked); first == "with" && m != nil {
		return sqlDestructive, strings.ToUpper(m[1]) + " inside a CTE", q
	}
	if (first == "delete" || first == "update") && !whereRE.MatchString(masked) {
		return sqlDestructive, strings.ToUpper(first) + " without WHERE touches every row", q
	}
	if writeFirst[first] {
		return sqlWrite, "write statement", q
	}
	return sqlRefused, strings.ToUpper(first) + " is not supported by run_sql", q
}

// singleSelect checks that explain gets one read-only SELECT and turns %s placeholders into $n.
func singleSelect(query string) (string, error) {
	q := strings.TrimSpace(strings.TrimRight(strings.TrimRightFunc(stripComments(query), isSpace), ";"))
	if !selectStartRE.MatchString(q) {
		return "", errors.New("only a single SELECT statement can be explained")
	}
	masked := maskLiterals(q)
	if explainWriteRE.MatchString(masked) {
		return "", errors.New("only read-only queries can be explained")
	}
	if strings.Contains(masked, ";") {
		return "", errors.New("multiple statements are not allowed")
	}
	for n := 1; strings.Contains(q, "%s"); n++ {
		q = strings.Replace(q, "%s", "$"+strconv.Itoa(n), 1)
	}
	return q, nil
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v'
}

func explainStatement(q string) string {
	if placeholderRE.MatchString(q) {
		return "EXPLAIN (FORMAT JSON, GENERIC_PLAN) " + q
	}
	return "EXPLAIN (FORMAT JSON) " + q
}

// parsePlan returns the first plan of EXPLAIN (FORMAT JSON) output.
func parsePlan(text string) (map[string]any, error) {
	var plans []map[string]any
	err := json.Unmarshal([]byte(text), &plans)
	if err != nil {
		return nil, fmt.Errorf("unexpected EXPLAIN output: %w", err)
	}
	if len(plans) == 0 {
		return nil, errors.New("empty EXPLAIN output")
	}
	return plans[0], nil
}

func planNode(root map[string]any) map[string]any {
	n, _ := root["Plan"].(map[string]any)
	return n
}

func planRows(node map[string]any) float64 {
	f, _ := node["Plan Rows"].(float64)
	return f
}

func children(node map[string]any) []map[string]any {
	list, _ := node["Plans"].([]any)
	res := make([]map[string]any, 0, len(list))
	for _, c := range list {
		if m, ok := c.(map[string]any); ok {
			res = append(res, m)
		}
	}
	return res
}

// estimatedRows is the planner's row estimate of a DELETE or UPDATE: the rows its top node's input produces.
func estimatedRows(root map[string]any) int64 {
	top := planNode(root)
	kids := children(top)
	if len(kids) == 0 {
		return int64(planRows(top))
	}
	var m float64
	for _, c := range kids {
		m = max(m, planRows(c))
	}
	return int64(m)
}

type seqScan struct {
	Relation  string
	Qualified string
	PlanRows  float64
	Filter    any
}

// seqScans lists the plan's sequential scans and suggests an index on the first filtered one.
func seqScans(root map[string]any) ([]seqScan, map[string]any) {
	var scans []seqScan
	var suggested map[string]any
	var walk func(n map[string]any)
	walk = func(n map[string]any) {
		if n["Node Type"] == "Seq Scan" {
			rel, _ := n["Relation Name"].(string)
			qualified := rel
			if schema, _ := n["Schema"].(string); schema != "" {
				qualified = schema + "." + rel
			}
			scans = append(scans, seqScan{Relation: rel, Qualified: qualified, PlanRows: planRows(n), Filter: n["Filter"]})
			if f, _ := n["Filter"].(string); suggested == nil && f != "" {
				if col := filterColumn(f); col != "" {
					suggested = map[string]any{"table": rel, "column": col}
				}
			}
		}
		for _, c := range children(n) {
			walk(c)
		}
	}
	if top := planNode(root); top != nil {
		walk(top)
	}
	return scans, suggested
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// filterColumn returns the first column a plan filter compares, skipping casts, functions, parameters and keywords.
func filterColumn(filter string) string {
	s := maskLiterals(filter)
	word := func(i int) int {
		j := i
		for j < len(s) && isWordByte(s[j]) {
			j++
		}
		return j
	}
	notCall := func(j int) bool {
		k := j
		for k < len(s) && isSpace(rune(s[k])) {
			k++
		}
		return k == len(s) || s[k] != '('
	}
	for i := 0; i < len(s); {
		if !isIdentStart(s[i]) || i > 0 && (isWordByte(s[i-1]) || strings.IndexByte(":.$", s[i-1]) >= 0) {
			i++
			continue
		}
		col, end := "", 0
		if j := word(i); j < len(s) && s[j] == '.' && j+1 < len(s) && isIdentStart(s[j+1]) {
			if k := word(j + 1); notCall(k) {
				col, end = s[j+1:k], k
			}
		}
		if col == "" {
			if j := word(i); notCall(j) {
				col, end = s[i:j], j
			}
		}
		if col == "" {
			i++
			continue
		}
		if !filterKeywords[strings.ToLower(col)] {
			return col
		}
		i = end
	}
	return ""
}

// sqlComment is the sqlcommenter prefix of statements governance runs for an agent.
func sqlComment(tags ...[2]string) string {
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		parts = append(parts, t[0]+"='"+quoteValue(t[1])+"'")
	}
	return "/* " + strings.Join(parts, ",") + " */ "
}

// quoteValue percent-encodes everything but unreserved characters and "@", so e-mail addresses stay readable in QAN.
func quoteValue(v string) string {
	return strings.NewReplacer("+", "%20", "%40", "@").Replace(url.QueryEscape(v))
}

// unquoteValue decodes a percent-encoded tag value; "+" stays, as quoteValue and sqlcommenter encode a space as %20.
func unquoteValue(v string) string {
	d, err := url.PathUnescape(v)
	if err != nil {
		return v
	}
	return d
}

func indexName(table, column string) string {
	name := "idx_" + table + "_" + column
	if len(name) > maxIdentifierLength {
		name = name[:maxIdentifierLength]
	}
	return name
}

// pgTextArray is a text[] literal of values.
func pgTextArray(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
	}
	return "{" + strings.Join(quoted, ",") + "}"
}

// withCredentials replaces the user of a PostgreSQL URL DSN.
func withCredentials(dsn, user, password string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", errors.New("failed to parse the service DSN")
	}
	if password == "" {
		u.User = url.User(user)
	} else {
		u.User = url.UserPassword(user, password)
	}
	return u.String(), nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

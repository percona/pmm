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
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pythonGuard holds what the PoC's governance/pg.py answered for the same inputs.
type pythonGuard struct {
	Classify     [][4]string `json:"classify"`
	SingleSelect [][3]string `json:"single_select"`
	FilterColumn [][2]string `json:"filter_column"`
}

func loadPythonGuard(t *testing.T) pythonGuard {
	t.Helper()
	b, err := os.ReadFile("testdata/sqlguard_python.json")
	require.NoError(t, err)
	var g pythonGuard
	require.NoError(t, json.Unmarshal(b, &g))
	return g
}

func TestClassifyMatchesPython(t *testing.T) {
	t.Parallel()
	g := loadPythonGuard(t)
	require.NotEmpty(t, g.Classify)
	for _, c := range g.Classify {
		kind, reason, q := classify(c[0])
		assert.Equal(t, [3]string{c[1], c[2], c[3]}, [3]string{kind, reason, q}, "classify(%q)", c[0])
	}
}

func TestSingleSelectMatchesPython(t *testing.T) {
	t.Parallel()
	g := loadPythonGuard(t)
	require.NotEmpty(t, g.SingleSelect)
	for _, c := range g.SingleSelect {
		q, err := singleSelect(c[0])
		if c[2] != "" {
			require.EqualError(t, err, c[2], "singleSelect(%q)", c[0])
			continue
		}
		require.NoError(t, err, "singleSelect(%q)", c[0])
		assert.Equal(t, c[1], q, "singleSelect(%q)", c[0])
	}
}

func TestFilterColumnMatchesPython(t *testing.T) {
	t.Parallel()
	g := loadPythonGuard(t)
	require.NotEmpty(t, g.FilterColumn)
	for _, c := range g.FilterColumn {
		assert.Equal(t, c[1], filterColumn(c[0]), "filterColumn(%q)", c[0])
	}
}

func TestExplainStatement(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "EXPLAIN (FORMAT JSON) SELECT 1", explainStatement("SELECT 1"))
	assert.Equal(t, "EXPLAIN (FORMAT JSON, GENERIC_PLAN) SELECT b FROM t WHERE a = $1",
		explainStatement("SELECT b FROM t WHERE a = $1"))
}

const testPlan = `[{"Plan": {"Node Type": "Limit", "Plan Rows": 10, "Total Cost": 123.5, "Plans": [
	{"Node Type": "Sort", "Plan Rows": 2500, "Plans": [
		{"Node Type": "Hash Join", "Plan Rows": 2500, "Plans": [
			{"Node Type": "Seq Scan", "Relation Name": "orders", "Schema": "public", "Plan Rows": 2500,
			 "Filter": "((status)::text = 'new'::text)"},
			{"Node Type": "Seq Scan", "Relation Name": "customers", "Plan Rows": 100}
		]}
	]}
]}}]`

func TestSeqScans(t *testing.T) {
	t.Parallel()
	root, err := parsePlan(testPlan)
	require.NoError(t, err)

	scans, suggested := seqScans(root)
	assert.Equal(t, []seqScan{
		{Relation: "orders", Qualified: "public.orders", PlanRows: 2500, Filter: "((status)::text = 'new'::text)"},
		{Relation: "customers", Qualified: "customers", PlanRows: 100},
	}, scans)
	assert.Equal(t, map[string]any{"table": "orders", "column": "status"}, suggested)
	assert.InDelta(t, 123.5, planNode(root)["Total Cost"], 0)

	_, err = parsePlan("not json")
	require.Error(t, err)
	_, err = parsePlan("[]")
	require.EqualError(t, err, "empty EXPLAIN output")
}

func TestEstimatedRows(t *testing.T) {
	t.Parallel()
	root, err := parsePlan(`[{"Plan": {"Node Type": "ModifyTable", "Plan Rows": 0, "Plans": [
		{"Node Type": "Seq Scan", "Plan Rows": 4200}]}}]`)
	require.NoError(t, err)
	assert.Equal(t, int64(4200), estimatedRows(root))

	root, err = parsePlan(`[{"Plan": {"Node Type": "Result", "Plan Rows": 7}}]`)
	require.NoError(t, err)
	assert.Equal(t, int64(7), estimatedRows(root))
}

func TestSQLComment(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/* agent='coding-agent',tool='run_sql',prompt_version='v1' */ ",
		sqlComment([2]string{"agent", "coding-agent"}, [2]string{"tool", "run_sql"}, [2]string{"prompt_version", "v1"}))
	assert.Equal(t, "/* a='x%20y%2Bz%27%2A%2F~._-' */ ", sqlComment([2]string{"a", "x y+z'*/~._-"}))
	assert.Equal(t, "/* user='grace.kim@pinecrest.example' */ ", sqlComment([2]string{"user", "grace.kim@pinecrest.example"}))
	for _, v := range []string{"grace.kim@pinecrest.example", "a+b@x.example", "x y'*/~._-%"} {
		assert.Equal(t, v, parseComments(sqlComment([2]string{"user", v}))["user"])
	}
	assert.Equal(t, "grace.kim@pinecrest.example", unquoteValue("grace.kim%40pinecrest.example"))
	assert.Equal(t, "a+b", unquoteValue("a+b"))
	assert.Equal(t, "100%", unquoteValue("100%"), "a value that is not encoded stays as it is")
	assert.True(t, traceparentRE.MatchString("00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"))
	assert.False(t, traceparentRE.MatchString("00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01' */ DROP"))
}

func TestIdentifiers(t *testing.T) {
	t.Parallel()
	assert.True(t, identRE.MatchString("orders"))
	assert.True(t, identRE.MatchString("_x9"))
	assert.False(t, identRE.MatchString("9x"))
	assert.False(t, identRE.MatchString(`orders"; DROP TABLE t; --`))
	assert.False(t, identRE.MatchString("public.orders"))

	assert.Equal(t, "idx_orders_customer_id", indexName("orders", "customer_id"))
	long := indexName("t234567890123456789012345678901234567890", "c234567890123456789012345678901234567890")
	assert.Len(t, long, 63)

	assert.Equal(t, `CREATE INDEX CONCURRENTLY IF NOT EXISTS "idx_Orders_id" ON "Orders" ("id")`,
		createIndexStatement("idx_Orders_id", "Orders", "id"))
	assert.Equal(t, `{"agent_a","we\"ird\\"}`, pgTextArray([]string{"agent_a", `we"ird\`}))
	assert.Equal(t, "{}", pgTextArray(nil))
}

func TestWithCredentials(t *testing.T) {
	t.Parallel()
	dsn, err := withCredentials("postgres://pmm:secret@db:5432/shop?connect_timeout=1&sslmode=verify-ca&"+
		"sslrootcert={{.TextFiles.caFilePlaceholder}}", "agent_coding_agent", "p@ss:w/rd")
	require.NoError(t, err)
	assert.Equal(t, "postgres://agent_coding_agent:p%40ss%3Aw%2Frd@db:5432/shop?connect_timeout=1&sslmode=verify-ca&"+
		"sslrootcert={{.TextFiles.caFilePlaceholder}}", dsn)

	dsn, err = withCredentials("postgres:///shop?host=%2Fvar%2Frun%2Fpostgresql&sslmode=disable", "gov", "")
	require.NoError(t, err)
	assert.Equal(t, "postgres://gov@/shop?host=%2Fvar%2Frun%2Fpostgresql&sslmode=disable", dsn)
}

func TestResultStrings(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ok: role agent_x LOGIN", roleLoginResult("agent_x", true, 3))
	assert.Equal(t, "ok: role agent_x NOLOGIN, 2 session(s) terminated", roleLoginResult("agent_x", false, 2))
	assert.Equal(t, "first", firstLine("  first\nsecond"))
	assert.Equal(t, "añ", truncateRunes("añb", 2))
}

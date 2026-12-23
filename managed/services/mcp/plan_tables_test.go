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
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noteExpect is what resolving one Task 1 fixture must give.
type noteExpect struct {
	resolved   []string
	unresolved []string
}

// fixtureExpectations are written from Task 1's recorded findings, per case.
// Format 2 differs from format 1 only in the name of the union.
var fixtureExpectations = map[string]noteExpect{
	"single":              {resolved: []string{"shop.orders"}},
	"join-no-aliases":     {resolved: []string{"shop.orders", "shop.customers"}},
	"join-aliases":        {resolved: []string{"shop.orders", "shop.customers"}},
	"schema-qualified":    {resolved: []string{"shop.orders"}},
	"subquery-where":      {resolved: []string{"shop.orders", "shop.customers"}},
	"alias-shadows-table": {resolved: []string{"shop.a", "shop.b"}},
	"derived-table":       {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"d"}},
	"cte":                 {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"t"}},
	"cte-shadows-table":   {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"orders"}},
	"union":               {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"<union1,2>"}},
	// The masking cases: unaliased select-list expressions and literals.
	"exists-literal": {resolved: []string{"shop.orders", "shop.customers"}},
	// MAX(id) over idx_region is read from the index at optimization, so customers is not in the plan.
	"scalar-subquery-literal": {resolved: []string{"shop.orders"}},
	"select-list-constants":   {resolved: []string{"shop.orders"}},
	"case-ifnull":             {resolved: []string{"shop.orders", "shop.customers"}},
	"derived-constants":       {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"d"}},
	"cte-constants":           {resolved: []string{"shop.orders", "shop.customers"}, unresolved: []string{"t"}},
	"where-from-word":         {resolved: []string{"shop.orders"}},
}

var fixtureName = regexp.MustCompile(`^(?:mysql|ps)-(5\.7|8\.0|8\.4-v2|8\.4)-(.+)\.json$`)

func refStrings(refs []tableRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.database + "." + r.name
	}
	return out
}

func TestPlanTablesFixtures(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/explain/*.json")
	require.NoError(t, err)
	require.Len(t, files, 130)

	for _, file := range files {
		m := fixtureName.FindStringSubmatch(filepath.Base(file))
		require.NotNil(t, m, file)
		version, name := m[1], m[2]
		want, ok := fixtureExpectations[name]
		require.True(t, ok, "no expectation for case %s", name)
		if version == "8.4-v2" && name == "union" {
			want.unresolved = []string{"<union temporary>"}
		}

		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			plan, err := os.ReadFile(file)
			require.NoError(t, err)
			tables, err := planTables(plan)
			require.NoError(t, err)
			resolved, unresolved := resolveTables(tables, aliasMap(plan), "shop")
			assert.ElementsMatch(t, want.resolved, refStrings(resolved))
			assert.ElementsMatch(t, want.unresolved, unresolved)
		})
	}
}

// TestStatementTablesMariaDBFixtures reads the tables of MariaDB's plans, which name them by alias, without a schema or
// Note 1003, from the statement of each.
func TestStatementTablesMariaDBFixtures(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/explain/mariadb/*.json")
	require.NoError(t, err)
	require.Len(t, files, len(fixtureExpectations))

	for _, file := range files {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "mariadb-11.4-"), ".json")
		want, ok := fixtureExpectations[name]
		require.True(t, ok, "no expectation for case %s", name)
		if len(want.unresolved) > 0 && name != "union" {
			want.unresolved = []string{"<derived2>"}
		}
		if name == "scalar-subquery-literal" {
			// The plan leaves customers out; the statement names it.
			want.resolved = []string{"shop.orders", "shop.customers"}
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plan, err := os.ReadFile(file)
			require.NoError(t, err)
			statement, err := os.ReadFile(filepath.Join("testdata", "explain", name+".sql"))
			require.NoError(t, err)
			assert.Empty(t, aliasMap(plan))
			tables, err := planTables(plan)
			require.NoError(t, err)
			aliases := statementTables(string(statement))
			resolved, unresolved := resolveTables(tables, aliases, "shop")
			assert.ElementsMatch(t, want.resolved, refStrings(addStatementTables(resolved, aliases, "shop")))
			assert.ElementsMatch(t, want.unresolved, unresolved)
		})
	}
}

// TestPlanTablesDMLFixtures resolves the format 1 plans in testdata/explain/dml, written in the shape MySQL 8.0
// returns for UPDATE shop.orders SET status = 'paid' WHERE id = 1 and DELETE FROM shop.orders WHERE id = 1, which
// name the table without its schema.
func TestPlanTablesDMLFixtures(t *testing.T) {
	t.Parallel()

	for _, file := range []string{"mysql-8.0-update.json", "mysql-8.0-delete.json"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()

			plan, err := os.ReadFile(filepath.Join("testdata", "explain", "dml", file))
			require.NoError(t, err)
			tables, err := planTables(plan)
			require.NoError(t, err)
			resolved, unresolved := resolveTables(tables, aliasMap(plan), "db")
			assert.Equal(t, []tableRef{{database: "shop", name: "orders"}}, resolved)
			assert.Empty(t, unresolved)
		})
	}
}

// TestAliasMapAliasShadowsTable reads the alias-shadows-table fixtures, where alias b is table a and alias a is table b,
// so a map that swaps them fails here while the resolved table set stays the same.
func TestAliasMapAliasShadowsTable(t *testing.T) {
	t.Parallel()

	// Format 1 only: format 2 names each table itself, with no note to map.
	files, err := filepath.Glob("testdata/explain/*-?.?-alias-shadows-table.json")
	require.NoError(t, err)
	require.Len(t, files, 6)

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			plan, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.Equal(t, map[string][]tableRef{
				"b": {{database: "shop", name: "a"}},
				"a": {{database: "shop", name: "b"}},
			}, aliasMap(plan))
		})
	}
}

func TestPlanTablesCTEShadowsTableKeepsBothEntries(t *testing.T) {
	t.Parallel()

	plan, err := os.ReadFile("testdata/explain/mysql-8.0-cte-shadows-table.json")
	require.NoError(t, err)
	tables, err := planTables(plan)
	require.NoError(t, err)

	var orders []planTable
	for _, tb := range tables {
		if tb.Name == "orders" {
			orders = append(orders, tb)
		}
	}
	require.Len(t, orders, 2)
	assert.NotEqual(t, orders[0].Derived, orders[1].Derived)
}

func TestPlanTablesFormat2(t *testing.T) {
	t.Parallel()

	plan, err := os.ReadFile("testdata/explain/mysql-8.4-v2-join-aliases.json")
	require.NoError(t, err)
	tables, err := planTables(plan)
	require.NoError(t, err)
	assert.Equal(t, []planTable{
		{Schema: "shop", Name: "customers"},
		{Schema: "shop", Name: "orders"},
	}, tables)
}

func TestPlanTablesRejectsNonJSON(t *testing.T) {
	t.Parallel()

	_, err := planTables([]byte("x"))
	require.Error(t, err)
}

func notePlan(t *testing.T, message string) []byte {
	t.Helper()

	plan, err := json.Marshal(map[string]any{
		"query_block": map[string]any{"select_id": 1},
		"warnings":    []map[string]any{{"Level": "Note", "Code": 1003, "Message": message}},
	})
	require.NoError(t, err)
	return plan
}

func TestAliasMap(t *testing.T) {
	t.Parallel()

	o := tableRef{database: "shop", name: "orders"}
	c := tableRef{database: "shop", name: "customers"}

	tests := []struct {
		name string
		plan []byte
		want map[string][]tableRef
	}{
		{
			name: "backquoted with alias",
			plan: notePlan(t, "/* select#1 */ select `shop`.`o`.`id` AS `id` from `shop`.`orders` `o` join `shop`.`customers` `c` where (`shop`.`o`.`cid` = `shop`.`c`.`id`)"),
			want: map[string][]tableRef{"o": {o}, "c": {c}},
		},
		{
			name: "backquoted without alias",
			plan: notePlan(t, "/* select#1 */ select `shop`.`orders`.`id` AS `id` from `shop`.`orders` join `shop`.`customers` where 1"),
			want: map[string][]tableRef{"orders": {o}, "customers": {c}},
		},
		{
			name: "partition selection before the alias",
			plan: notePlan(t, "/* select#1 */ select `shop`.`o`.`id` AS `id` from `shop`.`orders` PARTITION (`p0`,`p1`) `o` join `shop`.`customers` PARTITION (`p2`) where 1"),
			want: map[string][]tableRef{"o": {o}, "customers": {c}},
		},
		{
			name: "alias shadows another table name",
			plan: notePlan(t, "select 1 from `shop`.`a` `b` join `shop`.`b` `a`"),
			want: map[string][]tableRef{
				"b": {{database: "shop", name: "a"}},
				"a": {{database: "shop", name: "b"}},
			},
		},
		{
			name: "straight join",
			plan: notePlan(t, "/* select#1 */ select `shop`.`o`.`id` AS `id` from `shop`.`orders` `o` straight_join `shop`.`customers` `c` where (`shop`.`o`.`cid` = `shop`.`c`.`id`)"),
			want: map[string][]tableRef{"o": {o}, "c": {c}},
		},
		{
			name: "semi join",
			plan: notePlan(t, "select 1 from `shop`.`customers` semi join (`shop`.`orders`) where 1"),
			want: map[string][]tableRef{"customers": {c}, "orders": {o}},
		},
		{
			name: "derived table select",
			plan: notePlan(t, "select `d`.`x` from (/* select#2 */ select 1 from `shop`.`orders` group by 1) `d` join `shop`.`customers` `c`"),
			want: map[string][]tableRef{"orders": {o}, "c": {c}},
		},
		{
			name: "cte name is never an entry",
			plan: notePlan(t, "with `t` as (/* select#2 */ select 1 from `shop`.`orders`) /* select#1 */ select 1 from `t` join `shop`.`customers` `c`"),
			want: map[string][]tableRef{"orders": {o}, "c": {c}},
		},
		{
			name: "no note",
			plan: []byte(`{"query_block":{"select_id":1},"warnings":[]}`),
			want: map[string][]tableRef{},
		},
		{
			name: "no warnings key",
			plan: []byte(`{"query_block":{"select_id":1}}`),
			want: map[string][]tableRef{},
		},
		{
			name: "other warning code",
			plan: []byte(`{"warnings":[{"Level":"Warning","Code":1235,"Message":"from ` + "`shop`.`orders`" + `"}]}`),
			want: map[string][]tableRef{},
		},
		{
			name: "string literal",
			plan: notePlan(t, "select 1 from `shop`.`orders` where `note` = 'from secret_t s join other_t'"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "double dash comment",
			plan: notePlan(t, "select 1 from `shop`.`orders` -- from `shop`.`secret` `s`\n where 1"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "hash comment",
			plan: notePlan(t, "select 1 from `shop`.`orders` # join `shop`.`secret` `s`\n where 1"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "quote in hash comment",
			plan: notePlan(t, "select 1 from `shop`.`orders` # it's\n where `x` = 'from `shop`.`secret` `s`'"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "misread string boundary inside a backquoted identifier",
			plan: notePlan(t, "select 'it\\'s' AS `a`,`shop`.`o`.`we'ird` AS `from`,'secret_t' AS `z` from `shop`.`orders` `o`"),
			want: map[string][]tableRef{},
		},
		{
			name: "alias reused for two tables",
			plan: notePlan(t, "select 1 from `shop`.`orders` `t` semi join (`shop`.`customers` `t`)"),
			want: map[string][]tableRef{"t": {o, c}},
		},
		{
			name: "same table under the same key twice",
			plan: notePlan(t, "select 1 from `shop`.`orders` `t` join `shop`.`orders` `t`"),
			want: map[string][]tableRef{"t": {o}},
		},
		{
			name: "block comment",
			plan: notePlan(t, "select 1 from `shop`.`orders` /* join `shop`.`secret` `s` */ where 1"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "update",
			plan: notePlan(t, "update `shop`.`orders` set `shop`.`orders`.`status` = 'paid' where (`shop`.`orders`.`id` = 1)"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "update with options and an alias",
			plan: notePlan(t, "update low_priority ignore `shop`.`orders` `o` set `shop`.`o`.`status` = 'paid' where (`shop`.`o`.`id` = 1)"),
			want: map[string][]tableRef{"o": {o}},
		},
		{
			name: "multi-table update",
			plan: notePlan(t, "update `shop`.`orders` `o` join `shop`.`customers` `c` set `shop`.`o`.`status` = 'paid' "+
				"where ((`shop`.`o`.`customer_id` = `shop`.`c`.`id`) and (`shop`.`c`.`region` = 'eu'))"),
			want: map[string][]tableRef{"o": {o}, "c": {c}},
		},
		{
			name: "update with a subquery",
			plan: notePlan(t, "update `shop`.`orders` set `shop`.`orders`.`status` = 'paid' where `shop`.`orders`.`customer_id` in "+
				"(/* select#2 */ select `shop`.`c`.`id` from `shop`.`customers` `c` where (`shop`.`c`.`region` = 'eu'))"),
			want: map[string][]tableRef{"orders": {o}, "c": {c}},
		},
		{
			name: "insert select",
			plan: notePlan(t, "insert into `shop`.`orders` (`shop`.`orders`.`id`,`shop`.`orders`.`customer_id`) "+
				"/* select#1 */ select (`shop`.`customers`.`id` + 100) AS `id + 100`,`shop`.`customers`.`id` AS `id` "+
				"from `shop`.`customers` where (`shop`.`customers`.`region` = 'eu')"),
			want: map[string][]tableRef{"orders": {o}, "customers": {c}},
		},
		{
			name: "replace select",
			plan: notePlan(t, "replace into `shop`.`orders` /* select#1 */ select `shop`.`c`.`id` AS `id` from `shop`.`customers` `c`"),
			want: map[string][]tableRef{"orders": {o}, "c": {c}},
		},
		{
			name: "insert values on duplicate key update",
			plan: notePlan(t, "insert ignore into `shop`.`orders` (`shop`.`orders`.`id`,`shop`.`orders`.`total`) values (1,10.00) "+
				"on duplicate key update `total` = (`shop`.`orders`.`total` + 1)"),
			want: map[string][]tableRef{"orders": {o}},
		},
		{
			name: "locking clause",
			plan: notePlan(t, "/* select#1 */ select `shop`.`o`.`id` AS `id` from `shop`.`orders` `o` for update of `o` skip locked"),
			want: map[string][]tableRef{"o": {o}},
		},
		{
			name: "into of a select",
			plan: notePlan(t, "/* select#1 */ select `shop`.`o`.`id` AS `id` from `shop`.`orders` `o` into outfile 'x'"),
			want: map[string][]tableRef{"o": {o}},
		},
		{
			name: "from of a function",
			plan: notePlan(t, "/* select#1 */ select extract(year from `o`.`created`) AS `y` from `shop`.`orders` `o` "+
				"where ((trim(leading 'x' from `o`.`note`) = 'y') and exists(/* select#2 */ select 1 from `shop`.`customers` `c`))"),
			want: map[string][]tableRef{"o": {o}, "c": {c}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, aliasMap(tc.plan))
		})
	}
}

// TestStatementTables reads statements as applications write them, with unquoted names, AS and comma lists.
func TestStatementTables(t *testing.T) {
	t.Parallel()

	o, c := tableRef{name: "orders"}, tableRef{name: "customers"}
	for _, tc := range []struct {
		name      string
		statement string
		want      map[string][]tableRef
	}{
		{"no alias", "SELECT id FROM orders WHERE id = 1", map[string][]tableRef{"orders": {o}}},
		{"aliases", "SELECT 1 FROM orders o JOIN shop.customers AS c ON c.id = o.cid", map[string][]tableRef{"o": {o}, "c": {{database: "shop", name: "customers"}}}},
		{"left join", "SELECT 1 FROM orders LEFT JOIN customers USING (id)", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"comma list", "SELECT o.a, c.b FROM orders o, customers c WHERE o.cid = c.id ORDER BY o.a, c.b", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"parenthesized list", "SELECT 1 FROM (orders o, customers c)", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"list with a derived table", "SELECT 1 FROM (SELECT id, cid FROM orders) d, customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"index hint", "SELECT 1 FROM orders FORCE INDEX (a, b), customers c", map[string][]tableRef{"orders": {o}, "c": {c}}},
		{"index hint for join", "SELECT 1 FROM orders o FORCE INDEX FOR JOIN (a, b), customers c", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"key hint for join", "SELECT 1 FROM orders o USE KEY FOR JOIN (a) JOIN customers c", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"index hint for order by", "SELECT 1 FROM orders IGNORE INDEX FOR ORDER BY (a), customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"index hint for group by", "SELECT 1 FROM orders FORCE KEY FOR GROUP BY (`a`), customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{
			"several index hints", "SELECT 1 FROM orders USE INDEX () IGNORE INDEX FOR JOIN (a) USE INDEX FOR ORDER BY (b), customers FOR UPDATE",
			map[string][]tableRef{"orders": {o}, "customers": {c}},
		},
		{"index hint in an update", "UPDATE orders o FORCE INDEX FOR JOIN (a), customers c SET o.a = 1", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"function arguments", "SELECT 1 FROM orders o WHERE COALESCE(o.a, o.b) IN (o.c, o.d)", map[string][]tableRef{"o": {o}}},
		{"option of a select", "SELECT STRAIGHT_JOIN o.id FROM orders o", map[string][]tableRef{"o": {o}}},
		{"straight join", "SELECT 1 FROM orders STRAIGHT_JOIN customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"union", "SELECT 1 FROM orders UNION ALL SELECT 2 FROM customers LIMIT 1", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"delete", "DELETE FROM orders WHERE id = 1", map[string][]tableRef{"orders": {o}}},
		{"delete using", "DELETE FROM o USING orders o JOIN customers c ON c.id = o.id", map[string][]tableRef{"o": {o}, "c": {c}}},
		{
			"delete several using", "DELETE LOW_PRIORITY QUICK IGNORE FROM o.*, shop.c.* USING orders AS o, customers AS c WHERE c.id = o.id",
			map[string][]tableRef{"o": {o}, "c": {c}},
		},
		{"delete using a join with using", "DELETE FROM o USING orders o JOIN customers c USING (id)", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"pmm-agent's select for a delete using", "SELECT 1 FROM o USING orders o JOIN customers c", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"delete from a join with using", "DELETE o FROM orders o JOIN customers c USING (id)", map[string][]tableRef{"o": {o}, "c": {c}}},
		{
			"delete with a subquery with using", "DELETE FROM orders WHERE id IN (SELECT 1 FROM customers c JOIN archive USING (id))",
			map[string][]tableRef{"orders": {o}, "c": {c}, "archive": {{name: "archive"}}},
		},
		{"update list", "UPDATE orders o, customers c SET o.a = 1, c.b = 2 WHERE o.cid = c.id", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"insert with columns", "INSERT INTO orders (id, a) SELECT id, a FROM customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"dual", "SELECT 1 FROM DUAL", map[string][]tableRef{}},
		{"table function", "SELECT 1 FROM orders o, JSON_TABLE(o.doc, '$[*]' COLUMNS (id INT PATH '$')) j", map[string][]tableRef{"o": {o}}},
		{"double-quoted string", `SELECT 1 FROM orders WHERE a = "x" AND b = 'from customers'`, map[string][]tableRef{"orders": {o}}},
		{"names in double quotes", `SELECT "o"."id" FROM "orders" "o" JOIN "shop"."customers" AS "c" WHERE "o"."a" = 'x'`, map[string][]tableRef{
			"o": {o}, "c": {{database: "shop", name: "customers"}},
		}},
		{"doubled quotes in a name", `SELECT 1 FROM "or""ders", "customers"`, map[string][]tableRef{`or"ders`: {{name: `or"ders`}}, "customers": {c}}},
		{"backslash in double quotes", `SELECT 1 FROM "or\ders" JOIN customers`, map[string][]tableRef{"customers": {c}}},
		{"names in backticks", "SELECT 1 FROM `shop`.`or``ders` `o` JOIN `customers`", map[string][]tableRef{
			"o": {{database: "shop", name: "or`ders"}}, "customers": {c},
		}},
		{"unclosed backtick", "SELECT 1 FROM `orders WHERE a = 'x'", map[string][]tableRef{}},
		{"other alphabets", "SELECT 1 FROM commandé c JOIN straße1 s JOIN 注文", map[string][]tableRef{
			"c": {{name: "commandé"}}, "s": {{name: "straße1"}}, "注文": {{name: "注文"}},
		}},
		{"names with leading digits", "SELECT 1.5, 1e3 FROM 2fa_codes JOIN 3rd.4th x WHERE a = 5", map[string][]tableRef{
			"2fa_codes": {{name: "2fa_codes"}}, "x": {{database: "3rd", name: "4th"}},
		}},
		{"reserved word after a dot", "SELECT 1 FROM shop.table t", map[string][]tableRef{"t": {{database: "shop", name: "table"}}}},
		{"line comments", "SELECT o.id -- it's the newest\nFROM orders o # join secret s\nJOIN customers c", map[string][]tableRef{"o": {o}, "c": {c}}},
		{"reused alias", "SELECT 1 FROM orders t UNION SELECT 1 FROM customers t", map[string][]tableRef{"t": {o, c}}},
		{"join after a FOR clause", "SELECT 1 FROM orders FOR SYSTEM_TIME AS OF TIMESTAMP '2026-01-01' JOIN customers c", map[string][]tableRef{"orders": {o}, "c": {c}}},
		{"insert without into", "INSERT IGNORE orders SELECT id FROM customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"replace select", "REPLACE INTO orders SELECT REPLACE(name, 'a', 'b') FROM customers", map[string][]tableRef{"orders": {o}, "customers": {c}}},
		{"with in a derived table", "SELECT 1 FROM (WITH t AS (SELECT id FROM orders) SELECT * FROM t) d", map[string][]tableRef{"orders": {o}}},
		{"with in a subquery", "SELECT 1 FROM customers WHERE id IN (WITH t (a, b) AS (SELECT 1, 2 FROM orders), u AS (SELECT a FROM t) SELECT a FROM u)", map[string][]tableRef{
			"customers": {c}, "orders": {o},
		}},
		{"cte named after its table", "SELECT 1 FROM (WITH orders AS (SELECT id FROM orders) SELECT * FROM orders) d", map[string][]tableRef{"orders": {o}}},
		{"cte outside its subquery", "SELECT 1 FROM (WITH orders AS (SELECT id FROM customers) SELECT * FROM orders) d JOIN orders o", map[string][]tableRef{"customers": {c}, "o": {o}}},
		{"recursive cte", "SELECT 1 FROM (WITH RECURSIVE t AS (SELECT id FROM orders UNION ALL SELECT id FROM t) SELECT * FROM t) d", map[string][]tableRef{"orders": {o}}},
		{"rows of a VALUES", "SELECT 1 FROM (VALUES (1), (2)) v JOIN orders o", map[string][]tableRef{"o": {o}}},
		{"empty", "", map[string][]tableRef{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, statementTables(tc.statement))
		})
	}
}

func TestAliasMapNoNoteLeavesFormat1Unresolved(t *testing.T) {
	t.Parallel()

	plan := []byte(`{"query_block":{"select_id":1,"table":{"table_name":"o"}}}`)
	tables, err := planTables(plan)
	require.NoError(t, err)
	resolved, unresolved := resolveTables(tables, aliasMap(plan), "shop")
	assert.Empty(t, resolved)
	assert.Equal(t, []string{"o"}, unresolved)
}

func TestResolveTablesReusedAlias(t *testing.T) {
	t.Parallel()

	plan := notePlan(t, "select 1 from `shop`.`orders` `t` semi join (`shop`.`customers` `t`)")
	resolved, unresolved := resolveTables([]planTable{{Name: "t"}, {Name: "t"}}, aliasMap(plan), "shop")
	assert.Equal(t, []tableRef{{database: "shop", name: "orders"}, {database: "shop", name: "customers"}}, resolved, "both, once each")
	assert.Empty(t, unresolved)
}

func TestResolveTablesOnlyPlanNames(t *testing.T) {
	t.Parallel()

	aliases := map[string][]tableRef{
		"o":      {{database: "shop", name: "orders"}},
		"unused": {{database: "shop", name: "secret"}},
	}
	resolved, unresolved := resolveTables([]planTable{{Name: "o"}, {Name: "gone"}}, aliases, "db")
	assert.Equal(t, []tableRef{{database: "shop", name: "orders"}}, resolved)
	assert.Equal(t, []string{"gone"}, unresolved)
}

func TestResolveTablesDatabaseAndDerived(t *testing.T) {
	t.Parallel()

	tables := []planTable{
		{Schema: "s2", Name: "x"},
		{Name: "t"},
		{Name: "d", Derived: true},
		{Name: "<subquery2>"},
		{Schema: "s2", Name: "x"},
	}
	aliases := map[string][]tableRef{"t": {{name: "t"}}}
	resolved, unresolved := resolveTables(tables, aliases, "db")
	assert.Equal(t, []tableRef{{database: "s2", name: "x"}, {database: "db", name: "t"}}, resolved)
	assert.Equal(t, []string{"d", "<subquery2>"}, unresolved)
}

func TestDecodeExplainEnvelope(t *testing.T) {
	plan := `{"query_block":{"select_id":1}}`
	envelope := `{"explain_result":"` + base64.StdEncoding.EncodeToString([]byte(plan)) +
		`","explained_query":"SELECT secret FROM t","is_dml":false}`

	for _, raw := range []string{"true", "false"} {
		t.Setenv("PMM_MCP_RAW_SQL", raw)
		got, err := decodeExplainEnvelope(envelope)
		require.NoError(t, err)
		assert.Equal(t, plan, string(got.ExplainResult))
		assert.NotContains(t, string(got.ExplainResult), "secret")
	}

	_, err := decodeExplainEnvelope("not json")
	require.Error(t, err)
	_, err = decodeExplainEnvelope(`{"explain_result":"","explained_query":"x"}`)
	require.Error(t, err)
	_, err = decodeExplainEnvelope(`{"explain_result":"!!!"}`)
	require.Error(t, err)
}

func TestResolveTablesSchemaQualifiedAngleName(t *testing.T) {
	t.Parallel()

	// MySQL allows < in a quoted name: a format 2 entry with a schema and no derived marker is a base table, while
	// <union temporary>, which has inputs and no schema, and a format 1 <…> name stay unresolved.
	plan := []byte(`{"operation":"Table scan on <union temporary>","table_name":"<union temporary>","access_type":"table",` +
		`"inputs":[{"table_name":"<archive>","schema_name":"app","alias":"<archive>","access_type":"table"}]}`)
	tables, err := planTables(plan)
	require.NoError(t, err)
	tables = append(tables, planTable{Name: "<union1,2>"})
	resolved, unresolved := resolveTables(tables, map[string][]tableRef{"<union1,2>": {{name: "<union1,2>"}}}, "shop")
	assert.Equal(t, []tableRef{{database: "app", name: "<archive>"}}, resolved)
	assert.Equal(t, []string{"<union temporary>", "<union1,2>"}, unresolved)
}

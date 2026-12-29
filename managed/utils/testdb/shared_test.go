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

package testdb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// schemaQuery describes the tables, columns, constraints, triggers and functions of the schema.
const schemaQuery = `SELECT concat('column ', attrelid::regclass, ' ', attname, ' ', format_type(atttypid, atttypmod), ' ', attnotnull) AS item
		FROM pg_attribute a JOIN pg_class c ON c.oid = attrelid WHERE relnamespace = 'public'::regnamespace AND attnum > 0
	UNION ALL SELECT concat('constraint ', conrelid::regclass, ' ', conname, ' ', pg_get_constraintdef(oid)) FROM pg_constraint
		WHERE connamespace = 'public'::regnamespace
	UNION ALL SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE NOT tgisinternal
	UNION ALL SELECT pg_get_functiondef(oid) FROM pg_proc WHERE pronamespace = 'public'::regnamespace
	ORDER BY 1`

// databaseRows returns every row and sequence of the database but for the encryption key check, which differs each time.
func databaseRows(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	_, err := db.ExecContext(t.Context(), "UPDATE settings SET settings = settings - 'encryption_key_check'")
	require.NoError(t, err)
	rows := make(map[string][]string)
	for _, table := range queryStrings(t, db, "SELECT oid::regclass::text FROM pg_class "+
		"WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace") {
		rows[table] = queryStrings(t, db, "SELECT to_jsonb(t)::text FROM "+table+" t")
	}
	rows["sequences"] = queryStrings(t, db, "SELECT concat(sequencename, ' ', last_value) FROM pg_sequences ORDER BY 1")
	return rows
}

func TestOpenShared(t *testing.T) {
	shared := &sharedDatabase{name: testDatabase}
	t.Cleanup(func() { assert.NoError(t, shared.sessions.close()) })
	db := shared.open(t)
	want := databaseRows(t, db)
	require.NotEmpty(t, want["settings"])
	require.NotEmpty(t, want["roles"])
	schema := queryStrings(t, db, schemaQuery)
	database := queryStrings(t, db, "SELECT oid::text FROM pg_database WHERE datname = current_database()")

	for _, statement := range []string{
		"INSERT INTO roles (title, filter, description, created_at, updated_at) VALUES ('r', '', '', now(), now())",
		"UPDATE settings SET settings = '{\"changed\": true}'",
		"DELETE FROM om_projects",
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	db = shared.open(t)
	assert.Equal(t, want, databaseRows(t, db), "the rows are as the migrations left them")
	assert.Equal(t, database, queryStrings(t, db, "SELECT oid::text FROM pg_database WHERE datname = current_database()"))

	require.NoError(t, db.Close())
	for _, change := range []string{
		"alter table om_projects RENAME TO elsewhere",
		"ALTER TABLE om_projects ALTER COLUMN name DROP NOT NULL",
		"CREATE TABLE extra (id TEXT)",
		"CREATE FUNCTION extra() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$",
		"DROP TRIGGER om_cluster_states_append_only ON om_cluster_states",
	} {
		t.Run(change, func(t *testing.T) {
			changed := shared.open(t)
			_, err := changed.ExecContext(t.Context(), change)
			require.NoError(t, err)
			require.NotEqual(t, schema, queryStrings(t, changed, schemaQuery))
			require.NoError(t, changed.Close())

			again := shared.open(t)
			assert.Equal(t, schema, queryStrings(t, again, schemaQuery))
			assert.Len(t, databaseRows(t, again), len(want), "the schema is as the migrations left it")
			require.NoError(t, again.Close())
		})
	}
}

func TestSharedSessions(t *testing.T) {
	shared := &sharedDatabase{name: testDatabase}
	t.Cleanup(func() { assert.NoError(t, shared.sessions.close()) })
	session := func(db *sql.DB) string {
		return queryStrings(t, db, "SELECT concat_ws(' ', pg_backend_pid(), current_setting('lock_timeout'), to_regclass('pg_temp.left_behind'), "+
			"(SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'), (SELECT count(*) FROM pg_cursors WHERE name = 'open'), "+
			"(SELECT count(*) FROM pg_listening_channels()))")[0]
	}
	db := shared.open(t)
	first := session(db)
	require.Contains(t, first, " 0 0 0 0")

	for _, statement := range []string{
		"SET lock_timeout = 1000", "DO $$ BEGIN EXECUTE concat('CRE', 'ATE TEMP TABLE left_behind ()'); END $$", "SELECT pg_advisory_lock(1)", "LISTEN channel",
		"DECLARE open CURSOR WITH HOLD FOR SELECT 1",
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	require.Contains(t, session(db), " 1s left_behind 1 1 1")
	require.NoError(t, db.Close())
	db = shared.open(t)
	assert.Equal(t, first, session(db), "the next test gets the session as a new one is")

	_, err := db.ExecContext(t.Context(), "BEGIN; DELETE FROM roles")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.Equal(t, 1, shared.sessions.kept())
	db = shared.open(t)
	assert.Equal(t, first, session(db), "a transaction ends with the test")
	assert.NotEqual(t, []string{"0"}, queryStrings(t, db, "SELECT count(*)::text FROM roles"))

	_, err = db.ExecContext(t.Context(), "BEGIN; DELETE FROM roles")
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), "SELECT 1 / $1::int", 0)
	require.EqualError(t, err, "pq: division by zero (22012)")
	require.NoError(t, db.Close())
	assert.Equal(t, 1, shared.sessions.kept())
	db = shared.open(t)
	assert.Equal(t, first, session(db), "a failed transaction ends with the test")
	assert.NotEqual(t, []string{"0"}, queryStrings(t, db, "SELECT count(*)::text FROM roles"))
	assert.Zero(t, shared.sessions.changes(), "putting the rows back does not count as a change of the schema")

	const query = "SELECT count(*) FROM om_projects WHERE name = $1"
	for _, table := range []string{"om_projects", "om_projects", "elsewhere", "om_projects"} {
		if table == "elsewhere" {
			_, err = db.ExecContext(t.Context(), "alter table om_projects RENAME TO elsewhere")
			require.NoError(t, err)
		}
		var count int
		err = db.QueryRowContext(t.Context(), query, "x").Scan(&count)
		if table == "elsewhere" {
			require.EqualError(t, err, `pq: relation "om_projects" does not exist at column 22 (42P01)`)
			_, err = db.ExecContext(t.Context(), "ALTER TABLE elsewhere RENAME TO om_projects")
		}
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"1"}, queryStrings(t, db, "SELECT count(*)::text FROM pg_prepared_statements WHERE statement = '"+query+"'"),
		"a query is prepared once")
	require.NoError(t, db.Close())

	db = shared.open(t)
	conns := make([]*sql.Conn, maxKept+2)
	for i := range conns {
		conns[i], err = db.Conn(t.Context())
		require.NoError(t, err)
	}
	for _, conn := range conns {
		require.NoError(t, conn.Close())
	}
	require.NoError(t, db.Close())
	assert.Equal(t, maxKept, shared.sessions.kept())
}

func TestSharedSessionsSchemaChange(t *testing.T) {
	shared := &sharedDatabase{name: testDatabase}
	t.Cleanup(func() { assert.NoError(t, shared.sessions.close()) })
	oid := func(db *sql.DB) string {
		return queryStrings(t, db, "SELECT oid::text FROM pg_database WHERE datname = current_database()")[0]
	}

	for name, change := range map[string]func(*sql.DB) error{
		"lower case": func(db *sql.DB) error {
			_, err := db.ExecContext(t.Context(), "create\ttable t (id int)")
			return err
		},
		"select into": func(db *sql.DB) error {
			_, err := db.ExecContext(t.Context(), "SELECT 1 AS id\nINTO t")
			return err
		},
		"with arguments": func(db *sql.DB) error {
			_, err := db.ExecContext(t.Context(), "CREATE TABLE t AS SELECT $1::int AS id", 1)
			return err
		},
		"query": func(db *sql.DB) error {
			rows, err := db.QueryContext(t.Context(), "CREATE TABLE t AS SELECT $1::int AS id", 1)
			if err != nil {
				return err
			}
			defer rows.Close()
			rows.Next()
			return rows.Err()
		},
		"prepared": func(db *sql.DB) error {
			statement, err := db.PrepareContext(t.Context(), "CREATE TABLE t (id int)")
			if err != nil {
				return err
			}
			defer statement.Close()
			_, err = statement.ExecContext(t.Context())
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := shared.open(t)
			before := oid(db)
			require.NoError(t, change(db))
			require.Equal(t, []string{"t"}, queryStrings(t, db, "SELECT to_regclass('t')::text"))
			require.NoError(t, db.Close())

			db = shared.open(t)
			assert.NotEqual(t, before, oid(db))
			require.NoError(t, db.Close())
		})
	}
}

func TestSharedSessionsRefuse(t *testing.T) {
	shared := &sharedDatabase{name: testDatabase}
	t.Cleanup(func() { assert.NoError(t, shared.sessions.close()) })

	const inProgress = "pq: there is already a query being processed on this connection"
	const rowsWith, rowsWithout = "SELECT generate_series(1, $1::int)", "SELECT generate_series(1, 3)"
	for name, test := range map[string]struct {
		open string
		args []any
	}{
		"rows of a query with arguments":    {open: rowsWith, args: []any{3}},
		"rows of a query without arguments": {open: rowsWithout},
	} {
		t.Run(name, func(t *testing.T) {
			db := shared.open(t)
			tx, err := db.BeginTx(t.Context(), nil)
			require.NoError(t, err)
			defer tx.Rollback()
			// prepared before the rows are open
			_, err = tx.ExecContext(t.Context(), "SELECT $1::int", 1)
			require.NoError(t, err)

			rows, err := tx.QueryContext(t.Context(), test.open, test.args...)
			require.NoError(t, err)
			defer rows.Close()
			require.True(t, rows.Next())
			for _, args := range [][]any{nil, {1}} {
				query := "SELECT 1"
				if args != nil {
					query = "SELECT $1::int"
				}
				_, err = tx.ExecContext(t.Context(), query, args...)
				require.EqualError(t, err, inProgress, "Exec with %d arguments", len(args))
				_, err = tx.QueryContext(t.Context(), query, args...) //nolint:sqlclosecheck
				require.EqualError(t, err, inProgress, "Query with %d arguments", len(args))
			}

			require.True(t, rows.Next(), "the open rows go on")
			require.NoError(t, rows.Close())
			require.NoError(t, rows.Err())
			_, err = tx.ExecContext(t.Context(), "SELECT $1::int", 1)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
		})
	}
}

func TestSharedSessionsAfterCancel(t *testing.T) {
	shared := &sharedDatabase{name: testDatabase}
	t.Cleanup(func() { assert.NoError(t, shared.sessions.close()) })

	for name, call := range map[string]func(context.Context, *sql.Tx) error{
		"exec": func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "SELECT pg_sleep($1)", 30)
			return err
		},
		"query": func(ctx context.Context, tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, "SELECT pg_sleep($1)", 30)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				continue
			}
			return rows.Err()
		},
		"open rows": func(ctx context.Context, tx *sql.Tx) error {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			rows, err := tx.QueryContext(ctx, "SELECT generate_series(1, $1::int)", 1000000)
			if err != nil {
				return err
			}
			rows.Next()
			cancel()
			defer rows.Close()
			for rows.Next() {
				continue
			}
			return rows.Err()
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := shared.open(t)
			tx, err := db.BeginTx(t.Context(), nil)
			require.NoError(t, err)
			pid := 0
			require.NoError(t, tx.QueryRowContext(t.Context(), "SELECT pg_backend_pid()").Scan(&pid))
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			require.Error(t, call(ctx, tx))

			_, err = tx.ExecContext(t.Context(), "ROLLBACK")
			require.ErrorIs(t, err, driver.ErrBadConn)
			_, err = tx.ExecContext(t.Context(), "SELECT $1::int", 1)
			require.ErrorIs(t, err, driver.ErrBadConn)
			require.ErrorIs(t, tx.Commit(), driver.ErrBadConn)
			var next int
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT pg_backend_pid()").Scan(&next))
			assert.NotEqual(t, pid, next, "the session ends")
		})
	}
}

func TestOpenParallel(t *testing.T) {
	const tests = 3
	var used sync.Map
	t.Run("group", func(t *testing.T) {
		for i := range tests * maxParallel {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				db := OpenParallel(t)
				name := queryStrings(t, db, "SELECT current_database()")[0]
				_, taken := used.LoadOrStore(name, true)
				require.False(t, taken, "another test uses the database")
				t.Cleanup(func() { used.Delete(name) })

				assert.NotEqual(t, testDatabase, name)
				assert.Equal(t, []string{"0"}, queryStrings(t, db, "SELECT count(*)::text FROM roles WHERE title = 'r'"))
				_, err := db.ExecContext(t.Context(),
					"INSERT INTO roles (title, filter, description, created_at, updated_at) VALUES ('r', '', '', now(), now())")
				require.NoError(t, err)
			})
		}
	})
}

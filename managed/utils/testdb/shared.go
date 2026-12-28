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
	"database/sql"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

// sharedDatabase is a testing database that one test at a time uses, and what it is put back to for the next one.
type sharedDatabase struct {
	name string
	// schema identifies the migrated schema, empty while this process has not created the database.
	schema string
	// restore are the statements that insert the rows the migrations left.
	restore []string
}

// shared is the database of OpenShared, whose callers never run in parallel.
var shared = &sharedDatabase{name: testDatabase}

// maxParallel is how many databases OpenParallel creates at most.
const maxParallel = 8

// parallel holds the databases of OpenParallel that no test uses.
var parallel = sync.OnceValue(func() chan *sharedDatabase {
	n := min(runtime.GOMAXPROCS(0), maxParallel)
	databases := make(chan *sharedDatabase, n)
	for i := range n {
		databases <- &sharedDatabase{name: fmt.Sprintf("%s-%d", testDatabase, i+1)}
	}
	return databases
})

// schemaQuery identifies the schema: any CREATE, ALTER or DROP in it changes the result, writing rows does not.
const schemaQuery = `SELECT md5(string_agg(id, ',' ORDER BY id)) FROM (
	SELECT 'class ' || oid || ' ' || relname AS id FROM pg_class WHERE relnamespace = 'public'::regnamespace
	UNION ALL SELECT 'attribute ' || attrelid || ' ' || attnum || ' ' || a.xmin FROM pg_attribute a
		JOIN pg_class c ON c.oid = attrelid WHERE relnamespace = 'public'::regnamespace
	UNION ALL SELECT 'default ' || oid || ' ' || xmin FROM pg_attrdef
	UNION ALL SELECT 'constraint ' || oid || ' ' || xmin FROM pg_constraint
	UNION ALL SELECT 'trigger ' || oid || ' ' || xmin FROM pg_trigger
	UNION ALL SELECT 'function ' || oid || ' ' || xmin FROM pg_proc WHERE pronamespace = 'public'::regnamespace
	UNION ALL SELECT 'schema ' || nspname FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%'
) ids`

// writtenTablesQuery returns the quoted names of the tables that hold rows or held some since they were last truncated.
const writtenTablesQuery = `SELECT oid::regclass::text FROM pg_class
	WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace AND pg_relation_size(oid) > 0 ORDER BY oid`

// otherSessionsQuery counts the sessions on the database but for its own.
const otherSessionsQuery = `SELECT count(*)::text FROM pg_stat_activity
	WHERE datname = current_database() AND backend_type = 'client backend' AND pid <> pg_backend_pid()`

// sessionsTimeout is how long the sessions of an earlier test may take to end, as long as DROP DATABASE waits for them.
const sessionsTimeout = 5 * time.Second

// OpenShared returns a connection to a testing database without fixtures in the state Open gives it, but reuses the one
// of the process's earlier tests, which is much faster than a new one; a test that changed the schema costs a new one.
func OpenShared(tb testing.TB) *sql.DB {
	tb.Helper()
	return shared.open(tb)
}

// OpenParallel is OpenShared for tests that run in parallel: each has a database to itself until it ends.
func OpenParallel(tb testing.TB) *sql.DB {
	tb.Helper()
	databases := parallel()
	database := <-databases
	tb.Cleanup(func() { databases <- database })
	return database.open(tb)
}

func (d *sharedDatabase) open(tb testing.TB) *sql.DB {
	tb.Helper()
	var db *sql.DB
	if d.schema != "" {
		db = openDatabase(tb, d.name)
		if queryStrings(tb, db, schemaQuery)[0] != d.schema {
			require.NoError(tb, db.Close())
			db = nil
		}
	}
	if db == nil {
		d.create(tb)
		db = openDatabase(tb, d.name)
	}
	tb.Cleanup(func() {
		// let tests call db.Close() themselves if they want to
		_ = db.Close()
	})

	d.reset(tb, db)
	SetupDB(tb, db, models.SkipFixtures, nil)
	return db
}

func openDatabase(tb testing.TB, name string) *sql.DB {
	tb.Helper()
	db, err := models.OpenDB(models.SetupDBParams{
		Address: "127.0.0.1:5432", Name: name, Username: username, Password: postgresPassword(),
	})
	require.NoError(tb, err)
	return db
}

// create recreates the database and records its schema and rows.
func (d *sharedDatabase) create(tb testing.TB) {
	tb.Helper()
	db := open(tb, d.name, models.SkipFixtures, nil)
	// the data does not have to survive a crash, and waiting for the disk takes most of a test's time
	_, err := db.ExecContext(tb.Context(), `ALTER DATABASE "`+d.name+`" SET synchronous_commit = off`)
	require.NoError(tb, err)
	// SetupDB stores the check of each test's own encryption key
	_, err = db.ExecContext(tb.Context(), "UPDATE settings SET settings = settings - 'encryption_key_check'")
	require.NoError(tb, err)

	d.restore = nil
	for _, table := range queryStrings(tb, db, writtenTablesQuery) {
		rows := queryStrings(tb, db, "SELECT COALESCE(json_agg(t ORDER BY ctid), '[]')::text FROM "+table+" t")[0]
		d.restore = append(d.restore,
			"INSERT INTO "+table+" SELECT t.* FROM json_populate_recordset(NULL::"+table+", "+pq.QuoteLiteral(rows)+") t") //nolint:unqueryvet
	}
	for _, sequence := range queryStrings(tb, db, "SELECT oid::regclass::text FROM pg_class WHERE relkind = 'S'") {
		d.restore = append(d.restore, queryStrings(tb, db, fmt.Sprintf(
			"SELECT format('SELECT setval(%%L, %%s, %%L)', %s, last_value, is_called) FROM %s", pq.QuoteLiteral(sequence), sequence))[0])
	}
	d.schema = queryStrings(tb, db, schemaQuery)[0]
	require.NoError(tb, db.Close())
}

// reset replaces the rows of the database by those the migrations left.
func (d *sharedDatabase) reset(tb testing.TB, db *sql.DB) {
	tb.Helper()
	// a session an earlier test left behind could still write
	deadline := time.Now().Add(sessionsTimeout)
	for queryStrings(tb, db, otherSessionsQuery)[0] != "0" {
		require.True(tb, time.Now().Before(deadline), "the testing database is being accessed by other sessions")
		time.Sleep(time.Millisecond)
	}

	statements := []string{
		// neither foreign keys nor triggers apply to the rows put back
		"SET LOCAL session_replication_role = replica",
		"TRUNCATE " + strings.Join(queryStrings(tb, db, writtenTablesQuery), ", ") + " CASCADE",
	}
	tx, err := db.BeginTx(tb.Context(), nil)
	require.NoError(tb, err)
	defer tx.Rollback() //nolint:errcheck
	for _, statement := range append(statements, d.restore...) {
		_, err = tx.ExecContext(tb.Context(), statement)
		require.NoError(tb, err)
	}
	require.NoError(tb, tx.Commit())
}

// queryStrings returns the single text column of the query's rows.
func queryStrings(tb testing.TB, db *sql.DB, query string) []string {
	tb.Helper()
	rows, err := db.QueryContext(tb.Context(), query)
	require.NoError(tb, err)
	defer rows.Close() //nolint:errcheck
	var values []string
	for rows.Next() {
		var value string
		require.NoError(tb, rows.Scan(&value))
		values = append(values, value)
	}
	require.NoError(tb, rows.Err())
	return values
}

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
	"strconv"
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
	// restore are the statements that insert the rows the migrations left.
	restore []string
	// sessions are the connections to the database, nil while this process has not created it.
	sessions *sessions
}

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

// writtenTablesQuery returns the quoted names of the tables that hold rows or held some since they were last truncated.
const writtenTablesQuery = `SELECT oid::regclass::text FROM pg_class
	WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace AND pg_relation_size(oid) > 0 ORDER BY oid`

// otherSessionsQuery counts the sessions on the database but for its own.
const otherSessionsQuery = `SELECT count(*)::text FROM pg_stat_activity
	WHERE datname = current_database() AND backend_type = 'client backend' AND pid <> pg_backend_pid()`

// sessionsTimeout is how long the sessions of an earlier test may take to end, as long as DROP DATABASE waits for them.
const sessionsTimeout = 5 * time.Second

// OpenParallel returns a connection to a testing database without fixtures in the state Open gives it, reused between tests
// but with one test at a time.
func OpenParallel(tb testing.TB) *sql.DB {
	tb.Helper()
	databases := parallel()
	database := <-databases
	tb.Cleanup(func() { databases <- database })
	return database.open(tb)
}

// open returns a connection to the database in the state the migrations left, creating it anew after a schema change.
func (d *sharedDatabase) open(tb testing.TB) *sql.DB {
	tb.Helper()
	if d.sessions == nil || d.sessions.changes() != 0 {
		d.create(tb)
	}
	db := d.connect(tb)
	tb.Cleanup(func() {
		// let tests call db.Close() themselves if they want to
		_ = db.Close()
	})

	d.reset(tb, db)
	SetupDB(tb, db, models.SkipFixtures, nil)
	return db
}

// connect returns a connection pool of the database that uses the sessions of earlier tests.
func (d *sharedDatabase) connect(tb testing.TB) *sql.DB {
	tb.Helper()
	if d.sessions == nil {
		connector, err := pq.NewConnectorConfig(pq.Config{
			Host: "127.0.0.1", Port: 5432, User: username, Password: postgresPassword(), Database: d.name, SSLMode: pq.SSLModeDisable, //nolint:mnd
		})
		require.NoError(tb, err)
		d.sessions = &sessions{Connector: connector}
	}
	db := sql.OpenDB(d.sessions)
	// the limits of models.OpenDB
	db.SetMaxIdleConns(50) //nolint:mnd
	db.SetMaxOpenConns(50) //nolint:mnd
	return db
}

// create recreates the database and records its rows.
func (d *sharedDatabase) create(tb testing.TB) {
	tb.Helper()
	if d.sessions != nil {
		require.NoError(tb, d.sessions.close())
		d.sessions = nil
	}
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
	require.NoError(tb, db.Close())
}

// reset replaces the rows of the database by those the migrations left.
func (d *sharedDatabase) reset(tb testing.TB, db *sql.DB) {
	tb.Helper()
	// a session an earlier test left behind could still write
	deadline := time.Now().Add(sessionsTimeout)
	for {
		others, err := strconv.Atoi(queryStrings(tb, db, otherSessionsQuery)[0])
		require.NoError(tb, err)
		if others <= d.sessions.kept() {
			break
		}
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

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
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	db := shared.open(t)
	want := databaseRows(t, db)
	require.NotEmpty(t, want["settings"])
	require.NotEmpty(t, want["roles"])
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
		"ALTER TABLE om_projects RENAME TO elsewhere",
		"ALTER TABLE om_projects ALTER COLUMN name DROP NOT NULL",
		"CREATE TABLE extra (id TEXT)",
		"CREATE FUNCTION extra() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$",
		"DROP TRIGGER om_cluster_states_append_only ON om_cluster_states",
	} {
		t.Run(change, func(t *testing.T) {
			changed := shared.open(t)
			_, err := changed.ExecContext(t.Context(), change)
			require.NoError(t, err)
			require.NotEqual(t, shared.schema, queryStrings(t, changed, schemaQuery)[0])
			require.NoError(t, changed.Close())

			again := shared.open(t)
			assert.Equal(t, shared.schema, queryStrings(t, again, schemaQuery)[0])
			assert.Len(t, databaseRows(t, again), len(want), "the schema is as the migrations left it")
			require.NoError(t, again.Close())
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

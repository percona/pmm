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

package otel

import (
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/otel/oteltest"
)

// contractStorage returns the storage of db with the reader as the user of the data source.
func contractStorage(t *testing.T, db *oteltest.ContractDB, change func(p *StorageParams)) *Storage {
	t.Helper()

	user := func(dsn string) *url.Userinfo {
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		return u.User
	}
	u, err := url.Parse(db.AdminDSN)
	require.NoError(t, err)
	params := StorageParams{URL: u, Database: db.Database, Writer: user(db.WriterDSN), Datasource: user(db.ReaderDSN)}
	if change != nil {
		change(&params)
	}
	s, err := NewStorage(params)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, s.Close()) })
	return s
}

func TestContractStorage(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	db.Exec(t, "INSERT INTO "+db.Database+".logs (Timestamp, ResourceAttributes, Body) "+
		"SELECT now(), map('pmm.node_id', if(number < 3, 'big', 'small')), 'x' FROM numbers(4)")
	s := contractStorage(t, db, nil)

	exists, err := s.schemaExists(t.Context())
	require.NoError(t, err)
	assert.True(t, exists)

	size, err := s.diskBytes(t.Context())
	require.NoError(t, err)
	assert.Positive(t, size)

	senders, err := s.topSenders(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []senderCount{{"big", 3}, {"small", 1}}, senders)

	require.NoError(t, s.probeWriter(t.Context()))
	n, _, err := s.refusedInserts(t.Context())
	require.NoError(t, err)
	assert.Zero(t, n)

	require.Error(t, execSQL(t.Context(), s.writer, "INSERT INTO "+db.Database+".logs (Body) SELECT toString(throwIf(1, 'refused here'))"))
	db.Exec(t, "SYSTEM FLUSH LOGS")
	n, exception, err := s.refusedInserts(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(1), n)
	assert.Contains(t, exception, "refused here")

	require.NoError(t, s.purge(t.Context()))
	size, err = s.diskBytes(t.Context())
	require.NoError(t, err)
	assert.Zero(t, size)
	assert.Empty(t, strs(t, db, "SELECT Body FROM "+db.Database+".logs"))
}

func TestContractStorageRights(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	id := uuid.NewString()[:8]
	limited := "limited_" + id
	db.Exec(t, "CREATE USER "+limited+" IDENTIFIED BY 'x'")
	t.Cleanup(func() { db.Exec(t, "DROP USER "+limited) })
	// The rights that the documentation of an external ClickHouse asks for.
	db.Exec(t, "GRANT CREATE DATABASE, CREATE TABLE, ALTER TABLE, SHOW, SELECT, INSERT ON "+db.Database+".* TO "+limited)
	asLimited := func(p *StorageParams) { p.URL.User = url.UserPassword(limited, "x") }

	t.Run("PMMUser", func(t *testing.T) {
		t.Parallel()

		s := contractStorage(t, db, asLimited)
		exists, err := s.schemaExists(t.Context())
		require.NoError(t, err)
		assert.True(t, exists)
		require.NoError(t, s.purge(t.Context()))

		_, err = s.diskBytes(t.Context())
		require.Error(t, err)
		assert.Equal(t, "PMM can't read system.parts in ClickHouse", clickHouseError(err))
		_, _, err = s.refusedInserts(t.Context())
		require.Error(t, err)
		assert.True(t, isAccessDenied(err))

		db.Exec(t, "GRANT SELECT ON system.parts TO "+limited)
		db.Exec(t, "GRANT SELECT ON system.query_log TO "+limited)
		_, err = s.diskBytes(t.Context())
		require.NoError(t, err)
		_, _, err = s.refusedInserts(t.Context())
		require.NoError(t, err)
	})

	t.Run("Writer", func(t *testing.T) {
		t.Parallel()

		s := contractStorage(t, db, func(p *StorageParams) { p.Writer = p.Datasource })
		assert.Error(t, s.probeWriter(t.Context()))
	})

	t.Run("DatasourceUser", func(t *testing.T) {
		t.Parallel()

		reads, err := contractStorage(t, db, nil).probeDatasource(t.Context())
		require.NoError(t, err)
		assert.True(t, reads)

		for name, user := range map[string]func(p *StorageParams){
			"NoRight":       func(p *StorageParams) { p.Datasource = p.Writer },
			"WrongPassword": func(p *StorageParams) { p.Datasource = url.UserPassword(limited, "wrong") },
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				reads, err := contractStorage(t, db, user).probeDatasource(t.Context())
				require.NoError(t, err)
				assert.False(t, reads)
			})
		}

		reads, err = contractStorage(t, db, func(p *StorageParams) { p.Database = "missing_" + id }).probeDatasource(t.Context())
		require.Error(t, err)
		assert.False(t, reads)

		reads, err = contractStorage(t, db, func(p *StorageParams) { p.URL.Host = "127.0.0.1:1" }).probeDatasource(t.Context())
		require.Error(t, err)
		assert.False(t, reads)
	})
}

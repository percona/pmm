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

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/otel/oteltest"
	"github.com/percona/pmm/qan-api2/migrations"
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
	// A fresh ClickHouse creates system.query_log only at its first flush.
	db.Exec(t, "SYSTEM FLUSH LOGS query_log")

	require.NoError(t, s.checkTable(t.Context(), s.main))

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

// TestContractStorageOfAReplicaWithoutTheQANDatabase checks that the replicas need no database for the system tables.
func TestContractStorageOfAReplicaWithoutTheQANDatabase(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	s := contractStorage(t, db, func(p *StorageParams) {
		p.URL.Path = "/missing_" + uuid.NewString()[:8]
		p.Nodes = p.URL.Hostname()
	})
	_, err := s.stored(t.Context())
	require.NoError(t, err)
	_, err = s.diskBytes(t.Context())
	require.NoError(t, err)
}

func TestContractStorageRights(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	db.Exec(t, "SYSTEM FLUSH LOGS query_log") // see TestContractStorage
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
		require.NoError(t, s.checkTable(t.Context(), s.main))
		require.NoError(t, s.purge(t.Context()))

		_, err := s.diskBytes(t.Context())
		require.Error(t, err)
		assert.Equal(t, "PMM can't read system.parts in ClickHouse", clickHouseError(err))
		_, _, err = s.refusedInserts(t.Context())
		require.Error(t, err)
		assert.True(t, isAccessDenied(err))

		db.Exec(t, "GRANT SELECT ON system.parts TO "+limited)
		for _, table := range []string{"system.disks", "system.storage_policies"} {
			hosts, err := s.stored(t.Context())
			require.NoError(t, err)
			require.Error(t, hosts[0].disksErr)
			assert.Equal(t, "PMM can't read "+table+" in ClickHouse", clickHouseError(hosts[0].disksErr))
			db.Exec(t, "GRANT SELECT ON "+table+" TO "+limited)
		}
		hosts, err := s.stored(t.Context())
		require.NoError(t, err)
		require.NoError(t, hosts[0].disksErr)
		assert.NotEmpty(t, hosts[0].disks)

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

func TestContractCleaner(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	for _, daysAgo := range []string{"0", "1", "2", "5", "40"} {
		db.Exec(t, "INSERT INTO "+db.Database+".logs (Timestamp, Body) SELECT now() - INTERVAL "+daysAgo+" DAY, randomPrintableASCII(1000) FROM numbers(1000)")
	}
	s := contractStorage(t, db, func(p *StorageParams) {
		p.Datasource = p.Writer
		p.Nodes = p.URL.Hostname() + ", " + p.URL.Hostname()
	})
	ids := func() []string {
		return strs(t, db, "SELECT DISTINCT partition_id FROM system.parts WHERE database = ? AND table = 'logs' AND active ORDER BY 1", db.Database)
	}
	require.Len(t, ids(), 5)

	hosts, err := s.stored(t.Context())
	require.NoError(t, err)
	require.Len(t, hosts, 2)
	require.Len(t, hosts[0].partitions, 5)
	require.NoError(t, hosts[0].disksErr)
	require.Len(t, hosts[0].disks, 1)
	d := hosts[0].disks[0]
	assert.Equal(t, "default", d.Name)
	assert.Equal(t, hosts[0].partitions[0].Disk, d.Name)
	assert.Positive(t, d.Free)
	assert.Greater(t, d.Total, d.Free)
	today, err := s.today(t.Context())
	require.NoError(t, err)

	// The limit in the statement counts, so 0 allows a partition of any size.
	err = execSQL(t.Context(), s.main, "ALTER TABLE "+db.Database+".logs DROP PARTITION ID '"+ids()[0]+"' SETTINGS max_partition_size_to_drop = 1")
	require.ErrorContains(t, err, "was not dropped")

	pg, pgMock := newMockDB(t)
	c := NewCleaner(reform.NewDB(pg, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), s, false)
	pass := func() {
		pgMock.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(
			`{"otel":{"collector_enabled":true,"logs_retention_days":1,"traces_retention_days":7,"max_disk_gb":10,"disk_pause_enabled":false}}`))
		pgMock.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").WillReturnRows(row("", false, 0, testNow))
		pgMock.ExpectExec(updateState).WithArgs("", false, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		_, err := c.pass(t.Context())
		require.NoError(t, err)
	}
	pass()
	assert.Equal(t, []string{today.AddDate(0, 0, -1).Format("20060102"), today.Format("20060102")}, ids())
	assert.InDelta(t, 3, testutil.ToFloat64(c.droppedPartitions.WithLabelValues("retention")), 0)

	// The dropped parts may still be on disk, but they count only as inactive.
	pass()
	assert.InDelta(t, 3, testutil.ToFloat64(c.droppedPartitions.WithLabelValues("retention")), 0)
	hosts, err = s.stored(t.Context())
	require.NoError(t, err)
	assert.Len(t, hosts[0].partitions, 2)

	require.NoError(t, s.purge(t.Context()))
	assert.Empty(t, strs(t, db, "SELECT Body FROM "+db.Database+".logs"))
	assert.Empty(t, ids())
	assert.Equal(t, []string{"1"}, strs(t, db, "SELECT toString(count()) FROM system.tables WHERE database = ? AND name = 'otel_schema_migrations'", db.Database))
}

// TestContractCleanerLeavesAnotherTableAlone uses a database of a user with a daily table named logs, as PMM's is.
func TestContractCleanerLeavesAnotherTableAlone(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	name := "user_" + uuid.NewString()[:8]
	db.Exec(t, "CREATE DATABASE "+name)
	t.Cleanup(func() { db.Exec(t, "DROP DATABASE "+name+" SYNC") })
	db.Exec(t, "CREATE TABLE "+name+".logs (ts DateTime, msg String) ENGINE = MergeTree PARTITION BY toDate(ts) ORDER BY ts")
	for _, daysAgo := range []string{"0", "8", "40", "400"} {
		db.Exec(t, "INSERT INTO "+name+".logs SELECT now() - INTERVAL "+daysAgo+" DAY, 'mine' FROM numbers(100)")
	}
	// qan-api2 migrates a database that is already there, too.
	dsn, err := url.Parse(db.AdminDSN)
	require.NoError(t, err)
	dsn.Path = "/" + name
	require.NoError(t, migrations.RunOtel(dsn.String(), map[string]any{"engine": migrations.GetEngine(false)}, false, ""))

	s := contractStorage(t, db, func(p *StorageParams) { p.Database = name })
	reads, err := s.probeDatasource(t.Context())
	require.NoError(t, err)
	require.False(t, reads)
	pg, pgMock := newMockDB(t)
	c := NewCleaner(reform.NewDB(pg, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), s, false)
	pgMock.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(enabledRow))
	pgMock.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").WillReturnRows(row("", false, 0, testNow))
	pgMock.ExpectExec(updateState).WithArgs(models.OtelPausedByForeignTable, false, 0, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))

	_, err = c.pass(t.Context())
	require.ErrorIs(t, err, errAnotherTable)
	require.ErrorIs(t, s.purge(t.Context()), errAnotherTable)
	assert.Equal(t, []string{"400"}, strs(t, db, "SELECT toString(count()) FROM "+name+".logs"))
}

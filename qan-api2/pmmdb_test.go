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

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/qan-api2/migrations"
)

func TestKeptUUID(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		copies []pmmCopy
		want   string
	}{
		"no pmm anywhere":    {[]pmmCopy{{}, {}}, ""},
		"most rows wins":     {[]pmmCopy{{uuid: "a", rows: 5, hasTable: true}, {uuid: "b", rows: 9, hasTable: true}, {}}, "b"},
		"tie: lowest UUID":   {[]pmmCopy{{uuid: "b", rows: 5, hasTable: true}, {uuid: "a", rows: 5, hasTable: true}}, "a"},
		"zero-row copies":    {[]pmmCopy{{uuid: "b"}, {uuid: "a"}}, "a"},
		"missing is ignored": {[]pmmCopy{{}, {uuid: "b"}}, "b"},
		// Nothing writes logs yet, so a copy without the table must not win over one that has it.
		"the table wins over a lower UUID":              {[]pmmCopy{{uuid: "b", hasTable: true}, {uuid: "a"}}, "b"},
		"the table wins over a lower UUID, other order": {[]pmmCopy{{uuid: "a"}, {uuid: "b", hasTable: true}}, "b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, keptUUID(tc.copies))
		})
	}
}

func TestIsLeader(t *testing.T) {
	t.Parallel()

	const nodes = `{"nodes":[{"node_name":"pmm-0","role":"NODE_ROLE_LEADER","status":"alive"},` +
		`{"node_name":"pmm-1","role":"NODE_ROLE_FOLLOWER","status":"alive"}],"expected_nodes":2}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		if r.URL.Path != "/v1/ha/nodes" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(nodes))
	}))
	t.Cleanup(srv.Close)
	url := srv.URL + "/v1/ha/nodes"

	leader, err := isLeader(t.Context(), url, "pmm-0")
	require.NoError(t, err)
	assert.True(t, leader)

	leader, err = isLeader(t.Context(), url, "pmm-1")
	require.NoError(t, err)
	assert.False(t, leader)

	_, err = isLeader(t.Context(), url, "")
	require.Error(t, err)

	_, err = isLeader(t.Context(), srv.URL+"/wrong", "pmm-0")
	require.Error(t, err)
}

func TestRunPmmRepairLoopSignalsAfterThePassOfTheLeader(t *testing.T) {
	const db = "pmm_repairloop_test"
	node := testNode(t, db)
	_, err := node.db.ExecContext(t.Context(), "CREATE DATABASE "+db)
	require.NoError(t, err)

	for role, want := range map[string]int{"LEADER": 1, "FOLLOWER": 0} {
		t.Run(role, func(t *testing.T) {
			t.Setenv("PMM_HA_NODE_ID", "pmm-0")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"nodes":[{"node_name":"pmm-0","role":"NODE_ROLE_` + role + `"}]}`))
			}))
			t.Cleanup(srv.Close)

			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			checked := make(chan struct{}, 1)
			done := make(chan struct{})
			go func() {
				defer close(done)
				runPmmRepairLoop(ctx, srv.URL, []chNode{node}, []replicatedDB{qanTestDB(db)}, checked)
			}()
			if want == 1 {
				select {
				case <-checked:
				case <-ctx.Done():
					assert.Fail(t, "the leader's pass sent no signal")
				}
				cancel()
			}
			<-done
			assert.Empty(t, checked)
		})
	}
}

// testNode is the ClickHouse that `make test-env-up` starts, with database db dropped now and after the test.
func testNode(t *testing.T, db string) chNode {
	t.Helper()
	dsn, ok := os.LookupEnv("QANAPI_DSN_TEST")
	if !ok {
		dsn = "clickhouse://default:clickhouse@127.0.0.1:19000/pmm_test"
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	nodes, err := openNodes(dsn, u.Hostname())
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	node := nodes[0]

	drop := func(ctx context.Context) error {
		_, err := node.db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+db+" SYNC")
		return err
	}
	require.NoError(t, drop(t.Context()))
	t.Cleanup(func() {
		assert.NoError(t, drop(context.WithoutCancel(t.Context())))
		assert.NoError(t, node.db.Close())
	})
	return node
}

func qanTestDB(name string) replicatedDB {
	return replicatedDB{name: name, rowsTable: "metrics"}
}

func TestFixPmmChangesNothingWhenANodeDoesNotAnswer(t *testing.T) {
	t.Parallel()

	const db = "pmm_fixpmm_test"
	node := testNode(t, db)
	down, err := sqlx.Open("clickhouse", "clickhouse://default:clickhouse@127.0.0.1:1/default")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, down.Close()) })

	// The answering node comes first, so it has been read before the pass meets the silent one.
	err = fixPmm(t.Context(), []chNode{node, {host: "127.0.0.1:1", db: down}}, qanTestDB(db), true)
	require.ErrorContains(t, err, "127.0.0.1:1 does not answer, changing nothing")

	c, err := readCopy(t.Context(), node, qanTestDB(db))
	require.NoError(t, err)
	assert.Empty(t, c.uuid, "nothing may be created while a node does not answer")
}

func TestCheckOwner(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		db         string
		replicated bool
		table      string
		want       error
	}{
		"Replicated, no tables":                {"otel_owner_test_1", true, "", nil},
		"Replicated, PMM's tables":             {"otel_owner_test_2", true, migrations.OtelMigrationsTable, nil},
		"Replicated, only tables of the user":  {"otel_owner_test_3", true, "otel_logs", errNotPMMs},
		"Atomic, no tables":                    {"otel_owner_test_4", false, "", errNotPMMs},
		"Atomic, a table with the name of PMM": {"otel_owner_test_5", false, migrations.OtelMigrationsTable, errNotPMMs},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			node := testNode(t, tc.db)
			queries := []string{"CREATE DATABASE " + tc.db}
			if tc.replicated {
				queries[0] += " ENGINE = Replicated('/clickhouse/databases/" + tc.db + "', 's1', 'r1')"
			}
			if tc.table != "" {
				queries = append(queries, "CREATE TABLE "+tc.db+"."+tc.table+" (x UInt8) ENGINE = Memory")
			}
			for _, q := range queries {
				_, err := node.db.ExecContext(t.Context(), q)
				require.NoError(t, err, q)
			}

			require.ErrorIs(t, checkOwner(t.Context(), node.db, otelTestDB(tc.db)), tc.want)
		})
	}
}

// TestFixPmmKeepsADatabaseThatIsNotPMMs pairs a real database of the user with a mocked copy of PMM, whose lower UUID and
// table would make it the one to keep.
func TestFixPmmKeepsADatabaseThatIsNotPMMs(t *testing.T) {
	t.Parallel()

	const name = "otel_foreign_test"
	db := otelTestDB(name)
	node := testNode(t, name)
	for _, q := range []string{
		"CREATE DATABASE " + name,
		"CREATE TABLE " + name + ".otel_logs (x UInt8) ENGINE = MergeTree ORDER BY x",
		"INSERT INTO " + name + ".otel_logs VALUES (1), (2)",
	} {
		_, err := node.db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for range 2 {
		expectCopy(mock, name, "00000000-0000-4000-8000-000000000001")
	}
	pmms := chNode{host: "ch-pmm", db: sqlx.NewDb(sqlDB, "clickhouse")}

	for _, nodes := range [][]chNode{{pmms, node}, {node}} {
		err = fixPmm(t.Context(), nodes, db, true)
		require.ErrorIs(t, err, errNotPMMs)
		require.ErrorContains(t, err, node.host)

		var rows uint64
		err = node.db.GetContext(t.Context(), &rows, "SELECT count() FROM "+name+".otel_logs")
		require.NoError(t, err)
		assert.Equal(t, uint64(2), rows)
	}
}

func TestFixPmmReplacesPMMsOwnCopy(t *testing.T) {
	t.Parallel()

	const kept, stray = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"
	open := func() (chNode, sqlmock.Sqlmock) {
		sqlDB, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB.Close() })
		return chNode{host: "ch", db: sqlx.NewDb(sqlDB, "clickhouse")}, mock
	}
	keeper, keeperMock := open()
	target, targetMock := open()
	expectCopy(keeperMock, "otel", kept)
	expectCopy(keeperMock, "otel", kept)
	expectCopy(targetMock, "otel", stray)
	expectOwner(targetMock, 1)
	done := sqlmock.NewResult(0, 0)
	targetMock.ExpectExec("DROP DATABASE otel SYNC").WillReturnResult(done)
	targetMock.ExpectExec("CREATE DATABASE IF NOT EXISTS otel UUID '" + kept + "'").WillReturnResult(done)
	targetMock.ExpectExec("SYSTEM SYNC DATABASE REPLICA otel").WillReturnResult(done)

	require.NoError(t, fixPmm(t.Context(), []chNode{keeper, target}, otelTestDB("otel"), true))
	require.NoError(t, keeperMock.ExpectationsWereMet())
	require.NoError(t, targetMock.ExpectationsWereMet())
}

// A user can fill the database between the first read and the drop.
func TestReplaceCopyChecksTheTargetBeforeTheDrop(t *testing.T) {
	t.Parallel()

	const kept = "00000000-0000-4000-8000-000000000001"
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	expectCopy(mock, "otel", kept)
	expectOwner(mock, 0)
	node := chNode{host: "ch", db: sqlx.NewDb(sqlDB, "clickhouse")}

	require.ErrorIs(t, replaceCopy(t.Context(), node, node, otelTestDB("otel"), kept, true), errNotPMMs)
	require.NoError(t, mock.ExpectationsWereMet())
}

// expectCopy lets mock answer one readCopy of db, PMM's own otel database without rows.
func expectCopy(mock sqlmock.Sqlmock, db, uuid string) {
	mock.ExpectQuery(`SELECT toString\(uuid\) FROM system\.databases`).WithArgs(db).WillReturnRows(sqlmock.NewRows([]string{"uuid"}).AddRow(uuid))
	expectOwner(mock, 1)
	mock.ExpectQuery(`SELECT count\(\) FROM ` + db + `\.logs`).WillReturnRows(sqlmock.NewRows([]string{"count()"}).AddRow(0))
}

// expectOwner lets mock answer one checkOwner; ours is 1 for PMM's own database.
func expectOwner(mock sqlmock.Sqlmock, ours uint8) {
	mock.ExpectQuery(`SELECT engine = 'Replicated'`).WillReturnRows(sqlmock.NewRows([]string{"ours"}).AddRow(ours))
}

func otelTestDB(name string) replicatedDB {
	return replicatedDB{name: name, rowsTable: "logs", ownTable: migrations.OtelMigrationsTable}
}

func TestReadCopyDatabaseWithoutTables(t *testing.T) {
	t.Parallel()

	const db = "pmm_readcopy_test"
	node := testNode(t, db)
	_, err := node.db.ExecContext(t.Context(), "CREATE DATABASE "+db)
	require.NoError(t, err)
	var want string
	err = node.db.GetContext(t.Context(), &want, "SELECT toString(uuid) FROM system.databases WHERE name = ?", db)
	require.NoError(t, err)

	c, err := readCopy(t.Context(), node, qanTestDB(db))
	require.NoError(t, err)
	assert.Equal(t, pmmCopy{uuid: want, rows: 0}, c)
}

func TestReadCopyCountsTheRankingTable(t *testing.T) {
	t.Parallel()

	const db = "otel_readcopy_test"
	node := testNode(t, db)
	for _, q := range []string{
		"CREATE DATABASE " + db,
		"CREATE TABLE " + db + ".logs (x UInt8) ENGINE = Memory",
		"INSERT INTO " + db + ".logs VALUES (1), (2)",
	} {
		_, err := node.db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}

	c, err := readCopy(t.Context(), node, replicatedDB{name: db, rowsTable: "logs"})
	require.NoError(t, err)
	assert.NotEmpty(t, c.uuid)
	assert.Equal(t, uint64(2), c.rows)
	assert.True(t, c.hasTable)
}

func TestFixAllLogsAnErrorForADatabaseThatIsNotPMMs(t *testing.T) {
	t.Parallel()

	const name = "otel_foreign_log_test"
	node := testNode(t, name)
	_, err := node.db.ExecContext(t.Context(), "CREATE DATABASE "+name)
	require.NoError(t, err)

	logger, hook := logrustest.NewNullLogger()
	fixAll(t.Context(), logrus.NewEntry(logger), []chNode{node}, []replicatedDB{otelTestDB(name)})
	require.Len(t, hook.AllEntries(), 1)
	assert.Equal(t, logrus.ErrorLevel, hook.LastEntry().Level)
	assert.Equal(t, "Skipped the "+name+" database check.", hook.LastEntry().Message)
}

func TestFixAllContinuesAfterAFailure(t *testing.T) {
	t.Parallel()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	nodes := []chNode{{host: "ch-0", db: sqlx.NewDb(sqlDB, "clickhouse")}}

	const readUUID = `SELECT toString\(uuid\) FROM system\.databases`
	uuids := []string{"uuid"}
	mock.ExpectQuery(readUUID).WithArgs("pmm").WillReturnError(errors.New("no answer"))
	mock.ExpectQuery(readUUID).WithArgs("otel").WillReturnRows(sqlmock.NewRows(uuids))
	mock.ExpectExec("CREATE DATABASE IF NOT EXISTS otel UUID").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(readUUID).WithArgs("otel").WillReturnRows(sqlmock.NewRows(uuids).AddRow("u1"))
	mock.ExpectQuery(`SELECT count\(\) FROM otel\.logs`).WillReturnRows(sqlmock.NewRows([]string{"count()"}).AddRow(0))
	mock.ExpectClose()

	logger, hook := logrustest.NewNullLogger()
	fixAll(t.Context(), logrus.NewEntry(logger), nodes, []replicatedDB{{name: "pmm", rowsTable: "metrics"}, {name: "otel", rowsTable: "logs"}})

	require.Len(t, hook.AllEntries(), 1)
	assert.Equal(t, "Skipped the pmm database check.", hook.LastEntry().Message)
	require.NoError(t, sqlDB.Close())
	require.NoError(t, mock.ExpectationsWereMet())
}

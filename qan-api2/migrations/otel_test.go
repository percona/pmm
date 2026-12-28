package migrations

import (
	"database/sql"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2" // register database/sql driver
	chmigrate "github.com/golang-migrate/migrate/v4/database/clickhouse"
	bindata "github.com/golang-migrate/migrate/v4/source/go_bindata"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/utils/logpatterns"
)

const testServer = "clickhouse://default:clickhouse@127.0.0.1:19000/"

func openTestDB(t *testing.T, name string) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Connect("clickhouse", testServer+name)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	return db
}

// otelTestDB creates the empty database name and returns its DSN and a connection to it.
func otelTestDB(t *testing.T, name string) (string, *sqlx.DB) {
	t.Helper()
	server := openTestDB(t, "default")
	_, err := server.Exec("DROP DATABASE IF EXISTS " + name + " SYNC")
	require.NoError(t, err)
	_, err = server.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := server.Exec("DROP DATABASE IF EXISTS " + name + " SYNC")
		assert.NoError(t, err)
	})
	return testServer + name, openTestDB(t, name)
}

func TestRunOtelCreatesLogs(t *testing.T) {
	t.Parallel()

	dsn, db := otelTestDB(t, "otel_test_logs")
	data := map[string]any{"engine": GetEngine(false)}
	require.NoError(t, RunOtel(dsn, data, false, ""))
	require.NoError(t, RunOtel(dsn, data, false, ""), "a second run must change nothing")

	var ddl string
	require.NoError(t, db.Get(&ddl, "SHOW CREATE TABLE logs"))
	for _, want := range []string{
		"ENGINE = MergeTree",
		"PARTITION BY toDate(TimestampTime)",
		"ORDER BY (PmmNodeId, PmmServiceId, ServiceName, TimestampTime)",
		"index_granularity = 2048",
		"ttl_only_drop_parts = 1",
		"`EventId` UInt64 DEFAULT rand64()",
		"`SearchAttributes` String MATERIALIZED",
		"INDEX idx_trace_id TraceId TYPE bloom_filter(0.001) GRANULARITY 1",
		"INDEX idx_body lowerUTF8(Body) TYPE ngrambf_v1(4, 65536, 2, 0) GRANULARITY 16",
		"INDEX idx_attributes SearchAttributes TYPE ngrambf_v1(4, 65536, 2, 0) GRANULARITY 16",
	} {
		assert.Contains(t, ddl, want)
	}
	assert.Equal(t, 3, strings.Count(ddl, "    INDEX "))
	assert.NotContains(t, ddl, "TTL ")

	_, err := db.Exec(`INSERT INTO logs (Timestamp, Body, ServiceName, ResourceAttributes, LogAttributes) SELECT
		now64(9), 'x', 'mysqld',
		map('pmm.node_id', 'n1', 'pmm.service_id', 's1', 'pmm.log_source_id', 'src1', 'service.name', 'mysqld', 'os', 'Linux'),
		if(number = 0, map('log.file.record_number', '42', 'log.file.path', '/var/log/x', 'pmm.x', 'hidden', 'code', 'MY-010116'), map('other', '1'))
		FROM numbers(2)`)
	require.NoError(t, err)

	var rows []struct {
		PmmNodeID        string `db:"PmmNodeId"`
		PmmServiceID     string `db:"PmmServiceId"`
		PmmLogSourceID   string `db:"PmmLogSourceId"`
		RecordNumber     uint64 `db:"RecordNumber"`
		EventID          uint64 `db:"EventId"`
		SearchAttributes string `db:"SearchAttributes"`
	}
	require.NoError(t, db.Select(&rows, `SELECT PmmNodeId, PmmServiceId, PmmLogSourceId, RecordNumber, EventId, SearchAttributes
		FROM logs ORDER BY RecordNumber DESC`))
	require.Len(t, rows, 2)
	for _, r := range rows {
		assert.Equal(t, "n1", r.PmmNodeID)
		assert.Equal(t, "s1", r.PmmServiceID)
		assert.Equal(t, "src1", r.PmmLogSourceID)
		assert.NotZero(t, r.EventID)
	}
	assert.Equal(t, uint64(42), rows[0].RecordNumber)
	assert.Zero(t, rows[1].RecordNumber)
	assert.NotEqual(t, rows[0].EventID, rows[1].EventID)
	// Lower case, without log.file.*, pmm.* and service.name.
	assert.Equal(t, "my-010116\nlinux", rows[0].SearchAttributes)
	assert.Equal(t, "1\nlinux", rows[1].SearchAttributes)
}

func TestPatternHashMatchesRules(t *testing.T) {
	t.Parallel()

	files, err := otelFS.ReadDir("otel/sql")
	require.NoError(t, err)
	var got string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".up.sql") {
			continue
		}
		b, err := otelFS.ReadFile("otel/sql/" + f.Name())
		require.NoError(t, err)
		rest := string(b)
		for {
			_, after, ok := strings.Cut(rest, "`PatternHash` UInt64 MATERIALIZED ")
			if !ok {
				break
			}
			got, rest, ok = strings.Cut(after, " CODEC(")
			require.True(t, ok, f.Name())
		}
	}
	want := logpatterns.HashExpr("Body")
	assert.Equal(t, want, got, "PatternHash must be\n%s\nadd a new migration with ALTER TABLE … MODIFY COLUMN; never MATERIALIZE COLUMN (ADR-04)", want)
}

func TestPatternExprMasksVariableParts(t *testing.T) {
	t.Parallel()

	db := openTestDB(t, "default")
	for line, want := range map[string]string{
		"2026-10-11T10:00:00Z took 15ms id=3f2a9c1e7b user='bob'":   "? took ? id=? user='?'",
		"Can't open file: './shop/orders.ibd' (errno: 2)":           "Can't open file: '?' (errno: ?)",
		"Can't find record in 'users'":                              "Can't find record in '?'",
		"'root'@'h' isn't 'it''s' or \"y\"'z'":                      "'?'@'?' isn't '?' or '?'",
		"N'Smith, J.' AND p = 'hunter two'":                         "N'?' AND p = '?'",
		"(E'al''ice', _binary'a b.', X'1F', b'101') isn't L\"c d\"": "(E'?', _binary'?', X'?', b'?') isn't L'?'",
	} {
		var got string
		require.NoError(t, db.Get(&got, "SELECT "+logpatterns.Expr("line")+" FROM (SELECT ? AS line)", line))
		assert.Equal(t, want, got, line)
	}
}

func TestRunOtelKeepsItsOwnMigrationsTable(t *testing.T) {
	t.Parallel()

	data := map[string]any{"engine": GetEngine(false)}
	qanDSN, qan := otelTestDB(t, "otel_test_migrations_qan")
	require.NoError(t, Run(qanDSN, data, false, ""))
	otelDSN, otel := otelTestDB(t, "otel_test_migrations_otel")
	require.NoError(t, RunOtel(otelDSN, data, false, ""))

	const query = "SELECT name FROM system.tables WHERE database = currentDatabase() ORDER BY name"
	var tables []string
	require.NoError(t, qan.Select(&tables, query))
	assert.Contains(t, tables, "schema_migrations")
	assert.NotContains(t, tables, "otel_schema_migrations")
	tables = nil
	require.NoError(t, otel.Select(&tables, query))
	assert.Equal(t, []string{"logs", "otel_schema_migrations"}, tables)
}

// openSockets counts the open sockets of this process.
func openSockets(t *testing.T) int {
	t.Helper()
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("needs /proc")
	}
	n := 0
	for _, fd := range fds {
		target, err := os.Readlink("/proc/self/fd/" + fd.Name())
		if err == nil && strings.HasPrefix(target, "socket:") {
			n++
		}
	}
	return n
}

//nolint:paralleltest // it counts the sockets and goroutines of the whole process
func TestRunOtelLeavesNothingOpenWhenItFails(t *testing.T) {
	const db, user = "otel_test_leftovers", "otel_test_leftovers_user"
	for name, tc := range map[string]struct {
		grants  []string
		refused string
	}{
		"creating the migrations table": {[]string{"SELECT ON " + db + ".*"}, "CREATE TABLE"},
		"writing the version":           {[]string{"SELECT, SHOW TABLES, CREATE TABLE ON " + db + ".*"}, "INSERT"},
		"running the migration": {
			[]string{"SELECT, SHOW TABLES, INSERT ON " + db + ".*", "CREATE TABLE ON " + db + ".otel_schema_migrations"},
			"CREATE TABLE",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dsn, admin := otelTestDB(t, db)
			exec := func(query string) {
				t.Helper()
				_, err := admin.Exec(query)
				require.NoError(t, err, query)
			}
			exec("DROP USER IF EXISTS " + user)
			exec("CREATE USER " + user + " IDENTIFIED BY '" + user + "'")
			t.Cleanup(func() { exec("DROP USER IF EXISTS " + user) })
			exec("GRANT TABLE ENGINE ON * TO " + user)
			for _, g := range tc.grants {
				exec("GRANT " + g + " TO " + user)
			}
			dsn = strings.Replace(dsn, "default:clickhouse", user+":"+user, 1)

			sockets, goroutines := openSockets(t), runtime.NumGoroutine()
			for range 10 {
				err := RunOtel(dsn, map[string]any{"engine": GetEngine(false)}, false, "")
				require.ErrorContains(t, err, "Not enough privileges")
				require.ErrorContains(t, err, tc.refused)
			}
			// The goroutines of a closed connection end a moment later.
			assert.EventuallyWithT(t, func(c *assert.CollectT) {
				assert.LessOrEqual(c, openSockets(t), sockets, "sockets")
				assert.LessOrEqual(c, runtime.NumGoroutine(), goroutines+1, "goroutines; one is this check's own")
			}, 5*time.Second, 50*time.Millisecond)
		})
	}
}

// The setup loop of qan-api2 calls RunOtel every minute until the cause of a failure is gone.
//
//nolint:paralleltest // it reads the global log
func TestRunOtelRecoversFromAFailedMigration(t *testing.T) {
	const db, user = "otel_test_recover", "otel_test_recover_user"
	dsn, admin := otelTestDB(t, db)
	exec := func(query string) {
		t.Helper()
		_, err := admin.Exec(query)
		require.NoError(t, err, query)
	}
	exec("DROP USER IF EXISTS " + user)
	exec("CREATE USER " + user + " IDENTIFIED BY '" + user + "'")
	t.Cleanup(func() { exec("DROP USER IF EXISTS " + user) })
	// The migrations table can be created, the logs table can't.
	exec("GRANT CREATE TABLE ON " + db + ".otel_schema_migrations TO " + user)
	exec("GRANT SELECT, INSERT, SHOW TABLES ON " + db + ".* TO " + user)
	exec("GRANT SELECT ON system.clusters TO " + user)
	exec("GRANT TABLE ENGINE ON * TO " + user)

	hook := &logrustest.Hook{}
	previous := logrus.StandardLogger().ReplaceHooks(logrus.LevelHooks{})
	t.Cleanup(func() { logrus.StandardLogger().ReplaceHooks(previous) })
	logrus.AddHook(hook)

	runOtel := func() error {
		return RunOtel(strings.Replace(dsn, "default:clickhouse", user+":"+user, 1), map[string]any{"engine": GetEngine(false)}, true, "")
	}
	first := runOtel()
	require.ErrorContains(t, first, "Not enough privileges")
	for range 3 {
		// The loop logs an error only when it differs from the previous one.
		require.EqualError(t, runOtel(), first.Error())
	}

	exec("GRANT CREATE TABLE ON " + db + ".* TO " + user)
	require.NoError(t, runOtel())
	var dirty uint8
	require.NoError(t, admin.Get(&dirty, "SELECT dirty FROM otel_schema_migrations ORDER BY sequence DESC LIMIT 1"))
	assert.Zero(t, dirty)

	for _, e := range hook.AllEntries() {
		t.Errorf("a retry every minute must not log a line: %s", e.Message)
	}
}

func TestUpOtelAppliesTheMissingMigrationsInOrder(t *testing.T) {
	t.Parallel()

	dsn, db := otelTestDB(t, "otel_test_order")
	conn, err := sql.Open("clickhouse", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, conn.Close()) })
	dst, err := chmigrate.WithInstance(conn, &chmigrate.Config{MigrationsTable: otelMigrationsTable})
	require.NoError(t, err)

	files := map[string]string{
		"01_a.up.sql": "CREATE TABLE a (x UInt8) ENGINE = Memory",
		"02_b.up.sql": "CREATE TABLE b AS missing",
	}
	up := func() error {
		src, err := bindata.WithInstance(bindata.Resource(slices.Collect(maps.Keys(files)), func(name string) ([]byte, error) {
			return []byte(files[name]), nil
		}))
		require.NoError(t, err)
		return upOtel(conn, src, dst)
	}
	version := func() (int, bool) {
		v, dirty, err := dst.Version()
		require.NoError(t, err)
		return v, dirty
	}

	require.ErrorContains(t, up(), "missing")
	v, dirty := version()
	assert.Equal(t, 2, v)
	assert.True(t, dirty)

	// Only the failed migration and the new one run: a can't be created twice.
	files["02_b.up.sql"] = "CREATE TABLE b AS a"
	files["03_c.up.sql"] = "CREATE TABLE c AS b"
	require.NoError(t, up())
	require.NoError(t, up())
	v, dirty = version()
	assert.Equal(t, 3, v)
	assert.False(t, dirty)

	var rows int
	require.NoError(t, db.Get(&rows, "SELECT count() FROM "+otelMigrationsTable))
	assert.Equal(t, 7, rows, "a call with nothing to do must write nothing")
}

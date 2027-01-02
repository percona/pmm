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
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/api/common"
	otelv1 "github.com/percona/pmm/api/otel/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/tests"
	"github.com/percona/pmm/utils/logger"
)

func newMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()

	db, m, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, m.ExpectationsWereMet())
		m.ExpectClose()
		assert.NoError(t, db.Close())
	})
	return db, m
}

// testStorage is a Storage on mocks: one for PMM's user on each host, one for the writer, one for the data source user.
type testStorage struct {
	*Storage

	hosts      []sqlmock.Sqlmock
	writer     sqlmock.Sqlmock
	datasource sqlmock.Sqlmock
}

func newTestStorage(t *testing.T, database string, hosts int) *testStorage {
	t.Helper()

	ts := &testStorage{Storage: &Storage{database: database, writerName: "otel_writer"}}
	for range hosts {
		db, m := newMockDB(t)
		ts.Storage.hosts = append(ts.Storage.hosts, db)
		ts.hosts = append(ts.hosts, m)
	}
	ts.main = ts.Storage.hosts[0]
	ts.Storage.writer, ts.writer = newMockDB(t)
	ts.Storage.datasource, ts.datasource = newMockDB(t)
	return ts
}

func denied(text string) error {
	return &clickhouse.Exception{Code: codeAccessDenied, Name: "DB::Exception", Message: text}
}

func row(columns ...driver.Value) *sqlmock.Rows {
	names := make([]string, len(columns))
	for i := range names {
		names[i] = "c"
	}
	return sqlmock.NewRows(names).AddRow(columns...)
}

// expectTable makes a host say that the logs table is PMM's.
func expectTable(m sqlmock.Sqlmock) {
	m.ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(20, 1))
}

const (
	queryTable = "SELECT count(), countIf(name = 'PmmNodeId') FROM system.columns WHERE database = ? AND table = 'logs'"
	queryBytes = "SELECT sum(bytes_on_disk) FROM system.parts WHERE database = ? AND table IN ('logs') AND active"
	queryLog   = "SELECT count(), argMax(exception, event_time), max(event_time) FROM system.query_log " +
		"WHERE event_date >= yesterday() AND event_time > now() - INTERVAL 10 MINUTE AND user = ? AND query_kind = 'Insert' AND exception != ''"
	queryProbe   = "INSERT INTO otel.logs (Body) SELECT '' WHERE 0"
	queryPurge   = "ALTER TABLE otel.logs DROP PARTITION ALL SETTINGS max_partition_size_to_drop = 0"
	querySenders = "SELECT PmmNodeId, count() FROM otel.logs WHERE TimestampTime > now() - INTERVAL 1 HOUR GROUP BY PmmNodeId ORDER BY count() DESC LIMIT 5"
	queryRead    = "SELECT 1 FROM otel.logs WHERE 0"
)

// testAPI is an API on mocks whose ClickHouse answers that all is well, unless a test says something else before status.
type testAPI struct {
	*API

	service     *Service
	cleaner     *Cleaner
	storage     *testStorage
	supervisord *mockSupervisordService
	pg          sqlmock.Sqlmock

	table, bytes, probe, log, senders, read func()
}

func newTestAPI(t *testing.T) *testAPI {
	t.Helper()

	pg, pgMock := newMockDB(t)
	ta := &testAPI{storage: newTestStorage(t, "otel", 1), supervisord: newMockSupervisordService(t), pg: pgMock}
	ta.service = New(Params{})
	ta.cleaner = NewCleaner(nil, nil, false)
	ta.API = NewAPI(APIParams{
		Cleaner:     ta.cleaner,
		DB:          reform.NewDB(pg, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
		Service:     ta.service,
		Storage:     ta.storage.Storage,
		Supervisord: ta.supervisord,
	})

	ch := ta.storage.hosts[0]
	ta.table = func() { expectTable(ch) }
	ta.bytes = func() { ch.ExpectQuery(queryBytes).WithArgs("otel").WillReturnRows(row(1024)) }
	ta.probe = func() { ta.storage.writer.ExpectExec(queryProbe).WillReturnResult(sqlmock.NewResult(0, 0)) }
	ta.log = func() { ch.ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnRows(row(0, "", time.Time{})) }
	ta.senders = func() { ch.ExpectQuery(querySenders).WillReturnRows(sqlmock.NewRows([]string{"id", "n"})) }
	ta.read = func() {
		ta.storage.datasource.ExpectExec(queryRead).WillReturnError(denied("grafana: Not enough privileges"))
	}
	return ta
}

// status returns the answer of a server with the given settings and pause reason.
func (ta *testAPI) status(t *testing.T, settings, pauseReason, program string) *otelv1.GetStatusResponse {
	t.Helper()

	ta.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(settings))
	ta.pg.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").
		WillReturnRows(row(pauseReason, pauseReason == models.OtelPausedByDisk, 42, time.Now()))
	ta.supervisord.On("ProgramStatus", mock.Anything, "otel-collector").Return(program).Once()
	for _, expect := range []func(){ta.table, ta.bytes, ta.probe, ta.log, ta.senders, ta.read} {
		if expect != nil {
			expect()
		}
	}
	res, err := ta.GetStatus(t.Context(), &otelv1.GetStatusRequest{})
	require.NoError(t, err)
	return res
}

func TestGetStatusSumsOtelParts(t *testing.T) {
	t.Parallel()

	for program, running := range map[string]bool{"RUNNING": true, "BACKOFF": false, "": false} {
		res := newTestAPI(t).status(t, enabledRow, "", program)
		assert.True(t, res.CollectorEnabled)
		assert.Equal(t, running, res.CollectorRunning, program)
		assert.Equal(t, uint64(1024), res.DiskBytes)
		assert.Equal(t, uint32(42), res.DiskUsedPercent)
		assert.Empty(t, res.LastError)
		assert.False(t, res.IngestPaused)
		assert.Empty(t, res.TopSenders)
		assert.False(t, res.DatasourceReadsLogs)
	}
}

func TestGetStatusReportsPause(t *testing.T) {
	t.Parallel()

	for _, reason := range []string{models.OtelPausedByDisk, models.OtelPausedByDatasource, models.OtelPausedByForeignTable} {
		res := newTestAPI(t).status(t, enabledRow, reason, "STOPPED")
		assert.True(t, res.IngestPaused)
		assert.Equal(t, reason, res.IngestPauseReason)

		// Nothing is paused while OTEL is off, although the last reason is still stored.
		res = newTestAPI(t).status(t, disabledRow, reason, "STOPPED")
		assert.False(t, res.CollectorEnabled)
		assert.False(t, res.IngestPaused)
		assert.Empty(t, res.IngestPauseReason)
	}
}

func TestGetStatusReportsWriterProbeFailure(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.probe = func() { ta.storage.writer.ExpectExec(queryProbe).WillReturnError(errors.New("code: 497")) }
	assert.Equal(t, "otel_writer can't insert into otel.logs: code: 497", ta.status(t, enabledRow, "", "RUNNING").LastError)
}

func TestGetStatusReportsRefusedInserts(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.log = func() {
		ta.storage.hosts[0].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnRows(row(3, "Too many partitions", time.Now()))
	}
	assert.Equal(t, "ClickHouse refused 3 inserts in the last 10 minutes: Too many partitions",
		ta.status(t, enabledRow, "", "RUNNING").LastError)

	// An external ClickHouse may keep no query log.
	ta = newTestAPI(t)
	ta.log = func() {
		ta.storage.hosts[0].ExpectQuery(queryLog).WithArgs("otel_writer").
			WillReturnError(&clickhouse.Exception{Code: 60, Message: "Unknown table system.query_log"})
	}
	assert.Empty(t, ta.status(t, enabledRow, "", "RUNNING").LastError)
}

func TestGetStatusReportsDefaultPasswords(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.service.externalDefaultPasswords = true
	ta.probe = func() { ta.storage.writer.ExpectExec(queryProbe).WillReturnError(errors.New("code: 516")) }
	assert.Equal(t, "the OpenTelemetry Collector can't run: an external ClickHouse needs both OTEL passwords: "+
		"set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD and PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables",
		ta.status(t, enabledRow, "", "STOPPED").LastError)

	// While OTEL is off, nothing has to run.
	assert.Empty(t, func() string {
		ta := newTestAPI(t)
		ta.service.externalDefaultPasswords = true
		return ta.status(t, disabledRow, "", "STOPPED").LastError
	}())
}

func TestGetStatusReportsMissingQueryLogGrant(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.log = func() {
		ta.storage.hosts[0].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnError(denied("pmm: Not enough privileges"))
	}
	assert.Equal(t, "PMM can't read system.query_log in ClickHouse", ta.status(t, enabledRow, "", "RUNNING").LastError)

	// Every other error matters more.
	message := "can't drop"
	ta = newTestAPI(t)
	ta.cleaner.lastError.Store(&message)
	ta.log = func() {
		ta.storage.hosts[0].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnError(denied("pmm: Not enough privileges"))
	}
	assert.Equal(t, message, ta.status(t, enabledRow, "", "RUNNING").LastError)

	// A collector that can't start matters more than data that can't be deleted.
	message2 := "can't start"
	ta = newTestAPI(t)
	ta.cleaner.lastError.Store(&message)
	ta.service.lastError.Store(&message2)
	assert.Equal(t, message2, ta.status(t, enabledRow, "", "RUNNING").LastError)
}

func TestGetStatusReportsMissingPartsGrant(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.bytes = func() {
		ta.storage.hosts[0].ExpectQuery(queryBytes).WithArgs("otel").WillReturnError(denied("pmm: Not enough privileges. " +
			"To execute this query, it's necessary to have the grant SELECT(active, bytes_on_disk, database, `table`) ON system.parts"))
	}
	res := ta.status(t, enabledRow, "", "RUNNING")
	assert.Equal(t, "PMM can't read system.parts in ClickHouse", res.LastError)
	assert.Zero(t, res.DiskBytes)
	assert.True(t, res.CollectorRunning)
}

func TestGetStatusReportsMissingSchema(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		expect func(e *sqlmock.ExpectedQuery)
		want   string
	}{
		"no table": {
			func(e *sqlmock.ExpectedQuery) { e.WillReturnRows(row(0, 0)) },
			"the database otel or its table logs is missing in ClickHouse, see qan-api2.log",
		},
		"another table": {
			func(e *sqlmock.ExpectedQuery) { e.WillReturnRows(row(2, 0)) },
			"the table otel.logs in ClickHouse is not PMM's: set PMM_CLICKHOUSE_OTEL_DATABASE to the name of another database",
		},
		"no ClickHouse": {
			func(e *sqlmock.ExpectedQuery) { e.WillReturnError(errors.New("connection refused")) },
			"PMM can't reach ClickHouse: connection refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ta := newTestAPI(t)
			ta.table = func() { tc.expect(ta.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel")) }
			ta.bytes, ta.probe, ta.log, ta.senders, ta.read = nil, nil, nil, nil, nil
			assert.Equal(t, tc.want, ta.status(t, enabledRow, "", "RUNNING").LastError)
		})
	}
}

func TestGetStatusDatasourceReadsLogs(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"reads":         {nil, true},
		"denied":        {denied("grafana: Not enough privileges"), false},
		"no connection": {errors.New("connection refused"), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ta := newTestAPI(t)
			ta.read = func() {
				e := ta.storage.datasource.ExpectExec(queryRead)
				if tc.err != nil {
					e.WillReturnError(tc.err)
					return
				}
				e.WillReturnResult(sqlmock.NewResult(0, 0))
			}
			assert.Equal(t, tc.want, ta.status(t, enabledRow, "", "RUNNING").DatasourceReadsLogs)
		})
	}
}

func TestGetStatusTopSenders(t *testing.T) {
	t.Parallel()

	now := time.Now()
	ta := newTestAPI(t)
	ta.now = func() time.Time { return now }
	senders := func() {
		ta.storage.hosts[0].ExpectQuery(querySenders).WillReturnRows(sqlmock.NewRows([]string{"id", "n"}).AddRow("n2", 20).AddRow("n1", 10))
		columns := models.NodeTable.Columns()
		n1 := make([]driver.Value, len(columns))
		for i, c := range columns {
			switch c {
			case "node_id":
				n1[i] = "n1"
			case "node_name":
				n1[i] = "db1"
			case "node_type":
				n1[i] = "generic"
			case "machine_id", "container_id", "container_name", "region", "custom_labels":
			case "created_at", "updated_at":
				n1[i] = now
			case "is_pmm_server_node":
				n1[i] = false
			default:
				n1[i] = ""
			}
		}
		ta.pg.ExpectQuery(`SELECT "nodes"."`+strings.Join(columns, `", "nodes"."`)+`" FROM "nodes" WHERE node_id IN ($1, $2) ORDER BY node_id`).
			WithArgs("n2", "n1").WillReturnRows(sqlmock.NewRows(columns).AddRow(n1...))
	}
	assertSenders := func(res *otelv1.GetStatusResponse) {
		require.Len(t, res.TopSenders, 2)
		assert.True(t, proto.Equal(&otelv1.TopSender{NodeId: "n2", Records: 20}, res.TopSenders[0]))
		assert.True(t, proto.Equal(&otelv1.TopSender{NodeId: "n1", NodeName: "db1", Records: 10}, res.TopSenders[1]))
	}

	ta.senders = senders
	assertSenders(ta.status(t, enabledRow, "", "RUNNING"))

	now = now.Add(59 * time.Second)
	ta.senders, ta.read = nil, nil
	assertSenders(ta.status(t, enabledRow, "", "RUNNING"))

	now = now.Add(2 * time.Second)
	ta.senders = func() { ta.storage.hosts[0].ExpectQuery(querySenders).WillReturnError(errors.New("timeout")) }
	ta.read = func() { ta.storage.datasource.ExpectExec(queryRead).WillReturnError(errors.New("timeout")) }
	res := ta.status(t, enabledRow, "", "RUNNING")
	assert.Empty(t, res.TopSenders)
	assert.Empty(t, res.LastError)
}

func TestGetStatusWithoutAnAnswerFromPostgreSQL(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ta := newTestAPI(t)
		ta.senders = func() {
			ta.storage.hosts[0].ExpectQuery(querySenders).WillReturnRows(sqlmock.NewRows([]string{"id", "n"}).AddRow("n1", 10))
			ta.pg.ExpectQuery(`SELECT "nodes"."` + strings.Join(models.NodeTable.Columns(), `", "nodes"."`) +
				`" FROM "nodes" WHERE node_id IN ($1) ORDER BY node_id`).WithArgs("n1").
				WillDelayFor(time.Hour).WillReturnRows(sqlmock.NewRows([]string{"node_id"}))
		}
		ta.read = func() { ta.storage.datasource.ExpectExec(queryRead).WillReturnResult(sqlmock.NewResult(0, 0)) }

		start := time.Now()
		res := ta.status(t, enabledRow, "", "RUNNING")
		assert.Equal(t, 20*time.Second, time.Since(start))
		assert.Empty(t, res.TopSenders)
		// The other answer doesn't get lost with it.
		assert.True(t, res.DatasourceReadsLogs)

		ta.senders, ta.read = nil, nil
		assert.True(t, ta.status(t, enabledRow, "", "RUNNING").DatasourceReadsLogs)
		assert.Equal(t, 20*time.Second, time.Since(start))
	})
}

func TestGetStatusUsesTheConfiguredDatabase(t *testing.T) {
	t.Parallel()

	ts := newTestStorage(t, "logs2", 1)
	ts.hosts[0].ExpectQuery(queryTable).WithArgs("logs2").WillReturnRows(row(20, 1))
	ts.hosts[0].ExpectQuery(queryBytes).WithArgs("logs2").WillReturnRows(row(1))
	ts.writer.ExpectExec("INSERT INTO logs2.logs (Body) SELECT '' WHERE 0").WillReturnResult(sqlmock.NewResult(0, 0))
	ts.datasource.ExpectExec("SELECT 1 FROM logs2.logs WHERE 0").WillReturnResult(sqlmock.NewResult(0, 0))
	ts.hosts[0].ExpectQuery(queryTable).WithArgs("logs2").WillReturnRows(row(20, 1))
	ts.hosts[0].ExpectExec("ALTER TABLE logs2.logs DROP PARTITION ALL SETTINGS max_partition_size_to_drop = 0").WillReturnResult(sqlmock.NewResult(0, 0))

	require.NoError(t, ts.checkTable(t.Context(), ts.main))
	_, err := ts.diskBytes(t.Context())
	require.NoError(t, err)
	require.NoError(t, ts.probeWriter(t.Context()))
	_, err = ts.probeDatasource(t.Context())
	require.NoError(t, err)
	require.NoError(t, ts.purge(t.Context()))
}

func TestGetStatusReadsQueryLogOfEachNode(t *testing.T) {
	t.Parallel()

	ts := newTestStorage(t, "otel", 3)
	latest := time.Now()
	ts.hosts[0].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnRows(row(2, "old", latest.Add(-time.Minute)))
	ts.hosts[1].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnRows(row(3, "new", latest))
	ts.hosts[2].ExpectQuery(queryLog).WithArgs("otel_writer").WillReturnError(errors.New("connection refused"))

	n, exception, err := ts.refusedInserts(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(5), n)
	assert.Equal(t, "new", exception)
}

func TestDiskBytesOfTheLargestNode(t *testing.T) {
	t.Parallel()

	ts := newTestStorage(t, "otel", 3)
	ts.hosts[0].ExpectQuery(queryBytes).WithArgs("otel").WillReturnRows(row(10))
	ts.hosts[1].ExpectQuery(queryBytes).WithArgs("otel").WillReturnRows(row(30))
	ts.hosts[2].ExpectQuery(queryBytes).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	n, err := ts.diskBytes(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(30), n)

	// No node answers.
	ts = newTestStorage(t, "otel", 2)
	for _, h := range ts.hosts {
		h.ExpectQuery(queryBytes).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	}
	_, err = ts.diskBytes(t.Context())
	require.EqualError(t, err, "connection refused")

	// One node refuses.
	ts = newTestStorage(t, "otel", 2)
	ts.hosts[0].ExpectQuery(queryBytes).WithArgs("otel").WillReturnRows(row(10))
	ts.hosts[1].ExpectQuery(queryBytes).WithArgs("otel").WillReturnError(denied("no grant"))
	n, err = ts.diskBytes(t.Context())
	require.EqualError(t, err, denied("no grant").Error())
	assert.Equal(t, uint64(10), n)
}

func TestPurgeDropsOnlyDataTables(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	expectTable(ta.storage.hosts[0])
	ta.storage.hosts[0].ExpectExec(queryPurge).WillReturnResult(sqlmock.NewResult(0, 0))
	res, err := ta.Purge(t.Context(), &otelv1.PurgeRequest{})
	require.NoError(t, err)
	assert.Equal(t, &otelv1.PurgeResponse{}, res)

	expectTable(ta.storage.hosts[0])
	ta.storage.hosts[0].ExpectExec(queryPurge).WillReturnError(errors.New("connection refused"))
	res, err = ta.Purge(t.Context(), &otelv1.PurgeRequest{})
	assert.Nil(t, res)
	tests.AssertGRPCError(t, status.New(codes.Unavailable, "Failed to delete the logs: connection refused."), err)
}

func TestPurgeLeavesAnotherTableAlone(t *testing.T) {
	t.Parallel()

	ta := newTestAPI(t)
	ta.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
	res, err := ta.Purge(t.Context(), &otelv1.PurgeRequest{})
	assert.Nil(t, res)
	tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "Failed to delete the logs: the table otel.logs in ClickHouse is not PMM's: "+
		"set PMM_CLICKHOUSE_OTEL_DATABASE to the name of another database."), err)
}

func TestTestMasking(t *testing.T) {
	t.Parallel()

	const stored = `{"otel":{"collector_enabled":true,"mask_names":["badge_no"],"mask_patterns":["EMP-1$"]}}`
	for _, tc := range []struct {
		name     string
		text     string
		names    *common.StringArray
		patterns *common.StringArray
		want     string
	}{
		{"built-in", "login password=hunter2", nil, nil, "login password=[REDACTED]"},
		{"stored name", "a badge_no=7", nil, nil, "a badge_no=[REDACTED]"},
		{"stored pattern", "a EMP-1", nil, nil, "a [REDACTED]"},
		{"new name", "a desk=7", &common.StringArray{Values: []string{"desk"}}, nil, "a desk=[REDACTED]"},
		{"new name replaces the stored one", "a badge_no=7", &common.StringArray{Values: []string{"desk"}}, nil, "a badge_no=7"},
		{"stored pattern next to a new name", "a EMP-1", &common.StringArray{Values: []string{"desk"}}, nil, "a [REDACTED]"},
		{"new pattern", "a X-9 b", nil, &common.StringArray{Values: []string{"X-[0-9]"}}, "a [REDACTED] b"},
		{"no pattern", "a EMP-1", nil, &common.StringArray{}, "a EMP-1"},
		{"built-in without stored rules", "password=hunter2", &common.StringArray{}, &common.StringArray{}, "password=[REDACTED]"},
		{"fields", `{"badge_no":7,"user":"bob"}`, nil, nil, `{"badge_no":"[REDACTED]","user":"bob"}`},
		{"empty", "", nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ta := newTestAPI(t)
			ta.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(stored))
			res, err := ta.TestMasking(t.Context(), &otelv1.TestMaskingRequest{Text: tc.text, MaskNames: tc.names, MaskPatterns: tc.patterns})
			require.NoError(t, err)
			assert.Equal(t, tc.want, res.Text)
		})
	}

	t.Run("repeated rules count once", func(t *testing.T) {
		t.Parallel()

		ta := newTestAPI(t)
		ta.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(stored))
		res, err := ta.TestMasking(t.Context(), &otelv1.TestMaskingRequest{
			Text:         "a X-9 desk=7",
			MaskNames:    &common.StringArray{Values: slices.Repeat([]string{"desk"}, 30)},
			MaskPatterns: &common.StringArray{Values: slices.Repeat([]string{"X-[0-9]"}, 30)},
		})
		require.NoError(t, err)
		assert.Equal(t, "a [REDACTED] desk=[REDACTED]", res.Text)
	})

	t.Run("broken pattern", func(t *testing.T) {
		t.Parallel()

		ta := newTestAPI(t)
		ta.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(stored))
		res, err := ta.TestMasking(t.Context(), &otelv1.TestMaskingRequest{Text: "a", MaskPatterns: &common.StringArray{Values: []string{"EMP-("}}})
		assert.Nil(t, res)
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument,
			"Invalid argument: otel mask rules: pattern 'EMP-(': missing closing )."), err)
	})
}

func TestTestMaskingRequestLimitsTheText(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&otelv1.TestMaskingRequest{Text: strings.Repeat("a", 64<<10)}).Validate())
	require.EqualError(t, (&otelv1.TestMaskingRequest{Text: strings.Repeat("a", 64<<10+1)}).Validate(),
		"invalid TestMaskingRequest.Text: value length must be at most 65536 bytes")
}

// pmm-managed logs requests and answers at the debug level.
func TestTestMaskingTextIsNotLogged(t *testing.T) {
	t.Parallel()

	for _, msg := range []proto.Message{&otelv1.TestMaskingRequest{Text: "hunter2"}, &otelv1.TestMaskingResponse{Text: "hunter2"}} {
		assert.NotContains(t, prototext.Format(logger.RedactMessage(msg)), "hunter2")
	}
}

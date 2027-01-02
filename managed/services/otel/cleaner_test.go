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
	"cmp"
	"context"
	"errors"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

const (
	queryParts = "SELECT table, partition_id, disk_name, active, sum(bytes_on_disk) FROM system.parts " +
		"WHERE database = ? AND table IN ('logs') GROUP BY table, partition_id, disk_name, active"
	queryDisks = "SELECT name, free_space, total_space FROM system.disks WHERE name IN (" +
		"SELECT arrayJoin(disks) FROM system.storage_policies WHERE policy_name IN (" +
		"SELECT storage_policy FROM system.tables WHERE database = ? AND name IN ('logs')))"
	updateState = "UPDATE otel_state SET pause_reason = $1, disk_paused = $2, disk_used_percent = $3, " +
		"evaluated_at = CASE WHEN evaluated_at IS NOT DISTINCT FROM $5::timestamp THEN $4::timestamp END RETURNING evaluated_at"

	pauseOffRow = `{"otel":{"collector_enabled":true,"logs_retention_days":7,"traces_retention_days":7,"max_disk_gb":10,"disk_pause_enabled":false}}`
)

// part is a row of queryParts, in GB.
type part struct {
	id       string
	size     uint64
	inactive bool
}

type testCleaner struct {
	*Cleaner

	storage *testStorage
	pg      sqlmock.Sqlmock
	// What the last expectStart returned as the time of the check before.
	checkedBefore any
}

func newTestCleaner(t *testing.T, hosts int) *testCleaner {
	t.Helper()

	return newTestCleanerWithPasswords(t, hosts, false)
}

func newTestCleanerWithPasswords(t *testing.T, hosts int, externalDefaultPasswords bool) *testCleaner {
	t.Helper()

	pg, pgMock := newMockDB(t)
	tc := &testCleaner{storage: newTestStorage(t, "otel", hosts), pg: pgMock}
	tc.Cleaner = NewCleaner(reform.NewDB(pg, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), tc.storage.Storage, externalDefaultPasswords)
	tc.now = func() time.Time { return testNow }
	return tc
}

var testNow = time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

// expectStart expects the reads of a pass from PostgreSQL. Until the first pass stored a state, evaluated is false.
func (tc *testCleaner) expectStart(settings, pauseReason string, evaluated bool) {
	tc.expectStartWithDisk(settings, pauseReason, pauseReason == models.OtelPausedByDisk, evaluated)
}

func (tc *testCleaner) expectStartWithDisk(settings, pauseReason string, diskPaused, evaluated bool) {
	var evaluatedAt any
	if evaluated {
		evaluatedAt = testNow
	}
	tc.checkedBefore = evaluatedAt
	tc.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(settings))
	tc.pg.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").
		WillReturnRows(row(pauseReason, diskPaused, 42, evaluatedAt))
}

// expectRead makes the check of the data source user return err.
func (tc *testCleaner) expectRead(err error) {
	e := tc.storage.datasource.ExpectExec(queryRead)
	if err != nil {
		e.WillReturnError(err)
		return
	}
	e.WillReturnResult(sqlmock.NewResult(0, 0))
}

// expectHost makes a host return the parts and one disk of 100 GB.
func (tc *testCleaner) expectHost(i int, usedPercent uint64, parts ...part) {
	rows := sqlmock.NewRows([]string{"table", "id", "disk", "active", "size"})
	for _, p := range parts {
		active := 1
		if p.inactive {
			active = 0
		}
		rows.AddRow("logs", p.id, "default", active, p.size*gb)
	}
	if i == 0 {
		expectTable(tc.storage.hosts[0])
	}
	tc.storage.hosts[i].ExpectQuery(queryParts).WithArgs("otel").WillReturnRows(rows)
	tc.storage.hosts[i].ExpectQuery(queryDisks).WithArgs("otel").WillReturnRows(row("default", (100-usedPercent)*gb, 100*gb))
}

func (tc *testCleaner) expectToday() {
	tc.storage.hosts[0].ExpectQuery("SELECT today()").WillReturnRows(row(time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)))
}

func (tc *testCleaner) expectDrop(id string) *sqlmock.ExpectedExec {
	expectTable(tc.storage.hosts[0])
	return tc.storage.hosts[0].ExpectExec("ALTER TABLE otel.logs DROP PARTITION ID '" + id + "' SETTINGS max_partition_size_to_drop = 0").
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func (tc *testCleaner) expectState(pauseReason string, usedPercent int) {
	tc.expectStateWithDisk(pauseReason, pauseReason == models.OtelPausedByDisk, usedPercent)
}

func (tc *testCleaner) expectStateWithDisk(pauseReason string, diskPaused bool, usedPercent int) {
	tc.expectSave(pauseReason, diskPaused, usedPercent, testNow).WillReturnRows(row(testNow))
}

func (tc *testCleaner) expectSave(pauseReason string, diskPaused bool, usedPercent int, evaluatedAt any) *sqlmock.ExpectedQuery {
	return tc.pg.ExpectQuery(updateState).WithArgs(pauseReason, diskPaused, usedPercent, evaluatedAt, tc.checkedBefore)
}

func (tc *testCleaner) dropped(reason string) float64 {
	return testutil.ToFloat64(tc.droppedPartitions.WithLabelValues(reason))
}

// requirePass runs a pass that has to succeed.
func (tc *testCleaner) requirePass(t *testing.T) {
	t.Helper()

	evaluated, err := tc.pass(t.Context())
	require.NoError(t, err)
	assert.True(t, evaluated)
}

var errNoRight = denied("grafana: Not enough privileges")

func TestCleanerDropsWithSizeLimitOff(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 1)
	// Three gauges, and a counter for each reason before the first deletion.
	assert.Equal(t, 6, testutil.CollectAndCount(tc.Cleaner))
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "20261001", size: 1}, part{id: "20261003", size: 1}, part{id: "20261010", size: 1})
	tc.expectToday()
	tc.expectDrop("20261001")
	tc.expectState("", 10)
	tc.requirePass(t)

	assert.InDelta(t, 1, tc.dropped("retention"), 0)
	assert.Zero(t, tc.dropped("cap"))
	assert.Zero(t, tc.dropped("disk"))
}

func TestCleanerUsesLargestReplicaSize(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 3)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "20261009", size: 4}, part{id: "20261010", size: 1})
	tc.expectHost(1, 20, part{id: "20261009", size: 12}, part{id: "20261010", size: 1})
	tc.storage.hosts[2].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	tc.expectToday()
	tc.expectDrop("20261009")
	tc.expectState("", 20)
	tc.requirePass(t)

	assert.InDelta(t, 1, tc.dropped("cap"), 0)
	assert.InDelta(t, 1, testutil.ToFloat64(tc.unreachable), 0)
	assert.Zero(t, testutil.ToFloat64(tc.overCap))
}

func TestLargestPartitions(t *testing.T) {
	t.Parallel()

	on := func(disk string, bytes uint64) Partition {
		return Partition{Table: "logs", ID: "20261009", Bytes: bytes, Disk: disk}
	}
	res := largestPartitions([]hostData{
		{partitions: []Partition{on("a", 4)}},
		{partitions: []Partition{on("a", 7), on("b", 5)}},
		{partitions: []Partition{on("a", 9)}},
	})
	require.Len(t, res, 1)
	assert.Equal(t, uint64(12), res[0].Bytes)
}

func TestCleanerNeverTouchesOtherTables(t *testing.T) {
	t.Parallel()

	// The mocks refuse every statement that isn't expected, so this pass drops nothing.
	tc := newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "all", size: 99}, part{id: "202601", size: 99}, part{id: "20261399", size: 99}, part{id: "2026010'", size: 99})
	tc.expectToday()
	tc.expectState("", 10)
	tc.requirePass(t)

	assert.Zero(t, testutil.ToFloat64(tc.overCap))
	assert.NotContains(t, dataTables, "otel_schema_migrations")
}

func TestCleanerLeavesAnotherTableAlone(t *testing.T) {
	t.Parallel()

	const notOurs = "the table otel.logs in ClickHouse is not PMM's: set PMM_CLICKHOUSE_OTEL_DATABASE to the name of another database"

	tc := newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
	tc.expectState(models.OtelPausedByForeignTable, 42)
	_, err := tc.pass(t.Context())
	require.EqualError(t, err, notOurs)
	assert.InDelta(t, 1, testutil.ToFloat64(tc.ingestPaused), 0)

	// Every user who reads the logs matters more.
	tc = newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(nil)
	tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
	tc.expectState(models.OtelPausedByDatasource, 42)
	_, err = tc.pass(t.Context())
	require.EqualError(t, err, notOurs)

	// No answer changes nothing.
	tc = newTestCleaner(t, 1)
	tc.expectStart(enabledRow, models.OtelPausedByForeignTable, true)
	tc.expectRead(errNoRight)
	tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	tc.expectState(models.OtelPausedByForeignTable, 42)
	_, err = tc.pass(t.Context())
	require.EqualError(t, err, "failed to check the logs table: connection refused")

	// It resumes with PMM's table.
	tc = newTestCleaner(t, 1)
	tc.expectStart(enabledRow, models.OtelPausedByForeignTable, true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10)
	tc.expectToday()
	tc.expectState("", 10)
	tc.requirePass(t)

	// The name of PMM's ClickHouse can lead to another server with each connection.
	tc = newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "20260901", size: 1}, part{id: "20260902", size: 1})
	tc.expectToday()
	tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
	tc.expectState(models.OtelPausedByForeignTable, 10)
	_, err = tc.pass(t.Context())
	require.EqualError(t, err, "failed to drop partition 20260901 of otel.logs: "+notOurs)
	assert.Zero(t, tc.dropped("retention"))
}

func TestCleanerDropsTheOthersAfterARefusedDrop(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "20260901", size: 1}, part{id: "20260902", size: 1})
	tc.expectToday()
	tc.expectDrop("20260901").WillReturnError(&clickhouse.Exception{Code: 1, Message: "refused"})
	tc.expectDrop("20260902")
	tc.expectState("", 10)
	_, err := tc.pass(t.Context())
	require.EqualError(t, err, "failed to drop partition 20260901 of otel.logs: code: 1, message: refused")
	assert.InDelta(t, 1, tc.dropped("retention"), 0)
}

func TestCleanerStopsDroppingWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 10, part{id: "20260901", size: 1}, part{id: "20260902", size: 1})
	tc.expectToday()
	tc.expectDrop("20260901").WillReturnError(errors.New("connection refused"))
	tc.expectState("", 10)
	_, err := tc.pass(t.Context())
	require.EqualError(t, err, "failed to drop partition 20260901 of otel.logs: connection refused")
	assert.Zero(t, tc.dropped("retention"))
}

func TestCleanerReportsOverCap(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		tc := newTestCleaner(t, 1)
		tc.expectStart(enabledRow, "", true)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 85, part{id: "20261010", size: 12})
		tc.expectToday()
		tc.expectState("disk", 85)

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			tc.Run(ctx)
			close(done)
		}()
		synctest.Wait()
		assert.InDelta(t, 1, testutil.ToFloat64(tc.overCap), 0)
		assert.InDelta(t, 1, testutil.ToFloat64(tc.ingestPaused), 0)

		// Another replica reports from here on.
		cancel()
		<-done
		assert.Zero(t, testutil.ToFloat64(tc.overCap))
		assert.Zero(t, testutil.ToFloat64(tc.ingestPaused))
	})
}

func TestCleanerPausesIngest(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		settings string
		before   string
		used     uint64
		after    string
	}{
		"Pause":     {settings: enabledRow, used: 80, after: "disk"},
		"Stay":      {settings: enabledRow, before: "disk", used: 77, after: "disk"},
		"Resume":    {settings: enabledRow, before: "disk", used: 74},
		"SwitchOff": {settings: pauseOffRow, before: "disk", used: 90},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 1)
			tc.expectStart(c.settings, c.before, true)
			tc.expectRead(errNoRight)
			tc.expectHost(0, c.used, part{id: "20261010", size: 1})
			tc.expectToday()
			tc.expectState(c.after, int(c.used))
			tc.requirePass(t)

			paused := 0.0
			if c.after != "" {
				paused = 1
			}
			assert.InDelta(t, paused, testutil.ToFloat64(tc.ingestPaused), 0)
		})
	}
}

func TestCleanerKeepsTheDiskPauseBehindAnotherReason(t *testing.T) {
	t.Parallel()

	const reads, foreign = models.OtelPausedByDatasource, models.OtelPausedByForeignTable
	for name, c := range map[string]struct {
		settings, before string
		diskBefore       bool
		reads, foreign   bool
		used             uint64
		after            string
		diskAfter        bool
	}{
		"DatasourceBegins": {before: "disk", diskBefore: true, reads: true, used: 77, after: reads, diskAfter: true},
		"DatasourceStays":  {before: reads, reads: true, used: 80, after: reads, diskAfter: true},
		"DatasourceEnds":   {before: reads, diskBefore: true, used: 77, after: "disk", diskAfter: true},
		"DiskEnds":         {before: reads, diskBefore: true, reads: true, used: 74, after: reads},
		"BothEnd":          {before: reads, diskBefore: true, used: 74},
		"NeverPaused":      {before: reads, used: 77},
		"ForeignBegins":    {before: "disk", diskBefore: true, foreign: true, used: 42, after: foreign, diskAfter: true},
		"ForeignEnds":      {before: foreign, diskBefore: true, used: 77, after: "disk", diskAfter: true},
		"SwitchOff":        {settings: pauseOffRow, before: foreign, diskBefore: true, foreign: true, used: 42, after: foreign},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 1)
			tc.expectStartWithDisk(cmp.Or(c.settings, enabledRow), c.before, c.diskBefore, true)
			if c.reads {
				tc.expectRead(nil)
			} else {
				tc.expectRead(errNoRight)
			}
			if c.foreign {
				tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
			} else {
				tc.expectHost(0, c.used, part{id: "20261010", size: 1})
				tc.expectToday()
			}
			tc.expectStateWithDisk(c.after, c.diskAfter, int(c.used))
			_, err := tc.pass(t.Context())
			if c.foreign {
				require.ErrorIs(t, err, errAnotherTable)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestCleanerKeepsTheStateWithoutDisks(t *testing.T) {
	t.Parallel()

	for reason, paused := range map[string]float64{"disk": 1, "": 0} {
		tc := newTestCleaner(t, 1)
		tc.expectStart(enabledRow, reason, true)
		tc.expectRead(errNoRight)
		expectTable(tc.storage.hosts[0])
		tc.storage.hosts[0].ExpectQuery(queryParts).WithArgs("otel").
			WillReturnRows(sqlmock.NewRows([]string{"table", "id", "disk", "active", "size"}).AddRow("logs", "20261001", "default", 1, gb))
		tc.storage.hosts[0].ExpectQuery(queryDisks).WithArgs("otel").
			WillReturnError(denied("pmm: Not enough privileges. To execute this query, it's necessary to have the grant SELECT(name) ON system.disks"))
		tc.expectToday()
		tc.expectDrop("20261001")
		tc.expectState(reason, 42)
		_, err := tc.pass(t.Context())
		require.Error(t, err)
		assert.Equal(t, "PMM can't read system.disks in ClickHouse", clickHouseError(err))
		assert.InDelta(t, paused, testutil.ToFloat64(tc.ingestPaused), 0)
	}
}

func TestCleanerKeepsTheDiskPauseWithoutAllReplicas(t *testing.T) {
	t.Parallel()

	noAnswer := func(tc *testCleaner) {
		tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(errors.New("i/o timeout"))
	}
	for name, c := range map[string]struct {
		settings, before string
		full             func(tc *testCleaner)
		after            string
		used             int
		err              string
	}{
		"Paused": {
			settings: enabledRow, before: "disk", full: noAnswer, after: "disk", used: 42,
			err: "ingest stays paused until all ClickHouse replicas answer: 1 of 2 did not",
		},
		"Answers":   {settings: enabledRow, before: "disk", full: func(tc *testCleaner) { tc.expectHost(1, 60) }, used: 60},
		"NotPaused": {settings: enabledRow, full: noAnswer, used: 40},
		"SwitchOff": {settings: pauseOffRow, before: "disk", full: noAnswer, used: 40},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 2)
			tc.expectStart(c.settings, c.before, true)
			tc.expectRead(errNoRight)
			tc.expectHost(0, 40, part{id: "20261010", size: 1})
			c.full(tc)
			tc.expectToday()
			tc.expectState(c.after, c.used)
			_, err := tc.pass(t.Context())
			if c.err == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, c.err)
		})
	}
}

// A replica that refuses the query must not stop the cleanup and the check of the disks of the others.
func TestCleanerGoesOnWithoutARefusingReplica(t *testing.T) {
	t.Parallel()

	const refused = "failed to read the stored partitions: code: 241, message: memory limit"
	for name, c := range map[string]struct {
		before string
		used   uint64
		after  string
		stored int
		err    string
	}{
		"Pause": {used: 90, after: "disk", stored: 90, err: refused},
		"Free":  {used: 40, stored: 40, err: refused},
		"Stay": {
			before: "disk", used: 40, after: "disk", stored: 42,
			err: refused + "\ningest stays paused until all ClickHouse replicas answer: 1 of 3 did not",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 3)
			tc.expectStart(enabledRow, c.before, true)
			tc.expectRead(errNoRight)
			tc.expectHost(0, c.used, part{id: "20261001", size: 1}, part{id: "20261010", size: 1})
			tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").
				WillReturnError(&clickhouse.Exception{Code: 241, Message: "memory limit"})
			tc.expectHost(2, 30)
			tc.expectToday()
			tc.expectDrop("20261001")
			tc.expectState(c.after, c.stored)
			evaluated, err := tc.pass(t.Context())
			require.EqualError(t, err, c.err)
			assert.True(t, evaluated)
			assert.InDelta(t, 1, tc.dropped("retention"), 0)
			assert.InDelta(t, 1, testutil.ToFloat64(tc.unreachable), 0)
		})
	}

	t.Run("All", func(t *testing.T) {
		t.Parallel()

		tc := newTestCleaner(t, 2)
		tc.expectStart(enabledRow, "disk", true)
		tc.expectRead(errNoRight)
		expectTable(tc.storage.hosts[0])
		tc.storage.hosts[0].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(errors.New("i/o timeout"))
		tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").
			WillReturnError(&clickhouse.Exception{Code: 241, Message: "memory limit"})
		tc.expectState("disk", 42)
		_, err := tc.pass(t.Context())
		require.EqualError(t, err, refused)
		assert.InDelta(t, 2, testutil.ToFloat64(tc.unreachable), 0)
	})
}

func TestCleanerChecksTheOtherDisks(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		settings, before string
		first, last      uint64
		after            string
		used             int
	}{
		"Pause":          {settings: enabledRow, first: 40, last: 90, after: "disk", used: 90},
		"Free":           {settings: enabledRow, first: 40, last: 50, used: 50},
		"StayBetween":    {settings: enabledRow, before: "disk", first: 40, last: 77, after: "disk", used: 77},
		"StayWithSpace":  {settings: enabledRow, before: "disk", first: 40, last: 30, after: "disk", used: 42},
		"SwitchOff":      {settings: pauseOffRow, before: "disk", first: 40, last: 90, used: 90},
		"SwitchOffSpace": {settings: pauseOffRow, before: "disk", first: 40, last: 30, used: 40},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 3)
			tc.expectStart(c.settings, c.before, true)
			tc.expectRead(errNoRight)
			tc.expectHost(0, c.first, part{id: "20261010", size: 1})
			tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").
				WillReturnRows(sqlmock.NewRows([]string{"table", "id", "disk", "active", "size"}))
			tc.storage.hosts[1].ExpectQuery(queryDisks).WithArgs("otel").WillReturnError(errors.New("i/o timeout"))
			tc.expectHost(2, c.last)
			tc.expectToday()
			tc.expectState(c.after, c.used)
			evaluated, err := tc.pass(t.Context())
			require.EqualError(t, err, "failed to read the disks: i/o timeout")
			assert.True(t, evaluated)
		})
	}

	t.Run("NoAnswerAndNoDisks", func(t *testing.T) {
		t.Parallel()

		tc := newTestCleaner(t, 2)
		tc.expectStart(enabledRow, "disk", true)
		tc.expectRead(errNoRight)
		expectTable(tc.storage.hosts[0])
		tc.storage.hosts[0].ExpectQuery(queryParts).WithArgs("otel").
			WillReturnRows(sqlmock.NewRows([]string{"table", "id", "disk", "active", "size"}))
		tc.storage.hosts[0].ExpectQuery(queryDisks).WithArgs("otel").WillReturnError(errors.New("i/o timeout"))
		tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(errors.New("connection refused"))
		tc.expectToday()
		tc.expectState("disk", 42)
		_, err := tc.pass(t.Context())
		require.EqualError(t, err, "failed to read the disks: i/o timeout\n"+
			"ingest stays paused until all ClickHouse replicas answer: 1 of 2 did not")
	})
}

func TestCleanerMakesRoomOnlyWithSwitchOn(t *testing.T) {
	t.Parallel()

	const roomRow = `{"otel":{"collector_enabled":true,"logs_retention_days":7,"traces_retention_days":7,"max_disk_gb":100}}`
	parts := []part{{id: "20261007", size: 10}, {id: "20261008", size: 10}, {id: "20261009", size: 10}, {id: "20261010", size: 20}}

	t.Run("On", func(t *testing.T) {
		t.Parallel()

		tc := newTestCleaner(t, 1)
		tc.expectStart(roomRow, "", true)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 85, parts...)
		tc.expectToday()
		tc.expectDrop("20261007")
		tc.expectDrop("20261008")
		tc.expectState("disk", 85)
		tc.requirePass(t)
		assert.InDelta(t, 2, tc.dropped("disk"), 0)

		// ClickHouse removes the dropped parts later, so the next pass must not delete more.
		tc.expectStart(roomRow, "disk", true)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 85, part{id: "20261007", size: 10, inactive: true}, part{id: "20261008", size: 10, inactive: true}, parts[2], parts[3])
		tc.expectToday()
		tc.expectState("disk", 85)
		tc.requirePass(t)
		assert.InDelta(t, 2, tc.dropped("disk"), 0)
	})

	t.Run("AfterTheCap", func(t *testing.T) {
		t.Parallel()

		// What the cap dropped in the same pass counts as freed too.
		tc := newTestCleaner(t, 1)
		tc.expectStart(enabledRow, "", true)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 80, part{id: "20261008", size: 45}, part{id: "20261009", size: 5})
		tc.expectToday()
		tc.expectDrop("20261008")
		tc.expectState("disk", 80)
		tc.requirePass(t)
		assert.InDelta(t, 1, tc.dropped("cap"), 0)
		assert.Zero(t, tc.dropped("disk"))
	})

	t.Run("Off", func(t *testing.T) {
		t.Parallel()

		tc := newTestCleaner(t, 1)
		tc.expectStart(strings.Replace(roomRow, `100}`, `100,"disk_pause_enabled":false}`, 1), "", true)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 85, parts...)
		tc.expectToday()
		tc.expectState("", 85)
		tc.requirePass(t)
		assert.Zero(t, tc.dropped("disk"))
	})
}

func TestCleanerIdleWhileOtelOff(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 1)
	tc.overCap.Set(1)
	tc.ingestPaused.Set(1)
	tc.unreachable.Set(1)
	// The collector must wait for a new check when OTEL is on again.
	tc.expectStartWithDisk(disabledRow, models.OtelPausedByDatasource, true, true)
	tc.expectSave(models.OtelPausedByDatasource, true, 42, nil).WillReturnRows(row(nil))
	evaluated, err := tc.pass(t.Context())
	require.NoError(t, err)
	assert.False(t, evaluated)

	assert.Zero(t, testutil.ToFloat64(tc.overCap))
	assert.Zero(t, testutil.ToFloat64(tc.ingestPaused))
	assert.Zero(t, testutil.ToFloat64(tc.unreachable))

	// The state is stored once.
	tc.expectStart(disabledRow, "", false)
	_, err = tc.pass(t.Context())
	require.NoError(t, err)

	tc.expectStart(disabledRow, "", true)
	tc.expectSave("", false, 42, nil).WillReturnError(errors.New("connection refused"))
	_, err = tc.pass(t.Context())
	require.ErrorContains(t, err, "connection refused")
}

// OTEL is turned off and on while a pass runs. Its check doesn't count, and the next one comes soon.
func TestCleanerChecksAgainWhenOtelIsTurnedOnDuringAPass(t *testing.T) {
	t.Parallel()

	tc := newTestCleaner(t, 1)
	tc.expectStart(enabledRow, "", true)
	tc.expectRead(errNoRight)
	tc.expectHost(0, 50)
	tc.expectToday()
	tc.expectSave("", false, 50, testNow).WillReturnRows(row(nil))
	evaluated, err := tc.pass(t.Context())
	require.NoError(t, err)
	assert.False(t, evaluated)
}

// The collector can't run there, and the database can hold the data of somebody else.
func TestCleanerLeavesAnExternalClickHouseWithDefaultPasswordsAlone(t *testing.T) {
	t.Parallel()

	tc := newTestCleanerWithPasswords(t, 1, true)
	tc.expectStart(enabledRow, "", true)
	// The mocks of ClickHouse refuse every statement.
	tc.expectSave("", false, 42, nil).WillReturnRows(row(nil))
	evaluated, err := tc.pass(t.Context())
	require.NoError(t, err)
	assert.False(t, evaluated)
}

func TestCleanerWaitsForTheFirstCheckOfTheDisks(t *testing.T) {
	t.Parallel()

	noAnswer := errors.New("connection refused")
	noParts := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"table", "id", "disk", "active", "size"}) }
	noDisks := func(tc *testCleaner) {
		expectTable(tc.storage.hosts[0])
		tc.storage.hosts[0].ExpectQuery(queryParts).WithArgs("otel").WillReturnRows(noParts())
		tc.storage.hosts[0].ExpectQuery(queryDisks).WithArgs("otel").WillReturnError(noAnswer)
		tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(noAnswer)
		tc.expectToday()
	}
	noReplica := func(tc *testCleaner) {
		expectTable(tc.storage.hosts[0])
		for _, h := range tc.storage.hosts {
			h.ExpectQuery(queryParts).WithArgs("otel").WillReturnError(noAnswer)
		}
	}
	for name, c := range map[string]struct {
		settings  string
		expect    func(tc *testCleaner)
		reason    string
		used      int
		evaluated bool
		err       string
	}{
		"NoDisks": {settings: enabledRow, expect: noDisks, used: 42, err: "failed to read the disks: connection refused"},
		"NoReplica": {
			settings: enabledRow, expect: noReplica, used: 42,
			err: "failed to read the stored partitions: connection refused",
		},
		"NoDay": {
			settings: enabledRow,
			expect: func(tc *testCleaner) {
				tc.expectHost(0, 90)
				tc.expectHost(1, 90)
				tc.storage.hosts[0].ExpectQuery("SELECT today()").WillReturnError(noAnswer)
			},
			used: 42, err: "failed to read the day from ClickHouse: connection refused",
		},
		"AnotherTable": {
			settings: enabledRow,
			expect: func(tc *testCleaner) {
				tc.storage.hosts[0].ExpectQuery(queryTable).WithArgs("otel").WillReturnRows(row(2, 0))
			},
			reason: models.OtelPausedByForeignTable, used: 42,
			err: "the table otel.logs in ClickHouse is not PMM's: set PMM_CLICKHOUSE_OTEL_DATABASE to the name of another database",
		},
		"OneReplica": {
			settings: enabledRow,
			expect: func(tc *testCleaner) {
				tc.expectHost(0, 10)
				tc.storage.hosts[1].ExpectQuery(queryParts).WithArgs("otel").WillReturnError(noAnswer)
				tc.expectToday()
			},
			used: 10, evaluated: true,
		},
		"SwitchOff": {
			settings: pauseOffRow, expect: noDisks, used: 42, evaluated: true,
			err: "failed to read the disks: connection refused",
		},
		"SwitchOffNoReplica": {
			settings: pauseOffRow, expect: noReplica, used: 42, evaluated: true,
			err: "failed to read the stored partitions: connection refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 2)
			tc.expectStart(c.settings, "", false)
			tc.expectRead(errNoRight)
			c.expect(tc)
			var evaluatedAt any
			if c.evaluated {
				evaluatedAt = testNow
			}
			tc.expectSave(c.reason, false, c.used, evaluatedAt).WillReturnRows(row(evaluatedAt))
			evaluated, err := tc.pass(t.Context())
			assert.Equal(t, c.evaluated, evaluated)
			if c.err == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, c.err)
		})
	}
}

// In HA, the replica that turns OTEL on can't trigger the cleaner of the leader.
func TestCleanerNoticesSoonThatOtelIsOn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		tc := newTestCleaner(t, 1)
		start := time.Now()
		var checked time.Duration
		tc.now = func() time.Time {
			checked = time.Since(start)
			return testNow
		}
		tc.expectStart(disabledRow, "", false)
		tc.expectStart(enabledRow, "", false)
		tc.expectRead(errNoRight)
		tc.expectHost(0, 95, part{id: "20261010", size: 1})
		tc.expectToday()
		tc.expectState("disk", 95)

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		go tc.Run(ctx)
		<-ctx.Done()
		synctest.Wait()
		assert.Equal(t, 10*time.Second, checked)
	})
}

func TestCleanerPausesWhileDatasourceReadsLogs(t *testing.T) {
	t.Parallel()

	// It wins over a full disk, and the switch of the disk pause doesn't change it.
	for settings, used := range map[string]uint64{enabledRow: 90, pauseOffRow: 10} {
		tc := newTestCleaner(t, 1)
		tc.expectStart(settings, "", true)
		tc.expectRead(nil)
		tc.expectHost(0, used, part{id: "20261010", size: 1})
		tc.expectToday()
		tc.expectStateWithDisk(models.OtelPausedByDatasource, used == 90, int(used))
		tc.requirePass(t)
		assert.InDelta(t, 1, testutil.ToFloat64(tc.ingestPaused), 0)
	}
}

func TestCleanerResumesAfterGrantFixed(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err   error
		used  uint64
		after string
	}{
		"Denied":                 {err: errNoRight, used: 10},
		"CanNotLogIn":            {err: &clickhouse.Exception{Code: codeAuthenticationFailed}, used: 10},
		"DeniedWithFullDisk":     {err: errNoRight, used: 85, after: models.OtelPausedByDisk},
		"DeniedBetweenTheLimits": {err: errNoRight, used: 77},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc := newTestCleaner(t, 1)
			tc.expectStart(enabledRow, models.OtelPausedByDatasource, true)
			tc.expectRead(c.err)
			tc.expectHost(0, c.used, part{id: "20261010", size: 1})
			tc.expectToday()
			tc.expectState(c.after, int(c.used))
			tc.requirePass(t)
		})
	}

	t.Run("NoAnswer", func(t *testing.T) {
		t.Parallel()

		tc := newTestCleaner(t, 1)
		tc.expectStart(enabledRow, models.OtelPausedByDatasource, true)
		tc.expectRead(errors.New("connection refused"))
		tc.expectHost(0, 10, part{id: "20261010", size: 1})
		tc.expectToday()
		tc.expectState(models.OtelPausedByDatasource, 10)
		_, err := tc.pass(t.Context())
		require.EqualError(t, err, "failed to check the data source user: connection refused")
	})
}

func TestCleanerWaitsForFirstProbeAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		tc := newTestCleaner(t, 1)
		start := time.Now()
		var passes []time.Duration
		tc.now = func() time.Time {
			passes = append(passes, time.Since(start))
			return testNow
		}
		for range 2 {
			tc.expectStart(enabledRow, "", false)
			tc.expectRead(errors.New("connection refused"))
		}
		for _, evaluated := range []bool{false, true} {
			tc.expectStart(enabledRow, "", evaluated)
			tc.expectRead(errNoRight)
			tc.expectHost(0, 10, part{id: "20261010", size: 1})
			tc.expectToday()
			tc.expectState("", 10)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		go tc.Run(ctx)
		time.Sleep(time.Second)
		assert.Equal(t, "failed to check the data source user: connection refused", tc.LastError())
		<-ctx.Done()
		synctest.Wait()
		assert.Equal(t, []time.Duration{20 * time.Second, 20*time.Second + 2*time.Minute}, passes)
		assert.Empty(t, tc.LastError())
	})
}

// The text of an error can hold a port or a connection ID, so it is another one on each pass.
func TestCleanerLogsAFailureOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		tc := newTestCleaner(t, 1)
		logger, hook := logtest.NewNullLogger()
		tc.l = logrus.NewEntry(logger)
		for _, text := range []string{"port 1", "port 2", "", "port 3"} {
			if text == "" {
				tc.expectStart(enabledRow, "", true)
				tc.expectRead(errNoRight)
				tc.expectHost(0, 10, part{id: "20261010", size: 1})
				tc.expectToday()
				tc.expectState("", 10)
				continue
			}
			tc.pg.ExpectQuery("SELECT settings FROM settings").WillReturnError(errors.New(text))
		}

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			tc.Run(ctx)
			close(done)
		}()
		// Two passes 10 seconds apart, one that succeeds, and one 2 minutes later.
		time.Sleep(15 * time.Second)
		assert.Equal(t, "failed to select settings: port 2", tc.LastError())
		time.Sleep(2*time.Minute + 10*time.Second)
		cancel()
		<-done

		messages := make([]string, 0, 3)
		for _, e := range hook.AllEntries() {
			messages = append(messages, e.Message)
		}
		assert.Equal(t, []string{
			"Failed to check the stored OpenTelemetry data, retrying: failed to select settings: port 1.",
			"The check of the stored OpenTelemetry data works again.",
			"Failed to check the stored OpenTelemetry data, retrying: failed to select settings: port 3.",
		}, messages)
	})
}

func TestCleanerTrigger(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		tc := newTestCleaner(t, 1)
		tc.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(disabledRow))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			tc.Run(ctx)
			close(done)
		}()
		time.Sleep(time.Second)
		require.NoError(t, tc.pg.ExpectationsWereMet())

		// Two triggers before the next pass count as one.
		tc.pg.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(disabledRow))
		tc.Trigger()
		tc.Trigger()
		time.Sleep(time.Second)
		require.NoError(t, tc.pg.ExpectationsWereMet())
		cancel()
		<-done
	})
}

// TestCleanerLeavesNoGoroutines runs passes against a port that nobody listens on.
func TestCleanerLeavesNoGoroutines(t *testing.T) { //nolint:paralleltest
	pg, pgMock := newMockDB(t)
	storage, err := NewStorage(StorageParams{
		URL:        &url.URL{Scheme: "clickhouse", User: url.User("pmm"), Host: "127.0.0.1:1"},
		Nodes:      "127.0.0.1,localhost",
		Database:   "otel",
		Writer:     url.User("otel_writer"),
		Datasource: url.User("grafana"),
	})
	require.NoError(t, err)
	c := NewCleaner(reform.NewDB(pg, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), storage, false)

	pass := func() {
		pgMock.ExpectQuery("SELECT settings FROM settings").WillReturnRows(row(enabledRow))
		pgMock.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").
			WillReturnRows(row("", false, 0, testNow))
		pgMock.ExpectQuery(updateState).WithArgs("", false, 0, sqlmock.AnyArg(), testNow).WillReturnRows(row(testNow))
		_, err := c.pass(t.Context())
		require.Error(t, err)
	}
	pass()
	before := runtime.NumGoroutine()
	for range 20 {
		pass()
	}
	assert.LessOrEqual(t, runtime.NumGoroutine(), before+2)
	require.NoError(t, storage.Close())
}

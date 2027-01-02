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
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

const (
	enabledRow  = `{"otel":{"collector_enabled":true,"logs_retention_days":7,"traces_retention_days":7,"max_disk_gb":10}}`
	disabledRow = `{"otel":{"collector_enabled":false,"logs_retention_days":7,"traces_retention_days":7,"max_disk_gb":10}}`
)

// newRules are settings with a mask rule that the config of testService doesn't have.
const newRules = `{"otel":{"collector_enabled":true,"logs_retention_days":7,"mask_names":["badge_no"]}}`

type testService struct {
	*Service

	supervisord *mockSupervisordService
	state       *mockStateUpdater
	sql         sqlmock.Sqlmock
	clickHouseM sqlmock.Sqlmock
	writerM     sqlmock.Sqlmock
	// permitted is whether the last start had its permit.
	permitted bool
}

func newTestService(t *testing.T) *testService {
	t.Helper()

	sqlDB, sqlMock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, sqlMock.ExpectationsWereMet())
		sqlMock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})

	params := testParams
	params.QueueDir = filepath.Join(t.TempDir(), "otelcol", "server-queue")
	params.LogsRetentionDays, params.QueueBytes = 0, 0
	storage := newTestStorage(t, "otel", 1)
	ts := &testService{
		supervisord: newMockSupervisordService(t),
		state:       newMockStateUpdater(t),
		sql:         sqlMock,
		clickHouseM: storage.hosts[0],
		writerM:     storage.writer,
	}
	ts.Service = New(Params{
		DB:           reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
		Supervisord:  ts.supervisord,
		StateUpdater: ts.state,
		Storage:      storage.Storage,
		ConfigPath:   filepath.Join(t.TempDir(), "config.yaml"),
		ClickHouse:   params,
	})
	return ts
}

// expectState makes the next read of otel_state return the given pause reason, evaluated or not.
func (ts *testService) expectState(pauseReason string, evaluated bool) {
	var evaluatedAt any
	if evaluated {
		evaluatedAt = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	}
	ts.sql.ExpectQuery("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").
		WillReturnRows(row(pauseReason, pauseReason == models.OtelPausedByDisk, 42, evaluatedAt))
}

func (ts *testService) expectSettings(row string) {
	ts.sql.ExpectQuery("SELECT settings FROM settings").WillReturnRows(sqlmock.NewRows([]string{"settings"}).AddRow(row))
}

// expectPass makes the next update find the program in the given state, or not ask for it when the state is "".
func (ts *testService) expectPass(status string) {
	ts.supervisord.On("UpdateOtelCollector").Return(nil).Once()
	if status != "" {
		ts.expectStatus(status)
	}
}

func (ts *testService) expectStatus(status string) {
	ts.supervisord.On("ProgramStatus", mock.Anything, "otel-collector").Return(status).Once()
}

// expectStart makes ClickHouse answer that the table is there, and the start of the collector return err.
func (ts *testService) expectStart(err error) {
	expectTable(ts.clickHouseM)
	expectTable(ts.writerM)
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(err).Once().
		Run(func(mock.Arguments) { ts.permitted = ts.hasPermit() })
}

// hasPermit returns whether the program can start.
func (ts *testService) hasPermit() bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(ts.configPath), "start"))
	return err == nil
}

// runs makes the service one whose collector runs with the current config.
func (ts *testService) runs(t *testing.T) {
	t.Helper()

	ts.writeConfig(t, ts.config(t))
	ts.restartNeeded = false
}

// startAgain makes the service one that a new pmm-managed starts.
func (ts *testService) startAgain() {
	ts.Service = New(Params{
		DB: ts.db, Supervisord: ts.supervisord, StateUpdater: ts.state, Storage: ts.storage, ConfigPath: ts.configPath, ClickHouse: ts.clickHouse,
	})
}

// config returns the config that the service has to write.
func (ts *testService) config(t *testing.T) string {
	t.Helper()

	params := ts.clickHouse
	params.QueueBytes = 1 << 30
	params.LogsRetentionDays = 7
	b, err := ServerCollectorConfig(params)
	require.NoError(t, err)
	return string(b)
}

func (ts *testService) writeConfig(t *testing.T, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(ts.configPath, []byte(content), 0o600))
}

func TestUpdateConfigurationFirstEnable(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)

	require.NoError(t, ts.UpdateConfiguration(t.Context()))
	b, err := os.ReadFile(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, ts.config(t), string(b))
	fi, err := os.Stat(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
	assert.DirExists(t, ts.clickHouse.QueueDir)
	assert.True(t, ts.permitted)
}

// The collector reads the columns of the table only when it starts. Without an answer, it stores no EventName until
// its next start.
func TestUpdateConfigurationStartsWhenClickHouseAnswers(t *testing.T) {
	t.Parallel()

	for name, status := range map[string]string{"never started": "", "stopped": "STOPPED", "crashed": "EXITED", "gave up": "FATAL"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			if status != "" {
				ts.runs(t)
			}
			ts.expectSettings(enabledRow)
			ts.expectState("", true)
			ts.expectPass(status)
			if status == "" {
				ts.expectStatus("STOPPED")
			}
			ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
			err := ts.UpdateConfiguration(t.Context())
			require.EqualError(t, err, "the collector waits for the logs table in ClickHouse: connection refused")
			assert.Equal(t, err.Error(), ts.LastError())
			assert.False(t, ts.hasPermit())

			ts.expectSettings(enabledRow)
			ts.expectState("", true)
			ts.expectPass(status)
			ts.expectStart(nil)
			require.NoError(t, ts.UpdateConfiguration(t.Context()))
			assert.Empty(t, ts.LastError())
			assert.True(t, ts.permitted)
		})
	}
}

// The collector looks for the columns as its own user, which can be missing while PMM's user already works.
func TestUpdateConfigurationStartsWhenTheWriterSeesTheTable(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStatus("STOPPED")
	expectTable(ts.clickHouseM)
	ts.writerM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("Authentication failed"))
	require.EqualError(t, ts.UpdateConfiguration(t.Context()),
		"the collector waits until otel_writer sees the logs table in ClickHouse: Authentication failed")
	assert.False(t, ts.hasPermit())

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))
}

// pmm-managed can have stopped between a change of the config and the restart of the collector.
func TestUpdateConfigurationRestartsOnceAfterItsOwnStart(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.writeConfig(t, ts.config(t))
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("RUNNING")
	require.NoError(t, ts.UpdateConfiguration(t.Context()))
}

func TestUpdateConfigurationRestartsOnConfigChange(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.runs(t)
	ts.writeConfig(t, "stale")
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)

	require.NoError(t, ts.UpdateConfiguration(t.Context()))
}

func TestUpdateConfigurationRestartsForNewMaskRules(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.runs(t)
	ts.expectSettings(`{"otel":{"collector_enabled":true,"logs_retention_days":7,"mask_names":["badge_no"],"mask_patterns":["EMP-1$"]}}`)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))

	ts.clickHouse.MaskNames, ts.clickHouse.MaskPatterns = []string{"badge_no"}, []string{"EMP-1$"}
	b, err := os.ReadFile(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, ts.config(t), string(b))
	assert.Contains(t, string(b), "badge_no")
}

// A collector that goes on with the old config would store what the new mask rules hide.
func TestUpdateConfigurationStopsTheOldConfig(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		fail func(ts *testService)
		err  string
	}{
		"no table": {
			fail: func(ts *testService) {
				ts.expectPass("")
				ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
			},
			err: "the collector waits for the logs table in ClickHouse: connection refused",
		},
		"no restart": {
			fail: func(ts *testService) {
				ts.expectPass("")
				ts.expectStart(errors.New("refused"))
			},
			err: "failed to restart the collector: refused",
		},
		"no program": {
			fail: func(ts *testService) {
				ts.supervisord.On("UpdateOtelCollector").Return(errors.New("refused")).Once()
			},
			err: "failed to update the collector's program: refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.runs(t)
			ts.expectSettings(newRules)
			ts.expectState("", true)
			c.fail(ts)
			ts.expectStatus("RUNNING")
			ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
			run, err := ts.update(t.Context())
			require.EqualError(t, err, c.err)
			assert.False(t, run)

			ts.expectSettings(newRules)
			ts.expectState("", true)
			ts.expectPass("")
			ts.expectStart(nil)
			require.NoError(t, ts.UpdateConfiguration(t.Context()))
		})
	}

	t.Run("no config file", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		ts.runs(t)
		// Root can write into a directory whatever its mode is.
		require.NoError(t, os.RemoveAll(filepath.Dir(ts.configPath)))
		ts.expectSettings(newRules)
		ts.expectState("", true)
		ts.expectStatus("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
		require.ErrorIs(t, ts.UpdateConfiguration(t.Context()), fs.ErrNotExist)
	})

	t.Run("no new config", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		// The name of the temporary file is too long, for root too.
		ts.configPath = filepath.Join(t.TempDir(), strings.Repeat("c", 250))
		ts.runs(t)
		ts.expectSettings(newRules)
		ts.expectState("", true)
		ts.expectStatus("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
		err := ts.UpdateConfiguration(t.Context())
		require.ErrorContains(t, err, "failed to write the collector config: cannot create a temporary file for '"+ts.configPath+"'")
		require.ErrorIs(t, err, syscall.ENAMETOOLONG)
	})

	t.Run("no answer to the stop", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		ts.runs(t)
		ts.expectSettings(newRules)
		ts.expectState("", true)
		ts.expectPass("")
		ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
		ts.expectStatus("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(errors.New("refused")).Once()
		require.EqualError(t, ts.UpdateConfiguration(t.Context()),
			"the collector waits for the logs table in ClickHouse: connection refused\nfailed to stop the collector: refused")
	})
}

// The settings are stored already when the client goes away, so the collector must not go on with the old rules.
func TestUpdateConfigurationStopsTheOldConfigAfterACancelledRequest(t *testing.T) {
	t.Parallel()

	stillValid := mock.MatchedBy(func(ctx context.Context) bool {
		_, limited := ctx.Deadline()
		return ctx.Err() == nil && limited
	})
	for name, c := range map[string]struct {
		cancelBefore bool
		update       func(*Service, context.Context) error
		err          string
	}{
		"before the update": {cancelBefore: true, update: (*Service).UpdateConfiguration, err: "no answer"},
		"during the update": {update: (*Service).UpdateConfiguration, err: "no answer"},
		"PMM Server stops":  {update: (*Service).reconcile, err: "context canceled"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if c.cancelBefore {
				cancel()
			}
			ts := newTestService(t)
			ts.runs(t)
			ts.expectSettings(newRules)
			ts.expectState("", true)
			ts.supervisord.On("UpdateOtelCollector").Return(nil).Once().Run(func(mock.Arguments) { cancel() })
			if c.err == "no answer" {
				ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("no answer"))
			}
			ts.supervisord.On("ProgramStatus", stillValid, "otel-collector").Return("RUNNING").Once()
			ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
			require.EqualError(t, c.update(ts.Service, ctx), "the collector waits for the logs table in ClickHouse: "+c.err)
		})
	}
}

// The rules of the running collector are unknown to a new pmm-managed when the last one couldn't start it with the new ones.
func TestUpdateConfigurationStopsTheOldConfigAfterARestart(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.runs(t)
	ts.expectSettings(newRules)
	ts.expectState("", true)
	ts.expectPass("")
	ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	ts.expectStatus("RUNNING")
	ts.supervisord.On("StopSupervisedService", "otel-collector").Return(errors.New("refused")).Once()
	require.ErrorContains(t, ts.UpdateConfiguration(t.Context()), "failed to stop the collector: refused")

	ts.startAgain()
	ts.expectSettings(newRules)
	ts.expectState("", true)
	ts.expectPass("")
	ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	ts.expectStatus("RUNNING")
	ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
	require.ErrorContains(t, ts.UpdateConfiguration(t.Context()), "connection refused")

	ts.expectSettings(newRules)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))

	// It runs with the new rules now.
	ts.startAgain()
	ts.expectSettings(newRules)
	ts.expectState("", true)
	ts.expectPass("")
	ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
	require.EqualError(t, ts.UpdateConfiguration(t.Context()), "the collector waits for the logs table in ClickHouse: connection refused")
}

// A mark that stays says that the collector doesn't run with the new rules, so the update must not look successful.
func TestUpdateConfigurationReportsAMarkThatStays(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.runs(t)
	ts.expectSettings(newRules)
	ts.expectState("", true)
	ts.expectPass("")
	expectTable(ts.clickHouseM)
	expectTable(ts.writerM)
	configDir := filepath.Dir(ts.configPath)
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(nil).Once().Run(func(mock.Arguments) {
		// Nothing can be removed below a file, not by root either.
		assert.NoError(t, os.RemoveAll(configDir))
		assert.NoError(t, os.WriteFile(configDir, nil, 0o600))
	})
	err := ts.UpdateConfiguration(t.Context())
	require.ErrorContains(t, err, "failed to remove the mark for old mask rules: ")
	require.ErrorIs(t, err, syscall.ENOTDIR)
}

// A collector with the current mask rules goes on while ClickHouse is away, because it keeps the logs in its queue.
func TestUpdateConfigurationKeepsACollectorWithTheSameRules(t *testing.T) {
	t.Parallel()

	for name, settings := range map[string]string{
		"new pmm-managed": `{"otel":{"collector_enabled":true,"logs_retention_days":7}}`,
		"new retention":   `{"otel":{"collector_enabled":true,"logs_retention_days":3}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.runs(t)
			ts.startAgain()
			for range 2 {
				ts.expectSettings(settings)
				ts.expectState("", true)
				ts.expectPass("")
				ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
				require.EqualError(t, ts.UpdateConfiguration(t.Context()), "the collector waits for the logs table in ClickHouse: connection refused")
			}

			ts.expectSettings(settings)
			ts.expectState("", true)
			ts.expectPass("")
			ts.expectStart(nil)
			require.NoError(t, ts.UpdateConfiguration(t.Context()))
		})
	}
}

// A collector whose config nobody can read may run with any rules.
func TestUpdateConfigurationStopsAnUnknownConfig(t *testing.T) {
	t.Parallel()

	for _, config := range []string{"stale", "a: [", ""} {
		ts := newTestService(t)
		ts.runs(t)
		ts.writeConfig(t, config)
		ts.expectSettings(enabledRow)
		ts.expectState("", true)
		ts.expectPass("")
		ts.clickHouseM.ExpectQuery(queryTable).WithArgs("otel").WillReturnError(errors.New("connection refused"))
		ts.expectStatus("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
		require.EqualError(t, ts.UpdateConfiguration(t.Context()), "the collector waits for the logs table in ClickHouse: connection refused")
	}
}

func TestUpdateConfigurationRestartsAgainAfterFailedRestart(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.runs(t)
	ts.writeConfig(t, "stale")
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(errors.New("no supervisord"))
	ts.expectStatus("STOPPED")
	require.EqualError(t, ts.UpdateConfiguration(t.Context()), "failed to restart the collector: no supervisord")
	assert.True(t, ts.permitted)
	assert.False(t, ts.hasPermit())

	ts.expectPass("")
	ts.expectStart(nil)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))
}

func TestUpdateConfigurationUnchangedLeavesTheProgram(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"RUNNING", "STARTING", "BACKOFF", "STOPPING", "UNKNOWN"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.runs(t)
			ts.expectSettings(enabledRow)
			ts.expectState("", true)
			ts.expectPass(status)
			require.NoError(t, ts.UpdateConfiguration(t.Context()))
		})
	}

	t.Run("no answer", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		ts.runs(t)
		ts.expectSettings(enabledRow)
		ts.expectState("", true)
		ts.expectPass("")
		ts.supervisord.On("ProgramStatus", mock.Anything, "otel-collector").Return("").Once()
		require.NoError(t, ts.UpdateConfiguration(t.Context()))
	})
}

func TestUpdateConfigurationDisabled(t *testing.T) {
	t.Parallel()

	for status, stops := range map[string]bool{
		"RUNNING": true, "STARTING": true, "BACKOFF": true,
		"STOPPING": false, "STOPPED": false, "EXITED": false, "FATAL": false,
		// The answer to a program that supervisord doesn't know.
		"ERROR": false,
	} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.expectSettings(disabledRow)
			ts.expectPass(status)
			if stops {
				ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
			}
			require.NoError(t, ts.UpdateConfiguration(t.Context()))
			assert.NoFileExists(t, ts.configPath)
		})
	}

	// Without supervisord, supervisorctl prints "unix:///run/supervisor.sock no such file".
	for _, status := range []string{"", "UNKNOWN", "no"} {
		t.Run("no state "+status, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.expectSettings(disabledRow)
			ts.expectPass("")
			ts.expectStatus(status)
			require.EqualError(t, ts.UpdateConfiguration(t.Context()), "failed to read the state of the collector, which must be off: '"+status+"'")
		})
	}

	t.Run("Paused", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		ts.expectSettings(enabledRow)
		ts.expectState(models.OtelPausedByDatasource, true)
		ts.expectPass("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(errors.New("no supervisord")).Once()
		require.EqualError(t, ts.UpdateConfiguration(t.Context()), "failed to stop the collector: no supervisord")
	})
}

func TestUpdateConfigurationWaitsWhilePaused(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		pauseReason string
		evaluated   bool
	}{
		"never evaluated":            {"", false},
		"disk full":                  {models.OtelPausedByDisk, true},
		"data source reads the logs": {models.OtelPausedByDatasource, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.expectSettings(enabledRow)
			ts.expectState(tc.pauseReason, tc.evaluated)
			ts.expectPass("STOPPED")

			require.NoError(t, ts.UpdateConfiguration(t.Context()))
			assert.NoFileExists(t, ts.configPath)
		})
	}
}

// An older HA replica that saves the settings during a rolling upgrade drops the OTEL ones.
func TestUpdateConfigurationReadsTheCopyOfLostSettings(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.expectSettings("{}")
	ts.sql.ExpectQuery("SELECT settings FROM otel_state").WillReturnRows(sqlmock.NewRows([]string{"settings"}).
		AddRow(`{"collector_enabled":true,"logs_retention_days":7}`))
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)

	require.NoError(t, ts.UpdateConfiguration(t.Context()))
	b, err := os.ReadFile(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, ts.config(t), string(b))
}

func TestUpdateConfigurationRecordsError(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector").Return(errors.New("no supervisord")).Once()
	ts.expectStatus("STOPPED")
	ts.expectPass("")
	ts.expectStart(nil)

	assert.Empty(t, ts.LastError())
	err := ts.UpdateConfiguration(t.Context())
	require.EqualError(t, err, "failed to update the collector's program: no supervisord")
	assert.Equal(t, err.Error(), ts.LastError())

	require.NoError(t, ts.UpdateConfiguration(t.Context()))
	assert.Empty(t, ts.LastError())
}

// A server that moves from the built-in to an external ClickHouse has "on" in its settings already.
func TestUpdateConfigurationNeverRunsWithDefaultPasswords(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.externalDefaultPasswords = true
	ts.expectSettings(enabledRow)
	ts.expectPass("STOPPED")
	require.NoError(t, ts.UpdateConfiguration(t.Context()))
	assert.NoFileExists(t, ts.configPath)
}

func TestEnableError(t *testing.T) {
	t.Parallel()

	require.NoError(t, New(Params{}).EnableError())
	require.EqualError(t, New(Params{ExternalDefaultPasswords: true}).EnableError(),
		"an external ClickHouse needs both OTEL passwords: set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD and "+
			"PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables")
}

func TestReconcileRequestsStateUpdateOnChange(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)

	ts.expectSettings(disabledRow)
	ts.expectPass("STOPPED")
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNotCalled(t, "RequestStateUpdate", mock.Anything, mock.Anything)

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("")
	ts.expectStart(nil)
	ts.state.On("RequestStateUpdate", mock.Anything, models.PMMServerAgentID).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 1)

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.expectPass("RUNNING")
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 1)

	ts.expectSettings(disabledRow)
	ts.expectPass("RUNNING")
	ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
	ts.state.On("RequestStateUpdate", mock.Anything, models.PMMServerAgentID).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 2)
}

func TestUpdatesReadTheSettingsUnderTheLock(t *testing.T) {
	t.Parallel()

	for name, update := range map[string]func(*Service, context.Context) error{
		"Reconcile":           (*Service).reconcile,
		"UpdateConfiguration": (*Service).UpdateConfiguration,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.updateM.Lock()
			done := make(chan error, 1)
			go func() { done <- update(ts.Service, t.Context()) }()
			// Time for a read that is too early. The mock refuses it, because nothing is expected yet.
			time.Sleep(50 * time.Millisecond)

			// While the update waits, the collector is switched off.
			ts.expectSettings(disabledRow)
			ts.expectPass("STOPPED")
			ts.updateM.Unlock()
			require.NoError(t, <-done)
			assert.NoFileExists(t, ts.configPath)
		})
	}
}

func TestUpdateConfigurationReportsACollectorThatEnds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ts := newTestService(t)
		ts.runs(t)
		logger, hook := logtest.NewNullLogger()
		ts.l = logrus.NewEntry(logger)
		// The loop finds the collector in each of these states, one after another.
		pass := func(statuses ...string) []string {
			hook.Reset()
			for _, status := range statuses {
				time.Sleep(reconcileInterval)
				ts.expectSettings(enabledRow)
				ts.expectState("", true)
				ts.expectPass(status)
				if status != "RUNNING" {
					ts.expectStart(nil)
				}
				require.NoError(t, ts.UpdateConfiguration(t.Context()))
			}
			messages := make([]string, 0, 1)
			for _, e := range hook.AllEntries() {
				messages = append(messages, e.Level.String()+": "+e.Message)
			}
			return messages
		}
		warning := []string{"warning: The OpenTelemetry Collector ended by itself and starts again, see /srv/logs/otel-collector.log."}

		// Supervisord starts the program without a permit, and it ends at once.
		assert.Empty(t, pass("EXITED", "RUNNING", "RUNNING"))
		assert.Equal(t, warning, pass("EXITED"), "it ran and ended")
		assert.Empty(t, pass("RUNNING", "EXITED", "EXITED", "FATAL", "EXITED", "RUNNING", "FATAL"), "the same again")

		time.Sleep(endedInterval)
		assert.Empty(t, pass("RUNNING", "RUNNING"))
		assert.Equal(t, warning, pass("FATAL"), "an hour later")

		time.Sleep(endedInterval)
		assert.Equal(t, warning, pass("EXITED", "EXITED", "EXITED"), "it never runs")

		time.Sleep(endedInterval)
		ts.expectSettings(disabledRow)
		ts.expectPass("RUNNING")
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
		require.NoError(t, ts.UpdateConfiguration(t.Context()))
		assert.Empty(t, pass("EXITED"), "PMM stopped it")
	})
}

func TestRunLogsAFailureOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ts := newTestService(t)
		logger, hook := logtest.NewNullLogger()
		ts.l = logrus.NewEntry(logger)
		for _, text := range []string{"port 1", "port 2", ""} {
			e := ts.sql.ExpectQuery("SELECT settings FROM settings")
			if text == "" {
				e.WillReturnRows(row(disabledRow))
				continue
			}
			e.WillReturnError(errors.New(text))
		}
		ts.expectPass("STOPPED")

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			ts.Run(ctx)
			close(done)
		}()
		time.Sleep(2*reconcileInterval + time.Second)
		cancel()
		<-done

		messages := make([]string, 0, 2)
		for _, e := range hook.AllEntries() {
			messages = append(messages, e.Message)
		}
		assert.Equal(t, []string{
			"Failed to update the OpenTelemetry Collector, retrying every 30s: failed to select settings: port 1.",
			"The update of the OpenTelemetry Collector works again.",
		}, messages)
	})
}

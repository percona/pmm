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
	"os"
	"path/filepath"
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

func enabledSettings() *models.Settings {
	return &models.Settings{Otel: models.OtelSettings{
		CollectorEnabled:    new(true),
		LogsRetentionDays:   7,
		TracesRetentionDays: 7,
		MaxDiskGB:           10,
	}}
}

type testService struct {
	*Service

	supervisord *mockSupervisordService
	state       *mockStateUpdater
	sql         sqlmock.Sqlmock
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
	ts := &testService{
		supervisord: newMockSupervisordService(t),
		state:       newMockStateUpdater(t),
		sql:         sqlMock,
	}
	ts.Service = New(Params{
		DB:           reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
		Supervisord:  ts.supervisord,
		StateUpdater: ts.state,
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
	ts.sql.ExpectQuery("SELECT pause_reason, disk_used_percent, evaluated_at FROM otel_state").
		WillReturnRows(sqlmock.NewRows([]string{"pause_reason", "disk_used_percent", "evaluated_at"}).AddRow(pauseReason, 42, evaluatedAt))
}

func (ts *testService) expectSettings(row string) {
	ts.sql.ExpectQuery("SELECT settings FROM settings").WillReturnRows(sqlmock.NewRows([]string{"settings"}).AddRow(row))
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
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(true, nil).Once()

	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
	b, err := os.ReadFile(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, ts.config(t), string(b))
	fi, err := os.Stat(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
	assert.DirExists(t, ts.clickHouse.QueueDir)
}

func TestUpdateConfigurationRestartsOnConfigChange(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.writeConfig(t, "stale")
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, nil).Once()
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(nil).Once()

	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
}

func TestUpdateConfigurationRestartsAgainAfterFailedRestart(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.writeConfig(t, "stale")
	ts.expectState("", true)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, nil).Twice()
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(errors.New("no supervisord")).Once()
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(nil).Once()

	require.EqualError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()), "failed to restart the collector: no supervisord")
	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
}

func TestUpdateConfigurationUnchangedLeavesRunningProgram(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.writeConfig(t, ts.config(t))
	ts.expectState("", true)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, nil).Twice()
	ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(new(true)).Once()
	ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(nil).Once()

	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
}

func TestUpdateConfigurationStartsStoppedProgram(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.writeConfig(t, ts.config(t))
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, nil).Once()
	ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(new(false)).Once()
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(nil).Once()

	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
}

func TestUpdateConfigurationDisabled(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.supervisord.On("UpdateOtelCollector", false).Return(true, nil).Once()

	settings := enabledSettings()
	settings.Otel.CollectorEnabled = new(false)
	require.NoError(t, ts.UpdateConfiguration(t.Context(), settings))
	assert.NoFileExists(t, ts.configPath)
}

// "supervisorctl start all" starts the program even when autostart is off.
func TestUpdateConfigurationStopsAProgramStartedByHand(t *testing.T) {
	t.Parallel()

	settings := enabledSettings()
	settings.Otel.CollectorEnabled = new(false)
	for name, running := range map[string]*bool{"Running": new(true), "Stopped": new(false), "Unknown": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := newTestService(t)
			ts.supervisord.On("UpdateOtelCollector", false).Return(false, nil).Once()
			ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(running).Once()
			if running != nil && *running {
				ts.supervisord.On("StopSupervisedService", "otel-collector").Return(nil).Once()
			}
			require.NoError(t, ts.UpdateConfiguration(t.Context(), settings))
		})
	}

	t.Run("Paused", func(t *testing.T) {
		t.Parallel()

		ts := newTestService(t)
		ts.expectState(models.OtelPausedByDatasource, true)
		ts.supervisord.On("UpdateOtelCollector", false).Return(false, nil).Once()
		ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(new(true)).Once()
		ts.supervisord.On("StopSupervisedService", "otel-collector").Return(errors.New("no supervisord")).Once()
		require.EqualError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()), "failed to stop the collector: no supervisord")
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
			ts.expectState(tc.pauseReason, tc.evaluated)
			ts.supervisord.On("UpdateOtelCollector", false).Return(true, nil).Once()

			require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
			assert.NoFileExists(t, ts.configPath)
		})
	}
}

// An older HA replica that saves the settings during a rolling upgrade drops the OTEL ones.
func TestUpdateConfigurationReadsTheCopyOfLostSettings(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.sql.ExpectQuery("SELECT settings FROM otel_state").WillReturnRows(sqlmock.NewRows([]string{"settings"}).
		AddRow(`{"collector_enabled":true,"logs_retention_days":7}`))
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(true, nil).Once()

	require.NoError(t, ts.UpdateConfiguration(t.Context(), &models.Settings{}))
	b, err := os.ReadFile(ts.configPath)
	require.NoError(t, err)
	assert.Equal(t, ts.config(t), string(b))
}

func TestUpdateConfigurationRecordsError(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.expectState("", true)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, errors.New("no supervisord")).Once()
	ts.supervisord.On("UpdateOtelCollector", true).Return(true, nil).Once()

	assert.Empty(t, ts.LastError())
	err := ts.UpdateConfiguration(t.Context(), enabledSettings())
	require.EqualError(t, err, "failed to update the collector's program: no supervisord")
	assert.Equal(t, err.Error(), ts.LastError())

	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
	assert.Empty(t, ts.LastError())
}

// A server that moves from the built-in to an external ClickHouse has "on" in its settings already.
func TestUpdateConfigurationNeverRunsWithDefaultPasswords(t *testing.T) {
	t.Parallel()

	ts := newTestService(t)
	ts.externalDefaultPasswords = true
	ts.supervisord.On("UpdateOtelCollector", false).Return(true, nil).Once()
	require.NoError(t, ts.UpdateConfiguration(t.Context(), enabledSettings()))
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
	ts.supervisord.On("UpdateOtelCollector", false).Return(false, nil).Once()
	ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(new(false)).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNotCalled(t, "RequestStateUpdate", mock.Anything, mock.Anything)

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(true, nil).Once()
	ts.state.On("RequestStateUpdate", mock.Anything, models.PMMServerAgentID).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 1)

	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector", true).Return(false, nil).Once()
	ts.supervisord.On("ProgramState", mock.Anything, "otel-collector").Return(new(true)).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 1)

	ts.expectSettings(disabledRow)
	ts.supervisord.On("UpdateOtelCollector", false).Return(true, nil).Once()
	ts.state.On("RequestStateUpdate", mock.Anything, models.PMMServerAgentID).Once()
	require.NoError(t, ts.reconcile(t.Context()))
	ts.state.AssertNumberOfCalls(t, "RequestStateUpdate", 2)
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
		ts.supervisord.On("UpdateOtelCollector", false).Return(true, nil).Once()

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

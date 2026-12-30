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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/dir"
)

const (
	collectorProgram  = "otel-collector"
	reconcileInterval = 30 * time.Second
	queueBytes        = 1 << 30
)

// Service runs the collector of this PMM Server while OTEL is on and ingest isn't paused.
type Service struct {
	db                       *reform.DB
	supervisord              supervisordService
	stateUpdater             stateUpdater
	configPath               string
	clickHouse               ServerConfigParams
	externalDefaultPasswords bool
	l                        *logrus.Entry

	lastError atomic.Pointer[string]

	// updateM serializes the settings API and the loop.
	updateM sync.Mutex
	// restartNeeded is true from a change of the config until the collector runs with it.
	restartNeeded bool

	// lastRun is what the previous reconcile decided; only the loop uses it.
	lastRun *bool
}

// Params are the dependencies and the fixed configuration of the service.
type Params struct {
	DB           *reform.DB
	Supervisord  supervisordService
	StateUpdater stateUpdater
	// ConfigPath is the config file of the collector.
	ConfigPath string
	// ClickHouse is the part of the config that doesn't depend on the settings.
	ClickHouse ServerConfigParams
	// ExternalDefaultPasswords tells that an external ClickHouse is used with a default OTEL password.
	ExternalDefaultPasswords bool
}

// New returns a new service.
func New(params Params) *Service {
	return &Service{
		db:                       params.DB,
		supervisord:              params.Supervisord,
		stateUpdater:             params.StateUpdater,
		configPath:               params.ConfigPath,
		clickHouse:               params.ClickHouse,
		externalDefaultPasswords: params.ExternalDefaultPasswords,
		l:                        logrus.WithField("component", "otel"),
	}
}

// Run keeps the collector in the state that the settings ask for, until ctx is done. It must run on every HA replica.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	failed := false
	for {
		err := s.reconcile(ctx)
		if ctx.Err() != nil {
			return
		}
		// The texts aren't compared, because a port in them changes each time.
		switch {
		case err != nil && !failed:
			s.l.Errorf("Failed to update the OpenTelemetry Collector, retrying every %s: %s.", reconcileInterval, err)
		case err == nil && failed:
			s.l.Info("The update of the OpenTelemetry Collector works again.")
		}
		failed = err != nil

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// reconcile applies the stored settings, and asks for a new state of this server's pmm-agent when the collector starts
// or stops: in HA, the replica that changed the settings can't do that for the others.
func (s *Service) reconcile(ctx context.Context) error {
	settings, err := models.GetSettings(s.db.WithContext(ctx))
	if err != nil {
		return err
	}
	run, err := s.update(ctx, settings)
	if err != nil {
		return err
	}

	if s.lastRun != nil && *s.lastRun != run {
		s.stateUpdater.RequestStateUpdate(ctx, models.PMMServerAgentID)
	}
	s.lastRun = &run
	return nil
}

// UpdateConfiguration writes the config of the collector and starts, restarts or stops it as needed.
func (s *Service) UpdateConfiguration(ctx context.Context, settings *models.Settings) error {
	_, err := s.update(ctx, settings)
	return err
}

// LastError returns the error of the last update, or "" when it succeeded.
func (s *Service) LastError() string {
	e := s.lastError.Load()
	if e == nil {
		return ""
	}
	return *e
}

// EnableError returns why the collector can't run, whatever the settings say, or nil when it can.
func (s *Service) EnableError() error {
	if s.externalDefaultPasswords {
		return errors.New("an external ClickHouse needs both OTEL passwords: set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD and " +
			"PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables")
	}
	return nil
}

// update returns whether the collector has to run.
func (s *Service) update(ctx context.Context, settings *models.Settings) (bool, error) {
	s.updateM.Lock()
	defer s.updateM.Unlock()

	run, err := s.apply(ctx, settings)
	var lastError string
	if err != nil {
		lastError = err.Error()
	}
	s.lastError.Store(&lastError)
	return run, err
}

func (s *Service) apply(ctx context.Context, settings *models.Settings) (bool, error) {
	run, err := s.shouldRun(ctx, settings)
	if err != nil {
		return false, err
	}
	if run {
		err = s.writeConfig(settings.Otel.LogsRetentionDays)
		if err != nil {
			return false, err
		}
	}

	changed, err := s.supervisord.UpdateOtelCollector(run)
	if err != nil {
		return false, fmt.Errorf("failed to update the collector's program: %w", err)
	}
	if changed || !run {
		// A changed program starts with the config that is there.
		s.restartNeeded = false
	}
	switch {
	case changed:
		return run, nil
	case !run:
		return false, s.stopRunning(ctx)
	}

	if !s.restartNeeded {
		// supervisord gave up or somebody stopped it. nil means that supervisord still takes care of it.
		running := s.supervisord.ProgramState(ctx, collectorProgram)
		if running == nil || *running {
			return run, nil
		}
	}
	err = s.supervisord.RestartSupervisedService(ctx, collectorProgram)
	if err != nil {
		return false, fmt.Errorf("failed to restart the collector: %w", err)
	}
	s.restartNeeded = false
	return run, nil
}

// stopRunning stops a collector that somebody started by hand, such as with "supervisorctl start all".
func (s *Service) stopRunning(ctx context.Context) error {
	running := s.supervisord.ProgramState(ctx, collectorProgram)
	if running == nil || !*running {
		return nil
	}
	s.l.Info("The OpenTelemetry Collector runs while it must be off, stopping it.")
	err := s.supervisord.StopSupervisedService(collectorProgram)
	if err != nil {
		return fmt.Errorf("failed to stop the collector: %w", err)
	}
	return nil
}

func (s *Service) shouldRun(ctx context.Context, settings *models.Settings) (bool, error) {
	q := s.db.WithContext(ctx)
	err := models.RestoreOtelSettings(q, settings)
	if err != nil {
		return false, err
	}
	// The settings can say "on" from the time before the server moved to an external ClickHouse.
	if !settings.IsOtelCollectorEnabled() || s.externalDefaultPasswords {
		return false, nil
	}

	state, err := models.GetOtelState(q)
	if err != nil {
		return false, err
	}
	return state.EvaluatedAt != nil && state.PauseReason == "", nil
}

// writeConfig writes the config file when it isn't up to date. It holds a password, so only the owner can read it.
func (s *Service) writeConfig(logsRetentionDays uint32) error {
	params := s.clickHouse
	params.QueueBytes = queueBytes
	params.LogsRetentionDays = logsRetentionDays

	err := os.MkdirAll(params.QueueDir, 0o770) //nolint:gosec,mnd
	if err != nil {
		return fmt.Errorf("failed to create the queue directory: %w", err)
	}

	cfg, err := ServerCollectorConfig(params)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(s.configPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to read the collector config: %w", err)
	}
	if bytes.Equal(old, cfg) {
		return nil
	}
	err = dir.WriteFileAtomic(s.configPath, cfg, 0o600) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to write the collector config: %w", err)
	}
	s.restartNeeded = true
	return nil
}

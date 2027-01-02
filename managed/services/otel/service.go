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
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"
	"gopkg.in/yaml.v3"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/dir"
)

const (
	collectorProgram = "otel-collector"
	startPermit      = "start"
	// This file is there while oldRules is true, for the next pmm-managed.
	oldRulesMark      = "old-mask-rules"
	reconcileInterval = 30 * time.Second
	queueBytes        = 1 << 30
	stateTimeout      = 10 * time.Second
	// An ended collector is reported once in this time.
	endedInterval = time.Hour
)

// Service runs the collector of this PMM Server while OTEL is on and ingest isn't paused.
type Service struct {
	db                       *reform.DB
	supervisord              supervisordService
	stateUpdater             stateUpdater
	storage                  *Storage
	configPath               string
	clickHouse               ServerConfigParams
	externalDefaultPasswords bool
	l                        *logrus.Entry

	lastError atomic.Pointer[string]

	// updateM serializes the settings API and the loop.
	updateM sync.Mutex
	// restartNeeded is true from a change of the config until the collector runs with it. It is true at first, because
	// nobody knows with which config the collector runs.
	restartNeeded bool
	// oldRules is true from a change of the mask rules until the collector runs with them.
	oldRules bool
	// started is true from a start of the collector until PMM stops it.
	started bool
	// endReported is when the log last said that the collector ended by itself.
	endReported time.Time

	// lastRun is what the previous reconcile decided; only the loop uses it.
	lastRun *bool
}

// Params are the dependencies and the fixed configuration of the service.
type Params struct {
	DB           *reform.DB
	Supervisord  supervisordService
	StateUpdater stateUpdater
	Storage      *Storage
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
		storage:                  params.Storage,
		configPath:               params.ConfigPath,
		clickHouse:               params.ClickHouse,
		externalDefaultPasswords: params.ExternalDefaultPasswords,
		restartNeeded:            true,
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
	run, err := s.update(ctx)
	if err != nil {
		return err
	}

	if s.lastRun != nil && *s.lastRun != run {
		s.stateUpdater.RequestStateUpdate(ctx, models.PMMServerAgentID)
	}
	s.lastRun = &run
	return nil
}

// UpdateConfiguration applies the stored settings: it writes the config of the collector and starts, restarts or stops it
// as needed. It goes on when the client of the request is gone, because the settings are stored already.
func (s *Service) UpdateConfiguration(ctx context.Context) error {
	_, err := s.update(context.WithoutCancel(ctx))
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

// update returns whether the collector has to run. It reads the settings under the lock, so that an update that waited for
// another one doesn't apply old settings.
func (s *Service) update(ctx context.Context) (bool, error) {
	s.updateM.Lock()
	defer s.updateM.Unlock()

	run, err := s.apply(ctx)
	var lastError string
	if err != nil {
		lastError = err.Error()
	}
	s.lastError.Store(&lastError)
	return run, err
}

func (s *Service) apply(ctx context.Context) (bool, error) {
	settings, err := models.GetSettings(s.db.WithContext(ctx))
	if err != nil {
		return false, err
	}
	run, err := s.shouldRun(ctx, settings)
	if err != nil {
		return false, err
	}
	if !run {
		err = s.updateProgram()
		if err != nil {
			return false, err
		}
		return false, s.stop(ctx, "it must be off")
	}

	err = s.run(ctx, settings.Otel)
	if err != nil && s.oldRules {
		err = errors.Join(err, s.stop(ctx, "it can't start with the new mask rules yet"))
	}
	return err == nil, err
}

// run makes the collector run with the config for the settings.
func (s *Service) run(ctx context.Context, settings models.OtelSettings) error {
	err := s.writeConfig(settings)
	if err != nil {
		return err
	}
	err = s.updateProgram()
	if err != nil {
		return err
	}
	return s.start(ctx)
}

func (s *Service) updateProgram() error {
	err := s.supervisord.UpdateOtelCollector()
	if err != nil {
		return fmt.Errorf("failed to update the collector's program: %w", err)
	}
	return nil
}

// start starts the collector, or restarts it for a new config. It waits for ClickHouse, because the collector reads the
// columns of the table only when it starts, and stores no EventName when it gets no answer.
func (s *Service) start(ctx context.Context) error {
	if !s.restartNeeded {
		switch s.supervisord.ProgramStatus(ctx, collectorProgram) {
		case "STOPPED":
		case "EXITED", "FATAL":
			if s.started && time.Since(s.endReported) >= endedInterval {
				s.l.Warn("The OpenTelemetry Collector ended by itself and starts again, see /srv/logs/otel-collector.log.")
				s.endReported = time.Now()
			}
		case "RUNNING":
			s.started = true
			return nil
		default:
			return nil
		}
	}

	err := s.storage.checkTable(ctx, s.storage.main)
	if err != nil {
		return fmt.Errorf("the collector waits for the logs table in ClickHouse: %w", err)
	}
	// The collector looks for the columns as this user.
	err = s.storage.checkTable(ctx, s.storage.writer)
	if err != nil {
		return fmt.Errorf("the collector waits until %s sees the logs table in ClickHouse: %w", s.storage.writerName, err)
	}
	// The program removes the permit and ends without one, so "supervisorctl start all" can't start the collector too early.
	permit := filepath.Join(filepath.Dir(s.configPath), startPermit)
	err = os.WriteFile(permit, nil, 0o600) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to permit the start of the collector: %w", err)
	}
	err = s.supervisord.RestartSupervisedService(ctx, collectorProgram)
	if err != nil {
		return fmt.Errorf("failed to restart the collector: %w", errors.Join(err, os.RemoveAll(permit)))
	}
	s.started, s.restartNeeded, s.oldRules = true, false, false
	err = os.RemoveAll(s.oldRulesPath())
	if err != nil {
		return fmt.Errorf("failed to remove the mark for old mask rules: %w", err)
	}
	return nil
}

func (s *Service) oldRulesPath() string {
	return filepath.Join(filepath.Dir(s.configPath), oldRulesMark)
}

// stop stops the collector when it runs, also when ctx is done.
func (s *Service) stop(ctx context.Context, reason string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateTimeout)
	defer cancel()
	switch status := s.supervisord.ProgramStatus(ctx, collectorProgram); status {
	case "RUNNING", "STARTING", "BACKOFF":
	case "STOPPING", "STOPPED", "EXITED", "FATAL", "ERROR":
		// supervisorctl says ERROR for a program that isn't there.
		return nil
	default:
		return fmt.Errorf("failed to read the state of the collector, which must be off: '%s'", status)
	}
	s.l.Infof("Stopping the OpenTelemetry Collector: %s.", reason)
	s.started = false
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
func (s *Service) writeConfig(settings models.OtelSettings) error {
	params := s.clickHouse
	params.QueueBytes = queueBytes
	params.LogsRetentionDays = settings.LogsRetentionDays
	params.MaskNames, params.MaskPatterns = settings.MaskNames, settings.MaskPatterns

	cfg, err := ServerCollectorConfig(params)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(s.configPath)
	current := err == nil && bytes.Equal(old, cfg)
	if !current {
		s.restartNeeded = true
	}
	markErr := s.markOldRules(old, cfg)
	if markErr != nil {
		return markErr
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to read the collector config: %w", err)
	}

	err = os.MkdirAll(params.QueueDir, 0o770) //nolint:gosec,mnd
	if err != nil {
		return fmt.Errorf("failed to create the queue directory: %w", err)
	}
	if current {
		return nil
	}
	err = dir.WriteFileAtomic(s.configPath, cfg, 0o600) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to write the collector config: %w", err)
	}
	return nil
}

// markOldRules sets oldRules when the rules differ, or when an earlier pmm-managed left its mark.
func (s *Service) markOldRules(old, cfg []byte) error {
	_, err := os.Stat(s.oldRulesPath())
	if err == nil {
		s.oldRules = true
		return nil
	}
	if sameMaskRules(old, cfg) {
		return nil
	}
	s.oldRules = true
	err = os.WriteFile(s.oldRulesPath(), nil, 0o600) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to mark the old mask rules: %w", err)
	}
	return nil
}

// sameMaskRules returns true if both configs of the collector have the same mask rules.
func sameMaskRules(a, b []byte) bool {
	var rules [2]any
	for i, cfg := range [][]byte{a, b} {
		var parsed struct {
			Processors map[string]any `yaml:"processors"`
		}
		err := yaml.Unmarshal(cfg, &parsed)
		if err != nil || parsed.Processors[pmmMask] == nil {
			return false
		}
		rules[i] = parsed.Processors[pmmMask]
	}
	return reflect.DeepEqual(rules[0], rules[1])
}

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

package om

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"google.golang.org/grpc/status"

	"github.com/percona/pmm/managed/models"
)

const bootstrapPollInterval = 15 * time.Second

// bootstrapInventoryRefreshWindow bounds how long a succeeded run waits in the sweep for the inventory
// app to show its services, and how long a failure must last before the stepper settles the run.
const bootstrapInventoryRefreshWindow = 5 * time.Minute

const (
	bootstrapMongoDBUsername = "pmm"
	bootstrapAdminUsername   = "pmm_bootstrap"
	initiateReplicaSetStep   = "initiate_replica_set"
	olderPlanReason          = "an om_bootstrap app older than this PMM planned it without " + initiateReplicaSetStep
)

var errAdminPasswordGone = errors.New("the administrator password is not stored")

// Base64-encoded, the keyFile stays within MongoDB's 6-1024 character range.
const (
	bootstrapPasswordBytes = 24
	bootstrapKeyFileBytes  = 756
)

// RunBootstrapStepper drives bootstrap runs forward until ctx is cancelled; it must run on the HA leader only.
// Each tick re-reads run state from PMM Extensions, so a new leader after a failover resumes where the last stopped.
func (s *Service) RunBootstrapStepper(ctx context.Context) {
	ctx = asService(ctx)
	s.forgetTicks()
	// A replica that regains leadership logs a failing cancel afresh.
	s.cancelFailing = nil
	ticker := time.NewTicker(bootstrapPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.stepBootstrapTick(ctx)
		}
	}
}

// stepBootstrapTick is one RunBootstrapStepper tick, skipped while OpenManager is off like Run's collection.
func (s *Service) stepBootstrapTick(ctx context.Context) {
	if s.bootstrap == nil || !s.Enabled() {
		s.forgetTicks()
		return
	}
	s.beginTick(models.Now())
	s.stepBootstrapRuns(ctx)
}

// Succeeded runs stay SUCCEEDED forever, so skipping the ones PMM already registered keeps the sweep bounded.
func (s *Service) stepBootstrapRuns(ctx context.Context) {
	registered, err := models.FindRegisteredOmBootstrapRunIDs(s.db.Querier)
	if err != nil {
		s.l.Warnf("failed to list the bootstrap runs PMM has already registered: %s", err)
		return
	}

	for _, runStatus := range [...]string{bootstrapRunRunning, bootstrapRunSucceeded} {
		runs, err := s.bootstrap.listRuns(ctx, runStatus, "", 0)
		if err != nil {
			s.l.Warnf("failed to list %s bootstrap runs: %s", runStatus, err)
			continue
		}
		if runStatus == bootstrapRunRunning {
			maps.DeleteFunc(s.cancelFailing, func(runID string, _ struct{}) bool {
				return !slices.ContainsFunc(runs, func(run extensionsBootstrapRun) bool { return run.ID == runID })
			})
		}
		for _, run := range runs {
			if _, done := registered[run.ID]; done {
				continue
			}
			s.stepBootstrapRun(ctx, run.ID)
		}
	}
}

func (s *Service) stepBootstrapRun(ctx context.Context, runID string) {
	run, err := s.bootstrap.getRun(ctx, runID)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to fetch: %s", runID, err)
		return
	}

	if adminPasswordSpent(*run) {
		err = models.ClearOmBootstrapAdminPassword(s.db.Querier, run.ID)
		if err != nil {
			s.l.Warnf("bootstrap run %s: failed to clear the administrator password: %s", run.ID, err)
		}
	}

	switch run.Status {
	case bootstrapRunSucceeded:
		s.completeSucceededRun(ctx, run)
	case bootstrapRunRunning:
		s.advanceRunningRun(ctx, run)
	default:
		// FAILED and ROLLED_BACK are terminal.
	}
}

func (s *Service) advanceRunningRun(ctx context.Context, run *extensionsBootstrapRun) {
	if runIsRollingBack(*run) {
		if runRollbackDone(*run) {
			s.finishBootstrapRun(ctx, run, bootstrapRunRolledBack, rolledBackReason(*run))
			return
		}
		if runRollbackFailed(*run) {
			reason := rollbackFailedReason(*run)
			s.l.Warnf("bootstrap run %s: %s", run.ID, reason)
			s.finishBootstrapRun(ctx, run, bootstrapRunFailed, reason)
			return
		}
		for _, host := range run.Hosts {
			if action := nextRollbackAction(host); action != nil {
				s.dispatchRollback(ctx, run, host.Host, action.name)
			}
		}
		return
	}

	if _, planned := runStep(*run, initiateReplicaSetStep); !planned {
		// Covers a run in flight at the upgrade and one whose cancel in TriggerHostBootstrap failed.
		_, err := s.bootstrap.cancelRun(ctx, run.ID)
		if err != nil {
			if _, logged := s.cancelFailing[run.ID]; !logged {
				s.l.Warnf("bootstrap run %s: failed to cancel it, retrying on every tick: %s", run.ID, err)
				if s.cancelFailing == nil {
					s.cancelFailing = make(map[string]struct{})
				}
				s.cancelFailing[run.ID] = struct{}{}
			}
			return
		}
		delete(s.cancelFailing, run.ID)
		s.l.Warnf("bootstrap run %s: cancelled it: %s", run.ID, olderPlanReason)
		return
	}

	for _, host := range run.Hosts {
		if action := nextHostAction(host); action != nil {
			s.dispatchHost(ctx, run, host.Host, action.name)
		}
	}
	if action := nextRunStepAction(*run); action != nil {
		s.dispatchRunStep(ctx, run, action.name)
	}
	if runStepsSucceeded(*run) {
		for _, host := range run.Hosts {
			if action := nextFinalizeAction(host); action != nil {
				s.dispatchFinalize(ctx, run, host.Host, action.name)
			}
		}
	}
}

func (s *Service) dispatchHost(ctx context.Context, run *extensionsBootstrapRun, host, stepName string) {
	params, err := s.paramsForStep(ctx, run, stepName)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to prepare %s on %s: %s", run.ID, stepName, host, err)
		return
	}
	_, err = s.bootstrap.dispatchStep(ctx, run.ID, host, stepName, params)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to dispatch %s on %s: %s", run.ID, stepName, host, err)
	}
}

func (s *Service) dispatchFinalize(ctx context.Context, run *extensionsBootstrapRun, host, stepName string) {
	params, err := s.paramsForStep(ctx, run, stepName)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to prepare finalize step %s on %s: %s", run.ID, stepName, host, err)
		return
	}
	_, err = s.bootstrap.dispatchFinalizeStep(ctx, run.ID, host, stepName, params)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to dispatch finalize step %s on %s: %s", run.ID, stepName, host, err)
	}
}

func (s *Service) dispatchRollback(ctx context.Context, run *extensionsBootstrapRun, host, stepName string) {
	_, err := s.bootstrap.dispatchRollbackStep(ctx, run.ID, host, stepName)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to dispatch rollback %s on %s: %s", run.ID, stepName, host, err)
	}
}

func (s *Service) dispatchRunStep(ctx context.Context, run *extensionsBootstrapRun, stepName string) {
	params, err := s.paramsForStep(ctx, run, stepName)
	if errors.Is(err, errAdminPasswordGone) {
		// No later tick can recover it, so the replica set can never be formed.
		s.abandonRun(ctx, run.ID, err.Error())
		return
	}
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to prepare run-level step %s: %s", run.ID, stepName, err)
		return
	}
	_, err = s.bootstrap.dispatchRunStep(ctx, run.ID, stepName, params)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to dispatch run-level step %s: %s", run.ID, stepName, err)
	}
}

func (s *Service) finishBootstrapRun(ctx context.Context, run *extensionsBootstrapRun, runStatus, detail string) {
	_, err := s.bootstrap.finishRun(ctx, run.ID, runStatus, &detail)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to record it as %s: %s", run.ID, runStatus, err)
	}
}

// completeSucceededRun registers a succeeded run's hosts and settles the run once they are confirmed or the window closes.
func (s *Service) completeSucceededRun(ctx context.Context, run *extensionsBootstrapRun) {
	config, err := models.StartOmBootstrapRunRegistration(s.db.Querier, run.ID)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to load its registration state: %s", run.ID, err)
		return
	}
	now := time.Now()
	windowOpen := now.Sub(*config.RegistrationStartedAt) < bootstrapInventoryRefreshWindow
	// giveUp settles the run once this process has seen a failure last a window, keeping what the last good check found.
	giveUp := func(reason string) {
		if now.Sub(s.registrationFailureStarted(run.ID, now)) < bootstrapInventoryRefreshWindow {
			return
		}
		problems := config.RegistrationErrors
		if len(problems) == 0 {
			problems = make(models.OmRegistrationErrors, len(run.Hosts))
			for _, host := range run.Hosts {
				problems[host.Host] = reason
			}
		}
		s.markRunRegistered(run.ID, problems)
	}

	secret, err := models.FindOmBootstrapSecretByRunID(s.db.Querier, run.ID)
	if err != nil {
		s.l.Warnf("bootstrap run %s: succeeded but has no stored secret to register with: %s", run.ID, err)
		if errors.Is(err, models.ErrNotFound) {
			giveUp("Couldn't start monitoring this node: the monitoring credentials are missing. Add its MongoDB service to PMM manually.")
		} else {
			giveUp("Couldn't start monitoring this node: " + status.Convert(err).Message() + ". Add its MongoDB service to PMM manually.")
		}
		return
	}

	hostsByExecutor, err := s.inventoryHostsByExecutor(ctx)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to look up the inventory app's hosts: %s", run.ID, err)
		giveUp("Couldn't start monitoring this node: " + status.Convert(err).Message() + ". Add its MongoDB service to PMM manually.")
		return
	}
	s.clearRegistrationFailure(run.ID)

	problems := make(models.OmRegistrationErrors)
	unconfirmed := make([]string, 0, len(run.Hosts))
	for _, host := range run.Hosts {
		inventoryHost, ok := hostsByExecutor[host.Host]
		if !ok {
			s.l.Warnf("bootstrap run %s: executor %s has no row in the inventory app yet", run.ID, host.Host)
			problems[host.Host] = "This node isn't on the Nodes page. Reconnect it to PMM, then add its MongoDB service manually."
			continue
		}
		err = s.registerBootstrapHost(ctx, inventoryHost.NodeID, host.Host, run.ReplicaSetName, run.Port,
			config.Environment, config.Cluster, secret.MongoDBUsername.Reveal(), secret.MongoDBPassword.Reveal())
		if err != nil {
			s.l.Warnf("bootstrap run %s: failed to register %s with PMM: %s", run.ID, host.Host, err)
			problems[host.Host] = err.Error()
			continue
		}
		if !hasBootstrapService(s.db.Querier, inventoryHost, host.Host, run.Port) {
			unconfirmed = append(unconfirmed, inventoryHost.NodeID)
			problems[host.Host] = "This node's MongoDB service isn't showing as monitored yet. If it's missing from PMM Inventory, add it to PMM manually."
		}
	}

	if len(unconfirmed) > 0 {
		// The probe resolves services from PMM Extensions' copy of the inventory, so sync before re-probing.
		s.triggerInventorySync(ctx)
		s.triggerScopedInventoryRefresh(ctx, unconfirmed)
	}

	// This tick's lookup predates its registrations and syncs, so a run settles only after a check on the previous tick.
	if len(problems) > 0 && (windowOpen || !s.checkedOnPreviousTick(config.RegistrationCheckedAt)) {
		err = models.RecordOmBootstrapRunRegistrationCheck(s.db.Querier, run.ID, problems)
		if err != nil {
			s.l.Warnf("bootstrap run %s: failed to record its registration check: %s", run.ID, err)
		}
		return
	}
	// A host the previous check confirmed stays confirmed, whatever this tick read.
	maps.DeleteFunc(problems, func(host, _ string) bool {
		_, missed := config.RegistrationErrors[host]
		return !missed
	})
	s.markRunRegistered(run.ID, problems)
}

// markRunRegistered takes the run out of the sweep, recording what PMM could not register or confirm.
func (s *Service) markRunRegistered(runID string, problems models.OmRegistrationErrors) {
	err := models.MarkOmBootstrapRunRegistered(s.db.Querier, runID, problems)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to record its registration: %s", runID, err)
		return
	}
	s.clearRegistrationFailure(runID)
	for _, host := range slices.Sorted(maps.Keys(problems)) {
		s.l.Warnf("bootstrap run %s: gave up registering %s with PMM: %s", runID, host, problems[host])
	}
}

// beginTick remembers when this tick and the one before it started.
func (s *Service) beginTick(now time.Time) {
	s.stepperMu.Lock()
	defer s.stepperMu.Unlock()

	s.previousTickStartedAt, s.tickStartedAt = s.tickStartedAt, now
}

// forgetTicks drops what the stepper remembers between ticks, so it looks at every run again before settling one.
func (s *Service) forgetTicks() {
	s.stepperMu.Lock()
	defer s.stepperMu.Unlock()

	s.tickStartedAt, s.previousTickStartedAt = time.Time{}, time.Time{}
	s.registrationFailingSince = nil
}

// checkedOnPreviousTick reports whether checkedAt is from the stepper's previous tick, with no pause since.
func (s *Service) checkedOnPreviousTick(checkedAt *time.Time) bool {
	s.stepperMu.Lock()
	defer s.stepperMu.Unlock()

	return checkedAt != nil && !s.previousTickStartedAt.IsZero() && !checkedAt.Before(s.previousTickStartedAt)
}

// registrationFailureStarted returns when the stepper first saw the run's current registration failure.
func (s *Service) registrationFailureStarted(runID string, now time.Time) time.Time {
	s.stepperMu.Lock()
	defer s.stepperMu.Unlock()

	since, ok := s.registrationFailingSince[runID]
	if ok {
		return since
	}
	if s.registrationFailingSince == nil {
		s.registrationFailingSince = make(map[string]time.Time)
	}
	s.registrationFailingSince[runID] = now
	return now
}

func (s *Service) clearRegistrationFailure(runID string) {
	s.stepperMu.Lock()
	defer s.stepperMu.Unlock()

	delete(s.registrationFailingSince, runID)
}

func (s *Service) paramsForStep(ctx context.Context, run *extensionsBootstrapRun, stepName string) (map[string]string, error) {
	switch stepName {
	case "distribute_keyfile":
		secret, err := s.ensureBootstrapSecret(ctx, run)
		if err != nil {
			return nil, err
		}
		return map[string]string{"key_file_content": secret.KeyFile.Reveal()}, nil
	case initiateReplicaSetStep:
		secret, err := models.FindOmBootstrapSecretByRunID(s.db.Querier, run.ID)
		if errors.Is(err, models.ErrNotFound) {
			return nil, errAdminPasswordGone
		}
		if err != nil {
			return nil, fmt.Errorf("failed to look up the stored secret: %w", err)
		}
		if secret.AdminPassword.Reveal() == "" {
			return nil, errAdminPasswordGone
		}
		return map[string]string{
			"admin_username":      secret.AdminUsername.Reveal(),
			"admin_password":      secret.AdminPassword.Reveal(),
			"monitoring_username": secret.MongoDBUsername.Reveal(),
			"monitoring_password": secret.MongoDBPassword.Reveal(),
		}, nil
	default:
		return nil, nil //nolint:nilnil // "no params needed" is not an error
	}
}

// ensureBootstrapSecret returns the run's stored secret, generating it on first use; a losing concurrent insert returns the winner's.
func (s *Service) ensureBootstrapSecret(_ context.Context, run *extensionsBootstrapRun) (*models.OmBootstrapSecret, error) {
	secret, err := models.FindOmBootstrapSecretByRunID(s.db.Querier, run.ID)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, models.ErrNotFound) {
		return nil, fmt.Errorf("failed to look up the stored secret: %w", err)
	}

	// A run that asked for an administrator stored it at trigger time; one generated now would stand in for it.
	created, err := newBootstrapSecret(!run.CreateAdminUser)
	if err != nil {
		return nil, err
	}
	created.RunID = run.ID
	err = models.CreateOmBootstrapSecret(s.db.Querier, created)
	if err != nil {
		existing, findErr := models.FindOmBootstrapSecretByRunID(s.db.Querier, run.ID)
		if findErr == nil {
			return existing, nil
		}
		return nil, fmt.Errorf("failed to store the generated secret: %w", err)
	}
	return created, nil
}

// newBootstrapSecret generates a run's keyFile, its monitoring user and, if asked, a temporary administrator.
func newBootstrapSecret(temporaryAdmin bool) (*models.OmBootstrapSecret, error) {
	password, err := generateBootstrapSecret(bootstrapPasswordBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to generate a password: %w", err)
	}
	keyFile, err := generateBootstrapSecret(bootstrapKeyFileBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to generate a keyFile: %w", err)
	}
	secret := &models.OmBootstrapSecret{
		MongoDBUsername: bootstrapMongoDBUsername,
		MongoDBPassword: models.OmMongoDBPassword(password),
		KeyFile:         models.OmKeyFile(keyFile),
	}
	if temporaryAdmin {
		adminPassword, err := generateBootstrapSecret(bootstrapPasswordBytes)
		if err != nil {
			return nil, fmt.Errorf("failed to generate a password: %w", err)
		}
		secret.AdminUsername, secret.AdminPassword = bootstrapAdminUsername, models.OmAdminPassword(adminPassword)
	}
	return secret, nil
}

func generateBootstrapSecret(n int) (string, error) {
	raw := make([]byte, n)
	_, err := rand.Read(raw)
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

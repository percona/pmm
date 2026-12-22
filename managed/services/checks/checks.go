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

// Package checks provides advisor checks functionality.
package checks

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"github.com/AlekSi/pointer"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/model"
	"github.com/sirupsen/logrus"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/pi/check"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/utils/pdeathsig"
	"github.com/percona/pmm/utils/sqlrows"
	"github.com/percona/pmm/version"
)

const (
	startDelay        = time.Minute
	builtinChecksPath = "/usr/local/percona/checks"

	// How often the leader looks for runs queued and schedules changed on other HA nodes.
	queuedRunPollInterval = time.Minute
	// A scheduled run that starts later than this after falling due reports the run it waited for.
	lateRunThreshold = time.Minute
	// Recording a run's completion is retried this many times, the delay doubling each time.
	completeRunAttempts   = 5
	completeRunRetryDelay = time.Second
	// The leader closes a running run it does not execute after this long without an insight;
	// a live run records one at least once per check.
	abandonedRunTimeout = 2 * checkExecutionTimeout

	checkExecutionTimeout  = 5 * time.Minute  // limits execution time for every single check
	resultAwaitTimeout     = 20 * time.Second // should be greater than agents.defaultQueryActionTimeout
	scriptExecutionTimeout = 5 * time.Second  // time limit for running pmm-managed-starlark
	resultCheckInterval    = time.Second

	// Outcome of a planned check the run did not execute.
	notRunOutcome = "The run ended before executing the check, for example because PMM restarted."

	prometheusNamespace = "pmm_managed"
	prometheusSubsystem = "advisor"
)

// pmm-agent versions with known changes in Query Actions.
// To match all pre-release versions, add a '-0' suffix to the specified version.
var (
	pmmAgent3_0_0   = version.MustParse("3.0.0-0")
	pmmAgentInvalid = version.MustParse("3.0.0-invalid")

	b64 = base64.StdEncoding

	// An arbiter stores no users, so it rejects every query that needs authentication,
	// and a check with such a query can't run on it. This marks that rejection.
	errMongoDBArbiter = errors.New(agentv1.MongoDBArbiterUnauthorized)
)

// Service is responsible for interactions with Percona Check service.
type Service struct {
	agentsRegistry  agentsRegistry
	db              *reform.DB
	resultsRegistry *registry
	vmClient        victoriaMetricsClient
	clickhouseDB    *sql.DB

	l *logrus.Entry

	// wakeCh asks runChecksLoop to start a run queued on this node, or to pick
	// up a schedule changed on it, right away rather than at its next poll.
	wakeCh chan struct{}
	// execute runs a recorded run, and now is the scheduling clock; tests replace them.
	execute func(ctx context.Context, run *models.AdvisorRun) error
	now     func() time.Time

	am     sync.Mutex
	checks map[string]check.Check // Checks stored by name.

	mChecksExecuted      *prom.CounterVec
	mChecksAvailable     *prom.GaugeVec
	mChecksExecutionTime *prom.SummaryVec
	mNotifications       *prom.CounterVec
}

// queryPlaceholders contain known fields that can be used as placeholders in a check's query.
type queryPlaceholders struct {
	ServiceID   string
	ServiceName string
	NodeName    string
}

// New returns Service with given PMM version.
func New(
	db *reform.DB,
	agentsRegistry agentsRegistry,
	vmClient victoriaMetricsClient,
	clickhouseDB *sql.DB,
) *Service {
	l := logrus.WithField("component", "checks")

	s := &Service{
		db:              db,
		agentsRegistry:  agentsRegistry,
		resultsRegistry: newRegistry(),
		vmClient:        vmClient,
		clickhouseDB:    clickhouseDB,

		l:      l,
		wakeCh: make(chan struct{}, 1),

		mChecksExecuted: prom.NewCounterVec(prom.CounterOpts{
			Namespace: prometheusNamespace,
			Subsystem: prometheusSubsystem,
			Name:      "checks_executed_total",
			Help:      "Number of check scripts executed per service type, category, check name and source",
		}, []string{"service_type", "category", "check_name", "status", "source"}),

		mChecksAvailable: prom.NewGaugeVec(prom.GaugeOpts{
			Namespace: prometheusNamespace,
			Subsystem: prometheusSubsystem,
			Name:      "checks_available",
			Help:      "Number of checks loaded in PMM per service type, category, check name and source",
		}, []string{"service_type", "category", "check_name", "source"}),

		mChecksExecutionTime: prom.NewSummaryVec(prom.SummaryOpts{
			Namespace:  prometheusNamespace,
			Subsystem:  prometheusSubsystem,
			Name:       "check_execution_time_seconds",
			Help:       "Time taken to execute checks per service type, category, check name and source",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001}, //nolint:mnd
		}, []string{"service_type", "category", "check_name", "source"}),

		mNotifications: prom.NewCounterVec(prom.CounterOpts{
			Namespace: prometheusNamespace,
			Subsystem: prometheusSubsystem,
			Name:      "notifications_total",
			Help:      "Number of Advisor emails per kind and result",
		}, []string{"kind", "result"}),
	}

	// zero series from the start, so increase() counts the first email too
	for _, kind := range []string{notificationKindRun, notificationKindShared, notificationKindTest} {
		for _, result := range []string{notificationResultSent, notificationResultFailed} {
			s.mNotifications.WithLabelValues(kind, result)
		}
	}

	s.execute = s.run
	s.now = models.Now

	return s
}

// Run runs main service loops.
func (s *Service) Run(ctx context.Context) {
	s.l.Info("Starting...")
	defer s.l.Info("Done.")

	// schedules falling due from now on run, those during the start delay too
	since := s.now()

	err := s.reconcileBuiltinChecks(ctx)
	if err != nil {
		// Keep going with whatever is already stored in the DB.
		s.l.Errorf("Failed to reconcile built-in checks: %+v.", err)
	}
	s.finalizeInterruptedRuns(ctx)
	s.UpdateAdvisorsList(ctx)

	// delay for the first run to allow all agents to connect
	startCtx, startCancel := context.WithTimeout(ctx, startDelay)
	<-startCtx.Done()
	startCancel()
	if ctx.Err() != nil { // check the main context, not the startCtx
		return
	}

	s.runChecksLoop(ctx, since)
}

// scheduledRun is an occurrence of an Advisor schedule that fell due.
type scheduledRun struct {
	scheduleID   string
	scheduleName string
	scheduledFor time.Time
}

// runChecksLoop executes Advisor runs one at a time: the runs queued by
// StartChecks on any node, and the schedules that fall due after since. A
// schedule that falls due during a run waits until the run ends; occurrences
// before since are skipped.
func (s *Service) runChecksLoop(ctx context.Context, since time.Time) {
	poll := time.NewTicker(queuedRunPollInterval)
	defer poll.Stop()

	var waiting []scheduledRun
	var current string
	var done chan struct{}
	for {
		now := s.now()
		due, next, err := s.dueSchedules(ctx, since, now)
		if err != nil {
			// due schedules are not lost: the next pass looks for them again
			s.l.Errorf("Failed to look for due Advisor schedules: %+v", err)
		} else {
			since = now
			waiting = s.addWaiting(waiting, due, current)
		}

		if done == nil {
			var run *models.AdvisorRun
			run, waiting = s.nextRun(ctx, waiting)
			if run != nil {
				current, done = run.ID, s.goRun(ctx, run)
			}
		}

		var wake <-chan time.Time
		if !next.IsZero() {
			wake = time.After(next.Sub(now))
		}
		select {
		case <-ctx.Done():
			if done != nil {
				<-done
			}
			return
		case <-done:
			current, done = "", nil
		case <-s.wakeCh:
		case <-poll.C:
		case <-wake:
		}
	}
}

// dueSchedules returns the enabled schedules that fell due after since, up to
// now, and when the next one falls due (zero when none will). A schedule
// created or changed after its time today is not due until its next time.
func (s *Service) dueSchedules(ctx context.Context, since, now time.Time) ([]scheduledRun, time.Time, error) {
	schedules, err := models.FindAdvisorSchedules(ctx, s.db.Querier)
	if err != nil {
		return nil, time.Time{}, err
	}

	var due []scheduledRun
	var next time.Time
	for _, sc := range schedules {
		if !sc.Enabled {
			continue
		}

		from := since
		if sc.UpdatedAt.After(from) {
			from = sc.UpdatedAt
		}
		at := sc.NextRunAfter(from)
		if at.IsZero() {
			continue
		}
		if !at.After(now) {
			due = append(due, scheduledRun{scheduleID: sc.ID, scheduleName: sc.Name, scheduledFor: at})
			at = sc.NextRunAfter(now)
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return due, next, nil
}

// addWaiting adds the due schedules that are not waiting yet, and keeps the
// waiting ones in start order: by the time they fell due, then by name.
func (s *Service) addWaiting(waiting, due []scheduledRun, current string) []scheduledRun {
	for _, d := range due {
		if slices.ContainsFunc(waiting, func(w scheduledRun) bool { return w.scheduleID == d.scheduleID }) {
			continue
		}
		if current != "" {
			s.logDeferred([]scheduledRun{d}, current)
		}
		waiting = append(waiting, d)
	}

	slices.SortStableFunc(waiting, func(a, b scheduledRun) int {
		return cmp.Or(a.scheduledFor.Compare(b.scheduledFor), cmp.Compare(a.scheduleName, b.scheduleName))
	})
	return waiting
}

// logDeferred warns that the schedules wait for the given run to finish.
func (s *Service) logDeferred(waiting []scheduledRun, runID string) {
	for _, w := range waiting {
		s.l.WithField("schedule_id", w.scheduleID).
			Warnf("Advisor schedule '%s' is deferred until run %s finishes.", w.scheduleName, runID)
	}
}

// nextRun picks and claims the run to start next: the queued run if there is
// one, else the first waiting schedule that still exists and is enabled. It
// returns the run, nil when there is nothing to start, and what still waits.
func (s *Service) nextRun(ctx context.Context, waiting []scheduledRun) (*models.AdvisorRun, []scheduledRun) {
	active, err := models.FindActiveAdvisorRun(ctx, s.db.Querier)
	if err != nil {
		s.l.Error(err)
		return nil, waiting
	}

	// a running run here is not ours: a former leader may be finishing it, or recording its completion failed
	if active != nil && active.Status != models.AdvisorRunStatusQueued {
		if s.closeAbandonedRun(ctx, active) {
			return s.nextRun(ctx, waiting)
		}
		if len(waiting) != 0 {
			s.l.Warnf("Scheduled Advisor checks are deferred until run %s finishes.", active.ID)
		}
		return nil, waiting
	}

	if active != nil {
		ok, err := models.StartQueuedAdvisorRun(ctx, s.db.Querier, active.ID, models.Now())
		if err != nil {
			s.l.Error(err)
			return nil, waiting
		}
		if !ok {
			return nil, waiting
		}
		active.Status = models.AdvisorRunStatusRunning
		s.logDeferred(waiting, active.ID)
		return active, waiting
	}

	if len(waiting) == 0 {
		return nil, waiting
	}

	settings, err := models.GetSettings(s.db)
	if err != nil {
		s.l.Error(err)
		return nil, waiting
	}
	if !settings.IsAdvisorsEnabled() {
		s.l.Info("Advisor checks are not enabled, skipping the scheduled runs.")
		return nil, nil
	}

	for len(waiting) != 0 {
		next := waiting[0]
		l := s.l.WithField("schedule_id", next.scheduleID)
		sc, err := models.FindAdvisorScheduleByID(ctx, s.db.Querier, next.scheduleID)
		switch {
		case status.Code(err) == codes.NotFound:
			l.Infof("Skipping Advisor schedule '%s': it was deleted.", next.scheduleName)
			waiting = waiting[1:]
			continue
		case err != nil:
			l.Error(err)
			return nil, waiting
		case !sc.Enabled:
			l.Infof("Skipping Advisor schedule '%s': it was disabled.", sc.Name)
			waiting = waiting[1:]
			continue
		}

		run := &models.AdvisorRun{
			TriggeredBy:  models.CheckTriggeredByScheduler,
			Status:       models.AdvisorRunStatusRunning,
			CheckNames:   sc.CheckNames,
			ServiceIDs:   sc.ServiceIDs,
			ScheduleID:   &sc.ID,
			ScheduleName: sc.Name,
			ScheduledFor: &next.scheduledFor,
		}
		err = models.CreateAdvisorRun(ctx, s.db.Querier, run)
		if errors.Is(err, models.ErrAdvisorRunInProgress) {
			// another node queued a run since the lookup above, so start that one first
			return s.nextRun(ctx, waiting)
		}
		if err != nil {
			l.Errorf("Failed to record a scheduled Advisor run: %+v", err)
			return nil, waiting
		}

		l.WithField("run_id", run.ID).Infof("Starting scheduled Advisor checks of schedule '%s'.", sc.Name)
		s.logDeferred(waiting[1:], run.ID)
		return run, waiting[1:]
	}
	return nil, waiting
}

// goRun executes the run in the background and returns a channel closed when it ends.
func (s *Service) goRun(ctx context.Context, run *models.AdvisorRun) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := s.execute(ctx, run)
		if err != nil {
			s.l.Error(err)
		}
	}()
	return done
}

// GetInsights returns Advisor insights matching the filters,
// together with the total number of matching rows (ignoring pagination).
func (s *Service) GetInsights(ctx context.Context, filters models.InsightFilters, pageIndex, pageSize int) ([]*models.Insight, int, error) {
	results, err := models.FindInsights(ctx, s.db.Querier, filters, pageIndex, pageSize)
	if err != nil {
		return nil, 0, err
	}

	total, err := models.CountInsights(ctx, s.db.Querier, filters)
	if err != nil {
		return nil, 0, err
	}

	return results, total, nil
}

// GetRuns returns Advisor check executions matching the filters, plus the total
// number of matches, ignoring pagination.
func (s *Service) GetRuns(ctx context.Context, filters models.AdvisorRunFilters, pageIndex, pageSize int) ([]*models.AdvisorRun, int, error) {
	runs, err := models.FindAdvisorRuns(ctx, s.db.Querier, filters, pageIndex, pageSize)
	if err != nil {
		return nil, 0, err
	}

	total, err := models.CountAdvisorRuns(ctx, s.db.Querier, filters)
	if err != nil {
		return nil, 0, err
	}

	return runs, total, nil
}

// GetInsightsFilterValues returns the distinct service and node names present in the
// Advisor insights.
func (s *Service) GetInsightsFilterValues(ctx context.Context) ([]string, []string, error) {
	return models.FindInsightFilterValues(ctx, s.db.Querier)
}

// StartChecks queues an Advisor run and returns its ID. The leader starts it
// right away when this node leads, or at its next poll otherwise. If checkNames
// are given, only those checks run; if serviceIDs are given, only against those
// services. While another run is queued or running, it returns
// *services.AdvisorRunInProgressError.
func (s *Service) StartChecks(ctx context.Context, checkNames, serviceIDs []string) (string, error) {
	return s.queueRun(ctx, &models.AdvisorRun{
		TriggeredBy: models.CheckTriggeredByUser,
		CheckNames:  checkNames,
		ServiceIDs:  serviceIDs,
	})
}

// RunSchedule queues a run of the schedule's checks against its services, emailed
// as the schedule chooses, and returns its ID. Like StartChecks, it returns
// *services.AdvisorRunInProgressError while another run is queued or running.
func (s *Service) RunSchedule(ctx context.Context, scheduleID string) (string, error) {
	sc, err := models.FindAdvisorScheduleByID(ctx, s.db.Querier, scheduleID)
	if err != nil {
		return "", err
	}

	return s.queueRun(ctx, &models.AdvisorRun{
		TriggeredBy:  models.CheckTriggeredByUser,
		CheckNames:   sc.CheckNames,
		ServiceIDs:   sc.ServiceIDs,
		ScheduleID:   &sc.ID,
		ScheduleName: sc.Name,
	})
}

// queueRun records the user-requested run as queued and wakes the leader's loop.
func (s *Service) queueRun(ctx context.Context, run *models.AdvisorRun) (string, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return "", err
	}

	if !settings.IsAdvisorsEnabled() {
		return "", services.ErrAdvisorsDisabled
	}

	run.Status = models.AdvisorRunStatusQueued
	err = models.CreateAdvisorRun(ctx, s.db.Querier, run)
	if errors.Is(err, models.ErrAdvisorRunInProgress) {
		return "", s.runInProgressError(ctx)
	}
	if err != nil {
		return "", fmt.Errorf("failed to queue an Advisor run: %w", err)
	}

	s.wake()
	return run.ID, nil
}

// wake asks runChecksLoop, if it runs on this node, to look for queued runs and due schedules now.
func (s *Service) wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// GetSchedules returns all Advisor schedules ordered by time of day, then name.
func (s *Service) GetSchedules(ctx context.Context) ([]*models.AdvisorSchedule, error) {
	return models.FindAdvisorSchedules(ctx, s.db.Querier)
}

// GetLastScheduleRuns returns the most recent run of every schedule that has one, by schedule ID.
func (s *Service) GetLastScheduleRuns(ctx context.Context) (map[string]*models.AdvisorRun, error) {
	return models.FindLastAdvisorRunsBySchedule(ctx, s.db.Querier)
}

// GetRunsWaitedFor returns, by run ID, the run each of the given scheduled runs
// waited for when it started late.
func (s *Service) GetRunsWaitedFor(ctx context.Context, runs []*models.AdvisorRun) (map[string]*models.AdvisorRun, error) {
	return models.FindAdvisorRunsWaitedFor(ctx, s.db.Querier, runs, lateRunThreshold)
}

// CreateSchedule validates and stores a new Advisor schedule.
func (s *Service) CreateSchedule(ctx context.Context, sc *models.AdvisorSchedule) error {
	err := models.CreateAdvisorSchedule(ctx, s.db.Querier, sc)
	if err != nil {
		return err
	}

	s.l.WithField("schedule_id", sc.ID).Infof("Created Advisor schedule '%s'.", sc.Name)
	s.wake()
	return nil
}

// UpdateSchedule validates the schedule and replaces the stored one with the same ID.
func (s *Service) UpdateSchedule(ctx context.Context, sc *models.AdvisorSchedule) error {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.UpdateAdvisorSchedule(ctx, tx.Querier, sc)
	})
	if err != nil {
		return err
	}

	s.l.WithField("schedule_id", sc.ID).Infof("Updated Advisor schedule '%s'.", sc.Name)
	s.wake()
	return nil
}

// DeleteSchedule deletes the Advisor schedule with the given ID.
func (s *Service) DeleteSchedule(ctx context.Context, id string) error {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.RemoveAdvisorSchedule(ctx, tx.Querier, id)
	})
	if err != nil {
		return err
	}

	s.l.WithField("schedule_id", id).Info("Deleted Advisor schedule.")
	s.wake()
	return nil
}

// CreateDefaultSchedule creates the default Advisor schedule unless any schedule exists.
func (s *Service) CreateDefaultSchedule(ctx context.Context) error {
	created, err := models.CreateDefaultAdvisorSchedule(ctx, s.db.Querier)
	if err != nil {
		return fmt.Errorf("failed to create the default Advisor schedule: %w", err)
	}

	if created {
		s.l.Info("Created the default Advisor schedule.")
		s.wake()
	}
	return nil
}

// runInProgressError describes the run that holds the run slot, and logs the rejection.
func (s *Service) runInProgressError(ctx context.Context) error {
	active, err := models.FindActiveAdvisorRun(ctx, s.db.Querier)
	if err != nil {
		return err
	}

	runErr := &services.AdvisorRunInProgressError{Run: active, Now: models.Now()}
	l := s.l
	if active != nil {
		l = l.WithField("run_id", active.ID)
	}
	l.Warnf("Rejected a request to run Advisor checks: %s", runErr)
	return runErr
}

// runInfo identifies a single Advisor checks execution run.
type runInfo struct {
	runID       string
	triggeredBy models.CheckTriggeredBy
}

// run executes a recorded run: the checks it names against the services it
// names (all when none), then closes it out.
func (s *Service) run(ctx context.Context, run *models.AdvisorRun) error {
	s.UpdateAdvisorsList(ctx)

	ri := runInfo{runID: run.ID, triggeredBy: run.TriggeredBy}
	checkNames, serviceIDs := []string(run.CheckNames), []string(run.ServiceIDs)

	plan, err := s.planRun(ctx, checkNames, serviceIDs, ri)
	if err != nil {
		// planning precedes every check; a shutdown interrupts the run instead
		status := models.AdvisorRunStatusAborted
		if ctx.Err() != nil {
			status = models.AdvisorRunStatusInterrupted
		}
		s.finishRun(ctx, ri.runID, status)
		return err
	}

	res := s.executePlan(ctx, plan, ri)

	switch {
	case len(serviceIDs) != 0:
		// A service-scoped run must not drop the other services' findings.
		s.resultsRegistry.deleteByNameAndService(checkNames, serviceIDs)
	case len(checkNames) != 0:
		// If we run some specific checks, delete previous results for them.
		s.resultsRegistry.deleteByName(checkNames)
	default:
		// If we run all checks, delete all previous results.
		s.resultsRegistry.cleanup()
	}

	s.resultsRegistry.set(res)

	status := models.AdvisorRunStatusCompleted
	if ctx.Err() != nil {
		// stopped part-way, e.g. by a shutdown or a loss of HA leadership
		status = models.AdvisorRunStatusInterrupted
	}

	// a scheduled run with nothing to check, e.g. before any database is added, is not kept
	if status == models.AdvisorRunStatusCompleted && len(plan) == 0 && ri.triggeredBy == models.CheckTriggeredByScheduler {
		deleted, err := models.DeleteEmptyAdvisorRun(ctx, s.db.Querier, ri.runID)
		if err != nil {
			s.l.Warnf("Failed to discard the empty Advisor run %s: %+v", ri.runID, err)
		}
		if deleted {
			s.l.WithField("run_id", ri.runID).Info("Discarded the scheduled Advisor run: nothing to check.")
			return nil
		}
	}

	s.finishRun(ctx, ri.runID, status)
	if status != models.AdvisorRunStatusCompleted {
		return nil
	}

	// Best-effort: email the completed run to the configured Advisor contact point.
	s.maybeSendAdvisorNotification(ctx, run)

	return nil
}

// CleanupCheckResults drops all check results in the registry.
func (s *Service) CleanupCheckResults() {
	s.resultsRegistry.cleanup()
}

// GetChecks retrieves a map of checks from the service.
func (s *Service) GetChecks() (map[string]check.Check, error) {
	s.am.Lock()
	defer s.am.Unlock()

	res := make(map[string]check.Check, len(s.checks))
	for _, c := range s.checks {
		res[c.Name] = c
	}

	return res, nil
}

// GetDisabledChecks returns the names of globally-disabled checks.
func (s *Service) GetDisabledChecks(ctx context.Context) ([]string, error) {
	return models.FindDisabledAdvisorCheckNames(ctx, s.db.Querier)
}

// GetDisabledServicesForChecks returns a map of check name to the service IDs
// for which that check is disabled.
func (s *Service) GetDisabledServicesForChecks(ctx context.Context) (map[string][]string, error) {
	return models.FindAdvisorCheckDisabledServices(ctx, s.db.Querier)
}

// DisableChecks disables checks with provided names.
func (s *Service) DisableChecks(ctx context.Context, checkNames []string) error {
	err := s.setChecksDisabled(ctx, checkNames, true)
	if err != nil {
		return fmt.Errorf("failed to disable checks: %w", err)
	}

	return nil
}

// EnableChecks enables checks with provided names.
func (s *Service) EnableChecks(ctx context.Context, checkNames []string) error {
	err := s.setChecksDisabled(ctx, checkNames, false)
	if err != nil {
		return fmt.Errorf("failed to enable checks: %w", err)
	}

	return nil
}

// setChecksDisabled sets the global disabled flag for the named checks.
// Per-service disable settings are left untouched, so they still apply once
// a check is re-enabled globally.
func (s *Service) setChecksDisabled(ctx context.Context, checkNames []string, disabled bool) error {
	if len(checkNames) == 0 {
		return nil
	}

	checks, err := s.GetChecks()
	if err != nil {
		return err
	}

	for _, c := range checkNames {
		if _, ok := checks[c]; !ok {
			return fmt.Errorf("unknown check %s", c)
		}
	}

	return s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.SetAdvisorChecksDisabled(ctx, tx.Querier, checkNames, disabled)
	})
}

// DisableChecksForServices disables a check for the given services, keeping it
// enabled elsewhere. It is not allowed for globally-disabled checks.
func (s *Service) DisableChecksForServices(ctx context.Context, checkName string, serviceIDs []string) error {
	if len(serviceIDs) == 0 {
		return nil
	}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		c, err := models.FindAdvisorCheckByName(tx.WithContext(ctx), checkName)
		if err != nil {
			if errors.Is(err, reform.ErrNoRows) {
				return status.Errorf(codes.NotFound, "advisor check %s not found", checkName)
			}
			return err
		}

		if c.Disabled {
			return status.Errorf(codes.FailedPrecondition,
				"advisor check %s is disabled globally; enable it globally to manage per-service settings", checkName)
		}

		services, err := models.FindServicesByIDs(tx.WithContext(ctx), serviceIDs)
		if err != nil {
			return err
		}
		for _, id := range serviceIDs {
			if _, ok := services[id]; !ok {
				return status.Errorf(codes.NotFound, "service with ID %s not found", id)
			}
		}

		ids, err := c.GetDisabledServiceIDs()
		if err != nil {
			return err
		}

		existing := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			existing[id] = struct{}{}
		}
		for _, id := range serviceIDs {
			if _, ok := existing[id]; !ok {
				existing[id] = struct{}{}
				ids = append(ids, id)
			}
		}

		_, err = models.ChangeAdvisorCheckDisabledServices(ctx, tx.Querier, checkName, ids)
		return err
	})
	if errTx != nil {
		return errTx
	}

	s.l.Infof("Disabled check %s for services: %s.", checkName, strings.Join(serviceIDs, ", "))
	return nil
}

// EnableChecksForServices removes the per-service disable of a check for the
// given services. IDs of already-removed services are accepted so stale
// entries can always be cleaned up.
func (s *Service) EnableChecksForServices(ctx context.Context, checkName string, serviceIDs []string) error {
	if len(serviceIDs) == 0 {
		return nil
	}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		c, err := models.FindAdvisorCheckByName(tx.WithContext(ctx), checkName)
		if err != nil {
			if errors.Is(err, reform.ErrNoRows) {
				return status.Errorf(codes.NotFound, "advisor check %s not found", checkName)
			}
			return err
		}

		ids, err := c.GetDisabledServiceIDs()
		if err != nil {
			return err
		}

		remove := make(map[string]struct{}, len(serviceIDs))
		for _, id := range serviceIDs {
			remove[id] = struct{}{}
		}
		kept := make([]string, 0, len(ids))
		for _, id := range ids {
			if _, ok := remove[id]; !ok {
				kept = append(kept, id)
			}
		}

		_, err = models.ChangeAdvisorCheckDisabledServices(ctx, tx.Querier, checkName, kept)
		return err
	})
	if errTx != nil {
		return errTx
	}

	s.l.Infof("Enabled check %s for services: %s.", checkName, strings.Join(serviceIDs, ", "))
	return nil
}

// CreateAdvisorCheck creates a new user-authored advisor check and reloads the check list.
func (s *Service) CreateAdvisorCheck(ctx context.Context, c check.Check) error {
	c.Version = check.MaxSupportedVersion
	c.UserDefined = true

	err := c.Validate()
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "invalid advisor check: %v", err)
	}

	// the reserved prefix keeps user checks from colliding with current or
	// future Percona-shipped check names
	if !strings.HasPrefix(c.Name, check.UserCheckNamePrefix) {
		return status.Errorf(codes.InvalidArgument,
			"user check name must start with %s", check.UserCheckNamePrefix)
	}

	existing, err := s.GetChecks()
	if err != nil {
		return err
	}
	if _, ok := existing[c.Name]; ok {
		return status.Errorf(codes.AlreadyExists, "advisor check %s already exists", c.Name)
	}

	m, err := userCheckToModel(c)
	if err != nil {
		return err
	}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := models.CreateAdvisorCheck(tx.Querier, m)
		return err
	})
	if errTx != nil {
		return fmt.Errorf("failed to create advisor check: %w", errTx)
	}

	s.UpdateAdvisorsList(ctx)
	return nil
}

// UpdateAdvisorCheck updates an existing user-authored advisor check and reloads the check list.
func (s *Service) UpdateAdvisorCheck(ctx context.Context, c check.Check) error {
	c.Version = check.MaxSupportedVersion
	c.UserDefined = true

	err := c.Validate()
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "invalid advisor check: %v", err)
	}

	err = s.ensureUserCheck(c.Name)
	if err != nil {
		return err
	}

	m, err := userCheckToModel(c)
	if err != nil {
		return err
	}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := models.UpdateAdvisorCheck(tx.Querier, m)
		return err
	})
	if errTx != nil {
		return fmt.Errorf("failed to update advisor check: %w", errTx)
	}

	s.UpdateAdvisorsList(ctx)
	return nil
}

// DeleteAdvisorCheck deletes a user-authored advisor check and reloads the check list.
func (s *Service) DeleteAdvisorCheck(ctx context.Context, name string) error {
	err := s.ensureUserCheck(name)
	if err != nil {
		return err
	}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.RemoveAdvisorCheck(tx.Querier, name)
	})
	if errTx != nil {
		return fmt.Errorf("failed to delete advisor check: %w", errTx)
	}

	s.UpdateAdvisorsList(ctx)
	return nil
}

// TestAdvisorCheck executes an advisor check definition against a single service
// and returns its findings without saving the check or persisting the results.
func (s *Service) TestAdvisorCheck(ctx context.Context, c check.Check, serviceID string) ([]services.CheckResult, string, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, "", err
	}
	if !settings.IsAdvisorsEnabled() {
		return nil, "", services.ErrAdvisorsDisabled
	}

	c.Version = check.MaxSupportedVersion
	c.UserDefined = true

	err = c.Validate()
	if err != nil {
		return nil, "", status.Errorf(codes.InvalidArgument, "invalid advisor check: %v", err)
	}

	serviceType, err := serviceTypeForTechnology(c.Technology)
	if err != nil {
		return nil, "", err
	}

	targets, _, err := s.findTargets(ctx, serviceType, s.minPMMAgentVersion(c), nil)
	if err != nil {
		return nil, "", err
	}

	for _, target := range targets {
		if target.ServiceID != serviceID {
			continue
		}
		// collect the script's print() output so check authors can debug their scripts
		var scriptOutput bytes.Buffer
		res, err := s.executeCheck(ctx, target, c, &scriptOutput)
		output := strings.TrimSpace(scriptOutput.String())
		if err != nil {
			// a status error keeps the query/script failure details visible to
			// the caller; plain errors are masked by the gRPC interceptor
			msg := fmt.Sprintf("Failed to execute check %s on service '%s': %v", c.Name, target.ServiceName, err)
			if output != "" {
				// keep the error itself on top; the print output goes below it
				msg += "\n\nScript output:\n" + output
			}
			return nil, "", status.Error(codes.FailedPrecondition, msg)
		}
		return res, output, nil
	}

	// no target matched - diagnose why so the error states the actual reason
	service, err := models.FindServiceByID(s.db.WithContext(ctx), serviceID)
	if err != nil {
		return nil, "", err
	}

	switch {
	case service.ServiceName == models.PMMServerPostgreSQLServiceName:
		return nil, "", status.Error(codes.FailedPrecondition,
			"PMM Server's internal PostgreSQL database cannot be targeted by advisor checks")
	case service.ServiceType != serviceType:
		return nil, "", status.Errorf(codes.FailedPrecondition,
			"Service '%s' is a %s service, but this check targets %s services",
			service.ServiceName, service.ServiceType, serviceType)
	default:
		return nil, "", status.Errorf(codes.FailedPrecondition,
			"Service '%s' has no compatible pmm-agent: it may be missing, disconnected or outdated",
			service.ServiceName)
	}
}

// serviceTypeForTechnology maps a check technology to the service type it targets.
func serviceTypeForTechnology(technology check.Technology) (models.ServiceType, error) {
	switch technology {
	case check.MySQL:
		return models.MySQLServiceType, nil
	case check.PostgreSQL:
		return models.PostgreSQLServiceType, nil
	case check.MongoDB:
		return models.MongoDBServiceType, nil
	default:
		return "", status.Errorf(codes.InvalidArgument, "Unknown check technology %s", technology)
	}
}

// ListTestTargets returns the services an advisor check of the given technology can
// be tested against. The minimum agent version is check-specific and unknown
// before the check is final, so it is not applied here; checks:test reports an
// outdated agent precisely when it happens.
func (s *Service) ListTestTargets(ctx context.Context, technology check.Technology) ([]services.Target, error) {
	serviceType, err := serviceTypeForTechnology(technology)
	if err != nil {
		return nil, err
	}

	targets, _, err := s.findTargets(ctx, serviceType, nil, nil)
	if err != nil {
		return nil, err
	}

	sort.Slice(targets, func(i, j int) bool {
		return targets[i].ServiceName < targets[j].ServiceName
	})
	return targets, nil
}

// ListServices returns the MySQL, PostgreSQL and MongoDB services Advisor checks run against,
// ordered by name. Unlike a run, it does not resolve how a pmm-agent reaches them.
func (s *Service) ListServices(ctx context.Context) ([]services.Target, error) {
	q := s.db.WithContext(ctx)
	var found []*models.Service
	for _, serviceType := range []models.ServiceType{models.MySQLServiceType, models.PostgreSQLServiceType, models.MongoDBServiceType} {
		typed, err := models.FindServices(q, models.ServiceFilters{ServiceType: &serviceType})
		if err != nil {
			return nil, err
		}
		found = append(found, typed...)
	}

	nodeIDs := make([]string, 0, len(found))
	for _, service := range found {
		nodeIDs = append(nodeIDs, service.NodeID)
	}
	slices.Sort(nodeIDs)
	nodes, err := models.FindNodesByIDs(q, slices.Compact(nodeIDs))
	if err != nil {
		return nil, err
	}
	nodeNames := make(map[string]string, len(nodes))
	for _, node := range nodes {
		nodeNames[node.NodeID] = node.NodeName
	}

	res := make([]services.Target, 0, len(found))
	for _, service := range found {
		if service.ServiceName == models.PMMServerPostgreSQLServiceName {
			continue
		}
		res = append(res, services.Target{
			ServiceID:   service.ServiceID,
			ServiceName: service.ServiceName,
			ServiceType: service.ServiceType,
			NodeID:      service.NodeID,
			NodeName:    nodeNames[service.NodeID],
			Environment: service.Environment,
			Cluster:     service.Cluster,
		})
	}
	slices.SortFunc(res, func(a, b services.Target) int {
		return cmp.Compare(a.ServiceName, b.ServiceName)
	})
	return res, nil
}

// GetSettings returns the PMM Server settings, defaults included.
func (s *Service) GetSettings(ctx context.Context) (*models.Settings, error) {
	return models.GetSettings(s.db.WithContext(ctx))
}

// ensureUserCheck verifies that the named check exists and is user-authored.
// It returns a NotFound error for unknown checks and a FailedPrecondition error
// for Percona-shipped checks, whose content is immutable.
func (s *Service) ensureUserCheck(name string) error {
	c, err := models.FindAdvisorCheckByName(s.db.Querier, name)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return status.Errorf(codes.NotFound, "Advisor check %s not found", name)
		}
		return err
	}

	if c.Source != models.UserCheckSource {
		return status.Errorf(codes.FailedPrecondition, "Advisor check %s is shipped by Percona and cannot be modified", name)
	}
	return nil
}

// userCheckToModel converts a user-authored check.Check into its DB representation.
func userCheckToModel(c check.Check) (*models.AdvisorCheck, error) {
	m, err := checkToModel(c)
	if err != nil {
		return nil, err
	}

	m.Source = models.UserCheckSource
	return m, nil
}

// checkToModel converts a check.Check into its DB representation, leaving the
// source and settings columns at their zero values.
func checkToModel(c check.Check) (*models.AdvisorCheck, error) {
	queries, err := json.Marshal(c.Queries)
	if err != nil {
		return nil, fmt.Errorf("failed to encode queries: %w", err)
	}

	return &models.AdvisorCheck{
		Name:        c.Name,
		Version:     c.Version,
		Summary:     c.Summary,
		Description: c.Description,
		Category:    c.Category,
		Technology:  string(c.Technology),
		Queries:     queries,
		Script:      c.Script,
	}, nil
}

// modelToCheck converts a DB advisor check into a check.Check.
func modelToCheck(m *models.AdvisorCheck) (check.Check, error) {
	var queries []check.Query
	err := json.Unmarshal(m.Queries, &queries)
	if err != nil {
		return check.Check{}, fmt.Errorf("failed to decode queries: %w", err)
	}

	return check.Check{
		Version:     m.Version,
		Name:        m.Name,
		Summary:     m.Summary,
		Description: m.Description,
		Category:    m.Category,
		Technology:  check.Technology(m.Technology),
		Queries:     queries,
		Script:      m.Script,
		UserDefined: m.Source == models.UserCheckSource,
	}, nil
}

// waitForResult periodically checks result state and returns it when complete.
func (s *Service) waitForResult(ctx context.Context, resultID string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, resultAwaitTimeout)
	defer cancel()

	ticker := time.NewTicker(resultCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		res, err := models.FindActionResultByID(s.db.Querier, resultID)
		if err != nil {
			return nil, err
		}

		if !res.Done {
			continue
		}

		if res.Error != "" {
			return nil, actionError(resultID, res.Error)
		}

		return []byte(res.Output), nil
	}
}

// actionError returns the error of a failed Action, recognizable with errors.Is as errMongoDBArbiter
// if pmm-agent reported that an arbiter rejected the query.
func actionError(resultID, msg string) error {
	if rest, ok := strings.CutPrefix(msg, agentv1.MongoDBArbiterUnauthorized); ok {
		return fmt.Errorf("action %s failed: %w%s", resultID, errMongoDBArbiter, rest)
	}
	return fmt.Errorf("action %s failed: %s", resultID, msg)
}

func (s *Service) minPMMAgentVersion(c check.Check) *version.Parsed {
	res := pmmAgent3_0_0 // minimum version that can be used with advisors
	for _, query := range c.Queries {
		v := s.minPMMAgentVersionForType(query.Type)
		if v != nil && res.Less(v) {
			res = v
		}
	}

	return res
}

// minPMMAgentVersion returns the minimal version of pmm-agent that can handle the given check type.
func (s *Service) minPMMAgentVersionForType(t check.Type) *version.Parsed {
	switch t {
	case check.MySQLSelect:
		fallthrough
	case check.MySQLShow:
		fallthrough
	case check.PostgreSQLSelect:
		fallthrough
	case check.PostgreSQLShow:
		fallthrough
	case check.MongoDBBuildInfo:
		fallthrough
	case check.MongoDBGetParameter:
		fallthrough
	case check.MongoDBGetCmdLineOpts:
		fallthrough
	case check.MongoDBReplSetGetStatus:
		fallthrough
	case check.MongoDBGetDiagnosticData:
		return pmmAgent3_0_0

	case check.MetricsRange:
		fallthrough
	case check.MetricsInstant:
		fallthrough
	case check.ClickHouseSelect:
		return nil // These types of queries don't require pmm agent at all, so any version is good.

	default:
		s.l.Warnf("minPMMAgentVersion: unhandled check type '%s'.", t)
		return pmmAgentInvalid
	}
}

// filterChecks filters checks by several parameters. If enable slice is specified then only matched checks will be
// returned, empty enable slice means `all enabled`. Checks specified in disabled slice are skipped, empty `disabled`
// slice means `nothing disabled`.
func (s *Service) filterChecks(checks map[string]check.Check, disable, enable []string) map[string]check.Check {
	res := make(map[string]check.Check)
	disableMap := make(map[string]struct{}, len(disable))
	for _, e := range disable {
		disableMap[e] = struct{}{}
	}

	enableMap := make(map[string]struct{}, len(enable))
	for _, e := range enable {
		enableMap[e] = struct{}{}
	}

	for n, c := range checks {
		// If check enabled explicitly or all checks enabled by passing empty `enable` slice.
		if _, ok := enableMap[c.Name]; ok || len(enableMap) == 0 {
			// Filter disabled checks.
			if _, ok := disableMap[c.Name]; ok {
				s.l.Warnf("Check %s is disabled, skipping it.", c.Name)
				continue
			}

			res[n] = c
		}
	}

	return res
}

// getActiveUserServiceTypes returns a set of service types that have at least one user-added service.
func (s *Service) getActiveUserServiceTypes() (map[models.ServiceType]struct{}, error) {
	serviceTypes, err := models.FindActiveUserServiceTypes(s.db.Querier)
	if err != nil {
		return nil, err
	}

	result := make(map[models.ServiceType]struct{}, len(serviceTypes))
	for _, st := range serviceTypes {
		result[st] = struct{}{}
	}
	return result, nil
}

// plannedCheck is a check a run executes against a target, and the pending
// insight that records its outcome.
type plannedCheck struct {
	check   check.Check
	target  services.Target
	insight *models.Insight
}

// planRun works out which checks the run executes against which services and
// records each pair as a pending insight; a service a check cannot reach is
// recorded as an error right away. If checkNames are specified only matched
// checks are planned; if serviceIDs are specified only those services are targeted.
func (s *Service) planRun(ctx context.Context, checkNames, serviceIDs []string, ri runInfo) ([]plannedCheck, error) {
	disabledChecks, err := s.GetDisabledChecks(ctx)
	if err != nil {
		return nil, err
	}

	disabledServices, err := s.GetDisabledServicesForChecks(ctx)
	if err != nil {
		return nil, err
	}
	disabledTargets := make(map[string]map[string]struct{}, len(disabledServices))
	for name, ids := range disabledServices {
		set := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			set[id] = struct{}{}
		}
		disabledTargets[name] = set
	}

	activeServiceTypes, err := s.getActiveUserServiceTypes()
	if err != nil {
		return nil, err
	}

	checks, err := s.GetChecks()
	if err != nil {
		return nil, err
	}
	mySQLChecks, postgreSQLChecks, mongoDBChecks := groupChecksByDB(s.l, checks)

	var plan []plannedCheck
	var insights []*models.Insight
	for _, t := range []struct {
		serviceType models.ServiceType
		checks      map[string]check.Check
	}{
		{models.MySQLServiceType, mySQLChecks},
		{models.PostgreSQLServiceType, postgreSQLChecks},
		{models.MongoDBServiceType, mongoDBChecks},
	} {
		// plan checks only for service types that have services
		if _, ok := activeServiceTypes[t.serviceType]; !ok {
			s.l.Infof("Skipping %s advisor checks: no such services in inventory.", t.serviceType)
			continue
		}

		checks := s.filterChecks(t.checks, disabledChecks, checkNames)
		p, i, err := s.planChecksForTargetType(ctx, t.serviceType, checks, disabledTargets, serviceIDs, ri)
		if err != nil {
			return nil, err
		}
		plan = append(plan, p...)
		insights = append(insights, i...)
	}

	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.CreateInsights(ctx, tx.Querier, insights)
	})
	if err != nil {
		return nil, err
	}
	return plan, nil
}

// planChecksForTargetType pairs the checks with the services of the given type
// they apply to, and returns the pairs to execute together with the insights
// that record them: pending ones for the pairs, errors for unreachable services.
func (s *Service) planChecksForTargetType(
	ctx context.Context,
	serviceType models.ServiceType,
	checks map[string]check.Check,
	disabledTargets map[string]map[string]struct{},
	serviceIDs []string,
	ri runInfo,
) ([]plannedCheck, []*models.Insight, error) {
	type checkTargets struct {
		targets     []services.Target
		unreachable []unreachableTarget
	}
	// checks mostly share a minimum pmm-agent version, so targets are looked up once per version
	byVersion := make(map[string]checkTargets)

	var plan []plannedCheck
	var insights []*models.Insight
	for _, name := range slices.Sorted(maps.Keys(checks)) {
		c := checks[name]
		minVersion := s.minPMMAgentVersion(c)
		var key string
		if minVersion != nil {
			key = minVersion.String()
		}
		ct, ok := byVersion[key]
		if !ok {
			targets, unreachable, err := s.findTargets(ctx, serviceType, minVersion, serviceIDs)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to find %s services: %w", serviceType, err)
			}
			ct = checkTargets{targets: targets, unreachable: unreachable}
			byVersion[key] = ct
		}

		for _, target := range ct.targets {
			if _, ok := disabledTargets[c.Name][target.ServiceID]; ok {
				s.l.Debugf("Check %s is disabled for service %s, skipping it.", c.Name, target.ServiceID)
				continue
			}
			insight := newInsightRecord(c, target, models.CheckResultPending, check.Result{}, nil, ri)
			plan = append(plan, plannedCheck{check: c, target: target, insight: insight})
			insights = append(insights, insight)
		}

		checkedAt := models.Now()
		for _, u := range ct.unreachable {
			if _, ok := disabledTargets[c.Name][u.target.ServiceID]; ok {
				continue
			}
			insights = append(insights, newInsightRecord(c, u.target, models.CheckResultError, check.Result{Description: u.err.Error()}, &checkedAt, ri))
		}
	}

	return plan, insights, nil
}

// executePlan executes the planned checks one at a time and completes each
// insight as soon as its check finishes. It stops when ctx is cancelled; the
// insights of the checks it did not finish stay pending.
func (s *Service) executePlan(ctx context.Context, plan []plannedCheck, ri runInfo) []services.CheckResult {
	var res []services.CheckResult
	for _, p := range plan {
		if ctx.Err() != nil {
			break
		}

		c, target := p.check, p.target
		s.l.Debugf("Executing check %s on service %s.", c.Name, target.ServiceID)
		results, err := s.executeCheck(ctx, target, c, nil)
		if err != nil && ctx.Err() != nil {
			// the run is being stopped, so the check did not run rather than fail
			break
		}
		if errors.Is(err, errMongoDBArbiter) {
			// the check can't run on an arbiter, so it leaves no insight
			s.l.Debugf("Skipped check %s of technology %s on target %s: %+v", c.Name, c.Technology, target.AgentID, err)
			s.mChecksExecuted.WithLabelValues(string(target.ServiceType), c.Category, c.Name, "skipped", checkSource(c.UserDefined)).Inc()
			err = models.DeleteInsight(context.WithoutCancel(ctx), s.db.Querier, p.insight.ID)
			if err != nil {
				s.l.Warnf("Failed to delete the insight of check %s on service %s: %+v", c.Name, target.ServiceID, err)
			}
			continue
		}

		// stamp each (check, target) outcome with its actual completion time
		checkedAt := models.Now()
		var outcomes []*models.Insight
		switch {
		case err != nil:
			s.l.Warnf("Failed to execute check %s of technology %s on target %s: %+v", c.Name, c.Technology, target.AgentID, err)
			s.mChecksExecuted.WithLabelValues(string(target.ServiceType), c.Category, c.Name, "error", checkSource(c.UserDefined)).Inc()
			outcomes = append(outcomes, newInsightRecord(c, target, models.CheckResultError, check.Result{Description: err.Error()}, &checkedAt, ri))
		case len(results) == 0:
			s.mChecksExecuted.WithLabelValues(string(target.ServiceType), c.Category, c.Name, "ok", checkSource(c.UserDefined)).Inc()
			outcomes = append(outcomes, newInsightRecord(c, target, models.CheckResultOK, check.Result{}, &checkedAt, ri))
		default:
			s.mChecksExecuted.WithLabelValues(string(target.ServiceType), c.Category, c.Name, "ok", checkSource(c.UserDefined)).Inc()
			res = append(res, results...)
			for _, finding := range results {
				outcomes = append(outcomes, newInsightRecord(c, target, models.CheckResultFailed, finding.Result, &checkedAt, ri))
			}
		}

		// a finished check is saved even if the run is being stopped
		saveCtx := context.WithoutCancel(ctx)
		err = s.db.InTransactionContext(saveCtx, nil, func(tx *reform.TX) error {
			return models.CompleteInsight(saveCtx, tx.Querier, p.insight.ID, outcomes)
		})
		if err != nil {
			s.l.Warnf("Failed to save the outcome of check %s on service %s: %+v", c.Name, target.ServiceID, err)
		}
	}

	return res
}

// newInsightRecord builds a history record for a single (check, target) outcome,
// or a pending one for a planned check.
func newInsightRecord(
	c check.Check,
	target services.Target,
	status models.CheckResultStatus,
	result check.Result,
	checkedAt *time.Time,
	ri runInfo,
) *models.Insight {
	r := &models.Insight{
		CheckName:      c.Name,
		Category:       c.Category,
		ServiceID:      target.ServiceID,
		ServiceName:    target.ServiceName,
		ServiceType:    target.ServiceType,
		NodeID:         target.NodeID,
		NodeName:       target.NodeName,
		Environment:    target.Environment,
		Cluster:        target.Cluster,
		ReplicationSet: target.ReplicationSet,
		Region:         target.Region,
		AZ:             target.AZ,
		Status:         status,
		Summary:        result.Summary,
		Description:    c.Description,
		Outcome:        result.Description,
		ReadMoreURL:    result.ReadMoreURL,
		CheckedAt:      checkedAt,
		RunID:          ri.runID,
		TriggeredBy:    ri.triggeredBy,
	}
	// OK and error outcomes carry no finding; fall back to the check's own summary
	if r.Summary == "" {
		r.Summary = c.Summary
	}
	switch status {
	case models.CheckResultOK:
		r.Severity = new(models.Severity(common.Info))
		r.Outcome = "Check passed"
	case models.CheckResultError:
		// the check could not be executed, which is a diagnostic concern, not a database issue
		r.Severity = new(models.Severity(common.Info))
	case models.CheckResultFailed:
		r.Severity = new(models.Severity(result.Severity))
	case models.CheckResultPending, models.CheckResultNotRun:
		// no outcome, so no severity
	}
	// the target's node/service/agent labels take precedence over any the check script reported
	labels := make(map[string]string, len(result.Labels)+len(target.Labels))
	maps.Copy(labels, result.Labels)
	maps.Copy(labels, target.Labels)
	if len(labels) != 0 {
		_ = r.SetLabels(labels)
	}
	return r
}

// finishRun closes a run with the given status and stores the totals derived
// from the insights it recorded; the checks it did not execute are marked not run.
// A failure is retried until ctx is cancelled; a run left open is closed by the
// next start of Run, or by nextRun once it is abandoned.
func (s *Service) finishRun(ctx context.Context, runID string, status models.AdvisorRunStatus) {
	// The run is over either way, so record it even when the service context is
	// already cancelled by a shutdown.
	saveCtx := context.WithoutCancel(ctx)
	finishedAt := models.Now()

	delay := completeRunRetryDelay
	for attempt := 1; ; attempt++ {
		err := s.completeRun(saveCtx, runID, status, finishedAt)
		if err == nil {
			return
		}
		if attempt == completeRunAttempts || ctx.Err() != nil {
			s.l.Errorf("Failed to record the completion of Advisor run %s: %+v", runID, err)
			return
		}

		s.l.Warnf("Failed to record the completion of Advisor run %s, retrying in %s: %+v", runID, delay, err)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// completeRun marks the checks the run did not execute as not run, derives its
// totals from its insights and closes it with the given status.
func (s *Service) completeRun(ctx context.Context, runID string, status models.AdvisorRunStatus, finishedAt time.Time) error {
	return s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := models.MarkPendingInsightsNotRun(ctx, tx.Querier, runID, notRunOutcome)
		if err != nil {
			return err
		}
		counts, err := models.ComputeAdvisorRunCounts(ctx, tx.Querier, runID)
		if err != nil {
			return err
		}
		return models.FinishAdvisorRun(ctx, tx.Querier, runID, status, finishedAt, counts)
	})
}

// finalizeInterruptedRuns closes out runs left running by a restart as
// interrupted. Their insights are already persisted, so the last one recorded
// stands in for the completion time; a run that produced none is closed at its
// start. Queued runs are left for runChecksLoop to start.
func (s *Service) finalizeInterruptedRuns(ctx context.Context) {
	runs, err := models.FindRunningAdvisorRuns(ctx, s.db.Querier)
	if err != nil {
		s.l.Warnf("Failed to look for interrupted Advisor runs: %+v", err)
		return
	}

	for _, run := range runs {
		finishedAt, err := s.lastRunActivity(ctx, run)
		if err != nil {
			s.l.Warnf("Failed to read the last insight of interrupted Advisor run %s: %+v", run.ID, err)
			continue
		}

		err = s.completeRun(ctx, run.ID, models.AdvisorRunStatusInterrupted, finishedAt)
		if err != nil {
			s.l.Warnf("Failed to close out interrupted Advisor run %s: %+v", run.ID, err)
			continue
		}
		s.l.Infof("Closed out Advisor run %s, which was interrupted by a restart.", run.ID)
	}
}

// closeAbandonedRun closes the running run as interrupted, at its last insight,
// once it has recorded none for abandonedRunTimeout. It reports whether it did.
func (s *Service) closeAbandonedRun(ctx context.Context, run *models.AdvisorRun) bool {
	lastActive, err := s.lastRunActivity(ctx, run)
	if err != nil {
		s.l.Warnf("Failed to read the last insight of Advisor run %s: %+v", run.ID, err)
		return false
	}
	if models.Now().Sub(lastActive) < abandonedRunTimeout {
		return false
	}

	err = s.completeRun(ctx, run.ID, models.AdvisorRunStatusInterrupted, lastActive)
	if err != nil {
		s.l.Warnf("Failed to close out abandoned Advisor run %s: %+v", run.ID, err)
		return false
	}
	s.l.Warnf("Closed out Advisor run %s as interrupted: it recorded nothing since %s.", run.ID, lastActive.Format(time.RFC3339))
	return true
}

// lastRunActivity returns when the run recorded its last insight, or its start if it recorded none.
func (s *Service) lastRunActivity(ctx context.Context, run *models.AdvisorRun) (time.Time, error) {
	last, ok, err := models.LastInsightTimeForRun(ctx, s.db.Querier, run.ID)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return run.StartedAt, nil
	}
	return last, nil
}

// executeCheck runs a single check against a single target. When scriptOutput is
// non-nil, the script's print() output is collected into it.
func (s *Service) executeCheck(ctx context.Context, target services.Target, c check.Check, scriptOutput *bytes.Buffer) ([]services.CheckResult, error) {
	ctx, cancel := context.WithTimeout(ctx, checkExecutionTimeout)
	defer cancel()

	defer func(t time.Time) {
		s.mChecksExecutionTime.WithLabelValues(string(target.ServiceType), c.Category, c.Name, checkSource(c.UserDefined)).Observe(time.Since(t).Seconds())
	}(time.Now())

	if c.Version < check.MinSupportedVersion || c.Version > check.MaxSupportedVersion {
		return nil, fmt.Errorf("check %s has unsupported version %d", c.Name, c.Version)
	}

	queries := c.Queries

	eg, gCtx := errgroup.WithContext(ctx)
	resData := make([]any, len(queries))

	for i, query := range queries {
		switch query.Type {
		case check.MySQLShow:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMySQLShowQuery(gCtx, query, target)
				return err
			})
		case check.MySQLSelect:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMySQLSelectQuery(gCtx, query, target)
				return err
			})
		case check.PostgreSQLShow:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executePostgreSQLShowQuery(gCtx, target)
				return err
			})
		case check.PostgreSQLSelect:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executePostgreSQLSelectQuery(gCtx, query, target)
				return err
			})
		case check.MongoDBGetParameter:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMongoDBGetParameterQuery(gCtx, target)
				return err
			})
		case check.MongoDBBuildInfo:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMongoDBBuildInfoQuery(gCtx, target)
				return err
			})
		case check.MongoDBGetCmdLineOpts:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMongoDBGetCmdLineOptsQuery(gCtx, target)
				return err
			})
		case check.MongoDBReplSetGetStatus:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMongoDBReplSetGetStatusQuery(gCtx, target)
				return err
			})
		case check.MongoDBGetDiagnosticData:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMongoDBGetDiagnosticQuery(gCtx, target)
				return err
			})
		case check.MetricsInstant:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMetricsInstantQuery(gCtx, query, target)
				return err
			})
		case check.MetricsRange:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeMetricsRangeQuery(gCtx, query, target)
				return err
			})
		case check.ClickHouseSelect:
			eg.Go(func() error {
				var err error
				resData[i], err = s.executeClickhouseSelectQuery(gCtx, query, target)
				return err
			})

		default:
			return nil, errors.New("unknown check type")
		}
	}

	err := eg.Wait()
	if err != nil {
		return nil, fmt.Errorf("check query failed: %w", err)
	}

	res, err := s.processResults(ctx, c, target, resData, scriptOutput)
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (s *Service) executeMySQLShowQuery(ctx context.Context, query check.Query, target services.Target) ([]byte, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMySQLQueryShowAction(ctx, r.ID, target.AgentID, target.DSN, query.Query, target.Files, target.TDP, target.TLSSkipVerify)
	if err != nil {
		return nil, fmt.Errorf("failed to start mySQL show action: %w", err)
	}
	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (s *Service) executeMySQLSelectQuery(ctx context.Context, query check.Query, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMySQLQuerySelectAction(
		ctx, r.ID, target.AgentID,
		target.DSN, query.Query, target.Files, target.TDP, target.TLSSkipVerify,
	)
	if err != nil {
		return "", fmt.Errorf("failed to start mySQL select action: %w", err)
	}
	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executePostgreSQLShowQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()
	err = s.agentsRegistry.StartPostgreSQLQueryShowAction(ctx, r.ID, target.AgentID, target.DSN)
	if err != nil {
		return "", fmt.Errorf("failed to start postgreSQL show action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(res), nil
}

func (s *Service) executePostgreSQLSelectQuery(ctx context.Context, query check.Query, target services.Target) (any, error) {
	var allDBs bool
	var err error
	if value, ok := query.Parameters[check.AllDBs]; ok {
		allDBs, err = strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("failed to parse 'all_dbs' query parameter: %w", err)
		}
	}

	if !allDBs {
		return s.executePostgreSQLSelectQueryForSingleDB(ctx, query, target)
	}

	targets, err := s.splitPGTargetByDB(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("failed to split target by db: %w", err)
	}
	res := make(map[string]string, len(targets))
	for dbName, t := range targets {
		res[dbName], err = s.executePostgreSQLSelectQueryForSingleDB(ctx, query, t)
		if err != nil {
			return nil, err
		}
	}

	return res, nil
}

func (s *Service) executePostgreSQLSelectQueryForSingleDB(ctx context.Context, query check.Query, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartPostgreSQLQuerySelectAction(ctx, r.ID, target.AgentID, target.DSN, query.Query)
	if err != nil {
		return "", fmt.Errorf("failed to start postgreSQL select action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMongoDBGetParameterQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMongoDBQueryGetParameterAction(ctx, r.ID, target.AgentID, target.DSN, target.Files, target.TDP)
	if err != nil {
		return "", fmt.Errorf("failed to start mongoDB getParameter action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMongoDBBuildInfoQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()
	err = s.agentsRegistry.StartMongoDBQueryBuildInfoAction(ctx, r.ID, target.AgentID, target.DSN, target.Files, target.TDP)
	if err != nil {
		return "", fmt.Errorf("failed to start mongoDB buildInfo action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMongoDBGetCmdLineOptsQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMongoDBQueryGetCmdLineOptsAction(ctx, r.ID, target.AgentID, target.DSN, target.Files, target.TDP)
	if err != nil {
		return "", fmt.Errorf("failed to start mongoDB getCmdLineOpts action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMongoDBReplSetGetStatusQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMongoDBQueryReplSetGetStatusAction(ctx, r.ID, target.AgentID, target.DSN, target.Files, target.TDP)
	if err != nil {
		return "", fmt.Errorf("failed to start mongoDB replSetGetStatus action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMongoDBGetDiagnosticQuery(ctx context.Context, target services.Target) (string, error) {
	r, err := models.CreateActionResult(s.db.Querier, target.AgentID)
	if err != nil {
		return "", fmt.Errorf("failed to prepare result: %w", err)
	}
	defer func() {
		err = s.db.Delete(r)
		if err != nil {
			s.l.Warnf("Failed to delete action result %s: %s.", r.ID, err)
		}
	}()

	err = s.agentsRegistry.StartMongoDBQueryGetDiagnosticDataAction(ctx, r.ID, target.AgentID, target.DSN, target.Files, target.TDP)
	if err != nil {
		return "", fmt.Errorf("failed to start mongoDB getDiagnosticData action: %w", err)
	}

	res, err := s.waitForResult(ctx, r.ID)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMetricsInstantQuery(ctx context.Context, query check.Query, target services.Target) (string, error) {
	queryData := queryPlaceholders{
		ServiceID:   target.ServiceID,
		ServiceName: target.ServiceName,
		NodeName:    target.NodeName,
	}

	q, err := fillQueryPlaceholders(query.Query, queryData)
	if err != nil {
		return "", err
	}

	var lookback time.Time // if not specified use empty time which means "current time"
	if v, ok := query.Parameters[check.Lookback]; ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return "", fmt.Errorf("failed to parse 'lookback' query parameter: %w", err)
		}

		lookback = time.Now().Add(-d)
	}

	r, warns, _, err := s.vmClient.Query(ctx, q, lookback)
	if err != nil {
		return "", fmt.Errorf("failed to execute instant VM query: %w", err)
	}

	for _, warn := range warns {
		s.l.Warn(warn)
	}

	res, err := convertVMValue(r)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeMetricsRangeQuery(ctx context.Context, query check.Query, target services.Target) (string, error) {
	queryData := queryPlaceholders{
		ServiceID:   target.ServiceID,
		ServiceName: target.ServiceName,
		NodeName:    target.NodeName,
	}

	q, err := fillQueryPlaceholders(query.Query, queryData)
	if err != nil {
		return "", err
	}

	rng := v1.Range{
		End: time.Now(), // use current time as a default for the upper bound of the range
	}

	if v, ok := query.Parameters[check.Lookback]; ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return "", fmt.Errorf("failed to parse 'lookback' query parameter: %w", err)
		}

		rng.End = time.Now().Add(-d)
	}

	rg, ok := query.Parameters[check.Range]
	if !ok {
		return "", errors.New("'range' query parameter is required for range queries")
	}

	d, err := time.ParseDuration(rg)
	if err != nil {
		return "", fmt.Errorf("failed to parse 'range' query parameter: %w", err)
	}

	rng.Start = rng.End.Add(-d)

	st, ok := query.Parameters[check.Step]
	if !ok {
		return "", errors.New("'step' query parameter is required for range queries")
	}

	rng.Step, err = time.ParseDuration(st)
	if err != nil {
		return "", fmt.Errorf("failed to parse 'step' query parameter: %w", err)
	}

	r, warns, _, err := s.vmClient.QueryRange(ctx, q, rng)
	if err != nil {
		return "", fmt.Errorf("failed to execute range VM query: %w", err)
	}

	for _, warn := range warns {
		s.l.Warn(warn)
	}

	res, err := convertVMValue(r)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(res), nil
}

func (s *Service) executeClickhouseSelectQuery(ctx context.Context, checkQuery check.Query, target services.Target) (string, error) {
	queryData := queryPlaceholders{
		ServiceName: target.ServiceName,
		ServiceID:   target.ServiceID,
	}

	query, err := fillQueryPlaceholders(checkQuery.Query, queryData)
	if err != nil {
		return "", err
	}

	query = "SELECT " + query

	rows, err := s.clickhouseDB.QueryContext(ctx, query)
	if err != nil {
		return "", fmt.Errorf("failed to execute query: %w", err)
	}

	columns, dataRows, err := sqlrows.ReadRows(rows)
	if err != nil {
		return "", err
	}

	b, err := agentv1.MarshalActionQuerySQLResult(columns, dataRows)
	if err != nil {
		return "", err
	}

	return b64.EncodeToString(b), nil
}

// convertVMValue converts VM results to format applicable to check input.
func convertVMValue(value model.Value) ([]byte, error) {
	if value.Type() == model.ValScalar {
		// MetricsQL treats scalar type the same as instant vector without labels, since subtle differences between
		// these types usually confuse users. See the corresponding Prometheus docs for details.
		// https://docs.victoriametrics.com/MetricsQL.html#metricsql-features
		return nil, errors.New("unexpected value type")
	}

	// Here we marshal VM value to json and unmarshal it back to form that we need. While it's not so effective
	// from performance standpoint it's easy and clean.
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	var data []map[string]any
	err = json.Unmarshal(b, &data)
	if err != nil {
		return nil, err
	}

	res, err := agentv1.MarshalActionQueryDocsResult(data)
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (s *Service) discoverAvailablePGDatabases(ctx context.Context, target services.Target) ([]string, error) {
	query := check.Query{Query: `datname FROM pg_database  
WHERE datallowconn = true AND datistemplate = false AND has_database_privilege(current_user, datname, 'connect')`}

	res, err := s.executePostgreSQLSelectQueryForSingleDB(ctx, query, target)
	if err != nil {
		return nil, fmt.Errorf("failed to select available databases: %w", err)
	}

	dec, err := b64.DecodeString(res)
	if err != nil {
		return nil, fmt.Errorf("failed to decode database discovery results: %w", err)
	}

	data, err := agentv1.UnmarshalActionQueryResult(dec)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal database discovery results: %w", err)
	}

	r := make([]string, len(data))
	for i, row := range data {
		datname, ok := row["datname"]
		if !ok {
			return nil, errors.New("missing expected 'datname' filed in query response")
		}
		name, ok := datname.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected type %T instead of string", datname)
		}

		r[i] = name
	}

	return r, nil
}

func (s *Service) splitPGTargetByDB(ctx context.Context, target services.Target) (map[string]services.Target, error) {
	dbNames, err := s.discoverAvailablePGDatabases(ctx, target)
	if err != nil {
		return nil, err
	}

	dsn, err := url.Parse(target.DSN)
	if err != nil {
		return nil, fmt.Errorf("failed to parse postrgeSQL DSN: %w", err)
	}

	res := make(map[string]services.Target, len(dbNames))
	for _, name := range dbNames {
		nt := target.Copy()
		dsn.Path = name
		nt.DSN = dsn.String()
		res[name] = nt
	}

	return res, nil
}

func fillQueryPlaceholders(query string, data queryPlaceholders) (string, error) {
	tm, err := template.New("query").Parse(query)
	if err != nil {
		return "", fmt.Errorf("failed to parse query: %w", err)
	}

	var b strings.Builder
	err = tm.Execute(&b, data)
	if err != nil {
		return "", fmt.Errorf("failed to fill query placeholders: %w", err)
	}

	return b.String(), nil
}

// StarlarkScriptData represents the data we need to pass to the binary to run starlark scripts.
type StarlarkScriptData struct {
	Version        uint32 `json:"version"`
	Name           string `json:"name"`
	Script         string `json:"script"`
	QueriesResults []any  `json:"queries_results"`
	// CapturePrintOutput makes the script's print() calls emit plain lines on
	// a dedicated pipe (fd 3) so the caller can collect them without mixing
	// them into the stderr error channel (used by check test runs).
	CapturePrintOutput bool `json:"capture_print_output"`
}

// processResults runs the check script in the pmm-managed-starlark sandbox and converts its
// findings. When scriptOutput is non-nil, the script's print() output is collected into it,
// on failures too.
func (s *Service) processResults(ctx context.Context, aCheck check.Check, target services.Target, queryResults []any, scriptOutput *bytes.Buffer) ([]services.CheckResult, error) { //nolint:lll
	l := s.l.WithFields(logrus.Fields{
		"name":       aCheck.Name,
		"service_id": target.ServiceID,
	})

	input := &StarlarkScriptData{
		Version:            aCheck.Version,
		Name:               aCheck.Name,
		Script:             aCheck.Script,
		QueriesResults:     queryResults,
		CapturePrintOutput: scriptOutput != nil,
	}

	cmdCtx, cancel := context.WithTimeout(ctx, scriptExecutionTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "pmm-managed-starlark")
	pdeathsig.Set(cmd, syscall.SIGKILL)

	var stdin, stdout, stderr bytes.Buffer
	cmd.Stdin = &stdin
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// print() output arrives on its own pipe (fd 3 in the child), keeping
	// stderr a pure error channel
	var printR, printW *os.File
	if scriptOutput != nil {
		var err error
		printR, printW, err = os.Pipe()
		if err != nil {
			return nil, fmt.Errorf("failed to create print output pipe: %w", err)
		}
		defer printR.Close() //nolint:errcheck
		cmd.ExtraFiles = []*os.File{printW}
	}

	encoder := json.NewEncoder(&stdin)
	err := encoder.Encode(input)
	if err != nil {
		return nil, fmt.Errorf("error encoding data to STDIN: %w", err)
	}

	err = cmd.Start()
	if err != nil {
		return nil, fmt.Errorf("failed to start check script: %w", err)
	}

	printDone := make(chan struct{})
	if printW != nil {
		// the child holds its own copy now; closing ours lets the reader see EOF on child exit
		_ = printW.Close()
		go func() {
			defer close(printDone)
			_, _ = io.Copy(scriptOutput, printR)
		}()
	} else {
		close(printDone)
	}

	err = cmd.Wait()
	<-printDone
	if err != nil {
		scriptErr := strings.TrimSpace(stderr.String())
		l.Errorf("Check script failed (%s): %s", err, scriptErr)
		switch {
		case scriptErr != "":
			// the subprocess reported the real cause (script bug, malformed query result, etc.) on stderr
			return nil, errors.New(scriptErr)
		case cmdCtx.Err() != nil:
			return nil, fmt.Errorf("check script execution timed out after %s", scriptExecutionTimeout)
		default:
			return nil, fmt.Errorf("check script execution failed: %w", err)
		}
	}

	procOut := stdout.Bytes()

	var results []check.Result
	decoder := json.NewDecoder(bytes.NewReader(procOut))
	err = decoder.Decode(&results)
	if err != nil {
		return nil, fmt.Errorf("error processing json output: %w", err)
	}
	l.Infof("Check script returned %d results.", len(results))
	l.Debugf("Results: %+v.", results)

	checkResults := make([]services.CheckResult, len(results))
	for i, result := range results {
		err = validateAdvisorSeverity(result.Severity)
		if err != nil {
			return nil, fmt.Errorf("check result %d: %w", i+1, err)
		}
		checkResults[i] = services.CheckResult{
			CheckName:   aCheck.Name,
			Category:    aCheck.Category,
			UserDefined: aCheck.UserDefined,
			Target:      target,
			Result:      result,
		}
	}
	return checkResults, nil
}

// validateAdvisorSeverity rejects result severities outside the set advisors use.
// The retired levels (emergency, alert, notice, debug) fail the check run with a
// clear message instead of being coerced silently, so check authors notice and
// migrate their scripts.
func validateAdvisorSeverity(s common.Severity) error {
	switch s {
	case common.Critical, common.Error, common.Warning, common.Info:
		return nil
	default:
		return fmt.Errorf("result severity '%s' is not supported by advisors; use one of: critical, error, warning, info", s)
	}
}

// unreachableTarget is a service a check cannot run against, and why.
type unreachableTarget struct {
	target services.Target
	err    error
}

// findTargets returns the services of the given type, all or those with the
// given IDs, that a check can run against, and the ones it cannot reach. A
// service whose pmm-agents are all older than minPMMAgentVersion is in neither
// list: the check does not apply to it.
func (s *Service) findTargets(
	ctx context.Context,
	serviceType models.ServiceType,
	minPMMAgentVersion *version.Parsed,
	serviceIDs []string,
) ([]services.Target, []unreachableTarget, error) {
	monitoredServices, err := models.FindServices(s.db.WithContext(ctx), models.ServiceFilters{ServiceType: &serviceType})
	if err != nil {
		return nil, nil, err
	}

	wanted := make(map[string]struct{}, len(serviceIDs))
	for _, id := range serviceIDs {
		wanted[id] = struct{}{}
	}

	var targets []services.Target
	var unreachable []unreachableTarget
	for _, service := range monitoredServices {
		if len(wanted) != 0 {
			_, ok := wanted[service.ServiceID]
			if !ok {
				continue
			}
		}

		// skip PMM Server's internal PostgreSQL database, but allow other services on the PMM Server node
		if service.ServiceName == models.PMMServerPostgreSQLServiceName {
			s.l.Debugf("Skip PMM Server's internal PostgreSQL service, name: %s, type: %s.", service.ServiceName, service.ServiceType)
			continue
		}

		target, applies, err := s.resolveTarget(ctx, service, minPMMAgentVersion)
		switch {
		case err != nil:
			s.l.Warnf("Advisor checks cannot reach service %s: %s.", service.ServiceID, err)
			unreachable = append(unreachable, unreachableTarget{target: target, err: err})
		case applies:
			targets = append(targets, target)
		}
	}

	return targets, unreachable, nil
}

// resolveTarget finds how a check reaches the service through a pmm-agent of at
// least minPMMAgentVersion. It returns false when the service's pmm-agents are
// all older; on error, the target still identifies the service as far as known.
func (s *Service) resolveTarget(
	ctx context.Context,
	service *models.Service,
	minPMMAgentVersion *version.Parsed,
) (services.Target, bool, error) {
	target := services.Target{
		ServiceID:      service.ServiceID,
		ServiceName:    service.ServiceName,
		ServiceType:    service.ServiceType,
		NodeID:         service.NodeID,
		Environment:    service.Environment,
		Cluster:        service.Cluster,
		ReplicationSet: service.ReplicationSet,
	}
	var applies bool
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		node, err := models.FindNodeByID(tx.Querier, service.NodeID)
		if err != nil {
			return err
		}
		target.NodeName = node.NodeName
		target.Region = pointer.GetString(node.Region)
		target.AZ = node.AZ
		target.Labels, err = models.MergeLabels(node, service, nil)
		if err != nil {
			return err
		}

		pmmAgents, err := models.FindPMMAgentsForService(tx.Querier, service.ServiceID)
		if err != nil {
			return err
		}
		if len(pmmAgents) == 0 {
			return errors.New("no pmm-agent is available for this service")
		}

		compatible := models.FindPMMAgentsForVersion(s.l, pmmAgents, minPMMAgentVersion)
		if len(compatible) == 0 {
			versionKnown := slices.ContainsFunc(pmmAgents, func(a *models.Agent) bool {
				return pointer.GetString(a.Version) != ""
			})
			if !versionKnown {
				return errors.New("the pmm-agent of this service has not reported its version; it may have never connected")
			}
			s.l.Infof("Service %s has no pmm-agent of version %s or newer, skipping checks that need one.",
				service.ServiceID, minPMMAgentVersion)
			return nil
		}
		pmmAgent := compatible[0]

		DSN, agent, err := models.FindDSNByServiceIDandPMMAgentID(tx.Querier, service.ServiceID, pmmAgent.AgentID, "")
		if err != nil {
			return err
		}

		target.Labels, err = models.MergeLabels(node, service, agent)
		if err != nil {
			return err
		}

		target.AgentID = pmmAgent.AgentID
		target.DSN = DSN
		target.Files = agent.Files()
		target.TDP = agent.TemplateDelimiters(service)
		target.TLSSkipVerify = agent.TLSSkipVerify
		applies = true
		return nil
	})
	return target, applies, err
}

// UpdateAdvisorsList loads built-in checks (plus an optional user-defined file),
// groups them into advisors, and stores versions supported by this pmm-managed version.
func (s *Service) UpdateAdvisorsList(ctx context.Context) {
	defer s.refreshChecksInMemoryMetric()

	rows, err := models.FindAdvisorChecks(s.db.WithContext(ctx))
	if err != nil {
		s.l.Errorf("Failed to load advisor checks: %s.", err)
		return // keep previously loaded advisors
	}

	// Skip rows that fail to decode or validate with a warning so a single
	// bad row cannot break the whole load.
	checks := make([]check.Check, 0, len(rows))
	for _, row := range rows {
		c, err := modelToCheck(row)
		if err != nil {
			s.l.Warnf("Failed to decode advisor check %s: %s.", row.Name, err)
			continue
		}

		err = c.Validate()
		if err != nil {
			s.l.Warnf("Advisor check %s is invalid and is ignored: %s.", row.Name, err)
			continue
		}

		checks = append(checks, c)
	}

	s.updateChecks(s.filterSupportedChecks(checks))
}

// reconcileBuiltinChecks synchronizes Percona-shipped checks from disk into the
// advisor_checks table: content columns are inserted or refreshed (including
// the placeholder rows created by migration 127 from legacy settings), rows of
// checks removed from the package are pruned, and user-set overrides (disabled
// state, per-service disables) are preserved. It runs once at startup;
// picking up changed check files requires a restart.
func (s *Service) reconcileBuiltinChecks(ctx context.Context) error {
	checks, err := s.loadBuiltinChecks(ctx)
	if err != nil {
		return fmt.Errorf("failed to load built-in checks: %w", err)
	}

	return s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// Collisions with user-authored rows are impossible: user check names
		// must carry check.UserCheckNamePrefix and Percona checks must not
		// (the latter is enforced by pi-validator).
		names := make([]string, 0, len(checks))
		for _, c := range checks {
			m, err := checkToModel(c)
			if err != nil {
				return err
			}

			err = models.UpsertAdvisorCheckContent(ctx, tx.Querier, m)
			if err != nil {
				return err
			}
			names = append(names, c.Name)
		}

		return models.RemoveAdvisorChecksNotIn(ctx, tx.Querier, names)
	})
}

// loadBuiltinChecks loads builtin checks from the checks directory.
func (s *Service) loadBuiltinChecks(_ context.Context) ([]check.Check, error) {
	s.l.Infof("Loading checks from dir=%s", builtinChecksPath)

	checkFiles, err := filepath.Glob(filepath.Join(builtinChecksPath, "*.yml"))
	if err != nil {
		return nil, fmt.Errorf("failed to find check files: %w", err)
	}

	return s.loadChecksFromFiles(checkFiles)
}

// loadChecksFromFiles loads Advisor checks from a list of given files.
func (s *Service) loadChecksFromFiles(files []string) ([]check.Check, error) {
	res := make([]check.Check, 0, len(files))
	for _, file := range files {
		s.l.Debugf("Loading check file=%s", file)

		b, err := os.ReadFile(file) //nolint:gosec
		if err != nil {
			return nil, fmt.Errorf("failed to read checks file %s: %w", file, err)
		}
		checks, err := check.ParseChecks(bytes.NewReader(b), &check.ParseParams{
			DisallowUnknownFields: true,
			DisallowInvalidChecks: true,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to parse checks from file %s: %w", file, err)
		}

		if len(checks) != 1 {
			return nil, fmt.Errorf("expected exactly one check in %s", file)
		}
		c := checks[0]

		_, fileName := filepath.Split(file)
		if c.Name != strings.TrimSuffix(fileName, ".yml") {
			return nil, fmt.Errorf("check name does not match file name %s", file)
		}

		res = append(res, c)
	}

	return res, nil
}

// filterSupportedChecks returns supported advisor checks and prints warning log messages about unsupported.
func (s *Service) filterSupportedChecks(checks []check.Check) []check.Check {
	res := make([]check.Check, 0, len(checks))

LOOP:
	for _, c := range checks {
		if c.Version > check.MaxSupportedVersion {
			s.l.Warnf("Unsupported checks version: %d, max supported version: %d.", c.Version, check.MaxSupportedVersion)
			continue LOOP
		}

		for _, query := range c.Queries {
			if ok := isQueryTypeSupported(query.Type); !ok {
				s.l.Warnf("Unsupported query type: %s.", query.Type)
				continue LOOP
			}
		}

		res = append(res, c)
	}

	return res
}

func isQueryTypeSupported(typ check.Type) bool {
	switch typ {
	case check.MySQLShow:
	case check.MySQLSelect:
	case check.PostgreSQLShow:
	case check.PostgreSQLSelect:
	case check.MongoDBGetParameter:
	case check.MongoDBBuildInfo:
	case check.MongoDBGetCmdLineOpts:
	case check.MongoDBReplSetGetStatus:
	case check.MongoDBGetDiagnosticData:
	case check.MetricsRange:
	case check.MetricsInstant:
	case check.ClickHouseSelect:
	default:
		return false
	}

	return true
}

// updateChecks replaces the loaded checks under mutex.
func (s *Service) updateChecks(checks []check.Check) {
	s.am.Lock()
	defer s.am.Unlock()

	s.checks = make(map[string]check.Check, len(checks))
	for _, c := range checks {
		s.checks[c.Name] = c
	}
}

// Describe implements prom.Collector.
func (s *Service) Describe(ch chan<- *prom.Desc) {
	s.mChecksExecuted.Describe(ch)
	s.mChecksAvailable.Describe(ch)
	s.mChecksExecutionTime.Describe(ch)
	s.mNotifications.Describe(ch)

	s.resultsRegistry.Describe(ch)
}

// Collect implements prom.Collector.
func (s *Service) Collect(ch chan<- prom.Metric) {
	s.mChecksExecuted.Collect(ch)
	s.mChecksAvailable.Collect(ch)
	s.mChecksExecutionTime.Collect(ch)
	s.mNotifications.Collect(ch)

	s.resultsRegistry.Collect(ch)
}

func (s *Service) refreshChecksInMemoryMetric() {
	checks, err := s.GetChecks()
	if err != nil {
		s.l.Warnf("failed to get checks: %+v", err)
		return
	}
	s.mChecksAvailable.Reset()
	mySQLChecks, postgreSQLChecks, mongoDBChecks := groupChecksByDB(s.l, checks)
	s.incChecksInMemoryMetric(models.MySQLServiceType, mySQLChecks)
	s.incChecksInMemoryMetric(models.PostgreSQLServiceType, postgreSQLChecks)
	s.incChecksInMemoryMetric(models.MongoDBServiceType, mongoDBChecks)
}

func (s *Service) incChecksInMemoryMetric(serviceType models.ServiceType, checks map[string]check.Check) {
	for _, c := range checks {
		s.mChecksAvailable.WithLabelValues(string(serviceType), c.Category, c.Name, checkSource(c.UserDefined)).Inc()
	}
}

// checkSource returns the source label value of the advisor metrics for a check.
func checkSource(userDefined bool) string {
	if userDefined {
		return string(models.UserCheckSource)
	}
	return string(models.BuiltinCheckSource)
}

// groupChecksByDB splits provided checks by database and returns three slices: for MySQL, for PostgreSQL and for MongoDB.
func groupChecksByDB(l *logrus.Entry, checks map[string]check.Check) (mySQLChecks, postgreSQLChecks, mongoDBChecks map[string]check.Check) { //nolint:nonamedreturns
	mySQLChecks = make(map[string]check.Check)
	postgreSQLChecks = make(map[string]check.Check)
	mongoDBChecks = make(map[string]check.Check)
	for _, c := range checks {
		switch c.Technology {
		case check.MySQL:
			mySQLChecks[c.Name] = c
		case check.PostgreSQL:
			postgreSQLChecks[c.Name] = c
		case check.MongoDB:
			mongoDBChecks[c.Name] = c
		default:
			l.Warnf("Unknown check technology %s, will be skipped.", c.Technology)
		}
	}

	return mySQLChecks, postgreSQLChecks, mongoDBChecks
}

// check interfaces.
var (
	_ prom.Collector = (*Service)(nil)
)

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
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

const (
	// How often the clock looks for scheduled backups to start.
	backupClockInterval = 30 * time.Second
	// How many scheduled backups the clock starts at once, over all clusters.
	backupStartsPerPass = 5
	// How long the clock starts scheduled backups, or deletes old ones, in one pass.
	backupClockStartsFor = time.Minute
	// How long after an operation that failed before its backup began the clock tries again.
	backupRetryAfter = 30 * time.Minute
	// How long PMM keeps what became of a due time.
	backupRunsKept = 90 * 24 * time.Hour
)

// Reasons why a scheduled backup did not start.
const (
	backupRunScheduleHeld    = "schedule_held"
	backupRunNotReady        = "not_ready"
	backupRunUnavailable     = "unavailable"
	backupRunOutOfTime       = "out_of_time"
	backupRunPbmNotRead      = "pbm_not_read"
	backupRunError           = "error"
	backupRunAttemptFailed   = "attempt_failed"
	backupRunScheduleOff     = "schedule_off"
	backupRunScheduleChanged = "schedule_changed"
	backupRunNotTried        = "not_tried"
)

// backupAttemptFailedText says why a scheduled backup is tried again.
const backupAttemptFailedText = "its operation failed before the backup began"

// errBackupRunEnded says that a scheduled backup is not to start any more.
var errBackupRunEnded = errors.New("the scheduled backup is not to start any more")

// errPbmNotRead says that PMM has not seen PBM idle since a failed operation that it is to end reached PBM.
var errPbmNotRead = errors.New("PMM has not seen PBM idle since")

// sharedPathError refuses a backup whose storage path overlaps another cluster's, which its text names and a viewer may not
// be meant to see.
type sharedPathError struct{ error }

// GRPCStatus keeps the refusal's own code and text for a person who starts the backup.
func (e *sharedPathError) GRPCStatus() *status.Status { return status.Convert(e.error) }

// errPassOver says that the pass ended while a backup was being started.
var errPassOver = errors.New("PMM ran out of time for this pass")

// backupClock starts the backups of the backup policies when they are due.
type backupClock struct {
	svc *Service
	l   *logrus.Entry
	now func() time.Time
	// leads reports whether this PMM is still the one that starts backups.
	leads func() bool
	// startsFor is how long the clock starts scheduled backups, or deletes old ones, in one pass.
	startsFor time.Duration
	// tried holds when a backup of a cluster was tried last and did not start, by cluster id.
	tried map[string]time.Time
	// cleaned holds when a cluster was looked at last for backups to delete, by cluster id.
	cleaned map[string]time.Time
	// unreadable holds the schedules that cannot be read and were logged, by rule id.
	unreadable map[string]string
	// notCleaned holds the last error of the clean-up that was logged, by cluster id.
	notCleaned map[string]string
	// stopsLogged holds since when the clean-up of a cluster is refused that was logged, by cluster id.
	stopsLogged map[string]time.Time
}

// RunBackupClock starts scheduled backups until the context is cancelled, or returns at once when WithOperationRunner
// left the driver off.
func (s *Service) RunBackupClock(ctx context.Context) {
	if s.operationRunner == nil {
		return
	}
	clock := newBackupClock(s)
	ticker := time.NewTicker(backupClockInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if clock.leads() {
				clock.pass(ctx)
			}
		}
	}
}

func newBackupClock(s *Service) *backupClock {
	return &backupClock{
		svc: s, l: s.l.WithField("component", "om-backup-clock"), now: models.Now,
		tried: map[string]time.Time{}, cleaned: map[string]time.Time{}, unreadable: map[string]string{}, notCleaned: map[string]string{},
		stopsLogged: map[string]time.Time{},
		startsFor:   backupClockStartsFor,
		leads:       func() bool { return s.ha == nil || s.ha.IsLeader() },
	}
}

// pass does the clock's work once, and leaves what fails to the next time.
func (c *backupClock) pass(ctx context.Context) {
	for _, step := range []struct {
		name string
		do   func(context.Context) error
	}{
		{"update the backup schedules", c.sync},
		{"end the scheduled backups that can no longer start", c.settle},
		{"find the scheduled backups to try again", c.reopen},
		{"find the backups that are due", c.writeDue},
		{"start the scheduled backups", c.start},
		{"delete the backups that no rule keeps", c.cleanUp},
		{"delete old scheduled backups", c.prune},
	} {
		err := step.do(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.l.WithError(err).Warnf("failed to %s", step.name)
		}
	}
}

// sync covers the changes that no writer of a setting or policy sees, such as a cluster that joined a project.
func (c *backupClock) sync(ctx context.Context) error {
	return c.svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return syncBackupSchedules(tx.Querier, c.svc.settingsRegistry, c.now)
	})
}

// settle ends the waiting runs whose start limit passed and the ones whose rule no longer applies or got other due times, and
// gives back the ones whose failed operation a person resumed or abandoned.
func (c *backupClock) settle(ctx context.Context) error {
	q := c.svc.db.WithContext(ctx)
	waiting, err := models.ListWaitingOmBackupRuns(q)
	if err != nil || len(waiting) == 0 {
		return err
	}
	schedules, rules, err := readBackupSchedules(q)
	if err != nil {
		return err
	}
	attempts, err := lastAttempts(q, waiting)
	if err != nil {
		return err
	}
	holds, err := models.ListOmBackupHolds(q, "")
	if err != nil {
		return err
	}
	now := c.now()
	var errs []error
	for _, run := range waiting {
		schedule, rule := schedules[models.OmScheduledRule{ClusterID: run.ClusterID, RuleID: run.RuleID}], rules[run.RuleID]
		state, reason, detail := models.OmBackupRunSkipped, run.Reason, run.Detail
		switch {
		case attempts[run.ID].counts:
			state, reason, detail = models.OmBackupRunStarted, "", ""
		case holds[run.ClusterID] != nil:
			reason, detail = backupRunScheduleHeld, "a restore put the scheduled backups on hold before the backup could start"
		case schedule == nil || rule == nil:
			reason, detail = backupRunScheduleOff, "the schedule was switched off before the backup could start"
		case !run.DueAt.After(laterOf(schedule.ActiveSince, rule.ScheduleSince)):
			reason, detail = backupRunScheduleChanged, "the schedule was changed before the backup could start"
		case now.Before(run.StartBy):
			continue
		case run.Reason == "":
			state, reason, detail = models.OmBackupRunMissed, backupRunNotTried, notTriedText(1)
		}
		err = c.change(ctx, run.ID, func(run *models.OmBackupScheduleRun) { run.State, run.Reason, run.Detail = state, reason, detail })
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// backupAttempt is the operation that a waiting run was started by before.
type backupAttempt struct {
	// counts says that it is or may be the run's backup, or that a person ended it, so that no other may start.
	counts    bool
	createdAt time.Time
}

// lastAttempts returns the operations that waiting runs were started by before, by run id.
func lastAttempts(q *reform.Querier, runs []*models.OmBackupScheduleRun) (map[string]backupAttempt, error) {
	ids := make([]string, 0, len(runs))
	for _, run := range runs {
		if run.OperationID != nil {
			ids = append(ids, run.ID)
		}
	}
	out := make(map[string]backupAttempt, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query("SELECT r.id, o.created_at, NOT (o.status = $1 OR (o.status = $2 AND o.superseded_by IS NOT NULL)) "+
		"OR EXISTS (SELECT 1 FROM om_operation_steps s WHERE s.operation_id = o.id AND s.step = $3) "+
		"FROM om_backup_schedule_runs r JOIN om_operations o ON o.id = r.operation_id WHERE r.id = ANY($4)",
		models.OmOperationFailed, models.OmOperationAbandoned, backupStartStep, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("failed to read the operations of the scheduled backups: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var id string
		var attempt backupAttempt
		err = rows.Scan(&id, &attempt.createdAt, &attempt.counts)
		if err != nil {
			return nil, fmt.Errorf("failed to scan the operation of a scheduled backup: %w", err)
		}
		out[id] = attempt
	}
	return out, rows.Err()
}

// change updates a run that still waits.
func (c *backupClock) change(ctx context.Context, id string, change func(*models.OmBackupScheduleRun)) error {
	return c.svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		run, err := models.LockWaitingOmBackupRun(tx, id)
		if errors.Is(err, models.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		change(run)
		err = tx.Update(run)
		if err != nil {
			return fmt.Errorf("failed to update scheduled backup %s: %w", id, err)
		}
		return nil
	})
}

// reopen lets the runs wait again whose operation failed some time ago before it asked PBM for a backup.
func (c *backupClock) reopen(ctx context.Context) error {
	now := c.now()
	_, err := c.svc.db.WithContext(ctx).Exec("UPDATE om_backup_schedule_runs r SET state = $1, reason = $2, detail = $3, updated_at = $4 "+
		"FROM om_operations o WHERE o.id = r.operation_id AND r.state = $5 AND r.start_by > $4 AND o.status = $6 AND o.created_at <= $7 "+
		"AND NOT EXISTS (SELECT 1 FROM om_operation_steps s WHERE s.operation_id = o.id AND s.step = $8) "+
		"AND EXISTS (SELECT 1 FROM om_backup_schedules a JOIN om_backup_policy_rules u ON u.id = a.rule_id "+
		"WHERE a.cluster_id = r.cluster_id AND a.rule_id = r.rule_id AND GREATEST(a.active_since, u.schedule_since) < r.due_at)",
		models.OmBackupRunWaiting, backupRunAttemptFailed, backupAttemptFailedText, now,
		models.OmBackupRunStarted, models.OmOperationFailed, now.Add(-backupRetryAfter), backupStartStep)
	return err
}

// writeDue records what became due since the last run of each rule on each cluster.
func (c *backupClock) writeDue(ctx context.Context) error {
	q := c.svc.db.WithContext(ctx)
	schedules, rules, err := readBackupSchedules(q)
	if err != nil {
		return err
	}
	latest, err := models.LatestOmBackupDueTimes(q)
	if err != nil {
		return err
	}
	parsed := c.parse(rules)
	now := c.now()
	var errs []error
	for key, schedule := range schedules {
		rule := rules[key.RuleID]
		if parsed[key.RuleID] == nil {
			continue
		}
		since := laterOf(laterOf(schedule.ActiveSince, rule.ScheduleSince), latest[key])
		runs := dueRuns(parsed[key.RuleID], since, now, time.Duration(rule.StartLimitMinutes)*time.Minute)
		if len(runs) == 0 {
			continue
		}
		err = c.svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			return insertDueRuns(tx, schedule, runs)
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// parse reads the rules' schedules, leaving out the ones that cannot be read, which it logs once.
func (c *backupClock) parse(rules map[string]*models.OmBackupPolicyRule) map[string]*duetime.Schedule {
	parsed := make(map[string]*duetime.Schedule, len(rules))
	for id, rule := range rules {
		schedule, err := duetime.Parse(rule.Cron, rule.TimeZone)
		if err == nil {
			parsed[id] = schedule
			delete(c.unreadable, id)
			continue
		}
		if c.unreadable[id] != err.Error() {
			c.unreadable[id] = err.Error()
			c.l.WithField("rule_id", id).WithError(err).Error("failed to read the schedule of a backup rule; it takes no backups")
		}
	}
	return parsed
}

// readBackupSchedules returns the rules that apply to clusters and the rules that are not removed.
func readBackupSchedules(q *reform.Querier) (map[models.OmScheduledRule]*models.OmBackupSchedule, map[string]*models.OmBackupPolicyRule, error) {
	list, err := models.ListOmBackupSchedules(q)
	if err != nil {
		return nil, nil, err
	}
	live, err := models.ListLiveOmBackupPolicyRules(q)
	if err != nil {
		return nil, nil, err
	}
	schedules := make(map[models.OmScheduledRule]*models.OmBackupSchedule, len(list))
	rules := make(map[string]*models.OmBackupPolicyRule, len(live))
	for _, rule := range live {
		rules[rule.ID] = rule
	}
	for _, schedule := range list {
		if rules[schedule.RuleID] != nil {
			schedules[models.OmScheduledRule{ClusterID: schedule.ClusterID, RuleID: schedule.RuleID}] = schedule
		}
	}
	return schedules, rules, nil
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// dueRuns returns the runs to record for a rule that was due after since: the latest due time's, and one for all that
// passed before it.
func dueRuns(schedule *duetime.Schedule, since, now time.Time, limit time.Duration) []*models.OmBackupScheduleRun {
	var due, before time.Time
	n := 0
	next := schedule.Next(since)
	for ; !next.IsZero() && !next.After(now); next = schedule.Next(next) {
		before, due = due, next
		n++
	}
	if n == 0 {
		return nil
	}
	run := &models.OmBackupScheduleRun{DueAt: due, StartBy: startBy(due, next, limit), State: models.OmBackupRunWaiting}
	if !now.Before(run.StartBy) {
		run.State, run.Reason, run.Detail = models.OmBackupRunMissed, backupRunNotTried, notTriedText(n)
		return []*models.OmBackupScheduleRun{run}
	}
	if n == 1 {
		return []*models.OmBackupScheduleRun{run}
	}
	return []*models.OmBackupScheduleRun{{
		DueAt: before, StartBy: startBy(before, due, limit), State: models.OmBackupRunMissed, Reason: backupRunNotTried, Detail: notTriedText(n - 1),
	}, run}
}

// startBy returns until when a backup may start: its start limit, or the rule's next due time if that is sooner.
func startBy(due, next time.Time, limit time.Duration) time.Time {
	by := due.Add(limit)
	if !next.IsZero() && next.Before(by) {
		return next
	}
	return by
}

// notTriedText says that PMM did not try n backups of a rule, the run's own and the ones due before it.
func notTriedText(n int) string {
	const text = "PMM did not try to start the backup before its start limit passed"
	if n == 1 {
		return text
	}
	return fmt.Sprintf("%s; the same holds for the %d due before it", text, n-1)
}

// insertDueRuns records runs of a schedule unless it was switched off or started anew meanwhile.
func insertDueRuns(tx *reform.TX, schedule *models.OmBackupSchedule, runs []*models.OmBackupScheduleRun) error {
	// The runs' foreign key locks the cluster too, which has to come before the schedule.
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR KEY SHARE", schedule.ClusterID)
	if err != nil {
		return fmt.Errorf("failed to lock cluster %s: %w", schedule.ClusterID, err)
	}
	current, err := models.ShareOmBackupSchedule(tx, schedule.ClusterID, schedule.RuleID)
	if errors.Is(err, models.ErrNotFound) {
		return nil
	}
	if err != nil || current.ID != schedule.ID {
		return err
	}
	for _, run := range runs {
		run.ClusterID, run.RuleID = schedule.ClusterID, schedule.RuleID
		err = tx.Insert(run)
		if err != nil {
			return fmt.Errorf("failed to record a due backup of rule %s on cluster %s: %w", run.RuleID, run.ClusterID, err)
		}
	}
	return nil
}

// start tries one waiting run of each cluster, the earliest due first, until enough backups started, the step ran for long
// enough or PMM Extensions gave no answer.
func (c *backupClock) start(ctx context.Context) error {
	q := c.svc.db.WithContext(ctx)
	waiting, err := models.ListWaitingOmBackupRuns(q)
	if err != nil {
		return err
	}
	attempts, err := lastAttempts(q, waiting)
	if err != nil {
		return err
	}
	tryAgain := c.now().Add(-backupRetryAfter)
	waiting = slices.DeleteFunc(waiting, func(run *models.OmBackupScheduleRun) bool { return attempts[run.ID].createdAt.After(tryAgain) })
	if len(waiting) == 0 {
		return nil
	}
	_, rules, err := readBackupSchedules(q)
	if err != nil {
		return err
	}
	ofCluster := make(map[string][]*models.OmBackupScheduleRun)
	var clusters []string
	for _, run := range waiting {
		if ofCluster[run.ClusterID] == nil {
			clusters = append(clusters, run.ClusterID)
		}
		ofCluster[run.ClusterID] = append(ofCluster[run.ClusterID], run)
	}
	longestUntriedFirst(clusters, c.tried)
	schedules := c.parse(rules)
	limited, cancel := context.WithTimeout(ctx, c.startsFor)
	defer cancel()
	started := 0
	var errs []error
	for i, clusterID := range clusters {
		if started == backupStartsPerPass || limited.Err() != nil || !c.leads() {
			break
		}
		runs := ofCluster[clusterID]
		run := firstToStart(runs, schedules)
		_, err = c.svc.startBackup(asService(limited), clusterID, backupStart{ruleID: run.RuleID, run: run, now: c.now})
		if ctx.Err() != nil {
			break
		}
		reason, _ := backupRunRefusal(err)
		if limited.Err() != nil && (reason == backupRunUnavailable || reason == backupRunError) {
			err = fmt.Errorf("%w: %w", errPassOver, err)
		}
		c.tried[clusterID] = c.now()
		reason, detail := backupRunRefusal(err)
		switch {
		case err == nil:
			started++
		case errors.Is(err, errBackupRunEnded):
		case reason == backupRunUnavailable:
			// The others would get no answer either, each after a wait of its own.
			for _, other := range clusters[i:] {
				errs = append(errs, c.recordRefusal(ctx, ofCluster[other], err, reason, detail))
			}
			return errors.Join(errs...)
		default:
			errs = append(errs, c.recordRefusal(ctx, runs, err, reason, detail))
		}
	}
	return errors.Join(errs...)
}

// longestUntriedFirst sorts clusters by when they were tried last, and forgets the ones that are not to be tried.
func longestUntriedFirst(clusters []string, tried map[string]time.Time) {
	maps.DeleteFunc(tried, func(clusterID string, _ time.Time) bool { return !slices.Contains(clusters, clusterID) })
	slices.SortStableFunc(clusters, func(a, b string) int { return tried[a].Compare(tried[b]) })
}

// firstToStart returns which of a cluster's waiting runs goes first: the one whose rule is due less often, then the
// earlier one.
func firstToStart(runs []*models.OmBackupScheduleRun, schedules map[string]*duetime.Schedule) *models.OmBackupScheduleRun {
	interval := func(run *models.OmBackupScheduleRun) time.Duration {
		schedule := schedules[run.RuleID]
		if schedule == nil {
			return 0
		}
		return schedule.Next(run.DueAt).Sub(run.DueAt)
	}
	return slices.MinFunc(runs, func(a, b *models.OmBackupScheduleRun) int {
		return cmp.Or(cmp.Compare(interval(b), interval(a)), a.DueAt.Compare(b.DueAt), cmp.Compare(a.ID, b.ID))
	})
}

// recordRefusal stores why none of a cluster's waiting runs could start, and logs an error that is not a refusal once.
func (c *backupClock) recordRefusal(ctx context.Context, runs []*models.OmBackupScheduleRun, refusal error, reason, detail string) error {
	var errs []error
	logged := !slices.Contains([]string{backupRunUnavailable, backupRunOutOfTime, backupRunError}, reason)
	for _, run := range runs {
		if run.Reason == reason && run.Detail == detail {
			continue
		}
		if !logged {
			logged = true
			c.l.WithField("cluster_id", run.ClusterID).WithError(refusal).Warn("failed to start a scheduled backup")
		}
		errs = append(errs, c.change(ctx, run.ID, func(run *models.OmBackupScheduleRun) { run.Reason, run.Detail = reason, detail }))
	}
	return errors.Join(errs...)
}

// backupRunRefusal returns the reason and the text of a start that did not work, without the text of an internal error.
func backupRunRefusal(err error) (string, string) {
	_, shared := errors.AsType[*sharedPathError](err)
	refusal, refused := errors.AsType[*pbmRefusalError](err)
	switch {
	case shared || (refused && refusal.reason == pbmReasonLocationShared):
		return backupRunNotReady, pbmReasonTexts[pbmReasonLocationShared]
	case errors.Is(err, errPbmNotRead):
		return backupRunPbmNotRead, err.Error()
	case errors.Is(err, errPassOver):
		return backupRunOutOfTime, errPassOver.Error()
	}
	answer := status.Convert(err)
	switch answer.Code() {
	case codes.FailedPrecondition, codes.NotFound, codes.Aborted:
		return backupRunNotReady, answer.Message()
	case codes.Unavailable, codes.DeadlineExceeded:
		return backupRunUnavailable, "PMM Extensions did not answer"
	default:
		return backupRunError, "PMM failed to start the backup; its log says why"
	}
}

// claimBackupRun marks a scheduled backup as started by an operation, refusing with errBackupRunEnded one that is not
// to start any more.
func claimBackupRun(tx *reform.TX, id, operationID string, now func() time.Time) error {
	run, err := models.LockWaitingOmBackupRun(tx, id)
	if errors.Is(err, models.ErrNotFound) {
		return errBackupRunEnded
	}
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	attempts, err := lastAttempts(tx.Querier, []*models.OmBackupScheduleRun{run})
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if attempts[id].counts {
		return errBackupRunEnded
	}
	schedule, err := models.ShareOmBackupSchedule(tx, run.ClusterID, run.RuleID)
	if errors.Is(err, models.ErrNotFound) {
		return errBackupRunEnded
	}
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	rules, err := models.FindOmBackupPolicyRules(tx.Querier, []string{run.RuleID})
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	rule := rules[run.RuleID]
	if rule == nil || !run.DueAt.After(laterOf(schedule.ActiveSince, rule.ScheduleSince)) || !now().Before(run.StartBy) {
		return errBackupRunEnded
	}
	run.State, run.Reason, run.Detail, run.OperationID = models.OmBackupRunStarted, "", "", &operationID
	err = tx.Update(run)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to update scheduled backup %s: %s", id, err)
	}
	return nil
}

func (c *backupClock) prune(ctx context.Context) error {
	return models.DeleteOldOmBackupRuns(c.svc.db.WithContext(ctx), c.now().Add(-backupRunsKept))
}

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
	"fmt"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

// scheduleReasons are why a scheduled backup was skipped that nobody wanted any more.
var scheduleReasons = []string{backupRunScheduleOff, backupRunScheduleChanged, backupRunScheduleHeld}

// overdueLookBack is how far back the due times of a rule are looked for first.
const overdueLookBack = 24 * time.Hour

// scheduleHealth is how the backups of a cluster's rules turned out, by rule id.
type scheduleHealth struct {
	problems map[string]models.OmBackupRunOutcome
	overdue  map[string]bool
	// unreadable counts the rules that are on and whose schedule cannot be read.
	unreadable int32
}

// scheduleHealthOf finds the rules of a cluster's policy whose last backup is not good, that are overdue or that cannot run.
func scheduleHealthOf(q *reform.Querier, clusterID string, schedule clusterSchedule, now time.Time) (*scheduleHealth, error) {
	outcomes, err := models.LatestOmBackupOutcomes(q, clusterID, scheduleReasons)
	if err != nil {
		return nil, err
	}
	good, err := models.LatestOmBackupsWithout(q, clusterID, notGoodWarnings)
	if err != nil {
		return nil, err
	}
	notGood, err := models.LatestOmBackupRunsWith(q, clusterID, notGoodWarnings)
	if err != nil {
		return nil, err
	}
	storedSince, err := pbmSettingsAppliedAt(q, clusterID)
	if err != nil {
		return nil, err
	}
	underWay, err := models.OmBackupRunsUnderWay(q, clusterID)
	if err != nil {
		return nil, err
	}
	applying, err := models.ListOmBackupSchedulesOf(q, clusterID)
	if err != nil {
		return nil, err
	}
	health := &scheduleHealth{problems: make(map[string]models.OmBackupRunOutcome), overdue: make(map[string]bool)}
	for _, rule := range schedule.rules {
		if !rule.Enabled {
			continue
		}
		last, ended := outcomes[rule.ID]
		failed := last.OperationStatus != models.OmOperationSucceeded || notGood[rule.ID].Equal(last.DueAt)
		if ended && failed && good[rule.ID].Before(last.DueAt) {
			health.problems[rule.ID] = last
		}
		parsed, err := duetime.Parse(rule.Cron, rule.TimeZone)
		if err != nil {
			health.unreadable++
			continue
		}
		// A rule has a schedule only while it applies.
		if applying[rule.ID] == nil {
			continue
		}
		// The backups in a storage that PMM used before are no longer seen.
		since := laterOf(laterOf(applying[rule.ID].ActiveSince, rule.ScheduleSince), storedSince)
		second := secondLastDue(parsed, since, now, time.Duration(rule.StartLimitMinutes)*time.Minute, underWay[rule.ID])
		health.overdue[rule.ID] = !second.IsZero() && good[rule.ID].Before(second)
	}
	return health, nil
}

// pbmSettingsAppliedAt returns when PMM last applied a cluster's backup settings, or the zero time.
func pbmSettingsAppliedAt(q *reform.Querier, clusterID string) (time.Time, error) {
	state, err := currentAcceptedState(q, clusterID)
	if err != nil || state == nil || state.Backup.Config == nil || state.Backup.Config.AppliedAt == nil {
		return time.Time{}, err
	}
	return *state.Backup.Config.AppliedAt, nil
}

// secondLastDue returns the second latest due time since a time, or the zero time, without the latest one while its
// backup can still start or is under way.
func secondLastDue(schedule *duetime.Schedule, since, now time.Time, limit time.Duration, underWay time.Time) time.Time {
	var due []time.Time
	for back := overdueLookBack; ; back *= 2 {
		from := laterOf(since, now.Add(-back))
		due = due[:0]
		for next := schedule.Next(from); !next.IsZero() && !next.After(now); next = schedule.Next(next) {
			due = append(due, next)
		}
		if len(due) >= 3 || !from.After(since) {
			break
		}
	}
	if len(due) == 0 {
		return time.Time{}
	}
	last := due[len(due)-1]
	if now.Before(startBy(last, schedule.Next(last), limit)) || last.Equal(underWay) {
		due = due[:len(due)-1]
	}
	if len(due) <= 1 {
		return time.Time{}
	}
	return due[len(due)-2]
}

// newestProblem returns the problem of the latest due time, or nil.
func (h *scheduleHealth) newestProblem() *models.OmBackupRunOutcome {
	var newest *models.OmBackupRunOutcome
	for _, problem := range h.problems {
		if newest == nil || problem.DueAt.After(newest.DueAt) {
			newest = &problem
		}
	}
	return newest
}

// anyOverdue reports whether one of the rules is overdue.
func (h *scheduleHealth) anyOverdue() bool {
	for _, overdue := range h.overdue {
		if overdue {
			return true
		}
	}
	return false
}

// problemToProto returns the last problem of a rule for the API, or nil when it has none.
func problemToProto(problem *models.OmBackupRunOutcome, rules []*models.OmBackupPolicyRule) *omv1.ScheduledBackup {
	if problem == nil {
		return nil
	}
	i := slices.IndexFunc(rules, func(rule *models.OmBackupPolicyRule) bool { return rule.ID == problem.RuleID })
	return scheduledBackupToProto(problem.OmBackupScheduleRun, rules[i].Name, string(problem.OperationStatus))
}

// backupScheduleSummary returns how the scheduled backups of a managed cluster stand.
func backupScheduleSummary(q *reform.Querier, clusterID string, schedule clusterSchedule, now time.Time) (*omv1.BackupScheduleSummary, error) {
	if schedule.unread != nil {
		return nil, schedule.unread
	}
	health, err := scheduleHealthOf(q, clusterID, schedule, now)
	if err != nil {
		return nil, err
	}
	undeletable, err := undeletableBackups(q, clusterID)
	if err != nil {
		return nil, err
	}
	stops, err := models.ListOmBackupCleanupStops(q, clusterID)
	if err != nil {
		return nil, err
	}
	summary := &omv1.BackupScheduleSummary{
		State: schedule.state, LastProblem: problemToProto(health.newestProblem(), schedule.rules), Overdue: health.anyOverdue(),
		UndeletableBackups: undeletable, UnreadableRules: health.unreadable,
	}
	if cleanupStopLasts(stops[clusterID], now) {
		summary.CleanupStoppedSince = timestamppb.New(stops[clusterID].Since)
	}
	if schedule.hold != nil {
		summary.HeldSince, summary.HeldByOperationId = timestamppb.New(schedule.hold.Since), schedule.hold.OperationID
	}
	return summary, nil
}

// recordResumeSchedules returns what stores the choice for the cluster's scheduled backups of the person who confirms a
// restore, nil for another operation, for which it refuses the choice.
func recordResumeSchedules(op *models.OmOperation, req *omv1.ConfirmOperationRequest) (func(*reform.TX) error, error) {
	if op.Kind != restoreRunKind {
		if req.ResumeBackupSchedules != nil {
			return nil, status.Error(codes.InvalidArgument, "resume_backup_schedules is for a restore only")
		}
		return nil, nil //nolint:nilnil
	}
	return func(tx *reform.TX) error {
		_, err := tx.Exec("UPDATE om_restores SET resume_schedules = $1 WHERE operation_id = $2", req.GetResumeBackupSchedules(), op.ID)
		if err != nil {
			return fmt.Errorf("failed to store whether the scheduled backups go on: %w", err)
		}
		return nil
	}, nil
}

// resumeSchedulesAfter ends the hold on a restored cluster's scheduled backups when that was asked for, or when the
// cluster has no backup policy.
func resumeSchedulesAfter(tx *reform.TX, reg *models.OmSettingsRegistry, op *models.OmOperation) error {
	clusterID := pbmParamsOf(op).ClusterID
	restore, err := findRestore(tx.Querier, op.ID)
	if err != nil {
		return err
	}
	if restore.ResumeSchedules {
		return releaseSchedules(tx, reg, clusterID)
	}
	return releaseWithoutPolicy(tx, reg, clusterID)
}

// releaseSchedules ends the hold on a cluster's scheduled backups.
func releaseSchedules(tx *reform.TX, reg *models.OmSettingsRegistry, clusterID string) error {
	_, err := models.ReleaseOmBackupSchedules(tx, clusterID)
	if err != nil {
		return err
	}
	return syncBackupSchedules(tx.Querier, reg, models.Now)
}

// releaseWithoutPolicy ends the hold on a cluster without a backup policy, as it would stop one that is chosen much later,
// unless the cluster is partly restored.
func releaseWithoutPolicy(tx *reform.TX, reg *models.OmSettingsRegistry, clusterID string) error {
	partly, err := clusterAttentionSince(tx.Querier, clusterID, AttentionRestoreIncomplete)
	if err != nil || partly != nil {
		return err
	}
	clusters, err := clusterSchedules(tx.Querier, reg, clusterID)
	if err != nil || clusters[clusterID].policy != nil || clusters[clusterID].unread != nil {
		return err
	}
	return releaseSchedules(tx, reg, clusterID)
}

// ResumeBackupSchedules ends the hold that a restore put on a cluster's scheduled backups; it is admin-only.
func (s *Service) ResumeBackupSchedules(ctx context.Context, req *omv1.ResumeBackupSchedulesRequest) (*omv1.ResumeBackupSchedulesResponse, error) {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, err := findPbmCluster(tx, req.GetClusterId())
		if err != nil {
			return err
		}
		open, err := openPbmWorkBut(tx, cluster.ID, "")
		if err != nil {
			return err
		}
		for _, work := range open {
			if work.kind == restoreRunKind && work.status != models.OmOperationChecking && work.status != models.OmOperationAwaitingConfirmation {
				return busyClusterError(cluster.ID, work.kind+" operation", work.id, work.status)
			}
		}
		err = refusePartlyRestored(tx.Querier, cluster.ID)
		if err != nil {
			return err
		}
		held, err := models.ReleaseOmBackupSchedules(tx, cluster.ID)
		if err != nil {
			return err
		}
		if !held {
			return status.Errorf(codes.FailedPrecondition, "the backup schedules of cluster %s are not on hold", cluster.ID)
		}
		return syncBackupSchedules(tx.Querier, s.settingsRegistry, models.Now)
	})
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.ResumeBackupSchedulesResponse{}, nil
}

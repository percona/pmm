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

package models

import (
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
	"gopkg.in/reform.v1"
)

// omBackupSchedulesLock is the key of the advisory lock that every writer of om_backup_schedules holds.
const omBackupSchedulesLock = 0x4f4d4253

// OmScheduledRule names a rule on a cluster.
type OmScheduledRule struct {
	ClusterID string
	RuleID    string
}

// SyncOmBackupSchedules makes the stored schedules the ones that apply, which it asks for once no other transaction
// can change them, and gives the ones that were not there the time then; its transaction may lock nothing it could wait for after.
func SyncOmBackupSchedules(q *reform.Querier, now func() time.Time, applying func(*reform.Querier) ([]OmScheduledRule, error)) error {
	_, err := q.Exec("SELECT pg_advisory_xact_lock($1)", omBackupSchedulesLock)
	if err != nil {
		return fmt.Errorf("failed to lock the backup schedules: %w", err)
	}
	at := now()
	wanted, err := applying(q)
	if err != nil {
		return err
	}
	schedules, err := ListOmBackupSchedules(q)
	if err != nil {
		return err
	}
	stored := make(map[OmScheduledRule]*OmBackupSchedule, len(schedules))
	for _, schedule := range schedules {
		stored[OmScheduledRule{ClusterID: schedule.ClusterID, RuleID: schedule.RuleID}] = schedule
	}
	for _, key := range wanted {
		if stored[key] != nil {
			delete(stored, key)
			continue
		}
		err = q.Insert(&OmBackupSchedule{ClusterID: key.ClusterID, RuleID: key.RuleID, ActiveSince: at})
		if err != nil {
			return fmt.Errorf("failed to store the schedule of rule %s on cluster %s: %w", key.RuleID, key.ClusterID, err)
		}
	}
	for _, schedule := range stored {
		err = q.Delete(schedule)
		if err != nil {
			return fmt.Errorf("failed to delete the schedule of rule %s on cluster %s: %w", schedule.RuleID, schedule.ClusterID, err)
		}
	}
	return nil
}

// ListOmBackupSchedules returns the rules that apply to clusters now.
func ListOmBackupSchedules(q *reform.Querier) ([]*OmBackupSchedule, error) {
	rows, err := q.SelectAllFrom(OmBackupScheduleTable, "ORDER BY cluster_id, rule_id")
	if err != nil {
		return nil, fmt.Errorf("failed to list the backup schedules: %w", err)
	}
	schedules := make([]*OmBackupSchedule, len(rows))
	for i, row := range rows {
		schedules[i] = row.(*OmBackupSchedule) //nolint:forcetypeassert
	}
	return schedules, nil
}

// ListOmBackupSchedulesOf returns the schedules of the rules that apply to a cluster now, by rule id.
func ListOmBackupSchedulesOf(q *reform.Querier, clusterID string) (map[string]*OmBackupSchedule, error) {
	rows, err := q.SelectAllFrom(OmBackupScheduleTable, "WHERE cluster_id = $1", clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the backup schedules of cluster %s: %w", clusterID, err)
	}
	schedules := make(map[string]*OmBackupSchedule, len(rows))
	for _, row := range rows {
		schedule := row.(*OmBackupSchedule) //nolint:forcetypeassert
		schedules[schedule.RuleID] = schedule
	}
	return schedules, nil
}

// UnjudgeOmBackupSchedulesOf has PMM ask again before the rules that apply to a cluster delete what they do not keep there.
func UnjudgeOmBackupSchedulesOf(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("UPDATE om_backup_schedules SET judged_at = NULL WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to have the backups of cluster %s judged again: %w", clusterID, err)
	}
	return nil
}

// UnjudgeOmBackupSchedulesOfRules has PMM ask again on every cluster before the rules delete what they do not keep there.
func UnjudgeOmBackupSchedulesOfRules(tx *reform.TX, ruleIDs []string) error {
	_, err := tx.Exec("UPDATE om_backup_schedules SET judged_at = NULL WHERE rule_id::text = ANY($1)", pq.Array(ruleIDs))
	if err != nil {
		return fmt.Errorf("failed to have the backups of changed rules judged again: %w", err)
	}
	return nil
}

// ListOmBackupCleanupStops returns why old backups are not deleted by cluster id, or for one cluster when its id is not empty.
func ListOmBackupCleanupStops(q *reform.Querier, clusterID string) (map[string]*OmBackupCleanupStop, error) {
	rows, err := q.SelectAllFrom(OmBackupCleanupStopTable, "WHERE $1 = '' OR cluster_id::text = $1", clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list why old backups are not deleted: %w", err)
	}
	stops := make(map[string]*OmBackupCleanupStop, len(rows))
	for _, row := range rows {
		stop := row.(*OmBackupCleanupStop) //nolint:forcetypeassert
		stops[stop.ClusterID] = stop
	}
	return stops, nil
}

// SaveOmBackupCleanupStop stores why the old backups of a cluster are not deleted, instead of an earlier reason.
func SaveOmBackupCleanupStop(q *reform.Querier, stop *OmBackupCleanupStop) error {
	err := q.Save(stop)
	if err != nil {
		return fmt.Errorf("failed to store why the old backups of cluster %s are not deleted: %w", stop.ClusterID, err)
	}
	return nil
}

// DeleteOmBackupCleanupStop forgets why the old backups of a cluster were not deleted.
func DeleteOmBackupCleanupStop(q *reform.Querier, clusterID string) error {
	_, err := q.DeleteFrom(OmBackupCleanupStopTable, "WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to forget why the old backups of cluster %s were not deleted: %w", clusterID, err)
	}
	return nil
}

// ShareOmBackupSchedule returns a rule's schedule on a cluster, kept as it is until the transaction ends, or ErrNotFound
// when the rule does not apply there.
func ShareOmBackupSchedule(tx *reform.TX, clusterID, ruleID string) (*OmBackupSchedule, error) {
	schedule := &OmBackupSchedule{}
	err := tx.SelectOneTo(schedule, "WHERE cluster_id = $1 AND rule_id = $2 FOR SHARE", clusterID, ruleID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the schedule of rule %s on cluster %s: %w", ruleID, clusterID, err)
	}
	return schedule, nil
}

// LatestOmBackupDueTimes returns the due time of the newest run of each rule on each cluster it applies to now.
func LatestOmBackupDueTimes(q *reform.Querier) (map[OmScheduledRule]time.Time, error) {
	rows, err := q.Query("SELECT s.cluster_id, s.rule_id, r.due_at FROM om_backup_schedules s CROSS JOIN LATERAL (" +
		"SELECT due_at FROM om_backup_schedule_runs WHERE cluster_id = s.cluster_id AND rule_id = s.rule_id ORDER BY due_at DESC LIMIT 1) r")
	if err != nil {
		return nil, fmt.Errorf("failed to read the latest scheduled backups: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	latest := make(map[OmScheduledRule]time.Time)
	for rows.Next() {
		var key OmScheduledRule
		var due time.Time
		err = rows.Scan(&key.ClusterID, &key.RuleID, &due)
		if err != nil {
			return nil, fmt.Errorf("failed to scan a scheduled backup: %w", err)
		}
		latest[key] = due.UTC()
	}
	return latest, rows.Err()
}

// ListWaitingOmBackupRuns returns the scheduled backups that wait to start.
func ListWaitingOmBackupRuns(q *reform.Querier) ([]*OmBackupScheduleRun, error) {
	return selectOmBackupRuns(q, "WHERE state = $1 ORDER BY due_at, id", OmBackupRunWaiting)
}

// ListOmBackupRuns returns a page of a cluster's scheduled backups, the latest due first, and how many there are; a page
// size of 0 returns them all.
func ListOmBackupRuns(q *reform.Querier, clusterID string, pageIndex, pageSize int) ([]*OmBackupScheduleRun, int, error) {
	total, err := q.Count(OmBackupScheduleRunTable, "WHERE cluster_id = $1", clusterID)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count the scheduled backups of cluster %s: %w", clusterID, err)
	}
	tail, args := "WHERE cluster_id = $1 ORDER BY due_at DESC, id", []any{clusterID}
	if pageSize > 0 {
		tail += " LIMIT $2 OFFSET $3"
		args = append(args, pageSize, int64(pageIndex)*int64(pageSize))
	}
	runs, err := selectOmBackupRuns(q, tail, args...)
	return runs, total, err
}

// LockWaitingOmBackupRun returns a scheduled backup that still waits, locked, or ErrNotFound.
func LockWaitingOmBackupRun(tx *reform.TX, id string) (*OmBackupScheduleRun, error) {
	runs, err := selectOmBackupRuns(tx.Querier, "WHERE id = $1 AND state = $2 FOR UPDATE", id, OmBackupRunWaiting)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, ErrNotFound
	}
	return runs[0], nil
}

func selectOmBackupRuns(q *reform.Querier, tail string, args ...any) ([]*OmBackupScheduleRun, error) {
	rows, err := q.SelectAllFrom(OmBackupScheduleRunTable, tail, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read the scheduled backups: %w", err)
	}
	runs := make([]*OmBackupScheduleRun, len(rows))
	for i, row := range rows {
		runs[i] = row.(*OmBackupScheduleRun) //nolint:forcetypeassert
	}
	return runs, nil
}

// DeleteOldOmBackupRuns deletes the ended scheduled backups that were due before a time, except the newest of each rule on
// each cluster while neither was removed.
func DeleteOldOmBackupRuns(q *reform.Querier, before time.Time) error {
	_, err := q.Exec("DELETE FROM om_backup_schedule_runs r WHERE due_at < $1 AND state <> $2 AND (EXISTS (SELECT 1 FROM om_backup_schedule_runs n "+
		"WHERE n.cluster_id = r.cluster_id AND n.rule_id = r.rule_id AND n.due_at > r.due_at) "+
		"OR EXISTS (SELECT 1 FROM om_backup_policy_rules u WHERE u.id = r.rule_id AND u.removed_at IS NOT NULL) "+
		"OR EXISTS (SELECT 1 FROM om_clusters c WHERE c.id = r.cluster_id AND c.removed_at IS NOT NULL))", before, OmBackupRunWaiting)
	if err != nil {
		return fmt.Errorf("failed to delete old scheduled backups: %w", err)
	}
	return nil
}

// HoldOmBackupSchedules puts the scheduled backups of a cluster on hold for a restore, and keeps since when they are.
func HoldOmBackupSchedules(tx *reform.TX, clusterID, operationID string) error {
	_, err := tx.Exec("INSERT INTO om_backup_holds (cluster_id, operation_id, since) VALUES ($1, $2, $3) "+
		"ON CONFLICT (cluster_id) DO UPDATE SET operation_id = excluded.operation_id", clusterID, operationID, Now())
	if err != nil {
		return fmt.Errorf("failed to put the scheduled backups of cluster %s on hold: %w", clusterID, err)
	}
	return nil
}

// ReleaseOmBackupSchedules ends the hold on the scheduled backups of a cluster and reports whether there was one.
func ReleaseOmBackupSchedules(tx *reform.TX, clusterID string) (bool, error) {
	n, err := tx.DeleteFrom(OmBackupHoldTable, "WHERE cluster_id = $1", clusterID)
	if err != nil {
		return false, fmt.Errorf("failed to end the hold on the scheduled backups of cluster %s: %w", clusterID, err)
	}
	return n > 0, nil
}

// ListOmBackupHolds returns the holds by cluster id, or the one of a cluster when its id is not empty.
func ListOmBackupHolds(q *reform.Querier, clusterID string) (map[string]*OmBackupHold, error) {
	rows, err := q.SelectAllFrom(OmBackupHoldTable, "WHERE $1 = '' OR cluster_id::text = $1", clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the holds on scheduled backups: %w", err)
	}
	holds := make(map[string]*OmBackupHold, len(rows))
	for _, row := range rows {
		hold := row.(*OmBackupHold) //nolint:forcetypeassert
		holds[hold.ClusterID] = hold
	}
	return holds, nil
}

// OmBackupRunOutcome is a scheduled backup that ended and the status of its operation, empty when it has none.
type OmBackupRunOutcome struct {
	*OmBackupScheduleRun

	OperationStatus OmOperationStatus
}

// LatestOmBackupOutcomes returns the newest scheduled backup of each rule on a cluster that ended, by rule id, passing over
// the ones that were skipped for one of the reasons.
func LatestOmBackupOutcomes(q *reform.Querier, clusterID string, passedOver []string) (map[string]OmBackupRunOutcome, error) {
	rows, err := q.Query("SELECT DISTINCT ON (r.rule_id) r.id, COALESCE(o.status, '') FROM om_backup_schedule_runs r "+
		"LEFT JOIN om_operations o ON o.id = r.operation_id WHERE r.cluster_id = $1 AND ("+
		"(r.state IN ('skipped', 'missed') AND r.reason <> ALL($2)) "+
		"OR (r.state = 'started' AND o.status IN ('succeeded', 'failed', 'cancelled', 'rolled_back', 'abandoned'))) "+
		"ORDER BY r.rule_id, r.due_at DESC", clusterID, pq.Array(passedOver))
	if err != nil {
		return nil, fmt.Errorf("failed to read how the scheduled backups of cluster %s ended: %w", clusterID, err)
	}
	defer rows.Close() //nolint:errcheck
	statuses := make(map[string]OmOperationStatus)
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		var opStatus OmOperationStatus
		err = rows.Scan(&id, &opStatus)
		if err != nil {
			return nil, fmt.Errorf("failed to scan how a scheduled backup ended: %w", err)
		}
		statuses[id] = opStatus
		ids = append(ids, id)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read how the scheduled backups of cluster %s ended: %w", clusterID, err)
	}
	runs, err := selectOmBackupRuns(q, "WHERE id::text = ANY($1)", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	outcomes := make(map[string]OmBackupRunOutcome, len(runs))
	for _, run := range runs {
		outcomes[run.RuleID] = OmBackupRunOutcome{OmBackupScheduleRun: run, OperationStatus: statuses[run.ID]}
	}
	return outcomes, nil
}

// OmBackupRunsUnderWay returns when the scheduled backups of a cluster that are being taken were due, by rule id.
func OmBackupRunsUnderWay(q *reform.Querier, clusterID string) (map[string]time.Time, error) {
	return ruleTimes(q, "SELECT r.rule_id, max(r.due_at) FROM om_backup_schedule_runs r JOIN om_operations o ON o.id = r.operation_id "+
		"WHERE r.cluster_id = $1 AND r.state = 'started' AND o.status NOT IN ('succeeded', 'failed', 'cancelled', 'rolled_back', 'abandoned') "+
		"GROUP BY r.rule_id", clusterID)
}

// LatestOmBackupsWithout returns when the newest backup of each rule on a cluster started that is done, for PBM too, has a
// manifest and has none of the warnings, by rule id.
func LatestOmBackupsWithout(q *reform.Querier, clusterID string, warnings []string) (map[string]time.Time, error) {
	return ruleTimes(q, "SELECT rule_id, max(COALESCE(started_at, first_seen_at)) FROM om_backups b WHERE cluster_id = $1 AND status = 'done' "+
		"AND pbm_status = 'done' AND rule_id IS NOT NULL AND EXISTS (SELECT 1 FROM om_backup_manifests m WHERE m.backup_id = b.id) "+
		"AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text(warnings) w WHERE w = ANY($2)) GROUP BY rule_id",
		clusterID, pq.Array(warnings))
}

// LatestOmBackupRunsWith returns the newest due time of each rule on a cluster whose backup is done but has an error for PBM
// or one of the warnings, by rule id.
func LatestOmBackupRunsWith(q *reform.Querier, clusterID string, warnings []string) (map[string]time.Time, error) {
	return ruleTimes(q, "SELECT r.rule_id, max(r.due_at) FROM om_backup_schedule_runs r JOIN om_backups b ON b.operation_id = r.operation_id "+
		"AND b.cluster_id = r.cluster_id "+
		"WHERE r.cluster_id = $1 AND b.status = 'done' AND (b.pbm_status <> 'done' "+
		"OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(b.warnings) w WHERE w = ANY($2))) GROUP BY r.rule_id",
		clusterID, pq.Array(warnings))
}

func ruleTimes(q *reform.Querier, query string, args ...any) (map[string]time.Time, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read the backups of a cluster's rules: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	times := make(map[string]time.Time)
	for rows.Next() {
		var ruleID string
		var at time.Time
		err = rows.Scan(&ruleID, &at)
		if err != nil {
			return nil, fmt.Errorf("failed to scan a backup of a rule: %w", err)
		}
		times[ruleID] = at.UTC()
	}
	return times, rows.Err()
}

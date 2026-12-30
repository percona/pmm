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
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

// backupScheduleKeys are the settings that decide which rules apply to a cluster.
var backupScheduleKeys = []string{backupPolicyKey, backupEnabledKey, backupAllowedKey, backupPausedKey}

// clusterSchedule is a managed cluster's backup policy and whether its rules take backups there.
type clusterSchedule struct {
	state  omv1.BackupScheduleState
	policy *models.OmBackupPolicy
	rules  []*models.OmBackupPolicyRule
	// hold is what a restore put the schedule on, or nil.
	hold *models.OmBackupHold
	// unread is why PMM cannot tell how the schedule stands, or nil; no rule applies then.
	unread error
}

// syncBackupSchedules stores since when each rule applies to each cluster, for the ones that began to apply the time that
// now returns; its transaction may lock nothing it could wait for after.
func syncBackupSchedules(q *reform.Querier, reg *models.OmSettingsRegistry, now func() time.Time) error {
	return models.SyncOmBackupSchedules(q, now, func(q *reform.Querier) ([]models.OmScheduledRule, error) {
		clusters, err := clusterSchedules(q, reg, "")
		if err != nil {
			return nil, err
		}
		var applying []models.OmScheduledRule
		for clusterID, schedule := range clusters {
			if schedule.state != omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE {
				continue
			}
			for _, rule := range schedule.rules {
				if rule.Enabled {
					applying = append(applying, models.OmScheduledRule{ClusterID: clusterID, RuleID: rule.ID})
				}
			}
		}
		return applying, nil
	})
}

// syncOnSettingsChange returns what brings the backup schedules up to date after a settings write that concerns them.
func syncOnSettingsChange(reg *models.OmSettingsRegistry) func(*reform.Querier, []string) error {
	return func(q *reform.Querier, keys []string) error {
		if !slices.ContainsFunc(keys, func(key string) bool { return slices.Contains(backupScheduleKeys, key) }) {
			return nil
		}
		return syncBackupSchedules(q, reg, models.Now)
	}
}

// clusterSchedules returns the backup schedule of a managed cluster, or of every one when the id is empty.
func clusterSchedules(q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string) (map[string]clusterSchedule, error) {
	policies, err := models.ListOmBackupPolicies(q)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*models.OmBackupPolicy, len(policies))
	for _, policy := range policies {
		byID[policy.ID] = policy
	}
	rules, err := models.ListLiveOmBackupPolicyRules(q)
	if err != nil {
		return nil, err
	}
	rulesOf := make(map[string][]*models.OmBackupPolicyRule, len(policies))
	for _, rule := range rules {
		rulesOf[rule.PolicyID] = append(rulesOf[rule.PolicyID], rule)
	}
	settings, err := models.ListOmClusterSettings(q, reg, backupPolicyKey, clusterID)
	if err != nil {
		return nil, err
	}
	unread := make(map[string]error)
	enabled, err := clustersWhere(q, reg, backupEnabledKey, clusterID, unread)
	if err != nil {
		return nil, err
	}
	allowed, err := clustersWhere(q, reg, backupAllowedKey, clusterID, unread)
	if err != nil {
		return nil, err
	}
	paused, err := clustersWhere(q, reg, backupPausedKey, clusterID, unread)
	if err != nil {
		return nil, err
	}
	configured, err := configuredClusters(q, clusterID)
	if err != nil {
		return nil, err
	}
	holds, err := models.ListOmBackupHolds(q, clusterID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]clusterSchedule, len(settings))
	for _, setting := range settings {
		var policyID string
		err = json.Unmarshal(setting.Value, &policyID)
		if err != nil {
			unread[setting.ClusterID] = fmt.Errorf("failed to read the backup policy of cluster %s: %w", setting.ClusterID, err)
		} else if policyID != backupPolicyNone && byID[policyID] == nil {
			unread[setting.ClusterID] = fmt.Errorf("the backup policy %s of cluster %s does not exist", policyID, setting.ClusterID)
		}
		schedule := clusterSchedule{
			policy: byID[policyID], rules: rulesOf[policyID], hold: holds[setting.ClusterID], unread: unread[setting.ClusterID],
		}
		switch {
		case schedule.unread != nil:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_UNSPECIFIED
		case schedule.policy == nil:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NO_POLICY
		case !schedule.policy.Enabled:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_POLICY_OFF
		case !slices.ContainsFunc(schedule.rules, func(rule *models.OmBackupPolicyRule) bool { return rule.Enabled }):
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NO_RULE_ON
		case !enabled[setting.ClusterID] || !allowed[setting.ClusterID]:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_BACKUP_OFF
		case paused[setting.ClusterID]:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_PAUSED
		case !configured[setting.ClusterID]:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NOT_CONFIGURED
		case schedule.hold != nil:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_HELD
		default:
			schedule.state = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE
		}
		out[setting.ClusterID] = schedule
	}
	return out, nil
}

// clustersWhere returns the managed clusters for which a boolean setting is true, or whether the one with the id is one, and
// adds why it cannot be read for a cluster to unread.
func clustersWhere(
	q *reform.Querier, reg *models.OmSettingsRegistry, key, clusterID string, unread map[string]error,
) (map[string]bool, error) {
	settings, err := models.ListOmClusterSettings(q, reg, key, clusterID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(settings))
	for _, setting := range settings {
		var on bool
		err = json.Unmarshal(setting.Value, &on)
		if err != nil {
			unread[setting.ClusterID] = fmt.Errorf("setting %s of cluster %s does not hold a boolean: %w", key, setting.ClusterID, err)
		}
		out[setting.ClusterID] = on
	}
	return out, nil
}

// configuredClusters returns the clusters to whose PBM PMM has applied backup settings, or whether the one with the id is one.
func configuredClusters(q *reform.Querier, clusterID string) (map[string]bool, error) {
	rows, err := q.Query("SELECT c.id FROM om_clusters c JOIN om_cluster_states s ON s.cluster_id = c.id AND s.version = c.state_version "+
		"WHERE s.document->'backup'->>'owner' = $1 AND jsonb_typeof(s.document->'backup'->'config') = 'object' AND ($2 = '' OR c.id::text = $2)",
		backupOwnerOperations, clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to list the clusters with backup settings applied: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		err = rows.Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("failed to scan a cluster with backup settings applied: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

// GetBackupSchedule returns the policy that applies to a managed cluster, whether it takes backups there, and when.
func (s *Service) GetBackupSchedule(ctx context.Context, req *omv1.GetBackupScheduleRequest) (*omv1.GetBackupScheduleResponse, error) {
	q := s.db.WithContext(ctx)
	clusters, err := clusterSchedules(q, s.settingsRegistry, req.GetClusterId())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	schedule, ok := clusters[req.GetClusterId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", req.GetClusterId())
	}
	if schedule.unread != nil {
		return nil, status.Error(codes.Internal, schedule.unread.Error())
	}
	resp := &omv1.GetBackupScheduleResponse{State: schedule.state}
	if schedule.hold != nil {
		resp.HeldSince, resp.HeldByOperationId = timestamppb.New(schedule.hold.Since), schedule.hold.OperationID
	}
	if schedule.policy == nil {
		return resp, nil
	}
	resp.PolicyId, resp.PolicyName = schedule.policy.ID, schedule.policy.Name
	resp.UndeletableBackups, err = undeletableBackups(q, req.GetClusterId())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	waiting, err := waitingBackups(q, req.GetClusterId())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp.UnconfirmedBackups, resp.UnconfirmedDigest = int32(len(waiting.unconfirmed)), backupsDigest(backupIDs(waiting.unconfirmed)) //nolint:gosec
	resp.UnconfirmedNow = int32(waiting.goneOnceConfirmed)                                                                           //nolint:gosec
	resp.UnconfirmedChecked, resp.Comparing = int32(waiting.checked), waiting.comparing                                              //nolint:gosec
	resp.UnconfirmedOldestAt, resp.UnconfirmedNewestAt = backupsSpan(waiting.unconfirmed)
	resp.UnjudgedBackups = int32(len(waiting.unjudged)) //nolint:gosec
	now := models.Now()
	stops, err := models.ListOmBackupCleanupStops(q, req.GetClusterId())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	stop := stops[req.GetClusterId()]
	if cleanupStopLasts(stop, now) {
		resp.CleanupStoppedSince, resp.CleanupStoppedDetail = timestamppb.New(stop.Since), stop.Detail
	}
	health, err := scheduleHealthOf(q, req.GetClusterId(), schedule, now)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	for _, rule := range schedule.rules {
		scheduled := &omv1.ScheduledRule{RuleId: rule.ID, Name: rule.Name, Enabled: rule.Enabled, Overdue: health.overdue[rule.ID]}
		problem, ok := health.problems[rule.ID]
		if ok {
			scheduled.LastProblem = problemToProto(&problem, schedule.rules)
		}
		parsed, err := duetime.Parse(rule.Cron, rule.TimeZone)
		switch {
		case err != nil:
			scheduled.ScheduleError = err.Error()
		case rule.Enabled && schedule.state == omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE:
			scheduled.NextDueAt = timestamppb.New(parsed.Next(now))
		}
		resp.Rules = append(resp.Rules, scheduled)
	}
	return resp, nil
}

var backupRunStateToProto = map[models.OmBackupScheduleRunState]omv1.ScheduledBackupState{
	models.OmBackupRunWaiting: omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_WAITING,
	models.OmBackupRunStarted: omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_STARTED,
	models.OmBackupRunSkipped: omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_SKIPPED,
	models.OmBackupRunMissed:  omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_MISSED,
}

// ListScheduledBackups returns a page of the due times of a managed cluster's backup rules and what became of them, the
// latest first.
func (s *Service) ListScheduledBackups(ctx context.Context, req *omv1.ListScheduledBackupsRequest) (*omv1.ListScheduledBackupsResponse, error) {
	q := s.db.WithContext(ctx)
	clusterID := req.GetClusterId()
	managed, err := clusterManaged(q, clusterID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if !managed {
		return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
	}
	pageSize := int(req.GetPageSize())
	runs, total, err := models.ListOmBackupRuns(q, clusterID, int(req.GetPageIndex()), pageSize)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	ruleIDs, operationIDs := make([]string, 0, len(runs)), make([]string, 0, len(runs))
	for _, run := range runs {
		ruleIDs = append(ruleIDs, run.RuleID)
		if run.OperationID != nil {
			operationIDs = append(operationIDs, *run.OperationID)
		}
	}
	rules, err := models.FindOmBackupPolicyRules(q, ruleIDs)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	statuses, err := operationStatuses(q, operationIDs)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	out := make([]*omv1.ScheduledBackup, len(runs))
	for i, run := range runs {
		operationID := pointer.GetString(run.OperationID)
		var ruleName string
		if rules[run.RuleID] != nil {
			ruleName = rules[run.RuleID].Name
		}
		out[i] = scheduledBackupToProto(run, ruleName, statuses[operationID])
	}
	pages := 1
	if pageSize > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	return &omv1.ListScheduledBackupsResponse{
		ScheduledBackups: out,
		TotalItems:       int32(total), //nolint:gosec
		TotalPages:       int32(pages),
	}, nil
}

func scheduledBackupToProto(run *models.OmBackupScheduleRun, ruleName, operationStatus string) *omv1.ScheduledBackup {
	return &omv1.ScheduledBackup{
		RunId: run.ID, RuleId: run.RuleID, RuleName: ruleName, DueAt: timestamppb.New(run.DueAt), StartBy: timestamppb.New(run.StartBy),
		State: backupRunStateToProto[run.State], Reason: run.Reason, Detail: run.Detail,
		OperationId: pointer.GetString(run.OperationID), OperationStatus: operationStatus,
	}
}

// operationStatuses returns the status of operations by id.
func operationStatuses(q *reform.Querier, ids []string) (map[string]string, error) {
	rows, err := q.Query("SELECT id, status FROM om_operations WHERE id::text = ANY($1)", pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("failed to read the status of operations: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := make(map[string]string, len(ids))
	for rows.Next() {
		var id, opStatus string
		err = rows.Scan(&id, &opStatus)
		if err != nil {
			return nil, fmt.Errorf("failed to scan the status of an operation: %w", err)
		}
		out[id] = opStatus
	}
	return out, rows.Err()
}

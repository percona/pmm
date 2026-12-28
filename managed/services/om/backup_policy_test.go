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
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// dailyRule is a rule at 02:00 in Warsaw that keeps its seven newest backups.
func dailyRule(name string) *omv1.BackupPolicyRuleInput {
	return &omv1.BackupPolicyRuleInput{Name: name, Cron: "0 2 * * *", TimeZone: "Europe/Warsaw", KeepLast: new(int32(7))}
}

// newPolicy creates a policy with one daily rule.
func newPolicy(t *testing.T, svc *Service, name string) *omv1.BackupPolicy {
	t.Helper()
	resp, err := svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{
		Name: name, Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")},
	})
	require.NoError(t, err)
	return resp.GetPolicy()
}

// ruleInput returns the input that leaves a rule as it is.
func ruleInput(rule *omv1.BackupPolicyRule) *omv1.BackupPolicyRuleInput {
	return &omv1.BackupPolicyRuleInput{
		RuleId: rule.GetRuleId(), Name: rule.GetName(), Cron: rule.GetCron(), TimeZone: rule.GetTimeZone(),
		KeepLast: rule.KeepLast, KeepDays: rule.KeepDays,
	}
}

func scheduleSince(t *testing.T, svc *Service, ruleID string) time.Time {
	t.Helper()
	var since time.Time
	require.NoError(t, svc.db.QueryRow("SELECT schedule_since FROM om_backup_policy_rules WHERE id = $1", ruleID).Scan(&since))
	return since
}

func TestBackupPolicyLifecycle(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()

	created, err := svc.CreateBackupPolicy(ctx, &omv1.CreateBackupPolicyRequest{
		Name: "  Production ", Description: "All of production",
		Rules: []*omv1.BackupPolicyRuleInput{
			{Name: "weekly", Cron: " 0  3 * * 0", TimeZone: "UTC", KeepDays: new(int32(90)), StartLimitMinutes: new(int32(60)), Enabled: new(false)},
			dailyRule("daily"),
		},
	})
	require.NoError(t, err)
	policy := created.GetPolicy()
	assert.Equal(t, "Production", policy.GetName())
	assert.Equal(t, "All of production", policy.GetDescription())
	assert.True(t, policy.GetEnabled())
	assert.Equal(t, int64(1), policy.GetVersion())
	require.Len(t, policy.GetRules(), 2)
	weekly, daily := policy.GetRules()[0], policy.GetRules()[1]
	assert.Equal(t, "0 3 * * 0", weekly.GetCron())
	assert.False(t, weekly.GetEnabled())
	assert.Equal(t, int32(90), weekly.GetKeepDays())
	assert.Nil(t, weekly.KeepLast)
	assert.Equal(t, int32(60), weekly.GetStartLimitMinutes())
	assert.Nil(t, weekly.GetNextDueAt(), "a rule that is off is never due")
	assert.True(t, daily.GetEnabled())
	assert.Equal(t, "logical", daily.GetType())
	assert.Equal(t, int32(7), daily.GetKeepLast())
	assert.Equal(t, int32(240), daily.GetStartLimitMinutes())
	require.NotNil(t, daily.GetNextDueAt())
	assert.WithinRange(t, daily.GetNextDueAt().AsTime(), time.Now(), time.Now().Add(25*time.Hour))

	got, err := svc.GetBackupPolicy(ctx, &omv1.GetBackupPolicyRequest{PolicyId: policy.GetPolicyId()})
	require.NoError(t, err)
	assert.Equal(t, policy.String(), got.GetPolicy().String())

	_, err = svc.CreateBackupPolicy(ctx, &omv1.CreateBackupPolicyRequest{Name: "Production", Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")}})
	assert.Equal(t, status.Error(codes.AlreadyExists, "a backup policy with that name already exists"), err)

	before := scheduleSince(t, svc, daily.GetRuleId())
	renamed := ruleInput(daily)
	renamed.Name, renamed.KeepLast, renamed.KeepDays = "nightly", nil, new(int32(14))
	updated, err := svc.UpdateBackupPolicy(ctx, &omv1.UpdateBackupPolicyRequest{
		PolicyId: policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{renamed, dailyRule("hourly")},
	})
	require.NoError(t, err)
	policy = updated.GetPolicy()
	assert.Equal(t, "Production", policy.GetName(), "what the update does not say stays")
	assert.Equal(t, "All of production", policy.GetDescription())
	assert.Equal(t, int64(2), policy.GetVersion())
	require.Len(t, policy.GetRules(), 2)
	assert.Equal(t, daily.GetRuleId(), policy.GetRules()[0].GetRuleId(), "a changed rule keeps its id")
	assert.Equal(t, "nightly", policy.GetRules()[0].GetName())
	assert.Equal(t, int32(14), policy.GetRules()[0].GetKeepDays())
	assert.Nil(t, policy.GetRules()[0].KeepLast)
	assert.True(t, before.Equal(scheduleSince(t, svc, daily.GetRuleId())), "a new name or retention does not restart the schedule")

	var name string
	var removedAt *time.Time
	require.NoError(t, svc.db.QueryRow("SELECT name, removed_at FROM om_backup_policy_rules WHERE id = $1", weekly.GetRuleId()).Scan(&name, &removedAt))
	assert.Equal(t, "weekly", name)
	assert.NotNil(t, removedAt, "a removed rule keeps its row")

	_, err = svc.UpdateBackupPolicy(ctx, &omv1.UpdateBackupPolicyRequest{
		PolicyId: policy.GetPolicyId(), Version: 2, Rules: []*omv1.BackupPolicyRuleInput{ruleInput(weekly)},
	})
	assert.Equal(t, status.Error(codes.InvalidArgument, "rule 'weekly': rule_id is not a rule of this policy"), err, "a removed rule does not come back")

	_, err = svc.UpdateBackupPolicy(ctx, &omv1.UpdateBackupPolicyRequest{
		PolicyId: policy.GetPolicyId(), Version: 1, Name: new("Stale"), Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")},
	})
	assert.Equal(t, status.Error(codes.Aborted, "the backup policy changed since it was read; read it again and repeat the change"), err)

	deleted, err := svc.DeleteBackupPolicy(ctx, &omv1.DeleteBackupPolicyRequest{PolicyId: policy.GetPolicyId()})
	require.NoError(t, err)
	assert.NotNil(t, deleted)
	notFound := status.Error(codes.NotFound, "backup policy not found")
	_, err = svc.GetBackupPolicy(ctx, &omv1.GetBackupPolicyRequest{PolicyId: policy.GetPolicyId()})
	assert.Equal(t, notFound, err)
	_, err = svc.DeleteBackupPolicy(ctx, &omv1.DeleteBackupPolicyRequest{PolicyId: policy.GetPolicyId()})
	assert.Equal(t, notFound, err)
	_, err = svc.GetBackupPolicy(ctx, &omv1.GetBackupPolicyRequest{PolicyId: "not-an-id"})
	assert.Equal(t, notFound, err)
	list, err := svc.ListBackupPolicies(ctx, &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	assert.Empty(t, list.GetPolicies())
	var kept int
	require.NoError(t, svc.db.QueryRow("SELECT count(*) FROM om_backup_policy_rules WHERE policy_id = $1 AND removed_at IS NOT NULL",
		policy.GetPolicyId()).Scan(&kept))
	assert.Equal(t, 3, kept, "the rules of a deleted policy keep their rows, as removed")
	assert.Equal(t, "Production", newPolicy(t, svc, "Production").GetName(), "the name is free again")
}

func TestBackupPolicyScheduleSince(t *testing.T) { //nolint:tparallel
	t.Parallel()
	svc := backupStorageService(t)

	for name, tc := range map[string]struct {
		change  func(req *omv1.UpdateBackupPolicyRequest)
		off     bool
		ruleOff bool
		moves   bool
	}{
		"nothing changes": {change: func(*omv1.UpdateBackupPolicyRequest) {}},
		"cron":            {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].Cron = "0 3 * * *" }, moves: true},
		"spaces in cron":  {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].Cron = "0  2 * * *" }},
		"time zone":       {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].TimeZone = "UTC" }, moves: true},
		"start limit":     {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].StartLimitMinutes = new(int32(15)) }},
		"rule off":        {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].Enabled = new(false) }},
		"rule on again":   {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].Enabled = new(true) }, ruleOff: true, moves: true},
		"policy on again": {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Enabled = new(true) }, off: true, moves: true},
		"policy stays on": {change: func(req *omv1.UpdateBackupPolicyRequest) { req.Enabled = new(true) }},
	} {
		t.Run(name, func(t *testing.T) {
			rule := dailyRule("daily")
			rule.Enabled = new(!tc.ruleOff)
			created, err := svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{
				Name: name, Enabled: new(!tc.off), Rules: []*omv1.BackupPolicyRuleInput{rule},
			})
			require.NoError(t, err)
			policy := created.GetPolicy()
			ruleID := policy.GetRules()[0].GetRuleId()
			old := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
			_, err = svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = $1 WHERE id = $2", old, ruleID)
			require.NoError(t, err)

			req := &omv1.UpdateBackupPolicyRequest{
				PolicyId: policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{ruleInput(policy.GetRules()[0])},
			}
			tc.change(req)
			_, err = svc.UpdateBackupPolicy(t.Context(), req)
			require.NoError(t, err)
			assert.Equal(t, tc.moves, scheduleSince(t, svc, ruleID).After(old))
		})
	}
}

func TestBackupPolicyRefusals(t *testing.T) { //nolint:tparallel
	t.Parallel()
	svc := backupStorageService(t)
	with := func(change func(rule *omv1.BackupPolicyRuleInput)) []*omv1.BackupPolicyRuleInput {
		rule := dailyRule("daily")
		change(rule)
		return []*omv1.BackupPolicyRuleInput{rule}
	}
	id := uuid.NewString()

	for name, tc := range map[string]struct {
		policy string
		rules  []*omv1.BackupPolicyRuleInput
		want   string
	}{
		"blank name":     {" ", with(func(*omv1.BackupPolicyRuleInput) {}), "the policy name must not be blank"},
		"no rules":       {"p", nil, "a policy needs at least one rule"},
		"blank rule":     {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.Name = " " }), "a rule name must not be blank"},
		"same names":     {"p", []*omv1.BackupPolicyRuleInput{dailyRule("daily"), dailyRule("daily ")}, "two rules are named 'daily'"},
		"cron":           {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.Cron = "daily" }), "rule 'daily': cron must have five fields: minute, hour, day of month, month and day of week"},
		"too often":      {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.Cron = "*/30 * * * *" }), "rule 'daily': the schedule must not run more often than once an hour"},
		"never":          {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.Cron = "0 0 31 4 *" }), "rule 'daily': the schedule never runs"},
		"zone":           {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.TimeZone = "CEST" }), "rule 'daily': time_zone must be an IANA time zone, such as Europe/Warsaw"},
		"no retention":   {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.KeepLast = nil }), "rule 'daily': set one of keep_last or keep_days"},
		"two retentions": {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.KeepDays = new(int32(1)) }), "rule 'daily': set one of keep_last or keep_days"},
		"an id":          {"p", with(func(r *omv1.BackupPolicyRuleInput) { r.RuleId = id }), "rule 'daily': rule_id is not a rule of this policy"},
		"same ids": {"p", append(
			with(func(r *omv1.BackupPolicyRuleInput) { r.RuleId = id }),
			with(func(r *omv1.BackupPolicyRuleInput) { r.RuleId, r.Name = id, "other" })...,
		), "two rules have the same rule_id"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{Name: tc.policy, Rules: tc.rules})
			assert.Equal(t, status.Error(codes.InvalidArgument, tc.want), err)
		})
	}
	list, err := svc.ListBackupPolicies(t.Context(), &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	assert.Empty(t, list.GetPolicies(), "a refused policy leaves nothing")
}

func TestBackupPolicyClusters(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	projectID, inProject := projectCluster(t, svc.db)
	_, ownNone := projectCluster(t, svc.db)
	_, err := svc.db.Exec("UPDATE om_clusters SET project_id = $1 WHERE id = $2", projectID, ownNone)
	require.NoError(t, err)
	_, own := projectCluster(t, svc.db)
	_, inherits := projectCluster(t, svc.db)
	_, monitored := projectCluster(t, svc.db)
	_, err = svc.db.Exec("UPDATE om_clusters SET status = 'monitored' WHERE id = $1", monitored)
	require.NoError(t, err)
	a, b := newPolicy(t, svc, "a").GetPolicyId(), newPolicy(t, svc, "b").GetPolicyId()

	require.NoError(t, setSetting(ctx, svc, nil, nil, backupPolicyKey, a))
	require.NoError(t, setSetting(ctx, svc, &projectID, nil, backupPolicyKey, b))
	require.NoError(t, setSetting(ctx, svc, nil, &ownNone, backupPolicyKey, "none"))
	require.NoError(t, setSetting(ctx, svc, nil, &own, backupPolicyKey, b))

	list, err := svc.ListBackupPolicies(ctx, &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	got := map[string]map[string]omv1.OmSettingSource{}
	for _, policy := range list.GetPolicies() {
		got[policy.GetName()] = map[string]omv1.OmSettingSource{}
		for _, cluster := range policy.GetClusters() {
			assert.Equal(t, "rs0", cluster.GetName())
			got[policy.GetName()][cluster.GetClusterId()] = cluster.GetSource()
		}
	}
	assert.Equal(t, map[string]map[string]omv1.OmSettingSource{
		"a": {inherits: omv1.OmSettingSource_OM_SETTING_SOURCE_GLOBAL},
		"b": {inProject: omv1.OmSettingSource_OM_SETTING_SOURCE_PROJECT, own: omv1.OmSettingSource_OM_SETTING_SOURCE_CLUSTER},
	}, got)

	resolved, err := models.ListOmClusterSettings(svc.db.Querier, svc.settingsRegistry, backupPolicyKey, "")
	require.NoError(t, err)
	require.Len(t, resolved, 4)
	for _, setting := range resolved {
		all, err := models.GetOmSettings(svc.db.Querier, svc.settingsRegistry, models.ClusterSettingTarget(setting.ClusterID))
		require.NoError(t, err)
		for _, one := range all {
			if one.Key == backupPolicyKey {
				assert.JSONEq(t, string(one.Value), string(setting.Value))
				assert.Equal(t, one.Source, setting.Source)
			}
		}
	}
}

func TestBackupPolicySetting(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	_, clusterID := projectCluster(t, svc.db)

	form := status.Error(codes.InvalidArgument, `settings: value for 'backup.policy' is invalid: the value must be a backup policy id or "none"`)
	unknown := status.Error(codes.InvalidArgument, "settings: value for 'backup.policy' is invalid: there is no backup policy with this id")
	assert.Equal(t, form, setSetting(ctx, svc, nil, nil, backupPolicyKey, "nightly"))
	assert.Equal(t, form, setSetting(ctx, svc, nil, nil, backupPolicyKey, 7))
	assert.Equal(t, form, setSetting(ctx, svc, nil, nil, backupPolicyKey, "A0EEBC99-9C0B-4EF8-BB6D-6BB9BD380A11"))
	assert.Equal(t, unknown, setSetting(ctx, svc, nil, &clusterID, backupPolicyKey, uuid.NewString()))
	policyID := newPolicy(t, svc, "gone").GetPolicyId()
	_, err := svc.DeleteBackupPolicy(ctx, &omv1.DeleteBackupPolicyRequest{PolicyId: policyID})
	require.NoError(t, err)
	assert.Equal(t, unknown, setSetting(ctx, svc, nil, &clusterID, backupPolicyKey, policyID))
	require.EqualError(t, setSetting(ctx, svc, nil, nil, backupPausedKey, "yes"),
		status.Error(codes.InvalidArgument, "settings: value for 'backup.schedules_paused' is invalid: the value must be true or false").Error())
	require.NoError(t, setSetting(ctx, svc, nil, &clusterID, backupPausedKey, true))
}

func TestDeleteBackupPolicyInUse(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	projectID, first := projectCluster(t, svc.db)
	_, second := projectCluster(t, svc.db)
	policyID := newPolicy(t, svc, "used").GetPolicyId()
	other := newPolicy(t, svc, "other").GetPolicyId()
	refusal := func(uses string) error {
		return status.Error(codes.FailedPrecondition, "the backup policy is used by "+uses+"; choose another policy there first")
	}
	remove := func() error {
		_, err := svc.DeleteBackupPolicy(ctx, &omv1.DeleteBackupPolicyRequest{PolicyId: policyID})
		return err
	}

	require.NoError(t, setSetting(ctx, svc, nil, &first, backupPolicyKey, policyID))
	assert.Equal(t, refusal("1 cluster"), remove())
	require.NoError(t, setSetting(ctx, svc, nil, &second, backupPolicyKey, policyID))
	assert.Equal(t, refusal("2 clusters"), remove())
	require.NoError(t, setSetting(ctx, svc, &projectID, nil, backupPolicyKey, policyID))
	assert.Equal(t, refusal("1 project and 2 clusters"), remove())
	require.NoError(t, setSetting(ctx, svc, nil, nil, backupPolicyKey, policyID))
	assert.Equal(t, refusal("the global settings, 1 project and 2 clusters"), remove())

	require.NoError(t, setSetting(ctx, svc, nil, nil, backupPolicyKey, "none"))
	require.NoError(t, setSetting(ctx, svc, &projectID, nil, backupPolicyKey, other))
	_, err := svc.DeleteSettingOverride(ctx, &omv1.DeleteSettingOverrideRequest{ClusterId: &first, Key: backupPolicyKey})
	require.NoError(t, err)
	assert.Equal(t, refusal("1 cluster"), remove())
	_, err = svc.db.Exec("UPDATE om_clusters SET status = 'removed', removed_at = now() WHERE id = $1", second)
	require.NoError(t, err)
	assert.NoError(t, remove(), "a removed cluster does not keep a policy")
}

func TestDeleteBackupPolicyDuringAnAssignment(t *testing.T) { //nolint:tparallel
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	_, clusterID := projectCluster(t, svc.db)
	policyID := newPolicy(t, svc, "raced").GetPolicyId()
	remove := func() error {
		_, err := svc.DeleteBackupPolicy(ctx, &omv1.DeleteBackupPolicyRequest{PolicyId: policyID})
		return err
	}

	t.Run("the assignment is first", func(t *testing.T) {
		var deleted <-chan error
		require.NoError(t, svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			err := models.ApplyOmSettingsChange(tx, svc.settingsRegistry, models.ClusterSettingTarget(clusterID), nil, "t",
				models.OmSettingsChange{Values: map[string]json.RawMessage{backupPolicyKey: encodeJSON(policyID)}})
			deleted = startBlocked(t, remove)
			return err
		}))
		assert.Equal(t, status.Error(codes.FailedPrecondition,
			"the backup policy is used by 1 cluster; choose another policy there first"), <-deleted)
	})
	t.Run("the delete is first", func(t *testing.T) {
		require.NoError(t, setSetting(ctx, svc, nil, &clusterID, backupPolicyKey, "none"))
		var assigned <-chan error
		require.NoError(t, svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			policy, err := models.LockOmBackupPolicy(tx, policyID)
			require.NoError(t, err)
			assigned = startBlocked(t, func() error { return setSetting(ctx, svc, nil, &clusterID, backupPolicyKey, policyID) })
			policy.RemovedAt = new(models.Now())
			return tx.Update(policy)
		}))
		assert.Equal(t, status.Error(codes.InvalidArgument,
			"settings: value for 'backup.policy' is invalid: there is no backup policy with this id"), <-assigned)
	})
}

func TestSettingCheckFailure(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	require.NoError(t, svc.settingsRegistry.Register(models.OmSettingDef{
		Key: "test.checked", Scopes: []models.OmSettingScope{models.OmSettingGlobal},
		Check: func(q *reform.Querier, _ json.RawMessage) error {
			_, err := q.Exec("SELECT 1 FROM no_such_table")
			return err
		},
	}))
	err := setSetting(t.Context(), svc, nil, nil, "test.checked", true)
	assert.Equal(t, codes.Internal, status.Code(err))
	assert.ErrorContains(t, err, `failed to check the value of setting test.checked: pq: relation "no_such_table" does not exist`)
}

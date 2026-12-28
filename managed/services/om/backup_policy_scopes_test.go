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

func ofGlobal(use bool, previous string) *omv1.BackupPolicyScopeChange {
	return &omv1.BackupPolicyScopeChange{Use: use, Previous: previous}
}

func ofProject(id string, use bool, previous string) *omv1.BackupPolicyScopeChange {
	return &omv1.BackupPolicyScopeChange{ProjectId: &id, Use: use, Previous: previous}
}

func ofCluster(id string, use bool, previous string) *omv1.BackupPolicyScopeChange {
	return &omv1.BackupPolicyScopeChange{ClusterId: &id, Use: use, Previous: previous}
}

// ownPolicies returns the id of every scope that sets a policy, "global" for the global one, and what it sets.
func ownPolicies(t *testing.T, svc *Service) map[string]string {
	t.Helper()
	list, err := svc.ListBackupPolicies(t.Context(), &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	out := map[string]string{}
	for _, scope := range list.GetScopes() {
		if scope.GetPolicy() == "" {
			continue
		}
		switch {
		case scope.GetClusterId() != "":
			out[scope.GetClusterId()] = scope.GetPolicy()
		case scope.GetProjectId() != "":
			out[scope.GetProjectId()] = scope.GetPolicy()
		default:
			out["global"] = scope.GetPolicy()
		}
	}
	return out
}

// scopesUpdate leaves a policy as it is and changes scopes.
func scopesUpdate(policy *omv1.BackupPolicy, scopes ...*omv1.BackupPolicyScopeChange) *omv1.UpdateBackupPolicyRequest {
	req := &omv1.UpdateBackupPolicyRequest{PolicyId: policy.GetPolicyId(), Version: policy.GetVersion(), Scopes: scopes}
	for _, rule := range policy.GetRules() {
		req.Rules = append(req.Rules, ruleInput(rule))
	}
	return req
}

func TestBackupPolicyScopes(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	projectID, inProject := projectCluster(t, svc.db)
	_, own := projectCluster(t, svc.db)
	_, monitored := projectCluster(t, svc.db)
	_, err := svc.db.Exec("UPDATE om_clusters SET status = 'monitored' WHERE id = $1", monitored)
	require.NoError(t, err)
	old := newPolicy(t, svc, "old").GetPolicyId()
	require.NoError(t, setSetting(ctx, svc, nil, nil, backupPolicyKey, old))
	require.NoError(t, setSetting(ctx, svc, nil, &own, backupPolicyKey, backupPolicyNone))

	list, err := svc.ListBackupPolicies(ctx, &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	scopes := list.GetScopes()
	assert.Equal(t, (&omv1.BackupPolicyScope{Policy: old}).String(), scopes[0].String(), "the global scope is first")
	byID := map[string]*omv1.BackupPolicyScope{}
	for _, scope := range scopes[1:] {
		byID[scope.GetClusterId()+"/"+scope.GetProjectId()] = scope
	}
	require.Contains(t, byID, "/"+projectID)
	assert.NotEmpty(t, byID["/"+projectID].GetName())
	assert.Empty(t, byID["/"+projectID].GetPolicy())
	require.Contains(t, byID, inProject+"/"+projectID, "a cluster names its project")
	assert.Equal(t, "rs0", byID[inProject+"/"+projectID].GetName())
	for _, scope := range scopes {
		assert.NotEqual(t, monitored, scope.GetClusterId())
	}

	created, err := svc.CreateBackupPolicy(ctx, &omv1.CreateBackupPolicyRequest{
		Name: "new", Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")},
		Scopes: []*omv1.BackupPolicyScopeChange{ofGlobal(true, old), ofCluster(own, true, backupPolicyNone)},
	})
	require.NoError(t, err)
	policy := created.GetPolicy()
	assert.Len(t, policy.GetClusters(), 2, "the answer has the clusters that use it now")
	assert.Equal(t, map[string]string{"global": policy.GetPolicyId(), own: policy.GetPolicyId()}, ownPolicies(t, svc))

	updated, err := svc.UpdateBackupPolicy(ctx, scopesUpdate(policy))
	require.NoError(t, err)
	policy = updated.GetPolicy()
	assert.Len(t, ownPolicies(t, svc), 2, "an update that names no scope changes none")

	var before, after int
	count := "SELECT count(*) FROM om_operations WHERE kind = 'settings_change'"
	require.NoError(t, svc.db.QueryRow(count).Scan(&before))
	updated, err = svc.UpdateBackupPolicy(ctx, scopesUpdate(policy,
		ofGlobal(false, policy.GetPolicyId()), ofProject(projectID, true, ""), ofCluster(own, true, policy.GetPolicyId())))
	require.NoError(t, err)
	policy = updated.GetPolicy()
	assert.Equal(t, map[string]string{projectID: policy.GetPolicyId(), own: policy.GetPolicyId()}, ownPolicies(t, svc))
	require.NoError(t, svc.db.QueryRow(count).Scan(&after))
	assert.Equal(t, before+2, after, "a scope that stays as it is records no change")

	require.NoError(t, setSetting(ctx, svc, nil, nil, backupPolicyKey, old))
	updated, err = svc.UpdateBackupPolicy(ctx, scopesUpdate(policy, ofCluster(own, false, policy.GetPolicyId())))
	require.NoError(t, err)
	assert.Len(t, updated.GetPolicy().GetClusters(), 1)
	got, err := svc.GetBackupPolicy(ctx, &omv1.GetBackupPolicyRequest{PolicyId: old})
	require.NoError(t, err)
	require.Len(t, got.GetPolicy().GetClusters(), 1, "a cluster taken off takes the policy it inherits")
	assert.Equal(t, own, got.GetPolicy().GetClusters()[0].GetClusterId())
}

func TestBackupPolicyScopeRefusals(t *testing.T) { //nolint:tparallel
	t.Parallel()
	svc := backupStorageService(t)
	ctx := t.Context()
	projectID, clusterID := projectCluster(t, svc.db)
	_, monitored := projectCluster(t, svc.db)
	_, err := svc.db.Exec("UPDATE om_clusters SET status = 'monitored' WHERE id = $1", monitored)
	require.NoError(t, err)
	var project string
	require.NoError(t, svc.db.QueryRow("SELECT name FROM om_projects WHERE id = $1", projectID).Scan(&project))
	removed := newProject(t, svc.db)
	var removedName string
	require.NoError(t, svc.db.QueryRow("UPDATE om_projects SET removed_at = now() WHERE id = $1 RETURNING name", removed).Scan(&removedName))
	policy := newPolicy(t, svc, "p")
	require.NoError(t, setSetting(ctx, svc, nil, &clusterID, backupPolicyKey, backupPolicyNone))
	both := ofCluster(clusterID, true, "")
	both.ProjectId = &projectID
	stale := func(scope string) error {
		return status.Error(codes.Aborted, "the backup policy of "+scope+" changed since it was read; read it again and repeat the change")
	}
	gone := func(scope string) error {
		return status.Error(codes.Aborted, scope+"; read the backup policies again and repeat the change")
	}
	noCluster := status.Error(codes.InvalidArgument, "cluster_id is not a managed cluster")
	noProject := status.Error(codes.InvalidArgument, "project_id is not a live project")

	for name, tc := range map[string]struct {
		scopes []*omv1.BackupPolicyScopeChange
		want   error
	}{
		"both ids":               {[]*omv1.BackupPolicyScopeChange{both}, status.Error(codes.InvalidArgument, "set only one of cluster_id or project_id")},
		"twice":                  {[]*omv1.BackupPolicyScopeChange{ofGlobal(true, ""), ofGlobal(false, "")}, status.Error(codes.InvalidArgument, "a scope is named twice")},
		"no cluster id":          {[]*omv1.BackupPolicyScopeChange{ofCluster("", true, "")}, noCluster},
		"an unknown cluster":     {[]*omv1.BackupPolicyScopeChange{ofCluster(uuid.NewString(), true, "")}, noCluster},
		"a released cluster":     {[]*omv1.BackupPolicyScopeChange{ofCluster(monitored, true, "")}, gone("cluster 'rs0' is not a managed cluster")},
		"a deleted project":      {[]*omv1.BackupPolicyScopeChange{ofProject(removed, true, "")}, gone("project '" + removedName + "' is not a live project")},
		"no project id":          {[]*omv1.BackupPolicyScopeChange{ofProject("", true, "")}, noProject},
		"an unknown project":     {[]*omv1.BackupPolicyScopeChange{ofProject(uuid.NewString(), true, "")}, noProject},
		"a stale global choice":  {[]*omv1.BackupPolicyScopeChange{ofGlobal(true, backupPolicyNone)}, stale("the global settings")},
		"a stale project choice": {[]*omv1.BackupPolicyScopeChange{ofProject(projectID, false, policy.GetPolicyId())}, stale("project '" + project + "'")},
		"a stale cluster choice": {[]*omv1.BackupPolicyScopeChange{ofGlobal(true, ""), ofCluster(clusterID, true, "")}, stale("cluster 'rs0'")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.CreateBackupPolicy(ctx, &omv1.CreateBackupPolicyRequest{
				Name: "refused", Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")}, Scopes: tc.scopes,
			})
			assert.Equal(t, tc.want, err)
			update := scopesUpdate(policy, tc.scopes...)
			update.Name = new("renamed")
			_, err = svc.PreviewBackupPolicyUpdate(ctx, &omv1.PreviewBackupPolicyUpdateRequest{Update: update})
			assert.Equal(t, tc.want, err)
			_, err = svc.UpdateBackupPolicy(ctx, update)
			assert.Equal(t, tc.want, err)
		})
	}
	list, err := svc.ListBackupPolicies(ctx, &omv1.ListBackupPoliciesRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetPolicies(), 1, "a refused choice creates no policy")
	assert.Equal(t, "p", list.GetPolicies()[0].GetName(), "and changes none")
	assert.Equal(t, map[string]string{clusterID: backupPolicyNone}, ownPolicies(t, svc))
}

// TestPolicyUpdateLocksTheClusterFirst has a release's lock of the cluster meet an update that takes the cluster off a policy.
func TestPolicyUpdateLocksTheClusterFirst(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	_, clusterID := projectCluster(t, svc.db)
	policy := newPolicy(t, svc, "p")
	var updated <-chan error
	require.NoError(t, svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		require.NoError(t, refuseClusterPbmWork(tx, clusterID))
		updated = startBlocked(t, func() error {
			_, err := svc.UpdateBackupPolicy(t.Context(), scopesUpdate(policy, ofCluster(clusterID, true, "")))
			return err
		})
		_, err := tx.Exec("SET LOCAL lock_timeout = '5s'")
		require.NoError(t, err)
		_, err = models.LockOmBackupPolicy(tx, policy.GetPolicyId())
		return err
	}), "the update that waits for the cluster holds no policy")
	assert.NoError(t, <-updated)
}

// TestPolicyScopesInOppositeOrder has two updates that name the same clusters in opposite order wait for one of them.
func TestPolicyScopesInOppositeOrder(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	_, one := projectCluster(t, svc.db)
	_, other := projectCluster(t, svc.db)
	first, second := newPolicy(t, svc, "first"), newPolicy(t, svc, "second")
	start := func(policy *omv1.BackupPolicy, clusters ...string) <-chan error {
		return startBlocked(t, func() error {
			_, err := svc.UpdateBackupPolicy(t.Context(), scopesUpdate(policy, ofCluster(clusters[0], true, ""), ofCluster(clusters[1], true, "")))
			return err
		})
	}
	var firstDone, secondDone <-chan error
	require.NoError(t, svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		require.NoError(t, models.LockOmSettingScope(tx.Querier, models.ClusterSettingTarget(one)))
		firstDone = start(first, one, other)
		secondDone = start(second, other, one)
		return nil
	}))
	require.NoError(t, <-firstDone)
	assert.Equal(t, status.Error(codes.Aborted, "the backup policy of cluster 'rs0' changed since it was read; read it again and repeat the change"),
		<-secondDone)
	assert.Equal(t, map[string]string{one: first.GetPolicyId(), other: first.GetPolicyId()}, ownPolicies(t, svc))
}

func TestPolicyScopesWithANewRule(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	add := func(name string, scopes ...*omv1.BackupPolicyScopeChange) {
		got, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
		require.NoError(t, err)
		update := scopesUpdate(got.GetPolicy(), scopes...)
		update.Rules = append(update.Rules, dailyRule(name))
		updated, err := c.svc.UpdateBackupPolicy(t.Context(), update)
		require.NoError(t, err)
		schedules, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
		require.NoError(t, err)
		for _, rule := range updated.GetPolicy().GetRules() {
			assert.Contains(t, schedules, rule.GetRuleId(), "the schedule of rule %s", rule.GetName())
		}
	}
	id := c.policy.GetPolicyId()
	add("beside a scope that stays as it is", ofCluster(c.clusterID, true, id))
	add("beside a scope that changes", ofCluster(c.clusterID, false, id), ofGlobal(true, ""))
}

func TestPolicyScopesHaveALimit(t *testing.T) {
	t.Parallel()
	req := &omv1.CreateBackupPolicyRequest{
		Name: "p", Rules: []*omv1.BackupPolicyRuleInput{dailyRule("daily")}, Scopes: make([]*omv1.BackupPolicyScopeChange, 5000),
	}
	require.NoError(t, req.Validate())
	req.Scopes = append(req.Scopes, ofGlobal(true, ""))
	require.EqualError(t, req.Validate(), "invalid CreateBackupPolicyRequest.Scopes: value must contain no more than 5000 item(s)")
}

func TestPolicyScopesKeepTheSchedules(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.backdate(t)
	policy, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
	require.NoError(t, err)
	id := policy.GetPolicy().GetPolicyId()
	before, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)

	update := scopesUpdate(policy.GetPolicy(), ofCluster(c.clusterID, false, id), ofGlobal(true, ""))
	_, err = c.svc.PreviewBackupPolicyUpdate(t.Context(), &omv1.PreviewBackupPolicyUpdateRequest{Update: update})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{c.clusterID: id}, ownPolicies(t, c.svc), "a preview changes no scope")
	_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"global": id}, ownPolicies(t, c.svc))
	after, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	assert.Equal(t, before[c.ruleID], after[c.ruleID], "a cluster whose policy stays the same does not begin again")
}

func TestPolicyScopesDeleteNothingUnasked(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	for n := range 3 {
		c.taken(t, time.Duration(n+1)*day, nil)
	}
	c.set(t, backupPolicyKey, backupPolicyNone)
	require.False(t, c.schedule(t).GetComparing())
	policy, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
	require.NoError(t, err)
	began := time.Now().Add(-time.Second)
	_, err = c.svc.UpdateBackupPolicy(t.Context(), scopesUpdate(policy.GetPolicy(), ofCluster(c.clusterID, true, backupPolicyNone)))
	require.NoError(t, err, "a cluster that begins to use the policy needs no digest")

	schedules, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	require.Contains(t, schedules, c.ruleID)
	assert.True(t, schedules[c.ruleID].ActiveSince.After(began), "a time that has passed is not due")
	assert.True(t, c.schedule(t).GetComparing(), "the number of old backups is not known before the clock marks them")
	c.pass(t, time.Now().Add(3*time.Second))
	assert.Empty(t, c.deletes(t))
	schedule := c.schedule(t)
	assert.False(t, schedule.GetComparing())
	assert.Equal(t, int32(3), schedule.GetUnconfirmedBackups())
	assert.Empty(t, c.runs(t))
}

func TestCheckedBackupsAreNotDeletedNow(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.keepLast(t, 3)
	oldest := c.taken(t, 3*day, nil)
	c.taken(t, 2*day, nil)
	c.taken(t, day, nil)
	check := func(age time.Duration) {
		op := insertPbmOp(t, c.svc.db, c.pbmCluster, restoreCheckKind, models.OmOperationSucceeded)
		require.NoError(t, c.svc.db.Insert(&models.OmRestoreCheck{
			OperationID: op.ID, BackupID: oldest.ID, ClusterID: c.clusterID, CapturedAt: time.Now().Add(-age), Report: []byte(`{}`),
		}))
	}
	policy, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
	require.NoError(t, err)
	update := scopesUpdate(policy.GetPolicy())
	update.Rules[0].KeepLast = new(int32(1))
	preview := func() *omv1.BackupPolicyDeletions {
		resp, err := c.svc.PreviewBackupPolicyUpdate(t.Context(), &omv1.PreviewBackupPolicyUpdateRequest{Update: update})
		require.NoError(t, err)
		require.Len(t, resp.GetClusters(), 1)
		return resp.GetClusters()[0]
	}
	check(61 * time.Minute)
	assert.Zero(t, preview().GetBackupsChecked(), "a restore needs another check by now")
	check(59 * time.Minute)
	assert.Equal(t, int32(2), preview().GetBackupsNow())
	assert.Equal(t, int32(1), preview().GetBackupsChecked())

	c.keepLast(t, 1)
	c.judgeAgain(t)
	c.pass(t, time.Now().Add(3*time.Second))
	schedule := c.schedule(t)
	assert.Equal(t, int32(2), schedule.GetUnconfirmedNow())
	assert.Equal(t, int32(1), schedule.GetUnconfirmedChecked())
}

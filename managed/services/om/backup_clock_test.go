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
	"errors"
	"fmt"
	"maps"
	"slices"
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
	"github.com/percona/pmm/managed/services/om/duetime"
)

// clockTest is a cluster that can be backed up, with a policy whose daily rule was due two hours ago.
type clockTest struct {
	configureFixture

	facts  map[string]any
	policy *omv1.BackupPolicy
	ruleID string
	// due is when the rule was due last.
	due time.Time
}

// cronAt returns the daily cron expression, in UTC, of a time.
func cronAt(at time.Time) string { return fmt.Sprintf("%d %d * * *", at.Minute(), at.Hour()) }

// newClockTest returns the cluster with the policy, not yet assigned to it.
func newClockTest(t *testing.T) *clockTest {
	t.Helper()
	f, facts := readyFixture(t, parallelTestDB(t))
	registerBackupKinds(t, f.svc)
	c := &clockTest{configureFixture: f, facts: facts, due: time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Minute)}
	resp, err := f.svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{
		Name: "p", Rules: []*omv1.BackupPolicyRuleInput{{Name: "daily", Cron: cronAt(c.due), TimeZone: "UTC", KeepLast: new(int32(7))}},
	})
	require.NoError(t, err)
	c.policy, c.ruleID = resp.GetPolicy(), resp.GetPolicy().GetRules()[0].GetRuleId()
	return c
}

func registerBackupKinds(t *testing.T, svc *Service) {
	t.Helper()
	svc.operationRegistry = NewOperationRegistry()
	for _, kind := range []OperationKind{BackupRunKind(), BackupDeleteKind(), PbmConfigureKind(svc.settingsRegistry)} {
		require.NoError(t, svc.operationRegistry.Register(kind))
	}
}

// newAssignedClockTest returns the cluster with the policy assigned to it a day ago.
func newAssignedClockTest(t *testing.T) *clockTest {
	t.Helper()
	c := newClockTest(t)
	c.set(t, backupPolicyKey, c.policy.GetPolicyId())
	c.backdate(t)
	return c
}

// set writes a setting of the cluster.
func (c *clockTest) set(t *testing.T, key string, value any) {
	t.Helper()
	require.NoError(t, setSetting(t.Context(), c.svc, nil, &c.clusterID, key, value))
}

// backdate makes every change of a schedule so far a day older.
func (c *clockTest) backdate(t *testing.T) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET active_since = active_since - interval '1 day'")
	require.NoError(t, err)
	_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = schedule_since - interval '1 day'")
	require.NoError(t, err)
}

// pass does what a PMM that was just started does at a time.
func (c *clockTest) pass(t *testing.T, at time.Time) {
	t.Helper()
	clock := newBackupClock(c.svc)
	clock.now = func() time.Time { return at }
	clock.pass(t.Context())
}

// runs returns the cluster's scheduled backups, the latest due first.
func (c *clockTest) runs(t *testing.T) []*omv1.ScheduledBackup {
	t.Helper()
	resp, err := c.svc.ListScheduledBackups(t.Context(), &omv1.ListScheduledBackupsRequest{ClusterId: c.clusterID})
	require.NoError(t, err)
	return resp.GetScheduledBackups()
}

// onlyRun returns the cluster's one scheduled backup in the state.
func (c *clockTest) onlyRun(t *testing.T, state omv1.ScheduledBackupState) *omv1.ScheduledBackup {
	t.Helper()
	runs := c.runs(t)
	require.Len(t, runs, 1)
	require.Equal(t, state, runs[0].GetState(), runs[0].String())
	return runs[0]
}

// backups returns how many backup operations the cluster has had.
func (c *clockTest) backups(t *testing.T) int {
	t.Helper()
	n, err := c.svc.db.Count(models.OmOperationTable, "WHERE cluster_id = $1 AND kind = $2", c.clusterID, backupRunKind)
	require.NoError(t, err)
	return n
}

func (c *clockTest) setStatus(t *testing.T, operationID string, to models.OmOperationStatus) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_operations SET status = $1 WHERE id = $2", to, operationID)
	require.NoError(t, err)
}

// renameNodes makes room for another cluster's nodes and services, which every fixture names and addresses alike.
func renameNodes(t *testing.T, db *reform.DB) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	_, err := db.Exec("UPDATE nodes SET node_name = node_name || $1, address = address || $1 WHERE node_name LIKE 'pbm-_-node'", suffix)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE services SET service_name = service_name || $1 WHERE service_name LIKE 'pbm-_'", suffix)
	require.NoError(t, err)
}

// newClockClusters returns clusters whose shared policy was due an hour ago, and the reader of their facts.
func newClockClusters(t *testing.T, n int) (*clockTest, *fakeFactReader) {
	t.Helper()
	db := parallelTestDB(t)
	reader := &fakeFactReader{facts: map[string]map[string]any{}, errs: map[string]error{}}
	c := &clockTest{}
	for range n {
		f := newConfigureFixture(t, db, defaultPBMVersion)
		renameNodes(t, db)
		storage := cloneStorage(hostStorageProto)
		storage.S3.Bucket = "bucket-" + uuid.NewString()[:8]
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
			backupStorageKey: storageJSON(t, storage), backupEnabledKey: "true",
		})
		f.applied(t)
		reader.facts[f.clusterID] = map[string]any{}
		c.svc = f.svc
	}
	c.svc.pbmFactReader = reader
	registerBackupKinds(t, c.svc)
	policy, err := c.svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{
		Name: "p", Rules: []*omv1.BackupPolicyRuleInput{
			{Name: "daily", Cron: cronAt(time.Now().UTC().Add(-time.Hour)), TimeZone: "UTC", KeepLast: new(int32(7))},
		},
	})
	require.NoError(t, err)
	require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupPolicyKey, policy.GetPolicy().GetPolicyId()))
	c.backdate(t)
	c.judged(t)
	return c, reader
}

// startWaiting starts the run as a clock would that read it a moment before.
func (c *clockTest) startWaiting(t *testing.T, run *models.OmBackupScheduleRun) error {
	t.Helper()
	_, err := c.svc.startBackup(asService(t.Context()), c.clusterID, backupStart{ruleID: run.RuleID, run: run, now: models.Now})
	return err
}

// waiting returns the run that waits.
func (c *clockTest) waiting(t *testing.T) *models.OmBackupScheduleRun {
	t.Helper()
	waiting, err := models.ListWaitingOmBackupRuns(c.svc.db.Querier)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	return waiting[0]
}

// readAt sets when PBM was read last.
func (c *clockTest) readAt(at time.Time) {
	c.facts[factPbmClusterReadAt] = at.UTC().Format(time.RFC3339Nano)
}

// reached records that the operation has had the step, which failed.
func (c *clockTest) reached(t *testing.T, operationID, step string) {
	t.Helper()
	op := &models.OmOperation{ID: operationID, Params: encodeJSON(pbmParams{ReplicaSetID: c.replicaSetID})}
	insertStepResult(t, c.svc.db, op, step, models.OmStepFailed, pbmStepRef{})
}

// failed records a failed backup or delete that is still open.
func (c *clockTest) failed(t *testing.T, kind string) *models.OmOperation {
	t.Helper()
	failed := insertPbmOp(t, c.svc.db, c.pbmCluster, kind, models.OmOperationFailed)
	if kind == backupDeleteKind {
		backup := insertBackup(t, c.svc.db, c.clusterID, testBackupName, func(backup *models.OmBackup) { backup.DeleteOperationID = &failed.ID })
		_, err := c.svc.db.Exec("UPDATE om_operations SET params = params || jsonb_build_object('delete', $1::jsonb) WHERE id = $2",
			encodeJSON(backupDeleteParams{BackupID: backup.ID, Name: backup.Name}), failed.ID)
		require.NoError(t, err)
	}
	return failed
}

// hookedReader calls a function before each read of a cluster or member.
type hookedReader struct {
	factObservationReader

	before func(ctx context.Context, subjectKey string) error
}

func (r hookedReader) Observation(ctx context.Context, subjectKind, subjectKey, profile string) (map[string]any, time.Time, error) {
	err := r.before(ctx, subjectKey)
	if err != nil {
		return nil, time.Time{}, err
	}
	return r.factObservationReader.Observation(ctx, subjectKind, subjectKey, profile)
}

const (
	runWaiting = omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_WAITING
	runStarted = omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_STARTED
	runSkipped = omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_SKIPPED
	runMissed  = omv1.ScheduledBackupState_SCHEDULED_BACKUP_STATE_MISSED
)

func TestBackupClockStartsALateBackupOnce(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	c.pass(t, time.Now())
	run := c.onlyRun(t, runStarted)
	assert.Equal(t, c.due, run.GetDueAt().AsTime())
	assert.Equal(t, c.due.Add(4*time.Hour), run.GetStartBy().AsTime())
	assert.Equal(t, "daily", run.GetRuleName())
	assert.Equal(t, "checking", run.GetOperationStatus())
	assert.Empty(t, run.GetReason())

	op, _, err := getOperation(c.svc.db.Querier, run.GetOperationId())
	require.NoError(t, err)
	assert.Equal(t, models.OmTriggerSchedule, op.Trigger)
	assert.JSONEq(t, `{"actor":"schedule"}`, string(op.Principal))
	assert.Equal(t, c.ruleID, pbmParamsOf(op).Run.RuleID)

	c.pass(t, time.Now())
	c.onlyRun(t, runStarted)
	assert.Equal(t, 1, c.backups(t))
}

// TestBackupClockCountsFromTheSwitch switches a schedule on in each way there is, two hours after its rule was due.
func TestBackupClockCountsFromTheSwitch(t *testing.T) {
	t.Parallel()
	policyUpdate := func(c *clockTest, enabled, ruleEnabled bool) *omv1.UpdateBackupPolicyRequest {
		rule := ruleInput(c.policy.GetRules()[0])
		rule.Enabled = &ruleEnabled
		return &omv1.UpdateBackupPolicyRequest{
			PolicyId: c.policy.GetPolicyId(), Version: c.policy.GetVersion(), Enabled: &enabled, Rules: []*omv1.BackupPolicyRuleInput{rule},
		}
	}
	update := func(t *testing.T, c *clockTest, req *omv1.UpdateBackupPolicyRequest) {
		t.Helper()
		resp, err := c.svc.UpdateBackupPolicy(t.Context(), req)
		require.NoError(t, err)
		c.policy = resp.GetPolicy()
	}
	config := func(t *testing.T, c *clockTest, change func(*models.AcceptedState)) {
		t.Helper()
		require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			state, err := currentAcceptedState(tx.Querier, c.clusterID)
			if err != nil {
				return err
			}
			change(state)
			encoded, err := models.MarshalAcceptedState(state)
			if err != nil {
				return err
			}
			_, err = models.AppendClusterState(tx, c.clusterID, models.AcceptedStateSchemaVersion, encoded, c.creatorID(t, c.svc.db))
			return err
		}))
	}
	for name, tc := range map[string]struct {
		off, on func(t *testing.T, c *clockTest)
	}{
		"the policy is assigned": {
			off: func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPolicyKey, backupPolicyNone) },
			on:  func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPolicyKey, c.policy.GetPolicyId()) },
		},
		"a pause ends": {
			off: func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPausedKey, true) },
			on:  func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPausedKey, false) },
		},
		"backup is enabled": {
			off: func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupEnabledKey, false) },
			on:  func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupEnabledKey, true) },
		},
		"backup is allowed": {
			off: func(t *testing.T, c *clockTest) {
				t.Helper()
				require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupAllowedKey, false))
			},
			on: func(t *testing.T, c *clockTest) {
				t.Helper()
				require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupAllowedKey, true))
			},
		},
		"the cluster's own value goes and it inherits the policy": {
			off: func(t *testing.T, c *clockTest) {
				t.Helper()
				require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupPolicyKey, c.policy.GetPolicyId()))
				c.set(t, backupPolicyKey, backupPolicyNone)
			},
			on: func(t *testing.T, c *clockTest) {
				t.Helper()
				_, err := c.svc.DeleteSettingOverride(t.Context(), &omv1.DeleteSettingOverrideRequest{ClusterId: &c.clusterID, Key: backupPolicyKey})
				require.NoError(t, err)
			},
		},
		"the policy is switched on": {
			off: func(t *testing.T, c *clockTest) { t.Helper(); update(t, c, policyUpdate(c, false, true)) },
			on:  func(t *testing.T, c *clockTest) { t.Helper(); update(t, c, policyUpdate(c, true, true)) },
		},
		"the rule is switched on": {
			off: func(t *testing.T, c *clockTest) { t.Helper(); update(t, c, policyUpdate(c, true, false)) },
			on:  func(t *testing.T, c *clockTest) { t.Helper(); update(t, c, policyUpdate(c, true, true)) },
		},
		"backup settings are applied for the first time": {
			off: func(t *testing.T, c *clockTest) {
				t.Helper()
				config(t, c, func(state *models.AcceptedState) { state.Backup.Config = nil })
				c.pass(t, c.due.Add(-time.Hour))
			},
			on: func(t *testing.T, c *clockTest) {
				t.Helper()
				kind, _ := c.svc.operationRegistry.Kind(pbmConfigureKind)
				resp, err := c.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: c.clusterID})
				require.NoError(t, err)
				op, _, err := getOperation(c.svc.db.Querier, resp.GetOperationId())
				require.NoError(t, err)
				require.NoError(t, c.confirm(t, op))
				runHook(t, c.svc.db, kind.OnSucceeded, op)
				c.setStatus(t, op.ID, models.OmOperationSucceeded)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			tc.off(t, c)
			schedules, err := models.ListOmBackupSchedules(c.svc.db.Querier)
			require.NoError(t, err)
			require.Empty(t, schedules)
			c.pass(t, time.Now())
			require.Empty(t, c.runs(t), "nothing is due while the schedule is off")

			tc.on(t, c)
			schedules, err = models.ListOmBackupSchedules(c.svc.db.Querier)
			require.NoError(t, err)
			require.Len(t, schedules, 1, "the change itself stores the time")
			assert.WithinDuration(t, time.Now(), schedules[0].ActiveSince, time.Minute)

			// Only the schedule's own time may stop the backup that was due before the change.
			_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = now() - interval '2 days'")
			require.NoError(t, err)
			c.pass(t, time.Now())
			require.Empty(t, c.runs(t))

			c.pass(t, c.due.AddDate(0, 0, 1).Add(time.Minute))
			assert.Equal(t, c.due.AddDate(0, 0, 1), c.runs(t)[0].GetDueAt().AsTime())
		})
	}

	t.Run("a cluster that joins a project counts from the next pass", func(t *testing.T) {
		t.Parallel()
		c := newClockTest(t)
		projectID := newProject(t, c.svc.db)
		require.NoError(t, setSetting(t.Context(), c.svc, &projectID, nil, backupPolicyKey, c.policy.GetPolicyId()))
		_, err := c.svc.db.Exec("UPDATE om_clusters SET project_id = $1 WHERE id = $2", projectID, c.clusterID)
		require.NoError(t, err)
		_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = now() - interval '2 days'")
		require.NoError(t, err)
		c.pass(t, time.Now())
		require.Empty(t, c.runs(t))
		c.pass(t, c.due.AddDate(0, 0, 1))
		require.Len(t, c.runs(t), 1)
	})

	t.Run("a changed schedule counts from the change, and the same settings again change nothing", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.set(t, backupPolicyKey, c.policy.GetPolicyId())
		c.set(t, backupPausedKey, false)
		rule := ruleInput(c.policy.GetRules()[0])
		rule.Cron = cronAt(c.due.Add(time.Hour))
		update(t, c, &omv1.UpdateBackupPolicyRequest{
			PolicyId: c.policy.GetPolicyId(), Version: c.policy.GetVersion(), Rules: []*omv1.BackupPolicyRuleInput{rule},
		})
		schedules, err := models.ListOmBackupSchedules(c.svc.db.Querier)
		require.NoError(t, err)
		require.Len(t, schedules, 1)
		assert.WithinDuration(t, time.Now().AddDate(0, 0, -1), schedules[0].ActiveSince, time.Minute)
		c.pass(t, time.Now())
		assert.Empty(t, c.runs(t))
	})
}

func TestBackupClockWaits(t *testing.T) {
	t.Parallel()
	t.Run("a busy cluster is told, then skipped with the reason", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		busy := insertPbmOp(t, c.svc.db, c.pbmCluster, pbmConfigureKind, models.OmOperationFailed)
		c.pass(t, time.Now())
		run := c.onlyRun(t, runWaiting)
		assert.Equal(t, "not_ready", run.GetReason())
		assert.Equal(t, "cluster "+c.clusterID+": pbm.configure operation "+busy.ID+" failed and is still open; end it first", run.GetDetail())

		c.pass(t, run.GetStartBy().AsTime())
		skipped := c.onlyRun(t, runSkipped)
		assert.Equal(t, run.GetReason(), skipped.GetReason())
		assert.Equal(t, run.GetDetail(), skipped.GetDetail())
		assert.Zero(t, c.backups(t))
		failed, _, err := getOperation(c.svc.db.Querier, busy.ID)
		require.NoError(t, err)
		assert.Equal(t, models.OmOperationFailed, failed.Status)
	})

	t.Run("it starts once the cluster is ready", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		assert.Equal(t, "PBM on cluster "+c.clusterID+" is running a backup", c.onlyRun(t, runWaiting).GetDetail())
		delete(c.facts, factPbmClusterRunning)
		c.pass(t, time.Now())
		run := c.onlyRun(t, runStarted)
		assert.Empty(t, run.GetReason())
		assert.Empty(t, run.GetDetail())
	})

	t.Run("one that waited while the schedule was switched off is over", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		c.set(t, backupPausedKey, true)
		c.set(t, backupPausedKey, false)
		delete(c.facts, factPbmClusterRunning)
		c.pass(t, time.Now())
		run := c.onlyRun(t, runSkipped)
		assert.Equal(t, "schedule_changed", run.GetReason())
		assert.Equal(t, "the schedule was changed before the backup could start", run.GetDetail())
	})

	t.Run("one that waits is over with a pause", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		c.set(t, backupPausedKey, true)
		waiting, err := models.ListWaitingOmBackupRuns(c.svc.db.Querier)
		require.NoError(t, err)
		require.Len(t, waiting, 1)
		delete(c.facts, factPbmClusterRunning)
		require.ErrorIs(t, c.startWaiting(t, waiting[0]), errBackupRunEnded, "a pause just before the start wins")
		c.set(t, backupPausedKey, false)
		require.ErrorIs(t, c.startWaiting(t, waiting[0]), errBackupRunEnded, "one that ended again counts from its end")
		c.set(t, backupPausedKey, true)
		assert.Zero(t, c.backups(t))
		c.pass(t, time.Now())
		run := c.onlyRun(t, runSkipped)
		assert.Equal(t, "schedule_off", run.GetReason())
		assert.Equal(t, "the schedule was switched off before the backup could start", run.GetDetail())
	})

	t.Run("one whose rule got other due times just before the start is over", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		run := c.waiting(t)
		delete(c.facts, factPbmClusterRunning)
		c.reschedule(t)
		require.ErrorIs(t, c.startWaiting(t, run), errBackupRunEnded)
		assert.Zero(t, c.backups(t))
	})

	for name, tc := range map[string]struct {
		change func(t *testing.T, c *clockTest)
		detail func(c *clockTest) string
	}{
		"a partly restored cluster": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				require.NoError(t, raiseOnCluster(c.svc.db.Querier, c.clusterID, AttentionRestoreIncomplete, time.Now()))
			},
			detail: func(*clockTest) string {
				return "The cluster is only partly restored. Restore a backup, or mark it as repaired"
			},
		},
		"an open restore": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				insertPbmOp(t, c.svc.db, c.pbmCluster, restoreRunKind, models.OmOperationRunning)
			},
			detail: func(c *clockTest) string {
				var id string
				require.NoError(t, c.svc.db.QueryRow("SELECT id FROM om_operations WHERE kind = $1", restoreRunKind).Scan(&id))
				return "cluster " + c.clusterID + " is busy with restore.run operation " + id
			},
		},
		"a storage path that another cluster has too": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				recordLocation(t, c.svc.db, newOtherCluster(t, c.svc.db, "orders", models.OmClusterManaged), s3Location(hostStorageProto.S3.Bucket, ""), false)
			},
			detail: func(*clockTest) string {
				return "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses"
			},
		},
	} {
		t.Run("not while there is "+name, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			tc.change(t, c)
			c.pass(t, time.Now())
			run := c.onlyRun(t, runWaiting)
			assert.Equal(t, "not_ready", run.GetReason())
			assert.Equal(t, tc.detail(c), run.GetDetail())
			assert.Zero(t, c.backups(t))
		})
	}

	t.Run("a start limit that passes while PMM Extensions answers ends the run", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		at := time.Now()
		clock := newBackupClock(c.svc)
		clock.now = func() time.Time { return at }
		c.svc.pbmFactReader = hookedReader{c.svc.pbmFactReader, func(context.Context, string) error {
			at = c.due.Add(4 * time.Hour)
			return nil
		}}
		clock.pass(t.Context())
		c.onlyRun(t, runWaiting)
		assert.Zero(t, c.backups(t))
		clock.pass(t.Context())
		c.onlyRun(t, runMissed)
	})

	t.Run("a due time that PMM never tried is missed", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.pass(t, c.due.Add(4*time.Hour))
		run := c.onlyRun(t, runMissed)
		assert.Equal(t, "not_tried", run.GetReason())
		assert.Equal(t, "PMM did not try to start the backup before its start limit passed", run.GetDetail())
		assert.Zero(t, c.backups(t))
	})
}

// reschedule gives the policy's rule other due times.
func (c *clockTest) reschedule(t *testing.T) {
	t.Helper()
	rule := ruleInput(c.policy.GetRules()[0])
	rule.Cron = cronAt(c.due.Add(time.Hour))
	_, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
		PolicyId: c.policy.GetPolicyId(), Version: c.policy.GetVersion(), Rules: []*omv1.BackupPolicyRuleInput{rule},
	})
	require.NoError(t, err)
}

func TestBackupClockWithoutAnswers(t *testing.T) {
	t.Parallel()
	reasons := func(t *testing.T, c *clockTest) []string {
		t.Helper()
		waiting, err := models.ListWaitingOmBackupRuns(c.svc.db.Querier)
		require.NoError(t, err)
		out := make([]string, len(waiting))
		for i, run := range waiting {
			out[i] = run.Reason + ": " + run.Detail
		}
		return out
	}
	const unavailable = "unavailable: PMM Extensions did not answer"

	t.Run("it asks for one cluster at a time, another one each pass", func(t *testing.T) {
		t.Parallel()
		c, reader := newClockClusters(t, 3)
		var asked []string
		c.svc.pbmFactReader = hookedReader{reader, func(_ context.Context, key string) error {
			asked = append(asked, key)
			return status.Error(codes.Unavailable, "no answer")
		}}
		clock := newBackupClock(c.svc)
		for n := range 4 {
			clock.pass(t.Context())
			require.Len(t, asked, n+1)
			assert.Equal(t, []string{unavailable, unavailable, unavailable}, reasons(t, c))
		}
		assert.ElementsMatch(t, asked[1:], slices.Collect(maps.Keys(reader.facts)))
		assert.Equal(t, asked[0], asked[3])

		// One cluster that never gets an answer does not hold the others back.
		c.svc.pbmFactReader = hookedReader{reader, func(_ context.Context, key string) error {
			if key == asked[1] {
				return status.Error(codes.Unavailable, "no answer")
			}
			return nil
		}}
		clock.pass(t.Context())
		clock.pass(t.Context())
		assert.Equal(t, []string{unavailable}, reasons(t, c))
	})

	t.Run("it stops when the answers take too long", func(t *testing.T) {
		t.Parallel()
		c, reader := newClockClusters(t, 2)
		asked := 0
		c.svc.pbmFactReader = hookedReader{reader, func(ctx context.Context, _ string) error {
			asked++
			<-ctx.Done()
			return ctx.Err()
		}}
		clock := newBackupClock(c.svc)
		clock.startsFor = 50 * time.Millisecond
		clock.pass(t.Context())
		assert.Equal(t, 1, asked)
		assert.ElementsMatch(t, []string{"out_of_time: PMM ran out of time for this pass", ": "}, reasons(t, c))
	})

	t.Run("a cluster that is refused slowly does not hold up another one", func(t *testing.T) {
		t.Parallel()
		c, reader := newClockClusters(t, 2)
		for _, facts := range reader.facts {
			facts[factPbmClusterState], facts[factPbmClusterReadAt] = pbmStateRead, time.Now().UTC().Format(time.RFC3339Nano)
		}
		slow := ""
		c.svc.pbmFactReader = hookedReader{reader, func(ctx context.Context, key string) error {
			if slow == "" {
				slow = key
				reader.facts[key][factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
			}
			if key == slow {
				<-ctx.Done()
			}
			return nil
		}}
		clock := newBackupClock(c.svc)
		clock.startsFor = 3 * time.Second
		clock.pass(t.Context())
		assert.Len(t, reasons(t, c), 2)
		clock.pass(t.Context())
		waiting := c.waiting(t)
		assert.Equal(t, slow, waiting.ClusterID)
		assert.NotEmpty(t, waiting.Reason)
	})

	t.Run("it stops when it no longer leads", func(t *testing.T) {
		t.Parallel()
		c, reader := newClockClusters(t, 2)
		leads := true
		c.svc.pbmFactReader = hookedReader{reader, func(context.Context, string) error {
			leads = false
			return nil
		}}
		clock := newBackupClock(c.svc)
		clock.leads = func() bool { return leads }
		clock.pass(t.Context())
		assert.Len(t, reasons(t, c), 1)
	})
}

func TestRunBackupKeepsTheStatusOfARead(t *testing.T) {
	t.Parallel()
	f, _ := readyFixture(t, parallelTestDB(t))
	reader := f.svc.pbmFactReader
	for failing := 1; ; failing++ {
		reads := 0
		f.svc.pbmFactReader = hookedReader{reader, func(context.Context, string) error {
			reads++
			if reads == failing {
				return status.Error(codes.Unavailable, "no answer")
			}
			return nil
		}}
		_, err := f.runBackup(t)
		if reads < failing {
			require.NoError(t, err)
			assert.Greater(t, failing, 3)
			return
		}
		assert.Equal(t, codes.Unavailable, status.Code(err), "read %d", failing)
	}
}

func TestBackupClockEndsFailedBackups(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		kind, step string
		notRead    func(c *clockTest)
	}{
		"a backup, PBM was read before it failed": {
			kind: backupRunKind, step: backupStartStep, notRead: func(c *clockTest) { c.readAt(time.Now().Add(-time.Minute)) },
		},
		"a backup, the read is stale": {
			kind: backupRunKind, step: backupStartStep, notRead: func(c *clockTest) { c.readAt(time.Now().Add(-pbmStaleAfter - time.Minute)) },
		},
		"a backup, PBM was not read": {
			kind: backupRunKind, step: backupStartStep, notRead: func(c *clockTest) { c.facts[factPbmClusterState] = "unread" },
		},
		"a delete, PBM was read before it failed": {
			kind: backupDeleteKind, step: backupDeleteStep, notRead: func(c *clockTest) { c.readAt(time.Now().Add(-time.Minute)) },
		},
	} {
		t.Run("waits until PBM was seen idle after "+name, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			failed := c.failed(t, tc.kind)
			c.reached(t, failed.ID, tc.step)
			tc.notRead(c)
			c.pass(t, time.Now())
			run := c.onlyRun(t, runWaiting)
			assert.Equal(t, "pbm_not_read", run.GetReason())
			assert.Equal(t, "cluster "+c.clusterID+": "+tc.kind+" operation "+failed.ID+" failed but may still run in PBM, and PMM has not seen "+
				"PBM idle since; wait for the next read, or abandon it", run.GetDetail())
			op, _, err := getOperation(c.svc.db.Querier, failed.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationFailed, op.Status)

			c.facts[factPbmClusterState] = pbmStateRead
			c.readAt(time.Now().Add(time.Second))
			c.pass(t, time.Now())
			c.onlyRun(t, runStarted)
			op, _, err = getOperation(c.svc.db.Querier, failed.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationAbandoned, op.Status)
		})
	}

	t.Run("not while the lock of a restore from PMM that died is there, and says what to do", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		insertRestoreRow(t, c.svc.db, c.pbmCluster, models.OmRestoreLost, restoreProgress{})
		c.facts[factPbmClusterRunning] = map[string]any{"type": "restore", "name": testBackupName, "stalled": true}
		c.readAt(time.Now().Add(time.Second))
		c.pass(t, time.Now())
		assert.Equal(t, "cluster "+c.clusterID+": a restore gave no sign of life in PBM, so the cluster may be only partly restored; "+
			abandonOpenText+lookYourselfText, c.onlyRun(t, runWaiting).GetDetail())
	})

	t.Run("a delete that stalled, once it may have reached PBM", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		failed := c.failed(t, backupDeleteKind)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "delete", "stalled": true}
		c.readAt(time.Now().Add(time.Second))
		c.pass(t, time.Now())
		run := c.onlyRun(t, runWaiting)
		assert.Equal(t, "cluster "+c.clusterID+": "+deleteStalledText+abandonOpenText+applyAgainText, run.GetDetail(), "it can only be a delete by hand")

		op := &models.OmOperation{ID: failed.ID, Params: encodeJSON(pbmParams{ReplicaSetID: c.replicaSetID})}
		insertStepResult(t, c.svc.db, op, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
		c.pass(t, time.Now())
		c.onlyRun(t, runStarted)
		op, _, err := getOperation(c.svc.db.Querier, failed.ID)
		require.NoError(t, err)
		assert.Equal(t, models.OmOperationAbandoned, op.Status)
	})

	for _, kind := range []string{backupRunKind, backupDeleteKind} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			failed := c.failed(t, kind)
			require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return acquireLocks(tx.Querier, failed.ID, pbmLockSet(failed))
			}))

			c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
			c.pass(t, time.Now())
			c.onlyRun(t, runWaiting)
			op, _, err := getOperation(c.svc.db.Querier, failed.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationFailed, op.Status, "nothing ends while the new backup cannot start")

			delete(c.facts, factPbmClusterRunning)
			c.pass(t, time.Now())
			run := c.onlyRun(t, runStarted)
			op, _, err = getOperation(c.svc.db.Querier, failed.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationAbandoned, op.Status)
			assert.Equal(t, run.GetOperationId(), *op.SupersededBy)
			var locks int
			require.NoError(t, c.svc.db.QueryRow("SELECT count(*) FROM om_locks WHERE operation_id = $1", failed.ID).Scan(&locks))
			assert.Zero(t, locks)
		})
	}
}

func TestBackupClockTriesAgain(t *testing.T) {
	t.Parallel()
	failedStart := func(t *testing.T) (*clockTest, string) {
		t.Helper()
		c := newAssignedClockTest(t)
		c.pass(t, time.Now())
		id := c.onlyRun(t, runStarted).GetOperationId()
		c.setStatus(t, id, models.OmOperationFailed)
		return c, id
	}

	t.Run("half an hour after an operation that failed before the backup began", func(t *testing.T) {
		t.Parallel()
		c, id := failedStart(t)
		c.pass(t, time.Now().Add(29*time.Minute))
		assert.Equal(t, id, c.onlyRun(t, runStarted).GetOperationId())
		c.pass(t, time.Now().Add(31*time.Minute))
		assert.NotEqual(t, id, c.onlyRun(t, runStarted).GetOperationId())
		assert.Equal(t, 2, c.backups(t))
	})

	for name, change := range map[string]func(t *testing.T, c *clockTest, id string){
		"not once the backup may have begun": func(t *testing.T, c *clockTest, id string) {
			t.Helper()
			op, _, err := getOperation(c.svc.db.Querier, id)
			require.NoError(t, err)
			insertStepResult(t, c.svc.db, op, backupStartStep, models.OmStepFailed, pbmStepRef{})
		},
		"not once a person abandoned it": func(t *testing.T, c *clockTest, id string) {
			t.Helper()
			c.setStatus(t, id, models.OmOperationAbandoned)
		},
		"not once the rule got other due times": func(t *testing.T, c *clockTest, _ string) {
			t.Helper()
			c.reschedule(t)
		},
		"not once the schedule was started anew": func(t *testing.T, c *clockTest, _ string) {
			t.Helper()
			c.set(t, backupPausedKey, true)
			c.set(t, backupPausedKey, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, id := failedStart(t)
			change(t, c, id)
			c.pass(t, time.Now().Add(31*time.Minute))
			assert.Equal(t, id, c.onlyRun(t, runStarted).GetOperationId())
			assert.Equal(t, 1, c.backups(t))
		})
	}
}

// TestBackupClockGivesWayToAPerson has a person decide on the failed operation of a run that waits for its next try.
func TestBackupClockGivesWayToAPerson(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status models.OmOperationStatus
		began  bool
		// busy says that the operation itself keeps another one from starting.
		busy bool
	}{
		"resumed it":                                  {status: models.OmOperationRunning, busy: true},
		"resumed it and it succeeded":                 {status: models.OmOperationSucceeded, began: true},
		"resumed it and it failed with a backup sent": {status: models.OmOperationFailed, began: true},
		"abandoned it":                                {status: models.OmOperationAbandoned},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			c.pass(t, time.Now())
			id := c.onlyRun(t, runStarted).GetOperationId()
			c.setStatus(t, id, models.OmOperationFailed)
			c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
			c.pass(t, time.Now().Add(31*time.Minute))
			c.onlyRun(t, runWaiting)
			run := c.waiting(t)
			delete(c.facts, factPbmClusterRunning)

			c.setStatus(t, id, tc.status)
			if tc.began {
				c.reached(t, id, backupStartStep)
			}
			c.readAt(time.Now().Add(time.Second))
			err := c.startWaiting(t, run)
			if tc.busy {
				assertStatus(t, err, codes.FailedPrecondition, "cluster "+c.clusterID+" is busy with backup.run operation "+id)
			} else {
				require.ErrorIs(t, err, errBackupRunEnded)
			}
			assert.Equal(t, 1, c.backups(t))

			c.pass(t, time.Now().Add(62*time.Minute))
			given := c.onlyRun(t, runStarted)
			assert.Equal(t, id, given.GetOperationId())
			assert.Empty(t, given.GetReason())
			assert.Empty(t, given.GetDetail())
			assert.Equal(t, 1, c.backups(t))
		})
	}
}

// newTwoRulesTest returns the cluster with a second rule, weekly, that was due at the same time as the daily one.
func newTwoRulesTest(t *testing.T) *clockTest {
	t.Helper()
	c := newClockTest(t)
	weekly := fmt.Sprintf("%d %d * * %d", c.due.Minute(), c.due.Hour(), c.due.Weekday())
	resp, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
		PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{
			ruleInput(c.policy.GetRules()[0]), {Name: "weekly", Cron: weekly, TimeZone: "UTC", KeepLast: new(int32(4))},
		},
	})
	require.NoError(t, err)
	c.set(t, backupPolicyKey, resp.GetPolicy().GetPolicyId())
	c.backdate(t)
	return c
}

// byRule returns the cluster's scheduled backups by the name of their rule, of which each has one.
func (c *clockTest) byRule(t *testing.T) map[string]*omv1.ScheduledBackup {
	t.Helper()
	runs := map[string]*omv1.ScheduledBackup{}
	for _, run := range c.runs(t) {
		require.Nil(t, runs[run.GetRuleName()])
		runs[run.GetRuleName()] = run
	}
	return runs
}

func TestBackupClockOrder(t *testing.T) {
	t.Parallel()
	t.Run("a failed attempt that another rule's backup ends is tried again after it", func(t *testing.T) {
		t.Parallel()
		c := newTwoRulesTest(t)
		c.pass(t, time.Now())
		weekly := c.byRule(t)["weekly"].GetOperationId()
		c.setStatus(t, weekly, models.OmOperationFailed)
		c.pass(t, time.Now())
		runs := c.byRule(t)
		assert.Equal(t, runStarted, runs["daily"].GetState())
		assert.Equal(t, runWaiting, runs["weekly"].GetState())
		assert.Equal(t, "attempt_failed", runs["weekly"].GetReason())
		assert.Equal(t, "its operation failed before the backup began", runs["weekly"].GetDetail())
		assert.Equal(t, "abandoned", runs["weekly"].GetOperationStatus())

		c.setStatus(t, runs["daily"].GetOperationId(), models.OmOperationFailed)
		c.pass(t, time.Now().Add(29*time.Minute))
		assert.Equal(t, 2, c.backups(t), "two rules whose backups fail do not take turns without a break")
		c.pass(t, time.Now().Add(31*time.Minute))
		runs = c.byRule(t)
		assert.Equal(t, runStarted, runs["weekly"].GetState())
		assert.NotEqual(t, weekly, runs["weekly"].GetOperationId())
		assert.Equal(t, 3, c.backups(t))
	})

	t.Run("a failed attempt that began its backup is not tried again after another rule's", func(t *testing.T) {
		t.Parallel()
		c := newTwoRulesTest(t)
		c.pass(t, time.Now())
		weekly := c.byRule(t)["weekly"].GetOperationId()
		c.setStatus(t, weekly, models.OmOperationFailed)
		c.reached(t, weekly, backupStartStep)
		c.readAt(time.Now().Add(time.Second))
		c.pass(t, time.Now())
		runs := c.byRule(t)
		assert.Equal(t, runStarted, runs["daily"].GetState())
		assert.Equal(t, runStarted, runs["weekly"].GetState())
		assert.Equal(t, weekly, runs["weekly"].GetOperationId())
	})

	t.Run("the rule that is due less often goes first and the other waits for it", func(t *testing.T) {
		t.Parallel()
		c := newTwoRulesTest(t)
		c.pass(t, time.Now())
		c.pass(t, time.Now())
		runs := c.byRule(t)
		require.Len(t, runs, 2)
		assert.Equal(t, runStarted, runs["weekly"].GetState())
		assert.Equal(t, runWaiting, runs["daily"].GetState())
		assert.Equal(t, "cluster "+c.clusterID+" is busy with backup.run operation "+runs["weekly"].GetOperationId(), runs["daily"].GetDetail())
	})

	t.Run("at most five backups start at once", func(t *testing.T) {
		t.Parallel()
		c, _ := newClockClusters(t, backupStartsPerPass+1)
		started := func() int {
			n, err := c.svc.db.Count(models.OmBackupScheduleRunTable, "WHERE state = 'started'")
			require.NoError(t, err)
			return n
		}
		c.pass(t, time.Now())
		assert.Equal(t, 5, started())
		c.pass(t, time.Now())
		assert.Equal(t, 6, started())
	})
}

func TestBackupClockUnreadableRule(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	resp, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
		PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{
			ruleInput(c.policy.GetRules()[0]), {Name: "lost", Cron: "0 2 * * *", TimeZone: "UTC", KeepLast: new(int32(4))},
		},
	})
	require.NoError(t, err)
	c.set(t, backupPolicyKey, resp.GetPolicy().GetPolicyId())
	c.backdate(t)
	_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET time_zone = 'Mars/Olympus' WHERE name = 'lost'")
	require.NoError(t, err)

	c.pass(t, time.Now())
	assert.Equal(t, "daily", c.onlyRun(t, runStarted).GetRuleName())

	schedule, err := c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: c.clusterID})
	require.NoError(t, err)
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE, schedule.GetState())
	assert.Equal(t, c.policy.GetPolicyId(), schedule.GetPolicyId())
	assert.Equal(t, "p", schedule.GetPolicyName())
	require.Len(t, schedule.GetRules(), 2)
	daily, lost := schedule.GetRules()[0], schedule.GetRules()[1]
	assert.Equal(t, c.due.AddDate(0, 0, 1), daily.GetNextDueAt().AsTime())
	assert.Empty(t, daily.GetScheduleError())
	assert.Nil(t, lost.GetNextDueAt())
	assert.Equal(t, "time_zone must be an IANA time zone, such as Europe/Warsaw", lost.GetScheduleError())
}

func TestGetBackupSchedule(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	state := func() omv1.BackupScheduleState {
		resp, err := c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: c.clusterID})
		require.NoError(t, err)
		for _, rule := range resp.GetRules() {
			assert.Equal(t, resp.GetState() == omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE, rule.GetNextDueAt() != nil)
		}
		return resp.GetState()
	}
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NO_POLICY, state())
	c.set(t, backupPolicyKey, c.policy.GetPolicyId())
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE, state())
	c.set(t, backupPausedKey, true)
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_PAUSED, state())
	c.set(t, backupEnabledKey, false)
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_BACKUP_OFF, state())
	_, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
		PolicyId: c.policy.GetPolicyId(), Version: 1, Enabled: new(false), Rules: []*omv1.BackupPolicyRuleInput{ruleInput(c.policy.GetRules()[0])},
	})
	require.NoError(t, err)
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_POLICY_OFF, state())

	renameNodes(t, c.svc.db)
	bare := newConfigureFixture(t, c.svc.db, defaultPBMVersion)
	for key, value := range map[string]any{backupPolicyKey: newPolicy(t, c.svc, "bare").GetPolicyId(), backupEnabledKey: true} {
		require.NoError(t, setSetting(t.Context(), c.svc, nil, &bare.clusterID, key, value))
	}
	resp, err := c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: bare.clusterID})
	require.NoError(t, err)
	assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NOT_CONFIGURED, resp.GetState())

	_, err = c.svc.db.Exec("UPDATE om_settings SET value = '5' WHERE cluster_id = $1", c.clusterID)
	require.NoError(t, err)
	_, err = c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: bare.clusterID})
	require.NoError(t, err, "what another cluster has does not matter")

	missing := uuid.NewString()
	_, err = c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: missing})
	assertStatus(t, err, codes.NotFound, "managed cluster "+missing+" was not found")
	_, err = c.svc.ListScheduledBackups(t.Context(), &omv1.ListScheduledBackupsRequest{ClusterId: missing})
	assertStatus(t, err, codes.NotFound, "managed cluster "+missing+" was not found")
}

func TestListScheduledBackupsPages(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	c.backdate(t)
	c.pass(t, c.due.Add(-24*time.Hour).Add(5*time.Hour))
	c.pass(t, time.Now())
	resp, err := c.svc.ListScheduledBackups(t.Context(), &omv1.ListScheduledBackupsRequest{
		ClusterId: c.clusterID, PageSize: new(int32(1)), PageIndex: new(int32(1)),
	})
	require.NoError(t, err)
	assert.Equal(t, int32(2), resp.GetTotalItems())
	assert.Equal(t, int32(2), resp.GetTotalPages())
	require.Len(t, resp.GetScheduledBackups(), 1)
	assert.Equal(t, c.due.AddDate(0, 0, -1), resp.GetScheduledBackups()[0].GetDueAt().AsTime())
}

func TestDueRuns(t *testing.T) {
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.March, day, hour, minute, 0, 0, time.UTC)
	}
	missed := func(due, by time.Time, detail string) *models.OmBackupScheduleRun {
		return &models.OmBackupScheduleRun{DueAt: due, StartBy: by, State: models.OmBackupRunMissed, Reason: "not_tried", Detail: detail}
	}
	waiting := func(due, by time.Time) *models.OmBackupScheduleRun {
		return &models.OmBackupScheduleRun{DueAt: due, StartBy: by, State: models.OmBackupRunWaiting}
	}
	const one = "PMM did not try to start the backup before its start limit passed"
	for name, tc := range map[string]struct {
		cron       string
		since, now time.Time
		want       []*models.OmBackupScheduleRun
	}{
		"not due":                        {cron: "0 8 * * *", since: at(2, 8, 0), now: at(3, 7, 59)},
		"due now":                        {cron: "0 8 * * *", since: at(2, 8, 0), now: at(3, 8, 0), want: []*models.OmBackupScheduleRun{waiting(at(3, 8, 0), at(3, 12, 0))}},
		"at the last moment":             {cron: "0 8 * * *", since: at(2, 8, 0), now: at(3, 11, 59), want: []*models.OmBackupScheduleRun{waiting(at(3, 8, 0), at(3, 12, 0))}},
		"too late":                       {cron: "0 8 * * *", since: at(2, 8, 0), now: at(3, 12, 0), want: []*models.OmBackupScheduleRun{missed(at(3, 8, 0), at(3, 12, 0), one)}},
		"until the next one when sooner": {cron: "0 * * * *", since: at(2, 7, 0), now: at(2, 8, 30), want: []*models.OmBackupScheduleRun{waiting(at(2, 8, 0), at(2, 9, 0))}},
		"three days without a clock": {cron: "0 8 * * *", since: at(2, 8, 0), now: at(5, 9, 0), want: []*models.OmBackupScheduleRun{
			missed(at(4, 8, 0), at(4, 12, 0), one+"; the same holds for the 1 due before it"), waiting(at(5, 8, 0), at(5, 12, 0)),
		}},
	} {
		t.Run(name, func(t *testing.T) {
			schedule, err := duetime.Parse(tc.cron, "UTC")
			require.NoError(t, err)
			assert.Equal(t, tc.want, dueRuns(schedule, tc.since, tc.now, 4*time.Hour))
		})
	}
}

func TestBackupRunRefusal(t *testing.T) {
	for code, want := range map[codes.Code][2]string{
		codes.FailedPrecondition: {"not_ready", "text"},
		codes.Aborted:            {"not_ready", "text"},
		codes.NotFound:           {"not_ready", "text"},
		codes.Unavailable:        {"unavailable", "PMM Extensions did not answer"},
		codes.DeadlineExceeded:   {"unavailable", "PMM Extensions did not answer"},
		codes.Internal:           {"error", "PMM failed to start the backup; its log says why"},
	} {
		reason, detail := backupRunRefusal(status.Error(code, "text"))
		assert.Equal(t, want, [2]string{reason, detail}, code)
	}
}

func TestBackupClockNamesNoOtherCluster(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	reads := 0
	c.svc.pbmFactReader = hookedReader{c.svc.pbmFactReader, func(_ context.Context, subjectKey string) error {
		if subjectKey != c.clusterID {
			return nil
		}
		reads++
		if reads == 2 {
			// The first look at the storage paths is over by then.
			other := newOtherCluster(t, c.svc.db, "orders", models.OmClusterManaged)
			recordLocation(t, c.svc.db, other, s3Location(hostStorageProto.S3.Bucket, ""), false)
		}
		return nil
	}}
	c.pass(t, time.Now())
	run := c.onlyRun(t, runWaiting)
	assert.Equal(t, "not_ready", run.GetReason())
	assert.Equal(t, "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses", run.GetDetail())
}

// TestBackupSchedulesOfTwoWriters has an assignment wait for the schedules another writer holds, and see that one's change.
func TestBackupSchedulesOfTwoWriters(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	var done <-chan error
	require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		err := models.ApplyOmSettingsChange(tx, c.svc.settingsRegistry, models.GlobalSettingTarget(), nil, "t", models.OmSettingsChange{
			Values: map[string]json.RawMessage{backupPausedKey: json.RawMessage(`true`)},
		})
		if err != nil {
			return err
		}
		done = startBlocked(t, func() error {
			return setSetting(context.WithoutCancel(t.Context()), c.svc, nil, &c.clusterID, backupPolicyKey, c.policy.GetPolicyId())
		})
		return nil
	}))
	require.NoError(t, <-done)
	schedules, err := models.ListOmBackupSchedules(c.svc.db.Querier)
	require.NoError(t, err)
	assert.Empty(t, schedules)
}

func TestRunBackupForARule(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	run := func(ruleID string) (string, error) {
		req := &omv1.RunBackupRequest{ClusterId: c.clusterID}
		if ruleID != "" {
			req.RuleId = &ruleID
		}
		resp, err := c.svc.RunBackup(callerContext(t), req)
		return resp.GetOperationId(), err
	}
	const notOfPolicy = "rule_id is not a rule of the cluster's backup policy"
	_, err := run(c.ruleID)
	assertStatus(t, err, codes.InvalidArgument, notOfPolicy)
	c.set(t, backupPolicyKey, c.policy.GetPolicyId())
	_, err = run(newPolicy(t, c.svc, "other").GetRules()[0].GetRuleId())
	assertStatus(t, err, codes.InvalidArgument, notOfPolicy)

	plain, err := run("")
	require.NoError(t, err)
	_, err = run(c.ruleID)
	assertStatus(t, err, codes.FailedPrecondition, "cluster "+c.clusterID+" is busy with backup.run operation "+plain)
	c.setStatus(t, plain, models.OmOperationSucceeded)

	kept, err := run(c.ruleID)
	require.NoError(t, err)
	op, _, err := getOperation(c.svc.db.Querier, kept)
	require.NoError(t, err)
	assert.Equal(t, models.OmTriggerUser, op.Trigger)
	assert.Equal(t, c.ruleID, pbmParamsOf(op).Run.RuleID)
	again, err := run(c.ruleID)
	require.NoError(t, err)
	assert.Equal(t, kept, again)

	_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET removed_at = now() WHERE id = $1", c.ruleID)
	require.NoError(t, err)
	_, err = run(c.ruleID)
	assertStatus(t, err, codes.InvalidArgument, notOfPolicy)
}

func TestScheduledBackupRecord(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	c.pass(t, time.Now())
	id := c.onlyRun(t, runStarted).GetOperationId()
	op, _, err := getOperation(c.svc.db.Querier, id)
	require.NoError(t, err)
	name := backupNameAt(time.Now())
	for range 2 {
		require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordStartedBackup(tx, op, pbmParamsOf(op), name, false)
		}))
	}
	resp, err := c.svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: c.clusterID})
	require.NoError(t, err)
	require.Len(t, resp.GetBackups(), 1)
	backup := resp.GetBackups()[0]
	assert.Equal(t, omv1.BackupOrigin_BACKUP_ORIGIN_SCHEDULED, backup.GetOrigin())
	assert.Equal(t, c.ruleID, backup.GetRuleId())
	assert.Equal(t, "daily", backup.GetRuleName())
}

// TestBackupClockOnTwoLeaders has two PMM servers that both take themselves for the leader start the same backup.
func TestBackupClockOnTwoLeaders(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
	c.pass(t, time.Now())
	waiting, err := models.ListWaitingOmBackupRuns(c.svc.db.Querier)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	delete(c.facts, factPbmClusterRunning)

	errs := make(chan error, 2)
	for range cap(errs) {
		go func() {
			errs <- c.startWaiting(t, waiting[0])
		}()
	}
	first, second := <-errs, <-errs
	assert.NotEqual(t, first == nil, second == nil, "%v, %v", first, second)
	assert.Equal(t, 1, c.backups(t))

	run := c.onlyRun(t, runStarted)
	for _, ended := range []models.OmOperationStatus{models.OmOperationFailed, models.OmOperationSucceeded} {
		c.setStatus(t, run.GetOperationId(), ended)
		require.ErrorIs(t, c.startWaiting(t, waiting[0]), errBackupRunEnded, "the other leader started it already")
		assert.Equal(t, 1, c.backups(t))
	}

	schedules, err := models.ListOmBackupSchedules(c.svc.db.Querier)
	require.NoError(t, err)
	err = c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return insertDueRuns(tx, schedules[0], []*models.OmBackupScheduleRun{
			{DueAt: waiting[0].DueAt, StartBy: waiting[0].StartBy, State: models.OmBackupRunWaiting},
		})
	})
	require.ErrorContains(t, err, "om_backup_schedule_runs_due")
	c.onlyRun(t, runStarted)
}

func TestBackupClockPrunes(t *testing.T) {
	t.Parallel()
	c := newAssignedClockTest(t)
	c.backdate(t)
	c.pass(t, c.due.Add(-24*time.Hour).Add(5*time.Hour))
	c.pass(t, time.Now())
	c.set(t, backupPausedKey, true)
	c.pass(t, c.due.AddDate(0, 0, 89))
	require.Len(t, c.runs(t), 2)
	c.pass(t, c.due.AddDate(0, 0, 91))
	assert.Equal(t, c.due, c.onlyRun(t, runStarted).GetDueAt().AsTime(), "the newest due time of a rule stays")

	for _, removal := range []string{
		"UPDATE om_backup_policy_rules SET removed_at = now()", "UPDATE om_clusters SET removed_at = now(), status = 'removed'",
	} {
		undo := errors.New("undo")
		require.ErrorIs(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, err := tx.Exec(removal)
			require.NoError(t, err)
			require.NoError(t, models.DeleteOldOmBackupRuns(tx.Querier, c.due.AddDate(0, 0, 1)))
			left, err := tx.Count(models.OmBackupScheduleRunTable, "")
			require.NoError(t, err)
			assert.Zero(t, left, removal)
			return undo
		}), undo)
	}
}

// TestAbandonBackupDeleteLocksTheClusterFirst has a person give up a delete while a new backup holds the cluster.
func TestAbandonBackupDeleteLocksTheClusterFirst(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	failed := c.failed(t, backupDeleteKind)
	var done <-chan error
	require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		err := lockBackupRecords(tx, c.clusterID)
		if err != nil {
			return err
		}
		done = startBlocked(t, func() error {
			_, err := c.svc.AbandonOperation(callerContext(t), &omv1.AbandonOperationRequest{OperationId: failed.ID, Version: failed.Version})
			return err
		})
		_, err = tx.Exec("SELECT 1 FROM om_operations WHERE id = $1 FOR UPDATE NOWAIT", failed.ID)
		return err
	}))
	require.NoError(t, <-done)
}

// TestBackupScheduleCountsFromTheLock has an assignment wait for another writer, whose time is over by then.
func TestBackupScheduleCountsFromTheLock(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	var done <-chan error
	var released time.Time
	require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		err := syncBackupSchedules(tx.Querier, c.svc.settingsRegistry, models.Now)
		if err != nil {
			return err
		}
		done = startBlocked(t, func() error {
			return setSetting(context.WithoutCancel(t.Context()), c.svc, nil, &c.clusterID, backupPolicyKey, c.policy.GetPolicyId())
		})
		released = models.Now()
		return nil
	}))
	require.NoError(t, <-done)
	schedules, err := models.ListOmBackupSchedules(c.svc.db.Querier)
	require.NoError(t, err)
	require.Len(t, schedules, 1)
	assert.False(t, schedules[0].ActiveSince.Before(released))
}

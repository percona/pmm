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
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

const (
	scheduleActive = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_ACTIVE
	scheduleHeld   = omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_HELD
)

func scheduleOf(t *testing.T, svc *Service, clusterID string) *omv1.GetBackupScheduleResponse {
	t.Helper()
	resp, err := svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: clusterID})
	require.NoError(t, err)
	return resp
}

func TestRestoreHoldsTheSchedules(t *testing.T) {
	t.Parallel()
	scheduled := func(t *testing.T) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		for key, value := range map[string]any{backupEnabledKey: true, backupPolicyKey: newPolicy(t, r.svc, "p").GetPolicyId()} {
			require.NoError(t, setSetting(t.Context(), r.svc, nil, &r.clusterID, key, value))
		}
		require.Equal(t, scheduleActive, scheduleOf(t, r.svc, r.clusterID).GetState())
		return r
	}
	chosen := func(t *testing.T, r *restoreRunTest) bool {
		t.Helper()
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		return resp.GetResumeBackupSchedules()
	}

	t.Run("they stay on hold after it", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		r.drive(t, models.OmOperationAwaitingConfirmation)
		assert.Equal(t, scheduleActive, scheduleOf(t, r.svc, r.clusterID).GetState(), "a restore that waits holds nothing")
		r.drive(t, models.OmOperationRunning)
		schedule := scheduleOf(t, r.svc, r.clusterID)
		assert.Equal(t, scheduleHeld, schedule.GetState())
		assert.Equal(t, r.op.ID, schedule.GetHeldByOperationId())
		assert.WithinDuration(t, time.Now(), schedule.GetHeldSince().AsTime(), time.Minute)
		assert.Nil(t, schedule.GetRules()[0].GetNextDueAt())
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, scheduleHeld, scheduleOf(t, r.svc, r.clusterID).GetState())
		assert.False(t, chosen(t, r))

		first := r.op.ID
		r.another(t)
		r.resumeSchedules = new(true)
		r.drive(t, models.OmOperationRunning)
		again := scheduleOf(t, r.svc, r.clusterID)
		assert.Equal(t, schedule.GetHeldSince().AsTime(), again.GetHeldSince().AsTime())
		assert.NotEqual(t, first, again.GetHeldByOperationId())
		assert.True(t, chosen(t, r))
	})

	t.Run("they go on after it when the person chose so", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		r.resumeSchedules = new(true)
		r.drive(t, models.OmOperationRunning)
		assert.Equal(t, scheduleHeld, scheduleOf(t, r.svc, r.clusterID).GetState())
		running := models.Now()
		r.drive(t, models.OmOperationSucceeded)
		schedule := scheduleOf(t, r.svc, r.clusterID)
		assert.Equal(t, scheduleActive, schedule.GetState())
		assert.Nil(t, schedule.GetHeldSince())
		stored, err := models.ListOmBackupSchedules(r.db.Querier)
		require.NoError(t, err)
		require.Len(t, stored, 1)
		assert.False(t, stored[0].ActiveSince.Before(running), "the rules count from the end of the restore")
	})

	t.Run("they stay on hold when it fails", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		r.resumeSchedules = new(true)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: "error", DataDropped: true}}
		r.drive(t, models.OmOperationFailed)
		assert.Equal(t, scheduleHeld, scheduleOf(t, r.svc, r.clusterID).GetState())
	})

	t.Run("a cluster without a policy is not on hold after it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.drive(t, models.OmOperationRunning)
		assert.NotNil(t, scheduleOf(t, r.svc, r.clusterID).GetHeldSince())
		r.drive(t, models.OmOperationSucceeded)
		assert.Nil(t, scheduleOf(t, r.svc, r.clusterID).GetHeldSince())
	})

	t.Run("a failed one leaves a cluster without a policy on hold until it is settled", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct{ dropped, policy, held bool }{
			"abandoned with the data as it was": {},
			"marked as repaired":                {dropped: true},
			"marked as repaired with a policy":  {dropped: true, policy: true, held: true},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.sim.script = []restoreRecord{{Status: "running"}, {Status: pbmRestoreError, DataDropped: tc.dropped}}
				op := r.drive(t, models.OmOperationFailed)
				held := func() bool { return scheduleOf(t, r.svc, r.clusterID).GetHeldSince() != nil }
				assert.True(t, held())
				_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
					OperationId: r.op.ID, Version: op.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
				})
				require.NoError(t, err)
				assert.Equal(t, tc.dropped, held())
				if !tc.dropped {
					return
				}
				if tc.policy {
					for key, value := range map[string]any{backupEnabledKey: true, backupPolicyKey: newPolicy(t, r.svc, "p").GetPolicyId()} {
						require.NoError(t, setSetting(t.Context(), r.svc, nil, &r.clusterID, key, value))
					}
				}
				phrase, err := markRepairedPhrase(r.db.Querier, r.clusterID)
				require.NoError(t, err)
				_, err = r.svc.MarkClusterRepaired(t.Context(), &omv1.MarkClusterRepairedRequest{ClusterId: r.clusterID, ConfirmPhrase: phrase})
				require.NoError(t, err)
				assert.Equal(t, tc.held, held())
			})
		}
	})

	t.Run("a confirmation that queues chooses too", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		op := r.drive(t, models.OmOperationAwaitingConfirmation)
		other := insertPbmOp(t, r.db, r.pbmCluster, releaseKind, models.OmOperationRunning)
		require.NoError(t, r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return acquireLocks(tx.Querier, other.ID, []LockResource{{Kind: "cluster", ID: r.clusterID, Mode: models.OmLockExclusive}})
		}))
		_, err := r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
			OperationId: op.Id, Version: op.Version, ConfirmPhrase: r.phrase(t), ResumeBackupSchedules: new(true),
		})
		assertStatus(t, err, codes.Aborted, "operation queued behind a conflicting lock")
		assert.True(t, chosen(t, r))
	})

	t.Run("of two confirmations at once, the one that starts the restore chooses", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		op := r.drive(t, models.OmOperationAwaitingConfirmation)
		phrase := r.phrase(t)
		confirm := func(resume bool) error {
			_, err := r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
				OperationId: op.Id, Version: op.Version, ConfirmPhrase: phrase, ResumeBackupSchedules: &resume,
			})
			return err
		}
		second := make(chan error, 1)
		r.svc.checks = hookedChecks{fakeCheckProvider{}, sync.OnceFunc(func() {
			go func() { second <- confirm(true) }()
			assert.Eventually(t, func() bool {
				var waits bool
				err := r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')").Scan(&waits)
				return err == nil && waits
			}, 10*time.Second, 10*time.Millisecond)
		})}
		require.NoError(t, confirm(false))
		assertStatus(t, <-second, codes.FailedPrecondition, "confirmation did not match the reviewed plan; it may have changed")
		assert.False(t, chosen(t, r))
	})

	t.Run("a confirmation of another version chooses nothing", func(t *testing.T) {
		t.Parallel()
		r := scheduled(t)
		op := r.drive(t, models.OmOperationAwaitingConfirmation)
		_, err := r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
			OperationId: op.Id, Version: op.Version + 1, ConfirmPhrase: r.phrase(t), ResumeBackupSchedules: new(true),
		})
		require.Error(t, err)
		assert.False(t, chosen(t, r))
	})
}

// hookedChecks calls a function before it returns the inputs of a check.
type hookedChecks struct {
	CheckProvider

	before func()
}

func (h hookedChecks) CheckInputs(
	ctx context.Context, op *models.OmOperation, kind OperationKind,
) (CheckSet, map[string]any, map[string]time.Duration, map[string]map[string]any, error) {
	h.before()
	return h.CheckProvider.CheckInputs(ctx, op, kind)
}

func TestResumeSchedulesIsForARestore(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	op := insertPbmOp(t, c.svc.db, c.pbmCluster, pbmConfigureKind, models.OmOperationAwaitingConfirmation)
	_, err := c.svc.db.Exec("UPDATE om_operations SET report_digest = 'd' WHERE id = $1", op.ID)
	require.NoError(t, err)
	_, err = c.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{OperationId: op.ID, Version: op.Version, ResumeBackupSchedules: new(false)})
	assertStatus(t, err, codes.InvalidArgument, "resume_backup_schedules is for a restore only")
}

// hold puts the cluster's schedules on hold for a restore that has the status.
func (c *clockTest) hold(t *testing.T, restore models.OmOperationStatus) *models.OmOperation {
	t.Helper()
	op := insertPbmOp(t, c.svc.db, c.pbmCluster, restoreRunKind, restore)
	require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		err := models.HoldOmBackupSchedules(tx, c.clusterID, op.ID)
		if err != nil {
			return err
		}
		return syncBackupSchedules(tx.Querier, c.svc.settingsRegistry, models.Now)
	}))
	return op
}

func (c *clockTest) resumeSchedules(t *testing.T) error {
	t.Helper()
	_, err := c.svc.ResumeBackupSchedules(t.Context(), &omv1.ResumeBackupSchedulesRequest{ClusterId: c.clusterID})
	return err
}

func TestResumeBackupSchedules(t *testing.T) {
	t.Parallel()
	t.Run("a time that passed during the hold is not made up for", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		c.onlyRun(t, runWaiting)
		delete(c.facts, factPbmClusterRunning)

		c.hold(t, models.OmOperationSucceeded)
		c.pass(t, time.Now())
		run := c.onlyRun(t, runSkipped)
		assert.Equal(t, "schedule_held", run.GetReason())
		assert.Equal(t, "a restore put the scheduled backups on hold before the backup could start", run.GetDetail())

		require.NoError(t, c.resumeSchedules(t))
		assert.Equal(t, scheduleActive, scheduleOf(t, c.svc, c.clusterID).GetState())
		_, err := c.svc.db.Exec("DELETE FROM om_backup_schedule_runs")
		require.NoError(t, err)
		c.pass(t, time.Now())
		assert.Empty(t, c.runs(t))
		assert.Zero(t, c.backups(t))
		c.pass(t, c.due.AddDate(0, 0, 1).Add(time.Minute))
		assert.Len(t, c.runs(t), 1, "the next one is due again")
	})

	t.Run("a run that waited while the hold came just before its start is over", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		c.pass(t, time.Now())
		run := c.waiting(t)
		delete(c.facts, factPbmClusterRunning)
		c.hold(t, models.OmOperationSucceeded)
		require.ErrorIs(t, c.startWaiting(t, run), errBackupRunEnded)
	})

	t.Run("no backup is deleted during a hold, and after it a person is asked first", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		newest, expired := c.taken(t, day, nil), c.taken(t, 2*day, nil)
		c.hold(t, models.OmOperationSucceeded)
		c.pass(t, time.Now())
		assert.Empty(t, c.deletes(t))
		assert.Empty(t, c.unconfirmed(t))
		require.NoError(t, c.resumeSchedules(t))
		c.pass(t, time.Now())
		assert.Empty(t, c.deletes(t))
		assert.Equal(t, []string{expired.Name, newest.Name}, c.unconfirmed(t))
	})

	t.Run("a pause goes before a hold and both show", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		op := c.hold(t, models.OmOperationSucceeded)
		c.set(t, backupPausedKey, true)
		schedule := scheduleOf(t, c.svc, c.clusterID)
		assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_PAUSED, schedule.GetState())
		assert.Equal(t, op.ID, schedule.GetHeldByOperationId())
		require.NoError(t, c.resumeSchedules(t))
		assert.Equal(t, omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_PAUSED, scheduleOf(t, c.svc, c.clusterID).GetState())
	})

	t.Run("what it is refused for", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		assertStatus(t, c.resumeSchedules(t), codes.FailedPrecondition, "the backup schedules of cluster "+c.clusterID+" are not on hold")

		op := c.hold(t, models.OmOperationFailed)
		assertStatus(t, c.resumeSchedules(t), codes.FailedPrecondition,
			"cluster "+c.clusterID+": restore.run operation "+op.ID+" failed and is still open; end it first")
		c.setStatus(t, op.ID, models.OmOperationAbandoned)
		require.NoError(t, raiseOnCluster(c.svc.db.Querier, c.clusterID, AttentionRestoreIncomplete, time.Now()))
		assertStatus(t, c.resumeSchedules(t), codes.FailedPrecondition,
			"The cluster is only partly restored. Restore a backup, or mark it as repaired")
		assert.Equal(t, scheduleHeld, scheduleOf(t, c.svc, c.clusterID).GetState())

		c.clusterID = uuid.NewString()
		assert.ErrorContains(t, c.resumeSchedules(t), c.clusterID)
	})

	t.Run("it is refused while a restore can still start or runs", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		op := c.hold(t, models.OmOperationQueued)
		for _, status := range []models.OmOperationStatus{models.OmOperationQueued, models.OmOperationRunning} {
			c.setStatus(t, op.ID, status)
			assertStatus(t, c.resumeSchedules(t), codes.FailedPrecondition, "cluster "+c.clusterID+" is busy with restore.run operation "+op.ID)
			assert.Equal(t, scheduleHeld, scheduleOf(t, c.svc, c.clusterID).GetState())
		}
		c.setStatus(t, op.ID, models.OmOperationAwaitingConfirmation)
		require.NoError(t, c.resumeSchedules(t))
	})

	t.Run("a cluster that PMM no longer manages has no hold", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		c.hold(t, models.OmOperationSucceeded)
		require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return deleteClusterBackupSettings(tx, c.clusterID)
		}))
		holds, err := models.ListOmBackupHolds(c.svc.db.Querier, "")
		require.NoError(t, err)
		assert.Empty(t, holds)
	})
}

func TestScheduleProblems(t *testing.T) {
	t.Parallel()
	// ended records a scheduled backup of the rule that was due some time ago, whose operation has the status, if any.
	ended := func(t *testing.T, c *clockTest, ago time.Duration, state models.OmBackupScheduleRunState, reason string, opStatus models.OmOperationStatus) string {
		t.Helper()
		run := &models.OmBackupScheduleRun{
			ID: uuid.NewString(), ClusterID: c.clusterID, RuleID: c.ruleID, State: state, Reason: reason, Detail: "why " + reason,
			DueAt: c.due.Add(-ago), StartBy: c.due.Add(-ago + time.Hour),
		}
		if opStatus != "" {
			run.OperationID = &insertPbmOp(t, c.svc.db, c.pbmCluster, backupRunKind, opStatus).ID
		}
		require.NoError(t, c.svc.db.Insert(run))
		return run.ID
	}
	problem := func(t *testing.T, c *clockTest) *omv1.ScheduledBackup {
		t.Helper()
		rule := scheduleOf(t, c.svc, c.clusterID).GetRules()[0]
		resp, err := c.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &c.clusterID})
		require.NoError(t, err)
		require.Len(t, resp.GetSummaries(), 1)
		assert.Equal(t, rule.GetLastProblem().String(), resp.GetSummaries()[0].GetSchedule().GetLastProblem().String())
		return rule.GetLastProblem()
	}

	for name, tc := range map[string]struct {
		state    models.OmBackupScheduleRunState
		reason   string
		opStatus models.OmOperationStatus
		shown    bool
	}{
		"skipped":                          {state: models.OmBackupRunSkipped, reason: backupRunNotReady, shown: true},
		"missed":                           {state: models.OmBackupRunMissed, reason: backupRunNotTried, shown: true},
		"a failed operation":               {state: models.OmBackupRunStarted, opStatus: models.OmOperationFailed, shown: true},
		"an abandoned operation":           {state: models.OmBackupRunStarted, opStatus: models.OmOperationAbandoned, shown: true},
		"a cancelled operation":            {state: models.OmBackupRunStarted, opStatus: models.OmOperationCancelled, shown: true},
		"a backup that is being taken":     {state: models.OmBackupRunStarted, opStatus: models.OmOperationRunning},
		"a good backup":                    {state: models.OmBackupRunStarted, opStatus: models.OmOperationSucceeded},
		"a run that waits":                 {state: models.OmBackupRunWaiting, reason: backupRunNotReady},
		"a schedule that was switched off": {state: models.OmBackupRunSkipped, reason: backupRunScheduleOff},
		"a schedule that changed":          {state: models.OmBackupRunSkipped, reason: backupRunScheduleChanged},
		"a schedule on hold":               {state: models.OmBackupRunSkipped, reason: backupRunScheduleHeld},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newAssignedClockTest(t)
			id := ended(t, c, 0, tc.state, tc.reason, tc.opStatus)
			shown := problem(t, c)
			if !tc.shown {
				assert.Nil(t, shown)
				return
			}
			assert.Equal(t, id, shown.GetRunId())
			assert.Equal(t, "daily", shown.GetRuleName())
			assert.Equal(t, tc.reason, shown.GetReason())
			assert.Equal(t, "why "+tc.reason, shown.GetDetail())
			assert.Equal(t, string(tc.opStatus), shown.GetOperationStatus())
		})
	}

	t.Run("it stays while the next one is taken or was not wanted, and goes with a good one", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		id := ended(t, c, 3*day, models.OmBackupRunMissed, backupRunNotTried, "")
		ended(t, c, 2*day, models.OmBackupRunSkipped, backupRunScheduleHeld, "")
		ended(t, c, day, models.OmBackupRunStarted, "", models.OmOperationRunning)
		assert.Equal(t, id, problem(t, c).GetRunId())
		ended(t, c, 0, models.OmBackupRunStarted, "", models.OmOperationSucceeded)
		assert.Nil(t, problem(t, c))
	})

	t.Run("a backup that succeeded but is not good", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			change func(*testing.T, *models.OmBackup)
			shown  bool
		}{
			"it lacks namespaces": {shown: true, change: func(t *testing.T, backup *models.OmBackup) {
				t.Helper()
				require.NoError(t, setBackupWarning(backup, backupWarningNamespacesMissing, true))
			}},
			"PBM shows an error":               {shown: true, change: func(_ *testing.T, backup *models.OmBackup) { backup.PbmStatus = "error" }},
			"PMM did not read its content yet": {change: func(*testing.T, *models.OmBackup) {}},
			"a person deleted it": {change: func(t *testing.T, backup *models.OmBackup) {
				t.Helper()
				backup.Status = models.OmBackupDeleted
				require.NoError(t, setBackupWarning(backup, backupWarningNamespacesMissing, true))
			}},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				c := newAssignedClockTest(t)
				id := ended(t, c, 0, models.OmBackupRunStarted, "", models.OmOperationSucceeded)
				backup := c.taken(t, 100*time.Minute, func(backup *models.OmBackup) {
					require.NoError(t, c.svc.db.QueryRow("SELECT operation_id FROM om_backup_schedule_runs WHERE id = $1", id).Scan(&backup.OperationID))
					tc.change(t, backup)
				})
				_, err := c.svc.db.Exec("DELETE FROM om_backup_manifests WHERE backup_id = $1", backup.ID)
				require.NoError(t, err)
				if !tc.shown {
					assert.Nil(t, problem(t, c))
					return
				}
				assert.Equal(t, id, problem(t, c).GetRunId())
				assert.Equal(t, "succeeded", problem(t, c).GetOperationStatus())
				c.taken(t, time.Hour, nil)
				assert.Nil(t, problem(t, c), "a good one came")
			})
		}
	})

	t.Run("a backup by hand for the rule settles it when it is good", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		ended(t, c, 0, models.OmBackupRunMissed, backupRunNotTried, "")
		c.taken(t, 90*time.Minute, func(backup *models.OmBackup) {
			require.NoError(t, setBackupWarning(backup, backupWarningNamespacesMissing, true))
		})
		c.taken(t, 80*time.Minute, func(backup *models.OmBackup) { backup.Status = models.OmBackupFailed })
		c.taken(t, 70*time.Minute, func(backup *models.OmBackup) { backup.RuleID = nil })
		c.taken(t, 65*time.Minute, func(backup *models.OmBackup) { backup.PbmStatus = "error" })
		unread := c.taken(t, 63*time.Minute, nil)
		_, err := c.svc.db.Exec("DELETE FROM om_backup_manifests WHERE backup_id = $1", unread.ID)
		require.NoError(t, err)
		assert.NotNil(t, problem(t, c))
		c.taken(t, time.Hour, nil)
		assert.Nil(t, problem(t, c))
	})

	t.Run("not for a rule that is off", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		ended(t, c, 0, models.OmBackupRunMissed, backupRunNotTried, "")
		_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET enabled = false")
		require.NoError(t, err)
		assert.Nil(t, problem(t, c))
	})
}

func TestSecondLastDue(t *testing.T) {
	daily, err := duetime.Parse("0 8 * * *", "UTC")
	require.NoError(t, err)
	yearly, err := duetime.Parse("0 8 1 1 *", "UTC")
	require.NoError(t, err)
	at := func(d, h int) time.Time { return time.Date(2026, 5, d, h, 0, 0, 0, time.UTC) }
	long := at(1, 0).AddDate(-5, 0, 0)
	for name, tc := range map[string]struct {
		schedule          *duetime.Schedule
		since, now, taken time.Time
		want              time.Time
	}{
		"the latest can no longer start": {schedule: daily, since: long, now: at(20, 12), want: at(19, 8)},
		"the latest can still start":     {schedule: daily, since: long, now: at(20, 11), want: at(18, 8)},
		"the latest is being taken":      {schedule: daily, since: long, now: at(20, 13), taken: at(20, 8), want: at(18, 8)},
		"an earlier one was being taken": {schedule: daily, since: long, now: at(20, 13), taken: at(19, 8), want: at(19, 8)},
		"one due time since the switch":  {schedule: daily, since: at(19, 9), now: at(20, 13)},
		"two due times since the switch": {schedule: daily, since: at(19, 7), now: at(20, 13), want: at(19, 8)},
		"none yet":                       {schedule: daily, since: at(20, 9), now: at(20, 13)},
		"one that is due once a year":    {schedule: yearly, since: long, now: at(20, 13), want: time.Date(2025, 1, 1, 8, 0, 0, 0, time.UTC)},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, secondLastDue(tc.schedule, tc.since, tc.now, 4*time.Hour, tc.taken))
		})
	}
}

func TestOverdueSchedule(t *testing.T) {
	t.Parallel()
	overdue := func(t *testing.T, c *clockTest) bool {
		t.Helper()
		clusters, err := clusterSchedules(c.svc.db.Querier, c.svc.settingsRegistry, c.clusterID)
		require.NoError(t, err)
		summary, err := backupScheduleSummary(c.svc.db.Querier, c.clusterID, clusters[c.clusterID], time.Now())
		require.NoError(t, err)
		assert.Equal(t, summary.GetOverdue(), scheduleOf(t, c.svc, c.clusterID).GetRules()[0].GetOverdue())
		return summary.GetOverdue()
	}
	c := newAssignedClockTest(t)
	c.configuredLongAgo(t)
	// Due two hours ago and a day before that, and nobody tried.
	assert.False(t, overdue(t, c), "the rule applies for a day only")
	c.backdate(t)
	c.backdate(t)
	assert.True(t, overdue(t, c))
	c.set(t, backupPausedKey, true)
	assert.False(t, overdue(t, c), "nothing is due during a pause")
	c.set(t, backupPausedKey, false)
	assert.False(t, overdue(t, c), "it counts from the end of the pause")
	c.backdate(t)
	c.backdate(t)
	c.backdate(t)
	assert.True(t, overdue(t, c))
	c.taken(t, 27*time.Hour, nil)
	assert.False(t, overdue(t, c), "the second last due time got one")

	c.changeBackups(t, "status = 'missing'", "true")
	assert.True(t, overdue(t, c), "it is no longer in the storage")
	c.applied(t)
	assert.False(t, overdue(t, c), "it counts from the last time that the backup settings were applied")
}

func TestSchedulesThatCannotRun(t *testing.T) {
	t.Parallel()
	summary := func(t *testing.T, svc *Service, clusterID string) *omv1.BackupScheduleSummary {
		t.Helper()
		resp, err := svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{})
		require.NoError(t, err)
		for _, one := range resp.GetSummaries() {
			if one.GetClusterId() == clusterID {
				return one.GetSchedule()
			}
		}
		require.Fail(t, "no summary of the cluster")
		return nil
	}

	t.Run("every rule is off", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET enabled = false")
		require.NoError(t, err)
		state := omv1.BackupScheduleState_BACKUP_SCHEDULE_STATE_NO_RULE_ON
		assert.Equal(t, state, summary(t, c.svc, c.clusterID).GetState())
		assert.Equal(t, state, scheduleOf(t, c.svc, c.clusterID).GetState())
		c.pass(t, time.Now())
		assert.Empty(t, c.runs(t))
	})

	t.Run("a rule with a schedule that cannot be read is counted, and the others go on", func(t *testing.T) {
		t.Parallel()
		c := newAssignedClockTest(t)
		assert.Zero(t, summary(t, c.svc, c.clusterID).GetUnreadableRules())
		_, err := c.svc.db.Exec("INSERT INTO om_backup_policy_rules SELECT (jsonb_populate_record(r, jsonb_build_object(" +
			"'id', gen_random_uuid(), 'name', n.name, 'cron', n.cron, 'time_zone', n.zone, 'enabled', n.enabled))).* " +
			"FROM om_backup_policy_rules r, (VALUES ('zone', '0 2 * * *', 'Mars/Olympus', true), ('cron', '0 2 30 2 *', 'UTC', true), " +
			"('off', 'x', 'UTC', false)) n (name, cron, zone, enabled)")
		require.NoError(t, err)
		read := summary(t, c.svc, c.clusterID)
		assert.Equal(t, int32(2), read.GetUnreadableRules(), "a rule that is off needs no schedule")
		assert.Equal(t, scheduleActive, read.GetState())
		c.pass(t, time.Now())
		assert.Len(t, c.runs(t), 1)
	})

	for name, tc := range map[string]struct{ key, value, text string }{
		"a policy that is no text":     {key: backupPolicyKey, value: `7`, text: "failed to read the backup policy of cluster %s: json: cannot unmarshal number into Go value of type string"},
		"a policy that does not exist": {key: backupPolicyKey, value: `"gone"`, text: "the backup policy gone of cluster %s does not exist"},
		"a pause that is no boolean": {
			key: backupPausedKey, value: `"x"`,
			text: "setting backup.schedules_paused of cluster %s does not hold a boolean: json: cannot unmarshal string into Go value of type bool",
		},
	} {
		t.Run(name+" concerns its cluster only", func(t *testing.T) {
			t.Parallel()
			c, reader := newClockClusters(t, 2)
			ids := slices.Collect(maps.Keys(reader.facts))
			bad, other := ids[0], ids[1]
			require.NoError(t, setSetting(t.Context(), c.svc, nil, &bad, tc.key, map[string]any{backupPolicyKey: backupPolicyNone, backupPausedKey: true}[tc.key]))
			_, err := c.svc.db.Exec("UPDATE om_settings SET value = $1 WHERE key = $2 AND cluster_id = $3", tc.value, tc.key, bad)
			require.NoError(t, err)
			assert.Nil(t, summary(t, c.svc, bad))
			assert.Equal(t, scheduleActive, summary(t, c.svc, other).GetState())
			_, err = c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: bad})
			assertStatus(t, err, codes.Internal, fmt.Sprintf(tc.text, bad))
			policies, err := c.svc.ListBackupPolicies(t.Context(), &omv1.ListBackupPoliciesRequest{})
			require.NoError(t, err)
			require.Len(t, policies.GetPolicies(), 1)

			c.pass(t, time.Now())
			applying, err := models.ListOmBackupSchedules(c.svc.db.Querier)
			require.NoError(t, err)
			require.Len(t, applying, 1)
			assert.Equal(t, other, applying[0].ClusterID)
		})
	}

	t.Run("the schedule shows when PBM cannot be read", func(t *testing.T) {
		t.Parallel()
		c, reader := newClockClusters(t, 1)
		for id := range reader.facts {
			reader.errs[id] = assert.AnError
			assert.Equal(t, scheduleActive, summary(t, c.svc, id).GetState())
		}
	})
}

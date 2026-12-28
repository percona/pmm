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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	abandonOpenText   = "abandon the cluster's failed operation if one is open, then "
	resyncStalledText = "PBM was reading the storage anew and gave no sign of life since, so its list of backups may lack some; "
	deleteStalledText = "a delete that PMM cannot match to one of its own gave no sign of life in PBM, so a backup may lack some of its files; "
	applyAgainText    = "apply the cluster's backup settings again, even if they are unchanged: PBM then reads the storage anew and shows each " +
		"backup that lacks files with an error"
	lookYourselfText = "check the cluster and pbm-agent on its members; once nothing runs any more, apply the cluster's backup settings again, " +
		"even if they are unchanged"
)

// stalled is a status of a PBM that names an operation whose agent gave no sign of life, and lists the names.
func stalled(opType string, names ...string) *pbmHostStepResult {
	result := listing(names...)
	result.Running = &backupRunning{Type: opType, Stalled: true}
	return result
}

// sentDelete records a delete of the cluster in the status, whose step may have reached PBM an hour ago.
func sentDelete(t *testing.T, db *reform.DB, f pbmCluster, ended models.OmOperationStatus) *models.OmOperation {
	t.Helper()
	op := insertPbmOp(t, db, f, backupDeleteKind, ended)
	op.Params = encodeJSON(pbmParams{ClusterID: f.clusterID, ReplicaSetID: f.replicaSetID})
	insertStepResult(t, db, op, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
	_, err := db.Exec("UPDATE om_operation_steps SET finished_at = now() - interval '1 hour' WHERE operation_id = $1", op.ID)
	require.NoError(t, err)
	return op
}

// insertRestoreRow records a restore of the cluster that PMM sent and that just ended in the state.
func insertRestoreRow(t *testing.T, db *reform.DB, f pbmCluster, state models.OmRestoreState, progress restoreProgress) {
	t.Helper()
	op := insertPbmOp(t, db, f, restoreRunKind, models.OmOperationAbandoned)
	require.NoError(t, db.Insert(&models.OmRestore{
		OperationID: op.ID, ClusterID: f.clusterID, BackupID: uuid.NewString(), BackupName: testBackupName, State: state,
		PbmName: new("restore-1"), AgentsOff: []byte(`[]`), Progress: encodeJSON(progress), FinishedAt: new(models.Now()),
	}))
}

func TestOwnStalledDelete(t *testing.T) {
	t.Parallel()
	verified := func(t *testing.T, db *reform.DB, f pbmCluster, ref pbmStepRef) {
		t.Helper()
		op := sentDelete(t, db, f, models.OmOperationSucceeded)
		insertStepResult(t, db, op, backupDeleteVerifyStep, models.OmStepSucceeded, ref)
	}
	later := func(t *testing.T, db *reform.DB, f pbmCluster, kind string, ended models.OmOperationStatus) *models.OmOperation {
		t.Helper()
		op := insertPbmOp(t, db, f, kind, ended)
		op.Params = encodeJSON(pbmParams{ClusterID: f.clusterID, ReplicaSetID: f.replicaSetID})
		_, err := db.Exec("UPDATE om_operations SET finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		return op
	}
	backupAt := func(t *testing.T, db *reform.DB, f pbmCluster, at time.Time, done bool) {
		t.Helper()
		insertBackup(t, db, f.clusterID, backupNameAt(at), func(backup *models.OmBackup) {
			if done {
				backup.RestoreTo = &at
			}
		})
	}
	for name, tc := range map[string]struct {
		arrange func(t *testing.T, db *reform.DB, f pbmCluster)
		want    bool
	}{
		"no delete at all": {arrange: func(*testing.T, *reform.DB, pbmCluster) {}},
		"a delete that sent nothing": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			op := insertPbmOp(t, db, f, backupDeleteKind, models.OmOperationAbandoned)
			op.Params = encodeJSON(pbmParams{ClusterID: f.clusterID, ReplicaSetID: f.replicaSetID})
			insertStepResult(t, db, op, backupDeleteStep, models.OmStepFailed, pbmStepRef{Reason: "backup_kept"})
		}},
		"an open one": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationRunning)
		}},
		"an abandoned one": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
		}},
		"one that PMM saw end": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			verified(t, db, f, pbmStepRef{})
		}},
		"one that stalled after the backup was gone": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			verified(t, db, f, pbmStepRef{StalledDelete: true})
		}},
		"one before a finished backup": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			backupAt(t, db, f, time.Now().Add(-30*time.Minute), true)
		}},
		"one after the last backup": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			backupAt(t, db, f, time.Now().Add(-2*time.Hour), true)
		}},
		"one before a backup that has not finished": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			backupAt(t, db, f, time.Now().Add(-30*time.Minute), false)
		}},
		"one before a configure": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			op := later(t, db, f, pbmConfigureKind, models.OmOperationSucceeded)
			insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepSucceeded, pbmStepRef{})
		}},
		"one before a configure that changed only the storage key": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			op := later(t, db, f, pbmConfigureKind, models.OmOperationSucceeded)
			insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
		}},
		"one before a configure that failed": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			later(t, db, f, pbmConfigureKind, models.OmOperationAbandoned)
		}},
		"one that PBM no longer named": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			op := sentDelete(t, db, f, models.OmOperationAbandoned)
			insertStepResult(t, db, op, backupDeleteVerifyStep, models.OmStepFailed, pbmStepRef{DeleteOver: true})
		}},
		"one sent again after PBM no longer named the first": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			op := sentDelete(t, db, f, models.OmOperationAbandoned)
			insertStepResult(t, db, op, backupDeleteVerifyStep, models.OmStepFailed, pbmStepRef{DeleteOver: true})
			_, err := db.Exec("UPDATE om_operation_steps SET finished_at = now() - interval '2 hours' WHERE step = $1", backupDeleteVerifyStep)
			require.NoError(t, err)
		}},
		"one before a finished restore": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			insertRestoreRow(t, db, f, models.OmRestoreDone, restoreProgress{})
		}},
		"one before a restore that failed": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			insertRestoreRow(t, db, f, models.OmRestoreFailed, restoreProgress{})
		}},
		"one right after a backup from outside PMM, whose host's clock may be behind": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			backupAt(t, db, f, time.Now().Add(-time.Hour-time.Minute), true)
		}},
		"one right after a backup of PMM's": {want: true, arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			at := time.Now().Add(-time.Hour - time.Minute)
			op := insertPbmOp(t, db, f, backupRunKind, models.OmOperationSucceeded)
			insertBackup(t, db, f.clusterID, backupNameAt(at), func(backup *models.OmBackup) {
				backup.RestoreTo, backup.FirstSeenAt, backup.Origin, backup.OperationID = &at, at, models.OmBackupOnDemand, &op.ID
			})
		}},
		"one before another delete": {arrange: func(t *testing.T, db *reform.DB, f pbmCluster) {
			t.Helper()
			sentDelete(t, db, f, models.OmOperationAbandoned)
			later(t, db, f, backupDeleteKind, models.OmOperationSucceeded)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newPbmCluster(t, db)
			tc.arrange(t, db, f)
			own, err := ownStalledDelete(db.Querier, f.clusterID)
			require.NoError(t, err)
			assert.Equal(t, tc.want, own)
		})
	}

	t.Run("fails when it cannot read the operations", func(t *testing.T) {
		db := closedOmDB(t)
		text := "failed to read whether a delete of cluster c stalled: sql: database is closed"
		_, err := ownStalledDelete(db.Querier, "c")
		require.EqualError(t, err, text)
		op := &models.OmOperation{ID: "op-1", Kind: backupDeleteKind}
		executor := &pbmStepExecutor{db: db, op: op}
		require.EqualError(t, executor.leaveOutOwn(stalled("delete"), "c", &pbmStepRef{}), "backup.delete op-1: "+text)
		run := &restoreRun{pbmStepExecutor: executor, params: pbmParams{ClusterID: "c"}}
		_, err = run.stalledWork(&restoreState{Locks: []restoreLock{{Type: "delete"}}})
		require.EqualError(t, err, "backup.delete op-1: "+text)
	})
}

func TestStalledOperationHoldsUpBackups(t *testing.T) {
	t.Parallel()
	for opType, text := range map[string]string{
		"resync":  resyncStalledText + abandonOpenText + applyAgainText,
		"delete":  deleteStalledText + abandonOpenText + applyAgainText,
		"cleanup": deleteStalledText + abandonOpenText + applyAgainText,
		"restore": "a restore gave no sign of life in PBM, so the cluster may be only partly restored; " + abandonOpenText + lookYourselfText,
		"backup":  "an operation gave no sign of life in PBM; " + abandonOpenText + lookYourselfText,
	} {
		t.Run(opType, func(t *testing.T) {
			t.Parallel()
			f, facts := readyFixture(t, parallelTestDB(t))
			facts[factPbmClusterRunning] = map[string]any{"type": opType, "name": nil, "status": nil, "stalled": true}
			_, err := f.runBackup(t)
			assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+": "+text)
			_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
			require.NoError(t, err, "the settings can be applied again")
		})
	}

	t.Run("but not a delete that PMM sent", func(t *testing.T) {
		t.Parallel()
		f, facts := readyFixture(t, parallelTestDB(t))
		op := sentDelete(t, f.svc.db, f.pbmCluster, models.OmOperationAbandoned)
		_, err := f.svc.db.Exec("UPDATE om_operation_steps SET finished_at = now() WHERE operation_id = $1", op.ID)
		require.NoError(t, err, "the delete came after the last configure")
		facts[factPbmClusterRunning] = map[string]any{"type": "delete", "stalled": false}
		_, err = f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "PBM on cluster "+f.clusterID+" is running a delete")
		facts[factPbmClusterRunning] = map[string]any{"type": "delete", "name": nil, "status": nil, "stalled": true}
		_, err = f.runBackup(t)
		require.NoError(t, err)
	})
}

func TestStalledOperationInSteps(t *testing.T) {
	t.Parallel()
	first := "abandon this operation, then "
	for name, tc := range map[string]struct {
		opType, reason, text string
	}{
		"resync":  {"resync", "pbm_resync_stalled", resyncStalledText + first + applyAgainText},
		"delete":  {"delete", "pbm_delete_stalled", deleteStalledText + first + applyAgainText},
		"restore": {"restore", "pbm_restore_stalled", "a restore gave no sign of life in PBM, so the cluster may be only partly restored; " + first + lookYourselfText},
		"other":   {"new", "pbm_operation_stalled", "an operation gave no sign of life in PBM; " + first + lookYourselfText},
	} {
		t.Run("a "+name+" fails the preflight of a backup", func(t *testing.T) {
			t.Parallel()
			run := newBackupRun(t)
			key := run.begin(t, backupPreflightStep)
			kind, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, stalled(tc.opType))
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.Equal(t, tc.text, run.failure(t, backupPreflightStep, ref))
		})

		t.Run("a "+name+" fails the check of a delete", func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := run.begin(t, backupDeleteCheckStep)
			kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, stalled(tc.opType, testBackupName))
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.Equal(t, tc.text, run.failure(t, backupDeleteCheckStep, ref))
		})
	}

	t.Run("a delete that PMM sent does not fail the preflight of a backup", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		sentDelete(t, run.db, run.pbmCluster, models.OmOperationAbandoned)
		key := run.begin(t, backupPreflightStep)
		kind, _ := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, stalled("delete"))
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("a verify does not wait for the operation's own delete, and notes that it stalled", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, stalled("delete", testBackupName))
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		run.change(t, key, func(ref *pbmStepRef) { ref.Since = new(ref.Since.Add(-backupDeleteBegins)) })
		kind, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/1", extensionsPbmHostStepParams{}, stalled("delete"))
		assert.Equal(t, StepResultOk, kind)
		assert.True(t, ref.StalledDelete)
		assert.False(t, ref.DeleteOver, "PBM still names it")
	})

	t.Run("a verify does not take the list of a stalled resync for proof", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, stalled("resync"))
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		run.change(t, key, func(ref *pbmStepRef) { ref.Since = new(ref.Since.Add(-backupDeleteWait)) })
		kind, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/1", extensionsPbmHostStepParams{}, stalled("resync"))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "pbm_resync_stalled", ref.Reason)
	})
}

func TestStalledOperationEndsRestoreStart(t *testing.T) {
	t.Parallel()
	// The lock is there from this phase of a step on.
	for phase, from := range map[string][2]string{
		phaseRead:  {restoreGuardOnStep, phaseRead},
		phaseClock: {restoreStartStep, phaseClock},
	} {
		for opType, text := range map[string]string{
			"resync": resyncStalledText + "abandon this restore, then " + applyAgainText,
			"delete": deleteStalledText + "abandon this restore, then " + applyAgainText,
			"restore": "a restore gave no sign of life in PBM, so the cluster may be only partly restored; abandon this restore, then " +
				lookYourselfText,
		} {
			t.Run(opType+" at "+phase, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.driveTo(t, from[0], from[1])
				r.sim.state.Locks = []restoreLock{{ID: "command-9", Type: opType, HeartbeatAt: new(int64(1))}}
				failed := r.drive(t, models.OmOperationFailed)
				assert.Equal(t, "pbm_"+opType+"_stalled", failed.GetFailureReason())
				assert.Equal(t, "The restore was not started, and nothing was restored: "+text, failed.GetErrorDetail())
				assert.Equal(t, phase, r.progress(t).Phase, "it ends at the first read that shows the lock")
				assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
				assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
			})
		}
	}

	t.Run("but not a delete that PMM sent", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		sentDelete(t, r.db, r.pbmCluster, models.OmOperationAbandoned)
		r.driveTo(t, restoreStartStep, phaseClock)
		r.sim.state.Locks = []restoreLock{{ID: "command-9", Type: "delete", HeartbeatAt: new(int64(1))}}
		r.drive(t, models.OmOperationSucceeded)
	})
}

func TestOwnDeadRestoreIsLeftOut(t *testing.T) {
	t.Parallel()
	const unnamed = "unnamed"
	over := restoreProgress{Restarted: true}
	for name, tc := range map[string]struct {
		state    models.OmRestoreState
		progress restoreProgress
		kind     string
		backup   string
		want     bool
	}{
		"a lost one, for a check":                      {state: models.OmRestoreLost, progress: over, kind: restoreCheckKind, want: true},
		"a lost one, for a run":                        {state: models.OmRestoreLost, progress: over, kind: restoreRunKind, want: true},
		"a failed one after a restart":                 {state: models.OmRestoreFailed, progress: over, kind: restoreCheckKind, want: true},
		"a failed one whose agents were not restarted": {state: models.OmRestoreFailed, kind: restoreCheckKind},
		"one that may go on":                           {state: models.OmRestoreUnfenced, progress: over, kind: restoreCheckKind},
		"one of another backup":                        {state: models.OmRestoreLost, progress: over, kind: restoreCheckKind, backup: "2026-01-01T00:00:00Z"},
		"one that left only its lock":                  {state: models.OmRestoreNotStarted, progress: over, kind: restoreCheckKind, backup: unnamed, want: true},
		"one that left only its lock, for a backup":    {state: models.OmRestoreNotStarted, progress: over, kind: backupRunKind, backup: unnamed},
		"one that did not start and left no lock":      {state: models.OmRestoreNotStarted, kind: restoreCheckKind, backup: unnamed},
		"a recorded one after one without a record":    {state: models.OmRestoreNotStarted, progress: over, kind: restoreCheckKind},
		"a lost one, for a backup":                     {state: models.OmRestoreLost, progress: over, kind: backupRunKind},
		"a lost one, for a delete":                     {state: models.OmRestoreLost, progress: over, kind: backupDeleteKind},
		"a lost one beside an agent of another user":   {state: models.OmRestoreLost, kind: restoreCheckKind},
		"a lost one that PBM names no backup of":       {state: models.OmRestoreLost, progress: over, kind: restoreCheckKind, backup: unnamed, want: true},
		"one that may go on and has no name":           {state: models.OmRestoreUnfenced, progress: over, kind: restoreCheckKind, backup: unnamed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newPbmCluster(t, db)
			insertRestoreRow(t, db, f, tc.state, tc.progress)
			found := stalled(pbmLockRestore)
			found.Running.Name = cmp.Or(tc.backup, testBackupName)
			if tc.backup == unnamed {
				found.Running.Name = ""
			}
			executor := &pbmStepExecutor{db: db, op: &models.OmOperation{ID: uuid.NewString(), Kind: tc.kind}}
			require.NoError(t, executor.leaveOutOwn(found, f.clusterID, &pbmStepRef{}))
			assert.Equal(t, tc.want, found.Running == nil)
		})
	}

	t.Run("but not one that is alive", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newPbmCluster(t, db)
		insertRestoreRow(t, db, f, models.OmRestoreLost, over)
		found := stalled(pbmLockRestore)
		found.Running.Name, found.Running.Stalled = testBackupName, false
		executor := &pbmStepExecutor{db: db, op: &models.OmOperation{ID: uuid.NewString(), Kind: restoreCheckKind}}
		require.NoError(t, executor.leaveOutOwn(found, f.clusterID, &pbmStepRef{}))
		assert.NotNil(t, found.Running)
	})

	t.Run("nor an unnamed one when PMM sent none", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newPbmCluster(t, db)
		found := stalled(pbmLockRestore)
		executor := &pbmStepExecutor{db: db, op: &models.OmOperation{ID: uuid.NewString(), Kind: restoreCheckKind}}
		require.NoError(t, executor.leaveOutOwn(found, f.clusterID, &pbmStepRef{}))
		assert.NotNil(t, found.Running)
	})

	t.Run("fails when it cannot read the restores", func(t *testing.T) {
		const text = "restore.run op-1: failed to read the last restore of cluster c: sql: database is closed"
		executor := &pbmStepExecutor{db: closedOmDB(t), op: &models.OmOperation{ID: "op-1", Kind: restoreRunKind}}
		require.EqualError(t, executor.leaveOutOwn(stalled(pbmLockRestore), "c", &pbmStepRef{}), text)
		run := &restoreRun{pbmStepExecutor: executor, params: pbmParams{ClusterID: "c"}}
		_, err := run.stalledWork(&restoreState{Locks: []restoreLock{{Type: pbmLockRestore}}})
		require.EqualError(t, err, text)
	})
}

func TestDiedUnrecordedMatchesTheMember(t *testing.T) {
	for member, node := range map[string]string{
		"node-a":              "node-a:27017",
		"node-a:27017":        "node-a:27017",
		"node-a.example.com":  "NODE-A.example.com:27017",
		"pmm-client-bk10s0":   "pmm-client-bk10s0:27017",
		"pmm_client_1":        "pmm_client_1:27017",
		"10.0.0.1":            "10.0.0.1:27017",
		"[2001:db8::1]:27017": "[2001:db8::1]:27017",
	} {
		t.Run(member, func(t *testing.T) {
			beat := int64(1)
			run := &restoreRun{
				params: pbmParams{Members: []pbmMember{{Host: "other"}, {Host: member}}},
				p:      &restoreProgress{OwnCommand: "command-1", LockBeat: &beat},
			}
			lock := restoreLock{ID: "command-1", Type: pbmLockRestore, Node: node, HeartbeatAt: &beat}
			assert.True(t, run.diedUnrecorded(&restoreState{ClusterTime: 100}, lock))
		})
	}
}

func TestRestoreAfterOneThatDied(t *testing.T) {
	t.Parallel()
	dead := restoreRecord{Status: "running", DataDropped: true, HeartbeatAt: new(int64(1))}
	lock := restoreLock{ID: "command-1", Type: pbmLockRestore, Node: "node-a:27018", HeartbeatAt: new(int64(1))}
	died := func(t *testing.T) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, dead}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.state.Locks = []restoreLock{lock}
		assert.Equal(t, "restore_lost", r.drive(t, models.OmOperationFailed).GetFailureReason())
		require.Equal(t, []restoreLock{lock}, r.sim.state.Locks, "its lock stays")
		r.another(t)
		return r
	}

	// diedUnrecorded is a restore that PBM has taken the lock for, whose agent died before PBM had a record of it.
	diedUnrecorded := func(t *testing.T) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		r.sim.script = nil
		r.driveTo(t, restoreStartStep, phaseConfirm)
		r.sim.state.Locks = []restoreLock{lock}
		return r
	}

	t.Run("goes well", func(t *testing.T) {
		t.Parallel()
		r := died(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("goes well also after PBM gave up on the agent of the first", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		lost := restoreRecord{Status: pbmRestoreError, DataDropped: true, ErrorCode: new(restoreErrorAgentLost)}
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, lost}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.state.Locks = []restoreLock{lock}
		assert.Equal(t, "restore_failed", r.drive(t, models.OmOperationFailed).GetFailureReason())
		r.another(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	})

	// diedStarting is another restore after one whose agent died before PBM had read the backup.
	diedStarting := func(t *testing.T, foreign int) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		r.sim.foreign = foreign
		r.sim.script = []restoreRecord{{Status: "starting"}, {Status: "starting", HeartbeatAt: new(int64(1))}}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.state.Locks = []restoreLock{lock}
		assert.Equal(t, "restore_lost", r.drive(t, models.OmOperationFailed).GetFailureReason())
		require.Equal(t, &backupRunning{Type: "restore", Stalled: true}, r.sim.running(), "PBM names no backup")
		r.another(t)
		return r
	}

	t.Run("goes well also when the first had not read its backup", func(t *testing.T) {
		t.Parallel()
		r := diedStarting(t, 0)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("is not sent over an unnamed one from outside PMM", func(t *testing.T) {
		t.Parallel()
		r := diedStarting(t, 0)
		r.sim.state.Locks = []restoreLock{{ID: "command-9", Type: pbmLockRestore, HeartbeatAt: new(int64(1))}}
		assert.Equal(t, "pbm_restore_stalled", r.drive(t, models.OmOperationFailed).GetFailureReason())
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("is not sent while an agent of another user may still run the first", func(t *testing.T) {
		t.Parallel()
		r := diedStarting(t, 1)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_not_ready", failed.GetFailureReason())
		assert.Contains(t, failed.GetErrorDetail(), "(pbm_restore_stalled)")
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("an agent of another user on any restarted member rules out that the first is over", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepAgentRestart] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			r.sim.foreign = 0
			if req.Target == "exec-0" {
				r.sim.foreign = 1
			}
			return nil
		}
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, dead}
		assert.Equal(t, "restore_lost", r.drive(t, models.OmOperationFailed).GetFailureReason())
		assert.Equal(t, 2, r.sim.count(pbmHostStepAgentRestart, agentActionRestart))
		restore, err := ownDeadRestore(r.db.Querier, r.clusterID, uuid.NewString())
		require.NoError(t, err)
		assert.Nil(t, restore)
	})

	for name, foreign := range map[string]map[string]int{"first": {"exec-0": 1}, "last": {"exec-1": 1}} {
		t.Run("one whose lock has no record stays unknown when the "+name+" member runs an agent of another user", func(t *testing.T) {
			t.Parallel()
			r := diedUnrecorded(t)
			r.sim.answer[pbmHostStepAgentRestart] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
				r.sim.foreign = foreign[req.Target]
				return nil
			}
			assert.Equal(t, "start_unknown", r.failsLate(t).GetFailureReason())
			assert.Equal(t, 2, r.sim.count(pbmHostStepAgentRestart, agentActionRestart))
		})
	}

	for name, change := range map[string]func(r *restoreRunTest){
		"has another id":                    func(r *restoreRunTest) { r.sim.state.Locks[0].ID = "command-9" },
		"is of a member PMM does not know":  func(r *restoreRunTest) { r.sim.state.Locks[0].Node = "node-z:27018" },
		"names no member":                   func(r *restoreRunTest) { r.sim.state.Locks[0].Node = "" },
		"moved during the restarts":         func(r *restoreRunTest) { r.sim.state.Locks[0].HeartbeatAt = new(int64(2)) },
		"was not there before the restarts": func(r *restoreRunTest) { r.change(t, func(p *restoreProgress) { p.LockBeat = nil }) },
		"cannot be matched to the command":  func(r *restoreRunTest) { r.change(t, func(p *restoreProgress) { p.OwnCommand = "" }) },
	} {
		t.Run("one stays unknown when its lock "+name, func(t *testing.T) {
			t.Parallel()
			r := diedUnrecorded(t)
			r.reaches(t, phaseSettle)
			change(r)
			assert.Equal(t, "start_unknown", r.failsLate(t).GetFailureReason())
			assert.Equal(t, models.OmRestoreUnknown, r.restore(t).State)
			assert.False(t, r.progress(t).Restarted)
		})
	}

	t.Run("one stays unknown when its lock was alive right before the reading", func(t *testing.T) {
		t.Parallel()
		r := diedUnrecorded(t)
		r.reaches(t, phaseSettle)
		beat := r.sim.state.ClusterTime + 60 - restoreSilentAfter
		r.sim.state.Locks[0].HeartbeatAt = &beat
		r.change(t, func(p *restoreProgress) { p.LockBeat = &beat })
		r.passes(t, time.Minute)
		assert.Equal(t, "start_unknown", r.drive(t, models.OmOperationFailed).GetFailureReason())
	})

	t.Run("one whose record appears after the restarts is followed", func(t *testing.T) {
		t.Parallel()
		r := diedUnrecorded(t)
		r.reaches(t, phaseSettle)
		r.sim.state.Records = []restoreRecord{{ID: "command-1", Name: r.sim.name, Status: "running", HeartbeatAt: new(r.sim.state.ClusterTime + 3600)}}
		for range 4 {
			r.passes(t, time.Minute)
			r.runner.Tick(t.Context())
		}
		assert.Equal(t, models.OmRestoreRunning, r.restore(t).State)
	})

	t.Run("one that left only its lock did not start, and writes are allowed again", func(t *testing.T) {
		t.Parallel()
		r := diedUnrecorded(t)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.Equal(t, "PBM did not start the restore. Nothing was changed. Restore again, or abandon this restore; if you abandon it, "+
			"apply the cluster's backup settings again before the next backup, even if they are unchanged", failed.GetErrorDetail())
		assert.Equal(t, models.OmRestoreNotStarted, r.restore(t).State)
		assert.Equal(t, []restoreLock{lock}, r.sim.state.Locks, "its lock stays")
		assert.Empty(t, r.sim.state.Commands)
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		shown, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		assert.True(t, shown.CanRestoreAgain)
		assert.Empty(t, shown.WriteBlockStaysReason)
		scheduler := &ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}
		scheduler.reconcileRestores(t.Context())
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.NotEmpty(t, lift)
	})

	// notStarted is another restore after one that left only its lock.
	notStarted := func(t *testing.T) *restoreRunTest {
		t.Helper()
		r := diedUnrecorded(t)
		require.Equal(t, "restore_not_started", r.failsLate(t).GetFailureReason())
		require.Equal(t, &backupRunning{Type: "restore", Stalled: true}, r.sim.running())
		r.another(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}}
		return r
	}

	t.Run("goes well after one that left only its lock", func(t *testing.T) {
		t.Parallel()
		r := notStarted(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("is not sent over a lock of another id after one that left only its lock", func(t *testing.T) {
		t.Parallel()
		r := notStarted(t)
		r.sim.state.Locks = []restoreLock{{ID: "command-9", Type: pbmLockRestore, HeartbeatAt: new(int64(1))}}
		assert.Equal(t, "pbm_restore_stalled", r.drive(t, models.OmOperationFailed).GetFailureReason())
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	for name, tc := range map[string]struct{ kept, reason string }{
		"finds that it did not start by the id that PMM kept": {kept: "command-1", reason: "restore_not_started"},
		"leaves it unknown without the id":                    {reason: "start_unknown"},
	} {
		t.Run("a resume after the command is gone "+name, func(t *testing.T) {
			t.Parallel()
			r := diedUnrecorded(t)
			r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
			require.Equal(t, "start_unknown", r.failsLate(t).GetFailureReason())
			require.Empty(t, r.sim.state.Commands)
			require.Equal(t, "command-1", r.progress(t).OwnCommand)
			delete(r.sim.answer, pbmHostStepAgentRestart)
			r.change(t, func(p *restoreProgress) { p.OwnCommand, p.LockBeat = tc.kept, nil })
			require.NoError(t, r.resume(t))
			assert.Equal(t, tc.reason, r.failsLate(t).GetFailureReason())
			assert.Equal(t, tc.kept, r.progress(t).OwnCommand)
			assert.Equal(t, tc.kept != "", r.progress(t).Restarted)
			assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
		})
	}

	t.Run("one that did not start and left no lock hides no earlier one", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newPbmCluster(t, db)
		insertRestoreRow(t, db, f, models.OmRestoreLost, restoreProgress{Restarted: true, OwnCommand: "command-1"})
		insertRestoreRow(t, db, f, models.OmRestoreNotStarted, restoreProgress{OwnCommand: "command-2"})
		restore, err := ownDeadRestore(db.Querier, f.clusterID, uuid.NewString())
		require.NoError(t, err)
		require.NotNil(t, restore)
		assert.Equal(t, models.OmRestoreLost, restore.State)
		assert.True(t, restore.holds(&restoreState{}, lock))
	})

	t.Run("is not sent over a dead one from outside PMM of the same backup", func(t *testing.T) {
		t.Parallel()
		r := died(t)
		r.driveTo(t, restoreStartStep, phaseClock)
		r.sim.state.Locks = []restoreLock{{ID: "command-9", Type: pbmLockRestore, HeartbeatAt: new(int64(1))}}
		assert.Equal(t, "pbm_restore_stalled", r.drive(t, models.OmOperationFailed).GetFailureReason())
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("counts as not started though the lock of the first is there", func(t *testing.T) {
		t.Parallel()
		r := died(t)
		r.driveTo(t, restoreStartStep, phaseConfirm)
		r.sim.script, r.sim.state.Locks = nil, []restoreLock{lock}
		r.sim.state.Records = r.sim.state.Records[:1]
		assert.Equal(t, "restore_not_started", r.failsLate(t).GetFailureReason())
		restore, err := ownDeadRestore(r.db.Querier, r.clusterID, uuid.NewString())
		require.NoError(t, err)
		require.NotNil(t, restore)
		assert.Equal(t, models.OmRestoreLost, restore.State, "the lock is of the first")
	})
}

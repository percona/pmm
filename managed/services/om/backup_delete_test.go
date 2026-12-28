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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// newBackupDelete is a running delete of a backup found on the cluster.
func newBackupDelete(t *testing.T) (backupRun, *models.OmBackup) {
	t.Helper()
	run := newBackupOperation(t, backupDeleteKind)
	backup := insertBackup(t, run.db, run.clusterID, testBackupName, func(backup *models.OmBackup) {
		backup.DeleteOperationID = &run.op.ID
	})
	params := pbmParamsOf(run.op)
	params.Delete = &backupDeleteParams{BackupID: backup.ID, Name: backup.Name}
	run.op.Params = encodeJSON(params)
	return run, backup
}

// insertSeenBackup records a backup that a scan has listed since the cluster's storage was applied.
func insertSeenBackup(t *testing.T, db *reform.DB, clusterID, name string, change func(*models.OmBackup)) *models.OmBackup {
	t.Helper()
	return insertBackup(t, db, clusterID, name, func(backup *models.OmBackup) {
		backup.LastSeenAt = new(models.Now().Add(time.Second))
		if change != nil {
			change(backup)
		}
	})
}

func (f configureFixture) deleteBackup(t *testing.T, backupID string) (string, error) {
	t.Helper()
	resp, err := f.svc.DeleteBackup(callerContext(t), &omv1.DeleteBackupRequest{BackupId: backupID})
	return resp.GetOperationId(), err
}

func TestDeleteBackup(t *testing.T) {
	t.Parallel()
	t.Run("seals the backup, holds its record, and returns the open delete, with backups switched off for the cluster", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{backupEnabledKey: "false"})
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		other := insertSeenBackup(t, db, f.clusterID, "2026-12-10T13:47:28Z", nil)
		operationID, err := f.deleteBackup(t, backup.ID)
		require.NoError(t, err)

		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.Equal(t, "backup.delete", op.Kind)
		assert.Equal(t, models.OmOperationChecking, op.Status)
		assert.WithinDuration(t, time.Now().Add(30*time.Minute), *op.DeadlineAt, time.Minute)
		params := pbmParamsOf(op)
		assert.Equal(t, &backupDeleteParams{BackupID: backup.ID, Name: testBackupName}, params.Delete)
		assert.Equal(t, defaultPBMVersion, params.PbmVersion)
		assert.Len(t, params.Members, 2)
		require.NoError(t, db.Reload(backup))
		assert.Equal(t, operationID, pointer.GetString(backup.DeleteOperationID))
		assertPbmCheckWaitsForFreshScan(t, db, operationID, BackupDeleteKind())

		again, err := f.deleteBackup(t, backup.ID)
		require.NoError(t, err)
		assert.Equal(t, operationID, again)
		busy := "cluster " + f.clusterID + ": backup.delete operation " + operationID + " failed and is still open; end it first"
		_, err = f.deleteBackup(t, other.ID)
		assertStatus(t, err, codes.FailedPrecondition, busy)
		_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, busy)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, f.clusterID) })
		assertStatus(t, err, codes.FailedPrecondition, busy)
	})

	for name, tc := range map[string]struct {
		change func(*models.OmBackup)
		code   codes.Code
		text   string
	}{
		"a deleted backup": {
			change: func(backup *models.OmBackup) {
				backup.Status, backup.DeletedAt = models.OmBackupDeleted, new(models.Now())
			},
			code: codes.NotFound, text: "backup {id} was not found",
		},
		"a running backup": {
			change: func(backup *models.OmBackup) { backup.Status = models.OmBackupRunning },
			code:   codes.FailedPrecondition, text: "backup " + testBackupName + " is still running",
		},
		"a missing backup": {
			change: func(backup *models.OmBackup) { backup.Status = models.OmBackupMissing },
			code:   codes.FailedPrecondition, text: "PBM does not list backup " + testBackupName + " in the cluster's storage",
		},
		"a backup no read has listed": {
			change: func(backup *models.OmBackup) { backup.LastSeenAt = nil },
			code:   codes.FailedPrecondition, text: "PMM has not seen backup " + testBackupName + " since the backup settings of cluster {cluster} changed; the next scan checks it",
		},
		"a backup last listed before the storage changed": {
			change: func(backup *models.OmBackup) { backup.LastSeenAt = new(models.Now().Add(-time.Hour)) },
			code:   codes.FailedPrecondition, text: "PMM has not seen backup " + testBackupName + " since the backup settings of cluster {cluster} changed; the next scan checks it",
		},
		"an incremental backup": {
			change: func(backup *models.OmBackup) { backup.BackupType = "incremental" },
			code:   codes.FailedPrecondition,
			text: "backup " + testBackupName + " is incremental, and PBM deletes an incremental backup together with every " +
				"backup that builds on it, so PMM does not delete it",
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyFixture(t, db)
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, tc.change)
			_, err := f.deleteBackup(t, backup.ID)
			assertStatus(t, err, tc.code, strings.NewReplacer("{id}", backup.ID, "{cluster}", f.clusterID).Replace(tc.text))
		})
	}

	t.Run("refuses a backup last listed before a configure that failed on the storage", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		op := insertClusterOp(t, db, f.clusterID, pbmConfigureKind, models.OmOperationAbandoned, s3Location("another", "path"))
		insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepFailed, pbmStepRef{})
		_, err := db.Exec("UPDATE om_operations SET finished_at = now() + interval '1 minute' WHERE id = $1", op.ID)
		require.NoError(t, err)
		_, err = f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "PMM has not seen backup "+testBackupName+" since the backup settings of cluster "+
			f.clusterID+" changed; the next scan checks it")
	})

	t.Run("fails when it cannot read when PBM was configured", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		_, err := db.Exec("ALTER TABLE om_operation_steps RENAME TO elsewhere")
		require.NoError(t, err)
		_, err = f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.Internal, `failed to read when PBM was configured: pq: relation "om_operation_steps" does not exist at column 114 (42P01)`)
	})

	t.Run("refuses while no storage is applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		_, err := f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "PBM on cluster "+f.clusterID+" has no backup storage applied yet")
	})

	t.Run("refuses a found backup, not one it took, while the path overlaps another cluster's", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		found := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		taken := insertSeenBackup(t, db, f.clusterID, "2026-12-10T13:47:28Z", func(backup *models.OmBackup) {
			backup.Origin = models.OmBackupOnDemand
		})
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, s3Location(hostStorageProto.S3.Bucket, ""), false)
		_, err := f.deleteBackup(t, found.ID)
		assertStatus(t, err, codes.FailedPrecondition, "PMM cannot tell which cluster backup "+testBackupName+" belongs to, as the "+
			"storage path of cluster "+f.clusterID+" overlaps a path of cluster 'orders' ("+otherID+"), so PMM does not delete it; delete "+
			"it with the pbm CLI if it is this cluster's")
		_, err = f.runBackup(t)
		require.Error(t, err)
		_, err = f.deleteBackup(t, taken.ID)
		require.NoError(t, err)
	})

	for name, warnings := range map[string]string{"failed": `[]`, "stalled": `["stalled"]`} {
		t.Run("takes a "+name+" backup", func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyFixture(t, db)
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, func(backup *models.OmBackup) {
				backup.Status, backup.Warnings = models.OmBackupFailed, []byte(warnings)
			})
			_, err := f.deleteBackup(t, backup.ID)
			require.NoError(t, err)
		})
	}

	t.Run("refuses an unknown backup", func(t *testing.T) {
		t.Parallel()
		f, _ := readyFixture(t, parallelTestDB(t))
		for _, id := range []string{uuid.NewString(), testBackupName} {
			_, err := f.deleteBackup(t, id)
			assertStatus(t, err, codes.NotFound, "backup "+id+" was not found")
		}
	})

	t.Run("refuses a cluster PMM installed no PBM on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return setBackupOwner(tx, f.clusterID, backupOwnerExternal, f.creatorID(t, db))
		}))
		_, err := f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition,
			"backups of cluster "+f.clusterID+" can be deleted only once PMM has installed PBM on it")
	})

	t.Run("refuses while backup is switched off for this PMM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
		_, err := f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "backup is switched off for this PMM")
	})

	t.Run("refuses while a backup is open", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		operationID, err := f.runBackup(t)
		require.NoError(t, err)
		_, err = f.deleteBackup(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with backup.run operation "+operationID)
	})
}

// deleting is a status of a PBM that runs a delete and lists the names.
func deleting(names ...string) *pbmHostStepResult {
	result := listing(names...)
	result.Running = &backupRunning{Type: "delete"}
	return result
}

func TestBackupDeleteCheckStep(t *testing.T) {
	t.Parallel()
	listed := func(change func(*backupSnapshot)) *pbmHostStepResult {
		result := listing(testBackupName)
		change(&result.Snapshots[0])
		return result
	}
	for name, tc := range map[string]struct {
		result *pbmHostStepResult
		want   StepResultKind
		reason string
		text   string
	}{
		"passes a logical backup":  {result: listing(testBackupName), want: StepResultOk},
		"passes a physical backup": {result: listed(func(b *backupSnapshot) { b.Type = "physical" }), want: StepResultOk},
		"waits for a list PBM is reading anew": {
			result: statusResult(func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "resync"} }), want: StepResultTimedOut,
		},
		"refuses a backup that turned out to be incremental": {
			result: listed(func(b *backupSnapshot) { b.Type = "incremental" }), want: StepResultFailed, reason: "backup_type_changed",
			text: "PBM lists the backup as another type than PMM deletes",
		},
		"refuses a backup of a type PMM does not know": {
			result: listed(func(b *backupSnapshot) { b.Type = "" }), want: StepResultFailed, reason: "backup_type_changed",
			text: "PBM lists the backup as another type than PMM deletes",
		},
		"refuses a backup PBM does not list": {
			result: listing("2026-12-10T13:47:28Z"), want: StepResultFailed, reason: "backup_missing",
			text: "PBM no longer knows backup " + testBackupName,
		},
		"refuses while PBM runs something": {
			result: statusResult(func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "restore"} }),
			want:   StepResultFailed, reason: "pbm_busy", text: "PBM was running another operation on the cluster, so the backup was not deleted; resume once it has ended",
		},
		"refuses without a storage": {
			result: statusResult(func(result *pbmHostStepResult) { result.Configured = false }), want: StepResultFailed,
			reason: "not_configured", text: "PBM on the cluster has no storage configured",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := run.begin(t, backupDeleteCheckStep)
			kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, tc.result)
			require.Equal(t, tc.want, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			if tc.want == StepResultFailed {
				assert.Equal(t, tc.text, run.failure(t, backupDeleteCheckStep, ref))
			}
		})
	}

	for name, tc := range map[string]struct {
		newer  *backupSnapshot
		reason string
	}{
		"passes while PBM lists the newer backup as done": {newer: &backupSnapshot{Status: "done"}},
		"refuses once PBM does not list the newer backup": {reason: "newer_backup_gone"},
		"refuses once the newer backup lost its files":    {newer: &backupSnapshot{Status: "error", ErrorCode: "failed"}, reason: "newer_backup_gone"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const newer = "2026-12-10T13:47:28Z"
			run, _ := newBackupDelete(t)
			params := pbmParamsOf(run.op)
			params.Delete.ReliesOn = []string{newer}
			run.op.Params = encodeJSON(params)
			result := listing(testBackupName)
			if tc.newer != nil {
				tc.newer.Name, tc.newer.Type = newer, backupTypeLogical
				result.Snapshots = append(result.Snapshots, *tc.newer)
			}
			key := run.begin(t, backupDeleteCheckStep)
			kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, result)
			assert.Equal(t, tc.reason, ref.Reason)
			if tc.reason == "" {
				assert.Equal(t, StepResultOk, kind)
				return
			}
			assert.Equal(t, StepResultFailed, kind)
			assert.Equal(t, "PBM no longer lists a newer good backup for which the policy lets this one go, so PMM kept it",
				run.failure(t, backupDeleteCheckStep, ref))
		})
	}

	t.Run("passes a dead backup that PBM still names as running, once the stall has held for five minutes", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteCheckStep)
		for i := range 3 {
			run.readNow(t, key)
			kind, _ := run.reads(t, backupDeleteCheckStep, key, fmt.Sprintf("%s/%d", key, i), extensionsPbmHostStepParams{}, stalledListing(testBackupName))
			require.Equal(t, StepResultTimedOut, kind)
		}
		run.readNow(t, key)
		run.change(t, key, func(ref *pbmStepRef) { ref.StalledAt = new(ref.StalledAt.Add(-backupStalledFor)) })
		kind, _ := run.reads(t, backupDeleteCheckStep, key, key+"/3", extensionsPbmHostStepParams{}, stalledListing(testBackupName))
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("passes a backup while PBM still names another, dead one as running", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteCheckStep)
		kind, _ := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{},
			stalledListing("2026-12-10T13:47:28Z", testBackupName))
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("passes a backup an earlier delete of the operation may have removed", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepFailed, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
		key := run.begin(t, backupDeleteCheckStep)
		kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, listing())
		assert.Equal(t, StepResultOk, kind)
		assert.True(t, ref.Gone)
	})

	t.Run("passes a backup a lost send may have removed though a later one found no pmm-agent", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepFailed, pbmStepRef{SendLost: true, Reason: "no_agent_connected"})
		key := run.begin(t, backupDeleteCheckStep)
		kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, listing())
		assert.Equal(t, StepResultOk, kind)
		assert.True(t, ref.Gone)
	})

	t.Run("passes a backup an earlier delete removed while PBM still runs a delete", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
		key := run.begin(t, backupDeleteCheckStep)
		kind, ref := run.reads(t, backupDeleteCheckStep, key, key+"/0", extensionsPbmHostStepParams{}, deleting())
		assert.Equal(t, StepResultOk, kind)
		assert.True(t, ref.Gone)
	})

	t.Run("fails when the delete step cannot be read", func(t *testing.T) {
		executor := &pbmStepExecutor{db: closedOmDB(t), op: &models.OmOperation{ID: "op-1", Kind: backupDeleteKind}}
		_, err := executor.deleteSent()
		require.EqualError(t, err, "backup.delete op-1: failed to read the delete step: sql: database is closed")
	})

	t.Run("comes before every delete", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		check, send := run.runPlan(-1, backupDeleteCheckStep).stepKey(), run.runPlan(-1, backupDeleteStep).stepKey()
		steps := backupDeleteSteps(run.op)
		assert.Equal(t, []StepKey{check, send}, []StepKey{steps[0].stepKey(), steps[1].stepKey()})
		run.attempt(t, backupDeleteStep, models.OmStepFailed, pbmStepRef{})
		keys, err := backupDeleteReopenOnResume(run.db.Querier, run.op)
		require.NoError(t, err)
		assert.Equal(t, []StepKey{check}, keys)
	})
}

func TestBackupDeleteStep(t *testing.T) {
	t.Parallel()
	named := extensionsPbmHostStepParams{Name: testBackupName}
	absent := func() *pbmHostStepResult {
		result := &pbmHostStepResult{}
		result.Kind = pbmHostStepDeleteBackup
		return result
	}

	t.Run("deletes the backup through one member", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		kind, _ := run.reads(t, backupDeleteStep, key, key+"/0", named, absent())
		assert.Equal(t, StepResultOk, kind)
	})

	for reason, text := range map[string]string{
		"pbm_busy":       "PBM was running another operation on the cluster and did not delete the backup",
		"backup_running": "the backup is still running",
		"pitr_base":      "PBM keeps this backup as the base of point-in-time recovery",
		"delete_refused": "PBM refused to delete the backup",
		"not_configured": "PBM on the cluster has no storage configured",
	} {
		t.Run("fails on "+reason, func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := run.begin(t, backupDeleteStep)
			run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
			run.tick(t, backupDeleteStep, key)
			run.ends("sub-1", hostStepObserveFailed, reason, nil)
			kind, ref := run.tick(t, backupDeleteStep, key)
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, text, run.failure(t, backupDeleteStep, ref))
		})
	}

	t.Run("leaves an outcome that proves nothing to the next step", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
		run.tick(t, backupDeleteStep, key)
		run.ends("sub-1", hostStepObserveFailed, "no_outcome", nil)
		kind, _ := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultOk, kind)
	})

	// lost sends the delete, whose answer is lost.
	lost := func(t *testing.T, run backupRun) string {
		t.Helper()
		key := run.begin(t, backupDeleteStep)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepDeleteBackup,
			extensionsPbmHostStepParams{Name: testBackupName, OS: "ubuntu"}, nil)).Return(nil, assertError("no answer")).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupDeleteStep), key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = no answer")
		return key
	}

	for name, tc := range map[string]struct {
		status string
		reason string
		want   StepResultKind
	}{
		"passes on a busy PBM":                    {hostStepObserveFailed, "pbm_busy", StepResultOk},
		"passes on a host without a connection":   {hostStepObserveFailed, "no_connection", StepResultOk},
		"passes on a host without a tmpfs":        {hostStepObserveFailed, "no_tmpfs", StepResultOk},
		"passes on a host that blocks the step":   {hostStepObserveBlocked, "privilege", StepResultOk},
		"fails on a backup PBM refuses to delete": {hostStepObserveFailed, "pitr_base", StepResultFailed},
	} {
		t.Run(name+" when a send to another member may have reached PBM", func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := lost(t, run)
			run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
			run.tick(t, backupDeleteStep, key)
			run.sends(key+"/1", 0, pbmHostStepDeleteBackup, named, accepted("sub-1"))
			run.tick(t, backupDeleteStep, key)
			run.ends("sub-1", tc.status, tc.reason, nil)
			kind, _ := run.tick(t, backupDeleteStep, key)
			assert.Equal(t, tc.want, kind)
		})
	}

	for name, tc := range map[string]struct {
		status string
		reason string
		want   StepResultKind
	}{
		"fails on a busy PBM":                  {hostStepObserveFailed, "pbm_busy", StepResultFailed},
		"fails on a host without a connection": {hostStepObserveFailed, "no_connection", StepResultFailed},
		"blocks on a host that blocks it":      {hostStepObserveBlocked, "privilege", StepResultBlocked},
	} {
		t.Run(name+" when the repeated send found the step of the lost one", func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := lost(t, run)
			run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
			run.tick(t, backupDeleteStep, key)
			run.ends("sub-1", tc.status, tc.reason, nil)
			kind, ref := run.tick(t, backupDeleteStep, key)
			assert.Equal(t, tc.want, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.False(t, ref.SendLost)
		})
	}

	t.Run("fails on a busy PBM when the only member was away before it answered the repeated send", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := lost(t, run)
		run.change(t, key, func(ref *pbmStepRef) { ref.Targets = []int{1} })
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		run.tick(t, backupDeleteStep, key)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
		run.tick(t, backupDeleteStep, key)
		run.ends("sub-1", hostStepObserveFailed, "pbm_busy", nil)
		kind, _ := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultFailed, kind)
	})

	t.Run("counts no send that never left", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.neverLeaves(t, backupDeleteStep, key, key+"/0", pbmHostStepDeleteBackup, named)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.False(t, sent)
	})

	t.Run("still counts a lost send after one that never left", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := lost(t, run)
		run.neverLeaves(t, backupDeleteStep, key, key+"/0", pbmHostStepDeleteBackup, named)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.True(t, sent)
	})

	t.Run("stores no send when the elevation cannot be read", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.reader.errs = map[string]error{run.memberIDs[1]: errConnectionReset}
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupDeleteStep), key)
		require.EqualError(t, err, fmt.Sprintf("backup.delete %s: failed to read the elevation of member %s: connection reset",
			run.op.ID, run.memberIDs[1]))
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.False(t, sent)
	})

	for _, reason := range []string{"no_connection", "no_tmpfs"} {
		t.Run("fails on a host with "+reason+" when it got the only send", func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := run.begin(t, backupDeleteStep)
			run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
			run.tick(t, backupDeleteStep, key)
			run.ends("sub-1", hostStepObserveFailed, reason, nil)
			kind, ref := run.tick(t, backupDeleteStep, key)
			assert.Equal(t, StepResultFailed, kind)
			assert.Equal(t, reason, ref.Reason)
		})
	}

	privilege := &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}
	t.Run("leaves a lost send to the next step when the next is refused for its privilege", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := lost(t, run)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, privilege)
		kind, ref := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultOk, kind)
		assert.NotNil(t, ref.Sent)
	})

	t.Run("blocks when its only send is refused for its privilege", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, privilege)
		kind, ref := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultBlocked, kind)
		assert.Nil(t, ref.Sent)
	})

	t.Run("sends to the next member on an unavailable target and still counts the lost send", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := lost(t, run)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		kind, ref := run.tick(t, backupDeleteStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		run.sends(key+"/1", 0, pbmHostStepDeleteBackup, named, privilege)
		kind, ref = run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultOk, kind)
		assert.True(t, ref.SendLost)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.True(t, sent)
	})

	t.Run("counts no lost send when each was refused", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		run.tick(t, backupDeleteStep, key)
		run.sends(key+"/1", 0, pbmHostStepDeleteBackup, named, privilege)
		kind, ref := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultBlocked, kind)
		assert.False(t, ref.SendLost)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.False(t, sent)
	})

	t.Run("blocks after a lost send once no member has been connected for three minutes", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := lost(t, run)
		run.change(t, key, func(ref *pbmStepRef) {
			now := time.Now()
			ref.Refused, ref.RefusedAt, ref.LastRefusal = 1, new(now.Add(-pbmRefusalWindow)), &now
		})
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		kind, ref := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultBlocked, kind)
		assert.Equal(t, "no_agent_connected", ref.Reason)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.True(t, sent)
	})

	t.Run("fails on a host that blocks the only send", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, accepted("sub-1"))
		run.tick(t, backupDeleteStep, key)
		run.ends("sub-1", hostStepObserveBlocked, "privilege", nil)
		kind, _ := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultBlocked, kind)
	})

	for reason, change := range map[string]func(t *testing.T, run backupRun){
		"storage_path_shared": func(t *testing.T, run backupRun) {
			t.Helper()
			recordLocation(t, run.db, run.clusterID, s3Location("backups", "shared"), false)
			recordLocation(t, run.db, newOtherCluster(t, run.db, "other", models.OmClusterRemoved), s3Location("backups", "shared"), false)
		},
		"backup_record_changed": func(t *testing.T, run backupRun) {
			t.Helper()
			_, err := run.db.Exec("UPDATE om_cluster_members SET removed_at = now()")
			require.NoError(t, err)
		},
	} {
		t.Run("leaves a lost send to the next step on "+reason, func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := lost(t, run)
			change(t, run)
			kind, ref := run.tick(t, backupDeleteStep, key)
			assert.Equal(t, StepResultOk, kind)
			assert.Equal(t, reason, ref.Reason)
			assert.NotNil(t, ref.Sent)
		})

		t.Run("counts no send when the first is refused for "+reason, func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			key := run.begin(t, backupDeleteStep)
			change(t, run)
			kind, ref := run.tick(t, backupDeleteStep, key)
			assert.Equal(t, StepResultFailed, kind)
			assert.Equal(t, reason, ref.Reason)
			sent, err := run.executor.deleteSent()
			require.NoError(t, err)
			assert.False(t, sent)
		})
	}

	t.Run("sends nothing for the clock once the backup is kept", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.op.Trigger = models.OmTriggerPolicy
		kind, ref := run.tick(t, backupDeleteStep, run.begin(t, backupDeleteStep))
		assert.Equal(t, StepResultFailed, kind)
		assert.Nil(t, ref.Sent)
		assert.Equal(t, "the backup policy keeps the backup now, so PMM did not delete it", run.failure(t, backupDeleteStep, ref))
	})

	t.Run("sends nothing for a backup the check found gone after an earlier send", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteCheckStep, models.OmStepSucceeded, pbmStepRef{Gone: true})
		kind, ref := run.tick(t, backupDeleteStep, run.begin(t, backupDeleteStep))
		assert.Equal(t, StepResultOk, kind)
		assert.Nil(t, ref.Sent)
	})

	t.Run("tries the next member when one is not connected", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		kind, ref := run.tick(t, backupDeleteStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		kind, _ = run.reads(t, backupDeleteStep, key, key+"/1", named, absent())
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("blocks once no member has been connected for three minutes", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteStep)
		now := time.Now()
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{
			Targets: []int{1, 0}, Refused: 1, RefusedAt: new(now.Add(-pbmRefusalWindow)), LastRefusal: &now,
		}))
		run.sends(key+"/0", 1, pbmHostStepDeleteBackup, named, notConnected(1))
		kind, ref := run.tick(t, backupDeleteStep, key)
		assert.Equal(t, StepResultBlocked, kind)
		assert.Equal(t, "no_agent_connected", ref.Reason)
	})

	t.Run("sends nothing while the path overlaps another cluster's", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		recordLocation(t, run.db, run.clusterID, s3Location("backups", "shared"), false)
		recordLocation(t, run.db, newOtherCluster(t, run.db, "other", models.OmClusterRemoved), s3Location("backups", "shared"), false)
		kind, ref := run.tick(t, backupDeleteStep, run.begin(t, backupDeleteStep))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PMM cannot tell which cluster the backup belongs to, as the storage path overlaps a path of another cluster; "+
			"delete it with the pbm CLI if it is this cluster's",
			run.failure(t, backupDeleteStep, ref))
	})

	for name, change := range map[string]string{
		"the record is an incremental backup's": "UPDATE om_backups SET backup_type = 'incremental'",
		"the record is another cluster's":       "UPDATE om_backups SET cluster_id = (SELECT id FROM om_clusters WHERE name = 'other')",
		"the record names another backup":       "UPDATE om_backups SET name = '2026-12-10T13:47:28Z'",
		"the record is held by no delete":       "UPDATE om_backups SET delete_operation_id = NULL",
		"the backup is deleted already":         "UPDATE om_backups SET deleted_at = now()",
		"the member left the cluster":           "UPDATE om_cluster_members SET removed_at = now()",
		"the member is on another node now":     "UPDATE om_cluster_members SET node_id = NULL",
	} {
		t.Run("sends nothing once "+name, func(t *testing.T) {
			t.Parallel()
			run, _ := newBackupDelete(t)
			require.NoError(t, run.db.Insert(&models.OmCluster{
				ID: uuid.NewString(), Name: "other", Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: models.OmClusterManaged,
			}))
			_, err := run.db.Exec(change)
			require.NoError(t, err)
			kind, ref := run.tick(t, backupDeleteStep, run.begin(t, backupDeleteStep))
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, "the backup or the member to delete it through is no longer this cluster's", run.failure(t, backupDeleteStep, ref))
		})
	}
}

func TestBackupDeleteVerifyStep(t *testing.T) {
	t.Parallel()
	t.Run("waits until PBM no longer lists the backup", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(testBackupName))
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		kind, _ = run.reads(t, backupDeleteVerifyStep, key, key+"/1", extensionsPbmHostStepParams{}, listing("2026-12-10T13:47:28Z"))
		assert.Equal(t, StepResultOk, kind)
	})

	// leaves takes a member out of the cluster.
	leaves := func(t *testing.T, run backupRun, member int) {
		t.Helper()
		_, err := run.db.Exec("UPDATE om_cluster_members SET removed_at = now() WHERE id = $1", run.memberIDs[member])
		require.NoError(t, err)
	}

	t.Run("reads through no member that left the cluster", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		leaves(t, run, 1)
		key := run.begin(t, backupDeleteVerifyStep)
		run.sends(key+"/1", 0, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub-1"))
		kind, _ := run.tick(t, backupDeleteVerifyStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		run.ends("sub-1", hostStepObserveOk, "", listing())
		kind, _ = run.tick(t, backupDeleteVerifyStep, key)
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("drops a read through a member that left meanwhile", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		run.sends(key+"/0", 1, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupDeleteVerifyStep, key)
		leaves(t, run, 1)
		run.sends(key+"/1", 0, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub-2"))
		kind, ref := run.tick(t, backupDeleteVerifyStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.Equal(t, "sub-2", ref.SubmissionID)
	})

	t.Run("fails once every member left the cluster", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		leaves(t, run, 0)
		leaves(t, run, 1)
		kind, ref := run.tick(t, backupDeleteVerifyStep, run.begin(t, backupDeleteVerifyStep))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "the backup or every member to read PBM through is no longer this cluster's, so PMM cannot tell whether PBM "+
			"deleted it; abandon the operation, and the next scan shows whether PBM still lists the backup", run.failure(t, backupDeleteVerifyStep, ref))
	})

	t.Run("fails when it cannot read whose the members are", func(t *testing.T) {
		executor := &pbmStepExecutor{db: closedOmDB(t), op: &models.OmOperation{ID: "op-1", Kind: backupDeleteKind}}
		_, err := executor.ownedTargets(t.Context(), pbmParams{Members: []pbmMember{{}}}, []int{0})
		require.EqualError(t, err, "sql: database is closed")
	})

	t.Run("waits while PBM still runs a delete, then fails without calling the backup kept", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, deleting())
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		run.change(t, key, func(ref *pbmStepRef) { ref.Since = new(ref.Since.Add(-backupDeleteWait)) })
		kind, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/1", extensionsPbmHostStepParams{}, deleting())
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "delete_still_running", ref.Reason)
		assert.Equal(t, "PBM no longer lists the backup but is still running a delete, so PMM has not recorded the backup as deleted; "+
			"resume once that delete has ended, or abandon the operation; the next scan then shows the backup as missing",
			run.failure(t, backupDeleteVerifyStep, ref))
	})

	t.Run("does not wait for another operation than a delete", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "backup"} }))
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("notes that PBM names no delete any more, but not before it can have begun", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		_, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(testBackupName))
		assert.False(t, ref.DeleteOver)
		run.change(t, key, func(ref *pbmStepRef) { ref.Since = new(ref.Since.Add(-backupDeleteBegins)) })
		run.readNow(t, key)
		_, ref = run.reads(t, backupDeleteVerifyStep, key, key+"/1", extensionsPbmHostStepParams{}, deleting(testBackupName))
		assert.False(t, ref.DeleteOver)
		run.readNow(t, key)
		_, ref = run.reads(t, backupDeleteVerifyStep, key, key+"/2", extensionsPbmHostStepParams{}, listing(testBackupName))
		assert.True(t, ref.DeleteOver)
	})

	t.Run("does not trust a list PBM is reading anew", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, _ := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "resync"} }))
		assert.Equal(t, StepResultTimedOut, kind)
	})

	t.Run("does not take an unconfigured PBM for proof", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		key := run.begin(t, backupDeleteVerifyStep)
		kind, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) { result.Configured = false }))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM on the cluster has no storage configured", run.failure(t, backupDeleteVerifyStep, ref))
	})

	t.Run("fails once PBM has listed the backup without running anything for five minutes", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Sent: &backupSendRef{SentAt: time.Now(), Sends: 1}})
		key := run.begin(t, backupDeleteVerifyStep)
		reads := func(i int, result *pbmHostStepResult) (StepResultKind, pbmStepRef) {
			run.readNow(t, key)
			return run.reads(t, backupDeleteVerifyStep, key, fmt.Sprintf("%s/%d", key, i), extensionsPbmHostStepParams{}, result)
		}
		earlier := func() {
			run.change(t, key, func(ref *pbmStepRef) { ref.StalledAt = new(ref.StalledAt.Add(-backupStalledFor)) })
		}
		reads(0, listing(testBackupName))
		reads(1, stalled("delete", testBackupName))
		earlier()
		kind, ref := reads(2, deleting(testBackupName))
		require.Equal(t, StepResultTimedOut, kind)
		require.Zero(t, ref.StalledReads, "a delete that runs counts anew")

		reads(3, listing(testBackupName))
		reads(4, listing(testBackupName))
		kind, _ = reads(5, listing(testBackupName))
		require.Equal(t, StepResultTimedOut, kind, "three reads within moments prove nothing")
		earlier()
		kind, ref = reads(6, stalled("delete", testBackupName))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "delete_not_done", ref.Reason)
	})

	t.Run("fails after ten minutes, and a resume deletes again", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		run.attempt(t, backupDeleteStep, models.OmStepSucceeded, pbmStepRef{Backup: testBackupName})
		key := run.begin(t, backupDeleteVerifyStep)
		keys, err := backupDeleteReopenOnResume(run.db.Querier, run.op)
		require.NoError(t, err)
		assert.Empty(t, keys)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{
			Targets: []int{1, 0}, Backup: testBackupName, Since: new(time.Now().Add(-backupDeleteWait)),
		}))
		kind, ref := run.reads(t, backupDeleteVerifyStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(testBackupName))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM still lists the backup; the delete may not have reached PBM or may not have finished. Resume to check the "+
			"backup and send the delete again", run.failure(t, backupDeleteVerifyStep, ref))
		keys, err = backupDeleteReopenOnResume(run.db.Querier, run.op)
		require.NoError(t, err)
		assert.Equal(t, []StepKey{
			run.runPlan(-1, backupDeleteCheckStep).stepKey(), run.runPlan(-1, backupDeleteStep).stepKey(),
		}, keys)
	})
}

func TestBackupDeleteHooks(t *testing.T) {
	t.Parallel()
	kind := BackupDeleteKind()
	t.Run("success marks the record deleted and hides it", func(t *testing.T) {
		t.Parallel()
		run, backup := newBackupDelete(t)
		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return kind.OnSucceeded(tx, run.op) }))
		require.NoError(t, run.db.Reload(backup))
		assert.Equal(t, models.OmBackupDeleted, backup.Status)
		assert.NotNil(t, backup.DeletedAt)
		listed, _, err := models.ListOmBackups(run.db.Querier, run.clusterID, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, listed)
	})

	sent := &backupSendRef{SentAt: time.Now(), Sends: 1}
	for name, tc := range map[string]struct {
		ended    models.OmStepStatus
		ref      pbmStepRef
		warnings string
	}{
		"that ran":                       {models.OmStepSucceeded, pbmStepRef{Sent: sent}, `["delete_sent"]`},
		"whose step ran into its limit":  {models.OmStepFailed, pbmStepRef{Sent: sent}, `["delete_sent"]`},
		"whose earlier send was lost":    {models.OmStepFailed, pbmStepRef{SendLost: true, Reason: "target_unavailable"}, `["delete_sent"]`},
		"that PBM refused":               {models.OmStepFailed, pbmStepRef{Sent: sent, SubmissionID: "sub-1", Reason: "pitr_base"}, `[]`},
		"whose member left after a send": {models.OmStepFailed, pbmStepRef{Sent: sent, Reason: "no_agent_connected"}, `["delete_sent"]`},
		"that was not sent":              {models.OmStepFailed, pbmStepRef{Reason: "backup_kept"}, `[]`},
		"that found the backup gone":     {models.OmStepSucceeded, pbmStepRef{}, `[]`},
	} {
		for end, hook := range map[string]func(*reform.TX, *models.OmOperation) error{"failed": kind.OnFailed, "given up": kind.OnTerminal, "done": kind.OnSucceeded} {
			t.Run("marks what a delete "+name+" may have left, "+end, func(t *testing.T) {
				run, backup := newBackupDelete(t)
				run.attempt(t, backupDeleteStep, tc.ended, tc.ref)
				require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return hook(tx, run.op) }))
				require.NoError(t, run.db.Reload(backup))
				assert.JSONEq(t, tc.warnings, string(backup.Warnings))
			})
		}
	}

	t.Run("any other end frees the record", func(t *testing.T) {
		t.Parallel()
		run, backup := newBackupDelete(t)
		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return kind.OnTerminal(tx, run.op) }))
		require.NoError(t, run.db.Reload(backup))
		assert.Nil(t, backup.DeleteOperationID)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Nil(t, backup.DeletedAt)
	})
}

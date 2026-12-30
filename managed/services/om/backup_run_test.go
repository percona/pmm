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
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// readyFixture is a cluster PMM installed PBM on and applied a storage to, with backups enabled and PBM's state read now.
func readyFixture(t *testing.T, db *reform.DB) (configureFixture, map[string]any) {
	t.Helper()
	return readyFixtureOn(t, db, defaultPBMVersion)
}

// readyFixtureOn is readyFixture with PBM installed at the release.
func readyFixtureOn(t *testing.T, db *reform.DB, version string) (configureFixture, map[string]any) {
	t.Helper()
	f := newConfigureFixture(t, db, version)
	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
		backupStorageKey: storageJSON(t, hostStorageProto), backupEnabledKey: "true",
	})
	f.applied(t)
	facts := map[string]any{
		factPbmClusterState: pbmStateRead, factPbmClusterReadAt: time.Now().UTC().Format(time.RFC3339Nano),
		factPbmClusterAgents: []any{map[string]any{"host": "node-a:27018", "ok": true}},
	}
	f.svc.pbmFactReader = &fakeFactReader{facts: map[string]map[string]any{f.clusterID: facts}}
	return f, facts
}

func (f configureFixture) runBackup(t *testing.T) (string, error) {
	t.Helper()
	resp, err := f.svc.RunBackup(callerContext(t), &omv1.RunBackupRequest{ClusterId: f.clusterID})
	return resp.GetOperationId(), err
}

func TestRunBackup(t *testing.T) {
	t.Parallel()
	for version, oplogSpan := range map[string]string{"2.17.0": "1440", "2.18.0": ""} {
		t.Run("runs on a cluster PMM configured with PBM "+version, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyFixtureOn(t, db, version)
			assert.Equal(t, oplogSpan, pbmLeafJSON(acceptedConfig(t, db, f.clusterID).Document, "backup.oplogSpanMin"))
			operationID, err := f.runBackup(t)
			require.NoError(t, err)
			op, _, err := getOperation(db.Querier, operationID)
			require.NoError(t, err)
			assert.Equal(t, version, pbmParamsOf(op).PbmVersion)
		})
	}

	t.Run("seals the members, the release and the applied storage path, and returns the open backup", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		operationID, err := f.runBackup(t)
		require.NoError(t, err)

		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.Equal(t, "backup.run", op.Kind)
		assert.Equal(t, models.OmOperationChecking, op.Status)
		assert.WithinDuration(t, time.Now().Add(6*time.Hour), *op.DeadlineAt, time.Minute)
		params := pbmParamsOf(op)
		assert.Equal(t, defaultPBMVersion, params.PbmVersion)
		assert.Len(t, params.Members, 2)
		require.NotNil(t, params.Run)
		assert.Equal(t, "logical", params.Run.Type)
		config := acceptedConfig(t, db, f.clusterID)
		assert.Equal(t, pbmLeaf(config.Document, "storage.s3.prefix"), params.Run.Prefix)
		assertPbmCheckWaitsForFreshScan(t, db, operationID, BackupRunKind())

		again, err := f.runBackup(t)
		require.NoError(t, err)
		assert.Equal(t, operationID, again)
	})

	t.Run("an unknown cluster", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		f.clusterID = uuid.NewString()
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.NotFound, "managed cluster "+f.clusterID+" was not found")
	})

	t.Run("takes no dead backup that PBM still names as running for a busy PBM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, facts := readyFixture(t, db)
		dead := snapshot(testBackupName, "error")
		dead["error_code"] = "stalled"
		facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		facts[factPbmClusterSnapshots] = []any{dead}
		_, err := f.runBackup(t)
		require.NoError(t, err)
	})

	t.Run("takes no backup that ended after the read for a busy PBM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, facts := readyFixture(t, db)
		facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "PBM on cluster "+f.clusterID+" is running a backup")
		require.NoError(t, db.Insert(&models.OmBackup{
			ID: uuid.NewString(), ClusterID: f.clusterID, Name: testBackupName, BackupType: backupTypeLogical,
			Origin: models.OmBackupOnDemand, Status: models.OmBackupDone, LastSeenAt: new(time.Now().UTC().Add(time.Second)),
		}))
		_, err = f.runBackup(t)
		require.NoError(t, err)
	})

	t.Run("takes no storage error from an arbiter", func(t *testing.T) {
		t.Parallel()
		f, facts := readyFixture(t, parallelTestDB(t))
		facts[factPbmClusterAgents] = []any{map[string]any{"host": "node-c:27018", "role": "A", "ok": false, "storage_error": true}}
		_, err := f.runBackup(t)
		require.NoError(t, err)
	})

	for name, tc := range map[string]struct {
		change func(t *testing.T, f configureFixture, facts map[string]any)
		text   string
	}{
		"a cluster PMM installed no PBM on": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				require.NoError(t, f.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
					return setBackupOwner(tx, f.clusterID, backupOwnerExternal, f.creatorID(t, f.svc.db))
				}))
			},
			text: "backups of cluster {id} can be taken only once PMM has installed PBM on it",
		},
		"backup switched off for this PMM": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
			},
			text: "backup is switched off for this PMM",
		},
		"backup not enabled for the cluster": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
					map[string]string{backupEnabledKey: "false"})
			},
			text: "backup is not enabled for cluster {id}",
		},
		"settings that are not applied yet": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				storage := cloneStorage(hostStorageProto)
				storage.S3.Bucket = "other"
				applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
					map[string]string{backupStorageKey: storageJSON(t, storage)})
			},
			text: "the backup settings of cluster {id} are not applied to PBM yet; apply them first",
		},
		"the settings PMM applied last once another configure may have reached PBM": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				f.abandoned(t, movedStorage(), &pbmStepRef{SubmissionID: "sub-1"})
				f.setStorage(t, hostStorageProto)
			},
			text: "cluster {id} cannot be backed up: an earlier change of the backup settings did not finish but may have reached PBM, " +
				"so PMM does not know which settings PBM has; apply the backup settings again",
		},
		"a release older than PMM works with": {
			change: func(t *testing.T, f configureFixture, _ map[string]any) {
				t.Helper()
				_, err := f.svc.db.Exec("UPDATE om_operations SET params = jsonb_set(params, '{pbm_version}', '\"2.16.9\"') WHERE kind = $1", pbmInstallKind)
				require.NoError(t, err)
			},
			text: "the backup settings of cluster {id} cannot be applied: PBM 2.16.9 on cluster {id} is older than 2.17.0, " +
				"the oldest release PMM configures",
		},
		"PBM that runs an operation": {
			change: func(_ *testing.T, _ configureFixture, facts map[string]any) {
				facts[factPbmClusterRunning] = map[string]any{"type": "restore"}
			},
			text: "PBM on cluster {id} is running a restore",
		},
		"an agent that cannot reach the storage": {
			change: func(_ *testing.T, _ configureFixture, facts map[string]any) {
				facts[factPbmClusterAgents] = []any{map[string]any{"host": "node-a:27018", "storage_error": true}}
			},
			text: "the backup agents of cluster {id} cannot reach the storage",
		},
		"a storage PBM has not initialized": {
			change: func(_ *testing.T, _ configureFixture, facts map[string]any) {
				facts[factPbmClusterStorageNotInitialized] = true
			},
			text: "PBM on cluster {id} has not initialized its storage; check that the bucket exists, then apply the backup settings again",
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			f, facts := readyFixture(t, parallelTestDB(t))
			tc.change(t, f, facts)
			_, err := f.runBackup(t)
			assertStatus(t, err, codes.FailedPrecondition, strings.ReplaceAll(tc.text, "{id}", f.clusterID))
		})
	}

	t.Run("refuses a cluster with no storage applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{backupEnabledKey: "true"})
		f.svc.pbmFactReader = &fakeFactReader{}
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "PBM on cluster "+f.clusterID+" has no backup storage applied yet")
	})

	t.Run("refuses settings that cannot be applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		_, err := db.Exec("DELETE FROM om_settings WHERE key = $1", backupStorageKey)
		require.NoError(t, err)
		state, _ := pbmConfigureState(t.Context(), db.Querier, f.svc.l, f.svc.settingsRegistry, nil, f.clusterID, pbmMemberReads{}, nil, storageKeyStore{})
		require.Equal(t, pbmConfigureCannotApply, state.State)
		_, err = f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "the backup settings of cluster "+f.clusterID+" cannot be applied: "+state.Detail)
	})

	t.Run("does not refuse on a stale read", func(t *testing.T) {
		t.Parallel()
		f, facts := readyFixture(t, parallelTestDB(t))
		facts[factPbmClusterReadAt] = time.Now().UTC().Add(-pbmStaleAfter - time.Minute).Format(time.RFC3339Nano)
		facts[factPbmClusterRunning] = map[string]any{"type": "restore"}
		_, err := f.runBackup(t)
		require.NoError(t, err)
	})

	t.Run("one backup-agent operation is open at a time", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		configure := insertPbmOp(t, db, f.pbmCluster, pbmConfigureKind, models.OmOperationAwaitingConfirmation)
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with pbm.configure operation "+configure.ID)
		_, err = db.Exec("UPDATE om_operations SET status = 'cancelled' WHERE id = $1", configure.ID)
		require.NoError(t, err)

		operationID, err := f.runBackup(t)
		require.NoError(t, err)
		busy := "cluster " + f.clusterID + " is busy with backup.run operation " + operationID
		_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, busy)
		_, err = f.svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, busy)
		_, err = f.svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, busy)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, f.clusterID) })
		assertStatus(t, err, codes.FailedPrecondition, busy)

		_, err = db.Exec("UPDATE om_operations SET status = 'failed' WHERE id = $1", operationID)
		require.NoError(t, err)
		failed := "cluster " + f.clusterID + ": backup.run operation " + operationID + " failed and is still open; end it first"
		_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, failed)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, f.clusterID) })
		assertStatus(t, err, codes.FailedPrecondition, failed)
	})

	t.Run("names the other cluster when the applied storage path overlaps one of its", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, s3Location(hostStorageProto.S3.Bucket, ""), false)
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "the backup settings of cluster "+f.clusterID+" cannot be applied: the backup "+
			"storage path of cluster "+f.clusterID+" overlaps a path of cluster 'orders' ("+otherID+"), and two clusters cannot share "+
			"one; set a path template with {cluster_id} that leads outside that cluster's path")
	})
}

func TestBackupRunCheckFailure(t *testing.T) {
	t.Parallel()
	run := newBackupRun(t)
	for reason, text := range map[string]string{
		pbmReasonAgentMissing:    "a member has no running backup agent installed by PMM",
		pbmReasonVersionMismatch: "a member runs another PBM release than the one PMM installed",
	} {
		failed := *run.op
		failed.Status, failed.ErrorCode = models.OmOperationFailed, &reason
		detail, _ := pbmFailure(run.db.Querier, run.executor.l, &failed)
		require.NotNil(t, detail)
		assert.Equal(t, text, *detail)
	}
}

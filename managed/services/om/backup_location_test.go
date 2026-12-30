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
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func s3Location(bucket, prefix string) map[string]any {
	return map[string]any{"type": "s3", "s3": map[string]any{"bucket": bucket, "prefix": prefix}}
}

func fsLocation(path string) map[string]any {
	return map[string]any{"type": "filesystem", "filesystem": map[string]any{"path": path}}
}

// newOtherCluster inserts another cluster in the status.
func newOtherCluster(t *testing.T, db *reform.DB, name string, status models.OmClusterStatus) string {
	t.Helper()
	cluster := &models.OmCluster{
		ID: uuid.NewString(), Name: name, Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: status,
	}
	if status == models.OmClusterRemoved {
		cluster.RemovedAt = new(models.Now())
	}
	require.NoError(t, db.Insert(cluster))
	require.NoError(t, db.Insert(&models.OmReplicaSet{ID: uuid.NewString(), ClusterID: cluster.ID, Name: "rs0", Role: models.OmReplicaSetRolePlain}))
	return cluster.ID
}

// recordLocation appends an accepted state whose applied configuration has the storage, or none when it is nil.
func recordLocation(t *testing.T, db *reform.DB, clusterID string, storage map[string]any, pathFixed bool) {
	t.Helper()
	state := &models.AcceptedState{
		FCV: "7.0", Auth: models.AcceptedAuth{Mechanisms: []string{"SCRAM-SHA-256"}},
		ReplicaSets: map[string]models.AcceptedReplicaSet{"rs0": {}},
		Members: map[string]models.AcceptedMember{uuid.NewString(): {
			Process: "mongod", Host: "node", BinaryVersion: "7.0.50", RSMemberID: new(int32(0)), ConfigSHA256: "abc",
			Control: models.AcceptedControl{Method: "systemd"}, Install: models.AcceptedInstall{Method: "packages"},
		}},
	}
	current, err := currentAcceptedState(db.Querier, clusterID)
	require.NoError(t, err)
	if current != nil {
		state = current
	}
	state.Backup.Owner, state.Backup.Config = backupOwnerOperations, nil
	if storage != nil {
		state.Backup.Config = &models.AcceptedBackupConfig{Document: map[string]any{"storage": storage}, AppliedAt: new(time.Now().UTC())}
	}
	if pathFixed {
		state.Backup.Prefix = &models.AcceptedBackupPrefix{Value: "fixed"}
	}
	op := insertClusterOp(t, db, clusterID, pbmInstallKind, models.OmOperationSucceeded, nil)
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := models.AppendClusterState(tx, clusterID, models.AcceptedStateSchemaVersion, encodeJSON(state), op.ID)
		return err
	}))
}

// insertClusterOp inserts an operation of a cluster, a configure of the storage when it is set.
func insertClusterOp(
	t *testing.T, db *reform.DB, clusterID, kind string, status models.OmOperationStatus, storage map[string]any,
) *models.OmOperation {
	t.Helper()
	params := pbmParams{ClusterID: clusterID}
	require.NoError(t, db.QueryRow("SELECT id FROM om_replica_sets WHERE cluster_id = $1", clusterID).Scan(&params.ReplicaSetID))
	if storage != nil {
		params.Configure = &pbmConfigureParams{Desired: models.AcceptedBackupConfig{Document: map[string]any{"storage": storage}}}
	}
	op := &models.OmOperation{
		ID: uuid.NewString(), Kind: kind, KindVersion: 1, ClusterID: &clusterID, Status: status, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: encodeJSON(params), ErrorFields: []byte(`{}`),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func TestBackupLocationsOverlap(t *testing.T) {
	t.Parallel()

	endpoint := func(location map[string]any, url string) map[string]any {
		location["s3"].(map[string]any)["endpointUrl"] = url
		return location
	}
	for name, tc := range map[string]struct {
		a, b map[string]any
		want bool
	}{
		"the same path":                     {s3Location("b", "pmm/a"), s3Location("b", "pmm/a"), true},
		"the same path written differently": {s3Location("b", "/pmm//a/"), s3Location("b", "pmm/./a"), true},
		"a path inside the other":           {s3Location("b", "pmm/a"), s3Location("b", "pmm"), true},
		"the whole bucket":                  {s3Location("b", ""), s3Location("b", "pmm"), true},
		"a path that starts alike":          {s3Location("b", "pmm/a"), s3Location("b", "pmm/ab"), false},
		"another bucket":                    {s3Location("b", "pmm"), s3Location("c", "pmm"), false},
		"two addresses of a bucket name":    {endpoint(s3Location("b", "pmm"), "http://minio:9000"), endpoint(s3Location("b", "pmm"), "https://10.0.0.1"), true},
		"an address and AWS":                {endpoint(s3Location("b", "pmm"), "http://minio:9000"), s3Location("b", "pmm"), true},
		"one directory":                     {fsLocation("/backups/a"), fsLocation("/backups/a"), true},
		"a directory inside the other":      {fsLocation("/backups"), fsLocation("/backups/a"), true},
		"two directories":                   {fsLocation("/backups/a"), fsLocation("/backups/b"), false},
		"a directory and a bucket":          {fsLocation("/pmm"), s3Location("b", "pmm"), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, backupLocationsOverlap(tc.a, tc.b))
			assert.Equal(t, tc.want, backupLocationsOverlap(tc.b, tc.a))
		})
	}
}

func TestRefuseSharedLocation(t *testing.T) {
	t.Parallel()
	shared := s3Location("backups", "shared")
	elsewhere := s3Location("backups", "elsewhere")

	for name, tc := range map[string]struct {
		status models.OmClusterStatus
		setup  func(t *testing.T, db *reform.DB, otherID string)
		want   bool
	}{
		"applied": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
		}, want: true},
		"applied to a cluster that is gone": {status: models.OmClusterRemoved, setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
			recordLocation(t, db, otherID, nil, false)
		}, want: true},
		"applied to a cluster PMM has released": {status: models.OmClusterMonitored, setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
		}, want: true},
		"left for another one": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
			recordLocation(t, db, otherID, elsewhere, false)
		}, want: true},
		"left with a backup made by hand in it": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
			require.NoError(t, db.Insert(&models.OmBackup{
				ID: uuid.NewString(), ClusterID: otherID, Name: "2026-12-09T13:47:28Z", BackupType: "logical", Origin: models.OmBackupFound,
				Status: models.OmBackupDone, PbmStatus: "done",
			}))
			recordLocation(t, db, otherID, elsewhere, false)
		}, want: true},
		"left after a backup whose start stayed ambiguous was abandoned": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			recordLocation(t, db, otherID, shared, false)
			op := insertClusterOp(t, db, otherID, "backup.run", models.OmOperationAbandoned, nil)
			insertStepResult(t, db, op, "backup_start", models.OmStepFailed, pbmStepRef{Reason: "start_ambiguous"})
			recordLocation(t, db, otherID, elsewhere, false)
		}, want: true},
		"proposed by an open configure": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationAwaitingConfirmation, shared)
		}, want: true},
		"proposed by a configure that was cancelled": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationCancelled, shared)
		}},
		"sent to PBM by a configure that was abandoned": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			op := insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationAbandoned, shared)
			insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepSucceeded, pbmStepRef{SubmissionID: "sub-1"})
		}, want: true},
		"sent to PBM by a configure whose send got no answer": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			op := insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationAbandoned, shared)
			insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepFailed, pbmStepRef{Targets: []int{0}, MayHaveReached: true})
		}, want: true},
		"sent to PBM by a configure a later one replaced": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			op := insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationAbandoned, shared)
			insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepSucceeded, pbmStepRef{SubmissionID: "sub-1"})
			insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationSucceeded, elsewhere)
		}, want: true},
		"proposed by a configure that was refused before it reached PBM": {setup: func(t *testing.T, db *reform.DB, otherID string) {
			t.Helper()
			op := insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationAbandoned, shared)
			insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepFailed, pbmStepRef{Targets: []int{0}, Reason: "storage_path_shared"})
		}},
	} {
		t.Run("a path another cluster has "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			cluster := newPbmCluster(t, db)
			clusterStatus := models.OmClusterManaged
			if tc.status != "" {
				clusterStatus = tc.status
			}
			otherID := newOtherCluster(t, db, "orders", clusterStatus)
			tc.setup(t, db, otherID)
			locations, err := readBackupLocations(db.Querier)
			require.NoError(t, err)
			err = refuseSharedLocation(cluster.clusterID, shared, locations, false)
			if !tc.want {
				require.NoError(t, err)
				return
			}
			managed := ""
			if tc.status != "" {
				managed = " which PMM no longer manages,"
			}
			assertStatus(t, err, codes.FailedPrecondition, fmt.Sprintf("the backup storage path of cluster %s overlaps a path of "+
				"cluster 'orders' (%s),%s and two clusters cannot share one; set a path template with {cluster_id} that leads outside "+
				"that cluster's path", cluster.clusterID, otherID, managed))
		})
	}

	t.Run("a cluster's own path", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		cluster := newPbmCluster(t, db)
		recordLocation(t, db, cluster.clusterID, shared, true)
		locations, err := readBackupLocations(db.Querier)
		require.NoError(t, err)
		require.Len(t, locations, 1)
		require.NoError(t, refuseSharedLocation(cluster.clusterID, shared, locations, true))
	})

	t.Run("an old overlap ends for the cluster that moves away, not for the other one", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		cluster := newPbmCluster(t, db)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, cluster.clusterID, shared, true)
		recordLocation(t, db, otherID, shared, false)
		require.Error(t, refuseSharedLocations(db.Querier, cluster.clusterID))
		recordLocation(t, db, cluster.clusterID, elsewhere, false)
		require.NoError(t, refuseSharedLocations(db.Querier, cluster.clusterID))
		require.Error(t, refuseSharedLocations(db.Querier, otherID))
	})

	t.Run("a path PBM got by a configure that was abandoned, until another one succeeds", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		cluster := newPbmCluster(t, db)
		recordLocation(t, db, newOtherCluster(t, db, "orders", models.OmClusterManaged), shared, false)
		recordLocation(t, db, cluster.clusterID, elsewhere, false)
		op := insertClusterOp(t, db, cluster.clusterID, pbmConfigureKind, models.OmOperationAbandoned, shared)
		insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepSucceeded, pbmStepRef{SubmissionID: "sub-1"})
		require.Error(t, refuseSharedLocations(db.Querier, cluster.clusterID))
		insertClusterOp(t, db, cluster.clusterID, pbmConfigureKind, models.OmOperationSucceeded, elsewhere)
		require.NoError(t, refuseSharedLocations(db.Querier, cluster.clusterID))
	})

	t.Run("the locations cannot be read", func(t *testing.T) {
		err := refuseSharedLocations(closedOmDB(t).Querier, uuid.NewString())
		require.EqualError(t, err, "failed to read the backup storage locations: sql: database is closed")
		err = lockBackupLocations(closedOmDB(t).Querier)
		require.EqualError(t, err, "failed to lock the backup storage locations: sql: database is closed")
	})
}

func TestConfigureReservesLocationOnceSent(t *testing.T) {
	t.Parallel()
	const lost, unsent, unavailable, privilege, settingsChanged = "lost", "unsent", "unavailable", "privilege", "settings_changed"
	moved := cloneStorage(pmmStorageProto)
	moved.S3.Bucket = "moved"

	for name, tc := range map[string]struct {
		sends    []string
		reason   string
		reserved bool
		sealed   bool
	}{
		"an answer that got lost":                                 {sends: []string{lost}, reserved: true, sealed: true},
		"an answer that got lost, then changed settings":          {sends: []string{lost, settingsChanged}, reason: "settings_changed", reserved: true, sealed: true},
		"an answer that got lost, then missing privilege":         {sends: []string{lost, privilege}, reason: "privilege", reserved: true, sealed: true},
		"an answer that got lost, then no pmm-agent":              {sends: []string{lost, unavailable}, reason: "target_unavailable", reserved: true},
		"an answer that got lost, then a request that never left": {sends: []string{lost, unsent}, reserved: true, sealed: true},
		"a request that never left":                               {sends: []string{unsent}},
		"changed settings before the first send":                  {sends: []string{settingsChanged}, reason: "settings_changed"},
		"missing privilege at the first send":                     {sends: []string{privilege}, reason: "privilege"},
		"no pmm-agent, then changed settings":                     {sends: []string{unavailable, settingsChanged}, reason: "settings_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newConfigureRun(t, db, canarySecretAccessKey)
			storage := pbmParamsOf(run.op).Configure.Desired.Document["storage"].(map[string]any)
			plan := run.runPlan(-1, pbmConfigApplyStep)
			key := run.step(t, db, plan, nil)
			for _, send := range tc.sends {
				var resp *extensionsHostStepResponse
				var sendErr error
				switch send {
				case settingsChanged:
					applyBackupSettings(t, db, run.reg, models.ClusterSettingTarget(run.clusterID),
						map[string]string{backupStorageKey: storageJSON(t, moved)})
				case unavailable:
					resp = notConnected(1)
				case privilege:
					resp = &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}
				case unsent:
					sendErr = &unsentError{err: errConnectionReset}
				default:
					sendErr = errConnectionReset
				}
				if send != settingsChanged {
					document := run.document()
					run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, extensionsPbmHostStepParams{
						OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true,
					}, &document)).Return(resp, sendErr).Once()
				}
				_, result, err := run.executor.Run(t.Context(), plan, key)
				if sendErr != nil {
					require.Error(t, err)
					continue
				}
				require.NoError(t, err)
				storeResult(t, db, key, result)
			}
			var stored []byte
			require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
			assert.Equal(t, tc.reason, decodeStepRef(t, stored).Reason)
			assert.Equal(t, tc.sealed, decodeStepRef(t, stored).MayHaveReached)

			_, err := db.Exec("UPDATE om_operations SET status = $1 WHERE id = $2", models.OmOperationAbandoned, run.op.ID)
			require.NoError(t, err)
			otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
			locations, err := readBackupLocations(db.Querier)
			require.NoError(t, err)
			other := refuseSharedLocation(otherID, storage, locations, false)
			recordLocation(t, db, otherID, storage, false)
			own := refuseSharedLocations(db.Querier, run.clusterID)
			if !tc.reserved {
				require.NoError(t, other)
				require.NoError(t, own)
				return
			}
			assert.Equal(t, codes.FailedPrecondition, status.Code(other))
			assert.Equal(t, codes.FailedPrecondition, status.Code(own))
		})
	}

	t.Run("a request that never left keeps what another leader stored since", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		document := run.document()
		theirs := pbmStepRef{Targets: []int{1, 0}, MemberIndex: 1, MayHaveReached: true, SendLost: true}
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, extensionsPbmHostStepParams{
			OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true,
		}, &document)).
			Run(func(mock.Arguments) { storeResult(t, db, key, encodeJSON(theirs)) }).
			Return(nil, &unsentError{err: errConnectionReset}).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = connection reset")
		var stored []byte
		require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
		assert.Equal(t, theirs, decodeStepRef(t, stored))
	})

	t.Run("an elevation that cannot be read stores no send", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		run.reader.errs = map[string]error{run.memberIDs[1]: errConnectionReset}
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, fmt.Sprintf("pbm.configure %s: failed to read the elevation of member %s: connection reset",
			run.op.ID, run.memberIDs[1]))
		var stored []byte
		require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
		assert.Empty(t, stored)
	})

	t.Run("a resume keeps the member a lost send named before the settings changed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		params := extensionsPbmHostStepParams{
			OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true,
		}
		target := models.ClusterSettingTarget(run.clusterID)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, pbmStepRef{Targets: []int{1, 0}, Dispatch: 1})
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 0, pbmHostStepConfigApply, params, &document)).
			Return(nil, errConnectionReset).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)

		renamed := cloneStorage(pmmStorageProto)
		renamed.PathTemplate = "elsewhere"
		applyBackupSettings(t, db, run.reg, target, map[string]string{backupStorageKey: storageJSON(t, renamed)})
		result, encoded, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		require.Equal(t, StepResultFailed, result)
		require.Equal(t, "settings_changed", decodeStepRef(t, encoded).Reason)
		storeResult(t, db, key, encoded)

		applyBackupSettings(t, db, run.reg, target, map[string]string{backupStorageKey: storageJSON(t, pmmStorageProto)})
		resumed := plan.idempotencyKey(run.op.ID, 2)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.NewString(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: resumed, Status: models.OmStepUnknown, Epoch: 3,
		}))
		document = run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(resumed+"/0", 0, pbmHostStepConfigApply, params, &document)).
			Return(accepted("sub-1"), nil).Once()
		_, encoded, err = run.executor.Run(t.Context(), plan, resumed)
		require.NoError(t, err)
		ref := decodeStepRef(t, encoded)
		assert.Equal(t, []int{0}, ref.Targets)
		assert.True(t, ref.Sealed)
		assert.True(t, ref.MayHaveReached)
	})
}

// shareStorage gives the cluster a storage whose path no variable makes its own, and returns that storage as applied.
func (f configureFixture) shareStorage(t *testing.T) map[string]any {
	t.Helper()
	storage := cloneStorage(hostStorageProto)
	storage.PathTemplate = "shared"
	applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
		backupStorageKey: storageJSON(t, storage),
	})
	return s3Location(storage.S3.Bucket, "shared")
}

func TestConfigureRefusesSharedLocation(t *testing.T) {
	t.Parallel()
	refusal := func(f configureFixture, otherID, advice string) string {
		return fmt.Sprintf("the backup storage path of cluster %s overlaps a path of cluster 'orders' (%s), and two clusters cannot "+
			"share one; %s", f.clusterID, otherID, advice)
	}
	const template = "set a path template with {cluster_id} that leads outside that cluster's path"

	t.Run("at the trigger and in the configure state", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		shared := f.shareStorage(t)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		insertClusterOp(t, db, otherID, pbmConfigureKind, models.OmOperationChecking, shared)
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, refusal(f, otherID, template))
		locations, err := readBackupLocations(db.Querier)
		require.NoError(t, err)
		state, err := pbmConfigureState(t.Context(), db.Querier, f.svc.l, f.svc.settingsRegistry, nil, f.clusterID, pbmMemberReads{}, locations, storageKeyStore{})
		require.NoError(t, err)
		assert.Equal(t, pbmConfigureCannotApply, state.State)
		assert.Equal(t, "storage_path_shared", state.Reason)
		assert.Equal(t, refusal(f, otherID, template), state.Detail)
	})

	t.Run("in the summaries without the other cluster's name, from one read of the locations and the schedules", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, f.shareStorage(t), false)
		f.svc.pbmFactReader = &fakeFactReader{}
		reads, scheduleReads := 0, 0
		f.svc.db = reform.NewDB(db.DBInterface().(*sql.DB), postgresql.Dialect, reform.NewPrintfLogger(func(format string, args ...any) {
			query := fmt.Sprintf(format, args...)
			switch {
			case !strings.HasPrefix(query, ">>>"):
			case strings.Contains(query, "SELECT c.id FROM om_clusters"):
				scheduleReads++
			case strings.Contains(query, "FROM om_clusters c JOIN om_cluster_states s"):
				reads++
			}
		}))
		resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{})
		require.NoError(t, err)
		require.Len(t, resp.Summaries, 2)
		i := slices.IndexFunc(resp.Summaries, func(summary *omv1.PbmSummary) bool { return summary.ClusterId == f.clusterID })
		assert.Equal(t, pbmConfigureCannotApply, resp.Summaries[i].Configure.State)
		assert.Equal(t, "storage_path_shared", resp.Summaries[i].Configure.Reason)
		assert.Equal(t, "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses",
			resp.Summaries[i].Configure.Detail)
		assert.Equal(t, 1, reads)
		assert.Equal(t, 1, scheduleReads)
	})

	t.Run("at the confirmation", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		shared := f.shareStorage(t)
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, shared, false)
		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return pbmConfigureOnEnterRunning(tx, f.svc.settingsRegistry, op)
		})
		assertStatus(t, err, codes.FailedPrecondition, refusal(f, otherID, template))
	})

	t.Run("at the apply", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		shared := f.shareStorage(t)
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		recordLocation(t, db, newOtherCluster(t, db, "orders", models.OmClusterManaged), shared, false)
		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)
		executor := &pbmStepExecutor{db: db, settings: f.svc.settingsRegistry, op: op, l: f.svc.l}
		document, reason, err := executor.applyDocument(t.Context(), pbmParamsOf(op))
		require.NoError(t, err)
		assert.Empty(t, document)
		assert.Equal(t, "storage_path_shared", reason)
	})

	t.Run("advises another storage once a backup fixed the path", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := namedPrefixFixture(t, db)
		prefix := f.fixPrefix(t)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, s3Location(hostStorageProto.S3.Bucket, prefix.Value), false)
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, refusal(f, otherID, "the first backup fixed this cluster's path, so set another "+
			"bucket or directory; for a new cluster, use a path template with {cluster_id}"))
	})

	t.Run("waits for another configure to seal its path", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		shared := f.shareStorage(t)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		refused := make(chan error, 1)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			err := lockBackupLocations(tx.Querier)
			if err != nil {
				return err
			}
			ctx := callerContext(t)
			go func() {
				_, err := f.svc.ConfigurePbm(ctx, &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
				refused <- err
			}()
			require.Eventually(t, func() bool {
				var waiting bool
				err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted " +
					"AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))").Scan(&waiting)
				return err == nil && waiting
			}, 10*time.Second, 10*time.Millisecond)
			return tx.Insert(&models.OmOperation{
				ID: uuid.NewString(), Kind: pbmConfigureKind, KindVersion: 1, ClusterID: &otherID, Status: models.OmOperationChecking,
				Version: 1, ParamsRevision: 1, Trigger: models.OmTriggerUser, Principal: []byte(`{}`), ErrorFields: []byte(`{}`),
				Params: encodeJSON(pbmParams{Configure: &pbmConfigureParams{
					Desired: models.AcceptedBackupConfig{Document: map[string]any{"storage": shared}},
				}}),
			})
		}))
		assertStatus(t, <-refused, codes.FailedPrecondition, refusal(f, otherID, template))
	})
}

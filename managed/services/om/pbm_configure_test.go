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
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// configureFixture is a managed cluster PMM installed PBM on, served by a service whose registry holds the backup keys.
type configureFixture struct {
	pbmCluster

	svc *Service
}

// newConfigureFixture installs PBM at version on a new cluster's two members, typed keys open.
func newConfigureFixture(t *testing.T, db *reform.DB, version string) configureFixture {
	t.Helper()
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	svc.settingsRegistry = models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(svc.settingsRegistry, true))
	insertPbmItem(t, db, fixture, "user", pbmUserKey, "", models.OmOwnedPresent)
	for _, memberID := range fixture.memberIDs {
		insertPbmItem(t, db, fixture, "package", pbmPackageName, memberID, models.OmOwnedPresent)
	}
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := ensurePbmSecret(tx, fixture.clusterID, fixture.replicaSetID)
		return err
	}))
	install := insertPbmOp(t, db, fixture, pbmInstallKind, models.OmOperationSucceeded)
	_, err := db.Exec("UPDATE om_operations SET params = $1, finished_at = now() WHERE id = $2",
		`{"cluster_id":"`+fixture.clusterID+`","pbm_version":"`+version+`"}`, install.ID)
	require.NoError(t, err)
	appendAcceptedState(t, db, fixture, backupOwnerOperations)
	return configureFixture{pbmCluster: fixture, svc: svc}
}

// insertStepResult records a run step of the operation that ended with status and the reference, and returns its id.
func insertStepResult(t *testing.T, db *reform.DB, op *models.OmOperation, step string, stepStatus models.OmStepStatus, ref pbmStepRef) string {
	t.Helper()
	row := &models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID, TargetKind: models.OmStepTargetReplicaSet, TargetID: pbmParamsOf(op).ReplicaSetID,
		Phase: pbmRunPhase, Step: step, Attempt: 1, IdempotencyKey: uuid.New().String(), Status: stepStatus,
		Result: encodeJSON(ref), FinishedAt: new(time.Now()),
	}
	require.NoError(t, db.Insert(row))
	return row.ID
}

// storageJSON is a storage as a scope stores it.
func storageJSON(t *testing.T, p *omv1.BackupStorage) string {
	t.Helper()
	encoded, err := json.Marshal(backupStorageFromProto(p))
	require.NoError(t, err)
	return string(encoded)
}

// keysJSON is a pair of typed keys as applyBackupSettings takes them.
func keysJSON(accessKeyID, secretAccessKey string) string {
	return string(encodeJSON(map[string]string{"access_key_id": accessKeyID, "secret_access_key": secretAccessKey}))
}

// configure saves a cluster-scope storage change and returns the configure it opened.
func (f configureFixture) configure(t *testing.T, req *omv1.UpdateBackupStorageRequest) *models.OmOperation {
	t.Helper()
	req.ClusterId = &f.clusterID
	resp, err := f.svc.UpdateBackupStorage(callerContext(t), req)
	require.NoError(t, err)
	require.NotNil(t, resp.OperationId)
	op, _, err := getOperation(f.svc.db.Querier, resp.GetOperationId())
	require.NoError(t, err)
	return op
}

// confirm runs the configure's Confirm hook in a transaction.
func (f configureFixture) confirm(t *testing.T, op *models.OmOperation) error {
	t.Helper()
	return f.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return pbmConfigureOnEnterRunning(tx, f.svc.settingsRegistry, op)
	})
}

// pendingKeys returns the ids of the keys the operation holds pending.
func pendingKeys(t *testing.T, db *reform.DB, operationID string) []string {
	t.Helper()
	rows, err := db.Query("SELECT id FROM om_secrets WHERE operation_id = $1 AND generation = $2", operationID, models.OmSecretPending)
	require.NoError(t, err)
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}

// acceptedConfig returns the configuration the cluster's accepted state records PMM applied.
func acceptedConfig(t *testing.T, db *reform.DB, clusterID string) *models.AcceptedBackupConfig {
	t.Helper()
	state, err := currentAcceptedState(db.Querier, clusterID)
	require.NoError(t, err)
	require.NotNil(t, state)
	return state.Backup.Config
}

func countConfigures(t *testing.T, db *reform.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_operations WHERE kind = $1", pbmConfigureKind).Scan(&n))
	return n
}

func TestUpdateBackupStorageProposesAConfigure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)

	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
	assert.Equal(t, pbmConfigureKind, op.Kind)
	assert.Equal(t, models.OmOperationChecking, op.Status)
	assert.NotContains(t, string(op.Params), canaryAccessKeyID)
	assert.NotContains(t, string(op.Params), canarySecretAccessKey)

	target := models.ClusterSettingTarget(f.clusterID)
	stored, err := scopeBackupStorage(db.Querier, target)
	require.NoError(t, err)
	assert.Nil(t, stored, "the cluster's settings wait for the approval")
	held := pendingKeys(t, db, op.ID)
	require.Len(t, held, 1)
	keysID, err := models.OmScopeSecretID(db.Querier, target, backupCredentialsKey)
	require.NoError(t, err)
	assert.Empty(t, keysID)

	params := pbmParamsOf(op)
	require.NotNil(t, params.Configure)
	proposal := params.Configure.Proposal
	require.NotNil(t, proposal)
	assert.JSONEq(t, storageJSON(t, pmmStorageProto), string(proposal.Storage))
	assert.Equal(t, held[0], proposal.CredentialsSecretID)
	desired := params.Configure.Desired
	assert.Regexp(t, `^v1:[0-9a-f]{64}$`, desired.Version)
	assert.Regexp(t, `^v1:[0-9a-f]{64}$`, desired.Observable)
	assert.Equal(t, held[0], desired.KeyRef)
	assert.Empty(t, desired.SecretIDs)
	assert.Nil(t, pbmLeaf(desired.Document, "storage.s3.credentials"), "PBM's configuration gets no storage key")
	assert.Equal(t, defaultPBMVersion, params.PbmVersion)
	require.Len(t, params.Members, 2)
	for _, member := range params.Members {
		assert.True(t, member.HostStep)
	}

	t.Run("a second save is refused while one is open", func(t *testing.T) {
		_, err := f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{
			ClusterId: &f.clusterID, Storage: hostStorageProto,
		})
		assertStatus(t, err, codes.FailedPrecondition,
			"cluster "+f.clusterID+" is busy with pbm.configure operation "+op.ID)
	})

	t.Run("ConfigurePbm returns the open configure", func(t *testing.T) {
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		assert.Equal(t, op.ID, resp.OperationId)
	})

	t.Run("refusePbmWork refuses a release and an uninstall while it awaits", func(t *testing.T) {
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, f.clusterID) })
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with pbm.configure operation "+op.ID)
	})

	t.Run("openPbmOperation refuses an install while it awaits", func(t *testing.T) {
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, err := openPbmOperation(tx, f.clusterID, pbmInstallKind)
			return err
		})
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with pbm.configure operation "+op.ID)
	})
}

func TestUpdateBackupStorageWithNoChangeOpensNothing(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
		map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})

	resp, err := f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{
		ClusterId: &f.clusterID, Storage: hostStorageProto,
	})
	require.NoError(t, err)
	assert.Nil(t, resp.OperationId)
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_CLUSTER, findSetting(resp.GetSettings(), backupStorageKey).GetSource())
	assert.Zero(t, countConfigures(t, db))
}

func TestConfigurePbmRefusals(t *testing.T) {
	t.Parallel()
	cluster := func(f configureFixture) string { return "cluster " + f.clusterID }
	incomplete := func(f configureFixture, why string) string {
		return "the backup storage of cluster " + f.clusterID + " is not complete: " + why
	}
	closeTypedKeys := func(t *testing.T, f configureFixture) {
		t.Helper()
		f.svc.settingsRegistry = models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(f.svc.settingsRegistry, false))
	}

	t.Run("R1 an unknown cluster", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		unknown := uuid.NewString()
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: unknown})
		assertStatus(t, err, codes.NotFound, "managed cluster "+unknown+" was not found")
	})

	t.Run("R2 a cluster PMM did not install PBM on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		appendAcceptedState(t, db, f.pbmCluster, backupOwnerExternal)
		want := "the backup storage of " + cluster(f) + " can change only once PMM has installed PBM on it"
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, want)
		_, err = f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{ClusterId: &f.clusterID, Storage: hostStorageProto})
		assertStatus(t, err, codes.FailedPrecondition, want)
	})

	t.Run("R3 backup switched off", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "backup is switched off for this PMM")
	})

	t.Run("R4 another backup-agent operation is open", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		open := insertPbmOp(t, db, f.pbmCluster, pbmUninstallKind, models.OmOperationAwaitingConfirmation)
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, cluster(f)+" is busy with pbm.uninstall operation "+open.ID)
	})

	t.Run("R5 no storage is set", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, incomplete(f, "no storage is set"))
		assert.Zero(t, countConfigures(t, db), "a refused configure leaves no operation")
	})

	t.Run("R5 the storage keys are not set", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
			map[string]string{backupStorageKey: storageJSON(t, pmmStorageProto)})
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, incomplete(f, "the storage keys are not set"))
	})

	t.Run("R5 typed keys are closed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
			backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
		})
		closeTypedKeys(t, f)
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, incomplete(f, "typed storage keys are not available yet"))
	})

	t.Run("R7 a template variable a path cannot carry", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		_, err := db.Exec("UPDATE om_clusters SET name = 'rs 0' WHERE id = $1", f.clusterID)
		require.NoError(t, err)
		storage := cloneStorage(hostStorageProto)
		storage.PathTemplate = "{cluster_name}"
		_, err = f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{ClusterId: &f.clusterID, Storage: storage})
		assertStatus(t, err, codes.FailedPrecondition,
			"the storage path of "+cluster(f)+" cannot be built: {cluster_name} holds characters a path cannot carry")
	})

	t.Run("R8 a release older than the oldest PMM configures", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, "2.12.0")
		_, err := f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{ClusterId: &f.clusterID, Storage: hostStorageProto})
		assertStatus(t, err, codes.FailedPrecondition,
			"PBM 2.12.0 on "+cluster(f)+" is older than 2.17.0, the oldest release PMM configures")
	})

	t.Run("R9 typed keys sent while closed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		closeTypedKeys(t, f)
		_, err := f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{
			ClusterId: &f.clusterID, Storage: pmmStorageProto, Credentials: canaryCredentials,
		})
		assertStatus(t, err, codes.FailedPrecondition, status.Convert(errTypedKeysClosed).Message())
	})
}

func TestConfigurePbmWithNothingPending(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
		map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})

	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	params := pbmParamsOf(op)
	require.NotNil(t, params.Configure)
	assert.Nil(t, params.Configure.Proposal, "applying the settings as they stand proposes no change")
	assert.Empty(t, params.Configure.Desired.KeyRef)
	assert.Nil(t, params.Keys)
	assert.Equal(t, "s3", pbmLeaf(params.Configure.Desired.Document, "storage.type"))
	assert.Equal(t, "pmm", pbmLeaf(params.Configure.Desired.Document, "storage.s3.bucket"))
	assert.NoError(t, f.confirm(t, op), "a configure with no proposal writes no setting")
}

func TestPbmConfigureOnEnterRunning(t *testing.T) {
	t.Parallel()
	t.Run("writes the proposal and promotes its keys in one change", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
		held := pendingKeys(t, db, op.ID)
		require.Len(t, held, 1)
		_, err := db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 hour' WHERE id = $1", op.ID)
		require.NoError(t, err)

		require.NoError(t, f.confirm(t, op))

		target := models.ClusterSettingTarget(f.clusterID)
		stored, err := scopeBackupStorage(db.Querier, target)
		require.NoError(t, err)
		require.NotNil(t, stored)
		assert.Equal(t, "https://minio.lab:9000", stored.S3.Endpoint)
		keysID, err := models.OmScopeSecretID(db.Querier, target, backupCredentialsKey)
		require.NoError(t, err)
		assert.Equal(t, held[0], keysID, "the approved keys keep the id the plan sealed")
		assert.Empty(t, pendingKeys(t, db, op.ID))

		var principal, changeParams []byte
		require.NoError(t, db.QueryRow(
			"SELECT principal, params FROM om_operations WHERE kind = 'settings_change' AND cluster_id = $1", f.clusterID).
			Scan(&principal, &changeParams))
		assert.JSONEq(t, `{"operation_id":"`+op.ID+`"}`, string(principal))
		assert.Contains(t, string(changeParams), backupCredentialsKey)
		assert.NotContains(t, string(changeParams), canaryAccessKeyID)
		assert.NotContains(t, string(changeParams), canarySecretAccessKey)
		assert.NotContains(t, string(changeParams), "minio.lab", "the change names keys, never their values")

		var deadline time.Time
		require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", op.ID).Scan(&deadline))
		assert.WithinDuration(t, time.Now().Add(pbmDeadline+2*pbmStorageKeyStepLimit), deadline, time.Minute,
			"each member's change of the storage key adds its time")
	})

	t.Run("refuses inputs changed since the proposal and writes nothing", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(),
			map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)

		moved := cloneStorage(hostStorageProto)
		moved.S3.Bucket = "moved"
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(),
			map[string]string{backupStorageKey: storageJSON(t, moved)})

		assertStatus(t, f.confirm(t, op), codes.FailedPrecondition,
			"the backup settings changed since this was proposed; cancel it, then configure PBM again")

		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.True(t, plan.Stale)
	})

	t.Run("refuses a proposal whose path changed under it", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		named := cloneStorage(pmmStorageProto)
		named.PathTemplate = "{cluster_name}"
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: named, Credentials: canaryCredentials})
		_, err := db.Exec("UPDATE om_clusters SET name = 'renamed' WHERE id = $1", f.clusterID)
		require.NoError(t, err)

		assertStatus(t, f.confirm(t, op), codes.FailedPrecondition,
			"the backup settings changed since this was proposed; cancel it, then configure PBM again")
		assert.Len(t, pendingKeys(t, db, op.ID), 1, "a refused Confirm promotes nothing")
	})

	t.Run("refuses once PMM no longer owns the backup agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		appendAcceptedState(t, db, f.pbmCluster, backupOwnerExternal)

		assertStatus(t, f.confirm(t, op), codes.FailedPrecondition,
			"the backup storage of cluster "+f.clusterID+" can change only once PMM has installed PBM on it")
	})

	t.Run("refuses an operation with no sealed configuration", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := insertPbmOp(t, db, f.pbmCluster, pbmConfigureKind, models.OmOperationAwaitingConfirmation)

		assertStatus(t, f.confirm(t, op), codes.Internal, "pbm.configure "+op.ID+" has no sealed configuration")
	})
}

// clusterSettingsChanges returns the params of each settings change recorded at the cluster scope, oldest first.
func clusterSettingsChanges(t *testing.T, db *reform.DB, clusterID string) []map[string]any {
	t.Helper()
	rows, err := db.Query(
		"SELECT params FROM om_operations WHERE kind = 'settings_change' AND params->>'cluster_id' = $1 ORDER BY created_at", clusterID)
	require.NoError(t, err)
	defer rows.Close()
	var changes []map[string]any
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		var params map[string]any
		require.NoError(t, json.Unmarshal(raw, &params))
		changes = append(changes, params)
	}
	require.NoError(t, rows.Err())
	return changes
}

// clusterKeysRows counts the keys rows and the setting secrets the cluster scope holds.
func clusterKeysRows(t *testing.T, db *reform.DB, clusterID string) (int, int) {
	t.Helper()
	var settings, secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_settings WHERE cluster_id = $1 AND key = $2",
		clusterID, backupCredentialsKey).Scan(&settings))
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = 'setting' AND cluster_id = $1",
		clusterID).Scan(&secrets))
	return settings, secrets
}

// applied runs a configure of the settings as they stand to success, so PMM records what it applied.
func (f configureFixture) applied(t *testing.T) {
	t.Helper()
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(f.svc.db.Querier, resp.OperationId)
	require.NoError(t, err)
	require.NoError(t, f.confirm(t, op))
	runHook(t, f.svc.db, pbmConfigureOnSucceeded, op)
	_, err = f.svc.db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
}

func TestClusterScopeProposals(t *testing.T) {
	t.Parallel()
	t.Run("inherit removes the storage and keys in one change and plans the inherited storage", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(),
			map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
			backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
		})
		f.applied(t)
		before := len(clusterSettingsChanges(t, db, f.clusterID))

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{InheritStorage: true})
		proposal := pbmParamsOf(op).Configure.Proposal
		require.NotNil(t, proposal)
		assert.True(t, proposal.RemoveStorage)
		assert.True(t, proposal.RemoveKeys)

		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.True(t, plan.ConfiguredBefore)
		changes := map[string]*omv1.BackupConfigureChange{}
		for _, change := range plan.Changes {
			changes[change.Path] = change
		}
		require.Contains(t, changes, "storage.s3.endpointUrl")
		assert.JSONEq(t, `"https://minio.lab:9000"`, changes["storage.s3.endpointUrl"].GetOldValue())
		assert.Empty(t, changes["storage.s3.endpointUrl"].GetNewValue(), "the inherited storage is plain S3")
		assert.Equal(t, pbmSecretStateRemoved, changes["storage.s3.credentials.access-key-id"].GetSecretState())

		require.NoError(t, f.confirm(t, op))
		stored, err := scopeBackupStorage(db.Querier, models.ClusterSettingTarget(f.clusterID))
		require.NoError(t, err)
		assert.Nil(t, stored)
		settings, secrets := clusterKeysRows(t, db, f.clusterID)
		assert.Zero(t, settings)
		assert.Zero(t, secrets)
		recorded := clusterSettingsChanges(t, db, f.clusterID)
		require.Len(t, recorded, before+1, "one change removes both")
		assert.Equal(t, "delete", recorded[before]["verb"])
		assert.Equal(t, []any{backupStorageKey, backupCredentialsKey}, recorded[before]["keys"])
	})

	t.Run("clear_credentials removes keys a host storage does not use", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		target := models.ClusterSettingTarget(f.clusterID)
		applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{
			backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
		})
		_, err := db.Exec("UPDATE om_settings SET value = $1 WHERE cluster_id = $2 AND key = $3",
			storageJSON(t, hostStorageProto), f.clusterID, backupStorageKey)
		require.NoError(t, err)

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{ClearCredentials: true})
		require.True(t, pbmParamsOf(op).Configure.Proposal.RemoveKeys)
		require.NoError(t, f.confirm(t, op))

		settings, secrets := clusterKeysRows(t, db, f.clusterID)
		assert.Zero(t, settings)
		assert.Zero(t, secrets)
		recorded := clusterSettingsChanges(t, db, f.clusterID)
		last := recorded[len(recorded)-1]
		assert.Equal(t, "delete", last["verb"])
		assert.Equal(t, []any{backupCredentialsKey}, last["keys"])
	})

	t.Run("a host storage drops keys stored while typed keys were open", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
			backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
		})
		f.svc.settingsRegistry = models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(f.svc.settingsRegistry, false))

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		proposal := pbmParamsOf(op).Configure.Proposal
		assert.True(t, proposal.DropKeys)
		assert.False(t, proposal.RemoveKeys)
		require.NoError(t, f.confirm(t, op))

		settings, secrets := clusterKeysRows(t, db, f.clusterID)
		assert.Zero(t, settings)
		assert.Zero(t, secrets)
		recorded := clusterSettingsChanges(t, db, f.clusterID)
		last := recorded[len(recorded)-1]
		assert.Equal(t, "update", last["verb"])
		assert.Equal(t, []any{backupStorageKey}, last["keys"])
		assert.Equal(t, []any{backupCredentialsKey}, last["removed_keys"], "the dropped keys are recorded")
	})
}

func TestPbmConfigureApprovalWindow(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(PbmConfigureKind(f.svc.settingsRegistry)))
	require.NoError(t, reg.Register(PbmUninstallKind()))
	f.svc.operationRegistry = reg
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
	require.Len(t, pendingKeys(t, db, op.ID), 1)

	_, err := awaitConfirmation(t.Context(), db, op, "digest", "", pbmApprovalWindow)
	require.NoError(t, err)
	op, _, err = getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationAwaitingConfirmation, op.Status)
	require.NotNil(t, op.DeadlineAt)
	assert.WithinDuration(t, time.Now().Add(pbmApprovalWindow), *op.DeadlineAt, time.Minute)

	other := insertPbmOp(t, db, f.pbmCluster, pbmUninstallKind, models.OmOperationChecking)
	_, err = db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 hour' WHERE id = $1", other.ID)
	require.NoError(t, err)
	other, _, err = getOperation(db.Querier, other.ID)
	require.NoError(t, err)
	_, err = awaitConfirmation(t.Context(), db, other, "digest", "", 0)
	require.NoError(t, err)

	_, err = db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", op.ID)
	require.NoError(t, err)
	_, err = f.svc.ConfirmOperation(callerContext(t), &omv1.ConfirmOperationRequest{OperationId: op.ID, Version: op.Version})
	assertStatus(t, err, codes.FailedPrecondition, "the operation waited for confirmation longer than 24 hours; start it again")

	newTestRunner(t, db, reg, nil, nil).Tick(t.Context())
	op, _, err = getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationCancelled, op.Status)
	require.NotNil(t, op.CancelledBy)
	assert.Equal(t, approvalExpiredBy, *op.CancelledBy)
	assert.Empty(t, pendingKeys(t, db, op.ID), "the cancel deletes the keys it held")

	other, _, err = getOperation(db.Querier, other.ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationAwaitingConfirmation, other.Status, "a kind without a window waits")
}

func TestPbmConfigureFailedInCheckingDropsItsKeys(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		ago    string
		locked bool
		status models.OmOperationStatus
		keys   int
	}{
		"failed for the window and holding no locks": {ago: "25 hours", status: models.OmOperationCancelled},
		"failed an hour ago":                         {ago: "1 hour", status: models.OmOperationFailed, keys: 1},
		"failed for the window but holding locks":    {ago: "25 hours", locked: true, status: models.OmOperationFailed, keys: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newConfigureFixture(t, db, defaultPBMVersion)
			reg := NewOperationRegistry()
			require.NoError(t, reg.Register(PbmConfigureKind(f.svc.settingsRegistry)))
			op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
			require.Len(t, pendingKeys(t, db, op.ID), 1)
			_, err := db.Exec("UPDATE om_operations SET status = 'failed', error_code = $1, finished_at = now() - $2::interval "+
				"WHERE id = $3", pbmReasonAgentMissing, tc.ago, op.ID)
			require.NoError(t, err)
			if tc.locked {
				require.NoError(t, acquireLocks(db.Querier, op.ID, pbmLockSet(op)))
			}

			newTestRunner(t, db, reg, nil, nil).Tick(t.Context())

			op, _, err = getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.status, op.Status)
			assert.Len(t, pendingKeys(t, db, op.ID), tc.keys)
			if tc.status == models.OmOperationCancelled {
				require.NotNil(t, op.CancelledBy)
				assert.Equal(t, approvalExpiredBy, *op.CancelledBy)
			}
		})
	}
}

func TestPbmConfigureStaleConfirmIsJudgedAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(facts map[string]any)
		status models.OmOperationStatus
		code   string
	}{
		"a member's agent stops": {
			change: func(facts map[string]any) { facts[factPbmHostUnitActive] = "inactive" },
			status: models.OmOperationFailed, code: pbmReasonAgentMissing,
		},
		"a member's package build changes within the release": {
			change: func(facts map[string]any) { facts[factPbmHostPackageVersion] = defaultPBMVersion + "-2.jammy" },
			status: models.OmOperationAwaitingConfirmation,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newConfigureFixture(t, db, defaultPBMVersion)
			reg := NewOperationRegistry()
			require.NoError(t, reg.Register(PbmConfigureKind(f.svc.settingsRegistry)))
			f.svc.operationRegistry = reg
			reader := &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}}
			for _, memberID := range f.memberIDs {
				reader.facts[memberID] = map[string]any{
					factAgentElevation: elevationRoot, factPbmHostInstalled: true,
					factPbmHostUnitActive: pbmUnitActive, factPbmHostPackageVersion: defaultPBMVersion + "-1.jammy",
				}
				reader.at[memberID] = time.Now()
			}
			checks := newFactCheckProvider(reader)
			f.svc.checks = checks
			runner := newTestRunner(t, db, reg, checks, nil)
			op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
			require.NotNil(t, op.RescanRequestedAt, "a configure begins on a scan of its own")

			runner.Tick(t.Context())
			op, _, err := getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			require.Equal(t, models.OmOperationChecking, op.Status, "facts an earlier check read are not judged")
			for _, memberID := range f.memberIDs {
				reader.at[memberID] = time.Now()
			}
			runner.Tick(t.Context())
			op, _, err = getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			require.Equal(t, models.OmOperationAwaitingConfirmation, op.Status)
			reviewed := *op.ReportDigest

			tc.change(reader.facts[f.memberIDs[1]])
			_, err = f.svc.ConfirmOperation(callerContext(t), &omv1.ConfirmOperationRequest{OperationId: op.ID, Version: op.Version})
			assertStatus(t, err, codes.FailedPrecondition, "reviewed plan is stale; operation returned to checking")
			op, _, err = getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationChecking, op.Status)
			assert.Nil(t, op.ReportDigest, "the reviewed digest no longer stands")
			require.NotNil(t, op.DeadlineAt)
			assert.WithinDuration(t, time.Now().Add(pbmDeadline), *op.DeadlineAt, time.Minute, "checking runs under the kind's deadline")

			runner.Tick(t.Context())
			op, _, err = getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationChecking, op.Status, "a reading from before the return is not judged")

			for _, memberID := range f.memberIDs {
				reader.at[memberID] = time.Now()
			}
			runner.Tick(t.Context())
			op, _, err = getOperation(db.Querier, op.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.status, op.Status)
			if tc.code != "" {
				require.NotNil(t, op.ErrorCode)
				assert.Equal(t, tc.code, *op.ErrorCode)
				return
			}
			require.NotNil(t, op.ReportDigest)
			assert.NotEqual(t, reviewed, *op.ReportDigest, "it awaits confirmation of what it sees now")
		})
	}
}

func TestPbmConfigureDigestCoversAgentFacts(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
	kind := PbmConfigureKind(f.svc.settingsRegistry)
	reader := &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}}
	digest := func(version string) string {
		t.Helper()
		for _, memberID := range f.memberIDs {
			reader.facts[memberID] = map[string]any{
				factAgentElevation: elevationRoot, factPbmHostInstalled: true,
				factPbmHostUnitActive: pbmUnitActive, factPbmHostPackageVersion: "2.17.0-1",
			}
			reader.at[memberID] = time.Now()
		}
		reader.facts[f.memberIDs[1]][factPbmHostPackageVersion] = version
		set, facts, _, _, err := newFactCheckProvider(reader).CheckInputs(t.Context(), op, kind)
		require.NoError(t, err)
		out, err := computeReportDigest(set, facts)
		require.NoError(t, err)
		return out
	}
	assert.NotEqual(t, digest("2.17.0-1"), digest("2.17.0-2"), "one member's package version reaches the digest")
}

func TestPbmConfigureOnSucceededAndOnTerminal(t *testing.T) {
	t.Parallel()
	t.Run("success records the configuration it applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		_, before := backupOwner(t, db, f.clusterID)

		runHook(t, db, pbmConfigureOnSucceeded, op)
		config := acceptedConfig(t, db, f.clusterID)
		require.NotNil(t, config)
		desired := pbmParamsOf(op).Configure.Desired
		assert.Equal(t, desired.Version, config.Version)
		assert.Equal(t, desired.Observable, config.Observable)
		assert.Equal(t, op.ID, config.OperationID)
		require.NotNil(t, config.AppliedAt)
		owner, after := backupOwner(t, db, f.clusterID)
		assert.Equal(t, backupOwnerOperations, owner)
		assert.Equal(t, before+1, after)

		t.Run("and drops it when PMM stops owning the agent", func(t *testing.T) {
			runHook(t, db, func(tx *reform.TX, _ *models.OmOperation) error {
				return setBackupOwner(tx, f.clusterID, "", op.ID)
			}, op)
			assert.Nil(t, acceptedConfig(t, db, f.clusterID))
		})
	})

	t.Run("success of a change of the storage key alone keeps when the configuration was applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _, first := newKeyFixture(t, db)
		applied := acceptedConfig(t, db, f.clusterID)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("ROTATED")})
		require.False(t, pbmAppliesConfig(pbmParamsOf(op)))

		runHook(t, db, pbmConfigureOnSucceeded, op)
		config := acceptedConfig(t, db, f.clusterID)
		assert.Equal(t, pbmParamsOf(op).Configure.Desired.KeyRef, config.KeyRef)
		assert.NotEqual(t, pbmParamsOf(first).Configure.Desired.KeyRef, config.KeyRef)
		assert.Equal(t, op.ID, config.OperationID)
		assert.Equal(t, applied.AppliedAt, config.AppliedAt)
	})

	t.Run("success records nothing once PMM no longer owns the agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		appendAcceptedState(t, db, f.pbmCluster, backupOwnerExternal)

		runHook(t, db, pbmConfigureOnSucceeded, op)
		assert.Nil(t, acceptedConfig(t, db, f.clusterID))
	})

	t.Run("the recorded document holds no key value", func(t *testing.T) {
		rendered := pbmRendered{Document: map[string]any{"storage": map[string]any{"type": "s3", "s3": map[string]any{
			"bucket": "pmm", "credentials": map[string]any{"access-key-id": canaryAccessKeyID, "uncatalogued": canarySecretAccessKey},
		}}}}
		config, err := pbmConfigOf(rendered)
		require.NoError(t, err)
		encoded, err := json.Marshal(config)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), canaryAccessKeyID)
		assert.NotContains(t, string(encoded), canarySecretAccessKey, "an uncatalogued key is dropped too")
		assert.Equal(t, "pmm", pbmLeaf(config.Document, "storage.s3.bucket"))
	})

	t.Run("a terminal deletes only its own pending keys", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
		require.Len(t, pendingKeys(t, db, op.ID), 1)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ProjectSettingTarget(newProject(t, db)), map[string]string{
			backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON("AKIAOTHER", "other"),
		})
		var before int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets").Scan(&before))

		runHook(t, db, pbmConfigureOnTerminal, op)
		assert.Empty(t, pendingKeys(t, db, op.ID))
		var after int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets").Scan(&after))
		assert.Equal(t, before-1, after)
	})
}

func TestGetBackupConfigurePlan(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)

	t.Run("an id that is no configure is not found", func(t *testing.T) {
		uninstall := insertPbmOp(t, db, f.pbmCluster, pbmUninstallKind, models.OmOperationCancelled)
		for _, id := range []string{"not-a-uuid", uuid.NewString(), uninstall.ID} {
			_, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: id})
			assertStatus(t, err, codes.NotFound, "configure operation "+id+" was not found")
		}
	})

	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
	plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
	require.NoError(t, err)
	assert.Equal(t, f.clusterID, plan.ClusterId)
	assert.False(t, plan.ConfiguredBefore)
	assert.False(t, plan.Stale)
	assert.Equal(t, defaultPBMVersion, plan.PbmVersion)
	assert.Equal(t, []string{pbmImpactCheck, pbmImpactKeys}, plan.Impact)
	changes := map[string]*omv1.BackupConfigureChange{}
	for _, change := range plan.Changes {
		changes[change.Path] = change
	}
	require.Contains(t, changes, "storage.s3.endpointUrl")
	assert.JSONEq(t, `"https://minio.lab:9000"`, changes["storage.s3.endpointUrl"].GetNewValue())
	assert.Empty(t, changes["storage.s3.endpointUrl"].GetOldValue())
	for _, path := range []string{"storage.s3.credentials.access-key-id", "storage.s3.credentials.secret-access-key"} {
		require.Contains(t, changes, path)
		assert.Equal(t, pbmSecretStateSet, changes[path].GetSecretState())
		assert.Empty(t, changes[path].GetNewValue())
	}
	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), canaryAccessKeyID)
	assert.NotContains(t, string(encoded), canarySecretAccessKey)

	t.Run("a configure that failed before it started still judges its proposal", func(t *testing.T) {
		_, err := db.Exec("UPDATE om_operations SET status = 'failed', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := db.Exec("UPDATE om_operations SET status = 'checking', finished_at = NULL WHERE id = $1", op.ID)
			assert.NoError(t, err)
		})
		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.False(t, plan.Stale, "the settings with the proposal still give the sealed configuration")
		got := map[string]*omv1.BackupConfigureChange{}
		for _, change := range plan.Changes {
			got[change.Path] = change
		}
		assert.JSONEq(t, `"https://minio.lab:9000"`, got["storage.s3.endpointUrl"].GetNewValue())
	})

	t.Run("a later change shows what it changes from the applied one", func(t *testing.T) {
		require.NoError(t, f.confirm(t, op))
		runHook(t, db, pbmConfigureOnSucceeded, op)
		_, err := db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)

		moved := cloneStorage(pmmStorageProto)
		moved.S3.Bucket = "moved"
		next := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: moved, Credentials: otherCredentials("ROTATED")})
		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: next.ID})
		require.NoError(t, err)
		assert.True(t, plan.ConfiguredBefore)
		assert.Equal(t, []string{pbmImpactCheck, pbmImpactLocation, pbmImpactKeys}, plan.Impact)
		paths := make([]string, 0, len(plan.Changes))
		for _, change := range plan.Changes {
			paths = append(paths, change.Path)
			if strings.Contains(change.Path, "credentials") {
				assert.Equal(t, pbmSecretStateChanged, change.SecretState)
			}
		}
		assert.Equal(t, []string{
			"storage.s3.bucket", "storage.s3.credentials.access-key-id", "storage.s3.credentials.secret-access-key",
		}, paths, "only what changes is listed, the keys always")
	})
}

func TestPbmConfigureState(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	reader := &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}, errs: map[string]error{}}
	reads := pbmMemberReads{memberIDs: f.memberIDs, readAt: map[string]time.Time{}}
	logger, hook := logrustest.NewNullLogger()
	state := func() *omv1.PbmConfigureState {
		t.Helper()
		out, err := pbmConfigureState(t.Context(), db.Querier, logrus.NewEntry(logger), f.svc.settingsRegistry, reader, f.clusterID, reads, nil, storageKeyStore{})
		require.NoError(t, err)
		return out
	}
	assertWarned := func(message, operationID, cause string) {
		t.Helper()
		require.Len(t, hook.AllEntries(), 1)
		entry := hook.LastEntry()
		assert.Equal(t, logrus.WarnLevel, entry.Level)
		assert.Equal(t, message, entry.Message)
		assert.Equal(t, operationID, entry.Data["operation_id"])
		logged, ok := entry.Data[logrus.ErrorKey].(error)
		require.True(t, ok)
		require.EqualError(t, logged, cause)
		hook.Reset()
	}

	got := state()
	assert.Equal(t, pbmConfigureNone, got.State, "no storage and nothing applied leave nothing to apply")
	assert.Empty(t, got.Reason)

	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
	unread, ok := pbmMemberByID(pbmParamsOf(op), f.memberIDs[1])
	require.True(t, ok)
	hosts := pbmHostsOf(pbmParamsOf(op), f.memberIDs)
	got = state()
	assert.Equal(t, pbmConfigureChecking, got.State)
	assert.Equal(t, op.ID, got.OperationId)
	assert.Empty(t, got.Reason, "no scan has ended yet")

	_, err := db.Exec("UPDATE om_operations SET created_at = now() - interval '50 seconds', "+
		"rescan_requested_at = now() - interval '50 seconds' WHERE id = $1", op.ID)
	require.NoError(t, err)
	reader.facts[f.memberIDs[0]], reader.at[f.memberIDs[0]] = map[string]any{factAgentElevation: elevationRoot}, time.Now().Add(-2*time.Minute)
	reader.facts[f.memberIDs[1]], reader.at[f.memberIDs[1]] = map[string]any{factAgentElevation: elevationRoot}, time.Now().Add(-time.Hour)
	reader.errs[f.memberIDs[0]] = errors.New("extensions unavailable")
	assert.Empty(t, state().Reason, "nothing is read during the first minute")
	delete(reader.errs, f.memberIDs[0])
	_, err = db.Exec("UPDATE om_operations SET created_at = now() - interval '61 seconds', "+
		"rescan_requested_at = now() - interval '61 seconds' WHERE id = $1", op.ID)
	require.NoError(t, err)
	got = state()
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, checkUnanswered+".", got.Detail, "a scan still running names nobody")
	reader.at[f.memberIDs[0]] = time.Now()
	got = state()
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, "PMM has not read the members on "+unread.Host+" yet; check that their pmm-agents are connected", got.Detail,
		"an ended scan names only the members it missed")

	_, err = db.Exec("UPDATE om_operations SET rescan_requested_at = NULL WHERE id = $1", op.ID)
	require.NoError(t, err)
	reader.at[f.memberIDs[1]] = time.Now().Add(-2 * time.Minute)
	got = state()
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, "PMM has not read the members on "+unread.Host+" yet; check that their pmm-agents are connected", got.Detail,
		"a reading from before the check began does not count")

	_, err = db.Exec("UPDATE om_operations SET created_at = now() - interval '10 minutes' WHERE id = $1", op.ID)
	require.NoError(t, err)
	reader.at[f.memberIDs[0]] = time.Now().Add(-time.Hour)
	reader.at[f.memberIDs[1]] = time.Now().Add(-time.Hour)
	assert.Equal(t, checkUnanswered+".", state().Detail, "a check that nobody answered names nobody")
	reader.at[f.memberIDs[0]] = time.Now().Add(-6 * time.Minute)
	got = state()
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, "PMM has not read the members on "+pbmNamedHosts(hosts)+" yet; check that their pmm-agents are connected",
		got.Detail, "a check whose readings are all too old names every member")
	reader.at[f.memberIDs[0]] = time.Now()

	assert.Empty(t, hook.AllEntries())
	reader.errs[f.memberIDs[1]] = errors.New("extensions unavailable")
	got = state()
	assert.Equal(t, pbmConfigureChecking, got.State, "a member that cannot be read keeps the state")
	assert.Equal(t, op.ID, got.OperationId)
	assert.Empty(t, got.Reason)
	assert.Empty(t, got.Detail)
	assertWarned("failed to read why the backup configure is where it is", op.ID,
		"failed to read the check of member "+f.memberIDs[1]+": extensions unavailable")
	delete(reader.errs, f.memberIDs[1])

	require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
		return returnToChecking(tx, op.ID, true, PbmConfigureKind(f.svc.settingsRegistry))
	}))
	got = state()
	assert.Empty(t, got.Reason, "a return to checking waits for a new scan")
	_, err = db.Exec("UPDATE om_operations SET rescan_requested_at = now() - interval '61 seconds' WHERE id = $1", op.ID)
	require.NoError(t, err)
	reader.at[f.memberIDs[0]] = time.Now().Add(-90 * time.Second)
	reader.at[f.memberIDs[1]] = time.Now().Add(-2 * time.Minute)
	assert.Equal(t, checkUnanswered+".", state().Detail, "a scan from before the return does not end the new one")
	reader.at[f.memberIDs[0]] = time.Now()
	got = state()
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, "PMM has not read the members on "+unread.Host+" yet; check that their pmm-agents are connected", got.Detail,
		"the scan after the return names the member it missed")

	_, err = db.Exec("UPDATE om_operations SET status = 'awaiting_confirmation' WHERE id = $1", op.ID)
	require.NoError(t, err)
	got = state()
	assert.Equal(t, pbmConfigureAwaitingApproval, got.State)
	assert.Empty(t, got.Reason)

	require.NoError(t, f.confirm(t, op))
	for _, opStatus := range []string{"queued", "running", "cancelling", "verify_pending"} {
		_, err = db.Exec("UPDATE om_operations SET status = $1 WHERE id = $2", opStatus, op.ID)
		require.NoError(t, err)
		assert.Equal(t, pbmConfigureApplying, state().State, opStatus)
	}

	_, err = db.Exec("UPDATE om_operations SET status = 'failed', error_code = 'failed', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
	refresh := insertStepResult(t, db, op, pbmRefreshStep, models.OmStepFailed, pbmStepRef{Reason: pbmReasonStateNotRefreshed})
	got = state()
	assert.Equal(t, pbmConfigureFailed, got.State)
	assert.Equal(t, pbmReasonStateNotRefreshed, got.Reason, "a refresh that failed after the apply is not a failed apply")
	assert.Equal(t, "PBM was configured, but the backup state could not be refreshed", got.Detail)

	runHook(t, db, pbmConfigureOnSucceeded, op)
	_, err = db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() - interval '1 minute' WHERE id = $1", op.ID)
	require.NoError(t, err)
	got = state()
	assert.Equal(t, pbmConfigureApplied, got.State)
	assert.Equal(t, op.ID, got.OperationId)
	assert.NotNil(t, got.AppliedAt)
	assert.Empty(t, got.Reason)

	_, err = db.Exec("UPDATE om_operation_steps SET status = 'succeeded', result = $1 WHERE id = $2",
		encodeJSON(pbmStepRef{Unread: []string{unread.Host}}), refresh)
	require.NoError(t, err)
	reads.readAt[f.memberIDs[1]] = time.Now().Add(-time.Hour)
	got = state()
	assert.Equal(t, pbmConfigureApplied, got.State)
	assert.Equal(t, pbmReasonMembersUnread, got.Reason)
	assert.Equal(t, "PBM was configured, but PMM could not read the members on "+unread.Host+"; the next scan checks them", got.Detail)
	delete(reads.readAt, f.memberIDs[1])
	assert.Equal(t, pbmReasonMembersUnread, state().Reason, "a member the summary has no reading of is unread")
	reads.memberIDs = []string{f.memberIDs[0]}
	assert.Empty(t, state().Reason, "a member no longer in the cluster is not named")
	reads.memberIDs = f.memberIDs
	reads.readAt[f.memberIDs[1]] = time.Now()
	got = state()
	assert.Empty(t, got.Reason, "a scan read the member since")
	assert.Empty(t, got.Detail)

	_, err = db.Exec("UPDATE om_operation_steps SET result = '{\"unread\": 1}' WHERE id = $1", refresh)
	require.NoError(t, err)
	got = state()
	assert.Equal(t, pbmConfigureApplied, got.State, "a refresh that cannot be read keeps the state")
	assert.Empty(t, got.Reason)
	assertWarned("failed to read the members the backup configure left unread", op.ID,
		"failed to read the refresh of configure "+op.ID+": json: cannot unmarshal number into Go struct field pbmStepRef.unread of type []string")

	moved := cloneStorage(hostStorageProto)
	moved.S3.Bucket = "moved"
	target := models.ClusterSettingTarget(f.clusterID)
	applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{backupStorageKey: storageJSON(t, moved)})
	assert.Equal(t, pbmConfigurePendingApply, state().State, "settings that give another configuration wait to be applied")

	moved.PathTemplate = "{cluster_name}"
	applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{backupStorageKey: storageJSON(t, moved)})
	_, err = db.Exec("UPDATE om_clusters SET name = 'rs 0' WHERE id = $1", f.clusterID)
	require.NoError(t, err)
	got = state()
	assert.Equal(t, pbmConfigureCannotApply, got.State)
	assert.Equal(t, pbmReasonNotRenderable, got.Reason)
	assert.Equal(t, "the storage path of cluster "+f.clusterID+" cannot be built: {cluster_name} holds characters a path cannot carry",
		got.Detail)

	applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{
		backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
	})
	closed := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(closed, false))
	got, err = pbmConfigureState(t.Context(), db.Querier, f.svc.l, closed, reader, f.clusterID, reads, nil, storageKeyStore{})
	require.NoError(t, err)
	assert.Equal(t, pbmConfigureCannotApply, got.State)
	assert.Equal(t, backupTypedKeysClosed, got.Reason)
	assert.Equal(t, "the backup storage of cluster "+f.clusterID+" is not complete: typed storage keys are not available yet", got.Detail)
}

// movedStorage is hostStorageProto in another bucket.
func movedStorage() *omv1.BackupStorage {
	storage := cloneStorage(hostStorageProto)
	storage.S3.Bucket = "moved"
	return storage
}

// setStorage writes the cluster's storage setting without a configure.
func (f configureFixture) setStorage(t *testing.T, storage *omv1.BackupStorage) {
	t.Helper()
	applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
		map[string]string{backupStorageKey: storageJSON(t, storage)})
}

// abandoned runs a configure of the storage that is abandoned after its apply step ended with ref, nil when none ran.
func (f configureFixture) abandoned(t *testing.T, storage *omv1.BackupStorage, ref *pbmStepRef) {
	t.Helper()
	f.setStorage(t, storage)
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(f.svc.db.Querier, resp.OperationId)
	require.NoError(t, err)
	require.NoError(t, f.confirm(t, op))
	if ref != nil {
		insertStepResult(t, f.svc.db, op, pbmConfigApplyStep, models.OmStepFailed, *ref)
	}
	_, err = f.svc.db.Exec("UPDATE om_operations SET status = 'abandoned', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
}

// configureStateOf returns the cluster's configure state, with no member read.
func (f configureFixture) configureStateOf(t *testing.T) *omv1.PbmConfigureState {
	t.Helper()
	state, err := pbmConfigureState(t.Context(), f.svc.db.Querier, f.svc.l, f.svc.settingsRegistry, nil, f.clusterID, pbmMemberReads{}, nil, storageKeyStore{})
	require.NoError(t, err)
	return state
}

func TestPbmConfigureStateAfterAnAbandonedApply(t *testing.T) {
	t.Parallel()
	const unknownText = "an earlier change of the backup settings did not finish but may have reached PBM, so PMM does not know " +
		"which settings PBM has; apply the backup settings again"
	assertUnknown := func(t *testing.T, f configureFixture) {
		t.Helper()
		state := f.configureStateOf(t)
		assert.Equal(t, "pending_apply", state.State)
		assert.Equal(t, "config_unknown", state.Reason)
		assert.Equal(t, unknownText, state.Detail)
	}

	for name, tc := range map[string]struct {
		storage *omv1.BackupStorage
		ref     *pbmStepRef
		unknown bool
	}{
		"an apply PBM may have got":            {storage: movedStorage(), ref: &pbmStepRef{MayHaveReached: true}, unknown: true},
		"an accepted apply":                    {storage: movedStorage(), ref: &pbmStepRef{SubmissionID: "sub-1"}, unknown: true},
		"a lost send, then a refused one":      {storage: movedStorage(), ref: &pbmStepRef{SendLost: true, Reason: "privilege"}, unknown: true},
		"a refused send":                       {storage: movedStorage(), ref: &pbmStepRef{Reason: "privilege"}},
		"a send that never left PMM":           {storage: movedStorage(), ref: &pbmStepRef{}},
		"no apply":                             {storage: movedStorage()},
		"an apply of the settings PBM has now": {storage: hostStorageProto, ref: &pbmStepRef{SubmissionID: "sub-1", MayHaveReached: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConfigureFixture(t, parallelTestDB(t), defaultPBMVersion)
			f.setStorage(t, hostStorageProto)
			f.applied(t)
			f.abandoned(t, tc.storage, tc.ref)
			f.setStorage(t, hostStorageProto)
			if tc.unknown {
				assertUnknown(t, f)
				return
			}
			state := f.configureStateOf(t)
			assert.Equal(t, "applied", state.State)
			assert.Empty(t, state.Reason)
		})
	}

	t.Run("only a configure that succeeds settles it", func(t *testing.T) {
		t.Parallel()
		f := newConfigureFixture(t, parallelTestDB(t), defaultPBMVersion)
		f.setStorage(t, hostStorageProto)
		f.applied(t)
		f.abandoned(t, movedStorage(), &pbmStepRef{MayHaveReached: true})
		assertUnknown(t, f)
		f.abandoned(t, hostStorageProto, nil)
		assertUnknown(t, f)
		f.applied(t)
		state := f.configureStateOf(t)
		assert.Equal(t, "applied", state.State)
		assert.Empty(t, state.Reason)
	})

	for name, unsettled := range map[string]bool{"a pending doubt": true, "no doubt": false} {
		t.Run(name+" outlives an uninstall and an install", func(t *testing.T) {
			t.Parallel()
			f := newConfigureFixture(t, parallelTestDB(t), defaultPBMVersion)
			f.setStorage(t, hostStorageProto)
			f.applied(t)
			if unsettled {
				f.abandoned(t, movedStorage(), &pbmStepRef{MayHaveReached: true})
				f.setStorage(t, hostStorageProto)
			}
			for _, owner := range []string{"", backupOwnerOperations} {
				require.NoError(t, f.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
					return setBackupOwner(tx, f.clusterID, owner, f.creatorID(t, f.svc.db))
				}))
			}
			state := f.configureStateOf(t)
			assert.Equal(t, "pending_apply", state.State)
			assert.Equal(t, unsettled, state.Reason == "config_unknown")
			f.applied(t)
			assert.Equal(t, "applied", f.configureStateOf(t).State)
		})
	}

	t.Run("another cluster's configure does not count", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		f.setStorage(t, hostStorageProto)
		f.applied(t)
		f.abandoned(t, movedStorage(), &pbmStepRef{MayHaveReached: true})
		configs, err := unsettledConfigs(db.Querier, uuid.NewString(), nil, nil)
		require.NoError(t, err)
		assert.Empty(t, configs)
	})

	t.Run("a database error and a broken record", func(t *testing.T) {
		t.Parallel()
		_, err := unsettledConfigs(closedOmDB(t).Querier, uuid.NewString(), nil, nil)
		require.EqualError(t, err, "failed to read the configures that may have reached PBM: sql: database is closed")

		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		f.setStorage(t, hostStorageProto)
		f.abandoned(t, movedStorage(), &pbmStepRef{MayHaveReached: true})
		_, err = db.Exec("UPDATE om_operations SET params = jsonb_set(params, '{configure,desired}', '1') WHERE kind = $1", pbmConfigureKind)
		require.NoError(t, err)
		_, err = unsettledConfigs(db.Querier, f.clusterID, nil, nil)
		require.EqualError(t, err, "failed to decode a configure that may have reached PBM: "+
			"json: cannot unmarshal number into Go value of type models.AcceptedBackupConfig")
	})
}

func TestGetBackupConfigurePlanAfterAnAbandonedApply(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	f.setStorage(t, hostStorageProto)
	f.applied(t)
	f.abandoned(t, movedStorage(), &pbmStepRef{MayHaveReached: true})
	f.setStorage(t, hostStorageProto)
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)

	plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: resp.OperationId})
	require.NoError(t, err)
	assert.True(t, plan.CurrentUnknown)
	assert.True(t, plan.ConfiguredBefore)
	assert.Contains(t, plan.Impact, pbmImpactLocation, "the backups in the storage PBM may have stay there")
	changes := map[string]*omv1.BackupConfigureChange{}
	for _, change := range plan.Changes {
		assert.Empty(t, change.OldValue)
		changes[change.Path] = change
	}
	require.Contains(t, changes, "storage.s3.bucket")
	assert.JSONEq(t, string(encodeJSON(hostStorageProto.S3.Bucket)), changes["storage.s3.bucket"].GetNewValue())

	require.Contains(t, changes, "storage.type")
}

func TestConfigNotAppliedAfterAChangeOfTheKeyAlone(t *testing.T) {
	ref := pbmStepRef{Reason: pbmReasonConfigNotApplied}
	assert.Equal(t, "PBM's configuration on the cluster is not the one PMM applied, and a change of the storage key alone does not write it; "+
		"abandon this operation, then configure PBM again", pbmReasonDetail(ref, pbmConfigureKind, pbmParams{Keys: &pbmKeyPlan{Check: true}}))
	assert.Equal(t, "PBM's configuration on the cluster does not match what PMM applied",
		pbmReasonDetail(ref, pbmConfigureKind, pbmParams{Keys: &pbmKeyPlan{}}))
}

func TestPbmConfigChangesWithTheAppliedConfigurationUnknown(t *testing.T) {
	config := func(s3 map[string]any, secrets map[string]string) models.AcceptedBackupConfig {
		return models.AcceptedBackupConfig{
			Document: map[string]any{"storage": map[string]any{"type": "s3", "s3": s3}}, SecretIDs: secrets,
		}
	}
	const keyID, sessionToken = "storage.s3.credentials.access-key-id", "storage.s3.credentials.session-token"
	desired := config(map[string]any{"bucket": "new"}, map[string]string{keyID: "id-3"})
	possible := []models.AcceptedBackupConfig{
		config(map[string]any{"bucket": "moved", "endpointUrl": "http://minio:9000"}, map[string]string{keyID: "id-2", sessionToken: "id-4"}),
		config(map[string]any{"bucket": "old", "endpointUrl": "http://minio:9000", "region": "us-east-1"}, map[string]string{keyID: "id-1"}),
	}
	assert.Equal(t, []*omv1.BackupConfigureChange{
		{Path: "storage.s3.bucket", NewValue: `"new"`},
		{Path: keyID, SecretState: "set"},
		{Path: sessionToken, SecretState: "removed"},
		{Path: "storage.s3.endpointUrl"},
		{Path: "storage.s3.region"},
		{Path: "storage.type", NewValue: `"s3"`},
	}, pbmConfigChanges(nil, possible, desired), "what either configuration has and the change does not is removed, with no old value")
}

func TestGetBackupConfigurePlanNamesWhatAnUnknownConfigurationLoses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ applied, abandoned *omv1.BackupStorage }{
		"of the last applied one": {applied: fsStorageProto, abandoned: movedStorage()},
		"of the one PBM may have": {applied: hostStorageProto, abandoned: fsStorageProto},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConfigureFixture(t, parallelTestDB(t), defaultPBMVersion)
			f.setStorage(t, tc.applied)
			f.applied(t)
			f.abandoned(t, tc.abandoned, &pbmStepRef{MayHaveReached: true})
			f.setStorage(t, hostStorageProto)
			resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
			require.NoError(t, err)
			plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: resp.OperationId})
			require.NoError(t, err)
			i := slices.IndexFunc(plan.Changes, func(change *omv1.BackupConfigureChange) bool { return change.Path == "storage.filesystem.path" })
			require.GreaterOrEqual(t, i, 0)
			assert.Empty(t, plan.Changes[i].OldValue)
			assert.Empty(t, plan.Changes[i].NewValue)
		})
	}
}

func TestGetBackupConfigurePlanWithoutAChange(t *testing.T) {
	t.Parallel()
	f := newConfigureFixture(t, parallelTestDB(t), defaultPBMVersion)
	f.setStorage(t, hostStorageProto)
	f.applied(t)
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: resp.OperationId})
	require.NoError(t, err)
	assert.Empty(t, plan.Changes)
	assert.Equal(t, []string{"PMM applies the same configuration again, and PBM checks the storage from every backup agent."}, plan.Impact)
}

func TestNothingChangesWithStorageKeysThatStayOnly(t *testing.T) {
	unchanged := &omv1.BackupConfigureChange{Path: "storage.s3.credentials.access-key-id", SecretState: pbmSecretStateUnchanged}
	assert.True(t, pbmNothingChanges(nil))
	assert.True(t, pbmNothingChanges([]*omv1.BackupConfigureChange{unchanged}))
	assert.False(t, pbmNothingChanges([]*omv1.BackupConfigureChange{unchanged, {Path: "storage.s3.bucket", NewValue: `"new"`}}))
	for _, state := range []string{pbmSecretStateSet, pbmSecretStateChanged, pbmSecretStateRemoved} {
		assert.False(t, pbmNothingChanges([]*omv1.BackupConfigureChange{unchanged, {Path: "storage.s3.credentials.session-token", SecretState: state}}), state)
	}
}

func TestGetBackupConfigurePlanLeavesItsOwnApplyOut(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	f.setStorage(t, hostStorageProto)
	f.applied(t)
	f.setStorage(t, movedStorage())
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	insertStepResult(t, db, op, pbmConfigApplyStep, models.OmStepRunning, pbmStepRef{SubmissionID: "sub-1"})
	plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
	require.NoError(t, err)
	assert.False(t, plan.CurrentUnknown)
	require.Len(t, plan.Changes, 1)
	assert.Equal(t, "storage.s3.bucket", plan.Changes[0].Path)
	assert.JSONEq(t, string(encodeJSON(hostStorageProto.S3.Bucket)), plan.Changes[0].OldValue)
}

func TestListClusterPbmSummariesCarriesTheConfigureState(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	reader := &fakeFactReader{facts: map[string]map[string]any{
		f.clusterID: {factPbmClusterState: pbmStateNotConfigured},
	}, at: map[string]time.Time{}}
	f.svc.pbmFactReader = reader
	summary := func() *omv1.PbmSummary {
		t.Helper()
		resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
		require.NoError(t, err)
		require.Len(t, resp.Summaries, 1)
		return resp.Summaries[0]
	}

	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
	_, err := db.Exec("UPDATE om_operations SET status = 'awaiting_confirmation' WHERE id = $1", op.ID)
	require.NoError(t, err)
	got := summary()
	assert.Equal(t, pbmStateNotConfigured, got.State)
	require.NotNil(t, got.Configure)
	assert.Equal(t, pbmConfigureAwaitingApproval, got.Configure.State)
	assert.Equal(t, op.ID, got.Configure.OperationId)

	require.NoError(t, f.confirm(t, op))
	runHook(t, db, pbmConfigureOnSucceeded, op)
	_, err = db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
	got = summary()
	require.NotNil(t, got.Configure)
	assert.Equal(t, pbmConfigureApplied, got.Configure.State)

	unread, ok := pbmMemberByID(pbmParamsOf(op), f.memberIDs[1])
	require.True(t, ok)
	insertStepResult(t, db, op, pbmRefreshStep, models.OmStepSucceeded, pbmStepRef{Unread: []string{unread.Host}})
	assert.Equal(t, pbmReasonMembersUnread, summary().Configure.Reason)
	reader.facts[f.memberIDs[1]], reader.at[f.memberIDs[1]] = map[string]any{factPbmHostInstalled: true}, time.Now().Add(time.Minute)
	assert.Empty(t, summary().Configure.Reason, "the summary's own read of the member counts")

	t.Run("a configure state that cannot be read leaves the summary without it", func(t *testing.T) {
		logger, hook := logrustest.NewNullLogger()
		f.svc.l = logrus.NewEntry(logger)
		_, err := db.Exec("UPDATE om_operations SET params = '{\"pbm_version\": 1}' WHERE cluster_id = $1 AND kind = $2",
			f.clusterID, pbmInstallKind)
		require.NoError(t, err)
		got := summary()
		assert.Equal(t, pbmStateNotConfigured, got.State, "the read state stays")
		assert.Nil(t, got.Configure)
		require.Len(t, hook.AllEntries(), 1)
		entry := hook.LastEntry()
		assert.Equal(t, logrus.WarnLevel, entry.Level)
		assert.Equal(t, "failed to read the backup configure state", entry.Message)
		assert.Equal(t, f.clusterID, entry.Data["cluster_id"])
		logged, ok := entry.Data[logrus.ErrorKey].(error)
		require.True(t, ok)
		require.EqualError(t, logged, "rpc error: code = Internal desc = failed to read the backup agent's release: "+
			"json: cannot unmarshal number into Go struct field pbmParams.pbm_version of type string")
	})
}

func TestPbmConfigureReadsTakeNoScopeLock(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)
	f.svc.pbmFactReader = &fakeFactReader{facts: map[string]map[string]any{
		f.clusterID: {factPbmClusterState: pbmStateNotConfigured},
	}}
	target := models.ClusterSettingTarget(f.clusterID)
	applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})
	f.applied(t)
	moved := cloneStorage(hostStorageProto)
	moved.S3.Bucket = "moved"
	applyBackupSettings(t, db, f.svc.settingsRegistry, target, map[string]string{backupStorageKey: storageJSON(t, moved)})

	// whileScopeHeld runs a read while another transaction holds the cluster scope's lock.
	whileScopeHeld := func(t *testing.T, read func() error) {
		t.Helper()
		holder, err := db.Begin()
		require.NoError(t, err)
		defer func() { assert.NoError(t, holder.Rollback()) }()
		require.NoError(t, models.LockOmSettingScope(holder.Querier, target))
		done := make(chan error, 1)
		go func() { done <- read() }()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("the read waited for the scope lock")
		}
	}

	t.Run("ListClusterPbmSummaries", func(t *testing.T) {
		whileScopeHeld(t, func() error {
			resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
			if err == nil && resp.Summaries[0].GetConfigure().GetState() != pbmConfigurePendingApply {
				err = errors.New("the summary carries no pending configure state")
			}
			return err
		})
	})

	t.Run("GetBackupConfigurePlan", func(t *testing.T) {
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		whileScopeHeld(t, func() error {
			_, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
			return err
		})
	})
}

func TestPbmConfigureFailsOnDatabaseErrors(t *testing.T) {
	t.Parallel()
	q := closedOmDB(t).Querier
	clusterID := uuid.NewString()

	_, err := pbmTargetVersion(q, clusterID, pbmNotInstalledError(clusterID))
	assertStatus(t, err, codes.Internal, "failed to read the backup agent's release: sql: database is closed")

	_, err = pbmPathVarsOf(q, clusterID)
	require.EqualError(t, err, "failed to read the names of cluster "+clusterID+": sql: database is closed")

	_, err = pbmConfigureState(t.Context(), q, logrus.WithField("test", t.Name()), models.NewOmSettingsRegistry(), nil, clusterID,
		pbmMemberReads{}, nil, storageKeyStore{})
	require.EqualError(t, err, "failed to read the cluster's configure operation: sql: database is closed")

	_, err = pbmConfigureReopenOnResume(q, &models.OmOperation{ID: clusterID, Kind: pbmConfigureKind})
	require.EqualError(t, err, "pbm.configure "+clusterID+": failed to read the refresh step: sql: database is closed")

	_, err = pbmAppliedUnread(q, pbmMemberReads{}, clusterID)
	require.EqualError(t, err, "failed to read the refresh of configure "+clusterID+": sql: database is closed")

	executor := &pbmStepExecutor{db: closedOmDB(t), op: &models.OmOperation{ID: clusterID, Kind: pbmConfigureKind}}
	_, _, err = executor.applyFinished(pbmParams{})
	require.EqualError(t, err, "pbm.configure "+clusterID+": failed to read the pbm_config_apply step: sql: database is closed")
	_, err = executor.sealedApplyMember()
	require.EqualError(t, err, "pbm.configure "+clusterID+": failed to read the apply step: sql: database is closed")
}

func TestPbmConfigureReopenOnResume(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmConfigureKind)
	apply, refresh := pbmConfigureSteps(run.op)[1], pbmConfigureSteps(run.op)[2]
	require.Equal(t, []string{pbmConfigApplyStep, pbmRefreshStep}, []string{apply.Step, refresh.Step})
	var attempt int32
	// reopen records the refresh step's next attempt with a raw result and returns the steps a resume reopens.
	reopen := func(t *testing.T, stepStatus models.OmStepStatus, result string) ([]StepKey, error) {
		t.Helper()
		attempt++
		row := &models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: refresh.TargetKind, TargetID: refresh.TargetID,
			Phase: refresh.Phase, Step: refresh.Step, Attempt: attempt, IdempotencyKey: uuid.New().String(),
			Status: stepStatus, Epoch: 3,
		}
		if result != "" {
			row.Result = []byte(result)
		}
		require.NoError(t, db.Insert(row))
		return pbmConfigureReopenOnResume(db.Querier, run.op)
	}

	keys, err := pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Empty(t, keys, "nothing before a refresh ran")

	for _, tc := range []struct {
		name   string
		status models.OmStepStatus
		result string
	}{
		{name: "nothing after a refresh that succeeded", status: models.OmStepSucceeded, result: `{}`},
		{name: "nothing after a refresh that failed otherwise", status: models.OmStepFailed, result: `{"reason":"state_not_refreshed"}`},
		{name: "nothing after a refresh with no result", status: models.OmStepFailed},
	} {
		keys, err = reopen(t, tc.status, tc.result)
		require.NoError(t, err, tc.name)
		assert.Empty(t, keys, tc.name)
	}

	keys, err = reopen(t, models.OmStepFailed, `{"reason":"storage_unreachable"}`)
	require.NoError(t, err)
	assert.Equal(t, []StepKey{apply.stepKey()}, keys, "a refresh that failed on the storage reopens the apply")

	_, err = reopen(t, models.OmStepFailed, `{"reason":1}`)
	require.EqualError(t, err, "pbm.configure "+run.op.ID+": failed to read the refresh step: "+
		"json: cannot unmarshal number into Go struct field pbmStepRef.reason of type string")
}

func TestPbmConfigureReadErrors(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmConfigureKind)

	run.op.CreatedAt = time.Now().Add(-time.Hour)
	memberID := pbmParamsOf(run.op).Members[0].MemberID
	reader := &fakeFactReader{errs: map[string]error{memberID: errors.New("extensions unavailable")}}
	_, _, err := pbmCheckUnread(t.Context(), reader, run.op, time.Now())
	require.EqualError(t, err, "failed to read the check of member "+memberID+": extensions unavailable")

	plan := pbmConfigureSteps(run.op)[2]
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: uuid.New().String(),
		Status: models.OmStepSucceeded, Epoch: 3, Result: []byte(`{"unread":1}`),
	}))
	_, err = pbmAppliedUnread(db.Querier, pbmMemberReads{}, run.op.ID)
	require.EqualError(t, err, "failed to read the refresh of configure "+run.op.ID+": "+
		"json: cannot unmarshal number into Go struct field pbmStepRef.unread of type []string")
}

func TestPbmConfigureFailsOnBrokenRecords(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newConfigureFixture(t, db, defaultPBMVersion)

	t.Run("a proposal that does not encode", func(t *testing.T) {
		_, err := insertPbmConfigure(nil, f.svc.settingsRegistry, pbmParams{}, &backupStorageProposal{Storage: json.RawMessage("{")}, nil, pbmConfigureReads{})
		assertStatus(t, err, codes.Internal, "failed to seal the backup-agent plan: json: error calling MarshalJSON for type *jsontext.Value: "+
			"unexpected end of JSON input")
	})

	t.Run("an operation row the database refuses", func(t *testing.T) {
		refuseOperationWrites(t, db, "INSERT")
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.Internal, "failed to record the backup-agent operation: pq: refused by the test (P0001)")
	})

	t.Run("a sealed plan the database refuses", func(t *testing.T) {
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
			map[string]string{backupStorageKey: storageJSON(t, hostStorageProto)})
		refuseOperationWrites(t, db, "UPDATE OF params")
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.Internal, "failed to seal the backup-agent plan: pq: refused by the test (P0001)")
	})

	t.Run("an install whose release does not decode", func(t *testing.T) {
		_, err := db.Exec("UPDATE om_operations SET params = '{\"pbm_version\": 1}' WHERE cluster_id = $1 AND kind = $2",
			f.clusterID, pbmInstallKind)
		require.NoError(t, err)
		_, err = pbmTargetVersion(db.Querier, f.clusterID, pbmNotInstalledError(f.clusterID))
		assertStatus(t, err, codes.Internal,
			"failed to read the backup agent's release: json: cannot unmarshal number into Go struct field pbmParams.pbm_version of type string")
	})
}

// closedOmDB returns a database whose connection is closed, so every query fails.
func closedOmDB(t *testing.T) *reform.DB {
	t.Helper()
	sqlDB, err := sql.Open("postgres", "host=127.0.0.1")
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	return reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
}

// refuseOperationWrites makes the database refuse a configure's operation row on the event until the test ends.
func refuseOperationWrites(t *testing.T, db *reform.DB, event string) {
	t.Helper()
	_, err := db.Exec("CREATE OR REPLACE FUNCTION om_test_refuse() RETURNS trigger LANGUAGE plpgsql AS " +
		"$$ BEGIN IF NEW.kind = 'pbm.configure' THEN RAISE EXCEPTION 'refused by the test'; END IF; RETURN NEW; END $$")
	require.NoError(t, err)
	_, err = db.Exec("CREATE TRIGGER om_test_refuse BEFORE " + event + " ON om_operations FOR EACH ROW EXECUTE FUNCTION om_test_refuse()")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := db.Exec("DROP TRIGGER om_test_refuse ON om_operations")
		assert.NoError(t, err)
	})
}

func TestPbmConfigureAgentsRule(t *testing.T) {
	params := pbmParams{PbmVersion: "2.17.0", Members: []pbmMember{
		{MemberID: "m1", HostStep: true}, {MemberID: "m2", HostStep: false},
	}}
	rule := pbmAgentsRule(params)
	facts := func(installed bool, unit, version string) map[string]map[string]any {
		return map[string]map[string]any{"m1": {
			factPbmHostInstalled: installed, factPbmHostUnitActive: unit, factPbmHostPackageVersion: version,
		}}
	}

	for name, tc := range map[string]struct {
		facts  map[string]map[string]any
		reason string
	}{
		"a running agent at the release": {facts(true, "active", "2.17.0-1.jammy"), ""},
		"an rpm version":                 {facts(true, "active", "2.17.0"), ""},
		"no agent":                       {facts(false, "", ""), pbmReasonAgentMissing},
		"a stopped agent":                {facts(true, "inactive", "2.17.0-1.jammy"), pbmReasonAgentMissing},
		"another release":                {facts(true, "active", "2.16.0-1.jammy"), pbmReasonVersionMismatch},
		"an unreadable version":          {facts(true, "active", ""), pbmReasonVersionMismatch},
	} {
		t.Run(name, func(t *testing.T) {
			result := rule(CheckContext{SubjectFacts: tc.facts})
			assert.Equal(t, tc.reason != "", result.Blocked)
			assert.Equal(t, tc.reason, result.Reason)
			if tc.reason != "" {
				assert.Equal(t, "m1", result.Path, "a member without a host step is never checked")
			}
		})
	}
}

func TestPbmFailureOfReason(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmConfigureKind)
	apply := run.runPlan(-1, pbmConfigApplyStep)
	key := run.step(t, db, apply, pbmStepRef{Reason: pbmReasonPbmBusy, MemberIndex: 1})
	_, err := db.Exec("UPDATE om_operation_steps SET status = 'failed', finished_at = now() WHERE idempotency_key = $1", key)
	require.NoError(t, err)
	reason := func(code, stepReason string) string {
		t.Helper()
		_, err := db.Exec("UPDATE om_operation_steps SET result = jsonb_build_object('reason', $1::text) WHERE idempotency_key = $2",
			stepReason, key)
		require.NoError(t, err)
		run.op.Status, run.op.ErrorCode = models.OmOperationFailed, &code
		return pbmFailureOf(db.Querier, run.executor.l, run.op).reason
	}

	assert.Equal(t, pbmReasonPbmBusy, reason(string(StepResultFailed), pbmReasonPbmBusy), "the step's reason, which has a text")
	assert.Equal(t, hostStepRefusalTargetUnavailable, reason(string(StepResultBlocked), hostStepRefusalTargetUnavailable))
	assert.Equal(t, string(StepResultFailed), reason(string(StepResultFailed), "Disk is full on /var"), "never a reason it has no text for")
	assert.Equal(t, pbmReasonKeyFileTooOpen, reason(pbmReasonKeyFileTooOpen, ""))
	assert.Equal(t, elevationReasonCannotElevate, reason(elevationReasonCannotElevate, ""))
	assert.Equal(t, reasonOperationTimedOut, reason(reasonOperationTimedOut, ""), "a timeout outside the refresh")
}

func TestPbmKeyFileRule(t *testing.T) {
	params := pbmParams{Members: []pbmMember{{MemberID: "m1", HostStep: false}, {MemberID: "m2", HostStep: true}}}
	rule := pbmKeyFileRule(params)
	for name, tc := range map[string]struct {
		facts   map[string]map[string]any
		blocked bool
	}{
		"a file open to others":        {map[string]map[string]any{"m2": {factPbmHostStorageKeyFile: pbmKeyFileTooOpen}}, true},
		"a root-only file":             {map[string]map[string]any{"m2": {factPbmHostStorageKeyFile: "ok"}}, false},
		"no file":                      {map[string]map[string]any{"m2": {factPbmHostStorageKeyFile: "absent"}}, false},
		"no state reported":            {map[string]map[string]any{"m2": {}}, false},
		"a state stat could not read":  {map[string]map[string]any{"m2": {factPbmHostStorageKeyFile: nil}}, false},
		"a member without a host step": {map[string]map[string]any{"m1": {factPbmHostStorageKeyFile: pbmKeyFileTooOpen}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			result := rule(CheckContext{SubjectFacts: tc.facts})
			assert.Equal(t, tc.blocked, result.Blocked)
			if tc.blocked {
				assert.Equal(t, pbmReasonKeyFileTooOpen, result.Reason)
				assert.Equal(t, "m2", result.Path)
			}
		})
	}

	t.Run("the configure's readiness check blocks on it", func(t *testing.T) {
		facts := map[string]map[string]any{"m2": {
			factPbmHostInstalled: true, factPbmHostUnitActive: pbmUnitActive, factPbmHostPackageVersion: defaultPBMVersion + "-1.jammy",
			factAgentElevation: elevationRoot, factPbmHostStorageKeyFile: pbmKeyFileTooOpen,
		}}
		params.PbmVersion = defaultPBMVersion
		checkSet := pbmConfigureCheckSet(params)
		result := runBlockingRules(checkSet, CheckContext{SubjectFacts: facts})
		assert.Equal(t, RuleResult{Blocked: true, Reason: pbmReasonKeyFileTooOpen, Path: "m2"}, result)
		assert.Contains(t, checkSet.Digested, factPbmHostStorageKeyFile, "a file opened after the review makes the confirm stale")
	})
}

func TestPbmStorageUnreachable(t *testing.T) {
	assert.Equal(t, "the backup agents on a:27017, b:27017 cannot reach the storage", pbmStorageUnreachable([]string{"a:27017", "b:27017"}))
	assert.Equal(t, "the backup agents on a:1, b:1, c:1, d:1, e:1 and 2 more cannot reach the storage",
		pbmStorageUnreachable([]string{"a:1", "b:1", "c:1", "d:1", "e:1", "f:1", "g:1"}))
	assert.Equal(t, "the backup agents cannot reach the storage", pbmStorageUnreachable(nil))
}

func TestPbmFailureConfigureTexts(t *testing.T) {
	t.Parallel()
	for code, text := range map[string]string{
		pbmReasonPbmBusy:            "PBM was running another operation on the cluster and refused the new configuration or the storage resync after it",
		pbmReasonConfigRefused:      "PBM refused the configuration",
		pbmReasonMaskedValue:        "the configuration held a masked value and was not applied",
		"resync_refused":            "PBM took the configuration but refused to read the storage again; resume to apply it again",
		"resync_unknown":            "PBM took the configuration, but whether it was asked to read the storage again is unknown; resume to apply it again",
		"no_mongosh":                "mongosh is not installed on the member",
		pbmReasonSettingsChanged:    "the backup settings changed after this was approved; abandon this operation, then configure PBM again",
		backupTypedKeysClosed:       "typed storage keys are not available yet",
		pbmReasonResyncNotFinished:  "PBM did not finish reading the storage within 10 minutes",
		pbmReasonConfigNotApplied:   "PBM's configuration on the cluster does not match what PMM applied",
		pbmReasonStateNotRefreshed:  "PBM was configured, but the backup state could not be refreshed",
		pbmReasonStorageUnreachable: "the backup agents on node-a:27018 cannot reach the storage",
		pbmReasonAgentsNotOk: "PBM was configured, but PBM last reported that pbm-agent is not ok on node-a:27018; check that mongod and pbm-agent run there or, " +
			"if a host is gone for good, remove that host from the replica set, then resume",
	} {
		t.Run(code, func(t *testing.T) {
			ref := pbmStepRef{Reason: code, Nodes: []string{"node-a:27018"}, NotInitialized: true}
			assert.Equal(t, text, pbmReasonDetail(ref, pbmConfigureKind, pbmParams{PbmVersion: defaultPBMVersion}))
		})
	}

	t.Run("a storage PBM has not initialized", func(t *testing.T) {
		ref := pbmStepRef{Reason: pbmReasonStorageUnreachable, NotInitialized: true}
		storage := func(storageType string) pbmParams {
			return pbmParams{Configure: &pbmConfigureParams{Desired: models.AcceptedBackupConfig{
				Document: map[string]any{"storage": map[string]any{"type": storageType}},
			}}}
		}
		bucket := "PBM could not initialize the storage (the bucket may be missing or not writable); fix the storage, then resume"
		assert.Equal(t, bucket, pbmReasonDetail(ref, pbmConfigureKind, pbmParams{}))
		assert.Equal(t, bucket, pbmReasonDetail(ref, pbmConfigureKind, storage(storageTypeS3Compatible)))
		assert.Equal(t, "PBM could not initialize the storage (the directory may be missing or not writable); fix the storage, then resume",
			pbmReasonDetail(ref, pbmConfigureKind, storage(storageTypeFilesystem)), "filesystem storage has no bucket")
	})

	t.Run("a member without a running backup agent is named", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
		member := pbmParamsOf(op).Members[0]
		op.Status, op.ErrorCode = models.OmOperationFailed, new(pbmReasonAgentMissing)
		op.ErrorFields = encodeJSON(checkFailureFields{Path: member.MemberID})
		detail, _ := pbmFailure(db.Querier, f.svc.l, op)
		require.NotNil(t, detail)
		assert.Equal(t, "the member on "+member.Host+" has no running backup agent installed by PMM; start pbm-agent there, then try again", *detail)
	})

	t.Run("checking codes", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		for code, text := range map[string]string{
			pbmReasonAgentMissing:    "a member has no running backup agent installed by PMM",
			pbmReasonVersionMismatch: "a member runs another PBM release than the one PMM installed",
		} {
			op := insertPbmOp(t, db, f.pbmCluster, pbmConfigureKind, models.OmOperationFailed)
			op.ErrorCode = &code
			detail, host := pbmFailure(db.Querier, f.svc.l, op)
			require.NotNil(t, detail)
			assert.Equal(t, text, *detail)
			assert.Nil(t, host)
		}
	})

	t.Run("an install of a release PMM does not install", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := insertPbmOp(t, db, f.pbmCluster, pbmInstallKind, models.OmOperationFailed)
		op.Params, op.ErrorCode = []byte(`{"pbm_version": "2.17.0"}`), new(pbmReasonVersionTooOld)
		detail, _ := pbmFailure(db.Querier, f.svc.l, op)
		require.NotNil(t, detail)
		assert.Equal(t, "this install is for PBM 2.17.0, but the oldest release PMM installs is 2.18.0; "+
			"abandon it, then install PBM again", *detail)
	})

	t.Run("a storage key file check that failed names its member", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmConfigureKind)
		_, err := db.Exec("UPDATE om_operations SET status = 'checking' WHERE id = $1", run.op.ID)
		require.NoError(t, err)
		run.op.Status = models.OmOperationChecking
		_, err = failChecking(t.Context(), db, run.op, RuleResult{Reason: pbmReasonKeyFileTooOpen, Path: run.memberIDs[1]})
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, run.op.ID)
		require.NoError(t, err)
		require.Equal(t, models.OmOperationFailed, op.Status)
		detail, _ := pbmFailure(db.Querier, run.executor.l, op)
		require.NotNil(t, detail)
		assert.Equal(t, "on "+pbmTestHosts[1]+", /etc/pbm-agent must be a directory (not a link) owned by root that only root can "+
			"write, and the storage key file storage.env in it, if present, a regular file (not a link) owned by root with mode 0600",
			*detail)
	})

	t.Run("a check for the release names each member with another one, and its version", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, restoreCheckKind)
		_, err := db.Exec("UPDATE om_operations SET status = 'checking' WHERE id = $1", run.op.ID)
		require.NoError(t, err)
		run.op.Status = models.OmOperationChecking
		params := pbmParamsOf(run.op)
		for i := range params.Members {
			params.Members[i].HostStep = true
		}
		detailFor := func(versions ...string) string {
			facts := map[string]map[string]any{}
			for i, version := range versions {
				facts[params.Members[i].MemberID] = map[string]any{
					factPbmHostInstalled: true, factPbmHostUnitActive: pbmUnitActive, factPbmHostPackageVersion: version,
				}
			}
			block := pbmAgentsRule(params)(CheckContext{SubjectFacts: facts})
			_, err := db.Exec("UPDATE om_operations SET status = 'checking', version = $1 WHERE id = $2", run.op.Version, run.op.ID)
			require.NoError(t, err)
			_, err = failChecking(t.Context(), db, run.op, block)
			require.NoError(t, err)
			op, _, err := getOperation(db.Querier, run.op.ID)
			require.NoError(t, err)
			detail, _ := pbmFailure(db.Querier, run.executor.l, op)
			require.NotNil(t, detail)
			return *detail
		}
		want := params.PbmVersion
		assert.Equal(t, "every member must run PBM "+want+", the release PMM installed, but "+pbmTestHosts[1]+" runs 2.16.0-1.jammy; install PBM "+
			want+" there, then try again", detailFor(want+"-1.jammy", "2.16.0-1.jammy"))
		assert.Equal(t, "every member must run PBM "+want+", the release PMM installed, but "+pbmTestHosts[0]+" runs 2.16.0, "+pbmTestHosts[1]+
			" runs an unknown version; install PBM "+want+" there, then try again", detailFor("2.16.0", "<no version>"))
	})
}

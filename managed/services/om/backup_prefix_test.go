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
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const testBackupName = "2026-12-09T13:47:28Z"

// acceptedPrefix returns the storage path the cluster's accepted state holds fixed.
func acceptedPrefix(t *testing.T, db *reform.DB, clusterID string) *models.AcceptedBackupPrefix {
	t.Helper()
	state, err := currentAcceptedState(db.Querier, clusterID)
	require.NoError(t, err)
	require.NotNil(t, state)
	return state.Backup.Prefix
}

// fixPrefix fixes the path the cluster's applied configuration has, as a first backup does.
func (f configureFixture) fixPrefix(t *testing.T) models.AcceptedBackupPrefix {
	t.Helper()
	config := acceptedConfig(t, f.svc.db, f.clusterID)
	value, err := appliedBackupPrefix(f.svc.db.Querier, f.clusterID, config)
	require.NoError(t, err)
	prefix := models.AcceptedBackupPrefix{
		Value: value, FixedAt: time.Now().UTC().Truncate(time.Second), OperationID: config.OperationID, BackupName: testBackupName,
	}
	require.NoError(t, f.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return fixBackupPrefix(tx, f.clusterID, prefix)
	}))
	return prefix
}

// configureState returns the cluster's configure state and the prefix its settings render.
func (f configureFixture) configureState(t *testing.T) (string, string) {
	t.Helper()
	state, err := pbmConfigureState(t.Context(), f.svc.db.Querier, logrus.WithField("test", t.Name()), f.svc.settingsRegistry, nil,
		f.clusterID, pbmMemberReads{}, nil, storageKeyStore{})
	require.NoError(t, err)
	rendered, _, err := pbmRenderProposed(f.svc.db.Querier, f.svc.settingsRegistry,
		pbmParams{ClusterID: f.clusterID, PbmVersion: defaultPBMVersion}, nil, withoutScopeLock)
	require.NoError(t, err)
	prefix, _ := pbmLeaf(rendered.Document, "storage.s3.prefix").(string)
	return state.State, prefix
}

// namedPrefixFixture is a cluster whose applied storage path holds its own and its project's name.
func namedPrefixFixture(t *testing.T, db *reform.DB) configureFixture {
	t.Helper()
	f := newConfigureFixture(t, db, defaultPBMVersion)
	storage := cloneStorage(hostStorageProto)
	storage.PathTemplate = "{project_name}/{cluster_name}"
	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
		backupStorageKey: storageJSON(t, storage),
	})
	f.applied(t)
	return f
}

func (f configureFixture) renameAll(t *testing.T) {
	t.Helper()
	_, err := f.svc.db.Exec("UPDATE om_clusters SET name = 'renamed' WHERE id = $1", f.clusterID)
	require.NoError(t, err)
	_, err = f.svc.db.Exec("UPDATE om_projects SET name = 'Renamed project' WHERE id = (SELECT project_id FROM om_clusters WHERE id = $1)",
		f.clusterID)
	require.NoError(t, err)
}

func TestFixedBackupPrefixRender(t *testing.T) {
	t.Parallel()
	t.Run("before the first backup a rename changes the path", func(t *testing.T) {
		t.Parallel()
		f := namedPrefixFixture(t, parallelTestDB(t))
		_, before := f.configureState(t)
		_, err := f.svc.db.Exec("UPDATE om_clusters SET name = 'renamed' WHERE id = $1", f.clusterID)
		require.NoError(t, err)

		state, after := f.configureState(t)
		assert.Equal(t, pbmConfigurePendingApply, state)
		assert.NotEqual(t, before, after)
	})

	t.Run("after the first backup renames keep the path and the applied state", func(t *testing.T) {
		t.Parallel()
		f := namedPrefixFixture(t, parallelTestDB(t))
		fixed := f.fixPrefix(t)
		f.renameAll(t)

		state, prefix := f.configureState(t)
		assert.Equal(t, pbmConfigureApplied, state)
		assert.Equal(t, fixed.Value, prefix)
	})

	t.Run("after the first backup a template change keeps the path and the applied state", func(t *testing.T) {
		t.Parallel()
		f := namedPrefixFixture(t, parallelTestDB(t))
		fixed := f.fixPrefix(t)
		storage := cloneStorage(hostStorageProto)
		storage.PathTemplate = "elsewhere/{cluster_id}"
		applyBackupSettings(t, f.svc.db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{
			backupStorageKey: storageJSON(t, storage),
		})

		state, prefix := f.configureState(t)
		assert.Equal(t, pbmConfigureApplied, state)
		assert.Equal(t, fixed.Value, prefix)
	})

	t.Run("another bucket keeps the path, and the plan says so", func(t *testing.T) {
		t.Parallel()
		f := namedPrefixFixture(t, parallelTestDB(t))
		f.fixPrefix(t)
		f.renameAll(t)
		storage := cloneStorage(hostStorageProto)
		storage.S3.Bucket = "moved"
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: storage})

		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		require.Len(t, plan.Changes, 1)
		assert.Equal(t, "storage.s3.bucket", plan.Changes[0].Path)
		assert.Equal(t, []string{pbmImpactCheck, pbmImpactLocation, pbmImpactPrefix}, plan.Impact)
	})
}

func TestFixBackupPrefix(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := namedPrefixFixture(t, db)
	fixed := f.fixPrefix(t)
	assert.Equal(t, &fixed, acceptedPrefix(t, db, f.clusterID))
	owner, version := backupOwner(t, db, f.clusterID)
	assert.Equal(t, backupOwnerOperations, owner)

	t.Run("a later backup changes nothing", func(t *testing.T) {
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return fixBackupPrefix(tx, f.clusterID, models.AcceptedBackupPrefix{Value: "other", OperationID: fixed.OperationID})
		}))
		assert.Equal(t, &fixed, acceptedPrefix(t, db, f.clusterID))
		_, after := backupOwner(t, db, f.clusterID)
		assert.Equal(t, version, after)
	})

	t.Run("it outlives the uninstall and the next install", func(t *testing.T) {
		for _, owner := range []string{"", backupOwnerOperations, backupOwnerExternal} {
			require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return setBackupOwner(tx, f.clusterID, owner, fixed.OperationID)
			}))
			assert.Equal(t, &fixed, acceptedPrefix(t, db, f.clusterID), "owner '%s'", owner)
		}
		assert.Nil(t, acceptedConfig(t, db, f.clusterID))
	})

	t.Run("a cluster with no accepted state is an error", func(t *testing.T) {
		other := newManagedCluster(t, db, models.OmClusterImported)
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return fixBackupPrefix(tx, other.clusterID, fixed)
		})
		require.EqualError(t, err, "cluster "+other.clusterID+" has no accepted state to fix its storage path in")
	})
}

func TestAppliedBackupPrefix(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	params := pbmParamsOf(run.op)
	config := params.Configure.Desired
	config.OperationID = run.op.ID
	unknown := "the configuration PMM applied to cluster " + run.clusterID + " names no storage path"

	prefix, err := appliedBackupPrefix(db.Querier, run.clusterID, &config)
	require.NoError(t, err)
	vars, err := pbmPathVarsOf(db.Querier, run.clusterID)
	require.NoError(t, err)
	assert.Equal(t, vars.ProjectID+"/"+run.clusterID, prefix, "a filesystem's document joins the directory and the path")

	t.Run("a root directory", func(t *testing.T) {
		seal(t, db, run.op.ID, func(p *pbmParams) { p.Configure.StorageDirectory = "/" })
		prefix, err := appliedBackupPrefix(db.Querier, run.clusterID, &config)
		require.NoError(t, err)
		assert.Equal(t, "mnt/pbm/"+vars.ProjectID+"/"+run.clusterID, prefix)
	})

	t.Run("a directory the document is not under", func(t *testing.T) {
		seal(t, db, run.op.ID, func(p *pbmParams) { p.Configure.StorageDirectory = "/mnt/pb" })
		_, err := appliedBackupPrefix(db.Querier, run.clusterID, &config)
		require.EqualError(t, err, unknown)
	})

	t.Run("no sealed directory", func(t *testing.T) {
		seal(t, db, run.op.ID, func(p *pbmParams) { p.Configure.StorageDirectory = "" })
		_, err := appliedBackupPrefix(db.Querier, run.clusterID, &config)
		require.EqualError(t, err, unknown)
	})

	t.Run("no such configure", func(t *testing.T) {
		config.OperationID = uuid.NewString()
		_, err := appliedBackupPrefix(db.Querier, run.clusterID, &config)
		require.EqualError(t, err, "failed to read configure "+config.OperationID+": not found")
	})

	t.Run("nothing applied", func(t *testing.T) {
		_, err := appliedBackupPrefix(db.Querier, run.clusterID, nil)
		require.EqualError(t, err, unknown)
		_, err = appliedBackupPrefix(db.Querier, run.clusterID, &models.AcceptedBackupConfig{})
		require.EqualError(t, err, unknown)
	})
}

// seal changes the params an operation is stored with.
func seal(t *testing.T, db *reform.DB, operationID string, change func(*pbmParams)) {
	t.Helper()
	op, _, err := getOperation(db.Querier, operationID)
	require.NoError(t, err)
	params := pbmParamsOf(op)
	change(&params)
	_, err = db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", encodeJSON(params), operationID)
	require.NoError(t, err)
}

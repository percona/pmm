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
	"errors"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

// errConnectionReset is the error a mocked statement fails with.
var errConnectionReset = errors.New("connection reset")

// mockDB returns a database whose statements a test expects one by one.
func mockDB(t *testing.T) (*reform.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = sqlDB.Close()
	})
	return reform.NewDB(sqlDB, postgresql.Dialect, nil), mock
}

// mockTx begins a transaction on a mocked database.
func mockTx(t *testing.T) (*reform.TX, sqlmock.Sqlmock) {
	t.Helper()
	db, mock := mockDB(t)
	mock.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	return tx, mock
}

// failNext makes the next statement that contains fragment fail with errConnectionReset.
func failNext(mock sqlmock.Sqlmock, fragment string) {
	mock.ExpectExec(regexp.QuoteMeta(fragment)).WillReturnError(errConnectionReset)
}

// failNextQuery makes the next query that contains fragment fail with errConnectionReset.
func failNextQuery(mock sqlmock.Sqlmock, fragment string) {
	mock.ExpectQuery(regexp.QuoteMeta(fragment)).WillReturnError(errConnectionReset)
}

// appendAcceptedState writes a valid accepted state for the cluster's members with the given backup owner.
func appendAcceptedState(t *testing.T, db *reform.DB, fixture pbmCluster, owner string) {
	t.Helper()
	members := make(map[string]models.AcceptedMember, len(fixture.memberIDs))
	for i, memberID := range fixture.memberIDs {
		rsMemberID := int32(i)
		members[memberID] = models.AcceptedMember{
			Process: "mongod", Host: "node", BinaryVersion: "8.0.4", RSMemberID: &rsMemberID, ConfigSHA256: "abc",
			Control: models.AcceptedControl{Method: "systemd"}, Install: models.AcceptedInstall{Method: "packages"},
		}
	}
	document, err := models.MarshalAcceptedState(&models.AcceptedState{
		FCV: "8.0", Auth: models.AcceptedAuth{Mechanisms: []string{"SCRAM-SHA-256"}},
		ReplicaSets: map[string]models.AcceptedReplicaSet{"rs0": {}}, Members: members,
		Backup: models.AcceptedBackup{Owner: owner},
	})
	require.NoError(t, err)
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, appendErr := models.AppendClusterState(tx, fixture.clusterID, models.AcceptedStateSchemaVersion, document, fixture.creatorID(t, db))
		return appendErr
	}))
}

// backupOwner returns the cluster's current accepted-state backup owner and state version.
func backupOwner(t *testing.T, db *reform.DB, clusterID string) (string, int32) {
	t.Helper()
	var version int32
	var document []byte
	require.NoError(t, db.QueryRow(
		"SELECT s.version, s.document FROM om_clusters c JOIN om_cluster_states s ON s.cluster_id = c.id AND s.version = c.state_version WHERE c.id = $1",
		clusterID).Scan(&version, &document))
	state, err := models.UnmarshalAcceptedState(document)
	require.NoError(t, err)
	return state.Backup.Owner, version
}

func runHook(t *testing.T, db *reform.DB, hook OperationHook, op *models.OmOperation) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return hook(tx, op)
	}))
}

func TestPbmInstallOnSucceeded(t *testing.T) {
	t.Parallel()
	t.Run("records PMM as the backup owner in a new accepted-state version", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		appendAcceptedState(t, db, run.pbmCluster, "")

		runHook(t, db, pbmInstallOnSucceeded, run.op)
		owner, version := backupOwner(t, db, run.clusterID)
		assert.Equal(t, "operations", owner)
		assert.Equal(t, int32(2), version)

		runHook(t, db, pbmInstallOnSucceeded, run.op)
		_, version = backupOwner(t, db, run.clusterID)
		assert.Equal(t, int32(2), version, "an unchanged owner appends no version")
	})

	t.Run("leaves a cluster with no accepted state for its first write", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)

		runHook(t, db, pbmInstallOnSucceeded, run.op)
		var states int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_cluster_states WHERE cluster_id = $1", run.clusterID).Scan(&states))
		assert.Zero(t, states)
	})

	t.Run("leaves the owner of a cluster that is no longer managed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		appendAcceptedState(t, db, run.pbmCluster, "")
		_, err := db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, run.clusterID)
		require.NoError(t, err)

		runHook(t, db, pbmInstallOnSucceeded, run.op)
		owner, version := backupOwner(t, db, run.clusterID)
		assert.Empty(t, owner)
		assert.Equal(t, int32(1), version)
	})
}

func TestPbmUninstallOnEnterRunning(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	_, err := db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 hour' WHERE id = $1", run.op.ID)
	require.NoError(t, err)

	runHook(t, db, pbmUninstallOnEnterRunning, run.op)
	var deadline time.Time
	require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", run.op.ID).Scan(&deadline))
	assert.WithinDuration(t, time.Now().Add(pbmDeadline), deadline, time.Minute, "a late confirm gets the whole deadline")
}

func TestPbmHookReadErrors(t *testing.T) {
	t.Parallel()
	op := &models.OmOperation{ID: "op-1", Params: []byte(`{"cluster_id": "c-1"}`)}

	t.Run("an install that cannot read the cluster's status", func(t *testing.T) {
		tx, mock := mockTx(t)
		failNextQuery(mock, "SELECT status FROM om_clusters")

		err := pbmInstallOnSucceeded(tx, op)
		require.Error(t, err)
		assert.Equal(t, "failed to read the cluster's status: connection reset", err.Error())
	})

	t.Run("an owner write that cannot lock the cluster", func(t *testing.T) {
		tx, mock := mockTx(t)
		failNext(mock, "SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE")

		err := setBackupOwner(tx, "c-1", backupOwnerOperations, "op-1")
		require.Error(t, err)
		assert.Equal(t, "failed to lock the cluster: connection reset", err.Error())
	})

	t.Run("an uninstall that cannot restart its deadline", func(t *testing.T) {
		tx, mock := mockTx(t)
		failNext(mock, "UPDATE om_operations SET deadline_at")

		err := pbmUninstallOnEnterRunning(tx, op)
		require.Error(t, err)
		assert.Equal(t, "failed to restart the deadline of operation op-1: connection reset", err.Error())
	})
}

func TestPbmInstallOnTerminal(t *testing.T) {
	t.Parallel()
	t.Run("deletes the secret when the user was never planned", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)

		runHook(t, db, pbmInstallOnTerminal, run.op)
		_, err := models.FindOmSecretByID(db.Querier, pbmParamsOf(run.op).PbmSecretID)
		assert.ErrorIs(t, err, models.ErrNotFound)
	})

	t.Run("keeps the secret a user may already hold", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, run.op, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmUserItems(pbmParamsOf(run.op)))
		}))

		runHook(t, db, pbmInstallOnTerminal, run.op)
		_, err := models.FindOmSecretByID(db.Querier, pbmParamsOf(run.op).PbmSecretID)
		assert.NoError(t, err)
	})
}

func TestPbmUninstallOnSucceeded(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	params := pbmParamsOf(run.op)
	params.Members[1].HostStep = false
	encoded, err := json.Marshal(params)
	require.NoError(t, err)
	run.op.Params = encoded
	appendAcceptedState(t, db, run.pbmCluster, "operations")
	insertPbmItem(t, db, run.pbmCluster, "user", pbmUserKey, "", models.OmOwnedPresent)
	insertPbmItem(t, db, run.pbmCluster, "package", pbmPackageName, run.memberIDs[0], models.OmOwnedPlanned)
	insertPbmItem(t, db, run.pbmCluster, "package", pbmPackageName, run.memberIDs[1], models.OmOwnedPresent)

	runHook(t, db, pbmUninstallOnSucceeded, run.op)
	assert.Equal(t, map[string]models.OmOwnedItemState{
		"rs/user/admin.om_pbm":                               models.OmOwnedRemoved,
		run.memberIDs[0] + "/package/percona-backup-mongodb": models.OmOwnedRemoved,
		run.memberIDs[1] + "/package/percona-backup-mongodb": models.OmOwnedPresent,
	}, itemStates(t, db, run.clusterID), "a member the plan did not step on keeps its items")
	var secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = $1", pbmSecretPurpose).Scan(&secrets))
	assert.Zero(t, secrets)
	owner, _ := backupOwner(t, db, run.clusterID)
	assert.Empty(t, owner)
}

func TestReleaseHandsOverTheBackupAgent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmInstallKind)
	appendAcceptedState(t, db, run.pbmCluster, "operations")
	_, err := db.Exec("UPDATE om_operations SET status = 'succeeded' WHERE id = $1", run.op.ID)
	require.NoError(t, err)
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		params := pbmParamsOf(run.op)
		err := recordPbmItems(tx, run.op, params, models.OmOwnedPresent, pbmUserItems(params))
		if err != nil {
			return err
		}
		return recordPbmItems(tx, run.op, params, models.OmOwnedPresent, pbmMemberItems(run.memberIDs[0]))
	}))
	release := insertReleaseOp(t, db, models.OmClusterInstalled, run.clusterID)

	runReleaseOnSucceeded(t, db, release)
	owner, _ := backupOwner(t, db, run.clusterID)
	assert.Equal(t, "external", owner)
	for key, state := range itemStates(t, db, run.clusterID) {
		assert.Equal(t, models.OmOwnedPresent, state, "%s stays, so the customer's backup agents keep working", key)
	}
	var secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = $1", pbmSecretPurpose).Scan(&secrets))
	assert.Zero(t, secrets, "release deletes the agent user's secret with the cluster's own secrets")
}

func TestPbmSummaryShowsPMMsInstall(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmInstallKind)
	reader := &fakeFactReader{facts: map[string]map[string]any{}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, run.clusterID, time.Now())
	require.NoError(t, err)
	assert.False(t, summary.InstalledByOperations)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		result := pbmHostStepResult{Form: "group_file", Path: "/etc/pbm/pbm_connection.yaml"}
		return recordPbmConnectionFile(tx, run.op, pbmParamsOf(run.op), run.memberIDs[1], result)
	}))
	summary, _, err = buildPbmSummary(t.Context(), reader, db.Querier, run.clusterID, time.Now())
	require.NoError(t, err)
	assert.True(t, summary.InstalledByOperations)
	assert.Empty(t, summary.BackupOwner, "items alone do not make PMM the owner")

	appendAcceptedState(t, db, run.pbmCluster, backupOwnerOperations)
	summary, _, err = buildPbmSummary(t.Context(), reader, db.Querier, run.clusterID, time.Now())
	require.NoError(t, err)
	assert.Equal(t, backupOwnerOperations, summary.BackupOwner)
	require.Len(t, summary.Members, 2)
	for _, member := range summary.Members {
		if member.MemberId == run.memberIDs[1] {
			require.NotNil(t, member.ConnectionForm)
			assert.Equal(t, "group_file", *member.ConnectionForm)
		} else {
			assert.Nil(t, member.ConnectionForm)
		}
	}
}

func TestRecordPbmConnectionFileIgnoresAnUnknownForm(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmInstallKind)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		result := pbmHostStepResult{Form: "plain", Path: "/etc/pbm/pbm_connection.yaml"}
		return recordPbmConnectionFile(tx, run.op, pbmParamsOf(run.op), run.memberIDs[0], result)
	}))
	assert.Empty(t, itemStates(t, db, run.clusterID))
}

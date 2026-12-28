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
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func failedOp(t *testing.T, q *reform.Querier, clusterID string, kindVersion int32) *models.OmOperation {
	t.Helper()
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "test", KindVersion: kindVersion, ClusterID: &clusterID,
		Status: models.OmOperationFailed, Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}
	require.NoError(t, q.Insert(op))
	return op
}

func operationFailedResolved(t *testing.T, db *reform.DB, clusterID string) bool {
	t.Helper()
	var resolved bool
	require.NoError(t, db.QueryRow(
		"SELECT resolved_at IS NOT NULL FROM om_attention WHERE cluster_id = $1 AND reason = 'operation_failed' AND subject_id = $1",
		clusterID).Scan(&resolved))
	return resolved
}

func TestAbandonClearsAttentionAndReleasesLocks(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := failedOp(t, db.Querier, clusterID, 1)
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: clusterID, Mode: models.OmLockExclusive}}))
	raiseAttention(t, db.Querier, clusterID, AttentionOperationFailed, "")

	abandoned, err := abandonOperation(t.Context(), db, op, 1, OperationKind{})
	require.NoError(t, err)
	assert.True(t, abandoned)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationAbandoned), status)
	assert.Equal(t, 0, heldLocks(t, db, op.ID))
	assert.True(t, operationFailedResolved(t, db, clusterID))

	var finished *time.Time
	require.NoError(t, db.QueryRow("SELECT finished_at FROM om_operations WHERE id = $1", op.ID).Scan(&finished))
	assert.NotNil(t, finished, "abandon stamps finished_at through the shared terminal cleanup")
}

func TestResumeReturnsToRunningAndClearsAttention(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := failedOp(t, db.Querier, clusterID, 1)
	_, err := db.Exec("UPDATE om_operations SET error_code = 'blocked' WHERE id = $1", op.ID)
	require.NoError(t, err)
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: clusterID, Mode: models.OmLockExclusive}}))
	raiseAttention(t, db.Querier, clusterID, AttentionOperationFailed, "")

	resumed, err := resumeOperation(t.Context(), db, op, 1, OperationKind{Deadline: time.Hour})
	require.NoError(t, err)
	assert.True(t, resumed)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationRunning), status)
	assert.True(t, operationFailedResolved(t, db, clusterID))

	var requestedAt *time.Time
	require.NoError(t, db.QueryRow("SELECT rescan_requested_at FROM om_operations WHERE id = $1", op.ID).Scan(&requestedAt))
	assert.Nil(t, requestedAt, "a resume that keeps its locks runs in place and requests no checking scan")

	var errorCode *string
	require.NoError(t, db.QueryRow("SELECT error_code FROM om_operations WHERE id = $1", op.ID).Scan(&errorCode))
	assert.Nil(t, errorCode, "a resume in place clears the stale failure reason so a later success does not keep it")
}

func TestResumeRestampsDeadlineAfterTimeout(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := failedOp(t, db.Querier, clusterID, 1)
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: clusterID, Mode: models.OmLockExclusive}}))
	past := time.Now().Add(-time.Hour)
	_, err := db.Exec("UPDATE om_operations SET deadline_at = $1 WHERE id = $2", past, op.ID)
	require.NoError(t, err)

	resumed, err := resumeOperation(t.Context(), db, op, 1, OperationKind{Deadline: time.Hour})
	require.NoError(t, err)
	require.True(t, resumed)

	var deadline *time.Time
	require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", op.ID).Scan(&deadline))
	require.NotNil(t, deadline)
	assert.True(t, deadline.After(time.Now()),
		"resume re-stamps the deadline into the future so the sweep does not immediately re-fail it")
}

func TestResumePreflightFailureReturnsToChecking(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := failedOp(t, db.Querier, clusterID, 1)
	_, err := db.Exec("UPDATE om_operations SET error_code = 'agent_cannot_elevate' WHERE id = $1", op.ID)
	require.NoError(t, err)

	resumed, err := resumeOperation(t.Context(), db, op, 1, OperationKind{Deadline: time.Hour})
	require.NoError(t, err)
	assert.True(t, resumed)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status,
		"a failure that held no locks resumes to checking to re-acquire them through the gate")

	var requestedAt *time.Time
	require.NoError(t, db.QueryRow("SELECT rescan_requested_at FROM om_operations WHERE id = $1", op.ID).Scan(&requestedAt))
	assert.NotNil(t, requestedAt, "a resume back to checking requests a fresh scan before judging")

	var errorCode *string
	require.NoError(t, db.QueryRow("SELECT error_code FROM om_operations WHERE id = $1", op.ID).Scan(&errorCode))
	assert.Nil(t, errorCode, "a resume back to checking clears the stale failure reason")
}

func TestResumeWithoutClusterReturnsToChecking(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "test", KindVersion: 1,
		Status: models.OmOperationFailed, Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}
	require.NoError(t, db.Insert(op))

	resumed, err := resumeOperation(t.Context(), db, op, 1, OperationKind{Deadline: time.Hour})
	require.NoError(t, err)
	assert.True(t, resumed)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status,
		"an import that failed in checking carries no cluster, so resume clears no attention and must not panic")
}

func TestResumeKeepsAttentionWhileAnotherFailedOpRemains(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opA := failedOp(t, db.Querier, clusterID, 1)
	failedOp(t, db.Querier, clusterID, 1)
	raiseAttention(t, db.Querier, clusterID, AttentionOperationFailed, "")

	resumed, err := resumeOperation(t.Context(), db, opA, 1, OperationKind{Deadline: time.Hour})
	require.NoError(t, err)
	assert.True(t, resumed)
	assert.False(t, operationFailedResolved(t, db, clusterID),
		"the attention stays raised while another failed operation remains on the cluster")
}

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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// setDeadline stamps an operation's deadline, so a test can age an operation past it.
func setDeadline(t *testing.T, db *reform.DB, operationID string, deadline time.Time) {
	t.Helper()
	_, err := db.Exec("UPDATE om_operations SET deadline_at = $1 WHERE id = $2", deadline, operationID)
	require.NoError(t, err)
}

// errorCode reads an operation's error code, empty when it carries none.
func errorCode(t *testing.T, db *reform.DB, operationID string) string {
	t.Helper()
	var code *string
	require.NoError(t, db.QueryRow("SELECT error_code FROM om_operations WHERE id = $1", operationID).Scan(&code))
	if code == nil {
		return ""
	}
	return *code
}

func TestRunnerFailsExpiredCheckingOperation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	setDeadline(t, db, op.ID, time.Now().Add(-time.Minute))

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{set: passingCheckSet(), facts: readyFacts()},
		fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationFailed), status,
		"a checking operation past its deadline is failed instead of being driven on")
	assert.Equal(t, reasonOperationTimedOut, errorCode(t, db, op.ID))
}

func TestRunnerFailsExpiredRunningOperation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)
	setDeadline(t, db, op.ID, time.Now().Add(-time.Minute))

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationFailed), status,
		"a running operation past its deadline is failed instead of running forever")
	assert.Equal(t, reasonOperationTimedOut, errorCode(t, db, op.ID))
	assert.Equal(t, 1, heldLocks(t, db, op.ID),
		"a timed-out running operation keeps its locks so the cluster needs operator attention before reuse")
}

func TestRunnerKeepsCheckingOperationBeforeDeadline(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	setDeadline(t, db, op.ID, time.Now().Add(time.Hour))

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{set: passingCheckSet()},
		fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status,
		"an operation within its deadline is left for the normal drivers")
}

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
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeExecutor struct {
	result StepResultKind
}

func (f *fakeExecutor) Run(context.Context, StepPlan, string) (StepResultKind, []byte, error) {
	return f.result, []byte(`{"kind":"` + string(f.result) + `"}`), nil
}

// sequenceExecutor returns one result per Run call, so a test can drive a step from an inconclusive
// result to a terminal one across ticks; the last result repeats once the sequence is spent.
type sequenceExecutor struct {
	results []StepResultKind
	calls   int
}

func (e *sequenceExecutor) Run(context.Context, StepPlan, string) (StepResultKind, []byte, error) {
	result := e.results[min(e.calls, len(e.results)-1)]
	e.calls++
	return result, []byte(`{}`), nil
}

// refStep pairs one Run outcome with the reference bytes it records.
type refStep struct {
	kind StepResultKind
	body string
}

// refSequenceExecutor returns one (result, reference) pair per Run call, so a test can drive a step that
// advances to a new reference while already unknown; the last pair repeats once the sequence is spent.
type refSequenceExecutor struct {
	steps []refStep
	calls int
}

func (e *refSequenceExecutor) Run(context.Context, StepPlan, string) (StepResultKind, []byte, error) {
	step := e.steps[min(e.calls, len(e.steps)-1)]
	e.calls++
	return step.kind, []byte(step.body), nil
}

func storedStepResult(t *testing.T, db *reform.DB, operationID string) string {
	t.Helper()
	var result string
	require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE operation_id = $1", operationID).Scan(&result))
	return result
}

func runningKind(onSucceeded *bool) OperationKind {
	return OperationKind{
		Kind: "test",
		LockSet: func(op *models.OmOperation) []LockResource {
			return []LockResource{{Kind: "cluster", ID: *op.ClusterID, Mode: models.OmLockExclusive}}
		},
		Steps: func(op *models.OmOperation) []StepPlan {
			return []StepPlan{{Phase: "run", Step: "do", TargetKind: models.OmStepTargetRun, TargetID: op.ID}}
		},
		OnSucceeded: func(_ *reform.TX, _ *models.OmOperation) error {
			*onSucceeded = true
			return nil
		},
	}
}

// terminalKind is runningKind with an onTerminal hook that records it ran, for the rolled-back path.
func terminalKind(onTerminal *bool) OperationKind {
	kind := runningKind(new(bool))
	kind.OnTerminal = func(_ *reform.TX, _ *models.OmOperation) error {
		*onTerminal = true
		return nil
	}
	return kind
}

func runningOp(t *testing.T, db *reform.DB, clusterID string) (string, int64) {
	t.Helper()
	op := opWithStatus(t, db.Querier, clusterID, models.OmOperationRunning)
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: clusterID, Mode: models.OmLockExclusive}}))
	return op.ID, acquireLease(t, db.Querier, "driver")
}

func TestDriveRunningReprobesAnInconclusiveStepToSuccess(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)
	executor := &sequenceExecutor{results: []StepResultKind{StepResultUnknown, StepResultOk}}

	outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome, "an inconclusive dispatch leaves the step pending")

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome, "the re-probe resolves the unknown step")

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationSucceeded, outcome)
	assert.Equal(t, 2, executor.calls, "the step dispatched once and was re-probed once")
	assert.Equal(t, 1, stepCount(t, db, opID), "the re-probe reused the step rather than opening a second")
}

func TestDriveRunningPersistsAnAdvancedReferenceWhileUnknown(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)
	executor := &refSequenceExecutor{steps: []refStep{
		{StepResultTimedOut, `{"ref":"member-0"}`},
		{StepResultTimedOut, `{"ref":"member-1"}`},
		{StepResultOk, `{"ref":"member-1"}`},
	}}

	outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)
	assert.JSONEq(t, `{"ref":"member-0"}`, storedStepResult(t, db, opID), "the first dispatch's reference is recorded")

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)
	assert.JSONEq(t, `{"ref":"member-1"}`, storedStepResult(t, db, opID),
		"a re-probe that advanced while unknown persists the new reference, or the next probe re-reads a stale one forever")

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome, "the re-probe of the advanced reference resolves the step")

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationSucceeded, outcome)
	assert.Equal(t, 1, stepCount(t, db, opID), "the re-probes reused the one step")
}

func TestDriveRunningKeepsTheResolvingProbesResult(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)
	executor := &refSequenceExecutor{steps: []refStep{
		{StepResultTimedOut, `{"ref":"member-0"}`},
		{StepResultOk, `{"ref":"member-1"}`},
	}}

	outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)
	assert.JSONEq(t, `{"ref":"member-1"}`, storedStepResult(t, db, opID), "a later step reads where the resolving probe landed")
}

func TestDriveRunningReprobesAnInconclusiveStepToFailure(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)
	executor := &sequenceExecutor{results: []StepResultKind{StepResultUnknown, StepResultFailed}}

	outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationFailed), status)
}

func TestDriveRunningDispatchesAndSucceeds(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)

	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)

	outcome, err = driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationSucceeded, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationSucceeded), status)
	assert.True(t, ran, "onSucceeded ran")
	assert.Equal(t, 0, heldLocks(t, db, opID))
}

func multiTargetKind(targets ...string) OperationKind {
	return OperationKind{
		Kind: "test",
		LockSet: func(op *models.OmOperation) []LockResource {
			return []LockResource{{Kind: "cluster", ID: *op.ClusterID, Mode: models.OmLockExclusive}}
		},
		Steps: func(*models.OmOperation) []StepPlan {
			plans := make([]StepPlan, 0, len(targets))
			for _, target := range targets {
				plans = append(plans, StepPlan{Phase: "teardown", Step: "stop", TargetKind: models.OmStepTargetNode, TargetID: target})
			}
			return plans
		},
	}
}

func TestDriveRunningDispatchesEachTargetDistinctly(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	kind := multiTargetKind(uuid.NewString(), uuid.NewString(), uuid.NewString())

	for range 3 {
		outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
		require.NoError(t, err)
		assert.Equal(t, RunStepSucceeded, outcome)
	}
	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationSucceeded, outcome)

	var targets int
	require.NoError(t, db.QueryRow(
		"SELECT count(DISTINCT target_id) FROM om_operation_steps WHERE operation_id = $1 AND status = 'succeeded'", opID).Scan(&targets))
	assert.Equal(t, 3, targets, "each member's step is a distinct dispatch")
}

func TestDriveRunningRejectsDuplicateStepKeys(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	dup := uuid.NewString()
	kind := multiTargetKind(dup, dup)

	_, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.ErrorContains(t, err, "duplicate step")
}

func TestDriveRunningResumeOpensNextAttempt(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false
	kind := runningKind(&ran)

	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultFailed}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)

	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)

	outcome, err = driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)

	var attempts []int
	rows, err := db.Query("SELECT attempt FROM om_operation_steps WHERE operation_id = $1 ORDER BY attempt", opID)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var a int
		require.NoError(t, rows.Scan(&a))
		attempts = append(attempts, a)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []int{1, 2}, attempts, "resume opens a second attempt instead of colliding")
}

func TestDriveCancellingFinalizesToCancelled(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, _ := runningOp(t, db, clusterID)
	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	terminal := false
	kind := OperationKind{
		Kind: "test", CancellableWhileRunning: true,
		OnTerminal: func(_ *reform.TX, _ *models.OmOperation) error { terminal = true; return nil },
	}

	moved, err := cancelOperation(t.Context(), db, op, op.Version, "admin", kind)
	require.NoError(t, err)
	require.True(t, moved)
	op, _, err = getOperation(db.Querier, opID)
	require.NoError(t, err)
	require.Equal(t, models.OmOperationCancelling, op.Status)

	outcome, err := driveCancelling(t.Context(), db, op, kind)
	require.NoError(t, err)
	assert.Equal(t, RunOperationCancelled, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationCancelled), status)
	assert.True(t, terminal, "onTerminal ran")
	assert.Equal(t, 0, heldLocks(t, db, opID))
}

func TestDriveCancellingDefersWhileStepInFlight(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	step := &models.OmOperationStep{
		ID: uuid.NewString(), OperationID: opID, TargetKind: models.OmStepTargetRun, TargetID: opID,
		Phase: "run", Step: "do", Attempt: 1, IdempotencyKey: opID + "/run/do/1", Epoch: epoch,
		Status: models.OmStepDispatching,
	}
	require.NoError(t, db.Insert(step))

	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	kind := OperationKind{Kind: "test", CancellableWhileRunning: true}
	moved, err := cancelOperation(t.Context(), db, op, op.Version, "admin", kind)
	require.NoError(t, err)
	require.True(t, moved)

	op, _, err = getOperation(db.Querier, opID)
	require.NoError(t, err)
	outcome, err := driveCancelling(t.Context(), db, op, kind)
	require.NoError(t, err)
	assert.Equal(t, RunCancelDeferred, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationCancelling), status, "stays cancelling while a step is in flight")
	assert.Positive(t, heldLocks(t, db, opID), "locks retained while a step is in flight")
}

func TestDriveRunningStepFailureFailsOperation(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	ran := false

	outcome, err := driveRunning(t.Context(), db, opID, runningKind(&ran), &fakeExecutor{result: StepResultFailed}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationFailed), status)

	var active int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_attention WHERE cluster_id = $1 AND reason = 'operation_failed' AND resolved_at IS NULL", clusterID).Scan(&active))
	assert.Equal(t, 1, active)
}

func TestDriveRunningRolledBackRunRollsBackOperation(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	terminalRan := false
	kind := terminalKind(&terminalRan)

	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultRolledBack}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationRolledBack, outcome)

	var status string
	var finished bool
	require.NoError(t, db.QueryRow("SELECT status, finished_at IS NOT NULL FROM om_operations WHERE id = $1", opID).Scan(&status, &finished))
	assert.Equal(t, string(models.OmOperationRolledBack), status)
	assert.True(t, finished, "a rolled-back operation is finished")
	assert.True(t, terminalRan, "onTerminal compensated")
	assert.Equal(t, 0, heldLocks(t, db, opID), "the rollback released the node locks")

	var failed int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_attention WHERE cluster_id = $1 AND reason = 'operation_failed' AND resolved_at IS NULL", clusterID).Scan(&failed))
	assert.Equal(t, 0, failed, "a clean rollback raises no operation_failed attention")
}

func TestDriveRunningReprobeRolledBackRunRollsBackOperation(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	terminalRan := false
	kind := terminalKind(&terminalRan)
	executor := &sequenceExecutor{results: []StepResultKind{StepResultUnknown, StepResultRolledBack}}

	outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)

	outcome, err = driveRunning(t.Context(), db, opID, kind, executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationRolledBack, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationRolledBack), status)
	assert.True(t, terminalRan, "onTerminal compensated")
	assert.Equal(t, 0, heldLocks(t, db, opID), "the rollback released the node locks")
	assert.Equal(t, 1, stepCount(t, db, opID), "the re-probe reused the step rather than opening a second")
}

// resumableTerminalKind is a Resumable kind with an onTerminal hook, for the genuine-failure path:
// a resumable failed keeps its locks and does not compensate, unlike a rolled_back.
func resumableTerminalKind(onTerminal *bool) OperationKind {
	kind := terminalKind(onTerminal)
	kind.Resumable = true
	return kind
}

func TestDriveRunningGenuineFailureKeepsLocksWithoutCompensating(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	terminalRan := false
	kind := resumableTerminalKind(&terminalRan)

	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultFailed}, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&status))
	assert.Equal(t, string(models.OmOperationFailed), status, "a genuine failure parks a resumable op as failed, not rolled_back")
	assert.False(t, terminalRan, "a resumable failed waits for Resume or Abandon; it does not run onTerminal")
	assert.Positive(t, heldLocks(t, db, opID), "a resumable failed keeps its locks for Resume")

	var failed int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_attention WHERE cluster_id = $1 AND reason = 'operation_failed' AND resolved_at IS NULL", clusterID).Scan(&failed))
	assert.Equal(t, 1, failed, "a genuine failure raises operation_failed attention")
}

func TestDriveRunningFencedByStaleEpoch(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, stale := runningOp(t, db, clusterID)
	acquireLease(t, db.Querier, "newer-leader")
	ran := false

	outcome, err := driveRunning(t.Context(), db, opID, runningKind(&ran), &fakeExecutor{result: StepResultOk}, stale)
	require.NoError(t, err)
	assert.Equal(t, RunFenced, outcome)

	var steps int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_operation_steps WHERE operation_id = $1", opID).Scan(&steps))
	assert.Equal(t, 0, steps)
}

func TestFailRunningOperationFencedByEpoch(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, stale := runningOp(t, db, clusterID)
	acquireLease(t, db.Querier, "driver-b")

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return failRunningOperation(tx, opID, clusterID, "test_reason", stale)
	})
	require.NoError(t, err)
	var st string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&st))
	assert.Equal(t, string(models.OmOperationRunning), st, "a deposed leader's epoch cannot fail the operation")

	current := acquireLease(t, db.Querier, "driver-b")
	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return failRunningOperation(tx, opID, clusterID, "test_reason", current)
	})
	require.NoError(t, err)
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&st))
	assert.Equal(t, string(models.OmOperationFailed), st)
}

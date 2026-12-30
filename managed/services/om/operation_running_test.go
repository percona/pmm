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
	"errors"
	"fmt"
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	dup := uuid.NewString()
	kind := multiTargetKind(dup, dup)

	_, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
	require.ErrorContains(t, err, "duplicate step")
}

func TestDriveRunningResumeOpensNextAttempt(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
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

// reopenKind runs an apply step then a check step, and its resume reopens the steps reopen names.
func reopenKind(reopen ReopenHook) OperationKind {
	return OperationKind{
		Kind: "test",
		LockSet: func(op *models.OmOperation) []LockResource {
			return []LockResource{{Kind: "cluster", ID: *op.ClusterID, Mode: models.OmLockExclusive}}
		},
		Steps: func(op *models.OmOperation) []StepPlan {
			return []StepPlan{
				{Phase: "run", Step: "apply", TargetKind: models.OmStepTargetRun, TargetID: op.ID},
				{Phase: "run", Step: "check", TargetKind: models.OmStepTargetRun, TargetID: op.ID},
			}
		},
		ReopenOnResume: reopen,
	}
}

// stepKeyOf is the key of a reopenKind step.
func stepKeyOf(opID, step string) StepKey {
	return StepKey{TargetKind: models.OmStepTargetRun, TargetID: opID, Phase: "run", Step: step}
}

// attemptStatuses lists an operation's steps as step/attempt status epoch, in attempt order.
func attemptStatuses(t *testing.T, db *reform.DB, opID string) []string {
	t.Helper()
	_, steps, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	out := make([]string, 0, len(steps))
	for _, step := range steps {
		out = append(out, fmt.Sprintf("%s/%d %s %d", step.Step, step.Attempt, step.Status, step.Epoch))
	}
	return out
}

// failAfterApply runs the apply step to success and the check step to failure, failing the operation.
func failAfterApply(t *testing.T, db *reform.DB, opID string, kind OperationKind, epoch int64) *models.OmOperation {
	t.Helper()
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk, StepResultFailed}}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepFailed} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	require.Equal(t, models.OmOperationFailed, op.Status)
	return op
}

func TestDriveRunningResumeReopensASucceededStep(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply"), stepKeyOf(op.ID, "check"), stepKeyOf(op.ID, "never")}, nil
	})
	op := failAfterApply(t, db, opID, kind, epoch)

	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", epoch), fmt.Sprintf("check/1 failed %d", epoch), fmt.Sprintf("apply/2 planned %d", epoch),
	}, attemptStatuses(t, db, opID), "only a succeeded step is reopened, under the current epoch")

	for _, want := range []RunOutcome{RunStepSucceeded, RunStepSucceeded, RunOperationSucceeded} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", epoch), fmt.Sprintf("check/1 failed %d", epoch),
		fmt.Sprintf("apply/2 succeeded %d", epoch), fmt.Sprintf("check/2 succeeded %d", epoch),
	}, attemptStatuses(t, db, opID), "the first apply keeps its record and the second records the re-apply")
}

func TestDriveRunningDispatchesAPlannedStepOfAnEarlierLeaderAnew(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply")}, nil
	})
	op := failAfterApply(t, db, opID, kind, epoch)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)

	acquireLease(t, db.Querier, "another-driver")
	next := acquireLease(t, db.Querier, "driver")
	require.NotEqual(t, epoch, next)
	outcome, err := driveRunning(t.Context(), db, opID, kind, &fakeExecutor{result: StepResultOk}, next)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", epoch), fmt.Sprintf("check/1 failed %d", epoch),
		fmt.Sprintf("apply/2 planned %d", epoch), fmt.Sprintf("apply/3 succeeded %d", next),
	}, attemptStatuses(t, db, opID), "the earlier leader's planned attempt is not dispatched under the new epoch")
}

// reopenedRun is a running operation resumed after its apply succeeded, with the apply's next attempt planned.
type reopenedRun struct {
	op      *models.OmOperation
	kind    OperationKind
	planned *models.OmOperationStep
	steps   []*models.OmOperationStep
	epoch   int64
}

func newReopenedRun(t *testing.T, db *reform.DB) reopenedRun {
	t.Helper()
	opID, epoch := runningOp(t, db, lockCluster(t, db.Querier))
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply")}, nil
	})
	op := failAfterApply(t, db, opID, kind, epoch)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	op, steps, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	planned := latestSteps(steps)[stepKeyOf(opID, "apply")]
	require.Equal(t, models.OmStepPlanned, planned.Status)
	return reopenedRun{op: op, kind: kind, planned: planned, steps: steps, epoch: epoch}
}

func TestFencedDispatchPlannedRefusesAStepItCannotMove(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	refuse := func(t *testing.T, run reopenedRun, stepID, want string) {
		t.Helper()
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			moved, err := fencedDispatchPlanned(tx, run.op.ID, run.op.Version, run.epoch, stepID)
			assert.False(t, moved)
			return err
		})
		require.EqualError(t, err, want)
		op, _, err := getOperation(db.Querier, run.op.ID)
		require.NoError(t, err)
		assert.Equal(t, run.op.Version, op.Version, "the fence's version bump rolls back with the refusal")
	}

	t.Run("a step already dispatching", func(t *testing.T) {
		run := newReopenedRun(t, db)
		_, err := db.Exec("UPDATE om_operation_steps SET status = 'dispatching' WHERE id = $1", run.planned.ID)
		require.NoError(t, err)
		refuse(t, run, run.planned.ID, fmt.Sprintf("planned step %s is no longer planned under epoch %d", run.planned.ID, run.epoch))
	})

	t.Run("a step the database refuses to move", func(t *testing.T) {
		run := newReopenedRun(t, db)
		refuse(t, run, "not-a-uuid",
			`failed to dispatch planned step: pq: invalid input syntax for type uuid: "not-a-uuid" (22P02)`)
	})

	t.Run("in-flight steps it cannot stamp", func(t *testing.T) {
		run := newReopenedRun(t, db)
		refuseStepUpdates(t, db)
		refuse(t, run, run.planned.ID, "failed to stamp the in-flight steps with the leader epoch: pq: refused by the test (P0001)")
	})
}

func TestDispatchPlannedStepIsFencedByAStaleVersion(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newReopenedRun(t, db)
	_, err := db.Exec("UPDATE om_operations SET version = version + 1 WHERE id = $1", run.op.ID)
	require.NoError(t, err)
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk}}

	outcome, err := dispatchPlannedStep(t.Context(), db, run.op, run.kind.Steps(run.op)[0], run.planned, run.steps, executor, run.kind, run.epoch)
	require.NoError(t, err)
	assert.Equal(t, RunFenced, outcome)
	assert.Zero(t, executor.calls, "a fenced step is not run")
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", run.epoch), fmt.Sprintf("check/1 failed %d", run.epoch),
		fmt.Sprintf("apply/2 planned %d", run.epoch),
	}, attemptStatuses(t, db, run.op.ID), "the planned attempt stays planned")
}

// epochExecutor succeeds every step and records the epoch on each step's row, which a re-send carries.
type epochExecutor struct {
	db     *reform.DB
	epochs []int64
}

func (e *epochExecutor) Run(_ context.Context, _ StepPlan, key string) (StepResultKind, []byte, error) {
	var epoch int64
	err := e.db.QueryRow("SELECT epoch FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&epoch)
	e.epochs = append(e.epochs, epoch)
	return StepResultOk, []byte(`{}`), err
}

func TestResumeStampsInFlightStepsWithTheLeaderEpoch(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, first := runningOp(t, db, clusterID)
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply")}, nil
	})
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk, StepResultTimedOut}}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepPending} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, executor, first)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	_, err := db.Exec("UPDATE om_operations SET status = $1, error_code = $2, version = version + 1 WHERE id = $3",
		models.OmOperationFailed, reasonOperationTimedOut, opID)
	require.NoError(t, err)
	acquireLease(t, db.Querier, "another-driver")
	second := acquireLease(t, db.Querier, "driver")
	require.Greater(t, second, first)

	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", first), fmt.Sprintf("check/1 unknown %d", second), fmt.Sprintf("apply/2 planned %d", second),
	}, attemptStatuses(t, db, opID), "the step still in flight is re-sent under the epoch the reopened apply raises the run to")

	op, steps, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	stale := &sequenceExecutor{results: []StepResultKind{StepResultOk}}
	check := kind.Steps(op)[1]
	outcome, err := reprobeStep(t.Context(), db, op, check, latestSteps(steps)[check.stepKey()], stale, kind, first)
	require.NoError(t, err)
	assert.Equal(t, RunFenced, outcome)
	assert.Zero(t, stale.calls, "a deposed leader does not re-send a step a newer leader stamped")

	current := &epochExecutor{db: db}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepSucceeded, RunOperationSucceeded} {
		outcome, err = driveRunning(t.Context(), db, opID, kind, current, second)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	assert.Equal(t, []int64{second, second}, current.epochs)
}

func TestDriveRunningRestampsInFlightStepsAfterALeaderChange(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, first := runningOp(t, db, clusterID)
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply")}, nil
	})
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk, StepResultTimedOut}}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepPending} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, executor, first)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	_, err := db.Exec("UPDATE om_operations SET status = $1, error_code = $2, version = version + 1 WHERE id = $3",
		models.OmOperationFailed, reasonOperationTimedOut, opID)
	require.NoError(t, err)
	second := acquireLease(t, db.Querier, "driver")
	op, _, err := getOperation(db.Querier, opID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	third := acquireLease(t, db.Querier, "another-driver")
	require.Greater(t, third, second)

	current := &epochExecutor{db: db}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepSucceeded, RunOperationSucceeded} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, current, third)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	assert.Equal(t, []int64{third, third}, current.epochs,
		"the step in flight is re-sent under the epoch the new leader's dispatch raises the run to")
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", first), fmt.Sprintf("check/1 succeeded %d", third),
		fmt.Sprintf("apply/2 planned %d", second), fmt.Sprintf("apply/3 succeeded %d", third),
	}, attemptStatuses(t, db, opID))
}

func TestDriveRunningRestampsInFlightStepsBeforeAPlannedDispatch(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, first := runningOp(t, db, clusterID)
	kind := reopenKind(func(_ *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
		return []StepKey{stepKeyOf(op.ID, "apply")}, nil
	})
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk, StepResultTimedOut}}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepPending} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, executor, first)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	second := acquireLease(t, db.Querier, "another-driver")
	require.Greater(t, second, first)
	// A takeover between a resume's restamp and its reopen leaves the planned attempt ahead of the step in flight.
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		op, _, err := getOperation(tx.Querier, opID)
		if err != nil {
			return err
		}
		return reopenSteps(tx, op, kind)
	}))

	current := &epochExecutor{db: db}
	for _, want := range []RunOutcome{RunStepSucceeded, RunStepSucceeded, RunOperationSucceeded} {
		outcome, err := driveRunning(t.Context(), db, opID, kind, current, second)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	assert.Equal(t, []int64{second, second}, current.epochs)
	assert.Equal(t, []string{
		fmt.Sprintf("apply/1 succeeded %d", first), fmt.Sprintf("check/1 succeeded %d", second),
		fmt.Sprintf("apply/2 succeeded %d", second),
	}, attemptStatuses(t, db, opID))
}

func TestOperationStepEpochRisesOnlyInFlight(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, epoch := runningOp(t, db, clusterID)
	kind := reopenKind(nil)
	executor := &sequenceExecutor{results: []StepResultKind{StepResultOk, StepResultTimedOut}}
	for range 2 {
		_, err := driveRunning(t.Context(), db, opID, kind, executor, epoch)
		require.NoError(t, err)
	}
	stepEpoch := func(step string, epoch int64) error {
		_, err := db.Exec("UPDATE om_operation_steps SET epoch = $1 WHERE operation_id = $2 AND step = $3", epoch, opID, step)
		return err
	}
	refused := "pq: om_operation_steps epoch rises only while the step is in flight (23514)"
	require.EqualError(t, stepEpoch("apply", epoch+1), refused, "a finished step keeps its epoch")
	require.EqualError(t, stepEpoch("check", epoch-1), refused, "an epoch never falls")
	require.NoError(t, stepEpoch("check", epoch+1))
	_, err := db.Exec("UPDATE om_operation_steps SET attempt = 2 WHERE operation_id = $1 AND step = 'check'", opID)
	require.EqualError(t, err, "pq: om_operation_steps identity columns are immutable (23514)")

	err = restampInFlightSteps(db.Querier, "not-a-uuid")
	require.EqualError(t, err, `failed to stamp the in-flight steps with the leader epoch: pq: invalid input syntax for type uuid: "not-a-uuid" (22P02)`)
}

func TestResumeOperationFailsWhenTheReopenFails(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	for name, tc := range map[string]struct {
		reopen ReopenHook
		want   string
	}{
		"the hook fails": {
			reopen: func(*reform.Querier, *models.OmOperation) ([]StepKey, error) { return nil, errors.New("hook failed") },
			want:   "hook failed",
		},
		"the steps cannot be read": {
			reopen: func(q *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
				_, err := q.Exec("SELECT 1/0")
				require.Error(t, err)
				return []StepKey{stepKeyOf(op.ID, "apply")}, nil
			},
			want: "failed to read operation: pq: current transaction is aborted, commands ignored until end of transaction block (25P02)",
		},
		"the lease cannot be read": {
			reopen: func(q *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
				_, err := q.Exec("DELETE FROM om_leader_lease")
				require.NoError(t, err)
				return []StepKey{stepKeyOf(op.ID, "apply")}, nil
			},
			want: "failed to read leader lease: sql: no rows in result set",
		},
		"the planned attempt is refused": {
			reopen: func(q *reform.Querier, op *models.OmOperation) ([]StepKey, error) {
				key := StepPlan{Phase: "run", Step: "apply", TargetKind: models.OmStepTargetRun, TargetID: op.ID}.idempotencyKey(op.ID, 2)
				require.NoError(t, q.Insert(&models.OmOperationStep{
					ID: uuid.NewString(), OperationID: op.ID, TargetKind: models.OmStepTargetRun, TargetID: op.ID,
					Phase: "run", Step: "other", Attempt: 1, IdempotencyKey: key, Epoch: 1, Status: models.OmStepPlanned,
				}))
				return []StepKey{stepKeyOf(op.ID, "apply")}, nil
			},
			want: "failed to reopen step apply: pq: duplicate key value violates unique constraint \"om_operation_steps_idempotency_key_key\" (23505)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			opID, epoch := runningOp(t, db, lockCluster(t, db.Querier))
			kind := reopenKind(tc.reopen)
			op := failAfterApply(t, db, opID, kind, epoch)

			_, err := resumeOperation(t.Context(), db, op, op.Version, kind)
			require.EqualError(t, err, tc.want)
			status, _ := opStatus(t, db, opID)
			assert.Equal(t, string(models.OmOperationFailed), status, "the resume rolls back")
			assert.Len(t, attemptStatuses(t, db, opID), 2)
		})
	}
}

func TestDriveCancellingFinalizesToCancelled(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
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
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	opID, stale := runningOp(t, db, clusterID)
	acquireLease(t, db.Querier, "driver-b")

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return failRunningOperation(tx, &models.OmOperation{ID: opID, ClusterID: &clusterID}, OperationKind{}, "test_reason", stale)
	})
	require.NoError(t, err)
	var st string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&st))
	assert.Equal(t, string(models.OmOperationRunning), st, "a deposed leader's epoch cannot fail the operation")

	current := acquireLease(t, db.Querier, "driver-b")
	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return failRunningOperation(tx, &models.OmOperation{ID: opID, ClusterID: &clusterID}, OperationKind{}, "test_reason", current)
	})
	require.NoError(t, err)
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", opID).Scan(&st))
	assert.Equal(t, string(models.OmOperationFailed), st)
}

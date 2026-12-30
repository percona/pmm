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
	"slices"
	"strconv"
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

type fakeCheckProvider struct {
	set   CheckSet
	facts map[string]any
	ages  map[string]time.Duration
	err   error
}

func (f fakeCheckProvider) CheckInputs(context.Context, *models.OmOperation, OperationKind) (CheckSet, map[string]any, map[string]time.Duration, map[string]map[string]any, error) {
	return f.set, f.facts, f.ages, nil, f.err
}

type fakeExecutorProvider struct {
	result StepResultKind
	err    error
}

func (f fakeExecutorProvider) Executor(*models.OmOperation, OperationKind) (StepExecutor, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &fakeExecutor{result: f.result}, nil
}

func runnerKind() OperationKind {
	return OperationKind{
		Kind: "test",
		LockSet: func(op *models.OmOperation) []LockResource {
			return []LockResource{{Kind: "cluster", ID: *op.ClusterID, Mode: models.OmLockExclusive}}
		},
		Steps: func(op *models.OmOperation) []StepPlan {
			return []StepPlan{{Phase: "run", Step: "do", TargetKind: models.OmStepTargetRun, TargetID: op.ID}}
		},
	}
}

func runnerRegistry(t *testing.T) *OperationRegistry {
	t.Helper()
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(runnerKind()))
	return reg
}

func newTestRunner(t *testing.T, db *reform.DB, reg *OperationRegistry, checks CheckProvider, executors StepExecutorProvider) *Runner {
	t.Helper()
	return NewRunner(db, logrus.WithField("test", t.Name()), reg, checks, executors, &fakeScanRequester{}, nil)
}

func runningWithLock(t *testing.T, db *reform.DB, clusterID string) *models.OmOperation {
	t.Helper()
	op := opWithStatus(t, db.Querier, clusterID, models.OmOperationRunning)
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: clusterID, Mode: models.OmLockExclusive}}))
	return op
}

func stepCount(t *testing.T, db *reform.DB, operationID string) int {
	t.Helper()
	var steps int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_operation_steps WHERE operation_id = $1", operationID).Scan(&steps))
	return steps
}

func TestRunnerDrivesCheckingThroughToSuccess(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{set: passingCheckSet(), facts: readyFacts()},
		fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationSucceeded), status)
	assert.Equal(t, 0, heldLocks(t, db, op.ID))
}

func TestRunnerDrivesRunningToSuccess(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationSucceeded), status)
	assert.Equal(t, 0, heldLocks(t, db, op.ID))
}

func TestRunnerDrivesCancellingToCancelled(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)
	kind := runnerKind()
	kind.CancellableWhileRunning = true
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(kind))

	moved, err := cancelOperation(t.Context(), db, op, op.Version, "admin", kind)
	require.NoError(t, err)
	require.True(t, moved)

	r := newTestRunner(t, db, reg, fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationCancelled), status)
	assert.Equal(t, 0, heldLocks(t, db, op.ID))
}

func TestRunnerReprobesCancellingStuckStep(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)
	kind := runnerKind()
	kind.CancellableWhileRunning = true
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(kind))

	plan := kind.Steps(op)[0]
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(op.ID, 1),
		Status: models.OmStepDispatching,
	}))

	moved, err := cancelOperation(t.Context(), db, op, op.Version, "admin", kind)
	require.NoError(t, err)
	require.True(t, moved)

	r := newTestRunner(t, db, reg, fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationCancelled), status,
		"re-probing resolves the stuck dispatching step so the cancellation finalizes instead of deferring forever")
	assert.Equal(t, 0, heldLocks(t, db, op.ID))
}

func TestRunnerCancelsPastAPlannedStep(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)
	kind := runnerKind()
	kind.CancellableWhileRunning = true
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(kind))

	plan := kind.Steps(op)[0]
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(op.ID, 1),
		Status: models.OmStepPlanned,
	}))
	moved, err := cancelOperation(t.Context(), db, op, op.Version, "admin", kind)
	require.NoError(t, err)
	require.True(t, moved)

	r := newTestRunner(t, db, reg, fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	status, _ := opStatus(t, db, op.ID)
	assert.Equal(t, string(models.OmOperationCancelled), status, "a step never dispatched is neither probed nor waited for")
	var stepStatus string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operation_steps WHERE operation_id = $1", op.ID).Scan(&stepStatus))
	assert.Equal(t, string(models.OmStepPlanned), stepStatus)
}

func TestRunnerSkipsUnregisteredKind(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	r := newTestRunner(t, db, NewOperationRegistry(),
		fakeCheckProvider{set: passingCheckSet(), facts: readyFacts()},
		fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status)
}

func TestRunnerNonLeaderDoesNothing(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{}, fakeExecutorProvider{result: StepResultOk}).
		WithLeader(fakeHA{leader: false, leaderID: "node-b"}, "driver")
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationRunning), status)
	assert.Equal(t, 0, stepCount(t, db, op.ID))
}

func TestRunnerExecutorErrorLeavesOperationRunning(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := runningWithLock(t, db, clusterID)

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{}, fakeExecutorProvider{err: errors.New("no executor")})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationRunning), status)
	assert.Equal(t, 0, stepCount(t, db, op.ID))
}

func TestRunnerCheckInputsErrorLeavesOperationChecking(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	r := newTestRunner(t, db, runnerRegistry(t),
		fakeCheckProvider{err: errors.New("no facts")},
		fakeExecutorProvider{result: StepResultOk})
	r.Tick(t.Context())

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status)
}

func TestRunnerEndsACheckWhoseAgentsAreGone(t *testing.T) {
	t.Parallel()
	both, none := map[string]bool{"node-id-0": true, "node-id-1": true}, map[string]bool{}
	first, second := map[string]bool{"node-id-0": true}, map[string]bool{"node-id-1": true}
	waits := fakeCheckProvider{set: CheckSet{Facts: []CheckFact{{Name: "state"}}}}
	unavailable := func(host string) string {
		return "the pmm-agent of " + host + " is not connected; check that it runs and reaches PMM, then try again"
	}
	// step is one tick of the driver: what passed since the one before, the agents connected at it and what else is so.
	type step struct {
		passed    time.Duration
		connected map[string]bool
		follower  bool
		leaseLost bool
		checks    CheckProvider
	}
	for name, tc := range map[string]struct {
		kind   func(*OperationKind)
		steps  []step
		reason string
		text   string
	}{
		"every member's": {
			steps:  []step{{connected: none}, {passed: 50 * time.Second, connected: none}, {passed: 20 * time.Second, connected: none}},
			reason: "no_agent_connected",
			text:   "no member's pmm-agent is connected; check that pmm-agent runs on the members and reaches PMM, then try again",
		},
		"one member's": {
			steps:  []step{{connected: first}, {passed: 2 * time.Minute, connected: first}},
			reason: "target_unavailable", text: unavailable(pbmTestHosts[1]),
		},
		"the first one's for longer than the second's": {
			steps:  []step{{connected: second}, {passed: 50 * time.Second, connected: none}, {passed: 20 * time.Second, connected: none}},
			reason: "target_unavailable", text: unavailable(pbmTestHosts[0]),
		},
		"none's": {steps: []step{{connected: both}, {passed: 2 * time.Minute, connected: both}}},
		"one that was back meanwhile": {
			steps: []step{{connected: none}, {passed: 50 * time.Second, connected: both}, {passed: 50 * time.Second, connected: none}},
		},
		"two that were away one after the other": {
			steps: []step{{connected: first}, {passed: 50 * time.Second, connected: second}, {passed: 50 * time.Second, connected: first}},
		},
		"those a leader saw before it was a follower": {
			steps: []step{{connected: none}, {passed: 50 * time.Second, connected: both, follower: true}, {passed: 50 * time.Second, connected: none}},
		},
		"those of before a tick that could not renew the lease": {
			steps: []step{{connected: none}, {passed: 50 * time.Second, connected: both, leaseLost: true}, {passed: 50 * time.Second, connected: none}},
		},
		"those of before a tick that waited for no scan": {
			steps: []step{
				{connected: none},
				{passed: 50 * time.Second, connected: none, checks: fakeCheckProvider{err: errConnectionReset}},
				{passed: 50 * time.Second, connected: none},
			},
		},
		"those of a kind that waits": {
			kind:  func(kind *OperationKind) { kind.AgentNodes = nil },
			steps: []step{{connected: none}, {passed: 2 * time.Minute, connected: none}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			params := pbmParamsOf(run.op)
			for i := range params.Members {
				params.Members[i].NodeID, params.Members[i].HostStep = "node-id-"+strconv.Itoa(i), i < 2
			}
			_, err := run.db.Exec("UPDATE om_operations SET status = 'checking', params = $1 WHERE id = $2", encodeJSON(params), run.op.ID)
			require.NoError(t, err)
			kind := RestoreCheckKind()
			if tc.kind != nil {
				tc.kind(&kind)
			}
			registry := NewOperationRegistry()
			require.NoError(t, registry.Register(kind))
			var now step
			runner := newTestRunner(t, run.db, registry, waits, fakeExecutorProvider{}).
				WithAgents(func() (map[string]bool, error) { return now.connected, nil })
			svc := &Service{db: run.db, operationRegistry: registry, l: runner.l}
			var op *omv1.Operation
			for i, next := range tc.steps {
				now = next
				for _, since := range runner.agentsGone {
					for subject, from := range since {
						since[subject] = from.Add(-next.passed)
					}
				}
				runner.WithLeader(fakeHA{leader: !next.follower}, "driver")
				runner.checks = waits
				if next.checks != nil {
					runner.checks = next.checks
				}
				ctx, cancel := context.WithCancel(t.Context())
				if next.leaseLost {
					cancel()
				}
				runner.Tick(ctx)
				cancel()
				resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
				require.NoError(t, err)
				op = resp.Operation
				if i < len(tc.steps)-1 {
					require.Equal(t, "checking", op.Status, "step %d", i)
				}
			}
			if tc.reason == "" {
				assert.Equal(t, "checking", op.Status)
				return
			}
			assert.Equal(t, "abandoned", op.Status)
			assert.Equal(t, tc.reason, op.GetFailureReason())
			assert.Equal(t, tc.text, op.GetErrorDetail())
			assert.Empty(t, runner.agentsGone)
			require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, run.clusterID) }))
		})
	}
}

// connectedAgents are the ids of the pmm-agents that are connected.
type connectedAgents []string

func (c connectedAgents) IsConnected(id string) bool { return slices.Contains(c, id) }

func TestTheRunnerReadsTheServicesAgents(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := &Service{db: db, l: logrus.WithField("test", t.Name()), settingsRegistry: models.NewOmSettingsRegistry(), operationRegistry: NewOperationRegistry()}
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "node-a"})
	require.NoError(t, err)
	agent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
	require.NoError(t, err)
	svc.WithAgentRegistry(connectedAgents{agent.AgentID}).WithOperationRunner("http://127.0.0.1:1", "token")
	require.NotNil(t, svc.operationRunner)
	connected, err := svc.operationRunner.agents()
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{node.NodeID: true}, connected)
	assert.NotNil(t, svc.operationRunner.waits, "a check that runs out of time says what it waited for")
}

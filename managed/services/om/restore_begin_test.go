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
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const testUnsent = "The restore was not started; nothing was restored. "

// silentOn leaves the steps of a kind unanswered, those with the action only when one is given.
func silentOn(sim *restoreSim, kind, action string) {
	sim.answer[kind] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
		if action != "" && req.Params.Action != action {
			return nil
		}
		return simEnds(hostStepObserveInFlight, "", nil)
	}
}

// ages makes the running step begin, and its host step be sent, that much earlier.
func (r *restoreRunTest) ages(t *testing.T, d time.Duration) {
	t.Helper()
	earlier := func(at *time.Time) *time.Time {
		if at == nil {
			return nil
		}
		return new(at.Add(-d))
	}
	restore, progress := r.restore(t), r.progress(t)
	progress.AttemptAt, progress.Ref.SubmittedAt = earlier(progress.AttemptAt), earlier(progress.Ref.SubmittedAt)
	progress.Ref.AnswerDue, progress.Ref.RefusedAt = earlier(progress.Ref.AnswerDue), earlier(progress.Ref.RefusedAt)
	progress.Ref.NotConnectedAt = earlier(progress.Ref.NotConnectedAt)
	restore.Progress = encodeJSON(progress)
	require.NoError(t, r.db.Update(restore))
	rows, err := r.db.SelectAllFrom(models.OmOperationStepTable, "WHERE operation_id = $1 AND status NOT IN ('succeeded', 'failed')", r.op.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	step := rows[0].(*models.OmOperationStep)
	if len(step.Result) == 0 {
		return
	}
	ref := pbmStepRef{}
	require.NoError(t, json.Unmarshal(step.Result, &ref))
	ref.BegunAt, ref.SubmittedAt, ref.AnswerDue = earlier(ref.BegunAt), earlier(ref.SubmittedAt), earlier(ref.AnswerDue)
	ref.RefusedAt = earlier(ref.RefusedAt)
	step.Result = encodeJSON(ref)
	require.NoError(t, r.db.Update(step))
}

// untilStep ticks the restore to a step and a few times more.
func (r *restoreRunTest) untilStep(t *testing.T, step string) {
	t.Helper()
	for range 100 {
		var there bool
		err := r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operation_steps WHERE operation_id = $1 AND step = $2)", r.op.ID, step).Scan(&there)
		require.NoError(t, err)
		if there {
			break
		}
		r.runner.Tick(t.Context())
		op := r.operation(t)
		if op.Status == string(models.OmOperationAwaitingConfirmation) {
			_, err = r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
				OperationId: op.Id, Version: op.Version, ConfirmPhrase: r.phrase(t),
			})
			require.NoError(t, err)
		}
		r.passes(t, 0)
	}
	for range 5 {
		r.runner.Tick(t.Context())
		r.passes(t, 0)
	}
}

// lastHost returns the member the last host step was sent to.
func (r *restoreRunTest) lastHost(t *testing.T) string {
	t.Helper()
	target := r.sim.requests[len(r.sim.requests)-1].Target
	members := pbmParamsOf(r.op).Members
	i := slices.IndexFunc(members, func(member pbmMember) bool { return member.ExecutorHost == target })
	require.GreaterOrEqual(t, i, 0)
	return members[i].Host
}

func (r *restoreRunTest) shown(t *testing.T) *omv1.GetRestoreResponse {
	t.Helper()
	resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
	require.NoError(t, err)
	return resp
}

func TestRestoreGivesUpBeforeTheSend(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		step, phase, kind, action string
		// waits puts a command in PBM that no agent takes any more.
		waits, blocks bool
		writes        string
	}{
		"while it reads what the cluster holds": {step: restoreInventoryStep, kind: pbmHostStepInventory},
		"while it reads PBM":                    {step: restorePreflightStep, kind: pbmHostStepStatus},
		"while it tries a login":                {step: restoreGuardOnStep, phase: phaseUsers, kind: pbmHostStepUserLogin},
		"while it reads the write block":        {step: restoreGuardOnStep, phase: phaseRead, kind: pbmHostStepWriteBlock, action: writeBlockRead},
		"while it switches the write block": {
			step: restoreGuardOnStep, phase: phaseSwitch, kind: pbmHostStepWriteBlock, action: writeBlockOn, blocks: true,
			writes: "Writes may be blocked; PMM allows them again by itself. ",
		},
		"while it looks for the primary": {
			step: restoreStartStep, phase: phaseRead, kind: pbmHostStepRestoreState, blocks: true, writes: "PMM allows writes again by itself. ",
		},
		"while it asks an agent since when it runs": {
			step: restoreStartStep, phase: phaseAgents, kind: pbmHostStepAgentRestart, waits: true, blocks: true,
			writes: "PMM allows writes again by itself. ",
		},
		"while it reads the host's clock": {
			step: restoreStartStep, phase: phaseClock, kind: pbmHostStepRestoreState, blocks: true, writes: "PMM allows writes again by itself. ",
		},
		"while it reads the databases again": {
			step: restoreStartStep, phase: phaseDatabases, kind: pbmHostStepInventory, blocks: true, writes: "PMM allows writes again by itself. ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if tc.waits {
				r.sim.send("2026-12-01T00:00:00Z")
				r.sim.name, r.sim.agentsSince = "", time.Now().Unix()+3600
			}
			if tc.phase != "" {
				r.driveTo(t, tc.step, tc.phase)
			}
			silentOn(r.sim, tc.kind, tc.action)
			r.untilStep(t, tc.step)
			within, minutes := restoreBeginWithin, "10"
			if tc.step == restoreInventoryStep || tc.step == restoreStartStep {
				within, minutes = restoreInventoryWithin, "20"
			}
			r.ages(t, within-time.Minute)
			r.runner.Tick(t.Context())
			require.Equal(t, string(models.OmOperationRunning), r.operation(t).Status)
			asked := r.lastHost(t)
			assert.Equal(t, asked, r.shown(t).UnansweredHost)

			r.ages(t, time.Minute)
			r.runner.Tick(t.Context())
			failed := r.operation(t)
			require.Equal(t, string(models.OmOperationFailed), failed.Status)
			assert.Equal(t, restoreReasonTooSlow, failed.GetFailureReason())
			assert.Equal(t, "PMM got no answer from "+asked+" and gave up after "+minutes+" minutes. "+testUnsent+tc.writes+
				"Restore again once that member answers, or abandon this restore", failed.GetErrorDetail())
			shown := r.shown(t)
			assert.Empty(t, shown.UnansweredHost)
			assert.True(t, shown.CanRestoreAgain)
			assert.Nil(t, shown.SentAt)
			assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
			assert.Equal(t, tc.blocks, r.blocked(t))

			clear(r.sim.answer)
			if tc.blocks {
				(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
				lift, err := openAllowWrites(r.db.Querier, r.clusterID)
				require.NoError(t, err)
				assert.NotEmpty(t, lift, "PMM allows writes by itself")
				for range 10 {
					r.runner.Tick(t.Context())
				}
				assert.Equal(t, writeBlockModeOff, r.sim.mode)
			}
			r.another(t)
			r.drive(t, models.OmOperationSucceeded)
		})
	}
}

func TestRestoreGivesUpASwitch(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	silentOn(r.sim, pbmHostStepWriteBlock, writeBlockOn)
	r.driveTo(t, restoreGuardOnStep, phaseSwitch)
	r.runner.Tick(t.Context())
	r.ages(t, restoreBeginWithin)
	r.runner.Tick(t.Context())
	require.Equal(t, string(models.OmOperationFailed), r.operation(t).Status)

	block, err := findWriteBlock(r.db.Querier, r.clusterID)
	require.NoError(t, err)
	require.NotNil(t, block)
	assert.Nil(t, block.OnSince)
	require.NoError(t, r.db.InTransaction(func(tx *reform.TX) error {
		settled, err := writeBlockSettled(tx, block)
		require.NoError(t, err)
		require.NotNil(t, settled)
		assert.WithinDuration(t, time.Now().Add(20*time.Minute), *settled, time.Minute)
		return nil
	}))
}

// answersLast makes the hosts answer, the host step in flight too.
func (r *restoreRunTest) answersLast() {
	clear(r.sim.answer)
	last := r.sim.requests[len(r.sim.requests)-1]
	r.sim.outcomes[last.IdempotencyKey] = r.sim.act(last)
}

func TestRestoreTakesAnAnswerThatIsThereAtTheLimit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ step, phase, kind, action string }{
		"what the cluster holds": {step: restoreInventoryStep, kind: pbmHostStepInventory},
		"the backup":             {step: restorePreflightStep, kind: pbmHostStepDescribeBackup},
		"the switch":             {step: restoreGuardOnStep, phase: phaseSwitch, kind: pbmHostStepWriteBlock, action: writeBlockOn},
		"the host's clock":       {step: restoreStartStep, phase: phaseClock, kind: pbmHostStepRestoreState},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if tc.phase != "" {
				r.driveTo(t, tc.step, tc.phase)
			}
			silentOn(r.sim, tc.kind, tc.action)
			r.untilStep(t, tc.step)
			require.Equal(t, tc.kind, r.sim.requests[len(r.sim.requests)-1].StepKind)
			r.ages(t, beginWithin(tc.step))
			r.answersLast()
			r.drive(t, models.OmOperationSucceeded)
		})
	}
}

func TestRestoreBlamesNobodyWhoAnsweredAtTheLimit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ step, phase, kind string }{
		"PBM's state": {step: restorePreflightStep, kind: pbmHostStepStatus},
		"a login":     {step: restoreGuardOnStep, phase: phaseUsers, kind: pbmHostStepUserLogin},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if tc.phase != "" {
				r.driveTo(t, tc.step, tc.phase)
			}
			silentOn(r.sim, tc.kind, "")
			r.untilStep(t, tc.step)
			r.ages(t, restoreBeginWithin)
			r.answersLast()
			sent := len(r.sim.requests)
			assert.Equal(t, "a step before the restore did not end within 10 minutes. "+testUnsent+
				"Restore again, or abandon this restore", r.drive(t, models.OmOperationFailed).GetErrorDetail())
			assert.Len(t, r.sim.requests, sent, "it sends nothing more")
		})
	}
}

// unreachableExtensions is a PMM Extensions that cannot be reached.
type unreachableExtensions struct{}

func (unreachableExtensions) dispatchHostStep(context.Context, extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	return nil, errConnectionReset
}

func (unreachableExtensions) observeHostStep(context.Context, string) (*extensionsPbmHostStepObservation, error) {
	return nil, errConnectionReset
}

func TestRestoreGivesUpWhenNothingCanBeSent(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.executor.backup = unreachableExtensions{}
	r.untilStep(t, restoreInventoryStep)
	r.ages(t, restoreBeginWithin)
	r.runner.Tick(t.Context())
	require.Equal(t, string(models.OmOperationRunning), r.operation(t).Status)
	assert.Empty(t, r.shown(t).UnansweredHost)
	r.ages(t, restoreInventoryWithin-restoreBeginWithin)
	r.runner.Tick(t.Context())
	failed := r.operation(t)
	require.Equal(t, string(models.OmOperationFailed), failed.Status)
	assert.Equal(t, "a step before the restore did not end within 20 minutes. "+testUnsent+
		"Restore again, or abandon this restore", failed.GetErrorDetail())
}

func TestRestoreGivesUpTheGuardWhenPMMExtensionsGoAway(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.driveTo(t, restoreGuardOnStep, phaseSwitch)
	r.executor.backup = unreachableExtensions{}
	r.runner.Tick(t.Context())
	r.ages(t, restoreBeginWithin)
	r.runner.Tick(t.Context())
	failed := r.operation(t)
	require.Equal(t, string(models.OmOperationFailed), failed.Status)
	assert.Equal(t, "a step before the restore did not end within 10 minutes. "+testUnsent+
		"Writes may be blocked; PMM allows them again by itself. Restore again, or abandon this restore", failed.GetErrorDetail())
	assert.True(t, r.blocked(t))
}

func TestRestoreHasNoSuchLimitFromTheSend(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{phaseSend, phaseConfirm} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, restoreStartStep, phase)
			r.ages(t, time.Hour)
			r.drive(t, models.OmOperationSucceeded)
		})
	}
}

func TestRestoreCheckHasNoSuchLimit(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.executor.op = &models.OmOperation{ID: r.op.ID, Kind: restoreCheckKind}
	ran := false
	_, _, err := r.executor.runBeforeRestore(t.Context(), restorePreflightStep, "", pbmParams{}, pbmStepRef{BegunAt: new(time.Now().Add(-time.Hour))},
		func(ref pbmStepRef) (StepResultKind, []byte, error) {
			ran = true
			return pbmStepResult(StepResultOk, ref)
		})
	require.NoError(t, err)
	assert.True(t, ran)
}

func TestUnansweredHost(t *testing.T) {
	params := pbmParams{Members: []pbmMember{{Host: "node-a"}, {Host: "node-b"}}}
	now := time.Now()
	due, early, sent, long := &now, new(now.Add(time.Minute)), new(now.Add(-time.Second)), new(now.Add(-notConnectedAfter))
	for name, tc := range map[string]struct {
		ref  pbmStepRef
		host string
		at   *time.Time
	}{
		"it is late":                    {ref: pbmStepRef{SubmissionID: "1", SubmittedAt: sent, AnswerDue: due, MemberIndex: 1}, host: "node-b", at: sent},
		"it has time left":              {ref: pbmStepRef{SubmissionID: "1", SubmittedAt: sent, AnswerDue: early, MemberIndex: 1}},
		"it answered":                   {ref: pbmStepRef{SubmittedAt: sent, AnswerDue: due, MemberIndex: 1}},
		"sent before PMM kept the time": {ref: pbmStepRef{SubmissionID: "1", MemberIndex: 1}},
		"it is not connected": {
			ref: pbmStepRef{Targets: []int{1}, MemberIndex: 1, Refused: 1, RefusedAt: long, Reason: hostStepRefusalTargetUnavailable}, host: "node-b", at: long,
		},
		"it was connected a moment ago": {
			ref: pbmStepRef{Targets: []int{1}, MemberIndex: 1, Refused: 1, RefusedAt: sent, Reason: hostStepRefusalTargetUnavailable},
		},
		"another member was not asked yet": {
			ref: pbmStepRef{Targets: []int{0, 1}, MemberIndex: 1, Refused: 1, RefusedAt: long, Reason: hostStepRefusalTargetUnavailable},
		},
		"no member is connected": {
			ref: pbmStepRef{Targets: []int{0, 1}, MemberIndex: 1, Refused: 2, RefusedAt: long, Reason: pbmReasonNoAgentConnected}, host: "node-b", at: long,
		},
		"another member looks for the primary meanwhile": {
			ref: pbmStepRef{SubmissionID: "1", SubmittedAt: sent, AnswerDue: early, NotConnected: 1, NotConnectedAt: long}, host: "node-b", at: long,
		},
	} {
		t.Run(name, func(t *testing.T) {
			host, at := unansweredHost(params, tc.ref)
			assert.Equal(t, tc.host, host)
			assert.Equal(t, tc.at, at)
		})
	}
}

func TestAnswerWithin(t *testing.T) {
	for within, req := range map[time.Duration]extensionsPbmHostStepRequest{
		3 * time.Minute:  {StepKind: pbmHostStepDescribeBackup},
		4 * time.Minute:  {StepKind: pbmHostStepAgentRestart},
		6 * time.Minute:  {StepKind: pbmHostStepDescribeBackup, Params: extensionsPbmHostStepParams{WithNamespaces: true}},
		11 * time.Minute: {StepKind: pbmHostStepInventory},
	} {
		assert.Equal(t, within, answerWithin(req), req.StepKind)
	}
}

// lostFrom is a PMM Extensions that cannot be reached from the first step of a kind on.
type lostFrom struct {
	*restoreSim

	kind string
	gone bool
}

func (l *lostFrom) dispatchHostStep(ctx context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	l.gone = l.gone || req.StepKind == l.kind
	if l.gone {
		return nil, errConnectionReset
	}
	return l.restoreSim.dispatchHostStep(ctx, req)
}

func TestRestoreGivesUpAGuardThatNeverRan(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.executor.backup = &lostFrom{restoreSim: r.sim, kind: pbmHostStepRestoreState}
	r.untilStep(t, restoreGuardOnStep)
	r.ages(t, restoreBeginWithin)
	r.runner.Tick(t.Context())
	failed := r.operation(t)
	require.Equal(t, string(models.OmOperationFailed), failed.Status)
	assert.Equal(t, restoreReasonTooSlow, failed.GetFailureReason())
	assert.False(t, r.blocked(t))
}

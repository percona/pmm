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
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/percona/pmm/managed/models"
)

// leave takes the pmm-agent of the cluster's primary away and returns the host.
func (r *restoreRunTest) leave(t *testing.T) string {
	t.Helper()
	r.sim.away[r.nodeIDs[0]] = true
	return pbmParamsOf(r.op).Members[0].Host
}

// refusedFor ticks until the step for a user has been refused for the time a step waits for a pmm-agent.
func (r *restoreRunTest) refusedFor(t *testing.T) {
	t.Helper()
	for range 5 {
		r.runner.Tick(t.Context())
		r.passes(t, 0)
	}
	require.Equal(t, hostStepRefusalTargetUnavailable, r.progress(t).Ref.Reason)
	fails := r.progress(t).UserFails
	r.ages(t, pbmRefusalWindow)
	r.runner.Tick(t.Context())
	require.Equal(t, fails+1, r.progress(t).UserFails)
}

func TestRestoreGoesOnAfterARefusedUserStep(t *testing.T) {
	t.Parallel()
	for _, step := range []string{restoreGuardOnStep, restoreUsersStep} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, step, phaseUsers)
			r.leave(t)
			r.refusedFor(t)
			assert.True(t, r.progress(t).FindPrimary)
			assert.NotEmpty(t, r.shown(t).UnansweredHost)
			delete(r.sim.away, r.nodeIDs[0])
			for range 10 {
				if !r.progress(t).FindPrimary && r.progress(t).Ref.SubmissionID != "" {
					break
				}
				r.runner.Tick(t.Context())
				r.passes(t, 0)
			}
			require.NotEmpty(t, r.progress(t).Ref.SubmissionID)
			assert.Empty(t, r.shown(t).UnansweredHost, "it is connected again")

			r.drive(t, models.OmOperationSucceeded)
			assert.False(t, r.blocked(t))
			assert.Equal(t, writeBlockModeOff, r.sim.mode)
		})
	}
}

func TestRestoreGoesOnFromAKeyOfAnotherStep(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.driveTo(t, restoreUsersStep, phaseUsers)
	attempt := r.progress(t).Attempt
	// What a PMM that did not count refused steps left: the login has the key that the search for the primary goes on with.
	ref := pbmStepRef{Backup: testBackupName, ReadAt: new(time.Now().UTC()), Dispatch: 2}
	r.change(t, func(progress *restoreProgress) {
		progress.Ref, progress.Phase, progress.User, progress.Member, progress.UserID = ref, phaseUsers, 0, 0, "automation"
		progress.FindPrimary, progress.UserFails, progress.BlockHeld, progress.Primary = true, 2, true, 1
	})
	storeResult(t, r.db, attempt, encodeJSON(ref))
	taken := attempt + "/users/0/2"
	r.sim.keys[taken] = extensionsPbmHostStepRequest{
		IdempotencyKey: taken, StepKind: pbmHostStepUserLogin, NodeID: r.nodeIDs[1], Params: extensionsPbmHostStepParams{OS: "ubuntu", Username: "pmm"},
	}
	r.sim.wantConflicts = 1
	require.Equal(t, models.OmRestoreDone, r.restore(t).State)
	require.True(t, r.blocked(t))

	r.drive(t, models.OmOperationSucceeded)
	assert.False(t, r.blocked(t))
	assert.Equal(t, writeBlockModeOff, r.sim.mode)
	assert.False(t, r.agentIsOff(t))
	assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
}

// refusesStart has PMM Extensions answer every start of the restore with a conflict, having submitted it or not.
func (r *restoreRunTest) refusesStart(submitted bool) {
	r.sim.refuses = func(req extensionsPbmHostStepRequest) (bool, bool) {
		return req.StepKind == pbmHostStepRestoreStart, submitted
	}
}

func TestRestoreStartAfterAConflict(t *testing.T) {
	t.Parallel()
	// oneKey checks that every refused start had the same key.
	oneKey := func(t *testing.T, r *restoreRunTest) {
		t.Helper()
		require.NotEmpty(t, r.sim.refused)
		assert.Len(t, slices.Compact(slices.Clone(r.sim.refused)), 1, "never under another key")
	}

	t.Run("it is tried under one key, then looked for", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		r.refusesStart(false)
		for range 3 {
			r.runner.Tick(t.Context())
			r.passes(t, 0)
			assert.Equal(t, phaseSend, r.progress(t).Phase)
			assert.Equal(t, models.OmRestoreSending, r.restore(t).State, "it may have been sent")
		}
		assert.Equal(t, 3, r.progress(t).Submits)
		r.ages(t, pbmRefusalWindow)
		r.runner.Tick(t.Context())
		require.Equal(t, phaseLookup, r.progress(t).Phase)
		oneKey(t, r)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assertStatus(t, r.resume(t), codes.FailedPrecondition, "restore "+r.op.ID+" never started and cannot be resumed; restore again, or abandon it")
		assert.Len(t, r.sim.refused, 4)
		assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("one that was submitted is found when the conflicts stay", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		r.refusesStart(true)
		r.runner.Tick(t.Context())
		r.ages(t, pbmRefusalWindow)
		r.runner.Tick(t.Context())
		require.Equal(t, phaseLookup, r.progress(t).Phase)
		r.drive(t, models.OmOperationSucceeded)
		oneKey(t, r)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("a conflict after a lost answer sends no second one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		r.sim.lose = true
		r.runner.Tick(t.Context())
		require.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
		r.sim.lose = false
		r.refusesStart(false)
		r.runner.Tick(t.Context())
		assert.Equal(t, phaseSend, r.progress(t).Phase)
		r.ages(t, pbmRefusalWindow)
		r.drive(t, models.OmOperationSucceeded)
		oneKey(t, r)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	for name, away := range map[string]time.Duration{"longer than a start waits": 6 * time.Minute, "longer than it is repeated": 11 * time.Minute} {
		t.Run("PMM is away "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, restoreStartStep, phaseSend)
			r.refusesStart(true)
			r.runner.Tick(t.Context())
			require.Equal(t, models.OmRestoreSending, r.restore(t).State)
			r.sim.refuses = nil
			r.passes(t, away)
			r.drive(t, models.OmOperationSucceeded)
			oneKey(t, r)
			assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
			assert.Zero(t, r.progress(t).Send)
		})
	}
}

func TestAConflictEndsAStepThatIsSentOnce(t *testing.T) {
	t.Parallel()
	conflict := status.Error(codes.Aborted, "the dispatch was refused")
	// refused ticks the step until its conflicts have lasted too long, and returns its key and how it ended.
	refused := func(t *testing.T, run backupRun, step string) (string, StepResultKind, pbmStepRef) {
		t.Helper()
		steps, backup := &oneAnswer{err: conflict}, run.executor.backup
		run.executor.backup = steps
		key := run.begin(t, step)
		for sends := range 3 {
			kind, ref := run.tick(t, step, key)
			require.Equal(t, StepResultTimedOut, kind)
			assert.Equal(t, key+"/0", steps.key, "never under another key")
			require.NotNil(t, ref.Sent, "it may have been sent")
			assert.Equal(t, sends+1, ref.Sent.Sends)
			assert.Nil(t, ref.Sent.LostAt)
		}
		run.change(t, key, func(ref *pbmStepRef) { ref.RefusedAt = new(ref.RefusedAt.Add(-pbmRefusalWindow)) })
		kind, ref := run.tick(t, step, key)
		assert.Equal(t, key+"/0", steps.key)
		run.executor.backup = backup
		return key, kind, ref
	}

	t.Run("the start of a backup is looked for, and a resume looks again before it has a new key", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key, kind, ref := refused(t, run, backupStartStep)
		assert.Equal(t, StepResultTimedOut, kind)
		require.NotNil(t, ref.Sent.LostAt)
		tooLate := func(ref *pbmStepRef) {
			ref.ReadAt, ref.Sent.LostAt = nil, new(ref.Sent.LostAt.Add(-backupStartTimeout-backupClockSkew))
		}
		run.change(t, key, tooLate)
		kind, ref = run.reads(t, backupStartStep, key, key+"/resolve/0", extensionsPbmHostStepParams{}, listing("2026-12-01T00:00:00Z"))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "backup_not_started", ref.Reason)

		_, err := run.db.Exec("UPDATE om_operation_steps SET status = 'failed' WHERE idempotency_key = $1", key)
		require.NoError(t, err)
		resumed := run.again(t, backupStartStep)
		kind, ref = run.reads(t, backupStartStep, resumed, resumed+"/resolve/0", extensionsPbmHostStepParams{}, listing("2026-12-01T00:00:00Z"))
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		run.sends(fmt.Sprintf("%s/%d", resumed, ref.Dispatch), 1-ref.Dispatch%2, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		_, ref = run.tick(t, backupStartStep, resumed)
		assert.Equal(t, "sub-1", ref.SubmissionID)
	})
	t.Run("after a delete the next step reads whether PBM did it", func(t *testing.T) {
		t.Parallel()
		run, _ := newBackupDelete(t)
		_, kind, ref := refused(t, run, backupDeleteStep)
		assert.Equal(t, StepResultOk, kind)
		assert.NotNil(t, ref.Sent)
		sent, err := run.executor.deleteSent()
		require.NoError(t, err)
		assert.True(t, sent)
	})
	t.Run("the apply of a configuration keeps its member, and a resume too", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := backupRun{pbmRun: newConfigureRun(t, db, canarySecretAccessKey).pbmRun, db: db}
		steps := &oneAnswer{err: conflict}
		run.executor.backup = steps
		key := run.begin(t, pbmConfigApplyStep)
		for range 3 {
			kind, ref := run.tick(t, pbmConfigApplyStep, key)
			require.Equal(t, StepResultTimedOut, kind)
			assert.Equal(t, key+"/0", steps.key)
			assert.True(t, ref.MayHaveReached)
			assert.Equal(t, 1, ref.MemberIndex)
		}
		run.change(t, key, func(ref *pbmStepRef) { ref.RefusedAt = new(ref.RefusedAt.Add(-pbmRefusalWindow)) })
		kind, ref := run.tick(t, pbmConfigApplyStep, key)
		require.Equal(t, StepResultBlocked, kind)
		assert.True(t, ref.MayHaveReached)
		assert.Equal(t, "PMM Extensions did not take the step; resume, or start the operation again", run.failure(t, pbmConfigApplyStep, ref))

		resumed := run.again(t, pbmConfigApplyStep)
		_, ref = run.tick(t, pbmConfigApplyStep, resumed)
		assert.Equal(t, resumed+"/0", steps.key)
		assert.Equal(t, []int{1}, ref.Targets)
		assert.True(t, ref.Sealed)
	})
	t.Run("a member's step of the check of a shared directory", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheckOn(t, parallelTestDB(t))
		run.executor.backup = &oneAnswer{err: conflict}
		now := time.Now().UTC()
		step := &pbmFsCheckMember{}
		send := func(at time.Time) {
			req := extensionsPbmHostStepRequest{StepKind: pbmHostStepFsCheckWrite}
			require.NoError(t, run.executor.advanceFsCheckMember(t.Context(), req, "key", 1, pbmParamsOf(run.op), step, at))
		}
		send(now)
		assert.Empty(t, step.Outcome)
		step.RefusedAt = new(now.Add(-pbmRefusalWindow))
		send(now)
		assert.Equal(t, pbmFsCheckFailed, step.Outcome)
		assert.Equal(t, pbmReasonDispatchRefused, step.Reason)
	})
}

func TestRefusedTargetAfterConflicts(t *testing.T) {
	now := time.Now().UTC()
	conflicted := pbmStepRef{Reason: pbmReasonDispatchRefused, Refused: 9, RefusedAt: new(now.Add(-pbmRefusalWindow)), LastRefusal: &now}
	kind, encoded, err := refusedTarget(conflicted, 1, true, now)
	require.NoError(t, err)
	assert.Equal(t, StepResultTimedOut, kind, "the time it waits for a pmm-agent starts now")
	ref := decodeStepRef(t, encoded)
	assert.Equal(t, 1, ref.Refused)
	assert.Equal(t, now, *ref.RefusedAt)
}

func TestConflictTextAfterTheRestore(t *testing.T) {
	for _, step := range []string{restoreObserveStep, restoreVerifyStep} {
		assert.Equal(t, "PBM finished the restore, but PMM Extensions did not take a step after it; resume to go on",
			restoreReasonDetail(step, pbmStepRef{Reason: pbmReasonDispatchRefused}))
	}
}

func TestConflicted(t *testing.T) {
	now := time.Now().UTC()
	longAgo, justNow, afterAGap := now.Add(-pbmRefusalWindow), now.Add(-time.Second), now.Add(-pbmRefusalGap-time.Second)
	for name, tc := range map[string]struct {
		ref   pbmStepRef
		want  StepResultKind
		first bool
	}{
		"the first":             {want: StepResultTimedOut, first: true},
		"after refusals":        {ref: pbmStepRef{Reason: hostStepRefusalTargetUnavailable, RefusedAt: &longAgo, LastRefusal: &justNow}, want: StepResultTimedOut, first: true},
		"after a gap":           {ref: pbmStepRef{Reason: pbmReasonDispatchRefused, RefusedAt: &longAgo, LastRefusal: &afterAGap}, want: StepResultTimedOut, first: true},
		"one more":              {ref: pbmStepRef{Reason: pbmReasonDispatchRefused, RefusedAt: &justNow, LastRefusal: &justNow}, want: StepResultTimedOut},
		"once the time is over": {ref: pbmStepRef{Reason: pbmReasonDispatchRefused, RefusedAt: &longAgo, LastRefusal: &justNow}, want: StepResultBlocked},
	} {
		t.Run(name, func(t *testing.T) {
			kind, first := tc.ref.conflicted(now)
			assert.Equal(t, tc.want, kind)
			assert.Equal(t, tc.first, first)
			assert.Equal(t, pbmReasonDispatchRefused, tc.ref.Reason)
			assert.Equal(t, now, *tc.ref.LastRefusal)
		})
	}
}

func TestRestoreNamesAHostThatLeftAfterTheRestore(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.driveTo(t, restoreUsersStep, phaseUsers)
	host := r.leave(t)
	for range 5 {
		r.runner.Tick(t.Context())
		r.passes(t, 0)
	}
	r.ages(t, notConnectedAfter)
	r.runner.Tick(t.Context())
	assert.Equal(t, host, r.shown(t).UnansweredHost)
	r.refusedFor(t)
	assert.Equal(t, host, r.shown(t).UnansweredHost, "also while PMM looks for the primary")
}

func TestRestoreFindsALostStepOfAHostThatLeft(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.driveTo(t, restoreUsersStep, phaseUsers)
	upserts := r.sim.count(pbmHostStepUsersUpsert)
	r.sim.lose = true
	for range 60 {
		if r.sim.count(pbmHostStepUsersUpsert) > upserts {
			break
		}
		r.runner.Tick(t.Context())
		r.passes(t, 0)
	}
	require.Equal(t, upserts+1, r.sim.count(pbmHostStepUsersUpsert))
	require.Empty(t, r.progress(t).Ref.SubmissionID, "its answer was lost")
	r.sim.lose = false
	r.leave(t)
	r.runner.Tick(t.Context())
	assert.NotEmpty(t, r.progress(t).Ref.SubmissionID)
	assert.Equal(t, upserts+1, r.sim.count(pbmHostStepUsersUpsert))
}

func TestRestoreNamesAHostThatIsNotConnected(t *testing.T) {
	t.Parallel()
	for name, looks := range map[string]bool{"while it asks it": false, "while it looks for the primary": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, restoreGuardOnStep, phaseUsers)
			host := r.leave(t)
			for range 5 {
				r.runner.Tick(t.Context())
				r.passes(t, 0)
			}
			assert.Empty(t, r.shown(t).UnansweredHost, "a pmm-agent that connects again soon is not named")
			r.ages(t, notConnectedAfter)
			r.runner.Tick(t.Context())
			shown := r.shown(t)
			assert.Equal(t, host, shown.UnansweredHost)
			assert.WithinDuration(t, time.Now().Add(-notConnectedAfter), shown.UnansweredSince.AsTime(), 30*time.Second)
			if looks {
				r.refusedFor(t)
				r.sim.answer[pbmHostStepRestoreState] = simFails(pbmReasonClusterUnreadable)
				for range 3 {
					r.passes(t, 0)
					r.runner.Tick(t.Context())
				}
				require.True(t, r.progress(t).FindPrimary)
				assert.Equal(t, host, r.shown(t).UnansweredHost)
			}

			r.ages(t, restoreBeginWithin)
			r.runner.Tick(t.Context())
			failed := r.operation(t)
			require.Equal(t, string(models.OmOperationFailed), failed.Status)
			assert.Equal(t, "PMM got no answer from "+host+" and gave up after 10 minutes. "+testUnsent+
				"Restore again once that member answers, or abandon this restore", failed.GetErrorDetail())
		})
	}
}

func TestRestoreFailsNamingTheHostThatIsNotConnected(t *testing.T) {
	t.Parallel()
	for step, tc := range map[string]struct {
		// unread says that the other members cannot reach the primary either.
		unread bool
		want   string
	}{
		restoreGuardOnStep: {want: "pmm-agent is not connected (no answer from node-a), so the restore was not started; nothing was changed. " +
			"Restore again, or abandon this restore"},
		restoreGuardOnStep + " without a primary": {unread: true, want: "PMM could not reach the primary (no answer from node-a), so the restore was " +
			"not started; nothing was changed. Restore again, or abandon this restore"},
		restoreUsersStep: {want: "The data was restored, but PMM cannot log in to the cluster yet (no answer from node-a). Resume to try again"},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, strings.Fields(step)[0], phaseUsers)
			r.leave(t)
			r.refusedFor(t)
			if tc.unread {
				r.sim.answer[pbmHostStepRestoreState] = simFails(pbmReasonClusterUnreadable)
			}
			for range 100 {
				r.passes(t, 0)
				if r.progress(t).Ref.Refused > 0 {
					r.change(t, func(progress *restoreProgress) {
						progress.Ref.RefusedAt = new(progress.Ref.RefusedAt.Add(-pbmRefusalWindow))
					})
				}
				r.runner.Tick(t.Context())
			}
			failed := r.operation(t)
			require.Equal(t, string(models.OmOperationFailed), failed.Status)
			assert.Equal(t, tc.want, failed.GetErrorDetail())
		})
	}
}

func TestReadsCountRefusedSteps(t *testing.T) {
	run := newRestoreCheckOn(t, parallelTestDB(t))
	params, now := pbmParamsOf(run.op), time.Now().UTC()
	away := &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: hostStepRefusalTargetUnavailable}}
	privilege := &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}
	conflict := status.Error(codes.Aborted, "the dispatch was refused: a stale leader epoch")
	over, reading := new(now.Add(-pbmRefusalWindow)), extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}
	switching := extensionsPbmHostStepRequest{StepKind: pbmHostStepWriteBlock, Params: extensionsPbmHostStepParams{Action: writeBlockOn}}
	for name, tc := range map[string]struct {
		req      extensionsPbmHostStepRequest
		ref      pbmStepRef
		resp     *extensionsHostStepResponse
		err      error
		patience time.Duration
		want     StepResultKind
		reason   string
		dispatch int
		fails    int
		mayBlock bool
	}{
		"one member that is away": {
			req: reading, ref: pbmStepRef{Targets: []int{0}}, resp: away, want: StepResultTimedOut, reason: hostStepRefusalTargetUnavailable, dispatch: 1,
		},
		"one of two members that is away": {
			req: reading, ref: pbmStepRef{Targets: []int{0, 1}}, resp: away, want: StepResultTimedOut, reason: hostStepRefusalTargetUnavailable, dispatch: 1,
		},
		"members that stay away": {
			req: reading, ref: pbmStepRef{Targets: []int{0, 1}, Dispatch: 4, Refused: 3, RefusedAt: over, LastRefusal: &now}, resp: away,
			want: StepResultBlocked, reason: pbmReasonNoAgentConnected, dispatch: 5,
		},
		"members that stay away, with patience": {
			req: reading, ref: pbmStepRef{Targets: []int{0, 1}, Dispatch: 4, Refused: 3, RefusedAt: over, LastRefusal: &now}, resp: away,
			patience: time.Hour, want: StepResultTimedOut, reason: pbmReasonNoAgentConnected, dispatch: 5,
		},
		"a member that lacks the privilege": {
			req: reading, ref: pbmStepRef{Targets: []int{0}}, resp: privilege, want: StepResultBlocked, reason: "privilege", dispatch: 1,
		},
		"a conflict": {
			req: reading, ref: pbmStepRef{Targets: []int{0}}, err: conflict, want: StepResultTimedOut, reason: pbmReasonDispatchRefused, dispatch: 1, fails: 1,
		},
		"the last of many conflicts": {
			req: reading, ref: pbmStepRef{Targets: []int{0}, Dispatch: 4, FailedReads: backupMaxFailedReads - 1}, err: conflict,
			want: StepResultFailed, reason: pbmReasonDispatchRefused, dispatch: 5, fails: backupMaxFailedReads,
		},
		"a conflict of a switch, which may have worked": {
			req: switching, ref: pbmStepRef{Targets: []int{0}}, err: conflict,
			want: StepResultTimedOut, reason: pbmReasonDispatchRefused, dispatch: 1, fails: 1, mayBlock: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			steps := &oneAnswer{resp: tc.resp, err: tc.err}
			executor, ref := *run.executor, tc.ref
			executor.backup = steps
			kind, found, err := executor.readBackup(t.Context(), "key", 1, params, &ref, tc.req, 0, tc.patience)
			require.NoError(t, err)
			assert.Nil(t, found)
			assert.Equal(t, fmt.Sprintf("key/%d", tc.ref.Dispatch), steps.key)
			assert.Equal(t, tc.want, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.Equal(t, tc.dispatch, ref.Dispatch)
			assert.Equal(t, tc.fails, ref.FailedReads)
			assert.Equal(t, tc.mayBlock, ref.MayBlock)
		})
	}
}

func TestReadsWaitAfterARefusal(t *testing.T) {
	run := newRestoreCheckOn(t, parallelTestDB(t))
	params, now := pbmParamsOf(run.op), time.Now().UTC()
	away := hostStepRefusalTargetUnavailable
	ago := func(d time.Duration) *time.Time { return new(now.Add(-d)) }
	for name, tc := range map[string]struct {
		ref      pbmStepRef
		patience time.Duration
		sends    int
	}{
		"the only member, soon after": {ref: pbmStepRef{Targets: []int{0}, Reason: away, Refused: 1, RefusedAt: ago(5 * time.Second), LastRefusal: ago(5 * time.Second)}},
		"the only member, later": {
			ref: pbmStepRef{Targets: []int{0}, Reason: away, Refused: 1, RefusedAt: ago(backupReadSoon), LastRefusal: ago(backupReadSoon)}, sends: 1,
		},
		"the next member at once": {ref: pbmStepRef{Targets: []int{0, 1}, Reason: away, Refused: 1, RefusedAt: &now, LastRefusal: &now}, sends: 1},
		"every member":            {ref: pbmStepRef{Targets: []int{0, 1}, Reason: away, Refused: 2, RefusedAt: &now, LastRefusal: &now}},
		"at the end of the time it is tried for": {
			ref: pbmStepRef{Targets: []int{0}, Reason: away, Refused: 9, RefusedAt: ago(pbmRefusalWindow), LastRefusal: ago(5 * time.Second)}, sends: 1,
		},
		"a watch that outlasts it": {
			ref: pbmStepRef{
				Targets: []int{0}, Reason: pbmReasonNoAgentConnected, Refused: 20, RefusedAt: ago(2 * pbmRefusalWindow), LastRefusal: ago(5 * time.Second),
			},
			patience: time.Hour,
		},
	} {
		t.Run(name, func(t *testing.T) {
			steps := &oneAnswer{resp: &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: away}}}
			executor, ref := *run.executor, tc.ref
			executor.backup = steps
			_, _, err := executor.readBackup(t.Context(), "key", 1, params, &ref, extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, 0, tc.patience)
			require.NoError(t, err)
			assert.Equal(t, tc.sends, steps.sends)
		})
	}
}

func TestRestoreStoresFewStepsForAHostThatLeft(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.driveTo(t, restoreUsersStep, phaseUsers)
	r.leave(t)
	r.runner.Tick(t.Context())
	r.passes(t, 0)
	r.runner.Tick(t.Context())
	require.Equal(t, hostStepRefusalTargetUnavailable, r.progress(t).Ref.Reason)
	before := len(r.sim.keys)
	for range 5 {
		r.runner.Tick(t.Context())
	}
	assert.Len(t, r.sim.keys, before)
	delete(r.sim.away, r.nodeIDs[0])
	r.passes(t, 0)
	r.runner.Tick(t.Context())
	assert.NotEmpty(t, r.progress(t).Ref.SubmissionID, "the first try after the wait reaches it")
}

// oneAnswer is a PMM Extensions that answers every send the same and notes the key.
type oneAnswer struct {
	unreachableExtensions

	resp *extensionsHostStepResponse
	err  error
	key  string
	// sends counts them.
	sends int
}

func (a *oneAnswer) dispatchHostStep(_ context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	a.key = req.IdempotencyKey
	a.sends++
	return a.resp, a.err
}

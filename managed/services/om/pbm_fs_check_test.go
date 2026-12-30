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
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// The id and token the first check a test begins draws from countingRandom, and those of a check a test stores.
const (
	firstCheckID     = "000102030405060708090a0b0c0d0e0f"
	firstCheckToken  = "101112131415161718191a1b1c1d1e1f"
	storedCheckID    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	storedCheckToken = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// newFsConfigureRun seals a running configure of the filesystem storage the cluster stores, with a deadline; with
// third set it also seals a third stepped member, node-c, which only the check's steps reach.
func newFsConfigureRun(t *testing.T, db *reform.DB, third bool) configureRun {
	t.Helper()
	run := newPbmRun(t, db, pbmConfigureKind)
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(reg, true))
	applyBackupSettings(t, db, reg, models.ClusterSettingTarget(run.clusterID), map[string]string{
		backupStorageKey: storageJSON(t, fsStorageProto),
	})
	run.executor.settings = reg
	params := pbmParamsOf(run.op)
	if third {
		memberID := uuid.New().String()
		params.Members = append(params.Members, pbmMember{
			MemberID: memberID, Host: "node-c", ServiceID: uuid.New().String(), NodeID: "node-c-id", ExecutorHost: "exec-2",
			OS: "ubuntu", HostStep: true,
		})
		run.reader.facts[memberID] = map[string]any{factAgentElevation: elevationRoot}
	}
	var rendered pbmRendered
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		rendered, _, err = pbmRenderProposed(tx.Querier, reg, params, nil, withScopeLock)
		return err
	}))
	desired, err := pbmConfigOf(rendered)
	require.NoError(t, err)
	params.Configure = &pbmConfigureParams{Desired: desired, StorageDirectory: fsStorageProto.Filesystem.Path}
	run.op.Params, err = json.Marshal(params)
	require.NoError(t, err)
	run.op.DeadlineAt = new(time.Now().UTC().Add(pbmDeadline).Truncate(time.Microsecond))
	_, err = db.Exec("UPDATE om_operations SET params = $1, deadline_at = $2 WHERE id = $3", run.op.Params, run.op.DeadlineAt, run.op.ID)
	require.NoError(t, err)
	return configureRun{pbmRun: run, reg: reg, rendered: rendered}
}

// verifyAgain drives the reopened verify step under its key and epoch through one read that finds both agents up.
func (r configureRun) verifyAgain(t *testing.T, db *reform.DB, kind OperationKind, key string, epoch int64) {
	t.Helper()
	params := pbmParamsOf(r.op)
	r.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
		params.Members[0].ServiceID: {fieldEndpoint: "node-a:27018"}, params.Members[1].ServiceID: {fieldEndpoint: "node-b:27018"},
	}}
	req := r.hostStep(key+"/0", 0, pbmHostStepAgents, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)
	req.Epoch = epoch
	r.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("v"), nil).Once()
	r.backup.On("observeHostStep", mock.Anything, "v").Return(&extensionsPbmHostStepObservation{
		Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: []pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018")}},
	}, nil).Once()
	for _, want := range []RunOutcome{RunStepPending, RunStepSucceeded} {
		outcome, err := driveRunning(t.Context(), db, r.op.ID, kind, r.executor, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
}

// fsStep is the request of a check step on the member under the step's key, for the check's id and token: the writer
// is number 0, a reader the first or, as node-c, the second of the others, and peers go only with a cleanup.
func (r configureRun) fsStep(key string, member int, stepKind, checkID, token string, peers ...int) extensionsPbmHostStepRequest {
	m := pbmParamsOf(r.op).Members[member]
	number := 0
	if stepKind == pbmHostStepFsCheckRead {
		number = max(member, 1)
	}
	return extensionsPbmHostStepRequest{
		RunID: r.op.ID, Kind: r.op.Kind, CatalogueVersion: 1, IdempotencyKey: strings.Join([]string{key, checkID, stepKind, m.MemberID}, "/"),
		Epoch: 3, NodeID: m.NodeID, Target: m.ExecutorHost, Measured: elevationRoot, StepKind: stepKind,
		Params: extensionsPbmHostStepParams{OS: "ubuntu", StoragePath: "/mnt/pbm", CheckID: checkID, Token: token, MemberNo: &number, Peers: peers},
	}
}

// fsRemoval is the request of the stored check's last cleanup on the member with the number.
func (r configureRun) fsRemoval(key string, member, number int) extensionsPbmHostStepRequest {
	req := r.fsStep(key, member, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken)
	req.IdempotencyKey = strings.Join([]string{key, storedCheckID, "pbm_fs_check_cleanup_last", pbmParamsOf(r.op).Members[member].MemberID}, "/")
	req.Params.MemberNo = &number
	return req
}

// dispatched answers one dispatch of the request with the submission.
func (r configureRun) dispatched(req extensionsPbmHostStepRequest, submissionID string) {
	r.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted(submissionID), nil).Once()
}

// observedMembers answers one observation of the submission with a failure for the reason that names the members.
func (r configureRun) observedMembers(submissionID, reason string, members ...int) {
	r.backup.On("observeHostStep", mock.Anything, submissionID).Return(&extensionsPbmHostStepObservation{
		Status: hostStepObserveFailed, Reason: &reason, Result: &pbmHostStepResult{Members: members},
	}, nil).Once()
}

// probe runs the check step under the key and stores its reference the way the driver does.
func (r configureRun) probe(t *testing.T, db *reform.DB, key string) (StepResultKind, pbmStepRef) {
	t.Helper()
	result, encoded, err := r.executor.Run(t.Context(), r.runPlan(-1, pbmFsCheckStep), key)
	require.NoError(t, err)
	storeResult(t, db, key, encoded)
	return result, decodeStepRef(t, encoded)
}

// nextAttempt fails the plan's first step row and starts the attempt a resume plans after it, returning its key.
func (r configureRun) nextAttempt(t *testing.T, db *reform.DB, plan StepPlan) string {
	t.Helper()
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2 AND step = $3",
		models.OmStepFailed, r.op.ID, plan.Step)
	require.NoError(t, err)
	key := plan.idempotencyKey(r.op.ID, 2)
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: r.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: key, Status: models.OmStepUnknown, Epoch: 3,
	}))
	return key
}

// observed answers one observation of the submission with the status and reason.
func (r configureRun) observed(submissionID, observeStatus string, reason *string) {
	r.backup.On("observeHostStep", mock.Anything, submissionID).
		Return(&extensionsPbmHostStepObservation{Status: observeStatus, Reason: reason}, nil).Once()
}

// storedCheck is a check node-b writes and node-a and node-c read, its write sent, begun under the deadline.
func storedCheck(deadline *time.Time) pbmStepRef {
	return pbmStepRef{Check: &pbmFsCheck{
		CheckID: storedCheckID, Token: storedCheckToken, DeadlineAt: deadline,
		Write:   pbmFsCheckMember{MemberIndex: 1, SubmissionID: "w"},
		Reads:   []pbmFsCheckMember{{MemberIndex: 0, Number: 1}, {MemberIndex: 2, Number: 2}},
		Cleanup: pbmFsCheckMember{MemberIndex: 1},
	}}
}

// readCheck is the stored check after its write succeeded and both reads, sent at the time, ended with the reasons;
// an empty reason is a success.
func readCheck(deadline, sentAt *time.Time, reasons ...string) pbmStepRef {
	ref := storedCheck(deadline)
	ref.Check.Write.Outcome, ref.Check.Write.SentAt = pbmFsCheckOk, sentAt
	for i, reason := range reasons {
		read := &ref.Check.Reads[i]
		read.SubmissionID, read.SentAt, read.Outcome, read.Reason = fmt.Sprintf("r%d", i), sentAt, pbmFsCheckOk, reason
		if reason != "" {
			read.Outcome = pbmFsCheckFailed
		}
	}
	return ref
}

// assertPreviousCheckUnread checks the one warning about a previous check that could not be read, and its cause.
func assertPreviousCheckUnread(t *testing.T, hook *logrustest.Hook, operationID, cause string) {
	t.Helper()
	require.Len(t, hook.AllEntries(), 1)
	entry := hook.LastEntry()
	assert.Equal(t, logrus.WarnLevel, entry.Level)
	assert.Equal(t, "failed to read the previous storage check; its files may stay for a later check", entry.Message)
	assert.Equal(t, operationID, entry.Data["operation_id"])
	logged, ok := entry.Data[logrus.ErrorKey].(error)
	require.True(t, ok)
	require.EqualError(t, logged, cause)
}

func TestPbmFsCheckStep(t *testing.T) {
	t.Parallel()
	t.Run("records the check, sends every read at once, then cleans up after the last before it passes", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		write := run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)
		run.backup.On("dispatchHostStep", mock.Anything, write).Run(func(mock.Arguments) {
			var stored []byte
			require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
			assert.Equal(t, firstCheckID, decodeStepRef(t, stored).Check.CheckID, "a lost dispatch is sent again with the same id")
		}).Return(accepted("w"), nil).Once()

		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		require.NotNil(t, ref.Check)
		require.NotNil(t, ref.Check.Write.SentAt)
		assert.WithinDuration(t, time.Now(), *ref.Check.Write.SentAt, time.Minute)
		assert.Equal(t, &pbmFsCheck{
			CheckID: firstCheckID, Token: firstCheckToken, DeadlineAt: run.op.DeadlineAt,
			Write:   pbmFsCheckMember{MemberIndex: 1, SubmissionID: "w", SentAt: ref.Check.Write.SentAt},
			Reads:   []pbmFsCheckMember{{MemberIndex: 0, Number: 1}, {MemberIndex: 2, Number: 2}},
			Cleanup: pbmFsCheckMember{MemberIndex: 1},
		}, ref.Check, "the member the apply would choose writes; every other member reads")

		run.observed("w", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 0, pbmHostStepFsCheckRead, firstCheckID, firstCheckToken)).
			Return(accepted("r0"), nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 2, pbmHostStepFsCheckRead, firstCheckID, firstCheckToken)).
			Return(accepted("r2"), nil).Once()
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)

		run.observed("r0", hostStepObserveOk, nil)
		run.observed("r2", hostStepObserveInFlight, nil)
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "the cleanup waits for every read")

		run.observed("r2", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckCleanup, firstCheckID, firstCheckToken, 1, 2)).
			Return(accepted("c"), nil).Once()
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)

		run.observed("c", hostStepObserveInFlight, nil)
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "the step ends only once the cleanup has")

		run.observed("c", hostStepObserveOk, nil)
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultOk, result)
		assert.Empty(t, ref.Reason)
	})

	t.Run("fails on a member the marker did not reach, whatever the cleanup gives, once every member cleaned up", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := storedCheck(run.op.DeadlineAt)
		stored.Check.Write.Outcome = pbmFsCheckOk
		stored.Check.Reads[0].SubmissionID, stored.Check.Reads[1].SubmissionID = "r0", "r2"
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("r0", hostStepObserveOk, nil)
		run.observed("r2", hostStepObserveFailed, new(pbmReasonStorageNotShared))
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken, 1)).
			Return(accepted("c"), nil).Once()
		result, _ := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)

		run.observed("c", hostStepObserveBlocked, new(pbmReasonStorageDirNotWritable))
		run.dispatched(run.fsRemoval(key, 1, 0), "l0")
		run.dispatched(run.fsRemoval(key, 0, 1), "l1")
		run.dispatched(run.fsRemoval(key, 2, 2), "l2")
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "the step ends only once every member removed what it made")

		run.observed("l0", hostStepObserveOk, nil)
		run.observed("l1", hostStepObserveFailed, new(pbmReasonStorageCheckFailed))
		run.observed("l2", hostStepObserveOk, nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageNotShared, ref.Reason, "the failure is the read's, never the cleanup's")
		assert.Equal(t, "on node-c, the file written on node-b did not appear in the storage directory, so those members do "+
			"not seem to share node-b's directory (a mount that caches directories for over 60 s, as acdirmax or actimeo can "+
			"set, can cause this too); mount the directory node-b uses at that path on them, then resume",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("fails on the writer when only its cleanup failed", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := readCheck(run.op.DeadlineAt, nil, "", "")
		stored.Check.Cleanup.SubmissionID = "c"
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("c", hostStepObserveFailed, new(pbmReasonStorageNotShared))
		for i, member := range []int{1, 0, 2} {
			run.dispatched(run.fsRemoval(key, member, i), fmt.Sprintf("l%d", i))
			run.observed(fmt.Sprintf("l%d", i), hostStepObserveOk, nil)
		}
		run.probe(t, db, key)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result, "the cleanup is what proves the writer can write in the others' directories")
		assert.Equal(t, pbmReasonStorageNotShared, ref.Reason)
		assert.Equal(t, "on node-b, a directory another member's pbm-agent user made in the storage directory did not appear, "+
			"though that member saw the file written here (a mount that caches directories for over 60 s, as acdirmax or "+
			"actimeo can set, can cause this); mount the storage directory with a shorter cache time, then resume",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("fails on the members whose directories the writer's cleanup could not write in", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := readCheck(run.op.DeadlineAt, nil, "", "")
		stored.Check.Cleanup.SubmissionID = "c"
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observedMembers("c", pbmReasonStorageOwnerMismatch, 2)
		for i, member := range []int{1, 0, 2} {
			run.dispatched(run.fsRemoval(key, member, i), fmt.Sprintf("l%d", i))
			run.observed(fmt.Sprintf("l%d", i), hostStepObserveOk, nil)
		}
		run.probe(t, db, key)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageOwnerMismatch, ref.Reason)
		assert.Equal(t, "on node-c, the storage sees pbm-agent there and on node-b as different users, so one cannot write in "+
			"the directories the other creates for backups; run pbm-agent with the same numeric user id on every member, or "+
			"have the storage server map all users to one, give the directories already in the storage to that user, then resume",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("a cleanup that names no member it was given is an invalid result", func(t *testing.T) {
		for name, members := range map[string][]int{"none": nil, "the writer": {0}, "a failed read": {1, 2}} {
			check := readCheck(nil, nil, "", pbmReasonStorageNotShared).Check
			check.Cleanup.Outcome, check.Cleanup.Reason, check.Cleanup.Barred = pbmFsCheckFailed, pbmReasonStorageOwnerMismatch, members
			check.markBarred()
			assert.Equal(t, pbmReasonInvalidResult, check.Cleanup.Reason, name)
			assert.Equal(t, pbmFsCheckOk, check.Reads[0].Outcome, name)
		}
	})

	t.Run("repeats an attempt that failed only on lost steps under a new id, once it is cleaned up", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		sentAt := time.Now().UTC().Add(-pbmRefusalWindow / 2).Truncate(time.Microsecond)
		stored := readCheck(run.op.DeadlineAt, &sentAt, "", "")
		stored.Check.Reads[1].Outcome = ""
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("r1", hostStepObserveFailed, new("no_outcome"))
		run.dispatched(run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken, 1), "c")
		run.probe(t, db, key)

		run.observed("c", hostStepObserveOk, nil)
		run.dispatched(run.fsRemoval(key, 0, 1), "l1")
		run.backup.On("dispatchHostStep", mock.Anything, run.fsRemoval(key, 2, 2)).Return(notConnected(2), nil).Once()
		run.probe(t, db, key)

		run.observed("l1", hostStepObserveOk, nil)
		run.dispatched(run.fsRemoval(key, 2, 2), "l2")
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "the attempt is not repeated before its own files are removed")
		assert.Equal(t, storedCheckID, ref.Check.CheckID)

		run.observed("l2", hostStepObserveOk, nil)
		run.dispatched(run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken), "w2")
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, firstCheckID, ref.Check.CheckID, "a late first attempt knows only its own names")
		assert.Equal(t, firstCheckToken, ref.Check.Token)
		require.NotNil(t, ref.Check.LostSince)
		assert.True(t, sentAt.Equal(*ref.Check.LostSince), "the window runs from when the first lost step was sent")
	})

	t.Run("a loss stays a failure", func(t *testing.T) {
		early, late := time.Now().UTC().Add(-pbmRefusalWindow-time.Second), time.Now().UTC().Add(-time.Second)
		for name, tc := range map[string]struct {
			stored pbmStepRef
			since  *time.Time
			reason string
		}{
			"after the window":             {stored: readCheck(nil, &early, "", "no_outcome"), reason: "no_outcome"},
			"after an earlier loss's":      {stored: readCheck(nil, &late, "", pbmReasonStepLost), since: &early, reason: pbmReasonStepLost},
			"beside another failure":       {stored: readCheck(nil, &late, pbmReasonStorageNotShared, "no_outcome"), reason: pbmReasonStorageCheckMixed},
			"when the storage was silent":  {stored: readCheck(nil, &late, "", pbmReasonStorageCheckTimedOut), reason: pbmReasonStorageCheckTimedOut},
			"when the agent stayed absent": {stored: readCheck(nil, &early, "", "no_outcome"), reason: hostStepRefusalTargetUnavailable},
		} {
			t.Run(name, func(t *testing.T) {
				db := parallelTestDB(t)
				run := newFsConfigureRun(t, db, true)
				check := tc.stored.Check
				check.DeadlineAt, check.LostSince = run.op.DeadlineAt, tc.since
				check.Cleanup.SubmissionID, check.Cleanup.Outcome = "c", pbmFsCheckOk
				check.Removals = check.removals()
				for i := range check.Removals {
					check.Removals[i].Outcome = pbmFsCheckOk
				}
				if tc.reason == hostStepRefusalTargetUnavailable {
					check.Removals[1].Outcome, check.Removals[1].Reason = pbmFsCheckFailed, hostStepRefusalTargetUnavailable
				}
				key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), tc.stored)
				result, ref := run.probe(t, db, key)
				assert.Equal(t, StepResultFailed, result)
				assert.Equal(t, tc.reason, ref.Reason)
				assert.Equal(t, storedCheckID, ref.Check.CheckID)
			})
		}
	})

	t.Run("a lost cleanup is sent again and the attempt repeated", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		sentAt := time.Now().UTC().Add(-time.Minute)
		stored := readCheck(run.op.DeadlineAt, &sentAt, "")
		stored.Check.Reads = stored.Check.Reads[:1]
		stored.Check.Cleanup.SubmissionID, stored.Check.Cleanup.SentAt = "c", &sentAt
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("c", hostStepObserveGone, nil)
		run.dispatched(run.fsRemoval(key, 1, 0), "l0")
		run.dispatched(run.fsRemoval(key, 0, 1), "l1")
		run.probe(t, db, key)
		run.observed("l0", hostStepObserveOk, nil)
		run.observed("l1", hostStepObserveOk, nil)
		run.dispatched(run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken), "w2")
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, firstCheckID, ref.Check.CheckID)
	})

	t.Run("names every member that failed, members that failed alike together", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := storedCheck(run.op.DeadlineAt)
		refusedAt, lastRefusal := time.Now().UTC().Add(-pbmRefusalWindow), time.Now().UTC().Add(-pbmRefusalGap/2)
		stored.Check.Reads[0].RefusedAt, stored.Check.Reads[0].LastRefusal = &refusedAt, &lastRefusal
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("w", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 0, pbmHostStepFsCheckRead, storedCheckID, storedCheckToken)).
			Return(notConnected(0), nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 2, pbmHostStepFsCheckRead, storedCheckID, storedCheckToken)).
			Return(accepted("r2"), nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "a read refused for the whole window ends while the others run")
		assert.Equal(t, pbmFsCheckFailed, ref.Check.Reads[0].Outcome)
		assert.Equal(t, hostStepRefusalTargetUnavailable, ref.Check.Reads[0].Reason)
		assert.Equal(t, refusedAt, *ref.Check.Reads[0].RefusedAt)

		run.observed("r2", hostStepObserveGone, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken)).
			Return(accepted("c"), nil).Once()
		run.probe(t, db, key)
		run.observed("c", hostStepObserveOk, nil)
		run.dispatched(run.fsRemoval(key, 2, 2), "l2")
		run.probe(t, db, key)
		run.observed("l2", hostStepObserveOk, nil)
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result, "a member whose read was refused has nothing to remove")
		assert.Equal(t, pbmReasonStorageCheckMixed, ref.Reason)
		assert.Equal(t, "on node-a, pmm-agent is not connected, so the storage directory could not be checked there; resume to "+
			"check again once that is fixed; on node-c, the step's task record was lost, so the storage directory could not be "+
			"checked there; resume to check again once that is fixed", pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("a failed write sends no read and is still cleaned up", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), storedCheck(run.op.DeadlineAt))
		run.observed("w", hostStepObserveBlocked, new(pbmReasonStorageDirMissing))
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken)).
			Return(accepted("c"), nil).Once()
		result, _ := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)

		run.observed("c", hostStepObserveOk, nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageDirMissing, ref.Reason)
		assert.Equal(t, "on node-b, pbm-agent's user does not find the storage directory (it is missing, is not a directory, "+
			"or a parent directory bars that user); create or mount it there, then resume; the other members were not checked",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("a refused write sends nothing more", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)).
			Return(&extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}, nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result, "a refusal other than a pmm-agent not connected is final")
		assert.Equal(t, "privilege", ref.Reason)
		assert.Equal(t, "on node-b, pmm-agent cannot run the step as root, so the storage directory could not be checked there; "+
			"resume to check again once that is fixed; the other members were not checked",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("rides out a pmm-agent that is not connected for the refusal window", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		write := run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)
		run.backup.On("dispatchHostStep", mock.Anything, write).Return(notConnected(1), nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		require.NotNil(t, ref.Check.Write.RefusedAt)
		assert.Equal(t, ref.Check.Write.RefusedAt, ref.Check.Write.LastRefusal)
		assert.Empty(t, ref.Check.Write.Outcome)

		longAgo := time.Now().UTC().Add(-pbmRefusalWindow - pbmRefusalGap)
		ref.Check.Write.RefusedAt, ref.Check.Write.LastRefusal = &longAgo, &longAgo
		storeResult(t, db, key, encodeJSON(ref))
		run.backup.On("dispatchHostStep", mock.Anything, write).Return(notConnected(1), nil).Once()
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result, "a refusal after a gap begins the window again")
		assert.True(t, ref.Check.Write.RefusedAt.After(longAgo))

		recently := time.Now().UTC().Add(-pbmRefusalGap / 2)
		ref.Check.Write.RefusedAt, ref.Check.Write.LastRefusal = &longAgo, &recently
		storeResult(t, db, key, encodeJSON(ref))
		run.backup.On("dispatchHostStep", mock.Anything, write).Return(notConnected(1), nil).Once()
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, hostStepRefusalTargetUnavailable, ref.Reason)
		assert.Equal(t, "on node-b, pmm-agent is not connected, so the storage directory could not be checked there; resume to "+
			"check again once that is fixed; the other members were not checked", pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("checks a one-member replica set with its write and cleanup alone", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		params := pbmParamsOf(run.op)
		params.Members = params.Members[:1]
		run.op.Params = encodeJSON(params)
		run.executor.op = run.op
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 0, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)).
			Return(accepted("w"), nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Check.Reads)

		run.observed("w", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 0, pbmHostStepFsCheckCleanup, firstCheckID, firstCheckToken)).
			Return(accepted("c"), nil).Once()
		result, _ = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)

		run.observed("c", hostStepObserveOk, nil)
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultOk, result)
		assert.Empty(t, ref.Reason)
	})

	t.Run("fails without a step on a member it cannot check", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		params := pbmParamsOf(run.op)
		params.Members[0].HostStep, params.Members[2].HostStep = false, false
		run.op.Params = encodeJSON(params)
		run.executor.op = run.op
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageMembersUnchecked, ref.Reason)
		assert.Equal(t, []string{"node-a", "node-c"}, ref.Nodes)
		assert.Nil(t, ref.Check, "no step was sent")
		assert.Equal(t, "no step of this configure reaches node-a, node-c, so PMM cannot check that a backup agent there sees "+
			"the shared storage directory; abandon this operation, then stop the backup agent there or remove that member "+
			"from the replica set, and configure PBM again", pbmReasonDetail(ref, pbmConfigureKind, params))
	})

	t.Run("fails on a stored configure without the directory to check", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		params := pbmParamsOf(run.op)
		params.Configure.StorageDirectory = ""
		run.op.Params = encodeJSON(params)
		run.executor.op = run.op
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageDirectoryNotSealed, ref.Reason)
		assert.Equal(t, "this configure holds no storage directory to check, so it cannot apply a filesystem storage; abandon it "+
			"and configure PBM again", pbmReasonDetail(ref, pbmConfigureKind, params))
	})

	t.Run("a refused cleanup fails the check, after riding out a pmm-agent that is not connected", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), readCheck(run.op.DeadlineAt, nil, "", ""))
		cleanup := run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken, 1, 2)
		run.backup.On("dispatchHostStep", mock.Anything, cleanup).Return(notConnected(1), nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Check.Cleanup.Outcome)

		run.backup.On("dispatchHostStep", mock.Anything, cleanup).
			Return(&extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}, nil).Once()
		run.dispatched(run.fsRemoval(key, 0, 1), "l1")
		run.dispatched(run.fsRemoval(key, 2, 2), "l2")
		run.probe(t, db, key)
		run.observed("l1", hostStepObserveOk, nil)
		run.observed("l2", hostStepObserveOk, nil)
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, "privilege", ref.Reason)
		assert.Equal(t, "on node-b, pmm-agent cannot run the step as root, so the storage directory could not be checked there; "+
			"resume to check again once that is fixed", pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("a resume first sends the cleanups again that failed in the attempt before, whatever comes of them", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := readCheck(run.op.DeadlineAt, nil, pbmReasonStorageCheckTimedOut, pbmReasonStorageCheckTimedOut)
		stored.Check.Cleanup.SubmissionID = "c"
		stored.Check.Cleanup.Outcome, stored.Check.Cleanup.Reason = pbmFsCheckFailed, pbmReasonStorageCheckTimedOut
		stored.Check.Removals = []pbmFsCheckMember{
			{MemberIndex: 1, SubmissionID: "l0", Outcome: pbmFsCheckFailed, Reason: pbmReasonStorageCheckTimedOut},
			{MemberIndex: 0, Number: 1, SubmissionID: "l1", Outcome: pbmFsCheckOk},
			{MemberIndex: 2, Number: 2, Outcome: pbmFsCheckFailed, Reason: hostStepRefusalTargetUnavailable},
		}
		plan := run.runPlan(-1, pbmFsCheckStep)
		run.step(t, db, plan, stored)
		key := run.nextAttempt(t, db, plan)
		var sent []string
		again := func(member, number int, resp *extensionsHostStepResponse, err error) {
			req := run.fsRemoval(key, member, number)
			req.IdempotencyKey = strings.Replace(req.IdempotencyKey, "_last/", "_again/", 1)
			run.backup.On("dispatchHostStep", mock.Anything, req).Run(func(args mock.Arguments) {
				deadline, ok := args.Get(0).(context.Context).Deadline()
				assert.True(t, ok, "a new attempt waits only a bounded time")
				assert.LessOrEqual(t, time.Until(deadline), pbmFsCheckResendLimit)
				sent = append(sent, req.Target)
			}).Return(resp, err).Once()
		}
		again(1, 0, nil, errors.New("no answer"))
		again(2, 2, accepted("a2"), nil)
		write := run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)
		run.backup.On("dispatchHostStep", mock.Anything, write).Run(func(mock.Arguments) {
			sent = append(sent, "write")
		}).Return(accepted("w"), nil).Once()
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, firstCheckID, ref.Check.CheckID)
		assert.Empty(t, ref.Check.Removals, "the new attempt does not wait for them")
		members := pbmParamsOf(run.op).Members
		assert.Equal(t, []string{members[1].ExecutorHost, members[2].ExecutorHost, "write"}, sent)

		run.observed("w", hostStepObserveInFlight, nil)
		run.probe(t, db, key)
	})

	t.Run("a new attempt starts although the check before it cannot be decoded", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		logger, hook := logrustest.NewNullLogger()
		run.executor.l = logrus.NewEntry(logger)
		plan := run.runPlan(-1, pbmFsCheckStep)
		run.step(t, db, plan, map[string]int{"check": 5})
		key := run.nextAttempt(t, db, plan)
		run.dispatched(run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken), "w")
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, "w", ref.Check.Write.SubmissionID)
		assertPreviousCheckUnread(t, hook, run.op.ID, "failed to decode the previous check: "+
			"json: cannot unmarshal number into Go struct field pbmStepRef.check of type om.pbmFsCheck")
	})

	t.Run("a previous check that cannot be read is only logged", func(t *testing.T) {
		sqlDB, sqlMock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			assert.NoError(t, sqlDB.Close())
			assert.NoError(t, sqlMock.ExpectationsWereMet())
		})
		sqlMock.ExpectQuery("SELECT result FROM om_operation_steps").WithArgs("op-1", pbmFsCheckStep).WillReturnError(errors.New("connection lost"))
		sqlMock.ExpectClose()
		logger, hook := logrustest.NewNullLogger()
		executor := &pbmStepExecutor{
			db: reform.NewDB(sqlDB, postgresql.Dialect, nil), op: &models.OmOperation{ID: "op-1"}, l: logrus.NewEntry(logger),
		}
		executor.resendFsCheckRemovals(t.Context(), "key", 3, pbmParams{})
		assertPreviousCheckUnread(t, hook, "op-1", "failed to read the previous check: connection lost")
	})

	t.Run("only failed cleanups of an attempt that wrote are sent again", func(t *testing.T) {
		failed, ok := pbmFsCheckMember{MemberIndex: 1, Outcome: pbmFsCheckFailed}, pbmFsCheckMember{MemberIndex: 1, Outcome: pbmFsCheckOk}
		reader := pbmFsCheckMember{MemberIndex: 0, Number: 1, SubmissionID: "l", Outcome: pbmFsCheckFailed, Reason: pbmReasonStepLost}
		sent := pbmFsCheckMember{MemberIndex: 1, SubmissionID: "w"}
		for name, tc := range map[string]struct {
			check pbmFsCheck
			want  []pbmFsCheckMember
		}{
			"the write was refused":         {check: pbmFsCheck{Cleanup: failed}},
			"all is clean":                  {check: pbmFsCheck{Write: sent, Cleanup: ok}},
			"the writer's was refused":      {check: pbmFsCheck{Write: sent, Cleanup: failed}, want: []pbmFsCheckMember{{MemberIndex: 1}}},
			"the writer's last one was not": {check: pbmFsCheck{Write: sent, Cleanup: failed, Removals: []pbmFsCheckMember{ok}}},
			"a reader's failed": {
				check: pbmFsCheck{Write: sent, Cleanup: ok, Removals: []pbmFsCheckMember{reader}},
				want:  []pbmFsCheckMember{{MemberIndex: 0, Number: 1}},
			},
		} {
			assert.Equal(t, tc.want, tc.check.failedRemovals(), name)
		}
	})

	t.Run("a resume restarts an attempt still running, once it is cleaned up", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		stored := storedCheck(new(run.op.DeadlineAt.Add(-time.Hour)))
		stored.Check.Reads[0].SubmissionID = "r0"
		stored.Check.LostSince = new(time.Now().UTC().Add(-time.Minute))
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), stored)
		run.observed("w", hostStepObserveOk, nil)
		run.observed("r0", hostStepObserveInFlight, nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.True(t, ref.Check.Restart, "the resume re-stamped the deadline")
		assert.Empty(t, ref.Check.Reads[1].SubmissionID, "a restarting attempt sends no more reads")

		run.observed("r0", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckCleanup, storedCheckID, storedCheckToken, 1)).
			Return(accepted("c"), nil).Once()
		run.probe(t, db, key)
		run.observed("c", hostStepObserveOk, nil)
		run.dispatched(run.fsRemoval(key, 0, 1), "l1")
		run.probe(t, db, key)
		run.observed("l1", hostStepObserveOk, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.fsStep(key, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)).
			Return(accepted("w2"), nil).Once()
		result, ref = run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, firstCheckID, ref.Check.CheckID, "the new attempt has an id and token of its own")
		assert.Equal(t, firstCheckToken, ref.Check.Token)
		assert.False(t, ref.Check.Restart)
		assert.Nil(t, ref.Check.LostSince, "a resumed check waits out a lost step for a window of its own")
		assert.Equal(t, run.op.DeadlineAt, ref.Check.DeadlineAt)
	})

	t.Run("an error keeps the check, and the next probe sends the same request", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, true)
		key := run.step(t, db, run.runPlan(-1, pbmFsCheckStep), storedCheck(run.op.DeadlineAt))
		run.backup.On("observeHostStep", mock.Anything, "w").Return(nil, errors.New("extensions unavailable")).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, pbmFsCheckStep), key)
		require.EqualError(t, err, "extensions unavailable")

		run.observed("w", hostStepObserveOk, nil)
		read0 := run.fsStep(key, 0, pbmHostStepFsCheckRead, storedCheckID, storedCheckToken)
		read2 := run.fsStep(key, 2, pbmHostStepFsCheckRead, storedCheckID, storedCheckToken)
		run.backup.On("dispatchHostStep", mock.Anything, read0).Return(nil, errors.New("extensions unavailable")).Once()
		run.backup.On("dispatchHostStep", mock.Anything, read2).Return(nil, errors.New("extensions timed out")).Once()
		_, _, err = run.executor.Run(t.Context(), run.runPlan(-1, pbmFsCheckStep), key)
		require.EqualError(t, err, "extensions unavailable\nextensions timed out", "each member is advanced, whatever another's error")

		run.backup.On("dispatchHostStep", mock.Anything, read0).Return(nil, errors.New("extensions unavailable")).Once()
		run.backup.On("dispatchHostStep", mock.Anything, read2).Return(accepted("r2"), nil).Once()
		_, _, err = run.executor.Run(t.Context(), run.runPlan(-1, pbmFsCheckStep), key)
		require.EqualError(t, err, "extensions unavailable")
		var stored []byte
		require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
		kept := decodeStepRef(t, stored).Check
		assert.Equal(t, pbmFsCheckOk, kept.Write.Outcome, "the write's outcome is kept, so it is not read again")
		assert.Equal(t, "r2", kept.Reads[1].SubmissionID, "what was submitted is kept despite the other read's error")

		run.backup.On("dispatchHostStep", mock.Anything, read0).Return(accepted("r0"), nil).Once()
		run.observed("r2", hostStepObserveInFlight, nil)
		result, ref := run.probe(t, db, key)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, "r0", ref.Check.Reads[0].SubmissionID)
	})

	t.Run("refuses what it cannot run", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		plan := run.runPlan(-1, pbmFsCheckStep)
		key := run.step(t, db, plan, nil)
		prefix := "pbm.configure " + run.op.ID + ": "

		run.executor.random = strings.NewReader("short")
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, prefix+"failed to read random bytes: unexpected EOF")

		params := pbmParamsOf(run.op)
		stored := storedCheck(run.op.DeadlineAt)
		stored.Check.Write = pbmFsCheckMember{MemberIndex: 7}
		storeResult(t, db, key, encodeJSON(stored))
		_, _, err = run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, prefix+"no sealed member 7 to check the storage directory on")

		storeResult(t, db, key, nil)
		params.Members = nil
		run.executor.op.Params = encodeJSON(params)
		_, _, err = run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, prefix+"no member to check the storage directory from")
	})
}

func TestPbmFsCheckTexts(t *testing.T) {
	params := pbmParams{Members: []pbmMember{{Host: "node-a"}, {Host: "node-b"}}}
	for reason, text := range map[string]string{
		pbmReasonAgentNotRunning: "pbm-agent is not running as its service sets (the unit is not active and running, its main " +
			"process is not /usr/bin/pbm-agent or could not be read, or that process runs with other users, groups, umask or " +
			"capabilities than the unit and the account database give, as after a change without a restart), so the storage " +
			"directory could not be checked; starting or restarting pbm-agent on that member may fix it, then resume",
		pbmReasonAgentContextUnsupported: "pbm-agent's service sees another directory at the storage path than the host does, or " +
			"none (as PrivateTmp or a bind mount can make it), a link on the storage path could not be read or followed, its " +
			"unit sets what the check cannot reproduce (a dynamic user, its own user namespace, a root directory or image, " +
			"ambient capabilities, or for root fewer capabilities or secure bits), or the unit or its user could not be " +
			"looked up; use a storage path the host and the service see the same and whose links pbm-agent's user can " +
			"follow, remove that setting from the service, or make its user and groups resolve, then resume",
		pbmReasonStorageDirMissing: "pbm-agent's user does not find the storage directory (it is missing, is not a " +
			"directory, or a parent directory bars that user); create or mount it there, then resume",
		pbmReasonStorageDirNotWritable: "pbm-agent's user cannot create and remove a file in the storage directory (a " +
			"read-only mount, its mode or owner, or a full disk); let that user write there, then resume",
		pbmReasonStorageMarkerExists: "something already had the name of the check's file or directory in the storage " +
			"directory and was left in place; resume to check again under a new name",
		pbmReasonStorageNotShared: "the file written on node-b did not appear in the storage directory, so those members do " +
			"not seem to share node-b's directory (a mount that caches directories for over 60 s, as acdirmax or actimeo " +
			"can set, can cause this too); mount the directory node-b uses at that path on them, then resume",
		pbmReasonStorageNotReadable: "pbm-agent's user sees the file written on node-b but cannot read it, so the backup " +
			"agents could not read each other's backups; run pbm-agent with the same uid and gid on every member and a " +
			"umask that lets the others read its files, then resume",
		pbmReasonStorageCheckFailed: "the check could not run as pbm-agent's user, or pbm-agent restarted during it; resume to " +
			"check again",
		"privilege": "pmm-agent cannot run the step as root, so the storage directory could not be checked there; resume " +
			"to check again once that is fixed",
		"no_tmpfs": "the member has no tmpfs at /run for the step's temporary files, so the storage directory could not be " +
			"checked there; resume to check again once that is fixed",
		pbmReasonStorageOwnerMismatch: "the storage sees pbm-agent there and on node-b as different users, so one cannot " +
			"write in the directories the other creates for backups; run pbm-agent with the same numeric user id on every " +
			"member, or have the storage server map all users to one, give the directories already in the storage to that user, " +
			"then resume",
		pbmReasonStorageCheckTimedOut: "the storage directory did not answer in time, as when the server of a network mount " +
			"is down or slow; make it answer there, then resume",
		"no_outcome": "the check ended without a result: pmm-agent may have stopped on that member, or its storage directory " +
			"did not answer; check that pmm-agent runs there and that the directory can be listed, then resume",
		pbmFsCheckFailed: "the check step failed or timed out, so the storage directory could not be checked there; resume " +
			"to check again once that is fixed",
	} {
		check := pbmFsCheck{
			Write: pbmFsCheckMember{MemberIndex: 1, Outcome: pbmFsCheckOk},
			Reads: []pbmFsCheckMember{{MemberIndex: 0, Outcome: pbmFsCheckFailed, Reason: reason}},
		}
		assert.Equal(t, "on node-a, "+text, pbmFsCheckDetail(check, params), reason)
		assert.Equal(t, reason, check.reason())
	}
	assert.Equal(t, "a member", pbmFsCheckHost(params, 2))
}

func TestPbmConfigureFsPlan(t *testing.T) {
	t.Parallel()
	t.Run("a filesystem configure seals the directory as set and checks it before the apply", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: fsStorageProto})
		params := pbmParamsOf(op)
		assert.Equal(t, "/mnt/pbm", params.Configure.StorageDirectory)
		rendered, _ := pbmLeaf(params.Configure.Desired.Document, "storage.filesystem.path").(string)
		assert.True(t, strings.HasPrefix(rendered, "/mnt/pbm/"), "PBM's own directory, which it creates, is under the one set")
		steps := make([]string, 0, 4)
		for _, plan := range pbmConfigureSteps(op) {
			steps = append(steps, plan.Step)
		}
		assert.Equal(t, []string{pbmVerifyStep, pbmFsCheckStep, pbmConfigApplyStep, pbmRefreshStep}, steps)
		plan, err := f.svc.GetBackupConfigurePlan(callerContext(t), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{pbmImpactFsCheck, pbmImpactCheck}, plan.Impact)
	})

	t.Run("a filesystem configure is refused while a monitored member has no PBM installed by PMM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		_, err := db.Exec("UPDATE om_owned_items SET state = 'removed' WHERE member_id = $1", f.memberIDs[1])
		require.NoError(t, err)
		_, err = f.svc.UpdateBackupStorage(callerContext(t), &omv1.UpdateBackupStorageRequest{
			ClusterId: &f.clusterID, Storage: fsStorageProto,
		})
		assertStatus(t, err, codes.FailedPrecondition, "PMM did not install PBM on node-b, so it cannot check that a "+
			"backup agent there sees the shared directory a filesystem storage needs; if that server has left the replica "+
			"set, remove its service from PMM, otherwise uninstall PBM from this cluster through PMM, remove any pbm-agent "+
			"there that PMM did not install, and install PBM again; then try again")
		assert.Zero(t, countConfigures(t, db))

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		assert.NotContains(t, string(op.Params), "storage_directory", "an S3 storage needs no shared directory")
	})

	t.Run("a filesystem configure leaves out a member whose service was removed from PMM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		_, err := db.Exec("UPDATE om_owned_items SET state = 'removed' WHERE member_id = $1", f.memberIDs[1])
		require.NoError(t, err)
		var serviceID string
		require.NoError(t, db.QueryRow("SELECT service_id FROM om_cluster_members WHERE id = $1", f.memberIDs[1]).Scan(&serviceID))
		require.NoError(t, models.RemoveService(db.Querier, serviceID, models.RemoveCascade))

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: fsStorageProto})
		params := pbmParamsOf(op)
		assert.Equal(t, "/mnt/pbm", params.Configure.StorageDirectory)
		require.Len(t, params.Members, 1, "the verify step judges a member PMM does not monitor by PBM's agents")
		assert.Equal(t, f.memberIDs[0], params.Members[0].MemberID)
	})

	t.Run("an S3 configure seals no directory and plans no check", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f := newConfigureFixture(t, db, defaultPBMVersion)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		assert.NotContains(t, string(op.Params), "storage_directory")
		steps := make([]string, 0, 4)
		for _, plan := range pbmConfigureSteps(op) {
			steps = append(steps, plan.Step)
		}
		assert.Equal(t, []string{pbmVerifyStep, pbmConfigApplyStep, pbmRefreshStep}, steps)
	})
}

func TestPbmConfigureReopenRepeatsTheFsCheck(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	verify, check, apply := run.runPlan(-1, pbmVerifyStep), run.runPlan(-1, pbmFsCheckStep), run.runPlan(-1, pbmConfigApplyStep)
	insertStepResult(t, db, run.op, pbmFsCheckStep, models.OmStepSucceeded, pbmStepRef{})

	keys, err := pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Equal(t, []StepKey{verify.stepKey(), check.stepKey()}, keys,
		"an apply that never ran runs after a check of its own, on a fresh read of PBM's agents")

	applyID := insertStepResult(t, db, run.op, pbmConfigApplyStep, models.OmStepFailed, pbmStepRef{SubmissionID: "sub-1"})
	keys, err = pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Equal(t, []StepKey{verify.stepKey(), check.stepKey()}, keys, "a failed apply runs again after a check of its own")

	_, err = db.Exec("UPDATE om_operation_steps SET status = $1 WHERE id = $2", models.OmStepSucceeded, applyID)
	require.NoError(t, err)
	refreshID := insertStepResult(t, db, run.op, pbmRefreshStep, models.OmStepFailed, pbmStepRef{Reason: pbmReasonResyncNotFinished})
	keys, err = pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Empty(t, keys, "a resume that does not apply again does not check again")

	_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE id = $2", `{"reason":"storage_unreachable"}`, refreshID)
	require.NoError(t, err)
	keys, err = pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Equal(t, []StepKey{verify.stepKey(), check.stepKey(), apply.stepKey()}, keys)

	_, err = pbmLatestStepSucceeded(closedOmDB(t).Querier, run.op, pbmConfigApplyStep)
	require.EqualError(t, err, fmt.Sprintf("pbm.configure %s: failed to read the pbm_config_apply step: sql: database is closed", run.op.ID))
}

func TestPbmConfigureReopenOfAnS3Configure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newConfigureRun(t, db, canarySecretAccessKey)
	insertStepResult(t, db, run.op, pbmConfigApplyStep, models.OmStepFailed, pbmStepRef{SubmissionID: "sub-1"})
	keys, err := pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Empty(t, keys, "an S3 configure reads PBM's agents again only when its own verify failed")

	insertStepResult(t, db, run.op, pbmRefreshStep, models.OmStepFailed, pbmStepRef{Reason: pbmReasonStorageUnreachable})
	keys, err = pbmConfigureReopenOnResume(db.Querier, run.op)
	require.NoError(t, err)
	assert.Equal(t, []StepKey{run.runPlan(-1, pbmConfigApplyStep).stepKey()}, keys)
}

func TestPbmConfigureResumeRepeatsTheFsCheck(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	kind := PbmConfigureKind(run.reg)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	verify, check, apply := run.runPlan(-1, pbmVerifyStep), run.runPlan(-1, pbmFsCheckStep), run.runPlan(-1, pbmConfigApplyStep)
	run.step(t, db, verify, nil)
	run.step(t, db, check, storedCheck(run.op.DeadlineAt))
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)
	run.step(t, db, apply, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 0, Targets: []int{1, 0}, Dispatch: 1, Reason: pbmReasonPbmBusy})
	_, err = db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE step = $2", models.OmStepFailed, pbmConfigApplyStep)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_operations SET status = 'failed', error_code = 'failed' WHERE id = $1", run.op.ID)
	require.NoError(t, err)

	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)

	run.verifyAgain(t, db, kind, verify.idempotencyKey(run.op.ID, 2), epoch)
	checkKey := check.idempotencyKey(run.op.ID, 2)
	dispatched := func(req extensionsPbmHostStepRequest, submissionID string) {
		req.Epoch = epoch
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted(submissionID), nil).Once()
	}
	dispatched(run.fsStep(checkKey, 0, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken), "w")
	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome, "the resumed check writes from the member the apply is sealed to")

	run.observed("w", hostStepObserveOk, nil)
	dispatched(run.fsStep(checkKey, 1, pbmHostStepFsCheckRead, firstCheckID, firstCheckToken), "r")
	_, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	run.observed("r", hostStepObserveOk, nil)
	dispatched(run.fsStep(checkKey, 0, pbmHostStepFsCheckCleanup, firstCheckID, firstCheckToken, 1), "c")
	_, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	run.observed("c", hostStepObserveOk, nil)
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)

	document := run.document()
	req := run.hostStep(apply.idempotencyKey(run.op.ID, 2)+"/0", 0, pbmHostStepConfigApply,
		extensionsPbmHostStepParams{OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true}, &document)
	req.Epoch = epoch
	run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-2"), nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome, "the apply goes again to its sealed member only after the new check ended")

	var attempts []string
	rows, err := db.Query("SELECT step, attempt, status, COALESCE(result->'check'->>'check_id', '') FROM om_operation_steps "+
		"WHERE operation_id = $1 AND step <> $2 ORDER BY step, attempt", run.op.ID, pbmVerifyStep)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var step, stepStatus, checkID string
		var attempt int
		require.NoError(t, rows.Scan(&step, &attempt, &stepStatus, &checkID))
		attempts = append(attempts, strings.TrimSpace(fmt.Sprintf("%s/%d %s %s", step, attempt, stepStatus, checkID)))
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{
		pbmConfigApplyStep + "/1 failed",
		pbmConfigApplyStep + "/2 unknown",
		pbmFsCheckStep + "/1 succeeded " + storedCheckID,
		pbmFsCheckStep + "/2 succeeded " + firstCheckID,
	}, attempts, "the old check keeps its record and is never reused")
}

func TestPbmConfigureFailedFsCheckSkipsTheApply(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	kind := PbmConfigureKind(run.reg)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	run.step(t, db, run.runPlan(-1, pbmVerifyStep), nil)
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)
	write := run.fsStep(run.runPlan(-1, pbmFsCheckStep).idempotencyKey(run.op.ID, 1), 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken)
	write.Epoch = epoch
	run.backup.On("dispatchHostStep", mock.Anything, write).
		Return(&extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}}, nil).Once()

	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)
	assert.Equal(t, []string{fmt.Sprintf("%s/1 failed %d", pbmFsCheckStep, epoch), pbmVerifyStep + "/1 succeeded 3"},
		attemptStatuses(t, db, run.op.ID), "the apply is never dispatched after a failed check")
}

func TestPbmConfigureResumeAfterALeaderChange(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	kind := PbmConfigureKind(run.reg)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	acquireLease(t, db.Querier, "earlier-driver")
	stale := acquireLease(t, db.Querier, "deposed-driver")
	require.Equal(t, int64(3), stale, "the deposed driver is the leader that stamped the steps")
	verify, check, apply := run.runPlan(-1, pbmVerifyStep), run.runPlan(-1, pbmFsCheckStep), run.runPlan(-1, pbmConfigApplyStep)
	run.step(t, db, verify, nil)
	run.step(t, db, check, storedCheck(run.op.DeadlineAt))
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)
	run.step(t, db, apply, nil)
	_, err = db.Exec("UPDATE om_operations SET status = 'failed', error_code = $1 WHERE id = $2", reasonOperationTimedOut, run.op.ID)
	require.NoError(t, err)
	epoch := acquireLease(t, db.Querier, "driver")

	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	var applyEpoch int64
	require.NoError(t, db.QueryRow("SELECT epoch FROM om_operation_steps WHERE idempotency_key = $1",
		apply.idempotencyKey(run.op.ID, 1)).Scan(&applyEpoch))
	assert.Equal(t, epoch, applyEpoch, "the resume stamps the apply still in flight with the new leader's epoch")

	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, stale)
	require.NoError(t, err)
	assert.Equal(t, RunFenced, outcome, "the deposed driver sends nothing")

	run.verifyAgain(t, db, kind, verify.idempotencyKey(run.op.ID, 2), epoch)
	checkKey := check.idempotencyKey(run.op.ID, 2)
	dispatched := func(req extensionsPbmHostStepRequest, submissionID string) {
		req.Epoch = epoch
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted(submissionID), nil).Once()
	}
	dispatched(run.fsStep(checkKey, 1, pbmHostStepFsCheckWrite, firstCheckID, firstCheckToken), "w")
	_, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	run.observed("w", hostStepObserveOk, nil)
	dispatched(run.fsStep(checkKey, 0, pbmHostStepFsCheckRead, firstCheckID, firstCheckToken), "r")
	_, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	run.observed("r", hostStepObserveOk, nil)
	dispatched(run.fsStep(checkKey, 1, pbmHostStepFsCheckCleanup, firstCheckID, firstCheckToken, 1), "c")
	_, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	run.observed("c", hostStepObserveOk, nil)
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)

	document := run.document()
	req := run.hostStep(apply.idempotencyKey(run.op.ID, 1)+"/0", 1, pbmHostStepConfigApply,
		extensionsPbmHostStepParams{OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true}, &document)
	req.Epoch = epoch
	run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-1"), nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome, "the apply is sent again under its own key with the new leader's epoch")
}

func TestPbmConfigureResumeAfterAnAgentCheck(t *testing.T) {
	t.Parallel()
	// failedAt fails the configure at the step with the reference, after a succeeded verify for a later step, and resumes it.
	failedAt := func(t *testing.T, db *reform.DB, run configureRun, kind OperationKind, step string, ref pbmStepRef) {
		t.Helper()
		require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
		if step != pbmVerifyStep {
			run.step(t, db, run.runPlan(-1, pbmVerifyStep), nil)
			_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2",
				models.OmStepSucceeded, run.op.ID)
			require.NoError(t, err)
		}
		run.step(t, db, run.runPlan(-1, step), ref)
		_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2 AND step = $3",
			models.OmStepFailed, run.op.ID, step)
		require.NoError(t, err)
		_, err = db.Exec("UPDATE om_operations SET status = 'failed', error_code = 'failed', params = $1 WHERE id = $2",
			run.op.Params, run.op.ID)
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, run.op.ID)
		require.NoError(t, err)
		resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
		require.NoError(t, err)
		require.True(t, resumed)
		run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
		require.NoError(t, err)
	}
	read := func(run configureRun, key string, member int, epoch int64, submissionID string, agents ...pbmAgent) {
		req := run.hostStep(key, member, pbmHostStepAgents, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)
		req.Epoch = epoch
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted(submissionID), nil).Once()
		run.backup.On("observeHostStep", mock.Anything, submissionID).Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: agents},
		}, nil).Once()
	}

	t.Run("storage_agent_unmatched: a resume passes once the metrics name the members", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		kind := PbmConfigureKind(run.reg)
		epoch := acquireLease(t, db.Querier, "driver")
		failedAt(t, db, run, kind, pbmVerifyStep, pbmStepRef{
			SubmissionID: "sub-1", Reason: pbmReasonStorageAgentUnmatched, Nodes: []string{"mongo-a:27018", "mongo-b:27018"},
		})
		params := pbmParamsOf(run.op)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			params.Members[0].ServiceID: {fieldEndpoint: "mongo-a:27018"}, params.Members[1].ServiceID: {fieldEndpoint: "mongo-b:27018"},
		}}
		read(run, run.runPlan(-1, pbmVerifyStep).idempotencyKey(run.op.ID, 2)+"/0", 0, epoch, "v", upAgent("mongo-a:27018"), upAgent("mongo-b:27018"))
		for _, want := range []RunOutcome{RunStepPending, RunStepSucceeded} {
			outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			require.Equal(t, want, outcome)
		}
	})

	t.Run("storage_members_unchecked from the verify: a resume fails again on the stopped agent's record", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		kind := PbmConfigureKind(run.reg)
		epoch := acquireLease(t, db.Querier, "driver")
		failedAt(t, db, run, kind, pbmVerifyStep, pbmStepRef{
			SubmissionID: "sub-1", Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-x:27018"},
		})
		key := run.runPlan(-1, pbmVerifyStep).idempotencyKey(run.op.ID, 2)
		stopped := upAgent("node-x:27018")
		stopped.HeartbeatAge = 120
		read(run, key+"/0", 0, epoch, "v", upAgent("node-a:27018"), upAgent("node-b:27018"), stopped)
		outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
		require.NoError(t, err)
		require.Equal(t, RunStepPending, outcome)
		_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2",
			encodeJSON(pbmStepRef{SubmissionID: "v", Dispatch: 14, Reads: pbmVerifyMaxReads - 1}), key)
		require.NoError(t, err)

		outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
		require.NoError(t, err)
		assert.Equal(t, RunStepFailed, outcome, "the agent stopped after the operation began, so its record still counts")
		var result []byte
		require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&result))
		assert.Equal(t, pbmReasonAgentStale, decodeStepRef(t, result).Reason)
	})

	t.Run("storage_members_unchecked from the check: a resume fails again on the same sealed members", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		kind := PbmConfigureKind(run.reg)
		epoch := acquireLease(t, db.Querier, "driver")
		params := pbmParamsOf(run.op)
		params.Members[0].HostStep = false
		run.op.Params = encodeJSON(params)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			params.Members[1].ServiceID: {fieldEndpoint: "node-b:27018"},
		}}
		failedAt(t, db, run, kind, pbmFsCheckStep, pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-a"}})
		read(run, run.runPlan(-1, pbmVerifyStep).idempotencyKey(run.op.ID, 2)+"/0", 1, epoch, "v", upAgent("node-b:27018"))
		for _, want := range []RunOutcome{RunStepPending, RunStepSucceeded, RunStepFailed} {
			outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			require.Equal(t, want, outcome)
		}
		var result []byte
		require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1",
			run.runPlan(-1, pbmFsCheckStep).idempotencyKey(run.op.ID, 2)).Scan(&result))
		assert.Equal(t, pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-a"}}, decodeStepRef(t, result))
	})
}

func TestPbmFsCheckFailureCause(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newFsConfigureRun(t, db, false)
	ref := storedCheck(run.op.DeadlineAt)
	ref.Check.Reads = []pbmFsCheckMember{{MemberIndex: 0, Outcome: pbmFsCheckFailed, Reason: pbmReasonStorageNotReadable}}
	ref.Check.Write.Outcome, ref.Check.Cleanup.Outcome = pbmFsCheckOk, pbmFsCheckOk
	ref.Reason = pbmReasonStorageNotReadable
	insertStepResult(t, db, run.op, pbmFsCheckStep, models.OmStepFailed, ref)
	run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(string(StepResultFailed))

	cause := pbmFailureOf(db.Querier, run.executor.l, run.op)
	assert.Equal(t, pbmReasonStorageNotReadable, cause.reason)
	require.NotNil(t, cause.detail)
	assert.Equal(t, "on node-a, pbm-agent's user sees the file written on node-b but cannot read it, so the backup agents "+
		"could not read each other's backups; run pbm-agent with the same uid and gid on every member and a umask that lets "+
		"the others read its files, then resume", *cause.detail)
	assert.Nil(t, cause.host, "the text names the members; the step runs on the replica set")
}

func TestPbmUncheckedMembersFailureCause(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		step   string
		ref    pbmStepRef
		detail string
	}{
		pbmReasonStorageMembersUnchecked: {
			step: pbmVerifyStep,
			ref:  pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-x:27018"}},
			detail: "no step of this configure reaches node-x:27018, so PMM cannot check that a backup agent there sees the " +
				"shared storage directory; abandon this operation, then stop the backup agent there or remove that member " +
				"from the replica set, and configure PBM again",
		},
		pbmReasonStorageAgentUnmatched: {
			step: pbmVerifyStep,
			ref:  pbmStepRef{Reason: pbmReasonStorageAgentUnmatched, Nodes: []string{"mongo-a:27018", "mongo-b:27018"}},
			detail: "PMM could not match the backup agent on mongo-a:27018, mongo-b:27018 to a member it checks, as its " +
				"exporter metrics do not give every data-bearing member's name in the replica set; check that PMM's MongoDB " +
				"exporter reports from every data-bearing member, then resume",
		},
		pbmReasonStorageDirectoryNotSealed: {
			step:   pbmFsCheckStep,
			ref:    pbmStepRef{Reason: pbmReasonStorageDirectoryNotSealed},
			detail: pbmDirectoryNotSealedText,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newFsConfigureRun(t, db, false)
			insertStepResult(t, db, run.op, tc.step, models.OmStepFailed, tc.ref)
			run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(string(StepResultFailed))

			cause := pbmFailureOf(db.Querier, run.executor.l, run.op)
			assert.Equal(t, tc.ref.Reason, cause.reason)
			require.NotNil(t, cause.detail)
			assert.Equal(t, tc.detail, *cause.detail)
		})
	}
}

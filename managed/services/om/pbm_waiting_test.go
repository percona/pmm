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

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func TestGetOperationNamesTheHostsItWaitsFor(t *testing.T) {
	t.Parallel()
	const unread = "PMM has not read the members on node-b yet; check that their pmm-agents are connected"
	for _, kind := range []string{pbmConfigureKind, backupRunKind} {
		t.Run("a member that no check scan of "+kind+" has read", func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, kind)
			svc := &Service{db: db, l: logrus.WithField("test", t.Name())}
			waiting := func() *string {
				resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
				require.NoError(t, err)
				return resp.Operation.WaitingDetail
			}
			_, err := db.Exec("UPDATE om_operations SET status = 'checking', created_at = now() - interval '1 minute' WHERE id = $1", run.op.ID)
			require.NoError(t, err)
			assert.Nil(t, waiting(), "nothing without a reader of the scans")
			svc.pbmFactReader = run.reader
			require.NotNil(t, waiting())
			assert.Equal(t, "No data-bearing member has answered PMM's check yet. If this lasts more than a few minutes, check that their pmm-agents are connected.",
				*waiting(), "no host is named while none of several has answered")
			run.reader.at[run.memberIDs[0]] = time.Now()
			require.NotNil(t, waiting())
			assert.Equal(t, unread, *waiting())

			run.reader.errs = map[string]error{run.memberIDs[1]: errConnectionReset}
			require.NotNil(t, waiting())
			assert.Equal(t, unread, *waiting(), "a failed read keeps the last text")
			svc.waiting = lastReads[operationWait]{}
			assert.Nil(t, waiting(), "an operation is returned also when the scans cannot be read")
			run.reader.errs = nil
			run.reader.at[run.memberIDs[1]] = time.Now()
			assert.Nil(t, waiting(), "every member is read")
			run.reader.at[run.memberIDs[1]] = time.Time{}
			_, err = db.Exec("UPDATE om_operations SET status = 'running' WHERE id = $1", run.op.ID)
			require.NoError(t, err)
			assert.Nil(t, waiting(), "a running operation is past its check")
		})
	}

	t.Run("the only member of a cluster", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmConfigureKind)
		params := pbmParamsOf(run.op)
		params.Members = params.Members[1:]
		_, err := db.Exec("UPDATE om_operations SET status = 'checking', created_at = now() - interval '1 minute', params = $1 WHERE id = $2",
			encodeJSON(params), run.op.ID)
		require.NoError(t, err)
		svc := &Service{db: db, l: logrus.WithField("test", t.Name()), pbmFactReader: run.reader}
		resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
		require.NoError(t, err)
		require.NotNil(t, resp.Operation.WaitingDetail)
		assert.Equal(t, unread, *resp.Operation.WaitingDetail)
	})

	t.Run("a backup agent a configure's refresh waits for", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmConfigureKind)
		svc := &Service{db: db, l: logrus.WithField("test", t.Name())}
		waiting := func() *string {
			resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
			require.NoError(t, err)
			return resp.Operation.WaitingDetail
		}
		assert.Nil(t, waiting(), "no refresh began")
		run.step(t, db, run.runPlan(-1, pbmRefreshStep), pbmStepRef{
			RequestedAt: new(time.Now().Add(-2 * time.Minute)), Nodes: []string{"node-b:27018"},
		})
		require.NotNil(t, waiting())
		assert.Equal(t, "PBM last reported that pbm-agent is not ok on node-b:27018; check that mongod and pbm-agent run there or, if a host is gone for good, "+
			"remove that host from the replica set", *waiting())
		state := &omv1.PbmConfigureState{}
		require.NoError(t, pbmOpenConfigureCause(t.Context(), db.Querier, svc.l, nil, run.op, state))
		assert.Equal(t, pbmReasonAgentsNotOk, state.Reason)
		assert.Equal(t, *waiting(), state.Detail)

		_, err := db.Exec("UPDATE om_operation_steps SET status = 'failed' WHERE operation_id = $1", run.op.ID)
		require.NoError(t, err)
		assert.Nil(t, waiting(), "a refresh that ended waits for nothing")
	})
}

func TestTheLastReadOutlivesAFailedOne(t *testing.T) {
	t.Parallel()
	var texts lastReads[string]
	now := time.Now()
	assert.Equal(t, "own", texts.settle("op-1", "own", false, errConnectionReset, now), "nothing is kept yet")
	assert.Equal(t, "first", texts.settle("op-1", "first", false, nil, now))
	assert.Equal(t, "first", texts.settle("op-1", "own", false, errConnectionReset, now.Add(lastReadKept-time.Second)))
	assert.Empty(t, texts.settle("op-2", "", true, errConnectionReset, now), "another operation's text is not shown")
	assert.Equal(t, "own", texts.settle("op-1", "own", false, errConnectionReset, now.Add(lastReadKept)))
	assert.Empty(t, texts.last)

	texts.settle("op-1", "first", false, nil, now)
	assert.Empty(t, texts.settle("op-1", "", true, nil, now))
	assert.Equal(t, "own", texts.settle("op-1", "own", false, errConnectionReset, now), "a wait that ended is not shown again")
}

func TestStorageKeyChangeResumesOnceALostMemberIsRemoved(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	oldKey := pbmParamsOf(first).Keys.KeyRef
	var name string
	require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.clusterID).Scan(&name))
	answer := func() error {
		_, err := f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: oldKey})
		return err
	}

	_, err := db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE id = $1", f.memberIDs[1])
	require.NoError(t, err)
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	params := pbmParamsOf(op)
	require.Len(t, params.Members, 1)
	require.False(t, pbmAppliesConfig(params), "only the key changes")
	require.NoError(t, f.confirm(t, op))
	putStorageKey(t, db, op, params.Members[0], params.Keys.KeyRef)
	_, err = db.Exec("UPDATE om_operations SET status = 'running', started_at = now() - interval '20 minutes', "+
		"deadline_at = deadline_at - interval '20 minutes' WHERE id = $1", op.ID)
	require.NoError(t, err)
	op, _, err = getOperation(db.Querier, op.ID)
	require.NoError(t, err)

	kind := PbmConfigureKind(f.svc.settingsRegistry)
	require.NoError(t, acquireLocks(db.Querier, op.ID, kind.LockSet(op)))
	acquireLease(t, db.Querier, "earlier-driver")
	epoch := acquireLease(t, db.Querier, "driver")
	require.Equal(t, int64(3), epoch, "the driver is the leader that stamped the steps")
	scans := newMockBackupStateScanner(t)
	executor := &pbmStepExecutor{
		db: db, settings: f.svc.settingsRegistry, scans: scans, reader: reader, op: op, l: logrus.WithField("test", t.Name()),
	}
	run := pbmRun{pbmCluster: f.pbmCluster, op: op}
	plans := kind.Steps(op)
	refresh := plans[len(plans)-1]
	require.Equal(t, pbmRefreshStep, refresh.Step)
	for _, plan := range plans[:len(plans)-1] {
		run.step(t, db, plan, pbmStepRef{})
	}
	_, err = db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() - interval '12 minutes' WHERE operation_id = $2",
		models.OmStepSucceeded, op.ID)
	require.NoError(t, err)

	agent := func(host string, ok bool) map[string]any { return map[string]any{"host": host, "ok": ok} }
	read := func(at time.Time, agents ...any) {
		reader.facts[params.Members[0].MemberID], reader.at[params.Members[0].MemberID] = map[string]any{factPbmHostInstalled: true}, at
		reader.facts[f.clusterID][factPbmClusterAgents], reader.at[f.clusterID] = agents, at
	}
	host := params.Members[0].Host
	started := time.Now().UTC().Add(-time.Minute)
	read(started.Add(time.Second), agent("node-x:27018", true), agent("node-gone:27018", false))
	run.step(t, db, refresh, pbmStepRef{
		RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-pbmSettleWait - time.Second)),
		AppliedAt: new(time.Now().Add(-12 * time.Minute)), Reader: host,
	})
	scans.On("getScanRun", mock.Anything, "scan-1").Return(&scanRun{RunID: "scan-1", Status: scanRunSuccess, StartedAt: started}, nil).Once()
	outcome, err := driveRunning(t.Context(), db, op.ID, kind, executor, epoch)
	require.NoError(t, err)
	require.Equal(t, RunStepFailed, outcome)
	op, _, err = getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	assert.Equal(t, pbmReasonAgentsNotOk, pbmFailureOf(db.Querier, executor.l, op).reason)
	assertStatus(t, answer(), codes.FailedPrecondition, "cluster "+name+" still uses this storage key; apply its backup settings first")

	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	executor.op, _, err = getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	rescan := time.Now().UTC()
	scans.On("startClusterScan", mock.Anything, f.clusterID, scanProfileManaged, refresh.idempotencyKey(op.ID, 2)+"/0", host).
		Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: rescan}, nil).Once()
	scans.On("getScanRun", mock.Anything, "scan-2").
		Run(func(mock.Arguments) { read(rescan.Add(time.Second), agent("node-x:27018", true)) }).
		Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: rescan}, nil).Once()
	for _, want := range []RunOutcome{RunStepSucceeded, RunOperationSucceeded} {
		outcome, err = driveRunning(t.Context(), db, op.ID, kind, executor, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	require.NoError(t, answer(), "the new key is the applied one, and no configure is open")
}

func TestStorageKeyStepSaysWhyTheClusterDidNotAnswer(t *testing.T) {
	t.Parallel()
	for reason, tc := range map[string]struct{ configure, release string }{
		"cluster_unreadable": {
			"PMM could not reach the cluster's primary; check that mongod runs on the members, then resume",
			"PMM could not reach the cluster's primary; check that mongod runs on the members",
		},
		"no_primary": {
			"the replica set has no primary; check that mongod runs on the members, then resume",
			"the replica set has no primary; check that mongod runs on the members",
		},
		"login_failed": {
			"the backup agent's user could not log in to the cluster", "the backup agent's user could not log in to the cluster",
		},
	} {
		ref := pbmStepRef{Reason: reason}
		assert.True(t, pbmKnownReason(reason))
		assert.Equal(t, tc.configure, pbmReasonDetail(ref, pbmConfigureKind, pbmParams{}))
		assert.Equal(t, "The storage key may still be on a host: "+tc.release+". Resume, or abandon this release and start again with the key kept.",
			releaseStepFailure(ref, pbmParams{}))
	}
}

func TestReleaseSaysWhatItsCheckWaitsFor(t *testing.T) {
	t.Parallel()
	const memberUnread = "Cannot remove the storage key yet: a member has not answered. Bring its host back, or cancel this release and " +
		"start again with the key kept."
	type release struct {
		keyRelease

		op  *models.OmOperation
		get func() (*string, []string)
	}
	age := func(t *testing.T, db *reform.DB, r release, ago string) release {
		t.Helper()
		_, err := db.Exec("UPDATE om_operations SET created_at = now() - $1::interval, rescan_requested_at = now() - $1::interval WHERE id = $2", ago, r.op.ID)
		require.NoError(t, err)
		clear(r.reader.at)
		r.get = func() (*string, []string) {
			resp, err := r.svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			return resp.Operation.WaitingDetail, report.UnreadHosts
		}
		return r
	}
	start := func(t *testing.T, keep bool, ago string) (release, *reform.DB) {
		t.Helper()
		db := parallelTestDB(t)
		r := release{keyRelease: newKeyRelease(t, db, models.OmSettingSourceCluster)}
		r.op = r.trigger(t, db, keep)
		return age(t, db, r, ago), db
	}

	t.Run("a member that has not answered is named to administrators only", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, false, "61 seconds")
		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, memberUnread, *waiting)
		assert.Equal(t, []string{"node-b"}, hosts)
	})

	t.Run("holders that have not answered while another member has", func(t *testing.T) {
		t.Parallel()
		r, db := start(t, false, "61 seconds")
		params := releaseParamsOf(r.op)
		params.Keys.Holders = []pbmMember{r.member(1), {MemberID: "gone", Host: "node-c", HostStep: true}}
		params.Members = append(params.Members, releaseMember{MemberID: "gone", Host: "node-c"})
		_, err := db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", encodeJSON(params), r.op.ID)
		require.NoError(t, err)
		_, hosts := r.get()
		assert.Empty(t, hosts, "nobody has answered")

		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, memberUnread, *waiting)
		assert.Equal(t, []string{"node-b", "node-c"}, hosts)
	})

	t.Run("the only holder, also when no member has answered", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		s := release{keyRelease: r, op: r.trigger(t, db, false)}
		require.Len(t, releaseParamsOf(s.op).Keys.Holders, 1)
		require.Len(t, releaseParamsOf(s.op).Members, 2)
		waiting, hosts := age(t, db, s, "61 seconds").get()
		require.NotNil(t, waiting)
		assert.Equal(t, memberUnread, *waiting)
		assert.Equal(t, []string{"node-b"}, hosts)
	})

	t.Run("nothing during the first minute", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, false, "50 seconds")
		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		waiting, hosts := r.get()
		assert.Nil(t, waiting)
		assert.Empty(t, hosts)

		r.reader.errs[r.memberIDs[0]] = errConnectionReset
		op, _, err := getOperation(r.svc.db.Querier, r.op.ID)
		require.NoError(t, err)
		_, err = pbmWaitingOf(t.Context(), r.svc.db.Querier, r.reader, op, time.Now())
		require.NoError(t, err, "the scans are not read")
	})

	t.Run("a check that no member answered names no host", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, false, "61 seconds")
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, "No data-bearing member has answered PMM's check yet. If this lasts more than a few minutes, check that their pmm-agents are connected, or cancel this release and "+
			"start again with the key kept.", *waiting)
		assert.Empty(t, hosts)
	})

	t.Run("a release that waits for no member", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, true, "61 seconds")
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, "PMM is still working out what to do on the hosts. If this lasts, check that PMM Extensions runs.", *waiting)
		assert.Empty(t, hosts)
	})

	t.Run("a failed read keeps the last hosts for a while", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, false, "61 seconds")
		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		_, hosts := r.get()
		require.Equal(t, []string{"node-b"}, hosts)
		r.reader.errs[r.memberIDs[1]] = errConnectionReset
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, memberUnread, *waiting)
		require.Equal(t, []string{"node-b"}, hosts)

		r.svc.unreadHosts.last[r.op.ID] = lastRead[[]string]{value: hosts, at: time.Now().Add(-lastReadKept)}
		_, hosts = r.get()
		assert.Empty(t, hosts)
	})

	t.Run("scans that cannot be read", func(t *testing.T) {
		t.Parallel()
		r, _ := start(t, false, "61 seconds")
		r.reader.errs[r.memberIDs[0]] = errConnectionReset
		waiting, hosts := r.get()
		require.NotNil(t, waiting)
		assert.Equal(t, "PMM cannot find out yet what this release has to do on the hosts, and keeps trying. Check that PMM Extensions "+
			"runs and that PMM Server can reach it.", *waiting)
		assert.Empty(t, hosts)
	})

	t.Run("a release that is past its check", func(t *testing.T) {
		t.Parallel()
		r, db := start(t, false, "61 seconds")
		_, err := db.Exec("UPDATE om_operations SET status = 'awaiting_confirmation' WHERE id = $1", r.op.ID)
		require.NoError(t, err)
		waiting, hosts := r.get()
		assert.Nil(t, waiting)
		assert.Empty(t, hosts)
	})
}

func TestCheckThatRanOutOfTimeSaysWhatItWaitedFor(t *testing.T) {
	t.Parallel()
	expire := func(t *testing.T, svc *Service, opID string) *omv1.Operation {
		t.Helper()
		_, err := svc.db.Exec("UPDATE om_operations SET status = 'checking', created_at = now() - interval '31 minutes', "+
			"rescan_requested_at = NULL, started_at = NULL, deadline_at = now() - interval '1 second' WHERE id = $1", opID)
		require.NoError(t, err)
		runner := NewRunner(svc.db, svc.l, NewOperationRegistry(), nil, nil, nil, nil).WithWaits(svc.waitingFor)
		epoch, err := runner.renewLease(t.Context())
		require.NoError(t, err)
		runner.failExpired(t.Context(), epoch)
		resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: opID})
		require.NoError(t, err)
		assert.Equal(t, string(models.OmOperationFailed), resp.Operation.Status)
		assert.Nil(t, resp.Operation.WaitingDetail)
		require.NotNil(t, resp.Operation.ErrorDetail)
		return resp.Operation
	}

	const unread = "the check did not end in time: PMM could not read the members on node-b; check that their pmm-agents are connected, then try again"
	for kind, prefix := range map[string]string{
		pbmConfigureKind: "", backupRunKind: "", backupDeleteKind: "", restoreCheckKind: "", restoreRunKind: "nothing was restored: ",
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, kind)
			run.reader.check = ""
			svc := &Service{db: db, l: logrus.WithField("test", t.Name()), pbmFactReader: run.reader}
			run.reader.at[run.memberIDs[0]] = time.Now()
			assert.Equal(t, prefix+unread, *expire(t, svc, run.op.ID).ErrorDetail)

			_, err := db.Exec("UPDATE om_operations SET started_at = now() WHERE id = $1", run.op.ID)
			require.NoError(t, err)
			op, _, err := getOperation(db.Querier, run.op.ID)
			require.NoError(t, err)
			assert.Nil(t, checkTimeoutWait(op), "a timeout after the check is not the check's")
		})
	}

	t.Run("no member answered, and the scans cannot be read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmConfigureKind)
		svc := &Service{db: db, l: logrus.WithField("test", t.Name()), pbmFactReader: run.reader}
		assert.Equal(t, "the check did not end in time: no data-bearing member answered; check that their pmm-agents are connected, then try again",
			*expire(t, svc, run.op.ID).ErrorDetail)
		_, err := db.Exec("UPDATE om_operations SET status = 'checking', error_code = NULL WHERE id = $1", run.op.ID)
		require.NoError(t, err)
		resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
		require.NoError(t, err)
		require.NotNil(t, resp.Operation.WaitingDetail)
		run.reader.errs = map[string]error{run.memberIDs[0]: errConnectionReset}
		assert.Equal(t, "the check did not end in time: no data-bearing member answered; check that their pmm-agents are connected, then try again",
			*expire(t, svc, run.op.ID).ErrorDetail, "the last reason that was read")
		svc.waiting = lastReads[operationWait]{}
		assert.Equal(t, "the check did not end in time: PMM could not read what the members answered; check that PMM Extensions runs and that PMM Server "+
			"can reach it, then try again", *expire(t, svc, run.op.ID).ErrorDetail)
		run.reader.errs = nil
		for _, memberID := range run.memberIDs {
			run.reader.at[memberID] = time.Now()
		}
		assert.Equal(t, "the check did not end in time; try again", *expire(t, svc, run.op.ID).ErrorDetail, "every member answered")
	})

	t.Run("a release names no host", func(t *testing.T) {
		t.Parallel()
		const keep = ", or abandon this release and start again with the key kept."
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		clear(r.reader.at)
		assert.Equal(t, "The check before the release did not end in time: no data-bearing member answered. Check that their pmm-agents are "+
			"connected, then resume"+keep, *expire(t, r.svc, op.ID).ErrorDetail)
		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		assert.Equal(t, "The check before the release did not end in time: a member did not answer. Bring its host back and resume"+keep,
			*expire(t, r.svc, op.ID).ErrorDetail)
		var fields string
		require.NoError(t, db.QueryRow("SELECT error_fields FROM om_operations WHERE id = $1", op.ID).Scan(&fields))
		assert.NotContains(t, fields, "node-b")
		r.svc.waiting = lastReads[operationWait]{}
		r.reader.errs[r.memberIDs[0]] = errConnectionReset
		assert.Equal(t, "The check before the release did not end in time: PMM could not read what the members answered. Check that PMM Extensions "+
			"runs and that PMM Server can reach it, then resume"+keep, *expire(t, r.svc, op.ID).ErrorDetail)
	})

	t.Run("a release's report names the members that did not answer", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		report := func() *omv1.GetReleaseReportResponse {
			resp, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
			require.NoError(t, err)
			return resp
		}
		clear(r.reader.at)
		expire(t, r.svc, op.ID)
		assert.Empty(t, report().UnreadHosts, "no member answered")

		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now()
		expire(t, r.svc, op.ID)
		assert.Equal(t, []string{"node-b"}, report().UnreadHosts)
		assert.Empty(t, report().FailedHosts, "nothing was tried")

		_, err := db.Exec("UPDATE om_operations SET created_at = now() - interval '91 minutes', finished_at = now() - interval '1 hour' WHERE id = $1", op.ID)
		require.NoError(t, err)
		r.reader.at[r.memberIDs[0]] = time.Now().Add(-61 * time.Minute)
		assert.Equal(t, []string{"node-b"}, report().UnreadHosts, "an answer from shortly before the end counts later too")

		_, err = db.Exec("UPDATE om_operations SET error_code = 'checks_failed' WHERE id = $1", op.ID)
		require.NoError(t, err)
		assert.Empty(t, report().UnreadHosts, "the check ended for another reason")

		_, err = db.Exec("UPDATE om_operations SET error_code = 'operation_timed_out', started_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		assert.Empty(t, report().UnreadHosts, "it ran out of time after the check")
	})

	t.Run("a cancelled release's report names the members that did not answer", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		unread := func(checked string) []string {
			_, err := db.Exec("UPDATE om_operations SET status = 'cancelled', created_at = now() - interval '1 hour', rescan_requested_at = NULL, "+
				"finished_at = now() - interval '1 hour' + $1::interval WHERE id = $2", checked, op.ID)
			require.NoError(t, err)
			resp, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
			require.NoError(t, err)
			return resp.UnreadHosts
		}
		clear(r.reader.at)
		r.reader.facts[r.memberIDs[0]], r.reader.at[r.memberIDs[0]] = map[string]any{factAgentElevation: "root"}, time.Now().Add(-59*time.Minute)
		assert.Equal(t, []string{"node-b"}, unread("20 minutes"))
		assert.Empty(t, unread("50 seconds"), "the scan may still have run")

		r.reader.facts[r.memberIDs[1]], r.reader.at[r.memberIDs[1]] = map[string]any{factAgentElevation: "root"}, time.Now().Add(-59*time.Minute)
		assert.Empty(t, unread("20 minutes"), "every member answered before it was cancelled")
	})

	t.Run("a release that keeps the key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		assert.Equal(t, "The check before the release did not end in time: PMM could not work out what to do on the hosts. Check that PMM Extensions "+
			"runs, then resume, or abandon this release.", *expire(t, r.svc, r.trigger(t, db, true).ID).ErrorDetail)
	})
}

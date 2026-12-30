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
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// backupRun is a running backup operation whose steps a test drives one tick at a time.
type backupRun struct {
	pbmRun

	db *reform.DB
}

func newBackupRun(t *testing.T) backupRun {
	t.Helper()
	run := newBackupOperation(t, backupRunKind)
	params := pbmParamsOf(run.op)
	params.Run = &backupRunParams{Type: backupTypeLogical, Prefix: "default/rs0"}
	run.op.Params = encodeJSON(params)
	return run
}

// newBackupOperation is a running operation of the kind on a cluster PMM installed PBM on.
func newBackupOperation(t *testing.T, kind string) backupRun {
	t.Helper()
	db := parallelTestDB(t)
	run := backupRun{pbmRun: newPbmRun(t, db, kind), db: db}
	appendAcceptedState(t, db, run.pbmCluster, backupOwnerOperations)
	return run
}

// tick runs the step once and stores its reference as the driver does.
func (r backupRun) tick(t *testing.T, step, key string) (StepResultKind, pbmStepRef) {
	t.Helper()
	result, encoded, err := r.executor.Run(t.Context(), r.runPlan(-1, step), key)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), r.password)
	storeResult(t, r.db, key, encoded)
	return result, decodeStepRef(t, encoded)
}

// begin records the dispatch of a step and returns its key.
func (r backupRun) begin(t *testing.T, step string) string {
	t.Helper()
	return r.step(t, r.db, r.runPlan(-1, step), nil)
}

// attempt records an ended attempt of a step.
func (r backupRun) attempt(t *testing.T, step string, ended models.OmStepStatus, ref pbmStepRef) {
	t.Helper()
	insertStepResult(t, r.db, r.op, step, ended, ref)
}

// again records the next attempt of a step and returns its key.
func (r backupRun) again(t *testing.T, step string) string {
	t.Helper()
	plan := r.runPlan(-1, step)
	key := plan.idempotencyKey(r.op.ID, 2)
	require.NoError(t, r.db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: r.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: key, Status: models.OmStepDispatching, Epoch: 3,
	}))
	return key
}

// change edits the reference stored on a step.
func (r backupRun) change(t *testing.T, key string, edit func(ref *pbmStepRef)) {
	t.Helper()
	var result []byte
	require.NoError(t, r.db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&result))
	ref := decodeStepRef(t, result)
	edit(&ref)
	storeResult(t, r.db, key, encodeJSON(ref))
}

// sends expects a host step on a member and answers it.
func (r backupRun) sends(key string, member int, kind string, params extensionsPbmHostStepParams, answer *extensionsHostStepResponse) {
	params.OS = "ubuntu"
	r.backup.On("dispatchHostStep", mock.Anything, r.hostStep(key, member, kind, params, nil)).Return(answer, nil).Once()
}

// neverLeaves runs the step once while its send to the secondary, member 1, cannot leave PMM.
func (r backupRun) neverLeaves(t *testing.T, step, key, sendKey, kind string, params extensionsPbmHostStepParams) {
	t.Helper()
	params.OS = "ubuntu"
	r.backup.On("dispatchHostStep", mock.Anything, r.hostStep(sendKey, 1, kind, params, nil)).
		Return(nil, &unsentError{err: errConnectionReset}).Once()
	_, _, err := r.executor.Run(t.Context(), r.runPlan(-1, step), key)
	require.EqualError(t, err, "rpc error: code = Unknown desc = connection reset")
}

// ends expects one read of a submission and answers it.
func (r backupRun) ends(submissionID, status, reason string, result *pbmHostStepResult) {
	obs := &extensionsPbmHostStepObservation{Status: status, Result: result}
	if reason != "" {
		obs.Reason = &reason
	}
	r.backup.On("observeHostStep", mock.Anything, submissionID).Return(obs, nil).Once()
}

// startEnds expects one read of a start's submission, "sub-1", and answers it with when the host ran it.
func (r backupRun) startEnds(status, reason, name string, from, until *time.Time) {
	obs := &extensionsPbmHostStepObservation{Status: status, Reason: &reason}
	if name != "" {
		obs.Result = startedResult(name)
	}
	if from != nil {
		obs.CommandStartedAt = new(from.Unix())
	}
	if until != nil {
		obs.CommandEndedAt = new(until.Unix())
	}
	r.backup.On("observeHostStep", mock.Anything, "sub-1").Return(obs, nil).Once()
}

// startedNow is the name of a backup that starts as the test runs.
func startedNow() string {
	return backupNameAt(time.Now())
}

// reads expects a host step sent and ended well with the result, and runs both ticks.
func (r backupRun) reads(
	t *testing.T, step, key, sendKey string, params extensionsPbmHostStepParams, result *pbmHostStepResult,
) (StepResultKind, pbmStepRef) {
	t.Helper()
	submissionID := "sub-" + sendKey
	r.sends(sendKey, r.memberAt(t, key), result.Kind, params, accepted(submissionID))
	kind, _ := r.tick(t, step, key)
	require.Equal(t, StepResultTimedOut, kind)
	r.ends(submissionID, hostStepObserveOk, "", result)
	return r.tick(t, step, key)
}

// memberAt returns the member the step's next dispatch goes to: at its first the secondary, member 1, or the primary for the
// step that reads the cluster.
func (r backupRun) memberAt(t *testing.T, key string) int {
	t.Helper()
	var result []byte
	var step string
	require.NoError(t, r.db.QueryRow("SELECT result, step FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&result, &step))
	first := 1
	if step == restoreInventoryStep {
		first = 0
	}
	if len(result) == 0 {
		return first
	}
	ref := decodeStepRef(t, result)
	if len(ref.Targets) == 0 {
		return first
	}
	return ref.Targets[ref.Dispatch%len(ref.Targets)]
}

// record returns the cluster's record of a backup, or nil when there is none.
func (r backupRun) record(t *testing.T, name string) *models.OmBackup {
	t.Helper()
	backup, err := models.FindOmBackupByName(r.db.Querier, r.clusterID, name)
	if err != nil {
		require.ErrorIs(t, err, models.ErrNotFound)
		return nil
	}
	return backup
}

// failure returns pmm-managed's text for the operation's failure in a step's reference.
func (r backupRun) failure(t *testing.T, step string, ref pbmStepRef) string {
	t.Helper()
	_, err := r.db.Exec("UPDATE om_operation_steps SET status = 'failed', result = $1, finished_at = now() "+
		"WHERE operation_id = $2 AND step = $3 AND status NOT IN ('failed', 'succeeded')", encodeJSON(ref), r.op.ID, step)
	require.NoError(t, err)
	failed := *r.op
	failed.Status, failed.ErrorCode = models.OmOperationFailed, new(string(StepResultFailed))
	cause := pbmFailureOf(r.db.Querier, r.executor.l, &failed)
	require.NotNil(t, cause.detail)
	assert.Equal(t, ref.Reason, cause.reason)
	return *cause.detail
}

// statusResult is what a status step reads from a healthy cluster, changed by change.
func statusResult(change func(*pbmHostStepResult)) *pbmHostStepResult {
	result := &pbmHostStepResult{
		Configured: true,
		Agents: []pbmAgent{
			{Node: "node-a:27018", Version: defaultPBMVersion, Role: "P", Ok: true},
			{Node: "node-b:27018", Version: defaultPBMVersion, Role: "S", Ok: true},
		},
	}
	result.Kind, result.Snapshots = pbmHostStepStatus, []backupSnapshot{}
	if change != nil {
		change(result)
	}
	return result
}

// listing is a status step's result that lists full logical backups of the names.
func listing(names ...string) *pbmHostStepResult {
	return statusResult(func(result *pbmHostStepResult) {
		for _, name := range names {
			result.Snapshots = append(result.Snapshots, backupSnapshot{Name: name, Type: backupTypeLogical, Selective: new(false)})
		}
	})
}

// stalledListing is a status step's result in which PBM still names the first backup as running although its agent died.
func stalledListing(names ...string) *pbmHostStepResult {
	result := listing(names...)
	result.Snapshots[0].ErrorCode = "stalled"
	result.Running = &backupRunning{Type: "backup", Name: names[0]}
	return result
}

func startedResult(name string) *pbmHostStepResult {
	result := &pbmHostStepResult{}
	result.Kind, result.Name = pbmHostStepBackupStart, name
	return result
}

func describeResult(status, pbmStatus string) *pbmHostStepResult {
	result := &pbmHostStepResult{}
	result.Kind, result.Name, result.Status, result.PbmStatus = pbmHostStepDescribeBackup, testBackupName, status, pbmStatus
	result.Start = new(int64(1796824048))
	return result
}

// backupNameAt is the name PBM gives a backup started at the time.
func backupNameAt(at time.Time) string {
	return at.UTC().Format("2006-01-02T15:04:05Z")
}

func TestBackupPreflightStep(t *testing.T) {
	t.Parallel()
	t.Run("passes a healthy cluster, whose arbiter runs no agent and whose storage state was not read", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		kind, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) {
				result.Agents = append(result.Agents, pbmAgent{Node: "node-c:27018", Role: "A"})
			}))
		assert.Equal(t, StepResultOk, kind)
		assert.Empty(t, ref.Reason)
	})

	t.Run("takes no dead backup for a busy PBM", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		kind, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, stalledListing(testBackupName))
		assert.Equal(t, StepResultOk, kind)
		assert.Empty(t, ref.Reason)
	})

	t.Run("takes a backup PBM shows in error for another reason for a busy PBM", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		result := stalledListing(testBackupName)
		result.Snapshots[0].ErrorCode = "failed"
		_, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, result)
		assert.Equal(t, "pbm_busy", ref.Reason)
	})

	t.Run("keeps the newest names PBM lists already", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		names := make([]string, 101)
		for i := range names {
			names[i] = backupNameAt(time.Date(2026, 12, 9, 0, i, 0, 0, time.UTC))
		}
		_, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(slices.Concat(names, []string{"nightly"})...))
		require.Len(t, ref.Names, 100)
		assert.Equal(t, names[100], ref.Names[0])
		assert.Equal(t, names[1], ref.Names[99])
	})

	for name, tc := range map[string]struct {
		change func(*pbmHostStepResult)
		reason string
		text   string
	}{
		"no configuration": {
			change: func(result *pbmHostStepResult) { result.Configured = false },
			reason: "not_configured",
			text:   "PBM on the cluster has no storage configured",
		},
		"another operation": {
			change: func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "backup", Name: testBackupName} },
			reason: "pbm_busy",
			text:   "PBM was running another operation on the cluster, so the backup did not start; resume once it has ended",
		},
		"an agent that cannot reach the storage": {
			change: func(result *pbmHostStepResult) { result.Agents[1].Ok, result.Agents[1].StorageError = false, true },
			reason: "storage_error",
			text:   "the backup agents on node-b:27018 cannot reach the storage",
		},
		"a storage PBM never initialized": {
			change: func(result *pbmHostStepResult) { result.StorageNotInitialized = new(true) },
			reason: "storage_not_initialized",
			text:   "PBM has not initialized the storage; check that the bucket exists, then apply the backup settings again",
		},
		"an agent that is not ready": {
			change: func(result *pbmHostStepResult) { result.Agents[0].Ok = false },
			reason: "agents_not_ready",
			text:   "the backup agents on node-a:27018 are not ready",
		},
		"no agent": {
			change: func(result *pbmHostStepResult) { result.Agents = nil },
			reason: "agents_not_ready",
			text:   "the backup agents are not ready",
		},
	} {
		t.Run("fails on "+name, func(t *testing.T) {
			t.Parallel()
			run := newBackupRun(t)
			key := run.begin(t, backupPreflightStep)
			kind, ref := run.reads(t, backupPreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, statusResult(tc.change))
			assert.Equal(t, StepResultFailed, kind)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.Equal(t, tc.text, run.failure(t, backupPreflightStep, ref))
		})
	}
}

func TestReadBackup(t *testing.T) {
	t.Parallel()
	t.Run("reads again, through the next member, after a failed read, and fails after five in a row", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		for i, member := range []int{1, 0, 1, 0, 1} {
			run.readNow(t, key)
			run.sends(key+"/"+string(rune('0'+i)), member, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub"))
			kind, _ := run.tick(t, backupPreflightStep, key)
			require.Equal(t, StepResultTimedOut, kind)
			run.ends("sub", hostStepObserveFailed, "pbm_unread", nil)
			kind, ref := run.tick(t, backupPreflightStep, key)
			assert.Equal(t, i+1, ref.FailedReads)
			if i < 4 {
				require.Equal(t, StepResultTimedOut, kind)
				kind, _ = run.tick(t, backupPreflightStep, key)
				require.Equal(t, StepResultTimedOut, kind, "nothing is sent before the interval has passed")
				continue
			}
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, "PBM's answer could not be read; resume to read it again", run.failure(t, backupPreflightStep, ref))
		}
	})

	t.Run("does not take a result of another step for its own", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		run.sends(key+"/0", 1, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub"))
		run.tick(t, backupPreflightStep, key)
		run.ends("sub", hostStepObserveOk, "", startedResult(testBackupName))
		kind, ref := run.tick(t, backupPreflightStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.Equal(t, "invalid_result", ref.Reason)
	})

	t.Run("does not take a status without its backups", func(t *testing.T) {
		assert.True(t, backupResultFits(listing(), pbmHostStepStatus))
		assert.False(t, backupResultFits(statusResult(func(result *pbmHostStepResult) { result.Snapshots = nil }), pbmHostStepStatus))
	})

	t.Run("blocks at once where the step cannot run as root", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupPreflightStep)
		run.sends(key+"/0", 1, pbmHostStepStatus, extensionsPbmHostStepParams{},
			&extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: "privilege"}})
		kind, ref := run.tick(t, backupPreflightStep, key)
		assert.Equal(t, StepResultBlocked, kind)
		assert.Equal(t, "pmm-agent cannot run the step as root", run.failure(t, backupPreflightStep, ref))
	})
}

func TestBackupStartStep(t *testing.T) {
	t.Parallel()
	t.Run("starts one backup, records it and fixes the storage path", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		started := startedNow()
		startedAt, _ := models.OmBackupNameTime(started)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		require.NotNil(t, ref.Sent)
		assert.Equal(t, 1, ref.Sent.Sends)

		run.ends("sub-1", hostStepObserveInFlight, "", nil)
		kind, _ = run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		run.ends("sub-1", hostStepObserveOk, "", startedResult(started))
		kind, ref = run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, started, ref.Backup)

		backup := run.record(t, started)
		require.NotNil(t, backup)
		assert.Equal(t, models.OmBackupOnDemand, backup.Origin)
		assert.Equal(t, models.OmBackupRunning, backup.Status)
		assert.Equal(t, "unknown", backup.PbmStatus)
		assert.Equal(t, backupTypeLogical, backup.BackupType)
		assert.Equal(t, &run.op.ID, backup.OperationID)
		assert.Equal(t, startedAt, *backup.StartedAt)
		assert.JSONEq(t, `[]`, string(backup.Warnings))
		prefix := acceptedPrefix(t, run.db, run.clusterID)
		require.NotNil(t, prefix)
		assert.Equal(t, "default/rs0", prefix.Value)
		assert.Equal(t, run.op.ID, prefix.OperationID)
		assert.Equal(t, started, prefix.BackupName)
	})

	t.Run("claims the record a scan made first and keeps the path an earlier backup fixed", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		earlier := models.AcceptedBackupPrefix{Value: "earlier", OperationID: run.op.ID, BackupName: "2026-12-01T00:00:00Z"}
		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return fixBackupPrefix(tx, run.clusterID, earlier)
		}))
		started := startedNow()
		found := insertBackup(t, run.db, run.clusterID, started, func(backup *models.OmBackup) {
			backup.FirstSeenAt = time.Now().Add(time.Hour)
		})
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupStartStep, key)
		run.ends("sub-1", hostStepObserveOk, "", startedResult(started))
		kind, _ := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultOk, kind)

		backup := run.record(t, started)
		assert.Equal(t, found.ID, backup.ID)
		assert.Equal(t, models.OmBackupOnDemand, backup.Origin)
		assert.Equal(t, &run.op.ID, backup.OperationID)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Equal(t, "earlier", acceptedPrefix(t, run.db, run.clusterID).Value)
	})

	t.Run("moves on from a member whose pmm-agent is not connected, which got no start", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, notConnected(1))
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		run.sends(key+"/1", 0, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		_, ref = run.tick(t, backupStartStep, key)
		assert.Equal(t, "sub-1", ref.SubmissionID)
		assert.Equal(t, 1, ref.Sent.Sends)
	})

	for reason, text := range map[string]string{
		"pbm_busy":       "PBM started another operation first, so the backup did not start; resume once it has ended",
		"backup_refused": "PBM refused to start the backup",
		"not_configured": "PBM on the cluster has no storage configured",
		"no_connection":  "the member holds no readable PBM connection string stored by PMM",
		"no_tmpfs":       "the member has no tmpfs at /run for the step's temporary files",
	} {
		t.Run("fails on "+reason+" and a resume starts anew", func(t *testing.T) {
			t.Parallel()
			run := newBackupRun(t)
			run.attempt(t, backupStartStep, models.OmStepFailed, pbmStepRef{Reason: reason})
			key := run.again(t, backupStartStep)
			run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
			run.tick(t, backupStartStep, key)
			run.ends("sub-1", hostStepObserveFailed, reason, nil)
			kind, ref := run.tick(t, backupStartStep, key)
			require.Equal(t, StepResultFailed, kind)
			assert.Nil(t, ref.Sent, "a refused start leaves nothing to resolve")
			assert.Equal(t, text, run.failure(t, backupStartStep, ref))
			assert.Nil(t, acceptedPrefix(t, run.db, run.clusterID))
		})
	}

	t.Run("sends a start that got no answer again under the same key to the same member", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		req := run.hostStep(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(nil, errConnectionReset).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupStartStep), key)
		require.ErrorContains(t, err, "connection reset")

		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		_, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, 2, ref.Sent.Sends)
	})

	noParams := extensionsPbmHostStepParams{}
	t.Run("moves on from a member that is not connected after a send that never left", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.neverLeaves(t, backupStartStep, key, key+"/0", pbmHostStepBackupStart, noParams)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, noParams, notConnected(1))
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		run.sends(key+"/1", 0, pbmHostStepBackupStart, noParams, accepted("sub-1"))
		_, ref = run.tick(t, backupStartStep, key)
		assert.Equal(t, "sub-1", ref.SubmissionID)
		assert.Equal(t, 1, ref.Sent.Sends)
	})

	t.Run("starts no other backup when a send that never left follows a lost one", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.backup.On("dispatchHostStep", mock.Anything,
			run.hostStep(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)).Return(nil, errConnectionReset).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupStartStep), key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = connection reset")
		run.neverLeaves(t, backupStartStep, key, key+"/0", pbmHostStepBackupStart, noParams)
		run.change(t, key, func(ref *pbmStepRef) {
			require.NotNil(t, ref.Sent)
			assert.Equal(t, 1, ref.Sent.Sends)
		})
		run.sends(key+"/0", 1, pbmHostStepBackupStart, noParams, notConnected(1))
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.NotNil(t, ref.Sent.LostAt)
		kind, ref = run.reads(t, backupStartStep, key, key+"/resolve/1", noParams, listing())
		assert.Equal(t, StepResultTimedOut, kind)
		assert.NotNil(t, ref.Sent.LostAt, "the step looks for the backup and sends no start")
	})

	t.Run("sends a start that never left once more, as PMM does after a restart", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.neverLeaves(t, backupStartStep, key, key+"/0", pbmHostStepBackupStart, noParams)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, noParams, accepted("sub-1"))
		_, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, "sub-1", ref.SubmissionID)
		assert.Equal(t, 1, ref.Sent.Sends)
	})

	t.Run("counts a send as lost when PMM restarts before it learns that it never left", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		var stored []byte
		run.backup.On("dispatchHostStep", mock.Anything,
			run.hostStep(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)).
			Run(func(mock.Arguments) {
				require.NoError(t, run.db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&stored))
			}).Return(nil, &unsentError{err: errConnectionReset}).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupStartStep), key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = connection reset")
		storeResult(t, run.db, key, stored)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, noParams, notConnected(1))
		kind, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		require.NotNil(t, ref.Sent)
		assert.NotNil(t, ref.Sent.LostAt)
	})

	t.Run("counts no start when the elevation cannot be read", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.reader.errs = map[string]error{run.memberIDs[1]: errConnectionReset}
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, backupStartStep), key)
		require.EqualError(t, err, fmt.Sprintf("backup.run %s: failed to read the elevation of member %s: connection reset",
			run.op.ID, run.memberIDs[1]))
		run.reader.errs = nil
		run.sends(key+"/0", 1, pbmHostStepBackupStart, noParams, accepted("sub-1"))
		_, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, 1, ref.Sent.Sends)
	})

	at := func(d time.Duration) *time.Time { return new(time.Now().Add(d).Truncate(time.Second)) }
	for name, tc := range map[string]struct {
		started     string
		from, until *time.Time
		record      func(*models.OmBackup)
	}{
		"of a time before the host ran the start": {started: backupNameAt(time.Now().Add(-10 * time.Second)), from: at(-5 * time.Second), until: at(0)},
		"of a time after the host ran the start":  {started: backupNameAt(time.Now()), from: at(-20 * time.Second), until: at(-10 * time.Second)},
		"of a time long before the send":          {started: backupNameAt(time.Now().Add(-time.Hour))},
		"of a backup PMM deleted": {started: startedNow(), record: func(backup *models.OmBackup) {
			backup.Status, backup.DeletedAt = models.OmBackupDeleted, new(models.Now())
			backup.FirstSeenAt = time.Now().Add(time.Minute)
		}},
		"of a backup PMM knew before the send": {started: startedNow(), record: func(backup *models.OmBackup) {
			backup.FirstSeenAt = time.Now().Add(-time.Minute)
		}},
		"of another operation's backup": {started: startedNow(), record: func(backup *models.OmBackup) {
			backup.Origin, backup.FirstSeenAt = models.OmBackupOnDemand, time.Now().Add(time.Minute)
		}},
	} {
		t.Run("does not take a name "+name+" for its backup", func(t *testing.T) {
			run := newBackupRun(t)
			var before *models.OmBackup
			if tc.record != nil {
				insertBackup(t, run.db, run.clusterID, tc.started, tc.record)
				before = run.record(t, tc.started)
			}
			key := run.begin(t, backupStartStep)
			run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
			run.tick(t, backupStartStep, key)
			run.startEnds(hostStepObserveOk, "", tc.started, tc.from, tc.until)
			kind, ref := run.tick(t, backupStartStep, key)
			require.Equal(t, StepResultTimedOut, kind)
			assert.NotNil(t, ref.Sent.LostAt)
			assert.Equal(t, "invalid_result", ref.Sent.Reason)
			assert.Empty(t, ref.Sent.Name)
			assert.Nil(t, ref.Sent.From)
			assert.Equal(t, before, run.record(t, tc.started))
		})
	}

	t.Run("takes the host's own time over PMM's", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupStartStep, key)
		started := backupNameAt(time.Now().Add(-time.Hour))
		run.startEnds(hostStepObserveOk, "", started, at(-time.Hour-time.Second), at(-time.Hour+time.Second))
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, started, ref.Backup)
	})

	t.Run("sends nothing while the storage path overlaps another cluster's", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		shared := s3Location("backups", "shared")
		recordLocation(t, run.db, run.clusterID, shared, false)
		recordLocation(t, run.db, newOtherCluster(t, run.db, "other", models.OmClusterManaged), shared, false)
		key := run.begin(t, backupStartStep)
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultFailed, kind)
		assert.Nil(t, ref.Sent)
		assert.Equal(t, "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses",
			run.failure(t, backupStartStep, ref))
	})
}

func TestBackupLostStart(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)

	// lose starts a backup whose outcome ends with status and reason, and returns the step's key.
	lose := func(t *testing.T, run backupRun, status, reason string, sends int) string {
		t.Helper()
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupStartStep, key)
		run.change(t, key, func(ref *pbmStepRef) { ref.Sent.Sends = sends })
		if status == hostStepObserveGone {
			run.ends("sub-1", status, reason, nil)
		} else {
			run.startEnds(status, reason, "", &now, new(now.Add(10*time.Second)))
		}
		kind, ref := run.tick(t, backupStartStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		require.NotNil(t, ref.Sent.LostAt)
		return key
	}
	// lateBy moves the lost start back in time and lets the next read run.
	lateBy := func(t *testing.T, run backupRun, key string, d time.Duration) {
		t.Helper()
		run.change(t, key, func(ref *pbmStepRef) {
			ref.Sent.SentAt, ref.ReadAt = ref.Sent.SentAt.Add(-d), nil
			if ref.Sent.LostAt != nil {
				ref.Sent.LostAt = new(ref.Sent.LostAt.Add(-d))
			}
			if ref.Sent.From != nil {
				ref.Sent.From, ref.Sent.Until = new(ref.Sent.From.Add(-d)), new(ref.Sent.Until.Add(-d))
			}
		})
	}

	for name, tc := range map[string]struct {
		status, reason string
		sends          int
	}{
		"an unconfirmed start":                         {status: hostStepObserveFailed, reason: "start_unconfirmed", sends: 1},
		"a start with no outcome":                      {status: hostStepObserveFailed, reason: "no_outcome", sends: 1},
		"a start with an unusable result":              {status: hostStepObserveOk, sends: 1},
		"a start sent twice that PBM refused":          {status: hostStepObserveFailed, reason: "backup_refused", sends: 2},
		"a start sent twice that was blocked the last": {status: hostStepObserveBlocked, reason: "privilege", sends: 2},
	} {
		t.Run("adopts the one backup PBM lists after "+name, func(t *testing.T) {
			run := newBackupRun(t)
			key := lose(t, run, tc.status, tc.reason, tc.sends)
			started := backupNameAt(now)
			result := listing(started, "2026-12-01T00:00:00Z")
			result.Snapshots = append(result.Snapshots,
				backupSnapshot{Name: backupNameAt(now.Add(time.Second)), Type: "physical", Selective: new(false)},
				backupSnapshot{Name: backupNameAt(now.Add(2 * time.Second)), Type: backupTypeLogical, Selective: new(true)})
			kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, result)
			require.Equal(t, StepResultOk, kind)
			assert.Equal(t, started, ref.Backup)
			assert.Equal(t, &run.op.ID, run.record(t, started).OperationID)
			assert.JSONEq(t, `["start_adopted"]`, string(run.record(t, started).Warnings))
			assert.Equal(t, started, acceptedPrefix(t, run.db, run.clusterID).BackupName)
		})
	}

	for name, tc := range map[string]struct {
		status, reason string
		sends          int
		snapshot       backupSnapshot
	}{
		"a start sent twice that found PBM busy": {status: hostStepObserveFailed, reason: "pbm_busy", sends: 2},
		"a start whose task record is gone":      {status: hostStepObserveGone, sends: 1},
		"a start of a backup not known to hold everything": {
			status: hostStepObserveFailed, reason: "start_unconfirmed", sends: 1, snapshot: backupSnapshot{Type: backupTypeLogical},
		},
	} {
		t.Run("names the backup PBM lists, but does not adopt it, after "+name, func(t *testing.T) {
			run := newBackupRun(t)
			key := lose(t, run, tc.status, tc.reason, tc.sends)
			started := backupNameAt(now)
			if run.stored(t, key).Sent.From == nil {
				// Without the host's time the name is compared with the time of the send.
				started = startedNow()
			}
			result := listing(started)
			if tc.snapshot.Type != "" {
				tc.snapshot.Name = started
				result.Snapshots = []backupSnapshot{tc.snapshot}
			}
			kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, result)
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, "the backup's start was not confirmed, and PMM cannot tell whether it is one that PBM lists: "+started+
				"; abandon this operation, and take another backup if none of them will do", run.failure(t, backupStartStep, ref))
			assert.Nil(t, run.record(t, started))
			assert.NotNil(t, ref.Sent, "a resume looks for it again")
		})
	}

	t.Run("adopts only a backup named while the host ran the start", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{},
			listing(backupNameAt(now.Add(-time.Second)), backupNameAt(now.Add(11*time.Second))))
		assert.Equal(t, StepResultTimedOut, kind)
	})

	t.Run("gives a start that was killed as it ran the step's time", func(t *testing.T) {
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupStartStep, key)
		run.startEnds(hostStepObserveFailed, "no_outcome", "", &now, nil)
		_, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, now, *ref.Sent.From)
		assert.Equal(t, now.Add(backupStartTimeout), *ref.Sent.Until)
	})

	for name, tc := range map[string]struct {
		ran  time.Duration
		want bool
	}{
		"takes a time of the host no longer than the start took PMM, but for the clock skew": {backupStartTimeout - time.Second, true},
		"does not take a longer time of the host":                                            {backupStartTimeout + 10*time.Second, false},
		"does not take a time of the host that ends before it begins":                        {-time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			run := newBackupRun(t)
			key := run.begin(t, backupStartStep)
			run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
			run.tick(t, backupStartStep, key)
			run.startEnds(hostStepObserveFailed, "no_outcome", "", &now, new(now.Add(tc.ran)))
			_, ref := run.tick(t, backupStartStep, key)
			assert.Equal(t, tc.want, ref.Sent.From != nil)
			assert.Equal(t, tc.want, ref.Sent.Until != nil)
		})
	}

	t.Run("fails when the known backups cannot be read", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		_, err := run.db.Exec("ALTER TABLE om_backups RENAME TO elsewhere")
		require.NoError(t, err)
		executor := &pbmStepExecutor{db: run.db, op: run.op}
		_, err = executor.startedBackups(pbmParamsOf(run.op), []string{backupNameAt(now)}, *run.stored(t, key).Sent)
		require.EqualError(t, err, "backup.run "+run.op.ID+`: failed to read the known backups: pq: relation "om_backups" does not exist at column 18 (42P01)`)
	})

	t.Run("adopts the backup although PBM still names a dead one as running", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		started := backupNameAt(now)
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{},
			stalledListing(backupNameAt(now.Add(-time.Hour)), started))
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, started, ref.Backup)
	})

	t.Run("passes over a backup the preflight listed", func(t *testing.T) {
		run := newBackupRun(t)
		started := backupNameAt(now)
		run.attempt(t, backupPreflightStep, models.OmStepSucceeded, pbmStepRef{Names: []string{started}})
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing(started))
		assert.Equal(t, StepResultTimedOut, kind)
	})

	t.Run("waits for PBM to list the backup it is running", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		started := backupNameAt(now)
		running := func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "backup", Name: started} }
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, statusResult(running))
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		result := listing(started)
		running(result)
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/2", extensionsPbmHostStepParams{}, result)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, started, ref.Backup)
	})

	for reason, text := range map[string]string{
		"pbm_busy":       "PBM started another operation first, so the backup did not start; resume once it has ended",
		"backup_refused": "PBM refused to start the backup",
	} {
		t.Run("fails with "+reason+" when that ended a start sent twice and PBM lists none", func(t *testing.T) {
			run := newBackupRun(t)
			key := lose(t, run, hostStepObserveFailed, reason, 2)
			lateBy(t, run, key, backupStartTimeout+backupClockSkew)
			kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing())
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, text, run.failure(t, backupStartStep, ref))
		})
	}

	t.Run("waits while PBM lists none, then fails, and a resume looks once more before it starts anew", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "no_outcome", 1)
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing())
		require.Equal(t, StepResultTimedOut, kind)

		lateBy(t, run, key, backupStartTimeout+backupClockSkew)
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/2", extensionsPbmHostStepParams{}, listing())
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM shows no backup that this operation started", run.failure(t, backupStartStep, ref))

		key = run.again(t, backupStartStep)
		kind, ref = run.reads(t, backupStartStep, key, key+"/resolve/0", extensionsPbmHostStepParams{}, listing())
		require.Equal(t, StepResultTimedOut, kind)
		assert.Nil(t, ref.Sent)
		run.sends(key+"/1", 0, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-2"))
		_, ref = run.tick(t, backupStartStep, key)
		assert.Equal(t, "sub-2", ref.SubmissionID)
		assert.False(t, ref.Sent.Earlier, "a new start that is lost is waited for in full")
	})

	t.Run("adopts the backup an unconfirmed start named, and never another", func(t *testing.T) {
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, backupStartStep, key)
		named, other := backupNameAt(now.Add(time.Second)), backupNameAt(now)
		run.startEnds(hostStepObserveFailed, "start_unconfirmed", named, &now, new(now.Add(10*time.Second)))
		run.tick(t, backupStartStep, key)
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing(other))
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		result := listing(other)
		result.Running = &backupRunning{Type: "backup", Name: named}
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/2", extensionsPbmHostStepParams{}, result)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, named, ref.Backup)
	})

	t.Run("waits while PBM reads its storage anew, whatever the time", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "no_outcome", 1)
		lateBy(t, run, key, time.Hour)
		kind, _ := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "resync"} }))
		assert.Equal(t, StepResultTimedOut, kind)
	})

	t.Run("fails when PBM lost its configuration, and keeps the start to resolve", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "no_outcome", 1)
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{},
			statusResult(func(result *pbmHostStepResult) { result.Configured = false }))
		assert.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "not_configured", ref.Reason)
		assert.NotNil(t, ref.Sent)
	})

	t.Run("a resume adopts the backup an earlier attempt started", func(t *testing.T) {
		run := newBackupRun(t)
		sentAt := now.Add(-time.Hour)
		run.attempt(t, backupStartStep, models.OmStepFailed, pbmStepRef{
			Reason: backupReasonNotStarted,
			Sent:   &backupSendRef{SentAt: sentAt, Sends: 1, LostAt: &sentAt, From: &sentAt, Until: &sentAt},
		})
		key := run.again(t, backupStartStep)
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/0", extensionsPbmHostStepParams{}, listing(backupNameAt(sentAt)))
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, backupNameAt(sentAt), ref.Backup)
	})

	t.Run("fails on several and names five of them at most", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		names := make([]string, 7)
		for i := range names {
			names[i] = backupNameAt(now.Add(time.Duration(i) * time.Second))
		}
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing(names...))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, names[:5], ref.Names)
	})

	t.Run("fails on several and names them", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		first, second := backupNameAt(now), backupNameAt(now.Add(9*time.Second))
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing(second, first))
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "the backup's start was not confirmed, and PMM cannot tell whether it is one that PBM lists: "+first+", "+second+
			"; abandon this operation, and take another backup if none of them will do", run.failure(t, backupStartStep, ref))
		assert.Nil(t, run.record(t, first))
	})

	t.Run("passes over a backup another operation took and one PMM knew before the start", func(t *testing.T) {
		run := newBackupRun(t)
		key := lose(t, run, hostStepObserveFailed, "start_unconfirmed", 1)
		started, taken, known := backupNameAt(now), backupNameAt(now.Add(time.Second)), backupNameAt(now.Add(2*time.Second))
		other := insertPbmOp(t, run.db, run.pbmCluster, backupRunKind, models.OmOperationSucceeded)
		insertBackup(t, run.db, run.clusterID, taken, func(backup *models.OmBackup) {
			backup.Origin, backup.OperationID, backup.FirstSeenAt = models.OmBackupOnDemand, &other.ID, time.Now().Add(time.Hour)
		})
		insertBackup(t, run.db, run.clusterID, known, func(backup *models.OmBackup) {
			backup.Origin, backup.OperationID, backup.FirstSeenAt = models.OmBackupFound, nil, now.Add(-50*time.Second)
		})
		insertBackup(t, run.db, run.clusterID, started, func(backup *models.OmBackup) {
			backup.Origin, backup.OperationID, backup.FirstSeenAt = models.OmBackupFound, nil, time.Now().Add(time.Second)
		})
		kind, ref := run.reads(t, backupStartStep, key, key+"/resolve/1", extensionsPbmHostStepParams{}, listing(taken, known, started))
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, started, ref.Backup)
	})

	t.Run("allows two minutes of clock skew at both ends when the host's time is unknown", func(t *testing.T) {
		sentAt := time.Date(2026, 12, 9, 10, 0, 0, 500, time.UTC)
		run := newBackupRun(t)
		names, err := run.executor.startedBackups(pbmParamsOf(run.op), []string{
			"2026-12-09T09:57:59Z", "2026-12-09T09:58:00Z", "2026-12-09T10:04:00Z", "2026-12-09T10:04:01Z",
		}, backupSendRef{SentAt: sentAt, LostAt: &sentAt})
		require.NoError(t, err)
		assert.Equal(t, []string{"2026-12-09T09:58:00Z", "2026-12-09T10:04:00Z"}, names)
	})

	t.Run("takes no backup that another operation took, on demand or scheduled", func(t *testing.T) {
		run := newBackupRun(t)
		sentAt := time.Now().Add(-time.Second)
		names := []string{backupNameAt(sentAt.Add(-2 * time.Second)), backupNameAt(sentAt.Add(-time.Second)), backupNameAt(sentAt)}
		for i, origin := range []models.OmBackupOrigin{models.OmBackupOnDemand, models.OmBackupScheduled, models.OmBackupFound} {
			insertBackup(t, run.db, run.clusterID, names[i], func(backup *models.OmBackup) {
				backup.Origin, backup.OperationID, backup.FirstSeenAt = origin, nil, time.Now().Add(time.Second)
			})
		}
		free, err := run.executor.startedBackups(pbmParamsOf(run.op), names, backupSendRef{SentAt: sentAt, LostAt: &sentAt})
		require.NoError(t, err)
		assert.Equal(t, names[2:], free)
	})

	t.Run("looks for the backup of a start sent again that was refused", func(t *testing.T) {
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{Targets: []int{1, 0}, Sent: &backupSendRef{SentAt: now, Sends: 1}}))
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, notConnected(1))
		kind, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.NotNil(t, ref.Sent.LostAt, "the first send may have reached the member")
	})

	t.Run("sends a start that got no answer again under its key, however long it takes", func(t *testing.T) {
		run := newBackupRun(t)
		key := run.begin(t, backupStartStep)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{
			Targets: []int{1, 0}, Sent: &backupSendRef{SentAt: now.Add(-time.Hour), Sends: 40},
		}))
		run.sends(key+"/0", 1, pbmHostStepBackupStart, extensionsPbmHostStepParams{}, accepted("sub-1"))
		kind, ref := run.tick(t, backupStartStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.Equal(t, "sub-1", ref.SubmissionID)
		assert.Nil(t, ref.Sent.LostAt)
	})
}

func TestBackupObserveStep(t *testing.T) {
	t.Parallel()
	watch := func(t *testing.T) (backupRun, string) {
		t.Helper()
		run := newBackupRun(t)
		run.attempt(t, backupStartStep, models.OmStepSucceeded, pbmStepRef{Backup: testBackupName})
		insertBackup(t, run.db, run.clusterID, testBackupName, func(backup *models.OmBackup) {
			backup.OperationID, backup.Status = &run.op.ID, models.OmBackupRunning
			backup.SizeBytes, backup.RestoreTo, backup.FinishedAt = nil, nil, nil
		})
		return run, run.begin(t, backupObserveStep)
	}
	named := extensionsPbmHostStepParams{Name: testBackupName}

	t.Run("follows a backup to its end and records its size only then", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		running := describeResult("running", "dumpDone")
		running.Size, running.LastWrite, running.Finish = new(int64(0)), new(int64(1)), new(int64(1796824050))
		kind, _ := run.reads(t, backupObserveStep, key, key+"/0", named, running)
		require.Equal(t, StepResultTimedOut, kind)
		backup := run.record(t, testBackupName)
		assert.Equal(t, models.OmBackupRunning, backup.Status)
		assert.Equal(t, "dumpDone", backup.PbmStatus)
		assert.Nil(t, backup.SizeBytes)
		assert.Nil(t, backup.RestoreTo)
		assert.Nil(t, backup.FinishedAt)
		assert.NotNil(t, backup.LastSeenAt)

		kind, _ = run.tick(t, backupObserveStep, key)
		require.Equal(t, StepResultTimedOut, kind, "nothing is sent before the interval has passed")
		run.readNow(t, key)
		done := describeResult("done", "done")
		done.Size, done.LastWrite, done.Finish = new(int64(97715489)), new(int64(1796824055)), new(int64(1796824057))
		done.MongodbVersion, done.PbmVersion = "8.0.4-1", defaultPBMVersion
		done.Replsets = []backupReplset{{Node: "node-b:27018"}}
		kind, ref := run.reads(t, backupObserveStep, key, key+"/1", named, done)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, []string{"node-b:27018"}, ref.Nodes)
		backup = run.record(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Equal(t, int64(97715489), *backup.SizeBytes)
		assert.Equal(t, time.Unix(1796824055, 0).UTC(), *backup.RestoreTo)
		assert.Equal(t, time.Unix(1796824057, 0).UTC(), *backup.FinishedAt)
		assert.Equal(t, time.Unix(1796824048, 0).UTC(), *backup.StartedAt)
		assert.Equal(t, "8.0.4-1", *backup.MongodbVersion)
		assert.Equal(t, defaultPBMVersion, *backup.PbmVersion)
	})

	for status, tc := range map[string]struct {
		record models.OmBackupStatus
		text   string
	}{
		"error":    {models.OmBackupFailed, "PBM reports that the backup failed"},
		"canceled": {models.OmBackupCancelled, "the backup was cancelled outside PMM"},
	} {
		t.Run("fails a backup that ended with "+status, func(t *testing.T) {
			t.Parallel()
			run, key := watch(t)
			kind, ref := run.reads(t, backupObserveStep, key, key+"/0", named, describeResult(status, status))
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, tc.text, run.failure(t, backupObserveStep, ref))
			assert.Equal(t, tc.record, run.record(t, testBackupName).Status)
		})
	}

	for status, want := range map[string]models.OmBackupStatus{
		"running": models.OmBackupRunning, "done": models.OmBackupDone, "error": models.OmBackupFailed, "canceled": models.OmBackupCancelled,
	} {
		t.Run("takes the stall off a backup PBM describes as "+status, func(t *testing.T) {
			t.Parallel()
			run, key := watch(t)
			require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return recordStalledBackup(tx, run.clusterID, testBackupName)
			}))
			run.reads(t, backupObserveStep, key, key+"/0", named, describeResult(status, status))
			backup := run.record(t, testBackupName)
			assert.Equal(t, want, backup.Status)
			assert.JSONEq(t, `[]`, string(backup.Warnings))
		})
	}

	t.Run("takes the stall off a backup PBM does not know", func(t *testing.T) {
		t.Parallel()
		run, _ := watch(t)
		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			err := recordStalledBackup(tx, run.clusterID, testBackupName)
			if err != nil {
				return err
			}
			return recordMissingBackup(tx, run.clusterID, testBackupName)
		}))
		backup := run.record(t, testBackupName)
		assert.Equal(t, models.OmBackupMissing, backup.Status)
		assert.JSONEq(t, `[]`, string(backup.Warnings))
	})

	t.Run("gives PBM a minute to know the backup, then marks it missing", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		run.sends(key+"/0", 1, pbmHostStepDescribeBackup, named, accepted("sub-1"))
		run.tick(t, backupObserveStep, key)
		run.ends("sub-1", hostStepObserveFailed, "backup_missing", nil)
		kind, _ := run.tick(t, backupObserveStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		assert.Equal(t, models.OmBackupRunning, run.record(t, testBackupName).Status)

		run.change(t, key, func(ref *pbmStepRef) {
			ref.Since, ref.ReadAt = new(time.Now().Add(-backupMissingGrace)), nil
		})
		run.sends(key+"/1", 0, pbmHostStepDescribeBackup, named, accepted("sub-2"))
		run.tick(t, backupObserveStep, key)
		run.ends("sub-2", hostStepObserveFailed, "backup_missing", nil)
		kind, ref := run.tick(t, backupObserveStep, key)
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM no longer knows backup "+testBackupName+"; PBM may still be running the backup. Resume to look again, "+
			"or abandon this operation",
			run.failure(t, backupObserveStep, ref))
		backup := run.record(t, testBackupName)
		assert.Equal(t, models.OmBackupMissing, backup.Status)
		assert.NotNil(t, backup.MissingSince)
	})

	still := "; PBM may still be running the backup. Resume to keep watching it"
	// fail makes the next read fail and returns how the step stands.
	fail := func(t *testing.T, run backupRun, key, status, reason string) (StepResultKind, pbmStepRef) {
		t.Helper()
		run.readNow(t, key)
		run.backup.On("dispatchHostStep", mock.Anything, mock.MatchedBy(func(req extensionsPbmHostStepRequest) bool {
			return req.StepKind == pbmHostStepDescribeBackup && req.Params.Name == testBackupName
		})).Return(accepted("sub-failed"), nil).Once()
		run.tick(t, backupObserveStep, key)
		run.ends("sub-failed", status, reason, nil)
		return run.tick(t, backupObserveStep, key)
	}
	for reason, text := range map[string]string{
		"pbm_unread":     "PBM's answer could not be read",
		"not_configured": "PBM on the cluster has no storage configured",
		"failed":         "the step failed",
	} {
		t.Run("outlasts ten minutes of reads that fail with "+reason, func(t *testing.T) {
			t.Parallel()
			run, key := watch(t)
			for range 6 {
				kind, _ := fail(t, run, key, hostStepObserveFailed, reason)
				require.Equal(t, StepResultTimedOut, kind)
			}
			run.change(t, key, func(ref *pbmStepRef) { ref.FailingSince = new(ref.FailingSince.Add(-backupWatchPatience)) })
			kind, ref := fail(t, run, key, hostStepObserveFailed, reason)
			require.Equal(t, StepResultFailed, kind)
			assert.Equal(t, text+still, run.failure(t, backupObserveStep, ref))
			assert.Equal(t, models.OmBackupRunning, run.record(t, testBackupName).Status)
		})
	}

	t.Run("starts to count failed reads anew after a good one", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		fail(t, run, key, hostStepObserveFailed, "pbm_unread")
		run.readNow(t, key)
		_, ref := run.reads(t, backupObserveStep, key, key+"/1", named, describeResult("running", "running"))
		assert.Zero(t, ref.FailedReads)
		assert.Nil(t, ref.FailingSince)
	})

	t.Run("is blocked only once every member is", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		for range 2 {
			kind, _ := fail(t, run, key, hostStepObserveBlocked, "privilege")
			if kind == StepResultBlocked {
				break
			}
			require.Equal(t, StepResultTimedOut, kind)
			run.change(t, key, func(ref *pbmStepRef) { assert.Equal(t, []int{1}, ref.Blocked) })
		}
		ref := run.stored(t, key)
		assert.Equal(t, []int{1, 0}, ref.Blocked)
		assert.Equal(t, "pmm-agent cannot run the step as root"+still, run.failure(t, backupObserveStep, ref))
	})

	for since, want := range map[time.Duration]StepResultKind{
		backupWatchPatience - time.Minute: StepResultTimedOut, backupWatchPatience: StepResultBlocked,
	} {
		t.Run("answers "+string(want)+" when no pmm-agent has been connected for "+since.String(), func(t *testing.T) {
			t.Parallel()
			run, key := watch(t)
			now := time.Now()
			storeResult(t, run.db, key, encodeJSON(pbmStepRef{
				Backup: testBackupName, Since: &now, Targets: []int{1, 0}, Refused: 9, RefusedAt: new(now.Add(-since)), LastRefusal: &now,
			}))
			run.sends(key+"/0", 1, pbmHostStepDescribeBackup, named, notConnected(1))
			kind, ref := run.tick(t, backupObserveStep, key)
			require.Equal(t, want, kind)
			assert.Equal(t, 1, ref.Dispatch, "the next read goes to another member")
			assert.Equal(t, "no member's pmm-agent is connected"+still, run.failure(t, backupObserveStep, ref))
		})
	}

	// status answers the status read that follows a describe of a running backup.
	status := func(t *testing.T, run backupRun, key, code string) (StepResultKind, pbmStepRef) {
		t.Helper()
		run.readNow(t, key)
		ref := run.stored(t, key)
		run.reads(t, backupObserveStep, key, fmt.Sprintf("%s/%d", key, ref.Dispatch), named, describeResult("running", "running"))
		result := listing(testBackupName)
		result.Snapshots[0].ErrorCode = code
		return run.reads(t, backupObserveStep, key, fmt.Sprintf("%s/%d", key, ref.Dispatch+1), extensionsPbmHostStepParams{}, result)
	}

	t.Run("fails on a backup PBM's status has shown stalled for five minutes", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{Backup: testBackupName, Since: new(time.Now().Add(-backupSoonFor))}))
		for range 3 {
			kind, _ := status(t, run, key, "stalled")
			require.Equal(t, StepResultTimedOut, kind, "three reads within seconds prove nothing")
		}
		run.change(t, key, func(ref *pbmStepRef) { ref.StalledAt = new(ref.StalledAt.Add(-backupStalledFor)) })
		kind, ref := status(t, run, key, "stalled")
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM reports that the backup stopped making progress; PBM may still be running the backup. Resume to look again, "+
			"or abandon this operation; the backup can then be deleted", run.failure(t, backupObserveStep, ref))
		backup := run.record(t, testBackupName)
		assert.Equal(t, models.OmBackupFailed, backup.Status, "so that it can be deleted")
		assert.JSONEq(t, `["stalled"]`, string(backup.Warnings))
	})

	t.Run("does not fail on a stall few reads showed or one that ended", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{Backup: testBackupName, Since: new(time.Now().Add(-backupSoonFor))}))
		status(t, run, key, "stalled")
		run.change(t, key, func(ref *pbmStepRef) { ref.StalledAt = new(ref.StalledAt.Add(-time.Hour)) })
		kind, ref := status(t, run, key, "stalled")
		require.Equal(t, StepResultTimedOut, kind)
		assert.Equal(t, 2, ref.StalledReads)
		kind, ref = status(t, run, key, "")
		require.Equal(t, StepResultTimedOut, kind)
		assert.Zero(t, ref.StalledReads)
		assert.Nil(t, ref.StalledAt)
	})

	t.Run("goes on when PBM's status cannot be read", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{Backup: testBackupName, Since: new(time.Now().Add(-backupSoonFor))}))
		_, ref := run.reads(t, backupObserveStep, key, key+"/0", named, describeResult("running", "running"))
		require.True(t, ref.ReadStatus)
		run.sends(key+"/1", 0, pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted("sub-status"))
		_, ref = run.tick(t, backupObserveStep, key)
		require.True(t, ref.ReadStatus)
		run.ends("sub-status", hostStepObserveFailed, "pbm_unread", nil)
		kind, ref := run.tick(t, backupObserveStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.False(t, ref.ReadStatus)
	})

	t.Run("records that the backup holds some namespaces only", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		selective := describeResult("done", "done")
		selective.Selective = new(true)
		run.reads(t, backupObserveStep, key, key+"/0", named, selective)
		assert.JSONEq(t, `["selective"]`, string(run.record(t, testBackupName).Warnings))
	})

	t.Run("leaves out values no backup has", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		odd := describeResult("done", "done")
		odd.Start, odd.LastWrite, odd.Finish = new(int64(1)), new(int64(1)<<40), new(int64(-1))
		odd.PbmVersion, odd.MongodbVersion = "2.17.0 <b>", strings.Repeat("7", 90)
		kind, _ := run.reads(t, backupObserveStep, key, key+"/0", named, odd)
		require.Equal(t, StepResultOk, kind)
		backup := run.record(t, testBackupName)
		startedAt, _ := models.OmBackupNameTime(testBackupName)
		assert.Equal(t, startedAt, *backup.StartedAt)
		assert.Nil(t, backup.RestoreTo)
		assert.Nil(t, backup.FinishedAt)
		assert.Nil(t, backup.PbmVersion)
		assert.Nil(t, backup.MongodbVersion)
	})

	t.Run("sends a lost read again under a new key", func(t *testing.T) {
		t.Parallel()
		run, key := watch(t)
		run.sends(key+"/0", 1, pbmHostStepDescribeBackup, named, accepted("sub-1"))
		run.tick(t, backupObserveStep, key)
		run.ends("sub-1", hostStepObserveGone, "", nil)
		kind, _ := run.tick(t, backupObserveStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		run.readNow(t, key)
		done := describeResult("done", "done")
		kind, _ = run.reads(t, backupObserveStep, key, key+"/1", named, done)
		assert.Equal(t, StepResultOk, kind)
	})
}

func TestBackupReadInterval(t *testing.T) {
	assert.Equal(t, 15*time.Second, backupReadInterval(0))
	assert.Equal(t, 15*time.Second, backupReadInterval(2*time.Minute-1))
	assert.Equal(t, time.Minute, backupReadInterval(2*time.Minute))
	assert.Equal(t, time.Minute, backupReadInterval(30*time.Minute-1))
	assert.Equal(t, 5*time.Minute, backupReadInterval(30*time.Minute))
}

func TestBackupManifestStep(t *testing.T) {
	t.Parallel()
	finished := func(t *testing.T) (backupRun, string, *models.OmBackup) {
		t.Helper()
		run := newBackupRun(t)
		run.attempt(t, backupObserveStep, models.OmStepSucceeded, pbmStepRef{Backup: testBackupName, Nodes: []string{"node-a:27018"}})
		backup := insertBackup(t, run.db, run.clusterID, testBackupName, func(backup *models.OmBackup) {
			backup.StartedAt, backup.RestoreTo = new(time.Unix(1796824048, 0)), new(time.Unix(1796824055, 0))
			backup.Warnings = []byte(`["start_adopted","ddl_during_backup"]`)
		})
		return run, run.begin(t, backupManifestStep), backup
	}
	params := extensionsPbmHostStepParams{Name: testBackupName, StartTS: 1796824048, LastWriteTS: 1796824055}
	manifestOf := func(t *testing.T, text string) *pbmHostStepResult {
		t.Helper()
		result := &pbmHostStepResult{}
		require.NoError(t, json.Unmarshal([]byte(text), result))
		return result
	}
	stored := func(t *testing.T, run backupRun, backup *models.OmBackup) *models.OmBackupManifest {
		t.Helper()
		manifest := &models.OmBackupManifest{}
		require.NoError(t, run.db.FindByPrimaryKeyTo(manifest, backup.ID))
		return manifest
	}

	t.Run("records the namespaces through the member that dumped them, without validators or filters", func(t *testing.T) {
		t.Parallel()
		run, key, backup := finished(t)
		run.sends(key+"/0", 0, pbmHostStepManifest, params, accepted("sub-1"))
		run.tick(t, backupManifestStep, key)
		run.ends("sub-1", hostStepObserveOk, "", manifestOf(t, `{"kind":"backup_manifest","namespaces_source":"live","namespaces":[
			{"ns":"shop.orders","type":"collection","options":{"timeseries":{"time_field":"at","meta_field":null,"granularity":"hours",
				"bucket_max_span_seconds":2592000,"bucket_rounding_seconds":null},"expire_after_seconds":60,"capped":false,"clustered":true,
				"has_validator":true,"has_collation":false,"other_options":["clusteredIndex","validator"],"validator":{"customer":"canary-value"}},"indexes":[
				{"name":"b_1_a_-1","key":[{"field":"b","order":1},{"field":"a","order":-1}],"unique":true,"sparse":false,"hidden":false,
				 "partial":true,"partial_filter_fields":["email"],"partial_filter_expression":{"email":"canary-value"},
				 "expire_after_seconds":3600,"collation":null,"other_options":["partialFilterExpression"]},
				{"name":"c_1","key":[{"field":"c","order":1}],"unique":false,"sparse":false,"hidden":false,"partial":false,
				 "partial_filter_fields":[],"expire_after_seconds":null,"collation":{"locale":"canary-value"}}]}],
			"namespace_count":1,"index_count":2,"missing_namespaces":[],"ddl_count":null,
			"users":["admin.app"],"roles":null,"structure_changes_after":2,"account_changes_after":null,
			"warnings":["ddl_unknown","namespaces_from_live_read","Not a code","selective","stalled","namespaces_missing"],"truncated":false}`))
		kind, _ := run.tick(t, backupManifestStep, key)
		require.Equal(t, StepResultOk, kind)

		manifest := stored(t, run, backup)
		assert.Equal(t, models.OmBackupNamespacesLive, manifest.NamespacesSource)
		assert.JSONEq(t, `[{"ns":"shop.orders","type":"collection","options":{"timeseries":{"time_field":"at","granularity":"hours",`+
			`"bucket_max_span_seconds":2592000},"expire_after_seconds":60,"capped":false,"clustered":true,"has_validator":true,`+
			`"has_collation":false,"other_options":["clusteredIndex","validator"]},"indexes":[{"name":"b_1_a_-1","other_options":["partialFilterExpression"],"key":[{"field":"b","order":1},{"field":"a","order":-1}],`+
			`"unique":true,"sparse":false,"hidden":false,"partial":true,"partial_filter_fields":["email"],"expire_after_seconds":3600,"has_collation":false},`+
			`{"name":"c_1","key":[{"field":"c","order":1}],"unique":false,"sparse":false,"hidden":false,"partial":false,"has_collation":true,"other_options":null}]}]`,
			string(manifest.Manifest))
		assert.NotContains(t, string(manifest.Manifest), "canary-value")
		assert.Equal(t, int32(1), manifest.NamespaceCount)
		assert.Equal(t, int32(2), manifest.IndexCount)
		assert.False(t, manifest.Truncated)
		assert.JSONEq(t, `["admin.app"]`, string(manifest.Users))
		assert.Nil(t, manifest.Roles, "roles that were not recorded are not an empty list")
		assert.Equal(t, new(int32(2)), manifest.StructureChangesAfter)
		assert.Nil(t, manifest.AccountChangesAfter)
		assert.Nil(t, manifest.ChangedDuring, "namespaces that were not recorded are not none")
		warnings, err := run.record(t, testBackupName).WarningCodes()
		require.NoError(t, err)
		assert.Equal(t, []string{"start_adopted", "ddl_unknown", "namespaces_from_live_read"}, warnings)
	})

	t.Run("records the namespaces that came and went while the backup ran, when the step tells all three", func(t *testing.T) {
		for lists, want := range map[string]string{
			`"namespaces_created":["shop.new"],"namespaces_removed":[],"namespaces_unsettled":["shop.edge"]`: `{"created":["shop.new"],"removed":[],` +
				`"unsettled":["shop.edge"]}`,
			`"namespaces_created":[],"namespaces_removed":[],"namespaces_unsettled":[]`:                       `{"created":[],"removed":[],"unsettled":[]}`,
			`"namespaces_created":["shop.new"],"namespaces_removed":["shop.old"],"namespaces_unsettled":null`: "",
		} {
			got := string(encodeChangedDuring(manifestOf(t, `{"kind":"backup_manifest",`+lists+`}`)))
			assert.Equal(t, want, got)
		}
	})

	t.Run("warns of namespaces at risk and keeps their names for admins", func(t *testing.T) {
		t.Parallel()
		run, _, backup := finished(t)
		record := func(lists string, warnings []string) *omv1.GetBackupRisksResponse {
			require.NoError(t, run.db.InTransaction(func(tx *reform.TX) error {
				return recordBackupManifest(tx, run.clusterID, testBackupName, manifestOf(t, `{"kind":"backup_manifest","namespaces_source":"archive",`+
					`"namespaces":[],"warnings":["namespaces_at_risk","restore_may_stop"]`+lists+`}`))
			}))
			record := run.record(t, testBackupName)
			got, err := record.WarningCodes()
			require.NoError(t, err)
			assert.Equal(t, warnings, got)
			listed, err := backupToProto(record)
			require.NoError(t, err)
			assert.NotContains(t, listed.String(), "shop.")
			resp, err := (&Service{db: run.db}).GetBackupRisks(t.Context(), &omv1.GetBackupRisksRequest{BackupId: backup.ID})
			require.NoError(t, err)
			return resp
		}
		_, err := (&Service{db: run.db}).GetBackupRisks(t.Context(), &omv1.GetBackupRisksRequest{BackupId: "none"})
		assertStatus(t, err, codes.NotFound, "backup none was not found")

		none, err := (&Service{db: run.db}).GetBackupRisks(t.Context(), &omv1.GetBackupRisksRequest{BackupId: backup.ID})
		require.NoError(t, err)
		assert.False(t, none.NamespacesAtRiskKnown || none.RestoreMayStopKnown, "a backup without a manifest is not known either")

		resp := record("", []string{"start_adopted"})
		assert.False(t, resp.NamespacesAtRiskKnown || resp.RestoreMayStopKnown, "a manifest without the lists tells nothing")
		resp = record(`,"namespaces_at_risk":[],"restore_may_stop":null`, []string{"start_adopted"})
		assert.True(t, resp.NamespacesAtRiskKnown)
		assert.False(t, resp.RestoreMayStopKnown, "each list is known for itself")
		resp = record(`,"namespaces_at_risk":["shop.a"],"restore_may_stop":["shop.b"]`, []string{"start_adopted", "namespaces_at_risk", "restore_may_stop"})
		assert.True(t, resp.NamespacesAtRiskKnown && resp.RestoreMayStopKnown)
		assert.Equal(t, []string{"shop.a"}, resp.NamespacesAtRisk)
		assert.Equal(t, []string{"shop.b"}, resp.RestoreMayStop)
		resp = record(`,"namespaces_at_risk":null,"restore_may_stop":null`, []string{"start_adopted", "namespaces_at_risk", "restore_may_stop"})
		assert.Equal(t, []string{"shop.a"}, resp.NamespacesAtRisk, "a later read that cannot tell keeps what is known")
		assert.Equal(t, []string{"shop.b"}, resp.RestoreMayStop)
		resp = record(`,"namespaces_at_risk":[],"restore_may_stop":["shop.b"]`, []string{"start_adopted", "restore_may_stop"})
		assert.Empty(t, resp.NamespacesAtRisk)
		resp = record(`,"namespaces_at_risk":[],"restore_may_stop":[]`, []string{"start_adopted"})
		assert.True(t, resp.NamespacesAtRiskKnown && resp.RestoreMayStopKnown)
		assert.Empty(t, resp.NamespacesAtRisk)
	})

	t.Run("fails on missing namespaces, keeping the manifest, and a resume replaces it", func(t *testing.T) {
		t.Parallel()
		run, key, backup := finished(t)
		run.sends(key+"/0", 0, pbmHostStepManifest, params, accepted("sub-1"))
		run.tick(t, backupManifestStep, key)
		run.ends("sub-1", hostStepObserveOk, "", manifestOf(t, `{"kind":"backup_manifest","namespaces_source":"archive",
			"namespaces":[],"namespace_count":0,"index_count":0,"missing_namespaces":["shop.a","no namespace","shop.b","shop.c","shop.d","shop.e","shop.f"],
			"namespaces_created":["shop.new"],"namespaces_removed":[],"namespaces_unsettled":["shop.edge"],"warnings":[],"truncated":false}`))
		kind, ref := run.tick(t, backupManifestStep, key)
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "the backup lacks 7 namespaces that existed when it ended", run.failure(t, backupManifestStep, ref))
		assert.Equal(t, []string{"shop.a", "shop.b", "shop.c", "shop.d", "shop.e"}, ref.Names)
		ref.Missing = 1
		assert.Equal(t, "the backup lacks 1 namespace that existed when it ended", backupReasonDetail(backupManifestStep, ref))
		assert.JSONEq(t, `[]`, string(stored(t, run, backup).Manifest))
		assert.JSONEq(t, `{"created":["shop.new"],"removed":[],"unsettled":["shop.edge"]}`, string(stored(t, run, backup).ChangedDuring))
		assert.JSONEq(t, `["start_adopted","namespaces_missing"]`, string(run.record(t, testBackupName).Warnings))

		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordBackupManifest(tx, run.clusterID, testBackupName, manifestOf(t, `{"kind":"backup_manifest",
				"namespaces_source":"live","namespaces":[],"namespace_count":7}`))
		}))
		manifest := stored(t, run, backup)
		assert.Equal(t, models.OmBackupNamespacesLive, manifest.NamespacesSource)
		assert.True(t, manifest.Truncated, "a list shorter than its count is truncated")
	})

	for name, cut := range map[string]string{
		"shorter than its count": `"namespace_count":90000,"warnings":[]`,
		"marked as cut":          `"namespace_count":1,"warnings":["namespaces_truncated"]`,
	} {
		t.Run("does not take a list "+name+" for proof of a missing namespace", func(t *testing.T) {
			t.Parallel()
			run, key, _ := finished(t)
			run.sends(key+"/0", 0, pbmHostStepManifest, params, accepted("sub-1"))
			run.tick(t, backupManifestStep, key)
			run.ends("sub-1", hostStepObserveOk, "", manifestOf(t, `{"kind":"backup_manifest","namespaces_source":"archive",
				"namespaces":[{"ns":"shop.a","type":null,"options":null,"indexes":[]}],"missing_namespaces":["shop.b"],"truncated":true,`+cut+`}`))
			kind, _ := run.tick(t, backupManifestStep, key)
			assert.Equal(t, StepResultOk, kind)
			assert.NotContains(t, string(run.record(t, testBackupName).Warnings), "namespaces_missing")
		})
	}

	for name, tc := range map[string]struct {
		manifest string
		warnings string
	}{
		"keeps the mark once the cluster lacks the namespace too": {
			`"namespaces_source":"archive","namespaces":[],"namespace_count":0,"warnings":[]`, `["namespaces_missing"]`,
		},
		"keeps the mark on a read of the cluster's own list": {
			`"namespaces_source":"live","namespaces":[],"namespace_count":0,"warnings":[]`, `["namespaces_missing"]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run, _, _ := finished(t)
			_, err := run.db.Exec(`UPDATE om_backups SET warnings = '["namespaces_missing"]' WHERE name = $1`, testBackupName)
			require.NoError(t, err)
			require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return recordBackupManifest(tx, run.clusterID, testBackupName, manifestOf(t, `{"kind":"backup_manifest",`+tc.manifest+`}`))
			}))
			assert.JSONEq(t, tc.warnings, string(run.record(t, testBackupName).Warnings))
		})
	}

	t.Run("fails at once when the namespaces cannot be read", func(t *testing.T) {
		t.Parallel()
		run, key, _ := finished(t)
		run.sends(key+"/0", 0, pbmHostStepManifest, params, accepted("sub-1"))
		run.tick(t, backupManifestStep, key)
		run.ends("sub-1", hostStepObserveFailed, "manifest_unreadable", nil)
		kind, ref := run.tick(t, backupManifestStep, key)
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "the backup finished, but its namespaces and indexes could not be read", run.failure(t, backupManifestStep, ref))
	})

	t.Run("fails without the backup's last write", func(t *testing.T) {
		t.Parallel()
		run, key, _ := finished(t)
		_, err := run.db.Exec("UPDATE om_backups SET restore_to = NULL WHERE name = $1", testBackupName)
		require.NoError(t, err)
		kind, ref := run.tick(t, backupManifestStep, key)
		assert.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "manifest_unreadable", ref.Reason)
	})
}

// stored returns the reference stored on a step.
func (r backupRun) stored(t *testing.T, key string) pbmStepRef {
	t.Helper()
	var result []byte
	require.NoError(t, r.db.QueryRow("SELECT COALESCE(result, '{}') FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&result))
	return decodeStepRef(t, result)
}

// readNow lets a step's next read run now.
func (r backupRun) readNow(t *testing.T, key string) {
	t.Helper()
	_, err := r.db.Exec("UPDATE om_operation_steps SET result = result - 'read_at' WHERE idempotency_key = $1", key)
	require.NoError(t, err)
}

func TestBackupStepsScrubThePassword(t *testing.T) {
	t.Parallel()
	run := newBackupRun(t)
	leak := `Post "x": mongodb://om_pbm:` + run.password + `@127.0.0.1:27018 ` + run.password
	for step, stepKind := range map[string]string{backupPreflightStep: pbmHostStepStatus, backupStartStep: pbmHostStepBackupStart} {
		key := run.begin(t, step)
		req := run.hostStep(key+"/0", 1, stepKind, extensionsPbmHostStepParams{OS: "ubuntu"}, nil)
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(nil, assertError(leak)).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, step), key)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), run.password)

		storeResult(t, run.db, key, encodeJSON(pbmStepRef{
			SubmissionID: "sub-" + step, Targets: []int{1}, Sent: &backupSendRef{SentAt: time.Now(), Sends: 1},
		}))
		run.backup.On("observeHostStep", mock.Anything, "sub-"+step).Return(nil, assertError(leak)).Once()
		_, _, err = run.executor.Run(t.Context(), run.runPlan(-1, step), key)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), run.password)
	}
}

// assertError is an error with the text.
type assertError string

func (e assertError) Error() string { return string(e) }

func TestBackupDeadline(t *testing.T) {
	t.Parallel()
	timedOut := func(t *testing.T, step string, stepStatus models.OmStepStatus) *string {
		t.Helper()
		run := newBackupRun(t)
		run.attempt(t, step, stepStatus, pbmStepRef{})
		failed := *run.op
		failed.Status, failed.ErrorCode = models.OmOperationFailed, new(reasonOperationTimedOut)
		detail, _ := pbmFailure(run.db.Querier, run.executor.l, &failed)
		return detail
	}

	t.Run("while PMM watched the backup", func(t *testing.T) {
		t.Parallel()
		detail := timedOut(t, backupObserveStep, models.OmStepUnknown)
		require.NotNil(t, detail)
		assert.Equal(t, "the backup did not end within 6 hours; PBM may still be running it. Resume to keep watching it", *detail)
	})

	t.Run("while PMM looked for the backup's start", func(t *testing.T) {
		t.Parallel()
		detail := timedOut(t, backupStartStep, models.OmStepUnknown)
		require.NotNil(t, detail)
		assert.Equal(t, "PMM could not confirm within 6 hours whether the backup started; PBM may be running it. Resume to look for it", *detail)
	})

	t.Run("has no text before the start", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, timedOut(t, backupPreflightStep, models.OmStepUnknown))
	})

	t.Run("has no text right after the start", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, timedOut(t, backupStartStep, models.OmStepSucceeded))
	})

	t.Run("has no text after the watch", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, timedOut(t, backupObserveStep, models.OmStepSucceeded))
	})

	t.Run("logs once when the step cannot be read", func(t *testing.T) {
		logger, hook := logrustest.NewNullLogger()
		op := &models.OmOperation{
			ID: "op-1", Kind: backupRunKind, Status: models.OmOperationFailed, ErrorCode: new(reasonOperationTimedOut),
		}
		detail, _ := pbmFailure(closedOmDB(t).Querier, logrus.NewEntry(logger), op)
		assert.Nil(t, detail)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, "failed to read the steps of a timed-out backup", hook.LastEntry().Message)
	})

	t.Run("a resume watches the same backup again with a new deadline and the lock kept", func(t *testing.T) {
		t.Parallel()
		run := newBackupRun(t)
		kind := BackupRunKind()
		run.attempt(t, backupStartStep, models.OmStepSucceeded, pbmStepRef{Backup: testBackupName})
		insertBackup(t, run.db, run.clusterID, testBackupName, nil)
		_, err := run.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", run.op.ID)
		require.NoError(t, err)
		_, err = run.db.Exec("INSERT INTO om_locks (operation_id, resource_kind, resource_id, mode, acquired_at) "+
			"VALUES ($1, 'pbm_op', $2, 'exclusive', now())", run.op.ID, run.clusterID)
		require.NoError(t, err)
		runner := NewRunner(run.db, run.executor.l, NewOperationRegistry(), nil, nil, nil, nil)
		epoch, err := runner.renewLease(t.Context())
		require.NoError(t, err)
		runner.failExpired(t.Context(), epoch)
		held := func() (count int) {
			require.NoError(t, run.db.QueryRow("SELECT count(*) FROM om_locks WHERE operation_id = $1", run.op.ID).Scan(&count))
			return count
		}
		op, _, err := getOperation(run.db.Querier, run.op.ID)
		require.NoError(t, err)
		require.Equal(t, models.OmOperationFailed, op.Status)
		assert.Equal(t, 1, held())

		resumed, err := resumeOperation(t.Context(), run.db, op, op.Version, kind)
		require.NoError(t, err)
		require.True(t, resumed)
		op, _, err = getOperation(run.db.Querier, run.op.ID)
		require.NoError(t, err)
		assert.Equal(t, models.OmOperationRunning, op.Status)
		assert.WithinDuration(t, time.Now().Add(6*time.Hour), *op.DeadlineAt, time.Minute)

		moved, err := cancelOperation(t.Context(), run.db, op, op.Version, "admin", kind)
		require.NoError(t, err)
		assert.False(t, moved, "a running backup cannot be cancelled")

		_, err = run.db.Exec("UPDATE om_operations SET status = 'failed' WHERE id = $1", op.ID)
		require.NoError(t, err)
		abandoned, err := abandonOperation(t.Context(), run.db, op, op.Version, kind)
		require.NoError(t, err)
		require.True(t, abandoned)
		assert.Zero(t, held())
		assert.NotNil(t, run.record(t, testBackupName), "an abandoned backup keeps its record")
	})
}

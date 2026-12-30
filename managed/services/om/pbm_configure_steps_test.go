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
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// configureRun is a running configure over a cluster storing an S3-compatible storage and its keys.
type configureRun struct {
	pbmRun

	reg      *models.OmSettingsRegistry
	rendered pbmRendered
}

// newConfigureRun seals a running configure of the settings the cluster stores with the given keys.
func newConfigureRun(t *testing.T, db *reform.DB, secretAccessKey string) configureRun {
	t.Helper()
	run := newPbmRun(t, db, pbmConfigureKind)
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(reg, true))
	applyBackupSettings(t, db, reg, models.ClusterSettingTarget(run.clusterID), map[string]string{
		backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, secretAccessKey),
	})
	run.executor.settings = reg
	params := pbmParamsOf(run.op)
	var rendered pbmRendered
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		rendered, _, err = pbmRenderProposed(tx.Querier, reg, params, nil, withScopeLock)
		return err
	}))
	desired, err := pbmConfigOf(rendered)
	require.NoError(t, err)
	params.Configure = &pbmConfigureParams{Desired: desired}
	run.op.Params, err = json.Marshal(params)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", run.op.Params, run.op.ID)
	require.NoError(t, err)
	return configureRun{pbmRun: run, reg: reg, rendered: rendered}
}

// document is the configuration the apply step sends.
func (r configureRun) document() string {
	return string(encodeJSON(r.rendered.Document))
}

func TestPbmConfigApplyStep(t *testing.T) {
	t.Parallel()
	applyParams := func(r configureRun) extensionsPbmHostStepParams {
		return extensionsPbmHostStepParams{OS: "ubuntu", ConfigVersion: pbmParamsOf(r.op).Configure.Desired.Version, StorageKeysOnMembers: true}
	}

	t.Run("sends the document without a storage key, through a secondary first", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		document := run.document()
		assert.NotContains(t, document, "credentials")
		req := run.hostStep(key+"/0", 1, pbmHostStepConfigApply, applyParams(run), &document)
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, "sub-1", ref.SubmissionID)
		assert.Equal(t, 1, ref.MemberIndex, "the member the apply runs through is the one the refresh reads from")

		encoded, err := json.Marshal(req)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), canaryAccessKeyID)
		assert.NotContains(t, string(encoded), canarySecretAccessKey)
		assert.NotContains(t, string(resultJSON), canarySecretAccessKey)
	})

	t.Run("moves to another member while a member's pmm-agent is not connected", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(notConnected(1), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 1, decodeStepRef(t, resultJSON).Dispatch)
		storeResult(t, db, key, resultJSON)

		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 0, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(accepted("sub-2"), nil).Once()
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 0, decodeStepRef(t, resultJSON).MemberIndex)
	})

	t.Run("scrubs the agent password from a dispatch error", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(nil, errors.New("refused "+run.password)).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = refused [redacted]")
	})

	t.Run("fails with settings_changed when the settings no longer give the approved configuration", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		moved := cloneStorage(pmmStorageProto)
		moved.S3.Bucket = "moved"
		applyBackupSettings(t, db, run.reg, models.ClusterSettingTarget(run.clusterID),
			map[string]string{backupStorageKey: storageJSON(t, moved)})
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonSettingsChanged, decodeStepRef(t, resultJSON).Reason)
	})

	t.Run("fails with settings_changed when the stored keys are gone", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		_, err := db.Exec("DELETE FROM om_settings WHERE cluster_id = $1 AND key = $2", run.clusterID, backupCredentialsKey)
		require.NoError(t, err)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonSettingsChanged, decodeStepRef(t, resultJSON).Reason)
	})

	t.Run("fails with typed_keys_closed once typed keys close", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		closed := models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(closed, false))
		run.executor.settings = closed
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, backupTypedKeysClosed, decodeStepRef(t, resultJSON).Reason)
	})

	t.Run("maps om_backup's outcome and keeps the member", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1})
		busy := pbmReasonPbmBusy
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: &busy}, nil).Once()
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonPbmBusy, decodeStepRef(t, resultJSON).Reason)

		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, 1, decodeStepRef(t, resultJSON).MemberIndex)
	})

	t.Run("an apply sealed with storage keys in the configuration is followed to its end, without an error's text", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		params := pbmParamsOf(run.op)
		params.Configure.Desired.SecretIDs = map[string]string{"storage.s3.credentials.access-key-id": params.Configure.Desired.KeyRef}
		params.Configure.Desired.Version = "sealed-with-keys"
		run.op.Params = encodeJSON(params)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(nil, status.Error(codes.Unavailable, "echo "+canarySecretAccessKey)).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "rpc error: code = Unavailable desc = pbm.configure "+run.op.ID+": the apply step could not be observed")

		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()
		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)

		storeResult(t, db, key, encodeJSON(pbmStepRef{}))
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonSettingsChanged, decodeStepRef(t, resultJSON).Reason, "one not sent yet is not sent any more")
	})

	t.Run("a resumed apply goes to the member an earlier dispatch was accepted by", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(run.op.ID, 1),
			Status: models.OmStepFailed, Epoch: 3, Result: []byte(`{"submission_id":"sub-0","reason":"pbm_busy"}`),
		}))
		key := plan.idempotencyKey(run.op.ID, 2)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: key, Status: models.OmStepUnknown, Epoch: 3,
		}))
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 0, decodeStepRef(t, resultJSON).MemberIndex, "the primary-last order is not computed again")
	})

	t.Run("records the member on the step before the dispatch is sent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)
		document := run.document()
		var recorded []byte
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, applyParams(run), &document)).
			Run(func(mock.Arguments) {
				require.NoError(t, db.QueryRow("SELECT result FROM om_operation_steps WHERE idempotency_key = $1", key).Scan(&recorded))
			}).Return(accepted("sub-1"), nil).Once()

		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		ref := decodeStepRef(t, recorded)
		assert.Equal(t, 1, ref.MemberIndex, "the step names the member before om_backup is asked")
		assert.Empty(t, ref.SubmissionID)
		assert.True(t, ref.MayHaveReached)
		assert.Equal(t, decodeStepRef(t, resultJSON).Targets, ref.Targets)
		assert.NotContains(t, string(recorded), canarySecretAccessKey)
	})

	t.Run("a resumed apply stays on the member a dispatch with a lost outcome may have reached", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(run.op.ID, 1),
			Status: models.OmStepFailed, Epoch: 3, Result: []byte(`{"targets":[1,0],"member_index":0,"dispatch":1,"may_have_reached":true}`),
		}))
		key := plan.idempotencyKey(run.op.ID, 2)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: key, Status: models.OmStepUnknown, Epoch: 3,
		}))
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(accepted("sub-1"), nil).Once()

		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, []int{0}, ref.Targets)
		assert.True(t, ref.Sealed)
	})

	t.Run("a sealed member whose pmm-agent stays away blocks naming it", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		since := time.Now().Add(-pbmRefusalWindow - time.Second)
		key := run.step(t, db, plan, pbmStepRef{
			Targets: []int{0}, Sealed: true, Refused: 1, RefusedAt: &since, LastRefusal: new(time.Now().Add(-time.Second)),
		})
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(notConnected(0), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultBlocked, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, hostStepRefusalTargetUnavailable, ref.Reason, "only the sealed member may take the configuration")
		assert.Equal(t, "the pmm-agent on "+pbmTestHosts[0]+", which may have received the configuration, is not connected; "+
			"start it and resume, or abandon this operation and configure PBM again",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	t.Run("a refused dispatch does not seal its member", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(run.op.ID, 1),
			Status: models.OmStepFailed, Epoch: 3,
			Result: []byte(`{"targets":[1,0],"member_index":0,"dispatch":2,"reason":"no_agent_connected"}`),
		}))
		key := plan.idempotencyKey(run.op.ID, 2)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 2, IdempotencyKey: key, Status: models.OmStepUnknown, Epoch: 3,
		}))
		document := run.document()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepConfigApply, applyParams(run), &document)).
			Return(accepted("sub-1"), nil).Once()

		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.False(t, decodeStepRef(t, resultJSON).Sealed, "no member got the document, so the order starts again")
	})

	t.Run("refuses an operation with no sealed configuration", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmConfigureKind)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "pbm.configure "+run.op.ID+": no sealed configuration")
	})

	t.Run("refuses a plan with no member to apply through", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		params := pbmParamsOf(run.op)
		for i := range params.Members {
			params.Members[i].HostStep = false
		}
		var err error
		run.op.Params, err = json.Marshal(params)
		require.NoError(t, err)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		key := run.step(t, db, plan, nil)

		_, _, err = run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "pbm.configure "+run.op.ID+": no member to apply the configuration through")
	})

	t.Run("a step reference that does not decode", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmConfigApplyStep)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(run.op.ID, 1),
			Status: models.OmStepSucceeded, Epoch: 3, Result: []byte(`{"submission_id":"sub-0","member_index":"one"}`),
		}))
		want := "pbm.configure " + run.op.ID + ": failed to read the %s step: " +
			"json: cannot unmarshal string into Go struct field pbmStepRef.member_index of type int"
		_, err := run.executor.sealedApplyMember()
		require.EqualError(t, err, fmt.Sprintf(want, "apply"))
		_, _, err = run.executor.applyFinished(pbmParamsOf(run.op))
		require.EqualError(t, err, fmt.Sprintf(want, pbmConfigApplyStep))
	})
}

func TestPbmConfigureSettle(t *testing.T) {
	t.Parallel()
	started := time.Now().UTC().Add(-time.Minute)
	scan := func(state string) *scanRun { return &scanRun{RunID: "scan-1", Status: state, StartedAt: started} }

	// applied records the apply step as succeeded through member 1 at the given time.
	applied := func(t *testing.T, db *reform.DB, run configureRun, at time.Time) {
		t.Helper()
		plan := run.runPlan(-1, pbmConfigApplyStep)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
			Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: plan.idempotencyKey(run.op.ID, 1),
			Status: models.OmStepSucceeded, Epoch: 3, Result: []byte(`{"member_index":1}`), FinishedAt: &at,
		}))
	}
	// read gives every member a fresh reading and the cluster the read facts, collected after the scan started.
	read := func(run configureRun, cluster map[string]any) {
		for _, memberID := range run.memberIDs {
			run.reader.facts[memberID] = map[string]any{factPbmHostInstalled: true}
			run.reader.at[memberID] = started.Add(time.Second)
		}
		run.reader.facts[run.clusterID] = cluster
		run.reader.at[run.clusterID] = started.Add(time.Second)
	}
	agent := func(host string, ok, storageError bool) map[string]any {
		return map[string]any{"host": host, "ok": ok, "storage_error": storageError}
	}
	settled := func(run configureRun, agents ...any) map[string]any {
		if len(agents) == 0 {
			agents = []any{agent("node-a:27018", true, false), agent("node-b:27018", true, false)}
		}
		return map[string]any{
			factPbmClusterState: pbmStateRead, factPbmClusterConfig: run.rendered.reduced(), factPbmClusterAgents: agents,
		}
	}
	// refreshFrom runs the refresh step from a reference whose scan is already requested.
	refreshFrom := func(t *testing.T, db *reform.DB, run configureRun, ref pbmStepRef, scanState string) (StepResultKind, pbmStepRef) {
		t.Helper()
		plan := run.runPlan(-1, pbmRefreshStep)
		ref.RunID, ref.ScanStartedAt = "scan-1", &started
		key := run.step(t, db, plan, ref)
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanState), nil).Once()
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		return result, decodeStepRef(t, resultJSON)
	}
	// refresh runs the refresh step on a scan already requested at requested.
	refresh := func(t *testing.T, db *reform.DB, run configureRun, requested time.Time, scanState string) (StepResultKind, pbmStepRef) {
		t.Helper()
		return refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested}, scanState)
	}

	t.Run("succeeds once PBM settled on the configuration", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run))

		result, ref := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultOk, result)
		assert.Empty(t, ref.Reason)
	})

	t.Run("waits out PBM's storage check before the first scan", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Second))
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Empty(t, ref.RunID, "no scan is requested yet")
		assert.Equal(t, pbmTestHosts[1], ref.Reader, "the apply is read once and kept")
		require.NotNil(t, ref.AppliedAt)
	})

	t.Run("scans through the member the apply ran through", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-time.Minute))
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[1]).
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunRunning), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
	})

	t.Run("scans again while PBM reads the storage", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		cluster := settled(run)
		cluster[factPbmClusterRunning] = map[string]any{"type": pbmRunningResync, "status": "running"}
		read(run, cluster)

		result, ref := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
		assert.True(t, ref.Resync)
		assert.Equal(t, 1, ref.Dispatch, "a settled scan is followed by a new one")
		assert.Empty(t, ref.RunID)
	})

	t.Run("fails with resync_not_finished when PBM still reads the storage at the end of the wait", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-12*time.Minute))
		cluster := settled(run)
		cluster[factPbmClusterRunning] = map[string]any{"type": pbmRunningResync, "status": "running"}
		read(run, cluster)

		result, ref := refresh(t, db, run, time.Now().Add(-pbmSettleWait-time.Second), scanRunSuccess)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonResyncNotFinished, ref.Reason)
	})

	arbiter := map[string]any{"host": "node-c:27018", "role": "A", "ok": false, "storage_error": false}

	t.Run("an arbiter, which PBM lists as not ok, does not hold it back", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run, agent("node-a:27018", true, false), arbiter, agent("node-b:27018", true, false)))

		result, ref := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultOk, result)
		assert.Empty(t, ref.Reason)
	})

	t.Run("a read that lists only an arbiter is not settled", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run, arbiter))

		result, _ := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
	})

	t.Run("an agent that is not ok is named while the refresh waits and when the wait ends", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-12*time.Minute))
		read(run, settled(run, agent("node-a:27018", true, false), agent("node-gone:27018", false, false), arbiter))
		requested := time.Now().Add(-pbmStorageCheckWait - time.Second)
		result, ref := refresh(t, db, run, requested, scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Reason)
		require.Equal(t, []string{"node-gone:27018"}, ref.Nodes)

		waiting := func(now time.Time) string {
			storeResult(t, db, run.runPlan(-1, pbmRefreshStep).idempotencyKey(run.op.ID, 1), encodeJSON(ref))
			wait, err := pbmWaitingOf(t.Context(), db.Querier, nil, run.op, now)
			require.NoError(t, err)
			if wait.Reason != "" {
				assert.Equal(t, pbmReasonAgentsNotOk, wait.Reason)
			}
			return wait.text(run.op.Kind)
		}
		assert.Empty(t, waiting(requested.Add(pbmStorageCheckWait-time.Second)), "an agent PMM restarted has time to come back")
		assert.Equal(t, "PBM last reported that pbm-agent is not ok on node-gone:27018; check that mongod and pbm-agent run there or, if a host is gone for good, "+
			"remove that host from the replica set", waiting(time.Now()))
	})

	for name, tc := range map[string]struct {
		cluster func(run configureRun) map[string]any
		state   string
		reason  string
		nodes   []string
	}{
		"by the last read": {
			cluster: func(run configureRun) map[string]any {
				return settled(run, agent("node-a:27018", true, false), agent("node-gone:27018", false, false))
			},
			state: scanRunSuccess, reason: pbmReasonAgentsNotOk, nodes: []string{"node-gone:27018"},
		},
		"by the read before, when the last scan still runs": {
			state: scanRunRunning, reason: pbmReasonAgentsNotOk, nodes: []string{"node-before:27018"},
		},
		"by the read before, when the last scan could not read PBM": {
			cluster: func(configureRun) map[string]any { return map[string]any{factPbmClusterState: "error"} },
			state:   scanRunSuccess, reason: pbmReasonAgentsNotOk, nodes: []string{"node-before:27018"},
		},
		"not when the agents came back": {
			cluster: func(run configureRun) map[string]any {
				cluster := settled(run)
				cluster[factPbmClusterStorageNotInitialized] = nil
				return cluster
			},
			state: scanRunSuccess, reason: pbmReasonStateNotRefreshed,
		},
		"not while an agent has a storage error": {
			cluster: func(run configureRun) map[string]any {
				return settled(run, agent("node-a:27018", true, false), agent("node-b:27018", false, true))
			},
			state: scanRunSuccess, reason: pbmReasonStateNotRefreshed,
		},
	} {
		t.Run("a refresh that ran out of time names the agents that are not ok, "+name, func(t *testing.T) {
			db := parallelTestDB(t)
			run := newConfigureRun(t, db, canarySecretAccessKey)
			applied(t, db, run, time.Now().Add(-30*time.Second))
			if tc.cluster != nil {
				read(run, tc.cluster(run))
			}
			requested := time.Now().Add(-pbmSettleWait - time.Second)
			result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, Nodes: []string{"node-before:27018"}}, tc.state)
			assert.Equal(t, StepResultFailed, result)
			assert.Equal(t, tc.reason, ref.Reason)
			assert.Equal(t, tc.nodes, ref.Nodes)
		})
	}

	t.Run("a storage error on its first read scans again", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		read(run, settled(run, agent("node-a:27018", true, true), agent("node-b:27018", true, false)))

		before := time.Now()
		result, ref := refresh(t, db, run, time.Now().Add(-4*time.Minute), scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Reason)
		require.NotNil(t, ref.StorageErrorAt)
		assert.False(t, ref.StorageErrorAt.Before(before), "the error is timed from the read that first shows it")
	})

	t.Run("a storage error that lasts across reads fails with the nodes", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		read(run, settled(run, agent("node-a:27018", true, true), agent("not a node", true, true), agent("node-b:27018", true, false)))

		requested, seen := time.Now().Add(-4*time.Minute), time.Now().Add(-pbmStorageCheckWait-time.Second)
		result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, StorageErrorAt: &seen}, scanRunSuccess)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageUnreachable, ref.Reason)
		assert.Equal(t, []string{"node-a:27018"}, ref.Nodes, "only a host:port reaches the text")
	})

	t.Run("a read without the error clears it", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		requested, seen := time.Now().Add(-4*time.Minute), time.Now().Add(-2*time.Minute)
		read(run, settled(run, agent("node-a:27018", false, false), agent("node-b:27018", true, false)))

		result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, StorageErrorAt: &seen}, scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Nil(t, ref.StorageErrorAt, "an agent without a storage error ends the error")
	})

	t.Run("a settled read after a storage error succeeds", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		requested, seen := time.Now().Add(-4*time.Minute), time.Now().Add(-2*time.Minute)
		read(run, settled(run))

		result, _ := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, StorageErrorAt: &seen}, scanRunSuccess)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("an error seen before the step's own start does not count", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-30*time.Minute))
		read(run, settled(run, agent("node-a:27018", true, true), agent("node-b:27018", true, false)))

		requested, seen := time.Now().Add(-10*time.Second), time.Now().Add(-20*time.Minute)
		result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, StorageErrorAt: &seen}, scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result, "the error before the resume does not count")
		assert.Empty(t, ref.Reason)
	})

	t.Run("a later tick reads the apply from the step reference", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmRefreshStep)
		at := time.Now().Add(-time.Minute)
		key := run.step(t, db, plan, pbmStepRef{AppliedAt: &at, Reader: pbmTestHosts[1]})
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[1]).
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunRunning), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, pbmTestHosts[1], decodeStepRef(t, resultJSON).Reader)
	})

	t.Run("a configuration PBM reports otherwise fails at once", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-30*time.Second))
		cluster := settled(run)
		reduced := run.rendered.reduced()
		storage := reduced["storage"].(map[string]any)
		storage["fields"].(map[string]any)["bucket"] = "other"
		cluster[factPbmClusterConfig] = reduced
		read(run, cluster)

		result, ref := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonConfigNotApplied, ref.Reason)
	})

	t.Run("an agent that is not ok scans again", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run, agent("node-a:27018", false, false), agent("node-b:27018", true, false)))

		result, ref := refresh(t, db, run, time.Now(), scanRunSuccess)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Reason)
	})

	t.Run("a storage PBM has not initialized is a storage error", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		cluster := settled(run)
		cluster[factPbmClusterStorageNotInitialized] = true
		read(run, cluster)

		requested, seen := time.Now().Add(-4*time.Minute), time.Now().Add(-pbmStorageCheckWait-time.Second)
		result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, StorageErrorAt: &seen}, scanRunSuccess)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStorageUnreachable, ref.Reason)
		assert.True(t, ref.NotInitialized)
		assert.Empty(t, ref.Nodes)
		assert.Equal(t, "PBM could not initialize the storage (the bucket may be missing or not writable); fix the storage, then resume",
			pbmReasonDetail(ref, pbmConfigureKind, pbmParamsOf(run.op)))
	})

	for name, tc := range map[string]struct {
		requested time.Time
		want      StepResultKind
		reason    string
	}{
		"a cluster that cannot be read is waited for":                {requested: time.Now(), want: StepResultTimedOut},
		"a cluster that cannot be read fails the refresh at the end": {requested: time.Now().Add(-pbmSettleWait - time.Second), want: StepResultFailed, reason: pbmReasonStateNotRefreshed},
	} {
		t.Run(name, func(t *testing.T) {
			db := parallelTestDB(t)
			run := newConfigureRun(t, db, canarySecretAccessKey)
			applied(t, db, run, time.Now().Add(-20*time.Minute))
			read(run, settled(run))
			run.reader.errs = map[string]error{run.clusterID: errors.New("extensions unavailable")}

			result, ref := refresh(t, db, run, tc.requested, scanRunSuccess)
			assert.Equal(t, tc.want, result)
			assert.Equal(t, tc.reason, ref.Reason)
		})
	}

	// unreadInitialization runs the refresh on a settled read whose storage initialization PBM's log did not give.
	unreadInitialization := func(t *testing.T, ref pbmStepRef) (StepResultKind, pbmStepRef) {
		t.Helper()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-5*time.Minute))
		cluster := settled(run)
		cluster[factPbmClusterStorageNotInitialized] = nil
		read(run, cluster)
		ref.RequestedAt = new(time.Now().Add(-4 * time.Minute))
		return refreshFrom(t, db, run, ref, scanRunSuccess)
	}

	t.Run("a storage whose initialization was not read is not settled and no storage error", func(t *testing.T) {
		result, ref := unreadInitialization(t, pbmStepRef{})
		assert.Equal(t, StepResultTimedOut, result, "the refresh keeps reading")
		assert.Empty(t, ref.Reason)
		assert.Nil(t, ref.StorageErrorAt, "no storage error starts")
	})

	t.Run("a storage whose initialization was not read does not end a storage error", func(t *testing.T) {
		seen := time.Now().Add(-30 * time.Second)
		result, ref := unreadInitialization(t, pbmStepRef{StorageErrorAt: &seen})
		assert.Equal(t, StepResultTimedOut, result)
		require.NotNil(t, ref.StorageErrorAt)
		assert.True(t, seen.Equal(*ref.StorageErrorAt))
	})

	t.Run("a partial scan that read the reader succeeds and names the member it did not read", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run))
		run.reader.at[run.memberIDs[0]] = started.Add(-time.Hour)

		result, ref := refresh(t, db, run, time.Now(), scanRunPartial)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, []string{pbmTestHosts[0]}, ref.Unread)
	})

	t.Run("a running scan that has not read a member is waited for", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run))
		run.reader.at[run.memberIDs[0]] = started.Add(-time.Hour)

		result, ref := refresh(t, db, run, time.Now().Add(-pbmSettleWait-time.Second), scanRunRunning)
		assert.Equal(t, StepResultFailed, result, "a member no ended scan excused is not named at the end of the wait")
		assert.Equal(t, pbmReasonStateNotRefreshed, ref.Reason)
	})

	t.Run("never succeeds without the reader", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run))
		run.reader.at[run.memberIDs[1]] = started.Add(-time.Hour)

		result, ref := refresh(t, db, run, time.Now().Add(-time.Minute), scanRunPartial)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Empty(t, ref.Unread)
		assert.Equal(t, 1, ref.Dispatch, "a partial scan is followed by a new one")
		assert.Empty(t, ref.RunID)
	})

	t.Run("never succeeds without a fresh cluster read", func(t *testing.T) {
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		applied(t, db, run, time.Now().Add(-2*time.Minute))
		read(run, settled(run))
		run.reader.at[run.clusterID] = started.Add(-time.Hour)

		requested := time.Now()
		result, ref := refreshFrom(t, db, run, pbmStepRef{RequestedAt: &requested, ScanRequestedAt: &requested}, scanRunPartial)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Zero(t, ref.Dispatch, "a new scan waits for the request floor")
		assert.Equal(t, "scan-1", ref.RunID)
	})
}

func TestPbmConfigureResumeAfterStorageFailure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newConfigureRun(t, db, canarySecretAccessKey)
	kind := PbmConfigureKind(run.reg)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	acquireLease(t, db.Querier, "earlier-driver")
	epoch := acquireLease(t, db.Querier, "driver")
	require.Equal(t, int64(3), epoch, "the driver is the leader that stamped the steps")
	verify, apply, refresh := run.runPlan(-1, pbmVerifyStep), run.runPlan(-1, pbmConfigApplyStep), run.runPlan(-1, pbmRefreshStep)
	run.step(t, db, verify, nil)
	run.step(t, db, apply, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1, Targets: []int{1, 0}})
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() - interval '5 minutes' WHERE operation_id = $2",
		models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)

	readings := func(at time.Time, notInitialized bool) {
		for _, memberID := range run.memberIDs {
			run.reader.facts[memberID] = map[string]any{factAgentElevation: elevationRoot, factPbmHostInstalled: true}
			run.reader.at[memberID] = at
		}
		run.reader.facts[run.clusterID] = map[string]any{
			factPbmClusterState: pbmStateRead, factPbmClusterConfig: run.rendered.reduced(),
			factPbmClusterStorageNotInitialized: notInitialized,
			factPbmClusterAgents: []any{
				map[string]any{"host": "node-a:27018", "ok": true}, map[string]any{"host": "node-b:27018", "ok": true},
			},
		}
		run.reader.at[run.clusterID] = at
	}
	started := time.Now().UTC().Add(-time.Minute)
	readings(started.Add(time.Second), true)
	run.step(t, db, refresh, pbmStepRef{
		RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-4 * time.Minute)),
		StorageErrorAt: new(time.Now().Add(-pbmStorageCheckWait - time.Second)), AppliedAt: new(time.Now().Add(-5 * time.Minute)),
		Reader: pbmTestHosts[1],
	})
	run.scans.On("getScanRun", mock.Anything, "scan-1").Return(&scanRun{RunID: "scan-1", Status: scanRunSuccess, StartedAt: started}, nil).Once()

	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	require.Equal(t, RunStepFailed, outcome)
	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	detail, _ := pbmFailure(db.Querier, run.executor.l, op)
	require.NotNil(t, detail)
	assert.Equal(t, "PBM could not initialize the storage (the bucket may be missing or not writable); fix the storage, then resume", *detail)

	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)

	document := run.document()
	req := run.hostStep(apply.idempotencyKey(run.op.ID, 2)+"/0", 1, pbmHostStepConfigApply,
		extensionsPbmHostStepParams{OS: "ubuntu", ConfigVersion: pbmParamsOf(run.op).Configure.Desired.Version, StorageKeysOnMembers: true}, &document)
	req.Epoch = epoch
	run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-2"), nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome, "the resume applies the configuration again, through the member it went to")

	run.backup.On("observeHostStep", mock.Anything, "sub-2").Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)
	_, err = db.Exec("UPDATE om_operation_steps SET finished_at = now() - interval '1 minute' WHERE idempotency_key = $1",
		apply.idempotencyKey(run.op.ID, 2))
	require.NoError(t, err)

	rescan := time.Now().UTC()
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, refresh.idempotencyKey(run.op.ID, 2)+"/0", pbmTestHosts[1]).
		Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: rescan}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-2").
		Run(func(mock.Arguments) { readings(rescan.Add(time.Second), false) }).
		Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: rescan}, nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome, "the refresh follows the new apply")

	var attempts []string
	rows, err := db.Query("SELECT step, attempt, status, COALESCE(result->>'reason', '') FROM om_operation_steps "+
		"WHERE operation_id = $1 AND step <> $2 ORDER BY step, attempt", run.op.ID, pbmVerifyStep)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var step, stepStatus, reason string
		var attempt int
		require.NoError(t, rows.Scan(&step, &attempt, &stepStatus, &reason))
		attempts = append(attempts, fmt.Sprintf("%s/%d %s %s", step, attempt, stepStatus, reason))
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{
		pbmConfigApplyStep + "/1 succeeded ",
		pbmConfigApplyStep + "/2 succeeded ",
		pbmRefreshStep + "/1 failed " + pbmReasonStorageUnreachable,
		pbmRefreshStep + "/2 succeeded ",
	}, attempts, "the first apply keeps its record and the second records the re-apply")
}

func TestForgetUnsent(t *testing.T) {
	executor := &pbmStepExecutor{db: closedOmDB(t), op: &models.OmOperation{ID: "op-1", Kind: pbmConfigureKind}}
	err := executor.forgetUnsent("step-1", pbmStepRef{MayHaveReached: true}, pbmStepRef{}, &unsentError{err: errConnectionReset})
	require.EqualError(t, err, "connection reset\npbm.configure op-1: failed to record the step reference: sql: database is closed")
}

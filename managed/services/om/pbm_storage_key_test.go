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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/common/model"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// otherKeyRef is the id of a typed key other than the one a test's settings hold.
const otherKeyRef = "44444444-4444-4444-8444-444444444444"

// setKeyPlan seals what the run does with the storage keys.
func (r configureRun) setKeyPlan(t *testing.T, db *reform.DB, plan *pbmKeyPlan) {
	t.Helper()
	params := pbmParamsOf(r.op)
	params.Keys = plan
	r.op.Params = encodeJSON(params)
	_, err := db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", r.op.Params, r.op.ID)
	require.NoError(t, err)
}

// newKeyRun is a running configure that puts the cluster's typed key on both members, the second first.
func newKeyRun(t *testing.T, db *reform.DB, check bool) configureRun {
	t.Helper()
	run := newConfigureRun(t, db, canarySecretAccessKey)
	plan := &pbmKeyPlan{
		Action: storageKeyPut, KeyRef: run.rendered.KeyRef, Scope: models.OmSettingSourceCluster,
		StorageID: pbmStorageID(run.rendered.Document), Check: check, Members: []string{run.memberIDs[1], run.memberIDs[0]},
	}
	run.setKeyPlan(t, db, plan)
	if check {
		for _, member := range pbmParamsOf(run.op).Members {
			putStorageKey(t, db, run.op, member, otherKeyRef)
		}
	}
	return run
}

// putParams are the parameters of the run's put on a member.
func (r configureRun) putParams() extensionsPbmHostStepParams {
	keys := pbmParamsOf(r.op).Keys
	params := extensionsPbmHostStepParams{
		OS: "ubuntu", Action: "put", KeyRef: keys.KeyRef, StorageID: keys.StorageID, OperationID: r.op.ID, Check: keys.Check,
		SettledCommands: []string{},
	}
	if keys.Check {
		params.ExpectedRef = otherKeyRef
	}
	return params
}

// putSecret is the typed key as a put carries it.
var putSecret = `{"access_key_id":"` + canaryAccessKeyID + `","secret_access_key":"` + canarySecretAccessKey + `"}`

// keyResult is om_backup's answer about a finished storage key step.
func keyResult(t *testing.T, status, reason, result string) *extensionsPbmHostStepObservation {
	t.Helper()
	obs := &extensionsPbmHostStepObservation{Status: status}
	if reason != "" {
		obs.Reason = &reason
	}
	if result != "" {
		require.NoError(t, json.Unmarshal([]byte(result), &obs.Result))
	}
	return obs
}

// planSteps lists an operation's steps, a member's as step/member.
func planSteps(op *models.OmOperation) []string {
	plans := pbmConfigureSteps(op)
	steps := make([]string, 0, len(plans))
	for _, plan := range plans {
		name := plan.Step
		if plan.TargetKind == models.OmStepTargetMember {
			name += "/" + plan.TargetID
		}
		steps = append(steps, name)
	}
	return steps
}

func TestPbmStorageKeySteps(t *testing.T) {
	t.Parallel()
	member := func(id string) pbmMember { return pbmMember{MemberID: id, HostStep: true} }
	params := pbmParams{ReplicaSetID: "rs", Members: []pbmMember{member("a"), member("b"), member("c")}}
	s3 := map[string]any{"storage": map[string]any{"type": "s3"}}
	fs := map[string]any{"storage": map[string]any{"type": "filesystem"}}
	order := []string{"b", "c", "a"}
	for name, tc := range map[string]struct {
		document map[string]any
		keys     *pbmKeyPlan
		want     []string
	}{
		"host keys as before": {s3, nil, []string{"pbm_verify", "pbm_config_apply", "refresh_backup_state"}},
		"a first typed key": {
			s3, &pbmKeyPlan{Action: storageKeyPut, Members: order},
			[]string{"pbm_verify", "pbm_storage_key/b", "pbm_storage_key/c", "pbm_storage_key/a", "pbm_config_apply", "refresh_backup_state"},
		},
		"a new key for the same storage": {
			s3, &pbmKeyPlan{Action: storageKeyPut, Check: true, Members: order},
			[]string{"pbm_verify", "pbm_storage_key/b", "pbm_storage_key/c", "pbm_storage_key/a", "refresh_backup_state"},
		},
		"host keys in place of typed ones": {
			s3, &pbmKeyPlan{Action: storageKeyRemove, Check: true, Members: order},
			[]string{"pbm_verify", "pbm_storage_key/b", "pbm_storage_key/c", "pbm_storage_key/a", "refresh_backup_state"},
		},
		"a filesystem in place of typed keys": {
			fs, &pbmKeyPlan{Action: storageKeyRemove, Members: order},
			[]string{
				"pbm_verify", "pbm_fs_check", "pbm_storage_key/b", "pbm_storage_key/c", "pbm_storage_key/a", "pbm_config_apply", "refresh_backup_state",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			params := params
			params.Configure = &pbmConfigureParams{Desired: models.AcceptedBackupConfig{Document: tc.document}}
			params.Keys = tc.keys
			op := &models.OmOperation{Kind: pbmConfigureKind, Params: encodeJSON(params)}
			assert.Equal(t, tc.want, planSteps(op))
			want := pbmDeadline
			if tc.keys != nil {
				want += 30 * time.Minute
			}
			assert.Equal(t, want, PbmConfigureKind(nil).deadline(op))
		})
	}
}

func TestPbmStorageID(t *testing.T) {
	t.Parallel()
	document := func(change func(s3 map[string]any)) map[string]any {
		s3 := map[string]any{"bucket": "b", "prefix": "p", "region": "r", "endpointUrl": "https://s3.lab", "forcePathStyle": true}
		change(s3)
		return map[string]any{"storage": map[string]any{"type": "s3", "s3": s3}, "pitr": map[string]any{"enabled": false}}
	}
	id := pbmStorageID(document(func(map[string]any) {}))
	assert.Regexp(t, "^[0-9a-f]{64}$", id)
	assert.Equal(t, id, pbmStorageID(document(func(s3 map[string]any) { s3["maxUploadParts"] = 1 })), "only what places the storage counts")
	for _, key := range []string{"bucket", "prefix", "region", "endpointUrl", "forcePathStyle"} {
		assert.NotEqual(t, id, pbmStorageID(document(func(s3 map[string]any) { delete(s3, key) })), key)
	}
}

func TestPbmStorageKeyStep(t *testing.T) {
	t.Parallel()
	t.Run("sends the key only as the secret and marks the settled restore commands", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, true)
		require.NoError(t, db.Insert(&models.OmRestoreCommands{ClusterID: run.clusterID, Recorded: []byte(`["66b", "66c"]`)}))
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, nil)
		params := run.putParams()
		params.SettledCommands = []string{"66c", "66b"}
		req := run.hostStep(key+"/0", 1, "pbm_storage_key", params, &putSecret)
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id":"sub-1","member_index":1}`, string(resultJSON))
		req.Secret = nil
		for _, text := range []string{string(encodeJSON(req)), string(resultJSON), string(run.op.Params)} {
			assert.NotContains(t, text, canaryAccessKeyID)
			assert.NotContains(t, text, canarySecretAccessKey)
		}
	})

	t.Run("a removal sends no secret and needs no key in PMM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		putStorageKey(t, db, run.op, pbmParamsOf(run.op).Members[0], otherKeyRef)
		unanswered, pending, neverSent := uuid.NewString(), uuid.NewString(), uuid.NewString()
		sent := insertPbmOp(t, db, run.pbmCluster, pbmConfigureKind, models.OmOperationSucceeded)
		_, err := db.Exec("UPDATE om_operations SET params = params || jsonb_build_object('keys', jsonb_build_object('key_ref', $1::text)) WHERE id = $2", unanswered, sent.ID)
		require.NoError(t, err)
		sent.Params = run.op.Params
		insertStepResult(t, db, sent, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			params := pbmParams{ClusterID: run.clusterID, Keys: &pbmKeyPlan{Action: storageKeyPut, KeyRef: pending}}
			_, err := planStorageKeyItems(tx, run.op, params, pbmParamsOf(run.op).Members[1])
			return err
		}))
		require.NoError(t, db.Insert(&models.OmStorageKeyID{KeyRef: otherKeyRef, AccessKeyID: "replaced"}))
		require.NoError(t, db.Insert(&models.OmStorageKeyID{KeyRef: unanswered, AccessKeyID: "unanswered"}))
		require.NoError(t, db.Insert(&models.OmStorageKeyID{KeyRef: pending, AccessKeyID: "pending"}))
		require.NoError(t, db.Insert(&models.OmStorageKeyID{KeyRef: neverSent, AccessKeyID: "never sent"}))
		_, err = db.Exec("INSERT INTO om_storage_key_answers (key_ref, answered_by, answered_at, secret_changed) VALUES ($1, 'admin', now(), false), ($2, 'admin', now(), false)",
			otherKeyRef, pending)
		require.NoError(t, err)
		run.setKeyPlan(t, db, &pbmKeyPlan{Action: storageKeyRemove, Members: run.memberIDs})
		plan := run.runPlan(0, pbmStorageKeyStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, "pbm_storage_key", extensionsPbmHostStepParams{
			OS: "ubuntu", Action: "remove", ExpectedRef: otherKeyRef, OperationID: run.op.ID, SettledCommands: []string{},
		}, nil)).Return(accepted("sub-1"), nil).Once()
		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		require.NoError(t, dropStorageKeyIDs(db.Querier))
		assert.ElementsMatch(t, []string{otherKeyRef, unanswered, pending}, keptKeyIDs(t, db), "a host may still have the keys but the one that no step sent")

		storeResult(t, db, key, resultJSON)
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(keyResult(t, hostStepObserveOk, "",
			`{"kind":"pbm_storage_key","result":"removed","key_ref":null,"previous":"none"}`), nil).Once()
		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Empty(t, memberKeyItems(t, db, run.memberIDs[0]))
		assert.ElementsMatch(t, []string{unanswered, pending}, keptKeyIDs(t, db), "nothing names the replaced key any more")
	})

	for name, tc := range map[string]struct {
		status, reason, result string
		want                   StepResultKind
		wantRef                pbmStepRef
	}{
		"a stored key": {status: hostStepObserveOk, result: `{"kind":"pbm_storage_key","result":"stored","key_ref":"KEY","previous":"none"}`, want: StepResultOk},
		"a key that was there": {
			status: hostStepObserveOk, result: `{"kind":"pbm_storage_key","result":"unchanged","key_ref":"KEY","previous":"none"}`, want: StepResultOk,
		},
		"a success that names another key": {
			status: hostStepObserveOk, result: `{"kind":"pbm_storage_key","result":"stored","key_ref":"` + otherKeyRef + `","previous":"none"}`,
			want: StepResultFailed, wantRef: pbmStepRef{Reason: "invalid_result"},
		},
		"a success that removed the key": {
			status: hostStepObserveOk, result: `{"kind":"pbm_storage_key","result":"removed","key_ref":null,"previous":"none"}`,
			want: StepResultFailed, wantRef: pbmStepRef{Reason: "invalid_result"},
		},
		"a success without a result": {
			status: hostStepObserveOk, want: StepResultFailed, wantRef: pbmStepRef{Reason: "invalid_result"},
		},
		"a refused key with the previous one back": {
			status: hostStepObserveFailed, reason: "storage_key_refused",
			result: `{"kind":"pbm_storage_key","result":null,"key_ref":"` + otherKeyRef + `","previous":"restored"}`,
			want:   StepResultFailed, wantRef: pbmStepRef{Reason: "storage_key_refused", PreviousKey: "restored"},
		},
		"a state PMM does not know is not kept": {
			status: hostStepObserveFailed, reason: "put_back_failed", result: `{"kind":"pbm_storage_key","key_ref":null,"previous":"odd words"}`,
			want: StepResultFailed, wantRef: pbmStepRef{Reason: "put_back_failed"},
		},
		"a refusal before anything changed": {
			status: hostStepObserveFailed, reason: "pbm_busy", want: StepResultFailed, wantRef: pbmStepRef{Reason: "pbm_busy"},
		},
	} {
		t.Run("reads "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newKeyRun(t, db, true)
			plan := run.runPlan(1, pbmStorageKeyStep)
			key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1})
			run.backup.On("observeHostStep", mock.Anything, "sub-1").
				Return(keyResult(t, tc.status, tc.reason, strings.ReplaceAll(tc.result, "KEY", run.rendered.KeyRef)), nil).Once()

			result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, tc.want, result)
			tc.wantRef.SubmissionID, tc.wantRef.MemberIndex = "sub-1", 1
			assert.Equal(t, tc.wantRef, decodeStepRef(t, resultJSON))
		})
	}

	t.Run("scrubs both halves and the secret from a dispatch and an observe error", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, nil)
		inBase64 := base64.StdEncoding.EncodeToString([]byte(putSecret))
		leak := errors.New("id " + canaryAccessKeyID + " key " + canarySecretAccessKey + " all " + putSecret + " pw " + run.password + " b64 " + inBase64)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepStorageKey, run.putParams(), &putSecret)).
			Return(nil, leak).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		clean := func(err error) {
			t.Helper()
			require.Error(t, err)
			for _, secret := range []string{canaryAccessKeyID, canarySecretAccessKey, run.password, inBase64[8:40]} {
				assert.NotContains(t, err.Error(), secret)
			}
			assert.Contains(t, err.Error(), "id [redacted] key [redacted] all ")
		}
		clean(err)

		storeResult(t, db, key, encodeJSON(pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1}))
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(nil, leak).Once()
		_, _, err = run.executor.Run(t.Context(), plan, key)
		clean(err)
	})

	t.Run("reads a step in flight after its key is gone, without an error's text", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		dropKey(t, db, run)
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(nil, errors.New("echo "+canarySecretAccessKey)).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = pbm.configure "+run.op.ID+": the storage key step could not be observed")

		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(keyResult(t, hostStepObserveOk, "",
			`{"kind":"pbm_storage_key","result":"stored","key_ref":"`+run.rendered.KeyRef+`","previous":"none"}`), nil).Once()
		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("reads a step in flight after typed keys were closed, without an error's text", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		closed := models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(closed, false))
		run.executor.settings = closed
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(nil, errors.New("echo "+canarySecretAccessKey)).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = pbm.configure "+run.op.ID+": the storage key step could not be observed")
	})

	t.Run("sends a key with characters that encoders escape as it is, and scrubs each form of it", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		const odd = "bk7&canary<secret>/9f8e7d6c+5b4a="
		run := newConfigureRun(t, db, odd)
		run.setKeyPlan(t, db, &pbmKeyPlan{
			Action: storageKeyPut, KeyRef: run.rendered.KeyRef, Scope: models.OmSettingSourceCluster,
			StorageID: pbmStorageID(run.rendered.Document), Members: run.memberIDs,
		})
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, nil)
		secret := string(encodeJSON(map[string]string{"access_key_id": canaryAccessKeyID, "secret_access_key": odd}))
		echo := errors.New(strings.Join([]string{
			odd, `bk7\u0026canary\u003csecret\u003e/9f8e7d6c+5b4a=`, `bk7&canary<secret>\/9f8e7d6c+5b4a=`, `bk7\u0026canary\u003Csecret\u003E\/9f8e7d6c+5b4a=`,
			base64.StdEncoding.EncodeToString([]byte(odd)),
		}, " | "))
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepStorageKey, run.putParams(), &secret)).
			Return(nil, echo).Once()
		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "canary")
		assert.NotContains(t, err.Error(), "9f8e7d6c")
		assert.NotContains(t, err.Error(), base64.StdEncoding.EncodeToString([]byte(odd))[4:30])
	})

	t.Run("waits for a member whose pmm-agent is not connected", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		plan := run.runPlan(1, pbmStorageKeyStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepStorageKey, run.putParams(), &putSecret)).
			Return(notConnected(1), nil).Once()
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 1, decodeStepRef(t, resultJSON).MemberIndex, "no other member takes the step")
	})

	t.Run("refuses an operation without a key plan", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(1, pbmStorageKeyStep)
		_, _, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
		require.EqualError(t, err, "pbm.configure "+run.op.ID+": no sealed storage key plan for member "+run.memberIDs[1])
	})
}

// dropKey removes the run's typed key from PMM.
func dropKey(t *testing.T, db *reform.DB, run configureRun) {
	t.Helper()
	_, err := db.Exec("DELETE FROM om_settings WHERE cluster_id = $1 AND key = $2", run.clusterID, backupCredentialsKey)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM om_secrets WHERE id = $1", run.rendered.KeyRef)
	require.NoError(t, err)
}

func TestConfirmedStorageKey(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(t *testing.T, db *reform.DB, run *configureRun)
		reason string
	}{
		"is gone": {func(t *testing.T, db *reform.DB, run *configureRun) {
			t.Helper()
			dropKey(t, db, *run)
		}, "key_ref_missing"},
		"was replaced by another": {func(t *testing.T, db *reform.DB, run *configureRun) {
			t.Helper()
			applyBackupSettings(t, db, run.reg, models.ClusterSettingTarget(run.clusterID),
				map[string]string{backupCredentialsKey: keysJSON("AKIAOTHER", "other")})
		}, "key_ref_missing"},
		"is a key of another scope": {func(t *testing.T, db *reform.DB, run *configureRun) {
			t.Helper()
			plan := *pbmParamsOf(run.op).Keys
			plan.Scope = models.OmSettingSourceProject
			run.setKeyPlan(t, db, &plan)
		}, "key_ref_missing"},
		"breaks the rules of a typed key": {func(t *testing.T, db *reform.DB, run *configureRun) {
			t.Helper()
			row, err := db.SelectOneFrom(models.OmSecretTable, "WHERE id = $1", pbmParamsOf(run.op).Keys.KeyRef)
			require.NoError(t, err)
			secret := row.(*models.OmSecret)
			secret.Payload = `{"access_key_id":"two words","secret_access_key":"x"}`
			require.NoError(t, db.Update(secret))
		}, "storage_key_invalid"},
		"may not be read any more": {func(t *testing.T, _ *reform.DB, run *configureRun) {
			t.Helper()
			closed := models.NewOmSettingsRegistry()
			require.NoError(t, registerBackupSettings(closed, false))
			run.executor.settings = closed
		}, backupTypedKeysClosed},
	} {
		t.Run("stops every step before it is sent when it "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newKeyRun(t, db, false)
			tc.change(t, db, &run)
			for _, plan := range []StepPlan{
				run.runPlan(-1, pbmVerifyStep), run.runPlan(1, pbmStorageKeyStep), run.runPlan(-1, pbmConfigApplyStep),
			} {
				result, resultJSON, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
				require.NoError(t, err)
				assert.Equal(t, StepResultFailed, result)
				assert.JSONEq(t, `{"reason":"`+tc.reason+`"}`, string(resultJSON), plan.Step)
			}
		})
	}
	t.Run("waits for a change of the settings the key belongs to", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			require.NoError(t, models.LockOmSettingScope(tx.Querier, models.ClusterSettingTarget(run.clusterID)))
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			_, _, err := run.executor.confirmedStorageKey(ctx, pbmParamsOf(run.op))
			require.ErrorContains(t, err, "failed to lock the settings scope")
			return nil
		}))
	})
	assert.Equal(t, "the storage key confirmed for this change is no longer in PMM; abandon the change and configure again",
		pbmReasonDetail(pbmStepRef{Reason: pbmReasonKeyRefMissing}, pbmConfigureKind, pbmParams{}))
}

// applyConfigure confirms the configure and records it as the cluster's applied configuration, which PBM reports back.
func (f configureFixture) applyConfigure(t *testing.T, reader *fakeFactReader, op *models.OmOperation) {
	t.Helper()
	require.NoError(t, f.confirm(t, op))
	f.recordApplied(t, reader, op)
}

// recordApplied records a confirmed configure as the cluster's applied configuration, which PBM reports back.
func (f configureFixture) recordApplied(t *testing.T, reader *fakeFactReader, op *models.OmOperation) {
	t.Helper()
	runHook(t, f.svc.db, pbmConfigureOnSucceeded, op)
	_, err := f.svc.db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
	if pbmPutsKey(pbmParamsOf(op)) {
		for _, member := range pbmParamsOf(op).Members {
			putStorageKey(t, f.svc.db, op, member, pbmParamsOf(op).Keys.KeyRef)
		}
	}
	reader.facts[f.clusterID] = map[string]any{
		factPbmClusterState: pbmStateRead, factPbmClusterConfig: pbmRendered{Document: pbmParamsOf(op).Configure.Desired.Document}.reduced(),
	}
}

// newKeyFixture is a configure fixture whose cluster runs with a typed key PMM applied, and the reader of its state.
func newKeyFixture(t *testing.T, db *reform.DB) (configureFixture, *fakeFactReader, *models.OmOperation) {
	t.Helper()
	f := newConfigureFixture(t, db, defaultPBMVersion)
	reader := &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}, errs: map[string]error{}}
	f.svc.pbmFactReader = reader
	first := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
	f.applyConfigure(t, reader, first)
	return f, reader, first
}

func TestPlanStorageKeys(t *testing.T) {
	t.Parallel()
	impact := func(t *testing.T, f configureFixture, op *models.OmOperation) []string {
		t.Helper()
		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		return plan.Impact
	}

	t.Run("puts a first key on every member, then applies", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		_, _, first := newKeyFixture(t, db)
		params := pbmParamsOf(first)
		assert.Equal(t, &pbmKeyPlan{
			Action: storageKeyPut, KeyRef: params.Configure.Desired.KeyRef, Scope: models.OmSettingSourceCluster,
			StorageID: pbmStorageID(params.Configure.Desired.Document), Members: []string{params.Members[0].MemberID, params.Members[1].MemberID},
		}, params.Keys)
	})

	t.Run("replaces the key of the same storage without an apply", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _, first := newKeyFixture(t, db)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("ROTATED")})
		keys := pbmParamsOf(op).Keys
		require.NotNil(t, keys)
		assert.True(t, keys.Check)
		assert.Equal(t, pbmParamsOf(first).Keys.StorageID, keys.StorageID)
		assert.NotEqual(t, pbmParamsOf(first).Keys.KeyRef, keys.KeyRef)
		assert.Equal(t, []string{pbmImpactKeysOnly, pbmImpactKeys}, impact(t, f, op))
	})

	t.Run("applies again when PBM's configuration is not known to be in place", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, reader, _ := newKeyFixture(t, db)
		applied := encodeJSON(reader.facts[f.clusterID])
		config := func(facts map[string]any) map[string]any { return facts[factPbmClusterConfig].(map[string]any) }
		for name, change := range map[string]func(facts map[string]any){
			"not read":        func(facts map[string]any) { facts[factPbmClusterState] = "failed" },
			"a failed read":   func(facts map[string]any) { clear(facts); reader.errs[f.clusterID] = errConnectionReset },
			"changed by hand": func(facts map[string]any) { config(facts)["pitr.enabled"] = true },
			"keys PBM holds": func(facts map[string]any) {
				storage := config(facts)["storage"].(map[string]any)
				storage["secrets"].(map[string]any)["credentials.access-key-id"] = pbmSecretSet
			},
		} {
			delete(reader.errs, f.clusterID)
			var facts map[string]any
			require.NoError(t, json.Unmarshal(applied, &facts))
			change(facts)
			reader.facts[f.clusterID] = facts
			op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("ROTATED")})
			assert.False(t, pbmParamsOf(op).Keys.Check, name)
			assert.NotEmpty(t, pbmParamsOf(op).Keys.StorageID, name)
			_, err := db.Exec("UPDATE om_operations SET status = 'cancelled', finished_at = now() WHERE id = $1", op.ID)
			require.NoError(t, err)
		}
	})

	t.Run("applies again when nothing changes, or when PBM has to read the storage again", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, reader, first := newKeyFixture(t, db)
		applied := encodeJSON(reader.facts[f.clusterID])
		cancel := func(op *models.OmOperation) {
			t.Helper()
			_, err := db.Exec("UPDATE om_operations SET status = 'cancelled', finished_at = now() WHERE id = $1", op.ID)
			require.NoError(t, err)
		}
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)
		assert.Equal(t, pbmParamsOf(first).Keys.KeyRef, pbmParamsOf(op).Keys.KeyRef)
		assert.False(t, pbmParamsOf(op).Keys.Check, "nothing changes")
		assert.Contains(t, planSteps(op), pbmConfigApplyStep)
		cancel(op)

		for name, tc := range map[string]struct {
			fact  string
			value any
			keep  bool
		}{
			"a stalled restore":                 {fact: factPbmClusterRunning, value: map[string]any{"type": "restore", "stalled": true}},
			"a stalled resync":                  {fact: factPbmClusterRunning, value: map[string]any{"type": pbmRunningResync, "stalled": true}},
			"a running delete":                  {fact: factPbmClusterRunning, value: map[string]any{"type": "delete"}},
			"a storage PBM did not initialize":  {fact: factPbmClusterStorageNotInitialized, value: true},
			"a storage it may have initialized": {fact: factPbmClusterStorageNotInitialized},
			"nothing running":                   {fact: factPbmClusterRunning, keep: true},
			"an initialized storage":            {fact: factPbmClusterStorageNotInitialized, value: false, keep: true},
		} {
			var facts map[string]any
			require.NoError(t, json.Unmarshal(applied, &facts))
			facts[tc.fact] = tc.value
			reader.facts[f.clusterID] = facts
			op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("ROTATED")})
			assert.Equal(t, tc.keep, pbmParamsOf(op).Keys.Check, name)
			assert.Equal(t, !tc.keep, slices.Contains(planSteps(op), pbmConfigApplyStep), name)
			cancel(op)
		}
	})

	t.Run("removes the key for the hosts' own, and for another storage before the apply", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _, first := newKeyFixture(t, db)
		host := cloneStorage(pmmStorageProto)
		host.CredentialSource = hostStorageProto.CredentialSource
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: host})
		params := pbmParamsOf(op)
		want := &pbmKeyPlan{
			Action: storageKeyRemove, StorageID: pbmParamsOf(first).Keys.StorageID, Check: true,
			Members: []string{params.Members[0].MemberID, params.Members[1].MemberID},
		}
		assert.Equal(t, want, params.Keys)
		assert.Equal(t, []string{pbmImpactKeysOnly, pbmImpactKeysRemoved}, impact(t, f, op))
		_, err := db.Exec("UPDATE om_operations SET status = 'cancelled', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)

		op = f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})
		want.Check, want.StorageID = false, ""
		assert.Equal(t, want, pbmParamsOf(op).Keys, "the storage's id is only for a check")
		_, err = db.Exec("UPDATE om_operations SET status = 'cancelled', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)

		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			for _, nodeID := range f.nodeIDs {
				require.NoError(t, closeStorageKeyItems(tx, op, f.clusterID, nodeID, ""))
			}
			return nil
		}))
		assert.Nil(t, pbmParamsOf(f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: hostStorageProto})).Keys, "no host has a key of PMM")
	})

	t.Run("removes the key without a check for the filesystem storage PBM still has", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, reader, first := newKeyFixture(t, db)
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: fsStorageProto})
		f.applyConfigure(t, reader, op)
		// A move to S3 that was abandoned after its first member.
		moved := *first
		moved.ID = op.ID
		member := pbmParamsOf(op).Members[0]
		putStorageKey(t, db, &moved, member, otherKeyRef)

		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		require.NoError(t, err)
		op, _, err = getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)
		require.NotNil(t, pbmParamsOf(op).Keys)
		assert.Equal(t, storageKeyRemove, pbmParamsOf(op).Keys.Action)
		assert.False(t, pbmParamsOf(op).Keys.Check, "a check needs a storage that takes keys")
		assert.Contains(t, planSteps(op), pbmConfigApplyStep)
	})

	t.Run("refuses to move a key PBM's configuration holds", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _, first := newKeyFixture(t, db)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			// The accepted states take no change otherwise.
			_, err := tx.Exec("SET LOCAL session_replication_role = replica")
			require.NoError(t, err)
			_, err = tx.Exec("UPDATE om_cluster_states SET document = jsonb_set(document #- '{backup,config,key_ref}', "+
				"'{backup,config,secret_ids}', $1) WHERE cluster_id = $2 AND document#>>'{backup,config,key_ref}' <> ''",
				`{"storage.s3.credentials.access-key-id":"`+pbmParamsOf(first).Keys.KeyRef+`"}`, f.clusterID)
			return err
		}))
		_, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "PBM's configuration in the cluster's database holds this storage key; "+
			"create a new key at the storage provider and type it in PMM")

		op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
		assert.False(t, pbmParamsOf(op).Keys.Check, "the apply takes the keys out of PBM's configuration")
		_, err = db.Exec("UPDATE om_operations SET status = 'cancelled', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)

		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			require.NoError(t, setBackupOwner(tx, f.clusterID, "", first.ID))
			return setBackupOwner(tx, f.clusterID, backupOwnerOperations, first.ID)
		}))
		require.Nil(t, acceptedConfig(t, db, f.clusterID))
		_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "PBM's configuration in the cluster's database holds this storage key; "+
			"create a new key at the storage provider and type it in PMM")
	})

	t.Run("refuses a key that an unfinished configure may have given PBM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		params := pbmParamsOf(run.op)
		keyRef := params.Configure.Desired.KeyRef
		params.Configure.Desired.SecretIDs = map[string]string{"storage.s3.credentials.access-key-id": keyRef}
		_, err := db.Exec("UPDATE om_operations SET params = $1, status = 'abandoned' WHERE id = $2", encodeJSON(params), run.op.ID)
		require.NoError(t, err)
		held := func() bool {
			held, err := pbmConfigHeldKey(db.Querier, run.clusterID, keyRef)
			require.NoError(t, err)
			return held
		}
		assert.False(t, held(), "it was not sent")
		run.step(t, db, run.runPlan(-1, pbmConfigApplyStep), pbmStepRef{MayHaveReached: true})
		assert.True(t, held())
		other, err := pbmConfigHeldKey(db.Querier, run.clusterID, otherKeyRef)
		require.NoError(t, err)
		assert.False(t, other)

		_, err = pbmConfigHeldKey(closedOmDB(t).Querier, run.clusterID, keyRef)
		require.EqualError(t, err, "failed to read the storage keys PBM's configuration held: sql: database is closed")
	})

	t.Run("takes the primary last and leaves out a member without a host step", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		params := pbmParams{ClusterID: fixture.clusterID, Members: []pbmMember{
			{MemberID: "a", HostStep: true}, {MemberID: "b"}, {MemberID: "c", HostStep: true}, {MemberID: "d", HostStep: true},
		}}
		rendered := pbmRendered{Document: map[string]any{"storage": map[string]any{"type": "s3"}}, KeyRef: otherKeyRef}
		for primary, want := range map[string][]string{"a": {"c", "d", "a"}, "b": {"a", "c", "d"}, "": {"a", "c", "d"}} {
			require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				plan, err := planStorageKeys(tx, params, rendered, models.OmSettingSourceGlobal, pbmConfigureReads{primaryMember: primary})
				require.NoError(t, err)
				assert.Equal(t, want, plan.Members, primary)
				return nil
			}))
		}
	})
}

func TestStorageKeyFailure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newKeyRun(t, db, true)
	detail := func(plan *pbmKeyPlan, member int, reason, previous string) string {
		run.setKeyPlan(t, db, plan)
		_, err := db.Exec("DELETE FROM om_operation_steps WHERE target_id = $1", run.memberIDs[member])
		require.NoError(t, err)
		step := run.runPlan(member, pbmStorageKeyStep)
		run.step(t, db, step, pbmStepRef{SubmissionID: "sub-1", MemberIndex: member, Reason: reason, PreviousKey: previous})
		_, err = db.Exec("UPDATE om_operation_steps SET status = 'failed', finished_at = now() WHERE target_id = $1", run.memberIDs[member])
		require.NoError(t, err)
		_, err = db.Exec("UPDATE om_operations SET status = 'failed', error_code = $1 WHERE id = $2", string(StepResultFailed), run.op.ID)
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, run.op.ID)
		require.NoError(t, err)
		text, host := pbmFailure(db.Querier, run.executor.l, op)
		require.NotNil(t, text)
		require.NotNil(t, host)
		assert.Equal(t, pbmTestHosts[member], *host)
		return *text
	}
	members := pbmParamsOf(run.op).Members
	replace := pbmParamsOf(run.op).Keys
	// has records that a step settled the key on a member, or was lost with it when reason is empty.
	has := func(member int, plan *pbmKeyPlan, result *storageKeyResult, reason string) {
		t.Helper()
		params := pbmParams{ClusterID: run.clusterID, Keys: plan}
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, err := planStorageKeyItems(tx, run.op, params, members[member])
			require.NoError(t, err)
			return settleStorageKeyItems(tx, run.op, params, members[member], result, reason, storageKeyDone(plan, result) && reason == "")
		}))
	}
	first, remove := *replace, *replace
	first.Check = false
	remove.Action, remove.KeyRef = storageKeyRemove, ""

	refused := &storageKeyResult{KeyRef: otherKeyRef, Previous: previousKeyRestored}
	has(1, replace, refused, pbmReasonKeyRefused)
	assert.Equal(t, "the storage refused the new key on node-b; all members still use the previous key",
		detail(replace, 1, pbmReasonKeyRefused, previousKeyRestored))
	assert.Equal(t, "the storage refused the key or role node-b has of its own; node-b uses the previous key again",
		detail(&remove, 1, pbmReasonKeyRefused, previousKeyRestored))
	assert.Equal(t, "pbm-agent on node-b could not reach the storage; node-b has the previous key again, which the storage refuses too; "+
		"do not revoke the old key yet", detail(replace, 1, pbmReasonStorageUnreachable, previousKeyRestoredRefused))

	assert.Equal(t, "PBM is running another operation on the cluster, so the storage key on node-a stays as it is; resume once it has ended",
		detail(&remove, 0, pbmReasonPbmBusy, ""))
	assert.Equal(t, "systemd on node-a could not load the storage key as a unit credential", detail(&remove, 0, pbmReasonNoCredentials, ""))
	assert.Equal(t, "a later change of the storage key already ran on the member, or the clock of the PMM Extensions server or of the member is "+
		"wrong, so this one changed nothing; check both clocks, abandon this operation, then configure PBM again", detail(&remove, 0, pbmReasonSuperseded, ""))

	has(1, replace, &storageKeyResult{KeyRef: replace.KeyRef, Previous: previousKeyNotRestored}, pbmReasonPutBackFailed)
	assert.Equal(t, "PMM could not put the previous storage key back on the member; resume to try again; "+
		"pbm-agent on node-b has no proven storage key; do not revoke the old key yet",
		detail(replace, 1, pbmReasonPutBackFailed, previousKeyNotRestored))
	assert.Equal(t, "the storage refused the new key on node-a; node-a uses the previous key again; do not revoke the old key yet",
		detail(replace, 0, pbmReasonKeyRefused, previousKeyRestored), "an operation before left node-b with either key")

	has(1, replace, &storageKeyResult{Result: storageKeyStored, KeyRef: replace.KeyRef, Previous: previousKeyNone}, "")
	assert.Equal(t, "the storage refused the new key on node-a; node-a uses the previous key again; "+
		"1 of 2 members use the new key; do not revoke the old key yet", detail(replace, 0, pbmReasonKeyRefused, previousKeyRestored))
	_, err := db.Exec("UPDATE om_owned_items SET state = 'removed' WHERE purpose = $1", storageKeyItemPurpose)
	require.NoError(t, err)
	assert.Equal(t, "the storage refused the new key on node-b", detail(&first, 1, pbmReasonKeyRefused, ""))
	has(1, &first, &storageKeyResult{Result: storageKeyStored, KeyRef: first.KeyRef, Previous: previousKeyNone}, "")
	has(0, &first, &storageKeyResult{KeyRef: first.KeyRef, Previous: previousKeyNone}, pbmReasonKeyRefused)
	assert.Equal(t, "the storage refused the new key on node-a; 1 of 2 members use the new key",
		detail(&first, 0, pbmReasonKeyRefused, ""), "the members had no key of PMM's before")
}

func TestPbmSystemdRule(t *testing.T) {
	t.Parallel()
	facts := func(version any) map[string]map[string]any {
		return map[string]map[string]any{"a": {factPbmHostSystemdVersion: float64(252)}, "b": {factPbmHostSystemdVersion: version}}
	}
	params := pbmParams{Members: []pbmMember{{MemberID: "a", Host: "node-a"}, {MemberID: "b", Host: "node-b"}}}
	params.Keys = &pbmKeyPlan{Action: storageKeyPut, Members: []string{"a", "b"}}
	rule := pbmSystemdRule(params)
	assert.Equal(t, RuleResult{Blocked: true, Reason: "systemd_too_old", Path: "b"}, rule(CheckContext{SubjectFacts: facts(float64(246))}))
	assert.Equal(t, RuleResult{}, rule(CheckContext{SubjectFacts: facts(float64(247))}))
	assert.Equal(t, RuleResult{Blocked: true, Reason: "systemd_unknown", Path: "b"}, rule(CheckContext{SubjectFacts: facts(nil)}))
	params.Keys = &pbmKeyPlan{Action: storageKeyRemove, Members: []string{"a", "b"}}
	assert.Equal(t, RuleResult{}, pbmSystemdRule(params)(CheckContext{SubjectFacts: facts(float64(239))}))
	assert.Contains(t, pbmConfigureCheckSet(params).Digested, factPbmHostSystemdVersion)

	op := &models.OmOperation{
		ID: "op-1", Kind: pbmConfigureKind, Status: models.OmOperationFailed, ErrorCode: new(pbmReasonSystemdTooOld),
		ErrorFields: []byte(`{"path":"b"}`), Params: encodeJSON(params),
	}
	detail, _ := pbmFailure(nil, logrus.WithField("test", t.Name()), op)
	require.NotNil(t, detail)
	assert.Equal(t, "on node-b, systemd is too old for storage keys typed in PMM; give the host its own keys or a role", *detail)
	op.ErrorCode = new(pbmReasonSystemdUnknown)
	detail, _ = pbmFailure(nil, logrus.WithField("test", t.Name()), op)
	require.NotNil(t, detail)
	assert.Equal(t, "on node-b, PMM could not read the systemd version, which must be 247 or newer for storage keys typed in PMM; "+
		"check that systemd runs there, then try again", *detail)
}

func TestSettledRestoreCommands(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newConfigureRun(t, db, canarySecretAccessKey)
	settled := func() []string {
		ids, err := settledRestoreCommands(db.Querier, run.clusterID)
		require.NoError(t, err)
		return ids
	}
	assert.Equal(t, []string{}, settled())
	require.NoError(t, db.Insert(&models.OmRestoreCommands{ClusterID: run.clusterID, Recorded: []byte(`["66a", "66c"]`)}))
	for _, progress := range []string{`{"settled":["66b","66c"]}`, `{}`} {
		restore := insertPbmOp(t, db, run.pbmCluster, restoreRunKind, models.OmOperationAbandoned)
		require.NoError(t, db.Insert(&models.OmRestore{
			OperationID: restore.ID, ClusterID: run.clusterID, BackupID: uuid.NewString(), BackupName: "b", State: models.OmRestoreFailed,
			Progress: []byte(progress),
		}))
	}
	assert.Equal(t, []string{"66c", "66b", "66a"}, settled(), "each once, the latest first")

	many := make([]string, restoreSettledLimit+1)
	for i := range many {
		many[i] = fmt.Sprintf("%024x", i)
	}
	_, err := db.Exec("UPDATE om_restore_commands SET recorded = $1", encodeJSON(many))
	require.NoError(t, err)
	got := settled()
	assert.Len(t, got, restoreSettledLimit)
	assert.True(t, slices.IsSortedFunc(got, func(a, b string) int { return strings.Compare(b, a) }))
}

// TestKeyChangeRunsMemberByMember drives a key change that the storage refuses on the second member, then its resume.
func TestKeyChangeRunsMemberByMember(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newKeyRun(t, db, true)
	kind := PbmConfigureKind(run.reg)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	verify := run.runPlan(-1, pbmVerifyStep)
	run.step(t, db, verify, nil)
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1, finished_at = now() WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)
	drive := func(want RunOutcome) {
		t.Helper()
		outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}
	send := func(member, attempt int, submissionID string) {
		t.Helper()
		key := run.runPlan(member, pbmStorageKeyStep).idempotencyKey(run.op.ID, int32(attempt))
		req := run.hostStep(key+"/0", member, pbmHostStepStorageKey, run.putParams(), &putSecret)
		req.Epoch = epoch
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted(submissionID), nil).Once()
		drive(RunStepPending)
	}
	stored := `{"kind":"pbm_storage_key","result":"stored","key_ref":"` + run.rendered.KeyRef + `","previous":"none"}`
	answer := func(submissionID string, obs *extensionsPbmHostStepObservation, want RunOutcome) {
		t.Helper()
		run.backup.On("observeHostStep", mock.Anything, submissionID).Return(obs, nil).Once()
		drive(want)
	}

	const kept = "present " + otherKeyRef + " proven"
	assert.Equal(t, inUse(kept), memberKeyItems(t, db, run.memberIDs[1]))
	send(1, 1, "sub-1")
	planned := inUse("planned " + otherKeyRef + " or " + run.rendered.KeyRef + " proven " + otherKeyRef)
	planned[storageKeyItemPrevious] = "planned " + otherKeyRef
	assert.Equal(t, planned, memberKeyItems(t, db, run.memberIDs[1]), "either key may be on the host until the step tells")
	answer("sub-1", keyResult(t, hostStepObserveOk, "", stored), RunStepSucceeded)
	assert.Equal(t, inUse("present "+run.rendered.KeyRef+" proven"), memberKeyItems(t, db, run.memberIDs[1]))
	send(0, 1, "sub-2")
	answer("sub-2", keyResult(t, hostStepObserveFailed, pbmReasonKeyRefused,
		`{"kind":"pbm_storage_key","result":null,"key_ref":"`+otherKeyRef+`","previous":"restored"}`), RunStepFailed)
	assert.Equal(t, inUse(kept), memberKeyItems(t, db, run.memberIDs[0]))

	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	var deadline time.Time
	require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", run.op.ID).Scan(&deadline))
	assert.WithinDuration(t, time.Now().Add(pbmDeadline+20*time.Minute), deadline, time.Minute)
	run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)

	send(0, 2, "sub-3")
	answer("sub-3", keyResult(t, hostStepObserveOk, "", stored), RunStepSucceeded)
	host, at, err := run.executor.applyFinished(pbmParamsOf(run.op))
	require.NoError(t, err)
	assert.Equal(t, pbmTestHosts[0], host, "the refresh reads from the last changed member, as no configuration is applied")
	assert.WithinDuration(t, time.Now(), at, time.Minute)
	var steps []string
	rows, err := db.Query("SELECT DISTINCT step FROM om_operation_steps WHERE operation_id = $1 ORDER BY step", run.op.ID)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var step string
		require.NoError(t, rows.Scan(&step))
		steps = append(steps, step)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{pbmStorageKeyStep, pbmVerifyStep}, steps)
}

func TestReadPbmConfigure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, _ := newKeyFixture(t, db)
	assert.Equal(t, pbmConfigureReads{config: reader.facts[f.clusterID][factPbmClusterConfig].(map[string]any)},
		f.svc.readPbmConfigure(t.Context(), f.clusterID))

	services := make([]string, 0, 2)
	for _, memberID := range f.memberIDs {
		var serviceID string
		require.NoError(t, db.QueryRow("SELECT service_id FROM om_cluster_members WHERE id = $1", memberID).Scan(&serviceID))
		services = append(services, serviceID)
	}
	lag, state := lagSample(2, "member_state", memberStatePrimary), valueSample(metricMembersSelf, 1, "member_state", memberStatePrimary)
	lag.Metric["service_id"], state.Metric["service_id"] = model.LabelValue(services[1]), model.LabelValue(services[1])
	f.svc.vmClient = stubVM{
		lag: map[string]model.Vector{metricMembersSelf: {lag}}, values: map[string]model.Vector{metricMembersSelf: {state}},
	}
	assert.Equal(t, f.memberIDs[1], f.svc.readPbmConfigure(t.Context(), f.clusterID).primaryMember)

	f.svc.pbmFactReader, f.svc.vmClient = nil, nil
	assert.Equal(t, pbmConfigureReads{}, f.svc.readPbmConfigure(t.Context(), f.clusterID))
}

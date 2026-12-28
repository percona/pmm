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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func TestPbmRecordsSteps(t *testing.T) {
	t.Parallel()
	finished := func(t *testing.T, observed, reason, result string) *extensionsPbmHostStepObservation {
		t.Helper()
		obs := &extensionsPbmHostStepObservation{Status: observed}
		if reason != "" {
			obs.Reason = &reason
		}
		if result != "" {
			require.NoError(t, json.Unmarshal([]byte(result), &obs.Result))
		}
		return obs
	}
	records := func(left string) string {
		return `{"kind":"clean_pbm_records","collections":[{"name":"pbmConfig","found":2,"changed":2,"left":0},` +
			`{"name":"pbmBackups","found":0,"changed":0,"left":0},{"name":"pbmCmd","found":3,"changed":1,"left":` + left + `}]}`
	}
	for name, tc := range map[string]struct {
		step   string
		action string
		status string
		reason string
		result string
		want   StepResultKind
		text   string
	}{
		"the check finds PBM idle": {
			pbmRecordsCheckStep, "read", hostStepObserveOk, "", records("2"), StepResultOk, "",
		},
		"the check finds PBM at work": {
			pbmRecordsCheckStep, "read", hostStepObserveFailed, pbmReasonPbmBusy, "", StepResultFailed,
			"PBM is running an operation on the cluster, so nothing was removed; resume once it has ended",
		},
		"the keys are removed": {
			pbmRecordsCleanStep, "clean", hostStepObserveOk, "", records("0"), StepResultOk, "",
		},
		"a key that is left after a success": {
			pbmRecordsCleanStep, "clean", hostStepObserveOk, "", records("1"), StepResultFailed,
			"PBM's records in the cluster's database still hold storage or encryption keys; resume to remove them",
		},
		"a key that is left": {
			pbmRecordsCleanStep, "clean", hostStepObserveFailed, pbmReasonKeysLeft, records("1"), StepResultFailed,
			"PBM's records in the cluster's database still hold storage or encryption keys; resume to remove them",
		},
		"another agent at work": {
			pbmRecordsCleanStep, "clean", hostStepObserveFailed, pbmReasonPbmBusy, "", StepResultFailed,
			"a backup agent still works on the cluster, so the keys in PBM's records were not removed; stop every pbm-agent that PMM " +
				"did not install, then resume",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, pbmUninstallKind)
			run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
				pbmParamsOf(run.op).Members[1].ServiceID: {fieldState: memberStatePrimary},
			}}
			plan := run.runPlan(-1, tc.step)
			key := run.step(t, db, plan, nil)
			password := "automation-pw"
			run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepCleanRecords, extensionsPbmHostStepParams{
				OS: "ubuntu", Action: tc.action, Login: &writeBlockLogin{Username: automationUsername, MongodPort: 27018},
			}, &password)).Return(accepted("sub-1"), nil).Once()
			result, encoded, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			require.Equal(t, StepResultTimedOut, result)
			ref := decodeStepRef(t, encoded)
			if tc.reason == pbmReasonPbmBusy {
				ref.FailedReads = backupMaxFailedReads - 1
			}
			storeResult(t, db, key, encodeJSON(ref))

			run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(finished(t, tc.status, tc.reason, tc.result), nil).Once()
			result, encoded, err = run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, tc.want, result)
			if tc.text != "" {
				assert.Equal(t, tc.text, backupReasonTexts[tc.step][decodeStepRef(t, encoded).Reason])
			}
		})
	}

	t.Run("no member can be reached", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		params := pbmParamsOf(run.op)
		for i := range params.Members {
			params.Members[i].ExecutorHost = ""
		}
		run.op.Params = encodeJSON(params)
		plan := run.runPlan(-1, pbmRecordsCheckStep)
		result, encoded, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
		require.NoError(t, err)
		assert.Equal(t, StepResultBlocked, result)
		assert.Equal(t, pbmReasonNoAgentConnected, decodeStepRef(t, encoded).Reason)
	})
}

func TestPbmRecordsResultNamesEveryCollection(t *testing.T) {
	t.Parallel()
	counts := func(names ...string) *cleanedRecords {
		records := &cleanedRecords{}
		for _, name := range names {
			records.Collections = append(records.Collections, cleanedCollection{Name: name, Left: new(0)})
		}
		return records
	}
	unknownLeft := counts("pbmConfig", "pbmBackups", "pbmCmd")
	unknownLeft.Collections[1].Left = nil
	for name, tc := range map[string]struct {
		records *cleanedRecords
		want    bool
	}{
		"each once":         {counts("pbmConfig", "pbmBackups", "pbmCmd"), true},
		"none":              {nil, false},
		"one missing":       {counts("pbmConfig", "pbmCmd"), false},
		"one twice":         {counts("pbmConfig", "pbmCmd", "pbmCmd"), false},
		"another":           {counts("pbmConfig", "pbmBackups", "pbmCmd", "pbmLog"), false},
		"nothing said left": {unknownLeft, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, backupResultFits(&pbmHostStepResult{Kind: pbmHostStepCleanRecords, Records: tc.records}, pbmHostStepCleanRecords))
		})
	}
}

func TestPbmRecordsStepsWithOlderExtensions(t *testing.T) {
	t.Parallel()
	for step, text := range map[string]string{
		pbmRecordsCheckStep: "PMM Extensions is older than this PMM; update it, then resume. Nothing was removed",
		pbmRecordsCleanStep: "PMM Extensions is older than this PMM; update it, then resume",
	} {
		for _, code := range []codes.Code{codes.InvalidArgument, codes.Unimplemented} {
			t.Run(step+"/"+code.String(), func(t *testing.T) {
				t.Parallel()
				db := parallelTestDB(t)
				run := newPbmRun(t, db, pbmUninstallKind)
				run.backup.On("dispatchHostStep", mock.Anything, mock.MatchedBy(func(req extensionsPbmHostStepRequest) bool {
					return req.StepKind == pbmHostStepCleanRecords
				})).Return(nil, status.Error(code, "step_kind: unexpected value")).Once()
				plan := run.runPlan(-1, step)
				result, encoded, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
				require.NoError(t, err)
				assert.Equal(t, StepResultFailed, result)
				ref := decodeStepRef(t, encoded)
				assert.Equal(t, pbmReasonExtensionsTooOld, ref.Reason)
				detail := backupReasonDetail(step, ref)
				if detail == "" {
					detail = pbmReasonDetail(ref, pbmUninstallKind, pbmParamsOf(run.op))
				}
				assert.Equal(t, text, detail)
			})
		}
	}
}

func TestPbmUninstallStepOfAnotherLeaderChangesNoRecord(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	member := pbmParamsOf(run.op).Members[0]
	putStorageKey(t, db, run.op, member, otherKeyRef)
	plan := run.runPlan(0, pbmUninstallStep)
	key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
	run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(func(context.Context, string) (*extensionsPbmHostStepObservation, error) {
		_, err := db.Exec("UPDATE om_operation_steps SET epoch = epoch + 1 WHERE idempotency_key = $1", key)
		return &extensionsPbmHostStepObservation{Status: hostStepObserveOk}, err
	}).Once()
	_, _, err := run.executor.Run(t.Context(), plan, key)
	require.ErrorContains(t, err, "is no longer the one in flight")
	assert.NotEmpty(t, memberKeyItems(t, db, member.MemberID))
}

func TestPbmRecordsStepScrubsTheAutomationPassword(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	plan := run.runPlan(-1, pbmRecordsCleanStep)
	key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Targets: []int{0, 1}})
	run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(nil, status.Error(codes.Unavailable, "login automation-pw refused")).Once()
	_, _, err := run.executor.Run(t.Context(), plan, key)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "automation-pw")
}

func TestPbmUninstallDeletesTheClustersOwnStorageKey(t *testing.T) {
	t.Parallel()
	count := func(t *testing.T, db *reform.DB, condition string) int {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE discriminator = $1 AND "+condition, backupCredentialsKey).Scan(&n))
		return n
	}
	for name, hook := range map[string]func(t *testing.T, db *reform.DB, run pbmRun){
		"as the uninstall ends": func(t *testing.T, db *reform.DB, run pbmRun) {
			t.Helper()
			runHook(t, db, pbmUninstallOnSucceeded, run.op)
		},
		"as the user is dropped": func(t *testing.T, db *reform.DB, run pbmRun) {
			t.Helper()
			plan := run.runPlan(-1, pbmDropUserStep)
			run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultOK), nil).Once()
			result, _, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, pbmStepRef{RunID: "run-1"}))
			require.NoError(t, err)
			require.Equal(t, StepResultOk, result)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, pbmUninstallKind)
			reg := models.NewOmSettingsRegistry()
			require.NoError(t, registerBackupSettings(reg, true))
			keys := keysJSON(canaryAccessKeyID, canarySecretAccessKey)
			var projectID string
			require.NoError(t, db.QueryRow("SELECT project_id FROM om_clusters WHERE id = $1", run.clusterID).Scan(&projectID))
			for _, target := range []models.OmSettingTarget{models.ClusterSettingTarget(run.clusterID), models.ProjectSettingTarget(projectID)} {
				applyBackupSettings(t, db, reg, target, map[string]string{backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keys})
			}
			require.Equal(t, 1, count(t, db, "cluster_id IS NOT NULL"))
			appendAcceptedState(t, db, run.pbmCluster, backupOwnerOperations)

			hook(t, db, run)
			assert.Zero(t, count(t, db, "cluster_id IS NOT NULL"))
			assert.Equal(t, 1, count(t, db, "project_id IS NOT NULL"), "other clusters use the project's key")
			var stored int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM om_settings WHERE cluster_id = $1 AND key = $2", run.clusterID, backupStorageKey).Scan(&stored))
			assert.Equal(t, 1, stored, "the storage stays")
		})
	}
}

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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// pbmRun is a running backup-agent operation with its fakes and the agent user's password.
type pbmRun struct {
	pbmCluster

	op       *models.OmOperation
	executor *pbmStepExecutor
	dbops    *mockServiceUserRunner
	backup   *mockPbmHostStepRunner
	scans    *mockBackupStateScanner
	reader   *fakeFactReader
	password string
}

// newPbmRun seals a running operation of the kind over a cluster whose two members both take a host step.
func newPbmRun(t *testing.T, db *reform.DB, kind string) pbmRun {
	t.Helper()
	fixture := newPbmCluster(t, db)
	params := pbmParams{
		ClusterID: fixture.clusterID, ClusterName: "rs0", ReplicaSetID: fixture.replicaSetID, ReplicaSetName: "rs0",
		PbmVersion: defaultPBMVersion, AutomationUsername: automationUsername, AutomationSecretID: fixture.secretID,
	}
	for i, memberID := range fixture.memberIDs {
		var host, serviceID string
		require.NoError(t, db.QueryRow("SELECT host, service_id FROM om_cluster_members WHERE id = $1", memberID).Scan(&host, &serviceID))
		params.Members = append(params.Members, pbmMember{
			MemberID: memberID, Host: host, ServiceID: serviceID, NodeID: fixture.nodeIDs[i],
			ExecutorHost: fmt.Sprintf("exec-%d", i), OS: "ubuntu", HostStep: true,
		})
	}
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		params.PbmSecretID, err = ensurePbmSecret(tx, fixture.clusterID, fixture.replicaSetID)
		return err
	}))
	secret, err := models.FindOmSecretByID(db.Querier, params.PbmSecretID)
	require.NoError(t, err)
	encoded, err := json.Marshal(params)
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: kind, KindVersion: 1, ClusterID: &fixture.clusterID,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1, Trigger: models.OmTriggerUser,
		Principal: []byte(`{}`), Params: encoded, ErrorFields: []byte("{}"), StartedAt: new(time.Now().UTC().Add(-10 * time.Minute)),
	}
	require.NoError(t, db.Insert(op))
	run := pbmRun{
		pbmCluster: fixture, op: op, dbops: newMockServiceUserRunner(t), backup: newMockPbmHostStepRunner(t),
		scans:    newMockBackupStateScanner(t),
		reader:   &fakeFactReader{check: checkProfile(op), facts: map[string]map[string]any{}, at: map[string]time.Time{}},
		password: string(secret.Payload),
	}
	for _, memberID := range fixture.memberIDs {
		run.reader.facts[memberID] = map[string]any{factAgentElevation: elevationRoot}
	}
	run.executor = &pbmStepExecutor{
		db: db, dbops: run.dbops, backup: run.backup, scans: run.scans, reader: run.reader, random: &countingRandom{}, op: op,
		l: logrus.WithField("test", t.Name()),
	}
	return run
}

// countingRandom gives the bytes 0, 1, 2 and on, so the ids and tokens a test's checks draw are known.
type countingRandom struct {
	next byte
}

// Read fills p with the next bytes of the count.
func (c *countingRandom) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = c.next
		c.next++
	}
	return len(p), nil
}

// step records the dispatch of a step the way the driver does before it runs the executor.
func (r pbmRun) step(t *testing.T, db *reform.DB, plan StepPlan, result any) string {
	t.Helper()
	key := plan.idempotencyKey(r.op.ID, 1)
	row := &models.OmOperationStep{
		ID: uuid.New().String(), OperationID: r.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID,
		Phase: plan.Phase, Step: plan.Step, Attempt: 1, IdempotencyKey: key, Status: models.OmStepUnknown, Epoch: 3,
	}
	if result != nil {
		encoded, err := json.Marshal(result)
		require.NoError(t, err)
		row.Result = encoded
	}
	require.NoError(t, db.Insert(row))
	return key
}

func (r pbmRun) runPlan(memberIndex int, step string) StepPlan {
	if memberIndex < 0 {
		return StepPlan{Phase: pbmRunPhase, Step: step, TargetKind: models.OmStepTargetReplicaSet, TargetID: r.replicaSetID}
	}
	return StepPlan{Phase: pbmMemberPhase, Step: step, TargetKind: models.OmStepTargetMember, TargetID: r.memberIDs[memberIndex]}
}

// itemStates returns the operation's backup-agent items as kind/key to state.
func itemStates(t *testing.T, db *reform.DB, clusterID string) map[string]models.OmOwnedItemState {
	t.Helper()
	rows, err := db.SelectAllFrom(models.OmOwnedItemTable, "WHERE cluster_id = $1 AND purpose = $2", clusterID, pbmItemPurpose)
	require.NoError(t, err)
	states := make(map[string]models.OmOwnedItemState, len(rows))
	for _, row := range rows {
		item := row.(*models.OmOwnedItem)
		scope := "rs"
		if item.MemberID != nil {
			scope = *item.MemberID
		}
		states[scope+"/"+item.Kind+"/"+item.NaturalKey] = item.State
	}
	return states
}

// createUserRequest is the create-user run the step sends for the indexed member's first dispatch.
func (r pbmRun) createUserRequest(key string, index int) extensionsServiceUserRunRequest {
	return extensionsServiceUserRunRequest{
		IdempotencyKey: fmt.Sprintf("%s/%d/0", key, index), ReplicaSetName: "rs0", TargetHost: pbmTestHosts[index], Port: 27018,
		AutomationUsername: automationUsername, AutomationPassword: "automation-pw",
		Username: "om_pbm", Password: r.password, Roles: []extensionsRoleSpec{
			{Role: "pbmAnyAction", DB: "admin"},
			{Role: "readWrite", DB: "admin"},
			{Role: "backup", DB: "admin"},
			{Role: "restore", DB: "admin"},
			{Role: "clusterMonitor", DB: "admin"},
		},
		CustomRoles: []string{"pbm_any_action"},
	}
}

// hostStep is the host step the executor submits to the indexed member as root.
func (r pbmRun) hostStep(key string, member int, stepKind string, params extensionsPbmHostStepParams, secret *string) extensionsPbmHostStepRequest {
	return extensionsPbmHostStepRequest{
		RunID: r.op.ID, Kind: r.op.Kind, CatalogueVersion: 1, IdempotencyKey: key, Epoch: 3,
		NodeID: r.nodeIDs[member], Target: fmt.Sprintf("exec-%d", member), Measured: elevationRoot,
		StepKind: stepKind, Params: params, Secret: secret,
	}
}

// pbmTestHosts are the fixture members' hosts, in member order.
var pbmTestHosts = []string{"node-a", "node-b"}

// accepted is om_backup's answer to a submitted host step.
func accepted(submissionID string) *extensionsHostStepResponse {
	return &extensionsHostStepResponse{SubmissionID: new(submissionID)}
}

// finishedRun is the first om_dbops run, finished with the result kind.
func finishedRun(resultKind string) *extensionsDbopsRun {
	return &extensionsDbopsRun{ID: "run-1", Status: dbopsRunDone, ResultKind: new(resultKind)}
}

func TestPbmCreateUserStep(t *testing.T) {
	t.Parallel()
	t.Run("plans the user and role, then dispatches to the first member as the automation user", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 0)).
			Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-1"}`, string(resultJSON))
		assert.Equal(t, map[string]models.OmOwnedItemState{
			"rs/role/admin.pbmAnyAction": models.OmOwnedPlanned,
			"rs/user/admin.om_pbm":       models.OmOwnedPlanned,
		}, itemStates(t, db, run.clusterID))
		var secretID string
		require.NoError(t, db.QueryRow("SELECT secret_id FROM om_owned_items WHERE kind = 'user' AND purpose = $1", pbmItemPurpose).Scan(&secretID))
		assert.Equal(t, pbmParamsOf(run.op).PbmSecretID, secretID)
	})

	t.Run("a finished run marks the user and role present", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, run.op, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmUserItems(pbmParamsOf(run.op)))
		}))
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1"})
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultOK), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, map[string]models.OmOwnedItemState{
			"rs/role/admin.pbmAnyAction": models.OmOwnedPresent,
			"rs/user/admin.om_pbm":       models.OmOwnedPresent,
		}, itemStates(t, db, run.clusterID))
	})

	t.Run("a member that is not the primary advances to the next", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1"})
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultTimedOut), nil).Once()
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 1)).
			Return(&extensionsDbopsRun{ID: "run-2", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-2", "member_index": 1, "tried": 1}`, string(resultJSON))
	})

	t.Run("starts at the member the metrics report as primary", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			pbmParamsOf(run.op).Members[0].ServiceID: {fieldState: "SECONDARY"},
			pbmParamsOf(run.op).Members[1].ServiceID: {fieldState: "PRIMARY"},
		}}
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 1)).
			Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-1", "member_index": 1}`, string(resultJSON))
	})

	t.Run("walks on from a stale primary to the members before it", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1", MemberIndex: 1})
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultTimedOut), nil).Once()
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 0)).
			Return(&extensionsDbopsRun{ID: "run-2", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-2", "tried": 1}`, string(resultJSON))
	})

	t.Run("fails when no member is the primary", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1", MemberIndex: 1, Tried: 1})
		finished := finishedRun(dbopsResultTimedOut)
		finished.ResultReason = new("not_primary")
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finished, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"run_id": "run-1", "member_index": 1, "tried": 1, "reason": "not_primary"}`, string(resultJSON))
	})

	for _, tc := range []struct {
		resultKind string
		want       StepResultKind
	}{
		{dbopsResultFailed, StepResultFailed},
		{dbopsResultBlocked, StepResultBlocked},
	} {
		t.Run("a "+tc.resultKind+" run keeps its reason and none of its detail", func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, pbmInstallKind)
			plan := run.runPlan(-1, pbmCreateUserStep)
			key := run.step(t, db, plan, pbmStepRef{RunID: "run-1"})
			finished := finishedRun(tc.resultKind)
			finished.ResultDetail = new("createUser as automation-pw failed: password " + run.password + " rejected")
			finished.ResultReason = new("unauthorized")
			run.dbops.On("getRun", mock.Anything, "run-1").Return(finished, nil).Once()

			result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, tc.want, result)
			assert.JSONEq(t, `{"run_id": "run-1", "reason": "unauthorized"}`, string(resultJSON))
		})
	}

	t.Run("a run reason that is not a code is not kept", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1"})
		finished := finishedRun(dbopsResultFailed)
		finished.ResultReason = new("password " + run.password + " rejected")
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finished, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"run_id": "run-1"}`, string(resultJSON))
	})

	t.Run("a dispatch error is scrubbed of both credentials", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 0)).
			Return(nil, status.Errorf(codes.InvalidArgument, "rejected %s and automation-pw", run.password)).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		assert.Equal(t, "rejected [redacted] and [redacted]", status.Convert(err).Message())
	})

	t.Run("a lost first dispatch is re-sent to the same member under the same key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		params := pbmParamsOf(run.op)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			params.Members[1].ServiceID: {fieldState: "PRIMARY"},
		}}
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 1)).
			Return(nil, status.Error(codes.Unavailable, "connection reset")).Once()
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 1)).
			Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		assertStatus(t, err, codes.Unavailable, "connection reset")
		assert.JSONEq(t, `{"member_index": 1}`, storedStepResult(t, db, run.op.ID), "the target is recorded before the dispatch")

		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			params.Members[0].ServiceID: {fieldState: "PRIMARY"},
		}}
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-1", "member_index": 1}`, string(resultJSON))
	})

	t.Run("starts at the first member when the metrics cannot be read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		run.executor.metrics = &fakeMetricsFactReader{err: errConnectionReset, facts: map[string]map[string]any{
			pbmParamsOf(run.op).Members[1].ServiceID: {fieldState: "PRIMARY"},
		}}
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserRun", mock.Anything, run.createUserRequest(key, 0)).
			Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-1"}`, string(resultJSON))
	})

	t.Run("an unknown run after a rotation is re-sent to the same member", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "run-1", MemberIndex: 1, Tried: 1})
		request := run.createUserRequest(key, 1)
		request.IdempotencyKey = key + "/1/1"
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultUnknown), nil).Once()
		run.dbops.On("triggerServiceUserRun", mock.Anything, request).
			Return(&extensionsDbopsRun{ID: "run-2", Status: dbopsRunRunning}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"run_id": "run-2", "member_index": 1, "tried": 1, "dispatch": 1}`, string(resultJSON))
	})

	t.Run("a stored member index past the plan is an error", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmCreateUserStep)
		key := run.step(t, db, plan, pbmStepRef{MemberIndex: 2})

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)
		assert.Equal(t, "pbm.install "+run.op.ID+": no member to run create_pbm_user on", err.Error())
	})
}

func TestRecordUserStepTargetError(t *testing.T) {
	t.Parallel()
	tx, mock := mockTx(t)
	failNext(mock, "UPDATE om_operation_steps SET result")

	err := recordUserStepTarget(tx, "s-1", []byte(`{"member_index": 0}`))
	require.Error(t, err)
	assert.Equal(t, "failed to record the user step's target: connection reset", err.Error())
}

func TestPbmVerifyTargetsErrors(t *testing.T) {
	t.Parallel()
	t.Run("a user step it cannot read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		params := pbmParamsOf(run.op)
		mocked, mock := mockDB(t)
		failNextQuery(mock, "SELECT result FROM om_operation_steps")
		run.executor.db = mocked

		_, err := run.executor.verifyTargets(params, params.Members)
		require.Error(t, err)
		assert.Equal(t, "pbm.install "+run.op.ID+": failed to read the user step: connection reset", err.Error())
	})

	t.Run("a user step reference it cannot decode", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		params := pbmParamsOf(run.op)
		key := run.step(t, db, run.runPlan(-1, pbmCreateUserStep), []int{1})
		_, err := db.Exec("UPDATE om_operation_steps SET status = $1 WHERE idempotency_key = $2", models.OmStepSucceeded, key)
		require.NoError(t, err)

		_, err = run.executor.verifyTargets(params, params.Members)
		require.Error(t, err)
		assert.Equal(t, "pbm.install "+run.op.ID+
			": failed to read the user step's reference: json: cannot unmarshal array into Go value of type om.pbmStepRef", err.Error())
	})
}

func TestPbmExecutorErrors(t *testing.T) {
	t.Parallel()
	t.Run("a member step for a member the plan did not seal", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		params := pbmParamsOf(run.op)
		params.Members = params.Members[:1]
		encoded, err := json.Marshal(params)
		require.NoError(t, err)
		run.op.Params = encoded
		plan := run.runPlan(1, pbmInstallStep)
		key := run.step(t, db, plan, nil)

		_, _, err = run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)
		assert.Equal(t, "pbm.install "+run.op.ID+": no sealed plan for member "+run.memberIDs[1], err.Error())
	})

	t.Run("a secret the plan names by no id", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)

		_, err := run.executor.secretPayload("")
		require.Error(t, err)
		assert.Equal(t, "pbm.install "+run.op.ID+": a secret the plan needs is not set", err.Error())
	})
}

// newOldPbmInstall is a running install recorded for a release older than PMM installs.
func newOldPbmInstall(t *testing.T, db *reform.DB) pbmRun {
	t.Helper()
	run := newPbmRun(t, db, pbmInstallKind)
	params := pbmParamsOf(run.op)
	params.PbmVersion = "2.17.0"
	run.op.Params = encodeJSON(params)
	return run
}

func TestPbmInstallMemberStep(t *testing.T) {
	t.Parallel()
	installParams := extensionsPbmHostStepParams{OS: "ubuntu", PbmVersion: defaultPBMVersion, MongodPort: 27018}

	t.Run("plans the package and drop-in, then submits the install with the password as the secret", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(1, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 1, "pbm_install_member", installParams, &run.password)).
			Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-1"}`, string(resultJSON))

		member := run.memberIDs[1]
		assert.Equal(t, map[string]models.OmOwnedItemState{
			member + "/package/percona-backup-mongodb":                                  models.OmOwnedPlanned,
			member + "/unit_dropin//etc/systemd/system/pbm-agent.service.d/50-pmm.conf": models.OmOwnedPlanned,
		}, itemStates(t, db, run.clusterID))
	})

	t.Run("sends no install of a release PMM does not install, and says how to go on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newOldPbmInstall(t, db)
		plan := run.runPlan(1, pbmInstallStep)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"reason": "pbm_version_too_old"}`, string(resultJSON))
		assert.Empty(t, itemStates(t, db, run.clusterID))
	})

	t.Run("follows an install of such a release that was sent to its end", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newOldPbmInstall(t, db)
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("sends no such install again when the answer was lost, and keeps the items it may have made", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newOldPbmInstall(t, db)
		member := run.memberIDs[0]
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, run.op, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmMemberItems(member))
		}))
		planned := itemStates(t, db, run.clusterID)
		require.NotEmpty(t, planned)
		plan := run.runPlan(0, pbmInstallStep)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"reason": "pbm_version_too_old"}`, string(resultJSON))
		assert.Equal(t, planned, itemStates(t, db, run.clusterID), "a new install takes these over")
	})

	t.Run("sends no elevation it has not measured", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		delete(run.reader.facts, run.memberIDs[0])
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		req := run.hostStep(key, 0, "pbm_install_member", installParams, &run.password)
		req.Measured = elevationNone
		run.backup.On("dispatchHostStep", mock.Anything, req).Return(accepted("sub-1"), nil).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
	})

	t.Run("a finished install marks its items present and records the connection file", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		member := run.memberIDs[0]
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, run.op, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmMemberItems(member))
		}))
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Form: "load_credential", Path: "/etc/pbm/pbm_connection.yaml"},
		}, nil).Twice()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, map[string]models.OmOwnedItemState{
			member + "/package/percona-backup-mongodb":                                  models.OmOwnedPresent,
			member + "/unit_dropin//etc/systemd/system/pbm-agent.service.d/50-pmm.conf": models.OmOwnedPresent,
			member + "/file//etc/pbm/pbm_connection.yaml":                               models.OmOwnedPresent,
		}, itemStates(t, db, run.clusterID))
		forms, err := pbmConnectionFormsByMember(db.Querier, run.clusterID)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{member: "load_credential"}, forms)

		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result, "a re-probe of a finished step records nothing twice")
	})

	t.Run("converges onto the items an unfinished install left", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		member := run.memberIDs[0]
		earlier := insertPbmOp(t, db, run.pbmCluster, pbmInstallKind, models.OmOperationAbandoned)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, earlier, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmMemberItems(member))
		}))
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 0, "pbm_install_member", installParams, &run.password)).
			Return(accepted("sub-1"), nil).Once()
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Form: "encrypted", Path: "/etc/pbm/pbm_connection.cred"},
		}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2", []byte(`{"submission_id":"sub-1"}`), key)
		require.NoError(t, err)
		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)

		assert.Equal(t, map[string]models.OmOwnedItemState{
			member + "/package/percona-backup-mongodb":                                  models.OmOwnedPresent,
			member + "/unit_dropin//etc/systemd/system/pbm-agent.service.d/50-pmm.conf": models.OmOwnedPresent,
			member + "/file//etc/pbm/pbm_connection.cred":                               models.OmOwnedPresent,
		}, itemStates(t, db, run.clusterID))
		var earlierRows int
		require.NoError(t, db.QueryRow(
			"SELECT count(*) FROM om_owned_items WHERE created_by_operation = $1", earlier.ID).Scan(&earlierRows))
		assert.Equal(t, 2, earlierRows, "the leftover rows are reused, not duplicated")
	})

	t.Run("an item another purpose holds is not taken over", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		require.NoError(t, db.Insert(&models.OmOwnedItem{
			ID: uuid.New().String(), ClusterID: run.clusterID, ReplicaSetRef: &run.replicaSetID, Kind: "user", NaturalKey: pbmUserKey,
			Action: models.OmOwnedCreated, Purpose: "automation", State: models.OmOwnedPresent, OnRelease: models.OmOnReleaseKeep,
			CreatedByOperation: run.creatorID(t, db),
		}))

		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordPbmItems(tx, run.op, pbmParamsOf(run.op), models.OmOwnedPlanned, pbmUserItems(pbmParamsOf(run.op)))
		})
		require.Error(t, err)
		assert.Equal(t, "owned item admin.om_pbm is recorded for automation, not the backup agent", err.Error())
	})

	t.Run("a failed step keeps its reason", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: new("no_connection")}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "reason": "no_connection"}`, string(resultJSON))
	})

	for _, tc := range []struct {
		name   string
		reason *string
		want   string
	}{
		{name: "a step the executor lost ends with its own reason", want: `{"submission_id": "sub-1", "reason": "step_lost"}`},
		{name: "a lost step keeps the reason om_backup gave", reason: new("no_outcome"), want: `{"submission_id": "sub-1", "reason": "no_outcome"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, pbmInstallKind)
			plan := run.runPlan(0, pbmInstallStep)
			key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
			run.backup.On("observeHostStep", mock.Anything, "sub-1").
				Return(&extensionsPbmHostStepObservation{Status: hostStepObserveGone, Reason: tc.reason}, nil).Once()

			result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultFailed, result)
			assert.JSONEq(t, tc.want, string(resultJSON))
		})
	}

	t.Run("a reason that is not a code is not kept", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		reason := "connect to mongodb://om_pbm:" + run.password + "@localhost:27018 failed"
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: &reason}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1"}`, string(resultJSON))
	})

	t.Run("a submit error keeps no password", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 0, "pbm_install_member", installParams, &run.password)).
			Return(nil, status.Errorf(codes.InvalidArgument, "rejected %s", run.password)).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.Error(t, err)
		assert.Equal(t, "rejected [redacted]", status.Convert(err).Message())
	})

	t.Run("a refusal is terminal", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(0, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 0, "pbm_install_member", installParams, &run.password)).
			Return(&extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Detail: "agent cannot elevate", Reason: "privilege"}}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultBlocked, result)
		assert.JSONEq(t, `{"reason": "privilege"}`, string(resultJSON))
	})

	t.Run("a member whose pmm-agent is not connected is probed again", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(1, pbmInstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 1, "pbm_install_member", installParams, &run.password)).
			Return(notConnected(1), nil).Once()

		before := time.Now().UTC()
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		require.NotNil(t, ref.RefusedAt)
		assert.WithinRange(t, *ref.RefusedAt, before, time.Now().UTC())
		assert.Equal(t, pbmStepRef{Refused: 1, RefusedAt: ref.RefusedAt, LastRefusal: ref.RefusedAt, Reason: "target_unavailable"}, ref)
	})

	t.Run("a member refused for the whole window blocks the step", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(1, pbmInstallStep)
		since := time.Now().UTC().Add(-pbmRefusalWindow - time.Second)
		last := time.Now().UTC().Add(-10 * time.Second)
		key := run.step(t, db, plan, pbmStepRef{Refused: 4, RefusedAt: &since, LastRefusal: &last, Reason: "target_unavailable"})
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 1, "pbm_install_member", installParams, &run.password)).
			Return(notConnected(1), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultBlocked, result)
		ref := decodeStepRef(t, resultJSON)
		require.NotNil(t, ref.LastRefusal)
		assert.True(t, ref.LastRefusal.After(last))
		assert.Equal(t, pbmStepRef{Refused: 5, RefusedAt: &since, LastRefusal: ref.LastRefusal, Reason: "target_unavailable"}, ref)
		assert.Empty(t, itemStates(t, db, run.clusterID), "a re-probe after a refusal records no items")
	})

	t.Run("an accepted dispatch clears the refusals", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(1, pbmInstallStep)
		since := time.Now().UTC().Add(-time.Minute)
		key := run.step(t, db, plan, pbmStepRef{Refused: 2, RefusedAt: &since, LastRefusal: &since, Reason: "target_unavailable"})
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 1, "pbm_install_member", installParams, &run.password)).
			Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-1"}`, string(resultJSON))
	})
}

// notConnected is om_backup's refusal of a host step whose member's pmm-agent is not connected.
func notConnected(member int) *extensionsHostStepResponse {
	return &extensionsHostStepResponse{Refusal: &hostStepRefusal{
		Kind: "blocked", Detail: fmt.Sprintf("Target 'exec-%d' is not available", member), Reason: "target_unavailable",
	}}
}

// decodeStepRef decodes a step result the executor returned.
func decodeStepRef(t *testing.T, encoded []byte) pbmStepRef {
	t.Helper()
	var ref pbmStepRef
	require.NoError(t, json.Unmarshal(encoded, &ref))
	return ref
}

func TestRefusedTarget(t *testing.T) {
	now := time.Now().UTC()
	longAgo := now.Add(-pbmRefusalWindow)
	recently := now.Add(-pbmRefusalWindow + time.Second)
	justNow := now.Add(-pbmRefusalGap)
	afterAGap := now.Add(-pbmRefusalGap - time.Second)
	for _, tc := range []struct {
		name      string
		ref       pbmStepRef
		targets   int
		anyMember bool
		want      StepResultKind
		wantRef   pbmStepRef
	}{
		{
			name: "the first refusal starts the window", targets: 1, want: StepResultTimedOut,
			wantRef: pbmStepRef{Refused: 1, RefusedAt: &now, LastRefusal: &now, Reason: "target_unavailable"},
		},
		{
			name: "a refusal within the window probes again", ref: pbmStepRef{Refused: 3, RefusedAt: &recently, LastRefusal: &justNow},
			targets: 1, want: StepResultTimedOut,
			wantRef: pbmStepRef{Refused: 4, RefusedAt: &recently, LastRefusal: &now, Reason: "target_unavailable"},
		},
		{
			name: "a refusal at the end of the window blocks", ref: pbmStepRef{Refused: 3, RefusedAt: &longAgo, LastRefusal: &justNow},
			targets: 1, want: StepResultBlocked,
			wantRef: pbmStepRef{Refused: 4, RefusedAt: &longAgo, LastRefusal: &now, Reason: "target_unavailable"},
		},
		{
			name: "a refusal after a gap starts the window again", ref: pbmStepRef{Refused: 3, RefusedAt: &longAgo, LastRefusal: &afterAGap},
			targets: 1, want: StepResultTimedOut,
			wantRef: pbmStepRef{Refused: 1, RefusedAt: &now, LastRefusal: &now, Reason: "target_unavailable"},
		},
		{
			name: "a read moves on while a target has not refused", ref: pbmStepRef{Dispatch: 4, Refused: 1, RefusedAt: &longAgo, LastRefusal: &justNow},
			targets: 3, anyMember: true, want: StepResultTimedOut,
			wantRef: pbmStepRef{Dispatch: 5, Refused: 2, RefusedAt: &longAgo, LastRefusal: &now, Reason: "target_unavailable"},
		},
		{
			name: "a read blocks once every target refused for the window", ref: pbmStepRef{Dispatch: 4, Refused: 2, RefusedAt: &longAgo, LastRefusal: &justNow},
			targets: 3, anyMember: true, want: StepResultBlocked,
			wantRef: pbmStepRef{Dispatch: 4, Refused: 3, RefusedAt: &longAgo, LastRefusal: &now, Reason: pbmReasonNoAgentConnected},
		},
		{
			name: "a read moves on while every target refused within the window", ref: pbmStepRef{Dispatch: 4, Refused: 2, RefusedAt: &recently, LastRefusal: &justNow},
			targets: 3, anyMember: true, want: StepResultTimedOut,
			wantRef: pbmStepRef{Dispatch: 5, Refused: 3, RefusedAt: &recently, LastRefusal: &now, Reason: "target_unavailable"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, encoded, err := refusedTarget(tc.ref, tc.targets, tc.anyMember, now)
			require.NoError(t, err)
			assert.Equal(t, tc.want, result)
			assert.Equal(t, tc.wantRef, decodeStepRef(t, encoded))
		})
	}
}

func TestPbmVerifyStep(t *testing.T) {
	t.Parallel()
	healthy := []pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018")}
	statusParams := extensionsPbmHostStepParams{OS: "ubuntu"}

	t.Run("reads the agents without the password", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-1"), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
	})

	t.Run("prefers a member other than the primary the user step reached", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		userPlan := run.runPlan(-1, pbmCreateUserStep)
		userKey := run.step(t, db, userPlan, pbmStepRef{RunID: "run-1"})
		_, err := db.Exec("UPDATE om_operation_steps SET status = $1 WHERE idempotency_key = $2", models.OmStepSucceeded, userKey)
		require.NoError(t, err)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-1"), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
	})

	t.Run("succeeds once every agent reports healthy", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: healthy}}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("verifies an install of a release older than PMM installs", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newOldPbmInstall(t, db)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		old := slices.Clone(healthy)
		for i := range old {
			old[i].Version = "2.17.0"
		}
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: old}}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("reads again on the next member while an agent is missing", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 2, Reads: 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: []pbmAgent{upAgent("node-a:27018")}},
		}, nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/3", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-2"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-2", "dispatch": 3, "reads": 2}`, string(resultJSON))
	})

	t.Run("reads again after a read that failed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: new("agents_unread")}, nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-2"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-2", "dispatch": 1, "reads": 1}`, string(resultJSON))
	})

	t.Run("fails after the last read saw an agent unhealthy", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 16, Reads: pbmVerifyMaxReads - 1})
		stale := upAgent("node-b:27018")
		stale.HeartbeatAge = 75
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: []pbmAgent{upAgent("node-a:27018"), stale}},
		}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "dispatch": 16, "reads": 14, "reason": "agent_stale", "agent": "node-b:27018"}`,
			string(resultJSON))
	})

	t.Run("for a filesystem storage, matches each agent to a member by the name the replica set uses", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			installed bool
			hosts     []string
			endpoints []string
			arbiter   string
			agents    []string
			want      pbmStepRef
		}{
			"an IP PMM stores against the name the replica set uses": {
				hosts: []string{"10.0.1.1", "10.0.1.2"}, endpoints: []string{"mongo-a:27018", "mongo-b:27018"},
				agents: []string{"mongo-a:27018", "MONGO-B:27018"},
			},
			"a short name against a fully qualified one": {
				hosts: []string{"node-a", "node-b"}, endpoints: []string{"node-a.example.com:27018", "node-b.example.com:27018"},
				agents: []string{"node-a.example.com:27018", "node-b.example.com:27018"},
			},
			"IPv6 names": {
				hosts: []string{"fd00::1", "fd00::2"}, endpoints: []string{"[fd00::1]:27018", "[fd00::2]:27018"},
				agents: []string{"[fd00::1]:27018", "[fd00::2]:27018"},
			},
			"an installed cluster's hosts without a port, an underscore among them, case ignored": {
				installed: true, hosts: []string{"node_a", "node-b"}, agents: []string{"Node_A:27017", "node-b:27017"},
			},
			"an installed cluster's IPv6 hosts without a port, bare or in brackets": {
				installed: true, hosts: []string{"fd00::1", "[fd00::2]"}, agents: []string{"[fd00::1]:27017", "[fd00::2]:27017"},
			},
			"an endpoint without a port, which names no member": {
				hosts: []string{"node-a", "node-b"}, endpoints: []string{"node-a", "node-b"},
				agents: []string{"node-a:27018", "node-b:27018"},
				want:   pbmStepRef{Reason: pbmReasonStorageAgentUnmatched, Nodes: []string{"node-a:27018", "node-b:27018"}},
			},
			"an imported cluster without metrics, with a second agent on a member's host": {
				hosts: []string{"node-a", "node-b"}, agents: []string{"node-a:27018", "node-b:27018", "node-a:27019"},
				want: pbmStepRef{
					Reason: pbmReasonStorageAgentUnmatched, Nodes: []string{"node-a:27018", "node-b:27018", "node-a:27019"},
				},
			},
			"an imported cluster with an arbiter stored without a port, and an unchecked agent": {
				hosts: []string{"node-a", "node-b"}, endpoints: []string{"node-a:27018", "node-b:27018"}, arbiter: "node-arb",
				agents: []string{"node-a:27018", "node-b:27018", "node-arb:27017", "node-x:27018"},
				want:   pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-x:27018"}},
			},
			"hosts stored with a port, and a second agent on one of them": {
				hosts: []string{"node-a:27018", "node-b:27018"}, agents: []string{"node-a:27018", "node-b:27018", "node-a:27019"},
				want: pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-a:27019"}},
			},
			"a second agent on a checked host": {
				hosts: []string{"node-a", "node-b"}, endpoints: []string{"node-a:27018", "node-b:27018"},
				agents: []string{"node-a:27018", "node-b:27018", "node-a:27019"},
				want:   pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-a:27019"}},
			},
			"an agent on another host of an installed cluster without metrics": {
				installed: true, hosts: []string{"node-a", "node-b"}, agents: []string{"node-a:27017", "node-b:27017", "node-x:27017"},
				want: pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"node-x:27017"}},
			},
			"an agent PMM cannot name": {
				hosts: []string{"node-a", "node-b"}, endpoints: []string{"node-a:27018", "node-b:27018"},
				agents: []string{"node-a:27018", "node-b:27018", "not a host"},
				want:   pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: []string{"a host PMM cannot name"}},
			},
			"an imported cluster without the metrics that name its members": {
				hosts: []string{"10.0.1.1", "10.0.1.2"}, agents: []string{"mongo-a:27018", "mongo-b:27018"},
				want: pbmStepRef{Reason: pbmReasonStorageAgentUnmatched, Nodes: []string{"mongo-a:27018", "mongo-b:27018"}},
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				db := parallelTestDB(t)
				run := newFsConfigureRun(t, db, false)
				if tc.installed {
					markClusterInstalled(t, db, run.clusterID)
				}
				if tc.arbiter != "" {
					insertArbiter(t, db, run, tc.arbiter)
				}
				params := pbmParamsOf(run.op)
				facts := make(map[string]map[string]any)
				for i, host := range tc.hosts {
					params.Members[i].Host = host
					if tc.endpoints != nil {
						facts[params.Members[i].ServiceID] = map[string]any{fieldEndpoint: tc.endpoints[i]}
					}
				}
				run.executor.op.Params = encodeJSON(params)
				run.executor.metrics = &fakeMetricsFactReader{facts: facts}
				plan := run.runPlan(-1, pbmVerifyStep)
				key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 16, Reads: pbmVerifyMaxReads - 1})
				agents := make([]pbmAgent, 0, len(tc.agents))
				for _, node := range tc.agents {
					agents = append(agents, upAgent(node))
				}
				run.backup.On("observeHostStep", mock.Anything, "sub-1").
					Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: agents}}, nil).Once()

				result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
				require.NoError(t, err)
				if tc.want.Reason == "" {
					assert.Equal(t, StepResultOk, result)
					return
				}
				assert.Equal(t, StepResultFailed, result)
				tc.want.SubmissionID, tc.want.Dispatch, tc.want.Reads = "sub-1", 16, pbmVerifyMaxReads-1
				assert.Equal(t, tc.want, decodeStepRef(t, resultJSON))
			})
		}
	})

	t.Run("for a filesystem storage, skips known arbiters, other replica sets and former agents", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		insertArbiter(t, db, run, "node-arb:27017")
		params := pbmParamsOf(run.op)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			params.Members[0].ServiceID: {fieldEndpoint: "node-a:27018"}, params.Members[1].ServiceID: {fieldEndpoint: "node-b:27018"},
		}}
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 16, Reads: pbmVerifyMaxReads - 1})
		otherSet, former := upAgent("node-y:27018"), upAgent("node-z:27018")
		otherSet.ReplicaSet, former.HeartbeatAge = "rs1", 100000
		agents := []pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018"), upAgent("node-arb:27017"), otherSet, former}
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: agents}}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("for a filesystem storage, reads again while it cannot match an agent, as metrics may come", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		params := pbmParamsOf(run.op)
		run.executor.metrics = &fakeMetricsFactReader{err: errConnectionReset, facts: map[string]map[string]any{
			params.Members[0].ServiceID: {fieldEndpoint: "mongo-a:27018"}, params.Members[1].ServiceID: {fieldEndpoint: "mongo-b:27018"},
		}}
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 2, Reads: 1})
		agents := []pbmAgent{upAgent("mongo-a:27018"), upAgent("mongo-b:27018")}
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: agents}}, nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/3", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-2"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result, "a failed metrics read is no proof")
		assert.JSONEq(t, `{"submission_id": "sub-2", "dispatch": 3, "reads": 2}`, string(resultJSON))
	})

	t.Run("names no backup agent for an S3 storage", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newConfigureRun(t, db, canarySecretAccessKey)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		agents := append([]pbmAgent{upAgent("node-x:27018")}, healthy...)
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: agents}}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("fails to read the cluster's arbiters", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newFsConfigureRun(t, db, false)
		params := pbmParamsOf(run.op)
		params.ClusterID = "not-a-uuid"
		run.executor.op.Params = encodeJSON(params)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: healthy}}, nil).Once()

		_, _, err := run.executor.Run(t.Context(), plan, key)
		require.EqualError(t, err, "pbm.configure "+run.op.ID+": failed to read the cluster's arbiters: "+
			`pq: invalid input syntax for type uuid: "not-a-uuid" (22P02)`)
	})

	t.Run("fails with the reason of a last read that failed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 14, Reads: pbmVerifyMaxReads - 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: new("agents_unread")}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "dispatch": 14, "reads": 14, "reason": "agents_unread"}`, string(resultJSON))
	})

	t.Run("fails with the generic reason after a last read that failed without one", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 14, Reads: pbmVerifyMaxReads - 1})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "dispatch": 14, "reads": 14, "reason": "agents_not_ready"}`, string(resultJSON))
	})

	t.Run("moves to the next member when a member's pmm-agent is not connected", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 0, "pbm_agents", statusParams, nil)).
			Return(notConnected(0), nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-1"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		require.NotNil(t, ref.RefusedAt)
		assert.Equal(t, pbmStepRef{Dispatch: 1, Refused: 1, RefusedAt: ref.RefusedAt, LastRefusal: ref.RefusedAt, Reason: "target_unavailable"}, ref)

		_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2", resultJSON, key)
		require.NoError(t, err)
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "dispatch": 1}`, string(resultJSON))
	})

	t.Run("blocks once every member refused for the window", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		since := time.Now().UTC().Add(-pbmRefusalWindow - time.Second)
		last := time.Now().UTC().Add(-10 * time.Second)
		key := run.step(t, db, plan, pbmStepRef{Dispatch: 3, Reads: 2, Refused: 1, RefusedAt: &since, LastRefusal: &last, Reason: "target_unavailable"})
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/3", 1, "pbm_agents", statusParams, nil)).
			Return(notConnected(1), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultBlocked, result)
		ref := decodeStepRef(t, resultJSON)
		require.NotNil(t, ref.LastRefusal)
		assert.Equal(t, pbmStepRef{
			Dispatch: 3, Reads: 2, Refused: 2, RefusedAt: &since, LastRefusal: ref.LastRefusal, Reason: pbmReasonNoAgentConnected,
		}, ref)
	})

	t.Run("reads again past as many dispatches as the cap while reads remain", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 20, Reads: 2})
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{
			Status: hostStepObserveOk, Result: &pbmHostStepResult{Agents: []pbmAgent{upAgent("node-a:27018")}},
		}, nil).Once()
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/21", 1, "pbm_agents", statusParams, nil)).
			Return(accepted("sub-2"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.JSONEq(t, `{"submission_id": "sub-2", "dispatch": 21, "reads": 3}`, string(resultJSON))
	})
}

// insertArbiter records a known arbiter of the run's replica set at the host.
func insertArbiter(t *testing.T, db *reform.DB, run configureRun, host string) {
	t.Helper()
	rsMember := int32(2)
	require.NoError(t, db.Insert(&models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: run.clusterID, ReplicaSetRef: &run.replicaSetID, Process: models.OmMemberMongod,
		Host: host, RSMemberID: &rsMember, State: models.OmMemberAccepted, IsArbiter: true,
		AddedByOperation: run.creatorID(t, db),
	}))
}

// markClusterInstalled gives the cluster the installed origin, bypassing the trigger that refuses an origin change.
func markClusterInstalled(t *testing.T, db *reform.DB, clusterID string) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := tx.Exec("SET LOCAL session_replication_role = replica")
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE om_clusters SET origin = $1 WHERE id = $2", models.OmClusterInstalled, clusterID)
		return err
	}))
}

// upAgent is an agent read that reports itself up and connected at the release PMM installs.
func upAgent(node string) pbmAgent {
	return pbmAgent{Node: node, ReplicaSet: "rs0", Version: defaultPBMVersion, HeartbeatAge: 4, PbmsOK: true, NodesOK: true}
}

func TestAgentsNotReady(t *testing.T) {
	const oldest = 300
	for _, tc := range []struct {
		name   string
		change func(agent *pbmAgent)
		want   pbmStepRef
	}{
		{name: "an unconfigured storage is not read", change: func(agent *pbmAgent) { agent.StorageOK = false }},
		{name: "a heartbeat at the limit is up", change: func(agent *pbmAgent) { agent.HeartbeatAge = 60 }},
		{
			name:   "a heartbeat past the limit",
			change: func(agent *pbmAgent) { agent.HeartbeatAge = 61 },
			want:   pbmStepRef{Reason: pbmReasonAgentStale, Agent: "node-b:27018"},
		},
		{
			name:   "a failed control collection check",
			change: func(agent *pbmAgent) { agent.PbmsOK = false },
			want:   pbmStepRef{Reason: pbmReasonAgentUnconnected, Agent: "node-b:27018"},
		},
		{
			name:   "a failed mongod check",
			change: func(agent *pbmAgent) { agent.NodesOK = false },
			want:   pbmStepRef{Reason: pbmReasonAgentUnconnected, Agent: "node-b:27018"},
		},
		{
			name:   "another version",
			change: func(agent *pbmAgent) { agent.Version = "2.16.0" },
			want:   pbmStepRef{Reason: pbmReasonAgentVersion, Agent: "node-b:27018"},
		},
		{
			name:   "an agent named by an IPv6 address",
			change: func(agent *pbmAgent) { agent.Node, agent.PbmsOK = "[fd00::2]:27018", false },
			want:   pbmStepRef{Reason: pbmReasonAgentUnconnected, Agent: "[fd00::2]:27018"},
		},
		{
			name:   "an agent named by anything but host:port is not named",
			change: func(agent *pbmAgent) { agent.Node, agent.PbmsOK = "node-b:27018 mongodb://u:p@x", false },
			want:   pbmStepRef{Reason: pbmReasonAgentUnconnected},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agents := []pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018")}
			tc.change(&agents[1])
			assert.Equal(t, tc.want, agentsNotReady(agents, "rs0", 2, defaultPBMVersion, oldest))
		})
	}

	t.Run("an agent missing", func(t *testing.T) {
		assert.Equal(t, pbmStepRef{Reason: pbmReasonAgentsMissing, Reported: 1, Expected: 2},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018")}, "rs0", 2, defaultPBMVersion, oldest))
	})

	t.Run("an agent of another replica set is neither read nor counted", func(t *testing.T) {
		other := upAgent("node-c:27018")
		other.ReplicaSet = "rs1"
		other.HeartbeatAge = 90
		assert.Equal(t, pbmStepRef{},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018"), other}, "rs0", 2, defaultPBMVersion, oldest))
		other.HeartbeatAge = 4
		assert.Equal(t, pbmStepRef{Reason: pbmReasonAgentsMissing, Reported: 1, Expected: 2},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018"), other}, "rs0", 2, defaultPBMVersion, oldest))
	})

	t.Run("an extra agent of the replica set fails unless its document predates the operation", func(t *testing.T) {
		former := upAgent("node-c:27018")
		former.HeartbeatAge = oldest + 1
		assert.Equal(t, pbmStepRef{},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018"), former}, "rs0", 2, defaultPBMVersion, oldest))
		former.HeartbeatAge = oldest
		assert.Equal(t, pbmStepRef{Reason: pbmReasonAgentStale, Agent: "node-c:27018"},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018"), upAgent("node-b:27018"), former}, "rs0", 2, defaultPBMVersion, oldest))
	})

	t.Run("a document that predates the operation does not count", func(t *testing.T) {
		former := upAgent("node-b:27018")
		former.HeartbeatAge = oldest + 1
		assert.Equal(t, pbmStepRef{Reason: pbmReasonAgentsMissing, Reported: 1, Expected: 2},
			agentsNotReady([]pbmAgent{upAgent("node-a:27018"), former}, "rs0", 2, defaultPBMVersion, oldest))
	})
}

func TestOldestAgentDocument(t *testing.T) {
	executor := &pbmStepExecutor{op: &models.OmOperation{StartedAt: new(time.Now().Add(-10 * time.Minute))}}
	assert.InDelta(t, 660, executor.oldestAgentDocument(), 5)

	executor.op.StartedAt = nil
	assert.InDelta(t, math.MaxFloat64, executor.oldestAgentDocument(), 0, "an operation not yet started reads every document")
}

func TestPbmStepsScrubThePassword(t *testing.T) {
	t.Parallel()
	t.Run("a verify that gives up on a read whose reason is not a code keeps the generic reason", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmVerifyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1", Dispatch: 14, Reads: pbmVerifyMaxReads - 1})
		reason := "pbm:" + run.password + "@localhost:27018/?authSource=admin: connection refused"
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: &reason}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.JSONEq(t, `{"submission_id": "sub-1", "dispatch": 14, "reads": 14, "reason": "agents_not_ready"}`, string(resultJSON))
	})

	t.Run("an uninstall reason that is not a code is not kept", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		plan := run.runPlan(0, pbmUninstallStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		reason := "left " + run.password + " in /etc/pbm"
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: &reason}, nil).Once()

		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.JSONEq(t, `{"submission_id": "sub-1"}`, string(resultJSON))
	})

	t.Run("an uninstall runs on once the secret is gone", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return deletePbmSecrets(tx, run.clusterID)
		}))
		plan := run.runPlan(0, pbmUninstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 0, "pbm_uninstall_member", extensionsPbmHostStepParams{OS: "ubuntu"}, nil)).
			Return(accepted("sub-1"), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
	})
}

func TestScrubSecrets(t *testing.T) {
	assert.Equal(t, "MONGODB://[redacted]@db:27017 and mongodb+srv://[redacted]@x and pw [redacted]",
		scrubSecrets("MONGODB://u:p@db:27017 and mongodb+srv://a:b@x and pw s3cret", "s3cret", ""))
	assert.Equal(t, "connect mongodb://[redacted]@db:27017 failed; retrying mongodb://[redacted]",
		scrubSecrets("connect mongodb://u:p@db:27017 failed; retrying mongodb://om_pbm:Xy7", ""),
		"a truncated connection string is redacted to its end")

	const key = "k\"e\\y<é/😀"
	for _, form := range []string{
		key,
		`k\"e\\y\u003cé/😀`,
		`k\"e\\y<é/😀`,
		`k\"e\\y<\u00e9/\ud83d\ude00`,
		`k\"e\\y<\u00E9/\uD83D\uDE00`,
		`k\"e\\y<\u00e9\/\ud83d\ude00`,
		`k\"e\\y\u003c\u00e9/\ud83d\ude00`,
	} {
		assert.Equal(t, "echo [redacted].", scrubSecrets("echo "+form+".", key), form)
	}

	const secret = "wJalr/UtnFEMI+K7MDENG"
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
		for _, before := range []string{"", "a", "ab", "abc"} {
			for _, after := range []string{"", "x", "xy", "xyz"} {
				encoded := encoding.EncodeToString([]byte(before + secret + after))
				scrubbed := scrubSecrets("echo "+encoded+".", secret)
				assert.Contains(t, scrubbed, "[redacted]", encoded)
				assert.Less(t, len(scrubbed), len("echo [redacted].")+12, "what is left around it names no part of the key: %s", scrubbed)
			}
		}
	}
	assert.Equal(t, "echo YWJj.", scrubSecrets("echo YWJj.", "abc"), "a short secret has no base64 form")
}

func TestPbmUninstallSteps(t *testing.T) {
	t.Parallel()
	t.Run("submits the member's removal without a secret and settles its items", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		member := run.memberIDs[0]
		insertPbmItem(t, db, run.pbmCluster, "package", pbmPackageName, member, models.OmOwnedPresent)
		insertPbmItem(t, db, run.pbmCluster, "file", "/etc/pbm/pbm_connection.yaml", member, models.OmOwnedPresent)
		insertPbmItem(t, db, run.pbmCluster, "package", pbmPackageName, run.memberIDs[1], models.OmOwnedPresent)
		plan := run.runPlan(0, pbmUninstallStep)
		key := run.step(t, db, plan, nil)
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key, 0, "pbm_uninstall_member", extensionsPbmHostStepParams{OS: "ubuntu"}, nil)).
			Return(accepted("sub-1"), nil).Once()
		run.backup.On("observeHostStep", mock.Anything, "sub-1").
			Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)

		_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2", []byte(`{"submission_id":"sub-1"}`), key)
		require.NoError(t, err)
		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, map[string]models.OmOwnedItemState{
			member + "/package/percona-backup-mongodb":           models.OmOwnedRemoved,
			member + "/file//etc/pbm/pbm_connection.yaml":        models.OmOwnedRemoved,
			run.memberIDs[1] + "/package/percona-backup-mongodb": models.OmOwnedPresent,
		}, itemStates(t, db, run.clusterID))
	})

	t.Run("drops the user and its custom role, then settles the replica set's items", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		insertPbmItem(t, db, run.pbmCluster, "user", pbmUserKey, "", models.OmOwnedPresent)
		insertPbmItem(t, db, run.pbmCluster, "package", pbmPackageName, run.memberIDs[0], models.OmOwnedPresent)
		plan := run.runPlan(-1, pbmDropUserStep)
		key := run.step(t, db, plan, nil)
		run.dbops.On("triggerServiceUserDropRun", mock.Anything, extensionsServiceUserDropRunRequest{
			IdempotencyKey: key + "/0/0", ReplicaSetName: "rs0", TargetHost: "node-a", Port: 27018,
			AutomationUsername: automationUsername, AutomationPassword: "automation-pw",
			Username: "om_pbm", CustomRoles: []string{"pbm_any_action"},
		}).Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()
		run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultOK), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)

		_, err = db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2", []byte(`{"run_id":"run-1"}`), key)
		require.NoError(t, err)
		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, map[string]models.OmOwnedItemState{
			"rs/user/admin.om_pbm":                               models.OmOwnedRemoved,
			run.memberIDs[0] + "/package/percona-backup-mongodb": models.OmOwnedPresent,
		}, itemStates(t, db, run.clusterID))
	})
}

func TestPbmUninstallAbandonedAfterTheDrop(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	kind := PbmUninstallKind()
	appendAcceptedState(t, db, run.pbmCluster, backupOwnerOperations)
	insertPbmItem(t, db, run.pbmCluster, "user", pbmUserKey, "", models.OmOwnedPresent)
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	plans := kind.Steps(run.op)
	drop, refresh := plans[len(plans)-2], plans[len(plans)-1]
	require.Equal(t, []string{pbmDropUserStep, pbmRefreshStep}, []string{drop.Step, refresh.Step})
	for _, plan := range plans[:len(plans)-2] {
		run.step(t, db, plan, nil)
	}
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1 WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)

	run.dbops.On("triggerServiceUserDropRun", mock.Anything, extensionsServiceUserDropRunRequest{
		IdempotencyKey: drop.idempotencyKey(run.op.ID, 1) + "/0/0", ReplicaSetName: "rs0", TargetHost: "node-a", Port: 27018,
		AutomationUsername: automationUsername, AutomationPassword: "automation-pw",
		Username: "om_pbm", CustomRoles: []string{"pbm_any_action"},
	}).Return(&extensionsDbopsRun{ID: "run-1", Status: dbopsRunRunning}, nil).Once()
	run.dbops.On("getRun", mock.Anything, "run-1").Return(finishedRun(dbopsResultOK), nil).Once()
	for _, want := range []RunOutcome{RunStepPending, RunStepSucceeded} {
		outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
		require.NoError(t, err)
		require.Equal(t, want, outcome)
	}

	started := time.Now().UTC()
	refreshKey := refresh.idempotencyKey(run.op.ID, 1)
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, refreshKey+"/0", "").
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: started}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-1").
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: started}, nil).Once()
	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	require.Equal(t, RunStepPending, outcome)
	storeResult(t, db, refreshKey, mustJSON(t, pbmStepRef{
		RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-pbmRefreshWait - time.Second)),
	}))
	run.scans.On("getScanRun", mock.Anything, "scan-1").
		Return(&scanRun{RunID: "scan-1", Status: "failed", StartedAt: started}, nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	require.Equal(t, RunStepFailed, outcome)
	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	abandoned, err := abandonOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, abandoned)

	var secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = $1", pbmSecretPurpose).Scan(&secrets))
	assert.Zero(t, secrets, "the dropped user's secret went with it")
	owner, _ := backupOwner(t, db, run.clusterID)
	assert.Empty(t, owner, "the cluster no longer counts PMM as its backup owner")
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: run.clusterID})
	require.NoError(t, err)
	assert.NotEmpty(t, resp.OperationId)
}

func TestBackupClientDecodesTheWireShapes(t *testing.T) {
	t.Parallel()
	var sent struct {
		Params map[string]json.RawMessage `json:"params"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/apps/om_backup/host-steps":
			sent.Params = nil
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
			_, _ = w.Write([]byte(`{"submission_id": null, "refusal": ` +
				`{"kind": "blocked", "detail": "Target 'exec-0' is not available", "reason": "target_unavailable"}}`))
		case "GET /api/apps/om_backup/host-steps/9":
			_, _ = w.Write([]byte(`{"status": "failed", "detail": "another user", "reason": "storage_owner_mismatch", ` +
				`"task_history_id": 14, "result": {"members": [1, 12]}}`))
		case "GET /api/apps/om_backup/host-steps/8":
			_, _ = w.Write([]byte(`{"status": "blocked", "detail": "mongosh is not installed on the member", "reason": "no_mongosh", ` +
				`"task_history_id": 13, "result": null}`))
		case "GET /api/apps/om_backup/host-steps/7":
			_, _ = w.Write([]byte(`{"status": "ok", "detail": null, "reason": null, "task_history_id": 12, "result": {"configured": false, ` +
				`"agents": [{"node": "node-a:27018", "replica_set": "rs0", "version": "2.17.0", "heartbeat_age_s": 3, ` +
				`"pbms_ok": true, "nodes_ok": true, "storage_ok": false}]}}`))
		case "GET /api/apps/om_backup/host-steps/10":
			_, _ = w.Write([]byte(`{"status": "ok", "detail": null, "reason": null, "task_history_id": 14, "result": {"kind": "pbm_status", ` +
				`"configured": true, "storage_not_initialized": null, "agents": [{"node": "node-c:27018", "version": null, "role": "A", ` +
				`"ok": false, "storage_error": false}], "running": {"type": "delete", "name": null, "stalled": true}, "snapshots": [{"name": ` +
				`"2026-12-09T13:47:28Z", "type": null, "status": "running", "pbm_status": "dumpDone", "size": null, "restore_to": null, ` +
				`"pbm_version": null}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	client := backupClient{app: newExtensionsClient(srv.URL, "test-token").app(backupAppModule)}

	resp, err := client.dispatchHostStep(asService(t.Context()), extensionsPbmHostStepRequest{StepKind: pbmHostStepAgents})
	require.NoError(t, err)
	assert.Nil(t, resp.SubmissionID)
	assert.Equal(t, &hostStepRefusal{Kind: "blocked", Detail: "Target 'exec-0' is not available", Reason: "target_unavailable"}, resp.Refusal)
	assert.NotContains(t, sent.Params, "member_no")
	assert.NotContains(t, sent.Params, "peers")

	_, err = client.dispatchHostStep(asService(t.Context()), extensionsPbmHostStepRequest{
		StepKind: pbmHostStepFsCheckCleanup, Params: extensionsPbmHostStepParams{MemberNo: new(0), Peers: []int{1, 12}},
	})
	require.NoError(t, err)
	assert.JSONEq(t, "0", string(sent.Params["member_no"]), "the writer's number is sent")
	assert.JSONEq(t, "[1, 12]", string(sent.Params["peers"]))

	_, err = client.dispatchHostStep(asService(t.Context()), extensionsPbmHostStepRequest{
		StepKind: pbmHostStepFsCheckWrite, Params: extensionsPbmHostStepParams{MemberNo: new(0)},
	})
	require.NoError(t, err)
	assert.JSONEq(t, "0", string(sent.Params["member_no"]))
	assert.NotContains(t, sent.Params, "peers")

	obs, err := client.observeHostStep(asService(t.Context()), "7")
	require.NoError(t, err)
	assert.Equal(t, hostStepObserveOk, obs.Status)
	assert.Equal(t, &pbmHostStepResult{Agents: []pbmAgent{
		{Node: "node-a:27018", ReplicaSet: "rs0", Version: "2.17.0", HeartbeatAge: 3, PbmsOK: true, NodesOK: true},
	}}, obs.Result)
	assert.Nil(t, obs.Reason)

	obs, err = client.observeHostStep(asService(t.Context()), "8")
	require.NoError(t, err)
	assert.Equal(t, &extensionsPbmHostStepObservation{Status: hostStepObserveBlocked, Reason: new("no_mongosh"), TaskHistoryID: new(int64(13))}, obs)

	obs, err = client.observeHostStep(asService(t.Context()), "9")
	require.NoError(t, err)
	assert.Equal(t, &pbmHostStepResult{Members: []int{1, 12}}, obs.Result)

	obs, err = client.observeHostStep(asService(t.Context()), "10")
	require.NoError(t, err)
	assert.Equal(t, &pbmHostStepResult{
		Configured: true, Agents: []pbmAgent{{Node: "node-c:27018", Role: "A"}},
		Kind: "pbm_status", Running: &backupRunning{Type: "delete", Stalled: true},
		Snapshots: []backupSnapshot{{Name: "2026-12-09T13:47:28Z", Status: "running"}},
	}, obs.Result)
}

func TestDbopsClientDecodesTheRunReason(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "GET /api/apps/om_dbops/runs/run-1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": "run-1", "status": "done", "result_kind": "timed_out", "result_detail": "the member is not the primary", ` +
			`"result_reason": "not_primary", "replica_set_name": "rs0", "target_host": "node-a", "started_at": "2026-12-22T01:00:00Z", ` +
			`"finished_at": null}`))
	}))
	t.Cleanup(srv.Close)
	client := dbopsClient{app: newExtensionsClient(srv.URL, "test-token").app(dbopsAppModule)}

	run, err := client.getRun(asService(t.Context()), "run-1")
	require.NoError(t, err)
	assert.Equal(t, new("not_primary"), run.ResultReason)
	assert.Equal(t, new(dbopsResultTimedOut), run.ResultKind)
}

func TestPbmKindsRunOnTheBackupExecutor(t *testing.T) {
	provider := installStepExecutorProvider{dbops: &dbopsClient{}, backup: &backupClient{}}
	kinds := []OperationKind{PbmInstallKind(), PbmUninstallKind(), PbmConfigureKind(models.NewOmSettingsRegistry()), BackupRunKind(), BackupDeleteKind()}
	for _, kind := range kinds {
		op := &models.OmOperation{Kind: kind.Kind}
		executor, err := provider.Executor(op, kind)
		require.NoError(t, err)
		pbm, ok := executor.(*pbmStepExecutor)
		require.True(t, ok, kind.Kind)
		assert.Same(t, op, pbm.op)
	}
}

func TestPbmFailure(t *testing.T) {
	t.Parallel()
	l := logrus.WithField("test", t.Name())
	params, err := json.Marshal(pbmParams{PbmVersion: defaultPBMVersion, Members: []pbmMember{{MemberID: "member-1", Host: "node-a"}}})
	require.NoError(t, err)
	failed := func(kind, errorCode string) *models.OmOperation {
		return &models.OmOperation{ID: "op-1", Kind: kind, Status: models.OmOperationFailed, ErrorCode: new(errorCode), Params: params}
	}
	expectStep := func(t *testing.T) (*reform.DB, *sqlmock.ExpectedQuery) {
		t.Helper()
		db, mock := mockDB(t)
		query := mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT target_kind, target_id, step, result FROM om_operation_steps WHERE operation_id = $1 AND status = $2 "+
				"ORDER BY finished_at DESC NULLS LAST LIMIT 1")).
			WithArgs("op-1", models.OmStepFailed)
		return db, query
	}
	step := func(targetKind, targetID, result string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"target_kind", "target_id", "step", "result"}).AddRow(targetKind, targetID, pbmInstallStep, []byte(result))
	}

	t.Run("names the member a failed host step ran on", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("member", "member-1", `{"submission_id": "sub-1", "reason": "agent_inactive"}`))

		operation := operationToProto(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Equal(t, new("pbm-agent did not become and stay active"), operation.ErrorDetail)
		assert.Equal(t, new("node-a"), operation.ErrorMemberHost)
	})

	t.Run("carries the reason a member step sent no install of an old release", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("member", "member-1", `{"reason": "pbm_version_too_old"}`))

		operation := operationToProto(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Equal(t, new("pbm_version_too_old"), operation.FailureReason)
	})

	t.Run("names no member for a replica set step", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("replica_set", "rs-1", `{"reason": "agents_missing", "reported": 1, "expected": 2}`))

		failure, host := pbmFailure(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Equal(t, new("1 of 2 backup agents reported"), failure)
		assert.Nil(t, host)
	})

	t.Run("names no member the plan does not hold", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("member", "member-2", `{"reason": "target_unavailable"}`))

		failure, host := pbmFailure(db.Querier, l, failed(pbmUninstallKind, "blocked"))
		assert.Equal(t, new("pmm-agent is not connected"), failure)
		assert.Nil(t, host)
	})

	t.Run("nothing for a step that recorded no reason", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("member", "member-1", `{"submission_id": "sub-1"}`))

		failure, host := pbmFailure(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	t.Run("nothing for a step result it cannot decode", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(step("member", "member-1", `[1]`))

		failure, host := pbmFailure(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	t.Run("nothing when no step failed", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnRows(sqlmock.NewRows([]string{"target_kind", "target_id", "step", "result"}))

		failure, host := pbmFailure(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	t.Run("nothing when the step cannot be read", func(t *testing.T) {
		db, query := expectStep(t)
		query.WillReturnError(errConnectionReset)

		failure, host := pbmFailure(db.Querier, l, failed(pbmInstallKind, "failed"))
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	t.Run("nothing while the operation is not failed", func(t *testing.T) {
		db, _ := mockDB(t)
		op := failed(pbmInstallKind, "blocked")
		op.Status = models.OmOperationRunning

		failure, host := pbmFailure(db.Querier, l, op)
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	t.Run("nothing for another kind", func(t *testing.T) {
		db, _ := mockDB(t)

		failure, host := pbmFailure(db.Querier, l, failed(installKind, "failed"))
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})

	insertStep := func(t *testing.T, db *reform.DB, run pbmRun, plan StepPlan, attempt int32, status models.OmStepStatus, result string, finished time.Time) {
		t.Helper()
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: plan.TargetKind, TargetID: plan.TargetID, Phase: plan.Phase,
			Step: plan.Step, Attempt: attempt, IdempotencyKey: plan.idempotencyKey(run.op.ID, attempt), Status: status, Epoch: 3,
			Result: []byte(result), FinishedAt: &finished,
		}))
	}

	t.Run("names the verify that failed after a member blocked twice and was resumed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		start := time.Now().UTC().Add(-time.Hour)
		memberA := run.runPlan(0, pbmInstallStep)
		insertStep(t, db, run, memberA, 1, models.OmStepFailed, `{"reason": "target_unavailable"}`, start)
		insertStep(t, db, run, memberA, 2, models.OmStepFailed, `{"reason": "target_unavailable"}`, start.Add(10*time.Minute))
		insertStep(t, db, run, memberA, 3, models.OmStepSucceeded, `{"submission_id": "sub-3"}`, start.Add(20*time.Minute))
		insertStep(t, db, run, run.runPlan(1, pbmInstallStep), 1, models.OmStepSucceeded, `{"submission_id": "sub-4"}`, start.Add(21*time.Minute))
		insertStep(t, db, run, run.runPlan(-1, pbmVerifyStep), 1, models.OmStepFailed,
			`{"reason": "agents_missing", "reported": 1, "expected": 2}`, start.Add(30*time.Minute))
		run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(string(StepResultFailed))

		failure, host := pbmFailure(db.Querier, l, run.op)
		assert.Equal(t, new("1 of 2 backup agents reported"), failure)
		assert.Nil(t, host)
	})

	t.Run("names no cause for a deadline reached after a block was resolved", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		start := time.Now().UTC().Add(-time.Hour)
		memberA := run.runPlan(0, pbmInstallStep)
		insertStep(t, db, run, memberA, 1, models.OmStepFailed, `{"reason": "target_unavailable"}`, start)
		insertStep(t, db, run, memberA, 2, models.OmStepSucceeded, `{"submission_id": "sub-2"}`, start.Add(10*time.Minute))
		run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(reasonOperationTimedOut)

		failure, host := pbmFailure(db.Querier, l, run.op)
		assert.Nil(t, failure)
		assert.Nil(t, host)

		run.op.ErrorCode = nil
		failure, host = pbmFailure(db.Querier, l, run.op)
		assert.Nil(t, failure)
		assert.Nil(t, host)
	})
}

func TestPbmReasonDetail(t *testing.T) {
	for _, tc := range []struct {
		ref  pbmStepRef
		kind string
		want string
	}{
		{pbmStepRef{}, pbmInstallKind, ""},
		{pbmStepRef{Reason: "no_credentials"}, pbmInstallKind, "systemd on the member did not load the connection string as a unit credential"},
		{pbmStepRef{Reason: "unauthorized"}, pbmInstallKind, "the automation user lacks the privilege to manage users"},
		{pbmStepRef{Reason: pbmReasonAgentStale, Agent: "node-b:27018"}, pbmInstallKind, "the backup agent on node-b:27018 has not reported in the last 60 s"},
		{pbmStepRef{Reason: pbmReasonAgentUnconnected}, pbmInstallKind, "a backup agent reports a failed connection check"},
		{pbmStepRef{Reason: pbmReasonAgentVersion, Agent: "node-b:27018"}, pbmInstallKind, "the backup agent on node-b:27018 does not run PBM 2.17.0"},
		{
			pbmStepRef{Reason: pbmReasonVersionTooOld},
			pbmInstallKind,
			"this install is for PBM 2.17.0, but the oldest release PMM installs is 2.18.0; abandon it, then install PBM again",
		},
		{pbmStepRef{Reason: pbmReasonAgentsMissing, Reported: 0, Expected: 3}, pbmInstallKind, "0 of 3 backup agents reported"},
		{pbmStepRef{Reason: pbmReasonNoAgentConnected}, pbmInstallKind, "no member's pmm-agent is connected"},
		{pbmStepRef{Reason: hostStepRefusalTargetUnavailable}, pbmInstallKind, "pmm-agent is not connected"},
		{
			pbmStepRef{Reason: hostStepRefusalTargetUnavailable, Sealed: true, MemberIndex: 1},
			pbmConfigureKind,
			"the pmm-agent on node-b, which may have received the configuration, is not connected; " +
				"start it and resume, or abandon this operation and configure PBM again",
		},
		{pbmStepRef{Reason: pbmReasonStepLost}, pbmInstallKind, "the step's task record was lost"},
		{pbmStepRef{Reason: pbmReasonStateNotRefreshed}, pbmInstallKind, "PBM was installed and verified, but the backup state could not be refreshed"},
		{pbmStepRef{Reason: pbmReasonStateNotRefreshed}, pbmUninstallKind, "PBM was removed and its user dropped, but the backup state could not be refreshed"},
		{pbmStepRef{Reason: "disk_full"}, pbmInstallKind, "the step failed"},
		{pbmStepRef{Reason: "Disk is full on /var"}, pbmInstallKind, "the step failed"},
	} {
		t.Run(tc.kind+" "+tc.ref.Reason, func(t *testing.T) {
			params := pbmParams{PbmVersion: "2.17.0", Members: []pbmMember{{Host: "node-a"}, {Host: "node-b"}}}
			assert.Equal(t, tc.want, pbmReasonDetail(tc.ref, tc.kind, params))
		})
	}
}

// pbmFailure returns the text and the host of a failed operation's cause.
func pbmFailure(q *reform.Querier, l *logrus.Entry, op *models.OmOperation) (*string, *string) {
	cause := pbmFailureOf(q, l, op)
	return cause.detail, cause.host
}

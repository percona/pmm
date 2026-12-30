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
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeDbopsRunner struct {
	triggered []extensionsTriggerDbopsRunRequest
	run       *extensionsDbopsRun
	nextID    int
}

func (f *fakeDbopsRunner) triggerRun(_ context.Context, req extensionsTriggerDbopsRunRequest) (*extensionsDbopsRun, error) {
	f.triggered = append(f.triggered, req)
	f.nextID++
	return &extensionsDbopsRun{ID: fmt.Sprintf("dbops-%d", f.nextID), Status: dbopsRunRunning}, nil
}

func (f *fakeDbopsRunner) getRun(_ context.Context, _ string) (*extensionsDbopsRun, error) {
	return f.run, nil
}

// importRunningOp creates a confirmed admin-creds import and runs its enter-running hook, so the cluster,
// replica set, members and the pending automation secret exist as they do when the createUser step runs.
func importRunningOp(t *testing.T, db *reform.DB, members []importMember) *models.OmOperation {
	t.Helper()
	operationID := uuid.New().String()
	adminSecretID := uuid.New().String()
	params, err := json.Marshal(importParams{
		Route: importRouteAdminCreds, Origin: importOriginImported,
		ReplicaSetName: "rs0", ReplicaSetID: uuid.New().String(),
		ClusterID: uuid.New().String(), AdminSecretID: adminSecretID, Members: members,
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: operationID, Kind: importKind, KindVersion: 1,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	adminUsername := "opadmin"
	expiresAt := time.Now().Add(time.Hour)
	require.NoError(t, models.CreateOmSecret(db.Querier, &models.OmSecret{
		ID: adminSecretID, Purpose: importSecretAdministrator, OperationID: &operationID, ExpiresAt: &expiresAt,
		Generation: models.OmSecretCurrent, Username: &adminUsername, Payload: "admin-pw",
	}))
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return importOnEnterRunning(tx, op)
	}))
	return op
}

func insertImportStep(t *testing.T, db *reform.DB, op *models.OmOperation, key string, result []byte) {
	t.Helper()
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID,
		TargetKind: models.OmStepTargetReplicaSet, TargetID: importParamsOf(op).ReplicaSetID,
		Phase: importCreateUserPhase, Step: importCreateUserStep, Attempt: 1, IdempotencyKey: key,
		Status: models.OmStepUnknown, Result: result,
	}))
}

func automationSecretPassword(t *testing.T, db *reform.DB, op *models.OmOperation) string {
	t.Helper()
	var secretID string
	require.NoError(t, db.QueryRow(
		"SELECT id FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND generation = $3",
		op.ID, importSecretAutomation, models.OmSecretPending).Scan(&secretID))
	secret, err := models.FindOmSecretByID(db.Querier, secretID)
	require.NoError(t, err)
	return string(secret.Payload)
}

func TestImportExecutorDispatchesTheFirstMember(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := importRunningOp(t, db, []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0},
		{MemberID: uuid.New().String(), Host: "node-b", RSMemberID: 1},
	})
	fake := &fakeDbopsRunner{}
	executor := &importStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, resultJSON, err := executor.Run(t.Context(), StepPlan{}, op.ID+"/create/1")
	require.NoError(t, err)
	assert.Equal(t, StepResultTimedOut, result, "a freshly dispatched run is inconclusive")
	require.Len(t, fake.triggered, 1)
	req := fake.triggered[0]
	assert.Equal(t, "node-a", req.TargetHost, "the first candidate member is targeted first")
	assert.Equal(t, "rs0", req.ReplicaSetName)
	assert.Equal(t, "opadmin", req.AdminUsername)
	assert.Equal(t, "admin-pw", req.AdminPassword)
	assert.Equal(t, automationUsername, req.AutomationUsername)
	assert.Equal(t, automationSecretPassword(t, db, op), req.AutomationPassword, "the provisioned automation password is sent")
	assert.Equal(t, automationUserRoles, req.Roles)
	assert.Equal(t, uint32(27017), req.Port, "a member with no registered service port uses the default")

	ref := importRunRef{}
	require.NoError(t, json.Unmarshal(resultJSON, &ref))
	assert.Equal(t, "dbops-1", ref.RunID)
	assert.Equal(t, 0, ref.MemberIndex)
}

func TestImportExecutorMapsOutcome(t *testing.T) {
	t.Parallel()
	ok, blocked, failed := dbopsResultOK, dbopsResultBlocked, dbopsResultFailed
	for _, tc := range []struct {
		name   string
		run    *extensionsDbopsRun
		result StepResultKind
	}{
		{"running", &extensionsDbopsRun{Status: dbopsRunRunning}, StepResultTimedOut},
		{"ok", &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &ok}, StepResultOk},
		{"blocked", &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &blocked}, StepResultBlocked},
		{"failed", &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &failed}, StepResultFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			op := importRunningOp(t, db, []importMember{{MemberID: uuid.New().String(), Host: "node-a"}})
			key := op.ID + "/create/1"
			insertImportStep(t, db, op, key, []byte(`{"run_id":"dbops-1","member_index":0}`))
			fake := &fakeDbopsRunner{run: tc.run}
			executor := &importStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

			result, _, err := executor.Run(t.Context(), StepPlan{}, key)
			require.NoError(t, err)
			assert.Equal(t, tc.result, result)
			assert.Empty(t, fake.triggered, "an existing run is polled, not re-triggered")
		})
	}
}

func TestImportExecutorAdvancesToTheNextMemberOnNotPrimary(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := importRunningOp(t, db, []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0},
		{MemberID: uuid.New().String(), Host: "node-b", RSMemberID: 1},
	})
	key := op.ID + "/create/1"
	insertImportStep(t, db, op, key, []byte(`{"run_id":"dbops-1","member_index":0}`))
	timedOut := dbopsResultTimedOut
	fake := &fakeDbopsRunner{run: &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &timedOut}}
	executor := &importStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, resultJSON, err := executor.Run(t.Context(), StepPlan{}, key)
	require.NoError(t, err)
	assert.Equal(t, StepResultTimedOut, result)
	require.Len(t, fake.triggered, 1)
	assert.Equal(t, "node-b", fake.triggered[0].TargetHost, "a non-primary target advances to the next member")
	assert.Equal(t, automationSecretPassword(t, db, op), fake.triggered[0].AutomationPassword,
		"the same automation password is sent so create-or-update converges")

	next := importRunRef{}
	require.NoError(t, json.Unmarshal(resultJSON, &next))
	assert.Equal(t, 1, next.MemberIndex)
}

func TestImportExecutorFailsWhenNoMemberIsPrimary(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := importRunningOp(t, db, []importMember{{MemberID: uuid.New().String(), Host: "node-a"}})
	key := op.ID + "/create/1"
	insertImportStep(t, db, op, key, []byte(`{"run_id":"dbops-1","member_index":0}`))
	timedOut := dbopsResultTimedOut
	fake := &fakeDbopsRunner{run: &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &timedOut}}
	executor := &importStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, _, err := executor.Run(t.Context(), StepPlan{}, key)
	require.NoError(t, err)
	assert.Equal(t, StepResultFailed, result, "a lone member that is not primary has no next to advance to")
	assert.Empty(t, fake.triggered)
}

func TestImportCandidateMembersSkipsArbitersAndHostless(t *testing.T) {
	candidates := importCandidateMembers(importParams{Members: []importMember{
		{Host: "node-a"},
		{Host: "arb", IsArbiter: true},
		{Host: ""},
		{Host: "node-b"},
	}})
	hosts := make([]string, 0, len(candidates))
	for _, member := range candidates {
		hosts = append(hosts, member.Host)
	}
	assert.Equal(t, []string{"node-a", "node-b"}, hosts)
}

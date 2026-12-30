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

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeDropRunner struct {
	triggered []extensionsTriggerDropUserRequest
	run       *extensionsDbopsRun
	nextID    int
}

func (f *fakeDropRunner) triggerDrop(_ context.Context, req extensionsTriggerDropUserRequest) (*extensionsDbopsRun, error) {
	f.triggered = append(f.triggered, req)
	f.nextID++
	return &extensionsDbopsRun{ID: fmt.Sprintf("drop-%d", f.nextID), Status: dbopsRunRunning}, nil
}

func (f *fakeDropRunner) getRun(_ context.Context, _ string) (*extensionsDbopsRun, error) {
	return f.run, nil
}

// releaseRunningOp creates a managed cluster and a running release operation whose sealed plan carries the
// automation user, its secret and the given member hosts the drop-user step iterates.
func releaseRunningOp(t *testing.T, db *reform.DB, hosts []string) *models.OmOperation {
	t.Helper()
	fixture := newManagedCluster(t, db, models.OmClusterImported)
	members := make([]releaseMember, 0, len(hosts))
	for _, host := range hosts {
		members = append(members, releaseMember{MemberID: uuid.New().String(), Host: host})
	}
	params, err := json.Marshal(releaseParams{
		ClusterID: fixture.clusterID, Origin: string(models.OmClusterImported),
		ReplicaSetID: fixture.replicaSetID, ReplicaSetName: "rs0",
		AutomationUsername: automationUsername, AutomationSecretID: fixture.secretID,
		Members: members,
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: releaseKind, KindVersion: 1,
		Status: models.OmOperationRunning, Version: 1, ParamsRevision: 1, ClusterID: &fixture.clusterID,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func insertReleaseStep(t *testing.T, db *reform.DB, op *models.OmOperation, key string, result []byte) {
	t.Helper()
	require.NoError(t, db.Insert(&models.OmOperationStep{
		ID: uuid.New().String(), OperationID: op.ID,
		TargetKind: models.OmStepTargetReplicaSet, TargetID: releaseParamsOf(op).ReplicaSetID,
		Phase: releaseRunPhase, Step: releaseDropUserStep, Attempt: 1, IdempotencyKey: key,
		Status: models.OmStepUnknown, Result: result,
	}))
}

func TestReleaseExecutorDispatchesTheFirstMember(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := releaseRunningOp(t, db, []string{"node-a", "node-b"})
	fake := &fakeDropRunner{}
	executor := &releaseStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, resultJSON, err := executor.Run(t.Context(), StepPlan{}, op.ID+"/drop/1")
	require.NoError(t, err)
	assert.Equal(t, StepResultTimedOut, result, "a freshly dispatched run is inconclusive")
	require.Len(t, fake.triggered, 1)
	req := fake.triggered[0]
	assert.Equal(t, "node-a", req.TargetHost, "the first candidate member is targeted first")
	assert.Equal(t, "rs0", req.ReplicaSetName)
	assert.Equal(t, automationUsername, req.AutomationUsername)
	assert.Equal(t, "automation-pw", req.AutomationPassword, "the stored automation password authenticates the drop")
	assert.Equal(t, uint32(27017), req.Port, "a member with no registered service port uses the default")

	ref := releaseRunRef{}
	require.NoError(t, json.Unmarshal(resultJSON, &ref))
	assert.Equal(t, "drop-1", ref.RunID)
	assert.Equal(t, 0, ref.MemberIndex)
}

func TestReleaseExecutorMapsOutcome(t *testing.T) {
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
			op := releaseRunningOp(t, db, []string{"node-a"})
			key := op.ID + "/drop/1"
			insertReleaseStep(t, db, op, key, []byte(`{"run_id":"drop-1","member_index":0}`))
			fake := &fakeDropRunner{run: tc.run}
			executor := &releaseStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

			result, _, err := executor.Run(t.Context(), StepPlan{}, key)
			require.NoError(t, err)
			assert.Equal(t, tc.result, result)
			assert.Empty(t, fake.triggered, "an existing run is polled, not re-triggered")
		})
	}
}

func TestReleaseExecutorAdvancesToTheNextMemberOnNotPrimary(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := releaseRunningOp(t, db, []string{"node-a", "node-b"})
	key := op.ID + "/drop/1"
	insertReleaseStep(t, db, op, key, []byte(`{"run_id":"drop-1","member_index":0}`))
	timedOut := dbopsResultTimedOut
	fake := &fakeDropRunner{run: &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &timedOut}}
	executor := &releaseStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, resultJSON, err := executor.Run(t.Context(), StepPlan{}, key)
	require.NoError(t, err)
	assert.Equal(t, StepResultTimedOut, result)
	require.Len(t, fake.triggered, 1)
	assert.Equal(t, "node-b", fake.triggered[0].TargetHost, "a non-primary target advances to the next member")

	next := releaseRunRef{}
	require.NoError(t, json.Unmarshal(resultJSON, &next))
	assert.Equal(t, 1, next.MemberIndex)
}

func TestReleaseExecutorFailsWhenNoMemberIsPrimary(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := releaseRunningOp(t, db, []string{"node-a"})
	key := op.ID + "/drop/1"
	insertReleaseStep(t, db, op, key, []byte(`{"run_id":"drop-1","member_index":0}`))
	timedOut := dbopsResultTimedOut
	fake := &fakeDropRunner{run: &extensionsDbopsRun{Status: dbopsRunDone, ResultKind: &timedOut}}
	executor := &releaseStepExecutor{db: db, dbops: fake, op: op, l: logrus.WithField("test", t.Name())}

	result, _, err := executor.Run(t.Context(), StepPlan{}, key)
	require.NoError(t, err)
	assert.Equal(t, StepResultFailed, result, "a lone member that is not primary has no next to advance to")
	assert.Empty(t, fake.triggered)
}

func TestReleaseCandidateMembersSkipsHostless(t *testing.T) {
	candidates := releaseCandidateMembers(releaseParams{Members: []releaseMember{
		{Host: "node-a"},
		{Host: ""},
		{Host: "node-b"},
	}})
	hosts := make([]string, 0, len(candidates))
	for _, member := range candidates {
		hosts = append(hosts, member.Host)
	}
	assert.Equal(t, []string{"node-a", "node-b"}, hosts)
}

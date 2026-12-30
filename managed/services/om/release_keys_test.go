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
	"testing"
	"time"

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

// keyRelease is a managed cluster both of whose members hold a typed storage key.
type keyRelease struct {
	pbmCluster

	svc    *Service
	reader *fakeFactReader
	placer *models.OmOperation
	keyRef string
}

// newKeyRelease places a typed key on the cluster's members, the cluster's own or its project's.
func newKeyRelease(t *testing.T, db *reform.DB, scope models.OmSettingSource) keyRelease {
	t.Helper()
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	reader := &fakeFactReader{check: "pbm.uninstall_check", facts: map[string]map[string]any{}, at: map[string]time.Time{}, errs: map[string]error{}}
	svc.pbmFactReader = reader
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(reg, true))
	target := models.ClusterSettingTarget(fixture.clusterID)
	if scope == models.OmSettingSourceProject {
		var projectID string
		require.NoError(t, db.QueryRow("SELECT project_id FROM om_clusters WHERE id = $1", fixture.clusterID).Scan(&projectID))
		target = models.ProjectSettingTarget(projectID)
	}
	applyBackupSettings(t, db, reg, target, map[string]string{
		backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey),
	})
	r := keyRelease{pbmCluster: fixture, svc: svc, reader: reader, placer: insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationSucceeded)}
	require.NoError(t, db.QueryRow("SELECT id FROM om_secrets WHERE discriminator = $1", backupCredentialsKey).Scan(&r.keyRef))
	for i := range fixture.memberIDs {
		putStorageKey(t, db, r.placer, r.member(i), r.keyRef)
	}
	return r
}

func (r keyRelease) member(i int) pbmMember {
	return pbmMember{MemberID: r.memberIDs[i], Host: pbmTestHosts[i], NodeID: r.nodeIDs[i]}
}

// removed records that a step removed the key from the member.
func (r keyRelease) removed(t *testing.T, db *reform.DB, i int) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return closeStorageKeyItems(tx, r.placer, r.clusterID, r.nodeIDs[i], "")
	}))
}

// trigger opens a release and returns it with the plan its check works out.
func (r keyRelease) trigger(t *testing.T, db *reform.DB, keep bool) *models.OmOperation {
	t.Helper()
	resp, err := r.svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: r.clusterID, KeepStorageKey: keep})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	params, err := r.svc.replanRelease(t.Context(), op)
	require.NoError(t, err)
	if params != nil {
		_, err = db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", params, op.ID)
		require.NoError(t, err)
		op.Params = params
	}
	return op
}

func (r keyRelease) stale(t *testing.T, db *reform.DB, op *models.OmOperation) bool {
	t.Helper()
	var stale bool
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		stale, err = r.svc.releasePlanStale(t.Context(), tx, op)
		return err
	}))
	return stale
}

// releaseStepNames lists a release's steps, a member's with its host.
func (r keyRelease) releaseStepNames(op *models.OmOperation) []string {
	hosts := map[string]string{r.memberIDs[0]: "/node-a", r.memberIDs[1]: "/node-b"}
	plans := releaseSteps(op)
	names := make([]string, 0, len(plans))
	for _, plan := range plans {
		names = append(names, plan.Step+hosts[plan.TargetID])
	}
	return names
}

func TestReleaseStorageKeyPlan(t *testing.T) {
	t.Parallel()
	removal := []string{"pbm_storage_key/node-a", "pbm_storage_key/node-b", "storage_key_check", "drop_automation_user"}

	t.Run("removes the key by default, before the user is dropped", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		assert.ElementsMatch(t, removal, r.releaseStepNames(op))
		assert.Equal(t, removal[2:], r.releaseStepNames(op)[2:])
		params := releaseParamsOf(op).keyParams()
		assert.Equal(t, &pbmKeyPlan{Action: "remove", Members: params.Keys.Members}, params.Keys)
		assert.Equal(t, "exec-1", params.Members[0].ExecutorHost)
		assert.Equal(t, releaseDeadline+2*pbmStorageKeyStepLimit, releaseDeadlineOf(op))
		assert.Len(t, releaseSubjects(op), 2)
		assert.Len(t, releaseCheckSet(op).Rules, 1)
		assert.Equal(t, map[string]string{r.memberIDs[0]: r.nodeIDs[0], r.memberIDs[1]: r.nodeIDs[1]}, releaseAgentNodes(op))
		assert.NotContains(t, string(op.Params), canarySecretAccessKey)

		again, err := r.svc.replanRelease(t.Context(), op)
		require.NoError(t, err)
		assert.Nil(t, again, "the same members make the same plan")
	})

	t.Run("a kept key is only tidied, and checks nothing", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		_, err := db.Exec("UPDATE om_owned_items SET spec = jsonb_set(spec, '{key,storage_id}', '\"s3-1\"') WHERE purpose = $1", storageKeyItemPurpose)
		require.NoError(t, err)
		op := r.trigger(t, db, true)
		assert.ElementsMatch(t, []string{"pbm_storage_key/node-a", "pbm_storage_key/node-b", "drop_automation_user"}, r.releaseStepNames(op))
		plan := releaseParamsOf(op).keyParams().Keys
		assert.Equal(t, "tidy", plan.Action)
		assert.Equal(t, "s3-1", plan.StorageID)
		assert.Empty(t, releaseSubjects(op))
		assert.Empty(t, releaseAgentNodes(op))
		assert.Empty(t, releaseCheckSet(op).Rules)
		assert.Equal(t, scanProfileManaged, checkProfile(op))
	})

	t.Run("a cluster without a key has no key steps and nothing to choose", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		r.removed(t, db, 1)
		plan, err := r.svc.GetReleasePlan(t.Context(), &omv1.GetReleasePlanRequest{ClusterId: r.clusterID})
		require.NoError(t, err)
		assert.Nil(t, plan.StorageKey)
		op := r.trigger(t, db, false)
		assert.Equal(t, []string{"drop_automation_user"}, r.releaseStepNames(op))
		assert.Equal(t, releaseDeadline, releaseDeadlineOf(op))
	})

	t.Run("a release planned again leaves out a member without the key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		require.False(t, r.stale(t, db, op))
		r.removed(t, db, 0)
		assert.True(t, r.stale(t, db, op))
		assert.Equal(t, []string{"pbm_storage_key/node-b", "storage_key_check", "drop_automation_user"}, func() []string {
			params, err := r.svc.replanRelease(t.Context(), op)
			require.NoError(t, err)
			return r.releaseStepNames(&models.OmOperation{Kind: releaseKind, Params: params})
		}())
	})

	t.Run("a key placed while the release waits makes its plan stale", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 1)
		op := r.trigger(t, db, false)
		assert.Equal(t, []string{pbmTestHosts[0]}, releaseParamsOf(op).Keys.hosts())
		require.False(t, r.stale(t, db, op))
		putStorageKey(t, db, r.placer, r.member(1), r.keyRef)
		assert.True(t, r.stale(t, db, op))
	})

	t.Run("a key only the scan knows counts until a step removed it", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		r.removed(t, db, 1)
		r.reader.facts[r.memberIDs[0]] = map[string]any{
			factPbmHostStorageKeyItems: []any{"credential"}, factPbmHostStorageKeyRef: r.keyRef,
		}
		hosts := func() []string {
			plan, err := r.svc.GetReleasePlan(t.Context(), &omv1.GetReleasePlanRequest{ClusterId: r.clusterID})
			require.NoError(t, err)
			return plan.GetStorageKey().GetHosts()
		}
		r.reader.at[r.memberIDs[0]] = time.Now().Add(-time.Hour)
		assert.Empty(t, hosts(), "the scan is older than the removal")
		r.reader.at[r.memberIDs[0]] = time.Now().Add(time.Minute)
		assert.Equal(t, []string{"node-a"}, hosts())
		for _, running := range []string{r.keyRef, "invalid"} {
			r.reader.facts[r.memberIDs[0]] = hostKeyFacts("absent", running)
			assert.Equal(t, []string{"node-a"}, hosts(), "pbm-agent still runs with it")
		}
		r.reader.facts[r.memberIDs[0]] = hostKeyFacts("absent", "absent")
		assert.Empty(t, hosts())
	})
}

func TestGetReleasePlan(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceProject)
	_, err := db.Exec("UPDATE om_projects SET name = 'shop' WHERE id = (SELECT project_id FROM om_clusters WHERE id = $1)", r.clusterID)
	require.NoError(t, err)
	req := &omv1.GetReleasePlanRequest{ClusterId: r.clusterID}
	want := &omv1.ReleaseStorageKey{Hosts: pbmTestHosts, Scope: omv1.OmSettingSource_OM_SETTING_SOURCE_PROJECT, ProjectNames: []string{"shop"}, OnEveryMember: true}

	plan, err := r.svc.GetReleasePlan(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, want, plan.StorageKey)
	assert.Nil(t, plan.OperationId, "reading starts nothing")

	op := r.trigger(t, db, true)
	plan, err = r.svc.GetReleasePlan(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, op.ID, plan.GetOperationId())
	for _, keep := range []bool{true, false} {
		resp, err := r.svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: r.clusterID, KeepStorageKey: keep})
		if keep {
			require.NoError(t, err)
			assert.Equal(t, op.ID, resp.OperationId)
			continue
		}
		assertStatus(t, err, codes.FailedPrecondition, "A release that keeps the storage key is already open")
	}
	_, err = r.svc.GetReleasePlan(t.Context(), &omv1.GetReleasePlanRequest{ClusterId: "no-uuid"})
	assertStatus(t, err, codes.NotFound, "managed cluster no-uuid was not found")

	_, err = db.Exec("WITH other AS (INSERT INTO om_projects (id, name, is_default, created_at, updated_at) VALUES ($1, 'other', false, now(), now()) RETURNING id) "+
		"UPDATE om_clusters SET project_id = (SELECT id FROM other) WHERE id = $2", uuid.New().String(), r.clusterID)
	require.NoError(t, err)
	plan, err = r.svc.GetReleasePlan(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, want, plan.StorageKey, "the key belongs to the project it was typed for")

	_, err = db.Exec("DELETE FROM om_secrets WHERE id = $1", r.keyRef)
	require.NoError(t, err)
	plan, err = r.svc.GetReleasePlan(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, r.keyRef, func() string {
		var ref string
		require.NoError(t, db.QueryRow("SELECT spec->'key'->>'key_ref' FROM om_owned_items WHERE purpose = $1 LIMIT 1", storageKeyItemPurpose).Scan(&ref))
		return ref
	}(), "the record outlives the key")
	assert.Equal(t, pbmTestHosts, plan.GetStorageKey().GetHosts())
}

// keyReleaseRun runs the steps of a release over its own mocks.
func (r keyRelease) keyReleaseRun(t *testing.T, db *reform.DB, op *models.OmOperation) (pbmRun, *releaseStepExecutor, *fakeDropRunner) {
	t.Helper()
	_, err := db.Exec("UPDATE om_operations SET status = 'running', started_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
	op.Status, op.StartedAt = models.OmOperationRunning, new(time.Now())
	run := pbmRun{pbmCluster: r.pbmCluster, op: op, backup: newMockPbmHostStepRunner(t)}
	l := logrus.WithField("test", t.Name())
	r.reader.facts[r.memberIDs[0]] = map[string]any{factAgentElevation: elevationRoot}
	r.reader.facts[r.memberIDs[1]] = map[string]any{factAgentElevation: elevationRoot}
	drop := &fakeDropRunner{}
	return run, &releaseStepExecutor{
		db: db, dbops: drop, op: op, l: l, keys: &pbmStepExecutor{db: db, backup: run.backup, reader: r.reader, op: op, l: l},
	}, drop
}

func TestReleaseStorageKeySteps(t *testing.T) {
	t.Parallel()
	observe := func(t *testing.T, r keyRelease, db *reform.DB, op *models.OmOperation, i int, obs *extensionsPbmHostStepObservation) StepResultKind {
		t.Helper()
		run, executor, _ := r.keyReleaseRun(t, db, op)
		run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(obs, nil).Once()
		plan := run.runPlan(i, pbmStorageKeyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"})
		result, encoded, err := executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		stepStatus := models.OmStepSucceeded
		if result == StepResultFailed {
			stepStatus = models.OmStepFailed
		}
		_, err = db.Exec("UPDATE om_operation_steps SET result = $1, status = $2 WHERE idempotency_key = $3", encoded, stepStatus, key)
		require.NoError(t, err)
		return result
	}
	fail := func(t *testing.T, db *reform.DB, op *models.OmOperation) *string {
		t.Helper()
		op.Status, op.ErrorCode = models.OmOperationFailed, new("step_failed")
		return releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op).detail
	}

	t.Run("a removal ends the member's record, and a failed one names who may still hold the key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		result := observe(t, r, db, op, 0, keyResult(t, hostStepObserveOk, "", `{"kind":"pbm_storage_key","result":"removed","previous":"none"}`))
		require.Equal(t, StepResultOk, result)
		assert.Empty(t, memberKeyItems(t, db, r.memberIDs[0]))

		_, executor, drop := r.keyReleaseRun(t, db, op)
		check := StepPlan{Phase: releaseRunPhase, Step: releaseKeyCheckStep, TargetKind: models.OmStepTargetReplicaSet, TargetID: r.replicaSetID}
		result, encoded, err := executor.Run(t.Context(), check, uuid.New().String())
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		ref := decodeStepRef(t, encoded)
		assert.Equal(t, releaseReasonKeyLeft, ref.Reason)
		assert.Equal(t, []string{"node-b"}, ref.Nodes)
		assert.Empty(t, drop.triggered)

		result = observe(t, r, db, op, 1, keyResult(t, hostStepObserveFailed, pbmReasonWriteFailed, ""))
		require.Equal(t, StepResultFailed, result)
		detail := fail(t, db, op)
		require.NotNil(t, detail)
		assert.Equal(t, "The storage key may still be on a host: PMM could not write the storage key's files on the member. "+
			"Resume, or abandon this release and start again with the key kept.", *detail)
		_, err = db.Exec("UPDATE om_operations SET status = 'failed' WHERE id = $1", op.ID)
		require.NoError(t, err)
		report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{"node-a"}, report.RemovedHosts)
		assert.Equal(t, []string{"node-b"}, report.FailedHosts)
		assert.Equal(t, pbmTestHosts, report.StorageKey.Hosts)
		assert.Empty(t, report.UncleanedHosts)

		// The abandoned release leaves a new one to keep the key where it still is.
		_, err = db.Exec("UPDATE om_operations SET status = 'abandoned', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		kept := r.trigger(t, db, true)
		assert.Equal(t, []string{"node-b"}, releaseParamsOf(kept).Keys.hosts())
	})

	t.Run("the check passes once no record is left", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, false)
		r.removed(t, db, 0)
		r.removed(t, db, 1)
		_, executor, _ := r.keyReleaseRun(t, db, op)
		result, _, err := executor.Run(t.Context(), StepPlan{Step: releaseKeyCheckStep}, uuid.New().String())
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("a kept key does not stop the release where PMM cannot clean up", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		op := r.trigger(t, db, true)
		for i := range r.memberIDs {
			obs := keyResult(t, hostStepObserveOk, "", `{"kind":"pbm_storage_key","result":"tidied","previous":"none"}`)
			if i == 1 {
				obs = keyResult(t, hostStepObserveFailed, pbmReasonWriteFailed, "")
			}
			result := observe(t, r, db, op, i, obs)
			assert.Equal(t, StepResultOk, result)
		}
		_, err := db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.True(t, report.KeepStorageKey)
		assert.Equal(t, pbmTestHosts, report.GetStorageKey().GetHosts())
		assert.Equal(t, []string{"node-b"}, report.UncleanedHosts)
	})
}

func TestReleaseCheckNamesTheHostsToAdminsOnly(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	op := r.trigger(t, db, false)
	op.Status = models.OmOperationFailed
	const keep = ", or abandon this release and start again with the key kept."
	for code, tc := range map[string]struct {
		path, want string
		hosts      []string
	}{
		pbmReasonNoAgentConnected: {
			"", "Cannot remove the storage key from a host: it is not connected. Bring it back and resume" + keep, pbmTestHosts,
		},
		hostStepRefusalTargetUnavailable: {
			r.memberIDs[1], "Cannot remove the storage key from a host: it is not connected. Bring it back and resume" + keep, []string{"node-b"},
		},
		elevationReasonSudoLimited: {
			r.memberIDs[0], "Cannot remove the storage key from a host: pmm-agent cannot run commands as root there. Correct that and resume" + keep,
			[]string{"node-a"},
		},
		elevationReasonCannotElevate: {
			"", "Cannot remove the storage key from a host: pmm-agent cannot run commands as root there. Correct that and resume" + keep, nil,
		},
		reasonOperationTimedOut: {
			"", "The check before the release did not end in time. Resume to check again" + keep, nil,
		},
		"checks_failed": {"", "The check before the release did not pass. Resume to check again" + keep, nil},
	} {
		op.ErrorCode, op.ErrorFields = &code, encodeJSON(checkFailureFields{Path: tc.path})
		cause := releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
		assert.Equal(t, pbmFailureCause{reason: code, detail: &tc.want}, cause)
		_, err := db.Exec("UPDATE om_operations SET status = 'failed', error_code = $1, error_fields = $2 WHERE id = $3", code, op.ErrorFields, op.ID)
		require.NoError(t, err)
		report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Equal(t, tc.hosts, report.FailedHosts)
	}
}

func TestReleaseDeletesTheClustersOwnKeyOnly(t *testing.T) {
	t.Parallel()
	for scope, left := range map[models.OmSettingSource]int{models.OmSettingSourceCluster: 0, models.OmSettingSourceProject: 1} {
		for _, keep := range []bool{true, false} {
			t.Run(string(scope), func(t *testing.T) {
				t.Parallel()
				db := parallelTestDB(t)
				r := newKeyRelease(t, db, scope)
				runReleaseOnSucceeded(t, db, r.trigger(t, db, keep))
				var keys int
				require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE id = $1", r.keyRef).Scan(&keys))
				assert.Equal(t, left, keys)
			})
		}
	}
}

func TestReplanWhileChecking(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	resp, err := r.svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: r.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	outcome, err := driveChecking(t.Context(), db, op, ReleaseKind(r.svc), CheckSet{}, nil, nil, nil, &fakeScanRequester{}, nil, nil)
	require.NoError(t, err)
	assert.NotEqual(t, StartedRunning, outcome)
	stored, _, err := getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	assert.Equal(t, pbmTestHosts, releaseParamsOf(stored).Keys.hosts(), "the check starts from the members that hold the key")
	assert.Equal(t, models.OmOperationChecking, stored.Status)
}

func TestRecheckReadsWhetherThePlanIsStale(t *testing.T) {
	t.Parallel()
	for _, want := range []bool{true, false} {
		kind := OperationKind{PlanStale: func(context.Context, *reform.TX, *models.OmOperation) (bool, error) { return want, nil }}
		stale, err := recheckReadiness(t.Context(), fakeCheckProvider{}, &models.OmOperation{Kind: releaseKind}, kind)(nil)
		require.NoError(t, err)
		assert.Equal(t, want, stale)
	}
}

// isStorageKeyStep reports whether a request is for a storage key step.
func isStorageKeyStep(req extensionsPbmHostStepRequest) bool {
	return req.StepKind == pbmHostStepStorageKey
}

// otherCluster adds a cluster whose first member runs on the node, with a storage key PMM put there.
func (r keyRelease) otherCluster(t *testing.T, db *reform.DB, nodeID string, clusterStatus models.OmClusterStatus, keyRef string) {
	t.Helper()
	other := pbmCluster{managedCluster: newManagedCluster(t, db, models.OmClusterImported), nodeIDs: []string{nodeID}}
	_, err := db.Exec("UPDATE om_cluster_members SET node_id = $1 WHERE id = $2", nodeID, other.memberIDs[0])
	require.NoError(t, err)
	op := insertPbmOp(t, db, other, pbmConfigureKind, models.OmOperationSucceeded)
	putStorageKey(t, db, op, pbmMember{MemberID: other.memberIDs[0], Host: "former-name", NodeID: nodeID}, keyRef)
	_, err = db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", clusterStatus, other.clusterID)
	require.NoError(t, err)
}

// moveAway has the cluster's second member run on another node than the one its key was put on.
func (r keyRelease) moveAway(t *testing.T, db *reform.DB) {
	t.Helper()
	service := addMongoDBMember(t, db, "moved", "10.0.1.9", "c1", "rs0")
	_, err := db.Exec("UPDATE om_cluster_members SET node_id = $1, service_id = $2, host = 'node-c' WHERE id = $3",
		service.NodeID, service.ServiceID, r.memberIDs[1])
	require.NoError(t, err)
}

func TestReleaseFindsEveryRecordedHost(t *testing.T) {
	t.Parallel()
	storageKey := func(t *testing.T, r keyRelease) *omv1.ReleaseStorageKey {
		t.Helper()
		plan, err := r.svc.GetReleasePlan(t.Context(), &omv1.GetReleasePlanRequest{ClusterId: r.clusterID})
		require.NoError(t, err)
		return plan.StorageKey
	}

	t.Run("a key an earlier release left on a member's host", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		r.removed(t, db, 1)
		r.otherCluster(t, db, r.nodeIDs[1], models.OmClusterMonitored, otherKeyRef)
		key := storageKey(t, r)
		assert.Equal(t, []string{"node-b"}, key.GetHosts())
		assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_UNSPECIFIED, key.GetScope())
		assert.False(t, key.GetOnEveryMember())
		assert.Equal(t, []string{"pbm_storage_key/node-b", "storage_key_check", "drop_automation_user"}, r.releaseStepNames(r.trigger(t, db, false)))
	})

	t.Run("the key of another managed cluster on the host is not this one's", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		r.removed(t, db, 1)
		r.otherCluster(t, db, r.nodeIDs[1], models.OmClusterManaged, otherKeyRef)
		r.reader.facts[r.memberIDs[1]] = map[string]any{factPbmHostStorageKeyItems: []any{"credential"}, factPbmHostStorageKeyRef: otherKeyRef}
		r.reader.at[r.memberIDs[1]] = time.Now().Add(time.Minute)
		assert.Nil(t, storageKey(t, r))
	})

	t.Run("a member that became an arbiter", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		_, err := db.Exec("UPDATE om_cluster_members SET is_arbiter = true WHERE id = $1", r.memberIDs[1])
		require.NoError(t, err)
		key := storageKey(t, r)
		assert.Equal(t, pbmTestHosts, key.GetHosts())
		assert.True(t, key.GetOnEveryMember(), "an arbiter has no backup agent")
		names := r.releaseStepNames(r.trigger(t, db, false))
		assert.Contains(t, names, "pbm_storage_key/node-b")
	})

	t.Run("a host no member runs on stops a removal and is named", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.moveAway(t, db)
		op := r.trigger(t, db, false)
		assert.Equal(t, pbmTestHosts, releaseParamsOf(op).Keys.hosts())
		outcome, err := driveChecking(t.Context(), db, op, ReleaseKind(r.svc), releaseCheckSet(op), nil, nil, nil, &fakeScanRequester{}, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, CheckFailed, outcome)
		op, _, err = getOperation(db.Querier, op.ID)
		require.NoError(t, err)
		cause := releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
		require.NotNil(t, cause.detail)
		assert.Equal(t, "Cannot remove the storage key from a host: no member of the cluster runs there any more. Abandon this release and "+
			"start again with the key kept.", *cause.detail)

		r.removed(t, db, 0)
		_, executor, _ := r.keyReleaseRun(t, db, op)
		result, encoded, err := executor.Run(t.Context(), StepPlan{Step: releaseKeyCheckStep}, uuid.New().String())
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, []string{"node-b"}, decodeStepRef(t, encoded).Nodes)

		insertStepResult(t, db, op, releaseKeyCheckStep, models.OmStepFailed, decodeStepRef(t, encoded))
		_, err = db.Exec("UPDATE om_operations SET status = 'failed', started_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{"node-b"}, report.FailedHosts)
		op, _, err = getOperation(db.Querier, op.ID)
		require.NoError(t, err)
		cause = releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
		require.NotNil(t, cause.detail)
		assert.Equal(t, "The storage key may still be on a host. Abandon this release, then start it again.", *cause.detail)
	})

	t.Run("a host no member runs on is reported when the key stays", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.removed(t, db, 0)
		r.moveAway(t, db)
		op := r.trigger(t, db, true)
		assert.Equal(t, []string{"drop_automation_user"}, r.releaseStepNames(op))
		assert.Empty(t, releaseCheckSet(op).Rules)
		_, err := db.Exec("UPDATE om_operations SET status = 'succeeded', started_at = now(), finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
		report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{"node-b"}, report.StorageKey.Hosts)
		assert.Equal(t, []string{"node-b"}, report.UncleanedHosts)
	})

	t.Run("the plan fails when a scan cannot be read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		r.reader.errs[r.memberIDs[1]] = errConnectionReset
		_, err := r.svc.GetReleasePlan(t.Context(), &omv1.GetReleasePlanRequest{ClusterId: r.clusterID})
		assertStatus(t, err, codes.Internal, "failed to read the last scan of member node-b: "+errConnectionReset.Error())
	})

	t.Run("a member without the key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		assert.True(t, storageKey(t, r).GetOnEveryMember())
		r.removed(t, db, 0)
		assert.False(t, storageKey(t, r).GetOnEveryMember())
	})
}

func TestReleaseNamesWhoUsesTheKeys(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceProject)
	var projectID string
	require.NoError(t, db.QueryRow("SELECT project_id FROM om_secrets WHERE id = $1", r.keyRef).Scan(&projectID))
	use := func(placed ...placedStorageKey) *releaseKeys {
		keys := &releaseKeys{}
		require.NoError(t, keys.addUse(db.Querier, r.clusterID, placed))
		return keys
	}
	_, err := db.Exec("UPDATE om_projects SET name = 'shop' WHERE id = $1", projectID)
	require.NoError(t, err)
	gone := placedStorageKey{KeyRef: otherKeyRef, Scope: models.OmSettingSourceProject, ProjectID: uuid.NewString(), ProjectName: "billing"}
	ofCluster := placedStorageKey{KeyRef: uuid.NewString(), Scope: models.OmSettingSourceCluster}
	unknown := placedStorageKey{KeyRef: uuid.NewString()}
	global := placedStorageKey{KeyRef: uuid.NewString(), Scope: models.OmSettingSourceGlobal}

	assert.Equal(t, &releaseKeys{Scope: models.OmSettingSourceProject, ProjectNames: []string{"billing", "shop"}},
		use(ofCluster, placedStorageKey{KeyRef: r.keyRef}, gone))
	assert.Equal(t, &releaseKeys{Scope: "", ProjectNames: []string{"billing"}}, use(gone, unknown))
	assert.Equal(t, &releaseKeys{Scope: models.OmSettingSourceGlobal}, use(unknown, global))
	assert.Equal(t, &releaseKeys{Scope: models.OmSettingSourceCluster}, use(ofCluster))
}

func TestReleaseStorageKeyStepOutcomes(t *testing.T) {
	t.Parallel()
	// dispatch runs the first member's key step from the stored reference, with the answer to its request.
	dispatch := func(t *testing.T, keep bool, stored pbmStepRef, answer error) (StepResultKind, pbmStepRef) {
		t.Helper()
		db := parallelTestDB(t)
		r := newKeyRelease(t, db, models.OmSettingSourceCluster)
		_, err := db.Exec("UPDATE om_owned_items SET spec = jsonb_set(spec, '{key,storage_id}', '\"s3-1\"') WHERE purpose = $1", storageKeyItemPurpose)
		require.NoError(t, err)
		run, executor, _ := r.keyReleaseRun(t, db, r.trigger(t, db, keep))
		run.backup.On("dispatchHostStep", mock.Anything, mock.MatchedBy(isStorageKeyStep)).Return(nil, answer).Once()
		plan := run.runPlan(0, pbmStorageKeyStep)
		result, encoded, err := executor.Run(t.Context(), plan, run.step(t, db, plan, stored))
		if err != nil {
			require.ErrorIs(t, err, answer)
			return "", stored
		}
		return result, decodeStepRef(t, encoded)
	}
	unavailable := status.Error(codes.Unavailable, "PMM Extensions is unreachable")

	t.Run("a clean-up that cannot be sent is tried again", func(t *testing.T) {
		t.Parallel()
		result, ref := dispatch(t, true, pbmStepRef{}, unavailable)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 1, ref.FailedReads)
		require.NotNil(t, ref.FailingSince)
	})

	t.Run("a clean-up that cannot be sent for long is given up", func(t *testing.T) {
		t.Parallel()
		since := time.Now().Add(-releaseTidyPatience - time.Minute)
		result, ref := dispatch(t, true, pbmStepRef{FailedReads: backupMaxFailedReads - 1, FailingSince: &since}, unavailable)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, pbmReasonNoOutcome, ref.Reason, "the report names the host as not cleaned up")
	})

	t.Run("a removal that cannot be sent is tried again until the deadline", func(t *testing.T) {
		t.Parallel()
		since := time.Now().Add(-releaseTidyPatience - time.Minute)
		result, _ := dispatch(t, false, pbmStepRef{FailedReads: backupMaxFailedReads, FailingSince: &since}, unavailable)
		assert.Empty(t, result)
	})

	for keep, want := range map[bool]StepResultKind{true: StepResultOk, false: StepResultFailed} {
		t.Run(fmt.Sprintf("PMM Extensions that does not know the step ends it at once, keep %t", keep), func(t *testing.T) {
			t.Parallel()
			result, ref := dispatch(t, keep, pbmStepRef{}, status.Error(codes.InvalidArgument, "step_kind: unexpected value"))
			assert.Equal(t, want, result)
			assert.Equal(t, pbmReasonExtensionsTooOld, ref.Reason)
		})
	}
}

func TestReleaseStorageKeyFailureTexts(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	op := r.trigger(t, db, false)
	run, _, _ := r.keyReleaseRun(t, db, op)
	key := run.step(t, db, run.runPlan(1, pbmStorageKeyStep), nil)
	op.Status, op.ErrorCode = models.OmOperationFailed, new("step_failed")
	for reason, want := range map[string]string{
		pbmReasonSuperseded: "a later change of the storage key already ran there, or the clock of the PMM Extensions server or of the host is wrong; " +
			"check both clocks. Abandon this release, then start it again.",
		pbmReasonStepRunning: "another step still works on the storage key there. Resume, or abandon this release and start again with the key kept.",
		pbmReasonPbmBusy: "PBM is running another operation on the cluster. Resume, or abandon this release and start again with the key " +
			"kept.",
		pbmReasonNoCredentials: "systemd could not load the storage key as a unit credential there. Resume, or abandon this release and " +
			"start again with the key kept.",
	} {
		_, err := db.Exec("UPDATE om_operation_steps SET result = $1, status = 'failed' WHERE idempotency_key = $2", encodeJSON(pbmStepRef{Reason: reason}), key)
		require.NoError(t, err)
		cause := releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
		require.NotNil(t, cause.detail)
		assert.Equal(t, "The storage key may still be on a host: "+want, *cause.detail)
		assert.Nil(t, cause.host)
		assert.Equal(t, reason, cause.reason)
	}
}

func TestReleaseRemovedTheKeyFromAnAgentThatDoesNotStart(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	op := r.trigger(t, db, false)
	run, executor, _ := r.keyReleaseRun(t, db, op)
	step := func(member int, answer string) pbmStepRef {
		submission := "sub-" + pbmTestHosts[member]
		run.backup.On("observeHostStep", mock.Anything, submission).Return(keyResult(t, hostStepObserveFailed, pbmReasonAgentNotNew, answer), nil).Once()
		plan := run.runPlan(member, pbmStorageKeyStep)
		key := run.step(t, db, plan, pbmStepRef{SubmissionID: submission})
		result, encoded, err := executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		require.Equal(t, StepResultFailed, result)
		_, err = db.Exec("UPDATE om_operation_steps SET result = $1, status = 'failed' WHERE idempotency_key = $2", encoded, key)
		require.NoError(t, err)
		return decodeStepRef(t, encoded)
	}
	assert.False(t, step(0, `{"kind":"pbm_storage_key","key_ref":"`+r.keyRef+`","previous":"none"}`).KeyGone)
	assert.NotEmpty(t, memberKeyItems(t, db, r.memberIDs[0]))
	assert.False(t, step(1, `{"kind":"pbm_storage_key","key_ref":null,"previous":"none"}`).KeyGone, "an id that cannot be read")
	assert.NotEmpty(t, memberKeyItems(t, db, r.memberIDs[1]))
	_, err := db.Exec("DELETE FROM om_operation_steps WHERE target_id = $1", r.memberIDs[1])
	require.NoError(t, err)
	assert.True(t, step(1, `{"kind":"pbm_storage_key","key_ref":null,"previous":"none","no_key_files":true}`).KeyGone)
	assert.Empty(t, memberKeyItems(t, db, r.memberIDs[1]))

	report, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: op.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{"node-b"}, report.RemovedHosts)
	assert.Equal(t, []string{"node-a"}, report.FailedHosts)
	_, err = db.Exec("DELETE FROM om_operation_steps WHERE target_id = $1", r.memberIDs[0])
	require.NoError(t, err)
	op.Status, op.ErrorCode = models.OmOperationFailed, new("step_failed")
	cause := releaseFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
	require.NotNil(t, cause.detail)
	assert.Equal(t, "The storage key was removed from a host, but pbm-agent does not run there. Start it, then resume.", *cause.detail)
}

func TestStorageKeyRemovalIsRecordedWithoutAnEarlierRecord(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	_, err := db.Exec("DELETE FROM om_owned_items WHERE purpose = $1", storageKeyItemPurpose)
	require.NoError(t, err)
	for i, memberID := range r.memberIDs {
		r.reader.facts[memberID] = map[string]any{factPbmHostStorageKeyItems: []any{"credential"}, factPbmHostStorageKeyRef: r.keyRef}
		r.reader.at[memberID] = time.Now().Add(-time.Duration(i+1) * time.Minute)
	}
	op := r.trigger(t, db, false)
	require.Equal(t, pbmTestHosts, releaseParamsOf(op).Keys.hosts())
	run, executor, _ := r.keyReleaseRun(t, db, op)
	run.backup.On("observeHostStep", mock.Anything, "sub-1").
		Return(keyResult(t, hostStepObserveOk, "", `{"kind":"pbm_storage_key","result":"removed","previous":"none"}`), nil).Once()
	plan := run.runPlan(0, pbmStorageKeyStep)
	result, _, err := executor.Run(t.Context(), plan, run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"}))
	require.NoError(t, err)
	require.Equal(t, StepResultOk, result)
	scans, err := r.svc.scanStorageKeys(t.Context(), db.Querier, r.clusterID)
	require.NoError(t, err)
	keys, err := heldStorageKeys(db.Querier, r.clusterID, map[string]keyScan{r.memberIDs[0]: {ref: r.keyRef, collectedAt: time.Now().Add(-time.Minute)}, r.memberIDs[1]: scans[r.memberIDs[1]]})
	require.NoError(t, err)
	assert.Equal(t, []string{"node-b"}, keys.hosts(), "the scan from before the removal does not count")
}

func TestGetReleaseReportOfNoRelease(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	for _, id := range []string{"no-uuid", uuid.NewString(), r.placer.ID} {
		_, err := r.svc.GetReleaseReport(t.Context(), &omv1.GetReleaseReportRequest{OperationId: id})
		assert.Equal(t, codes.NotFound, status.Code(err))
		assert.NotContains(t, status.Convert(err).Message(), "SQLSTATE")
	}
}

func TestReleaseResumesWhereItStopped(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	op := r.trigger(t, db, false)
	run, executor, drop := r.keyReleaseRun(t, db, op)
	drop.run = &extensionsDbopsRun{ID: "drop-1", Status: dbopsRunDone, ResultKind: new(dbopsResultOK)}
	require.NoError(t, acquireLocks(db.Querier, op.ID, []LockResource{{Kind: "cluster", ID: r.clusterID, Mode: models.OmLockExclusive}}))
	epoch := acquireLease(t, db.Querier, "driver")
	kind := ReleaseKind(r.svc)
	holders := releaseParamsOf(op).Keys.Holders
	first, second := holders[0].NodeID, holders[1].NodeID
	answers := map[string][]*extensionsPbmHostStepObservation{
		first: {keyResult(t, hostStepObserveOk, "", `{"kind":"pbm_storage_key","result":"removed","previous":"none"}`)},
		second: {
			{Status: hostStepObserveGone},
			keyResult(t, hostStepObserveOk, "", `{"kind":"pbm_storage_key","result":"removed","previous":"none"}`),
		},
	}
	var sent []string
	run.backup.On("dispatchHostStep", mock.Anything, mock.MatchedBy(isStorageKeyStep)).Return(
		func(_ context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
			sent = append(sent, req.NodeID)
			submission := fmt.Sprintf("sub-%d", len(sent))
			run.backup.On("observeHostStep", mock.Anything, submission).Return(answers[req.NodeID][0], nil).Once()
			answers[req.NodeID] = answers[req.NodeID][1:]
			return accepted(submission), nil
		}).Times(3)
	drive := func(want RunOutcome) {
		t.Helper()
		for range 20 {
			outcome, err := driveRunning(t.Context(), db, op.ID, kind, executor, epoch)
			require.NoError(t, err)
			if outcome == want {
				return
			}
		}
		t.Fatalf("the release never came to %s", want)
	}
	drive(RunStepFailed)
	require.Equal(t, []string{first, second}, sent)
	failed, _, err := getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	resumed, err := resumeOperation(t.Context(), db, failed, failed.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	_, err = db.Exec("UPDATE om_operations SET status = 'running' WHERE id = $1", op.ID)
	require.NoError(t, err)
	drive(RunOperationSucceeded)
	assert.Equal(t, []string{first, second, second}, sent, "the host that is done is not asked again")
	assert.Len(t, drop.triggered, 1)
	_, steps, err := getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	slices.SortStableFunc(steps, func(a, b *models.OmOperationStep) int { return a.FinishedAt.Compare(*b.FinishedAt) })
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.Step)
	}
	assert.Equal(t, []string{pbmStorageKeyStep, pbmStorageKeyStep, pbmStorageKeyStep, releaseKeyCheckStep, releaseDropUserStep}, names)
}

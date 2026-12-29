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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// putStorageKey records a typed key as a storage key step proved it on a member.
func putStorageKey(t *testing.T, db *reform.DB, op *models.OmOperation, member pbmMember, keyRef string) {
	t.Helper()
	params := pbmParams{ClusterID: *op.ClusterID, Keys: &pbmKeyPlan{Action: storageKeyPut, KeyRef: keyRef}}
	if sealed := pbmParamsOf(op).Keys; sealed != nil {
		params.Keys.StorageID = sealed.StorageID
	}
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := planStorageKeyItems(tx, op, params, member)
		require.NoError(t, err)
		return settleStorageKeyItems(tx, op, params, member, &storageKeyResult{Result: storageKeyStored, KeyRef: keyRef, Previous: previousKeyNone}, "", true)
	}))
}

// memberKeyItems describes a member's live storage key items by natural key: the state, the keys that may be there and the proven one.
func memberKeyItems(t *testing.T, db *reform.DB, memberID string) map[string]string {
	t.Helper()
	rows, err := db.SelectAllFrom(models.OmOwnedItemTable,
		"WHERE member_id = $1 AND purpose = $2 AND state <> $3", memberID, storageKeyItemPurpose, models.OmOwnedRemoved)
	require.NoError(t, err)
	items := map[string]string{}
	for _, row := range rows {
		item := row.(*models.OmOwnedItem)
		var spec storageKeyItemSpec
		require.NoError(t, json.Unmarshal(item.Spec, &spec))
		text, separator := string(item.State), " "
		if spec.Key != nil {
			text, separator = text+" "+spec.Key.KeyRef, " or "
		}
		for _, key := range spec.Pending {
			text, separator = text+separator+key.KeyRef, " or "
		}
		switch {
		case spec.ProvenRef == "":
		case spec.Key != nil && spec.ProvenRef == spec.Key.KeyRef && len(spec.Pending) == 0:
			text += " proven"
		default:
			text += " proven " + spec.ProvenRef
		}
		items[item.NaturalKey] = text
	}
	return items
}

// inUse is the description of the three items of the key in place.
func inUse(text string) map[string]string {
	return map[string]string{"credential": text, "variables": text, "drop_in": text}
}

func TestStorageKeyItems(t *testing.T) {
	t.Parallel()
	const oldRef, newRef, thirdRef = otherKeyRef, "55555555-5555-4555-8555-555555555555", "66666666-6666-4666-8666-666666666666"
	type step struct {
		action, keyRef string
		storageID      string
		check          bool
		// result is what the step says; nothing when it was lost.
		result *storageKeyResult
		reason string
		done   bool
		// expected is the key the step is told the member has.
		expected string
	}
	first := step{action: storageKeyPut, keyRef: oldRef, result: &storageKeyResult{Result: storageKeyStored, KeyRef: oldRef, Previous: "none"}, done: true}
	withPrevious := func(text, previous string) map[string]string {
		items := inUse(text)
		items["previous"] = previous
		return items
	}
	replace := func(result *storageKeyResult, reason string) step {
		return step{action: storageKeyPut, keyRef: newRef, check: true, result: result, reason: reason, expected: oldRef}
	}
	remove := func(result *storageKeyResult, reason string, done bool) step {
		return step{action: storageKeyRemove, check: true, result: result, reason: reason, done: done, expected: oldRef}
	}
	for name, tc := range map[string]struct {
		steps []step
		want  map[string]string
	}{
		"a first key": {[]step{first}, inUse("present " + oldRef + " proven")},
		"a first step that was lost": {
			[]step{{action: storageKeyPut, keyRef: oldRef}}, inUse("planned " + oldRef),
		},
		"a first key the storage refused stays, unproven": {
			[]step{{action: storageKeyPut, keyRef: oldRef, result: &storageKeyResult{KeyRef: oldRef, Previous: "none"}, reason: pbmReasonKeyOverridden}},
			inUse("present " + oldRef),
		},
		"a replaced key": {
			[]step{first, {
				action: storageKeyPut, keyRef: newRef, check: true, expected: oldRef, done: true,
				result: &storageKeyResult{Result: storageKeyStored, KeyRef: newRef, Previous: "none"},
			}},
			inUse("present " + newRef + " proven"),
		},
		"a key for another storage keeps no replaced one": {
			[]step{first, {action: storageKeyPut, keyRef: newRef, storageID: "other"}},
			inUse("planned " + oldRef + " or " + newRef + " proven " + oldRef),
		},
		"nor puts one back when the change is checked": {
			[]step{first, {action: storageKeyPut, keyRef: newRef, storageID: "other", check: true}},
			inUse("planned " + oldRef + " or " + newRef + " proven " + oldRef),
		},
		"the same key, now for another storage": {
			[]step{
				first,
				{action: storageKeyPut, keyRef: oldRef, storageID: "other"},
				{
					action: storageKeyPut, keyRef: oldRef, storageID: "other", done: true,
					result: &storageKeyResult{Result: storageKeyStored, KeyRef: oldRef, Previous: "none"},
				},
				{action: storageKeyPut, keyRef: newRef, storageID: "other", check: true, expected: oldRef},
			},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"every replaced key that a copy may hold": {
			[]step{
				first, replace(&storageKeyResult{KeyRef: newRef, Previous: "none"}, pbmReasonKeyLeftover),
				{
					action: storageKeyPut, keyRef: thirdRef, check: true, expected: newRef,
					result: &storageKeyResult{KeyRef: thirdRef, Previous: "none"}, reason: pbmReasonKeyLeftover,
				},
			},
			withPrevious("present "+thirdRef+" proven", "planned "+oldRef+" or "+newRef),
		},
		"every replaced key while the third is under way": {
			[]step{
				first, replace(&storageKeyResult{KeyRef: newRef, Previous: "none"}, pbmReasonKeyLeftover),
				{action: storageKeyPut, keyRef: thirdRef, check: true, expected: newRef},
			},
			withPrevious("planned "+newRef+" or "+thirdRef+" proven "+newRef, "planned "+oldRef+" or "+newRef),
		},
		"a key for another storage beside a copy that stays": {
			[]step{first, {
				action: storageKeyPut, keyRef: newRef, storageID: "other",
				result: &storageKeyResult{KeyRef: newRef, Previous: "none"}, reason: pbmReasonKeyLeftover,
			}},
			withPrevious("present "+newRef+" proven", "planned "+oldRef),
		},
		"no replaced key once one is stored": {
			[]step{first, replace(&storageKeyResult{KeyRef: newRef, Previous: "none"}, pbmReasonKeyLeftover), {
				action: storageKeyPut, keyRef: newRef, check: true, expected: newRef, done: true,
				result: &storageKeyResult{Result: storageKeyUnchanged, KeyRef: newRef, Previous: "none"},
			}},
			inUse("present " + newRef + " proven"),
		},
		"every key after a result PMM cannot read": {
			[]step{first, replace(&storageKeyResult{KeyRef: oldRef, Previous: previousKeyRestored}, pbmReasonInvalidResult)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"every key after a step without an outcome": {
			[]step{first, replace(&storageKeyResult{KeyRef: oldRef, Previous: previousKeyRestored}, pbmReasonNoOutcome)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"every key after an end that is not known": {
			[]step{first, replace(&storageKeyResult{KeyRef: newRef, Previous: "swapped"}, pbmReasonKeyRefused)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"every key after a result with a key nobody sent": {
			[]step{first, replace(&storageKeyResult{KeyRef: thirdRef, Previous: previousKeyRestored}, pbmReasonKeyRefused)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"a refused key with the replaced one back": {
			[]step{first, replace(&storageKeyResult{KeyRef: oldRef, Previous: previousKeyRestored}, pbmReasonKeyRefused)},
			inUse("present " + oldRef + " proven"),
		},
		"a replaced key back that the storage refuses too": {
			[]step{first, replace(&storageKeyResult{KeyRef: oldRef, Previous: previousKeyRestoredRefused}, pbmReasonKeyRefused)},
			inUse("present " + oldRef + " proven"),
		},
		"a replaced key that did not get back": {
			[]step{first, replace(&storageKeyResult{KeyRef: newRef, Previous: previousKeyNotRestored}, pbmReasonPutBackFailed)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"a proven key beside a copy that stays": {
			[]step{first, replace(&storageKeyResult{KeyRef: newRef, Previous: "none"}, pbmReasonKeyLeftover)},
			withPrevious("present "+newRef+" proven", "planned "+oldRef),
		},
		"a new key in place that nothing proved": {
			[]step{first, replace(&storageKeyResult{KeyRef: newRef, Previous: "none"}, pbmReasonStorageUnreachable)},
			withPrevious("present "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"every key of steps that were lost": {
			[]step{first, replace(nil, "step_lost"), {action: storageKeyPut, keyRef: thirdRef, check: true, expected: oldRef}},
			withPrevious("planned "+oldRef+" or "+newRef+" or "+thirdRef+" proven "+oldRef, "planned "+oldRef),
		},
		"a step that names no key in place": {
			[]step{first, replace(&storageKeyResult{KeyRef: "not an id", Previous: "none"}, pbmReasonWriteFailed)},
			withPrevious("planned "+oldRef+" or "+newRef+" proven "+oldRef, "planned "+oldRef),
		},
		"a removed key": {
			[]step{first, remove(&storageKeyResult{Result: storageKeyRemoved, Previous: "none"}, "", true)}, map[string]string{},
		},
		"a removal that was lost": {
			[]step{first, remove(nil, "", false)}, withPrevious("planned "+oldRef+" proven", "planned "+oldRef),
		},
		"a removal the storage refused": {
			[]step{first, remove(&storageKeyResult{KeyRef: oldRef, Previous: previousKeyRestored}, pbmReasonKeyRefused, false)},
			inUse("present " + oldRef + " proven"),
		},
		"no key to remove": {
			[]step{{action: storageKeyRemove}}, map[string]string{},
		},
	} {
		t.Run("keep "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			fixture := newPbmCluster(t, db)
			op := insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationRunning)
			member := pbmMember{MemberID: fixture.memberIDs[0], Host: "node-a", NodeID: fixture.nodeIDs[0], HostStep: true}
			for _, step := range tc.steps {
				params := pbmParams{ClusterID: fixture.clusterID, Keys: &pbmKeyPlan{
					Action: step.action, KeyRef: step.keyRef, StorageID: step.storageID, Check: step.check,
				}}
				require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
					expected, err := planStorageKeyItems(tx, op, params, member)
					require.NoError(t, err)
					assert.Equal(t, step.expected, expected)
					return settleStorageKeyItems(tx, op, params, member, step.result, step.reason, step.done)
				}))
			}
			assert.Equal(t, tc.want, memberKeyItems(t, db, member.MemberID))
		})
	}

	t.Run("name the key by id, scope and storage only", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, false)
		plan := run.runPlan(1, pbmStorageKeyStep)
		run.backup.On("dispatchHostStep", mock.Anything, mock.Anything).Return(accepted("sub-1"), nil).Once()
		_, _, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, nil))
		require.NoError(t, err)

		keys := pbmParamsOf(run.op).Keys
		var spec []byte
		var kind, onRelease string
		var secretID *string
		require.NoError(t, db.QueryRow("SELECT spec, kind, on_release, secret_id FROM om_owned_items WHERE purpose = $1 AND natural_key = 'drop_in'",
			storageKeyItemPurpose).Scan(&spec, &kind, &onRelease, &secretID))
		assert.JSONEq(t, `{"host":"node-b","node_id":"`+run.nodeIDs[1]+`","pending":[{"key_ref":"`+keys.KeyRef+
			`","scope":"cluster","storage_id":"`+keys.StorageID+`"}]}`, string(spec))
		assert.Equal(t, []string{"unit_dropin", "ask"}, []string{kind, onRelease})
		assert.Nil(t, secretID, "the item outlives the key in PMM")
	})

	t.Run("stay open for a host the member is no longer on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		op := insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationRunning)
		before := pbmMember{MemberID: fixture.memberIDs[0], Host: "node-a", NodeID: fixture.nodeIDs[0], HostStep: true}
		after := before
		after.NodeID = fixture.nodeIDs[1]
		putStorageKey(t, db, op, before, oldRef)
		putStorageKey(t, db, op, after, newRef)
		hosts := func() map[string]int {
			rows, err := db.Query("SELECT spec->>'node_id' || ' ' || (spec#>>'{key,key_ref}'), count(*) FROM om_owned_items "+
				"WHERE member_id = $1 AND purpose = $2 AND state <> 'removed' GROUP BY 1", before.MemberID, storageKeyItemPurpose)
			require.NoError(t, err)
			defer rows.Close()
			found := map[string]int{}
			for rows.Next() {
				var host string
				var items int
				require.NoError(t, rows.Scan(&host, &items))
				found[host] = items
			}
			require.NoError(t, rows.Err())
			return found
		}
		assert.Equal(t, map[string]int{before.NodeID + " " + oldRef: 3, after.NodeID + " " + newRef: 3}, hosts())

		putStorageKey(t, db, op, after, thirdRef)
		putStorageKey(t, db, op, before, oldRef)
		assert.Equal(t, map[string]int{before.NodeID + " " + oldRef: 3, after.NodeID + " " + thirdRef: 3}, hosts(), "back on the first host")
	})

	t.Run("close for a host whichever cluster recorded them", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		before, after := newPbmCluster(t, db), newManagedCluster(t, db, models.OmClusterImported)
		host := pbmMember{MemberID: before.memberIDs[0], Host: "node-a", NodeID: before.nodeIDs[0]}
		other := pbmMember{MemberID: before.memberIDs[1], Host: "node-b", NodeID: before.nodeIDs[1]}
		beforeOp := insertPbmOp(t, db, before, pbmConfigureKind, models.OmOperationSucceeded)
		putStorageKey(t, db, beforeOp, host, oldRef)
		putStorageKey(t, db, beforeOp, other, oldRef)
		again := host
		again.MemberID = after.memberIDs[0]
		op := insertPbmOp(t, db, pbmCluster{managedCluster: after}, pbmConfigureKind, models.OmOperationRunning)

		putStorageKey(t, db, op, again, newRef)
		assert.Empty(t, memberKeyItems(t, db, host.MemberID))
		assert.Equal(t, inUse("present "+oldRef+" proven"), memberKeyItems(t, db, other.MemberID))
		assert.Equal(t, inUse("present "+newRef+" proven"), memberKeyItems(t, db, again.MemberID))
		var unnamed int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_owned_items WHERE member_id = $1 AND purpose = $2 AND removed_by_operation IS NULL",
			host.MemberID, storageKeyItemPurpose).Scan(&unnamed))
		assert.Equal(t, 3, unnamed, "an operation is named only on its own cluster's items")
	})
}

// TestStorageKeyItemsStayOpen checks each end of a cluster that runs no storage key step on its hosts.
func TestStorageKeyItemsStayOpen(t *testing.T) {
	t.Parallel()
	started := time.Now()
	uninstall := func(hook OperationHook) func(t *testing.T, db *reform.DB, fixture pbmCluster) {
		return func(t *testing.T, db *reform.DB, fixture pbmCluster) {
			t.Helper()
			op := insertPbmOp(t, db, fixture, uninstallKind, models.OmOperationRunning)
			op.StartedAt = &started
			runHook(t, db, hook, op)
		}
	}
	release := func(t *testing.T, db *reform.DB, fixture pbmCluster) {
		t.Helper()
		op := insertReleaseOp(t, db, models.OmClusterInstalled, fixture.clusterID)
		runReleaseOnSucceeded(t, db, op)
		_, err := db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)
	}
	for name, ends := range map[string][]func(t *testing.T, db *reform.DB, fixture pbmCluster){
		"an uninstall":           {uninstall(uninstallOnSucceeded)},
		"an abandoned uninstall": {uninstall(uninstallOnTerminal)},
		"a release":              {release},
		"an uninstall of a cluster released before": {release, uninstall(uninstallOnSucceeded)},
	} {
		t.Run("after "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			fixture := newPbmCluster(t, db)
			member := pbmMember{MemberID: fixture.memberIDs[0], Host: "node-a", NodeID: fixture.nodeIDs[0]}
			putStorageKey(t, db, insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationSucceeded), member, otherKeyRef)
			for _, end := range ends {
				end(t, db, fixture)
			}

			assert.Equal(t, inUse("present "+otherKeyRef+" proven"), memberKeyItems(t, db, member.MemberID))
			var others int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM om_owned_items WHERE cluster_id = $1 AND purpose <> $2 AND state <> 'removed'",
				fixture.clusterID, storageKeyItemPurpose).Scan(&others))
			assert.Zero(t, others)
		})
	}
}

func TestUninstallsWithAStorageKeyOnAHost(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	member := pbmMember{MemberID: fixture.memberIDs[1], Host: "node-b", NodeID: fixture.nodeIDs[1]}
	putStorageKey(t, db, insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationSucceeded), member, otherKeyRef)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		assertStatus(t, refuseInstalledPbm(tx, fixture.clusterID), codes.FailedPrecondition, "a storage key PMM placed may still be on node-b; "+
			"uninstall PBM first, or replace the key at the storage provider and confirm that in the backup settings")
		installed, err := pbmOwnedByOperations(tx.Querier, fixture.clusterID)
		require.NoError(t, err)
		assert.False(t, installed, "a key is no installed agent")
		return nil
	}))
	summary, _, err := buildPbmSummary(t.Context(), &fakeFactReader{}, db.Querier, fixture.clusterID, time.Now())
	require.NoError(t, err)
	assert.False(t, summary.GetInstalledByOperations())

	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	resp, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	var stepped []string
	for _, member := range pbmParamsOf(op).Members {
		if member.HostStep {
			stepped = append(stepped, member.MemberID)
		}
	}
	assert.Equal(t, []string{fixture.memberIDs[1]}, stepped)
}

func TestPbmUninstallStepClosesStorageKeyItems(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmUninstallKind)
	for _, member := range pbmParamsOf(run.op).Members {
		putStorageKey(t, db, run.op, member, otherKeyRef)
	}
	replaced := uuid.NewString()
	putStorageKey(t, db, run.op, pbmParamsOf(run.op).Members[0], replaced)
	for _, ref := range []string{otherKeyRef, replaced} {
		require.NoError(t, db.Insert(&models.OmStorageKeyID{KeyRef: ref, AccessKeyID: "kept"}))
		_, err := db.Exec("INSERT INTO om_storage_key_answers (key_ref, answered_by, answered_at, secret_changed) VALUES ($1, 'admin', now(), false)", ref)
		require.NoError(t, err)
	}
	plan := run.runPlan(0, pbmUninstallStep)
	run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(&extensionsPbmHostStepObservation{Status: hostStepObserveOk}, nil).Once()
	result, _, err := run.executor.Run(t.Context(), plan, run.step(t, db, plan, pbmStepRef{SubmissionID: "sub-1"}))
	require.NoError(t, err)
	assert.Equal(t, StepResultOk, result)
	assert.Empty(t, memberKeyItems(t, db, run.memberIDs[0]))
	assert.Equal(t, inUse("present "+otherKeyRef+" proven"), memberKeyItems(t, db, run.memberIDs[1]))
	assert.Equal(t, []string{otherKeyRef}, keptKeyIDs(t, db), "the second member may still have that key")
}

func TestStorageKeyItemsFailOnDatabaseErrors(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	op := insertPbmOp(t, db, fixture, pbmConfigureKind, models.OmOperationRunning)
	member := pbmMember{MemberID: fixture.memberIDs[0], Host: "node-a", NodeID: fixture.nodeIDs[0]}
	params := pbmParams{ClusterID: fixture.clusterID, Keys: &pbmKeyPlan{Action: storageKeyPut, KeyRef: otherKeyRef}}
	fails := func(want string, fn func(tx *reform.TX) error) {
		t.Helper()
		require.EqualError(t, db.InTransactionContext(t.Context(), nil, fn), want)
	}
	fails("failed to read the storage key items of member no-uuid: pq: invalid input syntax for type uuid: \"no-uuid\" (22P02)", func(tx *reform.TX) error {
		_, err := planStorageKeyItems(tx, op, params, pbmMember{MemberID: "no-uuid"})
		return err
	})
	fails("failed to record the storage key item credential of member "+member.MemberID+": pq: invalid input syntax for type uuid: \"no-uuid\" (22P02)", func(tx *reform.TX) error {
		_, err := planStorageKeyItems(tx, &models.OmOperation{ID: "no-uuid"}, params, member)
		return err
	})
	putStorageKey(t, db, op, member, otherKeyRef)
	var itemID string
	require.NoError(t, db.QueryRow("UPDATE om_owned_items SET spec = '[]' WHERE natural_key = 'credential' AND purpose = $1 RETURNING id",
		storageKeyItemPurpose).Scan(&itemID))
	fails("failed to decode the storage key item "+itemID+": json: cannot unmarshal array into Go value of type om.storageKeyItemSpec", func(tx *reform.TX) error {
		return settleStorageKeyItems(tx, op, params, member, &storageKeyResult{KeyRef: otherKeyRef, Previous: previousKeyNone}, pbmReasonWriteFailed, false)
	})
	fails("failed to mark the storage key items of node "+member.NodeID+" removed: pq: invalid input syntax for type uuid: \"no-uuid\" (22P02)", func(tx *reform.TX) error {
		return closeStorageKeyItems(tx, &models.OmOperation{ID: "no-uuid"}, fixture.clusterID, member.NodeID, "")
	})
}

func TestStorageKeyStepFailsOnDatabaseErrors(t *testing.T) {
	t.Parallel()
	rename := func(table string) string { return "ALTER TABLE " + table + " RENAME TO " + table + "_away" }
	const brokenItems = "UPDATE om_owned_items SET spec = '[]' WHERE purpose = 'pbm_storage_key' AND natural_key = 'credential'"
	const undecoded = "failed to decode the storage key item [0-9a-f-]{36}: json: cannot unmarshal array into Go value of type om.storageKeyItemSpec"
	for name, tc := range map[string]struct {
		scope     models.OmSettingSource
		observed  bool
		statement string
		want      string
	}{
		"the scope of the key": {
			models.OmSettingSourceProject, false, rename("om_clusters"),
			`failed to read cluster project: pq: relation "om_clusters" does not exist at column \d+ \(42P01\)`,
		},
		"the settled commands": {
			models.OmSettingSourceCluster, false, rename("om_restore_commands"),
			`failed to read the settled restore commands: pq: relation "om_restore_commands" does not exist at column \d+ \(42P01\)`,
		},
		"the items before the step":    {models.OmSettingSourceCluster, false, brokenItems, undecoded},
		"the items of a finished step": {models.OmSettingSourceCluster, true, brokenItems, undecoded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newKeyRun(t, db, true)
			keys := *pbmParamsOf(run.op).Keys
			keys.Scope = tc.scope
			run.setKeyPlan(t, db, &keys)
			plan := run.runPlan(1, pbmStorageKeyStep)
			ref := pbmStepRef{}
			if tc.observed {
				ref = pbmStepRef{SubmissionID: "sub-1", MemberIndex: 1}
				run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(keyResult(t, hostStepObserveOk, "",
					`{"kind":"pbm_storage_key","result":"stored","key_ref":"`+keys.KeyRef+`","previous":"none"}`), nil).Once()
			}
			key := run.step(t, db, plan, ref)
			_, err := db.Exec(tc.statement)
			require.NoError(t, err)

			_, _, err = run.executor.Run(t.Context(), plan, key)
			require.Error(t, err)
			assert.Regexp(t, "^pbm.configure "+run.op.ID+": "+tc.want+"$", err.Error())
		})
	}
}

func TestStorageKeyStepOfAnotherAttempt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change string
		sent   bool
		live   bool
	}{
		"in flight":                  {change: "UPDATE om_operation_steps SET status = 'running' WHERE id = $1", sent: true, live: true},
		"finished":                   {change: "UPDATE om_operation_steps SET status = 'failed' WHERE id = $1", sent: true},
		"followed by a new leader":   {change: "UPDATE om_operation_steps SET epoch = epoch + 1 WHERE id = $1", sent: true},
		"to be sent by a new leader": {change: "UPDATE om_operation_steps SET epoch = epoch + 1 WHERE id = $1"},
		"followed by another attempt": {
			change: "INSERT INTO om_operation_steps (id, operation_id, target_kind, target_id, phase, step, attempt, idempotency_key, epoch, status) " +
				"SELECT gen_random_uuid(), operation_id, target_kind, target_id, phase, step, 2, 'second', epoch, 'dispatching' " +
				"FROM om_operation_steps WHERE id = $1",
			sent: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newKeyRun(t, db, true)
			params := pbmParamsOf(run.op)
			member, keyRef := params.Members[1], params.Keys.KeyRef
			require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				_, err := planStorageKeyItems(tx, run.op, params, member)
				return err
			}))
			before := memberKeyItems(t, db, member.MemberID)
			key := run.step(t, db, run.runPlan(1, pbmStorageKeyStep), nil)
			step, err := run.executor.dispatchStep(key)
			require.NoError(t, err)
			_, err = db.Exec(tc.change, step.ID)
			require.NoError(t, err)

			ref := pbmStepRef{MemberIndex: 1}
			if tc.sent {
				ref.SubmissionID = "sub-1"
				run.backup.On("observeHostStep", mock.Anything, "sub-1").Return(keyResult(t, hostStepObserveOk, "",
					`{"kind":"pbm_storage_key","result":"stored","key_ref":"`+keyRef+`","previous":"none"}`), nil).Once()
			}
			_, _, err = run.executor.runStorageKeyStep(t.Context(), step, params, member, ref)
			if tc.live {
				require.NoError(t, err)
				assert.Equal(t, inUse("present "+keyRef+" proven"), memberKeyItems(t, db, member.MemberID))
				return
			}
			require.EqualError(t, err, "pbm.configure "+run.op.ID+": step "+step.ID+" is no longer the one in flight")
			assert.Equal(t, before, memberKeyItems(t, db, member.MemberID))
		})
	}
}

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
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// hostKeyFacts are the facts of a scan that found a typed storage key's files, the key they name and the one pbm-agent runs with.
func hostKeyFacts(stored, running any, files ...any) map[string]any {
	return map[string]any{
		factPbmHostInstalled: true, factPbmHostUnitActive: "active", factPbmHostStorageKeyItems: append([]any{}, files...),
		factPbmHostStorageKeyRef: stored, factPbmHostStorageKeyRunning: running, factPbmHostStorageKeyFile: "absent",
	}
}

// keyInPlace are the facts of a scan that found the key in use and nothing else.
func keyInPlace(keyRef string) map[string]any {
	return hostKeyFacts(keyRef, keyRef, storageKeyItemCredential, storageKeyItemDropIn, storageKeyItemVariables)
}

// ageStorageKeyItems makes the records of the storage keys an age old.
func ageStorageKeyItems(t *testing.T, db *reform.DB, age time.Duration) {
	t.Helper()
	_, err := db.Exec("UPDATE om_owned_items SET updated_at = $1 WHERE purpose = $2", time.Now().Add(-age), storageKeyItemPurpose)
	require.NoError(t, err)
}

// sendKey records that a step was sent to put the operation's key on a member, with no outcome.
func sendKey(t *testing.T, db *reform.DB, op *models.OmOperation, member pbmMember) {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := planStorageKeyItems(tx, op, pbmParamsOf(op), member)
		return err
	}))
	insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepUnknown, pbmStepRef{})
}

// endOperation gives an operation its last status.
func endOperation(t *testing.T, db *reform.DB, op *models.OmOperation, opStatus models.OmOperationStatus) {
	t.Helper()
	_, err := db.Exec("UPDATE om_operations SET status = $1, started_at = now(), finished_at = now() WHERE id = $2", opStatus, op.ID)
	require.NoError(t, err)
}

// scan gives each member the facts of a scan made at a time.
func (f configureFixture) scan(reader *fakeFactReader, at time.Time, facts map[string]any) {
	for _, memberID := range f.memberIDs {
		reader.facts[memberID], reader.at[memberID] = facts, at
	}
}

// readConfigureState returns the configure state a summary shows.
func (f configureFixture) readConfigureState(t *testing.T) *omv1.PbmConfigureState {
	t.Helper()
	resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
	require.NoError(t, err)
	require.Len(t, resp.Summaries, 1)
	return resp.Summaries[0].Configure
}

// assertConfigureState asserts a configure state, its reason and its text.
func assertConfigureState(t *testing.T, got *omv1.PbmConfigureState, state, reason, detail string) {
	t.Helper()
	assert.Equal(t, []string{state, reason, detail}, []string{got.GetState(), got.GetReason(), got.GetDetail()})
}

func TestConfigureStateAfterAnUnfinishedKeyChange(t *testing.T) {
	t.Parallel()
	const text = "a change of the storage key did not finish on every member; apply the backup settings again, for which every member has " +
		"to be connected"
	for name, reaches := range map[string]func(t *testing.T, db *reform.DB, op *models.OmOperation, member pbmMember){
		"put on one member": func(t *testing.T, db *reform.DB, op *models.OmOperation, member pbmMember) {
			t.Helper()
			putStorageKey(t, db, op, member, pbmParamsOf(op).Keys.KeyRef)
		},
		"sent to one member": sendKey,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newConfigureFixture(t, db, defaultPBMVersion)
			reader := &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}, errs: map[string]error{}}
			f.svc.pbmFactReader = reader
			var projectID string
			require.NoError(t, db.QueryRow("SELECT project_id FROM om_clusters WHERE id = $1", f.clusterID).Scan(&projectID))
			applyBackupSettings(t, db, f.svc.settingsRegistry, models.ProjectSettingTarget(projectID), map[string]string{
				backupStorageKey: storageJSON(t, pmmStorageProto), backupCredentialsKey: keysJSON(canaryAccessKeyID, canarySecretAccessKey), backupEnabledKey: "true",
			})
			resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
			require.NoError(t, err)
			first, _, err := getOperation(db.Querier, resp.OperationId)
			require.NoError(t, err)
			f.applyConfigure(t, reader, first)
			assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")

			op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
			require.NoError(t, f.confirm(t, op))
			reaches(t, db, op, pbmParamsOf(op).Members[0])
			endOperation(t, db, op, models.OmOperationAbandoned)
			require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return models.ApplyOmSettingsChange(tx, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), []byte("{}"), "test",
					models.OmSettingsChange{Removals: []string{backupStorageKey, backupCredentialsKey}})
			}))

			got := f.readConfigureState(t)
			assertConfigureState(t, got, pbmConfigurePendingApply, pbmReasonKeyChangeUnfinished, text)
			_, err = f.runBackup(t)
			assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" cannot be backed up: "+text)

			putStorageKey(t, db, first, pbmParamsOf(first).Members[0], pbmParamsOf(first).Keys.KeyRef)
			assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")
		})
	}
}

func TestConfigureStateIgnoresMembersNoStepReaches(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	_, err := db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE id = $1", f.memberIDs[1])
	require.NoError(t, err)
	f.applyConfigure(t, reader, op)
	oldKey, newKey := pbmParamsOf(first).Keys.KeyRef, pbmParamsOf(op).Keys.KeyRef
	require.NotEqual(t, oldKey, newKey)
	var away pbmMember
	for _, member := range pbmParamsOf(first).Members {
		if member.MemberID == f.memberIDs[1] {
			away = member
		}
	}
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return closeStorageKeyItems(tx, op, f.clusterID, away.NodeID, "")
	}))
	putStorageKey(t, db, first, away, oldKey)
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	notice := storageKeyNotices(t, f.svc, &omv1.ListStorageKeysRequest{ClusterId: &f.clusterID})[oldKey]
	assert.Equal(t, keyDoNotRevoke, notice.GetStatus())
	require.Len(t, notice.GetClusters(), 1)
	require.Len(t, notice.Clusters[0].Hosts, 1)
	assert.Equal(t, away.Host, notice.Clusters[0].Hosts[0].Host)
}

func TestConfigureStateOfTheAppliedKey(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	keyRef := pbmParamsOf(first).Keys.KeyRef
	later := time.Now().Add(time.Minute)

	f.scan(reader, later, keyInPlace(keyRef))
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")

	reader.facts[f.memberIDs[1]] = hostKeyFacts("absent", "absent")
	const missing = "the storage key PMM applied is missing on node-b; apply the backup settings again"
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, pbmReasonKeyMissing, missing)
	reader.facts[f.memberIDs[1]] = keyInPlace(uuid.NewString())
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, pbmReasonKeyMissing, missing)
	reader.at[f.memberIDs[1]] = time.Now().Add(-time.Hour)
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")

	reader.facts[f.memberIDs[1]], reader.at[f.memberIDs[1]] = hostKeyFacts(keyRef, "absent", storageKeyItemCredential), later
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, pbmReasonKeyNotRunning,
		"the storage key is stored on node-b, but pbm-agent does not run with it; check pbm-agent there, then apply the backup settings again")
	reader.facts[f.memberIDs[1]] = keyInPlace(keyRef)

	keysInConfig := func() bool {
		resp, err := f.svc.ListStorageKeys(t.Context(), &omv1.ListStorageKeysRequest{ClusterId: &f.clusterID})
		require.NoError(t, err)
		return resp.KeysInPbmConfig
	}
	cluster := reader.facts[f.clusterID]
	secrets := cluster[factPbmClusterConfig].(map[string]any)["storage"].(map[string]any)["secrets"].(map[string]any)
	secrets["credentials.access-key-id"] = pbmSecretSet
	cluster[factPbmClusterReadAt] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	assert.False(t, keysInConfig(), "read before PMM applied the configuration")
	cluster[factPbmClusterReadAt] = later.UTC().Format(time.RFC3339Nano)
	assert.True(t, keysInConfig())
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")
	secrets["credentials.access-key-id"] = pbmSecretNotSet
	assert.False(t, keysInConfig())

	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
		map[string]string{backupCredentialsKey: keysJSON("AKIANEWKEY", canarySecretAccessKey)})
	assertConfigureState(t, f.readConfigureState(t), pbmConfigurePendingApply, pbmReasonKeyReplaced,
		"the storage key was replaced in PMM, but the members still have the one before; apply the backup settings, and do not revoke the old key yet")
}

func TestHostStorageKeyState(t *testing.T) {
	t.Parallel()
	const (
		inPlace    = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE
		other      = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY
		missing    = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_MISSING
		overridden = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OVERRIDDEN
		notKnown   = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
		none       = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_UNSPECIFIED
	)
	stopped := hostKeyFacts(otherKeyRef, nil, storageKeyItemCredential)
	stopped[factPbmHostUnitActive] = "failed"
	for name, tc := range map[string]struct {
		want  string
		facts map[string]any
		state omv1.MemberStorageKeyState
	}{
		"in place":                {otherKeyRef, keyInPlace(otherKeyRef), inPlace},
		"another key":             {otherKeyRef, keyInPlace(uuid.NewString()), other},
		"an id that is none":      {otherKeyRef, hostKeyFacts("invalid", "invalid", storageKeyItemCredential), other},
		"no credential":           {otherKeyRef, hostKeyFacts(otherKeyRef, otherKeyRef, storageKeyItemVariables), missing},
		"runs without it":         {otherKeyRef, hostKeyFacts(otherKeyRef, "absent", storageKeyItemCredential), overridden},
		"runs with another":       {otherKeyRef, hostKeyFacts(otherKeyRef, uuid.NewString(), storageKeyItemCredential), overridden},
		"does not run":            {otherKeyRef, stopped, overridden},
		"running key not read":    {otherKeyRef, hostKeyFacts(otherKeyRef, nil, storageKeyItemCredential), notKnown},
		"none wanted, none there": {"", hostKeyFacts("absent", "absent"), none},
		"none wanted, one there":  {"", hostKeyFacts("absent", "absent", storageKeyItemPrevious), other},
		"none wanted, one runs":   {"", hostKeyFacts("absent", otherKeyRef), other},
		"none wanted, an id runs": {"", hostKeyFacts("absent", "invalid"), other},
		"none wanted, not read":   {"", hostKeyFacts("absent", nil), notKnown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := hostStorageKeyOf(tc.facts, time.Now())
			assert.True(t, host.known)
			assert.Equal(t, tc.state, host.stateFor(tc.want))
		})
	}
	assert.False(t, hostStorageKeyOf(map[string]any{factPbmHostStorageKeyItems: nil}, time.Now()).known)
}

// keyReconcile is a cluster with a storage key on its hosts and the scheduler that reads their scans.
type keyReconcile struct {
	keyRelease

	db        *reform.DB
	scheduler *ScanScheduler
}

func newKeyReconcile(t *testing.T) keyReconcile {
	t.Helper()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	return keyReconcile{
		keyRelease: r, db: db,
		scheduler: NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{}).WithReader(r.reader),
	}
}

// tick reads the facts from both hosts, scanned an age ago, while PMM's records are 30 minutes old.
func (r keyReconcile) tick(t *testing.T, age time.Duration, facts map[string]any) {
	t.Helper()
	ageStorageKeyItems(t, r.db, 30*time.Minute)
	for _, memberID := range r.memberIDs {
		r.reader.facts[memberID], r.reader.at[memberID] = facts, time.Now().Add(-age)
	}
	r.scheduler.Tick(t.Context())
}

func TestReconcileStorageKeys(t *testing.T) {
	t.Parallel()
	none := hostKeyFacts("absent", "absent")

	t.Run("a scan without the files closes the records of every cluster", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		r.otherCluster(t, r.db, r.nodeIDs[1], models.OmClusterMonitored, otherKeyRef)
		require.NoError(t, r.db.Insert(&models.OmStorageKeyID{KeyRef: otherKeyRef, AccessKeyID: "replaced"}))
		_, err := r.db.Exec("INSERT INTO om_storage_key_answers (key_ref, answered_by, answered_at, secret_changed) VALUES ($1, 'admin', now(), false)", otherKeyRef)
		require.NoError(t, err)
		r.tick(t, 0, none)
		assert.NotContains(t, keptKeyIDs(t, r.db), otherKeyRef, "no host has the replaced key any more")

		require.NoError(t, r.db.Insert(&models.OmStorageKeyID{KeyRef: otherKeyRef, AccessKeyID: "replaced"}))
		_, err = r.db.Exec("UPDATE om_owned_items SET updated_at = now() - interval '1 year'")
		require.NoError(t, err)
		r.scheduler.Tick(t.Context())
		assert.NotContains(t, keptKeyIDs(t, r.db), otherKeyRef, "also when no host is to be read")
		var live int
		require.NoError(t, r.db.QueryRow("SELECT count(*) FROM om_owned_items WHERE purpose = $1 AND state <> 'removed'", storageKeyItemPurpose).Scan(&live))
		assert.Zero(t, live)
	})

	t.Run("what a scan cannot tell closes nothing", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		want := inUse("present " + r.keyRef + " proven")
		r.tick(t, 0, map[string]any{factPbmHostStorageKeyItems: nil, factPbmHostStorageKeyRef: "absent"})
		assert.Equal(t, want, memberKeyItems(t, r.db, r.memberIDs[0]), "an unknown list")
		r.tick(t, 11*time.Minute, none)
		assert.Equal(t, want, memberKeyItems(t, r.db, r.memberIDs[0]), "a scan too near the last write")
		for _, running := range []any{r.keyRef, otherKeyRef, "invalid", nil} {
			r.tick(t, 0, hostKeyFacts("absent", running))
			assert.Equal(t, want, memberKeyItems(t, r.db, r.memberIDs[0]), "pbm-agent still runs with a key, or that is not known")
		}
		for _, kind := range []string{pbmConfigureKind, pbmInstallKind, pbmUninstallKind, releaseKind} {
			op := insertPbmOp(t, r.db, r.pbmCluster, kind, models.OmOperationRunning)
			r.tick(t, 0, none)
			assert.Equal(t, want, memberKeyItems(t, r.db, r.memberIDs[0]), "an operation that may write the key")
			endOperation(t, r.db, op, models.OmOperationAbandoned)
		}
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]))
	})

	t.Run("an operation of another cluster on the host closes nothing", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		r.otherCluster(t, r.db, r.nodeIDs[1], models.OmClusterMonitored, otherKeyRef)
		_, err := r.db.Exec("UPDATE om_operations SET status = 'running' WHERE cluster_id <> $1", r.clusterID)
		require.NoError(t, err)
		_, err = r.db.Exec("UPDATE om_cluster_members SET removed_at = now() WHERE cluster_id <> $1", r.clusterID)
		require.NoError(t, err)
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]), "it is not on this host")
		var live int
		require.NoError(t, r.db.QueryRow("SELECT count(*) FROM om_owned_items WHERE purpose = $1 AND state <> 'removed'", storageKeyItemPurpose).Scan(&live))
		assert.Equal(t, 3, live, "it has a record there")

		_, err = r.db.Exec("UPDATE om_cluster_members SET removed_at = NULL WHERE cluster_id <> $1", r.clusterID)
		require.NoError(t, err)
		putStorageKey(t, r.db, r.placer, r.member(1), r.keyRef)
		r.tick(t, 0, none)
		assert.Equal(t, inUse("present "+r.keyRef+" proven"), memberKeyItems(t, r.db, r.memberIDs[1]), "it has a live member there")
		_, err = r.db.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now()")
		require.NoError(t, err)
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[1]))
	})

	t.Run("a key that was put after its removal was recorded gets its record back", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		r.removed(t, r.db, 0)
		r.removed(t, r.db, 1)
		r.tick(t, 0, keyInPlace(otherKeyRef))
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]), "a key PMM did not send is the host's own")
		r.tick(t, 11*time.Minute, keyInPlace(r.keyRef))
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]), "a scan too near the removal")
		op := insertPbmOp(t, r.db, r.pbmCluster, pbmUninstallKind, models.OmOperationRunning)
		r.tick(t, 0, keyInPlace(r.keyRef))
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]), "an operation that may remove it")
		endOperation(t, r.db, op, models.OmOperationSucceeded)

		r.tick(t, 0, keyInPlace(r.keyRef))
		assert.Equal(t, map[string]string{storageKeyItemCredential: "planned " + r.keyRef}, memberKeyItems(t, r.db, r.memberIDs[0]))
		require.NoError(t, r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			assert.Equal(t, codes.FailedPrecondition, status.Code(refuseInstalledPbm(tx, r.clusterID)))
			return nil
		}))
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, r.memberIDs[0]))
	})

	t.Run("reads a limited number of hosts a tick, one after the other", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		ageStorageKeyItems(t, r.db, 30*time.Minute)
		first, second := slices.Min(r.memberIDs), slices.Max(r.memberIDs)
		for after, want := range map[string][]string{"": {first}, first: {second}, second: {}} {
			members, err := storageKeyMembersToRead(r.db.Querier, time.Now().Add(-storageKeyScanMargin), after, 1)
			require.NoError(t, err)
			ids := make([]string, len(members))
			for i, member := range members {
				ids[i] = member.ID
			}
			assert.Equal(t, want, ids)
		}
		r.removed(t, r.db, 0)
		r.removed(t, r.db, 1)
		ageStorageKeyItems(t, r.db, storageKeyLateWindow+storageKeyScanMargin+time.Minute)
		members, err := storageKeyMembersToRead(r.db.Querier, time.Now().Add(-storageKeyScanMargin), "", 1)
		require.NoError(t, err)
		assert.Empty(t, members, "removed long ago")
	})

	t.Run("a tick goes on after the host that the last one read", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		first, second := slices.Min(r.memberIDs), slices.Max(r.memberIDs)
		r.scheduler.keyReadsPerTick = 1
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, first))
		assert.NotEmpty(t, memberKeyItems(t, r.db, second), "a tick reads one host")
		r.tick(t, 0, none)
		assert.Empty(t, memberKeyItems(t, r.db, second), "the next tick goes on after it")
	})

	t.Run("a scan that names a sent key settles the ones before it", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		second, third := uuid.NewString(), uuid.NewString()
		require.NoError(t, r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			for _, keyRef := range []string{second, third} {
				params := pbmParams{ClusterID: r.clusterID, Keys: &pbmKeyPlan{Action: storageKeyPut, KeyRef: keyRef}}
				_, err := planStorageKeyItems(tx, r.placer, params, r.member(0))
				require.NoError(t, err)
			}
			return nil
		}))
		all := "planned " + r.keyRef + " or " + second + " or " + third + " proven " + r.keyRef
		withPrevious := keyInPlace(third)
		withPrevious[factPbmHostStorageKeyItems] = append(slices.Clone(withPrevious[factPbmHostStorageKeyItems].([]any)), storageKeyItemPrevious)
		r.tick(t, 0, withPrevious)
		assert.Equal(t, inUse(all), memberKeyItems(t, r.db, r.memberIDs[0]), "a replaced key is still there")
		r.tick(t, 0, keyInPlace(r.keyRef))
		assert.Equal(t, inUse(all), memberKeyItems(t, r.db, r.memberIDs[0]), "a later key may be there without its id")
		var written int
		require.NoError(t, r.db.QueryRow("SELECT count(*) FROM om_owned_items WHERE member_id = $1 AND updated_at > $2",
			r.memberIDs[0], time.Now().Add(-5*time.Minute)).Scan(&written))
		assert.Zero(t, written, "a scan that changes nothing writes nothing")
		r.tick(t, 0, hostKeyFacts(second, r.keyRef, storageKeyItemCredential, storageKeyItemDropIn, storageKeyItemVariables))
		assert.Equal(t, inUse(all), memberKeyItems(t, r.db, r.memberIDs[0]), "pbm-agent still runs with the first key")
		r.tick(t, 0, keyInPlace(second))
		assert.Equal(t, inUse("planned "+second+" or "+third+" proven "+r.keyRef), memberKeyItems(t, r.db, r.memberIDs[0]))
		r.tick(t, 0, keyInPlace(third))
		assert.Equal(t, inUse("present "+third+" proven "+r.keyRef), memberKeyItems(t, r.db, r.memberIDs[0]), "a scan proves no key")
	})

	t.Run("closes only the replaced key that is gone", func(t *testing.T) {
		t.Parallel()
		r := newKeyReconcile(t)
		require.NoError(t, r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return storeStorageKeyItem(tx, r.placer, r.clusterID, r.member(0), storageKeyItemPrevious,
				storageKeyItem{spec: storageKeyItemSpec{Key: &placedStorageKey{KeyRef: otherKeyRef}}}, models.OmOwnedPlanned)
		}))
		require.Contains(t, memberKeyItems(t, r.db, r.memberIDs[0]), storageKeyItemPrevious)
		r.tick(t, 0, hostKeyFacts(r.keyRef, otherKeyRef, storageKeyItemCredential, storageKeyItemDropIn, storageKeyItemVariables))
		assert.Contains(t, memberKeyItems(t, r.db, r.memberIDs[0]), storageKeyItemPrevious, "pbm-agent still runs with it")
		r.tick(t, 0, keyInPlace(r.keyRef))
		assert.Equal(t, inUse("present "+r.keyRef+" proven"), memberKeyItems(t, r.db, r.memberIDs[0]))
	})
}

func TestConfigurePlanSaysWhichMembersGetTheSameKeyAgain(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	keyRef := pbmParamsOf(first).Keys.KeyRef
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	member, ok := pbmMemberByID(pbmParamsOf(op), f.memberIDs[1])
	require.True(t, ok)
	b := member.Host
	again := func(host string) string {
		return "PMM stores the keys on " + host + " for pbm-agent and restarts pbm-agent there, one member at a time. They are not written to PBM's configuration."
	}
	unsure := func(host string) string {
		return "PMM does not know whether the keys are in place on " + host + ". Where they are not, it stores them again and restarts pbm-agent."
	}
	impact := func() []string {
		t.Helper()
		plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: op.ID})
		require.NoError(t, err)
		require.NotEmpty(t, plan.Changes)
		for _, change := range plan.Changes {
			assert.Equal(t, pbmSecretStateUnchanged, change.SecretState, change.Path)
		}
		require.Equal(t, "PMM applies the same configuration again, and PBM checks the storage from every backup agent.", plan.Impact[0])
		return plan.Impact[1:]
	}
	assert.Empty(t, impact(), "by PMM's own records")

	scannedAt := time.Now().Add(time.Minute)
	left := keyInPlace(keyRef)
	left[factPbmHostStorageKeyItems] = append(slices.Clone(left[factPbmHostStorageKeyItems].([]any)), storageKeyItemPrevious)
	for name, tc := range map[string]struct {
		facts map[string]any
		at    time.Time
		err   error
		want  []string
	}{
		"in place":                       {facts: keyInPlace(keyRef), at: scannedAt},
		"missing":                        {facts: hostKeyFacts("absent", "absent"), at: scannedAt, want: []string{again(b)}},
		"not used by pbm-agent":          {facts: hostKeyFacts(keyRef, "absent", storageKeyItemCredential), at: scannedAt, want: []string{again(b)}},
		"without the unit drop-in":       {facts: hostKeyFacts(keyRef, keyRef, storageKeyItemCredential, storageKeyItemVariables), at: scannedAt, want: []string{again(b)}},
		"an older scan without it":       {facts: hostKeyFacts(keyRef, keyRef, storageKeyItemCredential, storageKeyItemVariables), at: time.Now().Add(-time.Minute)},
		"a replaced key beside it":       {facts: left, at: scannedAt, want: []string{again(b)}},
		"a scan that cannot be read":     {err: errConnectionReset, want: []string{unsure(b)}},
		"a scan that could not tell":     {facts: map[string]any{factPbmHostStorageKeyItems: nil}, at: scannedAt, want: []string{unsure(b)}},
		"a scan older than PMM's record": {facts: hostKeyFacts("absent", "absent"), at: time.Now().Add(-time.Minute)},
	} {
		f.scan(reader, scannedAt, keyInPlace(keyRef))
		reader.facts[f.memberIDs[1]], reader.at[f.memberIDs[1]], reader.errs[f.memberIDs[1]] = tc.facts, tc.at, tc.err
		assert.ElementsMatch(t, tc.want, impact(), name)
	}
	delete(reader.errs, f.memberIDs[1])
	f.scan(reader, scannedAt, hostKeyFacts("absent", "absent"))
	assert.Equal(t, []string{again(pbmParamsOf(op).Members[0].Host + ", " + pbmParamsOf(op).Members[1].Host)}, impact())
}

func TestCleanUpStorageKeys(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	keyRef := pbmParamsOf(first).Keys.KeyRef
	cleanUp := func() (string, error) {
		resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID, CleanUpStorageKeys: true})
		return resp.GetOperationId(), err
	}
	keys := func() *omv1.ListStorageKeysResponse {
		resp, err := f.svc.ListStorageKeys(t.Context(), &omv1.ListStorageKeysRequest{ClusterId: &f.clusterID})
		require.NoError(t, err)
		return resp
	}
	f.scan(reader, time.Now().Add(time.Minute), keyInPlace(keyRef))
	_, err := cleanUp()
	assertStatus(t, err, codes.FailedPrecondition, "no member has a replaced storage key that PMM can remove")
	assert.False(t, keys().CanCleanUp)

	left := keyInPlace(keyRef)
	left[factPbmHostStorageKeyItems] = append(slices.Clone(left[factPbmHostStorageKeyItems].([]any)), storageKeyItemPrevious)
	reader.facts[f.memberIDs[1]] = left
	assert.True(t, keys().CanCleanUp)
	putStorageKey(t, db, first, pbmParamsOf(first).Members[1], otherKeyRef)
	assert.False(t, keys().CanCleanUp, "a change of the key did not finish")
	putStorageKey(t, db, first, pbmParamsOf(first).Members[1], keyRef)
	assert.True(t, keys().CanCleanUp)
	var serviceID string
	require.NoError(t, db.QueryRow("SELECT service_id FROM om_cluster_members WHERE id = $1", f.memberIDs[1]).Scan(&serviceID))
	_, err = db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE id = $1", f.memberIDs[1])
	require.NoError(t, err)
	away := slices.IndexFunc(pbmParamsOf(first).Members, func(m pbmMember) bool { return m.MemberID == f.memberIDs[1] })
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return storeStorageKeyItem(tx, first, f.clusterID, pbmParamsOf(first).Members[away], storageKeyItemPrevious,
			storageKeyItem{spec: storageKeyItemSpec{Key: &placedStorageKey{KeyRef: otherKeyRef}}}, models.OmOwnedPlanned)
	}))
	assert.False(t, keys().CanCleanUp, "no step reaches the member")
	_, err = db.Exec("DELETE FROM om_owned_items WHERE natural_key = $1", storageKeyItemPrevious)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_cluster_members SET service_id = $1 WHERE id = $2", serviceID, f.memberIDs[1])
	require.NoError(t, err)
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")
	id, err := cleanUp()
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, id)
	require.NoError(t, err)
	params := pbmParamsOf(op)
	assert.Equal(t, &pbmKeyPlan{Action: storageKeyTidy, StorageID: pbmParamsOf(first).Keys.StorageID, Check: true, Members: []string{f.memberIDs[1]}}, params.Keys)
	plans := pbmConfigureSteps(op)
	steps := make([]string, 0, len(plans))
	for _, plan := range plans {
		steps = append(steps, plan.Step)
	}
	assert.Equal(t, []string{pbmVerifyStep, pbmStorageKeyStep, pbmRefreshStep}, steps)
	plan, err := f.svc.GetBackupConfigurePlan(t.Context(), &omv1.GetBackupConfigurePlanRequest{OperationId: id})
	require.NoError(t, err)
	for _, change := range plan.Changes {
		assert.Equal(t, "unchanged", change.SecretState, change.Path)
	}
	assert.Equal(t, []string{pbmImpactKeysCleanedUp}, plan.Impact)
	assert.False(t, keys().CanCleanUp, "one is open")
	refuse := func() error {
		return f.svc.refuseUnappliedSettings(t.Context(), f.clusterID, pbmMemberReads{}, "restored")
	}
	const notEnded = " cannot be restored: the removal of a replaced storage key has not ended; finish or abandon operation "
	assertStatus(t, refuse(), codes.FailedPrecondition, "cluster "+f.clusterID+notEnded+id+" first")

	again, err := cleanUp()
	require.NoError(t, err)
	assert.Equal(t, id, again)
	busy := "cluster " + f.clusterID + " is busy with pbm.configure operation "
	_, err = f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	assertStatus(t, err, codes.FailedPrecondition, busy+id)
	endOperation(t, db, op, models.OmOperationCancelled)
	resp, err := f.svc.ConfigurePbm(callerContext(t), &omv1.ConfigurePbmRequest{ClusterId: f.clusterID})
	require.NoError(t, err)
	_, err = cleanUp()
	assertStatus(t, err, codes.FailedPrecondition, busy+resp.OperationId)
	endOperation(t, db, &models.OmOperation{ID: resp.OperationId}, models.OmOperationCancelled)

	id, err = cleanUp()
	require.NoError(t, err)
	op, _, err = getOperation(db.Querier, id)
	require.NoError(t, err)
	require.NoError(t, f.confirm(t, op))
	f.recordApplied(t, reader, op)
	assert.Equal(t, keyRef, acceptedConfig(t, db, f.clusterID).KeyRef)
	assertConfigureState(t, f.readConfigureState(t), pbmConfigureApplied, "", "")

	applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID),
		map[string]string{backupCredentialsKey: keysJSON("AKIANEWKEY", canarySecretAccessKey)})
	reader.at[f.memberIDs[1]] = time.Now().Add(time.Hour)
	assert.False(t, keys().CanCleanUp, "the settings are not applied")
	_, err = cleanUp()
	assertStatus(t, err, codes.FailedPrecondition,
		"a replaced storage key can be removed only once the backup settings are applied; apply them, which removes it too")
}

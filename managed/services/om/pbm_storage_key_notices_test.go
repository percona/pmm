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
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	keyKept        = omv1.StorageKeyStatus_STORAGE_KEY_STATUS_KEPT
	keyDoNotRevoke = omv1.StorageKeyStatus_STORAGE_KEY_STATUS_DO_NOT_REVOKE
	keyRevoke      = omv1.StorageKeyStatus_STORAGE_KEY_STATUS_REVOKE
)

// storageKeyNotices returns the notices of a request by the id of their key.
func storageKeyNotices(t *testing.T, svc *Service, req *omv1.ListStorageKeysRequest) map[string]*omv1.StorageKeyNotice {
	t.Helper()
	resp, err := svc.ListStorageKeys(t.Context(), req)
	require.NoError(t, err)
	notices := map[string]*omv1.StorageKeyNotice{}
	for _, notice := range resp.Notices {
		notices[notice.KeyRef] = notice
	}
	return notices
}

// noticeHosts returns the hosts a notice names, by the name of their cluster.
func noticeHosts(notice *omv1.StorageKeyNotice) map[string][]string {
	hosts := map[string][]string{}
	for _, cluster := range notice.GetClusters() {
		for _, host := range cluster.Hosts {
			hosts[cluster.Name] = append(hosts[cluster.Name], host.Host)
		}
	}
	return hosts
}

func TestListStorageKeysWhileAKeyIsReplaced(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	oldKey := pbmParamsOf(first).Keys.KeyRef
	var name string
	require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.clusterID).Scan(&name))
	req := &omv1.ListStorageKeysRequest{ClusterId: &f.clusterID}
	assert.Empty(t, storageKeyNotices(t, f.svc, req), "a key in use")

	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	newKey := pbmParamsOf(op).Keys.KeyRef
	assert.Empty(t, storageKeyNotices(t, f.svc, req), "a key that is not confirmed yet")
	require.NoError(t, f.confirm(t, op))
	_, err := db.Exec("UPDATE om_operations SET status = 'running' WHERE id = $1", op.ID)
	require.NoError(t, err)
	members := pbmParamsOf(op).Members
	insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	putStorageKey(t, db, op, members[0], newKey)
	notices := storageKeyNotices(t, f.svc, req)
	require.Len(t, notices, 1)
	assert.Equal(t, keyDoNotRevoke, notices[oldKey].Status)
	assert.False(t, notices[oldKey].InUse)
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_CLUSTER, notices[oldKey].Scope)
	assert.Equal(t, map[string][]string{name: {"node-a", "node-b"}}, noticeHosts(notices[oldKey]), "the applied key is still the old one")

	f.recordApplied(t, reader, op)
	assert.Equal(t, keyRevoke, storageKeyNotices(t, f.svc, req)[oldKey].GetStatus())

	reader.facts[members[1].MemberID], reader.at[members[1].MemberID] = map[string]any{factPbmHostStorageKeyItems: nil}, time.Now().Add(-time.Hour)
	assert.Equal(t, keyRevoke, storageKeyNotices(t, f.svc, req)[oldKey].GetStatus(), "the step proved the new key")
	old := keyInPlace(oldKey)
	reader.facts[members[1].MemberID], reader.at[members[1].MemberID] = old, time.Now().Add(time.Minute)
	notice := storageKeyNotices(t, f.svc, req)[oldKey]
	assert.Equal(t, keyDoNotRevoke, notice.GetStatus())
	assert.Equal(t, map[string][]string{name: {members[1].Host}}, noticeHosts(notice))
	require.Len(t, notice.Clusters, 1)
	assert.Nil(t, notice.Clusters[0].Hosts[0].NotKnownSince)
	left := keyInPlace(newKey)
	left[factPbmHostStorageKeyItems] = []any{storageKeyItemCredential, storageKeyItemPrevious}
	reader.facts[members[1].MemberID] = left
	assert.Equal(t, keyDoNotRevoke, storageKeyNotices(t, f.svc, req)[oldKey].GetStatus(), "the replaced key is kept there")
	reader.facts[members[1].MemberID] = keyInPlace(newKey)
	assert.Equal(t, keyRevoke, storageKeyNotices(t, f.svc, req)[oldKey].GetStatus())

	resp, err := f.svc.ListStorageKeys(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, resp.Members, 2)
	for _, member := range resp.Members {
		assert.Equal(t, omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE, member.State)
	}

	_, err = f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: newKey})
	assertStatus(t, err, codes.FailedPrecondition, "PMM still uses this storage key; type another one in the backup settings first")
	_, err = f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: uuid.NewString()})
	assertStatus(t, err, codes.NotFound, "storage key not found")
	_, err = f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: oldKey})
	require.NoError(t, err)
	assert.Empty(t, storageKeyNotices(t, f.svc, req), "nothing is left to do")

	reader.errs[members[0].MemberID], reader.errs[f.clusterID] = errConnectionReset, errConnectionReset
	resp, err = f.svc.ListStorageKeys(t.Context(), req)
	require.NoError(t, err)
	states := map[string]omv1.MemberStorageKeyState{}
	for _, member := range resp.Members {
		states[member.MemberId] = member.State
	}
	assert.Equal(t, map[string]omv1.MemberStorageKeyState{
		members[0].MemberID: omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN,
		members[1].MemberID: omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE,
	}, states)
	require.Len(t, resp.Notices, 1, "a host that cannot be read may still have the old key")
	require.Len(t, resp.Notices[0].Clusters, 1)
	require.Len(t, resp.Notices[0].Clusters[0].Hosts, 1)
	assert.Equal(t, members[0].Host, resp.Notices[0].Clusters[0].Hosts[0].Host)
	assert.NotNil(t, resp.Notices[0].Clusters[0].Hosts[0].NotKnownSince)
	_, err = f.svc.ListStorageKeys(t.Context(), &omv1.ListStorageKeysRequest{ClusterId: new(uuid.NewString())})
	assertStatus(t, err, codes.NotFound, "cluster not found")
}

func TestListStorageKeysNamesHostsOutOfSight(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	r.svc.settingsRegistry = models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(r.svc.settingsRegistry, true))
	_, err := db.Exec("DELETE FROM om_secrets WHERE id = $1", r.keyRef)
	require.NoError(t, err)
	r.removed(t, db, 0)
	lastRead := time.Now().Add(-2 * time.Hour).Truncate(time.Millisecond).UTC()
	r.reader.facts[r.memberIDs[1]], r.reader.at[r.memberIDs[1]] = keyInPlace(r.keyRef), lastRead
	notice := storageKeyNotices(t, r.svc, &omv1.ListStorageKeysRequest{})[r.keyRef]
	require.NotNil(t, notice)
	assert.Equal(t, keyDoNotRevoke, notice.Status)
	require.Len(t, notice.Clusters, 1)
	assert.True(t, notice.Clusters[0].Managed)
	require.Len(t, notice.Clusters[0].Hosts, 1, "the host the key was removed from is not named")
	assert.Equal(t, "node-b", notice.Clusters[0].Hosts[0].Host)
	assert.Equal(t, lastRead, notice.Clusters[0].Hosts[0].NotKnownSince.AsTime())

	uninstall := func() error {
		return db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refuseInstalledPbm(tx, r.clusterID) })
	}
	assertStatus(t, uninstall(), codes.FailedPrecondition, "a storage key PMM placed may still be on node-b; uninstall PBM first, or replace the key at "+
		"the storage provider and confirm that in the backup settings")
	answer := &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: r.keyRef}
	_, err = r.svc.ConfirmStorageKeyReplaced(t.Context(), answer)
	assertStatus(t, err, codes.FailedPrecondition, "node-b of cluster "+notice.Clusters[0].Name+" may still use this storage key; apply its backup "+
		"settings again, or remove the MongoDB service of a host that is gone for good from PMM")
	_, err = db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE id = $1", r.memberIDs[1])
	require.NoError(t, err)
	before := time.Now()
	for range 2 {
		resp, err := r.svc.ConfirmStorageKeyReplaced(t.Context(), answer)
		require.NoError(t, err)
		assert.NotNil(t, resp)
	}
	notice = storageKeyNotices(t, r.svc, &omv1.ListStorageKeysRequest{})[r.keyRef]
	require.NotNil(t, notice, "the records stay open")
	assert.Equal(t, operationPrincipal, notice.GetAnsweredBy())
	assert.WithinDuration(t, before, notice.AnsweredAt.AsTime(), time.Minute)
	assert.NotEmpty(t, memberKeyItems(t, db, r.memberIDs[1]))
	require.NoError(t, uninstall())
}

func TestListStorageKeysReadsNoScanWithoutAKey(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	r.reader.errs[r.memberIDs[0]] = errConnectionReset
	read := func() (storageKeyStore, map[string]hostStorageKey) {
		store, err := readStorageKeyStore(db.Querier)
		require.NoError(t, err)
		scans, err := r.svc.memberKeyScans(t.Context(), store, r.clusterID)
		require.NoError(t, err)
		return store, scans
	}
	_, scans := read()
	assert.Equal(t, map[string]hostStorageKey{r.memberIDs[0]: {unread: true}}, scans)
	_, err := db.Exec("DELETE FROM om_owned_items WHERE purpose = $1", storageKeyItemPurpose)
	require.NoError(t, err)
	store, none := read()
	assert.Empty(t, none)

	key, err := readClusterStorageKey(db.Querier, store, r.clusterID, &models.AcceptedBackupConfig{KeyRef: r.keyRef}, scans, time.Now())
	require.NoError(t, err)
	unread := slices.IndexFunc(key.members, func(m memberStorageKey) bool { return m.member.ID == r.memberIDs[0] })
	require.GreaterOrEqual(t, unread, 0)
	assert.Equal(t, omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN, key.members[unread].state)
	assert.Nil(t, key.members[unread].unknownSince, "PMM has no time for a host it has no record of")
}

func TestRefuseKeyLeftBehindIgnoresAnEarlierCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	r.removed(t, db, 0)
	r.removed(t, db, 1)
	r.otherCluster(t, db, r.nodeIDs[1], models.OmClusterMonitored, otherKeyRef)
	records, err := readStorageKeyRecords(db.Querier, r.clusterID)
	require.NoError(t, err)
	require.Equal(t, []string{"node-b"}, records.hosts(), "the earlier cluster's key counts for a release")
	require.NoError(t, refuseKeyLeftBehind(db.Querier, r.clusterID))
}

func TestConfirmStorageKeyReplacedWhileItIsApplied(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	oldKey := pbmParamsOf(first).Keys.KeyRef
	var name string
	require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.clusterID).Scan(&name))
	answer := func() error {
		_, err := f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: oldKey})
		return err
	}
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	require.NoError(t, f.confirm(t, op))
	assertStatus(t, answer(), codes.FailedPrecondition, "cluster "+name+" still uses this storage key; apply its backup settings first")
	f.recordApplied(t, reader, op)
	again := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEWER")})
	assertStatus(t, answer(), codes.FailedPrecondition, "the backup settings of cluster "+name+" are being changed; finish or cancel that first")
	endOperation(t, db, again, models.OmOperationCancelled)
	require.NoError(t, answer())
}

func TestListStorageKeysOfAReleasedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceProject)
	var projectID string
	require.NoError(t, db.QueryRow("SELECT project_id FROM om_clusters WHERE id = $1", r.clusterID).Scan(&projectID))
	r.svc.settingsRegistry = models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(r.svc.settingsRegistry, true))
	ofProject := &omv1.ListStorageKeysRequest{ProjectId: &projectID}
	assert.Empty(t, storageKeyNotices(t, r.svc, ofProject), "PMM uses the key on a managed cluster")

	_, err := db.Exec(`UPDATE om_owned_items SET spec = jsonb_set(spec, '{key,scope}', '"project"') WHERE purpose = $1`, storageKeyItemPurpose)
	require.NoError(t, err)

	op := r.trigger(t, db, true)
	_, err = db.Exec("UPDATE om_operations SET status = 'succeeded', confirmed_by = 'operator', finished_at = now() WHERE id = $1", op.ID)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, r.clusterID)
	require.NoError(t, err)
	notice := storageKeyNotices(t, r.svc, ofProject)[r.keyRef]
	require.NotNil(t, notice)
	assert.Equal(t, keyKept, notice.Status)
	assert.True(t, notice.InUse)
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_PROJECT, notice.Scope)
	assert.NotEmpty(t, notice.ProjectName)
	require.Len(t, notice.Clusters, 1)
	assert.False(t, notice.Clusters[0].Managed)
	assert.Equal(t, "operator", notice.Clusters[0].GetKeptBy())
	assert.NotNil(t, notice.Clusters[0].KeptAt)
	assert.Len(t, notice.Clusters[0].Hosts, 2)
	assert.Empty(t, storageKeyNotices(t, r.svc, &omv1.ListStorageKeysRequest{ProjectId: new(uuid.NewString())}))

	unmanaged := &omv1.ListStorageKeysRequest{OnlyUnmanaged: true}
	assert.Equal(t, keyKept, storageKeyNotices(t, r.svc, unmanaged)[r.keyRef].GetStatus())
	_, err = db.Exec("UPDATE om_owned_items SET natural_key = $1 WHERE purpose = $2 AND member_id = $3 AND natural_key = $4",
		storageKeyItemPrevious, storageKeyItemPurpose, r.memberIDs[0], storageKeyItemCredential)
	require.NoError(t, err)
	assert.Equal(t, keyDoNotRevoke, storageKeyNotices(t, r.svc, ofProject)[r.keyRef].GetStatus(), "it is the replaced key there")
	_, err = db.Exec("UPDATE om_owned_items SET natural_key = $1 WHERE natural_key = $2", storageKeyItemCredential, storageKeyItemPrevious)
	require.NoError(t, err)

	_, err = db.Exec("UPDATE om_operations SET params = params - 'keep_storage_key' WHERE id = $1", op.ID)
	require.NoError(t, err)
	assert.Equal(t, keyDoNotRevoke, storageKeyNotices(t, r.svc, ofProject)[r.keyRef].GetStatus(), "nobody chose to keep it")
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return refuseInstalledPbm(tx, r.clusterID)
	}), "a released cluster belongs to its owner")
}

func TestListStorageKeysOfUnmanagedClustersOnly(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	r := newKeyRelease(t, db, models.OmSettingSourceCluster)
	r.svc.settingsRegistry = models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(r.svc.settingsRegistry, true))
	_, err := db.Exec("DELETE FROM om_secrets WHERE id = $1", r.keyRef)
	require.NoError(t, err)
	reads := &countingFactReader{fakeFactReader: r.reader}
	r.svc.pbmFactReader = reads
	req := &omv1.ListStorageKeysRequest{OnlyUnmanaged: true}
	assert.Empty(t, storageKeyNotices(t, r.svc, req))
	assert.NotEmpty(t, storageKeyNotices(t, r.svc, &omv1.ListStorageKeysRequest{}))
	require.Positive(t, reads.reads)

	reads.reads = 0
	r.otherCluster(t, db, addMongoDBMember(t, db, "released", "10.0.1.9", "c1", "rs0").NodeID, models.OmClusterMonitored, r.keyRef)
	notice := storageKeyNotices(t, r.svc, req)[r.keyRef]
	assert.Equal(t, keyDoNotRevoke, notice.GetStatus())
	assert.Len(t, notice.GetClusters(), 2, "PMM's records of a managed cluster still count")
	assert.Zero(t, reads.reads)

	var otherID string
	require.NoError(t, db.QueryRow("UPDATE om_operations SET params = params || jsonb_build_object('replica_set_id', (SELECT id FROM om_replica_sets rs WHERE rs.cluster_id = om_operations.cluster_id), 'keys', "+
		"jsonb_build_object('action', 'put', 'key_ref', $1::text)) WHERE cluster_id <> $2 RETURNING id", r.keyRef, r.clusterID).Scan(&otherID))
	other, _, err := getOperation(db.Querier, otherID)
	require.NoError(t, err)
	insertStepResult(t, db, other, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	_, err = db.Exec("UPDATE om_owned_items SET state = $1 WHERE cluster_id <> $2", models.OmOwnedRemoved, r.clusterID)
	require.NoError(t, err)
	assert.Empty(t, storageKeyNotices(t, r.svc, req), "only a managed cluster may still have it")

	_, err = db.Exec("UPDATE om_clusters SET status = $1", models.OmClusterMonitored)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_owned_items SET state = $1", models.OmOwnedRemoved)
	require.NoError(t, err)
	notice = storageKeyNotices(t, r.svc, req)[r.keyRef]
	assert.Equal(t, keyRevoke, notice.GetStatus(), "no cluster's settings show the key any more")
	assert.Empty(t, notice.GetClusters())
}

func TestListStorageKeysOfUnmanagedClustersReadsScans(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	oldRef := pbmParamsOf(first).Keys.KeyRef
	keyRelease{}.otherCluster(t, db, addMongoDBMember(t, db, "released", "10.0.1.9", "c1", "rs0").NodeID, models.OmClusterMonitored, oldRef)
	var otherID string
	require.NoError(t, db.QueryRow("UPDATE om_operations SET params = params || jsonb_build_object('replica_set_id', (SELECT id FROM om_replica_sets rs "+
		"WHERE rs.cluster_id = om_operations.cluster_id), 'keys', jsonb_build_object('action', 'put', 'key_ref', $1::text)) WHERE cluster_id <> $2 RETURNING id",
		oldRef, f.clusterID).Scan(&otherID))
	other, _, err := getOperation(db.Querier, otherID)
	require.NoError(t, err)
	insertStepResult(t, db, other, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	_, err = db.Exec("UPDATE om_owned_items SET state = $1 WHERE cluster_id <> $2", models.OmOwnedRemoved, f.clusterID)
	require.NoError(t, err)
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	f.applyConfigure(t, reader, op)
	req := &omv1.ListStorageKeysRequest{OnlyUnmanaged: true}
	require.Equal(t, keyRevoke, storageKeyNotices(t, f.svc, req)[oldRef].GetStatus(), "every record and no scan names another key")

	reader.facts[f.memberIDs[0]], reader.at[f.memberIDs[0]] = keyInPlace(oldRef), time.Now().Add(time.Minute)
	assert.NotContains(t, storageKeyNotices(t, f.svc, req), oldRef, "the scan of a managed host found the key")
	assert.Equal(t, keyDoNotRevoke, storageKeyNotices(t, f.svc, &omv1.ListStorageKeysRequest{ClusterId: &f.clusterID})[oldRef].GetStatus())
	reader.facts[f.memberIDs[0]] = keyInPlace(pbmParamsOf(op).Keys.KeyRef)
	assert.Equal(t, keyRevoke, storageKeyNotices(t, f.svc, req)[oldRef].GetStatus())
	reader.errs[f.memberIDs[0]] = errors.New("no answer")
	assert.NotContains(t, storageKeyNotices(t, f.svc, req), oldRef, "a managed host cannot be read")

	delete(reader.errs, f.memberIDs[0])
	_, err = db.Exec("DELETE FROM om_storage_key_ids WHERE key_ref = $1", oldRef)
	require.NoError(t, err)
	require.Equal(t, omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL, storageKeyNotices(t, f.svc, req)[oldRef].GetStatus())
	reader.facts[f.memberIDs[0]] = keyInPlace(oldRef)
	assert.NotContains(t, storageKeyNotices(t, f.svc, req), oldRef, "a scan found a key that PMM cannot compare")
}

func TestOneNoticePerKey(t *testing.T) {
	t.Parallel()
	placed := map[string]*placedKey{"a": {same: []string{"b"}}, "b": {same: []string{"a"}}}
	notices := func(answeredBy *string) []*omv1.StorageKeyNotice {
		return []*omv1.StorageKeyNotice{
			{KeyRef: "b", Status: keyDoNotRevoke, AnsweredBy: answeredBy}, {KeyRef: "a", Status: keyDoNotRevoke, AnsweredBy: answeredBy},
		}
	}
	assert.Len(t, oneNoticePerKey(notices(nil), placed), 1)
	assert.Len(t, oneNoticePerKey(notices(new("admin")), placed), 2, "each answered id names its own hosts")
}

func TestConfirmStorageKeyReplacedValidates(t *testing.T) {
	t.Parallel()
	require.Error(t, (&omv1.ConfirmStorageKeyReplacedRequest{KeyRef: "no-uuid"}).Validate())
	require.Error(t, (&omv1.ListStorageKeysRequest{ClusterId: new("no-uuid")}).Validate())
	assert.Equal(t, codes.OK, status.Code((&omv1.ListStorageKeysRequest{}).Validate()))
}

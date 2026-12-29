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
	"fmt"
	"maps"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const sameKeyStored = "PMM still has the same storage key in other backup settings; type another one there first"

// sameKeyFixture is two managed clusters that were given storage keys, each in a save of its own.
type sameKeyFixture struct {
	first, second configureFixture
	reader        *fakeFactReader
	// oldRef is the id of the first cluster's first key.
	oldRef string
}

// newSameKeyFixture gives both clusters the same key.
func newSameKeyFixture(t *testing.T, db *reform.DB) sameKeyFixture {
	t.Helper()
	first, reader, op := newKeyFixture(t, db)
	insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	for _, rename := range []string{
		"UPDATE om_clusters SET name = 'first'", "UPDATE nodes SET node_name = 'first-' || node_name, address = 'first-' || address",
		"UPDATE services SET service_name = 'first-' || service_name",
	} {
		_, err := db.Exec(rename)
		require.NoError(t, err)
	}
	second := newConfigureFixture(t, db, defaultPBMVersion)
	second.svc = first.svc
	f := sameKeyFixture{first: first, second: second, reader: reader, oldRef: pbmParamsOf(op).Keys.KeyRef}
	f.apply(t, second, canaryCredentials)
	return f
}

// apply gives a cluster another key and records that every member runs with it, and returns the id of the key.
func (f sameKeyFixture) apply(t *testing.T, cluster configureFixture, keys *omv1.BackupStorageCredentials) string {
	t.Helper()
	op := cluster.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: keys})
	require.NoError(t, cluster.confirm(t, op))
	insertStepResult(t, f.first.svc.db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	cluster.recordApplied(t, f.reader, op)
	return pbmParamsOf(op).Keys.KeyRef
}

func (f sameKeyFixture) notice(t *testing.T, keyRef string) *omv1.StorageKeyNotice {
	t.Helper()
	return storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{})[keyRef]
}

func (f sameKeyFixture) confirmReplaced(t *testing.T, keyRef string) error {
	t.Helper()
	_, err := f.first.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: keyRef})
	return err
}

// keptKeyIDs returns the ids of the keys whose access key id PMM keeps.
func keptKeyIDs(t *testing.T, db *reform.DB) []string {
	t.Helper()
	rows, err := db.SelectAllFrom(models.OmStorageKeyIDTable, "")
	require.NoError(t, err)
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, row.(*models.OmStorageKeyID).KeyRef)
	}
	return refs
}

func TestSameStorageKeyOfTwoClusters(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	firstNew := f.apply(t, f.first, otherCredentials("NEW"))
	var name string
	require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.second.clusterID).Scan(&name))

	notice := f.notice(t, f.oldRef)
	require.NotNil(t, notice)
	assert.Equal(t, keyDoNotRevoke, notice.Status)
	assert.True(t, notice.SameKeyInUse)
	assert.Equal(t, map[string][]string{name: {"node-a", "node-b"}}, noticeHosts(notice))
	assertStatus(t, f.confirmReplaced(t, f.oldRef), codes.FailedPrecondition, sameKeyStored)

	op := f.second.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW2")})
	require.NoError(t, f.second.confirm(t, op))
	insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	assert.Equal(t, keyDoNotRevoke, f.notice(t, f.oldRef).GetStatus(), "PMM does not have the key any more, the hosts do")
	assertStatus(t, f.confirmReplaced(t, f.oldRef), codes.FailedPrecondition,
		"cluster "+name+" still uses this storage key; apply its backup settings first")

	f.second.recordApplied(t, f.reader, op)
	notices := storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{})
	require.Len(t, notices, 2, "the key has two ids")
	for _, notice := range notices {
		assert.Equal(t, keyRevoke, notice.Status)
		assert.False(t, notice.SameKeyInUse)
	}
	require.NoError(t, f.confirmReplaced(t, f.oldRef))
	assert.Empty(t, storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{}), "the answer counts for both ids")
	assert.ElementsMatch(t, []string{firstNew, pbmParamsOf(op).Keys.KeyRef}, keptKeyIDs(t, db))
}

func TestSameStorageKeyWithItsSecretTypedAgain(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	keys := sameKeyFixture{first: f, reader: reader, oldRef: pbmParamsOf(first).Keys.KeyRef}
	keys.apply(t, f, &omv1.BackupStorageCredentials{AccessKeyId: canaryAccessKeyID, SecretAccessKey: "typed-again"})
	assert.Nil(t, keys.notice(t, keys.oldRef), "the cluster uses the key under its new id")
	assertStatus(t, keys.confirmReplaced(t, keys.oldRef), codes.FailedPrecondition, sameKeyStored)

	keys.apply(t, f, otherCredentials("NEW"))
	assert.Equal(t, keyRevoke, keys.notice(t, keys.oldRef).GetStatus())
}

func TestSameStorageKeyAfterTheWayBack(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	keys := sameKeyFixture{first: f, reader: reader, oldRef: pbmParamsOf(first).Keys.KeyRef}
	badRef := keys.apply(t, f, otherCredentials("BAD"))
	assert.Equal(t, keyRevoke, keys.notice(t, keys.oldRef).GetStatus())

	back := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: canaryCredentials})
	notice := keys.notice(t, keys.oldRef)
	assert.Equal(t, keyDoNotRevoke, notice.GetStatus(), "the key is proposed again")
	assert.True(t, notice.GetSameKeyInUse())
	f.applyConfigure(t, reader, back)
	assert.Nil(t, keys.notice(t, keys.oldRef))
	assertStatus(t, keys.confirmReplaced(t, keys.oldRef), codes.FailedPrecondition, sameKeyStored)
	assert.Equal(t, keyRevoke, keys.notice(t, badRef).GetStatus())
	require.NoError(t, keys.confirmReplaced(t, badRef))
}

func TestSameStorageKeyTypedForAProject(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	f.apply(t, f.second, otherCredentials("OTHER"))
	var projectID string
	require.NoError(t, db.QueryRow("SELECT project_id FROM om_clusters WHERE id = $1", f.second.clusterID).Scan(&projectID))
	_, err := f.first.svc.UpdateBackupStorage(callerContext(t),
		&omv1.UpdateBackupStorageRequest{ProjectId: &projectID, Storage: pmmStorageProto, Credentials: canaryCredentials})
	require.NoError(t, err)
	f.apply(t, f.first, otherCredentials("NEW"))
	notice := f.notice(t, f.oldRef)
	require.NotNil(t, notice)
	assert.Equal(t, keyDoNotRevoke, notice.Status, "no host has it, and PMM may still put it on one")
	assert.True(t, notice.SameKeyInUse)
	assert.Empty(t, notice.Clusters)

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := tx.Exec("DELETE FROM om_settings WHERE project_id = $1", projectID)
		require.NoError(t, err)
		_, err = tx.Exec("DELETE FROM om_secrets WHERE project_id = $1", projectID)
		return err
	}))
	assert.Equal(t, keyRevoke, f.notice(t, f.oldRef).GetStatus(), "the project's key is gone")
}

func TestSameStorageKeyOnAReleasedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	_, err := db.Exec("DELETE FROM om_settings WHERE cluster_id = $1", f.second.clusterID)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM om_secrets WHERE cluster_id = $1", f.second.clusterID)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, f.second.clusterID)
	require.NoError(t, err)
	f.apply(t, f.first, otherCredentials("NEW"))
	notice := f.notice(t, f.oldRef)
	require.NotNil(t, notice)
	assert.Equal(t, keyDoNotRevoke, notice.Status)
	require.Len(t, notice.Clusters, 1)
	assert.Equal(t, f.second.clusterID, notice.Clusters[0].ClusterId)
	assert.False(t, notice.Clusters[0].Managed)
	assert.NotContains(t, storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{OnlyUnmanaged: true}), f.oldRef,
		"the released cluster's own id of the key tells it")

	require.NoError(t, f.confirmReplaced(t, f.oldRef))
	refs := keptKeyIDs(t, db)
	assert.Len(t, refs, 2, "the id of a key that a host's record names stays")
	assert.NotContains(t, refs, f.oldRef)
}

func TestStorageKeyWithoutAKeptID(t *testing.T) {
	t.Parallel()
	cannotTell := omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL
	for name, lose := range map[string]string{
		"no id was kept":                "DELETE FROM om_storage_key_ids WHERE key_ref = $1",
		"the id cannot be decrypted":    "UPDATE om_storage_key_ids SET access_key_id = (SELECT payload FROM om_secrets LIMIT 1) WHERE key_ref = $1",
		"another key cannot be decoded": "UPDATE om_secrets SET payload = 'broken' WHERE id <> $1 AND discriminator = 'backup.storage.credentials'",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f := newSameKeyFixture(t, db)
			f.apply(t, f.first, otherCredentials("NEW"))
			logger, hook := test.NewNullLogger()
			f.first.svc.l = logger.WithField("component", "test")
			_, err := db.Exec(lose, f.oldRef)
			require.NoError(t, err)
			if name == "another key cannot be decoded" {
				_, err = db.Exec("DELETE FROM om_storage_key_ids WHERE key_ref <> $1", f.oldRef)
				require.NoError(t, err)
			}
			notice := f.notice(t, f.oldRef)
			require.NotNil(t, notice)
			assert.Equal(t, cannotTell, notice.Status)
			assert.False(t, notice.SameKeyInUse)
			assert.Empty(t, notice.Clusters, "another key is not named as the same one")
			for _, entry := range hook.AllEntries() {
				text, err := entry.String()
				require.NoError(t, err)
				assert.NotContains(t, text, canaryAccessKeyID)
				assert.NotContains(t, text, "broken")
			}
			require.NoError(t, f.confirmReplaced(t, f.oldRef), "a person can tell")
			assert.Nil(t, f.notice(t, f.oldRef))
		})
	}
}

func TestStorageKeyIDsAddTo(t *testing.T) {
	t.Parallel()
	const known, unknown = "known", "unknown"
	access := func(refs ...string) map[string]models.OmStorageAccessKeyID {
		ids := map[string]models.OmStorageAccessKeyID{}
		for _, ref := range refs {
			ids[ref] = "one"
		}
		return ids
	}
	for name, tc := range map[string]struct {
		ids    storageKeyIDs
		others map[string]*placedKey
		want   placedKey
	}{
		"nothing else could be the key": {ids: storageKeyIDs{}},
		"the same key on hosts": {
			ids: storageKeyIDs{access: access(known, "other")}, others: map[string]*placedKey{"other": {}}, want: placedKey{same: []string{"other"}},
		},
		"the same key in PMM": {
			ids:    storageKeyIDs{access: access(known, "other"), stored: map[string]bool{"other": true}},
			others: map[string]*placedKey{"other": {exists: true}}, want: placedKey{same: []string{"other"}, sameStored: true},
		},
		"another key": {
			ids:    storageKeyIDs{access: map[string]models.OmStorageAccessKeyID{known: "one", "other": "two"}, stored: map[string]bool{"other": true}},
			others: map[string]*placedKey{"other": {exists: true}},
		},
		"an unknown key on hosts": {
			ids: storageKeyIDs{access: access(known)}, others: map[string]*placedKey{unknown: {}}, want: placedKey{maybeSame: []string{unknown}},
		},
		"an unknown key in PMM": {
			ids: storageKeyIDs{access: access(known), stored: map[string]bool{unknown: true}}, want: placedKey{maybeStored: true},
		},
		"an unknown key that a person replaced": {
			ids: storageKeyIDs{access: access(known)}, others: map[string]*placedKey{unknown: {answeredBy: new("admin")}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			placed := map[string]*placedKey{known: {}}
			maps.Copy(placed, tc.others)
			tc.ids.addTo(placed)
			assert.Equal(t, tc.want, *placed[known])
			for _, other := range tc.others {
				assert.False(t, other.exists && len(other.same) > 0, "a key PMM has is not compared")
			}
		})
	}
}

func TestStorageKeyIDsArePrivate(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	f.apply(t, f.first, otherCredentials("NEW"))
	ids, err := readStorageKeyIDs(db.Querier, f.first.svc.l)
	require.NoError(t, err)
	assert.Equal(t, canaryAccessKeyID, string(ids.access[f.oldRef]))
	for _, format := range []string{"%v", "%+v", "%#v"} {
		assert.NotContains(t, fmt.Sprintf(format, ids), canaryAccessKeyID)
	}
	resp, err := f.first.svc.ListStorageKeys(t.Context(), &omv1.ListStorageKeysRequest{ClusterId: &f.first.clusterID})
	require.NoError(t, err)
	assert.NotContains(t, resp.String(), canaryAccessKeyID)

	for _, payload := range []models.OmSecretPayload{`{"access_key_id":7,"note":"canary"}`, `canary`, `{}`} {
		_, err = accessKeyIDOf(payload)
		require.EqualError(t, err, "the stored storage key has no readable access key id")
	}
	missing := uuid.NewString()
	require.EqualError(t, keepStorageKeyID(db.Querier, missing), "failed to read storage key "+missing+": "+models.ErrNotFound.Error())
}

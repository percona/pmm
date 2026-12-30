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
	"fmt"
	"path/filepath"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
)

const sameKeyStored = "PMM still has the same storage key in its backup settings; type another one there first"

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

// notice returns what PMM says of a key, which can be under another id of it.
func (f sameKeyFixture) notice(t *testing.T, keyRef string) *omv1.StorageKeyNotice {
	t.Helper()
	notices := storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{})
	if notices[keyRef] != nil {
		return notices[keyRef]
	}
	ids, err := readStorageKeyIDs(f.first.svc.db.Querier, f.first.svc.l)
	require.NoError(t, err)
	for ref, notice := range notices {
		if _, is := ids.known[keyRef].mayBe(ids.known[ref]); is {
			return notice
		}
	}
	return nil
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
	require.Len(t, notices, 1, "PMM says the same of both ids of the key")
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
	secondRef, err := models.OmScopeSecretID(db.Querier, models.ClusterSettingTarget(f.second.clusterID), backupCredentialsKey)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM om_settings WHERE cluster_id = $1", f.second.clusterID)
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
	swap := func(first, second models.OmClusterStatus) {
		t.Helper()
		_, err := db.Exec("UPDATE om_clusters SET status = CASE WHEN id = $1 THEN $2 ELSE $3 END", f.first.clusterID, first, second)
		require.NoError(t, err)
	}
	swap(models.OmClusterMonitored, models.OmClusterManaged)
	assert.NotContains(t, storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{OnlyUnmanaged: true}), f.oldRef,
		"only a managed cluster has the key, under another id")
	const answer = "INSERT INTO om_storage_key_answers (key_ref, answered_by, answered_at, secret_changed) " +
		"SELECT key_ref, 'admin', now(), false FROM om_storage_key_ids WHERE key_ref = $1"
	_, err = db.Exec(answer, secondRef)
	require.NoError(t, err)
	notice = storageKeyNotices(t, f.first.svc, &omv1.ListStorageKeysRequest{OnlyUnmanaged: true})[f.oldRef]
	require.NotNil(t, notice, "the other id has an answer")
	assert.True(t, notice.SameKeyInUse)
	_, err = db.Exec("DELETE FROM om_storage_key_answers")
	require.NoError(t, err)
	swap(models.OmClusterManaged, models.OmClusterMonitored)

	require.NoError(t, f.confirmReplaced(t, f.oldRef))
	refs := keptKeyIDs(t, db)
	assert.Len(t, refs, 2, "the id of a key that a host's record names stays")
	assert.NotContains(t, refs, f.oldRef)
}

func TestStorageKeyWithoutAKeptID(t *testing.T) {
	t.Parallel()
	cannotTell := omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	f.apply(t, f.first, otherCredentials("NEW"))
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.Exec(query, args...)
		require.NoError(t, err)
	}
	exec("CREATE TABLE ids_before AS SELECT key_ref, access_key_id, endpoint FROM om_storage_key_ids")
	exec("CREATE TABLE secrets_before AS SELECT id, payload FROM om_secrets")
	lost, err := encryption.CreateCipher(encryption.NewFileKeyProvider(filepath.Join(t.TempDir(), "lost.key")))
	require.NoError(t, err)
	envelope, err := lost.Encrypt(canaryAccessKeyID, nil)
	require.NoError(t, err)
	logger, hook := test.NewNullLogger()
	f.first.svc.l = logger.WithField("component", "test")
	const setID = "UPDATE om_storage_key_ids SET access_key_id = $2 WHERE key_ref = $1"
	for name, lose := range map[string]func(){
		"no id was kept":             func() { exec("DELETE FROM om_storage_key_ids WHERE key_ref = $1", f.oldRef) },
		"the id cannot be decrypted": func() { exec(setID, f.oldRef, envelope) },
		// The start-up migration encrypts the envelope of a lost key as if it were the value.
		"the id is that of a lost key": func() { exec(setID, f.oldRef, models.OmStorageAccessKeyID(envelope)) },
		"the id is empty":              func() { exec(setID, f.oldRef, models.OmStorageAccessKeyID("")) },
		"another key cannot be decoded": func() {
			exec("UPDATE om_secrets SET payload = 'broken' WHERE discriminator = $1", backupCredentialsKey)
			exec("DELETE FROM om_storage_key_ids WHERE key_ref <> $1", f.oldRef)
		},
		"the other key is on hosts alone": func() {
			exec("DELETE FROM om_storage_key_ids WHERE key_ref <> $1", f.oldRef)
			exec("UPDATE om_secrets SET discriminator = 'away' WHERE discriminator = $1", backupCredentialsKey)
		},
	} {
		hook.Reset()
		lose()
		notice := f.notice(t, f.oldRef)
		require.NotNil(t, notice, name)
		assert.Equal(t, cannotTell, notice.Status, name)
		assert.False(t, notice.SameKeyInUse, name)
		assert.Empty(t, notice.Clusters, "another key is not named as the same one")
		for _, entry := range hook.AllEntries() {
			text, err := entry.String()
			require.NoError(t, err)
			assert.NotContains(t, text, canaryAccessKeyID)
			assert.NotContains(t, text, "broken")
			assert.NotContains(t, text, envelope)
		}
		require.NoError(t, f.confirmReplaced(t, f.oldRef), "a person can tell")
		assert.Nil(t, f.notice(t, f.oldRef), name)
		exec("DELETE FROM om_storage_key_answers")
		exec("DELETE FROM om_storage_key_ids")
		exec("INSERT INTO om_storage_key_ids (key_ref, access_key_id, endpoint) SELECT key_ref, access_key_id, endpoint FROM ids_before")
		exec("UPDATE om_secrets s SET payload = b.payload, discriminator = $1 FROM secrets_before b WHERE b.id = s.id AND s.discriminator IN ($1, 'away')",
			backupCredentialsKey)
		require.Equal(t, keyDoNotRevoke, f.notice(t, f.oldRef).GetStatus(), "the case is undone")
	}
}

func TestStorageKeyOfAnotherProvider(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	keys := sameKeyFixture{first: f, reader: reader, oldRef: pbmParamsOf(first).Keys.KeyRef}
	storage := proto.CloneOf(pmmStorageProto)
	storage.S3.Endpoint = "https://MinIO-B:9000"
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: storage, Credentials: canaryCredentials})
	newRef := pbmParamsOf(op).Keys.KeyRef
	provider := func() string {
		t.Helper()
		ids, err := readStorageKeyIDs(db.Querier, f.svc.l)
		require.NoError(t, err)
		require.NotNil(t, ids.known[newRef].endpoint)
		return *ids.known[newRef].endpoint
	}
	assert.Equal(t, "minio-b:9000", provider(), "a proposed key is of the proposed storage")
	require.NoError(t, f.confirm(t, op))
	assert.Equal(t, "minio-b:9000", provider(), "a key PMM has is of the storage of its scope")
	assert.Contains(t, keptKeyIDs(t, db), newRef, "PMM can compare the key also when it is replaced before a step runs")
	insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	f.recordApplied(t, reader, op)

	notice := keys.notice(t, keys.oldRef)
	require.NotNil(t, notice, "the cluster moved to another provider with the same access key id")
	assert.Equal(t, omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL, notice.Status)
	assert.False(t, notice.SameKeyInUse)
	require.NoError(t, keys.confirmReplaced(t, keys.oldRef))
	var answered []string
	require.NoError(t, db.QueryRow("SELECT array_agg(key_ref::text) FROM om_storage_key_answers").Scan(pq.Array(&answered)))
	assert.Equal(t, []string{keys.oldRef}, answered, "one answer is for the key at one provider")
}

func TestConfirmStorageKeySecretChanged(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, reader, _ := newKeyFixture(t, db)
	keys := sameKeyFixture{first: f, reader: reader}
	storage := proto.CloneOf(pmmStorageProto)
	storage.S3.Endpoint = "https://minio:9000"
	send := func(secret string) *models.OmOperation {
		t.Helper()
		op := f.configure(t, &omv1.UpdateBackupStorageRequest{
			Storage: storage, Credentials: &omv1.BackupStorageCredentials{AccessKeyId: canaryAccessKeyID, SecretAccessKey: secret},
		})
		require.NoError(t, f.confirm(t, op))
		insertStepResult(t, db, op, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
		return op
	}
	first := send("one")
	f.recordApplied(t, reader, first)
	keys.oldRef = pbmParamsOf(first).Keys.KeyRef
	f.recordApplied(t, reader, send("two"))
	op := send("three")
	confirm := func() error {
		_, err := f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: keys.oldRef, SecretChanged: true})
		return err
	}
	setProvider := func(provider string) {
		t.Helper()
		_, err := db.Exec("UPDATE om_storage_key_ids SET endpoint = $1 WHERE key_ref = $2", provider, keys.oldRef)
		require.NoError(t, err)
	}
	setProvider("")
	assertStatus(t, confirm(), codes.FailedPrecondition, "the secret of this storage key cannot have changed as far as PMM knows; replace the key")
	setProvider("minio:9000")
	member := pbmParamsOf(first).Members[0]
	f.recordApplied(t, reader, op)
	// The member moved to another host, and PMM does not reach the former one any more.
	member.NodeID, member.Host = uuid.NewString(), "former-host"
	putStorageKey(t, db, first, member, keys.oldRef)
	notice := keys.notice(t, keys.oldRef)
	require.NotNil(t, notice)
	assert.True(t, notice.SameKeyInUse)
	assert.True(t, notice.SecretCanChange)
	assertStatus(t, keys.confirmReplaced(t, keys.oldRef), codes.FailedPrecondition, sameKeyStored)

	require.NoError(t, confirm())
	var answered []string
	require.NoError(t, db.QueryRow("SELECT array_agg(key_ref::text || ' ' || secret_changed) FROM om_storage_key_answers").Scan(pq.Array(&answered)))
	assert.Equal(t, []string{keys.oldRef + " true"}, answered, "the answer is for one secret of the key")
	notice = storageKeyNotices(t, f.svc, &omv1.ListStorageKeysRequest{})[keys.oldRef]
	require.NotNil(t, notice, "a host may still have it")
	assert.NotNil(t, notice.AnsweredBy)
	assert.False(t, notice.SameKeyInUse, "an answered key is not compared")
}

func TestConfirmStorageKeySecretChangedWhileItIsApplied(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, _, first := newKeyFixture(t, db)
	insertStepResult(t, db, first, pbmStorageKeyStep, models.OmStepSucceeded, pbmStepRef{})
	oldRef := pbmParamsOf(first).Keys.KeyRef
	op := f.configure(t, &omv1.UpdateBackupStorageRequest{Storage: pmmStorageProto, Credentials: otherCredentials("NEW")})
	require.NoError(t, f.confirm(t, op))
	_, err := db.Exec("UPDATE om_storage_key_ids SET endpoint = 'minio:9000'")
	require.NoError(t, err)
	var name string
	require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.clusterID).Scan(&name))
	_, err = f.svc.ConfirmStorageKeyReplaced(t.Context(), &omv1.ConfirmStorageKeyReplacedRequest{KeyRef: oldRef, SecretChanged: true})
	assertStatus(t, err, codes.FailedPrecondition, "cluster "+name+" still uses this storage key; apply its backup settings first")
}

func TestStorageKeyProvider(t *testing.T) {
	t.Parallel()
	for endpoint, want := range map[string]*string{
		"":                                       new(""),
		"https://s3.eu-west-1.amazonaws.com":     new(""),
		"https://s3.eu-west-1.amazonaws.com.":    new(""),
		"https://s3.dualstack.eu-west-1.api.aws": new(""),
		"https://s3.cn-north-1.amazonaws.com.cn": new("amazonaws.com.cn"),
		"https://s3.dualstack.cn-north-1.api.amazonwebservices.com.cn": new("amazonaws.com.cn"),
		"https://s3.eusc-de-east-1.amazonaws.eu":                       new("amazonaws.eu"),
		"https://s3.dualstack.eusc-de-east-1.api.amazonwebservices.eu": new("amazonaws.eu"),
		"https://MinIO.example.com":                                    new("minio.example.com:443"),
		"https://minio.example.com.:443/":                              new("minio.example.com:443"),
		"http://minio.example.com":                                     new("minio.example.com:80"),
		"http://minio.example.com:9000":                                new("minio.example.com:9000"),
		"https://[2001:db8::1]:9000":                                   new("[2001:db8::1]:9000"),
		"https://amazonaws.com.example.com":                            new("amazonaws.com.example.com:443"),
		"https://minio.example.com:not-a-port":                         nil,
		"minio.example.com":                                            nil,
	} {
		assert.Equal(t, want, storageKeyProvider(endpoint), endpoint)
	}
}

func TestStorageKeyIDsAddTo(t *testing.T) {
	t.Parallel()
	const own, unknown = "own", "unknown"
	minio, elsewhere := new("minio:9000"), new("elsewhere:9000")
	known := func(endpoint *string) map[string]storageKeyIdentity {
		return map[string]storageKeyIdentity{own: {"one", minio}, "other": {"one", endpoint}}
	}
	stored := map[string]bool{"other": true}
	onHosts := map[string]*placedKey{"other": {}}
	for name, tc := range map[string]struct {
		ids    storageKeyIDs
		others map[string]*placedKey
		want   placedKey
	}{
		"nothing else could be the key": {ids: storageKeyIDs{known: known(minio)}},
		"the same key on hosts":         {ids: storageKeyIDs{known: known(minio)}, others: onHosts, want: placedKey{same: []string{"other"}}},
		"the same key in PMM":           {ids: storageKeyIDs{known: known(minio), stored: stored}, want: placedKey{same: []string{"other"}, sameStored: true}},
		"the same id at another provider on hosts": {
			ids: storageKeyIDs{known: known(elsewhere)}, others: onHosts, want: placedKey{maybeSame: []string{"other"}},
		},
		"the same id at another provider in PMM": {ids: storageKeyIDs{known: known(elsewhere), stored: stored}, want: placedKey{maybeStored: true}},
		"the same id at an unknown provider":     {ids: storageKeyIDs{known: known(nil)}, others: onHosts, want: placedKey{maybeSame: []string{"other"}}},
		"another key": {
			ids: storageKeyIDs{known: map[string]storageKeyIdentity{own: {"one", minio}, "other": {"two", minio}}, stored: stored},
		},
		"an unknown key on hosts": {
			ids: storageKeyIDs{known: known(minio)}, others: map[string]*placedKey{unknown: {}}, want: placedKey{maybeSame: []string{unknown}},
		},
		"an unknown key in PMM": {
			ids: storageKeyIDs{known: known(minio), stored: map[string]bool{unknown: true}}, want: placedKey{maybeStored: true},
		},
		"an unknown key that a person replaced": {
			ids: storageKeyIDs{known: known(minio)}, others: map[string]*placedKey{unknown: {answeredBy: new("admin")}},
		},
		"the same key that a person replaced, on hosts": {
			ids:    storageKeyIDs{known: known(minio)},
			others: map[string]*placedKey{"other": {answeredBy: new("admin"), items: map[string][]storageKeyItem{"c-1": {{}}}}}, want: placedKey{same: []string{"other"}},
		},
		"the same key whose secret was changed": {
			ids:    storageKeyIDs{known: known(minio)},
			others: map[string]*placedKey{"other": {answeredBy: new("admin"), secretChanged: true, items: map[string][]storageKeyItem{"c-1": {{}}}}},
		},
	} {
		placed := map[string]*placedKey{own: {}}
		for ref, key := range tc.others {
			placed[ref] = new(*key)
		}
		tc.ids.addTo(placed)
		tc.want.secretCanChange = true
		assert.Equal(t, tc.want, *placed[own], name)
	}
	for name, endpoint := range map[string]*string{
		"AWS": new(""), "AWS in China": new(awsChina), "the European AWS": new(awsEurope), "an unknown provider": nil,
	} {
		placed := map[string]*placedKey{own: {}, "other": {}}
		storageKeyIDs{known: map[string]storageKeyIdentity{own: {"one", endpoint}}, stored: stored}.addTo(placed)
		assert.False(t, placed[own].secretCanChange, name)
		assert.True(t, placed["other"].exists)
		assert.Empty(t, placed["other"].maybeSame, "a key PMM has is not compared")
	}
}

func TestStorageKeyIDsFailOnDatabaseErrors(t *testing.T) {
	t.Parallel()
	db, mock := mockDB(t)
	gone := errors.New("connection refused")
	mock.ExpectQuery("FROM om_secrets").WillReturnError(gone)
	require.ErrorIs(t, keepStorageKeyID(db.Querier, otherKeyRef), gone)
	mock.ExpectQuery("FROM om_storage_key_ids").WillReturnError(gone)
	_, err := readStorageKeyIDs(db.Querier, logrus.NewEntry(logrus.New()))
	require.ErrorIs(t, err, gone)
	mock.ExpectQuery("FROM om_storage_key_ids").WillReturnRows(sqlmock.NewRows([]string{"key_ref", "access_key_id", "endpoint"}))
	mock.ExpectQuery("FROM om_secrets").WillReturnError(gone)
	_, err = readStorageKeyIDs(db.Querier, logrus.NewEntry(logrus.New()))
	require.ErrorIs(t, err, gone)
	mock.ExpectExec("DELETE FROM om_storage_key_ids").WillReturnError(gone)
	require.ErrorIs(t, dropStorageKeyIDs(db.Querier), gone)
}

func TestStorageKeyIDsArePrivate(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f := newSameKeyFixture(t, db)
	f.apply(t, f.first, otherCredentials("NEW"))
	ids, err := readStorageKeyIDs(db.Querier, f.first.svc.l)
	require.NoError(t, err)
	assert.Equal(t, canaryAccessKeyID, string(ids.known[f.oldRef].accessKeyID))
	for _, format := range []string{"%v", "%+v", "%#v"} {
		assert.NotContains(t, fmt.Sprintf(format, ids), canaryAccessKeyID)
		assert.NotContains(t, fmt.Sprintf(format, ids.known[f.oldRef]), canaryAccessKeyID)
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

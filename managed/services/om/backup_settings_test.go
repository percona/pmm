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
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// Example keys from the AWS documentation, used as canaries.
const (
	exampleAccessKeyID     = "AKIAIOSFODNN7EXAMPLE"
	exampleSecretAccessKey = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
)

func TestBackupStorageValidator(t *testing.T) {
	t.Parallel()

	accepted := []struct {
		name, value string
	}{
		{"s3", `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm-backups"},"credential_source":"host"}`},
		{"s3 gov region, dotted bucket", `{"type":"s3","s3":{"region":"us-gov-west-1","bucket":"my.bucket.name"},"credential_source":"host"}`},
		{"s3_compatible with keys in PMM", `{"type":"s3_compatible","s3":{"endpoint":"http://192.0.2.10:9000","region":"us-east-1","bucket":"pmm"},"credential_source":"pmm"}`},
		{"s3_compatible without region", `{"type":"s3_compatible","s3":{"endpoint":"https://minio.lab:9000/","bucket":"pmm"},"credential_source":"host"}`},
		{"filesystem", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"}}`},
		{"template with a name", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"path_template":"backups/{cluster_name}"}`},
		{"template with ids", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"path_template":"{project_id}/{replset}"}`},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, validateBackupStorage(true)(json.RawMessage(tc.value)))
		})
	}

	s3 := func(fields string) string {
		return `{"type":"s3","s3":{` + fields + `},"credential_source":"host"}`
	}
	compatible := func(endpoint string) string {
		return `{"type":"s3_compatible","s3":{"endpoint":` + quote(endpoint) + `,"bucket":"pmm"},"credential_source":"host"}`
	}
	bucket := func(name string) string { return s3(`"region":"us-east-1","bucket":` + quote(name)) }
	fsPath := func(p string) string { return `{"type":"filesystem","filesystem":{"path":` + quote(p) + `}}` }
	template := func(tmpl string) string {
		return `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"path_template":` + quote(tmpl) + `}`
	}
	source := func(src string) string {
		return `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":` + quote(src) + `}`
	}

	refused := []struct {
		name      string
		value     string
		closed    bool
		field     string
		withValue string
	}{
		{"a key in an unknown field", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"secret_access_key":"` + exampleSecretAccessKey + `"}`, false, "unknown field", exampleSecretAccessKey},
		{"a key as a field name", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"` + exampleAccessKeyID + `":1}`, false, "unknown field", exampleAccessKeyID},
		{"an unknown nested field", s3(`"region":"us-east-1","bucket":"pmm","session_token":"` + exampleSecretAccessKey + `"`), false, "unknown field", exampleSecretAccessKey},
		{"type gcs", `{"type":"gcs"}`, false, "type", "gcs"},
		{"type missing", `{"filesystem":{"path":"/mnt/pbm"}}`, false, "type", ""},
		{"s3 without region", s3(`"bucket":"pmm"`), false, "s3.region", ""},
		{"upper-case region", s3(`"region":"US-EAST-1","bucket":"pmm"`), false, "s3.region", "US-EAST-1"},
		{"region without number", s3(`"region":"us-east","bucket":"pmm"`), false, "s3.region", "us-east"},
		{"s3 with endpoint", s3(`"endpoint":"https://minio.lab:9000","region":"us-east-1","bucket":"pmm"`), false, "s3.endpoint", "minio.lab"},
		{"s3_compatible without endpoint", `{"type":"s3_compatible","s3":{"bucket":"pmm"},"credential_source":"host"}`, false, "s3.endpoint", ""},
		{"ftp endpoint", compatible("ftp://x"), false, "s3.endpoint", "ftp://x"},
		{"endpoint without host", compatible("https://"), false, "s3.endpoint", "https://"},
		{"endpoint with user info", compatible("https://u:p@m:9000"), false, "s3.endpoint", "u:p@m"},
		{"endpoint with query", compatible("https://m:9000/?a=1"), false, "s3.endpoint", "a=1"},
		{"endpoint with fragment", compatible("https://m:9000/#f"), false, "s3.endpoint", "#f"},
		{"endpoint with path", compatible("https://m:9000/b"), false, "s3.endpoint", "m:9000"},
		{"relative endpoint", compatible("minio.lab:9000"), false, "s3.endpoint", "minio.lab"},
		{"upper-case bucket", bucket("AB"), false, "s3.bucket", ""},
		{"short bucket", bucket("ab"), false, "s3.bucket", ""},
		{"long bucket", bucket(strings.Repeat("a", 64)), false, "s3.bucket", strings.Repeat("a", 64)},
		{"IP bucket", bucket("192.168.5.4"), false, "s3.bucket", "192.168"},
		{"empty label", bucket("a..b"), false, "s3.bucket", "a..b"},
		{"leading hyphen", bucket("-abc"), false, "s3.bucket", "-abc"},
		{"trailing hyphen", bucket("abc-"), false, "s3.bucket", "abc-"},
		{"hyphen after dot", bucket("a.-b"), false, "s3.bucket", "a.-b"},
		{"bucket missing", s3(`"region":"us-east-1"`), false, "s3.bucket", ""},
		{"relative path", fsPath("mnt/pbm"), false, "filesystem.path", "mnt/pbm"},
		{"root path", fsPath("/"), false, "filesystem.path", ""},
		{"unclean path", fsPath("/mnt/../etc"), false, "filesystem.path", "/mnt/../etc"},
		{"double slash", fsPath("/mnt//pbm"), false, "filesystem.path", "/mnt//pbm"},
		{"long path", fsPath("/" + strings.Repeat("p", 1024)), false, "filesystem.path", strings.Repeat("p", 16)},
		{"filesystem with an s3 block", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"s3":{"bucket":"pmm"}}`, false, "s3 must not", ""},
		{"s3 with a filesystem block", `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"filesystem":{"path":"/mnt/pbm"},"credential_source":"host"}`, false, "filesystem must not", ""},
		{"filesystem with a credential source", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"credential_source":"host"}`, false, "credential_source", ""},
		{"s3 without a credential source", `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"}}`, false, "credential_source", ""},
		{"source cluster", source("cluster"), false, "credential_source", "cluster"},
		{"source vault", source("vault"), false, "credential_source", "vault"},
		{"source none", source("none"), false, "credential_source", "none"},
		{"source pmm while typed keys are closed", source("pmm"), true, "credential_source pmm is not available yet", ""},
		{"absolute template", template("/abs/{cluster_id}"), false, "path_template", "/abs"},
		{"empty segment", template("a//b"), false, "path_template", "a//b"},
		{"dot-dot segment", template("{cluster_id}/../x"), false, "path_template", "/../"},
		{"dot segment", template("./x"), false, "path_template", "./x"},
		{"unknown variable", template("{date}"), false, "path_template", "{date}"},
		{"env variable", template("{env}/x"), false, "path_template", "{env}"},
		{"unclosed variable", template("{cluster_id"), false, "path_template", "{cluster_id\""},
		{"space", template("a b"), false, "path_template", "a b"},
		{"long template", template(strings.Repeat("t", 257)), false, "path_template", strings.Repeat("t", 16)},
		{"null", `null`, false, "JSON object", ""},
		{"array", `[]`, false, "JSON object", ""},
		{"string", `"s3"`, false, "JSON object", ""},
		{"too large", fsPath("/" + strings.Repeat("q", 4097-len(fsPath("/")))), false, "4096 bytes", strings.Repeat("q", 16)},
		{"newline in bucket", bucket("pmm\nX-Leak: 1"), false, "s3.bucket must not contain control characters", "X-Leak"},
		{"newline in endpoint", compatible("https://m:9000\nX-Leak: 1"), false, "s3.endpoint must not contain control characters", "X-Leak"},
		{"trailing data", `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"}}{"type":"gcs"}`, false, "JSON object", "gcs"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateBackupStorage(!tc.closed)(json.RawMessage(tc.value))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.field)
			if tc.withValue != "" {
				assert.NotContains(t, err.Error(), tc.withValue, "a refusal must not quote the value")
			}
		})
	}

	t.Run("a storage at the size limit is accepted", func(t *testing.T) {
		t.Parallel()
		value := fsPath("/" + strings.Repeat("q", 4096-len(fsPath("/"))))
		require.Equal(t, 4096, len(value)) //nolint:testifylint
		assert.ErrorContains(t, validateBackupStorage(true)(json.RawMessage(value)), "filesystem.path", "only the path rule refuses it")
	})
}

func TestBackupCredentialsValidator(t *testing.T) {
	t.Parallel()

	keys := func(accessKeyID, secretAccessKey string) string {
		return `{"access_key_id":` + quote(accessKeyID) + `,"secret_access_key":` + quote(secretAccessKey) + `}`
	}
	require.NoError(t, validateBackupCredentials(json.RawMessage(keys(exampleAccessKeyID, exampleSecretAccessKey))), "valid keys")

	for _, tc := range []struct {
		name, value, field string
	}{
		{"secret missing", `{"access_key_id":"` + exampleAccessKeyID + `"}`, "secret_access_key"},
		{"access key missing", `{"secret_access_key":"` + exampleSecretAccessKey + `"}`, "access_key_id"},
		{"empty access key", keys("", exampleSecretAccessKey), "access_key_id"},
		{"empty secret", keys(exampleAccessKeyID, ""), "secret_access_key"},
		{"session token", `{"access_key_id":"` + exampleAccessKeyID + `","secret_access_key":"` + exampleSecretAccessKey + `","session_token":"tok"}`, "unknown field"},
		{"newline in the secret", keys(exampleAccessKeyID, exampleSecretAccessKey+"\n"), "secret_access_key"},
		{"NUL in the secret", keys(exampleAccessKeyID, exampleSecretAccessKey+"\x00"), "secret_access_key"},
		{"long secret", keys(exampleAccessKeyID, strings.Repeat("s", 257)), "secret_access_key"},
		{"a quote in the secret", keys(exampleAccessKeyID, `wJalr"EXAMPLEKEY`), "secret_access_key"},
		{"a backslash in the secret", keys(exampleAccessKeyID, `wJalr\\EXAMPLEKEY`), "secret_access_key"},
		{"a space in the secret", keys(exampleAccessKeyID, "wJalr EXAMPLEKEY"), "secret_access_key"},
		{"a non-ASCII secret", keys(exampleAccessKeyID, "wJalréEXAMPLEKEY"), "secret_access_key"},
		{"space in the access key", keys("AKIA IOSFODNN7EXAMPLE", exampleSecretAccessKey), "access_key_id"},
		{"long access key", keys(strings.Repeat("A", 129), exampleSecretAccessKey), "access_key_id"},
		{"not an object", quote(exampleSecretAccessKey), "JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateBackupCredentials(json.RawMessage(tc.value))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.field)
			assert.NotContains(t, err.Error(), "EXAMPLE")
			assert.NotContains(t, err.Error(), "IOSF")
		})
	}
	require.NoError(t, validateBackupCredentials(json.RawMessage(keys(exampleAccessKeyID, strings.Repeat("a/+<>&", 42)+"aaaa"))),
		"a 256-character secret of printable ASCII passes")
	assert.EqualError(t, validateBackupCredentials(json.RawMessage(keys(exampleAccessKeyID, `wJalr"EXAMPLEKEY`))),
		"secret_access_key must be 1-256 printable ASCII characters without spaces, double quotes or backslashes, "+
			"and not start with a single quote")
	for name, value := range map[string]string{
		"a leading quote in the id":     keys("'"+exampleAccessKeyID, exampleSecretAccessKey),
		"a leading quote in the secret": keys(exampleAccessKeyID, "'"+exampleSecretAccessKey),
		"a double quote in the id":      keys(`AKIA"EXAMPLE`, exampleSecretAccessKey),
		"a backslash in the id":         keys(`AKIA\EXAMPLE`, exampleSecretAccessKey),
		"PBM's mask as the id":          keys(pbmMaskedValue, exampleSecretAccessKey),
		"PBM's mask as the secret":      keys(exampleAccessKeyID, pbmMaskedValue),
	} {
		err := validateBackupCredentials(json.RawMessage(value))
		require.Error(t, err, name)
		assert.Regexp(t, "^(the storage keys hold a masked value|(access_key_id|secret_access_key) must be 1-)", err.Error(), name)
	}
}

func TestBackupBoolValidator(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{`true`, `false`, ` true `} {
		require.NoError(t, validateJSONBool(json.RawMessage(ok)), ok)
	}
	for _, bad := range []string{`"true"`, `1`, `null`, ``} {
		assert.Error(t, validateJSONBool(json.RawMessage(bad)), bad)
	}
}

// TestBackupValidatorsNeverQuoteValues puts random values in every field and checks no refusal holds any four
// characters of them.
func TestBackupValidatorsNeverQuoteValues(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewPCG(15383, 2))
	// Upper case, digits and symbols keep a random value from matching the lower-case rule texts by chance.
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!$%&*+=~^:;,?@#[]{}()<>|' \t\n\x00\x7f"
	randomValue := func() string {
		b := make([]byte, 4+rng.IntN(60))
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return string(b)
	}
	assertNoQuote := func(t *testing.T, err error, value string) {
		t.Helper()
		if err == nil {
			return
		}
		for i := 0; i+4 <= len(value); i++ {
			require.NotContains(t, err.Error(), value[i:i+4], "a refusal quotes the value '%s'", value)
		}
	}
	storage := []func(v string) string{
		func(v string) string { return `{"type":` + quote(v) + `}` },
		func(v string) string {
			return `{"type":"s3","s3":{"region":` + quote(v) + `,"bucket":"pmm"},"credential_source":"host"}`
		},
		func(v string) string {
			return `{"type":"s3","s3":{"region":"us-east-1","bucket":` + quote(v) + `},"credential_source":"host"}`
		},
		func(v string) string {
			return `{"type":"s3_compatible","s3":{"endpoint":` + quote("https://"+v) + `,"bucket":"pmm"},"credential_source":"host"}`
		},
		func(v string) string {
			return `{"type":"s3_compatible","s3":{"endpoint":"https://m:9000","region":` + quote(v) + `,"bucket":"pmm"},"credential_source":"host"}`
		},
		func(v string) string {
			return `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":` + quote(v) + `}`
		},
		func(v string) string { return `{"type":"filesystem","filesystem":{"path":` + quote("/"+v) + `}}` },
		func(v string) string { return `{"type":"filesystem","filesystem":{"path":` + quote(v) + `}}` },
		func(v string) string {
			return `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"path_template":` + quote(v) + `}`
		},
		func(v string) string {
			return `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},` + quote(v) + `:1}`
		},
		func(v string) string {
			return `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"extra":` + quote(v) + `}`
		},
		func(v string) string {
			return `{"type":"filesystem","filesystem":{"path":"/mnt/pbm","x":` + quote(v) + `}}`
		},
		func(v string) string {
			return `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":"host","type":` + quote(v) + `}`
		},
		func(v string) string { return `{"type":"s3","s3":` + quote(v) + `}` },
		func(v string) string { return v },
	}
	credentials := []func(v string) string{
		func(v string) string { return `{"access_key_id":` + quote(v) + `,"secret_access_key":"s"}` },
		func(v string) string { return `{"access_key_id":"A","secret_access_key":` + quote(v+"\n") + `}` },
		func(v string) string {
			return `{"access_key_id":"A","secret_access_key":` + quote(strings.Repeat(v, 64)) + `}`
		},
		func(v string) string { return `{"access_key_id":"A","secret_access_key":"s",` + quote(v) + `:1}` },
		func(v string) string {
			return `{"access_key_id":"A","secret_access_key":"s","session_token":` + quote(v) + `}`
		},
		func(v string) string { return `{"access_key_id":` + quote(v) + `}` },
		func(v string) string { return v },
	}
	refusals := 0
	for range 300 {
		value := randomValue()
		for _, build := range storage {
			for _, open := range []bool{true, false} {
				err := validateBackupStorage(open)(json.RawMessage(build(value)))
				assertNoQuote(t, err, value)
				if err != nil {
					refusals++
				}
			}
		}
		for _, build := range credentials {
			err := validateBackupCredentials(json.RawMessage(build(value)))
			assertNoQuote(t, err, value)
			if err != nil {
				refusals++
			}
		}
	}
	assert.Greater(t, refusals, 300*len(storage), "most random values must be refused")
}

func TestBackupStorageCredentialsNeverPrint(t *testing.T) {
	t.Parallel()

	creds := newBackupStorageCredentials(exampleAccessKeyID, exampleSecretAccessKey)
	type holder struct {
		keys backupStorageCredentials
	}
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%t", "%x", "%d"}
	for _, verb := range verbs {
		out := fmt.Sprintf(verb, creds)
		assert.Equal(t, "***", out, verb)
		assert.NotContains(t, fmt.Sprintf(verb, &creds), "EXAMPLE", verb)
		assert.NotContains(t, fmt.Sprintf(verb, struct{ Keys backupStorageCredentials }{creds}), "EXAMPLE", verb)
	}
	// fmt cannot call the methods of an unexported field; the second pointer keeps it from printing the keys.
	for _, verb := range verbs {
		assert.NotContains(t, fmt.Sprintf(verb, holder{keys: creds}), "EXAMPLE", verb)
		assert.NotContains(t, fmt.Sprintf(verb, []holder{{keys: creds}}), "EXAMPLE", verb)
	}
	require.NoError(t, creds.validate())
	require.EqualError(t, backupStorageCredentials{}.validate(), "access_key_id is required")
	assert.Equal(t, "***", creds.String())
	assert.Equal(t, "***", creds.GoString())

	_, err := json.Marshal(creds)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "EXAMPLE")
	_, err = json.Marshal(map[string]any{"keys": creds})
	require.Error(t, err)

	var buf strings.Builder
	l := logrus.New()
	l.SetOutput(&buf)
	l.WithField("keys", creds).WithField("holder", holder{keys: creds}).Info("typed keys")
	assert.NotContains(t, buf.String(), "EXAMPLE")
}

func TestRegisterBackupSettings(t *testing.T) {
	t.Parallel()

	closed := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(closed, false))
	assert.Equal(t, []string{backupAllowedKey, backupEnabledKey, backupPolicyKey, backupPausedKey, backupStorageKey}, closed.Keys())
	assert.False(t, typedKeysOpen(closed))

	open := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(open, true))
	assert.Equal(t, []string{backupAllowedKey, backupEnabledKey, backupPolicyKey, backupPausedKey, backupStorageKey, backupCredentialsKey}, open.Keys())
	assert.True(t, typedKeysOpen(open))

	storage, _ := open.Def(backupStorageKey)
	assert.True(t, storage.AdminRead)
	assert.True(t, storage.ConvergesOntoHosts)
	assert.False(t, storage.Secret)
	keys, _ := open.Def(backupCredentialsKey)
	assert.True(t, keys.Secret)
	assert.True(t, keys.ConvergesOntoHosts)
	allowed, _ := open.Def(backupAllowedKey)
	assert.Equal(t, []models.OmSettingScope{models.OmSettingGlobal}, allowed.Scopes)
	assert.JSONEq(t, `true`, string(allowed.Default))
	enabled, _ := open.Def(backupEnabledKey)
	assert.JSONEq(t, `false`, string(enabled.Default))
	assert.False(t, enabled.AdminRead)

	pmm := json.RawMessage(`{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":"pmm"}`)
	require.NoError(t, storage.Validate(pmm))
	closedStorage, _ := closed.Def(backupStorageKey)
	require.EqualError(t, closedStorage.Validate(pmm), "credential_source pmm is not available yet; use host")

	svc := &Service{l: logrus.WithField("test", t.Name()), settingsRegistry: models.NewOmSettingsRegistry()}
	svc.WithBackupSettings(true).WithBackupSettings(true)
	assert.True(t, typedKeysOpen(svc.settingsRegistry), "a second registration is logged, not fatal")
}

// projectCluster creates a project and a managed cluster in it.
func projectCluster(t *testing.T, db *reform.DB) (string, string) {
	t.Helper()
	projectID := newProject(t, db)
	clusterID := lockCluster(t, db.Querier)
	_, err := db.Exec("UPDATE om_clusters SET project_id = $1 WHERE id = $2", projectID, clusterID)
	require.NoError(t, err)
	return projectID, clusterID
}

// applyBackupSettings writes values at one scope through ApplyOmSettingsChange, typed keys as a secret value.
func applyBackupSettings(t *testing.T, db *reform.DB, reg *models.OmSettingsRegistry, target models.OmSettingTarget, values map[string]string) {
	t.Helper()
	change := models.OmSettingsChange{Values: make(map[string]json.RawMessage, len(values))}
	for key, value := range values {
		if key != backupCredentialsKey {
			change.Values[key] = json.RawMessage(value)
			continue
		}
		var keys backupCredentialsPayload
		require.NoError(t, json.Unmarshal([]byte(value), &keys))
		creds := newBackupStorageCredentials(keys.AccessKeyID, keys.SecretAccessKey)
		change.Secrets = map[string]models.OmSecretValue{key: &creds}
	}
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return models.ApplyOmSettingsChange(tx, reg, target, nil, "t", change)
	}))
}

func TestResolveBackupStorage(t *testing.T) {
	t.Parallel()
	const (
		pmmStorage  = `{"type":"s3_compatible","s3":{"endpoint":"https://minio.lab:9000","bucket":"pmm"},"credential_source":"pmm"}`
		hostStorage = `{"type":"s3","s3":{"region":"us-east-1","bucket":"pmm"},"credential_source":"host","path_template":"backups/{cluster_id}"}`
		fsStorage   = `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"}}`
	)
	keys := func(id string) string {
		return `{"access_key_id":"AKIA` + id + `","secret_access_key":"` + exampleSecretAccessKey + `"}`
	}
	svc := backupStorageService(t)
	db, reg := svc.db, svc.settingsRegistry
	secretAt := func(t *testing.T, where string, args ...any) string {
		t.Helper()
		var id string
		require.NoError(t, db.QueryRow("SELECT value->>'secret_id' FROM om_settings WHERE key = 'backup.storage.credentials' AND "+where, args...).Scan(&id))
		return id
	}
	fresh := func(t *testing.T) (string, string) {
		t.Helper()
		_, err := db.Exec("DELETE FROM om_settings")
		require.NoError(t, err)
		return projectCluster(t, db)
	}

	t.Run("storage and keys at the cluster", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{backupCredentialsKey: keys("GLOBAL")})
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("CLUSTER"),
		})

		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.True(t, res.complete)
		assert.Empty(t, res.reason)
		assert.Equal(t, models.OmSettingSourceCluster, res.scope)
		assert.Equal(t, storageTypeS3Compatible, res.storage.Type)
		assert.Equal(t, defaultBackupPathTemplate, res.pathTemplate)
		assert.Empty(t, res.storage.PathTemplate, "the default is applied, not stored")
		assert.Equal(t, credentialSourcePMM, res.credentialSource)
		assert.Equal(t, models.ClusterSettingTarget(clusterID), res.credentialsTarget)
		assert.Equal(t, secretAt(t, "cluster_id = $1", clusterID), res.credentialsSecretID)

		creds, err := readBackupStorageCredentials(db.Querier, reg, res.credentialsTarget, res.credentialsSecretID)
		require.NoError(t, err)
		assert.Equal(t, "AKIACLUSTER", creds.keyValues().accessKeyID)
		assert.Equal(t, exampleSecretAccessKey, creds.keyValues().secretAccessKey)

		globalID := secretAt(t, "cluster_id IS NULL AND project_id IS NULL")
		_, err = readBackupStorageCredentials(db.Querier, reg, res.credentialsTarget, globalID)
		require.EqualError(t, err, "failed to read the typed storage keys: secret "+globalID+
			" is not the backup.storage.credentials setting of this scope")
	})

	t.Run("keys only at a wider scope than the storage", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{backupCredentialsKey: keys("GLOBAL")})
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{backupStorageKey: pmmStorage})

		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.False(t, res.complete)
		assert.Equal(t, backupCredentialsNotSet, res.reason)
		assert.Empty(t, res.credentialsSecretID, "keys typed for another storage never pair with this one")
	})

	t.Run("storage and keys at global", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("GLOBAL"),
		})

		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.True(t, res.complete)
		assert.Equal(t, models.OmSettingSourceGlobal, res.scope)
		assert.Equal(t, secretAt(t, "cluster_id IS NULL AND project_id IS NULL"), res.credentialsSecretID)
	})

	t.Run("a host storage needs no keys", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{backupCredentialsKey: keys("GLOBAL")})
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{backupStorageKey: hostStorage})

		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.True(t, res.complete)
		assert.Equal(t, credentialSourceHost, res.credentialSource)
		assert.Empty(t, res.credentialsSecretID)
		assert.Equal(t, "backups/{cluster_id}", res.pathTemplate)
	})

	t.Run("a cluster storage override drops the project's keys", func(t *testing.T) {
		projectID, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.ProjectSettingTarget(projectID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("PROJECT"),
		})
		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.Equal(t, models.OmSettingSourceProject, res.scope)
		assert.Equal(t, models.ProjectSettingTarget(projectID), res.credentialsTarget)
		assert.Equal(t, secretAt(t, "project_id = $1", projectID), res.credentialsSecretID)

		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{backupStorageKey: fsStorage})
		res, err = resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.True(t, res.complete)
		assert.Equal(t, models.OmSettingSourceCluster, res.scope)
		assert.Equal(t, storageTypeFilesystem, res.storage.Type)
		assert.Empty(t, res.credentialsSecretID)
	})

	t.Run("nothing set", func(t *testing.T) {
		_, clusterID := fresh(t)
		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.False(t, res.complete)
		assert.Equal(t, backupStorageNotSet, res.reason)
	})

	t.Run("a stored pmm storage while typed keys are closed", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("CLUSTER"),
		})
		closed := models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(closed, false))

		res, err := resolveBackupStorage(db.Querier, closed, clusterID, withScopeLock)
		require.NoError(t, err)
		assert.False(t, res.complete)
		assert.Equal(t, backupTypedKeysClosed, res.reason)
		assert.Empty(t, res.credentialsSecretID)
	})

	t.Run("reading keys that are gone fails without quoting them", func(t *testing.T) {
		_, err := readBackupStorageCredentials(db.Querier, reg, models.GlobalSettingTarget(), uuid.NewString())
		require.ErrorIs(t, err, models.ErrNotFound)
		require.EqualError(t, err, "failed to read the typed storage keys: "+models.ErrNotFound.Error())
	})

	t.Run("a storage changed at its scope between the reads is refused", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("FIRST"),
		})
		resolved := storageSetting(t, db, reg, clusterID)
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{
			backupStorageKey: hostStorage,
		})

		_, err := resolveAtSource(db.Querier, reg, clusterID, resolved, withScopeLock)
		require.ErrorIs(t, err, errBackupStorageChanged)
	})

	t.Run("a storage dropped from its scope between the reads is refused", func(t *testing.T) {
		projectID, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.ProjectSettingTarget(projectID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("PROJECT"),
		})
		resolved := storageSetting(t, db, reg, clusterID)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return models.ApplyOmSettingsChange(tx, reg, models.ProjectSettingTarget(projectID), nil, "t",
				models.OmSettingsChange{Removals: []string{backupStorageKey, backupCredentialsKey}})
		}))

		_, err := resolveAtSource(db.Querier, reg, clusterID, resolved, withScopeLock)
		require.ErrorIs(t, err, errBackupStorageChanged)
	})

	t.Run("keys typed again between the reads pair with the storage they were typed for", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("FIRST"),
		})
		resolved := storageSetting(t, db, reg, clusterID)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{backupCredentialsKey: keys("SECOND")})

		res, err := resolveAtSource(db.Querier, reg, clusterID, resolved, withScopeLock)
		require.NoError(t, err)
		assert.True(t, res.complete)
		assert.Equal(t, secretAt(t, "cluster_id IS NULL AND project_id IS NULL"), res.credentialsSecretID)
		creds, err := readBackupStorageCredentials(db.Querier, reg, res.credentialsTarget, res.credentialsSecretID)
		require.NoError(t, err)
		assert.Equal(t, "AKIASECOND", creds.keyValues().accessKeyID, "the keys are the ones the scope holds now")
	})

	t.Run("a cluster that is not managed resolves no storage", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.GlobalSettingTarget(), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("GLOBAL"),
		})
		res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
		require.NoError(t, err)
		require.True(t, res.complete, "the managed cluster resolves the global storage")

		for name, update := range map[string]string{
			"released": "UPDATE om_clusters SET status = 'monitored' WHERE id = $1",
			"removed":  "UPDATE om_clusters SET status = 'removed', removed_at = now() WHERE id = $1",
		} {
			t.Run(name, func(t *testing.T) {
				_, other := projectCluster(t, db)
				_, err := db.Exec(update, other)
				require.NoError(t, err)
				res, err := resolveBackupStorage(db.Querier, reg, other, withScopeLock)
				require.NoError(t, err)
				assert.False(t, res.complete)
				assert.Equal(t, backupNotManaged, res.reason)
				assert.Empty(t, res.credentialsSecretID)
			})
		}
		for _, unknown := range []string{uuid.NewString(), "not-a-uuid"} {
			res, err := resolveBackupStorage(db.Querier, reg, unknown, withScopeLock)
			require.NoError(t, err)
			assert.Equal(t, backupNotManaged, res.reason)
			assert.Empty(t, res.credentialsSecretID)
		}
	})

	t.Run("a stored storage that no longer validates fails closed", func(t *testing.T) {
		_, clusterID := fresh(t)
		applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{
			backupStorageKey: pmmStorage, backupCredentialsKey: keys("CLUSTER"),
		})
		for name, tc := range map[string]struct{ stored, invalid string }{
			"user info in the endpoint": {
				stored:  `{"type":"s3_compatible","s3":{"endpoint":"https://canary-user:canary-pass@minio.lab:9000","bucket":"pmm"},"credential_source":"pmm"}`,
				invalid: "s3.endpoint must be an http or https URL with a host and an optional port, without user info, query, fragment or path",
			},
			"a control character": {
				stored:  `{"type":"filesystem","filesystem":{"path":"/mnt/canary\u0007"}}`,
				invalid: "filesystem.path must not contain control characters",
			},
			"an unknown field": {
				stored:  `{"type":"filesystem","filesystem":{"path":"/mnt/pbm"},"canary":"x"}`,
				invalid: "the value has an unknown field or a field of the wrong type",
			},
		} {
			t.Run(name, func(t *testing.T) {
				_, err := db.Exec("UPDATE om_settings SET value = $1 WHERE key = $2 AND cluster_id = $3", tc.stored, backupStorageKey, clusterID)
				require.NoError(t, err)
				res, err := resolveBackupStorage(db.Querier, reg, clusterID, withScopeLock)
				require.NoError(t, err)
				assert.False(t, res.complete)
				assert.Equal(t, backupStorageInvalid, res.reason)
				assert.Equal(t, tc.invalid, res.invalid)
				assert.NotContains(t, res.invalid, "canary")
				assert.Empty(t, res.credentialsSecretID)
			})
		}
	})
}

// storageSetting returns backup.storage as GetOmSettings resolves it for a cluster.
func storageSetting(t *testing.T, db *reform.DB, reg *models.OmSettingsRegistry, clusterID string) models.OmEffectiveSetting {
	t.Helper()
	settings, err := models.GetOmSettings(db.Querier, reg, models.ClusterSettingTarget(clusterID))
	require.NoError(t, err)
	for _, setting := range settings {
		if setting.Key == backupStorageKey {
			return setting
		}
	}
	require.FailNow(t, "backup.storage is not registered")
	return models.OmEffectiveSetting{}
}

func TestReadBackupStorageCredentialsRefusals(t *testing.T) {
	t.Parallel()
	svc := backupStorageService(t)
	db, reg := svc.db, svc.settingsRegistry
	_, err := db.Exec("DELETE FROM om_settings")
	require.NoError(t, err)
	projectA, clusterID := projectCluster(t, db)
	projectB := newProject(t, db)
	keys := `{"access_key_id":"` + exampleAccessKeyID + `","secret_access_key":"` + exampleSecretAccessKey + `"}`
	for _, target := range []models.OmSettingTarget{models.ProjectSettingTarget(projectA), models.ProjectSettingTarget(projectB)} {
		applyBackupSettings(t, db, reg, target, map[string]string{backupCredentialsKey: keys})
	}
	applyBackupSettings(t, db, reg, models.ClusterSettingTarget(clusterID), map[string]string{backupCredentialsKey: keys})
	targetA := models.ProjectSettingTarget(projectA)
	idA, err := models.OmScopeSecretID(db.Querier, targetA, backupCredentialsKey)
	require.NoError(t, err)
	clusterTarget := models.ClusterSettingTarget(clusterID)
	clusterKeys, err := models.OmScopeSecretID(db.Querier, clusterTarget, backupCredentialsKey)
	require.NoError(t, err)

	t.Run("stored keys are not read while typed keys are closed", func(t *testing.T) {
		closed := models.NewOmSettingsRegistry()
		require.NoError(t, registerBackupSettings(closed, false))
		creds, err := readBackupStorageCredentials(db.Querier, closed, targetA, idA)
		require.ErrorIs(t, err, errStoredKeysClosed)
		assert.Empty(t, creds.keyValues().accessKeyID, "nothing is decoded")

		open, err := readBackupStorageCredentials(db.Querier, reg, targetA, idA)
		require.NoError(t, err)
		assert.Equal(t, exampleAccessKeyID, open.keyValues().accessKeyID, "the same row reads once typed keys are open")
	})

	t.Run("a stored payload that does not decode or validate is refused without quoting it", func(t *testing.T) {
		for name, tc := range map[string]struct{ payload, err string }{
			"corrupt": {
				payload: `canary-not-json`,
				err:     "the typed storage keys do not decode: the value must be a JSON object",
			},
			"an unknown field": {
				payload: `{"access_key_id":"AKIACANARY","secret_access_key":"canary-secret","session_token":"canary-token"}`,
				err:     "the typed storage keys do not decode: the value has an unknown field or a field of the wrong type",
			},
			"a control character": {
				payload: `{"access_key_id":"AKIACANARY","secret_access_key":"canary\u0007secret"}`,
				err: "the stored typed storage keys are invalid: secret_access_key must be 1-" + strconv.Itoa(maxSecretAccessKeyLen) +
					" printable ASCII characters without spaces, double quotes or backslashes, and not start with a single quote",
			},
			"an empty access key id": {
				payload: `{"access_key_id":"","secret_access_key":"canary-secret"}`,
				err:     "the stored typed storage keys are invalid: access_key_id is required",
			},
		} {
			t.Run(name, func(t *testing.T) {
				secret, err := models.FindOmSecretByID(db.Querier, idA)
				require.NoError(t, err)
				secret.Payload = models.OmSecretPayload(tc.payload)
				require.NoError(t, db.Update(secret))

				_, err = readBackupStorageCredentials(db.Querier, reg, targetA, idA)
				require.EqualError(t, err, tc.err)
				assert.NotContains(t, err.Error(), "canary")
				assert.NotContains(t, err.Error(), "AKIA")
			})
		}
	})

	t.Run("a row that is not this scope's keys is refused", func(t *testing.T) {
		replicaSet := &models.OmReplicaSet{
			ID: uuid.NewString(), ClusterID: clusterID, Name: "rs0", ReplicaSetID: new(uuid.NewString()), Role: models.OmReplicaSetRolePlain,
		}
		require.NoError(t, db.Insert(replicaSet))
		replicaSetID := replicaSet.ID
		opID := lockOperation(t, db.Querier, clusterID)
		foreign := map[string]*models.OmSecret{
			"another purpose": {Purpose: pbmSecretPurpose, ClusterID: &clusterID, ReplicaSetRef: &replicaSetID, Generation: models.OmSecretCurrent},
			"operation-bound": {
				Purpose: "setting", Discriminator: new(backupCredentialsKey), ClusterID: &clusterID, OperationID: &opID,
				Generation: models.OmSecretPending,
			},
			"replica-set-bound": {
				Purpose: "setting", Discriminator: new(backupCredentialsKey), ClusterID: &clusterID, ReplicaSetRef: &replicaSetID,
				Generation: models.OmSecretCurrent,
			},
		}
		for name, secret := range foreign {
			t.Run(name, func(t *testing.T) {
				secret.Payload = models.OmSecretPayload(keys)
				require.NoError(t, models.CreateOmSecret(db.Querier, secret))
				_, err := readBackupStorageCredentials(db.Querier, reg, clusterTarget, secret.ID)
				require.EqualError(t, err, "failed to read the typed storage keys: secret "+secret.ID+
					" is not the backup.storage.credentials setting of this scope")
			})
		}

		t.Run("another project's keys", func(t *testing.T) {
			_, err := readBackupStorageCredentials(db.Querier, reg, models.ProjectSettingTarget(projectB), idA)
			require.EqualError(t, err, "failed to read the typed storage keys: secret "+idA+
				" is not the backup.storage.credentials setting of this scope")
		})

		creds, err := readBackupStorageCredentials(db.Querier, reg, clusterTarget, clusterKeys)
		require.NoError(t, err)
		assert.Equal(t, exampleSecretAccessKey, creds.keyValues().secretAccessKey, "the scope's own keys still read")
	})
}

func TestStorageKeysNeverPrint(t *testing.T) {
	keys := newBackupStorageCredentials(exampleAccessKeyID, exampleSecretAccessKey).keyValues()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		printed := fmt.Sprintf(verb, keys)
		assert.NotContains(t, printed, exampleAccessKeyID, verb)
		assert.NotContains(t, printed, exampleSecretAccessKey, verb)
	}
	assert.Equal(t, redactedCredentials, keys.String())
	assert.Equal(t, redactedCredentials, keys.GoString())
	assert.Equal(t, redactedCredentials, fmt.Sprint(&keys))
}

// quote returns s as a JSON string.
func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

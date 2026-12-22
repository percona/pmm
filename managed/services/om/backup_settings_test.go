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
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	assert.NoError(t, validateBackupCredentials(json.RawMessage(keys(exampleAccessKeyID, strings.Repeat("é", 256)))),
		"the secret's limit counts characters")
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
	assert.Equal(t, []string{backupAllowedKey, backupEnabledKey, backupStorageKey}, closed.Keys())
	assert.False(t, typedKeysOpen(closed))

	open := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(open, true))
	assert.Equal(t, []string{backupAllowedKey, backupEnabledKey, backupStorageKey, backupCredentialsKey}, open.Keys())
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

// quote returns s as a JSON string.
func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

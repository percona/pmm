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
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	goversion "github.com/hashicorp/go-version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pbmRenderVector is one test vector of testdata/pbm_config: a stored storage, the values around it, and the document
// and secret references it renders or the error it is refused with.
type pbmRenderVector struct {
	Name                string          `json:"name"`
	Storage             json.RawMessage `json:"storage"`
	CredentialsSecretID string          `json:"credentials_secret_id"`
	Vars                pbmPathVars     `json:"vars"`
	PbmVersion          string          `json:"pbm_version"`
	Document            json.RawMessage `json:"document"`
	Secrets             []pbmSecretRef  `json:"secrets"`
	Error               string          `json:"error"`
}

// input decodes the vector's storage the way the resolver reads a stored row, without validating it.
func (v pbmRenderVector) input(t *testing.T) pbmRenderInput {
	t.Helper()
	var storage backupStorage
	require.NoError(t, json.Unmarshal(v.Storage, &storage))
	return pbmRenderInput{Storage: storage, CredentialsSecretID: v.CredentialsSecretID, Vars: v.Vars, PbmVersion: v.PbmVersion}
}

// pbmVectors reads every vector of one testdata file.
func pbmVectors(t *testing.T, file string) []pbmRenderVector {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "pbm_config", file))
	require.NoError(t, err)
	var vectors []pbmRenderVector
	require.NoError(t, json.Unmarshal(raw, &vectors))
	require.NotEmpty(t, vectors)
	return vectors
}

func TestRenderPbmConfigVectors(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "pbm_config", "*.json"))
	require.NoError(t, err)
	require.Len(t, files, 6)
	for _, file := range files {
		for _, vector := range pbmVectors(t, filepath.Base(file)) {
			t.Run(vector.Name, func(t *testing.T) {
				rendered, err := renderPbmConfig(vector.input(t))
				if vector.Error != "" {
					require.EqualError(t, err, vector.Error)
					assert.NotContains(t, err.Error(), "canary")
					return
				}
				require.NoError(t, err)
				document, err := json.Marshal(rendered.Document)
				require.NoError(t, err)
				assert.JSONEq(t, string(vector.Document), string(document))
				refs := make([]pbmSecretRef, 0, len(rendered.Refs))
				for _, ref := range rendered.Refs {
					refs = append(refs, pbmSecretRef{Path: ref.Path, SecretID: ref.SecretID})
				}
				assert.Equal(t, vector.Secrets, refs)
				assert.True(t, slices.IsSorted(rendered.Catalogue))
				assert.NotContains(t, string(document), pbmMaskedValue, "the document carries no placeholder for a key")
			})
		}
	}
}

func TestRenderPbmConfigReferencesTheKeyFields(t *testing.T) {
	rendered, err := renderPbmConfig(pbmVectors(t, "v3_s3_compatible_pmm.json")[0].input(t))
	require.NoError(t, err)
	require.Len(t, rendered.Refs, 2)
	assert.Equal(t, "access_key_id", rendered.Refs[0].Field)
	assert.Equal(t, "secret_access_key", rendered.Refs[1].Field)
	assert.Equal(t, []string{
		"backup.oplogSpanMin", "pitr.enabled", "storage.s3.bucket", "storage.s3.credentials.access-key-id",
		"storage.s3.credentials.secret-access-key", "storage.s3.endpointUrl", "storage.s3.forcePathStyle",
		"storage.s3.prefix", "storage.s3.region", "storage.type",
	}, rendered.Catalogue)
}

func TestExpandPathTemplate(t *testing.T) {
	vars := pbmPathVars{ProjectID: "p1", ClusterID: "c1", ReplSet: "rs0", ClusterName: "orders", ProjectName: "billing"}
	for template, want := range map[string]string{
		"{project_id}/{cluster_id}":           "p1/c1",
		"backups/{project_name}-{replset}":    "backups/billing-rs0",
		"{cluster_name}.{replset}/daily":      "orders.rs0/daily",
		"literal":                             "literal",
		"{project_name}/{cluster_name}/x.y_z": "billing/orders/x.y_z",
	} {
		got, err := expandPathTemplate(template, vars)
		require.NoError(t, err)
		assert.Equal(t, want, got, template)
	}
	for name, tc := range map[string]struct {
		vars     pbmPathVars
		template string
		variable string
	}{
		"a slash":          {vars: pbmPathVars{ClusterID: "c1", ClusterName: "a/b"}, template: "{cluster_name}", variable: "cluster_name"},
		"an empty value":   {vars: pbmPathVars{ClusterID: "c1"}, template: "x/{project_name}", variable: "project_name"},
		"a lone dot":       {vars: pbmPathVars{ClusterID: "c1", ClusterName: "."}, template: "{cluster_name}", variable: "cluster_name"},
		"two dots joined":  {vars: pbmPathVars{ClusterID: "c1", ReplSet: ".", ClusterName: "."}, template: "{replset}{cluster_name}", variable: "replset"},
		"a unicode letter": {vars: pbmPathVars{ClusterID: "c1", ProjectName: "zażółć"}, template: "{project_name}", variable: "project_name"},
	} {
		_, err := expandPathTemplate(tc.template, tc.vars)
		require.EqualError(t, err, "the storage path of cluster c1 cannot be built: {"+tc.variable+"} holds characters a path cannot carry", name)
	}
	_, err := expandPathTemplate("{cluster_name", vars)
	require.EqualError(t, err, "path_template has a variable without its closing brace")
}

func TestPbmConfigVersionHoldsNoValue(t *testing.T) {
	vector := pbmVectors(t, "v3_s3_compatible_pmm.json")[0]
	rendered, err := renderPbmConfig(vector.input(t))
	require.NoError(t, err)
	version, err := rendered.version()
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(version, pbmConfigVersionPrefix))

	filled := make([]string, 0, 2)
	for _, keys := range [][2]string{{"AKIAFIRST", "first-secret"}, {"AKIASECOND", "second-secret"}} {
		document, err := fillPbmConfigDocument(rendered, func(string) (backupStorageCredentials, error) {
			return newBackupStorageCredentials(keys[0], keys[1]), nil
		})
		require.NoError(t, err)
		filled = append(filled, document)
		again, err := rendered.version()
		require.NoError(t, err)
		assert.Equal(t, version, again, "two payloads under one secret id give one version")
		assert.NotContains(t, version, keys[0])
	}
	assert.NotEqual(t, filled[0], filled[1])

	other := vector.input(t)
	other.CredentialsSecretID = "44444444-4444-4444-8444-444444444444"
	rotated, err := renderPbmConfig(other)
	require.NoError(t, err)
	rotatedVersion, err := rotated.version()
	require.NoError(t, err)
	assert.NotEqual(t, version, rotatedVersion, "a new secret id gives a new version")

	host, err := renderPbmConfig(pbmVectors(t, "v2_s3_compatible_host.json")[0].input(t))
	require.NoError(t, err)
	hostVersion, err := host.version()
	require.NoError(t, err)
	assert.NotEqual(t, version, hostVersion)
}

func TestPbmRenderKeepsKeyValuesOut(t *testing.T) {
	t.Parallel()
	document := func(keys bool) map[string]any {
		s3 := map[string]any{"bucket": "pmm", "prefix": "p/c", "region": "us-east-1"}
		if keys {
			s3["credentials"] = map[string]any{
				"secret-access-key": exampleSecretAccessKey, "session-token": exampleSecretAccessKey, "uncatalogued": exampleAccessKeyID,
			}
			s3["serverSideEncryption"] = map[string]any{"sseCustomerKey": exampleSecretAccessKey}
		}
		return map[string]any{"storage": map[string]any{"type": "s3", "s3": s3}, "pitr": map[string]any{"enabled": false}}
	}
	target := goversion.Must(goversion.NewVersion(pbmOldestConfigured))
	_, err := pbmCheckCatalogue(document(true), nil, target, pbmOldestConfigured)
	require.Error(t, err)
	assert.Regexp(t, `^PBM key storage\.s3\.(credentials\.(secret-access-key|session-token)|serverSideEncryption\.sseCustomerKey) `+
		`is a storage key and renders only as a reference$`, err.Error())

	withKey, err := pbmRendered{Document: document(true)}.version()
	require.NoError(t, err)
	without, err := pbmRendered{Document: document(false)}.version()
	require.NoError(t, err)
	assert.Equal(t, without, withKey, "a key value in the document never reaches the version")
	assert.Equal(t, document(false), pbmPublicDocument(document(true), ""))
}

func TestFillPbmConfigDocument(t *testing.T) {
	rendered, err := renderPbmConfig(pbmVectors(t, "v3_s3_compatible_pmm.json")[0].input(t))
	require.NoError(t, err)
	before, err := json.Marshal(rendered.Document)
	require.NoError(t, err)
	t.Run("the keys fill their references", func(t *testing.T) {
		reads := 0
		document, err := fillPbmConfigDocument(rendered, func(secretID string) (backupStorageCredentials, error) {
			reads++
			assert.Equal(t, rendered.Refs[0].SecretID, secretID)
			return newBackupStorageCredentials(exampleAccessKeyID, exampleSecretAccessKey), nil
		})
		require.NoError(t, err)
		assert.Equal(t, 1, reads, "one secret is read once")
		var filled map[string]any
		require.NoError(t, json.Unmarshal([]byte(document), &filled))
		assert.Equal(t, map[string]any{"access-key-id": exampleAccessKeyID, "secret-access-key": exampleSecretAccessKey},
			pbmLeaf(filled, "storage.s3.credentials"))
		assert.InDelta(t, float64(pbmBackupOplogSpanMin), pbmLeaf(filled, "backup.oplogSpanMin"), 0)
		after, err := json.Marshal(rendered.Document)
		require.NoError(t, err)
		assert.Equal(t, before, after, "the render keeps no key")
	})

	t.Run("V7 a stored key equal to the mask is refused", func(t *testing.T) {
		for _, keys := range [][2]string{{pbmMaskedValue, exampleSecretAccessKey}, {exampleAccessKeyID, pbmMaskedValue}} {
			_, err := fillPbmConfigDocument(rendered, func(string) (backupStorageCredentials, error) {
				return newBackupStorageCredentials(keys[0], keys[1]), nil
			})
			require.ErrorIs(t, err, errMaskedValue)
			require.EqualError(t, err, "the configuration holds a masked value")
		}
	})

	t.Run("a mask anywhere in the document is refused", func(t *testing.T) {
		masked := rendered
		masked.Document = map[string]any{"storage": map[string]any{"s3": map[string]any{"bucket": pbmMaskedValue}}}
		masked.Refs = nil
		_, err := fillPbmConfigDocument(masked, func(string) (backupStorageCredentials, error) {
			return backupStorageCredentials{}, errors.New("no read expected")
		})
		require.ErrorIs(t, err, errMaskedValue)
	})

	t.Run("a read error passes through", func(t *testing.T) {
		_, err := fillPbmConfigDocument(rendered, func(string) (backupStorageCredentials, error) {
			return backupStorageCredentials{}, errStoredKeysClosed
		})
		require.ErrorIs(t, err, errStoredKeysClosed)
	})

	t.Run("keys without a value are refused", func(t *testing.T) {
		_, err := fillPbmConfigDocument(rendered, func(string) (backupStorageCredentials, error) {
			return backupStorageCredentials{}, nil
		})
		require.EqualError(t, err, "the typed storage keys have no access_key_id")
	})

	t.Run("a document without references is the render", func(t *testing.T) {
		host, err := renderPbmConfig(pbmVectors(t, "v2_s3_compatible_host.json")[0].input(t))
		require.NoError(t, err)
		document, err := fillPbmConfigDocument(host, func(string) (backupStorageCredentials, error) {
			return backupStorageCredentials{}, errors.New("no read expected")
		})
		require.NoError(t, err)
		assert.JSONEq(t, string(pbmVectors(t, "v2_s3_compatible_host.json")[0].Document), document)
	})
}

// The scan's lists as om_inventory's probe keeps them (PBM_CONFIG_KEEP, PBM_CONFIG_KEEP_COMMON, PBM_CONFIG_SECRETS);
// pmm-extensions pins the catalogue the other way, and both copies change together.
var (
	scanPbmConfigKeep = map[string][]string{
		"s3": {
			"region", "endpointUrl", "forcePathStyle", "bucket", "prefix", "maxUploadParts", "storageClass",
			"insecureSkipTLSVerify", "serverSideEncryption.sseAlgorithm",
		},
		"azure":      {"account", "container", "prefix", "endpointUrl"},
		"gcs":        {"bucket", "prefix", "chunkSize"},
		"filesystem": {"path"},
		"oci":        {"region", "endpointUrl", "bucket", "prefix", "namespace", "compartmentId"},
	}
	scanPbmConfigKeepCommon = []string{
		"pitr.enabled", "pitr.oplogSpanMin", "pitr.compression", "pitr.compressionLevel", "backup.oplogSpanMin",
		"backup.compression", "backup.compressionLevel", "restore.batchSize", "restore.numInsertionWorkers",
		"restore.numDownloadWorkers", "lifecycle.enabled", "lifecycle.purgeFailed", "lifecycle.dailyRetention",
		"lifecycle.weeklyRetention", "lifecycle.monthlyRetention",
	}
	scanPbmConfigSecrets = map[string][]string{
		"s3": {
			"credentials.access-key-id", "credentials.secret-access-key", "credentials.session-token",
			"serverSideEncryption.sseCustomerKey",
		},
		"azure": {"credentials.key"},
		"gcs":   {"credentials.privateKey", "credentials.HMACAccessKey", "credentials.HMACSecret"},
		"oci":   {"privateKey", "privateKeyPassphrase", "sseCustomerKey"},
	}
)

func TestPbmCatalogueSurvivesTheScan(t *testing.T) {
	for key := range pbmCatalogue {
		if key == "storage.type" {
			continue
		}
		storageType, field, isStorage := strings.Cut(strings.TrimPrefix(key, "storage."), ".")
		switch {
		case pbmSecretKey(key):
			require.True(t, strings.HasPrefix(key, "storage."), key)
			assert.Contains(t, scanPbmConfigSecrets[storageType], field, "a rendered secret key is reported as set or not set: %s", key)
		case strings.HasPrefix(key, "storage.") && isStorage:
			assert.Contains(t, scanPbmConfigKeep[storageType], field, "a rendered storage key survives the scan: %s", key)
		default:
			assert.Contains(t, scanPbmConfigKeepCommon, key, "a rendered key survives the scan: %s", key)
		}
	}
	for storageType, secrets := range pbmConfigSecrets {
		assert.ElementsMatch(t, scanPbmConfigSecrets[storageType], secrets, storageType)
	}
	for key := range pbmKeyFields {
		assert.True(t, pbmSecretKey(key), key)
	}
}

// pbmObservedConfig is a reduced PBM 2.17.0 configuration as a scan stores it after PMM applied V2, with the keys
// PBM fills by default.
const pbmObservedConfig = `{
  "storage": {
    "type": "s3",
    "fields": {
      "region": "us-east-1", "endpointUrl": "http://psmdb-s3:9000", "forcePathStyle": true, "bucket": "om-bk3",
      "prefix": "11111111-1111-4111-8111-111111111111/22222222-2222-4222-8222-222222222222",
      "maxUploadParts": 10000, "storageClass": "STANDARD", "insecureSkipTLSVerify": false
    },
    "secrets": {
      "credentials.access-key-id": "not_set", "credentials.secret-access-key": "not_set",
      "credentials.session-token": "not_set", "serverSideEncryption.sseCustomerKey": "not_reported"
    }
  },
  "pitr.enabled": false, "pitr.compression": "s2", "backup.oplogSpanMin": 1440, "backup.compression": "s2",
  "lifecycle.enabled": false, "lifecycle.purgeFailed": false, "lifecycle.dailyRetention": 0
}`

func TestPbmObservedDigest(t *testing.T) {
	host, err := renderPbmConfig(pbmVectors(t, "v2_s3_compatible_host.json")[0].input(t))
	require.NoError(t, err)
	observable, err := host.observable()
	require.NoError(t, err)
	observed := func(t *testing.T, change func(reduced map[string]any)) string {
		t.Helper()
		var reduced map[string]any
		require.NoError(t, json.Unmarshal([]byte(pbmObservedConfig), &reduced))
		if change != nil {
			change(reduced)
		}
		digest, err := pbmObservedDigest(host.Catalogue, reduced)
		require.NoError(t, err)
		return digest
	}
	storage := func(reduced map[string]any, part string) map[string]any {
		return reduced["storage"].(map[string]any)[part].(map[string]any)
	}

	assert.Equal(t, observable, observed(t, nil), "keys PBM fills by default do not count")
	assert.Equal(t, observable, observed(t, func(r map[string]any) { storage(r, "fields")["storageClass"] = "GLACIER" }),
		"a key PMM does not render is a blind spot")
	for name, change := range map[string]func(map[string]any){
		"another bucket":         func(r map[string]any) { storage(r, "fields")["bucket"] = "other" },
		"no prefix":              func(r map[string]any) { delete(storage(r, "fields"), "prefix") },
		"PITR on":                func(r map[string]any) { r["pitr.enabled"] = true },
		"another oplog span":     func(r map[string]any) { r["backup.oplogSpanMin"] = float64(0) },
		"keys set on the hosts":  func(r map[string]any) { storage(r, "secrets")["credentials.access-key-id"] = pbmSecretSet },
		"another storage type":   func(r map[string]any) { r["storage"].(map[string]any)["type"] = "filesystem" },
		"no storage reported":    func(r map[string]any) { delete(r, "storage") },
		"a session token is set": func(r map[string]any) { storage(r, "secrets")["credentials.session-token"] = pbmSecretSet },
	} {
		assert.NotEqual(t, observable, observed(t, change), name)
	}

	typed, err := renderPbmConfig(pbmVectors(t, "v3_s3_compatible_pmm.json")[0].input(t))
	require.NoError(t, err)
	typedObservable, err := typed.observable()
	require.NoError(t, err)
	var reduced map[string]any
	require.NoError(t, json.Unmarshal([]byte(pbmObservedConfig), &reduced))
	storage(reduced, "secrets")["credentials.access-key-id"] = pbmSecretSet
	storage(reduced, "secrets")["credentials.secret-access-key"] = pbmSecretSet
	typedObserved, err := pbmObservedDigest(typed.Catalogue, reduced)
	require.NoError(t, err)
	assert.Equal(t, typedObservable, typedObserved, "keys PMM wrote read back as set")
	assert.NotEqual(t, observable, typedObservable)
}

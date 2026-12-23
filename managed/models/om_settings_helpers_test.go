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

package models_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func intValidate(v json.RawMessage) error {
	var n int
	return json.Unmarshal(v, &n)
}

func settingsRegistry(t *testing.T) *models.OmSettingsRegistry {
	t.Helper()
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "retention_days", Default: json.RawMessage(`7`), Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster}, Validate: intValidate}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "telemetry", Default: json.RawMessage(`true`), Scopes: []models.OmSettingScope{models.OmSettingGlobal}}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "api_token", Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster}, Secret: true}))
	return reg
}

func effective(settings []models.OmEffectiveSetting, key string) models.OmEffectiveSetting {
	for _, s := range settings {
		if s.Key == key {
			return s
		}
	}
	return models.OmEffectiveSetting{}
}

func TestOmSettingsResolution(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)
	clusterID := newCluster(t, db.Querier)

	g, err := models.GetOmSettings(db.Querier, reg, models.GlobalSettingTarget())
	require.NoError(t, err)
	ret := effective(g, "retention_days")
	assert.Equal(t, models.OmSettingSourceDefault, ret.Source)
	assert.JSONEq(t, `7`, string(ret.Value))
	assert.False(t, ret.HasOverride)

	require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"retention_days": json.RawMessage(`30`)}))
	g, err = models.GetOmSettings(db.Querier, reg, models.GlobalSettingTarget())
	require.NoError(t, err)
	ret = effective(g, "retention_days")
	assert.Equal(t, models.OmSettingSourceGlobal, ret.Source)
	assert.JSONEq(t, `30`, string(ret.Value))
	assert.True(t, ret.HasOverride)

	require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.ClusterSettingTarget(clusterID), nil, "admin", map[string]json.RawMessage{"retention_days": json.RawMessage(`90`)}))
	c, err := models.GetOmSettings(db.Querier, reg, models.ClusterSettingTarget(clusterID))
	require.NoError(t, err)
	ret = effective(c, "retention_days")
	assert.Equal(t, models.OmSettingSourceCluster, ret.Source)
	assert.JSONEq(t, `90`, string(ret.Value))

	t.Run("cluster inherits the global value when it has no override", func(t *testing.T) {
		other := newCluster(t, db.Querier)
		c, err := models.GetOmSettings(db.Querier, reg, models.ClusterSettingTarget(other))
		require.NoError(t, err)
		assert.Equal(t, models.OmSettingSourceGlobal, effective(c, "retention_days").Source)
	})
}

func TestOmSettingsValidation(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)
	clusterID := newCluster(t, db.Querier)

	t.Run("unknown key is refused", func(t *testing.T) {
		err := models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"nope": json.RawMessage(`1`)})
		require.Error(t, err)
	})
	t.Run("invalid value is refused", func(t *testing.T) {
		err := models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"retention_days": json.RawMessage(`"not-an-int"`)})
		require.Error(t, err)
	})
	t.Run("a global-only key rejects a cluster override", func(t *testing.T) {
		err := models.UpdateOmSettings(t.Context(), db, reg, models.ClusterSettingTarget(clusterID), nil, "admin", map[string]json.RawMessage{"telemetry": json.RawMessage(`false`)})
		require.Error(t, err)
	})
	t.Run("empty batch is refused", func(t *testing.T) {
		err := models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{})
		require.Error(t, err)
	})
}

func TestOmSettingsSecret(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)

	const token = "tok-s3cret-xyz"
	require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"` + token + `"`)}))

	g, err := models.GetOmSettings(db.Querier, reg, models.GlobalSettingTarget())
	require.NoError(t, err)
	tok := effective(g, "api_token")
	assert.True(t, tok.Secret)
	assert.True(t, tok.IsSet)
	assert.Equal(t, models.OmSettingSourceGlobal, tok.Source)
	assert.Nil(t, tok.Value)

	var payload, settingValue string
	require.NoError(t, db.QueryRow("SELECT payload FROM om_secrets WHERE purpose = 'setting' AND discriminator = 'api_token' AND generation = 'current'").Scan(&payload))
	assert.NotContains(t, payload, token)
	require.NoError(t, db.QueryRow("SELECT value::text FROM om_settings WHERE key = 'api_token' AND cluster_id IS NULL").Scan(&settingValue))
	assert.Contains(t, settingValue, "secret_id")
	assert.NotContains(t, settingValue, token)

	t.Run("a second write deletes the old secret", func(t *testing.T) {
		var oldID string
		require.NoError(t, db.QueryRow("SELECT id FROM om_secrets WHERE purpose = 'setting' AND discriminator = 'api_token' AND cluster_id IS NULL").Scan(&oldID))
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"tok-rotated"`)}))
		assert.Equal(t, 1, apiTokenSecretRows(t, db.Querier, "cluster_id IS NULL AND project_id IS NULL"))
		var left int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE id = $1", oldID).Scan(&left))
		assert.Equal(t, 0, left)
	})

	t.Run("a secret whose stored row is gone reads unset", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, target, nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"tok-gone"`)}))
		_, err := db.Exec("DELETE FROM om_secrets WHERE cluster_id = $1", clusterID)
		require.NoError(t, err)

		tok := effective(mustGet(t, db.Querier, reg, target), "api_token")
		assert.Equal(t, models.OmSettingSourceCluster, tok.Source)
		assert.True(t, tok.HasOverride)
		assert.False(t, tok.IsSet)
		assert.Nil(t, tok.Value)
	})

	t.Run("a cluster rotation keeps one row and removing the override deletes it", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		for _, tok := range []string{"tok-c1", "tok-c2"} {
			require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, target, nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"` + tok + `"`)}))
		}
		assert.Equal(t, 1, apiTokenSecretRows(t, db.Querier, "cluster_id = $1", clusterID))

		removed, err := models.DeleteOmSettingOverride(t.Context(), db, reg, target, "admin", nil, "api_token")
		require.NoError(t, err)
		assert.True(t, removed)
		assert.Equal(t, 0, apiTokenSecretRows(t, db.Querier, "cluster_id = $1", clusterID))
		assert.Equal(t, 1, apiTokenSecretRows(t, db.Querier, "cluster_id IS NULL AND project_id IS NULL"))
	})
}

// apiTokenSecretRows counts the api_token setting secrets of every generation matching where.
func apiTokenSecretRows(t *testing.T, q *reform.Querier, where string, args ...any) int {
	t.Helper()
	var n int
	query := "SELECT count(*) FROM om_secrets WHERE purpose = 'setting' AND discriminator = 'api_token' AND " + where
	require.NoError(t, q.QueryRow(query, args...).Scan(&n))
	return n
}

func TestOmSettingsChangeAudit(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)

	require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"tok-audit"`)}))

	ops, err := db.SelectAllFrom(models.OmOperationTable, "WHERE kind = $1", "settings_change")
	require.NoError(t, err)
	require.Len(t, ops, 1)
	op := ops[0].(*models.OmOperation)
	assert.Equal(t, models.OmOperationSucceeded, op.Status)
	assert.NotContains(t, string(op.Params), "tok-audit")
	assert.Contains(t, string(op.Params), "update")

	t.Run("deleting an absent override records nothing", func(t *testing.T) {
		before := countOps(t, db.Querier)
		removed, err := models.DeleteOmSettingOverride(t.Context(), db, reg, models.GlobalSettingTarget(), "admin", nil, "retention_days")
		require.NoError(t, err)
		assert.False(t, removed)
		assert.Equal(t, before, countOps(t, db.Querier))
	})

	t.Run("deleting a present override records one change", func(t *testing.T) {
		before := countOps(t, db.Querier)
		removed, err := models.DeleteOmSettingOverride(t.Context(), db, reg, models.GlobalSettingTarget(), "admin", nil, "api_token")
		require.NoError(t, err)
		assert.True(t, removed)
		assert.Equal(t, before+1, countOps(t, db.Querier))
	})
}

func countOps(t *testing.T, q *reform.Querier) int {
	t.Helper()
	var n int
	require.NoError(t, q.QueryRow("SELECT count(*) FROM om_operations WHERE kind = 'settings_change'").Scan(&n))
	return n
}

func mustGet(t *testing.T, q *reform.Querier, reg *models.OmSettingsRegistry, target models.OmSettingTarget) []models.OmEffectiveSetting {
	t.Helper()
	s, err := models.GetOmSettings(q, reg, target)
	require.NoError(t, err)
	return s
}

func TestOmSettingsProjectScope(t *testing.T) {
	db := omTestDB(t)
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "lag", Default: json.RawMessage(`5`), Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject, models.OmSettingCluster}, Validate: intValidate}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "repo", Default: json.RawMessage(`"base"`), Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject}}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "probe", Default: json.RawMessage(`1`), Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster}, Validate: intValidate}))

	proj, err := models.CreateOmProject(db.Querier, "P", nil)
	require.NoError(t, err)
	cl := &models.OmCluster{ID: uuid.New().String(), Name: "rs", Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: models.OmClusterInstalling, CreatedBy: "t"}
	require.NoError(t, models.CreateOmCluster(db.Querier, cl, proj.ID))
	clusterTarget := models.ClusterSettingTarget(cl.ID)
	projTarget := models.ProjectSettingTarget(proj.ID)

	t.Run("cluster over project over global", func(t *testing.T) {
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "a", map[string]json.RawMessage{"lag": json.RawMessage(`10`)}))
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, projTarget, nil, "a", map[string]json.RawMessage{"lag": json.RawMessage(`20`)}))

		got := effective(mustGet(t, db.Querier, reg, clusterTarget), "lag")
		assert.Equal(t, models.OmSettingSourceProject, got.Source)
		assert.JSONEq(t, `20`, string(got.Value))
		assert.Equal(t, models.OmSettingSourceProject, effective(mustGet(t, db.Querier, reg, projTarget), "lag").Source)

		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, clusterTarget, nil, "a", map[string]json.RawMessage{"lag": json.RawMessage(`30`)}))
		got = effective(mustGet(t, db.Querier, reg, clusterTarget), "lag")
		assert.Equal(t, models.OmSettingSourceCluster, got.Source)
		assert.JSONEq(t, `30`, string(got.Value))
	})

	t.Run("two projects set the same key independently", func(t *testing.T) {
		p2, err := models.CreateOmProject(db.Querier, "P2", nil)
		require.NoError(t, err)
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.ProjectSettingTarget(p2.ID), nil, "a", map[string]json.RawMessage{"repo": json.RawMessage(`"p2repo"`)}))
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, projTarget, nil, "a", map[string]json.RawMessage{"repo": json.RawMessage(`"prepo"`)}))
		assert.JSONEq(t, `"prepo"`, string(effective(mustGet(t, db.Querier, reg, projTarget), "repo").Value))
		assert.JSONEq(t, `"p2repo"`, string(effective(mustGet(t, db.Querier, reg, models.ProjectSettingTarget(p2.ID)), "repo").Value))
	})

	t.Run("global and project coexist for the same key", func(t *testing.T) {
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.GlobalSettingTarget(), nil, "a", map[string]json.RawMessage{"repo": json.RawMessage(`"globalrepo"`)}))
		assert.JSONEq(t, `"globalrepo"`, string(effective(mustGet(t, db.Querier, reg, models.GlobalSettingTarget()), "repo").Value))
		assert.JSONEq(t, `"prepo"`, string(effective(mustGet(t, db.Querier, reg, projTarget), "repo").Value))
	})

	t.Run("a project value is ignored for a cluster-only key", func(t *testing.T) {
		require.NoError(t, db.Insert(&models.OmSetting{Key: "probe", ProjectID: &proj.ID, Value: []byte(`99`), UpdatedBy: "x"}))
		got := effective(mustGet(t, db.Querier, reg, clusterTarget), "probe")
		assert.Equal(t, models.OmSettingSourceDefault, got.Source)
	})

	t.Run("num_nonnulls check rejects both cluster and project", func(t *testing.T) {
		err := db.Insert(&models.OmSetting{Key: "lag", ClusterID: &cl.ID, ProjectID: &proj.ID, Value: []byte(`1`), UpdatedBy: "x"})
		require.Error(t, err)
	})
}

func TestOmSettingsProjectSecret(t *testing.T) {
	db := omTestDB(t)
	reg := models.NewOmSettingsRegistry()
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "api_token", Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject}, Secret: true}))

	p1, err := models.CreateOmProject(db.Querier, "P1", nil)
	require.NoError(t, err)
	p2, err := models.CreateOmProject(db.Querier, "P2", nil)
	require.NoError(t, err)

	write := func(target models.OmSettingTarget, tok string) {
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, target, nil, "a", map[string]json.RawMessage{"api_token": json.RawMessage(`"` + tok + `"`)}))
	}
	currentCount := func(where string, args ...any) int {
		var n int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose='setting' AND discriminator='api_token' AND generation='current' AND "+where, args...).Scan(&n))
		return n
	}

	write(models.ProjectSettingTarget(p1.ID), "p1tok")
	write(models.ProjectSettingTarget(p2.ID), "p2tok")
	write(models.GlobalSettingTarget(), "gtok")

	assert.Equal(t, 1, currentCount("project_id = $1", p1.ID))
	assert.Equal(t, 1, currentCount("project_id = $1", p2.ID))
	assert.Equal(t, 1, currentCount("cluster_id IS NULL AND project_id IS NULL"))

	write(models.ProjectSettingTarget(p1.ID), "p1tok2")
	assert.Equal(t, 1, currentCount("project_id = $1", p1.ID))
	assert.Equal(t, 1, apiTokenSecretRows(t, db.Querier, "project_id = $1", p1.ID))
	assert.Equal(t, 1, currentCount("project_id = $1", p2.ID))
	assert.Equal(t, 1, currentCount("cluster_id IS NULL AND project_id IS NULL"))

	got := effective(mustGet(t, db.Querier, reg, models.ProjectSettingTarget(p1.ID)), "api_token")
	assert.True(t, got.Secret)
	assert.True(t, got.IsSet)
	assert.Equal(t, models.OmSettingSourceProject, got.Source)
	assert.Nil(t, got.Value)
}

func TestOmSettingsConvergingKeys(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)
	scopes := []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster}
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "storage", Scopes: scopes, ConvergesOntoHosts: true, Validate: intValidate}))
	require.NoError(t, reg.Register(models.OmSettingDef{Key: "storage_keys", Scopes: scopes, ConvergesOntoHosts: true, Secret: true}))
	clusterID := newCluster(t, db.Querier)
	target := models.ClusterSettingTarget(clusterID)
	applyChange := func(change models.OmSettingsChange) error {
		return db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return models.ApplyOmSettingsChange(tx, reg, target, nil, "admin", change)
		})
	}
	apply := func(values map[string]json.RawMessage, removals ...string) error {
		return applyChange(models.OmSettingsChange{Values: values, Removals: removals})
	}
	lastParams := func(t *testing.T) map[string]any {
		t.Helper()
		var raw []byte
		require.NoError(t, db.QueryRow("SELECT params FROM om_operations WHERE kind = 'settings_change' ORDER BY created_at DESC, id LIMIT 1").Scan(&raw))
		var params map[string]any
		require.NoError(t, json.Unmarshal(raw, &params))
		return params
	}

	t.Run("the generic writes refuse a marked key", func(t *testing.T) {
		before := countOps(t, db.Querier)
		err := models.UpdateOmSettings(t.Context(), db, reg, target, nil, "admin", map[string]json.RawMessage{
			"retention_days": json.RawMessage(`3`), "storage": json.RawMessage(`1`),
		})
		require.EqualError(t, err, "setting storage changes only through its operation")
		_, err = models.DeleteOmSettingOverride(t.Context(), db, reg, target, "admin", nil, "storage_keys")
		require.EqualError(t, err, "setting storage_keys changes only through its operation")
		assert.Equal(t, before, countOps(t, db.Querier))
		assert.Equal(t, models.OmSettingSourceDefault, effective(mustGet(t, db.Querier, reg, target), "retention_days").Source)
	})

	t.Run("a change writes marked keys and records one settings_change", func(t *testing.T) {
		before := countOps(t, db.Querier)
		require.NoError(t, applyChange(models.OmSettingsChange{
			Values:  map[string]json.RawMessage{"storage": json.RawMessage(`1`)},
			Secrets: map[string]models.OmSecretValue{"storage_keys": secretValue{payload: `"k1"`}},
		}))
		assert.Equal(t, before+1, countOps(t, db.Querier))
		params := lastParams(t)
		assert.Equal(t, "update", params["verb"])
		assert.Equal(t, []any{"storage", "storage_keys"}, params["keys"])
		assert.NotContains(t, params, "removed_keys")
		settings := mustGet(t, db.Querier, reg, target)
		assert.True(t, effective(settings, "storage").ConvergesOntoHosts)
		assert.False(t, effective(settings, "retention_days").ConvergesOntoHosts)
		assert.True(t, effective(settings, "storage_keys").IsSet)
	})

	t.Run("a change can set one key and remove another", func(t *testing.T) {
		require.NoError(t, apply(map[string]json.RawMessage{"storage": json.RawMessage(`2`)}, "storage_keys"))
		params := lastParams(t)
		assert.Equal(t, "update", params["verb"])
		assert.Equal(t, []any{"storage"}, params["keys"])
		assert.Equal(t, []any{"storage_keys"}, params["removed_keys"])
		var secrets int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE cluster_id = $1", clusterID).Scan(&secrets))
		assert.Equal(t, 0, secrets)
		assert.False(t, effective(mustGet(t, db.Querier, reg, target), "storage_keys").IsSet)
	})

	t.Run("removals alone record a delete, and nothing to remove records nothing", func(t *testing.T) {
		require.NoError(t, apply(nil, "storage"))
		params := lastParams(t)
		assert.Equal(t, "delete", params["verb"])
		assert.Equal(t, []any{"storage"}, params["keys"])

		before := countOps(t, db.Querier)
		require.NoError(t, apply(nil, "storage", "storage_keys"))
		assert.Equal(t, before, countOps(t, db.Querier))
	})

	t.Run("a value the scope already holds is skipped, and a sent secret is always written", func(t *testing.T) {
		storageWithKeys := models.OmSettingsChange{
			Values:  map[string]json.RawMessage{"storage": json.RawMessage(`7`)},
			Secrets: map[string]models.OmSecretValue{"storage_keys": secretValue{payload: `"k7"`}},
		}
		require.NoError(t, applyChange(storageWithKeys))
		var firstSecret string
		require.NoError(t, db.QueryRow("SELECT id FROM om_secrets WHERE cluster_id = $1", clusterID).Scan(&firstSecret))

		before := countOps(t, db.Querier)
		require.NoError(t, apply(map[string]json.RawMessage{"storage": json.RawMessage(` 7 `)}))
		assert.Equal(t, before, countOps(t, db.Querier), "an unchanged value records nothing")

		require.NoError(t, applyChange(storageWithKeys))
		assert.Equal(t, before+1, countOps(t, db.Querier))
		assert.Equal(t, []any{"storage_keys"}, lastParams(t)["keys"], "only the secret is written")
		var secretID string
		require.NoError(t, db.QueryRow("SELECT id FROM om_secrets WHERE cluster_id = $1", clusterID).Scan(&secretID))
		assert.NotEqual(t, firstSecret, secretID)
		require.NoError(t, apply(nil, "storage", "storage_keys"))
	})

	t.Run("a secret value is stored from its payload, and dropped keys are recorded as removed", func(t *testing.T) {
		require.NoError(t, applyChange(models.OmSettingsChange{
			Values:  map[string]json.RawMessage{"storage": json.RawMessage(`3`)},
			Secrets: map[string]models.OmSecretValue{"storage_keys": secretValue{payload: `"k3"`}},
		}))
		params := lastParams(t)
		assert.Equal(t, "update", params["verb"])
		assert.Equal(t, []any{"storage", "storage_keys"}, params["keys"])
		id, err := models.OmScopeSecretID(db.Querier, target, "storage_keys")
		require.NoError(t, err)
		secret, err := models.FindOmSecretByID(db.Querier, id)
		require.NoError(t, err)
		assert.JSONEq(t, `"k3"`, secret.Payload.Reveal())

		dropped, err := models.DropOmSettingOverride(db.Querier, target, "storage_keys")
		require.NoError(t, err)
		require.True(t, dropped)
		require.NoError(t, applyChange(models.OmSettingsChange{Dropped: []string{"storage_keys"}}))
		params = lastParams(t)
		assert.Equal(t, "delete", params["verb"])
		assert.Equal(t, []any{"storage_keys"}, params["keys"])

		require.NoError(t, applyChange(models.OmSettingsChange{Removals: []string{"storage"}, Dropped: []string{"storage_keys"}}))
		assert.Equal(t, []any{"storage", "storage_keys"}, lastParams(t)["keys"])
	})

	t.Run("a bad secret value is refused", func(t *testing.T) {
		before := countOps(t, db.Querier)
		keys := secretValue{payload: `"k"`}
		require.EqualError(t, applyChange(models.OmSettingsChange{
			Values: map[string]json.RawMessage{"storage_keys": json.RawMessage(`"k"`)},
		}), "invalid argument: setting storage_keys is secret; pass it in Secrets")
		require.EqualError(t, applyChange(models.OmSettingsChange{
			Secrets: map[string]models.OmSecretValue{"storage_keys": keys}, Removals: []string{"storage_keys"},
		}), "invalid argument: setting storage_keys is both set and removed")
		sealed := secretValue{err: errors.New("sealed")}
		require.EqualError(t, applyChange(models.OmSettingsChange{Secrets: map[string]models.OmSecretValue{"storage": sealed}}),
			"invalid argument: setting storage is not secret")
		require.EqualError(t, applyChange(models.OmSettingsChange{Secrets: map[string]models.OmSecretValue{"nope": sealed}}),
			"invalid argument: setting nope is not secret")
		require.EqualError(t, applyChange(models.OmSettingsChange{
			Secrets: map[string]models.OmSecretValue{"storage_keys": sealed},
		}), "failed to read the value of setting storage_keys: sealed")
		assert.Equal(t, before, countOps(t, db.Querier))
	})

	t.Run("a bad change is refused", func(t *testing.T) {
		before := countOps(t, db.Querier)
		require.EqualError(t, apply(nil), "invalid argument: at least one value or removal is required")
		require.EqualError(t, apply(map[string]json.RawMessage{"storage": json.RawMessage(`1`)}, "storage"),
			"invalid argument: setting storage is both set and removed")
		require.EqualError(t, apply(nil, "nope"), "settings: unknown key 'nope'")
		require.Error(t, apply(map[string]json.RawMessage{"storage": json.RawMessage(`"x"`)}))
		require.EqualError(t, apply(map[string]json.RawMessage{"telemetry": json.RawMessage(`false`)}),
			"settings: key 'telemetry' cannot be set at scope cluster")
		assert.Equal(t, before, countOps(t, db.Querier))
		assert.Equal(t, models.OmSettingSourceDefault, effective(mustGet(t, db.Querier, reg, target), "storage").Source)
	})
}

// secretValue is an OmSecretValue that returns the given payload or error.
type secretValue struct {
	payload string
	err     error
}

func (v secretValue) SecretPayload() (json.RawMessage, error) {
	return json.RawMessage(v.payload), v.err
}

func (secretValue) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "***") }

func (secretValue) MarshalJSON() ([]byte, error) { return nil, errors.New("a secret does not marshal") }

func TestFindOmSettingSecretRefusesOtherRows(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)
	write := func(target models.OmSettingTarget, tok string) string {
		t.Helper()
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, target, nil, "admin", map[string]json.RawMessage{"api_token": json.RawMessage(`"` + tok + `"`)}))
		id, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		require.NotEmpty(t, id)
		return id
	}
	// refused asserts a cluster scope neither reads id nor reports its key set when the stored reference names it.
	refused := func(t *testing.T, clusterID, id string) {
		t.Helper()
		target := models.ClusterSettingTarget(clusterID)
		_, err := models.FindOmSettingSecret(db.Querier, target, "api_token", id)
		require.EqualError(t, err, "secret "+id+" is not the api_token setting of this scope")
		_, err = db.Exec("UPDATE om_settings SET value = $1 WHERE key = 'api_token' AND cluster_id = $2", `{"secret_id":"`+id+`"}`, clusterID)
		require.NoError(t, err)
		assert.False(t, effective(mustGet(t, db.Querier, reg, target), "api_token").IsSet, "a foreign reference reads unset")
		scopeID, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		assert.Empty(t, scopeID)
	}

	t.Run("the scope's own current row is read", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		id := write(target, "tok-own")
		secret, err := models.FindOmSettingSecret(db.Querier, target, "api_token", id)
		require.NoError(t, err)
		assert.JSONEq(t, `"tok-own"`, secret.Payload.Reveal())
		assert.True(t, effective(mustGet(t, db.Querier, reg, target), "api_token").IsSet)
	})

	t.Run("a row that is not a current scope-level setting secret is refused", func(t *testing.T) {
		for name, row := range map[string]func(clusterID, rsID, opID string) string{
			"another purpose": func(clusterID, _, _ string) string {
				return "INSERT INTO om_secrets (id, purpose, cluster_id, generation, payload, created_at) " +
					"VALUES ($1, 'pbm_user', '" + clusterID + "', 'current', 'payload', now())"
			},
			"another key": func(clusterID, _, _ string) string {
				return "INSERT INTO om_secrets (id, purpose, discriminator, cluster_id, generation, payload, created_at) " +
					"VALUES ($1, 'setting', 'other_key', '" + clusterID + "', 'current', 'payload', now())"
			},
			"operation-bound": func(clusterID, _, opID string) string {
				return "INSERT INTO om_secrets (id, purpose, discriminator, cluster_id, operation_id, generation, payload, created_at) " +
					"VALUES ($1, 'setting', 'api_token', '" + clusterID + "', '" + opID + "', 'pending', 'payload', now())"
			},
			"replica-set-bound": func(clusterID, rsID, _ string) string {
				return "INSERT INTO om_secrets (id, purpose, discriminator, cluster_id, replica_set_ref, generation, payload, created_at) " +
					"VALUES ($1, 'setting', 'api_token', '" + clusterID + "', '" + rsID + "', 'current', 'payload', now())"
			},
			"retired": func(clusterID, _, _ string) string {
				return "INSERT INTO om_secrets (id, purpose, discriminator, cluster_id, generation, payload, created_at) " +
					"VALUES ($1, 'setting', 'api_token', '" + clusterID + "', 'retired', 'payload', now())"
			},
			"owned": func(clusterID, _, _ string) string {
				return "INSERT INTO om_secrets (id, purpose, discriminator, cluster_id, owner_kind, generation, payload, created_at) " +
					"VALUES ($1, 'setting', 'api_token', '" + clusterID + "', 'pbm', 'current', 'payload', now())"
			},
		} {
			t.Run(name, func(t *testing.T) {
				clusterID := newCluster(t, db.Querier)
				rsID := newReplicaSet(t, db.Querier, clusterID, uuid.NewString())
				opID := newOperation(t, db.Querier, &clusterID)
				target := models.ClusterSettingTarget(clusterID)
				write(target, "tok-"+name)
				_, err := db.Exec("DELETE FROM om_secrets WHERE cluster_id = $1 AND purpose = 'setting'", clusterID)
				require.NoError(t, err)
				id := uuid.NewString()
				_, err = db.Exec(row(clusterID, rsID, opID), id)
				require.NoError(t, err)
				refused(t, clusterID, id)
			})
		}
	})

	t.Run("another scope's row is refused", func(t *testing.T) {
		p1, err := models.CreateOmProject(db.Querier, "Find P1", nil)
		require.NoError(t, err)
		p2, err := models.CreateOmProject(db.Querier, "Find P2", nil)
		require.NoError(t, err)
		require.NoError(t, reg.Register(models.OmSettingDef{Key: "project_token", Scopes: []models.OmSettingScope{models.OmSettingProject}, Secret: true}))
		for _, p := range []*models.OmProject{p1, p2} {
			require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.ProjectSettingTarget(p.ID), nil, "admin",
				map[string]json.RawMessage{"project_token": json.RawMessage(`"tok"`)}))
		}
		p1ID, err := models.OmScopeSecretID(db.Querier, models.ProjectSettingTarget(p1.ID), "project_token")
		require.NoError(t, err)
		_, err = models.FindOmSettingSecret(db.Querier, models.ProjectSettingTarget(p2.ID), "project_token", p1ID)
		require.EqualError(t, err, "secret "+p1ID+" is not the project_token setting of this scope")
		_, err = models.FindOmSettingSecret(db.Querier, models.GlobalSettingTarget(), "project_token", p1ID)
		require.EqualError(t, err, "secret "+p1ID+" is not the project_token setting of this scope")

		_, err = db.Exec("UPDATE om_settings SET value = $1 WHERE key = 'project_token' AND project_id = $2", `{"secret_id":"`+p1ID+`"}`, p2.ID)
		require.NoError(t, err)
		assert.False(t, effective(mustGet(t, db.Querier, reg, models.ProjectSettingTarget(p2.ID)), "project_token").IsSet)
	})

	t.Run("an id that is no uuid or names no row is not found", func(t *testing.T) {
		for _, id := range []string{"", "not-a-uuid", uuid.NewString()} {
			_, err := models.FindOmSettingSecret(db.Querier, models.GlobalSettingTarget(), "api_token", id)
			require.ErrorIs(t, err, models.ErrNotFound)
		}
	})
}

func TestOmPendingSettingSecret(t *testing.T) {
	db := omTestDB(t)
	reg := settingsRegistry(t)
	require.NoError(t, reg.Register(models.OmSettingDef{
		Key: "checked_token", Scopes: []models.OmSettingScope{models.OmSettingCluster}, Secret: true,
		Validate: func(v json.RawMessage) error {
			if string(v) == `"bad"` {
				return errors.New("checked_token must not be bad")
			}
			return nil
		},
	}))
	apply := func(target models.OmSettingTarget, change models.OmSettingsChange) error {
		return db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return models.ApplyOmSettingsChange(tx, reg, target, json.RawMessage(`{"operation_id":"op"}`), "operator", change)
		})
	}
	pending := func(t *testing.T, clusterID, operationID, key, payload string) string {
		t.Helper()
		id, err := models.StoreOmPendingSettingSecret(db.Querier, reg, clusterID, operationID, key, secretValue{payload: payload})
		require.NoError(t, err)
		return id
	}

	t.Run("a pending value is invisible until its operation promotes it, keeping its id", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		opID := newOperation(t, db.Querier, &clusterID)
		require.NoError(t, apply(target, models.OmSettingsChange{Secrets: map[string]models.OmSecretValue{"api_token": secretValue{payload: `"old"`}}}))
		oldID, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)

		id := pending(t, clusterID, opID, "api_token", `"proposed"`)
		row, err := models.FindOmSecretByID(db.Querier, id)
		require.NoError(t, err)
		assert.Equal(t, models.OmSecretPending, row.Generation)
		assert.Equal(t, opID, *row.OperationID)
		assert.Equal(t, clusterID, *row.ClusterID)
		assert.Nil(t, row.ProjectID)
		_, err = models.FindOmSettingSecret(db.Querier, target, "api_token", id)
		require.EqualError(t, err, "secret "+id+" is not the api_token setting of this scope")
		current, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		assert.Equal(t, oldID, current, "the scope still holds its current value")

		before := countOps(t, db.Querier)
		require.NoError(t, apply(target, models.OmSettingsChange{
			Promoted: map[string]models.OmPendingSettingSecret{"api_token": {ID: id, OperationID: opID}},
		}))
		assert.Equal(t, before+1, countOps(t, db.Querier))
		current, err = models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		assert.Equal(t, id, current)
		row, err = models.FindOmSettingSecret(db.Querier, target, "api_token", id)
		require.NoError(t, err)
		assert.Equal(t, models.OmSecretCurrent, row.Generation)
		assert.Nil(t, row.OperationID)
		assert.NotNil(t, row.RotatedAt)
		assert.JSONEq(t, `"proposed"`, row.Payload.Reveal())
		_, err = models.FindOmSecretByID(db.Querier, oldID)
		require.ErrorIs(t, err, models.ErrNotFound, "the superseded value is deleted")
		var params []byte
		require.NoError(t, db.QueryRow("SELECT params FROM om_operations WHERE kind = 'settings_change' ORDER BY created_at DESC, id LIMIT 1").Scan(&params))
		assert.JSONEq(t, `{"verb":"update","keys":["api_token"],"scope":"cluster","cluster_id":"`+clusterID+`"}`, string(params))
	})

	t.Run("promotion refuses every row but the operation's own pending value", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		opID := newOperation(t, db.Querier, &clusterID)
		otherOp := newOperation(t, db.Querier, &clusterID)
		otherCluster := newCluster(t, db.Querier)
		otherClusterOp := newOperation(t, db.Querier, &otherCluster)
		require.NoError(t, apply(target, models.OmSettingsChange{Secrets: map[string]models.OmSecretValue{"api_token": secretValue{payload: `"old"`}}}))
		currentID, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		retired := &models.OmSecret{
			Purpose: "setting", Discriminator: new("api_token"), ClusterID: &clusterID, OperationID: &opID,
			Generation: models.OmSecretRetired, Payload: models.OmSecretPayload(`"r"`),
		}
		require.NoError(t, models.CreateOmSecret(db.Querier, retired))

		for name, tc := range map[string]struct{ id, op string }{
			"a retired value the operation holds": {id: retired.ID, op: opID},
			"another operation's value":           {id: pending(t, clusterID, otherOp, "api_token", `"p1"`), op: opID},
			"another key's value":                 {id: pending(t, clusterID, opID, "checked_token", `"p2"`), op: opID},
			"another cluster's value":             {id: pending(t, otherCluster, otherClusterOp, "api_token", `"p3"`), op: otherClusterOp},
			"the current value":                   {id: currentID, op: opID},
			"no row":                              {id: uuid.NewString(), op: opID},
			"an id that is no uuid":               {id: "not-a-uuid", op: opID},
		} {
			before := countOps(t, db.Querier)
			err := apply(target, models.OmSettingsChange{
				Promoted: map[string]models.OmPendingSettingSecret{"api_token": {ID: tc.id, OperationID: tc.op}},
			})
			require.EqualError(t, err, "pending secret "+tc.id+" is not the api_token proposal of operation "+tc.op, name)
			assert.Equal(t, before, countOps(t, db.Querier), name)
			current, err := models.OmScopeSecretID(db.Querier, target, "api_token")
			require.NoError(t, err)
			assert.Equal(t, currentID, current, "a refused promotion rolls back: %s", name)
		}
	})

	t.Run("a promotion the change cannot hold is refused", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		opID := newOperation(t, db.Querier, &clusterID)
		id := pending(t, clusterID, opID, "api_token", `"p"`)
		promoted := map[string]models.OmPendingSettingSecret{"api_token": {ID: id, OperationID: opID}}
		require.EqualError(t, apply(models.GlobalSettingTarget(), models.OmSettingsChange{Promoted: promoted}),
			"invalid argument: setting api_token is promoted at a cluster scope only")
		require.EqualError(t, apply(models.ClusterSettingTarget(clusterID), models.OmSettingsChange{
			Promoted: promoted, Secrets: map[string]models.OmSecretValue{"api_token": secretValue{payload: `"s"`}},
		}), "invalid argument: setting api_token is both sent and promoted")
		require.EqualError(t, apply(models.ClusterSettingTarget(clusterID), models.OmSettingsChange{
			Promoted: promoted, Removals: []string{"api_token"},
		}), "invalid argument: setting api_token is both set and removed")
		require.EqualError(t, apply(models.ClusterSettingTarget(clusterID), models.OmSettingsChange{
			Promoted: map[string]models.OmPendingSettingSecret{"retention_days": {ID: id, OperationID: opID}},
		}), "invalid argument: setting retention_days is not secret")
	})

	t.Run("a pending value is checked like a sent one and bound to its operation's cluster", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		opID := newOperation(t, db.Querier, &clusterID)
		_, err := models.StoreOmPendingSettingSecret(db.Querier, reg, clusterID, opID, "retention_days", secretValue{payload: `1`})
		require.EqualError(t, err, "invalid argument: setting retention_days is not secret")
		_, err = models.StoreOmPendingSettingSecret(db.Querier, reg, clusterID, opID, "checked_token", secretValue{payload: `"bad"`})
		require.EqualError(t, err, "settings: value for 'checked_token' is invalid: checked_token must not be bad")
		_, err = models.StoreOmPendingSettingSecret(db.Querier, reg, clusterID, opID, "api_token", secretValue{err: errors.New("sealed")})
		require.EqualError(t, err, "failed to read the value of setting api_token: sealed")

		otherCluster := newCluster(t, db.Querier)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, storeErr := models.StoreOmPendingSettingSecret(tx.Querier, reg, otherCluster, opID, "api_token", secretValue{payload: `"p"`})
			return storeErr
		})
		require.EqualError(t, err, "failed to insert OM secret: pq: operation "+opID+" belongs to cluster "+clusterID+
			", not "+otherCluster+" (23503)", "the row's cluster must be its operation's")
	})

	t.Run("an operation's pending values are deleted with nothing else", func(t *testing.T) {
		clusterID := newCluster(t, db.Querier)
		target := models.ClusterSettingTarget(clusterID)
		opID := newOperation(t, db.Querier, &clusterID)
		otherOp := newOperation(t, db.Querier, &clusterID)
		require.NoError(t, apply(target, models.OmSettingsChange{Secrets: map[string]models.OmSecretValue{"api_token": secretValue{payload: `"c"`}}}))
		mine := pending(t, clusterID, opID, "api_token", `"p"`)
		theirs := pending(t, clusterID, otherOp, "api_token", `"q"`)

		require.NoError(t, models.DeleteOmPendingSettingSecrets(db.Querier, opID))
		_, err := models.FindOmSecretByID(db.Querier, mine)
		require.ErrorIs(t, err, models.ErrNotFound)
		_, err = models.FindOmSecretByID(db.Querier, theirs)
		require.NoError(t, err)
		current, err := models.OmScopeSecretID(db.Querier, target, "api_token")
		require.NoError(t, err)
		assert.NotEmpty(t, current)

		removed, err := models.DropOmSettingOverride(db.Querier, target, "api_token")
		require.NoError(t, err)
		assert.True(t, removed)
		_, err = models.FindOmSecretByID(db.Querier, theirs)
		require.NoError(t, err, "dropping a scope's setting leaves the pending values operations hold")
	})
}

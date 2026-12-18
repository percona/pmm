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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestOmProjects(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	t.Run("DefaultSeeded", func(t *testing.T) {
		def, err := models.FindDefaultOmProject(q)
		require.NoError(t, err)
		assert.Equal(t, models.DefaultOmProjectID, def.ID)
		assert.Equal(t, "Default", def.Name)
		assert.True(t, def.IsDefault)
		assert.Nil(t, def.RemovedAt)

		byID, err := models.FindOmProject(q, models.DefaultOmProjectID)
		require.NoError(t, err)
		assert.Equal(t, "Default", byID.Name)
	})

	t.Run("CreateRenameList", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Production", nil)
		require.NoError(t, err)
		assert.NotEmpty(t, p.ID)
		assert.False(t, p.IsDefault)

		renamed, err := models.RenameOmProject(q, p.ID, "Prod")
		require.NoError(t, err)
		assert.Equal(t, "Prod", renamed.Name)

		projects, err := models.ListOmProjects(q)
		require.NoError(t, err)
		names := make([]string, len(projects))
		for i, pr := range projects {
			names[i] = pr.Name
		}
		assert.Contains(t, names, "Default")
		assert.Contains(t, names, "Prod")
	})

	t.Run("OneDefaultIndexRejectsSecond", func(t *testing.T) {
		err := q.Insert(&models.OmProject{Name: "second-default", IsDefault: true})
		require.Error(t, err)
	})

	t.Run("LiveNameReusableAfterTombstone", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Staging", nil)
		require.NoError(t, err)

		_, err = models.CreateOmProject(q, "Staging", nil)
		require.Error(t, err)

		require.NoError(t, models.DeleteOmProject(q, p.ID))

		p2, err := models.CreateOmProject(q, "Staging", nil)
		require.NoError(t, err)
		assert.NotEqual(t, p.ID, p2.ID)
	})

	t.Run("IsLive", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Ephemeral", nil)
		require.NoError(t, err)

		live, err := models.OmProjectIsLive(q, p.ID)
		require.NoError(t, err)
		assert.True(t, live)

		require.NoError(t, models.DeleteOmProject(q, p.ID))
		live, err = models.OmProjectIsLive(q, p.ID)
		require.NoError(t, err)
		assert.False(t, live)

		live, err = models.OmProjectIsLive(q, "00000000-0000-0000-0000-0000000000ff")
		require.NoError(t, err)
		assert.False(t, live)
	})
}

func TestDeleteOmProjectEmptyOnly(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	t.Run("Default is undeletable", func(t *testing.T) {
		require.Error(t, models.DeleteOmProject(q, models.DefaultOmProjectID))
	})

	t.Run("refused with a live cluster, allowed after the cluster is released", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Owning", nil)
		require.NoError(t, err)
		cl := &models.OmCluster{ID: uuid.New().String(), Name: "rs", Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: models.OmClusterInstalling, CreatedBy: "t"}
		require.NoError(t, models.CreateOmCluster(q, cl, p.ID))

		require.Error(t, models.DeleteOmProject(q, p.ID))

		now := time.Now()
		cl.Status = models.OmClusterRemoved
		cl.RemovedAt = &now
		require.NoError(t, q.Update(cl))

		require.NoError(t, models.DeleteOmProject(q, p.ID))
	})

	t.Run("deleting a project cleans up its settings and retires its secrets", func(t *testing.T) {
		reg := models.NewOmSettingsRegistry()
		require.NoError(t, reg.Register(models.OmSettingDef{Key: "repo", Default: json.RawMessage(`"base"`), Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject}}))
		require.NoError(t, reg.Register(models.OmSettingDef{Key: "tok", Scopes: []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject}, Secret: true}))
		p, err := models.CreateOmProject(q, "Cleanup", nil)
		require.NoError(t, err)
		require.NoError(t, models.UpdateOmSettings(t.Context(), db, reg, models.ProjectSettingTarget(p.ID), nil, "a", map[string]json.RawMessage{"repo": json.RawMessage(`"r"`), "tok": json.RawMessage(`"s"`)}))

		require.NoError(t, models.DeleteOmProject(q, p.ID))

		var settings, currentSecrets int
		require.NoError(t, q.QueryRow("SELECT count(*) FROM om_settings WHERE project_id = $1", p.ID).Scan(&settings))
		assert.Equal(t, 0, settings)
		require.NoError(t, q.QueryRow("SELECT count(*) FROM om_secrets WHERE project_id = $1 AND generation = 'current'", p.ID).Scan(&currentSecrets))
		assert.Equal(t, 0, currentSecrets)
	})

	t.Run("a blank project name is rejected", func(t *testing.T) {
		_, err := models.CreateOmProject(q, "  ", nil)
		require.Error(t, err)
	})
}

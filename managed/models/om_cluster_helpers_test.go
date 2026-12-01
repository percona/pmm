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
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestCreateOmCluster(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	newCluster := func() *models.OmCluster {
		return &models.OmCluster{
			ID: uuid.New().String(), Name: "rs0",
			Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled,
			Status: models.OmClusterInstalling, CreatedBy: "t",
		}
	}

	t.Run("EmptyProjectLandsInDefault", func(t *testing.T) {
		c := newCluster()
		require.NoError(t, models.CreateOmCluster(q, c, ""))
		assert.Equal(t, models.DefaultOmProjectID, c.ProjectID)

		reloaded := &models.OmCluster{ID: c.ID}
		require.NoError(t, q.Reload(reloaded))
		assert.Equal(t, models.DefaultOmProjectID, reloaded.ProjectID)
	})

	t.Run("LiveProjectUsed", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Prod", nil)
		require.NoError(t, err)

		c := newCluster()
		require.NoError(t, models.CreateOmCluster(q, c, p.ID))
		assert.Equal(t, p.ID, c.ProjectID)
	})

	t.Run("TombstonedProjectRejected", func(t *testing.T) {
		p, err := models.CreateOmProject(q, "Gone", nil)
		require.NoError(t, err)
		require.NoError(t, models.DeleteOmProject(q, p.ID))

		err = models.CreateOmCluster(q, newCluster(), p.ID)
		require.Error(t, err)
	})

	t.Run("UnknownProjectRejected", func(t *testing.T) {
		err := models.CreateOmCluster(q, newCluster(), uuid.New().String())
		require.Error(t, err)
	})

	t.Run("BareInsertDefaultsProject", func(t *testing.T) {
		c := newCluster()
		require.NoError(t, q.Insert(c))
		assert.Equal(t, models.DefaultOmProjectID, c.ProjectID)
	})
}

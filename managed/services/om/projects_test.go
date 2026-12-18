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
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func projectsService(t *testing.T) *Service {
	t.Helper()
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	return &Service{db: db, l: logrus.WithField("test", t.Name())}
}

func TestProjectsService(t *testing.T) {
	s := projectsService(t)
	ctx := t.Context()

	t.Run("list has the seeded Default", func(t *testing.T) {
		resp, err := s.ListProjects(ctx, &omv1.ListProjectsRequest{})
		require.NoError(t, err)
		require.Len(t, resp.Projects, 1)
		assert.Equal(t, models.DefaultOmProjectID, resp.Projects[0].Id)
		assert.True(t, resp.Projects[0].IsDefault)
	})

	var created *omv1.OmProject
	t.Run("create, get, rename", func(t *testing.T) {
		cr, err := s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "Production"})
		require.NoError(t, err)
		created = cr.Project
		assert.NotEmpty(t, created.Id)
		assert.Equal(t, "Production", created.Name)
		assert.False(t, created.IsDefault)
		assert.Equal(t, int32(0), created.ClusterCount)

		g, err := s.GetProject(ctx, &omv1.GetProjectRequest{ProjectId: created.Id})
		require.NoError(t, err)
		assert.Equal(t, "Production", g.Project.Name)

		up, err := s.UpdateProject(ctx, &omv1.UpdateProjectRequest{ProjectId: created.Id, Name: "Prod"})
		require.NoError(t, err)
		assert.Equal(t, "Prod", up.Project.Name)
	})

	t.Run("blank name is rejected", func(t *testing.T) {
		_, err := s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "  "})
		require.Error(t, err)
	})

	t.Run("delete empty works and Default is refused", func(t *testing.T) {
		resp, err := s.DeleteProject(ctx, &omv1.DeleteProjectRequest{ProjectId: created.Id})
		require.NoError(t, err)
		require.NotNil(t, resp)

		_, err = s.DeleteProject(ctx, &omv1.DeleteProjectRequest{ProjectId: models.DefaultOmProjectID})
		require.Error(t, err)
	})

	t.Run("cluster count reflects a live cluster and blocks delete", func(t *testing.T) {
		p, err := s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "WithCluster"})
		require.NoError(t, err)
		cl := &models.OmCluster{ID: uuid.New().String(), Name: "rs", Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: models.OmClusterInstalling, CreatedBy: "t"}
		require.NoError(t, models.CreateOmCluster(s.db.Querier, cl, p.Project.Id))

		g, err := s.GetProject(ctx, &omv1.GetProjectRequest{ProjectId: p.Project.Id})
		require.NoError(t, err)
		assert.Equal(t, int32(1), g.Project.ClusterCount)

		_, err = s.DeleteProject(ctx, &omv1.DeleteProjectRequest{ProjectId: p.Project.Id})
		require.Error(t, err)
	})

	t.Run("Default can be renamed but stays the default", func(t *testing.T) {
		up, err := s.UpdateProject(ctx, &omv1.UpdateProjectRequest{ProjectId: models.DefaultOmProjectID, Name: "Primary"})
		require.NoError(t, err)
		assert.Equal(t, "Primary", up.Project.Name)
		assert.True(t, up.Project.IsDefault)
	})

	t.Run("GetProject on a deleted project is NotFound", func(t *testing.T) {
		p, err := s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "Temp"})
		require.NoError(t, err)
		_, err = s.DeleteProject(ctx, &omv1.DeleteProjectRequest{ProjectId: p.Project.Id})
		require.NoError(t, err)
		_, err = s.GetProject(ctx, &omv1.GetProjectRequest{ProjectId: p.Project.Id})
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("GetProject on an unknown project is NotFound", func(t *testing.T) {
		_, err := s.GetProject(ctx, &omv1.GetProjectRequest{ProjectId: uuid.New().String()})
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("a duplicate name is AlreadyExists", func(t *testing.T) {
		_, err := s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "Dup"})
		require.NoError(t, err)
		_, err = s.CreateProject(ctx, &omv1.CreateProjectRequest{Name: "Dup"})
		assert.Equal(t, codes.AlreadyExists, status.Code(err))
	})
}

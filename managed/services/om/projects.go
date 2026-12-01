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
	"context"
	"errors"

	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// ListProjects returns the live projects with their live cluster counts.
func (s *Service) ListProjects(ctx context.Context, _ *omv1.ListProjectsRequest) (*omv1.ListProjectsResponse, error) {
	q := s.db.WithContext(ctx)
	projects, err := models.ListOmProjects(q)
	if err != nil {
		return nil, projectError(err)
	}
	counts, err := models.CountLiveClustersByProject(q)
	if err != nil {
		return nil, projectError(err)
	}
	out := make([]*omv1.OmProject, 0, len(projects))
	for _, p := range projects {
		out = append(out, omProjectToProto(p, counts[p.ID]))
	}
	return &omv1.ListProjectsResponse{Projects: out}, nil
}

// GetProject returns one live project with its live cluster count.
func (s *Service) GetProject(ctx context.Context, req *omv1.GetProjectRequest) (*omv1.GetProjectResponse, error) {
	q := s.db.WithContext(ctx)
	project, err := models.FindOmProject(q, req.GetProjectId())
	if err != nil {
		return nil, projectError(err)
	}
	if project.RemovedAt != nil {
		return nil, status.Error(codes.NotFound, "project not found")
	}
	count, err := models.CountLiveClustersInProject(q, project.ID)
	if err != nil {
		return nil, projectError(err)
	}
	return &omv1.GetProjectResponse{Project: omProjectToProto(project, count)}, nil
}

// CreateProject creates a project with the given name and default settings.
func (s *Service) CreateProject(ctx context.Context, req *omv1.CreateProjectRequest) (*omv1.CreateProjectResponse, error) {
	var project *models.OmProject
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		p, err := models.CreateOmProject(tx.Querier, req.GetName(), nil)
		if err != nil {
			return err
		}
		project = p
		return nil
	})
	if err != nil {
		return nil, projectError(err)
	}
	return &omv1.CreateProjectResponse{Project: omProjectToProto(project, 0)}, nil
}

// UpdateProject renames a live project.
func (s *Service) UpdateProject(ctx context.Context, req *omv1.UpdateProjectRequest) (*omv1.UpdateProjectResponse, error) {
	var project *models.OmProject
	var count int
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		p, err := models.RenameOmProject(tx.Querier, req.GetProjectId(), req.GetName())
		if err != nil {
			return err
		}
		n, err := models.CountLiveClustersInProject(tx.Querier, p.ID)
		if err != nil {
			return err
		}
		project, count = p, n
		return nil
	})
	if err != nil {
		return nil, projectError(err)
	}
	return &omv1.UpdateProjectResponse{Project: omProjectToProto(project, count)}, nil
}

// DeleteProject deletes a project that has no live clusters.
func (s *Service) DeleteProject(ctx context.Context, req *omv1.DeleteProjectRequest) (*omv1.DeleteProjectResponse, error) {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.DeleteOmProject(tx.Querier, req.GetProjectId())
	})
	if err != nil {
		return nil, projectError(err)
	}
	return &omv1.DeleteProjectResponse{}, nil
}

// projectError maps a models error to the matching gRPC status code.
func projectError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	}
	if _, ok := errors.AsType[*models.InvalidArgumentError](err); ok {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == "om_projects_live_name" {
		return status.Error(codes.AlreadyExists, "a project with that name already exists")
	}
	return status.Error(codes.Internal, err.Error())
}

// omProjectToProto maps a project and its live cluster count to the proto form.
func omProjectToProto(p *models.OmProject, clusterCount int) *omv1.OmProject {
	return &omv1.OmProject{
		Id:           p.ID,
		Name:         p.Name,
		IsDefault:    p.IsDefault,
		ClusterCount: int32(clusterCount), //nolint:gosec
	}
}

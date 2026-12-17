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

package auth

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// CheckServiceScope returns an error when the caller is confined to a node other than the
// one the Service belongs to.
func CheckServiceScope(ctx context.Context, q *reform.Querier, serviceID string) error {
	if _, ok := NodeScope(ctx); !ok {
		return nil
	}

	nodeID, err := models.FindNodeIDForService(q, serviceID)
	if err != nil {
		return err
	}

	return CheckNodeScope(ctx, nodeID)
}

// CheckAgentScope returns an error when the caller is confined to a node other than the one
// the Agent belongs to.
func CheckAgentScope(ctx context.Context, q *reform.Querier, agentID string) error {
	if _, ok := NodeScope(ctx); !ok {
		return nil
	}

	nodeID, err := models.FindNodeIDForAgent(q, agentID)
	if err != nil {
		return err
	}

	return CheckNodeScope(ctx, nodeID)
}

// CheckClusterChange returns an error when a caller confined to a node moves a Service to another
// cluster: that removes the scheduled backups of every Service in both clusters, on any node.
func CheckClusterChange(ctx context.Context, q *reform.Querier, serviceID string, cluster *string) error {
	if _, ok := NodeScope(ctx); !ok || cluster == nil {
		return nil
	}

	service, err := models.FindServiceByID(q, serviceID)
	if err != nil {
		return err
	}

	if service.Cluster == *cluster {
		return nil
	}

	return status.Error(codes.PermissionDenied, "This token may not change the cluster of a service.")
}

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

package management

import (
	"context"
	"errors"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/auth"
)

// AddAnnotation creates an annotation in grafana.
func (s *ManagementService) AddAnnotation(ctx context.Context, req *managementv1.AddAnnotationRequest) (*managementv1.AddAnnotationResponse, error) {
	headers, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, errors.New("cannot get headers from metadata")
	}
	// get authorization from headers.
	authorizationHeaders := headers.Get("Authorization")
	if len(authorizationHeaders) == 0 {
		return nil, status.Error(codes.Unauthenticated, "Authorization error.")
	}

	tags := req.Tags
	if len(req.ServiceNames) == 0 && req.NodeName == "" {
		tags = append([]string{"pmm_annotation"}, tags...)
	}
	// A node's own token may only annotate that node and the services on it. An annotation
	// naming neither is server-wide, so it is refused too.
	_, scoped := auth.NodeScope(ctx)
	if scoped && len(req.ServiceNames) == 0 && req.NodeName == "" {
		return nil, status.Error(codes.PermissionDenied, "This token may only annotate its own node or its services.")
	}

	var postfix []string
	if len(req.ServiceNames) != 0 {
		for _, sn := range req.ServiceNames {
			service, err := models.FindServiceByName(s.db.Querier, sn)
			if err != nil {
				return nil, err
			}

			err = auth.CheckNodeScope(ctx, service.NodeID)
			if err != nil {
				return nil, err
			}
		}

		tags = append(tags, req.ServiceNames...)
		postfix = append(postfix, "Service Name: "+strings.Join(req.ServiceNames, ", "))
	}

	if req.NodeName != "" {
		node, err := models.FindNodeByName(s.db.Querier, req.NodeName)
		if err != nil {
			return nil, err
		}

		err = auth.CheckNodeScope(ctx, node.NodeID)
		if err != nil {
			return nil, err
		}

		tags = append(tags, req.NodeName)
		postfix = append(postfix, "Node Name: "+req.NodeName)
	}

	for _, tag := range tags {
		if len(tag) > 100 { //nolint:mnd
			msg := "tag length cannot exceed 100 characters, tag: " + tag
			return nil, status.Error(codes.InvalidArgument, msg)
		}
	}

	if len(postfix) != 0 {
		req.Text += " (" + strings.Join(postfix, ". ") + ")"
	}

	// Grafana stores annotations and doesn't accept the tokens PMM issues to nodes.
	if scoped {
		return nil, status.Error(codes.PermissionDenied, "Client tokens can't add annotations yet. Use the credentials of a user with the Admin role, "+
			"for example in pmm-admin's --server-url flag.")
	}

	_, err := s.grafanaClient.CreateAnnotation(ctx, tags, time.Now(), req.Text, authorizationHeaders[0])
	if err != nil {
		return nil, err
	}

	return &managementv1.AddAnnotationResponse{}, nil
}

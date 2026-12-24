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
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// TriggerElevationFix records a checking fix-elevation operation that verifies every data member of a managed
// cluster can elevate; it is idempotent per cluster and admin-only.
func (s *Service) TriggerElevationFix(ctx context.Context, req *omv1.TriggerElevationFixRequest) (*omv1.TriggerElevationFixResponse, error) {
	clusterID := req.GetClusterId()
	if clusterID == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}

	var operationID string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, txErr := findFixElevationCluster(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		params, txErr := sealFixElevationPlan(tx, cluster)
		if txErr != nil {
			return txErr
		}
		existing, txErr := openFixElevationOperation(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		if existing != "" {
			operationID = existing
			return nil
		}
		operationID = uuid.New().String()
		op := &models.OmOperation{
			ID:             operationID,
			Kind:           fixElevationKind,
			KindVersion:    1,
			ClusterID:      &clusterID,
			Status:         models.OmOperationChecking,
			DeadlineAt:     deadlineFromNow(fixElevationDeadline),
			Version:        1,
			ParamsRevision: 1,
			Trigger:        models.OmTriggerUser,
			Principal:      []byte(`{"actor":"operator"}`),
			Params:         params,
			ErrorFields:    []byte("{}"),
		}
		insertErr := tx.Insert(op)
		if insertErr != nil {
			return status.Errorf(codes.Internal, "failed to record the fix-elevation operation: %s", insertErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &omv1.TriggerElevationFixResponse{OperationId: operationID}, nil
}

// findFixElevationCluster loads a cluster and refuses one that fix-elevation does not apply to: it checks only
// a live managed replica-set cluster, never a monitored, importing or sharded one.
func findFixElevationCluster(tx *reform.TX, clusterID string) (*models.OmCluster, error) {
	row, err := tx.FindByPrimaryKeyFrom(models.OmClusterTable, clusterID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
		}
		return nil, status.Errorf(codes.Internal, "failed to load the cluster: %s", err)
	}
	cluster := row.(*models.OmCluster) //nolint:forcetypeassert
	if cluster.Kind != models.OmClusterReplicaSet {
		return nil, status.Errorf(codes.FailedPrecondition, "only a replica-set cluster's elevation can be fixed here, not a %s cluster", cluster.Kind)
	}
	if cluster.Status != models.OmClusterManaged {
		return nil, status.Errorf(codes.FailedPrecondition, "cluster %s is %s, not a managed cluster", clusterID, cluster.Status)
	}
	return cluster, nil
}

// openFixElevationOperation returns the id of a non-terminal fix-elevation operation already open for the
// cluster so a repeated trigger returns it, or an empty string when none is open.
func openFixElevationOperation(tx *reform.TX, clusterID string) (string, error) {
	var id string
	err := tx.QueryRow(
		"SELECT id FROM om_operations "+
			"WHERE kind = $1 AND cluster_id = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1",
		fixElevationKind, clusterID).Scan(&id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", nil
		}
		return "", status.Errorf(codes.Internal, "failed to check for an open fix-elevation: %s", err)
	}
	return id, nil
}

// sealFixElevationPlan reads the cluster's mongod members and marshals the plan the lock set, check set and
// subjects read back.
func sealFixElevationPlan(tx *reform.TX, cluster *models.OmCluster) ([]byte, error) {
	memberRows, err := tx.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL", cluster.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list the cluster members: %s", err)
	}
	members := make([]fixElevationMember, 0, len(memberRows))
	for _, row := range memberRows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		if member.Process != models.OmMemberMongod {
			continue
		}
		members = append(members, fixElevationMember{MemberID: member.ID, Host: member.Host, ServiceID: member.ServiceID, IsArbiter: member.IsArbiter})
	}

	params, err := json.Marshal(fixElevationParams{
		ClusterID:   cluster.ID,
		ClusterName: cluster.Name,
		Members:     members,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to seal the fix-elevation plan: %s", err)
	}
	return params, nil
}

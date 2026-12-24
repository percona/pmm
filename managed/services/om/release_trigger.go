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

// TriggerRelease seals a managed cluster's release plan and records a checking release operation the driver
// gates on confirmation; it is idempotent per cluster and admin-only.
func (s *Service) TriggerRelease(ctx context.Context, req *omv1.TriggerReleaseRequest) (*omv1.TriggerReleaseResponse, error) {
	clusterID := req.GetClusterId()
	if clusterID == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}

	var operationID string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, txErr := findReleasableCluster(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		existing, txErr := openReleaseOperation(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		if existing != "" {
			operationID = existing
			return nil
		}
		txErr = refuseLockedCluster(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		params, txErr := sealReleasePlan(tx, cluster)
		if txErr != nil {
			return txErr
		}
		operationID = uuid.New().String()
		op := &models.OmOperation{
			ID:             operationID,
			Kind:           releaseKind,
			KindVersion:    1,
			ClusterID:      &clusterID,
			Status:         models.OmOperationChecking,
			DeadlineAt:     deadlineFromNow(releaseDeadline),
			Version:        1,
			ParamsRevision: 1,
			Trigger:        models.OmTriggerUser,
			Principal:      []byte(`{"actor":"operator"}`),
			Params:         params,
			ErrorFields:    []byte("{}"),
		}
		insertErr := tx.Insert(op)
		if insertErr != nil {
			return status.Errorf(codes.Internal, "failed to record the release operation: %s", insertErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &omv1.TriggerReleaseResponse{OperationId: operationID}, nil
}

// findReleasableCluster loads a cluster and refuses one release does not apply to: it releases only a live
// managed replica-set cluster, never a monitored, importing or sharded one.
func findReleasableCluster(tx *reform.TX, clusterID string) (*models.OmCluster, error) {
	// A value the uuid column cannot parse fails the query with a raw input error.
	if len(clusterID) != 36 || uuid.Validate(clusterID) != nil {
		return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
	}
	row, err := tx.FindByPrimaryKeyFrom(models.OmClusterTable, clusterID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
		}
		return nil, status.Errorf(codes.Internal, "failed to load the cluster: %s", err)
	}
	cluster := row.(*models.OmCluster) //nolint:forcetypeassert
	if cluster.Kind != models.OmClusterReplicaSet {
		return nil, status.Errorf(codes.FailedPrecondition, "only a replica-set cluster can be released here, not a %s cluster", cluster.Kind)
	}
	if cluster.Status != models.OmClusterManaged {
		return nil, status.Errorf(codes.FailedPrecondition, "cluster %s is %s, not a managed cluster to release", clusterID, cluster.Status)
	}
	return cluster, nil
}

// openReleaseOperation returns the id of a non-terminal release operation already open for the cluster so a
// repeated trigger returns it, or an empty string when none is open.
func openReleaseOperation(tx *reform.TX, clusterID string) (string, error) {
	var id string
	err := tx.QueryRow(
		"SELECT id FROM om_operations "+
			"WHERE kind = $1 AND cluster_id = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1",
		releaseKind, clusterID).Scan(&id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", nil
		}
		return "", status.Errorf(codes.Internal, "failed to check for an open release: %s", err)
	}
	return id, nil
}

// sealReleasePlan reads the cluster's live replica set, its members and its automation user, and marshals
// the plan the lock set, the drop-user step and the finalize hook read back.
func sealReleasePlan(tx *reform.TX, cluster *models.OmCluster) ([]byte, error) {
	replicaSetID, replicaSetName, err := clusterLiveReplicaSet(tx, cluster.ID)
	if err != nil {
		return nil, err
	}
	memberRows, err := tx.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL", cluster.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list the cluster members: %s", err)
	}
	members := make([]releaseMember, 0, len(memberRows))
	for _, row := range memberRows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		if member.Process != models.OmMemberMongod {
			continue
		}
		members = append(members, releaseMember{MemberID: member.ID, Host: member.Host, ServiceID: member.ServiceID, IsArbiter: member.IsArbiter})
	}

	username, secretID, itemID, err := clusterAutomationUser(tx, cluster.ID)
	if err != nil {
		return nil, err
	}
	params, err := json.Marshal(releaseParams{
		ClusterID:          cluster.ID,
		ClusterName:        cluster.Name,
		Origin:             string(cluster.Origin),
		ReplicaSetID:       replicaSetID,
		ReplicaSetName:     replicaSetName,
		AutomationUsername: username,
		AutomationSecretID: secretID,
		AutomationItemID:   itemID,
		Members:            members,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to seal the release plan: %s", err)
	}
	return params, nil
}

// clusterLiveReplicaSet returns the id and name of a cluster's live replica set, the authentication domain
// the automation user it drops belongs to.
func clusterLiveReplicaSet(tx *reform.TX, clusterID string) (string, string, error) {
	var id, name string
	err := tx.QueryRow(
		"SELECT id, name FROM om_replica_sets WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY created_at LIMIT 1",
		clusterID).Scan(&id, &name)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", "", status.Errorf(codes.FailedPrecondition, "cluster %s has no live replica set", clusterID)
		}
		return "", "", status.Errorf(codes.Internal, "failed to resolve the cluster's replica set: %s", err)
	}
	return id, name, nil
}

// clusterAutomationUser returns the automation user PMM owns on the cluster: its username, the stored
// secret the drop connects with, and the owned-item id the finalize settles; an empty id when none exists.
func clusterAutomationUser(tx *reform.TX, clusterID string) (string, string, string, error) {
	var itemID, naturalKey string
	var secretID *string
	err := tx.QueryRow(
		"SELECT id, natural_key, secret_id FROM om_owned_items "+
			"WHERE cluster_id = $1 AND kind = 'user' AND purpose = 'automation' AND state = 'present' "+
			"ORDER BY created_at DESC LIMIT 1",
		clusterID).Scan(&itemID, &naturalKey, &secretID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", "", "", nil
		}
		return "", "", "", status.Errorf(codes.Internal, "failed to read the automation user: %s", err)
	}
	sid := ""
	if secretID != nil {
		sid = *secretID
	}
	return naturalKey, sid, itemID, nil
}

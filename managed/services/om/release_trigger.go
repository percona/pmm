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

// TriggerRelease records a checking release of a managed cluster, whose check finds the members with a typed storage key and which
// waits for confirmation, or returns the one already open unless it does the other with that key; it is admin-only.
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
		if existing != nil {
			operationID = existing.ID
			return refuseOtherKeyChoice(existing, req.GetKeepStorageKey())
		}
		txErr = refuseLockedCluster(tx, clusterID)
		if txErr != nil {
			return txErr
		}
		params, txErr := sealReleasePlan(tx, cluster, req.GetKeepStorageKey())
		if txErr != nil {
			return txErr
		}
		operationID = uuid.New().String()
		now := models.Now()
		op := &models.OmOperation{
			ID:                operationID,
			Kind:              releaseKind,
			KindVersion:       1,
			ClusterID:         &clusterID,
			Status:            models.OmOperationChecking,
			DeadlineAt:        deadlineFromNow(releaseDeadline),
			Version:           1,
			ParamsRevision:    1,
			Trigger:           models.OmTriggerUser,
			Principal:         []byte(`{"actor":"operator"}`),
			Params:            params,
			ErrorFields:       []byte("{}"),
			CreatedAt:         now,
			RescanRequestedAt: &now,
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

// refuseOtherKeyChoice refuses a release that would do the other with the storage key than the open one does.
func refuseOtherKeyChoice(open *models.OmOperation, keep bool) error {
	kept := releaseParamsOf(open).KeepStorageKey
	if kept == keep {
		return nil
	}
	does := "removes"
	if kept {
		does = "keeps"
	}
	return status.Errorf(codes.FailedPrecondition, "A release that %s the storage key is already open", does)
}

// openReleaseOperation returns the non-terminal release operation already open for the cluster, or nil when none is.
func openReleaseOperation(tx *reform.TX, clusterID string) (*models.OmOperation, error) {
	op := &models.OmOperation{}
	err := tx.SelectOneTo(op,
		"WHERE kind = $1 AND cluster_id = $2 AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1", releaseKind, clusterID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to check for an open release: %s", err)
	}
	return op, nil
}

// sealReleasePlan reads the cluster's live replica set, its members and its automation user, and marshals
// the plan the lock set, the drop-user step and the finalize hook read back.
func sealReleasePlan(tx *reform.TX, cluster *models.OmCluster, keepStorageKey bool) ([]byte, error) {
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
		KeepStorageKey:     keepStorageKey,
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

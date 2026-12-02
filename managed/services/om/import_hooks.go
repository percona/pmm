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
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// importSteps returns the import's post-confirm catalogue: the admin-creds route creates PMM's automation
// user on the replica set, while the show-command route has the operator run createUser and dispatches none.
func importSteps(op *models.OmOperation) []StepPlan {
	params := importParamsOf(op)
	if params.Route != importRouteAdminCreds {
		return nil
	}
	return []StepPlan{{
		Phase:      importCreateUserPhase,
		Step:       importCreateUserStep,
		TargetKind: models.OmStepTargetReplicaSet,
		TargetID:   params.ReplicaSetID,
	}}
}

// importOnEnterRunning adopts the imported cluster in the enter-running transaction: an imported-origin
// import creates the cluster, replica set and accepted members, while a reuse binds the migrated cluster.
func importOnEnterRunning(tx *reform.TX, op *models.OmOperation) error {
	params := importParamsOf(op)
	if params.ClusterID == "" {
		return status.Error(codes.FailedPrecondition, "the import has no preallocated cluster id")
	}
	if params.Origin == importOriginInstalled {
		_, err := tx.Exec("UPDATE om_operations SET cluster_id = $1 WHERE id = $2", params.ClusterID, op.ID)
		return err
	}
	return adoptImportedCluster(tx, op, params)
}

// adoptImportedCluster creates the cluster, its replica set and its accepted members under the plan's
// preallocated ids, idempotent on the cluster id so a recovery does not create a second cluster.
func adoptImportedCluster(tx *reform.TX, op *models.OmOperation, params importParams) error {
	_, err := tx.FindByPrimaryKeyFrom(models.OmClusterTable, params.ClusterID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, reform.ErrNoRows) {
		return err
	}
	cluster := &models.OmCluster{
		ID: params.ClusterID, Name: params.ReplicaSetName, Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterImported, Status: models.OmClusterImporting, CreatedBy: op.ID,
	}
	err = models.CreateOmCluster(tx.Querier, cluster, params.ProjectID)
	if err != nil {
		return err
	}
	err = tx.Insert(&models.OmReplicaSet{
		ID: params.ReplicaSetID, ClusterID: params.ClusterID,
		Name: params.ReplicaSetName, Role: models.OmReplicaSetRolePlain,
	})
	if err != nil {
		return err
	}
	err = insertImportedMembers(tx, op, params)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE om_operations SET cluster_id = $1 WHERE id = $2", params.ClusterID, op.ID)
	return err
}

// insertImportedMembers records one accepted member per preallocated member of the sealed plan, keyed by
// its own id and linked to the PMM node and service the scan resolved.
func insertImportedMembers(tx *reform.TX, op *models.OmOperation, params importParams) error {
	replicaSetRef := params.ReplicaSetID
	for _, member := range params.Members {
		rsMemberID := member.RSMemberID
		err := tx.Insert(&models.OmClusterMember{
			ID: member.MemberID, ClusterID: params.ClusterID, ReplicaSetRef: &replicaSetRef,
			Process: models.OmMemberMongod, Host: member.Host, RSMemberID: &rsMemberID,
			State: models.OmMemberAccepted, NodeID: member.NodeID, ServiceID: member.ServiceID,
			AddedByOperation: op.ID,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// importOnSucceeded flips the imported cluster to managed and deletes the operation-scoped administrator
// secret once the automation user is in place.
func importOnSucceeded(_ *reform.TX, _ *models.OmOperation) error {
	return status.Error(codes.Unimplemented, "import success is not yet implemented")
}

// importOnTerminal compensates a non-successful import by soft-deleting the rows it created and deleting
// the secrets it added, leaving the cluster monitored as before.
func importOnTerminal(_ *reform.TX, _ *models.OmOperation) error {
	return status.Error(codes.Unimplemented, "import compensation is not yet implemented")
}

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
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// importRecordNamespace derives the stable ids of the records an import owns, so the success hook
// re-runs idempotently after a recovery without recording a second owned item.
var importRecordNamespace = uuid.NewSHA1(uuid.NameSpaceOID, []byte("om-import-records"))

// importRecordID is the deterministic id of one record an import operation owns.
func importRecordID(operationID, part string) string {
	return uuid.NewSHA1(importRecordNamespace, []byte(operationID+":"+part)).String()
}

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
		if err != nil {
			return err
		}
	} else {
		err := adoptImportedCluster(tx, op, params)
		if err != nil {
			return err
		}
	}
	return ensureAutomationSecret(tx, op, params)
}

// ensureAutomationSecret provisions the admin-creds import's automation credential once, cluster-scoped and
// pending, so the createUser step reads it and the success hook promotes it; a show-command import has none.
func ensureAutomationSecret(tx *reform.TX, op *models.OmOperation, params importParams) error {
	if params.Route != importRouteAdminCreds && params.Route != importRouteShowCommand {
		return nil
	}
	var existing int
	err := tx.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND cluster_id IS NOT NULL",
		op.ID, importSecretAutomation).Scan(&existing)
	if err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	replicaSetID, err := clusterReplicaSetID(tx.Querier, params.ClusterID)
	if err != nil {
		return err
	}
	password, err := automationPasswordForRoute(tx, op, params)
	if err != nil {
		return err
	}
	operationID := op.ID
	clusterID := params.ClusterID
	username := automationUsername
	err = models.CreateOmSecret(tx.Querier, &models.OmSecret{
		Purpose: importSecretAutomation, ClusterID: &clusterID, ReplicaSetRef: &replicaSetID,
		OperationID: &operationID, Username: &username, Payload: models.OmSecretPayload(password), Generation: models.OmSecretPending,
	})
	if err != nil {
		return err
	}
	if params.Route == importRouteShowCommand {
		_, err = tx.Exec(
			"DELETE FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND cluster_id IS NULL",
			op.ID, importSecretAutomation)
	}
	return err
}

// automationPasswordForRoute returns the password the cluster-scoped automation secret takes: a fresh one
// for the admin-credential route, or the trigger-generated one the show-a-command route already displayed.
func automationPasswordForRoute(tx *reform.TX, op *models.OmOperation, params importParams) (string, error) {
	if params.Route == importRouteShowCommand {
		return operationScopedAutomationPassword(tx.Querier, op.ID)
	}
	password, err := newRandomPassword(automationPasswordBytes)
	if err != nil {
		return "", fmt.Errorf("failed to generate the automation password: %w", err)
	}
	return password, nil
}

// importMintAutomationSecret stores a pending operation-scoped automation password once the import
// reaches verify_pending, so the credential exists only after the gate passed; idempotent on resume.
func importMintAutomationSecret(tx *reform.TX, op *models.OmOperation) error {
	if importParamsOf(op).Route != importRouteShowCommand {
		return nil
	}
	var secretID string
	err := tx.QueryRow(
		"SELECT id FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND cluster_id IS NULL AND generation = $3",
		op.ID, importSecretAutomation, models.OmSecretPending).Scan(&secretID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, reform.ErrNoRows) {
		return status.Errorf(codes.Internal, "failed to check the import automation secret: %s", err)
	}
	password, err := newRandomPassword(automationPasswordBytes)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to generate the automation password: %s", err)
	}
	return storeImportAutomationSecret(tx, op.ID, password)
}

// operationScopedAutomationPassword reads the password minted when the import reached verify_pending and
// stored operation-scoped for the show-a-command route, the one the shown command set on the database.
func operationScopedAutomationPassword(q *reform.Querier, operationID string) (string, error) {
	var secretID string
	err := q.QueryRow(
		"SELECT id FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND cluster_id IS NULL AND generation = $3",
		operationID, importSecretAutomation, models.OmSecretPending).Scan(&secretID)
	if err != nil {
		return "", fmt.Errorf("failed to find the operation's automation secret: %w", err)
	}
	secret, err := models.FindOmSecretByID(q, secretID)
	if err != nil {
		return "", fmt.Errorf("failed to read the operation's automation secret: %w", err)
	}
	return string(secret.Payload), nil
}

// clusterReplicaSetID returns the id of a cluster's live replica set, the authentication domain its
// automation user and secret are scoped to.
func clusterReplicaSetID(q *reform.Querier, clusterID string) (string, error) {
	var replicaSetID string
	err := q.QueryRow(
		"SELECT id FROM om_replica_sets WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY created_at LIMIT 1",
		clusterID).Scan(&replicaSetID)
	if err != nil {
		return "", fmt.Errorf("failed to resolve the cluster's replica set: %w", err)
	}
	return replicaSetID, nil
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
			IsArbiter: member.IsArbiter, State: models.OmMemberAccepted,
			NodeID: member.NodeID, ServiceID: member.ServiceID, AddedByOperation: op.ID,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// importOnSucceeded marks the cluster managed, adopts the automation user as a cluster-scoped credential
// and owned item, and deletes the operation's remaining secrets.
func importOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	params := importParamsOf(op)
	_, err := tx.Exec(
		"UPDATE om_clusters SET status = 'managed', updated_at = now() WHERE id = $1 AND status IN ('importing', 'monitored')",
		params.ClusterID)
	if err != nil {
		return err
	}
	err = adoptAutomationUser(tx, op, params.ClusterID)
	if err != nil {
		return err
	}
	return deleteImportSecrets(tx, op.ID)
}

// adoptAutomationUser promotes the pending automation secret to the cluster's current credential and
// records the automation user as an owned item a later release removes; a show-command import records none.
func adoptAutomationUser(tx *reform.TX, op *models.OmOperation, clusterID string) error {
	var secretID string
	var replicaSetID *string
	err := tx.QueryRow(
		"SELECT id, replica_set_ref FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND generation = $3 AND cluster_id IS NOT NULL",
		op.ID, importSecretAutomation, models.OmSecretPending).Scan(&secretID, &replicaSetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"UPDATE om_secrets SET generation = 'current', operation_id = NULL, rotated_at = now() WHERE id = $1",
		secretID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"INSERT INTO om_owned_items "+
			"(id, cluster_id, replica_set_ref, kind, natural_key, action, purpose, state, spec, on_release, secret_id, created_by_operation, created_at, updated_at) "+
			"VALUES ($1, $2, $3, 'user', $4, 'created', 'automation', 'present', '{}', 'remove', $5, $6, now(), now()) "+
			"ON CONFLICT (id) DO NOTHING",
		importRecordID(op.ID, "automation_user"), clusterID, replicaSetID, automationUsername, secretID, op.ID)
	return err
}

// deleteImportSecrets removes the import operation's remaining operation-scoped secrets; an automation
// secret already adopted to the cluster has operation_id NULL and so survives.
func deleteImportSecrets(tx *reform.TX, operationID string) error {
	_, err := tx.Exec("DELETE FROM om_secrets WHERE operation_id = $1", operationID)
	if err != nil {
		return fmt.Errorf("failed to delete import secrets: %w", err)
	}
	return nil
}

// importOnTerminal compensates a non-successful import: it deletes the operation's secrets and, for an
// imported-origin cluster, tombstones the rows it created, leaving an installed-origin cluster as it was.
func importOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	params := importParamsOf(op)
	err := deleteImportSecrets(tx, op.ID)
	if err != nil {
		return err
	}
	if params.Origin == importOriginInstalled {
		return nil
	}
	return tombstoneImportedCluster(tx, params.ClusterID, op.ID)
}

// tombstoneImportedCluster soft-deletes the cluster, its replica set and its members that an imported-origin
// import created, so a retry may reuse the cluster name and hosts the live-unique indexes guard.
func tombstoneImportedCluster(tx *reform.TX, clusterID, operationID string) error {
	_, err := tx.Exec(
		"UPDATE om_cluster_members SET removed_at = now(), removed_by_operation = $2 WHERE cluster_id = $1 AND removed_at IS NULL",
		clusterID, operationID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"UPDATE om_replica_sets SET removed_at = now() WHERE cluster_id = $1 AND removed_at IS NULL",
		clusterID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"UPDATE om_clusters SET status = 'removed', removed_at = now(), updated_at = now() WHERE id = $1 AND removed_at IS NULL",
		clusterID)
	return err
}

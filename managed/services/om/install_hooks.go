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
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// installRecordNamespace derives the stable ids of the records an install operation owns, so the
// enter-running hook re-runs idempotently after a recovery without creating a second cluster.
var installRecordNamespace = uuid.NewSHA1(uuid.NameSpaceOID, []byte("om-install-records"))

// installRecordID is the deterministic id of one record an install operation owns.
func installRecordID(operationID, part string) string {
	return uuid.NewSHA1(installRecordNamespace, []byte(operationID+":"+part)).String()
}

// installOnEnterRunning creates the installing cluster and its replica set and links the operation to the
// cluster, in the enter-running transaction; it is idempotent on the operation's derived cluster id.
func installOnEnterRunning(tx *reform.TX, op *models.OmOperation) error {
	clusterID := installRecordID(op.ID, "cluster")
	_, err := tx.FindByPrimaryKeyFrom(models.OmClusterTable, clusterID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, reform.ErrNoRows) {
		return err
	}
	params := installParamsOf(op)
	cluster := &models.OmCluster{
		ID: clusterID, Name: params.ReplicaSetName, Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: models.OmClusterInstalling, CreatedBy: op.ID,
	}
	err = models.CreateOmCluster(tx.Querier, cluster, params.ProjectID)
	if err != nil {
		return err
	}
	replicaSet := &models.OmReplicaSet{
		ID: installRecordID(op.ID, "replica_set"), ClusterID: clusterID,
		Name: params.ReplicaSetName, Role: models.OmReplicaSetRolePlain,
	}
	err = tx.Insert(replicaSet)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE om_operations SET cluster_id = $1 WHERE id = $2", clusterID, op.ID)
	return err
}

// installOnSucceeded records the installed members and marks the cluster managed in the success
// transaction, idempotent on the members it already added; the node and service links come separately.
func installOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	clusterID := installRecordID(op.ID, "cluster")
	added := 0
	err := tx.QueryRow(
		"SELECT count(*) FROM om_cluster_members WHERE cluster_id = $1 AND added_by_operation = $2",
		clusterID, op.ID).Scan(&added)
	if err != nil {
		return err
	}
	if added == 0 {
		err = insertInstalledMembers(tx, op, clusterID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(
		"UPDATE om_clusters SET status = 'managed', updated_at = now() WHERE id = $1 AND status = 'installing'",
		clusterID)
	if err != nil {
		return err
	}
	runID, err := installRunID(tx.Querier, op.ID)
	if err != nil {
		return err
	}
	err = recordInstallAutomationUser(tx, op, clusterID, runID)
	if err != nil {
		return err
	}
	// A resumed install's run may have left the sweep before these members existed to link.
	err = models.ReopenOmBootstrapRun(tx.Querier, runID)
	if err != nil {
		return err
	}
	return models.InsertInstallMarker(tx, installRecordID(op.ID, "marker"), clusterID, op.ID, runID)
}

// installAutomationPurpose is the om_secrets and om_owned_items purpose of the durable automation user
// install creates, matching what import records so release and uninstall drop it the same way.
const installAutomationPurpose = "automation"

// recordInstallAutomationUser copies the run's automation credential into the durable om_secrets store and
// records the automation user as an owned item a later release removes; idempotent on the owned item's id.
func recordInstallAutomationUser(tx *reform.TX, op *models.OmOperation, clusterID, runID string) error {
	if runID == "" {
		return nil
	}
	itemID := installRecordID(op.ID, "automation_user")
	existing := 0
	err := tx.QueryRow("SELECT count(*) FROM om_owned_items WHERE id = $1", itemID).Scan(&existing)
	if err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	secret, err := models.FindOmBootstrapSecretByRunID(tx.Querier, runID)
	if err != nil {
		return fmt.Errorf("failed to read the bootstrap secret: %w", err)
	}
	replicaSetRef := installRecordID(op.ID, "replica_set")
	clusterRef := clusterID
	username := automationMongoDBUsername
	automationSecret := &models.OmSecret{
		Purpose: installAutomationPurpose, ClusterID: &clusterRef, ReplicaSetRef: &replicaSetRef,
		Username: &username, Payload: models.OmSecretPayload(secret.AutomationPassword), Generation: models.OmSecretCurrent,
	}
	err = models.CreateOmSecret(tx.Querier, automationSecret)
	if err != nil {
		return err
	}
	item := &models.OmOwnedItem{
		ID: itemID, ClusterID: clusterID, ReplicaSetRef: &replicaSetRef, Kind: "user",
		NaturalKey: username, Action: models.OmOwnedCreated, Purpose: installAutomationPurpose,
		State: models.OmOwnedPresent, OnRelease: models.OmOnReleaseRemove,
		SecretID: &automationSecret.ID, CreatedByOperation: op.ID,
	}
	return tx.Insert(item)
}

// installRunID reads the om_bootstrap run id the bootstrap step recorded, for the install marker.
func installRunID(q *reform.Querier, operationID string) (string, error) {
	var result []byte
	err := q.QueryRow(
		"SELECT result FROM om_operation_steps WHERE operation_id = $1 AND phase = $2 AND step = $3 ORDER BY attempt DESC LIMIT 1",
		operationID, installBootstrapPhase, installBootstrapStep).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the install step: %w", err)
	}
	ref := installRunRef{}
	if len(result) > 0 {
		err = json.Unmarshal(result, &ref)
		if err != nil {
			return "", fmt.Errorf("failed to parse the install run reference: %w", err)
		}
	}
	return ref.RunID, nil
}

// findInstallOperation returns the install operation that created an om_bootstrap run, or nil for a run without one.
func findInstallOperation(q *reform.Querier, runID string) (*models.OmOperation, error) {
	row, err := q.SelectOneFrom(models.OmOperationTable,
		"WHERE kind = $1 AND id IN (SELECT operation_id FROM om_operation_steps WHERE phase = $2 AND step = $3 AND result->>'run_id' = $4)",
		installKind, installBootstrapPhase, installBootstrapStep, runID)
	if errors.Is(err, reform.ErrNoRows) {
		//nolint:nilnil // absent operation: nil tells the caller the run has none
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find the install operation of run %s: %w", runID, err)
	}
	return row.(*models.OmOperation), nil //nolint:forcetypeassert
}

// installOnTerminal tombstones the records an install created when it ends on a non-success terminal, so
// a retry may reuse the cluster name and hosts the live-unique indexes guard.
func installOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	clusterID := installRecordID(op.ID, "cluster")
	_, err := tx.Exec(
		"UPDATE om_cluster_members SET removed_at = now(), removed_by_operation = $2 WHERE cluster_id = $1 AND removed_at IS NULL",
		clusterID, op.ID)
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

// insertInstalledMembers adds one accepted mongod member per target node, keyed by host and numbered in
// node order as rs.initiate numbers a fresh replica set.
func insertInstalledMembers(tx *reform.TX, op *models.OmOperation, clusterID string) error {
	replicaSetRef := installRecordID(op.ID, "replica_set")
	params := installParamsOf(op)
	for i, nodeID := range params.NodeIDs {
		rsMemberID := int32(i)
		member := &models.OmClusterMember{
			ID:               installRecordID(op.ID, "member:"+nodeID),
			ClusterID:        clusterID,
			ReplicaSetRef:    &replicaSetRef,
			Process:          models.OmMemberMongod,
			Host:             params.Hosts[nodeID],
			RSMemberID:       &rsMemberID,
			State:            models.OmMemberAccepted,
			AddedByOperation: op.ID,
		}
		err := tx.Insert(member)
		if err != nil {
			return err
		}
	}
	return nil
}

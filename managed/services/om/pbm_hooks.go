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

	"github.com/lib/pq"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// The backup agent's user, its secret and the items an install records; every item is kept when the cluster is
// released, so the customer's backup agents keep working.
const (
	pbmItemPurpose   = "pbm"
	pbmSecretPurpose = "pbm_user"
	pbmUsername      = "om_pbm"
	pbmCustomRole    = "pbm_any_action"
	pbmRoleKey       = "admin.pbmAnyAction"
	pbmUserKey       = "admin.om_pbm"
	pbmPackageName   = "percona-backup-mongodb"
	pbmDropinPath    = "/etc/systemd/system/pbm-agent.service.d/50-pmm.conf"
)

// Accepted-state backup owners: PMM installed the backup agent, or a released cluster's agent is the customer's.
const (
	backupOwnerOperations = "operations"
	backupOwnerExternal   = "external"
)

// pbmUserRoles are the roles the backup agent's user holds, all on the admin database.
var pbmUserRoles = []extensionsRoleSpec{
	{Role: "pbmAnyAction", DB: "admin"},
	{Role: "readWrite", DB: "admin"},
	{Role: "backup", DB: "admin"},
	{Role: "restore", DB: "admin"},
	{Role: "clusterMonitor", DB: "admin"},
}

// pbmItem is one owned item a backup-agent step creates: replica-set scoped when memberID is empty.
type pbmItem struct {
	kind     string
	key      string
	memberID string
	secretID *string
	spec     []byte
}

// pbmUserItems are the role and user the create-user step makes on the replica set.
func pbmUserItems(params pbmParams) []pbmItem {
	return []pbmItem{
		{kind: "role", key: pbmRoleKey},
		{kind: "user", key: pbmUserKey, secretID: &params.PbmSecretID},
	}
}

// pbmMemberItems are the package and unit drop-in a member's install step puts on its host.
func pbmMemberItems(memberID string) []pbmItem {
	return []pbmItem{
		{kind: "package", key: pbmPackageName, memberID: memberID},
		{kind: "unit_dropin", key: pbmDropinPath, memberID: memberID},
	}
}

// pbmItemID derives a new item's id from its operation, scope and kind.
func pbmItemID(operationID string, item pbmItem) string {
	return installRecordID(operationID, "pbm:"+item.memberID+":"+item.kind)
}

// pbmItemMatch selects an item's live row by what and where it is, whichever operation recorded it.
func pbmItemMatch(params pbmParams, item pbmItem) (string, []any) {
	if item.memberID == "" {
		return "cluster_id = $1 AND kind = $2 AND natural_key = $3 AND replica_set_ref = $4 AND member_id IS NULL AND state <> 'removed'",
			[]any{params.ClusterID, item.kind, item.key, params.ReplicaSetID}
	}
	return "cluster_id = $1 AND kind = $2 AND natural_key = $3 AND member_id = $4 AND replica_set_ref IS NULL AND state <> 'removed'",
		[]any{params.ClusterID, item.kind, item.key, item.memberID}
}

// recordPbmItems records items in the given state, converging onto a live row an earlier install left.
func recordPbmItems(tx *reform.TX, op *models.OmOperation, params pbmParams, state models.OmOwnedItemState, items []pbmItem) error {
	for _, item := range items {
		where, args := pbmItemMatch(params, item)
		row, err := tx.SelectOneFrom(models.OmOwnedItemTable, "WHERE "+where, args...)
		if err == nil {
			err = convergePbmItem(tx, row.(*models.OmOwnedItem), item, state) //nolint:forcetypeassert
			if err != nil {
				return err
			}
			continue
		}
		if !errors.Is(err, reform.ErrNoRows) {
			return fmt.Errorf("failed to read owned item %s: %w", item.key, err)
		}
		created := &models.OmOwnedItem{
			ID:                 pbmItemID(op.ID, item),
			ClusterID:          params.ClusterID,
			Kind:               item.kind,
			NaturalKey:         item.key,
			Action:             models.OmOwnedCreated,
			Purpose:            pbmItemPurpose,
			State:              state,
			Spec:               item.spec,
			OnRelease:          models.OmOnReleaseKeep,
			SecretID:           item.secretID,
			CreatedByOperation: op.ID,
		}
		if item.memberID == "" {
			created.ReplicaSetRef = &params.ReplicaSetID
		} else {
			created.MemberID = &item.memberID
		}
		err = tx.Insert(created)
		if err != nil {
			return fmt.Errorf("failed to record owned item %s: %w", item.key, err)
		}
	}
	return nil
}

// convergePbmItem updates a live backup-agent row to what the step records; it never moves present back to planned.
func convergePbmItem(tx *reform.TX, row *models.OmOwnedItem, item pbmItem, state models.OmOwnedItemState) error {
	if row.Purpose != pbmItemPurpose {
		return fmt.Errorf("owned item %s is recorded for %s, not the backup agent", item.key, row.Purpose)
	}
	if state == models.OmOwnedPresent {
		row.State = models.OmOwnedPresent
	}
	if item.spec != nil {
		row.Spec = item.spec
	}
	if item.secretID != nil {
		row.SecretID = item.secretID
	}
	err := tx.Update(row)
	if err != nil {
		return fmt.Errorf("failed to update owned item %s: %w", item.key, err)
	}
	return nil
}

// markPbmItemsPresent moves planned items to present once the step that creates them succeeded.
func markPbmItemsPresent(tx *reform.TX, params pbmParams, items []pbmItem) error {
	for _, item := range items {
		where, args := pbmItemMatch(params, item)
		args = append(args, models.OmOwnedPresent, models.OmOwnedPlanned)
		_, err := tx.Exec(
			"UPDATE om_owned_items SET state = $5, updated_at = now() WHERE "+where+" AND state = $6", args...)
		if err != nil {
			return fmt.Errorf("failed to mark owned item %s present: %w", item.key, err)
		}
	}
	return nil
}

// recordPbmConnectionFile records the connection file a member's install step reports, with its protection form.
func recordPbmConnectionFile(tx *reform.TX, op *models.OmOperation, params pbmParams, memberID string, result pbmHostStepResult) error {
	if result.Path == "" || !pbmConnectionForms[result.Form] {
		return nil
	}
	spec, err := json.Marshal(pbmConnectionFileSpec{Form: result.Form})
	if err != nil {
		return fmt.Errorf("failed to encode the connection file spec: %w", err)
	}
	item := pbmItem{kind: "file", key: result.Path, memberID: memberID, spec: spec}
	return recordPbmItems(tx, op, params, models.OmOwnedPresent, []pbmItem{item})
}

// pbmConnectionFileSpec is a connection file item's spec: how the file protects the agent's password.
type pbmConnectionFileSpec struct {
	Form string `json:"form"`
}

// pbmConnectionForms are the connection file forms an install step reports, by the host's systemd version.
var pbmConnectionForms = map[string]bool{"encrypted": true, "load_credential": true, "group_file": true}

// removePbmItems marks the cluster's live backup-agent items removed by the operation: one member's when
// memberID is set, the replica set's user and role when replicaSetScoped is set, else every one.
func removePbmItems(tx *reform.TX, op *models.OmOperation, clusterID, memberID string, replicaSetScoped bool) error {
	query := "UPDATE om_owned_items SET state = $1, removed_by_operation = $2, before_secret_id = NULL, updated_at = now() " +
		"WHERE cluster_id = $3 AND purpose = $4 AND state <> $1"
	args := []any{models.OmOwnedRemoved, op.ID, clusterID, pbmItemPurpose}
	switch {
	case memberID != "":
		query += " AND member_id = $5"
		args = append(args, memberID)
	case replicaSetScoped:
		query += " AND replica_set_ref IS NOT NULL"
	}
	_, err := tx.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("failed to mark the backup agent's items removed: %w", err)
	}
	return nil
}

// livePbmItems counts the cluster's items of the purposes that are planned or present.
func livePbmItems(q *reform.Querier, clusterID string, purposes ...string) (int, error) {
	var count int
	err := q.QueryRow(
		"SELECT count(*) FROM om_owned_items WHERE cluster_id = $1 AND purpose = ANY($2) AND state <> $3",
		clusterID, pq.Array(purposes), models.OmOwnedRemoved).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count the backup agent's items: %w", err)
	}
	return count, nil
}

// deletePbmSecrets deletes the cluster's backup-agent user secrets, every generation.
func deletePbmSecrets(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("DELETE FROM om_secrets WHERE cluster_id = $1 AND purpose = $2", clusterID, pbmSecretPurpose)
	if err != nil {
		return fmt.Errorf("failed to delete the backup agent's secret: %w", err)
	}
	return nil
}

// pbmInstallOnSucceeded records PMM as the backup owner of a cluster that is still managed.
func pbmInstallOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	clusterID := pbmParamsOf(op).ClusterID
	var clusterStatus models.OmClusterStatus
	err := tx.QueryRow("SELECT status FROM om_clusters WHERE id = $1", clusterID).Scan(&clusterStatus)
	if err != nil {
		return fmt.Errorf("failed to read the cluster's status: %w", err)
	}
	if clusterStatus != models.OmClusterManaged {
		return nil
	}
	return setBackupOwner(tx, clusterID, backupOwnerOperations, op.ID)
}

// pbmInstallOnTerminal deletes the user's secret when an install ends before it could have created the user.
func pbmInstallOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	params := pbmParamsOf(op)
	var users int
	err := tx.QueryRow(
		"SELECT count(*) FROM om_owned_items WHERE cluster_id = $1 AND purpose = $2 AND kind = 'user' AND state <> $3",
		params.ClusterID, pbmItemPurpose, models.OmOwnedRemoved).Scan(&users)
	if err != nil {
		return fmt.Errorf("failed to read the backup agent's user: %w", err)
	}
	if users > 0 {
		return nil
	}
	return deletePbmSecrets(tx, params.ClusterID)
}

// pbmUninstallOnEnterRunning restarts the deadline when the uninstall is confirmed, however long it awaited.
func pbmUninstallOnEnterRunning(tx *reform.TX, op *models.OmOperation) error {
	return restartDeadline(tx, op.ID, pbmDeadline)
}

// pbmUninstallOnSucceeded settles the items of the members the plan stepped on and of the replica set, deletes the user's secret
// and the storage key typed for the cluster, and clears the cluster's backup owner.
func pbmUninstallOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	params := pbmParamsOf(op)
	for _, member := range params.Members {
		if !member.HostStep {
			continue
		}
		err := removePbmItems(tx, op, params.ClusterID, member.MemberID, false)
		if err != nil {
			return err
		}
	}
	err := removePbmItems(tx, op, params.ClusterID, "", true)
	if err != nil {
		return err
	}
	err = deletePbmSecrets(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = setBackupOwner(tx, params.ClusterID, "", op.ID)
	if err != nil {
		return err
	}
	return deleteClusterStorageKey(tx, params.ClusterID)
}

// setBackupOwner appends an accepted-state version with backup.owner set, or cleared when owner is empty, keeping the
// applied configuration only while PMM owns the agent; a cluster with no accepted state takes its owner at the first write.
func setBackupOwner(tx *reform.TX, clusterID, owner, operationID string) error {
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		return fmt.Errorf("failed to lock the cluster: %w", err)
	}
	state, err := currentAcceptedState(tx.Querier, clusterID)
	if err != nil || state == nil {
		return err
	}
	keepConfig := owner == backupOwnerOperations
	if state.Backup.Owner == owner && (keepConfig || state.Backup.Config == nil) {
		return nil
	}
	state.Backup.Owner = owner
	if !keepConfig {
		state.Backup.Config = nil
	}
	encoded, err := models.MarshalAcceptedState(state)
	if err != nil {
		return err
	}
	_, err = models.AppendClusterState(tx, clusterID, models.AcceptedStateSchemaVersion, encoded, operationID)
	return err
}

// currentAcceptedState reads the cluster's current accepted state, or nil when it has none yet.
func currentAcceptedState(q *reform.Querier, clusterID string) (*models.AcceptedState, error) {
	var version *int32
	err := q.QueryRow("SELECT state_version FROM om_clusters WHERE id = $1", clusterID).Scan(&version)
	if err != nil {
		return nil, fmt.Errorf("failed to read the cluster's state version: %w", err)
	}
	if version == nil {
		return nil, nil //nolint:nilnil
	}
	var document []byte
	err = q.QueryRow(
		"SELECT document FROM om_cluster_states WHERE cluster_id = $1 AND version = $2",
		clusterID, *version).Scan(&document)
	if err != nil {
		return nil, fmt.Errorf("failed to read the accepted state: %w", err)
	}
	return models.UnmarshalAcceptedState(document)
}

// acceptedBackupOwner reads the cluster's accepted backup owner, empty when it has none.
func acceptedBackupOwner(q *reform.Querier, clusterID string) (string, error) {
	state, err := currentAcceptedState(q, clusterID)
	if err != nil || state == nil {
		return "", err
	}
	return state.Backup.Owner, nil
}

// pbmInstallSucceeded reports whether the cluster's latest succeeded backup-agent operation is an install.
func pbmInstallSucceeded(q *reform.Querier, clusterID string) (bool, error) {
	var kind string
	err := q.QueryRow(
		"SELECT kind FROM om_operations WHERE cluster_id = $1 AND kind IN ($2, $3) AND status = $4 "+
			"ORDER BY finished_at DESC NULLS LAST, created_at DESC LIMIT 1",
		clusterID, pbmInstallKind, pbmUninstallKind, models.OmOperationSucceeded).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read the backup-agent operations: %w", err)
	}
	return kind == pbmInstallKind, nil
}

// pbmOwnedByOperations reports whether PMM's backup agent is present on the cluster.
func pbmOwnedByOperations(q *reform.Querier, clusterID string) (bool, error) {
	var present bool
	err := q.QueryRow(
		"SELECT EXISTS (SELECT 1 FROM om_owned_items WHERE cluster_id = $1 AND purpose = $2 AND state = $3)",
		clusterID, pbmItemPurpose, models.OmOwnedPresent).Scan(&present)
	if err != nil {
		return false, fmt.Errorf("failed to read the backup agent's items: %w", err)
	}
	return present, nil
}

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
	"fmt"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// releaseOnEnterRunning refuses to start a release while backup-agent work is open on the cluster, then restarts
// its deadline, however long the release awaited confirmation.
func releaseOnEnterRunning(tx *reform.TX, op *models.OmOperation) error {
	err := refuseClusterPbmWork(tx, releaseParamsOf(op).ClusterID)
	if err != nil {
		return err
	}
	return restartDeadline(tx, op.ID, releaseDeadlineOf(op))
}

// refuseClusterPbmWork row-locks the cluster, which a backup-agent trigger also locks, then refuses open backup-agent work.
func refuseClusterPbmWork(tx *reform.TX, clusterID string) error {
	err := lockReleasedCluster(tx, clusterID)
	if err != nil {
		return err
	}
	return refusePbmWork(tx, clusterID)
}

// lockReleasedCluster row-locks the cluster a release is about.
func lockReleasedCluster(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		return fmt.Errorf("failed to lock cluster %s: %w", clusterID, err)
	}
	return nil
}

// releaseOnSucceeded finalises a release once its steps have dropped PMM's automation user: it settles the cluster's
// own items, secrets and backup settings, hands over its backup agent, returns it to monitored, and clears its attention.
func releaseOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	params := releaseParamsOf(op)
	// A backup storage change row-locks the cluster too, so none lands between the settings delete and the hand-back.
	err := lockReleasedCluster(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = settleReleasedItems(tx, op, params.ClusterID)
	if err != nil {
		return err
	}
	err = handOverBackupAgent(tx, op, params.ClusterID)
	if err != nil {
		return err
	}
	err = deleteClusterOwnSecrets(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = deleteClusterBackupSettings(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = deleteClusterRestoreChecks(tx, params.ClusterID)
	if err != nil {
		return err
	}
	err = handBackToMonitored(tx, op, params)
	if err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM om_attention WHERE cluster_id = $1", params.ClusterID)
	return err
}

// settleReleasedItems marks every live owned item whose release policy removes or reverts it as removed,
// clearing before_secret_id to lift the RESTRICT; a keep or ask item keeps its row and its on-cluster state.
func settleReleasedItems(tx *reform.TX, op *models.OmOperation, clusterID string) error {
	_, err := tx.Exec(
		"UPDATE om_owned_items SET state = $1, before_secret_id = NULL, removed_by_operation = $2, updated_at = now() "+
			"WHERE cluster_id = $3 AND state <> $1 AND on_release IN ($4, $5)",
		models.OmOwnedRemoved, op.ID, clusterID, models.OmOnReleaseRemove, models.OmOnReleaseRevert)
	return err
}

// handOverBackupAgent records a backup agent PMM installed as the customer's, since release leaves it running.
func handOverBackupAgent(tx *reform.TX, op *models.OmOperation, clusterID string) error {
	present, err := pbmOwnedByOperations(tx.Querier, clusterID)
	if err != nil || !present {
		return err
	}
	return setBackupOwner(tx, clusterID, backupOwnerExternal, op.ID)
}

// deleteClusterOwnSecrets deletes PMM's own Operations secrets for the cluster (automation, keyfile, TLS,
// every generation); a contributor's owner_kind-set secret survives, and the host keyFile on disk is untouched.
func deleteClusterOwnSecrets(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec(
		"DELETE FROM om_secrets WHERE cluster_id = $1 AND owner_kind IS NULL",
		clusterID)
	return err
}

// deleteClusterBackupSettings deletes the cluster's own backup settings and the hold on its schedules, so a later import starts
// from the inherited ones rather than a storage that pointed at the backup agent PMM handed over.
func deleteClusterBackupSettings(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("DELETE FROM om_settings WHERE cluster_id = $1 AND key LIKE 'backup.%'", clusterID)
	if err != nil {
		return fmt.Errorf("failed to delete the backup settings of cluster %s: %w", clusterID, err)
	}
	_, err = models.ReleaseOmBackupSchedules(tx, clusterID)
	return err
}

// handBackToMonitored returns the released cluster to monitored: an imported cluster tombstones so the
// sweep re-adds it, while an installed cluster keeps its rows and flips managed back to monitored.
func handBackToMonitored(tx *reform.TX, op *models.OmOperation, params releaseParams) error {
	if params.Origin == string(models.OmClusterInstalled) {
		_, err := tx.Exec(
			"UPDATE om_clusters SET status = $1, updated_at = now() WHERE id = $2 AND status = $3",
			models.OmClusterMonitored, params.ClusterID, models.OmClusterManaged)
		return err
	}
	return tombstoneCluster(tx, op, params.ClusterID)
}

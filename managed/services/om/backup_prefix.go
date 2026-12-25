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
	"path"
	"strings"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// fixedBackupPrefix returns the storage path a cluster's first backup fixed, empty before it.
func fixedBackupPrefix(q *reform.Querier, clusterID string) (string, error) {
	state, err := currentAcceptedState(q, clusterID)
	if err != nil || state == nil || state.Backup.Prefix == nil {
		return "", err
	}
	return state.Backup.Prefix.Value, nil
}

// appliedBackupPrefix returns the path under its storage that the applied configuration keeps a cluster's backups at.
func appliedBackupPrefix(q *reform.Querier, clusterID string, applied *models.AcceptedBackupConfig) (string, error) {
	unknown := fmt.Errorf("the configuration PMM applied to cluster %s names no storage path", clusterID)
	if applied == nil {
		return "", unknown
	}
	prefix, _ := pbmLeaf(applied.Document, "storage.s3.prefix").(string)
	if pbmLeaf(applied.Document, "storage.type") == storageTypeFilesystem {
		configure, _, err := getOperation(q, applied.OperationID)
		if err != nil {
			return "", fmt.Errorf("failed to read configure %s: %w", applied.OperationID, err)
		}
		sealed := pbmParamsOf(configure).Configure
		if sealed == nil || sealed.StorageDirectory == "" {
			return "", unknown
		}
		full, _ := pbmLeaf(applied.Document, "storage.filesystem.path").(string)
		directory := strings.TrimSuffix(path.Clean(sealed.StorageDirectory), "/") + "/"
		prefix, _ = strings.CutPrefix(full, directory)
		if prefix == full {
			return "", unknown
		}
	}
	if prefix == "" {
		return "", unknown
	}
	return prefix, nil
}

// fixBackupPrefix records the storage path of a cluster's first backup, which no later backup changes.
func fixBackupPrefix(tx *reform.TX, clusterID string, prefix models.AcceptedBackupPrefix) error {
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		return fmt.Errorf("failed to lock the cluster: %w", err)
	}
	state, err := currentAcceptedState(tx.Querier, clusterID)
	if err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("cluster %s has no accepted state to fix its storage path in", clusterID)
	}
	if state.Backup.Prefix != nil {
		return nil
	}
	state.Backup.Prefix = &prefix
	encoded, err := models.MarshalAcceptedState(state)
	if err != nil {
		return err
	}
	_, err = models.AppendClusterState(tx, clusterID, models.AcceptedStateSchemaVersion, encoded, prefix.OperationID)
	return err
}

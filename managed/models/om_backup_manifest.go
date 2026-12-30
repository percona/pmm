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

package models

import (
	"fmt"
	"time"

	"github.com/lib/pq"
	"gopkg.in/reform.v1"
)

//go:generate go tool reform

// OmBackupNamespacesSource says where a manifest's list of namespaces comes from.
type OmBackupNamespacesSource string

// Namespace sources: the backup's own files, or the cluster when those could not be read.
const (
	OmBackupNamespacesArchive = OmBackupNamespacesSource("archive")
	OmBackupNamespacesLive    = OmBackupNamespacesSource("live")
)

// OmBackupManifest is the namespaces a backup holds, with their options and indexes as the cluster had them.
//
//reform:om_backup_manifests
type OmBackupManifest struct {
	BackupID         string                   `reform:"backup_id,pk"`
	NamespacesSource OmBackupNamespacesSource `reform:"namespaces_source"`
	Manifest         []byte                   `reform:"manifest"`
	NamespaceCount   int32                    `reform:"namespace_count"`
	IndexCount       int32                    `reform:"index_count"`
	Truncated        bool                     `reform:"truncated"`
	CapturedAt       time.Time                `reform:"captured_at"`
	// Users and Roles are the names of the users and roles the cluster had, null when they were not recorded.
	Users []byte `reform:"users"`
	Roles []byte `reform:"roles"`
	// StructureChangesAfter and AccountChangesAfter count the changes of collections and indexes, and of users and roles,
	// between the backup's last write and the reading of the manifest; null when that is not known.
	StructureChangesAfter *int32 `reform:"structure_changes_after"`
	AccountChangesAfter   *int32 `reform:"account_changes_after"`
	// ChangedDuring names the namespaces that came or went while the backup ran, null when that is not known.
	ChangedDuring []byte `reform:"changed_during"`
	// NamespacesAtRisk names the namespaces of which the backup may lack data, and RestoreMayStop those that can stop a restore
	// halfway, null when that is not known.
	NamespacesAtRisk []byte `reform:"namespaces_at_risk"`
	RestoreMayStop   []byte `reform:"restore_may_stop"`
}

// BeforeInsert implements reform.BeforeInserter.
func (m *OmBackupManifest) BeforeInsert() error {
	if m.CapturedAt.IsZero() {
		m.CapturedAt = Now()
	}
	return nil
}

// AfterFind implements reform.AfterFinder.
func (m *OmBackupManifest) AfterFind() error {
	m.CapturedAt = m.CapturedAt.UTC()
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmBackupManifest)(nil)
	_ reform.AfterFinder    = (*OmBackupManifest)(nil)
)

// OmBackupsWithManifest returns which of the backups have a manifest.
func OmBackupsWithManifest(q *reform.Querier, backupIDs []string) (map[string]bool, error) {
	rows, err := q.Query("SELECT backup_id FROM om_backup_manifests WHERE backup_id::text = ANY($1)", pq.Array(backupIDs))
	if err != nil {
		return nil, fmt.Errorf("failed to read which backups have a manifest: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		err = rows.Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("failed to scan a backup with a manifest: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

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
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
	"gopkg.in/reform.v1"
)

//go:generate go tool reform

// OmBackupStatus is what PMM knows of a backup.
type OmBackupStatus string

// Backup statuses; the cluster's storage does not list a missing backup, and PMM deleted a deleted one.
const (
	OmBackupRunning   = OmBackupStatus("running")
	OmBackupDone      = OmBackupStatus("done")
	OmBackupFailed    = OmBackupStatus("failed")
	OmBackupCancelled = OmBackupStatus("cancelled")
	OmBackupMissing   = OmBackupStatus("missing")
	OmBackupDeleted   = OmBackupStatus("deleted")
)

// OmBackupOrigin says how PMM came to know a backup.
type OmBackupOrigin string

// Backup origins: taken by a PMM operation that a person or a schedule started, or seen in the cluster's storage.
const (
	OmBackupOnDemand  = OmBackupOrigin("on_demand")
	OmBackupScheduled = OmBackupOrigin("scheduled")
	OmBackupFound     = OmBackupOrigin("found")
)

// omBackupNameLayout is the UTC time of its start that Percona Backup for MongoDB names a backup by.
const omBackupNameLayout = "2006-01-02T15:04:05Z"

// omBackupOldest and omBackupAhead bound the times PMM takes from a backup, whose hosts may have a wrong clock.
var omBackupOldest = time.Date(2015, time.January, 1, 0, 0, 0, 0, time.UTC)

const omBackupAhead = 24 * time.Hour

// OmBackup is one backup of a managed cluster, kept after the backup is gone.
//
//reform:om_backups
type OmBackup struct {
	ID                string         `reform:"id,pk"`
	ClusterID         string         `reform:"cluster_id"`
	Name              string         `reform:"name"`
	BackupType        string         `reform:"backup_type"`
	Origin            OmBackupOrigin `reform:"origin"`
	OperationID       *string        `reform:"operation_id"`
	Status            OmBackupStatus `reform:"status"`
	PbmStatus         string         `reform:"pbm_status"`
	SizeBytes         *int64         `reform:"size_bytes"`
	StartedAt         *time.Time     `reform:"started_at"`
	FinishedAt        *time.Time     `reform:"finished_at"`
	RestoreTo         *time.Time     `reform:"restore_to"`
	PbmVersion        *string        `reform:"pbm_version"`
	MongodbVersion    *string        `reform:"mongodb_version"`
	Warnings          []byte         `reform:"warnings"`
	FirstSeenAt       time.Time      `reform:"first_seen_at"`
	LastSeenAt        *time.Time     `reform:"last_seen_at"`
	MissingSince      *time.Time     `reform:"missing_since"`
	DeleteOperationID *string        `reform:"delete_operation_id"`
	DeletedAt         *time.Time     `reform:"deleted_at"`
	// RuleID is the policy rule whose retention the backup is kept by.
	RuleID *string `reform:"rule_id"`
	// CleanupUnconfirmed says that the backup does not go for its rule before a person confirms it.
	CleanupUnconfirmed bool `reform:"cleanup_unconfirmed"`

	CreatedAt time.Time `reform:"created_at"`
	UpdatedAt time.Time `reform:"updated_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (b *OmBackup) BeforeInsert() error {
	now := Now()
	b.CreatedAt = now
	b.UpdatedAt = now
	if b.FirstSeenAt.IsZero() {
		b.FirstSeenAt = now
	}
	if b.Warnings == nil {
		b.Warnings = []byte("[]")
	}
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (b *OmBackup) BeforeUpdate() error {
	b.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (b *OmBackup) AfterFind() error {
	b.FirstSeenAt = b.FirstSeenAt.UTC()
	b.CreatedAt = b.CreatedAt.UTC()
	b.UpdatedAt = b.UpdatedAt.UTC()
	for _, t := range []**time.Time{&b.StartedAt, &b.FinishedAt, &b.RestoreTo, &b.LastSeenAt, &b.MissingSince, &b.DeletedAt} {
		if *t != nil {
			*t = new((*t).UTC())
		}
	}
	return nil
}

// WarningCodes returns the codes of what a reader of the backup should know about it.
func (b *OmBackup) WarningCodes() ([]string, error) {
	var codes []string
	err := json.Unmarshal(b.Warnings, &codes)
	if err != nil {
		return nil, fmt.Errorf("failed to read the warnings of backup %s: %w", b.ID, err)
	}
	return codes, nil
}

// OmBackupTimeSane reports whether a time can be one of a backup: from 2015 to a day from now.
func OmBackupTimeSane(at time.Time) bool {
	return !at.Before(omBackupOldest) && !at.After(time.Now().Add(omBackupAhead))
}

// OmBackupNameTime returns the start time a backup's name states, false for a name of another form or of a time no
// backup can have.
func OmBackupNameTime(name string) (time.Time, bool) {
	start, err := time.Parse(omBackupNameLayout, name)
	if err != nil || start.Format(omBackupNameLayout) != name || !OmBackupTimeSane(start) {
		return time.Time{}, false
	}
	return start, true
}

// FindOmBackupByName returns a cluster's backup by its name, deleted ones included, or ErrNotFound.
func FindOmBackupByName(q *reform.Querier, clusterID, name string) (*OmBackup, error) {
	backup := &OmBackup{}
	err := q.SelectOneTo(backup, "WHERE cluster_id = $1 AND name = $2", clusterID, name)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find backup %s of cluster %s: %w", name, clusterID, err)
	}
	return backup, nil
}

// FindOmBackupByID returns a backup by PMM's id of it, deleted ones included, or ErrNotFound.
func FindOmBackupByID(q *reform.Querier, id string) (*OmBackup, error) {
	backup := &OmBackup{ID: id}
	err := q.Reload(backup)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find backup %s: %w", id, err)
	}
	return backup, nil
}

// ListOmBackups returns a page of a cluster's backups that PMM has not deleted, newest first, and how many there are;
// a page size of 0 returns them all.
func ListOmBackups(q *reform.Querier, clusterID string, pageIndex, pageSize int) ([]*OmBackup, int, error) {
	const listed = "WHERE cluster_id = $1 AND deleted_at IS NULL"
	total, err := q.Count(OmBackupTable, listed, clusterID)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count the backups of cluster %s: %w", clusterID, err)
	}
	tail, args := listed+" ORDER BY started_at DESC, name DESC", []any{clusterID}
	if pageSize > 0 {
		tail += " LIMIT $2 OFFSET $3"
		args = append(args, pageSize, int64(pageIndex)*int64(pageSize))
	}
	rows, err := q.SelectAllFrom(OmBackupTable, tail, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list the backups of cluster %s: %w", clusterID, err)
	}
	backups := make([]*OmBackup, len(rows))
	for i, row := range rows {
		backups[i] = row.(*OmBackup) //nolint:forcetypeassert
	}
	return backups, total, nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmBackup)(nil)
	_ reform.BeforeUpdater  = (*OmBackup)(nil)
	_ reform.AfterFinder    = (*OmBackup)(nil)
)

// ListOmBackupsOfRules returns the backups on a cluster that the rules' retention keeps and PMM did not delete.
func ListOmBackupsOfRules(q *reform.Querier, clusterID string, ruleIDs []string) ([]*OmBackup, error) {
	return selectOmBackups(q, "WHERE cluster_id = $1 AND deleted_at IS NULL AND rule_id::text = ANY($2)", clusterID, pq.Array(ruleIDs))
}

func selectOmBackups(q *reform.Querier, tail string, args ...any) ([]*OmBackup, error) {
	rows, err := q.SelectAllFrom(OmBackupTable, tail, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list backups: %w", err)
	}
	backups := make([]*OmBackup, len(rows))
	for i, row := range rows {
		backups[i] = row.(*OmBackup) //nolint:forcetypeassert
	}
	return backups, nil
}

// SetOmBackupsUnconfirmed sets whether backups wait for a person to confirm that they go.
func SetOmBackupsUnconfirmed(tx *reform.TX, ids []string, unconfirmed bool) error {
	_, err := tx.Exec("UPDATE om_backups SET cleanup_unconfirmed = $1, updated_at = $2 WHERE id::text = ANY($3)", unconfirmed, Now(), pq.Array(ids))
	if err != nil {
		return fmt.Errorf("failed to set which backups wait for a confirmation: %w", err)
	}
	return nil
}

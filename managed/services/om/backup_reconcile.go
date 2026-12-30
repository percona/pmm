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
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const (
	factPbmClusterSnapshots        = "pbm.cluster.snapshots"
	factPbmClusterBackupsTruncated = "pbm.cluster.backups_truncated"
)

// backupNewFor is how long a backup PMM has just learned of may be absent from a read before it counts as missing.
const backupNewFor = 2 * time.Minute

// backupFoundAhead is how far ahead of PMM's clock the time in the name of a backup may be for PMM to record it as found.
const backupFoundAhead = 5 * time.Minute

// backupTypes are the types of the backups PMM records.
var backupTypes = []string{backupTypeLogical, "physical", backupTypeIncremental, "external"}

// Bounds of the records of the backups PMM found in a cluster's storage.
const (
	backupFoundLimit   = 2000
	backupMissingKeep  = 30 * 24 * time.Hour
	backupMaxSizeBytes = 1 << 60
)

// scannedBackups is one read of the backups PBM lists for a cluster.
type scannedBackups struct {
	at time.Time
	// complete says that a backup the read does not hold is not in the storage.
	complete bool
	// names are the names of every backup the read lists, byName the ones it says enough of to record.
	names  map[string]struct{}
	byName map[string]scannedBackup
}

// scannedBackup is one backup of a read, its status in PBM's own word and why PBM shows it in error.
type scannedBackup struct {
	backupType string
	status     string
	errorCode  string
	size       *int64
	restoreTo  *time.Time
	pbmVersion string
	selective  *bool
}

// reconcileBackups brings the backup records of each managed cluster in line with its latest backup read, once a read.
func (s *ScanScheduler) reconcileBackups(ctx context.Context, clusterIDs []string) {
	if s.reader == nil {
		return
	}
	reconciled := make(map[string]time.Time, len(clusterIDs))
	for _, clusterID := range clusterIDs {
		if ctx.Err() != nil {
			return
		}
		last := s.backupsReconciled[clusterID]
		at, err := s.reconcileClusterBackups(ctx, clusterID, last)
		if err != nil {
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to reconcile backup records")
			at = last
		}
		reconciled[clusterID] = at
	}
	s.backupsReconciled = reconciled
}

// reconcileClusterBackups reconciles a cluster's records with its latest read and returns the read's time; a read no
// newer than last, or one that did not get the backups, changes nothing.
func (s *ScanScheduler) reconcileClusterBackups(ctx context.Context, clusterID string, last time.Time) (time.Time, error) {
	facts, _, err := s.reader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return last, err
	}
	read, skipped, err := scannedBackupsOf(facts)
	if err != nil || read == nil || !read.at.After(last) {
		return last, err
	}
	if skipped > 0 {
		s.l.WithField("cluster_id", clusterID).Debugf("skipped %d backups with a name or type PMM does not record", skipped)
	}
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return recordScannedBackups(tx, clusterID, read)
	})
	if err != nil {
		return last, err
	}
	return read.at, nil
}

// scannedBackupsOf returns the backups a cluster's facts hold and how many it left out, or nil when the read did not get
// them.
func scannedBackupsOf(facts map[string]any) (*scannedBackups, int, error) {
	at, ok := factTime(facts, factPbmClusterReadAt)
	if factString(facts, factPbmClusterState) != pbmStateRead || !ok || facts[factPbmClusterSnapshots] == nil {
		return nil, 0, nil
	}
	listed, ok := facts[factPbmClusterSnapshots].([]any)
	if !ok {
		return nil, 0, errors.New("the backups read are not a list")
	}
	running := pbmRunning(facts)
	read := &scannedBackups{
		at:       at,
		complete: !factBool(facts, factPbmClusterBackupsTruncated) && (running == nil || running.GetType() != pbmRunningResync),
		names:    make(map[string]struct{}, len(listed)),
		byName:   make(map[string]scannedBackup, len(listed)),
	}
	skipped := 0
	for _, entry := range listed {
		fields, _ := entry.(map[string]any)
		name := factString(fields, "name")
		_, named := models.OmBackupNameTime(name)
		if named {
			read.names[name] = struct{}{}
		}
		backup := scannedBackupOf(fields)
		if !named || !slices.Contains(backupTypes, backup.backupType) {
			skipped++
			continue
		}
		read.byName[name] = backup
	}
	return read, skipped, nil
}

// scannedBackupOf returns what a read says of one backup, without the values no backup can have.
func scannedBackupOf(fields map[string]any) scannedBackup {
	backup := scannedBackup{
		backupType: factString(fields, "type"), status: factString(fields, "status"), errorCode: factString(fields, "error_code"),
	}
	size, ok := fields["size"].(float64)
	if ok && size >= 0 && size < backupMaxSizeBytes {
		backup.size = new(int64(size))
	}
	restoreTo, ok := fields["restore_to"].(float64)
	if ok && restoreTo > 0 && restoreTo < math.MaxUint32 {
		backup.restoreTo = unixTime(new(int64(restoreTo)))
	}
	version := factString(fields, "pbm_version")
	if backupVersion.MatchString(version) {
		backup.pbmVersion = version
	}
	selective, ok := fields["selective"].(bool)
	if ok {
		backup.selective = &selective
	}
	return backup
}

// recordScannedBackups updates a cluster's records from a read, inserts the backups PMM does not know, marks the ones
// gone from the storage and drops the found ones past their bounds.
func recordScannedBackups(tx *reform.TX, clusterID string, read *scannedBackups) error {
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	watchedRun, err := watchedBackupRun(tx, clusterID)
	if err != nil {
		return err
	}
	rows, err := tx.SelectAllFrom(models.OmBackupTable, "WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to read the backup records: %w", err)
	}
	incomplete, err := findClusterAttention(tx.Querier, clusterID, AttentionRestoreIncomplete)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(rows))
	var seen []string
	for _, row := range rows {
		backup := row.(*models.OmBackup) //nolint:forcetypeassert
		known[backup.Name] = struct{}{}
		before := *backup
		watched := watchedRun != "" && backup.OperationID != nil && *backup.OperationID == watchedRun
		listed, err := reconcileBackup(backup, read, watched)
		if err != nil {
			return err
		}
		if listed {
			seen = append(seen, backup.ID)
		}
		if reflect.DeepEqual(before, *backup) {
			continue
		}
		err = saveBackup(tx, backup)
		if err != nil {
			return err
		}
	}
	for name, scanned := range read.byName {
		_, ok := known[name]
		if ok {
			continue
		}
		startedAt, _ := models.OmBackupNameTime(name)
		if startedAt.After(time.Now().Add(backupFoundAhead)) {
			continue
		}
		backup := &models.OmBackup{
			ID: uuid.New().String(), ClusterID: clusterID, Name: name, BackupType: scanned.backupType, Origin: models.OmBackupFound,
			StartedAt: &startedAt, LastSeenAt: &read.at,
		}
		err = applyScannedBackup(backup, scanned)
		if err != nil {
			return err
		}
		err = setBackupWarning(backup, backupWarningPartlyRestored, incomplete.covers(startedAt))
		if err != nil {
			return err
		}
		err = tx.Insert(backup)
		if err != nil {
			return fmt.Errorf("failed to record backup %s: %w", name, err)
		}
	}
	_, err = tx.Exec("UPDATE om_backups SET last_seen_at = $1 WHERE id = ANY($2)", read.at, pq.Array(seen))
	if err != nil {
		return fmt.Errorf("failed to record when backups were seen: %w", err)
	}
	return dropFoundBackups(tx, clusterID)
}

// reconcileBackup changes a record to what a read newer than its last sight says, and reports whether the read lists it;
// a deleted one comes back once a complete read made well after the delete still lists it, and is never missing.
func reconcileBackup(backup *models.OmBackup, read *scannedBackups, watched bool) (bool, error) {
	if backup.LastSeenAt != nil && !read.at.After(*backup.LastSeenAt) {
		return false, nil
	}
	_, listed := read.names[backup.Name]
	scanned, usable := read.byName[backup.Name]
	switch {
	case backup.DeletedAt != nil:
		if !usable || !read.complete || !read.at.After(backup.DeletedAt.Add(backupNewFor)) {
			return false, nil
		}
		backup.DeletedAt, backup.DeleteOperationID, backup.Status = nil, nil, models.OmBackupMissing
	case backup.DeleteOperationID != nil:
		return false, nil
	}
	if listed {
		if watched || !usable {
			return true, nil
		}
		return true, applyScannedBackup(backup, scanned)
	}
	if watched || !read.complete || backup.Status == models.OmBackupMissing || !read.at.After(backup.FirstSeenAt.Add(backupNewFor)) {
		return false, nil
	}
	backup.Status, backup.MissingSince = models.OmBackupMissing, new(models.Now())
	return false, setBackupWarning(backup, backupWarningStalled, false)
}

// dropFoundBackups forgets the found backups that have long been missing and those beyond the newest backupFoundLimit,
// the missing ones first, with their restore checks; one a delete holds or may have damaged stays and does not count.
func dropFoundBackups(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("DELETE FROM om_backups WHERE cluster_id = $1 AND origin = $2 AND delete_operation_id IS NULL "+
		"AND NOT warnings @> $5 AND (missing_since < $3 OR id IN (SELECT id FROM om_backups WHERE cluster_id = $1 AND origin = $2 "+
		"AND delete_operation_id IS NULL AND NOT warnings @> $5 "+
		"ORDER BY missing_since IS NOT NULL, started_at DESC, id OFFSET $4))",
		clusterID, models.OmBackupFound, models.Now().Add(-backupMissingKeep), backupFoundLimit,
		string(encodeJSON([]string{backupWarningDeleteSent})))
	if err != nil {
		return fmt.Errorf("failed to drop old backup records: %w", err)
	}
	return dropOrphanedRestoreChecks(tx, clusterID)
}

// watchedBackupRun returns the cluster's on-demand backup whose steps keep its record, or empty when there is none; a
// failed one no longer reads PBM.
func watchedBackupRun(tx *reform.TX, clusterID string) (string, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM om_operations WHERE kind = $1 AND cluster_id = $2 "+
		"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'failed')", backupRunKind, clusterID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the open backup: %w", err)
	}
	return id, nil
}

// applyScannedBackup sets what a read says of a backup, a value the read lacks aside; PBM shows a finished backup in
// error when the cluster no longer matches it, so a done one stays done.
func applyScannedBackup(backup *models.OmBackup, scanned scannedBackup) error {
	reported := backupRecordStatus(scanned.status)
	ended := backup.Status == models.OmBackupDone || (backup.Status == models.OmBackupMissing && backup.RestoreTo != nil)
	if reported == models.OmBackupFailed && (ended || scanned.errorCode == backupErrorIncompatible) {
		reported = models.OmBackupDone
	}
	backup.Status, backup.PbmStatus, backup.BackupType = reported, backupPbmStatus(scanned.status), scanned.backupType
	backup.MissingSince = nil
	if scanned.pbmVersion != "" {
		backup.PbmVersion = &scanned.pbmVersion
	}
	if backup.Status == models.OmBackupDone {
		backup.SizeBytes, backup.RestoreTo = cmp.Or(scanned.size, backup.SizeBytes), cmp.Or(scanned.restoreTo, backup.RestoreTo)
	}
	stalled := backup.Status == models.OmBackupFailed && scanned.errorCode == backupErrorStalled
	err := setBackupWarning(backup, backupWarningStalled, stalled)
	if err != nil {
		return err
	}
	incompatible := scanned.errorCode == backupErrorIncompatible
	err = setBackupWarning(backup, backupWarningIncompatible, incompatible)
	if err != nil {
		return err
	}
	inError := backup.Status == models.OmBackupDone && backupRecordStatus(scanned.status) == models.OmBackupFailed && !incompatible
	err = setBackupWarning(backup, backupWarningPbmError, inError)
	if err != nil || scanned.selective == nil {
		return err
	}
	return setBackupWarning(backup, backupWarningSelective, *scanned.selective)
}

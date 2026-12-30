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
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// Warning codes PMM gives a backup's record itself.
const (
	// A lost start's backup that PMM found in PBM's list.
	backupWarningAdopted = "start_adopted"
	// A backup of some namespaces only.
	backupWarningSelective = "selective"
	// A backup PBM will not restore to the cluster as it is.
	backupWarningIncompatible = "incompatible"
	// A failed backup that may still run, as PBM only shows no sign of its agent.
	backupWarningStalled = "stalled"
	// A backup without a namespace that existed when it ended.
	backupWarningNamespacesMissing = backupReasonNamespacesMissing
	// A backup that was taken outside PMM while a restore had left the cluster half done.
	backupWarningPartlyRestored = "cluster_partly_restored"
	// A finished backup that PBM shows with an error, as when it cannot read all of its files.
	backupWarningPbmError = "pbm_error"
	// A backup of which PMM sent a delete that did not succeed, so that PMM does not know whether all of its files are there.
	backupWarningDeleteSent = "delete_sent"
)

// Warning codes of a manifest: collections or indexes were changed while the backup ran, or that could not be told.
const (
	backupWarningDDL        = "ddl_during_backup" //nolint:gosec
	backupWarningDDLUnknown = "ddl_unknown"
)

// Warning codes PMM gives for the lists of a manifest: namespaces of which the backup may lack data, and those that can stop
// its restore after the current data is deleted.
const (
	backupWarningAtRisk  = "namespaces_at_risk"
	backupWarningMayStop = "restore_may_stop"
)

// backupRecordWarnings are the codes that the warnings of a manifest neither give nor take off.
var backupRecordWarnings = []string{
	backupWarningAdopted, backupWarningSelective, backupWarningIncompatible, backupWarningStalled, backupWarningNamespacesMissing,
	backupWarningPartlyRestored, backupWarningDeleteSent, backupWarningPbmError,
}

// backupVersion matches the version of a PBM or MongoDB release or package.
var backupVersion = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,3}[0-9A-Za-z.+~-]{0,32}$`)

// backupRecordStatus maps the status om_backup gives a backup to the record's; one not ended is running.
func backupRecordStatus(reported string) models.OmBackupStatus {
	switch reported {
	case "done":
		return models.OmBackupDone
	case "error":
		return models.OmBackupFailed
	case "canceled":
		return models.OmBackupCancelled
	}
	return models.OmBackupRunning
}

// backupPbmStatus returns a status in PBM's own word, or unknown when it is not one word.
func backupPbmStatus(word string) string {
	if !backupStatusWord.MatchString(word) {
		return backupStatusUnknown
	}
	return word
}

// lockBackupRecords locks the cluster, which every writer of its backup records does first.
func lockBackupRecords(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		return fmt.Errorf("failed to lock the cluster: %w", err)
	}
	return nil
}

// recordStartedBackup records the backup an operation started, claiming the record a scan may have made of it first, and
// marks one that was adopted.
func recordStartedBackup(tx *reform.TX, op *models.OmOperation, params pbmParams, name string, adopted bool) error {
	err := lockBackupRecords(tx, params.ClusterID)
	if err != nil {
		return err
	}
	origin := models.OmBackupOnDemand
	if op.Trigger == models.OmTriggerSchedule {
		origin = models.OmBackupScheduled
	}
	var ruleID *string
	if params.Run.RuleID != "" {
		ruleID = &params.Run.RuleID
	}
	backup, err := models.FindOmBackupByName(tx.Querier, params.ClusterID, name)
	if errors.Is(err, models.ErrNotFound) {
		startedAt, _ := models.OmBackupNameTime(name)
		backup = &models.OmBackup{
			ID: uuid.New().String(), ClusterID: params.ClusterID, Name: name, BackupType: params.Run.Type,
			Origin: origin, OperationID: &op.ID, Status: models.OmBackupRunning, PbmStatus: backupStatusUnknown,
			StartedAt: &startedAt, RuleID: ruleID,
		}
		err = setBackupWarning(backup, backupWarningAdopted, adopted)
		if err != nil {
			return err
		}
		err = tx.Insert(backup)
		if err != nil {
			return fmt.Errorf("failed to record backup %s: %w", name, err)
		}
		return nil
	}
	if err != nil {
		return err
	}
	backup.Origin, backup.OperationID, backup.RuleID = origin, &op.ID, ruleID
	err = setBackupWarning(backup, backupWarningAdopted, adopted)
	if err != nil {
		return err
	}
	return saveBackup(tx, backup)
}

// recordObservedBackup updates a backup's record from a describe; PBM gives sizes and the last write only once done.
func recordObservedBackup(tx *reform.TX, clusterID, name string, found *pbmHostStepResult) error {
	return updateBackup(tx, clusterID, name, func(backup *models.OmBackup) error {
		backup.Status, backup.PbmStatus = backupRecordStatus(found.Status), backupPbmStatus(found.PbmStatus)
		backup.LastSeenAt, backup.MissingSince = new(models.Now()), nil
		if backupVersion.MatchString(found.PbmVersion) {
			backup.PbmVersion = &found.PbmVersion
		}
		if backupVersion.MatchString(found.MongodbVersion) {
			backup.MongodbVersion = &found.MongodbVersion
		}
		startedAt := unixTime(found.Start)
		if startedAt != nil {
			backup.StartedAt = startedAt
		}
		if backup.Status != models.OmBackupRunning {
			backup.FinishedAt = unixTime(found.Finish)
		}
		if backup.Status == models.OmBackupDone {
			backup.SizeBytes, backup.RestoreTo = found.Size, unixTime(found.LastWrite)
		}
		err := setBackupWarning(backup, backupWarningStalled, false)
		if err != nil || found.Selective == nil {
			return err
		}
		return setBackupWarning(backup, backupWarningSelective, *found.Selective)
	})
}

// recordMissingBackup marks a backup PBM does not know.
func recordMissingBackup(tx *reform.TX, clusterID, name string) error {
	return updateBackup(tx, clusterID, name, func(backup *models.OmBackup) error {
		backup.Status, backup.MissingSince = models.OmBackupMissing, new(models.Now())
		return setBackupWarning(backup, backupWarningStalled, false)
	})
}

// recordStalledBackup marks failed and stalled a backup whose agent PBM has long not heard from, until a later read shows
// how it goes on.
func recordStalledBackup(tx *reform.TX, clusterID, name string) error {
	return updateBackup(tx, clusterID, name, func(backup *models.OmBackup) error {
		backup.Status, backup.PbmStatus = models.OmBackupFailed, "error"
		return setBackupWarning(backup, backupWarningStalled, true)
	})
}

// recordBackupManifest records what a backup holds, over what an earlier read did, and its warnings beside the ones PMM
// gave the record itself.
func recordBackupManifest(tx *reform.TX, clusterID, name string, found *pbmHostStepResult) error {
	for _, namespace := range found.Namespaces {
		for i, index := range namespace.Indexes {
			namespace.Indexes[i].HasCollation, namespace.Indexes[i].Collation = index.Collation != nil, nil
		}
	}
	manifest, err := json.Marshal(found.Namespaces)
	if err != nil {
		return fmt.Errorf("failed to encode the manifest of backup %s: %w", name, err)
	}
	var backupID string
	var risks backupRisks
	err = updateBackup(tx, clusterID, name, func(backup *models.OmBackup) error {
		backupID = backup.ID
		warnings, err := backup.WarningCodes()
		if err != nil {
			return err
		}
		warnings = slices.DeleteFunc(warnings, func(code string) bool { return !slices.Contains(backupRecordWarnings, code) })
		for _, code := range found.Warnings {
			if pbmReasonCode.MatchString(code) && !slices.Contains(backupRecordWarnings, code) {
				warnings = append(warnings, code)
			}
		}
		backup.Warnings = encodeJSON(warnings)
		risks, err = recordedRisks(tx, backup.ID, found)
		if err != nil {
			return err
		}
		err = setBackupWarning(backup, backupWarningAtRisk, risks.AtRisk != nil && len(*risks.AtRisk) > 0)
		if err != nil {
			return err
		}
		err = setBackupWarning(backup, backupWarningMayStop, risks.MayStop != nil && len(*risks.MayStop) > 0)
		if err != nil {
			return err
		}
		if !backupLacksNamespaces(found) {
			return nil
		}
		// A later manifest may miss nothing because the cluster lost the namespace too.
		return setBackupWarning(backup, backupWarningNamespacesMissing, true)
	})
	if err != nil {
		return err
	}
	err = tx.Save(&models.OmBackupManifest{
		BackupID: backupID, NamespacesSource: found.NamespacesSource, Manifest: manifest, NamespaceCount: found.NamespaceCount,
		IndexCount: found.IndexCount, Truncated: found.Truncated || backupListCapped(found), CapturedAt: models.Now(),
		Users: encodeNames(found.Users), Roles: encodeNames(found.Roles),
		StructureChangesAfter: found.StructureChangesAfter, AccountChangesAfter: found.AccountChangesAfter,
		ChangedDuring: encodeChangedDuring(found), NamespacesAtRisk: encodeNames(risks.AtRisk), RestoreMayStop: encodeNames(risks.MayStop),
	})
	if err != nil {
		return fmt.Errorf("failed to record the manifest of backup %s: %w", name, err)
	}
	return nil
}

// encodeChangedDuring encodes which namespaces came or went while a backup ran, or nothing when a list of them is absent.
func encodeChangedDuring(found *pbmHostStepResult) []byte {
	if found.NamespacesCreated == nil || found.NamespacesRemoved == nil || found.NamespacesUnsettled == nil {
		return nil
	}
	return encodeJSON(namespacesDuring{
		Created: *found.NamespacesCreated, Removed: *found.NamespacesRemoved, Unsettled: *found.NamespacesUnsettled,
	})
}

// encodeNames encodes a list of names, or nothing when there is no list.
func encodeNames(names *[]string) []byte {
	if names == nil {
		return nil
	}
	return encodeJSON(*names)
}

// updateBackup changes the cluster's backup of the name under the cluster's lock.
func updateBackup(tx *reform.TX, clusterID, name string, change func(*models.OmBackup) error) error {
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	backup, err := models.FindOmBackupByName(tx.Querier, clusterID, name)
	if err != nil {
		return fmt.Errorf("failed to read backup %s: %w", name, err)
	}
	err = change(backup)
	if err != nil {
		return err
	}
	return saveBackup(tx, backup)
}

// saveBackup stores a changed backup record.
func saveBackup(tx *reform.TX, backup *models.OmBackup) error {
	err := tx.Update(backup)
	if err != nil {
		return fmt.Errorf("failed to update backup %s: %w", backup.Name, err)
	}
	return nil
}

// setBackupWarning adds a warning code to a backup's record or takes it off.
func setBackupWarning(backup *models.OmBackup, code string, on bool) error {
	var warnings []string
	if backup.Warnings != nil {
		var err error
		warnings, err = backup.WarningCodes()
		if err != nil {
			return err
		}
	}
	if slices.Contains(warnings, code) == on {
		return nil
	}
	if on {
		warnings = append(warnings, code)
	} else {
		warnings = slices.DeleteFunc(warnings, func(have string) bool { return have == code })
	}
	backup.Warnings = encodeJSON(warnings)
	return nil
}

// unixTime returns a Unix time a host gave, or nil when it gave none a backup can have.
func unixTime(seconds *int64) *time.Time {
	if seconds == nil {
		return nil
	}
	at := time.Unix(*seconds, 0).UTC()
	if !models.OmBackupTimeSane(at) {
		return nil
	}
	return &at
}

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
	"context"
	"slices"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

var backupStatusToProto = map[models.OmBackupStatus]omv1.BackupStatus{
	models.OmBackupRunning:   omv1.BackupStatus_BACKUP_STATUS_RUNNING,
	models.OmBackupDone:      omv1.BackupStatus_BACKUP_STATUS_DONE,
	models.OmBackupFailed:    omv1.BackupStatus_BACKUP_STATUS_FAILED,
	models.OmBackupCancelled: omv1.BackupStatus_BACKUP_STATUS_CANCELLED,
	models.OmBackupMissing:   omv1.BackupStatus_BACKUP_STATUS_MISSING,
}

var backupOriginToProto = map[models.OmBackupOrigin]omv1.BackupOrigin{
	models.OmBackupOnDemand:  omv1.BackupOrigin_BACKUP_ORIGIN_ON_DEMAND,
	models.OmBackupScheduled: omv1.BackupOrigin_BACKUP_ORIGIN_SCHEDULED,
	models.OmBackupFound:     omv1.BackupOrigin_BACKUP_ORIGIN_FOUND,
}

// ListBackups returns a page of the backups PMM knows of a managed cluster, newest first, without the storage location.
func (s *Service) ListBackups(_ context.Context, req *omv1.ListBackupsRequest) (*omv1.ListBackupsResponse, error) {
	clusterID := req.GetClusterId()
	managed, err := clusterManaged(s.db.Querier, clusterID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if !managed {
		return nil, status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
	}
	pageSize := int(req.GetPageSize())
	records, total, err := models.ListOmBackups(s.db.Querier, clusterID, int(req.GetPageIndex()), pageSize)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	ruleIDs := make([]string, 0, len(records))
	for _, record := range records {
		if record.RuleID != nil {
			ruleIDs = append(ruleIDs, *record.RuleID)
		}
	}
	rules, err := models.FindOmBackupPolicyRules(s.db.Querier, ruleIDs)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	tries, err := backupCleanupTries(s.db.Querier, clusterID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	waiting, err := waitingBackups(s.db.Querier, clusterID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	unconfirmed := backupIDs(waiting.unconfirmed)
	backups := make([]*omv1.Backup, len(records))
	for i, record := range records {
		backups[i], err = backupToProto(record)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		rule := rules[backups[i].GetRuleId()]
		if rule != nil {
			backups[i].RuleName = rule.Name
		}
		backups[i].CleanupUnconfirmed = slices.Contains(unconfirmed, record.ID)
		backups[i].CleanupUnjudged = slices.Contains(waiting.unjudged, record.ID)
		tried, ok := tries[record.ID]
		if ok {
			backups[i].CleanupTries = int32(tried.count) //nolint:gosec
			backups[i].CleanupError = s.cleanupFailure(tried.operationID)
		}
	}
	pages := 1
	if pageSize > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	return &omv1.ListBackupsResponse{
		Backups:    backups,
		TotalItems: int32(total), //nolint:gosec
		TotalPages: int32(pages),
	}, nil
}

// backupToProto maps a backup record to its public form.
func backupToProto(record *models.OmBackup) (*omv1.Backup, error) {
	warnings, err := record.WarningCodes()
	if err != nil {
		return nil, err
	}
	return &omv1.Backup{
		BackupId:        record.ID,
		ClusterId:       record.ClusterID,
		Name:            record.Name,
		Type:            record.BackupType,
		Status:          backupStatusToProto[record.Status],
		Origin:          backupOriginToProto[record.Origin],
		OperationId:     pointer.GetString(record.OperationID),
		SizeBytes:       record.SizeBytes,
		StartedAt:       optTimestamp(record.StartedAt),
		FinishedAt:      optTimestamp(record.FinishedAt),
		RestoreTo:       optTimestamp(record.RestoreTo),
		PbmVersion:      pointer.GetString(record.PbmVersion),
		Warnings:        warnings,
		LastSeenAt:      optTimestamp(record.LastSeenAt),
		MissingSince:    optTimestamp(record.MissingSince),
		OpenOperationId: pointer.GetString(record.DeleteOperationID),
		RuleId:          pointer.GetString(record.RuleID),
	}, nil
}

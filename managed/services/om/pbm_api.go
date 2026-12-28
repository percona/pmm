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
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	omv1 "github.com/percona/pmm/api/om/v1"
)

// ListClusterPbmSummaries returns each managed cluster's public Percona Backup for MongoDB state,
// folded with each member's backup-agent host facts, carrying no credential and no storage location.
func (s *Service) ListClusterPbmSummaries(ctx context.Context, req *omv1.ListClusterPbmSummariesRequest) (*omv1.ListClusterPbmSummariesResponse, error) {
	if s.pbmFactReader == nil {
		return nil, status.Error(codes.Unavailable, "the backup fact reader is not wired")
	}
	var clusterIDs []string
	if req.GetClusterId() != "" {
		clusterIDs = []string{req.GetClusterId()}
	} else {
		var err error
		clusterIDs, err = managedClusterIDs(s.db.Querier)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
	}

	locations, err := readBackupLocations(s.db.Querier)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	keys, err := readStorageKeyStore(s.db.Querier)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	schedules, err := clusterSchedules(s.db.Querier, s.settingsRegistry, req.GetClusterId())
	if err != nil {
		s.l.WithError(err).Warn("failed to read the backup schedules")
	}
	now := time.Now()
	summaries := make([]*omv1.PbmSummary, 0, len(clusterIDs))
	for _, clusterID := range clusterIDs {
		schedule := s.scheduleSummary(schedules, clusterID, now)
		summary, reads, err := buildPbmSummary(ctx, s.pbmFactReader, s.db.Querier, clusterID, now)
		if err != nil {
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to build the backup summary")
			summaries = append(summaries, &omv1.PbmSummary{ClusterId: clusterID, State: pbmStateUnknown, Schedule: schedule})
			continue
		}
		summary.Schedule = schedule
		summary.Configure, err = pbmConfigureState(ctx, s.db.Querier, s.l, s.settingsRegistry, s.pbmFactReader, clusterID, reads, locations, keys)
		if err != nil {
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read the backup configure state")
		}
		if summary.GetConfigure().GetReason() == pbmReasonLocationShared {
			// The refusal names another cluster, which a viewer may not be meant to see.
			summary.Configure.Detail = pbmReasonTexts[pbmReasonLocationShared]
		}
		summaries = append(summaries, summary)
	}
	return &omv1.ListClusterPbmSummariesResponse{Summaries: summaries}, nil
}

// scheduleSummary returns how the scheduled backups of a cluster stand, or nil when that cannot be read.
func (s *Service) scheduleSummary(schedules map[string]clusterSchedule, clusterID string, now time.Time) *omv1.BackupScheduleSummary {
	schedule, ok := schedules[clusterID]
	if !ok {
		return nil
	}
	summary, err := backupScheduleSummary(s.db.Querier, clusterID, schedule, now)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read the scheduled backups")
	}
	return summary
}

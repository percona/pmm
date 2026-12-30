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
	"time"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

//go:generate go tool reform

// OmBackupSchedule says since when a rule of a backup policy applies to a cluster, and exists only while it does.
//
//reform:om_backup_schedules
type OmBackupSchedule struct {
	ID        string `reform:"id,pk"`
	ClusterID string `reform:"cluster_id"`
	RuleID    string `reform:"rule_id"`
	// ActiveSince is the time before which the rule has no due times on the cluster.
	ActiveSince time.Time `reform:"active_since"`
	// JudgedAt is when PMM last marked the backups there that a person has to confirm, or nil when it has to again.
	JudgedAt *time.Time `reform:"judged_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (s *OmBackupSchedule) BeforeInsert() error {
	if s.ID == "" {
		s.ID = uuid.New().String()
	}
	return nil
}

// AfterFind implements reform.AfterFinder.
func (s *OmBackupSchedule) AfterFind() error {
	s.ActiveSince = s.ActiveSince.UTC()
	if s.JudgedAt != nil {
		s.JudgedAt = new(s.JudgedAt.UTC())
	}
	return nil
}

// OmBackupCleanupStop says why PMM does not delete the old backups of a cluster now, and exists only while that is so.
//
//reform:om_backup_cleanup_stops
type OmBackupCleanupStop struct {
	ClusterID string    `reform:"cluster_id,pk"`
	Detail    string    `reform:"detail"`
	Since     time.Time `reform:"since"`
}

// AfterFind implements reform.AfterFinder.
func (s *OmBackupCleanupStop) AfterFind() error {
	s.Since = s.Since.UTC()
	return nil
}

// OmBackupHold says that a restore put the scheduled backups of a cluster on hold.
//
//reform:om_backup_holds
type OmBackupHold struct {
	ClusterID string `reform:"cluster_id,pk"`
	// OperationID is the last restore that started while they were on hold.
	OperationID string    `reform:"operation_id"`
	Since       time.Time `reform:"since"`
}

// AfterFind implements reform.AfterFinder.
func (h *OmBackupHold) AfterFind() error {
	h.Since = h.Since.UTC()
	return nil
}

// OmBackupScheduleRunState is what became of a scheduled backup that was due.
type OmBackupScheduleRunState string

// States of a scheduled backup that was due.
const (
	// OmBackupRunWaiting is a run that PMM tries to start.
	OmBackupRunWaiting = OmBackupScheduleRunState("waiting")
	// OmBackupRunStarted is a run whose operation was recorded.
	OmBackupRunStarted = OmBackupScheduleRunState("started")
	// OmBackupRunSkipped is a run that could not start in time.
	OmBackupRunSkipped = OmBackupScheduleRunState("skipped")
	// OmBackupRunMissed is a run that PMM did not try to start in time.
	OmBackupRunMissed = OmBackupScheduleRunState("missed")
)

// OmBackupScheduleRun is one due time of a rule on a cluster and what became of it.
//
//reform:om_backup_schedule_runs
type OmBackupScheduleRun struct {
	ID        string    `reform:"id,pk"`
	ClusterID string    `reform:"cluster_id"`
	RuleID    string    `reform:"rule_id"`
	DueAt     time.Time `reform:"due_at"`
	// StartBy is until when the backup may start.
	StartBy time.Time                `reform:"start_by"`
	State   OmBackupScheduleRunState `reform:"state"`
	// Reason is why the backup did not start so far, empty when there is nothing to say, and Detail its text.
	Reason      string    `reform:"reason"`
	Detail      string    `reform:"detail"`
	OperationID *string   `reform:"operation_id"`
	CreatedAt   time.Time `reform:"created_at"`
	UpdatedAt   time.Time `reform:"updated_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (r *OmBackupScheduleRun) BeforeInsert() error {
	if r.ID == "" {
		r.ID = uuid.New().String()
	}
	r.CreatedAt = Now()
	r.UpdatedAt = r.CreatedAt
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (r *OmBackupScheduleRun) BeforeUpdate() error {
	r.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (r *OmBackupScheduleRun) AfterFind() error {
	r.DueAt, r.StartBy = r.DueAt.UTC(), r.StartBy.UTC()
	r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmBackupSchedule)(nil)
	_ reform.AfterFinder    = (*OmBackupSchedule)(nil)
	_ reform.AfterFinder    = (*OmBackupCleanupStop)(nil)
	_ reform.AfterFinder    = (*OmBackupHold)(nil)
	_ reform.BeforeInserter = (*OmBackupScheduleRun)(nil)
	_ reform.BeforeUpdater  = (*OmBackupScheduleRun)(nil)
	_ reform.AfterFinder    = (*OmBackupScheduleRun)(nil)
)

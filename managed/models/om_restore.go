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

	"gopkg.in/reform.v1"
)

//go:generate go tool reform

// OmRestoreState is how far a restore got, as far as PMM can tell.
type OmRestoreState string

const (
	// OmRestorePlanned is a restore that was not sent to PBM.
	OmRestorePlanned OmRestoreState = "planned"
	// OmRestoreSending is a restore PMM may have sent and that PBM has not confirmed.
	OmRestoreSending OmRestoreState = "sending"
	// OmRestoreRunning is a restore PBM keeps a record of.
	OmRestoreRunning OmRestoreState = "running"
	// OmRestoreDone is a restore PBM finished.
	OmRestoreDone OmRestoreState = "done"
	// OmRestoreFailed is a restore PBM ended with an error.
	OmRestoreFailed OmRestoreState = "failed"
	// OmRestoreLost is a restore that stopped without an end, on agents that were restarted since.
	OmRestoreLost OmRestoreState = "lost"
	// OmRestoreUnfenced is a restore that stopped without an end and may go on, as its agent could not be restarted.
	OmRestoreUnfenced OmRestoreState = "unfenced"
	// OmRestoreNotStarted is a restore PBM surely did not start.
	OmRestoreNotStarted OmRestoreState = "not_started"
	// OmRestoreUnknown is a restore of which PMM cannot tell whether it started or still will.
	OmRestoreUnknown OmRestoreState = "unknown"
)

// OmRestore is one restore of a backup to its cluster; the backup's record may be gone.
//
//reform:om_restores
type OmRestore struct {
	OperationID string         `reform:"operation_id,pk"`
	ClusterID   string         `reform:"cluster_id"`
	BackupID    string         `reform:"backup_id"`
	BackupName  string         `reform:"backup_name"`
	State       OmRestoreState `reform:"state"`
	// PbmName is what PBM calls the restore, known once it was sent.
	PbmName *string `reform:"pbm_name"`
	// DataDropped says that PBM began to drop the cluster's data.
	DataDropped bool `reform:"data_dropped"`
	// AgentsOff are the ids of the monitoring agents the restore turned off, a JSON list.
	AgentsOff []byte `reform:"agents_off"`
	// Progress is what the restore's steps keep between their runs.
	Progress []byte `reform:"progress"`
	// Comparison is how the cluster differs from the backup after the restore.
	Comparison []byte `reform:"comparison"`
	// ResumeSchedules says that the cluster's scheduled backups go on when the restore succeeds.
	ResumeSchedules bool       `reform:"resume_schedules"`
	StartedAt       *time.Time `reform:"started_at"`
	FinishedAt      *time.Time `reform:"finished_at"`
	UpdatedAt       time.Time  `reform:"updated_at"`
}

// Settled reports whether the restore neither runs nor can start any more.
func (r *OmRestore) Settled() bool {
	switch r.State {
	case OmRestorePlanned, OmRestoreDone, OmRestoreFailed, OmRestoreLost, OmRestoreNotStarted:
		return true
	case OmRestoreSending, OmRestoreRunning, OmRestoreUnfenced, OmRestoreUnknown:
	}
	return false
}

// Untouched reports whether a restore is over and surely left the cluster's data as it was.
func (r *OmRestore) Untouched() bool {
	return r.Settled() && r.State != OmRestoreDone && !r.DataDropped
}

// BeforeInsert implements reform.BeforeInserter.
func (r *OmRestore) BeforeInsert() error {
	r.UpdatedAt = Now()
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (r *OmRestore) BeforeUpdate() error {
	r.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (r *OmRestore) AfterFind() error {
	r.UpdatedAt = r.UpdatedAt.UTC()
	for _, at := range []**time.Time{&r.StartedAt, &r.FinishedAt} {
		if *at != nil {
			*at = new((*at).UTC())
		}
	}
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmRestore)(nil)
	_ reform.BeforeUpdater  = (*OmRestore)(nil)
	_ reform.AfterFinder    = (*OmRestore)(nil)
)

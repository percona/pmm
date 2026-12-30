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

// OmRestoreCheck is what one check of a restore found; its backup's record may be gone.
//
//reform:om_restore_checks
type OmRestoreCheck struct {
	OperationID string `reform:"operation_id,pk"`
	BackupID    string `reform:"backup_id"`
	ClusterID   string `reform:"cluster_id"`
	// Reading is what the check's steps have read so far, null once the report is made of it.
	Reading    []byte    `reform:"reading"`
	Report     []byte    `reform:"report"`
	CapturedAt time.Time `reform:"captured_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (c *OmRestoreCheck) BeforeInsert() error {
	if c.CapturedAt.IsZero() {
		c.CapturedAt = Now()
	}
	return nil
}

// AfterFind implements reform.AfterFinder.
func (c *OmRestoreCheck) AfterFind() error {
	c.CapturedAt = c.CapturedAt.UTC()
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmRestoreCheck)(nil)
	_ reform.AfterFinder    = (*OmRestoreCheck)(nil)
)

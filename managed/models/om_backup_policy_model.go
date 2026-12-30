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

// OmBackupTypeLogical is the only kind of backup a rule takes.
const OmBackupTypeLogical = "logical"

// OmBackupStartLimitDefault is the start limit a new rule gets, in minutes.
const OmBackupStartLimitDefault = 240

// OmBackupPolicy is a named set of backup rules that clusters take through the backup.policy setting.
//
//reform:om_backup_policies
type OmBackupPolicy struct {
	ID          string     `reform:"id,pk"`
	Name        string     `reform:"name"`
	Description string     `reform:"description"`
	Enabled     bool       `reform:"enabled"`
	Version     int64      `reform:"version"`
	CreatedAt   time.Time  `reform:"created_at"`
	UpdatedAt   time.Time  `reform:"updated_at"`
	RemovedAt   *time.Time `reform:"removed_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (p *OmBackupPolicy) BeforeInsert() error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	p.CreatedAt = Now()
	p.UpdatedAt = p.CreatedAt
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (p *OmBackupPolicy) BeforeUpdate() error {
	p.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (p *OmBackupPolicy) AfterFind() error {
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	if p.RemovedAt != nil {
		p.RemovedAt = new(p.RemovedAt.UTC())
	}
	return nil
}

// OmBackupPolicyRule is one rule of a policy, whose row stays when the rule is removed.
//
//reform:om_backup_policy_rules
type OmBackupPolicyRule struct {
	ID         string `reform:"id,pk"`
	PolicyID   string `reform:"policy_id"`
	Position   int    `reform:"position"`
	Name       string `reform:"name"`
	Enabled    bool   `reform:"enabled"`
	Cron       string `reform:"cron"`
	TimeZone   string `reform:"time_zone"`
	BackupType string `reform:"backup_type"`
	// KeepLast and KeepDays are the retention; exactly one is set.
	KeepLast          *int `reform:"keep_last"`
	KeepDays          *int `reform:"keep_days"`
	StartLimitMinutes int  `reform:"start_limit_minutes"`
	// ScheduleSince is the time before which the rule has no due times.
	ScheduleSince time.Time  `reform:"schedule_since"`
	CreatedAt     time.Time  `reform:"created_at"`
	UpdatedAt     time.Time  `reform:"updated_at"`
	RemovedAt     *time.Time `reform:"removed_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (r *OmBackupPolicyRule) BeforeInsert() error {
	if r.ID == "" {
		r.ID = uuid.New().String()
	}
	r.CreatedAt = Now()
	r.UpdatedAt = r.CreatedAt
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (r *OmBackupPolicyRule) BeforeUpdate() error {
	r.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (r *OmBackupPolicyRule) AfterFind() error {
	r.ScheduleSince = r.ScheduleSince.UTC()
	r.CreatedAt = r.CreatedAt.UTC()
	r.UpdatedAt = r.UpdatedAt.UTC()
	if r.RemovedAt != nil {
		r.RemovedAt = new(r.RemovedAt.UTC())
	}
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmBackupPolicy)(nil)
	_ reform.BeforeUpdater  = (*OmBackupPolicy)(nil)
	_ reform.AfterFinder    = (*OmBackupPolicy)(nil)
	_ reform.BeforeInserter = (*OmBackupPolicyRule)(nil)
	_ reform.BeforeUpdater  = (*OmBackupPolicyRule)(nil)
	_ reform.AfterFinder    = (*OmBackupPolicyRule)(nil)
)

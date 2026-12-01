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

// OmProject groups managed clusters that share configuration scope.
//
//reform:om_projects
type OmProject struct {
	ID        string     `reform:"id,pk"`
	Name      string     `reform:"name"`
	IsDefault bool       `reform:"is_default"`
	CreatedBy *string    `reform:"created_by"`
	CreatedAt time.Time  `reform:"created_at"`
	UpdatedAt time.Time  `reform:"updated_at"`
	RemovedAt *time.Time `reform:"removed_at"`
}

// BeforeInsert implements reform.BeforeInserter.
func (p *OmProject) BeforeInsert() error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	now := Now()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater.
func (p *OmProject) BeforeUpdate() error {
	p.UpdatedAt = Now()
	return nil
}

// AfterFind implements reform.AfterFinder.
func (p *OmProject) AfterFind() error {
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	if p.RemovedAt != nil {
		t := p.RemovedAt.UTC()
		p.RemovedAt = &t
	}
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmProject)(nil)
	_ reform.BeforeUpdater  = (*OmProject)(nil)
	_ reform.AfterFinder    = (*OmProject)(nil)
)

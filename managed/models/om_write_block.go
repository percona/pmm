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

// OmWriteBlock is the block of application writes PMM switched on, or meant to, on a cluster that had none.
//
//reform:om_write_blocks
type OmWriteBlock struct {
	ClusterID string `reform:"cluster_id,pk"`
	// OperationID is the restore the block is for.
	OperationID string     `reform:"operation_id"`
	IntendedAt  time.Time  `reform:"intended_at"`
	OnSince     *time.Time `reform:"on_since"`
}

// BeforeInsert implements reform.BeforeInserter.
func (b *OmWriteBlock) BeforeInsert() error {
	if b.IntendedAt.IsZero() {
		b.IntendedAt = Now()
	}
	return nil
}

// AfterFind implements reform.AfterFinder.
func (b *OmWriteBlock) AfterFind() error {
	b.IntendedAt = b.IntendedAt.UTC()
	if b.OnSince != nil {
		b.OnSince = new(b.OnSince.UTC())
	}
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*OmWriteBlock)(nil)
	_ reform.AfterFinder    = (*OmWriteBlock)(nil)
)

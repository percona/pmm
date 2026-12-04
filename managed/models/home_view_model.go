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
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gopkg.in/reform.v1"
)

//go:generate go tool reform

// MaxHomePins is the number of answers a user can pin to their Home.
const MaxHomePins = 30

// HomeViewKind is the purpose of a stored Home answer.
type HomeViewKind string

// Home view kinds.
const (
	HomeViewPin   HomeViewKind = "pin"
	HomeViewShare HomeViewKind = "share"
)

// ErrTooManyHomePins is returned when a user already has MaxHomePins pinned answers.
var ErrTooManyHomePins = errors.New("too many pinned answers")

// HomeViewSpec is the JSON description of a Home answer, opaque to this package.
type HomeViewSpec json.RawMessage

// Value implements database/sql/driver.Valuer interface. Should be defined on the value.
func (s HomeViewSpec) Value() (driver.Value, error) {
	if len(s) == 0 {
		return nil, errors.New("empty Home view spec")
	}
	return []byte(s), nil
}

// Scan implements database/sql.Scanner interface. Should be defined on the pointer.
func (s *HomeViewSpec) Scan(src any) error {
	switch v := src.(type) {
	case []byte:
		*s = append((*s)[:0], v...)
	case string:
		*s = HomeViewSpec(v)
	default:
		return fmt.Errorf("unexpected type %T for Home view spec", src)
	}
	return nil
}

// HomeView is a pinned or shared answer stored for the personal Home.
//
//reform:home_views
type HomeView struct {
	ID        string       `reform:"id,pk"`
	UserID    int          `reform:"user_id"`
	UserLogin string       `reform:"user_login"`
	Kind      HomeViewKind `reform:"kind"`
	Title     string       `reform:"title"`
	Spec      HomeViewSpec `reform:"spec"`
	RangeFrom *time.Time   `reform:"range_from"`
	RangeTo   *time.Time   `reform:"range_to"`
	Position  *int         `reform:"position"`
	CreatedAt time.Time    `reform:"created_at"`
	UpdatedAt time.Time    `reform:"updated_at"`
}

// BeforeInsert implements reform.BeforeInserter interface.
func (v *HomeView) BeforeInsert() error {
	now := Now()
	v.CreatedAt = now
	v.UpdatedAt = now
	return nil
}

// BeforeUpdate implements reform.BeforeUpdater interface.
func (v *HomeView) BeforeUpdate() error {
	v.UpdatedAt = Now()
	return nil
}

// check interfaces.
var (
	_ reform.BeforeInserter = (*HomeView)(nil)
	_ reform.BeforeUpdater  = (*HomeView)(nil)
)

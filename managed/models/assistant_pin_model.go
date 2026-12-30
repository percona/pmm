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

import "time"

//go:generate go tool reform

// MaxAssistantPins is how many pins a user can have.
const MaxAssistantPins = 30

// AssistantPin is a chart or list that a user keeps on the PMM Assistant page.
//
//reform:assistant_pins
type AssistantPin struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who has the pin, the only one who can read it.
	UserID int           `reform:"user_id"`
	Title  AssistantText `reform:"title"`
	// Block is the JSON object with what the UI loads and shows. It has no data.
	Block     AssistantText `reform:"block"`
	Position  int           `reform:"position"`
	CreatedAt time.Time     `reform:"created_at"`
}

// AfterFind implements reform.AfterFinder interface.
func (p *AssistantPin) AfterFind() error { //nolint:unparam
	p.CreatedAt = p.CreatedAt.UTC()
	return nil
}

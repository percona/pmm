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

// AssistantPin is a chart or list, or a page of the user, that a user keeps on the Home page.
//
//reform:assistant_pins
type AssistantPin struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who has the pin, the only one who can read it.
	UserID int `reform:"user_id"`
	// Title is empty for the pin of a page, which has the title of the page.
	Title AssistantText `reform:"title"`
	// Block is the JSON object with what the UI loads and shows. It has no data. Empty for the pin of a page.
	Block     AssistantText `reform:"block"`
	Position  int           `reform:"position"`
	CreatedAt time.Time     `reform:"created_at"`
	// PageID is the ID of the pinned page; nil for the pin of a chart or list.
	PageID *string `reform:"page_id"`

	// Page is the page with PageID. It is not a column.
	Page *AssistantPage
}

// AfterFind implements reform.AfterFinder interface.
func (p *AssistantPin) AfterFind() error { //nolint:unparam
	p.CreatedAt = p.CreatedAt.UTC()
	return nil
}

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

// MaxAssistantPages is how many pages a user can have.
const MaxAssistantPages = 100

// AssistantPage is an answer of the PMM Assistant as a page that its user can edit.
//
//reform:assistant_pages
type AssistantPage struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who has the page, the only one who can read or change it.
	UserID int           `reform:"user_id"`
	Title  AssistantText `reform:"title"`
	// Content is the JSON object with the blocks that the UI loads and shows. Its texts can hold data that the user read.
	Content AssistantText `reform:"content"`
	// Revision goes up with each change of the title or the content.
	Revision int32 `reform:"revision"`
	// AccessFilters and AccessRole are what the user could read whenever the title or the content was written; nil if that is unknown
	// or was not always the same.
	AccessFilters *AssistantFilters `reform:"access_filters"`
	AccessRole    *AssistantRole    `reform:"access_role"`
	CreatedAt     time.Time         `reform:"created_at"`
	// UpdatedAt is the time of the last change of the title or the content.
	UpdatedAt time.Time `reform:"updated_at"`
	// ReleasedAt is the last time when a pin or a link of the page was deleted; nil if none was.
	ReleasedAt *time.Time `reform:"released_at"`

	// PinID is the ID of the page's pin; empty if it is not pinned. It is not a column.
	PinID string
}

// AfterFind implements reform.AfterFinder interface.
func (p *AssistantPage) AfterFind() error { //nolint:unparam
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	if p.ReleasedAt != nil {
		p.ReleasedAt = new(p.ReleasedAt.UTC())
	}
	return nil
}

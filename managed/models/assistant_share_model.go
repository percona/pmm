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

// MaxAssistantShares is how many links to pages a user can have.
const MaxAssistantShares = 100

// AssistantShare is a link to a copy of a page as it was when the link was made. Every user can open it.
//
//reform:assistant_shares
type AssistantShare struct {
	ID     string `reform:"id,pk"`
	PageID string `reform:"page_id"`
	// UserID is the ID of the Grafana user who made the link, and Author the login that the user had.
	UserID  int           `reform:"user_id"`
	Author  string        `reform:"author"`
	Title   AssistantText `reform:"title"`
	Content AssistantText `reform:"content"`
	// AuthorFilters and AuthorRole are the access of the page: who may read the texts depends on them. If they are nil, only the author
	// may.
	AuthorFilters *AssistantFilters `reform:"author_filters"`
	AuthorRole    *AssistantRole    `reform:"author_role"`
	CreatedAt     time.Time         `reform:"created_at"`

	// TextsReadable is true if the user who opened the link may read the texts in Content. It is not a column.
	TextsReadable bool
}

// AfterFind implements reform.AfterFinder interface.
func (s *AssistantShare) AfterFind() error { //nolint:unparam
	s.CreatedAt = s.CreatedAt.UTC()
	return nil
}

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

	"github.com/lib/pq"
)

//go:generate go tool reform

// MaxAssistantInvestigations is how many investigations a user can save.
const MaxAssistantInvestigations = 200

// AssistantInvestigationStatus is the state of the problem that an investigation is about.
type AssistantInvestigationStatus string

// Statuses of investigations.
const (
	AssistantInvestigationStatusOpen     AssistantInvestigationStatus = "open"
	AssistantInvestigationStatusResolved AssistantInvestigationStatus = "resolved"
)

// AssistantInvestigation is the saved record of a problem, with the data that shows it.
//
//reform:assistant_investigations
type AssistantInvestigation struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who saved the investigation, and Author the login that the user had.
	UserID    int                          `reform:"user_id"`
	Author    string                       `reform:"author"`
	Title     AssistantText                `reform:"title"`
	Status    AssistantInvestigationStatus `reform:"status"`
	Summary   AssistantText                `reform:"summary"`
	RootCause AssistantText                `reform:"root_cause"`
	Fix       AssistantText                `reform:"fix"`
	// Evidence is the JSON array of charts, lists and steps. It holds data that the author could read when it was saved.
	Evidence     AssistantText  `reform:"evidence"`
	ServiceNames pq.StringArray `reform:"service_names"`
	Shared       bool           `reform:"shared"`
	// AuthorFilters and AuthorRole are what the author could read when Evidence was saved: who may read it depends on them.
	AuthorFilters AssistantFilters `reform:"author_filters"`
	AuthorRole    AssistantRole    `reform:"author_role"`
	// Shareable is false if it can hold data that the author read with other filters or another role.
	Shareable bool `reform:"shareable"`
	// Drafted is true if the texts began as a draft of the model.
	Drafted bool `reform:"drafted"`
	// ConversationID is the chat that the investigation was saved from; nil if the chat was deleted.
	ConversationID *string   `reform:"conversation_id"`
	CreatedAt      time.Time `reform:"created_at"`
	UpdatedAt      time.Time `reform:"updated_at"`
}

// AfterFind implements reform.AfterFinder interface.
func (i *AssistantInvestigation) AfterFind() error { //nolint:unparam
	i.CreatedAt = i.CreatedAt.UTC()
	i.UpdatedAt = i.UpdatedAt.UTC()
	return nil
}

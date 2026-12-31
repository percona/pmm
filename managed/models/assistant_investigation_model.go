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

// AssistantConfidence is how sure the author of an investigation is of the root cause; empty if it is not known.
type AssistantConfidence string

// AssistantEvent is something that happened during the problem of an investigation.
type AssistantEvent struct {
	Time time.Time     `json:"time"`
	Text AssistantText `json:"text"`
}

func (e AssistantEvent) equal(other AssistantEvent) bool {
	return e.Text == other.Text && e.Time.Equal(other.Time)
}

// AssistantTimeline is the events of an investigation, the oldest first.
type AssistantTimeline []AssistantEvent

// Value implements database/sql/driver.Valuer interface.
func (t AssistantTimeline) Value() (driver.Value, error) {
	if t == nil {
		t = AssistantTimeline{}
	}
	return jsonValue(t)
}

// Scan implements database/sql.Scanner interface.
func (t *AssistantTimeline) Scan(src any) error {
	return jsonScan(t, src)
}

// String implements fmt.Stringer; the texts are redacted.
func (AssistantTimeline) String() string { return redacted }

// GoString implements fmt.GoStringer; the texts are redacted.
func (AssistantTimeline) GoString() string { return redacted }

// AssistantInvestigation is the saved record of a problem, with the data that shows it.
//
//reform:assistant_investigations
type AssistantInvestigation struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who saved the investigation, and Author the login that the user had.
	UserID           int                          `reform:"user_id"`
	Author           string                       `reform:"author"`
	Title            AssistantText                `reform:"title"`
	Status           AssistantInvestigationStatus `reform:"status"`
	Summary          AssistantText                `reform:"summary"`
	RootCause        AssistantText                `reform:"root_cause"`
	Fix              AssistantText                `reform:"fix"`
	Timeline         AssistantTimeline            `reform:"timeline"`
	Confidence       AssistantConfidence          `reform:"confidence"`
	ConfidenceReason AssistantText                `reform:"confidence_reason"`
	// Evidence is the JSON array of charts, lists and steps. It holds data that the author could read when it was saved.
	Evidence AssistantText `reform:"evidence"`
	// QueryIDs are the IDs of the queries in Evidence, as in Query Analytics.
	QueryIDs     pq.StringArray `reform:"query_ids"`
	ServiceNames pq.StringArray `reform:"service_names"`
	// AlertRuleUIDs are the Grafana alert rules whose alerts it is about.
	AlertRuleUIDs pq.StringArray `reform:"alert_rule_uids"`
	// TicketID and TicketURL are of its ticket in another system. Without a TicketID there is no TicketURL.
	TicketID  AssistantText `reform:"ticket_id"`
	TicketURL AssistantText `reform:"ticket_url"`
	Shared    bool          `reform:"shared"`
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

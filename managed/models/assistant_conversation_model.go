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

// Limits of the saved chats of the PMM Assistant.
const (
	// MaxAssistantConversations is how many conversations a user keeps: a new one removes those that were updated the longest ago.
	MaxAssistantConversations = 200
	// MaxAssistantMessages is how many messages a conversation can have.
	MaxAssistantMessages = 200
	// MaxAssistantConversationBytes is how much message text a conversation can have.
	MaxAssistantConversationBytes = 10 << 20
)

// AssistantText is text of a chat with the PMM Assistant. It can hold query text and metric data, so it stays out of logs.
type AssistantText string

// String implements fmt.Stringer; the text is redacted.
func (AssistantText) String() string { return redacted }

// GoString implements fmt.GoStringer; the text is redacted.
func (AssistantText) GoString() string { return redacted }

// AssistantMessageRole is who wrote a message of a conversation.
type AssistantMessageRole string

// Roles of messages.
const (
	AssistantMessageRoleUser      AssistantMessageRole = "user"
	AssistantMessageRoleAssistant AssistantMessageRole = "assistant"
)

// AssistantConversation is a saved chat with the PMM Assistant.
//
//reform:assistant_conversations
type AssistantConversation struct {
	ID string `reform:"id,pk"`
	// UserID is the ID of the Grafana user who had the chat, the only one who can read it.
	UserID int           `reform:"user_id"`
	Title  AssistantText `reform:"title"`
	// UserFilters and UserRole are what the user could read when the conversation was created.
	UserFilters AssistantFilters `reform:"user_filters"`
	UserRole    AssistantRole    `reform:"user_role"`
	// MixedAccess is true if the user could read something else when later messages were saved.
	MixedAccess bool      `reform:"mixed_access"`
	CreatedAt   time.Time `reform:"created_at"`
	// UpdatedAt is the time of the last saved message.
	UpdatedAt time.Time `reform:"updated_at"`
}

// AfterFind implements reform.AfterFinder interface.
func (c *AssistantConversation) AfterFind() error { //nolint:unparam
	c.CreatedAt = c.CreatedAt.UTC()
	c.UpdatedAt = c.UpdatedAt.UTC()
	return nil
}

// AssistantMessage is one message of a saved chat.
//
//reform:assistant_messages
type AssistantMessage struct {
	ID             string `reform:"id,pk"`
	ConversationID string `reform:"conversation_id"`
	Position       int    `reform:"position"`
	// ExchangeID is the ID that the client gave to a question and its answer.
	ExchangeID string               `reform:"exchange_id"`
	Role       AssistantMessageRole `reform:"role"`
	// Parts is the JSON array of what the UI shows, and APIMessages the one of what the model gets.
	Parts       AssistantText `reform:"parts"`
	APIMessages AssistantText `reform:"api_messages"`
	// SearchText is what the user typed; empty for messages of the assistant.
	SearchText AssistantText `reform:"search_text"`
	CreatedAt  time.Time     `reform:"created_at"`
}

// AfterFind implements reform.AfterFinder interface.
func (m *AssistantMessage) AfterFind() error { //nolint:unparam
	m.CreatedAt = m.CreatedAt.UTC()
	return nil
}

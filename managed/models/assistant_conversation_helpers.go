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
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"
	"gopkg.in/reform.v1"
)

// Errors of the conversations of the PMM Assistant.
var (
	// ErrAssistantConversationTaken means that another user has a conversation with the ID.
	ErrAssistantConversationTaken = errors.New("conversation ID is taken")
	// ErrAssistantPositionGap means that messages before the sent ones are missing.
	ErrAssistantPositionGap = errors.New("messages before the position are missing")
	// ErrAssistantConversationChanged means that the messages at the positions belong to another exchange.
	ErrAssistantConversationChanged = errors.New("conversation has other messages at the position")
	// ErrAssistantConversationFull means that the conversation would be over its limits.
	ErrAssistantConversationFull = errors.New("conversation is over its limits")
)

// assistantConversationConditions selects the conversations of a user, and only the ones with the search text if it is not empty.
func assistantConversationConditions(userID int, search AssistantText) (string, []any) {
	where := "WHERE user_id = $1"
	args := []any{userID}
	if search != "" {
		where += " AND (strpos(lower(title), lower($2)) > 0 OR EXISTS (SELECT FROM assistant_messages" +
			" WHERE conversation_id = assistant_conversations.id AND strpos(lower(search_text), lower($2)) > 0))"
		args = append(args, search)
	}
	return where, args
}

// FindAssistantConversations returns the conversations of a user, the last used first. When pageSize is greater than zero, the
// results are paginated.
func FindAssistantConversations(q *reform.Querier, userID int, search AssistantText, pageIndex, pageSize int) ([]*AssistantConversation, error) {
	tail, args := assistantConversationConditions(userID, search)
	tail += " ORDER BY updated_at DESC, id"
	if pageSize > 0 {
		tail += " LIMIT " + q.Placeholder(len(args)+1)
		args = append(args, pageSize)
		tail += " OFFSET " + q.Placeholder(len(args)+1)
		args = append(args, pageIndex*pageSize)
	}

	rows, err := q.SelectAllFrom(AssistantConversationTable, tail, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant conversations: %w", err)
	}
	conversations := make([]*AssistantConversation, 0, len(rows))
	for _, r := range rows {
		conversations = append(conversations, r.(*AssistantConversation)) //nolint:forcetypeassert
	}
	return conversations, nil
}

// CountAssistantConversations returns how many conversations FindAssistantConversations finds on all pages.
func CountAssistantConversations(q *reform.Querier, userID int, search AssistantText) (int, error) {
	where, args := assistantConversationConditions(userID, search)
	count, err := q.Count(AssistantConversationTable, where, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to count assistant conversations: %w", err)
	}
	return count, nil
}

// FindAssistantConversation returns a conversation of a user, or ErrNotFound if it does not exist or is another user's.
func FindAssistantConversation(q *reform.Querier, userID int, id string) (*AssistantConversation, error) {
	return findAssistantConversation(q, userID, id, "")
}

func findAssistantConversation(q *reform.Querier, userID int, id, lock string) (*AssistantConversation, error) {
	conversation := &AssistantConversation{}
	err := q.SelectOneTo(conversation, "WHERE id = $1 AND user_id = $2"+lock, id, userID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant conversation %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant conversation %s: %w", id, err)
	}
	return conversation, nil
}

// FindAssistantMessages returns the messages of a conversation in their order. The caller has to check whose conversation it is.
func FindAssistantMessages(q *reform.Querier, conversationID string) ([]*AssistantMessage, error) {
	rows, err := q.SelectAllFrom(AssistantMessageTable, "WHERE conversation_id = $1 ORDER BY position", conversationID)
	if err != nil {
		return nil, fmt.Errorf("failed to select messages of assistant conversation %s: %w", conversationID, err)
	}
	messages := make([]*AssistantMessage, 0, len(rows))
	for _, r := range rows {
		messages = append(messages, r.(*AssistantMessage)) //nolint:forcetypeassert
	}
	return messages, nil
}

// CreateAssistantConversation saves a new conversation of a user and removes the ones over MaxAssistantConversations. If the user has
// the conversation already, it only saves the messages.
func CreateAssistantConversation(
	tx *reform.TX, user AssistantUser, id string, title AssistantText, messages []*AssistantMessage,
) (*AssistantConversation, error) {
	err := lockAssistantUser(tx, user.ID)
	if err != nil {
		return nil, err
	}
	conversation, err := AppendAssistantMessages(tx, user, id, 0, messages)
	if !errors.Is(err, ErrNotFound) {
		return conversation, err
	}

	now := Now()
	conversation = &AssistantConversation{
		ID: id, UserID: user.ID, Title: title, UserFilters: user.Filters, UserRole: user.Role, CreatedAt: now, UpdatedAt: now,
	}
	err = tx.Insert(conversation)
	pqErr, ok := errors.AsType[*pq.Error](err)
	if ok && pqErr.Code == pqerror.UniqueViolation {
		return nil, ErrAssistantConversationTaken
	}
	if err != nil {
		return nil, fmt.Errorf("failed to insert assistant conversation: %w", err)
	}
	err = saveAssistantMessages(tx, conversation, 0, messages)
	if err != nil {
		return nil, err
	}

	_, err = tx.DeleteFrom(AssistantConversationTable, "WHERE id IN (SELECT id FROM assistant_conversations WHERE user_id = $1"+
		" ORDER BY updated_at DESC, created_at DESC, id OFFSET $2)", user.ID, MaxAssistantConversations)
	if err != nil {
		return nil, fmt.Errorf("failed to delete the oldest assistant conversations: %w", err)
	}
	return conversation, nil
}

// AppendAssistantMessages saves messages of a user's conversation from a position on. An answer that is already there is replaced by
// one of the same exchange. If another exchange is there, the chat went on somewhere else.
func AppendAssistantMessages(
	tx *reform.TX, user AssistantUser, id string, position int, messages []*AssistantMessage,
) (*AssistantConversation, error) {
	conversation, err := findAssistantConversation(tx.Querier, user.ID, id, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	count, err := tx.Count(AssistantMessageTable, "WHERE conversation_id = $1", id)
	if err != nil {
		return nil, fmt.Errorf("failed to count messages of assistant conversation %s: %w", id, err)
	}
	if position > count {
		return nil, ErrAssistantPositionGap
	}

	err = saveAssistantMessages(tx, conversation, position, messages)
	if err != nil {
		return nil, err
	}
	if !user.hasAccess(conversation.UserFilters, conversation.UserRole) {
		conversation.MixedAccess = true
	}
	conversation.UpdatedAt = Now()
	err = tx.UpdateColumns(conversation, "mixed_access", "updated_at")
	if err != nil {
		return nil, fmt.Errorf("failed to update assistant conversation %s: %w", id, err)
	}
	return conversation, nil
}

func saveAssistantMessages(tx *reform.TX, conversation *AssistantConversation, position int, messages []*AssistantMessage) error {
	now := Now()
	for i, m := range messages {
		res, err := tx.Exec(`
			INSERT INTO assistant_messages (id, conversation_id, position, exchange_id, role, parts, api_messages, search_text, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (conversation_id, position) DO UPDATE SET
				parts = EXCLUDED.parts,
				api_messages = EXCLUDED.api_messages,
				search_text = EXCLUDED.search_text
			WHERE assistant_messages.exchange_id = EXCLUDED.exchange_id AND assistant_messages.role = EXCLUDED.role
				AND (EXCLUDED.role <> $10 OR assistant_messages.parts = EXCLUDED.parts)`,
			uuid.NewString(), conversation.ID, position+i, m.ExchangeID, m.Role, m.Parts, m.APIMessages, m.SearchText, now, AssistantMessageRoleUser)
		if err != nil {
			return fmt.Errorf("failed to save a message of assistant conversation %s: %w", conversation.ID, err)
		}
		saved, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to save a message of assistant conversation %s: %w", conversation.ID, err)
		}
		if saved == 0 {
			return ErrAssistantConversationChanged
		}
	}

	var count, bytes int
	err := tx.QueryRow("SELECT count(*), coalesce(sum(octet_length(parts) + octet_length(api_messages)), 0)"+
		" FROM assistant_messages WHERE conversation_id = $1", conversation.ID).Scan(&count, &bytes)
	if err != nil {
		return fmt.Errorf("failed to measure assistant conversation %s: %w", conversation.ID, err)
	}
	if count > MaxAssistantMessages || bytes > MaxAssistantConversationBytes {
		return ErrAssistantConversationFull
	}
	return nil
}

// RenameAssistantConversation changes the title of a user's conversation, which does not count as a use of it.
func RenameAssistantConversation(tx *reform.TX, userID int, id string, title AssistantText) (*AssistantConversation, error) {
	conversation, err := findAssistantConversation(tx.Querier, userID, id, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	conversation.Title = title
	err = tx.UpdateColumns(conversation, "title")
	if err != nil {
		return nil, fmt.Errorf("failed to rename assistant conversation %s: %w", id, err)
	}
	return conversation, nil
}

// DeleteAssistantConversation deletes a user's conversation with its messages, or returns ErrNotFound.
func DeleteAssistantConversation(q *reform.Querier, userID int, id string) error {
	deleted, err := q.DeleteFrom(AssistantConversationTable, "WHERE id = $1 AND user_id = $2", id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete assistant conversation %s: %w", id, err)
	}
	if deleted == 0 {
		return fmt.Errorf("assistant conversation %s: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteAssistantConversations deletes all conversations of a user with their messages.
func DeleteAssistantConversations(q *reform.Querier, userID int) error {
	_, err := q.DeleteFrom(AssistantConversationTable, "WHERE user_id = $1", userID)
	if err != nil {
		return fmt.Errorf("failed to delete assistant conversations: %w", err)
	}
	return nil
}

// CleanupOldAssistantConversations deletes the conversations that were last used before olderThan, with their messages.
func CleanupOldAssistantConversations(q *reform.Querier, olderThan time.Time) error {
	_, err := q.DeleteFrom(AssistantConversationTable, "WHERE updated_at < $1", olderThan)
	if err != nil {
		return fmt.Errorf("failed to delete old assistant conversations: %w", err)
	}
	return nil
}

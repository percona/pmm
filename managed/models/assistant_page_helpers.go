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
	"strings"
	"time"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// Errors of the pages of the PMM Assistant.
var (
	// ErrAssistantPagesFull means that the user has MaxAssistantPages pages.
	ErrAssistantPagesFull = errors.New("user has the maximum number of pages")
	// ErrAssistantPageChanged means that the page has another revision than the one that a change is based on.
	ErrAssistantPageChanged = errors.New("page has another revision")
)

// selectAssistantPages returns the pages that the tail of the query selects, each with the ID of its pin.
func selectAssistantPages(q *reform.Querier, columns, tail string, args ...any) ([]*AssistantPage, error) {
	rows, err := q.Query("SELECT "+columns+", coalesce((SELECT id FROM assistant_pins WHERE page_id = assistant_pages.id), '')"+
		" FROM assistant_pages "+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant pages: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var pages []*AssistantPage
	for rows.Next() {
		page := &AssistantPage{}
		err = rows.Scan(append(page.Pointers(), &page.PinID)...)
		if err != nil {
			return nil, fmt.Errorf("failed to read assistant pages: %w", err)
		}
		err = page.AfterFind()
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read assistant pages: %w", err)
	}
	return pages, nil
}

// FindAssistantPages returns the pages of a user without their content, the last changed first.
func FindAssistantPages(q *reform.Querier, userID int) ([]*AssistantPage, error) {
	return selectAssistantPages(q, assistantListColumns(AssistantPageTable, "content"), "WHERE user_id = $1 ORDER BY updated_at DESC, id", userID)
}

// FindAssistantPage returns a page of a user with its content, or ErrNotFound if it does not exist or is another user's.
func FindAssistantPage(q *reform.Querier, userID int, id string) (*AssistantPage, error) {
	return findAssistantPage(q, userID, id, "")
}

func findAssistantPage(q *reform.Querier, userID int, id, lock string) (*AssistantPage, error) {
	pages, err := selectAssistantPages(q, strings.Join(AssistantPageTable.Columns(), ", "), "WHERE id = $1 AND user_id = $2"+lock, id, userID)
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("assistant page %s: %w", id, ErrNotFound)
	}
	return pages[0], nil
}

// TextsShareable reports whether it is known what the user could read when the page was written. Without that, nobody else may read the
// texts of a link to the page.
func (p *AssistantPage) TextsShareable() bool {
	return p.AccessFilters != nil && p.AccessRole != nil
}

// IsBeyondAccessOf reports whether the texts of the page can hold data that the user, who has it, can't read now.
func (p *AssistantPage) IsBeyondAccessOf(user AssistantUser) bool {
	return !user.covers(p.AccessFilters, p.AccessRole)
}

// setAccess sets the access of a page to what the user can read now, or to nil if the user wrote a part of the conversation with
// another access. A conversation that the user doesn't have is one that is not saved yet, so all of it is from now.
func (p *AssistantPage) setAccess(q *reform.Querier, user AssistantUser, conversationID string) error {
	p.AccessFilters, p.AccessRole = &user.Filters, &user.Role
	if conversationID == "" {
		return nil
	}
	conversation, err := findAssistantConversation(q, user.ID, conversationID, " FOR SHARE")
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !user.hasAccessOf(conversation) {
		p.AccessFilters, p.AccessRole = nil, nil
	}
	return nil
}

// checkCopied sets the access of a page to nil if its texts are from a link and can hold data that the user can't read now. The link
// is gone if it was deleted while the user had it open.
func (p *AssistantPage) checkCopied(q *reform.Querier, user AssistantUser, shareID string) error {
	share, err := FindAssistantShare(q, user, shareID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if share == nil || !user.covers(share.AuthorFilters, share.AuthorRole) {
		p.AccessFilters, p.AccessRole = nil, nil
	}
	return nil
}

// CreateAssistantPageParams are the fields of a new page.
type CreateAssistantPageParams struct {
	Title   AssistantText
	Content AssistantText
	// ConversationID is the conversation that the page comes from; empty if there is none.
	ConversationID string
	// ShareID is the link that the texts are copied from; empty if there is none.
	ShareID string
}

// CreateAssistantPage saves a new page of a user, or returns ErrAssistantPagesFull.
func CreateAssistantPage(tx *reform.TX, user AssistantUser, params *CreateAssistantPageParams) (*AssistantPage, error) {
	err := lockAssistantUser(tx, user.ID)
	if err != nil {
		return nil, err
	}
	count, err := tx.Count(AssistantPageTable, "WHERE user_id = $1", user.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to count assistant pages: %w", err)
	}
	if count >= MaxAssistantPages {
		return nil, ErrAssistantPagesFull
	}

	now := Now()
	page := &AssistantPage{
		ID: uuid.NewString(), UserID: user.ID, Title: params.Title, Content: params.Content, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	err = page.setAccess(tx.Querier, user, params.ConversationID)
	if err != nil {
		return nil, err
	}
	if params.ShareID != "" {
		err = page.checkCopied(tx.Querier, user, params.ShareID)
		if err != nil {
			return nil, err
		}
	}
	err = tx.Insert(page)
	if err != nil {
		return nil, fmt.Errorf("failed to insert assistant page: %w", err)
	}
	return page, nil
}

// UpdateAssistantPageParams are the changes of a page. Fields that are nil stay unchanged.
type UpdateAssistantPageParams struct {
	// Revision is the one that the changes are based on.
	Revision int32
	Title    *AssistantText
	Content  *AssistantText
	// ConversationID is the conversation that the changes come from; empty if there is none.
	ConversationID string
}

// UpdateAssistantPage changes a user's page, or returns ErrNotFound if it does not exist or is another user's, and
// ErrAssistantPageChanged if it has another revision.
func UpdateAssistantPage(tx *reform.TX, user AssistantUser, id string, params *UpdateAssistantPageParams) (*AssistantPage, error) {
	page, err := findAssistantPage(tx.Querier, user.ID, id, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if page.Revision != params.Revision {
		return nil, ErrAssistantPageChanged
	}

	title, content := page.Title, page.Content
	if params.Title != nil {
		page.Title = *params.Title
	}
	if params.Content != nil {
		page.Content = *params.Content
	}
	if page.Title == title && page.Content == content {
		return page, nil
	}

	// A part of the page can be from before the change, so an access that is unknown or another one can't become the one of now.
	if page.TextsShareable() && user.hasAccess(*page.AccessFilters, *page.AccessRole) {
		err = page.setAccess(tx.Querier, user, params.ConversationID)
		if err != nil {
			return nil, err
		}
	} else {
		page.AccessFilters, page.AccessRole = nil, nil
	}
	page.Revision++
	page.UpdatedAt = Now()
	err = tx.UpdateColumns(page, "title", "content", "revision", "access_filters", "access_role", "updated_at")
	if err != nil {
		return nil, fmt.Errorf("failed to update assistant page %s: %w", id, err)
	}
	return page, nil
}

// DeleteAssistantPage deletes a user's page with its pin and its links, or returns ErrNotFound.
func DeleteAssistantPage(q *reform.Querier, userID int, id string) error {
	deleted, err := q.DeleteFrom(AssistantPageTable, "WHERE id = $1 AND user_id = $2", id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete assistant page %s: %w", id, err)
	}
	if deleted == 0 {
		return fmt.Errorf("assistant page %s: %w", id, ErrNotFound)
	}
	return nil
}

// releaseAssistantPage notes that a pin or a link of the page is about to be deleted, so that the page is not deleted right after it.
func releaseAssistantPage(tx *reform.TX, id string) error {
	_, err := tx.Exec("UPDATE assistant_pages SET released_at = $1 WHERE id = $2", Now(), id)
	if err != nil {
		return fmt.Errorf("failed to release assistant page %s: %w", id, err)
	}
	return nil
}

// CleanupOldAssistantPages deletes the pages that have neither a pin nor a link, if their last change and the deletion of their last
// pin or link were before olderThan.
func CleanupOldAssistantPages(tx *reform.TX, olderThan time.Time) error {
	// A pin or link that is being made holds a lock on its page. Only a statement that starts after that sees it.
	_, err := tx.Exec("SELECT FROM assistant_pages WHERE updated_at < $1 FOR UPDATE", olderThan)
	if err != nil {
		return fmt.Errorf("failed to lock old assistant pages: %w", err)
	}
	_, err = tx.DeleteFrom(AssistantPageTable, "WHERE updated_at < $1 AND (released_at IS NULL OR released_at < $1)"+
		" AND NOT EXISTS (SELECT FROM assistant_pins WHERE page_id = assistant_pages.id)"+
		" AND NOT EXISTS (SELECT FROM assistant_shares WHERE page_id = assistant_pages.id)", olderThan)
	if err != nil {
		return fmt.Errorf("failed to delete old assistant pages: %w", err)
	}
	return nil
}

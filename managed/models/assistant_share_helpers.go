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

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// ErrAssistantSharesFull means that the user has MaxAssistantShares links to pages.
var ErrAssistantSharesFull = errors.New("user has the maximum number of links")

// FindAssistantShares returns the links to a page without their content, the newest first. The caller has to check whose page it is.
func FindAssistantShares(q *reform.Querier, pageID string) ([]*AssistantShare, error) {
	rows, err := q.Query("SELECT "+assistantListColumns(AssistantShareTable, "content")+
		" FROM assistant_shares WHERE page_id = $1 ORDER BY created_at DESC, id", pageID)
	if err != nil {
		return nil, fmt.Errorf("failed to select links to assistant page %s: %w", pageID, err)
	}
	defer rows.Close() //nolint:errcheck

	var shares []*AssistantShare
	for {
		share := &AssistantShare{}
		err = q.NextRow(share, rows)
		if errors.Is(err, reform.ErrNoRows) {
			return shares, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read links to assistant page %s: %w", pageID, err)
		}
		shares = append(shares, share)
	}
}

// FindAssistantShare returns a link with its content, or ErrNotFound. Every user can open it, but the texts are only for its author
// and for users who can read all that the author could: see AssistantShare.TextsReadable.
func FindAssistantShare(q *reform.Querier, user AssistantUser, id string) (*AssistantShare, error) {
	share := &AssistantShare{}
	err := q.QueryRow("SELECT "+strings.Join(AssistantShareTable.Columns(), ", ")+", (user_id = $1 OR ("+assistantCovered+")) IS TRUE"+
		" FROM assistant_shares WHERE id = $4", user.ID, user.Filters, user.Role, id).Scan(append(share.Pointers(), &share.TextsReadable)...)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant link %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant link %s: %w", id, err)
	}
	return share, share.AfterFind()
}

// CreateAssistantShare saves a link to a user's page as it is now, or returns ErrNotFound, ErrAssistantSharesFull, or
// ErrAssistantPageChanged if the page has another revision.
func CreateAssistantShare(tx *reform.TX, userID int, author, pageID string, revision int32) (*AssistantShare, error) {
	err := lockAssistantUser(tx, userID)
	if err != nil {
		return nil, err
	}
	page, err := findAssistantPage(tx.Querier, userID, pageID, " FOR SHARE")
	if err != nil {
		return nil, err
	}
	if page.Revision != revision {
		return nil, ErrAssistantPageChanged
	}
	count, err := tx.Count(AssistantShareTable, "WHERE user_id = $1", userID)
	if err != nil {
		return nil, fmt.Errorf("failed to count links to assistant pages: %w", err)
	}
	if count >= MaxAssistantShares {
		return nil, ErrAssistantSharesFull
	}

	share := &AssistantShare{
		ID: uuid.NewString(), PageID: page.ID, UserID: userID, Author: author, Title: page.Title, Content: page.Content,
		AuthorFilters: page.AccessFilters, AuthorRole: page.AccessRole, CreatedAt: Now(), TextsReadable: true,
	}
	err = tx.Insert(share)
	if err != nil {
		return nil, fmt.Errorf("failed to insert link to assistant page %s: %w", pageID, err)
	}
	return share, nil
}

// CanBeDeletedBy reports whether a user can delete the link.
func (s *AssistantShare) CanBeDeletedBy(user AssistantUser) bool {
	return s.UserID == user.ID || user.isAdmin()
}

// DeleteAssistantShare deletes a link, or returns ErrNotFound if it does not exist or the user can't delete it.
func DeleteAssistantShare(tx *reform.TX, user AssistantUser, id string) error {
	share := &AssistantShare{}
	err := tx.SelectOneTo(share, "WHERE id = $1", id)
	if errors.Is(err, reform.ErrNoRows) {
		return fmt.Errorf("assistant link %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to select assistant link %s: %w", id, err)
	}
	if !share.CanBeDeletedBy(user) {
		return fmt.Errorf("assistant link %s of another user: %w", id, ErrNotFound)
	}
	// Before the link, in the order in which the deletion of a page locks them.
	err = releaseAssistantPage(tx, share.PageID)
	if err != nil {
		return err
	}
	err = tx.Delete(share)
	if errors.Is(err, reform.ErrNoRows) {
		return fmt.Errorf("assistant link %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to delete assistant link %s: %w", id, err)
	}
	return nil
}

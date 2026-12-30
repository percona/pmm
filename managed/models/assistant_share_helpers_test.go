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

package models_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

// TestAssistantShares leaves out who can read the texts of a link: TestAssistantInvestigationSharing checks that with the same cases.
func TestAssistantShares(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier
	author := models.AssistantUser{ID: alice, Filters: `["{a=\"1\"}"]`, Role: models.AssistantRoleEditor}
	bobNow := newAssistantViewer(bob)
	cleanup := func(t *testing.T) {
		t.Helper()

		t.Cleanup(func() {
			_, err := db.DeleteFrom(models.AssistantPageTable, "")
			require.NoError(t, err)
		})
	}

	t.Run("KeepsPageAsItWas", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, author, "A", "")
		share := newAssistantShare(t, db, page)
		assert.Equal(t, &models.AssistantShare{
			ID: share.ID, PageID: page.ID, UserID: alice, Author: "alice", Title: "A", Content: testPageContent,
			AuthorFilters: &author.Filters, AuthorRole: &author.Role, CreatedAt: share.CreatedAt, TextsReadable: true,
		}, share)

		// The page changes, with another access, but the link stays as it was made.
		found, err := models.FindAssistantPage(q, alice, page.ID)
		require.NoError(t, err)
		assert.Equal(t, page.UpdatedAt, found.UpdatedAt)
		_, err = updateAssistantPage(db, newAssistantViewer(alice), page.ID, models.UpdateAssistantPageParams{
			Revision: 1, Title: new(models.AssistantText("B")), Content: new(models.AssistantText(`{"blocks":[]}`)),
		})
		require.NoError(t, err)
		opened, err := models.FindAssistantShare(q, author, share.ID)
		require.NoError(t, err)
		assert.Equal(t, share, opened)
	})

	t.Run("List", func(t *testing.T) {
		cleanup(t)
		page, other := newAssistantPage(t, db, author, "A", ""), newAssistantPage(t, db, author, "B", "")
		newAssistantShare(t, db, other)
		first, second := newAssistantShare(t, db, page), newAssistantShare(t, db, page)
		_, err := db.Exec("UPDATE assistant_shares SET created_at = $1 WHERE id = $2", models.Now().Add(-time.Hour), first.ID)
		require.NoError(t, err)

		shares, err := models.FindAssistantShares(q, page.ID)
		require.NoError(t, err)
		require.Len(t, shares, 2)
		assert.Equal(t, second.ID, shares[0].ID)
		assert.Equal(t, first.ID, shares[1].ID)
		for _, s := range shares {
			assert.Empty(t, s.Content)
		}
	})

	// Without a known access, no other user may read the texts.
	t.Run("UnknownAccess", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, author, "A", *newAssistantChat(t, db, newAssistantViewer(alice)))
		share := newAssistantShare(t, db, page)
		assert.Nil(t, share.AuthorFilters)
		assert.Nil(t, share.AuthorRole)

		for _, reader := range []models.AssistantUser{
			author, newAssistantViewer(alice), bobNow,
			{ID: bob, Filters: author.Filters, Role: author.Role},
			{ID: bob, Filters: models.AssistantNoFilters, Role: models.AssistantRoleGrafanaAdmin},
		} {
			opened, err := models.FindAssistantShare(q, reader, share.ID)
			require.NoError(t, err)
			assert.Equal(t, reader.ID == alice, opened.TextsReadable, "%+v", reader)
		}
	})

	t.Run("OldRevision", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, author, "A", "")
		_, err := updateAssistantPage(db, author, page.ID, models.UpdateAssistantPageParams{Revision: 1, Title: new(models.AssistantText("B"))})
		require.NoError(t, err)
		err = db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAssistantShare(tx, alice, "alice", page.ID, page.Revision)
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantPageChanged)
	})

	t.Run("Limit", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, author, "A", "")
		for range models.MaxAssistantShares {
			newAssistantShare(t, db, page)
		}
		err := db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAssistantShare(tx, alice, "alice", page.ID, page.Revision)
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantSharesFull)
		newAssistantShare(t, db, newAssistantPage(t, db, bobNow, "B", ""))
	})

	t.Run("Delete", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, author, "A", "")
		// An administrator can delete also a link with texts that the administrator can't read.
		admin := models.AssistantUser{ID: bob, Filters: `["{b=\"2\"}"]`, Role: models.AssistantRoleAdmin}
		editor := models.AssistantUser{ID: bob, Filters: author.Filters, Role: models.AssistantRoleEditor}
		for name, tt := range map[string]struct {
			user models.AssistantUser
			want bool
		}{
			"Author": {newAssistantViewer(alice), true},
			"Editor": {editor, false},
			"Admin":  {admin, true},
		} {
			share := newAssistantShare(t, db, page)
			assert.Equal(t, tt.want, share.CanBeDeletedBy(tt.user), name)
			err := db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantShare(tx, tt.user, share.ID) })
			_, findErr := models.FindAssistantShare(q, author, share.ID)
			if tt.want {
				require.NoError(t, err, name)
				require.ErrorIs(t, findErr, models.ErrNotFound, name)
				require.EqualError(t, findErr, fmt.Sprintf("assistant link %s: not found", share.ID), name)
				continue
			}
			require.ErrorIs(t, err, models.ErrNotFound, name)
			require.EqualError(t, err, fmt.Sprintf("assistant link %s of another user: not found", share.ID), name)
			require.NoError(t, findErr, name)
		}

		id := uuid.NewString()
		err := db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantShare(tx, admin, id) })
		require.EqualError(t, err, fmt.Sprintf("assistant link %s: not found", id))
	})
}

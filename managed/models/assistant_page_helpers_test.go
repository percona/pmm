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
	"slices"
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

const testPageContent = models.AssistantText(`{"blocks":[{"id":"a","type":"text","text":"5 QPS"}]}`)

// newAssistantPage saves a page of the user that comes from the conversation.
func newAssistantPage(t *testing.T, db *reform.DB, user models.AssistantUser, title models.AssistantText, conversationID string) *models.AssistantPage {
	t.Helper()

	var page *models.AssistantPage
	require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
		var err error
		page, err = models.CreateAssistantPage(tx, user, &models.CreateAssistantPageParams{Title: title, Content: testPageContent, ConversationID: conversationID})
		return err
	}))
	return page
}

func newAssistantPagePin(t *testing.T, db *reform.DB, page *models.AssistantPage) *models.AssistantPin {
	t.Helper()

	var pin *models.AssistantPin
	require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
		var err error
		pin, err = models.CreateAssistantPagePin(tx, page.UserID, page.ID)
		return err
	}))
	return pin
}

func newAssistantShare(t *testing.T, db *reform.DB, page *models.AssistantPage) *models.AssistantShare {
	t.Helper()

	var share *models.AssistantShare
	require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
		var err error
		share, err = models.CreateAssistantShare(tx, page.UserID, "alice", page.ID, page.Revision)
		return err
	}))
	return share
}

func updateAssistantPage(
	db *reform.DB, user models.AssistantUser, id string, params models.UpdateAssistantPageParams,
) (*models.AssistantPage, error) {
	var page *models.AssistantPage
	err := db.InTransaction(func(tx *reform.TX) error {
		var err error
		page, err = models.UpdateAssistantPage(tx, user, id, &params)
		return err
	})
	return page, err
}

func setAssistantPageAge(t *testing.T, db *reform.DB, id string, age time.Duration) {
	t.Helper()

	_, err := db.Exec("UPDATE assistant_pages SET updated_at = $1 WHERE id = $2", models.Now().Add(-age), id)
	require.NoError(t, err)
}

func countAssistantRows(t *testing.T, db *reform.DB, view reform.View) int {
	t.Helper()

	count, err := db.Count(view, "")
	require.NoError(t, err)
	return count
}

func TestAssistantPages(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier
	aliceNow, bobNow := newAssistantViewer(alice), newAssistantViewer(bob)
	cleanup := func(t *testing.T) {
		t.Helper()

		t.Cleanup(func() {
			for _, view := range []reform.View{models.AssistantPageTable, models.AssistantConversationTable, models.AssistantPinTable} {
				_, err := db.DeleteFrom(view, "")
				require.NoError(t, err)
			}
		})
	}
	titles := func(t *testing.T, userID int) []string {
		t.Helper()

		pages, err := models.FindAssistantPages(q, userID)
		require.NoError(t, err)
		res := make([]string, 0, len(pages))
		for _, p := range pages {
			assert.Empty(t, p.Content)
			res = append(res, string(p.Title))
		}
		return res
	}

	t.Run("CreateAndFind", func(t *testing.T) {
		cleanup(t)
		a, b := newAssistantPage(t, db, aliceNow, "A", ""), newAssistantPage(t, db, aliceNow, "B", "")
		newAssistantPage(t, db, bobNow, "C", "")
		setAssistantPageAge(t, db, b.ID, time.Hour)
		assert.Equal(t, int32(1), a.Revision)
		assert.Equal(t, a.CreatedAt, a.UpdatedAt)

		found, err := models.FindAssistantPage(q, alice, a.ID)
		require.NoError(t, err)
		assert.Equal(t, a, found)
		assert.Equal(t, []string{"A", "B"}, titles(t, alice))
		assert.Equal(t, []string{"C"}, titles(t, bob))

		// The page knows its pin, which is not a change of the page.
		pin := newAssistantPagePin(t, db, a)
		found, err = models.FindAssistantPage(q, alice, a.ID)
		require.NoError(t, err)
		a.PinID = pin.ID
		assert.Equal(t, a, found)
		pages, err := models.FindAssistantPages(q, alice)
		require.NoError(t, err)
		require.Len(t, pages, 2)
		assert.Equal(t, pin.ID, pages[0].PinID)
		assert.Empty(t, pages[1].PinID)
	})

	t.Run("Update", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, aliceNow, "A", "")
		setAssistantPageAge(t, db, page.ID, time.Hour)

		updated, err := updateAssistantPage(db, aliceNow, page.ID, models.UpdateAssistantPageParams{Revision: 1, Title: new(models.AssistantText("B"))})
		require.NoError(t, err)
		assert.WithinDuration(t, models.Now(), updated.UpdatedAt, time.Minute)
		page.Title, page.Revision, page.UpdatedAt = "B", 2, updated.UpdatedAt
		assert.Equal(t, page, updated)

		const content = models.AssistantText(`{"blocks":[]}`)
		updated, err = updateAssistantPage(db, aliceNow, page.ID, models.UpdateAssistantPageParams{Revision: 2, Content: new(content)})
		require.NoError(t, err)
		page.Content, page.Revision, page.UpdatedAt = content, 3, updated.UpdatedAt
		found, err := models.FindAssistantPage(q, alice, page.ID)
		require.NoError(t, err)
		assert.Equal(t, page, found)

		// The same title and content are not a change.
		setAssistantPageAge(t, db, page.ID, time.Hour)
		updated, err = updateAssistantPage(db, aliceNow, page.ID, models.UpdateAssistantPageParams{
			Revision: 3, Title: new(models.AssistantText("B")), Content: new(content),
		})
		require.NoError(t, err)
		assert.Equal(t, int32(3), updated.Revision)
		assert.WithinDuration(t, models.Now().Add(-time.Hour), updated.UpdatedAt, time.Minute)

		for _, revision := range []int32{1, 2, 4} {
			_, err = updateAssistantPage(db, aliceNow, page.ID, models.UpdateAssistantPageParams{
				Revision: revision, Title: new(models.AssistantText("C")),
			})
			require.ErrorIs(t, err, models.ErrAssistantPageChanged)
		}
		assert.Equal(t, []string{"B"}, titles(t, alice))
	})

	t.Run("Limit", func(t *testing.T) {
		cleanup(t)
		for range models.MaxAssistantPages {
			newAssistantPage(t, db, aliceNow, "A", "")
		}
		err := db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAssistantPage(tx, aliceNow, &models.CreateAssistantPageParams{Title: "One more", Content: testPageContent})
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantPagesFull)
		assert.Len(t, titles(t, alice), models.MaxAssistantPages)
		newAssistantPage(t, db, bobNow, "B", "")
	})

	t.Run("AnotherUser", func(t *testing.T) {
		cleanup(t)
		page := newAssistantPage(t, db, aliceNow, "A", "")
		// An administrator has no access to it either.
		other := models.AssistantUser{ID: bob, Filters: models.AssistantNoFilters, Role: models.AssistantRoleGrafanaAdmin}
		for name, call := range map[string]func(tx *reform.TX) error{
			"Find": func(tx *reform.TX) error {
				_, err := models.FindAssistantPage(tx.Querier, bob, page.ID)
				return err
			},
			"Update": func(tx *reform.TX) error {
				_, err := models.UpdateAssistantPage(tx, other, page.ID, &models.UpdateAssistantPageParams{Revision: 1, Title: new(models.AssistantText("B"))})
				return err
			},
			"Delete": func(tx *reform.TX) error { return models.DeleteAssistantPage(tx.Querier, bob, page.ID) },
			"Pin": func(tx *reform.TX) error {
				_, err := models.CreateAssistantPagePin(tx, bob, page.ID)
				return err
			},
			"Share": func(tx *reform.TX) error {
				_, err := models.CreateAssistantShare(tx, bob, "bob", page.ID, page.Revision)
				return err
			},
		} {
			err := db.InTransaction(call)
			require.ErrorIs(t, err, models.ErrNotFound, name)
			require.EqualError(t, err, fmt.Sprintf("assistant page %s: not found", page.ID), name)
		}
		assert.Empty(t, titles(t, bob))
		assert.Equal(t, []string{"A"}, titles(t, alice))
	})

	t.Run("Delete", func(t *testing.T) {
		cleanup(t)
		a, b := newAssistantPage(t, db, aliceNow, "A", ""), newAssistantPage(t, db, aliceNow, "B", "")
		newAssistantPagePin(t, db, a)
		pin, share := newAssistantPagePin(t, db, b), newAssistantShare(t, db, b)
		newAssistantShare(t, db, a)
		newAssistantShare(t, db, a)

		// Its pin and its links go with a page, and only these.
		require.NoError(t, models.DeleteAssistantPage(q, alice, a.ID))
		assert.Equal(t, []string{"B"}, titles(t, alice))
		assert.Equal(t, 1, countAssistantRows(t, db, models.AssistantPinTable))
		assert.Equal(t, 1, countAssistantRows(t, db, models.AssistantShareTable))
		require.ErrorIs(t, models.DeleteAssistantPage(q, alice, a.ID), models.ErrNotFound)

		// The page stays without its pin and its links.
		require.NoError(t, db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantPin(tx, alice, pin.ID) }))
		require.NoError(t, db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantShare(tx, aliceNow, share.ID) }))
		assert.Equal(t, []string{"B"}, titles(t, alice))
	})
}

// TestAssistantPageAccess checks which access a page records for its texts.
func TestAssistantPageAccess(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	author := models.AssistantUser{ID: alice, Filters: `["{a=\"1\"}"]`, Role: models.AssistantRoleEditor}
	otherFilters, otherRole := author, author
	otherFilters.Filters, otherRole.Role = models.AssistantNoFilters, models.AssistantRoleAdmin

	// newChat saves a conversation once with each of the accesses of its user.
	newChat := func(t *testing.T, saves ...models.AssistantUser) string {
		t.Helper()

		id := uuid.NewString()
		for _, user := range saves {
			require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
				_, err := models.CreateAssistantConversation(tx, user, id, "Chat", newAssistantExchange("e1", "q", "a"))
				return err
			}))
		}
		return id
	}
	// assertAccess checks that the page has the access of the author, or none.
	assertAccess := func(t *testing.T, known bool, page *models.AssistantPage) {
		t.Helper()

		found, err := models.FindAssistantPage(db.Querier, alice, page.ID)
		require.NoError(t, err)
		assert.Equal(t, page, found)
		assert.Equal(t, known, page.TextsShareable())
		pages, err := models.FindAssistantPages(db.Querier, alice)
		require.NoError(t, err)
		i := slices.IndexFunc(pages, func(p *models.AssistantPage) bool { return p.ID == page.ID })
		require.GreaterOrEqual(t, i, 0)
		assert.Equal(t, known, pages[i].TextsShareable())
		if !known {
			assert.Nil(t, page.AccessFilters)
			assert.Nil(t, page.AccessRole)
			return
		}
		assert.Equal(t, &author.Filters, page.AccessFilters)
		assert.Equal(t, &author.Role, page.AccessRole)
	}

	chats := map[string]struct {
		id   string
		want bool
	}{
		"NoChat":           {"", true},
		"NotSavedYet":      {uuid.NewString(), true},
		"AnotherUser":      {newChat(t, newAssistantViewer(bob)), true},
		"SameAccess":       {newChat(t, author, author), true},
		"OtherFilters":     {newChat(t, otherFilters), false},
		"OtherRole":        {newChat(t, otherRole), false},
		"MixedAccess":      {newChat(t, author, otherFilters), false},
		"MixedAccessSince": {newChat(t, author, otherRole, author), false},
	}
	for name, tt := range chats {
		t.Run("Create/"+name, func(t *testing.T) {
			assertAccess(t, tt.want, newAssistantPage(t, db, author, "A", tt.id))
		})

		for field, params := range map[string]models.UpdateAssistantPageParams{
			"Title":   {Revision: 1, Title: new(models.AssistantText("B"))},
			"Content": {Revision: 1, Content: new(models.AssistantText(`{"blocks":[]}`))},
		} {
			t.Run("Update"+field+"/"+name, func(t *testing.T) {
				page := newAssistantPage(t, db, author, "A", "")
				params.ConversationID = tt.id
				page, err := updateAssistantPage(db, author, page.ID, params)
				require.NoError(t, err)
				assertAccess(t, tt.want, page)

				// What was written in a chat with another access stays unknown.
				page, err = updateAssistantPage(db, author, page.ID, models.UpdateAssistantPageParams{Revision: 2, Title: new(models.AssistantText("C"))})
				require.NoError(t, err)
				assertAccess(t, tt.want, page)
			})
		}
	}

	// The texts of a copy are as old as those of the link, so it has no access that is less than that of the link.
	link := newAssistantShare(t, db, newAssistantPage(t, db, author, "A", ""))
	unknown := newAssistantShare(t, db, newAssistantPage(t, db, author, "A", chats["MixedAccess"].id))
	for name, tt := range map[string]struct {
		user    models.AssistantUser
		shareID string
		want    bool
	}{
		"SameAccess":    {author, link.ID, true},
		"OtherUser":     {models.AssistantUser{ID: bob, Filters: author.Filters, Role: author.Role}, link.ID, true},
		"NoFilters":     {otherFilters, link.ID, true},
		"HigherRole":    {otherRole, link.ID, true},
		"LowerRole":     {models.AssistantUser{ID: alice, Filters: author.Filters, Role: models.AssistantRoleViewer}, link.ID, false},
		"OtherFilters":  {models.AssistantUser{ID: alice, Filters: `["{b=\"2\"}"]`, Role: author.Role}, link.ID, false},
		"UnknownAccess": {author, unknown.ID, false},
		"DeletedLink":   {author, uuid.NewString(), false},
	} {
		t.Run("Copy/"+name, func(t *testing.T) {
			var page *models.AssistantPage
			require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
				var err error
				page, err = models.CreateAssistantPage(tx, tt.user, &models.CreateAssistantPageParams{Title: "A", Content: testPageContent, ShareID: tt.shareID})
				return err
			}))
			assert.Equal(t, tt.want, page.TextsShareable())
			assert.Equal(t, tt.want, !page.IsBeyondAccessOf(tt.user))
			if tt.want {
				assert.Equal(t, &tt.user.Filters, page.AccessFilters)
				assert.Equal(t, &tt.user.Role, page.AccessRole)
			}
		})
	}

	for name, other := range map[string]models.AssistantUser{"OtherFilters": otherFilters, "OtherRole": otherRole} {
		t.Run("Changed/"+name, func(t *testing.T) {
			page := newAssistantPage(t, db, author, "A", "")

			// Nothing new is written.
			page, err := updateAssistantPage(db, other, page.ID, models.UpdateAssistantPageParams{
				Revision: 1, Title: &page.Title, Content: &page.Content, ConversationID: chats["MixedAccess"].id,
			})
			require.NoError(t, err)
			assertAccess(t, true, page)

			for i, user := range []models.AssistantUser{other, other, author} {
				page, err = updateAssistantPage(db, user, page.ID, models.UpdateAssistantPageParams{
					Revision: page.Revision, Title: new(models.AssistantText(fmt.Sprintf("B%d", i))),
				})
				require.NoError(t, err)
				assertAccess(t, false, page)
			}
		})
	}
}

func TestCleanupOldAssistantPages(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	user := newAssistantViewer(alice)
	const retention = time.Hour
	run := func() error {
		return db.InTransaction(func(tx *reform.TX) error { return models.CleanupOldAssistantPages(tx, models.Now().Add(-retention)) })
	}
	titles := func(t *testing.T) []models.AssistantText {
		t.Helper()

		pages, err := models.FindAssistantPages(db.Querier, alice)
		require.NoError(t, err)
		res := make([]models.AssistantText, 0, len(pages))
		for _, p := range pages {
			res = append(res, p.Title)
		}
		return res
	}

	for title, age := range map[models.AssistantText]time.Duration{
		"New": retention - time.Minute, "Old": retention + time.Minute, "Pinned": 2 * retention, "Linked": 3 * retention, "Both": 4 * retention,
	} {
		page := newAssistantPage(t, db, user, title, "")
		if title == "Pinned" || title == "Both" {
			newAssistantPagePin(t, db, page)
		}
		if title == "Linked" || title == "Both" {
			newAssistantShare(t, db, page)
		}
		setAssistantPageAge(t, db, page.ID, age)
	}
	require.NoError(t, run())
	assert.Equal(t, []models.AssistantText{"New", "Pinned", "Linked", "Both"}, titles(t))

	// A page stays for the same time after its pin and its links are deleted.
	pins, err := models.FindAssistantPins(db.Querier, alice)
	require.NoError(t, err)
	for _, pin := range pins {
		require.NoError(t, db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantPin(tx, alice, pin.ID) }))
	}
	pages, err := models.FindAssistantPages(db.Querier, alice)
	require.NoError(t, err)
	for _, page := range pages {
		shares, err := models.FindAssistantShares(db.Querier, page.ID)
		require.NoError(t, err)
		for _, share := range shares {
			require.NoError(t, db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantShare(tx, user, share.ID) }))
		}
	}
	require.NoError(t, run())
	assert.Equal(t, []models.AssistantText{"New", "Pinned", "Linked", "Both"}, titles(t))
	_, err = db.Exec("UPDATE assistant_pages SET released_at = $1", models.Now().Add(-retention-time.Minute))
	require.NoError(t, err)
	require.NoError(t, run())
	assert.Equal(t, []models.AssistantText{"New"}, titles(t))

	for name, keep := range map[string]func(tx *reform.TX, page *models.AssistantPage) error{
		"Pin": func(tx *reform.TX, page *models.AssistantPage) error {
			_, err := models.CreateAssistantPagePin(tx, alice, page.ID)
			return err
		},
		"Share": func(tx *reform.TX, page *models.AssistantPage) error {
			_, err := models.CreateAssistantShare(tx, alice, "alice", page.ID, page.Revision)
			return err
		},
	} {
		t.Run(name+"Meanwhile", func(t *testing.T) {
			page := newAssistantPage(t, db, user, "Old", "")
			setAssistantPageAge(t, db, page.ID, 2*retention)
			tx, err := db.Begin()
			require.NoError(t, err)
			require.NoError(t, keep(tx, page))

			done := make(chan error)
			go func() { done <- run() }()
			require.Eventually(t, func() bool {
				var waiting bool
				err := db.QueryRow("SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database())").
					Scan(&waiting)
				return assert.NoError(t, err) && waiting
			}, 10*time.Second, 10*time.Millisecond)
			require.NoError(t, tx.Commit())
			require.NoError(t, <-done)

			_, err = models.FindAssistantPage(db.Querier, alice, page.ID)
			assert.NoError(t, err)
		})
	}
}

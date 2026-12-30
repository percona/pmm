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

// newAssistantChat saves a conversation of the user and returns its ID.
func newAssistantChat(t *testing.T, db *reform.DB, user models.AssistantUser) *string {
	t.Helper()

	id := uuid.NewString()
	require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
		_, err := models.CreateAssistantConversation(tx, user, id, "Chat", nil)
		return err
	}))
	return &id
}

func TestAssistantInvestigations(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	create := func(t *testing.T, user models.AssistantUser, investigation *models.AssistantInvestigation) *models.AssistantInvestigation {
		t.Helper()

		if investigation.Status == "" {
			investigation.Status = models.AssistantInvestigationStatusOpen
		}
		if investigation.ServiceNames == nil {
			investigation.ServiceNames = []string{}
		}
		investigation.Evidence = `[{"kind":"step"}]`
		err := db.InTransaction(func(tx *reform.TX) error {
			return models.CreateAssistantInvestigation(tx, user, investigation)
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := db.Exec("DELETE FROM assistant_investigations")
			require.NoError(t, err)
		})
		return investigation
	}
	update := func(user models.AssistantUser, id string, params *models.UpdateAssistantInvestigationParams) (*models.AssistantInvestigation, error) {
		var res *models.AssistantInvestigation
		err := db.InTransaction(func(tx *reform.TX) error {
			var err error
			res, err = models.UpdateAssistantInvestigation(tx, user, id, params)
			return err
		})
		return res, err
	}
	setUpdatedAt := func(t *testing.T, id string, updatedAt time.Time) {
		t.Helper()

		_, err := db.Exec("UPDATE assistant_investigations SET updated_at = $1 WHERE id = $2", updatedAt, id)
		require.NoError(t, err)
	}
	aliceNow, bobNow := newAssistantViewer(alice), newAssistantViewer(bob)

	t.Run("CreateAndFind", func(t *testing.T) {
		author := models.AssistantUser{ID: alice, Filters: `["{a=\"1\"}"]`, Role: models.AssistantRoleEditor}
		i := create(t, author, &models.AssistantInvestigation{
			Author: "alice", Title: "Slow orders", Summary: "s", RootCause: "r", Fix: "f",
			ServiceNames: []string{"mysql-1", "pg 'a, b'"}, Shared: true, Drafted: true, ConversationID: newAssistantChat(t, db, author),
		})
		assert.Equal(t, models.AssistantUser{ID: i.UserID, Filters: i.AuthorFilters, Role: i.AuthorRole}, author)
		assert.True(t, i.Shareable)
		found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
		require.NoError(t, err)
		assert.Equal(t, i, found)

		// A list has no evidence.
		list, err := models.FindAssistantInvestigations(q, aliceNow, models.FindAssistantInvestigationsParams{}, 0, 0)
		require.NoError(t, err)
		want := *i
		want.Evidence = ""
		assert.Equal(t, []*models.AssistantInvestigation{&want}, list)
	})

	t.Run("Conversation", func(t *testing.T) {
		own := newAssistantChat(t, db, aliceNow)
		i := create(t, aliceNow, &models.AssistantInvestigation{ConversationID: own, Shared: true})
		assert.Equal(t, own, i.ConversationID)

		// The investigation stays when its chat is deleted, also by the cleanup of old ones.
		setUpdatedAt(t, i.ID, models.Now().AddDate(-1, 0, 0))
		_, err := db.Exec("UPDATE assistant_conversations SET updated_at = $1", models.Now().AddDate(-1, 0, 0))
		require.NoError(t, err)
		require.NoError(t, models.CleanupOldAssistantConversations(q, models.Now().AddDate(0, 0, -90)))
		found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
		require.NoError(t, err)
		assert.Nil(t, found.ConversationID)
		assert.Equal(t, i.Evidence, found.Evidence)
	})

	t.Run("ListAndSearch", func(t *testing.T) {
		now := models.Now()
		for n, i := range []*models.AssistantInvestigation{
			{UserID: alice, Title: "Slow ORDERS", ServiceNames: []string{"mysql-1", "mysql-2"}},
			{UserID: alice, Title: "Disk", Summary: "100% full", Status: models.AssistantInvestigationStatusResolved, ServiceNames: []string{"pg_1"}},
			{UserID: alice, Title: "Shared by me", RootCause: "orders index", Shared: true, ServiceNames: []string{"mysql-1"}},
			{UserID: bob, Title: "Private of Bob", Fix: "orders"},
			{UserID: bob, Title: "Shared by Bob", Fix: "Add an index on orders", Shared: true, ServiceNames: []string{"mysql-1"}},
		} {
			i.ConversationID = newAssistantChat(t, db, newAssistantViewer(i.UserID))
			create(t, newAssistantViewer(i.UserID), i)
			setUpdatedAt(t, i.ID, now.Add(-time.Duration(n)*time.Minute))
		}

		type params = models.FindAssistantInvestigationsParams
		for name, tt := range map[string]struct {
			params params
			want   []string
		}{
			"All":           {params{}, []string{"Slow ORDERS", "Disk", "Shared by me", "Shared by Bob"}},
			"Mine":          {params{Scope: "mine"}, []string{"Slow ORDERS", "Disk", "Shared by me"}},
			"Shared":        {params{Scope: "shared"}, []string{"Shared by Bob"}},
			"Resolved":      {params{Status: "resolved"}, []string{"Disk"}},
			"Service":       {params{ServiceName: "mysql-1"}, []string{"Slow ORDERS", "Shared by me", "Shared by Bob"}},
			"PartOfService": {params{ServiceName: "mysql"}, []string{}},
			"Search":        {params{Search: "orders"}, []string{"Slow ORDERS", "Shared by me", "Shared by Bob"}},
			"SearchLiteral": {params{Search: "0%"}, []string{"Disk"}},
			"SearchService": {params{Search: "PG_1"}, []string{"Disk"}},
			"SearchNothing": {params{Search: "_1%"}, []string{}},
			"Everything":    {params{Scope: "mine", Status: "open", ServiceName: "mysql-1", Search: "index"}, []string{"Shared by me"}},
		} {
			investigations, err := models.FindAssistantInvestigations(q, aliceNow, tt.params, 0, 0)
			require.NoError(t, err)
			titles := make([]string, 0, len(investigations))
			for _, i := range investigations {
				titles = append(titles, string(i.Title))
			}
			assert.Equal(t, tt.want, titles, name)
			count, err := models.CountAssistantInvestigations(q, aliceNow, tt.params)
			require.NoError(t, err)
			assert.Equal(t, len(tt.want), count, name)
		}

		page, err := models.FindAssistantInvestigations(q, aliceNow, params{}, 1, 3)
		require.NoError(t, err)
		require.Len(t, page, 1)
		assert.Equal(t, models.AssistantText("Shared by Bob"), page[0].Title)
	})

	t.Run("Update", func(t *testing.T) {
		i := create(t, aliceNow, &models.AssistantInvestigation{
			Title: "T", Summary: "s", RootCause: "r", Fix: "f", ConversationID: newAssistantChat(t, db, aliceNow),
		})
		setUpdatedAt(t, i.ID, models.Now().Add(-time.Hour))

		resolved := models.AssistantInvestigationStatusResolved
		updated, err := update(aliceNow, i.ID, &models.UpdateAssistantInvestigationParams{Status: &resolved})
		require.NoError(t, err)
		assert.WithinDuration(t, models.Now(), updated.UpdatedAt, time.Minute)
		want := *i
		want.Status, want.UpdatedAt = resolved, updated.UpdatedAt
		assert.Equal(t, &want, updated)

		updated, err = update(aliceNow, i.ID, &models.UpdateAssistantInvestigationParams{
			Title: new(models.AssistantText("T2")), Summary: new(models.AssistantText("")), RootCause: new(models.AssistantText("r2")),
			Fix: new(models.AssistantText("f2")), Shared: new(true),
		})
		require.NoError(t, err)
		want.Title, want.Summary, want.RootCause, want.Fix, want.Shared = "T2", "", "r2", "f2", true
		want.UpdatedAt = updated.UpdatedAt
		found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
		require.NoError(t, err)
		assert.Equal(t, &want, found)
	})

	t.Run("Limit", func(t *testing.T) {
		i := create(t, aliceNow, &models.AssistantInvestigation{Title: "T"})
		_, err := db.Exec(`
			INSERT INTO assistant_investigations
			SELECT 'i' || n, user_id, author, title, status, summary, root_cause, fix, evidence, service_names, shared, author_filters, author_role,
				shareable, drafted, conversation_id, created_at, updated_at
			FROM assistant_investigations, generate_series(2, $1) n`, models.MaxAssistantInvestigations)
		require.NoError(t, err)

		again := *i
		err = db.InTransaction(func(tx *reform.TX) error { return models.CreateAssistantInvestigation(tx, aliceNow, &again) })
		require.ErrorIs(t, err, models.ErrAssistantInvestigationsFull)
		create(t, bobNow, &models.AssistantInvestigation{Title: "T"})
	})
}

// TestAssistantInvestigationSharing checks who can read, share and delete an investigation, with what its author could read when it was
// saved and what the users can read later. The texts of a page's link follow the same rule.
func TestAssistantInvestigationSharing(t *testing.T) {
	const (
		none            = models.AssistantNoFilters
		mysql, postgres = models.AssistantFilters(`["{service_type=\"mysql\"}"]`), models.AssistantFilters(`["{service_type=\"postgresql\"}"]`)
		both            = models.AssistantFilters(`["{service_type=\"mysql\"}","{service_type=\"postgresql\"}"]`)

		viewer, editor, admin, grafanaAdmin = models.AssistantRoleViewer, models.AssistantRoleEditor, models.AssistantRoleAdmin, models.AssistantRoleGrafanaAdmin
	)
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	save := func(user models.AssistantUser, shared bool, conversationID *string) (*models.AssistantInvestigation, error) {
		i := &models.AssistantInvestigation{
			Title: "T", Summary: "s", Status: "open", Evidence: `[]`, ServiceNames: []string{}, Shared: shared, ConversationID: conversationID,
		}
		return i, db.InTransaction(func(tx *reform.TX) error { return models.CreateAssistantInvestigation(tx, user, i) })
	}
	update := func(user models.AssistantUser, id string, params models.UpdateAssistantInvestigationParams) (*models.AssistantInvestigation, error) {
		var res *models.AssistantInvestigation
		err := db.InTransaction(func(tx *reform.TX) error {
			var err error
			res, err = models.UpdateAssistantInvestigation(tx, user, id, &params)
			return err
		})
		return res, err
	}
	remove := func(user models.AssistantUser, id string) error {
		return db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantInvestigation(tx, user, id) })
	}
	// reads reports whether the user finds the investigation, the only one of its test, by its ID and in the lists.
	reads := func(t *testing.T, user models.AssistantUser, id string) bool {
		t.Helper()

		_, err := models.FindAssistantInvestigation(q, user, id)
		found := err == nil
		if !found {
			require.ErrorIs(t, err, models.ErrNotFound)
			require.EqualError(t, err, fmt.Sprintf("assistant investigation %s: not found", id))
		}
		scope := models.AssistantInvestigationScopeMine
		if user.ID != alice {
			scope = models.AssistantInvestigationScopeShared
		}
		for _, params := range []models.FindAssistantInvestigationsParams{{}, {Scope: scope, Status: "open", Search: "t"}} {
			list, err := models.FindAssistantInvestigations(q, user, params, 0, 0)
			require.NoError(t, err)
			assert.Equal(t, found, len(list) == 1)
			count, err := models.CountAssistantInvestigations(q, user, params)
			require.NoError(t, err)
			assert.Len(t, list, count)
		}
		return found
	}
	cleanup := func(t *testing.T) {
		t.Helper()

		t.Cleanup(func() {
			for _, view := range []reform.View{models.AssistantInvestigationTable, models.AssistantConversationTable, models.AssistantPageTable} {
				_, err := db.DeleteFrom(view, "")
				require.NoError(t, err)
			}
		})
	}
	as := func(userID int, filters models.AssistantFilters, role models.AssistantRole) models.AssistantUser {
		return models.AssistantUser{ID: userID, Filters: filters, Role: role}
	}

	for name, tt := range map[string]struct {
		author, reader models.AssistantUser
		// What the reader can do with a shared investigation.
		read, remove bool
	}{
		"NobodyLimited":        {as(alice, none, viewer), as(bob, none, viewer), true, false},
		"SameFilters":          {as(alice, mysql, viewer), as(bob, mysql, viewer), true, false},
		"ReaderUnlimited":      {as(alice, mysql, viewer), as(bob, none, viewer), true, false},
		"AuthorUnlimited":      {as(alice, none, viewer), as(bob, mysql, viewer), false, false},
		"OtherFilters":         {as(alice, mysql, viewer), as(bob, postgres, viewer), false, false},
		"FewerFilters":         {as(alice, both, viewer), as(bob, mysql, viewer), false, false},
		"MoreFilters":          {as(alice, mysql, viewer), as(bob, both, viewer), false, false},
		"UnknownFilters":       {as(alice, mysql, viewer), as(bob, "", grafanaAdmin), false, false},
		"UnknownRole":          {as(alice, none, viewer), as(bob, none, 0), false, false},
		"SameRole":             {as(alice, mysql, editor), as(bob, mysql, editor), true, false},
		"EditorOfViewer":       {as(alice, mysql, viewer), as(bob, mysql, editor), true, false},
		"ViewerOfEditor":       {as(alice, mysql, editor), as(bob, mysql, viewer), false, false},
		"UnlimitedViewer":      {as(alice, mysql, editor), as(bob, none, viewer), false, false},
		"EditorOfAdmin":        {as(alice, none, admin), as(bob, none, editor), false, false},
		"AdminOfViewer":        {as(alice, mysql, viewer), as(bob, none, admin), true, true},
		"AdminOfAdmin":         {as(alice, none, admin), as(bob, none, admin), true, true},
		"AdminOfGrafanaAdmin":  {as(alice, none, grafanaAdmin), as(bob, none, admin), false, false},
		"AdminOtherFilters":    {as(alice, mysql, viewer), as(bob, postgres, admin), false, false},
		"GrafanaAdminOfEditor": {as(alice, mysql, editor), as(bob, none, grafanaAdmin), true, true},
	} {
		t.Run(name, func(t *testing.T) {
			cleanup(t)
			i, err := save(tt.author, false, newAssistantChat(t, db, tt.author))
			require.NoError(t, err)

			// A private one is there only for its author, whatever the author can read now.
			assert.False(t, reads(t, tt.reader, i.ID))
			require.ErrorIs(t, remove(tt.reader, i.ID), models.ErrNotFound)
			assert.True(t, reads(t, tt.author, i.ID))
			assert.True(t, reads(t, as(alice, tt.reader.Filters, tt.reader.Role), i.ID))

			shared, err := update(tt.author, i.ID, models.UpdateAssistantInvestigationParams{Shared: new(true)})
			require.NoError(t, err)
			assert.Equal(t, tt.read, reads(t, tt.reader, i.ID))
			assert.Equal(t, tt.read, !shared.IsBeyondAccessOf(tt.reader))
			page := newAssistantPage(t, db, tt.author, "T", "")
			assert.Equal(t, tt.read, !page.IsBeyondAccessOf(tt.reader))
			link, err := models.FindAssistantShare(q, tt.reader, newAssistantShare(t, db, page).ID)
			require.NoError(t, err)
			assert.Equal(t, tt.read, link.TextsReadable)
			assert.True(t, shared.CanBeDeletedBy(tt.author))
			_, err = update(tt.reader, i.ID, models.UpdateAssistantInvestigationParams{Shared: new(false)})
			require.ErrorIs(t, err, models.ErrNotFound)

			if tt.remove {
				assert.True(t, shared.CanBeDeletedBy(tt.reader))
				require.NoError(t, remove(tt.reader, i.ID))
				assert.False(t, reads(t, tt.author, i.ID))
				return
			}
			require.ErrorIs(t, remove(tt.reader, i.ID), models.ErrNotFound)
			require.NoError(t, remove(tt.author, i.ID))
			assert.False(t, reads(t, tt.author, i.ID))
		})
	}

	author := as(alice, mysql, editor)
	otherAccesses := map[string]models.AssistantUser{
		"OtherFilters": as(alice, none, editor),
		"LowerRole":    as(alice, mysql, viewer),
		"HigherRole":   as(alice, mysql, admin),
	}

	// A chat that was saved with other permissions can't be shared through an investigation.
	for otherName, other := range otherAccesses {
		for name, tt := range map[string]struct {
			// What the user could read each time that the chat was saved.
			saves []models.AssistantUser
			want  bool
		}{
			"Same":         {[]models.AssistantUser{author, author}, true},
			"Other":        {[]models.AssistantUser{other}, false},
			"Mixed":        {[]models.AssistantUser{author, other}, false},
			"MixedAndBack": {[]models.AssistantUser{author, other, author}, false},
		} {
			t.Run("Chat"+name+"/"+otherName, func(t *testing.T) {
				cleanup(t)
				id := uuid.NewString()
				for _, user := range tt.saves {
					require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
						_, err := models.CreateAssistantConversation(tx, user, id, "Chat", newAssistantExchange("e1", "q", "a"))
						return err
					}))
				}

				private, err := save(author, false, &id)
				require.NoError(t, err)
				assert.Equal(t, tt.want, private.Shareable)
				_, err = update(author, private.ID, models.UpdateAssistantInvestigationParams{Shared: new(true)})
				if tt.want {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, models.ErrAssistantNotShareable)
				}
				assert.Equal(t, tt.want, reads(t, as(bob, none, grafanaAdmin), private.ID))

				_, err = save(author, true, &id)
				if tt.want {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, models.ErrAssistantNotShareable)
				}
			})
		}
	}

	// What the author could read is unknown without the author's own chat.
	t.Run("NoChat", func(t *testing.T) {
		cleanup(t)
		for name, id := range map[string]*string{
			"Empty": nil, "Missing": new(uuid.NewString()), "AnotherUser": newAssistantChat(t, db, as(bob, mysql, editor)),
		} {
			_, err := save(author, true, id)
			require.ErrorIs(t, err, models.ErrAssistantChatUnknown, name)

			i, err := save(author, false, id)
			require.NoError(t, err)
			assert.False(t, i.Shareable, name)
			assert.Nil(t, i.ConversationID, name)
			_, err = update(author, i.ID, models.UpdateAssistantInvestigationParams{Shared: new(true)})
			require.ErrorIs(t, err, models.ErrAssistantChatUnknown, name)
			assert.True(t, reads(t, author, i.ID), name)
			assert.False(t, reads(t, as(bob, none, grafanaAdmin), i.ID), name)
			require.NoError(t, remove(author, i.ID))
		}
	})

	t.Run("ChatDeletedLater", func(t *testing.T) {
		cleanup(t)
		i, err := save(author, false, newAssistantChat(t, db, author))
		require.NoError(t, err)
		_, err = db.DeleteFrom(models.AssistantConversationTable, "")
		require.NoError(t, err)

		updated, err := update(author, i.ID, models.UpdateAssistantInvestigationParams{Shared: new(true)})
		require.NoError(t, err)
		assert.Nil(t, updated.ConversationID)
		assert.True(t, updated.Shareable)
		assert.True(t, reads(t, as(bob, none, grafanaAdmin), i.ID))
	})

	for name, other := range otherAccesses {
		t.Run("Edit/"+name, func(t *testing.T) {
			cleanup(t)
			i, err := save(author, true, newAssistantChat(t, db, author))
			require.NoError(t, err)
			reader := as(bob, mysql, editor)

			// Without a new text, sharing is as when the investigation was saved.
			resolved := models.AssistantInvestigationStatusResolved
			for _, params := range []models.UpdateAssistantInvestigationParams{
				{Status: &resolved, Title: &i.Title, Summary: &i.Summary},
				{Shared: new(false)},
				{Shared: new(true), Status: new(models.AssistantInvestigationStatusOpen)},
			} {
				updated, err := update(other, i.ID, params)
				require.NoError(t, err)
				assert.True(t, updated.Shareable)
				assert.Equal(t, params.Shared == nil || *params.Shared, updated.Shared)
			}
			assert.True(t, reads(t, reader, i.ID))
			assert.False(t, reads(t, as(bob, postgres, editor), i.ID))

			_, err = update(other, i.ID, models.UpdateAssistantInvestigationParams{Summary: new(models.AssistantText("new")), Shared: new(true)})
			require.ErrorIs(t, err, models.ErrAssistantNotShareable)
			assert.True(t, reads(t, reader, i.ID))

			updated, err := update(other, i.ID, models.UpdateAssistantInvestigationParams{Summary: new(models.AssistantText("new"))})
			require.NoError(t, err)
			assert.Equal(t, models.AssistantText("new"), updated.Summary)
			assert.False(t, updated.Shared)
			assert.False(t, reads(t, reader, i.ID))
			for _, user := range []models.AssistantUser{author, other} {
				_, err = update(user, i.ID, models.UpdateAssistantInvestigationParams{Shared: new(true)})
				require.ErrorIs(t, err, models.ErrAssistantNotShareable)
			}
			assert.False(t, reads(t, reader, i.ID))
		})
	}
}

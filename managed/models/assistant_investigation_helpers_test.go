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
	"github.com/lib/pq"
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

// testTimeline is a timeline as the database returns it.
var testTimeline = models.AssistantTimeline{
	{Time: time.Date(2026, time.December, 30, 14, 6, 0, 0, time.UTC), Text: `Load of "orders" > 5`},
	{Time: time.Date(2026, time.December, 30, 14, 7, 0, 500, time.UTC), Text: "Deploy"},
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
		if investigation.AlertRuleUIDs == nil {
			investigation.AlertRuleUIDs = []string{}
		}
		if investigation.Timeline == nil {
			investigation.Timeline = models.AssistantTimeline{}
		}
		if investigation.Evidence == "" {
			investigation.Evidence = `[{"kind":"step"}]`
		}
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
			Timeline: testTimeline, Confidence: "medium", ConfidenceReason: "c",
			ServiceNames: []string{"mysql-1", "pg 'a, b'"}, AlertRuleUIDs: []string{"rule-1", "rule_2"}, Shared: true, Drafted: true, ConversationID: newAssistantChat(t, db, author),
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
		chat := newAssistantChat(t, db, aliceNow)
		for n, i := range []*models.AssistantInvestigation{
			{UserID: alice, Title: "Slow ORDERS", ServiceNames: []string{"mysql-1", "mysql-2"}},
			{UserID: alice, Title: "Disk", Summary: "100% full", Status: models.AssistantInvestigationStatusResolved, ServiceNames: []string{"pg_1"}, AlertRuleUIDs: []string{"rule-2"}},
			{UserID: alice, Title: "Shared by me", RootCause: "orders index", Shared: true, ServiceNames: []string{"mysql-1"}},
			{UserID: bob, Title: "Private of Bob", Fix: "orders", AlertRuleUIDs: []string{"rule-1"}},
			{
				UserID: bob, Title: "Shared by Bob", Fix: "Add an index on orders", Shared: true, ServiceNames: []string{"mysql-1"},
				AlertRuleUIDs: []string{"rule-1", "rule-3"},
			},
			{
				UserID: alice, Title: "Locks", ConfidenceReason: "Only one deadlock", ConversationID: chat,
				Timeline: models.AssistantTimeline{{Text: "Deploy"}, {Text: "First \"<timeout>\""}},
			},
		} {
			if i.ConversationID == nil {
				i.ConversationID = newAssistantChat(t, db, newAssistantViewer(i.UserID))
			}
			create(t, newAssistantViewer(i.UserID), i)
			if i.Title == "Locks" {
				_, err := update(aliceNow, i.ID, &models.UpdateAssistantInvestigationParams{TicketID: new(models.AssistantText("INC0010023"))})
				require.NoError(t, err)
			}
			setUpdatedAt(t, i.ID, now.Add(-time.Duration(n)*time.Minute))
		}

		type params = models.FindAssistantInvestigationsParams
		for name, tt := range map[string]struct {
			params params
			want   []string
		}{
			"All":           {params{}, []string{"Slow ORDERS", "Disk", "Shared by me", "Shared by Bob", "Locks"}},
			"Mine":          {params{Scope: "mine"}, []string{"Slow ORDERS", "Disk", "Shared by me", "Locks"}},
			"Shared":        {params{Scope: "shared"}, []string{"Shared by Bob"}},
			"Resolved":      {params{Status: "resolved"}, []string{"Disk"}},
			"Service":       {params{ServiceName: "mysql-1"}, []string{"Slow ORDERS", "Shared by me", "Shared by Bob"}},
			"PartOfService": {params{ServiceName: "mysql"}, []string{}},
			"Search":        {params{Search: "orders"}, []string{"Slow ORDERS", "Shared by me", "Shared by Bob"}},
			"SearchLiteral": {params{Search: "0%"}, []string{"Disk"}},
			"SearchService": {params{Search: "PG_1"}, []string{"Disk"}},
			"SearchNothing": {params{Search: "_1%"}, []string{}},
			"SearchReason":  {params{Search: "DEADLOCK"}, []string{"Locks"}},
			"SearchEvent":   {params{Search: `"<Timeout>"`}, []string{"Locks"}},
			// Of the timeline, only the texts are searched.
			"SearchJSON":   {params{Search: "0001-01"}, []string{}},
			"SearchTicket": {params{Search: "inc0010"}, []string{"Locks"}},
			"Chat":         {params{ConversationID: *chat}, []string{"Locks"}},
			"AlertRule":    {params{AlertRuleUIDs: []string{"rule-1"}}, []string{"Shared by Bob"}},
			"AlertRules":   {params{AlertRuleUIDs: []string{"rule-3", "rule-2", "rule"}}, []string{"Disk", "Shared by Bob"}},
			"NoAlertRules": {params{Search: "disk", AlertRuleUIDs: []string{}}, []string{"Disk"}},
			"Everything":   {params{Scope: "mine", Status: "open", ServiceName: "mysql-1", Search: "index"}, []string{"Shared by me"}},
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

		page, err := models.FindAssistantInvestigations(q, aliceNow, params{}, 1, 4)
		require.NoError(t, err)
		require.Len(t, page, 1)
		assert.Equal(t, models.AssistantText("Locks"), page[0].Title)

		// Nobody learns that a shared investigation is from a chat that they know the ID of.
		_, err = db.Exec("UPDATE assistant_investigations SET shared = TRUE")
		require.NoError(t, err)
		others, err := models.FindAssistantInvestigations(q, bobNow, params{ConversationID: *chat}, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, others)
		count, err := models.CountAssistantInvestigations(q, bobNow, params{ConversationID: *chat})
		require.NoError(t, err)
		assert.Zero(t, count)
	})

	t.Run("QueryIDs", func(t *testing.T) {
		i := create(t, aliceNow, &models.AssistantInvestigation{Title: "T", ConversationID: newAssistantChat(t, db, aliceNow)})
		assert.Empty(t, i.QueryIDs)

		evidence := models.AssistantText(`[{"type":"block","snapshot":{"queryid": "B_2","data":{"queries":[{"queryid":"A1"},{"queryid":"A1"}]}}},` +
			`{"type":"step","input":"{\n  \"queryid\": \"C-3\"\n}","output":"{\"queryid\":\"D4\"}"},{"type":"step","input":"{\"query_ref\":{\"queryid\":\"E5\"}}"},` +
			`{"type":"step","input":"{\"queryid\": \"cut"},{"snapshot":{"queryid":5}},{"snapshot":{"queryid":"no id"}},{"queryid":"F6"},7]`)
		updated, err := update(aliceNow, i.ID, &models.UpdateAssistantInvestigationParams{Evidence: &evidence, FromConversation: true})
		require.NoError(t, err)
		assert.Equal(t, pq.StringArray{"B_2", "C-3", "E5"}, updated.QueryIDs)
		found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
		require.NoError(t, err)
		assert.Equal(t, updated, found)
		assert.Equal(t, evidence, found.Evidence)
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
			Timeline: &testTimeline, Confidence: new(models.AssistantConfidence("high")), ConfidenceReason: new(models.AssistantText("c2")),
			// Without the chat, the evidence stays.
			Evidence: new(models.AssistantText(`[]`)),
		})
		require.NoError(t, err)
		want.Title, want.Summary, want.RootCause, want.Fix, want.Shared = "T2", "", "r2", "f2", true
		want.Timeline, want.Confidence, want.ConfidenceReason = testTimeline, "high", "c2"
		want.UpdatedAt = updated.UpdatedAt
		found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
		require.NoError(t, err)
		assert.Equal(t, &want, found)
	})

	t.Run("Ticket", func(t *testing.T) {
		const (
			address = "https://tickets.example.com/INC0010023?a=b c"
			notURL  = "invalid argument: the address of the ticket must be an http or https URL"
			user    = "invalid argument: the address of the ticket can't have a user name or a password"
			noName  = "invalid argument: the address of a ticket needs the ticket's name"
		)
		i := create(t, aliceNow, &models.AssistantInvestigation{Title: "T"})
		for _, tt := range []struct {
			id, url         *models.AssistantText
			wantID, wantURL models.AssistantText
			wantErr         string
		}{
			{url: new(models.AssistantText(address)), wantErr: noName},
			{url: new(models.AssistantText(" "))},
			{id: new(models.AssistantText(" INC\n 1 ")), wantID: "INC 1"},
			{url: new(models.AssistantText(" " + address + "\n")), wantID: "INC 1", wantURL: address},
			{id: new(models.AssistantText("INC2")), wantID: "INC2", wantURL: address},
			{wantID: "INC2", wantURL: address},
			{url: new(models.AssistantText("javascript:alert(1)")), wantID: "INC2", wantURL: address, wantErr: notURL},
			{url: new(models.AssistantText("https:///INC2")), wantID: "INC2", wantURL: address, wantErr: notURL},
			{url: new(models.AssistantText("https://tickets.example.com/\nINC2")), wantID: "INC2", wantURL: address, wantErr: notURL},
			{url: new(models.AssistantText("https://a:b@tickets.example.com/")), wantID: "INC2", wantURL: address, wantErr: user},
			{id: new(models.AssistantText("")), url: new(models.AssistantText(address)), wantID: "INC2", wantURL: address, wantErr: noName},
			{url: new(models.AssistantText("")), wantID: "INC2"},
			{id: new(models.AssistantText("INC3")), url: new(models.AssistantText("http://localhost:8080/3")), wantID: "INC3", wantURL: "http://localhost:8080/3"},
			{id: new(models.AssistantText(" \n"))},
		} {
			_, err := update(aliceNow, i.ID, &models.UpdateAssistantInvestigationParams{TicketID: tt.id, TicketURL: tt.url})
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, tt.wantErr)
			}
			found, err := models.FindAssistantInvestigation(q, aliceNow, i.ID)
			require.NoError(t, err)
			assert.Equal(t, []string{string(tt.wantID), string(tt.wantURL)}, []string{string(found.TicketID), string(found.TicketURL)})
		}
	})

	t.Run("Similar", func(t *testing.T) {
		similar := func(t *testing.T, user models.AssistantUser, id string) []string {
			t.Helper()

			investigations, err := models.FindSimilarAssistantInvestigations(q, user, id)
			require.NoError(t, err)
			titles := make([]string, 0, len(investigations))
			for _, i := range investigations {
				assert.Empty(t, i.Evidence)
				titles = append(titles, string(i.Title))
			}
			return titles
		}
		const evidence = models.AssistantText(`[{"snapshot":{"queryid":"A1"}},{"snapshot":{"queryid":"B2"}}]`)
		now := models.Now()
		save := func(t *testing.T, age time.Duration, i *models.AssistantInvestigation) *models.AssistantInvestigation {
			t.Helper()

			i.ConversationID = newAssistantChat(t, db, newAssistantViewer(i.UserID))
			create(t, newAssistantViewer(i.UserID), i)
			_, err := db.Exec("UPDATE assistant_investigations SET created_at = $1 WHERE id = $2", now.Add(-age), i.ID)
			require.NoError(t, err)
			return i
		}
		orders := func() *models.AssistantInvestigation {
			return &models.AssistantInvestigation{
				UserID: alice, Title: "Slow orders on mysql-1", RootCause: "The table orders has no index on customer_id, so MySQL scans it.",
				Evidence: evidence, ServiceNames: []string{"mysql-1", "mysql-2"},
			}
		}

		t.Run("Order", func(t *testing.T) {
			this := save(t, 0, orders())
			assert.Empty(t, similar(t, aliceNow, this.ID))
			save(t, time.Hour, &models.AssistantInvestigation{UserID: alice, Title: "Orders scans again", ServiceNames: []string{"mysql-2"}})
			save(t, 3*time.Hour, &models.AssistantInvestigation{UserID: alice, Title: "Scanning of tables", ServiceNames: []string{"mysql-1"}})
			assert.Equal(t, []string{"Orders scans again", "Scanning of tables"}, similar(t, aliceNow, this.ID))
			save(t, 2*time.Hour, &models.AssistantInvestigation{
				UserID: bob, Title: "Orders is slow without an index", ServiceNames: []string{"mysql-1"}, Shared: true,
			})
			assert.Equal(t, []string{"Orders is slow without an index", "Orders scans again", "Scanning of tables"}, similar(t, aliceNow, this.ID))
			save(t, 4*time.Hour, &models.AssistantInvestigation{
				UserID: alice, Title: "CPU", ServiceNames: []string{"mysql-1"}, Evidence: `[{"snapshot":{"queryid":"C3"}},{"snapshot":{"queryid":"B2"}}]`,
			})
			assert.Equal(t, []string{"CPU", "Orders is slow without an index", "Orders scans again"}, similar(t, aliceNow, this.ID))
		})

		t.Run("NotSimilar", func(t *testing.T) {
			this := save(t, 0, orders())
			for _, i := range []*models.AssistantInvestigation{
				{Title: "Slow orders, no index", Evidence: evidence, ServiceNames: []string{"mysql-3"}},
				{Title: "Slow orders, no index", Evidence: evidence},
				{Title: "Slow", ServiceNames: []string{"mysql-1"}},
				// The names of the services and common words are in most texts.
				{Title: "This is on mysql-1, so it has no mysql-2", ServiceNames: []string{"mysql-1", "mysql-2"}},
				{Title: "Slow disk", RootCause: "Binary logs of an orders import filled the volume, after replication stopped.", ServiceNames: []string{"mysql-1"}},
			} {
				i.UserID = alice
				save(t, time.Hour, i)
			}
			assert.Empty(t, similar(t, aliceNow, this.ID))
		})

		t.Run("Access", func(t *testing.T) {
			this := save(t, 0, orders())
			_, err := db.Exec("UPDATE assistant_investigations SET shared = TRUE")
			require.NoError(t, err)
			for title, shared := range map[models.AssistantText]bool{"Slow orders, private of Bob": false, "Slow orders, shared by Bob": true} {
				i := orders()
				i.UserID, i.Title, i.Shared = bob, title, shared
				save(t, time.Hour, i)
			}
			beyond := orders()
			beyond.Title = "Slow orders, as an Editor"
			editor := models.AssistantUser{ID: alice, Filters: models.AssistantNoFilters, Role: models.AssistantRoleEditor}
			beyond.Shared, beyond.ConversationID = true, newAssistantChat(t, db, editor)
			create(t, editor, beyond)

			// Alice still finds what she saved with a higher role, as in her list.
			assert.ElementsMatch(t, []string{"Slow orders, shared by Bob", "Slow orders, as an Editor"}, similar(t, aliceNow, this.ID))
			assert.ElementsMatch(t, []string{"Slow orders, shared by Bob", "Slow orders, private of Bob"}, similar(t, bobNow, this.ID))
			limited := models.AssistantUser{ID: bob + 1, Filters: `["{a=\"1\"}"]`, Role: models.AssistantRoleViewer}
			assert.Empty(t, similar(t, limited, this.ID))
		})
	})

	t.Run("Limit", func(t *testing.T) {
		i := create(t, aliceNow, &models.AssistantInvestigation{Title: "T"})
		_, err := db.Exec(`
			INSERT INTO assistant_investigations
			SELECT 'i' || n, user_id, author, title, status, summary, root_cause, fix, evidence, service_names, shared, author_filters, author_role,
				shareable, drafted, conversation_id, created_at, updated_at, timeline, confidence, confidence_reason, query_ids, alert_rule_uids,
				ticket_id, ticket_url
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
			Title: "T", Summary: "s", Status: "open", Evidence: `[]`, ServiceNames: []string{}, AlertRuleUIDs: []string{}, Shared: shared,
			ConversationID: conversationID,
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

	// Newer answers of the chat go into an investigation that the author's old answers stay in.
	for name, tt := range map[string]struct {
		// What the author could read when the investigation was saved, and when it takes in newer answers.
		saved, updated models.AssistantUser
		// What the author could read each time that the chat went on in between.
		chat []models.AssistantUser
		want bool
	}{
		"SameAccess":        {author, author, []models.AssistantUser{author}, true},
		"NoNewerAnswers":    {author, author, nil, true},
		"WiderAnswers":      {author, author, []models.AssistantUser{as(alice, none, admin)}, false},
		"NarrowerAnswers":   {author, author, []models.AssistantUser{as(alice, mysql, viewer), author}, false},
		"WiderNow":          {author, as(alice, none, editor), nil, false},
		"HigherRoleNow":     {author, as(alice, mysql, admin), nil, false},
		"NarrowerNow":       {author, as(alice, mysql, viewer), nil, false},
		"WiderNowAndChat":   {author, as(alice, none, editor), []models.AssistantUser{as(alice, none, editor)}, false},
		"SavedWithWider":    {as(alice, none, editor), author, nil, false},
		"SavedWithNarrower": {as(alice, mysql, viewer), author, nil, false},
	} {
		for _, shared := range []bool{true, false} {
			t.Run(fmt.Sprintf("NewerAnswers/%s/Shared=%t", name, shared), func(t *testing.T) {
				cleanup(t)
				chat := newAssistantChat(t, db, author)
				shareable := tt.saved == author
				i, err := save(tt.saved, shared && shareable, chat)
				require.NoError(t, err)
				require.Equal(t, shareable, i.Shareable)
				for n, user := range tt.chat {
					require.NoError(t, db.InTransaction(func(tx *reform.TX) error {
						_, err := models.AppendAssistantMessages(tx, user, *chat, 2*n, newAssistantExchange(uuid.NewString(), "q", "a"))
						return err
					}))
				}
				readers := []models.AssistantUser{as(bob, mysql, editor), as(bob, none, grafanaAdmin)}
				for _, reader := range readers {
					assert.Equal(t, i.Shared, reads(t, reader, i.ID))
				}

				params := models.UpdateAssistantInvestigationParams{
					Summary: new(models.AssistantText("new")), Evidence: new(models.AssistantText(`[{}]`)), FromConversation: true,
				}
				updated, err := update(tt.updated, i.ID, params)
				require.NoError(t, err)
				assert.Equal(t, models.AssistantText("new"), updated.Summary)
				assert.Equal(t, models.AssistantText(`[{}]`), updated.Evidence)
				assert.Equal(t, tt.want, updated.Shareable)
				assert.Equal(t, tt.want && shared, updated.Shared)
				assert.Equal(t, tt.updated, as(updated.UserID, updated.AuthorFilters, updated.AuthorRole))
				assert.Equal(t, !tt.want, updated.IsBeyondAccessOf(tt.updated))
				for _, reader := range readers {
					assert.Equal(t, tt.want && shared, reads(t, reader, i.ID))
				}
				assert.False(t, reads(t, as(bob, postgres, grafanaAdmin), i.ID))

				// Neither the access that the author had nor another update shares it again.
				params.Shared = new(true)
				_, err = update(author, i.ID, params)
				if tt.want {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, models.ErrAssistantNotShareable)
				}
				for _, reader := range readers {
					assert.Equal(t, tt.want, reads(t, reader, i.ID))
				}
			})
		}
	}

	t.Run("NewerAnswers/NoChat", func(t *testing.T) {
		cleanup(t)
		private, err := save(author, false, nil)
		require.NoError(t, err)
		shared, err := save(author, true, newAssistantChat(t, db, author))
		require.NoError(t, err)
		_, err = db.DeleteFrom(models.AssistantConversationTable, "")
		require.NoError(t, err)

		for _, i := range []*models.AssistantInvestigation{private, shared} {
			_, err := update(author, i.ID, models.UpdateAssistantInvestigationParams{
				Summary: new(models.AssistantText("new")), Evidence: new(models.AssistantText(`[{}]`)), FromConversation: true,
			})
			require.ErrorIs(t, err, models.ErrAssistantChatGone)
			found, err := models.FindAssistantInvestigation(q, author, i.ID)
			require.NoError(t, err)
			assert.Equal(t, i.Summary, found.Summary)
			assert.Equal(t, i.Evidence, found.Evidence)
			assert.Equal(t, i.Shared, found.Shared)
		}
	})

	t.Run("NewerAnswers/AnotherUser", func(t *testing.T) {
		cleanup(t)
		i, err := save(author, true, newAssistantChat(t, db, author))
		require.NoError(t, err)
		_, err = update(as(bob, none, grafanaAdmin), i.ID, models.UpdateAssistantInvestigationParams{FromConversation: true})
		require.ErrorIs(t, err, models.ErrNotFound)
	})

	for name, other := range otherAccesses {
		for field, params := range map[string]models.UpdateAssistantInvestigationParams{
			"Timeline":         {Timeline: &testTimeline},
			"ConfidenceReason": {ConfidenceReason: new(models.AssistantText("new"))},
		} {
			t.Run("Edit"+field+"/"+name, func(t *testing.T) {
				cleanup(t)
				i, err := save(author, true, newAssistantChat(t, db, author))
				require.NoError(t, err)

				// The confidence alone holds no data, and neither does what stays as it is.
				updated, err := update(other, i.ID, models.UpdateAssistantInvestigationParams{
					Confidence: new(models.AssistantConfidence("low")), Timeline: &i.Timeline, ConfidenceReason: &i.ConfidenceReason,
				})
				require.NoError(t, err)
				assert.True(t, updated.Shared)

				updated, err = update(other, i.ID, params)
				require.NoError(t, err)
				assert.False(t, updated.Shared)
				assert.False(t, updated.Shareable)
			})
		}
		t.Run("Edit/"+name, func(t *testing.T) {
			cleanup(t)
			i, err := save(author, true, newAssistantChat(t, db, author))
			require.NoError(t, err)
			reader := as(bob, mysql, editor)

			// Without a new text, sharing is as when the investigation was saved.
			resolved := models.AssistantInvestigationStatusResolved
			for _, params := range []models.UpdateAssistantInvestigationParams{
				{Status: &resolved, Title: &i.Title, Summary: &i.Summary},
				{TicketID: new(models.AssistantText("INC1")), TicketURL: new(models.AssistantText("https://tickets.example.com/1"))},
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

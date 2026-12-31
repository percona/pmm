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

package assistant

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

// newUser creates a user with a Grafana role and Access Roles, and returns a client that uses their credentials.
func newUser(t *testing.T, name, grafanaRole string, roleIDs ...int64) assistantService.ClientService {
	t.Helper()

	login, password := pmmapitests.TestString(t, name), pmmapitests.TestString(t, "password")
	userID := pmmapitests.CreateUser(t, login, password, grafanaRole)
	if len(roleIDs) > 0 {
		pmmapitests.AssignRoles(t, userID, roleIDs...)
	}
	userURL := *pmmapitests.BaseURL
	userURL.User = url.UserPassword(login, password)
	return newClient(&userURL)
}

// TestInvestigationSharing checks who can read an investigation. Its author is an administrator, a role that gives no access to the
// investigations of others.
func TestInvestigationSharing(t *testing.T) {
	const (
		evidence     = `[{"kind":"block","snapshot":{"snake_case":true,"camelCase":null}}]`
		notFound     = "Investigation not found."
		notShareable = "This chat holds data that you read with other permissions, so it can't be shared."
		noSavedChat  = "Only an investigation from a saved chat can be shared."
	)
	// PMM refuses to change Access Roles while access control is off.
	pmmapitests.SetAccessControl(t, true)
	mysqlRole := pmmapitests.CreateRole(t, pmmapitests.TestString(t, "assistant-mysql"), `{service_type="mysql"}`)
	postgresRole := pmmapitests.CreateRole(t, pmmapitests.TestString(t, "assistant-postgresql"), `{service_type="postgresql"}`)
	const editor, sameEditor, viewer, postgresAdmin, admin = "editor", "same editor", "viewer", "PostgreSQL admin", "admin"
	users := map[string]assistantService.ClientService{
		editor:        newUser(t, "assistant-editor", "Editor", mysqlRole),
		sameEditor:    newUser(t, "assistant-same", "Editor", mysqlRole),
		viewer:        newUser(t, "assistant-viewer", "Viewer", mysqlRole),
		postgresAdmin: newUser(t, "assistant-other", "Admin", postgresRole),
		admin:         newUser(t, "assistant-admin", "Admin"),
	}

	remove := func(user, id string) error {
		_, err := users[user].DeleteInvestigation(&assistantService.DeleteInvestigationParams{InvestigationID: id, Context: pmmapitests.Context})
		return err
	}
	// saveChat saves a chat of the user without messages, or again with what the user can read now.
	saveChat := func(t *testing.T, user, id string) {
		t.Helper()

		_, err := users[user].CreateConversation(&assistantService.CreateConversationParams{
			Body: assistantService.CreateConversationBody{ConversationID: id, Title: "Chat"}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		for user, client := range users {
			_, err := client.DeleteAllConversations(&assistantService.DeleteAllConversationsParams{Context: pmmapitests.Context})
			assert.NoError(t, err, user)
		}
	})
	create := func(t *testing.T, author string, shared bool) string {
		t.Helper()

		conversationID := uuid.NewString()
		saveChat(t, author, conversationID)
		res, err := users[author].CreateInvestigation(&assistantService.CreateInvestigationParams{
			Body: assistantService.CreateInvestigationBody{
				Title: "Slow api-test orders", Status: "open", Summary: "s", RootCause: "r", Fix: "f",
				ServiceNames: []string{"mysql-api-test"}, Evidence: evidence, Shared: shared, ConversationID: conversationID,
			},
			Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		id := res.Payload.Investigation.InvestigationID
		assert.True(t, res.Payload.Investigation.Shareable)
		t.Cleanup(func() {
			err := remove(author, id)
			if err != nil {
				pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, notFound)
			}
		})
		return id
	}
	share := func(user, id string, shared bool) error {
		_, err := users[user].UpdateInvestigation(&assistantService.UpdateInvestigationParams{
			InvestigationID: id, Body: assistantService.UpdateInvestigationBody{Shared: &shared}, Context: pmmapitests.Context,
		})
		return err
	}
	assertReaders := func(t *testing.T, id string, readers ...string) {
		t.Helper()

		for user, client := range users {
			got, err := client.GetInvestigation(&assistantService.GetInvestigationParams{InvestigationID: id, Context: pmmapitests.Context})
			list, listErr := client.ListInvestigations(&assistantService.ListInvestigationsParams{
				Body: assistantService.ListInvestigationsBody{Search: "SLOW API-TEST", ServiceName: "mysql-api-test"}, Context: pmmapitests.Context,
			})
			require.NoError(t, listErr, user)
			assert.Len(t, list.Payload.Investigations, int(list.Payload.TotalItems), user)
			if slices.Contains(readers, user) {
				require.NoError(t, err, user)
				assert.JSONEq(t, evidence, got.Payload.Evidence, user)
				require.Len(t, list.Payload.Investigations, 1, user)
				assert.Equal(t, id, list.Payload.Investigations[0].InvestigationID, user)
			} else {
				pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, notFound)
				assert.Empty(t, list.Payload.Investigations, user)
			}
		}
	}

	// assertNotShareable checks that an investigation of the Editor from the conversation can only be private.
	assertNotShareable := func(t *testing.T, conversationID, message string) {
		t.Helper()

		body := assistantService.CreateInvestigationBody{Title: "Private", Status: "open", Evidence: evidence, ConversationID: conversationID, Shared: true}
		_, err := users[editor].CreateInvestigation(&assistantService.CreateInvestigationParams{Body: body, Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.FailedPrecondition, message)

		body.Shared = false
		res, err := users[editor].CreateInvestigation(&assistantService.CreateInvestigationParams{Body: body, Context: pmmapitests.Context})
		require.NoError(t, err)
		id := res.Payload.Investigation.InvestigationID
		t.Cleanup(func() { assert.NoError(t, remove(editor, id)) })
		assert.False(t, res.Payload.Investigation.Shareable)
		pmmapitests.AssertAPIErrorf(t, share(editor, id, true), http.StatusBadRequest, codes.FailedPrecondition, message)
	}

	t.Run("access control off", func(t *testing.T) {
		pmmapitests.SetAccessControl(t, false)
		id := create(t, editor, false)
		assertReaders(t, id, editor)
		pmmapitests.AssertAPIErrorf(t, remove(admin, id), http.StatusNotFound, codes.NotFound, notFound)
		require.NoError(t, share(editor, id, true))
		// The Viewer could not have read all that the Editor can.
		assertReaders(t, id, editor, sameEditor, postgresAdmin, admin)
		pmmapitests.AssertAPIErrorf(t, share(sameEditor, id, false), http.StatusNotFound, codes.NotFound, notFound)
		pmmapitests.AssertAPIErrorf(t, remove(sameEditor, id), http.StatusNotFound, codes.NotFound, notFound)
		require.NoError(t, share(editor, id, false))
		assertReaders(t, id, editor)

		// It was saved while its author could read everything, so a filter now takes it from the readers with one.
		require.NoError(t, share(editor, id, true))
		pmmapitests.SetAccessControl(t, true)
		assertReaders(t, id, editor, admin)
	})

	t.Run("access control on", func(t *testing.T) {
		id := create(t, editor, true)
		assertReaders(t, id, editor, sameEditor, admin)
		require.NoError(t, share(editor, id, false))
		assertReaders(t, id, editor)
		require.NoError(t, remove(editor, id))

		assertReaders(t, create(t, viewer, true), viewer, editor, sameEditor, admin)
	})

	t.Run("access control on, author with full access", func(t *testing.T) {
		assertReaders(t, create(t, admin, true), admin)
	})

	t.Run("an administrator deletes a shared one", func(t *testing.T) {
		id := create(t, editor, true)
		for user, want := range map[string]bool{editor: true, sameEditor: false, admin: true} {
			got, err := users[user].GetInvestigation(&assistantService.GetInvestigationParams{InvestigationID: id, Context: pmmapitests.Context})
			require.NoError(t, err)
			assert.Equal(t, want, got.Payload.Investigation.CanDelete, user)
		}
		pmmapitests.AssertAPIErrorf(t, remove(postgresAdmin, id), http.StatusNotFound, codes.NotFound, notFound)
		require.NoError(t, remove(admin, id))
		assertReaders(t, id)
	})

	t.Run("new texts after the permissions changed", func(t *testing.T) {
		id := create(t, editor, true)
		pmmapitests.SetAccessControl(t, false)
		res, err := users[editor].UpdateInvestigation(&assistantService.UpdateInvestigationParams{
			InvestigationID: id, Body: assistantService.UpdateInvestigationBody{Summary: new("s2")}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		assert.Equal(t, "s2", res.Payload.Investigation.Summary)
		assert.False(t, res.Payload.Investigation.Shared)
		assert.False(t, res.Payload.Investigation.Shareable)
		pmmapitests.AssertAPIErrorf(t, share(editor, id, true), http.StatusBadRequest, codes.FailedPrecondition, notShareable)
		assertReaders(t, id, editor)
	})

	t.Run("a chat with data from other permissions", func(t *testing.T) {
		pmmapitests.SetAccessControl(t, true)
		conversationID := uuid.NewString()
		saveChat(t, editor, conversationID)
		pmmapitests.SetAccessControl(t, false)
		saveChat(t, editor, conversationID)

		assertNotShareable(t, conversationID, notShareable)
	})

	t.Run("no chat of the author", func(t *testing.T) {
		others := uuid.NewString()
		saveChat(t, sameEditor, others)
		for _, conversationID := range []string{"", uuid.NewString(), others} {
			assertNotShareable(t, conversationID, noSavedChat)
		}
	})
}

// TestInvestigationDetails checks the timeline, the confidence, newer answers of the chat and similar investigations of one author.
func TestInvestigationDetails(t *testing.T) {
	author, other := newUser(t, "assistant-author", "Editor"), newUser(t, "assistant-reader", "Editor")
	service := pmmapitests.TestString(t, "mysql")
	t.Cleanup(func() {
		_, err := author.DeleteAllConversations(&assistantService.DeleteAllConversationsParams{Context: pmmapitests.Context})
		assert.NoError(t, err)
	})
	create := func(t *testing.T, body assistantService.CreateInvestigationBody) *assistantService.CreateInvestigationOKBodyInvestigation {
		t.Helper()

		conversationID := uuid.NewString()
		_, err := author.CreateConversation(&assistantService.CreateConversationParams{
			Body: assistantService.CreateConversationBody{ConversationID: conversationID, Title: "Chat"}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		body.Status, body.ServiceNames, body.ConversationID = "open", []string{service}, conversationID
		res, err := author.CreateInvestigation(&assistantService.CreateInvestigationParams{Body: body, Context: pmmapitests.Context})
		require.NoError(t, err)
		investigation := res.Payload.Investigation
		t.Cleanup(func() {
			_, err := author.DeleteInvestigation(&assistantService.DeleteInvestigationParams{
				InvestigationID: investigation.InvestigationID, Context: pmmapitests.Context,
			})
			assert.NoError(t, err)
		})
		return investigation
	}
	update := func(id string, body assistantService.UpdateInvestigationBody) (*assistantService.UpdateInvestigationOKBodyInvestigation, error) {
		res, err := author.UpdateInvestigation(&assistantService.UpdateInvestigationParams{InvestigationID: id, Body: body, Context: pmmapitests.Context})
		if err != nil {
			return nil, err
		}
		return res.Payload.Investigation, nil
	}

	first := time.Date(2026, time.December, 29, 14, 6, 0, 0, time.UTC)
	const evidence = `[{"kind":"block","snapshot":{"queryid":"A1"}}]`
	this := create(t, assistantService.CreateInvestigationBody{
		Title: "Slow orders", RootCause: "The table orders has no index", Evidence: evidence, Shared: true,
		Confidence: "medium", ConfidenceReason: "No plan of the query",
		Timeline: []*assistantService.CreateInvestigationParamsBodyTimelineItems0{
			{Time: strfmt.DateTime(first.Add(time.Minute)), Text: "second"}, {Time: strfmt.DateTime(first), Text: "first"},
		},
	})

	t.Run("timeline and confidence", func(t *testing.T) {
		got, err := other.GetInvestigation(&assistantService.GetInvestigationParams{InvestigationID: this.InvestigationID, Context: pmmapitests.Context})
		require.NoError(t, err)
		investigation := got.Payload.Investigation
		assert.Equal(t, "medium", investigation.Confidence)
		assert.Equal(t, "No plan of the query", investigation.ConfidenceReason)
		require.Len(t, investigation.Timeline, 2)
		assert.Equal(t, "first", investigation.Timeline[0].Text)
		assert.True(t, first.Equal(time.Time(investigation.Timeline[0].Time)))
		assert.Equal(t, "second", investigation.Timeline[1].Text)
		assert.True(t, first.Add(time.Minute).Equal(time.Time(investigation.Timeline[1].Time)))
	})

	t.Run("of a chat", func(t *testing.T) {
		for name, tt := range map[string]struct {
			client assistantService.ClientService
			want   int
		}{"author": {author, 1}, "reader": {other, 0}} {
			res, err := tt.client.ListInvestigations(&assistantService.ListInvestigationsParams{
				Body: assistantService.ListInvestigationsBody{ConversationID: this.ConversationID}, Context: pmmapitests.Context,
			})
			require.NoError(t, err)
			assert.Len(t, res.Payload.Investigations, tt.want, name)
		}
	})

	t.Run("ticket", func(t *testing.T) {
		const address = "https://tickets.example.com/INC0010023"
		_, err := update(this.InvestigationID, assistantService.UpdateInvestigationBody{TicketURL: new(address)})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument,
			"Invalid argument: the address of a ticket needs the ticket's name.")

		_, err = update(this.InvestigationID, assistantService.UpdateInvestigationBody{TicketID: new("INC0010023"), TicketURL: new(address)})
		require.NoError(t, err)
		got, err := other.GetInvestigation(&assistantService.GetInvestigationParams{InvestigationID: this.InvestigationID, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, "INC0010023", got.Payload.Investigation.TicketID)
		assert.Equal(t, address, got.Payload.Investigation.TicketURL)

		removed, err := update(this.InvestigationID, assistantService.UpdateInvestigationBody{TicketID: new("")})
		require.NoError(t, err)
		assert.Empty(t, removed.TicketID)
		assert.Empty(t, removed.TicketURL)
	})

	t.Run("alert rules", func(t *testing.T) {
		rule := uuid.NewString()
		about := create(t, assistantService.CreateInvestigationBody{Title: "Alert", Evidence: "[]", Shared: true, AlertRuleUids: []string{"z", rule, "z"}})
		assert.Equal(t, []string{rule, "z"}, about.AlertRuleUids)
		res, err := other.ListInvestigations(&assistantService.ListInvestigationsParams{
			Body: assistantService.ListInvestigationsBody{AlertRuleUids: []string{rule, uuid.NewString()}}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		require.Len(t, res.Payload.Investigations, 1)
		assert.Equal(t, about.InvestigationID, res.Payload.Investigations[0].InvestigationID)
	})

	t.Run("similar", func(t *testing.T) {
		words := create(t, assistantService.CreateInvestigationBody{Title: "Orders without an index", Evidence: "[]"})
		query := create(t, assistantService.CreateInvestigationBody{Title: "CPU", Evidence: evidence})
		create(t, assistantService.CreateInvestigationBody{Title: "Replication stopped", Evidence: "[]"})

		params := &assistantService.ListSimilarInvestigationsParams{InvestigationID: this.InvestigationID, Context: pmmapitests.Context}
		res, err := author.ListSimilarInvestigations(params)
		require.NoError(t, err)
		ids := make([]string, 0, len(res.Payload.Investigations))
		for _, i := range res.Payload.Investigations {
			ids = append(ids, i.InvestigationID)
		}
		assert.Equal(t, []string{query.InvestigationID, words.InvestigationID}, ids)

		res, err = other.ListSimilarInvestigations(params)
		require.NoError(t, err)
		assert.Empty(t, res.Payload.Investigations)
		params.InvestigationID = query.InvestigationID
		_, err = other.ListSimilarInvestigations(params)
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Investigation not found.")
	})

	t.Run("newer answers", func(t *testing.T) {
		const newer = `[{"kind":"step"}]`
		_, err := update(this.InvestigationID, assistantService.UpdateInvestigationBody{Evidence: new(newer)})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "New evidence has to come from the chat of the investigation.")

		updated, err := update(this.InvestigationID, assistantService.UpdateInvestigationBody{
			Evidence: new(newer), FromConversation: true, Confidence: new(""), Timeline: &assistantService.UpdateInvestigationParamsBodyTimeline{},
		})
		require.NoError(t, err)
		assert.True(t, updated.Shared)
		assert.Empty(t, updated.Confidence)
		assert.Equal(t, "No plan of the query", updated.ConfidenceReason)
		assert.Empty(t, updated.Timeline)
		got, err := other.GetInvestigation(&assistantService.GetInvestigationParams{InvestigationID: this.InvestigationID, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.JSONEq(t, newer, got.Payload.Evidence)
	})

	t.Run("newer answers of a deleted chat", func(t *testing.T) {
		_, err := author.DeleteConversation(&assistantService.DeleteConversationParams{ConversationID: this.ConversationID, Context: pmmapitests.Context})
		require.NoError(t, err)
		_, err = update(this.InvestigationID, assistantService.UpdateInvestigationBody{FromConversation: true, Summary: new("s")})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.FailedPrecondition,
			"This investigation has no saved chat to take newer answers from.")
	})
}

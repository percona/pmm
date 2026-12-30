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
	"testing"

	"github.com/google/uuid"
	"github.com/grafana/grafana-openapi-client-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantClient "github.com/percona/pmm/api/assistant/v1beta1/json/client"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

func newClient(baseURL *url.URL) assistantService.ClientService {
	return assistantClient.New(pmmapitests.Transport(baseURL, pmmapitests.ServerInsecureTLS), nil).AssistantService
}

// newViewer creates a user with the Viewer role and returns the URL of PMM Server with their credentials.
func newViewer(t *testing.T, name string) *url.URL {
	t.Helper()

	gClient := pmmapitests.GetGrafanaClient(t)
	login, password := pmmapitests.TestString(t, name), pmmapitests.TestString(t, "password")
	user, err := gClient.AdminUsers.AdminCreateUser(&models.AdminCreateUserForm{
		Name: login, Login: login, Password: models.Password(password),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := gClient.AdminUsers.AdminDeleteUser(user.Payload.ID)
		assert.NoError(t, err)
	})
	viewerURL := *pmmapitests.BaseURL
	viewerURL.User = url.UserPassword(login, password)
	return &viewerURL
}

func listTitles(t *testing.T, client assistantService.ClientService, search string) []string {
	t.Helper()

	res, err := client.ListConversations(&assistantService.ListConversationsParams{
		Body: assistantService.ListConversationsBody{Search: search}, Context: pmmapitests.Context,
	})
	require.NoError(t, err)
	titles := make([]string, 0, len(res.Payload.Conversations))
	for _, c := range res.Payload.Conversations {
		titles = append(titles, c.Title)
	}
	return titles
}

func TestConversations(t *testing.T) {
	admin := newClient(pmmapitests.BaseURL)
	owner, other := newClient(newViewer(t, "assistant-owner")), newClient(newViewer(t, "assistant-other"))

	const (
		question = `[{"type":"text","text":"Why is \"orders\" slow?"}]`
		answer   = `[{"type":"tool","toolInvocation":{"toolCallId":"1","snake_case":true,"camelCase":null}},{"type":"text","text":"An index"}]`
		history  = `[{"role":"user","content":"Why?"},{"role":"assistant","content":"An index"}]`
	)
	id, exchangeID, nextExchangeID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	create := func(client assistantService.ClientService, conversationID, exchangeID string) error {
		_, err := client.CreateConversation(&assistantService.CreateConversationParams{
			Body: assistantService.CreateConversationBody{
				ConversationID: conversationID,
				Title:          "Slow queries",
				Messages: []*assistantService.CreateConversationParamsBodyMessagesItems0{
					{ExchangeID: exchangeID, Role: "user", Parts: question, APIMessages: "[]"},
					{ExchangeID: exchangeID, Role: "assistant", Parts: answer, APIMessages: history},
				},
			},
			Context: pmmapitests.Context,
		})
		return err
	}
	require.NoError(t, create(owner, id, exchangeID))
	t.Cleanup(func() {
		_, err := owner.DeleteAllConversations(&assistantService.DeleteAllConversationsParams{Context: pmmapitests.Context})
		assert.NoError(t, err)
	})
	get := func(t *testing.T) *assistantService.GetConversationOKBody {
		t.Helper()

		res, err := owner.GetConversation(&assistantService.GetConversationParams{ConversationID: id, Context: pmmapitests.Context})
		require.NoError(t, err)
		return res.Payload
	}
	appendQuestion := func(client assistantService.ClientService, position int32, exchangeID, parts string) error {
		_, err := client.AppendMessages(&assistantService.AppendMessagesParams{
			ConversationID: id,
			Body: assistantService.AppendMessagesBody{
				Position: position,
				Messages: []*assistantService.AppendMessagesParamsBodyMessagesItems0{{ExchangeID: exchangeID, Role: "user", Parts: parts, APIMessages: "[]"}},
			},
			Context: pmmapitests.Context,
		})
		return err
	}

	t.Run("the owner gets the messages as they were saved", func(t *testing.T) {
		conversation := get(t)
		assert.Equal(t, "Slow queries", conversation.Conversation.Title)
		require.Len(t, conversation.Messages, 2)
		assert.Equal(t, exchangeID, conversation.Messages[0].ExchangeID)
		assert.Equal(t, exchangeID, conversation.Messages[1].ExchangeID)
		assert.Equal(t, "user", conversation.Messages[0].Role)
		assert.JSONEq(t, question, conversation.Messages[0].Parts)
		assert.JSONEq(t, answer, conversation.Messages[1].Parts)
		assert.JSONEq(t, history, conversation.Messages[1].APIMessages)
	})

	t.Run("nobody else finds the conversation", func(t *testing.T) {
		for name, client := range map[string]assistantService.ClientService{"viewer": other, "admin": admin} {
			_, err := client.GetConversation(&assistantService.GetConversationParams{ConversationID: id, Context: pmmapitests.Context})
			pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Conversation not found.")
			pmmapitests.AssertAPIErrorf(t, appendQuestion(client, 2, nextExchangeID, question), http.StatusNotFound, codes.NotFound, "Conversation not found.")
			_, err = client.RenameConversation(&assistantService.RenameConversationParams{
				ConversationID: id, Body: assistantService.RenameConversationBody{Title: "Mine"}, Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Conversation not found.")
			_, err = client.DeleteConversation(&assistantService.DeleteConversationParams{ConversationID: id, Context: pmmapitests.Context})
			pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Conversation not found.")
			assert.NotContains(t, listTitles(t, client, "orders"), "Slow queries", name)
		}
	})

	t.Run("search finds titles and questions", func(t *testing.T) {
		assert.Equal(t, []string{"Slow queries"}, listTitles(t, owner, "SLOW Q"))
		assert.Equal(t, []string{"Slow queries"}, listTitles(t, owner, `"Orders"`))
		assert.Empty(t, listTitles(t, owner, "an index"))
	})

	t.Run("a repeated request saves nothing twice", func(t *testing.T) {
		const next = `[{"type":"text","text":"And now?"}]`
		require.NoError(t, appendQuestion(owner, 2, nextExchangeID, next))
		require.NoError(t, appendQuestion(owner, 2, nextExchangeID, next))
		require.NoError(t, create(owner, id, exchangeID))
		assert.Equal(t, []string{"Slow queries"}, listTitles(t, owner, ""))
		assert.Len(t, get(t).Messages, 3)
	})

	t.Run("refused messages", func(t *testing.T) {
		const changed = "This conversation went on somewhere else."
		pmmapitests.AssertAPIErrorf(t, appendQuestion(owner, 2, uuid.NewString(), `[{"type":"text","text":"And now?"}]`),
			http.StatusConflict, codes.Aborted, changed)
		pmmapitests.AssertAPIErrorf(t, create(owner, id, uuid.NewString()), http.StatusConflict, codes.Aborted, changed)
		pmmapitests.AssertAPIErrorf(t, appendQuestion(owner, 4, uuid.NewString(), question), http.StatusBadRequest, codes.InvalidArgument,
			"The messages before this position are not saved.")
		pmmapitests.AssertAPIErrorf(t, create(other, id, uuid.NewString()), http.StatusBadRequest, codes.InvalidArgument,
			"The conversation can't have this ID. Use a new one.")
		pmmapitests.AssertAPIErrorf(t, create(owner, "", uuid.NewString()), http.StatusBadRequest, codes.InvalidArgument,
			"invalid CreateConversationRequest.ConversationId: value must be a valid UUID | caused by: invalid uuid format")
		assert.Len(t, get(t).Messages, 3)
	})

	t.Run("rename and delete", func(t *testing.T) {
		_, err := owner.RenameConversation(&assistantService.RenameConversationParams{
			ConversationID: id, Body: assistantService.RenameConversationBody{Title: "Orders"}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"Orders"}, listTitles(t, owner, ""))

		_, err = owner.DeleteConversation(&assistantService.DeleteConversationParams{ConversationID: id, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Empty(t, listTitles(t, owner, ""))
	})
}

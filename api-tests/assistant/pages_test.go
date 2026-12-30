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
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

const (
	pageContent = `{"range":"6h","blocks":[{"id":"a","type":"text","text":"5 <b>QPS</b>"},{"id":"b","type":"stat","expr":"up","camelCase":null}]}`
	// The same for a user who may not read its texts.
	pageContentWithoutTexts = `{"range":"6h","blocks":[{"id":"b","type":"stat","expr":"up","camelCase":null}]}`
	pageNotFound            = "Page not found."
	linkNotFound            = "Link not found."
)

// createPage saves a page and deletes it when the test ends, with its pin and its links.
func createPage(t *testing.T, client assistantService.ClientService, title, conversationID string) *assistantService.CreatePageOKBodyPage {
	t.Helper()

	res, err := client.CreatePage(&assistantService.CreatePageParams{
		Body: assistantService.CreatePageBody{Title: title, Content: pageContent, ConversationID: conversationID}, Context: pmmapitests.Context,
	})
	require.NoError(t, err)
	page := res.Payload.Page
	t.Cleanup(func() {
		_, err := client.DeletePage(&assistantService.DeletePageParams{PageID: page.PageID, Context: pmmapitests.Context})
		if err != nil {
			pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		}
	})
	return page
}

func createLink(t *testing.T, client assistantService.ClientService, pageID string, revision int32) *assistantService.CreateShareOKBodyShare {
	t.Helper()

	res, err := client.CreateShare(&assistantService.CreateShareParams{
		PageID: pageID, Body: assistantService.CreateShareBody{Revision: revision}, Context: pmmapitests.Context,
	})
	require.NoError(t, err)
	return res.Payload.Share
}

func TestPages(t *testing.T) {
	admin := newClient(pmmapitests.BaseURL)
	owner := newClient(newViewer(t, "assistant-pages"))
	update := func(client assistantService.ClientService, id string, body assistantService.UpdatePageBody) (*assistantService.UpdatePageOKBodyPage, error) {
		res, err := client.UpdatePage(&assistantService.UpdatePageParams{PageID: id, Body: body, Context: pmmapitests.Context})
		if err != nil {
			return nil, err
		}
		return res.Payload.Page, nil
	}
	list := func(t *testing.T, client assistantService.ClientService) []*assistantService.ListPagesOKBodyPagesItems0 {
		t.Helper()

		res, err := client.ListPages(&assistantService.ListPagesParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		return res.Payload.Pages
	}

	first, second := createPage(t, owner, "First", ""), createPage(t, owner, "Second", uuid.NewString())
	assert.Equal(t, int32(1), first.Revision)
	pages := list(t, owner)
	require.Len(t, pages, 2)
	assert.Equal(t, second.PageID, pages[0].PageID)
	assert.Empty(t, pages[0].Content)

	t.Run("a change needs the current revision", func(t *testing.T) {
		updated, err := update(owner, first.PageID, assistantService.UpdatePageBody{Revision: 1, Title: new("Changed")})
		require.NoError(t, err)
		assert.Equal(t, int32(2), updated.Revision)
		assert.JSONEq(t, pageContent, updated.Content)
		assert.Equal(t, first.PageID, list(t, owner)[0].PageID)

		_, err = update(owner, first.PageID, assistantService.UpdatePageBody{Revision: 1, Content: new(`{"blocks":[]}`)})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusConflict, codes.Aborted, "This page changed in the meantime. Open it again to see the changes.")
		res, err := owner.GetPage(&assistantService.GetPageParams{PageID: first.PageID, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, "Changed", res.Payload.Page.Title)
		assert.JSONEq(t, pageContent, res.Payload.Page.Content)
	})

	t.Run("the content is checked", func(t *testing.T) {
		const block = `{"id":"a","type":"stat"}`
		for content, want := range map[string]struct {
			code    codes.Code
			message string
		}{
			`["not a page"]`:          {codes.InvalidArgument, "The content must be a JSON object with an array of blocks."},
			`{"blocks":[{"id":"a"}]}`: {codes.InvalidArgument, "Each block of a page must be a JSON object with an ID and a type."},
			`{"blocks":[` + strings.Repeat(block+",", 12) + block + `]}`: {codes.FailedPrecondition, "A page can have 12 blocks. Remove one first."},
			`{"blocks":[],"p":"` + strings.Repeat("x", 65536) + `"}`: {
				codes.FailedPrecondition, "A page can have 65536 bytes. Shorten a text or remove a block first.",
			},
		} {
			_, err := owner.CreatePage(&assistantService.CreatePageParams{
				Body: assistantService.CreatePageBody{Title: "Bad", Content: content}, Context: pmmapitests.Context,
			})
			pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, want.code, "%s", want.message)
		}
	})

	t.Run("a page has one pin with its title", func(t *testing.T) {
		pin := func(client assistantService.ClientService) (*assistantService.CreatePinOKBodyPin, error) {
			res, err := client.CreatePin(&assistantService.CreatePinParams{
				Body: assistantService.CreatePinBody{PageID: second.PageID}, Context: pmmapitests.Context,
			})
			if err != nil {
				return nil, err
			}
			return res.Payload.Pin, nil
		}
		created, err := pin(owner)
		require.NoError(t, err)
		assert.Equal(t, "Second", created.Title)
		assert.JSONEq(t, pageContent, created.Page.Content)
		again, err := pin(owner)
		require.NoError(t, err)
		assert.Equal(t, created, again)
		_, err = pin(admin)
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)

		_, err = owner.RenamePin(&assistantService.RenamePinParams{
			PinID: created.PinID, Body: assistantService.RenamePinBody{Title: "Mine"}, Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "Rename the page instead.")
		updated, err := update(owner, second.PageID, assistantService.UpdatePageBody{Revision: 1, Title: new("Renamed")})
		require.NoError(t, err)
		assert.Equal(t, created.PinID, updated.PinID)
		pins, err := owner.ListPins(&assistantService.ListPinsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		require.Len(t, pins.Payload.Pins, 1)
		assert.Equal(t, "Renamed", pins.Payload.Pins[0].Title)
	})

	t.Run("administrators have no access to the pages of others", func(t *testing.T) {
		_, err := admin.GetPage(&assistantService.GetPageParams{PageID: second.PageID, Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		_, err = update(admin, second.PageID, assistantService.UpdatePageBody{Revision: 2, Title: new("Mine")})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		_, err = admin.CreateShare(&assistantService.CreateShareParams{
			PageID: second.PageID, Body: assistantService.CreateShareBody{Revision: 2}, Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		_, err = admin.ListShares(&assistantService.ListSharesParams{PageID: second.PageID, Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		_, err = admin.DeletePage(&assistantService.DeletePageParams{PageID: second.PageID, Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, pageNotFound)
		for _, page := range list(t, admin) {
			assert.NotContains(t, []string{first.PageID, second.PageID}, page.PageID)
		}
	})

	t.Run("a page is deleted with its pin and its links", func(t *testing.T) {
		link := createLink(t, owner, second.PageID, 2)
		_, err := owner.DeletePage(&assistantService.DeletePageParams{PageID: second.PageID, Context: pmmapitests.Context})
		require.NoError(t, err)

		_, err = owner.GetShare(&assistantService.GetShareParams{ShareID: link.ShareID, Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, linkNotFound)
		pins, err := owner.ListPins(&assistantService.ListPinsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Empty(t, pins.Payload.Pins)
	})
}

// TestPageLinks checks who can read the texts of a page through a link. Everybody can open it.
func TestPageLinks(t *testing.T) {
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
	assertReaders := func(t *testing.T, link *assistantService.CreateShareOKBodyShare, readers ...string) {
		t.Helper()

		for user, client := range users {
			res, err := client.GetShare(&assistantService.GetShareParams{ShareID: link.ShareID, Context: pmmapitests.Context})
			require.NoError(t, err, user)
			share := res.Payload.Share
			want := pageContentWithoutTexts
			if slices.Contains(readers, user) {
				want = pageContent
			}
			assert.JSONEq(t, want, share.Content, user)
			assert.Equal(t, !slices.Contains(readers, user), share.TextsHidden, user)
			assert.Equal(t, "Slow orders", share.Title, user)
			assert.Equal(t, link.Author, share.Author, user)
			assert.Equal(t, link.CreatedAt, share.CreatedAt, user)
			assert.Equal(t, user == editor, share.IsAuthor, user)
			assert.Equal(t, slices.Contains([]string{editor, postgresAdmin, admin}, user), share.CanDelete, user)
		}
	}
	remove := func(user, id string) error {
		_, err := users[user].DeleteShare(&assistantService.DeleteShareParams{ShareID: id, Context: pmmapitests.Context})
		return err
	}

	t.Run("access control on", func(t *testing.T) {
		assertReaders(t, createLink(t, users[editor], createPage(t, users[editor], "Slow orders", "").PageID, 1), editor, sameEditor, admin)
	})

	t.Run("access control off", func(t *testing.T) {
		pmmapitests.SetAccessControl(t, false)
		link := createLink(t, users[editor], createPage(t, users[editor], "Slow orders", "").PageID, 1)
		// The Viewer could not have read all that the Editor can.
		assertReaders(t, link, editor, sameEditor, postgresAdmin, admin)

		// The texts are from when the author could read everything.
		pmmapitests.SetAccessControl(t, true)
		assertReaders(t, link, editor, admin)
	})

	t.Run("a change with other permissions", func(t *testing.T) {
		pmmapitests.SetAccessControl(t, true)
		page := createPage(t, users[editor], "Slow orders", "")
		assert.True(t, page.TextsShareable)
		before := createLink(t, users[editor], page.PageID, 1)
		pmmapitests.SetAccessControl(t, false)
		_, err := users[editor].UpdatePage(&assistantService.UpdatePageParams{
			PageID: page.PageID, Body: assistantService.UpdatePageBody{Revision: 1, Title: new("Later")}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		updated, err := users[editor].UpdatePage(&assistantService.UpdatePageParams{
			PageID: page.PageID, Body: assistantService.UpdatePageBody{Revision: 2, Title: new("Slow orders")}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		assert.False(t, updated.Payload.Page.TextsShareable)
		list, err := users[editor].ListPages(&assistantService.ListPagesParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		require.NotEmpty(t, list.Payload.Pages)
		assert.Equal(t, page.PageID, list.Payload.Pages[0].PageID)
		assert.False(t, list.Payload.Pages[0].TextsShareable)
		after := createLink(t, users[editor], page.PageID, 3)

		pmmapitests.SetAccessControl(t, true)
		assertReaders(t, before, editor, sameEditor, admin)
		assertReaders(t, after, editor)
	})

	t.Run("a chat with data from other permissions", func(t *testing.T) {
		conversationID := uuid.NewString()
		_, err := users[editor].CreateConversation(&assistantService.CreateConversationParams{
			Body: assistantService.CreateConversationBody{ConversationID: conversationID, Title: "Chat"}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := users[editor].DeleteConversation(&assistantService.DeleteConversationParams{
				ConversationID: conversationID, Context: pmmapitests.Context,
			})
			assert.NoError(t, err)
		})
		same := createPage(t, users[editor], "Slow orders", conversationID)
		assert.True(t, same.TextsShareable)
		assertReaders(t, createLink(t, users[editor], same.PageID, 1), editor, sameEditor, admin)

		pmmapitests.SetAccessControl(t, false)
		other := createPage(t, users[editor], "Slow orders", conversationID)
		assert.False(t, other.TextsShareable)
		assertReaders(t, createLink(t, users[editor], other.PageID, 1), editor)
	})

	t.Run("a copy of a link with data from other permissions", func(t *testing.T) {
		pmmapitests.SetAccessControl(t, false)
		link := createLink(t, users[editor], createPage(t, users[editor], "Slow orders", "").PageID, 1)
		pmmapitests.SetAccessControl(t, true)
		res, err := users[editor].CreatePage(&assistantService.CreatePageParams{
			Body: assistantService.CreatePageBody{Title: "Slow orders", Content: pageContent, ShareID: link.ShareID}, Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		pageID := res.Payload.Page.PageID
		t.Cleanup(func() {
			_, err := users[editor].DeletePage(&assistantService.DeletePageParams{PageID: pageID, Context: pmmapitests.Context})
			assert.NoError(t, err)
		})
		assert.False(t, res.Payload.Page.TextsShareable)
		page, err := users[editor].GetPage(&assistantService.GetPageParams{PageID: pageID, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.True(t, page.Payload.Page.BeyondAccess)
		assertReaders(t, createLink(t, users[editor], pageID, 1), editor)
	})

	t.Run("its author and administrators delete a link", func(t *testing.T) {
		page := createPage(t, users[editor], "Slow orders", "")
		first, second := createLink(t, users[editor], page.PageID, 1), createLink(t, users[editor], page.PageID, 1)
		res, err := users[editor].ListShares(&assistantService.ListSharesParams{PageID: page.PageID, Context: pmmapitests.Context})
		require.NoError(t, err)
		require.Len(t, res.Payload.Shares, 2)
		assert.Equal(t, second.ShareID, res.Payload.Shares[0].ShareID)
		assert.Empty(t, res.Payload.Shares[0].Content)

		pmmapitests.AssertAPIErrorf(t, remove(sameEditor, first.ShareID), http.StatusNotFound, codes.NotFound, linkNotFound)
		require.NoError(t, remove(editor, first.ShareID))
		require.NoError(t, remove(postgresAdmin, second.ShareID))
		pmmapitests.AssertAPIErrorf(t, remove(admin, second.ShareID), http.StatusNotFound, codes.NotFound, linkNotFound)
	})
}

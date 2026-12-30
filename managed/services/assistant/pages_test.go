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
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/utils/tests"
)

const testPageContent = `{"range":"1h","blocks":[{"id":"a","type":"text","text":"5 QPS"},{"id":"b","type":"stat","expr":"up","n":1.50}]}`

// newTestPage returns a page that the caller wrote with what newAccessService can read.
func newTestPage() *models.AssistantPage {
	return &models.AssistantPage{
		ID: "g1", UserID: testUserID, Title: "Orders page", Content: testPageContent, Revision: 3,
		AccessFilters: new(models.AssistantFilters(testFilters)), AccessRole: new(models.AssistantRoleEditor),
		CreatedAt: pinTime, UpdatedAt: pinTime, PinID: "p2",
	}
}

func pageRows(pages ...*models.AssistantPage) *sqlmock.Rows {
	res := sqlmock.NewRows(append(models.AssistantPageTable.Columns(), "pin_id"))
	for _, p := range pages {
		var filters, role any
		if p.TextsShareable() {
			filters, role = string(*p.AccessFilters), int(*p.AccessRole)
		}
		res.AddRow(p.ID, p.UserID, string(p.Title), string(p.Content), p.Revision, filters, role, p.CreatedAt, p.UpdatedAt, nil, p.PinID)
	}
	return res
}

// pageCalls calls every method for pages and for their links with a valid request.
func pageCalls(s *Service) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		"List": func(ctx context.Context) error {
			_, err := s.ListPages(ctx, &assistantv1beta1.ListPagesRequest{})
			return err
		},
		"Get": func(ctx context.Context) error {
			_, err := s.GetPage(ctx, &assistantv1beta1.GetPageRequest{PageId: "g1"})
			return err
		},
		"Create": func(ctx context.Context) error {
			_, err := s.CreatePage(ctx, &assistantv1beta1.CreatePageRequest{Title: "Orders page", Content: testPageContent})
			return err
		},
		"Update": func(ctx context.Context) error {
			_, err := s.UpdatePage(ctx, &assistantv1beta1.UpdatePageRequest{PageId: "g1", Revision: 3, Title: new("Orders")})
			return err
		},
		"Delete": func(ctx context.Context) error {
			_, err := s.DeletePage(ctx, &assistantv1beta1.DeletePageRequest{PageId: "g1"})
			return err
		},
		"CreateShare": func(ctx context.Context) error {
			_, err := s.CreateShare(ctx, &assistantv1beta1.CreateShareRequest{PageId: "g1", Revision: 3})
			return err
		},
		"ListShares": func(ctx context.Context) error {
			_, err := s.ListShares(ctx, &assistantv1beta1.ListSharesRequest{PageId: "g1"})
			return err
		},
		"GetShare": func(ctx context.Context) error {
			_, err := s.GetShare(ctx, &assistantv1beta1.GetShareRequest{ShareId: "s1"})
			return err
		},
		"DeleteShare": func(ctx context.Context) error {
			_, err := s.DeleteShare(ctx, &assistantv1beta1.DeleteShareRequest{ShareId: "s1"})
			return err
		},
	}
}

func TestPagesNeedUser(t *testing.T) {
	t.Parallel()

	// The service has neither a database nor Access Roles, so a method that goes on without a user panics.
	s, gc, _ := newTestService(t, nil)
	calls := pageCalls(s)
	gc.On("GetUser", mock.Anything).Return(grafana.User{Role: "Admin"}, nil).Times(len(calls))
	for method, call := range calls {
		err := call(t.Context())
		require.Error(t, err, method)
		tests.AssertGRPCError(t,
			status.New(codes.PermissionDenied, "PMM Assistant saves data only for PMM users, not for service accounts."), err)
	}
}

func TestReadPages(t *testing.T) {
	t.Parallel()

	want := &assistantv1beta1.Page{
		PageId: "g1", Title: "Orders page", Content: testPageContent, Revision: 3, PinId: "p2",
		CreatedAt: timestamppb.New(pinTime), UpdatedAt: timestamppb.New(pinTime), TextsShareable: true,
	}
	unknown, wantUnknown := newTestPage(), convertPage(newTestPage())
	unknown.AccessFilters, unknown.AccessRole, wantUnknown.TextsShareable = nil, nil, false

	t.Run("Get", func(t *testing.T) {
		t.Parallel()

		// The other page was written with a higher role than the user has now.
		beyond, wantBeyond := newTestPage(), convertPage(newTestPage())
		beyond.AccessRole, wantBeyond.BeyondAccess = new(models.AssistantRoleAdmin), true
		for _, tt := range []struct {
			page *models.AssistantPage
			want *assistantv1beta1.Page
		}{{newTestPage(), want}, {beyond, wantBeyond}} {
			s, sqlMock := newAccessService(t)
			sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2`).WithArgs("g1", testUserID).
				WillReturnRows(pageRows(tt.page))
			res, err := s.GetPage(t.Context(), &assistantv1beta1.GetPageRequest{PageId: "g1"})
			require.NoError(t, err)
			assert.Equal(t, tt.want, res.Page)
		}
	})

	t.Run("List", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newConversationService(t)
		sqlMock.ExpectQuery(`SELECT id, user_id, title, '', .* FROM assistant_pages WHERE user_id = \$1 ORDER BY updated_at DESC`).
			WithArgs(testUserID).WillReturnRows(pageRows(newTestPage(), unknown))
		res, err := s.ListPages(t.Context(), &assistantv1beta1.ListPagesRequest{})
		require.NoError(t, err)
		assert.Equal(t, &assistantv1beta1.ListPagesResponse{Pages: []*assistantv1beta1.Page{want, wantUnknown}}, res)
	})
}

func TestCreatePage(t *testing.T) {
	t.Parallel()

	const countQuery = `SELECT COUNT\(\*\) FROM "assistant_pages" WHERE user_id = \$1`

	t.Run("Normal", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" WHERE id = \$1 AND user_id = \$2 FOR SHARE`).WithArgs("c1", testUserID).
			WillReturnRows(conversationRows(&models.AssistantConversation{
				ID: "c1", UserID: testUserID, UserFilters: testFilters, UserRole: models.AssistantRoleEditor,
			}))
		sqlMock.ExpectQuery(`INSERT INTO "assistant_pages"`).
			WithArgs(sqlmock.AnyArg(), testUserID, "Orders page", testPageContent, 1, testFilters, 2, sqlmock.AnyArg(), sqlmock.AnyArg(), nil).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("g1"))
		sqlMock.ExpectCommit()

		res, err := s.CreatePage(t.Context(), &assistantv1beta1.CreatePageRequest{
			Title: " Orders\x00 page ", Content: testPageContent, ConversationId: "c1",
		})
		require.NoError(t, err)
		assert.NotEmpty(t, res.Page.PageId)
		assert.Equal(t, &assistantv1beta1.Page{
			PageId: res.Page.PageId, Title: "Orders page", Content: testPageContent, Revision: 1,
			CreatedAt: res.Page.CreatedAt, UpdatedAt: res.Page.CreatedAt, TextsShareable: true,
		}, res.Page)
	})

	t.Run("CopyOfLink", func(t *testing.T) {
		t.Parallel()

		share := newTestShare(testUserID)
		share.AuthorRole = new(models.AssistantRoleAdmin)
		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
		sqlMock.ExpectQuery(`SELECT .* FROM assistant_shares WHERE id = \$4`).WithArgs(testUserID, testFilters, 2, "s1").
			WillReturnRows(sqlmock.NewRows(append(models.AssistantShareTable.Columns(), "texts_readable")).
				AddRow(append(shareValues(share), true)...))
		sqlMock.ExpectQuery(`INSERT INTO "assistant_pages"`).
			WithArgs(sqlmock.AnyArg(), testUserID, "Orders page", testPageContent, 1, nil, nil, sqlmock.AnyArg(), sqlmock.AnyArg(), nil).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("g1"))
		sqlMock.ExpectCommit()

		res, err := s.CreatePage(t.Context(), &assistantv1beta1.CreatePageRequest{Title: "Orders page", Content: testPageContent, ShareId: "s1"})
		require.NoError(t, err)
		assert.False(t, res.Page.TextsShareable)
	})

	t.Run("Full", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(models.MaxAssistantPages))
		sqlMock.ExpectRollback()
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "You can have 100 pages. Delete one first."), pageCalls(s)["Create"](t.Context()))
	})

	t.Run("EmptyTitle", func(t *testing.T) {
		t.Parallel()

		s, _ := newAccessService(t)
		_, err := s.CreatePage(t.Context(), &assistantv1beta1.CreatePageRequest{Title: " ", Content: testPageContent})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "The title can't be empty."), err)
	})
}

func TestPageContent(t *testing.T) {
	t.Parallel()

	const block = `{"id":"a","type":"stat"}`
	notPage := status.New(codes.InvalidArgument, "The content must be a JSON object with an array of blocks.")
	notBlocks := status.New(codes.InvalidArgument, "Each block of a page must be a JSON object with an ID and a type.")
	padding := func(bytes int) string {
		const start, end = `{"blocks":[],"p":"`, `"}`
		return start + strings.Repeat("x", bytes-len(start)-len(end)) + end
	}

	for name, tt := range map[string]struct {
		content string
		want    *status.Status
	}{
		"NoBlocks":       {`{"blocks":[]}`, nil},
		"OtherFields":    {`{"range":"1h","later":{"a":[null]},"blocks":[{"id":"a","type":"new","x":null}]}`, nil},
		"MostBlocks":     {`{"blocks":[` + strings.Repeat(block+",", maxPageBlocks-1) + block + `]}`, nil},
		"MostBytes":      {padding(maxPageBytes), nil},
		"EscapedNUL":     {`{"blocks":[{"id":"a","type":"text","text":"\u0000"}]}`, nil},
		"Nothing":        {"", notPage},
		"NoJSON":         {`{"blocks":[}`, notPage},
		"Null":           {"null", notPage},
		"Array":          {"[]", notPage},
		"MissingBlocks":  {`{"range":"1h"}`, notPage},
		"OtherCase":      {`{"Blocks":[]}`, notPage},
		"NullBlocks":     {`{"blocks":null}`, notPage},
		"ObjectOfBlocks": {`{"blocks":{}}`, notPage},
		"StringBlock":    {`{"blocks":["a"]}`, notPage},
		"NUL":            {"{\"blocks\":[],\"p\":\"\x00\"}", notPage},
		"NotUTF8":        {"{\"blocks\":[],\"p\":\"\xff\"}", notPage},
		"NullBlock":      {`{"blocks":[null]}`, notBlocks},
		"NoID":           {`{"blocks":[` + block + `,{"type":"stat"}]}`, notBlocks},
		"NumericID":      {`{"blocks":[{"id":1,"type":"stat"}]}`, notBlocks},
		"NoType":         {`{"blocks":[{"id":"a"}]}`, notBlocks},
		"NullType":       {`{"blocks":[{"id":"a","type":null}]}`, notBlocks},
		"TypeInCapitals": {`{"blocks":[{"id":"a","Type":"text"}]}`, notBlocks},
		"TooManyBlocks": {
			`{"blocks":[` + strings.Repeat(block+",", maxPageBlocks) + block + `]}`,
			status.New(codes.FailedPrecondition, "A page can have 12 blocks. Remove one first."),
		},
		"TooManyBytes": {
			padding(maxPageBytes + 1),
			status.New(codes.FailedPrecondition, "A page can have 65536 bytes. Shorten a text or remove a block first."),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkPageContent(tt.content)
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			tests.AssertGRPCError(t, tt.want, err)

			s, _ := newAccessService(t)
			_, err = s.CreatePage(t.Context(), &assistantv1beta1.CreatePageRequest{Title: "t", Content: tt.content})
			tests.AssertGRPCError(t, tt.want, err)
			s, _ = newAccessService(t)
			_, err = s.UpdatePage(t.Context(), &assistantv1beta1.UpdatePageRequest{PageId: "g1", Revision: 1, Content: &tt.content})
			tests.AssertGRPCError(t, tt.want, err)
		})
	}
}

func TestUpdatePage(t *testing.T) {
	t.Parallel()

	expectPage := func(sqlMock sqlmock.Sqlmock, pages ...*models.AssistantPage) {
		sqlMock.ExpectBegin()
		sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2 FOR UPDATE`).WithArgs("g1", testUserID).
			WillReturnRows(pageRows(pages...))
	}

	t.Run("Normal", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		expectPage(sqlMock, newTestPage())
		// The chat has data that the user read with other permissions.
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR SHARE`).WithArgs("c1", testUserID).
			WillReturnRows(conversationRows(&models.AssistantConversation{ID: "c1", UserID: testUserID, MixedAccess: true}))
		sqlMock.ExpectExec(`UPDATE "assistant_pages" SET`).
			WithArgs("Orders", `{"blocks":[]}`, 4, nil, nil, sqlmock.AnyArg(), "g1").WillReturnResult(sqlmock.NewResult(0, 1))
		sqlMock.ExpectCommit()

		res, err := s.UpdatePage(t.Context(), &assistantv1beta1.UpdatePageRequest{
			PageId: "g1", Revision: 3, Title: new(" Orders "), Content: new(`{"blocks":[]}`), ConversationId: "c1",
		})
		require.NoError(t, err)
		assert.Equal(t, int32(4), res.Page.Revision)
		assert.Equal(t, "Orders", res.Page.Title)
		assert.JSONEq(t, `{"blocks":[]}`, res.Page.Content)
		assert.Equal(t, "p2", res.Page.PinId)
		assert.False(t, res.Page.TextsShareable)
	})

	t.Run("OtherRevision", func(t *testing.T) {
		t.Parallel()

		page := newTestPage()
		page.Revision = 4
		s, sqlMock := newAccessService(t)
		expectPage(sqlMock, page)
		sqlMock.ExpectRollback()
		tests.AssertGRPCError(t, status.New(codes.Aborted, "This page changed in the meantime. Open it again to see the changes."),
			pageCalls(s)["Update"](t.Context()))
	})

	t.Run("NotFound", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		expectPage(sqlMock)
		sqlMock.ExpectRollback()
		tests.AssertGRPCError(t, status.New(codes.NotFound, "Page not found."), pageCalls(s)["Update"](t.Context()))
	})

	t.Run("EmptyTitle", func(t *testing.T) {
		t.Parallel()

		s, _ := newAccessService(t)
		_, err := s.UpdatePage(t.Context(), &assistantv1beta1.UpdatePageRequest{PageId: "g1", Revision: 3, Title: new(" ")})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "The title can't be empty."), err)
	})
}

func TestPagesOfAnotherUserAreNotFound(t *testing.T) {
	t.Parallel()

	for _, method := range []string{"Get", "ListShares", "Delete"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			newService := newConversationService
			if method == "Get" {
				newService = newAccessService
			}
			s, sqlMock := newService(t)
			if method == "Delete" {
				sqlMock.ExpectExec(`DELETE FROM "assistant_pages" WHERE id = \$1 AND user_id = \$2`).WithArgs("g1", testUserID).
					WillReturnResult(sqlmock.NewResult(0, 0))
			} else {
				sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2`).WithArgs("g1", testUserID).
					WillReturnRows(pageRows())
			}
			tests.AssertGRPCError(t, status.New(codes.NotFound, "Page not found."), pageCalls(s)[method](t.Context()))
		})
	}
}

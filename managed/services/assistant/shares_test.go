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
	"database/sql/driver"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/tests"
)

var errLinkNotFound = status.New(codes.NotFound, "Link not found.")

// newTestShare returns a link of a user to newTestPage.
func newTestShare(userID int) *models.AssistantShare {
	page := newTestPage()
	return &models.AssistantShare{
		ID: "s1", PageID: page.ID, UserID: userID, Author: "bob", Title: page.Title, Content: page.Content,
		AuthorFilters: page.AccessFilters, AuthorRole: page.AccessRole, CreatedAt: pinTime,
	}
}

func shareValues(s *models.AssistantShare) []driver.Value {
	return []driver.Value{
		s.ID, s.PageID, s.UserID, s.Author, string(s.Title), string(s.Content), string(*s.AuthorFilters), int(*s.AuthorRole), s.CreatedAt,
	}
}

func TestCreateShare(t *testing.T) {
	t.Parallel()

	changed := newTestPage()
	changed.Revision = 4
	for name, tt := range map[string]struct {
		pages []*models.AssistantPage
		links int
		want  *status.Status
	}{
		"Normal": {pages: []*models.AssistantPage{newTestPage()}, links: models.MaxAssistantShares - 1},
		"Full": {
			[]*models.AssistantPage{newTestPage()},
			models.MaxAssistantShares,
			status.New(codes.FailedPrecondition, "You can have 100 links to pages. Delete one first."),
		},
		"OtherRevision": {
			pages: []*models.AssistantPage{changed},
			want:  status.New(codes.Aborted, "This page changed in the meantime. Open it again to see the changes."),
		},
		"NoPage": {want: status.New(codes.NotFound, "Page not found.")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newConversationService(t)
			sqlMock.ExpectBegin()
			expectUserLock(sqlMock)
			sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2 FOR SHARE`).WithArgs("g1", testUserID).
				WillReturnRows(pageRows(tt.pages...))
			if tt.links > 0 {
				sqlMock.ExpectQuery(`SELECT COUNT\(\*\) FROM "assistant_shares" WHERE user_id = \$1`).WithArgs(testUserID).
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tt.links))
			}
			if tt.want != nil {
				sqlMock.ExpectRollback()
				tests.AssertGRPCError(t, tt.want, pageCalls(s)["CreateShare"](t.Context()))
				return
			}
			sqlMock.ExpectQuery(`INSERT INTO "assistant_shares"`).
				WithArgs(sqlmock.AnyArg(), "g1", testUserID, "alice", "Orders page", testPageContent, testFilters, 2, sqlmock.AnyArg()).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("s1"))
			sqlMock.ExpectCommit()

			res, err := s.CreateShare(t.Context(), &assistantv1beta1.CreateShareRequest{PageId: "g1", Revision: 3})
			require.NoError(t, err)
			assert.NotEmpty(t, res.Share.ShareId)
			assert.Equal(t, &assistantv1beta1.Share{
				ShareId: res.Share.ShareId, Title: "Orders page", Content: testPageContent, Author: "alice", IsAuthor: true, CanDelete: true,
				CreatedAt: res.Share.CreatedAt,
			}, res.Share)
		})
	}
}

func TestListShares(t *testing.T) {
	t.Parallel()

	share := newTestShare(testUserID)
	share.Content = ""
	s, sqlMock := newConversationService(t)
	sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2`).WithArgs("g1", testUserID).
		WillReturnRows(pageRows(newTestPage()))
	sqlMock.ExpectQuery(`SELECT id, page_id, user_id, author, title, '', .* FROM assistant_shares WHERE page_id = \$1 ORDER BY created_at DESC`).
		WithArgs("g1").WillReturnRows(sqlmock.NewRows(models.AssistantShareTable.Columns()).AddRow(shareValues(share)...))

	res, err := s.ListShares(t.Context(), &assistantv1beta1.ListSharesRequest{PageId: "g1"})
	require.NoError(t, err)
	assert.Equal(t, &assistantv1beta1.ListSharesResponse{Shares: []*assistantv1beta1.Share{{
		ShareId: "s1", Title: "Orders page", Author: "bob", IsAuthor: true, CanDelete: true, CreatedAt: timestamppb.New(pinTime),
	}}}, res)
}

func TestGetShare(t *testing.T) {
	t.Parallel()

	const texts = `{"range":"1h","blocks":[{"id":"b","type":"stat","expr":"up","n":1.50}]}`
	for name, tt := range map[string]struct {
		userID  int
		read    bool
		content string
		want    *assistantv1beta1.Share
	}{
		"Author":  {testUserID, true, testPageContent, &assistantv1beta1.Share{Content: testPageContent, IsAuthor: true, CanDelete: true}},
		"Reader":  {testUserID + 1, true, testPageContent, &assistantv1beta1.Share{Content: testPageContent}},
		"NoTexts": {testUserID + 1, false, testPageContent, &assistantv1beta1.Share{Content: texts, TextsHidden: true}},
		// Without a text, nothing is hidden.
		"NothingToHide": {testUserID + 1, false, texts, &assistantv1beta1.Share{Content: texts}},
		"OnlyTexts": {
			testUserID + 1, false, `{"blocks":[{"id":"a","type":"text"},{"id":"b","type":"text"}]}`,
			&assistantv1beta1.Share{Content: `{"blocks":[]}`, TextsHidden: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			share := newTestShare(tt.userID)
			share.Content = models.AssistantText(tt.content)
			s, sqlMock := newAccessService(t)
			sqlMock.ExpectQuery(`SELECT .*, \(user_id = \$1 OR \(author_role <= \$3 AND \(\$2 = '\[\]' OR author_filters = \$2\)\)\) IS TRUE`+
				` FROM assistant_shares WHERE id = \$4`).WithArgs(testUserID, testFilters, 2, "s1").
				WillReturnRows(sqlmock.NewRows(append(models.AssistantShareTable.Columns(), "texts_readable")).
					AddRow(append(shareValues(share), tt.read)...))

			res, err := s.GetShare(t.Context(), &assistantv1beta1.GetShareRequest{ShareId: "s1"})
			require.NoError(t, err)
			want := tt.want
			want.ShareId, want.Title, want.Author, want.CreatedAt = "s1", "Orders page", "bob", timestamppb.New(pinTime)
			assert.JSONEq(t, want.Content, res.Share.Content)
			want.Content = res.Share.Content
			assert.Equal(t, want, res.Share)
		})
	}
}

func TestGetMissingShare(t *testing.T) {
	t.Parallel()

	s, sqlMock := newAccessService(t)
	sqlMock.ExpectQuery(`SELECT .* FROM assistant_shares`).WillReturnRows(sqlmock.NewRows(append(models.AssistantShareTable.Columns(), "texts_readable")))
	tests.AssertGRPCError(t, errLinkNotFound, pageCalls(s)["GetShare"](t.Context()))
}

func TestDeleteShare(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		userID int
		want   *status.Status
	}{
		"Own": {testUserID, nil},
		// The caller is an Editor.
		"AnotherUser": {testUserID + 1, errLinkNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_shares" WHERE id = \$1$`).WithArgs("s1").
				WillReturnRows(sqlmock.NewRows(models.AssistantShareTable.Columns()).AddRow(shareValues(newTestShare(tt.userID))...))
			if tt.want != nil {
				sqlMock.ExpectRollback()
				tests.AssertGRPCError(t, tt.want, pageCalls(s)["DeleteShare"](t.Context()))
				return
			}
			sqlMock.ExpectExec(`UPDATE assistant_pages SET released_at = \$1 WHERE id = \$2`).WithArgs(sqlmock.AnyArg(), "g1").
				WillReturnResult(sqlmock.NewResult(0, 1))
			sqlMock.ExpectExec(`DELETE FROM "assistant_shares" WHERE "id" = \$1`).WithArgs("s1").WillReturnResult(sqlmock.NewResult(0, 1))
			sqlMock.ExpectCommit()
			require.NoError(t, pageCalls(s)["DeleteShare"](t.Context()))
		})
	}
}

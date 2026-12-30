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
	"testing"
	"time"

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

var pinTime = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func pinRows(pins ...*models.AssistantPin) *sqlmock.Rows {
	res := sqlmock.NewRows(models.AssistantPinTable.Columns())
	for _, p := range pins {
		res.AddRow(p.ID, p.UserID, string(p.Title), string(p.Block), p.Position, p.CreatedAt, p.PageID)
	}
	return res
}

func newTestPin(id string, position int) *models.AssistantPin {
	return &models.AssistantPin{ID: id, UserID: testUserID, Title: "Orders", Block: `{"type":"stat"}`, Position: position, CreatedAt: pinTime}
}

// newTestPagePin returns the pin of newTestPage.
func newTestPagePin() *models.AssistantPin {
	return &models.AssistantPin{ID: "p2", UserID: testUserID, Position: 1, CreatedAt: pinTime, PageID: new("g1")}
}

// pinCalls calls every method for pins with a valid request.
func pinCalls(s *Service) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		"List": func(ctx context.Context) error {
			_, err := s.ListPins(ctx, &assistantv1beta1.ListPinsRequest{})
			return err
		},
		"Create": func(ctx context.Context) error {
			_, err := s.CreatePin(ctx, &assistantv1beta1.CreatePinRequest{Title: "Orders", Block: `{"type":"stat"}`})
			return err
		},
		"CreateOfPage": func(ctx context.Context) error {
			_, err := s.CreatePin(ctx, &assistantv1beta1.CreatePinRequest{PageId: "g1"})
			return err
		},
		"Rename": func(ctx context.Context) error {
			_, err := s.RenamePin(ctx, &assistantv1beta1.RenamePinRequest{PinId: "p1", Title: "Orders"})
			return err
		},
		"Reorder": func(ctx context.Context) error {
			_, err := s.ReorderPins(ctx, &assistantv1beta1.ReorderPinsRequest{PinIds: []string{"p2", "p1"}})
			return err
		},
		"Delete": func(ctx context.Context) error {
			_, err := s.DeletePin(ctx, &assistantv1beta1.DeletePinRequest{PinId: "p1"})
			return err
		},
	}
}

func TestPinsNeedUser(t *testing.T) {
	t.Parallel()

	// The service has no database, so a method that goes on without a user panics.
	s, gc, _ := newTestService(t, nil)
	calls := pinCalls(s)
	gc.On("GetUser", mock.Anything).Return(grafana.User{Role: "Admin"}, nil).Times(len(calls))
	for method, call := range calls {
		err := call(t.Context())
		require.Error(t, err, method)
		tests.AssertGRPCError(t,
			status.New(codes.PermissionDenied, "PMM Assistant saves data only for PMM users, not for service accounts."), err)
	}
}

func TestListPins(t *testing.T) {
	t.Parallel()

	s, sqlMock := newConversationService(t)
	deleted := &models.AssistantPin{ID: "p3", UserID: testUserID, PageID: new("g2"), CreatedAt: pinTime}
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE user_id = \$1 ORDER BY position`).WithArgs(testUserID).
		WillReturnRows(pinRows(newTestPin("p1", 0), newTestPagePin(), deleted))
	sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id IN \(SELECT page_id FROM assistant_pins WHERE user_id = \$1\)`).
		WithArgs(testUserID).WillReturnRows(pageRows(newTestPage()))

	res, err := s.ListPins(t.Context(), &assistantv1beta1.ListPinsRequest{})
	require.NoError(t, err)
	assert.Equal(t, &assistantv1beta1.ListPinsResponse{
		Pins: []*assistantv1beta1.Pin{
			{PinId: "p1", Title: "Orders", Block: `{"type":"stat"}`, CreatedAt: timestamppb.New(pinTime)},
			{PinId: "p2", Title: "Orders page", Page: convertPage(newTestPage()), CreatedAt: timestamppb.New(pinTime)},
		},
	}, res)
}

func TestCreatePin(t *testing.T) {
	t.Parallel()

	expectPins := func(sqlMock sqlmock.Sqlmock, pins ...*models.AssistantPin) {
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE user_id = \$1`).WithArgs(testUserID).WillReturnRows(pinRows(pins...))
	}

	t.Run("Normal", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newConversationService(t)
		expectPins(sqlMock, newTestPin("p1", 4))
		sqlMock.ExpectQuery(`INSERT INTO "assistant_pins"`).
			WithArgs(sqlmock.AnyArg(), testUserID, "Slow queries", `{"type":"stat"}`, 5, sqlmock.AnyArg(), nil).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("p2"))
		sqlMock.ExpectCommit()

		res, err := s.CreatePin(t.Context(), &assistantv1beta1.CreatePinRequest{Title: "  Slow\x00 queries ", Block: `{"type":"stat"}`})
		require.NoError(t, err)
		assert.Equal(t, "Slow queries", res.Pin.Title)
		assert.JSONEq(t, `{"type":"stat"}`, res.Pin.Block)
		assert.NotEmpty(t, res.Pin.PinId)
	})

	t.Run("Full", func(t *testing.T) {
		t.Parallel()

		pins := make([]*models.AssistantPin, models.MaxAssistantPins)
		for i := range pins {
			pins[i] = newTestPin("p", i)
		}
		s, sqlMock := newConversationService(t)
		expectPins(sqlMock, pins...)
		sqlMock.ExpectRollback()

		err := pinCalls(s)["Create"](t.Context())
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "You can have 30 pins. Remove one first."), err)
	})

	for name, tt := range map[string]struct{ title, block, want string }{
		"EmptyTitle": {" ", `{"type":"stat"}`, "The title can't be empty."},
		"NoJSON":     {"t", `type`, "The block must be a JSON object."},
		"Array":      {"t", `[{"type":"stat"}]`, "The block must be a JSON object."},
		"Null":       {"t", `null`, "The block must be a JSON object."},
		"Empty":      {"t", `{}`, "The block must be a JSON object."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _ := newConversationService(t)
			_, err := s.CreatePin(t.Context(), &assistantv1beta1.CreatePinRequest{Title: tt.title, Block: tt.block})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tt.want), err)
		})
	}
}

func TestCreatePinOfPage(t *testing.T) {
	t.Parallel()

	expectPage := func(sqlMock sqlmock.Sqlmock, pages ...*models.AssistantPage) {
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(`SELECT .* FROM assistant_pages WHERE id = \$1 AND user_id = \$2 FOR SHARE`).WithArgs("g1", testUserID).
			WillReturnRows(pageRows(pages...))
	}

	t.Run("Normal", func(t *testing.T) {
		t.Parallel()

		page := newTestPage()
		page.PinID = ""
		s, sqlMock := newConversationService(t)
		expectPage(sqlMock, page)
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE user_id = \$1`).WithArgs(testUserID).
			WillReturnRows(pinRows(newTestPin("p1", 4)))
		sqlMock.ExpectQuery(`INSERT INTO "assistant_pins"`).
			WithArgs(sqlmock.AnyArg(), testUserID, "", "", 5, sqlmock.AnyArg(), "g1").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("p2"))
		sqlMock.ExpectCommit()

		res, err := s.CreatePin(t.Context(), &assistantv1beta1.CreatePinRequest{PageId: "g1"})
		require.NoError(t, err)
		assert.Equal(t, "Orders page", res.Pin.Title)
		assert.Empty(t, res.Pin.Block)
		assert.Equal(t, string(page.Content), res.Pin.Page.Content)
		assert.Equal(t, res.Pin.PinId, res.Pin.Page.PinId)
		assert.True(t, res.Pin.Page.TextsShareable)
	})

	t.Run("NoPage", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newConversationService(t)
		expectPage(sqlMock)
		sqlMock.ExpectRollback()
		tests.AssertGRPCError(t, status.New(codes.NotFound, "Page not found."), pinCalls(s)["CreateOfPage"](t.Context()))
	})

	for name, req := range map[string]*assistantv1beta1.CreatePinRequest{
		"Title": {PageId: "g1", Title: "Orders"},
		"Block": {PageId: "g1", Block: `{"type":"stat"}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _ := newConversationService(t)
			_, err := s.CreatePin(t.Context(), req)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "A pin has either a title and a block, or a page."), err)
		})
	}
}

func TestRenamePinOfPage(t *testing.T) {
	t.Parallel()

	s, sqlMock := newConversationService(t)
	sqlMock.ExpectBegin()
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE id = \$1 AND user_id = \$2 FOR UPDATE`).WithArgs("p1", testUserID).
		WillReturnRows(pinRows(newTestPagePin()))
	sqlMock.ExpectRollback()
	tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Rename the page instead."), pinCalls(s)["Rename"](t.Context()))
}

func TestReorderPins(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		pins []*models.AssistantPin
		want *status.Status
	}{
		"Normal":  {pins: []*models.AssistantPin{newTestPin("p1", 0), newTestPin("p2", 1)}},
		"Changed": {[]*models.AssistantPin{newTestPin("p1", 0)}, status.New(codes.Aborted, "Your pins changed somewhere else. Refresh the page.")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newConversationService(t)
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE user_id = \$1 .* FOR UPDATE`).WithArgs(testUserID).WillReturnRows(pinRows(tt.pins...))
			if tt.want != nil {
				sqlMock.ExpectRollback()
				tests.AssertGRPCError(t, tt.want, pinCalls(s)["Reorder"](t.Context()))
				return
			}
			for i, id := range []string{"p2", "p1"} {
				sqlMock.ExpectExec(`UPDATE "assistant_pins" SET "position" = \$1 WHERE "id" = \$2`).WithArgs(i, id).
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			sqlMock.ExpectCommit()

			res, err := s.ReorderPins(t.Context(), &assistantv1beta1.ReorderPinsRequest{PinIds: []string{"p2", "p1"}})
			require.NoError(t, err)
			require.Len(t, res.Pins, 2)
			assert.Equal(t, "p2", res.Pins[0].PinId)
		})
	}
}

func TestPinsOfAnotherUserAreNotFound(t *testing.T) {
	t.Parallel()

	for name, expect := range map[string]func(sqlMock sqlmock.Sqlmock){
		"Rename": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE id = \$1 AND user_id = \$2 FOR UPDATE`).WithArgs("p1", testUserID).
				WillReturnRows(pinRows())
			sqlMock.ExpectRollback()
		},
		"Delete": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_pins" WHERE id = \$1 AND user_id = \$2`).WithArgs("p1", testUserID).
				WillReturnRows(pinRows())
			sqlMock.ExpectRollback()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newConversationService(t)
			expect(sqlMock)

			err := pinCalls(s)[name](t.Context())
			tests.AssertGRPCError(t, status.New(codes.NotFound, "Pin not found."), err)
		})
	}
}

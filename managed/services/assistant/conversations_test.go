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
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/utils/tests"
)

const (
	testUserID = 7
	// The Access Role filters of newAccessService as PMM saves them.
	testFilters = `["{a=\"1\"}","{b=\"2\"}"]`
)

// newConversationService returns a service that a user with testUserID calls.
func newConversationService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, sqlMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, sqlMock.ExpectationsWereMet())
		sqlDB.Close()
	})
	gc := newMockGrafanaClient(t)
	gc.On("GetUser", mock.Anything).Return(grafana.User{ID: testUserID, Login: "alice", Role: "Editor"}, nil).Once()
	return New(reform.NewDB(sqlDB, postgresql.Dialect, nil), gc, nil), sqlMock
}

// newAccessService returns newConversationService for a method that needs to know what the user can read.
func newAccessService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()

	s, sqlMock := newConversationService(t)
	roles := newMockAccessRoles(t)
	roles.On("UserLBACFilters", mock.Anything, testUserID).Return([]string{`{b="2"}`, `{a="1"}`}, nil).Once()
	s.roles = roles
	return s, sqlMock
}

func expectUserLock(sqlMock sqlmock.Sqlmock) {
	sqlMock.ExpectExec(`SELECT pg_advisory_xact_lock\(\$1, \$2\)`).WithArgs(0x415354, testUserID).WillReturnResult(sqlmock.NewResult(0, 1))
}

func conversationRows(rows ...*models.AssistantConversation) *sqlmock.Rows {
	res := sqlmock.NewRows([]string{"id", "user_id", "title", "user_filters", "user_role", "mixed_access", "created_at", "updated_at"})
	for _, c := range rows {
		res.AddRow(c.ID, c.UserID, string(c.Title), string(c.UserFilters), int(c.UserRole), c.MixedAccess, c.CreatedAt, c.UpdatedAt)
	}
	return res
}

// conversationCalls calls every method for conversations with a valid request.
func conversationCalls(s *Service) map[string]func(ctx context.Context) error {
	messages := []*assistantv1beta1.ConversationMessage{{ExchangeId: "e1", Role: "user", Parts: `[{"type":"text","text":"why?"}]`, ApiMessages: `[]`}}
	return map[string]func(ctx context.Context) error{
		"List": func(ctx context.Context) error {
			_, err := s.ListConversations(ctx, &assistantv1beta1.ListConversationsRequest{})
			return err
		},
		"Get": func(ctx context.Context) error {
			_, err := s.GetConversation(ctx, &assistantv1beta1.GetConversationRequest{ConversationId: "c1"})
			return err
		},
		"Create": func(ctx context.Context) error {
			_, err := s.CreateConversation(ctx, &assistantv1beta1.CreateConversationRequest{ConversationId: "c1", Title: "Slow queries", Messages: messages})
			return err
		},
		"Append": func(ctx context.Context) error {
			_, err := s.AppendMessages(ctx, &assistantv1beta1.AppendMessagesRequest{ConversationId: "c1", Messages: messages})
			return err
		},
		"Rename": func(ctx context.Context) error {
			_, err := s.RenameConversation(ctx, &assistantv1beta1.RenameConversationRequest{ConversationId: "c1", Title: "Orders"})
			return err
		},
		"Delete": func(ctx context.Context) error {
			_, err := s.DeleteConversation(ctx, &assistantv1beta1.DeleteConversationRequest{ConversationId: "c1"})
			return err
		},
		"DeleteAll": func(ctx context.Context) error {
			_, err := s.DeleteAllConversations(ctx, &assistantv1beta1.DeleteAllConversationsRequest{})
			return err
		},
	}
}

func TestConversationsNeedUser(t *testing.T) {
	t.Parallel()

	unauthenticated := status.New(codes.Unauthenticated, "Authorization error.")
	for name, tt := range map[string]struct {
		err  error
		want *status.Status
		logs int
	}{
		"ServiceAccount": {
			want: status.New(codes.PermissionDenied, "PMM Assistant saves data only for PMM users, not for service accounts."),
		},
		"NoCredentials": {err: unauthenticated.Err(), want: unauthenticated},
		"GrafanaError": {
			err: errors.New("grafana is down"), want: status.New(codes.Internal, "Failed to look up your PMM user."), logs: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The service has no database, so a method that goes on without a user panics.
			s, gc, hook := newTestService(t, nil)
			calls := conversationCalls(s)
			gc.On("GetUser", mock.Anything).Return(grafana.User{Login: "alice", Role: "Admin"}, tt.err).Times(len(calls))
			for method, call := range calls {
				hook.Reset()
				err := call(t.Context())
				require.Error(t, err, method)
				tests.AssertGRPCError(t, tt.want, err)
				assert.Len(t, hook.AllEntries(), tt.logs, method)
			}
		})
	}
}

func TestAccessRolesError(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		calls   func(s *Service) map[string]func(ctx context.Context) error
		methods []string
	}{
		{"Conversations", conversationCalls, []string{"Create", "Append"}},
		{"Investigations", investigationCalls, []string{"List", "Get", "Create", "Update", "Delete"}},
	} {
		for _, method := range tt.methods {
			t.Run(tt.name+"/"+method, func(t *testing.T) {
				t.Parallel()

				// The service has no database, so a method that goes on without the filters panics.
				s, gc, hook := newTestService(t, nil)
				gc.On("GetUser", mock.Anything).Return(grafana.User{ID: testUserID, Role: "Viewer"}, nil).Once()
				roles := newMockAccessRoles(t)
				roles.On("UserLBACFilters", mock.Anything, testUserID).Return(nil, errors.New("database is down")).Once()
				s.roles = roles

				err := tt.calls(s)[method](t.Context())
				tests.AssertGRPCError(t, status.New(codes.Internal, "Failed to look up your Access Roles."), err)
				assert.Len(t, hook.AllEntries(), 1)
			})
		}
	}
}

func TestConversationsOfAnotherUserAreNotFound(t *testing.T) {
	t.Parallel()

	const selectQuery = `SELECT .* FROM "assistant_conversations" WHERE id = \$1 AND user_id = \$2`
	for name, expect := range map[string]func(sqlMock sqlmock.Sqlmock){
		"Get": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectQuery(selectQuery).WithArgs("c1", testUserID).WillReturnRows(conversationRows())
		},
		"Append": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(selectQuery+` FOR UPDATE`).WithArgs("c1", testUserID).WillReturnRows(conversationRows())
			sqlMock.ExpectRollback()
		},
		"Rename": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(selectQuery+` FOR UPDATE`).WithArgs("c1", testUserID).WillReturnRows(conversationRows())
			sqlMock.ExpectRollback()
		},
		"Delete": func(sqlMock sqlmock.Sqlmock) {
			sqlMock.ExpectExec(`DELETE FROM "assistant_conversations" WHERE id = \$1 AND user_id = \$2`).WithArgs("c1", testUserID).
				WillReturnResult(sqlmock.NewResult(0, 0))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			newService := newConversationService
			if name == "Append" {
				newService = newAccessService
			}
			s, sqlMock := newService(t)
			expect(sqlMock)

			err := conversationCalls(s)[name](t.Context())
			tests.AssertGRPCError(t, status.New(codes.NotFound, "Conversation not found."), err)
		})
	}
}

func TestListConversations(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	s, sqlMock := newConversationService(t)
	sqlMock.ExpectQuery(`SELECT COUNT\(\*\) FROM "assistant_conversations" WHERE user_id = \$1 AND `).WithArgs(testUserID, "orders").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" WHERE user_id = \$1 AND .* LIMIT \$3 OFFSET \$4`).
		WithArgs(testUserID, "orders", 2, 4).
		WillReturnRows(conversationRows(&models.AssistantConversation{
			ID: "c1", UserID: testUserID, Title: "Slow queries", CreatedAt: createdAt, UpdatedAt: updatedAt,
		}))

	res, err := s.ListConversations(t.Context(), &assistantv1beta1.ListConversationsRequest{
		PageSize: new(int32(2)), PageIndex: new(int32(2)), Search: " orders\x00 ",
	})
	require.NoError(t, err)
	assert.Equal(t, &assistantv1beta1.ListConversationsResponse{
		TotalItems: 5,
		TotalPages: 3,
		Conversations: []*assistantv1beta1.Conversation{{
			ConversationId: "c1", Title: "Slow queries", CreatedAt: timestamppb.New(createdAt), UpdatedAt: timestamppb.New(updatedAt),
		}},
	}, res)
}

func TestGetConversation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	s, sqlMock := newConversationService(t)
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" WHERE id = \$1 AND user_id = \$2`).WithArgs("c1", testUserID).
		WillReturnRows(conversationRows(&models.AssistantConversation{
			ID: "c1", UserID: testUserID, Title: "Slow queries", CreatedAt: now, UpdatedAt: now,
		}))
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_messages" WHERE conversation_id = \$1 ORDER BY position`).WithArgs("c1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "conversation_id", "position", "exchange_id", "role", "parts", "api_messages", "search_text", "created_at",
		}).AddRow("m1", "c1", 0, "e1", "user", `[{"text":"why?"}]`, `[{"role":"user"}]`, "why?", now))

	res, err := s.GetConversation(t.Context(), &assistantv1beta1.GetConversationRequest{ConversationId: "c1"})
	require.NoError(t, err)
	assert.Equal(t, &assistantv1beta1.GetConversationResponse{
		Conversation: &assistantv1beta1.Conversation{
			ConversationId: "c1", Title: "Slow queries", CreatedAt: timestamppb.New(now), UpdatedAt: timestamppb.New(now),
		},
		Messages: []*assistantv1beta1.ConversationMessage{{
			ExchangeId: "e1", Role: "user", Parts: `[{"text":"why?"}]`, ApiMessages: `[{"role":"user"}]`, CreatedAt: timestamppb.New(now),
		}},
	}, res)
}

func TestCreateConversation(t *testing.T) {
	t.Parallel()

	s, sqlMock := newAccessService(t)
	sqlMock.ExpectBegin()
	expectUserLock(sqlMock)
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR UPDATE`).WithArgs("c1", testUserID).WillReturnRows(conversationRows())
	sqlMock.ExpectQuery(`INSERT INTO "assistant_conversations"`).
		WithArgs("c1", testUserID, "Slow queries", testFilters, 2, false, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("c1"))
	sqlMock.ExpectExec(`INSERT INTO assistant_messages`).
		WithArgs(sqlmock.AnyArg(), "c1", 0, "e1", "user", `[{"text":"why\u0000?"},{"text":"now"}]`, `[]`, "why?\nnow", sqlmock.AnyArg(), "user").
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectExec(`INSERT INTO assistant_messages`).
		WithArgs(sqlmock.AnyArg(), "c1", 1, "e1", "assistant", `[{"text":"because"}]`, `[{"role":"assistant"}]`, "", sqlmock.AnyArg(), "user").
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*)`)).WillReturnRows(sqlmock.NewRows([]string{"count", "bytes"}).AddRow(2, 100))
	sqlMock.ExpectExec(`DELETE FROM "assistant_conversations" WHERE id IN`).WithArgs(testUserID, models.MaxAssistantConversations).
		WillReturnResult(sqlmock.NewResult(0, 0))
	sqlMock.ExpectCommit()

	res, err := s.CreateConversation(t.Context(), &assistantv1beta1.CreateConversationRequest{
		ConversationId: "c1",
		Title:          "  Slow\x00 queries ",
		Messages: []*assistantv1beta1.ConversationMessage{
			{ExchangeId: "e1", Role: "user", Parts: `[{"text":"why\u0000?"},{"text":"now"}]`, ApiMessages: `[]`},
			{ExchangeId: "e1", Role: "assistant", Parts: `[{"text":"because"}]`, ApiMessages: `[{"role":"assistant"}]`},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "Slow queries", res.Conversation.Title)
	assert.Equal(t, "c1", res.Conversation.ConversationId)
}

func TestCreateConversationWithIDOfAnotherUser(t *testing.T) {
	t.Parallel()

	s, sqlMock := newAccessService(t)
	sqlMock.ExpectBegin()
	expectUserLock(sqlMock)
	sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR UPDATE`).WithArgs("c1", testUserID).WillReturnRows(conversationRows())
	sqlMock.ExpectQuery(`INSERT INTO "assistant_conversations"`).WillReturnError(&pq.Error{Code: pqerror.UniqueViolation})
	sqlMock.ExpectRollback()

	err := conversationCalls(s)["Create"](t.Context())
	tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "The conversation can't have this ID. Use a new one."), err)
}

func TestInvalidConversations(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		title   string
		message *assistantv1beta1.ConversationMessage
		want    string
	}{
		"EmptyTitle": {" \x00", &assistantv1beta1.ConversationMessage{Parts: `[]`, ApiMessages: `[]`}, "The title can't be empty."},
		"Parts": {
			"t", &assistantv1beta1.ConversationMessage{Parts: `{"text":"secret"}`, ApiMessages: `[]`},
			"The parts of a message must be a JSON array of objects.",
		},
		"APIMessages": {
			"t", &assistantv1beta1.ConversationMessage{Parts: `[]`, ApiMessages: `["secret"]`},
			"The API messages of a message must be a JSON array of objects.",
		},
		"Size": {
			"t", &assistantv1beta1.ConversationMessage{Parts: `[]`, ApiMessages: "[" + strings.Repeat(" ", maxMessageBytes) + "]"},
			"A message can't be larger than 1048576 bytes.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _ := newAccessService(t)
			_, err := s.CreateConversation(t.Context(), &assistantv1beta1.CreateConversationRequest{
				Title: tt.title, Messages: []*assistantv1beta1.ConversationMessage{tt.message},
			})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tt.want), err)
		})
	}
}

func TestAppendMessages(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	s, sqlMock := newAccessService(t)
	sqlMock.ExpectBegin()
	sqlMock.ExpectQuery(`SELECT .* FOR UPDATE`).WithArgs("c1", testUserID).
		WillReturnRows(conversationRows(&models.AssistantConversation{
			ID: "c1", UserID: testUserID, UserFilters: testFilters, UserRole: models.AssistantRoleViewer, CreatedAt: createdAt, UpdatedAt: createdAt,
		}))
	sqlMock.ExpectQuery(`SELECT COUNT\(\*\) FROM "assistant_messages"`).WithArgs("c1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	sqlMock.ExpectExec(`INSERT INTO assistant_messages`).
		WithArgs(sqlmock.AnyArg(), "c1", 2, "e2", "user", `[{"text":"why?"}]`, `[]`, "why?", sqlmock.AnyArg(), "user").
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*)`)).WithArgs("c1").
		WillReturnRows(sqlmock.NewRows([]string{"count", "bytes"}).AddRow(3, 100))
	sqlMock.ExpectExec(`UPDATE "assistant_conversations" SET "mixed_access" = \$1, "updated_at" = \$2 WHERE "id" = \$3`).
		WithArgs(true, sqlmock.AnyArg(), "c1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	sqlMock.ExpectCommit()

	res, err := s.AppendMessages(t.Context(), &assistantv1beta1.AppendMessagesRequest{
		ConversationId: "c1", Position: 2,
		Messages: []*assistantv1beta1.ConversationMessage{{ExchangeId: "e2", Role: "user", Parts: `[{"text":"why?"}]`, ApiMessages: `[]`}},
	})
	require.NoError(t, err)
	assert.Equal(t, "c1", res.Conversation.ConversationId)
	assert.True(t, res.Conversation.UpdatedAt.AsTime().After(createdAt))
}

func TestAppendMessagesErrors(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for name, tt := range map[string]struct {
		// Messages that the conversation has, that the request saves, and that it has then.
		count, saved, total int
		want                *status.Status
	}{
		"Gap":     {count: 1, want: status.New(codes.InvalidArgument, "The messages before this position are not saved.")},
		"Changed": {count: 2, want: status.New(codes.Aborted, "This conversation went on somewhere else.")},
		"Full": {
			count: 200, saved: 1, total: 201,
			want: status.New(codes.FailedPrecondition, "A conversation can't have more than 200 messages or 10485760 bytes."),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FOR UPDATE`).WithArgs("c1", testUserID).
				WillReturnRows(conversationRows(&models.AssistantConversation{ID: "c1", UserID: testUserID, CreatedAt: now, UpdatedAt: now}))
			sqlMock.ExpectQuery(`SELECT COUNT\(\*\) FROM "assistant_messages"`).WithArgs("c1").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tt.count))
			if tt.count > 1 {
				sqlMock.ExpectExec(`INSERT INTO assistant_messages`).WillReturnResult(sqlmock.NewResult(0, int64(tt.saved)))
			}
			if tt.total > 0 {
				sqlMock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*)`)).WithArgs("c1").
					WillReturnRows(sqlmock.NewRows([]string{"count", "bytes"}).AddRow(tt.total, 100))
			}
			sqlMock.ExpectRollback()

			_, err := s.AppendMessages(t.Context(), &assistantv1beta1.AppendMessagesRequest{
				ConversationId: "c1", Position: 2,
				Messages: []*assistantv1beta1.ConversationMessage{{Role: "user", Parts: `[]`, ApiMessages: `[]`}},
			})
			tests.AssertGRPCError(t, tt.want, err)
		})
	}
}

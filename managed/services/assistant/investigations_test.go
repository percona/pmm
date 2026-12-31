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
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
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

var (
	errNotShareable = status.New(codes.FailedPrecondition, "This chat holds data that you read with other permissions, so it can't be shared.")
	errNoSavedChat  = status.New(codes.FailedPrecondition, "Only an investigation from a saved chat can be shared.")
)

func newInvestigationRequest() *assistantv1beta1.CreateInvestigationRequest {
	return &assistantv1beta1.CreateInvestigationRequest{
		Title: "Slow orders", Status: "open", Summary: "s", RootCause: "r", Fix: "f",
		ServiceNames: []string{"mysql-1"}, Evidence: `[{"kind":"block"}]`,
	}
}

func newEvent(at time.Time, text string) *assistantv1beta1.TimelineEvent {
	return &assistantv1beta1.TimelineEvent{Time: timestamppb.New(at), Text: text}
}

// investigationCalls calls every method for investigations with a valid request.
func investigationCalls(s *Service) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		"List": func(ctx context.Context) error {
			_, err := s.ListInvestigations(ctx, &assistantv1beta1.ListInvestigationsRequest{})
			return err
		},
		"Get": func(ctx context.Context) error {
			_, err := s.GetInvestigation(ctx, &assistantv1beta1.GetInvestigationRequest{InvestigationId: "i1"})
			return err
		},
		"Similar": func(ctx context.Context) error {
			_, err := s.ListSimilarInvestigations(ctx, &assistantv1beta1.ListSimilarInvestigationsRequest{InvestigationId: "i1"})
			return err
		},
		"Create": func(ctx context.Context) error {
			_, err := s.CreateInvestigation(ctx, newInvestigationRequest())
			return err
		},
		"Update": func(ctx context.Context) error {
			_, err := s.UpdateInvestigation(ctx, &assistantv1beta1.UpdateInvestigationRequest{InvestigationId: "i1", Shared: new(true)})
			return err
		},
		"Delete": func(ctx context.Context) error {
			_, err := s.DeleteInvestigation(ctx, &assistantv1beta1.DeleteInvestigationRequest{InvestigationId: "i1"})
			return err
		},
	}
}

func TestInvestigationsNeedUser(t *testing.T) {
	t.Parallel()

	// The service has neither a database nor Access Roles, so a method that goes on without a user panics.
	s, gc, _ := newTestService(t, nil)
	calls := investigationCalls(s)
	gc.On("GetUser", mock.Anything).Return(grafana.User{Role: "Admin"}, nil).Times(len(calls))
	for method, call := range calls {
		err := call(t.Context())
		require.Error(t, err, method)
		tests.AssertGRPCError(t,
			status.New(codes.PermissionDenied, "PMM Assistant saves data only for PMM users, not for service accounts."), err)
	}
}

func TestCreateInvestigation(t *testing.T) {
	t.Parallel()

	countQuery := `SELECT COUNT\(\*\) FROM "assistant_investigations" WHERE user_id = \$1`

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
		sqlMock.ExpectQuery(`INSERT INTO "assistant_investigations"`).
			WithArgs(sqlmock.AnyArg(), testUserID, "alice", "Slow orders", "resolved", "s", "r", "f",
				[]byte(`[{"time":"2026-12-29T10:00:00Z","text":"first"},{"time":"2026-12-29T11:00:00Z","text":"second"}]`), "low", "c",
				`[{"snapshot":{"queryid":"A1"}}]`, pq.StringArray{"A1"}, pq.StringArray{"mysql-1"}, pq.StringArray{"rule-1", "rule-2"}, "", "",
				true, testFilters, 2, true, true, "c1", sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("i1"))
		sqlMock.ExpectCommit()

		req := newInvestigationRequest()
		req.Title, req.Summary, req.Status = " Slow\x00 orders ", "s\x00", "resolved"
		req.Shared, req.Drafted, req.ConversationId = true, true, "c1"
		req.Confidence, req.ConfidenceReason, req.Evidence = "low", "c\x00", `[{"snapshot":{"queryid":"A1"}}]`
		req.AlertRuleUids = []string{"rule-2", "rule-1", "rule-2"}
		first, second := time.Date(2026, time.December, 29, 10, 0, 0, 0, time.UTC), time.Date(2026, time.December, 29, 11, 0, 0, 0, time.UTC)
		req.Timeline = []*assistantv1beta1.TimelineEvent{newEvent(second, "second\x00"), newEvent(first, "first")}
		res, err := s.CreateInvestigation(t.Context(), req)
		require.NoError(t, err)

		i := res.Investigation
		assert.NotEmpty(t, i.InvestigationId)
		assert.Equal(t, &assistantv1beta1.Investigation{
			InvestigationId: i.InvestigationId, Title: "Slow orders", Status: "resolved", Summary: "s", RootCause: "r", Fix: "f",
			ServiceNames: []string{"mysql-1"}, AlertRuleUids: []string{"rule-1", "rule-2"}, Author: "alice", IsAuthor: true, Shared: true, Shareable: true, CanDelete: true, Drafted: true,
			ConversationId: "c1", Confidence: "low", ConfidenceReason: "c",
			Timeline:  []*assistantv1beta1.TimelineEvent{newEvent(first, "first"), newEvent(second, "second")},
			CreatedAt: i.CreatedAt, UpdatedAt: i.CreatedAt,
		}, i)
	})

	t.Run("NotShareable", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR SHARE`).WithArgs("c1", testUserID).
			WillReturnRows(conversationRows(&models.AssistantConversation{ID: "c1", UserID: testUserID, MixedAccess: true}))
		sqlMock.ExpectRollback()

		req := newInvestigationRequest()
		req.Shared, req.ConversationId = true, "c1"
		_, err := s.CreateInvestigation(t.Context(), req)
		tests.AssertGRPCError(t, errNotShareable, err)
	})

	t.Run("NoSavedChat", func(t *testing.T) {
		t.Parallel()

		for _, conversationID := range []string{"", "c1"} {
			s, sqlMock := newAccessService(t)
			sqlMock.ExpectBegin()
			expectUserLock(sqlMock)
			sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
			if conversationID != "" {
				sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR SHARE`).WithArgs(conversationID, testUserID).
					WillReturnRows(conversationRows())
			}
			sqlMock.ExpectRollback()

			req := newInvestigationRequest()
			req.Shared, req.ConversationId = true, conversationID
			_, err := s.CreateInvestigation(t.Context(), req)
			tests.AssertGRPCError(t, errNoSavedChat, err)
		}
	})

	t.Run("Full", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectUserLock(sqlMock)
		sqlMock.ExpectQuery(countQuery).WithArgs(testUserID).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(models.MaxAssistantInvestigations))
		sqlMock.ExpectRollback()

		err := investigationCalls(s)["Create"](t.Context())
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "You can have 200 investigations. Delete one first."), err)
	})

	for name, tt := range map[string]struct{ title, evidence, want string }{
		"EmptyTitle": {" ", `[]`, "The title can't be empty."},
		"Object":     {"t", `{"kind":"block"}`, "The evidence must be a JSON array of objects."},
		"Strings":    {"t", `["secret"]`, "The evidence must be a JSON array of objects."},
		"Null":       {"t", `null`, "The evidence must be a JSON array of objects."},
		"Nothing":    {"t", "", "The evidence must be a JSON array of objects."},
		"Size":       {"t", "[" + strings.Repeat(" ", maxEvidenceBytes) + "]", "The evidence can't be larger than 2097152 bytes."},
		"Items":      {"t", "[{}" + strings.Repeat(",{}", maxEvidenceItems) + "]", "The evidence can't have more than 200 items."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _ := newAccessService(t)
			_, err := s.CreateInvestigation(t.Context(), &assistantv1beta1.CreateInvestigationRequest{Title: tt.title, Evidence: tt.evidence})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tt.want), err)
		})
	}
}

func TestCreateInvestigationNeedsTimes(t *testing.T) {
	t.Parallel()

	for _, event := range []*assistantv1beta1.TimelineEvent{{Text: "t"}, {Time: &timestamppb.Timestamp{Seconds: 1 << 40}}} {
		s, _ := newAccessService(t)
		req := newInvestigationRequest()
		req.Timeline = []*assistantv1beta1.TimelineEvent{event}
		_, err := s.CreateInvestigation(t.Context(), req)
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Each event of the timeline needs a valid time."), err)
	}
}

func TestUpdateInvestigationInvalid(t *testing.T) {
	t.Parallel()

	type request = assistantv1beta1.UpdateInvestigationRequest
	for name, tt := range map[string]struct {
		req  *request
		want string
	}{
		"Title":    {&request{Title: new(" ")}, "The title can't be empty."},
		"Evidence": {&request{Evidence: new("{}"), FromConversation: true}, "The evidence must be a JSON array of objects."},
		"NoChat":   {&request{Evidence: new("[]")}, "New evidence has to come from the chat of the investigation."},
		"Timeline": {
			&request{Timeline: &assistantv1beta1.Timeline{Events: []*assistantv1beta1.TimelineEvent{{Text: "t"}}}},
			"Each event of the timeline needs a valid time.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _ := newAccessService(t)
			tt.req.InvestigationId = "i1"
			_, err := s.UpdateInvestigation(t.Context(), tt.req)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tt.want), err)
		})
	}
}

// newTestInvestigation returns an investigation that a user saved with what newAccessService can read.
func newTestInvestigation(userID int) *models.AssistantInvestigation {
	return &models.AssistantInvestigation{
		ID: "i1", UserID: userID, Author: "bob", Title: "Slow orders", Status: "open", Summary: "s", RootCause: "r", Fix: "f",
		Timeline: models.AssistantTimeline{{Time: pinTime, Text: "e"}}, Confidence: "high", ConfidenceReason: "c",
		Evidence: `[{"kind":"block"}]`, ServiceNames: []string{"mysql-1"}, AlertRuleUIDs: []string{"rule-1"},
		TicketID: "INC1", TicketURL: "https://tickets.example.com/1", Shared: true, AuthorFilters: testFilters,
		AuthorRole: models.AssistantRoleEditor, Shareable: true, ConversationID: new("c1"), CreatedAt: pinTime, UpdatedAt: pinTime,
	}
}

func investigationRows(rows ...*models.AssistantInvestigation) *sqlmock.Rows {
	res := sqlmock.NewRows(models.AssistantInvestigationTable.Columns())
	for _, i := range rows {
		names, _ := i.ServiceNames.Value()
		queryIDs, _ := i.QueryIDs.Value()
		ruleUIDs, _ := i.AlertRuleUIDs.Value()
		timeline, _ := i.Timeline.Value()
		res.AddRow(i.ID, i.UserID, i.Author, string(i.Title), string(i.Status), string(i.Summary), string(i.RootCause), string(i.Fix),
			timeline, string(i.Confidence), string(i.ConfidenceReason), string(i.Evidence), queryIDs, names, ruleUIDs,
			string(i.TicketID), string(i.TicketURL), i.Shared, string(i.AuthorFilters), int(i.AuthorRole), i.Shareable, i.Drafted, i.ConversationID,
			i.CreatedAt, i.UpdatedAt)
	}
	return res
}

func TestReadInvestigations(t *testing.T) {
	t.Parallel()

	const readable = `WHERE \(user_id = \$1 OR \(shared AND author_role <= \$3 AND \(\$2 = '\[\]' OR author_filters = \$2\)\)\)`
	for name, tt := range map[string]struct {
		userID int
		want   *assistantv1beta1.Investigation
	}{
		"Own": {testUserID, &assistantv1beta1.Investigation{IsAuthor: true, CanDelete: true, ConversationId: "c1"}},
		// The chat stays private, and an Editor can't delete the investigation of another user.
		"Shared": {testUserID + 1, &assistantv1beta1.Investigation{}},
	} {
		want := tt.want
		want.InvestigationId, want.Title, want.Status, want.Summary, want.RootCause, want.Fix = "i1", "Slow orders", "open", "s", "r", "f"
		want.ServiceNames, want.Author, want.Shared, want.Shareable = []string{"mysql-1"}, "bob", true, true
		want.AlertRuleUids, want.TicketId, want.TicketUrl = []string{"rule-1"}, "INC1", "https://tickets.example.com/1"
		want.CreatedAt, want.UpdatedAt = timestamppb.New(pinTime), timestamppb.New(pinTime)
		want.Timeline, want.Confidence, want.ConfidenceReason = []*assistantv1beta1.TimelineEvent{newEvent(pinTime, "e")}, "high", "c"

		t.Run("Get"+name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations" `+readable+` AND id = \$4`).WithArgs(testUserID, testFilters, 2, "i1").
				WillReturnRows(investigationRows(newTestInvestigation(tt.userID)))

			res, err := s.GetInvestigation(t.Context(), &assistantv1beta1.GetInvestigationRequest{InvestigationId: "i1"})
			require.NoError(t, err)
			assert.Equal(t, &assistantv1beta1.GetInvestigationResponse{Investigation: want, Evidence: `[{"kind":"block"}]`}, res)
		})

		t.Run("List"+name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectQuery(`SELECT COUNT\(\*\) FROM "assistant_investigations" `+readable+` AND status = \$4 AND`).
				WithArgs(testUserID, testFilters, 2, "open", "mysql-1", "orders", pq.StringArray{"rule-2", "rule-1"}).
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
			sqlMock.ExpectQuery(`SELECT .* FROM assistant_investigations `+readable+` AND status = \$4 AND .* AND alert_rule_uids && \$7 .* LIMIT \$8 OFFSET \$9`).
				WithArgs(testUserID, testFilters, 2, "open", "mysql-1", "orders", pq.StringArray{"rule-2", "rule-1"}, 2, 4).
				WillReturnRows(investigationRows(newTestInvestigation(tt.userID)))

			res, err := s.ListInvestigations(t.Context(), &assistantv1beta1.ListInvestigationsRequest{
				PageSize: new(int32(2)), PageIndex: new(int32(2)), Status: "open", ServiceName: "mysql-1", Search: " orders\x00 ",
				AlertRuleUids: []string{"rule-2", "rule-1"},
			})
			require.NoError(t, err)
			assert.Equal(t, &assistantv1beta1.ListInvestigationsResponse{
				TotalItems: 5, TotalPages: 3, Investigations: []*assistantv1beta1.Investigation{want},
			}, res)
		})

		t.Run("Similar"+name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations" `+readable+` AND id = \$4`).WithArgs(testUserID, testFilters, 2, "i1").
				WillReturnRows(investigationRows(newTestInvestigation(testUserID)))
			sqlMock.ExpectQuery(`WITH this AS .* `+readable+` AND id <> \$4 .* LIMIT \$5`).WithArgs(testUserID, testFilters, 2, "i1", 3).
				WillReturnRows(investigationRows(newTestInvestigation(tt.userID)))

			res, err := s.ListSimilarInvestigations(t.Context(), &assistantv1beta1.ListSimilarInvestigationsRequest{InvestigationId: "i1"})
			require.NoError(t, err)
			assert.Equal(t, &assistantv1beta1.ListSimilarInvestigationsResponse{Investigations: []*assistantv1beta1.Investigation{want}}, res)
		})
	}

	t.Run("ListOfChat", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectQuery(`SELECT COUNT\(\*\) .* AND user_id = \$1 AND conversation_id = \$4`).WithArgs(testUserID, testFilters, 2, "c1").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		sqlMock.ExpectQuery(`SELECT .* AND user_id = \$1 AND conversation_id = \$4`).WithArgs(testUserID, testFilters, 2, "c1").
			WillReturnRows(investigationRows())
		res, err := s.ListInvestigations(t.Context(), &assistantv1beta1.ListInvestigationsRequest{ConversationId: "c1"})
		require.NoError(t, err)
		assert.Empty(t, res.Investigations)
	})

	t.Run("NotFound", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations"`).WillReturnRows(investigationRows())
		tests.AssertGRPCError(t, status.New(codes.NotFound, "Investigation not found."), investigationCalls(s)["Get"](t.Context()))
	})

	t.Run("SimilarNotFound", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations"`).WillReturnRows(investigationRows())
		tests.AssertGRPCError(t, status.New(codes.NotFound, "Investigation not found."), investigationCalls(s)["Similar"](t.Context()))
	})
}

func TestUpdateInvestigation(t *testing.T) {
	t.Parallel()

	expectInvestigation := func(sqlMock sqlmock.Sqlmock, investigation *models.AssistantInvestigation) {
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations" WHERE id = \$1 AND user_id = \$2 FOR UPDATE`).WithArgs("i1", testUserID).
			WillReturnRows(investigationRows(investigation))
	}
	newService := func(t *testing.T, investigation *models.AssistantInvestigation) (*Service, sqlmock.Sqlmock) {
		t.Helper()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		expectInvestigation(sqlMock, investigation)
		return s, sqlMock
	}
	newServiceWithChat := func(t *testing.T, investigation *models.AssistantInvestigation) (*Service, sqlmock.Sqlmock) {
		t.Helper()

		s, sqlMock := newAccessService(t)
		sqlMock.ExpectBegin()
		sqlMock.ExpectExec(`SELECT 1 FROM assistant_conversations .* FOR SHARE`).WithArgs("i1", testUserID).
			WillReturnResult(sqlmock.NewResult(0, 1))
		expectInvestigation(sqlMock, investigation)
		return s, sqlMock
	}

	t.Run("OtherPermissions", func(t *testing.T) {
		t.Parallel()

		investigation := newTestInvestigation(testUserID)
		investigation.AuthorRole = models.AssistantRoleViewer
		s, sqlMock := newService(t, investigation)
		sqlMock.ExpectExec(`UPDATE "assistant_investigations" SET`).
			WithArgs("Slow orders", "open", "s2", "r", "f", sqlmock.AnyArg(), "high", "c",
				"INC1", "https://tickets.example.com/1", false, false, sqlmock.AnyArg(), "i1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		sqlMock.ExpectCommit()

		res, err := s.UpdateInvestigation(t.Context(), &assistantv1beta1.UpdateInvestigationRequest{InvestigationId: "i1", Summary: new("s2")})
		require.NoError(t, err)
		assert.Equal(t, "s2", res.Investigation.Summary)
		assert.False(t, res.Investigation.Shared)
		assert.False(t, res.Investigation.Shareable)
	})

	t.Run("FromConversation", func(t *testing.T) {
		t.Parallel()

		for mixed, shared := range map[bool]bool{false: true, true: false} {
			s, sqlMock := newServiceWithChat(t, newTestInvestigation(testUserID))
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_conversations" .* FOR SHARE`).WithArgs("c1", testUserID).
				WillReturnRows(conversationRows(&models.AssistantConversation{
					ID: "c1", UserID: testUserID, UserFilters: testFilters, UserRole: models.AssistantRoleEditor, MixedAccess: mixed,
				}))
			sqlMock.ExpectExec(`UPDATE "assistant_investigations" SET`).
				WithArgs("Slow orders", "open", "s", "r", "f", []byte("[]"), "", "c2", `[{"snapshot":{"queryid":"A1"}}]`, pq.StringArray{"A1"},
					"INC1", "https://tickets.example.com/1", shared, testFilters, 2, shared, sqlmock.AnyArg(), "i1").
				WillReturnResult(sqlmock.NewResult(0, 1))
			sqlMock.ExpectCommit()

			res, err := s.UpdateInvestigation(t.Context(), &assistantv1beta1.UpdateInvestigationRequest{
				InvestigationId: "i1", FromConversation: true, Evidence: new(`[{"snapshot":{"queryid":"A1"}}]`),
				Timeline: &assistantv1beta1.Timeline{}, Confidence: new(""), ConfidenceReason: new("c2"),
			})
			require.NoError(t, err)
			assert.Empty(t, res.Investigation.Timeline)
			assert.Empty(t, res.Investigation.Confidence)
			assert.Equal(t, "c2", res.Investigation.ConfidenceReason)
			assert.Equal(t, shared, res.Investigation.Shared)
			assert.Equal(t, shared, res.Investigation.Shareable)
		}
	})

	t.Run("Ticket", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newService(t, newTestInvestigation(testUserID))
		sqlMock.ExpectExec(`UPDATE "assistant_investigations" SET`).
			WithArgs("Slow orders", "open", "s", "r", "f", sqlmock.AnyArg(), "high", "c",
				"INC2", "https://tickets.example.com/2", true, true, sqlmock.AnyArg(), "i1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		sqlMock.ExpectCommit()

		res, err := s.UpdateInvestigation(t.Context(), &assistantv1beta1.UpdateInvestigationRequest{
			InvestigationId: "i1", TicketId: new("INC2\x00"), TicketUrl: new("https://tickets.example.com/2\x00"),
		})
		require.NoError(t, err)
		assert.Equal(t, "INC2", res.Investigation.TicketId)
		assert.Equal(t, "https://tickets.example.com/2", res.Investigation.TicketUrl)
	})

	t.Run("InvalidTicket", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newService(t, newTestInvestigation(testUserID))
		sqlMock.ExpectRollback()

		_, err := s.UpdateInvestigation(t.Context(), &assistantv1beta1.UpdateInvestigationRequest{InvestigationId: "i1", TicketUrl: new("INC2")})
		tests.AssertGRPCError(t,
			status.New(codes.InvalidArgument, "Invalid argument: the address of the ticket must be an http or https URL."), err)
	})

	t.Run("ChatGone", func(t *testing.T) {
		t.Parallel()

		investigation := newTestInvestigation(testUserID)
		investigation.ConversationID = nil
		s, sqlMock := newServiceWithChat(t, investigation)
		sqlMock.ExpectRollback()

		_, err := s.UpdateInvestigation(t.Context(), &assistantv1beta1.UpdateInvestigationRequest{InvestigationId: "i1", FromConversation: true})
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "This investigation has no saved chat to take newer answers from."), err)
	})

	t.Run("NotShareable", func(t *testing.T) {
		t.Parallel()

		for conversationID, want := range map[*string]*status.Status{new("c1"): errNotShareable, nil: errNoSavedChat} {
			investigation := newTestInvestigation(testUserID)
			investigation.Shared, investigation.Shareable, investigation.ConversationID = false, false, conversationID
			s, sqlMock := newService(t, investigation)
			sqlMock.ExpectRollback()

			tests.AssertGRPCError(t, want, investigationCalls(s)["Update"](t.Context()))
		}
	})
}

func TestDeleteInvestigation(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		userID int
		want   *status.Status
	}{
		"Own":    {testUserID, nil},
		"Shared": {testUserID + 1, status.New(codes.NotFound, "Investigation not found.")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newAccessService(t)
			sqlMock.ExpectBegin()
			sqlMock.ExpectQuery(`SELECT .* FROM "assistant_investigations" .* FOR UPDATE`).WithArgs(testUserID, testFilters, 2, "i1").
				WillReturnRows(investigationRows(newTestInvestigation(tt.userID)))
			if tt.want != nil {
				sqlMock.ExpectRollback()
				tests.AssertGRPCError(t, tt.want, investigationCalls(s)["Delete"](t.Context()))
				return
			}
			sqlMock.ExpectExec(`DELETE FROM "assistant_investigations" WHERE "id" = \$1`).WithArgs("i1").WillReturnResult(sqlmock.NewResult(0, 1))
			sqlMock.ExpectCommit()
			require.NoError(t, investigationCalls(s)["Delete"](t.Context()))
		})
	}
}

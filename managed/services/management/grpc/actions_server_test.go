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

package grpc

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	actionsv1 "github.com/percona/pmm/api/actions/v1"
	"github.com/percona/pmm/managed/utils/tests"
)

func newTestActionsServer(t *testing.T, gc grafanaClient) (actionsv1.ActionsServiceServer, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, sqlMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		sqlMock.ExpectClose()
		require.NoError(t, sqlDB.Close())
		require.NoError(t, sqlMock.ExpectationsWereMet())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	return NewActionsServer(nil, db, gc), sqlMock
}

func TestStartServiceActionRole(t *testing.T) {
	t.Parallel()

	// An empty service ID fails right after the role check, before any query.
	ptSummaries := map[string]*actionsv1.StartServiceActionRequest{
		"pt-mysql-summary": {Action: &actionsv1.StartServiceActionRequest_PtMysqlSummary{
			PtMysqlSummary: &actionsv1.StartPTMySQLSummaryActionParams{},
		}},
		"pt-mongodb-summary": {Action: &actionsv1.StartServiceActionRequest_PtMongodbSummary{
			PtMongodbSummary: &actionsv1.StartPTMongoDBSummaryActionParams{},
		}},
		"pt-pg-summary": {Action: &actionsv1.StartServiceActionRequest_PtPostgresSummary{
			PtPostgresSummary: &actionsv1.StartPTPgSummaryActionParams{},
		}},
	}

	for name, req := range ptSummaries {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			t.Run("Viewer", func(t *testing.T) {
				t.Parallel()

				gc := newMockGrafanaClient(t)
				gc.On("IsEditor", mock.Anything).Return(false, nil).Once()
				s, _ := newTestActionsServer(t, gc)

				_, err := s.StartServiceAction(t.Context(), req)
				tests.AssertGRPCError(t, status.New(codes.PermissionDenied, "Access denied"), err)
			})

			t.Run("Editor", func(t *testing.T) {
				t.Parallel()

				gc := newMockGrafanaClient(t)
				gc.On("IsEditor", mock.Anything).Return(true, nil).Once()
				s, _ := newTestActionsServer(t, gc)

				_, err := s.StartServiceAction(t.Context(), req)
				tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Empty Service ID."), err)
			})

			t.Run("GrafanaError", func(t *testing.T) {
				t.Parallel()

				gc := newMockGrafanaClient(t)
				gc.On("IsEditor", mock.Anything).Return(false, errors.New("grafana is down")).Once()
				s, _ := newTestActionsServer(t, gc)

				_, err := s.StartServiceAction(t.Context(), req)
				assert.EqualError(t, err, "failed to get the user's role: grafana is down")
			})
		})
	}

	t.Run("QAN actions skip the role check", func(t *testing.T) {
		t.Parallel()

		// No expectations: a call to IsEditor fails the test.
		gc := newMockGrafanaClient(t)
		s, sqlMock := newTestActionsServer(t, gc)
		sqlMock.ExpectBegin()
		sqlMock.ExpectRollback()

		_, err := s.StartServiceAction(t.Context(), &actionsv1.StartServiceActionRequest{
			Action: &actionsv1.StartServiceActionRequest_MysqlExplain{
				MysqlExplain: &actionsv1.StartMySQLExplainActionParams{},
			},
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Empty Service ID."), err)
	})
}

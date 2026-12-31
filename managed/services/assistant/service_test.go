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
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/tests"
)

const fakeKey = "fake-key-0123456789"

// newTestService returns a service with the given settings and the log of its messages.
func newTestService(t *testing.T, settings *models.AssistantSettings) (*Service, *mockGrafanaClient, *test.Hook) {
	t.Helper()

	gc := newMockGrafanaClient(t)
	s := New(nil, gc, nil)
	s.settings = func() (*models.AssistantSettings, error) { return settings, nil }
	s.addUsage = func(context.Context, *models.AssistantUsage) error { return nil }
	logger, hook := test.NewNullLogger()
	s.l = logger.WithField("component", "assistant")
	return s, gc, hook
}

func newTestSettings(baseURL string) *models.AssistantSettings {
	return &models.AssistantSettings{
		ID: 1, Enabled: true, BaseURL: baseURL, Model: "m1", ReasoningEffort: "low", APIKey: fakeKey,
		TicketURLTemplate: "https://example.com/{title}", DailyTokenLimit: 1000,
	}
}

func TestGetSettings(t *testing.T) {
	t.Parallel()

	all := &assistantv1beta1.Settings{
		Enabled: true, BaseUrl: "https://api.example.com/v1", Model: "m1", ReasoningEffort: "low", ApiKeySet: true,
		TicketUrlTemplate: "https://example.com/{title}", DailyTokenLimit: 1000, EnforceDailyTokenLimit: true,
	}
	limited := &assistantv1beta1.Settings{
		Enabled: true, Model: "m1", TicketUrlTemplate: "https://example.com/{title}", DailyTokenLimit: 1000, EnforceDailyTokenLimit: true,
	}
	for name, tt := range map[string]struct {
		user grafana.User
		want *assistantv1beta1.Settings
	}{
		"Admin":          {grafana.User{ID: 1, Role: "Admin"}, all},
		"GrafanaAdmin":   {grafana.User{ID: 1, Role: "GrafanaAdmin"}, all},
		"ServiceAccount": {grafana.User{Role: "Admin"}, all},
		"Editor":         {grafana.User{ID: 1, Role: "Editor"}, limited},
		"UnknownRole":    {grafana.User{ID: 1, Role: "Owner"}, limited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			settings := newTestSettings("https://api.example.com/v1")
			settings.EnforceDailyTokenLimit = true
			s, gc, _ := newTestService(t, settings)
			gc.On("GetUser", mock.Anything).Return(tt.user, nil).Once()

			res, err := s.GetSettings(t.Context(), &assistantv1beta1.GetSettingsRequest{})
			require.NoError(t, err)
			assert.Equal(t, tt.want, res.Settings)
		})
	}

	t.Run("GrafanaError", func(t *testing.T) {
		t.Parallel()

		s, gc, _ := newTestService(t, newTestSettings("https://api.example.com/v1"))
		gc.On("GetUser", mock.Anything).Return(grafana.User{}, errors.New("grafana is down")).Once()

		_, err := s.GetSettings(t.Context(), &assistantv1beta1.GetSettingsRequest{})
		tests.AssertGRPCError(t, status.New(codes.Internal, "Failed to get the user's role"), err)
	})
}

func TestChangeSettings(t *testing.T) {
	t.Parallel()

	cipher, err := encryption.LoadOrCreateCipher(encryption.NewFileKeyProvider(filepath.Join(t.TempDir(), "encryption.key")))
	require.NoError(t, err)
	encryption.SetDefaultCipher(cipher)

	newService := func(t *testing.T) (*Service, sqlmock.Sqlmock) {
		t.Helper()

		sqlDB, sqlMock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			assert.NoError(t, sqlMock.ExpectationsWereMet())
			sqlDB.Close()
		})
		sqlMock.ExpectBegin()
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_settings" WHERE id = \$1 FOR UPDATE`).WithArgs(1).
			WillReturnRows(sqlmock.NewRows(models.AssistantSettingsTable.Columns()).
				AddRow(1, false, "http://localhost:11434/v1", "m1", "", "", "", 0, false))
		return New(reform.NewDB(sqlDB, postgresql.Dialect, nil), newMockGrafanaClient(t), nil), sqlMock
	}

	t.Run("Normal", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newService(t)
		sqlMock.ExpectExec(regexp.QuoteMeta(`UPDATE "assistant_settings" SET`)).
			WithArgs(true, "http://localhost:11434/v1", "m2", "high", "", "https://example.com/{title}", 1000, true, 1).
			WillReturnResult(sqlmock.NewResult(0, 1))
		sqlMock.ExpectCommit()

		res, err := s.ChangeSettings(t.Context(), &assistantv1beta1.ChangeSettingsRequest{
			Enabled: new(true), Model: new("m2"), ReasoningEffort: new("high"),
			TicketUrlTemplate: new("https://example.com/{title}"), DailyTokenLimit: new(int64(1000)), EnforceDailyTokenLimit: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, &assistantv1beta1.Settings{
			Enabled: true, BaseUrl: "http://localhost:11434/v1", Model: "m2", ReasoningEffort: "high",
			TicketUrlTemplate: "https://example.com/{title}", DailyTokenLimit: 1000, EnforceDailyTokenLimit: true,
		}, res.Settings)
	})

	t.Run("Invalid", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newService(t)
		sqlMock.ExpectRollback()

		_, err := s.ChangeSettings(t.Context(), &assistantv1beta1.ChangeSettingsRequest{BaseUrl: new("localhost")})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Invalid argument: the base URL must be an http or https URL."), err)
	})
}

func TestTestConnection(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		handler http.HandlerFunc
		want    *assistantv1beta1.TestConnectionResponse
	}{
		"Answer": {
			streamOf(": keep-alive\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"),
			&assistantv1beta1.TestConnectionResponse{Ok: true},
		},
		"ErrorInStream": {
			streamOf("data: {\"error\":{\"message\":\"no tools for " + fakeKey + "\"}}\n\n"),
			&assistantv1beta1.TestConnectionResponse{Reason: "The model provider answered: no tools for [key]"},
		},
		"EmptyStream": {
			streamOf(""),
			&assistantv1beta1.TestConnectionResponse{Reason: "The model provider sent an empty answer."},
		},
		"RefusedKey": {
			func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusUnauthorized) },
			&assistantv1beta1.TestConnectionResponse{Reason: "The model provider refused the key."},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			provider := httptest.NewServer(tt.handler)
			t.Cleanup(provider.Close)
			settings := newTestSettings(provider.URL)
			// An administrator tests the settings before turning the assistant on.
			settings.Enabled = false
			s, gc, _ := newTestService(t, settings)
			gc.On("GetUser", mock.Anything).Return(grafana.User{ID: userID, Login: "alice", Role: "Admin"}, nil).Once()
			saved := recordUsage(t, s)

			res, err := s.TestConnection(t.Context(), &assistantv1beta1.TestConnectionRequest{})
			require.NoError(t, err)
			assert.Equal(t, tt.want, res)
			assertUsage(t, saved, models.AssistantUsage{RequestsWithoutCost: 1})
		})
	}

	t.Run("Unreachable", func(t *testing.T) {
		t.Parallel()

		provider := httptest.NewServer(http.NotFoundHandler())
		addr := provider.Listener.Addr().String()
		provider.Close()
		s, gc, _ := newTestService(t, newTestSettings("http://"+addr))
		gc.On("GetUser", mock.Anything).Return(grafana.User{ID: userID, Role: "Admin"}, nil).Once()

		res, err := s.TestConnection(t.Context(), &assistantv1beta1.TestConnectionRequest{})
		require.NoError(t, err)
		assert.False(t, res.Ok)
		assert.Equal(t, "Could not reach the model provider: dial tcp "+addr+": connect: connection refused.", res.Reason)
	})

	t.Run("NotConfigured", func(t *testing.T) {
		t.Parallel()

		s, _, _ := newTestService(t, &models.AssistantSettings{ID: 1})
		res, err := s.TestConnection(t.Context(), &assistantv1beta1.TestConnectionRequest{})
		require.NoError(t, err)
		assert.Equal(t, &assistantv1beta1.TestConnectionResponse{Reason: "Set a base URL and a model first."}, res)
	})
}

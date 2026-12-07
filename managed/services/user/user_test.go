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

package user

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/api/common"
	userv1 "github.com/percona/pmm/api/user/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/managed/utils/tests"
	"github.com/percona/pmm/utils/logger"
)

type mockGrafanaClient struct {
	mock.Mock
}

func (m *mockGrafanaClient) GetUserID(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

func TestSnoozeUpdate(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)

	defer func() {
		require.NoError(t, sqlDB.Close())
	}()

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	ctx := logger.Set(t.Context(), t.Name())
	userID := 123

	setup := func(t *testing.T) (*Service, *mockGrafanaClient, func()) {
		t.Helper()

		mockClient := &mockGrafanaClient{}
		mockClient.Test(t)
		mockClient.On("GetUserID", ctx).Return(userID, nil)

		service := NewUserService(db, mockClient)

		cleanup := func() {
			// Clean up any test data
			_, err := db.Exec("DELETE FROM user_flags WHERE id = $1", userID)
			require.NoError(t, err)
		}

		return service, mockClient, cleanup
	}

	t.Run("user info returns snooze information", func(t *testing.T) {
		service, _, cleanup := setup(t)
		defer cleanup()

		resp, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)
		require.NotNil(t, resp)

		assert.Empty(t, resp.SnoozedPmmVersion)
		assert.Nil(t, resp.SnoozedAt)
		assert.Equal(t, uint32(0), resp.SnoozeCount)
	})

	t.Run("user info support snooze", func(t *testing.T) {
		service, _, cleanup := setup(t)
		defer cleanup()

		_, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)

		resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
			SnoozedPmmVersion: new("1.0.0"),
		})

		require.NoError(t, err)
		require.NotNil(t, resp)

		assert.Equal(t, "1.0.0", resp.SnoozedPmmVersion)
		assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
		assert.Equal(t, uint32(1), resp.SnoozeCount)
	})

	t.Run("user info supports incrementing snooze count", func(t *testing.T) {
		service, _, cleanup := setup(t)
		defer cleanup()

		_, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)

		for i := range 3 {
			resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
				SnoozedPmmVersion: new("1.0.0"),
			})

			require.NoError(t, err)
			require.NotNil(t, resp)

			assert.Equal(t, "1.0.0", resp.SnoozedPmmVersion)
			assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
			assert.Equal(t, uint32(i+1), resp.SnoozeCount)
		}
	})

	t.Run("user info resets counts on version change", func(t *testing.T) {
		service, _, cleanup := setup(t)
		defer cleanup()

		_, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)

		resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
			SnoozedPmmVersion: new("1.0.0"),
		})

		require.NoError(t, err)
		require.NotNil(t, resp)

		assert.Equal(t, "1.0.0", resp.SnoozedPmmVersion)
		assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
		assert.Equal(t, uint32(1), resp.SnoozeCount)

		resp, err = service.UpdateUser(ctx, &userv1.UpdateUserRequest{
			SnoozedPmmVersion: new("2.0.0"),
		})

		require.NoError(t, err)
		require.NotNil(t, resp)

		assert.Equal(t, "2.0.0", resp.SnoozedPmmVersion)
		assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
		assert.Equal(t, uint32(1), resp.SnoozeCount)
	})

	t.Run("snooze the same update to increase snooze count", func(t *testing.T) {
		service, mockClient, cleanup := setup(t)
		defer cleanup()

		// Create a user with existing snooze data
		userInfo, err := models.GetOrCreateUser(db.Querier, userID)
		require.NoError(t, err)

		// Set up existing snooze data
		params := &models.UpdateUserParams{
			UserID:            userInfo.ID,
			SnoozedPMMVersion: new("1.0.0"),
			SnoozedAt:         new(time.Now().Add(-1 * time.Hour)),
			SnoozeCount:       new(2),
		}
		userInfo, err = models.UpdateUser(db.Querier, params)
		require.NoError(t, err)

		// Verify initial state
		assert.Equal(t, "1.0.0", userInfo.SnoozedPMMVersion)
		assert.Equal(t, 2, userInfo.SnoozeCount)

		// Subsequent snooze with same version
		req := &userv1.UpdateUserRequest{
			SnoozedPmmVersion: new("1.0.0"),
		}

		resp, err := service.UpdateUser(ctx, req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		// Verify the response - count should be incremented
		assert.Equal(t, "1.0.0", resp.SnoozedPmmVersion)
		assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
		assert.Equal(t, uint32(3), resp.SnoozeCount)

		// Verify the database was updated
		updatedUser, err := models.FindUser(db.Querier, userID)
		require.NoError(t, err)
		assert.Equal(t, "1.0.0", updatedUser.SnoozedPMMVersion)
		assert.WithinDuration(t, time.Now(), *updatedUser.SnoozedAt, 1*time.Second)
		assert.Equal(t, 3, updatedUser.SnoozeCount)

		mockClient.AssertExpectations(t)
	})

	t.Run("resets snooze count when called with different version", func(t *testing.T) {
		service, mockClient, cleanup := setup(t)
		defer cleanup()

		// Create a user with existing snooze data for different version
		userInfo, err := models.GetOrCreateUser(db.Querier, userID)
		require.NoError(t, err)

		// Set up existing snooze data for version 1.0.0
		params := &models.UpdateUserParams{
			UserID:            userInfo.ID,
			SnoozedPMMVersion: new("1.0.0"),
			SnoozedAt:         new(time.Now().Add(-1 * time.Hour)),
			SnoozeCount:       new(5),
		}
		userInfo, err = models.UpdateUser(db.Querier, params)
		require.NoError(t, err)

		// Verify initial state
		assert.Equal(t, "1.0.0", userInfo.SnoozedPMMVersion)
		assert.Equal(t, 5, userInfo.SnoozeCount)

		// Snooze with different version
		req := &userv1.UpdateUserRequest{
			SnoozedPmmVersion: new("2.0.0"),
		}

		resp, err := service.UpdateUser(ctx, req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		// Verify the response - version changed and count reset to 1
		assert.Equal(t, "2.0.0", resp.SnoozedPmmVersion)
		assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
		assert.Equal(t, uint32(1), resp.SnoozeCount)

		// Verify the database was updated
		updatedUser, err := models.FindUser(db.Querier, userID)
		require.NoError(t, err)

		assert.Equal(t, "2.0.0", updatedUser.SnoozedPMMVersion)
		assert.WithinDuration(t, time.Now(), *updatedUser.SnoozedAt, 1*time.Second)
		assert.Equal(t, 1, updatedUser.SnoozeCount)

		mockClient.AssertExpectations(t)
	})

	t.Run("multiple subsequent snoozes with same version", func(t *testing.T) {
		service, mockClient, cleanup := setup(t)
		defer cleanup()

		// Create a user
		_, err := models.GetOrCreateUser(db.Querier, userID)
		require.NoError(t, err)

		// Perform multiple snoozes with the same version
		version := "1.5.0"
		for i := 1; i <= 3; i++ {
			req := &userv1.UpdateUserRequest{
				SnoozedPmmVersion: new(version),
			}

			resp, err := service.UpdateUser(ctx, req)
			require.NoError(t, err)
			require.NotNil(t, resp)

			// Verify the response
			assert.Equal(t, version, resp.SnoozedPmmVersion)
			assert.WithinDuration(t, time.Now(), resp.SnoozedAt.AsTime(), 1*time.Second)
			assert.Equal(t, uint32(i), resp.SnoozeCount)
		}

		// Verify final state in database
		updatedUser, err := models.FindUser(db.Querier, userID)
		require.NoError(t, err)
		assert.Equal(t, version, updatedUser.SnoozedPMMVersion)
		assert.Equal(t, 3, updatedUser.SnoozeCount)

		mockClient.AssertExpectations(t)
	})
}

func TestStarredDashboardsOrder(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	ctx := logger.Set(t.Context(), t.Name())
	userID := 123

	setup := func(t *testing.T) *Service {
		t.Helper()

		mockClient := &mockGrafanaClient{}
		mockClient.Test(t)
		mockClient.On("GetUserID", ctx).Return(userID, nil)

		service := NewUserService(db, mockClient)
		_, err := service.GetUser(ctx, &userv1.GetUserRequest{})
		require.NoError(t, err)

		t.Cleanup(func() {
			_, err := db.Exec("DELETE FROM user_flags WHERE id = $1", userID)
			require.NoError(t, err)
		})

		return service
	}

	saveOrder := func(t *testing.T, service *Service, uids ...string) *userv1.UpdateUserResponse {
		t.Helper()

		resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
			StarredDashboardsOrder: &common.StringArray{Values: uids},
		})
		require.NoError(t, err)

		return resp
	}

	t.Run("is empty until saved", func(t *testing.T) {
		service := setup(t)

		resp, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)
		assert.Empty(t, resp.StarredDashboardsOrder)
	})

	t.Run("returns the saved order", func(t *testing.T) {
		service := setup(t)

		saved := saveOrder(t, service, "pmm-home", "mysql-instance-overview")
		resp, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-home", "mysql-instance-overview"}, saved.StarredDashboardsOrder)
		assert.Equal(t, []string{"pmm-home", "mysql-instance-overview"}, resp.StarredDashboardsOrder)
	})

	t.Run("keeps the order when other fields change", func(t *testing.T) {
		service := setup(t)
		saveOrder(t, service, "pmm-home", "mysql-instance-overview")

		resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
			ProductTourCompleted: new(true),
		})

		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-home", "mysql-instance-overview"}, resp.StarredDashboardsOrder)
	})

	t.Run("clears the order with an empty list", func(t *testing.T) {
		service := setup(t)
		require.Equal(t, []string{"pmm-home"}, saveOrder(t, service, "pmm-home").StarredDashboardsOrder)

		saved := saveOrder(t, service)
		resp, err := service.GetUser(ctx, &userv1.GetUserRequest{})

		require.NoError(t, err)
		assert.Empty(t, saved.StarredDashboardsOrder)
		assert.Empty(t, resp.StarredDashboardsOrder)
	})

	t.Run("accepts 1000 dashboards with 40-character UIDs", func(t *testing.T) {
		service := setup(t)
		uids := make([]string, maxStarredDashboards)
		for i := range uids {
			uids[i] = fmt.Sprintf("%040d", i)
		}

		resp := saveOrder(t, service, uids...)

		assert.Equal(t, uids, resp.StarredDashboardsOrder)
	})

	t.Run("rejects an invalid order before asking Grafana for the user", func(t *testing.T) {
		tooMany := make([]string, maxStarredDashboards+1)
		for i := range tooMany {
			tooMany[i] = fmt.Sprintf("dashboard-%d", i)
		}

		for name, tc := range map[string]struct {
			uids    []string
			message string
		}{
			"too many dashboards": {
				uids:    tooMany,
				message: "Too many starred dashboards: 1001, the maximum is 1000",
			},
			"an empty UID": {
				uids:    []string{"pmm-home", ""},
				message: "Empty dashboard UID in the starred dashboards order",
			},
			"a UID over 40 characters": {
				uids:    []string{strings.Repeat("a", maxDashboardUIDLength+1)},
				message: "Dashboard UID longer than 40 characters in the starred dashboards order",
			},
			"a UID listed twice": {
				uids:    []string{"pmm-home", "mysql-instance-overview", "pmm-home"},
				message: "Dashboard UID 'pmm-home' appears twice in the starred dashboards order",
			},
		} {
			t.Run(name, func(t *testing.T) {
				mockClient := &mockGrafanaClient{}
				mockClient.Test(t)
				service := NewUserService(db, mockClient)

				resp, err := service.UpdateUser(ctx, &userv1.UpdateUserRequest{
					StarredDashboardsOrder: &common.StringArray{Values: tc.uids},
				})

				tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tc.message), err)
				assert.Nil(t, resp)
				mockClient.AssertNotCalled(t, "GetUserID", ctx)
			})
		}
	})
}

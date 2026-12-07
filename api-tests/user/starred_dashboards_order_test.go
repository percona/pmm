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
	"net/url"
	"testing"

	"github.com/grafana/grafana-openapi-client-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	userClient "github.com/percona/pmm/api/user/v1/json/client"
	userService "github.com/percona/pmm/api/user/v1/json/client/user_service"
)

// newViewerClient creates a Grafana user, who gets the Viewer role, and returns a user API client signed in as them.
func newViewerClient(t *testing.T, name string) *userClient.PMMUserAPI {
	t.Helper()

	gClient := pmmapitests.GetGrafanaClient(t)
	login := pmmapitests.TestString(t, name)
	password := pmmapitests.TestString(t, "password")
	created, err := gClient.AdminUsers.AdminCreateUser(&models.AdminCreateUserForm{
		Name:     login,
		Login:    login,
		Password: models.Password(password),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = gClient.AdminUsers.AdminDeleteUser(created.Payload.ID)
	})

	userURL := *pmmapitests.BaseURL
	userURL.User = url.UserPassword(login, password)
	client := userClient.New(pmmapitests.Transport(&userURL, pmmapitests.ServerInsecureTLS), nil)

	// The first read creates the user's PMM entry, which an update needs.
	_, err = client.UserService.GetUser(nil)
	require.NoError(t, err)

	return client
}

func saveStarredDashboardsOrder(client *userClient.PMMUserAPI, uids ...string) (*userService.UpdateUserOK, error) {
	return client.UserService.UpdateUser(&userService.UpdateUserParams{
		Body: userService.UpdateUserBody{
			StarredDashboardsOrder: &userService.UpdateUserParamsBodyStarredDashboardsOrder{Values: uids},
		},
	})
}

func TestStarredDashboardsOrder(t *testing.T) {
	// Transport sets a package-level logger, so the clients are built before the parallel phase.
	viewer := newViewerClient(t, "viewer")
	other := newViewerClient(t, "other")
	keepingViewer := newViewerClient(t, "keeping-viewer")
	clearingViewer := newViewerClient(t, "clearing-viewer")
	rejectedViewer := newViewerClient(t, "rejected-viewer")

	t.Parallel()

	t.Run("saves the order for the signed-in user only", func(t *testing.T) {
		t.Parallel()

		saved, err := saveStarredDashboardsOrder(viewer, "pmm-home", "mysql-instance-overview")
		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-home", "mysql-instance-overview"}, saved.Payload.StarredDashboardsOrder)

		res, err := viewer.UserService.GetUser(nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-home", "mysql-instance-overview"}, res.Payload.StarredDashboardsOrder)

		res, err = other.UserService.GetUser(nil)
		require.NoError(t, err)
		assert.Empty(t, res.Payload.StarredDashboardsOrder)
	})

	t.Run("keeps the order when another field changes", func(t *testing.T) {
		t.Parallel()

		_, err := saveStarredDashboardsOrder(keepingViewer, "pmm-home")
		require.NoError(t, err)

		res, err := keepingViewer.UserService.UpdateUser(&userService.UpdateUserParams{
			Body: userService.UpdateUserBody{ProductTourCompleted: new(true)},
		})

		require.NoError(t, err)
		assert.Equal(t, []string{"pmm-home"}, res.Payload.StarredDashboardsOrder)
	})

	t.Run("clears the order with an empty list", func(t *testing.T) {
		t.Parallel()

		saved, err := saveStarredDashboardsOrder(clearingViewer, "pmm-home")
		require.NoError(t, err)
		require.Equal(t, []string{"pmm-home"}, saved.Payload.StarredDashboardsOrder)

		res, err := saveStarredDashboardsOrder(clearingViewer)

		require.NoError(t, err)
		assert.Empty(t, res.Payload.StarredDashboardsOrder)
	})

	t.Run("rejects a dashboard listed twice", func(t *testing.T) {
		t.Parallel()

		_, err := saveStarredDashboardsOrder(rejectedViewer, "pmm-home", "pmm-home")

		pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Dashboard UID 'pmm-home' appears twice in the starred dashboards order")
	})
}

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

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	server "github.com/percona/pmm/api/server/v1/json/client/server_service"
	stringsgen "github.com/percona/pmm/utils/strings"
)

const (
	pmmServiceTokenName   = "pmm-agent-service-token"
	pmmServiceAccountName = "pmm-agent-service-account"
	userPassword          = "Basic-auth-password-1"
)

func TestAuth(t *testing.T) {
	t.Parallel()

	t.Run("AuthErrors", func(t *testing.T) {
		t.Parallel()

		for user, code := range map[*url.Userinfo]int{
			nil:                              401,
			url.UserPassword("bad", "wrong"): 401,
		} {
			t.Run(fmt.Sprintf("%s/%d", user, code), func(t *testing.T) {
				t.Parallel()

				// copy BaseURL and replace auth
				baseURL, err := url.Parse(pmmapitests.BaseURL.String())
				require.NoError(t, err)
				baseURL.User = user

				uri := baseURL.ResolveReference(&url.URL{
					Path: "v1/server/version",
				})
				t.Logf("URI: %s", uri)

				req, _ := http.NewRequestWithContext(pmmapitests.Context, http.MethodGet, uri.String(), nil)
				resp, err := pmmapitests.HTTPClient.Do(req)
				require.NoError(t, err)
				t.Cleanup(func() {
					assert.NoError(t, resp.Body.Close())
				})

				b, err := httputil.DumpResponse(resp, true)
				require.NoError(t, err)
				assert.Equal(t, code, resp.StatusCode, "response:\n%s", b)
				require.False(t, bytes.Contains(b, []byte(`<html>`)), "response:\n%s", b)
			})
		}
	})

	t.Run("NormalErrors", func(t *testing.T) {
		t.Parallel()

		for grpcCode, httpCode := range map[codes.Code]int{
			codes.Unauthenticated:  401,
			codes.PermissionDenied: 403,
		} {
			t.Run(fmt.Sprintf("%s/%d", grpcCode, httpCode), func(t *testing.T) {
				t.Parallel()

				res, err := serverClient.Default.ServerService.Version(&server.VersionParams{
					Dummy:   new(fmt.Sprintf("grpccode-%d", grpcCode)),
					Context: pmmapitests.Context,
				})
				assert.Empty(t, res)
				pmmapitests.AssertAPIErrorf(t, err, httpCode, grpcCode, "gRPC code %d (%s)", grpcCode, grpcCode)
			})
		}
	})
}

func TestSwagger(t *testing.T) {
	t.Parallel()
	for _, path := range []string{
		"swagger",
		"swagger/",
		"swagger.json",
		"swagger/swagger.json",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			t.Run("NoAuth", func(t *testing.T) {
				t.Parallel()

				// make a BaseURL without authentication
				baseURL, err := url.Parse(pmmapitests.BaseURL.String())
				require.NoError(t, err)
				baseURL.User = nil

				uri := baseURL.ResolveReference(&url.URL{
					Path: path,
				})
				t.Logf("URI: %s", uri)
				req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodGet, uri.String(), nil)
				require.NoError(t, err)

				resp, err := pmmapitests.HTTPClient.Do(req)
				require.NoError(t, err)
				t.Cleanup(func() {
					assert.NoError(t, resp.Body.Close())
				})

				assert.Equal(t, 401, resp.StatusCode)
			})

			t.Run("Auth", func(t *testing.T) {
				t.Parallel()

				// Create a client that preserves credentials during redirects
				client := &http.Client{
					Transport: pmmapitests.HTTPClient.Transport,
					CheckRedirect: func(req *http.Request, via []*http.Request) error {
						// Copy authentication from original request
						if len(via) > 0 && via[0].URL.User != nil {
							req.URL.User = via[0].URL.User
						}
						return nil
					},
				}

				uri := pmmapitests.BaseURL.ResolveReference(&url.URL{
					Path: path,
				})
				t.Logf("URI: %s", uri)
				req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodGet, uri.String(), nil)
				require.NoError(t, err)

				resp, err := client.Do(req)
				require.NoError(t, err)
				t.Cleanup(func() {
					assert.NoError(t, resp.Body.Close())
				})

				assert.Equal(t, 200, resp.StatusCode)
			})
		})
	}
}

func doRequest(tb testing.TB, client *http.Client, req *http.Request) (*http.Response, []byte) {
	tb.Helper()
	resp, err := client.Do(req)
	require.NoError(tb, err)

	tb.Cleanup(func() {
		assert.NoError(tb, resp.Body.Close())
	})

	b, err := io.ReadAll(resp.Body)
	require.NoError(tb, err)

	return resp, b
}

func TestBasicAuthPermissions(t *testing.T) {
	t.Parallel()

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	none := "none-" + ts
	viewer := "viewer-" + ts
	editor := "editor-" + ts
	admin := "admin-" + ts

	noneID := createUser(t, none)
	t.Cleanup(func() { deleteUser(t, noneID) })

	viewerID := createUserWithRole(t, viewer, "Viewer")
	t.Cleanup(func() { deleteUser(t, viewerID) })

	editorID := createUserWithRole(t, editor, "Editor")
	t.Cleanup(func() { deleteUser(t, editorID) })

	adminID := createUserWithRole(t, admin, "Admin")
	t.Cleanup(func() { deleteUser(t, adminID) })

	type userCase struct {
		userType   string
		login      string
		statusCode int
	}

	tests := []struct {
		name     string
		url      string
		method   string
		body     string
		userCase []userCase
	}{
		{name: "settings", url: "/v1/server/settings", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 200},
		}},
		{name: "advisor runs", url: "/v1/advisors/runs", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 200},
			{userType: "admin", login: admin, statusCode: 200},
		}},
		{name: "advisor checks", url: "/v1/advisors/checks", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 200},
			{userType: "admin", login: admin, statusCode: 200},
		}},
		// without a technology the request fails validation after passing auth
		{name: "advisor check test targets", url: "/v1/advisors/checks:testTargets", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// only admins author checks; the check doesn't exist, so an admin's request fails after passing auth and deletes nothing
		{name: "advisor check delete", url: "/v1/advisors/checks/custom_auth_test_missing", method: "DELETE", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 404},
		}},
		// without recipients the request fails validation after passing auth, so no email is sent
		{name: "advisor test notification", url: "/v1/advisors/notifications:test", method: "POST", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// pt-summary needs editor; the node doesn't exist, so an editor's request fails after passing auth and runs nothing
		{name: "pt-summary", url: "/v1/actions:startNodeAction", method: "POST", body: `{"node_id":"pmm-auth-test-missing"}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 404},
			{userType: "admin", login: admin, statusCode: 404},
		}},
		// pt-mysql-summary needs editor; the service doesn't exist, so an editor's request fails after passing auth
		{name: "pt-mysql-summary", url: "/v1/actions:startServiceAction", method: "POST", body: `{"pt_mysql_summary":{"service_id":"pmm-auth-test-missing"}}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 404},
			{userType: "admin", login: admin, statusCode: 404},
		}},
		// QAN's actions need viewer, the role Grafana gives a new user; the service doesn't exist, so the request fails after passing auth
		{name: "show create table", url: "/v1/actions:startServiceAction", method: "POST", body: `{"mysql_show_create_table":{"service_id":"pmm-auth-test-missing","table_name":"t"}}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 404},
			{userType: "viewer", login: viewer, statusCode: 404},
			{userType: "editor", login: editor, statusCode: 404},
			{userType: "admin", login: admin, statusCode: 404},
		}},
		// the backup agent's operations need admin; with Operations off an admin's request fails after passing auth
		{name: "install pbm", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:installPbm", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "uninstall pbm", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:uninstallPbm", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "configure pbm", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:configurePbm", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// taking and deleting a backup need admin, and listing them viewer
		{name: "run backup", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:runBackup", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "list backups", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000/backups", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "get backup schedule", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000/backupSchedule", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "confirm backup deletions", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000/backupSchedule:confirmDeletions", method: "POST", body: `{"digest": "d"}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "resume backup schedules", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000/backupSchedule:resume", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "list scheduled backups", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000/scheduledBackups", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "delete backup", url: "/v1/om/backups/00000000-0000-0000-0000-000000000000", method: "DELETE", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// every role reads the backup policies, and only an admin changes them
		{name: "list backup policies", url: "/v1/om/backupPolicies", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "get backup policy", url: "/v1/om/backupPolicies/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "create backup policy", url: "/v1/om/backupPolicies", method: "POST", body: `{"name": "auth-test", "rules": [{"name": "daily", "cron": "0 2 * * *", "time_zone": "UTC", "type": "logical", "keep_last": 7}]}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "update backup policy", url: "/v1/om/backupPolicies/00000000-0000-0000-0000-000000000000", method: "PUT", body: `{"version": 1, "rules": [{"name": "daily", "cron": "0 2 * * *", "time_zone": "UTC", "type": "logical", "keep_last": 7}]}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "preview backup policy update", url: "/v1/om/backupPolicies/00000000-0000-0000-0000-000000000000:previewUpdate", method: "POST", body: `{"update": {"version": 1, "rules": [{"name": "daily", "cron": "0 2 * * *", "time_zone": "UTC", "type": "logical", "keep_last": 7}]}}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "delete backup policy", url: "/v1/om/backupPolicies/00000000-0000-0000-0000-000000000000", method: "DELETE", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "check restore", url: "/v1/om/backups/00000000-0000-0000-0000-000000000000:checkRestore", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// a restore check names users, databases and clients, so it is an admin read
		{name: "restore check", url: "/v1/om/restoreChecks/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// the risks of a backup name collections
		{name: "backup risks", url: "/v1/om/backupRisks/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// a restore replaces a cluster's data, and its record names databases and clients
		{name: "run restore", url: "/v1/om/backups/00000000-0000-0000-0000-000000000000:restore", method: "POST", body: `{"check_operation_id": "00000000-0000-0000-0000-000000000000"}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "get restore", url: "/v1/om/restores/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// what a restore left on a cluster is an admin's to undo
		{name: "allow writes", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:allowWrites", method: "POST", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "mark repaired", url: "/v1/om/clusters/00000000-0000-0000-0000-000000000000:markRepaired", method: "POST", body: `{"confirm_phrase": "REPAIRED"}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// the plan of a backup configuration change shows the storage, so it is an admin read
		{name: "backup configure plan", url: "/v1/om/backupConfigurePlans/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// the plan and the report of a release name the hosts that hold a storage key
		{name: "release plan", url: "/v1/om/releasePlans/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "release report", url: "/v1/om/releaseReports/00000000-0000-0000-0000-000000000000", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// the storage keys name the hosts that hold one
		{name: "storage keys", url: "/v1/om/storageKeys", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "confirm storage key replaced", url: "/v1/om/storageKeys/00000000-0000-0000-0000-000000000000:confirmReplaced", method: "POST", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		// Operations settings are a viewer read, and their admin-only values an admin read
		{name: "operations settings", url: "/v1/om/settings", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 400},
			{userType: "viewer", login: viewer, statusCode: 400},
			{userType: "editor", login: editor, statusCode: 400},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "operations admin settings", url: "/v1/om/adminSettings", method: "GET", userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
		{name: "operations backup storage", url: "/v1/om/settings/backupStorage", method: "PUT", body: `{}`, userCase: []userCase{
			{userType: "default", login: none, statusCode: 403},
			{userType: "viewer", login: viewer, statusCode: 403},
			{userType: "editor", login: editor, statusCode: 403},
			{userType: "admin", login: admin, statusCode: 400},
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			for _, user := range test.userCase {
				t.Run("Basic auth "+user.userType, func(t *testing.T) {
					t.Parallel()

					// make a BaseURL without authentication
					u, err := url.Parse(pmmapitests.BaseURL.String())
					require.NoError(t, err)
					u.User = url.UserPassword(user.login, userPassword)
					u.Path = test.url

					req, err := http.NewRequestWithContext(pmmapitests.Context, test.method, u.String(), strings.NewReader(test.body))
					require.NoError(t, err)
					if test.body != "" {
						req.Header.Set("Content-Type", "application/json")
					}

					resp, err := pmmapitests.HTTPClient.Do(req)
					require.NoError(t, err)
					t.Cleanup(func() {
						assert.NoError(t, resp.Body.Close())
					})

					assert.Equal(t, user.statusCode, resp.StatusCode)
				})
			}
		})
	}
}

func createUserWithRole(t *testing.T, login, role string) int {
	t.Helper()
	userID := createUser(t, login)
	setRole(t, userID, role)

	return userID
}

func deleteUser(t *testing.T, userID int) {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = "/graph/api/admin/users/" + strconv.Itoa(userID)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodDelete, u.String(), nil)
	require.NoError(t, err)

	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to delete user, status code: %d, response: %s", resp.StatusCode, b)
}

func createUser(t *testing.T, login string) int {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = "/graph/api/admin/users"

	// https://grafana.com/docs/http_api/admin/#global-users
	data, err := json.Marshal(map[string]string{
		"name":     login,
		"email":    login + "@percona.invalid",
		"login":    login,
		"password": userPassword,
	})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodPost, u.String(), bytes.NewReader(data))
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to create user, status code: %d, response: %s", resp.StatusCode, b)

	var m map[string]any
	err = json.Unmarshal(b, &m)
	require.NoError(t, err)

	return int(m["id"].(float64))
}

func setRole(t *testing.T, userID int, role string) {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = "/graph/api/org/users/" + strconv.Itoa(userID)

	// https://grafana.com/docs/http_api/org/#updates-the-given-user
	data, err := json.Marshal(map[string]string{
		"role": role,
	})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodPatch, u.String(), bytes.NewReader(data))
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to set role for user, response: %s", b)
}

func TestServiceAccountPermissions(t *testing.T) {
	t.Parallel()

	// service account role options: viewer, editor, admin
	// service token role options: editor, admin
	// basic auth format is skipped, endpoint /auth/serviceaccount (to get info about currently used token in request) requires Bearer authorization
	// service_token:token format could be used in pmm-agent and pmm-admin (its transformed into Bearer authorization)
	nodeName, err := stringsgen.GenerateRandomString(256)
	require.NoError(t, err)

	viewerNodeName := nodeName + "-viewer"
	viewerAccountID := createServiceAccountWithRole(t, "Viewer", viewerNodeName)
	viewerTokenID, viewerToken := createServiceToken(t, viewerAccountID, viewerNodeName)
	t.Cleanup(func() { deleteServiceAccount(t, viewerAccountID) })
	t.Cleanup(func() { deleteServiceToken(t, viewerAccountID, viewerTokenID) })

	editorNodeName := nodeName + "-editor"
	editorAccountID := createServiceAccountWithRole(t, "Editor", editorNodeName)
	editorTokenID, editorToken := createServiceToken(t, editorAccountID, editorNodeName)
	t.Cleanup(func() { deleteServiceAccount(t, editorAccountID) })
	t.Cleanup(func() { deleteServiceToken(t, editorAccountID, editorTokenID) })

	adminNodeName := nodeName + "-admin"
	adminAccountID := createServiceAccountWithRole(t, "Admin", adminNodeName)
	adminTokenID, adminToken := createServiceToken(t, adminAccountID, adminNodeName)
	t.Cleanup(func() { deleteServiceAccount(t, adminAccountID) })
	t.Cleanup(func() { deleteServiceToken(t, adminAccountID, adminTokenID) })

	type userCase struct {
		userType     string
		serviceToken string
		statusCode   int
	}

	tests := []struct {
		name     string
		url      string
		method   string
		body     string
		userCase []userCase
	}{
		{name: "settings", url: "/v1/server/settings", method: "GET", userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 403},
			{userType: "editor", serviceToken: editorToken, statusCode: 403},
			{userType: "admin", serviceToken: adminToken, statusCode: 200},
		}},
		{name: "advisor runs", url: "/v1/advisors/runs", method: "GET", userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 403},
			{userType: "editor", serviceToken: editorToken, statusCode: 200},
			{userType: "admin", serviceToken: adminToken, statusCode: 200},
		}},
		// without recipients the request fails validation after passing auth, so no email is sent
		{name: "advisor test notification", url: "/v1/advisors/notifications:test", method: "POST", userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 403},
			{userType: "editor", serviceToken: editorToken, statusCode: 400},
			{userType: "admin", serviceToken: adminToken, statusCode: 400},
		}},
		// pt-summary needs editor; the node doesn't exist, so an editor's request fails after passing auth and runs nothing
		{name: "pt-summary", url: "/v1/actions:startNodeAction", method: "POST", body: `{"node_id":"pmm-auth-test-missing"}`, userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 403},
			{userType: "editor", serviceToken: editorToken, statusCode: 404},
			{userType: "admin", serviceToken: adminToken, statusCode: 404},
		}},
		// pt-mysql-summary needs editor; the service doesn't exist, so an editor's request fails after passing auth
		{name: "pt-mysql-summary", url: "/v1/actions:startServiceAction", method: "POST", body: `{"pt_mysql_summary":{"service_id":"pmm-auth-test-missing"}}`, userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 403},
			{userType: "editor", serviceToken: editorToken, statusCode: 404},
			{userType: "admin", serviceToken: adminToken, statusCode: 404},
		}},
		// QAN's actions need viewer; the service doesn't exist, so the request fails after passing auth
		{name: "show create table", url: "/v1/actions:startServiceAction", method: "POST", body: `{"mysql_show_create_table":{"service_id":"pmm-auth-test-missing","table_name":"t"}}`, userCase: []userCase{
			{userType: "default", statusCode: 401},
			{userType: "viewer", serviceToken: viewerToken, statusCode: 404},
			{userType: "editor", serviceToken: editorToken, statusCode: 404},
			{userType: "admin", serviceToken: adminToken, statusCode: 404},
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			for _, user := range test.userCase {
				t.Run("Service Token auth "+user.userType, func(t *testing.T) {
					t.Parallel()

					// make a BaseURL without authentication
					u, err := url.Parse(pmmapitests.BaseURL.String())
					require.NoError(t, err)
					u.User = nil
					u.Path = test.url

					req, err := http.NewRequestWithContext(pmmapitests.Context, test.method, u.String(), strings.NewReader(test.body))
					require.NoError(t, err)
					if test.body != "" {
						req.Header.Set("Content-Type", "application/json")
					}

					req.Header.Set("Authorization", "Bearer "+user.serviceToken)

					resp, err := pmmapitests.HTTPClient.Do(req)
					require.NoError(t, err)
					t.Cleanup(func() {
						assert.NoError(t, resp.Body.Close())
					})

					assert.Equal(t, user.statusCode, resp.StatusCode)
				})

				t.Run("Basic auth with Service Token "+user.userType, func(t *testing.T) {
					t.Parallel()

					u, err := url.Parse(pmmapitests.BaseURL.String())
					require.NoError(t, err)
					u.User = url.UserPassword("service_token", user.serviceToken)
					u.Path = test.url

					req, err := http.NewRequestWithContext(pmmapitests.Context, test.method, u.String(), strings.NewReader(test.body))
					require.NoError(t, err)
					if test.body != "" {
						req.Header.Set("Content-Type", "application/json")
					}

					resp, err := pmmapitests.HTTPClient.Do(req)
					require.NoError(t, err)
					t.Cleanup(func() {
						assert.NoError(t, resp.Body.Close())
					})

					assert.Equal(t, user.statusCode, resp.StatusCode)
				})
			}
		})
	}
}

func createServiceAccountWithRole(t *testing.T, role, nodeName string) int {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = "/graph/api/serviceaccounts"

	name := fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName)
	data, err := json.Marshal(map[string]string{
		"name": name,
		"role": role,
	})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodPost, u.String(), bytes.NewReader(data))
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusCreated, resp.StatusCode, "failed to create Service account, status code: %d, response: %s", resp.StatusCode, b)

	var m map[string]any
	err = json.Unmarshal(b, &m)
	require.NoError(t, err)

	serviceAccountID := int(m["id"].(float64))
	u.Path = fmt.Sprintf("/graph/api/serviceaccounts/%d", serviceAccountID)
	data, err = json.Marshal(map[string]string{
		"orgId": "1",
	})
	require.NoError(t, err)

	req, err = http.NewRequestWithContext(pmmapitests.Context, http.MethodPatch, u.String(), bytes.NewReader(data))
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, b = doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to set orgId=1 to Service account, status code: %d, response: %s", resp.StatusCode, b)

	return serviceAccountID
}

func deleteServiceAccount(t *testing.T, serviceAccountID int) {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = fmt.Sprintf("/graph/api/serviceaccounts/%d", serviceAccountID)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodDelete, u.String(), nil)
	require.NoError(t, err)

	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to delete service account, status code: %d, response: %s", resp.StatusCode, b)
}

func createServiceToken(t *testing.T, serviceAccountID int, nodeName string) (int, string) {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = fmt.Sprintf("/graph/api/serviceaccounts/%d/tokens", serviceAccountID)

	name := fmt.Sprintf("%s-%s", pmmServiceTokenName, nodeName)
	data, err := json.Marshal(map[string]string{
		"name": name,
	})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodPost, u.String(), bytes.NewReader(data))
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to create Service account, status code: %d, response: %s", resp.StatusCode, b)

	var m map[string]any
	err = json.Unmarshal(b, &m)
	require.NoError(t, err)

	return int(m["id"].(float64)), m["key"].(string)
}

func deleteServiceToken(t *testing.T, serviceAccountID, serviceTokenID int) {
	t.Helper()
	u, err := url.Parse(pmmapitests.BaseURL.String())
	require.NoError(t, err)
	u.Path = fmt.Sprintf("/graph/api/serviceaccounts/%d/tokens/%d", serviceAccountID, serviceTokenID)

	req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodDelete, u.String(), nil)
	require.NoError(t, err)

	resp, b := doRequest(t, pmmapitests.HTTPClient, req) //nolint:bodyclose

	require.Equalf(t, http.StatusOK, resp.StatusCode, "failed to delete service token, status code: %d, response: %s", resp.StatusCode, b)
}

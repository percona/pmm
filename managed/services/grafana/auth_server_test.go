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

package grafana

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	serverv1 "github.com/percona/pmm/api/server/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/managed/utils/tests"
	"github.com/percona/pmm/utils/logger"
)

// The health-check routes are the only ones that must answer without credentials, and their
// paths live in the rules map above as hand-written strings. Nothing else ties those strings to
// the proto: grpc-gateway binds each route to an unexported pattern, so a renamed path compiles
// cleanly and the rule simply stops matching. The endpoint then falls through to admin, and
// HAProxy can no longer pick a backend anywhere in an HA cluster, silently.
//
// So read the google.api.http annotation back off the generated descriptor and require that the
// map still names the route the proto declares.
func TestHealthCheckRulesMatchTheProto(t *testing.T) {
	t.Parallel()

	service := serverv1.File_server_v1_server_proto.Services().ByName("ServerService")
	require.NotNil(t, service, "ServerService is missing from the descriptor")

	for _, method := range []string{"Readiness", "LeaderHealthCheck"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			m := service.Methods().ByName(protoreflect.Name(method))
			require.NotNil(t, m, "%s is missing from ServerService", method)

			// A descriptor that stopped carrying the annotation is itself the drift worth
			// catching, so this fails rather than skipping. The type assertion is not what
			// catches it: an absent message extension reads back as a typed nil, so it
			// always succeeds. The nil check is the one that fires.
			rule, _ := proto.GetExtension(m.Options(), annotations.E_Http).(*annotations.HttpRule)
			require.NotNil(t, rule, "%s has no google.api.http annotation", method)

			path := rule.GetGet()
			require.NotEmpty(t, path, "%s is no longer a GET route", method)

			got, found := rules[path]
			require.True(t, found, "%s serves %s, which the rules map does not name", method, path)
			assert.Equal(t, none, got, "%s must stay reachable without authentication", path)
		})
	}
}

func TestNextPrefix(t *testing.T) {
	for _, paths := range [][]string{
		{"/inventory.Nodes/ListNodes", "/inventory.Nodes/", "/inventory.Nodes", "/inventory.", "/inventory", "/", "/"},
		{"/v1/inventory/Nodes/List", "/v1/inventory/Nodes/", "/v1/inventory/Nodes", "/v1/inventory/", "/v1/inventory", "/v1/", "/v1", "/", "/"},
		{"/.x", "/.", "/", "/"},
		{".", "/", "/"},
		{"./", "/", "/"},
		{"hax0r", "/", "/"},
		{"", "/"},
		{"/v1/server/AWSInstanceCheck/..%2f..%2finventory/Services/List'"},
	} {
		t.Run(paths[0], func(t *testing.T) {
			for i, path := range paths[:len(paths)-1] {
				tests.AddToFuzzCorpus(t, "", []byte(path))

				expected := paths[i+1]
				actual := nextPrefix(path)
				assert.Equal(t, expected, actual, "path = %q", path)
			}
		})
	}
}

func TestHeadersWithRotatedCookies(t *testing.T) {
	t.Parallel()

	authHeaders := http.Header{}
	authHeaders.Set("Cookie", "other=abc; pmm_session=old")

	headers := headersWithRotatedCookies(authHeaders, []string{"pmm_session=new; Path=/; HttpOnly; SameSite=Lax"})
	assert.Equal(t, "other=abc; pmm_session=new", headers.Get("Cookie"))
	// the original headers stay untouched
	assert.Equal(t, "other=abc; pmm_session=old", authHeaders.Get("Cookie"))

	// cookie names missing from the original header are appended
	headers = headersWithRotatedCookies(authHeaders, []string{"brand_new=v1; Path=/"})
	assert.Equal(t, "other=abc; pmm_session=old; brand_new=v1", headers.Get("Cookie"))
}

// countingRejectingClient implements clientInterface, rejecting every lookup
// and rotation with 401 while counting the calls.
type countingRejectingClient struct {
	getAuthUserCalls int
	rotateCalls      int
}

func (c *countingRejectingClient) getAuthUser(context.Context, http.Header) (authUser, error) {
	c.getAuthUserCalls++
	return emptyUser, &clientError{Code: http.StatusUnauthorized, ErrorMessage: "Unauthorized"}
}

func (c *countingRejectingClient) rotateSessionToken(context.Context, http.Header) ([]string, error) {
	c.rotateCalls++
	return nil, &clientError{Code: http.StatusUnauthorized, ErrorMessage: "Unauthorized"}
}

func TestAuthServerNegativeCache(t *testing.T) {
	t.Parallel()

	client := &countingRejectingClient{}
	s := NewAuthServer(client, nil)
	l := logrus.WithField("test", t.Name())

	newReq := func() *http.Request {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/advisors", nil)
		req.Header.Set("Cookie", "pmm_session=dead")
		return req
	}

	_, _, authErr := s.authenticate(t.Context(), newReq(), "/v1/advisors", l)
	require.NotNil(t, authErr)
	assert.Equal(t, codes.Unauthenticated, authErr.code)
	// the dead session cost one lookup and one rotation attempt
	assert.Equal(t, 1, client.getAuthUserCalls)
	assert.Equal(t, 1, client.rotateCalls)

	// the rejection is served from the cache without further Grafana calls
	_, _, authErr = s.authenticate(t.Context(), newReq(), "/v1/advisors", l)
	require.NotNil(t, authErr)
	assert.Equal(t, codes.Unauthenticated, authErr.code)
	assert.Equal(t, 1, client.getAuthUserCalls)
	assert.Equal(t, 1, client.rotateCalls)

	// different credentials bypass the cached rejection
	req := newReq()
	req.Header.Set("Cookie", "pmm_session=another")
	_, _, authErr = s.authenticate(t.Context(), req, "/v1/advisors", l)
	require.NotNil(t, authErr)
	assert.Equal(t, 2, client.getAuthUserCalls)
	assert.Equal(t, 2, client.rotateCalls)
}

func TestSessionCookieForClient(t *testing.T) {
	t.Parallel()

	cookies := sessionCookieForClient([]string{
		"pmm_session=new; Path=/graph; Max-Age=2592000; HttpOnly; SameSite=Lax",
		"grafana_session_expiry=1784931672; Path=/graph; Max-Age=2592000; SameSite=Lax",
	})
	require.Len(t, cookies, 1)
	assert.Equal(t, "pmm_session=new; Path=/; Max-Age=2592000; HttpOnly; SameSite=Lax", cookies[0])

	assert.Nil(t, sessionCookieForClient([]string{"grafana_session_expiry=1; Path=/graph"}))
	assert.Nil(t, sessionCookieForClient(nil))
}

func TestResolveRule(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		method   string
		path     string
		wantRole role
	}{
		// Alerting: only listing templates is viewable; writes need editor.
		{http.MethodGet, "/v1/alerting/templates", viewer},              // ListTemplates
		{http.MethodPost, "/v1/alerting/templates", editor},             // CreateTemplate
		{http.MethodPut, "/v1/alerting/templates/foo", editor},          // UpdateTemplate
		{http.MethodDelete, "/v1/alerting/templates/foo", editor},       // DeleteTemplate
		{http.MethodPost, "/v1/alerting/rules", editor},                 // CreateRule
		{http.MethodGet, "/v1/alerting/thresholds", admin},              // ListThresholds
		{http.MethodPost, "/v1/alerting/thresholds", admin},             // SetThreshold
		{http.MethodPost, "/v1/alerting/thresholds:clear", admin},       // ClearThreshold
		{http.MethodPost, "/v1/alerting/thresholds:batchUpdate", admin}, // BatchUpdateThresholds
		// Advisors: editors run checks and schedules, and send test emails to schedule recipients.
		{http.MethodPost, "/v1/advisors/checks:start", editor},
		{http.MethodPost, "/v1/advisors/checks:batchChange", editor},
		{http.MethodGet, "/v1/advisors/checks", editor},
		{http.MethodGet, "/v1/advisors/checks/custom_check", editor},
		{http.MethodGet, "/v1/advisors/checks:testTargets", editor},
		// Only admins author and test checks, whose queries run with the monitoring user's privileges.
		{http.MethodPost, "/v1/advisors/checks", admin},
		{http.MethodPut, "/v1/advisors/checks/custom_check", admin},
		{http.MethodDelete, "/v1/advisors/checks/custom_check", admin},
		{http.MethodPost, "/v1/advisors/checks:test", admin},
		{http.MethodPost, "/advisors.v1.AdvisorService/CreateAdvisorCheck", admin},
		{http.MethodPost, "/advisors.v1.AdvisorService/UpdateAdvisorCheck", admin},
		{http.MethodPost, "/advisors.v1.AdvisorService/DeleteAdvisorCheck", admin},
		{http.MethodPost, "/advisors.v1.AdvisorService/TestAdvisorCheck", admin},
		{http.MethodPost, "/advisors.v1.AdvisorService/ListAdvisorCheckTestTargets", editor},
		{http.MethodGet, "/v1/advisors/schedules", editor},
		{http.MethodPost, "/v1/advisors/schedules", editor},
		{http.MethodPut, "/v1/advisors/schedules/schedule-1", editor},
		{http.MethodDelete, "/v1/advisors/schedules/schedule-1", editor},
		{http.MethodPost, "/v1/advisors/schedules/schedule-1:run", editor},
		{http.MethodPost, "/v1/advisors/notifications:test", editor},
		{http.MethodGet, "/v1/advisors/services", editor},
		{http.MethodGet, "/v1/advisors/notificationSettings", editor},
		{http.MethodPost, "/advisors.v1.AdvisorService/StartAdvisorChecks", editor},
		{http.MethodPost, "/advisors.v1.AdvisorService/RunAdvisorSchedule", editor},
		{http.MethodPost, "/advisors.v1.AdvisorService/SendTestAdvisorNotification", editor},
		{http.MethodPost, "/advisors.v1.AdvisorService/ListAdvisorServices", editor},
		{http.MethodPost, "/advisors.v1.AdvisorService/GetAdvisorNotificationSettings", editor},

		// OM: reads are viewer; actions need admin, except topology collection (below).
		{http.MethodGet, "/v1/om/topology", viewer},
		{http.MethodGet, "/v1/om/inventory/hosts", viewer},
		{http.MethodGet, "/v1/om/inventory/hosts/node-1", viewer},
		{http.MethodGet, "/v1/om/inventory/services", viewer},
		{http.MethodGet, "/v1/om/inventory/config", viewer},
		{http.MethodPost, "/v1/om/inventory/runs:trigger", admin},
		{http.MethodDelete, "/v1/om/inventory/hosts/node-1", admin},
		{http.MethodDelete, "/v1/om/inventory/services/svc-1", admin},
		{http.MethodPut, "/v1/om/inventory/config", admin},
		{http.MethodDelete, "/v1/om/inventory/config/overrides/SCHEDULE__every", admin},
		// An unrouted DELETE must not fall back to the viewer rule at "/v1/om".
		{http.MethodDelete, "/v1/om/inventory/config/anything-else", admin},
		{http.MethodPost, "/v1/om/inventory/hosts:bootstrap", admin},
		{http.MethodPost, "/v1/om/inventory/bootstrap-runs/run-1:cancel", admin},
		{http.MethodGet, "/v1/om/inventory/bootstrap-runs/run-1", viewer},
		// Collection only recomputes from data PMM already holds, so it stays viewer.
		{http.MethodPost, "/v1/om/topology/runs:collect", viewer},

		// OM over gRPC: method names carry no HTTP verb, so each needs an exact rule.
		{http.MethodPost, "/om.v1.OmService/GetTopology", viewer},
		{http.MethodPost, "/om.v1.OmService/ListInventoryHosts", viewer},
		{http.MethodPost, "/om.v1.OmService/TriggerInventoryRefresh", admin},
		{http.MethodPost, "/om.v1.OmService/DeleteInventoryHost", admin},
		{http.MethodPost, "/om.v1.OmService/DeleteInventoryService", admin},
		{http.MethodPost, "/om.v1.OmService/UpdateInventoryConfig", admin},
		{http.MethodPost, "/om.v1.OmService/DeleteInventoryConfigOverride", admin},
		{http.MethodPost, "/om.v1.OmService/TriggerHostBootstrap", admin},
		{http.MethodPost, "/om.v1.OmService/CancelBootstrapRun", admin},
		{http.MethodPost, "/om.v1.OmService/GetBootstrapRun", viewer},

		// No matching rule falls back to grafanaAdmin.
		{http.MethodGet, "/v1/unknown", grafanaAdmin},
	} {
		t.Run(fmt.Sprintf("%s %s", tc.method, tc.path), func(t *testing.T) {
			t.Parallel()

			got, _ := resolveRule(tc.method, tc.path, logrus.WithField("test", t.Name()))
			assert.Equal(t, tc.wantRole, got)
		})
	}
}

func TestAuthServerAuthenticate(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	c := NewClient("127.0.0.1:3000")
	s := NewAuthServer(c, nil)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
	require.NoError(t, err)
	req.SetBasicAuth("admin", "admin")
	authHeaders := req.Header

	t.Run("GrafanaAdminFallback", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/foo", nil)
		require.NoError(t, err)
		req.SetBasicAuth("admin", "admin")

		_, _, res := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		assert.Nil(t, res)
	})

	t.Run("NoAnonymousAccess", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/foo", nil)
		require.NoError(t, err)

		_, _, res := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		assert.Equal(t, &authError{code: codes.Unauthenticated, message: "Unauthorized"}, res)
	})

	for uri, minRole := range rules {
		for _, role := range []role{viewer, editor, admin} {
			t.Run(fmt.Sprintf("uri=%s,minRole=%s,role=%s", uri, minRole, role), func(t *testing.T) {
				t.Parallel()

				login := fmt.Sprintf("%s-%s-%d", minRole, role, time.Now().Nanosecond())
				userID, err := c.testCreateUser(ctx, login, role, authHeaders)
				require.NoError(t, err)
				require.NotZero(t, userID)
				if err != nil {
					defer func() {
						err = c.testDeleteUser(ctx, userID, authHeaders)
						require.NoError(t, err)
					}()
				}

				req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
				require.NoError(t, err)
				req.SetBasicAuth(login, login)

				_, _, res := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
				if minRole <= role {
					assert.Nil(t, res)
				} else {
					assert.Equal(t, &authError{code: codes.PermissionDenied, message: "Access denied"}, res)
				}
			})
		}
	}
}

// Not parallel: "Token auth - success" recreates the shared test database.
func TestServerClientConnection(t *testing.T) {
	ctx := t.Context()
	c := NewClient("127.0.0.1:3000")
	s := NewAuthServer(c, nil)

	t.Run("Basic auth - success", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, connectionEndpoint, nil)
		require.NoError(t, err)
		req.SetBasicAuth("admin", "admin")

		_, _, authError := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		assert.Nil(t, authError)
	})

	// Beware: Five or more wrong tries will lock user with error message: "Invalid user or password".
	t.Run("Basic auth - fail", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, connectionEndpoint, nil)
		require.NoError(t, err)
		req.SetBasicAuth("admin", "wrong")

		_, _, authError := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		assert.Equal(t, codes.Unauthenticated, authError.code)
	})

	// An agent token carries the None role, so it connects on the strength of its binding to
	// a registered node and on nothing else. This exercises the whole path: a real Grafana
	// service account, a real node row, and the binding between them.
	t.Run("Token auth - success", func(t *testing.T) {
		t.Parallel()

		nodeName := fmt.Sprintf("N1-%d", time.Now().UnixNano())
		headersMD := metadata.New(map[string]string{
			"Authorization": "Basic YWRtaW46YWRtaW4=",
		})
		ctx := metadata.NewIncomingContext(t.Context(), headersMD)
		serviceAccountID, serviceToken, err := c.CreateServiceAccount(ctx, nodeName, true)
		require.NoError(t, err)
		defer func() {
			warning, err := c.DeleteServiceAccount(ctx, nodeName, true)
			require.NoError(t, err)
			require.Empty(t, warning)
		}()

		sqlDB := testdb.Open(t, models.SetupFixtures, nil)
		db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
		t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: nodeName,
			Address:  "10.30.30.30",
		})
		require.NoError(t, err)
		require.NoError(t, models.SetNodeServiceAccountID(db.Querier, node.NodeID, serviceAccountID))

		boundServer := NewAuthServer(c, db)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, connectionEndpoint, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+serviceToken)

		user, _, authError := boundServer.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		require.Nil(t, authError)
		require.NotNil(t, user)
		assert.Equal(t, none, user.role)
		assert.Equal(t, node.NodeID, user.nodeID)

		// The same token gets nowhere without the binding.
		_, _, authError = s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		require.NotNil(t, authError)
		assert.Equal(t, codes.PermissionDenied, authError.code)
	})

	t.Run("Token auth - fail", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, connectionEndpoint, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer wrong")

		_, _, authError := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		assert.Equal(t, codes.Unauthenticated, authError.code)
	})
}

// TestAuthServerGrafanaErrors checks the code clients get for each error Grafana answers the authentication check with.
func TestAuthServerGrafanaErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		basicAuth bool
		status    int
		message   string
		code      codes.Code
		cached    bool
	}{
		{
			name:    "disabled service account",
			status:  http.StatusBadRequest,
			message: "Auth method is not service account token",
			code:    codes.Unauthenticated,
		},
		{
			name:    "unauthorized",
			status:  http.StatusUnauthorized,
			message: "Invalid API key",
			code:    codes.Unauthenticated,
			cached:  true,
		},
		{
			name:    "forbidden",
			status:  http.StatusForbidden,
			message: "Forbidden",
			code:    codes.Unauthenticated,
			cached:  true,
		},
		{
			name:    "server error",
			status:  http.StatusInternalServerError,
			message: "Failed to retrieve service account",
			code:    codes.Internal,
		},
		{
			name:      "basic auth bad request",
			basicAuth: true,
			status:    http.StatusBadRequest,
			message:   "Bad request",
			code:      codes.Internal,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/auth/serviceaccount" && r.URL.Path != "/api/user" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintf(w, `{"message":%q}`, tc.message)
			}))
			defer ts.Close()

			s := NewAuthServer(NewClient(strings.TrimPrefix(ts.URL, "http://")), nil)

			rw := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth_request", nil)
			req.Header.Set("X-Original-Uri", "/v1/inventory/nodes")
			req.Header.Set("X-Original-Method", http.MethodGet)
			if tc.basicAuth {
				req.SetBasicAuth("admin", "admin")
			} else {
				req.Header.Set("Authorization", "Bearer glsa_disabled")
			}

			s.ServeHTTP(rw, req)

			assert.Equal(t, http.StatusUnauthorized, rw.Code)
			var body map[string]any
			require.NoError(t, json.Unmarshal(rw.Body.Bytes(), &body))
			assert.Equal(t, map[string]any{
				"code":    float64(tc.code),
				"error":   tc.message,
				"message": tc.message,
			}, body)
			if tc.cached {
				assert.Len(t, s.cache, 1)
			} else {
				assert.Empty(t, s.cache)
			}
		})
	}
}

func TestAuthServerAddVMGatewayToken(t *testing.T) {
	ctx := logger.Set(t.Context(), t.Name())
	uuid.SetRand(&tests.IDReader{})

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	defer func(t *testing.T) {
		t.Helper()

		uuid.SetRand(nil)

		require.NoError(t, sqlDB.Close())
	}(t)

	c := NewClient("127.0.0.1:3000")
	s := NewAuthServer(c, db)

	roleA := models.Role{
		Title:  "Role A",
		Filter: "filter A",
	}
	err := models.CreateRole(db.Querier, &roleA)
	require.NoError(t, err)

	roleB := models.Role{
		Title:  "Role B",
		Filter: "filter B",
	}
	err = models.CreateRole(db.Querier, &roleB)
	require.NoError(t, err)

	roleC := models.Role{
		Title:  "Role C",
		Filter: "",
	}
	err = models.CreateRole(db.Querier, &roleC)
	require.NoError(t, err)

	// Enable access control
	_, err = models.UpdateSettings(db.Querier, &models.ChangeSettingsParams{
		EnableAccessControl: new(true),
	})
	require.NoError(t, err)

	for userID, roleIDs := range map[int][]int{
		1337: {int(roleA.ID)},
		1338: {int(roleA.ID), int(roleB.ID)},
		1339: {int(roleA.ID), int(roleC.ID)},
		1:    {int(roleA.ID)},
	} {
		err := db.InTransaction(func(tx *reform.TX) error {
			return models.AssignRoles(tx, userID, roleIDs)
		})
		require.NoError(t, err)
	}

	t.Run("shall properly evaluate adding filters", func(t *testing.T) {
		for uri, shallAdd := range map[string]bool{
			"/":                          false,
			"/dummy":                     false,
			"/prometheus/api/":           false,
			"/prometheus/api/v1/":        true,
			"/prometheus/api/v1/query":   true,
			"/graph/api/datasources/uid": true,
			"/graph/api/ds/query":        true,
			"/v1/qan/metrics:getFilters": true,
			"/v1/qan/query:exists":       true,
			"/v1/qan:getMetrics":         true,
			"/v1/qan:getLabels":          true,
			"/v1/qan:getHistogram":       true,
			"/v1/qan:explainFingerprint": true,
			"/v1/qanx":                   false,
			// Every route to a data source must be filtered, whatever the id and sub-path.
			"/graph/api/datasources/proxy/1/api/v1/query":                         true,
			"/graph/api/datasources/proxy/137/api/v1/query":                       true,
			"/graph/api/datasources/proxy/uid/PA58DA793C7250F1B/api/v1/query":     true,
			"/graph/api/datasources/proxy/1/api/v1/export":                        true,
			"/graph/api/datasources/proxy/1/snapshot/create":                      true,
			"/graph/api/datasources/1/resources/api/v1/query":                     true,
			"/graph/api/datasources/uid/PA58DA793C7250F1B/resources/api/v1/query": true,
			// Grafana routes the decoded path, so an escaped separator must not evade
			// the prefixes.
			"/graph/api/datasources%2Fproxy/1/api/v1/query":                           true,
			"/graph/api/datasources%2Fuid%2FPA58DA793C7250F1B/resources/api/v1/query": true,
			// Alerting runs a rule's queries on the caller's behalf to preview it.
			"/graph/api/v1/eval":                    true,
			"/graph/api/v1/rule/test/grafana":       true,
			"/graph/api/v1/rule/backtest":           true,
			"/graph/api/ruler/grafana/api/v1/rules": false,
		} {
			for _, userID := range []int{0, 1337, 1338} {
				t.Run(fmt.Sprintf("uri=%s userID=%d", uri, userID), func(t *testing.T) {
					t.Parallel()
					rw := httptest.NewRecorder()
					req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
					require.NoError(t, err)
					if userID == 0 {
						req.SetBasicAuth("admin", "admin")
					}

					// The handler matches the cleaned path, so the test feeds
					// the raw URI through the same step.
					cleanedPath, err := cleanPath(uri)
					require.NoError(t, err)

					err = s.maybeAddLBACFilters(ctx, rw, req, cleanedPath, userID, logrus.WithField("test", t.Name()))
					require.NoError(t, err)

					headerString := rw.Header().Get(lbacHeaderName)

					if shallAdd {
						require.NotEmpty(t, headerString)
					} else {
						require.Empty(t, headerString)
					}
				})
			}
		}
	})

	//nolint:paralleltest
	t.Run("shall be a valid JSON array", func(t *testing.T) {
		rw := httptest.NewRecorder()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/prometheus/api/v1/", nil)
		require.NoError(t, err)

		err = s.maybeAddLBACFilters(ctx, rw, req, req.URL.Path, 1338, logrus.WithField("test", t.Name()))
		require.NoError(t, err)

		headerString := rw.Header().Get(lbacHeaderName)
		require.NotEmpty(t, headerString)

		filters, err := base64.StdEncoding.DecodeString(headerString)
		require.NoError(t, err)
		var parsed []string
		err = json.Unmarshal(filters, &parsed)
		require.NoError(t, err)

		require.Len(t, parsed, 2)
		require.Equal(t, "filter A", parsed[0])
		require.Equal(t, "filter B", parsed[1])
	})

	//nolint:paralleltest
	t.Run("shall not add any filters if at least one role has full access", func(t *testing.T) {
		for _, uri := range []string{
			"/prometheus/api/v1/",
			"/graph/api/datasources/proxy/1/api/v1/query",
			"/graph/api/datasources/proxy/uid/PA58DA793C7250F1B/api/v1/query",
			"/graph/api/datasources/1/resources/api/v1/query",
		} {
			rw := httptest.NewRecorder()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
			require.NoError(t, err)

			err = s.maybeAddLBACFilters(ctx, rw, req, uri, 1339, logrus.WithField("test", t.Name()))
			require.NoError(t, err)

			headerString := rw.Header().Get(lbacHeaderName)
			require.Emptyf(t, headerString, "uri=%s", uri)
		}
	})

	// Grafana tests a data source-managed rule through a request of its own, without the
	// filter header, so a filtered user must be refused rather than served unfiltered.
	//nolint:paralleltest
	t.Run("shall refuse a filtered user a route that drops the filters", func(t *testing.T) {
		const uri = "/graph/api/v1/rule/test/PA58DA793C7250F1B"

		for userID, wantErr := range map[int]bool{1337: true, 1339: false} {
			rw := httptest.NewRecorder()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, nil)
			require.NoError(t, err)

			err = s.maybeAddLBACFilters(ctx, rw, req, uri, userID, logrus.WithField("test", t.Name()))
			if wantErr {
				require.ErrorIsf(t, err, errFiltersDropped, "userID=%d", userID)
			} else {
				require.NoErrorf(t, err, "userID=%d", userID)
			}
			require.Emptyf(t, rw.Header().Get(lbacHeaderName), "userID=%d", userID)
		}
	})
}

// With access control on, a filtered route needs a user to filter by. An anonymous visitor and a
// service token have none, and must be refused for that rather than as an internal error.
func TestAuthServerFilteredRouteWithoutUser(t *testing.T) {
	t.Parallel()

	grafana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth/serviceaccount" && r.Header.Get("Authorization") == "Bearer glsa_valid":
			_, _ = fmt.Fprint(w, `{"orgId":1,"role":"Admin"}`)
		case r.URL.Path == "/api/auth/serviceaccount":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"message":"Unauthorized"}`)
		}
	}))
	t.Cleanup(grafana.Close)

	s := NewAuthServer(NewClient(strings.TrimPrefix(grafana.URL, "http://")), nil)
	s.accessControl = &accessControl{enabled: true, lastUpdated: time.Now()}

	for name, tc := range map[string]struct {
		authorization string
		wantStatus    int
		wantMessage   string
	}{
		"anonymous visitor":            {"", http.StatusUnauthorized, "Unauthorized"},
		"service account token":        {"Bearer glsa_valid", http.StatusForbidden, "Access denied"},
		"Grafana fails to check token": {"Bearer glsa_broken", http.StatusUnauthorized, "Internal server error."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth_request", nil)
			req.Header.Set("X-Original-Uri", "/graph/api/ds/query")
			req.Header.Set("X-Original-Method", http.MethodPost)
			if tc.authorization != "" {
				req.Header.Set("Authorization", tc.authorization)
			}
			rw := httptest.NewRecorder()

			s.ServeHTTP(rw, req)

			assert.Equal(t, tc.wantStatus, rw.Code)
			assert.Contains(t, rw.Body.String(), tc.wantMessage)
			assert.Empty(t, rw.Header().Get(lbacHeaderName))
		})
	}
}

func TestDropsFilters(t *testing.T) {
	t.Parallel()

	for p, want := range map[string]bool{
		"/graph/api/v1/rule/test/PA58DA793C7250F1B": true,
		"/graph/api/v1/rule/test/":                  true,
		"/graph/api/v1/rule/test/grafana":           false,
		"/graph/api/v1/rule/test/grafana/":          false,
		"/graph/api/v1/eval":                        false,
		"/graph/api/ds/query":                       false,
	} {
		assert.Equalf(t, want, dropsFilters(p), "dropsFilters(%s)", p)
	}
}

func TestCleanPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path     string
		expected string
	}{
		{
			"/graph/api/datasources/proxy/8/?query=WITH%20(%0A%20%20%20%20CASE%20%0A%20%20%20%20%20%20%20%20WHEN%20(3000%20%25%2060)%20%3D%200%20THEN%203000%0A%20%20%20%20ELSE%2060%20END%0A)%20AS%20scale%0ASELECT%0A%20%20%20%20(intDiv(toUInt32(timestamp)%2C%203000)%20*%203000)%20*%201000%20as%20t%2C%0A%20%20%20%20hostname%20h%2C%0A%20%20%20%20status%20s%2C%0A%20%20%20%20SUM(req_count)%20as%20req_count%0AFROM%20pinba.report_by_all%0AWHERE%0A%20%20%20%20timestamp%20%3E%3D%20toDateTime(1707139680)%20AND%20timestamp%20%3C%3D%20toDateTime(1707312480)%0A%20%20%20%20AND%20status%20%3E%3D%20400%0A%20%20%20%20AND%20CASE%20WHEN%20%27all%27%20%3C%3E%20%27all%27%20THEN%20schema%20%3D%20%27all%27%20ELSE%201%20END%0A%20%20%20%20AND%20CASE%20WHEN%20%27all%27%20%3C%3E%20%27all%27%20THEN%20hostname%20%3D%20%27all%27%20ELSE%201%20END%0A%20%20%20%20AND%20CASE%20WHEN%20%27all%27%20%3C%3E%20%27all%27%20THEN%20server_name%20%3D%20%27all%27%20ELSE%201%20END%0AGROUP%20BY%20t%2C%20h%2C%20s%0AORDER%20BY%20t%20FORMAT%20JSON",
			"/graph/api/datasources/proxy/8/",
		}, {
			// A "../" in the query string must not walk the path: cleaned together,
			// this authenticates as /ping, which needs no role at all.
			"/prometheus/api/v1/query?query=up&x=/../../../../ping",
			"/prometheus/api/v1/query",
		}, {
			"/graph/api/datasources/proxy/1/api/v1/query?query=up&x=/../../../../../../ping",
			"/graph/api/datasources/proxy/1/api/v1/query",
		}, {
			"/v1/server/logs.zip#/../../ping",
			"/v1/server/logs.zip",
		}, {
			// Grafana puts an alert rule group name in the path, so an encoded '?' or '#'
			// is an ordinary character there.
			"/graph/api/ruler/grafana/api/v1/rules/folder/PMM-15379%20%231",
			"/graph/api/ruler/grafana/api/v1/rules/folder/PMM-15379 #1",
		}, {
			"/graph/api/ruler/grafana/api/v1/rules/folder/PMM-15379%20%3F2",
			"/graph/api/ruler/grafana/api/v1/rules/folder/PMM-15379 ?2",
		}, {
			"/graph/api/datasources/proxy/1/./api/v1/query",
			"/graph/api/datasources/proxy/1/api/v1/query",
		}, {
			"/graph/api/datasources/proxy/1/api/v1/..query",
			"/graph/api/datasources/proxy/1/api/v1/..query",
		},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			cleanedPath, err := cleanPath(tt.path)
			require.NoError(t, err)
			assert.Equalf(t, tt.expected, cleanedPath, "cleanPath(%v)", tt.path)
		})
	}

	// Grafana routes on the path as sent, and only the data source resolves a ".." within
	// its sub-path, so resolving it here would authorize and filter a different path than
	// the one served -- out of the data source prefix, and out of a role-free one.
	for _, p := range []string{
		"/graph/api/datasources/proxy/1/api/v1/query/../../../../../../api/v1/query",
		"/graph/api/datasources/proxy/1/api/v1/query/%2E%2E/%2e%2e/../../../../api/v1/query",
		"/graph/api/datasources/proxy/1/api/v1/query%2F..%2F..%2F..%2F..%2F..%2F..%2Fapi/v1/query",
		"/graph/api/datasources/proxy/1/api/v1/query%3Fa=/../../../../../../api/v1/query",
		"/graph/api/datasources/proxy/1/api/v1/query%23a=/../../../../../../api/v1/query",
		"/graph%3F/../../v1/server/logs.zip",
		"/v1/server/AWSInstanceCheck/..%2f..%2finventory/Services/List",
		"/v1/server/AWSInstanceCheck/..%2f..%2f..%2f/logs.zip",
		"/graph/..",
	} {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			_, err := cleanPath(p)
			require.ErrorIs(t, err, errDotDotSegment)
		})
	}
}

// stubClient stands in for Grafana so the admin marker can be tested without one.
type stubClient struct {
	user authUser
}

func (s stubClient) getAuthUser(context.Context, http.Header) (authUser, error) {
	return s.user, nil
}

func (s stubClient) rotateSessionToken(context.Context, http.Header) ([]string, error) {
	return nil, nil
}

// The marker tells vmproxy that pmm-managed authenticated this caller as an admin, which is
// what lets the admin-only VictoriaMetrics diagnostics through. Granting it to the wrong role
// hands every dashboard user the scrape configuration.
func TestAuthServerAdminHeader(t *testing.T) {
	t.Parallel()

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	for _, tc := range []struct {
		role     role
		expected string
	}{
		{role: viewer, expected: ""},
		{role: editor, expected: ""},
		{role: admin, expected: "1"},
		{role: grafanaAdmin, expected: "1"},
	} {
		t.Run(tc.role.String(), func(t *testing.T) {
			t.Parallel()

			s := NewAuthServer(stubClient{user: authUser{role: tc.role, userID: 1}}, db)

			rw := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth_request", nil)
			// A path whose rule requires a role, so the user is actually resolved.
			req.Header.Set("X-Original-Uri", "/prometheus/api/v1/status/config")
			req.Header.Set("X-Original-Method", http.MethodGet)
			req.SetBasicAuth("user", "password")

			s.ServeHTTP(rw, req)

			assert.Equal(t, tc.expected, rw.Header().Get(adminHeaderName))
		})
	}
}

func TestAuthServerTokenBinding(t *testing.T) {
	ctx := logger.Set(t.Context(), t.Name())

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "bound-node",
		Address:  "10.20.30.40",
	})
	require.NoError(t, err)

	const boundServiceAccountID = 4242
	require.NoError(t, models.SetNodeServiceAccountID(db.Querier, node.NodeID, boundServiceAccountID))

	for _, tc := range []struct {
		name             string
		serviceAccountID int
		path             string
		wantAllowed      bool
	}{
		// A bound token reaches everything a pmm-agent needs, with no Grafana role at all.
		{"bound agent connect", boundServiceAccountID, connectionEndpoint, true},
		{"bound v2 agent connect", boundServiceAccountID, connectionEndpointV2, true},
		{"bound rta collect", boundServiceAccountID, rtaCollectEndpoint, true},
		{"bound vm write", boundServiceAccountID, "/victoriametrics/api/v1/write", true},

		// ...and the inventory it manages on that node.
		{"bound inventory", boundServiceAccountID, "/v1/inventory/services", true},

		// The binding grants those and nothing else.
		{"bound backups", boundServiceAccountID, "/v1/backups", false},
		{"bound settings", boundServiceAccountID, "/v1/server/settings", false},
		{"bound server logs", boundServiceAccountID, "/v1/server/logs.zip", false},
		{"bound vm read", boundServiceAccountID, "/victoriametrics/api/v1/query", false},

		// An unbound service account gets nothing from the binding path.
		{"unbound agent connect", 9999, connectionEndpoint, false},
		{"no service account", 0, connectionEndpoint, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewAuthServer(stubClient{user: authUser{role: none, serviceAccountID: tc.serviceAccountID}}, db)

			req, err := http.NewRequestWithContext(ctx, http.MethodPost, tc.path, nil)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+tc.name)

			u, _, authErr := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
			if !tc.wantAllowed {
				require.NotNil(t, authErr, "expected access to be denied")
				assert.Equal(t, codes.PermissionDenied, authErr.code)
				return
			}

			require.Nil(t, authErr)
			require.NotNil(t, u)
			assert.Equal(t, node.NodeID, u.nodeID)
		})
	}
}

func TestIsGrantedByBinding(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		method string
		path   string
		want   bool
	}{
		// The pmm-agent daemon.
		{http.MethodPost, connectionEndpoint, true},
		{http.MethodPost, connectionEndpointV2, true},
		{http.MethodPost, rtaCollectEndpoint, true},
		{http.MethodPost, "/victoriametrics/api/v1/write", true},

		// Everything pmm-admin does on behalf of its node.
		{http.MethodDelete, "/v1/management/nodes/node-1", true},   // unregister
		{http.MethodPost, "/v1/management/services", true},         // add <type>
		{http.MethodPut, "/v1/management/services/svc-1", true},    // update
		{http.MethodDelete, "/v1/management/services/svc-1", true}, // remove
		{http.MethodPost, "/v1/management/annotations", true},      // annotate
		{http.MethodGet, "/v1/management/nodes", true},             // list
		{http.MethodGet, "/v1/management/nodes/node-1", true},
		{http.MethodGet, "/v1/management/agents", true},
		{http.MethodGet, "/v1/management/agents/versions", true},
		{http.MethodGet, "/v1/management/services", true},
		{http.MethodGet, "/v1/inventory/services", true},
		{http.MethodGet, "/v1/inventory/nodes", true},
		{http.MethodGet, "/v1/inventory/agents", true},
		{http.MethodPost, "/v1/inventory/agents", true},
		{http.MethodPut, "/v1/inventory/agents/agent-1", true},
		{http.MethodDelete, "/v1/inventory/agents/agent-1", true},

		// Registration mints a Grafana service account with the caller's credentials,
		// which a None-role token cannot do, so it is not granted here.
		{http.MethodPost, "/v1/management/nodes", false},

		// The method matters: a bound token may delete a service, not create a node.
		{http.MethodPost, "/v1/management/nodes/node-1", false},
		{http.MethodPut, "/v1/management/services", false},

		// Server-wide surfaces stay out of reach.
		{http.MethodGet, "/v1/server/logs.zip", false},
		{http.MethodGet, "/v1/server/settings", false},
		{http.MethodPut, "/v1/server/settings", false},
		{http.MethodGet, "/v1/backups", false},
		{http.MethodGet, "/v1/dumps", false},
		{http.MethodGet, "/v1/accesscontrol", false},
		{http.MethodGet, "/v1/platform", false},
		{http.MethodGet, "/v1/users", false},
		{http.MethodGet, "/prometheus/api/v1/query", false},
		{http.MethodGet, "/victoriametrics/api/v1/query", false},
		{http.MethodGet, "/v1/qan/metrics:getFilters", false},
		{http.MethodGet, "/graph/api/serviceaccounts", false},

		// Neighbouring paths must not be swept in by prefix matching.
		{http.MethodPost, "/v1/management/services:discoverRDS", false},
		{http.MethodPost, "/v1/management/services:discoverAzure", false},
		{http.MethodGet, "/v1/inventoryX", false},
		{http.MethodGet, "/v1/inventory", false},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, isGrantedByBinding(tc.method, tc.path))
		})
	}
}

// A PMM-issued agent token is resolved against PMM's own database, so it must authenticate
// with no Grafana involvement whatsoever. NewClient points at a dead address here: if any of
// this reached Grafana the test would fail rather than silently pass.
func TestAuthServerAgentToken(t *testing.T) {
	ctx := logger.Set(t.Context(), t.Name())

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	nodeA, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "agent-token-node-a", Address: "10.2.0.1",
	})
	require.NoError(t, err)
	nodeB, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "agent-token-node-b", Address: "10.2.0.2",
	})
	require.NoError(t, err)

	_, tokenA, err := models.CreateAgentToken(db.Querier, nodeA.NodeID)
	require.NoError(t, err)
	_, tokenB, err := models.CreateAgentToken(db.Querier, nodeB.NodeID)
	require.NoError(t, err)

	// Port 1 has nothing listening: any Grafana call fails loudly.
	s := NewAuthServer(NewClient("127.0.0.1:1"), db)

	authenticate := func(t *testing.T, method, path, token string) (*authUser, *authError) {
		t.Helper()

		req, err := http.NewRequestWithContext(ctx, method, path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)

		u, _, authErr := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		return u, authErr
	}

	t.Run("authenticates and carries its node without Grafana", func(t *testing.T) {
		for _, path := range []string{
			connectionEndpoint,
			rtaCollectEndpoint,
			"/victoriametrics/api/v1/write",
			"/v1/inventory/services",
		} {
			user, authErr := authenticate(t, http.MethodPost, path, tokenA)
			require.Nil(t, authErr, "path = %s", path)
			require.NotNil(t, user)
			assert.Equal(t, nodeA.NodeID, user.nodeID)
			assert.Equal(t, none, user.role, "an agent token carries no Grafana role at all")
		}
	})

	t.Run("reaches nothing beyond the agent grant", func(t *testing.T) {
		for _, path := range []string{
			"/v1/backups",
			"/v1/server/settings",
			"/v1/server/logs.zip",
			"/v1/accesscontrol",
			"/prometheus/api/v1/query",
			"/v1/management/nodes", // registration
		} {
			_, authErr := authenticate(t, http.MethodPost, path, tokenA)
			require.NotNil(t, authErr, "path = %s", path)
			assert.Equal(t, codes.PermissionDenied, authErr.code)
		}
	})

	t.Run("scope follows the token, and BoundNodeID agrees with authenticate", func(t *testing.T) {
		for token, wantNode := range map[string]string{tokenA: nodeA.NodeID, tokenB: nodeB.NodeID} {
			user, authErr := authenticate(t, http.MethodGet, "/v1/inventory/services", token)
			require.Nil(t, authErr)
			assert.Equal(t, wantNode, user.nodeID)

			md := metadata.New(map[string]string{"Authorization": "Bearer " + token})
			assert.Equal(t, wantNode, s.BoundNodeID(metadata.NewIncomingContext(ctx, md)),
				"the interceptor must confine the token to the same node authenticate did")
		}
	})

	t.Run("a revoked token stops working", func(t *testing.T) {
		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "agent-token-node-revoked", Address: "10.2.0.3",
		})
		require.NoError(t, err)
		_, token, err := models.CreateAgentToken(db.Querier, node.NodeID)
		require.NoError(t, err)
		user, authErr := authenticate(t, http.MethodGet, "/v1/inventory/services", token)
		require.Nil(t, authErr)
		require.NotNil(t, user)

		// Unregistering the node is what revokes its tokens.
		require.NoError(t, models.RemoveNode(db.Querier, node.NodeID, models.RemoveCascade))

		// Falls through to Grafana, which is unreachable, so it cannot be replayed.
		_, authErr = authenticate(t, http.MethodGet, "/v1/inventory/services", token)
		require.NotNil(t, authErr)

		md := metadata.New(map[string]string{"Authorization": "Bearer " + token})
		assert.Empty(t, s.BoundNodeID(metadata.NewIncomingContext(ctx, md)))
	})
}

// The loopback exception used to admit every caller: nginx makes every auth_request
// subrequest from 127.0.0.1, so testing req.RemoteAddr matched unconditionally and left
// Connect and RTA Collect reachable without credentials from anywhere on the network.
func TestIsLocalAgentConnection(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		path   string
		realIP string
		want   bool
	}{
		// PMM Server's own agent, which holds no credentials.
		{"loopback v4", connectionEndpoint, "127.0.0.1", true},
		{"loopback v6", connectionEndpoint, "::1", true},
		{"loopback with port", connectionEndpoint, "127.0.0.1:54321", true},
		{"loopback rta", rtaCollectEndpoint, "127.0.0.1", true},

		// Anything arriving over the network must authenticate.
		{"remote client", connectionEndpoint, "10.0.0.7", false},
		{"remote client rta", rtaCollectEndpoint, "192.168.1.50", false},
		{"public address", connectionEndpoint, "203.0.113.9", false},

		// Absent or unparseable means we cannot prove it is local, so it is not.
		{"header missing", connectionEndpoint, "", false},
		{"header garbage", connectionEndpoint, "not-an-ip", false},

		// The exception is limited to the two agent paths regardless of origin.
		{"loopback but other path", "/v1/inventory/services", "127.0.0.1", false},
		{"loopback but backups", "/v1/backups", "127.0.0.1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/auth_request", nil)
			require.NoError(t, err)
			// nginx always reaches pmm-managed from loopback; the original client is in X-Real-IP.
			req.RemoteAddr = "127.0.0.1:33333"
			req.Header.Set("X-Original-Uri", tc.path)
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}

			assert.Equal(t, tc.want, isLocalAgentConnection(req))
		})
	}
}

// An enrollment token exists so an operator can add hosts without holding Grafana Org Admin.
// It must therefore reach node registration and nothing else at all.
func TestAuthServerEnrollmentToken(t *testing.T) {
	ctx := logger.Set(t.Context(), t.Name())

	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	_, token, err := models.CreateEnrollmentToken(db.Querier, &models.CreateEnrollmentTokenParams{
		Description: "auth test",
	})
	require.NoError(t, err)

	_, exhausted, err := models.CreateEnrollmentToken(db.Querier, &models.CreateEnrollmentTokenParams{
		Description: "used up", MaxUses: 1,
	})
	require.NoError(t, err)
	require.NoError(t, models.UseEnrollmentToken(db.Querier, exhausted))

	// Port 1 has nothing listening: any Grafana call fails rather than quietly succeeding.
	s := NewAuthServer(NewClient("127.0.0.1:1"), db)

	authenticate := func(t *testing.T, method, path, token string) (*authUser, *authError) {
		t.Helper()

		req, err := http.NewRequestWithContext(ctx, method, path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)

		u, _, authErr := s.authenticate(ctx, req, req.URL.Path, logrus.WithField("test", t.Name()))
		return u, authErr
	}

	t.Run("registers a node", func(t *testing.T) {
		_, authErr := authenticate(t, http.MethodPost, "/v1/management/nodes", token)
		assert.Nil(t, authErr)
	})

	t.Run("reaches nothing else", func(t *testing.T) {
		for _, tc := range []struct{ method, path string }{
			// Not even the other half of node management.
			{http.MethodGet, "/v1/management/nodes"},
			{http.MethodDelete, "/v1/management/nodes/node-1"},
			// Nor anything an agent or pmm-admin does.
			{http.MethodPost, "/v1/management/services"},
			{http.MethodGet, "/v1/inventory/services"},
			{http.MethodPost, connectionEndpoint},
			{http.MethodPost, "/victoriametrics/api/v1/write"},
			// Nor, most importantly, minting more of itself.
			{http.MethodPost, "/v1/management/enrollmentTokens"},
			{http.MethodGet, "/v1/management/enrollmentTokens"},
			// Nor the administrative surfaces.
			{http.MethodGet, "/v1/backups"},
			{http.MethodGet, "/v1/server/settings"},
			{http.MethodGet, "/v1/server/logs.zip"},
			{http.MethodGet, "/v1/users"},
		} {
			_, authErr := authenticate(t, tc.method, tc.path, token)
			require.NotNil(t, authErr, "%s %s must be denied", tc.method, tc.path)
			assert.Equal(t, codes.PermissionDenied, authErr.code)
		}
	})

	t.Run("an exhausted token registers nothing", func(t *testing.T) {
		_, authErr := authenticate(t, http.MethodPost, "/v1/management/nodes", exhausted)
		require.NotNil(t, authErr)
	})

	t.Run("an unknown token registers nothing", func(t *testing.T) {
		_, authErr := authenticate(t, http.MethodPost, "/v1/management/nodes", models.EnrollmentTokenPrefix+"nope")
		require.NotNil(t, authErr)
	})
}

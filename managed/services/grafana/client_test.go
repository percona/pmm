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
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/percona/pmm/managed/services"
	stringsgen "github.com/percona/pmm/utils/strings"
)

// Grafana anonymous access must not grant any role on PMM's own APIs.
func TestGetAuthUserWithoutCredentials(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/frontend/settings":
			_, _ = fmt.Fprint(w, `{"anonymousEnabled":true,"anonymousOrgRole":"Viewer"}`)
		case "/api/user":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"message":"Unauthorized"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	c := NewClient(strings.TrimPrefix(ts.URL, "http://"))
	u, err := c.getAuthUser(t.Context(), http.Header{})
	require.Error(t, err)
	assert.Equal(t, none, u.role)
}

func TestCreateServiceAccount(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	const nodeName = "test-node"

	// grafana answers the calls createServiceAccount makes: POST creates the account, and the search finds
	// the one a registration left behind. leftover is the account the search holds, none for a Grafana
	// which has no account for this Node.
	grafana := func(t *testing.T, createStatus int, leftover string) (*Client, *int) {
		t.Helper()

		patched := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/serviceaccounts":
				w.WriteHeader(createStatus)
				if createStatus == http.StatusOK {
					_, _ = fmt.Fprint(w, `{"id": 7}`)
					return
				}
				_, _ = fmt.Fprint(w, `{"message": "Failed to create service account"}`)
			case r.Method == http.MethodGet && r.URL.Path == "/api/serviceaccounts/search":
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprintf(w, `{"totalCount":1,"serviceAccounts":[%s]}`, leftover)
			case r.Method == http.MethodPatch:
				patched++
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprint(w, `{}`)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(ts.Close)

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), &patched
	}

	t.Run("creates the account of a Node being registered", func(t *testing.T) {
		t.Parallel()

		c, patched := grafana(t, http.StatusOK, "")

		id, err := c.createServiceAccount(ctx, admin, nodeName, false, http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 7, id)
		assert.Equal(t, 1, *patched, "the account has to be moved to the default org")
	})

	t.Run("takes over the account a failed registration left behind", func(t *testing.T) {
		t.Parallel()

		// Grafana refuses to create it a second time, and the Node holds no registration - the caller has
		// just taken its name - so the leftover is this Node's and the registration goes on with it.
		leftover := fmt.Sprintf(`{"id":42,"name":"%s-%s"}`, pmmServiceAccountName, nodeName)
		c, patched := grafana(t, http.StatusInternalServerError, leftover)

		id, err := c.createServiceAccount(ctx, admin, nodeName, false, http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 42, id)
		assert.Equal(t, 1, *patched)
	})

	t.Run("reports the failure to create where there is nothing to take over", func(t *testing.T) {
		t.Parallel()

		c, patched := grafana(t, http.StatusInternalServerError, `{"id":42,"name":"pmm-agent-sa-another-node"}`)

		_, err := c.createServiceAccount(ctx, admin, nodeName, false, http.Header{})
		// The failure to create is the answer, not the lookup which found no account of this Node.
		require.ErrorContains(t, err, "Failed to create service account")
		require.NotErrorIs(t, err, services.ErrServiceAccountNotFound)
		assert.Equal(t, 0, *patched)
	})
}

func TestGetServiceAccountIDFromName(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	// Node names may hold spaces and other characters which are not valid in a query string.
	const nodeName = "a node named with spaces & signs"
	serviceAccountName := fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName)

	newServer := func(t *testing.T, accounts string) (*Client, *string) {
		t.Helper()

		var gotQuery string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/serviceaccounts/search" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			gotQuery = r.URL.Query().Get("query")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `{"totalCount":1,"serviceAccounts":[%s]}`, accounts)
		}))
		t.Cleanup(ts.Close)

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), &gotQuery
	}

	t.Run("finds the account of a node whose name needs escaping", func(t *testing.T) {
		t.Parallel()

		c, gotQuery := newServer(t, fmt.Sprintf(`{"id":42,"name":%q}`, serviceAccountName))

		id, err := c.getServiceAccountIDFromName(ctx, nodeName, http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 42, id)
		assert.Equal(t, serviceAccountName, *gotQuery)
	})

	t.Run("reports a node without an account as not found", func(t *testing.T) {
		t.Parallel()

		c, _ := newServer(t, `{"id":42,"name":"pmm-another-node"}`)

		_, err := c.getServiceAccountIDFromName(ctx, nodeName, http.Header{})
		assert.ErrorIs(t, err, services.ErrServiceAccountNotFound)
	})
}

func TestClient(t *testing.T) {
	ctx := t.Context()
	c := NewClient("127.0.0.1:3000")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
	require.NoError(t, err)
	req.SetBasicAuth("admin", "admin")
	authHeaders := req.Header

	t.Run("getRole", func(t *testing.T) {
		t.Run("GrafanaAdmin", func(t *testing.T) {
			u, err := c.getAuthUser(ctx, authHeaders)
			role := u.role
			require.NoError(t, err)
			assert.Equal(t, grafanaAdmin, role)
			assert.Equal(t, "GrafanaAdmin", role.String())
		})

		t.Run("NoAnonymousAccess", func(t *testing.T) {
			// See [auth.anonymous] in grafana.ini.
			// Even if anonymous access is enabled, returned role is None, not org_role.

			u, err := c.getAuthUser(ctx, nil)
			role := u.role
			clientError, _ := errors.AsType[*clientError](err)
			require.NotNil(t, clientError, "got role %s", role)
			assert.Equal(t, 401, clientError.Code)

			body := clientError.Body
			body = strings.ReplaceAll(body, "\n", "") // different grafana versions format response differently
			body = strings.ReplaceAll(body, " ", "")  // so we cleanup response from spaces and newlines to get unified result
			assert.JSONEq(t, `{"extra":null,"message":"Unauthorized","messageId":"auth.unauthorized","statusCode":401,"traceID":""}`, body)
			assert.Equal(t, `Unauthorized`, clientError.ErrorMessage)
			assert.Equal(t, none, role)
			assert.Equal(t, "None", role.String())
		})

		t.Run("NewUserViewerByDefault", func(t *testing.T) {
			// See [users] in grafana.ini.

			login := fmt.Sprintf("%s-%d", none, time.Now().Nanosecond())
			userID, err := c.testCreateUser(ctx, login, none, authHeaders)
			require.NoError(t, err)
			require.NotZero(t, userID)
			if err != nil {
				defer func() {
					err = c.testDeleteUser(ctx, userID, authHeaders)
					require.NoError(t, err)
				}()
			}

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
			require.NoError(t, err)
			req.SetBasicAuth(login, login)
			userAuthHeaders := req.Header

			u, err := c.getAuthUser(ctx, userAuthHeaders)
			actualRole := u.role
			require.NoError(t, err)
			assert.Equal(t, viewer, actualRole)
			assert.Equal(t, viewer.String(), actualRole.String())
		})

		for _, role := range []role{viewer, editor, admin} {
			t.Run("Basic auth "+role.String(), func(t *testing.T) {
				login := fmt.Sprintf("basic-%s-%d", role, time.Now().Nanosecond())
				userID, err := c.testCreateUser(ctx, login, role, authHeaders)
				require.NoError(t, err)
				require.NotZero(t, userID)
				if err != nil {
					defer func() {
						err = c.testDeleteUser(ctx, userID, authHeaders)
						require.NoError(t, err)
					}()
				}

				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
				require.NoError(t, err)
				req.SetBasicAuth(login, login)
				userAuthHeaders := req.Header

				u, err := c.getAuthUser(ctx, userAuthHeaders)
				actualRole := u.role
				require.NoError(t, err)
				assert.Equal(t, role, actualRole)
				assert.Equal(t, role.String(), actualRole.String())
			})

			t.Run("Service token auth "+role.String(), func(t *testing.T) {
				name, err := stringsgen.GenerateRandomString(256)
				require.NoError(t, err)
				nodeName := fmt.Sprintf("%s-%s", name, role)
				serviceAccountID, err := c.createServiceAccount(ctx, role, nodeName, true, authHeaders)
				require.NoError(t, err)
				defer func() {
					err := c.deleteServiceAccount(ctx, serviceAccountID, authHeaders)
					require.NoError(t, err)
				}()

				serviceTokenID, serviceToken, err := c.createServiceToken(ctx, serviceAccountID, nodeName, authHeaders)
				require.NoError(t, err)
				require.NotZero(t, serviceTokenID)
				require.NotEmpty(t, serviceToken)
				defer func() {
					err := c.deletePMMAgentServiceToken(ctx, serviceAccountID, nodeName, authHeaders)
					require.NoError(t, err)
				}()

				serviceTokenAuthHeaders := http.Header{}
				serviceTokenAuthHeaders.Set("Authorization", "Bearer "+serviceToken)
				u, err := c.getAuthUser(ctx, serviceTokenAuthHeaders)
				require.NoError(t, err)
				actualRole := u.role
				assert.Equal(t, role, actualRole)
				assert.Equal(t, role.String(), actualRole.String())
			})
		}
	})

	t.Run("CreateAnnotation", func(t *testing.T) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
		require.NoError(t, err)
		req.SetBasicAuth("admin", "admin")
		authorization := req.Header.Get("Authorization")

		t.Run("Normal", func(t *testing.T) {
			from := time.Now()
			msg, err := c.CreateAnnotation(ctx, []string{"tag1", "tag2"}, from, "Normal", authorization)
			require.NoError(t, err)
			assert.Equal(t, "Annotation added", msg)

			annotations, err := c.findAnnotations(ctx, from, from.Add(time.Second), authorization)
			require.NoError(t, err)
			for _, a := range annotations {
				if a.Text == "Normal" {
					assert.Equal(t, []string{"tag1", "tag2"}, a.Tags)
					assert.InDelta(t, from.Unix(), a.Time.Unix(), 1)
					return
				}
			}
			assert.Fail(t, "annotation not found", "%s", annotations)
		})

		t.Run("Empty", func(t *testing.T) {
			_, err := c.CreateAnnotation(ctx, nil, time.Now(), "", authorization)
			require.Error(t, err)
		})

		t.Run("No tags", func(t *testing.T) {
			from := time.Now()
			msg, err := c.CreateAnnotation(ctx, nil, from, "No tags", authorization)
			require.NoError(t, err)
			assert.Equal(t, "Annotation added", msg)

			annotations, err := c.findAnnotations(ctx, from, from.Add(time.Second), authorization)
			require.NoError(t, err)
			for _, a := range annotations {
				if a.Text == "No tags" {
					assert.Empty(t, a.Tags)
					assert.InDelta(t, from.Unix(), a.Time.Unix(), 1)
					return
				}
			}
			assert.Fail(t, "annotation not found", "%s", annotations)
		})

		t.Run("Auth error", func(t *testing.T) {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/dummy", nil)
			req.SetBasicAuth("nouser", "wrongpassword")
			authorization := req.Header.Get("Authorization")
			_, err = c.CreateAnnotation(ctx, nil, time.Now(), "", authorization)
			require.ErrorContains(t, err, "failed to create annotation: clientError: POST http://127.0.0.1:3000/api/annotations -> 401")
			require.ErrorContains(t, err, "Invalid username or password")
		})
	})

	t.Run("IsReady", func(t *testing.T) {
		err := c.IsReady(ctx)
		require.NoError(t, err)
	})
}

func TestListPMMRuleIDs(t *testing.T) {
	t.Parallel()

	const rulerPath = "/api/ruler/grafana/api/v1/rules"

	newClient := func(t *testing.T, body string) (*Client, context.Context) {
		t.Helper()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != rulerPath {
				w.WriteHeader(http.StatusNotFound)

				return
			}

			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, body)
		}))
		t.Cleanup(ts.Close)

		ctx := metadata.NewIncomingContext(t.Context(),
			metadata.Pairs("Authorization", "Basic YWRtaW46YWRtaW4="))

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), ctx
	}

	t.Run("extracts the identity label from a ruler payload", func(t *testing.T) {
		t.Parallel()

		c, ctx := newClient(t, `{
			"folder one": [
				{
					"name": "group-a",
					"interval": "1m",
					"rules": [
						{
							"grafana_alert": {"uid": "abc", "title": "PMM rule", "condition": "C"},
							"for": "5m",
							"labels": {"severity": "warning", "pmm_rule_id": "rule-1"},
							"annotations": {"summary": "s"}
						},
						{
							"grafana_alert": {"uid": "def", "title": "hand-made rule"},
							"labels": {"severity": "critical"}
						}
					]
				}
			],
			"folder two": [
				{"name": "group-b", "rules": [
					{"grafana_alert": {"uid": "ghi"}, "labels": {"pmm_rule_id": "rule-2"}}
				]}
			]
		}`)

		ids, err := c.ListPMMRuleIDs(ctx)
		require.NoError(t, err)
		assert.Equal(t, map[string]struct{}{"rule-1": {}, "rule-2": {}}, ids,
			"only rules carrying the identity label are PMM's")
	})

	t.Run("a Grafana with no rules yields no ids", func(t *testing.T) {
		t.Parallel()

		c, ctx := newClient(t, `{}`)

		ids, err := c.ListPMMRuleIDs(ctx)
		require.NoError(t, err)
		assert.Empty(t, ids)
	})

	t.Run("an empty body is an error, not an empty Grafana", func(t *testing.T) {
		t.Parallel()

		c, ctx := newClient(t, ``)

		_, err := c.ListPMMRuleIDs(ctx)
		require.Error(t, err)
	})

	t.Run("lists the PMM org's rules whatever org the caller is in", func(t *testing.T) {
		t.Parallel()

		var orgID string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			orgID = r.Header.Get("X-Grafana-Org-Id")
			_, _ = fmt.Fprint(w, `{}`)
		}))
		t.Cleanup(ts.Close)

		ctx := metadata.NewIncomingContext(t.Context(),
			metadata.Pairs("Authorization", "Basic YWRtaW46YWRtaW4="))

		_, err := NewClient(strings.TrimPrefix(ts.URL, "http://")).ListPMMRuleIDs(ctx)
		require.NoError(t, err)
		assert.Equal(t, "1", orgID)
	})

	t.Run("an unauthenticated context never reaches Grafana", func(t *testing.T) {
		t.Parallel()

		c, _ := newClient(t, `{}`)

		_, err := c.ListPMMRuleIDs(t.Context())
		require.Error(t, err)
	})
}

// credentialHeaders returns a Bearer token, Basic credentials and a session cookie by name, and every value in them
// that must never reach a log.
func credentialHeaders() (map[string]http.Header, []string) {
	const (
		token    = "glsa_SECRET_token_1f2e3d"
		password = "pw_SECRET_password_77ab"
		cookie   = "sess_SECRET_cookie_9c0d"
	)
	basic := base64.StdEncoding.EncodeToString([]byte("alice:" + password))
	return map[string]http.Header{
		"Bearer": {"Authorization": {"Bearer " + token}},
		"Basic":  {"Authorization": {"Basic " + basic}},
		"Cookie": {"Cookie": {"pmm_session=" + cookie}},
	}, []string{token, password, basic, cookie}
}

// issuedToken is the key that newFakeGrafana returns for a new token of service account 7.
const issuedToken = "glsa_SECRET_issued_5d6e"

// newFakeGrafana answers the authentication calls as Grafana answers a Viewer, and the token calls of service account 7,
// each with a rotated session cookie.
func newFakeGrafana(t *testing.T, rotated string) *httptest.Server {
	t.Helper()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "pmm_session", Value: rotated})
		switch r.URL.Path {
		case "/api/auth/serviceaccount":
			_, _ = fmt.Fprint(w, `{"orgId":1,"role":"Viewer"}`)
		case "/api/user":
			_, _ = fmt.Fprint(w, `{"id":5}`)
		case "/api/user/orgs":
			_, _ = fmt.Fprint(w, `[{"orgId":1,"role":"Viewer"}]`)
		case "/api/user/auth-tokens/rotate":
		case "/api/serviceaccounts/7/tokens":
			if r.Method == http.MethodPost {
				_, _ = fmt.Fprintf(w, `{"id":3,"name":"pmm-agent-node1","key":"%s"}`, issuedToken)
				return
			}
			_, _ = fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

// assertNoSecretsLogged checks that the hook captured a masked dump, and no entry that carries one of secrets.
func assertNoSecretsLogged(t *testing.T, hook *test.Hook, secrets []string) {
	t.Helper()

	dumped := false
	for _, e := range hook.AllEntries() {
		var text strings.Builder
		text.WriteString(e.Message)
		for k, v := range e.Data {
			fmt.Fprintf(&text, " %s=%v", k, v)
		}
		if strings.Contains(e.Message, credentialMask) {
			dumped = true
		}
		for _, secret := range secrets {
			assert.NotContains(t, text.String(), secret, "%s entry carries a credential", e.Level)
		}
	}
	assert.True(t, dumped, "no masked dump was logged, so this test checks nothing")
}

func TestClientTraceMasksCredentials(t *testing.T) {
	t.Parallel()

	const rotated = "sess_SECRET_rotated_4b5a"
	ts := newFakeGrafana(t, rotated)
	headers, secrets := credentialHeaders()

	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	c := newClientWithLogger(strings.TrimPrefix(ts.URL, "http://"), logrus.NewEntry(logger))
	for name, h := range headers {
		_, err := c.getAuthUser(t.Context(), h)
		require.NoError(t, err, name)
	}
	cookies, err := c.rotateSessionToken(t.Context(), headers["Cookie"])
	require.NoError(t, err)
	require.NotEmpty(t, cookies)
	_, key, err := c.createServiceToken(t.Context(), 7, "node1", headers["Basic"])
	require.NoError(t, err)
	require.Equal(t, issuedToken, key)

	assertNoSecretsLogged(t, hook, append(secrets, rotated, issuedToken))
}

func TestCaller(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		status  int
		body    string
		want    User
		wantErr string
	}{
		"User": {status: http.StatusOK, body: `{"id":7,"login":"dba"}`, want: User{ID: 7, Login: "dba"}},
		// They all have the ID 0, so the login of one would stand for the others.
		"ServiceAccount": {status: http.StatusOK, body: `{"id":0,"login":"sa-1-ci"}`},
		"APIKey":         {status: http.StatusOK, body: `{"id":0,"login":""}`},
		"NoID":           {status: http.StatusOK, body: `{"login":"dba"}`, wantErr: "missing user ID in Grafana response"},
		"Anonymous": {
			status: http.StatusUnauthorized, body: `{"message":"Unauthorized"}`,
			wantErr: `clientError: GET http://%s/api/user -> 401 {"message":"Unauthorized"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				assert.Equal(t, "/api/user", req.URL.Path)
				assert.Equal(t, "Basic dTpw", req.Header.Get("Authorization"))
				assert.Equal(t, "pmm_session=s", req.Header.Get("Cookie"))
				assert.Empty(t, req.Header.Get("X-Webauth-User"))
				rw.WriteHeader(tc.status)
				_, _ = rw.Write([]byte(tc.body))
			}))
			t.Cleanup(ts.Close)

			h := http.Header{}
			h.Set("Authorization", "Basic dTpw")
			h.Set("Cookie", "pmm_session=s")
			h.Set("X-Webauth-User", "admin")
			addr := ts.Listener.Addr().String()
			user, err := NewClient(addr).Caller(t.Context(), h)
			if tc.wantErr != "" {
				require.EqualError(t, err, strings.ReplaceAll(tc.wantErr, "%s", addr))
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, user)
		})
	}
}

func TestGetUser(t *testing.T) {
	t.Parallel()

	const session = "Basic dTpw"
	for name, tc := range map[string]struct {
		authorization string
		user, orgs    string
		want          User
	}{
		"Editor": {
			authorization: session,
			user:          `{"id":7,"login":"dba"}`,
			orgs:          `[{"orgId":2,"role":"Admin"},{"orgId":1,"role":"Editor"}]`,
			want:          User{ID: 7, Login: "dba", Role: "Editor"},
		},
		"GrafanaAdmin": {
			authorization: session,
			user:          `{"id":1,"login":"admin","isGrafanaAdmin":true}`,
			want:          User{ID: 1, Login: "admin", Role: "GrafanaAdmin"},
		},
		"ServiceAccount": {
			authorization: "Bearer glsa_token",
			want:          User{Role: "Viewer"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				assert.Equal(t, tc.authorization, req.Header.Get("Authorization"))
				switch req.URL.Path {
				case "/api/user":
					_, _ = rw.Write([]byte(tc.user))
				case "/api/user/orgs":
					_, _ = rw.Write([]byte(tc.orgs))
				default:
					assert.Equal(t, "/api/auth/serviceaccount", req.URL.Path)
					_, _ = rw.Write([]byte(`{"orgId":1,"role":"Viewer"}`))
				}
			}))
			t.Cleanup(ts.Close)

			ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("Authorization", tc.authorization))
			user, err := NewClient(ts.Listener.Addr().String()).GetUser(ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, user)
		})
	}
}

func TestMaskDump(t *testing.T) {
	t.Parallel()

	dump := "GET /api/user HTTP/1.1\r\nHost: grafana\r\nauthorization: Bearer a\r\nProxy-Authorization: Basic b\r\n" +
		"Cookie: c=1\r\nX-Grafana-Device-Id: d\r\nX-Grafana-Org-Id: 1\r\nAccept: */*\r\n\r\nAuthorization: body"
	want := "GET /api/user HTTP/1.1\r\nHost: grafana\r\nauthorization: [masked]\r\nProxy-Authorization: [masked]\r\n" +
		"Cookie: [masked]\r\nX-Grafana-Device-Id: [masked]\r\nX-Grafana-Org-Id: [masked]\r\nAccept: */*\r\n\r\n[body: 19 bytes]"
	assert.Equal(t, want, string(maskDump([]byte(dump))))

	resp := "HTTP/1.1 200 OK\r\nSet-Cookie: pmm_session=s; Path=/\r\nContent-Length: 0\r\n\r\n"
	assert.Equal(t, "HTTP/1.1 200 OK\r\nSet-Cookie: [masked]\r\nContent-Length: 0\r\n\r\n", string(maskDump([]byte(resp))))
	assert.Empty(t, maskDump(nil))
}

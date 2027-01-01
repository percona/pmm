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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

		// The Node holds no registration - the caller has just taken its name - so the leftover is this
		// Node's, and the registration goes on with it instead of asking Grafana for another.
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

	// recorder answers the search with accounts and a POST under the Node's own name with takenStatus, accepts
	// every other POST as account 9 and every PATCH with patchStatus, and records the requests.
	recorder := func(t *testing.T, accounts string, takenStatus, patchStatus int) (*Client, *[]string) {
		t.Helper()

		serviceAccountName := fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName)
		var requests []string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			body, _ := io.ReadAll(r.Body)
			if r.Method == http.MethodGet && r.URL.Path == "/api/serviceaccounts/search" {
				_, _ = fmt.Fprintf(w, `{"totalCount":1,"serviceAccounts":[%s]}`, accounts)
				return
			}

			requests = append(requests, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
			switch {
			case r.Method == http.MethodPost && strings.Contains(string(body), `"name":"`+serviceAccountName+`"`):
				w.WriteHeader(takenStatus)
				_, _ = fmt.Fprint(w, `{"messageId":"serviceaccounts.ErrAlreadyExists","message":"service account already exists"}`)
			case r.Method == http.MethodPost:
				_, _ = fmt.Fprint(w, `{"id": 9}`)
			case r.Method == http.MethodPatch:
				w.WriteHeader(patchStatus)
				_, _ = fmt.Fprint(w, `{}`)
			default:
				_, _ = fmt.Fprint(w, `{}`)
			}
		}))
		t.Cleanup(ts.Close)

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), &requests
	}
	const enable = `{"isDisabled":false,"orgId":1,"role":"Admin"}`

	// Grafana's force matches the login, which an account renamed together with its Node keeps from its old name.
	t.Run("keeps the account of a Node registered again, enabled and with its role", func(t *testing.T) {
		t.Parallel()

		c, requests := recorder(t, fmt.Sprintf(`{"id":42,"name":"%s-%s"}`, pmmServiceAccountName, nodeName), http.StatusOK, http.StatusOK)

		id, err := c.createServiceAccount(ctx, admin, nodeName, true, http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 42, id)
		assert.Equal(t, []string{"PATCH /api/serviceaccounts/42 " + enable}, *requests)
	})

	t.Run("creates the account under a login of its own when another account holds the login", func(t *testing.T) {
		t.Parallel()

		serviceAccountName := fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName)
		c, requests := recorder(t, "", http.StatusBadRequest, http.StatusOK)

		id, err := c.createServiceAccount(ctx, admin, nodeName, true, http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 9, id)
		require.Len(t, *requests, 4)
		assert.Equal(t, `POST /api/serviceaccounts {"id":0,"name":"`+serviceAccountName+`","role":"Admin","force":true}`, (*requests)[0])
		assert.Regexp(t, `^POST /api/serviceaccounts \{"id":0,"name":"`+serviceAccountName+`-[0-9a-f-]{36}","role":"Admin","force":false\}$`, (*requests)[1])
		assert.Equal(t, []string{
			`PATCH /api/serviceaccounts/9 {"name":"` + serviceAccountName + `"}`,
			"PATCH /api/serviceaccounts/9 " + enable,
		}, (*requests)[2:])
	})

	t.Run("deletes the account created under a login of its own when it can't take the name", func(t *testing.T) {
		t.Parallel()

		c, requests := recorder(t, "", http.StatusBadRequest, http.StatusInternalServerError)

		_, err := c.createServiceAccount(ctx, admin, nodeName, false, http.Header{})
		require.ErrorContains(t, err, "PATCH")
		require.Len(t, *requests, 4)
		assert.Equal(t, "DELETE /api/serviceaccounts/9", (*requests)[3])
	})

	t.Run("reports both refusals when Grafana refuses a name of its own too", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				_, _ = fmt.Fprint(w, `{"totalCount":0,"serviceAccounts":[]}`)
				return
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `{"message":"permission denied"}`)
		}))
		t.Cleanup(ts.Close)
		c := NewClient(strings.TrimPrefix(ts.URL, "http://"))

		_, err := c.createServiceAccount(ctx, admin, nodeName, false, http.Header{})
		var cErr *clientError
		require.ErrorAs(t, err, &cErr)
		assert.Equal(t, 2, strings.Count(err.Error(), "-> 403"))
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

// fakeServiceAccounts answers the service account calls of Client for accounts with the given names and IDs
// from 42 on, the first of which holds tokens with the given names, and records the requests that change something.
func fakeServiceAccounts(t *testing.T, names []string, tokenNames ...string) (*Client, context.Context, *[]string) {
	t.Helper()

	var changes []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/serviceaccounts/search":
			accounts := make([]serviceAccount, len(names))
			for i, n := range names {
				accounts[i] = serviceAccount{ID: 42 + i, Name: n}
			}
			_ = json.NewEncoder(w).Encode(serviceAccountSearch{TotalCount: len(accounts), ServiceAccounts: accounts})
		case r.Method == http.MethodGet && r.URL.Path == "/api/serviceaccounts/42/tokens":
			tokens := make([]serviceToken, len(tokenNames))
			for i, n := range tokenNames {
				tokens[i] = serviceToken{ID: i + 1, Name: n}
			}
			_ = json.NewEncoder(w).Encode(tokens)
		default:
			body, _ := io.ReadAll(r.Body)
			changes = append(changes, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
			_, _ = fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(ts.Close)

	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("Authorization", "Basic YWRtaW46YWRtaW4="))

	return NewClient(strings.TrimPrefix(ts.URL, "http://")), ctx, &changes
}

func TestRenameServiceAccount(t *testing.T) {
	t.Parallel()

	t.Run("renames the account of the Node after it", func(t *testing.T) {
		t.Parallel()

		c, ctx, changes := fakeServiceAccounts(t, []string{"pmm-agent-sa-db1"}, "pmm-agent-st-db1")

		err := c.RenameServiceAccount(ctx, "db1", "db2")
		require.NoError(t, err)
		assert.Equal(t, []string{`PATCH /api/serviceaccounts/42 {"name":"pmm-agent-sa-db2"}`}, *changes)
	})

	t.Run("reports a Node without an account as not found", func(t *testing.T) {
		t.Parallel()

		c, ctx, changes := fakeServiceAccounts(t, []string{"pmm-agent-sa-another-node"})

		err := c.RenameServiceAccount(ctx, "db1", "db2")
		require.ErrorIs(t, err, services.ErrServiceAccountNotFound)
		assert.Empty(t, *changes)
	})

	t.Run("refuses a name another account has", func(t *testing.T) {
		t.Parallel()

		c, ctx, changes := fakeServiceAccounts(t, []string{"pmm-agent-sa-db1", "pmm-agent-sa-db2"})

		err := c.RenameServiceAccount(ctx, "db1", "db2")
		require.ErrorIs(t, err, services.ErrServiceAccountNameTaken)
		require.EqualError(t, err, "service account name taken: pmm-agent-sa-db2")
		assert.Empty(t, *changes)
	})
}

func TestDeleteServiceAccountOfRenamedNode(t *testing.T) {
	t.Parallel()

	// The token of pmm-agent keeps the name the Node had when it registered.
	t.Run("deletes the account whose only token pmm-agent created", func(t *testing.T) {
		t.Parallel()

		c, ctx, changes := fakeServiceAccounts(t, []string{"pmm-agent-sa-db2"}, "pmm-agent-st-db1")

		warning, err := c.DeleteServiceAccount(ctx, "db2", false)
		require.NoError(t, err)
		assert.Empty(t, warning)
		assert.Equal(t, []string{"DELETE /api/serviceaccounts/42"}, *changes)
	})

	t.Run("deletes the token of pmm-agent from an account that holds others", func(t *testing.T) {
		t.Parallel()

		c, ctx, changes := fakeServiceAccounts(t, []string{"pmm-agent-sa-db2"}, "my-token", "pmm-agent-st-db1")

		warning, err := c.DeleteServiceAccount(ctx, "db2", false)
		require.NoError(t, err)
		assert.Equal(t, "The service account was not deleted, because it holds service tokens pmm-agent did not create.", warning)
		assert.Equal(t, []string{"DELETE /api/serviceaccounts/42/tokens/2"}, *changes)
	})
}

func TestCreateServiceToken(t *testing.T) {
	t.Parallel()

	const tokenName = "pmm-agent-st-test-node"

	// grafana holds no token in account 42, and answers a token created under tokenName with takenStatus.
	grafana := func(t *testing.T, takenStatus int) (*Client, *[]string) {
		t.Helper()

		var posted []string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				_, _ = fmt.Fprint(w, `[]`)
				return
			}

			var token serviceToken
			_ = json.NewDecoder(r.Body).Decode(&token)
			posted = append(posted, token.Name)
			if token.Name == tokenName {
				w.WriteHeader(takenStatus)
				_, _ = fmt.Fprint(w, `{"messageId":"serviceaccounts.ErrTokenAlreadyExists"}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"id": 5, "key": "glsa_key"}`)
		}))
		t.Cleanup(ts.Close)

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), &posted
	}

	// The token of a Node renamed since it registered keeps the name it got then.
	t.Run("creates the token under a name of its own when another token has the name", func(t *testing.T) {
		t.Parallel()

		c, posted := grafana(t, http.StatusBadRequest)

		id, key, err := c.createServiceToken(t.Context(), 42, "test-node", http.Header{})
		require.NoError(t, err)
		assert.Equal(t, 5, id)
		assert.Equal(t, "glsa_key", key)
		require.Len(t, *posted, 2)
		assert.Equal(t, tokenName, (*posted)[0])
		assert.Regexp(t, `^`+tokenName+`-[0-9a-f-]{36}$`, (*posted)[1])
		assert.True(t, isPMMAgentToken(serviceToken{Name: (*posted)[1]}))
	})

	t.Run("reports a Grafana failure without trying another name", func(t *testing.T) {
		t.Parallel()

		c, posted := grafana(t, http.StatusInternalServerError)

		_, _, err := c.createServiceToken(t.Context(), 42, "test-node", http.Header{})
		require.ErrorContains(t, err, "-> 500")
		assert.Equal(t, []string{tokenName}, *posted)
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
					err := c.deletePMMAgentServiceToken(ctx, serviceAccountID, authHeaders)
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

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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteServiceAccountByName(t *testing.T) {
	t.Parallel()

	newServer := func(t *testing.T, accounts string, deleteStatus int) (*Client, func() []string) {
		t.Helper()

		var mu sync.Mutex
		var calls []string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
			mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/serviceaccounts/search":
				_, _ = fmt.Fprintf(w, `{"totalCount":2,"serviceAccounts":[%s]}`, accounts)
			case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/serviceaccounts/"):
				w.WriteHeader(deleteStatus)
				_, _ = w.Write([]byte(`{"message":"done"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(ts.Close)

		return NewClient(strings.TrimPrefix(ts.URL, "http://")), func() []string {
			mu.Lock()
			defer mu.Unlock()
			return calls
		}
	}

	t.Run("deletes only the account with exactly that name", func(t *testing.T) {
		t.Parallel()

		c, calls := newServer(t, `{"id":7,"name":"ai-agent-ci-bot-2"},{"id":8,"name":"ai-agent-ci-bot"}`, http.StatusOK)

		require.NoError(t, c.DeleteServiceAccountByName(context.Background(), "ai-agent-ci-bot", http.Header{}))
		assert.Equal(t, []string{
			"GET /api/serviceaccounts/search?query=ai-agent-ci-bot",
			"DELETE /api/serviceaccounts/8?",
		}, calls())
	})

	t.Run("an account that does not exist is not an error", func(t *testing.T) {
		t.Parallel()

		c, calls := newServer(t, `{"id":7,"name":"ai-agent-ci-bot-2"}`, http.StatusOK)

		require.NoError(t, c.DeleteServiceAccountByName(context.Background(), "ai-agent-ci-bot", http.Header{}))
		assert.Len(t, calls(), 1)
	})

	t.Run("reports a failed delete", func(t *testing.T) {
		t.Parallel()

		c, _ := newServer(t, `{"id":8,"name":"ai-agent-ci-bot"}`, http.StatusForbidden)

		assert.Error(t, c.DeleteServiceAccountByName(context.Background(), "ai-agent-ci-bot", http.Header{}))
	})
}

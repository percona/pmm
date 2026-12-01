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

package home

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pmmmcp "github.com/percona/pmm/managed/services/mcp"
)

func TestConnectLoopbackSendsCallerHeaders(t *testing.T) {
	t.Parallel()

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		DisableLocalhostProtection: true,
	})
	var mu sync.Mutex
	var got []http.Header
	var hosts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Clone())
		hosts = append(hosts, r.Host)
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	h.Set("Cookie", "grafana_session=xyz")
	h.Set("X-Forwarded-Host", "pmm.example.com")
	h.Set("X-Forwarded-Proto", "https")
	h.Set("X-Other", "dropped")

	session, err := connectLoopback(srv.URL)(t.Context(), h)
	require.NoError(t, err)
	_, err = session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	_ = session.Close()

	mu.Lock()
	defer mu.Unlock()
	require.NotEmpty(t, got)
	for _, host := range hosts {
		assert.Equal(t, "pmm.example.com", host)
	}
	for _, rh := range got {
		assert.Equal(t, "Basic abc", rh.Get("Authorization"))
		assert.Equal(t, "grafana_session=xyz", rh.Get("Cookie"))
		assert.Equal(t, "pmm.example.com", rh.Get("X-Forwarded-Host"))
		assert.Equal(t, "https", rh.Get("X-Forwarded-Proto"))
		assert.Equal(t, "1", rh.Get(pmmmcp.HomeAssistantHeader))
		assert.Empty(t, rh.Get("X-Other"))
	}
}

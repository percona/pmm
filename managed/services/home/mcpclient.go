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
	"context"
	"net/http"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pmmmcp "github.com/percona/pmm/managed/services/mcp"
	"github.com/percona/pmm/version"
)

// defaultMCPEndpoint is PMM's MCP endpoint behind nginx's plain-HTTP loopback listener.
const defaultMCPEndpoint = pmmmcp.DefaultLoopbackURL + "mcp"

// callerHeaders are the headers of the caller that PMM's MCP server needs: the credentials and the public address.
var callerHeaders = []string{"Authorization", "Cookie", "X-Forwarded-Host", "X-Forwarded-Proto"}

// connectFunc opens a session with PMM's MCP server as the caller whose request headers are h.
type connectFunc func(ctx context.Context, h http.Header) (toolSession, error)

// callerTransport sends the caller's headers and public host with every MCP request and marks it as made by the
// Home assistant.
type callerTransport struct {
	header http.Header
}

func (t callerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for _, k := range callerHeaders {
		v := t.header.Values(k)
		if len(v) > 0 {
			req.Header[k] = slices.Clone(v)
		}
	}
	// nginx's /mcp location passes the Host on as X-Forwarded-Host, which the links in tool results are built from.
	host := t.header.Get("X-Forwarded-Host")
	if host != "" {
		req.Host = host
	}
	req.Header.Set(pmmmcp.HomeAssistantHeader, "1")
	return http.DefaultTransport.RoundTrip(req)
}

// connectLoopback connects to the MCP server at endpoint.
func connectLoopback(endpoint string) connectFunc {
	return func(ctx context.Context, h http.Header) (toolSession, error) {
		client := mcp.NewClient(&mcp.Implementation{Name: "pmm-home-assistant", Version: version.Version}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:             endpoint,
			HTTPClient:           &http.Client{Transport: callerTransport{header: h}},
			DisableStandaloneSSE: true,
		}, nil)
		if err != nil {
			return nil, err
		}
		return session, nil
	}
}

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

package mcp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/api/actions/v1/json/client/actions_service"
)

// connectionsRoute is the route of getClientConnections.
const connectionsRoute = "POST /v1/actions:getClientConnections"

// connectionsRoutes returns the routes of a call of pmm_client_connections that getClientConnections answers with fx.
func connectionsRoutes(fx fixture) map[string]fixture {
	return withRoutes(inventoryRoutes(), map[string]fixture{connectionsRoute: fx})
}

func TestClientConnectionsTool(t *testing.T) {
	t.Parallel()

	window := "from=" + ms(testNow.Add(-time.Hour)) + "&to=" + ms(testNow)

	t.Run("MySQL", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{file: "client_connections.json"}))
		res := callTool(t, connect(t, newQANService(t, fake, false)), "pmm_client_connections", map[string]any{"service_id": "svc-1", "limit": 2})
		text := textOf(t, res)
		require.False(t, res.IsError, text)

		pmmURL := "https://pmm.example.com/graph/d/mysql-instance-summary?var-service_name=shop-mysql&" + window
		assert.Equal(t, "Client connections of shop-mysql (mysql) now: 43 open, 40 of them idle.\n"+
			"- user=shop | host=10.0.0.5 | program=orders worker | open=40 | idle=38 | longest_idle=620s | total_connections=9000\n"+
			"- user=pmm | host=localhost | program=unknown | open=3 | idle=2 | longest_idle=5s | total_connections=150000\n"+
			"showing 2 of 3 clients; pass a higher limit, at most 200, for more\n"+
			mysqlTotalsNote+"\n\n[View this service in PMM ↗]("+pmmURL+")", text)
		assert.Equal(t, connectionsResult{
			ServiceName: "shop-mysql", Engine: engineMySQL, Connections: 43, Idle: 40, TotalClients: 3, Truncated: true,
			Clients: []connectionClient{
				{User: "shop", Host: "10.0.0.5", Program: "orders\nworker", Connections: 40, Idle: 38, LongestIdleSeconds: 620, TotalConnections: 9000},
				{User: "pmm", Host: "localhost", Connections: 3, Idle: 2, LongestIdleSeconds: 5, TotalConnections: 150000},
			},
			Note: mysqlTotalsNote, PMMURL: pmmURL,
		}, structured[connectionsResult](t, res))

		fake.assertForwardedAuth(t)
		requests := fake.requestsTo("/v1/actions:getClientConnections")
		require.Len(t, requests, 1)
		assert.Equal(t, actions_service.GetClientConnectionsBody{ServiceID: "svc-1"}, unmarshalBody[actions_service.GetClientConnectionsBody](t, requests[0]))
	})

	t.Run("PostgreSQL", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{body: []byte(`{"clients": [{"user": "app", "host": "", "program": "psql",
			"connections": "3", "idle": "2", "idle_in_transaction": "1", "longest_idle_seconds": "40", "total_connections": "0"}]}`)}))
		text, isError := callText(t, connect(t, newQANService(t, fake, false)), "pmm_client_connections", map[string]any{"service_id": "svc-2"})
		require.False(t, isError, text)
		assert.Equal(t, "Client connections of shop-postgres (postgresql) now: 3 open, 2 of them idle.\n"+
			"- user=app | host=local socket | program=psql | open=3 | idle=2 | idle_in_transaction=1 | longest_idle=40s\n\n"+
			"[View this service in PMM ↗](https://pmm.example.com/graph/d/postgresql-instance-summary?var-service_name=shop-postgres&"+window+")", text)
	})

	t.Run("RefusedInput", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{file: "client_connections.json"}))
		session := connect(t, newQANService(t, fake, false))
		for _, tc := range []struct {
			args map[string]any
			want string
		}{
			{map[string]any{"service_id": ""}, "error: invalid_input\nservice_id is required"},
			{map[string]any{"service_id": "svc-1", "limit": 201}, "error: invalid_input\nlimit must be between 1 and 200; got 201"},
			{
				map[string]any{"service_id": "svc-mongo"},
				"error: invalid_input\npmm_client_connections covers MySQL and PostgreSQL services; service 'shop-mongo' is mongodb",
			},
		} {
			text, isError := callText(t, session, "pmm_client_connections", tc.args)
			assert.True(t, isError)
			assert.Equal(t, tc.want, text)
		}
		assert.Empty(t, fake.requestsTo("/v1/actions:getClientConnections"))
	})

	for name, tc := range map[string]struct {
		fx   fixture
		want string
	}{
		"Viewer": {
			fixture{body: []byte(`{"code": 7, "message": "Access denied"}`), status: http.StatusForbidden},
			"error: unauthorized\nPMM returned 403 on POST /v1/actions:getClientConnections: Access denied\n" + connectionsForbiddenRemediation,
		},
		"MissingGrant": {
			fixture{body: []byte(`{"code": 9, "message": "The query for client connections failed: Error 1142 (42000): ` +
				`SELECT command denied to user 'pmm'@'localhost' for table 'accounts'"}`), status: http.StatusBadRequest},
			"error: insufficient_privileges\nThe query for client connections failed: Error 1142 (42000): " +
				"SELECT command denied to user 'pmm'@'localhost' for table 'accounts'",
		},
		"AgentNotConnected": {
			fixture{body: []byte(`{"code": 9, "message": "pmm-agent with ID pa1 is not currently connected"}`), status: http.StatusBadRequest},
			"error: agent_unreachable\nPMM returned 400 on POST /v1/actions:getClientConnections: pmm-agent with ID pa1 is not currently connected",
		},
		"PerformanceSchemaOff": {
			fixture{body: []byte(`{"code": 9, "message": "MySQL's Performance Schema has no accounts"}`), status: http.StatusBadRequest},
			"error: invalid_input\nPMM returned 400 on POST /v1/actions:getClientConnections: MySQL's Performance Schema has no accounts",
		},
		"QueryTooSlow": {
			fixture{body: []byte(`{"code": 4, "message": "The query for client connections did not finish within 15s"}`), status: http.StatusGatewayTimeout},
			"error: timeout\nThe query for client connections did not finish within 15s",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := newFakePMM(t, connectionsRoutes(tc.fx))
			text, isError := callText(t, connect(t, newQANService(t, fake, false)), "pmm_client_connections", map[string]any{"service_id": "svc-1"})
			assert.True(t, isError)
			assert.Equal(t, tc.want, text)
		})
	}

	t.Run("ActionTimeout", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{block: true}))
		s := newQANService(t, fake, false)
		s.actionTimeout = 300 * time.Millisecond
		text, isError := callText(t, connect(t, s), "pmm_client_connections", map[string]any{"service_id": "svc-1"})
		assert.True(t, isError)
		assert.Equal(t, "error: timeout\nthe query for client connections did not finish within 300ms (PMM_MCP_ACTION_TIMEOUT)", text)
	})
}

// TestClientConnectionsLimits pins that the service lookup takes a metric-call slot, released before the live part, and
// the live part the service's and the caller's live-inspection slots.
func TestClientConnectionsLimits(t *testing.T) {
	t.Parallel()

	key := keyOf(callerAuth{authorization: testToken})
	args := map[string]any{"service_id": "svc-1"}

	t.Run("SlotReleasedBeforeLive", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{file: "client_connections.json"}))
		s := newQANService(t, fake, false)
		held := watchSlots(fake, s, key)
		text, isError := callText(t, connect(t, s), "pmm_client_connections", args)
		require.False(t, isError, text)
		held.assertReleasedBeforeLive(t)
		assertLimitersEmpty(t, s)
	})

	t.Run("OnePerService", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, connectionsRoutes(fixture{file: "client_connections.json"}))
		s := newQANService(t, fake, false)
		s.slotWait = 50 * time.Millisecond
		release, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		t.Cleanup(release)

		text, isError := callText(t, connect(t, s), "pmm_client_connections", args)
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "a live-inspection call on this service is still in flight")
		assert.Empty(t, fake.requestsTo("/v1/actions:getClientConnections"))
	})
}

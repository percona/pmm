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
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	connectionsDefaultLimit = 20
	connectionsMaxLimit     = 200

	// Starts pmm-managed's message when the query for client connections fails in the database, whose error follows.
	connectionsQueryFailed = "The query for client connections failed: "

	connectionsForbiddenRemediation = "Names of clients need the Editor role in PMM. Ask an Editor or an Admin to run this, or use what a Viewer can read: " +
		"pmm_top_queries with group_by username or client_host shows who runs queries, and pmm_service_health and pmm_query_metrics " +
		"how many connections are open"

	mysqlTotalsNote = "total_connections counts per user and host since MySQL started: it repeats on each program of the same user and host, " +
		"so never add it up over rows, and it doesn't tell when they were opened. A monitoring user, such as PMM's own, has a high total normally."
)

type connectionsInput struct {
	ServiceID string `json:"service_id" jsonschema:"Service id from pmm_inventory; a MySQL or PostgreSQL service"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum clients to return; default 20, maximum 200"`
}

// connectionsResult is the result of pmm_client_connections.
type connectionsResult struct {
	ServiceName  string             `json:"service_name" jsonschema:"Untrusted. Service name."`
	Engine       string             `json:"engine" jsonschema:"Engine: mysql or postgresql."`
	Connections  int64              `json:"connections" jsonschema:"Connections open now, of all clients."`
	Idle         int64              `json:"idle" jsonschema:"Those of the open connections that run nothing now, of all clients."`
	TotalClients int                `json:"total_clients" jsonschema:"Number of clients, 1000 at most; more than clients holds when truncated."`
	Truncated    bool               `json:"truncated" jsonschema:"Set when limit left clients out."`
	Clients      []connectionClient `json:"clients" jsonschema:"The clients, those with the most open connections first."`
	Note         string             `json:"note,omitempty" jsonschema:"How to read total_connections; MySQL only."`
	PMMURL       string             `json:"pmm_url" jsonschema:"Link to the service's dashboard in PMM, over the last hour."`
}

// connectionClient is one client of a pmm_client_connections result. It has the fields of clientConnections, in order.
type connectionClient struct {
	User               string `json:"user" jsonschema:"Untrusted. Database user."`
	Host               string `json:"host" jsonschema:"Untrusted. Host name or address of the client; empty for a local socket of PostgreSQL."`
	Program            string `json:"program" jsonschema:"Untrusted. Name that the client gave its program; empty when unknown, as without an open connection on MySQL."`
	Connections        int64  `json:"connections" jsonschema:"Connections open now."`
	Idle               int64  `json:"idle" jsonschema:"Those of the open connections that run nothing now, idle_in_transaction included."`
	IdleInTransaction  int64  `json:"idle_in_transaction" jsonschema:"Those that keep a transaction open and run nothing. PostgreSQL only: 0 on MySQL."`
	LongestIdleSeconds int64  `json:"longest_idle_seconds" jsonschema:"How long the longest idle connection has been idle."`
	TotalConnections   int64  `json:"total_connections" jsonschema:"MySQL only: opened by this user and host since its start. Repeats on each program: never sum it."`
}

func (r connectionsResult) render() string {
	view := link("View this service in PMM", r.PMMURL)
	lines := []string{fmt.Sprintf("Client connections of %s (%s) now: %d open, %d of them idle.", oneLine(r.ServiceName), r.Engine, r.Connections, r.Idle)}
	if len(r.Clients) == 0 {
		lines = append(lines, "No client is connected.")
	}
	for _, c := range r.Clients {
		row := fmt.Sprintf("- user=%s | host=%s | program=%s | open=%d | idle=%d", oneLine(c.User), cmp.Or(oneLine(c.Host), "local socket"),
			cmp.Or(oneLine(c.Program), "unknown"), c.Connections, c.Idle)
		if r.Engine == enginePostgreSQL {
			row += fmt.Sprintf(" | idle_in_transaction=%d", c.IdleInTransaction)
		}
		row += fmt.Sprintf(" | longest_idle=%ds", c.LongestIdleSeconds)
		if r.Engine == engineMySQL {
			row += fmt.Sprintf(" | total_connections=%d", c.TotalConnections)
		}
		lines = append(lines, row)
	}
	if r.Truncated {
		lines = append(lines, fmt.Sprintf("showing %d of %d clients; pass a higher limit, at most %d, for more", len(r.Clients), r.TotalClients, connectionsMaxLimit))
	}
	if r.Note != "" {
		lines = append(lines, r.Note)
	}
	return strings.Join(lines, "\n") + "\n\n" + view
}

func (s *Service) registerConnectionsTool(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_client_connections",
		Title: "Client connections",
		Description: "Name who holds the connections of a MySQL or PostgreSQL service now: user, client host and program, with open and " +
			"idle connections, read live by the PMM agent. Use it when connections are high or run out. After a surge on MySQL it still " +
			"tells who opened many: total_connections counts per user and host since MySQL started and includes closed ones; pass " +
			"limit 200, since clients without open connections come last. total_connections repeats on each program of the same user " +
			"and host, so never add it up over rows; it has no time, and a monitoring user, such as PMM's own, has a high one normally. " +
			"Needs the Editor role.",
		Annotations: readOnly("Client connections"),
	}, s.clientConnections)
}

func (s *Service) clientConnections(ctx context.Context, req *mcp.CallToolRequest, in connectionsInput) (connectionsResult, error) {
	if in.ServiceID == "" {
		return connectionsResult{}, newToolError(codeInvalidInput, "service_id is required")
	}
	err := checkPage(0, in.Limit, connectionsMaxLimit)
	if err != nil {
		return connectionsResult{}, err
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	// One PMM_MCP_ACTION_TIMEOUT bounds the whole call, lookup and query alike.
	ctx, cancel := context.WithTimeout(ctx, s.actionTimeout)
	defer cancel()

	releaseLookup, err := s.startMetricCall(ctx, auth)
	if err != nil {
		return connectionsResult{}, err
	}
	defer releaseLookup()
	svc, err := s.findService(ctx, auth, s.lastHour(), in.ServiceID, "")
	releaseLookup()
	if err != nil {
		return connectionsResult{}, err
	}
	if svc.Engine != engineMySQL && svc.Engine != enginePostgreSQL {
		return connectionsResult{}, newToolError(codeInvalidInput,
			"pmm_client_connections covers MySQL and PostgreSQL services; service '%s' is %s", oneLine(svc.ServiceName), svc.Engine)
	}

	release, err := s.startLive(ctx, auth, svc.ServiceID)
	if err != nil {
		return connectionsResult{}, err
	}
	defer release()
	rows, err := s.api.GetClientConnections(ctx, auth, svc.ServiceID)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return connectionsResult{}, newToolError(codeTimeout, "the query for client connections did not finish within %s (PMM_MCP_ACTION_TIMEOUT)", s.actionTimeout)
	}
	if err != nil {
		return connectionsResult{}, connectionsError(err)
	}

	clients, pg := paginate(rows, 0, in.Limit, connectionsDefaultLimit)
	now := s.now()
	r := connectionsResult{
		ServiceName:  svc.ServiceName,
		Engine:       svc.Engine,
		TotalClients: pg.Total,
		Truncated:    pg.Truncated,
		Clients:      make([]connectionClient, len(clients)),
		PMMURL:       serviceWindowURL(s.publicBaseURL(ctx, req.Extra.Header), svc, now.Add(-hourWindow), now),
	}
	if svc.Engine == engineMySQL {
		r.Note = mysqlTotalsNote
	}
	for _, row := range rows {
		r.Connections += row.Connections
		r.Idle += row.Idle
	}
	for i, c := range clients {
		r.Clients[i] = connectionClient(c)
	}
	return r, nil
}

// connectionsError refines the generic HTTP mapping for getClientConnections: a role that is too low gets another way,
// and a failed query the code of the database's error.
func connectionsError(err error) error {
	se, ok := errors.AsType[*statusError](err)
	if !ok {
		return err
	}
	switch se.status {
	case http.StatusForbidden:
		return newToolError(codeUnauthorized, "%s\n%s", se, connectionsForbiddenRemediation)
	case http.StatusGatewayTimeout:
		return newToolError(codeTimeout, "%s", se.message)
	}
	dbError, ok := strings.CutPrefix(se.message, connectionsQueryFailed)
	if ok {
		// The query is PMM's own and holds no value of the user's data, so its error is not masked.
		te := mapActionError(dbError, false)
		return newToolError(te.code, "%s%s", connectionsQueryFailed, te.message)
	}
	return mapActionStartError(err)
}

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

package grpc

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	actionsv1 "github.com/percona/pmm/api/actions/v1"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	clientConnectionsTimeout      = 15 * time.Second
	clientConnectionsPollInterval = 300 * time.Millisecond

	// Reading information_schema.processlist can block other queries, so the query uses the Performance Schema, whose
	// accounts table also has the clients that closed all their connections. The SELECT is added by pmm-agent.
	mysqlClientConnectionsQuery = `a.USER AS user, a.HOST AS host, COALESCE(p.ATTR_VALUE, '') AS program,
	COUNT(t.THREAD_ID) AS connections,
	COALESCE(SUM(t.PROCESSLIST_COMMAND = 'Sleep'), 0) AS idle,
	COALESCE(MAX(IF(t.PROCESSLIST_COMMAND = 'Sleep', t.PROCESSLIST_TIME, NULL)), 0) AS longest_idle_seconds,
	MAX(a.TOTAL_CONNECTIONS) AS total_connections
FROM performance_schema.accounts a
LEFT JOIN performance_schema.threads t
	ON t.PROCESSLIST_USER = a.USER AND t.PROCESSLIST_HOST = a.HOST AND t.TYPE = 'FOREGROUND'
LEFT JOIN performance_schema.session_connect_attrs p
	ON p.PROCESSLIST_ID = t.PROCESSLIST_ID AND p.ATTR_NAME = 'program_name'
WHERE a.USER IS NOT NULL AND a.USER <> 'event_scheduler'
GROUP BY a.USER, a.HOST, program
ORDER BY connections DESC, total_connections DESC
LIMIT 1000`

	// The SELECT is added by pmm-agent, which refuses a semicolon.
	postgresqlClientConnectionsQuery = `usename AS user, host(client_addr) AS host, application_name AS program,
	count(*) AS connections,
	count(*) FILTER (WHERE state IN ('idle', 'idle in transaction', 'idle in transaction (aborted)')) AS idle,
	count(*) FILTER (WHERE state IN ('idle in transaction', 'idle in transaction (aborted)')) AS idle_in_transaction,
	COALESCE(max(extract(epoch FROM now() - state_change))
		FILTER (WHERE state IN ('idle', 'idle in transaction', 'idle in transaction (aborted)')), 0)::bigint AS longest_idle_seconds
FROM pg_stat_activity
WHERE datname IS NOT NULL AND pid <> pg_backend_pid()
GROUP BY usename, client_addr, application_name
ORDER BY connections DESC
LIMIT 1000`
)

// GetClientConnections returns the users, hosts and programs that are connected to a MySQL or PostgreSQL service.
func (s *actionsServer) GetClientConnections(
	ctx context.Context,
	req *actionsv1.GetClientConnectionsRequest,
) (*actionsv1.GetClientConnectionsResponse, error) {
	service, err := models.FindServiceByID(s.db.WithContext(ctx), req.ServiceId)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, clientConnectionsTimeout)
	defer cancel()

	var output string
	switch service.ServiceType {
	case models.MySQLServiceType:
		output, err = s.mysqlClientConnections(ctx, req)
	case models.PostgreSQLServiceType:
		output, err = s.postgresqlClientConnections(ctx, req)
	default:
		return nil, status.Errorf(codes.InvalidArgument,
			"PMM reads client connections of MySQL and PostgreSQL services only; this service is %s", service.ServiceType)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.Errorf(status.FromContextError(ctx.Err()).Code(),
				"The query for client connections did not finish within %s", clientConnectionsTimeout)
		}
		return nil, err
	}

	clients, err := decodeClientConnections(output)
	if err != nil {
		return nil, fmt.Errorf("failed to decode client connections: %w", err)
	}
	if len(clients) == 0 && service.ServiceType == models.MySQLServiceType {
		return nil, status.Error(codes.FailedPrecondition,
			"MySQL's Performance Schema has no accounts, so it is off: set performance_schema=ON and restart MySQL to see client connections")
	}
	return &actionsv1.GetClientConnectionsResponse{Clients: clients}, nil
}

func (s *actionsServer) mysqlClientConnections(ctx context.Context, req *actionsv1.GetClientConnectionsRequest) (string, error) {
	res, dsn, files, tdp, err := s.prepareServiceActionWithFiles(req.ServiceId, req.PmmAgentId, "")
	if err != nil {
		return "", err
	}
	defer s.deleteActionResult(res)

	exporters, err := models.FindAgents(s.db.WithContext(ctx), models.AgentFilters{
		ServiceID:  req.ServiceId,
		PMMAgentID: res.PMMAgentID,
		AgentType:  new(models.MySQLdExporterType),
	})
	if err != nil {
		return "", err
	}
	if len(exporters) != 1 {
		return "", status.Errorf(codes.FailedPrecondition, "The service must have one MySQL exporter agent; it has %d", len(exporters))
	}

	err = s.queries.StartMySQLQuerySelectAction(ctx, res.ID, res.PMMAgentID, dsn, mysqlClientConnectionsQuery, files, tdp, exporters[0].TLSSkipVerify)
	if err != nil {
		return "", err
	}
	return s.waitForActionOutput(ctx, res.ID)
}

func (s *actionsServer) postgresqlClientConnections(ctx context.Context, req *actionsv1.GetClientConnectionsRequest) (string, error) {
	res, dsn, err := s.prepareServiceAction(req.ServiceId, req.PmmAgentId, "")
	if err != nil {
		return "", err
	}
	defer s.deleteActionResult(res)

	err = s.queries.StartPostgreSQLQuerySelectAction(ctx, res.ID, res.PMMAgentID, dsn, postgresqlClientConnectionsQuery)
	if err != nil {
		return "", err
	}
	return s.waitForActionOutput(ctx, res.ID)
}

// deleteActionResult takes no context, so that it also runs after the request ended.
func (s *actionsServer) deleteActionResult(res *models.ActionResult) {
	err := s.db.Delete(res)
	if err != nil {
		s.l.Warnf("Failed to delete action result %s: %s.", res.ID, err)
	}
}

// waitForActionOutput returns the output of an action when it is done, or its error.
func (s *actionsServer) waitForActionOutput(ctx context.Context, id string) (string, error) {
	ticker := time.NewTicker(clientConnectionsPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return "", ctx.Err()
		}

		res, err := models.FindActionResultByID(s.db.WithContext(ctx), id)
		if err != nil {
			return "", err
		}
		if !res.Done {
			continue
		}
		if res.Error != "" {
			// The MCP endpoint reads the database's error after this prefix.
			return "", status.Errorf(codes.FailedPrecondition, "The query for client connections failed: %s", res.Error)
		}
		return res.Output, nil
	}
}

// decodeClientConnections reads the output of a query for client connections.
func decodeClientConnections(output string) ([]*actionsv1.ClientConnections, error) {
	rows, err := agentv1.UnmarshalActionQueryResult([]byte(output))
	if err != nil {
		return nil, err
	}

	clients := make([]*actionsv1.ClientConnections, len(rows))
	for i, row := range rows {
		c := &actionsv1.ClientConnections{
			User:    columnText(row["user"]),
			Host:    columnText(row["host"]),
			Program: columnText(row["program"]),
		}
		for column, field := range map[string]*int64{
			"connections":          &c.Connections,
			"idle":                 &c.Idle,
			"idle_in_transaction":  &c.IdleInTransaction,
			"longest_idle_seconds": &c.LongestIdleSeconds,
			"total_connections":    &c.TotalConnections,
		} {
			*field, err = columnNumber(row[column])
			if err != nil {
				return nil, fmt.Errorf("column %s: %w", column, err)
			}
		}
		clients[i] = c
	}
	return clients, nil
}

// columnText returns a column's value as valid UTF-8, which a protobuf string must be, and NULL as an empty string.
func columnText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case []byte:
		return strings.ToValidUTF8(string(v), "?")
	default:
		return strings.ToValidUTF8(fmt.Sprint(v), "?")
	}
}

// columnNumber returns a column's value, which MySQL sends as text when it is a sum; NULL and a missing column are 0.
func columnNumber(value any) (int64, error) {
	if value == nil {
		return 0, nil
	}
	v, err := strconv.ParseFloat(columnText(value), 64)
	return int64(v), err
}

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
	"database/sql/driver"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	actionsv1 "github.com/percona/pmm/api/actions/v1"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/managed/utils/tests"
)

// connectionsTest is a server whose database holds one service and the agents that monitor it.
type connectionsTest struct {
	server  *actionsServer
	sql     sqlmock.Sqlmock
	queries *mockQueryActions
	service *models.Service
}

func newConnectionsTest(t *testing.T, serviceType models.ServiceType) *connectionsTest {
	t.Helper()

	// The encrypted columns of an agent need the default cipher.
	testdb.SetupEncryption(t)
	sqlDB, sqlMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		sqlMock.ExpectClose()
		require.NoError(t, sqlDB.Close())
		require.NoError(t, sqlMock.ExpectationsWereMet())
	})
	queries := newMockQueryActions(t)
	return &connectionsTest{
		server: &actionsServer{
			queries: queries,
			db:      reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
			l:       logrus.WithField("test", t.Name()),
		},
		sql:     sqlMock,
		queries: queries,
		service: &models.Service{
			ServiceID: "s1", ServiceType: serviceType, ServiceName: "db1", NodeID: "n1", Address: new("127.0.0.1"), Port: new(uint16(3306)),
		},
	}
}

func rowsOf(view reform.View, records ...reform.Struct) *sqlmock.Rows {
	rows := sqlmock.NewRows(view.Columns())
	for _, record := range records {
		values := record.Values()
		row := make([]driver.Value, len(values))
		for i, v := range values {
			row[i] = v
		}
		rows.AddRow(row...)
	}
	return rows
}

func (c *connectionsTest) expectService() {
	c.sql.ExpectQuery(`FROM "services"`).WithArgs("s1").WillReturnRows(rowsOf(models.ServiceTable, c.service))
}

func (c *connectionsTest) expectPMMAgent() {
	c.sql.ExpectQuery(`FROM "agents"`).WithArgs("pa1").
		WillReturnRows(rowsOf(models.AgentTable, &models.Agent{AgentID: "pa1", AgentType: models.PMMAgentType, Version: new("3.5.0")}))
}

func (c *connectionsTest) expectAgentsOfType(agentType models.AgentType, agents ...reform.Struct) {
	c.expectPMMAgent()
	c.expectService()
	c.sql.ExpectQuery(`FROM "agents"`).WithArgs("pa1", "s1", agentType).WillReturnRows(rowsOf(models.AgentTable, agents...))
}

// expectPreparation expects the queries that find the pmm-agent and the DSN and that create the action's result.
func (c *connectionsTest) expectPreparation(agentType models.AgentType) {
	agent := &models.Agent{AgentID: "a1", AgentType: agentType, PMMAgentID: new("pa1"), ServiceID: new("s1"), Username: new(models.AgentUsername("pmm"))}
	c.expectService()
	c.sql.ExpectBegin()
	if c.service.ServiceType == models.MySQLServiceType {
		c.expectService()
	}
	c.expectService()
	c.sql.ExpectQuery(`FROM "agents"`).WithArgs("s1").WillReturnRows(rowsOf(models.AgentTable, agent))
	c.sql.ExpectQuery(`FROM "agents"`).WithArgs(nil, "pa1").
		WillReturnRows(rowsOf(models.AgentTable, &models.Agent{AgentID: "pa1", AgentType: models.PMMAgentType}))
	c.expectService()
	if c.service.ServiceType == models.PostgreSQLServiceType {
		c.expectPMMAgent()
	}
	c.expectAgentsOfType(agentType, agent)
	c.expectPMMAgent()
	c.sql.ExpectQuery(`INSERT INTO "action_results"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("action-1"))
	c.sql.ExpectCommit()
}

func (c *connectionsTest) expectMySQLStart() *mock.Call {
	c.expectPreparation(models.QANMySQLSlowlogAgentType)
	c.expectAgentsOfType(models.MySQLdExporterType, &models.Agent{AgentID: "e1", AgentType: models.MySQLdExporterType, TLSSkipVerify: true})
	return c.queries.On("StartMySQLQuerySelectAction", mock.Anything, "action-1", "pa1",
		"pmm@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s", mysqlClientConnectionsQuery, map[string]string(nil), &models.DelimiterPair{Left: "{{", Right: "}}"}, true).Once()
}

func (c *connectionsTest) expectPostgreSQLStart() {
	c.expectPreparation(models.QANPostgreSQLPgStatementsAgentType)
	c.queries.On("StartPostgreSQLQuerySelectAction", mock.Anything, "action-1", "pa1",
		"postgres://pmm@127.0.0.1:3306?connect_timeout=1&sslmode=disable", postgresqlClientConnectionsQuery).Return(nil).Once()
}

func (c *connectionsTest) expectResult(result *models.ActionResult) {
	c.sql.ExpectQuery(`FROM "action_results"`).WithArgs("action-1").WillReturnRows(rowsOf(models.ActionResultTable, result))
}

func (c *connectionsTest) expectResultDeleted() {
	c.sql.ExpectExec(`DELETE FROM "action_results"`).WithArgs("action-1").WillReturnResult(sqlmock.NewResult(0, 1))
}

func (c *connectionsTest) get(ctx context.Context) (*actionsv1.GetClientConnectionsResponse, error) {
	return c.server.GetClientConnections(ctx, &actionsv1.GetClientConnectionsRequest{ServiceId: "s1"})
}

func requireClients(t *testing.T, want []*actionsv1.ClientConnections, got *actionsv1.GetClientConnectionsResponse) {
	t.Helper()

	require.Len(t, got.Clients, len(want))
	for i := range want {
		require.True(t, proto.Equal(want[i], got.Clients[i]), "want %v, got %v", want[i], got.Clients[i])
	}
}

func queryOutput(t *testing.T, columns []string, rows ...[]any) string {
	t.Helper()

	b, err := agentv1.MarshalActionQuerySQLResult(columns, rows)
	require.NoError(t, err)
	return string(b)
}

var mysqlColumns = []string{"user", "host", "program", "connections", "idle", "longest_idle_seconds", "total_connections"}

func TestGetClientConnections(t *testing.T) {
	t.Parallel()

	t.Run("MySQL", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MySQLServiceType)
		c.expectMySQLStart().Return(nil)
		c.expectResult(&models.ActionResult{})
		c.expectResult(&models.ActionResult{Done: true, Output: queryOutput(t, mysqlColumns,
			[]any{"app", "10.0.0.1", "worker", int64(3), []byte("2"), int64(40), uint64(900)},
			[]any{"batch", "10.0.0.2", "", int64(0), "0", int64(0), int64(5000)})})
		c.expectResultDeleted()

		res, err := c.get(t.Context())
		require.NoError(t, err)
		requireClients(t, []*actionsv1.ClientConnections{
			{User: "app", Host: "10.0.0.1", Program: "worker", Connections: 3, Idle: 2, LongestIdleSeconds: 40, TotalConnections: 900},
			{User: "batch", Host: "10.0.0.2", TotalConnections: 5000},
		}, res)
	})

	t.Run("PostgreSQL", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.PostgreSQLServiceType)
		c.expectPostgreSQLStart()
		c.expectResult(&models.ActionResult{Done: true, Output: queryOutput(t,
			[]string{"user", "host", "program", "connections", "idle", "idle_in_transaction", "longest_idle_seconds"},
			[]any{"app", nil, "psql\xff", int64(3), int64(2), int64(1), float64(40)})})
		c.expectResultDeleted()

		res, err := c.get(t.Context())
		require.NoError(t, err)
		requireClients(t, []*actionsv1.ClientConnections{
			{User: "app", Program: "psql?", Connections: 3, Idle: 2, IdleInTransaction: 1, LongestIdleSeconds: 40},
		}, res)
	})

	t.Run("NoClientsOnPostgreSQL", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.PostgreSQLServiceType)
		c.expectPostgreSQLStart()
		c.expectResult(&models.ActionResult{Done: true, Output: queryOutput(t, []string{"user"})})
		c.expectResultDeleted()

		res, err := c.get(t.Context())
		require.NoError(t, err)
		assert.Empty(t, res.Clients)
	})

	t.Run("PerformanceSchemaOff", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MySQLServiceType)
		c.expectMySQLStart().Return(nil)
		c.expectResult(&models.ActionResult{Done: true, Output: queryOutput(t, mysqlColumns)})
		c.expectResultDeleted()

		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition,
			"MySQL's Performance Schema has no accounts, so it is off: set performance_schema=ON and restart MySQL to see client connections"), err)
	})

	t.Run("QueryFails", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MySQLServiceType)
		c.expectMySQLStart().Return(nil)
		c.expectResult(&models.ActionResult{Done: true, Error: "Error 1142 (42000): SELECT command denied to user 'pmm'@'localhost' for table 'accounts'"})
		c.expectResultDeleted()

		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "The query for client connections failed: "+
			"Error 1142 (42000): SELECT command denied to user 'pmm'@'localhost' for table 'accounts'"), err)
	})

	t.Run("AgentNotConnected", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MySQLServiceType)
		notConnected := status.New(codes.FailedPrecondition, "pmm-agent with ID pa1 is not currently connected")
		c.expectMySQLStart().Return(notConnected.Err())
		c.expectResultDeleted()

		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, notConnected, err)
	})

	t.Run("NoExporter", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MySQLServiceType)
		c.expectPreparation(models.QANMySQLSlowlogAgentType)
		c.expectAgentsOfType(models.MySQLdExporterType)
		c.expectResultDeleted()

		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "The service must have one MySQL exporter agent; it has 0"), err)
	})

	t.Run("OtherService", func(t *testing.T) {
		t.Parallel()

		c := newConnectionsTest(t, models.MongoDBServiceType)
		c.expectService()

		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument,
			"PMM reads client connections of MySQL and PostgreSQL services only; this service is mongodb"), err)
	})
}

func TestClientConnectionsTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c := newConnectionsTest(t, models.MySQLServiceType)
		c.expectMySQLStart().Run(func(args mock.Arguments) {
			<-args.Get(0).(context.Context).Done()
		}).Return(context.DeadlineExceeded)
		c.expectResultDeleted()

		start := time.Now()
		_, err := c.get(t.Context())
		tests.AssertGRPCError(t, status.New(codes.DeadlineExceeded, "The query for client connections did not finish within 15s"), err)
		assert.Equal(t, 15*time.Second, time.Since(start))
	})
}

func TestDecodeClientConnectionsErrors(t *testing.T) {
	t.Parallel()

	_, err := decodeClientConnections(queryOutput(t, []string{"connections"}, []any{"many"}))
	require.EqualError(t, err, `column connections: strconv.ParseFloat: parsing "many": invalid syntax`)

	_, err = decodeClientConnections("no protobuf")
	require.Error(t, err)
}

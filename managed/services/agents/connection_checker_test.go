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

package agents

import (
	"slices"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

func TestConnectionRequestUsesExporterConnectionTimeout(t *testing.T) {
	t.Parallel()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE .+ LIMIT 1`).
		WithArgs("pmm-agent-id").
		WillReturnError(reform.ErrNoRows)

	connectionTimeout := 7 * time.Second
	service := &models.Service{
		ServiceType:  models.MySQLServiceType,
		NodeID:       "node-id",
		Address:      new("127.0.0.1"),
		Port:         new(uint16(3306)),
		DatabaseName: "mysql",
	}
	agent := &models.Agent{
		AgentType:  models.MySQLdExporterType,
		PMMAgentID: new("pmm-agent-id"),
		Username:   new(models.AgentUsername("pmm-agent")),
		Password:   new(models.AgentPassword("password")),
		ExporterOptions: models.ExporterOptions{
			ConnectionTimeout: new(connectionTimeout),
		},
	}

	request, err := connectionRequest(db.Querier, service, agent)
	require.NoError(t, err)

	assert.Contains(t, request.Dsn, "timeout=7s")
	assert.Equal(t, 8*time.Second, request.Timeout.AsDuration())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestConnectionRequestDialTimeoutRoundsWholeSecondTimeoutsUp(t *testing.T) {
	t.Parallel()

	connectionTimeout := 1500 * time.Millisecond
	for _, tc := range []struct {
		serviceType models.ServiceType
		agentType   models.AgentType
	}{
		{
			serviceType: models.MySQLServiceType,
			agentType:   models.MySQLdExporterType,
		},
		{
			serviceType: models.PostgreSQLServiceType,
			agentType:   models.PostgresExporterType,
		},
	} {
		t.Run(string(tc.serviceType), func(t *testing.T) {
			t.Parallel()

			agent := &models.Agent{
				AgentType: tc.agentType,
				ExporterOptions: models.ExporterOptions{
					ConnectionTimeout: new(connectionTimeout),
				},
			}

			timeout := connectionCheckDialTimeout(nil, agent)
			assert.Equal(t, 2*time.Second, timeout)
		})
	}
}

func TestConnectionRequestDialTimeoutPostgreSQLCloudDefaults(t *testing.T) {
	t.Parallel()

	t.Run("Azure", func(t *testing.T) {
		t.Parallel()

		node := &models.Node{NodeType: models.RemoteAzureDatabaseNodeType}
		agent := &models.Agent{
			AgentType: models.PostgresExporterType,
		}

		timeout := connectionCheckDialTimeout(node, agent)
		assert.Equal(t, 5*time.Second, timeout)
	})

	t.Run("RDS", func(t *testing.T) {
		t.Parallel()

		sqlDB, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = mock.ExpectClose()
			assert.NoError(t, sqlDB.Close())
		})

		db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
		expectNodeQuery(mock, "node-id", models.RemoteRDSNodeType)

		service := &models.Service{
			NodeID: "node-id",
		}
		agent := &models.Agent{
			AgentType: models.PostgresExporterType,
		}

		node, err := models.FindNodeByID(db.Querier, service.NodeID)
		require.NoError(t, err)
		timeout := connectionCheckDialTimeout(node, agent)
		assert.Equal(t, 5*time.Second, timeout)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestConnectionRequestDialTimeoutMySQLCloudDefaults(t *testing.T) {
	t.Parallel()

	for _, nodeType := range []models.NodeType{models.RemoteRDSNodeType, models.RemoteAzureDatabaseNodeType} {
		t.Run(string(nodeType), func(t *testing.T) {
			t.Parallel()

			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() {
				_ = mock.ExpectClose()
				assert.NoError(t, sqlDB.Close())
			})

			db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
			mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE .+ LIMIT 1`).
				WithArgs("pmm-agent-id").
				WillReturnError(reform.ErrNoRows)
			expectNodeQuery(mock, "node-id", nodeType)

			service := &models.Service{
				ServiceType: models.MySQLServiceType,
				NodeID:      "node-id",
				Address:     new("1.2.3.4"),
				Port:        new(uint16(3306)),
			}
			agent := &models.Agent{
				AgentType:  models.MySQLdExporterType,
				PMMAgentID: new("pmm-agent-id"),
				Username:   new(models.AgentUsername("pmm-agent")),
				Password:   new(models.AgentPassword("password")),
			}

			request, err := connectionRequest(db.Querier, service, agent)
			require.NoError(t, err)

			assert.Contains(t, request.Dsn, "timeout=5s")
			assert.Equal(t, 6*time.Second, request.Timeout.AsDuration())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// expectNodeQuery expects models.FindNodeByID to load a Node with the given ID and type.
func expectNodeQuery(mock sqlmock.Sqlmock, nodeID string, nodeType models.NodeType) {
	nodeColumns := []string{
		"node_id", "node_type", "node_name", "machine_id", "distro", "node_model", "az", "custom_labels",
		"address", "instance_id", "created_at", "updated_at", "container_id", "container_name", "region", "is_pmm_server_node",
	}
	mock.ExpectQuery(`SELECT .+ FROM "nodes" WHERE .+ LIMIT 1`).
		WithArgs(nodeID).
		WillReturnRows(sqlmock.NewRows(nodeColumns).AddRow(
			nodeID,
			string(nodeType),
			"node-name",
			nil,
			"",
			"",
			"",
			nil,
			"1.2.3.4",
			"instance-id",
			time.Now(),
			time.Now(),
			nil,
			nil,
			nil,
			false,
		))
}

func TestConnectionRequestTimeoutUsesConnectionTimeoutOverhead(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 3*time.Second, requestTimeout(2*time.Second).AsDuration())
	assert.Equal(t, 11*time.Second, requestTimeout(10*time.Second).AsDuration())
}

// valkeyTLSRequestFixture holds a sqlmock-backed querier that knows no pmm-agent, plus a
// TLS Valkey service and exporter with skip-verify enabled, for the request builders under test.
type valkeyTLSRequestFixture struct {
	db      *reform.DB
	mock    sqlmock.Sqlmock
	service *models.Service
	agent   *models.Agent
}

func newValkeyTLSRequestFixture(t *testing.T) valkeyTLSRequestFixture {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE .+ LIMIT 1`).
		WithArgs("pmm-agent-id").
		WillReturnError(reform.ErrNoRows)

	return valkeyTLSRequestFixture{
		db:   db,
		mock: mock,
		service: &models.Service{
			ServiceType: models.ValkeyServiceType,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(6379)),
		},
		agent: &models.Agent{
			AgentType:     models.ValkeyExporterType,
			PMMAgentID:    new("pmm-agent-id"),
			Username:      new(models.AgentUsername("pmm-agent")),
			Password:      new(models.AgentPassword("password")),
			TLS:           true,
			TLSSkipVerify: true,
			ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem"},
		},
	}
}

func TestConnectionRequestValkeyForwardsTLSSettings(t *testing.T) {
	t.Parallel()
	f := newValkeyTLSRequestFixture(t)

	request, err := connectionRequest(f.db.Querier, f.service, f.agent)
	require.NoError(t, err)

	assert.True(t, request.Tls)
	assert.True(t, request.TlsSkipVerify)
	assert.Contains(t, request.Dsn, "rediss://")
	assert.Equal(t, map[string]string{"tlsCa": "ca-pem"}, request.TextFiles.Files)
	require.NoError(t, f.mock.ExpectationsWereMet())
}

// Skip-verify is the one setting that has to survive with no TLS material at all, since
// that is exactly the self-signed case it exists for.
func TestConnectionRequestValkeyForwardsSkipVerifyWithoutCertificates(t *testing.T) {
	t.Parallel()
	f := newValkeyTLSRequestFixture(t)
	f.agent.ValkeyOptions = models.ValkeyOptions{}

	request, err := connectionRequest(f.db.Querier, f.service, f.agent)
	require.NoError(t, err)

	assert.True(t, request.Tls)
	assert.True(t, request.TlsSkipVerify)
	assert.Empty(t, request.TextFiles.GetFiles())
	require.NoError(t, f.mock.ExpectationsWereMet())
}

// The check has to authenticate the same way the exporter will, so a row holding half a pair
// reaches pmm-agent with the certificate authority alone rather than with material it cannot use.
func TestConnectionRequestValkeyShipsIncompleteKeyPairAsCertificateAuthorityOnly(t *testing.T) {
	t.Parallel()

	for name, options := range map[string]models.ValkeyOptions{
		"cert without key": {SSLCa: "ca-pem", SSLCert: "cert-pem"},
		"key without cert": {SSLCa: "ca-pem", SSLKey: "key-pem"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newValkeyTLSRequestFixture(t)
			f.agent.ValkeyOptions = options

			request, err := connectionRequest(f.db.Querier, f.service, f.agent)
			require.NoError(t, err)

			assert.Equal(t, map[string]string{"tlsCa": "ca-pem"}, request.TextFiles.Files)
			require.NoError(t, f.mock.ExpectationsWereMet())
		})
	}
}

// Certificates supplied without TLS are ignored rather than applied, and the check must agree
// with the exporter on that or it would pass against a link the exporter cannot reproduce.
func TestConnectionRequestValkeyIgnoresCertificatesWithoutTLS(t *testing.T) {
	t.Parallel()
	f := newValkeyTLSRequestFixture(t)
	f.agent.TLS = false
	f.agent.ValkeyOptions = models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"}

	request, err := connectionRequest(f.db.Querier, f.service, f.agent)
	require.NoError(t, err)

	assert.False(t, request.Tls)
	assert.Contains(t, request.Dsn, "redis://")
	assert.NotContains(t, request.Dsn, "rediss://")
	assert.Empty(t, request.TextFiles.GetFiles())
	require.NoError(t, f.mock.ExpectationsWereMet())
}

// newProxySQLTLSRequestFixture returns a sqlmock-backed querier whose pmm-agent has the given version, or is
// unknown for an empty one, plus a TLS ProxySQL Service and exporter with TLS files and skip-verify.
func newProxySQLTLSRequestFixture(t *testing.T, pmmAgentVersion string) valkeyTLSRequestFixture {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})

	query := mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE .+ LIMIT 1`).WithArgs("pmm-agent-id")
	if pmmAgentVersion == "" {
		query.WillReturnError(reform.ErrNoRows)
	} else {
		row := pmmAgentRow("pmm-agent-id", true)
		row[slices.Index(models.AgentTable.Columns(), "version")] = pmmAgentVersion
		query.WillReturnRows(sqlmock.NewRows(models.AgentTable.Columns()).AddRow(row...))
	}

	return valkeyTLSRequestFixture{
		db:   reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
		mock: mock,
		service: &models.Service{
			ServiceType: models.ProxySQLServiceType,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(6032)),
		},
		agent: &models.Agent{
			AgentType:     models.ProxySQLExporterType,
			PMMAgentID:    new("pmm-agent-id"),
			Username:      new(models.AgentUsername("pmm-agent")),
			Password:      new(models.AgentPassword("password")),
			TLS:           true,
			TLSSkipVerify: true,
			MySQLOptions:  models.MySQLOptions{TLSCa: "ca-pem", TLSCert: "cert-pem", TLSKey: "key-pem"},
		},
	}
}

func TestConnectionRequestProxySQLForwardsTLSFiles(t *testing.T) {
	t.Parallel()
	f := newProxySQLTLSRequestFixture(t, "3.14.0")

	request, err := connectionRequest(f.db.Querier, f.service, f.agent)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{"tlsCa": "ca-pem", "tlsCert": "cert-pem", "tlsKey": "key-pem"}, request.TextFiles.Files)
	assert.True(t, request.TlsSkipVerify)
	assert.Equal(t, "pmm-agent:password@tcp(127.0.0.1:6032)/?timeout=2s&tls=custom", request.Dsn)
	require.NoError(t, f.mock.ExpectationsWereMet())
}

// The check connects the way the exporter will, so files the exporter doesn't get aren't sent either.
func TestConnectionRequestProxySQLKeepsUnusedTLSFiles(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		pmmAgentVersion string
		tls             bool
		dsn             string
	}{
		"unknown pmm-agent": {"", true, "pmm-agent:password@tcp(127.0.0.1:6032)/?timeout=2s&tls=skip-verify"},
		"older pmm-agent":   {"3.13.0", true, "pmm-agent:password@tcp(127.0.0.1:6032)/?timeout=2s&tls=skip-verify"},
		"TLS off":           {"3.14.0", false, "pmm-agent:password@tcp(127.0.0.1:6032)/?timeout=2s"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newProxySQLTLSRequestFixture(t, tc.pmmAgentVersion)
			f.agent.TLS = tc.tls

			request, err := connectionRequest(f.db.Querier, f.service, f.agent)
			require.NoError(t, err)

			assert.Empty(t, request.TextFiles.GetFiles())
			assert.Equal(t, tc.dsn, request.Dsn)
			require.NoError(t, f.mock.ExpectationsWereMet())
		})
	}
}

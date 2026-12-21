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
	"fmt"
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/version"
)

type PostgresExporterConfigTestSuite struct {
	suite.Suite

	pmmAgentVersion *version.Parsed
	postgresql      *models.Service
	exporter        *models.Agent
	expected        *agentv1.SetStateRequest_AgentProcess
	node            *models.Node
}

func (s *PostgresExporterConfigTestSuite) SetupTest() {
	s.pmmAgentVersion = version.MustParse("2.15.1")
	s.node = &models.Node{
		Address: "1.2.3.4",
	}
	s.postgresql = &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	s.exporter = &models.Agent{
		AgentID:       "agent-id",
		AgentType:     models.PostgresExporterType,
		Username:      new(models.AgentUsername("username")),
		Password:      new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		AgentPassword: new(models.AgentAgentPassword("agent-password")),
	}
	s.expected = &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
			"HTTP_AUTH=pmm:agent-password",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4.", "agent-password"},
	}
}

func (s *PostgresExporterConfigTestSuite) TestConfig() {
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(s.expected.Args, actual.Args)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().Equal(s.expected, actual)
}

func (s *PostgresExporterConfigTestSuite) TestDatabaseName() {
	s.Run("Set", func() {
		s.postgresql.DatabaseName = "db1"
		s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/db1?connect_timeout=2&sslmode=disable"

		s.exporter.ExporterOptions = models.ExporterOptions{}
		s.exporter.AzureOptions = models.AzureOptions{}
		s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

		actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
		s.Require().NoError(err, "Failed to create exporter config")

		s.Require().Equal(s.expected.Env, actual.Env)
	})

	s.Run("NotSet", func() {
		s.postgresql.DatabaseName = ""

		s.Require().PanicsWithValue("database name not set", func() {
			s.exporter.ExporterOptions = models.ExporterOptions{}
			s.exporter.AzureOptions = models.AzureOptions{}
			s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

			_, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
			s.Require().NoError(err, "Failed to create exporter config")
		})
	})
}

func (s *PostgresExporterConfigTestSuite) TestEmptyPassword() {
	s.exporter.Password = nil
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.Equal("DATA_SOURCE_NAME=postgres://username@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable", actual.Env[0])
}

func (s *PostgresExporterConfigTestSuite) TestEmptyUsername() {
	s.exporter.Username = nil
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.Equal("DATA_SOURCE_NAME=postgres://:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable", actual.Env[0])
}

func (s *PostgresExporterConfigTestSuite) TestEmptyUsernameAndPassword() {
	s.exporter.Username = nil
	s.exporter.Password = nil
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.Equal("DATA_SOURCE_NAME=postgres://1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable", actual.Env[0])
}

func (s *PostgresExporterConfigTestSuite) TestSocket() {
	s.exporter.Username = nil
	s.exporter.Password = nil
	s.postgresql.Address = nil
	s.postgresql.Port = nil
	s.postgresql.Socket = new("/var/run/postgres")
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.Equal("DATA_SOURCE_NAME=postgres:///postgres?connect_timeout=2&host=%2Fvar%2Frun%2Fpostgres&sslmode=disable", actual.Env[0])
}

func (s *PostgresExporterConfigTestSuite) TestDisabledCollectors() {
	s.pmmAgentVersion = version.MustParse("2.42.0")
	s.postgresql.Address = nil
	s.postgresql.Port = nil
	s.postgresql.Socket = new("/var/run/postgres")
	s.exporter.ExporterOptions = models.ExporterOptions{
		DisabledCollectors: []string{"custom_query.hr", "custom_query.hr.directory", "locks"},
	}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	expected := &agentv1.SetStateRequest_AgentProcess{
		Args: []string{
			"--auto-discover-databases",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory={{ .paths_base }}/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory={{ .paths_base }}/collectors/custom-queries/postgresql/medium-resolution",
			"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
			"--no-collector.database",
			"--no-collector.locks",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
			"--web.config={{ .TextFiles.webConfig }}",
		},
	}
	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(expected.Args, actual.Args)
}

func (s *PostgresExporterConfigTestSuite) TestEnabledCollectors() {
	s.pmmAgentVersion = version.MustParse("3.5.0")
	s.postgresql.Address = nil
	s.postgresql.Port = nil
	s.postgresql.Socket = new("/var/run/postgres")
	s.exporter.ExporterOptions = models.ExporterOptions{
		// locks runs by default, and the exporter of pmm-agent 3.5.0 has no stat_io.
		EnabledCollectors:  []string{"long_running_transactions", "locks", "stat_io", "postmaster"},
		DisabledCollectors: []string{"postmaster", "replication"},
	}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	expected := []string{
		"--auto-discover-databases",
		"--collect.custom_query.hr",
		"--collect.custom_query.hr.directory={{ .paths_base }}/collectors/custom-queries/postgresql/high-resolution",
		"--collect.custom_query.lr",
		"--collect.custom_query.lr.directory={{ .paths_base }}/collectors/custom-queries/postgresql/low-resolution",
		"--collect.custom_query.mr",
		"--collect.custom_query.mr.directory={{ .paths_base }}/collectors/custom-queries/postgresql/medium-resolution",
		"--collector.long_running_transactions",
		"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
		"--no-collector.database",
		"--no-collector.replication",
		"--web.listen-address=0.0.0.0:{{ .listen_port }}",
		"--web.config={{ .TextFiles.webConfig }}",
	}
	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(expected, actual.Args)

	// The exporter of pmm-agent 3.6.0 has stat_io.
	actual, err = postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, exposeSecrets, version.MustParse("3.6.0"), "")
	s.Require().NoError(err, "Failed to create exporter config")
	s.Require().Contains(actual.Args, "--collector.stat_io")
	requireNoDuplicateFlags(s.T(), actual.Args)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutRemoteRDSDefault() {
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=5&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteRDSNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutRemoteRDSCustom() {
	s.exporter.ExporterOptions = models.ExporterOptions{ConnectionTimeout: pointer.ToDuration(8 * time.Second)}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=8&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteRDSNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutRoundsUpSubSecondCustom() {
	s.exporter.ExporterOptions = models.ExporterOptions{ConnectionTimeout: pointer.ToDuration(1500 * time.Millisecond)}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().NotNil(s.exporter.ExporterOptions.ConnectionTimeout)
	s.Equal(1500*time.Millisecond, *s.exporter.ExporterOptions.ConnectionTimeout)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutAzureDefault() {
	s.exporter.ExporterOptions = models.ExporterOptions{}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=5&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteAzureDatabaseNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutAzureRoundsUpSubSecondCustom() {
	s.exporter.ExporterOptions = models.ExporterOptions{ConnectionTimeout: pointer.ToDuration(1500 * time.Millisecond)}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteAzureDatabaseNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().NotNil(s.exporter.ExporterOptions.ConnectionTimeout)
	s.Equal(1500*time.Millisecond, *s.exporter.ExporterOptions.ConnectionTimeout)
}

func (s *PostgresExporterConfigTestSuite) TestDialTimeoutAzureCustom() {
	s.exporter.ExporterOptions = models.ExporterOptions{ConnectionTimeout: pointer.ToDuration(4 * time.Second)}
	s.exporter.AzureOptions = models.AzureOptions{}
	s.exporter.PostgreSQLOptions = models.PostgreSQLOptions{}
	s.expected.Env[0] = "DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=4&sslmode=disable"

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteAzureDatabaseNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err)
	s.Require().Equal(s.expected.Env, actual.Env)
}

func TestAutoDiscovery(t *testing.T) {
	const discoveryFlag = "--auto-discover-databases"
	const excludedFlag = "--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin"

	pmmAgentVersion := version.MustParse("2.12.0")
	node := &models.Node{
		Address: "1.2.3.4",
	}

	postgresql := &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	exporter := &models.Agent{
		AgentID:           "agent-id",
		AgentType:         models.PostgresExporterType,
		Username:          new(models.AgentUsername("username")),
		Password:          new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		ExporterOptions:   models.ExporterOptions{},
		AzureOptions:      models.AzureOptions{},
		PostgreSQLOptions: models.PostgreSQLOptions{},
	}

	expected := &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
			"HTTP_AUTH=pmm:agent-id",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4."},
	}

	t.Run("Not supported version - disabled", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Equal(t, expected, res)
		assert.NotContains(t, res.Args, discoveryFlag)
		assert.NotContains(t, res.Args, excludedFlag)
	})

	t.Run("Supported version - enabled", func(t *testing.T) {
		pmmAgentVersion = version.MustParse("2.16.0")
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, discoveryFlag)
		assert.Contains(t, res.Args, excludedFlag)
	})

	t.Run("Database count more than limit - disabled", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			AutoDiscoveryLimit: new(int32(5)),
			DatabaseCount:      10,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.NotContains(t, res.Args, discoveryFlag)
		assert.NotContains(t, res.Args, excludedFlag)
	})

	t.Run("Database count equal to limit - enabled", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			AutoDiscoveryLimit: new(int32(5)),
			DatabaseCount:      5,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, discoveryFlag)
		assert.Contains(t, res.Args, excludedFlag)
	})

	t.Run("Database count less than limit - enabled", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			AutoDiscoveryLimit: new(int32(5)),
			DatabaseCount:      3,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, discoveryFlag)
		assert.Contains(t, res.Args, excludedFlag)
	})

	t.Run("Negative limit - disabled", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			AutoDiscoveryLimit: new(int32(-1)),
			DatabaseCount:      3,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.NotContains(t, res.Args, discoveryFlag)
		assert.NotContains(t, res.Args, excludedFlag)
	})

	t.Run("Default - enabled", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			AutoDiscoveryLimit: new(int32(0)),
			DatabaseCount:      3,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, discoveryFlag)
		assert.Contains(t, res.Args, excludedFlag)
	})
}

func TestMaxConnections(t *testing.T) {
	const maxConnectionsFlag = "--max-connections"

	pmmAgentVersion := version.MustParse("2.42.0")
	node := &models.Node{
		Address: "1.2.3.4",
	}

	postgresql := &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	exporter := &models.Agent{
		AgentID:         "agent-id",
		AgentType:       models.PostgresExporterType,
		Username:        new(models.AgentUsername("username")),
		Password:        new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		ExporterOptions: models.ExporterOptions{},
		AzureOptions:    models.AzureOptions{},
		PostgreSQLOptions: models.PostgreSQLOptions{
			MaxExporterConnections: 10,
		},
	}
	expected := &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--auto-discover-databases",
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
			"--no-collector.database",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
			"--web.config={{ .TextFiles.webConfig }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
		},
		TextFiles: map[string]string{
			"webConfig": "basic_auth_users:\n    pmm: agent-id\n",
		}, RedactWords: []string{"s3cur3 p@$$w0r4."},
	}

	t.Run("Not supported version - disabled", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, version.MustParse("2.41.0"), "")
		require.NoError(t, err)
		assert.Equal(t, expected, res)
		assert.NotContains(t, res.Args, maxConnectionsFlag)
	})

	t.Run("Supported version - enabled", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, fmt.Sprintf("%s=%d", maxConnectionsFlag, 10))
	})

	t.Run("Max exporter connections set to 0 - ignore", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			MaxExporterConnections: 0,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.NotContains(t, res.Args, maxConnectionsFlag)
	})

	t.Run("Max exporter connections set to 5 - apply", func(t *testing.T) {
		exporter.PostgreSQLOptions = models.PostgreSQLOptions{
			MaxExporterConnections: 5,
		}
		res, err := postgresExporterConfig(node, nil, postgresql, exporter, redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, fmt.Sprintf("%s=%d", maxConnectionsFlag, 5))
	})
}

func TestDatabaseCollector(t *testing.T) {
	const noDatabaseCollector = "--no-collector.database"

	node := &models.Node{Address: "1.2.3.4"}
	postgresql := &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	exporter := func(disabledCollectors ...string) *models.Agent {
		return &models.Agent{
			AgentID:         "agent-id",
			AgentType:       models.PostgresExporterType,
			Username:        new(models.AgentUsername("username")),
			ExporterOptions: models.ExporterOptions{DisabledCollectors: disabledCollectors},
		}
	}

	t.Run("Disabled by default", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter(), redactSecrets, version.MustParse("2.41.0"), "")
		require.NoError(t, err)
		assert.Contains(t, res.Args, noDatabaseCollector)
	})

	t.Run("Disabled once when the user disables it too", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter("database", "locks"), redactSecrets, version.MustParse("3.12.0"), "")
		require.NoError(t, err)
		requireNoDuplicateFlags(t, res.Args)
		assert.Contains(t, res.Args, noDatabaseCollector)
		assert.Contains(t, res.Args, "--no-collector.locks")
	})

	t.Run("Collected when the user enables it", func(t *testing.T) {
		agent := exporter("locks")
		agent.ExporterOptions.EnabledCollectors = []string{"database"}
		res, err := postgresExporterConfig(node, nil, postgresql, agent, redactSecrets, version.MustParse("3.12.0"), "")
		require.NoError(t, err)
		assert.NotContains(t, res.Args, noDatabaseCollector)
		assert.Contains(t, res.Args, "--no-collector.locks")
	})

	t.Run("Not passed to an exporter without collector flags", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, postgresql, exporter(), redactSecrets, version.MustParse("2.40.1"), "")
		require.NoError(t, err)
		assert.NotContains(t, res.Args, noDatabaseCollector)
	})
}

func (s *PostgresExporterConfigTestSuite) TestAzureTimeout() {
	s.pmmAgentVersion = version.MustParse("2.16.0")

	s.postgresql = &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	s.exporter = &models.Agent{
		AgentID:         "agent-id",
		AgentType:       models.PostgresExporterType,
		Username:        new(models.AgentUsername("username")),
		Password:        new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		ExporterOptions: models.ExporterOptions{},
		AzureOptions: models.AzureOptions{
			SubscriptionID: "subscription_id",
			ClientID:       "client_id",
			ClientSecret:   "client_secret",
			TenantID:       "tenant_id",
			ResourceGroup:  "resource_group",
		},
		PostgreSQLOptions: models.PostgreSQLOptions{},
	}

	actual, err := postgresExporterConfig(s.node, &models.Node{NodeType: models.RemoteAzureDatabaseNodeType}, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.expected = &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--auto-discover-databases",
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=5&sslmode=disable",
			"HTTP_AUTH=pmm:agent-id",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4.", "client_secret"},
	}
	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(s.expected.Args, actual.Args)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().Equal(s.expected, actual)
}

func (s *PostgresExporterConfigTestSuite) TestPrometheusWebConfig() {
	s.pmmAgentVersion = version.MustParse("2.31.0")

	s.postgresql = &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	s.exporter = &models.Agent{
		AgentID:           "agent-id",
		AgentType:         models.PostgresExporterType,
		Username:          new(models.AgentUsername("username")),
		Password:          new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		TLS:               true,
		ExporterOptions:   models.ExporterOptions{},
		AzureOptions:      models.AzureOptions{},
		PostgreSQLOptions: models.PostgreSQLOptions{},
	}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.expected = &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--auto-discover-databases",
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
			"--web.config={{ .TextFiles.webConfig }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=verify-ca",
		},
		TextFiles: map[string]string{
			"webConfig": "basic_auth_users:\n    pmm: agent-id\n",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4."},
	}
	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(s.expected.Args, actual.Args)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().Equal(s.expected, actual)
}

func (s *PostgresExporterConfigTestSuite) TestSSLSni() {
	s.pmmAgentVersion = version.MustParse("2.41.0")

	s.postgresql = &models.Service{
		Address:      new("1.2.3.4"),
		Port:         new(uint16(5432)),
		DatabaseName: "postgres",
	}
	s.exporter = &models.Agent{
		AgentID:           "agent-id",
		AgentType:         models.PostgresExporterType,
		Username:          new(models.AgentUsername("username")),
		Password:          new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		TLS:               true,
		ExporterOptions:   models.ExporterOptions{},
		AzureOptions:      models.AzureOptions{},
		PostgreSQLOptions: models.PostgreSQLOptions{},
	}

	actual, err := postgresExporterConfig(s.node, nil, s.postgresql, s.exporter, redactSecrets, s.pmmAgentVersion, "")
	s.Require().NoError(err, "Failed to create exporter config")

	s.expected = &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_POSTGRES_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"--auto-discover-databases",
			"--collect.custom_query.hr",
			"--collect.custom_query.hr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/high-resolution",
			"--collect.custom_query.lr",
			"--collect.custom_query.lr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/low-resolution",
			"--collect.custom_query.mr",
			"--collect.custom_query.mr.directory=" + pathsBase(s.pmmAgentVersion, "{{", "}}") + "/collectors/custom-queries/postgresql/medium-resolution",
			"--exclude-databases=template0,template1,cloudsqladmin,pmm-managed-dev,azure_maintenance,rdsadmin",
			"--no-collector.database",
			"--web.listen-address=0.0.0.0:{{ .listen_port }}",
			"--web.config={{ .TextFiles.webConfig }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=verify-ca&sslsni=0",
		},
		TextFiles: map[string]string{
			"webConfig": "basic_auth_users:\n    pmm: agent-id\n",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4."},
	}
	requireNoDuplicateFlags(s.T(), actual.Args)
	s.Require().Equal(s.expected.Args, actual.Args)
	s.Require().Equal(s.expected.Env, actual.Env)
	s.Require().Equal(s.expected, actual)
}

func TestPostgresExporterConfigTestSuite(t *testing.T) {
	suite.Run(t, &PostgresExporterConfigTestSuite{})
}

func TestPMMServerPostgreSQLPasswordFile(t *testing.T) {
	const passwordFile = "/run/pmm/secrets/postgres-password"
	const password = "s3cur3 p@$$w0r4."

	pmmAgentVersion := version.MustParse("3.11.0")
	node := &models.Node{Address: "1.2.3.4"}
	service := func(name string) *models.Service {
		return &models.Service{
			ServiceName:  name,
			ServiceType:  models.PostgreSQLServiceType,
			Address:      new("1.2.3.4"),
			Port:         new(uint16(5432)),
			DatabaseName: "postgres",
		}
	}
	exporter := func(pmmAgentID string) *models.Agent {
		return &models.Agent{
			AgentID:    "agent-id",
			AgentType:  models.PostgresExporterType,
			PMMAgentID: new(pmmAgentID),
			Username:   new(models.AgentUsername("username")),
			Password:   new(models.AgentPassword(password)),
		}
	}
	requireNoPassword := func(t *testing.T, env []string) {
		t.Helper()
		for _, e := range env {
			require.NotContains(t, e, "s3cur3")
		}
	}

	t.Run("PMM Server's PostgreSQL reads the password from the file", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, service(models.PMMServerPostgreSQLServiceName), exporter(models.PMMServerAgentID), redactSecrets, pmmAgentVersion, passwordFile)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"DATA_SOURCE_URI=1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
			"DATA_SOURCE_USER=username",
			"DATA_SOURCE_PASS_FILE=" + passwordFile,
		}, res.Env)
		requireNoPassword(t, res.Env)
		assert.Equal(t, []string{password}, res.RedactWords)
	})

	t.Run("TLS references keep the delimiters of the process", func(t *testing.T) {
		e := exporter(models.PMMServerAgentID)
		e.Password = new(models.AgentPassword("pa{{ss"))
		e.TLS = true
		e.PostgreSQLOptions = models.PostgreSQLOptions{SSLCa: "ca", SSLCert: "cert", SSLKey: "key"}

		res, err := postgresExporterConfig(node, nil, service(models.PMMServerPostgreSQLServiceName), e, redactSecrets, pmmAgentVersion, passwordFile)
		require.NoError(t, err)
		assert.Equal(t, "[[", res.TemplateLeftDelim)
		assert.Equal(t, []string{
			"DATA_SOURCE_URI=1.2.3.4:5432/postgres?connect_timeout=2" +
				"&sslcert=[[.TextFiles.certificateFilePlaceholder]]" +
				"&sslkey=[[.TextFiles.certificateKeyFilePlaceholder]]" +
				"&sslmode=verify-ca" +
				"&sslrootcert=[[.TextFiles.caFilePlaceholder]]" +
				"&sslsni=0",
			"DATA_SOURCE_USER=username",
			"DATA_SOURCE_PASS_FILE=" + passwordFile,
		}, res.Env)
	})

	t.Run("Without the file, the password stays in the data source name", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, service(models.PMMServerPostgreSQLServiceName), exporter(models.PMMServerAgentID), redactSecrets, pmmAgentVersion, "")
		require.NoError(t, err)
		assert.Equal(t, []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
		}, res.Env)
	})

	t.Run("Other services on PMM Server's pmm-agent keep their data source name", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, service("rds-postgresql"), exporter(models.PMMServerAgentID), redactSecrets, pmmAgentVersion, passwordFile)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
		}, res.Env)
	})

	t.Run("Another pmm-agent keeps the data source name", func(t *testing.T) {
		res, err := postgresExporterConfig(node, nil, service(models.PMMServerPostgreSQLServiceName), exporter("client-agent"), redactSecrets, pmmAgentVersion, passwordFile)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"DATA_SOURCE_NAME=postgres://username:s3cur3%20p%40$$w0r4.@1.2.3.4:5432/postgres?connect_timeout=2&sslmode=disable",
		}, res.Env)
	})
}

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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/version"
)

func TestProxySQLExporterConfig(t *testing.T) {
	t.Parallel()
	pmmAgentVersion := version.MustParse("2.18.0")
	proxysql := &models.Service{
		Address: new("1.2.3.4"),
		Port:    new(uint16(3306)),
	}
	node := &models.Node{
		Address: "1.2.3.4",
	}
	exporter := &models.Agent{
		AgentID:         "agent-id",
		AgentType:       models.ProxySQLExporterType,
		Username:        new(models.AgentUsername("username")),
		Password:        new(models.AgentPassword("s3cur3 p@$$w0r4.")),
		AgentPassword:   new(models.AgentAgentPassword("agent-password")),
		ExporterOptions: models.ExporterOptions{},
	}
	actual := proxysqlExporterConfig(node, proxysql, exporter, redactSecrets, pmmAgentVersion)
	expected := &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_PROXYSQL_EXPORTER,
		TemplateLeftDelim:  "{{",
		TemplateRightDelim: "}}",
		Args: []string{
			"-collect.mysql_connection_list",
			"-collect.mysql_connection_pool",
			"-collect.mysql_status",
			"-collect.stats_memory_metrics",
			"-web.listen-address=0.0.0.0:{{ .listen_port }}",
		},
		Env: []string{
			"DATA_SOURCE_NAME=username:s3cur3 p@$$w0r4.@tcp(1.2.3.4:3306)/?timeout=2s",
			"HTTP_AUTH=pmm:agent-password",
		},
		RedactWords: []string{"s3cur3 p@$$w0r4.", "agent-password"},
	}
	require.Equal(t, expected.Args, actual.Args)
	require.Equal(t, expected.Env, actual.Env)
	require.Equal(t, expected, actual)

	t.Run("EmptyPassword", func(t *testing.T) {
		exporter.Password = nil
		actual := proxysqlExporterConfig(node, proxysql, exporter, exposeSecrets, pmmAgentVersion)
		assert.Equal(t, "DATA_SOURCE_NAME=username@tcp(1.2.3.4:3306)/?timeout=2s", actual.Env[0])
	})

	t.Run("EmptyUsername", func(t *testing.T) {
		exporter.Username = nil
		actual := proxysqlExporterConfig(node, proxysql, exporter, exposeSecrets, pmmAgentVersion)
		assert.Equal(t, "DATA_SOURCE_NAME=tcp(1.2.3.4:3306)/?timeout=2s", actual.Env[0])
	})

	t.Run("DisabledCollector", func(t *testing.T) {
		exporter.ExporterOptions.DisabledCollectors = []string{"mysql_connection_list", "stats_memory_metrics"}
		actual := proxysqlExporterConfig(node, proxysql, exporter, exposeSecrets, pmmAgentVersion)
		expected := &agentv1.SetStateRequest_AgentProcess{
			Args: []string{
				"-collect.mysql_connection_list=false",
				"-collect.mysql_connection_pool",
				"-collect.mysql_status",
				"-web.listen-address=0.0.0.0:{{ .listen_port }}",
			},
		}
		require.Equal(t, expected.Args, actual.Args)
	})

	t.Run("DisabledDefaultCollectors", func(t *testing.T) {
		// The exporter runs these collectors unless told otherwise, so each needs an explicit false.
		// A repeated name gives one flag, and an unknown one none: the exporter refuses unknown flags.
		exporter.ExporterOptions.DisabledCollectors = []string{"mysql_status", "mysql_connection_pool", "mysql_status", "no_such_collector"}
		actual := proxysqlExporterConfig(node, proxysql, exporter, exposeSecrets, pmmAgentVersion)
		require.Equal(t, []string{
			"-collect.mysql_connection_list",
			"-collect.mysql_connection_pool=false",
			"-collect.mysql_status=false",
			"-collect.stats_memory_metrics",
			"-web.listen-address=0.0.0.0:{{ .listen_port }}",
		}, actual.Args)
	})

	t.Run("StatsCommandCounter", func(t *testing.T) {
		t.Parallel()
		pmmAgentVersion := version.MustParse("2.19.0")

		proxysql := &models.Service{
			Address: new("1.2.3.4"),
			Port:    new(uint16(3306)),
		}
		exporter := &models.Agent{
			AgentID:         "agent-id",
			AgentType:       models.ProxySQLExporterType,
			Username:        new(models.AgentUsername("username")),
			Password:        new(models.AgentPassword("s3cur3 p@$$w0r4.")),
			ExporterOptions: models.ExporterOptions{},
		}
		actual := proxysqlExporterConfig(node, proxysql, exporter, redactSecrets, pmmAgentVersion)
		expected := &agentv1.SetStateRequest_AgentProcess{
			Type:               inventoryv1.AgentType_AGENT_TYPE_PROXYSQL_EXPORTER,
			TemplateLeftDelim:  "{{",
			TemplateRightDelim: "}}",
			Args: []string{
				"-collect.mysql_connection_list",
				"-collect.mysql_connection_pool",
				"-collect.mysql_status",
				"-collect.stats_command_counter",
				"-collect.stats_memory_metrics",
				"-web.listen-address=0.0.0.0:{{ .listen_port }}",
			},
			Env: []string{
				"DATA_SOURCE_NAME=username:s3cur3 p@$$w0r4.@tcp(1.2.3.4:3306)/?timeout=2s",
				"HTTP_AUTH=pmm:agent-id",
			},
			RedactWords: []string{"s3cur3 p@$$w0r4."},
		}
		require.Equal(t, expected.Args, actual.Args)
		require.Equal(t, expected.Env, actual.Env)
		require.Equal(t, expected, actual)
	})

	t.Run("StatsRunTime", func(t *testing.T) {
		t.Parallel()
		pmmAgentVersion := version.MustParse("2.21.0")
		node := &models.Node{
			Address: "1.2.3.4",
		}
		proxysql := &models.Service{
			Address: new("1.2.3.4"),
			Port:    new(uint16(3306)),
		}
		exporter := &models.Agent{
			AgentID:         "agent-id",
			AgentType:       models.ProxySQLExporterType,
			Username:        new(models.AgentUsername("username")),
			Password:        new(models.AgentPassword("s3cur3 p@$$w0r4.")),
			ExporterOptions: models.ExporterOptions{},
		}
		actual := proxysqlExporterConfig(node, proxysql, exporter, redactSecrets, pmmAgentVersion)
		expected := &agentv1.SetStateRequest_AgentProcess{
			Type:               inventoryv1.AgentType_AGENT_TYPE_PROXYSQL_EXPORTER,
			TemplateLeftDelim:  "{{",
			TemplateRightDelim: "}}",
			Args: []string{
				"-collect.mysql_connection_list",
				"-collect.mysql_connection_pool",
				"-collect.mysql_status",
				"-collect.runtime_mysql_servers",
				"-collect.stats_command_counter",
				"-collect.stats_memory_metrics",
				"-web.listen-address=0.0.0.0:{{ .listen_port }}",
			},
			Env: []string{
				"DATA_SOURCE_NAME=username:s3cur3 p@$$w0r4.@tcp(1.2.3.4:3306)/?timeout=2s",
				"HTTP_AUTH=pmm:agent-id",
			},
			RedactWords: []string{"s3cur3 p@$$w0r4."},
		}
		require.Equal(t, expected.Args, actual.Args)
		require.Equal(t, expected.Env, actual.Env)
		require.Equal(t, expected, actual)
	})
}

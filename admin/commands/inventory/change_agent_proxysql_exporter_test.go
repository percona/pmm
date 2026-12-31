// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package inventory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/admin/pkg/flags"
)

func TestProxySQLExporterChangeAgent(t *testing.T) {
	t.Parallel()

	t.Run("CoreFunctionality", func(t *testing.T) {
		t.Parallel()

		t.Run("UpdateCredentialsAndTLS", func(t *testing.T) {
			var capturedRequestBody string
			cleanup := setupChangeAgentTestServer(t, "test-agent-proxysql-update", `{"proxysql_exporter": {"agent_id": "test-agent-proxysql-update"}}`, &capturedRequestBody)
			defer cleanup()

			cmd := &ChangeAgentProxysqlExporterCommand{
				AgentID:           "test-agent-proxysql-update",
				Enable:            new(true),
				Username:          new("proxysql_user"),
				Password:          new("proxysql_pass"),
				AgentPassword:     new("agent_pass"),
				TLS:               new(true),
				TLSSkipVerify:     new(false),
				DisableCollectors: []string{"connection_pool", "stats_mysql_global"},
				ExposeExporter:    new(true),
				PushMetrics:       new(true),
				LogLevel:          new(flags.LogLevel("debug")),
				CustomLabels:      &map[string]string{"environment": "staging", "service": "proxysql"},
			}

			result, err := cmd.RunCmd()
			require.NoError(t, err)
			assert.NotNil(t, result)

			expectedJSON := `{
				"proxysql_exporter": {
					"enable": true,
					"username": "proxysql_user",
					"password": "proxysql_pass",
					"agent_password": "agent_pass",
					"tls": true,
					"tls_skip_verify": false,
					"disable_collectors": ["connection_pool", "stats_mysql_global"],
					"expose_exporter": true,
					"enable_push_metrics": true,
					"log_level": "LOG_LEVEL_DEBUG",
					"custom_labels": {
						"values": {
							"environment": "staging",
							"service": "proxysql"
						}
					}
				}
			}`
			assert.JSONEq(t, expectedJSON, capturedRequestBody)
		})

		t.Run("DisableAgent", func(t *testing.T) {
			var capturedRequestBody string
			cleanup := setupChangeAgentTestServer(t, "test-agent-proxysql-disable", `{"proxysql_exporter": {"agent_id": "test-agent-proxysql-disable"}}`, &capturedRequestBody)
			defer cleanup()

			cmd := &ChangeAgentProxysqlExporterCommand{
				AgentID:        "test-agent-proxysql-disable",
				Enable:         new(false),
				ExposeExporter: new(false),
			}

			result, err := cmd.RunCmd()
			require.NoError(t, err)
			assert.NotNil(t, result)

			expectedJSON := `{
				"proxysql_exporter": {
					"enable": false,
					"expose_exporter": false,
					"disable_collectors": null
				}
			}`
			assert.JSONEq(t, expectedJSON, capturedRequestBody)
		})
	})

	t.Run("TLSFiles", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		ca, cert, key := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
		require.NoError(t, os.WriteFile(ca, []byte("CA"), 0o600))
		require.NoError(t, os.WriteFile(cert, []byte("CERT"), 0o600))
		require.NoError(t, os.WriteFile(key, []byte("KEY"), 0o600))

		t.Run("SendsTheFiles", func(t *testing.T) {
			var capturedRequestBody string
			cleanup := setupChangeAgentTestServer(t, "test-agent-proxysql-tls", `{"proxysql_exporter": {"agent_id": "test-agent-proxysql-tls"}}`, &capturedRequestBody)
			defer cleanup()

			cmd := &ChangeAgentProxysqlExporterCommand{
				AgentID:     "test-agent-proxysql-tls",
				TLSCaFile:   &ca,
				TLSCertFile: &cert,
				TLSKeyFile:  &key,
			}

			result, err := cmd.RunCmd()
			require.NoError(t, err)
			assert.Equal(t, []string{"updated TLS CA certificate", "updated TLS certificate", "updated TLS certificate key"},
				result.(*changeAgentProxysqlExporterResult).Changes)
			assert.JSONEq(t, `{
				"proxysql_exporter": {
					"tls_ca": "CA",
					"tls_cert": "CERT",
					"tls_key": "KEY",
					"disable_collectors": null
				}
			}`, capturedRequestBody)
		})

		t.Run("RefusesAMissingFile", func(t *testing.T) {
			missing := filepath.Join(dir, "missing.pem")
			cmd := &ChangeAgentProxysqlExporterCommand{AgentID: "test-agent-proxysql-tls", TLSKeyFile: &missing}

			result, err := cmd.RunCmd()
			require.EqualError(t, err, `failed to read TLS key file: cannot load file in path "`+missing+`": open `+missing+`: no such file or directory`)
			assert.Nil(t, result)
		})
	})

	t.Run("ComprehensiveAllFieldsValidation", func(t *testing.T) {
		var capturedRequestBody string
		// Mock a comprehensive API response with all fields populated
		mockResponse := `{
			"proxysql_exporter": {
				"agent_id": "test-agent-proxysql-all-flags",
				"pmm_agent_id": "pmm-agent-123",
				"service_id": "proxysql-service-456",
				"username": "testuser",
				"listen_port": 42004,
				"tls": true,
				"tls_skip_verify": true,
				"push_metrics_enabled": true,
				"expose_exporter": true,
				"disabled": false,
				"custom_labels": {
					"env": "prod",
					"team": "db"
				},
				"process_exec_path": "/usr/bin/proxysql_exporter",
				"log_level": "LOG_LEVEL_INFO"
			}
		}`

		cleanup := setupChangeAgentTestServer(t, "test-agent-proxysql-all-flags", mockResponse, &capturedRequestBody)
		defer cleanup()

		cli := []string{
			"change-agent", "proxysql-exporter", "test-agent-proxysql-all-flags",
			"--enable",
			"--username=testuser",
			"--password=testpass",
			"--agent-password=agentpass",
			"--tls",
			"--tls-skip-verify",
			"--disable-collectors=stats_mysql_commands,stats_mysql_connection_pool",
			"--expose-exporter",
			"--push-metrics",
			"--log-level=info",
			"--custom-labels=env=prod,team=db",
		}

		var cmd ChangeAgentProxysqlExporterCommand
		parser, err := kong.New(&cmd)
		require.NoError(t, err)

		_, err = parser.Parse(cli[2:])
		require.NoError(t, err)

		result, err := cmd.RunCmd()
		require.NoError(t, err)
		assert.NotNil(t, result)

		// Test API request JSON
		expectedJSON := `{
			"proxysql_exporter": {
				"enable": true,
				"username": "testuser",
				"password": "testpass",
				"agent_password": "agentpass",
				"tls": true,
				"tls_skip_verify": true,
				"disable_collectors": ["stats_mysql_commands", "stats_mysql_connection_pool"],
				"expose_exporter": true,
				"enable_push_metrics": true,
				"log_level": "LOG_LEVEL_INFO",
				"custom_labels": {
					"values": {
						"env": "prod",
						"team": "db"
					}
				}
			}
		}`
		assert.JSONEq(t, expectedJSON, capturedRequestBody)

		// Test output format with all fields
		output := result.String()

		// Expected complete output with all fields and changes
		expectedOutput := `ProxySQL Exporter agent configuration updated.
Agent ID              : test-agent-proxysql-all-flags
PMM-Agent ID          : pmm-agent-123
Service ID            : proxysql-service-456
Username              : testuser
Listen port           : 42004
TLS enabled           : true
Skip TLS verification : true
Push metrics enabled  : true
Expose exporter       : true

Disabled              : false
Custom labels         : env=prod, team=db
Process exec path     : /usr/bin/proxysql_exporter
Log level             : info
Configuration changes applied:
  - enabled agent
  - updated username
  - updated password
  - updated agent password
  - enabled TLS
  - enabled TLS skip verification
  - updated disabled collectors: [stats_mysql_commands stats_mysql_connection_pool]
  - enabled expose exporter
  - enabled push metrics
  - changed log level to info
  - updated custom labels
`

		assert.Equal(t, expectedOutput, output)
	})

	t.Run("ErrorHandling", func(t *testing.T) {
		t.Parallel()

		cleanup := setupChangeAgentTestServer(t, "invalid-agent-proxysql", `{"error": "Agent not found", "code": 404, "message": "Agent not found"}`, nil)
		defer cleanup()

		cmd := &ChangeAgentProxysqlExporterCommand{
			AgentID: "invalid-agent-proxysql",
			Enable:  new(true),
		}

		result, err := cmd.RunCmd()
		require.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("KongParsingWithMinimalFlags", func(t *testing.T) {
		var capturedRequestBody string
		cleanup := setupChangeAgentTestServer(t, "test-agent-proxysql-minimal", `{"proxysql_exporter": {"agent_id": "test-agent-proxysql-minimal"}}`, &capturedRequestBody)
		defer cleanup()

		cli := []string{"change-agent", "proxysql-exporter", "test-agent-proxysql-minimal", "--enable"}

		var cmd ChangeAgentProxysqlExporterCommand
		parser, err := kong.New(&cmd)
		require.NoError(t, err)

		_, err = parser.Parse(cli[2:])
		require.NoError(t, err)

		result, err := cmd.RunCmd()
		require.NoError(t, err)
		assert.NotNil(t, result)

		// Should only include enable field, no log_level when not set
		assert.Contains(t, capturedRequestBody, `"enable":true`)
		assert.NotContains(t, capturedRequestBody, `"log_level"`)
	})

	t.Run("KongParsingErrorCases", func(t *testing.T) {
		t.Parallel()

		t.Run("MissingRequiredArgument", func(t *testing.T) {
			t.Parallel()

			cli := []string{"change-agent", "proxysql-exporter"}

			var cmd ChangeAgentProxysqlExporterCommand
			parser, err := kong.New(&cmd)
			require.NoError(t, err)

			_, err = parser.Parse(cli[2:])
			require.Error(t, err)
			assert.Contains(t, strings.ToLower(err.Error()), "agent-id")
		})

		t.Run("InvalidLogLevel", func(t *testing.T) {
			t.Parallel()

			cli := []string{"change-agent", "proxysql-exporter", "test-agent-id", "--log-level=invalid"}

			var cmd ChangeAgentProxysqlExporterCommand
			parser, err := kong.New(&cmd)
			require.NoError(t, err)

			_, err = parser.Parse(cli[2:])
			require.Error(t, err)
			assert.Contains(t, strings.ToLower(err.Error()), "log-level")
		})
	})
}

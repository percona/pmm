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
	"encoding/json"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/admin/commands"
)

func TestChangeAgentClearDisabledCollectors(t *testing.T) {
	const agentID = "test-agent-clear"

	for _, tc := range []struct {
		key    string
		newCmd func() commands.Command
	}{
		{key: "node_exporter", newCmd: func() commands.Command { return &ChangeAgentNodeExporterCommand{} }},
		{key: "mysqld_exporter", newCmd: func() commands.Command { return &ChangeAgentMysqldExporterCommand{} }},
		{key: "mongodb_exporter", newCmd: func() commands.Command { return &ChangeAgentMongodbExporterCommand{} }},
		{key: "postgres_exporter", newCmd: func() commands.Command { return &ChangeAgentPostgresExporterCommand{} }},
		{key: "proxysql_exporter", newCmd: func() commands.Command { return &ChangeAgentProxysqlExporterCommand{} }},
		{key: "valkey_exporter", newCmd: func() commands.Command { return &ChangeAgentValkeyExporterCommand{} }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			// run clears the disabled collectors against a server that answers with the given stored list, and
			// returns the agent's part of the request body, the command output and the command error.
			run := func(t *testing.T, stored string) (map[string]json.RawMessage, string, error) {
				t.Helper()

				var requestBody string
				response := `{"` + tc.key + `": {"agent_id": "` + agentID + `", "log_level": "LOG_LEVEL_INFO", "disabled_collectors": ` + stored + `}}`
				cleanup := setupChangeAgentTestServer(t, agentID, response, &requestBody)
				defer cleanup()

				cmd := tc.newCmd()
				_, err := kong.Must(cmd).Parse([]string{agentID, "--disable-collectors="})
				require.NoError(t, err)

				result, runErr := cmd.RunCmd()

				var body map[string]map[string]json.RawMessage
				require.NoError(t, json.Unmarshal([]byte(requestBody), &body))

				var output string
				if result != nil {
					output = result.String()
				}

				return body[tc.key], output, runErr
			}

			t.Run("SendsEmptyReplacement", func(t *testing.T) {
				body, output, err := run(t, `[]`)
				require.NoError(t, err)

				assert.JSONEq(t, `{"values": []}`, string(body["disabled_collectors"]))
				assert.JSONEq(t, `[]`, string(body["disable_collectors"]))
				assert.Contains(t, output, "\n  - updated disabled collectors: []\n")
			})

			t.Run("FailsWhenOlderServerKeepsList", func(t *testing.T) {
				_, _, err := run(t, `["a"]`)

				require.EqualError(t, err, "PMM Server kept disabled collectors [a]: clearing them needs a newer PMM Server; any other requested changes were applied")
			})
		})
	}
}

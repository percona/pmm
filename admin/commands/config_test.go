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

package commands

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/admin/pkg/clienttest"
	"github.com/percona/pmm/admin/pkg/flags"
)

func TestConfigCommandArgs(t *testing.T) {
	cmd := &ConfigCommand{
		NodeAddress: "1.2.3.4",
		NodeType:    "generic",
		NodeName:    "node1",
	}

	t.Run("SwitchToTLS1", func(t *testing.T) {
		u, err := url.Parse("http://127.0.0.1:80")
		require.NoError(t, err)
		args, switchedToTLS := cmd.args(&flags.GlobalFlags{ServerURL: u})
		expected := []string{
			"--server-address=127.0.0.1:443",
			"--server-insecure-tls",
			"setup", "1.2.3.4", "generic", "node1",
		}
		assert.Equal(t, expected, args)
		assert.True(t, switchedToTLS)
	})

	t.Run("SwitchToTLS2", func(t *testing.T) {
		cmd := &ConfigCommand{
			NodeAddress: "1.2.3.4",
			NodeType:    "generic",
			NodeName:    "node1",
		}
		u, err := url.Parse("http://admin:admin@127.0.0.1")
		require.NoError(t, err)
		args, switchedToTLS := cmd.args(&flags.GlobalFlags{ServerURL: u})
		expected := []string{
			"--server-address=127.0.0.1:443",
			"--server-username=admin",
			"--server-password=admin",
			"--server-insecure-tls",
			"setup", "1.2.3.4", "generic", "node1",
		}
		assert.Equal(t, expected, args)
		assert.True(t, switchedToTLS)
	})
	t.Run("DisableCollectors", func(t *testing.T) {
		cmd := &ConfigCommand{
			NodeAddress:       "1.2.3.4",
			NodeType:          "generic",
			NodeName:          "node1",
			DisableCollectors: []string{"cpu", "diskstats"},
		}
		u, err := url.Parse("http://admin:admin@127.0.0.1")
		require.NoError(t, err)
		args, switchedToTLS := cmd.args(&flags.GlobalFlags{ServerURL: u})
		expected := []string{
			"--server-address=127.0.0.1:443",
			"--server-username=admin",
			"--server-password=admin",
			"--server-insecure-tls",
			"setup",
			"--disable-collectors=cpu,diskstats",
			"1.2.3.4", "generic", "node1",
		}
		assert.Equal(t, expected, args)
		assert.True(t, switchedToTLS)
	})

	t.Run("LoggingLevel", func(t *testing.T) {
		cmd := &ConfigCommand{
			NodeAddress: "1.2.3.4",
			NodeType:    "generic",
			NodeName:    "node1",
			LogLevel:    "info",
		}

		u, err := url.Parse("http://admin:admin@127.0.0.1")
		require.NoError(t, err)
		args, switchedToTLS := cmd.args(&flags.GlobalFlags{
			ServerURL:   u,
			EnableDebug: true,
			EnableTrace: true,
		})
		expected := []string{
			"--server-address=127.0.0.1:443",
			"--server-username=admin",
			"--server-password=admin",
			"--server-insecure-tls",
			"--log-level=info",
			"--debug",
			"--trace",
			"setup",
			"1.2.3.4",
			"generic",
			"node1",
		}
		assert.Equal(t, expected, args)
		assert.True(t, switchedToTLS)
	})

	t.Run("ConfigFileKey", func(t *testing.T) {
		// `pmm-agent setup` reads the configuration file to tell whether this Node is already registered,
		// and without the key an encrypted file reads exactly like a damaged one. The flag belongs to
		// pmm-agent rather than to its setup subcommand, so it goes before `setup`. The key file password
		// is not passed here: an argv is readable by every local user, and RunCmd hands it to the child
		// in the environment instead.
		cmd := &ConfigCommand{
			NodeAddress:           "1.2.3.4",
			NodeType:              "generic",
			NodeName:              "node1",
			ConfigFileKeyFile:     "/etc/percona/pmm/encryption.key",
			ConfigFileKeyPassword: "keypass",
		}

		u, err := url.Parse("https://admin:admin@127.0.0.1:443")
		require.NoError(t, err)
		args, switchedToTLS := cmd.args(&flags.GlobalFlags{ServerURL: u})
		expected := []string{
			"--server-address=127.0.0.1:443",
			"--server-username=admin",
			"--server-password=admin",
			"--config-file-key-file=/etc/percona/pmm/encryption.key",
			"setup", "1.2.3.4", "generic", "node1",
		}
		assert.Equal(t, expected, args)
		assert.False(t, switchedToTLS)
		assert.NotContains(t, strings.Join(args, " "), "keypass")
	})
}

func TestRedactPasswords(t *testing.T) {
	t.Parallel()

	args := []string{"setup", "--server-password=one", "--agent-password=two", "--any-other-password=three", "--server-username=admin"}

	redacted := redactPasswords(args)

	assert.Equal(t,
		[]string{"setup", "--server-password=***", "--agent-password=***", "--any-other-password=***", "--server-username=admin"},
		redacted)
	assert.Equal(t,
		[]string{"setup", "--server-password=one", "--agent-password=two", "--any-other-password=three", "--server-username=admin"},
		args, "pmm-agent still has to be given the passwords")
}

// TestConfigCommandDebugRedactsPasswords checks that the pmm-agent command line is logged without
// the passwords passed on it.
func TestConfigCommandDebugRedactsPasswords(t *testing.T) {
	// Not parallel: the log is captured from the global logger.
	const (
		serverPassword = "Dummy-SrvPw-42"
		agentPassword  = "DummyAgentPw42"
	)

	// An empty PATH leaves no pmm-agent to run. The command line is logged before the attempt.
	t.Setenv("PATH", t.TempDir())
	logged := clienttest.CaptureDebugLog(t)

	u, err := url.Parse("https://admin:" + serverPassword + "@127.0.0.1:8443")
	require.NoError(t, err)
	cmd := &ConfigCommand{
		NodeAddress:   "1.2.3.4",
		NodeType:      "generic",
		NodeName:      "node1",
		AgentPassword: agentPassword,
	}
	_, err = cmd.RunCmd(&flags.GlobalFlags{ServerURL: u})
	require.Error(t, err, "pmm-agent is not expected to be found")

	log := logged()
	assert.Contains(t, log, "Running: pmm-agent --server-address=127.0.0.1:8443 --server-username=admin --server-password=*** ")
	assert.Contains(t, log, " --agent-password=*** 1.2.3.4 generic node1")
	assert.NotContains(t, log, serverPassword)
	assert.NotContains(t, log, agentPassword)
}

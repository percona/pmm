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
	"testing"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/agent/config"
	"github.com/percona/pmm/agent/tailog"
)

// TestPrepareLoggerRedactsPasswords checks that the configuration is logged without its passwords:
// this log is served in logs.zip.
func TestPrepareLoggerRedactsPasswords(t *testing.T) {
	// Not parallel: prepareLogger sets the level of the global logger.
	const (
		serverPassword  = "Dummy-SrvPw-42"
		agentPassword   = "DummyAgentPw42"
		keyFilePassword = "DummyKeyPw42"
	)
	level := logrus.GetLevel()
	t.Cleanup(func() { logrus.SetLevel(level) })

	cfg := &config.Config{
		Debug:      true,
		Server:     config.Server{Address: "pmm-server:443", Username: "admin", Password: serverPassword},
		Setup:      config.Setup{AgentPassword: agentPassword},
		Encryption: config.Encryption{KeyFilePassword: keyFilePassword},
	}
	logger, hook := logrustest.NewNullLogger()
	logger.SetLevel(logrus.DebugLevel)

	prepareLogger(cfg, tailog.NewStore(10), logrus.NewEntry(logger))

	require.Len(t, hook.AllEntries(), 1)
	logged := hook.LastEntry().Message
	assert.Contains(t, logged, "Loaded configuration: ")
	assert.Contains(t, logged, "Address:pmm-server:443 Username:admin Password:***", "values which are not secret have to stay in the debug log")
	assert.NotContains(t, logged, serverPassword)
	assert.NotContains(t, logged, agentPassword)
	assert.NotContains(t, logged, keyFilePassword)
	assert.Equal(t, serverPassword, cfg.Server.Password, "logging must not change the configuration")
}

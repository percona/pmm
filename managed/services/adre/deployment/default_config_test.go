// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package deployment

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestDefaultConfigDBActionReadsSummaries(t *testing.T) {
	t.Parallel()
	var cfg struct {
		Toolsets map[string]struct {
			Tools []struct {
				Name       string `yaml:"name"`
				Command    string `yaml:"command"`
				Parameters map[string]struct {
					Enum     []string `yaml:"enum"`
					Required *bool    `yaml:"required"`
				} `yaml:"parameters"`
			} `yaml:"tools"`
		} `yaml:"toolsets"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(defaultConfigYAML), &cfg))
	tools := cfg.Toolsets["pmm-db-actions"].Tools
	require.Len(t, tools, 1)
	tool := tools[0]
	assert.Equal(t, "pmm_db_action", tool.Name)

	assert.Subset(t, tool.Parameters["action"].Enum, []string{"pt_mysql_summary", "pt_postgres_summary", "pt_mongodb_summary"})
	match, ok := tool.Parameters["match"]
	require.True(t, ok, "the summaries take a match filter")
	require.NotNil(t, match.Required)
	assert.False(t, *match.Required)
	assert.Contains(t, tool.Command, "pt_mysql_summary|pt_postgres_summary|pt_mongodb_summary) ;;")
	assert.Contains(t, tool.Command, "<redacted>", "passwords in the printed my.cnf must not reach the LLM")
}

// redactRe is the pattern of the sed that redacts pt-summary output, read from the shipped command.
var redactRe = regexp.MustCompile(`sed -E 's/(.+)/\\1<redacted>/I'`)

func TestDefaultConfigRedactsPasswordsOnly(t *testing.T) {
	t.Parallel()
	m := redactRe.FindStringSubmatch(defaultConfigYAML)
	require.Len(t, m, 2, "the pt_* output goes through the redacting sed")
	re := regexp.MustCompile("(?i)" + m[1])
	redact := func(line string) string { return re.ReplaceAllString(line, "${1}<redacted>") }

	for line, want := range map[string]string{
		"password                 = s3cr3t":   "password                 = <redacted>",
		"Password=abc":                        "Password=<redacted>",
		"ssl-password: x":                     "ssl-password: <redacted>",
		"pass = x":                            "pass = <redacted>",
		`password="quoted"`:                   `password=<redacted>`,
		"   binlog_format | ROW":              "   binlog_format | ROW",
		"  password_history | 0":              "  password_history | 0",
		"validate_password.policy | MEDIUM":   "validate_password.policy | MEDIUM",
		"      Old Passwords | OFF":           "      Old Passwords | OFF",
		"password_encryption = scram-sha-256": "password_encryption = scram-sha-256",
	} {
		assert.Equal(t, want, redact(line), line)
	}
	assert.NotContains(t, defaultConfigYAML, "LINES=", "LINES is a bash variable")
}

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
	"os/exec"
	"regexp"
	"strings"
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

// summaryReport is an excerpt of a pt-mysql-summary report from Percona Server 8.4.
const summaryReport = `# Noteworthy Variables #######################################
                 sql_mode | ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES
                log_error | /var/log/mysql/error.log
      log_replica_updates | ON
# Configuration File #########################################
              Config File | /etc/my.cnf

[mysqld]
datadir                             = /var/lib/mysql
log-error                           = /var/log/mysqld.log
# /etc/my.cnf.d/zz-pmm-qa.cnf

[mysqld]
max-connections                     = 1000
innodb-buffer-pool-size             = 256M
skip-name-resolve
# /etc/my.cnf.d/zz-pmm-otel-error-log.cnf

[mysqld]
log_error                           = /var/log/mysql/error.log
# Memory management library ##################################
jemalloc is not enabled in mysql config for process with id 74
# The End ####################################################
`

// runSummaryFilter runs the shipped pt_filter shell function on summaryReport with the given match.
func runSummaryFilter(t *testing.T, match string) (string, error) {
	t.Helper()
	for _, bin := range []string{"bash", "awk", "grep", "sed", "sort", "cut", "tr"} {
		_, err := exec.LookPath(bin)
		if err != nil {
			t.Skipf("%s is not installed", bin)
		}
	}
	fn := regexp.MustCompile(`(?s)\n( +)pt_filter\(\) \{\n.*?\n( +)\}\n`).FindStringSubmatch(defaultConfigYAML)
	require.Len(t, fn, 3, "the pmm_db_action command defines pt_filter")
	script := "set -euo pipefail\n" + fn[0] + "OUT=$(cat)\nMATCH=$1\npt_filter\n"
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script, "pt_filter", match)
	cmd.Stdin = strings.NewReader(summaryReport)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestDefaultConfigSummaryFilter(t *testing.T) {
	t.Parallel()

	t.Run("dashes and underscores match each other", func(t *testing.T) {
		t.Parallel()
		out, err := runSummaryFilter(t, "max_connections|log-error")
		require.NoError(t, err, out)
		assert.Equal(t, `# Noteworthy Variables #######################################
                log_error | /var/log/mysql/error.log
# Configuration File #########################################
              Config File | /etc/my.cnf
log-error                           = /var/log/mysqld.log
# /etc/my.cnf.d/zz-pmm-qa.cnf
max-connections                     = 1000
# /etc/my.cnf.d/zz-pmm-otel-error-log.cnf
log_error                           = /var/log/mysql/error.log
`, out)
	})

	t.Run("option lines of every config file", func(t *testing.T) {
		t.Parallel()
		out, err := runSummaryFilter(t, configOptionLines)
		require.NoError(t, err, out)
		assert.Equal(t, `# Configuration File #########################################
              Config File | /etc/my.cnf
datadir                             = /var/lib/mysql
log-error                           = /var/log/mysqld.log
# /etc/my.cnf.d/zz-pmm-qa.cnf
max-connections                     = 1000
innodb-buffer-pool-size             = 256M
skip-name-resolve
# /etc/my.cnf.d/zz-pmm-otel-error-log.cnf
log_error                           = /var/log/mysql/error.log
`, out)
	})

	t.Run("no match", func(t *testing.T) {
		t.Parallel()
		out, err := runSummaryFilter(t, "wsrep_cluster")
		require.NoError(t, err, out)
		assert.Equal(t, "No line of the report matches wsrep_cluster\n", out)
	})

	t.Run("invalid regex", func(t *testing.T) {
		t.Parallel()
		out, err := runSummaryFilter(t, "(")
		require.Error(t, err)
		assert.Equal(t, "Error: match is not a valid extended regular expression (grep -E): (\n", out)
	})
}

// configOptionLines is the match the Assistant prompts give for every option line of the MySQL config files.
const configOptionLines = `^[a-z0-9_.-]+ *(=|$)`

func TestDefaultConfigDocumentsConfigOptionLines(t *testing.T) {
	t.Parallel()
	assert.Contains(t, defaultConfigYAML, `match="`+configOptionLines+`"`)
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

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

package main

import (
	"errors"
	"os/exec"
	"testing"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// clickhouseClientAs runs query as user, whose password is its own name. It runs inside the container, because the
// otel users may only connect from there.
func clickhouseClientAs(t *testing.T, user, query string) (string, error) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "exec", "pmm-clickhouse-test",
		"clickhouse", "client", "--user", user, "--password", user, "--query", query).CombinedOutput()
	return string(out), err
}

func TestOtelUsers(t *testing.T) {
	t.Parallel()

	node := testNode(t, "otel")
	for _, q := range []string{
		"CREATE DATABASE otel",
		"CREATE TABLE otel.logs (x UInt8) ENGINE = Memory",
		"CREATE TABLE otel.otel_schema_migrations (x UInt8) ENGINE = Memory",
	} {
		_, err := node.db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	get := func(query string, args ...any) string {
		t.Helper()
		var v string
		require.NoError(t, node.db.GetContext(t.Context(), &v, query, args...), query)
		return v
	}

	for user, grant := range map[string]string{
		"otel_writer": "GRANT INSERT ON otel.logs TO otel_writer",
		"otel_reader": "GRANT SELECT ON otel.logs TO otel_reader",
	} {
		var grants []string
		require.NoError(t, node.db.SelectContext(t.Context(), &grants, "SHOW GRANTS FOR "+user))
		assert.Equal(t, []string{grant}, grants)

		// ClickHouse stores the two loopback addresses of the file as the host name "localhost".
		assert.Equal(t, "([],['localhost'],[],[])",
			get("SELECT toString(tuple(host_ip, host_names, host_names_regexp, host_names_like)) FROM system.users WHERE name = ?", user))

		// This connection comes from the Docker bridge.
		_, err := sqlx.Connect("clickhouse", "clickhouse://"+user+":"+user+"@127.0.0.1:19000/otel")
		exception, ok := errors.AsType[*clickhouse.Exception](err)
		require.True(t, ok, "%s logged in from another host: %v", user, err)
		assert.Equal(t, int32(516), exception.Code, "want AUTHENTICATION_FAILED, got %v", err)
	}

	for profile, settings := range map[string]map[string]string{
		"otel_writer": {
			"max_memory_usage":                "1073741824",
			"max_execution_time":              "60",
			"max_partitions_per_insert_block": "400",
		},
		"otel_reader": {
			"readonly":                        "1",
			"max_memory_usage":                "1073741824",
			"max_memory_usage_for_user":       "1073741824",
			"max_execution_time":              "60",
			"max_threads":                     "2",
			"max_concurrent_queries_for_user": "8",
		},
	} {
		for setting, want := range settings {
			assert.Equal(t, want, get("SELECT value FROM system.settings_profile_elements WHERE profile_name = ? AND setting_name = ?",
				profile, setting), "%s of %s", setting, profile)
		}
	}

	_, err := clickhouseClientAs(t, "otel_writer", "INSERT INTO otel.logs VALUES (1)")
	require.NoError(t, err)
	out, err := clickhouseClientAs(t, "otel_reader", "SELECT count() FROM otel.logs SETTINGS max_execution_time = 5")
	require.NoError(t, err, out)
	assert.Equal(t, "1\n", out)

	for _, tc := range []struct{ user, query string }{
		{"otel_writer", "INSERT INTO otel.otel_schema_migrations VALUES (1)"},
		{"otel_writer", "SELECT count() FROM otel.logs"},
		{"otel_writer", "SELECT count() FROM pmm_test.metrics"},
		{"otel_writer", "INSERT INTO pmm_test.metrics (queryid) VALUES ('x')"},
		{"otel_reader", "INSERT INTO otel.logs VALUES (1)"},
		{"otel_reader", "SELECT count() FROM otel.otel_schema_migrations"},
		{"otel_reader", "SELECT count() FROM pmm_test.metrics"},
		{"otel_reader", "SELECT count() FROM system.query_log"},
	} {
		out, err = clickhouseClientAs(t, tc.user, tc.query)
		require.Error(t, err, "%s: %s", tc.user, tc.query)
		assert.Contains(t, out, "ACCESS_DENIED", "%s: %s", tc.user, tc.query)
	}
}

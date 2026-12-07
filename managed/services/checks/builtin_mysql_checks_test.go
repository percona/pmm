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

package checks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMySQLReplicaSkippingErrorsCheck(t *testing.T) {
	t.Parallel()

	const name = "mysql_replica_running_skipping_errors_or_idempotent_mode"
	const anyDay = "2026-11-19"
	const service = "db1"

	// slaveOnly is the row the check's query returns on MySQL before 8.0.26 and on MariaDB,
	// both is the row it returns on MySQL 8.0.26 and later.
	slaveOnly := func(version, execMode, skipErrors string) map[string]any {
		return map[string]any{
			"version": version, "service": service,
			"slave_exec_mode": execMode, "slave_skip_errors": skipErrors,
		}
	}
	both := func(version, execMode, skipErrors string) map[string]any {
		return map[string]any{
			"version": version, "service": service,
			"slave_exec_mode": execMode, "slave_skip_errors": skipErrors,
			"replica_exec_mode": execMode, "replica_skip_errors": skipErrors,
		}
	}
	errorFinding := func(version, summary string) finding {
		return finding{
			Severity: "error",
			Summary:  summary,
			Labels:   map[string]string{"mysql_version": version, "service": service},
		}
	}

	for _, tc := range []struct {
		name string
		row  map[string]any
		want []finding
	}{
		{name: "5.7 healthy", row: slaveOnly("5.7.44-log", "STRICT", "OFF"), want: []finding{}},
		{name: "8.0.20 healthy", row: slaveOnly("8.0.20", "STRICT", "OFF"), want: []finding{}},
		{name: "8.0.26 healthy", row: both("8.0.26", "STRICT", "OFF"), want: []finding{}},
		{name: "8.4 healthy", row: both("8.4.13", "STRICT", "OFF"), want: []finding{}},
		{name: "9.7 healthy", row: both("9.7.4", "STRICT", "OFF"), want: []finding{}},
		{name: "26.7 healthy", row: both("26.7.0", "STRICT", "OFF"), want: []finding{}},
		{name: "26.10 healthy", row: both("26.10.0", "STRICT", "OFF"), want: []finding{}},
		{name: "Percona Server 26.7 healthy", row: both("26.7.0-1", "STRICT", "OFF"), want: []finding{}},
		{name: "MariaDB 10.11 healthy", row: slaveOnly("10.11.19-MariaDB-ubu2204", "STRICT", "OFF"), want: []finding{}},
		{name: "MariaDB reporting version 8.0.30 healthy", row: slaveOnly("8.0.30", "STRICT", "OFF"), want: []finding{}},
		{
			name: "MariaDB reporting version 8.0.30 idempotent",
			row:  slaveOnly("8.0.30", "IDEMPOTENT", "OFF"),
			want: []finding{errorFinding("8.0.30", "slave_exec_mode is IDEMPOTENT.")},
		},
		{
			name: "MariaDB 11.8 idempotent and skips errors",
			row:  slaveOnly("11.8.9-MariaDB-ubu2404", "IDEMPOTENT", "1062"),
			want: []finding{
				errorFinding("11.8.9-MariaDB-ubu2404", "slave_exec_mode is IDEMPOTENT."),
				errorFinding("11.8.9-MariaDB-ubu2404", "slave_skip_errors is configured as 1062."),
			},
		},
		{
			name: "8.0.20 skips errors",
			row:  slaveOnly("8.0.20", "STRICT", "1062"),
			want: []finding{errorFinding("8.0.20", "slave_skip_errors is configured as 1062.")},
		},
		{
			name: "8.0.25 skips errors",
			row:  slaveOnly("8.0.25", "STRICT", "1062"),
			want: []finding{errorFinding("8.0.25", "slave_skip_errors is configured as 1062.")},
		},
		{
			name: "8.0.26 skips errors",
			row:  both("8.0.26", "STRICT", "1062"),
			want: []finding{errorFinding("8.0.26", "replica_skip_errors is configured as 1062.")},
		},
		{
			name: "8.4 idempotent",
			row:  both("8.4.13", "IDEMPOTENT", "OFF"),
			want: []finding{errorFinding("8.4.13", "replica_exec_mode is IDEMPOTENT.")},
		},
		{
			name: "9.7 skips errors",
			row:  both("9.7.4", "STRICT", "1062"),
			want: []finding{errorFinding("9.7.4", "replica_skip_errors is configured as 1062.")},
		},
		{
			name: "26.10 idempotent and skips errors",
			row:  both("26.10.0", "IDEMPOTENT", "1062,1032"),
			want: []finding{
				errorFinding("26.10.0", "replica_exec_mode is IDEMPOTENT."),
				errorFinding("26.10.0", "replica_skip_errors is configured as 1062,1032."),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			results := runBuiltinCheck(t, name, anyDay, []map[string]any{tc.row})

			assert.Equal(t, tc.want, findings(results))
		})
	}
}

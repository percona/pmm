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
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/utils/secrets"
)

func TestCheckOtelPasswords(t *testing.T) {
	t.Parallel()

	const (
		needsBoth = "PMM_ENABLE_OTEL: an external ClickHouse needs both OTEL passwords: set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD " +
			"and PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables"
		onlyDefault = ": the built-in ClickHouse accepts only the default password"
	)
	for name, tc := range map[string]struct {
		writer, reader      secrets.Source
		builtIn, enableOtel bool
		want                string
	}{
		"built-in, defaults":                 {secrets.SourceDefault, secrets.SourceDefault, true, true, ""},
		"built-in, writer set":               {secrets.SourceEnv, secrets.SourceDefault, true, false, "credential clickhouse-otel-writer-password" + onlyDefault},
		"built-in, reader set":               {secrets.SourceDefault, secrets.SourceFile, true, true, "credential clickhouse-otel-reader-password" + onlyDefault},
		"external, defaults, OTEL not on":    {secrets.SourceDefault, secrets.SourceDefault, false, false, ""},
		"external, defaults, OTEL on":        {secrets.SourceDefault, secrets.SourceDefault, false, true, needsBoth},
		"external, reader default, OTEL on":  {secrets.SourceFile, secrets.SourceDefault, false, true, needsBoth},
		"external, both passwords, OTEL on":  {secrets.SourceFile, secrets.SourceEnv, false, true, ""},
		"external, both passwords, OTEL off": {secrets.SourceFile, secrets.SourceEnv, false, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkOtelPasswords([]secrets.Resolved{
				{Name: secrets.ClickHousePassword, Source: secrets.SourceEnv},
				{Name: secrets.ClickHouseOtelWriterPassword, Source: tc.writer},
				{Name: secrets.ClickHouseOtelReaderPassword, Source: tc.reader},
			}, tc.builtIn, tc.enableOtel)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
		})
	}
}

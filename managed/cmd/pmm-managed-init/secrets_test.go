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
		needsBoth = "PMM_ENABLE_OTEL: an external ClickHouse needs both OTEL passwords, other than the defaults: set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD " +
			"and PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables"
		onlyDefault = ": the built-in ClickHouse accepts only the default password"
	)
	type otelPassword struct {
		source    secrets.Source
		isDefault bool
	}
	var (
		unset       = otelPassword{secrets.SourceDefault, true}
		own         = otelPassword{secrets.SourceEnv, false}
		ownFile     = otelPassword{secrets.SourceFile, false}
		defaultEnv  = otelPassword{secrets.SourceEnv, true}
		defaultFile = otelPassword{secrets.SourceFile, true}
	)
	for name, tc := range map[string]struct {
		writer, reader      otelPassword
		builtIn, enableOtel bool
		want                string
	}{
		"built-in, defaults":                     {unset, unset, true, true, ""},
		"built-in, defaults set explicitly":      {defaultEnv, defaultFile, true, true, ""},
		"built-in, writer set":                   {own, unset, true, false, "credential clickhouse-otel-writer-password" + onlyDefault},
		"built-in, reader set":                   {unset, ownFile, true, true, "credential clickhouse-otel-reader-password" + onlyDefault},
		"external, defaults, OTEL not on":        {unset, unset, false, false, ""},
		"external, defaults, OTEL on":            {unset, unset, false, true, needsBoth},
		"external, defaults explicitly, OTEL on": {defaultEnv, defaultFile, false, true, needsBoth},
		"external, reader default, OTEL on":      {ownFile, defaultEnv, false, true, needsBoth},
		"external, both passwords, OTEL on":      {ownFile, own, false, true, ""},
		"external, both passwords, OTEL off":     {ownFile, own, false, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkOtelPasswords([]secrets.Resolved{
				{Name: secrets.ClickHousePassword, Source: secrets.SourceEnv},
				{Name: secrets.ClickHouseOtelWriterPassword, Source: tc.writer.source, IsDefault: tc.writer.isDefault},
				{Name: secrets.ClickHouseOtelReaderPassword, Source: tc.reader.source, IsDefault: tc.reader.isDefault},
			}, tc.builtIn, tc.enableOtel)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
		})
	}
}

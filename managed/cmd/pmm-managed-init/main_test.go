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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/utils/encryption"
)

func TestCheckHAEncryptionKey(t *testing.T) {
	t.Run("missing key is rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "pmm-encryption.key")
		t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, path)

		err := checkHAEncryptionKey()
		require.Error(t, err)
		assert.Contains(t, err.Error(), path)
		assert.Contains(t, err.Error(), "--generate-key")
	})

	t.Run("empty key is rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "pmm-encryption.key")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, path)

		err := checkHAEncryptionKey()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty or not a regular file")
	})

	t.Run("directory is rejected", func(t *testing.T) {
		path := t.TempDir()
		t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, path)

		err := checkHAEncryptionKey()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty or not a regular file")
	})

	t.Run("existing key is accepted", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "pmm-encryption.key")
		require.NoError(t, os.WriteFile(path, []byte("key"), 0o600))
		t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, path)

		assert.NoError(t, checkHAEncryptionKey())
	})
}

func TestCheckOtelDatabase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, qanName string
		builtIn       bool
		want          string
	}{
		{"", "", true, ""},
		{"otel", "pmm", true, ""},
		{"logs2", "pmm", false, ""},
		{"a;b", "pmm", false, "PMM_CLICKHOUSE_OTEL_DATABASE: invalid database name 'a;b'"},
		{"2logs", "pmm", false, "PMM_CLICKHOUSE_OTEL_DATABASE: invalid database name '2logs'"},
		{"pmm", "", false, "PMM_CLICKHOUSE_OTEL_DATABASE: must differ from the QAN database 'pmm'"},
		{"", "otel", false, "PMM_CLICKHOUSE_OTEL_DATABASE: must differ from the QAN database 'otel'"},
		{"logs2", "pmm", true, "PMM_CLICKHOUSE_OTEL_DATABASE: the built-in ClickHouse supports only the database 'otel'"},
	} {
		err := checkOtelDatabase(tc.name, tc.qanName, tc.builtIn)
		if tc.want == "" {
			require.NoError(t, err, "%+v", tc)
			continue
		}
		require.EqualError(t, err, tc.want, "%+v", tc)
	}
}

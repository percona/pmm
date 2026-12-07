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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nginxFixture = "server {\n    listen 8080;\n    listen 8443 ssl;\n    http2 on;\n}\n"

func TestNginxListeners(t *testing.T) {
	t.Parallel()

	t.Run("public port 443", func(t *testing.T) {
		t.Parallel()

		got, err := nginxListeners(nginxFixture, 443)
		require.NoError(t, err)
		assert.Equal(t, "server {\n    listen 127.0.0.1:8080;\n    listen 127.0.0.1:8443 ssl;\n    listen 443 ssl;\n    http2 on;\n}\n", got)
	})

	t.Run("public port 8443", func(t *testing.T) {
		t.Parallel()

		got, err := nginxListeners(nginxFixture, 8443)
		require.NoError(t, err)
		assert.Equal(t, "server {\n    listen 127.0.0.1:8080;\n    listen 8443 ssl;\n    http2 on;\n}\n", got)
	})

	t.Run("config changed upstream", func(t *testing.T) {
		t.Parallel()

		_, err := nginxListeners("server { listen 9000; }", 443)
		assert.ErrorContains(t, err, "the installer has to be updated")
	})
}

// The installer copies these files out of build/ansible, so a rename there has to fail here.
func TestRoleFilesExist(t *testing.T) {
	t.Parallel()

	for _, f := range roleFiles {
		assert.FileExists(t, filepath.Join("..", "ansible", f.src))
	}
}

// The listeners in the real config must be what nginxListeners expects.
func TestNginxListenersMatchShippedConfig(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "ansible", "roles/nginx/files/conf.d/pmm.conf"))
	require.NoError(t, err)

	got, err := nginxListeners(string(data), 443)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(got, "listen 443 ssl;"))
}

func TestUnitAndEnvTemplates(t *testing.T) {
	t.Parallel()

	assert.Contains(t, unitTemplate, "exec "+entrypointPath)
	assert.Contains(t, unitTemplate, "LD_LIBRARY_PATH="+ldLibraryPath)
	assert.Contains(t, envTemplate, "PMM_ENABLE_UPDATES=false")
	assert.Contains(t, supervisordConf, "files = supervisord.d/*.ini")
}

// A directory MkdirAll creates implicitly would stay owned by root, so every parent under /srv has to be listed.
func TestDataDirectoriesListTheirParents(t *testing.T) {
	t.Parallel()

	listed := map[string]bool{}
	for _, d := range dataDirectories {
		listed[d.path] = true
	}

	for _, d := range dataDirectories {
		for parent := filepath.Dir(d.path); strings.HasPrefix(parent, dataDir); parent = filepath.Dir(parent) {
			assert.True(t, listed[parent], "%s is not listed, but %s is", parent, d.path)
		}
	}
}

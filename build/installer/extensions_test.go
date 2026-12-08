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
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtensionsUnit(t *testing.T) {
	t.Parallel()

	unit := extensionsUnit(998, 997, defaultHTTPSPort)
	assert.Contains(t, unit, "User=998\n")
	assert.Contains(t, unit, "Group=997\n")
	assert.Contains(t, unit, "SupplementaryGroups=0\n")
	assert.Contains(t, unit, fmt.Sprintf("EXTENSIONS__UVICORN_PORT=%d\n", extensionsPort))
	assert.Contains(t, unit, "RootDirectory="+extensionsRoot+"\n")
	assert.Contains(t, unit, "BindReadOnlyPaths=/srv/extensions:/run/secrets/extensions\n")
	assert.Contains(t, unit, "BindPaths="+extensionsStateDir+":/home/extensions/state\n")
	assert.Contains(t, unit, "entrypoint.sh > >(exec cat) 2>&1'")
	// systemd would expand a single dollar itself.
	assert.Contains(t, unit, `BASE_URL="https://$${PMM_PUBLIC_ADDRESS}/extensions"`)
	assert.Contains(t, unit, `GF_SECURITY_ADMIN_PASSWORD="$${PMM_ADMIN_PASSWORD:-admin}"`)

	assert.Contains(t, extensionsUnit(998, 997, 8443), `${PMM_PUBLIC_ADDRESS}:8443/extensions"`)
	assert.Contains(t, extensionsAddress, fmt.Sprintf(":%d", extensionsPort))
	assert.Contains(t, extensionsServerEnv, "PMM_EXTENSIONS_ADDRESS="+extensionsAddress+"\n")
}

func TestEnsureEnvKey(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "pmm-server.env")
	require.NoError(t, os.WriteFile(file, []byte("PMM_ENABLE_NOMAD=0\n# PMM_PUBLIC_ADDRESS=old\n"), 0o600))

	require.NoError(t, ensureEnvKey(file, "PMM_ENABLE_NOMAD", "1"))
	require.NoError(t, ensureEnvKey(file, "PMM_PUBLIC_ADDRESS", "10.0.0.1"))
	require.NoError(t, ensureEnvKey(file, "PMM_PUBLIC_ADDRESS", "10.0.0.2"))

	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "PMM_ENABLE_NOMAD=0\n# PMM_PUBLIC_ADDRESS=old\nPMM_PUBLIC_ADDRESS=10.0.0.1\n", string(data))
}

func TestWriteRootfsAccounts(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "etc"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "etc/passwd"), []byte("root:x:0:0::/root:/bin/bash\nextensions:x:1001:1001::/home/extensions:/usr/sbin/nologin\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "etc/group"), []byte("root:x:0:\nextensions:x:1001:\n"), 0o644))

	require.NoError(t, writeRootfsAccounts(root, 998, 997))

	passwd, err := os.ReadFile(filepath.Join(root, "etc/passwd"))
	require.NoError(t, err)
	assert.Equal(t, "root:x:0:0::/root:/bin/bash\nextensions:x:998:997::/home/extensions:/usr/sbin/nologin\n", string(passwd))

	group, err := os.ReadFile(filepath.Join(root, "etc/group"))
	require.NoError(t, err)
	assert.Equal(t, "root:x:0:\nextensions:x:997:\n", string(group))
}

func TestHasExtensions(t *testing.T) {
	t.Parallel()

	i := &installer{m: manifest{Components: []component{{Name: "libs"}}}}
	assert.False(t, i.hasExtensions())

	i.m.Components = append(i.m.Components, component{Name: extensionsComponent, Type: componentRootfs})
	assert.True(t, i.hasExtensions())
}

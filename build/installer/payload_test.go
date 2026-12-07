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
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tarEntry struct {
	name     string
	typeflag byte
	body     string
	link     string
	mode     int64
}

func writeTarGz(t *testing.T, file string, entries []tarEntry) {
	t.Helper()

	f, err := os.Create(file)
	require.NoError(t, err)

	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typeflag, Mode: e.mode, Linkname: e.link, Size: int64(len(e.body))}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err = tw.Write([]byte(e.body))
		require.NoError(t, err)
	}

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	require.NoError(t, f.Close())
}

func TestExtractTarGz(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "usr/lib"), 0o750))

	tarball := filepath.Join(dir, "c.tar.gz")
	writeTarGz(t, tarball, []tarEntry{
		{name: "./usr/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "./usr/lib/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "./usr/sbin/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "./usr/sbin/tool", typeflag: tar.TypeReg, body: "binary", mode: 0o755},
		{name: "./usr/bin/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "./usr/bin/alias", typeflag: tar.TypeSymlink, link: "/usr/sbin/tool"},
		{name: "./usr/bin/hard", typeflag: tar.TypeLink, link: "./usr/sbin/tool"},
		{name: "../../escape", typeflag: tar.TypeReg, body: "x", mode: 0o644},
	})

	created, err := extractTarGz(tarball, root)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"/usr/sbin/tool", "/usr/bin/alias", "/usr/bin/hard", "/escape"}, created)

	data, err := os.ReadFile(filepath.Join(root, "usr/sbin/tool"))
	require.NoError(t, err)
	assert.Equal(t, "binary", string(data))

	info, err := os.Stat(filepath.Join(root, "usr/sbin/tool"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())

	target, err := os.Readlink(filepath.Join(root, "usr/bin/alias"))
	require.NoError(t, err)
	assert.Equal(t, "/usr/sbin/tool", target)

	data, err = os.ReadFile(filepath.Join(root, "usr/bin/hard"))
	require.NoError(t, err)
	assert.Equal(t, "binary", string(data))

	// Existing directories keep their mode.
	info, err = os.Stat(filepath.Join(root, "usr/lib"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o750), info.Mode().Perm())

	// A path with .. stays inside the root.
	assert.NoFileExists(t, filepath.Join(dir, "escape"))
	assert.FileExists(t, filepath.Join(root, "escape"))
}

func TestExtractTarGzReplacesSymlinkedDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "srv/data"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "usr/share"), 0o750))
	require.NoError(t, os.Symlink(filepath.Join(root, "srv/data"), filepath.Join(root, "usr/share/alerting")))

	tarball := filepath.Join(dir, "c.tar.gz")
	writeTarGz(t, tarball, []tarEntry{
		{name: "./usr/share/alerting/", typeflag: tar.TypeDir, mode: 0o755},
	})

	_, err := extractTarGz(tarball, root)
	require.NoError(t, err)

	info, err := os.Lstat(filepath.Join(root, "usr/share/alerting"))
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	assert.DirExists(t, filepath.Join(root, "srv/data"))
}

func TestExtractTarGzRejectsOtherTypes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tarball := filepath.Join(dir, "c.tar.gz")
	writeTarGz(t, tarball, []tarEntry{{name: "dev", typeflag: tar.TypeChar}})

	_, err := extractTarGz(tarball, filepath.Join(dir, "root"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported entry type")
}

func TestManifest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.tar.gz"), []byte("payload"), 0o644))

	sum, err := fileSHA256(filepath.Join(dir, "a.tar.gz"))
	require.NoError(t, err)

	write := func(m manifest) {
		data, err := json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, manifestName), data, 0o644))
	}

	write(manifest{Version: "3.9.0", Arch: "amd64", Components: []component{{Name: "a", Type: componentTree, File: "a.tar.gz", SHA256: sum}}})

	m, err := loadManifest(dir)
	require.NoError(t, err)
	assert.NoError(t, m.verify(dir))

	m.Components[0].SHA256 = "0000"
	err = m.verify(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "component 'a' is corrupted")

	write(manifest{Version: "3.9.0"})
	_, err = loadManifest(dir)
	require.EqualError(t, err, "bundle manifest is incomplete")

	_, err = loadManifest(t.TempDir())
	assert.ErrorContains(t, err, "reading bundle manifest")
}

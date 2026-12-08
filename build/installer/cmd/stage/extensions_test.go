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
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeLayer(t *testing.T, file string, names ...string) {
	t.Helper()

	f, err := os.Create(file)
	require.NoError(t, err)

	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	for _, n := range names {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}))
		_, err = tw.Write([]byte("x"))
		require.NoError(t, err)
	}

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	require.NoError(t, f.Close())
}

func listTarGz(t *testing.T, file string) []string {
	t.Helper()

	f, err := os.Open(file)
	require.NoError(t, err)
	defer f.Close()

	gz, err := gzip.NewReader(f)
	require.NoError(t, err)

	var names []string

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		require.NoError(t, err)
		names = append(names, hdr.Name)
	}
}

func TestRepackLayer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	layer := filepath.Join(dir, "layer.tar.gz")
	writeLayer(t, layer, "home/extensions/app/main.py", "wheels/numpy.whl", "./dev/null", "usr/bin/python3", "proc/1")

	out := filepath.Join(dir, "out.tar.gz")
	require.NoError(t, repackLayer(layer, out))
	assert.Equal(t, []string{"home/extensions/app/main.py", "usr/bin/python3"}, listTarGz(t, out))
}

func TestRepackLayerRejectsWhiteouts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	layer := filepath.Join(dir, "layer.tar.gz")
	writeLayer(t, layer, "usr/bin/.wh.python3")

	err := repackLayer(layer, filepath.Join(dir, "out.tar.gz"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "whiteout")
}

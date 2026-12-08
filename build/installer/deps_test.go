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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseLddMissing(t *testing.T) {
	t.Parallel()

	out := "\tlinux-vdso.so.1 (0x00007ffd)\n\tlibicuuc.so.67 => not found\n\tlibc.so.6 => /lib64/libc.so.6 (0x1)\n\tlibxml2.so.2 => not found\n"
	assert.Equal(t, []string{"libicuuc.so.67", "libxml2.so.2"}, parseLddMissing(out))
	assert.Empty(t, parseLddMissing("\tnot a dynamic executable\n"))
}

func TestResolveDebianPackages(t *testing.T) {
	t.Parallel()

	choices := [][]string{{"curl"}, {"libssl3", "libssl3t64"}, {"libldap2", "libldap-2.5-0"}}

	got, err := resolveDebianPackages(choices, func(name string) bool { return name != "libssl3" && name != "libldap2" })
	require.NoError(t, err)
	assert.Equal(t, []string{"curl", "libssl3t64", "libldap-2.5-0"}, got)

	_, err = resolveDebianPackages(choices, func(name string) bool { return name != "libssl3t64" && name != "libssl3" })
	assert.EqualError(t, err, "none of the packages libssl3, libssl3t64 is available, update the package index or add a repository")
}

func TestWithoutCurlIfPresent(t *testing.T) {
	t.Parallel()

	in := []string{"curl", "openssl"}
	got := withoutCurlIfPresent(in)
	assert.Equal(t, []string{"curl", "openssl"}, in)
	assert.Contains(t, got, "openssl")
}

func TestMissingChoices(t *testing.T) {
	t.Parallel()

	installed := func(n string) bool { return n == "curl" || n == "libssl3t64" }
	choices := [][]string{{"curl"}, {"tar"}, {"libssl3", "libssl3t64"}, {"libxml2", "libxml2-2"}}

	assert.Equal(t, [][]string{{"tar"}, {"libxml2", "libxml2-2"}}, missingChoices(choices, installed))
	assert.Empty(t, missingChoices([][]string{{"curl"}}, installed))
}

func TestMissingNames(t *testing.T) {
	t.Parallel()

	installed := func(n string) bool { return n == "tar" }

	assert.Equal(t, []string{"zlib"}, missingNames([]string{"tar", "zlib"}, installed))
	assert.Empty(t, missingNames([]string{"tar"}, installed))
}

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
	"debug/elf"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// hostLibs are the libraries expected on every supported host under the same soname: glibc and the ones
// Debian, Ubuntu and RHEL all ship in the same ABI.
var hostLibs = regexp.MustCompile(
	`^(ld-linux.*|linux-vdso|libc|libm|libdl|libpthread|librt|libresolv|libutil|libnsl|libgcc_s|libstdc\+\+|libz|libxml2|` +
		`libxslt|liblz4|libzstd|libreadline|libtinfo|libpam|libpam_misc|libgssapi_krb5|libkrb5|libk5crypto|libkrb5support|` +
		`libcom_err|libkeyutils|libselinux|libsystemd|libuuid|libpcre2-8|libcap|liblzma|libgcrypt|libgpg-error|libudev|libblkid|` +
		`libmount|libbz2|libffi|libaudit|libcap-ng|libeconf)\.so`,
)

// verifyLibraries fails the build when a bundled binary needs a library that neither the bundle nor
// the host is expected to provide, as ldd would report on a machine that has them installed.
func (s *stager) verifyLibraries() error {
	logf("Checking the shared libraries of the binaries")

	provided := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(s.work, "libs", libDir),
		filepath.Join(s.work, "postgresql", pgPrefix, "lib"),
	} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("listing %s: %w", dir, err)
		}

		for _, e := range entries {
			provided[e.Name()] = true
		}
	}

	var missing []string

	roots := []string{
		filepath.Join(s.work, "postgresql", pgPrefix, "bin"),
		filepath.Join(s.work, "postgresql", pgPrefix, "lib"),
		filepath.Join(s.work, "nginx", "usr/sbin"),
		filepath.Join(s.work, "libs", libDir),
	}

	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			f, err := elf.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close() //nolint:errcheck

			needed, err := f.ImportedLibraries()
			if err != nil {
				return fmt.Errorf("reading the libraries of %s: %w", p, err)
			}

			for _, lib := range needed {
				if !provided[lib] && !hostLibs.MatchString(lib) {
					missing = append(missing, fmt.Sprintf("%s needs %s", strings.TrimPrefix(p, s.work+"/"), lib))
				}
			}

			return nil
		})
		if err != nil {
			return fmt.Errorf("checking %s: %w", root, err)
		}
	}

	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("libraries that nothing provides:\n%s", strings.Join(missing, "\n"))
	}

	return nil
}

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
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// setuptoolsVersion provides pkg_resources, which Supervisor 4.2 imports and recent Pythons no longer ship.
const setuptoolsVersion = "80.9.0"

// bundledLibs are the sonames taken from Oracle Linux 9. They are named or versioned differently on Debian
// and Ubuntu, are not installed by default there, or, for OpenSSL, lack symbols that the nginx and
// PostgreSQL builds need on older releases.
var (
	bundledLibPackages = []string{
		"libicu", "numactl-libs", "liburing", "openldap", "cyrus-sasl-lib", "libxcrypt", "libatomic", "openssl-libs", "libevent",
	}
	bundledLibNames = regexp.MustCompile(
		`^(libicu(uc|i18n|data|io|tu)|liburing|libnuma|libcrypt|libldap|liblber|libsasl2|libatomic|libssl|libcrypto|libevent-\d+\.\d+)\.so\.\d+$`,
	)
)

type stager struct {
	arch              string
	out               string
	cache             string
	work              string
	clickhouseVersion string
	nginxVersion      string
	supervisorVersion string
	extensionsTag     string

	ppg        *repo
	clickhouse *repo
	nginx      *repo
	el9        []*repo
}

// fetch downloads the package from the repository and unpacks it into dir.
func (s *stager) fetch(ctx context.Context, r *repo, name, version, dir string) error {
	p, ok := r.find(name, s.arch, version)
	if !ok {
		return fmt.Errorf("package %s %s is not in repository %s", name, version, r.name)
	}

	file, err := r.download(ctx, p, s.cache)
	if err != nil {
		return err
	}

	return extractRPM(ctx, file, dir)
}

func (s *stager) postgresql(ctx context.Context, dir string) error {
	for _, name := range []string{"percona-postgresql18", "percona-postgresql18-libs", "percona-postgresql18-server", "percona-postgresql18-contrib"} {
		err := s.fetch(ctx, s.ppg, name, "", dir)
		if err != nil {
			return err
		}
	}

	// PMM uses no procedural language, and their modules would pull Perl and Python into the bundle.
	return removeMatching(dir, func(name string) bool {
		return strings.Contains(name, "plperl") || strings.Contains(name, "plpython") || strings.Contains(name, "pltcl")
	})
}

func (s *stager) nginxComponent(ctx context.Context, dir string) error {
	return s.fetch(ctx, s.nginx, "nginx", s.nginxVersion, dir)
}

func (s *stager) clickhouseComponent(ctx context.Context, dir string) error {
	for _, name := range []string{"clickhouse-common-static", "clickhouse-server", "clickhouse-client"} {
		err := s.fetch(ctx, s.clickhouse, name, s.clickhouseVersion, dir)
		if err != nil {
			return err
		}
	}

	// The configuration comes from build/ansible, and PMM does not use the ODBC bridge.
	err := os.RemoveAll(filepath.Join(dir, "etc"))
	if err != nil {
		return fmt.Errorf("removing the packaged configuration: %w", err)
	}

	return os.RemoveAll(filepath.Join(dir, "usr/bin/clickhouse-odbc-bridge")) //nolint:wrapcheck
}

func removeMatching(dir string, match func(string) bool) error {
	var found []string

	err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil && match(filepath.Base(p)) {
			found = append(found, p)
		}

		return err
	})
	if err != nil {
		return fmt.Errorf("searching %s: %w", dir, err)
	}

	for _, p := range found {
		err = os.RemoveAll(p)
		if err != nil {
			return fmt.Errorf("removing %s: %w", p, err)
		}
	}

	return nil
}

// libs unpacks the Oracle Linux 9 library packages and keeps the wanted sonames, each as a plain file.
func (s *stager) libs(ctx context.Context, dir string) error {
	raw := filepath.Join(s.work, "libs-raw")

	for _, name := range bundledLibPackages {
		var err error

		found := false
		for _, r := range s.el9 {
			if _, ok := r.find(name, s.arch, ""); ok {
				err = s.fetch(ctx, r, name, "", raw)
				found = true

				break
			}
		}

		if !found {
			return fmt.Errorf("package %s is in none of the Oracle Linux 9 repositories", name)
		}

		if err != nil {
			return err
		}
	}

	target := filepath.Join(dir, libDir)
	err := os.MkdirAll(target, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", target, err)
	}

	copied := 0

	for _, sub := range []string{"usr/lib64", "lib64", "usr/lib"} {
		entries, err := os.ReadDir(filepath.Join(raw, sub))
		if err != nil {
			continue
		}

		for _, e := range entries {
			if !bundledLibNames.MatchString(e.Name()) {
				continue
			}

			// ReadFile follows the symlink, so the soname ends up as a regular file.
			data, err := os.ReadFile(filepath.Join(raw, sub, e.Name())) //nolint:gosec
			if err != nil {
				return fmt.Errorf("reading %s: %w", e.Name(), err)
			}

			err = os.WriteFile(filepath.Join(target, e.Name()), data, modeDir) //nolint:gosec
			if err != nil {
				return fmt.Errorf("writing %s: %w", e.Name(), err)
			}
			copied++
		}
	}

	if copied == 0 {
		return errors.New("no libraries were found in the unpacked packages")
	}

	return nil
}

type pypiRelease struct {
	URLs []struct {
		Filename   string `json:"filename"`
		URL        string `json:"url"`
		PackageTyp string `json:"packagetype"`
		Digests    struct {
			SHA256 string `json:"sha256"`
		} `json:"digests"`
	} `json:"urls"`
}

// supervisor installs Supervisor and setuptools from their pure Python wheels, which run on the host's python3.
func (s *stager) supervisor(ctx context.Context, dir string) error {
	site := filepath.Join(dir, libDir, "python")

	for name, version := range map[string]string{"supervisor": s.supervisorVersion, "setuptools": setuptoolsVersion} {
		err := s.installWheel(ctx, name, version, site)
		if err != nil {
			return err
		}
	}

	bin := filepath.Join(dir, "usr/bin")
	err := os.MkdirAll(bin, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", bin, err)
	}

	for name, module := range map[string]string{"supervisord": "supervisord", "supervisorctl": "supervisorctl"} {
		const tmpl = "#!/bin/sh\nexec python3 -c 'import sys; sys.path.insert(0, \"/%s/python\"); from supervisor.%s import main; main()' \"$@\"\n"
		script := fmt.Sprintf(tmpl, libDir, module)

		err = os.WriteFile(filepath.Join(bin, name), []byte(script), modeDir)
		if err != nil {
			return fmt.Errorf("writing %s: %w", name, err)
		}
	}

	return nil
}

func (s *stager) installWheel(ctx context.Context, name, version, site string) error {
	meta, err := httpGet(ctx, fmt.Sprintf("https://pypi.org/pypi/%s/%s/json", name, version))
	if err != nil {
		return err
	}
	defer meta.Close() //nolint:errcheck

	var rel pypiRelease
	err = json.NewDecoder(meta).Decode(&rel)
	if err != nil {
		return fmt.Errorf("parsing the PyPI metadata of %s: %w", name, err)
	}

	for _, u := range rel.URLs {
		if u.PackageTyp != "bdist_wheel" || !strings.HasSuffix(u.Filename, "none-any.whl") {
			continue
		}

		file := filepath.Join(s.cache, u.Filename)

		sum, err := fileSum(file)
		if err != nil || sum != u.Digests.SHA256 {
			err = downloadFile(ctx, u.URL, file, u.Digests.SHA256)
			if err != nil {
				return err
			}
		}

		return unzipTo(file, site)
	}

	return fmt.Errorf("%s %s has no pure Python wheel", name, version)
}

func downloadFile(ctx context.Context, url, file, wantSum string) error {
	logf("Downloading %s", path.Base(file))

	body, err := httpGet(ctx, url)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck

	data, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", url, err)
	}

	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != wantSum {
		return fmt.Errorf("%s has checksum %s, PyPI lists %s", path.Base(file), got, wantSum)
	}

	return os.WriteFile(file, data, 0o644) //nolint:gosec,wrapcheck,mnd
}

func unzipTo(wheel, dir string) error {
	r, err := zip.OpenReader(wheel)
	if err != nil {
		return fmt.Errorf("opening %s: %w", wheel, err)
	}
	defer r.Close() //nolint:errcheck

	for _, f := range r.File {
		name := path.Clean("/" + f.Name)
		// Scripts and headers go to the environment, not into site-packages.
		if strings.Contains(name, ".data/") || f.FileInfo().IsDir() {
			continue
		}

		target := filepath.Join(dir, filepath.FromSlash(name))

		err = os.MkdirAll(filepath.Dir(target), modeDir)
		if err != nil {
			return fmt.Errorf("creating the directory of %s: %w", name, err)
		}

		err = copyZipFile(f, target)
		if err != nil {
			return err
		}
	}

	return nil
}

func copyZipFile(f *zip.File, target string) error {
	in, err := f.Open()
	if err != nil {
		return fmt.Errorf("reading %s: %w", f.Name, err)
	}
	defer in.Close() //nolint:errcheck

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec,mnd
	if err != nil {
		return fmt.Errorf("creating %s: %w", target, err)
	}

	_, err = io.Copy(out, in) //nolint:gosec
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("writing %s: %w", target, err)
	}

	return out.Close() //nolint:wrapcheck
}

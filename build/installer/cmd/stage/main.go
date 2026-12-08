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

// Command stage fetches the third-party components of the PMM Server installer from their repositories
// and writes each one as a tarball rooted at /. It needs only network access, rpm2cpio and cpio, so it
// runs on any Linux host. It is run by build/scripts/build-installer.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
)

const (
	modeDir  os.FileMode = 0o755
	libDir               = "usr/lib/pmm-server"
	pgPrefix             = "usr/pgsql-18"
)

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, ">>> "+format+"\n", args...)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx)
	stop()

	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	var s stager

	var arch string
	flag.StringVar(&arch, "arch", "", "amd64 or arm64")
	flag.StringVar(&s.out, "out", "", "directory to write the component tarballs to")
	flag.StringVar(&s.cache, "cache", "", "directory that keeps downloaded packages between runs")
	flag.StringVar(&s.clickhouseVersion, "clickhouse-version", "", "pinned ClickHouse version")
	flag.StringVar(&s.nginxVersion, "nginx-version", "", "pinned nginx version")
	flag.StringVar(&s.supervisorVersion, "supervisor-version", "", "pinned Supervisor version")
	flag.StringVar(&s.extensionsTag, "extensions-tag", "", "tag of the PMM Extensions image, amd64 only; empty leaves Extensions out")
	flag.Parse()

	switch arch {
	case "amd64":
		s.arch = "x86_64"
	case "arm64":
		s.arch = "aarch64"
	default:
		return fmt.Errorf("--arch must be amd64 or arm64, got '%s'", arch)
	}

	if s.out == "" || s.cache == "" || s.clickhouseVersion == "" || s.nginxVersion == "" || s.supervisorVersion == "" {
		return errors.New("--out, --cache, --clickhouse-version, --nginx-version and --supervisor-version are required")
	}

	var err error
	s.work, err = os.MkdirTemp("", "pmm-stage-")
	if err != nil {
		return fmt.Errorf("creating a work directory: %w", err)
	}
	defer os.RemoveAll(s.work) //nolint:errcheck

	for _, d := range []string{s.out, s.cache} {
		err = os.MkdirAll(d, modeDir)
		if err != nil {
			return fmt.Errorf("creating %s: %w", d, err)
		}
	}

	if arch == "arm64" && s.extensionsTag != "" {
		return errors.New("PMM Extensions is available for amd64 only, leave --extensions-tag empty for arm64")
	}

	return s.stageAll(ctx)
}

func (s *stager) stageAll(ctx context.Context) error {
	s.ppg = &repo{name: "ppg-18", url: "https://repo.percona.com/ppg-18/yum/release/9/RPMS/" + s.arch + "/"}
	s.clickhouse = &repo{name: "clickhouse", url: "https://packages.clickhouse.com/rpm/stable/"}
	s.nginx = &repo{name: "nginx", url: "https://nginx.org/packages/rhel/9/" + s.arch + "/"}
	s.el9 = []*repo{
		{name: "ol9-baseos", url: "https://yum.oracle.com/repo/OracleLinux/OL9/baseos/latest/" + s.arch + "/"},
		{name: "ol9-appstream", url: "https://yum.oracle.com/repo/OracleLinux/OL9/appstream/" + s.arch + "/"},
	}

	for _, r := range append([]*repo{s.ppg, s.clickhouse, s.nginx}, s.el9...) {
		logf("Reading the metadata of %s", r.name)
		err := r.load(ctx)
		if err != nil {
			return err
		}
	}

	steps := []struct {
		name string
		fn   func(context.Context, string) error
	}{
		{"postgresql", s.postgresql},
		{"nginx", s.nginxComponent},
		{"clickhouse", s.clickhouseComponent},
		{"libs", s.libs},
		{"supervisor", s.supervisor},
	}

	for _, step := range steps {
		dir := filepath.Join(s.work, step.name)
		logf("Staging %s", step.name)

		err := step.fn(ctx, dir)
		if err != nil {
			return fmt.Errorf("staging %s: %w", step.name, err)
		}
	}

	err := s.verifyLibraries()
	if err != nil {
		return err
	}

	if s.extensionsTag != "" {
		err = s.extensions(ctx, s.extensionsTag)
		if err != nil {
			return fmt.Errorf("staging extensions: %w", err)
		}
	}

	for _, step := range steps {
		err = packTree(filepath.Join(s.work, step.name), filepath.Join(s.out, step.name+".tar.gz"))
		if err != nil {
			return err
		}
	}

	return nil
}

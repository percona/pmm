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
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// uninstallDirectories hold configuration and code the installer put in place; none of them hold monitoring data.
var uninstallDirectories = []string{
	ansibleDir,
	"/etc/nginx",
	"/etc/grafana",
	"/etc/clickhouse-server",
	"/etc/clickhouse-client",
	"/etc/supervisord.d",
	envDir,
	bundledLibDir,
	"/usr/pgsql-18",
	"/usr/lib64/nginx",
	"/usr/share/nginx",
	"/var/log/nginx",
	"/var/log/clickhouse-server",
	"/var/lib/clickhouse",
	"/usr/share/pmm-managed",
	"/usr/share/pmm-server",
	"/usr/share/pmm-ui",
	"/usr/share/percona-dashboards",
	"/usr/share/grafana",
	"/var/lib/grafana",
	"/var/lib/cloud/scripts/per-boot/generate-ssl-certificate",
	"/var/lib/cloud/scripts/per-boot/upgrade-certificate",
}

func (i *installer) uninstall() error {
	if i.opts.purge && !i.opts.yes {
		return errors.New("--purge deletes all PMM data under /srv for good, add --yes to confirm")
	}

	i.l.Info("Stopping PMM Server")
	if fileExists(unitPath) {
		_ = i.run("systemctl", "disable", "--now", serviceName)
	}

	if err := os.Remove(unitPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", unitPath, err)
	}
	_ = i.run("systemctl", "daemon-reload")

	list, err := os.ReadFile(filepath.Join(stateDir, filesList)) //nolint:gosec
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("reading the installed files list: %w", err)
	}

	i.l.Info("Removing installed files")
	for _, f := range strings.Fields(string(list)) {
		if err = os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			i.l.Warnf("Could not remove %s: %s", f, err)
		}
	}

	paths := append([]string{
		entrypointPath, "/opt/switch-config.sh", "/etc/supervisord.conf", "/etc/victoriametrics-promscrape.yml",
		"/usr/local/sbin/change-admin-password", "/usr/local/percona", "/usr/sbin/pmm-admin", "/usr/sbin/pmm-agent", stateDir,
	}, uninstallDirectories...)

	for _, p := range paths {
		if err = os.RemoveAll(p); err != nil {
			i.l.Warnf("Could not remove %s: %s", p, err)
		}
	}

	if !i.opts.purge {
		i.l.Infof("The data in %s and the '%s' user are kept. Run the installer again to reuse them, or uninstall with --purge --yes to delete them", dataDir, pmmUser)
		return nil
	}

	i.l.Warnf("Deleting %s", dataDir)
	if err = os.RemoveAll(dataDir); err != nil {
		return fmt.Errorf("removing %s: %w", dataDir, err)
	}

	if _, err = user.Lookup(pmmUser); err == nil {
		return i.run("userdel", pmmUser)
	}

	return nil
}

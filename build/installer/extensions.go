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
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	extensionsComponent = "extensions"
	extensionsService   = "pmm-extensions"
	extensionsUnitPath  = "/etc/systemd/system/pmm-extensions.service"
	extensionsUser      = "pmm-extensions"
	extensionsRoot      = "/opt/pmm-extensions/rootfs"
	extensionsStateDir  = dataDir + "/extensions-state"
	// Port 9000, the one of the image, belongs to ClickHouse on this host.
	extensionsPort    = 9100
	extensionsAddress = "127.0.0.1:9100"
	extensionsHealth  = "http://127.0.0.1:9100/health"
	extensionsWait    = 5 * time.Minute
	nomadPort         = 4647
)

// extensionsServerEnv switches PMM Server's side of PMM Extensions on: the reverse proxy, the PostgreSQL role
// and the secrets directory. The side-car shares the host's network, so it reaches PostgreSQL on the loopback.
const extensionsServerEnv = `Environment=PMM_ENABLE_EXTENSIONS=1
Environment=PMM_EXTENSIONS_ADDRESS=` + extensionsAddress + `
Environment=PMM_EXTENSIONS_POSTGRES_SUBNETS=127.0.0.1/32
`

// extensionsUnitTemplate runs the image's own entrypoint, and so its own Supervisor, in a chroot of the unpacked
// image: the image brings Python and the libraries, so it does not depend on the host distribution.
// The arguments are the user id, the group id and the port suffix of the public URL.
const extensionsUnitTemplate = `[Unit]
Description=PMM Extensions
Documentation=https://docs.percona.com/percona-monitoring-and-management/3/apps/deploy-pmm-extensions.html
After=pmm-server.service
PartOf=pmm-server.service

[Service]
Type=simple
User=%[1]d
Group=%[2]d
# PMM Server publishes the secrets for group 0, as it does for the container.
SupplementaryGroups=0
EnvironmentFile=` + envPath + `
Environment=SECRETS_DIR=/run/secrets/extensions
Environment=EXTENSIONS_DB_HOST=127.0.0.1
Environment=EXTENSIONS__UVICORN_HOST=127.0.0.1
Environment=EXTENSIONS__UVICORN_PORT=9100
Environment=INVENTORY__UVICORN_HOST=127.0.0.1
Environment=TASKS__UVICORN_HOST=127.0.0.1
RootDirectory=` + extensionsRoot + `
MountAPIVFS=yes
PrivateTmp=yes
BindReadOnlyPaths=` + dataDir + `/extensions:/run/secrets/extensions
BindPaths=` + extensionsStateDir + `:/home/extensions/state
WorkingDirectory=/home/extensions/app
# Supervisor opens /dev/stdout, which fails on the socket systemd connects the journal with; a pipe works.
# The entrypoint waits for PMM Server to publish its secrets and to answer, then creates its own Grafana token.
ExecStart=/bin/bash -c 'export BASE_URL="https://$${PMM_PUBLIC_ADDRESS}%[3]s/extensions" \
GF_SECURITY_ADMIN_USER=admin GF_SECURITY_ADMIN_PASSWORD="$${PMM_ADMIN_PASSWORD:-admin}"; \
exec /home/extensions/app/entrypoint.sh > >(exec cat) 2>&1'
KillMode=mixed
TimeoutStopSec=60
Restart=on-failure
RestartSec=10
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
`

// hasExtensions tells whether this bundle carries PMM Extensions, which is published for amd64 only.
func (i *installer) hasExtensions() bool {
	return slices.ContainsFunc(i.m.Components, func(c component) bool { return c.Name == extensionsComponent })
}

// installExtensionsRoot replaces the unpacked image, which holds no state: that lives under /srv.
func installExtensionsRoot(tarball string) error {
	err := os.RemoveAll(extensionsRoot)
	if err != nil {
		return fmt.Errorf("removing the previous %s: %w", extensionsRoot, err)
	}

	err = os.MkdirAll(extensionsRoot, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", extensionsRoot, err)
	}

	_, err = extractTarGz(tarball, extensionsRoot)

	return err
}

// ensureExtensionsUser returns the ids the side-car runs as, creating the account on the first install.
func (i *installer) ensureExtensionsUser() (int, int, error) {
	_, err := user.Lookup(extensionsUser)
	if err != nil {
		i.l.Infof("Creating the '%s' system user", extensionsUser)

		err = i.run("useradd", "--system", "--user-group", "--home-dir", "/home/extensions", "--no-create-home",
			"--shell", "/usr/sbin/nologin", "--comment", "PMM Extensions", extensionsUser)
		if err != nil {
			return 0, 0, err
		}
	}

	u, err := user.Lookup(extensionsUser)
	if err != nil {
		return 0, 0, fmt.Errorf("looking up user '%s': %w", extensionsUser, err)
	}

	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing uid '%s': %w", u.Uid, err)
	}

	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, fmt.Errorf("parsing gid '%s': %w", u.Gid, err)
	}

	return uid, gid, nil
}

// prepareExtensions gives the unpacked image to the account it runs as and hands the secrets directory to it.
func (i *installer) prepareExtensions() error {
	uid, gid, err := i.ensureExtensionsUser()
	if err != nil {
		return err
	}

	app := filepath.Join(extensionsRoot, "home/extensions")

	// The image's application directory is readable by group only; the account's group takes over from the image's.
	err = filepath.WalkDir(app, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		return os.Lchown(p, 0, gid) //nolint:gosec
	})
	if err != nil {
		return fmt.Errorf("changing the group of %s: %w", app, err)
	}

	// The side-car writes its staged bundles there.
	err = os.Lchown(filepath.Join(app, "app/var"), uid, gid)
	if err != nil {
		return fmt.Errorf("changing the owner of the application's var directory: %w", err)
	}

	err = writeRootfsAccounts(extensionsRoot, uid, gid)
	if err != nil {
		return err
	}

	err = os.WriteFile(filepath.Join(extensionsRoot, "etc/hosts"), []byte("127.0.0.1 localhost pmm-server\n"), modeFile)
	if err != nil {
		return fmt.Errorf("writing the hosts file of the image: %w", err)
	}

	err = os.MkdirAll(filepath.Join(extensionsRoot, "run/secrets/extensions"), modeDir)
	if err != nil {
		return fmt.Errorf("creating the secrets mount point: %w", err)
	}

	// The encryption key of the side-car's settings is kept here, so it survives an upgrade of the image.
	err = os.MkdirAll(extensionsStateDir, modeOwnerDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", extensionsStateDir, err)
	}

	err = os.Lchown(extensionsStateDir, uid, gid)
	if err != nil {
		return fmt.Errorf("changing the owner of %s: %w", extensionsStateDir, err)
	}

	// PMM Server checks that the directory is setgid for group 0, and the side-car reads the files through that group.
	secrets := dataDir + "/extensions"

	pmm, err := user.Lookup(pmmUser)
	if err != nil {
		return fmt.Errorf("looking up user '%s': %w", pmmUser, err)
	}

	pmmUID, err := strconv.Atoi(pmm.Uid)
	if err != nil {
		return fmt.Errorf("parsing uid '%s': %w", pmm.Uid, err)
	}

	err = os.Lchown(secrets, pmmUID, 0)
	if err != nil {
		return fmt.Errorf("changing the owner of %s: %w", secrets, err)
	}

	err = os.Chmod(secrets, modeSharedDir)
	if err != nil {
		return fmt.Errorf("setting the mode of %s: %w", secrets, err)
	}

	return nil
}

// writeRootfsAccounts replaces the image's account, which has a fixed id, with the one this host created.
func writeRootfsAccounts(root string, uid, gid int) error {
	files := []struct{ name, line string }{
		{"passwd", fmt.Sprintf("extensions:x:%d:%d::/home/extensions:/usr/sbin/nologin", uid, gid)},
		{"group", fmt.Sprintf("extensions:x:%d:", gid)},
	}

	for _, f := range files {
		file := filepath.Join(root, "etc", f.name)

		data, err := os.ReadFile(file) //nolint:gosec
		if err != nil {
			return fmt.Errorf("reading %s: %w", file, err)
		}

		var lines []string
		for l := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
			if !strings.HasPrefix(l, "extensions:") {
				lines = append(lines, l)
			}
		}
		lines = append(lines, f.line)

		err = os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), modeFile)
		if err != nil {
			return fmt.Errorf("writing %s: %w", file, err)
		}
	}

	return nil
}

// extensionsUnit renders the unit for the account and the port of the public URL, which has no suffix on 443.
func extensionsUnit(uid, gid, httpsPort int) string {
	suffix := ""
	if httpsPort != defaultHTTPSPort {
		suffix = fmt.Sprintf(":%d", httpsPort)
	}

	return fmt.Sprintf(extensionsUnitTemplate, uid, gid, suffix)
}

func (i *installer) installExtensionsService() error {
	u, err := user.Lookup(extensionsUser)
	if err != nil {
		return fmt.Errorf("looking up user '%s': %w", extensionsUser, err)
	}

	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return fmt.Errorf("parsing uid '%s': %w", u.Uid, err)
	}

	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return fmt.Errorf("parsing gid '%s': %w", u.Gid, err)
	}

	err = os.WriteFile(extensionsUnitPath, []byte(extensionsUnit(uid, gid, i.opts.httpsPort)), modeFile)
	if err != nil {
		return fmt.Errorf("writing %s: %w", extensionsUnitPath, err)
	}

	return nil
}

// ensureEnvKey appends key=value to the environment file unless the file already sets the key, so an
// upgrade adds what a new version needs and leaves what the user chose.
func ensureEnvKey(file, key, value string) error {
	f, err := os.Open(file) //nolint:gosec
	if err != nil {
		return fmt.Errorf("opening %s: %w", file, err)
	}

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(strings.TrimSpace(sc.Text()), key+"=") {
			_ = f.Close()
			return nil
		}
	}
	_ = f.Close()

	err = sc.Err()
	if err != nil {
		return fmt.Errorf("reading %s: %w", file, err)
	}

	out, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, modeOwnerFile) //nolint:gosec
	if err != nil {
		return fmt.Errorf("opening %s: %w", file, err)
	}

	_, err = fmt.Fprintf(out, "%s=%s\n", key, value)
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("writing %s: %w", file, err)
	}

	return out.Close() //nolint:wrapcheck
}

// publicAddress is what PMM Clients use to reach the server: the address of the default route.
func publicAddress() string {
	addrs := hostAddresses()
	if len(addrs) > 0 {
		return addrs[0]
	}

	host, err := os.Hostname()
	if err != nil {
		return "localhost"
	}

	return host
}

// configureExtensionsEnv adds the settings PMM Extensions needs to the environment file.
func configureExtensionsEnv(file string) error {
	for _, kv := range [][2]string{
		{"PMM_ENABLE_NOMAD", "1"},
		{"PMM_PUBLIC_ADDRESS", publicAddress()},
	} {
		err := ensureEnvKey(file, kv[0], kv[1])
		if err != nil {
			return err
		}
	}

	return nil
}

// waitExtensions waits for the side-car's API, which comes up after PMM Server has published its secrets.
func (i *installer) waitExtensions() error {
	client := &http.Client{Timeout: requestTimeout}
	deadline := time.Now().Add(extensionsWait)

	for time.Now().Before(deadline) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, extensionsHealth, nil)
		if err != nil {
			return fmt.Errorf("creating the health request: %w", err)
		}

		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		if state := serviceState(extensionsService); state == "failed" || state == "inactive" {
			return fmt.Errorf("the %s service is %s, see: journalctl -u %s", extensionsService, state, extensionsService)
		}

		time.Sleep(pollInterval)
	}

	return fmt.Errorf("PMM Extensions did not become ready within %s, see: journalctl -u %s", extensionsWait, extensionsService)
}

// uninstallExtensions removes the service and the unpacked image. The account and the state go with --purge.
func (i *installer) uninstallExtensions() {
	if fileExists(extensionsUnitPath) {
		_ = i.run("systemctl", "disable", "--now", extensionsService)
	}

	err := os.Remove(extensionsUnitPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		i.l.Warnf("Could not remove %s: %s", extensionsUnitPath, err)
	}

	err = os.RemoveAll(filepath.Dir(extensionsRoot))
	if err != nil {
		i.l.Warnf("Could not remove %s: %s", filepath.Dir(extensionsRoot), err)
	}
}

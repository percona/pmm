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
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sirupsen/logrus"
)

const (
	pmmUser       = "pmm"
	pmmGroup      = "pmm"
	dataDir       = "/srv"
	stateDir      = "/var/lib/pmm-installer"
	filesList     = "files.txt"
	bundledLibDir = "/usr/lib/pmm-server"
	// libpq and the extensions live with PostgreSQL, the rest of the libraries with the bundle.
	ldLibraryPath  = "/usr/pgsql-18/lib:" + bundledLibDir
	ansibleDir     = "/opt/ansible"
	entrypointPath = "/opt/entrypoint.sh"
	internalPort   = 8443
)

type options struct {
	payloadDir string
	httpsPort  int
	force      bool
	skipDeps   bool
	skipFW     bool
	noStart    bool
	purge      bool
	yes        bool
}

type installer struct {
	opts  options
	l     *logrus.Entry
	m     manifest
	facts hostFacts
	// freshEnv is true when this run created the environment file, so the admin password is the one it wrote.
	freshEnv bool
}

func (i *installer) run(name string, args ...string) error {
	return i.runEnv(nil, name, args...)
}

func (i *installer) runEnv(env []string, name string, args ...string) error {
	i.l.Debugf("Running %s %s", name, strings.Join(args, " "))

	cmd := exec.Command(name, args...) //nolint:gosec
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running %s: %w", name, err)
	}

	return nil
}

func (i *installer) install() error {
	var err error

	i.m, err = loadManifest(i.opts.payloadDir)
	if err != nil {
		return err
	}

	i.l.Infof("PMM Server %s installer for %s", i.m.Version, i.m.Arch)

	ports := []int{i.opts.httpsPort}
	if i.opts.httpsPort != internalPort {
		ports = append(ports, internalPort)
	}

	// An installed server holds its own ports.
	upgrading := fileExists(unitPath)
	i.facts = gatherFacts(dataDir, ports, !upgrading)

	if err = i.preflight(); err != nil {
		return err
	}

	i.l.Info("Verifying the bundled components")
	if err = i.m.verify(i.opts.payloadDir); err != nil {
		return err
	}

	if !i.opts.skipDeps {
		i.l.Info("Installing host packages")
		if err = i.installHostPackages(); err != nil {
			return fmt.Errorf("installing host packages: %w", err)
		}
	}

	if upgrading {
		i.l.Info("Existing installation found, stopping PMM Server for the upgrade")
		if err = i.run("systemctl", "stop", serviceName); err != nil {
			return err
		}
	}

	if err = i.ensureUser(); err != nil {
		return err
	}

	if err = i.installComponents(); err != nil {
		return err
	}

	if err = i.installConfiguration(); err != nil {
		return err
	}

	if err = i.prepareDirectories(); err != nil {
		return err
	}

	if err = i.verifyLibraries(); err != nil {
		return err
	}

	if err = i.installService(); err != nil {
		return err
	}

	if !i.opts.skipFW {
		i.configureFirewall()
	}

	if i.opts.noStart {
		i.l.Infof("PMM Server is installed. Start it with: systemctl start %s", serviceName)
		return nil
	}

	i.l.Info("Starting PMM Server, the first start initializes the databases and takes a few minutes")
	if err = i.run("systemctl", "enable", "--now", serviceName); err != nil {
		return err
	}

	if err = i.waitReady(); err != nil {
		return err
	}

	i.printSummary()

	return nil
}

func (i *installer) preflight() error {
	results := runChecks(i.facts, i.m.Arch)

	for _, r := range results {
		switch r.status {
		case statusOK:
			i.l.Infof("  ok  %s: %s", r.name, r.detail)
		case statusWarn:
			i.l.Warnf("%s: %s", r.name, r.detail)
		case statusFail:
			i.l.Errorf("%s: %s", r.name, r.detail)
		}
	}

	if !hasFailures(results) {
		return nil
	}

	if i.opts.force {
		i.l.Warn("Continuing despite failed checks because --force was given")
		return nil
	}

	return errors.New("system requirements are not met, fix the failed checks above or use --force to install anyway")
}

func (i *installer) ensureUser() error {
	if _, err := user.Lookup(pmmUser); err == nil {
		return nil
	}

	i.l.Infof("Creating the '%s' system user", pmmUser)

	return i.run("useradd", "--system", "--user-group", "--home-dir", dataDir, "--no-create-home",
		"--shell", "/usr/sbin/nologin", "--comment", "PMM Server", pmmUser)
}

// installComponents unpacks every bundled component and records what it wrote, so uninstall removes only that.
func (i *installer) installComponents() error {
	var written []string

	for _, c := range i.m.Components {
		i.l.Infof("Installing %s", c.Name)

		file := filepath.Join(i.opts.payloadDir, c.File)

		switch c.Type {
		case componentTree:
			files, err := extractTarGz(file, "/")
			if err != nil {
				return fmt.Errorf("installing component '%s': %w", c.Name, err)
			}
			written = append(written, files...)

		case componentClient:
			files, err := i.installClient(file)
			if err != nil {
				return fmt.Errorf("installing component '%s': %w", c.Name, err)
			}
			written = append(written, files...)

		default:
			return fmt.Errorf("component '%s' has unknown type '%s'", c.Name, c.Type)
		}
	}

	return i.recordFiles(written)
}

// installClient runs the client's own install script, as the Docker image build does.
func (i *installer) installClient(tarball string) ([]string, error) {
	tmp, err := os.MkdirTemp("", "pmm-client-")
	if err != nil {
		return nil, fmt.Errorf("creating a temporary directory: %w", err)
	}
	defer os.RemoveAll(tmp) //nolint:errcheck

	if _, err = extractTarGz(tarball, tmp); err != nil {
		return nil, err
	}

	script, err := filepath.Glob(filepath.Join(tmp, "*", "install_tarball"))
	if err != nil || len(script) != 1 {
		return nil, fmt.Errorf("the client tarball must contain exactly one install_tarball script, found %d", len(script))
	}

	if err = i.runEnv([]string{"PMM_USER=" + pmmUser, "PMM_GROUP=root"}, script[0]); err != nil {
		return nil, err
	}

	var files []string
	for _, name := range []string{"pmm-admin", "pmm-agent"} {
		link := filepath.Join("/usr/sbin", name)
		if err = os.RemoveAll(link); err != nil {
			return nil, fmt.Errorf("replacing %s: %w", link, err)
		}

		if err = os.Symlink("/usr/local/percona/pmm/bin/"+name, link); err != nil {
			return nil, fmt.Errorf("linking %s: %w", link, err)
		}
		files = append(files, link)
	}

	// install_tarball lays down the rest of the client tree itself.
	err = filepath.WalkDir("/usr/local/percona/pmm", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasSuffix(path, "/config/pmm-agent.yaml") {
			files = append(files, path)
		}

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listing the installed client files: %w", err)
	}

	return files, nil
}

func (i *installer) recordFiles(written []string) error {
	list := filepath.Join(stateDir, filesList)

	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", stateDir, err)
	}

	if previous, err := os.ReadFile(list); err == nil { //nolint:gosec
		written = append(written, strings.Fields(string(previous))...)
	}

	slices.Sort(written)
	written = slices.Compact(written)

	if err := os.WriteFile(list, []byte(strings.Join(written, "\n")+"\n"), 0o644); err != nil { //nolint:gosec
		return fmt.Errorf("writing the installed files list: %w", err)
	}

	return nil
}

func (i *installer) prepareDirectories() error {
	u, err := user.Lookup(pmmUser)
	if err != nil {
		return fmt.Errorf("looking up user '%s': %w", pmmUser, err)
	}

	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return fmt.Errorf("parsing uid '%s': %w", u.Uid, err)
	}

	for _, d := range dataDirectories {
		if err = os.MkdirAll(d.path, d.mode); err != nil {
			return fmt.Errorf("creating %s: %w", d.path, err)
		}

		if err = os.Chmod(d.path, d.mode); err != nil {
			return fmt.Errorf("setting the mode of %s: %w", d.path, err)
		}

		if err = os.Lchown(d.path, uid, 0); err != nil {
			return fmt.Errorf("changing the owner of %s: %w", d.path, err)
		}
	}

	// pmm-managed and the entrypoint rewrite configuration at runtime, so the service user owns it.
	// The group is root, as in the Docker image.
	for _, p := range ownedPaths {
		err = filepath.WalkDir(p, func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}

			return os.Lchown(path, uid, 0)
		})
		if err != nil {
			return fmt.Errorf("changing the owner of %s: %w", p, err)
		}
	}

	return nil
}

// verifyLibraries fails early, with the names, when a bundled binary cannot find a library on this host.
func (i *installer) verifyLibraries() error {
	var problems []string

	for _, binary := range linkedBinaries {
		if !fileExists(binary) {
			continue
		}

		missing, err := i.missingLibraries(binary)
		if err != nil {
			return err
		}

		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s needs %s", binary, strings.Join(missing, ", ")))
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("shared libraries are missing on this host: %s", strings.Join(problems, "; "))
	}

	return nil
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

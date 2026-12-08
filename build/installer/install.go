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
	"context"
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
	// The path holds libpq and the extensions, which live with PostgreSQL, and the rest of the libraries.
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

	cmd := exec.CommandContext(context.Background(), name, args...) //nolint:gosec
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr

	err := cmd.Run()
	if err != nil {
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

	err = i.preflight()
	if err != nil {
		return err
	}

	i.l.Info("Verifying the bundled components")
	err = i.m.verify(i.opts.payloadDir)
	if err != nil {
		return err
	}

	if !i.opts.skipDeps {
		i.l.Info("Installing host packages")
		err = i.installHostPackages()
		if err != nil {
			return fmt.Errorf("installing host packages: %w", err)
		}
	}

	if upgrading {
		i.l.Info("Existing installation found, stopping PMM Server for the upgrade")
		err = i.run("systemctl", "stop", serviceName)
		if err != nil {
			return err
		}
	}

	err = i.ensureUser()
	if err != nil {
		return err
	}

	err = i.installComponents()
	if err != nil {
		return err
	}

	err = i.installConfiguration()
	if err != nil {
		return err
	}

	err = i.prepareDirectories()
	if err != nil {
		return err
	}

	err = i.verifyLibraries()
	if err != nil {
		return err
	}

	if i.hasExtensions() {
		err = i.prepareExtensions()
		if err != nil {
			return err
		}
	}

	err = i.installService()
	if err != nil {
		return err
	}

	if !i.opts.skipFW {
		i.configureFirewall()
	}

	if i.opts.noStart {
		i.l.Infof("PMM Server is installed. Start it with: systemctl start %s", serviceName)
		if i.hasExtensions() {
			i.l.Infof("Then start PMM Extensions with: systemctl start %s", extensionsService)
		}
		return nil
	}

	i.l.Info("Starting PMM Server, the first start initializes the databases and takes a few minutes")
	err = i.run("systemctl", "enable", "--now", serviceName)
	if err != nil {
		return err
	}

	err = i.waitReady()
	if err != nil {
		return err
	}

	extensionsUp := false
	if i.hasExtensions() {
		extensionsUp = i.startExtensions()
	}

	i.printSummary(extensionsUp)

	return nil
}

// startExtensions starts the side-car once PMM Server answers. A failure is reported, not fatal: PMM Server works without it.
func (i *installer) startExtensions() bool {
	i.l.Info("Starting PMM Extensions")

	err := i.run("systemctl", "enable", "--now", extensionsService)
	if err == nil {
		err = i.waitExtensions()
	}

	if err != nil {
		i.l.Warnf("PMM Extensions is not running: %s", err)
		return false
	}

	return true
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
	_, err := user.Lookup(pmmUser)
	if err == nil {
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

		case componentRootfs:
			err := installExtensionsRoot(file)
			if err != nil {
				return fmt.Errorf("installing component '%s': %w", c.Name, err)
			}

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

	_, err = extractTarGz(tarball, tmp)
	if err != nil {
		return nil, err
	}

	script, err := filepath.Glob(filepath.Join(tmp, "*", "install_tarball"))
	if err != nil || len(script) != 1 {
		return nil, fmt.Errorf("the client tarball must contain exactly one install_tarball script, found %d", len(script))
	}

	err = i.runEnv([]string{"PMM_USER=" + pmmUser, "PMM_GROUP=root"}, script[0])
	if err != nil {
		return nil, err
	}

	var files []string
	for _, name := range []string{"pmm-admin", "pmm-agent"} {
		link := filepath.Join("/usr/sbin", name)
		err = os.RemoveAll(link)
		if err != nil {
			return nil, fmt.Errorf("replacing %s: %w", link, err)
		}

		err = os.Symlink("/usr/local/percona/pmm/bin/"+name, link)
		if err != nil {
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

	err := os.MkdirAll(stateDir, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", stateDir, err)
	}

	previous, err := os.ReadFile(list) //nolint:gosec
	if err == nil {
		written = append(written, strings.Fields(string(previous))...)
	}

	slices.Sort(written)
	written = slices.Compact(written)

	err = os.WriteFile(list, []byte(strings.Join(written, "\n")+"\n"), modeFile) //nolint:gosec
	if err != nil {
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
		err = os.MkdirAll(d.path, d.mode)
		if err != nil {
			return fmt.Errorf("creating %s: %w", d.path, err)
		}

		err = os.Chmod(d.path, d.mode)
		if err != nil {
			return fmt.Errorf("setting the mode of %s: %w", d.path, err)
		}

		err = os.Lchown(d.path, uid, 0)
		if err != nil {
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

			return os.Lchown(path, uid, 0) //nolint:gosec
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

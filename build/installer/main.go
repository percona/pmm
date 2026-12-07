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
// Package main implements the PMM Server installer for Linux hosts without container support.
// It is packed together with its component tarballs by build/scripts/build-installer.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
)

const usage = `Usage: %s [command] [flags]

Commands:
  install     Install and start PMM Server, or upgrade an existing installation (default)
  check       Only verify that this machine meets the system requirements
  uninstall   Remove PMM Server, keeping its data unless --purge is given

Flags:
`

func main() {
	l := logrus.NewEntry(logrus.New())
	l.Logger.SetOutput(os.Stderr)
	l.Logger.SetFormatter(plainFormatter{})

	err := execute(l, os.Args[1:])
	if err != nil {
		l.Error(err)
		os.Exit(1)
	}
}

// plainFormatter prints messages the way an installer is expected to: no timestamps or key=value noise.
type plainFormatter struct{}

func (plainFormatter) Format(e *logrus.Entry) ([]byte, error) {
	prefix := ""

	switch e.Level { //nolint:exhaustive
	case logrus.WarnLevel:
		prefix = "WARNING: "
	case logrus.ErrorLevel, logrus.FatalLevel, logrus.PanicLevel:
		prefix = "ERROR: "
	case logrus.DebugLevel, logrus.TraceLevel:
		prefix = "debug: "
	}

	return []byte(prefix + e.Message + "\n"), nil
}

func execute(l *logrus.Entry, args []string) error {
	command := "install"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		command, args = args[0], args[1:]
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locating the installer: %w", err)
	}

	var (
		opts    options
		verbose bool
	)

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(fs.Output(), usage, filepath.Base(exe))
		fs.PrintDefaults()
	}
	fs.StringVar(&opts.payloadDir, "payload-dir", filepath.Dir(exe), "directory holding the manifest and the components")
	fs.IntVar(&opts.httpsPort, "https-port", defaultHTTPSPort, "port PMM Server listens on for HTTPS, 443 or 8443 are the usual choices")
	fs.BoolVar(&opts.force, "force", false, "continue even if the system requirements are not met")
	fs.BoolVar(&opts.skipDeps, "skip-deps", false, "do not install host packages, they must be present already")
	fs.BoolVar(&opts.skipFW, "skip-firewall", false, "do not open the HTTPS port in an active firewall")
	fs.BoolVar(&opts.noStart, "no-start", false, "install, but do not start the service")
	fs.BoolVar(&opts.purge, "purge", false, "uninstall: also delete all data under /srv and the pmm user")
	fs.BoolVar(&opts.yes, "yes", false, "confirm --purge")
	fs.BoolVar(&verbose, "verbose", false, "print the commands that are run")

	err = fs.Parse(args)
	if err != nil {
		return err //nolint:wrapcheck
	}

	if verbose {
		l.Logger.SetLevel(logrus.DebugLevel)
	}

	if opts.httpsPort < 1 || opts.httpsPort > 65535 {
		return fmt.Errorf("--https-port must be between 1 and 65535, got %d", opts.httpsPort)
	}

	i := &installer{opts: opts, l: l}

	switch command {
	case "install":
		return i.install()
	case "check":
		return i.check()
	case "uninstall":
		if os.Geteuid() != 0 {
			return errors.New("administrator access is required, run the installer with sudo")
		}
		return i.uninstall()
	default:
		fs.Usage()
		return fmt.Errorf("unknown command '%s'", command)
	}
}

func (i *installer) check() error {
	m, err := loadManifest(i.opts.payloadDir)
	if err != nil {
		return err
	}
	i.m = m

	i.facts = gatherFacts(dataDir, []int{i.opts.httpsPort}, !fileExists(unitPath))

	return i.preflight()
}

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
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// Host packages the bundled components link against or the entrypoint calls. Everything else
// ships in the bundle, because the Debian and RHEL names and sonames of those libraries differ.
var rhelPackages = []string{
	"ansible-core", "ca-certificates", "curl", "glibc-langpack-en", "krb5-libs", "libselinux", "libxml2", "libxslt", "lz4-libs",
	"libzstd", "openldap", "openssl", "openssl-libs", "pam", "pcre2", "procps-ng", "python3", "readline",
	"shadow-utils", "systemd-libs", "tar", "util-linux", "zlib",
}

// Each entry lists the names a package has across Debian and Ubuntu releases, the first one the
// release has is installed. The time_t transition renamed several of them (libssl3 to libssl3t64).
var debianPackages = [][]string{
	{"ansible-core"},
	{"ca-certificates"},
	{"curl"},
	{"libgssapi-krb5-2"},
	{"liblz4-1"},
	{"libpam0g"},
	{"libpcre2-8-0"},
	{"libsystemd0"},
	{"libuuid1"},
	{"libxslt1.1"},
	{"libzstd1"},
	{"locales"},
	{"openssl"},
	{"passwd"},
	{"procps"},
	{"python3"},
	{"tar"},
	{"uuid-runtime"},
	{"zlib1g"},
	{"libldap2", "libldap-2.5-0"},
	{"libreadline8", "libreadline8t64"},
	{"libselinux1", "libselinux1t64"},
	{"libssl3", "libssl3t64"},
	{"libxml2", "libxml2-2"},
}

func (i *installer) installHostPackages() error {
	switch i.facts.os.family() {
	case familyRHEL:
		packages := withoutCurlIfPresent(missingNames(rhelPackages, rpmInstalled))
		if len(packages) == 0 {
			i.l.Info("All host packages are already installed")
			return nil
		}

		tool := "dnf"
		_, err := exec.LookPath(tool)
		if err != nil {
			tool = "yum"
		}

		return i.run(tool, append([]string{"-y", "install"}, packages...)...)

	case familyDebian:
		// A host with a half-configured package makes every apt-get run fail, so apt is left alone when it has nothing to do.
		missing := missingChoices(debianPackages, debInstalled)
		if len(missing) == 0 {
			i.l.Info("All host packages are already installed")
			return i.ensureEnglishLocale()
		}

		err := i.run("apt-get", "update")
		if err != nil {
			return err
		}

		packages, err := resolveDebianPackages(missing, aptHasCandidate)
		if err != nil {
			return err
		}
		packages = withoutCurlIfPresent(packages)

		args := append([]string{"-y", "--no-install-recommends", "install"}, packages...)
		err = i.runEnv([]string{"DEBIAN_FRONTEND=noninteractive"}, "apt-get", args...)
		if err != nil {
			return err
		}

		return i.ensureEnglishLocale()
	}

	return fmt.Errorf("no package manager known for %s", i.facts.os.PrettyName)
}

// missingNames returns the packages that are not installed.
func missingNames(names []string, installed func(string) bool) []string {
	var missing []string

	for _, n := range names {
		if !installed(n) {
			missing = append(missing, n)
		}
	}

	return missing
}

// missingChoices returns the entries none of whose names is installed.
func missingChoices(choices [][]string, installed func(string) bool) [][]string {
	var missing [][]string

	for _, names := range choices {
		if !slices.ContainsFunc(names, installed) {
			missing = append(missing, names)
		}
	}

	return missing
}

func rpmInstalled(name string) bool {
	return exec.CommandContext(context.Background(), "rpm", "-q", "--quiet", name).Run() == nil //nolint:gosec
}

func debInstalled(name string) bool {
	out, err := exec.CommandContext(context.Background(), "dpkg-query", "-W", "-f=${Status}", name).Output() //nolint:gosec
	if err != nil {
		return false
	}

	return strings.HasSuffix(string(out), " installed") && strings.HasPrefix(string(out), "install ")
}

// withoutCurlIfPresent leaves curl out when the host has one. On RHEL the stock curl-minimal conflicts with the curl package.
func withoutCurlIfPresent(packages []string) []string {
	_, err := exec.LookPath("curl")
	if err != nil {
		return packages
	}

	return slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return p == "curl" })
}

func aptHasCandidate(name string) bool {
	out, err := exec.CommandContext(context.Background(), "apt-cache", "policy", name).Output() //nolint:gosec
	if err != nil {
		return false
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		if candidate, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:"); ok {
			return strings.TrimSpace(candidate) != "(none)"
		}
	}

	return false
}

// resolveDebianPackages picks, for each entry, the first name the release provides.
func resolveDebianPackages(choices [][]string, available func(string) bool) ([]string, error) {
	var packages []string

	for _, names := range choices {
		i := slices.IndexFunc(names, available)
		if i < 0 {
			return nil, fmt.Errorf("none of the packages %s is available, update the package index or add a repository", strings.Join(names, ", "))
		}

		packages = append(packages, names[i])
	}

	return packages, nil
}

// ensureEnglishLocale generates en_US.UTF-8, which the PostgreSQL cluster is created with, as in the Docker image.
func (i *installer) ensureEnglishLocale() error {
	out, err := exec.CommandContext(context.Background(), "locale", "-a").Output()
	if err == nil && strings.Contains(strings.ToLower(string(out)), "en_us.utf8") {
		return nil
	}

	i.l.Info("Generating the en_US.UTF-8 locale")

	return i.run("sh", "-c", "sed -i 's/^# *\\(en_US.UTF-8\\)/\\1/' /etc/locale.gen && locale-gen en_US.UTF-8")
}

// missingLibraries lists the shared libraries the dynamic linker cannot resolve for a binary.
func (i *installer) missingLibraries(binary string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "ldd", binary) //nolint:gosec
	cmd.Env = append(cmd.Environ(), "LD_LIBRARY_PATH="+ldLibraryPath)

	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "not a dynamic executable") {
		return nil, fmt.Errorf("running ldd on '%s': %w: %s", binary, err, strings.TrimSpace(string(out)))
	}

	return parseLddMissing(string(out)), nil
}

func parseLddMissing(out string) []string {
	var missing []string

	for line := range strings.SplitSeq(out, "\n") {
		if name, _, ok := strings.Cut(line, "=> not found"); ok {
			missing = append(missing, strings.TrimSpace(name))
		}
	}

	return missing
}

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
	"io"
	"strconv"
	"strings"
)

// Oldest releases that ship glibc 2.34.
const (
	minUbuntu = 22
	minDebian = 12
	minAmazon = 2023
	minFedora = 35
	minEL     = 9
	kib       = 1024
	bufferKiB = 64
)

const (
	familyRHEL   = "rhel"
	familyDebian = "debian"
)

// osInfo is the subset of /etc/os-release the installer needs.
type osInfo struct {
	ID         string
	IDLike     []string
	VersionID  string
	PrettyName string
}

func parseOSRelease(r io.Reader) osInfo {
	var info osInfo

	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"'`)

		switch key {
		case "ID":
			info.ID = strings.ToLower(value)
		case "ID_LIKE":
			info.IDLike = strings.Fields(strings.ToLower(value))
		case "VERSION_ID":
			info.VersionID = value
		case "PRETTY_NAME":
			info.PrettyName = value
		}
	}

	return info
}

// family maps a distribution to the package manager family the installer supports.
func (o osInfo) family() string {
	for _, id := range append([]string{o.ID}, o.IDLike...) {
		switch id {
		case "rhel", "centos", "fedora", "rocky", "almalinux", "ol", "amzn":
			return familyRHEL
		case "debian", "ubuntu":
			return familyDebian
		}
	}

	return ""
}

// major returns the leading number of VERSION_ID, or 0 when it has none.
func (o osInfo) major() int {
	major, _, _ := strings.Cut(o.VersionID, ".")
	n, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}

	return n
}

// minimumSupported reports whether the distribution release ships a glibc new enough for the bundled components (2.34).
func (o osInfo) minimumSupported() bool {
	switch o.ID {
	case "ubuntu":
		return o.major() >= minUbuntu
	case "debian":
		return o.major() >= minDebian
	case "amzn":
		return o.major() >= minAmazon
	case "fedora":
		return o.major() >= minFedora
	default:
		if o.family() == familyRHEL {
			return o.major() >= minEL
		}

		return o.family() == familyDebian
	}
}

// parseMemTotalKiB extracts MemTotal from /proc/meminfo content.
func parseMemTotalKiB(r io.Reader) uint64 {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		rest, ok := strings.CutPrefix(scanner.Text(), "MemTotal:")
		if !ok {
			continue
		}

		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return 0
		}

		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}

		return n
	}

	return 0
}

// cpuHasFlag reports whether the first CPU listed in /proc/cpuinfo advertises the flag.
func cpuHasFlag(r io.Reader, flag string) bool {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, bufferKiB*kib), kib*kib)

	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), ":")
		if !ok || strings.TrimSpace(key) != "flags" {
			continue
		}

		for f := range strings.FieldsSeq(value) {
			if f == flag {
				return true
			}
		}

		return false
	}

	return false
}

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
	"net"
	"os"
	"runtime"
	"strconv"
	"syscall"
)

const (
	minCPUCores = 4
	// A machine sold as 8 GB reports somewhat less than 8 GiB.
	minMemoryKiB = 7 * kib * kib
	minDiskBytes = 100 << 30
	gib          = 1 << 30
)

type checkStatus int

const (
	statusOK checkStatus = iota
	statusWarn
	statusFail
)

type checkResult struct {
	name   string
	status checkStatus
	detail string
}

// hostFacts is everything preflight reads from the machine, so the checks can run against fixtures.
type hostFacts struct {
	goos          string
	goarch        string
	euid          int
	cpuCores      int
	memTotalKiB   uint64
	sse42         bool
	freeDiskBytes uint64
	os            osInfo
	systemd       bool
	// busyPorts lists the requested ports that something already listens on.
	busyPorts []int
}

func gatherFacts(dataDir string, ports []int, checkPorts bool) hostFacts {
	facts := hostFacts{
		goos:     runtime.GOOS,
		goarch:   runtime.GOARCH,
		euid:     os.Geteuid(),
		cpuCores: runtime.NumCPU(),
	}

	f, err := os.Open("/etc/os-release")
	if err == nil {
		facts.os = parseOSRelease(f)
		_ = f.Close()
	}

	f, err = os.Open("/proc/meminfo")
	if err == nil {
		facts.memTotalKiB = parseMemTotalKiB(f)
		_ = f.Close()
	}

	f, err = os.Open("/proc/cpuinfo")
	if err == nil {
		facts.sse42 = cpuHasFlag(f, "sse4_2")
		_ = f.Close()
	}

	_, err = os.Stat("/run/systemd/system")
	facts.systemd = err == nil

	facts.freeDiskBytes = freeBytes(dataDir)

	if checkPorts {
		for _, port := range ports {
			if portBusy(port) {
				facts.busyPorts = append(facts.busyPorts, port)
			}
		}
	}

	return facts
}

// freeBytes returns the space available to unprivileged writers on the filesystem holding path,
// or on its closest existing parent when path does not exist yet.
func freeBytes(path string) uint64 {
	for path != "/" && path != "." {
		_, err := os.Stat(path)
		if err == nil {
			break
		}
		path = parentDir(path)
	}

	var st syscall.Statfs_t
	err := syscall.Statfs(path, &st)
	if err != nil {
		return 0
	}

	return uint64(st.Bavail) * uint64(st.Bsize) //nolint:unconvert
}

func parentDir(path string) string {
	for i := len(path) - 1; i > 0; i-- {
		if path[i] == '/' {
			return path[:i]
		}
	}

	return "/"
}

func portBusy(port int) bool {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return true
	}
	_ = ln.Close()

	return false
}

// runChecks evaluates the system requirements from the PMM documentation.
func runChecks(facts hostFacts, bundleArch string) []checkResult {
	var results []checkResult
	add := func(name string, status checkStatus, format string, args ...any) {
		results = append(results, checkResult{name: name, status: status, detail: fmt.Sprintf(format, args...)})
	}

	if facts.goos == "linux" {
		add("Operating system", statusOK, "Linux")
	} else {
		add("Operating system", statusFail, "%s is not supported, the installer targets Linux only", facts.goos)
	}

	if facts.euid == 0 {
		add("Privileges", statusOK, "running as root")
	} else {
		add("Privileges", statusFail, "administrator access is required, run the installer with sudo")
	}

	switch {
	case facts.goarch != "amd64" && facts.goarch != "arm64":
		add("Architecture", statusFail, "%s is not supported", facts.goarch)
	case facts.goarch != bundleArch:
		add("Architecture", statusFail, "this installer was built for %s but the machine is %s", bundleArch, facts.goarch)
	default:
		add("Architecture", statusOK, "%s", facts.goarch)
	}

	switch {
	case facts.goarch != "amd64":
		add("CPU instruction set", statusOK, "SSE4.2 is only required on x86_64")
	case facts.sse42:
		add("CPU instruction set", statusOK, "SSE4.2 supported")
	default:
		add("CPU instruction set", statusFail, "SSE4.2 is required by Query Analytics and this CPU does not advertise it")
	}

	if facts.cpuCores >= minCPUCores {
		add("CPU cores", statusOK, "%d", facts.cpuCores)
	} else {
		add("CPU cores", statusWarn, "%d found, %d recommended", facts.cpuCores, minCPUCores)
	}

	if facts.memTotalKiB >= minMemoryKiB {
		add("Memory", statusOK, "%.1f GiB", float64(facts.memTotalKiB)/(kib*kib))
	} else {
		add("Memory", statusWarn, "%.1f GiB found, 8 GiB recommended", float64(facts.memTotalKiB)/(kib*kib))
	}

	if facts.freeDiskBytes >= minDiskBytes {
		add("Storage", statusOK, "%d GiB available", facts.freeDiskBytes/gib)
	} else {
		add("Storage", statusWarn, "%d GiB available for PMM data, 100 GiB recommended", facts.freeDiskBytes/gib)
	}

	switch {
	case facts.os.family() == "":
		add("Distribution", statusFail, "%s is not supported, use a RHEL 9 compatible or Debian/Ubuntu system", facts.os.PrettyName)
	case !facts.os.minimumSupported():
		add("Distribution", statusFail, "%s is too old, the bundled components need glibc 2.34 or newer", facts.os.PrettyName)
	default:
		add("Distribution", statusOK, "%s", facts.os.PrettyName)
	}

	if facts.systemd {
		add("Service manager", statusOK, "systemd")
	} else {
		add("Service manager", statusFail, "systemd is required to run PMM Server as a service")
	}

	for _, port := range facts.busyPorts {
		add(fmt.Sprintf("Port %d", port), statusFail, "already in use, free it or pick another one with --https-port")
	}

	return results
}

func hasFailures(results []checkResult) bool {
	for _, r := range results {
		if r.status == statusFail {
			return true
		}
	}

	return false
}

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
	"testing"

	"github.com/stretchr/testify/assert"
)

func goodFacts() hostFacts {
	return hostFacts{
		goos:          "linux",
		goarch:        "amd64",
		euid:          0,
		cpuCores:      8,
		memTotalKiB:   16 * 1024 * 1024,
		sse42:         true,
		freeDiskBytes: 500 << 30,
		os:            osInfo{ID: "ubuntu", IDLike: []string{"debian"}, VersionID: "22.04", PrettyName: "Ubuntu 22.04"},
		systemd:       true,
	}
}

func statuses(results []checkResult) map[string]checkStatus {
	m := make(map[string]checkStatus, len(results))
	for _, r := range results {
		m[r.name] = r.status
	}

	return m
}

func TestRunChecks(t *testing.T) {
	t.Parallel()

	t.Run("meets the requirements", func(t *testing.T) {
		t.Parallel()

		results := runChecks(goodFacts(), "amd64")
		assert.False(t, hasFailures(results))

		for _, r := range results {
			assert.Equal(t, statusOK, r.status, r.name)
		}
	})

	t.Run("fails on hard requirements", func(t *testing.T) {
		t.Parallel()

		facts := goodFacts()
		facts.euid = 1000
		facts.sse42 = false
		facts.systemd = false
		facts.os = osInfo{ID: "alpine", PrettyName: "Alpine"}
		facts.busyPorts = []int{443}

		got := statuses(runChecks(facts, "amd64"))
		assert.Equal(t, statusFail, got["Privileges"])
		assert.Equal(t, statusFail, got["CPU instruction set"])
		assert.Equal(t, statusFail, got["Service manager"])
		assert.Equal(t, statusFail, got["Distribution"])
		assert.Equal(t, statusFail, got["Port 443"])
	})

	t.Run("warns on undersized hardware", func(t *testing.T) {
		t.Parallel()

		facts := goodFacts()
		facts.cpuCores = 2
		facts.memTotalKiB = 4 * 1024 * 1024
		facts.freeDiskBytes = 20 << 30

		results := runChecks(facts, "amd64")
		assert.False(t, hasFailures(results))

		got := statuses(results)
		assert.Equal(t, statusWarn, got["CPU cores"])
		assert.Equal(t, statusWarn, got["Memory"])
		assert.Equal(t, statusWarn, got["Storage"])
	})

	t.Run("bundle built for another architecture", func(t *testing.T) {
		t.Parallel()

		got := statuses(runChecks(goodFacts(), "arm64"))
		assert.Equal(t, statusFail, got["Architecture"])
	})

	t.Run("sse4.2 is only required on x86", func(t *testing.T) {
		t.Parallel()

		facts := goodFacts()
		facts.goarch = "arm64"
		facts.sse42 = false

		got := statuses(runChecks(facts, "arm64"))
		assert.Equal(t, statusOK, got["CPU instruction set"])
	})
}

func TestParentDir(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/srv", parentDir("/srv/data"))
	assert.Equal(t, "/", parentDir("/srv"))
}

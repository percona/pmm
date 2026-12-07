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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseOSRelease(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		content   string
		family    string
		supported bool
	}{
		{"rocky 9", "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\nVERSION_ID=\"9.4\"\nPRETTY_NAME=\"Rocky Linux 9.4\"\n", familyRHEL, true},
		{"rhel 8", "ID=\"rhel\"\nVERSION_ID=\"8.10\"\n", familyRHEL, false},
		{"ubuntu 22.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"22.04\"\n", familyDebian, true},
		{"ubuntu 20.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"20.04\"\n", familyDebian, false},
		{"debian 12", "ID=debian\nVERSION_ID=\"12\"\n", familyDebian, true},
		{"debian 11", "ID=debian\nVERSION_ID=\"11\"\n", familyDebian, false},
		{"derivative of debian", "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"21\"\n", familyDebian, true},
		{"unsupported", "ID=alpine\nVERSION_ID=3.20.0\n", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			info := parseOSRelease(strings.NewReader(tt.content))
			assert.Equal(t, tt.family, info.family())
			assert.Equal(t, tt.supported, info.family() != "" && info.minimumSupported())
		})
	}
}

func TestParseMemTotalKiB(t *testing.T) {
	t.Parallel()

	assert.Equal(t, uint64(16384256), parseMemTotalKiB(strings.NewReader("MemTotal:       16384256 kB\nMemFree: 1 kB\n")))
	assert.Equal(t, uint64(0), parseMemTotalKiB(strings.NewReader("MemFree: 1 kB\n")))
	assert.Equal(t, uint64(0), parseMemTotalKiB(strings.NewReader("MemTotal: lots kB\n")))
}

func TestCPUHasFlag(t *testing.T) {
	t.Parallel()

	cpuinfo := "processor : 0\nflags\t\t: fpu sse4_1 sse4_2 avx\n\nprocessor : 1\nflags : fpu\n"
	assert.True(t, cpuHasFlag(strings.NewReader(cpuinfo), "sse4_2"))
	assert.False(t, cpuHasFlag(strings.NewReader(cpuinfo), "sse4"))
	assert.False(t, cpuHasFlag(strings.NewReader("processor : 0\n"), "sse4_2"))
}

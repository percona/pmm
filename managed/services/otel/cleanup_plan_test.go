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

package otel

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

const gb = uint64(1 << 30)

func TestPlanCleanup(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return today.AddDate(0, 0, -d) }
	logs := func(id string, d int, bytes uint64) Partition {
		return Partition{Table: "logs", Signal: SignalLogs, ID: id, Day: day(d), Bytes: bytes}
	}
	traces := func(id string, d int, bytes uint64) Partition {
		return Partition{Table: "traces", Signal: SignalTraces, ID: id, Day: day(d), Bytes: bytes}
	}
	base := CleanupInput{LogsRetentionDays: 7, TracesRetentionDays: 7, MaxDiskGB: 10, Today: today}
	with := func(f func(*CleanupInput)) CleanupInput { in := base; f(&in); return in }

	for name, tc := range map[string]struct {
		in   CleanupInput
		drop []string
		over bool
	}{
		"within retention and under the cap drops nothing": {
			in: with(func(in *CleanupInput) { in.Partitions = []Partition{logs("d6", 6, 4*gb), logs("today", 0, 4*gb)} }),
		},
		"retention lowered drops old partitions": {
			in: with(func(in *CleanupInput) {
				in.LogsRetentionDays = 3
				in.Partitions = []Partition{logs("a", 5, 1), logs("b", 1, 1)}
			}),
			drop: []string{"a"},
		},
		"traces use their own retention": {
			in: with(func(in *CleanupInput) {
				in.TracesRetentionDays = 3
				in.Partitions = []Partition{logs("l", 5, 1), traces("t", 5, 1)}
			}),
			drop: []string{"t"},
		},
		"tomorrow's partition stays, a later one is dropped": {
			in: with(func(in *CleanupInput) {
				in.Partitions = []Partition{logs("tomorrow", -1, 1), logs("later", -2, 1)}
			}),
			drop: []string{"later"},
		},
		"the cap counts what retention left": {
			in: with(func(in *CleanupInput) {
				in.LogsRetentionDays = 3
				in.Partitions = []Partition{logs("d5", 5, 8*gb), logs("d2", 2, 4*gb), logs("today", 0, 4*gb)}
			}),
			drop: []string{"d5"},
		},
		"the cap drops the oldest first and stops under it": {
			in: with(func(in *CleanupInput) {
				in.Partitions = []Partition{logs("d4", 4, 6*gb), logs("d2", 2, 6*gb), logs("today", 0, 1*gb)}
			}),
			drop: []string{"d4"},
		},
		"the cap drops yesterday when it must": {
			in:   with(func(in *CleanupInput) { in.Partitions = []Partition{logs("d1", 1, 6*gb), logs("today", 0, 6*gb)} }),
			drop: []string{"d1"},
		},
		"on the same day the larger partition goes first, across tables": {
			in: with(func(in *CleanupInput) {
				in.Partitions = []Partition{logs("l3", 3, 2*gb), traces("t3", 3, 9*gb), logs("today", 0, 1*gb)}
			}),
			drop: []string{"t3"},
		},
		"the cap keeps today's and tomorrow's partitions and alerts": {
			in: with(func(in *CleanupInput) {
				in.Partitions = []Partition{logs("d1", 1, 3*gb), logs("today", 0, 8*gb), logs("tomorrow", -1, 3*gb)}
			}),
			drop: []string{"d1"},
			over: true,
		},
		"today alone over the cap alerts and drops nothing": {
			in:   with(func(in *CleanupInput) { in.Partitions = []Partition{logs("today", 0, 12*gb)} }),
			over: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := PlanCleanup(tc.in)
			var ids []string //nolint:prealloc
			for _, d := range p.Drop {
				ids = append(ids, d.ID)
			}
			assert.Equal(t, tc.drop, ids)
			assert.Equal(t, tc.over, p.OverCap)
		})
	}
}

func TestPlanPause(t *testing.T) {
	t.Parallel()

	used := func(percent uint64) Disk { return Disk{Name: "default", Free: (100 - percent) * gb, Total: 100 * gb} }
	for name, tc := range map[string]struct {
		disks    []Disk
		paused   bool
		disabled bool
		expected bool
	}{
		"79% stays running":                     {disks: []Disk{used(79)}},
		"80% pauses":                            {disks: []Disk{used(80)}, expected: true},
		"77% stays paused":                      {disks: []Disk{used(77)}, paused: true, expected: true},
		"75% stays paused":                      {disks: []Disk{used(75)}, paused: true, expected: true},
		"74% resumes":                           {disks: []Disk{used(74)}, paused: true},
		"77% doesn't pause":                     {disks: []Disk{used(77)}},
		"the switch off never pauses":           {disks: []Disk{used(99)}, disabled: true},
		"the switch off clears a pause":         {disks: []Disk{used(99)}, paused: true, disabled: true},
		"one full replica of three pauses":      {disks: []Disk{used(10), used(85), used(10)}, expected: true},
		"one replica above 75% keeps the pause": {disks: []Disk{used(10), used(76), used(10)}, paused: true, expected: true},
		"object storage has no size":            {disks: []Disk{{Name: "s3", Free: 0, Total: 0}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.expected, PlanPause(tc.disks, tc.paused, !tc.disabled))
		})
	}
}

func TestPlanMakeRoom(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	logs := func(id string, daysAgo int, bytes uint64) Partition {
		return Partition{Table: "logs", Signal: SignalLogs, ID: id, Day: today.AddDate(0, 0, -daysAgo), Bytes: bytes, Disk: "default"}
	}
	disk := func(used, inactive uint64) Disk {
		return Disk{Name: "default", Free: (100 - used) * gb, Total: 100 * gb, Inactive: inactive * gb}
	}
	for name, tc := range map[string]struct {
		partitions []Partition
		disk       Disk
		drop       []string
	}{
		"a share of 49% drops nothing": {
			partitions: []Partition{logs("d2", 2, 30*gb), logs("today", 0, 19*gb)},
			disk:       disk(100, 0),
		},
		"a share of 60% drops the oldest first and stops below 75%": {
			partitions: []Partition{logs("d1", 1, 20*gb), logs("d3", 3, 5*gb), logs("d2", 2, 6*gb), logs("today", 0, 17*gb)},
			disk:       disk(80, 0),
			drop:       []string{"d3", "d2"},
		},
		"exactly 75% isn't enough": {
			partitions: []Partition{logs("d3", 3, 5*gb), logs("d2", 2, 5*gb), logs("today", 0, 40*gb)},
			disk:       disk(80, 0),
			drop:       []string{"d3", "d2"},
		},
		"bytes of dropped parts count as freed": {
			partitions: []Partition{logs("d3", 3, 5*gb), logs("d2", 2, 5*gb), logs("today", 0, 40*gb)},
			disk:       disk(80, 6),
		},
		"only today and tomorrow left drops nothing": {
			partitions: []Partition{logs("today", 0, 60*gb), logs("tomorrow", -1, 10*gb)},
			disk:       disk(90, 0),
		},
		"partitions on another disk don't count": {
			partitions: []Partition{{Table: "logs", ID: "d3", Day: today.AddDate(0, 0, -3), Bytes: 80 * gb, Disk: "cold"}},
			disk:       disk(90, 0),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var ids []string //nolint:prealloc
			for _, p := range PlanMakeRoom(tc.partitions, tc.disk, today) {
				ids = append(ids, p.ID)
			}
			assert.Equal(t, tc.drop, ids)
		})
	}
}

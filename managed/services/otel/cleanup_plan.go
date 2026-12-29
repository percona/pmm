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
	"cmp"
	"slices"
	"time"
)

const (
	pauseAtPercent  = 80
	resumeAtPercent = 75

	// PMM makes room only on a disk where its own data takes at least this part of the used space.
	minOwnSharePercent = 50
)

// Partition is one day of data in a table, as far as it is on one disk of a host.
type Partition struct {
	Table  string
	Signal Signal
	ID     string
	Day    time.Time
	// Bytes is the size of the active parts.
	Bytes uint64
	Disk  string
}

// Disk is a disk of a ClickHouse host that holds the data.
type Disk struct {
	Name  string
	Free  uint64
	Total uint64
	// Inactive is the size of the parts that ClickHouse no longer uses and removes soon, such as those of dropped partitions.
	Inactive uint64
}

func (d Disk) used() uint64 {
	return d.Total - min(d.Free, d.Total)
}

func percent(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return 100 * float64(part) / float64(whole)
}

// CleanupInput is what PlanCleanup decides on.
type CleanupInput struct {
	Partitions                                        []Partition
	LogsRetentionDays, TracesRetentionDays, MaxDiskGB uint32
	Today                                             time.Time
}

// CleanupPlan says which partitions to drop, in this order.
type CleanupPlan struct {
	Drop []PlannedDrop
	// OverCap is true when the data that must stay is larger than the size cap.
	OverCap bool
}

// PlannedDrop is a partition to drop.
type PlannedDrop struct {
	Partition

	Reason string
}

// PlanCleanup returns the partitions past their retention, and then the oldest ones above the size cap.
// The cap never takes the partitions of today and tomorrow.
func PlanCleanup(in CleanupInput) CleanupPlan {
	var plan CleanupPlan
	var left []Partition
	var size uint64
	for _, p := range in.Partitions {
		retention := in.LogsRetentionDays
		if p.Signal == SignalTraces {
			retention = in.TracesRetentionDays
		}
		if p.Day.Before(in.Today.AddDate(0, 0, -int(retention))) || p.Day.After(in.Today.AddDate(0, 0, 1)) {
			plan.Drop = append(plan.Drop, PlannedDrop{Partition: p, Reason: dropRetention})
			continue
		}
		left = append(left, p)
		size += p.Bytes
	}

	maxSize := uint64(in.MaxDiskGB) << 30 //nolint:mnd
	for _, p := range droppable(left, in.Today) {
		if size <= maxSize {
			break
		}
		plan.Drop = append(plan.Drop, PlannedDrop{Partition: p, Reason: dropCap})
		size -= p.Bytes
	}
	plan.OverCap = size > maxSize
	return plan
}

// droppable returns the partitions before today, the oldest first and the larger first on the same day.
func droppable(partitions []Partition, today time.Time) []Partition {
	var res []Partition
	for _, p := range partitions {
		if p.Day.Before(today) {
			res = append(res, p)
		}
	}
	slices.SortStableFunc(res, func(a, b Partition) int {
		return cmp.Or(a.Day.Compare(b.Day), cmp.Compare(b.Bytes, a.Bytes))
	})
	return res
}

// PlanPause returns whether ingest has to pause because a disk is almost full. The two limits keep it from flapping.
func PlanPause(disks []Disk, paused, enabled bool) bool {
	limit := float64(pauseAtPercent)
	if paused {
		limit = resumeAtPercent
	}
	return enabled && slices.ContainsFunc(disks, func(d Disk) bool { return percent(d.used(), d.Total) >= limit })
}

// PlanMakeRoom returns the oldest partitions that have to go until ingest can resume on the disk, or nothing when
// other data fills it. It never takes the partitions of today and tomorrow.
func PlanMakeRoom(partitions []Partition, disk Disk, today time.Time) []Partition {
	var own []Partition
	var ownBytes uint64
	for _, p := range partitions {
		if p.Disk == disk.Name {
			own = append(own, p)
			ownBytes += p.Bytes
		}
	}

	used := disk.used()
	used -= min(used, disk.Inactive)
	if percent(ownBytes, used) < minOwnSharePercent {
		return nil
	}
	var res []Partition
	for _, p := range droppable(own, today) {
		if percent(used, disk.Total) < resumeAtPercent {
			break
		}
		res = append(res, p)
		used -= min(used, p.Bytes)
	}
	return res
}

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
	"maps"
	"slices"
	"strings"
)

// Signal is the kind of data in a table, which decides its retention.
type Signal int

// Signals that PMM Server stores.
const (
	SignalLogs Signal = iota + 1
	SignalTraces
)

const logsTable = "logs"

// dataTables are the only tables that the purge and the cleaner touch.
var dataTables = map[string]Signal{logsTable: SignalLogs}

// dataTableNames returns the names as a list of SQL strings.
func dataTableNames() string {
	return "'" + strings.Join(slices.Sorted(maps.Keys(dataTables)), "', '") + "'"
}

// Reasons why the cleaner drops a partition, as the values of a metric label.
const (
	dropRetention = "retention"
	dropCap       = "cap"
	dropDisk      = "disk"
)

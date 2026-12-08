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

package checks

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const gib = int64(1024 * 1024 * 1024)

// Sections of getDiagnosticData that put the advisors over their thresholds: a lagging member,
// too many connections, too few CPU cores and a nearly full oplog.
func diagServerStatus() map[string]any {
	return map[string]any{
		"host":        "rs101:27017",
		"version":     "8.0.38-16",
		"connections": map[string]any{"current": int64(6000), "active": int64(90), "available": int64(10)},
	}
}

func diagReplSetGetStatus() map[string]any {
	return map[string]any{
		"set": "rs1",
		"members": []any{
			map[string]any{"name": "rs101:27017", "state": int64(2), "optimeDate": time.Unix(1000, 0), "self": true},
			map[string]any{"name": "rs102:27017", "state": int64(1), "optimeDate": time.Unix(1030, 0)},
		},
	}
}

func diagSystemMetrics() map[string]any {
	return map[string]any{"cpu": map[string]any{"num_cpus": int64(2)}}
}

func diagOplogStats() map[string]any {
	return map[string]any{"maxSize": gib, "size": gib - 1024}
}

// diagnosticData80Sharded is getDiagnosticData of a MongoDB 8.0 sharded-cluster member,
// which groups its sections into common, shard and router.
func diagnosticData80Sharded() []map[string]any {
	return []map[string]any{{"data": map[string]any{
		"start": int64(1),
		"common": map[string]any{
			"start":         int64(1),
			"serverStatus":  diagServerStatus(),
			"systemMetrics": diagSystemMetrics(),
			"end":           int64(2),
		},
		"shard": map[string]any{
			"start":                int64(1),
			"replSetGetStatus":     diagReplSetGetStatus(),
			"local.oplog.rs.stats": diagOplogStats(),
			"end":                  int64(2),
		},
		// the router section can repeat serverStatus; the checks must read the mongod's own sections
		"router": map[string]any{
			"start":         int64(1),
			"connPoolStats": map[string]any{},
			"serverStatus": map[string]any{
				"host":        "rs101:27017",
				"version":     "8.0.38-16",
				"connections": map[string]any{"current": int64(1), "active": int64(1), "available": int64(1000)},
			},
			"end": int64(2),
		},
		"end": int64(2),
	}}}
}

// diagnosticData83 is getDiagnosticData of a MongoDB 8.3 replica-set or shard member: flat,
// with the oplog stats in $collStats form under storageStats.
func diagnosticData83() []map[string]any {
	return []map[string]any{{"data": map[string]any{
		"start":            int64(1),
		"serverStatus":     diagServerStatus(),
		"replSetGetStatus": diagReplSetGetStatus(),
		"local.oplog.rs.stats": map[string]any{
			"ns":           "local.oplog.rs",
			"shard":        "rs1",
			"storageStats": diagOplogStats(),
		},
		"systemMetrics": diagSystemMetrics(),
		"end":           int64(2),
	}}}
}

func summaries(t *testing.T, name string, docs ...[]map[string]any) []string {
	t.Helper()

	results := findings(runBuiltinCheck(t, name, "2026-12-04", docs...))
	out := make([]string, 0, len(results))
	for _, f := range results {
		out = append(out, f.Summary)
	}

	return out
}

func TestMongoDBDiagnosticDataChecks(t *testing.T) {
	t.Parallel()

	// two hours of oplog window
	oplogWindow := []map[string]any{{"values": []any{[]any{int64(1), "2"}, []any{int64(2), "2"}}}}

	checks := map[string]string{
		"mongodb_active_vs_available_connections": "MongoDB has too many active connections",
		"mongodb_connections":                     "The current number of connections for this MongoDB node are - 6000 ",
		"mongodb_cpucores":                        "MongoDB node as configured does not have the recommended number of CPU cores - 2",
		"mongodb_replication_lag":                 "MongoDB Replica Set member more than 10 sec behind the primary",
		"mongodb_oplog_size_recommendation":       "The current average Oplog window is less than 24hrs. Please reconfigure your oplog according to the recommendation provided in the description.",
	}

	layouts := map[string]func() []map[string]any{
		"8.0 sharded": diagnosticData80Sharded,
		"8.3":         diagnosticData83,
	}

	for layout, data := range layouts {
		for name, summary := range checks {
			t.Run(layout+"/"+name, func(t *testing.T) {
				t.Parallel()

				docs := [][]map[string]any{data()}
				if name == "mongodb_oplog_size_recommendation" {
					docs = append(docs, oplogWindow)
				}

				assert.Equal(t, []string{summary}, summaries(t, name, docs...))
			})
		}

		t.Run(layout+"/mongodb_replicaset_topology", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, []string{"The current MongoDB Replica Set Topology is not recommended"},
				summaries(t, "mongodb_replicaset_topology", data()))
		})
	}
}

func TestMongoDBReplicationLagSeconds(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		lag  time.Duration
		want []string
	}{
		"1 second":   {lag: time.Second, want: []string{}},
		"11 seconds": {lag: 11 * time.Second, want: []string{"Member rs101:27017 is 11 sec behind the primary of Replica Set rs1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary := time.Unix(1000, 0)
			docs := []map[string]any{{"data": map[string]any{"replSetGetStatus": map[string]any{
				"set": "rs1",
				"members": []any{
					map[string]any{"name": "rs101:27017", "state": int64(2), "optimeDate": primary.Add(-tc.lag), "self": true},
					map[string]any{"name": "rs102:27017", "state": int64(1), "optimeDate": primary},
				},
			}}}}

			results := runBuiltinCheck(t, "mongodb_replication_lag", "2026-12-04", docs)
			got := make([]string, 0, len(results))
			for _, f := range results {
				got = append(got, f.Description)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMongoDBWriteTicketsRuntime(t *testing.T) {
	t.Parallel()

	const fixedPool = "MongoDB runtime uses a fixed number of write tickets"

	for name, tc := range map[string]struct {
		version string
		params  map[string]any
		want    []string
	}{
		"8.0 default": {
			version: "8.0.38-16",
			params: map[string]any{
				"storageEngineConcurrentWriteTransactions":    int64(0),
				"storageEngineConcurrencyAdjustmentAlgorithm": "throughputProbing",
			},
		},
		"8.0 ticket count set": {
			version: "8.0.38-16",
			params: map[string]any{
				"storageEngineConcurrentWriteTransactions":    int64(64),
				"storageEngineConcurrencyAdjustmentAlgorithm": "throughputProbing",
			},
			want: []string{fixedPool},
		},
		"8.3 default": {
			version: "8.3.17-5",
			params: map[string]any{
				"storageEngineConcurrentWriteTransactions":       int64(128),
				"executionControlConcurrentWriteTransactions":    int64(128),
				"executionControlConcurrencyAdjustmentAlgorithm": "throughputProbing",
			},
		},
		"8.3 fixed pool": {
			version: "8.3.17-5",
			params: map[string]any{
				"storageEngineConcurrentWriteTransactions":       int64(64),
				"executionControlConcurrentWriteTransactions":    int64(64),
				"executionControlConcurrencyAdjustmentAlgorithm": "fixedConcurrentTransactions",
			},
			want: []string{fixedPool},
		},
		"8.0 fixed algorithm": {
			version: "8.0.38-16",
			params: map[string]any{
				"storageEngineConcurrentWriteTransactions":    int64(0),
				"storageEngineConcurrencyAdjustmentAlgorithm": "fixedConcurrentTransactions",
			},
			want: []string{fixedPool},
		},
		"6.0 above 128": {
			version: "6.0.27-21",
			params:  map[string]any{"storageEngineConcurrentWriteTransactions": int64(256)},
			want:    []string{"MongoDB runtime is configured with more than 128 write tickets"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.ElementsMatch(t, tc.want, summaries(t, "mongodb_write_tickets_runtime",
				[]map[string]any{tc.params}, mongoBuildInfo(tc.version)))
		})
	}
}

func TestMongoDBOplogSizeWithoutData(t *testing.T) {
	t.Parallel()

	for name, docs := range map[string][][]map[string]any{
		"no oplog window":    {diagnosticData83(), {}},
		"no diagnostic data": {{}, promMatrix(nil, "2", "2")},
		"neither":            {{}, {}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Empty(t, summaries(t, "mongodb_oplog_size_recommendation", docs...))
		})
	}
}

func TestMongoDBCacheSizeOnMongos(t *testing.T) {
	t.Parallel()

	memTotal := []map[string]any{{"metric": map[string]any{"node_name": "mongos"}, "value": []any{int64(1), "16000000"}}}

	assert.Empty(t, summaries(t, "mongodb_cache_size", memTotal, []map[string]any{}))
}

// promMatrix builds the result of a METRICS_RANGE query with one series, sampled every 15 minutes.
func promMatrix(labels map[string]string, values ...string) []map[string]any {
	metric := make(map[string]any, len(labels))
	for k, v := range labels {
		metric[k] = v
	}

	points := make([]any, len(values))
	for i, v := range values {
		points[i] = []any{float64(1762948800 + i*900), v}
	}

	return []map[string]any{{
		"metric": metric,
		"values": points,
	}}
}

func TestMongoDBConnectionSuddenSpike(t *testing.T) {
	const name = "mongodb_connection_sudden_spike"
	labels := map[string]string{"service_id": "a5d6e2b8-5b3f-4c43-9d2c-5a2f8e1c7d10"}
	spike := finding{
		Severity: "warning",
		Summary:  "MongoDB sudden spike(> 50%) in connections in the last 24hrs",
	}

	for _, tc := range []struct {
		name         string
		docs         []map[string]any
		want         []finding
		descContains []string
	}{
		{
			name: "steady integer counts",
			docs: promMatrix(labels, "42", "44", "43"),
			want: []finding{},
		},
		{
			name: "fractional counts",
			docs: promMatrix(labels, "42", "44.5", "43.25", "44"),
			want: []finding{},
		},
		{
			name: "spike between fractional counts",
			docs: promMatrix(labels, "42", "44.5", "68", "66.5"),
			want: []finding{spike},
			descContains: []string{
				"there were 1 times",
				"Spiked Connections - [68], Previous Connections - [44.5], Percentage of Spike - [52]",
			},
		},
		{
			name:         "spike from integer counts",
			docs:         promMatrix(labels, "40", "41", "100", "98"),
			want:         []finding{spike},
			descContains: []string{"there were 1 times", "Spiked Connections - [100], Previous Connections - [41], Percentage of Spike - [143]"},
		},
		{
			name: "growth from zero connections",
			docs: promMatrix(labels, "0", "5", "6"),
			want: []finding{},
		},
		{
			name: "no data",
			docs: []map[string]any{},
			want: []finding{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := runBuiltinCheck(t, name, "2026-11-12", tc.docs)
			assert.Equal(t, tc.want, findings(results))

			for _, r := range results {
				for _, sub := range tc.descContains {
					assert.Contains(t, r.Description, sub)
				}
			}
		})
	}
}

func TestMongoDBConnectionSuddenSpikeQuery(t *testing.T) {
	c := loadBuiltinCheck(t, "mongodb_connection_sudden_spike")
	require.Len(t, c.Queries, 1)
	assert.Contains(t, c.Queries[0].Query, `service_id="{{.ServiceID}}"`)
}

// instantVector builds the result of a METRICS_INSTANT query with one sample per series.
func instantVector(labels map[string]any, values ...string) []map[string]any {
	res := make([]map[string]any, len(values))
	for i, v := range values {
		res[i] = map[string]any{"metric": labels, "value": []any{float64(1762948800), v}}
	}

	return res
}

func TestMongoDBPSAArchitecture(t *testing.T) {
	t.Parallel()

	labels := map[string]any{"cluster": "psa", "set": "rs1"}

	for name, tc := range map[string]struct {
		members string
		state   string
		want    []string
	}{
		"arbiter of a three-member set": {members: "3", state: "7", want: []string{"MongoDB PSA Architecture detected"}},
		"secondary":                     {members: "3", state: "2"},
		"five-member set":               {members: "5", state: "7"},
		// a fractional value used to fail the check with int: invalid literal with base 10
		"fractional values": {members: "3", state: "4.5"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			results := runBuiltinCheck(t, "mongodb_psa_architecture_check", "2026-12-08",
				instantVector(labels, tc.members), instantVector(labels, tc.state))
			got := make([]string, 0, len(results))
			for _, r := range results {
				got = append(got, r.Summary)
			}
			assert.ElementsMatch(t, tc.want, got)
		})
	}
}

func TestMongoDBShardCollectionInconsistentIndexes(t *testing.T) {
	t.Parallel()

	labels := map[string]any{"cluster": "sharded", "cl_role": "configsvr", "rs_state": "1"}

	for name, tc := range map[string]struct {
		value string
		count int
	}{
		"consistent":   {value: "0"},
		"inconsistent": {value: "2", count: 1},
		// a fractional value used to fail the check with int: invalid literal with base 10
		"fractional value": {value: "1.5", count: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			results := runBuiltinCheck(t, "mongodb_shard_collection_inconsistent_indexes", "2026-12-08", instantVector(labels, tc.value))
			require.Len(t, results, tc.count)
			if tc.count > 0 {
				assert.Equal(t, "Inconsistent indexes across shards on 1 cluster(s)", results[0].Summary)
			}
		})
	}
}

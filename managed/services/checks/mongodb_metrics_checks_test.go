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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

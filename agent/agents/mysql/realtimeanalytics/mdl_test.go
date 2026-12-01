// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package realtimeanalytics

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMetadataLockHoldsUp(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		objectType string
		requested  string
		other      string
		pending    bool
		holdsUp    bool
	}{
		{"UPDATE behind LOCK TABLES READ", "TABLE", "SHARED_WRITE", "SHARED_READ_ONLY", false, true},
		{"UPDATE beside an open reading transaction", "TABLE", "SHARED_WRITE", "SHARED_READ", false, false},
		{"ALTER behind an open reading transaction", "TABLE", "EXCLUSIVE", "SHARED_READ", false, true},
		{"SELECT beside a running ALTER", "TABLE", "SHARED_READ", "SHARED_UPGRADABLE", false, false},
		{"SELECT queued behind a pending ALTER", "TABLE", "SHARED_READ", "EXCLUSIVE", true, true},
		{"pending SELECT does not queue the ALTER", "TABLE", "EXCLUSIVE", "SHARED_READ", true, false},
		{"SHARED_HIGH_PRIO jumps a pending EXCLUSIVE", "TABLE", "SHARED_HIGH_PRIO", "EXCLUSIVE", true, false},
		{"write behind FLUSH TABLES WITH READ LOCK", "GLOBAL", "INTENTION_EXCLUSIVE", "SHARED", false, true},
		{"scoped SHARED differs from the object one", "GLOBAL", "SHARED", "INTENTION_EXCLUSIVE", false, true},
		{"two writers in one schema", "SCHEMA", "INTENTION_EXCLUSIVE", "INTENTION_EXCLUSIVE", false, false},
		{"unknown holder mode", "BACKUP", "BACKUP_DML", "BACKUP_FTWRL1", false, true},
		{"unknown requested mode", "TABLE", "SOMETHING_NEW", "SHARED_READ", false, true},
	} {
		assert.Equal(t, tc.holdsUp, metadataLockHoldsUp(tc.objectType, tc.requested, tc.other, tc.pending), tc.name)
	}
}

func TestMetadataLockStrategiesKeepMySQLInvariant(t *testing.T) {
	t.Parallel()

	// [INV2] in sql/mdl.cc: a pending request that holds a request up would hold it up granted too.
	for name, strategy := range map[string]mdlStrategy{"object": mdlObjectStrategy, "scoped": mdlScopedStrategy} {
		assert.Len(t, strategy.pending, len(strategy.granted), name)
		for requested, pending := range strategy.pending {
			assert.Equal(t, pending, pending&strategy.granted[requested], "%s mode %b", name, requested)
		}
	}
}

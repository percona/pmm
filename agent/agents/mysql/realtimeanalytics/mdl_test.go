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
	"strings"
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

func TestMetadataLockWaitsSQLReadsOnlyPendingLocksThatCanHavePriority(t *testing.T) {
	t.Parallel()

	condition := mdlPendingPriorityCondition()
	assert.Contains(t, metadataLockWaitsSQL, condition)
	assert.NotContains(t, metadataLockWaitsSQL, "{{")

	// A queued SELECT reads only pending EXCLUSIVE and SHARED_NO_READ_WRITE, not the other queued
	// SELECTs: N of them behind one DDL must make N rows, not N².
	assert.Contains(t, condition, " WHEN 'SHARED_READ' THEN g.LOCK_TYPE NOT IN ('INTENTION_EXCLUSIVE', 'SHARED', "+
		"'SHARED_HIGH_PRIO', 'SHARED_NO_WRITE', 'SHARED_READ', 'SHARED_READ_ONLY', 'SHARED_UPGRADABLE', "+
		"'SHARED_WRITE', 'SHARED_WRITE_LOW_PRIO')")
	// Writers queued behind FLUSH TABLES WITH READ LOCK skip each other too.
	assert.Contains(t, condition, " WHEN 'INTENTION_EXCLUSIVE' THEN g.LOCK_TYPE NOT IN ('INTENTION_EXCLUSIVE', ")
	assert.True(t, strings.HasSuffix(condition, " ELSE TRUE END"), "an unknown requested mode reads every pending lock")

	// The SQL never drops a pending pair that metadataLockHoldsUp would keep, in either namespace kind.
	for objectType, strategy := range map[string]mdlStrategy{"TABLE": mdlObjectStrategy, "GLOBAL": mdlScopedStrategy} {
		for requested, requestedMode := range mdlModeByName {
			for other, otherMode := range mdlModeByName {
				_, requestedUsed := strategy.granted[requestedMode]
				_, otherUsed := strategy.granted[otherMode]
				if !requestedUsed || !otherUsed || !metadataLockHoldsUp(objectType, requested, other, true) {
					continue
				}

				assert.NotRegexp(t, "WHEN '"+requested+"' THEN g.LOCK_TYPE NOT IN \\([^)]*'"+other+"'", condition,
					"%s %s behind %s", objectType, requested, other)
			}
		}
	}
}

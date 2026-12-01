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
	"fmt"
	"maps"
	"slices"
	"strings"
)

// mdlModes is a set of metadata lock modes, one bit per LOCK_TYPE of performance_schema.metadata_locks.
type mdlModes uint16

const (
	mdlIntentionExclusive mdlModes = 1 << iota
	mdlShared
	mdlSharedHighPrio
	mdlSharedRead
	mdlSharedWrite
	mdlSharedWriteLowPrio
	mdlSharedUpgradable
	mdlSharedReadOnly
	mdlSharedNoWrite
	mdlSharedNoReadWrite
	mdlExclusive
)

var mdlModeByName = map[string]mdlModes{
	"INTENTION_EXCLUSIVE":   mdlIntentionExclusive,
	"SHARED":                mdlShared,
	"SHARED_HIGH_PRIO":      mdlSharedHighPrio,
	"SHARED_READ":           mdlSharedRead,
	"SHARED_WRITE":          mdlSharedWrite,
	"SHARED_WRITE_LOW_PRIO": mdlSharedWriteLowPrio,
	"SHARED_UPGRADABLE":     mdlSharedUpgradable,
	"SHARED_READ_ONLY":      mdlSharedReadOnly,
	"SHARED_NO_WRITE":       mdlSharedNoWrite,
	"SHARED_NO_READ_WRITE":  mdlSharedNoReadWrite,
	"EXCLUSIVE":             mdlExclusive,
}

// mdlStrategy holds, per requested mode, the modes that hold the request up: granted ones it is
// incompatible with, and pending ones that have priority over it.
type mdlStrategy struct {
	granted map[mdlModes]mdlModes
	pending map[mdlModes]mdlModes
}

// mdlObjectStrategy transcribes m_object_lock_strategy in MySQL's sql/mdl.cc (8.0 and 8.4 alike),
// with the default priority matrix; MariaDB's object matrices are the same without SWLP.
var mdlObjectStrategy = mdlStrategy{
	granted: map[mdlModes]mdlModes{
		mdlShared:         mdlExclusive,
		mdlSharedHighPrio: mdlExclusive,
		mdlSharedRead:     mdlExclusive | mdlSharedNoReadWrite,
		mdlSharedWrite:    mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite | mdlSharedReadOnly,
		mdlSharedWriteLowPrio: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite |
			mdlSharedReadOnly,
		mdlSharedUpgradable: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite | mdlSharedUpgradable,
		mdlSharedReadOnly: mdlExclusive | mdlSharedNoReadWrite | mdlSharedWriteLowPrio |
			mdlSharedWrite,
		mdlSharedNoWrite: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite |
			mdlSharedUpgradable | mdlSharedWriteLowPrio | mdlSharedWrite,
		mdlSharedNoReadWrite: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite |
			mdlSharedReadOnly | mdlSharedUpgradable | mdlSharedWriteLowPrio | mdlSharedWrite |
			mdlSharedRead,
		mdlExclusive: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite | mdlSharedReadOnly |
			mdlSharedUpgradable | mdlSharedWriteLowPrio | mdlSharedWrite | mdlSharedRead |
			mdlSharedHighPrio | mdlShared,
	},
	// A lowered max_write_lock_count makes the server switch to other priority matrices for a
	// while; that state is not visible in performance_schema.
	pending: map[mdlModes]mdlModes{
		mdlShared:         mdlExclusive,
		mdlSharedHighPrio: 0,
		mdlSharedRead:     mdlExclusive | mdlSharedNoReadWrite,
		mdlSharedWrite:    mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite,
		mdlSharedWriteLowPrio: mdlExclusive | mdlSharedNoReadWrite | mdlSharedNoWrite |
			mdlSharedReadOnly,
		mdlSharedUpgradable:  mdlExclusive,
		mdlSharedReadOnly:    mdlExclusive | mdlSharedNoReadWrite | mdlSharedWrite,
		mdlSharedNoWrite:     mdlExclusive,
		mdlSharedNoReadWrite: mdlExclusive,
		mdlExclusive:         0,
	},
}

// mdlScopedStrategy transcribes m_scoped_lock_strategy in MySQL's sql/mdl.cc, which MariaDB
// shares for SCHEMA.
var mdlScopedStrategy = mdlStrategy{
	granted: map[mdlModes]mdlModes{
		mdlIntentionExclusive: mdlExclusive | mdlShared,
		mdlShared:             mdlExclusive | mdlIntentionExclusive,
		mdlExclusive:          mdlExclusive | mdlShared | mdlIntentionExclusive,
	},
	pending: map[mdlModes]mdlModes{
		mdlIntentionExclusive: mdlExclusive | mdlShared,
		mdlShared:             mdlExclusive,
		mdlExclusive:          0,
	},
}

// mdlScopedObjectTypes are the OBJECT_TYPE values of the namespaces MDL_lock::get_strategy locks
// with the scoped strategy.
var mdlScopedObjectTypes = map[string]struct{}{
	"GLOBAL":           {},
	"TABLESPACE":       {},
	"SCHEMA":           {},
	"COMMIT":           {},
	"BACKUP LOCK":      {},
	"RESOURCE_GROUPS":  {},
	"FOREIGN KEY":      {},
	"CHECK CONSTRAINT": {},
}

// metadataLockHoldsUp reports whether another connection's lock, granted or pending, keeps a request on the same object waiting.
//
// An unknown mode, such as MariaDB's BACKUP_* ones, counts as holding it up, so no real blocker is dropped.
func metadataLockHoldsUp(objectType, requested, other string, otherPending bool) bool {
	strategy := mdlObjectStrategy
	if _, scoped := mdlScopedObjectTypes[objectType]; scoped {
		strategy = mdlScopedStrategy
	}

	incompatible := strategy.granted
	if otherPending {
		incompatible = strategy.pending
	}

	requestedMode, requestedKnown := mdlModeByName[requested]
	otherMode, otherKnown := mdlModeByName[other]
	modes, known := incompatible[requestedMode]
	if !requestedKnown || !otherKnown || !known {
		return true
	}

	return modes&otherMode != 0
}

// mdlPendingPriorityCondition is SQL that is false for a pending lock g that cannot have priority over request w.
//
// It only narrows what metadataLockWaitsSQL reads; metadataLockHoldsUp still decides. The object and
// scoped matrices agree on the modes they share, so one CASE on the requested mode serves both, and
// an unknown mode on either side stays in.
func mdlPendingPriorityCondition() string {
	names := slices.Sorted(maps.Keys(mdlModeByName))

	var condition strings.Builder
	condition.WriteString("CASE w.LOCK_TYPE")
	for _, requested := range names {
		mode := mdlModeByName[requested]
		priority := mdlObjectStrategy.pending[mode] | mdlScopedStrategy.pending[mode]

		var never []string
		for _, other := range names {
			if mdlModeByName[other]&priority == 0 {
				never = append(never, "'"+other+"'")
			}
		}

		fmt.Fprintf(&condition, " WHEN '%s' THEN g.LOCK_TYPE NOT IN (%s)", requested, strings.Join(never, ", "))
	}
	condition.WriteString(" ELSE TRUE END")

	return condition.String()
}

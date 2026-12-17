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

package om

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func passingInstallFacts() map[string]any {
	return map[string]any{
		factRepoReachable:         true,
		factPackageManagerPresent: true,
		factNoMongod:              true,
		factFreeSpaceBytes:        installMinFreeSpaceBytes,
		factAgentElevation:        elevationRoot,
	}
}

func TestInstallReadinessPasses(t *testing.T) {
	got := runBlockingRules(installReadinessCheckSet(installParams{}), CheckContext{Facts: passingInstallFacts()})
	assert.False(t, got.Blocked)
}

func TestInstallReadinessBlocksEachFailedBoolFact(t *testing.T) {
	facts := []string{factRepoReachable, factPackageManagerPresent, factNoMongod}
	set := installReadinessCheckSet(installParams{})
	for _, fact := range facts {
		t.Run(fact, func(t *testing.T) {
			values := passingInstallFacts()
			values[fact] = false
			got := runBlockingRules(set, CheckContext{Facts: values})
			assert.True(t, got.Blocked)
			assert.Equal(t, fact, got.Path)
		})
	}
}

func TestInstallReadinessBlocksLowFreeSpace(t *testing.T) {
	values := passingInstallFacts()
	values[factFreeSpaceBytes] = installMinFreeSpaceBytes - 1
	got := runBlockingRules(installReadinessCheckSet(installParams{}), CheckContext{Facts: values})
	assert.True(t, got.Blocked)
	assert.Equal(t, factFreeSpaceBytes, got.Path)
}

func TestInstallReadinessBlocksMissingFacts(t *testing.T) {
	got := runBlockingRules(installReadinessCheckSet(installParams{}), CheckContext{Facts: map[string]any{}})
	assert.True(t, got.Blocked)
}

func TestInstallElevationRule(t *testing.T) {
	params := installParams{NodeIDs: []string{"node-a", "node-b"}}
	rule := installElevationRule(params)

	t.Run("passes when every node runs root or full sudo", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot},
			"node-b": {factAgentElevation: elevationSudoAll},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("blocks a node whose elevation fact is missing", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
		assert.Equal(t, "node-b", result.Path)
	})

	t.Run("blocks a node whose agent cannot escalate", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot},
			"node-b": {factAgentElevation: elevationNone},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
		assert.Equal(t, "node-b", result.Path)
	})

	t.Run("names the no-new-privileges reason", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationNoNewPrivileges},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonNoNewPrivileges, result.Reason)
	})

	t.Run("blocks a limited sudo agent as not the sanctioned config", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationSudoLimited},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonSudoLimited, result.Reason)
	})

	t.Run("fails closed on an unrecognised elevation value", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: "something-new"},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
	})
}

func TestInstallReadinessDeclaresElevationWhenNodesPresent(t *testing.T) {
	set := installReadinessCheckSet(installParams{NodeIDs: []string{"node-a"}})
	names := make([]string, 0, len(set.Facts))
	for _, fact := range set.Facts {
		names = append(names, fact.Name)
	}
	assert.Contains(t, names, factAgentElevation)

	blocked := runBlockingRules(set, CheckContext{
		Facts:        passingInstallFacts(),
		SubjectFacts: map[string]map[string]any{"node-a": {factAgentElevation: elevationNone}},
	})
	assert.True(t, blocked.Blocked)
	assert.Equal(t, elevationReasonCannotElevate, blocked.Reason)
}

func TestInstallKindLocksTargetNodesExclusively(t *testing.T) {
	params, err := json.Marshal(installParams{NodeIDs: []string{"node-a", "node-b"}})
	require.NoError(t, err)
	locks := InstallKind().LockSet(&models.OmOperation{Params: params})
	require.Len(t, locks, 2)
	for _, lock := range locks {
		assert.Equal(t, "node", lock.Kind)
		assert.Equal(t, models.OmLockExclusive, lock.Mode)
	}
	assert.Equal(t, "node-a", locks[0].ID)
	assert.Equal(t, "node-b", locks[1].ID)
}

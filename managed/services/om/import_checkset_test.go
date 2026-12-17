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

func TestImportCheckSetDeclaresElevationWhenMembersExist(t *testing.T) {
	opWith := func(params importParams) *models.OmOperation {
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		return &models.OmOperation{ID: "op-1", Kind: importKind, Params: raw}
	}

	t.Run("no declared fact before members are known", func(t *testing.T) {
		set := importCheckSet(opWith(importParams{SeedHost: "mongo-1:27017"}))
		assert.Empty(t, set.Facts)
	})

	t.Run("elevation and arbiter role are declared with a max age once members are sealed", func(t *testing.T) {
		set := importCheckSet(opWith(importParams{
			SeedHost: "mongo-1:27017",
			Members:  []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		}))
		require.Len(t, set.Facts, 2)
		assert.Equal(t, factAgentElevation, set.Facts[0].Name)
		assert.Equal(t, importFactMaxAge, set.Facts[0].MaxAge)
		assert.Equal(t, factImportIsArbiter, set.Facts[1].Name)
		assert.Equal(t, importFactMaxAge, set.Facts[1].MaxAge)
	})
}

func TestSeedConfigReadableRule(t *testing.T) {
	seedHost := "mongo-1:27017"
	rule := seedConfigReadableRule(importParams{SeedHost: seedHost})
	validConfig := []any{
		map[string]any{"host": "mongo-1:27017", "rs_member_id": float64(0)},
		map[string]any{"host": "mongo-2:27017", "rs_member_id": float64(1)},
	}

	t.Run("passes when the seed config is a readable member list", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			seedHost: {factReplSetConfig: validConfig},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("passes when the seed has not been scanned yet", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{}})
		assert.False(t, result.Blocked)
	})

	t.Run("blocks when the seed config is present but unreadable", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			seedHost: {factReplSetConfig: "not-a-list"},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, factReplSetConfig, result.Path)
	})

	t.Run("passes a plan with members whose seed address is its node address", func(t *testing.T) {
		membersRule := seedConfigReadableRule(importParams{
			SeedHost: "mongo-1",
			Members:  []importMember{{MemberID: "m-1", Host: "mongo-1"}},
		})
		result := membersRule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1": {factReplSetConfig: []any{}},
		}})
		assert.False(t, result.Blocked)
	})
}

func TestImportElevationRule(t *testing.T) {
	params := importParams{Members: []importMember{
		{MemberID: "m-1", Host: "mongo-1:27017"},
		{MemberID: "m-2", Host: "mongo-2:27017"},
	}}
	rule := importElevationRule(params)

	t.Run("passes when every member runs root or full sudo", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
			"mongo-2:27017": {factAgentElevation: elevationSudoAll},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("blocks a member whose elevation fact is missing", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
		assert.Equal(t, "mongo-2:27017", result.Path)
	})

	t.Run("blocks a member whose agent cannot escalate", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
			"mongo-2:27017": {factAgentElevation: elevationNone},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
		assert.Equal(t, "mongo-2:27017", result.Path)
	})

	t.Run("names the no-new-privileges reason", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationNoNewPrivileges},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonNoNewPrivileges, result.Reason)
	})

	t.Run("blocks a limited sudo agent as not the sanctioned config", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationSudoLimited},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonSudoLimited, result.Reason)
	})

	t.Run("fails closed on an unrecognised elevation value", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: "something-new"},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
	})

	t.Run("skips an arbiter whose agent cannot escalate", func(t *testing.T) {
		arbiterRule := importElevationRule(importParams{Members: []importMember{
			{MemberID: "m-1", Host: "mongo-1:27017"},
			{MemberID: "arb", Host: "arb:27017", IsArbiter: true},
		}})
		result := arbiterRule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
			"arb:27017":     {factAgentElevation: elevationNone},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("skips an arbiter its own scan reports before discovery flags it", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
			"mongo-2:27017": {factAgentElevation: elevationNone, factImportIsArbiter: true},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("does not trust a scan arbiter fact when members share a host", func(t *testing.T) {
		sharedRule := importElevationRule(importParams{Members: []importMember{
			{MemberID: "m-1", Host: "node-a"},
			{MemberID: "m-2", Host: "node-a"},
		}})
		result := sharedRule(CheckContext{SubjectFacts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationNone, factImportIsArbiter: true},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, "node-a", result.Path)
	})
}

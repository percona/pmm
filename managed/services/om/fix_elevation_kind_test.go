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

func TestFixElevationCheckSet(t *testing.T) {
	svc := "svc-1"

	t.Run("no declared fact when the plan has no data-bearing member", func(t *testing.T) {
		set := fixElevationCheckSet(fixElevationParams{Members: []fixElevationMember{
			{MemberID: "arb", Host: "arb:27017", IsArbiter: true},
		}})
		assert.Empty(t, set.Facts)
		assert.Empty(t, set.Rules)
	})

	t.Run("elevation is declared with a max age once a data member is present", func(t *testing.T) {
		set := fixElevationCheckSet(fixElevationParams{Members: []fixElevationMember{
			{MemberID: "m-1", Host: "mongo-1:27017", ServiceID: &svc},
		}})
		require.Len(t, set.Facts, 1)
		assert.Equal(t, factAgentElevation, set.Facts[0].Name)
		assert.Equal(t, fixElevationFactMaxAge, set.Facts[0].MaxAge)
		require.Len(t, set.Rules, 1)
	})
}

func TestFixElevationRule(t *testing.T) {
	svc1, svc2 := "svc-1", "svc-2"
	params := fixElevationParams{Members: []fixElevationMember{
		{MemberID: "m-1", Host: "mongo-1:27017", ServiceID: &svc1},
		{MemberID: "m-2", Host: "mongo-2:27017", ServiceID: &svc2},
	}}
	rule := fixElevationRule(params)

	t.Run("passes when every data member runs root or full sudo", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot},
			"m-2": {factAgentElevation: elevationSudoAll},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("passes when a member has no elevation fact yet", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("blocks a data member whose agent cannot escalate", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot},
			"m-2": {factAgentElevation: elevationNone},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
		assert.Equal(t, "m-2", result.Path)
	})

	t.Run("names the no-new-privileges reason", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationNoNewPrivileges},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonNoNewPrivileges, result.Reason)
	})

	t.Run("blocks a limited sudo agent as not the sanctioned config", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationSudoLimited},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonSudoLimited, result.Reason)
	})

	t.Run("fails closed on an unrecognised elevation value", func(t *testing.T) {
		result := rule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: "something-new"},
		}})
		assert.True(t, result.Blocked)
		assert.Equal(t, elevationReasonCannotElevate, result.Reason)
	})

	t.Run("skips an arbiter whose agent cannot escalate", func(t *testing.T) {
		arbiterRule := fixElevationRule(fixElevationParams{Members: []fixElevationMember{
			{MemberID: "m-1", Host: "mongo-1:27017", ServiceID: &svc1},
			{MemberID: "arb", Host: "arb:27017", IsArbiter: true},
		}})
		result := arbiterRule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot},
			"arb": {factAgentElevation: elevationNone},
		}})
		assert.False(t, result.Blocked)
	})

	t.Run("skips an agentless member with no service", func(t *testing.T) {
		agentlessRule := fixElevationRule(fixElevationParams{Members: []fixElevationMember{
			{MemberID: "m-1", Host: "mongo-1:27017", ServiceID: &svc1},
			{MemberID: "no-svc", Host: "mongo-3:27017"},
		}})
		result := agentlessRule(CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1":    {factAgentElevation: elevationRoot},
			"no-svc": {factAgentElevation: elevationNone},
		}})
		assert.False(t, result.Blocked)
	})
}

func TestFixElevationKind(t *testing.T) {
	svc := "svc-1"
	kind := FixElevationKind()
	raw, err := json.Marshal(fixElevationParams{
		ClusterID: "c-1",
		Members: []fixElevationMember{
			{MemberID: "m-1", Host: "mongo-1:27017", ServiceID: &svc},
			{MemberID: "arb", Host: "arb:27017", IsArbiter: true},
			{MemberID: "no-svc", Host: "mongo-3:27017"},
		},
	})
	require.NoError(t, err)
	op := &models.OmOperation{Params: raw}

	t.Run("check-only kind that resumes, never confirms, and exempts attention", func(t *testing.T) {
		assert.Equal(t, fixElevationKind, kind.Kind)
		assert.True(t, kind.Resumable)
		assert.False(t, kind.Confirms(models.OmTriggerUser))
		assert.True(t, kind.Attention.ExemptAll)
		assert.Nil(t, kind.Steps(op))
	})

	t.Run("shares the cluster and member locks", func(t *testing.T) {
		locks := kind.LockSet(op)
		require.Len(t, locks, 4)
		for _, lock := range locks {
			assert.Equal(t, models.OmLockShared, lock.Mode)
		}
	})

	t.Run("subjects are the non-arbiter members with a service", func(t *testing.T) {
		subjects := kind.Subjects(op)
		require.Len(t, subjects, 1)
		assert.Equal(t, subjectKindMember, subjects[0].Kind)
		assert.Equal(t, "m-1", subjects[0].Key)
	})
}

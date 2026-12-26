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

func TestImportSealPlan(t *testing.T) {
	seedHost := "mongo-1:27017"
	opWith := func(params importParams) *models.OmOperation {
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		return &models.OmOperation{ID: "op-1", Kind: importKind, Params: raw, ParamsRevision: 1}
	}
	seedFacts := map[string]map[string]any{
		seedHost: {
			factReplSetName: "rs0",
			factReplSetConfig: []any{
				map[string]any{"host": "mongo-1:27017", "rs_member_id": float64(0)},
				map[string]any{"host": "mongo-2:27017", "rs_member_id": float64(1)},
				map[string]any{"host": "arb:27017", "rs_member_id": float64(2), "arbiter": true},
			},
		},
	}

	t.Run("expands the seed into members", func(t *testing.T) {
		op := opWith(importParams{SeedServiceID: "svc-1", SeedHost: seedHost})
		outcome, err := importSealPlan(op, nil, seedFacts)
		require.NoError(t, err)
		require.True(t, outcome.Changed)
		require.False(t, outcome.Pending)
		require.NotNil(t, outcome.Params)

		var sealed importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &sealed))
		assert.Equal(t, "rs0", sealed.ReplicaSetName)
		assert.NotEmpty(t, sealed.ClusterID)
		assert.NotEmpty(t, sealed.ReplicaSetID)
		require.Len(t, sealed.Members, 3)
		assert.Equal(t, "mongo-2:27017", sealed.Members[1].Host)
		assert.Equal(t, int32(1), sealed.Members[1].RSMemberID)
		assert.True(t, sealed.Members[2].IsArbiter)
		for _, member := range sealed.Members {
			assert.NotEmpty(t, member.MemberID)
		}
	})

	t.Run("fixpoint: an already-sealed plan does not change again", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		})
		outcome, err := importSealPlan(op, nil, seedFacts)
		require.NoError(t, err)
		assert.False(t, outcome.Changed)
		assert.False(t, outcome.Pending)
		assert.Nil(t, outcome.Params)
	})

	t.Run("pending until the seed is scanned", func(t *testing.T) {
		op := opWith(importParams{SeedServiceID: "svc-1", SeedHost: seedHost})
		outcome, err := importSealPlan(op, nil, map[string]map[string]any{})
		require.NoError(t, err)
		assert.True(t, outcome.Pending)
		assert.False(t, outcome.Changed)
	})

	t.Run("pending until a pre-sealed member is scanned", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		})
		outcome, err := importSealPlan(op, nil, map[string]map[string]any{})
		require.NoError(t, err)
		assert.True(t, outcome.Pending)
		assert.False(t, outcome.Changed)
	})

	t.Run("pending when the seed address is scanned but the members are not", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-9:27017"}},
		})
		outcome, err := importSealPlan(op, nil, map[string]map[string]any{
			seedHost: {factAgentElevation: elevationRoot, factAgentUser: "pmm-agent"},
		})
		require.NoError(t, err)
		assert.True(t, outcome.Pending)
		assert.False(t, outcome.Changed)
	})

	t.Run("a present but unreadable config neither seals nor pends", func(t *testing.T) {
		op := opWith(importParams{SeedServiceID: "svc-1", SeedHost: seedHost})
		outcome, err := importSealPlan(op, nil, map[string]map[string]any{
			seedHost: {factReplSetName: "rs0", factReplSetConfig: "not-a-list"},
		})
		require.NoError(t, err)
		assert.False(t, outcome.Changed)
		assert.False(t, outcome.Pending)
		assert.Nil(t, outcome.Params)
	})

	t.Run("a sealed show-command plan falls through; verification gates in the driver", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, Route: importRouteShowCommand, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		})
		outcome, err := importSealPlan(op, nil, seedFacts)
		require.NoError(t, err)
		assert.False(t, outcome.Pending)
		assert.False(t, outcome.Changed)
		assert.Nil(t, outcome.Params)
	})

	t.Run("annotates each member's measured elevation and user", func(t *testing.T) {
		op := opWith(importParams{SeedServiceID: "svc-1", SeedHost: seedHost})
		facts := map[string]map[string]any{
			"mongo-1:27017": {
				factReplSetName: "rs0",
				factReplSetConfig: []any{
					map[string]any{"host": "mongo-1:27017", "rs_member_id": float64(0)},
					map[string]any{"host": "mongo-2:27017", "rs_member_id": float64(1)},
				},
				factAgentElevation: elevationRoot, factAgentUser: "pmm-agent",
			},
			"mongo-2:27017": {factAgentElevation: elevationNone, factAgentUser: "mongod"},
		}
		outcome, err := importSealPlan(op, nil, facts)
		require.NoError(t, err)
		require.True(t, outcome.Changed)

		var sealed importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &sealed))
		require.Len(t, sealed.Members, 2)
		assert.Equal(t, elevationRoot, sealed.Members[0].AgentElevation)
		require.NotNil(t, sealed.Members[0].AgentUser)
		assert.Equal(t, "pmm-agent", *sealed.Members[0].AgentUser)
		assert.Equal(t, elevationNone, sealed.Members[1].AgentElevation)
		require.NotNil(t, sealed.Members[1].AgentUser)
		assert.Equal(t, "mongod", *sealed.Members[1].AgentUser)
	})

	t.Run("flags a member its scan reports as an arbiter", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{
				{MemberID: "m-1", Host: "mongo-1:27017"},
				{MemberID: "m-2", Host: "mongo-2:27017"},
			},
		})
		facts := map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationRoot},
			"mongo-2:27017": {factAgentElevation: elevationNone, factImportIsArbiter: true},
		}
		outcome, err := importSealPlan(op, nil, facts)
		require.NoError(t, err)
		require.True(t, outcome.Changed)

		var sealed importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &sealed))
		require.Len(t, sealed.Members, 2)
		assert.False(t, sealed.Members[0].IsArbiter)
		assert.True(t, sealed.Members[1].IsArbiter)

		settled, err := importSealPlan(opWith(sealed), nil, facts)
		require.NoError(t, err)
		assert.False(t, settled.Changed)
	})

	t.Run("keeps the arbiter role when a later scan does not answer", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "node-a", ServiceID: new("svc-1")}},
		})
		answered := map[string]map[string]any{"node-a": {factAgentElevation: elevationNone, factImportIsArbiter: true}}
		outcome, err := importSealPlan(op, nil, answered)
		require.NoError(t, err)
		require.True(t, outcome.Changed)

		var marked importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &marked))
		require.True(t, marked.Members[0].IsArbiter)

		unanswered := map[string]map[string]any{"node-a": {factAgentElevation: elevationNone, factImportIsArbiter: false}}
		settled, err := importSealPlan(opWith(marked), nil, unanswered)
		require.NoError(t, err)
		assert.False(t, settled.Changed)
		assert.False(t, importElevationRule(marked)(CheckContext{SubjectFacts: unanswered}).Blocked)
	})

	t.Run("does not flag a shared-host member its scan reports as an arbiter", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{
				{MemberID: "m-1", Host: "node-a"},
				{MemberID: "m-2", Host: "node-a"},
			},
		})
		facts := map[string]map[string]any{
			"node-a": {factAgentElevation: elevationNone, factImportIsArbiter: true},
		}
		outcome, err := importSealPlan(op, nil, facts)
		require.NoError(t, err)

		var sealed importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &sealed))
		require.Len(t, sealed.Members, 2)
		assert.False(t, sealed.Members[0].IsArbiter)
		assert.False(t, sealed.Members[1].IsArbiter)
	})

	t.Run("annotates elevation onto already-sealed members, then reaches fixpoint", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		})
		facts := map[string]map[string]any{
			"mongo-1:27017": {factAgentElevation: elevationSudoLimited, factAgentUser: "mongod"},
		}
		outcome, err := importSealPlan(op, nil, facts)
		require.NoError(t, err)
		require.True(t, outcome.Changed)

		var sealed importParams
		require.NoError(t, json.Unmarshal(outcome.Params, &sealed))
		require.Len(t, sealed.Members, 1)
		assert.Equal(t, elevationSudoLimited, sealed.Members[0].AgentElevation)

		settled, err := importSealPlan(opWith(sealed), nil, facts)
		require.NoError(t, err)
		assert.False(t, settled.Changed)
		assert.Nil(t, settled.Params)
	})
}

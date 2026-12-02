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

	t.Run("show-a-command route stays pending until the automation user is verified", func(t *testing.T) {
		op := opWith(importParams{
			SeedServiceID: "svc-1", SeedHost: seedHost, Route: importRouteShowCommand, ClusterID: "c-1",
			Members: []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}},
		})
		outcome, err := importSealPlan(op, nil, seedFacts)
		require.NoError(t, err)
		assert.True(t, outcome.Pending, "an unverified show-a-command import stays checking")

		verified := map[string]map[string]any{seedHost: {factAutomationVerified: true}}
		outcome, err = importSealPlan(op, nil, verified)
		require.NoError(t, err)
		assert.False(t, outcome.Pending, "once verified it may proceed to confirmation")
		assert.False(t, outcome.Changed)
	})
}

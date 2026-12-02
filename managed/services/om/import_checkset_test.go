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
	"testing"

	"github.com/stretchr/testify/assert"
)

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

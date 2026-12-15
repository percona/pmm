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

package aiagents

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestEnsureMemberKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := &models.AIAgent{Name: "claude-code-runners", Info: models.AIAgentInfo{Model: "anthropic/*"}}

	t.Run("new key, blocked person", func(t *testing.T) {
		t.Parallel()
		var calls []map[string]any
		gw := NewGateway(fakeLiteLLM(t, &calls).URL, "sk-master")
		key, created, err := gw.EnsureMemberKey(ctx, a, "dev@percona.com", "", true)
		require.NoError(t, err)
		assert.True(t, created)
		assert.Equal(t, "sk-new", key)
		require.Len(t, calls, 2)
		gen := calls[0]
		assert.Equal(t, "/key/generate", gen["_path"])
		assert.Equal(t, "claude-code-runners:dev@percona.com", gen["key_alias"])
		assert.Equal(t, "dev@percona.com", gen["user_id"])
		assert.Equal(t, []any{"anthropic/*"}, gen["models"])
		assert.InDelta(t, memberRPMLimit, gen["rpm_limit"], 0)
		assert.InDelta(t, memberMaxParallel, gen["max_parallel_requests"], 0)
		assert.Equal(t, "/key/block", calls[1]["_path"])
	})

	t.Run("existing key is kept, synced and unblocked", func(t *testing.T) {
		t.Parallel()
		var calls []map[string]any
		gw := NewGateway(fakeLiteLLM(t, &calls).URL, "sk-master")
		key, created, err := gw.EnsureMemberKey(ctx, a, "dev@percona.com", "sk-old", false)
		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, "sk-old", key)
		paths := make([]any, 0, len(calls))
		for _, c := range calls {
			paths = append(paths, c["_path"])
		}
		assert.Equal(t, []any{"/key/info", "/key/update", "/key/unblock"}, paths)
	})
}

func TestMergeMembers(t *testing.T) {
	t.Parallel()
	changed := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	stored := []*models.AIAgentMember{
		{Email: "blocked@percona.com", Blocked: true, LLMKey: "sk-1", ChangedBy: "admin", ChangedAt: &changed},
		{Email: "keyonly@percona.com", LLMKey: "sk-2"},
	}
	seen := []chRow{
		{"user": "Recent@Percona.com", "last_seen": float64(2000), "sessions": float64(3), "cost_usd": 1.5},
		{"user": "blocked@percona.com", "last_seen": float64(1000), "sessions": float64(1), "cost_usd": 0.25},
		{"user": "not-an-email", "last_seen": float64(3000), "sessions": float64(9), "cost_usd": 9.0},
	}
	got := mergeMembers(stored, seen)
	require.Len(t, got, 3)
	assert.Equal(t, "recent@percona.com", got[0].Email, "e-mails are lower-cased and the most recent comes first")
	assert.Equal(t, int64(3), got[0].Sessions)
	assert.False(t, got[0].HasKey)
	assert.Equal(t, "blocked@percona.com", got[1].Email)
	assert.True(t, got[1].Blocked)
	assert.True(t, got[1].HasKey)
	assert.Equal(t, "admin", got[1].ChangedBy)
	assert.Equal(t, "keyonly@percona.com", got[2].Email, "a person with a key but no telemetry is still listed")
	assert.Nil(t, got[2].LastSeen)
}

func TestNormalizeEmail(t *testing.T) {
	t.Parallel()
	e, ok := normalizeEmail("  Dev@Percona.COM ")
	assert.True(t, ok)
	assert.Equal(t, "dev@percona.com", e)
	for _, bad := range []string{"", "dev", "a@b@c", "dev @x.com", "../x@y"} {
		_, ok := normalizeEmail(bad)
		assert.False(t, ok, bad)
	}
}

func TestOnlyOutageBypass(t *testing.T) {
	t.Parallel()
	on, url := true, "http://gw:4000"
	assert.True(t, (&gatewayUpdate{OutageBypass: &on}).onlyOutageBypass(), "the switch alone keeps the gateway where it is set")
	assert.True(t, (&gatewayUpdate{}).onlyOutageBypass())
	assert.False(t, (&gatewayUpdate{URL: &url, OutageBypass: &on}).onlyOutageBypass())
}

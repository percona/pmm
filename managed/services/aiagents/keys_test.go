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
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGatewayKeyAgent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key  GatewayKey
		want string
	}{
		{GatewayKey{Alias: "claude-code-runners:dev@percona.com", TeamAlias: "platform"}, "claude-code-runners"},
		{GatewayKey{Alias: "laptop-key", TeamAlias: "support-bot"}, "support-bot"},
		{GatewayKey{Alias: "dba-agent"}, "dba-agent"},
		{GatewayKey{}, ""},
	} {
		assert.Equal(t, tc.want, tc.key.Agent(), tc.key.Alias)
	}
	assert.Equal(t, "dev@percona.com", GatewayKey{UserID: "u1", UserEmail: "dev@percona.com"}.Person())
	assert.Equal(t, "u1", GatewayKey{UserID: "u1"}.Person())
}

func TestKeyViews(t *testing.T) {
	t.Parallel()
	keys := []GatewayKey{
		{Token: "h-pmm", Alias: "support-bot", Blocked: true},
		{Token: "h-old", Alias: "support-bot:old@x.com", UserID: "old@x.com", LastActive: "2026-12-01T00:00:00Z"},
		{Token: "h-ext", Alias: "laptop", TeamAlias: "support-bot", LastActive: "2026-12-15T00:00:00Z", Blocked: true},
		{Token: "h-ours", Alias: "batch", TeamAlias: "support-bot", Blocked: true, Metadata: map[string]any{pmmBlockedMark: "support-bot"}},
	}
	vs := keyViews(keys, map[string]bool{"h-pmm": true})
	ids := make([]string, 0, len(vs))
	for _, v := range vs {
		ids = append(ids, v.ID)
	}
	assert.Equal(t, []string{"h-ext", "h-old", "h-ours", "h-pmm"}, ids, "keys made outside PMM first, most recently used first")
	assert.Equal(t, issuedByGateway, vs[0].IssuedBy)
	assert.Equal(t, "gateway", vs[0].BlockedBy, "a key someone else blocked")
	assert.Equal(t, "support-bot", vs[0].Team)
	assert.Equal(t, "old@x.com", vs[1].Person)
	assert.Empty(t, vs[1].BlockedBy)
	assert.Equal(t, "pmm", vs[2].BlockedBy)
	assert.Equal(t, issuedByPMM, vs[3].IssuedBy)
	assert.Equal(t, "pmm", vs[3].BlockedBy)
}

func TestFollowAgentBlock(t *testing.T) {
	t.Parallel()
	var calls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/key/list" {
			assert.Equal(t, "true", r.URL.Query().Get("return_full_object"))
			if r.URL.Query().Get("page") == "1" {
				_, _ = io.WriteString(w, `{"total_pages":2,"keys":[
					{"token":"h-pmm","key_alias":"support-bot"},
					{"token":"h-free","key_alias":"laptop","team_alias":"support-bot","metadata":{"owner":"ops"}},
					{"token":"h-other","key_alias":"dba-agent"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"total_pages":2,"keys":[
				{"token":"h-theirs","key_alias":"support-bot:x@y.com","blocked":true},
				{"token":"h-ours","key_alias":"batch","team_alias":"support-bot","blocked":true,
				 "metadata":{"pmm_blocked_by_agent":"support-bot","owner":"ops"}}]}`)
			return
		}
		body := map[string]any{}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		body["_path"] = r.URL.Path
		calls = append(calls, body)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	gw := NewGateway(srv.URL, "sk-master")
	ctx := context.Background()

	keys, err := gw.AgentKeys(ctx, "support-bot")
	require.NoError(t, err)
	require.Len(t, keys, 4, "both pages, only keys that call as the agent")
	issued := map[string]bool{"h-pmm": true}
	noWarn := func(k GatewayKey, err error) { t.Errorf("%s: %v", k.Alias, err) }

	n, failed := gw.followAgentBlock(ctx, "support-bot", keys, issued, true, noWarn)
	assert.Equal(t, 1, n, "only the free key made outside PMM")
	assert.Zero(t, failed)
	require.Len(t, calls, 2)
	assert.Equal(t, "/key/update", calls[0]["_path"])
	assert.Equal(t, "h-free", calls[0]["key"])
	assert.Equal(t, map[string]any{"owner": "ops", pmmBlockedMark: "support-bot"}, calls[0]["metadata"], "the rest of the metadata stays")
	assert.Equal(t, "/key/block", calls[1]["_path"])
	assert.Equal(t, "h-free", calls[1]["key"])

	calls = nil
	n, failed = gw.followAgentBlock(ctx, "support-bot", keys, issued, false, noWarn)
	assert.Equal(t, 1, n, "only the key this agent's block blocked; the key someone else blocked stays blocked")
	assert.Zero(t, failed)
	require.Len(t, calls, 2)
	assert.Equal(t, "/key/unblock", calls[0]["_path"])
	assert.Equal(t, "h-ours", calls[0]["key"])
	assert.Equal(t, map[string]any{"owner": "ops"}, calls[1]["metadata"])
}

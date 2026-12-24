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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	p, ok := match("agents/*/config", []string{"agents", "dba-agent", "config"})
	require.True(t, ok)
	assert.Equal(t, []string{"dba-agent"}, p)
	_, ok = match("agents/*/config", []string{"agents", "", "config"})
	assert.False(t, ok)
	_, ok = match("agents", []string{"agents", "x"})
	assert.False(t, ok)
}

func TestAgentModels(t *testing.T) {
	t.Parallel()
	info := models.AIAgentInfo{Model: "mac-agent", Depends: []string{"model:local-embed", "db:shop", "model:mac-agent"}}
	assert.Equal(t, []string{"mac-agent", "local-embed"}, AgentModels(info))
}

// fakeLiteLLM records the admin calls and answers like LiteLLM does.
func fakeLiteLLM(t *testing.T, calls *[]map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer sk-master", r.Header.Get("Authorization"))
		body := map[string]any{"_path": r.URL.Path}
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &body)
			body["_path"] = r.URL.Path
		}
		*calls = append(*calls, body)
		switch r.URL.Path {
		case "/key/generate":
			_, _ = io.WriteString(w, `{"key":"sk-new"}`)
		case "/model/info":
			_, _ = io.WriteString(w, `{"data":[{"model_name":"b","model_info":{"id":"1"}},{"model_name":"a","model_info":{"id":"2"}},`+
				`{"model_name":"anthropic/claude-x","model_info":{"id":"3","litellm_provider":"anthropic"}},`+
				`{"model_name":"anthropic/claude-y","model_info":{"id":"3","litellm_provider":"anthropic"}}]}`)
		case "/v1/mcp/server":
			_, _ = io.WriteString(w, `[{"server_name":"app_db"}]`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGatewayKeyPolicy(t *testing.T) {
	t.Parallel()
	var calls []map[string]any
	srv := fakeLiteLLM(t, &calls)
	gw := NewGateway(srv.URL, "sk-master")
	ctx := context.Background()

	ms, err := gw.Models(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, ms.Served)
	assert.Equal(t, []string{"anthropic/*"}, ms.Providers, "a wildcard route is one provider, not its catalog")

	gw.Reconfigure(srv.URL, "sk-master", gw.MCPServers(ctx))
	a := &models.AIAgent{Name: "dba-agent", MaxBudget: 3, Blocked: true, Info: models.AIAgentInfo{
		Model: "m", RPMLimit: 40, MCPGrants: map[string][]string{"pmm": {"pmm_inventory"}, "app_db": {"create_index"}},
	}}
	key, created, err := gw.EnsureKey(ctx, a)
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "sk-new", key)

	gen := calls[len(calls)-2]
	assert.Equal(t, "/key/generate", gen["_path"])
	assert.Equal(t, "dba-agent", gen["key_alias"])
	assert.InDelta(t, 40, gen["rpm_limit"], 0)
	perm := gen["object_permission"].(map[string]any) //nolint:forcetypeassert
	assert.Equal(t, []any{"app_db"}, perm["mcp_servers"], "a server the gateway lacks is left out")
	assert.Equal(t, "/key/block", calls[len(calls)-1]["_path"], "a blocked agent's new key is blocked at once")
}

func TestGatewayNoGrants(t *testing.T) {
	t.Parallel()
	gw := NewGateway("http://unused", "k")
	p := gw.policy(&models.AIAgent{Name: "x", Info: models.AIAgentInfo{Model: "m"}})
	perm := p["object_permission"].(map[string]any) //nolint:forcetypeassert
	assert.Equal(t, []string{"no-mcp-servers"}, perm["mcp_servers"])
	assert.Equal(t, defaultRPMLimit, p["rpm_limit"])
}

func TestGuide(t *testing.T) {
	t.Parallel()
	s := guide(guideParams{
		agent: "team-claude", harness: "claude-code", gatewayKey: "sk-1", pmmToken: "glsa_1", model: "m",
		team: "pmm", repo: "percona/pmm", pmmURL: "https://pmm.example", gatewayURL: "https://pmm.example/llm",
	})
	assert.Equal(t, "https://pmm.example/llm", s.Env["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "team=pmm,repo=percona/pmm", s.Env["OTEL_RESOURCE_ATTRIBUTES"])
	assert.Equal(t, "Authorization=Bearer glsa_1", s.Env["OTEL_EXPORTER_OTLP_HEADERS"])
	assert.Equal(t, "1", s.Env["CLAUDE_CODE_ENHANCED_TELEMETRY_BETA"])
	assert.Equal(t, "otlp", s.Env["OTEL_TRACES_EXPORTER"])
	assert.Contains(t, s.Prompt, "CREATE ROLE agent_team_claude")
	assert.Equal(t, "https://pmm.example/graph/d/claude-code-usage?var-service=team-claude", s.Dashboard)
	assert.Contains(t, s.Prompt, "in the Coding agents dashboard")
	assert.Contains(t, s.Prompt, "curl -s -H \"Authorization: Bearer $ANTHROPIC_AUTH_TOKEN\" https://pmm.example/llm/v1/models")

	s = guide(guideParams{agent: "bot", harness: "openai-sdk", gatewayURL: "https://gw", pmmURL: "https://p"})
	assert.Equal(t, "https://gw/v1", s.Env["OPENAI_BASE_URL"])
	assert.NotContains(t, s.Env, "OTEL_RESOURCE_ATTRIBUTES")
	assert.Equal(t, "https://p/graph/d/ai-agent-details?var-agent=bot", s.Dashboard)
}

type fakeGrafana struct {
	Grafana

	deleted   []string
	deleteErr error
}

func (f *fakeGrafana) DeleteServiceAccountByName(_ context.Context, accountName string, _ http.Header) error {
	f.deleted = append(f.deleted, accountName)
	return f.deleteErr
}

func TestDeleteTelemetryAccount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	g := &fakeGrafana{}
	s := New(Params{Grafana: g})
	assert.Equal(t, "ok", s.deleteTelemetryAccount(ctx, "ci-bot", http.Header{}))
	assert.Equal(t, []string{"ai-agent-ci-bot"}, g.deleted, "the account the Add flow created")

	g.deleteErr = errors.New("403 forbidden")
	assert.Equal(t, "grafana error: 403 forbidden", s.deleteTelemetryAccount(ctx, "ci-bot", http.Header{}))

	assert.Equal(t, "n/a", New(Params{}).deleteTelemetryAccount(ctx, "ci-bot", http.Header{}))
}

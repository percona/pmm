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
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestToolOutcome(t *testing.T) {
	t.Parallel()

	agent := &models.AIAgent{Name: "dba-agent", Permissions: []string{"explain", "create_index"}}
	ok := func(*models.AIAgent) (map[string]any, error) { return map[string]any{"queries": []string{}}, nil }

	assert.Equal(t, map[string]any{"status": "ok", "queries": []string{}}, toolOutcome(agent, "explain", ok))
	assert.Equal(t, map[string]any{"status": "not_permitted", "message": "not permitted"}, toolOutcome(agent, "run_sql", ok))

	pending := func(*models.AIAgent) (map[string]any, error) {
		return map[string]any{"status": "pending_approval", "approval_id": int64(4)}, nil
	}
	assert.Equal(t, map[string]any{"status": "pending_approval", "approval_id": int64(4)}, toolOutcome(agent, "create_index", pending))

	refused := func(*models.AIAgent) (map[string]any, error) {
		return nil, &refusal{"invalid_arguments", "invalid table or column identifier"}
	}
	assert.Equal(t, map[string]any{"status": "invalid_arguments", "message": "invalid table or column identifier"},
		toolOutcome(agent, "create_index", refused))

	failed := func(*models.AIAgent) (map[string]any, error) {
		return nil, errors.New("pq: permission denied for table orders\nDETAIL: more")
	}
	assert.Equal(t, map[string]any{"status": "error", "message": "explain failed: pq: permission denied for table orders"},
		toolOutcome(agent, "explain", failed))

	blocked := &models.AIAgent{Name: "dba-agent", Blocked: true, Permissions: agent.Permissions}
	assert.Equal(t, map[string]any{"status": "blocked", "message": "agent blocked by the DBA"}, toolOutcome(blocked, "explain", ok))
}

func TestBearer(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "sk-1", bearer("Bearer sk-1"))
	assert.Equal(t, "sk-1", bearer("bearer  sk-1 "))
	assert.Equal(t, "sk-1", bearer("sk-1"))
	assert.Empty(t, bearer(""))
}

func TestCallerNeedsGatewaySecret(t *testing.T) {
	t.Parallel()
	s := &Service{}
	h := http.Header{}
	h.Set("X-Litellm-Api-Key", "Bearer sk-1")

	a, err := s.caller("", h)
	require.NoError(t, err)
	assert.Nil(t, a)

	h.Set("X-Pmm-Gateway-Secret", "wrong")
	a, err = s.caller("right", h)
	require.NoError(t, err)
	assert.Nil(t, a)
}

func TestAppDBMCPHandlerRefusesCallsOutsideTheGateway(t *testing.T) {
	t.Setenv(gatewaySecretEnv, "right")
	h := (&Service{}).AppDBMCPHandler()

	req := httptest.NewRequest(http.MethodPost, "/v1/ai-agents/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("X-Litellm-Api-Key", "sk-1")
	req.Header.Set("X-Pmm-Gateway-Secret", "wrong")
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, req)

	assert.Equal(t, http.StatusUnauthorized, rw.Code)
	assert.Equal(t, "Bearer", rw.Header().Get("WWW-Authenticate"))
	assert.JSONEq(t, `{"error":"MCP calls must come through the LLM gateway with a known agent key"}`, rw.Body.String())
}

func TestFilterWorkload(t *testing.T) {
	t.Parallel()
	rows := []map[string]any{
		{"queryid": "1", "query": "SELECT * FROM pg_stat_activity", "comments": nil},
		{"queryid": "2", "query": "SELECT * FROM orders WHERE id = $1", "comments": "agent='dba-agent',prompt_version='v1'"},
		{"queryid": "3", "query": "/* prompt_version='v2' */ SELECT 1", "comments": nil},
		{"queryid": "4", "query": "SELECT 2", "comments": "prompt_version='v1'"},
	}
	got := filterWorkload(rows, 2)
	require.Len(t, got, 2)
	assert.Equal(t, "2", got[0]["queryid"])
	assert.Equal(t, "3", got[1]["queryid"])
	assert.Empty(t, filterWorkload(rows[:1], 5))
	assert.Equal(t, []map[string]any{}, nonNilRows(nil))
}

func TestAgentDatabase(t *testing.T) {
	t.Parallel()
	assert.Empty(t, agentDatabase(&models.AIAgent{}))
	assert.Equal(t, "shop_dev", agentDatabase(&models.AIAgent{Info: models.AIAgentInfo{Databases: []string{"shop_dev", "shop"}}}))
}

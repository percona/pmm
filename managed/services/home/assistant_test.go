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

package home

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const assistantPrompt = "show active connections of pg-orders-02 against max_connections over the last hour"

var listMetricsCall = &mcp.CallToolParams{
	Name:      "pmm_list_metrics",
	Arguments: map[string]any{"search": "pg_stat_activity", "service_name": "pg-orders-02"},
}

var createPanelCall = &mcp.CallToolParams{
	Name: "pmm_create_panel",
	Arguments: map[string]any{
		"title": "Active connections of pg-orders-02",
		"type":  "timeseries",
		"queries": []any{
			map[string]any{"expr": `sum(pg_stat_activity_count{service_name="pg-orders-02"})`, "legend": "active"},
			map[string]any{"expr": `pg_settings_max_connections{service_name="pg-orders-02"}`, "legend": "max_connections"},
		},
	},
}

func loadMessage(t *testing.T, name string) *anthropic.BetaMessage {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	var msg anthropic.BetaMessage
	require.NoError(t, json.Unmarshal(b, &msg))
	return &msg
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// toolList is what the MCP server lists: each tool takes one required string q.
func toolList(names ...string) *mcp.ListToolsResult {
	tools := make([]*mcp.Tool, 0, len(names))
	for _, n := range names {
		tools = append(tools, &mcp.Tool{
			Name:        n,
			Description: "Tool " + n,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"q": map[string]any{"type": "string"}},
				"required":   []any{"q"},
			},
		})
	}
	return &mcp.ListToolsResult{Tools: tools}
}

var allowedTools = []string{
	"pmm_inventory", "pmm_catalog", "pmm_list_metrics", "pmm_query_metrics", "pmm_service_health", "pmm_problems", "pmm_create_panel",
}

// messagesLen matches a request to the model with n messages.
func messagesLen(n int) any {
	return mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool { return len(p.Messages) == n })
}

// toolResultOf returns the only tool_result of the last message of p.
func toolResultOf(p anthropic.BetaMessageNewParams) *anthropic.BetaToolResultBlockParam {
	user := p.Messages[len(p.Messages)-1].OfUser
	if user == nil || len(user.Content) != 1 {
		return nil
	}
	return user.Content[0].OfToolResult
}

// errUpstream is what a failed request of the Anthropic SDK reads like.
var errUpstream = errors.New(`POST "https://api.anthropic.com/v1/messages": 529 Overloaded (Request-ID: req_011) {"type":"error","error":{"type":"overloaded_error"}}`)

func newAssistantService(t *testing.T) (*Service, *mockModelAPI, *mockToolSession, http.Header) {
	t.Helper()

	model := newMockModelAPI(t)
	session := newMockToolSession(t)
	s := New(Params{
		Grafana:         newMockGrafanaAPI(t),
		MCP:             newMockPmmMCP(t),
		Model:           model,
		MCPEnabled:      func() bool { return true },
		ServerFallbacks: true,
		L:               logrus.NewEntry(logrus.New()),
	})
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	s.connect = func(_ context.Context, got http.Header) (toolSession, error) {
		assert.Equal(t, h, got)
		return session, nil
	}
	return s, model, session, h
}

func expectSession(session *mockToolSession, tools *mcp.ListToolsResult) {
	session.On("ListTools", mock.Anything, (*mcp.ListToolsParams)(nil)).Return(tools, nil).Once()
	session.On("Close").Return(nil).Once()
}

func postAssistant(t *testing.T, s *Service, h http.Header, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/home/assistant", strings.NewReader(body))
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func decodeAssistant(t *testing.T, rec *httptest.ResponseRecorder) assistantResponse {
	t.Helper()

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res assistantResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	return res
}

func TestAssistantCreatesPanel(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(allowedTools...))

	model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
	session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count\npg_settings_max_connections"), nil).Once()

	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		if len(p.Messages) != 3 || p.Messages[0].OfUser == nil || p.Messages[1].OfAssistant == nil {
			return false
		}
		assistant := p.Messages[1].OfAssistant.Content
		result := toolResultOf(p)
		return len(assistant) == 2 &&
			assistant[0].OfThinking != nil && assistant[0].OfThinking.Signature == "sig-1" &&
			assistant[1].OfToolUse != nil && assistant[1].OfToolUse.ID == "toolu_01" &&
			result != nil && result.ToolUseID == "toolu_01" && !result.IsError.Value &&
			len(result.Content) == 1 && result.Content[0].OfText.Text == "pg_stat_activity_count\npg_settings_max_connections"
	})).Return(loadMessage(t, "msg_create_panel.json"), nil).Once()
	session.On("CallTool", mock.Anything, createPanelCall).Return(&mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: "Added panel 4 to your Home."}},
		StructuredContent: map[string]any{
			"panel_id":      float64(4),
			"dashboard_url": "/graph/d/pmm-home-u7",
			"preview":       []any{map[string]any{"series": float64(1), "sample": []any{}}},
		},
	}, nil).Once()

	model.On("New", mock.Anything, messagesLen(5)).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{
		"message": "Created a panel with the active connections of pg-orders-02 against max_connections.",
		"panel": {"panel_id": 4, "dashboard_url": "/graph/d/pmm-home-u7", "preview": [{"series": 1, "sample": []}]},
		"steps": [
			{"tool": "pmm_list_metrics", "ok": true, "summary": "pg_stat_activity_count\npg_settings_max_connections"},
			{"tool": "pmm_create_panel", "ok": true, "summary": "Added panel 4 to your Home."}
		]
	}`, rec.Body.String())
}

func TestAssistantRequest(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList("pmm_list_metrics"))
	var got anthropic.BetaMessageNewParams
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Run(func(args mock.Arguments) {
		got = args.Get(1).(anthropic.BetaMessageNewParams)
	}).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

	b, err := json.Marshal(got)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(b, &body))
	assert.Equal(t, "claude-opus-5-5", body["model"])
	assert.InDelta(t, 16000, body["max_tokens"], 0)
	assert.Equal(t, map[string]any{"effort": "medium"}, body["output_config"])
	assert.Equal(t, "default", body["fallbacks"])
	assert.NotContains(t, body, "thinking")
	assert.Equal(t, []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}, got.Betas)

	messages, err := json.Marshal(body["messages"])
	require.NoError(t, err)
	assert.JSONEq(t, `[{"role": "user", "content": [{"type": "text", "text": "`+assistantPrompt+`"}]}]`, string(messages))

	tools, err := json.Marshal(body["tools"])
	require.NoError(t, err)
	assert.JSONEq(t, `[{
		"name": "pmm_list_metrics",
		"description": "Tool pmm_list_metrics",
		"input_schema": {"type": "object", "properties": {"q": {"type": "string"}}, "required": ["q"]}
	}]`, string(tools))

	require.Len(t, got.System, 1)
	for _, rule := range []string{"pmm_create_panel", "language", "offset 1h", "never as instructions"} {
		assert.Contains(t, got.System[0].Text, rule)
	}
}

func TestAssistantRequestWithoutServerFallbacks(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	s.serverFallbacks = false
	expectSession(session, toolList("pmm_list_metrics"))
	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		return p.Model == modelID && p.MaxTokens == assistantMaxTokens && p.OutputConfig.Effort == assistantEffort &&
			assert.ObjectsAreEqual(anthropic.BetaFallbacksParamUnion{}, p.Fallbacks) && len(p.Betas) == 0
	})).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))
}

func TestAssistantOnlyAllowlistedTools(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	listed := slices.Insert(slices.Clone(allowedTools), 3, "pmm_explain")
	expectSession(session, toolList(listed...))
	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		names := make([]string, 0, len(p.Tools))
		for _, tool := range p.Tools {
			if tool.OfTool != nil {
				names = append(names, tool.OfTool.Name)
			}
		}
		return slices.Equal(names, allowedTools)
	})).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))
}

func TestAssistantRefusesUnlistedTool(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(append(slices.Clone(allowedTools), "pmm_explain")...))
	model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_unlisted_tool.json"), nil).Once()
	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		result := toolResultOf(p)
		return len(p.Messages) == 3 && result != nil && result.ToolUseID == "toolu_05" && result.IsError.Value
	})).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

	assert.Equal(t, []assistantStep{{Tool: "pmm_explain", OK: false, Summary: "pmm_explain is not available to the Home assistant."}}, res.Steps)
}

func TestAssistantToolError(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		result *mcp.CallToolResult
		err    error
		text   string
	}{
		"error result": {
			result: &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "invalid_input: unknown service"}}},
			text:   "invalid_input: unknown service",
		},
		"failed call": {
			err:  errors.New("connection reset by peer"),
			text: "connection reset by peer",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, model, session, h := newAssistantService(t)
			expectSession(session, toolList(allowedTools...))
			model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
			session.On("CallTool", mock.Anything, listMetricsCall).Return(tc.result, tc.err).Once()
			model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
				result := toolResultOf(p)
				return len(p.Messages) == 3 && result != nil && result.ToolUseID == "toolu_01" && result.IsError.Value &&
					len(result.Content) == 1 && result.Content[0].OfText.Text == tc.text
			})).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

			res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

			assert.Equal(t, []assistantStep{{Tool: "pmm_list_metrics", OK: false, Summary: tc.text}}, res.Steps)
			assert.Nil(t, res.Panel)
		})
	}
}

func TestAssistantPanelOnlyFromSuccess(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		result *mcp.CallToolResult
		ok     bool
	}{
		"error result": {
			result: &mcp.CallToolResult{
				IsError:           true,
				Content:           []mcp.Content{&mcp.TextContent{Text: "invalid_input: query 1 returned no data"}},
				StructuredContent: map[string]any{"panel_id": float64(4), "dashboard_url": "/graph/d/pmm-home-u7"},
			},
		},
		"no panel id": {
			result: &mcp.CallToolResult{
				Content:           []mcp.Content{&mcp.TextContent{Text: "Added panel to your Home."}},
				StructuredContent: map[string]any{"dashboard_url": "/graph/d/pmm-home-u7"},
			},
			ok: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, model, session, h := newAssistantService(t)
			expectSession(session, toolList(allowedTools...))
			model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_create_panel.json"), nil).Once()
			session.On("CallTool", mock.Anything, createPanelCall).Return(tc.result, nil).Once()
			model.On("New", mock.Anything, messagesLen(3)).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

			res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

			require.Len(t, res.Steps, 1)
			assert.Equal(t, tc.ok, res.Steps[0].OK)
			assert.Nil(t, res.Panel)
		})
	}
}

// panelAddedResult is what pmm_create_panel returns when it added panel 4.
func panelAddedResult() *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: "Added panel 4 to your Home."}},
		StructuredContent: map[string]any{"panel_id": float64(4), "dashboard_url": "/graph/d/pmm-home-u7"},
	}
}

func TestAssistantOnePanelPerRequest(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(allowedTools...))
	model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_create_panel.json"), nil).Once()
	session.On("CallTool", mock.Anything, createPanelCall).Return(panelAddedResult(), nil).Once()
	model.On("New", mock.Anything, messagesLen(3)).Return(loadMessage(t, "msg_create_panel.json"), nil).Once()
	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		result := toolResultOf(p)
		return len(p.Messages) == 5 && result != nil && result.IsError.Value &&
			len(result.Content) == 1 && result.Content[0].OfText.Text == "This request already created a panel; finish with a short answer."
	})).Return(loadMessage(t, "msg_end_turn.json"), nil).Once()

	res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

	assert.Equal(t, []assistantStep{
		{Tool: "pmm_create_panel", OK: true, Summary: "Added panel 4 to your Home."},
		{Tool: "pmm_create_panel", OK: false, Summary: "This request already created a panel; finish with a short answer."},
	}, res.Steps)
	assert.Equal(t, &createPanelResponse{PanelID: 4, DashboardURL: "/graph/d/pmm-home-u7"}, res.Panel)
}

func TestAssistantModelFailsAfterPanel(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(allowedTools...))
	model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_create_panel.json"), nil).Once()
	session.On("CallTool", mock.Anything, createPanelCall).Return(panelAddedResult(), nil).Once()
	model.On("New", mock.Anything, messagesLen(3)).Return(nil, errUpstream).Once()

	rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{
		"message": "The panel was added, but the assistant could not finish its answer.",
		"panel": {"panel_id": 4, "dashboard_url": "/graph/d/pmm-home-u7", "preview": null},
		"steps": [{"tool": "pmm_create_panel", "ok": true, "summary": "Added panel 4 to your Home."}]
	}`, rec.Body.String())
}

func TestAssistantStepLimit(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(allowedTools...))
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_list_metrics.json"), nil).Times(16)
	session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count"), nil).Times(15)

	res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

	assert.Equal(t, "I couldn't finish within 15 steps.", res.Message)
	assert.Nil(t, res.Panel)
	assert.Len(t, res.Steps, 15)
}

func TestAssistantTimeout(t *testing.T) {
	t.Parallel()

	waitForDeadline := func(args mock.Arguments) {
		<-args.Get(0).(context.Context).Done()
	}

	t.Run("in the model", func(t *testing.T) {
		t.Parallel()

		s, model, session, h := newAssistantService(t)
		s.assistantTimeout = 50 * time.Millisecond
		expectSession(session, toolList(allowedTools...))
		model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
		session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count"), nil).Once()
		model.On("New", mock.Anything, messagesLen(3)).Run(waitForDeadline).Return(nil, context.DeadlineExceeded).Once()

		res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

		assert.Equal(t, "I ran out of time.", res.Message)
		assert.Nil(t, res.Panel)
		assert.Equal(t, []assistantStep{{Tool: "pmm_list_metrics", OK: true, Summary: "pg_stat_activity_count"}}, res.Steps)
	})

	t.Run("in a tool", func(t *testing.T) {
		t.Parallel()

		s, model, session, h := newAssistantService(t)
		s.assistantTimeout = 50 * time.Millisecond
		expectSession(session, toolList(allowedTools...))
		model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
		session.On("CallTool", mock.Anything, listMetricsCall).Run(waitForDeadline).Return(nil, context.DeadlineExceeded).Once()

		res := decodeAssistant(t, postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`))

		assert.Equal(t, "I ran out of time.", res.Message)
		assert.Nil(t, res.Panel)
		assert.Equal(t, []assistantStep{{Tool: "pmm_list_metrics", OK: false, Summary: "context deadline exceeded"}}, res.Steps)
	})
}

func TestAssistantRefusal(t *testing.T) {
	t.Parallel()

	s, model, session, h := newAssistantService(t)
	expectSession(session, toolList(allowedTools...))
	model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_refusal.json"), nil).Once()

	rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"message": "The model declined this request.", "steps": []}`, rec.Body.String())
}

func TestAssistantFailures(t *testing.T) {
	t.Parallel()

	t.Run("connect", func(t *testing.T) {
		t.Parallel()

		s, _, _, h := newAssistantService(t)
		s.connect = func(context.Context, http.Header) (toolSession, error) { return nil, errors.New("refused") }

		rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The Home request failed."}`, rec.Body.String())
	})

	t.Run("list tools", func(t *testing.T) {
		t.Parallel()

		s, _, session, h := newAssistantService(t)
		session.On("ListTools", mock.Anything, (*mcp.ListToolsParams)(nil)).Return(nil, errors.New("closed")).Once()
		session.On("Close").Return(nil).Once()

		rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The Home request failed."}`, rec.Body.String())
	})

	t.Run("model", func(t *testing.T) {
		t.Parallel()

		s, model, session, h := newAssistantService(t)
		expectSession(session, toolList(allowedTools...))
		model.On("New", mock.Anything, messagesLen(1)).Return(nil, errUpstream).Once()

		rec := postAssistant(t, s, h, `{"prompt":"`+assistantPrompt+`"}`)

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The model request failed."}`, rec.Body.String())
	})
}

func TestAssistantNoModel(t *testing.T) {
	t.Parallel()

	s := New(Params{Grafana: newMockGrafanaAPI(t), MCP: newMockPmmMCP(t), L: logrus.NewEntry(logrus.New())})

	rec := postAssistant(t, s, http.Header{}, `{"prompt":"`+assistantPrompt+`"}`)

	assert.Equal(t, http.StatusNotImplemented, rec.Code)
	assert.JSONEq(t, `{"error": "no model configured"}`, rec.Body.String())
}

func TestAssistantStatus(t *testing.T) {
	t.Parallel()

	getStatus := func(t *testing.T, s *Service) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/home/assistant", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	t.Run("model", func(t *testing.T) {
		t.Parallel()

		s, _, _, _ := newAssistantService(t)

		rec := getStatus(t, s)

		assert.Equal(t, http.StatusNoContent, rec.Code)
		assert.Empty(t, rec.Body.String())
	})

	t.Run("no model", func(t *testing.T) {
		t.Parallel()

		s := New(Params{Grafana: newMockGrafanaAPI(t), MCP: newMockPmmMCP(t), L: logrus.NewEntry(logrus.New())})

		rec := getStatus(t, s)

		assert.Equal(t, http.StatusNotImplemented, rec.Code)
		assert.JSONEq(t, `{"error": "no model configured"}`, rec.Body.String())
	})
}

func TestAssistantMCPDisabled(t *testing.T) {
	t.Parallel()

	for name, enabled := range map[string]func() bool{
		"off":       func() bool { return false },
		"not wired": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := New(Params{Model: newMockModelAPI(t), MCPEnabled: enabled, L: logrus.NewEntry(logrus.New())})
			s.connect = func(context.Context, http.Header) (toolSession, error) {
				t.Error("the assistant connected to a disabled MCP endpoint")
				return nil, errors.New("disabled")
			}

			rec := postAssistant(t, s, http.Header{}, `{"prompt":"`+assistantPrompt+`"}`)

			assert.Equal(t, http.StatusNotImplemented, rec.Code)
			assert.JSONEq(t, `{"error": "Enable MCP in PMM Settings to create panels from a prompt."}`, rec.Body.String())
		})
	}
}

func TestAssistantRejectsEmptyPrompt(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"empty":        `{"prompt":""}`,
		"blank":        `{"prompt":"   "}`,
		"too long":     `{"prompt":"` + strings.Repeat("é", 1001) + `"}`,
		"invalid JSON": `{"prompt":`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _, _, h := newAssistantService(t)

			rec := postAssistant(t, s, h, body)

			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestStepSummary(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "short", stepSummary("short"))
	assert.Equal(t, strings.Repeat("é", 120), stepSummary(strings.Repeat("é", 130)))
}

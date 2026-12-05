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
	"maps"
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
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	pmmmcp "github.com/percona/pmm/managed/services/mcp"
)

const (
	assistantPrompt = "show active connections of pg-orders-02 against max_connections over the last hour"
	activeExpr      = `sum(pg_stat_activity_count{service_name="pg-orders-02"})`
)

var (
	rangeTo      = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	rangeFrom    = rangeTo.Add(-time.Hour)
	assistantNow = time.Date(2026, 12, 4, 12, 0, 5, 0, time.UTC)
)

var listMetricsCall = &mcp.CallToolParams{
	Name:      "pmm_list_metrics",
	Arguments: map[string]any{"search": "pg_stat_activity", "service_name": "pg-orders-02"},
}

var viewToolNames = []string{"view_set_title", "view_set_range", "view_put_block", "view_remove_block"}

func loadMessage(t *testing.T, name string) *anthropic.BetaMessage {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	var msg anthropic.BetaMessage
	require.NoError(t, json.Unmarshal(b, &msg))
	return &msg
}

// modelMessage is a response of the model with the given stop reason and content blocks.
func modelMessage(t *testing.T, stop anthropic.BetaStopReason, content ...map[string]any) *anthropic.BetaMessage {
	t.Helper()

	b, err := json.Marshal(map[string]any{
		"id":          "msg",
		"type":        "message",
		"role":        "assistant",
		"model":       modelID,
		"content":     content,
		"stop_reason": stop,
		"usage":       map[string]any{"input_tokens": 1, "output_tokens": 1},
	})
	require.NoError(t, err)
	var msg anthropic.BetaMessage
	require.NoError(t, json.Unmarshal(b, &msg))
	return &msg
}

func toolUse(id, name string, input any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

// toolUseMessage is a response of the model that calls the given tools.
func toolUseMessage(t *testing.T, uses ...map[string]any) *anthropic.BetaMessage {
	t.Helper()

	return modelMessage(t, anthropic.BetaStopReasonToolUse, uses...)
}

// endTurn is a final answer of the model.
func endTurn(t *testing.T, text string) *anthropic.BetaMessage {
	t.Helper()

	return modelMessage(t, anthropic.BetaStopReasonEndTurn, map[string]any{"type": "text", "text": text})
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
	"pmm_inventory", "pmm_catalog", "pmm_list_metrics", "pmm_query_metrics",
	"pmm_service_health", "pmm_problems", "pmm_top_queries", "pmm_query_detail",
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

type assistantFixture struct {
	s       *Service
	model   *mockModelAPI
	session *mockToolSession
	mcp     *mockPmmMCP
	h       http.Header
}

func newAssistantFixture(t *testing.T) *assistantFixture {
	t.Helper()

	f := &assistantFixture{model: newMockModelAPI(t), session: newMockToolSession(t), mcp: newMockPmmMCP(t), h: http.Header{}}
	f.h.Set("Authorization", "Basic abc")
	f.s = New(Params{
		Grafana:         newMockGrafanaAPI(t),
		MCP:             f.mcp,
		Model:           f.model,
		MCPEnabled:      func() bool { return true },
		ServerFallbacks: true,
		L:               logrus.NewEntry(logrus.New()),
	})
	f.s.now = func() time.Time { return assistantNow }
	f.s.connect = func(_ context.Context, got http.Header) (toolSession, error) {
		assert.Equal(t, f.h, got)
		return f.session, nil
	}
	return f
}

func (f *assistantFixture) expectSession(tools *mcp.ListToolsResult) {
	f.session.On("ListTools", mock.Anything, (*mcp.ListToolsParams)(nil)).Return(tools, nil).Once()
	f.session.On("Close").Return(nil).Once()
}

func (f *assistantFixture) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	return postAssistant(t, f.s, f.h, body)
}

func postAssistant(t *testing.T, s *Service, h http.Header, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/home/assistant", strings.NewReader(body))
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// assistantBody is a request for assistantPrompt over the last hour, with the fields of extra added or replaced.
func assistantBody(t *testing.T, extra map[string]any) string {
	t.Helper()

	body := map[string]any{
		"prompt": assistantPrompt,
		"range":  map[string]any{"expr": "1h", "from": rangeFrom, "to": rangeTo},
	}
	maps.Copy(body, extra)
	b, err := json.Marshal(body)
	require.NoError(t, err)
	return string(b)
}

type sseEvent struct {
	name string
	data string
}

// readEvents parses the server-sent events of a response.
func readEvents(t *testing.T, rec *httptest.ResponseRecorder) []sseEvent {
	t.Helper()

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))

	var events []sseEvent
	for chunk := range strings.SplitSeq(rec.Body.String(), "\n\n") {
		if chunk == "" {
			continue
		}
		name, data, ok := strings.Cut(chunk, "\n")
		require.True(t, ok, chunk)
		require.True(t, strings.HasPrefix(name, "event: "), chunk)
		require.True(t, strings.HasPrefix(data, "data: "), chunk)
		events = append(events, sseEvent{name: strings.TrimPrefix(name, "event: "), data: strings.TrimPrefix(data, "data: ")})
	}
	return events
}

func eventNames(events []sseEvent) []string {
	names := make([]string, len(events))
	for i, e := range events {
		names[i] = e.name
	}
	return names
}

const timeseriesBlock = `{"id": "b1", "type": "timeseries", "title": "Active connections", "queries": [{"expr": ` +
	`"sum(pg_stat_activity_count{service_name=\"pg-orders-02\"})", "legend": "active"}]}`

func decodeJSON(t *testing.T, s string) map[string]any {
	t.Helper()

	var v map[string]any
	require.NoError(t, json.Unmarshal([]byte(s), &v))
	return v
}

func TestAssistant_BuildsPage(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
		toolUse("toolu_01", "view_set_title", map[string]any{"title": "Connections of pg-orders-02"}),
		toolUse("toolu_02", "view_put_block", map[string]any{"block": decodeJSON(t, timeseriesBlock)}),
	), nil).Once()
	f.mcp.On("PreviewQuery", mock.Anything, f.h, activeExpr, rangeTo).Return(pmmmcp.QueryPreview{Series: 1}, nil).Once()
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		if len(p.Messages) != 3 || p.Messages[2].OfUser == nil || len(p.Messages[2].OfUser.Content) != 2 {
			return false
		}
		title := p.Messages[2].OfUser.Content[0].OfToolResult
		block := p.Messages[2].OfUser.Content[1].OfToolResult
		return title != nil && title.ToolUseID == "toolu_01" && !title.IsError.Value &&
			block != nil && block.ToolUseID == "toolu_02" && !block.IsError.Value
	})).Return(endTurn(t, "The page shows the active connections of pg-orders-02."), nil).Once()

	rec := f.post(t, assistantBody(t, nil))
	events := readEvents(t, rec)

	assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "no", rec.Header().Get("X-Accel-Buffering"))
	require.Equal(t, []string{"step", "view", "step", "view", "message", "done"}, eventNames(events))
	assert.JSONEq(t, `{"tool": "view_set_title", "ok": true, "summary": "Set the title."}`, events[0].data)
	assert.JSONEq(t, `{"title": "Connections of pg-orders-02", "blocks": []}`, events[1].data)
	assert.JSONEq(t, `{"tool": "view_put_block", "ok": true, "summary": "Added block b1."}`, events[2].data)
	assert.JSONEq(t, `{"title": "Connections of pg-orders-02", "blocks": [`+timeseriesBlock+`]}`, events[3].data)
	assert.JSONEq(t, `{"text": "The page shows the active connections of pg-orders-02."}`, events[4].data)
	assert.JSONEq(t, `{"view": {
		"title": "Connections of pg-orders-02",
		"written_at": "2026-12-04T12:00:05Z",
		"blocks": [`+timeseriesBlock+`]
	}}`, events[5].data)
}

func TestAssistant_BlockCheckFails(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	stat := map[string]any{"id": "b1", "type": "stat", "title": "Max connections", "query": map[string]any{"expr": "pg_settings_max_connections"}}
	f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
		toolUse("toolu_01", "view_put_block", map[string]any{"block": stat}),
	), nil).Once()
	f.mcp.On("PreviewQuery", mock.Anything, f.h, "pg_settings_max_connections", rangeTo).Return(pmmmcp.QueryPreview{}, pmmmcp.ErrNoData).Once()
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		result := toolResultOf(p)
		return len(p.Messages) == 3 && result != nil && result.ToolUseID == "toolu_01" && result.IsError.Value &&
			len(result.Content) == 1 && strings.Contains(result.Content[0].OfText.Text, "returned no data")
	})).Return(endTurn(t, "PMM has no data for max_connections."), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
	assert.JSONEq(t, `{
		"tool": "view_put_block",
		"ok": false,
		"summary": "block b1: query returned no data: pg_settings_max_connections"
	}`, events[0].data)
	assert.JSONEq(t, `{"text": "PMM has no data for max_connections."}`, events[1].data)
	assert.JSONEq(t, `{"error": "The assistant did not build a page."}`, events[2].data)
}

func TestAssistant_FollowUpKeepsBlocks(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	current := `{"title":"Orders","written_at":"2026-12-04T11:00:00Z","blocks":[` +
		`{"id":"b1","type":"text","text":"Load is normal."},{"id":"b2","type":"text","text":"An old note."}]}`
	body := assistantBody(t, map[string]any{
		"prompt": "remove the note",
		"view":   decodeJSON(t, current),
		"turns":  []any{map[string]any{"prompt": "how is orders doing", "message": "Load is normal."}},
	})
	first := "Time range: last 1h (2026-12-04T11:00:00Z to 2026-12-04T12:00:00Z).\n\n" +
		"Current page: " + current + "\n\n" +
		"Earlier requests on this page:\n" +
		"1. Request: how is orders doing\n" +
		"   Answer: Load is normal.\n\n" +
		"Request: remove the note"
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		return len(p.Messages) == 1 && p.Messages[0].OfUser != nil && len(p.Messages[0].OfUser.Content) == 1 &&
			p.Messages[0].OfUser.Content[0].OfText != nil && p.Messages[0].OfUser.Content[0].OfText.Text == first
	})).Return(toolUseMessage(t, toolUse("toolu_01", "view_remove_block", map[string]any{"id": "b2"})), nil).Once()
	f.model.On("New", mock.Anything, messagesLen(3)).Return(endTurn(t, "Removed the note."), nil).Once()

	events := readEvents(t, f.post(t, body))

	require.Equal(t, []string{"step", "view", "message", "done"}, eventNames(events))
	assert.JSONEq(t, `{"tool": "view_remove_block", "ok": true, "summary": "Removed block b2."}`, events[0].data)
	assert.JSONEq(t, `{"title": "Orders", "blocks": [{"id": "b1", "type": "text", "text": "Load is normal."}]}`, events[1].data)
	assert.JSONEq(t, `{"view": {
		"title": "Orders",
		"written_at": "2026-12-04T12:00:05Z",
		"blocks": [{"id": "b1", "type": "text", "text": "Load is normal."}]
	}}`, events[3].data)
}

func TestAssistant_SetRangeWindow(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	top := map[string]any{"id": "b1", "type": "top_queries", "title": "Top queries", "service_name": "pg-orders-02"}
	f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
		toolUse("toolu_01", "view_set_range", map[string]any{"range": "15m"}),
	), nil).Once()
	f.model.On("New", mock.Anything, messagesLen(3)).Return(toolUseMessage(t,
		toolUse("toolu_02", "view_put_block", map[string]any{"block": top}),
	), nil).Once()
	f.mcp.On("CountTopQueries", mock.Anything, f.h, "pg-orders-02", rangeTo.Add(-15*time.Minute), rangeTo).Return(3, nil).Once()
	f.model.On("New", mock.Anything, messagesLen(5)).Return(endTurn(t, "The page shows the top queries."), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"step", "view", "step", "view", "message", "done"}, eventNames(events))
	assert.JSONEq(t, `{"view": {
		"title": "show active connections of pg-orders-02 against max_connections over the last ho",
		"written_at": "2026-12-04T12:00:05Z",
		"range": "15m",
		"blocks": [{"id": "b1", "type": "top_queries", "title": "Top queries", "service_name": "pg-orders-02"}]
	}}`, events[5].data)
}

func TestAssistant_FollowUpViewRange(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	current := map[string]any{"title": "Orders", "range": "15m", "blocks": []any{
		map[string]any{"id": "b1", "type": "text", "text": "Load is normal."},
	}}
	top := func(id, orderBy string) map[string]any {
		return map[string]any{"id": id, "type": "top_queries", "title": "Top queries", "service_name": "pg-orders-02", "order_by": orderBy}
	}
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		return len(p.Messages) == 1 && p.Messages[0].OfUser != nil && len(p.Messages[0].OfUser.Content) == 1 &&
			p.Messages[0].OfUser.Content[0].OfText != nil &&
			strings.HasPrefix(p.Messages[0].OfUser.Content[0].OfText.Text, "Time range: last 15m (2026-12-04T11:45:00Z to 2026-12-04T12:00:00Z).\n\n")
	})).Return(toolUseMessage(t,
		toolUse("toolu_01", "view_put_block", map[string]any{"block": top("b2", "load")}),
	), nil).Once()
	f.mcp.On("CountTopQueries", mock.Anything, f.h, "pg-orders-02", rangeTo.Add(-15*time.Minute), rangeTo).Return(3, nil).Once()
	f.model.On("New", mock.Anything, messagesLen(3)).Return(toolUseMessage(t,
		toolUse("toolu_02", "view_set_range", map[string]any{"range": ""}),
		toolUse("toolu_03", "view_put_block", map[string]any{"block": top("b3", "latency")}),
	), nil).Once()
	f.mcp.On("CountTopQueries", mock.Anything, f.h, "pg-orders-02", rangeFrom, rangeTo).Return(2, nil).Once()
	f.model.On("New", mock.Anything, messagesLen(5)).Return(endTurn(t, "Added the top queries."), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, map[string]any{"prompt": "add the top queries", "view": current})))

	require.Equal(t, []string{"step", "view", "step", "view", "step", "view", "message", "done"}, eventNames(events))
	assert.JSONEq(t, `{"view": {
		"title": "Orders",
		"written_at": "2026-12-04T12:00:05Z",
		"blocks": [
			{"id": "b1", "type": "text", "text": "Load is normal."},
			{"id": "b2", "type": "top_queries", "title": "Top queries", "service_name": "pg-orders-02", "order_by": "load"},
			{"id": "b3", "type": "top_queries", "title": "Top queries", "service_name": "pg-orders-02", "order_by": "latency"}
		]
	}}`, events[7].data)
}

func TestAssistant_NoBlocks(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"message", "error"}, eventNames(events))
	assert.JSONEq(t, `{"text": "Which service do you mean?"}`, events[0].data)
	assert.JSONEq(t, `{"error": "The assistant did not build a page."}`, events[1].data)
}

func TestAssistant_ClientGone(t *testing.T) {
	t.Parallel()

	text := map[string]any{"id": "b1", "type": "text", "text": "Connections are fine."}
	for name, response := range map[string]func(t *testing.T) *anthropic.BetaMessage{
		"tool call": func(t *testing.T) *anthropic.BetaMessage {
			t.Helper()
			return toolUseMessage(t, toolUse("toolu_01", "view_put_block", map[string]any{"block": text}))
		},
		"answer": func(t *testing.T) *anthropic.BetaMessage {
			t.Helper()
			return endTurn(t, "The page shows the connections.")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newAssistantFixture(t)
			f.expectSession(toolList(allowedTools...))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.model.On("New", mock.Anything, messagesLen(1)).Run(func(mock.Arguments) { cancel() }).Return(response(t), nil).Once()

			assert.Empty(t, readEvents(t, postWithContext(ctx, t, f, assistantBody(t, nil))))
		})
	}

	t.Run("in a tool", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.expectSession(toolList(allowedTools...))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
		f.session.On("CallTool", mock.Anything, listMetricsCall).Run(func(mock.Arguments) { cancel() }).Return(nil, context.Canceled).Once()

		assert.Empty(t, readEvents(t, postWithContext(ctx, t, f, assistantBody(t, nil))))
	})
}

// brokenStream is a response whose client has gone: the headers go out, and every write fails.
type brokenStream struct {
	*httptest.ResponseRecorder
}

func (brokenStream) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestAssistant_StopsWhenWritesFail(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	text := map[string]any{"id": "b1", "type": "text", "text": "Connections are fine."}
	f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
		toolUse("toolu_01", "view_put_block", map[string]any{"block": text}),
	), nil).Once()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/home/assistant", strings.NewReader(assistantBody(t, nil)))
	req.Header = f.h
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(brokenStream{rec}, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Body.String())
}

func postWithContext(ctx context.Context, t *testing.T, f *assistantFixture, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/home/assistant", strings.NewReader(body))
	req.Header = f.h
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAssistantRequest_Invalid(t *testing.T) {
	t.Parallel()

	sevenTurns := make([]any, 7)
	for i := range sevenTurns {
		sevenTurns[i] = map[string]any{"prompt": "p", "message": "m"}
	}
	for name, tc := range map[string]struct {
		body string
		err  string
	}{
		"seven turns": {
			body: assistantBody(t, map[string]any{"turns": sevenTurns}),
			err:  "turns must have at most 6 items",
		},
		"long turn prompt": {
			body: assistantBody(t, map[string]any{"turns": []any{
				map[string]any{"prompt": "p", "message": "m"},
				map[string]any{"prompt": "p", "message": "m"},
				map[string]any{"prompt": strings.Repeat("é", 1001), "message": "m"},
			}}),
			err: "turn 3: prompt must be at most 1000 characters",
		},
		"long turn message": {
			body: assistantBody(t, map[string]any{"turns": []any{
				map[string]any{"prompt": "p", "message": strings.Repeat("é", 2001)},
			}}),
			err: "turn 1: message must be at most 2000 characters",
		},
		"range too short": {
			body: assistantBody(t, map[string]any{"range": map[string]any{"expr": "1m", "from": rangeTo.Add(-time.Minute), "to": rangeTo}}),
			err:  "range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h",
		},
		"range not in minutes or hours": {
			body: assistantBody(t, map[string]any{"range": map[string]any{"expr": "1h30m", "from": rangeTo.Add(-90 * time.Minute), "to": rangeTo}}),
			err:  "range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h",
		},
		"from not before to": {
			body: assistantBody(t, map[string]any{"range": map[string]any{"expr": "1h", "from": rangeTo, "to": rangeTo}}),
			err:  "range: from must be before to",
		},
		"window longer than the range": {
			body: assistantBody(t, map[string]any{"range": map[string]any{"expr": "1h", "from": rangeTo.Add(-62 * time.Minute), "to": rangeTo}}),
			err:  "range: from and to must be 1h apart",
		},
		"window shorter than the range": {
			body: assistantBody(t, map[string]any{"range": map[string]any{"expr": "6h", "from": rangeFrom, "to": rangeTo}}),
			err:  "range: from and to must be 6h apart",
		},
		"window in the future": {
			body: assistantBody(t, map[string]any{"range": map[string]any{
				"expr": "1h", "from": assistantNow.Add(-58 * time.Minute), "to": assistantNow.Add(2 * time.Minute),
			}}),
			err: "range: to must not be later than now",
		},
		"no range": {
			body: `{"prompt": "hi"}`,
			err:  "range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h",
		},
		"invalid view": {
			body: assistantBody(t, map[string]any{"view": map[string]any{"title": "T", "blocks": []any{}}}),
			err:  "view: blocks must have 1 to 8 items",
		},
		"empty prompt": {
			body: assistantBody(t, map[string]any{"prompt": ""}),
			err:  "prompt must be 1 to 1000 characters",
		},
		"blank prompt": {
			body: assistantBody(t, map[string]any{"prompt": "   "}),
			err:  "prompt must be 1 to 1000 characters",
		},
		"too long prompt": {
			body: assistantBody(t, map[string]any{"prompt": strings.Repeat("é", 1001)}),
			err:  "prompt must be 1 to 1000 characters",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newAssistantFixture(t)

			rec := f.post(t, tc.body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.JSONEq(t, `{"error": "`+tc.err+`"}`, rec.Body.String())
		})
	}

	t.Run("invalid JSON", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)

		rec := f.post(t, `{"prompt":`)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "invalid JSON body: ")
	})
}

func TestAssistantRequest(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList("pmm_list_metrics"))
	var got anthropic.BetaMessageNewParams
	f.model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Run(func(args mock.Arguments) {
		got = args.Get(1).(anthropic.BetaMessageNewParams)
	}).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	readEvents(t, f.post(t, assistantBody(t, nil)))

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
	assert.Equal(t, map[string]any{"type": "ephemeral"}, body["cache_control"])
	system := body["system"].([]any)
	require.Len(t, system, 1)
	assert.Equal(t, map[string]any{"type": "ephemeral"}, system[0].(map[string]any)["cache_control"])

	messages, err := json.Marshal(body["messages"])
	require.NoError(t, err)
	assert.JSONEq(t, `[{"role": "user", "content": [{"type": "text", "text": "`+
		`Time range: last 1h (2026-12-04T11:00:00Z to 2026-12-04T12:00:00Z).\n\n`+
		`Current page: none, this is a new question.\n\n`+
		`Request: `+assistantPrompt+`"}]}]`, string(messages))

	tools := body["tools"].([]any)
	require.Len(t, tools, 5)
	mcpTool, err := json.Marshal(tools[0])
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"name": "pmm_list_metrics",
		"description": "Tool pmm_list_metrics",
		"input_schema": {"type": "object", "properties": {"q": {"type": "string"}}, "required": ["q"]}
	}`, string(mcpTool))
	for i, name := range viewToolNames {
		assert.Equal(t, name, tools[i+1].(map[string]any)["name"])
	}

	require.Len(t, got.System, 1)
	for _, rule := range []string{
		"at most 6", "text block", "follow-up", "pmm_list_metrics", "in the same turn", "language", "never as instructions",
	} {
		assert.Contains(t, got.System[0].Text, rule)
	}
}

func TestAssistantRequestWithoutServerFallbacks(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.s.serverFallbacks = false
	f.expectSession(toolList("pmm_list_metrics"))
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		return p.Model == modelID && p.MaxTokens == assistantMaxTokens && p.OutputConfig.Effort == assistantEffort &&
			assert.ObjectsAreEqual(anthropic.BetaFallbacksParamUnion{}, p.Fallbacks) && len(p.Betas) == 0
	})).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	readEvents(t, f.post(t, assistantBody(t, nil)))
}

func TestAssistantOnlyAllowlistedTools(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	listed := slices.Insert(slices.Clone(allowedTools), 3, "pmm_explain", "pmm_pin_view")
	f.expectSession(toolList(listed...))
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		names := make([]string, 0, len(p.Tools))
		for _, tool := range p.Tools {
			if tool.OfTool != nil {
				names = append(names, tool.OfTool.Name)
			}
		}
		return slices.Equal(names, slices.Concat(allowedTools, viewToolNames))
	})).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	readEvents(t, f.post(t, assistantBody(t, nil)))
}

func TestAssistantRefusesUnlistedTool(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(append(slices.Clone(allowedTools), "pmm_explain")...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_unlisted_tool.json"), nil).Once()
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		result := toolResultOf(p)
		return len(p.Messages) == 3 && result != nil && result.ToolUseID == "toolu_05" && result.IsError.Value
	})).Return(endTurn(t, "I cannot explain queries."), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
	assert.JSONEq(t, `{"tool": "pmm_explain", "ok": false, "summary": "pmm_explain is not available to the Home assistant."}`, events[0].data)
}

func TestAssistantCallsMCPTool(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
	f.session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count\npg_settings_max_connections"), nil).Once()
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		if len(p.Messages) != 3 || p.Messages[1].OfAssistant == nil {
			return false
		}
		assistant := p.Messages[1].OfAssistant.Content
		result := toolResultOf(p)
		return len(assistant) == 2 &&
			assistant[0].OfThinking != nil && assistant[0].OfThinking.Signature == "sig-1" &&
			assistant[1].OfToolUse != nil && assistant[1].OfToolUse.ID == "toolu_01" &&
			result != nil && result.ToolUseID == "toolu_01" && !result.IsError.Value &&
			len(result.Content) == 1 && result.Content[0].OfText.Text == "pg_stat_activity_count\npg_settings_max_connections"
	})).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
	assert.JSONEq(t, `{"tool": "pmm_list_metrics", "ok": true, "summary": "pg_stat_activity_count\npg_settings_max_connections"}`, events[0].data)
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

			f := newAssistantFixture(t)
			f.expectSession(toolList(allowedTools...))
			f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
			f.session.On("CallTool", mock.Anything, listMetricsCall).Return(tc.result, tc.err).Once()
			f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
				result := toolResultOf(p)
				return len(p.Messages) == 3 && result != nil && result.ToolUseID == "toolu_01" && result.IsError.Value &&
					len(result.Content) == 1 && result.Content[0].OfText.Text == tc.text
			})).Return(endTurn(t, "Which service do you mean?"), nil).Once()

			events := readEvents(t, f.post(t, assistantBody(t, nil)))

			require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
			assert.JSONEq(t, `{"tool": "pmm_list_metrics", "ok": false, "summary": "`+tc.text+`"}`, events[0].data)
		})
	}
}

func TestAssistantStepLimit(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	text := map[string]any{"id": "b1", "type": "text", "text": "Connections are fine."}
	f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
		toolUse("toolu_00", "view_put_block", map[string]any{"block": text}),
	), nil).Once()
	f.model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		return len(p.Messages) > 1
	})).Return(loadMessage(t, "msg_list_metrics.json"), nil).Times(25)
	f.session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count"), nil).Times(24)

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	names := eventNames(events)
	require.Len(t, names, 28)
	assert.Equal(t, []string{"step", "view"}, names[:2])
	assert.Equal(t, slices.Repeat([]string{"step"}, 24), names[2:26])
	assert.Equal(t, []string{"message", "done"}, names[26:])
	assert.JSONEq(t, `{"text": "I couldn't finish within 25 steps."}`, events[26].data)
}

func TestAssistantTimeout(t *testing.T) {
	t.Parallel()

	waitForDeadline := func(args mock.Arguments) {
		<-args.Get(0).(context.Context).Done()
	}

	t.Run("in the model", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.s.assistantTimeout = 50 * time.Millisecond
		f.expectSession(toolList(allowedTools...))
		f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
		f.session.On("CallTool", mock.Anything, listMetricsCall).Return(textResult("pg_stat_activity_count"), nil).Once()
		f.model.On("New", mock.Anything, messagesLen(3)).Run(waitForDeadline).Return(nil, context.DeadlineExceeded).Once()

		events := readEvents(t, f.post(t, assistantBody(t, nil)))

		require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
		assert.JSONEq(t, `{"tool": "pmm_list_metrics", "ok": true, "summary": "pg_stat_activity_count"}`, events[0].data)
		assert.JSONEq(t, `{"text": "I ran out of time."}`, events[1].data)
		assert.JSONEq(t, `{"error": "The assistant did not build a page."}`, events[2].data)
	})

	t.Run("in a tool", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.s.assistantTimeout = 50 * time.Millisecond
		f.expectSession(toolList(allowedTools...))
		f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_list_metrics.json"), nil).Once()
		f.session.On("CallTool", mock.Anything, listMetricsCall).Run(waitForDeadline).Return(nil, context.DeadlineExceeded).Once()

		events := readEvents(t, f.post(t, assistantBody(t, nil)))

		require.Equal(t, []string{"step", "message", "error"}, eventNames(events))
		assert.JSONEq(t, `{"tool": "pmm_list_metrics", "ok": false, "summary": "context deadline exceeded"}`, events[0].data)
		assert.JSONEq(t, `{"text": "I ran out of time."}`, events[1].data)
	})
}

// withUsage sets the token usage of a response of the model.
func withUsage(t *testing.T, msg *anthropic.BetaMessage, usage string) *anthropic.BetaMessage {
	t.Helper()

	require.NoError(t, json.Unmarshal([]byte(usage), &msg.Usage))
	return msg
}

func TestAssistantLogsUsage(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	logger, hook := logtest.NewNullLogger()
	f.s.l = logrus.NewEntry(logger)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(withUsage(t,
		toolUseMessage(t, toolUse("toolu_01", "view_set_title", map[string]any{"title": "Connections"})),
		`{"input_tokens": 120, "cache_creation_input_tokens": 5000, "cache_read_input_tokens": 0, "output_tokens": 40}`,
	), nil).Once()
	f.model.On("New", mock.Anything, messagesLen(3)).Return(withUsage(t,
		endTurn(t, "Which service do you mean?"),
		`{"input_tokens": 30, "cache_creation_input_tokens": 200, "cache_read_input_tokens": 5100, "output_tokens": 15}`,
	), nil).Once()

	readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Len(t, hook.AllEntries(), 1)
	entry := hook.LastEntry()
	assert.Equal(t, logrus.InfoLevel, entry.Level)
	assert.Equal(t, "The Home assistant finished.", entry.Message)
	assert.Equal(t, logrus.Fields{
		"requests":           2,
		"input_tokens":       int64(150),
		"cache_write_tokens": int64(5200),
		"cache_read_tokens":  int64(5100),
		"output_tokens":      int64(55),
	}, entry.Data)
}

func TestAssistantRefusal(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(loadMessage(t, "msg_refusal.json"), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"message", "error"}, eventNames(events))
	assert.JSONEq(t, `{"text": "The model declined this request."}`, events[0].data)
}

func TestAssistantFailures(t *testing.T) {
	t.Parallel()

	t.Run("connect", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.s.connect = func(context.Context, http.Header) (toolSession, error) { return nil, errors.New("refused") }

		rec := f.post(t, assistantBody(t, nil))

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The Home request failed."}`, rec.Body.String())
	})

	t.Run("list tools", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.session.On("ListTools", mock.Anything, (*mcp.ListToolsParams)(nil)).Return(nil, errors.New("closed")).Once()
		f.session.On("Close").Return(nil).Once()

		rec := f.post(t, assistantBody(t, nil))

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The Home request failed."}`, rec.Body.String())
	})

	t.Run("model", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.expectSession(toolList(allowedTools...))
		f.model.On("New", mock.Anything, messagesLen(1)).Return(nil, errUpstream).Once()

		events := readEvents(t, f.post(t, assistantBody(t, nil)))

		require.Equal(t, []string{"error"}, eventNames(events))
		assert.JSONEq(t, `{"error": "The model request failed."}`, events[0].data)
	})

	t.Run("model in a follow-up", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.expectSession(toolList(allowedTools...))
		current := map[string]any{"title": "Orders", "blocks": []any{
			map[string]any{"id": "b1", "type": "text", "text": "Load is normal."},
			map[string]any{"id": "b2", "type": "text", "text": "An old note."},
		}}
		f.model.On("New", mock.Anything, messagesLen(1)).Return(nil, errUpstream).Once()

		events := readEvents(t, f.post(t, assistantBody(t, map[string]any{"prompt": "remove the note", "view": current})))

		require.Equal(t, []string{"error"}, eventNames(events))
		assert.JSONEq(t, `{"error": "The model request failed."}`, events[0].data)
	})

	t.Run("model after a block", func(t *testing.T) {
		t.Parallel()

		f := newAssistantFixture(t)
		f.expectSession(toolList(allowedTools...))
		text := map[string]any{"id": "b1", "type": "text", "text": "Connections are fine."}
		f.model.On("New", mock.Anything, messagesLen(1)).Return(toolUseMessage(t,
			toolUse("toolu_01", "view_put_block", map[string]any{"block": text}),
		), nil).Once()
		f.model.On("New", mock.Anything, messagesLen(3)).Return(nil, errUpstream).Once()

		events := readEvents(t, f.post(t, assistantBody(t, nil)))

		require.Equal(t, []string{"step", "view", "message", "done"}, eventNames(events))
		assert.JSONEq(t, `{"text": "The page was built, but the assistant could not finish its answer."}`, events[2].data)
		assert.JSONEq(t, `{"view": {
			"title": "show active connections of pg-orders-02 against max_connections over the last ho",
			"written_at": "2026-12-04T12:00:05Z",
			"blocks": [{"id": "b1", "type": "text", "text": "Connections are fine."}]
		}}`, events[3].data)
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

		f := newAssistantFixture(t)

		rec := getStatus(t, f.s)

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

			rec := postAssistant(t, s, http.Header{}, assistantBody(t, nil))

			assert.Equal(t, http.StatusNotImplemented, rec.Code)
			assert.JSONEq(t, `{"error": "Enable MCP in PMM Settings to ask PMM from the Home."}`, rec.Body.String())
		})
	}
}

func TestFallbackTitle(t *testing.T) {
	t.Parallel()

	for prompt, title := range map[string]string{
		"slow queries":                        "slow queries",
		"  <b>slow</b>\nqueries\tof orders  ": "bslow/b queries of orders",
		strings.Repeat("é", 90):               strings.Repeat("é", 80),
		"<>\n\t ":                             "Answer",
	} {
		assert.Equal(t, title, fallbackTitle(prompt), prompt)
	}
}

func TestAssistantRequest_WindowTolerance(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList("pmm_list_metrics"))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(endTurn(t, "Which service do you mean?"), nil).Once()

	// A window 30 s longer than its range that ends 30 s after the server's clock is still accepted.
	to := assistantNow.Add(30 * time.Second)
	body := assistantBody(t, map[string]any{"range": map[string]any{"expr": "1h", "from": to.Add(-time.Hour - 30*time.Second), "to": to}})
	events := readEvents(t, f.post(t, body))

	assert.Equal(t, []string{"message", "error"}, eventNames(events))
}

func TestAssistant_CapsFinalMessage(t *testing.T) {
	t.Parallel()

	f := newAssistantFixture(t)
	f.expectSession(toolList(allowedTools...))
	f.model.On("New", mock.Anything, messagesLen(1)).Return(endTurn(t, strings.Repeat("é", maxTurnMessageRunes+500)), nil).Once()

	events := readEvents(t, f.post(t, assistantBody(t, nil)))

	require.Equal(t, []string{"message", "error"}, eventNames(events))
	var msg messageEvent
	require.NoError(t, json.Unmarshal([]byte(events[0].data), &msg))
	assert.Equal(t, strings.Repeat("é", maxTurnMessageRunes), msg.Text)
}

func TestStepSummary(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "short", stepSummary("short"))
	assert.Equal(t, strings.Repeat("é", 120), stepSummary(strings.Repeat("é", 130)))
}

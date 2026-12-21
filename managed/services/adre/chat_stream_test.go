// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package adre

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHolmes starts a fake HolmesGPT that answers /api/chat with handler, and returns a client for it with the given limits.
func fakeHolmes(t *testing.T, idle, maxDuration time.Duration, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL)
	c.idle = idle
	c.maxDuration = maxDuration
	return c
}

func sendEvent(w http.ResponseWriter, event, data string) {
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
	w.(http.Flusher).Flush()
}

// waitUntilDone blocks until the client gives up on the request, or 10 s pass.
func waitUntilDone(r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(10 * time.Second):
	}
}

// breakConnection closes the connection without ending the chunked response, as a crashed HolmesGPT would.
func breakConnection(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	conn, _, err := http.NewResponseController(w).Hijack()
	require.NoError(t, err)
	_ = conn.Close()
}

// stopMessage is the message c gives when a chat ends for cause.
func stopMessage(t *testing.T, c *Client, cause error) string {
	t.Helper()
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	err := c.limitError(ctx)
	require.Error(t, err)
	return err.Error()
}

func TestClientChatAnswer(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, r *http.Request) {
		var req ChatRequest
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.True(t, req.Stream)
		assert.Equal(t, "Hi", req.Ask)
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"pmm_list_services"}`)
		sendEvent(w, "tool_calling_result", `{"tool_call_id":"1","name":"pmm_list_services","result":{"data":"x"}}`)
		sendEvent(w, "ai_answer_end", `{"analysis":"Hello!","conversation_history":[{"role":"user","content":"Hi"}],"metadata":{"usage":{"total_tokens":3}}}`)
	})

	resp, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.NoError(t, err)
	assert.Equal(t, "Hello!", resp.Analysis)
	assert.Equal(t, []any{map[string]any{"role": "user", "content": "Hi"}}, resp.ConversationHistory)
	assert.Equal(t, []any{map[string]any{"tool_call_id": "1", "name": "pmm_list_services", "result": map[string]any{"data": "x"}}}, resp.ToolCalls)
	assert.JSONEq(t, `{"usage":{"total_tokens":3}}`, string(resp.Metadata))
}

func TestClientChatHolmesErrorEvent(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "error", `{"msg":"rate limited","description":"try later","error_code":429,"success":false}`)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.EqualError(t, err, "HolmesGPT: rate limited — try later (code 429)")
}

func TestClientChatNoAnswer(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.ErrorIs(t, err, errChatNoAnswer)
}

func TestClientChatPaused(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "approval_required", `{"analysis":"","pending_approvals":[{"tool_call_id":"1","tool_name":"x"}]}`)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.ErrorIs(t, err, errChatPaused)
}

func TestClientChatIdle(t *testing.T) {
	c := fakeHolmes(t, 200*time.Millisecond, 10*time.Second, func(w http.ResponseWriter, r *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
		waitUntilDone(r)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.ErrorIs(t, err, errStreamIdle)
	assert.EqualError(t, err, stopMessage(t, c, errStreamIdle))
}

func TestClientChatTooLong(t *testing.T) {
	c := fakeHolmes(t, 10*time.Second, 300*time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
		for {
			sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.ErrorIs(t, err, errStreamTooLong)
	assert.EqualError(t, err, stopMessage(t, c, errStreamTooLong))
}

func TestClientChatDataResetsIdle(t *testing.T) {
	c := fakeHolmes(t, 200*time.Millisecond, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		for range 12 {
			sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
			time.Sleep(50 * time.Millisecond)
		}
		sendEvent(w, "ai_answer_end", `{"analysis":"done"}`)
	})

	resp, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Analysis)
}

func TestClientChatHTTPError(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.EqualError(t, err, "HolmesGPT /api/chat (stream): 500 Internal Server Error: boom\n")
}

func TestClientChatBrokenConnection(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
		breakConnection(t, w)
	})

	_, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.EqualError(t, err, "The connection to HolmesGPT broke before the answer finished: unexpected EOF")
}

func TestClientChatAnswerBeforeBrokenConnection(t *testing.T) {
	c := fakeHolmes(t, time.Minute, time.Minute, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "ai_answer_end", `{"analysis":"complete"}`)
		breakConnection(t, w)
	})

	resp, err := c.Chat(t.Context(), &ChatRequest{Ask: "Hi"})
	require.NoError(t, err)
	assert.Equal(t, "complete", resp.Analysis)
}

func TestClientLimitMessages(t *testing.T) {
	c := NewClient("http://holmes")

	assert.Equal(t, "HolmesGPT sent nothing for 15 minutes, so the answer was stopped. "+
		"The model may be too slow for this question: try a faster model or a narrower question.", stopMessage(t, c, errStreamIdle))
	assert.Equal(t, "HolmesGPT's answer took longer than 30 minutes and was stopped. Try a narrower question or a faster model.",
		stopMessage(t, c, errStreamTooLong))
}

func TestHolmesErrorTextWithoutMessage(t *testing.T) {
	assert.Equal(t, `{"success":false}`, holmesErrorText([]byte(`{"success":false}`)))
	assert.Equal(t, "rate limited — try later (code 429)", holmesErrorText([]byte(`{"msg":"rate limited","description":"try later","error_code":429}`)))
}

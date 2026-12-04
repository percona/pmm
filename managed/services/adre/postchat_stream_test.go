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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

// runChatStream runs postChatStream against a fake HolmesGPT and returns what the browser received.
// The handlers have no database, so a test that reaches persistence panics.
func runChatStream(t *testing.T, h *Handlers, holmes http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(holmes)
	t.Cleanup(srv.Close)
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/adre/chat", nil)
	h.postChatStream(rec, req, nil, NewClient(srv.URL), &ChatRequest{Ask: "q"}, &models.AdreConversation{ID: 1}, "admin", "q")
	return rec.Body.String()
}

func streamTestHandlers(idle, maxDuration, keepalive time.Duration) *Handlers {
	return &Handlers{
		streams:    NewActiveChatStreams(),
		streamIdle: idle,
		streamMax:  maxDuration,
		keepalive:  keepalive,
		l:          logrus.WithField("component", "test"),
	}
}

// sseErrorEvent is the error event the UI shows, as postChatStream writes it.
func sseErrorEvent(t *testing.T, msg string) string {
	t.Helper()
	data, err := json.Marshal(sseError{Msg: msg})
	require.NoError(t, err)
	return "\nevent: error\ndata: " + string(data) + "\n\n"
}

func writeToolEvent(w http.ResponseWriter, data string) {
	_, _ = fmt.Fprintf(w, "event: start_tool_calling\ndata: %s\n\n", data)
	w.(http.Flusher).Flush()
}

func TestPostChatStreamIdle(t *testing.T) {
	h := streamTestHandlers(300*time.Millisecond, 10*time.Second, 50*time.Millisecond)
	body := runChatStream(t, h, func(w http.ResponseWriter, r *http.Request) {
		writeToolEvent(w, `{"id":"1","tool_name":"pmm_metrics_snapshot"}`)
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})

	assert.Contains(t, body, `"tool_name":"pmm_metrics_snapshot"`)
	assert.Contains(t, body, ": keepalive\n")
	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, h.streamErrorMessage(errStreamIdle, nil))), body)
}

func TestPostChatStreamTooLong(t *testing.T) {
	h := streamTestHandlers(5*time.Second, 300*time.Millisecond, time.Hour)
	body := runChatStream(t, h, func(w http.ResponseWriter, r *http.Request) {
		for {
			writeToolEvent(w, `{"id":"1","tool_name":"x"}`)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	})

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, h.streamErrorMessage(errStreamTooLong, nil))), body)
}

func TestPostChatStreamDataResetsIdle(t *testing.T) {
	h := streamTestHandlers(200*time.Millisecond, 10*time.Second, time.Hour)
	body := runChatStream(t, h, func(w http.ResponseWriter, _ *http.Request) {
		for range 12 {
			writeToolEvent(w, `{"id":"1","tool_name":"x"}`)
			time.Sleep(50 * time.Millisecond)
		}
	})

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, "HolmesGPT ended without an answer. The holmesgpt container log shows why.")), body)
}

func TestPostChatStreamStopIsSilent(t *testing.T) {
	h := streamTestHandlers(10*time.Second, 10*time.Second, time.Hour)
	body := runChatStream(t, h, func(w http.ResponseWriter, r *http.Request) {
		writeToolEvent(w, `{"id":"1","tool_name":"x"}`)
		// Stop while the answer streams, after PMM has the response and the first event.
		time.Sleep(200 * time.Millisecond)
		h.streams.Abort(1)
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})

	assert.Contains(t, body, `"tool_name":"x"`)
	assert.NotContains(t, body, "event: error")
}

func TestPostChatStreamPausedIsSilent(t *testing.T) {
	h := streamTestHandlers(10*time.Second, 10*time.Second, time.Hour)
	body := runChatStream(t, h, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "event: approval_required\ndata: {\"analysis\":\"\",\"pending_approvals\":[{\"tool_call_id\":\"1\",\"tool_name\":\"x\"}]}\n\n")
	})

	assert.Contains(t, body, "event: approval_required")
	assert.NotContains(t, body, "event: error")
}

func TestPostChatStreamNoAnswer(t *testing.T) {
	h := streamTestHandlers(5*time.Second, 10*time.Second, time.Hour)
	body := runChatStream(t, h, func(w http.ResponseWriter, _ *http.Request) {
		writeToolEvent(w, `{"id":"1","tool_name":"x"}`)
	})

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, "HolmesGPT ended without an answer. The holmesgpt container log shows why.")), body)
}

func TestPostChatStreamKeepaliveBetweenLines(t *testing.T) {
	h := streamTestHandlers(5*time.Second, 10*time.Second, time.Millisecond)
	long := `{"x":"` + strings.Repeat("a", 200*1024) + `"}`
	body := runChatStream(t, h, func(w http.ResponseWriter, _ *http.Request) {
		for range 5 {
			writeToolEvent(w, long)
			time.Sleep(5 * time.Millisecond)
		}
	})

	assert.Equal(t, 5, strings.Count(body, "data: "+long+"\n"))
	assert.Contains(t, body, ": keepalive\n")
}

func TestStreamErrorMessage(t *testing.T) {
	h := streamTestHandlers(15*time.Minute, 30*time.Minute, time.Second)

	assert.Equal(t, "HolmesGPT sent nothing for 15 minutes, so the answer was stopped. "+
		"The model may be too slow for this question: try a faster model or a narrower question.", h.streamErrorMessage(errStreamIdle, nil))
	assert.Equal(t, "The answer took longer than 30 minutes and was stopped. Try a narrower question or a faster model.",
		h.streamErrorMessage(errStreamTooLong, nil))
	assert.Equal(t, "The connection to HolmesGPT broke before the answer finished: unexpected EOF",
		h.streamErrorMessage(nil, io.ErrUnexpectedEOF))
}

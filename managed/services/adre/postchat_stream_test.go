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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

// runChatStream runs postChatStream with client and returns what the browser received.
// The handlers have no database, so a test that reaches persistence panics.
func runChatStream(t *testing.T, h *Handlers, client *Client) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/adre/chat", nil)
	h.postChatStream(rec, req, nil, client, &ChatRequest{Ask: "q"}, &models.AdreConversation{ID: 1}, "admin", "q")
	return rec
}

func streamTestHandlers(keepalive time.Duration) *Handlers {
	return &Handlers{
		streams:   NewActiveChatStreams(),
		keepalive: keepalive,
		l:         logrus.WithField("component", "test"),
	}
}

// sseErrorEvent is the error event the UI shows, as postChatStream writes it.
func sseErrorEvent(t *testing.T, msg string) string {
	t.Helper()
	data, err := json.Marshal(sseError{Msg: msg})
	require.NoError(t, err)
	return "\nevent: error\ndata: " + string(data) + "\n\n"
}

func TestPostChatStreamIdle(t *testing.T) {
	h := streamTestHandlers(50 * time.Millisecond)
	c := fakeHolmes(t, 300*time.Millisecond, 10*time.Second, func(w http.ResponseWriter, r *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"pmm_metrics_snapshot"}`)
		waitUntilDone(r)
	})
	body := runChatStream(t, h, c).Body.String()

	assert.Contains(t, body, `"tool_name":"pmm_metrics_snapshot"`)
	assert.Contains(t, body, ": keepalive\n")
	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, stopMessage(t, c, errStreamIdle))), body)
}

func TestPostChatStreamTooLong(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 5*time.Second, 300*time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
		for {
			sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	})
	body := runChatStream(t, h, c).Body.String()

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, stopMessage(t, c, errStreamTooLong))), body)
}

func TestPostChatStreamDataResetsIdle(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 200*time.Millisecond, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		for range 12 {
			sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
			time.Sleep(50 * time.Millisecond)
		}
	})
	body := runChatStream(t, h, c).Body.String()

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, errChatNoAnswer.Error())), body)
}

// expectStoppedAnswer makes h's database expect the stopped answer of conversation 1, with no model or usage.
func expectStoppedAnswer(t *testing.T, h *Handlers) sqlmock.Sqlmock {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	h.db = reform.NewDB(sqlDB, postgresql.Dialect, nil)
	// conversation_id, role, content, tool_name, tool_result_json, model, four token counts, cost, usage event, created_at
	mock.ExpectQuery(`INSERT INTO "adre_messages"`).
		WithArgs(int64(1), "assistant", StoppedAnswer, "", sqlmock.AnyArg(), "",
			nil, nil, nil, nil, nil, nil, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	return mock
}

func TestPostChatStreamStopIsSilent(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	// The stopped turn gets its answer, or the next turn's history would hold an unanswered question.
	mock := expectStoppedAnswer(t, h)
	c := fakeHolmes(t, 10*time.Second, 10*time.Second, func(w http.ResponseWriter, r *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
		// Stop while the answer streams, after PMM has the response and the first event.
		time.Sleep(200 * time.Millisecond)
		h.streams.Abort(1)
		waitUntilDone(r)
	})
	body := runChatStream(t, h, c).Body.String()

	assert.Contains(t, body, `"tool_name":"x"`)
	assert.NotContains(t, body, "event: error")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostChatStreamBrowserLeftSavesStoppedAnswer(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	mock := expectStoppedAnswer(t, h)
	ctx, leave := context.WithCancel(t.Context())
	t.Cleanup(leave)
	c := fakeHolmes(t, 10*time.Second, 10*time.Second, func(w http.ResponseWriter, r *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
		time.Sleep(200 * time.Millisecond)
		// The browser goes away, as a Stop click or a closed tab does.
		leave()
		waitUntilDone(r)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/adre/chat", nil)
	h.postChatStream(rec, req, nil, c, &ChatRequest{Ask: "q", Model: "opus5.5"}, &models.AdreConversation{ID: 1}, "admin", "q")

	assert.NotContains(t, rec.Body.String(), "event: error")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostChatStreamPausedIsSilent(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 10*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "approval_required", `{"analysis":"","pending_approvals":[{"tool_call_id":"1","tool_name":"x"}]}`)
	})
	body := runChatStream(t, h, c).Body.String()

	assert.Contains(t, body, "event: approval_required")
	assert.NotContains(t, body, "event: error")
}

func TestPostChatStreamNoAnswer(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 5*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "start_tool_calling", `{"id":"1","tool_name":"x"}`)
	})
	body := runChatStream(t, h, c).Body.String()

	assert.True(t, strings.HasSuffix(body, sseErrorEvent(t, errChatNoAnswer.Error())), body)
}

func TestPostChatStreamHolmesErrorEventOnce(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 5*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		sendEvent(w, "error", `{"msg":"rate limited","success":false}`)
	})
	body := runChatStream(t, h, c).Body.String()

	assert.Equal(t, 1, strings.Count(body, "event: error"), body)
	assert.Contains(t, body, `"msg":"rate limited"`)
}

func TestPostChatStreamHolmesHTTPError(t *testing.T) {
	h := streamTestHandlers(time.Hour)
	c := fakeHolmes(t, 5*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	rec := runChatStream(t, h, c)

	assert.Equal(t, http.StatusBadGateway, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "HolmesGPT /api/chat (stream): 500 Internal Server Error: boom\n", body["error"])
}

func TestPostChatStreamIdleBeforeResponse(t *testing.T) {
	h := streamTestHandlers(20 * time.Millisecond)
	c := fakeHolmes(t, 200*time.Millisecond, 10*time.Second, func(_ http.ResponseWriter, r *http.Request) {
		waitUntilDone(r)
	})
	rec := runChatStream(t, h, c)

	assert.Equal(t, http.StatusBadGateway, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, stopMessage(t, c, errStreamIdle), body["error"])
}

func TestPostChatStreamKeepaliveBetweenLines(t *testing.T) {
	h := streamTestHandlers(time.Millisecond)
	long := `{"x":"` + strings.Repeat("a", 200*1024) + `"}`
	c := fakeHolmes(t, 5*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		for range 5 {
			_, _ = fmt.Fprintf(w, "event: start_tool_calling\ndata: %s\n\n", long)
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
	})
	body := runChatStream(t, h, c).Body.String()

	assert.Equal(t, 5, strings.Count(body, "data: "+long+"\n"))
	assert.Contains(t, body, ": keepalive\n")
}

func TestPostChatStreamKeepaliveBeforeFirstEvent(t *testing.T) {
	h := streamTestHandlers(20 * time.Millisecond)
	c := fakeHolmes(t, 5*time.Second, 10*time.Second, func(w http.ResponseWriter, _ *http.Request) {
		// HolmesGPT accepts the request, then its first model call takes a while.
		w.(http.Flusher).Flush()
		time.Sleep(200 * time.Millisecond)
	})
	rec := runChatStream(t, h, c)

	assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
	assert.True(t, strings.HasPrefix(rec.Body.String(), ": keepalive\n"), rec.Body.String())
}

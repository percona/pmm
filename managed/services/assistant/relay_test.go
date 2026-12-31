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

package assistant

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
)

const (
	userID      = 7
	requestBody = `{"messages":[{"role":"user","content":"question text"}],"tools":[{"type":"function"}]}`
)

// streamOf answers with body as an event stream.
func streamOf(body string) http.HandlerFunc {
	return func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(rw, body)
	}
}

// startRelay starts a relay to a provider that answers with handler.
func startRelay(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *Service, *test.Hook) {
	t.Helper()

	provider := httptest.NewServer(handler)
	t.Cleanup(provider.Close)
	s, gc, hook := newTestService(t, newTestSettings(provider.URL+"/v1"))
	gc.On("Caller", mock.Anything, mock.MatchedBy(func(h http.Header) bool {
		return h.Get("Cookie") == "pmm_session=s"
	})).Return(grafana.User{ID: userID, Login: "alice"}, nil).Maybe()
	relay := httptest.NewServer(s.Handler())
	t.Cleanup(relay.Close)
	return relay, s, hook
}

func post(ctx context.Context, t *testing.T, url, body string) *http.Response {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Cookie", "pmm_session=s")
	req.Header.Set("Authorization", "Basic dTpw")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// readError returns the message of an error response.
func readError(t *testing.T, resp *http.Response) string {
	t.Helper()

	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return body.Error.Message
}

func TestRelayRequest(t *testing.T) {
	t.Parallel()

	const events = ": PROCESSING\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"answer text\"}}]}\n\ndata: [DONE]\n\n"
	relay, _, hook := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
		assert.Equal(t, http.MethodPost, req.Method)
		assert.Equal(t, "/v1/chat/completions", req.URL.Path)
		assert.Equal(t, "Bearer "+fakeKey, req.Header.Get("Authorization"))
		assert.Empty(t, req.Header.Get("Cookie"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{
			"model": "m1",
			"messages": [{"role": "user", "content": "question text"}],
			"tools": [{"type": "function"}],
			"stream": true,
			"stream_options": {"include_usage": true},
			"reasoning_effort": "low"
		}`, string(body))
		streamOf(events)(rw, req)
	})

	resp := post(t.Context(), t, relay.URL, //nolint:bodyclose
		`{"messages":[{"role":"user","content":"question text"}],"tools":[{"type":"function"}],"model":"other","stream":false,"user":"x"}`)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	assert.Equal(t, "no", resp.Header.Get("X-Accel-Buffering"))
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, events, string(body))

	require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, time.Second, time.Millisecond)
	entry := hook.LastEntry()
	assert.Equal(t, "Answered an assistant request.", entry.Message)
	assert.Equal(t, logrus.Fields{
		"component": "assistant", "user_id": userID, "model": "m1", "status": http.StatusOK, "duration": entry.Data["duration"],
	}, entry.Data)
}

func TestRelayStreams(t *testing.T) {
	t.Parallel()

	next := make(chan struct{})
	relay, s, _ := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
		streamOf("data: 1\n\n")(rw, req)
		assert.NoError(t, http.NewResponseController(rw).Flush())
		<-next
		// The key comes in two reads.
		_, _ = io.WriteString(rw, `data: {"text":"a\u00`)
		assert.NoError(t, http.NewResponseController(rw).Flush())
		_, _ = io.WriteString(rw, `26b/c"}`+"\n\n")
	})
	settings, err := s.settings()
	require.NoError(t, err)
	settings.APIKey = "a&b/c"

	r := bufio.NewReader(post(t.Context(), t, relay.URL, requestBody).Body) //nolint:bodyclose
	line, err := r.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "data: 1\n", line)
	close(next)
	rest, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, "\n"+`data: {"text":"[key]"}`+"\n\n", string(rest))
}

func TestRelayProviderErrors(t *testing.T) {
	t.Parallel()

	answer := func(status int, body string) http.HandlerFunc {
		return func(rw http.ResponseWriter, _ *http.Request) {
			rw.WriteHeader(status)
			_, _ = io.WriteString(rw, body)
		}
	}
	for name, tt := range map[string]struct {
		handler http.HandlerFunc
		want    string
	}{
		"Unauthorized": {answer(http.StatusUnauthorized, `{"error":{"message":"bad key"}}`), "The model provider refused the key."},
		"Forbidden":    {answer(http.StatusForbidden, ""), "The model provider refused the key."},
		"JSONError": {
			answer(http.StatusTooManyRequests, `{"error":{"message":"slow down, `+fakeKey+`"}}`),
			"The model provider answered with HTTP 429: slow down, [key]",
		},
		"TextError": {
			answer(http.StatusInternalServerError, strings.Repeat("x", maxErrorMessage+1)),
			"The model provider answered with HTTP 500: " + strings.Repeat("x", maxErrorMessage) + "...",
		},
		"EmptyError": {answer(http.StatusServiceUnavailable, ""), "The model provider answered with HTTP 503."},
		"Redirect": {
			func(rw http.ResponseWriter, req *http.Request) {
				if !assert.Equal(t, "/v1/chat/completions", req.URL.Path, "the redirect was followed") {
					return
				}
				http.Redirect(rw, req, "/elsewhere", http.StatusTemporaryRedirect)
			},
			"The model provider answered with a redirect, which PMM does not follow. Check the base URL.",
		},
		"NotAStream": {
			answer(http.StatusOK, "<html>"),
			"The model provider did not stream its answer. Check that the base URL is the root of an OpenAI-compatible API.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			relay, _, hook := startRelay(t, tt.handler)
			resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
			assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
			assert.Equal(t, tt.want, readError(t, resp))

			require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, time.Second, time.Millisecond)
			line, err := hook.LastEntry().String()
			require.NoError(t, err)
			assert.Contains(t, line, "Failed to answer an assistant request.")
			assert.NotContains(t, line, fakeKey)
			assert.NotContains(t, line, "question text")
		})
	}

	t.Run("Unreachable", func(t *testing.T) {
		t.Parallel()

		relay, s, _ := startRelay(t, nil)
		s.settings = func() (*models.AssistantSettings, error) { return newTestSettings("http://127.0.0.1:1"), nil }
		resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
		assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
		assert.Equal(t, "Could not reach the model provider.", readError(t, resp))
	})

	t.Run("BrokenStream", func(t *testing.T) {
		t.Parallel()

		relay, _, _ := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
			streamOf("data: 1\n\ndata: {\"cho")(rw, req)
			assert.NoError(t, http.NewResponseController(rw).Flush())
			panic(http.ErrAbortHandler)
		})
		body, err := io.ReadAll(post(t.Context(), t, relay.URL, requestBody).Body) //nolint:bodyclose
		require.NoError(t, err)
		assert.Equal(t, "data: 1\n\n\n\n"+
			`data: {"error":{"message":"The model provider stopped in the middle of its answer."}}`+"\n\n", string(body))
	})
}

func TestRelayRefusals(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		body     string
		settings *models.AssistantSettings
		status   int
		want     string
	}{
		"TooLarge": {
			body:   strings.Repeat(" ", maxRequestBodyBytes) + requestBody,
			status: http.StatusRequestEntityTooLarge,
			want:   "This conversation is too long for the PMM Assistant. Start a new one.",
		},
		"NotJSON": {
			body: "x", status: http.StatusBadRequest, want: "The request must be a JSON object with messages.",
		},
		"NoMessages": {
			body: `{"messages":[]}`, status: http.StatusBadRequest, want: "The request must be a JSON object with messages.",
		},
		"Off": {
			body:     requestBody,
			settings: &models.AssistantSettings{ID: 1, BaseURL: "http://127.0.0.1:1", Model: "m1"},
			status:   http.StatusPreconditionFailed,
			want:     "The PMM Assistant is not set up. A PMM administrator can turn it on in the settings.",
		},
		"Incomplete": {
			body:     requestBody,
			settings: &models.AssistantSettings{ID: 1, Enabled: true},
			status:   http.StatusPreconditionFailed,
			want:     "The PMM Assistant is not set up. A PMM administrator can turn it on in the settings.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			relay, s, _ := startRelay(t, func(http.ResponseWriter, *http.Request) {
				assert.Fail(t, "the provider was called")
			})
			if tt.settings != nil {
				s.settings = func() (*models.AssistantSettings, error) { return tt.settings, nil }
			}
			resp := post(t.Context(), t, relay.URL, tt.body) //nolint:bodyclose
			assert.Equal(t, tt.status, resp.StatusCode)
			assert.Equal(t, tt.want, readError(t, resp))
		})
	}

	t.Run("GrafanaError", func(t *testing.T) {
		t.Parallel()

		s, gc, _ := newTestService(t, newTestSettings("http://127.0.0.1:1"))
		gc.On("Caller", mock.Anything, mock.Anything).Return(grafana.User{}, errors.New("grafana is down")).Once()
		relay := httptest.NewServer(s.Handler())
		t.Cleanup(relay.Close)
		resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		assert.Equal(t, "Failed to look up your PMM user.", readError(t, resp))
	})

	t.Run("CrossOrigin", func(t *testing.T) {
		t.Parallel()

		s, _, _ := newTestService(t, newTestSettings("http://127.0.0.1:1"))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(requestBody))
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestRelayCancel(t *testing.T) {
	t.Parallel()

	canceled := make(chan struct{})
	relay, s, hook := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
		streamOf("data: 1\n\n")(rw, req)
		assert.NoError(t, http.NewResponseController(rw).Flush())
		<-req.Context().Done()
		close(canceled)
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resp := post(ctx, t, relay.URL, requestBody) //nolint:bodyclose
	_, err := bufio.NewReader(resp.Body).ReadString('\n')
	require.NoError(t, err)
	cancel()

	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		require.Fail(t, "the provider request was not canceled")
	}
	require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, time.Second, time.Millisecond)
	assert.Equal(t, "An assistant request was canceled by its client.", hook.LastEntry().Message)
	assert.Equal(t, statusClientClosedRequest, hook.LastEntry().Data["status"])
	assert.Zero(t, s.limits.callers["7"].inFlight)
}

func TestRelayLimit(t *testing.T) {
	t.Parallel()

	relay, s, _ := startRelay(t, streamOf("data: 1\n\n"))
	for range maxInFlight {
		_, f := s.limits.acquire("7", time.Now())
		require.Nil(t, f)
	}
	resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	assert.Equal(t, "5", resp.Header.Get("Retry-After"))
	assert.Equal(t, "You already have 2 answers in progress. Wait for one of them to finish.", readError(t, resp))
}

func TestLimits(t *testing.T) {
	t.Parallel()

	l := newLimits()
	start := time.Now()
	for i := range maxPerMinute {
		release, f := l.acquire("1", start.Add(time.Duration(i)*time.Second/2))
		require.Nil(t, f, i)
		release()
	}

	_, f := l.acquire("1", start.Add(40*time.Second))
	assert.Equal(t, &failure{
		status:     http.StatusTooManyRequests,
		message:    "You reached the limit of 60 requests per minute. Try again in a minute.",
		retryAfter: 20 * time.Second,
	}, f)
	_, f = l.acquire("2", start.Add(40*time.Second))
	assert.Nil(t, f, "another caller has a limit of their own")
	_, f = l.acquire("1", start.Add(time.Minute))
	assert.Nil(t, f, "the first request is a minute old")
	_, f = l.acquire("1", start.Add(time.Minute))
	assert.NotNil(t, f)
}

func TestLimitKey(t *testing.T) {
	t.Parallel()

	key := func(userID int, authorization string) string {
		return limitKey(userID, http.Header{"Authorization": {authorization}})
	}
	assert.Equal(t, "7", key(7, "Basic dTpw"))
	tokenKey := key(0, "Bearer glsa_1")
	assert.NotContains(t, tokenKey, "glsa_1")
	assert.Equal(t, tokenKey, key(0, "Bearer glsa_1"))
	assert.NotEqual(t, tokenKey, key(0, "Bearer glsa_2"))
}

func TestKeyRedactor(t *testing.T) {
	t.Parallel()

	const key = `sk/a&b<c>d"e\f+g`
	marshaled, err := json.Marshal(key)
	require.NoError(t, err)
	inner := strings.Trim(string(marshaled), `"`)
	nested, err := json.Marshal(string(marshaled))
	require.NoError(t, err)

	redact := newKeyRedactor(key)
	for name, form := range map[string]string{
		"Plain":          key,
		"Go":             inner,
		"JavaScript":     `sk/a&b<c>d\"e\\f+g`,
		"EscapedSlash":   `sk\/a&b<c>d\"e\\f+g`,
		"UppercaseHex":   `sk\u002Fa\u0026b\u003Cc\u003Ed\u0022e\u005Cf\u002Bg`,
		"EveryCharacter": `\u0073\u006b\u002f\u0061\u0026\u0062\u003c\u0063\u003e\u0064\u0022\u0065\u005c\u0066\u002b\u0067`,
		"JSONInJSON":     strings.TrimSuffix(strings.TrimPrefix(string(nested), `"\"`), `\""`),
	} {
		assert.JSONEq(t, `{"message":"bad key [key], [key]."}`, redact(`{"message":"bad key `+form+`, `+form+`."}`), name)
	}
	for _, other := range []string{"sk/a&b", `sk/a\u0027b<c>d"e\f+g`, "SK/A&B<C>D\"E\\F+G", "[key]"} {
		assert.Equal(t, other, redact(other))
	}
	assert.Equal(t, "data: 1", newKeyRedactor("")("data: 1"))
}

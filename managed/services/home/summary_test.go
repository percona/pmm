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
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/percona/pmm/managed/services/mcp"
)

// errUpstream is what a failed request of the Anthropic SDK reads like.
var errUpstream = errors.New(`POST "https://api.anthropic.com/v1/messages": 529 Overloaded (Request-ID: req_011) {"type":"error","error":{"type":"overloaded_error"}}`)

func newSummaryService(t *testing.T) (*Service, *mockModelAPI, *mockPmmMCP, http.Header) {
	t.Helper()

	model := newMockModelAPI(t)
	m := newMockPmmMCP(t)
	s := New(Params{Grafana: newMockGrafanaAPI(t), MCP: m, Model: model, ServerFallbacks: true, L: logrus.NewEntry(logrus.New())})
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	return s, model, m, h
}

func getSummary(t *testing.T, s *Service, h http.Header) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/home/summary", nil)
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func connectionsProblem(url string) mcp.ProblemsResult {
	return mcp.ProblemsResult{Problems: []mcp.Problem{{
		Severity: "critical",
		Service:  "pg-orders-02",
		What:     "Too many connections",
		Source:   "alert",
		URL:      url,
	}}}
}

func TestSummaryCached(t *testing.T) {
	t.Parallel()

	s, model, m, h := newSummaryService(t)
	m.On("Problems", mock.Anything, h).Return(connectionsProblem("/graph/a?from=1"), nil).Twice()
	m.On("Problems", mock.Anything, h).Return(connectionsProblem("/graph/a?from=2"), nil).Once()
	model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
		if len(p.Messages) != 1 || p.Messages[0].OfUser == nil || len(p.Messages[0].OfUser.Content) != 1 {
			return false
		}
		text := p.Messages[0].OfUser.Content[0].OfText
		return p.Model == modelID && p.MaxTokens == 4000 && len(p.Tools) == 0 && len(p.System) == 1 &&
			p.OutputConfig.Effort == anthropic.BetaOutputConfigEffortLow &&
			text != nil && strings.Contains(text.Text, "Too many connections") && !strings.Contains(text.Text, "from=")
	})).Return(loadMessage(t, "msg_summary.json"), nil).Once()

	for range 3 {
		rec := getSummary(t, s, h)

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, `{"summary": "pg-orders-02 is close to max_connections and needs attention first."}`, rec.Body.String())
	}
}

func TestSummaryCacheIgnoresNumbersAndTimes(t *testing.T) {
	t.Parallel()

	problems := func(ratio, connections string, checked time.Time) mcp.ProblemsResult {
		return mcp.ProblemsResult{Problems: []mcp.Problem{
			{Severity: "warning", Service: "pg-orders-02", Node: "pg-node", What: "PostgreSQL connections in use (" + connections + ")", Source: "health"},
			{Severity: "warning", Service: "pg-orders-02", What: "Query SELECT id FROM orders WHERE customer_id = ? is " + ratio + "× slower than the previous hour", Source: "qan"},
			{Severity: "notice", Service: "mysql-prod-01", What: "Test database found", Source: "advisor", Since: &checked},
		}}
	}
	first := problems("3.4", "92", time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	second := problems("5.1", "96", time.Date(2026, 12, 1, 10, 1, 0, 0, time.UTC))
	slices.Reverse(second.Problems)
	third := problems("5.1", "96", time.Date(2026, 12, 1, 10, 1, 0, 0, time.UTC))
	third.Problems = append(third.Problems, mcp.Problem{Severity: "critical", Service: "mysql-prod-01", What: "MySQL replication running SQL", Source: "health"})

	s, model, m, h := newSummaryService(t)
	m.On("Problems", mock.Anything, h).Return(first, nil).Once()
	m.On("Problems", mock.Anything, h).Return(second, nil).Once()
	m.On("Problems", mock.Anything, h).Return(third, nil).Once()
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_summary.json"), nil).Twice()

	for range 3 {
		rec := getSummary(t, s, h)

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.JSONEq(t, `{"summary": "pg-orders-02 is close to max_connections and needs attention first."}`, rec.Body.String())
	}
}

func TestSummaryRequestServerFallbacks(t *testing.T) {
	t.Parallel()

	for _, enabled := range []bool{true, false} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			t.Parallel()

			s, model, m, h := newSummaryService(t)
			s.serverFallbacks = enabled
			m.On("Problems", mock.Anything, h).Return(connectionsProblem("/graph/a"), nil).Once()
			model.On("New", mock.Anything, mock.MatchedBy(func(p anthropic.BetaMessageNewParams) bool {
				on := assert.ObjectsAreEqual(anthropic.BetaFallbacksParamOfDefault(), p.Fallbacks) &&
					slices.Equal(p.Betas, []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01})
				off := assert.ObjectsAreEqual(anthropic.BetaFallbacksParamUnion{}, p.Fallbacks) && len(p.Betas) == 0
				return (enabled && on) || (!enabled && off)
			})).Return(loadMessage(t, "msg_summary.json"), nil).Once()

			rec := getSummary(t, s, h)

			assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}

func TestSummaryCacheExpires(t *testing.T) {
	t.Parallel()

	s, model, m, h := newSummaryService(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	m.On("Problems", mock.Anything, h).Return(connectionsProblem(""), nil).Times(3)
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_summary.json"), nil).Twice()

	for _, after := range []time.Duration{0, 5*time.Minute - time.Second, 5*time.Minute + time.Second} {
		now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Add(after)
		rec := getSummary(t, s, h)

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
}

func TestSummaryProblemsError(t *testing.T) {
	t.Parallel()

	s, _, m, h := newSummaryService(t)
	m.On("Problems", mock.Anything, h).Return(mcp.ProblemsResult{}, errors.New("loopback unavailable")).Once()

	rec := getSummary(t, s, h)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error": "The Home request failed."}`, rec.Body.String())
}

func TestSummaryNoProblems(t *testing.T) {
	t.Parallel()

	s, _, m, h := newSummaryService(t)
	m.On("Problems", mock.Anything, h).Return(mcp.ProblemsResult{Problems: []mcp.Problem{}}, nil).Once()

	rec := getSummary(t, s, h)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"summary": "Nothing needs attention right now."}`, rec.Body.String())
}

func TestSummaryModelFailureIsNotCached(t *testing.T) {
	t.Parallel()

	s, model, m, h := newSummaryService(t)
	m.On("Problems", mock.Anything, h).Return(connectionsProblem(""), nil).Times(4)
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(nil, errUpstream).Once()
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_refusal.json"), nil).Once()
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_thinking_only.json"), nil).Once()
	model.On("New", mock.Anything, mock.AnythingOfType("anthropic.BetaMessageNewParams")).Return(loadMessage(t, "msg_summary.json"), nil).Once()

	for range 3 {
		rec := getSummary(t, s, h)
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.JSONEq(t, `{"error": "The model request failed."}`, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "anthropic.com")
	}

	rec := getSummary(t, s, h)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"summary": "pg-orders-02 is close to max_connections and needs attention first."}`, rec.Body.String())
}

func TestSummaryNoModel(t *testing.T) {
	t.Parallel()

	s := New(Params{Grafana: newMockGrafanaAPI(t), MCP: newMockPmmMCP(t), L: logrus.NewEntry(logrus.New())})

	rec := getSummary(t, s, http.Header{})

	assert.Equal(t, http.StatusNotImplemented, rec.Code)
	assert.JSONEq(t, `{"error": "no model configured"}`, rec.Body.String())
}

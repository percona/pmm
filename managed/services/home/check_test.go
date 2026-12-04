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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/home/view"
	"github.com/percona/pmm/managed/services/mcp"
)

func newCheckService(t *testing.T) (*Service, *mockPmmMCP, http.Header, window) {
	t.Helper()

	m := newMockPmmMCP(t)
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	to := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	return &Service{mcp: m}, m, h, window{From: to.Add(-time.Hour), To: to}
}

func requireCheckError(t *testing.T, err error, msg string) {
	t.Helper()

	ce, ok := errors.AsType[*checkError](err)
	require.True(t, ok, "not a checkError: %v", err)
	assert.Equal(t, msg, ce.msg)
}

func TestCheckBlockTimeseries(t *testing.T) {
	t.Parallel()

	t.Run("RunsAtEndOfWindow", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(mcp.QueryPreview{Series: 1}, nil).Once()
		m.On("PreviewQuery", mock.Anything, h, "up > 0", w.To).Return(mcp.QueryPreview{Series: 1}, nil).Once()

		b := &view.Block{ID: "b1", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: "up"}}, Threshold: &view.Threshold{Expr: "up > 0", Label: "x"}}
		require.NoError(t, s.checkBlock(t.Context(), h, b, w))
	})

	t.Run("NoData", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, `up{x="1"}`, w.To).Return(mcp.QueryPreview{}, mcp.ErrNoData).Once()

		b := &view.Block{ID: "b2", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: `up{x="1"}`}}}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), `block b2: query 1 returned no data: up{x="1"}`)
	})

	t.Run("BadQuery", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, "up{", w.To).Return(mcp.QueryPreview{}, errors.New("cannot parse")).Once()

		b := &view.Block{ID: "b2", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: "up{"}}}
		err := s.checkBlock(t.Context(), h, b, w)
		require.EqualError(t, err, "cannot parse")
		_, ok := errors.AsType[*checkError](err)
		assert.False(t, ok)
	})

	t.Run("RejectedQuery", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, "up{", w.To).Return(mcp.QueryPreview{}, errors.Join(mcp.ErrBadQuery, errors.New("cannot parse"))).Once()

		b := &view.Block{ID: "b2", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: "up{"}}}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), "block b2: query 1 failed: query rejected\ncannot parse")
	})

	t.Run("ThresholdManySeries", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(mcp.QueryPreview{Series: 1}, nil).Once()
		m.On("PreviewQuery", mock.Anything, h, "limit", w.To).Return(mcp.QueryPreview{Series: 2}, nil).Once()

		b := &view.Block{ID: "b4", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: "up"}}, Threshold: &view.Threshold{Expr: "limit", Label: "x"}}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w),
			"block b4: the threshold query must return one series, it returned 2; aggregate it, for example with sum()")
	})

	t.Run("ThresholdNoData", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(mcp.QueryPreview{Series: 1}, nil).Once()
		m.On("PreviewQuery", mock.Anything, h, "nope", w.To).Return(mcp.QueryPreview{}, mcp.ErrNoData).Once()

		b := &view.Block{ID: "b3", Type: view.TypeTimeseries, Queries: []view.Query{{Expr: "up"}}, Threshold: &view.Threshold{Expr: "nope", Label: "x"}}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), "block b3: threshold returned no data: nope")
	})
}

func TestCheckBlockStat(t *testing.T) {
	t.Parallel()

	s, m, h, w := newCheckService(t)
	m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(mcp.QueryPreview{Series: 2}, nil).Once()

	b := &view.Block{ID: "b1", Type: view.TypeStat, Query: &view.Query{Expr: "up"}}
	requireCheckError(t, s.checkBlock(t.Context(), h, b, w),
		"block b1: the query must return one series, it returned 2; aggregate it, for example with sum()")
}

func TestCheckBlockBars(t *testing.T) {
	t.Parallel()

	t.Run("NoLabel", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		p := mcp.QueryPreview{Series: 1, Sample: []mcp.SeriesPreview{{Labels: map[string]string{"job": "x"}}}}
		m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(p, nil).Once()

		b := &view.Block{ID: "b1", Type: view.TypeBars, Query: &view.Query{Expr: "up"}, LabelName: "service_name"}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), "block b1: the series have no label service_name")
	})

	t.Run("Label", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		p := mcp.QueryPreview{Series: 1, Sample: []mcp.SeriesPreview{{Labels: map[string]string{"service_name": "db0"}}}}
		m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(p, nil).Once()

		b := &view.Block{ID: "b1", Type: view.TypeBars, Query: &view.Query{Expr: "up"}, LabelName: "service_name"}
		require.NoError(t, s.checkBlock(t.Context(), h, b, w))
	})
}

func TestCheckBlockTopQueries(t *testing.T) {
	t.Parallel()

	t.Run("Empty", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("CountTopQueries", mock.Anything, h, "db0", w.From, w.To).Return(0, nil).Once()

		b := &view.Block{ID: "b1", Type: view.TypeTopQueries, ServiceName: "db0"}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), "block b1: QAN has no queries for db0 in this range")
	})

	t.Run("Some", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("CountTopQueries", mock.Anything, h, "db0", w.From, w.To).Return(3, nil).Once()

		b := &view.Block{ID: "b1", Type: view.TypeTopQueries, ServiceName: "db0"}
		require.NoError(t, s.checkBlock(t.Context(), h, b, w))
	})
}

func TestCheckBlockQuery(t *testing.T) {
	t.Parallel()

	t.Run("Missing", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("QueryExists", mock.Anything, h, "db0", "QID", w.From, w.To).Return(mcp.ErrNoData).Once()

		b := &view.Block{ID: "b1", Type: view.TypeQuery, ServiceName: "db0", QueryID: "QID"}
		requireCheckError(t, s.checkBlock(t.Context(), h, b, w), "block b1: QAN has no query QID for db0 in this range")
	})

	t.Run("Infrastructure", func(t *testing.T) {
		t.Parallel()

		s, m, h, w := newCheckService(t)
		m.On("QueryExists", mock.Anything, h, "db0", "QID", w.From, w.To).Return(errors.New("boom")).Once()

		b := &view.Block{ID: "b1", Type: view.TypeQuery, ServiceName: "db0", QueryID: "QID"}
		require.EqualError(t, s.checkBlock(t.Context(), h, b, w), "boom")
	})
}

func TestCheckViewNoCallsForText(t *testing.T) {
	t.Parallel()

	s, _, h, w := newCheckService(t)
	v := &view.View{Title: "t", Blocks: []view.Block{
		{ID: "a", Type: view.TypeText, Text: "hi"},
		{ID: "b", Type: view.TypeProblems},
	}}
	require.NoError(t, s.checkView(t.Context(), h, v, w))
}

func TestCheckViewStopsAtFirstFailure(t *testing.T) {
	t.Parallel()

	s, m, h, w := newCheckService(t)
	m.On("PreviewQuery", mock.Anything, h, "up", w.To).Return(mcp.QueryPreview{}, mcp.ErrNoData).Once()

	v := &view.View{Title: "t", Blocks: []view.Block{
		{ID: "a", Type: view.TypeStat, Query: &view.Query{Expr: "up"}},
		{ID: "b", Type: view.TypeTopQueries, ServiceName: "db0"},
	}}
	requireCheckError(t, s.checkView(t.Context(), h, v, w), "block a: query returned no data: up")
}

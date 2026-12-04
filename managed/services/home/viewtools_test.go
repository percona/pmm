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
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/home/view"
	pmmmcp "github.com/percona/pmm/managed/services/mcp"
)

func newPageFixture(t *testing.T, ids ...string) (*pageBuilder, *mockPmmMCP, http.Header) {
	t.Helper()

	var v *view.View
	if len(ids) > 0 {
		v = &view.View{Title: "Orders", Blocks: textBlocks(ids...)}
	}
	m := newMockPmmMCP(t)
	s := &Service{mcp: m, l: logrus.NewEntry(logrus.New())}
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	p, err := s.newPageBuilder(v, window{From: rangeFrom, To: rangeTo})
	require.NoError(t, err)
	return p, m, h
}

func TestNewPageBuilder_ViewRange(t *testing.T) {
	t.Parallel()

	s := &Service{l: logrus.NewEntry(logrus.New())}
	w := window{From: rangeFrom, To: rangeTo}

	p, err := s.newPageBuilder(&view.View{Title: "Orders", Range: "15m", Blocks: textBlocks("b1")}, w)
	require.NoError(t, err)
	assert.Equal(t, window{From: rangeTo.Add(-15 * time.Minute), To: rangeTo}, p.window)
	assert.Equal(t, w, p.request)

	_, err = s.newPageBuilder(&view.View{Title: "Orders", Range: "1m", Blocks: textBlocks("b1")}, w)
	require.EqualError(t, err, "the range of the current page: range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h")
}

func textBlocks(ids ...string) []view.Block {
	blocks := make([]view.Block, len(ids))
	for i, id := range ids {
		blocks[i] = view.Block{ID: id, Type: view.TypeText, Text: "Text of " + id}
	}
	return blocks
}

func blockIDs(p *pageBuilder) []string {
	ids := make([]string, len(p.view.Blocks))
	for i, b := range p.view.Blocks {
		ids[i] = b.ID
	}
	return ids
}

type toolOutcome struct {
	text    string
	changed bool
	failed  bool
}

// callPage calls a view tool with input encoded as JSON.
func callPage(t *testing.T, p *pageBuilder, h http.Header, name string, input any) toolOutcome {
	t.Helper()

	b, err := json.Marshal(input)
	require.NoError(t, err)
	text, changed, failed := p.call(t.Context(), h, name, b)
	return toolOutcome{text: text, changed: changed, failed: failed}
}

func failedWith(text string) toolOutcome {
	return toolOutcome{text: text, failed: true}
}

func TestPageBuilder_SetTitle(t *testing.T) {
	t.Parallel()

	p, _, h := newPageFixture(t)

	got := callPage(t, p, h, "view_set_title", map[string]any{"title": "Connections of pg-orders-02"})
	assert.Equal(t, toolOutcome{text: "Set the title.", changed: true}, got)
	assert.Equal(t, "Connections of pg-orders-02", p.view.Title)

	got = callPage(t, p, h, "view_set_title", map[string]any{"title": "<b>Orders</b>"})
	assert.Equal(t, failedWith("title must be 1 to 80 characters of plain text"), got)
	assert.Equal(t, "Connections of pg-orders-02", p.view.Title)

	got = callPage(t, p, h, "view_set_title", map[string]any{"name": "Orders"})
	assert.Equal(t, failedWith(`invalid input: json: unknown field "name"`), got)
}

func TestPageBuilder_SetRange(t *testing.T) {
	t.Parallel()

	p, _, h := newPageFixture(t)

	got := callPage(t, p, h, "view_set_range", map[string]any{"range": "15m"})
	assert.Equal(t, toolOutcome{
		text:    "The page shows the last 15m; blocks are checked from 2026-12-04T11:45:00Z to 2026-12-04T12:00:00Z.",
		changed: true,
	}, got)
	assert.Equal(t, "15m", p.view.Range)
	assert.Equal(t, window{From: rangeTo.Add(-15 * time.Minute), To: rangeTo}, p.window)

	got = callPage(t, p, h, "view_set_range", map[string]any{"range": "1m"})
	assert.Equal(t, failedWith("range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h"), got)
	assert.Equal(t, "15m", p.view.Range)

	got = callPage(t, p, h, "view_set_range", map[string]any{"range": ""})
	assert.Equal(t, toolOutcome{
		text:    "The page follows the range of the Home; blocks are checked from 2026-12-04T11:00:00Z to 2026-12-04T12:00:00Z.",
		changed: true,
	}, got)
	assert.Empty(t, p.view.Range)
	assert.Equal(t, window{From: rangeFrom, To: rangeTo}, p.window)
}

func TestPageBuilder_PutBlock(t *testing.T) {
	t.Parallel()

	t.Run("ReplacesInPlace", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1", "b2", "b3")

		got := callPage(t, p, h, "view_put_block", map[string]any{
			"block": map[string]any{"id": "b2", "type": "text", "text": "New"},
			"after": "b3",
		})

		assert.Equal(t, toolOutcome{text: "Replaced block b2.", changed: true}, got)
		assert.Equal(t, []string{"b1", "b2", "b3"}, blockIDs(p))
		assert.Equal(t, "New", p.view.Blocks[1].Text)
	})

	t.Run("AddsAfter", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1", "b2", "b3")

		got := callPage(t, p, h, "view_put_block", map[string]any{
			"block": map[string]any{"id": "b4", "type": "text", "text": "New"},
			"after": "b1",
		})

		assert.Equal(t, toolOutcome{text: "Added block b4.", changed: true}, got)
		assert.Equal(t, []string{"b1", "b4", "b2", "b3"}, blockIDs(p))
	})

	t.Run("AddsAtEnd", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1", "b2")

		got := callPage(t, p, h, "view_put_block", map[string]any{"block": map[string]any{"id": "b3", "type": "text", "text": "New"}})

		assert.Equal(t, toolOutcome{text: "Added block b3.", changed: true}, got)
		assert.Equal(t, []string{"b1", "b2", "b3"}, blockIDs(p))
	})

	t.Run("UnknownAfter", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1")

		got := callPage(t, p, h, "view_put_block", map[string]any{
			"block": map[string]any{"id": "b2", "type": "text", "text": "New"},
			"after": "b9",
		})

		assert.Equal(t, failedWith("no block b9"), got)
		assert.Equal(t, []string{"b1"}, blockIDs(p))
	})

	t.Run("PageFull", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1", "b2", "b3", "b4", "b5", "b6", "b7", "b8")

		got := callPage(t, p, h, "view_put_block", map[string]any{"block": map[string]any{"id": "b9", "type": "text", "text": "New"}})
		assert.Equal(t, failedWith("the page already has 8 blocks; replace or remove one"), got)
		assert.Len(t, p.view.Blocks, 8)

		got = callPage(t, p, h, "view_put_block", map[string]any{"block": map[string]any{"id": "b8", "type": "text", "text": "New"}})
		assert.Equal(t, toolOutcome{text: "Replaced block b8.", changed: true}, got)
	})

	t.Run("BadFormat", func(t *testing.T) {
		t.Parallel()

		p, _, h := newPageFixture(t, "b1")

		got := callPage(t, p, h, "view_put_block", map[string]any{"block": map[string]any{"id": "b2", "type": "pie", "title": "Pie"}})

		assert.Equal(t, failedWith("type must be one of text, timeseries, stat, bars, top_queries, query, problems"), got)
		assert.Equal(t, []string{"b1"}, blockIDs(p))
	})

	t.Run("CheckFails", func(t *testing.T) {
		t.Parallel()

		p, m, h := newPageFixture(t, "b1")
		m.On("PreviewQuery", mock.Anything, h, "up", rangeTo).Return(pmmmcp.QueryPreview{}, pmmmcp.ErrNoData).Once()

		got := callPage(t, p, h, "view_put_block", map[string]any{
			"block": map[string]any{"id": "b2", "type": "stat", "title": "Up", "query": map[string]any{"expr": "up"}},
		})

		assert.Equal(t, failedWith("block b2: query returned no data: up"), got)
		assert.Equal(t, []string{"b1"}, blockIDs(p))
	})

	t.Run("CheckBroken", func(t *testing.T) {
		t.Parallel()

		p, m, h := newPageFixture(t, "b1")
		m.On("PreviewQuery", mock.Anything, h, "up", rangeTo).Return(pmmmcp.QueryPreview{}, errors.New("connection refused")).Once()

		got := callPage(t, p, h, "view_put_block", map[string]any{
			"block": map[string]any{"id": "b2", "type": "stat", "title": "Up", "query": map[string]any{"expr": "up"}},
		})

		assert.Equal(t, failedWith("block b2: PMM could not check its data"), got)
		assert.Equal(t, []string{"b1"}, blockIDs(p))
	})
}

func TestPageBuilder_RemoveBlock(t *testing.T) {
	t.Parallel()

	p, _, h := newPageFixture(t, "b1", "b2", "b3")

	got := callPage(t, p, h, "view_remove_block", map[string]any{"id": "b9"})
	assert.Equal(t, failedWith("no block b9"), got)

	got = callPage(t, p, h, "view_remove_block", map[string]any{"id": "b2"})
	assert.Equal(t, toolOutcome{text: "Removed block b2.", changed: true}, got)
	assert.Equal(t, []string{"b1", "b3"}, blockIDs(p))
}

func TestPageBuilder_UnknownTool(t *testing.T) {
	t.Parallel()

	p, _, h := newPageFixture(t, "b1")

	got := callPage(t, p, h, "view_reset", map[string]any{})

	assert.Equal(t, failedWith("view_reset is not available to the Home assistant."), got)
}

func TestViewToolParams(t *testing.T) {
	t.Parallel()

	tools := viewToolParams()

	b, err := json.Marshal(tools)
	require.NoError(t, err)
	var got []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		InputSchema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"input_schema"`
	}
	require.NoError(t, json.Unmarshal(b, &got))
	require.Len(t, got, 4)

	required := map[string][]string{
		"view_set_title":    {"title"},
		"view_set_range":    {"range"},
		"view_put_block":    {"block"},
		"view_remove_block": {"id"},
	}
	for i, name := range viewToolNames {
		assert.Equal(t, name, got[i].Name)
		assert.NotEmpty(t, got[i].Description)
		assert.Equal(t, "object", got[i].InputSchema.Type)
		assert.Equal(t, required[name], got[i].InputSchema.Required, name)
	}

	var block struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	require.NoError(t, json.Unmarshal(got[2].InputSchema.Properties["block"], &block))
	assert.Equal(t, "object", block.Type)
	assert.Equal(t, []string{"id", "type"}, block.Required)
	for _, field := range []string{"title", "width", "text", "queries", "query", "unit", "threshold", "label_name", "limit", "service_name", "order_by", "queryid"} {
		assert.Contains(t, block.Properties, field)
	}
	assert.Contains(t, got[2].InputSchema.Properties, "after")
}

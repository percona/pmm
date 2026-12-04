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

package view

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rangeMsg = "range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h"

func block(id, typ string) Block {
	b := Block{ID: id, Type: typ, Title: "A title"}
	switch typ {
	case TypeText:
		b.Title = ""
		b.Text = "Hello"
	case TypeTimeseries:
		b.Queries = []Query{{Expr: "up", Legend: "{{job}}"}}
	case TypeStat:
		b.Query = &Query{Expr: "up"}
	case TypeBars:
		b.Query = &Query{Expr: "up"}
		b.LabelName = "service_name"
	case TypeTopQueries:
		b.ServiceName = "mysql-1"
	case TypeQuery:
		b.ServiceName = "mysql-1"
		b.QueryID = "ABC123"
	}
	return b
}

// single returns a view with one block of the given type changed by mut.
func single(typ string, mut func(b *Block)) View {
	b := block("b1", typ)
	mut(&b)
	return View{Title: "Answer", Blocks: []Block{b}}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	nine := View{Title: "Answer"}
	for i := range 9 {
		nine.Blocks = append(nine.Blocks, block(string(rune('a'+i)), TypeText))
	}
	value := 0.9
	nop := func(*Block) {}

	tests := []struct {
		name string
		view View
		err  string
	}{
		{"text", single(TypeText, nop), ""},
		{"timeseries", single(TypeTimeseries, nop), ""},
		{"stat", single(TypeStat, nop), ""},
		{"bars", single(TypeBars, nop), ""},
		{"top_queries", single(TypeTopQueries, nop), ""},
		{"query", single(TypeQuery, nop), ""},
		{"problems", single(TypeProblems, nop), ""},
		{"range", View{Title: "A", Range: "15m", Blocks: []Block{block("b1", TypeText)}}, ""},
		{"threshold value", single(TypeTimeseries, func(b *Block) { b.Threshold = &Threshold{Value: &value, Label: "limit"} }), ""},
		{"threshold expr", single(TypeTimeseries, func(b *Block) { b.Threshold = &Threshold{Expr: "max(up)", Label: "limit"} }), ""},
		{"text multiline", single(TypeText, func(b *Block) { b.Text = "a\n\tb" }), ""},
		{"no blocks", View{Title: "A"}, "blocks must have 1 to 8 items"},
		{"nine blocks", nine, "blocks must have 1 to 8 items"},
		{
			"repeated id",
			View{Title: "A", Blocks: []Block{block("b1", TypeText), block("b1", TypeText)}},
			"block b1: id is repeated",
		},
		{
			"bad type",
			single(TypeStat, func(b *Block) { b.Type = "chart" }),
			"block b1: type must be one of text, timeseries, stat, bars, top_queries, query, problems",
		},
		{"bad title", View{Title: "<b>x</b>", Blocks: []Block{block("b1", TypeText)}}, "title must be 1 to 80 characters of plain text"},
		{"empty title", View{Blocks: []Block{block("b1", TypeText)}}, "title must be 1 to 80 characters of plain text"},
		{"bad range", View{Title: "A", Range: "1m", Blocks: []Block{block("b1", TypeText)}}, rangeMsg},
		{"bad id", single(TypeStat, func(b *Block) { b.ID = "B 1" }), "block B 1: id must match ^[a-z0-9_-]{1,32}$"},
		{"bad width", single(TypeStat, func(b *Block) { b.Width = "wide" }), "block b1: width must be full or half"},
		{"no block title", single(TypeStat, func(b *Block) { b.Title = "" }), "block b1: title must be 1 to 80 characters of plain text"},
		{
			"bad unit",
			single(TypeStat, func(b *Block) { b.Unit = "furlongs" }),
			"block b1: unit must be one of s, ms, percent, percentunit, bytes, short, ops",
		},
		{"text with queries", single(TypeText, func(b *Block) { b.Queries = []Query{{Expr: "up"}} }), "block b1: queries is not used by type text"},
		{"stat with limit", single(TypeStat, func(b *Block) { b.Limit = 3 }), "block b1: limit is not used by type stat"},
		{
			"text too long",
			single(TypeText, func(b *Block) { b.Text = strings.Repeat("é", MaxTextRunes+1) }),
			"block b1: text must be 1 to 1500 characters without control characters",
		},
		{
			"text control",
			single(TypeText, func(b *Block) { b.Text = "a\x00b" }),
			"block b1: text must be 1 to 1500 characters without control characters",
		},
		{"five queries", single(TypeTimeseries, func(b *Block) { b.Queries = make([]Query, 5) }), "block b1: queries must have 1 to 4 items"},
		{
			"empty expr",
			single(TypeTimeseries, func(b *Block) { b.Queries = []Query{{Expr: " "}} }),
			"block b1: query 1: expr must be 1 to 2000 characters",
		},
		{
			"bad legend",
			single(TypeTimeseries, func(b *Block) { b.Queries = []Query{{Expr: "up", Legend: "<i>"}} }),
			"block b1: query 1: legend must be at most 80 characters of plain text",
		},
		{
			"threshold both",
			View{Title: "A", Blocks: []Block{
				block("b1", TypeText),
				{ID: "b2", Type: TypeTimeseries, Title: "T", Queries: []Query{{Expr: "up"}}, Threshold: &Threshold{Value: &value, Expr: "up", Label: "x"}},
			}},
			"block b2: threshold needs either value or expr",
		},
		{
			"threshold none",
			single(TypeTimeseries, func(b *Block) { b.Threshold = &Threshold{Label: "x"} }),
			"block b1: threshold needs either value or expr",
		},
		{
			"threshold label",
			single(TypeTimeseries, func(b *Block) { b.Threshold = &Threshold{Value: &value} }),
			"block b1: threshold label must be 1 to 80 characters of plain text",
		},
		{"stat without query", single(TypeStat, func(b *Block) { b.Query = nil }), "block b1: query is required by type stat"},
		{"stat empty expr", single(TypeStat, func(b *Block) { b.Query = &Query{} }), "block b1: query: expr must be 1 to 2000 characters"},
		{
			"bars bad label",
			single(TypeBars, func(b *Block) { b.LabelName = "1x" }),
			"block b1: label_name must match ^[a-zA-Z_][a-zA-Z0-9_]*$",
		},
		{"top_queries limit", single(TypeTopQueries, func(b *Block) { b.Limit = 11 }), "block b1: limit must be between 0 and 10"},
		{
			"top_queries order",
			single(TypeTopQueries, func(b *Block) { b.OrderBy = "name" }),
			"block b1: order_by must be one of load, latency, count",
		},
		{
			"top_queries no service",
			single(TypeTopQueries, func(b *Block) { b.ServiceName = "" }),
			"block b1: service_name must be 1 to 200 characters of plain text",
		},
		{"query bad id", single(TypeQuery, func(b *Block) { b.QueryID = "a b" }), "block b1: queryid must match ^[0-9A-Za-z_-]{1,64}$"},
		{
			"problems service",
			single(TypeProblems, func(b *Block) { b.ServiceName = "<x>" }),
			"block b1: service_name must be at most 200 characters of plain text",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.view.Validate()
			if tt.err == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.err)
		})
	}
}

func TestBlockValidate(t *testing.T) {
	t.Parallel()

	b := block("b1", TypeStat)
	require.NoError(t, b.Validate())

	b.Unit = "nope"
	require.EqualError(t, b.Validate(), "unit must be one of s, ms, percent, percentunit, bytes, short, ops")
}

func TestParseRange(t *testing.T) {
	t.Parallel()

	for s, want := range map[string]time.Duration{
		"15m": 15 * time.Minute, "24h": 24 * time.Hour, "5m": 5 * time.Minute, "90m": 90 * time.Minute, "1440m": 24 * time.Hour,
	} {
		got, err := ParseRange(s)
		require.NoError(t, err, s)
		assert.Equal(t, want, got, s)
	}
	for _, s := range []string{
		"4m", "25h", "1d", "abc", "", "1h30m", "300s", "0.5h", "1.5h", " 15m", "15m ", "15M", "+15m", "-15m", "99999999999999999999h",
	} {
		_, err := ParseRange(s)
		assert.EqualError(t, err, rangeMsg, s)
	}
}

func TestIsPlainText(t *testing.T) {
	t.Parallel()

	assert.True(t, IsPlainText("CPU usage, 95%"))
	assert.False(t, IsPlainText("<b>x</b>"))
	assert.False(t, IsPlainText("a\nb"))
}

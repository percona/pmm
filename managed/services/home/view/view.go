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

// Package view describes an answer of the personal Home: a title and a list of typed blocks.
package view

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Block types.
const (
	TypeText       = "text"
	TypeTimeseries = "timeseries"
	TypeStat       = "stat"
	TypeBars       = "bars"
	TypeTopQueries = "top_queries"
	TypeQuery      = "query"
	TypeProblems   = "problems"
)

const (
	maxServiceRunes = 200
	maxExprRunes    = 2000
	maxLegendRunes  = 80
)

// Limits of a view.
const (
	MaxBlocks     = 8
	MaxTitleRunes = 80
	MaxTextRunes  = 1500
	MaxQueries    = 4
	MaxLimit      = 10
	MinRange      = 5 * time.Minute
	MaxRange      = 24 * time.Hour
)

var (
	blockTypes = []string{TypeText, TypeTimeseries, TypeStat, TypeBars, TypeTopQueries, TypeQuery, TypeProblems}
	units      = []string{"", "s", "ms", "percent", "percentunit", "bytes", "short", "ops"}
	orderBys   = []string{"load", "latency", "count"}

	idRE        = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	labelNameRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	queryIDRE   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	rangeRE     = regexp.MustCompile(`^[0-9]+[mh]$`)

	errRange = errors.New("range must be whole minutes or hours, such as 15m or 6h, from 5m to 24h")
)

// View is a complete answer: a title and 1 to 8 blocks.
type View struct {
	Title     string     `json:"title" jsonschema:"Plain text, 1-80 characters"`
	WrittenAt *time.Time `json:"written_at,omitempty" jsonschema:"When the answer was written, set by PMM"`
	Range     string     `json:"range,omitempty" jsonschema:"Time range of the charts in whole minutes or hours, from 5m to 24h, for example 15m or 6h. Defaults to 1h"`
	Blocks    []Block    `json:"blocks" jsonschema:"1 to 8 blocks, shown in order"`
}

// Block is one part of a view. Which fields it uses depends on its type.
type Block struct {
	ID          string     `json:"id" jsonschema:"Identifier of the block in the view, 1-32 characters of a-z, 0-9, _ and -"`
	Type        string     `json:"type" jsonschema:"One of text, timeseries, stat, bars, top_queries, query, problems"`
	Title       string     `json:"title,omitempty" jsonschema:"Plain text, up to 80 characters. Required except for text"`
	Width       string     `json:"width,omitempty" jsonschema:"full or half, defaults to full"`
	Text        string     `json:"text,omitempty" jsonschema:"Type text: the text, 1-1500 characters"`
	Queries     []Query    `json:"queries,omitempty" jsonschema:"Type timeseries: 1 to 4 MetricsQL queries"`
	Query       *Query     `json:"query,omitempty" jsonschema:"Types stat and bars: one MetricsQL query"`
	Unit        string     `json:"unit,omitempty" jsonschema:"One of s, ms, percent, percentunit, bytes, short, ops"`
	Threshold   *Threshold `json:"threshold,omitempty" jsonschema:"Type timeseries: a reference line"`
	LabelName   string     `json:"label_name,omitempty" jsonschema:"Type bars: the label whose values name the bars"`
	Limit       int        `json:"limit,omitempty" jsonschema:"Types bars and top_queries: how many rows to show, 0 to 10"`
	ServiceName string     `json:"service_name,omitempty" jsonschema:"Types top_queries and query: the service to look at. Type problems: only its problems"`
	OrderBy     string     `json:"order_by,omitempty" jsonschema:"Type top_queries: load, latency or count"`
	QueryID     string     `json:"queryid,omitempty" jsonschema:"Type query: the query id in Query Analytics"`
}

// Query is a MetricsQL query with the name of its series.
type Query struct {
	Expr   string `json:"expr" jsonschema:"MetricsQL expression"`
	Legend string `json:"legend,omitempty" jsonschema:"Legend of the series, may use {{label}} templates"`
}

// Threshold is a reference line of a chart, fixed or computed by a query.
type Threshold struct {
	Value *float64 `json:"value,omitempty" jsonschema:"Fixed value of the line. Set this or expr"`
	Expr  string   `json:"expr,omitempty" jsonschema:"MetricsQL expression that gives the value of the line. Set this or value"`
	Label string   `json:"label" jsonschema:"Plain text name of the line, 1-80 characters"`
}

// IsPlainText reports whether s has no angle brackets and no control characters.
func IsPlainText(s string) bool {
	return !strings.ContainsAny(s, "<>") && !strings.ContainsFunc(s, unicode.IsControl)
}

// ParseRange parses a time range of whole minutes or hours, such as 15m or 6h, between MinRange and MaxRange.
func ParseRange(s string) (time.Duration, error) {
	if !rangeRE.MatchString(s) {
		return 0, errRange
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < MinRange || d > MaxRange {
		return 0, errRange
	}
	return d, nil
}

// Validate checks a complete view.
func (v *View) Validate() error {
	if !plainRunes(v.Title, 1, MaxTitleRunes) {
		return fmt.Errorf("title must be 1 to %d characters of plain text", MaxTitleRunes)
	}
	if v.Range != "" {
		_, err := ParseRange(v.Range)
		if err != nil {
			return err
		}
	}
	if len(v.Blocks) < 1 || len(v.Blocks) > MaxBlocks {
		return fmt.Errorf("blocks must have 1 to %d items", MaxBlocks)
	}

	seen := make(map[string]bool, len(v.Blocks))
	for _, b := range v.Blocks {
		if seen[b.ID] {
			return fmt.Errorf("block %s: id is repeated", b.ID)
		}
		seen[b.ID] = true

		err := b.Validate()
		if err != nil {
			return fmt.Errorf("block %s: %w", b.ID, err)
		}
	}
	return nil
}

// Validate checks one block on its own.
func (b *Block) Validate() error {
	if !idRE.MatchString(b.ID) {
		return fmt.Errorf("id must match %s", idRE)
	}
	if !slices.Contains(blockTypes, b.Type) {
		return fmt.Errorf("type must be one of %s", strings.Join(blockTypes, ", "))
	}
	if b.Width != "" && b.Width != "full" && b.Width != "half" {
		return errors.New("width must be full or half")
	}
	minTitle := 1
	if b.Type == TypeText {
		minTitle = 0
	}
	if !plainRunes(b.Title, minTitle, MaxTitleRunes) {
		return fmt.Errorf("title must be 1 to %d characters of plain text", MaxTitleRunes)
	}
	if !slices.Contains(units, b.Unit) {
		return fmt.Errorf("unit must be one of %s", strings.Join(units[1:], ", "))
	}

	err := b.checkUnused()
	if err != nil {
		return err
	}

	switch b.Type {
	case TypeText:
		return b.validateText()
	case TypeTimeseries:
		return b.validateTimeseries()
	case TypeStat:
		return validateQuery(b.Type, b.Query)
	case TypeBars:
		err = validateQuery(b.Type, b.Query)
		if err != nil {
			return err
		}
		if !labelNameRE.MatchString(b.LabelName) {
			return fmt.Errorf("label_name must match %s", labelNameRE)
		}
		return b.validateLimit()
	case TypeTopQueries:
		if !plainRunes(b.ServiceName, 1, maxServiceRunes) {
			return fmt.Errorf("service_name must be 1 to %d characters of plain text", maxServiceRunes)
		}
		if b.OrderBy != "" && !slices.Contains(orderBys, b.OrderBy) {
			return fmt.Errorf("order_by must be one of %s", strings.Join(orderBys, ", "))
		}
		return b.validateLimit()
	case TypeQuery:
		if !plainRunes(b.ServiceName, 1, maxServiceRunes) {
			return fmt.Errorf("service_name must be 1 to %d characters of plain text", maxServiceRunes)
		}
		if !queryIDRE.MatchString(b.QueryID) {
			return fmt.Errorf("queryid must match %s", queryIDRE)
		}
	case TypeProblems:
		if !plainRunes(b.ServiceName, 0, maxServiceRunes) {
			return fmt.Errorf("service_name must be at most %d characters of plain text", maxServiceRunes)
		}
	}
	return nil
}

// checkUnused fails when the block sets a field its type does not use.
func (b *Block) checkUnused() error {
	used := map[string][]string{
		TypeText:       {"text"},
		TypeTimeseries: {"queries", "unit", "threshold"},
		TypeStat:       {"query", "unit"},
		TypeBars:       {"query", "unit", "label_name", "limit"},
		TypeTopQueries: {"service_name", "order_by", "limit"},
		TypeQuery:      {"service_name", "queryid"},
		TypeProblems:   {"service_name"},
	}[b.Type]

	set := []struct {
		name  string
		isSet bool
	}{
		{"text", b.Text != ""},
		{"queries", len(b.Queries) > 0},
		{"query", b.Query != nil},
		{"unit", b.Unit != ""},
		{"threshold", b.Threshold != nil},
		{"label_name", b.LabelName != ""},
		{"limit", b.Limit != 0},
		{"service_name", b.ServiceName != ""},
		{"order_by", b.OrderBy != ""},
		{"queryid", b.QueryID != ""},
	}
	for _, f := range set {
		if f.isSet && !slices.Contains(used, f.name) {
			return fmt.Errorf("%s is not used by type %s", f.name, b.Type)
		}
	}
	return nil
}

func (b *Block) validateText() error {
	n := utf8.RuneCountInString(b.Text)
	bad := strings.ContainsFunc(b.Text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
	if n < 1 || n > MaxTextRunes || bad {
		return fmt.Errorf("text must be 1 to %d characters without control characters", MaxTextRunes)
	}
	return nil
}

func (b *Block) validateTimeseries() error {
	if len(b.Queries) < 1 || len(b.Queries) > MaxQueries {
		return fmt.Errorf("queries must have 1 to %d items", MaxQueries)
	}
	for i, q := range b.Queries {
		if strings.TrimSpace(q.Expr) == "" || utf8.RuneCountInString(q.Expr) > maxExprRunes {
			return fmt.Errorf("query %d: expr must be 1 to %d characters", i+1, maxExprRunes)
		}
		if !plainRunes(q.Legend, 0, maxLegendRunes) {
			return fmt.Errorf("query %d: legend must be at most %d characters of plain text", i+1, maxLegendRunes)
		}
	}

	t := b.Threshold
	if t == nil {
		return nil
	}
	if (t.Value == nil) == (t.Expr == "") {
		return errors.New("threshold needs either value or expr")
	}
	if utf8.RuneCountInString(t.Expr) > maxExprRunes {
		return fmt.Errorf("threshold expr must be at most %d characters", maxExprRunes)
	}
	if !plainRunes(t.Label, 1, maxLegendRunes) {
		return fmt.Errorf("threshold label must be 1 to %d characters of plain text", maxLegendRunes)
	}
	return nil
}

func (b *Block) validateLimit() error {
	if b.Limit < 0 || b.Limit > MaxLimit {
		return fmt.Errorf("limit must be between 0 and %d", MaxLimit)
	}
	return nil
}

func validateQuery(typ string, q *Query) error {
	if q == nil {
		return fmt.Errorf("query is required by type %s", typ)
	}
	if strings.TrimSpace(q.Expr) == "" || utf8.RuneCountInString(q.Expr) > maxExprRunes {
		return fmt.Errorf("query: expr must be 1 to %d characters", maxExprRunes)
	}
	if !plainRunes(q.Legend, 0, maxLegendRunes) {
		return fmt.Errorf("query: legend must be at most %d characters of plain text", maxLegendRunes)
	}
	return nil
}

func plainRunes(s string, minRunes, maxRunes int) bool {
	n := utf8.RuneCountInString(s)
	return n >= minRunes && n <= maxRunes && IsPlainText(s)
}

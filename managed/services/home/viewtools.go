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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/services/home/view"
)

// The tools that edit the page; their names start with viewToolPrefix.
const (
	viewToolPrefix  = "view_"
	toolSetTitle    = "view_set_title"
	toolSetRange    = "view_set_range"
	toolPutBlock    = "view_put_block"
	toolRemoveBlock = "view_remove_block"
)

type setTitleInput struct {
	Title string `json:"title" jsonschema:"Plain text, 1-80 characters, in the language of the request"`
}

type setRangeInput struct {
	Range string `json:"range" jsonschema:"Whole minutes or hours from 5m to 24h, for example 15m; an empty string removes the page's own range"`
}

type putBlockInput struct {
	Block view.Block `json:"block" jsonschema:"The block; one with the id of a block on the page replaces it"`
	After string     `json:"after,omitempty" jsonschema:"Id of the block a new block goes after; without it a new block goes at the end"`
}

type removeBlockInput struct {
	ID string `json:"id" jsonschema:"Id of the block to remove"`
}

// viewToolParams returns the tools that edit the page, as tools of the model.
func viewToolParams() []anthropic.BetaToolUnionParam {
	return []anthropic.BetaToolUnionParam{
		viewTool[setTitleInput](toolSetTitle, "Sets the title of the page: a few words that name what it answers."),
		viewTool[setRangeInput](toolSetRange, "Gives the page a time range of its own, ending when the request was made, "+
			"or removes it so that the page follows the range of the Home. Blocks added later are checked over the new range. "+
			"Use it only when the user asks for a time range."),
		viewTool[putBlockInput](toolPutBlock, "Adds a block to the page, or replaces the block with the same id in its place. "+
			"PMM checks the block's format and runs its queries once over the page's time range: "+
			"a block whose queries return no data is refused with the reason. "+
			"Types: text (the conclusion, markdown without HTML), timeseries (1-4 MetricsQL queries over time, "+
			"with an optional threshold line), stat (one value and its trend), bars (one value per value of a label), "+
			"top_queries (the top queries of a service in Query Analytics), query (one query of Query Analytics "+
			"with its example and plan), problems (what needs attention, optionally of one service). "+
			"The page has at most 8 blocks."),
		viewTool[removeBlockInput](toolRemoveBlock, "Removes a block from the page."),
	}
}

// viewTool is a tool of the model whose input schema is the JSON schema of T.
func viewTool[T any](name, description string) anthropic.BetaToolUnionParam {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		// T is one of the fixed input types above, whose schemas a test covers.
		panic(fmt.Sprintf("the input schema of %s: %s", name, err))
	}
	schema, err := schemaParam(s)
	if err != nil {
		panic(fmt.Sprintf("the input schema of %s: %s", name, err))
	}
	return anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
		Name:        name,
		Description: anthropic.String(description),
		InputSchema: schema,
	}}
}

// pageBuilder holds the page that the assistant builds and the time window that its blocks are checked over.
type pageBuilder struct {
	view view.View
	// request is the window of the request; window is the current one, which the page's own range sets.
	request window
	window  window
	check   func(ctx context.Context, h http.Header, b *view.Block, w window) error
	l       *logrus.Entry
}

// newPageBuilder starts from a copy of v, or from an empty page when v is nil, checked over v's own range ending
// with w, or over w.
func (s *Service) newPageBuilder(v *view.View, w window) (*pageBuilder, error) {
	p := &pageBuilder{
		view:    view.View{Blocks: []view.Block{}},
		request: w,
		window:  w,
		check:   s.checkBlock,
		l:       s.l,
	}
	if v == nil {
		return p, nil
	}

	p.view = *v
	p.view.WrittenAt = nil
	p.view.Blocks = slices.Clone(v.Blocks)
	err := p.applyRange(v.Range)
	if err != nil {
		return nil, fmt.Errorf("the range of the current page: %w", err)
	}
	return p, nil
}

// applyRange gives the page its own range, which ends with the request window, or the request window for "".
func (p *pageBuilder) applyRange(expr string) error {
	if expr == "" {
		p.view.Range = ""
		p.window = p.request
		return nil
	}
	d, err := view.ParseRange(expr)
	if err != nil {
		return err
	}
	p.view.Range = expr
	p.window = window{From: p.request.To.Add(-d), To: p.request.To}
	return nil
}

// call runs the view tool name with input and returns its result, whether it changed the page and whether it failed.
func (p *pageBuilder) call(ctx context.Context, h http.Header, name string, input json.RawMessage) (string, bool, bool) {
	var text string
	var err error
	switch name {
	case toolSetTitle:
		text, err = p.setTitle(input)
	case toolSetRange:
		text, err = p.setRange(input)
	case toolPutBlock:
		text, err = p.putBlock(ctx, h, input)
	case toolRemoveBlock:
		text, err = p.removeBlock(input)
	default:
		return name + " is not available to the Home assistant.", false, true
	}
	if err != nil {
		return err.Error(), false, true
	}
	return text, true, false
}

// decodeInput decodes the input of a tool into v, refusing fields that v does not have.
func decodeInput(input json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(input))
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err != nil {
		return fmt.Errorf("invalid input: %w", err)
	}
	return nil
}

func (p *pageBuilder) setTitle(input json.RawMessage) (string, error) {
	var in setTitleInput
	err := decodeInput(input, &in)
	if err != nil {
		return "", err
	}
	n := utf8.RuneCountInString(in.Title)
	if n < 1 || n > view.MaxTitleRunes || !view.IsPlainText(in.Title) {
		return "", fmt.Errorf("title must be 1 to %d characters of plain text", view.MaxTitleRunes)
	}
	p.view.Title = in.Title
	return "Set the title.", nil
}

func (p *pageBuilder) setRange(input json.RawMessage) (string, error) {
	var in setRangeInput
	err := decodeInput(input, &in)
	if err != nil {
		return "", err
	}
	err = p.applyRange(in.Range)
	if err != nil {
		return "", err
	}
	if in.Range == "" {
		return "The page follows the range of the Home; " + p.checkedOver(), nil
	}
	return fmt.Sprintf("The page shows the last %s; %s", in.Range, p.checkedOver()), nil
}

// checkedOver says which window the blocks are checked over.
func (p *pageBuilder) checkedOver() string {
	return fmt.Sprintf("blocks are checked from %s to %s.", p.window.From.UTC().Format(time.RFC3339), p.window.To.UTC().Format(time.RFC3339))
}

func (p *pageBuilder) putBlock(ctx context.Context, h http.Header, input json.RawMessage) (string, error) {
	var in putBlockInput
	err := decodeInput(input, &in)
	if err != nil {
		return "", err
	}
	b := in.Block
	err = b.Validate()
	if err != nil {
		return "", err
	}

	i := p.index(b.ID)
	at := len(p.view.Blocks)
	if i < 0 && at >= view.MaxBlocks {
		return "", fmt.Errorf("the page already has %d blocks; replace or remove one", view.MaxBlocks)
	}
	if i < 0 && in.After != "" {
		after := p.index(in.After)
		if after < 0 {
			return "", fmt.Errorf("no block %s", in.After)
		}
		at = after + 1
	}

	err = p.check(ctx, h, &b, p.window)
	if err != nil {
		return "", p.checkFailed(ctx, &b, err)
	}

	if i >= 0 {
		p.view.Blocks[i] = b
		return fmt.Sprintf("Replaced block %s.", b.ID), nil
	}
	p.view.Blocks = slices.Insert(p.view.Blocks, at, b)
	return fmt.Sprintf("Added block %s.", b.ID), nil
}

// checkFailed is the result of a block whose check failed: the data failure, or a generic one when PMM could not check.
func (p *pageBuilder) checkFailed(ctx context.Context, b *view.Block, err error) error {
	ce, ok := errors.AsType[*checkError](err)
	if ok {
		return ce
	}
	if ctx.Err() == nil {
		p.l.WithError(err).WithField("block", b.ID).Warn("Failed to check the data of a Home block.")
	}
	return fmt.Errorf("block %s: PMM could not check its data", b.ID)
}

func (p *pageBuilder) removeBlock(input json.RawMessage) (string, error) {
	var in removeBlockInput
	err := decodeInput(input, &in)
	if err != nil {
		return "", err
	}
	i := p.index(in.ID)
	if i < 0 {
		return "", fmt.Errorf("no block %s", in.ID)
	}
	p.view.Blocks = slices.Delete(p.view.Blocks, i, i+1)
	return fmt.Sprintf("Removed block %s.", in.ID), nil
}

// index returns the position of the block with id on the page, or -1.
func (p *pageBuilder) index(id string) int {
	return slices.IndexFunc(p.view.Blocks, func(b view.Block) bool { return b.ID == id })
}

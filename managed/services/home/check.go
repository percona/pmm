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
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/percona/pmm/managed/services/home/view"
	"github.com/percona/pmm/managed/services/mcp"
)

// window is the time range a view is checked over.
type window struct{ From, To time.Time }

// checkError is a block whose data fails its check; the message says why.
type checkError struct{ msg string }

func (e *checkError) Error() string { return e.msg }

func failBlock(b *view.Block, format string, args ...any) error {
	return &checkError{msg: fmt.Sprintf("block %s: ", b.ID) + fmt.Sprintf(format, args...)}
}

// checkView checks the data of every block of a view, stopping at the first that fails.
func (s *Service) checkView(ctx context.Context, h http.Header, v *view.View, w window) error {
	for i := range v.Blocks {
		err := s.checkBlock(ctx, h, &v.Blocks[i], w)
		if err != nil {
			return err
		}
	}
	return nil
}

// checkBlock runs the queries of a block once and returns a *checkError when its data does not fit the block.
func (s *Service) checkBlock(ctx context.Context, h http.Header, b *view.Block, w window) error {
	switch b.Type {
	case view.TypeTimeseries:
		return s.checkTimeseries(ctx, h, b, w)
	case view.TypeStat:
		p, err := s.runQuery(ctx, h, b, "query", b.Query.Expr, w)
		if err != nil {
			return err
		}
		if p.Series != 1 {
			return failBlock(b, "the query must return one series, it returned %d; aggregate it, for example with sum()", p.Series)
		}
	case view.TypeBars:
		p, err := s.runQuery(ctx, h, b, "query", b.Query.Expr, w)
		if err != nil {
			return err
		}
		for _, sample := range p.Sample {
			_, ok := sample.Labels[b.LabelName]
			if !ok {
				return failBlock(b, "the series have no label %s", b.LabelName)
			}
		}
	case view.TypeTopQueries:
		n, err := s.mcp.CountTopQueries(ctx, h, b.ServiceName, w.From, w.To)
		if err != nil {
			return err
		}
		if n < 1 {
			return failBlock(b, "QAN has no queries for %s in this range", b.ServiceName)
		}
	case view.TypeQuery:
		err := s.mcp.QueryExists(ctx, h, b.ServiceName, b.QueryID, w.From, w.To)
		if errors.Is(err, mcp.ErrNoData) {
			return failBlock(b, "QAN has no query %s for %s in this range", b.QueryID, b.ServiceName)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// runQuery previews expr at the end of the window and turns a missing result or a rejected query into a *checkError.
func (s *Service) runQuery(ctx context.Context, h http.Header, b *view.Block, name, expr string, w window) (mcp.QueryPreview, error) {
	p, err := s.mcp.PreviewQuery(ctx, h, expr, w.To)
	switch {
	case errors.Is(err, mcp.ErrNoData):
		return p, failBlock(b, "%s returned no data: %s", name, expr)
	case errors.Is(err, mcp.ErrBadQuery):
		return p, failBlock(b, "%s failed: %s", name, err)
	case err != nil:
		return p, err
	}
	return p, nil
}

// checkTimeseries checks every query of a chart and its threshold query.
func (s *Service) checkTimeseries(ctx context.Context, h http.Header, b *view.Block, w window) error {
	for i, q := range b.Queries {
		_, err := s.runQuery(ctx, h, b, fmt.Sprintf("query %d", i+1), q.Expr, w)
		if err != nil {
			return err
		}
	}
	if b.Threshold != nil && b.Threshold.Expr != "" {
		p, err := s.runQuery(ctx, h, b, "threshold", b.Threshold.Expr, w)
		if err != nil {
			return err
		}
		if p.Series != 1 {
			return failBlock(b, "the threshold query must return one series, it returned %d; aggregate it, for example with sum()", p.Series)
		}
	}
	return nil
}

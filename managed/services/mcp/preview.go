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

package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"
)

// previewSamples is how many series of a query PreviewQuery returns.
const previewSamples = 3

// ErrNoData is returned by PreviewQuery when the query matches no series.
var ErrNoData = errors.New("query returned no data")

// ErrBadQuery is returned by PreviewQuery when VictoriaMetrics refuses the query itself, for example a syntax error.
var ErrBadQuery = errors.New("query rejected")

// QueryPreview is what a query returns now.
type QueryPreview struct {
	DatasourceUID string          `json:"-"`
	Series        int             `json:"series"`
	Sample        []SeriesPreview `json:"sample"`
}

// SeriesPreview is one series of a QueryPreview.
type SeriesPreview struct {
	Labels map[string]string `json:"labels" jsonschema:"Untrusted. The series labels, from the monitored databases."`
	Value  float64           `json:"value"`
}

// PreviewQuery runs expr as an instant query at a time as the caller and returns the number of series and the first few.
func (s *Service) PreviewQuery(ctx context.Context, h http.Header, expr string, at time.Time) (QueryPreview, error) {
	auth := callerAuthFromHeader(h)
	uid, release, err := s.startMetricsRequests(ctx, auth)
	if err != nil {
		return QueryPreview{}, err
	}
	defer release()

	samples, err := s.api.QueryInstant(ctx, auth, uid, promRequest{Query: expr, Time: at})
	se, ok := errors.AsType[*statusError](err)
	if ok && (se.status == http.StatusBadRequest || se.status == http.StatusUnprocessableEntity) {
		return QueryPreview{}, fmt.Errorf("%w: %w", ErrBadQuery, err)
	}
	if err != nil {
		return QueryPreview{}, fmt.Errorf("run the query: %w", err)
	}
	if len(samples) == 0 {
		return QueryPreview{}, ErrNoData
	}

	p := QueryPreview{DatasourceUID: uid, Series: len(samples), Sample: []SeriesPreview{}}
	for _, m := range samples[:min(previewSamples, len(samples))] {
		v := m.Value
		// JSON cannot carry NaN or Inf.
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = 0
		}
		p.Sample = append(p.Sample, SeriesPreview{Labels: m.Labels, Value: v})
	}
	return p, nil
}

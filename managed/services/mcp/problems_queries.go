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
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/go-openapi/strfmt"
	"golang.org/x/sync/errgroup"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const (
	// A query is slower when its average time over slowerRecent is slowerRatio times that of the slowerBaseline before it.
	slowerRecent   = 15 * time.Minute
	slowerBaseline = time.Hour
	slowerRatio    = 2.0
	// The calls a query needs in each window, and its share of the service's load, to count.
	slowerMinCalls = 10
	slowerMinLoad  = 0.01

	// The busiest services that one call compares, how many at a time, and the busiest queries of each; qan-api2 runs one
	// sparkline query per row.
	slowerServices       = 10
	slowerServicesAtOnce = 2
	slowerQueries        = 20
)

// slowerReport is a report on the load and time of queries or services in [from, to], filtered by labels.
func slowerReport(from, to time.Time, groupBy string, limit int64, labels map[string][]string) qan_service.GetReportBody {
	body := qan_service.GetReportBody{
		PeriodStartFrom: strfmt.DateTime(from),
		PeriodStartTo:   strfmt.DateTime(to),
		GroupBy:         groupBy,
		OrderBy:         "-load",
		Limit:           limit,
		Columns:         slices.Clone(baseColumns),
		MainMetric:      "load",
	}
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		body.Labels = append(body.Labels, &qan_service.GetReportParamsBodyLabelsItems0{Key: key, Value: labels[key]})
	}
	return body
}

// queryProblems lists the queries of the busiest services that became slower.
func (s *Service) queryProblems(ctx context.Context, c *problemsCall) ([]problem, []string, error) {
	names := []string{c.service}
	if c.service == "" {
		report, err := s.api.GetReport(ctx, c.auth, slowerReport(c.now.Add(-slowerRecent), c.now, groupByServiceName, slowerServices, nil))
		if err != nil {
			return nil, nil, err
		}
		names = names[:0]
		for _, row := range report.Rows {
			// The first row is the total, without a dimension. A name that QAN can't take as a filter can't be compared.
			if row.Dimension != "" && checkQANValue(groupByServiceName, row.Dimension) == nil {
				names = append(names, row.Dimension)
			}
		}
	}

	rows := make([][]problem, len(names))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(slowerServicesAtOnce)
	for i, name := range names {
		g.Go(func() error {
			return recoverPanic(s.l.WithField("tool", "pmm_problems"), func() error {
				var err error
				rows[i], err = s.slowerQueries(ctx, c, name)
				return err
			})
		})
	}
	err := g.Wait()
	if err != nil {
		return nil, nil, err
	}
	return slices.Concat(rows...), nil, nil
}

// slowerQueries lists the queries of one service that became slower.
func (s *Service) slowerQueries(ctx context.Context, c *problemsCall, service string) ([]problem, error) {
	split := c.now.Add(-slowerRecent)
	start := split.Add(-slowerBaseline)
	recent, err := s.api.GetReport(ctx, c.auth, slowerReport(split, c.now, groupByQuery, slowerQueries, map[string][]string{groupByServiceName: {service}}))
	if err != nil {
		return nil, err
	}
	var total float64
	candidates := map[string]queryRow{}
	q := &reportQuery{groupBy: groupByQuery}
	engine := c.serviceNamed(service).Engine
	for i, row := range recent.Rows {
		r := q.row(row, i, engine, s.rawSQL)
		switch {
		case i == 0 && row.Dimension == "":
			total = r.Load
		case r.Calls >= slowerMinCalls && r.Load > 0 && r.Load >= total*slowerMinLoad && checkQANValue(groupByQuery, row.Dimension) == nil:
			candidates[row.Dimension] = r
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	// The baseline is read for these queries only: one that was fast then is not among the busiest of that hour.
	ids := slices.Sorted(maps.Keys(candidates))
	baseline, err := s.api.GetReport(ctx, c.auth, slowerReport(start, split, groupByQuery, int64(len(ids)),
		map[string][]string{groupByServiceName: {service}, groupByQuery: ids}))
	if err != nil {
		return nil, err
	}
	var out []problem
	for i, row := range baseline.Rows {
		now, ok := candidates[row.Dimension]
		before := q.row(row, i, engine, s.rawSQL)
		if !ok || before.Calls < slowerMinCalls || before.QueryTimeAvg <= 0 || now.QueryTimeAvg < slowerRatio*before.QueryTimeAvg {
			continue
		}
		svc := c.serviceNamed(service)
		out = append(out, problem{
			Severity: severityWarning,
			Source:   sourceQuery,
			What: fmt.Sprintf("A query is %.1f times slower than in the hour before: %s per call in the last 15 minutes, %s before",
				now.QueryTimeAvg/before.QueryTimeAvg, fmtSeconds(now.QueryTimeAvg), fmtSeconds(before.QueryTimeAvg)),
			ServiceID:   svc.ServiceID,
			ServiceName: service,
			NodeName:    svc.NodeName,
			Value:       &now.QueryTimeAvg,
			QueryID:     row.Dimension,
			Query:       oneLine(now.Fingerprint),
			PMMURL:      qanQueryURL(c.base, row.Dimension, service, start, c.now, ""),
		})
	}
	return out, nil
}

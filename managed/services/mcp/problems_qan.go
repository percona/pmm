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
	"time"

	"github.com/go-openapi/strfmt"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const (
	qanRecent         = 15 * time.Minute
	qanBaseline       = time.Hour
	qanTopQueries     = 50
	qanMinRatio       = 2.0
	qanMinCalls       = 10
	qanMinLoadShare   = 0.01
	qanMaxServices    = 10
	qanFingerprintLen = 60

	qanLatencyMetric = "query_time"
)

// truncate cuts s to n runes, ending it with an ellipsis when it was longer.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func qanReportBody(from, to time.Time, groupBy string, limit int64, labels []*qan_service.GetReportParamsBodyLabelsItems0) qan_service.GetReportBody {
	return qan_service.GetReportBody{
		PeriodStartFrom: strfmt.DateTime(from),
		PeriodStartTo:   strfmt.DateTime(to),
		GroupBy:         groupBy,
		OrderBy:         "-load",
		Limit:           limit,
		Columns:         baseColumns,
		MainMetric:      "load",
		Labels:          labels,
	}
}

// qanQueryStats is a query's call count, average latency and load in one window.
type qanQueryStats struct {
	fingerprint string
	calls       float64
	avg         float64
	load        float64
}

// qanWindowStats reads a queryid report into stats by query, and the total load from its total row.
func qanWindowStats(report *qanReport) (map[string]qanQueryStats, float64) {
	var total float64
	out := make(map[string]qanQueryStats, len(report.Rows))
	for i, row := range report.Rows {
		if i == 0 && row.Dimension == "" {
			total = finite(row.Load)
			continue
		}
		var avg float64
		m, ok := row.Metrics[qanLatencyMetric]
		if ok && m.Stats != nil {
			avg = finite(m.Stats.Avg)
		}
		out[row.Dimension] = qanQueryStats{fingerprint: row.Fingerprint, calls: finite(row.NumQueries), avg: avg, load: finite(row.Load)}
	}
	return out, total
}

// qanProblems lists the queries of the busiest services that are at least qanMinRatio times slower in the last
// qanRecent than in the qanBaseline before it, ran at least qanMinCalls times in each, and are at least
// qanMinLoadShare of the service's load in the last qanRecent.
func (s *Service) qanProblems(ctx context.Context, auth callerAuth, base string, now time.Time) ([]Problem, error) {
	recentFrom := now.Add(-qanRecent)
	baseFrom := recentFrom.Add(-qanBaseline)

	services, err := s.api.GetReport(ctx, auth, qanReportBody(baseFrom, now, "service_name", qanMaxServices, nil))
	if err != nil {
		return nil, fmt.Errorf("failed to list services in QAN: %w", err)
	}

	var out []Problem
	for i, svc := range services.Rows {
		if i == 0 && svc.Dimension == "" {
			continue
		}
		name := svc.Dimension
		labels := []*qan_service.GetReportParamsBodyLabelsItems0{{Key: "service_name", Value: []string{name}}}
		recentReport, err := s.api.GetReport(ctx, auth, qanReportBody(recentFrom, now, groupByQuery, qanTopQueries, labels))
		if err != nil {
			return nil, fmt.Errorf("failed to read recent queries of '%s': %w", name, err)
		}
		baseReport, err := s.api.GetReport(ctx, auth, qanReportBody(baseFrom, recentFrom, groupByQuery, qanTopQueries, labels))
		if err != nil {
			return nil, fmt.Errorf("failed to read baseline queries of '%s': %w", name, err)
		}
		baseline, _ := qanWindowStats(baseReport)
		recentStats, totalLoad := qanWindowStats(recentReport)
		if totalLoad <= 0 {
			continue
		}
		for id, recent := range recentStats {
			prev, ok := baseline[id]
			if !ok || recent.load/totalLoad < qanMinLoadShare || recent.calls < qanMinCalls || prev.calls < qanMinCalls || prev.avg <= 0 {
				continue
			}
			ratio := recent.avg / prev.avg
			if ratio < qanMinRatio {
				continue
			}
			out = append(out, Problem{
				Severity: severityWarning,
				Service:  name,
				What:     capAlertText(fmt.Sprintf("Query %s is %.1f× slower than the previous hour", truncate(recent.fingerprint, qanFingerprintLen), ratio)),
				Source:   sourceQAN,
				URL:      qanQueryURL(base, id, name, baseFrom, now, ""),
			})
		}
	}
	return out, nil
}

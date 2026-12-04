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
	"net/http"
	"time"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

// previewQueries is how many queries CountTopQueries reads, at most.
const previewQueries = 10

// CountTopQueries returns how many queries QAN has for a service in [from, to], not counting the report's total row.
func (s *Service) CountTopQueries(ctx context.Context, h http.Header, serviceName string, from, to time.Time) (int, error) {
	report, err := s.previewReport(ctx, h, serviceName, "", from, to, previewQueries)
	if err != nil {
		return 0, err
	}
	n := len(report.Rows)
	if n > 0 && report.Rows[0].Dimension == "" {
		n--
	}
	return n, nil
}

// QueryExists returns ErrNoData unless QAN has the query of a service in [from, to].
func (s *Service) QueryExists(ctx context.Context, h http.Header, serviceName, queryID string, from, to time.Time) error {
	report, err := s.previewReport(ctx, h, serviceName, queryID, from, to, 1)
	if err != nil {
		return err
	}
	for _, row := range report.Rows {
		if row.Dimension == queryID {
			return nil
		}
	}
	return ErrNoData
}

// previewReport reads a queryid report of one service, and of one query when queryID is set, as the caller.
func (s *Service) previewReport(ctx context.Context, h http.Header, serviceName, queryID string, from, to time.Time, limit int64) (*qanReport, error) {
	auth := callerAuthFromHeader(h)
	release, err := s.startMetrics(auth)
	if err != nil {
		return nil, err
	}
	defer release()

	labels := []*qan_service.GetReportParamsBodyLabelsItems0{{Key: "service_name", Value: []string{serviceName}}}
	if queryID != "" {
		labels = append(labels, &qan_service.GetReportParamsBodyLabelsItems0{Key: groupByQuery, Value: []string{queryID}})
	}
	// Row 0 of a report is the total, so the limit leaves room for it.
	report, err := s.api.GetReport(ctx, auth, qanReportBody(from, to, groupByQuery, limit+1, labels))
	if err != nil {
		return nil, fmt.Errorf("read the QAN report: %w", err)
	}
	return report, nil
}

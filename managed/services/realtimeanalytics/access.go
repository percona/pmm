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

package realtimeanalytics

import (
	"context"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
)

var selectorParser = parser.NewParser(parser.Options{})

// accessFilter holds the label matchers of the caller's access roles, one set per role; nil gives full access.
type accessFilter [][]*labels.Matcher

// newAccessFilter returns the access filter of the caller.
func newAccessFilter(ctx context.Context) (accessFilter, error) {
	selectors, err := grafana.LBACFilters(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to read the access role filters: %v", err)
	}

	var res accessFilter
	for _, selector := range selectors {
		matchers, err := selectorParser.ParseMetricSelector(selector)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "Failed to parse the access role filter '%s': %v", selector, err)
		}

		res = append(res, matchers)
	}

	return res, nil
}

// offers reports whether RTA is offered to the caller for the Service: not for PMM Server's own database, which
// getRTAAgentTypeForService refuses, and only for a Service the caller can see.
func (f accessFilter) offers(q *reform.Querier, service *models.Service) (bool, error) {
	if service.ServiceName == models.PMMServerPostgreSQLServiceName {
		return false, nil
	}

	return f.allows(q, service)
}

// listsSession reports whether the session of the Service is listed: it is in the requested cluster, if any, and the
// caller can see the Service.
func (f accessFilter) listsSession(q *reform.Querier, service *models.Service, clusterName string) (bool, error) {
	if clusterName != "" && service.Cluster != clusterName {
		return false, nil
	}

	return f.allows(q, service)
}

// allows reports whether the caller can see the Service: its labels match every matcher of any role, as its metrics do.
func (f accessFilter) allows(q *reform.Querier, service *models.Service) (bool, error) {
	if f == nil {
		return true, nil
	}

	node, err := models.FindNodeByID(q, service.NodeID)
	if status.Code(err) == codes.NotFound {
		// Removed since the Service was looked up, so the Service is gone too.
		return false, nil
	}
	if err != nil {
		return false, err
	}

	serviceLabels, err := models.MergeLabels(node, service, nil)
	if err != nil {
		return false, err
	}

	for _, matchers := range f {
		if matchesAll(matchers, serviceLabels) {
			return true, nil
		}
	}

	return false, nil
}

func matchesAll(matchers []*labels.Matcher, serviceLabels map[string]string) bool {
	for _, m := range matchers {
		if !m.Matches(serviceLabels[m.Name]) {
			return false
		}
	}

	return true
}

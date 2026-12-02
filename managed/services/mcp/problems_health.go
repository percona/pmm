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
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
)

const datasourceClickHouse = "DATASOURCE_TYPE_CLICKHOUSE"

var (
	// The bool modifier on the last comparison (boolResultRe) makes every series come back as 0 or 1.
	boolResultRe  = regexp.MustCompile(`(>=|<=|==|!=|>|<)\s*bool\b[^<>=!]*$`)
	mathCompareRe = regexp.MustCompile(`^\s*\$(\w+)\s*(>=|<=|==|!=|>|<)\s*(.+?)\s*$`)
)

// fillParams fills the [[ .name ]] placeholders of an alert template expression.
func fillParams(expr string, values map[string]string) (string, error) {
	t, err := template.New("").Option("missingkey=error").Delims("[[", "]]").Parse(expr)
	if err != nil {
		return "", fmt.Errorf("failed to parse expression: %w", err)
	}
	var buf bytes.Buffer
	err = t.Execute(&buf, values)
	if err != nil {
		return "", fmt.Errorf("failed to fill expression placeholders: %w", err)
	}
	return buf.String(), nil
}

func (t alertTemplate) paramDefaults() map[string]string {
	values := make(map[string]string, len(t.Params))
	for _, p := range t.Params {
		switch {
		case p.Float != nil && p.Float.Default != nil:
			values[p.Name] = strconv.FormatFloat(*p.Float.Default, 'f', -1, 64)
		case p.Bool != nil && p.Bool.Default != nil:
			values[p.Name] = strconv.FormatBool(*p.Bool.Default)
		case p.String != nil && p.String.Default != nil:
			values[p.Name] = *p.String.Default
		}
	}
	return values
}

// healthQuery builds the instant query whose non-zero samples are the template's firing series, and whether it is a bool query.
// A template that cannot run as one metrics query (several queries, ClickHouse, another condition) is not ok.
func healthQuery(t alertTemplate) (string, bool, bool, error) {
	values := t.paramDefaults()
	if len(t.Queries) == 0 {
		if strings.TrimSpace(t.Expr) == "" {
			return "", false, false, nil
		}
		query, err := fillParams(t.Expr, values)
		if err != nil {
			return "", false, false, err
		}
		return query, boolResultRe.MatchString(query), true, nil
	}

	if len(t.Queries) != 1 || len(t.Expressions) != 1 {
		return "", false, false, nil
	}
	q, e := t.Queries[0], t.Expressions[0]
	if e.Type != "math" || t.Condition != e.RefID || q.Datasource == datasourceClickHouse {
		return "", false, false, nil
	}
	m := mathCompareRe.FindStringSubmatch(e.Expression)
	if m == nil || m[1] != q.RefID || strings.Contains(m[3], "$") {
		return "", false, false, nil
	}
	expr, err := fillParams(q.Expr, values)
	if err != nil {
		return "", false, false, err
	}
	rhs, err := fillParams(m[3], values)
	if err != nil {
		return "", false, false, err
	}
	return "(" + expr + ") " + m[2] + " " + rhs, false, true, nil
}

// healthProblems evaluates the shipped alert templates now and reports their non-zero samples, one row per template, service and node.
func (s *Service) healthProblems(ctx context.Context, h http.Header, auth callerAuth) ([]Problem, error) {
	templates, err := s.api.AlertTemplates(ctx, auth)
	if err != nil {
		return nil, err
	}
	base := s.publicBaseURL(ctx, h)
	at := s.now()
	var uid string
	var out []Problem
	var attempted, failed int
	for _, t := range templates {
		l := s.l.WithField("template", t.Name)
		query, isBool, ok, err := healthQuery(t)
		if err != nil {
			l.WithError(err).Debug("Alert template cannot be evaluated.")
			continue
		}
		if !ok {
			continue
		}
		if uid == "" {
			uid, err = s.metricsDatasourceUID(ctx, auth)
			if err != nil {
				return nil, err
			}
		}
		attempted++
		samples, err := s.api.QueryInstant(ctx, auth, uid, promRequest{Query: query, Time: at})
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			failed++
			l.WithError(err).Debug("Alert template query failed.")
			continue
		}
		out = append(out, templateProblems(t, isBool, samples, base)...)
	}
	if attempted > 0 && failed == attempted {
		return nil, fmt.Errorf("every alert template query failed (%d)", attempted)
	}
	s.linkHealthServices(ctx, auth, uid, base, out)
	return out, nil
}

// sampleServiceURL links to the dashboard of the service that the labels of a sample name, or returns "" when they do not
// name both the service and its type.
func sampleServiceURL(base string, labels map[string]string) string {
	if labels["service_name"] == "" || labels["service_type"] == "" {
		return ""
	}
	return serviceURL(base, serviceInfo{ServiceName: labels["service_name"], Engine: labels["service_type"], NodeName: labels["node_name"]})
}

// linkHealthServices links the rows of a service whose samples did not name its type, looking the type up in the service list.
func (s *Service) linkHealthServices(ctx context.Context, auth callerAuth, uid, base string, problems []Problem) {
	if !slices.ContainsFunc(problems, func(p Problem) bool { return p.Service != "" && p.URL == "" }) {
		return
	}
	services, err := s.listServicesFrom(ctx, auth, uid, s.lastHour())
	if err != nil {
		s.l.WithError(err).Debug("Services of the health rows cannot be listed.")
		return
	}
	for i, p := range problems {
		named := servicesNamed(services, p.Service)
		if p.URL == "" && len(named) == 1 {
			problems[i].URL = serviceURL(base, named[0])
		}
	}
}

// templateProblems folds the firing samples of one template into one problem per service and node.
// The value is shown only when a single sample fired for that service and node.
func templateProblems(t alertTemplate, isBool bool, samples []metricSample, base string) []Problem {
	type rowKey struct{ service, node string }
	index := map[rowKey]int{}
	var out []Problem
	for _, sample := range samples {
		if sample.Value == 0 {
			continue
		}
		key := rowKey{sample.Labels["service_name"], sample.Labels["node_name"]}
		if i, ok := index[key]; ok {
			out[i].What = capAlertText(cmp.Or(t.Summary, t.Name))
			out[i].URL = cmp.Or(out[i].URL, sampleServiceURL(base, sample.Labels))
			continue
		}
		what := cmp.Or(t.Summary, t.Name)
		if len(t.Params) > 0 && !isBool && !math.IsNaN(sample.Value) {
			what += fmt.Sprintf(" (%.4g)", sample.Value)
		}
		index[key] = len(out)
		out = append(out, Problem{
			Severity:     normalizeSeverity(t.Severity),
			Service:      key.service,
			Node:         key.node,
			What:         capAlertText(what),
			Source:       sourceHealth,
			URL:          sampleServiceURL(base, sample.Labels),
			templateName: t.Name,
		})
	}
	return out
}

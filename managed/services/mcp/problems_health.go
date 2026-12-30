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
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"golang.org/x/sync/errgroup"
)

const (
	templateBuiltIn      = "TEMPLATE_SOURCE_BUILT_IN"
	datasourceClickHouse = "DATASOURCE_TYPE_CLICKHOUSE"

	// Alert templates that one query evaluates, and how many such queries one call runs at a time.
	templatesPerQuery  = 10
	maxTemplateQueries = 2

	// The label that tells which template a series of a query comes from.
	templateLabel = "alert_template"
)

var (
	// The bool modifier on the last comparison makes the value 0 or 1, not the one that was compared.
	boolResult = regexp.MustCompile(`(>=|<=|==|!=|>|<)\s*bool\b[^<>=!]*$`)
	// A math expression that compares one query with a constant or a parameter.
	mathCompare = regexp.MustCompile(`^\s*\$(\w+)\s*(>=|<=|==|!=|>|<)\s*([^$]+?)\s*$`)

	// How a value reads in the unit of the parameter it is compared with.
	unitSuffixes = map[string]string{"PARAM_UNIT_PERCENTAGE": "%", "PARAM_UNIT_SECONDS": " s"}
)

// fillParams fills the [[ .name ]] placeholders of an alert template's expression with the defaults of its parameters.
func (t alertTemplate) fillParams(expr string) (string, error) {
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
	tmpl, err := template.New("").Option("missingkey=error").Delims("[[", "]]").Parse(expr)
	if err != nil {
		return "", fmt.Errorf("failed to parse expression: %w", err)
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, values)
	if err != nil {
		return "", fmt.Errorf("failed to fill expression placeholders: %w", err)
	}
	return buf.String(), nil
}

// expression returns the template's condition as one MetricsQL expression with placeholders, or "" when it is not one:
// it reads ClickHouse, combines several queries or has another kind of condition.
func (t alertTemplate) expression() string {
	if len(t.Queries) == 0 {
		return strings.TrimSpace(t.Expr)
	}
	if len(t.Queries) != 1 || len(t.Expressions) != 1 {
		return ""
	}
	q, e := t.Queries[0], t.Expressions[0]
	m := mathCompare.FindStringSubmatch(e.Expression)
	if q.Datasource == datasourceClickHouse || e.Type != "math" || t.Condition != e.RefID || m == nil || m[1] != q.RefID {
		return ""
	}
	// The line break ends a comment in the query.
	return "(" + q.Expr + "\n) " + m[2] + " " + m[3]
}

// healthCheck is an alert template with its condition, ready to run.
type healthCheck struct {
	template alertTemplate
	query    string
}

// healthProblems evaluates PMM's shipped alert templates now, with their default parameters.
func (s *Service) healthProblems(ctx context.Context, c *problemsCall) ([]problem, []string, error) {
	if c.metricsErr != nil {
		return nil, nil, c.metricsErr
	}
	templates, err := s.api.AlertTemplates(ctx, c.auth)
	if err != nil {
		return nil, nil, err
	}

	l := s.l.WithField("tool", "pmm_problems")
	var checks []healthCheck
	failed := 0
	for _, t := range templates {
		expr := t.expression()
		if t.Source != templateBuiltIn || expr == "" {
			continue
		}
		query, err := t.fillParams(expr)
		if err != nil {
			l.WithField("template", t.Name).Debugf("Alert template cannot be evaluated: %s.", err)
			failed++
			continue
		}
		checks = append(checks, healthCheck{t, query})
	}

	batches := slices.Collect(slices.Chunk(checks, templatesPerQuery))
	rows := make([][]problem, len(batches))
	errs := make([][]error, len(batches))
	var g errgroup.Group
	g.SetLimit(maxTemplateQueries)
	for i, batch := range batches {
		g.Go(func() error {
			err := recoverPanic(l, func() error {
				rows[i], errs[i] = s.runChecks(ctx, c, batch)
				return nil
			})
			if err != nil {
				errs[i] = slices.Repeat([]error{err}, len(batch))
			}
			return nil
		})
	}
	_ = g.Wait()

	queryErrs := slices.Concat(errs...)
	if len(queryErrs) > 0 && len(queryErrs) == len(checks) {
		return nil, nil, queryErrs[0]
	}
	failed += len(queryErrs)
	var partly []string
	if failed > 0 {
		partly = []string{fmt.Sprintf(skippedTemplates, failed, len(checks)+failed-len(queryErrs))}
	}
	return c.ofService(slices.Concat(rows...)), partly, nil
}

// runChecks evaluates the checks in one query, or each in its own when PMM refuses that one, so that a broken check does not
// hide the others. It returns the problems found, and an error for each check that failed.
func (s *Service) runChecks(ctx context.Context, c *problemsCall, checks []healthCheck) ([]problem, []error) {
	samples, err := s.api.QueryInstant(ctx, c.auth, c.uid, promRequest{Query: unionQuery(checks), Time: c.now})
	if err != nil && len(checks) > 1 && (errors.Is(err, errResponseTooLarge) || mapError(err).code == codeInvalidInput) {
		var rows []problem
		var errs []error
		for i := range checks {
			found, failed := s.runChecks(ctx, c, checks[i:i+1])
			rows = append(rows, found...)
			errs = append(errs, failed...)
		}
		return rows, errs
	}
	if err != nil {
		for _, check := range checks {
			s.l.WithField("tool", "pmm_problems").WithField("template", check.template.Name).Debugf("Alert template query failed: %s.", err)
		}
		return nil, slices.Repeat([]error{err}, len(checks))
	}

	byTemplate := map[string][]metricSample{}
	for _, sample := range samples {
		name := sample.Labels[templateLabel]
		byTemplate[name] = append(byTemplate[name], sample)
	}
	var rows []problem
	for _, check := range checks {
		rows = append(rows, c.templateProblems(check.template, boolResult.MatchString(check.query), byTemplate[check.template.Name])...)
	}
	return rows, nil
}

// unionQuery is one query with the series of all the checks, each with the name of its template in templateLabel.
func unionQuery(checks []healthCheck) string {
	parts := make([]string, 0, len(checks))
	for _, check := range checks {
		// The line break ends a comment in the query.
		parts = append(parts, "label_set(("+check.query+"\n), "+strconv.Quote(templateLabel)+", "+strconv.Quote(check.template.Name)+")")
	}
	return "union(" + strings.Join(parts, ", ") + ")"
}

// templateProblems returns one problem per service and node that the template holds for, with the value when only one
// sample does.
func (c *problemsCall) templateProblems(t alertTemplate, isBool bool, samples []metricSample) []problem {
	type key struct{ service, node string }
	index := map[key]int{}
	var out []problem
	summary := oneLine(cmp.Or(t.Summary, t.Name))
	for _, sample := range samples {
		// Grafana takes a zero as "does not hold", for an expression without a bool comparison too.
		if sample.Value == 0 {
			continue
		}
		svc := c.sampleService(sample.Labels)
		k := key{svc.ServiceName, svc.NodeName}
		if i, ok := index[k]; ok {
			out[i].What, out[i].Value = summary, nil
			continue
		}
		p := problem{
			Severity:    normalizeSeverity(t.Severity),
			Source:      sourceHealth,
			What:        summary,
			ServiceID:   svc.ServiceID,
			ServiceName: svc.ServiceName,
			NodeName:    svc.NodeName,
			PMMURL:      serviceURL(c.base, svc),
			template:    t.Name,
		}
		// The value of a template without a parameter is whatever its query returns, such as 1.
		if value := nullable(sample.Value); !isBool && len(t.Params) == 1 && value != nil {
			p.Value = value
			p.What += " (" + fmtNum3(*value) + unitSuffixes[t.Params[0].Unit] + ")"
		}
		index[k] = len(out)
		out = append(out, p)
	}
	return out
}

// sampleService is the service that a sample's labels name, with what the service list knows about it.
func (c *problemsCall) sampleService(labels map[string]string) serviceInfo {
	svc := serviceInfo{
		ServiceID:   labels["service_id"],
		ServiceName: labels["service_name"],
		Engine:      labels["service_type"],
		NodeName:    labels["node_name"],
	}
	known := c.serviceNamed(svc.ServiceName)
	if svc.ServiceID != "" {
		known = c.serviceWithID(svc.ServiceID)
	}
	if known.ServiceID == "" {
		return svc
	}
	known.NodeName = cmp.Or(svc.NodeName, known.NodeName)
	return known
}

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
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The severities of a Problem, from the most to the least severe.
const (
	severityCritical = "critical"
	severityError    = "error"
	severityWarning  = "warning"
	severityNotice   = "notice"
)

// The sources of a Problem.
const (
	sourceAlert   = "alert"
	sourceAdvisor = "advisor"
	sourceHealth  = "health"
	sourceQAN     = "qan"
)

// Problem is one thing that needs attention, from an alert, a shipped alert template evaluated now, an Advisor check or a query that slowed down.
type Problem struct {
	Severity string     `json:"severity" jsonschema:"critical, error, warning or notice."`
	Service  string     `json:"service,omitempty" jsonschema:"Untrusted. The name of the affected service."`
	Node     string     `json:"node,omitempty" jsonschema:"Untrusted. The name of the affected node."`
	What     string     `json:"what" jsonschema:"Untrusted. What is wrong, as the alert or the Advisor check words it."`
	Source   string     `json:"source" jsonschema:"Where the problem comes from: alert, health, advisor or qan."`
	Since    *time.Time `json:"since,omitempty" jsonschema:"When the alert started firing or the check last found the problem."`
	URL      string     `json:"url,omitempty" jsonschema:"Link to the problem in PMM, when it has one."`

	// templateName is the alert template of an alert row.
	templateName string
}

// ProblemsResult is the result of pmm_problems and of GET /v1/home/problems.
type ProblemsResult struct {
	Problems []Problem `json:"problems" jsonschema:"The problems that need attention, the most severe and newest first."`
	Skipped  []string  `json:"skipped,omitempty" jsonschema:"Sources that were not checked: alerts, health, advisors or qan."`
}

func (r ProblemsResult) render() string {
	var lines []string
	if len(r.Problems) == 0 {
		lines = append(lines, "No problems found.")
	}
	for _, p := range r.Problems {
		parts := []string{p.Severity, oneLine(p.What)}
		if p.Service != "" {
			parts = append(parts, "service="+oneLine(p.Service))
		}
		if p.Node != "" {
			parts = append(parts, "node="+oneLine(p.Node))
		}
		parts = append(parts, p.Source)
		if p.Since != nil {
			parts = append(parts, "since "+p.Since.UTC().Format(time.RFC3339))
		}
		if p.URL != "" {
			parts = append(parts, link("View in PMM", p.URL))
		}
		lines = append(lines, "- "+strings.Join(parts, " | "))
	}
	if len(r.Skipped) > 0 {
		lines = append(lines, "Not checked: "+strings.Join(r.Skipped, ", ")+".")
	}
	return strings.Join(lines, "\n")
}

// normalizeSeverity maps an alert label or an Advisor severity to critical, error, warning or notice.
func normalizeSeverity(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "severity_")
	switch s {
	case "emergency", "alert", severityCritical:
		return severityCritical
	case severityError:
		return severityError
	case severityWarning:
		return severityWarning
	default:
		return severityNotice
	}
}

var problemSeverityOrder = []string{severityCritical, severityError, severityWarning, severityNotice}

// sortProblems orders problems by severity, then newest first with rows without a time last, then by service, node and description.
func sortProblems(problems []Problem) {
	slices.SortStableFunc(problems, func(a, b Problem) int {
		c := cmp.Compare(slices.Index(problemSeverityOrder, a.Severity), slices.Index(problemSeverityOrder, b.Severity))
		if c != 0 {
			return c
		}
		switch {
		case a.Since == nil && b.Since != nil:
			return 1
		case a.Since != nil && b.Since == nil:
			return -1
		case a.Since != nil:
			c = b.Since.Compare(*a.Since)
			if c != 0 {
				return c
			}
		}
		return cmp.Or(strings.Compare(a.Service, b.Service), strings.Compare(a.Node, b.Node), strings.Compare(a.What, b.What))
	})
}

// problemSourceTimeout bounds each source of Problems, well below the 60 s after which nginx gives up on the request.
const problemSourceTimeout = 15 * time.Second

// problemSource is one source of problems; its name is what Skipped lists when it fails.
type problemSource struct {
	name  string
	fetch func(ctx context.Context, h http.Header, auth callerAuth) ([]Problem, error)
}

// problemRows is what one source of problems returned.
type problemRows struct {
	rows []Problem
	err  error
}

// Problems lists what needs attention from every source the caller may read, querying the sources at once.
// A source that fails or runs out of time is left out and named in Skipped.
func (s *Service) Problems(ctx context.Context, h http.Header) (ProblemsResult, error) {
	auth := callerAuthFromHeader(h)
	release, err := s.startMetricCall(auth)
	if err != nil {
		return ProblemsResult{}, err
	}
	defer release()

	sources := []problemSource{
		{name: "alerts", fetch: s.alertProblems},
		{name: sourceHealth, fetch: s.healthProblems},
		{name: "advisors", fetch: s.advisorProblems},
		{name: sourceQAN, fetch: func(ctx context.Context, h http.Header, auth callerAuth) ([]Problem, error) {
			return s.qanProblems(ctx, auth, s.publicBaseURL(ctx, h), s.now())
		}},
	}
	results := make([]problemRows, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Go(func() {
			srcCtx, cancel := context.WithTimeout(ctx, s.problemSourceTimeout)
			defer cancel()
			rows, err := src.fetch(srcCtx, h, auth)
			results[i] = problemRows{rows: rows, err: err}
		})
	}
	wg.Wait()

	res := ProblemsResult{Problems: []Problem{}}
	for i, src := range sources {
		err := results[i].err
		if err != nil {
			if ctx.Err() != nil {
				return ProblemsResult{}, err
			}
			res.Skipped = append(res.Skipped, src.name)
			l := s.l.WithField("source", src.name).WithError(err)
			se, ok := errors.AsType[*statusError](err)
			if ok && se.status == http.StatusForbidden {
				l.Debug("Problems source is not allowed for the caller.")
			} else {
				l.Warn("Problems source failed.")
			}
			continue
		}
		res.Problems = append(res.Problems, results[i].rows...)
	}
	res.Problems = dropHealthDuplicates(res.Problems)
	sortProblems(res.Problems)
	return res, nil
}

// dropHealthDuplicates removes the health rows whose alert is already firing for the same template, service and node.
func dropHealthDuplicates(problems []Problem) []Problem {
	type key struct{ template, service, node string }
	firing := map[key]bool{}
	for _, p := range problems {
		if p.Source == sourceAlert && p.templateName != "" {
			firing[key{p.templateName, p.Service, p.Node}] = true
		}
	}
	return slices.DeleteFunc(problems, func(p Problem) bool {
		return p.Source == sourceHealth && firing[key{p.templateName, p.Service, p.Node}]
	})
}

func (s *Service) alertProblems(ctx context.Context, h http.Header, auth callerAuth) ([]Problem, error) {
	alerts, err := s.api.Alerts(ctx, auth)
	if err != nil {
		return nil, err
	}
	base := s.publicBaseURL(ctx, h)
	var out []Problem
	for _, a := range alerts {
		if a.Pending || a.Recovering {
			continue
		}
		p := Problem{
			Severity:     normalizeSeverity(labelValue(a.Labels, "severity")),
			Service:      labelValue(a.Labels, "service_name"),
			Node:         labelValue(a.Labels, "node_name"),
			What:         capAlertText(cmp.Or(a.Annotations["summary"], a.Labels["alertname"])),
			Source:       sourceAlert,
			URL:          alertRuleURL(base, a.RuleUID),
			templateName: labelValue(a.Labels, "template_name"),
		}
		if !a.StartsAt.IsZero() {
			since := a.StartsAt
			p.Since = &since
		}
		out = append(out, p)
	}
	return out, nil
}

// advisorsURL links to the Advisor insights page; it is a path from the root when base is empty.
func advisorsURL(base string) string {
	return strings.TrimRight(base, "/") + "/pmm-ui/advisors/insights"
}

func (s *Service) advisorProblems(ctx context.Context, h http.Header, auth callerAuth) ([]Problem, error) {
	insights, err := s.api.FailedInsights(ctx, auth)
	if err != nil {
		return nil, err
	}
	base := s.publicBaseURL(ctx, h)
	type key struct{ check, service, node string }
	latest := map[key]advisorInsight{}
	for _, in := range insights {
		k := key{in.CheckName, in.ServiceName, in.NodeName}
		prev, ok := latest[k]
		if !ok || in.CheckedAt.After(prev.CheckedAt) {
			latest[k] = in
		}
	}
	var out []Problem
	for _, in := range latest {
		p := Problem{
			Severity: normalizeSeverity(in.Severity),
			Service:  in.ServiceName,
			Node:     in.NodeName,
			What:     capAlertText(cmp.Or(in.Summary, in.CheckName)),
			Source:   sourceAdvisor,
			URL:      advisorsURL(base),
		}
		if !in.CheckedAt.IsZero() {
			since := in.CheckedAt
			p.Since = &since
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) registerProblemsTool(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_problems",
		Title: "Problems that need attention",
		Description: "List what needs attention now: firing alerts, shipped alert templates evaluated now, failed Advisor checks " +
			"and queries slower than in the previous hour, the same list as the PMM Home. " +
			"Each problem has its severity (critical, error, warning or notice), service, node, a description, its source, " +
			"when it started and a link where there is one; the most severe and newest come first. " +
			"A source you may not read, such as Advisors for a Viewer, is left out and named in skipped. Read only.",
		Annotations: readOnly("Problems that need attention"),
	}, s.problems)
}

func (s *Service) problems(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (ProblemsResult, error) {
	return s.Problems(ctx, req.Extra.Header)
}

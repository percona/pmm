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
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"
)

const (
	problemsDefaultLimit = 20
	problemsMaxLimit     = 100

	// Bound of one source of pmm_problems, well below the 60 s after which nginx gives up on the request.
	problemSourceTimeout = 15 * time.Second

	// The look-back of the services and nodes that pmm_problems knows, so that one that stopped today still counts.
	problemsLookback = day

	// The severities of a problem, from the most to the least severe.
	severityCritical = "critical"
	severityError    = "error"
	severityWarning  = "warning"
	severityNotice   = "notice"

	// The sources of a problem.
	sourceAlert   = "alert"
	sourceHealth  = "health"
	sourceAdvisor = "advisor"
	sourceQuery   = "query"

	// Why pmm_problems skipped a source, or a part of it.
	skippedNotAllowed = "your role can't read it"
	skippedTimeout    = "it did not answer in time"
	skippedFailed     = "it failed"
	skippedHidden     = "some results name no service or node that your Access Roles let you read"
	skippedHistory    = "partly checked: there are more results than one call reads, so failed checks may be missing"
	skippedTemplates  = "partly checked: %d of %d alert templates could not be evaluated"

	// Pages of the failed, and of the passed, Advisor results that one call reads.
	maxInsightPages = 5
)

// problemSeverities lists the severities of problems in the order they are listed.
var problemSeverities = []string{severityCritical, severityError, severityWarning, severityNotice}

// problemSources lists the sources of problems in the order they are listed within a severity: what changed now comes before
// what may have been so for long.
var problemSources = []string{sourceAlert, sourceQuery, sourceHealth, sourceAdvisor}

type problemsInput struct {
	ServiceName string `json:"service_name,omitempty" jsonschema:"Keep the problems of this service (from pmm_inventory)"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Maximum problems to return; default 20, maximum 100"`
	Offset      int    `json:"offset,omitempty" jsonschema:"Number of problems to skip, for the next page"`
}

// problem is one thing that needs attention.
type problem struct {
	Severity    string     `json:"severity" jsonschema:"critical, error, warning or notice."`
	Source      string     `json:"source" jsonschema:"alert: firing. health: a shipped alert template holds now. advisor: a failed check. query: slower than before."`
	What        string     `json:"what" jsonschema:"Untrusted. What is wrong, cut at 200 bytes."`
	ServiceID   string     `json:"service_id,omitempty" jsonschema:"The affected service's id, when known."`
	ServiceName string     `json:"service_name,omitempty" jsonschema:"Untrusted. The affected service."`
	NodeName    string     `json:"node_name,omitempty" jsonschema:"Untrusted. The affected node."`
	Value       *float64   `json:"value,omitempty" jsonschema:"health: the value that crossed the threshold. query: average seconds per call in the last 15 minutes."`
	Since       *time.Time `json:"since,omitempty" jsonschema:"alert: when it started firing."`
	QueryID     string     `json:"queryid,omitempty" jsonschema:"The query of a query problem, for pmm_query_detail and pmm_get_explain."`
	Query       string     `json:"query,omitempty" jsonschema:"Untrusted. Its normalized statement, masked or withheld with raw SQL off, cut at 200 bytes."`
	PMMURL      string     `json:"pmm_url,omitempty" jsonschema:"Link to the problem in PMM, when it has one."`

	// template is the alert template that a health problem or an alert comes from.
	template string
	// silenced is set for an alert that a silence mutes.
	silenced bool
}

// skippedSource is a source of pmm_problems that was not read, or not in full.
type skippedSource struct {
	Source string `json:"source" jsonschema:"alert, health, advisor or query."`
	Reason string `json:"reason" jsonschema:"Why it was not checked, or not in full."`
}

// problemsResult is the result of pmm_problems.
type problemsResult struct {
	Problems []problem       `json:"problems" jsonschema:"The problems on this page, the most severe first."`
	Page     page            `json:"page" jsonschema:"Paging of the full list."`
	Skipped  []skippedSource `json:"skipped,omitempty" jsonschema:"Sources that were not checked, or not in full: say so in an answer."`
}

func (r problemsResult) render() string {
	var lines []string
	switch {
	case r.Page.Total == 0:
		lines = append(lines, "No problems found.")
	case len(r.Problems) == 0:
		lines = append(lines, r.Page.pastEnd("problem list"))
	}
	for _, p := range r.Problems {
		parts := []string{p.Severity, p.Source, p.What}
		if p.ServiceName != "" {
			parts = append(parts, "service="+oneLine(p.ServiceName))
		}
		if p.NodeName != "" {
			parts = append(parts, "node="+oneLine(p.NodeName))
		}
		if p.Since != nil {
			parts = append(parts, "since "+p.Since.Format(time.RFC3339))
		}
		if p.QueryID != "" {
			parts = append(parts, "queryid="+oneLine(p.QueryID))
		}
		if p.PMMURL != "" {
			parts = append(parts, link("View in PMM", p.PMMURL))
		}
		lines = append(lines, "- "+strings.Join(parts, " | "))
		if p.Query != "" {
			lines = append(lines, "  "+p.Query)
		}
	}
	for _, skipped := range r.Skipped {
		lines = append(lines, "Skipped: "+skipped.Source+" ("+skipped.Reason+")")
	}
	if m := r.Page.marker(); m != "" {
		lines = append(lines, m)
	}
	return strings.Join(lines, "\n")
}

// normalizeSeverity maps an alert's severity label or an API severity to critical, error, warning or notice.
func normalizeSeverity(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "severity_")
	switch s {
	case "emergency", "alert", severityCritical:
		return severityCritical
	case severityError, severityWarning:
		return s
	default:
		return severityNotice
	}
}

// compareProblems orders problems by severity, then by source, then the newest alert first, then by service, node and text.
func compareProblems(a, b problem) int {
	since := func(p problem) time.Time {
		if p.Since == nil {
			return time.Time{}
		}
		return *p.Since
	}
	return cmp.Or(
		cmp.Compare(slices.Index(problemSeverities, a.Severity), slices.Index(problemSeverities, b.Severity)),
		cmp.Compare(slices.Index(problemSources, a.Source), slices.Index(problemSources, b.Source)),
		since(b).Compare(since(a)),
		strings.Compare(a.ServiceName, b.ServiceName),
		strings.Compare(a.NodeName, b.NodeName),
		strings.Compare(a.What, b.What),
		strings.Compare(a.QueryID, b.QueryID),
	)
}

// accessScope is what the caller's Access Roles let it read, for the sources that PMM does not filter by them. A nil one
// shows everything.
type accessScope struct {
	serviceIDs, serviceNames, nodeNames map[string]bool
	// server is set when the caller can read PMM Server's own series, which name neither a service nor a node.
	server bool
}

// The query that reads, with the look-back's seconds, which services and nodes have up series.
const scopeQuery = "count by (service_id, service_name, node_name) (last_over_time(up[%ds]))"

// shows reports whether the caller may see a problem, by its service, else its node, else as one of PMM Server itself.
func (a *accessScope) shows(p problem) bool {
	switch {
	case a == nil:
		return true
	case p.ServiceID != "":
		return a.serviceIDs[p.ServiceID]
	case p.ServiceName != "":
		return a.serviceNames[p.ServiceName]
	case p.NodeName != "":
		return a.nodeNames[p.NodeName]
	default:
		return a.server
	}
}

// problemsCall is what the sources of one pmm_problems call share.
type problemsCall struct {
	auth callerAuth
	base string
	now  time.Time
	// service is the service the call asks about, empty for all of them.
	service string
	// uid is the metrics datasource, and services the caller's service list; metricsErr says why they are missing.
	uid        string
	services   []serviceInfo
	metricsErr error
	// scope is nil with access control off; scopeErr says why it is not known.
	scope    *accessScope
	scopeErr error
}

// serviceNamed returns the caller's service with the name; the zero value when there is none or several.
func (c *problemsCall) serviceNamed(name string) serviceInfo {
	named := servicesNamed(c.services, name)
	if len(named) != 1 {
		return serviceInfo{}
	}
	return named[0]
}

// serviceWithID returns the caller's service with the id, or the zero value.
func (c *problemsCall) serviceWithID(id string) serviceInfo {
	i := slices.IndexFunc(c.services, func(svc serviceInfo) bool { return svc.ServiceID == id })
	if i < 0 {
		return serviceInfo{}
	}
	return c.services[i]
}

// ofService keeps the problems of the service the call asks about.
func (c *problemsCall) ofService(problems []problem) []problem {
	return slices.DeleteFunc(problems, func(p problem) bool { return c.service != "" && p.ServiceName != c.service })
}

// inScope returns the problems of ofService that the caller may see, with skippedHidden when it left some out.
func (c *problemsCall) inScope(problems []problem) ([]problem, []string, error) {
	if c.scopeErr != nil {
		return nil, nil, c.scopeErr
	}
	problems = c.ofService(problems)
	all := len(problems)
	kept := slices.DeleteFunc(problems, func(p problem) bool { return !c.scope.shows(p) })
	if len(kept) < all {
		return kept, []string{skippedHidden}, nil
	}
	return kept, nil, nil
}

// problemSource is one source of problems. Its fetch also returns why the source was not read in full, if so.
type problemSource struct {
	name  string
	fetch func(ctx context.Context, c *problemsCall) ([]problem, []string, error)
}

func (s *Service) registerProblemsTool(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_problems",
		Title: "Problems that need attention",
		Description: "List what needs attention now, from four sources: firing alerts (silenced ones are left out), PMM's shipped alert templates " +
			"evaluated now whether or not a rule uses them, failed Advisor checks, and queries that ran at least twice as slow in the last 15 " +
			"minutes as in the hour before. Start here when asked what is wrong. " +
			"Each problem has its severity, source, what is wrong, service, node and value when known, an alert's start time, the queryid of a slower query, " +
			"and a link; the most severe come first, and Advisor checks last within a severity. " +
			"A source that your role can't read, that failed or that was checked only in part is named in skipped, " +
			"so an empty list with a skipped source does not mean that all is well. " +
			"Your Access Roles apply. For an alert's labels, description or pending state, use pmm_alerts.",
		Annotations: readOnly("Problems that need attention"),
	}, s.problems)
}

func (s *Service) problems(ctx context.Context, req *mcp.CallToolRequest, in problemsInput) (problemsResult, error) {
	err := checkPage(in.Offset, in.Limit, problemsMaxLimit)
	if err != nil {
		return problemsResult{}, err
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	release, err := s.startMetricCall(ctx, auth)
	if err != nil {
		return problemsResult{}, err
	}
	defer release()

	c, err := s.newProblemsCall(ctx, auth, s.publicBaseURL(ctx, req.Extra.Header), in.ServiceName)
	if err != nil {
		return problemsResult{}, err
	}
	found, skipped, err := s.collectProblems(ctx, c)
	if err != nil {
		return problemsResult{}, err
	}
	paged, pg := paginate(found, in.Offset, in.Limit, problemsDefaultLimit)
	return problemsResult{Problems: append([]problem{}, paged...), Page: pg, Skipped: skipped}, nil
}

// newProblemsCall reads the caller's service list and, with access control on, its scope. A failure of either is left to
// the sources that need it, so that the alerts still show while the metrics are down.
func (s *Service) newProblemsCall(ctx context.Context, auth callerAuth, base, service string) (*problemsCall, error) {
	c := &problemsCall{auth: auth, base: base, now: s.now(), service: service}
	w := window{From: c.now.Add(-problemsLookback), To: c.now}
	c.uid, c.metricsErr = s.metricsDatasourceUID(ctx, auth)
	if c.metricsErr == nil {
		c.services, c.metricsErr = s.listServicesFrom(ctx, auth, c.uid, w)
	}
	if service != "" && c.metricsErr == nil && len(servicesNamed(c.services, service)) == 0 {
		return nil, errNotInList(w, c.now, serviceNamesHint)
	}

	on, err := s.api.AccessControlEnabled(ctx, auth)
	switch {
	case err != nil:
		c.scopeErr = err
	case on && c.metricsErr != nil:
		c.scopeErr = c.metricsErr
	case on:
		c.scope, c.scopeErr = s.accessScope(ctx, c)
	}
	return c, nil
}

// accessScope reads which services and nodes the caller can read, from the up series that PMM filters by its Access Roles.
func (s *Service) accessScope(ctx context.Context, c *problemsCall) (*accessScope, error) {
	query := fmt.Sprintf(scopeQuery, int64(problemsLookback/time.Second))
	samples, err := s.api.QueryInstant(ctx, c.auth, c.uid, promRequest{Query: query, Time: c.now})
	if err != nil {
		return nil, err
	}
	scope := &accessScope{serviceIDs: map[string]bool{}, serviceNames: map[string]bool{}, nodeNames: map[string]bool{}}
	for _, sample := range samples {
		id, name, node := sample.Labels["service_id"], sample.Labels["service_name"], sample.Labels["node_name"]
		switch {
		case id != "" || name != "":
			scope.serviceIDs[id], scope.serviceNames[name] = true, true
		case node != "":
			scope.nodeNames[node] = true
		default:
			scope.server = true
		}
	}
	return scope, nil
}

// collectProblems reads every source at once and returns their problems, sorted, with the sources it could not read in full.
// It fails only when every source does.
func (s *Service) collectProblems(ctx context.Context, c *problemsCall) ([]problem, []skippedSource, error) {
	sources := []problemSource{
		{sourceAlert, s.alertProblems},
		{sourceHealth, s.healthProblems},
		{sourceAdvisor, s.advisorProblems},
		{sourceQuery, s.queryProblems},
	}
	rows := make([][]problem, len(sources))
	partly := make([][]string, len(sources))
	errs := make([]error, len(sources))
	var g errgroup.Group
	for i, src := range sources {
		l := s.l.WithField("tool", "pmm_problems").WithField("source", src.name)
		g.Go(func() error {
			ctx, cancel := context.WithTimeout(ctx, s.problemSourceTimeout)
			defer cancel()
			errs[i] = recoverPanic(l, func() error {
				var err error
				rows[i], partly[i], err = src.fetch(ctx, c)
				return err
			})
			return nil
		})
	}
	_ = g.Wait()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}

	var found []problem
	var skipped []skippedSource
	failed := 0
	for i, src := range sources {
		if errs[i] != nil {
			failed++
			te := mapError(errs[i])
			s.l.WithField("tool", "pmm_problems").WithField("source", src.name).WithField("code", string(te.code)).
				Log(failureLevel(te.code), "Problem source failed.")
			skipped = append(skipped, skippedSource{Source: src.name, Reason: skipReason(te.code)})
			continue
		}
		for _, reason := range partly[i] {
			skipped = append(skipped, skippedSource{Source: src.name, Reason: reason})
		}
		found = append(found, rows[i]...)
	}
	if failed == len(sources) {
		return nil, nil, cmp.Or(errs...)
	}

	found = dropKnownHealth(found)
	found = slices.DeleteFunc(found, func(p problem) bool { return p.silenced })
	slices.SortFunc(found, compareProblems)
	return found, skipped, nil
}

// skipReason says why a source that failed with the code was skipped.
func skipReason(code errorCode) string {
	switch code {
	case codeUnauthorized:
		return skippedNotAllowed
	case codeTimeout:
		return skippedTimeout
	default:
		return skippedFailed
	}
}

// dropKnownHealth removes the health problems whose template already fires an alert, silenced or not, for the same service,
// or for the same node when they name no service.
func dropKnownHealth(problems []problem) []problem {
	type key struct{ template, service, node string }
	keyOf := func(p problem) key {
		if p.ServiceName != "" {
			return key{template: p.template, service: p.ServiceName}
		}
		return key{template: p.template, node: p.NodeName}
	}
	firing := map[key]bool{}
	for _, p := range problems {
		if p.Source == sourceAlert && p.template != "" {
			firing[keyOf(p)] = true
		}
	}
	return slices.DeleteFunc(problems, func(p problem) bool { return p.Source == sourceHealth && firing[keyOf(p)] })
}

// alertProblems lists the firing alerts of the rules the caller's folder permissions let it read, within its Access Roles.
func (s *Service) alertProblems(ctx context.Context, c *problemsCall) ([]problem, []string, error) {
	alerts, err := s.api.Alerts(ctx, c.auth)
	if err != nil {
		return nil, nil, err
	}
	alerts = slices.DeleteFunc(alerts, func(a grafanaAlert) bool { return alertState(a) != alertFiring })
	if len(alerts) == 0 {
		return nil, nil, nil
	}
	err = s.joinSilences(ctx, c.auth, alerts)
	if err != nil {
		// A silenced alert among the others is better than none of them.
		s.l.WithField("tool", "pmm_problems").WithError(err).
			Log(failureLevel(mapError(err).code), "Cannot read silences, silenced alerts are listed.")
	}

	out := make([]problem, 0, len(alerts))
	for _, a := range alerts {
		p := problem{
			Severity:    normalizeSeverity(labelValue(a.Labels, "severity")),
			Source:      sourceAlert,
			What:        oneLine(cmp.Or(a.Annotations["summary"], a.Labels["alertname"])),
			ServiceID:   labelValue(a.Labels, "service_id"),
			ServiceName: labelValue(a.Labels, "service_name"),
			NodeName:    labelValue(a.Labels, "node_name"),
			PMMURL:      alertRuleURL(c.base, a.RuleUID),
			template:    labelValue(a.Labels, "template_name"),
			silenced:    a.Silenced,
		}
		if !a.StartsAt.IsZero() {
			p.Since = &a.StartsAt
		}
		out = append(out, p)
	}
	return c.inScope(out)
}

// insightsURL links to the results of one Advisor check on the insights page.
func insightsURL(base string, in advisorInsight) string {
	q := url.Values{"check": {in.CheckName}}
	if in.ServiceName != "" {
		q.Set("service", in.ServiceName)
	}
	return base + "pmm-ui/advisors/insights?" + q.Encode()
}

// advisorProblems lists the Advisor checks whose latest result is a failure, within the caller's Access Roles. A run that
// could not finish a check says nothing about it, so the result before that run stands.
func (s *Service) advisorProblems(ctx context.Context, c *problemsCall) ([]problem, []string, error) {
	failed, failedCut, err := s.latestFailures(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	failed = s.dropRemoved(ctx, c, failed)
	failed, passedCut, err := s.dropPassed(ctx, c, failed)
	if err != nil {
		return nil, nil, err
	}

	var cut []string
	if failedCut || passedCut {
		cut = []string{skippedHistory}
	}
	if len(failed) == 0 {
		return nil, cut, nil
	}
	out := make([]problem, 0, len(failed))
	for _, in := range failed {
		out = append(out, problem{
			Severity:    normalizeSeverity(in.Severity),
			Source:      sourceAdvisor,
			What:        oneLine(cmp.Or(in.Summary, in.CheckName)),
			ServiceID:   in.ServiceID,
			ServiceName: in.ServiceName,
			NodeName:    in.NodeName,
			PMMURL:      insightsURL(c.base, in),
		})
	}
	shown, hidden, err := c.inScope(out)
	return shown, slices.Concat(cut, hidden), err
}

// checkTarget is what a check runs on.
type checkTarget struct{ check, service, node string }

func (in advisorInsight) target() checkTarget {
	return checkTarget{in.CheckName, in.ServiceID, in.NodeName}
}

// insights returns a page of the results with the status for the service the call asks about.
func (s *Service) insights(ctx context.Context, c *problemsCall, status string, page int) ([]advisorInsight, bool, error) {
	return s.api.Insights(ctx, c.auth, insightsRequest{Status: status, ServiceID: c.serviceNamed(c.service).ServiceID, To: c.now, Page: page})
}

// latestFailures returns every finding of the last failed run of each check, and whether it stopped before the oldest one.
func (s *Service) latestFailures(ctx context.Context, c *problemsCall) ([]advisorInsight, bool, error) {
	last := map[checkTarget]time.Time{}
	var out []advisorInsight
	for page := range maxInsightPages {
		failed, more, err := s.insights(ctx, c, insightFailed, page)
		if err != nil {
			return nil, false, err
		}
		for _, in := range failed {
			at, ok := last[in.target()]
			if !ok {
				at = in.CheckedAt
				last[in.target()] = at
			}
			// The findings of one run of a check share its time.
			if in.CheckedAt.Equal(at) {
				out = append(out, in)
			}
		}
		if !more {
			return out, false, nil
		}
	}
	return out, true, nil
}

// dropPassed removes the failures of the checks that passed since, and those older than the passes that one call reads. It
// reports whether there were such older ones.
func (s *Service) dropPassed(ctx context.Context, c *problemsCall, failed []advisorInsight) ([]advisorInsight, bool, error) {
	last := make(map[checkTarget]time.Time, len(failed))
	for _, in := range failed {
		last[in.target()] = in.CheckedAt
	}

	// The passes are read back to this time.
	readTo := c.now
	unread := len(last) > 0
	for page := 0; unread && page < maxInsightPages; page++ {
		passed, more, err := s.insights(ctx, c, insightOK, page)
		if err != nil {
			return nil, false, err
		}
		for _, in := range passed {
			at, ok := last[in.target()]
			if ok && in.CheckedAt.After(at) {
				delete(last, in.target())
			}
		}
		if !more {
			unread = false
			break
		}
		readTo = passed[len(passed)-1].CheckedAt
		unread = slices.ContainsFunc(slices.Collect(maps.Values(last)), readTo.After)
	}
	if unread {
		maps.DeleteFunc(last, func(_ checkTarget, at time.Time) bool { return readTo.After(at) })
	}
	kept := slices.DeleteFunc(failed, func(in advisorInsight) bool {
		_, ok := last[in.target()]
		return !ok
	})
	return kept, unread, nil
}

// The query that reads which services PMM has. The up series are for a caller whose Access Roles filter by a label that the
// inventory series lack.
const presentQuery = `count by (service_id) (last_over_time({__name__=~"up|pmm_managed_inventory_services|pmm_managed_inventory_agents"}[5m]))`

// dropRemoved removes the results of services that were removed from PMM, which keeps their history. When it can't tell, it
// keeps them all.
func (s *Service) dropRemoved(ctx context.Context, c *problemsCall, failed []advisorInsight) []advisorInsight {
	if len(failed) == 0 || c.metricsErr != nil || c.scopeErr != nil {
		return failed
	}
	samples, err := s.api.QueryInstant(ctx, c.auth, c.uid, promRequest{Query: presentQuery, Time: c.now})
	if err != nil {
		s.l.WithField("tool", "pmm_problems").WithError(err).
			Log(failureLevel(mapError(err).code), "Cannot read which services exist, Advisor results of removed ones are listed.")
		return failed
	}
	present := map[string]bool{}
	for _, sample := range samples {
		if id := sample.Labels["service_id"]; id != "" {
			present[id] = true
		}
	}
	if len(present) == 0 {
		return failed
	}
	return slices.DeleteFunc(failed, func(in advisorInsight) bool {
		// A service that the caller may not read is left to inScope, which reports it.
		return in.ServiceID != "" && !present[in.ServiceID] && c.scope.shows(problem{ServiceID: in.ServiceID})
	})
}

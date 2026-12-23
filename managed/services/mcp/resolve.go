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
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-openapi/strfmt"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const (
	// The not_found text for a service that is not in the caller's service list.
	notInServiceList = "not in your service list (services that sent metrics in the window searched)"

	// The hint of errNotInList for a service given by name or id.
	serviceNamesHint = "; use pmm_inventory to list service names and ids"
	// The note of a result filtered by service when the caller's service list can't be read.
	serviceUncheckedNote = "Your service list could not be read, so PMM did not check that the services in the filter exist: use pmm_inventory to list them."

	// The number of candidate services one getReport asks for.
	resolveReportLimit = 100
	// The number of candidates an ambiguity message names.
	maxListedCandidates = 20

	groupByServiceName = "service_name"
)

// queryRefInput is the input form of queryRef, with string times, so that a bad time is invalid_input.
type queryRefInput struct {
	QueryID    string              `json:"queryid,omitempty" jsonschema:"Query id."`
	ServiceID  string              `json:"service_id,omitempty" jsonschema:"Service id the query ran on."`
	PeriodFrom string              `json:"period_from,omitempty" jsonschema:"Start of the window the query was seen in."`
	PeriodTo   string              `json:"period_to,omitempty" jsonschema:"End of the window the query was seen in."`
	Labels     map[string][]string `json:"labels,omitempty" jsonschema:"The report's filters; keep them as returned."`
}

// resolvedQuery is a query reference resolved to one service in the caller's list.
type resolvedQuery struct {
	Service serviceInfo
	Ref     queryRef
	// Database is the database or schema QAN recorded for the query, empty when it recorded none. When it recorded
	// several, it is the first by name for MySQL, whose EXPLAIN runs in one of them, and empty for the other engines.
	Database string
	// Databases are the distinct databases or schemas QAN recorded for the query, sorted.
	Databases []string
	Tables    []string
	// Example is the stored statement as QAN holds it, empty when QAN has none for this service.
	Example string
	// ExampleTrimmed is set when pmm-agent cut Example at its max-query-length.
	ExampleTrimmed bool
	// MetricsErr is the failure of the metrics call that Database comes from.
	MetricsErr error
	// ExampleErr is the failure of the example call that Example and PostgreSQL's Tables come from.
	ExampleErr error
}

// refFromInput builds a query reference from query_ref or from the flat queryid, service_id and period fields, and
// checks its window and, with checkQANValue, its queryid and service_id.
func refFromInput(ref *queryRefInput, queryID, serviceID, periodFrom, periodTo string, now time.Time) (queryRef, error) {
	flat := queryID != "" || serviceID != "" || periodFrom != "" || periodTo != ""
	var labels map[string][]string
	switch {
	case ref == nil && !flat:
		return queryRef{}, newToolError(codeInvalidInput,
			"pass query_ref, as pmm_top_queries or pmm_query_detail return it, or pass queryid")
	case ref != nil && flat:
		return queryRef{}, newToolError(codeInvalidInput,
			"pass query_ref alone, without queryid, service_id, period_from or period_to; to choose a service, set service_id inside query_ref")
	case ref != nil:
		if ref.QueryID == "" || ref.PeriodFrom == "" || ref.PeriodTo == "" {
			return queryRef{}, newToolError(codeInvalidInput,
				"query_ref needs queryid, period_from and period_to; pass it as pmm_top_queries or pmm_query_detail return it")
		}
		queryID, serviceID, periodFrom, periodTo = ref.QueryID, ref.ServiceID, ref.PeriodFrom, ref.PeriodTo
		labels = ref.Labels
		if _, ok := labels[groupByQuery]; ok {
			return queryRef{}, newToolError(codeInvalidInput, "query_ref.labels cannot filter by %s", groupByQuery)
		}
		err := checkLabels(labels)
		if err != nil {
			return queryRef{}, err
		}
	case queryID == "":
		return queryRef{}, newToolError(codeInvalidInput, "service_id, period_from and period_to need a queryid")
	}

	from, to, err := parseWindow(periodFrom, periodTo, now)
	if err != nil {
		return queryRef{}, err
	}
	err = cmp.Or(checkQANWindow(from, to), checkQANValue("queryid", queryID), checkQANValue("service_id", serviceID))
	if err != nil {
		return queryRef{}, err
	}
	return queryRef{QueryID: queryID, ServiceID: serviceID, PeriodFrom: from, PeriodTo: to, Labels: labels, fromQueryRef: ref != nil}, nil
}

// resolveLive resolves the query of a live-inspection tool's input under one metric-call slot, as the QAN tools take,
// and returns the release of that slot, which the caller calls before the live part.
func (s *Service) resolveLive(
	ctx context.Context, auth callerAuth, in *queryRefInput, queryID, serviceID, periodFrom, periodTo string,
) (*resolvedQuery, func(), error) {
	ref, err := refFromInput(in, queryID, serviceID, periodFrom, periodTo, s.now())
	if err != nil {
		return nil, nil, err
	}
	release, err := s.startLiveLookup(ctx, auth)
	if err != nil {
		return nil, nil, err
	}
	// Deferred so that a lookup that fails or panics gives the slot back; a resolved one hands it to the caller.
	handedOver := false
	defer func() {
		if !handedOver {
			release()
		}
	}()
	resolved, err := s.resolveQuery(ctx, auth, ref)
	if err != nil {
		return nil, nil, err
	}
	handedOver = true
	return resolved, release, nil
}

// resolveQuery finds the one service in the caller's list that the query ran on, with its database, tables and stored
// example, for a reference that refFromInput built.
func (s *Service) resolveQuery(ctx context.Context, auth callerAuth, ref queryRef) (*resolvedQuery, error) {
	w := window{From: ref.PeriodFrom, To: ref.PeriodTo}
	asked, ids, err := s.callerServices(ctx, auth, ref.ServiceID, ref.Labels["service_id"], w)
	if err != nil {
		return nil, err
	}

	candidates, total, err := s.queryCandidates(ctx, auth, ref, asked, ids)
	if err != nil {
		return nil, err
	}

	widen := "pass period_from and period_to covering when it ran, or its query_ref from pmm_top_queries"
	if ref.fromQueryRef {
		widen = "pass a query_ref whose period covers when it ran"
	}
	switch {
	case len(candidates) == 0 && ref.ServiceID != "":
		return nil, newToolError(codeNotFound, "the query was not seen on that service in %s; %s", windowText(w), widen)
	case len(candidates) == 0:
		return nil, newToolError(codeNotFound, "the query was not seen on any of your services in %s%s; %s", windowText(w), listCutHint(w, s.now()), widen)
	case len(candidates) > 1:
		return nil, newToolError(codeInvalidInput, "%s", ambiguousMessage(candidates, total, ref.fromQueryRef))
	}

	svc := candidates[0]
	ref.ServiceID = svc.ServiceID
	out := &resolvedQuery{Service: svc, Ref: ref}

	d, err := s.fetchQueryDetail(ctx, auth, ref, []string{svc.ServiceID})
	if err != nil {
		// Both detail calls failed: a stored plan needs neither, and the paths that use one answer its error.
		d = &queryDetail{metricsErr: err, exampleErr: err}
	}
	out.MetricsErr, out.ExampleErr = d.metricsErr, d.exampleErr

	var schema, database string
	if d.metrics != nil && d.metrics.Metadata != nil {
		m := d.metrics.Metadata
		if m.ServiceName == "" || m.ServiceName == svc.ServiceName {
			schema, database = m.Schema, m.Database
		}
	}
	example := d.example
	if example != nil && example.ServiceID != svc.ServiceID {
		example = nil
	}
	if example != nil {
		out.Example = example.Example
		out.ExampleTrimmed = exampleTrimmed(example.Example, example.IsTruncated != 0)
		if svc.Engine == enginePostgreSQL {
			out.Tables = example.Tables
		}
	}
	switch svc.Engine {
	case engineMySQL:
		out.Databases = metadataValues(schema)
		if len(out.Databases) == 0 && example != nil {
			out.Databases = metadataValues(example.Schema)
		}
	default:
		out.Databases = metadataValues(database)
	}
	if len(out.Databases) == 1 || svc.Engine == engineMySQL && len(out.Databases) > 1 {
		out.Database = out.Databases[0]
	}
	return out, nil
}

// exampleTrimmed reports whether pmm-agent cut a MongoDB example, which it ends with " ...". It also flags an example
// that holds a character of several bytes, so a flagged example counts as cut only when it is not JSON.
func exampleTrimmed(example string, flagged bool) bool {
	return strings.HasSuffix(example, " ...") || (flagged && !json.Valid([]byte(example)))
}

// metadataValues splits a qan:getMetrics metadata value, the distinct values joined with ", ", and drops the empty ones.
func metadataValues(joined string) []string {
	return slices.DeleteFunc(strings.Split(joined, ", "), func(v string) bool { return v == "" })
}

// errNotInList is the not_found for a service outside the service list of the window, naming the window and no service.
func errNotInList(w window, now time.Time, hint string) *toolError {
	span, _ := listSpanText(w, now)
	return newToolError(codeNotFound, "%s; searched %s%s", notInServiceList, span, hint)
}

// listSpanText renders the service list's look-back for the window, and reports whether it is only the window's last 7 days.
func listSpanText(w window, now time.Time) (string, bool) {
	span, cut := listSpan(w, now)
	text := windowText(span)
	switch {
	case cut && span.To.Before(w.To):
		text += ", the last 7 days of the call's window up to now"
	case cut:
		text += ", the last 7 days of the call's window"
	}
	return text, cut
}

// listCutHint names the services searched when the service list covers only the window's last 7 days, and is empty otherwise.
func listCutHint(w window, now time.Time) string {
	span, cut := listSpanText(w, now)
	if !cut {
		return ""
	}
	return "; only services that sent metrics in " + span + ", were searched: for a service that stopped earlier, end the window while it still sent them"
}

// callerServices returns the services of the caller's list that QAN may be asked about, and their ids: the given one,
// which must be in the list, else every one that passes checkQANValue,
// in both cases among only when it is not empty.
func (s *Service) callerServices(ctx context.Context, auth callerAuth, serviceID string, only []string, w window) ([]serviceInfo, []string, error) {
	services, err := s.listServices(ctx, auth, w)
	if err != nil {
		return nil, nil, err
	}
	asked := slices.DeleteFunc(services, func(svc serviceInfo) bool {
		return checkQANValue("service_id", svc.ServiceID) != nil || serviceID != "" && svc.ServiceID != serviceID ||
			len(only) > 0 && !slices.Contains(only, svc.ServiceID)
	})
	if len(asked) == 0 {
		hint := ""
		if serviceID != "" {
			hint = serviceNamesHint
		}
		return nil, nil, errNotInList(w, s.now(), hint)
	}
	ids := make([]string, 0, len(asked))
	for _, svc := range asked {
		ids = append(ids, svc.ServiceID)
	}
	return asked, ids, nil
}

// findService looks a service up in the caller's service list of the window: the one with the id, or without an id,
// the newest one with the name.
func (s *Service) findService(ctx context.Context, auth callerAuth, w window, id, name string) (serviceInfo, error) {
	services, err := s.listServices(ctx, auth, w)
	if err != nil {
		return serviceInfo{}, err
	}
	var found []serviceInfo
	if id == "" && name != "" {
		found = servicesNamed(services, name)
	} else {
		found = slices.DeleteFunc(services, func(svc serviceInfo) bool { return svc.ServiceID != id })
	}
	if len(found) == 0 {
		return serviceInfo{}, errNotInList(w, s.now(), serviceNamesHint)
	}
	return slices.MaxFunc(found, func(a, b serviceInfo) int { return a.LastSeen.Compare(b.LastSeen) }), nil
}

// checkServiceFilter tells an unknown service from one without data, for a result filtered by service ids or names. When
// the result is empty and no value of one of the filters is in the caller's service list of the window, it answers the
// not_found of every service outside the list: the same for a hidden service as for one that doesn't exist. When only some
// values are missing, or when the list can't be read, it returns a note for the result.
func (s *Service) checkServiceFilter(ctx context.Context, auth callerAuth, w window, ids, names []string, empty bool) (string, error) {
	services, err := s.listServices(ctx, auth, w)
	if err != nil {
		s.l.Debugf("Cannot list services, a service filter is not checked: %s.", err)
		return serviceUncheckedNote, nil
	}
	known := func(value string, of func(serviceInfo) string) bool {
		return slices.ContainsFunc(services, func(svc serviceInfo) bool { return of(svc) == value })
	}
	unknownIDs := slices.DeleteFunc(slices.Clone(ids), func(v string) bool {
		return known(v, func(svc serviceInfo) string { return svc.ServiceID })
	})
	unknownNames := slices.DeleteFunc(slices.Clone(names), func(v string) bool {
		return known(v, func(svc serviceInfo) string { return svc.ServiceName })
	})

	noneKnown := len(ids) > 0 && len(unknownIDs) == len(ids) || len(names) > 0 && len(unknownNames) == len(names)
	switch {
	case empty && noneKnown:
		return "", errNotInList(w, s.now(), serviceNamesHint)
	case len(unknownIDs)+len(unknownNames) > 0:
		span, _ := listSpan(w, s.now())
		return fmt.Sprintf("Some services in the filter are not in your service list (services that sent metrics in %s), "+
			"so the report can lack them: use pmm_inventory to list service names and ids.", windowText(span)), nil
	default:
		return "", nil
	}
}

// queryCandidates returns the services of asked, whose ids are ids, that the query was seen on, and the report's total row count.
func (s *Service) queryCandidates(ctx context.Context, auth callerAuth, ref queryRef, asked []serviceInfo, ids []string) ([]serviceInfo, int64, error) {
	filterKeys := ref.filterKeys()
	labels := make([]*qan_service.GetReportParamsBodyLabelsItems0, 0, len(filterKeys)+2) //nolint:mnd // the query and the services
	labels = append(labels,
		&qan_service.GetReportParamsBodyLabelsItems0{Key: groupByQuery, Value: []string{ref.QueryID}},
		&qan_service.GetReportParamsBodyLabelsItems0{Key: "service_id", Value: ids})
	for _, key := range filterKeys {
		labels = append(labels, &qan_service.GetReportParamsBodyLabelsItems0{Key: key, Value: ref.Labels[key]})
	}
	report, err := s.api.GetReport(ctx, auth, qan_service.GetReportBody{
		PeriodStartFrom: strfmt.DateTime(ref.PeriodFrom),
		PeriodStartTo:   strfmt.DateTime(ref.PeriodTo),
		GroupBy:         groupByServiceName,
		OrderBy:         "-load",
		Limit:           resolveReportLimit,
		Columns:         slices.Clone(baseColumns),
		MainMetric:      "load",
		Labels:          labels,
	})
	if err != nil {
		return nil, 0, err
	}

	var out []serviceInfo
	for _, row := range report.Rows {
		if row.Dimension == "" {
			continue
		}
		// QAN's row is by name, so every asked service of that name is a candidate.
		for _, svc := range servicesNamed(asked, row.Dimension) {
			if !slices.ContainsFunc(out, func(o serviceInfo) bool { return o.ServiceID == svc.ServiceID }) {
				out = append(out, svc)
			}
		}
	}
	return out, report.TotalRows, nil
}

// ambiguousMessage lists the candidate services and asks for a service_id where the caller's input form takes one.
func ambiguousMessage(candidates []serviceInfo, total int64, fromQueryRef bool) string {
	names := make([]string, 0, len(candidates))
	for _, svc := range candidates {
		names = append(names, fmt.Sprintf("%s (%s)", svc.ServiceName, svc.ServiceID))
	}
	text := "the query was seen on several services: " + listedNames(names, int(total))
	if fromQueryRef {
		return text + "; set service_id inside query_ref to one of these"
	}
	return text + "; pass service_id to choose one"
}

// listedNames joins names for a message, each on one line and whole, at most maxListedCandidates of them, and when it
// leaves some out, counts the rest of total, or of the names when they are more.
func listedNames(names []string, total int) string {
	listed := make([]string, 0, maxListedCandidates)
	for _, name := range names[:min(len(names), maxListedCandidates)] {
		listed = append(listed, collapseSpace(name))
	}
	text := strings.Join(listed, ", ")
	if len(names) > maxListedCandidates {
		text += fmt.Sprintf(", and %d more", max(total, len(names))-maxListedCandidates)
	}
	return text
}

// windowText renders a window for a message.
func windowText(w window) string {
	return w.From.UTC().Format(time.RFC3339) + " – " + w.To.UTC().Format(time.RFC3339)
}

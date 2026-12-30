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
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-openapi/strfmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

const (
	defaultLimit = 10
	maxLimit     = 100
	groupByQuery = "queryid"

	// Extra columns per pmm_top_queries call, at most.
	maxColumns = 10
	// Longest search text, in characters.
	maxSearchLen = 200
	// Report rows a search with raw SQL off reads from QAN, at most; qan-api2 runs one sparkline query per row.
	maxSearchCandidates = 200
)

// ordering is the QAN sort key and main metric for one order_by value; qan-api2
// sorts query_time by its average and load by its sum.
type ordering struct {
	orderKey   string
	mainMetric string
}

// orderMetrics maps order_by values to a QAN ordering; load and total_query_time
// share a sort key because load is sum(query_time) over the window.
var orderMetrics = map[string]ordering{
	"load":             {orderKey: "load", mainMetric: "load"},
	"total_query_time": {orderKey: "load", mainMetric: "query_time"},
	"avg_query_time":   {orderKey: "query_time", mainMetric: "query_time"},
	"count":            {orderKey: "num_queries", mainMetric: "num_queries"},
}

// groupByDimensions are the qan-api2 dimensions a report can be grouped by.
var groupByDimensions = []string{groupByQuery, "service_name", "database", "schema", "username", "client_host", "application_name", "cmd_type"}

// labelKey matches a label or dimension name; any other name is rejected.
var labelKey = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// baseColumns are on every report row already.
var baseColumns = []string{"load", "num_queries", "query_time"}

type topQueriesInput struct {
	ServiceName string              `json:"service_name,omitempty" jsonschema:"Filter by service name (from pmm_inventory)"`
	ServiceID   string              `json:"service_id,omitempty" jsonschema:"Filter by service id (from pmm_inventory)"`
	PeriodFrom  string              `json:"period_from,omitempty" jsonschema:"Window start: RFC3339 or relative such as now-1h (default 1 h before period_to)"`
	PeriodTo    string              `json:"period_to,omitempty" jsonschema:"Window end: RFC3339 or relative (default now)"`
	GroupBy     string              `json:"group_by,omitempty" jsonschema:"Row dimension, default queryid; the tool description lists the others"`
	Labels      map[string][]string `json:"labels,omitempty" jsonschema:"Filters: a label or dimension name mapped to the values to keep, such as username: [app]"`
	Columns     []string            `json:"columns,omitempty" jsonschema:"Up to 10 more QAN metrics per row; pmm_catalog (kind qan_columns) lists the names"`
	OrderBy     string              `json:"order_by,omitempty" jsonschema:"load (default), total_query_time, avg_query_time, count or a column from pmm_catalog, all highest first. Put + before a column only to see the lowest first"` //nolint:lll
	Offset      int                 `json:"offset,omitempty" jsonschema:"Rows to skip, for paging (default 0)"`
	Limit       int                 `json:"limit,omitempty" jsonschema:"Number of rows, 1-100 (default 10)"`
	Search      string              `json:"search,omitempty" jsonschema:"Rows whose queryid, fingerprint or group_by value has this literal text; 200 characters max"`
}

type queryDetailInput struct {
	QueryRef   *queryRefInput `json:"query_ref,omitempty" jsonschema:"The query_ref of a pmm_top_queries or pmm_query_detail row; pass it alone, or pass queryid"`
	QueryID    string         `json:"queryid,omitempty" jsonschema:"Query id from pmm_top_queries, instead of query_ref"`
	ServiceID  string         `json:"service_id,omitempty" jsonschema:"Restrict to one service id; with queryid"`
	PeriodFrom string         `json:"period_from,omitempty" jsonschema:"Window start: RFC3339 or relative such as now-1h (default 1 h before period_to); with queryid"`
	PeriodTo   string         `json:"period_to,omitempty" jsonschema:"Window end: RFC3339 or relative (default now); with queryid"`
}

// topQueriesResult is the result of pmm_top_queries.
type topQueriesResult struct {
	Rows      []queryRow `json:"rows" jsonschema:"Report rows on this page, in rank order."`
	Page      page       `json:"page" jsonschema:"Paging of the report, which QAN pages; with raw SQL off, this tool pages a search's rows."`
	GroupBy   string     `json:"group_by" jsonschema:"Dimension the rows are grouped by."`
	OrderBy   string     `json:"order_by" jsonschema:"Ranking, as the request gave it."`
	RankOrder string     `json:"rank_order" jsonschema:"Which values the rows start with: highest first, or lowest first when order_by has a +."`
	Window    window     `json:"window" jsonschema:"Time window of the report."`
	PMMURL    string     `json:"pmm_url" jsonschema:"Link to this workload in PMM Query Analytics."`
	Note      string     `json:"note,omitempty" jsonschema:"Set when a search read only the first rows of the report, or a filtered service is unknown or unchecked."`
}

// queryRow is one row of a pmm_top_queries report.
type queryRow struct {
	Rank           int                `json:"rank" jsonschema:"Position in the whole report, 1-based, offset included."`
	Dimension      string             `json:"dimension" jsonschema:"Untrusted. The row's group_by value, such as a queryid or a username; empty when QAN has none."`
	Fingerprint    string             `json:"fingerprint,omitempty" jsonschema:"Untrusted. A queryid row's normalized statement, masked or withheld with raw SQL off."`
	Load           float64            `json:"load" jsonschema:"Query load: total query time divided by the window's length."`
	Calls          float64            `json:"calls" jsonschema:"Number of calls."`
	QueryTimeTotal float64            `json:"query_time_total" jsonschema:"Total query time, in seconds."`
	QueryTimeAvg   float64            `json:"query_time_avg" jsonschema:"Average query time per call, in seconds."`
	Columns        map[string]float64 `json:"columns,omitempty" jsonschema:"Average for avg columns, else sum; order_by column also as name_sum or name_avg."`
	QueryRef       *queryRef          `json:"query_ref,omitempty" jsonschema:"Identifies the query and the window it was read in; on queryid rows."`

	// stats are the requested columns the row has, in request order, for the text.
	stats []columnStat
}

// columnStat is both statistics of one requested column of a report row.
type columnStat struct {
	name     string
	avg, sum float64
}

func (r topQueriesResult) render() string {
	workload := link("Open this workload in PMM QAN", r.PMMURL)
	var text string
	if len(r.Rows) == 0 {
		header := "No queries found for that service / time window."
		if r.Page.Offset > 0 {
			header = r.Page.pastEnd("report")
		}
		text = header + "\n" + windowLine(r.Window) + "\n\n" + workload
	} else {
		lines := make([]string, 0, len(r.Rows))
		for _, row := range r.Rows {
			lines = append(lines, r.renderRow(row))
		}
		text = fmt.Sprintf("Rows %d-%d of %d (group_by=%s, order_by=%s, %s):\n%s\n\n%s",
			r.Page.Offset+1, r.Page.Offset+len(r.Rows), r.Page.Total, r.GroupBy, r.OrderBy, r.RankOrder,
			windowLine(r.Window), strings.Join(lines, "\n"))
		text += "\n\n" + workload
		if m := r.Page.marker(); m != "" {
			text += "\n" + m
		}
	}
	if r.Note != "" {
		text += "\n" + r.Note
	}
	return text
}

// renderRow formats one report row: its dimension, load, calls, total and
// average time, the requested columns, and for queryid rows the fingerprint.
func (r topQueriesResult) renderRow(row queryRow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d. [%s] load=%s calls=%s total=%s avg=%s", row.Rank, cmp.Or(oneLine(row.Dimension), "(empty)"),
		fmtNum3(row.Load), fmtNum(row.Calls), fmtSeconds(row.QueryTimeTotal), fmtSeconds(row.QueryTimeAvg))
	for _, st := range row.stats {
		c, _ := qanColumnByName(st.name)
		ranked := st.name == orderByColumn(r.OrderBy)
		if c.avg || ranked {
			fmt.Fprintf(&b, " %s_avg=%s", st.name, fmtNum3(st.avg))
		}
		if !c.avg || ranked {
			fmt.Fprintf(&b, " %s=%s", st.name, fmtNum3(st.sum))
		}
	}
	if r.GroupBy == groupByQuery {
		b.WriteString("\n" + indentLines(cmp.Or(row.Fingerprint, row.Dimension)))
	}
	return b.String()
}

func (s *Service) registerQANTools(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_top_queries",
		Title: "Top queries by load",
		Description: "Rank queries, or another QAN dimension (group_by: service_name, database, schema, username, client_host, " +
			"application_name, cmd_type), over a time window, from PMM Query Analytics (QAN). order_by load and total_query_time " +
			"rank by total time, avg_query_time by the slowest calls, count by frequency, and a column by its value, all highest " +
			"first: ranked by the total, or by the per-call average for time metrics, as QAN does, and printed as both. A + before the " +
			"column ranks the lowest first instead; rank_order says which one the rows have. " +
			"Rows carry load, calls and timing plus the requested columns; queryid rows (the default) also carry " +
			"the fingerprint, and the queryid goes to pmm_query_detail or pmm_get_explain. Page with offset. The " +
			"names that columns and order_by take are listed by pmm_catalog with kind qan_columns.",
		Annotations: readOnly("Top queries by load"),
	}, s.topQueries)

	addTool(s, server, &mcp.Tool{
		Name:  "pmm_query_detail",
		Title: "Query detail",
		Description: "Fetch the fingerprint, schema, engine and key diagnostic metrics (rows examined/sent, " +
			"no_index_used, full_scan, filesort) plus an example statement for a single query, by its query_ref " +
			"(as pmm_top_queries returns it) or by queryid.",
		Annotations: readOnly("Query detail"),
	}, s.queryDetail)
}

// maxQANWindow is the longest window a QAN call may read.
const maxQANWindow = 30 * day

func checkQANWindow(from, to time.Time) error {
	if to.Sub(from) > maxQANWindow {
		return newToolError(codeInvalidInput, "the window is longer than the cap of %d days: narrow period_from or period_to", int(maxQANWindow/day))
	}
	return nil
}

func (s *Service) topQueries(ctx context.Context, req *mcp.CallToolRequest, in topQueriesInput) (topQueriesResult, error) {
	from, to, err := parseWindow(in.PeriodFrom, in.PeriodTo, s.now())
	if err != nil {
		return topQueriesResult{}, err
	}
	err = checkQANWindow(from, to)
	if err != nil {
		return topQueriesResult{}, err
	}
	q, err := newReportQuery(in, from, to)
	if err != nil {
		return topQueriesResult{}, err
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	release, err := s.startMetrics(ctx, auth)
	if err != nil {
		return topQueriesResult{}, err
	}
	defer release()

	raw := s.rawSQL
	// With raw SQL off, QAN's search also reads text that the caller sees masked or withheld, so this tool matches
	// the search against the rows as shown, and pages them itself.
	visibleSearch := !raw && q.groupBy == groupByQuery && strings.TrimSpace(in.Search) != ""
	body := q.body
	if visibleSearch {
		body.Offset, body.Limit = 0, maxSearchCandidates
		// A ? in the shown fingerprint can stand for a masked literal or comment, so QAN's LIKE reads it as any text.
		body.Search = strings.ReplaceAll(body.Search, "?", "%")
	}
	report, err := s.api.GetReport(ctx, auth, body)
	if err != nil {
		return topQueriesResult{}, err
	}
	w := window{From: from, To: to}
	serviceNote, err := s.checkReportServices(ctx, auth, w, q.labels, report.TotalRows == 0)
	if err != nil {
		return topQueriesResult{}, err
	}
	var engine string
	var engines map[string]string
	if !raw && q.groupBy == groupByQuery && slices.ContainsFunc(report.Rows, func(r qanReportRow) bool { return quotingMatters(r.Fingerprint) }) {
		engine, engines = s.reportEngines(ctx, auth, q, body, report.Rows, w)
	}

	// Confirmed against PMM 3.8.1: rows[0] is the TOTAL aggregate (empty
	// dimension); per-metric stats are nested under <name>.stats. Row.database
	// arrives empty for MySQL rows, so schema comes from pmm_query_detail.
	rows := make([]queryRow, 0, len(report.Rows))
	for i, row := range report.Rows {
		if i == 0 && row.Dimension == "" {
			continue
		}
		rows = append(rows, q.row(row, q.offset+len(rows)+1, cmp.Or(engine, engines[row.Dimension]), raw))
	}
	total := int(report.TotalRows)
	var note string
	if visibleSearch {
		if total > maxSearchCandidates {
			note = fmt.Sprintf("The search read the first %d rows of the report in order_by order; "+
				"narrow the window or the filters to search the rest.", maxSearchCandidates)
		}
		rows = slices.DeleteFunc(rows, func(r queryRow) bool { return !showsSearch(r, in.Search) })
		total = len(rows)
		rows = rows[min(q.offset, total):min(q.offset+int(q.body.Limit), total)]
		for i := range rows {
			rows[i].Rank = q.offset + i + 1
		}
	}
	if q.groupBy == groupByQuery && len(rows) > 0 {
		serviceID := s.pinnedServiceID(ctx, auth, q.labels, w)
		filters := refLabels(q.labels, serviceID)
		for i := range rows {
			if rows[i].Dimension != "" {
				rows[i].QueryRef = &queryRef{QueryID: rows[i].Dimension, ServiceID: serviceID, PeriodFrom: from, PeriodTo: to, Labels: filters}
			}
		}
	}

	return topQueriesResult{
		Rows:      rows,
		Page:      page{Total: total, Offset: q.offset, Limit: int(q.body.Limit), Truncated: q.offset+len(rows) < total},
		GroupBy:   q.groupBy,
		OrderBy:   q.orderBy,
		RankOrder: rankOrder(q.orderBy),
		Window:    w,
		PMMURL:    qanOverviewURL(s.publicBaseURL(ctx, req.Extra.Header), s.pinnedServiceName(ctx, auth, q.labels, w), from, to),
		Note:      strings.TrimSpace(note + " " + serviceNote),
	}, nil
}

// checkReportServices is checkServiceFilter for a report filtered by labels, which QAN answers without the services it
// doesn't know. A report with rows for its one service needs no check.
func (s *Service) checkReportServices(ctx context.Context, auth callerAuth, w window, labels map[string][]string, empty bool) (string, error) {
	ids, names := labels["service_id"], labels[groupByServiceName]
	if len(ids)+len(names) == 0 || !empty && len(ids) < 2 && len(names) < 2 {
		return "", nil
	}
	return s.checkServiceFilter(ctx, auth, w, ids, names, empty)
}

// searchSpace matches the runs of whitespace that qan-api2 reads as one space in a search and a fingerprint.
var searchSpace = regexp.MustCompile(`\s+`)

// showsSearch reports whether a queryid row shows the search text, as qan-api2 matches it: ignoring case and
// reading runs of whitespace as one space, in the queryid or in the fingerprint as shown; a withheld one never matches.
func showsSearch(row queryRow, search string) bool {
	needle := strings.ToLower(searchSpace.ReplaceAllString(strings.TrimSpace(search), " "))
	if strings.Contains(strings.ToLower(row.Dimension), needle) {
		return true
	}
	return row.Fingerprint != withheldFingerprint && strings.Contains(searchSpace.ReplaceAllString(strings.ToLower(row.Fingerprint), " "), needle)
}

// pinnedServiceID returns the id of the one service a report's filters pin, by one service_id or else one service_name
// that names one service of the caller's service list among the filtered service_ids, and "" when they pin none or that lookup fails.
func (s *Service) pinnedServiceID(ctx context.Context, auth callerAuth, labels map[string][]string, w window) string {
	ids := labels["service_id"]
	if len(ids) == 1 {
		return ids[0]
	}
	names := labels["service_name"]
	if len(names) != 1 {
		return ""
	}
	list, err := s.listServices(ctx, auth, w)
	if err != nil {
		s.l.WithField("tool", "pmm_top_queries").Debugf("Cannot list services, query_ref will have no service_id: %s.", err)
		return ""
	}
	named := servicesNamed(list, names[0])
	if len(ids) > 0 {
		named = slices.DeleteFunc(named, func(svc serviceInfo) bool { return !slices.Contains(ids, svc.ServiceID) })
	}
	if len(named) != 1 {
		return ""
	}
	return named[0].ServiceID
}

// pinnedServiceName returns the name of the one service a report's filters pin, which QAN's page takes instead of an id,
// and "" when they pin none or the caller's service list lacks it.
func (s *Service) pinnedServiceName(ctx context.Context, auth callerAuth, labels map[string][]string, w window) string {
	names, ids := labels[groupByServiceName], labels["service_id"]
	if len(names) == 1 {
		return names[0]
	}
	if len(names) > 0 || len(ids) != 1 {
		return ""
	}
	svc, err := s.findService(ctx, auth, w, ids[0], "")
	if err != nil {
		s.l.WithField("tool", "pmm_top_queries").Debugf("Cannot find the service, pmm_url will not name it: %s.", err)
		return ""
	}
	return svc.ServiceName
}

// refLabels are the filters of a report that a query_ref carries: all but the query, and but the service when
// serviceID pins it.
func refLabels(labels map[string][]string, serviceID string) map[string][]string {
	out := maps.Clone(labels)
	delete(out, groupByQuery)
	if serviceID != "" {
		delete(out, "service_id")
		delete(out, "service_name")
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// reportQuery is a validated pmm_top_queries request.
type reportQuery struct {
	groupBy string
	// orderBy is as the caller wrote it.
	orderBy string
	// columns are the extra columns, in request order.
	columns []string
	offset  int
	labels  map[string][]string
	body    qan_service.GetReportBody
}

// newReportQuery validates a pmm_top_queries input and builds its getReport body.
func newReportQuery(in topQueriesInput, from, to time.Time) (*reportQuery, error) {
	q := &reportQuery{groupBy: cmp.Or(in.GroupBy, groupByQuery), orderBy: cmp.Or(in.OrderBy, "load"), offset: in.Offset}
	if !slices.Contains(groupByDimensions, q.groupBy) {
		return nil, newToolError(codeInvalidInput, "group_by must be one of %s; got '%s'", strings.Join(groupByDimensions, ", "), echo(q.groupBy))
	}
	limit := cmp.Or(in.Limit, defaultLimit)
	err := checkPage(in.Offset, limit, maxLimit)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Search) > maxSearchLen {
		return nil, newToolError(codeInvalidInput, "search must be at most %d characters", maxSearchLen)
	}
	columns, err := checkColumns(in.Columns)
	if err != nil {
		return nil, err
	}
	qanOrder, mainMetric, orderColumn, err := parseOrderBy(q.orderBy)
	if err != nil {
		return nil, err
	}
	if orderColumn != "" && !slices.Contains(columns, orderColumn) {
		columns = append(columns, orderColumn)
	}
	q.columns = columns
	q.labels, err = reportLabels(in)
	if err != nil {
		return nil, err
	}

	labels := make([]*qan_service.GetReportParamsBodyLabelsItems0, 0, len(q.labels))
	for _, key := range slices.Sorted(maps.Keys(q.labels)) {
		labels = append(labels, &qan_service.GetReportParamsBodyLabelsItems0{Key: key, Value: q.labels[key]})
	}
	q.body = qan_service.GetReportBody{
		PeriodStartFrom: strfmt.DateTime(from),
		PeriodStartTo:   strfmt.DateTime(to),
		GroupBy:         q.groupBy,
		OrderBy:         qanOrder,
		Offset:          int64(in.Offset),
		Limit:           int64(limit),
		Columns:         append(slices.Clone(baseColumns), columns...),
		MainMetric:      mainMetric,
		Labels:          labels,
		Search:          escapeLike(in.Search),
	}
	return q, nil
}

// escapeLike escapes the backslash, % and _ of a search, which qan-api2 passes to ClickHouse's LIKE, so that each matches itself.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// checkColumns validates the requested columns against the catalogue and drops repeats.
func checkColumns(columns []string) ([]string, error) {
	if len(columns) > maxColumns {
		return nil, newToolError(codeInvalidInput, "columns takes at most %d names; got %d", maxColumns, len(columns))
	}
	out := make([]string, 0, len(columns))
	for _, c := range columns {
		if _, ok := qanColumnByName(c); !ok {
			return nil, newToolError(codeInvalidInput, "unknown column '%s'; pmm_catalog with kind qan_columns lists the valid names", echo(c))
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// orderByColumn is the column of an order_by of the form [+|-]<column>.
func orderByColumn(orderBy string) string {
	name, ascending := strings.CutPrefix(orderBy, "+")
	if ascending {
		return name
	}
	return strings.TrimPrefix(orderBy, "-")
}

// rankOrder says which end of the ranking an order_by that parseOrderBy takes lists first.
func rankOrder(orderBy string) string {
	if strings.HasPrefix(orderBy, "+") {
		return "lowest first"
	}
	return "highest first"
}

// parseOrderBy maps order_by to qan-api2's order_by and main metric: one of the
// four named rankings, or [+|-]<column>, whose column is returned too. Only + ranks
// the lowest first; qan-api2 itself ranks a bare column that way.
func parseOrderBy(orderBy string) (string, string, string, error) {
	if o, ok := orderMetrics[orderBy]; ok {
		return "-" + o.orderKey, o.mainMetric, "", nil
	}
	name := orderByColumn(orderBy)
	if _, ok := qanColumnByName(name); !ok {
		return "", "", "", newToolError(codeInvalidInput,
			"order_by must be load, total_query_time, avg_query_time, count, or a column from pmm_catalog, with a + prefix for lowest first; got '%s'", echo(orderBy))
	}
	if strings.HasPrefix(orderBy, "+") {
		return name, name, name, nil
	}
	return "-" + name, name, name, nil
}

// reportLabels merges the labels input with the service_name and service_id
// shortcuts, and checks every name and value.
func reportLabels(in topQueriesInput) (map[string][]string, error) {
	labels := maps.Clone(in.Labels)
	if labels == nil {
		labels = make(map[string][]string)
	}
	for _, sc := range []struct{ key, value string }{{"service_name", in.ServiceName}, {"service_id", in.ServiceID}} {
		if sc.value == "" {
			continue
		}
		if vals, ok := labels[sc.key]; ok && !slices.Equal(vals, []string{sc.value}) {
			return nil, newToolError(codeInvalidInput, "%s and labels.%s disagree; pass one of them", sc.key, sc.key)
		}
		labels[sc.key] = []string{sc.value}
	}
	err := checkLabels(labels)
	if err != nil {
		return nil, err
	}
	return labels, nil
}

// checkLabels checks every label name and value that goes to QAN.
func checkLabels(labels map[string][]string) error {
	for key, values := range labels {
		if !labelKey.MatchString(key) {
			return newToolError(codeInvalidInput, "label name '%s' must match %s", echo(key), labelKey)
		}
		if len(values) == 0 {
			return newToolError(codeInvalidInput, "labels.%s needs at least one value", echo(key))
		}
		for _, v := range values {
			err := checkQANValue("labels."+echo(key), v)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// row builds one report row: its load, calls, total and average time, the
// requested columns, and for queryid rows the fingerprint, masked unless raw.
func (q *reportQuery) row(row qanReportRow, rank int, engine string, raw bool) queryRow {
	numQueries := finite(row.NumQueries)
	load := finite(row.Load)
	// The row's own num_queries is a uint32 that wraps above 2^32 calls, so the nested sum comes first.
	if nq, ok := row.Metrics["num_queries"]; ok && nq.Stats != nil && finite(nq.Stats.Sum) > 0 {
		numQueries = finite(nq.Stats.Sum)
	}
	var total, avg float64
	if qt, ok := row.Metrics["query_time"]; ok && qt.Stats != nil {
		total = finite(qt.Stats.Sum)
		avg = finite(qt.Stats.Avg)
		if avg == 0 && numQueries > 0 {
			avg = total / numQueries
		}
	}
	if ld, ok := row.Metrics["load"]; ok && ld.Stats != nil && load == 0 {
		load = finite(ld.Stats.SumPerSec)
	}

	r := queryRow{
		Rank:           rank,
		Dimension:      row.Dimension,
		Load:           load,
		Calls:          numQueries,
		QueryTimeTotal: total,
		QueryTimeAvg:   avg,
		Columns:        make(map[string]float64, len(q.columns)),
	}
	for _, name := range q.columns {
		m, ok := row.Metrics[name]
		if slices.Contains(baseColumns, name) || !ok || m.Stats == nil {
			continue
		}
		c, _ := qanColumnByName(name)
		st := columnStat{name: name, avg: finite(m.Stats.Avg), sum: finite(m.Stats.Sum)}
		// QAN sends no average for a count, so it is the sum per call.
		if st.avg == 0 && numQueries > 0 {
			st.avg = st.sum / numQueries
		}
		r.stats = append(r.stats, st)
		r.Columns[name] = st.sum
		if c.avg {
			r.Columns[name] = st.avg
		}
		// QAN ranks a time metric by its average and any other column by its sum, so give the other one too.
		if name == orderByColumn(q.orderBy) {
			if c.avg {
				r.Columns[name+"_sum"] = st.sum
			} else {
				r.Columns[name+"_avg"] = st.avg
			}
		}
	}
	if q.groupBy == groupByQuery {
		r.Fingerprint = fingerprintText(row.Fingerprint, engine, raw)
	}
	return r
}

// queryDetailResult is the result of pmm_query_detail.
type queryDetailResult struct {
	QueryID      string             `json:"queryid" jsonschema:"Query id."`
	Engine       string             `json:"engine,omitempty" jsonschema:"Engine: mysql, postgresql or mongodb."`
	Version      string             `json:"version,omitempty" jsonschema:"Untrusted. Server version, left out when it cannot be read."`
	ServiceName  string             `json:"service_name,omitempty" jsonschema:"Untrusted. Service name."`
	Database     string             `json:"database,omitempty" jsonschema:"Untrusted. Database name; QAN fills it for PostgreSQL and MongoDB."`
	Schema       string             `json:"schema,omitempty" jsonschema:"Untrusted. Schema name; QAN fills it for MySQL."`
	Fingerprint  string             `json:"fingerprint,omitempty" jsonschema:"Untrusted. Normalized statement, masked or withheld when raw SQL is off."`
	Tables       []string           `json:"tables,omitempty" jsonschema:"Untrusted. Tables the stored example reads."`
	Metrics      map[string]float64 `json:"metrics,omitempty" jsonschema:"Key diagnostic metrics by the names the text prints; zero counters are left out."`
	Example      string             `json:"example,omitempty" jsonschema:"Untrusted. Example: raw with raw SQL on, else normalized and masked; left out when withheld."`
	QueryRef     queryRef           `json:"query_ref" jsonschema:"Identifies the query and the window it was read in."`
	Window       window             `json:"window" jsonschema:"Time window of the data."`
	PMMURL       string             `json:"pmm_url" jsonschema:"Link to this query in PMM Query Analytics."`
	Partial      bool               `json:"partial" jsonschema:"Set when qan:getMetrics or qan/query:getExample failed; its error is in metrics_error or example_error."`
	MetricsError *partError         `json:"metrics_error,omitempty" jsonschema:"Failure of qan:getMetrics, which returns the fingerprint, metrics and service."`
	ExampleError *partError         `json:"example_error,omitempty" jsonschema:"Failure of qan/query:getExample, which returns the example and tables."`

	// keyMetrics are Metrics in the order the text prints them.
	keyMetrics []metricValue
	// rawSQL is set when Example is the stored statement rather than its normalized form.
	rawSQL bool
}

func (r queryDetailResult) render() string {
	parts := []string{"queryid: " + r.QueryID, windowLine(r.Window)}
	if r.Engine != "" {
		engine := r.Engine
		if r.Version != "" {
			engine += " " + r.Version
		}
		parts = append(parts, "engine: "+oneLine(engine))
	}
	if r.ServiceName != "" {
		parts = append(parts, "service: "+oneLine(r.ServiceName))
	}
	// QAN fills database for PostgreSQL and MongoDB, schema for MySQL.
	if r.Database != "" {
		parts = append(parts, "database: "+oneLine(r.Database))
	}
	if r.Schema != "" {
		parts = append(parts, "schema: "+oneLine(r.Schema))
	}
	if len(r.Tables) > 0 {
		tables := make([]string, 0, len(r.Tables))
		for _, table := range r.Tables {
			tables = append(tables, oneLine(table))
		}
		parts = append(parts, "tables: "+strings.Join(tables, ", "))
	}
	if r.Fingerprint != "" {
		parts = append(parts, "fingerprint:\n"+indentLines(r.Fingerprint))
	}
	if len(r.keyMetrics) > 0 {
		parts = append(parts, "metrics: "+metricsText(r.keyMetrics))
	}
	if r.Example != "" {
		label := "example (normalized, literals stripped; raw SQL disabled):"
		if r.rawSQL {
			label = "example:"
		}
		parts = append(parts, label+"\n"+fenced("sql", r.Example))
	}
	for _, p := range []struct {
		call string
		err  *partError
	}{{"qan:getMetrics", r.MetricsError}, {"qan/query:getExample", r.ExampleError}} {
		if p.err != nil {
			parts = append(parts, fmt.Sprintf("partial: %s failed (%s)", p.call, p.err.Code))
		}
	}

	parts = append(parts, "", link("View this query in PMM QAN", r.PMMURL))
	return strings.Join(parts, "\n")
}

func (s *Service) queryDetail(ctx context.Context, req *mcp.CallToolRequest, in queryDetailInput) (queryDetailResult, error) {
	ref, err := refFromInput(in.QueryRef, in.QueryID, in.ServiceID, in.PeriodFrom, in.PeriodTo, s.now())
	if err != nil {
		return queryDetailResult{}, err
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	release, err := s.startMetrics(ctx, auth)
	if err != nil {
		return queryDetailResult{}, err
	}
	defer release()

	w := window{From: ref.PeriodFrom, To: ref.PeriodTo}
	asked, serviceIDs, err := s.callerServices(ctx, auth, ref.ServiceID, ref.Labels["service_id"], w)
	if err != nil {
		return queryDetailResult{}, err
	}

	d, err := s.fetchQueryDetail(ctx, auth, ref, serviceIDs)
	if err != nil {
		return queryDetailResult{}, err
	}
	if d.example == nil && (d.metrics == nil || d.fingerprint == "" && len(d.metrics.Metrics) == 0) {
		// The failed call may hold the data, so its error, not not_found, is the answer.
		failed := cmp.Or(d.metricsErr, d.exampleErr)
		if failed != nil {
			return queryDetailResult{}, failed
		}
		hint := listCutHint(w, s.now())
		if hint == "" {
			hint = "; widen period_from or check the id with pmm_top_queries"
		}
		return queryDetailResult{}, newToolError(codeNotFound, "no data for this query in %s%s", windowText(w), hint)
	}
	// qan-api2 joins the names of several services, so only a name of one asked service filters the link, goes in
	// query_ref and reads the version. Without the metrics, the detail is the example's, of the one service it names.
	var named []serviceInfo
	switch {
	case d.metricsErr != nil && d.example != nil && d.example.ServiceID != "":
		named = slices.DeleteFunc(asked, func(svc serviceInfo) bool { return svc.ServiceID != d.example.ServiceID })
	case d.serviceName != "":
		named = servicesNamed(asked, d.serviceName)
	}
	if len(named) == 1 {
		d.serviceID = named[0].ServiceID
		d.serviceName = named[0].ServiceName
		d.linkService = named[0].ServiceName
		d.version = s.serviceVersion(ctx, auth, d.engine, named[0].ServiceID, time.Time{})
	}

	res := d.result(s.rawSQL, s.publicBaseURL(ctx, req.Extra.Header), ref.PeriodFrom, ref.PeriodTo)
	res.QueryRef.Labels = ref.Labels
	return res, nil
}

// queryDetail is the merged view of qan:getMetrics and qan/query:getExample
// for one queryid.
type queryDetail struct {
	queryID string
	engine  string
	version string
	// serviceID is the request's service_id, else the one service the metadata, or without the metrics the example,
	// names; empty when the detail is of several.
	serviceID   string
	serviceName string
	// linkService is the service name the link filters by, empty when the detail is not of one service.
	linkService string
	database    string
	schema      string
	fingerprint string
	tables      []string
	metrics     *queryMetrics
	example     *qan_service.GetQueryExampleOKBodyQueryExamplesItems0
	// metricsErr and exampleErr are the failures of the two QAN calls; at most one is set.
	metricsErr error
	exampleErr error
}

// fetchQueryDetail runs the two QAN calls for the query over its window, each tolerated independently so
// partial data still returns with the other's error; it fails only when both fail.
// Both calls are limited to serviceIDs, which the caller has checked against the service list.
func (s *Service) fetchQueryDetail(ctx context.Context, auth callerAuth, ref queryRef, serviceIDs []string) (*queryDetail, error) {
	filterKeys := ref.filterKeys()
	labels := make([]*qan_service.GetMetricsParamsBodyLabelsItems0, 0, len(filterKeys)+2) //nolint:mnd // the query and the services
	labels = append(labels,
		&qan_service.GetMetricsParamsBodyLabelsItems0{Key: groupByQuery, Value: []string{ref.QueryID}},
		&qan_service.GetMetricsParamsBodyLabelsItems0{Key: "service_id", Value: serviceIDs})
	exampleLabels := make([]*qan_service.GetQueryExampleParamsBodyLabelsItems0, 0, len(filterKeys)+2) //nolint:mnd // the query and the services
	exampleLabels = append(exampleLabels,
		&qan_service.GetQueryExampleParamsBodyLabelsItems0{Key: groupByQuery, Value: []string{ref.QueryID}},
		&qan_service.GetQueryExampleParamsBodyLabelsItems0{Key: "service_id", Value: serviceIDs})
	for _, key := range filterKeys {
		labels = append(labels, &qan_service.GetMetricsParamsBodyLabelsItems0{Key: key, Value: ref.Labels[key]})
		exampleLabels = append(exampleLabels, &qan_service.GetQueryExampleParamsBodyLabelsItems0{Key: key, Value: ref.Labels[key]})
	}

	metrics, metricsErr := s.api.GetMetrics(ctx, auth, qan_service.GetMetricsBody{
		PeriodStartFrom: strfmt.DateTime(ref.PeriodFrom),
		PeriodStartTo:   strfmt.DateTime(ref.PeriodTo),
		FilterBy:        ref.QueryID,
		GroupBy:         groupByQuery,
		Labels:          labels,
		Totals:          false,
	})
	if metricsErr != nil {
		s.l.Debugf("qan:getMetrics failed: %s.", metricsErr)
	}
	examples, exampleErr := s.api.GetQueryExample(ctx, auth, qan_service.GetQueryExampleBody{
		PeriodStartFrom: strfmt.DateTime(ref.PeriodFrom),
		PeriodStartTo:   strfmt.DateTime(ref.PeriodTo),
		FilterBy:        ref.QueryID,
		GroupBy:         groupByQuery,
		Labels:          exampleLabels,
		Limit:           1,
	})
	if exampleErr != nil {
		s.l.Debugf("qan/query:getExample failed: %s.", exampleErr)
	}
	if metricsErr != nil && exampleErr != nil {
		return nil, metricsErr
	}

	d := &queryDetail{queryID: ref.QueryID, serviceID: ref.ServiceID, metrics: metrics, metricsErr: metricsErr, exampleErr: exampleErr}
	if metrics != nil {
		d.fingerprint = metrics.Fingerprint
		// qan-api2 never fills the metadata's service_id, so query_ref takes it from the request or the service list.
		if metrics.Metadata != nil {
			d.database = metrics.Metadata.Database
			d.schema = metrics.Metadata.Schema
			d.serviceName = metrics.Metadata.ServiceName
			d.engine = metrics.Metadata.ServiceType
		}
	}
	if examples != nil && len(examples.QueryExamples) > 0 {
		d.example = examples.QueryExamples[0]
		if d.schema == "" {
			d.schema = d.example.Schema
		}
		if d.engine == "" {
			d.engine = d.example.ServiceType
		}
		d.tables = d.example.Tables
	}
	return d, nil
}

// result builds the detail's result, with the fingerprint and example masked
// unless rawSQL is set, so that both renderings show the same text.
func (d *queryDetail) result(rawSQL bool, base string, from, to time.Time) queryDetailResult {
	r := queryDetailResult{
		QueryID:     d.queryID,
		Engine:      d.engine,
		Version:     d.version,
		ServiceName: d.serviceName,
		Database:    d.database,
		Schema:      d.schema,
		Tables:      d.tables,
		QueryRef:    queryRef{QueryID: d.queryID, ServiceID: d.serviceID, PeriodFrom: from, PeriodTo: to},
		Window:      window{From: from, To: to},
		PMMURL:      qanQueryURL(base, d.queryID, d.linkService, from, to, ""),
		rawSQL:      rawSQL,
	}
	if d.fingerprint != "" {
		r.Fingerprint = fingerprintText(d.fingerprint, d.engine, rawSQL)
	}
	if d.metrics != nil {
		r.keyMetrics = keyMetrics(d.metrics.Metrics, d.engine)
		r.Metrics = make(map[string]float64, len(r.keyMetrics))
		for _, m := range r.keyMetrics {
			r.Metrics[m.name] = m.value
		}
	}

	// With raw SQL off, show the agent's explain_fingerprint (never qan:explainFingerprint, which returns the raw
	// example), masked like a fingerprint, and nothing when it is withheld.
	switch {
	case d.example == nil:
	case rawSQL:
		r.Example = d.example.Example
	default:
		r.Example = fingerprintText(d.example.ExplainFingerprint, d.engine, false)
		if r.Example == withheldFingerprint {
			r.Example = ""
		}
	}

	if d.metricsErr != nil {
		r.MetricsError = partErrorOf(d.metricsErr)
	}
	if d.exampleErr != nil {
		r.ExampleError = partErrorOf(d.exampleErr)
	}
	r.Partial = r.MetricsError != nil || r.ExampleError != nil
	return r
}

// windowLine renders a result's window for its text, in RFC 3339 UTC like the structured window.
func windowLine(w window) string {
	return "Window: " + windowText(w)
}

// checkQANValue rejects a QAN filter value with a quote or a backslash.
func checkQANValue(input, value string) error {
	if strings.ContainsAny(value, `'\`) {
		return newToolError(codeInvalidInput, "%s must not contain a quote (') or a backslash (\\)", input)
	}
	return nil
}

// withheldFingerprint replaces a fingerprint that holds a literal or can't be masked reliably.
const withheldFingerprint = "(fingerprint withheld: it can't be masked reliably, and PMM_MCP_RAW_SQL is off)"

// fingerprintText masks a fingerprint unless raw SQL is on, under its engine's quoting or, if unknown, under both:
// a SQL one with a quoted string is a raw statement and is withheld. A text that starts with "db." and is not of a
// SQL engine is a MongoDB one, withheld unless mongoMaskable.
func fingerprintText(fingerprint, engine string, raw bool) string {
	if raw {
		return fingerprint
	}
	sqlEngine := engine == engineMySQL || engine == enginePostgreSQL
	if strings.HasPrefix(fingerprint, "db.") && !sqlEngine {
		if !mongoMaskable(fingerprint) {
			return withheldFingerprint
		}
		return maskMongoFingerprint(fingerprint)
	}
	var masked string
	var quoted bool
	if sqlEngine {
		masked, quoted = maskSQL(fingerprint, engine == engineMySQL)
	} else {
		masked, quoted = maskEitherQuoting(fingerprint)
	}
	if quoted {
		return withheldFingerprint
	}
	return masked
}

// maskEitherQuoting is maskSQL for a text of unknown engine: a byte is masked when MySQL's or PostgreSQL's quoting
// masks it, and the text is quoted when either finds a quoted string in it.
func maskEitherQuoting(s string) (string, bool) {
	marks := maxMarks(sqlMarks(s, true, false), sqlMarks(s, false, false))
	return renderMarks(s, marks), slices.Contains(marks, stringMark)
}

// quotingMatters reports whether a SQL fingerprint reads differently under MySQL
// and PostgreSQL quoting, so that showing it needs the report's engine.
func quotingMatters(fingerprint string) bool {
	if fingerprint == "" || strings.HasPrefix(fingerprint, "db.") {
		return false
	}
	return fingerprintText(fingerprint, engineMySQL, false) != fingerprintText(fingerprint, enginePostgreSQL, false)
}

// reportEngines returns the engine whose quoting reads every queryid's fingerprint, the report's one SQL engine when
// its filters or QAN's data name one, or that engine for each row but MongoDB's when MongoDB shares the window; else,
// unless the caller filters service_type, "" and each queryid's engine from rowEngines over the report's own request body.
func (s *Service) reportEngines(
	ctx context.Context, auth callerAuth, q *reportQuery, body qan_service.GetReportBody, rows []qanReportRow, w window,
) (string, map[string]string) {
	engine, withMongoDB := s.reportEngine(ctx, auth, q.labels, w)
	if withMongoDB {
		engines := make(map[string]string, len(rows))
		for _, r := range rows {
			if !strings.HasPrefix(r.Fingerprint, "db.") {
				engines[r.Dimension] = engine
			}
		}
		return "", engines
	}
	if _, filtered := q.labels["service_type"]; engine != "" || filtered {
		// A service_type filter is the caller's; rowEngines would replace it.
		return engine, nil
	}
	return "", s.rowEngines(ctx, auth, body, rows)
}

// reportEngine returns the engine of a whole report: its one SQL service_type,
// else the engine of the one service_id it is filtered to, else the only SQL
// engine QAN holds data for in the window, else "". The bool is set when that
// last engine shares the window with MongoDB data, whose rows it doesn't read.
func (s *Service) reportEngine(ctx context.Context, auth callerAuth, labels map[string][]string, w window) (string, bool) {
	if types, ok := labels["service_type"]; ok {
		if len(types) == 1 && (types[0] == engineMySQL || types[0] == enginePostgreSQL) {
			return types[0], false
		}
		return "", false
	}
	// Not a service_name: the service list covers only the window's last 7 days, so it can miss a service of the name.
	ids := labels["service_id"]
	if len(ids) == 1 {
		svc, err := s.findService(ctx, auth, w, ids[0], "")
		if err != nil {
			return "", false
		}
		return svc.Engine, false
	}
	types, err := s.api.QANServiceTypes(ctx, auth, w.From, w.To)
	if err != nil {
		s.l.WithField("tool", "pmm_top_queries").Debugf("qan metrics:getFilters failed: %s.", err)
		return "", false
	}
	withMongoDB := slices.Contains(types, engineMongoDB)
	sqlTypes := slices.DeleteFunc(types, func(t string) bool { return t == engineMongoDB })
	if len(sqlTypes) != 1 {
		return "", false
	}
	return sqlTypes[0], withMongoDB
}

// rowEngines finds each ambiguous queryid's engine with one more report, the
// same one filtered to MySQL: a queryid with all of its calls there is MySQL,
// one absent is PostgreSQL, and one in both stays unknown, so it is withheld.
// A queryid that checkQANValue refuses is not sent, and stays unknown too.
func (s *Service) rowEngines(ctx context.Context, auth callerAuth, body qan_service.GetReportBody, rows []qanReportRow) map[string]string {
	calls := make(map[string]float64)
	var ids []string
	for _, r := range rows {
		if r.Dimension != "" && quotingMatters(r.Fingerprint) && checkQANValue(groupByQuery, r.Dimension) == nil {
			ids = append(ids, r.Dimension)
			calls[r.Dimension] = finite(r.NumQueries)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	body.Labels = append(slices.Clone(body.Labels),
		&qan_service.GetReportParamsBodyLabelsItems0{Key: groupByQuery, Value: ids},
		&qan_service.GetReportParamsBodyLabelsItems0{Key: "service_type", Value: []string{engineMySQL}})
	body.Columns, body.OrderBy, body.MainMetric = []string{"num_queries"}, "-num_queries", "num_queries"
	body.Offset, body.Limit = 0, int64(len(ids))
	mysql, err := s.api.GetReport(ctx, auth, body)
	if err != nil {
		s.l.WithField("tool", "pmm_top_queries").Debugf("qan metrics:getReport for MySQL rows failed: %s.", err)
		return nil
	}

	engines := make(map[string]string, len(ids))
	for _, id := range ids {
		engines[id] = enginePostgreSQL
	}
	for _, r := range mysql.Rows {
		if want, ok := calls[r.Dimension]; ok {
			engines[r.Dimension] = ""
			if finite(r.NumQueries) == want {
				engines[r.Dimension] = engineMySQL
			}
		}
	}
	return engines
}

// metricValue is one named diagnostic metric of pmm_query_detail.
type metricValue struct {
	name  string
	value float64
}

// metricsText renders metrics as name=value pairs, comma-separated.
func metricsText(metrics []metricValue) string {
	pairs := make([]string, 0, len(metrics))
	for _, m := range metrics {
		pairs = append(pairs, m.name+"="+fmtNum3(m.value))
	}
	return strings.Join(pairs, ", ")
}

// keyMetrics returns the diagnostic metrics the triage cares about, in the order the text prints them.
func keyMetrics(m map[string]metricStats, engine string) []metricValue {
	var out []metricValue
	add := func(name, label string, pick func(metricStats) float64, skipZero bool) {
		v, ok := m[name]
		if !ok {
			return
		}
		f := pick(v)
		if skipZero && f == 0 {
			return
		}
		out = append(out, metricValue{name: label, value: f})
	}
	sum := func(v metricStats) float64 { return finite(v.Sum) }
	avg := func(v metricStats) float64 { return finite(v.Avg) }
	add("num_queries", "calls", sum, false)
	add("query_time", "query_time_sum", sum, false)
	add("query_time", "query_time_avg", avg, false)
	// QAN reports 0 for what an engine never records: rows examined outside MySQL, and rows for MongoDB.
	if engine != enginePostgreSQL && engine != engineMongoDB {
		add("rows_examined", "rows_examined_avg", avg, false)
	}
	if engine != engineMongoDB {
		add("rows_sent", "rows_sent_avg", avg, false)
	}
	add("lock_time", "lock_time_sum", sum, true)
	add("no_index_used", "no_index_used", sum, true)
	add("full_scan", "full_scan", sum, true)
	add("filesort", "filesort", sum, true)
	add("tmp_table_on_disk", "tmp_table_on_disk", sum, true)
	add("shared_blks_read", "shared_blks_read_sum", sum, true)
	add("shared_blk_read_time", "shared_blk_read_time_sum", sum, true)
	add("docs_examined", "docs_examined_avg", avg, true)
	add("keys_examined", "keys_examined_avg", avg, true)
	add("docs_returned", "docs_returned_avg", avg, true)
	add("response_length", "response_length_avg", avg, true)
	add("storage_bytes_read", "storage_bytes_read_avg", avg, true)
	add("locks_global_acquire_count_read_shared", "locks_global_acquire_count_read_shared", sum, true)
	return out
}

// serviceVersion reads one service's version at a time, now when zero, from the exporter metric for its
// engine; any failure returns "".
func (s *Service) serviceVersion(ctx context.Context, auth callerAuth, engine, serviceID string, at time.Time) string {
	vm, ok := versionMetrics[engine]
	if !ok {
		return ""
	}
	samples, err := s.queryMetrics(ctx, auth, vm.metric+`{service_id="`+escapeLabel(serviceID)+`"}`, at)
	if err != nil || len(samples) == 0 {
		return ""
	}
	return samples[0].Labels[vm.label]
}

// escapeLabel escapes a value used inside a PromQL label matcher.
func escapeLabel(v string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v)
}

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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/percona/pmm/api/actions/v1/json/client/actions_service"
)

const (
	// DefaultActionTimeout bounds one pmm_get_explain, pmm_get_schema or pmm_client_connections call.
	DefaultActionTimeout = 15 * time.Second

	pollInitialDelay = 300 * time.Millisecond
	pollMaxDelay     = 2 * time.Second
	cancelTimeout    = 5 * time.Second
	pollBackoff      = 1.5

	formatJSON        = "json"
	formatTraditional = "traditional"
	// The format of pg_stat_monitor's stored plans.
	formatText = "text"

	livePlanNote = "Live plan: what the database would choose now, not during the window."
	// QAN keeps no time for a stored plan and returns any one recorded for the query and service.
	storedPlanNote = "Stored plan: one that pg_stat_monitor recorded for this query, at a time QAN doesn't keep, so possibly outside the window."
	// The note of tables found in a live MySQL plan.
	liveTablesNote = "Tables found in a live plan: what the database would choose now, not during the window."

	infoDefinition = "definition"
	infoIndexes    = "indexes"
	infoAll        = "all"

	// Tables per pmm_get_schema call, at most.
	maxSchemaTables = 10
	// Actions in flight per call, at most, so that one call cannot flood a pmm-agent.
	maxActionsInFlight = 4

	kiB = 1 << 10
	// Bytes of a plan body, at most.
	maxPlanBytes = 64 * kiB
	// Bytes of an action's output or a stored plan that are parsed and masked, at most: 64 times the body cap, far
	// above any real plan, and the 4 MiB other API reads stop at; masking that much takes under a second.
	maxPlanInputBytes = 4 << 20
	// Bytes of one table's definition, and of its indexes, at most.
	maxTableTextBytes = 32 * kiB
)

type explainInput struct {
	QueryRef     *queryRefInput `json:"query_ref,omitempty" jsonschema:"The query_ref of a pmm_top_queries or pmm_query_detail row; pass it alone, or pass queryid"`
	QueryID      string         `json:"queryid,omitempty" jsonschema:"Query id from pmm_top_queries, instead of query_ref"`
	ServiceID    string         `json:"service_id,omitempty" jsonschema:"Service id from pmm_inventory; needed only when the queryid ran on several of your services"`
	PeriodFrom   string         `json:"period_from,omitempty" jsonschema:"Window start: RFC3339 or relative such as now-1h (default 1 h before period_to); with queryid"`
	PeriodTo     string         `json:"period_to,omitempty" jsonschema:"Window end: RFC3339 or relative (default now); with queryid"`
	Database     string         `json:"database,omitempty" jsonschema:"MySQL: schema to run the EXPLAIN in; default the one QAN recorded, of several the first by name"`
	Placeholders []string       `json:"placeholders,omitempty" jsonschema:"Values for ? placeholders in the fingerprint, in order; MySQL only"`
	Format       string         `json:"format,omitempty" jsonschema:"json (default) or traditional; MySQL only"`
}

type schemaInput struct {
	QueryRef     *queryRefInput `json:"query_ref,omitempty" jsonschema:"The query_ref of a pmm_top_queries or pmm_query_detail row; pass it alone, or pass queryid"`
	QueryID      string         `json:"queryid,omitempty" jsonschema:"Query id from pmm_top_queries, instead of query_ref, to fetch its tables"`
	ServiceID    string         `json:"service_id,omitempty" jsonschema:"Service id from pmm_inventory; with tables, or when a queryid ran on several services"`
	PeriodFrom   string         `json:"period_from,omitempty" jsonschema:"Window start: RFC3339 or relative such as now-1h (default 1 h before period_to); with queryid"`
	PeriodTo     string         `json:"period_to,omitempty" jsonschema:"Window end: RFC3339 or relative (default now); with queryid"`
	Database     string         `json:"database,omitempty" jsonschema:"Database / schema name; with service_id and tables"`
	Tables       []string       `json:"tables,omitempty" jsonschema:"1 to 10 table names; with service_id and database"`
	Placeholders []string       `json:"placeholders,omitempty" jsonschema:"Values for ? placeholders in the fingerprint, in order; MySQL, with query_ref or queryid"`
	InfoTypes    string         `json:"info_types,omitempty" jsonschema:"definition (default), indexes or all"`
}

// explainResult is the result of pmm_get_explain.
type explainResult struct {
	Engine      string    `json:"engine" jsonschema:"Engine: mysql, postgresql or mongodb."`
	ServiceName string    `json:"service_name" jsonschema:"Untrusted. Service name."`
	Database    string    `json:"database,omitempty" jsonschema:"Untrusted. MySQL: schema the EXPLAIN ran in; left out when neither the call nor QAN named one."`
	Format      string    `json:"format" jsonschema:"Plan format: json or traditional for MySQL, json for MongoDB, text for a PostgreSQL stored plan."`
	Plan        string    `json:"plan" jsonschema:"Untrusted. Execution plan, its literals masked when raw SQL is off; cut at 64 KiB."`
	Truncated   bool      `json:"truncated" jsonschema:"Set when the plan was cut at 64 KiB."`
	Live        bool      `json:"live" jsonschema:"Set when the PMM agent produced the plan now (MySQL, MongoDB); unset for pg_stat_monitor's stored plan."`
	Note        string    `json:"note,omitempty" jsonschema:"Live plan: chosen now. Stored plan: can be from outside the window. Names a query's other schemas."`
	QueryRef    *queryRef `json:"query_ref,omitempty" jsonschema:"Identifies the query and the window it was read in."`
	PMMURL      string    `json:"pmm_url" jsonschema:"Link to the query in PMM Query Analytics."`

	// planID is pg_stat_monitor's id of a stored plan.
	planID string
}

func (r explainResult) render() string {
	header := fmt.Sprintf("EXPLAIN (%s, %s %s", r.Format, r.Engine, oneLine(r.ServiceName))
	if r.Database != "" {
		header += ", schema " + oneLine(r.Database)
	}
	header += "):"
	if !r.Live {
		header = "Stored plan (pg_stat_monitor, planid " + r.planID + "):"
	}
	text := header + "\n" + fenced("", r.Plan)
	if r.Truncated {
		text += "\n" + cutNote("plan", maxPlanBytes)
	}
	if r.Note != "" {
		text += "\n" + r.Note
	}
	return text + "\n\n" + link("View this query in PMM QAN", r.PMMURL)
}

// schemaResult is the result of pmm_get_schema.
type schemaResult struct {
	Tables  []tableResult `json:"tables" jsonschema:"The tables, in input order, or in the order of the plan (MySQL) or QAN (PostgreSQL) for a query."`
	Partial bool          `json:"partial" jsonschema:"Set when some actions failed and others succeeded; a table's failures are in definition_error and indexes_error."`

	// The query forms set these.
	Unresolved []string  `json:"unresolved,omitempty" jsonschema:"Untrusted. Plan names not tied to a table, such as derived tables, CTEs and unions; not fetched."`
	NotFetched []string  `json:"not_fetched,omitempty" jsonschema:"Untrusted. Tables past the 10-table cap: database.table, in plan (MySQL) or QAN (PostgreSQL) order."`
	QueryRef   *queryRef `json:"query_ref,omitempty" jsonschema:"Identifies the query and the window it was read in; set when the tables come from a query."`
	Note       string    `json:"note,omitempty" jsonschema:"Set when the tables come from a live plan, which is chosen now; names the query's other schemas."`

	// definitions and indexes are the parts info_types asked for.
	definitions, indexes bool
	// service is the tables' service; the text names it when they come from a query.
	service serviceInfo
}

// tableResult is one table of a pmm_get_schema result.
type tableResult struct {
	Database        string     `json:"database" jsonschema:"Untrusted. Database name."`
	Name            string     `json:"name" jsonschema:"Untrusted. Table name."`
	Definition      string     `json:"definition" jsonschema:"Untrusted. The table's DDL, cut at 32 KiB; empty when not asked for or when it failed."`
	Indexes         string     `json:"indexes" jsonschema:"Untrusted. The table's indexes, cut at 32 KiB; empty when not asked for or when it failed."`
	Truncated       bool       `json:"truncated" jsonschema:"Set when the definition or the indexes were cut at 32 KiB."`
	DefinitionError *partError `json:"definition_error,omitempty" jsonschema:"Failure of the action that reads the table's DDL."`
	IndexesError    *partError `json:"indexes_error,omitempty" jsonschema:"Failure of the action that reads the table's indexes."`

	// definitionCut and indexesCut tell which text Truncated is about.
	definitionCut, indexesCut bool
}

func (r schemaResult) render() string {
	var parts []string
	if r.QueryRef != nil {
		parts = append(parts, "queryid: "+r.QueryRef.QueryID+"\n"+windowLine(window{From: r.QueryRef.PeriodFrom, To: r.QueryRef.PeriodTo})+
			"\nservice: "+oneLine(r.service.ServiceName)+" ("+r.service.Engine+")")
		if len(r.Tables) == 0 {
			parts = append(parts, "No base table found in the plan.")
		}
	}
	for _, t := range r.Tables {
		heading := oneLine(t.Database) + "." + oneLine(t.Name)
		if r.service.Engine == enginePostgreSQL {
			// PostgreSQL reads database.table as schema.table, so statements copied from such a heading would fail.
			heading = oneLine(t.Name) + " (database " + oneLine(t.Database) + ")"
		}
		block := "### " + heading
		if r.definitions {
			block += "\n" + schemaPart(false, t.Definition, t.definitionCut, t.DefinitionError)
		}
		if r.indexes {
			block += "\n" + schemaPart(true, t.Indexes, t.indexesCut, t.IndexesError)
		}
		parts = append(parts, block)
	}

	var notes []string
	if len(r.NotFetched) > 0 {
		notes = append(notes, fmt.Sprintf("Not fetched, the %d-table cap was reached: %s; pass them as service_id, database and tables.",
			maxSchemaTables, oneLineList(r.NotFetched)))
	}
	if len(r.Unresolved) > 0 {
		notes = append(notes, "Unresolved, not fetched (derived tables, CTEs, unions and names the plan doesn't tie to a table): "+
			oneLineList(r.Unresolved)+"; pass the tables behind them as service_id, database and tables.")
	}
	if r.Note != "" {
		notes = append(notes, r.Note)
	}
	if len(notes) > 0 {
		parts = append(parts, strings.Join(notes, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// cutNote is the text's note that a capped text was cut.
func cutNote(what string, maxBytes int) string {
	return fmt.Sprintf("(%s cut at %d KiB)", what, maxBytes/kiB)
}

func (s *Service) registerActionTools(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_get_explain",
		Title: "Execution plan",
		Description: "Return the execution plan for a query addressed by its query_ref (as pmm_top_queries and " +
			"pmm_query_detail return it) or by queryid; the service is resolved from your service list, and " +
			"service_id is needed only when the queryid ran on several services. PostgreSQL plans come from " +
			"pg_stat_monitor's stored plan (needs pgsm_enable_query_plan=on). MySQL plans are produced live by " +
			"the PMM agent with a non-executing EXPLAIN (never EXPLAIN ANALYZE). MongoDB plans are produced live " +
			"with explain, which runs the query's candidate plans to collect execution statistics but never " +
			"modifies data, and only the example QAN stored is explained. A live plan is what the database would " +
			"choose now, not during the window. If a MySQL fingerprint has ? placeholders and no query example is " +
			"stored, pass placeholders and database.",
		Annotations: readOnly("Execution plan"),
	}, s.explain)

	addTool(s, server, &mcp.Tool{
		Name:  "pmm_get_schema",
		Title: "Table DDL",
		Description: "Return SHOW CREATE TABLE (MySQL or PostgreSQL) and/or the indexes of up to 10 tables via the PMM agent, " +
			"fetched in parallel. Name the tables with service_id, database and tables, or pass a query's query_ref (as " +
			"pmm_top_queries and pmm_query_detail return it) or queryid to fetch the tables it uses: PostgreSQL's come from " +
			"QAN, MySQL's from a live, non-executing EXPLAIN of the query (best effort: names the plan doesn't tie to a table " +
			"are listed in unresolved, and tables beyond 10 in not_fetched). If a MySQL fingerprint has ? placeholders and no " +
			"query example is stored, pass placeholders. A table that fails shows its error inline; the others still return.",
		Annotations: readOnly("Table DDL"),
	}, s.schema)
}

func (s *Service) explain(ctx context.Context, req *mcp.CallToolRequest, in explainInput) (explainResult, error) {
	format := in.Format
	if format == "" {
		format = formatJSON
	}
	if format != formatJSON && format != formatTraditional {
		return explainResult{}, newToolError(codeInvalidInput, "format must be json or traditional; got '%s'", echo(in.Format))
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	base := s.publicBaseURL(ctx, req.Extra.Header)
	// One PMM_MCP_ACTION_TIMEOUT bounds the whole call, lookups and actions alike.
	ctx, cancel := context.WithTimeout(ctx, s.actionTimeout)
	defer cancel()
	raw := s.rawSQL

	resolved, releaseLookup, err := s.resolveLive(ctx, auth, in.QueryRef, in.QueryID, in.ServiceID, in.PeriodFrom, in.PeriodTo)
	if err != nil {
		return explainResult{}, err
	}
	defer releaseLookup()
	svc := resolved.Service
	resolvedRef := resolved.Ref
	pmmURL := qanQueryURL(base, resolvedRef.QueryID, svc.ServiceName, resolvedRef.PeriodFrom, resolvedRef.PeriodTo, "explain")

	// PostgreSQL has no live EXPLAIN action; its plans come only from pg_stat_monitor.
	if svc.Engine == enginePostgreSQL {
		return s.storedPlan(ctx, auth, resolvedRef, svc, pmmURL, raw)
	}

	var body actions_service.StartServiceActionBody
	var database string
	note := livePlanNote
	switch svc.Engine {
	case engineMySQL:
		if resolved.MetricsErr != nil {
			return explainResult{}, resolved.MetricsErr
		}
		// PMM EXPLAINs the stored example of the one QAN row it reads, or the ? fingerprint when that row has none, and
		// MySQL then answers 1064; pmm-managed rejects placeholders that don't match. mysqlExplainError maps both.
		database = cmp.Or(in.Database, resolved.Database)
		if in.Database == "" && len(resolved.Databases) > 1 {
			note += " " + otherSchemasNote(resolved.Databases) + "; pass database to explain it there."
		}
		if format == formatTraditional {
			body.MysqlExplain = &actions_service.StartServiceActionParamsBodyMysqlExplain{
				ServiceID: svc.ServiceID, QueryID: resolvedRef.QueryID, Database: database, Placeholders: in.Placeholders,
			}
		} else {
			body.MysqlExplainJSON = &actions_service.StartServiceActionParamsBodyMysqlExplainJSON{
				ServiceID: svc.ServiceID, QueryID: resolvedRef.QueryID, Database: database, Placeholders: in.Placeholders,
			}
		}
	case engineMongoDB:
		if resolved.ExampleErr != nil {
			return explainResult{}, resolved.ExampleErr
		}
		if resolved.ExampleTrimmed {
			return explainResult{}, newToolError(codeInvalidInput, "%s", trimmedQueryRemediation)
		}
		if resolved.Example == "" {
			return explainResult{}, newToolError(codeNoQuerySource,
				"no stored query example for queryid '%s' in %s; enable query examples for the service, or pick a window in which QAN stored one",
				echo(resolvedRef.QueryID), windowText(window{From: resolvedRef.PeriodFrom, To: resolvedRef.PeriodTo}))
		}
		body.MongodbExplain = &actions_service.StartServiceActionParamsBodyMongodbExplain{ServiceID: svc.ServiceID, Query: resolved.Example}
		// format is MySQL's; MongoDB's explain always answers JSON.
		format = formatJSON
	default:
		return explainResult{}, newToolError(codeInvalidInput, "EXPLAIN is not available for engine '%s'", svc.Engine)
	}

	releaseLookup()
	release, err := s.startLive(ctx, auth, svc.ServiceID)
	if err != nil {
		return explainResult{}, err
	}
	defer release()

	output, err := s.runAction(ctx, auth, body, !raw)
	if err != nil {
		return explainResult{}, mysqlExplainError(err, explainPlaceholderHint, "", resolved, in.Placeholders)
	}

	plan := planTooLarge
	if len(output) <= maxPlanInputBytes {
		var decoded bool
		plan, decoded = decodeExplainOutput(output, raw)
		if !raw {
			plan = redactPlan(svc.Engine, format, plan, decoded)
		}
	}
	r := explainResult{
		Engine:      svc.Engine,
		ServiceName: svc.ServiceName,
		Database:    database,
		Format:      format,
		Live:        true,
		Note:        note,
		QueryRef:    &resolvedRef,
		PMMURL:      pmmURL,
	}
	r.Plan, r.Truncated = capText(plan, maxPlanBytes)
	return r, nil
}

// otherSchemasNote says that a MySQL query ran in several schemas, of which its EXPLAIN used the first.
func otherSchemasNote(schemas []string) string {
	return fmt.Sprintf("The EXPLAIN ran in schema %s; QAN also recorded the query in %s",
		collapseSpace(schemas[0]), listedNames(schemas[1:], len(schemas)-1))
}

// storedPlan returns pg_stat_monitor's stored plan for a digest, or none on 200 {}.
func (s *Service) storedPlan(
	ctx context.Context, auth callerAuth, ref queryRef, svc serviceInfo, pmmURL string, raw bool,
) (explainResult, error) {
	plan, err := s.api.GetQueryPlan(ctx, auth, ref.QueryID, svc.ServiceID)
	if err != nil {
		return explainResult{}, err
	}
	if plan == nil || plan.QueryPlan == "" {
		return explainResult{}, newToolError(codeNotFound,
			"no stored plan for this query. PMM has no live EXPLAIN action for PostgreSQL, so plans come only from the "+
				"pg_stat_monitor extension: a service monitored with pg_stat_statements has none. To get plans, install "+
				"pg_stat_monitor, monitor the service with it and pg_stat_monitor.pgsm_enable_query_plan=on, then retry once "+
				"the query has run again")
	}

	body := plan.QueryPlan
	switch {
	case raw:
	case len(body) > maxPlanInputBytes:
		body = planTooLarge
	default:
		body = maskPGPlan(body)
	}
	r := explainResult{
		Engine:      svc.Engine,
		ServiceName: svc.ServiceName,
		Format:      formatText,
		Note:        storedPlanNote,
		QueryRef:    &ref,
		PMMURL:      pmmURL,
		planID:      plan.Planid,
	}
	r.Plan, r.Truncated = capText(body, maxPlanBytes)
	return r, nil
}

func (s *Service) schema(ctx context.Context, req *mcp.CallToolRequest, in schemaInput) (schemaResult, error) {
	infoTypes := cmp.Or(in.InfoTypes, infoDefinition)
	if !slices.Contains([]string{infoDefinition, infoIndexes, infoAll}, infoTypes) {
		return schemaResult{}, newToolError(codeInvalidInput, "info_types must be definition, indexes or all; got '%s'", echo(in.InfoTypes))
	}
	queryForm := in.QueryRef != nil || in.QueryID != ""
	switch {
	case queryForm && (in.Database != "" || in.Tables != nil):
		return schemaResult{}, newToolError(codeInvalidInput,
			"database and tables name the tables themselves: pass them with service_id, without query_ref or queryid")
	case !queryForm && len(in.Placeholders) > 0:
		return schemaResult{}, newToolError(codeInvalidInput, "placeholders go with query_ref or queryid, for a MySQL query")
	case !queryForm && (in.PeriodFrom != "" || in.PeriodTo != ""):
		return schemaResult{}, newToolError(codeInvalidInput, "period_from and period_to go with queryid")
	case !queryForm && (in.ServiceID == "" || in.Database == "" || len(in.Tables) == 0):
		return schemaResult{}, newToolError(codeInvalidInput,
			"pass query_ref or queryid to fetch a query's tables, or service_id, database and tables to name them")
	}
	auth := callerAuthFromHeader(req.Extra.Header)
	// One PMM_MCP_ACTION_TIMEOUT bounds the whole call, lookups and actions alike.
	ctx, cancel := context.WithTimeout(ctx, s.actionTimeout)
	defer cancel()
	if queryForm {
		return s.queryTables(ctx, auth, in, infoTypes)
	}

	tables, err := checkTables(in.Tables)
	if err != nil {
		return schemaResult{}, err
	}
	releaseLookup, err := s.startMetricCall(ctx, auth)
	if err != nil {
		return schemaResult{}, err
	}
	defer releaseLookup()
	svc, err := s.findService(ctx, auth, s.lastHour(), in.ServiceID, "")
	releaseLookup()
	if err != nil {
		return schemaResult{}, err
	}
	err = checkSchemaEngine(svc.Engine)
	if err != nil {
		return schemaResult{}, err
	}

	release, err := s.startLive(ctx, auth, svc.ServiceID)
	if err != nil {
		return schemaResult{}, err
	}
	defer release()

	refs := make([]tableRef, len(tables))
	for i, t := range tables {
		refs[i] = tableRef{database: in.Database, name: t}
		if svc.Engine == enginePostgreSQL {
			refs[i].name = postgresTable(t)
		}
	}
	return s.tableInfo(ctx, auth, svc, refs, infoTypes)
}

// queryTables fetches the tables of a query: PostgreSQL's from QAN's example, MySQL's from a live EXPLAIN plan.
func (s *Service) queryTables(ctx context.Context, auth callerAuth, in schemaInput, infoTypes string) (schemaResult, error) {
	resolved, releaseLookup, err := s.resolveLive(ctx, auth, in.QueryRef, in.QueryID, in.ServiceID, in.PeriodFrom, in.PeriodTo)
	if err != nil {
		return schemaResult{}, err
	}
	defer releaseLookup()
	svc := resolved.Service
	resolvedRef := resolved.Ref
	err = checkSchemaEngine(svc.Engine)
	if err != nil {
		return schemaResult{}, err
	}
	// A failed metrics call drops the database, and a failed example call PostgreSQL's tables: its error is the answer.
	err = resolved.MetricsErr
	if svc.Engine == enginePostgreSQL {
		err = cmp.Or(resolved.MetricsErr, resolved.ExampleErr)
	}
	if err != nil {
		return schemaResult{}, err
	}

	var tables []tableRef
	if svc.Engine == enginePostgreSQL {
		if len(resolved.Databases) > 1 {
			return schemaResult{}, newToolError(codeInvalidInput,
				"the query ran in several databases: %s; pass service_id, database and tables to read its tables in one of them",
				listedNames(resolved.Databases, len(resolved.Databases)))
		}
		for _, name := range resolved.Tables {
			t := tableRef{database: resolved.Database, name: postgresTable(name)}
			if strings.TrimSpace(name) != "" && !slices.Contains(tables, t) {
				tables = append(tables, t)
			}
		}
		if len(tables) == 0 {
			return schemaResult{}, newToolError(codeNoQuerySource, "QAN has no tables for queryid '%s' in %s; pass service_id, database and tables to name them",
				echo(resolvedRef.QueryID), windowText(window{From: resolvedRef.PeriodFrom, To: resolvedRef.PeriodTo}))
		}
	}

	releaseLookup()
	release, err := s.startLive(ctx, auth, svc.ServiceID)
	if err != nil {
		return schemaResult{}, err
	}
	defer release()

	var unresolved []string
	var note string
	if svc.Engine == engineMySQL {
		tables, unresolved, err = s.planTablesOf(ctx, auth, resolved, in.Placeholders)
		if err != nil {
			return schemaResult{}, err
		}
		note = liveTablesNote
		if len(resolved.Databases) > 1 {
			note += " " + otherSchemasNote(resolved.Databases) + "; pass service_id, database and tables to read its tables there."
		}
	}

	fetch := tables[:min(len(tables), maxSchemaTables)]
	r := schemaResult{Tables: []tableResult{}}
	if len(fetch) > 0 {
		r, err = s.tableInfo(ctx, auth, svc, fetch, infoTypes)
		if err != nil {
			return schemaResult{}, err
		}
	}
	for _, t := range tables[len(fetch):] {
		r.NotFetched = append(r.NotFetched, t.database+"."+t.name)
	}
	r.Unresolved, r.QueryRef, r.Note, r.service = unresolved, &resolvedRef, note, svc
	return r, nil
}

// postgresTable is a table name of QAN without the * that pg_stat_monitor puts after the name of a view.
func postgresTable(name string) string {
	return strings.TrimSuffix(name, "*")
}

// planTablesOf runs one live EXPLAIN of a MySQL query and returns the tables of its plan, in plan order,
// and the plan's names that are not tied to a table.
func (s *Service) planTablesOf(ctx context.Context, auth callerAuth, resolved *resolvedQuery, placeholders []string) ([]tableRef, []string, error) {
	body := actions_service.StartServiceActionBody{
		MysqlExplainJSON: &actions_service.StartServiceActionParamsBodyMysqlExplainJSON{
			ServiceID: resolved.Service.ServiceID, QueryID: resolved.Ref.QueryID, Database: resolved.Database, Placeholders: placeholders,
		},
	}
	output, err := s.runAction(ctx, auth, body, !s.rawSQL)
	if err != nil {
		return nil, nil, mysqlExplainError(err, schemaPlaceholderHint, schemaCountAlternative, resolved, placeholders)
	}
	if len(output) > maxPlanInputBytes {
		return nil, nil, newToolError(codeNoQuerySource,
			"the EXPLAIN plan is larger than 4 MiB, the most PMM parses of a plan; pass service_id, database and tables to name the tables")
	}
	envelope, err := decodeExplainEnvelope(output)
	if err != nil {
		return nil, nil, newToolError(codePMMUnavailable, "cannot read the EXPLAIN output: %s", err)
	}
	entries, err := planTables(envelope.ExplainResult)
	if err != nil {
		return nil, nil, newToolError(codePMMUnavailable, "cannot read the EXPLAIN plan: %s", err)
	}
	aliases := aliasMap(envelope.ExplainResult)
	if len(aliases) > 0 {
		tables, unresolved := resolveTables(entries, aliases, resolved.Database)
		return tables, unresolved, nil
	}
	// MariaDB sends no note with the rewritten statement, so the names come from the stored example. pmm-agent's copy of
	// the statement stands in for one that is missing or cut: it is on one line, so a -- comment hides the rest of it, and
	// it is empty for an INSERT ... SELECT.
	if !strings.HasSuffix(resolved.Example, "...") {
		aliases = statementTables(resolved.Example)
	}
	if len(aliases) == 0 {
		aliases = statementTables(envelope.ExplainedQuery)
	}
	tables, unresolved := resolveTables(entries, aliases, resolved.Database)
	return addStatementTables(tables, aliases, resolved.Database), unresolved, nil
}

// checkSchemaEngine refuses the engines that have no table definition actions.
func checkSchemaEngine(engine string) error {
	switch engine {
	case engineMySQL, enginePostgreSQL:
		return nil
	case engineMongoDB:
		return newToolError(codeInvalidInput, "SHOW CREATE TABLE is not available for engine '%s'. %s", engine, mongoSchemaRemediation)
	default:
		return newToolError(codeInvalidInput, "SHOW CREATE TABLE is not available for engine '%s'", engine)
	}
}

// tableRef names one table.
type tableRef struct {
	database string
	name     string
}

// checkTables validates the tables input and drops repeats, keeping the order.
func checkTables(tables []string) ([]string, error) {
	out := make([]string, 0, len(tables))
	for _, t := range tables {
		if strings.TrimSpace(t) == "" {
			return nil, newToolError(codeInvalidInput, "tables must not contain an empty name")
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
		// Refusing at the first name over the cap bounds the repeat check at maxSchemaTables comparisons per name.
		if len(out) > maxSchemaTables {
			return nil, newToolError(codeInvalidInput, "tables takes 1 to %d names; got more than %d", maxSchemaTables, maxSchemaTables)
		}
	}
	if len(out) == 0 {
		return nil, newToolError(codeInvalidInput, "tables takes 1 to %d names; got 0", maxSchemaTables)
	}
	return out, nil
}

// schemaJob is one action of a pmm_get_schema call.
type schemaJob struct {
	// table is an index into the call's tables.
	table   int
	indexes bool
	body    actions_service.StartServiceActionBody
}

// tableInfo runs the DDL and index actions of tables, at most maxActionsInFlight
// at a time and all under ctx's one deadline, and returns the tables in input
// order. It fails only when every action fails. Callers run checkSchemaEngine first.
func (s *Service) tableInfo(ctx context.Context, auth callerAuth, svc serviceInfo, tables []tableRef, infoTypes string) (schemaResult, error) {
	var jobs []schemaJob
	for i, t := range tables {
		ddl, idx := schemaBodies(svc, t)
		if infoTypes != infoIndexes {
			jobs = append(jobs, schemaJob{table: i, body: ddl})
		}
		if infoTypes != infoDefinition {
			jobs = append(jobs, schemaJob{table: i, indexes: true, body: idx})
		}
	}

	outputs := make([]string, len(jobs))
	errs := make([]error, len(jobs))
	var g errgroup.Group
	g.SetLimit(maxActionsInFlight)
	for i, job := range jobs {
		g.Go(func() error {
			// SHOW CREATE TABLE and SHOW INDEX errors quote only the caller's
			// identifiers, never a value, so they are not masked.
			errs[i] = recoverPanic(s.l, func() error {
				var err error
				outputs[i], err = s.runAction(ctx, auth, job.body, false)
				return err
			})
			return nil
		})
	}
	// Each job keeps its own error.
	_ = g.Wait()
	if !slices.Contains(errs, nil) {
		return schemaResult{}, errs[0]
	}

	r := schemaResult{
		Tables:      make([]tableResult, len(tables)),
		Partial:     slices.ContainsFunc(errs, func(err error) bool { return err != nil }),
		definitions: infoTypes != infoIndexes,
		indexes:     infoTypes != infoDefinition,
		service:     svc,
	}
	for i, t := range tables {
		r.Tables[i] = tableResult{Database: t.database, Name: t.name}
	}
	for i, job := range jobs {
		t := &r.Tables[job.table]
		output := strings.TrimRight(outputs[i], "\n")
		switch {
		case errs[i] != nil && job.indexes:
			t.IndexesError = partErrorOf(errs[i])
		case errs[i] != nil:
			t.DefinitionError = partErrorOf(errs[i])
		case job.indexes:
			t.Indexes, t.indexesCut = capText(output, maxTableTextBytes)
		default:
			t.Definition, t.definitionCut = capText(output, maxTableTextBytes)
		}
		t.Truncated = t.definitionCut || t.indexesCut
	}
	return r, nil
}

// schemaBodies returns the DDL and index action bodies of a table.
func schemaBodies(svc serviceInfo, t tableRef) (actions_service.StartServiceActionBody, actions_service.StartServiceActionBody) {
	var ddl, idx actions_service.StartServiceActionBody
	if svc.Engine == engineMySQL {
		ddl.MysqlShowCreateTable = &actions_service.StartServiceActionParamsBodyMysqlShowCreateTable{
			ServiceID: svc.ServiceID, Database: t.database, TableName: t.name,
		}
		idx.MysqlShowIndex = &actions_service.StartServiceActionParamsBodyMysqlShowIndex{
			ServiceID: svc.ServiceID, Database: t.database, TableName: t.name,
		}
		return ddl, idx
	}
	ddl.PostgresShowCreateTable = &actions_service.StartServiceActionParamsBodyPostgresShowCreateTable{
		ServiceID: svc.ServiceID, Database: t.database, TableName: t.name,
	}
	idx.PostgresShowIndex = &actions_service.StartServiceActionParamsBodyPostgresShowIndex{
		ServiceID: svc.ServiceID, Database: t.database, TableName: t.name,
	}
	return ddl, idx
}

// schemaPart renders one action's part of its table's block.
func schemaPart(indexes bool, text string, cut bool, pe *partError) string {
	what, part := "definition", fenced("sql", text)
	switch {
	case pe != nil:
		return fmt.Sprintf("error: %s\n%s", pe.Code, pe.Message)
	case indexes:
		what, part = "indexes", "indexes:\n"+fenced("", text)
	case strings.TrimSpace(text) == "":
		return "No DDL returned for that table."
	}
	if cut {
		part += "\n" + cutNote(what, maxTableTextBytes)
	}
	return part
}

// runAction starts a service action and polls it with 300 ms -> 2 s backoff
// until it is done or ctx ends; ctx carries the tool call's one action
// deadline. With redact set, literals in the action's error are masked.
func (s *Service) runAction(ctx context.Context, auth callerAuth, body actions_service.StartServiceActionBody, redact bool) (string, error) {
	if ctx.Err() != nil {
		return "", s.deadlineOr(ctx, "", ctx.Err())
	}
	// The start can outlast the call by cancelTimeout, so that an action that pmm-agent got as the call ended is cancelled.
	startCtx, cancelStart := context.WithCancel(context.WithoutCancel(ctx))
	stopStart := context.AfterFunc(ctx, func() { time.AfterFunc(cancelTimeout, cancelStart) })
	started, err := s.api.StartServiceAction(startCtx, auth, body)
	stopStart()
	cancelStart()
	if err != nil {
		return "", s.deadlineOr(ctx, "", mapActionStartError(err))
	}
	actionID := actionIDOf(started)
	if actionID == "" {
		return "", newToolError(codePMMUnavailable, "no action_id returned by startServiceAction")
	}
	if ctx.Err() != nil {
		s.cancelAction(ctx, auth, actionID)
		// The start answered only after the call ended, so the action did not start in time.
		return "", s.deadlineOr(ctx, "", ctx.Err())
	}

	delay := pollInitialDelay
	for {
		res, err := s.api.GetAction(ctx, auth, actionID)
		if err != nil {
			// Classified before the cancel, whose wait can outlast the deadline.
			err = s.deadlineOr(ctx, actionID, err)
			s.cancelAction(ctx, auth, actionID)
			return "", err
		}
		if res.Done {
			if res.Error != "" {
				return "", mapActionError(res.Error, redact)
			}
			return res.Output, nil
		}
		select {
		case <-ctx.Done():
			s.cancelAction(ctx, auth, actionID)
			return "", s.deadlineOr(ctx, actionID, ctx.Err())
		case <-time.After(delay):
		}
		delay = min(time.Duration(float64(delay)*pollBackoff), pollMaxDelay)
	}
}

// cancelAction cancels an unfinished action on pmm-agent, on a context that is not cancelled with the call's.
func (s *Service) cancelAction(ctx context.Context, auth callerAuth, actionID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelTimeout)
	defer cancel()

	err := s.api.CancelAction(ctx, auth, actionID)
	if err != nil {
		s.l.WithField("action_id", actionID).WithError(err).Warn("Cannot cancel the action.")
	}
}

// deadlineOr returns the timeout error once ctx's deadline has passed, else err.
func (s *Service) deadlineOr(ctx context.Context, actionID string, err error) error {
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return err
	}
	if actionID == "" {
		return newToolError(codeTimeout, "the action did not start within %s (PMM_MCP_ACTION_TIMEOUT)", s.actionTimeout)
	}
	return newToolError(codeTimeout, "action %s did not complete within %s (PMM_MCP_ACTION_TIMEOUT)", actionID, s.actionTimeout)
}

// actionIDOf returns the action id under the oneof key PMM answered with, of the actions MCP starts.
func actionIDOf(res *actions_service.StartServiceActionOKBody) string {
	switch {
	case res == nil:
		return ""
	case res.MysqlExplain != nil:
		return res.MysqlExplain.ActionID
	case res.MysqlExplainJSON != nil:
		return res.MysqlExplainJSON.ActionID
	case res.MongodbExplain != nil:
		return res.MongodbExplain.ActionID
	case res.MysqlShowCreateTable != nil:
		return res.MysqlShowCreateTable.ActionID
	case res.MysqlShowIndex != nil:
		return res.MysqlShowIndex.ActionID
	case res.PostgresqlShowCreateTable != nil:
		return res.PostgresqlShowCreateTable.ActionID
	case res.PostgresqlShowIndex != nil:
		return res.PostgresqlShowIndex.ActionID
	default:
		return ""
	}
}

// mapActionStartError refines the generic HTTP mapping for startServiceAction:
// pmm-managed answers FailedPrecondition / NotFound when no pmm-agent can run
// the action, which is an agent problem rather than bad input, and 500 when
// pmm-agent refuses to explain the query, which is not an outage.
func mapActionStartError(err error) error {
	te := mapError(err)
	if strings.Contains(te.message, "query exceeded max length and got trimmed") {
		return newToolError(codeInvalidInput, "%s\n%s", te.message, trimmedQueryRemediation)
	}
	if strings.Contains(te.message, "query EXPLAIN functionality is supported only for DML queries") {
		return newToolError(codeInvalidInput, "%s", te.message)
	}
	msg := strings.ToLower(te.message)
	if strings.Contains(msg, "agent") && (te.code == codeInvalidInput || te.code == codeNotFound) {
		return newToolError(codeAgentUnreachable, "%s", te.message)
	}
	return te
}

// mysqlExplainError gives a failed MySQL EXPLAIN action's placeholder errors their remediation: hint follows a 1064 of
// a call that passed placeholders, and alternative the other messages, which depend on whether QAN stored an example
// of resolved's query in the window.
func mysqlExplainError(err error, hint, alternative string, resolved *resolvedQuery, placeholders []string) error {
	te, ok := errors.AsType[*toolError](err)
	if !ok || te.code != codeInvalidInput {
		return err
	}
	countError := strings.Contains(te.message, placeholdersCountError)
	syntaxError := strings.HasPrefix(te.message, "Error 1064 ")
	storedExample := resolved.Example != ""
	// pmm-managed wants as many placeholders as the stored row it reads records, none when the row holds an example:
	// without placeholders, a count error means that the row records some, and a 1064 that it records none or that its
	// example didn't parse.
	switch {
	case len(placeholders) > 0 && countError:
		return newToolError(codeInvalidInput, "%s%s", placeholdersCountMessage, alternative)
	case len(placeholders) > 0 && syntaxError:
		// The placeholders fit the row's count, so their values made the statement invalid.
		return newToolError(codeInvalidInput, "EXPLAIN could not run on the fingerprint (placeholder syntax): %s. %s", te.message, hint)
	case syntaxError && resolved.ExampleErr != nil:
		// The remediation depends on whether QAN stored an example, which the failed lookup can't tell.
		return resolved.ExampleErr
	case countError && storedExample:
		return newToolError(codeInvalidInput, "%s%s", rowWithoutExampleMessage, alternative)
	case countError:
		return newToolError(codeInvalidInput, "%s%s", rowWithPlaceholdersMessage, alternative)
	case syntaxError && storedExample:
		return newToolError(codeNoQuerySource, "EXPLAIN could not run: %s. %s%s", te.message, rowWithoutStatementMessage, alternative)
	case syntaxError:
		return newToolError(codeNoQuerySource, "EXPLAIN could not run on the fingerprint: %s. %s%s", te.message, rowWithoutPlaceholdersMessage, alternative)
	default:
		return err
	}
}

const (
	explainPlaceholderHint = "Enable query examples for this service in PMM, or pass placeholders (one value per ?, in order) and database."
	schemaPlaceholderHint  = "Enable query examples for this service in PMM, or pass placeholders (one value per ?, in order), " +
		"or pass service_id, database and tables in place of the query."
	schemaCountAlternative  = "; or pass service_id, database and tables instead of a query reference"
	trimmedQueryRemediation = "QAN stored this query trimmed (pmm-agent max-query-length), so it can't be explained; " +
		"pick another query, or raise max-query-length on the agent"
	// pmm-managed's 400 for a MySQL explain whose number of placeholders differs from what the stored row records.
	placeholdersCountError   = "placeholders count is not correct"
	placeholdersCountMessage = "the number of placeholders doesn't match the stored row that PMM's EXPLAIN reads for this query: " +
		"it takes none when it holds a query example or records no placeholders, else one value per ? in the fingerprint, in order; " +
		"call without placeholders to tell which"
	rowWithPlaceholdersMessage = "the stored row that PMM's EXPLAIN reads for this query has no query example and records " +
		"placeholders: pass one value per ? in the fingerprint, in order"
	rowWithoutExampleMessage = "QAN stored an example of this query, but the stored row that PMM's EXPLAIN reads for it has none: " +
		"pass one value per ? in the fingerprint, in order"
	rowWithoutStatementMessage = "QAN stored an example of this query, but MySQL couldn't parse the statement that PMM's EXPLAIN " +
		"read for it: either the stored row it reads has no example and records no placeholders, so it explained the fingerprint, " +
		"or the row's example needs a session setting, such as an sql_mode, that pmm-agent's connection lacks. Placeholders fit " +
		"neither, and calling again usually reads the same row. pmm_query_detail shows the stored example, which can be explained " +
		"in a database client"
	rowWithoutPlaceholdersMessage = "QAN stored no example of this query in the window, and the stored row that PMM's EXPLAIN " +
		"reads for it records no placeholders, so placeholders don't fit it; calling again usually reads the same row. Enable " +
		"query examples for this service in PMM, or explain an example that pmm_query_detail shows for another window in a database client"
	// Where MongoDB's index information is, since PMM has no action that reads a collection's indexes.
	mongoSchemaRemediation = "For MongoDB indexes: pmm_get_explain shows the index that a query uses (indexName and keyPattern; COLLSCAN means none). " +
		"pmm_query_metrics with mongodb_indexstats_accesses_ops{service_name=\"...\",database=\"...\",collection=\"...\"} lists a collection's " +
		"indexes by key_name, with how often each was used; no series can mean that the exporter's indexstats collector is off: " +
		"pmm-admin add mongodb --enable-all-collectors turns it on, but above 200 collections it stays off unless --max-collections-limit " +
		"allows more (0 is no limit). For the full definitions, run db.collection.getIndexes() in mongosh"
	mongoExplainRemediation = "pmm-agent explains MongoDB queries, updates, removes and getMores, and the find, update, " +
		"aggregate, count, distinct, mapReduce, group and getMore commands; it refuses inserts, drops and other commands. " +
		"Pick another query from pmm_top_queries"
	mongoFindAndModifyRemediation = "pmm-agent can't explain findAndModify: run db.collection.explain().findAndModify() " +
		"in mongosh, or pick another query from pmm_top_queries"
	mysqlViewRemediation = "this is a view, and the pmm-agent of this service is too old to read a MySQL view's definition: upgrade PMM Client, " +
		"or run SHOW CREATE VIEW in a database client"
)

// mysqlViewScanError is the error of a pmm-agent that reads SHOW CREATE TABLE as two columns, where a view has four.
const mysqlViewScanError = "sql: expected 4 destination arguments in Scan, not 2"

// mongoUnsupportedExplain matches pmm-agent's refusal to explain a MongoDB operation or command.
var mongoUnsupportedExplain = regexp.MustCompile(`\A(?:command|operation) [A-Za-z]+ is not supported for explain\z`)

// mongoFindAndModifyExplain matches how the explain of a findAndModify fails: pmm-agent refuses one that removes, and sends
// one that updates as an update command, which MongoDB refuses without quoting a value.
var mongoFindAndModifyExplain = regexp.MustCompile(`\A(?:command findAndModify is not supported for explain|` +
	`\([A-Za-z0-9]+\) BSON field 'update\.findAndModify' is an unknown field\.?)\z`)

// mysqlErrors classifies MySQL error numbers. Those marked identifiers quote
// only users, hosts, databases, tables, keys and routines, never a value, so
// their message is kept when raw SQL is off; remediation needs the names.
var mysqlErrors = map[string]struct {
	code        errorCode
	identifiers bool
}{
	"1044": {codeInsufficientPrivileges, true},
	"1045": {codeInsufficientPrivileges, true},
	"1142": {codeInsufficientPrivileges, true},
	"1143": {codeInsufficientPrivileges, true},
	"1227": {codeInsufficientPrivileges, true},
	"1370": {codeInsufficientPrivileges, true},
	"1698": {codeInsufficientPrivileges, true},
	"1040": {codeAgentUnreachable, true},
	"1203": {codeAgentUnreachable, true},
	"1049": {codeNotFound, true},
	"1146": {codeNotFound, true},
	"1176": {codeNotFound, true},
	"1305": {codeNotFound, true},
	"1449": {codeNotFound, true},
	"1932": {codeNotFound, true},
	// ANSI_QUOTES makes a double-quoted string a column name, so 1054 can
	// quote a value.
	"1054": {codeNotFound, false},
	"1064": {codeInvalidInput, false},
}

// mongoErrors classifies MongoDB server error code names.
var mongoErrors = map[string]errorCode{
	"Unauthorized":         codeInsufficientPrivileges,
	"AuthenticationFailed": codeInsufficientPrivileges,
	"NamespaceNotFound":    codeNotFound,
	"IndexNotFound":        codeNotFound,
}

// withheldMessage replaces an action error message that can quote the statement.
const withheldMessage = "(message withheld: it can quote the statement, and PMM_MCP_RAW_SQL is off)"

// mapActionError classifies the error text of a finished action.
//
// With redact set (raw SQL off), the message is withheld unless it is known
// not to quote the statement the agent ran, with its literal values:
// pmm-agent's own fixed texts and network errors (safeActionError), and the
// MySQL errors that name only identifiers. Every other shape - MySQL's
// "near '...'", MongoDB's planner and parse errors, a format not seen yet -
// is withheld, keeping its MySQL error number or MongoDB code name.
//
// The error is classified by that number or name, and otherwise on its text
// with the quoted parts removed, so that a word inside a quoted value cannot
// pass for the error's own.
func mapActionError(actionErr string, redact bool) *toolError {
	rest := strings.TrimPrefix(actionErr, mongoExplainPrefix)
	prefix := actionErr[:len(actionErr)-len(rest)]
	// The database's text can name tables and statements, so it stays on one line of the answer.
	text := prefix + collapseSpace(rest)
	switch {
	case mongoFindAndModifyExplain.MatchString(rest):
		return newToolError(codeInvalidInput, "%s\n%s", text, mongoFindAndModifyRemediation)
	case rest == mysqlViewScanError:
		return newToolError(codeInvalidInput, "%s: %s", text, mysqlViewRemediation)
	case mongoUnsupportedExplain.MatchString(rest):
		return newToolError(codeInvalidInput, "%s\n%s", text, mongoExplainRemediation)
	}
	mysqlHeader := mysqlErrorHeader.FindStringSubmatch(rest)
	mongoName := mongoErrorName.FindStringSubmatch(rest)

	var code errorCode
	safe := safeActionError.MatchString(rest)
	header := ""
	switch {
	case mysqlHeader != nil:
		known := mysqlErrors[mysqlHeader[1]]
		code, safe, header = known.code, known.identifiers, mysqlHeader[0]
	case mongoName != nil:
		code, header = mongoErrors[mongoName[1]], mongoName[0]
	}
	if code == "" {
		code = classifyErrorText(maskQuoted(rest))
	}

	msg := text
	if redact && !safe {
		msg = prefix + header + withheldMessage
	}
	return newToolError(code, "%s", msg)
}

// classifyErrorText classifies an error by the words of its message.
func classifyErrorText(text string) errorCode {
	e := strings.ToLower(text)
	switch {
	case strings.Contains(e, "denied") || strings.Contains(e, "privilege") || strings.Contains(e, "permission") ||
		strings.Contains(e, "not authorized") || strings.Contains(e, "authentication failed"):
		return codeInsufficientPrivileges
	case strings.Contains(e, "connection") || strings.Contains(e, "dial") || strings.Contains(e, "unreachable") ||
		strings.Contains(e, "no such host") || strings.Contains(e, "server selection"):
		return codeAgentUnreachable
	case strings.Contains(e, "not found") || strings.Contains(e, "doesn't exist") || strings.Contains(e, "does not exist"):
		return codeNotFound
	// pmm-agent reports this when an action outlives pmm-managed's own per-action limit.
	case strings.Contains(e, "deadline exceeded"):
		return codeTimeout
	default:
		return codePMMUnavailable
	}
}

// explainEnvelope is the output of pmm-agent's MySQL explain action (agent/runner/actions/mysql_explain_action.go): the
// plan, and the statement it explained, a real query with literals.
type explainEnvelope struct {
	ExplainResult  []byte `json:"explain_result"`
	ExplainedQuery string `json:"explained_query"`
	IsDML          bool   `json:"is_dml"`
}

// decodeExplainEnvelope decodes the MySQL explain envelope, and fails when output is not one or holds no plan.
func decodeExplainEnvelope(output string) (explainEnvelope, error) {
	var envelope explainEnvelope
	err := json.Unmarshal([]byte(output), &envelope)
	badBase64, ok := errors.AsType[base64.CorruptInputError](err)
	switch {
	case ok:
		return explainEnvelope{}, fmt.Errorf("explain_result is not base64: %w", badBase64)
	case err != nil:
		return explainEnvelope{}, fmt.Errorf("explain output is not an envelope: %w", err)
	case len(envelope.ExplainResult) == 0:
		return explainEnvelope{}, errors.New("explain output has no explain_result")
	}
	return envelope, nil
}

// decodeExplainOutput unwraps the MySQL explain envelope. With raw SQL disabled the explained statement is omitted;
// literals in the plan body are masked separately, by redactPlan. It reports whether output was such an envelope:
// anything else is returned unchanged.
func decodeExplainOutput(output string, rawSQL bool) (string, bool) {
	envelope, err := decodeExplainEnvelope(output)
	if err != nil {
		return output, false
	}
	text := strings.TrimRight(string(envelope.ExplainResult), "\n")
	if rawSQL && envelope.ExplainedQuery != "" {
		prefix := "-- " + lineBreak.ReplaceAllLiteralString(envelope.ExplainedQuery, "\n-- ")
		if envelope.IsDML {
			prefix += "\n-- (DML statement rewritten to an equivalent SELECT by pmm-agent)"
		}
		return prefix + "\n" + text, true
	}
	return text, true
}

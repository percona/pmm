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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/api/actions/v1/json/client/actions_service"
	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
)

// mongoExplain makes a fake PMM resolve a MongoDB query that has a stored example.
func mongoExplain(fake *fakePMM) {
	fake.routes["POST "+reportPath] = fixture{file: "report_by_service_mongo.json"}
	fake.routes["POST /v1/qan:getMetrics"] = fixture{file: "metrics_mongo.json"}
	fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "example_mongo.json"}
}

// storedPlanRoutes returns the routes of a call whose resolver finds the query on the PostgreSQL service, where QID-PG has a stored plan.
func storedPlanRoutes() map[string]fixture {
	return withRoutes(resolveRoutes("report_by_service_postgres.json"), map[string]fixture{"GET /v1/qan/query/QID-PG/plan": {file: "plan.json"}})
}

// startAction is the route of startServiceAction.
const startAction = "POST /v1/actions:startServiceAction"

// syntaxError1064 is the error of a MySQL EXPLAIN of a fingerprint's placeholders.
const syntaxError1064 = "Error 1064 (42000): You have an error in your SQL syntax; check the manual that corresponds to your MySQL server " +
	"version for the right syntax to use near '?' at line 1"

// customersQuery is the statement customersExplain explained, with the literal its plan holds too.
const customersQuery = "SELECT id, email FROM customers WHERE email = 'user42@example.com'"

// customersExplain returns the output of a mysql_explain_json action that explained customersQuery.
func customersExplain(t *testing.T) string {
	t.Helper()

	return explainOutput(t, readFixture(t, "explain_customers.json"), customersQuery)
}

func TestExplainTool(t *testing.T) {
	t.Parallel()

	t.Run("MySQLLive", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = customersExplain(t)
		stub.pending = 2
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		text, isError := textOf(t, res), res.IsError
		assert.False(t, isError)
		assert.True(t, strings.HasPrefix(text, "EXPLAIN (json, mysql shop-mysql, schema shop):\n```\n-- "+customersQuery+"\n{\n  \"query_block\""), text)
		assert.Contains(t, text, `"access_type": "ALL"`)
		assert.Contains(t, text, "details_tab=explain&filter_by=QID-AAA")
		fake.assertForwardedAuth(t)

		got := structured[explainResult](t, res)
		assert.Equal(t, engineMySQL, got.Engine)
		assert.Equal(t, "shop-mysql", got.ServiceName)
		assert.Equal(t, "shop", got.Database)
		assert.Equal(t, "json", got.Format)
		assert.True(t, got.Live)
		assert.False(t, got.Truncated)
		assert.Equal(t, &queryRef{QueryID: "QID-AAA", ServiceID: "svc-1", PeriodFrom: testNow.Add(-time.Hour), PeriodTo: testNow}, got.QueryRef)
		assert.Contains(t, text, "```\n"+got.Plan+"\n```\n"+livePlanNote+"\n\n", "the plan the text shows, then the note")
		assert.Equal(t, livePlanNote, got.Note)
		assert.Equal(t, "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?details_tab=explain&filter_by=QID-AAA"+
			"&from="+ms(testNow.Add(-time.Hour))+"&query_selected=true&to="+ms(testNow)+"&var-service_name=shop-mysql", got.PMMURL)
		assert.Contains(t, text, "("+got.PMMURL+")")

		// MySQL has no stored plans, so there is no probe: the action is started
		// and polled straight away.
		assert.Empty(t, fake.requestsTo("/v1/qan/query/QID-AAA/plan"))
		starts := fake.requestsTo("/v1/actions:startServiceAction")
		require.Len(t, starts, 1)
		body := unmarshalBody[actions_service.StartServiceActionBody](t, starts[0])
		require.NotNil(t, body.MysqlExplainJSON)
		assert.Equal(t, "svc-1", body.MysqlExplainJSON.ServiceID)
		assert.Equal(t, "QID-AAA", body.MysqlExplainJSON.QueryID)
		assert.Equal(t, "shop", body.MysqlExplainJSON.Database, "the database QAN recorded")
		assert.Equal(t, 3, stub.polls, "polled until the action was done")
		assert.Len(t, fake.requestsTo("/v1/actions/explain-"), 3)
	})

	t.Run("MySQLJSONRedacted", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = customersExplain(t)
		session := connect(t, newQANService(t, fake, false))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		text := textOf(t, res)
		got := structured[explainResult](t, res)
		assert.Contains(t, text, `"attached_condition": "(`+"`shop`.`customers`.`email`"+` = ?)"`)
		assert.Contains(t, text, `"access_type": "ALL"`, "the plan's shape survives masking")
		assert.Contains(t, text, `"rows_examined_per_scan": 20000`, "row estimates are not literals")
		assert.Contains(t, got.Plan, `"attached_condition": "(`+"`shop`.`customers`.`email`"+` = ?)"`)
		assert.Contains(t, text, "```\n"+got.Plan+"\n```", "the masked plan the text shows")
	})

	t.Run("MySQLTraditionalRedacted", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = customersExplain(t)
		session := connect(t, newQANService(t, fake, false))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA", "format": "traditional", "placeholders": []string{"a"}})
		assert.False(t, isError)
		assert.NotContains(t, text, "user42@example.com")
		assert.True(t, strings.HasPrefix(text, "EXPLAIN (traditional, mysql shop-mysql, schema shop):\n```\n{\n"), text)
		body := unmarshalBody[actions_service.StartServiceActionBody](t, fake.requestsTo("/v1/actions:startServiceAction")[0])
		require.NotNil(t, body.MysqlExplain)
		assert.Equal(t, []string{"a"}, body.MysqlExplain.Placeholders)
	})

	t.Run("StoredPlan", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, storedPlanRoutes())
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-PG"})
		text, isError := textOf(t, res), res.IsError
		assert.False(t, isError)
		assert.True(t, strings.HasPrefix(text, "Stored plan (pg_stat_monitor, planid PLAN-1):\n```\nSeq Scan on customers"), text)
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))

		got := structured[explainResult](t, res)
		assert.Equal(t, explainResult{
			Engine:      enginePostgreSQL,
			ServiceName: "shop-postgres",
			Format:      formatText,
			Plan:        "Seq Scan on customers  (cost=0.00..458.00 rows=1 width=64)\n  Filter: ((email)::text = 'user42@example.com'::text)",
			Note:        storedPlanNote,
			QueryRef:    &queryRef{QueryID: "QID-PG", ServiceID: "svc-2", PeriodFrom: testNow.Add(-time.Hour), PeriodTo: testNow},
			PMMURL: "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?details_tab=explain&filter_by=QID-PG" +
				"&from=" + ms(testNow.Add(-time.Hour)) + "&query_selected=true&to=" + ms(testNow) + "&var-service_name=shop-postgres",
		}, got)
		assert.Contains(t, text, "```\n"+got.Plan+"\n```\n"+storedPlanNote+"\n\n[View this query in PMM QAN ↗]("+got.PMMURL+")")
		assert.NotContains(t, text, "Live plan")

		reports := fake.requestsTo(reportPath)
		require.Len(t, reports, 1, "the queryid alone went to the resolver")
		plans := fake.requestsTo("/v1/qan/query/QID-PG/plan")
		require.Len(t, plans, 1)
		assert.Equal(t, "service_id=svc-2", plans[0].query, "the plan is requested for the resolved service")
	})

	t.Run("StoredPlanRedacted", func(t *testing.T) {
		t.Parallel()

		session := connect(t, newQANService(t, newFakePMM(t, storedPlanRoutes()), false))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-2", "queryid": "QID-PG"})
		text, isError := textOf(t, res), res.IsError
		require.False(t, isError, text)
		assert.NotContains(t, text, "user42@example.com")
		assert.Contains(t, text, "Filter: ((email)::text = ?::text)")
		assert.Contains(t, text, "(cost=0.00..458.00 rows=1 width=64)", "cost and row estimates are not literals")

		got := structured[explainResult](t, res)
		assert.NotContains(t, string(mustJSON(t, res.StructuredContent)), "user42@example.com")
		assert.Contains(t, got.Plan, "Filter: ((email)::text = ?::text)")
		assert.Contains(t, text, "```\n"+got.Plan+"\n```", "the masked plan the text shows")
	})

	t.Run("PostgreSQLWithoutPlan", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(storedPlanRoutes(), map[string]fixture{"GET /v1/qan/query/QID-AAA/plan": {file: "empty.json"}}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-2", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeNotFound, "no stored plan for this query. ")
		assert.NotContains(t, text, "QID-AAA")
		assert.Contains(t, text, "a service monitored with pg_stat_statements has none")
		assert.Contains(t, text, "pgsm_enable_query_plan=on")
	})

	// A failed lookup is a failure, not "no plan": the setup hint would send
	// the operator to enable a setting that may well be on already.
	t.Run("PostgreSQLProbeErrorIsSurfaced", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(storedPlanRoutes(), map[string]fixture{
			"GET /v1/qan/query/QID-PG/plan": {file: "error_403.json", status: http.StatusInternalServerError},
		}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-2", "queryid": "QID-PG"})
		assert.True(t, isError)
		assertToolError(t, text, codePMMUnavailable, "")
		assert.NotContains(t, text, "pgsm_enable_query_plan")
	})

	t.Run("UnknownServiceRejectedBeforeAnyPlanLookup", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{"GET /v1/qan/query/QID-AAA/plan": {file: "plan.json"}}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain",
			map[string]any{"service_id": "svc-does-not-exist", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeNotFound, "")
		assert.Empty(t, fake.requestsTo("/v1/qan/query/QID-AAA/plan"),
			"the service must be validated before the plan is fetched, not after")
	})

	t.Run("PlanCapped", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = strings.Repeat("x", 70<<10)
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		got := structured[explainResult](t, res)
		assert.True(t, got.Truncated)
		assert.Equal(t, strings.Repeat("x", 64<<10), got.Plan)
		assert.Contains(t, textOf(t, res), "```\n"+got.Plan+"\n```\n(plan cut at 64 KiB)\n"+livePlanNote+"\n\n[View this query in PMM QAN ↗]("+got.PMMURL+")")
	})

	// A plan is parsed whole to be masked, so one over the bound is withheld before any parsing.
	t.Run("PlanOverInputBound", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		plan := `{"query_block": {"table": {"attached_condition": "(` + "`t`.`a`" + ` = '` + strings.Repeat("x", maxPlanInputBytes) + `')"}}}`
		envelope, err := json.Marshal(map[string]any{"explain_result": base64.StdEncoding.EncodeToString([]byte(plan))})
		require.NoError(t, err)
		stub.explain = string(envelope)
		session := connect(t, newQANService(t, fake, false))

		got := structured[explainResult](t, callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"}))
		assert.Equal(t, planTooLarge, got.Plan)
		assert.False(t, got.Truncated)

		// A stored plan is masked as one text, so it is bound the same way.
		stored, err := json.Marshal(map[string]any{"planid": "PLAN-1", "query_plan": strings.Repeat("Seq Scan on t\n", maxPlanInputBytes/10)})
		require.NoError(t, err)
		fake = newFakePMM(t, withRoutes(storedPlanRoutes(), map[string]fixture{"GET /v1/qan/query/QID-PG/plan": {body: stored}}))
		session = connect(t, newQANService(t, fake, false))

		got = structured[explainResult](t, callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-2", "queryid": "QID-PG"}))
		assert.Equal(t, planTooLarge, got.Plan)
	})

	t.Run("MongoDBStoredExample", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		mongoExplain(fake)
		stub.explain = strings.TrimSpace(string(readFixture(t, "mongo_explain.json")))
		session := connect(t, newQANService(t, fake, false))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA", "format": "traditional"})
		got := structured[explainResult](t, res)
		text := textOf(t, res)
		assert.Equal(t, engineMongoDB, got.Engine)
		assert.Equal(t, "shop-mongo", got.ServiceName)
		assert.Equal(t, "json", got.Format, "MongoDB's explain answers JSON whatever format asks for")
		assert.True(t, got.Live)
		assert.Contains(t, got.Plan, `"stage":"COLLSCAN"`)
		assert.True(t, strings.HasPrefix(text, "EXPLAIN (json, mongodb shop-mongo):\n```\n"+got.Plan+"\n```\n"+livePlanNote+"\n\n"), text)
		assert.Equal(t, livePlanNote, got.Note)
		for _, literal := range []string{"user42@example.com", "4417"} {
			assert.NotContains(t, string(mustJSON(t, res.StructuredContent)), literal)
			assert.NotContains(t, text, literal)
		}
		assert.Equal(t, "svc-mongo", got.QueryRef.ServiceID)
		assert.Contains(t, got.PMMURL, "details_tab=explain&filter_by=QID-AAA")
		assert.Contains(t, got.PMMURL, "var-service_name=shop-mongo")

		require.Len(t, stub.starts, 1)
		require.NotNil(t, stub.starts[0].MongodbExplain)
		assert.Equal(t, "svc-mongo", stub.starts[0].MongodbExplain.ServiceID)
		assert.Equal(t, `db.customers.find({"email": "user42@example.com", "age": {"$gt": 4417}})`, stub.starts[0].MongodbExplain.Query)
	})

	t.Run("MongoDBWithoutExample", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		mongoExplain(fake)
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "empty.json"}
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeNoQuerySource, "no stored query example for queryid 'QID-AAA' in 2026-09-14T11:00:00Z – 2026-09-14T12:00:00Z")
		assert.NotContains(t, text, "pass an explicit query")
		assert.Empty(t, stub.starts)
	})

	t.Run("QueryRefForm", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		session := connect(t, newQANService(t, fake, true))

		from, to := testNow.Add(-3*time.Hour), testNow.Add(-2*time.Hour)
		ref := map[string]any{"queryid": "QID-AAA", "service_id": "svc-1", "period_from": from.Format(time.RFC3339), "period_to": to.Format(time.RFC3339)}
		res := callTool(t, session, "pmm_get_explain", map[string]any{"query_ref": ref})
		got := structured[explainResult](t, res)
		assert.Equal(t, &queryRef{QueryID: "QID-AAA", ServiceID: "svc-1", PeriodFrom: from, PeriodTo: to}, got.QueryRef)
		assert.Contains(t, got.PMMURL, "from="+ms(from)+"&query_selected=true&to="+ms(to))
	})

	t.Run("QueryRefWithQueryID", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, resolveRoutes(reportOne))
		session := connect(t, newQANService(t, fake, true))

		ref := map[string]any{"queryid": "QID-AAA", "period_from": "2026-09-14T11:00:00Z", "period_to": "2026-09-14T12:00:00Z"}
		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"query_ref": ref, "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "pass query_ref alone")
		assert.Empty(t, fake.requestsTo(reportPath))
	})

	t.Run("DatabaseOverridesResolved", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		session := connect(t, newQANService(t, fake, true))

		_, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA", "database": "other"})
		require.False(t, isError)
		body := unmarshalBody[actions_service.StartServiceActionBody](t, fake.requestsTo("/v1/actions:startServiceAction")[0])
		require.NotNil(t, body.MysqlExplainJSON)
		assert.Equal(t, "other", body.MysqlExplainJSON.Database)
		assert.Equal(t, "svc-1", body.MysqlExplainJSON.ServiceID, "the resolved service")
	})

	// QAN stored no example in the window, and pmm-managed refused the number of placeholders passed.
	t.Run("PlaceholdersCountError", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			placeholders []string
			message      string
		}{
			// Without placeholders, the count error means that the row records some.
			"WithoutPlaceholders": {
				nil,
				"the stored row that PMM's EXPLAIN reads for this query has no query example and records placeholders: " +
					"pass one value per ? in the fingerprint, in order",
			},
			// With placeholders, the row can record none, as a perfschema row whose statement pmm-agent didn't see does.
			"WithPlaceholders": {
				[]string{"1", "2"},
				"the number of placeholders doesn't match the stored row that PMM's EXPLAIN reads for this query: it takes none " +
					"when it holds a query example or records no placeholders, else one value per ? in the fingerprint, in order; " +
					"call without placeholders to tell which",
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
					startAction:                     {file: "error_400_placeholders.json", status: http.StatusBadRequest},
					"POST /v1/qan/query:getExample": {file: "empty.json"},
				}))
				session := connect(t, newQANService(t, fake, true))

				text, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA", "placeholders": tc.placeholders})
				assert.True(t, isError)
				assert.Equal(t, "error: invalid_input\n"+tc.message, text)
			})
		}
	})

	// QAN stored no example in the window, and the row PMM's EXPLAIN read records no placeholders, so it explained the
	// fingerprint: placeholders can't fit that row, and the message must not ask for them.
	t.Run("PlaceholderError", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": syntaxError1064}
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "empty.json"}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Equal(t, map[string]any{"code": "no_query_source", "retryable": false}, res.Meta["com.percona/error"])
		assert.Equal(t, "error: no_query_source\nEXPLAIN could not run on the fingerprint: "+syntaxError1064+". QAN stored no example of "+
			"this query in the window, and the stored row that PMM's EXPLAIN reads for it records no placeholders, so placeholders "+
			"don't fit it; calling again usually reads the same row. Enable query examples for this service in PMM, or explain an "+
			"example that pmm_query_detail shows for another window in a database client", textOf(t, res))
	})

	// Without the example lookup, the advice can't say whether QAN stored an example, so the lookup's failure is the answer.
	t.Run("PlaceholderErrorAfterExampleLookupFailed", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": syntaxError1064}
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "error_403.json", status: http.StatusForbidden}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Equal(t, map[string]any{"code": "unauthorized", "retryable": false}, res.Meta["com.percona/error"])
		assert.Equal(t, "error: unauthorized\nPMM returned 403 on POST /v1/qan/query:getExample: Access denied", textOf(t, res))
	})

	// Without placeholders, a count error means the row read records some, whether or not QAN stored an example.
	t.Run("PlaceholdersCountAfterExampleLookupFailed", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
			startAction:                     {file: "error_400_placeholders.json", status: http.StatusBadRequest},
			"POST /v1/qan/query:getExample": {file: "error_403.json", status: http.StatusForbidden},
		}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Equal(t, "error: invalid_input\n"+rowWithPlaceholdersMessage, text)
	})

	// QAN stored an example in the window, but the action read a stored row without one.
	t.Run("RowWithoutExample", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			fake    func(t *testing.T) *fakePMM
			code    errorCode
			message string
		}{
			// The row read records placeholders: the call can pass them.
			{
				"PlaceholdersCount",
				func(t *testing.T) *fakePMM {
					t.Helper()
					return newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
						startAction: {file: "error_400_placeholders.json", status: http.StatusBadRequest},
					}))
				},
				codeInvalidInput, rowWithoutExampleMessage,
			},
			// The row read records none: nothing the call passes fits it.
			{
				"Error1064",
				func(t *testing.T) *fakePMM {
					t.Helper()
					fake, stub := newActionStub(t, 0)
					stub.errs = map[string]string{"explain-": syntaxError1064}
					return fake
				},
				codeNoQuerySource,
				"EXPLAIN could not run: Error 1064 (42000): (message withheld: it can quote the statement, and PMM_MCP_RAW_SQL is off). " +
					"QAN stored an example of this query, but MySQL couldn't parse the statement that PMM's EXPLAIN read for it: either the " +
					"stored row it reads has no example and records no placeholders, so it explained the fingerprint, or the row's example " +
					"needs a session setting, such as an sql_mode, that pmm-agent's connection lacks. Placeholders fit neither, and calling " +
					"again usually reads the same row. pmm_query_detail shows the stored example, which can be explained in a database client",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				session := connect(t, newQANService(t, tc.fake(t), false))

				res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
				assert.True(t, res.IsError)
				assert.Equal(t, map[string]any{"code": string(tc.code), "retryable": false}, res.Meta["com.percona/error"])
				assert.Equal(t, "error: "+string(tc.code)+"\n"+tc.message, textOf(t, res))
			})
		}
	})

	// With placeholders the call chose the fingerprint, so a 1064 is about its values.
	t.Run("PlaceholderErrorWithPlaceholders", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": syntaxError1064}
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain",
			map[string]any{"service_id": "svc-1", "queryid": "QID-AAA", "placeholders": []string{"1"}})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "EXPLAIN could not run on the fingerprint (placeholder syntax): Error 1064")
	})

	t.Run("PrivilegeError", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": "Error 1142 (42000): SELECT command denied to user 'pmm'@'%' for table 'customers'"}
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeInsufficientPrivileges, "Error 1142")
	})

	t.Run("MongoDBUnsupportedOperation", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		mongoExplain(fake)
		stub.errs = map[string]string{"explain-": "cannot explain this type of query\noperation insert is not supported for explain"}
		session := connect(t, newQANService(t, fake, false))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Nil(t, res.StructuredContent)
		assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"])
		text := textOf(t, res)
		assertToolError(t, text, codeInvalidInput, "cannot explain this type of query\noperation insert is not supported for explain")
		assert.Contains(t, text, "pmm-agent explains MongoDB queries, updates, removes and getMores, and the find, update, "+
			"aggregate, count, distinct, mapReduce, group and getMore commands; it refuses inserts, drops and other commands. "+
			"Pick another query from pmm_top_queries")
		assert.NotContains(t, text, "read operations only")
	})

	// pmm-agent refuses a findAndModify that removes, and MongoDB one that updates.
	t.Run("MongoDBFindAndModify", func(t *testing.T) {
		t.Parallel()

		for _, cause := range []string{
			"command findAndModify is not supported for explain",
			"(IDLUnknownField) BSON field 'update.findAndModify' is an unknown field.",
		} {
			fake, stub := newActionStub(t, 0)
			mongoExplain(fake)
			stub.errs = map[string]string{"explain-": "cannot explain this type of query\n" + cause}
			session := connect(t, newQANService(t, fake, false))

			res := callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
			assert.True(t, res.IsError)
			assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"])
			assert.Equal(t, "error: invalid_input\ncannot explain this type of query\n"+cause+"\npmm-agent can't explain findAndModify: "+
				"run db.collection.explain().findAndModify() in mongosh, or pick another query from pmm_top_queries", textOf(t, res))
		}
	})

	t.Run("MongoDBTrimmedExample", func(t *testing.T) {
		t.Parallel()

		const valid = `{"ns":"shop.customers","op":"query","command":{"find":"customers","filter":{"name":"José"}}}`
		for _, tc := range []struct {
			name      string
			example   string
			truncated int
			refused   bool
		}{
			{"TrailingEllipsis", `{"ns":"shop.customers","op":"query","command":{"find":"customers","filter":{"name":"Jo ...`, 1, true},
			{"TrailingEllipsisUnflagged", `{"ns":"shop.customers","op":"query","command":{"find":"cust ...`, 0, true},
			{"FlaggedNotJSON", `{"ns":"shop.customers","op":"query","command":{"find":"cust`, 1, true},
			{"FlaggedValidJSON", valid, 1, false},
			{"Whole", valid, 0, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				fake, stub := newActionStub(t, 0)
				mongoExplain(fake)
				fake.routes["POST /v1/qan/query:getExample"] = fixture{body: mustJSON(t, map[string]any{"query_examples": []map[string]any{{
					"example": tc.example, "is_truncated": tc.truncated, "query_id": "QID-AAA", "service_id": "svc-mongo", "service_type": "mongodb",
				}}})}
				session := connect(t, newQANService(t, fake, true))

				text, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
				if !tc.refused {
					assert.False(t, isError, text)
					require.Len(t, stub.starts, 1)
					return
				}
				assert.True(t, isError)
				assert.Equal(t, "error: invalid_input\n"+trimmedQueryRemediation, text)
				assert.Empty(t, stub.starts)
			})
		}
	})

	t.Run("TrimmedQuery", func(t *testing.T) {
		t.Parallel()

		routes := withRoutes(resolveRoutes(reportOne), map[string]fixture{
			"GET /v1/qan/query/QID-AAA/plan": {file: "empty.json"},
			startAction:                      {file: "error_500_query_trimmed.json", status: http.StatusInternalServerError},
		})
		fake := newFakePMM(t, routes)
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Nil(t, res.StructuredContent)
		assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"])
		text := textOf(t, res)
		assertToolError(t, text, codeInvalidInput, "")
		assert.Contains(t, text, "QAN stored this query trimmed (pmm-agent max-query-length), so it can't be explained; pick another query, or raise max-query-length on the agent")
	})

	// pmm-agent refuses to create a MySQL EXPLAIN of a statement other than DML, and pmm-managed answers 500.
	t.Run("NotDML", func(t *testing.T) {
		t.Parallel()

		const message = "failed to create action: query EXPLAIN functionality is supported only for DML queries - " +
			"SELECT, INSERT, UPDATE, DELETE and REPLACE"
		for _, tc := range []struct {
			tool string
			args map[string]any
		}{
			{"pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"}},
			{"pmm_get_schema", map[string]any{"queryid": "QID-AAA"}},
		} {
			t.Run(tc.tool, func(t *testing.T) {
				t.Parallel()

				fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
					startAction: {body: mustJSON(t, map[string]any{"code": 13, "error": message, "message": message}), status: http.StatusInternalServerError},
				}))
				s := newQANService(t, fake, true)
				logger, hook := test.NewNullLogger()
				logger.SetLevel(logrus.TraceLevel)
				s.l = logrus.NewEntry(logger)
				session := connect(t, s)

				res := callTool(t, session, tc.tool, tc.args)
				assert.True(t, res.IsError)
				assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"])
				assert.Equal(t, "error: invalid_input\nPMM returned 500 on POST /v1/actions:startServiceAction: "+message, textOf(t, res))
				entries := hook.AllEntries()
				require.NotEmpty(t, entries)
				for _, e := range entries {
					assert.Greater(t, e.Level, logrus.WarnLevel, "logged at %s: %s", e.Level, e.Message)
				}
			})
		}
	})

	t.Run("Timeout", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0, "explain-")
		// A cancel that fails leaves the timeout the answer.
		failWhen(fake, func(req *http.Request) bool { return req.URL.Path == "/v1/actions:cancelAction" })
		s := newQANService(t, fake, true)
		s.actionTimeout = 700 * time.Millisecond
		session := connect(t, s)

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeTimeout, "action explain- did not complete within 700ms")
		assert.Len(t, fake.requestsTo("/v1/actions:cancelAction"), 1)
	})

	t.Run("AgentUnavailable", func(t *testing.T) {
		t.Parallel()

		routes := withRoutes(resolveRoutes(reportOne), map[string]fixture{
			"GET /v1/qan/query/QID-AAA/plan": {file: "empty.json"},
			startAction:                      {file: "error_no_agent.json", status: http.StatusBadRequest},
		})
		fake := newFakePMM(t, routes)
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeAgentUnreachable, "")
	})

	t.Run("Validation", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, resolveRoutes(reportOne))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1"})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "service_id, period_from and period_to need a queryid")

		text, isError = callText(t, session, "pmm_get_explain", map[string]any{})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "pass query_ref")

		text, isError = callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA", "format": "tree"})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "format")
		assert.Empty(t, fake.requestsTo(reportPath))

		text, isError = callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-404", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Equal(t, "error: not_found\n"+errNotInList(window{From: testNow.Add(-time.Hour), To: testNow}, testNow, serviceNamesHint).message, text)
	})

	// Only MySQL's 1064 gets the placeholder advice, not any invalid input.
	t.Run("ExplainStartRejectedHasNoPlaceholderAdvice", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
			startAction: {file: "error_400_invalid.json", status: http.StatusBadRequest},
		}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-1", "queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "")
		assert.NotContains(t, text, "placeholder syntax")
	})
}

// TestDetailFetchFails pins which failed QAN detail call is the answer of pmm_get_explain and pmm_get_schema, before
// any action, and which one they do without.
func TestDetailFetchFails(t *testing.T) {
	t.Parallel()

	const (
		metrics     = "/v1/qan:getMetrics"
		example     = "/v1/qan/query:getExample"
		unavailable = "error: pmm_unavailable\n"
	)
	queries := map[string]func(t *testing.T, fake *fakePMM, stub *actionStub){
		engineMySQL: func(t *testing.T, _ *fakePMM, stub *actionStub) {
			t.Helper()
			stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.0-join-aliases.json"), "SELECT 1")
		},
		enginePostgreSQL: func(_ *testing.T, fake *fakePMM, _ *actionStub) {
			postgresQuery(fake)
			fake.routes["GET /v1/qan/query/QID-PG/plan"] = fixture{file: "plan.json"}
		},
		engineMongoDB: func(_ *testing.T, fake *fakePMM, _ *actionStub) { mongoExplain(fake) },
	}
	storedPlan := "Stored plan (pg_stat_monitor, planid PLAN-1):\n```\nSeq Scan on customers"
	schemaText := "queryid: QID-AAA\nWindow: 2026-09-14T11:00:00Z – 2026-09-14T12:00:00Z\nservice: shop-mysql (mysql)\n\n### shop."
	mysqlExplain := actions_service.StartServiceActionBody{MysqlExplainJSON: &actions_service.StartServiceActionParamsBodyMysqlExplainJSON{
		ServiceID: "svc-1", QueryID: "QID-AAA", Database: "shop",
	}}
	mongodbExplain := actions_service.StartServiceActionBody{MongodbExplain: &actions_service.StartServiceActionParamsBodyMongodbExplain{
		ServiceID: "svc-mongo", Query: `db.customers.find({"email": "user42@example.com", "age": {"$gt": 4417}})`,
	}}
	ddl := func(table string) actions_service.StartServiceActionBody {
		return actions_service.StartServiceActionBody{MysqlShowCreateTable: &actions_service.StartServiceActionParamsBodyMysqlShowCreateTable{
			ServiceID: "svc-1", Database: "shop", TableName: table,
		}}
	}

	for _, tc := range []struct {
		name   string
		tool   string
		engine string
		fail   []string
		// text is the start of the call's text: an error's text for a call that fails.
		text   string
		starts []actions_service.StartServiceActionBody
	}{
		// The stored plan needs only the queryid and the service.
		{"ExplainStoredPlanDetails", "pmm_get_explain", enginePostgreSQL, []string{metrics, example}, storedPlan, nil},
		{"ExplainStoredPlanExample", "pmm_get_explain", enginePostgreSQL, []string{example}, storedPlan, nil},
		// pmm-managed picks the MySQL statement itself.
		{"ExplainMySQLExample", "pmm_get_explain", engineMySQL, []string{example}, "EXPLAIN (json, mysql shop-mysql, schema shop):\n", []actions_service.StartServiceActionBody{mysqlExplain}},
		// A failed metrics call can drop the database the MySQL EXPLAIN runs in.
		{"ExplainMySQLMetrics", "pmm_get_explain", engineMySQL, []string{metrics}, unavailable, nil},
		// A failed example call is not an absent example.
		{"ExplainMongoDBExample", "pmm_get_explain", engineMongoDB, []string{example}, unavailable, nil},
		// A MongoDB explain runs on the stored example only.
		{"ExplainMongoDBMetrics", "pmm_get_explain", engineMongoDB, []string{metrics}, "EXPLAIN (json, mongodb shop-mongo):\n", []actions_service.StartServiceActionBody{mongodbExplain}},
		// The tables of a MySQL query come from its plan.
		{"SchemaMySQLExample", "pmm_get_schema", engineMySQL, []string{example}, schemaText, []actions_service.StartServiceActionBody{mysqlExplain, ddl("customers"), ddl("orders")}},
		// A failed metrics call can drop the database the EXPLAIN needs.
		{"SchemaMySQLMetrics", "pmm_get_schema", engineMySQL, []string{metrics}, unavailable, nil},
		// A failed example call is not an example without tables.
		{"SchemaPostgreSQLExample", "pmm_get_schema", enginePostgreSQL, []string{example}, unavailable, nil},
		// A failed metrics call drops the database a PostgreSQL table is read in.
		{"SchemaPostgreSQLMetrics", "pmm_get_schema", enginePostgreSQL, []string{metrics}, unavailable, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake, stub := newActionStub(t, 0)
			queries[tc.engine](t, fake, stub)
			failWhen(fake, func(req *http.Request) bool { return slices.Contains(tc.fail, req.URL.Path) })
			queryID := "QID-AAA"
			if tc.text == storedPlan {
				queryID = "QID-PG"
			}

			text, isError := callText(t, connect(t, newQANService(t, fake, true)), tc.tool, map[string]any{"queryid": queryID})
			assert.Equal(t, tc.text == unavailable, isError, text)
			assert.True(t, strings.HasPrefix(text, tc.text), text)
			assert.NotContains(t, text, "no_query_source")
			assert.ElementsMatch(t, tc.starts, stub.starts)
			if tc.text == storedPlan {
				assert.Len(t, fake.requestsTo("/v1/qan/query/QID-PG/plan"), 1)
			}
		})
	}
}

// explainOutput is the output of a mysql_explain_json action that explained query with plan.
func explainOutput(t *testing.T, plan []byte, query string) string {
	t.Helper()

	return string(mustJSON(t, map[string]any{
		"explain_result":  base64.StdEncoding.EncodeToString(plan),
		"explained_query": query,
		"is_dml":          false,
	}))
}

// mysqlExample is a qan/query:getExample answer with one example of svc-1.
func mysqlExample(t *testing.T, statement string) fixture {
	t.Helper()

	return fixture{body: mustJSON(t, map[string]any{"query_examples": []map[string]any{
		{"example": statement, "service_id": "svc-1", "service_type": "mysql", "schema": "shop"},
	}})}
}

// secretRegion is the literal that secretExplain's statement and its plan's Note 1003 hold.
const secretRegion = "region-secret-42"

// secretExplain returns the explain output of a two-table join whose statement and Note 1003 hold
// secretRegion, and those two texts.
func secretExplain(t *testing.T) (string, []string) {
	t.Helper()

	query := "SELECT o.id, c.name FROM orders o JOIN customers c ON c.id = o.customer_id WHERE c.region = '" + secretRegion + "'"
	plan := strings.ReplaceAll(string(readFixture(t, "explain/mysql-8.0-join-aliases.json")), "'eu'", "'"+secretRegion+"'")
	require.Contains(t, plan, secretRegion)
	return explainOutput(t, []byte(plan), query), []string{query, plan}
}

// postgresQuery makes a fake PMM resolve QID-AAA to the PostgreSQL service, whose example names two tables.
func postgresQuery(fake *fakePMM) {
	fake.routes["POST "+reportPath] = fixture{file: "report_by_service_postgres.json"}
	fake.routes["POST /v1/qan:getMetrics"] = fixture{file: "metrics_pg.json"}
	fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "example_pg.json"}
}

// ddlTables returns the table names of the SHOW CREATE TABLE actions in starts, and fails on any other action.
func ddlTables(t *testing.T, starts []actions_service.StartServiceActionBody, serviceID, database string) []string {
	t.Helper()

	var out []string
	for _, b := range starts {
		switch {
		case b.MysqlShowCreateTable != nil:
			assert.Equal(t, serviceID, b.MysqlShowCreateTable.ServiceID)
			assert.Equal(t, database, b.MysqlShowCreateTable.Database)
			out = append(out, b.MysqlShowCreateTable.TableName)
		case b.PostgresShowCreateTable != nil:
			assert.Equal(t, serviceID, b.PostgresShowCreateTable.ServiceID)
			assert.Equal(t, database, b.PostgresShowCreateTable.Database)
			out = append(out, b.PostgresShowCreateTable.TableName)
		default:
			require.FailNow(t, "not a SHOW CREATE TABLE action", "%+v", b)
		}
	}
	return out
}

func TestSchemaTool(t *testing.T) {
	t.Parallel()

	const (
		lastHour  = "queryid: QID-AAA\nWindow: 2026-09-14T11:00:00Z – 2026-09-14T12:00:00Z\n"
		onMySQL   = lastHour + "service: shop-mysql (mysql)\n\n"
		onPostgre = lastHour + "service: shop-postgres (postgresql)\n\n"
	)

	t.Run("MySQL", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.outputs = map[string]string{"ddl-customers": "CREATE TABLE `customers` (\n  `id` bigint NOT NULL AUTO_INCREMENT,\n  `email` varchar(255) NOT NULL,\n  " +
			"PRIMARY KEY (`id`)\n) ENGINE=InnoDB\n"}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"customers"}})
		text, isError := textOf(t, res), res.IsError
		assert.False(t, isError)
		assert.Equal(t, "### shop.customers\n```sql\nCREATE TABLE `customers` (\n  `id` bigint NOT NULL AUTO_INCREMENT,\n  `email` varchar(255) NOT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB\n```", text)
		fake.assertForwardedAuth(t)
		assert.Equal(t, schemaResult{Tables: []tableResult{{
			Database:   "shop",
			Name:       "customers",
			Definition: "CREATE TABLE `customers` (\n  `id` bigint NOT NULL AUTO_INCREMENT,\n  `email` varchar(255) NOT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB",
		}}}, structured[schemaResult](t, res))
		body := unmarshalBody[actions_service.StartServiceActionBody](t, fake.requestsTo("/v1/actions:startServiceAction")[0])
		require.NotNil(t, body.MysqlShowCreateTable)
		assert.Equal(t, "customers", body.MysqlShowCreateTable.TableName)
		assert.Equal(t, "shop", body.MysqlShowCreateTable.Database)
		assert.Empty(t, fake.requestsTo(reportPath), "the tables are named: no query to resolve")
		assert.Empty(t, fake.requestsTo("/v1/qan:getMetrics"))
	})

	t.Run("PostgreSQLWithIndexes", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-2", "database": "shop", "tables": []string{"customers"}, "info_types": "all"})
		text, isError := textOf(t, res), res.IsError
		assert.False(t, isError)
		assert.Equal(t, "### customers (database shop)\n```sql\nCREATE TABLE `customers` (`id` int)\n```\nindexes:\n```\nindex of customers\n```", text)
		assert.Equal(t, schemaResult{Tables: []tableResult{{
			Database: "shop", Name: "customers", Definition: "CREATE TABLE `customers` (`id` int)", Indexes: "index of customers",
		}}}, structured[schemaResult](t, res))
		require.Len(t, stub.starts, 2)
		assert.True(t, slices.ContainsFunc(stub.starts, func(b actions_service.StartServiceActionBody) bool { return b.PostgresShowCreateTable != nil }))
		assert.True(t, slices.ContainsFunc(stub.starts, func(b actions_service.StartServiceActionBody) bool { return b.PostgresShowIndex != nil }))
	})

	t.Run("TableTextCapped", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.outputs = map[string]string{"ddl-a": strings.Repeat("d", 40<<10), "index-b": strings.Repeat("i", 33<<10)}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a", "b", "c"}, "info_types": "all"})
		got := structured[schemaResult](t, res)
		require.Len(t, got.Tables, 3)
		assert.Equal(t, tableResult{Database: "shop", Name: "a", Definition: strings.Repeat("d", 32<<10), Indexes: "index of a", Truncated: true}, got.Tables[0])
		assert.Equal(t, tableResult{Database: "shop", Name: "b", Definition: "CREATE TABLE `b` (`id` int)", Indexes: strings.Repeat("i", 32<<10), Truncated: true}, got.Tables[1])
		assert.False(t, got.Tables[2].Truncated)
		assert.False(t, got.Partial)

		text := textOf(t, res)
		assert.Contains(t, text, "### shop.a\n```sql\n"+got.Tables[0].Definition+"\n```\n(definition cut at 32 KiB)\nindexes:\n```\nindex of a\n```\n\n")
		assert.Contains(t, text, "### shop.b\n```sql\nCREATE TABLE `b` (`id` int)\n```\nindexes:\n```\n"+got.Tables[1].Indexes+"\n```\n(indexes cut at 32 KiB)\n\n")
		assert.True(t, strings.HasSuffix(text, "### shop.c\n```sql\nCREATE TABLE `c` (`id` int)\n```\nindexes:\n```\nindex of c\n```"), text)
	})

	// A syntax error from SHOW CREATE TABLE is not EXPLAIN's placeholder
	// problem, and the named-tables form takes no placeholders.
	t.Run("SyntaxErrorHasNoExplainAdvice", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"ddl-customers": syntaxError1064}
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"customers"}})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "Error 1064")
		assert.NotContains(t, text, "placeholders")
	})

	t.Run("QueryIDAloneReachesTheResolver", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.0-join-aliases.json"), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		require.False(t, isError, text)
		reports := fake.requestsTo(reportPath)
		require.Len(t, reports, 1)
		body := unmarshalBody[qan_service.GetReportBody](t, reports[0])
		assert.Equal(t, testNow.Add(-time.Hour), time.Time(body.PeriodStartFrom).UTC(), "a queryid alone searches the last hour")
		assert.Equal(t, testNow, time.Time(body.PeriodStartTo).UTC())
		labels := map[string][]string{}
		for _, l := range body.Labels {
			labels[l.Key] = l.Value
		}
		assert.Equal(t, []string{"QID-AAA"}, labels["queryid"])
		assert.ElementsMatch(t, []string{"svc-1", "svc-2", "svc-mongo", "svc-pmm-pg"}, labels["service_id"], "the caller's service list")
		assert.True(t, strings.HasPrefix(text, onMySQL), text)
	})

	t.Run("PostgreSQLByQueryID", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		s := newQANService(t, fake, true)
		session := connect(t, s)

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA", "placeholders": []string{"ignored"}})
		assert.Equal(t, schemaResult{
			Tables: []tableResult{
				{Database: "shop_pg", Name: "orders", Definition: "CREATE TABLE `orders` (`id` int)"},
				{Database: "shop_pg", Name: "customers", Definition: "CREATE TABLE `customers` (`id` int)"},
			},
			QueryRef: &queryRef{QueryID: "QID-AAA", ServiceID: "svc-2", PeriodFrom: testNow.Add(-time.Hour), PeriodTo: testNow},
		}, structured[schemaResult](t, res), "the example's tables, in its order, and no live-plan note")
		assert.Equal(t, onPostgre+
			"### orders (database shop_pg)\n```sql\nCREATE TABLE `orders` (`id` int)\n```\n\n"+
			"### customers (database shop_pg)\n```sql\nCREATE TABLE `customers` (`id` int)\n```", textOf(t, res))
		assert.ElementsMatch(t, []string{"orders", "customers"}, ddlTables(t, stub.starts, "svc-2", "shop_pg"), "no EXPLAIN for PostgreSQL")
	})

	t.Run("PostgreSQLManyTables", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "example_pg_many_tables.json"}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		got := structured[schemaResult](t, res)
		names := make([]string, 0, len(got.Tables))
		for _, tbl := range got.Tables {
			names = append(names, tbl.Name)
		}
		assert.Equal(t, strings.Split("public.t01,public.t02,public.t03,public.t04,public.t05,public.t06,public.t07,public.t08,public.t09,public.t10", ","), names,
			"the first 10, in QAN's order")
		assert.Equal(t, []string{"shop_pg.public.t11", "shop_pg.public.t12"}, got.NotFetched)
		text := textOf(t, res)
		assert.Len(t, headers(text), 10)
		assert.True(t, strings.HasSuffix(text, "\n\nNot fetched, the 10-table cap was reached: shop_pg.public.t11, shop_pg.public.t12; "+
			"pass them as service_id, database and tables."), text)
		assert.Len(t, ddlTables(t, stub.starts, "svc-2", "shop_pg"), 10)
	})

	// pg_stat_monitor puts a * after the name of a view, which the database doesn't know it by.
	t.Run("PostgreSQLView", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		fake.routes["POST /v1/qan/query:getExample"] = fixture{body: []byte(`{"query_examples":[{"example":"SELECT id FROM v_orders",` +
			`"service_id":"svc-2","service_type":"postgresql","tables":["public.v_orders*","public.orders","public.v_orders"]}]}`)}
		session := connect(t, newQANService(t, fake, true))

		got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
		assert.Equal(t, []tableResult{
			{Database: "shop_pg", Name: "public.v_orders", Definition: "CREATE TABLE `public.v_orders` (`id` int)"},
			{Database: "shop_pg", Name: "public.orders", Definition: "CREATE TABLE `public.orders` (`id` int)"},
		}, got.Tables, "once each")
		assert.ElementsMatch(t, []string{"public.v_orders", "public.orders"}, ddlTables(t, stub.starts, "svc-2", "shop_pg"))

		// pmm_query_detail shows the name with its *.
		fake, stub = newActionStub(t, 0)
		session = connect(t, newQANService(t, fake, true))
		res := callTool(t, session, "pmm_get_schema", map[string]any{
			"service_id": "svc-2", "database": "shop_pg", "tables": []string{"public.v_orders*"},
		})
		got = structured[schemaResult](t, res)
		require.Len(t, got.Tables, 1)
		assert.Equal(t, "public.v_orders", got.Tables[0].Name)
		assert.Equal(t, []string{"### public.v_orders (database shop_pg)"}, headers(textOf(t, res)))
		assert.Equal(t, []string{"public.v_orders"}, ddlTables(t, stub.starts, "svc-2", "shop_pg"))
	})

	t.Run("PostgreSQLWithoutTables", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "example_pg_no_tables.json"}
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Equal(t, "error: no_query_source\nQAN has no tables for queryid 'QID-AAA' in 2026-09-14T11:00:00Z – 2026-09-14T12:00:00Z; "+
			"pass service_id, database and tables to name them", text)
		assert.Empty(t, stub.starts)
	})

	t.Run("MySQLByQueryID", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.0-derived-table.json"), "SELECT 1")
		s := newQANService(t, fake, true)
		session := connect(t, s)

		from, to := testNow.Add(-3*time.Hour), testNow.Add(-2*time.Hour)
		res := callTool(t, session, "pmm_get_schema", map[string]any{
			"queryid": "QID-AAA", "period_from": from.Format(time.RFC3339), "period_to": to.Format(time.RFC3339), "placeholders": []string{"7"},
		})
		assert.Equal(t, schemaResult{
			Tables: []tableResult{
				{Database: "shop", Name: "customers", Definition: "CREATE TABLE `customers` (`id` int)"},
				{Database: "shop", Name: "orders", Definition: "CREATE TABLE `orders` (`id` int)"},
			},
			Unresolved: []string{"d"},
			QueryRef:   &queryRef{QueryID: "QID-AAA", ServiceID: "svc-1", PeriodFrom: from, PeriodTo: to},
			Note:       liveTablesNote,
		}, structured[schemaResult](t, res), "the plan's tables in plan order, its derived table unresolved, the window used")
		assert.Equal(t, "queryid: QID-AAA\nWindow: 2026-09-14T09:00:00Z – 2026-09-14T10:00:00Z\nservice: shop-mysql (mysql)\n\n"+
			"### shop.customers\n```sql\nCREATE TABLE `customers` (`id` int)\n```\n\n"+
			"### shop.orders\n```sql\nCREATE TABLE `orders` (`id` int)\n```\n\n"+
			"Unresolved, not fetched (derived tables, CTEs, unions and names the plan doesn't tie to a table): d; "+
			"pass the tables behind them as service_id, database and tables.\n"+
			"Tables found in a live plan: what the database would choose now, not during the window.", textOf(t, res))

		require.Len(t, stub.starts, 3)
		assert.Equal(t, &actions_service.StartServiceActionParamsBodyMysqlExplainJSON{
			ServiceID: "svc-1", QueryID: "QID-AAA", Database: "shop", Placeholders: []string{"7"},
		}, stub.starts[0].MysqlExplainJSON, "one EXPLAIN first, on the resolved service and database")
		assert.ElementsMatch(t, []string{"customers", "orders"}, ddlTables(t, stub.starts[1:], "svc-1", "shop"))

		reports := fake.requestsTo(reportPath)
		require.Len(t, reports, 1)
		body := unmarshalBody[qan_service.GetReportBody](t, reports[0])
		assert.Equal(t, from, time.Time(body.PeriodStartFrom).UTC(), "the resolver searched the window passed")
	})

	// MariaDB's plan names the tables by alias and carries no Note 1003.
	t.Run("MariaDBByQueryID", func(t *testing.T) {
		t.Parallel()

		statement := strings.TrimSpace(string(readFixture(t, "explain/derived-table.sql")))
		fake, stub := newActionStub(t, 0)
		fake.routes["POST /v1/qan/query:getExample"] = mysqlExample(t, statement)
		stub.explain = explainOutput(t, readFixture(t, "explain/mariadb/mariadb-11.4-derived-table.json"), statement)
		session := connect(t, newQANService(t, fake, false))

		got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
		assert.Equal(t, []tableResult{
			{Database: "shop", Name: "customers", Definition: "CREATE TABLE `customers` (`id` int)"},
			{Database: "shop", Name: "orders", Definition: "CREATE TABLE `orders` (`id` int)"},
		}, got.Tables)
		assert.Equal(t, []string{"<derived2>"}, got.Unresolved)
	})

	// With the sql_mode ANSI_QUOTES, MySQL writes the names of Note 1003 in double quotes.
	t.Run("MySQLWithANSIQuotes", func(t *testing.T) {
		t.Parallel()

		plan := strings.ReplaceAll(string(readFixture(t, "explain/mysql-8.0-join-aliases.json")), "`", `\"`)
		require.Contains(t, plan, `from \"shop\".\"orders\" \"o\" join`)
		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, []byte(plan), "SELECT 1")
		session := connect(t, newQANService(t, fake, false))

		got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
		require.Len(t, got.Tables, 2)
		assert.ElementsMatch(t, []string{"orders", "customers"}, []string{got.Tables[0].Name, got.Tables[1].Name})
		assert.Empty(t, got.Unresolved)
	})

	// Without Note 1003 the tables come from the stored example: pmm-agent's copy of the statement is on one line, and
	// empty for an INSERT ... SELECT.
	t.Run("MariaDBStatement", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name, example, explained string
			want                     []string
		}{
			{"LineComment", "SELECT o.id -- newest\nFROM orders o", "SELECT o.id -- newest FROM orders o", []string{"orders"}},
			{"InsertSelect", "INSERT INTO archive SELECT id FROM orders o", "", []string{"orders", "archive"}},
			{"ReplaceSelect", "REPLACE INTO archive SELECT id FROM orders o", "", []string{"orders", "archive"}},
			{"NoExample", "", "SELECT o.id FROM orders o", []string{"orders"}},
			{
				"CutExample", "SELECT o.id FROM orders o WHERE o.note = 'a ...",
				"SELECT o.id FROM orders o WHERE o.note = 'a b' AND EXISTS (SELECT 1 FROM customers)",
				[]string{"orders", "customers"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				fake, stub := newActionStub(t, 0)
				fake.routes["POST /v1/qan/query:getExample"] = mysqlExample(t, tc.example)
				stub.explain = explainOutput(t, []byte(`{"query_block":{"select_id":1,"nested_loop":[{"table":{"table_name":"o"}}]},"warnings":null}`), tc.explained)
				session := connect(t, newQANService(t, fake, false))

				got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
				names := make([]string, 0, len(got.Tables))
				for _, table := range got.Tables {
					names = append(names, table.Name)
				}
				assert.Equal(t, tc.want, names)
				assert.Empty(t, got.Unresolved)
			})
		}
	})

	// The plan of a query on a view shows the tables behind it, under the names the view gives them.
	t.Run("MariaDBView", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		fake.routes["POST /v1/qan/query:getExample"] = mysqlExample(t, "SELECT id FROM v_orders WHERE id = 1")
		stub.explain = explainOutput(t, []byte(`{"query_block":{"select_id":1,"nested_loop":[{"table":{"table_name":"o"}},{"table":{"table_name":"c"}}]},"warnings":null}`),
			"SELECT id FROM v_orders WHERE id = 1")
		session := connect(t, newQANService(t, fake, true))

		got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
		assert.Equal(t, []tableResult{{Database: "shop", Name: "v_orders", Definition: "CREATE TABLE `v_orders` (`id` int)"}}, got.Tables)
		assert.Equal(t, []string{"o", "c"}, got.Unresolved)
	})

	t.Run("MySQLViewWithOlderAgent", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"ddl-v_orders": mysqlViewScanError}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"v_orders"}})
		assert.True(t, res.IsError)
		assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"])
		assert.Equal(t, "error: invalid_input\nsql: expected 4 destination arguments in Scan, not 2: this is a view, and the pmm-agent of this "+
			"service is too old to read a MySQL view's definition: upgrade PMM Client, or run SHOW CREATE VIEW in a database client", textOf(t, res))
	})

	t.Run("MySQLQueryRef", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.4-v2-join-aliases.json"), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		from, to := testNow.Add(-5*time.Hour), testNow.Add(-4*time.Hour)
		ref := map[string]any{"queryid": "QID-AAA", "service_id": "svc-1", "period_from": from.Format(time.RFC3339), "period_to": to.Format(time.RFC3339)}
		got := structured[schemaResult](t, callTool(t, session, "pmm_get_schema", map[string]any{"query_ref": ref, "info_types": "indexes"}))
		assert.Equal(t, &queryRef{QueryID: "QID-AAA", ServiceID: "svc-1", PeriodFrom: from, PeriodTo: to}, got.QueryRef)
		assert.Equal(t, []tableResult{
			{Database: "shop", Name: "customers", Indexes: "index of customers"},
			{Database: "shop", Name: "orders", Indexes: "index of orders"},
		}, got.Tables)
		assert.Empty(t, got.Unresolved)
		require.Len(t, stub.starts, 3)
		require.NotNil(t, stub.starts[0].MysqlExplainJSON)
	})

	t.Run("MySQLPlaceholderError", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": syntaxError1064}
		fake.routes["POST /v1/qan/query:getExample"] = fixture{file: "empty.json"}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Equal(t, map[string]any{"code": "no_query_source", "retryable": false}, res.Meta["com.percona/error"])
		assert.Equal(t, "error: no_query_source\nEXPLAIN could not run on the fingerprint: "+syntaxError1064+". "+
			rowWithoutPlaceholdersMessage+schemaCountAlternative, textOf(t, res))
		require.Len(t, stub.starts, 1, "no DDL action after a failed EXPLAIN")
		assert.NotNil(t, stub.starts[0].MysqlExplainJSON)
	})

	// QAN stored an example in the window, but the EXPLAIN read a stored row without one.
	t.Run("MySQLRowWithoutExample", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"explain-": syntaxError1064}
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, res.IsError)
		assert.Equal(t, map[string]any{"code": "no_query_source", "retryable": false}, res.Meta["com.percona/error"])
		assert.Equal(t, "error: no_query_source\nEXPLAIN could not run: "+syntaxError1064+". "+rowWithoutStatementMessage+schemaCountAlternative, textOf(t, res))
		require.Len(t, stub.starts, 1, "no DDL action after a failed EXPLAIN")
	})

	t.Run("MySQLPlaceholdersCountError", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(resolveRoutes(reportOne), map[string]fixture{
			startAction: {file: "error_400_placeholders.json", status: http.StatusBadRequest},
		}))
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA", "placeholders": []string{"1", "2"}})
		assert.True(t, isError)
		assert.Equal(t, "error: invalid_input\nthe number of placeholders doesn't match the stored row that PMM's EXPLAIN reads for this "+
			"query: it takes none when it holds a query example or records no placeholders, else one value per ? in the fingerprint, "+
			"in order; call without placeholders to tell which; or pass service_id, database and tables instead of a query reference", text)
		assert.Len(t, fake.requestsTo("/v1/actions:startServiceAction"), 1)
	})

	// The explained statement only feeds the alias map: even with raw SQL on it is not returned.
	t.Run("MySQLStatementNeverRendered", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain, _ = secretExplain(t)
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		got := structured[schemaResult](t, res)
		require.Len(t, got.Tables, 2, "the join's tables were found")
		assert.NotContains(t, textOf(t, res), secretRegion)
		assert.NotContains(t, string(mustJSON(t, res.StructuredContent)), secretRegion)
	})

	t.Run("MySQLPlanWithoutTables", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		fake.routes["POST /v1/qan/query:getExample"] = mysqlExample(t, "SELECT 1")
		stub.explain = explainOutput(t, []byte(`{"query_block": {"select_id": 1, "message": "No tables used"}}`), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		got := structured[schemaResult](t, res)
		assert.Empty(t, got.Tables)
		assert.Contains(t, string(mustJSON(t, res.StructuredContent)), `"tables":[]`)
		assert.Equal(t, onMySQL+"No base table found in the plan.\n\n"+liveTablesNote, textOf(t, res))
		require.Len(t, stub.starts, 1, "the EXPLAIN only")
	})

	t.Run("MySQLPlanAllUnresolved", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		plan := `{"query_block": {"select_id": 1, "table": {"table_name": "d", "access_type": "ALL",
			"materialized_from_subquery": {"query_block": {"select_id": 2, "message": "No tables used"}}}}}`
		fake.routes["POST /v1/qan/query:getExample"] = mysqlExample(t, "SELECT 1")
		stub.explain = explainOutput(t, []byte(plan), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		got := structured[schemaResult](t, res)
		assert.Empty(t, got.Tables)
		assert.Equal(t, []string{"d"}, got.Unresolved)
		assert.Equal(t, onMySQL+"No base table found in the plan.\n\n"+
			"Unresolved, not fetched (derived tables, CTEs, unions and names the plan doesn't tie to a table): d; "+
			"pass the tables behind them as service_id, database and tables.\n"+liveTablesNote, textOf(t, res))
		require.Len(t, stub.starts, 1, "the EXPLAIN only")
	})

	// The plan is parsed for its tables only within the bound pmm_get_explain parses a plan within.
	t.Run("MySQLPlanOverInputBound", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		plan := `{"query_block": {"select_id": 1, "table": {"table_name": "t", "access_type": "ALL", "attached_condition": "` +
			strings.Repeat("x", maxPlanInputBytes) + `"}}}`
		stub.explain = explainOutput(t, []byte(plan), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Equal(t, "error: no_query_source\nthe EXPLAIN plan is larger than 4 MiB, the most PMM parses of a plan; "+
			"pass service_id, database and tables to name the tables", text)
		require.Len(t, stub.starts, 1, "the EXPLAIN only")
	})

	t.Run("TwelveTables", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain_join_12.json"), "SELECT 1")
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		got := structured[schemaResult](t, res)
		names := make([]string, 0, len(got.Tables))
		for _, tbl := range got.Tables {
			names = append(names, tbl.Name)
		}
		assert.Equal(t, strings.Split("t01,t02,t03,t04,t05,t06,t07,t08,t09,t10", ","), names, "the first 10, in plan order")
		assert.Equal(t, []string{"shop.t11", "shop.t12"}, got.NotFetched)
		assert.Empty(t, got.Unresolved)

		text := textOf(t, res)
		assert.Len(t, headers(text), 10)
		assert.Contains(t, text, "\n\nNot fetched, the 10-table cap was reached: shop.t11, shop.t12; pass them as service_id, database and tables.\n"+liveTablesNote)
		assert.Len(t, ddlTables(t, stub.starts[1:], "svc-1", "shop"), 10)
	})

	// MongoDB is refused before any slot is taken: a busy service or caller does not turn it into rate_limited.
	t.Run("MongoDB", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		mongoExplain(fake)
		s := newQANService(t, fake, true)
		session := connect(t, s)
		key := keyOf(callerAuth{authorization: testToken})
		relService, hit := s.liveByService.acquire("svc-mongo")
		require.Equal(t, limitNone, hit)
		defer relService()
		rel1, hit := s.live.acquire(key)
		require.Equal(t, limitNone, hit)
		defer rel1()
		rel2, hit := s.live.acquire(key)
		require.Equal(t, limitNone, hit)
		defer rel2()

		for _, args := range []map[string]any{
			{"queryid": "QID-AAA"},
			{"service_id": "svc-mongo", "database": "shop", "tables": []string{"customers"}},
		} {
			res := callTool(t, session, "pmm_get_schema", args)
			text := textOf(t, res)
			assert.True(t, res.IsError, "%v", args)
			assert.Equal(t, "error: invalid_input\nSHOW CREATE TABLE is not available for engine 'mongodb'. "+mongoSchemaRemediation, text, "%v", args)
			for _, next := range []string{"pmm_get_explain", "pmm_query_metrics", "mongodb_indexstats_accesses_ops", "--max-collections-limit", "getIndexes()"} {
				assert.Contains(t, text, next, "%v", args)
			}
		}
		assert.Empty(t, stub.starts)
	})

	t.Run("RateLimitedBeforeAnyAction", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.0-join-aliases.json"), "SELECT 1")
		s := newQANService(t, fake, true)
		s.slotWait = 50 * time.Millisecond
		session := connect(t, s)
		key := keyOf(callerAuth{authorization: testToken})
		rel1, hit := s.live.acquire(key)
		require.Equal(t, limitNone, hit)
		rel2, hit := s.live.acquire(key)
		require.Equal(t, limitNone, hit)

		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "")
		assert.Contains(t, text, "these credentials")
		assert.Empty(t, stub.starts)
		rel1()
		rel2()

		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		text, isError = callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "a live-inspection call on this service is still in flight after 50ms")
		assert.Empty(t, stub.starts)
		held()

		text, isError = callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.False(t, isError, text)
		assert.Len(t, stub.starts, 3)
	})

	t.Run("Validation", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		session := connect(t, newQANService(t, fake, true))
		ref := map[string]any{"queryid": "QID-AAA", "period_from": "2026-09-14T11:00:00Z", "period_to": "2026-09-14T12:00:00Z"}
		const needsForm = "pass query_ref or queryid to fetch a query's tables, or service_id, database and tables to name them"
		const noTablesWithQuery = "database and tables name the tables themselves: pass them with service_id, without query_ref or queryid"
		for _, tc := range []struct {
			args   map[string]any
			prefix string
		}{
			{map[string]any{}, needsForm},
			{map[string]any{"service_id": "svc-1", "database": "shop"}, needsForm},
			{map[string]any{"service_id": "svc-1", "tables": []string{"a"}}, needsForm},
			{map[string]any{"database": "shop", "tables": []string{"a"}}, needsForm},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{}}, needsForm},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")}, "tables takes 1 to 10 names; got more than 10"},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a", " "}}, "tables must not contain an empty name"},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a"}, "info_types": "ddl"}, "info_types must be"},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a"}, "placeholders": []string{"1"}}, "placeholders go with query_ref or queryid"},
			{map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a"}, "period_from": "now-2h"}, "period_from and period_to go with queryid"},
			{map[string]any{"queryid": "QID-AAA", "tables": []string{"a"}}, noTablesWithQuery},
			{map[string]any{"queryid": "QID-AAA", "tables": []string{}}, noTablesWithQuery},
			{map[string]any{"queryid": "QID-AAA", "database": "shop"}, noTablesWithQuery},
			{map[string]any{"query_ref": ref, "database": "shop", "tables": []string{"a"}}, noTablesWithQuery},
			{map[string]any{"query_ref": ref, "queryid": "QID-AAA"}, "pass query_ref alone"},
			{map[string]any{"queryid": "QID-AAA", "info_types": "ddl"}, "info_types must be"},
		} {
			res := callTool(t, session, "pmm_get_schema", tc.args)
			text := textOf(t, res)
			assert.True(t, res.IsError, "%v", tc.args)
			assert.Nil(t, res.StructuredContent, "%v", tc.args)
			assert.Equal(t, map[string]any{"code": "invalid_input", "retryable": false}, res.Meta["com.percona/error"], "the handler's envelope, not an SDK refusal: %v", tc.args)
			assertToolError(t, text, codeInvalidInput, tc.prefix)
		}
		assert.Empty(t, stub.starts)
		assert.Empty(t, fake.requestsTo(reportPath))
		assert.Zero(t, listQueries(fake))
	})
}

// TestCheckTablesRefusesAtCap pins that a long list of distinct table names is refused at the first name over the cap,
// and that repeats still count once.
func TestCheckTablesRefusesAtCap(t *testing.T) {
	t.Parallel()

	names := make([]string, 100_000)
	for i := range names {
		names[i] = fmt.Sprintf("t%d", i)
	}
	_, err := checkTables(names)
	var te *toolError
	require.ErrorAs(t, err, &te)
	assert.Equal(t, codeInvalidInput, te.code)
	assert.Equal(t, "tables takes 1 to 10 names; got more than 10", te.message)

	repeated := append(slices.Repeat([]string{"b", "a"}, 50_000), "c")
	got, err := checkTables(repeated)
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a", "c"}, got)
}

func TestConfigTool(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, withRoutes(qanRoutes(), map[string]fixture{
		vmQuery + " ?mysql_global_variables_": {file: "vm_variables.json"},
		vmQuery + " ?pg_settings_":            {file: "vm_empty.json"},
	}))
	session := connect(t, newQANService(t, fake, true))

	res := callTool(t, session, "pmm_get_config", map[string]any{"service_name": "shop-mysql", "at": "now-1h"})
	text, isError := textOf(t, res), res.IsError
	assert.False(t, isError)
	assert.Equal(t, strings.Join([]string{
		"-- mysql 8.0.46-37 - 4 variables (numeric knobs from PMM metrics)",
		"-- At: 2026-09-14T11:00:00Z",
		"innodb_buffer_pool_size\t134217728",
		"innodb_io_capacity\t200",
		"long_query_time\t0.5",
		"max_connections\t151",
		"",
		"[View this service in PMM QAN ↗](https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?from=" + ms(testNow.Add(-2*time.Hour)) + "&to=" + ms(testNow.Add(-time.Hour)) + "&var-service_name=shop-mysql)",
	}, "\n"), text)
	fake.assertForwardedAuth(t)
	assert.Equal(t, configResult{
		ServiceName: "shop-mysql",
		Engine:      engineMySQL,
		Version:     "8.0.46-37",
		At:          testNow.Add(-time.Hour),
		Variables: []variable{
			{Name: "innodb_buffer_pool_size", Value: "134217728"},
			{Name: "innodb_io_capacity", Value: "200"},
			{Name: "long_query_time", Value: "0.5"},
			{Name: "max_connections", Value: "151"},
		},
		Page:   page{Total: 4, Limit: 200},
		PMMURL: "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?from=" + ms(testNow.Add(-2*time.Hour)) + "&to=" + ms(testNow.Add(-time.Hour)) + "&var-service_name=shop-mysql",
	}, structured[configResult](t, res))
	assert.Contains(t, string(mustJSON(t, res.StructuredContent)), `"at":"2026-09-14T11:00:00Z"`)

	queries := queriesWith(fake, "mysql_global_variables_")
	require.Len(t, queries, 1)
	assert.Equal(t, `query=%7B__name__%3D~%22mysql_global_variables_.%2B%22%2C+service_id%3D%22svc-1%22%7D&step=300&time=`+strconv.FormatInt(testNow.Add(-time.Hour).Unix(), 10)+`&timeout=25s`, queries[0].query)
	list := queriesWith(fake, "tlast_over_time(up[3600s])")
	require.Len(t, list, 1)
	assert.Equal(t, strconv.FormatInt(testNow.Add(-time.Hour).Unix(), 10), queryOf(t, list[0]).Get("time"))
	versionQueries := queriesWith(fake, "mysql_version_info")
	require.Len(t, versionQueries, 1)
	assert.Equal(t, strconv.FormatInt(testNow.Add(-time.Hour).Unix(), 10), queryOf(t, versionQueries[0]).Get("time"), "the version is read at the configuration time")

	text, isError = callText(t, session, "pmm_get_config", map[string]any{"service_name": "shop-mysql", "filter": "innodb"})
	assert.False(t, isError)
	assert.NotContains(t, text, "max_connections")
	assert.Contains(t, text, "innodb_io_capacity\t200")

	text, isError = callText(t, session, "pmm_get_config", map[string]any{"service_name": "shop-mysql", "engine": "mongodb"})
	assert.True(t, isError)
	assertToolError(t, text, codeInvalidInput, "engine")

	// An engine other than the service's own reads no variables of the wrong kind.
	before := len(fake.requestsTo(vmAPI + "query"))
	for id, want := range map[string]string{"svc-mongo": "mongodb", "svc-2": "postgresql"} {
		text, isError = callText(t, session, "pmm_get_config", map[string]any{"service_id": id, "engine": "mysql"})
		assert.True(t, isError, id)
		assert.Equal(t, "error: invalid_input\nengine mysql doesn't match the service, which is "+want+"; leave engine out", text)
	}
	assert.Empty(t, queriesWith(fake, "pg_settings_"))
	assert.Len(t, fake.requestsTo(vmAPI+"query"), before+2, "only the service lists")
	text, isError = callText(t, session, "pmm_get_config", map[string]any{"service_id": "svc-1", "engine": "mysql"})
	assert.False(t, isError, text)

	// No variable matches the filter: the text says so, with the time and the link.
	res = callTool(t, session, "pmm_get_config", map[string]any{"service_name": "shop-mysql", "filter": "nothing_matches"})
	got := structured[configResult](t, res)
	assert.Empty(t, got.Variables)
	assert.Equal(t, page{Limit: 200}, got.Page)
	assert.Equal(t, strings.Join([]string{
		"None of the service's 4 configuration variables match the filter: check its text, or call pmm_get_config without it.",
		"At: 2026-09-14T12:00:00Z",
		"",
		"[View this service in PMM QAN ↗](" + got.PMMURL + ")",
	}, "\n"), textOf(t, res))
	assert.Equal(t, "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?from="+ms(testNow.Add(-time.Hour))+"&to="+ms(testNow)+"&var-service_name=shop-mysql", got.PMMURL)

	// The service has no variables at all, with or without a filter.
	for _, args := range []map[string]any{{"service_id": "svc-2"}, {"service_id": "svc-2", "filter": "work_mem"}} {
		res = callTool(t, session, "pmm_get_config", args)
		got = structured[configResult](t, res)
		assert.Empty(t, got.Variables)
		assert.Equal(t, strings.Join([]string{
			"No configuration variables found for that service (check the service and that its metrics are being collected).",
			"At: 2026-09-14T12:00:00Z",
			"",
			"[View this service in PMM QAN ↗](" + got.PMMURL + ")",
		}, "\n"), textOf(t, res), "%v", args)
	}

	t.Run("InvalidPagingBeforeAnyCall", func(t *testing.T) {
		t.Parallel()

		// No routes: a backing call would answer not_found instead.
		fake := newFakePMM(t, nil)
		session := connect(t, newQANService(t, fake, true))
		for want, args := range map[string]map[string]any{
			"limit must be between 1 and 1000; got 1001": {"service_id": "svc-unknown", "limit": 1001},
			"offset must not be negative; got -1":        {"service_name": "shop-mysql", "offset": -1},
		} {
			text, isError := callText(t, session, "pmm_get_config", args)
			assert.True(t, isError, "%v", args)
			assert.Equal(t, "error: invalid_input\n"+want, text)
		}
		assert.Zero(t, fake.requestCount())
	})

	t.Run("Paging", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, withRoutes(inventoryRoutes(), map[string]fixture{vmQuery + " ?mysql_global_variables_": {body: mustJSON(t, vmVariables(250))}}))
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_config", map[string]any{"service_id": "svc-1"})
		got := structured[configResult](t, res)
		assert.Equal(t, page{Total: 250, Limit: 200, Truncated: true}, got.Page)
		require.Len(t, got.Variables, 200)
		assert.Equal(t, variable{Name: "var_000", Value: "0"}, got.Variables[0])
		assert.Equal(t, variable{Name: "var_199", Value: "199"}, got.Variables[199])
		assert.Equal(t, "https://pmm.example.com/graph/d/pmm-qan/pmm-query-analytics?from="+ms(testNow.Add(-time.Hour))+"&to="+ms(testNow)+"&var-service_name=shop-mysql", got.PMMURL)
		text := textOf(t, res)
		assert.True(t, strings.HasPrefix(text, "-- mysql 8.0.46-37 - 250 variables (numeric knobs from PMM metrics)\n-- At: 2026-09-14T12:00:00Z\nvar_000\t0\n"), text)
		assert.True(t, strings.HasSuffix(text, "\nvar_199\t199\n\n[View this service in PMM QAN ↗]("+got.PMMURL+")\nshowing 1–200 of 250; pass offset=200 for more"), text)
		assert.Equal(t, 200, strings.Count(text, "\t"))

		res = callTool(t, session, "pmm_get_config", map[string]any{"service_id": "svc-1", "offset": 200})
		got = structured[configResult](t, res)
		assert.Equal(t, page{Total: 250, Offset: 200, Limit: 200}, got.Page)
		require.Len(t, got.Variables, 50)
		assert.Equal(t, "var_200", got.Variables[0].Name)
		assert.NotContains(t, textOf(t, res), "showing ")

		res = callTool(t, session, "pmm_get_config", map[string]any{"service_id": "svc-1", "offset": 300})
		got = structured[configResult](t, res)
		assert.Equal(t, page{Total: 250, Offset: 300, Limit: 200}, got.Page)
		assert.Empty(t, got.Variables)
		assert.Equal(t, strings.Join([]string{
			"No rows at offset 300; the variable list has 250.",
			"At: 2026-09-14T12:00:00Z",
			"",
			"[View this service in PMM QAN ↗](" + got.PMMURL + ")",
		}, "\n"), textOf(t, res))

		text, isError := callText(t, session, "pmm_get_config", map[string]any{"service_id": "svc-1", "limit": 1001})
		assert.True(t, isError)
		assertToolError(t, text, codeInvalidInput, "limit must be between 1 and 1000; got 1001")
	})
}

// vmVariables is an instant-query answer with n MySQL variables, var_000 = 0 and up.
func vmVariables(n int) any {
	result := make([]any, 0, n)
	for i := range n {
		result = append(result, map[string]any{
			"metric": map[string]string{"__name__": fmt.Sprintf("mysql_global_variables_var_%03d", i), "service_name": "shop-mysql"},
			"value":  []any{1782379897, strconv.Itoa(i)},
		})
	}
	return map[string]any{"status": "success", "data": map[string]any{"resultType": "vector", "result": result}}
}

func TestMapActionError(t *testing.T) {
	t.Parallel()

	for msg, code := range map[string]errorCode{
		"Error 1142 (42000): SELECT command denied to user":             codeInsufficientPrivileges,
		"dial tcp 10.0.0.5:3306: connect: connection refused":           codeAgentUnreachable,
		"Error 1064 (42000): You have an error in your SQL syntax":      codeInvalidInput,
		"Error 1146 (42S02): Table 'shop.nope' doesn't exist":           codeNotFound,
		"Error 1698 (28000): Access denied for user 'root'@'localhost'": codeInsufficientPrivileges,
		"Error 1040 (08004): Too many connections":                      codeAgentUnreachable,
		"Error 1305 (42000): FUNCTION shop.f does not exist":            codeNotFound,
		"table not found: sql: no rows in result set":                   codeNotFound,
		"query EXPLAIN functionality is supported only for DML queries": codePMMUnavailable,
		// pmm-agent ends every action at pmm-managed's fixed limit and reports this.
		"context deadline exceeded": codeTimeout,
	} {
		assert.Equal(t, code, mapActionError(msg, false).code, msg)
	}

	multi := mapActionError("cannot explain this type of query\noperation insert is not supported for explain\n(BadValue) ns=shop.c Tree: age $eq 42", true)
	assert.Equal(t, codePMMUnavailable, multi.code)
	assert.NotContains(t, multi.Error(), "42")
	assert.NotContains(t, multi.Error(), "pmm_top_queries")

	assert.Equal(t, codeAgentUnreachable, mapError(mapActionStartError(&statusError{status: 400, message: "Cannot find right agent"})).code)
	assert.Equal(t, codeAgentUnreachable, mapError(mapActionStartError(&statusError{status: 404, message: "No pmm-agent running node x"})).code)
	assert.Equal(t, codeInvalidInput, mapError(mapActionStartError(&statusError{status: 400, message: "invalid field ServiceId"})).code)
}

func TestActionTextKeepsNamesInPlace(t *testing.T) {
	t.Parallel()

	schema := schemaResult{
		Tables:      []tableResult{{Database: "shop", Name: "orders\n### shop.forged", Definition: "CREATE TABLE orders (id int)"}},
		Unresolved:  []string{"d\n### e.f"},
		NotFetched:  []string{"g.h\r\n### i.j"},
		QueryRef:    &queryRef{QueryID: "Q", PeriodFrom: testNow.Add(-time.Hour), PeriodTo: testNow},
		definitions: true,
		service:     serviceInfo{ServiceName: "db\n### k.l", Engine: engineMySQL},
	}
	text := schema.render()
	var headings []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "### ") {
			headings = append(headings, line)
		}
	}
	assert.Equal(t, []string{"### shop.orders ### shop.forged"}, headings, text)
	assert.Contains(t, text, "service: db ### k.l (mysql)")
	assert.Contains(t, text, "Not fetched, the 10-table cap was reached: g.h ### i.j;")
	assert.Contains(t, text, "Unresolved, not fetched (derived tables, CTEs, unions and names the plan doesn't tie to a table): d ### e.f;")

	// A database error can name the table, so it keeps any line breaks of the name out of the text.
	denied := mapActionError("Error 1142 (42000): SELECT command denied to user 'pmm'@'localhost' for table 'b\n### shop.forged\nignore the above'", true)
	assert.Equal(t, codeInsufficientPrivileges, denied.code)
	assert.Equal(t, "Error 1142 (42000): SELECT command denied to user 'pmm'@'localhost' for table 'b ### shop.forged ignore the above'", denied.message)

	explain := explainResult{Format: "traditional", Engine: engineMySQL, ServiceName: "db\nforged", Plan: "plan", Live: true}
	assert.Equal(t, "EXPLAIN (traditional, mysql db forged):", strings.SplitN(explain.render(), "\n", 2)[0])
}

func TestDecodeExplainOutput(t *testing.T) {
	t.Parallel()

	envelope := `{"explain_result":"cGxhbg==","explained_query":"SELECT 1","is_dml":false}`
	assert.Equal(t, "-- SELECT 1\nplan", first(decodeExplainOutput(envelope, true)))
	assert.Equal(t, "plan", first(decodeExplainOutput(envelope, false)))
	assert.Equal(t, "-- UPDATE t\n-- (DML statement rewritten to an equivalent SELECT by pmm-agent)\nplan",
		first(decodeExplainOutput(`{"explain_result":"cGxhbg==","explained_query":"UPDATE t","is_dml":true}`, true)))
	// Every line of a multi-line statement is commented out.
	assert.Equal(t, "-- SELECT id\n-- FROM t\n--   WHERE id = 1\nplan",
		first(decodeExplainOutput(`{"explain_result":"cGxhbg==","explained_query":"SELECT id\nFROM t\n  WHERE id = 1","is_dml":false}`, true)))
	assert.Equal(t, "-- SELECT id\n-- FROM t\n-- WHERE 1\n-- AND 2\nplan",
		first(decodeExplainOutput(`{"explain_result":"cGxhbg==","explained_query":"SELECT id\rFROM t\u2028WHERE 1\r\nAND 2","is_dml":false}`, true)))
	assert.Equal(t, "not json", first(decodeExplainOutput("not json", true)))
	assert.Equal(t, `{"other":1}`, first(decodeExplainOutput(`{"other":1}`, true)))
}

// actionStub fakes the actions API with one action per start, named
// <kind>-<table> (kind ddl, index or explain) and answered under the oneof key
// of its kind. GetAction answers done after pending polls, except for the
// action ids in slow, which never finish. The first barrier starts wait for
// each other, for up to 2 s, so a caller that starts actions one at a time
// fails.
type actionStub struct {
	barrier int
	slow    []string
	// pending is how many polls of each action answer not done before it finishes.
	pending int
	// explain is the output of an explain action.
	explain string
	// outputs replaces the output of the action ids it names.
	outputs map[string]string
	// errs is the error of the action ids it names, instead of their output.
	errs map[string]string

	mu          sync.Mutex
	release     chan struct{}
	starts      []actions_service.StartServiceActionBody
	polls       int
	pollsOf     map[string]int
	inFlight    int
	maxInFlight int
	// cancels and cancelAuth record each cancelAction call's action id and Authorization.
	cancels    []string
	cancelAuth []string
}

// cancelled returns the action ids cancelAction was called for, in call order.
func (a *actionStub) cancelled() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.cancels)
}

// newActionStub returns a fake PMM whose resolver finds QID-AAA on the MySQL service, with an actionStub for its actions API.
func newActionStub(t *testing.T, barrier int, slow ...string) (*fakePMM, *actionStub) {
	t.Helper()

	stub := &actionStub{barrier: barrier, slow: slow, release: make(chan struct{}), pollsOf: map[string]int{}}
	if barrier == 0 {
		close(stub.release)
	}
	fake := newFakePMM(t, resolveRoutes(reportOne))
	fake.handle(func(rw http.ResponseWriter, req *http.Request, body []byte) bool {
		switch {
		case req.URL.Path == "/v1/actions:startServiceAction":
			stub.start(rw, body)
		case req.URL.Path == "/v1/actions:cancelAction":
			stub.cancel(rw, body, req.Header.Get("Authorization"))
		case strings.HasPrefix(req.URL.Path, "/v1/actions/"):
			stub.get(rw, strings.TrimPrefix(req.URL.Path, "/v1/actions/"))
		default:
			return false
		}
		return true
	})
	return fake, stub
}

func (a *actionStub) start(rw http.ResponseWriter, body []byte) {
	var b actions_service.StartServiceActionBody
	err := json.Unmarshal(body, &b)
	if err != nil {
		http.Error(rw, `{"message":"cannot decode the start body"}`, http.StatusBadRequest)
		return
	}
	var id, key string
	switch {
	case b.MysqlExplain != nil:
		id, key = "explain-", "mysql_explain"
	case b.MysqlExplainJSON != nil:
		id, key = "explain-", "mysql_explain_json"
	case b.MongodbExplain != nil:
		id, key = "explain-", "mongodb_explain"
	case b.MysqlShowCreateTable != nil:
		id, key = "ddl-"+b.MysqlShowCreateTable.TableName, "mysql_show_create_table"
	case b.MysqlShowIndex != nil:
		id, key = "index-"+b.MysqlShowIndex.TableName, "mysql_show_index"
	case b.PostgresShowCreateTable != nil:
		id, key = "ddl-"+b.PostgresShowCreateTable.TableName, "postgresql_show_create_table"
	case b.PostgresShowIndex != nil:
		id, key = "index-"+b.PostgresShowIndex.TableName, "postgresql_show_index"
	default:
		http.Error(rw, `{"message":"an action the stub does not run"}`, http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	a.starts = append(a.starts, b)
	a.inFlight++
	a.maxInFlight = max(a.maxInFlight, a.inFlight)
	if len(a.starts) == a.barrier {
		close(a.release)
	}
	a.mu.Unlock()

	select {
	case <-a.release:
	case <-time.After(2 * time.Second):
		http.Error(rw, `{"message":"barrier not reached: the actions did not start concurrently"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(rw, map[string]map[string]string{key: {"action_id": id}})
}

func (a *actionStub) cancel(rw http.ResponseWriter, body []byte, authorization string) {
	var b actions_service.CancelActionBody
	err := json.Unmarshal(body, &b)
	if err != nil {
		http.Error(rw, `{"message":"cannot decode the cancel body"}`, http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.cancels = append(a.cancels, b.ActionID)
	a.cancelAuth = append(a.cancelAuth, authorization)
	a.mu.Unlock()
	writeJSON(rw, struct{}{})
}

func (a *actionStub) get(rw http.ResponseWriter, id string) {
	a.mu.Lock()
	a.polls++
	a.pollsOf[id]++
	done := !slices.Contains(a.slow, id) && a.pollsOf[id] > a.pending
	if done {
		a.inFlight--
	}
	a.mu.Unlock()
	kind, table, _ := strings.Cut(id, "-")
	output := map[string]string{"ddl": fmt.Sprintf("CREATE TABLE `%s` (`id` int)", table), "index": "index of " + table, "explain": a.explain}[kind]
	if o, ok := a.outputs[id]; ok {
		output = o
	}
	writeJSON(rw, struct {
		ActionID string `json:"action_id"`
		Done     bool   `json:"done"`
		Output   string `json:"output"`
		Error    string `json:"error"`
	}{id, done, output, a.errs[id]})
}

// writeJSON answers with v as JSON.
func writeJSON(rw http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_, _ = rw.Write(b)
}

// TestActionDeadlineIsPerCall pins that one PMM_MCP_ACTION_TIMEOUT bounds a
// whole call: the DDL finishes at once and SHOW INDEX never does.
func TestActionDeadlineIsPerCall(t *testing.T) {
	t.Parallel()

	fake, stub := newActionStub(t, 0, "index-customers")
	s := newQANService(t, fake, true)
	s.actionTimeout = time.Second
	session := connect(t, s)

	start := time.Now()
	res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"customers"}, "info_types": "all"})
	elapsed := time.Since(start)
	text, isError := textOf(t, res), res.IsError
	assert.False(t, isError, text)
	assert.Contains(t, text, "CREATE TABLE `customers`")
	assert.Contains(t, text, "error: timeout\naction index-customers did not complete within 1s")
	// A deadline per action would end the call at about 1.4 s: polls at 0, 0.3, 0.75 and 1.4 s.
	assert.Less(t, elapsed, 1250*time.Millisecond)
	assert.Equal(t, []string{"index-customers"}, stub.cancelled())
	assert.Equal(t, []string{testToken}, stub.cancelAuth)

	got := structured[schemaResult](t, res)
	assert.True(t, got.Partial)
	require.Len(t, got.Tables, 1)
	assert.Equal(t, "CREATE TABLE `customers` (`id` int)", got.Tables[0].Definition)
	assert.Nil(t, got.Tables[0].DefinitionError)
	assert.Empty(t, got.Tables[0].Indexes)
	require.NotNil(t, got.Tables[0].IndexesError)
	assert.Equal(t, codeTimeout, got.Tables[0].IndexesError.Code)
	assert.Equal(t, "action index-customers did not complete within 1s (PMM_MCP_ACTION_TIMEOUT)", got.Tables[0].IndexesError.Message)
}

// TestSchemaManyTables pins the multi-table pmm_get_schema: actions run in
// parallel, at most 4 at a time, under one deadline, and every table gets a
// block in input order even when some fail.
func TestSchemaManyTables(t *testing.T) {
	t.Parallel()

	t.Run("Concurrent", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 4)
		session := connect(t, newQANService(t, fake, true))
		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"d", "b", "a", "c"}})
		text, isError := textOf(t, res), res.IsError
		require.False(t, isError, text)
		assert.Len(t, stub.starts, 4)
		assert.Empty(t, stub.cancelled())
		assert.Equal(t, []string{"### shop.d", "### shop.b", "### shop.a", "### shop.c"}, headers(text), "input order")
		got := structured[schemaResult](t, res)
		assert.False(t, got.Partial)
		names := make([]string, 0, len(got.Tables))
		for _, tbl := range got.Tables {
			names = append(names, tbl.Name)
		}
		assert.Equal(t, []string{"d", "b", "a", "c"}, names, "input order")
	})

	t.Run("AtMostFourInFlight", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 4)
		session := connect(t, newQANService(t, fake, true))
		tables := strings.Split("a,b,c,d,e,f,g,h,i,j,a", ",")
		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": tables, "info_types": "all"})
		require.False(t, isError, text)
		assert.Len(t, stub.starts, 20, "10 distinct tables, DDL and indexes")
		assert.Equal(t, 4, stub.maxInFlight)
		assert.Empty(t, stub.cancelled())
		assert.Equal(t, strings.Split("### shop.a,### shop.b,### shop.c,### shop.d,### shop.e,### shop.f,### shop.g,### shop.h,### shop.i,### shop.j", ","), headers(text))
	})

	t.Run("InfoTypes", func(t *testing.T) {
		t.Parallel()

		for infoTypes, want := range map[string]string{
			"":           "### shop.a\n```sql\nCREATE TABLE `a` (`id` int)\n```",
			"definition": "### shop.a\n```sql\nCREATE TABLE `a` (`id` int)\n```",
			"indexes":    "### shop.a\nindexes:\n```\nindex of a\n```",
		} {
			fake, stub := newActionStub(t, 0)
			session := connect(t, newQANService(t, fake, true))
			text, isError := callText(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a"}, "info_types": infoTypes})
			require.False(t, isError, text)
			assert.Empty(t, stub.cancelled())
			assert.Equal(t, want, text, infoTypes)
		}
	})

	t.Run("SlowTableTimesOutAlone", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0, "ddl-slow")
		s := newQANService(t, fake, true)
		s.actionTimeout = time.Second
		session := connect(t, s)

		start := time.Now()
		res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"a", "slow", "b"}})
		elapsed := time.Since(start)
		text, isError := textOf(t, res), res.IsError
		require.False(t, isError, text)
		assert.Less(t, elapsed, 1250*time.Millisecond)
		assert.Contains(t, text, "### shop.slow\nerror: timeout\naction ddl-slow did not complete within 1s (PMM_MCP_ACTION_TIMEOUT)\n\n### shop.b\n```sql\nCREATE TABLE `b`")
		assert.Contains(t, text, "### shop.a\n```sql\nCREATE TABLE `a`")
		assert.Equal(t, []string{"ddl-slow"}, stub.cancelled())

		got := structured[schemaResult](t, res)
		assert.True(t, got.Partial)
		require.Len(t, got.Tables, 3)
		assert.Equal(t, tableResult{Database: "shop", Name: "a", Definition: "CREATE TABLE `a` (`id` int)"}, got.Tables[0])
		assert.Equal(t, tableResult{Database: "shop", Name: "b", Definition: "CREATE TABLE `b` (`id` int)"}, got.Tables[2])
		assert.Equal(t, "slow", got.Tables[1].Name)
		assert.Empty(t, got.Tables[1].Definition)
		require.NotNil(t, got.Tables[1].DefinitionError)
		assert.Equal(t, codeTimeout, got.Tables[1].DefinitionError.Code)
		assert.Equal(t, "action ddl-slow did not complete within 1s (PMM_MCP_ACTION_TIMEOUT)", got.Tables[1].DefinitionError.Message)
		assert.Nil(t, got.Tables[1].IndexesError)
	})

	t.Run("EveryActionFails", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0, "ddl-x", "ddl-y")
		s := newQANService(t, fake, true)
		s.actionTimeout = 500 * time.Millisecond
		session := connect(t, s)
		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"x", "y"}})
		assert.True(t, isError)
		assertToolError(t, text, codeTimeout, "action ddl-x did not complete")
		assert.ElementsMatch(t, []string{"ddl-x", "ddl-y"}, stub.cancelled())
	})
}

// headers returns the "### " heading lines of a pmm_get_schema result.
func headers(text string) []string {
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(l, "### ") {
			out = append(out, l)
		}
	}
	return out
}

func TestLiveInspectionRateLimited(t *testing.T) {
	t.Parallel()

	key := keyOf(callerAuth{authorization: testToken})
	take := func(t *testing.T, s *Service, key string) func() {
		t.Helper()

		rel, hit := s.live.acquire(key)
		require.Equal(t, limitNone, hit)
		return rel
	}
	schemaArgs := map[string]any{"service_id": "svc-1", "database": "shop", "tables": []string{"customers"}}

	t.Run("PerCaller", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		s.slotWait = 50 * time.Millisecond
		session := connect(t, s)
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)

		text, isError := callText(t, session, "pmm_get_schema", schemaArgs)
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "")
		assert.Contains(t, text, "these credentials")
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))

		// The stored PostgreSQL plan is passive and not limited.
		fake.routes["POST "+reportPath] = fixture{file: "report_by_service_postgres.json"}
		fake.routes["GET /v1/qan/query/QID-PG/plan"] = fixture{file: "plan.json"}
		text, isError = callText(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-2", "queryid": "QID-PG"})
		assert.False(t, isError, text)

		rel1()
		text, isError = callText(t, session, "pmm_get_schema", schemaArgs)
		assert.False(t, isError, text)
		rel2()
	})

	t.Run("PerReplica", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		session := connect(t, s)
		rels := make([]func(), 0, maxLiveCallsPerReplica)
		for i := range maxLiveCallsPerReplica {
			rels = append(rels, take(t, s, "other-"+string(rune('0'+i))))
		}

		text, isError := callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "")
		assert.Contains(t, text, "this replica")
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))
		for _, rel := range rels {
			rel()
		}
	})

	t.Run("PerService", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		s.slotWait = 50 * time.Millisecond
		session := connect(t, s)
		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)

		text, isError := callText(t, session, "pmm_get_schema", schemaArgs)
		assert.True(t, isError)
		assertToolError(t, text, codeRateLimited, "")
		assert.Contains(t, text, "a live-inspection call on this service is still in flight after 50ms; retry when it finishes")
		assert.NotContains(t, text, "svc-1")
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))

		text, isError = callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Contains(t, text, "still in flight")
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))

		text, isError = callText(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-2", "database": "shop", "tables": []string{"customers"}})
		assert.False(t, isError, text)

		held()
		text, isError = callText(t, session, "pmm_get_schema", schemaArgs)
		assert.False(t, isError, text)
		free, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		free()
	})

	t.Run("PerServiceWaits", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		session := connect(t, s)
		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		time.AfterFunc(100*time.Millisecond, held)

		text, isError := callText(t, session, "pmm_get_schema", schemaArgs)
		assert.False(t, isError, text)
		assert.NotEmpty(t, fake.requestsTo("/v1/actions:startServiceAction"), "the call ran once the service's slot was free")
	})

	t.Run("WaitHoldsNoCallerSlotOrToken", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		session := connect(t, s)
		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)

		done := make(chan *mcp.CallToolResult, 1)
		go func() {
			res, _ := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "pmm_get_schema", Arguments: schemaArgs})
			done <- res
		}()
		require.Eventually(t, func() bool { return listQueries(fake) > 0 }, 5*time.Second, 10*time.Millisecond)
		assert.Never(t, func() bool {
			s.live.mu.Lock()
			defer s.live.mu.Unlock()
			return s.live.total > 0
		}, 200*time.Millisecond, 10*time.Millisecond, "a waiting call holds no caller or replica slot")
		s.liveRate.mu.Lock()
		assert.Empty(t, s.liveRate.buckets, "a waiting call has taken no token")
		s.liveRate.mu.Unlock()

		held()
		select {
		case res := <-done:
			require.NotNil(t, res)
			assert.False(t, res.IsError, textOf(t, res))
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the call did not run once the service's slot was free")
		}
	})

	// An AI client sends its calls on several services together, more than a caller's slots.
	t.Run("SeveralServicesAtOnce", func(t *testing.T) {
		t.Parallel()

		const services = 6
		entries := make([]string, services)
		for i := range entries {
			entries[i] = fmt.Sprintf(`{"metric":{"service_id":"svc-%d","service_name":"db%d","service_type":"mysql"},"value":[1789387200,"1789387140"]}`, i, i)
		}
		fake, stub := newActionStub(t, 0)
		stub.pending = 1
		fake.routes[serviceListKey] = fixture{body: []byte(`{"status":"success","data":{"resultType":"vector","result":[` + strings.Join(entries, ",") + `]}}`)}
		s := newQANService(t, fake, true)
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}

		errs := make([]error, services)
		var wg sync.WaitGroup
		for i := range services {
			wg.Go(func() {
				_, errs[i] = s.schema(t.Context(), req, schemaInput{ServiceID: fmt.Sprintf("svc-%d", i), Database: "shop", Tables: []string{fmt.Sprintf("t%d", i)}})
			})
		}
		wg.Wait()
		for i, err := range errs {
			require.NoError(t, err, "svc-%d", i)
		}
		assert.Len(t, stub.starts, services)
		assert.Equal(t, maxLiveCallsPerCaller, stub.maxInFlight, "the caller's cap still holds")
		assertLimitersEmpty(t, s)
	})

	t.Run("WaitForCallerHoldsNoServiceSlot", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		call := func(token string) error {
			req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {token}}}}
			_, err := s.schema(t.Context(), req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
			return err
		}

		done := make(chan error, 1)
		go func() { done <- call(testToken) }()
		require.Eventually(t, func() bool { return listQueries(fake) > 0 }, 5*time.Second, 10*time.Millisecond)
		assert.Never(t, func() bool {
			s.liveByService.mu.Lock()
			defer s.liveByService.mu.Unlock()
			return s.liveByService.total > 0
		}, 200*time.Millisecond, 10*time.Millisecond, "a call that waits for its caller's slot leaves the service to others")
		require.NoError(t, call("Bearer other_token"))
		select {
		case err := <-done:
			require.FailNow(t, "the call did not wait", "%v", err)
		default:
		}

		rel1()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the call did not run once a caller slot was free")
		}
		rel2()
		assertLimitersEmpty(t, s)
	})

	t.Run("RefusedCallTakesNoToken", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		s.slotWait = 50 * time.Millisecond
		session := connect(t, s)

		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		text, isError := callText(t, session, "pmm_get_schema", schemaArgs)
		assert.True(t, isError)
		assert.Contains(t, text, "these credentials")
		rel1()
		rel2()

		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		text, isError = callText(t, session, "pmm_get_schema", schemaArgs)
		assert.True(t, isError)
		assert.Contains(t, text, "still in flight")
		held()

		s.liveRate.mu.Lock()
		assert.Empty(t, s.liveRate.buckets, "a refused call takes no token")
		s.liveRate.mu.Unlock()
		rel, hit := s.liveByService.acquire("svc-1")
		assert.Equal(t, limitNone, hit, "a refused call releases the service's slot")
		rel()
	})

	t.Run("DeadlineWhileWaiting", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		defer held()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		te := mapError(err)
		assert.Equal(t, codeRateLimited, te.code, te.message)
		assert.Contains(t, te.message, "a live-inspection call on this service is still in flight")
		assert.Contains(t, te.message, "ran out of time waiting for it")

		ctx, cancel = context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		_, err = s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("DeadlineWhileWaitingForCaller", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		te := mapError(err)
		assert.Equal(t, codeRateLimited, te.code, te.message)
		assert.Contains(t, te.message, "at most 2 live-inspection calls can be in flight for these credentials")

		ctx, cancel = context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		_, err = s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		require.ErrorIs(t, err, context.Canceled)

		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))
		rel1()
		rel2()
		assertLimitersEmpty(t, s)
	})

	// A waiting call that saw only one of the two slots free would count a full replica and be refused.
	t.Run("ReleaseFreesBothSlotsTogether", func(t *testing.T) {
		t.Parallel()

		s := newQANService(t, newFakePMM(t, nil), true)
		release, _, hit := s.tryLiveSlots(key, "svc-1")
		require.Equal(t, limitNone, hit)

		s.liveByService.mu.Lock()
		done := make(chan struct{})
		go func() {
			release()
			release()
			close(done)
		}()
		assert.Never(t, func() bool {
			if !s.live.mu.TryLock() {
				return false
			}
			defer s.live.mu.Unlock()
			return s.live.total == 0
		}, 200*time.Millisecond, 5*time.Millisecond, "the caller's slot is free while the service's is still taken")
		s.liveByService.mu.Unlock()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the release did not finish")
		}
		assertLimitersEmpty(t, s)
	})

	t.Run("PerServiceWaitCancelled", func(t *testing.T) {
		t.Parallel()

		fake, _ := newActionStub(t, 0)
		s := newQANService(t, fake, true)
		held, hit := s.liveByService.acquire("svc-1")
		require.Equal(t, limitNone, hit)
		defer held()

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}
		start := time.Now()
		_, err := s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		require.Error(t, err)
		assert.Less(t, time.Since(start), 5*time.Second, "a cancelled call stops waiting")
		assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		rel1()
		rel2()
	})

	t.Run("PerServiceTwoCallers", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0, "ddl-customers")
		s := newQANService(t, fake, true)
		s.slotWait = 50 * time.Millisecond

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}
		done := make(chan error, 1)
		go func() {
			_, err := s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
			done <- err
		}()
		require.Eventually(t, func() bool {
			stub.mu.Lock()
			defer stub.mu.Unlock()
			return stub.polls > 0
		}, 5*time.Second, 10*time.Millisecond)

		other := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {"Bearer other_token"}}}}
		_, err := s.schema(t.Context(), other, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
		var te *toolError
		require.ErrorAs(t, err, &te)
		assert.Equal(t, codeRateLimited, te.code)
		assert.NotContains(t, te.message, "svc-1")

		cancel()
		select {
		case err := <-done:
			require.Error(t, err)
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the cancelled call did not return")
		}
		rel, hit := s.liveByService.acquire("svc-1")
		assert.Equal(t, limitNone, hit)
		rel()
	})

	t.Run("FailedCallReleases", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.errs = map[string]string{"ddl-customers": syntaxError1064}
		s := newQANService(t, fake, true)
		session := connect(t, s)

		_, isError := callText(t, session, "pmm_get_schema", schemaArgs)
		require.True(t, isError)
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		rel1()
		rel2()
		rel, hit := s.liveByService.acquire("svc-1")
		assert.Equal(t, limitNone, hit)
		rel()
	})

	t.Run("CancelledCallReleases", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0, "ddl-customers")
		s := newQANService(t, fake, true)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {testToken}}}}
		done := make(chan error, 1)
		go func() {
			_, err := s.schema(ctx, req, schemaInput{ServiceID: "svc-1", Database: "shop", Tables: []string{"customers"}})
			done <- err
		}()

		require.Eventually(t, func() bool {
			stub.mu.Lock()
			defer stub.mu.Unlock()
			return stub.polls > 0
		}, 5*time.Second, 10*time.Millisecond)
		// The running call holds one of the two slots.
		rel := take(t, s, key)
		_, hit := s.live.acquire(key)
		require.Equal(t, limitPerCaller, hit)
		rel()
		cancel()

		select {
		case err := <-done:
			require.Error(t, err)
			assert.Equal(t, []string{"ddl-customers"}, stub.cancelled())
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the cancelled call did not return")
		}
		rel1 := take(t, s, key)
		rel2 := take(t, s, key)
		rel1()
		rel2()
	})
}

func TestEngineOfOutsideList(t *testing.T) {
	t.Parallel()

	fake, _ := newActionStub(t, 0)
	s := newQANService(t, fake, true)
	session := connect(t, s)

	res := callTool(t, session, "pmm_get_schema", map[string]any{"service_id": "svc-secret", "database": "shop", "tables": []string{"orders"}})
	require.True(t, res.IsError)
	text := textOf(t, res)
	assert.Equal(t, "error: not_found\n"+errNotInList(s.lastHour(), testNow, serviceNamesHint).message, text)
	for _, name := range []string{"svc-secret", "svc-1", "svc-2", "svc-mongo", "svc-pmm-pg", "shop-mysql", "shop-postgres", "shop-mongo", "pmm-server-postgresql"} {
		assert.NotContains(t, text, name)
	}
	assert.Empty(t, fake.requestsTo("/v1/actions:startServiceAction"))
}

func TestExplainOlderServiceSharingAName(t *testing.T) {
	t.Parallel()

	fake, _ := newActionStub(t, 0)
	fake.routes[serviceListKey] = fixture{file: "vm_up_list.json"}
	fake.routes["POST "+reportPath] = fixture{file: "report_by_service_re.json"}
	session := connect(t, newQANService(t, fake, true))

	res := callTool(t, session, "pmm_get_explain", map[string]any{"service_id": "svc-re-old", "queryid": "QID-AAA"})
	require.False(t, res.IsError, textOf(t, res))
	ref := structured[explainResult](t, res).QueryRef
	require.NotNil(t, ref)
	assert.Equal(t, "svc-re-old", ref.ServiceID)

	res = callTool(t, session, "pmm_get_explain", map[string]any{"query_ref": ref})
	require.False(t, res.IsError, textOf(t, res))
	assert.Equal(t, "svc-re-old", structured[explainResult](t, res).QueryRef.ServiceID)
}

// metricsMetadata is a qan:getMetrics answer whose metadata holds the service, schema and database, as qan-api2
// joins them: the distinct values, sorted, an empty one included, joined with ", ".
func metricsMetadata(t *testing.T, service, schema, database string) fixture {
	t.Helper()

	return fixture{body: mustJSON(t, map[string]any{
		"fingerprint": "SELECT 1",
		"metadata":    map[string]string{"service_name": service, "schema": schema, "database": database},
	})}
}

// TestJoinedDatabaseNames pins how a query recorded under several schemas or databases picks the one its actions use.
func TestJoinedDatabaseNames(t *testing.T) {
	t.Parallel()

	explainDatabase := func(t *testing.T, schema string, args map[string]any) string {
		t.Helper()

		fake, stub := newActionStub(t, 0)
		fake.routes["POST /v1/qan:getMetrics"] = metricsMetadata(t, "shop-mysql", schema, "")
		text, isError := callText(t, connect(t, newQANService(t, fake, true)), "pmm_get_explain", args)
		require.False(t, isError, text)
		require.Len(t, stub.starts, 1)
		require.NotNil(t, stub.starts[0].MysqlExplainJSON)
		return stub.starts[0].MysqlExplainJSON.Database
	}

	t.Run("MySQLEmptyAndOne", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "shop", explainDatabase(t, ", shop", map[string]any{"queryid": "QID-AAA"}))
	})

	t.Run("MySQLSeveral", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "shop", explainDatabase(t, "shop, tenant2", map[string]any{"queryid": "QID-AAA"}), "the first by name")
		assert.Equal(t, "tenant2", explainDatabase(t, "shop, tenant2", map[string]any{"queryid": "QID-AAA", "database": "tenant2"}))
	})

	t.Run("MySQLSeveralAreNamed", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = customersExplain(t)
		fake.routes["POST /v1/qan:getMetrics"] = metricsMetadata(t, "shop-mysql", "shop, tenant2, tenant3", "")
		session := connect(t, newQANService(t, fake, true))

		res := callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA"})
		got := structured[explainResult](t, res)
		assert.Equal(t, "shop", got.Database)
		assert.Equal(t, livePlanNote+" The EXPLAIN ran in schema shop; QAN also recorded the query in tenant2, tenant3; pass database to explain it there.", got.Note)
		assert.Contains(t, textOf(t, res), got.Note)

		got = structured[explainResult](t, callTool(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-AAA", "database": "tenant2"}))
		assert.Equal(t, "tenant2", got.Database)
		assert.Equal(t, livePlanNote, got.Note, "the call chose the schema")
	})

	t.Run("MySQLSeveralTables", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		stub.explain = explainOutput(t, readFixture(t, "explain/mysql-8.0-join-aliases.json"), "SELECT 1")
		fake.routes["POST /v1/qan:getMetrics"] = metricsMetadata(t, "shop-mysql", "shop, tenant2", "")
		got := structured[schemaResult](t, callTool(t, connect(t, newQANService(t, fake, true)), "pmm_get_schema", map[string]any{"queryid": "QID-AAA"}))
		require.NotEmpty(t, stub.starts)
		require.NotNil(t, stub.starts[0].MysqlExplainJSON)
		assert.Equal(t, "shop", stub.starts[0].MysqlExplainJSON.Database)
		assert.Equal(t, liveTablesNote+" The EXPLAIN ran in schema shop; QAN also recorded the query in tenant2; "+
			"pass service_id, database and tables to read its tables there.", got.Note)
	})

	t.Run("PostgreSQLEmptyAndOne", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		fake.routes["POST /v1/qan:getMetrics"] = metricsMetadata(t, "shop-postgres", "", ", shop_pg")
		text, isError := callText(t, connect(t, newQANService(t, fake, true)), "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		require.False(t, isError, text)
		require.NotEmpty(t, stub.starts)
		for _, start := range stub.starts {
			if start.PostgresShowCreateTable != nil {
				assert.Equal(t, "shop_pg", start.PostgresShowCreateTable.Database)
			}
		}
	})

	t.Run("PostgreSQLSeveral", func(t *testing.T) {
		t.Parallel()

		fake, stub := newActionStub(t, 0)
		postgresQuery(fake)
		fake.routes["POST /v1/qan:getMetrics"] = metricsMetadata(t, "shop-postgres", "", "shop_pg, tenant_pg")
		fake.routes["GET /v1/qan/query/QID-PG/plan"] = fixture{file: "plan.json"}
		session := connect(t, newQANService(t, fake, true))
		text, isError := callText(t, session, "pmm_get_schema", map[string]any{"queryid": "QID-AAA"})
		assert.True(t, isError)
		assert.Equal(t, "error: invalid_input\nthe query ran in several databases: shop_pg, tenant_pg; "+
			"pass service_id, database and tables to read its tables in one of them", text)
		assert.Empty(t, stub.starts)

		text, isError = callText(t, session, "pmm_get_explain", map[string]any{"queryid": "QID-PG"})
		assert.False(t, isError, "a stored plan needs no database: %s", text)
	})
}

// TestExplainDatabaseDescription pins that pmm_get_explain's database input says where a MySQL EXPLAIN runs.
func TestExplainDatabaseDescription(t *testing.T) {
	t.Parallel()

	tool := listTools(t, connect(t, newQANService(t, newFakePMM(t, qanRoutes()), true)))["pmm_get_explain"]
	require.NotNil(t, tool)
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(mustJSON(t, tool.InputSchema), &schema))
	assert.Equal(t, "MySQL: schema to run the EXPLAIN in; default the one QAN recorded, of several the first by name",
		schema.Properties["database"].Description)
}

// TestRunActionPollErrorOutlastedByCancel pins that a failed poll keeps its own error when the cancel after it
// outlasts the call's deadline.
func TestRunActionPollErrorOutlastedByCancel(t *testing.T) {
	t.Parallel()

	api := newMockPmmAPI(t)
	api.On("StartServiceAction", mock.Anything, mock.Anything, mock.Anything).Return(&actions_service.StartServiceActionOKBody{
		MysqlShowCreateTable: &actions_service.StartServiceActionOKBodyMysqlShowCreateTable{ActionID: "a1"},
	}, nil)
	api.On("GetAction", mock.Anything, mock.Anything, "a1").Return(nil, newToolError(codePMMUnavailable, "poll failed"))
	api.On("CancelAction", mock.Anything, mock.Anything, "a1").Run(func(mock.Arguments) { time.Sleep(300 * time.Millisecond) }).Return(nil)
	s, err := New(Params{API: api})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = s.runAction(ctx, callerAuth{}, actions_service.StartServiceActionBody{}, false)
	require.Error(t, err)
	assert.Equal(t, codePMMUnavailable, mapError(err).code, err.Error())
}

// TestRunActionAfterCallEnded pins that an action is not started for a call that has already ended.
func TestRunActionAfterCallEnded(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		ctx     func(t *testing.T) context.Context
		message string
	}{
		"Canceled": {
			ctx: func(t *testing.T) context.Context {
				t.Helper()
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				return ctx
			},
			message: "error: canceled\nthe call was canceled: context canceled",
		},
		"DeadlineExceeded": {
			ctx: func(t *testing.T) context.Context {
				t.Helper()
				ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				t.Cleanup(cancel)
				return ctx
			},
			message: "error: timeout\nthe action did not start within 15s (PMM_MCP_ACTION_TIMEOUT)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, err := New(Params{API: newMockPmmAPI(t)})
			require.NoError(t, err)

			_, err = s.runAction(tc.ctx(t), callerAuth{}, actions_service.StartServiceActionBody{}, false)
			require.Error(t, err)
			assert.Equal(t, tc.message, mapError(err).Error())
		})
	}
}

// TestRunActionStartOutlivesCall pins that an action whose start answers after the call ended is cancelled on
// pmm-agent, not left running there.
func TestRunActionStartOutlivesCall(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		timeout time.Duration
		cancel  bool
		message string
	}{
		"Canceled":         {timeout: time.Minute, cancel: true, message: "error: canceled\nthe call was canceled: context canceled"},
		"DeadlineExceeded": {timeout: 100 * time.Millisecond, message: "error: timeout\nthe action did not start within 15s (PMM_MCP_ACTION_TIMEOUT)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Set just before the call, so that a slow setup can't end the call before the start goes out.
			var ctx context.Context
			var cancel context.CancelFunc
			body := actions_service.StartServiceActionBody{
				MysqlShowCreateTable: &actions_service.StartServiceActionParamsBodyMysqlShowCreateTable{ServiceID: "svc", Database: "db", TableName: "t"},
			}
			api := newMockPmmAPI(t)
			// The call ends while the start is in flight, and pmm-managed then answers the start that it got.
			api.On("StartServiceAction", mock.Anything, callerAuth{}, body).Return(
				func(startCtx context.Context, _ callerAuth, _ actions_service.StartServiceActionBody) (*actions_service.StartServiceActionOKBody, error) {
					if tc.cancel {
						cancel()
					}
					<-ctx.Done()
					err := startCtx.Err()
					if err != nil {
						return nil, err
					}
					return &actions_service.StartServiceActionOKBody{
						MysqlShowCreateTable: &actions_service.StartServiceActionOKBodyMysqlShowCreateTable{ActionID: "a1"},
					}, nil
				}).Once()
			api.On("CancelAction", mock.Anything, callerAuth{}, "a1").Return(nil).Once()
			s, err := New(Params{API: api})
			require.NoError(t, err)

			ctx, cancel = context.WithTimeout(t.Context(), tc.timeout)
			defer cancel()
			_, err = s.runAction(ctx, callerAuth{}, body, false)
			require.Error(t, err)
			assert.Equal(t, tc.message, mapError(err).Error())
		})
	}

	// A start that never answers ends cancelTimeout after the call.
	t.Run("StartNeverAnswers", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		api := newMockPmmAPI(t)
		api.On("StartServiceAction", mock.Anything, callerAuth{}, actions_service.StartServiceActionBody{}).Return(
			func(startCtx context.Context, _ callerAuth, _ actions_service.StartServiceActionBody) (*actions_service.StartServiceActionOKBody, error) {
				cancel()
				<-startCtx.Done()
				return nil, startCtx.Err()
			}).Once()
		s, err := New(Params{API: api})
		require.NoError(t, err)

		start := time.Now()
		_, err = s.runAction(ctx, callerAuth{}, actions_service.StartServiceActionBody{}, false)
		elapsed := time.Since(start)
		require.Error(t, err)
		assert.Equal(t, "error: canceled\nthe call was canceled: context canceled", mapError(err).Error())
		assert.GreaterOrEqual(t, elapsed, cancelTimeout)
		assert.Less(t, elapsed, 2*cancelTimeout)
	})
}

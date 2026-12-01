// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package perfschema

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/mysql"

	"github.com/percona/pmm/agent/utils/tests"
	"github.com/percona/pmm/agent/utils/truncate"
	"github.com/percona/pmm/agent/utils/version"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

func TestPerfSchemaMakeBuckets(t *testing.T) {
	defaultMaxQueryLength := truncate.GetDefaultMaxQueryLength()

	t.Run("Normal", func(t *testing.T) {
		prev := map[string]*eventsStatementsSummaryByDigest{
			"Normal": {
				Digest:          new("Normal"),
				DigestText:      new("SELECT 'Normal'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		current := map[string]*eventsStatementsSummaryByDigest{
			"Normal": {
				Digest:          new("Normal"),
				DigestText:      new("SELECT 'Normal'"),
				CountStar:       15, // +5
				SumRowsAffected: 60, // +10
			},
		}
		actual := makeBuckets(current, prev, logrus.WithField("test", t.Name()), defaultMaxQueryLength)
		require.Len(t, actual, 1)
		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				Queryid:     "Normal",
				Fingerprint: "SELECT 'Normal'",
				AgentType:   inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				NumQueries:  5,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MRowsAffectedCnt: 5,
				MRowsAffectedSum: 10, // 60-50
			},
		}
		tests.AssertBucketsEqual(t, expected, actual[0])
	})

	t.Run("New", func(t *testing.T) {
		prev := make(map[string]*eventsStatementsSummaryByDigest)
		current := map[string]*eventsStatementsSummaryByDigest{
			"New": {
				Digest:          new("New"),
				DigestText:      new("SELECT 'New'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		actual := makeBuckets(current, prev, logrus.WithField("test", t.Name()), defaultMaxQueryLength)
		require.Len(t, actual, 1)
		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				Queryid:     "New",
				Fingerprint: "SELECT 'New'",
				AgentType:   inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				NumQueries:  10,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MRowsAffectedCnt: 10,
				MRowsAffectedSum: 50,
			},
		}
		tests.AssertBucketsEqual(t, expected, actual[0])
	})

	t.Run("Same", func(t *testing.T) {
		prev := map[string]*eventsStatementsSummaryByDigest{
			"Same": {
				Digest:          new("Same"),
				DigestText:      new("SELECT 'Same'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		current := map[string]*eventsStatementsSummaryByDigest{
			"Same": {
				Digest:          new("Same"),
				DigestText:      new("SELECT 'Same'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		actual := makeBuckets(current, prev, logrus.WithField("test", t.Name()), defaultMaxQueryLength)
		require.Empty(t, actual)
	})

	t.Run("Truncate", func(t *testing.T) {
		prev := map[string]*eventsStatementsSummaryByDigest{
			"Truncate": {
				Digest:          new("Truncate"),
				DigestText:      new("SELECT 'Truncate'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		current := make(map[string]*eventsStatementsSummaryByDigest)
		actual := makeBuckets(current, prev, logrus.WithField("test", t.Name()), defaultMaxQueryLength)
		require.Empty(t, actual)
	})

	t.Run("TruncateAndNew", func(t *testing.T) {
		prev := map[string]*eventsStatementsSummaryByDigest{
			"TruncateAndNew": {
				Digest:          new("TruncateAndNew"),
				DigestText:      new("SELECT 'TruncateAndNew'"),
				CountStar:       10,
				SumRowsAffected: 50,
			},
		}
		current := map[string]*eventsStatementsSummaryByDigest{
			"TruncateAndNew": {
				Digest:          new("TruncateAndNew"),
				DigestText:      new("SELECT 'TruncateAndNew'"),
				CountStar:       5,
				SumRowsAffected: 25,
			},
		}
		actual := makeBuckets(current, prev, logrus.WithField("test", t.Name()), defaultMaxQueryLength)
		require.Len(t, actual, 1)
		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				Queryid:     "TruncateAndNew",
				Fingerprint: "SELECT 'TruncateAndNew'",
				AgentType:   inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				NumQueries:  5,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MRowsAffectedCnt: 5,
				MRowsAffectedSum: 25,
			},
		}
		tests.AssertBucketsEqual(t, expected, actual[0])
	})
}

type setupParams struct {
	db                   *reform.DB
	maxQueryLength       int32
	disableQueryExamples bool
}

func setup(t *testing.T, sp *setupParams) *PerfSchema {
	t.Helper()

	truncateQuery := fmt.Sprintf("TRUNCATE /* %s */ ", queryTag)
	_, err := sp.db.Exec(truncateQuery + "performance_schema.events_statements_history")
	require.NoError(t, err)
	_, err = sp.db.Exec(truncateQuery + "performance_schema.events_statements_summary_by_digest")
	require.NoError(t, err)

	newParams := &newPerfSchemaParams{
		Querier:              sp.db.WithTag(queryTag),
		DBCloser:             nil,
		AgentID:              "agent_id",
		MaxQueryLength:       sp.maxQueryLength,
		DisableQueryExamples: sp.disableQueryExamples,
		LogEntry:             logrus.WithField("test", t.Name()),
	}

	p, err := newPerfSchema(newParams)
	require.NoError(t, err)
	require.NoError(t, p.refreshHistoryCache(t.Context()))
	return p
}

// filter removes buckets for queries that are not expected by tests.
func filter(mb []*agentv1.MetricsBucket) []*agentv1.MetricsBucket {
	filterList := map[string]struct{}{
		"ANALYZE TABLE `city`":                            {}, // OpenTestMySQL
		"SHOW GLOBAL VARIABLES WHERE `Variable_name` = ?": {}, // MySQLVersion
		"SHOW VARIABLES LIKE ?":                           {}, // MariaDBVersion
		"SELECT `id` FROM `city` LIMIT ?":                 {}, // waitForFixtures
		"SELECT ID FROM `city` LIMIT ?":                   {}, // waitForFixtures for MariaDB
		"SELECT COUNT ( * ) FROM `city`":                  {}, // actions tests
		"CREATE TABLE IF NOT EXISTS `t1` ( `col1` CHARACTER (?) ) CHARACTER SET `utf8mb4` COLLATE `utf8mb4_general_ci`": {}, // tests for invalid characters

		// to test same query in different DBs (https://perconadev.atlassian.net/browse/PMM-12413).
		"USE `world`":                          {}, // switching DBs
		"USE `world2`":                         {}, // switching DBs
		"CREATE SCHEMA IF NOT EXISTS `world2`": {}, // new DB
		"CREATE TABLE IF NOT EXISTS `world2` . `city` AS SELECT * FROM `world` . `city`": {}, // copying of data
	}
	res := make([]*agentv1.MetricsBucket, 0, len(mb))
	for _, b := range mb {
		switch {
		case strings.Contains(b.Common.Example, "/* agent='perfschema' */"):
			continue
		case strings.Contains(b.Common.Example, "/* agent='slowlog' */"):
			continue
		case strings.Contains(b.Common.Example, "/* agent='connectionchecker' */"):
			continue

		case strings.Contains(b.Common.Example, "/* pmm-agent-tests:MySQLVersion */"):
			continue
		case strings.Contains(b.Common.Example, "/* pmm-agent-tests:waitForFixtures */"):
			continue
		case strings.Contains(b.Common.Fingerprint, "events_statements_history"):
			continue
		case strings.HasPrefix(b.Common.Fingerprint, "SELECT @@`slow_query_log"): // slowlog
			continue
		case strings.HasPrefix(b.Common.Fingerprint, "TRUNCATE"): // OpenTestMySQL
			continue
		}
		if _, ok := filterList[b.Common.Fingerprint]; ok {
			continue
		}

		res = append(res, b)
	}
	return res
}

func prepareDBCopy(t *testing.T, db *reform.DB) {
	t.Helper()

	_, err := db.Exec("CREATE DATABASE IF NOT EXISTS world2")
	require.NoError(t, err)

	_, err = db.Exec("CREATE TABLE IF NOT EXISTS world2.city AS SELECT * FROM world.city") //nolint:unqueryvet
	require.NoError(t, err)

	query := "SELECT /* AllCities controller='test' */ * FROM city"
	_, err = db.Exec(query)
	require.NoError(t, err)
	_, err = db.Exec("USE world2")
	require.NoError(t, err)
	_, err = db.Exec(query)
	require.NoError(t, err)
	_, err = db.Exec("USE world")
	require.NoError(t, err)
}

func TestPerfSchema(t *testing.T) {
	sqlDB := tests.OpenTestMySQL(t)
	t.Cleanup(func() {
		assert.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, mysql.Dialect, reform.NewPrintfLogger(t.Logf))

	updateQuery := fmt.Sprintf("UPDATE /* %s */ ", queryTag)
	_, err := db.Exec(updateQuery + "performance_schema.setup_consumers SET ENABLED='YES'")
	require.NoError(t, err, "failed to enable events_statements_history consumer")

	structs, err := db.SelectAllFrom(setupConsumersView, "ORDER BY NAME")
	require.NoError(t, err)
	tests.LogTable(t, structs)
	structs, err = db.SelectAllFrom(setupInstrumentsView, "ORDER BY NAME")
	require.NoError(t, err)
	tests.LogTable(t, structs)

	var rowsExamined float32
	mySQLVersion, mySQLVendor, _ := version.GetMySQLVersion(t.Context(), db.WithTag("pmm-agent-tests:MySQLVersion"))
	t.Logf("MySQL version: %s, vendor: %s", mySQLVersion, mySQLVendor)
	// MySQL 8.0 and newer, including calendar-versioned releases (26.7 and newer).
	mySQL8Plus := mySQLVendor != version.MariaDBVendor && mySQLVersion.Float() >= 8.0
	var digests map[string]string // digest_text/fingerprint to digest/query_id
	versionVendor := fmt.Sprintf("%s-%s", mySQLVersion, mySQLVendor)
	switch {
	case versionVendor == "5.6-oracle":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "192ad18c482d389f36ebb0aa58311236",
			"SELECT * FROM `city`": "cf5d7abca54943b1aa9e126c85a7d020",
		}
	case versionVendor == "5.7-oracle":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "52f680b0d3b57c2fa381f52038754db4",
			"SELECT * FROM `city`": "05292e6e5fb868ce2864918d5e934cb3",
		}

	case versionVendor == "5.6-percona":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "d8dc769e3126abd5578679f520bad1a5",
			"SELECT * FROM `city`": "6d3c8e264bfdd0ce5d3c81d481148a9c",
		}
	case versionVendor == "5.7-percona":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "049a1b20acee144f86b9a1e4aca398d6",
			"SELECT * FROM `city`": "9c799bdb2460f79b3423b77cd10403da",
		}

	// These versions use SHA-256 digests.
	case mySQL8Plus:
		digests = map[string]string{
			"SELECT `sleep` (?)":   "0b1b1c39d4ee2dda7df2a532d0a23406d86bd34e2cd7f22e3f7e9dedadff9b69",
			"SELECT * FROM `city`": "950bdc225cf73c9096ba499351ed4376f4526abad3d8ceabc168b6b28cfc9eab",
		}
		rowsExamined = 1

	case versionVendor == "10.2-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "fe8d67e28d171893e1b33b179394e592",
			"SELECT * FROM `city`": "7e30fa1763d6d9aa88f359236cedaa78",
		}

	case versionVendor == "10.3-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "b0062e3bc75dd6e57cdc90696ba47688",
			"SELECT * FROM `city`": "f4c92872bdf2de2331aae63a94b51a83",
		}

	case versionVendor == "10.4-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "0a01e0e8325cdd1db9a0746270ab8ce9",
			"SELECT * FROM `city`": "a65e76b1643273fa3206b11c4f4d8739",
		}

	case versionVendor == "11.2-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "ffbde6c4dfda8dff9a4fefd7e8ed648f",
			"SELECT * FROM `city`": "d0f2ac0577a44d383c5c0480a420caeb",
		}

	case versionVendor == "11.4-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "860792b8f3d058489b287e30ccf3beae",
			"SELECT * FROM `city`": "457a868ea48e4571327914f2831d62f5",
		}

		// MariaDB 11.4.14 changed the statement digests.
		var serverVersion string
		require.NoError(t, db.QueryRow("SELECT VERSION()").Scan(&serverVersion))
		var patch int
		_, err = fmt.Sscanf(serverVersion, "11.4.%d", &patch)
		require.NoError(t, err)
		if patch >= 14 {
			digests = map[string]string{
				"SELECT `sleep` (?)":   "59a5ea0349cfcc06c454fd247a4bbc4b",
				"SELECT * FROM `city`": "2e29c1c2ca03addec34d80cac0791c28",
			}
		}

	case versionVendor == "11.5-mariadb":
		digests = map[string]string{
			"SELECT `sleep` (?)":   "860792b8f3d058489b287e30ccf3beae",
			"SELECT * FROM `city`": "457a868ea48e4571327914f2831d62f5",
		}

	default:
		t.Logf("Unhandled version, assuming dummy digests. MySQL version: %s, vendor: %s", mySQLVersion, mySQLVendor)
		digests = map[string]string{
			"SELECT `sleep` (?)":   "TODO-sleep",
			"SELECT * FROM `city`": "TODO-star",
		}
	}

	t.Run("Sleep", func(t *testing.T) {
		m := setup(t, &setupParams{
			db:                   db,
			disableQueryExamples: false,
		})

		_, err := db.Exec("SELECT /* Sleep controller='test' */ sleep(0.1)")
		require.NoError(t, err)

		require.NoError(t, m.refreshHistoryCache(t.Context()))

		buckets, err := m.getNewBuckets(time.Date(2019, 4, 1, 10, 59, 0, 0, time.UTC), 60)
		require.NoError(t, err)
		buckets = filter(buckets)
		require.Len(t, buckets, 1, "%s", tests.FormatBuckets(buckets))

		actual := buckets[0]
		assert.InDelta(t, 0.1, actual.Common.MQueryTimeSum, 0.09)

		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				ExplainFingerprint:  "SELECT `sleep` (:1)",
				PlaceholdersCount:   1,
				Comments:            map[string]string{"controller": "test"},
				Fingerprint:         "SELECT `sleep` (?)",
				Schema:              "world",
				AgentId:             "agent_id",
				PeriodStartUnixSecs: 1554116340,
				PeriodLengthSecs:    60,
				AgentType:           inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				Example:             "SELECT /* Sleep controller='test' */ sleep(0.1)",
				ExampleType:         agentv1.ExampleType_EXAMPLE_TYPE_RANDOM,
				NumQueries:          1,
				MQueryTimeCnt:       1,
				MQueryTimeSum:       actual.Common.MQueryTimeSum,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MRowsSentCnt:     1,
				MRowsSentSum:     1,
				MRowsExaminedCnt: rowsExamined,
				MRowsExaminedSum: rowsExamined,
			},
		}
		expected.Common.Queryid = digests[expected.Common.Fingerprint]
		tests.AssertBucketsEqual(t, expected, actual)
	})

	t.Run("AllCities", func(t *testing.T) {
		m := setup(t, &setupParams{
			db:                   db,
			disableQueryExamples: false,
		})

		_, err := db.Exec("SELECT /* AllCities controller='test' */ * FROM city")
		require.NoError(t, err)

		require.NoError(t, m.refreshHistoryCache(t.Context()))

		buckets, err := m.getNewBuckets(time.Date(2019, 4, 1, 10, 59, 0, 0, time.UTC), 60)
		require.NoError(t, err)
		buckets = filter(buckets)
		require.Len(t, buckets, 1, "%s", tests.FormatBuckets(buckets))

		actual := buckets[0]
		assert.InDelta(t, 0, actual.Common.MQueryTimeSum, 0.09)
		assert.InDelta(t, 0, actual.Mysql.MLockTimeSum, 0.09)
		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				ExplainFingerprint:  "SELECT * FROM `city`",
				Fingerprint:         "SELECT * FROM `city`",
				Comments:            map[string]string{"controller": "test"},
				Schema:              "world",
				AgentId:             "agent_id",
				PeriodStartUnixSecs: 1554116340,
				PeriodLengthSecs:    60,
				AgentType:           inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				Example:             "SELECT /* AllCities controller='test' */ * FROM city",
				ExampleType:         agentv1.ExampleType_EXAMPLE_TYPE_RANDOM,
				NumQueries:          1,
				MQueryTimeCnt:       1,
				MQueryTimeSum:       actual.Common.MQueryTimeSum,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MLockTimeCnt:     actual.Mysql.MLockTimeCnt,
				MLockTimeSum:     actual.Mysql.MLockTimeSum,
				MRowsSentCnt:     1,
				MRowsSentSum:     4079,
				MRowsExaminedCnt: 1,
				MRowsExaminedSum: 4079,
				MFullScanCnt:     1,
				MFullScanSum:     1,
				MNoIndexUsedCnt:  1,
				MNoIndexUsedSum:  1,
			},
		}
		expected.Common.Queryid = digests[expected.Common.Fingerprint]
		tests.AssertBucketsEqual(t, expected, actual)
	})

	t.Run("Same queries in different DBs", func(t *testing.T) {
		m := setup(t, &setupParams{
			db:                   db,
			disableQueryExamples: false,
		})

		prepareDBCopy(t, db)
		defer func() {
			_, err := db.Exec("DROP DATABASE IF EXISTS world2")
			require.NoError(t, err)
		}()

		require.NoError(t, m.refreshHistoryCache(t.Context()))

		buckets, err := m.getNewBuckets(time.Date(2019, 4, 1, 10, 59, 0, 0, time.UTC), 60)
		require.NoError(t, err)
		buckets = filter(buckets)
		require.Len(t, buckets, 2, "%s", tests.FormatBuckets(buckets))

		expectedSchemas := map[string]bool{"world": true, "world2": true}
		actualSchemas := make(map[string]bool)
		for _, b := range buckets {
			assert.InDelta(t, 0, b.Common.MQueryTimeSum, 0.09)
			assert.InDelta(t, 0, b.Mysql.MLockTimeSum, 0.09)

			actualSchemas[b.Common.Schema] = true

			expected := &agentv1.MetricsBucket{
				Common: &agentv1.MetricsBucket_Common{
					ExplainFingerprint:  "SELECT * FROM `city`",
					Fingerprint:         "SELECT * FROM `city`",
					Comments:            map[string]string{"controller": "test"},
					Schema:              b.Common.Schema,
					AgentId:             "agent_id",
					PeriodStartUnixSecs: 1554116340,
					PeriodLengthSecs:    60,
					AgentType:           inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
					Example:             "SELECT /* AllCities controller='test' */ * FROM city",
					ExampleType:         agentv1.ExampleType_EXAMPLE_TYPE_RANDOM,
					NumQueries:          1,
					MQueryTimeCnt:       1,
					MQueryTimeSum:       b.Common.MQueryTimeSum,
				},
				Mysql: &agentv1.MetricsBucket_MySQL{
					MLockTimeCnt:     b.Mysql.MLockTimeCnt,
					MLockTimeSum:     b.Mysql.MLockTimeSum,
					MRowsSentCnt:     1,
					MRowsSentSum:     4079,
					MRowsExaminedCnt: 1,
					MRowsExaminedSum: 4079,
					MFullScanCnt:     1,
					MFullScanSum:     1,
					MNoIndexUsedCnt:  1,
					MNoIndexUsedSum:  1,
				},
			}
			expected.Common.Queryid = digests[expected.Common.Fingerprint]
			tests.AssertBucketsEqual(t, expected, b)
		}

		require.Equal(t, expectedSchemas, actualSchemas)
	})

	t.Run("Invalid UTF-8", func(t *testing.T) {
		m := setup(t, &setupParams{
			db:                   db,
			disableQueryExamples: false,
		})

		_, err := db.Exec("CREATE TABLE if not exists t1(col1 CHAR(100)) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci")
		require.NoError(t, err)
		defer func() {
			_, err := db.Exec("DROP TABLE t1")
			require.NoError(t, err)
		}()

		_, err = db.Exec("SELECT /* t1 controller='test' */ * FROM t1 where col1='Bu\xf1rk'")
		require.NoError(t, err)

		require.NoError(t, m.refreshHistoryCache(t.Context()))
		var example string
		isTruncated := !mySQL8Plus

		switch {
		// Perf schema truncates queries with non-utf8 characters.
		case (mySQLVendor == version.PerconaVendor || mySQLVendor == version.OracleVendor) && mySQLVersion.Float() >= 8.0:
			example = "SELECT /* t1 controller='test' */ * FROM t1 where col1='Bu"
		default:
			example = "SELECT /* t1 controller='test' */ * FROM t1 where col1=..."
		}

		var numQueriesWithWarnings float32
		if mySQLVendor != version.MariaDBVendor {
			numQueriesWithWarnings = 1
		}

		buckets, err := m.getNewBuckets(time.Date(2019, 4, 1, 10, 59, 0, 0, time.UTC), 60)
		require.NoError(t, err)
		buckets = filter(buckets)
		require.Len(t, buckets, 1, "%s", tests.FormatBuckets(buckets))

		actual := buckets[0]
		assert.InDelta(t, 0, actual.Common.MQueryTimeSum, 0.09)
		assert.InDelta(t, 0, actual.Mysql.MLockTimeSum, 0.09)
		expected := &agentv1.MetricsBucket{
			Common: &agentv1.MetricsBucket_Common{
				ExplainFingerprint:     "SELECT * FROM `t1` WHERE `col1` = :1",
				PlaceholdersCount:      1,
				Fingerprint:            "SELECT * FROM `t1` WHERE `col1` = ?",
				Comments:               map[string]string{"controller": "test"},
				Schema:                 "world",
				AgentId:                "agent_id",
				PeriodStartUnixSecs:    1554116340,
				PeriodLengthSecs:       60,
				AgentType:              inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
				Example:                example,
				ExampleType:            agentv1.ExampleType_EXAMPLE_TYPE_RANDOM,
				IsTruncated:            isTruncated,
				NumQueries:             1,
				NumQueriesWithWarnings: numQueriesWithWarnings,
				MQueryTimeCnt:          1,
				MQueryTimeSum:          actual.Common.MQueryTimeSum,
			},
			Mysql: &agentv1.MetricsBucket_MySQL{
				MLockTimeCnt:    actual.Mysql.MLockTimeCnt,
				MLockTimeSum:    actual.Mysql.MLockTimeSum,
				MFullScanCnt:    1,
				MFullScanSum:    1,
				MNoIndexUsedCnt: 1,
				MNoIndexUsedSum: 1,
			},
		}
		// We are not testing query id here.
		actual.Common.Queryid = expected.Common.Queryid
		tests.AssertBucketsEqual(t, expected, actual)

		structs, err = db.SelectAllFrom(eventsStatementsHistoryView, "ORDER BY SQL_TEXT")
		require.NoError(t, err)
		tests.LogTable(t, structs)
	})

	t.Run("DisableQueryExamples", func(t *testing.T) {
		m := setup(t, &setupParams{
			db:                   db,
			disableQueryExamples: true,
		})
		_, err = db.Exec("SELECT 1, 2, 3, 4, id FROM city WHERE id = 1")
		require.NoError(t, err)

		require.NoError(t, m.refreshHistoryCache(t.Context()))

		buckets, err := m.getNewBuckets(time.Date(2019, 4, 1, 10, 59, 0, 0, time.UTC), 60)
		require.NoError(t, err)

		require.NotEmpty(t, buckets)
		for _, b := range buckets {
			assert.NotEmpty(t, b.Common.Queryid)
			assert.NotEmpty(t, b.Common.Fingerprint)
			assert.Empty(t, b.Common.Example)
		}
	})
}

func TestPerfSchemaMakeBucketsSkipsRealTimeAnalyticsQueries(t *testing.T) {
	t.Parallel()

	// The digest text keeps the tag column but not the comment.
	const rtaDigest = "SELECT NULL AS `pmm_agent_rta` , `pps` . `THREAD_ID` AS `thd_id` , `pps` . `PROCESSLIST_ID` AS `conn_id`"

	current := map[string]*eventsStatementsSummaryByDigest{
		"rta":  {Digest: new("rta"), DigestText: new(rtaDigest), CountStar: 30},
		"user": {Digest: new("user"), DigestText: new("SELECT `c` FROM `sbtest1` WHERE `id` = ?"), CountStar: 7},
		// An application query that uses the tag as an identifier is the monitored workload.
		"app": {Digest: new("app"), DigestText: new("SELECT `c` AS `pmm_agent_rta` FROM `pmm_agent_rta` WHERE `id` = ?"), CountStar: 3},
	}

	actual := makeBuckets(current, map[string]*eventsStatementsSummaryByDigest{}, logrus.WithField("test", t.Name()), truncate.GetDefaultMaxQueryLength())
	queryIDs := make([]string, 0, len(actual))
	for _, bucket := range actual {
		queryIDs = append(queryIDs, bucket.Common.Queryid)
	}
	assert.ElementsMatch(t, []string{"user", "app"}, queryIDs)
}

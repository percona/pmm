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

package actions

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/percona/pmm/agent/utils/tests"
	agentv1 "github.com/percona/pmm/api/agent/v1"
)

func TestCheckSingleStatement(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		q   string
		err string
	}{
		{q: "SELECT 1"},
		{q: "SELECT 1;"},
		{q: "SELECT 1 ;; \n"},
		{q: "SELECT 1; -- done"},
		{q: "SELECT 1; /* done */"},
		{q: "/* agent='a;b' */ SELECT ';'"},
		{q: "SELECT 'it''s; fine'"},
		{q: `SELECT E'\'; still a literal'`},
		{q: `SELECT "odd;name" FROM t`},
		{q: "SELECT $$;$$, $tag$ a; $$ b $tag$"},
		{q: "SELECT $1, $2 FROM t WHERE a = $1"},
		{q: "SELECT a$b$ FROM t; "},
		{q: "SELECT /* a /* nested; */ still; */ 1"},
		{q: "SELECT 1 -- trailing; comment\n"},
		{q: "", err: "empty statement"},
		{q: " ; ;", err: "empty statement"},
		{q: "-- only a comment", err: "empty statement"},
		{q: "SELECT 1; SELECT 2", err: "multiple statements are not allowed"},
		{q: "SELECT 1; 'x'", err: "multiple statements are not allowed"},
		{q: "SELECT 1;$$x$$", err: "multiple statements are not allowed"},
		{q: "SELECT 'a'; DROP TABLE t", err: "multiple statements are not allowed"},
		{q: "SELECT 1; COMMIT; DROP TABLE t", err: "multiple statements are not allowed"},
		{q: `SELECT 'a\'; DROP TABLE t; --'`, err: "multiple statements are not allowed"},
		{q: `SELECT E'a\'; DROP TABLE t; --'`},
		{q: "SELECT 1 /* unterminated; DROP"},
	} {
		t.Run(tc.q, func(t *testing.T) {
			t.Parallel()
			err := checkSingleStatement(tc.q)
			if tc.err == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tc.err)
		})
	}
}

func TestJSONValue(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	assert.Equal(t, "abc", jsonValue([]byte("abc")))
	assert.Equal(t, "2026-01-02T03:04:05.000000006Z", jsonValue(ts))
	assert.Equal(t, "NaN", jsonValue(math.NaN()))
	assert.Equal(t, "+Inf", jsonValue(math.Inf(1)))
	assert.InDelta(t, 1.5, jsonValue(1.5), 0)
	assert.Equal(t, int64(7), jsonValue(int64(7)))
	assert.Nil(t, jsonValue(nil))
}

func TestNewPostgreSQLExecuteActionRefuses(t *testing.T) {
	t.Parallel()

	_, err := NewPostgreSQLExecuteAction("", 0, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
		Statement: "SELECT 1; SELECT 2",
	}, os.TempDir())
	require.EqualError(t, err, "multiple statements are not allowed")

	_, err = NewPostgreSQLExecuteAction("", 0, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
		Statement:  "SELECT 1",
		ReadOnly:   true,
		Autocommit: true,
	}, os.TempDir())
	require.EqualError(t, err, "read_only and autocommit are mutually exclusive")
}

func TestPostgreSQLExecute(t *testing.T) {
	t.Parallel()

	dsn := tests.GetTestPostgreSQLDSN(t)
	db := tests.OpenTestPostgreSQL(t)
	t.Cleanup(func() {
		assert.NoError(t, db.Close())
	})

	run := func(t *testing.T, params *agentv1.StartActionRequest_PostgreSQLExecuteParams) (*agentv1.PostgreSQLExecuteResult, error) {
		t.Helper()
		params.Dsn = dsn
		a, err := NewPostgreSQLExecuteAction("", 0, params, os.TempDir())
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		b, err := a.Run(ctx)
		if err != nil {
			return nil, err
		}
		var res agentv1.PostgreSQLExecuteResult
		require.NoError(t, json.Unmarshal(b, &res))
		return &res, nil
	}

	t.Run("Select", func(t *testing.T) {
		t.Parallel()
		res, err := run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement: "SELECT g, 'x' || g AS name FROM generate_series(1, $1::int) AS g",
			Args:      []string{"5"},
			MaxRows:   3,
			ReadOnly:  true,
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"g", "name"}, res.Columns)
		assert.Equal(t, [][]any{{1.0, "x1"}, {2.0, "x2"}, {3.0, "x3"}}, res.Rows)
		assert.True(t, res.Truncated)
		assert.Equal(t, int64(5), res.RowsAffected)
	})

	t.Run("ReadOnlyRefusesWrites", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement: "CREATE TEMPORARY TABLE pmm_execute_ro (a int)",
			ReadOnly:  true,
		})
		require.ErrorContains(t, err, "read-only transaction")
	})

	t.Run("RowsAffected", func(t *testing.T) {
		t.Parallel()
		res, err := run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement: "WITH t AS (SELECT g FROM generate_series(1, 4) AS g) SELECT count(*) FROM t",
		})
		require.NoError(t, err)
		assert.Equal(t, [][]any{{4.0}}, res.Rows)

		res, err = run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement: "CREATE TEMPORARY TABLE pmm_execute_rw AS SELECT g FROM generate_series(1, 4) AS g",
		})
		require.NoError(t, err)
		assert.Nil(t, res.Columns)
		assert.Equal(t, int64(4), res.RowsAffected)
	})

	t.Run("StatementTimeout", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement:        "SELECT pg_sleep(5)",
			StatementTimeout: durationpb.New(100 * time.Millisecond),
		})
		require.ErrorContains(t, err, "statement timeout")
	})

	t.Run("Autocommit", func(t *testing.T) {
		t.Parallel()
		_, err := run(t, &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Statement:  "VACUUM pg_catalog.pg_am",
			Autocommit: true,
		})
		require.NoError(t, err)
	})
}

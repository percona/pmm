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

package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// otelTestDSN is the DSN of `make test-env-up` with the given user, whose password is its own name unless it is default.
func otelTestDSN(t *testing.T, user string) string {
	t.Helper()
	dsn, ok := os.LookupEnv("QANAPI_DSN_TEST")
	if !ok {
		dsn = "clickhouse://default:clickhouse@127.0.0.1:19000/pmm_test"
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	if user != "default" {
		u.User = url.UserPassword(user, user)
	}
	return u.String()
}

func TestSetupOtelDBCreatesAndMigrates(t *testing.T) {
	t.Parallel()

	const db = "otel_setup_test"
	node := testNode(t, db)
	for range 2 {
		err := setupOtelDB(t.Context(), otelTestDSN(t, "default"), replicatedDB{name: db, rowsTable: "logs"}, false, "", nil)
		require.NoError(t, err)
	}

	var tables []string
	err := node.db.SelectContext(t.Context(), &tables, "SELECT name FROM system.tables WHERE database = ? ORDER BY name", db)
	require.NoError(t, err)
	assert.Equal(t, []string{"logs", "otel_schema_migrations"}, tables)
}

// In PMM HA, the migrations would mark the database as PMM's, and the next repair could drop it.
func TestSetupOtelDBKeepsADatabaseThatIsNotPMMs(t *testing.T) {
	t.Parallel()

	const db = "otel_setup_foreign_test"
	node := testNode(t, db)
	for _, q := range []string{"CREATE DATABASE " + db, "CREATE TABLE " + db + ".otel_logs (x UInt8) ENGINE = Memory"} {
		_, err := node.db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}

	err := setupOtelDB(t.Context(), otelTestDSN(t, "default"), otelTestDB(db), false, "", []chNode{node})
	require.ErrorIs(t, err, errNotPMMs)

	var tables []string
	err = node.db.SelectContext(t.Context(), &tables, "SELECT name FROM system.tables WHERE database = ?", db)
	require.NoError(t, err)
	assert.Equal(t, []string{"otel_logs"}, tables)
}

// An external ClickHouse, whose user first may not create a database.
func TestSetupOtelDBAfterTheRightIsGranted(t *testing.T) {
	t.Parallel()

	const db, user = "otel_grant_test", "otel_grant_test_user"
	node := testNode(t, db)
	exec := func(query string) {
		t.Helper()
		_, err := node.db.ExecContext(t.Context(), query)
		require.NoError(t, err, query)
	}
	exec("DROP USER IF EXISTS " + user)
	exec("CREATE USER " + user + " IDENTIFIED BY '" + user + "'")
	t.Cleanup(func() {
		_, err := node.db.ExecContext(context.WithoutCancel(t.Context()), "DROP USER IF EXISTS "+user)
		assert.NoError(t, err)
	})
	setup := func() error {
		return setupOtelDB(t.Context(), otelTestDSN(t, user), replicatedDB{name: db, rowsTable: "logs"}, false, "", nil)
	}

	require.ErrorContains(t, setup(), "Not enough privileges")

	exec("GRANT CREATE DATABASE, CREATE TABLE, SHOW, SELECT, INSERT ON " + db + ".* TO " + user)
	exec("GRANT TABLE ENGINE ON * TO " + user)
	require.NoError(t, setup())
	var n uint64
	require.NoError(t, node.db.GetContext(t.Context(), &n, "SELECT count() FROM system.tables WHERE database = ? AND name = 'logs'", db))
	assert.Equal(t, uint64(1), n)
}

// The loop repeats setupOtelDB every minute until the cause is gone.
//
//nolint:paralleltest // it counts the goroutines of the whole process
func TestSetupOtelDBLeavesNothingBehindWhenItFails(t *testing.T) {
	const db, user = "otel_leftovers_test", "otel_leftovers_test_user"
	node := testNode(t, db)
	exec := func(query string) {
		t.Helper()
		_, err := node.db.ExecContext(context.WithoutCancel(t.Context()), query)
		require.NoError(t, err, query)
	}
	exec("DROP USER IF EXISTS " + user)
	exec("CREATE USER " + user + " IDENTIFIED BY '" + user + "'")
	t.Cleanup(func() { exec("DROP USER IF EXISTS " + user) })

	dsn, err := url.Parse(otelTestDSN(t, user))
	require.NoError(t, err)
	wrongPassword, noAnswer := *dsn, *dsn
	wrongPassword.User = url.UserPassword(user, "wrong")
	noAnswer.Host = "127.0.0.1:1"

	for name, tc := range map[string]struct {
		dsn  url.URL
		want string
	}{
		"no right to create the database": {*dsn, "Not enough privileges"},
		"wrong password":                  {wrongPassword, "Authentication failed"},
		"no answer":                       {noAnswer, "connection refused"},
	} {
		t.Run(name, func(t *testing.T) {
			setup := func() error {
				return setupOtelDB(t.Context(), tc.dsn.String(), replicatedDB{name: db, rowsTable: "logs"}, false, "", nil)
			}
			first := setup()
			require.ErrorContains(t, first, tc.want)

			before := runtime.NumGoroutine()
			for range 20 {
				// The loop logs an error only when it differs from the previous one.
				require.EqualError(t, setup(), first.Error())
			}
			// The goroutines of a closed connection end a moment later.
			assert.EventuallyWithT(t, func(c *assert.CollectT) {
				assert.LessOrEqual(c, runtime.NumGoroutine(), before+1, "one is this check's own")
			}, 5*time.Second, 50*time.Millisecond)
		})
	}
}

func TestRunOtelSetupLoopRetriesUntilSuccess(t *testing.T) {
	t.Parallel()

	t.Run("until it succeeds, with a repeated error logged once", func(t *testing.T) {
		t.Parallel()

		logger, hook := logrustest.NewNullLogger()
		results := []error{errors.New("no right"), errors.New("no right"), errors.New("no answer"), errors.New("no right"), nil}
		calls := 0
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runOtelSetupLoop(ctx, logrus.NewEntry(logger), time.Millisecond, nil, func(context.Context) error {
			calls++
			if calls == len(results) {
				cancel() // the loop would wait for the next check
			}
			return results[calls-1]
		})
		assert.Equal(t, len(results), calls)

		var logged []string
		for _, e := range hook.AllEntries() {
			if err, ok := e.Data[logrus.ErrorKey].(error); ok {
				assert.Equal(t, logrus.ErrorLevel, e.Level)
				logged = append(logged, err.Error())
			}
		}
		assert.Equal(t, []string{"no right", "no answer", "no right"}, logged)
	})

	t.Run("again after each repair", func(t *testing.T) {
		t.Parallel()

		logger, hook := logrustest.NewNullLogger()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		recheck, called := make(chan struct{}), make(chan struct{})
		results := []error{nil, nil, errors.New("no answer"), nil, nil}
		calls := 0
		done := make(chan struct{})
		go func() {
			defer close(done)
			runOtelSetupLoop(ctx, logrus.NewEntry(logger), time.Millisecond, recheck, func(context.Context) error {
				calls++
				called <- struct{}{}
				return results[calls-1]
			})
		}()

		<-called
		recheck <- struct{}{}
		<-called
		recheck <- struct{}{}
		<-called // fails, and is retried without a repair
		<-called
		recheck <- struct{}{}
		<-called
		cancel()
		<-done

		entries := hook.AllEntries()
		messages := make([]string, 0, len(entries))
		for _, e := range entries {
			messages = append(messages, e.Message)
		}
		const ready = "The otel database is ready."
		assert.Equal(t, []string{ready, "Failed to set up the otel database, so no logs can be stored; QAN is not affected.", ready}, messages)
	})

	t.Run("until shutdown", func(t *testing.T) {
		t.Parallel()

		logger, _ := logrustest.NewNullLogger()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			runOtelSetupLoop(ctx, logrus.NewEntry(logger), time.Millisecond, nil, func(context.Context) error {
				return errors.New("no right")
			})
		}()
		time.Sleep(10 * time.Millisecond)
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the loop did not stop")
		}
	})
}

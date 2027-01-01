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

// Package oteltest gives contract tests a ClickHouse database with the otel schema and the users of PMM Server.
package oteltest

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2" // register database/sql driver
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/qan-api2/migrations"
)

// password has every character that a YAML file or the collector's variable expansion could change.
const password = `p$a'"#ss${env:HOME}${file:/etc/hostname}` //nolint:gosec

// ContractDB is a migrated otel database of its own, with a writer and a reader as PMM Server has them.
type ContractDB struct {
	Database  string
	AdminDSN  string
	WriterDSN string
	ReaderDSN string

	// Admin is a connection of the user in AdminDSN.
	Admin *sql.DB
}

// NewContractDB creates the database and its users and drops them after the test. It skips the test when
// PMM_OTEL_CONTRACT_CLICKHOUSE is unset: the DSN of a user that may create databases and users.
func NewContractDB(t *testing.T) *ContractDB {
	t.Helper()

	dsn := os.Getenv("PMM_OTEL_CONTRACT_CLICKHOUSE")
	if dsn == "" {
		t.Skip("PMM_OTEL_CONTRACT_CLICKHOUSE is not set")
	}

	id := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	db := &ContractDB{Database: "otel_contract_" + id}
	db.AdminDSN = dsnFor(t, dsn, db.Database, nil)

	admin, err := sql.Open("clickhouse", dsn)
	require.NoError(t, err)
	db.Admin = admin
	writer, reader := "writer_"+id, "reader_"+id
	t.Cleanup(func() {
		for _, q := range []string{
			"DROP DATABASE IF EXISTS " + db.Database + " SYNC",
			"DROP USER IF EXISTS " + writer + ", " + reader,
		} {
			assert.NoError(t, exec(admin, q))
		}
		assert.NoError(t, admin.Close())
	})

	require.NoError(t, exec(admin, "CREATE DATABASE "+db.Database))
	require.NoError(t, migrations.RunOtel(db.AdminDSN, map[string]any{"engine": migrations.GetEngine(false)}, false, ""))

	for user, builtIn := range map[string]string{writer: "otel_writer", reader: "otel_reader"} {
		quoted := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(password)
		require.NoError(t, exec(admin, "CREATE USER "+user+" IDENTIFIED BY '"+quoted+"' SETTINGS PROFILE '"+builtIn+"'"))

		// The built-in users can log in only from the ClickHouse host, so the test users get what those have.
		for _, grant := range grants(t, admin, builtIn) {
			grant = strings.Replace(grant, " ON otel.", " ON "+db.Database+".", 1)
			grant = strings.TrimSuffix(grant, " TO "+builtIn) + " TO " + user
			require.NoError(t, exec(admin, grant))
		}
	}
	db.WriterDSN = dsnFor(t, dsn, db.Database, url.UserPassword(writer, password))
	db.ReaderDSN = dsnFor(t, dsn, db.Database, url.UserPassword(reader, password))
	return db
}

// Exec runs a statement as the admin user.
func (db *ContractDB) Exec(t *testing.T, query string) {
	t.Helper()

	require.NoError(t, exec(db.Admin, query))
}

func exec(db *sql.DB, query string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) //nolint:mnd
	defer cancel()
	_, err := db.ExecContext(ctx, query)
	return err
}

func grants(t *testing.T, db *sql.DB, user string) []string {
	t.Helper()

	rows, err := db.QueryContext(t.Context(), "SHOW GRANTS FOR "+user)
	require.NoError(t, err)
	defer rows.Close() //nolint:errcheck

	var res []string
	for rows.Next() {
		var grant string
		require.NoError(t, rows.Scan(&grant))
		require.Contains(t, grant, " ON otel.")
		res = append(res, grant)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, res)
	return res
}

// dsnFor returns dsn for another database, and another user when it isn't nil.
func dsnFor(t *testing.T, dsn, database string, user *url.Userinfo) string {
	t.Helper()

	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + database
	if user != nil {
		u.User = user
	}
	return u.String()
}

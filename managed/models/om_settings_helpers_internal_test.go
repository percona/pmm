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

package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"
)

// closedSettingsDB returns a database whose every query fails, without touching the test database.
func closedSettingsDB(t *testing.T) *reform.DB {
	t.Helper()
	sqlDB, err := sql.Open("postgres", "host=127.0.0.1")
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	return reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
}

func TestOmSettingsHelpersFailOnDatabaseErrors(t *testing.T) {
	q := closedSettingsDB(t).Querier

	err := deleteSettingSecret(q, ProjectSettingTarget("p1"), "api_token")
	require.EqualError(t, err, "failed to delete setting secret: sql: database is closed")

	_, err = settingSecretID(q, json.RawMessage(`{"secret_id":"0b9e6b52-5d1c-4a7e-9a59-2d4f0d6f7c11"}`))
	require.EqualError(t, err, "failed to read a setting secret: sql: database is closed")
}

func TestApplyOmSettingsChangeFailsReadingTheScope(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	mock.ExpectBegin()
	tx, err := reform.NewDB(sqlDB, postgresql.Dialect, nil).Begin()
	require.NoError(t, err)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT key, value FROM om_settings")).WillReturnError(errors.New("connection reset"))
	reg := NewOmSettingsRegistry()
	require.NoError(t, reg.Register(OmSettingDef{Key: "storage", Scopes: []OmSettingScope{OmSettingGlobal}, ConvergesOntoHosts: true}))

	err = ApplyOmSettingsChange(tx, reg, GlobalSettingTarget(), nil, "admin", map[string]json.RawMessage{"storage": json.RawMessage(`1`)}, nil)
	require.EqualError(t, err, "failed to read settings: connection reset")
	require.NoError(t, mock.ExpectationsWereMet())
}

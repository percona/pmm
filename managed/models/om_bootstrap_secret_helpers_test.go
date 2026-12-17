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

package models_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/testdb"
)

func newTestOmBootstrapSecret(runID string) *models.OmBootstrapSecret {
	return &models.OmBootstrapSecret{
		RunID:           runID,
		MongoDBUsername: "pmm",
		MongoDBPassword: "monitoring-secret",
		KeyFile:         "keyfile-content",
		AdminUsername:   "dba",
		AdminPassword:   "admin-secret",
	}
}

func TestOmBootstrapSecret(t *testing.T) {
	t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, filepath.Join(t.TempDir(), "encryption.key"))

	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	t.Run("stores every credential encrypted and reads it back decrypted", func(t *testing.T) {
		created := newTestOmBootstrapSecret("run-encrypted")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, created))
		assert.Equal(t, "admin-secret", created.AdminPassword.Reveal())

		raw := make([]string, 5)
		row := sqlDB.QueryRowContext(t.Context(),
			`SELECT mongodb_username, mongodb_password, key_file, admin_username, admin_password
			   FROM om_bootstrap_secrets WHERE run_id = $1`, "run-encrypted")
		require.NoError(t, row.Scan(&raw[0], &raw[1], &raw[2], &raw[3], &raw[4]))
		for i, plain := range []string{"pmm", "monitoring-secret", "keyfile-content", "dba", "admin-secret"} {
			assert.NotEqual(t, plain, raw[i], "column %d is stored in plaintext", i)
		}

		found, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-encrypted")
		require.NoError(t, err)
		want := newTestOmBootstrapSecret("run-encrypted")
		want.CreatedAt = found.CreatedAt
		assert.Equal(t, want, found)
	})

	t.Run("clears only the administrator password, and only once", func(t *testing.T) {
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, newTestOmBootstrapSecret("run-clear")))

		require.NoError(t, models.ClearOmBootstrapAdminPassword(db.Querier, "run-clear"))
		require.NoError(t, models.ClearOmBootstrapAdminPassword(db.Querier, "run-clear"))

		found, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-clear")
		require.NoError(t, err)
		want := newTestOmBootstrapSecret("run-clear")
		want.AdminPassword = ""
		want.CreatedAt = found.CreatedAt
		assert.Equal(t, want, found)
	})

	t.Run("deletes one run's secret and lists the runs that still have one", func(t *testing.T) {
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, newTestOmBootstrapSecret("run-delete")))
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, newTestOmBootstrapSecret("run-keep")))

		require.NoError(t, models.DeleteOmBootstrapSecret(db.Querier, "run-delete"))
		require.NoError(t, models.DeleteOmBootstrapSecret(db.Querier, "run-delete"))

		_, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-delete")
		require.ErrorIs(t, err, models.ErrNotFound)
		runIDs, err := models.FindOmBootstrapSecretRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, runIDs, "run-keep")
		assert.NotContains(t, runIDs, "run-delete")
	})

	t.Run("deletes a run's secret only if it was created before the given time", func(t *testing.T) {
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, newTestOmBootstrapSecret("run-old")))
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, newTestOmBootstrapSecret("run-new")))
		_, err := db.Exec("UPDATE om_bootstrap_secrets SET created_at = created_at - INTERVAL '2 hours' WHERE run_id = 'run-old'")
		require.NoError(t, err)
		before := models.Now().Add(-time.Hour)

		deleted, err := models.DeleteOmBootstrapSecretCreatedBefore(db.Querier, "run-new", before)
		require.NoError(t, err)
		assert.False(t, deleted)
		deleted, err = models.DeleteOmBootstrapSecretCreatedBefore(db.Querier, "run-old", before)
		require.NoError(t, err)
		assert.True(t, deleted)

		runIDs, err := models.FindOmBootstrapSecretRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, runIDs, "run-new")
		assert.NotContains(t, runIDs, "run-old")
	})

	t.Run("reports a run with no secret as not found", func(t *testing.T) {
		_, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-missing")
		require.ErrorIs(t, err, models.ErrNotFound)

		_, err = models.FindOmBootstrapSecretByRunID(db.Querier, "")
		require.Error(t, err)
	})
}

func TestOmBootstrapSecretQueryErrors(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	for _, tc := range []struct {
		name   string
		expect func(mock sqlmock.Sqlmock)
		call   func(q *reform.Querier) error
		want   string
	}{
		{
			name: "listing fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT run_id FROM om_bootstrap_secrets").WillReturnError(boom)
			},
			call: func(q *reform.Querier) error {
				_, err := models.FindOmBootstrapSecretRunIDs(q)
				return err
			},
			want: "failed to select OM bootstrap secret run IDs: boom",
		},
		{
			name: "a run ID does not scan",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT run_id FROM om_bootstrap_secrets").
					WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
			},
			call: func(q *reform.Querier) error {
				_, err := models.FindOmBootstrapSecretRunIDs(q)
				return err
			},
			want: `failed to scan OM bootstrap secret run ID: sql: Scan error on column index 0, name "run_id": converting NULL to string is unsupported`,
		},
		{
			name: "reading the rows fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT run_id FROM om_bootstrap_secrets").
					WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow("run-abc").RowError(0, boom))
			},
			call: func(q *reform.Querier) error {
				_, err := models.FindOmBootstrapSecretRunIDs(q)
				return err
			},
			want: "failed to read OM bootstrap secret run IDs: boom",
		},
		{
			name: "deleting fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec("DELETE FROM").WithArgs("run-abc").WillReturnError(boom)
			},
			call: func(q *reform.Querier) error {
				return models.DeleteOmBootstrapSecret(q, "run-abc")
			},
			want: "failed to delete OM bootstrap secret: boom",
		},
		{
			name: "deleting an old secret fails",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectExec("DELETE FROM").WithArgs("run-abc", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).WillReturnError(boom)
			},
			call: func(q *reform.Querier) error {
				_, err := models.DeleteOmBootstrapSecretCreatedBefore(q, "run-abc", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
				return err
			},
			want: "failed to delete OM bootstrap secret: boom",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() {
				_ = mock.ExpectClose()
				assert.NoError(t, sqlDB.Close())
			})
			tc.expect(mock)

			err = tc.call(reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)).Querier)

			require.EqualError(t, err, tc.want)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

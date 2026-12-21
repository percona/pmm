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
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

func TestStartOmBootstrapRunRegistration(t *testing.T) {
	t.Parallel()

	const selectConfig = `FROM "om_bootstrap_run_configs" WHERE "om_bootstrap_run_configs"."run_id" = $1`
	newMock := func(t *testing.T) (*reform.Querier, sqlmock.Sqlmock) {
		t.Helper()
		sqlDB, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = mock.ExpectClose()
			assert.NoError(t, sqlDB.Close())
		})
		return reform.NewDB(sqlDB, postgresql.Dialect, nil).Querier, mock
	}

	t.Run("keeps a started run without writing", func(t *testing.T) {
		t.Parallel()
		q, mock := newMock(t)
		started := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
		mock.ExpectQuery(regexp.QuoteMeta(selectConfig)).
			WithArgs("run-abc").
			WillReturnRows(sqlmock.NewRows(models.OmBootstrapRunConfigTable.Columns()).
				AddRow("run-abc", "", "", started, started, nil, nil, nil))

		config, err := models.StartOmBootstrapRunRegistration(q, "run-abc")
		require.NoError(t, err)
		assert.Equal(t, started, *config.RegistrationStartedAt)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns a failed read without reading again", func(t *testing.T) {
		t.Parallel()
		q, mock := newMock(t)
		mock.ExpectQuery(regexp.QuoteMeta(selectConfig)).
			WithArgs("run-abc").
			WillReturnError(errors.New("connection reset"))

		_, err := models.StartOmBootstrapRunRegistration(q, "run-abc")
		require.EqualError(t, err, "failed to select OM bootstrap run config: connection reset")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

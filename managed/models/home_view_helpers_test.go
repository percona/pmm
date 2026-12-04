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
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"
)

const (
	countPinsSQL = `SELECT COUNT\(\*\) FROM "home_views" WHERE user_id = \$1 AND kind = \$2`
	maxPosSQL    = `SELECT COALESCE\(MAX\(position\), 0\) FROM home_views WHERE user_id = \$1 AND kind = \$2`
	insertSQL    = `INSERT INTO "home_views" \("id", "user_id", "user_login", "kind", "title", "spec", "range_from", "range_to", "position", "created_at", "updated_at"\)`
)

var homeViewColumns = []string{"id", "user_id", "user_login", "kind", "title", "spec", "range_from", "range_to", "position", "created_at", "updated_at"}

func newHomeViewMock(t *testing.T) (*reform.Querier, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	return db.Querier, mock
}

func TestCreateHomeView_PinPosition(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	spec := HomeViewSpec(`{"blocks":[]}`)

	mock.ExpectQuery(countPinsSQL).WithArgs(7, HomeViewPin).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(maxPosSQL).WithArgs(7, HomeViewPin).
		WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(2))
	mock.ExpectQuery(insertSQL).
		WithArgs(sqlmock.AnyArg(), 7, "alice", HomeViewPin, "Slow queries", []byte(spec), nil, nil, 3, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.NewString()))

	view, err := CreateHomeView(q, CreateHomeViewParams{
		UserID: 7, UserLogin: "alice", Kind: HomeViewPin, Title: "Slow queries", Spec: spec,
	})
	require.NoError(t, err)
	_, err = uuid.Parse(view.ID)
	require.NoError(t, err)
	require.NotNil(t, view.Position)
	assert.Equal(t, 3, *view.Position)
}

func TestCreateHomeView_TooManyPins(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)

	mock.ExpectQuery(countPinsSQL).WithArgs(7, HomeViewPin).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(MaxHomePins))

	view, err := CreateHomeView(q, CreateHomeViewParams{
		UserID: 7, UserLogin: "alice", Kind: HomeViewPin, Title: "t", Spec: HomeViewSpec(`{}`),
	})
	require.ErrorIs(t, err, ErrTooManyHomePins)
	assert.Nil(t, view)
}

func TestCreateHomeView_Share(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	spec := HomeViewSpec(`{"blocks":[]}`)
	from := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	to := from.Add(time.Hour)

	mock.ExpectQuery(insertSQL).
		WithArgs(sqlmock.AnyArg(), 7, "alice", HomeViewShare, "t", []byte(spec), from, to, nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.NewString()))

	view, err := CreateHomeView(q, CreateHomeViewParams{
		UserID: 7, UserLogin: "alice", Kind: HomeViewShare, Title: "t", Spec: spec, RangeFrom: &from, RangeTo: &to,
	})
	require.NoError(t, err)
	assert.Nil(t, view.Position)
	assert.Equal(t, &from, view.RangeFrom)
	assert.Equal(t, &to, view.RangeTo)
}

func TestFindHomePins_Order(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()

	mock.ExpectQuery(`FROM "home_views" WHERE user_id = \$1 AND kind = \$2 ORDER BY position, created_at`).
		WithArgs(7, HomeViewPin).
		WillReturnRows(sqlmock.NewRows(homeViewColumns).
			AddRow("a", 7, "alice", "pin", "first", []byte(`{}`), nil, nil, 1, now, now).
			AddRow("b", 7, "alice", "pin", "second", []byte(`{}`), nil, nil, 2, now, now))

	views, err := FindHomePins(q, 7)
	require.NoError(t, err)
	require.Len(t, views, 2)
	assert.Equal(t, "a", views[0].ID)
	assert.Equal(t, HomeViewSpec(`{}`), views[0].Spec)
	assert.Equal(t, "b", views[1].ID)
}

func TestFindHomeView_NotFound(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("x").
		WillReturnRows(sqlmock.NewRows(homeViewColumns))

	_, err := FindHomeView(q, "x")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestUpdateHomePin_NotOwn(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 8, "bob", "pin", "t", []byte(`{}`), nil, nil, 1, now, now))

	_, err := UpdateHomePin(q, "a", 7, "new", HomeViewSpec(`{}`))
	require.ErrorIs(t, err, ErrNotFound)
}

func TestUpdateHomePin_NotPin(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "share", "t", []byte(`{}`), nil, nil, nil, now, now))

	_, err := UpdateHomePin(q, "a", 7, "new", HomeViewSpec(`{}`))
	require.ErrorIs(t, err, ErrNotFound)
}

func TestUpdateHomePin(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "pin", "old", []byte(`{}`), nil, nil, 1, now, now))
	mock.ExpectExec(`UPDATE "home_views" SET`).
		WithArgs(7, "alice", HomeViewPin, "new", []byte(`{"a":1}`), nil, nil, 1, now, sqlmock.AnyArg(), "a").
		WillReturnResult(sqlmock.NewResult(0, 1))

	view, err := UpdateHomePin(q, "a", 7, "new", HomeViewSpec(`{"a":1}`))
	require.NoError(t, err)
	assert.Equal(t, "new", view.Title)
}

func TestDeleteHomeView_NotOwn(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 8, "bob", "share", "t", []byte(`{}`), nil, nil, nil, now, now))

	err := DeleteHomeView(q, "a", 7)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestDeleteHomeView(t *testing.T) {
	t.Parallel()

	q, mock := newHomeViewMock(t)
	now := time.Now().UTC()
	mock.ExpectQuery(`FROM "home_views" WHERE "home_views"."id" = \$1`).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "share", "t", []byte(`{}`), nil, nil, nil, now, now))
	mock.ExpectExec(`DELETE FROM "home_views" WHERE "id" = \$1`).WithArgs("a").
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, DeleteHomeView(q, "a", 7))
}

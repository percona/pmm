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

package home

import (
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/services/mcp"
)

const (
	countPinsSQL = `SELECT COUNT\(\*\) FROM "home_views" WHERE user_id = \$1 AND kind = \$2`
	maxPosSQL    = `SELECT COALESCE\(MAX\(position\), 0\) FROM home_views WHERE user_id = \$1 AND kind = \$2`
	insertSQL    = `INSERT INTO "home_views"`
	findViewSQL  = `FROM "home_views" WHERE "home_views"."id" = \$1`
	listPinsSQL  = `FROM "home_views" WHERE user_id = \$1 AND kind = \$2 ORDER BY position, created_at`

	textSpec = `{"title":"T","blocks":[{"id":"b1","type":"text","text":"hello"}]}`
	statSpec = `{"title":"T","blocks":[{"id":"b1","type":"stat","title":"Up","query":{"expr":"up"}}]}`
)

var homeViewColumns = []string{"id", "user_id", "user_login", "kind", "title", "spec", "range_from", "range_to", "position", "created_at", "updated_at"}

var viewsNow = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// specMatcher matches the spec argument of an insert by a predicate on its JSON.
type specMatcher func(spec []byte) bool

func (m specMatcher) Match(v driver.Value) bool {
	b, ok := v.([]byte)
	return ok && m(b)
}

type viewsFixture struct {
	s       *Service
	grafana *mockGrafanaAPI
	mcp     *mockPmmMCP
	sql     sqlmock.Sqlmock
	h       http.Header
}

func newViewsFixture(t *testing.T) *viewsFixture {
	t.Helper()

	sqlDB, sqlMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = sqlMock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
		assert.NoError(t, sqlMock.ExpectationsWereMet())
	})

	f := &viewsFixture{grafana: newMockGrafanaAPI(t), mcp: newMockPmmMCP(t), sql: sqlMock, h: http.Header{}}
	f.h.Set("Authorization", "Basic abc")
	f.s = New(Params{
		DB:      reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)),
		Grafana: f.grafana,
		MCP:     f.mcp,
		L:       logrus.NewEntry(logrus.New()),
	})
	f.s.now = func() time.Time { return viewsNow }
	return f
}

func (f *viewsFixture) caller(id int, login string) {
	f.grafana.On("CallerUser", mock.Anything, f.h).Return(&grafana.User{ID: id, Login: login}, nil).Once()
}

func (f *viewsFixture) expectPinInsert(spec any) {
	f.sql.ExpectBegin()
	f.sql.ExpectQuery(countPinsSQL).WithArgs(7, models.HomeViewPin).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	f.sql.ExpectQuery(maxPosSQL).WithArgs(7, models.HomeViewPin).WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(0))
	f.sql.ExpectQuery(insertSQL).
		WithArgs(sqlmock.AnyArg(), 7, "alice", models.HomeViewPin, "T", spec, nil, nil, 1, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-id"))
	f.sql.ExpectCommit()
}

func (f *viewsFixture) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header = f.h.Clone()
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestPinView_BadFormat(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":{"title":"","blocks":[]}}`)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.JSONEq(t, `{"error":"title must be 1 to 80 characters of plain text"}`, rec.Body.String())
}

func TestPinView_CheckData(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.mcp.On("PreviewQuery", mock.Anything, f.h, "up", viewsNow).Return(mcp.QueryPreview{}, mcp.ErrNoData).Once()

	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":`+statSpec+`,"check_data":true}`)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.JSONEq(t, `{"error":"block b1: query returned no data: up"}`, rec.Body.String())
}

func TestPinView_CheckDataRange(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	spec := `{"title":"T","range":"6h","blocks":[{"id":"b1","type":"top_queries","title":"Q","service_name":"db0"}]}`
	f.mcp.On("CountTopQueries", mock.Anything, f.h, "db0", viewsNow.Add(-6*time.Hour), viewsNow).Return(0, nil).Once()

	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":`+spec+`,"check_data":true}`)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.JSONEq(t, `{"error":"block b1: QAN has no queries for db0 in this range"}`, rec.Body.String())
}

func TestPinView_NoCheckData(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	stamped := specMatcher(func(spec []byte) bool {
		var v struct {
			WrittenAt time.Time `json:"written_at"`
		}
		return json.Unmarshal(spec, &v) == nil && v.WrittenAt.Equal(viewsNow)
	})
	f.expectPinInsert(stamped)

	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":`+statSpec+`}`)

	assert.Equal(t, http.StatusOK, rec.Code)
	var resp map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.NotEmpty(t, resp["id"])
	assert.Equal(t, "/pmm-ui/home", resp["home_url"])
}

func TestPinView_KeepsWrittenAt(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	kept := specMatcher(func(spec []byte) bool {
		return strings.Contains(string(spec), `"written_at":"2026-01-02T03:04:05Z"`)
	})
	f.expectPinInsert(kept)

	spec := `{"title":"T","written_at":"2026-01-02T03:04:05Z","blocks":[{"id":"b1","type":"text","text":"hello"}]}`
	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":`+spec+`}`)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestPinView_TooMany(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectBegin()
	f.sql.ExpectQuery(countPinsSQL).WithArgs(7, models.HomeViewPin).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(models.MaxHomePins))
	f.sql.ExpectRollback()

	rec := f.do(t, http.MethodPost, "/v1/home/views", `{"spec":`+textSpec+`}`)

	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.JSONEq(t, `{"error":"You have 30 pinned answers; unpin one first."}`, rec.Body.String())
}

func TestListViews_Version(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	older := viewsNow.Add(-time.Hour)
	f.sql.ExpectQuery(listPinsSQL).WithArgs(7, models.HomeViewPin).
		WillReturnRows(sqlmock.NewRows(homeViewColumns).
			AddRow("a", 7, "alice", "pin", "T", []byte(textSpec), nil, nil, 1, older, older).
			AddRow("b", 7, "alice", "pin", "T", []byte(textSpec), nil, nil, 2, older, viewsNow))

	rec := f.do(t, http.MethodGet, "/v1/home/views", "")

	assert.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Views []struct {
			ID        string          `json:"id"`
			Spec      json.RawMessage `json:"spec"`
			UpdatedAt time.Time       `json:"updated_at"`
		} `json:"views"`
		Version string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Views, 2)
	assert.Equal(t, "a", resp.Views[0].ID)
	assert.JSONEq(t, textSpec, string(resp.Views[0].Spec))
	assert.True(t, resp.Views[1].UpdatedAt.Equal(viewsNow))
	assert.Equal(t, "2-1796385600000000000", resp.Version)
}

func TestListViews_Empty(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(listPinsSQL).WithArgs(7, models.HomeViewPin).WillReturnRows(sqlmock.NewRows(homeViewColumns))

	rec := f.do(t, http.MethodGet, "/v1/home/views", "")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"views":[],"version":"0-0"}`, rec.Body.String())
}

func TestUpdatePin_NotOwn(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(findViewSQL).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 8, "bob", "pin", "T", []byte(textSpec), nil, nil, 1, viewsNow, viewsNow))

	rec := f.do(t, http.MethodPut, "/v1/home/views/a", `{"spec":`+textSpec+`}`)

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.JSONEq(t, `{"error":"not found"}`, rec.Body.String())
}

func TestUpdatePin(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(findViewSQL).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "pin", "Old", []byte(`{}`), nil, nil, 1, viewsNow, viewsNow))
	f.sql.ExpectExec(`UPDATE "home_views" SET`).
		WithArgs(7, "alice", models.HomeViewPin, "T", sqlmock.AnyArg(), nil, nil, 1, viewsNow, sqlmock.AnyArg(), "a").
		WillReturnResult(sqlmock.NewResult(0, 1))

	rec := f.do(t, http.MethodPut, "/v1/home/views/a", `{"spec":`+textSpec+`}`)

	assert.Equal(t, http.StatusNoContent, rec.Code)
}

func TestDeleteView(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(findViewSQL).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "pin", "T", []byte(`{}`), nil, nil, 1, viewsNow, viewsNow))
	f.sql.ExpectExec(`DELETE FROM "home_views" WHERE "id" = \$1`).WithArgs("a").WillReturnResult(sqlmock.NewResult(0, 1))

	rec := f.do(t, http.MethodDelete, "/v1/home/views/a", "")

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Body.String())
}

func TestCreateShare(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	from := viewsNow.Add(-2 * time.Hour)
	f.sql.ExpectBegin()
	f.sql.ExpectQuery(insertSQL).
		WithArgs(sqlmock.AnyArg(), 7, "alice", models.HomeViewShare, "T", sqlmock.AnyArg(), from, viewsNow, nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-id"))
	f.sql.ExpectCommit()

	body := `{"spec":` + textSpec + `,"from":"` + from.Format(time.RFC3339) + `","to":"` + viewsNow.Format(time.RFC3339) + `"}`
	rec := f.do(t, http.MethodPost, "/v1/home/shares", body)

	assert.Equal(t, http.StatusOK, rec.Code)
	var resp map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, "/pmm-ui/home/shared/"+resp["id"], resp["url"])
}

func TestCreateShare_StoresUTC(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	from := viewsNow.Add(-2 * time.Hour)
	f.sql.ExpectBegin()
	f.sql.ExpectQuery(insertSQL).
		WithArgs(sqlmock.AnyArg(), 7, "alice", models.HomeViewShare, "T", sqlmock.AnyArg(), from, viewsNow, nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-id"))
	f.sql.ExpectCommit()

	plusTwo := time.FixedZone("UTC+2", 2*60*60)
	body := `{"spec":` + textSpec + `,"from":"` + from.In(plusTwo).Format(time.RFC3339) + `","to":"` + viewsNow.In(plusTwo).Format(time.RFC3339) + `"}`
	rec := f.do(t, http.MethodPost, "/v1/home/shares", body)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestCreateShare_WindowTooLong(t *testing.T) {
	t.Parallel()

	const msg = `{"error":"from and to must be a window of at most 24 hours ending no later than now"}`
	for name, tc := range map[string]struct{ from, to time.Time }{
		"TooLong":     {viewsNow.Add(-25 * time.Hour), viewsNow},
		"Inverted":    {viewsNow.Add(time.Hour), viewsNow},
		"InTheFuture": {viewsNow, viewsNow.Add(time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newViewsFixture(t)
			body := `{"spec":` + textSpec + `,"from":"` + tc.from.Format(time.RFC3339) + `","to":"` + tc.to.Format(time.RFC3339) + `"}`
			rec := f.do(t, http.MethodPost, "/v1/home/shares", body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.JSONEq(t, msg, rec.Body.String())
		})
	}
}

func TestGetShare_IsOwner(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		userID int
		owner  bool
	}{"Owner": {7, true}, "Other": {9, false}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newViewsFixture(t)
			f.caller(tc.userID, "someone")
			from := viewsNow.Add(-time.Hour)
			f.sql.ExpectQuery(findViewSQL).WithArgs("s1").
				WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("s1", 7, "alice", "share", "T", []byte(textSpec), from, viewsNow, nil, viewsNow, viewsNow))

			rec := f.do(t, http.MethodGet, "/v1/home/shares/s1", "")

			assert.Equal(t, http.StatusOK, rec.Code)
			var resp struct {
				Spec      json.RawMessage `json:"spec"`
				From      time.Time       `json:"from"`
				To        time.Time       `json:"to"`
				UserLogin string          `json:"user_login"`
				CreatedAt time.Time       `json:"created_at"`
				IsOwner   bool            `json:"is_owner"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			assert.JSONEq(t, textSpec, string(resp.Spec))
			assert.True(t, resp.From.Equal(from))
			assert.True(t, resp.To.Equal(viewsNow))
			assert.Equal(t, "alice", resp.UserLogin)
			assert.True(t, resp.CreatedAt.Equal(viewsNow))
			assert.Equal(t, tc.owner, resp.IsOwner)
		})
	}
}

func TestGetShare_Missing(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(findViewSQL).WithArgs("x").WillReturnRows(sqlmock.NewRows(homeViewColumns))

	rec := f.do(t, http.MethodGet, "/v1/home/shares/x", "")

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.JSONEq(t, `{"error":"not found"}`, rec.Body.String())
}

func TestGetShare_NotAShare(t *testing.T) {
	t.Parallel()

	f := newViewsFixture(t)
	f.caller(7, "alice")
	f.sql.ExpectQuery(findViewSQL).WithArgs("a").
		WillReturnRows(sqlmock.NewRows(homeViewColumns).AddRow("a", 7, "alice", "pin", "T", []byte(textSpec), nil, nil, 1, viewsNow, viewsNow))

	rec := f.do(t, http.MethodGet, "/v1/home/shares/a", "")

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

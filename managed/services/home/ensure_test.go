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
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/grafana"
)

func panelTypes(model map[string]any) []string {
	panels, _ := model["panels"].([]any)
	types := make([]string, 0, len(panels))
	for _, p := range panels {
		m, _ := p.(map[string]any)
		typ, _ := m["type"].(string)
		types = append(types, typ)
	}
	return types
}

func newTestService(t *testing.T) (*Service, *mockGrafanaAPI, http.Header) {
	t.Helper()

	api := newMockGrafanaAPI(t)
	s := New(Params{Grafana: api, L: logrus.NewEntry(logrus.New())})
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	return s, api, h
}

func postEnsure(t *testing.T, s *Service, h http.Header) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/home/ensure", nil)
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestEnsureCreatesHome(t *testing.T) {
	t.Parallel()

	s, api, h := newTestService(t)
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 7, Login: "dba"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, "pmm-personal-homes", "Personal homes").Return(nil).Once()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(nil, nil).Once()
	api.On("CallerSaveDashboard", mock.Anything, h, mock.MatchedBy(func(d *grafana.Dashboard) bool {
		return d.Model["uid"] == "pmm-home-u7" &&
			d.Model["title"] == "Home: dba" &&
			d.FolderUID == FolderUID &&
			assert.ObjectsAreEqual([]string{"pmm-problems-panel", "pmm-assistant-panel", "row"}, panelTypes(d.Model))
	}), false).Return(nil).Once()
	api.On("CallerSetHomeDashboard", mock.Anything, h, "pmm-home-u7").Return(nil).Once()

	rec := postEnsure(t, s, h)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"uid":"pmm-home-u7","url":"/graph/d/pmm-home-u7"}`, rec.Body.String())
}

func TestEnsureKeepsExistingHome(t *testing.T) {
	t.Parallel()

	s, api, h := newTestService(t)
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 7, Login: "dba"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, "pmm-personal-homes", "Personal homes").Return(nil).Once()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(&grafana.Dashboard{
		Model: map[string]any{"uid": "pmm-home-u7"},
	}, nil).Once()
	api.On("CallerSetHomeDashboard", mock.Anything, h, "pmm-home-u7").Return(nil).Once()

	rec := postEnsure(t, s, h)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"uid":"pmm-home-u7","url":"/graph/d/pmm-home-u7"}`, rec.Body.String())
}

func TestEnsureTitleHasLogin(t *testing.T) {
	t.Parallel()

	s, api, h := newTestService(t)
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 9, Login: "ana"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, "pmm-personal-homes", "Personal homes").Return(nil).Once()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u9").Return(nil, nil).Once()
	var saved *grafana.Dashboard
	api.On("CallerSaveDashboard", mock.Anything, h, mock.Anything, false).Run(func(args mock.Arguments) {
		saved, _ = args.Get(2).(*grafana.Dashboard)
	}).Return(nil).Once()
	api.On("CallerSetHomeDashboard", mock.Anything, h, "pmm-home-u9").Return(nil).Once()

	rec := postEnsure(t, s, h)

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, saved)
	assert.Equal(t, "Home: ana", saved.Model["title"])
	assert.Equal(t, "pmm-home-u9", saved.Model["uid"])
}

// grafanaError is the error the real Grafana client returns when Grafana answers status with body.
func grafanaError(t *testing.T, h http.Header, status int, body string) error {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	err := grafana.NewClient(srv.Listener.Addr().String()).CallerEnsureFolder(t.Context(), h, FolderUID, FolderTitle)
	require.Error(t, err)
	require.Equal(t, status, grafana.ErrorStatus(err))
	return err
}

func TestEnsureForbidden(t *testing.T) {
	t.Parallel()

	s, api, h := newTestService(t)
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 7, Login: "dba"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, "pmm-personal-homes", "Personal homes").
		Return(grafanaError(t, h, http.StatusForbidden, `{"message":"Access denied"}`)).Once()

	rec := postEnsure(t, s, h)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.JSONEq(t, `{"error":"Access denied"}`, rec.Body.String())
}

func TestEnsureGrafanaServerError(t *testing.T) {
	t.Parallel()

	s, api, h := newTestService(t)
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 7, Login: "dba"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, "pmm-personal-homes", "Personal homes").
		Return(grafanaError(t, h, http.StatusInternalServerError, `{"message":"database is locked"}`)).Once()

	rec := postEnsure(t, s, h)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "database is locked")
	assert.NotContains(t, rec.Body.String(), "/api/folders")
}

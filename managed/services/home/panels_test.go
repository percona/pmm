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
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/services/mcp"
)

func validPanel() PanelDef {
	return PanelDef{Title: "Scrape duration", Type: "timeseries", Queries: []PanelQuery{{Expr: "scrape_duration_seconds"}}}
}

func TestPanelDefValidate(t *testing.T) {
	t.Parallel()

	tooManyQueries := make([]PanelQuery, 5)
	for i := range tooManyQueries {
		tooManyQueries[i] = PanelQuery{Expr: "up"}
	}

	tests := []struct {
		name   string
		edit   func(d *PanelDef)
		errMsg string
	}{
		{"valid", func(*PanelDef) {}, ""},
		{"unit s", func(d *PanelDef) { d.Unit = "s" }, ""},
		{"empty title", func(d *PanelDef) { d.Title = "" }, "title"},
		{"long title", func(d *PanelDef) { d.Title = strings.Repeat("é", 81) }, "title"},
		{"html title", func(d *PanelDef) { d.Title = "<b>x</b>" }, "title"},
		{"control title", func(d *PanelDef) { d.Title = "a\nb" }, "title"},
		{"bad type", func(d *PanelDef) { d.Type = "piechart" }, "type"},
		{"no queries", func(d *PanelDef) { d.Queries = nil }, "queries"},
		{"five queries", func(d *PanelDef) { d.Queries = tooManyQueries }, "queries"},
		{"empty expr", func(d *PanelDef) { d.Queries = []PanelQuery{{Expr: " "}} }, "expr"},
		{"long expr", func(d *PanelDef) { d.Queries = []PanelQuery{{Expr: strings.Repeat("a", 2001)}} }, "expr"},
		{"long legend", func(d *PanelDef) { d.Queries[0].Legend = strings.Repeat("a", 81) }, "legend"},
		{"html legend", func(d *PanelDef) { d.Queries[0].Legend = "<i>" }, "legend"},
		{"long description", func(d *PanelDef) { d.Description = strings.Repeat("a", 201) }, "description"},
		{"html unit", func(d *PanelDef) { d.Unit = "<x>" }, "unit"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			d := validPanel()
			d.Queries = append([]PanelQuery(nil), d.Queries...)
			tc.edit(&d)
			err := d.validate()
			if tc.errMsg == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.errMsg)
		})
	}
}

func TestPanelPosition(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ n, x, y int }{{0, 0, 20}, {1, 12, 20}, {2, 0, 28}} {
		x, y := panelPosition(tc.n, 19)
		assert.Equal(t, tc.x, x, "n=%d", tc.n)
		assert.Equal(t, tc.y, y, "n=%d", tc.n)
	}
}

func TestBuildPanel(t *testing.T) {
	t.Parallel()

	d := validPanel()
	d.Unit = "s"
	d.Description = "How long scrapes take"
	d.Queries = []PanelQuery{{Expr: "a", Legend: "A"}, {Expr: "b"}}
	p := buildPanel(d, 4, 1, 19, "vm1", "prompt")

	assert.Equal(t, 4, p["id"])
	assert.Equal(t, "timeseries", p["type"])
	assert.Equal(t, "Created from a prompt\n\nHow long scrapes take", p["description"])
	assert.Equal(t, map[string]any{"x": 12, "y": 20, "w": 12, "h": 8}, p["gridPos"])
	assert.Equal(t, map[string]any{"defaults": map[string]any{"unit": "s"}}, p["fieldConfig"])
	assert.Equal(t, []any{
		map[string]any{"refId": "A", "expr": "a", "legendFormat": "A", "datasource": map[string]any{"type": "prometheus", "uid": "vm1"}},
		map[string]any{"refId": "B", "expr": "b", "legendFormat": "", "datasource": map[string]any{"type": "prometheus", "uid": "vm1"}},
	}, p["targets"])

	assert.Equal(t, "Created via MCP", buildPanel(validPanel(), 4, 0, 19, "vm1", "mcp")["description"])
}

func baseDashboard() *grafana.Dashboard {
	return &grafana.Dashboard{
		Model: map[string]any{
			"uid":     "pmm-home-u7",
			"version": float64(4),
			"panels": []any{
				map[string]any{"id": float64(1), "type": "pmm-problems-panel", "gridPos": map[string]any{"x": float64(0), "y": float64(0), "w": float64(24), "h": float64(10)}},
				map[string]any{"id": float64(2), "type": "pmm-assistant-panel", "gridPos": map[string]any{"x": float64(0), "y": float64(10), "w": float64(24), "h": float64(9)}},
				map[string]any{"id": float64(3), "type": "row", "title": "My panels", "gridPos": map[string]any{"x": float64(0), "y": float64(19), "w": float64(24), "h": float64(1)}},
			},
		},
		FolderUID: FolderUID,
		Version:   4,
	}
}

func expectEnsure(api *mockGrafanaAPI, h http.Header, d *grafana.Dashboard) {
	api.On("CallerUser", mock.Anything, h).Return(&grafana.User{ID: 7, Login: "dba"}, nil).Once()
	api.On("CallerEnsureFolder", mock.Anything, h, FolderUID, FolderTitle).Return(nil).Once()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(d, nil).Once()
	api.On("CallerSetHomeDashboard", mock.Anything, h, "pmm-home-u7").Return(nil).Once()
}

func newPanelsService(t *testing.T) (*Service, *mockGrafanaAPI, *mockPmmMCP, http.Header) {
	t.Helper()

	api := newMockGrafanaAPI(t)
	m := newMockPmmMCP(t)
	s := New(Params{Grafana: api, MCP: m, L: logrus.NewEntry(logrus.New())})
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	return s, api, m, h
}

func postPanel(t *testing.T, s *Service, h http.Header, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/home/panels", strings.NewReader(body))
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

const panelBody = `{"panel":{"title":"Scrape duration","type":"timeseries","queries":[{"expr":"scrape_duration_seconds"}]}}`

func TestCreatePanelSaves(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 2}, nil).Once()
	api.On("CallerSaveDashboard", mock.Anything, h, mock.MatchedBy(func(d *grafana.Dashboard) bool {
		panels, _ := d.Model["panels"].([]any)
		if len(panels) != 4 || d.Model["version"] != float64(4) {
			return false
		}
		p, _ := panels[3].(map[string]any)
		targets, _ := p["targets"].([]any)
		if len(targets) != 1 {
			return false
		}
		target, _ := targets[0].(map[string]any)
		ds, _ := target["datasource"].(map[string]any)
		desc, _ := p["description"].(string)
		return p["id"] == 4 &&
			assert.ObjectsAreEqual(map[string]any{"x": 0, "y": 20, "w": 12, "h": 8}, p["gridPos"]) &&
			ds["uid"] == "vm1" &&
			strings.HasPrefix(desc, "Created via MCP")
	}), false).Return(nil).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"panel_id":4,"dashboard_url":"/graph/d/pmm-home-u7","preview":[{"series":2,"sample":null}]}`, rec.Body.String())
}

func TestCreatePanelNoData(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{}, mcp.ErrNoData).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.JSONEq(t, `{"error":"query 1 returned no data: scrape_duration_seconds"}`, rec.Body.String())
}

func TestCreatePanelInvalid(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"bad json":   `{`,
		"bad type":   `{"panel":{"title":"x","type":"piechart","queries":[{"expr":"up"}]}}`,
		"bad origin": `{"panel":{"title":"x","type":"stat","queries":[{"expr":"up"}]},"origin":"other"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _, _, h := newPanelsService(t)
			rec := postPanel(t, s, h, body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, rec.Body.String(), `"error"`)
		})
	}
}

func TestCreatePanelRetriesOnConflict(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 1}, nil).Once()

	other := baseDashboard()
	other.Model["version"] = float64(5)
	other.Model["panels"] = append(other.Model["panels"].([]any), map[string]any{
		"id": float64(4), "type": "stat", "gridPos": map[string]any{"x": float64(0), "y": float64(20), "w": float64(12), "h": float64(8)},
	})
	api.On("CallerSaveDashboard", mock.Anything, h, mock.Anything, false).Return(grafana.ErrDashboardChanged).Once()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(other, nil).Once()
	api.On("CallerSaveDashboard", mock.Anything, h, mock.MatchedBy(func(d *grafana.Dashboard) bool {
		panels, _ := d.Model["panels"].([]any)
		if len(panels) != 5 || d.Model["version"] != float64(5) {
			return false
		}
		p, _ := panels[4].(map[string]any)
		return p["id"] == 5 && assert.ObjectsAreEqual(map[string]any{"x": 12, "y": 20, "w": 12, "h": 8}, p["gridPos"])
	}), false).Return(nil).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"panel_id":5`)
}

func TestCreatePanelConflictTwice(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 1}, nil).Once()
	api.On("CallerSaveDashboard", mock.Anything, h, mock.Anything, false).Return(grafana.ErrDashboardChanged).Twice()
	api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(baseDashboard(), nil).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.JSONEq(t, `{"error":"the Home changed while saving; try again"}`, rec.Body.String())
}

func TestCreatePanelQueryRejected(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{}, fmt.Errorf("%w: cannot parse query", mcp.ErrBadQuery)).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.JSONEq(t, `{"error":"query 1 failed: query rejected: cannot parse query"}`, rec.Body.String())
}

func TestCreatePanelPreviewFails(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{}, errors.New("boom")).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
}

func TestCreatePanelEnsureFails(t *testing.T) {
	t.Parallel()

	s, api, _, h := newPanelsService(t)
	api.On("CallerUser", mock.Anything, h).Return(nil, errors.New("boom")).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
}

func TestCreatePanelSaveFails(t *testing.T) {
	t.Parallel()

	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, baseDashboard())
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 1}, nil).Once()
	api.On("CallerSaveDashboard", mock.Anything, h, mock.Anything, false).Return(errors.New("boom")).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
}

func TestCreatePanelRetryReadFails(t *testing.T) {
	t.Parallel()

	for name, err := range map[string]error{
		"error":   errors.New("boom"),
		"deleted": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, api, m, h := newPanelsService(t)
			expectEnsure(api, h, baseDashboard())
			m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 1}, nil).Once()
			api.On("CallerSaveDashboard", mock.Anything, h, mock.Anything, false).Return(grafana.ErrDashboardChanged).Once()
			api.On("CallerDashboard", mock.Anything, h, "pmm-home-u7").Return(nil, err).Once()

			rec := postPanel(t, s, h, panelBody)

			assert.Equal(t, http.StatusInternalServerError, rec.Code)
			assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
		})
	}
}

func TestCreatePanelMissingRow(t *testing.T) {
	t.Parallel()

	d := baseDashboard()
	panels, _ := d.Model["panels"].([]any)
	d.Model["panels"] = panels[:2]
	s, api, m, h := newPanelsService(t)
	expectEnsure(api, h, d)
	m.On("PreviewQuery", mock.Anything, h, "scrape_duration_seconds", mock.Anything).Return(mcp.QueryPreview{DatasourceUID: "vm1", Series: 1}, nil).Once()

	rec := postPanel(t, s, h, panelBody)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"The Home request failed."}`, rec.Body.String())
}

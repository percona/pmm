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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/services/mcp"
)

const (
	rowTitle        = "My panels"
	panelWidth      = 12
	panelHeight     = 8
	panelsPerLine   = 2
	maxTitleRunes   = 80
	maxLegendRunes  = 80
	maxDescRunes    = 200
	maxExprRunes    = 2000
	maxPanelQueries = 4

	originPrompt = "prompt"
	originMCP    = "mcp"
)

var (
	validPanelTypes = []string{"timeseries", "stat", "table", "bargauge"}
	unitRE          = regexp.MustCompile(`^[A-Za-z0-9_.:/%-]{0,32}$`)
)

// PanelDef is the definition of a panel that is added to the Home.
type PanelDef struct {
	Title       string       `json:"title"`
	Type        string       `json:"type"`
	Queries     []PanelQuery `json:"queries"`
	Unit        string       `json:"unit,omitempty"`
	Description string       `json:"description,omitempty"`
}

// PanelQuery is one PromQL query of a panel.
type PanelQuery struct {
	Expr   string `json:"expr"`
	Legend string `json:"legend,omitempty"`
}

type createPanelRequest struct {
	Panel  PanelDef `json:"panel"`
	Origin string   `json:"origin"`
}

type createPanelResponse struct {
	PanelID      int                `json:"panel_id"`
	DashboardURL string             `json:"dashboard_url"`
	Preview      []mcp.QueryPreview `json:"preview"`
}

// isPlainText reports whether s has no angle brackets and no control characters.
func isPlainText(s string) bool {
	return !strings.ContainsAny(s, "<>") && !strings.ContainsFunc(s, unicode.IsControl)
}

func (d PanelDef) validate() error {
	n := utf8.RuneCountInString(d.Title)
	if n < 1 || n > maxTitleRunes || !isPlainText(d.Title) {
		return fmt.Errorf("title must be 1 to %d characters of plain text", maxTitleRunes)
	}
	if !slices.Contains(validPanelTypes, d.Type) {
		return fmt.Errorf("type must be one of %s", strings.Join(validPanelTypes, ", "))
	}
	if len(d.Queries) < 1 || len(d.Queries) > maxPanelQueries {
		return fmt.Errorf("queries must have 1 to %d items", maxPanelQueries)
	}
	for i, q := range d.Queries {
		n := utf8.RuneCountInString(q.Expr)
		if strings.TrimSpace(q.Expr) == "" || n > maxExprRunes {
			return fmt.Errorf("query %d: expr must be 1 to %d characters", i+1, maxExprRunes)
		}
		if utf8.RuneCountInString(q.Legend) > maxLegendRunes || !isPlainText(q.Legend) {
			return fmt.Errorf("query %d: legend must be at most %d characters of plain text", i+1, maxLegendRunes)
		}
	}
	if !unitRE.MatchString(d.Unit) {
		return errors.New("unit must be at most 32 characters of letters, digits and _.:/%-")
	}
	if utf8.RuneCountInString(d.Description) > maxDescRunes || !isPlainText(d.Description) {
		return fmt.Errorf("description must be at most %d characters of plain text", maxDescRunes)
	}
	return nil
}

// panelPosition returns where the n-th panel under the row at rowY goes, two panels per line.
func panelPosition(n, rowY int) (int, int) {
	return (n % panelsPerLine) * panelWidth, rowY + 1 + (n/panelsPerLine)*panelHeight
}

func buildPanel(d PanelDef, id, n, rowY int, dsUID, origin string) map[string]any {
	targets := make([]any, 0, len(d.Queries))
	for i, q := range d.Queries {
		targets = append(targets, map[string]any{
			"refId":        string(rune('A' + i)),
			"expr":         q.Expr,
			"legendFormat": q.Legend,
			"datasource":   map[string]any{"type": "prometheus", "uid": dsUID},
		})
	}

	description := "Created via MCP"
	if origin == originPrompt {
		description = "Created from a prompt"
	}
	if d.Description != "" {
		description += "\n\n" + d.Description
	}

	x, y := panelPosition(n, rowY)
	return map[string]any{
		"id":          id,
		"type":        d.Type,
		"title":       d.Title,
		"description": description,
		"gridPos":     map[string]any{"x": x, "y": y, "w": panelWidth, "h": panelHeight},
		"fieldConfig": map[string]any{"defaults": map[string]any{"unit": d.Unit}},
		"targets":     targets,
	}
}

// asInt reads a number of a decoded JSON model.
func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

// layout returns the highest panel id and the y of the My panels row, and how many panels are below it.
func layout(model map[string]any) (int, int, int, error) {
	panels, _ := model["panels"].([]any)
	maxID, rowY, found := 0, 0, false
	for _, p := range panels {
		m, _ := p.(map[string]any)
		maxID = max(maxID, asInt(m["id"]))
		nested, _ := m["panels"].([]any)
		for _, c := range nested {
			cm, _ := c.(map[string]any)
			maxID = max(maxID, asInt(cm["id"]))
		}
		if m["type"] == "row" && m["title"] == rowTitle {
			grid, _ := m["gridPos"].(map[string]any)
			rowY, found = asInt(grid["y"]), true
		}
	}
	if !found {
		return 0, 0, 0, fmt.Errorf("the Home has no '%s' row", rowTitle)
	}

	below := 0
	for _, p := range panels {
		m, _ := p.(map[string]any)
		grid, _ := m["gridPos"].(map[string]any)
		if asInt(grid["y"]) > rowY {
			below++
		}
	}
	return maxID, rowY, below, nil
}

var errHomeChanged = errors.New("the Home changed while saving; try again")

// appendPanel adds the panel to d and saves it. It returns the id of the panel.
func (s *Service) appendPanel(r *http.Request, d *grafana.Dashboard, def PanelDef, dsUID, origin string) (int, error) {
	maxID, rowY, n, err := layout(d.Model)
	if err != nil {
		return 0, err
	}

	panels, _ := d.Model["panels"].([]any)
	id := maxID + 1
	d.Model["panels"] = append(panels, buildPanel(def, id, n, rowY, dsUID, origin))
	err = s.grafana.CallerSaveDashboard(r.Context(), r.Header, d, false)
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Service) handleCreatePanel(w http.ResponseWriter, r *http.Request) {
	var req createPanelRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body: " + err.Error()})
		return
	}
	if req.Origin == "" {
		req.Origin = originMCP
	}
	if req.Origin != originPrompt && req.Origin != originMCP {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "origin must be prompt or mcp"})
		return
	}
	err = req.Panel.validate()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	d, err := s.ensure(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	previews := make([]mcp.QueryPreview, 0, len(req.Panel.Queries))
	for i, q := range req.Panel.Queries {
		p, err := s.mcp.PreviewQuery(r.Context(), r.Header, q.Expr)
		switch {
		case errors.Is(err, mcp.ErrNoData):
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": fmt.Sprintf("query %d returned no data: %s", i+1, q.Expr)})
			return
		case errors.Is(err, mcp.ErrBadQuery):
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": fmt.Sprintf("query %d failed: %s", i+1, err)})
			return
		case err != nil:
			s.writeError(w, r, err)
			return
		}
		previews = append(previews, p)
	}
	dsUID := previews[0].DatasourceUID

	id, err := s.appendPanel(r, d, req.Panel, dsUID, req.Origin)
	if errors.Is(err, grafana.ErrDashboardChanged) {
		uid, _ := d.Model["uid"].(string)
		d, err = s.grafana.CallerDashboard(r.Context(), r.Header, uid)
		if err != nil {
			s.writeError(w, r, fmt.Errorf("get the home dashboard: %w", err))
			return
		}
		if d == nil {
			s.writeError(w, r, errors.New("the Home was deleted while saving"))
			return
		}
		id, err = s.appendPanel(r, d, req.Panel, dsUID, req.Origin)
		if errors.Is(err, grafana.ErrDashboardChanged) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": errHomeChanged.Error()})
			return
		}
	}
	if err != nil {
		s.writeError(w, r, fmt.Errorf("save the home dashboard: %w", err))
		return
	}

	uid, _ := d.Model["uid"].(string)
	writeJSON(w, http.StatusOK, createPanelResponse{PanelID: id, DashboardURL: "/graph/d/" + uid, Preview: previews})
}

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

package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HomeAssistantHeader marks a request made on behalf of the Home assistant, whose panels have the origin "prompt".
const HomeAssistantHeader = "X-PMM-Home-Assistant"

const (
	originPrompt = "prompt"
	originMCP    = "mcp"
)

// homePanelRequest is the body of POST /v1/home/panels.
type homePanelRequest struct {
	Panel  createPanelInput `json:"panel"`
	Origin string           `json:"origin"`
}

type createPanelInput struct {
	Title       string            `json:"title" jsonschema:"Plain text, 1-80 characters"`
	Type        string            `json:"type" jsonschema:"One of timeseries, stat, table, bargauge"`
	Queries     []panelQueryInput `json:"queries" jsonschema:"1 to 4 MetricsQL queries"`
	Unit        string            `json:"unit,omitempty" jsonschema:"Grafana unit id, for example s, percent, short, bytes"`
	Description string            `json:"description,omitempty" jsonschema:"Plain text, up to 200 characters"`
}

type panelQueryInput struct {
	Expr   string `json:"expr" jsonschema:"MetricsQL expression"`
	Legend string `json:"legend,omitempty" jsonschema:"Legend of the series, may use {{label}} templates"`
}

// homePanelResult is the result of pmm_create_panel and of POST /v1/home/panels.
type homePanelResult struct {
	PanelID      int            `json:"panel_id" jsonschema:"Id of the new panel on the caller's Home."`
	DashboardURL string         `json:"dashboard_url" jsonschema:"Relative link to the caller's Home."`
	Preview      []QueryPreview `json:"preview" jsonschema:"What each query returns now, in the order of the queries."`
}

func (r homePanelResult) render() string {
	lines := make([]string, 0, 1+len(r.Preview))
	lines = append(lines, fmt.Sprintf("Added panel %d to your Home. %s", r.PanelID, link("Open the Home", r.DashboardURL)))
	for i, p := range r.Preview {
		lines = append(lines, fmt.Sprintf("- query %d returns %d series now", i+1, p.Series))
	}
	return strings.Join(lines, "\n")
}

// panelOrigin is "prompt" for a request the Home assistant made, else "mcp".
func panelOrigin(h http.Header) string {
	if h.Get(HomeAssistantHeader) == "1" { //nolint:canonicalheader // the name is the one the assistant sends
		return originPrompt
	}
	return originMCP
}

func (s *Service) registerHomeTool(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_create_panel",
		Title: "Add a panel to my PMM Home",
		Description: "Add one panel to the caller's personal PMM Home. " +
			"A panel has a title (plain text, up to 80 characters), a type (timeseries, stat, table or bargauge), " +
			"1 to 4 MetricsQL queries (each with an optional legend), and optionally a Grafana unit and a description. " +
			"Check metric names with pmm_list_metrics or pmm_catalog before writing MetricsQL; panels use metrics only. " +
			"To compare with the past, add a second query with offset 1h. " +
			"A query that returns no data is an error: fix the query and try again. " +
			"The result has the panel id, the link to the Home and what each query returns now.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Add a panel to my PMM Home",
			ReadOnlyHint:    false,
			DestructiveHint: new(false),
			IdempotentHint:  false,
			OpenWorldHint:   new(false),
		},
	}, s.createPanel)
}

func (s *Service) createPanel(ctx context.Context, req *mcp.CallToolRequest, in createPanelInput) (homePanelResult, error) {
	auth := callerAuthFromHeader(req.Extra.Header)
	release, err := s.startMetricCall(auth)
	if err != nil {
		return homePanelResult{}, err
	}
	defer release()

	res, err := s.api.CreateHomePanel(ctx, auth, homePanelRequest{Panel: in, Origin: panelOrigin(req.Extra.Header)})
	if err != nil {
		se, ok := errors.AsType[*statusError](err)
		if ok && (se.status == http.StatusBadRequest || se.status == http.StatusUnprocessableEntity) {
			return homePanelResult{}, newToolError(codeInvalidInput, "%s", se.message)
		}
		return homePanelResult{}, err
	}
	if res.Preview == nil {
		res.Preview = []QueryPreview{}
	}
	for i := range res.Preview {
		if res.Preview[i].Sample == nil {
			res.Preview[i].Sample = []SeriesPreview{}
		}
		for j := range res.Preview[i].Sample {
			if res.Preview[i].Sample[j].Labels == nil {
				res.Preview[i].Sample[j].Labels = map[string]string{}
			}
		}
	}
	return *res, nil
}

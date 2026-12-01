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
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const homePanelsPath = "/v1/home/panels"

// panelArgs is a valid pmm_create_panel call.
func panelArgs() map[string]any {
	return map[string]any{
		"title":   "Up services",
		"type":    "stat",
		"queries": []map[string]any{{"expr": "sum(up)", "legend": "up"}},
		"unit":    "short",
	}
}

func TestCreatePanelTool(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, map[string]fixture{"POST " + homePanelsPath: {file: "home_panel_created.json"}})
	res, text, isError := callAs[homePanelResult](t, newTestService(t, fake), "pmm_create_panel", panelArgs())
	require.False(t, isError, text)

	assert.Equal(t, 4, res.PanelID)
	assert.Equal(t, "/graph/d/pmm-home-u7", res.DashboardURL)
	require.Len(t, res.Preview, 1)
	assert.Equal(t, 2, res.Preview[0].Series)
	require.Len(t, res.Preview[0].Sample, 2)
	assert.Equal(t, "db0", res.Preview[0].Sample[0].Labels["service_name"])
	assert.Contains(t, text, "/graph/d/pmm-home-u7")

	reqs := fake.requestsTo(homePanelsPath)
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].method)
	assert.Equal(t, testToken, reqs[0].header.Get("Authorization"))
	assert.JSONEq(t, `{
		"panel": {"title": "Up services", "type": "stat", "queries": [{"expr": "sum(up)", "legend": "up"}], "unit": "short"},
		"origin": "mcp"
	}`, string(reqs[0].body))
}

func TestCreatePanelToolFromTheAssistant(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, map[string]fixture{"POST " + homePanelsPath: {file: "home_panel_created.json"}})
	session := connectWithHeaders(t, newTestService(t, fake), http.Header{
		"Authorization": {testToken},
		http.CanonicalHeaderKey(HomeAssistantHeader): {"1"},
	})
	text, isError := callText(t, session, "pmm_create_panel", panelArgs())
	require.False(t, isError, text)

	reqs := fake.requestsTo(homePanelsPath)
	require.Len(t, reqs, 1)
	assert.Equal(t, "prompt", unmarshalBody[homePanelRequest](t, reqs[0]).Origin)
}

func TestCreatePanelToolNoData(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, map[string]fixture{"POST " + homePanelsPath: {file: "home_panel_no_data.json", status: http.StatusUnprocessableEntity}})
	text, isError := callText(t, connect(t, newTestService(t, fake)), "pmm_create_panel", panelArgs())

	require.True(t, isError, text)
	assertToolError(t, text, codeInvalidInput, `query 1 returned no data: up{x="y"}`)
}

func TestCreatePanelToolConflict(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, map[string]fixture{"POST " + homePanelsPath: {body: []byte(`{"error":"the Home changed, try again"}`), status: http.StatusConflict}})
	text, isError := callText(t, connect(t, newTestService(t, fake)), "pmm_create_panel", panelArgs())

	require.True(t, isError, text)
	assertToolError(t, text, codePMMUnavailable, "PMM returned 409 on POST /v1/home/panels: the Home changed, try again")
}

func TestPanelOrigin(t *testing.T) {
	t.Parallel()

	h := http.Header{}
	assert.Equal(t, "mcp", panelOrigin(h))
	h.Set("X-Pmm-Home-Assistant", "0")
	assert.Equal(t, "mcp", panelOrigin(h))
	h.Set("X-Pmm-Home-Assistant", "1")
	assert.Equal(t, "prompt", panelOrigin(h))
}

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

package aiagents

import (
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/percona/pmm/managed/models"
)

// appDBServer is the name of PMM's database tools server on the customer's gateway.
const appDBServer = "app_db"

// MCPToolInfo describes one of PMM's database tools for the UI.
type MCPToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Access is read, write, or approval for a tool whose every change waits for a person.
	Access string `json:"access"`
}

var mcpToolInfo = []MCPToolInfo{
	{"top_queries", "Lists the top queries of the agent's database by total time, from Query Analytics.", "read"},
	{"explain", "Explains a single SELECT and suggests an index.", "read"},
	{"create_index", "Asks for an index; a person approves it before PMM creates it.", "approval"},
	{"run_sql", "Runs SQL on the agent's database as its own role; destructive statements, large changes and writes " +
		"to tables in the approval policy wait for a person.", "write"},
}

func (s *Service) mcpTools(w http.ResponseWriter, _ *http.Request, _ []string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"servers":         []map[string]any{{"name": appDBServer, "provider": "pmm", "tools": mcpToolInfo}},
		"gateway_servers": nonNilStrings(s.gw.KnownMCPServers()),
	})
}

// applyMCPGrants sets which of PMM's database tools an agent may call, and optionally its grants on the gateway's other
// MCP servers (an empty list removes one). PMM's tools need both the permission and the gateway grant on app_db.
func applyMCPGrants(a *models.AIAgent, tools []string, others map[string][]string) (models.AIAgentInfo, []string) {
	info := a.Info
	grants := map[string][]string{}
	maps.Copy(grants, info.MCPGrants)
	for server, t := range others {
		if server == appDBServer {
			continue
		}
		if len(t) == 0 {
			delete(grants, server)
		} else {
			grants[server] = slices.Sorted(slices.Values(t))
		}
	}
	perms := []string{}
	for _, t := range MCPTools {
		if slices.Contains(tools, t) {
			perms = append(perms, t)
		}
	}
	dep := "mcp:" + appDBServer
	info.Depends = slices.DeleteFunc(slices.Clone(info.Depends), func(d string) bool { return d == dep })
	if len(perms) == 0 {
		delete(grants, appDBServer)
	} else {
		grants[appDBServer] = perms
		info.Depends = append(info.Depends, dep)
	}
	info.MCPGrants = grants
	if len(grants) == 0 {
		info.MCPGrants = nil
	}
	return info, perms
}

func invalidTools(tools []string) []string {
	var bad []string
	for _, t := range tools {
		if !slices.Contains(MCPTools, t) {
			bad = append(bad, t)
		}
	}
	return bad
}

// setMCPGrants is PUT agents/{name}/mcp-grants {tools: [...], grants: {server: [...]}}.
func (s *Service) setMCPGrants(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	var body struct {
		Tools  *[]string           `json:"tools"`
		Grants map[string][]string `json:"grants"`
	}
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	tools := a.Permissions
	if body.Tools != nil {
		tools = *body.Tools
	}
	if bad := invalidTools(tools); len(bad) > 0 {
		writeError(w, http.StatusBadRequest, "unknown tools: "+strings.Join(bad, ", ")+"; GET mcp-tools lists them")
		return
	}
	info, perms := applyMCPGrants(a, tools, body.Grants)
	err = models.UpdateAIAgent(s.db.Querier, a.Name, models.UpdateAIAgentParams{Permissions: perms, Info: &info})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a, err = models.FindAIAgent(s.db.Querier, a.Name)
	if err != nil || a == nil {
		writeError(w, http.StatusInternalServerError, "agent vanished while its grants changed")
		return
	}
	gw := "n/a: no gateway key yet"
	if a.LLMKey != "" {
		gw = s.gwResult(s.gw.SyncPolicy(r.Context(), a), "sync_policy")
	}
	var missing []string
	if known := s.gw.KnownMCPServers(); known != nil {
		for server := range a.Info.MCPGrants {
			if !slices.Contains(known, server) {
				missing = append(missing, server)
			}
		}
		sort.Strings(missing)
	}
	res := map[string]any{
		"agent": a.Name, "permissions": nonNilStrings(a.Permissions), "mcp_grants": a.Info.MCPGrants,
		"gateway": gw, "missing_servers": nonNilStrings(missing),
	}
	s.audit(s.actor(r), a.Name, "mcp.grants", "", "ok", res) //nolint:contextcheck
	writeJSON(w, http.StatusOK, res)
}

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
	"context"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	claimsSetting   = "claims"
	auditScanMax    = 20000
	kindGoverned    = "governed"
	kindObserved    = "observed"
	statusActive    = "active"
	statusBlocked   = "blocked"
	statusIdle      = "idle"
	maxActingForLen = 200
	maxClaimField   = 200
	maxDescription  = 300
)

// pmmDatabaseMCPServers are the MCP servers whose tools reach databases through PMM.
var pmmDatabaseMCPServers = []string{"app_db", "pmm"}

// Claim is what an admin says about an agent: who owns it and what it is for.
type Claim struct {
	Owner       string `json:"owner"`
	Team        string `json:"team"`
	Description string `json:"description"`
	ClaimedBy   string `json:"claimed_by"`
	ClaimedAt   string `json:"claimed_at"`
}

func (s *Service) claims() map[string]Claim {
	c := map[string]Claim{}
	_, err := models.GetAIAgentSetting(s.db.Querier, claimsSetting, &c)
	if err != nil {
		s.l.Warnf("Failed to read agent claims: %v.", err)
	}
	return c
}

// Doors says through which of PMM's two control points an agent works.
type Doors struct {
	Gateway  bool `json:"gateway"`
	Database bool `json:"database"`
}

// InventoryAgent is one row of the agent inventory, governed or observed.
type InventoryAgent struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Owner       string `json:"owner"`
	Team        string `json:"team"`
	Description string `json:"description"`
	Framework   string `json:"framework"`
	// Models are the models it used, as the gateway names them when its calls go through the gateway.
	Models []string `json:"models"`
	// AllowedModels are the models PMM's gateway key for it allows; empty for an agent PMM issued no key.
	AllowedModels []string `json:"allowed_models"`
	Tools         []string `json:"tools"`
	MCPServers    []string `json:"mcp_servers"`
	Doors         Doors    `json:"doors"`
	Runs          int64    `json:"runs"`
	Errors        int64    `json:"errors"`
	ErrorRate     float64  `json:"error_rate"`
	CostUSD       float64  `json:"cost_usd"`
	// CostSource is "gateway", "reported" (the agent's own telemetry), "mixed", or "" without cost.
	CostSource      string   `json:"cost_source"`
	CostGatewayUSD  float64  `json:"cost_gateway_usd"`
	CostReportedUSD float64  `json:"cost_reported_usd"`
	BudgetUSD       *float64 `json:"budget_usd"`
	SpendUSD        *float64 `json:"spend_usd"`
	ActingForUsers  []string `json:"acting_for_users"`
	LastSeen        *string  `json:"last_seen"`
	Verified        bool     `json:"verified"`
	// Registered is true for agents in PMM's agent table, whatever doors they use: they can be removed.
	Registered bool `json:"registered"`
}

// inventoryInput is everything the inventory is built from.
type inventoryInput struct {
	governed  []*models.AIAgent
	telemetry map[string]*agentTelemetry
	// observed are agents seen in QAN or other sources without telemetry of their own in the window.
	observed []ObservedAgent
	claims   map[string]Claim
	spends   map[string]*float64
	// dbTools counts each agent's calls of PMM's database tools in the window.
	dbTools    map[string]int
	identities map[string]bool
}

func errorRate(runs, errors int64) float64 {
	if runs == 0 {
		return 0
	}
	return round2(float64(errors) / float64(runs))
}

func nonNilList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func governedRow(a *models.AIAgent, in inventoryInput) InventoryAgent {
	t := in.telemetry[a.Name]
	if t == nil {
		t = &agentTelemetry{Name: a.Name}
	}
	budget := a.MaxBudget
	v := InventoryAgent{
		Name: a.Name, Kind: kindGoverned, Team: a.Info.Team, Description: a.Info.Description,
		Framework: frameworkLabel(a.Name, t.SDKName, t.SDKLanguage, t.Scopes, t.ClaudeCode, a.Info.Harness),
		Models:    nonNilList(t.Models), AllowedModels: nonNilList(AgentModels(a.Info)),
		Tools: addUnique(nonNilList(t.Tools), a.Permissions...), MCPServers: nonNilList(t.MCPServers),
		Doors: Doors{
			Gateway:  t.GatewayCalls > 0 || (in.spends[a.Name] != nil && *in.spends[a.Name] > 0),
			Database: a.Info.DBRole != "" || in.dbTools[a.Name] > 0 || usesPMMDatabaseTools(t),
		},
		BudgetUSD: &budget, SpendUSD: in.spends[a.Name],
		Verified: in.identities[a.Name] || t.GatewayCalls > 0,
	}
	for server := range a.Info.MCPGrants {
		v.MCPServers = addUnique(v.MCPServers, server)
	}
	v.Registered = true
	fill(&v, t, in.claims[a.Name])
	switch {
	case a.Blocked:
		v.Status = statusBlocked
	case t.Runs > 0 || t.GatewayCalls > 0 || in.dbTools[a.Name] > 0:
		v.Status = statusActive
	default:
		v.Status = statusIdle
	}
	// A registered agent that uses neither door is seen, not controlled.
	if !v.Doors.Gateway && !v.Doors.Database {
		v.Kind = kindObserved
	}
	return v
}

func observedRow(name string, in inventoryInput) InventoryAgent {
	t := in.telemetry[name]
	if t == nil {
		t = &agentTelemetry{Name: name}
		for _, o := range in.observed {
			if o.Name == name {
				t.seen(unixTime(o.FirstSeen), unixTime(o.LastSeen))
			}
		}
	}
	v := InventoryAgent{
		Name: name, Kind: kindObserved, Team: t.Team, Status: statusActive,
		Framework: frameworkLabel(name, t.SDKName, t.SDKLanguage, t.Scopes, t.ClaudeCode, ""),
		Models:    nonNilList(t.Models), AllowedModels: []string{}, Tools: nonNilList(t.Tools), MCPServers: nonNilList(t.MCPServers),
		Doors: Doors{Database: in.dbTools[name] > 0 || usesPMMDatabaseTools(t)},
	}
	fill(&v, t, in.claims[name])
	return v
}

// buildInventory joins registered agents with what telemetry shows: a registered agent is governed when it uses at
// least one door; everything else that sends telemetry is observed.
func buildInventory(in inventoryInput) []InventoryAgent {
	out := []InventoryAgent{}
	seen := map[string]bool{}
	for _, a := range in.governed {
		seen[a.Name] = true
		out = append(out, governedRow(a, in))
	}
	names := make([]string, 0, len(in.telemetry)+len(in.observed))
	for name := range in.telemetry {
		names = append(names, name)
	}
	for _, o := range in.observed {
		names = append(names, o.Name)
	}
	sort.Strings(names)
	for _, name := range names {
		if seen[name] || skipAgent(name, "") {
			continue
		}
		seen[name] = true
		out = append(out, observedRow(name, in))
	}
	return out
}

func usesPMMDatabaseTools(t *agentTelemetry) bool {
	for _, s := range t.MCPServers {
		if slices.Contains(pmmDatabaseMCPServers, s) {
			return true
		}
	}
	return false
}

// normalizeTools names each tool once, without the MCP server prefixes gateways and harnesses add
// ("app_db-create_index", "pmm-pmm_create_index", "mcp__pmm__create_index"), and adds those servers to servers.
func normalizeTools(tools, servers []string) ([]string, []string) {
	known := addUnique(slices.Clone(servers), pmmDatabaseMCPServers...)
	out := []string{}
	for _, tool := range tools {
		name := tool
		if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
			if server, t, ok := strings.Cut(rest, "__"); ok {
				servers = addUnique(servers, server)
				known = addUnique(known, server)
				name = t
			}
		}
		for _, server := range known {
			if t, ok := strings.CutPrefix(name, server+"-"); ok && t != "" {
				servers = addUnique(servers, server)
				// PMM's own MCP server names its tools pmm_<tool>, so the gateway shows pmm-pmm_<tool>.
				if u, ok := strings.CutPrefix(t, server+"_"); ok && u != "" {
					t = u
				}
				name = t
				break
			}
		}
		out = addUnique(out, name)
	}
	sort.Strings(out)
	sort.Strings(servers)
	return out, nonNilList(servers)
}

func fill(v *InventoryAgent, t *agentTelemetry, c Claim) {
	v.Tools, v.MCPServers = normalizeTools(v.Tools, v.MCPServers)
	v.Runs, v.Errors, v.ErrorRate = t.Runs, t.Errors, errorRate(t.Runs, t.Errors)
	v.CostUSD = round4(t.cost())
	v.CostGatewayUSD, v.CostReportedUSD, v.CostSource = round4(t.GatewayCostUSD), round4(t.ReportedCostUSD), t.costSource()
	v.ActingForUsers = nonNilList(t.Users)
	if !t.LastSeen.IsZero() {
		ls := rfc3339(t.LastSeen)
		v.LastSeen = &ls
	}
	if c.Owner != "" {
		v.Owner = c.Owner
	}
	if c.Team != "" {
		v.Team = c.Team
	}
	if c.Description != "" {
		v.Description = c.Description
	}
}

func round4(f float64) float64 {
	return float64(int64(f*10000+0.5)) / 10000 //nolint:mnd
}

// skipAgent reports names that are not agents: the stack itself and, in QAN, PMM's own SQL.
func skipAgent(name, source string) bool {
	if name == "" || slices.Contains(notAgents, name) || strings.HasPrefix(name, "llm-gateway") {
		return true
	}
	if source == "qan" {
		for _, p := range pmmComponents {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
	}
	return false
}

// dbToolCalls counts each agent's calls of PMM's database tools in the audit log since from.
func dbToolCalls(rows []*models.AIAgentAudit) map[string]int {
	res := map[string]int{}
	for _, e := range rows {
		if e.Action == "mcp.call" {
			res[e.Agent]++
		}
	}
	return res
}

func (s *Service) auditSince(from time.Time) []*models.AIAgentAudit {
	rows, err := models.ListAIAgentAudit(s.db.Querier, auditScanMax, from, time.Now().Add(time.Minute))
	if err != nil {
		s.l.Warnf("Failed to read the audit log: %v.", err)
	}
	return rows
}

func (s *Service) spends(ctx context.Context, agents []*models.AIAgent) map[string]*float64 {
	res := make(map[string]*float64, len(agents))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, a := range agents {
		wg.Go(func() {
			sp := s.gw.Spend(ctx, a)
			mu.Lock()
			res[a.Name] = sp
			mu.Unlock()
		})
	}
	wg.Wait()
	return res
}

// Inventory returns every agent PMM knows of in the last days: registered ones and those only seen in telemetry.
func (s *Service) Inventory(ctx context.Context, days int) ([]InventoryAgent, error) {
	days = max(1, min(days, maxObservedDays))
	to := time.Now()
	return s.inventoryWindow(ctx, to.Add(-time.Duration(days)*24*time.Hour), to)
}

func (s *Service) inventoryWindow(ctx context.Context, from, to time.Time) ([]InventoryAgent, error) {
	days := max(1, min(int(math.Ceil(to.Sub(from).Hours()/24)), maxObservedDays)) //nolint:mnd
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil, err
	}
	in := inventoryInput{governed: agents, claims: s.claims(), identities: map[string]bool{}}
	var wg sync.WaitGroup
	wg.Go(func() { in.spends = s.spends(ctx, agents) })
	wg.Go(func() {
		t, terr := s.telemetry(ctx, from, to)
		if terr != nil {
			s.l.Warnf("Inventory without telemetry: %v.", terr)
		}
		in.telemetry = t
	})
	wg.Go(func() {
		obs, oerr := s.Observed(ctx, days)
		if oerr == nil {
			in.observed = obs
		}
	})
	in.dbTools = dbToolCalls(s.auditSince(from))
	for _, a := range agents {
		if ref, _ := s.IdentityOf(a.Name); ref != nil {
			in.identities[a.Name] = true
		}
	}
	wg.Wait()
	return buildInventory(in), nil
}

func (s *Service) inventory(w http.ResponseWriter, r *http.Request, _ []string) {
	days := 7
	v, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err == nil {
		days = v
	}
	res, err := s.Inventory(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": res})
}

// claim stores who owns an agent; it works for observed agents too, which PMM has no other record of.
func (s *Service) claim(w http.ResponseWriter, r *http.Request, p []string) {
	name := p[0]
	var body struct {
		Owner       string `json:"owner"`
		Team        string `json:"team"`
		Description string `json:"description"`
	}
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(name) > maxActingForLen {
		writeError(w, http.StatusBadRequest, "agent name too long")
		return
	}
	actor := s.actor(r)
	c := Claim{
		Owner: truncate(strings.TrimSpace(body.Owner), maxClaimField), Team: truncate(strings.TrimSpace(body.Team), maxClaimField),
		Description: truncate(strings.TrimSpace(body.Description), maxDescription), ClaimedBy: actor, ClaimedAt: rfc3339(time.Now()),
	}
	s.changeMu.Lock()
	claims := s.claims()
	claims[name] = c
	err = models.SetAIAgentSetting(s.db.Querier, claimsSetting, claims)
	s.changeMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(actor, name, "agent.claim", "", "ok", c)
	writeJSON(w, http.StatusOK, map[string]any{"agent": name, "claim": c})
}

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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/models"
)

// APIPrefix is where the governance API is served; nginx's auth rules make everything under it admin-only except the
// paths agents call with their own credentials.
const APIPrefix = "/v1/ai-agents"

const (
	defaultBudget = 5.0
	maxBody       = 1 << 20
	// pmmManagedHTTP is pmm-managed's own HTTP API, used to change the Assistant's models as the calling admin.
	pmmManagedHTTP = "http://127.0.0.1:7772"
)

// MCPTools are the governance tools an agent can be permitted.
var MCPTools = []string{"top_queries", "explain", "create_index", "run_sql"}

type route struct {
	method  string
	pattern string
	handler func(w http.ResponseWriter, r *http.Request, p []string)
}

// Handler serves the governance API under APIPrefix.
func (s *Service) Handler() http.Handler {
	routes := []route{
		{http.MethodGet, "agents", s.listAgents},
		{http.MethodPost, "agents", s.addAgent},
		{http.MethodDelete, "agents/*", s.removeAgent},
		{http.MethodGet, "agents/*/config", s.getConfig},
		{http.MethodPost, "agents/*/config", s.setConfig},
		{http.MethodPost, "agents/*/block", s.block},
		{http.MethodPost, "agents/*/unblock", s.unblock},
		{http.MethodPost, "agents/*/budget", s.budget},
		{http.MethodGet, "self", s.self},
		{http.MethodGet, "approvals", s.listApprovals},
		{http.MethodPost, "approvals/*/*", s.decide},
		{http.MethodGet, "audit", s.listAudit},
		{http.MethodGet, "gateway", s.getGateway},
		{http.MethodPut, "gateway", s.setGateway},
		{http.MethodGet, "harnesses", s.harnesses},
		{http.MethodPost, "import", s.importState},
		{http.MethodGet, "db-access", s.getDBAccess},
		{http.MethodPut, "db-access", s.setDBAccess},
	}
	routes = append(routes, s.extraRoutes()...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, APIPrefix), "/")
		parts := strings.Split(path, "/")
		methodAllowed := false
		for _, rt := range routes {
			params, ok := match(rt.pattern, parts)
			if !ok {
				continue
			}
			if rt.method != r.Method {
				methodAllowed = true
				continue
			}
			rt.handler(w, r, params)
			return
		}
		if methodAllowed {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeError(w, http.StatusNotFound, "not found")
	})
}

func match(pattern string, parts []string) ([]string, bool) {
	pp := strings.Split(pattern, "/")
	if len(pp) != len(parts) {
		return nil, false
	}
	var params []string
	for i, p := range pp {
		switch {
		case p == "*" && parts[i] != "":
			params = append(params, parts[i])
		case p != parts[i]:
			return nil, false
		}
	}
	return params, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers like the FastAPI side-car did, so the UI reads the same "detail".
func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func readJSON(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

func authHeaders(r *http.Request) http.Header {
	h := make(http.Header)
	for _, k := range []string{"Authorization", "Cookie"} {
		if v := r.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	return h
}

// actor is who made the request, for the audit log.
func (s *Service) actor(r *http.Request) string {
	if s.grafana != nil {
		if login, err := s.grafana.GetCurrentUserLogin(r.Context(), authHeaders(r)); err == nil && login != "" {
			return login
		}
	}
	return "admin"
}

func epoch(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func epochPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return epoch(*t)
}

func (s *Service) agentOr404(w http.ResponseWriter, name string) *models.AIAgent {
	a, err := models.FindAIAgent(s.db.Querier, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil
	}
	if a == nil {
		writeError(w, http.StatusNotFound, "unknown agent "+name)
		return nil
	}
	return a
}

// gwResult turns a gateway call into the "ok" / "gateway error: ..." strings the UI shows.
func (s *Service) gwResult(err error, what string) string {
	if err == nil {
		return "ok"
	}
	s.l.Warnf("Gateway %s failed: %v.", what, err)
	return "gateway error: " + err.Error()
}

type agentView struct {
	Name             string              `json:"name"`
	Blocked          bool                `json:"blocked"`
	MaxBudget        float64             `json:"max_budget"`
	Spend            *float64            `json:"spend"`
	PromptVersion    string              `json:"prompt_version"`
	Permissions      []string            `json:"permissions"`
	PendingApprovals int                 `json:"pending_approvals"`
	HasLLMKey        bool                `json:"has_llm_key"`
	Description      string              `json:"description"`
	Model            string              `json:"model"`
	DBRole           *string             `json:"db_role"`
	DBLogin          *bool               `json:"db_login"`
	MCPGrants        map[string][]string `json:"mcp_grants"`
	Identity         any                 `json:"identity"`
	BurstUntil       any                 `json:"burst_until"`
	Harness          string              `json:"harness,omitempty"`
	Team             string              `json:"team,omitempty"`
	Repo             string              `json:"repo,omitempty"`
}

func (s *Service) listAgents(w http.ResponseWriter, r *http.Request, _ []string) {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pending, err := models.PendingAIAgentApprovals(s.db.Querier)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	spends := make([]*float64, len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spends[i] = s.gw.Spend(r.Context(), a)
		}()
	}
	var roles []string
	for _, a := range agents {
		if a.Info.DBRole != "" {
			roles = append(roles, a.Info.DBRole)
		}
	}
	logins := map[string]bool{}
	if ex := s.dbExecutor(); ex != nil && len(roles) > 0 {
		if l, err := ex.RoleLogins(r.Context(), roles); err == nil {
			logins = l
		} else {
			s.l.Warnf("Cannot read database roles: %v.", err)
		}
	}
	wg.Wait()
	out := make([]agentView, 0, len(agents))
	now := time.Now()
	for i, a := range agents {
		v := agentView{
			Name: a.Name, Blocked: a.Blocked, MaxBudget: a.MaxBudget, Spend: spends[i], PromptVersion: a.PromptVersion,
			Permissions: nonNilStrings(a.Permissions), PendingApprovals: pending[a.Name], HasLLMKey: a.LLMKey != "",
			Description: a.Info.Description, Model: a.Info.Model, MCPGrants: s.gw.Grants(a.Info),
			Identity: s.identityOf(a.Name), Harness: a.Info.Harness, Team: a.Info.Team, Repo: a.Info.Repo,
		}
		if a.Info.DBRole != "" {
			role := a.Info.DBRole
			v.DBRole = &role
			if l, ok := logins[role]; ok {
				v.DBLogin = &l
			}
		}
		if a.BurstUntil != nil && a.BurstUntil.After(now) {
			v.BurstUntil = epoch(*a.BurstUntil)
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type addAgentRequest struct {
	Name        string   `json:"name"`
	Harness     string   `json:"harness"`
	Description string   `json:"description"`
	Model       string   `json:"model"`
	Team        string   `json:"team"`
	Repo        string   `json:"repo"`
	DBRole      string   `json:"db_role"`
	MaxBudget   *float64 `json:"max_budget"`
	Databases   []string `json:"databases"`
}

func (s *Service) addAgent(w http.ResponseWriter, r *http.Request, _ []string) {
	var req addAgentRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Harness == "" {
		req.Harness = "other"
	}
	if !agentName.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name: 2 to 41 characters, lowercase letters, digits and dashes, starting with a letter")
		return
	}
	if _, ok := Harnesses[req.Harness]; !ok {
		writeError(w, http.StatusBadRequest, "harness must be one of claude-code, openai-sdk, other")
		return
	}
	budget := defaultBudget
	if req.MaxBudget != nil {
		budget = *req.MaxBudget
	}
	if budget < 0 {
		writeError(w, http.StatusBadRequest, "max_budget must be a non-negative number")
		return
	}
	if existing, err := models.FindAIAgent(s.db.Querier, req.Name); err != nil || existing != nil {
		writeError(w, http.StatusConflict, "agent "+req.Name+" already exists")
		return
	}
	model := req.Model
	if model == "" {
		model = s.defaultModel()
	}
	depends := []string{"model:" + model}
	for _, d := range req.Databases {
		if d != "" {
			depends = append(depends, "db:"+d)
		}
	}
	if len(req.Description) > 300 {
		req.Description = req.Description[:300]
	}
	info := models.AIAgentInfo{
		Description: req.Description, Model: model, Harness: req.Harness, DBRole: req.DBRole,
		Team: req.Team, Repo: req.Repo, Depends: depends, Databases: req.Databases,
	}
	if err := models.CreateAIAgent(s.db.Querier, &models.AIAgent{Name: req.Name, Info: info, MaxBudget: budget}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	actor := s.actor(r)
	key, err := s.ensureKey(r.Context(), req.Name)
	var token string
	if err == nil {
		token, err = s.grafana.CreateViewerToken(r.Context(), telemetryAccount(req.Name), authHeaders(r))
	}
	if err != nil {
		s.audit(actor, req.Name, "agent.add", "", "failed", map[string]string{"error": truncate(err.Error(), 300)})
		writeError(w, http.StatusBadGateway, fmt.Sprintf("%s is saved, but its gateway key or PMM token failed: %v", req.Name, err))
		return
	}
	s.audit(actor, req.Name, "agent.add", "", "ok", map[string]string{"harness": req.Harness, "model": model})
	_, public := s.AgentURLs()
	writeJSON(w, http.StatusOK, guide(guideParams{
		agent: req.Name, harness: req.Harness, gatewayKey: key, pmmToken: token, model: model,
		team: req.Team, repo: req.Repo, dbRole: req.DBRole, pmmURL: s.pmmURL(), gatewayURL: public,
	}))
}

// defaultModel is the model most agents use, for a new agent that names none.
func (s *Service) defaultModel() string {
	models := s.agentModels()
	if len(models) > 0 {
		return models[0]
	}
	return "mac-agent"
}

// agentModels lists the models agents use, most used first.
func (s *Service) agentModels() []string {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil
	}
	count := map[string]int{}
	for _, a := range agents {
		if a.Info.Model != "" {
			count[a.Info.Model]++
		}
	}
	res := make([]string, 0, len(count))
	for m := range count {
		res = append(res, m)
	}
	sort.Slice(res, func(i, j int) bool {
		if count[res[i]] != count[res[j]] {
			return count[res[i]] > count[res[j]]
		}
		return res[i] < res[j]
	})
	return res
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Service) removeAgent(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	res := s.gwResult(s.gw.DeleteKey(r.Context(), a.Name), "delete_key")
	if err := models.DeleteAIAgent(s.db.Querier, a.Name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	token := s.deleteTelemetryAccount(r.Context(), a.Name, authHeaders(r))
	s.audit(s.actor(r), a.Name, "agent.remove", "", "ok", map[string]string{"gateway": res, "telemetry_token": token}) //nolint:contextcheck
	writeJSON(w, http.StatusOK, map[string]string{"agent": a.Name, "gateway": res, "telemetry_token": token})
}

// telemetryAccount is the Grafana service account whose token an agent sends its telemetry with.
func telemetryAccount(agent string) string {
	return "ai-agent-" + agent
}

// deleteTelemetryAccount deletes the agent's Grafana service account, and so its telemetry token, and reports how
// that went.
func (s *Service) deleteTelemetryAccount(ctx context.Context, agent string, authHeaders http.Header) string {
	if s.grafana == nil {
		return "n/a"
	}
	err := s.grafana.DeleteServiceAccountByName(ctx, telemetryAccount(agent), authHeaders)
	if err != nil {
		s.l.Warnf("Failed to delete the service account of agent %s: %v.", agent, err)
		return "grafana error: " + err.Error()
	}
	return "ok"
}

func burstValue(a *models.AIAgent) float64 {
	if a.BurstUntil == nil || a.BurstUntil.IsZero() {
		return 0
	}
	return epoch(*a.BurstUntil)
}

func (s *Service) getConfig(w http.ResponseWriter, _ *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompt_version": a.PromptVersion, "burst_until": burstValue(a)})
}

// self answers an agent about its own configuration; the agent proves who it is with its gateway key.
func (s *Service) self(w http.ResponseWriter, r *http.Request, _ []string) {
	key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	a, err := models.FindAIAgentByLLMKey(s.db.Querier, key)
	if err != nil || a == nil {
		writeError(w, http.StatusUnauthorized, "unknown agent key")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": a.Name, "prompt_version": a.PromptVersion, "burst_until": burstValue(a)})
}

func (s *Service) setConfig(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	var body map[string]json.RawMessage
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var upd models.UpdateAIAgentParams
	fields := map[string]any{}
	if raw, ok := body["prompt_version"]; ok {
		var v string
		if json.Unmarshal(raw, &v) != nil || (v != "v1" && v != "v2") {
			writeError(w, http.StatusBadRequest, "prompt_version must be v1 or v2")
			return
		}
		upd.PromptVersion = &v
		fields["prompt_version"] = v
	}
	if raw, ok := body["permissions"]; ok {
		var perms []string
		if json.Unmarshal(raw, &perms) != nil || slices.ContainsFunc(perms, func(t string) bool { return !slices.Contains(MCPTools, t) }) {
			writeError(w, http.StatusBadRequest, "permissions must be a list of "+strings.Join(MCPTools, ", "))
			return
		}
		upd.Permissions = nonNilStrings(perms)
		fields["permissions"] = perms
	}
	if raw, ok := body["burst_minutes"]; ok {
		var minutes float64
		if json.Unmarshal(raw, &minutes) != nil || minutes < 0 || minutes > 30 {
			writeError(w, http.StatusBadRequest, "burst_minutes must be between 0 and 30")
			return
		}
		until := time.Time{}
		if minutes > 0 {
			until = time.Now().Add(time.Duration(minutes * float64(time.Minute)))
		}
		upd.BurstUntil = &until
		fields["burst_until"] = 0.0
		if !until.IsZero() {
			fields["burst_until"] = epoch(until)
		}
	}
	if len(fields) == 0 {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	if err := models.UpdateAIAgent(s.db.Querier, a.Name, upd); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(s.actor(r), a.Name, "config", "", "ok", fields)
	a, _ = models.FindAIAgent(s.db.Querier, a.Name)
	writeJSON(w, http.StatusOK, map[string]any{
		"prompt_version": a.PromptVersion, "permissions": nonNilStrings(a.Permissions), "burst_until": burstValue(a),
	})
}

func (s *Service) dbEnforce(ctx context.Context, a *models.AIAgent, login bool) string {
	if a.Info.DBRole == "" {
		return "n/a: no database role"
	}
	ex := s.dbExecutor()
	if ex == nil {
		return "n/a: no database executor"
	}
	res, err := ex.SetRoleLogin(ctx, a.Info.DBRole, login)
	if err != nil {
		what := "block"
		if login {
			what = "unblock"
		}
		s.l.Warnf("Database %s of %s failed: %v.", what, a.Info.DBRole, err)
		return "database error: " + truncate(strings.SplitN(strings.TrimSpace(err.Error()), "\n", 2)[0], 200)
	}
	return res
}

// setBlocked blocks or unblocks an agent at every enforcement point: gateway key (models and MCP), governance MCP
// tools, and its database role.
func (s *Service) setBlocked(w http.ResponseWriter, r *http.Request, name string, blocked bool) {
	a := s.agentOr404(w, name)
	if a == nil {
		return
	}
	if err := models.UpdateAIAgent(s.db.Querier, name, models.UpdateAIAgentParams{Blocked: &blocked}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var gw string
	if blocked {
		gw = s.gwResult(s.gw.Block(r.Context(), a), "block")
	} else {
		gw = s.gwResult(s.gw.Unblock(r.Context(), a), "unblock")
	}
	mcp := "ok: governance MCP tools serve this agent"
	if blocked {
		mcp = "ok: governance MCP tools refuse this agent"
	}
	enforcement := map[string]string{"gateway": gw, "mcp": mcp, "database": s.dbEnforce(r.Context(), a, !blocked)}
	result := "ok"
	for _, v := range enforcement {
		if !strings.HasPrefix(v, "ok") && !strings.HasPrefix(v, "n/a") {
			result = "partial"
		}
	}
	action := "unblock"
	if blocked {
		action = "block"
	}
	s.audit(s.actor(r), name, action, "", result, enforcement)
	writeJSON(w, http.StatusOK, map[string]any{"agent": name, "blocked": blocked, "gateway": gw, "enforcement": enforcement})
}

func (s *Service) block(w http.ResponseWriter, r *http.Request, p []string) {
	s.setBlocked(w, r, p[0], true)
}

func (s *Service) unblock(w http.ResponseWriter, r *http.Request, p []string) {
	s.setBlocked(w, r, p[0], false)
}

func (s *Service) budget(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	var body struct {
		MaxBudget *float64 `json:"max_budget"`
	}
	if err := readJSON(r, &body); err != nil || body.MaxBudget == nil || *body.MaxBudget < 0 {
		writeError(w, http.StatusBadRequest, "max_budget must be a non-negative number")
		return
	}
	usd := *body.MaxBudget
	if err := models.UpdateAIAgent(s.db.Querier, a.Name, models.UpdateAIAgentParams{MaxBudget: &usd}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res := s.gwResult(s.gw.SetBudget(r.Context(), a, usd), "set_budget")
	s.audit(s.actor(r), a.Name, "budget", "", "ok", map[string]any{"max_budget": usd, "gateway": res})
	writeJSON(w, http.StatusOK, map[string]any{"agent": a.Name, "max_budget": usd, "gateway": res})
}

func approvalView(a *models.AIAgentApproval) map[string]any {
	var result any
	if a.Result != "" {
		result = a.Result
	}
	return map[string]any{
		"id": a.ID, "agent": a.Agent, "tool": a.Tool, "args": a.Args, "status": a.Status,
		"created_at": epoch(a.CreatedAt), "decided_at": epochPtr(a.DecidedAt), "result": result,
	}
}

func (s *Service) listApprovals(w http.ResponseWriter, r *http.Request, _ []string) {
	rows, err := models.ListAIAgentApprovals(s.db.Querier, r.URL.Query().Get("status"), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, a := range rows {
		out = append(out, approvalView(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) decide(w http.ResponseWriter, r *http.Request, p []string) {
	decision := p[1]
	if decision != "approve" && decision != "reject" {
		writeError(w, http.StatusNotFound, "use approve or reject")
		return
	}
	id, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "unknown approval "+p[0])
		return
	}
	ap, err := models.FindAIAgentApproval(s.db.Querier, id)
	if err != nil || ap == nil {
		writeError(w, http.StatusNotFound, "unknown approval "+p[0])
		return
	}
	if ap.Status != models.AIApprovalPending {
		writeError(w, http.StatusConflict, fmt.Sprintf("approval %d is already %s", id, ap.Status))
		return
	}
	status := models.AIApprovalRejected
	if decision == "approve" {
		status = models.AIApprovalApproved
	}
	if err := models.SetAIAgentApproval(s.db.Querier, id, status, "", true); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	actor := s.actor(r)
	s.audit(actor, ap.Agent, decision, ap.Tool, status, map[string]any{"approval_id": id, "args": ap.Args})
	if status == models.AIApprovalApproved && (ap.Tool == "create_index" || ap.Tool == "run_sql") {
		go s.executeApproval(id, actor)
	}
	ap, _ = models.FindAIAgentApproval(s.db.Querier, id)
	writeJSON(w, http.StatusOK, approvalView(ap))
}

func (s *Service) executeApproval(id int64, actor string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ap, err := models.FindAIAgentApproval(s.db.Querier, id)
	if err != nil || ap == nil {
		return
	}
	ex := s.dbExecutor()
	if ex == nil {
		err = errors.New("no database executor")
	}
	var res string
	if err == nil {
		res, err = ex.ExecuteApproval(ctx, ap)
	}
	if err != nil {
		_ = models.SetAIAgentApproval(s.db.Querier, id, models.AIApprovalFailed, truncate(err.Error(), 500), false)
		s.audit(actor, ap.Agent, "approval.execute", ap.Tool, "failed", map[string]any{"approval_id": id, "error": truncate(err.Error(), 500)})
		return
	}
	_ = models.SetAIAgentApproval(s.db.Querier, id, models.AIApprovalExecuted, res, false)
	s.audit(actor, ap.Agent, "approval.execute", ap.Tool, "executed", map[string]any{"approval_id": id, "result": res})
}

func (s *Service) listAudit(w http.ResponseWriter, r *http.Request, _ []string) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	limit = max(1, min(limit, 1000))
	if r.URL.Query().Get("limit") == "" {
		limit = 100
	}
	rows, err := models.ListAIAgentAudit(s.db.Querier, limit, time.Time{}, time.Time{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, e := range rows {
		out = append(out, map[string]any{
			"ts": epoch(e.TS), "actor": e.Actor, "agent": e.Agent, "action": e.Action, "tool": e.Tool,
			"result": e.Result, "detail": e.Detail,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) harnesses(w http.ResponseWriter, _ *http.Request, _ []string) {
	ids := make([]string, 0, len(Harnesses))
	for id := range Harnesses {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	hs := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		hs = append(hs, map[string]string{"id": id, "name": Harnesses[id]})
	}
	ms := s.agentModels()
	sort.Strings(ms)
	writeJSON(w, http.StatusOK, map[string]any{"harnesses": hs, "models": nonNilStrings(ms)})
}

func (s *Service) gatewayView(ctx context.Context) map[string]any {
	s.mu.RLock()
	gs := s.settings
	enabled := s.builtinEnabled
	s.mu.RUnlock()
	internal, public := s.AgentURLs()
	view := map[string]any{
		"mode": gs.Mode, "external_url": gs.URL, "external_public_url": gs.PublicURL,
		"has_master_key": gs.MasterKey != "", "builtin_url": s.pmmURL() + "/llm",
		"agent_urls":    map[string]string{"internal": internal, "public": public},
		"changed_at":    nil,
		"needed_models": s.neededModels(),
	}
	if gs.ChangedAt > 0 {
		view["changed_at"] = gs.ChangedAt
	}
	state := strings.ToLower(s.builtinState(ctx))
	if state == "" {
		state = "unknown"
	}
	view["builtin_enabled"] = enabled
	view["builtin_state"] = state
	if ms, err := s.gw.Models(ctx); err == nil {
		view["status"] = map[string]any{"reachable": true, "models": ms}
	} else {
		view["status"] = map[string]any{"reachable": false, "error": truncate(err.Error(), 300)}
	}
	return view
}

func (s *Service) neededModels() []string {
	agents, _ := models.ListAIAgents(s.db.Querier)
	seen := map[string]bool{}
	res := []string{}
	for _, a := range agents {
		if m := a.Info.Model; m != "" && !seen[m] {
			seen[m] = true
			res = append(res, m)
		}
	}
	sort.Strings(res)
	return res
}

func (s *Service) getGateway(w http.ResponseWriter, r *http.Request, _ []string) {
	writeJSON(w, http.StatusOK, s.gatewayView(r.Context()))
}

// setGateway switches the governed gateway, or turns the built-in one on or off when the body has only
// builtin_enabled. Agents get keys on the new gateway (their next token exchange hands it over), and the old one keeps
// none, so only one gateway serves the agents at a time.
func (s *Service) setGateway(w http.ResponseWriter, r *http.Request, _ []string) {
	var body struct {
		Mode           string `json:"mode"`
		URL            string `json:"url"`
		MasterKey      string `json:"master_key"`
		PublicURL      string `json:"public_url"`
		BuiltinEnabled *bool  `json:"builtin_enabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	// Starting the built-in gateway outlives a client that gives up waiting.
	ctx := context.WithoutCancel(r.Context())
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	if body.Mode == "" && body.BuiltinEnabled != nil {
		s.setBuiltinEnabled(ctx, w, r, *body.BuiltinEnabled)
		return
	}
	if body.Mode != modeBuiltin && body.Mode != modeExternal {
		writeError(w, http.StatusBadRequest, "mode must be builtin or external")
		return
	}
	s.mu.RLock()
	old := s.settings
	enabledBefore := s.builtinEnabled
	s.mu.RUnlock()
	enabled := enabledBefore
	if body.BuiltinEnabled != nil {
		enabled = *body.BuiltinEnabled
	}
	if body.Mode == modeBuiltin && !enabled {
		writeError(w, http.StatusConflict, "the built-in gateway is off: turn it on first")
		return
	}
	oldURL, _ := s.activeGateway()
	url, key := s.builtin.url, ""
	if body.Mode == modeExternal {
		url = strings.TrimRight(body.URL, "/")
		key = body.MasterKey
		if key == "" && old.URL == url {
			key = models.DecryptAIAgentSecret("gateway.master_key", old.MasterKey)
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") || key == "" {
			writeError(w, http.StatusBadRequest, "an external gateway needs its URL and its admin (master) key")
			return
		}
	}
	if enabled && !enabledBefore {
		s.ensureBuiltinPMMToken(ctx, authHeaders(r))
	}

	leader := s.leader.Load()
	var mcp map[string]bool
	change := &gatewayChange{
		before: leader && desiredBuiltin(enabledBefore, old.Mode),
		after:  leader && desiredBuiltin(enabled, body.Mode),
		start:  func() error { return s.runner.apply(ctx, true) },
		stop: func() error {
			err := s.runner.apply(ctx, false)
			if err != nil {
				s.l.Warnf("Could not stop the built-in gateway: %v.", err)
			}
			return err
		},
		probe: func() ([]string, error) {
			if body.Mode == modeBuiltin {
				key = s.builtinKey()
			}
			probe := NewGateway(url, key)
			ms, err := probe.Models(ctx)
			if err == nil && body.Mode == modeExternal {
				mcp = probe.MCPServers(ctx)
			}
			return ms, err
		},
		commit: func() error {
			agents, err := models.ListAIAgents(s.db.Querier)
			if err != nil {
				return err
			}
			if url != oldURL {
				for _, a := range agents {
					err = s.gw.DeleteKey(ctx, a.Name)
					if err != nil {
						s.l.Warnf("Could not delete %s's key on the old gateway: %v.", a.Name, err)
					}
					err = models.SetAIAgentLLMKey(s.db.Querier, a.Name, "")
					if err != nil {
						return err
					}
				}
			}
			gs := GatewaySettings{Mode: modeBuiltin, ChangedAt: epoch(time.Now())}
			if body.Mode == modeExternal {
				enc, err := models.EncryptAIAgentSecret("gateway.master_key", key)
				if err != nil {
					return err
				}
				gs = GatewaySettings{
					Mode: modeExternal, URL: url, MasterKey: enc, PublicURL: strings.TrimRight(body.PublicURL, "/"),
					ChangedAt: gs.ChangedAt,
				}
			}
			err = models.SetAIAgentSetting(s.db.Querier, gatewaySetting, gs)
			if err != nil {
				return err
			}
			if enabled != enabledBefore {
				err = models.SetAIAgentSetting(s.db.Querier, builtinEnabledSetting, enabled)
				if err != nil {
					return err
				}
			}
			s.mu.Lock()
			s.settings = gs
			s.builtinEnabled = enabled
			s.mu.Unlock()
			s.gw.Reconfigure(url, key, mcp)
			return nil
		},
	}
	ms, err := change.run()
	if err != nil {
		if ce, ok := errors.AsType[*changeError](err); ok {
			writeError(w, ce.status, ce.msg)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var moved []string
	if a, _ := models.FindAIAgent(s.db.Querier, "pmm-assistant"); a != nil {
		k, err := s.ensureKey(ctx, a.Name)
		if err == nil {
			moved, err = repointAssistant(ctx, authHeaders(r), []string{s.builtin.url, oldURL, url}, url, k)
		}
		if err != nil {
			s.l.Warnf("Could not move the PMM Assistant's models: %v.", err)
		}
	}
	go s.ensureAllKeys(ctx)
	if enabled != enabledBefore {
		s.audit(s.actor(r), "*", "gateway.builtin", "", "ok", map[string]any{"enabled": enabled, "mode": body.Mode}) //nolint:contextcheck
	}
	s.audit(s.actor(r), "*", "gateway.mode", "", "ok", map[string]any{ //nolint:contextcheck
		"mode": body.Mode, "url": url, "models": ms, "assistant_models": moved,
	})
	view := s.gatewayView(ctx)
	writeJSON(w, http.StatusOK, view)
}

// setBuiltinEnabled turns the built-in gateway on or off. It runs only while it is on and PMM governs it.
func (s *Service) setBuiltinEnabled(ctx context.Context, w http.ResponseWriter, r *http.Request, enable bool) {
	s.mu.RLock()
	mode := s.settings.Mode
	s.mu.RUnlock()
	if enable {
		s.ensureBuiltinPMMToken(ctx, authHeaders(r))
	}
	err := models.SetAIAgentSetting(s.db.Querier, builtinEnabledSetting, enable)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.builtinEnabled = enable
	s.mu.Unlock()

	if s.leader.Load() {
		err = s.applyBuiltin(ctx)
	}
	detail := map[string]any{"enabled": enable, "mode": mode}
	result := "ok"
	if err != nil {
		result = "error"
		detail["error"] = truncate(err.Error(), errorDetailMax)
	}
	s.audit(s.actor(r), "*", "gateway.builtin", "", result, detail) //nolint:contextcheck
	switch {
	case err != nil && enable:
		writeError(w, http.StatusInternalServerError, "the built-in gateway is on, but did not start: "+err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "the built-in gateway is off, but did not stop: "+err.Error())
		return
	}
	if desiredBuiltin(enable, mode) {
		go s.ensureAllKeys(ctx)
	}
	writeJSON(w, http.StatusOK, s.gatewayView(ctx))
}

// changeError is a failed gateway change and the HTTP status that reports it.
type changeError struct {
	status int
	msg    string
}

func (e *changeError) Error() string { return e.msg }

// gatewayChange orders one change of the governed gateway so that the built-in gateway runs while PMM needs it: it
// starts before PMM checks it, and stops only after commit moved the agents' keys off it.
type gatewayChange struct {
	// before and after say whether the built-in gateway runs before and after the change.
	before, after bool
	start         func() error
	probe         func() ([]string, error)
	commit        func() error
	stop          func() error
}

func (c *gatewayChange) run() ([]string, error) {
	if c.after {
		err := c.start()
		if err != nil {
			c.undo()
			return nil, &changeError{status: http.StatusInternalServerError, msg: "the built-in gateway did not start: " + err.Error()}
		}
	}
	ms, err := c.probe()
	if err != nil {
		c.undo()
		return nil, &changeError{status: http.StatusBadGateway, msg: "cannot use that gateway: " + err.Error()}
	}
	err = c.commit()
	if err != nil {
		return nil, err
	}
	if !c.after {
		_ = c.stop()
	}
	return ms, nil
}

// undo stops a built-in gateway that the change started.
func (c *gatewayChange) undo() {
	if c.after && !c.before {
		_ = c.stop()
	}
}

// repointAssistant points the PMM Assistant's models that a governed gateway served at the new gateway. It calls
// pmm-managed's own deployment API as the calling admin, so the Assistant's config is rendered and reloaded as usual.
func repointAssistant(ctx context.Context, auth http.Header, oldURLs []string, newURL, key string) ([]string, error) {
	old := map[string]bool{}
	for _, u := range oldURLs {
		old[strings.TrimRight(u, "/")] = true
	}
	call := func(method, path string, body, out any) error {
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				return err
			}
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, pmmManagedHTTP+path, rd)
		if err != nil {
			return err
		}
		req.Header = auth.Clone()
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close() //nolint:errcheck
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		if resp.StatusCode >= 400 {
			return fmt.Errorf("%s %s -> HTTP %d: %.200s", method, path, resp.StatusCode, b)
		}
		if out != nil {
			return json.Unmarshal(b, out)
		}
		return nil
	}
	var dep struct {
		Models []struct {
			Name         string `json:"name"`
			LitellmModel string `json:"litellm_model"`
			APIBase      string `json:"api_base"`
			ExtraParams  string `json:"extra_params"`
		} `json:"models"`
	}
	if err := call(http.MethodGet, "/v1/adre/deployment", nil, &dep); err != nil {
		return nil, err
	}
	var moved []map[string]string
	var names []string
	for _, m := range dep.Models {
		if old[strings.TrimRight(m.APIBase, "/")] {
			moved = append(moved, map[string]string{
				"name": m.Name, "litellm_model": m.LitellmModel, "api_base": newURL, "api_key": key, "extra_params": m.ExtraParams,
			})
			names = append(names, m.Name)
		}
	}
	if len(moved) == 0 {
		return nil, nil
	}
	if err := call(http.MethodPut, "/v1/adre/deployment/models", map[string]any{"models": moved}, nil); err != nil {
		return nil, err
	}
	return names, call(http.MethodPost, "/v1/adre/deployment/apply", map[string]any{}, nil)
}

// getDBAccess shows which database credentials governance has, never the passwords.
func (s *Service) getDBAccess(w http.ResponseWriter, _ *http.Request, _ []string) {
	a, err := GetDBAccess(s.db.Querier)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	admin := map[string]string{}
	for svc, c := range a.Admin {
		admin[svc] = c.Username
	}
	roles := []string{}
	for role := range a.AgentPasswords {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	writeJSON(w, http.StatusOK, map[string]any{"admin": admin, "agent_roles": roles})
}

// setDBAccess merges credentials into the stored ones; an empty password removes that entry.
func (s *Service) setDBAccess(w http.ResponseWriter, r *http.Request, _ []string) {
	var body DBAccess
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	a, err := GetDBAccess(s.db.Querier)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if a.Admin == nil {
		a.Admin = map[string]DBCredential{}
	}
	if a.AgentPasswords == nil {
		a.AgentPasswords = map[string]string{}
	}
	for svc, c := range body.Admin {
		if c.Password == "" {
			delete(a.Admin, svc)
		} else {
			a.Admin[svc] = c
		}
	}
	for role, pw := range body.AgentPasswords {
		if pw == "" {
			delete(a.AgentPasswords, role)
		} else {
			a.AgentPasswords[role] = pw
		}
	}
	if err := SetDBAccess(s.db.Querier, a); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(s.actor(r), "*", "db_access", "", "ok", map[string]int{"admin": len(a.Admin), "agent_roles": len(a.AgentPasswords)})
	s.getDBAccess(w, r, nil)
}

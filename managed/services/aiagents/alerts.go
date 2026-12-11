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
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	alertsEvery = 60 * time.Second

	ruleBudget      = "budget"
	ruleErrorRate   = "error_rate"
	ruleNewAgent    = "new_agent"
	ruleBlockedCall = "blocked_call"

	// How far back an agent counts as just appeared.
	newAgentWindow = 24 * time.Hour
	maxAlerts      = 500
)

// alertAgent is what the rules know about one agent.
type alertAgent struct {
	Name     string
	Governed bool
	Claimed  bool
	// Budget and Spend are the gateway budget and what the agent's key spent; nil Spend is unknown.
	Budget float64
	Spend  *float64
	// Runs, Errors and BlockedCalls are counted over the alert window.
	Runs, Errors int64
	BlockedCalls int64
	// Seen is whether the agent sent telemetry in the last newAgentWindow; Announced is whether a new_agent alert was
	// already raised for it.
	Seen      bool
	Announced bool
}

// alertCandidate is an alert the rules want firing now.
type alertCandidate struct {
	Rule, Severity, Agent, Title, Detail string
}

func (c alertCandidate) key() string { return c.Rule + "\x00" + c.Agent }

// alertCandidates evaluates the rules for every agent.
func alertCandidates(cfg AlertSettings, agents []alertAgent) []alertCandidate {
	var res []alertCandidate
	for _, a := range agents {
		if a.Governed && a.Budget > 0 && a.Spend != nil {
			pct := *a.Spend / a.Budget * 100 //nolint:mnd
			if pct >= cfg.BudgetPercent {
				sev := severityWarning
				if pct >= 100 { //nolint:mnd
					sev = severityCritical
				}
				res = append(res, alertCandidate{
					ruleBudget, sev, a.Name,
					fmt.Sprintf("%s used %.0f%% of its budget", a.Name, pct),
					fmt.Sprintf("$%.2f of $%.2f spent at the gateway; the alert threshold is %.0f%%.", *a.Spend, a.Budget, cfg.BudgetPercent),
				})
			}
		}
		if a.Runs >= int64(cfg.MinRuns) && a.Runs > 0 {
			rate := float64(a.Errors) / float64(a.Runs) * 100 //nolint:mnd
			if rate >= cfg.ErrorRatePercent {
				res = append(res, alertCandidate{
					ruleErrorRate, severityWarning, a.Name,
					fmt.Sprintf("%s: %.0f%% of runs failed in the last %d minutes", a.Name, rate, cfg.WindowMinutes),
					fmt.Sprintf("%d of %d runs failed in the last %d minutes; the threshold is %.0f%%.", a.Errors, a.Runs,
						cfg.WindowMinutes, cfg.ErrorRatePercent),
				})
			}
		}
		if cfg.BlockedCalls && a.BlockedCalls > 0 {
			res = append(res, alertCandidate{
				ruleBlockedCall, severityWarning, a.Name,
				a.Name + " made blocked calls",
				fmt.Sprintf("%d call(s) were refused in the last %d minutes.", a.BlockedCalls, cfg.WindowMinutes),
			})
		}
		if cfg.NewAgents && !a.Governed && !a.Claimed && a.Seen && !a.Announced {
			res = append(res, alertCandidate{
				ruleNewAgent, severityInfo, a.Name,
				"New agent " + a.Name,
				"PMM sees telemetry of an agent nobody registered or claimed. Claim it to record who owns it.",
			})
		}
	}
	return res
}

// alertChanges is what reconcileAlerts decided.
type alertChanges struct {
	create  []alertCandidate
	update  map[int64]alertCandidate
	resolve []int64
}

// reconcileAlerts compares the firing alerts with the candidates: a new candidate fires, a firing alert whose
// candidate is gone resolves, and one still wanted takes the candidate's current text. A new_agent alert stays firing
// until the agent is registered or claimed, even when it stops sending telemetry.
func reconcileAlerts(firing []*models.AIAgentAlert, cands []alertCandidate, unclaimed map[string]bool) alertChanges {
	ch := alertChanges{update: map[int64]alertCandidate{}}
	want := map[string]alertCandidate{}
	for _, c := range cands {
		want[c.key()] = c
	}
	have := map[string]bool{}
	for _, a := range firing {
		k := alertCandidate{Rule: a.Rule, Agent: a.Agent}.key()
		have[k] = true
		c, ok := want[k]
		switch {
		case ok:
			if c.Severity != a.Severity || c.Title != a.Title || c.Detail != a.Detail {
				ch.update[a.ID] = c
			}
		case a.Rule == ruleNewAgent && unclaimed[a.Agent]:
		default:
			ch.resolve = append(ch.resolve, a.ID)
		}
	}
	for _, c := range cands {
		if !have[c.key()] {
			ch.create = append(ch.create, c)
			have[c.key()] = true
		}
	}
	return ch
}

func alertRecord(a *models.AIAgentAlert) map[string]any {
	return map[string]any{
		"id": a.ID, "rule": a.Rule, "severity": a.Severity, "agent": a.Agent, "title": a.Title, "detail": a.Detail,
		"state": a.State, "started_at": rfc3339(a.StartedAt), "resolved_at": rfc3339Ptr(a.ResolvedAt),
		"acknowledged_by": a.AcknowledgedBy, "acknowledged_at": rfc3339Ptr(a.AcknowledgedAt),
	}
}

// blockedCalls counts each agent's refused calls of PMM's tools in the audit log.
func blockedCalls(rows []*models.AIAgentAudit) map[string]int64 {
	res := map[string]int64{}
	for _, e := range rows {
		if e.Action == "mcp.call" && (e.Result == "blocked" || e.Result == "not_permitted") {
			res[e.Agent]++
		}
	}
	return res
}

// alertInputs gathers what the rules need, and the agents nobody registered or claimed.
func (s *Service) alertInputs(ctx context.Context, cfg AlertSettings, now time.Time) ([]alertAgent, map[string]bool, error) {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil, nil, err
	}
	windowFrom := now.Add(-time.Duration(cfg.WindowMinutes) * time.Minute)
	window, err := s.telemetry(ctx, windowFrom, now)
	if err != nil {
		s.l.Debugf("Alerts without telemetry: %v.", err)
	}
	recent := window
	if newAgentWindow > now.Sub(windowFrom) {
		recent, err = s.telemetry(ctx, now.Add(-newAgentWindow), now)
		if err != nil {
			s.l.Debugf("New agent alerts without telemetry: %v.", err)
		}
	}
	blocked := blockedCalls(s.auditSince(windowFrom))
	claims := s.claims()
	spends := s.spends(ctx, agents)
	s.setMoney(agentMoneyOf(agents, spends, window))

	byName := map[string]*alertAgent{}
	for _, a := range agents {
		byName[a.Name] = &alertAgent{Name: a.Name, Governed: true, Budget: a.MaxBudget, Spend: spends[a.Name]}
	}
	get := func(name string) *alertAgent {
		if aa, ok := byName[name]; ok {
			return aa
		}
		aa := &alertAgent{Name: name}
		byName[name] = aa
		return aa
	}
	for name, t := range window {
		if skipAgent(name, "") {
			continue
		}
		aa := get(name)
		aa.Runs, aa.Errors = t.Runs, t.Errors
		aa.BlockedCalls += t.GatewayBlocked
	}
	for name := range recent {
		if !skipAgent(name, "") {
			get(name).Seen = true
		}
	}
	for name, n := range blocked {
		get(name).BlockedCalls += n
	}
	unclaimed := map[string]bool{}
	for name, aa := range byName {
		_, aa.Claimed = claims[name]
		if aa.Governed || aa.Claimed {
			continue
		}
		unclaimed[name] = true
		if aa.Seen {
			aa.Announced, err = models.HasAIAgentAlert(s.db.Querier, ruleNewAgent, name)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	res := make([]alertAgent, 0, len(byName))
	for _, aa := range byName {
		res = append(res, *aa)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res, unclaimed, nil
}

// evaluateAlerts runs the rules once and stores, resolves and exports the alerts that changed.
func (s *Service) evaluateAlerts(ctx context.Context) {
	cfg := s.alertSettings()
	now := time.Now()
	agents, unclaimed, err := s.alertInputs(ctx, cfg, now)
	if err != nil {
		s.l.Warnf("Alert evaluation failed: %v.", err)
		return
	}
	firing, err := models.ListAIAgentAlerts(s.db.Querier, true, maxAlerts)
	if err != nil {
		s.l.Warnf("Alert evaluation failed: %v.", err)
		return
	}
	ch := reconcileAlerts(firing, alertCandidates(cfg, agents), unclaimed)
	for _, c := range ch.create {
		a := &models.AIAgentAlert{Rule: c.Rule, Severity: c.Severity, Agent: c.Agent, Title: c.Title, Detail: c.Detail, StartedAt: now}
		err := models.CreateAIAgentAlert(s.db.Querier, a)
		if err != nil {
			s.l.Warnf("Failed to store an alert: %v.", err)
			continue
		}
		s.webhook.send(exportAlert, alertRecord(a)) //nolint:contextcheck
	}
	for id, c := range ch.update {
		err := models.UpdateAIAgentAlert(s.db.Querier, id, c.Severity, c.Title, c.Detail)
		if err != nil {
			s.l.Warnf("Failed to update alert %d: %v.", id, err)
		}
	}
	for _, id := range ch.resolve {
		err := models.ResolveAIAgentAlert(s.db.Querier, id, now)
		if err != nil {
			s.l.Warnf("Failed to resolve alert %d: %v.", id, err)
			continue
		}
		if a, _ := models.FindAIAgentAlert(s.db.Querier, id); a != nil {
			s.webhook.send(exportAlert, alertRecord(a)) //nolint:contextcheck
		}
	}
}

func (s *Service) listAlerts(w http.ResponseWriter, r *http.Request, _ []string) {
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "all"
	}
	if state != models.AIAlertFiring && state != "all" {
		writeError(w, http.StatusBadRequest, "state must be firing or all")
		return
	}
	rows, err := models.ListAIAgentAlerts(s.db.Querier, state == models.AIAlertFiring, maxAlerts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, a := range rows {
		out = append(out, alertRecord(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": out})
}

func (s *Service) ackAlert(w http.ResponseWriter, r *http.Request, p []string) {
	id, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "unknown alert "+p[0])
		return
	}
	a, err := models.FindAIAgentAlert(s.db.Querier, id)
	if err != nil || a == nil {
		writeError(w, http.StatusNotFound, "unknown alert "+p[0])
		return
	}
	actor := s.actor(r)
	err = models.AckAIAgentAlert(s.db.Querier, id, actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(actor, a.Agent, "alert.ack", "", "ok", map[string]any{"alert_id": id, "rule": a.Rule})
	if a, _ = models.FindAIAgentAlert(s.db.Querier, id); a == nil {
		writeError(w, http.StatusNotFound, "unknown alert "+p[0])
		return
	}
	writeJSON(w, http.StatusOK, alertRecord(a))
}

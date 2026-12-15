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
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/models"
)

// memberSeenDays is how far back the people list looks for people in the agent's telemetry.
const memberSeenDays = 30

var emailRE = regexp.MustCompile(`^[^@\s/]{1,64}@[^@\s/]{1,190}$`)

// memberKeyMu serializes key issuance, so two sessions of one person starting together don't replace each other's key.
var memberKeyMu sync.Mutex

func normalizeEmail(e string) (string, bool) {
	e = strings.ToLower(strings.TrimSpace(e))
	return e, emailRE.MatchString(e)
}

// membersSeenQuery lists the people in the agent's Claude Code telemetry; the agent name is validated on creation.
func membersSeenQuery(agent string) string {
	return `SELECT ` + ccUser + ` AS user, toUnixTimestamp(max(TimeUnix)) AS last_seen,
  uniqExactIf(Attributes['session.id'], Attributes['session.id'] != '') AS sessions, ` + ccSum("cost.usage", "") + ` AS cost_usd
  FROM otel.otel_metrics_sum WHERE ServiceName = '` + strings.ReplaceAll(agent, "'", "") + `'
  AND MetricName LIKE 'claude_code.%' AND TimeUnix >= now() - INTERVAL ` + strconv.Itoa(memberSeenDays) + ` DAY
  GROUP BY user HAVING user != '' ORDER BY last_seen DESC LIMIT 500`
}

type memberView struct {
	Email     string   `json:"email"`
	Blocked   bool     `json:"blocked"`
	HasKey    bool     `json:"has_key"`
	LastSeen  any      `json:"last_seen"`
	Sessions  int64    `json:"sessions"`
	CostUSD   *float64 `json:"cost_usd"`
	ChangedBy string   `json:"changed_by"`
	ChangedAt any      `json:"changed_at"`
}

// mergeMembers joins the people PMM gave a key or a block with the people the telemetry saw, most recent first.
func mergeMembers(stored []*models.AIAgentMember, seen []chRow) []memberView {
	byEmail := map[string]*memberView{}
	for _, m := range stored {
		byEmail[m.Email] = &memberView{
			Email: m.Email, Blocked: m.Blocked, HasKey: m.LLMKey != "", ChangedBy: m.ChangedBy, ChangedAt: rfc3339Ptr(m.ChangedAt),
		}
	}
	lastSeen := map[string]float64{}
	for _, r := range seen {
		e, ok := normalizeEmail(r.str("user"))
		if !ok {
			continue
		}
		v := byEmail[e]
		if v == nil {
			v = &memberView{Email: e}
			byEmail[e] = v
		}
		t := r.f("last_seen")
		if t > lastSeen[e] {
			lastSeen[e] = t
			v.LastSeen = rfc3339(time.Unix(int64(t), 0))
		}
		v.Sessions += int64(r.f("sessions"))
		c := round4(r.f("cost_usd"))
		if v.CostUSD != nil {
			c += *v.CostUSD
		}
		v.CostUSD = &c
	}
	res := make([]memberView, 0, len(byEmail))
	for _, v := range byEmail {
		res = append(res, *v)
	}
	sort.Slice(res, func(i, j int) bool {
		if lastSeen[res[i].Email] != lastSeen[res[j].Email] {
			return lastSeen[res[i].Email] > lastSeen[res[j].Email]
		}
		return res[i].Email < res[j].Email
	})
	return res
}

func (s *Service) listMembers(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	stored, err := models.ListAIAgentMembers(s.db.Querier, a.Name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	note := ""
	seen, err := queryClickHouse(r.Context(), s.otel, membersSeenQuery(a.Name))
	if err != nil {
		s.l.Warnf("People of %s: telemetry unavailable: %v.", a.Name, err)
		note = "telemetry unavailable: only people with a key or a block are listed"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent": a.Name, "agent_blocked": a.Blocked, "days": memberSeenDays, "people": mergeMembers(stored, seen), "note": note,
	})
}

// setMemberBlocked blocks or unblocks one person of an agent: their gateway key, now and whenever it is issued again.
func (s *Service) setMemberBlocked(w http.ResponseWriter, r *http.Request, p []string, blocked bool) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	email, ok := normalizeEmail(p[1])
	if !ok {
		writeError(w, http.StatusBadRequest, "not an e-mail address: "+p[1])
		return
	}
	actor := s.actor(r)
	if err := models.SetAIAgentMemberBlocked(s.db.Querier, a.Name, email, blocked, actor); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := models.FindAIAgentMember(s.db.Querier, a.Name, email)
	if err != nil || m == nil {
		writeError(w, http.StatusInternalServerError, "failed to read the person back")
		return
	}
	gw := "n/a: no key issued yet, the next one starts blocked"
	if !blocked {
		gw = "n/a: no key issued yet"
	}
	switch {
	case m.LLMKey == "":
	case blocked:
		gw = s.gwResult(s.gw.BlockKey(r.Context(), m.LLMKey), "block_member")
	case a.Blocked:
		gw = "n/a: the agent is blocked, so the key stays blocked"
	default:
		gw = s.gwResult(s.gw.UnblockKey(r.Context(), m.LLMKey), "unblock_member")
	}
	result := "ok"
	if !strings.HasPrefix(gw, "ok") && !strings.HasPrefix(gw, "n/a") {
		result = "partial"
	}
	action := "member.unblock"
	if blocked {
		action = "member.block"
	}
	s.audit(actor, a.Name, action, "", result, map[string]string{"person": email, "gateway": gw})
	writeJSON(w, http.StatusOK, map[string]any{"agent": a.Name, "email": email, "blocked": blocked, "gateway": gw})
}

func (s *Service) blockMember(w http.ResponseWriter, r *http.Request, p []string) {
	s.setMemberBlocked(w, r, p, true)
}

func (s *Service) unblockMember(w http.ResponseWriter, r *http.Request, p []string) {
	s.setMemberBlocked(w, r, p, false)
}

// memberKey gives a person their own gateway key for the agent that calls it, authenticated by the agent's key.
// A blocked person still gets their key, blocked, so the gateway tells them why their calls fail.
func (s *Service) memberKey(w http.ResponseWriter, r *http.Request, _ []string) {
	w.Header().Set("Cache-Control", "no-store")
	a, err := models.FindAIAgentByLLMKey(s.db.Querier, strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
	if err != nil || a == nil {
		writeError(w, http.StatusUnauthorized, "unknown agent key")
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	email, ok := normalizeEmail(body.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "email: an e-mail address is required")
		return
	}
	key, blocked, err := s.ensureMemberKey(r.Context(), a, email)
	if err != nil {
		writeError(w, http.StatusBadGateway, "gateway: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent": a.Name, "email": email, "key": key, "blocked": blocked, "outage_bypass": s.outageBypass(),
	})
}

func (s *Service) ensureMemberKey(ctx context.Context, a *models.AIAgent, email string) (string, bool, error) {
	memberKeyMu.Lock()
	defer memberKeyMu.Unlock()
	if err := models.EnsureAIAgentMember(s.db.Querier, a.Name, email); err != nil {
		return "", false, err
	}
	m, err := models.FindAIAgentMember(s.db.Querier, a.Name, email)
	if err != nil {
		return "", false, err
	}
	if m == nil {
		return "", false, models.ErrNotFound
	}
	blocked := m.Blocked || a.Blocked
	key, created, err := s.gw.EnsureMemberKey(ctx, a, email, m.LLMKey, blocked)
	if err != nil {
		return "", false, err
	}
	if created {
		if err := models.SetAIAgentMemberLLMKey(s.db.Querier, a.Name, email, key); err != nil {
			return "", false, err
		}
		s.audit("agent:"+a.Name, a.Name, "member.key", "", "ok", map[string]string{"person": email})
	}
	return key, blocked, nil
}

// rotateKey replaces the agent's gateway key and shows the new one once, for hosts that ask PMM for person keys.
func (s *Service) rotateKey(w http.ResponseWriter, r *http.Request, p []string) {
	w.Header().Set("Cache-Control", "no-store")
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	actor := s.actor(r)
	if err := s.gw.DeleteKey(r.Context(), a.Name); err != nil {
		writeError(w, http.StatusBadGateway, "gateway: "+err.Error())
		return
	}
	if err := models.SetAIAgentLLMKey(s.db.Querier, a.Name, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	key, err := s.ensureKey(r.Context(), a.Name)
	if err != nil {
		s.audit(actor, a.Name, "agent.key_rotate", "", "failed", map[string]string{"error": truncate(err.Error(), 300)})
		writeError(w, http.StatusBadGateway, "gateway: "+err.Error())
		return
	}
	s.audit(actor, a.Name, "agent.key_rotate", "", "ok", nil)
	writeJSON(w, http.StatusOK, map[string]string{"agent": a.Name, "key": key})
}

// setMembersBlocked follows an agent block on its people's keys; an unblock leaves blocked people blocked.
func (s *Service) setMembersBlocked(ctx context.Context, a *models.AIAgent, blocked bool) string {
	ms, err := models.ListAIAgentMembers(s.db.Querier, a.Name)
	if err != nil {
		return "people error: " + err.Error()
	}
	n, failed := 0, 0
	for _, m := range ms {
		if m.LLMKey == "" || (!blocked && m.Blocked) {
			continue
		}
		n++
		var err error
		if blocked {
			err = s.gw.BlockKey(ctx, m.LLMKey)
		} else {
			err = s.gw.UnblockKey(ctx, m.LLMKey)
		}
		if err != nil {
			s.l.Warnf("Gateway key of %s for %s: %v.", m.Email, a.Name, err)
			failed++
		}
	}
	switch {
	case n == 0:
		return "n/a: no person keys"
	case failed > 0:
		return "gateway error: " + strconv.Itoa(failed) + " of " + strconv.Itoa(n) + " person keys failed"
	case blocked:
		return "ok: " + strconv.Itoa(n) + " person keys blocked"
	default:
		return "ok: " + strconv.Itoa(n) + " person keys unblocked"
	}
}

// memberEmails lists the people of the agent who have a key, for deleting their keys with the agent.
func (s *Service) memberEmails(agent string) []string {
	ms, err := models.ListAIAgentMembers(s.db.Querier, agent)
	if err != nil {
		s.l.Warnf("People of %s: %v.", agent, err)
		return nil
	}
	var res []string
	for _, m := range ms {
		if m.LLMKey != "" {
			res = append(res, m.Email)
		}
	}
	return res
}

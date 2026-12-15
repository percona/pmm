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
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/percona/pmm/managed/models"
)

// pmmBlockedMark is the key metadata field that records which agent's block PMM applied to a key it did not issue,
// so an unblock frees only those keys and leaves keys blocked by someone else blocked.
const pmmBlockedMark = "pmm_blocked_by_agent"

const keyListPageSize = 100

// GatewayKey is one key on the gateway. Token is LiteLLM's hash of the secret, never the secret itself.
type GatewayKey struct {
	Token      string         `json:"token"`
	KeyName    string         `json:"key_name"`
	Alias      string         `json:"key_alias"`
	UserID     string         `json:"user_id"`
	UserEmail  string         `json:"user_email"`
	TeamAlias  string         `json:"team_alias"`
	Blocked    bool           `json:"blocked"`
	Spend      float64        `json:"spend"`
	LastActive string         `json:"last_active"`
	CreatedAt  string         `json:"created_at"`
	Metadata   map[string]any `json:"metadata"`
}

// Agent is the agent a key's calls count for, by the same rule as the gateway telemetry (gatewayAgentSQL).
func (k GatewayKey) Agent() string {
	if a, _, ok := strings.Cut(k.Alias, ":"); ok {
		return a
	}
	if k.TeamAlias != "" {
		return k.TeamAlias
	}
	return k.Alias
}

// Person is who the key belongs to, or "" for a key of the agent itself.
func (k GatewayKey) Person() string {
	if k.UserEmail != "" {
		return k.UserEmail
	}
	return k.UserID
}

// Keys lists every key on the gateway.
func (g *Gateway) Keys(ctx context.Context) ([]GatewayKey, error) {
	var res []GatewayKey
	for page := 1; ; page++ {
		var out struct {
			Keys       []GatewayKey `json:"keys"`
			TotalPages int          `json:"total_pages"`
		}
		q := url.Values{
			"return_full_object": {"true"},
			"size":               {strconv.Itoa(keyListPageSize)},
			"page":               {strconv.Itoa(page)},
		}
		if err := g.call(ctx, http.MethodGet, "/key/list", q, nil, &out); err != nil {
			return nil, err
		}
		res = append(res, out.Keys...)
		if page >= out.TotalPages || len(out.Keys) == 0 {
			return res, nil
		}
	}
}

// AgentKeys lists the keys whose calls count for the agent.
func (g *Gateway) AgentKeys(ctx context.Context, agent string) ([]GatewayKey, error) {
	all, err := g.Keys(ctx)
	if err != nil {
		return nil, err
	}
	var res []GatewayKey
	for _, k := range all {
		if k.Agent() == agent {
			res = append(res, k)
		}
	}
	return res, nil
}

// MarkKey sets or clears PMM's block mark on a key, keeping the rest of its metadata: LiteLLM replaces it whole.
func (g *Gateway) MarkKey(ctx context.Context, k GatewayKey, agent string) error {
	md := make(map[string]any, len(k.Metadata)+1)
	for f, v := range k.Metadata {
		md[f] = v
	}
	if agent == "" {
		delete(md, pmmBlockedMark)
	} else {
		md[pmmBlockedMark] = agent
	}
	return g.call(ctx, http.MethodPost, "/key/update", nil, map[string]any{"key": k.Token, "metadata": md}, nil)
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// issuedKeys returns the hashes of the gateway keys PMM issued for the agent and its people.
func (s *Service) issuedKeys(agent string) map[string]bool {
	res := make(map[string]bool)
	a, err := models.FindAIAgent(s.db.Querier, agent)
	if err != nil || a == nil {
		return res
	}
	if a.LLMKey != "" {
		res[hashKey(a.LLMKey)] = true
	}
	ms, err := models.ListAIAgentMembers(s.db.Querier, agent)
	if err != nil {
		s.l.Warnf("People of %s: %v.", agent, err)
	}
	for _, m := range ms {
		if m.LLMKey != "" {
			res[hashKey(m.LLMKey)] = true
		}
	}
	return res
}

type keyView struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Alias      string  `json:"alias"`
	Person     string  `json:"person"`
	Team       string  `json:"team"`
	IssuedBy   string  `json:"issued_by"`
	Blocked    bool    `json:"blocked"`
	BlockedBy  string  `json:"blocked_by"`
	Spend      float64 `json:"spend"`
	LastActive string  `json:"last_active,omitempty"`
	CreatedAt  string  `json:"created_at,omitempty"`
}

const (
	issuedByPMM     = "pmm"
	issuedByGateway = "gateway"
)

func keyViews(keys []GatewayKey, issued map[string]bool) []keyView {
	res := make([]keyView, 0, len(keys))
	for _, k := range keys {
		v := keyView{
			ID: k.Token, Name: k.KeyName, Alias: k.Alias, Person: k.Person(), Team: k.TeamAlias, IssuedBy: issuedByGateway,
			Blocked: k.Blocked, Spend: k.Spend, LastActive: k.LastActive, CreatedAt: k.CreatedAt,
		}
		if issued[k.Token] {
			v.IssuedBy = issuedByPMM
		}
		if k.Blocked {
			v.BlockedBy = "gateway"
			if m, _ := k.Metadata[pmmBlockedMark].(string); m != "" || v.IssuedBy == issuedByPMM {
				v.BlockedBy = "pmm"
			}
		}
		res = append(res, v)
	}
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].IssuedBy != res[j].IssuedBy {
			return res[i].IssuedBy == issuedByGateway
		}
		if res[i].LastActive != res[j].LastActive {
			return res[i].LastActive > res[j].LastActive
		}
		return res[i].Alias < res[j].Alias
	})
	return res
}

// listKeys lists every gateway key that calls as the agent, including keys made on the gateway outside PMM.
func (s *Service) listKeys(w http.ResponseWriter, r *http.Request, p []string) {
	keys, err := s.gw.AgentKeys(r.Context(), p[0])
	if err != nil {
		writeError(w, http.StatusBadGateway, "gateway: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": p[0], "keys": keyViews(keys, s.issuedKeys(p[0]))})
}

// setOtherKeysBlocked follows an agent block on the keys that call as the agent but that PMM did not issue.
func (s *Service) setOtherKeysBlocked(ctx context.Context, a *models.AIAgent, blocked bool) string {
	keys, err := s.gw.AgentKeys(ctx, a.Name)
	if err != nil {
		return s.gwResult(err, "list keys")
	}
	n, failed := s.gw.followAgentBlock(ctx, a.Name, keys, s.issuedKeys(a.Name), blocked, func(k GatewayKey, err error) {
		s.l.Warnf("Gateway key %s of %s: %v.", k.Alias, a.Name, err)
	})
	switch {
	case n == 0:
		return "n/a: no keys made outside PMM"
	case failed > 0:
		return "gateway error: " + strconv.Itoa(failed) + " of " + strconv.Itoa(n) + " keys made outside PMM failed"
	case blocked:
		return "ok: " + strconv.Itoa(n) + " keys made outside PMM blocked"
	default:
		return "ok: " + strconv.Itoa(n) + " keys made outside PMM unblocked"
	}
}

// followAgentBlock blocks or unblocks the agent's keys that are not in issued. A block leaves keys someone else
// blocked alone, and an unblock frees only the keys that this agent's block blocked.
func (g *Gateway) followAgentBlock(
	ctx context.Context, agent string, keys []GatewayKey, issued map[string]bool, blocked bool, warn func(GatewayKey, error),
) (n, failed int) {
	for _, k := range keys {
		if issued[k.Token] {
			continue
		}
		mark, _ := k.Metadata[pmmBlockedMark].(string)
		var err error
		switch {
		case blocked && !k.Blocked:
			if err = g.MarkKey(ctx, k, agent); err == nil {
				err = g.BlockKey(ctx, k.Token)
			}
		case !blocked && mark == agent:
			if err = g.UnblockKey(ctx, k.Token); err == nil {
				err = g.MarkKey(ctx, k, "")
			}
		default:
			continue
		}
		n++
		if err != nil {
			warn(k, err)
			failed++
		}
	}
	return n, failed
}

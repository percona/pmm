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
	"net/http"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// ImportData is the state of the governance side-car this package replaces; agents keep their gateway keys.
type ImportData struct {
	Agents []struct {
		Name          string             `json:"name"`
		Info          models.AIAgentInfo `json:"info"`
		LLMKey        string             `json:"llm_key"`
		Blocked       bool               `json:"blocked"`
		MaxBudget     float64            `json:"max_budget"`
		Permissions   []string           `json:"permissions"`
		PromptVersion string             `json:"prompt_version"`
	} `json:"agents"`
	Approvals []struct {
		Agent     string         `json:"agent"`
		Tool      string         `json:"tool"`
		Args      map[string]any `json:"args"`
		Status    string         `json:"status"`
		CreatedAt float64        `json:"created_at"`
		DecidedAt *float64       `json:"decided_at"`
		Result    string         `json:"result"`
	} `json:"approvals"`
	Platforms []struct {
		Issuer         string         `json:"issuer"`
		Name           string         `json:"name"`
		JWKSURI        string         `json:"jwks_uri"`
		RequiredClaims map[string]any `json:"required_claims"`
	} `json:"platforms"`
	Identities []struct {
		Iss       string  `json:"iss"`
		Sub       string  `json:"sub"`
		Nickname  string  `json:"nickname"`
		Agent     string  `json:"agent"`
		Status    string  `json:"status"`
		FirstSeen float64 `json:"first_seen"`
		LastSeen  float64 `json:"last_seen"`
	} `json:"identities"`
	Audit []struct {
		TS     float64 `json:"ts"`
		Actor  string  `json:"actor"`
		Agent  string  `json:"agent"`
		Action string  `json:"action"`
		Tool   string  `json:"tool"`
		Result string  `json:"result"`
		Detail string  `json:"detail"`
	} `json:"audit"`
}

func fromEpoch(f float64) time.Time {
	return time.Unix(0, int64(f*1e9)).UTC()
}

// importState is for a one-time move from the side-car: agents that exist are left as they are.
func (s *Service) importState(w http.ResponseWriter, r *http.Request, _ []string) {
	var data ImportData
	if err := readJSON(r, &data); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	counts := map[string]int{}
	err := s.db.InTransactionContext(r.Context(), nil, func(tx *reform.TX) error {
		for _, a := range data.Agents {
			existing, err := models.FindAIAgent(tx.Querier, a.Name)
			if err != nil {
				return err
			}
			if existing != nil {
				continue
			}
			agent := &models.AIAgent{
				Name: a.Name, Info: a.Info, Blocked: a.Blocked, MaxBudget: a.MaxBudget,
				Permissions: a.Permissions, PromptVersion: a.PromptVersion,
			}
			if err := models.CreateAIAgent(tx.Querier, agent); err != nil {
				return err
			}
			if err := models.SetAIAgentLLMKey(tx.Querier, a.Name, a.LLMKey); err != nil {
				return err
			}
			counts["agents"]++
		}
		for _, ap := range data.Approvals {
			var decided *time.Time
			if ap.DecidedAt != nil {
				t := fromEpoch(*ap.DecidedAt)
				decided = &t
			}
			if err := models.InsertAIAgentApproval(tx.Querier, &models.AIAgentApproval{
				Agent: ap.Agent, Tool: ap.Tool, Args: ap.Args, Status: ap.Status,
				CreatedAt: fromEpoch(ap.CreatedAt), DecidedAt: decided, Result: ap.Result,
			}); err != nil {
				return err
			}
			counts["approvals"]++
		}
		for _, p := range data.Platforms {
			if err := models.UpsertAIAgentPlatform(tx.Querier, &models.AIAgentPlatform{
				Issuer: p.Issuer, Name: p.Name, JWKSURI: p.JWKSURI, RequiredClaims: p.RequiredClaims,
			}); err != nil {
				return err
			}
			counts["platforms"]++
		}
		for _, i := range data.Identities {
			if existing, err := models.FindAIAgentIdentity(tx.Querier, i.Iss, i.Sub); err != nil || existing != nil {
				if err != nil {
					return err
				}
				continue
			}
			row, err := models.SeeAIAgentIdentity(tx.Querier, i.Iss, i.Sub, i.Nickname, fromEpoch(i.LastSeen))
			if err != nil {
				return err
			}
			if _, err := models.SetAIAgentIdentityStatus(tx.Querier, row.ID, i.Status, i.Agent); err != nil {
				return err
			}
			counts["identities"]++
		}
		for _, e := range data.Audit {
			if err := models.InsertAIAgentAudit(tx.Querier, &models.AIAgentAudit{
				TS: fromEpoch(e.TS), Actor: e.Actor, Agent: e.Agent, Action: e.Action, Tool: e.Tool,
				Result: e.Result, Detail: e.Detail,
			}); err != nil {
				return err
			}
			counts["audit"]++
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(s.actor(r), "*", "import", "", "ok", counts)
	writeJSON(w, http.StatusOK, counts)
}

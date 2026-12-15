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
	"errors"
	"net/http"
	"strconv"
	"time"
)

// extraRoutes are the API parts that live in other files: RCA, discovery, identities, the token endpoint, evals, and
// the control plane: settings, overview, inventory, data access, database roles, usage and exports.
func (s *Service) extraRoutes() []route {
	return []route{
		{http.MethodGet, "evals", s.evalsView},
		{http.MethodGet, "evals/config", s.getEvalsConfig},
		{http.MethodPut, "evals/config", s.setEvalsConfig},
		{http.MethodPost, "oauth/token", s.oauthToken},
		{http.MethodGet, "oauth/metadata", func(w http.ResponseWriter, _ *http.Request, _ []string) {
			writeJSON(w, http.StatusOK, s.OAuthMetadata())
		}},
		{http.MethodGet, "incidents", s.incidents},
		{http.MethodGet, "observed", s.observed},
		{http.MethodGet, "identities", s.listIdentities},
		{http.MethodPost, "identities/*/adopt", s.adoptIdentity},
		{http.MethodPost, "identities/*/reject", s.rejectIdentity},
		{http.MethodGet, "settings", s.getSettings},
		{http.MethodPut, "settings", s.putSettings},
		{http.MethodPost, "settings/export/test", s.testExport},
		{http.MethodGet, "audit/export", s.exportAuditLog},
		{http.MethodGet, "overview", s.overview},
		{http.MethodGet, "inventory", s.inventory},
		{http.MethodPost, "inventory/*/claim", s.claim},
		{http.MethodGet, "data-actions", s.dataActions},
		{http.MethodGet, "db-roles", s.dbRoles},
		{http.MethodPost, "db-roles/*/apply", s.applyDBRole},
		{http.MethodGet, "usage", s.usage},
		{http.MethodGet, "mcp-tools", s.mcpTools},
		{http.MethodPut, "agents/*/mcp-grants", s.setMCPGrants},
		{http.MethodGet, "agents/*/members", s.listMembers},
		{http.MethodGet, "agents/*/keys", s.listKeys},
		{http.MethodPost, "agents/*/members/*/block", s.blockMember},
		{http.MethodPost, "agents/*/members/*/unblock", s.unblockMember},
		{http.MethodPost, "self/members", s.memberKey},
		{http.MethodPost, "agents/*/key/rotate", s.rotateKey},
	}
}

func (s *Service) oauthToken(w http.ResponseWriter, r *http.Request, _ []string) {
	w.Header().Set("Cache-Control", "no-store")
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, &GrantError{Code: "invalid_request", Description: "the body must be form-encoded"})
		return
	}
	res, gerr := s.Token(r.Context(), r.PostForm)
	if gerr != nil {
		writeJSON(w, gerr.HTTPStatus(), gerr)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) listIdentities(w http.ResponseWriter, _ *http.Request, _ []string) {
	res, err := s.ListIdentities()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) identityResult(w http.ResponseWriter, res *WorkloadIdentity, err error) {
	switch {
	case errors.Is(err, ErrIdentityNotFound), errors.Is(err, ErrIdentityAgentNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

func (s *Service) adoptIdentity(w http.ResponseWriter, r *http.Request, p []string) {
	id, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "unknown identity "+p[0])
		return
	}
	var body struct {
		Agent string `json:"agent"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.AdoptIdentity(s.actor(r), id, body.Agent)
	s.identityResult(w, res, err)
}

func (s *Service) rejectIdentity(w http.ResponseWriter, r *http.Request, p []string) {
	id, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "unknown identity "+p[0])
		return
	}
	res, err := s.RejectIdentity(s.actor(r), id)
	s.identityResult(w, res, err)
}

// identityOf is the workload identity an agent last used, for the agents table.
func (s *Service) identityOf(agent string) any {
	ref, err := s.IdentityOf(agent)
	if err != nil || ref == nil {
		return nil
	}
	return ref
}

func (s *Service) incidents(w http.ResponseWriter, r *http.Request, _ []string) {
	hours := 3.0
	if v, err := strconv.ParseFloat(r.URL.Query().Get("hours"), 64); err == nil {
		hours = v
	}
	var end time.Time
	if v, err := strconv.ParseFloat(r.URL.Query().Get("end"), 64); err == nil && v > 0 {
		end = fromEpoch(v)
	}
	res, err := s.Incidents(r.Context(), hours, end)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) observed(w http.ResponseWriter, r *http.Request, _ []string) {
	days := 7
	if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil {
		days = v
	}
	res, err := s.Observed(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if res == nil {
		res = []ObservedAgent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": res, "days": days})
}

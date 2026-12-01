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

// Package home implements the personal Home dashboard of each user.
package home

import (
	"encoding/json"
	"net/http"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/services/grafana"
)

// Params are the dependencies of Service.
type Params struct {
	Grafana grafanaAPI
	MCP     pmmMCP
	L       *logrus.Entry
}

// Service serves the /v1/home API.
type Service struct {
	grafana grafanaAPI
	mcp     pmmMCP
	l       *logrus.Entry
}

// New creates a Service.
func New(p Params) *Service {
	return &Service{grafana: p.Grafana, mcp: p.MCP, l: p.L}
}

// Handler returns the HTTP handler of the /v1/home API.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/home/ensure", s.handleEnsure)
	mux.HandleFunc("GET /v1/home/problems", s.handleProblems)
	mux.HandleFunc("POST /v1/home/panels", s.handleCreatePanel)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson
}

// writeError passes a Grafana 4xx status through and reports anything else as 500.
func (s *Service) writeError(w http.ResponseWriter, err error) {
	status := grafana.ErrorStatus(err)
	if status < 400 || status >= 500 {
		status = http.StatusInternalServerError
		s.l.WithError(err).Warn("Home request failed.")
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

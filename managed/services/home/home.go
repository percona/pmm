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
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/services/grafana"
)

// The messages of a failed request; the details are logged, never sent.
const (
	msgHomeFailed  = "The Home request failed."
	msgModelFailed = "The model request failed."
)

// errModel is wrapped in the error of a failed model request.
var errModel = errors.New("the model request failed")

// Params are the dependencies of Service.
type Params struct {
	Grafana grafanaAPI
	MCP     pmmMCP
	// Model is nil when no model is configured; the summary and the assistant then answer 501.
	Model modelAPI
	// MCPEndpoint is the URL of PMM's MCP endpoint that the assistant calls; defaults to nginx's loopback listener.
	MCPEndpoint string
	// MCPEnabled reports whether that endpoint is switched on; nil means off, as for the MCP service.
	MCPEnabled func() bool
	// ServerFallbacks requests Anthropic's server-side fallback; gateways such as OpenRouter reject it.
	ServerFallbacks bool
	L               *logrus.Entry
}

// Service serves the /v1/home API.
type Service struct {
	grafana          grafanaAPI
	mcp              pmmMCP
	model            modelAPI
	mcpEnabled       func() bool
	serverFallbacks  bool
	connect          connectFunc
	assistantTimeout time.Duration
	now              func() time.Time
	l                *logrus.Entry

	summariesMu sync.Mutex
	summaries   map[string]cachedSummary
}

// New creates a Service.
func New(p Params) *Service {
	mcpEnabled := p.MCPEnabled
	if mcpEnabled == nil {
		mcpEnabled = func() bool { return false }
	}
	return &Service{
		grafana:          p.Grafana,
		mcp:              p.MCP,
		model:            p.Model,
		mcpEnabled:       mcpEnabled,
		serverFallbacks:  p.ServerFallbacks,
		connect:          connectLoopback(cmp.Or(p.MCPEndpoint, defaultMCPEndpoint)),
		assistantTimeout: assistantTimeout,
		now:              time.Now,
		l:                p.L,
		summaries:        make(map[string]cachedSummary),
	}
}

// Handler returns the HTTP handler of the /v1/home API.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/home/ensure", s.handleEnsure)
	mux.HandleFunc("GET /v1/home/problems", s.handleProblems)
	mux.HandleFunc("POST /v1/home/panels", s.handleCreatePanel)
	mux.HandleFunc("GET /v1/home/summary", s.handleSummary)
	mux.HandleFunc("POST /v1/home/assistant", s.handleAssistant)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson
}

// writeError passes a Grafana 4xx through with Grafana's message and answers anything else with 500 and a generic
// message, whose details it logs; it answers nothing to a client that has gone.
func (s *Service) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		s.l.WithError(err).Debug("Home request ended by the client.")
		return
	}

	status := grafana.ErrorStatus(err)
	if status >= 400 && status < 500 {
		writeJSON(w, status, map[string]string{"error": grafana.ErrorMessage(err)})
		return
	}

	s.l.WithError(err).Warn("Home request failed.")
	msg := msgHomeFailed
	if errors.Is(err, errModel) {
		msg = msgModelFailed
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
}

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

// Package aiagents governs AI agents that use the databases PMM monitors: their gateway keys, budgets, MCP grants,
// approvals, workload identities and audit log, and the root cause analysis of their incidents.
package aiagents

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const (
	gatewaySetting      = "gateway"
	modeBuiltin         = "builtin"
	modeExternal        = "external"
	reconcileEvery      = 5 * time.Minute
	keyRetryInterval    = 10 * time.Second
	eventWriteTimeout   = 10 * time.Second
	auditEventDetailMax = 1000
)

// Grafana is what the service needs from PMM's Grafana: who calls, and tokens for agents' telemetry.
type Grafana interface {
	IsCurrentUserAdmin(ctx context.Context, authHeaders http.Header) (bool, error)
	GetCurrentUserLogin(ctx context.Context, authHeaders http.Header) (string, error)
	CreateViewerToken(ctx context.Context, accountName string, authHeaders http.Header) (string, error)
	DeleteServiceAccountByName(ctx context.Context, accountName string, authHeaders http.Header) error
}

// DBExecutor runs what governance does inside the monitored databases: agents' database roles, approved statements.
// Until one is set, those enforcement points report "n/a".
type DBExecutor interface {
	// SetRoleLogin allows or refuses logins of an agent's role and ends its sessions when refusing.
	SetRoleLogin(ctx context.Context, role string, login bool) (string, error)
	// RoleLogins reports, per role, whether it may log in.
	RoleLogins(ctx context.Context, roles []string) (map[string]bool, error)
	// ExecuteApproval runs an approved tool call and returns what it did.
	ExecuteApproval(ctx context.Context, ap *models.AIAgentApproval) (string, error)
}

// Params configures the service.
type Params struct {
	DB      *reform.DB
	Grafana Grafana
	// OTel and QAN are ClickHouse pools of the otel and pmm databases.
	OTel *sql.DB
	QAN  *sql.DB
	// BuiltinGatewayURL reaches the LiteLLM that ships with PMM; BuiltinGatewayKey, when set, overrides the master key
	// PMM generates for it.
	BuiltinGatewayURL string
	BuiltinGatewayKey string
	// Supervisor runs the built-in gateway, which keeps its data in a schema of pmm-managed's database.
	Supervisor Supervisor
	Postgres   models.SetupDBParams
}

// GatewaySettings is the stored gateway mode; MasterKey is encrypted.
type GatewaySettings struct {
	Mode      string  `json:"mode"`
	URL       string  `json:"url,omitempty"`
	MasterKey string  `json:"master_key,omitempty"`
	PublicURL string  `json:"public_url,omitempty"`
	ChangedAt float64 `json:"changed_at,omitempty"`
}

// Service is the AI agent governance of PMM.
type Service struct {
	db      *reform.DB
	grafana Grafana
	otel    *sql.DB
	qan     *sql.DB
	gw      *Gateway
	builtin struct{ url, key string }
	l       *logrus.Entry

	runner        *builtinRunner
	pg            models.SetupDBParams
	builtinDir    string
	builtinRunDir string
	// leader is set while Run runs: only the leader runs the built-in gateway.
	leader atomic.Bool
	// changeMu serializes gateway changes with the reconciliation of the built-in gateway.
	changeMu sync.Mutex

	mu             sync.RWMutex
	executor       DBExecutor
	settings       GatewaySettings
	builtinEnabled bool
	builtinSecrets builtinSecrets
	ev             *evalState
}

// New returns the service; Run starts its background work.
func New(p Params) *Service {
	s := &Service{
		db:      p.DB,
		grafana: p.Grafana,
		otel:    p.OTel,
		qan:     p.QAN,
		gw:      NewGateway(p.BuiltinGatewayURL, p.BuiltinGatewayKey),
		l:       logrus.WithField("component", "ai-agents"),
		ev:      newEvalState(),
	}
	s.builtin.url = strings.TrimRight(p.BuiltinGatewayURL, "/")
	s.builtin.key = p.BuiltinGatewayKey
	s.settings = GatewaySettings{Mode: modeBuiltin}
	s.pg = p.Postgres
	s.builtinDir, s.builtinRunDir = defaultBuiltinDir, defaultBuiltinRunDir
	s.runner = &builtinRunner{sup: p.Supervisor, prepare: s.prepareBuiltin, ready: s.waitBuiltinReady}
	return s
}

// SetDBExecutor sets what runs governance actions inside the monitored databases.
func (s *Service) SetDBExecutor(e DBExecutor) {
	s.mu.Lock()
	s.executor = e
	s.mu.Unlock()
}

func (s *Service) dbExecutor() DBExecutor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.executor
}

// Run loads the gateway mode, runs the built-in gateway when it is on and keeps every agent's gateway key in place
// until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.leader.Store(true)
	defer func() {
		s.leader.Store(false)
		s.stopBuiltin(context.WithoutCancel(ctx))
	}()
	if err := s.loadGateway(ctx); err != nil {
		s.l.Warnf("Failed to load the gateway mode: %v.", err)
	}
	if err := s.LoadPlatforms(ctx); err != nil {
		s.l.Warnf("Failed to load the agent platforms: %v.", err)
	}
	s.runEvals(ctx)
	builtin := time.NewTimer(0)
	defer builtin.Stop()
	keys := time.NewTimer(0)
	defer keys.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-builtin.C:
			s.reconcileBuiltin(ctx)
			builtin.Reset(builtinCheckEvery)
		case <-keys.C:
			next := reconcileEvery
			if !s.ensureAllKeys(ctx) {
				next = keyRetryInterval
			}
			keys.Reset(next)
		}
	}
}

func (s *Service) loadGateway(ctx context.Context) error {
	var gs GatewaySettings
	ok, err := models.GetAIAgentSetting(s.db.Querier, gatewaySetting, &gs)
	if err != nil {
		return err
	}
	if !ok || gs.Mode == "" {
		gs = GatewaySettings{Mode: modeBuiltin}
	}
	err = s.loadBuiltin()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = gs
	s.mu.Unlock()
	url, key := s.activeGateway()
	s.gw.Reconfigure(url, key, nil)
	if gs.Mode == modeExternal {
		s.gw.Reconfigure(url, key, s.gw.MCPServers(ctx))
	}
	return nil
}

// activeGateway returns the admin URL and key of the gateway PMM governs.
func (s *Service) activeGateway() (string, string) {
	s.mu.RLock()
	gs := s.settings
	s.mu.RUnlock()
	if gs.Mode == modeExternal && gs.URL != "" {
		return gs.URL, models.DecryptAIAgentSecret("gateway.master_key", gs.MasterKey)
	}
	return s.builtin.url, s.builtinKey()
}

// AgentURLs returns where agents send model and MCP calls: inside PMM's network, and from outside it.
func (s *Service) AgentURLs() (internal, public string) {
	s.mu.RLock()
	gs := s.settings
	s.mu.RUnlock()
	if gs.Mode == modeExternal && gs.URL != "" {
		if gs.PublicURL != "" {
			return gs.URL, gs.PublicURL
		}
		return gs.URL, gs.URL
	}
	return s.builtin.url, s.pmmURL() + "/llm"
}

// pmmURL is PMM's public address, or a placeholder when it is not set in Settings.
func (s *Service) pmmURL() string {
	settings, err := models.GetSettings(s.db.Querier)
	if err != nil {
		return "https://<pmm-server>"
	}
	if origin := models.NormalizePMMPublicAddressOrigin(settings.PMMPublicAddress); origin != "" {
		return origin
	}
	return "https://<pmm-server>"
}

// ensureKey returns the agent's working gateway key, creating and storing one when needed.
func (s *Service) ensureKey(ctx context.Context, name string) (string, error) {
	a, err := models.FindAIAgent(s.db.Querier, name)
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", fmt.Errorf("no AI agent %q", name)
	}
	key, created, err := s.gw.EnsureKey(ctx, a)
	if err != nil {
		return "", err
	}
	if created {
		if err := models.SetAIAgentLLMKey(s.db.Querier, name, key); err != nil {
			return "", err
		}
		s.l.Infof("Gateway key ready for %s.", name)
	}
	return key, nil
}

// ensureAllKeys reports whether every agent has a working key.
func (s *Service) ensureAllKeys(ctx context.Context) bool {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		s.l.Warnf("Failed to list AI agents: %v.", err)
		return false
	}
	ok := true
	for _, a := range agents {
		if _, err := s.ensureKey(ctx, a.Name); err != nil {
			s.l.Debugf("Gateway not ready for %s: %v.", a.Name, err)
			ok = false
		}
	}
	return ok
}

// audit appends to the audit log; detail is a string or anything JSON can encode.
func (s *Service) audit(actor, agent, action, tool, result string, detail any) {
	d, ok := detail.(string)
	if !ok && detail != nil {
		b, _ := json.Marshal(detail)
		d = string(b)
	}
	e := &models.AIAgentAudit{Actor: actor, Agent: agent, Action: action, Tool: tool, Result: result, Detail: d}
	if err := models.InsertAIAgentAudit(s.db.Querier, e); err != nil {
		s.l.Warnf("Failed to write the audit log: %v.", err)
	}
	body := actor + " " + action
	if tool != "" {
		body += " " + tool
	}
	if len(d) > auditEventDetailMax {
		d = d[:auditEventDetailMax]
	}
	s.event("agent.audit", body+" for "+agent+": "+result, map[string]string{
		"agent": agent, "action": action, "tool": tool, "result": result, "actor": actor, "detail": d,
	})
}

// event writes a telemetry event without holding up the request that caused it.
func (s *Service) event(name, body string, attrs map[string]string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), eventWriteTimeout)
		defer cancel()
		s.emitEvent(ctx, name, body, attrs)
	}()
}

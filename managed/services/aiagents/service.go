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
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const (
	gatewaySetting      = "gateway"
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
	// GatewayURL and GatewayKey are the admin URL and key of the customer's LLM gateway until an admin sets them in
	// Settings.
	GatewayURL string
	GatewayKey string
	// Collector regenerates the OTEL collector's config, which carries the content policy.
	Collector Collector
}

// Collector is the part of supervisord that rewrites the OTEL collector's config and restarts it.
type Collector interface {
	UpdateConfiguration(settings *models.Settings) error
}

// GatewaySettings is the stored gateway; MasterKey is encrypted.
type GatewaySettings struct {
	URL       string  `json:"url,omitempty"`
	MasterKey string  `json:"master_key,omitempty"`
	PublicURL string  `json:"public_url,omitempty"`
	ChangedAt float64 `json:"changed_at,omitempty"`
	// OutageBypass tells agents that read it, such as the runner setup, they may skip a gateway that does not answer.
	OutageBypass bool `json:"outage_bypass,omitempty"`
}

// Service is the AI agent governance of PMM.
type Service struct {
	db        *reform.DB
	grafana   Grafana
	otel      *sql.DB
	qan       *sql.DB
	gw        *Gateway
	env       struct{ url, key string }
	collector Collector
	webhook   *webhookExporter
	l         *logrus.Entry

	// changeMu serializes changes of the gateway and of the settings.
	changeMu sync.Mutex

	mu       sync.RWMutex
	executor DBExecutor
	settings GatewaySettings
	ev       *evalState
	// exportCache holds the export settings with the token decrypted; nil until read.
	exportCache *ExportSettings
	// money is each governed agent's gateway budget and spend, as refreshMoney last read them.
	money map[string]agentMoney
}

// New returns the service; Run starts its background work.
func New(p Params) *Service {
	s := &Service{
		db:        p.DB,
		grafana:   p.Grafana,
		otel:      p.OTel,
		qan:       p.QAN,
		gw:        NewGateway(p.GatewayURL, p.GatewayKey),
		collector: p.Collector,
		l:         logrus.WithField("component", "ai-agents"),
		ev:        newEvalState(),
	}
	s.env.url = strings.TrimRight(p.GatewayURL, "/")
	s.env.key = p.GatewayKey
	s.webhook = newWebhookExporter(s.l, s.exportSettings)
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

// Run loads the gateway, keeps every agent's gateway key in place and refreshes the budget gauges until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if err := s.loadGateway(ctx); err != nil {
		s.l.Warnf("Failed to load the gateway: %v.", err)
	}
	if err := s.LoadPlatforms(ctx); err != nil {
		s.l.Warnf("Failed to load the agent platforms: %v.", err)
	}
	s.runEvals(ctx)
	money := time.NewTimer(0)
	defer money.Stop()
	keys := time.NewTimer(0)
	defer keys.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-money.C:
			s.refreshMoney(ctx)
			money.Reset(moneyEvery)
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
	if !ok {
		gs = GatewaySettings{}
	}
	s.mu.Lock()
	s.settings = gs
	s.mu.Unlock()
	url, key := s.activeGateway()
	s.gw.Reconfigure(url, key, nil)
	if url != "" {
		s.gw.Reconfigure(url, key, s.gw.MCPServers(ctx))
	}
	return nil
}

// activeGateway returns the admin URL and key of the customer's gateway: the stored ones, else the environment's.
func (s *Service) activeGateway() (string, string) {
	s.mu.RLock()
	gs := s.settings
	s.mu.RUnlock()
	if gs.URL != "" {
		return gs.URL, models.DecryptAIAgentSecret("gateway.master_key", gs.MasterKey)
	}
	return s.env.url, s.env.key
}

// AgentURLs returns where agents send model and MCP calls: inside PMM's network, and from outside it.
func (s *Service) AgentURLs() (internal, public string) {
	s.mu.RLock()
	public = s.settings.PublicURL
	s.mu.RUnlock()
	internal, _ = s.activeGateway()
	if public == "" {
		public = internal
	}
	return internal, public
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
	s.webhook.send(exportAudit, auditRecord(e))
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

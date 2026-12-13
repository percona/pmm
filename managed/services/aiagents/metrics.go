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
	"time"

	prom "github.com/prometheus/client_golang/prometheus"

	"github.com/percona/pmm/managed/models"
)

var (
	budgetDesc = prom.NewDesc("ai_agent_budget_usd", "Most the AI agent's key may spend at the LLM gateway, in USD.",
		[]string{"agent"}, nil)
	spendDesc = prom.NewDesc("ai_agent_spend_usd", "What the AI agent's key spent at the LLM gateway over its lifetime, in USD.",
		[]string{"agent"}, nil)
)

// agentMoney is an agent's gateway budget and spend; nil is unknown or none.
type agentMoney struct {
	budget, spend *float64
}

// agentMoneyOf keeps the governed agents, those that use a door: their key spent at the gateway, it called the gateway
// in the window, or they have a database role.
func agentMoneyOf(agents []*models.AIAgent, spends map[string]*float64, window map[string]*agentTelemetry) map[string]agentMoney {
	res := map[string]agentMoney{}
	for _, a := range agents {
		spend := spends[a.Name]
		t := window[a.Name]
		gateway := (spend != nil && *spend > 0) || (t != nil && t.GatewayCalls > 0)
		if !gateway && a.Info.DBRole == "" {
			continue
		}
		m := agentMoney{spend: spend}
		if a.LLMKey != "" && a.MaxBudget > 0 {
			m.budget = new(a.MaxBudget)
		}
		res[a.Name] = m
	}
	return res
}

const (
	moneyEvery = 60 * time.Second
	// How far back gateway calls make an agent with no spend yet governed.
	moneyWindow = 15 * time.Minute
)

// refreshMoney reads every agent's spend from the gateway for the gauges; the leader runs it every moneyEvery.
func (s *Service) refreshMoney(ctx context.Context) {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		s.l.Warnf("Budget gauges not refreshed: %v.", err)
		return
	}
	now := time.Now()
	window, err := s.telemetry(ctx, now.Add(-moneyWindow), now)
	if err != nil {
		s.l.Debugf("Budget gauges without recent gateway calls: %v.", err)
	}
	s.setMoney(agentMoneyOf(agents, s.spends(ctx, agents), window))
}

func (s *Service) setMoney(m map[string]agentMoney) {
	s.mu.Lock()
	s.money = m
	s.mu.Unlock()
}

// Describe implements prom.Collector.
func (s *Service) Describe(ch chan<- *prom.Desc) {
	ch <- budgetDesc
	ch <- spendDesc
}

// Collect implements prom.Collector with what refreshMoney last read from the gateway, so a scrape never calls it.
func (s *Service) Collect(ch chan<- prom.Metric) {
	s.mu.RLock()
	money := s.money
	s.mu.RUnlock()
	for agent, m := range money {
		if m.budget != nil {
			ch <- prom.MustNewConstMetric(budgetDesc, prom.GaugeValue, *m.budget, agent)
		}
		if m.spend != nil {
			ch <- prom.MustNewConstMetric(spendDesc, prom.GaugeValue, *m.spend, agent)
		}
	}
}

var _ prom.Collector = (*Service)(nil)

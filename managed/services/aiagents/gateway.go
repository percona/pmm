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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	defaultRPMLimit    = 12
	defaultMaxParallel = 2
	// A person's coding sessions run subagents side by side, far above what one scripted agent needs.
	memberRPMLimit    = 120
	memberMaxParallel = 10
)

// GatewayError is a failed call to the LLM gateway's admin API.
type GatewayError struct {
	Msg         string
	Unreachable bool
	Status      int
}

func (e *GatewayError) Error() string { return e.Msg }

// Gateway talks to the admin API of the customer's LiteLLM proxy.
type Gateway struct {
	mu        sync.RWMutex
	baseURL   string
	masterKey string
	// mcpKnown is the set of MCP servers the gateway has; nil means "all", until PMM has asked the gateway.
	mcpKnown map[string]bool
	client   *http.Client
}

// NewGateway returns a client for the LiteLLM admin API at baseURL.
func NewGateway(baseURL, masterKey string) *Gateway {
	g := &Gateway{client: &http.Client{Timeout: 10 * time.Second}}
	g.Reconfigure(baseURL, masterKey, nil)
	return g
}

// Reconfigure points the client at another gateway.
func (g *Gateway) Reconfigure(baseURL, masterKey string, mcpKnown map[string]bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.baseURL = strings.TrimRight(baseURL, "/")
	g.masterKey = masterKey
	g.mcpKnown = mcpKnown
}

// URL is the admin URL of the gateway.
func (g *Gateway) URL() string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.baseURL
}

func (g *Gateway) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	g.mu.RLock()
	base, key := g.baseURL, g.masterKey
	g.mu.RUnlock()

	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	u := base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return &GatewayError{Msg: fmt.Sprintf("LiteLLM unreachable at %s%s: %v", base, path, err), Unreachable: true}
	}
	defer resp.Body.Close() //nolint:errcheck
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return &GatewayError{
			Msg:    fmt.Sprintf("LiteLLM %s %s -> HTTP %d: %.300s", method, path, resp.StatusCode, b),
			Status: resp.StatusCode,
		}
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

// GatewayModels is what the gateway offers: models it names in its config, and providers it forwards any model to.
type GatewayModels struct {
	Served    []string
	Providers []string
}

// All lists the served models and the providers as <provider>/*, the form an agent's allowed model takes.
func (m GatewayModels) All() []string {
	return append(append([]string{}, m.Served...), m.Providers...)
}

// Models reads what the gateway offers; it also proves the gateway is reachable and accepts the key.
func (g *Gateway) Models(ctx context.Context) (GatewayModels, error) {
	var info struct {
		Data []struct {
			ModelName string `json:"model_name"`
			ModelInfo struct {
				ID       string `json:"id"`
				Provider string `json:"litellm_provider"`
			} `json:"model_info"`
		} `json:"data"`
	}
	if err := g.call(ctx, http.MethodGet, "/model/info", nil, nil, &info); err != nil {
		return GatewayModels{}, err
	}
	// LiteLLM expands a wildcard route such as anthropic/* into every catalog model of that provider, all with the
	// route's id: those are one route, not models the gateway names itself.
	names := make(map[string][]string)
	provider := make(map[string]string)
	var order []string
	for _, m := range info.Data {
		if m.ModelName == "" {
			continue
		}
		id := m.ModelInfo.ID
		if id == "" {
			id = "name:" + m.ModelName
		}
		if _, ok := names[id]; !ok {
			order = append(order, id)
			provider[id] = m.ModelInfo.Provider
		}
		names[id] = append(names[id], m.ModelName)
	}
	served, providers := map[string]bool{}, map[string]bool{}
	for _, id := range order {
		ns := names[id]
		if len(ns) == 1 {
			served[ns[0]] = true
			continue
		}
		p, _, ok := strings.Cut(ns[0], "/")
		if !ok || p == "" {
			p = provider[id]
		}
		providers[p+"/*"] = true
	}
	return GatewayModels{Served: sortedKeys(served), Providers: sortedKeys(providers)}, nil
}

// ModelRoutes returns, per model name, where the gateway sends it ("<provider model> at <api base>").
func (g *Gateway) ModelRoutes(ctx context.Context) (map[string]string, error) {
	var info struct {
		Data []struct {
			ModelName     string `json:"model_name"`
			LitellmParams struct {
				Model   string `json:"model"`
				APIBase string `json:"api_base"`
			} `json:"litellm_params"`
		} `json:"data"`
	}
	if err := g.call(ctx, http.MethodGet, "/model/info", nil, nil, &info); err != nil {
		return nil, err
	}
	res := make(map[string]string, len(info.Data))
	for _, m := range info.Data {
		base := m.LitellmParams.APIBase
		if base == "" {
			base = "provider default"
		}
		res[m.ModelName] = m.LitellmParams.Model + " at " + base
	}
	return res, nil
}

// MCPServers returns the MCP servers registered on the gateway; an error reads as none.
func (g *Gateway) MCPServers(ctx context.Context) map[string]bool {
	var raw json.RawMessage
	if err := g.call(ctx, http.MethodGet, "/v1/mcp/server", nil, nil, &raw); err != nil {
		return map[string]bool{}
	}
	var items []map[string]any
	if json.Unmarshal(raw, &items) != nil {
		var wrapped struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(raw, &wrapped)
		items = wrapped.Data
	}
	res := make(map[string]bool)
	for _, s := range items {
		for _, k := range []string{"alias", "server_name"} {
			if v, _ := s[k].(string); v != "" {
				res[v] = true
				break
			}
		}
	}
	return res
}

func keyOf(a *models.AIAgent) (string, error) {
	if a.LLMKey == "" {
		return "", &GatewayError{Msg: "no LiteLLM key for " + a.Name + " yet"}
	}
	return a.LLMKey, nil
}

// Block refuses every call made with the agent's key.
func (g *Gateway) Block(ctx context.Context, a *models.AIAgent) error {
	k, err := keyOf(a)
	if err != nil {
		return err
	}
	return g.BlockKey(ctx, k)
}

// Unblock accepts the agent's key again.
func (g *Gateway) Unblock(ctx context.Context, a *models.AIAgent) error {
	k, err := keyOf(a)
	if err != nil {
		return err
	}
	return g.UnblockKey(ctx, k)
}

// BlockKey refuses every call made with the key.
func (g *Gateway) BlockKey(ctx context.Context, key string) error {
	return g.call(ctx, http.MethodPost, "/key/block", nil, map[string]any{"key": key}, nil)
}

// UnblockKey accepts the key again.
func (g *Gateway) UnblockKey(ctx context.Context, key string) error {
	return g.call(ctx, http.MethodPost, "/key/unblock", nil, map[string]any{"key": key}, nil)
}

// MemberAlias is the gateway key alias of a person who works through an agent.
func MemberAlias(agent, email string) string {
	return agent + ":" + email
}

// EnsureMemberKey returns a working key for a person who works through the agent, with the agent's policy, creating
// one when key is empty or the gateway lost it. The key is blocked when blocked is true and unblocked otherwise.
func (g *Gateway) EnsureMemberKey(ctx context.Context, a *models.AIAgent, email, key string, blocked bool) (string, bool, error) {
	created := false
	err := errors.New("no key yet")
	if key != "" {
		err = g.call(ctx, http.MethodGet, "/key/info", url.Values{"key": {key}}, nil, nil)
		if err == nil {
			body := g.memberPolicy(a)
			body["key"] = key
			err = g.call(ctx, http.MethodPost, "/key/update", nil, body, nil)
		}
		var ge *GatewayError
		if errors.As(err, &ge) && ge.Unreachable {
			return "", false, err
		}
	}
	if err != nil {
		alias := MemberAlias(a.Name, email)
		body := g.memberPolicy(a)
		body["key_alias"] = alias
		body["user_id"] = email
		body["metadata"] = map[string]any{"agent": a.Name, "person": email}
		var res struct {
			Key string `json:"key"`
		}
		err = g.call(ctx, http.MethodPost, "/key/generate", nil, body, &res)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "alias") {
			if err = g.call(ctx, http.MethodPost, "/key/delete", nil, map[string]any{"key_aliases": []string{alias}}, nil); err != nil {
				return "", false, err
			}
			err = g.call(ctx, http.MethodPost, "/key/generate", nil, body, &res)
		}
		if err != nil {
			return "", false, err
		}
		key, created = res.Key, true
	}
	if blocked {
		err = g.BlockKey(ctx, key)
	} else {
		err = g.UnblockKey(ctx, key)
	}
	return key, created, err
}

// DeleteMemberKeys deletes the keys of people who work through the agent.
func (g *Gateway) DeleteMemberKeys(ctx context.Context, agent string, emails []string) error {
	if len(emails) == 0 {
		return nil
	}
	aliases := make([]string, 0, len(emails))
	for _, e := range emails {
		aliases = append(aliases, MemberAlias(agent, e))
	}
	return g.call(ctx, http.MethodPost, "/key/delete", nil, map[string]any{"key_aliases": aliases}, nil)
}

// SetBudget sets the most the agent's key may spend, in USD at the gateway's prices.
func (g *Gateway) SetBudget(ctx context.Context, a *models.AIAgent, usd float64) error {
	k, err := keyOf(a)
	if err != nil {
		return err
	}
	return g.call(ctx, http.MethodPost, "/key/update", nil, map[string]any{"key": k, "max_budget": usd}, nil)
}

// Spend returns what the agent's key spent, or nil when the gateway does not say.
func (g *Gateway) Spend(ctx context.Context, a *models.AIAgent) *float64 {
	k, err := keyOf(a)
	if err != nil {
		return nil
	}
	var info struct {
		Info struct {
			Spend *float64 `json:"spend"`
		} `json:"info"`
	}
	if err := g.call(ctx, http.MethodGet, "/key/info", url.Values{"key": {k}}, nil, &info); err != nil {
		return nil
	}
	return info.Info.Spend
}

// AgentModels is the set of model names an agent's key may use: its model and every "model:" it depends on.
func AgentModels(info models.AIAgentInfo) []string {
	seen := map[string]bool{}
	var res []string
	add := func(m string) {
		if m != "" && !seen[m] {
			seen[m] = true
			res = append(res, m)
		}
	}
	add(info.Model)
	for _, d := range info.Depends {
		if m, ok := strings.CutPrefix(d, "model:"); ok {
			add(m)
		}
	}
	return res
}

// Grants returns the MCP grants of the agent that the gateway can honour: a grant on a server it lacks fails the key.
func (g *Gateway) Grants(info models.AIAgentInfo) map[string][]string {
	g.mu.RLock()
	known := g.mcpKnown
	g.mu.RUnlock()
	res := make(map[string][]string)
	for server, tools := range info.MCPGrants {
		if known == nil || known[server] {
			res[server] = tools
		}
	}
	return res
}

func (g *Gateway) policy(a *models.AIAgent) map[string]any {
	grants := g.Grants(a.Info)
	servers := make([]string, 0, len(grants))
	for s := range grants {
		servers = append(servers, s)
	}
	sort.Strings(servers)
	if len(servers) == 0 {
		// LiteLLM reads an empty list as "every server"
		servers = []string{"no-mcp-servers"}
	}
	rpm := a.Info.RPMLimit
	if rpm == 0 {
		rpm = defaultRPMLimit
	}
	return map[string]any{
		"models":                AgentModels(a.Info),
		"rpm_limit":             rpm,
		"max_parallel_requests": defaultMaxParallel,
		"object_permission":     map[string]any{"mcp_servers": servers, "mcp_tool_permissions": grants},
	}
}

// memberPolicy is the agent's policy for one person's key, with limits for one person when the agent sets none.
func (g *Gateway) memberPolicy(a *models.AIAgent) map[string]any {
	p := g.policy(a)
	if a.Info.RPMLimit == 0 {
		p["rpm_limit"] = memberRPMLimit
	}
	p["max_parallel_requests"] = memberMaxParallel
	return p
}

// SyncPolicy applies the agent's models, limits and MCP grants to its key.
func (g *Gateway) SyncPolicy(ctx context.Context, a *models.AIAgent) error {
	k, err := keyOf(a)
	if err != nil {
		return err
	}
	body := g.policy(a)
	body["key"] = k
	return g.call(ctx, http.MethodPost, "/key/update", nil, body, nil)
}

// DeleteKey deletes the agent's key on the gateway.
func (g *Gateway) DeleteKey(ctx context.Context, agent string) error {
	return g.call(ctx, http.MethodPost, "/key/delete", nil, map[string]any{"key_aliases": []string{agent}}, nil)
}

func (g *Gateway) generate(ctx context.Context, a *models.AIAgent) (string, error) {
	body := g.policy(a)
	body["key_alias"] = a.Name
	body["max_budget"] = a.MaxBudget
	body["metadata"] = map[string]any{"agent": a.Name}
	var res struct {
		Key string `json:"key"`
	}
	if err := g.call(ctx, http.MethodPost, "/key/generate", nil, body, &res); err != nil {
		return "", err
	}
	return res.Key, nil
}

// EnsureKey returns a working key for the agent with its current policy, creating one when it has none.
// It does not store the key: the caller does, so this file has no database access.
func (g *Gateway) EnsureKey(ctx context.Context, a *models.AIAgent) (key string, created bool, err error) {
	if a.LLMKey != "" {
		err = g.call(ctx, http.MethodGet, "/key/info", url.Values{"key": {a.LLMKey}}, nil, nil)
		if err == nil {
			err = g.SyncPolicy(ctx, a)
		}
		if err == nil {
			return a.LLMKey, false, nil
		}
		var ge *GatewayError
		if errors.As(err, &ge) && ge.Unreachable {
			return "", false, err
		}
	}
	key, err = g.generate(ctx, a)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "alias") {
		// a key with this alias exists, and PMM lost its secret: replace it
		if err = g.DeleteKey(ctx, a.Name); err != nil {
			return "", false, err
		}
		key, err = g.generate(ctx, a)
	}
	if err != nil {
		return "", false, err
	}
	if a.Blocked {
		withKey := *a
		withKey.LLMKey = key
		if err = g.Block(ctx, &withKey); err != nil {
			return "", false, err
		}
	}
	return key, true, nil
}

// KnownMCPServers lists the MCP servers the gateway has, or nil when PMM has not asked it yet.
func (g *Gateway) KnownMCPServers() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.mcpKnown == nil {
		return nil
	}
	res := make([]string, 0, len(g.mcpKnown))
	for s := range g.mcpKnown {
		res = append(res, s)
	}
	sort.Strings(res)
	return res
}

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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	alertsSetting = "alerts"
	exportSetting = "export"

	errorDetailMax = 300

	exportFormatJSON      = "json"
	exportFormatSplunkHEC = "splunk_hec"
)

// AlertSettings are the thresholds of the alert rules.
type AlertSettings struct {
	BudgetPercent    float64 `json:"budget_percent"`
	ErrorRatePercent float64 `json:"error_rate_percent"`
	MinRuns          int     `json:"min_runs"`
	WindowMinutes    int     `json:"window_minutes"`
	NewAgents        bool    `json:"new_agents"`
	BlockedCalls     bool    `json:"blocked_calls"`
}

func defaultAlertSettings() AlertSettings {
	return AlertSettings{BudgetPercent: 80, ErrorRatePercent: 20, MinRuns: 5, WindowMinutes: 15, NewAgents: true, BlockedCalls: true} //nolint:mnd
}

func (a AlertSettings) validate() error {
	switch {
	case a.BudgetPercent <= 0 || a.BudgetPercent > 1000:
		return errors.New("alerts.budget_percent must be between 0 and 1000")
	case a.ErrorRatePercent <= 0 || a.ErrorRatePercent > 100:
		return errors.New("alerts.error_rate_percent must be between 0 and 100")
	case a.MinRuns < 1:
		return errors.New("alerts.min_runs must be at least 1")
	case a.WindowMinutes < 1 || a.WindowMinutes > 24*60:
		return errors.New("alerts.window_minutes must be between 1 and 1440")
	}
	return nil
}

// ExportEvents chooses what the webhook receives.
type ExportEvents struct {
	Audit  bool `json:"audit"`
	Alerts bool `json:"alerts"`
}

// ExportSettings is where audit events and alerts are sent; Token is encrypted when stored.
type ExportSettings struct {
	WebhookURL string       `json:"webhook_url"`
	Format     string       `json:"format"`
	Token      string       `json:"token,omitempty"`
	Events     ExportEvents `json:"events"`
}

func defaultExportSettings() ExportSettings {
	return ExportSettings{Format: exportFormatJSON, Events: ExportEvents{Audit: true, Alerts: true}}
}

// alertSettings returns the stored alert settings, or the defaults.
func (s *Service) alertSettings() AlertSettings {
	a := defaultAlertSettings()
	_, err := models.GetAIAgentSetting(s.db.Querier, alertsSetting, &a)
	if err != nil {
		s.l.Warnf("Failed to read the alert settings: %v.", err)
		return defaultAlertSettings()
	}
	return a
}

// exportSettings returns the export settings with the token decrypted; they are cached until a change.
func (s *Service) exportSettings() ExportSettings {
	s.mu.RLock()
	cached := s.exportCache
	s.mu.RUnlock()
	if cached != nil {
		return *cached
	}
	e := defaultExportSettings()
	_, err := models.GetAIAgentSetting(s.db.Querier, exportSetting, &e)
	if err != nil {
		s.l.Warnf("Failed to read the export settings: %v.", err)
		return ExportSettings{}
	}
	e.Token = models.DecryptAIAgentSecret("export.token", e.Token)
	s.mu.Lock()
	s.exportCache = &e
	s.mu.Unlock()
	return e
}

func (s *Service) storeExportSettings(e ExportSettings) error {
	stored := e
	enc, err := models.EncryptAIAgentSecret("export.token", e.Token)
	if err != nil {
		return err
	}
	stored.Token = enc
	err = models.SetAIAgentSetting(s.db.Querier, exportSetting, stored)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.exportCache = &e
	s.mu.Unlock()
	return nil
}

func validHTTPURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

func validateMaskingRules(rules []models.AIMaskingRule) error {
	for i, r := range rules {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("content.masking_rules[%d]: name is required", i)
		}
		if r.Pattern == "" {
			return fmt.Errorf("content.masking_rules[%d] (%s): pattern is required", i, r.Name)
		}
		_, err := regexp.Compile(r.Pattern)
		if err != nil {
			return fmt.Errorf("content.masking_rules[%d] (%s): %w", i, r.Name, err)
		}
	}
	return nil
}

// gatewaySection is the gateway part of the settings: the customer's LiteLLM, never PMM's.
func (s *Service) gatewaySection(ctx context.Context) map[string]any {
	s.mu.RLock()
	gs := s.settings
	s.mu.RUnlock()
	url, key := s.activeGateway()
	source := "settings"
	switch {
	case gs.URL == "" && url != "":
		source = "environment"
	case url == "":
		source = "none"
	}
	internal, public := s.AgentURLs()
	view := map[string]any{
		"kind": "litellm", "url": url, "public_url": gs.PublicURL, "admin_key_set": key != "", "source": source,
		"agent_urls": map[string]string{"internal": internal, "public": public}, "needed_models": s.neededModels(),
		"changed_at": nil,
	}
	if gs.ChangedAt > 0 {
		view["changed_at"] = rfc3339(unixTime(gs.ChangedAt))
	}
	status := map[string]any{"reachable": false, "models": []string{}, "error": nil}
	if url == "" {
		status["error"] = "no gateway: set its URL and admin key"
	} else {
		ms, err := s.gw.Models(ctx)
		if err == nil {
			status["reachable"], status["models"] = true, nonNilStrings(ms)
		} else {
			status["error"] = truncate(err.Error(), errorDetailMax)
		}
	}
	view["status"] = status
	return view
}

func (s *Service) neededModels() []string {
	agents, _ := models.ListAIAgents(s.db.Querier)
	seen := map[string]bool{}
	res := []string{}
	for _, a := range agents {
		if m := a.Info.Model; m != "" && !seen[m] {
			seen[m] = true
			res = append(res, m)
		}
	}
	sort.Strings(res)
	return res
}

func (s *Service) databaseSection() (map[string]any, error) {
	a, err := GetDBAccess(s.db.Querier)
	if err != nil {
		return nil, err
	}
	admin := map[string]string{}
	for svc, c := range a.Admin {
		admin[svc] = c.Username
	}
	roles := []string{}
	for role := range a.AgentPasswords {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	return map[string]any{"admin": admin, "agent_roles": roles, "approval_tables": nonNilStrings(a.ApprovalTables)}, nil
}

// getDBAccess is the database section of the settings: which credentials governance has, never the passwords.
func (s *Service) getDBAccess(w http.ResponseWriter, _ *http.Request, _ []string) {
	v, err := s.databaseSection()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// setDBAccess changes the database section of the settings.
func (s *Service) setDBAccess(w http.ResponseWriter, r *http.Request, _ []string) {
	var body dbAccessUpdate
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.changeMu.Lock()
	err = s.mergeDBAccess(s.actor(r), &body)
	s.changeMu.Unlock()
	if err != nil {
		writeErr(w, err)
		return
	}
	s.getDBAccess(w, r, nil)
}

// dbAccessUpdate changes the database access: an empty password removes that entry, and approval_tables, when given,
// replaces the list.
type dbAccessUpdate struct {
	Admin          map[string]DBCredential `json:"admin"`
	AgentPasswords map[string]string       `json:"agent_passwords"`
	ApprovalTables *[]string               `json:"approval_tables"`
}

var approvalTableRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*(\.[A-Za-z_][A-Za-z0-9_$]*)?$`)

// normalizeApprovalTables checks "schema.table" or "table" names and returns them lowercased, sorted and unique.
func normalizeApprovalTables(tables []string) ([]string, error) {
	res := []string{}
	for _, t := range tables {
		t = strings.ToLower(strings.TrimSpace(t))
		if !approvalTableRE.MatchString(t) {
			return nil, badRequest("database.approval_tables: " + strconv.Quote(t) + " is not a table name such as public.orders")
		}
		res = addUnique(res, t)
	}
	sort.Strings(res)
	return res, nil
}

func (s *Service) settingsView(ctx context.Context) (map[string]any, error) {
	content, err := models.GetAIContentPolicy(s.db.Querier)
	if err != nil {
		return nil, err
	}
	db, err := s.databaseSection()
	if err != nil {
		return nil, err
	}
	e := s.exportSettings()
	return map[string]any{
		"gateway": s.gatewaySection(ctx),
		"content": content,
		"alerts":  s.alertSettings(),
		"export": map[string]any{
			"webhook_url": e.WebhookURL, "format": e.Format, "token_set": e.Token != "", "events": e.Events,
		},
		"database": db,
	}, nil
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request, _ []string) {
	v, err := s.settingsView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// gatewayUpdate changes the gateway; nil fields stay as they are, and MasterKey is the old name of AdminKey.
type gatewayUpdate struct {
	URL       *string `json:"url"`
	AdminKey  *string `json:"admin_key"`
	MasterKey *string `json:"master_key"`
	PublicURL *string `json:"public_url"`
}

type exportUpdate struct {
	WebhookURL *string `json:"webhook_url"`
	Format     *string `json:"format"`
	Token      *string `json:"token"`
	Events     *struct {
		Audit  *bool `json:"audit"`
		Alerts *bool `json:"alerts"`
	} `json:"events"`
}

type settingsUpdate struct {
	Gateway  *gatewayUpdate  `json:"gateway"`
	Content  json.RawMessage `json:"content"`
	Alerts   json.RawMessage `json:"alerts"`
	Export   *exportUpdate   `json:"export"`
	Database *dbAccessUpdate `json:"database"`
}

// httpError is a failed change and the HTTP status that reports it.
type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

func badRequest(msg string) error {
	return &httpError{status: http.StatusBadRequest, msg: msg}
}

func writeErr(w http.ResponseWriter, err error) {
	if he, ok := errors.AsType[*httpError](err); ok {
		writeError(w, he.status, he.msg)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

// parsedSettings is a settings update checked and merged onto the stored settings, before anything is saved.
type parsedSettings struct {
	alerts     AlertSettings
	content    models.AIContentPolicy
	oldContent models.AIContentPolicy
	export     ExportSettings
}

func (s *Service) parseSettingsUpdate(body *settingsUpdate) (*parsedSettings, error) {
	p := &parsedSettings{alerts: s.alertSettings(), export: s.exportSettings()}
	if len(body.Alerts) > 0 {
		err := json.Unmarshal(body.Alerts, &p.alerts)
		if err != nil {
			return nil, badRequest("alerts: " + err.Error())
		}
		err = p.alerts.validate()
		if err != nil {
			return nil, badRequest(err.Error())
		}
	}
	var err error
	p.content, err = models.GetAIContentPolicy(s.db.Querier)
	if err != nil {
		return nil, err
	}
	p.oldContent = p.content
	if len(body.Content) > 0 {
		err = json.Unmarshal(body.Content, &p.content)
		if err != nil {
			return nil, badRequest("content: " + err.Error())
		}
		err = validateMaskingRules(p.content.MaskingRules)
		if err != nil {
			return nil, badRequest(err.Error())
		}
	}
	if body.Export != nil {
		p.export, err = applyExportUpdate(p.export, body.Export)
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// putSettings applies a partial update: only the sections in the body change, and inside a section only its fields
// in the body. Secrets are write-only: an empty admin_key or token keeps the stored one.
func (s *Service) putSettings(w http.ResponseWriter, r *http.Request, _ []string) {
	var body settingsUpdate
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	err = s.saveSettings(context.WithoutCancel(r.Context()), r, &body)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.getSettings(w, r, nil)
}

func (s *Service) saveSettings(ctx context.Context, r *http.Request, body *settingsUpdate) error {
	p, err := s.parseSettingsUpdate(body)
	if err != nil {
		return err
	}
	actor := s.actor(r)
	if body.Gateway != nil {
		err = s.changeGateway(ctx, r, actor, body.Gateway)
		if err != nil {
			return err
		}
	}
	if len(body.Alerts) > 0 {
		err = models.SetAIAgentSetting(s.db.Querier, alertsSetting, p.alerts)
		if err != nil {
			return err
		}
		s.audit(actor, "*", "settings.alerts", "", "ok", p.alerts) //nolint:contextcheck
	}
	if body.Export != nil {
		err = s.storeExportSettings(p.export)
		if err != nil {
			return err
		}
		s.audit(actor, "*", "settings.export", "", "ok", map[string]any{ //nolint:contextcheck
			"webhook_url": p.export.WebhookURL, "format": p.export.Format, "token_set": p.export.Token != "", "events": p.export.Events,
		})
	}
	if len(body.Content) > 0 {
		err = s.saveContentPolicy(actor, p.oldContent, p.content) //nolint:contextcheck
		if err != nil {
			return err
		}
	}
	if body.Database != nil {
		err = s.mergeDBAccess(actor, body.Database) //nolint:contextcheck
		if err != nil {
			return err
		}
	}
	return nil
}

// saveContentPolicy stores the policy and, when it changed, has the collector enforce it.
func (s *Service) saveContentPolicy(actor string, old, content models.AIContentPolicy) error {
	err := models.SetAIAgentSetting(s.db.Querier, models.AIContentPolicySetting, content)
	if err != nil {
		return err
	}
	result := "ok"
	detail := map[string]any{"store_content": content.StoreContent, "masking_rules": len(content.MaskingRules)}
	if !reflect.DeepEqual(old, content) {
		err = s.applyContentPolicy()
		if err != nil {
			result = "error"
			detail["error"] = truncate(err.Error(), errorDetailMax)
		}
	}
	s.audit(actor, "*", "settings.content", "", result, detail)
	return nil
}

// applyContentPolicy rewrites the OTEL collector's config, which carries the policy, and restarts the collector.
func (s *Service) applyContentPolicy() error {
	if s.collector == nil {
		return errors.New("the OTEL collector cannot be reconfigured from here")
	}
	settings, err := models.GetSettings(s.db.Querier)
	if err != nil {
		return err
	}
	return s.collector.UpdateConfiguration(settings)
}

func applyExportUpdate(e ExportSettings, u *exportUpdate) (ExportSettings, error) {
	if u.WebhookURL != nil {
		v := strings.TrimSpace(*u.WebhookURL)
		if v != "" && !validHTTPURL(v) {
			return e, badRequest("export.webhook_url must be an http or https URL")
		}
		e.WebhookURL = v
	}
	if u.Format != nil {
		if *u.Format != exportFormatJSON && *u.Format != exportFormatSplunkHEC {
			return e, badRequest("export.format must be json or splunk_hec")
		}
		e.Format = *u.Format
	}
	if u.Token != nil && *u.Token != "" {
		e.Token = *u.Token
	}
	if u.Events != nil {
		if u.Events.Audit != nil {
			e.Events.Audit = *u.Events.Audit
		}
		if u.Events.Alerts != nil {
			e.Events.Alerts = *u.Events.Alerts
		}
	}
	if e.Format == "" {
		e.Format = exportFormatJSON
	}
	return e, nil
}

// gatewayTarget is the gateway an update asks for.
type gatewayTarget struct {
	url, key, public string
}

// resolveGatewayUpdate merges an update onto the current gateway: a key left out stays when the URL stays.
func resolveGatewayUpdate(oldURL, oldKey, oldPublic string, u *gatewayUpdate) (gatewayTarget, error) {
	t := gatewayTarget{url: oldURL, public: oldPublic}
	if u.URL != nil {
		t.url = strings.TrimRight(strings.TrimSpace(*u.URL), "/")
	}
	for _, k := range []*string{u.AdminKey, u.MasterKey} {
		if k != nil && *k != "" {
			t.key = *k
		}
	}
	if t.key == "" && t.url == oldURL {
		t.key = oldKey
	}
	if u.PublicURL != nil {
		t.public = strings.TrimRight(strings.TrimSpace(*u.PublicURL), "/")
		if t.public != "" && !validHTTPURL(t.public) {
			return t, badRequest("gateway.public_url must be an http or https URL")
		}
	}
	if t.url != "" && (!validHTTPURL(t.url) || t.key == "") {
		return t, badRequest("the gateway needs its URL and its admin (master) key")
	}
	return t, nil
}

// dropAgentKeys deletes the agents' keys on the gateway PMM leaves, and forgets them.
func (s *Service) dropAgentKeys(ctx context.Context, oldURL string) error {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return err
	}
	for _, a := range agents {
		if oldURL != "" {
			err = s.gw.DeleteKey(ctx, a.Name)
			if err != nil {
				s.l.Warnf("Could not delete %s's key on the old gateway: %v.", a.Name, err)
			}
		}
		err = models.SetAIAgentLLMKey(s.db.Querier, a.Name, "")
		if err != nil {
			return err
		}
	}
	return nil
}

// moveAssistant points the PMM Assistant's models from the old gateway to the new one.
func (s *Service) moveAssistant(ctx context.Context, r *http.Request, oldURL, url string) []string {
	a, _ := models.FindAIAgent(s.db.Querier, "pmm-assistant")
	if a == nil {
		return nil
	}
	k, err := s.ensureKey(ctx, a.Name)
	var moved []string
	if err == nil {
		moved, err = repointAssistant(ctx, authHeaders(r), []string{oldURL}, url, k)
	}
	if err != nil {
		s.l.Warnf("Could not move the PMM Assistant's models: %v.", err)
	}
	return moved
}

// changeGateway points PMM at another gateway, or changes its key or public URL. A new URL or key is checked first;
// agents then get keys on the new gateway, and the old one keeps none, so only one gateway serves the agents.
func (s *Service) changeGateway(ctx context.Context, r *http.Request, actor string, u *gatewayUpdate) error {
	s.mu.RLock()
	oldPublic := s.settings.PublicURL
	s.mu.RUnlock()
	oldURL, oldKey := s.activeGateway()
	t, err := resolveGatewayUpdate(oldURL, oldKey, oldPublic, u)
	if err != nil {
		return err
	}

	var ms []string
	var mcp map[string]bool
	if t.url != "" && (t.url != oldURL || t.key != oldKey) {
		probe := NewGateway(t.url, t.key)
		ms, err = probe.Models(ctx)
		if err != nil {
			return &httpError{status: http.StatusBadGateway, msg: "cannot use that gateway: " + err.Error()}
		}
		mcp = probe.MCPServers(ctx)
	}
	if t.url != oldURL {
		err = s.dropAgentKeys(ctx, oldURL)
		if err != nil {
			return err
		}
	}
	gs := GatewaySettings{URL: t.url, PublicURL: t.public, ChangedAt: epoch(time.Now())}
	if t.url != "" {
		gs.MasterKey, err = models.EncryptAIAgentSecret("gateway.master_key", t.key)
		if err != nil {
			return err
		}
	}
	err = models.SetAIAgentSetting(s.db.Querier, gatewaySetting, gs)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = gs
	s.mu.Unlock()
	url, activeKey := s.activeGateway()
	if mcp == nil && url != "" {
		mcp = s.gw.MCPServers(ctx)
	}
	s.gw.Reconfigure(url, activeKey, mcp)

	var moved []string
	if url != "" && url != oldURL {
		moved = s.moveAssistant(ctx, r, oldURL, url)
	}
	go s.ensureAllKeys(ctx)
	s.audit(actor, "*", "gateway.change", "", "ok", map[string]any{ //nolint:contextcheck
		"url": url, "public_url": t.public, "models": ms, "assistant_models": moved,
	})
	return nil
}

func (s *Service) mergeDBAccess(actor string, body *dbAccessUpdate) error {
	a, err := GetDBAccess(s.db.Querier)
	if err != nil {
		return err
	}
	if body.ApprovalTables != nil {
		a.ApprovalTables, err = normalizeApprovalTables(*body.ApprovalTables)
		if err != nil {
			return err
		}
	}
	if a.Admin == nil {
		a.Admin = map[string]DBCredential{}
	}
	if a.AgentPasswords == nil {
		a.AgentPasswords = map[string]string{}
	}
	for svc, c := range body.Admin {
		if c.Password == "" {
			delete(a.Admin, svc)
		} else {
			a.Admin[svc] = c
		}
	}
	for role, pw := range body.AgentPasswords {
		if pw == "" {
			delete(a.AgentPasswords, role)
		} else {
			a.AgentPasswords[role] = pw
		}
	}
	err = SetDBAccess(s.db.Querier, a)
	if err != nil {
		return err
	}
	s.audit(actor, "*", "db_access", "", "ok", map[string]any{
		"admin": len(a.Admin), "agent_roles": len(a.AgentPasswords), "approval_tables": a.ApprovalTables,
	})
	return nil
}

// testExport sends a test event to the webhook, waiting for its answer.
func (s *Service) testExport(w http.ResponseWriter, r *http.Request, _ []string) {
	e := s.exportSettings()
	if e.WebhookURL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "status": 0, "error": "no webhook URL is set"})
		return
	}
	status, err := s.webhook.post(r.Context(), e, exportTest, map[string]any{
		"time": rfc3339(time.Now()), "message": "Test event from PMM AI agents", "actor": s.actor(r),
	})
	res := map[string]any{"ok": err == nil, "status": status, "error": nil}
	if err != nil {
		res["error"] = truncate(err.Error(), errorDetailMax)
	}
	writeJSON(w, http.StatusOK, res)
}

// getGateway is the gateway section with the fields the first UI read.
func (s *Service) getGateway(w http.ResponseWriter, r *http.Request, _ []string) {
	writeJSON(w, http.StatusOK, s.gatewayAlias(r.Context()))
}

func (s *Service) gatewayAlias(ctx context.Context) map[string]any {
	v := s.gatewaySection(ctx)
	v["mode"] = "external"
	v["external_url"] = v["url"]
	v["external_public_url"] = v["public_url"]
	v["has_master_key"] = v["admin_key_set"]
	return v
}

func (s *Service) setGateway(w http.ResponseWriter, r *http.Request, _ []string) {
	var body gatewayUpdate
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	err = s.changeGateway(context.WithoutCancel(r.Context()), r, s.actor(r), &body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.gatewayAlias(r.Context()))
}

func rfc3339(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func rfc3339Ptr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return rfc3339(*t)
}

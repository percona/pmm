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
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/percona/pmm/managed/models"
)

const (
	litellmProgram        = "litellm"
	litellmSchema         = "litellm"
	builtinEnabledSetting = "builtin_gateway_enabled"
	builtinSecretsSetting = "builtin_gateway"
	builtinReadyTimeout   = 3 * time.Minute
	builtinReadyPoll      = 2 * time.Second
	builtinProbeTimeout   = 5 * time.Second
	builtinStopTimeout    = time.Minute
	builtinCheckEvery     = 30 * time.Second
	builtinSecretBytes    = 32
	errorDetailMax        = 300
	yamlIndent            = 2
	privateDirMode        = 0o700
	privateFileMode       = 0o600
	// Grafana service account whose Viewer token the built-in gateway calls PMM's MCP server with.
	builtinTokenAccount = "llm-gateway"
	// Admin's model_list, next to the config, which includes it when it exists.
	builtinModelsFile = "models.yaml"

	// Supervisord states the built-in gateway can be in; "" is unknown or not configured.
	stateRunning  = "RUNNING"
	stateStarting = "STARTING"
	stateBackoff  = "BACKOFF"
	stateStopped  = "STOPPED"
	stateFatal    = "FATAL"

	// The wrapper exports each file in its run directory as the environment variable the file is named after.
	envMasterKey     = "LITELLM_MASTER_KEY"
	envDatabaseURL   = "DATABASE_URL"
	envGatewaySecret = "PMM_GATEWAY_SECRET" //nolint:gosec
	envPMMToken      = "PMM_MCP_TOKEN"      //nolint:gosec
)

var (
	defaultBuiltinDir    = "/srv/litellm"
	defaultBuiltinRunDir = "/run/pmm/litellm"
)

// Supervisor runs the built-in gateway's process.
type Supervisor interface {
	StartSupervisedService(name string) error
	StopSupervisedService(name string) error
	ProgramStatus(ctx context.Context, program string) string
}

// builtinSecrets are the built-in gateway's credentials; they are stored encrypted.
type builtinSecrets struct {
	MasterKey     string `json:"master_key,omitempty"`
	GatewaySecret string `json:"gateway_secret,omitempty"`
	PMMToken      string `json:"pmm_token,omitempty"`
}

// desiredBuiltin reports whether the built-in gateway should run: only when an admin turned it on, and never while
// PMM governs an external gateway.
func desiredBuiltin(enabled bool, mode string) bool {
	return enabled && mode == modeBuiltin
}

// builtinRunner starts and stops the built-in gateway. Its prepare writes what the gateway reads and reports whether
// that changed, and its ready waits until the gateway answers.
type builtinRunner struct {
	mu      sync.Mutex
	sup     Supervisor
	prepare func(ctx context.Context) (bool, error)
	ready   func(ctx context.Context) error
}

func (b *builtinRunner) apply(ctx context.Context, run bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sup == nil {
		if run {
			return errors.New("supervisord is not available")
		}
		return nil
	}
	if run {
		return b.start(ctx)
	}
	return b.stop(ctx)
}

func (b *builtinRunner) start(ctx context.Context) error {
	changed, err := b.prepare(ctx)
	if err != nil {
		return err
	}
	switch b.sup.ProgramStatus(ctx, litellmProgram) {
	case stateRunning, stateStarting, stateBackoff:
		if !changed {
			return b.ready(ctx)
		}
		err = b.sup.StopSupervisedService(litellmProgram)
		if err != nil {
			return fmt.Errorf("restart with the new config: %w", err)
		}
	}
	err = b.sup.StartSupervisedService(litellmProgram)
	if err != nil {
		return err
	}
	return b.ready(ctx)
}

func (b *builtinRunner) stop(ctx context.Context) error {
	switch b.sup.ProgramStatus(ctx, litellmProgram) {
	case stateStopped, stateFatal, "":
		return nil
	}
	return b.sup.StopSupervisedService(litellmProgram)
}

// builtinState returns the supervisord state of the built-in gateway, such as RUNNING or STOPPED.
func (s *Service) builtinState(ctx context.Context) string {
	if s.runner == nil || s.runner.sup == nil {
		return ""
	}
	return s.runner.sup.ProgramStatus(ctx, litellmProgram)
}

// builtinKey is the master key of the built-in gateway: the flag's, or the one PMM generated.
func (s *Service) builtinKey() string {
	if s.builtin.key != "" {
		return s.builtin.key
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.builtinSecrets.MasterKey
}

// builtinGatewaySecret is what the built-in gateway sends to the app_db MCP server to prove the call came through it.
func (s *Service) builtinGatewaySecret() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.builtinSecrets.GatewaySecret
}

// loadBuiltin reads the built-in gateway's setting and credentials.
func (s *Service) loadBuiltin() error {
	var enabled bool
	_, err := models.GetAIAgentSetting(s.db.Querier, builtinEnabledSetting, &enabled)
	if err != nil {
		return err
	}
	var stored builtinSecrets
	_, err = models.GetAIAgentSetting(s.db.Querier, builtinSecretsSetting, &stored)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.builtinEnabled = enabled
	s.builtinSecrets = builtinSecrets{
		MasterKey:     models.DecryptAIAgentSecret("builtin_gateway.master_key", stored.MasterKey),
		GatewaySecret: models.DecryptAIAgentSecret("builtin_gateway.gateway_secret", stored.GatewaySecret),
		PMMToken:      models.DecryptAIAgentSecret("builtin_gateway.pmm_token", stored.PMMToken),
	}
	s.mu.Unlock()
	return nil
}

// saveBuiltinSecrets stores the credentials encrypted and keeps them for this process.
func (s *Service) saveBuiltinSecrets(sec builtinSecrets) error {
	var stored builtinSecrets
	for _, f := range []struct {
		name string
		in   string
		out  *string
	}{
		{"builtin_gateway.master_key", sec.MasterKey, &stored.MasterKey},
		{"builtin_gateway.gateway_secret", sec.GatewaySecret, &stored.GatewaySecret},
		{"builtin_gateway.pmm_token", sec.PMMToken, &stored.PMMToken},
	} {
		if f.in == "" {
			continue
		}
		enc, err := models.EncryptAIAgentSecret(f.name, f.in)
		if err != nil {
			return err
		}
		*f.out = enc
	}
	err := models.SetAIAgentSetting(s.db.Querier, builtinSecretsSetting, stored)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.builtinSecrets = sec
	s.mu.Unlock()
	return nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ensureBuiltinSecrets generates the master key and the gateway secret on first use.
func (s *Service) ensureBuiltinSecrets() (builtinSecrets, error) {
	s.mu.RLock()
	sec := s.builtinSecrets
	s.mu.RUnlock()
	if sec.MasterKey != "" && sec.GatewaySecret != "" {
		return sec, nil
	}
	if sec.MasterKey == "" {
		key, err := randomHex(builtinSecretBytes)
		if err != nil {
			return sec, err
		}
		sec.MasterKey = "sk-" + key
	}
	if sec.GatewaySecret == "" {
		secret, err := randomHex(builtinSecretBytes)
		if err != nil {
			return sec, err
		}
		sec.GatewaySecret = secret
	}
	return sec, s.saveBuiltinSecrets(sec)
}

// ensureBuiltinPMMToken creates, as the calling admin, the token the built-in gateway calls PMM's MCP server with.
func (s *Service) ensureBuiltinPMMToken(ctx context.Context, auth http.Header) {
	s.mu.RLock()
	sec := s.builtinSecrets
	s.mu.RUnlock()
	if sec.PMMToken != "" || s.grafana == nil {
		return
	}
	token, err := s.grafana.CreateViewerToken(ctx, builtinTokenAccount, auth)
	if err != nil {
		s.l.Warnf("The built-in gateway gets no PMM MCP server: could not create its token: %v.", err)
		return
	}
	sec.PMMToken = token
	err = s.saveBuiltinSecrets(sec)
	if err != nil {
		s.l.Warnf("Could not store the built-in gateway's PMM token: %v.", err)
	}
}

// prepareBuiltin makes the database schema, credentials, config and secret files the built-in gateway needs.
func (s *Service) prepareBuiltin(ctx context.Context) (bool, error) {
	_, err := s.db.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS `+litellmSchema)
	if err != nil {
		return false, fmt.Errorf("create schema %s: %w", litellmSchema, err)
	}
	sec, err := s.ensureBuiltinSecrets()
	if err != nil {
		return false, fmt.Errorf("credentials: %w", err)
	}
	if s.builtin.key != "" {
		sec.MasterKey = s.builtin.key
	}
	otel := false
	settings, err := models.GetSettings(s.db.Querier)
	if err != nil {
		s.l.Warnf("Could not read the settings, the built-in gateway sends no traces: %v.", err)
	} else {
		otel = settings.IsOtelCollectorEnabled()
	}
	_, statErr := os.Stat(filepath.Join(s.builtinDir, builtinModelsFile))
	cfg, err := litellmConfig(litellmConfigParams{otel: otel, pmmMCP: sec.PMMToken != "", models: statErr == nil})
	if err != nil {
		return false, err
	}
	return writeBuiltinFiles(s.builtinDir, s.builtinRunDir, cfg, map[string]string{
		envMasterKey:     sec.MasterKey,
		envDatabaseURL:   litellmDatabaseURL(s.pg),
		envGatewaySecret: sec.GatewaySecret,
		envPMMToken:      sec.PMMToken,
	})
}

// waitBuiltinReady waits until the built-in gateway answers; its first start migrates its schema, which takes a while.
func (s *Service) waitBuiltinReady(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, builtinReadyTimeout)
	defer cancel()
	client := &http.Client{Timeout: builtinProbeTimeout}
	var last error
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.builtin.url+"/health/readiness", nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		last = err
		if st := s.builtinState(ctx); st == stateFatal || st == stateStopped {
			return fmt.Errorf("LiteLLM is %s, see /srv/logs/litellm.log", st)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("LiteLLM not ready after %s, see /srv/logs/litellm.log: %w", builtinReadyTimeout, last)
		case <-time.After(builtinReadyPoll):
		}
	}
}

// applyBuiltin starts or stops the built-in gateway as its setting and the gateway mode say.
func (s *Service) applyBuiltin(ctx context.Context) error {
	s.mu.RLock()
	run := desiredBuiltin(s.builtinEnabled, s.settings.Mode)
	s.mu.RUnlock()
	err := s.runner.apply(ctx, run)
	if err != nil {
		return err
	}
	if run {
		s.gw.Reconfigure(s.builtin.url, s.builtinKey(), nil)
	}
	return nil
}

// stopBuiltin stops the built-in gateway whatever its setting, as when this node stops being the leader.
func (s *Service) stopBuiltin(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, builtinStopTimeout)
	defer cancel()
	err := s.runner.apply(ctx, false)
	if err != nil {
		s.l.Warnf("Could not stop the built-in gateway: %v.", err)
	}
}

// reconcileBuiltin starts the built-in gateway again after a crash or a lost config, and stops it when it should not
// run.
func (s *Service) reconcileBuiltin(ctx context.Context) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	err := s.loadBuiltin()
	if err != nil {
		s.l.Warnf("Failed to load the built-in gateway setting: %v.", err)
		return
	}
	err = s.applyBuiltin(ctx)
	if err != nil && ctx.Err() == nil {
		s.l.Warnf("Built-in gateway: %v.", err)
	}
}

type litellmConfigParams struct {
	otel   bool
	pmmMCP bool
	models bool
}

type litellmMCPServer struct {
	URL           string            `yaml:"url"`
	Transport     string            `yaml:"transport"`
	Description   string            `yaml:"description"`
	ExtraHeaders  []string          `yaml:"extra_headers,omitempty"`
	StaticHeaders map[string]string `yaml:"static_headers,omitempty"`
	AuthType      string            `yaml:"auth_type,omitempty"`
	AuthValue     string            `yaml:"auth_value,omitempty"`
}

type litellmConfigFile struct {
	Include         []string                    `yaml:"include,omitempty"`
	ModelList       []any                       `yaml:"model_list"`
	MCPServers      map[string]litellmMCPServer `yaml:"mcp_servers"`
	LitellmSettings map[string]any              `yaml:"litellm_settings"`
	GeneralSettings map[string]any              `yaml:"general_settings"`
	Environment     map[string]string           `yaml:"environment_variables,omitempty"`
}

// litellmConfig renders the built-in gateway's config; secrets stay in its environment.
func litellmConfig(p litellmConfigParams) ([]byte, error) {
	cfg := litellmConfigFile{
		ModelList: []any{},
		MCPServers: map[string]litellmMCPServer{
			"app_db": {
				URL:         "http://127.0.0.1:8080" + APIPrefix + "/mcp",
				Transport:   "http",
				Description: "Database tools behind PMM agent governance (audit, permissions, approvals)",
				// The caller's key and trace context reach governance, which maps the key to the agent.
				ExtraHeaders:  []string{"x-litellm-api-key", "traceparent"},
				StaticHeaders: map[string]string{"x-pmm-gateway-secret": "os.environ/" + envGatewaySecret},
			},
		},
		LitellmSettings: map[string]any{"drop_params": true, "turn_off_message_logging": true},
		GeneralSettings: map[string]any{
			"master_key":   "os.environ/" + envMasterKey,
			"database_url": "os.environ/" + envDatabaseURL,
		},
	}
	if p.models {
		cfg.Include = []string{builtinModelsFile}
	}
	if p.pmmMCP {
		cfg.MCPServers["pmm"] = litellmMCPServer{
			URL:         "http://127.0.0.1:8080/mcp",
			Transport:   "http",
			Description: "PMM Server MCP (Query Analytics, plans, service health, inventory)",
			AuthType:    "bearer_token",
			AuthValue:   "os.environ/" + envPMMToken,
		}
	}
	if p.otel {
		cfg.LitellmSettings["callbacks"] = []string{"otel"}
		cfg.Environment = map[string]string{
			"OTEL_EXPORTER":     "otlp_http",
			"OTEL_ENDPOINT":     "http://127.0.0.1:4318/v1/traces",
			"OTEL_SERVICE_NAME": "llm-gateway",
		}
	}
	var buf bytes.Buffer
	buf.WriteString("# Managed by pmm-managed. DO NOT EDIT. Models go in " + builtinModelsFile + " next to this file.\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(yamlIndent)
	err := enc.Encode(cfg)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), enc.Close()
}

// litellmDatabaseURL points LiteLLM at pmm-managed's own database, in a schema of its own.
func litellmDatabaseURL(p models.SetupDBParams) string {
	q := url.Values{"schema": {litellmSchema}}
	// Prisma takes the CA as sslcert and has no PEM client certificates, so a client certificate is not passed on.
	switch p.SSLMode {
	case "", "disable":
		q.Set("sslmode", "disable")
	case "verify-ca", "verify-full":
		q.Set("sslmode", "require")
		q.Set("sslaccept", "strict")
		if p.SSLCAPath != "" {
			q.Set("sslcert", p.SSLCAPath)
		}
	default:
		q.Set("sslmode", p.SSLMode)
		q.Set("sslaccept", "accept_invalid_certs")
	}
	u := url.URL{
		Scheme:   "postgresql",
		User:     url.UserPassword(p.Username, p.Password),
		Host:     p.Address,
		Path:     "/" + p.Name,
		RawQuery: q.Encode(),
	}
	return u.String()
}

// writeBuiltinFiles writes the config and one file per secret, all private to PMM's user, and reports whether any
// changed; an empty secret removes its file.
func writeBuiltinFiles(dir, runDir string, cfg []byte, secrets map[string]string) (bool, error) {
	for _, d := range []string{dir, runDir} {
		err := os.MkdirAll(d, privateDirMode)
		if err != nil {
			return false, err
		}
	}
	changed, err := writePrivateFile(filepath.Join(dir, "config.yaml"), cfg)
	if err != nil {
		return false, err
	}
	for name, value := range secrets {
		path := filepath.Join(runDir, name)
		if value == "" {
			err := os.Remove(path)
			switch {
			case err == nil:
				changed = true
			case !errors.Is(err, os.ErrNotExist):
				return false, err
			}
			continue
		}
		c, err := writePrivateFile(path, []byte(value))
		if err != nil {
			return false, err
		}
		changed = changed || c
	}
	return changed, nil
}

func writePrivateFile(path string, data []byte) (bool, error) {
	old, err := os.ReadFile(path) //nolint:gosec
	if err == nil && bytes.Equal(old, data) {
		return false, os.Chmod(path, privateFileMode)
	}
	tmp := path + ".new"
	err = os.WriteFile(tmp, data, privateFileMode)
	if err != nil {
		return false, err
	}
	err = os.Rename(tmp, path)
	if err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

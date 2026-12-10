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
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/percona/pmm/managed/models"
)

func TestDesiredBuiltin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		enabled bool
		mode    string
		run     bool
	}{
		{enabled: false, mode: modeBuiltin, run: false},
		{enabled: true, mode: modeBuiltin, run: true},
		{enabled: true, mode: modeExternal, run: false},
		{enabled: false, mode: modeExternal, run: false},
		{enabled: true, mode: "", run: false},
	} {
		assert.Equal(t, tc.run, desiredBuiltin(tc.enabled, tc.mode), "enabled=%v mode=%q", tc.enabled, tc.mode)
	}
}

// fakeSupervisor records what the runner asks supervisord to do.
type fakeSupervisor struct {
	state    string
	startErr error
	calls    *[]string
}

func (f *fakeSupervisor) StartSupervisedService(name string) error {
	*f.calls = append(*f.calls, "start "+name)
	if f.startErr != nil {
		return f.startErr
	}
	f.state = stateRunning
	return nil
}

func (f *fakeSupervisor) StopSupervisedService(name string) error {
	*f.calls = append(*f.calls, "stop "+name)
	f.state = stateStopped
	return nil
}

func (f *fakeSupervisor) ProgramStatus(context.Context, string) string { return f.state }

func TestBuiltinRunner(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		state      string
		run        bool
		changed    bool
		prepareErr error
		startErr   error
		calls      []string
		wantErr    bool
	}{
		{name: "start stopped", state: stateStopped, run: true, calls: []string{"prepare", "start litellm", "ready"}},
		{name: "start not configured yet", state: "", run: true, startErr: errors.New("no such process"), calls: []string{"prepare", "start litellm"}, wantErr: true},
		{name: "running, same config", state: stateRunning, run: true, calls: []string{"prepare", "ready"}},
		{name: "running, new config", state: stateRunning, run: true, changed: true, calls: []string{"prepare", "stop litellm", "start litellm", "ready"}},
		{name: "starting", state: stateStarting, run: true, calls: []string{"prepare", "ready"}},
		{name: "fatal is started again", state: stateFatal, run: true, calls: []string{"prepare", "start litellm", "ready"}},
		{name: "prepare fails", state: stateStopped, run: true, prepareErr: errors.New("no schema"), calls: []string{"prepare"}, wantErr: true},
		{name: "stop running", state: stateRunning, run: false, calls: []string{"stop litellm"}},
		{name: "stop exited, before supervisord restarts it", state: "EXITED", run: false, calls: []string{"stop litellm"}},
		{name: "stop stopped", state: stateStopped, run: false, calls: nil},
		{name: "stop fatal", state: stateFatal, run: false, calls: nil},
		{name: "stop not configured", state: "", run: false, calls: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls []string
			r := &builtinRunner{
				sup: &fakeSupervisor{state: tc.state, startErr: tc.startErr, calls: &calls},
				prepare: func(context.Context) (bool, error) {
					calls = append(calls, "prepare")
					return tc.changed, tc.prepareErr
				},
				ready: func(context.Context) error {
					calls = append(calls, "ready")
					return nil
				},
			}
			err := r.apply(t.Context(), tc.run)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.calls, calls)
		})
	}

	t.Run("no supervisord", func(t *testing.T) {
		t.Parallel()
		r := &builtinRunner{}
		require.Error(t, r.apply(t.Context(), true))
		require.NoError(t, r.apply(t.Context(), false))
	})
}

func TestGatewayChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		before, after bool
		startErr      error
		probeErr      error
		calls         []string
		status        int
	}{
		{
			name: "to external: the built-in gateway runs until the keys left it", before: true, after: false,
			calls: []string{"probe", "commit", "stop"},
		},
		{
			name: "external refused: the built-in gateway keeps running", before: true, after: false,
			probeErr: errors.New("401"), calls: []string{"probe"}, status: http.StatusBadGateway,
		},
		{
			name: "to builtin: started and ready before the check", before: false, after: true,
			calls: []string{"start", "probe", "commit"},
		},
		{
			name: "to builtin, check fails: stopped again", before: false, after: true,
			probeErr: errors.New("no models"), calls: []string{"start", "probe", "stop"}, status: http.StatusBadGateway,
		},
		{
			name: "to builtin, does not start: stopped again", before: false, after: true,
			startErr: errors.New("timeout"), calls: []string{"start", "stop"}, status: http.StatusInternalServerError,
		},
		{
			name: "builtin saved again: kept running", before: true, after: true,
			calls: []string{"start", "probe", "commit"},
		},
		{
			name: "builtin saved again, check fails: kept running", before: true, after: true,
			probeErr: errors.New("no models"), calls: []string{"start", "probe"}, status: http.StatusBadGateway,
		},
		{
			name: "external to external: the built-in gateway stays stopped", before: false, after: false,
			calls: []string{"probe", "commit", "stop"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls []string
			step := func(name string, err error) func() error {
				return func() error {
					calls = append(calls, name)
					return err
				}
			}
			c := &gatewayChange{
				before: tc.before,
				after:  tc.after,
				start:  step("start", tc.startErr),
				probe: func() ([]string, error) {
					calls = append(calls, "probe")
					return []string{"m"}, tc.probeErr
				},
				commit: step("commit", nil),
				stop:   step("stop", nil),
			}
			ms, err := c.run()
			assert.Equal(t, tc.calls, calls)
			if tc.status == 0 {
				require.NoError(t, err)
				assert.Equal(t, []string{"m"}, ms)
				return
			}
			var ce *changeError
			require.ErrorAs(t, err, &ce)
			assert.Equal(t, tc.status, ce.status)
		})
	}
}

func TestLiteLLMConfig(t *testing.T) {
	t.Parallel()
	parse := func(t *testing.T, p litellmConfigParams) map[string]any {
		t.Helper()
		b, err := litellmConfig(p)
		require.NoError(t, err)
		var cfg map[string]any
		require.NoError(t, yaml.Unmarshal(b, &cfg))
		return cfg
	}

	cfg := parse(t, litellmConfigParams{})
	assert.NotContains(t, cfg, "include")
	assert.NotContains(t, cfg, "environment_variables")
	assert.Equal(t, []any{}, cfg["model_list"])
	servers := cfg["mcp_servers"].(map[string]any)
	assert.NotContains(t, servers, "pmm", "no PMM MCP server without its token")
	appDB := servers["app_db"].(map[string]any)
	assert.Equal(t, "http://127.0.0.1:8080/v1/ai-agents/mcp", appDB["url"])
	assert.Equal(t, map[string]any{"x-pmm-gateway-secret": "os.environ/PMM_GATEWAY_SECRET"}, appDB["static_headers"])
	assert.Equal(t, []any{"x-litellm-api-key", "traceparent"}, appDB["extra_headers"])
	settings := cfg["litellm_settings"].(map[string]any)
	assert.NotContains(t, settings, "callbacks", "no traces while PMM's collector is off")
	assert.Equal(t, map[string]any{
		"master_key": "os.environ/LITELLM_MASTER_KEY", "database_url": "os.environ/DATABASE_URL",
	}, cfg["general_settings"])

	cfg = parse(t, litellmConfigParams{otel: true, pmmMCP: true, models: true})
	assert.Equal(t, []any{"models.yaml"}, cfg["include"])
	pmm := cfg["mcp_servers"].(map[string]any)["pmm"].(map[string]any)
	assert.Equal(t, "http://127.0.0.1:8080/mcp", pmm["url"])
	assert.Equal(t, "os.environ/PMM_MCP_TOKEN", pmm["auth_value"])
	assert.Equal(t, []any{"otel"}, cfg["litellm_settings"].(map[string]any)["callbacks"])
	assert.Equal(t, "http://127.0.0.1:4318/v1/traces", cfg["environment_variables"].(map[string]any)["OTEL_ENDPOINT"])
}

func TestLiteLLMDatabaseURL(t *testing.T) {
	t.Parallel()
	p := models.SetupDBParams{Address: "127.0.0.1:5432", Name: "pmm-managed", Username: "pmm-managed", Password: "p@ss/w:rd?"}
	u, err := url.Parse(litellmDatabaseURL(p))
	require.NoError(t, err)
	assert.Equal(t, "postgresql", u.Scheme)
	assert.Equal(t, "127.0.0.1:5432", u.Host)
	assert.Equal(t, "/pmm-managed", u.Path)
	pw, _ := u.User.Password()
	assert.Equal(t, "p@ss/w:rd?", pw)
	assert.Equal(t, url.Values{"schema": {"litellm"}, "sslmode": {"disable"}}, u.Query())

	p.SSLMode, p.SSLCAPath = "verify-full", "/srv/pg/ca.pem"
	u, err = url.Parse(litellmDatabaseURL(p))
	require.NoError(t, err)
	assert.Equal(t, url.Values{
		"schema": {"litellm"}, "sslmode": {"require"}, "sslaccept": {"strict"}, "sslcert": {"/srv/pg/ca.pem"},
	}, u.Query())

	p.SSLMode = "require"
	u, err = url.Parse(litellmDatabaseURL(p))
	require.NoError(t, err)
	assert.Equal(t, "accept_invalid_certs", u.Query().Get("sslaccept"))
}

func TestWriteBuiltinFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir, secretsDir := filepath.Join(root, "litellm"), filepath.Join(root, "run", "litellm")
	secrets := map[string]string{envMasterKey: "sk-1", envPMMToken: "glsa_1"}

	changed, err := writeBuiltinFiles(dir, secretsDir, []byte("cfg"), secrets)
	require.NoError(t, err)
	assert.True(t, changed)
	for _, path := range []string{filepath.Join(dir, "config.yaml"), filepath.Join(secretsDir, envMasterKey)} {
		fi, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm(), path)
	}
	fi, err := os.Stat(secretsDir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), fi.Mode().Perm())

	changed, err = writeBuiltinFiles(dir, secretsDir, []byte("cfg"), secrets)
	require.NoError(t, err)
	assert.False(t, changed, "nothing new to restart for")

	secrets[envPMMToken] = ""
	changed, err = writeBuiltinFiles(dir, secretsDir, []byte("cfg"), secrets)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.NoFileExists(t, filepath.Join(secretsDir, envPMMToken))
	b, err := os.ReadFile(filepath.Join(secretsDir, envMasterKey))
	require.NoError(t, err)
	assert.Equal(t, "sk-1", string(b))
}

func TestWaitBuiltinReady(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/health/readiness", r.URL.Path)
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	}))
	t.Cleanup(srv.Close)

	var calls []string
	s := &Service{l: logrus.WithField("test", t.Name())}
	s.builtin.url = srv.URL
	s.runner = &builtinRunner{sup: &fakeSupervisor{state: stateStarting, calls: &calls}}
	require.NoError(t, s.waitBuiltinReady(t.Context()))
	assert.Equal(t, int32(2), hits.Load())

	s.builtin.url = "http://127.0.0.1:1"
	s.runner = &builtinRunner{sup: &fakeSupervisor{state: stateFatal, calls: &calls}}
	err := s.waitBuiltinReady(t.Context())
	require.ErrorContains(t, err, "LiteLLM is FATAL")
}

func TestBuiltinKey(t *testing.T) {
	t.Parallel()
	s := &Service{}
	s.builtinSecrets.MasterKey = "sk-generated"
	assert.Equal(t, "sk-generated", s.builtinKey())
	s.builtin.key = "sk-flag"
	assert.Equal(t, "sk-flag", s.builtinKey(), "the flag overrides the generated key")
}

func TestSecretMatches(t *testing.T) {
	t.Parallel()
	assert.False(t, secretMatches("", "", ""))
	assert.False(t, secretMatches("x", "", ""))
	assert.True(t, secretMatches("env", "env", "builtin"))
	assert.True(t, secretMatches("builtin", "", "builtin"))
	assert.False(t, secretMatches("other", "env", "builtin"))
}

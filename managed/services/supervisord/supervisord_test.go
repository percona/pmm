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

package supervisord

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/secrets"
)

func TestConfig(t *testing.T) {
	t.Parallel()

	configDir := filepath.Join("..", "..", "testdata", "supervisord.d")
	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
	require.NoError(t, err)
	pgParams := &models.PGParams{
		Addr:        "127.0.0.1:5432",
		DBName:      "postgres",
		DBUsername:  "db_username",
		SSLMode:     "verify",
		SSLCAPath:   "path-to-CA-cert",
		SSLKeyPath:  "path-to-key",
		SSLCertPath: "path-to-cert",
	}
	s := New(configDir, &models.Params{VMParams: vmParams, PGParams: pgParams, HAParams: &models.HAParams{}})
	s.secretExists = func(secrets.Name) bool { return false }
	settings := &models.Settings{
		DataRetention:    30 * 24 * time.Hour,
		PMMPublicAddress: "192.168.0.42:8443",
	}
	settings.VictoriaMetrics.CacheEnabled = new(false)
	settings.Nomad.Enabled = new(true)

	for _, tmpl := range templates.Templates() {
		n := tmpl.Name()
		if n == "" {
			continue
		}
		t.Run(tmpl.Name(), func(t *testing.T) {
			t.Parallel()
			expected, err := os.ReadFile(filepath.Join(configDir, tmpl.Name()+".ini"))
			require.NoError(t, err)
			actual, err := s.marshalConfig(tmpl, settings)
			require.NoError(t, err)
			assert.Equal(t, string(expected), string(actual))
		})
	}
}

func TestConfigCredentialFiles(t *testing.T) {
	t.Parallel()

	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
	require.NoError(t, err)
	pgParams := &models.PGParams{Addr: "127.0.0.1:5432", DBName: "postgres", DBUsername: "db_username"}
	s := New(t.TempDir(), &models.Params{VMParams: vmParams, PGParams: pgParams, HAParams: &models.HAParams{}})
	s.secretExists = func(secrets.Name) bool { return true }
	settings := &models.Settings{DataRetention: 30 * 24 * time.Hour}

	configs := make(map[string]string)
	for _, tmpl := range templates.Templates() {
		if tmpl.Name() == "" {
			continue
		}
		b, err := s.marshalConfig(tmpl, settings)
		require.NoError(t, err)
		configs[tmpl.Name()] = string(b)
	}

	assert.Contains(t, configs["qan-api2"], `PMM_CLICKHOUSE_PASSWORD_FILE="/run/pmm/secrets/clickhouse-password",`)
	assert.NotContains(t, configs["qan-api2"], "PMM_CLICKHOUSE_PASSWORD=")
	assert.NotContains(t, configs["grafana"], "PMM_CLICKHOUSE_DATASOURCE_PASSWORD=")
	// grafana.ini reads Grafana's database password from its file.
	assert.NotContains(t, configs["grafana"], "GF_DATABASE_PASSWORD")
	assert.Contains(t, configs["grafana"], `GF_SECURITY_ADMIN_PASSWORD="$__file{/run/pmm/secrets/admin-password}",`)
	assert.Contains(t, configs["grafana"], `cfg:security.secret_key=$__file{/run/pmm/secrets/grafana-secret-key}`)
}

func TestConfigVictoriaMetricsEnvvars(t *testing.T) {
	configDir := filepath.Join("..", "..", "testdata", "supervisord.d")
	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
	require.NoError(t, err)
	pgParams := &models.PGParams{
		Addr:        "127.0.0.1:5432",
		DBName:      "postgres",
		DBUsername:  "db_username",
		SSLMode:     "verify",
		SSLCAPath:   "path-to-CA-cert",
		SSLKeyPath:  "path-to-key",
		SSLCertPath: "path-to-cert",
	}
	s := New(configDir, &models.Params{VMParams: vmParams, PGParams: pgParams, HAParams: &models.HAParams{}})
	s.secretExists = func(secrets.Name) bool { return false }
	settings := &models.Settings{
		DataRetention:    30 * 24 * time.Hour,
		PMMPublicAddress: "192.168.0.42:8443",
	}
	settings.VictoriaMetrics.CacheEnabled = new(false)

	// Test environment variables being passed to VictoriaMetrics.
	t.Setenv("VM_search_maxQueryLen", "2MB")
	t.Setenv("VM_search_latencyOffset", "10s")
	t.Setenv("VM_search_maxUniqueTimeseries", "500000000")
	t.Setenv("VM_search_maxSamplesPerQuery", "1600000000")
	t.Setenv("VM_search_maxQueueDuration", "100s")
	t.Setenv("VM_search_logSlowQueryDuration", "300s")
	t.Setenv("VM_search_maxQueryDuration", "9s")
	t.Setenv("VM_promscrape_streamParse", "false")
	t.Setenv("VM_maxIngestionRate", "5000000")

	for _, tmpl := range templates.Templates() {
		n := tmpl.Name()
		if n != "victoriametrics" { // just test the VM template
			continue
		}

		t.Run(tmpl.Name(), func(t *testing.T) {
			expected, err := os.ReadFile(filepath.Join(configDir, tmpl.Name()+"_envvars.ini"))
			require.NoError(t, err)
			actual, err := s.marshalConfig(tmpl, settings)
			require.NoError(t, err)
			assert.Equal(t, string(expected), string(actual))
		})
	}
}

func TestDevContainer(t *testing.T) {
	t.Run("UpdateConfiguration", func(t *testing.T) {
		// logrus.SetLevel(logrus.DebugLevel)
		vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
		require.NoError(t, err)

		s := New("/etc/supervisord.d", &models.Params{VMParams: vmParams, PGParams: &models.PGParams{}, HAParams: &models.HAParams{}})

		// This test rewrites /etc/supervisord.d and reloads supervisord, so it only runs
		// where PMM's supervisord is present: the dev container or the PMM Server image.
		_, statErr := os.Stat("/etc/supervisord.d")
		if s.supervisorctlPath == "" || statErr != nil {
			t.Skip("supervisord is not installed, skipping")
		}

		// restore original files after test, and remove any the test creates
		originals := make(map[string][]byte)
		matches, err := filepath.Glob("/etc/supervisord.d/*.ini")
		require.NoError(t, err)
		for _, m := range matches {
			b, err := os.ReadFile(m)
			require.NoError(t, err)
			originals[m] = b
		}
		defer func() {
			current, globErr := filepath.Glob("/etc/supervisord.d/*.ini")
			require.NoError(t, globErr)
			for _, name := range current {
				if _, ok := originals[name]; !ok {
					require.NoError(t, os.Remove(name))
				}
			}
			for name, b := range originals {
				err = os.WriteFile(name, b, 0)
				require.NoError(t, err)
			}
			// force update supervisor config
			_, err = s.supervisorctl(t.Context(), "update")
			require.NoError(t, err)
		}()

		settings := &models.Settings{
			DataRetention: 3600 * time.Hour,
		}

		b, err := s.marshalConfig(templates.Lookup("victoriametrics"), settings)
		require.NoError(t, err)
		changed, err := s.saveConfigAndReload("victoriametrics", b)
		require.NoError(t, err)
		assert.True(t, changed)
		changed, err = s.saveConfigAndReload("victoriametrics", b)
		require.NoError(t, err)
		assert.False(t, changed)

		err = s.UpdateConfiguration(settings)
		require.NoError(t, err)
	})

	t.Run("AutostartToggle", func(t *testing.T) {
		s := New("/etc/supervisord.d", &models.Params{HAParams: &models.HAParams{}})
		_, statErr := os.Stat(s.configDir)
		if s.supervisorctlPath == "" || statErr != nil {
			t.Skip("supervisord is not installed, skipping")
		}

		const program = "t-otel-toggle"
		defer func() {
			require.NoError(t, os.Remove(filepath.Join(s.configDir, program+".ini")))
			_, err := s.supervisorctl(context.Background(), "update")
			require.NoError(t, err)
		}()

		for _, autostart := range []bool{true, false, true} {
			cfg := fmt.Sprintf("[program:%s]\ncommand = /usr/bin/sleep 600\nautostart = %t\nstartsecs = 0\n", program, autostart)
			changed, err := s.saveConfigAndReload(program, []byte(cfg))
			require.NoError(t, err)
			assert.True(t, changed)
			assert.Equal(t, new(autostart), s.ProgramState(t.Context(), program))
		}
	})
}

func TestProgramRunning(t *testing.T) {
	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
	require.NoError(t, err)

	s := New("/etc/supervisord.d", &models.Params{VMParams: vmParams, PGParams: &models.PGParams{}, HAParams: &models.HAParams{}})
	if s.supervisorctlPath == "" {
		t.Skip("supervisorctl not found")
	}

	assert.True(t, s.ProgramRunning(t.Context(), "nginx"))
	assert.False(t, s.ProgramRunning(t.Context(), "no-such-program"))
}

func TestSupervisorctlCancellation(t *testing.T) {
	t.Parallel()

	sleep, err := exec.LookPath("sleep")
	require.NoError(t, err)

	s := &Service{
		supervisorctlPath: sleep,
		l:                 logrus.WithField("component", "supervisord-test"),
	}

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err = s.supervisorctl(ctx, "60")
	require.Error(t, err)
	assert.Less(t, time.Since(start), 10*time.Second, "cancellation should kill the blocked process")
}

// fakeSupervisorctl returns the path to a script that prints the given `supervisorctl status`
// output and exits with the given code. It appends its arguments to the file next to it, see supervisorctlCalls.
func fakeSupervisorctl(t *testing.T, output string, exitCode int) string {
	t.Helper()

	script := "#!/bin/sh\necho \"$*\" >> \"$0.calls\"\n"
	if output != "" {
		script += fmt.Sprintf("printf '%%s\\n' '%s'\n", output)
	}
	script += fmt.Sprintf("exit %d\n", exitCode)

	path := filepath.Join(t.TempDir(), "supervisorctl")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o700))
	return path
}

// supervisorctlCalls returns the calls that the script of fakeSupervisorctl got since the last time, one per line.
func supervisorctlCalls(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path + ".calls")
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	require.NoError(t, err)
	require.NoError(t, os.Remove(path+".calls"))
	return string(b)
}

// Not parallel: on Linux, exec of a fake script fails with ETXTBSY while another test is writing one.
func TestProgramRunningStatuses(t *testing.T) {
	// Output and exit codes below were captured from supervisorctl in a PMM Server container.
	// UNKNOWN is the one state that cannot be induced on demand, so its line is synthetic.
	for _, tc := range []struct {
		name     string
		output   string
		exitCode int
		running  bool
	}{
		{"running", "nginx                            RUNNING   pid 87, uptime 0:02:44", 0, true},
		{"starting", "t-starting                       STARTING  ", 0, true},
		{"backoff", "t-backoff                        BACKOFF   Exited too quickly (process log may have details)", 0, true},
		{"stopping", "t-stopping                       STOPPING  ", 0, true},
		{"stopped", "t-starting                       STOPPED   Aug 26 06:51 AM", 3, false},
		{"exited", "pmm-init                         EXITED    Aug 26 06:49 AM", 3, false},
		{"fatal", "t-fatal                          FATAL     Exited too quickly (process log may have details)", 3, false},
		{"unknown", "t-unknown                        UNKNOWN   ", 3, false},
		{"no such process", "no-such-program: ERROR (no such process)", 4, false},
		{"no output", "", 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{
				supervisorctlPath: fakeSupervisorctl(t, tc.output, tc.exitCode),
				l:                 logrus.WithField("component", "supervisord-test"),
			}
			assert.Equal(t, tc.running, s.ProgramRunning(t.Context(), "program"))
		})
	}
}

// Not parallel, as TestProgramRunningStatuses.
func TestProgramStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		output   string
		exitCode int
		status   string
	}{
		{"running", "otel-collector                   RUNNING   pid 87, uptime 0:02:44", 0, "RUNNING"},
		{"backoff", "otel-collector                   BACKOFF   Exited too quickly (process log may have details)", 0, "BACKOFF"},
		{"stopped", "otel-collector                   STOPPED   Aug 26 06:51 AM", 3, "STOPPED"},
		{"no output", "", 4, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{
				supervisorctlPath: fakeSupervisorctl(t, tc.output, tc.exitCode),
				l:                 logrus.WithField("component", "supervisord-test"),
			}
			assert.Equal(t, tc.status, s.ProgramStatus(t.Context(), "otel-collector"))
			assert.Equal(t, "status otel-collector\n", supervisorctlCalls(t, s.supervisorctlPath))
		})
	}
}

func TestConfigOtelCollectorAutostart(t *testing.T) {
	t.Parallel()

	for run, line := range map[bool]string{true: "autostart = true\n", false: "autostart = false\n"} {
		b, err := marshalOtelCollectorConfig(run)
		require.NoError(t, err)
		assert.Contains(t, string(b), line)
	}
}

// Not parallel, as TestProgramRunningStatuses.
func TestUpdateOtelCollector(t *testing.T) {
	const reloaded = "reread\nupdate otel-collector\n"

	s := &Service{
		configDir:         t.TempDir(),
		supervisorctlPath: fakeSupervisorctl(t, "", 0),
		l:                 logrus.WithField("component", "supervisord-test"),
	}
	config := filepath.Join(s.configDir, "otel-collector.ini")

	changed, err := s.UpdateOtelCollector(true)
	require.NoError(t, err)
	assert.True(t, changed)
	b, err := os.ReadFile(config)
	require.NoError(t, err)
	assert.Contains(t, string(b), "autostart = true\n")
	assert.Equal(t, reloaded, supervisorctlCalls(t, s.supervisorctlPath))

	changed, err = s.UpdateOtelCollector(true)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Empty(t, supervisorctlCalls(t, s.supervisorctlPath))

	changed, err = s.UpdateOtelCollector(false)
	require.NoError(t, err)
	assert.True(t, changed)
	b, err = os.ReadFile(config)
	require.NoError(t, err)
	assert.Contains(t, string(b), "autostart = false\n")
	assert.Equal(t, reloaded, supervisorctlCalls(t, s.supervisorctlPath))
}

// A file that supervisord didn't load must not look like an applied one to the next call.
// Not parallel, as TestProgramRunningStatuses.
func TestUpdateOtelCollectorRetriesAfterError(t *testing.T) {
	s := &Service{
		configDir:         t.TempDir(),
		supervisorctlPath: fakeSupervisorctl(t, "", 1),
		l:                 logrus.WithField("component", "supervisord-test"),
	}
	changed, err := s.UpdateOtelCollector(true)
	require.EqualError(t, err, s.supervisorctlPath+" update otel-collector failed: exit status 1")
	assert.False(t, changed)

	s.supervisorctlPath = fakeSupervisorctl(t, "", 0)
	changed, err = s.UpdateOtelCollector(true)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, "reread\nupdate otel-collector\n", supervisorctlCalls(t, s.supervisorctlPath))
}

// Not parallel, as TestProgramRunningStatuses.
func TestUpdateConfigurationSkipsOtelCollector(t *testing.T) {
	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, models.VMBaseURL)
	require.NoError(t, err)
	s := New(t.TempDir(), &models.Params{VMParams: vmParams, PGParams: &models.PGParams{}, HAParams: &models.HAParams{}})
	s.supervisorctlPath = fakeSupervisorctl(t, "", 0)

	require.NoError(t, s.UpdateConfiguration(&models.Settings{DataRetention: 30 * 24 * time.Hour}))
	assert.FileExists(t, filepath.Join(s.configDir, "qan-api2.ini"))
	assert.NoFileExists(t, filepath.Join(s.configDir, "otel-collector.ini"))
}

func vmConfigs(t *testing.T, vmURL string, fileExists bool) map[string]string {
	t.Helper()

	vmParams, err := models.NewVictoriaMetricsParams(models.BasePrometheusConfigPath, vmURL)
	require.NoError(t, err)
	pgParams := &models.PGParams{Addr: "127.0.0.1:5432", DBName: "postgres", DBUsername: "db_username"}
	settings := &models.Settings{DataRetention: 30 * 24 * time.Hour}
	s := New(t.TempDir(), &models.Params{VMParams: vmParams, PGParams: pgParams, HAParams: &models.HAParams{}})
	s.secretExists = func(name secrets.Name) bool { return fileExists && name == secrets.VMPassword }
	m := make(map[string]string)
	for _, tmpl := range templates.Templates() {
		if tmpl.Name() == "" {
			continue
		}
		b, err := s.marshalConfig(tmpl, settings)
		require.NoError(t, err)
		m[tmpl.Name()] = string(b)
	}
	return m
}

func TestConfigVictoriaMetricsPasswordFile(t *testing.T) {
	t.Parallel()

	const vmURL = "http://vmuser:q7v-secret@vmauth:8427/"
	configs := func(fileExists bool) map[string]string { return vmConfigs(t, vmURL, fileExists) }

	t.Run("with the password file", func(t *testing.T) {
		t.Parallel()

		c := configs(true)
		for name, config := range c {
			assert.NotContains(t, config, "q7v-secret", name)
		}
		for _, flag := range []string{
			"--external.url=http://vmauth:8427/\n",
			"--datasource.url=http://vmauth:8427/\n",
			"--datasource.basicAuth.username=vmuser\n",
			"--datasource.basicAuth.passwordFile=/run/pmm/secrets/vm-password\n",
			"--remoteRead.basicAuth.passwordFile=/run/pmm/secrets/vm-password\n",
			"--remoteWrite.basicAuth.username=vmuser\n",
		} {
			assert.Contains(t, c["vmalert"], flag)
		}
		assert.Contains(t, c["vmproxy"], "--target-url=http://vmauth:8427/\n")
		assert.Contains(t, c["vmproxy"], "--target-username=vmuser\n")
		assert.Contains(t, c["vmproxy"], "--target-password-file=/run/pmm/secrets/vm-password\n")
	})

	t.Run("without it, as in the development container", func(t *testing.T) {
		t.Parallel()

		c := configs(false)
		assert.Contains(t, c["vmalert"], "--external.url=http://vmuser:q7v-secret@vmauth:8427/\n")
		assert.Contains(t, c["vmalert"], "--datasource.url=http://vmuser:q7v-secret@vmauth:8427/\n")
		assert.NotContains(t, c["vmalert"], "basicAuth")
		assert.Contains(t, c["vmproxy"], "--target-url=http://vmuser:q7v-secret@vmauth:8427/\n")
		assert.NotContains(t, c["vmproxy"], "--target-password-file")
	})
}

func TestConfigVictoriaMetricsPercent(t *testing.T) {
	t.Parallel()

	// The username is vm@us%er and the path segment p/q, both percent-encoded in the URL.
	const vmURL = "http://vm%40us%25er:q7v%25pw@vmauth:8427/p%2Fq/"
	// supervisordValue undoes the doubling the way supervisord does before it starts a program.
	supervisordValue := func(t *testing.T, config string) string {
		t.Helper()
		assert.NotRegexp(t, `%[^%]|%$`, strings.ReplaceAll(config, "%%", ""), "a single %% makes supervisord refuse the configuration")
		return strings.ReplaceAll(config, "%%", "%")
	}

	t.Run("with the password file", func(t *testing.T) {
		t.Parallel()

		c := vmConfigs(t, vmURL, true)
		vmalert, vmproxy := supervisordValue(t, c["vmalert"]), supervisordValue(t, c["vmproxy"])
		assert.Contains(t, vmalert, "--external.url=http://vmauth:8427/p%2Fq/\n")
		assert.Contains(t, vmalert, "--datasource.url=http://vmauth:8427/p%2Fq/\n")
		assert.Contains(t, vmalert, "--datasource.basicAuth.username=vm@us%er\n")
		assert.Contains(t, vmalert, "--remoteWrite.basicAuth.username=vm@us%er\n")
		assert.Contains(t, vmproxy, "--target-url=http://vmauth:8427/p%2Fq/\n")
		assert.Contains(t, vmproxy, "--target-username=vm@us%er\n")
	})

	t.Run("without it, as in the development container", func(t *testing.T) {
		t.Parallel()

		c := vmConfigs(t, vmURL, false)
		assert.Contains(t, supervisordValue(t, c["vmalert"]), "--datasource.url=http://vm%40us%25er:q7v%25pw@vmauth:8427/p%2Fq/\n")
		assert.Contains(t, supervisordValue(t, c["vmproxy"]), "--target-url=http://vm%40us%25er:q7v%25pw@vmauth:8427/p%2Fq/\n")
	})

	t.Run("leaves configurations without % unchanged", func(t *testing.T) {
		t.Parallel()

		for name, config := range vmConfigs(t, "http://vmuser:q7v-secret@vmauth:8427/", true) {
			assert.NotContains(t, config, "%", name)
		}
	})
}

func TestConfigVictoriaMetricsQuoting(t *testing.T) {
	t.Parallel()

	// The username is vm'"\ us%er and the path p'q.
	const vmURL = `http://vm'%22%5C%20us%25er@vmauth:8427/p'q/`

	t.Run("with the password file", func(t *testing.T) {
		t.Parallel()

		c := vmConfigs(t, vmURL, true)
		assert.Contains(t, c["vmalert"], `--datasource.url='http://vmauth:8427/p'"'"'q/'`+"\n")
		assert.Contains(t, c["vmalert"], `--datasource.basicAuth.username='vm'"'"'"\ us%%er'`+"\n")
		assert.Contains(t, c["vmalert"], `--remoteWrite.basicAuth.username='vm'"'"'"\ us%%er'`+"\n")
		assert.Contains(t, c["vmproxy"], `--target-url='http://vmauth:8427/p'"'"'q/'`+"\n")
		assert.Contains(t, c["vmproxy"], `--target-username='vm'"'"'"\ us%%er'`+"\n")
	})

	t.Run("without it, as in the development container", func(t *testing.T) {
		t.Parallel()

		c := vmConfigs(t, vmURL, false)
		assert.Contains(t, c["vmalert"], `--datasource.url='http://vm%%27%%22%%5C%%20us%%25er@vmauth:8427/p'"'"'q/'`+"\n")
		assert.Contains(t, c["vmproxy"], `--target-url='http://vm%%27%%22%%5C%%20us%%25er@vmauth:8427/p'"'"'q/'`+"\n")
	})

	t.Run("closes the quotes before a comment character after whitespace", func(t *testing.T) {
		t.Parallel()

		// The username is "my ;us #er<no-break space>;x".
		c := vmConfigs(t, "http://my%20;us%20%23er%C2%A0;x@vmauth:8427/", true)
		const want = "'my '';us ''#er '';x'\n"
		assert.Contains(t, c["vmalert"], "--datasource.basicAuth.username="+want)
		assert.Contains(t, c["vmproxy"], "--target-username="+want)
	})
}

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

// Package supervisord provides facilities for working with Supervisord.
package supervisord

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"
	"unicode"

	"github.com/sirupsen/logrus"
	"golang.org/x/sys/unix"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/otel"
	"github.com/percona/pmm/managed/utils/envvars"
	"github.com/percona/pmm/managed/utils/secrets"
	"github.com/percona/pmm/utils/pdeathsig"
)

const (
	otelCollectorConfigPath             = "/srv/otelcol/config.yaml"
	otelCollectorStorageDir             = "/srv/otelcol/storage"
	otelCollectorBinary                 = "/usr/local/percona/pmm/tools/otelcol-contrib"
	otelCollectorValidateTimeout        = 30 * time.Second
	defaultClickhouseDatabase           = "pmm"
	defaultClickhouseAddr               = "127.0.0.1:9000"
	defaultClickhouseUser               = "default"
	defaultClickhousePassword           = "clickhouse"
	defaultClickhouseDatasourceUser     = "grafana"
	defaultClickhouseDatasourcePassword = "grafana"
	defaultVMSearchMaxQueryLen          = "1MB"
	defaultVMSearchLatencyOffset        = "5s"
	defaultVMSearchMaxUniqueTimeseries  = "100000000"
	defaultVMSearchMaxSamplesPerQuery   = "1500000000"
	defaultVMSearchMaxQueueDuration     = "30s"
	defaultVMSearchMaxQueryDuration     = "90s"
	defaultVMSearchLogSlowQueryDuration = "30s"
	defaultVMPromscrapeStreamParse      = "true"
	// 0 keeps VictoriaMetrics' native default of no ingestion rate limit. A hard cap risks
	// pausing ingestion on large legitimate fleets, so the limit is left opt-in via the
	// VM_maxIngestionRate environment variable for deployments that need to throttle bursts.
	defaultVMMaxIngestionRate = "0"
)

// Service is responsible for interactions with Supervisord via supervisorctl.
type Service struct {
	configDir         string
	supervisorctlPath string
	l                 *logrus.Entry

	supervisordConfigsM sync.Mutex

	vmParams *models.VictoriaMetricsParams
	pgParams *models.PGParams
	haParams *models.HAParams

	// secretExists reports whether a credential was resolved; tests replace it.
	secretExists func(secrets.Name) bool

	// db is nil in tests; the collector config then has no PMM Server log receivers.
	db *reform.DB
	// otelRestartPending is set when a new collector config is on disk but the collector has not restarted with it.
	otelRestartPending bool
}

// values from supervisord configuration.
const (
	pmmConfig = "/etc/supervisord.d/pmm.ini"
)

// New creates new service.
func New(configDir string, params *models.Params, db *reform.DB) *Service {
	path, _ := exec.LookPath("supervisorctl")
	return &Service{
		configDir:         configDir,
		supervisorctlPath: path,
		l:                 logrus.WithField("component", "supervisord"),
		vmParams:          params.VMParams,
		pgParams:          params.PGParams,
		haParams:          params.HAParams,
		secretExists:      secrets.Exists,
		db:                db,
	}
}

// UpdateConfiguration updates VictoriaMetrics, Grafana and qan-api2 configurations, restarting them if needed.
func (s *Service) UpdateConfiguration(settings *models.Settings) error {
	if s.supervisorctlPath == "" {
		s.l.Errorf("supervisorctl not found, configuration updates are disabled.")
		return nil
	}

	s.supervisordConfigsM.Lock()
	defer s.supervisordConfigsM.Unlock()

	s.ensureOtelClickHouseSchemas(settings)
	written, werr := s.writeOtelCollectorConfigFile(settings)
	if werr != nil {
		s.l.Warnf("Failed to write OTEL collector YAML: %s.", werr)
	}
	if written {
		s.otelRestartPending = true
	}

	var err error

	err = s.vmParams.UpdateParams()
	if err != nil {
		return err
	}

	for _, tmpl := range templates.Templates() {
		if tmpl.Name() == "" {
			continue
		}

		if tmpl.Name() == "victoriametrics" && s.vmParams.ExternalVM() {
			e := os.Remove(filepath.Join(s.configDir, tmpl.Name()+".ini"))
			if e != nil && !errors.Is(e, fs.ErrNotExist) {
				s.l.Warnf("Failed to remove %s config for external VM: %s.", tmpl.Name(), e)
			}
			continue
		}

		if tmpl.Name() == "nomad-server" && !settings.IsNomadEnabled() {
			e := os.Remove(filepath.Join(s.configDir, tmpl.Name()+".ini"))
			if e != nil && !errors.Is(e, fs.ErrNotExist) {
				s.l.Warnf("Failed to remove %s config when disabled: %s.", tmpl.Name(), e)
			}
			continue
		}

		b, e := s.marshalConfig(tmpl, settings)
		if e != nil {
			s.l.Errorf("Failed to marshal config: %s.", e)
			err = e
			continue
		}
		_, e = s.saveConfigAndReload(tmpl.Name(), b)
		if e != nil {
			s.l.Errorf("Failed to save/reload: %s.", e)
			err = e
			continue
		}
	}

	// After the templates, so a fresh install has the otel-collector program defined by now.
	s.restartOtelCollectorIfPending(settings.IsOtelCollectorEnabled())
	return err
}

// restartOtelCollectorIfPending restarts an enabled collector onto a new config; a failed restart is retried on the
// next update.
func (s *Service) restartOtelCollectorIfPending(enabled bool) {
	if !s.otelRestartPending || !enabled {
		return
	}
	_, err := s.supervisorctl(context.Background(), "restart", "otel-collector")
	if err != nil {
		s.l.Warnf("Failed to restart otel-collector: %s.", err)
		return
	}
	s.otelRestartPending = false
}

// StartSupervisedService starts given service.
func (s *Service) StartSupervisedService(serviceName string) error {
	_, err := s.supervisorctl(context.Background(), "start", serviceName)
	return err
}

// StopSupervisedService stops given service.
func (s *Service) StopSupervisedService(serviceName string) error {
	_, err := s.supervisorctl(context.Background(), "stop", serviceName)
	return err
}

// ProgramRunning returns true if the given supervisord program is running or is going to be
// restarted, false if it is not running, has exited, or has failed for good.
func (s *Service) ProgramRunning(ctx context.Context, program string) bool {
	running := s.ProgramState(ctx, program)
	return running != nil && *running
}

// ProgramState reports whether the given supervisord program is running, distinguishing the two
// answers ProgramRunning has to collapse into false.
//
// A nil result means the state could not be determined - the program has EXITED and may yet be
// restarted, or it is not configured at all, which is a container whose first boot has not written
// its supervisord file yet. Callers must treat nil as "leave it alone": supervisord is about to act
// and stepping in would fight it. A non-nil false means FATAL or STOPPED, the states supervisord
// documents as "will not be restarted", so a caller that needs the program up has to start it
// itself.
//
// See http://supervisord.org/subprocess.html#process-states
func (s *Service) ProgramState(ctx context.Context, program string) *bool {
	// supervisorctl exits with a non-zero code when the program is not running, so the exit code
	// cannot tell a stopped program from a failed command. The output is what matters.
	b, err := s.supervisorctl(ctx, "status", program)
	if err != nil {
		s.l.Debugf("Status command for '%s' failed: %s", program, err)
	}

	f := strings.Fields(string(b))
	if len(f) < 2 { //nolint:mnd
		s.l.Debugf("Cannot parse status of '%s': %s", program, b)
		return nil
	}

	switch status := f[1]; status {
	case "STARTING", "RUNNING", "BACKOFF", "STOPPING":
		return new(true)
	case "STOPPED", "FATAL":
		return new(false)
	case "EXITED", "UNKNOWN":
		return nil
	default:
		s.l.Debugf("Unhandled status '%s' of '%s', leaving it alone.", status, program)
		return nil
	}
}

// RestartSupervisedService restarts given service.
//
// Note that reload() is not a substitute: it runs `supervisorctl update`, which only acts when the
// program's own configuration file has changed. Restarting because some other file the program
// reads has changed needs this.
func (s *Service) RestartSupervisedService(ctx context.Context, serviceName string) error {
	_, err := s.supervisorctl(ctx, "restart", serviceName)
	return err
}

func (s *Service) ensureOtelClickHouseSchemas(settings *models.Settings) {
	ctx := context.Background()
	addr := envvars.GetEnv("PMM_CLICKHOUSE_ADDR", defaultClickhouseAddr)
	username := envvars.GetEnv("PMM_CLICKHOUSE_USER", defaultClickhouseUser)
	password := envvars.GetEnv("PMM_CLICKHOUSE_PASSWORD", defaultClickhousePassword)
	chURI := url.URL{
		Scheme: "tcp",
		User:   url.UserPassword(username, password),
		Host:   addr,
		Path:   "/default",
	}
	dsn := chURI.String()
	err := otel.EnsureOtelSchema(ctx, dsn, settings.GetOtelLogsRetentionDays())
	if err != nil {
		s.l.Warnf("Failed to ensure OTEL logs ClickHouse schema: %s.", err)
	}
	err = otel.EnsureOtelTracesMetricsAndServiceMapTables(ctx, dsn, settings.GetOtelTracesRetentionDays(), settings.GetOtelMetricsRetentionDays())
	if err != nil {
		s.l.Warnf("Failed to ensure OTEL traces/metrics/service map ClickHouse schema: %s.", err)
	}
}

// writeOtelCollectorConfigFile renders the collector config and writes it if it changed and the collector accepts it.
func (s *Service) writeOtelCollectorConfigFile(settings *models.Settings) (bool, error) {
	addr := envvars.GetEnv("PMM_CLICKHOUSE_ADDR", defaultClickhouseAddr)
	username := envvars.GetEnv("PMM_CLICKHOUSE_USER", defaultClickhouseUser)
	password := envvars.GetEnv("PMM_CLICKHOUSE_PASSWORD", defaultClickhousePassword)
	serverLogs, err := s.serverLogs()
	if err != nil {
		return false, err
	}
	yaml := buildOtelCollectorConfigYAML(addr, username, password, settings.GetOtelLogsRetentionDays(), settings.GetOtelTracesRetentionDays(), settings.GetOtelMetricsRetentionDays(), serverLogs) //nolint:lll
	// file_storage refuses to start without its directory.
	err = os.MkdirAll(otelCollectorStorageDir, 0o755) //nolint:gosec,mnd
	if err != nil {
		return false, fmt.Errorf("mkdir otelcol storage: %w", err)
	}
	return writeOtelCollectorConfig(otelCollectorConfigPath, []byte(yaml), validateOtelCollectorConfig)
}

// serverLogs returns the filelog receivers for PMM Server's own logs.
func (s *Service) serverLogs() (otel.ServerLogs, error) {
	if s.db == nil {
		return otel.ServerLogs{}, nil
	}
	presets, err := models.FindAllLogParserPresets(s.db.Querier)
	if err != nil {
		return otel.ServerLogs{}, fmt.Errorf("load log parser presets: %w", err)
	}
	node := otel.ServerNode{NodeID: models.PMMServerNodeID, NodeName: "pmm-server"}
	n, err := models.FindNodeByID(s.db.Querier, models.PMMServerNodeID)
	switch {
	case err == nil:
		node.NodeName = n.NodeName
	case status.Code(err) != codes.NotFound:
		return otel.ServerLogs{}, fmt.Errorf("load PMM Server node: %w", err)
	}
	if s.haParams.Enabled {
		node.HANodeID = s.haParams.NodeID
	}
	return otel.BuildServerLogs(presets, node), nil
}

// writeOtelCollectorConfig writes the config when it changed and the validator accepts it; it reports whether it wrote.
func writeOtelCollectorConfig(path string, data []byte, validate func(path string) error) (bool, error) {
	current, err := os.ReadFile(path) //nolint:gosec
	if err == nil && bytes.Equal(current, data) {
		return false, nil
	}

	tmp := path + ".new"
	err = os.WriteFile(tmp, data, 0o644) //nolint:gosec,mnd
	if err != nil {
		return false, err
	}
	err = validate(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return false, fmt.Errorf("collector rejected the new config, keeping the old one: %w", err)
	}
	err = os.Rename(tmp, path)
	if err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// validateOtelCollectorConfig runs the collector's own config validation on the file at path.
func validateOtelCollectorConfig(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), otelCollectorValidateTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, otelCollectorBinary, "validate", "--config="+path) //nolint:gosec
	pdeathsig.Set(cmd, unix.SIGKILL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

var templates = template.Must(template.New("").Option("missingkey=error").Parse(`

{{define "victoriametrics"}}
[program:victoriametrics]
priority = 7
command =
	/usr/sbin/victoriametrics
		--promscrape.config=/etc/victoriametrics-promscrape.yml
		--retentionPeriod={{ .DataRetentionDays }}d
		--storageDataPath=/srv/victoriametrics/data
		--httpListenAddr={{ .InterfaceToBind }}:9090
		--search.disableCache={{ .VMSearchDisableCache }}
		--search.maxQueryLen={{ .VMSearchMaxQueryLen }}
		--search.latencyOffset={{ .VMSearchLatencyOffset }}
		--search.maxUniqueTimeseries={{ .VMSearchMaxUniqueTimeseries }}
		--search.maxSamplesPerQuery={{ .VMSearchMaxSamplesPerQuery }}
		--search.maxQueueDuration={{ .VMSearchMaxQueueDuration }}
		--search.logSlowQueryDuration={{ .VMSearchLogSlowQueryDuration }}
		--search.maxQueryDuration={{ .VMSearchMaxQueryDuration }}
		--promscrape.streamParse={{ .VMPromscrapeStreamParse }}
		--maxIngestionRate={{ .VMMaxIngestionRate }}
		--http.pathPrefix=/prometheus
		--envflag.enable
		--envflag.prefix=VM_
autorestart = true
autostart = {{ not .ExternalVM }}
startretries = 10
startsecs = 1
stopsignal = INT
stopwaitsecs = 30
stdout_logfile = /srv/logs/victoriametrics.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}

{{define "vmalert"}}
[program:vmalert]
priority = 7
command =
	/usr/sbin/vmalert
		--external.url={{ .VMURL }}
		--datasource.url={{ .VMURL }}
		--remoteRead.url={{ .VMURL }}
		--remoteWrite.url={{ .VMURL }}
{{- if .VMPasswordFile }}
{{- if .VMUsername }}
		--datasource.basicAuth.username={{ .VMUsername }}
		--remoteRead.basicAuth.username={{ .VMUsername }}
		--remoteWrite.basicAuth.username={{ .VMUsername }}
{{- end }}
		--datasource.basicAuth.passwordFile={{ .VMPasswordFile }}
		--remoteRead.basicAuth.passwordFile={{ .VMPasswordFile }}
		--remoteWrite.basicAuth.passwordFile={{ .VMPasswordFile }}
{{- end }}
		--rule=/srv/prometheus/rules/*.yml
		--httpListenAddr={{ .InterfaceToBind }}:8880
{{- range $index, $param := .VMAlertFlags }}
		{{ $param }}
{{- end }}
autorestart = true
autostart = true
startretries = 10
startsecs = 1
stopsignal = INT
stopwaitsecs = 10
stdout_logfile = /srv/logs/vmalert.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}

{{define "vmproxy"}}
[program:vmproxy]
priority = 9
command =
    /usr/sbin/vmproxy
      --target-url={{ .VMURL }}
{{- if .VMPasswordFile }}
{{- if .VMUsername }}
      --target-username={{ .VMUsername }}
{{- end }}
      --target-password-file={{ .VMPasswordFile }}
{{- end }}
      --listen-port=8430
      --listen-address={{ .InterfaceToBind }}
      --header-name=X-Proxy-Filter
autorestart = true
autostart = true
startretries = 10
startsecs = 1
stopsignal = INT
stopwaitsecs = 10
stdout_logfile = /srv/logs/vmproxy.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}

{{define "qan-api2"}}
[program:qan-api2]
priority = 13
command =
	/usr/sbin/percona-qan-api2
		--data-retention={{ .DataRetentionDays }}
environment =
	PMM_CLICKHOUSE_ADDR="{{ .ClickhouseAddr }}",
	PMM_CLICKHOUSE_DATABASE="{{ .ClickhouseDatabase }}",
	PMM_CLICKHOUSE_USER="{{ .ClickhouseUser }}",
{{- if .ClickhousePasswordFile }}
	PMM_CLICKHOUSE_PASSWORD_FILE="{{ .ClickhousePasswordFile }}",
{{- else }}
	PMM_CLICKHOUSE_PASSWORD="{{ .ClickhousePassword }}",
{{- end }}


autorestart = true
autostart = true
startretries = 1000
startsecs = 1
stopsignal = TERM
stopwaitsecs = 10
stdout_logfile = /srv/logs/qan-api2.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}

{{define "grafana"}}
[program:grafana]
priority = 3
command =
    /usr/sbin/grafana server
        --homepath=/usr/share/grafana
        --config=/etc/grafana/grafana.ini
        {{- if .GrafanaSecretKeyFile }}
        cfg:security.secret_key=$__file{{ "{" }}{{ .GrafanaSecretKeyFile }}{{ "}" }}
        {{- end }}
environment =
    PMM_POSTGRES_ADDR="{{ .PostgresAddr }}",
    PMM_POSTGRES_DBNAME="{{ .PostgresDBName }}",
    PMM_POSTGRES_USERNAME="{{ .PostgresDBUsername }}",
    PMM_POSTGRES_SSL_MODE="{{ .PostgresSSLMode }}",
    PMM_POSTGRES_SSL_CA_PATH="{{ .PostgresSSLCAPath }}",
    PMM_POSTGRES_SSL_KEY_PATH="{{ .PostgresSSLKeyPath }}",
    PMM_POSTGRES_SSL_CERT_PATH="{{ .PostgresSSLCertPath }}",
    PMM_CLICKHOUSE_HOST="{{ .ClickhouseHost }}",
    PMM_CLICKHOUSE_PORT="{{ .ClickhousePort }}",
    PMM_CLICKHOUSE_DATASOURCE_USER="{{ .ClickhouseDatasourceUser }}",
    {{- if not .DatasourcePasswordFile }}
    PMM_CLICKHOUSE_DATASOURCE_PASSWORD="{{ .ClickhouseDatasourcePassword }}",
    {{- end }}
    {{- if .AdminPasswordFile }}
    GF_SECURITY_ADMIN_PASSWORD="$__file{{ "{" }}{{ .AdminPasswordFile }}{{ "}" }}",
    {{- end }}
    {{- if .PMMServerHost}}
    GF_SERVER_DOMAIN="{{ .PMMServerHost }}",
    {{- end}}
    {{- if .HAEnabled}}
    GF_UNIFIED_ALERTING_HA_LISTEN_ADDRESS="0.0.0.0:{{ .GrafanaGossipPort }}",
    GF_UNIFIED_ALERTING_HA_ADVERTISE_ADDRESS="{{ .HAAdvertiseAddress }}:{{ .GrafanaGossipPort }}",
    GF_UNIFIED_ALERTING_HA_PEERS="{{ .HANodes }}"
    {{- end}}
directory = /usr/share/grafana
autorestart = true
autostart = true
startretries = 10
startsecs = 1
stopsignal = TERM
stopwaitsecs = 10
stdout_logfile = /srv/logs/grafana.log
stdout_logfile_maxbytes = 50MB
stdout_logfile_backups = 2
redirect_stderr = true
{{end}}

{{define "nomad-server"}}
[program:nomad-server]
priority = 5
command = /usr/local/percona/pmm/tools/nomad agent -config /srv/nomad/nomad-server-{{ .PMMServerHost }}.hcl
autorestart = true
autostart = {{ .NomadEnabled }}
startretries = 10
startsecs = 1
stopsignal = INT
stopwaitsecs = 10
stdout_logfile = /srv/logs/nomad-server.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}

{{define "otel-collector"}}
[program:otel-collector]
priority = 6
command = /usr/local/percona/pmm/tools/otelcol-contrib --config=/srv/otelcol/config.yaml
autorestart = true
autostart = {{ .OtelCollectorAutostart }}
startretries = 10
startsecs = 1
stopsignal = INT
stopwaitsecs = 60
stdout_logfile = /srv/logs/otel-collector.log
stdout_logfile_maxbytes = 10MB
stdout_logfile_backups = 3
redirect_stderr = true
{{end}}
`))

func (s *Service) supervisorctl(ctx context.Context, args ...string) ([]byte, error) {
	if s.supervisorctlPath == "" {
		return nil, errors.New("supervisorctl not found")
	}

	cmd := exec.CommandContext(ctx, s.supervisorctlPath, args...) //nolint:gosec
	cmdLine := strings.Join(cmd.Args, " ")
	s.l.Debugf("Running %q...", cmdLine)
	pdeathsig.Set(cmd, unix.SIGKILL)
	b, err := cmd.Output()
	if err != nil {
		return b, fmt.Errorf("%s failed: %w", cmdLine, err)
	}
	return b, nil
}

// reload asks supervisord to reload configuration.
func (s *Service) reload(name string) error {
	_, err := s.supervisorctl(context.Background(), "reread")
	if err != nil {
		s.l.Warn(err)
	}

	path := filepath.Join(s.configDir, name+".ini")
	_, err = os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		s.l.Warnf("Config file %s does not exist, skipping update", path)
		return nil
	}

	_, err = s.supervisorctl(context.Background(), "update", name)
	return err
}

// marshalConfig marshals supervisord program configuration.
func (s *Service) marshalConfig(tmpl *template.Template, settings *models.Settings) ([]byte, error) {
	clickhouseDatabase := envvars.GetEnv("PMM_CLICKHOUSE_DATABASE", defaultClickhouseDatabase)
	clickhouseAddr := envvars.GetEnv("PMM_CLICKHOUSE_ADDR", defaultClickhouseAddr)
	clickhouseAddrPair := strings.SplitN(clickhouseAddr, ":", 2) //nolint:mnd
	clickhouseUser := envvars.GetEnv("PMM_CLICKHOUSE_USER", defaultClickhouseUser)
	clickhousePassword := envvars.GetEnv("PMM_CLICKHOUSE_PASSWORD", defaultClickhousePassword)
	clickhouseDatasourceUser := envvars.GetEnv("PMM_CLICKHOUSE_DATASOURCE_USER", defaultClickhouseDatasourceUser)
	clickhouseDatasourcePassword := envvars.GetEnv("PMM_CLICKHOUSE_DATASOURCE_PASSWORD", defaultClickhouseDatasourcePassword)
	vmSearchDisableCache := envvars.GetEnv("VM_search_disableCache", strconv.FormatBool(!settings.IsVictoriaMetricsCacheEnabled()))
	vmSearchMaxQueryLen := envvars.GetEnv("VM_search_maxQueryLen", defaultVMSearchMaxQueryLen)
	vmSearchLatencyOffset := envvars.GetEnv("VM_search_latencyOffset", defaultVMSearchLatencyOffset)
	vmSearchMaxUniqueTimeseries := envvars.GetEnv("VM_search_maxUniqueTimeseries", defaultVMSearchMaxUniqueTimeseries)
	vmSearchMaxSamplesPerQuery := envvars.GetEnv("VM_search_maxSamplesPerQuery", defaultVMSearchMaxSamplesPerQuery)
	vmSearchMaxQueueDuration := envvars.GetEnv("VM_search_maxQueueDuration", defaultVMSearchMaxQueueDuration)
	vmSearchMaxQueryDuration := envvars.GetEnv("VM_search_maxQueryDuration", defaultVMSearchMaxQueryDuration)
	vmSearchLogSlowQueryDuration := envvars.GetEnv("VM_search_logSlowQueryDuration", defaultVMSearchLogSlowQueryDuration)
	vmPromscrapeStreamParse := envvars.GetEnv("VM_promscrape_streamParse", defaultVMPromscrapeStreamParse)
	vmMaxIngestionRate := envvars.GetEnv("VM_maxIngestionRate", defaultVMMaxIngestionRate)

	// With the password in its file, the programs get the URL without credentials, the username and the file.
	vmURLWithoutCredentials, vmUsername := s.vmParams.URLWithoutCredentials()
	vmPasswordFile := s.credentialFile(secrets.VMPassword)
	vmURL := s.vmParams.URL()
	if vmPasswordFile != "" {
		vmURL = vmURLWithoutCredentials
	}

	templateParams := map[string]any{
		"DataRetentionDays":            settings.DataRetentionDays(),
		"VMAlertFlags":                 s.vmParams.VMAlertFlags,
		"VMSearchDisableCache":         vmSearchDisableCache,
		"VMSearchMaxQueryLen":          vmSearchMaxQueryLen,
		"VMSearchLatencyOffset":        vmSearchLatencyOffset,
		"VMSearchMaxUniqueTimeseries":  vmSearchMaxUniqueTimeseries,
		"VMSearchMaxSamplesPerQuery":   vmSearchMaxSamplesPerQuery,
		"VMSearchMaxQueueDuration":     vmSearchMaxQueueDuration,
		"VMSearchMaxQueryDuration":     vmSearchMaxQueryDuration,
		"VMSearchLogSlowQueryDuration": vmSearchLogSlowQueryDuration,
		"VMPromscrapeStreamParse":      vmPromscrapeStreamParse,
		"VMMaxIngestionRate":           vmMaxIngestionRate,
		"VMURL":                        supervisordArg(vmURL),
		"VMUsername":                   supervisordArg(vmUsername),
		"VMPasswordFile":               vmPasswordFile,
		"ExternalVM":                   s.vmParams.ExternalVM(),
		"NomadEnabled":                 settings.IsNomadEnabled(),
		"InterfaceToBind":              envvars.GetInterfaceToBind(),
		"ClickhouseAddr":               clickhouseAddr,
		"ClickhouseDatabase":           clickhouseDatabase,
		"ClickhouseHost":               clickhouseAddrPair[0],
		"ClickhousePort":               clickhouseAddrPair[1],
		"ClickhouseUser":               clickhouseUser,
		"ClickhousePassword":           clickhousePassword,
		"ClickhousePasswordFile":       s.credentialFile(secrets.ClickHousePassword),
		"ClickhouseDatasourceUser":     clickhouseDatasourceUser,
		"ClickhouseDatasourcePassword": clickhouseDatasourcePassword,
		"DatasourcePasswordFile":       s.credentialFile(secrets.ClickHouseDatasourcePassword),
		"AdminPasswordFile":            s.credentialFile(secrets.AdminPassword),
		"GrafanaSecretKeyFile":         s.credentialFile(secrets.GrafanaSecretKey),
		"PMMServerHost":                "",
	}

	s.addPostgresParams(templateParams)
	s.addClusterParams(templateParams)
	templateParams["OtelCollectorAutostart"] = settings.IsOtelCollectorEnabled()

	if settings.PMMPublicAddress != "" {
		pmmPublicAddress := settings.PMMPublicAddress
		if !strings.HasPrefix(pmmPublicAddress, "https://") && !strings.HasPrefix(pmmPublicAddress, "http://") {
			pmmPublicAddress = "https://" + pmmPublicAddress
		}
		publicURL, err := url.Parse(pmmPublicAddress)
		if err != nil {
			return nil, fmt.Errorf("failed to parse PMM public address: %w", err)
		}
		templateParams["PMMServerHost"] = publicURL.Host
	}

	var buf bytes.Buffer
	err := tmpl.Execute(&buf, templateParams)
	if err != nil {
		return nil, fmt.Errorf("failed to render template %q: %w", tmpl.Name(), err)
	}
	b := append([]byte("; Managed by pmm-managed. DO NOT EDIT.\n"), buf.Bytes()...)
	return b, nil
}

// supervisordArg returns s escaped as part of one argument in a supervisord command: quoted where the INI parser or
// the shell-like split would cut it, and with every percent sign doubled.
func supervisordArg(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`'"\`, r) }) {
		var b strings.Builder
		b.WriteByte('\'')
		var prev rune
		for _, r := range s {
			switch {
			case r == '\'':
				b.WriteString(`'"'"'`)
			case (r == ';' || r == '#') && unicode.IsSpace(prev):
				b.WriteString("''")
				b.WriteRune(r)
			default:
				b.WriteRune(r)
			}
			prev = r
		}
		b.WriteByte('\'')
		s = b.String()
	}
	return strings.ReplaceAll(s, "%", "%%")
}

// credentialFile returns the path of a resolved credential, or "" for one left unset or not resolved by the entrypoint
// (the development container), in which case the program gets the value or nothing.
func (s *Service) credentialFile(name secrets.Name) string {
	if !s.secretExists(name) {
		return ""
	}
	return secrets.Path(name)
}

// addPostgresParams adds pmm-server postgres database params to template config for grafana.
func (s *Service) addPostgresParams(templateParams map[string]any) {
	if s.pgParams == nil {
		return
	}
	templateParams["PostgresAddr"] = s.pgParams.Addr
	templateParams["PostgresDBName"] = s.pgParams.DBName
	templateParams["PostgresDBUsername"] = s.pgParams.DBUsername
	templateParams["PostgresSSLMode"] = s.pgParams.SSLMode
	templateParams["PostgresSSLCAPath"] = s.pgParams.SSLCAPath
	templateParams["PostgresSSLKeyPath"] = s.pgParams.SSLKeyPath
	templateParams["PostgresSSLCertPath"] = s.pgParams.SSLCertPath
}

func (s *Service) addClusterParams(templateParams map[string]any) {
	templateParams["HAEnabled"] = s.haParams.Enabled
	if s.haParams.Enabled {
		templateParams["GrafanaGossipPort"] = s.haParams.GrafanaGossipPort
		templateParams["HAAdvertiseAddress"] = s.haParams.AdvertiseAddress
		nodes := make([]string, len(s.haParams.Nodes))
		for i, node := range s.haParams.Nodes {
			nodes[i] = fmt.Sprintf("%s:%d", node, s.haParams.GrafanaGossipPort)
		}
		templateParams["HANodes"] = strings.Join(nodes, ",")
	}
	// - GF_UNIFIED_ALERTING_HA_ADVERTISE_ADDRESS=172.20.0.5:9095
	// - GF_UNIFIED_ALERTING_HA_PEERS=pmm-server-active:9095,pmm-server-passive:9095
}

// saveConfigAndReload saves given supervisord program configuration to file and reloads it.
// If configuration can't be reloaded for some reason, old file is restored, and configuration is reloaded again.
// Returns true if configuration was changed.
func (s *Service) saveConfigAndReload(name string, cfg []byte) (bool, error) {
	// read existing content
	path := filepath.Join(s.configDir, name+".ini")
	oldCfg, err := os.ReadFile(path) //nolint:gosec
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return false, err
	}

	// compare with new config
	if reflect.DeepEqual(cfg, oldCfg) {
		s.l.Infof("%s configuration not changed, doing nothing.", name)
		return false, nil
	}

	// restore old content and reload in case of error
	restore := oldCfg != nil
	defer func() {
		if restore {
			err = os.WriteFile(path, oldCfg, 0o664) //nolint:gosec,mnd
			if err != nil {
				s.l.Errorf("Failed to restore: %v.", err)
			}
			err = s.reload(name)
			if err != nil {
				s.l.Errorf("Failed to restore/reload: %s.", err)
			}
		}
	}()

	// write and reload
	err = os.WriteFile(path, cfg, 0o664) //nolint:gosec,mnd
	if err != nil {
		return false, err
	}

	err = s.reload(name)
	if err != nil {
		return false, err
	}
	s.l.Infof("%s configuration reloaded.", name)
	restore = false
	return true, nil
}

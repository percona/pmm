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

// Package server implements pmm-managed Server API.
package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/user"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	serverv1 "github.com/percona/pmm/api/server/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/distribution"
	pkgenv "github.com/percona/pmm/managed/utils/env"
	"github.com/percona/pmm/managed/utils/envvars"
	"github.com/percona/pmm/version"
)

// pmmInitProgram is the supervisord program running PMM Server initialization and upgrade tasks.
const pmmInitProgram = "pmm-init"

// omSwitchEffectsTimeout keeps an unresponsive side-car from holding applyOMSwitch's goroutine forever.
const omSwitchEffectsTimeout = 5 * time.Minute

// Server represents service for checking PMM Server status and changing settings.
type Server struct {
	serverv1.UnimplementedServerServiceServer

	db                   *reform.DB
	vmdb                 prometheusService
	agentsState          agentsStateUpdater
	vmalert              vmAlertService
	vmalertExternalRules vmAlertExternalRules
	checksService        checksService
	templatesService     templatesService
	supervisord          supervisordService
	telemetryService     telemetryService
	grafanaClient        grafanaClient
	qanClient            healthChecker
	haService            haService
	updater              *Updater
	nomad                nomadService
	omService            omService
	otel                 otelService
	otelCleaner          otelCleaner

	l *logrus.Entry

	envRW       sync.RWMutex
	envSettings *models.ChangeSettingsParams

	// UpdateConfigurations reports the retention it applies, and the SIGHUP handler calls it
	// without envRW, so it keeps its own copy of the environment value.
	retentionM          sync.Mutex
	retentionFromEnv    time.Duration
	retentionLoggedDays int

	sshKeyM sync.Mutex
}

// Params holds the parameters needed to create a new service.
type Params struct {
	DB                   *reform.DB
	AgentsStateUpdater   agentsStateUpdater
	VMDB                 prometheusService
	VMAlert              prometheusService
	ChecksService        checksService
	TemplatesService     templatesService
	VMAlertExternalRules vmAlertExternalRules
	Supervisord          supervisordService
	TelemetryService     telemetryService
	GrafanaClient        grafanaClient
	QANClient            healthChecker
	Updater              *Updater
	Dus                  *distribution.Service
	HAService            haService
	Nomad                nomadService
	OmService            omService
	Otel                 otelService
	OtelCleaner          otelCleaner
}

// NewServer returns new server for Server service.
func NewServer(params *Params) (*Server, error) {
	path := "/srv"
	_, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to create a new server: %w", err)
	}

	s := &Server{
		db:                   params.DB,
		vmdb:                 params.VMDB,
		agentsState:          params.AgentsStateUpdater,
		vmalert:              params.VMAlert,
		checksService:        params.ChecksService,
		templatesService:     params.TemplatesService,
		vmalertExternalRules: params.VMAlertExternalRules,
		supervisord:          params.Supervisord,
		telemetryService:     params.TelemetryService,
		grafanaClient:        params.GrafanaClient,
		qanClient:            params.QANClient,
		updater:              params.Updater,
		haService:            params.HAService,
		nomad:                params.Nomad,
		omService:            params.OmService,
		otel:                 params.Otel,
		otelCleaner:          params.OtelCleaner,
		l:                    logrus.WithField("component", "server"),
		envSettings:          &models.ChangeSettingsParams{},
	}
	return s, nil
}

// UpdateSettingsFromEnv updates settings in the database with environment variables values.
// It returns only validation or database errors; invalid environment variables are logged and skipped.
func (s *Server) UpdateSettingsFromEnv(ctx context.Context, env []string) []error {
	s.envRW.Lock()
	defer s.envRW.Unlock()

	envSettings, errs, warns := envvars.ParseEnvVars(env)
	for _, w := range warns {
		s.l.Warnln(w)
	}
	if len(errs) != 0 {
		return errs
	}

	var oldSettings, newSettings *models.Settings
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		oldSettings, err = models.GetSettings(tx)
		if err != nil {
			return err
		}
		newSettings, err = models.UpdateSettings(tx, envSettings)
		return err
	})
	if err != nil {
		return []error{err}
	}
	s.envSettings = envSettings
	s.createDefaultAdvisorSchedule(ctx, oldSettings, newSettings)

	s.retentionM.Lock()
	s.retentionFromEnv = envSettings.DataRetention
	s.retentionM.Unlock()

	err = s.UpdateConfigurations(ctx)
	if err != nil {
		return []error{err}
	}
	return nil
}

// reportDataRetention logs the retention period that was just applied, unless it is the one
// already reported. Start-up retries UpdateSettingsFromEnv every few seconds until it succeeds,
// and the line must not repeat on every retry, but it must follow a later change.
func (s *Server) reportDataRetention(settings *models.Settings) {
	s.retentionM.Lock()
	defer s.retentionM.Unlock()

	days := settings.DataRetentionDays()
	if days == s.retentionLoggedDays {
		return
	}
	s.retentionLoggedDays = days

	s.logDataRetention(days, s.retentionFromEnv)
}

// logDataRetention reports the retention period in force and where it came from.
//
// A boot-time setting has no other feedback channel. In an HA cluster the value cannot be read
// back out of the UI as confirmation that it took effect, because the field is not writable
// there, so this line is what answers "what is this replica actually enforcing".
func (s *Server) logDataRetention(days int, fromEnv time.Duration) {
	l := s.l.WithField("days", days)
	if !s.haService.Params().Enabled {
		if fromEnv != 0 {
			l.Info("Data retention: set by PMM_DATA_RETENTION.")
			return
		}
		l.Info("Data retention: changeable through the settings API.")

		return
	}

	// Every replica writes its own environment to the shared settings row when it starts, and
	// this one applies whatever that row holds whenever it re-renders its configuration: on its
	// own start, a settings change it serves, or a SIGHUP. So the value applied here can be one
	// that another replica wrote.
	envDays := models.DurationToDays(fromEnv)
	if fromEnv != 0 && envDays != days {
		l.WithField("env_days", envDays).Warn("Data retention: written to the shared settings by another replica, " +
			"and different from this replica's PMM_DATA_RETENTION. High availability is enabled, so replicas " +
			"disagree until every replica runs with the same pmm-ha chart dataRetentionDays value.")
		return
	}

	if fromEnv != 0 {
		l.Info("Data retention: set by PMM_DATA_RETENTION. High availability is enabled, " +
			"so it cannot be changed through the settings API; every replica takes it from the environment when it starts.")
		return
	}

	// Warned rather than corrected. Substituting the default would silently shorten retention
	// for a deployment that had a longer period stored, and deleted metrics do not come back.
	l.Warn("Data retention: carried over from the stored settings. High availability is enabled " +
		"and PMM_DATA_RETENTION is not set, so it cannot be changed through the settings API. " +
		"The pmm-ha chart is expected to supply it through dataRetentionDays.")
}

// Version returns PMM Server version.
func (s *Server) Version(_ context.Context, req *serverv1.VersionRequest) (*serverv1.VersionResponse, error) {
	// for API testing of authentication, panic handling, etc.
	if req.Dummy != "" {
		switch {
		case strings.HasPrefix(req.Dummy, "panic-"):
			switch req.Dummy {
			case "panic-error":
				panic(errors.New("panic-error"))
			case "panic-fmterror":
				panic(errors.New("panic-fmterror"))
			default:
				panic(req.Dummy)
			}

		case strings.HasPrefix(req.Dummy, "grpccode-"):
			code, err := strconv.Atoi(strings.TrimPrefix(req.Dummy, "grpccode-"))
			if err != nil {
				return nil, err
			}
			grpcCode := codes.Code(code) //nolint:gosec // debug-only value from the dummy field
			return nil, status.Errorf(grpcCode, "gRPC code %d (%s)", grpcCode, grpcCode)
		}
	}

	res := &serverv1.VersionResponse{
		// always return something in this field:
		// it is used by PMM 1.x's pmm-client for compatibility checking
		Version: version.Version,

		Managed: &serverv1.VersionInfo{
			Version:     version.Version,
			FullVersion: version.FullCommit,
		},

		DistributionMethod: s.telemetryService.DistributionMethod(),
	}
	t, err := version.Time()
	if err == nil {
		res.Managed.Timestamp = timestamppb.New(t)
	}

	v := s.updater.InstalledPMMVersion()
	res.Version = v.Version
	res.Server = &serverv1.VersionInfo{
		Version:     v.Version,
		FullVersion: v.FullVersion,
	}
	if v.BuildTime != nil {
		res.Server.Timestamp = timestamppb.New(*v.BuildTime)
	}

	return res, nil
}

// Readiness returns an error when some PMM Server component is not ready yet or is being restarted.
// It can be used as for Docker health check or Kubernetes readiness probe.
func (s *Server) Readiness(ctx context.Context, _ *serverv1.ReadinessRequest) (*serverv1.ReadinessResponse, error) {
	var notReady bool
	for n, svc := range map[string]healthChecker{
		"grafana":         s.grafanaClient,
		"victoriametrics": s.vmdb,
		"vmalert":         s.vmalert,
		"qan":             s.qanClient,
	} {
		err := svc.IsReady(ctx)
		if err != nil {
			s.l.Errorf("%s readiness check failed: %+v", n, err)
			notReady = true
		}
	}

	if notReady {
		return nil, status.Error(codes.Internal, "PMM Server is not ready yet.")
	}

	return &serverv1.ReadinessResponse{}, nil
}

// LeaderHealthCheck checks if the instance is the leader in a cluster.
// Returns an error if the instance isn't the leader.
// It's used for HA purpose.
func (s *Server) LeaderHealthCheck(context.Context, *serverv1.LeaderHealthCheckRequest) (*serverv1.LeaderHealthCheckResponse, error) {
	if s.haService.IsLeader() {
		return &serverv1.LeaderHealthCheckResponse{}, nil
	}
	return nil, status.Error(codes.FailedPrecondition, "this PMM Server isn't the leader")
}

// CheckUpdates checks PMM Server updates availability.
func (s *Server) CheckUpdates(ctx context.Context, req *serverv1.CheckUpdatesRequest) (*serverv1.CheckUpdatesResponse, error) {
	s.envRW.RLock()
	updatesEnabled := s.envSettings.EnableUpdates
	s.envRW.RUnlock()

	if req.OnlyInstalledVersion {
		installedPMMVersion := s.updater.InstalledPMMVersion()
		return &serverv1.CheckUpdatesResponse{
			Installed: &serverv1.VersionInfo{
				Version:     installedPMMVersion.Version,
				FullVersion: installedPMMVersion.FullVersion,
				Timestamp:   timestamppb.New(*installedPMMVersion.BuildTime),
			},
		}, nil
	}

	if req.Force {
		err := s.updater.ForceCheckUpdates(ctx)
		if err != nil {
			return nil, err
		}
	}

	v, lastCheck := s.updater.LastCheckUpdatesResult(ctx)
	if v == nil {
		return nil, status.Error(codes.Unavailable, "failed to check for updates")
	}

	res := &serverv1.CheckUpdatesResponse{
		Installed: &serverv1.VersionInfo{
			Version:     v.Installed.Version,
			FullVersion: v.Installed.FullVersion,
			Timestamp:   timestamppb.New(*v.Installed.BuildTime),
		},
		Latest: &serverv1.DockerVersionInfo{
			Version:          v.Latest.Version.String(),
			Tag:              v.Latest.DockerImage,
			ReleaseNotesUrl:  v.Latest.ReleaseNotesURL,
			ReleaseNotesText: v.Latest.ReleaseNotesText,
		},
		UpdateAvailable: v.Latest.DockerImage != "",
		LatestNewsUrl:   v.LatestNewsURL,
	}

	if updatesEnabled != nil && !*updatesEnabled {
		res.UpdateAvailable = false
	}

	res.LastCheck = timestamppb.New(lastCheck)

	if v.Installed.BuildTime != nil {
		// return only date
		t := v.Installed.BuildTime.UTC().Truncate(24 * time.Hour) //nolint:mnd
		res.Installed.Timestamp = timestamppb.New(t)
	}

	if v.Latest.DockerImage != "" {
		// return only date
		t := v.Latest.BuildTime.UTC().Truncate(24 * time.Hour) //nolint:mnd
		res.Latest.Timestamp = timestamppb.New(t)
	}

	return res, nil
}

// ListChangeLogs lists PMM versions between currently installed version and the latest one.
func (s *Server) ListChangeLogs(ctx context.Context, _ *serverv1.ListChangeLogsRequest) (*serverv1.ListChangeLogsResponse, error) {
	versions, err := s.updater.ListUpdates(ctx)
	if err != nil {
		// if we got a grpc error, return as it is.
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		return nil, status.Error(codes.Unavailable, "failed to list available updates")
	}

	updates := make([]*serverv1.DockerVersionInfo, 0, len(versions))
	for _, v := range versions {
		updates = append(updates, &serverv1.DockerVersionInfo{
			Version:          v.Version.String(),
			Tag:              v.DockerImage,
			ReleaseNotesText: v.ReleaseNotesText,
			ReleaseNotesUrl:  v.ReleaseNotesURL,
		})
	}
	res := &serverv1.ListChangeLogsResponse{
		Updates:   updates,
		LastCheck: timestamppb.Now(),
	}

	return res, nil
}

// UpdateStatus returns PMM Server initialization status.
//
// It exists for pre-3.9 clients: after triggering an update they keep polling it to learn when the
// freshly started PMM Server has finished initializing. Only the "done" field is meaningful. The
// progress log fields are left empty.
func (s *Server) UpdateStatus(ctx context.Context, _ *serverv1.UpdateStatusRequest) (*serverv1.UpdateStatusResponse, error) {
	return &serverv1.UpdateStatusResponse{
		Done: !s.supervisord.ProgramRunning(ctx, pmmInitProgram),
	}, nil
}

// convertSettings merges database settings and settings from environment variables into API response.
func (s *Server) convertSettings(settings *models.Settings, disableInternalPgQan bool) *serverv1.Settings {
	res := &serverv1.Settings{
		UpdatesEnabled:   settings.IsUpdatesEnabled(),
		TelemetryEnabled: settings.IsTelemetryEnabled(),
		MetricsResolutions: &serverv1.MetricsResolutions{
			Hr: durationpb.New(settings.MetricsResolutions.HR),
			Mr: durationpb.New(settings.MetricsResolutions.MR),
			Lr: durationpb.New(settings.MetricsResolutions.LR),
		},
		DataRetention:                     durationpb.New(settings.DataRetention),
		AdvisorHistoryRetention:           durationpb.New(settings.AdvisorHistoryRetention),
		AdvisorNotificationSeverities:     advisorSeveritiesToAPI(settings.AdvisorNotifications.Severities),
		AdvisorNotificationsEnabled:       settings.IsAdvisorNotificationsEnabled(),
		AdvisorNotificationEmailAddresses: settings.AdvisorNotifications.EmailAddresses,
		SshKey:                            settings.SSHKey,
		AwsPartitions:                     settings.AWSPartitions,
		AdvisorEnabled:                    settings.IsAdvisorsEnabled(),
		AzurediscoverEnabled:              settings.IsAzureDiscoverEnabled(),
		PmmPublicAddress:                  settings.PMMPublicAddress,
		EnableInternalPgQan:               !disableInternalPgQan,

		AlertingEnabled:         settings.IsAlertingEnabled(),
		BackupManagementEnabled: settings.IsBackupManagementEnabled(),

		TelemetrySummaries: s.telemetryService.GetSummaries(),

		EnableAccessControl: settings.IsAccessControlEnabled(),
		DefaultRoleId:       convertDefaultRoleID(settings.DefaultRoleID),

		ExtensionsEnabled: pkgenv.ExtensionsEnabled(),
		OmEnabled:         settings.IsOMEnabled(),

		Otel: &serverv1.OtelSettings{
			CollectorEnabled:    settings.IsOtelCollectorEnabled(),
			LogsRetentionDays:   settings.Otel.LogsRetentionDays,
			TracesRetentionDays: settings.Otel.TracesRetentionDays,
			MaxDiskGb:           settings.Otel.MaxDiskGB,
			DiskPauseEnabled:    settings.IsOtelDiskPauseEnabled(),
			MaskNames:           settings.Otel.MaskNames,
			MaskPatterns:        settings.Otel.MaskPatterns,
		},
	}

	return res
}

func convertDefaultRoleID(roleID int) uint32 {
	if roleID < 0 || int64(roleID) > math.MaxUint32 {
		return 0
	}

	return uint32(roleID)
}

// convertReadOnlySettings creates a subset of database settings for non-admin roles.
func (s *Server) convertReadOnlySettings(settings *models.Settings) *serverv1.ReadOnlySettings {
	res := &serverv1.ReadOnlySettings{
		UpdatesEnabled:          settings.IsUpdatesEnabled(),
		TelemetryEnabled:        settings.IsTelemetryEnabled(),
		AdvisorEnabled:          settings.IsAdvisorsEnabled(),
		AlertingEnabled:         settings.IsAlertingEnabled(),
		PmmPublicAddress:        settings.PMMPublicAddress,
		BackupManagementEnabled: settings.IsBackupManagementEnabled(),
		AzurediscoverEnabled:    settings.IsAzureDiscoverEnabled(),
		EnableAccessControl:     settings.IsAccessControlEnabled(),
		ExtensionsEnabled:       pkgenv.ExtensionsEnabled(),
		OmEnabled:               settings.IsOMEnabled(),
	}

	return res
}

// GetSettings returns current PMM Server settings.
func (s *Server) GetSettings(ctx context.Context, _ *serverv1.GetSettingsRequest) (*serverv1.GetSettingsResponse, error) {
	s.envRW.RLock()
	defer s.envRW.RUnlock()

	dbCtx := s.db.WithContext(ctx)
	settings, err := models.GetSettings(dbCtx)
	if err != nil {
		return nil, err
	}
	err = models.RestoreOtelSettings(dbCtx, settings)
	if err != nil {
		return nil, err
	}

	disabledInternalPgQan := s.internalPgQANDisabled(dbCtx)

	return &serverv1.GetSettingsResponse{
		Settings: s.convertSettings(settings, disabledInternalPgQan),
	}, nil
}

// GetReadOnlySettings returns current PMM Server settings .
func (s *Server) GetReadOnlySettings(ctx context.Context, _ *serverv1.GetReadOnlySettingsRequest) (*serverv1.GetReadOnlySettingsResponse, error) {
	s.envRW.RLock()
	defer s.envRW.RUnlock()

	settings, err := models.GetSettings(s.db.WithContext(ctx))
	if err != nil {
		return nil, err
	}

	return &serverv1.GetReadOnlySettingsResponse{
		Settings: s.convertReadOnlySettings(settings),
	}, nil
}

func (s *Server) validateChangeSettingsRequest(ctx context.Context, req *serverv1.ChangeSettingsRequest) error {
	metricsRes := req.MetricsResolutions

	if req.SshKey != nil {
		err := s.validateSSHKey(ctx, *req.SshKey)
		if err != nil {
			return err
		}
	}

	// check request parameters compatibility with environment variables

	if req.EnableUpdates != nil && s.envSettings.EnableUpdates != nil && *req.EnableUpdates != *s.envSettings.EnableUpdates {
		return status.Error(codes.FailedPrecondition, "Updates are configured via PMM_ENABLE_UPDATES environment variable.")
	}

	if req.EnableTelemetry != nil && s.envSettings.EnableTelemetry != nil && *req.EnableTelemetry != *s.envSettings.EnableTelemetry {
		return status.Error(codes.FailedPrecondition, "Telemetry is configured via PMM_ENABLE_TELEMETRY environment variable.")
	}

	if req.EnableInternalPgQan != nil && s.envSettings.EnableInternalPgQAN != nil && *req.EnableInternalPgQan != *s.envSettings.EnableInternalPgQAN {
		return status.Error(codes.FailedPrecondition, "QAN for internal PostgreSQL is already configured via an environment variable.")
	}

	if req.EnableAlerting != nil && s.envSettings.EnableAlerting != nil && *req.EnableAlerting != *s.envSettings.EnableAlerting {
		return status.Error(codes.FailedPrecondition, "Alerting is configured via ENABLE_ALERTING environment variable.")
	}

	if req.EnableAzurediscover != nil && s.envSettings.EnableAzurediscover != nil && *req.EnableAzurediscover != *s.envSettings.EnableAzurediscover {
		return status.Error(codes.FailedPrecondition, "Azure Discover is configured via PMM_ENABLE_AZURE_DISCOVER environment variable.")
	}

	err := s.validateEnableOm(ctx, req.EnableOm)
	if err != nil {
		return err
	}

	err = s.validateOtelEnvLocks(req.Otel)
	if err != nil {
		return err
	}
	if req.Otel.GetCollectorEnabled() {
		err = s.otel.EnableError()
		if err != nil {
			return status.Errorf(codes.FailedPrecondition, "OTEL can't be turned on: %s.", err)
		}
	}

	if !canUpdateDurationSetting(metricsRes.GetHr().AsDuration(), s.envSettings.MetricsResolutions.HR) {
		return status.Error(
			codes.FailedPrecondition,
			"High resolution for metrics is set via PMM_METRICS_RESOLUTION_HR (or PMM_METRICS_RESOLUTION) environment variable.",
		)
	}

	if !canUpdateDurationSetting(metricsRes.GetMr().AsDuration(), s.envSettings.MetricsResolutions.MR) {
		return status.Error(codes.FailedPrecondition, "Medium resolution for metrics is set via PMM_METRICS_RESOLUTION_MR environment variable.")
	}

	if !canUpdateDurationSetting(metricsRes.GetLr().AsDuration(), s.envSettings.MetricsResolutions.LR) {
		return status.Error(codes.FailedPrecondition, "Low resolution for metrics is set via PMM_METRICS_RESOLUTION_LR environment variable.")
	}

	// In HA the stored value can come from another replica's environment, so the lock is checked
	// against the stored row instead; see refuseDataRetentionChangeInHA.
	if !s.haService.Params().Enabled && !canUpdateDurationSetting(req.DataRetention.AsDuration(), s.envSettings.DataRetention) {
		return status.Error(codes.FailedPrecondition, "Data retention for queries is set via PMM_DATA_RETENTION environment variable.")
	}

	return nil
}

// refuseDataRetentionChangeInHA refuses a request for a data retention other than the stored one
// in HA, where the value comes only from the pmm-ha chart. It runs after models.UpdateSettings,
// inside the same transaction, so malformed input has already been rejected with the usual
// InvalidArgument. Repeating the value in force, or leaving it out, is not a change, so a client
// that sends the whole settings form back is not blocked on every other setting.
//
// It checks what the request asked for rather than comparing two reads of the row: at READ
// COMMITTED another replica can commit a retention change between them, and a request that never
// mentioned retention would then be refused. That race still exists for the write itself, since
// the settings row is rewritten whole: a request repeating the old value while another replica
// writes a new one can put the old value back. The same holds for every other setting in HA;
// locking the settings row is tracked in PMM-15600.
func (s *Server) refuseDataRetentionChangeInHA(requested time.Duration, stored *models.Settings) error {
	if !s.haService.Params().Enabled || requested == 0 || requested == stored.DataRetention {
		return nil
	}

	return status.Error(codes.FailedPrecondition,
		"Data retention cannot be changed at runtime when high availability is enabled. "+
			"Set it with the pmm-ha chart's dataRetentionDays value (rendered as PMM_DATA_RETENTION) and apply it with helm upgrade.")
}

// validateOtelEnvLocks refuses to change an OTEL setting that an environment variable sets.
func (s *Server) validateOtelEnvLocks(req *serverv1.ChangeOtelSettings) error {
	env := s.envSettings.Otel
	if req == nil || env == nil {
		return nil
	}

	if req.CollectorEnabled != nil && env.CollectorEnabled != nil && *req.CollectorEnabled != *env.CollectorEnabled {
		return status.Error(codes.FailedPrecondition, "OTEL is configured via PMM_ENABLE_OTEL environment variable.")
	}

	// In HA the stored values can come from another replica's environment, see refuseOtelLimitChangeInHA.
	if s.haService.Params().Enabled {
		return nil
	}
	if req.LogsRetentionDays != nil && env.LogsRetentionDays != nil && *req.LogsRetentionDays != *env.LogsRetentionDays {
		return status.Error(codes.FailedPrecondition, "logs_retention_days is configured via PMM_OTEL_LOGS_RETENTION_DAYS environment variable.")
	}
	if req.MaxDiskGb != nil && env.MaxDiskGB != nil && *req.MaxDiskGb != *env.MaxDiskGB {
		return status.Error(codes.FailedPrecondition, "max_disk_gb is configured via PMM_OTEL_MAX_DISK_GB environment variable.")
	}

	return nil
}

// refuseOtelLimitChangeInHA does for the OTEL log retention and size cap what refuseDataRetentionChangeInHA does for the
// data retention.
func (s *Server) refuseOtelLimitChangeInHA(req *serverv1.ChangeOtelSettings, stored *models.Settings) error {
	if !s.haService.Params().Enabled || req == nil {
		return nil
	}

	const message = "%s cannot be changed at runtime when high availability is enabled. " +
		"Set it with the pmm-ha chart's %s value (rendered as %s) and apply it with helm upgrade."
	if req.LogsRetentionDays != nil && *req.LogsRetentionDays != stored.Otel.LogsRetentionDays {
		return status.Errorf(codes.FailedPrecondition, message, "logs_retention_days", "otel.logsRetentionDays", "PMM_OTEL_LOGS_RETENTION_DAYS")
	}
	if req.MaxDiskGb != nil && *req.MaxDiskGb != stored.Otel.MaxDiskGB {
		return status.Errorf(codes.FailedPrecondition, message, "max_disk_gb", "otel.maxDiskGB", "PMM_OTEL_MAX_DISK_GB")
	}

	return nil
}

func (s *Server) validateEnableOm(ctx context.Context, enableOm *bool) error {
	if enableOm != nil && s.envSettings.EnableOM != nil && *enableOm != *s.envSettings.EnableOM {
		return status.Error(codes.FailedPrecondition, "Operations for MongoDB is set by the PMM_ENABLE_OM environment variable and can't be changed here.")
	}

	if enableOm == nil || !*enableOm {
		return nil
	}

	currentSettings, err := models.GetSettings(s.db.WithContext(ctx))
	if err != nil {
		return status.Errorf(codes.Internal, "failed to get server settings: %s", err)
	}

	if currentSettings.IsOMEnabled() {
		return nil
	}
	if s.omService == nil {
		return status.Error(codes.FailedPrecondition, "Operations for MongoDB cannot be enabled: PMM Extensions is not configured")
	}
	err = s.omService.CheckAvailable(ctx)
	if err != nil {
		return status.Errorf(codes.FailedPrecondition, "Operations for MongoDB cannot be enabled: %s", status.Convert(err).Message())
	}

	return nil
}

// ChangeSettings changes PMM Server settings.
func (s *Server) ChangeSettings(ctx context.Context, req *serverv1.ChangeSettingsRequest) (*serverv1.ChangeSettingsResponse, error) {
	s.envRW.RLock()
	defer s.envRW.RUnlock()
	err := s.validateChangeSettingsRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var newSettings, oldSettings *models.Settings
	var disableInternalPgQan bool
	var internalPgQANAgentID string
	errTX := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		oldSettings, err = models.GetSettings(tx)
		if err != nil {
			return fmt.Errorf("failed to get server settings: %w", err)
		}
		err = models.RestoreOtelSettings(tx, oldSettings)
		if err != nil {
			return err
		}

		metricsRes := req.MetricsResolutions
		settingsParams := &models.ChangeSettingsParams{
			EnableUpdates:          req.EnableUpdates,
			EnableTelemetry:        req.EnableTelemetry,
			EnableAdvisors:         req.EnableAdvisor,
			EnableAzurediscover:    req.EnableAzurediscover,
			PMMPublicAddress:       req.PmmPublicAddress,
			EnableAlerting:         req.EnableAlerting,
			EnableBackupManagement: req.EnableBackupManagement,
			EnableAccessControl:    req.EnableAccessControl,
			EnableInternalPgQAN:    req.EnableInternalPgQan,
			EnableOM:               req.EnableOm,
			MetricsResolutions: models.MetricsResolutions{
				HR: metricsRes.GetHr().AsDuration(),
				MR: metricsRes.GetMr().AsDuration(),
				LR: metricsRes.GetLr().AsDuration(),
			},
			DataRetention:                 req.DataRetention.AsDuration(),
			AdvisorHistoryRetention:       req.AdvisorHistoryRetention.AsDuration(),
			EnableAdvisorNotifications:    req.EnableAdvisorNotifications,
			AdvisorNotificationSeverities: advisorSeveritiesFromAPI(req.AdvisorNotificationSeverities),
			SSHKey:                        req.SshKey,
		}

		if req.Otel != nil {
			settingsParams.Otel = &models.ChangeOtelParams{
				CollectorEnabled:    req.Otel.CollectorEnabled,
				LogsRetentionDays:   req.Otel.LogsRetentionDays,
				TracesRetentionDays: req.Otel.TracesRetentionDays,
				MaxDiskGB:           req.Otel.MaxDiskGb,
				DiskPauseEnabled:    req.Otel.DiskPauseEnabled,
			}
			// protojson decodes an empty array as nil, hence the non-nil copies.
			if req.Otel.MaskNames != nil {
				settingsParams.Otel.MaskNames = append([]string{}, req.Otel.MaskNames.Values...)
			}
			if req.Otel.MaskPatterns != nil {
				settingsParams.Otel.MaskPatterns = append([]string{}, req.Otel.MaskPatterns.Values...)
			}
		}

		if req.AwsPartitions != nil {
			// Nil treated as "do not change", empty slice treated as "reset to default"
			settingsParams.AWSPartitions = req.AwsPartitions.Values
		}

		if req.AdvisorNotificationEmailAddresses != nil {
			// Nil treated as "do not change", empty slice treated as "clear the recipients";
			// protojson decodes an empty array as nil, hence the non-nil copy.
			settingsParams.AdvisorNotificationEmailAddresses = append([]string{}, req.AdvisorNotificationEmailAddresses.Values...)
		}

		// Notifications with nobody to notify would fail silently at run-completion time, so
		// reject the combination here rather than at delivery. The effective state is checked, not
		// just this request's fields, because either half may already be stored.
		err = validateAdvisorNotificationRecipients(oldSettings, settingsParams)
		if err != nil {
			return err
		}

		var errInvalidArgument *models.InvalidArgumentError
		newSettings, err = models.UpdateSettings(tx, settingsParams)
		switch {
		case err == nil:
		case errors.As(err, &errInvalidArgument):
			return status.Errorf(codes.InvalidArgument, "Invalid argument: %s.", errInvalidArgument.Details)
		default:
			return fmt.Errorf("failed to update server settings: %w", err)
		}

		// Before the SSH key write below: returning an error rolls back the row, not that file.
		err = s.refuseDataRetentionChangeInHA(settingsParams.DataRetention, oldSettings)
		if err != nil {
			return err
		}
		err = s.refuseOtelLimitChangeInHA(req.Otel, oldSettings)
		if err != nil {
			return err
		}

		// absent value means "do not change"
		if req.SshKey != nil {
			err = s.writeSSHKey(pointer.GetString(req.SshKey))
			if err != nil {
				err = fmt.Errorf("failed to write SSH key: %w", err)
				s.l.Error(err)
				return status.Errorf(codes.Internal, "%s", err.Error())
			}
		}

		// if QAN for internal PostgreSQL is toggled, we need to update the agent's disabled status
		if req.EnableInternalPgQan != nil {
			disabled, pmmAgentID, err := s.handleInternalQANToggle(tx.Querier, req.EnableInternalPgQan)
			if err != nil {
				return err
			}
			disableInternalPgQan = disabled
			internalPgQANAgentID = pmmAgentID
		} else {
			// Report the state as stored. Left at its zero value it would say "enabled" on every
			// request that omits the field.
			disableInternalPgQan = s.internalPgQANDisabled(tx.Querier)
		}

		return nil
	})
	if errTX != nil {
		return nil, errTX
	}

	// Signalled after the transaction commits, the way the inventory path does it: the handler
	// reads agent state a second later, so a signal sent from inside the transaction can be built
	// from pre-commit state.
	if internalPgQANAgentID != "" {
		s.agentsState.RequestStateUpdate(ctx, internalPgQANAgentID)
	}

	if newSettings.IsOtelCollectorEnabled() != oldSettings.IsOtelCollectorEnabled() ||
		newSettings.IsOtelCollectorEnabled() && newSettings.IsOtelDiskPauseEnabled() != oldSettings.IsOtelDiskPauseEnabled() {
		// The collector may be waiting for the answer. When OTEL is off, the cleaner forgets the last one.
		s.otelCleaner.Trigger()
	}

	err = s.UpdateConfigurations(ctx)
	if err != nil {
		return nil, err
	}

	s.createDefaultAdvisorSchedule(ctx, oldSettings, newSettings)

	// When Advisor is moved from enabled to disabled state, drop all existing check results.
	if oldSettings.IsAdvisorsEnabled() && !newSettings.IsAdvisorsEnabled() {
		s.checksService.CleanupCheckResults()
	}

	// When telemetry state is switched force alert templates and Advisor check files collection.
	// If telemetry switched off that will drop previously downloaded files.
	if oldSettings.IsTelemetryEnabled() != newSettings.IsTelemetryEnabled() {
		s.templatesService.CollectTemplates(ctx)
		s.checksService.UpdateAdvisorsList(ctx)
	}

	s.applyOMSwitch(ctx, oldSettings, newSettings)

	return &serverv1.ChangeSettingsResponse{
		Settings: s.convertSettings(newSettings, disableInternalPgQan),
	}, nil
}

// createDefaultAdvisorSchedule creates the default Advisor schedule when Advisors
// are turned on and no schedule exists. Turning them on starts no run.
func (s *Server) createDefaultAdvisorSchedule(ctx context.Context, oldSettings, newSettings *models.Settings) {
	if oldSettings.IsAdvisorsEnabled() || !newSettings.IsAdvisorsEnabled() {
		return
	}

	err := s.checksService.CreateDefaultSchedule(ctx)
	if err != nil {
		s.l.Error(err)
	}
}

// applyOMSwitch runs in the background because its PMM Extensions calls can outlast the client's timeout
// on a change that is already saved. Failures are only logged.
func (s *Server) applyOMSwitch(ctx context.Context, oldSettings, newSettings *models.Settings) {
	enabled := newSettings.IsOMEnabled()
	if s.omService == nil || oldSettings.IsOMEnabled() == enabled {
		return
	}

	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, omSwitchEffectsTimeout)
		defer cancel()

		// Sync first: om_inventory skips a sweep while it is disabled, so collecting earlier would do nothing.
		s.omService.SyncInventoryEnabled(ctx)
		if enabled {
			_, err := s.omService.TriggerTopologyCollection(ctx, &omv1.TriggerTopologyCollectionRequest{})
			if err != nil {
				s.l.WithError(err).Warn("failed to trigger OpenManager topology collection after enabling")
			}
		}
	}()
}

// internalPgQANDisabled reports whether QAN on PMM Server's own PostgreSQL is currently off.
//
// It defaults to true when that cannot be determined: the Service may not exist at all, which is
// the normal state in HA mode, and reporting QAN as enabled in that case is the wrong way to be
// wrong -- a UI rendering the toggle from the response would show it on.
func (s *Server) internalPgQANDisabled(q *reform.Querier) bool {
	if s.haService.Params().Enabled {
		// In HA mode, internal QAN is always disabled as PostgreSQL is external.
		return true
	}

	agent, err := models.FindInternalPgQANAgent(q)
	if err != nil {
		s.l.Errorf("failed to get internal pgQAN agent: %v", err)

		return true
	}

	return agent.Disabled
}

// handleInternalQANToggle applies the requested state to the QAN Agent of PMM Server's own
// PostgreSQL and reports the resulting disabled state, plus the pmm-agent that the caller should
// signal once the transaction has committed.
func (s *Server) handleInternalQANToggle(q *reform.Querier, enableInternalPgQan *bool) (bool, string, error) {
	if s.haService.Params().Enabled {
		if *enableInternalPgQan {
			return false, "", status.Error(codes.FailedPrecondition, "Enabling QAN on PMM's own database is not supported in HA mode.")
		}

		// If trying to disable in HA mode, it's already disabled, so just skip
		return true, "", nil
	}

	// Returned unwrapped: FindInternalPgQANAgent returns a gRPC status, and status.FromError
	// unwraps through %w and then replaces the message with the whole wrapped string, so a wrap
	// here would put "rpc error: code = ... desc = ..." in front of the client.
	internalQanAgent, err := models.FindInternalPgQANAgent(q)
	if err != nil {
		return false, "", err
	}

	newAgent, err := models.ApplyAgentChange(q, internalQanAgent, &models.ChangeAgentParams{
		Enabled: enableInternalPgQan,
	})
	if err != nil {
		return false, "", fmt.Errorf("failed to change QAN agent state: %w", err)
	}

	return newAgent.Disabled, pointer.GetString(internalQanAgent.PMMAgentID), nil
}

// UpdateConfigurations updates supervisor config and requests configuration update for VictoriaMetrics components.
func (s *Server) UpdateConfigurations(ctx context.Context) error {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return fmt.Errorf("failed to get settings: %w", err)
	}

	err = s.nomad.UpdateConfiguration(settings)
	if err != nil {
		return fmt.Errorf("failed to update nomad configuration: %w", err)
	}
	err = s.supervisord.UpdateConfiguration(settings)
	if err != nil {
		return fmt.Errorf("failed to update supervisord configuration: %w", err)
	}
	// Not returned: start-up retries on every error, and OTEL must not hold it up. otel.Service tries again on its own.
	err = s.otel.UpdateConfiguration(ctx)
	if err != nil {
		s.l.Errorf("Failed to update the OpenTelemetry Collector: %s.", err)
	}
	// qan-api2 takes its retention from the supervisord configuration, and so does VictoriaMetrics
	// when it runs inside PMM; an external VictoriaMetrics, as in HA, is configured outside PMM. So
	// the value is in force from here on, whatever happens below.
	s.reportDataRetention(settings)

	s.vmdb.RequestConfigurationUpdate()
	s.vmalert.RequestConfigurationUpdate()

	err = s.agentsState.UpdateAgentsState(ctx)
	if err != nil {
		return fmt.Errorf("failed to update agents state: %w", err)
	}

	return nil
}

func (s *Server) validateSSHKey(_ context.Context, sshKey string) error {
	_, _, _, _, err := ssh.ParseAuthorizedKey([]byte(sshKey)) //nolint:dogsled
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "Invalid SSH key.")
	}

	return nil
}

func (s *Server) writeSSHKey(sshKey string) error {
	s.sshKeyM.Lock()
	defer s.sshKeyM.Unlock()

	distributionMethod := s.telemetryService.DistributionMethod()
	if distributionMethod != serverv1.DistributionMethod_DISTRIBUTION_METHOD_AMI {
		return errors.New("SSH key can be set only on AMI distribution")
	}

	username := "pmm"
	usr, err := user.Lookup(username)
	if err != nil {
		return fmt.Errorf("failed to lookup OS user %s: %w", username, err)
	}
	sshDirPath := path.Join(usr.HomeDir, ".ssh")
	err = os.MkdirAll(sshDirPath, 0o700) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to create SSH dir %s: %w", sshDirPath, err)
	}

	keysPath := path.Join(sshDirPath, "authorized_keys")
	err = os.WriteFile(keysPath, []byte(sshKey), 0o600) //nolint:mnd
	if err != nil {
		return fmt.Errorf("failed to write SSH keys to %s: %w", keysPath, err)
	}
	return nil
}

func canUpdateDurationSetting(newValue, envValue time.Duration) bool {
	if newValue == 0 || envValue == 0 || newValue == envValue {
		return true
	}

	return false
}

// check interfaces.
var (
	_ serverv1.ServerServiceServer = (*Server)(nil)
)

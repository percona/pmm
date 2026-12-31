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

package models

import (
	"database/sql/driver"
	"time"

	"github.com/AlekSi/pointer"

	"github.com/percona/pmm/managed/pi/common"
)

// Default values for settings. These values are used when settings are not set.
const (
	AdvisorsEnabledDefault             = true
	AlertingEnabledDefault             = true
	TelemetryEnabledDefault            = true
	UpdatesEnabledDefault              = true
	BackupManagementEnabledDefault     = true
	VictoriaMetricsCacheEnabledDefault = false
	AzureDiscoverEnabledDefault        = false
	AccessControlEnabledDefault        = false
	InternalPgQANEnabledDefault        = false
	AdvisorNotificationsEnabledDefault = false
	OMEnabledDefault                   = false
	OtelDiskPauseEnabledDefault        = true
	OtelLogsRetentionDaysDefault       = 7
	OtelTracesRetentionDaysDefault     = 7
	OtelMaxDiskGBDefault               = 100
	awsPartitionID                     = "aws"
)

// DefaultAdvisorNotificationSeverities returns the insight severities emailed when none are configured.
func DefaultAdvisorNotificationSeverities() []common.Severity {
	return []common.Severity{common.Critical, common.Error}
}

// MetricsResolutions contains standard VictoriaMetrics metrics resolutions.
type MetricsResolutions struct {
	HR time.Duration `json:"hr"`
	MR time.Duration `json:"mr"`
	LR time.Duration `json:"lr"`
}

// Value implements database/sql/driver.Valuer interface. Should be defined on the value.
func (r MetricsResolutions) Value() (driver.Value, error) { return jsonValue(r) }

// Scan implements database/sql.Scanner interface. Should be defined on the pointer.
func (r *MetricsResolutions) Scan(src any) error { return jsonScan(r, src) }

// Advisors contains Advisor settings.
type Advisors struct {
	// Enabled turns Advisor checks on or off; nil means AdvisorsEnabledDefault.
	Enabled *bool `json:"enabled"`
}

// OtelSettings contains OpenTelemetry settings.
type OtelSettings struct {
	// CollectorEnabled is set at start-up, see seedOtelDefault; nil means that an older PMM Server saved the settings since.
	CollectorEnabled    *bool  `json:"collector_enabled"`
	LogsRetentionDays   uint32 `json:"logs_retention_days"`
	TracesRetentionDays uint32 `json:"traces_retention_days"`
	// MaxDiskGB limits the size of the stored logs and traces.
	MaxDiskGB uint32 `json:"max_disk_gb"`
	// DiskPauseEnabled pauses ingest while the ClickHouse disk is almost full; nil means OtelDiskPauseEnabledDefault.
	DiskPauseEnabled *bool `json:"disk_pause_enabled"`
	// MaskNames and MaskPatterns are the rules of an admin for secrets in logs, see mask.Config.
	MaskNames    []string `json:"mask_names"`
	MaskPatterns []string `json:"mask_patterns"`
}

// Reasons why PMM Server doesn't take OpenTelemetry data, as stored in OtelState.
const (
	OtelPausedByDisk       = "disk"
	OtelPausedByDatasource = "datasource_reads_logs"
	// OtelPausedByForeignTable is the reason while the logs table in ClickHouse belongs to somebody else.
	OtelPausedByForeignTable = "foreign_table"
)

// OtelState is what the last check of the stored OpenTelemetry data found.
type OtelState struct {
	// PauseReason is empty while ingest goes on.
	PauseReason string
	// DiskPaused stays true until the disks have space again, also while PauseReason is another one.
	DiskPaused      bool
	DiskUsedPercent uint32
	// EvaluatedAt is nil until the first check after OTEL was turned on.
	EvaluatedAt *time.Time
}

// Settings contains PMM Server settings.
type Settings struct {
	PMMPublicAddress string `json:"pmm_public_address"`

	Updates struct {
		Enabled *bool `json:"enabled"`
	} `json:"updates"`

	Telemetry struct {
		Enabled *bool  `json:"enabled"`
		UUID    string `json:"uuid"`
	} `json:"telemetry"`

	MetricsResolutions MetricsResolutions `json:"metrics_resolutions"`

	DataRetention time.Duration `json:"data_retention"`

	AdvisorHistoryRetention time.Duration `json:"advisor_history_retention"`

	AWSPartitions []string `json:"aws_partitions"`

	AWSInstanceChecked bool `json:"aws_instance_checked"`

	SSHKey string `json:"ssh_key"`

	VictoriaMetrics struct {
		CacheEnabled *bool `json:"cache_enabled"`
	} `json:"victoria_metrics"`

	Advisors Advisors `json:"advisors"`

	Nomad struct {
		Enabled *bool `json:"enabled"`
	} `json:"Nomad"`

	Alerting struct {
		Enabled *bool `json:"enabled"`
	} `json:"alerting"`

	// AdvisorNotifications controls emailing Advisor check results to the configured recipients.
	AdvisorNotifications struct {
		Enabled *bool `json:"enabled"`
		// Severities lists the insight severities that are emailed, most severe first.
		Severities []common.Severity `json:"severities"`
		// EmailAddresses is the recipient list the run summaries are sent to.
		EmailAddresses []string `json:"email_addresses"`
	} `json:"advisor_notifications"`

	Azurediscover struct {
		Enabled *bool `json:"enabled"`
	} `json:"azure"`

	BackupManagement struct {
		Enabled *bool `json:"enabled"`
	} `json:"backup_management"`

	// PMMServerID is generated on the first start of PMM server.
	PMMServerID string `json:"pmmServerID"`

	// DefaultRoleID defines a default role to be assigned to new users.
	DefaultRoleID int `json:"default_role_id"`

	// AccessControl holds information about access control.
	AccessControl struct {
		// Enabled is true if access control is enabled.
		Enabled *bool `json:"enabled"`
	} `json:"access_control"`

	// EncryptionKeyCheck is a known value encrypted with the key the database
	// was set up with; see keyCheckPlaintext.
	EncryptionKeyCheck string `json:"encryption_key_check,omitempty"`

	// OM holds OpenManager's settings.
	OM struct {
		// Enabled is true if OpenManager is enabled.
		Enabled *bool `json:"enabled"`
	} `json:"om"`

	Otel OtelSettings `json:"otel"`
}

// IsAlertingEnabled returns true if alerting is enabled.
func (s *Settings) IsAlertingEnabled() bool {
	if s.Alerting.Enabled != nil {
		return *s.Alerting.Enabled
	}
	return AlertingEnabledDefault
}

// IsAdvisorNotificationsEnabled returns true if Advisor email notifications are enabled.
func (s *Settings) IsAdvisorNotificationsEnabled() bool {
	if s.AdvisorNotifications.Enabled != nil {
		return *s.AdvisorNotifications.Enabled
	}
	return AdvisorNotificationsEnabledDefault
}

// IsTelemetryEnabled returns true if telemetry is enabled.
func (s *Settings) IsTelemetryEnabled() bool {
	if s.Telemetry.Enabled != nil {
		return *s.Telemetry.Enabled
	}
	return TelemetryEnabledDefault
}

// IsUpdatesEnabled returns true if updates are enabled.
func (s *Settings) IsUpdatesEnabled() bool {
	if s.Updates.Enabled != nil {
		return *s.Updates.Enabled
	}
	return UpdatesEnabledDefault
}

// IsBackupManagementEnabled returns true if backup management is enabled.
func (s *Settings) IsBackupManagementEnabled() bool {
	if s.BackupManagement.Enabled != nil {
		return *s.BackupManagement.Enabled
	}
	return BackupManagementEnabledDefault
}

// IsAdvisorsEnabled returns true if advisors are enabled.
func (s *Settings) IsAdvisorsEnabled() bool {
	if s.Advisors.Enabled != nil {
		return *s.Advisors.Enabled
	}

	return AdvisorsEnabledDefault
}

// IsNomadEnabled returns true if Nomad is enabled.
func (s *Settings) IsNomadEnabled() bool {
	return pointer.GetBool(s.Nomad.Enabled) && s.PMMPublicAddress != ""
}

// IsAzureDiscoverEnabled returns true if Azure discovery is enabled.
func (s *Settings) IsAzureDiscoverEnabled() bool {
	if s.Azurediscover.Enabled != nil {
		return *s.Azurediscover.Enabled
	}
	return AzureDiscoverEnabledDefault
}

// IsAccessControlEnabled returns true if access control is enabled.
func (s *Settings) IsAccessControlEnabled() bool {
	if s.AccessControl.Enabled != nil {
		return *s.AccessControl.Enabled
	}
	return AccessControlEnabledDefault
}

// IsOMEnabled returns true if OpenManager is enabled.
func (s *Settings) IsOMEnabled() bool {
	if s.OM.Enabled != nil {
		return *s.OM.Enabled
	}
	return OMEnabledDefault
}

// IsOtelCollectorEnabled returns true if the OpenTelemetry Collector of PMM Server is enabled.
func (s *Settings) IsOtelCollectorEnabled() bool {
	return pointer.GetBool(s.Otel.CollectorEnabled)
}

// IsOtelDiskPauseEnabled returns true if ingest of OpenTelemetry data pauses while the ClickHouse disk is almost full.
func (s *Settings) IsOtelDiskPauseEnabled() bool {
	if s.Otel.DiskPauseEnabled != nil {
		return *s.Otel.DiskPauseEnabled
	}
	return OtelDiskPauseEnabledDefault
}

// IsVictoriaMetricsCacheEnabled returns true if VictoriaMetrics cache is enabled.
func (s *Settings) IsVictoriaMetricsCacheEnabled() bool {
	if s.VictoriaMetrics.CacheEnabled != nil {
		return *s.VictoriaMetrics.CacheEnabled
	}
	return VictoriaMetricsCacheEnabledDefault
}

// DataRetentionDays returns the retention period in whole days, which is the unit both
// VictoriaMetrics and qan-api2 take it in. Validation keeps DataRetention a whole number of
// days, see validators.DataRetentionMultipleOf, so the truncation is a formality.
func (s *Settings) DataRetentionDays() int {
	return DurationToDays(s.DataRetention)
}

// DurationToDays returns the number of whole days in d; any part of a day left over is dropped.
func DurationToDays(d time.Duration) int {
	return int(d.Hours() / 24) //nolint:mnd
}

// fillDefaults sets zero values to their default values.
// Used for migrating settings to the newer version.
func (s *Settings) fillDefaults() {
	// no default for Telemetry UUID - it set by telemetry service

	if s.MetricsResolutions.HR == 0 {
		s.MetricsResolutions.HR = 5 * time.Second //nolint:mnd
	}
	if s.MetricsResolutions.MR == 0 {
		s.MetricsResolutions.MR = 10 * time.Second //nolint:mnd
	}
	if s.MetricsResolutions.LR == 0 {
		s.MetricsResolutions.LR = 60 * time.Second //nolint:mnd
	}

	if s.DataRetention == 0 {
		s.DataRetention = 30 * 24 * time.Hour //nolint:mnd
	}

	if s.AdvisorHistoryRetention == 0 {
		s.AdvisorHistoryRetention = 30 * 24 * time.Hour //nolint:mnd
	}

	if len(s.AdvisorNotifications.Severities) == 0 {
		s.AdvisorNotifications.Severities = DefaultAdvisorNotificationSeverities()
	}

	if len(s.AWSPartitions) == 0 {
		s.AWSPartitions = []string{awsPartitionID}
	}

	if s.Otel.LogsRetentionDays == 0 {
		s.Otel.LogsRetentionDays = OtelLogsRetentionDaysDefault
	}
	if s.Otel.TracesRetentionDays == 0 {
		s.Otel.TracesRetentionDays = OtelTracesRetentionDaysDefault
	}
	if s.Otel.MaxDiskGB == 0 {
		s.Otel.MaxDiskGB = OtelMaxDiskGBDefault
	}
}

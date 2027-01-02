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
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/utils/mask"
	"github.com/percona/pmm/managed/utils/validators"
)

// ErrTxRequired is returned when a transaction is required.
var ErrTxRequired = errors.New("TxRequired")

// GetSettings returns current PMM Server settings.
func GetSettings(q reform.DBTX) (*Settings, error) {
	var b []byte
	err := q.QueryRow("SELECT settings FROM settings").Scan(&b)
	if err != nil {
		return nil, fmt.Errorf("failed to select settings: %w", err)
	}

	var s Settings

	err = json.Unmarshal(b, &s)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal settings: %w", err)
	}
	s.fillDefaults()

	return &s, nil
}

// ChangeSettingsParams contains values to change data in settings table.
type ChangeSettingsParams struct {
	EnableUpdates *bool

	EnableTelemetry *bool

	MetricsResolutions MetricsResolutions

	DataRetention time.Duration

	AdvisorHistoryRetention time.Duration

	// Enable Advisor email notifications.
	EnableAdvisorNotifications *bool
	// Severities of the Advisor insights that are emailed. Empty means "do not change".
	AdvisorNotificationSeverities []common.Severity
	// Recipients of Advisor notifications. Nil means "do not change"; an empty non-nil slice clears them.
	AdvisorNotificationEmailAddresses []string

	// List of AWS partitions to use. If empty - default partitions will be used. If nil - no changes will be made.
	AWSPartitions []string

	SSHKey *string

	// Enable Advisors
	EnableAdvisors *bool

	EnableNomad *bool

	// Enable Azure Discover features.
	EnableAzurediscover *bool
	// Enable Percona Alerting features.
	EnableAlerting *bool

	// Enable Access Control features.
	EnableAccessControl *bool

	// EnableVMCache enables caching for vmdb search queries
	EnableVMCache *bool

	// PMM Server public address.
	PMMPublicAddress *string

	// Enable Backup Management features.
	EnableBackupManagement *bool

	// EnableInternalPgQAN enables Query Analytics for PMM's internal PG database.
	EnableInternalPgQAN *bool

	// EnableOM enables OpenManager.
	EnableOM *bool

	// DefaultRoleID sets a default role to be assigned to new users.
	DefaultRoleID *int

	// Otel changes the OpenTelemetry settings. If nil - no changes will be made.
	Otel *ChangeOtelParams
}

// ChangeOtelParams contains values to change in OtelSettings; nil means "do not change".
type ChangeOtelParams struct {
	CollectorEnabled    *bool
	LogsRetentionDays   *uint32
	TracesRetentionDays *uint32
	MaxDiskGB           *uint32
	DiskPauseEnabled    *bool
	// An empty list that isn't nil removes the stored rules.
	MaskNames    []string
	MaskPatterns []string
}

// SetPMMServerID should be run on start up to generate unique PMM Server ID.
func SetPMMServerID(q reform.DBTX) error {
	settings, err := GetSettings(q)
	if err != nil {
		return err
	}
	if settings.PMMServerID != "" {
		return nil
	}
	settings.PMMServerID = uuid.NewString()
	return SaveSettings(q, settings)
}

// UpdateSettings updates only non-zero, non-empty values.
func UpdateSettings(q reform.DBTX, params *ChangeSettingsParams) (*Settings, error) { //nolint:gocognit,cyclop,unparam
	err := ValidateSettings(params)
	if err != nil {
		return nil, NewInvalidArgumentError("%s", err.Error())
	}

	if params.DefaultRoleID != nil {
		tx, ok := q.(*reform.TX)
		if !ok {
			return nil, fmt.Errorf("%w: changing Role ID requires a *reform.TX", ErrTxRequired)
		}

		var r Role
		err := findRole(tx, *params.DefaultRoleID, &r)
		if err != nil {
			return nil, err
		}
	}

	settings, err := GetSettings(q)
	if err != nil {
		return nil, err
	}
	err = RestoreOtelSettings(q, settings)
	if err != nil {
		return nil, err
	}

	if params.EnableUpdates != nil {
		settings.Updates.Enabled = params.EnableUpdates
	}

	if params.EnableTelemetry != nil {
		settings.Telemetry.Enabled = params.EnableTelemetry

		if !*settings.Telemetry.Enabled {
			settings.Telemetry.UUID = ""
		}
	}
	if params.MetricsResolutions.LR != 0 {
		settings.MetricsResolutions.LR = params.MetricsResolutions.LR
	}
	if params.MetricsResolutions.MR != 0 {
		settings.MetricsResolutions.MR = params.MetricsResolutions.MR
	}
	if params.MetricsResolutions.HR != 0 {
		settings.MetricsResolutions.HR = params.MetricsResolutions.HR
	}
	if params.DataRetention != 0 {
		settings.DataRetention = params.DataRetention
	}

	if params.AdvisorHistoryRetention != 0 {
		settings.AdvisorHistoryRetention = params.AdvisorHistoryRetention
	}

	if params.EnableAdvisorNotifications != nil {
		settings.AdvisorNotifications.Enabled = params.EnableAdvisorNotifications
	}

	if len(params.AdvisorNotificationSeverities) != 0 {
		// a smaller value is more severe, so sorting puts the most severe first
		severities := slices.Clone(params.AdvisorNotificationSeverities)
		slices.Sort(severities)
		settings.AdvisorNotifications.Severities = slices.Compact(severities)
	}

	if params.AdvisorNotificationEmailAddresses != nil {
		settings.AdvisorNotifications.EmailAddresses = deduplicateStrings(params.AdvisorNotificationEmailAddresses)
	}

	if params.AWSPartitions != nil {
		settings.AWSPartitions = deduplicateStrings(params.AWSPartitions)
	}

	if params.SSHKey != nil {
		settings.SSHKey = pointer.GetString(params.SSHKey)
	}

	if params.EnableAdvisors != nil {
		settings.Advisors.Enabled = params.EnableAdvisors
	}

	if params.EnableNomad != nil {
		settings.Nomad.Enabled = params.EnableNomad
	}

	if params.EnableVMCache != nil {
		settings.VictoriaMetrics.CacheEnabled = params.EnableVMCache
	}

	if params.PMMPublicAddress != nil {
		settings.PMMPublicAddress = pointer.GetString(params.PMMPublicAddress)
	}

	if params.EnableAzurediscover != nil {
		settings.Azurediscover.Enabled = params.EnableAzurediscover
	}

	if params.EnableAlerting != nil {
		settings.Alerting.Enabled = params.EnableAlerting
	}

	if params.EnableAccessControl != nil {
		settings.AccessControl.Enabled = params.EnableAccessControl
	}

	if params.EnableBackupManagement != nil {
		settings.BackupManagement.Enabled = params.EnableBackupManagement
	}

	if params.EnableOM != nil {
		settings.OM.Enabled = params.EnableOM
	}

	if params.DefaultRoleID != nil {
		settings.DefaultRoleID = *params.DefaultRoleID
	}

	if params.Otel != nil {
		wasOn := settings.IsOtelCollectorEnabled()
		err = changeOtelSettings(&settings.Otel, params.Otel)
		if err != nil {
			return nil, err
		}
		err = saveOtelSettingsCopy(q, settings.Otel)
		if err != nil {
			return nil, err
		}
		if !wasOn && settings.IsOtelCollectorEnabled() {
			err = resetOtelCheck(q)
			if err != nil {
				return nil, err
			}
		}
	}

	err = SaveSettings(q, settings)
	if err != nil {
		return nil, err
	}
	return settings, nil
}

func changeOtelSettings(s *OtelSettings, params *ChangeOtelParams) error {
	if params.CollectorEnabled != nil {
		s.CollectorEnabled = params.CollectorEnabled
	}
	if params.LogsRetentionDays != nil {
		s.LogsRetentionDays = *params.LogsRetentionDays
	}
	if params.TracesRetentionDays != nil {
		s.TracesRetentionDays = *params.TracesRetentionDays
	}
	if params.MaxDiskGB != nil {
		s.MaxDiskGB = *params.MaxDiskGB
	}
	if params.DiskPauseEnabled != nil {
		s.DiskPauseEnabled = params.DiskPauseEnabled
	}

	if params.MaskNames == nil && params.MaskPatterns == nil {
		return nil
	}
	if params.MaskNames != nil {
		s.MaskNames = deduplicateStrings(params.MaskNames)
	}
	if params.MaskPatterns != nil {
		s.MaskPatterns = deduplicateStrings(params.MaskPatterns)
	}
	// The limit counts the stored rules too, so it can't be checked with the request alone.
	_, err := mask.New(mask.Config{Names: s.MaskNames, Patterns: s.MaskPatterns})
	if err != nil {
		return NewInvalidArgumentError("otel mask rules: %s", err)
	}
	return nil
}

// RestoreOtelSettings puts the copy of the OTEL settings back into s when they are gone: during a rolling upgrade, an
// older HA replica that saves the settings drops the keys it doesn't know. Without a copy, s stays as it is.
func RestoreOtelSettings(q reform.DBTX, s *Settings) error {
	if s.Otel.CollectorEnabled != nil {
		return nil
	}

	var b []byte
	err := q.QueryRow("SELECT settings FROM otel_state").Scan(&b)
	if err != nil {
		return fmt.Errorf("failed to select the copy of the OTEL settings: %w", err)
	}
	if b == nil {
		return nil
	}
	var otel OtelSettings
	err = json.Unmarshal(b, &otel)
	if err != nil {
		return fmt.Errorf("failed to unmarshal the copy of the OTEL settings: %w", err)
	}
	s.Otel = otel
	return nil
}

// saveOtelSettingsCopy stores the copy that RestoreOtelSettings reads. It must run in the transaction that saves s.
func saveOtelSettingsCopy(q reform.DBTX, s OtelSettings) error {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("failed to marshal the OTEL settings: %w", err)
	}
	_, err = q.Exec("UPDATE otel_state SET settings = $1", b)
	if err != nil {
		return fmt.Errorf("failed to update the copy of the OTEL settings: %w", err)
	}
	return nil
}

// resetOtelCheck makes the collector wait for a new check of the stored data.
func resetOtelCheck(q reform.DBTX) error {
	_, err := q.Exec("UPDATE otel_state SET evaluated_at = NULL")
	if err != nil {
		return fmt.Errorf("failed to reset the check of the OTEL data: %w", err)
	}
	return nil
}

// GetOtelState returns what the last check of the stored OpenTelemetry data found.
func GetOtelState(q reform.DBTX) (*OtelState, error) {
	var s OtelState
	err := q.QueryRow("SELECT pause_reason, disk_paused, disk_used_percent, evaluated_at FROM otel_state").
		Scan(&s.PauseReason, &s.DiskPaused, &s.DiskUsedPercent, &s.EvaluatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to select the OTEL state: %w", err)
	}
	return &s, nil
}

// SaveOtelState stores what a check of the stored OpenTelemetry data found. EvaluatedAt stays nil when OTEL was turned on again
// since the check read checkedBefore: the collector waits for a new check then.
func SaveOtelState(q reform.DBTX, s *OtelState, checkedBefore *time.Time) error {
	err := q.QueryRow("UPDATE otel_state SET pause_reason = $1, disk_paused = $2, disk_used_percent = $3, "+
		"evaluated_at = CASE WHEN evaluated_at IS NOT DISTINCT FROM $5::timestamp THEN $4::timestamp END RETURNING evaluated_at",
		s.PauseReason, s.DiskPaused, s.DiskUsedPercent, s.EvaluatedAt, checkedBefore).
		Scan(&s.EvaluatedAt)
	if err != nil {
		return fmt.Errorf("failed to update the OTEL state: %w", err)
	}
	return nil
}

// ValidateSettings validates settings changes.
func ValidateSettings(params *ChangeSettingsParams) error {
	checkCases := []struct {
		dur       time.Duration
		fieldName string
	}{
		{params.MetricsResolutions.HR, "hr"},
		{params.MetricsResolutions.MR, "mr"},
		{params.MetricsResolutions.LR, "lr"},
	}
	for _, v := range checkCases {
		if v.dur == 0 {
			continue
		}

		_, err := validators.ValidateMetricResolution(v.dur)
		if err != nil {
			switch err.(type) { //nolint:errorlint
			case validators.DurationNotAllowedError:
				return fmt.Errorf("%s: should be a natural number of seconds", v.fieldName)
			case validators.MinDurationError:
				return fmt.Errorf("%s: minimal resolution is 1s", v.fieldName)
			default:
				return fmt.Errorf("%s: %w", v.fieldName, err)
			}
		}
	}

	if params.DataRetention != 0 {
		_, err := validators.ValidateDataRetention(params.DataRetention)
		if err != nil {
			switch err.(type) { //nolint:errorlint
			case validators.DurationNotAllowedError:
				return errors.New("data_retention: should be a natural number of days")
			case validators.MinDurationError:
				return errors.New("data_retention: minimal resolution is 24h")
			default:
				return fmt.Errorf("data_retention: %w", err)
			}
		}
	}

	if params.AdvisorHistoryRetention != 0 {
		_, err := validators.ValidateDataRetention(params.AdvisorHistoryRetention)
		if err != nil {
			switch err.(type) { //nolint:errorlint
			case validators.DurationNotAllowedError:
				return errors.New("advisor_history_retention: should be a natural number of days")
			case validators.MinDurationError:
				return errors.New("advisor_history_retention: minimal resolution is 24h")
			default:
				return fmt.Errorf("advisor_history_retention: %w", err)
			}
		}
	}

	for _, severity := range params.AdvisorNotificationSeverities {
		err := ValidateAdvisorNotificationSeverity(severity)
		if err != nil {
			return err
		}
	}

	err := ValidateAdvisorNotificationEmailAddresses(params.AdvisorNotificationEmailAddresses)
	if err != nil {
		return err
	}

	err = validators.ValidateAWSPartitions(params.AWSPartitions)
	if err != nil {
		return err
	}

	return validateOtelSettings(params.Otel)
}

func validateOtelSettings(params *ChangeOtelParams) error {
	if params == nil {
		return nil
	}

	const maxRetentionDays = 365
	for _, v := range []struct {
		days      *uint32
		fieldName string
	}{
		{params.LogsRetentionDays, "logs_retention_days"},
		{params.TracesRetentionDays, "traces_retention_days"},
	} {
		if v.days != nil && (*v.days < 1 || *v.days > maxRetentionDays) {
			return fmt.Errorf("otel.%s: should be between 1 and %d", v.fieldName, maxRetentionDays)
		}
	}
	if params.MaxDiskGB != nil && *params.MaxDiskGB < 1 {
		return errors.New("otel.max_disk_gb: should be at least 1")
	}

	return nil
}

// ValidateAdvisorNotificationSeverity accepts only the severities advisors use;
// the remaining common.Severity levels are retired for advisors.
func ValidateAdvisorNotificationSeverity(s common.Severity) error {
	switch s {
	case common.Critical, common.Error, common.Warning, common.Info:
		return nil
	default:
		return fmt.Errorf("advisor_notification_severities: unsupported severity level: %s", s)
	}
}

// maxAdvisorNotificationEmailAddresses caps the recipient list so a single settings change cannot
// turn every run completion into a mass mailing.
const maxAdvisorNotificationEmailAddresses = 20

// ValidateAdvisorNotificationEmailAddresses accepts a nil or empty list ("do not change" and
// "clear" respectively) and otherwise requires every entry to be a bare, parseable address.
func ValidateAdvisorNotificationEmailAddresses(addresses []string) error {
	err := validateEmailAddresses(addresses)
	if err != nil {
		return fmt.Errorf("advisor_notification_email_addresses: %w", err)
	}
	return nil
}

// validateEmailAddresses checks the length of an Advisor recipient list and every address in it.
func validateEmailAddresses(addresses []string) error {
	if len(addresses) > maxAdvisorNotificationEmailAddresses {
		return fmt.Errorf("at most %d addresses are allowed, got %d", maxAdvisorNotificationEmailAddresses, len(addresses))
	}

	for _, a := range addresses {
		parsed, err := mail.ParseAddress(a)
		if err != nil {
			return fmt.Errorf("invalid address '%s'", a)
		}
		// ParseAddress also accepts `Name <addr>`; the sender only needs the address itself, and
		// accepting display names here would make the stored list ambiguous.
		if parsed.Address != a {
			return fmt.Errorf("expected a bare email address, got '%s'", a)
		}
	}

	return nil
}

// SaveSettings saves PMM Server settings.
// It may modify passed settings to fill defaults.
func SaveSettings(q reform.DBTX, s *Settings) error {
	s.fillDefaults()

	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("failed to marshal settings: %w", err)
	}

	_, err = q.Exec("UPDATE settings SET settings = $1", b)
	if err != nil {
		return fmt.Errorf("failed to update settings: %w", err)
	}

	return nil
}

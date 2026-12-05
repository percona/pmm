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

package models_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestSettings(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	defer func() {
		require.NoError(t, sqlDB.Close())
	}()

	t.Run("Defaults", func(t *testing.T) {
		actual, err := models.GetSettings(sqlDB)
		require.NoError(t, err)
		expected := &models.Settings{
			MetricsResolutions: models.MetricsResolutions{
				HR: 5 * time.Second,
				MR: 10 * time.Second,
				LR: time.Minute,
			},
			DataRetention:           30 * 24 * time.Hour,
			AdvisorHistoryRetention: 30 * 24 * time.Hour,
			AWSPartitions:           []string{"aws"},
			DefaultRoleID:           1,
		}
		expected.AdvisorNotifications.Severities = models.DefaultAdvisorNotificationSeverities()
		// stored by the startup migration, see TestKeyCheckRefusesAnotherKey
		assert.NotEmpty(t, actual.EncryptionKeyCheck)
		expected.EncryptionKeyCheck = actual.EncryptionKeyCheck
		expected.Otel.LogsRetentionDays = pointer.ToInt(models.OtelLogsRetentionDaysDefault)
		expected.Otel.TracesRetentionDays = pointer.ToInt(models.OtelTracesRetentionDaysDefault)
		expected.Otel.MetricsRetentionDays = pointer.ToInt(models.OtelClickHouseMetricsRetentionDaysDefault)
		expected.Adre.Enabled = pointer.ToBool(models.AdreEnabledDefault)
		expected.Adre.DefaultChatMode = "fast"
		expected.Adre.AdreSchemaVersion = models.AdreSchemaVersionCurrent
		expected.Adre.AdreMaxConversationMessages = 40
		expected.Adre.AdreChatRetentionDays = pointer.ToInt(models.AdreChatRetentionDaysDefault)
		expected.Adre.BehaviorControlsFast = map[string]bool{
			"time_skills":            false,
			"todowrite_instructions": false,
			"todowrite_reminder":     false,
			"general_instructions":   false,
		}
		expected.Adre.BehaviorControlsFormatReport = map[string]bool{
			"time_skills":            false,
			"todowrite_instructions": false,
			"todowrite_reminder":     false,
			"general_instructions":   false,
		}
		assert.Equal(t, expected, actual)
	})

	t.Run("SaveWithDefaults", func(t *testing.T) {
		s := &models.Settings{}
		err := models.SaveSettings(sqlDB, s)
		require.NoError(t, err)
		expected := &models.Settings{
			MetricsResolutions: models.MetricsResolutions{
				HR: 5 * time.Second,
				MR: 10 * time.Second,
				LR: time.Minute,
			},
			DataRetention:           30 * 24 * time.Hour,
			AdvisorHistoryRetention: 30 * 24 * time.Hour,
			AWSPartitions:           []string{"aws"},
		}
		expected.AdvisorNotifications.Severities = models.DefaultAdvisorNotificationSeverities()
		expected.Otel.LogsRetentionDays = pointer.ToInt(models.OtelLogsRetentionDaysDefault)
		expected.Otel.TracesRetentionDays = pointer.ToInt(models.OtelTracesRetentionDaysDefault)
		expected.Otel.MetricsRetentionDays = pointer.ToInt(models.OtelClickHouseMetricsRetentionDaysDefault)
		expected.Adre.Enabled = pointer.ToBool(models.AdreEnabledDefault)
		expected.Adre.DefaultChatMode = "fast"
		expected.Adre.AdreSchemaVersion = models.AdreSchemaVersionCurrent
		expected.Adre.AdreMaxConversationMessages = 40
		expected.Adre.AdreChatRetentionDays = pointer.ToInt(models.AdreChatRetentionDaysDefault)
		expected.Adre.BehaviorControlsFast = map[string]bool{
			"time_skills":            false,
			"todowrite_instructions": false,
			"todowrite_reminder":     false,
			"general_instructions":   false,
		}
		expected.Adre.BehaviorControlsFormatReport = map[string]bool{
			"time_skills":            false,
			"todowrite_instructions": false,
			"todowrite_reminder":     false,
			"general_instructions":   false,
		}
		assert.Equal(t, expected, s)
	})

	t.Run("AdvisorNotifications", func(t *testing.T) {
		// Severities are deduplicated and stored most severe first.
		settings, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			EnableAdvisorNotifications:    new(true),
			AdvisorNotificationSeverities: []common.Severity{common.Info, common.Critical, common.Info},
			AdvisorHistoryRetention:       48 * time.Hour,
		})
		require.NoError(t, err)
		assert.True(t, settings.IsAdvisorNotificationsEnabled())
		assert.Equal(t, []common.Severity{common.Critical, common.Info}, settings.AdvisorNotifications.Severities)
		assert.Equal(t, 48*time.Hour, settings.AdvisorHistoryRetention)

		// Empty leaves the stored severities alone.
		settings, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{})
		require.NoError(t, err)
		assert.Equal(t, []common.Severity{common.Critical, common.Info}, settings.AdvisorNotifications.Severities)

		// A severity advisors don't use is rejected.
		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationSeverities: []common.Severity{common.Error, common.Notice},
		})
		require.ErrorContains(t, err, "advisor_notification_severities")
	})

	t.Run("AdvisorNotificationEmailAddresses", func(t *testing.T) {
		settings, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationEmailAddresses: []string{"a@example.com", "b@example.com", "a@example.com"},
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b@example.com"}, settings.AdvisorNotifications.EmailAddresses)

		// Nil leaves the stored recipients alone.
		settings, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{})
		require.NoError(t, err)
		assert.Equal(t, []string{"a@example.com", "b@example.com"}, settings.AdvisorNotifications.EmailAddresses)

		// An empty non-nil slice clears them.
		settings, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationEmailAddresses: []string{},
		})
		require.NoError(t, err)
		assert.Empty(t, settings.AdvisorNotifications.EmailAddresses)

		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationEmailAddresses: []string{"not-an-email"},
		})
		require.ErrorContains(t, err, "invalid address 'not-an-email'")

		// A display name would make the stored list ambiguous for the sender.
		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationEmailAddresses: []string{"DBA <dba@example.com>"},
		})
		require.ErrorContains(t, err, "expected a bare email address")

		tooMany := make([]string, 21)
		for i := range tooMany {
			tooMany[i] = fmt.Sprintf("a%d@example.com", i)
		}
		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
			AdvisorNotificationEmailAddresses: tooMany,
		})
		require.ErrorContains(t, err, "at most 20 addresses are allowed")
	})

	t.Run("Validation", func(t *testing.T) {
		t.Run("AWSPartitions", func(t *testing.T) {
			s := &models.ChangeSettingsParams{
				AWSPartitions: []string{"foo"},
			}
			_, err := models.UpdateSettings(sqlDB, s)
			_, ok := errors.AsType[*models.InvalidArgumentError](err)
			assert.True(t, ok)
			require.EqualError(t, err, `invalid argument: aws_partitions: partition "foo" is invalid`)

			s = &models.ChangeSettingsParams{
				AWSPartitions: []string{"foo", "foo", "foo", "foo", "foo", "foo", "foo", "foo", "foo", "foo", "foo"},
			}
			_, err = models.UpdateSettings(sqlDB, s)
			_, ok = errors.AsType[*models.InvalidArgumentError](err)
			assert.True(t, ok)
			require.EqualError(t, err, `invalid argument: aws_partitions: list is too long`)

			s = &models.ChangeSettingsParams{
				AWSPartitions: []string{"aws", "aws-cn", "aws-cn"},
			}
			settings, err := models.UpdateSettings(sqlDB, s)
			require.NoError(t, err)
			assert.Equal(t, []string{"aws", "aws-cn"}, settings.AWSPartitions)

			// Nil is treated as not changed
			s = &models.ChangeSettingsParams{AWSPartitions: nil}
			settings, err = models.UpdateSettings(sqlDB, s)
			require.NoError(t, err)
			assert.Equal(t, []string{"aws", "aws-cn"}, settings.AWSPartitions)

			// Empty list is treated as reset to default
			s = &models.ChangeSettingsParams{AWSPartitions: []string{}}
			settings, err = models.UpdateSettings(sqlDB, s)
			require.NoError(t, err)
			assert.Equal(t, []string{"aws"}, settings.AWSPartitions)
		})

		t.Run("", func(t *testing.T) {
			mr := models.MetricsResolutions{MR: 500 * time.Millisecond} // 0.5s
			_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				MetricsResolutions: mr,
			})
			var errInvalidArgument *models.InvalidArgumentError
			require.ErrorAs(t, err, &errInvalidArgument)
			require.EqualError(t, err, `invalid argument: mr: minimal resolution is 1s`)

			mr = models.MetricsResolutions{MR: 2*time.Second + (500 * time.Millisecond)} // 2.5s
			_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				MetricsResolutions: mr,
			})
			require.ErrorAs(t, err, &errInvalidArgument)
			require.EqualError(t, err, `invalid argument: mr: should be a natural number of seconds`)

			_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				DataRetention: 90000 * time.Second, // 25h
			})
			require.ErrorAs(t, err, &errInvalidArgument)
			require.EqualError(t, err, `invalid argument: data_retention: should be a natural number of days`)

			_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				DataRetention: 43200 * time.Second, // 12h
			})
			require.ErrorAs(t, err, &errInvalidArgument)
			require.EqualError(t, err, `invalid argument: data_retention: minimal resolution is 24h`)
		})

		t.Run("Updates validation", func(t *testing.T) {
			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableUpdates: new(true),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Updates.Enabled)

			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableUpdates: new(false),
			})

			require.NoError(t, err)
			assert.False(t, *ns.Updates.Enabled)
		})

		t.Run("Telemetry and Advisors validation", func(t *testing.T) {
			// ensure initial default state
			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableTelemetry: new(true),
				EnableAdvisors:  new(true),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.True(t, *ns.Advisors.Enabled)

			// disable telemetry, enable Advisors
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableTelemetry: new(false),
				EnableAdvisors:  new(true),
			})
			require.NoError(t, err)
			assert.False(t, *ns.Telemetry.Enabled)
			assert.True(t, *ns.Advisors.Enabled)

			// disable Advisors, enable Telemetry
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableTelemetry: new(true),
				EnableAdvisors:  new(false),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.False(t, *ns.Advisors.Enabled)

			// enable both
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableAdvisors:  new(true),
				EnableTelemetry: new(true),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.True(t, *ns.Advisors.Enabled)

			// disable Advisors
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableAdvisors: new(false),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.False(t, *ns.Advisors.Enabled)

			// enable Advisors
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableAdvisors: new(true),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.True(t, *ns.Advisors.Enabled)

			// restore initial default state
			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableAdvisors:  new(true),
				EnableTelemetry: new(true),
			})
			require.NoError(t, err)
			assert.True(t, *ns.Telemetry.Enabled)
			assert.True(t, *ns.Advisors.Enabled)
		})

		t.Run("Check that telemetry disabling resets telemetry UUID", func(t *testing.T) {
			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableTelemetry: new(true),
			})
			require.NoError(t, err)

			uuid := "d4331513e0574eab9fe47cbd8a5f2110"
			ns.Telemetry.UUID = uuid
			err = models.SaveSettings(sqlDB, ns)
			require.NoError(t, err)

			ns, err = models.GetSettings(sqlDB)
			require.NoError(t, err)
			assert.Equal(t, uuid, ns.Telemetry.UUID)

			ns, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				EnableTelemetry: new(false),
			})
			require.NoError(t, err)
			assert.Empty(t, ns.Telemetry.UUID)
		})

		t.Run("enable azure discover", func(t *testing.T) {
			s, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAzurediscover: new(false)})
			require.NoError(t, err)
			assert.False(t, *s.Azurediscover.Enabled)

			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAzurediscover: new(true)})
			require.NoError(t, err)
			assert.True(t, *ns.Azurediscover.Enabled)
		})

		t.Run("enable Access Control", func(t *testing.T) {
			s, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAccessControl: new(false)})
			require.NoError(t, err)
			assert.False(t, *s.AccessControl.Enabled)

			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAccessControl: new(true)})
			require.NoError(t, err)
			assert.True(t, *ns.AccessControl.Enabled)
		})

		t.Run("disable percona alerting", func(t *testing.T) {
			s, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAlerting: new(false)})
			require.NoError(t, err)
			assert.False(t, *s.Alerting.Enabled)

			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableAlerting: new(true)})
			require.NoError(t, err)
			assert.True(t, *ns.Alerting.Enabled)
		})

		t.Run("enable OpenManager", func(t *testing.T) {
			s, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableOM: new(false)})
			require.NoError(t, err)
			assert.False(t, s.IsOMEnabled())

			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{EnableOM: new(true)})
			require.NoError(t, err)
			assert.True(t, ns.IsOMEnabled())
		})

		t.Run("Set PMM server ID", func(t *testing.T) {
			t.Run("not set", func(t *testing.T) {
				settings, err := models.GetSettings(sqlDB)
				require.NoError(t, err)
				require.NotNil(t, settings)
				assert.Empty(t, settings.PMMServerID)

				err = models.SetPMMServerID(sqlDB)
				require.NoError(t, err)

				settings, err = models.GetSettings(sqlDB)
				require.NoError(t, err)
				require.NotNil(t, settings)
				assert.NotEmpty(t, settings.PMMServerID)
			})
			t.Run("already set", func(t *testing.T) {
				settings, err := models.GetSettings(sqlDB)
				require.NoError(t, err)
				require.NotNil(t, settings)
				pmmServerID := settings.PMMServerID

				err = models.SetPMMServerID(sqlDB)
				require.NoError(t, err)

				settings, err = models.GetSettings(sqlDB)
				require.NoError(t, err)
				require.NotNil(t, settings)
				assert.Equal(t, pmmServerID, settings.PMMServerID)
			})
		})

		t.Run("ADRE per-mode models", func(t *testing.T) {
			fastModel := "openai/gpt-4o-mini"
			investigationModel := "anthropic/claude-opus-4-6"
			qanInsightsModel := "openai/gpt-4.1"
			ns, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				AdreChatModel:          &fastModel,
				AdreInvestigationModel: &investigationModel,
				AdreQanInsightsModel:   &qanInsightsModel,
			})
			require.NoError(t, err)
			assert.Equal(t, fastModel, ns.Adre.ChatModel)
			assert.Equal(t, investigationModel, ns.Adre.InvestigationModel)
			assert.Equal(t, qanInsightsModel, ns.Adre.QanInsightsModel)

			invalid := "bad\nmodel"
			_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				AdreChatModel: &invalid,
			})
			var errInvalidArgument *models.InvalidArgumentError
			assert.True(t, errors.As(err, &errInvalidArgument))
			assert.Contains(t, err.Error(), "chat_model: contains invalid control characters")

			_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{
				AdreQanInsightsModel: &invalid,
			})
			assert.True(t, errors.As(err, &errInvalidArgument))
			assert.Contains(t, err.Error(), "qan_insights_model: contains invalid control characters")
		})
	})
}

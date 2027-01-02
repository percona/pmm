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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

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
			Otel: models.OtelSettings{
				CollectorEnabled:    new(true),
				LogsRetentionDays:   7,
				TracesRetentionDays: 7,
				MaxDiskGB:           100,
			},
		}
		expected.AdvisorNotifications.Severities = models.DefaultAdvisorNotificationSeverities()
		// stored by the startup migration, see TestKeyCheckRefusesAnotherKey
		assert.NotEmpty(t, actual.EncryptionKeyCheck)
		expected.EncryptionKeyCheck = actual.EncryptionKeyCheck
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
			Otel:                    models.OtelSettings{LogsRetentionDays: 7, TracesRetentionDays: 7, MaxDiskGB: 100},
		}
		expected.AdvisorNotifications.Severities = models.DefaultAdvisorNotificationSeverities()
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
	})

	// These change the OTEL settings that the subtests above expect, so they run last.
	t.Run("otel defaults on upgrade", func(t *testing.T) {
		_, err := sqlDB.ExecContext(t.Context(), `UPDATE settings SET settings = settings - 'otel'`)
		require.NoError(t, err)
		settings, err := models.GetSettings(sqlDB)
		require.NoError(t, err)
		assert.False(t, settings.IsOtelCollectorEnabled())

		testdb.SetupDB(t, sqlDB, models.SkipFixtures, nil)
		settings, err = models.GetSettings(sqlDB)
		require.NoError(t, err)
		assert.True(t, settings.IsOtelCollectorEnabled())
		assert.Equal(t, models.OtelSettings{
			CollectorEnabled:    new(true),
			LogsRetentionDays:   7,
			TracesRetentionDays: 7,
			MaxDiskGB:           100,
		}, settings.Otel)
	})

	t.Run("otel retention change keeps collector_enabled", func(t *testing.T) {
		_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{CollectorEnabled: new(true)}})
		require.NoError(t, err)
		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{LogsRetentionDays: new(uint32(3))}})
		require.NoError(t, err)
		settings, err := models.GetSettings(sqlDB)
		require.NoError(t, err)
		assert.True(t, settings.IsOtelCollectorEnabled())
		assert.Equal(t, uint32(3), settings.Otel.LogsRetentionDays)
		assert.Equal(t, uint32(7), settings.Otel.TracesRetentionDays)
	})

	t.Run("otel disk pause", func(t *testing.T) {
		settings, err := models.GetSettings(sqlDB)
		require.NoError(t, err)
		assert.True(t, settings.IsOtelDiskPauseEnabled(), "unset means on")

		_, err = models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{DiskPauseEnabled: new(false)}})
		require.NoError(t, err)
		settings, err = models.GetSettings(sqlDB)
		require.NoError(t, err)
		assert.False(t, settings.IsOtelDiskPauseEnabled())
	})

	t.Run("otel values out of range", func(t *testing.T) {
		for _, tc := range []struct {
			params models.ChangeOtelParams
			want   string
		}{
			{models.ChangeOtelParams{LogsRetentionDays: new(uint32(0))}, "invalid argument: otel.logs_retention_days: should be between 1 and 365"},
			{models.ChangeOtelParams{TracesRetentionDays: new(uint32(366))}, "invalid argument: otel.traces_retention_days: should be between 1 and 365"},
			{models.ChangeOtelParams{MaxDiskGB: new(uint32(0))}, "invalid argument: otel.max_disk_gb: should be at least 1"},
		} {
			_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &tc.params})
			_, ok := errors.AsType[*models.InvalidArgumentError](err)
			assert.True(t, ok, "%T", err)
			require.EqualError(t, err, tc.want)
		}

		_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{
			LogsRetentionDays: new(uint32(1)), TracesRetentionDays: new(uint32(365)), MaxDiskGB: new(uint32(1)),
		}})
		require.NoError(t, err)
	})

	t.Run("otel mask rules", func(t *testing.T) {
		change := func(names, patterns []string) error {
			_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{
				MaskNames: names, MaskPatterns: patterns,
			}})
			return err
		}
		check := func(names, patterns []string) {
			t.Helper()

			settings, err := models.GetSettings(sqlDB)
			require.NoError(t, err)
			assert.Equal(t, names, settings.Otel.MaskNames)
			assert.Equal(t, patterns, settings.Otel.MaskPatterns)
		}

		require.NoError(t, change([]string{"x-license", "badge_no", "x-license"}, []string{`EMP-\d{6}$`}))
		check([]string{"badge_no", "x-license"}, []string{`EMP-\d{6}$`})
		_, err := models.UpdateSettings(sqlDB, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{MaxDiskGB: new(uint32(2))}})
		require.NoError(t, err)
		check([]string{"badge_no", "x-license"}, []string{`EMP-\d{6}$`})

		// 2 names are stored, so 49 patterns are too many together with them.
		many := make([]string, 49)
		for i := range many {
			many[i] = fmt.Sprintf("P-%d", i)
		}
		for _, tc := range []struct {
			names, patterns []string
			want            string
		}{
			{[]string{"a b"}, nil, "invalid argument: otel mask rules: name 'a b': should be 2 to 64 letters, digits, '_', '-' or '.'"},
			{nil, []string{"EMP-("}, "invalid argument: otel mask rules: pattern 'EMP-(': missing closing )"},
			{nil, []string{"x*"}, "invalid argument: otel mask rules: pattern 'x*': should not match an empty text"},
			{nil, many, "invalid argument: otel mask rules: should be at most 50 names and patterns together"},
		} {
			err := change(tc.names, tc.patterns)
			_, ok := errors.AsType[*models.InvalidArgumentError](err)
			assert.True(t, ok, "%T", err)
			require.EqualError(t, err, tc.want)
			check([]string{"badge_no", "x-license"}, []string{`EMP-\d{6}$`})
		}

		require.NoError(t, change([]string{}, nil))
		check([]string{}, []string{`EMP-\d{6}$`})
		require.NoError(t, change(nil, []string{}))
		check([]string{}, []string{})
	})

	t.Run("otel state", func(t *testing.T) {
		state, err := models.GetOtelState(sqlDB)
		require.NoError(t, err)
		assert.Equal(t, &models.OtelState{}, state)

		want := &models.OtelState{
			PauseReason:     models.OtelPausedByDatasource,
			DiskPaused:      true,
			DiskUsedPercent: 81,
			EvaluatedAt:     new(time.Date(2026, 10, 10, 1, 2, 3, 0, time.UTC)),
		}
		require.NoError(t, models.SaveOtelState(sqlDB, want, nil))
		state, err = models.GetOtelState(sqlDB)
		require.NoError(t, err)
		assert.WithinDuration(t, *want.EvaluatedAt, *state.EvaluatedAt, 0)
		state.EvaluatedAt = want.EvaluatedAt
		assert.Equal(t, want, state)
	})

	t.Run("otel on needs a new check", func(t *testing.T) {
		set := func(q reform.DBTX, on bool) {
			_, err := models.UpdateSettings(q, &models.ChangeSettingsParams{Otel: &models.ChangeOtelParams{CollectorEnabled: new(on)}})
			require.NoError(t, err)
		}
		checked := func(q reform.DBTX) bool {
			state, err := models.GetOtelState(q)
			require.NoError(t, err)
			return state.EvaluatedAt != nil
		}
		set(sqlDB, true)
		save := func(checkedBefore *time.Time) *time.Time {
			state := &models.OtelState{DiskUsedPercent: 42, EvaluatedAt: new(models.Now())}
			require.NoError(t, models.SaveOtelState(sqlDB, state, checkedBefore))
			return state.EvaluatedAt
		}
		before, err := models.GetOtelState(sqlDB)
		require.NoError(t, err)
		first := save(before.EvaluatedAt)
		require.NotNil(t, first)

		// PMM Server sets it again at each start when the variable for it is there.
		set(sqlDB, true)
		assert.True(t, checked(sqlDB))
		set(sqlDB, false)
		assert.True(t, checked(sqlDB))

		tx, err := sqlDB.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		set(tx, true)
		assert.False(t, checked(tx))
		require.NoError(t, tx.Rollback())
		assert.True(t, checked(sqlDB))

		set(sqlDB, true)
		state, err := models.GetOtelState(sqlDB)
		require.NoError(t, err)
		assert.Equal(t, &models.OtelState{DiskUsedPercent: 42}, state)

		// A check that began before doesn't count.
		assert.Nil(t, save(first))
		assert.False(t, checked(sqlDB))
		second := save(nil)
		require.NotNil(t, second)
		assert.NotNil(t, save(second))
		assert.True(t, checked(sqlDB))
	})
}

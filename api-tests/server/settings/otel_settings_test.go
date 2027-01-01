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

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	server "github.com/percona/pmm/api/server/v1/json/client/server_service"
)

func TestOtelSettings(t *testing.T) {
	getOtel := func(t *testing.T) *server.GetSettingsOKBodySettingsOtel {
		t.Helper()

		res, err := serverClient.Default.ServerService.GetSettings(&server.GetSettingsParams{
			Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		require.NotNil(t, res.Payload.Settings.Otel)

		return res.Payload.Settings.Otel
	}

	initial := getOtel(t)
	t.Cleanup(func() {
		_, err := serverClient.Default.ServerService.ChangeSettings(&server.ChangeSettingsParams{
			Body: server.ChangeSettingsBody{
				Otel: &server.ChangeSettingsParamsBodyOtel{
					CollectorEnabled:    &initial.CollectorEnabled,
					LogsRetentionDays:   &initial.LogsRetentionDays,
					TracesRetentionDays: &initial.TracesRetentionDays,
					MaxDiskGb:           &initial.MaxDiskGb,
					DiskPauseEnabled:    &initial.DiskPauseEnabled,
					MaskNames:           &server.ChangeSettingsParamsBodyOtelMaskNames{Values: initial.MaskNames},
					MaskPatterns:        &server.ChangeSettingsParamsBodyOtelMaskPatterns{Values: initial.MaskPatterns},
				},
			},
			Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		assert.Equal(t, initial, getOtel(t))
	})

	t.Run("Get", func(t *testing.T) {
		assert.GreaterOrEqual(t, initial.LogsRetentionDays, int64(1))
		assert.LessOrEqual(t, initial.LogsRetentionDays, int64(365))
		assert.GreaterOrEqual(t, initial.TracesRetentionDays, int64(1))
		assert.LessOrEqual(t, initial.TracesRetentionDays, int64(365))
		assert.GreaterOrEqual(t, initial.MaxDiskGb, int64(1))
	})

	t.Run("ChangeOneField", func(t *testing.T) {
		res, err := serverClient.Default.ServerService.ChangeSettings(&server.ChangeSettingsParams{
			Body: server.ChangeSettingsBody{
				Otel: &server.ChangeSettingsParamsBodyOtel{LogsRetentionDays: new(int64(3))},
			},
			Context: pmmapitests.Context,
		})
		require.NoError(t, err)
		require.NotNil(t, res.Payload.Settings.Otel)
		assert.Equal(t, int64(3), res.Payload.Settings.Otel.LogsRetentionDays)

		expected := *initial
		expected.LogsRetentionDays = 3
		assert.Equal(t, &expected, getOtel(t))
	})

	t.Run("MaskRules", func(t *testing.T) {
		change := func(names, patterns []string) error {
			_, err := serverClient.Default.ServerService.ChangeSettings(&server.ChangeSettingsParams{
				Body: server.ChangeSettingsBody{Otel: &server.ChangeSettingsParamsBodyOtel{
					MaskNames:    &server.ChangeSettingsParamsBodyOtelMaskNames{Values: names},
					MaskPatterns: &server.ChangeSettingsParamsBodyOtelMaskPatterns{Values: patterns},
				}},
				Context: pmmapitests.Context,
			})
			return err
		}

		require.NoError(t, change([]string{"badge_no"}, []string{`EMP-\d{6}$`}))
		stored := getOtel(t)
		assert.Equal(t, []string{"badge_no"}, stored.MaskNames)
		assert.Equal(t, []string{`EMP-\d{6}$`}, stored.MaskPatterns)

		pmmapitests.AssertAPIErrorf(t, change([]string{"badge_no"}, []string{"EMP-("}), 400, codes.InvalidArgument,
			"Invalid argument: otel mask rules: pattern 'EMP-(': missing closing ).")
		assert.Equal(t, stored, getOtel(t))

		require.NoError(t, change([]string{}, []string{}))
		stored = getOtel(t)
		assert.Empty(t, stored.MaskNames)
		assert.Empty(t, stored.MaskPatterns)
	})

	t.Run("RetentionOutOfRange", func(t *testing.T) {
		before := getOtel(t)

		res, err := serverClient.Default.ServerService.ChangeSettings(&server.ChangeSettingsParams{
			Body: server.ChangeSettingsBody{
				Otel: &server.ChangeSettingsParamsBodyOtel{LogsRetentionDays: new(int64(0))},
			},
			Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "otel.logs_retention_days")
		assert.Empty(t, res)
		assert.Equal(t, before, getOtel(t))
	})
}

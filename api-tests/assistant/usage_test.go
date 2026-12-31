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

package assistant

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

// TestUsage checks who can read which usage. It sends no request to the model provider, so the numbers are those of the server.
func TestUsage(t *testing.T) {
	admin := newClient(pmmapitests.BaseURL)
	viewer := newClient(newViewer(t, "assistant-usage"))

	settings, err := admin.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
	require.NoError(t, err)

	t.Run("own", func(t *testing.T) {
		res, err := viewer.GetMyUsage(&assistantService.GetMyUsageParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, &assistantService.GetMyUsageOKBody{
			TokensToday:     "0",
			DailyTokenLimit: settings.Payload.Settings.DailyTokenLimit,
			Enforced:        settings.Payload.Settings.EnforceDailyTokenLimit,
		}, res.Payload)
	})

	t.Run("of all users", func(t *testing.T) {
		_, err := viewer.GetUsage(&assistantService.GetUsageParams{Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusForbidden, codes.PermissionDenied, "Access denied")

		res, err := admin.GetUsage(&assistantService.GetUsageParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		require.NotNil(t, res.Payload.Total)
		assert.NotNil(t, res.Payload.ByUser)
		assert.NotNil(t, res.Payload.ByModel)
		now := time.Now().UTC()
		for _, day := range res.Payload.ByDay {
			assert.LessOrEqual(t, day.Day, now.Format(time.DateOnly))
			assert.GreaterOrEqual(t, day.Day, now.AddDate(0, 0, -30).Format(time.DateOnly))
		}
	})

	t.Run("days without use", func(t *testing.T) {
		res, err := admin.GetUsage(&assistantService.GetUsageParams{From: new("2020-01-01"), To: new("2020-01-31"), Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, &assistantService.GetUsageOKBody{
			Total:   &assistantService.GetUsageOKBodyTotal{Requests: "0", RequestsWithoutCost: "0", InputTokens: "0", CachedTokens: "0", OutputTokens: "0"},
			ByUser:  []*assistantService.GetUsageOKBodyByUserItems0{},
			ByModel: []*assistantService.GetUsageOKBodyByModelItems0{},
			ByDay:   []*assistantService.GetUsageOKBodyByDayItems0{},
		}, res.Payload)
	})

	t.Run("invalid days", func(t *testing.T) {
		_, err := admin.GetUsage(&assistantService.GetUsageParams{From: new("yesterday"), Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "A day must be a date such as 2026-12-30.")
		_, err = admin.GetUsage(&assistantService.GetUsageParams{From: new("2020-01-02"), To: new("2020-01-01"), Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "The first day can't be after the last one.")
	})
}

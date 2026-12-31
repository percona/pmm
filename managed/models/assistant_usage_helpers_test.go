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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestAssistantUsage(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	day := func(n int) time.Time { return time.Date(2026, time.December, n, 0, 0, 0, 0, time.UTC) }
	cleanup := func(t *testing.T) {
		t.Helper()

		t.Cleanup(func() {
			_, err := db.DeleteFrom(models.AssistantUsageView, "")
			require.NoError(t, err)
		})
	}

	t.Run("Add", func(t *testing.T) {
		cleanup(t)
		for _, usage := range []models.AssistantUsage{
			{Login: "al", Requests: 1, RequestsWithoutCost: 1},
			{Login: "al", Requests: 1, InputTokens: 10, CachedTokens: 4, OutputTokens: 2, Cost: new(0.1)},
			{Login: "alice", Requests: 1, InputTokens: 20, CachedTokens: 5, OutputTokens: 3, Cost: new(0.2)},
			{Login: "alice", Requests: 1, RequestsWithoutCost: 1, InputTokens: 1},
		} {
			usage.UserID, usage.Day, usage.Model = alice, day(30), "m1"
			require.NoError(t, models.AddAssistantUsage(q, &usage))
		}
		for _, usage := range []models.AssistantUsage{
			{UserID: alice, Day: day(30), Model: "m2"},
			{UserID: alice, Day: day(29), Model: "m1"},
			{UserID: bob, Day: day(30), Model: "m1"},
		} {
			usage.Requests, usage.RequestsWithoutCost, usage.InputTokens = 1, 1, 100
			require.NoError(t, models.AddAssistantUsage(q, &usage))
		}

		found, err := models.FindAssistantUsage(q, day(30), day(30))
		require.NoError(t, err)
		assert.Equal(t, []*models.AssistantUsage{
			{
				UserID: alice, Login: "alice", Day: day(30), Model: "m1", Requests: 4, RequestsWithoutCost: 2,
				InputTokens: 31, CachedTokens: 9, OutputTokens: 5, Cost: new(0.3),
			},
			{UserID: alice, Day: day(30), Model: "m2", Requests: 1, RequestsWithoutCost: 1, InputTokens: 100},
			{UserID: bob, Day: day(30), Model: "m1", Requests: 1, RequestsWithoutCost: 1, InputTokens: 100},
		}, found)

		for name, tt := range map[string]struct {
			userID int
			day    time.Time
			want   int64
		}{
			"AllModels":    {alice, day(30), 136},
			"OtherDay":     {alice, day(29), 100},
			"OtherUser":    {bob, day(30), 100},
			"WithoutUsage": {bob, day(29), 0},
		} {
			tokens, err := models.CountAssistantTokens(q, tt.userID, tt.day)
			require.NoError(t, err)
			assert.Equal(t, tt.want, tokens, name)
		}
	})

	t.Run("AddAtOnce", func(t *testing.T) {
		cleanup(t)
		const requests = 20
		var wg sync.WaitGroup
		for range requests {
			wg.Go(func() {
				assert.NoError(t, models.AddAssistantUsage(q, &models.AssistantUsage{
					UserID: alice, Login: "alice", Day: day(30), Model: "m1", Requests: 1, InputTokens: 5, Cost: new(0.1),
				}))
			})
		}
		wg.Wait()

		found, err := models.FindAssistantUsage(q, day(30), day(30))
		require.NoError(t, err)
		assert.Equal(t, []*models.AssistantUsage{
			{UserID: alice, Login: "alice", Day: day(30), Model: "m1", Requests: requests, InputTokens: 100, Cost: new(2.0)},
		}, found)
	})

	t.Run("RangeAndCleanup", func(t *testing.T) {
		cleanup(t)
		days := func(from, to int) []int {
			usage, err := models.FindAssistantUsage(q, day(from), day(to))
			require.NoError(t, err)
			res := make([]int, 0, len(usage))
			for _, u := range usage {
				res = append(res, u.Day.Day())
			}
			return res
		}
		for _, n := range []int{4, 1, 3, 2} {
			require.NoError(t, models.AddAssistantUsage(q, &models.AssistantUsage{UserID: alice, Day: day(n), Model: "m1", Requests: 1}))
		}
		assert.Equal(t, []int{2, 3}, days(2, 3))
		assert.Empty(t, days(3, 2))

		// The day that olderThan is in stays.
		require.NoError(t, models.CleanupOldAssistantUsage(q, day(3).Add(23*time.Hour)))
		assert.Equal(t, []int{3, 4}, days(1, 31))
	})
}

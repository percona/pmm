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

package clean

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestAssistantCleaner(t *testing.T) {
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	const day = 24 * time.Hour
	for title, age := range map[models.AssistantText]time.Duration{"old": 91 * day, "new": 89 * day} {
		require.NoError(t, db.Insert(&models.AssistantConversation{
			ID: string(title), UserID: 7, Title: title, CreatedAt: models.Now().Add(-200 * day), UpdatedAt: models.Now().Add(-age),
		}))
		require.NoError(t, db.Insert(&models.AssistantPage{
			ID: string(title), UserID: 7, Title: title, CreatedAt: models.Now().Add(-200 * day), UpdatedAt: models.Now().Add(-age),
		}))
		require.NoError(t, models.AddAssistantUsage(db.Querier, &models.AssistantUsage{
			UserID: 7, Day: models.Now().Add(-age), Model: string(title), Requests: 1,
		}))
	}

	// Two passes, as after a change of the leader.
	for range 2 {
		NewAssistant(db).cleanup(t.Context(), logrus.WithField("component", "test"))

		conversations, err := models.FindAssistantConversations(db.Querier, 7, "", 0, 0)
		require.NoError(t, err)
		require.Len(t, conversations, 1)
		assert.Equal(t, "new", conversations[0].ID)
		pages, err := models.FindAssistantPages(db.Querier, 7)
		require.NoError(t, err)
		require.Len(t, pages, 1)
		assert.Equal(t, "new", pages[0].ID)
		usage, err := models.FindAssistantUsage(db.Querier, models.Now().Add(-200*day), models.Now())
		require.NoError(t, err)
		require.Len(t, usage, 1)
		assert.Equal(t, "new", usage[0].Model)
	}
}

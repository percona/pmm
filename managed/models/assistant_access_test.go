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
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

const (
	alice = 7
	bob   = 8
)

// newAssistantViewer returns a user with the role Viewer whom Access Roles don't limit.
func newAssistantViewer(userID int) models.AssistantUser {
	return models.AssistantUser{ID: userID, Filters: models.AssistantNoFilters, Role: models.AssistantRoleViewer}
}

func TestNewAssistantFilters(t *testing.T) {
	t.Parallel()

	for want, filters := range map[models.AssistantFilters][]string{
		models.AssistantNoFilters:   nil,
		`["{a=\"1\"}"]`:             {`{a="1"}`, `{a="1"}`},
		`["{a=\"1\"}","{b=\"2\"}"]`: {`{b="2"}`, `{a="1"}`, `{b="2"}`},
	} {
		got, err := models.NewAssistantFilters(filters)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}

	filters := []string{"b", "a"}
	_, err := models.NewAssistantFilters(filters)
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a"}, filters)
}

// TestAssistantLimitsUnderConcurrency saves things of one user at the same time, each in its own transaction.
func TestAssistantLimitsUnderConcurrency(t *testing.T) {
	const requests = 10
	db := reform.NewDB(testdb.Open(t, models.SkipFixtures, nil), postgresql.Dialect, nil)
	user := newAssistantViewer(alice)

	// run starts all requests together and returns how many fail with want; no other error is allowed.
	run := func(t *testing.T, want error, save func(tx *reform.TX) error) int {
		t.Helper()

		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, requests)
		for i := range requests {
			wg.Go(func() {
				<-start
				errs[i] = db.InTransaction(save)
			})
		}
		close(start)
		wg.Wait()

		refused := 0
		for _, err := range errs {
			if want != nil && errors.Is(err, want) {
				refused++
				continue
			}
			require.NoError(t, err)
		}
		return refused
	}
	count := func(t *testing.T, view reform.View) int {
		t.Helper()

		n, err := db.Count(view, "")
		require.NoError(t, err)
		return n
	}
	savePin := func(tx *reform.TX) error {
		_, err := models.CreateAssistantPin(tx, alice, "T", `{"type":"stat"}`)
		return err
	}

	t.Run("Pins", func(t *testing.T) {
		assert.Zero(t, run(t, nil, savePin))
		pins, err := models.FindAssistantPins(db.Querier, alice)
		require.NoError(t, err)
		require.Len(t, pins, requests)
		for i, pin := range pins {
			assert.Equal(t, i, pin.Position)
		}

		for range models.MaxAssistantPins - requests - 1 {
			require.NoError(t, db.InTransaction(savePin))
		}
		assert.Equal(t, requests-1, run(t, models.ErrAssistantPinsFull, savePin))
		assert.Equal(t, models.MaxAssistantPins, count(t, models.AssistantPinTable))
	})

	t.Run("Investigations", func(t *testing.T) {
		save := func(tx *reform.TX) error {
			return models.CreateAssistantInvestigation(tx, user, &models.AssistantInvestigation{Title: "T", ServiceNames: []string{}})
		}
		for range models.MaxAssistantInvestigations - 1 {
			require.NoError(t, db.InTransaction(save))
		}
		assert.Equal(t, requests-1, run(t, models.ErrAssistantInvestigationsFull, save))
		assert.Equal(t, models.MaxAssistantInvestigations, count(t, models.AssistantInvestigationTable))
	})

	t.Run("Conversations", func(t *testing.T) {
		save := func(tx *reform.TX) error {
			_, err := models.CreateAssistantConversation(tx, user, uuid.NewString(), "T", nil)
			return err
		}
		for range models.MaxAssistantConversations - 1 {
			require.NoError(t, db.InTransaction(save))
		}
		assert.Zero(t, run(t, nil, save))
		assert.Equal(t, models.MaxAssistantConversations, count(t, models.AssistantConversationTable))
	})

	t.Run("SameConversation", func(t *testing.T) {
		require.NoError(t, models.DeleteAssistantConversations(db.Querier, alice))
		id := uuid.NewString()
		assert.Zero(t, run(t, nil, func(tx *reform.TX) error {
			_, err := models.CreateAssistantConversation(tx, user, id, "T", newAssistantExchange("e1", "q", "a"))
			return err
		}))
		assert.Equal(t, 1, count(t, models.AssistantConversationTable))
		assert.Equal(t, 2, count(t, models.AssistantMessageTable))
	})
}

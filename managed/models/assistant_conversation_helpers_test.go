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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func newAssistantExchange(exchangeID, question, answer string) []*models.AssistantMessage {
	return []*models.AssistantMessage{
		{
			ExchangeID:  exchangeID,
			Role:        models.AssistantMessageRoleUser,
			Parts:       models.AssistantText(`[{"type":"text","text":"` + question + `"}]`),
			APIMessages: `[]`,
			SearchText:  models.AssistantText(question),
		},
		{
			ExchangeID:  exchangeID,
			Role:        models.AssistantMessageRoleAssistant,
			Parts:       models.AssistantText(`[{"type":"text","text":"` + answer + `"}]`),
			APIMessages: models.AssistantText(`[{"role":"assistant","content":"` + answer + `"}]`),
		},
	}
}

func TestAssistantConversations(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	save := func(user models.AssistantUser, id string, title models.AssistantText, messages ...*models.AssistantMessage) (*models.AssistantConversation, error) {
		var c *models.AssistantConversation
		err := db.InTransaction(func(tx *reform.TX) error {
			var err error
			c, err = models.CreateAssistantConversation(tx, user, id, title, messages)
			return err
		})
		return c, err
	}
	create := func(t *testing.T, userID int, title models.AssistantText, messages ...*models.AssistantMessage) *models.AssistantConversation {
		t.Helper()

		c, err := save(newAssistantViewer(userID), uuid.NewString(), title, messages...)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := db.Exec("DELETE FROM assistant_conversations")
			require.NoError(t, err)
		})
		return c
	}
	appendMessages := func(userID int, id string, position int, messages ...*models.AssistantMessage) error {
		return db.InTransaction(func(tx *reform.TX) error {
			_, err := models.AppendAssistantMessages(tx, newAssistantViewer(userID), id, position, messages)
			return err
		})
	}
	setUpdatedAt := func(t *testing.T, id string, updatedAt time.Time) {
		t.Helper()

		_, err := db.Exec("UPDATE assistant_conversations SET updated_at = $1 WHERE id = $2", updatedAt, id)
		require.NoError(t, err)
	}
	// texts returns the parts of the saved messages, in the order of the chat.
	texts := func(t *testing.T, id string) []string {
		t.Helper()

		messages, err := models.FindAssistantMessages(q, id)
		require.NoError(t, err)
		res := make([]string, 0, len(messages))
		for i, m := range messages {
			assert.Equal(t, i, m.Position)
			res = append(res, string(m.Parts))
		}
		return res
	}
	titles := func(t *testing.T, userID int, search models.AssistantText, pageIndex, pageSize int) []string {
		t.Helper()

		conversations, err := models.FindAssistantConversations(q, userID, search, pageIndex, pageSize)
		require.NoError(t, err)
		res := make([]string, 0, len(conversations))
		for _, c := range conversations {
			res = append(res, string(c.Title))
		}
		return res
	}
	text := func(s string) string { return `[{"type":"text","text":"` + s + `"}]` }

	t.Run("CreateAndFind", func(t *testing.T) {
		c := create(t, alice, "Slow queries", newAssistantExchange("e1", "why?", "because")...)
		assert.Equal(t, alice, c.UserID)
		assert.Equal(t, c.CreatedAt, c.UpdatedAt)

		found, err := models.FindAssistantConversation(q, alice, c.ID)
		require.NoError(t, err)
		assert.Equal(t, c, found)
		assert.Equal(t, []string{text("why?"), text("because")}, texts(t, c.ID))
	})

	t.Run("AnotherUser", func(t *testing.T) {
		c := create(t, alice, "Slow queries", newAssistantExchange("e1", "why?", "because")...)
		want := fmt.Sprintf("assistant conversation %s: not found", c.ID)

		_, err := models.FindAssistantConversation(q, bob, c.ID)
		require.ErrorIs(t, err, models.ErrNotFound)
		require.EqualError(t, err, want)
		require.EqualError(t, appendMessages(bob, c.ID, 2, newAssistantExchange("e2", "mine", "no")...), want)
		require.EqualError(t, models.DeleteAssistantConversation(q, bob, c.ID), want)
		err = db.InTransaction(func(tx *reform.TX) error {
			_, err := models.RenameAssistantConversation(tx, bob, c.ID, "Mine")
			return err
		})
		require.EqualError(t, err, want)
		require.NoError(t, models.DeleteAssistantConversations(q, bob))

		assert.Empty(t, titles(t, bob, "", 0, 0))
		assert.Empty(t, titles(t, bob, "why", 0, 0))
		assert.Equal(t, []string{"Slow queries"}, titles(t, alice, "", 0, 0))
		assert.Len(t, texts(t, c.ID), 2)
	})

	t.Run("ListAndSearch", func(t *testing.T) {
		now := models.Now()
		slow := create(t, alice, "Slow queries", newAssistantExchange("e1", "why is 100% of the load on ORDERS?", "the index")...)
		disk := create(t, alice, "Disk_space", newAssistantExchange("e1", "how much?", "a lot")...)
		create(t, bob, "Slow queries")
		setUpdatedAt(t, slow.ID, now.Add(-time.Hour))
		setUpdatedAt(t, disk.ID, now.Add(-2*time.Hour))

		assert.Equal(t, []string{"Slow queries", "Disk_space"}, titles(t, alice, "", 0, 0))
		assert.Equal(t, []string{"Slow queries"}, titles(t, alice, "", 0, 1))
		assert.Equal(t, []string{"Disk_space"}, titles(t, alice, "", 1, 1))
		for search, want := range map[models.AssistantText][]string{
			"sLoW":   {"Slow queries"},
			"orders": {"Slow queries"},
			"100%":   {"Slow queries"},
			"%":      {"Slow queries"},
			"_":      {"Disk_space"},
			// The answers are not searched.
			"index": {},
		} {
			assert.Equal(t, want, titles(t, alice, search, 0, 0), string(search))
			count, err := models.CountAssistantConversations(q, alice, search)
			require.NoError(t, err)
			assert.Equal(t, len(want), count, string(search))
		}
	})

	t.Run("Append", func(t *testing.T) {
		c := create(t, alice, "Slow queries", newAssistantExchange("e1", "q1", "a1")...)
		old := models.Now().Add(-time.Hour)
		setUpdatedAt(t, c.ID, old)

		// The second request is a retry of the first one.
		for range 2 {
			require.NoError(t, appendMessages(alice, c.ID, 2, newAssistantExchange("e2", "q2", "a2")...))
			assert.Equal(t, []string{text("q1"), text("a1"), text("q2"), text("a2")}, texts(t, c.ID))
		}
		found, err := models.FindAssistantConversation(q, alice, c.ID)
		require.NoError(t, err)
		assert.WithinDuration(t, models.Now(), found.UpdatedAt, time.Minute)

		// A new answer of the same exchange takes the place of the old one.
		require.NoError(t, appendMessages(alice, c.ID, 2, newAssistantExchange("e2", "q2", "better")...))
		want := []string{text("q1"), text("a1"), text("q2"), text("better")}
		assert.Equal(t, want, texts(t, c.ID))

		// Another tab continued the chat: nothing of these requests is saved, also when it asks the same question.
		for name, messages := range map[string][]*models.AssistantMessage{
			"SameQuestion":            newAssistantExchange("e3", "q2", "other"),
			"AnswerOfAnotherExchange": {newAssistantExchange("e2", "q2", "a2")[0], newAssistantExchange("e3", "q2", "other")[1]},
			"AnotherQuestion":         newAssistantExchange("e2", "q3", "other"),
			"AnswerFirst":             newAssistantExchange("e2", "q2", "other")[1:],
		} {
			require.ErrorIs(t, appendMessages(alice, c.ID, 2, messages...), models.ErrAssistantConversationChanged, name)
			assert.Equal(t, want, texts(t, c.ID), name)
		}
		require.ErrorIs(t, appendMessages(alice, c.ID, 5, newAssistantExchange("e3", "q3", "a3")...), models.ErrAssistantPositionGap)
		assert.Equal(t, want, texts(t, c.ID))
	})

	t.Run("CreateAgain", func(t *testing.T) {
		c := create(t, alice, "Slow queries", newAssistantExchange("e1", "q1", "a1")...)
		require.NoError(t, appendMessages(alice, c.ID, 2, newAssistantExchange("e2", "q2", "a2")...))

		again, err := save(newAssistantViewer(alice), c.ID, "Another title", newAssistantExchange("e1", "q1", "better")...)
		require.NoError(t, err)
		assert.Equal(t, models.AssistantText("Slow queries"), again.Title)
		assert.Equal(t, c.CreatedAt, again.CreatedAt)
		want := []string{text("q1"), text("better"), text("q2"), text("a2")}
		assert.Equal(t, want, texts(t, c.ID))

		_, err = save(newAssistantViewer(alice), c.ID, "Slow queries", newAssistantExchange("e3", "q1", "a1")...)
		require.ErrorIs(t, err, models.ErrAssistantConversationChanged)
		_, err = save(newAssistantViewer(bob), c.ID, "Slow queries", newAssistantExchange("e1", "q1", "bob")...)
		require.ErrorIs(t, err, models.ErrAssistantConversationTaken)
		assert.Equal(t, want, texts(t, c.ID))
		assert.Equal(t, []string{"Slow queries"}, titles(t, alice, "", 0, 0))
		assert.Empty(t, titles(t, bob, "", 0, 0))
	})

	t.Run("MixedAccess", func(t *testing.T) {
		user := models.AssistantUser{ID: alice, Filters: `["a"]`, Role: models.AssistantRoleEditor}
		for name, other := range map[string]models.AssistantUser{
			"Filters": {ID: alice, Filters: models.AssistantNoFilters, Role: models.AssistantRoleEditor},
			"Role":    {ID: alice, Filters: `["a"]`, Role: models.AssistantRoleViewer},
		} {
			c, err := save(user, uuid.NewString(), "Chat", newAssistantExchange("e1", "q1", "a1")...)
			require.NoError(t, err)
			for position, step := range []struct {
				user models.AssistantUser
				want bool
			}{{user, false}, {other, true}, {user, true}} {
				err = db.InTransaction(func(tx *reform.TX) error {
					_, err := models.AppendAssistantMessages(tx, step.user, c.ID, position+2, newAssistantExchange("e2", "q2", "a2")[:1])
					return err
				})
				require.NoError(t, err)
				found, err := models.FindAssistantConversation(q, alice, c.ID)
				require.NoError(t, err)
				assert.Equal(t, step.want, found.MixedAccess, name)
				assert.Equal(t, models.AssistantUser{ID: found.UserID, Filters: found.UserFilters, Role: found.UserRole}, user, name)
			}
		}
	})

	t.Run("Limits", func(t *testing.T) {
		c := create(t, alice, "Slow queries")
		messages := make([]*models.AssistantMessage, 0, models.MaxAssistantMessages)
		for range models.MaxAssistantMessages / 2 {
			messages = append(messages, newAssistantExchange("e1", "q", "a")...)
		}
		require.NoError(t, appendMessages(alice, c.ID, 0, messages...))
		require.ErrorIs(t, appendMessages(alice, c.ID, models.MaxAssistantMessages, newAssistantExchange("e1", "q", "a")...),
			models.ErrAssistantConversationFull)
		assert.Len(t, texts(t, c.ID), models.MaxAssistantMessages)

		c = create(t, alice, "Slow queries")
		half := strings.Repeat("a", models.MaxAssistantConversationBytes/2)
		require.NoError(t, appendMessages(alice, c.ID, 0, newAssistantExchange("e1", "q", half)[0]))
		require.ErrorIs(t, appendMessages(alice, c.ID, 1, newAssistantExchange("e1", "q", half)[1]), models.ErrAssistantConversationFull)
	})

	t.Run("OldestAreRemoved", func(t *testing.T) {
		now := models.Now()
		_, err := db.Exec(`
			INSERT INTO assistant_conversations (id, user_id, title, user_filters, user_role, mixed_access, created_at, updated_at)
			SELECT 'c' || i, $1, 'c' || i, '[]', 1, false, $2::timestamp, $2::timestamp - i * interval '1 minute' FROM generate_series(1, $3) i`,
			alice, now.Add(-time.Hour), models.MaxAssistantConversations)
		require.NoError(t, err)
		other := create(t, bob, "Old")
		setUpdatedAt(t, other.ID, now.AddDate(0, 0, -1))

		create(t, alice, "New")

		all := titles(t, alice, "", 0, 0)
		require.Len(t, all, models.MaxAssistantConversations)
		assert.Equal(t, "New", all[0])
		assert.Equal(t, fmt.Sprintf("c%d", models.MaxAssistantConversations-1), all[len(all)-1])
		assert.Equal(t, []string{"Old"}, titles(t, bob, "", 0, 0))
	})

	t.Run("Rename", func(t *testing.T) {
		c := create(t, alice, "Slow queries")
		setUpdatedAt(t, c.ID, models.Now().Add(-time.Hour))
		before, err := models.FindAssistantConversation(q, alice, c.ID)
		require.NoError(t, err)

		err = db.InTransaction(func(tx *reform.TX) error {
			_, err := models.RenameAssistantConversation(tx, alice, c.ID, "Orders")
			return err
		})
		require.NoError(t, err)

		after, err := models.FindAssistantConversation(q, alice, c.ID)
		require.NoError(t, err)
		before.Title = "Orders"
		assert.Equal(t, before, after)
	})

	t.Run("Delete", func(t *testing.T) {
		c1 := create(t, alice, "One", newAssistantExchange("e1", "q", "a")...)
		c2 := create(t, alice, "Two", newAssistantExchange("e1", "q", "a")...)
		c3 := create(t, bob, "Three", newAssistantExchange("e1", "q", "a")...)

		require.NoError(t, models.DeleteAssistantConversation(q, alice, c1.ID))
		assert.Empty(t, texts(t, c1.ID))
		require.ErrorIs(t, models.DeleteAssistantConversation(q, alice, c1.ID), models.ErrNotFound)
		assert.Equal(t, []string{"Two"}, titles(t, alice, "", 0, 0))

		require.NoError(t, models.DeleteAssistantConversations(q, alice))
		assert.Empty(t, titles(t, alice, "", 0, 0))
		assert.Empty(t, texts(t, c2.ID))
		assert.Len(t, texts(t, c3.ID), 2)
	})
}

func TestAssistantTextIsNotLogged(t *testing.T) {
	t.Parallel()

	const secret = "SELECT secret"
	assert.NotContains(t, reform.Inspect(models.AssistantText(secret), true), secret)
	assert.NotContains(t, fmt.Sprintf("%v %+v %#v %s", models.AssistantText(secret), &models.AssistantMessage{Parts: secret},
		models.AssistantConversation{Title: secret}, models.AssistantText(secret)), secret)
}

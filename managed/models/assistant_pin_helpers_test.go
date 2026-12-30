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
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestAssistantPins(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	q := db.Querier

	const block = models.AssistantText(`{"type":"stat"}`)
	create := func(t *testing.T, userID int, titles ...models.AssistantText) []*models.AssistantPin {
		t.Helper()

		t.Cleanup(func() {
			_, err := db.Exec("DELETE FROM assistant_pins")
			require.NoError(t, err)
		})
		pins := make([]*models.AssistantPin, 0, len(titles))
		for _, title := range titles {
			err := db.InTransaction(func(tx *reform.TX) error {
				pin, err := models.CreateAssistantPin(tx, userID, title, block)
				pins = append(pins, pin)
				return err
			})
			require.NoError(t, err)
		}
		return pins
	}
	reorder := func(userID int, ids ...string) ([]*models.AssistantPin, error) {
		var pins []*models.AssistantPin
		err := db.InTransaction(func(tx *reform.TX) error {
			var err error
			pins, err = models.ReorderAssistantPins(tx, userID, ids)
			return err
		})
		return pins, err
	}
	titles := func(t *testing.T, userID int) []string {
		t.Helper()

		pins, err := models.FindAssistantPins(q, userID)
		require.NoError(t, err)
		res := make([]string, 0, len(pins))
		for _, p := range pins {
			res = append(res, string(p.Title))
		}
		return res
	}

	t.Run("CreateAndFind", func(t *testing.T) {
		pins := create(t, alice, "A", "B", "C")
		create(t, bob, "D")

		found, err := models.FindAssistantPins(q, alice)
		require.NoError(t, err)
		assert.Equal(t, pins, found)
		assert.Equal(t, []string{"D"}, titles(t, bob))

		// The place of a deleted pin is not used again, so a new pin is the last one.
		require.NoError(t, db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantPin(tx, alice, pins[0].ID) }))
		create(t, alice, "E")
		assert.Equal(t, []string{"B", "C", "E"}, titles(t, alice))
	})

	t.Run("Limit", func(t *testing.T) {
		all := make([]models.AssistantText, 0, models.MaxAssistantPins)
		for i := range models.MaxAssistantPins {
			all = append(all, models.AssistantText(strconv.Itoa(i)))
		}
		create(t, alice, all...)

		err := db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAssistantPin(tx, alice, "One more", block)
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantPinsFull)
		assert.Len(t, titles(t, alice), models.MaxAssistantPins)
		create(t, bob, "D")
	})

	t.Run("Rename", func(t *testing.T) {
		pins := create(t, alice, "A", "B")
		err := db.InTransaction(func(tx *reform.TX) error {
			pin, err := models.RenameAssistantPin(tx, alice, pins[0].ID, "Orders")
			assert.Equal(t, models.AssistantText("Orders"), pin.Title)
			return err
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"Orders", "B"}, titles(t, alice))
	})

	t.Run("Reorder", func(t *testing.T) {
		pins := create(t, alice, "A", "B", "C")
		a, b, c := pins[0].ID, pins[1].ID, pins[2].ID

		reordered, err := reorder(alice, c, a, b)
		require.NoError(t, err)
		found, err := models.FindAssistantPins(q, alice)
		require.NoError(t, err)
		assert.Equal(t, found, reordered)
		assert.Equal(t, []string{"C", "A", "B"}, titles(t, alice))

		other := create(t, bob, "D")[0].ID
		for name, ids := range map[string][]string{
			"Missing":     {a, b},
			"Twice":       {a, b, b},
			"AnotherUser": {a, b, other},
			"More":        {a, b, c, other},
		} {
			_, err := reorder(alice, ids...)
			require.ErrorIs(t, err, models.ErrAssistantPinsChanged, name)
		}
		assert.Equal(t, []string{"C", "A", "B"}, titles(t, alice))
	})

	t.Run("Pages", func(t *testing.T) {
		user := newAssistantViewer(alice)
		t.Cleanup(func() {
			_, err := db.DeleteFrom(models.AssistantPageTable, "")
			require.NoError(t, err)
		})
		a, b := newAssistantPage(t, db, user, "A", ""), newAssistantPage(t, db, user, "B", "")
		create(t, alice, "Block")
		pinB, pinA := newAssistantPagePin(t, db, b), newAssistantPagePin(t, db, a)
		b.PinID = pinB.ID
		assert.Equal(t, &models.AssistantPin{
			ID: pinB.ID, UserID: alice, Position: 1, CreatedAt: pinB.CreatedAt, PageID: &b.ID, Page: b,
		}, pinB)

		// A page has one pin.
		assert.Equal(t, pinB, newAssistantPagePin(t, db, b))
		found, err := models.FindAssistantPins(q, alice)
		require.NoError(t, err)
		require.Len(t, found, 3)
		assert.Nil(t, found[0].Page)
		assert.Equal(t, []*models.AssistantPin{pinB, pinA}, found[1:])

		// The pin follows its page, also in another order.
		_, err = updateAssistantPage(db, user, b.ID, models.UpdateAssistantPageParams{Revision: 1, Title: new(models.AssistantText("B2"))})
		require.NoError(t, err)
		reordered, err := reorder(alice, pinB.ID, found[0].ID, pinA.ID)
		require.NoError(t, err)
		assert.Equal(t, models.AssistantText("B2"), reordered[0].Page.Title)
		err = db.InTransaction(func(tx *reform.TX) error {
			_, err := models.RenameAssistantPin(tx, alice, pinB.ID, "Mine")
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantPinOfPage)

		require.NoError(t, models.DeleteAssistantPage(q, alice, b.ID))
		found, err = models.FindAssistantPins(q, alice)
		require.NoError(t, err)
		require.Len(t, found, 2)
		assert.Equal(t, a.ID, *found[1].PageID)
	})

	t.Run("PageLimit", func(t *testing.T) {
		user := newAssistantViewer(alice)
		pinned, other := newAssistantPage(t, db, user, "A", ""), newAssistantPage(t, db, user, "B", "")
		create(t, alice)
		pin := newAssistantPagePin(t, db, pinned)
		for range models.MaxAssistantPins - 1 {
			create(t, alice, "Block")
		}
		err := db.InTransaction(func(tx *reform.TX) error {
			_, err := models.CreateAssistantPagePin(tx, alice, other.ID)
			return err
		})
		require.ErrorIs(t, err, models.ErrAssistantPinsFull)
		assert.Equal(t, pin, newAssistantPagePin(t, db, pinned))
	})

	t.Run("BlockOrPage", func(t *testing.T) {
		page := newAssistantPage(t, db, newAssistantViewer(alice), "A", "")
		for _, pin := range []*models.AssistantPin{
			{ID: "both", UserID: alice, Block: block, PageID: &page.ID, CreatedAt: models.Now()},
			{ID: "neither", UserID: alice, CreatedAt: models.Now()},
		} {
			require.EqualError(t, db.Insert(pin), `pq: new row for relation "assistant_pins" violates check constraint "block_xor_page_id" (23514)`)
		}
	})

	t.Run("AnotherUser", func(t *testing.T) {
		id := create(t, alice, "A")[0].ID
		want := fmt.Sprintf("assistant pin %s: not found", id)

		err := db.InTransaction(func(tx *reform.TX) error { return models.DeleteAssistantPin(tx, bob, id) })
		require.ErrorIs(t, err, models.ErrNotFound)
		require.EqualError(t, err, want)
		err = db.InTransaction(func(tx *reform.TX) error {
			_, err := models.RenameAssistantPin(tx, bob, id, "Mine")
			return err
		})
		require.ErrorIs(t, err, models.ErrNotFound)
		require.EqualError(t, err, want)

		assert.Empty(t, titles(t, bob))
		assert.Equal(t, []string{"A"}, titles(t, alice))
	})
}

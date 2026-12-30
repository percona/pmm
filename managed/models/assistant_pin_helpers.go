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
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// Errors of the pins of the PMM Assistant.
var (
	// ErrAssistantPinsFull means that the user has MaxAssistantPins pins.
	ErrAssistantPinsFull = errors.New("user has the maximum number of pins")
	// ErrAssistantPinsChanged means that the new order is not one of all pins of the user.
	ErrAssistantPinsChanged = errors.New("the order is not one of the user's pins")
	// ErrAssistantPinOfPage means that the pin has no title of its own, but the one of its page.
	ErrAssistantPinOfPage = errors.New("pin has the title of its page")
)

// FindAssistantPins returns the pins of a user in their order, with their pages.
func FindAssistantPins(q *reform.Querier, userID int) ([]*AssistantPin, error) {
	return findAssistantPins(q, userID, "")
}

func findAssistantPins(q *reform.Querier, userID int, lock string) ([]*AssistantPin, error) {
	rows, err := q.SelectAllFrom(AssistantPinTable, "WHERE user_id = $1 ORDER BY position, created_at, id"+lock, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant pins: %w", err)
	}
	pins := make([]*AssistantPin, 0, len(rows))
	for _, r := range rows {
		pins = append(pins, r.(*AssistantPin)) //nolint:forcetypeassert
	}
	if !slices.ContainsFunc(pins, func(p *AssistantPin) bool { return p.PageID != nil }) {
		return pins, nil
	}

	pages, err := selectAssistantPages(q, strings.Join(AssistantPageTable.Columns(), ", "),
		"WHERE id IN (SELECT page_id FROM assistant_pins WHERE user_id = $1)", userID)
	if err != nil {
		return nil, err
	}
	for _, page := range pages {
		i := indexAssistantPagePin(pins, page.ID)
		if i >= 0 {
			pins[i].Page = page
		}
	}
	// A page that was deleted after the first query took its pin with it.
	return slices.DeleteFunc(pins, func(p *AssistantPin) bool { return p.PageID != nil && p.Page == nil }), nil
}

// indexAssistantPagePin returns the index of the pin of the page, or -1.
func indexAssistantPagePin(pins []*AssistantPin, pageID string) int {
	return slices.IndexFunc(pins, func(p *AssistantPin) bool { return p.PageID != nil && *p.PageID == pageID })
}

// CreateAssistantPin saves a new pin of a chart or list after the user's others, or returns ErrAssistantPinsFull.
func CreateAssistantPin(tx *reform.TX, userID int, title, block AssistantText) (*AssistantPin, error) {
	err := lockAssistantUser(tx, userID)
	if err != nil {
		return nil, err
	}
	pins, err := FindAssistantPins(tx.Querier, userID)
	if err != nil {
		return nil, err
	}
	return insertAssistantPin(tx, pins, &AssistantPin{UserID: userID, Title: title, Block: block})
}

// CreateAssistantPagePin saves a new pin of a user's page after the user's others, or returns the pin that the page has. It returns
// ErrNotFound if the page does not exist or is another user's, or ErrAssistantPinsFull.
func CreateAssistantPagePin(tx *reform.TX, userID int, pageID string) (*AssistantPin, error) {
	err := lockAssistantUser(tx, userID)
	if err != nil {
		return nil, err
	}
	page, err := findAssistantPage(tx.Querier, userID, pageID, " FOR SHARE")
	if err != nil {
		return nil, err
	}
	pins, err := FindAssistantPins(tx.Querier, userID)
	if err != nil {
		return nil, err
	}
	i := indexAssistantPagePin(pins, pageID)
	if i >= 0 {
		return pins[i], nil
	}
	pin, err := insertAssistantPin(tx, pins, &AssistantPin{UserID: userID, PageID: &page.ID, Page: page})
	if err != nil {
		return nil, err
	}
	page.PinID = pin.ID
	return pin, nil
}

// insertAssistantPin saves a new pin after the others, which are all pins of its user.
func insertAssistantPin(tx *reform.TX, pins []*AssistantPin, pin *AssistantPin) (*AssistantPin, error) {
	if len(pins) >= MaxAssistantPins {
		return nil, ErrAssistantPinsFull
	}
	pin.ID, pin.CreatedAt = uuid.NewString(), Now()
	if len(pins) > 0 {
		pin.Position = pins[len(pins)-1].Position + 1
	}
	err := tx.Insert(pin)
	if err != nil {
		return nil, fmt.Errorf("failed to insert assistant pin: %w", err)
	}
	return pin, nil
}

// RenameAssistantPin changes the title of a user's pin, or returns ErrNotFound or ErrAssistantPinOfPage.
func RenameAssistantPin(tx *reform.TX, userID int, id string, title AssistantText) (*AssistantPin, error) {
	pin := &AssistantPin{}
	err := tx.SelectOneTo(pin, "WHERE id = $1 AND user_id = $2 FOR UPDATE", id, userID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant pin %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant pin %s: %w", id, err)
	}
	if pin.PageID != nil {
		return nil, ErrAssistantPinOfPage
	}

	pin.Title = title
	err = tx.UpdateColumns(pin, "title")
	if err != nil {
		return nil, fmt.Errorf("failed to rename assistant pin %s: %w", id, err)
	}
	return pin, nil
}

// ReorderAssistantPins gives the pins of a user the order of ids, or returns ErrAssistantPinsChanged if these are not the IDs of
// all of them.
func ReorderAssistantPins(tx *reform.TX, userID int, ids []string) ([]*AssistantPin, error) {
	pins, err := findAssistantPins(tx.Querier, userID, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if len(ids) != len(pins) {
		return nil, ErrAssistantPinsChanged
	}

	ordered := make([]*AssistantPin, 0, len(pins))
	for i, id := range ids {
		found := slices.IndexFunc(pins, func(p *AssistantPin) bool { return p.ID == id })
		if found < 0 || slices.Contains(ids[:i], id) {
			return nil, ErrAssistantPinsChanged
		}
		pins[found].Position = i
		ordered = append(ordered, pins[found])
	}
	for _, pin := range ordered {
		err = tx.UpdateColumns(pin, "position")
		if err != nil {
			return nil, fmt.Errorf("failed to move assistant pin %s: %w", pin.ID, err)
		}
	}
	return ordered, nil
}

// DeleteAssistantPin deletes a user's pin, or returns ErrNotFound.
func DeleteAssistantPin(tx *reform.TX, userID int, id string) error {
	pin := &AssistantPin{}
	err := tx.SelectOneTo(pin, "WHERE id = $1 AND user_id = $2", id, userID)
	if errors.Is(err, reform.ErrNoRows) {
		return fmt.Errorf("assistant pin %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to select assistant pin %s: %w", id, err)
	}
	if pin.PageID != nil {
		// Before the pin, in the order in which the deletion of a page locks them.
		err = releaseAssistantPage(tx, *pin.PageID)
		if err != nil {
			return err
		}
	}
	err = tx.Delete(pin)
	if errors.Is(err, reform.ErrNoRows) {
		return fmt.Errorf("assistant pin %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to delete assistant pin %s: %w", id, err)
	}
	return nil
}

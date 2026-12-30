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

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// Errors of the pins of the PMM Assistant.
var (
	// ErrAssistantPinsFull means that the user has MaxAssistantPins pins.
	ErrAssistantPinsFull = errors.New("user has the maximum number of pins")
	// ErrAssistantPinsChanged means that the new order is not one of all pins of the user.
	ErrAssistantPinsChanged = errors.New("the order is not one of the user's pins")
)

// FindAssistantPins returns the pins of a user in their order.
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
	return pins, nil
}

// CreateAssistantPin saves a new pin of a user after the others, or returns ErrAssistantPinsFull.
func CreateAssistantPin(tx *reform.TX, userID int, title, block AssistantText) (*AssistantPin, error) {
	err := lockAssistantUser(tx, userID)
	if err != nil {
		return nil, err
	}
	pins, err := FindAssistantPins(tx.Querier, userID)
	if err != nil {
		return nil, err
	}
	if len(pins) >= MaxAssistantPins {
		return nil, ErrAssistantPinsFull
	}

	pin := &AssistantPin{ID: uuid.NewString(), UserID: userID, Title: title, Block: block, CreatedAt: Now()}
	if len(pins) > 0 {
		pin.Position = pins[len(pins)-1].Position + 1
	}
	err = tx.Insert(pin)
	if err != nil {
		return nil, fmt.Errorf("failed to insert assistant pin: %w", err)
	}
	return pin, nil
}

// RenameAssistantPin changes the title of a user's pin, or returns ErrNotFound.
func RenameAssistantPin(tx *reform.TX, userID int, id string, title AssistantText) (*AssistantPin, error) {
	pin := &AssistantPin{}
	err := tx.SelectOneTo(pin, "WHERE id = $1 AND user_id = $2 FOR UPDATE", id, userID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant pin %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant pin %s: %w", id, err)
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
func DeleteAssistantPin(q *reform.Querier, userID int, id string) error {
	deleted, err := q.DeleteFrom(AssistantPinTable, "WHERE id = $1 AND user_id = $2", id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete assistant pin %s: %w", id, err)
	}
	if deleted == 0 {
		return fmt.Errorf("assistant pin %s: %w", id, ErrNotFound)
	}
	return nil
}

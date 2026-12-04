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
	"time"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// CreateHomeViewParams has parameters to create a Home view.
type CreateHomeViewParams struct {
	UserID    int
	UserLogin string
	Kind      HomeViewKind
	Title     string
	Spec      HomeViewSpec
	RangeFrom *time.Time
	RangeTo   *time.Time
}

// CreateHomeView stores a Home view; a pin goes last in the user's pins. Call it in a transaction.
func CreateHomeView(q *reform.Querier, p CreateHomeViewParams) (*HomeView, error) {
	view := &HomeView{
		ID:        uuid.NewString(),
		UserID:    p.UserID,
		UserLogin: p.UserLogin,
		Kind:      p.Kind,
		Title:     p.Title,
		Spec:      p.Spec,
		RangeFrom: p.RangeFrom,
		RangeTo:   p.RangeTo,
	}

	if p.Kind == HomeViewPin {
		count, err := q.Count(HomeViewTable, "WHERE user_id = $1 AND kind = $2", p.UserID, HomeViewPin)
		if err != nil {
			return nil, fmt.Errorf("failed to count pinned answers: %w", err)
		}
		if count >= MaxHomePins {
			return nil, ErrTooManyHomePins
		}

		var last int
		err = q.QueryRow(
			"SELECT COALESCE(MAX(position), 0) FROM home_views WHERE user_id = $1 AND kind = $2",
			p.UserID, HomeViewPin,
		).Scan(&last)
		if err != nil {
			return nil, fmt.Errorf("failed to find the last pin position: %w", err)
		}
		position := last + 1
		view.Position = &position
	}

	err := q.Insert(view)
	if err != nil {
		return nil, fmt.Errorf("failed to create Home view: %w", err)
	}
	return view, nil
}

// FindHomePins returns the user's pinned answers in display order.
func FindHomePins(q *reform.Querier, userID int) ([]*HomeView, error) {
	structs, err := q.SelectAllFrom(HomeViewTable, "WHERE user_id = $1 AND kind = $2 ORDER BY position, created_at", userID, HomeViewPin)
	if err != nil {
		return nil, fmt.Errorf("failed to find pinned answers: %w", err)
	}

	views := make([]*HomeView, len(structs))
	for i, s := range structs {
		views[i] = s.(*HomeView) //nolint:forcetypeassert
	}
	return views, nil
}

// FindHomeView returns a Home view by ID.
func FindHomeView(q *reform.Querier, id string) (*HomeView, error) {
	view := &HomeView{ID: id}
	err := q.Reload(view)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to find Home view: %w", err)
	}
	return view, nil
}

// UpdateHomePin changes the title and spec of a pin owned by the user.
func UpdateHomePin(q *reform.Querier, id string, userID int, title string, spec HomeViewSpec) (*HomeView, error) {
	view, err := FindHomeView(q, id)
	if err != nil {
		return nil, err
	}
	if view.UserID != userID || view.Kind != HomeViewPin {
		return nil, ErrNotFound
	}

	view.Title = title
	view.Spec = spec
	err = q.Update(view)
	if err != nil {
		return nil, fmt.Errorf("failed to update Home view: %w", err)
	}
	return view, nil
}

// DeleteHomeView removes a Home view owned by the user.
func DeleteHomeView(q *reform.Querier, id string, userID int) error {
	view, err := FindHomeView(q, id)
	if err != nil {
		return err
	}
	if view.UserID != userID {
		return ErrNotFound
	}

	err = q.Delete(view)
	if err != nil {
		return fmt.Errorf("failed to delete Home view: %w", err)
	}
	return nil
}

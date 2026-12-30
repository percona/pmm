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
	"encoding/json"
	"fmt"
	"slices"

	"gopkg.in/reform.v1"
)

// AssistantFilters is a set of Access Role filters as a JSON array, sorted and without duplicates, so that equal sets are equal
// strings.
type AssistantFilters string

// AssistantNoFilters is the set of a user whom Access Roles don't limit.
const AssistantNoFilters AssistantFilters = "[]"

// NewAssistantFilters returns the set of the filters.
func NewAssistantFilters(filters []string) (AssistantFilters, error) {
	if len(filters) == 0 {
		return AssistantNoFilters, nil
	}
	b, err := json.Marshal(slices.Compact(slices.Sorted(slices.Values(filters))))
	if err != nil {
		return "", fmt.Errorf("failed to marshal Access Role filters: %w", err)
	}
	return AssistantFilters(b), nil
}

// AssistantRole is the Grafana role of a user. A higher one can read all that a lower one can.
type AssistantRole int

// Grafana roles; 0 is a user without one.
const (
	AssistantRoleViewer       AssistantRole = 1
	AssistantRoleEditor       AssistantRole = 2
	AssistantRoleAdmin        AssistantRole = 3
	AssistantRoleGrafanaAdmin AssistantRole = 4
)

// AssistantUser is a user of the PMM Assistant with what the user can read now.
type AssistantUser struct {
	// ID is the ID of the Grafana user.
	ID int
	// Filters are the user's Access Role filters. With an empty string, only the user's own investigations are found.
	Filters AssistantFilters
	Role    AssistantRole
}

// hasAccess reports whether the user can read just what a user with the filters and the role can.
func (u AssistantUser) hasAccess(filters AssistantFilters, role AssistantRole) bool {
	return u.Filters == filters && u.Role == role
}

// assistantUserLockClass is the first key of the advisory locks that lockAssistantUser takes, "AST" in ASCII.
const assistantUserLockClass = 0x415354

// lockAssistantUser makes the transactions that add something for a user wait for each other, so that they can count first.
func lockAssistantUser(tx *reform.TX, userID int) error {
	_, err := tx.Exec("SELECT pg_advisory_xact_lock($1, $2)", assistantUserLockClass, userID)
	if err != nil {
		return fmt.Errorf("failed to lock what assistant user %d saved: %w", userID, err)
	}
	return nil
}

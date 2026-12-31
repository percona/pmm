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

import "time"

//go:generate go tool reform

// AssistantUsage is how much a user used one model of the PMM Assistant on one UTC day.
//
//reform:assistant_usage
type AssistantUsage struct {
	// UserID is the ID of the Grafana user, 0 for all service accounts, and Login the last one that the user had.
	UserID int       `reform:"user_id"`
	Login  string    `reform:"login"`
	Day    time.Time `reform:"day"`
	Model  string    `reform:"model"`
	// Requests counts all requests to the provider, and RequestsWithoutCost those that Cost leaves out.
	Requests            int64 `reform:"requests"`
	RequestsWithoutCost int64 `reform:"requests_without_cost"`
	// InputTokens has the CachedTokens too.
	InputTokens  int64 `reform:"input_tokens"`
	CachedTokens int64 `reform:"cached_tokens"`
	OutputTokens int64 `reform:"output_tokens"`
	// Cost is in USD; nil if the provider sent none.
	Cost *float64 `reform:"cost"`
}

// AfterFind implements reform.AfterFinder interface.
func (u *AssistantUsage) AfterFind() error { //nolint:unparam
	u.Day = u.Day.UTC()
	return nil
}

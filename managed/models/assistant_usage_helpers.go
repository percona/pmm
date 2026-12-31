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
	"fmt"
	"time"

	"gopkg.in/reform.v1"
)

// AddAssistantUsage adds usage to what the user used of the model on that day.
func AddAssistantUsage(q *reform.Querier, usage *AssistantUsage) error {
	_, err := q.Exec(`
		INSERT INTO assistant_usage
			(user_id, login, day, model, requests, requests_without_cost, input_tokens, cached_tokens, output_tokens, cost)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (day, user_id, model) DO UPDATE SET
			login = EXCLUDED.login,
			requests = assistant_usage.requests + EXCLUDED.requests,
			requests_without_cost = assistant_usage.requests_without_cost + EXCLUDED.requests_without_cost,
			input_tokens = assistant_usage.input_tokens + EXCLUDED.input_tokens,
			cached_tokens = assistant_usage.cached_tokens + EXCLUDED.cached_tokens,
			output_tokens = assistant_usage.output_tokens + EXCLUDED.output_tokens,
			cost = coalesce(assistant_usage.cost + EXCLUDED.cost, assistant_usage.cost, EXCLUDED.cost)`,
		usage.UserID, usage.Login, usage.Day, usage.Model, usage.Requests, usage.RequestsWithoutCost,
		usage.InputTokens, usage.CachedTokens, usage.OutputTokens, usage.Cost)
	if err != nil {
		return fmt.Errorf("failed to add usage of assistant user %d: %w", usage.UserID, err)
	}
	return nil
}

// CountAssistantTokens returns how many tokens a user used on a day.
func CountAssistantTokens(q *reform.Querier, userID int, day time.Time) (int64, error) {
	var tokens int64
	err := q.QueryRow("SELECT coalesce(sum(input_tokens + output_tokens), 0) FROM assistant_usage WHERE day = $1 AND user_id = $2", day, userID).
		Scan(&tokens)
	if err != nil {
		return 0, fmt.Errorf("failed to count tokens of assistant user %d: %w", userID, err)
	}
	return tokens, nil
}

// FindAssistantUsage returns the usage of all users from one day to another, both included, the oldest first.
func FindAssistantUsage(q *reform.Querier, from, to time.Time) ([]*AssistantUsage, error) {
	rows, err := q.SelectAllFrom(AssistantUsageView, "WHERE day BETWEEN $1 AND $2 ORDER BY day, user_id, model", from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant usage: %w", err)
	}
	usage := make([]*AssistantUsage, 0, len(rows))
	for _, r := range rows {
		usage = append(usage, r.(*AssistantUsage)) //nolint:forcetypeassert
	}
	return usage, nil
}

// CleanupOldAssistantUsage deletes the usage of the days before the one of olderThan.
func CleanupOldAssistantUsage(q *reform.Querier, olderThan time.Time) error {
	_, err := q.DeleteFrom(AssistantUsageView, "WHERE day < $1", olderThan)
	if err != nil {
		return fmt.Errorf("failed to delete old assistant usage: %w", err)
	}
	return nil
}

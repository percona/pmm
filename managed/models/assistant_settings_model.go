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

//go:generate go tool reform

// assistantSettingsID is the ID of the only row of assistant_settings.
const assistantSettingsID = 1

// AssistantSettings holds the model provider of the PMM Assistant and how users can use it.
//
//reform:assistant_settings
type AssistantSettings struct {
	ID      int  `reform:"id,pk"`
	Enabled bool `reform:"enabled"`
	// BaseURL is the root of an OpenAI-compatible API, without a trailing slash.
	BaseURL         string          `reform:"base_url"`
	Model           string          `reform:"model"`
	ReasoningEffort string          `reform:"reasoning_effort"`
	APIKey          AssistantAPIKey `reform:"api_key"`
	// TicketURLTemplate is the address of the form for a new ticket, with placeholders for the parts of the ticket; empty if there is none.
	TicketURLTemplate string `reform:"ticket_url_template"`
	// DailyTokenLimit is how many tokens a user can use on one UTC day; 0 for no limit.
	DailyTokenLimit int64 `reform:"daily_token_limit"`
	// EnforceDailyTokenLimit is true if requests over DailyTokenLimit are refused.
	EnforceDailyTokenLimit bool `reform:"enforce_daily_token_limit"`
}

// IsConfigured reports whether the settings name a provider and a model.
func (s *AssistantSettings) IsConfigured() bool {
	return s.BaseURL != "" && s.Model != ""
}

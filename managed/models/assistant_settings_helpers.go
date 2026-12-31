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
	"cmp"
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/reform.v1"
)

// ChangeAssistantSettingsParams are the changes to the PMM Assistant's settings; nil leaves a field unchanged.
type ChangeAssistantSettingsParams struct {
	Enabled *bool
	// BaseURL removes the stored API key when its scheme, host or port changes and APIKey is nil.
	BaseURL         *string
	Model           *string
	ReasoningEffort *string
	// APIKey removes the stored key when it is empty.
	APIKey *string
	// TicketURLTemplate removes the stored one when it is empty.
	TicketURLTemplate      *string
	DailyTokenLimit        *int64
	EnforceDailyTokenLimit *bool
}

// FindAssistantSettings returns the PMM Assistant's settings with the API key decrypted.
func FindAssistantSettings(q *reform.Querier) (*AssistantSettings, error) {
	settings := &AssistantSettings{ID: assistantSettingsID}
	err := q.Reload(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant settings: %w", err)
	}
	return settings, nil
}

// ChangeAssistantSettings applies params to the PMM Assistant's settings and returns the result.
func ChangeAssistantSettings(tx *reform.TX, params *ChangeAssistantSettingsParams) (*AssistantSettings, error) {
	settings := &AssistantSettings{}
	err := tx.SelectOneTo(settings, "WHERE id = $1 FOR UPDATE", assistantSettingsID)
	if err != nil {
		return nil, fmt.Errorf("failed to lock assistant settings: %w", err)
	}

	if params.BaseURL != nil {
		baseURL, err := normalizeAssistantBaseURL(*params.BaseURL)
		if err != nil {
			return nil, err
		}
		if assistantOrigin(baseURL) != assistantOrigin(settings.BaseURL) {
			settings.APIKey = ""
		}
		settings.BaseURL = baseURL
	}
	if params.Model != nil {
		settings.Model = strings.TrimSpace(*params.Model)
	}
	if params.ReasoningEffort != nil {
		settings.ReasoningEffort = *params.ReasoningEffort
	}
	if params.APIKey != nil {
		key := strings.TrimSpace(*params.APIKey)
		if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
			return nil, NewInvalidArgumentError("the API key can't have spaces or non-ASCII characters")
		}
		settings.APIKey = AssistantAPIKey(key)
	}
	if params.TicketURLTemplate != nil {
		settings.TicketURLTemplate, err = normalizeAssistantTicketURLTemplate(*params.TicketURLTemplate)
		if err != nil {
			return nil, err
		}
	}
	if params.DailyTokenLimit != nil {
		settings.DailyTokenLimit = *params.DailyTokenLimit
	}
	if params.EnforceDailyTokenLimit != nil {
		settings.EnforceDailyTokenLimit = *params.EnforceDailyTokenLimit
	}
	if params.Enabled != nil {
		settings.Enabled = *params.Enabled
	}
	if settings.Enabled && !settings.IsConfigured() {
		return nil, NewInvalidArgumentError("the PMM Assistant needs a base URL and a model to be on")
	}

	err = tx.Update(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to update assistant settings: %w", err)
	}
	return settings, nil
}

// parseAssistantURL returns nil if s is not an http or https URL with a host.
func parseAssistantURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil
	}
	return u
}

// normalizeAssistantBaseURL validates the root of an OpenAI-compatible API and removes its trailing slashes; empty stays
// empty. Private and local addresses are allowed, because models can be self-hosted.
func normalizeAssistantBaseURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}

	u := parseAssistantURL(s)
	if u == nil {
		return "", NewInvalidArgumentError("the base URL must be an http or https URL")
	}
	if u.User != nil || strings.ContainsAny(s, "?#") {
		return "", NewInvalidArgumentError("the base URL can't have a user name, a password, a query or a fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// normalizeAssistantTicketURLTemplate validates the address of the form for a new ticket and removes the spaces around it; empty stays
// empty. The address stays as it is, because an encoded placeholder would not be one.
func normalizeAssistantTicketURLTemplate(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}

	// parseAssistantURL refuses a host with braces, so no value of a placeholder can change the host.
	u := parseAssistantURL(s)
	if u == nil {
		return "", NewInvalidArgumentError("the address for tickets must be an http or https URL, with placeholders only after the host")
	}
	if u.User != nil {
		return "", NewInvalidArgumentError("the address for tickets can't have a user name or a password")
	}
	if !strings.Contains(s, "{title}") {
		return "", NewInvalidArgumentError("the address for tickets needs the placeholder {title}")
	}
	return s, nil
}

// assistantOrigin returns the scheme, host and port of a URL that normalizeAssistantBaseURL returned.
func assistantOrigin(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	defaultPort := "443"
	if u.Scheme == "http" {
		defaultPort = "80"
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + cmp.Or(u.Port(), defaultPort)
}

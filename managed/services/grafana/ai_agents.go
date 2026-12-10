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

package grafana

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// CreateViewerToken returns a new token of the service account with the given name and the Viewer role, creating the
// account when there is none. AI agents use it to send OTLP to PMM, which takes no less than Viewer.
func (c *Client) CreateViewerToken(ctx context.Context, accountName string, authHeaders http.Header) (string, error) {
	var found serviceAccountSearch
	query := url.Values{"query": []string{accountName}}.Encode()
	if err := c.do(ctx, http.MethodGet, "/api/serviceaccounts/search", query, authHeaders, nil, &found); err != nil {
		return "", err
	}
	id := 0
	for _, sa := range found.ServiceAccounts {
		if sa.Name == accountName {
			id = sa.ID
			break
		}
	}
	if id == 0 {
		b, err := json.Marshal(serviceAccount{Name: accountName, Role: viewer.String()})
		if err != nil {
			return "", err
		}
		var created serviceAccount
		if err := c.do(ctx, http.MethodPost, "/api/serviceaccounts", "", authHeaders, b, &created); err != nil {
			return "", err
		}
		id = created.ID
	}
	b, err := json.Marshal(serviceToken{Name: fmt.Sprintf("otlp-%d", time.Now().UnixNano())})
	if err != nil {
		return "", err
	}
	var token struct {
		Key string `json:"key"`
	}
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/serviceaccounts/%d/tokens", id), "", authHeaders, b, &token); err != nil {
		return "", err
	}
	return token.Key, nil
}

// DeleteServiceAccountByName deletes the service account with the given name, and so all its tokens. An account that
// does not exist is not an error.
func (c *Client) DeleteServiceAccountByName(ctx context.Context, accountName string, authHeaders http.Header) error {
	var found serviceAccountSearch
	query := url.Values{"query": []string{accountName}}.Encode()
	err := c.do(ctx, http.MethodGet, "/api/serviceaccounts/search", query, authHeaders, nil, &found)
	if err != nil {
		return err
	}
	for _, sa := range found.ServiceAccounts {
		if sa.Name == accountName {
			return c.deleteServiceAccount(ctx, sa.ID, authHeaders)
		}
	}
	return nil
}

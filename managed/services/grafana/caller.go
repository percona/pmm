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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// ErrDashboardChanged is returned when Grafana rejects a save because the dashboard changed since it was read.
var ErrDashboardChanged = errors.New("dashboard changed since it was read")

// User is a Grafana user.
type User struct {
	ID    int
	Login string
}

// Dashboard is a Grafana dashboard with its folder.
type Dashboard struct {
	// Model is the "dashboard" object, with unknown fields kept.
	Model     map[string]any
	FolderUID string
	// Version is Model["version"].
	Version int
}

// ErrorStatus returns the HTTP status of a failed Grafana call, or 0 if err is not one.
func ErrorStatus(err error) int {
	cErr, ok := errors.AsType[*clientError](err)
	if !ok {
		return 0
	}
	return cErr.Code
}

// ErrorMessage returns Grafana's message of a failed Grafana call, or its status text without one, or "" if err is not one.
func ErrorMessage(err error) string {
	cErr, ok := errors.AsType[*clientError](err)
	if !ok {
		return ""
	}
	return cmp.Or(cErr.ErrorMessage, http.StatusText(cErr.Code))
}

// callerHeaders keeps only the credentials of the original request.
func callerHeaders(h http.Header) http.Header {
	out := http.Header{}
	for _, k := range []string{"Authorization", "Cookie"} {
		if v := h.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out
}

// CallerUser returns the Grafana user identified by the credentials in h.
func (c *Client) CallerUser(ctx context.Context, h http.Header) (*User, error) {
	var res struct {
		ID    int    `json:"id"`
		Login string `json:"login"`
	}
	err := c.do(ctx, http.MethodGet, "/api/user", "", callerHeaders(h), nil, &res)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	return &User{ID: res.ID, Login: res.Login}, nil
}

// CallerEnsureFolder creates the folder if it does not exist.
func (c *Client) CallerEnsureFolder(ctx context.Context, h http.Header, uid, title string) error {
	headers := callerHeaders(h)
	err := c.do(ctx, http.MethodGet, "/api/folders/"+url.PathEscape(uid), "", headers, nil, nil)
	if err == nil {
		return nil
	}
	if ErrorStatus(err) != http.StatusNotFound {
		return fmt.Errorf("failed to get folder: %w", err)
	}

	body, err := json.Marshal(map[string]string{"uid": uid, "title": title})
	if err != nil {
		return fmt.Errorf("failed to marshal folder: %w", err)
	}
	err = c.do(ctx, http.MethodPost, "/api/folders", "", headers, body, nil)
	if err != nil {
		return fmt.Errorf("failed to create folder: %w", err)
	}
	return nil
}

// CallerDashboard returns the dashboard with the given UID, or nil if it does not exist.
func (c *Client) CallerDashboard(ctx context.Context, h http.Header, uid string) (*Dashboard, error) {
	var res struct {
		Dashboard map[string]any `json:"dashboard"`
		Meta      struct {
			FolderUID string `json:"folderUid"`
		} `json:"meta"`
	}
	err := c.do(ctx, http.MethodGet, "/api/dashboards/uid/"+url.PathEscape(uid), "", callerHeaders(h), nil, &res)
	if err != nil {
		if ErrorStatus(err) == http.StatusNotFound {
			return nil, nil //nolint:nilnil
		}
		return nil, fmt.Errorf("failed to get dashboard: %w", err)
	}

	d := &Dashboard{Model: res.Dashboard, FolderUID: res.Meta.FolderUID}
	if v, ok := res.Dashboard["version"].(float64); ok {
		d.Version = int(v)
	}
	return d, nil
}

// CallerSaveDashboard saves the dashboard. It returns ErrDashboardChanged if Grafana answers 412.
func (c *Client) CallerSaveDashboard(ctx context.Context, h http.Header, d *Dashboard, overwrite bool) error {
	body, err := json.Marshal(map[string]any{
		"dashboard": d.Model,
		"folderUid": d.FolderUID,
		"overwrite": overwrite,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal dashboard: %w", err)
	}
	err = c.do(ctx, http.MethodPost, "/api/dashboards/db", "", callerHeaders(h), body, nil)
	if err != nil {
		if ErrorStatus(err) == http.StatusPreconditionFailed {
			return ErrDashboardChanged
		}
		return fmt.Errorf("failed to save dashboard: %w", err)
	}
	return nil
}

// CallerSetHomeDashboard sets the home dashboard of the user.
func (c *Client) CallerSetHomeDashboard(ctx context.Context, h http.Header, uid string) error {
	body, err := json.Marshal(map[string]string{"homeDashboardUID": uid})
	if err != nil {
		return fmt.Errorf("failed to marshal preferences: %w", err)
	}
	err = c.do(ctx, http.MethodPatch, "/api/user/preferences", "", callerHeaders(h), body, nil)
	if err != nil {
		return fmt.Errorf("failed to set home dashboard: %w", err)
	}
	return nil
}

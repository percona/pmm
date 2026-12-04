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
	"errors"
	"fmt"
	"net/http"
)

// User is a Grafana user.
type User struct {
	ID    int
	Login string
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

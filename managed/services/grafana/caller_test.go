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
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func incomingHeaders() http.Header {
	h := http.Header{}
	h.Set("Authorization", "Basic dXNlcjpwYXNz")
	h.Set("Cookie", "grafana_session=abc")
	h.Set("X-Other", "1")
	return h
}

func TestCallerUser(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/api/user", r.URL.Path)
		assert.Equal(t, "Basic dXNlcjpwYXNz", r.Header.Get("Authorization"))
		assert.Equal(t, "grafana_session=abc", r.Header.Get("Cookie"))
		assert.Empty(t, r.Header.Get("X-Other"))
		_, _ = w.Write([]byte(`{"id":7,"login":"dba"}`))
	}))
	defer ts.Close()

	u, err := NewClient(ts.Listener.Addr().String()).CallerUser(t.Context(), incomingHeaders())
	require.NoError(t, err)
	assert.Equal(t, &User{ID: 7, Login: "dba"}, u)
}

func TestErrorStatus(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 403, ErrorStatus(&clientError{Code: 403}))
	assert.Equal(t, 0, ErrorStatus(errors.New("x")))
}

func TestErrorStatusMessage(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Access denied", ErrorMessage(fmt.Errorf("get: %w", &clientError{Code: 403, URL: "http://127.0.0.1:3000/api/x", ErrorMessage: "Access denied"})))
	assert.Equal(t, "Not Found", ErrorMessage(&clientError{Code: 404, Body: "<html>"}))
	assert.Empty(t, ErrorMessage(errors.New("x")))
}

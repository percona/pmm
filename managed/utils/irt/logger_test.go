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

package irt

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLoggerRedactsCredentials(t *testing.T) {
	t.Parallel()

	var logged strings.Builder
	rt := WithLogger(roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			ProtoMajor: 1,
			ProtoMinor: 1,
			Header:     http.Header{"Set-Cookie": {"grafana_session=rotated-secret"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":1,"name":"pmm-agent-node","key":"glsa_token-secret"}`)),
			Request:    req,
		}, nil
	}), func(format string, v ...any) {
		fmt.Fprintf(&logged, format, v...)
	})

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:3000/api/user", nil)
	require.NoError(t, err)
	req.SetBasicAuth("admin", "basic-secret")
	req.Header.Set("Cookie", "grafana_session=session-secret")

	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Contains(t, logged.String(), "Authorization: ***REDACTED***")
	assert.Contains(t, logged.String(), "Set-Cookie: ***REDACTED***")
	assert.Contains(t, logged.String(), `"key":"***REDACTED***"`)
	for _, secret := range []string{"YWRtaW46YmFzaWMtc2VjcmV0", "session-secret", "rotated-secret", "glsa_token-secret"} {
		assert.NotContains(t, logged.String(), secret)
	}
}

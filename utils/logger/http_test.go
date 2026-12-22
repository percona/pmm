// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package logger

import (
	"bufio"
	"net/http"
	"net/http/httputil"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactHTTPDump(t *testing.T) {
	t.Run("request", func(t *testing.T) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1/v1/qan/metrics:getFilters",
			strings.NewReader("Authorization: stays in the body"))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer pmmct_secret")
		req.Header.Set("Cookie", "grafana_session=secret")
		req.Header.Set("X-Original-Uri", "/v1/qan/metrics:getFilters")

		dump, err := httputil.DumpRequest(req, true)
		require.NoError(t, err)

		expected := "POST /v1/qan/metrics:getFilters HTTP/1.1\r\n" +
			"Host: 127.0.0.1\r\n" +
			"Authorization: ***REDACTED***\r\n" +
			"Cookie: ***REDACTED***\r\n" +
			"X-Original-Uri: /v1/qan/metrics:getFilters\r\n" +
			"\r\n" +
			"Authorization: stays in the body"
		assert.Equal(t, expected, string(RedactHTTPDump(dump)))
	})

	t.Run("response", func(t *testing.T) {
		raw := "HTTP/1.1 200 OK\r\nSet-Cookie: grafana_session=secret\r\nContent-Length: 2\r\n\r\n{}"
		resp, err := http.ReadResponse(bufio.NewReader(strings.NewReader(raw)), nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, resp.Body.Close()) })

		dump, err := httputil.DumpResponse(resp, true)
		require.NoError(t, err)

		expected := "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nSet-Cookie: ***REDACTED***\r\n\r\n{}"
		assert.Equal(t, expected, string(RedactHTTPDump(dump)))
	})

	t.Run("no credentials", func(t *testing.T) {
		dump := []byte("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		assert.Equal(t, string(dump), string(RedactHTTPDump(dump)))
	})
}

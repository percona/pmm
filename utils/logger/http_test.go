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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedactHTTPDump(t *testing.T) {
	t.Parallel()

	dump := "GET /v1/dumps HTTP/1.1\r\n" +
		"Host: 127.0.0.1\r\n" +
		"Authorization: Bearer glsa_secret\r\n" +
		"Proxy-Authorization: Basic cHJveHk6c2VjcmV0\r\n" +
		"cookie: pmm_session=session-secret\r\n" +
		"Set-Cookie: grafana_session=rotated-secret; Path=/\r\n" +
		"X-Original-Uri: /v1/dumps\r\n" +
		"\r\n" +
		"Cookie: a body line, not a header\r\n" +
		"body"
	want := "GET /v1/dumps HTTP/1.1\r\n" +
		"Host: 127.0.0.1\r\n" +
		"Authorization: ***REDACTED***\r\n" +
		"Proxy-Authorization: ***REDACTED***\r\n" +
		"cookie: ***REDACTED***\r\n" +
		"Set-Cookie: ***REDACTED***\r\n" +
		"X-Original-Uri: /v1/dumps\r\n" +
		"\r\n" +
		"Cookie: a body line, not a header\r\n" +
		"body"

	assert.Equal(t, want, string(RedactHTTPDump([]byte(dump))))
}

func TestRedactHTTPDumpEmpty(t *testing.T) {
	t.Parallel()

	assert.Empty(t, RedactHTTPDump(nil))
}

func TestRedactHTTPDumpJSONBody(t *testing.T) {
	t.Parallel()

	dump := "HTTP/1.1 200 OK\r\n" +
		"Content-Type: application/json\r\n" +
		"\r\n" +
		`{"id":1,"name":"pmm-agent-node","key":"glsa_secret","Password" : "pass\"word","api_token":"tok","clientSecret":"sec","count":2}`
	want := "HTTP/1.1 200 OK\r\n" +
		"Content-Type: application/json\r\n" +
		"\r\n" +
		`{"id":1,"name":"pmm-agent-node","key":"***REDACTED***","Password" : "***REDACTED***","api_token":"***REDACTED***","clientSecret":"***REDACTED***","count":2}`

	assert.Equal(t, want, string(RedactHTTPDump([]byte(dump))))
}

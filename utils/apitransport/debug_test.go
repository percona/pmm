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

package apitransport

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// The value no test may find in the log.
	secret = "hunter2"
	// Makes the test server answer without a Content-Type header.
	noContentType = "none"
)

// debugLogger returns a logger at debug level and a function which returns what it has logged.
func debugLogger() (*logrus.Logger, func() string) {
	l, hook := logrustest.NewNullLogger()
	l.SetLevel(logrus.DebugLevel)

	return l, func() string {
		entries := hook.AllEntries()
		messages := make([]string, 0, len(entries))
		for _, entry := range entries {
			messages = append(messages, entry.Message)
		}

		return strings.Join(messages, "\n")
	}
}

// exchange describes one request and the response a test server gives to it.
type exchange struct {
	// Follows the path of the request, "?" included.
	requestQuery        string
	requestHeader       http.Header
	requestBody         string
	responseHeader      http.Header
	responseContentType string
	responseBody        string
	// Makes the test server answer without a Content-Length header.
	responseChunked bool
}

// outcome is what the three parties to an exchange ended up with.
type outcome struct {
	log            string
	serverReceived string
	clientReceived string
}

// run sends e through a runtime transport with debug logging on.
func (e exchange) run(t *testing.T) outcome {
	t.Helper()

	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		received <- string(body)
		maps.Copy(rw.Header(), e.responseHeader)
		switch e.responseContentType {
		case "":
			rw.Header().Set("Content-Type", "application/json")
		case noContentType:
			// Left unset, so Go does not sniff one either.
			rw.Header()["Content-Type"] = nil
		default:
			rw.Header().Set("Content-Type", e.responseContentType)
		}
		if e.responseChunked {
			rw.(http.Flusher).Flush()
		}
		_, _ = rw.Write([]byte(e.responseBody))
	}))
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	rt := httptransport.New(u.Host, "/", []string{"http"})
	ConfigureLocal(rt)
	l, logged := debugLogger()
	SetDebug(rt, l, true)

	var body io.Reader
	if e.requestBody != "" {
		body = strings.NewReader(e.requestBody)
	}
	target := server.URL + "/v1/inventory/services" + e.requestQuery
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, body)
	require.NoError(t, err)
	req.Header = e.requestHeader.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	if e.requestBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	sentBody := req.Body
	resp, err := rt.Transport.RoundTrip(req)
	require.NoError(t, err)
	assert.Equal(t, sentBody, req.Body, "logging must not change the request it is given")
	clientReceived, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return outcome{log: logged(), serverReceived: <-received, clientReceived: string(clientReceived)}
}

// TestSetDebugRedactsSecretFields covers every secret the generated API clients can carry.
func TestSetDebugRedactsSecretFields(t *testing.T) {
	t.Parallel()

	for _, field := range []string{
		"password",
		"agent_password",
		"tls_key",
		"tls_certificate_key",
		"tls_certificate_key_file_password",
		"aws_access_key",
		"aws_secret_key",
		"azure_client_secret",
		"ssh_key",
		"token",
		"auth_token",
	} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()

			body := `{"mysql":{"username":"pmm","` + field + `":"` + secret + `"}}`

			t.Run("request", func(t *testing.T) {
				t.Parallel()

				got := exchange{requestBody: body, responseBody: `{}`}.run(t)

				assert.Contains(t, got.log, `"`+field+`": "***"`)
				assert.NotContains(t, got.log, secret)
				assert.Equal(t, body, got.serverReceived, "logging must not change what is sent")
			})

			t.Run("response", func(t *testing.T) {
				t.Parallel()

				got := exchange{responseBody: body}.run(t)

				assert.Contains(t, got.log, `"`+field+`": "***"`)
				assert.NotContains(t, got.log, secret)
				assert.Equal(t, body, got.clientReceived, "logging must not change what is received")
			})
		})
	}
}

// TestSetDebugRedactsSecretsInLists covers a list which is not itself under a secret field.
func TestSetDebugRedactsSecretsInLists(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"under a field": `{"agents":[{"password":"` + secret + `"},{"url":"https://admin:` + secret + `@pmm-server:8443/"}]}`,
		"at the top":    `[{"password":"` + secret + `"},{"url":"https://admin:` + secret + `@pmm-server:8443/"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := exchange{responseBody: body}.run(t)

			assert.Contains(t, got.log, `"password": "***"`)
			assert.Contains(t, got.log, `"url": "https://admin:***@pmm-server:8443/"`)
			assert.NotContains(t, got.log, secret)
		})
	}
}

func TestSetDebugRedactsEverythingUnderASecretField(t *testing.T) {
	t.Parallel()

	got := exchange{
		requestBody:  `{"token":{"value":"` + secret + `"},"tls_key":["` + secret + `"]}`,
		responseBody: `{}`,
	}.run(t)

	assert.Contains(t, got.log, `"value": "***"`)
	assert.NotContains(t, got.log, secret)
}

// TestSetDebugLogsDeeplyNestedJSONCompact checks that indentation, which adds its nesting to every line,
// cannot make a small body a huge log message.
func TestSetDebugLogsDeeplyNestedJSONCompact(t *testing.T) {
	t.Parallel()

	nested := func(nesting int, innermost string) string {
		return strings.Repeat("[", nesting-1) + innermost + strings.Repeat("]", nesting-1)
	}

	for name, tc := range map[string]struct {
		body     string
		expected string
	}{
		"at the limit": {
			body:     nested(maxIndentedNesting, `{"password":"`+secret+`"}`),
			expected: `"password": "***"`,
		},
		"past the limit": {
			body:     nested(maxIndentedNesting+1, `{"password":"`+secret+`"}`),
			expected: nested(maxIndentedNesting+1, `{"password":"***"}`),
		},
		"far past the limit": {
			body:     nested(5000, "["+strings.TrimSuffix(strings.Repeat("1,", 5000), ",")+"]"),
			expected: nested(5000, "["+strings.TrimSuffix(strings.Repeat("1,", 5000), ",")+"]"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := exchange{responseBody: tc.body}.run(t)

			assert.Contains(t, got.log, tc.expected)
			assert.NotContains(t, got.log, secret)
			assert.Less(t, len(got.log), 2*len(tc.body)+maxIndentedNesting*len(tc.body))
		})
	}
}

// TestSetDebugRedactsURLCredentials covers a URL with a password under a field whose name is not secret.
func TestSetDebugRedactsURLCredentials(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		contentType string
		body        string
		expected    string
	}{
		"in a JSON value": {
			body:     `{"server_info":{"url":"https://admin:` + secret + `@pmm-server:8443/"}}`,
			expected: `"url": "https://admin:***@pmm-server:8443/"`,
		},
		"in a text body": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded @ in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:" + secret + "@" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded slash in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:pa/" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded question mark in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:pa?" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded hash in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:pa#" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded slash at the start of the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:/" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with digits which are not a port before an unencoded slash in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:123456/" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded @ before an unencoded slash in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:pa@" + secret + "/" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded @ before an unencoded question mark in the password": {
			contentType: "text/plain",
			body:        "cannot reach https://admin:pa@" + secret + "?" + secret + "@pmm-server:8443/",
			expected:    "cannot reach https://admin:***@pmm-server:8443/",
		},
		"with an unencoded slash in the password, before another URL": {
			contentType: "text/plain",
			body:        "https://admin:pa/" + secret + "@pmm-server-1:8443/,https://admin:" + secret + "@pmm-server-2:8443/",
			expected:    "https://admin:***@pmm-server-1:8443/,https://admin:***@pmm-server-2:8443/",
		},
		"after a URL with credentials": {
			contentType: "text/plain",
			body:        "https://admin:" + secret + "@pmm-server-1:8443/,https://admin:" + secret + "@pmm-server-2:8443/",
			expected:    "https://admin:***@pmm-server-1:8443/,https://admin:***@pmm-server-2:8443/",
		},
		"after a URL without credentials": {
			contentType: "text/plain",
			body:        "https://pmm-server:8443/login?next=https://admin:" + secret + "@pmm-server:8443/",
			expected:    "https://pmm-server:8443/login?next=https://admin:***@pmm-server:8443/",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := exchange{responseContentType: tc.contentType, responseBody: tc.body}.run(t)

			assert.Contains(t, got.log, tc.expected)
			assert.NotContains(t, got.log, secret)
			assert.Equal(t, tc.body, got.clientReceived, "logging must not change what is received")
		})
	}
}

func TestSetDebugRedactsHeaders(t *testing.T) {
	t.Parallel()

	got := exchange{
		requestHeader: http.Header{
			"Authorization":       {"Bearer " + secret},
			"Proxy-Authorization": {"Basic " + secret},
			"Cookie":              {"grafana_session=" + secret},
			"Accept":              {"application/json"},
		},
		responseHeader: http.Header{
			"Set-Cookie":  {"grafana_session=" + secret + "; Path=/"},
			"Location":    {"https://admin:" + secret + "@pmm-server:8443/"},
			"X-Served-By": {"pmm-managed"},
		},
		responseBody: `{}`,
	}.run(t)

	assert.Contains(t, got.log, "Authorization: Bearer ***\n")
	assert.Contains(t, got.log, "Proxy-Authorization: Basic ***\n")
	assert.Contains(t, got.log, "Cookie: ***\n")
	assert.Contains(t, got.log, "Set-Cookie: ***\n")
	assert.Contains(t, got.log, "Location: https://admin:***@pmm-server:8443/\n")
	assert.Contains(t, got.log, "Accept: application/json\n", "headers which are not secret have to stay in the debug log")
	assert.Contains(t, got.log, "X-Served-By: pmm-managed\n", "headers which are not secret have to stay in the debug log")
	assert.NotContains(t, got.log, secret)
}

func TestSetDebugRedactsURLCredentialsInTheRequestLine(t *testing.T) {
	t.Parallel()

	got := exchange{requestQuery: "?next=https://admin:" + secret + "@pmm-server:8443/", responseBody: `{}`}.run(t)

	assert.Contains(t, got.log, "POST /v1/inventory/services?next=https://admin:***@pmm-server:8443/ HTTP/1.1\n")
	assert.NotContains(t, got.log, secret)
}

// TestRedactURLCredentialsTakesLinearTime guards against scanning the text again for every URL in it,
// which takes minutes for a megabyte of them.
func TestRedactURLCredentialsTakesLinearTime(t *testing.T) {
	t.Parallel()

	for name, url := range map[string]string{
		"one inside the other":        "a://",
		"with a password":             "a://admin:" + secret + "@pmm-server/",
		"with what may be a password": "a://admin:" + secret + "/",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			text := strings.Repeat(url, 100_000/len(url))

			start := time.Now()
			redactURLCredentials(text)

			assert.Less(t, time.Since(start), 2*time.Second)
		})
	}
}

func TestSetDebugRedactsJSONOfAnyMediaType(t *testing.T) {
	t.Parallel()

	for _, contentType := range []string{"application/json; charset=utf-8", "application/problem+json"} {
		t.Run(contentType, func(t *testing.T) {
			t.Parallel()

			got := exchange{responseContentType: contentType, responseBody: `{"password":"` + secret + `"}`}.run(t)

			assert.Contains(t, got.log, `"password": "***"`)
			assert.NotContains(t, got.log, secret)
		})
	}
}

func TestSetDebugRedactsAnAuthorizationWithoutAScheme(t *testing.T) {
	t.Parallel()

	got := exchange{requestHeader: http.Header{"Authorization": {secret}}, responseBody: `{}`}.run(t)

	assert.Contains(t, got.log, "Authorization: ***\n")
	assert.NotContains(t, got.log, secret)
}

// TestSetDebugRedactsHeadersInAnyCase covers a header which was not set through http.Header.Set.
func TestSetDebugRedactsHeadersInAnyCase(t *testing.T) {
	t.Parallel()

	got := exchange{requestHeader: http.Header{"authorization": {"Bearer " + secret}}, responseBody: `{}`}.run(t)

	assert.Contains(t, got.log, "authorization: Bearer ***\n")
	assert.NotContains(t, got.log, secret)
}

func TestSetDebugLogsAnEmptyJSONBody(t *testing.T) {
	t.Parallel()

	got := exchange{responseChunked: true}.run(t)

	require.NotContains(t, got.log, "Content-Length:", "the test server is expected to send no length")
	assert.Contains(t, got.log, "HTTP/1.1 200 OK\n")
	assert.NotContains(t, got.log, "omitted", "an empty body is not an invalid one")
}

// TestSetDebugLogsAResponseOfUnknownLength covers a chunked response, which is what nginx makes
// of one it compresses.
func TestSetDebugLogsAResponseOfUnknownLength(t *testing.T) {
	t.Parallel()

	body := `{"mysql":{"username":"pmm","password":"` + secret + `"}}`

	got := exchange{responseBody: body, responseChunked: true}.run(t)

	require.NotContains(t, got.log, "Content-Length:", "the test server is expected to send no length")
	assert.Contains(t, got.log, `"username": "pmm"`)
	assert.Contains(t, got.log, `"password": "***"`)
	assert.NotContains(t, got.log, secret)
	assert.Equal(t, body, got.clientReceived, "logging must not change what is received")
}

// TestSetDebugKeepsTheRest checks that nothing but the secrets goes missing from the log.
func TestSetDebugKeepsTheRest(t *testing.T) {
	t.Parallel()

	got := exchange{
		requestBody: `{"mysql":{"username":"pmm","port":3306,"password":"","disable_collectors":null,` +
			`"tls_cert":"-----BEGIN CERTIFICATE-----","address":"db.example.com"}}`,
		responseBody: `{"valkey":{"service_id":"s1"},"is_password_set":true,"is_tls_key_set":false,` +
			`"queries":18446744073709551615,"url":"https://pmm-server:8443/graph/d/x?var=a@b",` +
			`"ipv6":"https://[::1]:8443/graph/d/x?var=a@b","user_only":"https://pmm@pmm-server:8443/",` +
			`"example":"SELECT a < b && c > d"}`,
	}.run(t)

	for _, expected := range []string{
		"POST /v1/inventory/services HTTP/1.1\n",
		"Content-Type: application/json\n",
		`"username": "pmm"`,
		`"port": 3306`,
		`"password": ""`,
		`"disable_collectors": null`,
		`"tls_cert": "-----BEGIN CERTIFICATE-----"`,
		`"address": "db.example.com"`,
		"HTTP/1.1 200 OK\n",
		`"service_id": "s1"`,
		`"is_password_set": true`,
		`"is_tls_key_set": false`,
		`"queries": 18446744073709551615`,
		`"url": "https://pmm-server:8443/graph/d/x?var=a@b"`,
		`"ipv6": "https://[::1]:8443/graph/d/x?var=a@b"`,
		`"user_only": "https://pmm@pmm-server:8443/"`,
		`"example": "SELECT a < b && c > d"`,
	} {
		assert.Contains(t, got.log, expected)
	}
}

// TestSetDebugBodiesItCannotRedact checks that such a body is left out of the log and still
// reaches its reader untouched.
func TestSetDebugBodiesItCannotRedact(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		contentType string
		body        string
		expected    string
	}{
		"truncated JSON": {
			contentType: "application/json",
			body:        `{"password":"` + secret + `"`,
			expected:    "(21 bytes of truncated JSON omitted)",
		},
		"invalid JSON": {
			contentType: "application/json",
			body:        `{"password":"` + secret + `",}`,
			expected:    "(23 bytes of invalid JSON omitted)",
		},
		"a page served as JSON": {
			contentType: "application/json",
			body:        "<html>502 Bad Gateway " + secret + "</html>",
			expected:    "(36 bytes of invalid JSON omitted)",
		},
		"JSON followed by something else": {
			contentType: "application/json",
			body:        `{} {"password":"` + secret + `"}`,
			expected:    "(25 bytes of JSON followed by other data omitted)",
		},
		"binary": {
			contentType: "application/zip",
			body:        "PK\x03\x04" + secret,
			expected:    "(application/zip body omitted)",
		},
		"no content type": {
			contentType: noContentType,
			body:        secret,
			expected:    "(body omitted)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := exchange{responseContentType: tc.contentType, responseBody: tc.body}.run(t)

			assert.Contains(t, got.log, tc.expected)
			assert.NotContains(t, got.log, secret)
			assert.Equal(t, tc.body, got.clientReceived, "logging must not change what is received")
		})
	}
}

// uncomparableBody is a request body of a type whose values panic when compared.
type uncomparableBody struct {
	io.Reader

	_ []byte
}

func (uncomparableBody) Close() error { return nil }

// TestSetDebugLeavesOtherRequestBodiesAlone checks that a request body which is not logged is
// passed on as it is.
func TestSetDebugLeavesOtherRequestBodiesAlone(t *testing.T) {
	t.Parallel()

	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		received <- string(body)
	}))
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	rt := httptransport.New(u.Host, "/", []string{"http"})
	ConfigureLocal(rt)
	l, logged := debugLogger()
	SetDebug(rt, l, true)

	body := uncomparableBody{Reader: strings.NewReader("PK\x03\x04" + secret)}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/dump", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/zip")

	resp, err := rt.Transport.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Equal(t, "PK\x03\x04"+secret, <-received, "logging must not change what is sent")
	assert.Contains(t, logged(), "POST /v1/dump HTTP/1.1\n")
	assert.Contains(t, logged(), "(application/zip body omitted)")
	assert.NotContains(t, logged(), secret)
}

// closeRecorder is a body which records that it was closed.
type closeRecorder struct {
	io.ReadCloser

	closed bool
}

func (r *closeRecorder) Close() error {
	r.closed = true

	return r.ReadCloser.Close()
}

// roundTripOver sends a JSON request with body through a debug transport put over next.
func roundTripOver(t *testing.T, next roundTripperFunc, body io.Reader) *http.Request {
	t.Helper()

	rt := httptransport.New("pmm-server:8443", "/", []string{"https"})
	rt.Transport = next
	l, _ := debugLogger()
	SetDebug(rt, l, true)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://pmm-server:8443/v1/inventory/services", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := rt.Transport.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return req
}

// noContent answers a request the way a server with nothing to say does.
func noContent(*http.Request) (*http.Response, error) {
	return &http.Response{Status: "204 No Content", StatusCode: http.StatusNoContent, Proto: "HTTP/1.1", Body: http.NoBody}, nil
}

// TestSetDebugClosesTheRequestBodyItReplaces checks the body the transport below never gets to see.
func TestSetDebugClosesTheRequestBodyItReplaces(t *testing.T) {
	t.Parallel()

	body := &closeRecorder{ReadCloser: io.NopCloser(strings.NewReader(`{"password":"` + secret + `"}`))}

	roundTripOver(t, noContent, body)

	assert.True(t, body.closed, "a transport has to close the request body")
}

func TestSetDebugPassesOnARequestWithoutABody(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]io.Reader{"no body": nil, "http.NoBody": http.NoBody} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var passedOn *http.Request
			req := roundTripOver(t, func(req *http.Request) (*http.Response, error) {
				passedOn = req

				return noContent(req)
			}, body)

			assert.Same(t, req, passedOn, "a request with nothing to log has to be passed on as it is")
		})
	}
}

func TestSetDebugLogsAFailedRequest(t *testing.T) {
	t.Parallel()

	// A port nothing listens on, rather than one a closed test server released for a sibling to take.
	const address = "127.0.0.1:1"

	rt := httptransport.New(address, "/", []string{"http"})
	ConfigureLocal(rt)
	l, logged := debugLogger()
	SetDebug(rt, l, true)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+"/v1/server/version", nil)
	require.NoError(t, err)

	resp, err := rt.Transport.RoundTrip(req)
	if err == nil {
		require.NoError(t, resp.Body.Close())
	}
	require.Error(t, err)
	assert.Contains(t, logged(), "GET /v1/server/version HTTP/1.1\n")
}

// failingBody is a body which cannot be read.
type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("broken pipe") }

func (failingBody) Close() error { return nil }

func TestSetDebugFailsOnAnUnreadableBody(t *testing.T) {
	t.Parallel()

	t.Run("request", func(t *testing.T) {
		t.Parallel()

		const address = "127.0.0.1:1"

		rt := httptransport.New(address, "/", []string{"http"})
		ConfigureLocal(rt)
		l, _ := debugLogger()
		SetDebug(rt, l, true)

		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+address+"/v1/inventory/services", failingBody{})
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")

		resp, err := rt.Transport.RoundTrip(req)
		if err == nil {
			require.NoError(t, resp.Body.Close())
		}
		require.EqualError(t, err, "failed to read the request body: broken pipe")
	})

	t.Run("response", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			rw.Header().Set("Content-Length", "100")
			_, _ = rw.Write([]byte(`{}`))
		}))
		t.Cleanup(server.Close)

		u, err := url.Parse(server.URL)
		require.NoError(t, err)
		rt := httptransport.New(u.Host, "/", []string{"http"})
		ConfigureLocal(rt)
		l, _ := debugLogger()
		SetDebug(rt, l, true)

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/v1/server/version", nil)
		require.NoError(t, err)

		resp, err := rt.Transport.RoundTrip(req)
		if err == nil {
			require.NoError(t, resp.Body.Close())
		}
		require.EqualError(t, err, "failed to read the response body: unexpected EOF")
	})
}

func TestSetDebugDisabled(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	rt := httptransport.New(u.Host, "/", []string{"http"})
	ConfigureLocal(rt)
	l, logged := debugLogger()
	SetDebug(rt, l, false)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/v1/server/version", nil)
	require.NoError(t, err)
	resp, err := rt.Transport.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Empty(t, logged())
}

// TestSetDebugOverridesTheEnvironment checks that go-openapi's own, unredacted dump stays off
// when the environment enables it.
func TestSetDebugOverridesTheEnvironment(t *testing.T) {
	for _, name := range []string{"DEBUG", "SWAGGER_DEBUG"} {
		for _, debug := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s debug=%t", name, debug), func(t *testing.T) {
				t.Setenv(name, "1")

				rt := httptransport.New("pmm-server:8443", "/", []string{"https"})
				require.True(t, rt.Debug, "go-openapi is expected to take its debug mode from the environment")
				ConfigureLocal(rt)

				l, _ := debugLogger()
				SetDebug(rt, l, debug)

				assert.False(t, rt.Debug)
			})
		}
	}
}

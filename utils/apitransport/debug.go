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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/go-openapi/runtime/logger"
)

// redacted is what a secret is replaced with in the log.
const redacted = "***"

// maxIndentedNesting is how deep the objects and arrays of a JSON document may be nested for it to be logged indented.
const maxIndentedNesting = 16

// urlDelimiters are the characters a URL in a text ends at, so a password holding one unencoded is not found.
const urlDelimiters = " \t\n\f\r\"'<>"

// schemePattern matches the start of a URL.
var schemePattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://`)

// SetDebug makes rt, already set up by Configure or ConfigureLocal, log its requests and responses
// to l with secrets redacted, if debug is set.
func SetDebug(rt *httptransport.Runtime, l logger.Logger, debug bool) {
	// go-openapi's own dump is not redacted, and DEBUG or SWAGGER_DEBUG in the environment enables it.
	// rt.SetDebug would also write the package-level flag of its server middleware.
	rt.Debug = false

	if debug {
		rt.Transport = &debugTransport{next: rt.Transport, l: l}
	}
}

// debugTransport logs the requests and responses passing through it with their secrets redacted.
type debugTransport struct {
	next http.RoundTripper
	l    logger.Logger
}

// RoundTrip implements http.RoundTripper.
func (t *debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	hasBody := req.Body != nil && req.Body != http.NoBody
	body, replacement, err := readBody(req.Header.Get("Content-Type"), req.Body, hasBody)
	if err != nil {
		return nil, fmt.Errorf("failed to read the request body: %w", err)
	}
	if replacement != nil {
		// A RoundTripper must not modify the request it is given.
		req = req.Clone(req.Context())
		req.Body = replacement
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	requestLine := fmt.Sprintf("%s %s %s\nHost: %s", req.Method, redactURLCredentials(req.URL.RequestURI()), req.Proto, host)
	t.l.Debugf("%s", dump(requestLine, req.Header, body))

	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return resp, err
	}

	body, replacement, err = readBody(resp.Header.Get("Content-Type"), resp.Body, resp.ContentLength != 0)
	if err != nil {
		return nil, fmt.Errorf("failed to read the response body: %w", err)
	}
	if replacement != nil {
		resp.Body = replacement
	}
	t.l.Debugf("%s", dump(resp.Proto+" "+resp.Status, resp.Header, body))

	return resp, nil
}

// readBody returns the loggable form of a JSON or text body with a copy for its reader to read instead,
// and reports a body of any other type as omitted without reading it.
func readBody(contentType string, body io.ReadCloser, hasBody bool) (string, io.ReadCloser, error) {
	if !hasBody {
		return "", nil, nil
	}

	mediaType, _, _ := mime.ParseMediaType(contentType)
	isJSON := mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
	if !isJSON && !strings.HasPrefix(mediaType, "text/") {
		return "(" + strings.TrimSpace(mediaType+" body omitted") + ")", nil, nil
	}

	content, err := io.ReadAll(body)
	err = errors.Join(err, body.Close())
	if err != nil {
		return "", nil, err
	}
	body = io.NopCloser(bytes.NewReader(content))

	if isJSON && len(content) != 0 {
		return redactJSON(content), body, nil
	}

	return redactURLCredentials(string(content)), body, nil
}

// dump formats a request or a response the way it looks on the wire, headers sorted by name.
func dump(startLine string, header http.Header, body string) string {
	var b strings.Builder
	b.WriteString(startLine)
	b.WriteByte('\n')
	for _, name := range slices.Sorted(maps.Keys(header)) {
		for _, value := range header[name] {
			b.WriteString(name + ": " + redactHeader(name, value) + "\n")
		}
	}
	if body != "" {
		b.WriteString("\n" + body + "\n")
	}

	return b.String()
}

// redactHeader returns the loggable form of a header value.
func redactHeader(name, value string) string {
	switch http.CanonicalHeaderKey(name) {
	case "Authorization", "Proxy-Authorization":
		scheme, _, found := strings.Cut(value, " ")
		if !found {
			return redacted
		}

		return scheme + " " + redacted
	case "Cookie", "Set-Cookie":
		return redacted
	}

	return redactURLCredentials(value)
}

// redactJSON returns a JSON document with its secrets redacted, indented unless it is deeply nested,
// or a note on what is wrong with one that does not parse.
func redactJSON(body []byte) string {
	omitted := func(what string) string {
		return fmt.Sprintf("(%d bytes of %s omitted)", len(body), what)
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	// Numbers are logged the way they were written.
	decoder.UseNumber()
	var document any
	err := decoder.Decode(&document)
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return omitted("truncated JSON")
	case err != nil:
		return omitted("invalid JSON")
	}
	_, err = decoder.Token()
	if !errors.Is(err, io.EOF) {
		return omitted("JSON followed by other data")
	}

	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	if nesting(document) <= maxIndentedNesting {
		// Indentation adds its nesting to every line, which makes a small, deeply nested document huge.
		encoder.SetIndent("", "  ")
	}
	err = encoder.Encode(redactValue(document))
	if err != nil {
		return omitted("invalid JSON")
	}

	return strings.TrimSuffix(b.String(), "\n")
}

// nesting returns how deep the objects and arrays of value are nested.
func nesting(value any) int {
	deepest := 0
	switch value := value.(type) {
	case map[string]any:
		deepest = 1
		for _, field := range value {
			deepest = max(deepest, nesting(field)+1)
		}
	case []any:
		deepest = 1
		for _, item := range value {
			deepest = max(deepest, nesting(item)+1)
		}
	}

	return deepest
}

// redactValue redacts everything under a field with a secret name, and URL passwords in any other string.
func redactValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for name, field := range value {
			if isSecretName(name) {
				value[name] = redactStrings(field)
			} else {
				value[name] = redactValue(field)
			}
		}
	case []any:
		for i, item := range value {
			value[i] = redactValue(item)
		}
	case string:
		return redactURLCredentials(value)
	}

	return value
}

// redactStrings redacts every string in value but the empty ones, which tell an unset secret from a set one.
func redactStrings(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for name, field := range value {
			value[name] = redactStrings(field)
		}
	case []any:
		for i, item := range value {
			value[i] = redactStrings(item)
		}
	case string:
		if value != "" {
			return redacted
		}
	}

	return value
}

// isSecretName tells whether an API field of this name holds a secret.
func isSecretName(name string) bool {
	lower := strings.ToLower(name)
	for _, part := range []string{"password", "secret", "token"} {
		if strings.Contains(lower, part) {
			return true
		}
	}

	return lower == "key" || strings.HasSuffix(lower, "_key") || strings.HasSuffix(name, "Key")
}

// redactURLCredentials redacts the password of every URL in s.
func redactURLCredentials(s string) string {
	schemes := schemePattern.FindAllStringIndex(s, -1)
	if schemes == nil {
		return s
	}

	var b strings.Builder
	written := 0
	for i, scheme := range schemes {
		start, end := scheme[1], len(s)
		if i+1 < len(schemes) {
			// A URL ends where the next one starts, so a password holding "://" is found only up to an "@" before it.
			end = schemes[i+1][0]
		}
		length := strings.IndexAny(s[start:end], urlDelimiters)
		if length >= 0 {
			end = start + length
		}

		colon, at, found := passwordBounds(s[start:end])
		if !found {
			continue
		}
		b.WriteString(s[written : start+colon+1])
		b.WriteString(redacted)
		written = start + at
	}
	b.WriteString(s[written:])

	return b.String()
}

// passwordBounds returns the indexes of the ":" and the "@" around the password in rest,
// the text from the "scheme://" of a URL to the next URL or delimiter.
func passwordBounds(rest string) (int, int, bool) {
	authority := rest
	pathStart := strings.IndexAny(rest, "/?#")
	if pathStart >= 0 {
		authority = rest[:pathStart]
	}

	colon := strings.IndexByte(authority, ':')
	at := strings.LastIndexByte(authority, '@')
	if colon < 0 || (at >= 0 && at < colon) {
		return 0, 0, false
	}
	if at < 0 {
		// A password written with an unencoded "/", "?" or "#" ends the authority early.
		// One that reads as a port up to there cannot be told from a host with a path, and stays in the log.
		_, err := strconv.ParseUint(authority[colon+1:], 10, 16)
		if strings.HasPrefix(authority, "[") || err == nil {
			return 0, 0, false
		}
	}

	// The password may hold an unencoded "@" too, so an "@" in the path of the URL goes with it.
	at = strings.LastIndexByte(rest, '@')

	return colon, at, at > colon
}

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

package assistant

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/percona/pmm/managed/models"
)

const (
	// Time a provider has to start its answer; a model can think before it sends the first byte.
	responseHeaderTimeout = 2 * time.Minute
	// Part of a provider's error response that is read, and the length of the message kept from it.
	maxErrorBodyBytes = 64 << 10
	maxErrorMessage   = 300
)

// completionRequest is a request to an OpenAI-compatible Chat Completions API.
type completionRequest struct {
	Model           string            `json:"model"`
	Messages        []json.RawMessage `json:"messages"`
	Tools           []json.RawMessage `json:"tools,omitempty"`
	Stream          bool              `json:"stream"`
	StreamOptions   *streamOptions    `json:"stream_options,omitempty"`
	ReasoningEffort string            `json:"reasoning_effort,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// failure is a request that the PMM Assistant can't answer.
type failure struct {
	status int
	// message is for the user.
	message    string
	retryAfter time.Duration
	// cause is for the log and for administrators.
	cause error
}

func newProviderClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert
	transport.ResponseHeaderTimeout = responseHeaderTimeout
	return &http.Client{
		Transport: transport,
		// A redirect could take the key and the messages to a host that the administrator did not set.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// complete sends messages and tools to the model provider in settings and returns its event stream, with the usage in it if the
// provider can report that.
func (s *Service) complete(
	ctx context.Context, settings *models.AssistantSettings, messages, tools []json.RawMessage,
) (io.ReadCloser, *failure) {
	request := completionRequest{
		Model:           settings.Model,
		Messages:        messages,
		Tools:           tools,
		Stream:          true,
		ReasoningEffort: settings.ReasoningEffort,
	}
	provider := settings.BaseURL + " " + settings.Model
	withoutUsage := s.withoutUsage.Load()
	if withoutUsage == nil || *withoutUsage != provider {
		request.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	resp, f := s.send(ctx, settings, request)
	// These are the answers to a field that a provider doesn't know.
	if f == nil && request.StreamOptions != nil &&
		(resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity) {
		resp.Body.Close() //nolint:errcheck,gosec
		request.StreamOptions = nil
		resp, f = s.send(ctx, settings, request)
		if f == nil && resp.StatusCode == http.StatusOK {
			s.withoutUsage.Store(&provider)
		}
	}
	if f != nil {
		return nil, f
	}
	f = checkResponse(resp, settings.APIKey.Reveal())
	if f != nil {
		resp.Body.Close() //nolint:errcheck,gosec
		return nil, f
	}
	return resp.Body, nil
}

// send sends one request to the model provider and returns its response, whatever its status is.
func (s *Service) send(ctx context.Context, settings *models.AssistantSettings, request completionRequest) (*http.Response, *failure) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, &failure{status: http.StatusInternalServerError, message: "Failed to prepare the request.", cause: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, &failure{status: http.StatusInternalServerError, message: "Failed to prepare the request.", cause: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	key := settings.APIKey.Reveal()
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := s.provider.Do(req)
	if err != nil {
		f := &failure{status: http.StatusBadGateway, message: "Could not reach the model provider.", cause: err}
		e, ok := errors.AsType[*url.Error](err)
		if ok && e.Timeout() {
			f.message = "The model provider did not answer in time."
		}
		return nil, f
	}
	return resp, nil
}

// checkResponse returns nil for an event stream and the failure in any other response. A failure is always a 502: PMM's UI
// takes 401 and 403 for the end of the PMM session and a missing PMM permission.
func checkResponse(resp *http.Response, key string) *failure {
	f := &failure{status: http.StatusBadGateway}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		f.message = "The model provider refused the key."
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		f.message = "The model provider answered with a redirect, which PMM does not follow. Check the base URL."
	case resp.StatusCode != http.StatusOK:
		f.message = fmt.Sprintf("The model provider answered with HTTP %d", resp.StatusCode)
		detail := errorDetail(resp.Body, key)
		if detail == "" {
			f.message += "."
		} else {
			f.message += ": " + detail
		}
	default:
		mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err == nil && mediaType == "text/event-stream" {
			return nil
		}
		f.message = "The model provider did not stream its answer. Check that the base URL is the root of an OpenAI-compatible API."
	}
	f.cause = fmt.Errorf("model provider answered with HTTP %d", resp.StatusCode)
	return f
}

// errorDetail returns the message in a provider's error response, without the key.
func errorDetail(body io.Reader, key string) string {
	b, err := io.ReadAll(io.LimitReader(body, maxErrorBodyBytes))
	if err != nil {
		return ""
	}
	return cleanMessage(cmp.Or(errorMessage(b), string(b)), key)
}

// cleanMessage bounds a provider's error message and removes the key from it.
func cleanMessage(message, key string) string {
	message = strings.TrimSpace(newKeyRedactor(key)(message))
	if len(message) > maxErrorMessage {
		message = message[:maxErrorMessage] + "..."
	}
	return strings.ToValidUTF8(message, "")
}

// firstEventError returns the error message in the first event of a stream, or "" if it is part of an answer.
func firstEventError(events io.Reader) (string, error) {
	scanner := bufio.NewScanner(events)
	scanner.Buffer(nil, maxEventLineBytes)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if ok {
			return errorMessage([]byte(data)), nil
		}
	}
	return "", cmp.Or(scanner.Err(), io.ErrUnexpectedEOF)
}

// errorMessage returns the message of an error object of the OpenAI API, or "" if b is not one.
func errorMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	err := json.Unmarshal(b, &e)
	if err != nil {
		return ""
	}
	return e.Error.Message
}

// newKeyRedactor returns a function that replaces the key in a text, also where its characters are escaped as in JSON, or as in JSON
// inside of JSON.
func newKeyRedactor(key string) func(string) string {
	if key == "" {
		return func(s string) string { return s }
	}
	var pattern strings.Builder
	for _, r := range key {
		char := regexp.QuoteMeta(string(r))
		if strings.ContainsRune(`"\/`, r) {
			char = `\\*` + char
		}
		fmt.Fprintf(&pattern, `(?:%s|\\+u(?i:%04x))`, char, r)
	}
	re := regexp.MustCompile(pattern.String())
	return func(s string) string { return re.ReplaceAllLiteralString(s, "[key]") }
}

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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	maxRequestBodyBytes = 2 << 20
	maxAnswerDuration   = 10 * time.Minute
	maxEventLineBytes   = 1 << 20

	// Status that nginx also logs for a client that disconnected; it is never sent.
	statusClientClosedRequest = 499
)

// Handler returns the HTTP handler that relays chat completion requests of PMM's UI to the model provider. The system
// prompt is part of the messages the browser sends, so a signed-in user can use the model with a prompt of their own.
func (s *Service) Handler() http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.relay))
}

// relay answers one chat completion request and logs it, never with message text or the key.
func (s *Service) relay(rw http.ResponseWriter, req *http.Request) {
	start := time.Now()
	userID, err := s.grafana.CallerUserID(req.Context(), req.Header)
	if err != nil {
		s.l.WithError(err).Error("Failed to look up the caller.")
		writeFailure(rw, &failure{status: http.StatusInternalServerError, message: "Failed to look up your PMM user."})
		return
	}

	model, f := s.answer(rw, req, userID)
	status := http.StatusOK
	if f != nil {
		status = f.status
	}
	l := s.l.WithFields(logrus.Fields{"user_id": userID, "model": model, "duration": time.Since(start), "status": status})
	switch {
	case f == nil:
		l.Info("Answered an assistant request.")
	case status == statusClientClosedRequest:
		l.Info("An assistant request was canceled by its client.")
	case f.cause != nil:
		l.WithError(f.cause).Warn("Failed to answer an assistant request.")
	default:
		l.Info("Refused an assistant request.")
	}
}

// answer relays one request to the provider and its events to rw. It returns the model, empty if the request did not get
// that far, and the failure that it already wrote to rw.
func (s *Service) answer(rw http.ResponseWriter, req *http.Request, userID int) (string, *failure) {
	fail := func(model string, f *failure) (string, *failure) {
		if req.Context().Err() != nil {
			return model, &failure{status: statusClientClosedRequest}
		}
		writeFailure(rw, f)
		return model, f
	}

	release, f := s.limits.acquire(limitKey(userID, req.Header), time.Now())
	if f != nil {
		return fail("", f)
	}
	defer release()

	messages, tools, f := readRequest(rw, req)
	if f != nil {
		return fail("", f)
	}
	settings, err := s.settings()
	if err != nil {
		return fail("", &failure{status: http.StatusInternalServerError, message: "Failed to read the assistant settings.", cause: err})
	}
	if !settings.Enabled || !settings.IsConfigured() {
		return fail("", &failure{
			status:  http.StatusPreconditionFailed,
			message: "The PMM Assistant is not set up. A PMM administrator can turn it on in the settings.",
		})
	}

	ctx, cancel := context.WithTimeout(req.Context(), maxAnswerDuration)
	defer cancel()
	events, f := s.complete(ctx, settings, messages, tools)
	if f != nil {
		return fail(settings.Model, f)
	}
	defer events.Close() //nolint:errcheck

	rw.Header().Set("Content-Type", "text/event-stream")
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	// Keeps a proxy in front of PMM from holding the answer back.
	rw.Header().Set("X-Accel-Buffering", "no")
	err = copyEvents(rw, events, settings.APIKey.Reveal())
	switch {
	case err == nil:
		return settings.Model, nil
	case req.Context().Err() != nil:
		return settings.Model, &failure{status: statusClientClosedRequest}
	}

	f = &failure{status: http.StatusBadGateway, message: "The model provider stopped in the middle of its answer.", cause: err}
	if ctx.Err() != nil {
		f.message = fmt.Sprintf("The answer took longer than %.0f minutes.", maxAnswerDuration.Minutes())
	}
	// The response has started, so its reader finds the failure in the stream.
	fmt.Fprintf(rw, "\n\ndata: %s\n\n", errorBody(f.message)) //nolint:errcheck
	return settings.Model, f
}

// readRequest returns the messages and the tools of a chat completion request, the only fields taken from the client.
func readRequest(rw http.ResponseWriter, req *http.Request) ([]json.RawMessage, []json.RawMessage, *failure) {
	b, err := io.ReadAll(http.MaxBytesReader(rw, req.Body, maxRequestBodyBytes))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return nil, nil, &failure{
			status:  http.StatusRequestEntityTooLarge,
			message: "This conversation is too long for the PMM Assistant. Start a new one.",
		}
	}
	if err != nil {
		return nil, nil, &failure{status: http.StatusBadRequest, message: "Failed to read the request."}
	}

	var body struct {
		Messages []json.RawMessage `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
	}
	err = json.Unmarshal(b, &body)
	if err != nil || len(body.Messages) == 0 {
		return nil, nil, &failure{status: http.StatusBadRequest, message: "The request must be a JSON object with messages."}
	}
	return body.Messages, body.Tools, nil
}

// copyEvents copies an event stream line by line, so that every event leaves at once and a key in it can be redacted.
func copyEvents(rw http.ResponseWriter, events io.Reader, key string) error {
	redact := newKeyRedactor(key)
	rc := http.NewResponseController(rw)
	r := bufio.NewReaderSize(events, maxEventLineBytes)
	for {
		line, err := r.ReadSlice('\n')
		isLast := errors.Is(err, io.EOF)
		if err != nil && !isLast {
			return fmt.Errorf("failed to read the answer: %w", err)
		}
		_, err = io.WriteString(rw, redact(string(line)))
		if err != nil {
			return fmt.Errorf("failed to send the answer: %w", err)
		}
		err = rc.Flush()
		if err != nil {
			return fmt.Errorf("failed to send the answer: %w", err)
		}
		if isLast {
			return nil
		}
	}
}

// writeFailure writes f in the shape of an OpenAI API error.
func writeFailure(rw http.ResponseWriter, f *failure) {
	if f.retryAfter > 0 {
		rw.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(f.retryAfter.Seconds()))))
	}
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(f.status)
	rw.Write(errorBody(f.message)) //nolint:errcheck,gosec
}

func errorBody(message string) []byte {
	b, err := json.Marshal(map[string]any{"error": map[string]string{"message": message}})
	if err != nil {
		return []byte(`{"error":{}}`)
	}
	return b
}

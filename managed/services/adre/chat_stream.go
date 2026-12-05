// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package adre

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	// ChatIdleTimeout stops an answer when HolmesGPT sends nothing for this long. It is above HolmesGPT's
	// 10-minute model call timeout (LLM_REQUEST_TIMEOUT), so HolmesGPT reports a stuck call itself.
	ChatIdleTimeout = 15 * time.Minute
	// ChatMaxDuration stops an answer that takes longer than this in total.
	ChatMaxDuration = 30 * time.Minute
)

var (
	errStreamIdle    = errors.New("no data from HolmesGPT within the idle limit")
	errStreamTooLong = errors.New("HolmesGPT answer reached its time limit")
	errChatNoAnswer  = errors.New("HolmesGPT ended without an answer; the holmesgpt container log shows why")
	errChatPaused    = errors.New("HolmesGPT is waiting for a browser tool result, which only the streamed chat can return")
)

// chatStopError says, in words for the user, why a HolmesGPT answer stopped before it finished.
type chatStopError struct {
	msg string
	err error
}

func (e *chatStopError) Error() string { return e.msg }

func (e *chatStopError) Unwrap() error { return e.err }

// streamChat runs one chat over HolmesGPT's stream under the client's idle and total limits.
// A non-nil opened runs once HolmesGPT has accepted the request, before any chunk arrives.
// A non-nil forward gets every chunk as it arrives; its error stops the stream and is returned with an empty outcome.
// Otherwise the outcome holds what arrived, also when the error is not nil.
func (c *Client) streamChat(ctx context.Context, req *ChatRequest, opened func(), forward func([]byte) error) (holmesStreamOutcome, error) {
	maxCtx, cancelMax := context.WithTimeoutCause(ctx, c.maxDuration, errStreamTooLong)
	defer cancelMax()
	ctx, cancel := context.WithCancelCause(maxCtx)
	defer cancel(nil)
	idle := time.AfterFunc(c.idle, func() { cancel(errStreamIdle) })
	defer idle.Stop()

	body, err := c.openChatStream(ctx, req)
	if err != nil {
		stopErr := c.limitError(ctx)
		if stopErr != nil {
			return holmesStreamOutcome{}, stopErr
		}
		return holmesStreamOutcome{}, err
	}
	defer func() { _ = body.Close() }()
	if opened != nil {
		opened()
	}

	var acc bytes.Buffer
	buf := make([]byte, 32*1024) //nolint:mnd
	var readErr error
	for {
		n, err := body.Read(buf)
		if n > 0 {
			idle.Reset(c.idle)
			acc.Write(buf[:n])
			if forward != nil {
				fwdErr := forward(buf[:n])
				if fwdErr != nil {
					return holmesStreamOutcome{}, fwdErr
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}

	out, sawErr, parseErr := parseHolmesSSEStream(bytes.NewReader(acc.Bytes()), nil)
	if parseErr != nil {
		c.l.Warnf("parseHolmesSSEStream: %v", parseErr)
	}
	out.SawError = sawErr
	if readErr != nil {
		stopErr := c.limitError(ctx)
		if stopErr == nil {
			stopErr = &chatStopError{msg: "The connection to HolmesGPT broke before the answer finished: " + readErr.Error(), err: readErr}
		}
		return out, stopErr
	}
	return out, nil
}

// limitError is the reason ctx ended: a chatStopError for a HolmesGPT limit, the cause for any other end, or nil.
func (c *Client) limitError(ctx context.Context) error {
	cause := context.Cause(ctx)
	switch {
	case errors.Is(cause, errStreamIdle):
		return &chatStopError{
			msg: fmt.Sprintf("HolmesGPT sent nothing for %d minutes, so the answer was stopped. "+
				"The model may be too slow for this question: try a faster model or a narrower question.", int(c.idle.Minutes())),
			err: errStreamIdle,
		}
	case errors.Is(cause, errStreamTooLong):
		return &chatStopError{
			msg: fmt.Sprintf("HolmesGPT's answer took longer than %d minutes and was stopped. "+
				"Try a narrower question or a faster model.", int(c.maxDuration.Minutes())),
			err: errStreamTooLong,
		}
	default:
		return cause
	}
}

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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// chatRequestBody is the incoming POST /v1/adre/chat body.
type chatRequestBody struct {
	ChatRequest

	ConversationID   any     `json:"conversation_id"`
	Mode             *string `json:"mode,omitempty"`
	DashboardContext string  `json:"dashboard_context,omitempty"`
}

func parseConversationID(v any) (int64, error) {
	if v == nil {
		return 0, errors.New("conversation_id is required")
	}
	switch t := v.(type) {
	case float64:
		return int64(t), nil
	case json.Number:
		return t.Int64()
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, errors.New("conversation_id is required")
		}
		return strconv.ParseInt(s, 10, 64)
	default:
		return 0, errors.New("invalid conversation_id type")
	}
}

func toolNameFromHolmesToolPayload(raw []byte) string {
	var m map[string]any
	err := json.Unmarshal(raw, &m)
	if err != nil {
		return ""
	}
	if s, ok := m["tool_name"].(string); ok && s != "" {
		return s
	}
	if s, ok := m["name"].(string); ok && s != "" {
		return s
	}
	return ""
}

func persistAdreToolJSON(q *reform.DB, conversationID int64, raw []byte) error {
	name := toolNameFromHolmesToolPayload(raw)
	content := ""
	msg := &models.AdreMessage{
		ConversationID: conversationID,
		Role:           "tool",
		Content:        content,
		ToolName:       name,
		ToolResultJSON: append([]byte(nil), raw...),
	}
	return models.CreateAdreMessage(q, msg)
}

func persistAdreToolCalls(q *reform.DB, conversationID int64, calls []any) error {
	for _, c := range calls {
		raw, err := json.Marshal(c)
		if err != nil {
			continue
		}
		if err := persistAdreToolJSON(q, conversationID, raw); err != nil { //nolint:noinlineerr
			return err
		}
	}
	return nil
}

func (h *Handlers) postChatWithPersistence(w http.ResponseWriter, r *http.Request, settings *models.Settings, body *chatRequestBody) {
	login, ok := h.resolveUserLogin(w, r)
	if !ok {
		return
	}
	convID, err := parseConversationID(body.ConversationID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	conv, err := models.GetAdreConversationOwned(h.db, convID, login)
	if err != nil {
		h.l.Errorf("GetAdreConversationOwned: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "Failed to load conversation")
		return
	}
	if conv == nil {
		writeNotFound(w)
		return
	}

	ask := strings.TrimSpace(body.Ask)
	// A follow-up that only carries frontend tool results resumes the paused turn: the question is already saved.
	resuming := len(body.FrontendToolResults) > 0
	var hist []any
	if resuming {
		hist, err = h.pausedHolmesHistory(convID, body.ConversationHistory)
	} else {
		userMsg := &models.AdreMessage{
			ConversationID: convID,
			Role:           "user",
			Content:        ask,
		}
		err = models.CreateAdreMessage(h.db, userMsg)
		if err != nil {
			h.l.Errorf("CreateAdreMessage user: %v", err)
			writeJSONError(w, http.StatusInternalServerError, "Failed to save message")
			return
		}
		err = models.TouchAdreConversationLastMessage(h.db, convID, userMsg.CreatedAt)
		if err != nil {
			h.l.Warnf("TouchAdreConversationLastMessage: %v", err)
		}
		hist, err = h.holmesHistoryForTurn(convID, userMsg.ID, settings)
	}
	if err != nil {
		h.l.Errorf("Load Holmes history: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "Failed to load history")
		return
	}

	mode := "fast" //nolint:goconst
	if body.Mode != nil {
		m := strings.TrimSpace(*body.Mode)
		switch m {
		case "investigation": //nolint:goconst
			mode = "investigation"
		case "fast", "chat":
			mode = "fast"
		}
	} else if settings.Adre.DefaultChatMode == "investigation" {
		mode = "investigation"
	}
	req := &body.ChatRequest
	req.ConversationHistory = hist
	req.Model = resolveChatModel(settings, mode, req.Model)
	req.BehaviorControls = ResolveBehaviorControlsForPostChat(settings, mode)
	req.AdditionalSystemPrompt = WithKubernetesGuidance(h.db, webChatSystemPrompt(settings, mode))
	// The page context rides on the question, not the system prompt, so the system prompt stays byte-identical
	// across turns and pages and the provider's prompt cache keeps hitting.
	if resuming {
		req.Ask = ""
	} else if dc := strings.TrimSpace(body.DashboardContext); dc != "" {
		if len(dc) > maxDashboardContextBytes {
			dc = dc[:maxDashboardContextBytes] + "\n... (truncated)"
		}
		req.Ask = ask + "\n\n" + dc
	}

	client := h.holmesClient(settings)
	if req.Stream {
		h.postChatStream(w, r, settings, client, req, conv, login, ask)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.reqTimeout)
	defer cancel()
	chatStart := time.Now()
	resp, err := client.Chat(ctx, req)
	if err != nil {
		h.l.Warnf("HolmesGPT Chat: %v", err)
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if len(resp.ConversationHistory) > 0 {
		raw, err := json.Marshal(resp.ConversationHistory)
		if err == nil {
			h.saveHolmesHistory(convID, raw)
		}
	}
	asst := &models.AdreMessage{
		ConversationID: convID,
		Role:           "assistant",
		Content:        resp.Analysis,
		Model:          req.Model,
	}
	ApplyHolmesUsageToAdreMessage(asst, req.Model, resp.Metadata)
	if err := models.CreateAdreMessage(h.db, asst); err != nil { //nolint:noinlineerr
		h.l.Errorf("CreateAdreMessage assistant: %v", err)
	}
	msgID := asst.ID
	convIDCopy := convID
	_, _ = RecordHolmesUsage(ctx, UsageRecordInput{
		DB:                 h.db,
		Feature:            HolmesFeatureAdreChat,
		FeatureRef:         strconv.FormatInt(msgID, 10),
		AdreConversationID: &convIDCopy,
		Model:              req.Model,
		Metadata:           resp.Metadata,
		TriggeredBy:        login,
		Stream:             false,
		LatencyMs:          int(time.Since(chatStart).Milliseconds()),
		AdreMessageID:      &msgID,
	})
	_ = models.TouchAdreConversationLastMessage(h.db, convID, asst.CreatedAt)
	if err := persistAdreToolCalls(h.db, convID, resp.ToolCalls); err != nil { //nolint:noinlineerr
		h.l.Warnf("persistAdreToolCalls: %v", err)
	}
	h.maybeAutotitleConversation(convID, login, ask)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil { //nolint:noinlineerr
		h.l.Errorf("Encode chat: %v", err)
	}
}

// holmesHistoryForTurn returns the conversation_history for a new question: the history Holmes returned last turn,
// sent back verbatim so the provider's prompt cache and earlier tool results carry over; otherwise (older
// conversations) one rebuilt from the persisted messages before beforeMsgID.
func (h *Handlers) holmesHistoryForTurn(convID, beforeMsgID int64, settings *models.Settings) ([]any, error) {
	raw, err := models.GetAdreHolmesHistory(h.db, convID)
	if err != nil {
		return nil, err
	}
	maxMsgs := MaxConversationMessages(settings)
	if hist := decodeHolmesHistory(raw); hist != nil {
		return TrimHolmesHistory(stripThinking(hist), maxMsgs, holmesHistoryMaxBytes), nil
	}
	prior, err := models.LoadAdreMessagesForHolmesHistory(h.db, convID, beforeMsgID)
	if err != nil {
		return nil, err
	}
	hist := TrimConversationHistory(MessagesToHolmesHistory(prior), maxMsgs)
	return EnsureHolmesLeadingSystemMessage(hist), nil
}

// pausedHolmesHistory returns the history saved when Holmes paused for frontend tools, else the one the browser sent.
func (h *Handlers) pausedHolmesHistory(convID int64, fromClient []any) ([]any, error) {
	raw, err := models.GetAdreHolmesHistory(h.db, convID)
	if err != nil {
		return nil, err
	}
	if hist := decodeHolmesHistory(raw); hist != nil {
		return hist, nil
	}
	return fromClient, nil
}

func (h *Handlers) saveHolmesHistory(convID int64, raw json.RawMessage) {
	err := models.SaveAdreHolmesHistory(h.db, convID, raw)
	if err != nil {
		h.l.Warnf("SaveAdreHolmesHistory: %v", err)
	}
}

func (h *Handlers) maybeAutotitleConversation(convID int64, login, ask string) {
	conv, err := models.GetAdreConversationOwned(h.db, convID, login)
	if err != nil || conv == nil {
		return
	}
	if conv.Title != models.DefaultAdreChatTitle {
		return
	}
	t := models.TruncateAdreTitle(ask)
	if t == "" {
		return
	}
	conv.Title = t
	if err := models.UpdateAdreConversation(h.db, conv); err != nil { //nolint:noinlineerr
		h.l.Warnf("UpdateAdreConversation autotitle: %v", err)
	}
}

var (
	errStreamIdle    = errors.New("no data from HolmesGPT within the idle limit")
	errStreamTooLong = errors.New("chat stream reached its time limit")
)

// sseWriter serializes writes to the browser, so a keepalive comment never lands inside a line.
type sseWriter struct {
	mu          sync.Mutex
	w           io.Writer
	f           http.Flusher
	atLineStart bool
	err         error
}

func (s *sseWriter) write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeLocked(p)
}

func (s *sseWriter) writeLocked(p []byte) error {
	if s.err != nil || len(p) == 0 {
		return s.err
	}
	_, s.err = s.w.Write(p)
	if s.err == nil {
		s.f.Flush()
		s.atLineStart = p[len(p)-1] == '\n'
	}
	return s.err
}

// keepalive sends an SSE comment, which the UI ignores, unless a line is half sent.
func (s *sseWriter) keepalive() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.atLineStart {
		_ = s.writeLocked([]byte(": keepalive\n"))
	}
}

// sseError is the data of an error event in HolmesGPT's format, which the UI shows in the chat.
type sseError struct {
	Msg     string `json:"msg"`
	Success bool   `json:"success"`
}

func (s *sseWriter) writeError(msg string) {
	data, err := json.Marshal(sseError{Msg: msg})
	if err != nil {
		return
	}
	_ = s.write([]byte("\nevent: error\ndata: " + string(data) + "\n\n"))
}

// streamErrorMessage says, for the chat window, why an answer stopped.
func (h *Handlers) streamErrorMessage(cause, err error) string {
	switch {
	case errors.Is(cause, errStreamIdle):
		return fmt.Sprintf("HolmesGPT sent nothing for %d minutes, so the answer was stopped. "+
			"The model may be too slow for this question: try a faster model or a narrower question.", int(h.streamIdle.Minutes()))
	case errors.Is(cause, errStreamTooLong):
		return fmt.Sprintf("The answer took longer than %d minutes and was stopped. "+
			"Try a narrower question or a faster model.", int(h.streamMax.Minutes()))
	default:
		return "The connection to HolmesGPT broke before the answer finished: " + err.Error()
	}
}

func (h *Handlers) postChatStream(w http.ResponseWriter, r *http.Request, _ *models.Settings, client *Client, req *ChatRequest, conv *models.AdreConversation, login, ask string) { //nolint:lll
	convID := conv.ID
	l := h.l.WithField("conversation_id", convID)
	maxCtx, cancelMax := context.WithTimeoutCause(r.Context(), h.streamMax, errStreamTooLong)
	defer cancelMax()
	ctx, cancel := context.WithCancelCause(maxCtx)
	defer cancel(nil)
	unreg := h.streams.Register(convID, func() { cancel(context.Canceled) })
	defer unreg()
	idle := time.AfterFunc(h.streamIdle, func() { cancel(errStreamIdle) })
	defer idle.Stop()

	streamStart := time.Now()
	streamBody, err := client.ChatStream(ctx, req)
	if err != nil {
		l.Warnf("HolmesGPT ChatStream: %v", err)
		msg := err.Error()
		cause := context.Cause(ctx)
		if errors.Is(cause, errStreamIdle) || errors.Is(cause, errStreamTooLong) {
			msg = h.streamErrorMessage(cause, err)
		}
		writeJSONError(w, http.StatusBadGateway, msg)
		return
	}
	defer func() { _ = streamBody.Close() }()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}
	sse := &sseWriter{w: w, f: flusher, atLineStart: true}

	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Go(func() {
		t := time.NewTicker(h.keepalive)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				sse.keepalive()
			}
		}
	})

	var acc bytes.Buffer
	buf := make([]byte, 32*1024) //nolint:mnd
	var readErr error
	for {
		n, err := streamBody.Read(buf)
		if n > 0 {
			idle.Reset(h.streamIdle)
			acc.Write(buf[:n])
			if sse.write(buf[:n]) != nil {
				break
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	close(done)
	wg.Wait()

	if sse.err != nil {
		l.Debugf("Chat stream to the browser ended: %v; assistant message not persisted", sse.err)
		return
	}
	if readErr != nil {
		cause := context.Cause(ctx)
		if errors.Is(cause, context.Canceled) {
			l.Debug("Chat stream canceled; assistant message not persisted")
			return
		}
		reason := readErr
		if cause != nil {
			reason = cause
		}
		l.Warnf("HolmesGPT chat stream failed after %s: %v", time.Since(streamStart).Round(time.Second), reason)
		sse.writeError(h.streamErrorMessage(cause, readErr))
		return
	}

	out, sawErr, parseErr := parseHolmesSSEStream(bytes.NewReader(acc.Bytes()), nil)
	if parseErr != nil {
		l.Warnf("parseHolmesSSEStream: %v", parseErr)
	}
	if ctx.Err() != nil {
		l.Debug("Chat stream context canceled; assistant message not persisted")
		return
	}
	if sawErr {
		l.Debug("Holmes stream ended with error event; assistant message not persisted")
		return
	}
	if !out.Paused && strings.TrimSpace(out.Analysis) == "" {
		l.Warnf("HolmesGPT chat stream ended without an answer after %s", time.Since(streamStart).Round(time.Second))
		sse.writeError("HolmesGPT ended without an answer. The holmesgpt container log shows why.")
		return
	}
	if len(out.ConversationHistory) > 0 {
		h.saveHolmesHistory(convID, out.ConversationHistory)
	}
	if out.Paused && strings.TrimSpace(out.Analysis) == "" {
		// Waiting for frontend tool results; Holmes reports no usage on approval_required, the resumed turn does.
		return
	}
	asst := &models.AdreMessage{
		ConversationID: convID,
		Role:           "assistant",
		Content:        out.Analysis,
		Model:          req.Model,
	}
	ApplyHolmesUsageToAdreMessage(asst, req.Model, out.Metadata)
	if err := models.CreateAdreMessage(h.db, asst); err != nil { //nolint:noinlineerr
		h.l.Errorf("CreateAdreMessage assistant (stream): %v", err)
		return
	}
	msgID := asst.ID
	convIDCopy := convID
	_, _ = RecordHolmesUsage(ctx, UsageRecordInput{
		DB:                 h.db,
		Feature:            HolmesFeatureAdreChat,
		FeatureRef:         strconv.FormatInt(msgID, 10),
		AdreConversationID: &convIDCopy,
		Model:              req.Model,
		Metadata:           out.Metadata,
		TriggeredBy:        login,
		Stream:             true,
		LatencyMs:          int(time.Since(streamStart).Milliseconds()),
		AdreMessageID:      &msgID,
	})
	_ = models.TouchAdreConversationLastMessage(h.db, convID, asst.CreatedAt)
	for _, raw := range out.ToolResultJSONRows {
		err := persistAdreToolJSON(h.db, convID, raw)
		if err != nil {
			h.l.Warnf("persistAdreToolJSON stream: %v", err)
		}
	}
	h.maybeAutotitleConversation(convID, login, ask)
}

// webChatSystemPrompt is the chat prompt for the PMM web chat, which can draw chart blocks.
func webChatSystemPrompt(settings *models.Settings, mode string) string {
	return strings.TrimRight(ResolveChatSystemPrompt(settings, mode), "\n") + "\n\n" + ChartGuidance
}

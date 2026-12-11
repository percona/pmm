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
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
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
	ctx := r.Context()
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
	if hist := decodeHolmesHistory(raw); hist != nil && !endsWithPendingToolCall(hist) {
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

// sseWriter serializes writes of an SSE stream to the browser, so a keepalive comment never lands inside a line.
type sseWriter struct {
	mu          sync.Mutex
	w           http.ResponseWriter
	f           http.Flusher
	started     bool
	atLineStart bool
	err         error
}

func (s *sseWriter) write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeLocked(p)
}

// start sends the SSE response headers, so keepalives can flow before HolmesGPT's first event.
func (s *sseWriter) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startLocked()
}

func (s *sseWriter) startLocked() {
	if s.started {
		return
	}
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.Header().Set("Cache-Control", "no-cache")
	s.w.Header().Set("Connection", "keep-alive")
	s.started = true
	s.f.Flush()
}

func (s *sseWriter) writeLocked(p []byte) error {
	if s.err != nil || len(p) == 0 {
		return s.err
	}
	s.startLocked()
	_, s.err = s.w.Write(p)
	if s.err == nil {
		s.f.Flush()
		s.atLineStart = p[len(p)-1] == '\n'
	}
	return s.err
}

// keepalive sends an SSE comment, which the UI ignores, once the stream started and unless a line is half sent.
func (s *sseWriter) keepalive() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started && s.atLineStart {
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

func (h *Handlers) postChatStream(w http.ResponseWriter, r *http.Request, _ *models.Settings, client *Client, req *ChatRequest, conv *models.AdreConversation, login, ask string) { //nolint:lll
	convID := conv.ID
	l := h.l.WithField("conversation_id", convID)
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	unreg := h.streams.Register(convID, func() { cancel(context.Canceled) })
	defer unreg()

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

	streamStart := time.Now()
	out, err := client.streamChat(ctx, req, sse.start, sse.write)
	close(done)
	wg.Wait()

	switch {
	case (sse.err != nil || errors.Is(err, context.Canceled)) && strings.TrimSpace(out.Analysis) == "":
		l.Debugf("Chat stream ended before the answer (browser: %v, stream: %v)", sse.err, err)
		h.saveStoppedAnswer(l, convID)
		return
	case !sse.started:
		l.Warnf("HolmesGPT chat stream: %v", err)
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	case out.SawError:
		l.Debug("Holmes stream ended with error event; assistant message not persisted")
		return
	}
	answered := strings.TrimSpace(out.Analysis) != ""
	if err != nil {
		if !answered {
			l.Warnf("HolmesGPT chat stream failed after %s: %v", time.Since(streamStart).Round(time.Second), err)
			sse.writeError(err.Error())
			return
		}
		if errors.Is(err, context.Canceled) {
			l.Debug("The browser left after the answer arrived")
		} else {
			l.Warnf("HolmesGPT chat stream broke after the answer: %v", err)
		}
	}
	if len(out.ConversationHistory) > 0 {
		h.saveHolmesHistory(convID, out.ConversationHistory)
	}
	if out.Paused && !answered {
		// Waiting for frontend tool results; Holmes reports no usage on approval_required, the resumed turn does.
		return
	}
	if !answered {
		l.Warnf("HolmesGPT chat stream ended without an answer after %s", time.Since(streamStart).Round(time.Second))
		sse.writeError(errChatNoAnswer.Error())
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

// StoppedAnswer is the answer of a turn the user stopped; the UI shows the same text (STOPPED_ANSWER).
const StoppedAnswer = "_Stopped before the answer was finished._"

// saveStoppedAnswer closes a stopped turn, or the next turn's history would hold an unanswered question that the
// model then answers.
func (h *Handlers) saveStoppedAnswer(l *logrus.Entry, convID int64) {
	err := models.CreateAdreMessage(h.db, &models.AdreMessage{
		ConversationID: convID,
		Role:           "assistant",
		Content:        StoppedAnswer,
	})
	var pqErr *pq.Error
	switch {
	case err == nil:
	case errors.As(err, &pqErr) && pqErr.Code == "23503":
		// A conversation deleted while it answered is gone with its messages.
		l.Debugf("Save the stopped answer: %v", err)
	default:
		l.Warnf("Save the stopped answer: %v", err)
	}
}

// webChatSystemPrompt is the chat prompt for the PMM web chat, which can draw chart blocks.
func webChatSystemPrompt(settings *models.Settings, mode string) string {
	return strings.TrimRight(ResolveChatSystemPrompt(settings, mode), "\n") + "\n\n" + ChartGuidance
}

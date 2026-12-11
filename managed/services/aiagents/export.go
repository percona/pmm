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

package aiagents

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/models"
)

const (
	exportAudit = "audit"
	exportAlert = "alert"
	exportTest  = "test"

	webhookTimeout     = 10 * time.Second
	webhookParallel    = 8
	auditExportMax     = 100000
	defaultExportHours = 168
	maxExportHours     = 24 * 90
)

// webhookExporter sends audit events and alerts to the configured webhook. Sending never blocks the caller: at most
// webhookParallel events are in flight, and an event beyond that is dropped and logged.
type webhookExporter struct {
	l *logrus.Entry
	// base outlives the requests that export events: sending never waits for them.
	base     context.Context //nolint:containedctx
	settings func() ExportSettings
	client   *http.Client
	slots    chan struct{}
}

func newWebhookExporter(l *logrus.Entry, settings func() ExportSettings) *webhookExporter {
	return &webhookExporter{
		l:        l,
		base:     context.Background(),
		settings: settings,
		client:   &http.Client{Timeout: webhookTimeout},
		slots:    make(chan struct{}, webhookParallel),
	}
}

// send exports an event of the given kind when the settings ask for it.
func (w *webhookExporter) send(kind string, record map[string]any) {
	e := w.settings()
	if e.WebhookURL == "" || (kind == exportAudit && !e.Events.Audit) || (kind == exportAlert && !e.Events.Alerts) {
		return
	}
	select {
	case w.slots <- struct{}{}:
	default:
		w.l.Warnf("Webhook busy, %s event dropped.", kind)
		return
	}
	go func() {
		defer func() { <-w.slots }()
		ctx, cancel := context.WithTimeout(w.base, webhookTimeout)
		defer cancel()
		_, err := w.post(ctx, e, kind, record)
		if err != nil {
			w.l.Warnf("Webhook export of a %s event failed: %v.", kind, err)
		}
	}()
}

// post sends one event and returns the webhook's HTTP status.
func (w *webhookExporter) post(ctx context.Context, e ExportSettings, kind string, record map[string]any) (int, error) {
	body, err := webhookPayload(e.Format, kind, record, time.Now())
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if h := webhookAuthorization(e.Format, e.Token); h != "" {
		req.Header.Set("Authorization", h)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()                             //nolint:errcheck
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024)) //nolint:mnd
	if resp.StatusCode >= http.StatusMultipleChoices {
		return resp.StatusCode, fmt.Errorf("HTTP %d: %.200s", resp.StatusCode, b)
	}
	return resp.StatusCode, nil
}

func webhookAuthorization(format, token string) string {
	switch {
	case token == "":
		return ""
	case format == exportFormatSplunkHEC:
		return "Splunk " + token
	default:
		return "Bearer " + token
	}
}

// webhookPayload is the body of one event: a Splunk HEC event, or a generic JSON envelope.
func webhookPayload(format, kind string, record map[string]any, now time.Time) ([]byte, error) {
	if format == exportFormatSplunkHEC {
		return json.Marshal(map[string]any{
			"time":       float64(now.UnixMilli()) / 1000, //nolint:mnd
			"host":       "pmm-server",
			"source":     "pmm-ai-agents",
			"sourcetype": "pmm:ai-agents:" + kind,
			"event":      record,
		})
	}
	return json.Marshal(map[string]any{
		"source": "pmm-ai-agents",
		"type":   kind,
		"time":   rfc3339(now),
		"event":  record,
	})
}

func auditRecord(e *models.AIAgentAudit) map[string]any {
	return map[string]any{
		"time": rfc3339(e.TS), "actor": e.Actor, "agent": e.Agent, "action": e.Action, "tool": e.Tool,
		"result": e.Result, "detail": e.Detail,
	}
}

var auditCSVHeader = []string{"time", "actor", "agent", "action", "tool", "result", "detail"}

func writeAuditCSV(w io.Writer, rows []*models.AIAgentAudit) error {
	cw := csv.NewWriter(w)
	err := cw.Write(auditCSVHeader)
	if err != nil {
		return err
	}
	for _, e := range rows {
		err := cw.Write([]string{rfc3339(e.TS), e.Actor, e.Agent, e.Action, e.Tool, e.Result, e.Detail})
		if err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// exportAuditLog serves the audit log of the last hours as a CSV or JSON download, oldest first.
func (s *Service) exportAuditLog(w http.ResponseWriter, r *http.Request, _ []string) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		writeError(w, http.StatusBadRequest, "format must be csv or json")
		return
	}
	hours := defaultExportHours
	v, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err == nil {
		hours = max(1, min(v, maxExportHours))
	}
	to := time.Now()
	rows, err := models.ListAIAgentAudit(s.db.Querier, auditExportMax, to.Add(-time.Duration(hours)*time.Hour), to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := "ai-agents-audit-" + to.UTC().Format("20060102T150405Z") + "." + format
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	s.audit(s.actor(r), "*", "audit.export", "", "ok", map[string]any{"format": format, "hours": hours, "rows": len(rows)})
	if format == "json" {
		out := make([]map[string]any, 0, len(rows))
		for _, e := range rows {
			out = append(out, auditRecord(e))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	err = writeAuditCSV(w, rows)
	if err != nil {
		s.l.Warnf("Audit export interrupted: %v.", err)
	}
}

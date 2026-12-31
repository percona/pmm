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

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/percona/pmm/api/actions/v1/json/client/actions_service"
	"github.com/percona/pmm/api/qan/v1/json/client/qan_service"
	"github.com/percona/pmm/api/server/v1/json/client/server_service"
	"github.com/percona/pmm/managed/utils/auth"
)

// callerAuth carries the credentials of the MCP caller in one canonical form: a
// token as a Bearer Authorization without a cookie, anything else as received.
// Every backing PMM API call sends them again, so nginx authorizes each call
// against the caller's own role.
type callerAuth struct {
	authorization string
	cookie        string
	// key identifies the caller to the limits, as callerKey builds it.
	key string
}

// callerAuthFromHeader extracts the caller's credentials from the MCP request headers.
func callerAuthFromHeader(h http.Header) callerAuth {
	token := auth.GetTokenFromHeaders(h)
	if token != "" {
		return callerAuth{authorization: "Bearer " + token, key: callerKey(token, "", "")}
	}

	authorization, cookie := h.Get("Authorization"), h.Get("Cookie")
	return callerAuth{authorization: authorization, cookie: cookie, key: callerKey("", authorization, cookie)}
}

// datasource is a Grafana datasource as returned by GET /graph/api/datasources/name/{name}.
type datasource struct {
	UID  string `json:"uid"`
	Type string `json:"type"`
}

// metricSample is one element of a Prometheus instant-vector result.
type metricSample struct {
	Labels map[string]string
	Value  float64
}

// lenientFloat decodes a JSON number or a numeric string: qan-api2 (grpc-gateway
// with protojson) encodes NaN and infinite float values as the strings "NaN",
// "Infinity" and "-Infinity" - live-observed in sparkline fields on 3.8.1 -
// which the generated response types reject for float32 fields.
type lenientFloat float64

// UnmarshalJSON implements json.Unmarshaler.
func (f *lenientFloat) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		err := json.Unmarshal(b, &s)
		if err != nil {
			return err
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return fmt.Errorf("lenientFloat: %w", err)
		}
		*f = lenientFloat(v)
		return nil
	}
	var v float64
	err := json.Unmarshal(b, &v)
	if err != nil {
		return err
	}
	*f = lenientFloat(v)
	return nil
}

// finite returns the value, or 0 for NaN and infinities.
func finite(f lenientFloat) float64 {
	v := nullable(float64(f))
	if v == nil {
		return 0
	}
	return *v
}

// nullable returns a pointer to the value, or nil for NaN and infinities.
func nullable(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// metricStats is the per-metric statistics block of QAN responses
// (Stat in qan.v1 profile.proto, MetricValues in qan.v1 object_details.proto).
type metricStats struct {
	Sum       lenientFloat `json:"sum"`
	Avg       lenientFloat `json:"avg"`
	SumPerSec lenientFloat `json:"sum_per_sec"`
}

// qanReportRow is one row of POST /v1/qan/metrics:getReport.
type qanReportRow struct {
	Dimension   string       `json:"dimension"`
	Fingerprint string       `json:"fingerprint"`
	NumQueries  lenientFloat `json:"num_queries"`
	Load        lenientFloat `json:"load"`
	Metrics     map[string]struct {
		Stats *metricStats `json:"stats"`
	} `json:"metrics"`
}

// qanReport is the response of POST /v1/qan/metrics:getReport, without sparklines.
type qanReport struct {
	TotalRows int64          `json:"total_rows"`
	Rows      []qanReportRow `json:"rows"`
}

// queryMetadata is the metadata block of POST /v1/qan:getMetrics.
type queryMetadata struct {
	ServiceName string `json:"service_name"`
	Database    string `json:"database"`
	Schema      string `json:"schema"`
	ServiceType string `json:"service_type"`
}

// queryMetrics is the response of POST /v1/qan:getMetrics, without sparklines.
type queryMetrics struct {
	Metrics     map[string]metricStats `json:"metrics"`
	Fingerprint string                 `json:"fingerprint"`
	Metadata    *queryMetadata         `json:"metadata"`
}

// The statuses of an advisorInsight that pmm_problems reads.
const (
	insightOK     = "ADVISOR_CHECK_RESULT_STATUS_OK"
	insightFailed = "ADVISOR_CHECK_RESULT_STATUS_FAILED"
)

// insightsRequest asks for a page, counted from 0, of the Advisor results with the status that were recorded until To. A
// fixed To keeps the pages apart while new results arrive. An empty ServiceID means every service.
type insightsRequest struct {
	Status    string
	ServiceID string
	To        time.Time
	Page      int
}

// advisorInsight is one result of an Advisor check of GET /v1/advisors/insights.
type advisorInsight struct {
	CheckName   string    `json:"check_name"`
	Status      string    `json:"status"`
	Summary     string    `json:"summary"`
	ServiceID   string    `json:"service_id"`
	ServiceName string    `json:"service_name"`
	NodeName    string    `json:"node_name"`
	Severity    string    `json:"severity"`
	CheckedAt   time.Time `json:"checked_at"`
}

// alertTemplate is one alert template of GET /v1/alerting/templates.
type alertTemplate struct {
	Name        string               `json:"name"`
	Summary     string               `json:"summary"`
	Expr        string               `json:"expr"`
	Severity    string               `json:"severity"`
	Source      string               `json:"source"`
	Condition   string               `json:"condition"`
	Params      []templateParam      `json:"params"`
	Queries     []templateQuery      `json:"queries"`
	Expressions []templateExpression `json:"expressions"`
}

// templateParam is a parameter of an alert template, with the default of its one value that is set.
type templateParam struct {
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Float *struct {
		Default *float64 `json:"default"`
	} `json:"float"`
	Bool *struct {
		Default *bool `json:"default"`
	} `json:"bool"`
	String *struct {
		Default *string `json:"default"`
	} `json:"string"`
}

// templateQuery is one query of an alert template with several steps.
type templateQuery struct {
	RefID      string `json:"ref_id"`
	Expr       string `json:"expr"`
	Datasource string `json:"datasource"`
}

// templateExpression is one server-side expression of an alert template with several steps.
type templateExpression struct {
	RefID      string `json:"ref_id"`
	Type       string `json:"type"`
	Expression string `json:"expression"`
}

// clientConnections is one client of POST /v1/actions:getClientConnections, whose numbers are JSON strings.
type clientConnections struct {
	User               string `json:"user"`
	Host               string `json:"host"`
	Program            string `json:"program"`
	Connections        int64  `json:"connections,string"`
	Idle               int64  `json:"idle,string"`
	IdleInTransaction  int64  `json:"idle_in_transaction,string"`
	LongestIdleSeconds int64  `json:"longest_idle_seconds,string"`
	TotalConnections   int64  `json:"total_connections,string"`
}

// grafanaAlert is one firing, recovering or pending alert of a rule that Grafana's rules API returned to the caller.
type grafanaAlert struct {
	RuleUID     string
	Labels      map[string]string
	Annotations map[string]string
	// Pending is true for an alert whose rule waits out its pending period, false for a firing one.
	Pending bool
	// Recovering is true for an alert whose condition cleared but whose rule keeps it firing for its keep-firing-for period.
	Recovering bool
	StartsAt   time.Time
	Silenced   bool
	// SilencedUntil is the latest end of the silences that mute the alert; nil when it is not silenced or no end is known.
	SilencedUntil *time.Time

	// labelKey is labelSetKey of Labels, set before the alerts are sorted so that each key is built once.
	labelKey string
}

// amAlertStatus is the status of an alert of Grafana's Alertmanager.
type amAlertStatus struct {
	SilencedBy []string `json:"silencedBy"`
}

// amAlert is an alert of Grafana's Alertmanager API (/api/v2/alerts), as far as the silence join reads it.
type amAlert struct {
	Labels map[string]string `json:"labels"`
	Status amAlertStatus     `json:"status"`
}

// amSilence is a silence of Grafana's Alertmanager API (/api/v2/silences), as far as the silence join reads it.
type amSilence struct {
	ID     string    `json:"id"`
	EndsAt time.Time `json:"endsAt"`
}

// pmmAPI is the subset of PMM's public REST API the tools depend on. Every
// method goes through the nginx loopback with the caller's credentials.
//
//nolint:interfacebloat // one method per backing PMM endpoint, by design
type pmmAPI interface {
	Version(ctx context.Context, auth callerAuth) (*server_service.VersionOKBody, error)
	GetReport(ctx context.Context, auth callerAuth, body qan_service.GetReportBody) (*qanReport, error)
	GetMetrics(ctx context.Context, auth callerAuth, body qan_service.GetMetricsBody) (*queryMetrics, error)
	GetQueryExample(ctx context.Context, auth callerAuth, body qan_service.GetQueryExampleBody) (*qan_service.GetQueryExampleOKBody, error)
	GetQueryPlan(ctx context.Context, auth callerAuth, queryID, serviceID string) (*qan_service.GetQueryPlanOKBody, error)
	QANServiceTypes(ctx context.Context, auth callerAuth, from, to time.Time) ([]string, error)
	StartServiceAction(ctx context.Context, auth callerAuth, body actions_service.StartServiceActionBody) (*actions_service.StartServiceActionOKBody, error)
	GetAction(ctx context.Context, auth callerAuth, actionID string) (*actions_service.GetActionOKBody, error)
	CancelAction(ctx context.Context, auth callerAuth, actionID string) error
	GetClientConnections(ctx context.Context, auth callerAuth, serviceID string) ([]clientConnections, error)
	GetDatasourceByName(ctx context.Context, auth callerAuth, name string) (*datasource, error)
	QueryInstant(ctx context.Context, auth callerAuth, uid string, r promRequest) ([]metricSample, error)
	QueryRange(ctx context.Context, auth callerAuth, uid string, r promRequest) ([]metricSeries, error)
	LabelValues(ctx context.Context, auth callerAuth, uid, label string, match []string, start, end time.Time, limit int) ([]string, error)
	Labels(ctx context.Context, auth callerAuth, uid string, match []string, start, end time.Time, limit int) ([]string, error)
	Series(ctx context.Context, auth callerAuth, uid string, match []string, start, end time.Time, limit int) ([]map[string]string, error)
	Alerts(ctx context.Context, auth callerAuth) ([]grafanaAlert, error)
	SilencedAlerts(ctx context.Context, auth callerAuth) ([]amAlert, error)
	Silences(ctx context.Context, auth callerAuth) ([]amSilence, error)
	AccessControlEnabled(ctx context.Context, auth callerAuth) (bool, error)
	Insights(ctx context.Context, auth callerAuth, r insightsRequest) ([]advisorInsight, bool, error)
	AlertTemplates(ctx context.Context, auth callerAuth) ([]alertTemplate, error)
}

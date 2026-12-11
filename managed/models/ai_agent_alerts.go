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

package models

import (
	"database/sql"
	"time"

	"github.com/pkg/errors" //nolint:depguard
	"gopkg.in/reform.v1"
)

// AI agent alert states.
const (
	AIAlertFiring   = "firing"
	AIAlertResolved = "resolved"
)

// AIAgentAlert is an alert PMM raised about an AI agent.
type AIAgentAlert struct {
	ID             int64
	Rule           string
	Severity       string
	Agent          string
	Title          string
	Detail         string
	State          string
	StartedAt      time.Time
	ResolvedAt     *time.Time
	AcknowledgedBy string
	AcknowledgedAt *time.Time
}

const aiAlertColumns = `id, rule, severity, agent, title, detail, state, started_at, resolved_at, acknowledged_by, acknowledged_at`

func scanAIAlert(row interface{ Scan(...any) error }) (*AIAgentAlert, error) {
	var a AIAgentAlert
	var resolved, acked sql.NullTime
	err := row.Scan(&a.ID, &a.Rule, &a.Severity, &a.Agent, &a.Title, &a.Detail, &a.State, &a.StartedAt, &resolved,
		&a.AcknowledgedBy, &acked)
	if err != nil {
		return nil, err
	}
	if resolved.Valid {
		t := resolved.Time
		a.ResolvedAt = &t
	}
	if acked.Valid {
		t := acked.Time
		a.AcknowledgedAt = &t
	}
	return &a, nil
}

// ListAIAgentAlerts returns the newest alerts, only firing ones when firingOnly is set.
func ListAIAgentAlerts(q reform.DBTX, firingOnly bool, limit int) ([]*AIAgentAlert, error) {
	rows, err := q.Query(`SELECT `+aiAlertColumns+` FROM ai_agent_alerts WHERE (NOT $1 OR state = 'firing')
		ORDER BY started_at DESC, id DESC LIMIT $2`, firingOnly, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_alerts")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentAlert
	for rows.Next() {
		a, err := scanAIAlert(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, a)
	}
	return res, rows.Err()
}

// HasAIAgentAlert reports whether the rule ever raised an alert for the agent.
func HasAIAgentAlert(q reform.DBTX, rule, agent string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM ai_agent_alerts WHERE rule = $1 AND agent = $2`, rule, agent).Scan(&n)
	return n > 0, errors.Wrap(err, "failed to count ai_agent_alerts")
}

// FindAIAgentAlert returns the alert, or nil when there is none.
func FindAIAgentAlert(q reform.DBTX, id int64) (*AIAgentAlert, error) {
	a, err := scanAIAlert(q.QueryRow(`SELECT `+aiAlertColumns+` FROM ai_agent_alerts WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return a, errors.Wrap(err, "failed to get ai_agent_alerts")
}

// CreateAIAgentAlert stores a new firing alert and sets its ID.
func CreateAIAgentAlert(q reform.DBTX, a *AIAgentAlert) error {
	if a.StartedAt.IsZero() {
		a.StartedAt = time.Now()
	}
	a.State = AIAlertFiring
	err := q.QueryRow(`INSERT INTO ai_agent_alerts (rule, severity, agent, title, detail, state, started_at, acknowledged_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, '') RETURNING id`, a.Rule, a.Severity, a.Agent, a.Title, a.Detail, a.State,
		a.StartedAt).Scan(&a.ID)
	return errors.Wrap(err, "failed to create ai_agent_alerts")
}

// UpdateAIAgentAlert refreshes what a firing alert says.
func UpdateAIAgentAlert(q reform.DBTX, id int64, severity, title, detail string) error {
	_, err := q.Exec(`UPDATE ai_agent_alerts SET severity = $2, title = $3, detail = $4 WHERE id = $1`, id, severity, title, detail)
	return errors.Wrap(err, "failed to update ai_agent_alerts")
}

// ResolveAIAgentAlert marks a firing alert resolved.
func ResolveAIAgentAlert(q reform.DBTX, id int64, at time.Time) error {
	_, err := q.Exec(`UPDATE ai_agent_alerts SET state = 'resolved', resolved_at = $2 WHERE id = $1 AND state = 'firing'`, id, at)
	return errors.Wrap(err, "failed to resolve ai_agent_alerts")
}

// AckAIAgentAlert records who acknowledged an alert.
func AckAIAgentAlert(q reform.DBTX, id int64, by string) error {
	_, err := q.Exec(`UPDATE ai_agent_alerts SET acknowledged_by = $2, acknowledged_at = NOW() WHERE id = $1`, id, by)
	return errors.Wrap(err, "failed to acknowledge ai_agent_alerts")
}

// AIMaskingRule replaces what a regular expression matches in stored prompt and response content.
type AIMaskingRule struct {
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
	Enabled     bool   `json:"enabled"`
}

// AIContentPolicy says whether the OTEL collector keeps GenAI prompt and response content, and how it masks it.
type AIContentPolicy struct {
	StoreContent bool            `json:"store_content"`
	MaskingRules []AIMaskingRule `json:"masking_rules"`
}

// AIContentPolicySetting is the ai_agent_settings key of the content policy.
const AIContentPolicySetting = "content"

// DefaultAIMaskingRules are the masking rules of a fresh install; patterns use RE2 syntax, as the collector does.
func DefaultAIMaskingRules() []AIMaskingRule {
	return []AIMaskingRule{
		{Name: "email", Pattern: `[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`, Replacement: "<email>", Enabled: true},
		{Name: "card number", Pattern: `\b(?:\d[ -]?){12,18}\d\b`, Replacement: "<card>", Enabled: true},
		{Name: "IBAN", Pattern: `\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,4})?\b`, Replacement: "<iban>", Enabled: true},
		{Name: "phone", Pattern: `\+?\d{1,3}[ .-]?\(?\d{2,4}\)?[ .-]?\d{3,4}[ .-]?\d{3,4}`, Replacement: "<phone>", Enabled: true},
	}
}

// GetAIContentPolicy returns the stored content policy, or the default one: content off, default masking rules.
func GetAIContentPolicy(q reform.DBTX) (AIContentPolicy, error) {
	p := AIContentPolicy{MaskingRules: DefaultAIMaskingRules()}
	_, err := GetAIAgentSetting(q, AIContentPolicySetting, &p)
	if p.MaskingRules == nil {
		p.MaskingRules = []AIMaskingRule{}
	}
	return p, err
}

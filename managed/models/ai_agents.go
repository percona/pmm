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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/pkg/errors" //nolint:depguard
	"gopkg.in/reform.v1"
)

// AIAgentInfo is what PMM knows about a governed AI agent besides its state.
type AIAgentInfo struct {
	Description string `json:"description,omitempty"`
	Harness     string `json:"harness,omitempty"`
	Model       string `json:"model,omitempty"`
	// DBRole is the database role the agent's SQL runs as; blocking the agent disables it.
	DBRole string `json:"db_role,omitempty"`
	// Depends lists what the agent calls ("model:x", "db:shop", "mcp:app_db", "vector:docs"); the RCA follows it.
	Depends   []string `json:"depends,omitempty"`
	RPMLimit  int      `json:"rpm_limit,omitempty"`
	Team      string   `json:"team,omitempty"`
	Repo      string   `json:"repo,omitempty"`
	Databases []string `json:"databases,omitempty"`
	// MCPGrants maps an MCP server on the gateway to the tools the agent's key may call there.
	MCPGrants map[string][]string `json:"mcp_grants,omitempty"`
}

// AIAgent is a governed AI agent.
type AIAgent struct {
	Name          string
	Info          AIAgentInfo
	LLMKey        string
	Blocked       bool
	MaxBudget     float64
	Permissions   []string
	PromptVersion string
	BurstUntil    *time.Time
	CreatedAt     time.Time
}

// AIAgentApproval is a tool call that waits for, or got, a human decision.
type AIAgentApproval struct {
	ID        int64
	Agent     string
	Tool      string
	Args      map[string]any
	Status    string
	CreatedAt time.Time
	DecidedAt *time.Time
	Result    string
	// ActingFor is the end user the agent made the call for, when it said so.
	ActingFor string
	DecidedBy string
}

// AIAgentAudit is one entry of the governance audit log.
type AIAgentAudit struct {
	TS     time.Time
	Actor  string
	Agent  string
	Action string
	Tool   string
	Result string
	Detail string
}

// AIAgentPlatform is an agent platform whose Workload Authorization Grants PMM accepts.
type AIAgentPlatform struct {
	Issuer         string
	Name           string
	JWKSURI        string
	RequiredClaims map[string]any
}

// AIAgentIdentity is a workload identity seen in a grant, and what an admin decided about it.
type AIAgentIdentity struct {
	ID        int64
	Iss       string
	Sub       string
	Nickname  string
	Agent     string
	Status    string
	FirstSeen time.Time
	LastSeen  time.Time
	Seen      int64
}

// Approval and identity states.
const (
	AIApprovalPending  = "pending"
	AIApprovalApproved = "approved"
	AIApprovalRejected = "rejected"
	AIApprovalExecuted = "executed"
	AIApprovalFailed   = "failed"

	AIIdentityDiscovered = "discovered"
	AIIdentityAdopted    = "adopted"
	AIIdentityRejected   = "rejected"
)

const aiAgentColumns = `name, info, llm_key, blocked, max_budget, permissions, prompt_version, burst_until, created_at`

func llmKeyHash(key string) string {
	if key == "" {
		return ""
	}
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func scanAIAgent(row interface{ Scan(...any) error }) (*AIAgent, error) {
	var a AIAgent
	var info, perms []byte
	var key sql.NullString
	var burst sql.NullTime
	if err := row.Scan(&a.Name, &info, &key, &a.Blocked, &a.MaxBudget, &perms, &a.PromptVersion, &burst, &a.CreatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(info, &a.Info); err != nil {
		return nil, errors.Wrap(err, "ai_agents.info")
	}
	if err := json.Unmarshal(perms, &a.Permissions); err != nil {
		return nil, errors.Wrap(err, "ai_agents.permissions")
	}
	a.LLMKey = decryptField("ai_agents.llm_key", key.String)
	if burst.Valid {
		t := burst.Time
		a.BurstUntil = &t
	}
	return &a, nil
}

// ListAIAgents returns all governed AI agents by name.
func ListAIAgents(q reform.DBTX) ([]*AIAgent, error) {
	rows, err := q.Query(`SELECT ` + aiAgentColumns + ` FROM ai_agents ORDER BY name`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agents")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgent
	for rows.Next() {
		a, err := scanAIAgent(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, a)
	}
	return res, rows.Err()
}

// FindAIAgent returns the agent, or nil when there is none.
func FindAIAgent(q reform.DBTX, name string) (*AIAgent, error) {
	a, err := scanAIAgent(q.QueryRow(`SELECT `+aiAgentColumns+` FROM ai_agents WHERE name = $1`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return a, errors.Wrap(err, "failed to get ai_agents")
}

// FindAIAgentByLLMKey maps a gateway key back to the agent PMM issued it to.
func FindAIAgentByLLMKey(q reform.DBTX, key string) (*AIAgent, error) {
	if key == "" {
		return nil, nil //nolint:nilnil
	}
	a, err := scanAIAgent(q.QueryRow(`SELECT `+aiAgentColumns+` FROM ai_agents WHERE llm_key_hash = $1`, llmKeyHash(key)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return a, errors.Wrap(err, "failed to get ai_agents by key")
}

// CreateAIAgent adds an agent; it fails when the name is taken.
func CreateAIAgent(q reform.DBTX, a *AIAgent) error {
	info, err := json.Marshal(a.Info)
	if err != nil {
		return err
	}
	perms, err := json.Marshal(nonNil(a.Permissions))
	if err != nil {
		return err
	}
	if a.PromptVersion == "" {
		a.PromptVersion = "v1"
	}
	_, err = q.Exec(`INSERT INTO ai_agents (name, info, blocked, max_budget, permissions, prompt_version, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())`, a.Name, info, a.Blocked, a.MaxBudget, perms, a.PromptVersion)
	return errors.Wrap(err, "failed to create ai_agents")
}

// DeleteAIAgent removes an agent.
func DeleteAIAgent(q reform.DBTX, name string) error {
	_, err := q.Exec(`DELETE FROM ai_agents WHERE name = $1`, name)
	return errors.Wrap(err, "failed to delete ai_agents")
}

// SetAIAgentLLMKey stores the agent's gateway key (encrypted), or clears it.
func SetAIAgentLLMKey(q reform.DBTX, name, key string) error {
	enc, err := encryptSecret("ai_agents.llm_key", key)
	if err != nil {
		return err
	}
	_, err = q.Exec(`UPDATE ai_agents SET llm_key = NULLIF($2, ''), llm_key_hash = NULLIF($3, '') WHERE name = $1`,
		name, enc, llmKeyHash(key))
	return errors.Wrap(err, "failed to set ai_agents.llm_key")
}

// UpdateAIAgentParams lists the fields to change; nil leaves a field as it is.
type UpdateAIAgentParams struct {
	Blocked       *bool
	MaxBudget     *float64
	Permissions   []string
	PromptVersion *string
	BurstUntil    *time.Time
	Info          *AIAgentInfo
}

// UpdateAIAgent changes the given fields of an agent.
func UpdateAIAgent(q reform.DBTX, name string, p UpdateAIAgentParams) error {
	a, err := FindAIAgent(q, name)
	if err != nil {
		return err
	}
	if a == nil {
		return errors.Errorf("no AI agent %q", name)
	}
	if p.Blocked != nil {
		a.Blocked = *p.Blocked
	}
	if p.MaxBudget != nil {
		a.MaxBudget = *p.MaxBudget
	}
	if p.Permissions != nil {
		a.Permissions = p.Permissions
	}
	if p.PromptVersion != nil {
		a.PromptVersion = *p.PromptVersion
	}
	if p.BurstUntil != nil {
		a.BurstUntil = p.BurstUntil
	}
	if p.Info != nil {
		a.Info = *p.Info
	}
	info, err := json.Marshal(a.Info)
	if err != nil {
		return err
	}
	perms, err := json.Marshal(nonNil(a.Permissions))
	if err != nil {
		return err
	}
	_, err = q.Exec(`UPDATE ai_agents SET info = $2, blocked = $3, max_budget = $4, permissions = $5, prompt_version = $6,
		burst_until = $7 WHERE name = $1`, name, info, a.Blocked, a.MaxBudget, perms, a.PromptVersion, a.BurstUntil)
	return errors.Wrap(err, "failed to update ai_agents")
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// CreateAIAgentApproval records a tool call that needs a human decision; the same pending or done call is reused.
func CreateAIAgentApproval(q reform.DBTX, agent, tool string, args map[string]any, actingFor string) (int64, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return 0, err
	}
	var id int64
	err = q.QueryRow(`SELECT id FROM ai_agent_approvals WHERE agent = $1 AND tool = $2 AND args = $3::jsonb
		AND status IN ('pending', 'approved', 'executed') ORDER BY id DESC LIMIT 1`, agent, tool, b).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, errors.Wrap(err, "failed to find ai_agent_approvals")
	}
	err = q.QueryRow(`INSERT INTO ai_agent_approvals (agent, tool, args, status, created_at, result, acting_for, decided_by)
		VALUES ($1, $2, $3, 'pending', NOW(), '', $4, '') RETURNING id`, agent, tool, b, actingFor).Scan(&id)
	return id, errors.Wrap(err, "failed to create ai_agent_approvals")
}

func scanAIApproval(row interface{ Scan(...any) error }) (*AIAgentApproval, error) {
	var a AIAgentApproval
	var args []byte
	var decided sql.NullTime
	if err := row.Scan(&a.ID, &a.Agent, &a.Tool, &args, &a.Status, &a.CreatedAt, &decided, &a.Result, &a.ActingFor, &a.DecidedBy); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(args, &a.Args); err != nil {
		return nil, errors.Wrap(err, "ai_agent_approvals.args")
	}
	if decided.Valid {
		t := decided.Time
		a.DecidedAt = &t
	}
	return &a, nil
}

const aiApprovalColumns = `id, agent, tool, args, status, created_at, decided_at, result, acting_for, decided_by`

// ListAIAgentApprovals returns the newest approvals, optionally of one status.
func ListAIAgentApprovals(q reform.DBTX, status string, limit int) ([]*AIAgentApproval, error) {
	rows, err := q.Query(`SELECT `+aiApprovalColumns+` FROM ai_agent_approvals WHERE ($1 = '' OR status = $1)
		ORDER BY id DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_approvals")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentApproval
	for rows.Next() {
		a, err := scanAIApproval(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, a)
	}
	return res, rows.Err()
}

// FindAIAgentApproval returns the approval, or nil when there is none.
func FindAIAgentApproval(q reform.DBTX, id int64) (*AIAgentApproval, error) {
	a, err := scanAIApproval(q.QueryRow(`SELECT `+aiApprovalColumns+` FROM ai_agent_approvals WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return a, errors.Wrap(err, "failed to get ai_agent_approvals")
}

// SetAIAgentApproval changes an approval's status; a non-empty decidedBy stamps the decision and who made it, and an
// empty result keeps the old one.
func SetAIAgentApproval(q reform.DBTX, id int64, status, result, decidedBy string) error {
	_, err := q.Exec(`UPDATE ai_agent_approvals SET status = $2, result = COALESCE(NULLIF($3, ''), result),
		decided_at = CASE WHEN $4 != '' THEN NOW() ELSE decided_at END, decided_by = COALESCE(NULLIF($4, ''), decided_by)
		WHERE id = $1`, id, status, result, decidedBy)
	return errors.Wrap(err, "failed to update ai_agent_approvals")
}

// PendingAIAgentApprovals counts pending approvals per agent.
func PendingAIAgentApprovals(q reform.DBTX) (map[string]int, error) {
	rows, err := q.Query(`SELECT agent, count(*) FROM ai_agent_approvals WHERE status = 'pending' GROUP BY agent`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to count ai_agent_approvals")
	}
	defer rows.Close() //nolint:errcheck
	res := make(map[string]int)
	for rows.Next() {
		var agent string
		var n int
		if err := rows.Scan(&agent, &n); err != nil {
			return nil, err
		}
		res[agent] = n
	}
	return res, rows.Err()
}

// InsertAIAgentAudit appends to the audit log.
func InsertAIAgentAudit(q reform.DBTX, e *AIAgentAudit) error {
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	_, err := q.Exec(`INSERT INTO ai_agent_audit (ts, actor, agent, action, tool, result, detail) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		e.TS, e.Actor, e.Agent, e.Action, e.Tool, e.Result, e.Detail)
	return errors.Wrap(err, "failed to insert ai_agent_audit")
}

// ListAIAgentAudit returns the newest audit entries; with from/to set, only entries in that window, oldest first.
func ListAIAgentAudit(q reform.DBTX, limit int, from, to time.Time) ([]*AIAgentAudit, error) {
	query := `SELECT ts, actor, agent, action, tool, result, detail FROM ai_agent_audit ORDER BY ts DESC LIMIT $1`
	args := []any{limit}
	if !from.IsZero() {
		query = `SELECT ts, actor, agent, action, tool, result, detail FROM ai_agent_audit WHERE ts >= $2 AND ts < $3
			ORDER BY ts LIMIT $1`
		args = append(args, from, to)
	}
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_audit")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentAudit
	for rows.Next() {
		var e AIAgentAudit
		if err := rows.Scan(&e.TS, &e.Actor, &e.Agent, &e.Action, &e.Tool, &e.Result, &e.Detail); err != nil {
			return nil, err
		}
		res = append(res, &e)
	}
	return res, rows.Err()
}

// GetAIAgentSetting reads a governance setting into v; it reports false when the setting is not set.
func GetAIAgentSetting(q reform.DBTX, key string, v any) (bool, error) {
	var b []byte
	err := q.QueryRow(`SELECT value FROM ai_agent_settings WHERE key = $1`, key).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.Wrap(err, "failed to get ai_agent_settings")
	}
	return true, errors.Wrap(json.Unmarshal(b, v), "ai_agent_settings.value")
}

// SetAIAgentSetting stores a governance setting.
func SetAIAgentSetting(q reform.DBTX, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO ai_agent_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, b)
	return errors.Wrap(err, "failed to set ai_agent_settings")
}

// EncryptAIAgentSecret and DecryptAIAgentSecret protect a secret kept in a governance setting.
func EncryptAIAgentSecret(name, value string) (string, error) {
	return encryptSecret("ai_agent_settings."+name, value)
}

// DecryptAIAgentSecret is the reverse of EncryptAIAgentSecret; an unreadable secret reads as "".
func DecryptAIAgentSecret(name, stored string) string {
	return decryptField("ai_agent_settings."+name, stored)
}

// InsertAIAgentApproval stores an approval as it is, for imports.
func InsertAIAgentApproval(q reform.DBTX, a *AIAgentApproval) error {
	args, err := json.Marshal(a.Args)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO ai_agent_approvals (agent, tool, args, status, created_at, decided_at, result, acting_for, decided_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, a.Agent, a.Tool, args, a.Status, a.CreatedAt, a.DecidedAt, a.Result,
		a.ActingFor, a.DecidedBy)
	return errors.Wrap(err, "failed to insert ai_agent_approvals")
}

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

// AIAgentMember is a person who works through a shared agent, such as a developer in the agent's coding sessions,
// with a gateway key of their own so PMM can block them without blocking the agent.
type AIAgentMember struct {
	Agent     string
	Email     string
	LLMKey    string
	Blocked   bool
	ChangedBy string
	ChangedAt *time.Time
	CreatedAt time.Time
}

const aiAgentMemberColumns = `agent, email, llm_key, blocked, changed_by, changed_at, created_at`

func scanAIAgentMember(row interface{ Scan(...any) error }) (*AIAgentMember, error) {
	var m AIAgentMember
	var key sql.NullString
	var changed sql.NullTime
	if err := row.Scan(&m.Agent, &m.Email, &key, &m.Blocked, &m.ChangedBy, &changed, &m.CreatedAt); err != nil {
		return nil, err
	}
	m.LLMKey = decryptField("ai_agent_members.llm_key", key.String)
	if changed.Valid {
		t := changed.Time
		m.ChangedAt = &t
	}
	return &m, nil
}

// ListAIAgentMembers returns the people of an agent by e-mail.
func ListAIAgentMembers(q reform.DBTX, agent string) ([]*AIAgentMember, error) {
	rows, err := q.Query(`SELECT `+aiAgentMemberColumns+` FROM ai_agent_members WHERE agent = $1 ORDER BY email`, agent)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_members")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentMember
	for rows.Next() {
		m, err := scanAIAgentMember(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, m)
	}
	return res, rows.Err()
}

// FindAIAgentMember returns the person, or nil when the agent has no such person.
func FindAIAgentMember(q reform.DBTX, agent, email string) (*AIAgentMember, error) {
	m, err := scanAIAgentMember(q.QueryRow(`SELECT `+aiAgentMemberColumns+` FROM ai_agent_members WHERE agent = $1 AND email = $2`,
		agent, email))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return m, errors.Wrap(err, "failed to get ai_agent_members")
}

// EnsureAIAgentMember adds the person to the agent, unblocked, unless they are there already.
func EnsureAIAgentMember(q reform.DBTX, agent, email string) error {
	_, err := q.Exec(`INSERT INTO ai_agent_members (agent, email, blocked, changed_by, created_at)
		VALUES ($1, $2, FALSE, '', NOW()) ON CONFLICT (agent, email) DO NOTHING`, agent, email)
	return errors.Wrap(err, "failed to add ai_agent_members")
}

// SetAIAgentMemberBlocked blocks or unblocks the person, adding them first when PMM has only seen them in telemetry.
func SetAIAgentMemberBlocked(q reform.DBTX, agent, email string, blocked bool, by string) error {
	_, err := q.Exec(`INSERT INTO ai_agent_members (agent, email, blocked, changed_by, changed_at, created_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())
		ON CONFLICT (agent, email) DO UPDATE SET blocked = $3, changed_by = $4, changed_at = NOW()`, agent, email, blocked, by)
	return errors.Wrap(err, "failed to set ai_agent_members.blocked")
}

// SetAIAgentMemberLLMKey stores the person's gateway key (encrypted).
func SetAIAgentMemberLLMKey(q reform.DBTX, agent, email, key string) error {
	enc, err := encryptSecret("ai_agent_members.llm_key", key)
	if err != nil {
		return err
	}
	_, err = q.Exec(`UPDATE ai_agent_members SET llm_key = NULLIF($3, '') WHERE agent = $1 AND email = $2`, agent, email, enc)
	return errors.Wrap(err, "failed to set ai_agent_members.llm_key")
}

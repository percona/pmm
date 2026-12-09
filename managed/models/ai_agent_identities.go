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
	"encoding/json"
	"time"

	"github.com/pkg/errors" //nolint:depguard
	"gopkg.in/reform.v1"
)

// ListAIAgentPlatforms returns the agent platforms PMM trusts, by issuer.
func ListAIAgentPlatforms(q reform.DBTX) ([]*AIAgentPlatform, error) {
	rows, err := q.Query(`SELECT issuer, name, jwks_uri, required_claims FROM ai_agent_platforms ORDER BY issuer`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_platforms")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentPlatform
	for rows.Next() {
		var p AIAgentPlatform
		var claims []byte
		err := rows.Scan(&p.Issuer, &p.Name, &p.JWKSURI, &claims)
		if err != nil {
			return nil, err
		}
		err = json.Unmarshal(claims, &p.RequiredClaims)
		if err != nil {
			return nil, errors.Wrap(err, "ai_agent_platforms.required_claims")
		}
		res = append(res, &p)
	}
	return res, rows.Err()
}

// UpsertAIAgentPlatform adds a platform or replaces the one with the same issuer.
func UpsertAIAgentPlatform(q reform.DBTX, p *AIAgentPlatform) error {
	claims := p.RequiredClaims
	if claims == nil {
		claims = map[string]any{}
	}
	b, err := json.Marshal(claims)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO ai_agent_platforms (issuer, name, jwks_uri, required_claims) VALUES ($1, $2, $3, $4)
		ON CONFLICT (issuer) DO UPDATE SET name = EXCLUDED.name, jwks_uri = EXCLUDED.jwks_uri,
		required_claims = EXCLUDED.required_claims`, p.Issuer, p.Name, p.JWKSURI, b)
	return errors.Wrap(err, "failed to upsert ai_agent_platforms")
}

const aiIdentityColumns = `id, iss, sub, nickname, agent, status, first_seen, last_seen, seen`

func scanAIIdentity(row interface{ Scan(...any) error }) (*AIAgentIdentity, error) {
	var i AIAgentIdentity
	err := row.Scan(&i.ID, &i.Iss, &i.Sub, &i.Nickname, &i.Agent, &i.Status, &i.FirstSeen, &i.LastSeen, &i.Seen)
	if err != nil {
		return nil, err
	}
	return &i, nil
}

func findAIIdentity(q reform.DBTX, where string, args ...any) (*AIAgentIdentity, error) {
	i, err := scanAIIdentity(q.QueryRow(`SELECT `+aiIdentityColumns+` FROM ai_agent_identities WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return i, errors.Wrap(err, "failed to get ai_agent_identities")
}

// FindAIAgentIdentity returns the identity of iss and sub, or nil when there is none.
func FindAIAgentIdentity(q reform.DBTX, iss, sub string) (*AIAgentIdentity, error) {
	return findAIIdentity(q, `iss = $1 AND sub = $2`, iss, sub)
}

// SeeAIAgentIdentity records a sighting of iss and sub: a new identity is discovered, a known one counts one more.
func SeeAIAgentIdentity(q reform.DBTX, iss, sub, nickname string, ts time.Time) (*AIAgentIdentity, error) {
	ts = ts.UTC()
	i, err := scanAIIdentity(q.QueryRow(`INSERT INTO ai_agent_identities
		(iss, sub, nickname, agent, status, first_seen, last_seen, seen) VALUES ($1, $2, $3, '', $4, $5, $5, 1)
		ON CONFLICT (iss, sub) DO UPDATE SET last_seen = EXCLUDED.last_seen, seen = ai_agent_identities.seen + 1,
		nickname = EXCLUDED.nickname
		RETURNING `+aiIdentityColumns, iss, sub, nickname, AIIdentityDiscovered, ts))
	return i, errors.Wrap(err, "failed to upsert ai_agent_identities")
}

// ListAIAgentIdentities returns identities waiting for a decision first, then the most recently seen.
func ListAIAgentIdentities(q reform.DBTX) ([]*AIAgentIdentity, error) {
	rows, err := q.Query(`SELECT ` + aiIdentityColumns + ` FROM ai_agent_identities
		ORDER BY status = 'discovered' DESC, last_seen DESC`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list ai_agent_identities")
	}
	defer rows.Close() //nolint:errcheck
	var res []*AIAgentIdentity
	for rows.Next() {
		i, err := scanAIIdentity(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, i)
	}
	return res, rows.Err()
}

// SetAIAgentIdentityStatus changes an identity's status, and its agent unless agent is empty;
// it returns nil when there is no such identity.
func SetAIAgentIdentityStatus(q reform.DBTX, id int64, status, agent string) (*AIAgentIdentity, error) {
	i, err := scanAIIdentity(q.QueryRow(`UPDATE ai_agent_identities SET status = $2, agent = COALESCE(NULLIF($3, ''), agent)
		WHERE id = $1 RETURNING `+aiIdentityColumns, id, status, agent))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	return i, errors.Wrap(err, "failed to update ai_agent_identities")
}

// FindAdoptedAIAgentIdentity returns the most recently seen identity adopted as the agent, or nil when there is none.
func FindAdoptedAIAgentIdentity(q reform.DBTX, agent string) (*AIAgentIdentity, error) {
	return findAIIdentity(q, `agent = $1 AND status = $2 ORDER BY last_seen DESC LIMIT 1`, agent, AIIdentityAdopted)
}

// UseAIAgentJTI records a grant's jti until exp; it reports false when the issuer already used that jti.
func UseAIAgentJTI(q reform.DBTX, iss, jti string, exp time.Time) (bool, error) {
	res, err := q.Exec(`INSERT INTO ai_agent_used_jti (iss, jti, exp) VALUES ($1, $2, $3) ON CONFLICT (iss, jti) DO NOTHING`,
		iss, jti, exp.UTC())
	if err != nil {
		return false, errors.Wrap(err, "failed to insert ai_agent_used_jti")
	}
	n, err := res.RowsAffected()
	return n == 1, errors.Wrap(err, "failed to insert ai_agent_used_jti")
}

// PurgeAIAgentJTIs forgets the jti of grants that expired before the given time.
func PurgeAIAgentJTIs(q reform.DBTX, before time.Time) error {
	_, err := q.Exec(`DELETE FROM ai_agent_used_jti WHERE exp < $1`, before.UTC())
	return errors.Wrap(err, "failed to purge ai_agent_used_jti")
}

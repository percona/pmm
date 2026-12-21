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
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/utils/clienttoken"
)

const (
	// ClientTokenPrefix marks a token as issued by pmm-managed rather than by Grafana.
	// AuthServer uses it to decide, with no round-trip, which credential store to consult.
	ClientTokenPrefix = clienttoken.Prefix

	// Entropy behind a token, in bytes; 256 random bits need no slow KDF, so plain SHA-256 hashes them.
	clientTokenBytes = 32
)

// ErrInvalidClientToken is returned when a token is malformed or matches no issued token.
var ErrInvalidClientToken = errors.New("invalid client token")

// IsClientToken reports whether a credential was issued by pmm-managed.
func IsClientToken(token string) bool {
	return strings.HasPrefix(token, ClientTokenPrefix)
}

// HashClientToken returns the stored form of a token.
func HashClientToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateClientToken issues a new token for a Node and returns it. The plaintext is returned
// only here; afterwards only its hash exists.
func CreateClientToken(q *reform.Querier, nodeID string) (*ClientToken, string, error) {
	if nodeID == "" {
		return nil, "", status.Error(codes.InvalidArgument, "Empty Node ID.")
	}

	buf := make([]byte, clientTokenBytes)
	_, err := rand.Read(buf)
	if err != nil {
		return nil, "", err
	}
	token := ClientTokenPrefix + hex.EncodeToString(buf)

	row := &ClientToken{
		TokenHash: HashClientToken(token),
		NodeID:    nodeID,
	}
	err = q.Insert(row)
	if err != nil {
		return nil, "", err
	}

	return row, token, nil
}

// FindNodeIDByClientToken resolves a token to the Node it was issued for.
func FindNodeIDByClientToken(q *reform.Querier, token string) (string, error) {
	if !IsClientToken(token) {
		return "", ErrInvalidClientToken
	}

	var row ClientToken
	err := q.FindOneTo(&row, "token_hash", HashClientToken(token))
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", ErrInvalidClientToken
		}
		return "", err
	}

	return row.NodeID, nil
}

// NodeHasClientToken reports whether a token was issued for the Node. A Node registered before PMM issued
// its own tokens has none: its pmm-agent authenticates with a token of a Grafana service account instead.
func NodeHasClientToken(q *reform.Querier, nodeID string) (bool, error) {
	count, err := q.Count(ClientTokenTable, "WHERE node_id = "+q.Placeholder(1), nodeID)
	if err != nil {
		return false, err
	}

	return count != 0, nil
}

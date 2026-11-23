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
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// CreateOmSecret is the only sanctioned writer of om_secrets. The payload column encrypts at
// rest through the OmSecretPayload codec, so a plaintext payload is never persisted.
func CreateOmSecret(q *reform.Querier, secret *OmSecret) error {
	if secret.ID == "" {
		secret.ID = uuid.New().String()
	}
	err := q.Insert(secret)
	if err != nil {
		return fmt.Errorf("failed to insert OM secret: %w", err)
	}
	return nil
}

// FindOmSecretByID returns one secret, payload decrypted, or ErrNotFound.
func FindOmSecretByID(q *reform.Querier, id string) (*OmSecret, error) {
	if id == "" {
		return nil, NewInvalidArgumentError("id shouldn't be empty")
	}
	secret := &OmSecret{ID: id}
	err := q.Reload(secret)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to select OM secret: %w", err)
	}
	return secret, nil
}

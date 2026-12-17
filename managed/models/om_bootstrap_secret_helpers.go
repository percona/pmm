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
	"time"

	"gopkg.in/reform.v1"
)

// CreateOmBootstrapSecret stores one bootstrap run's generated MongoDB user and keyFile, encrypted.
func CreateOmBootstrapSecret(q *reform.Querier, secret *OmBootstrapSecret) error {
	err := q.Insert(secret)
	if err != nil {
		return fmt.Errorf("failed to insert OM bootstrap secret: %w", err)
	}
	return nil
}

// ClearOmBootstrapAdminPassword blanks a run's stored administrator password.
func ClearOmBootstrapAdminPassword(q *reform.Querier, runID string) error {
	_, err := q.Exec("UPDATE om_bootstrap_secrets SET admin_password = '' WHERE run_id = $1 AND admin_password <> ''", runID)
	if err != nil {
		return fmt.Errorf("failed to clear OM bootstrap admin password: %w", err)
	}
	return nil
}

// DeleteOmBootstrapSecret removes a run's stored secret, if it has one.
func DeleteOmBootstrapSecret(q *reform.Querier, runID string) error {
	_, err := q.DeleteFrom(OmBootstrapSecretTable, "WHERE run_id = $1", runID)
	if err != nil {
		return fmt.Errorf("failed to delete OM bootstrap secret: %w", err)
	}
	return nil
}

// DeleteOmBootstrapSecretCreatedBefore removes a run's stored secret if it was created before the given time, and reports whether it did.
func DeleteOmBootstrapSecretCreatedBefore(q *reform.Querier, runID string, before time.Time) (bool, error) {
	deleted, err := q.DeleteFrom(OmBootstrapSecretTable, "WHERE run_id = $1 AND created_at < $2", runID, before)
	if err != nil {
		return false, fmt.Errorf("failed to delete OM bootstrap secret: %w", err)
	}
	return deleted > 0, nil
}

// FindOmBootstrapSecretRunIDs returns the ID of every run that has a stored secret, without decrypting any.
func FindOmBootstrapSecretRunIDs(q *reform.Querier) ([]string, error) {
	rows, err := q.Query("SELECT run_id FROM om_bootstrap_secrets ORDER BY run_id")
	if err != nil {
		return nil, fmt.Errorf("failed to select OM bootstrap secret run IDs: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var runIDs []string
	for rows.Next() {
		var runID string
		err = rows.Scan(&runID)
		if err != nil {
			return nil, fmt.Errorf("failed to scan OM bootstrap secret run ID: %w", err)
		}
		runIDs = append(runIDs, runID)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read OM bootstrap secret run IDs: %w", err)
	}
	return runIDs, nil
}

// FindOmBootstrapSecretByRunID returns one run's stored secret, decrypted, or ErrNotFound.
func FindOmBootstrapSecretByRunID(q *reform.Querier, runID string) (*OmBootstrapSecret, error) {
	if runID == "" {
		return nil, NewInvalidArgumentError("run_id shouldn't be empty")
	}
	secret := &OmBootstrapSecret{RunID: runID}
	err := q.Reload(secret)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to select OM bootstrap secret: %w", err)
	}
	return secret, nil
}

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

	"gopkg.in/reform.v1"
)

// CreateOmBootstrapRunConfig stores one bootstrap run's environment and cluster, as given at trigger time.
func CreateOmBootstrapRunConfig(q *reform.Querier, config *OmBootstrapRunConfig) error {
	err := q.Insert(config)
	if err != nil {
		return fmt.Errorf("failed to insert OM bootstrap run config: %w", err)
	}
	return nil
}

// FindOmBootstrapRunConfigByRunID returns one run's stored config, or ErrNotFound if the run has none.
func FindOmBootstrapRunConfigByRunID(q *reform.Querier, runID string) (*OmBootstrapRunConfig, error) {
	if runID == "" {
		return nil, NewInvalidArgumentError("run_id shouldn't be empty")
	}
	config := &OmBootstrapRunConfig{RunID: runID}
	err := q.Reload(config)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to select OM bootstrap run config: %w", err)
	}
	return config, nil
}

// StartOmBootstrapRunRegistration returns a run's config with the time the stepper first tried to register it.
func StartOmBootstrapRunRegistration(q *reform.Querier, runID string) (*OmBootstrapRunConfig, error) {
	config, err := FindOmBootstrapRunConfigByRunID(q, runID)
	if err == nil && config.RegistrationStartedAt != nil {
		return config, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return upsertOmBootstrapRunConfig(q, runID, func(config *OmBootstrapRunConfig) {
		if config.RegistrationStartedAt == nil {
			config.RegistrationStartedAt = new(Now())
		}
	})
}

// RecordOmBootstrapRunRegistrationCheck stores what one stepper tick could not register or see yet.
func RecordOmBootstrapRunRegistrationCheck(q *reform.Querier, runID string, registrationErrors OmRegistrationErrors) error {
	_, err := upsertOmBootstrapRunConfig(q, runID, func(config *OmBootstrapRunConfig) {
		config.RegistrationCheckedAt = new(Now())
		config.RegistrationErrors = registrationErrors
	})
	return err
}

// MarkOmBootstrapRunRegistered takes a bootstrap run out of the stepper's sweep.
func MarkOmBootstrapRunRegistered(q *reform.Querier, runID string, registrationErrors OmRegistrationErrors) error {
	_, err := upsertOmBootstrapRunConfig(q, runID, func(config *OmBootstrapRunConfig) {
		config.RegisteredAt = new(Now())
		config.RegistrationErrors = registrationErrors
	})
	return err
}

// upsertOmBootstrapRunConfig creates the row of a run triggered without environment or cluster.
func upsertOmBootstrapRunConfig(q *reform.Querier, runID string, update func(*OmBootstrapRunConfig)) (*OmBootstrapRunConfig, error) {
	config, err := FindOmBootstrapRunConfigByRunID(q, runID)
	if errors.Is(err, ErrNotFound) {
		config = &OmBootstrapRunConfig{RunID: runID}
		update(config)
		return config, CreateOmBootstrapRunConfig(q, config)
	}
	if err != nil {
		return nil, err
	}

	update(config)
	err = q.Update(config)
	if err != nil {
		return nil, fmt.Errorf("failed to update OM bootstrap run config: %w", err)
	}
	return config, nil
}

// FindRegisteredOmBootstrapRunIDs returns the ID of every run PMM has finished registering.
func FindRegisteredOmBootstrapRunIDs(q *reform.Querier) (map[string]struct{}, error) {
	rows, err := q.SelectAllFrom(OmBootstrapRunConfigTable, "WHERE registered_at IS NOT NULL")
	if err != nil {
		return nil, fmt.Errorf("failed to select registered OM bootstrap runs: %w", err)
	}

	registered := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		registered[row.(*OmBootstrapRunConfig).RunID] = struct{}{} //nolint:forcetypeassert
	}
	return registered, nil
}

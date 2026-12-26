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
	"errors"
	"fmt"
	"strings"
	"time"

	"gopkg.in/reform.v1"
)

// DefaultOmProjectID is the always-present Default project seeded by the migration.
const DefaultOmProjectID = "00000000-0000-0000-0000-000000000001"

// FindOmProject returns the project with the given id.
func FindOmProject(q *reform.Querier, id string) (*OmProject, error) {
	project := &OmProject{}
	err := q.SelectOneTo(project, "WHERE id = $1", id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, fmt.Errorf("project '%s': %w", id, ErrNotFound)
		}
		return nil, err
	}
	return project, nil
}

// FindDefaultOmProject returns the live Default project.
func FindDefaultOmProject(q *reform.Querier) (*OmProject, error) {
	project := &OmProject{}
	err := q.SelectOneTo(project, "WHERE is_default AND removed_at IS NULL")
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, errors.New("default project not found")
		}
		return nil, err
	}
	return project, nil
}

// ListOmProjects returns all live projects ordered by name.
func ListOmProjects(q *reform.Querier) ([]*OmProject, error) {
	rows, err := q.SelectAllFrom(OmProjectTable, "WHERE removed_at IS NULL ORDER BY name")
	if err != nil {
		return nil, err
	}
	projects := make([]*OmProject, len(rows))
	for i, row := range rows {
		projects[i] = row.(*OmProject) //nolint:forcetypeassert
	}
	return projects, nil
}

// CountLiveClustersInProject counts the clusters in a project that are not tombstoned; a released
// cluster keeps its project but must not count.
func CountLiveClustersInProject(q *reform.Querier, projectID string) (int, error) {
	var n int
	err := q.QueryRow("SELECT count(*) FROM om_clusters WHERE project_id = $1 AND removed_at IS NULL", projectID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("failed to count clusters in project: %w", err)
	}
	return n, nil
}

// CountLiveClustersByProject returns the live (not-removed) cluster count per project id.
func CountLiveClustersByProject(q *reform.Querier) (map[string]int, error) {
	rows, err := q.Query("SELECT project_id, count(*) FROM om_clusters WHERE removed_at IS NULL GROUP BY project_id")
	if err != nil {
		return nil, fmt.Errorf("failed to count clusters by project: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := map[string]int{}
	for rows.Next() {
		var projectID string
		var n int
		err = rows.Scan(&projectID, &n)
		if err != nil {
			return nil, fmt.Errorf("failed to scan cluster count: %w", err)
		}
		out[projectID] = n
	}
	return out, rows.Err()
}

// CreateOmProject inserts a new project with the given name.
func CreateOmProject(q *reform.Querier, name string, createdBy *string) (*OmProject, error) {
	if strings.TrimSpace(name) == "" {
		return nil, NewInvalidArgumentError("project name must not be empty")
	}
	project := &OmProject{Name: name, CreatedBy: createdBy}
	err := q.Insert(project)
	if err != nil {
		return nil, err
	}
	return project, nil
}

// RenameOmProject changes a live project's name, writing only the name so it cannot clobber a
// concurrent delete.
func RenameOmProject(q *reform.Querier, id, name string) (*OmProject, error) {
	if strings.TrimSpace(name) == "" {
		return nil, NewInvalidArgumentError("project name must not be empty")
	}
	res, err := q.Exec("UPDATE om_projects SET name = $1, updated_at = now() WHERE id = $2 AND removed_at IS NULL", name, id)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("project '%s': %w", id, ErrNotFound)
	}
	return FindOmProject(q, id)
}

// DeleteOmProject tombstones an empty project, refusing the Default project and one that still has
// a live cluster; it locks the project row so a concurrent cluster create cannot slip in.
func DeleteOmProject(q *reform.Querier, id string) error {
	var isDefault bool
	var removedAt *time.Time
	err := q.QueryRow("SELECT is_default, removed_at FROM om_projects WHERE id = $1 FOR UPDATE", id).Scan(&isDefault, &removedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("project '%s': %w", id, ErrNotFound)
		}
		return err
	}
	if removedAt != nil {
		return nil
	}
	if isDefault {
		return NewInvalidArgumentError("the Default project cannot be deleted")
	}
	count, err := CountLiveClustersInProject(q, id)
	if err != nil {
		return err
	}
	if count > 0 {
		return NewInvalidArgumentError("project '%s' still has %d live cluster(s)", id, count)
	}
	_, err = q.Exec("DELETE FROM om_settings WHERE project_id = $1", id)
	if err != nil {
		return err
	}
	_, err = q.Exec("DELETE FROM om_secrets WHERE project_id = $1 AND purpose = 'setting'", id)
	if err != nil {
		return err
	}
	_, err = q.Exec("UPDATE om_projects SET removed_at = now(), updated_at = now() WHERE id = $1", id)
	return err
}

// OmProjectIsLive reports whether a project exists and is not tombstoned.
func OmProjectIsLive(q *reform.Querier, id string) (bool, error) {
	project := &OmProject{}
	err := q.SelectOneTo(project, "WHERE id = $1", id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return project.RemovedAt == nil, nil
}

// ShareLiveOmProject reports whether a project is live, keeping it from being deleted until the transaction ends.
func ShareLiveOmProject(q *reform.Querier, id string) (bool, error) {
	var one int
	err := q.QueryRow("SELECT 1 FROM om_projects WHERE id = $1 AND removed_at IS NULL FOR SHARE", id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to lock project %s: %w", id, err)
	}
	return true, nil
}

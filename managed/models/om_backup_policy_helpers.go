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
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
	"gopkg.in/reform.v1"
)

// FindOmBackupPolicy returns a policy that is not deleted.
func FindOmBackupPolicy(q *reform.Querier, id string) (*OmBackupPolicy, error) {
	return selectOmBackupPolicy(q, id, "")
}

// LockOmBackupPolicy returns a policy that is not deleted, locked against every other change and assignment of it.
func LockOmBackupPolicy(tx *reform.TX, id string) (*OmBackupPolicy, error) {
	return selectOmBackupPolicy(tx.Querier, id, " FOR UPDATE")
}

// ShareOmBackupPolicy reports whether a policy exists, keeping it from being deleted until the transaction ends.
func ShareOmBackupPolicy(q *reform.Querier, id string) (bool, error) {
	_, err := selectOmBackupPolicy(q, id, " FOR SHARE")
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func selectOmBackupPolicy(q *reform.Querier, id, lock string) (*OmBackupPolicy, error) {
	if !IsUUID(id) {
		return nil, ErrNotFound
	}
	policy := &OmBackupPolicy{}
	err := q.SelectOneTo(policy, "WHERE id = $1 AND removed_at IS NULL"+lock, id)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read backup policy %s: %w", id, err)
	}
	return policy, nil
}

// ListOmBackupPolicies returns the policies that are not deleted, by name.
func ListOmBackupPolicies(q *reform.Querier) ([]*OmBackupPolicy, error) {
	rows, err := q.SelectAllFrom(OmBackupPolicyTable, "WHERE removed_at IS NULL ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("failed to list the backup policies: %w", err)
	}
	policies := make([]*OmBackupPolicy, len(rows))
	for i, row := range rows {
		policies[i] = row.(*OmBackupPolicy) //nolint:forcetypeassert
	}
	return policies, nil
}

// ListOmBackupPolicyRules returns the rules a policy has now, in their order.
func ListOmBackupPolicyRules(q *reform.Querier, policyID string) ([]*OmBackupPolicyRule, error) {
	return selectOmBackupPolicyRules(q, "WHERE policy_id = $1 AND removed_at IS NULL ORDER BY position", policyID)
}

// ListLiveOmBackupPolicyRules returns the rules that all policies have now, each policy's in their order.
func ListLiveOmBackupPolicyRules(q *reform.Querier) ([]*OmBackupPolicyRule, error) {
	return selectOmBackupPolicyRules(q, "WHERE removed_at IS NULL ORDER BY policy_id, position")
}

// FindOmBackupPolicyRules returns rules by id, removed ones included.
func FindOmBackupPolicyRules(q *reform.Querier, ids []string) (map[string]*OmBackupPolicyRule, error) {
	rules, err := selectOmBackupPolicyRules(q, "WHERE id::text = ANY($1)", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[string]*OmBackupPolicyRule, len(rules))
	for _, rule := range rules {
		out[rule.ID] = rule
	}
	return out, nil
}

// ListOmBackupPolicyRulesOn returns the rules that apply to a cluster now.
func ListOmBackupPolicyRulesOn(q *reform.Querier, clusterID string) ([]*OmBackupPolicyRule, error) {
	return selectOmBackupPolicyRules(q, "WHERE removed_at IS NULL AND id IN (SELECT rule_id FROM om_backup_schedules WHERE cluster_id = $1) "+
		"ORDER BY id", clusterID)
}

// RemoveOmBackupPolicyRules marks every rule a policy still has as removed.
func RemoveOmBackupPolicyRules(tx *reform.TX, policyID string, at time.Time) error {
	_, err := tx.Exec("UPDATE om_backup_policy_rules SET removed_at = $1, updated_at = $1 WHERE policy_id = $2 AND removed_at IS NULL", at, policyID)
	if err != nil {
		return fmt.Errorf("failed to remove the rules of backup policy %s: %w", policyID, err)
	}
	return nil
}

func selectOmBackupPolicyRules(q *reform.Querier, tail string, args ...any) ([]*OmBackupPolicyRule, error) {
	rows, err := q.SelectAllFrom(OmBackupPolicyRuleTable, tail, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list the backup policy rules: %w", err)
	}
	rules := make([]*OmBackupPolicyRule, len(rows))
	for i, row := range rows {
		rules[i] = row.(*OmBackupPolicyRule) //nolint:forcetypeassert
	}
	return rules, nil
}

// OmSettingUses counts the scopes that set a key to one value.
type OmSettingUses struct {
	Global   bool
	Projects int
	Clusters int
}

// CountOmSettingUses counts the scopes that set a key to a value, without clusters that were removed.
func CountOmSettingUses(q *reform.Querier, key string, value json.RawMessage) (OmSettingUses, error) {
	var uses OmSettingUses
	err := q.QueryRow(
		"SELECT count(*) FILTER (WHERE s.project_id IS NULL AND s.cluster_id IS NULL) > 0, count(s.project_id), count(s.cluster_id) "+
			"FROM om_settings s LEFT JOIN om_clusters c ON c.id = s.cluster_id "+
			"WHERE s.key = $1 AND s.value = $2 AND c.removed_at IS NULL",
		key, []byte(value)).Scan(&uses.Global, &uses.Projects, &uses.Clusters)
	if err != nil {
		return OmSettingUses{}, fmt.Errorf("failed to count the uses of setting %s: %w", key, err)
	}
	return uses, nil
}

// OmClusterSetting is the effective value of one setting for a managed cluster.
type OmClusterSetting struct {
	ClusterID   string
	ClusterName string
	Value       json.RawMessage
	Source      OmSettingSource
}

// ListOmClusterSettings resolves one setting that is not secret and allows every scope for all managed clusters, by name, or for
// the one with the id unless that is empty.
func ListOmClusterSettings(q *reform.Querier, reg *OmSettingsRegistry, key, clusterID string) ([]OmClusterSetting, error) {
	def, ok := reg.Def(key)
	if !ok {
		return nil, fmt.Errorf("settings: unknown key '%s'", key)
	}
	rows, err := q.Query(
		"SELECT c.id, c.name, COALESCE(cs.value, ps.value, gs.value, $2::jsonb), "+
			"CASE WHEN cs.id IS NOT NULL THEN 'cluster' WHEN ps.id IS NOT NULL THEN 'project' WHEN gs.id IS NOT NULL THEN 'global' ELSE 'default' END "+
			"FROM om_clusters c "+
			"LEFT JOIN om_settings cs ON cs.key = $1 AND cs.cluster_id = c.id "+
			"LEFT JOIN om_settings ps ON ps.key = $1 AND ps.project_id = c.project_id "+
			"LEFT JOIN om_settings gs ON gs.key = $1 AND gs.project_id IS NULL AND gs.cluster_id IS NULL "+
			"WHERE c.status = $3 AND c.removed_at IS NULL AND ($4 = '' OR c.id::text = $4) ORDER BY c.name, c.id",
		key, []byte(def.Default), OmClusterManaged, clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve setting %s: %w", key, err)
	}
	defer rows.Close() //nolint:errcheck
	var out []OmClusterSetting
	for rows.Next() {
		var setting OmClusterSetting
		var value []byte
		err = rows.Scan(&setting.ClusterID, &setting.ClusterName, &value, &setting.Source)
		if err != nil {
			return nil, fmt.Errorf("failed to scan setting %s: %w", key, err)
		}
		setting.Value = value
		out = append(out, setting)
	}
	return out, rows.Err()
}

// OmScopeSetting is what one scope itself sets for a setting; a cluster has its project's id too, and the global scope no id.
type OmScopeSetting struct {
	ProjectID string
	ClusterID string
	Name      string
	// Value is nil when the scope sets nothing, so that it inherits.
	Value json.RawMessage
}

// ListOmScopeSettings returns what the global scope, every live project and every managed cluster set for a key, in this
// order and by name.
func ListOmScopeSettings(q *reform.Querier, key string) ([]OmScopeSetting, error) {
	rows, err := q.Query(
		"SELECT 0 AS wide, '' AS project_id, '' AS cluster_id, '' AS name, "+
			"(SELECT value FROM om_settings WHERE key = $1 AND project_id IS NULL AND cluster_id IS NULL) "+
			"UNION ALL SELECT 1, p.id::text, '', p.name, s.value FROM om_projects p "+
			"LEFT JOIN om_settings s ON s.key = $1 AND s.project_id = p.id WHERE p.removed_at IS NULL "+
			"UNION ALL SELECT 2, COALESCE(c.project_id::text, ''), c.id::text, c.name, s.value FROM om_clusters c "+
			"LEFT JOIN om_settings s ON s.key = $1 AND s.cluster_id = c.id WHERE c.status = $2 AND c.removed_at IS NULL "+
			"ORDER BY 1, 4, 3, 2",
		key, OmClusterManaged)
	if err != nil {
		return nil, fmt.Errorf("failed to list what sets %s: %w", key, err)
	}
	defer rows.Close() //nolint:errcheck
	var out []OmScopeSetting
	for rows.Next() {
		var scope OmScopeSetting
		var wide int
		var value []byte
		err = rows.Scan(&wide, &scope.ProjectID, &scope.ClusterID, &scope.Name, &value)
		if err != nil {
			return nil, fmt.Errorf("failed to scan what sets %s: %w", key, err)
		}
		scope.Value = value
		out = append(out, scope)
	}
	return out, rows.Err()
}

// FindOmScopeName returns the name of the project or cluster of a scope, also of one that is removed or not managed.
func FindOmScopeName(q *reform.Querier, target OmSettingTarget) (string, error) {
	query, id := "SELECT name FROM om_clusters WHERE id = $1", target.ClusterID()
	if target.ProjectID() != "" {
		query, id = "SELECT name FROM om_projects WHERE id = $1", target.ProjectID()
	}
	var name string
	err := q.QueryRow(query, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to find the name of a scope: %w", err)
	}
	return name, nil
}

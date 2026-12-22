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
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// OmEffectiveSetting is one key's resolved value for a scope. For a secret key Value is nil and
// only IsSet and Source are meaningful, so the payload never leaves storage.
type OmEffectiveSetting struct {
	Key                string
	Value              json.RawMessage
	Source             OmSettingSource
	HasOverride        bool
	Secret             bool
	IsSet              bool
	Description        string
	AdminRead          bool
	ConvergesOntoHosts bool
}

// OmSettingTarget selects the scope a settings read or write acts on; its fields are unexported so
// a target can only be built through the constructors, which keep the scope and its id consistent.
type OmSettingTarget struct {
	scope     OmSettingScope
	projectID *string
	clusterID *string
}

// GlobalSettingTarget targets the global scope.
func GlobalSettingTarget() OmSettingTarget {
	return OmSettingTarget{scope: OmSettingGlobal}
}

// ProjectSettingTarget targets a project scope.
func ProjectSettingTarget(projectID string) OmSettingTarget {
	return OmSettingTarget{scope: OmSettingProject, projectID: &projectID}
}

// ClusterSettingTarget targets a cluster scope.
func ClusterSettingTarget(clusterID string) OmSettingTarget {
	return OmSettingTarget{scope: OmSettingCluster, clusterID: &clusterID}
}

// GetOmSettings resolves each registered key for a target as cluster > project > global > default,
// consulting a layer only when the key allows that scope; a secret reads set only while its stored row exists.
func GetOmSettings(q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget) ([]OmEffectiveSetting, error) {
	global, err := settingRows(q, GlobalSettingTarget())
	if err != nil {
		return nil, err
	}
	var project, cluster map[string]json.RawMessage
	switch target.scope {
	case OmSettingCluster:
		projectID, perr := clusterProjectID(q, *target.clusterID)
		if perr != nil {
			return nil, perr
		}
		if projectID != "" {
			project, err = settingRows(q, ProjectSettingTarget(projectID))
			if err != nil {
				return nil, err
			}
		}
		cluster, err = settingRows(q, target)
		if err != nil {
			return nil, err
		}
	case OmSettingProject:
		project, err = settingRows(q, target)
		if err != nil {
			return nil, err
		}
	case OmSettingGlobal:
	}

	out := make([]OmEffectiveSetting, 0, len(reg.defs))
	for _, key := range reg.Keys() {
		def, _ := reg.Def(key)
		eff := OmEffectiveSetting{
			Key: key, Secret: def.Secret, Description: def.Description, AdminRead: def.AdminRead,
			ConvergesOntoHosts: def.ConvergesOntoHosts,
		}
		clusterVal, hasCluster := cluster[key]
		projectVal, hasProject := project[key]
		globalVal, hasGlobal := global[key]
		switch {
		case target.scope == OmSettingCluster && hasCluster && def.AllowsScope(OmSettingCluster):
			eff.Source = OmSettingSourceCluster
			eff.Value = clusterVal
		case hasProject && def.AllowsScope(OmSettingProject):
			eff.Source = OmSettingSourceProject
			eff.Value = projectVal
		case hasGlobal && def.AllowsScope(OmSettingGlobal):
			eff.Source = OmSettingSourceGlobal
			eff.Value = globalVal
		default:
			eff.Source = OmSettingSourceDefault
			eff.Value = def.Default
		}
		eff.HasOverride = eff.Source != OmSettingSourceDefault
		eff.IsSet = eff.HasOverride
		if def.Secret {
			if eff.IsSet {
				secretID, err := settingSecretID(q, eff.Value)
				if err != nil {
					return nil, err
				}
				eff.IsSet = secretID != ""
			}
			eff.Value = nil
		}
		out = append(out, eff)
	}
	return out, nil
}

// settingSecretID returns the id a secret setting's stored reference names, or "" when that om_secrets row is gone.
func settingSecretID(q *reform.Querier, value json.RawMessage) (string, error) {
	var ref struct {
		SecretID string `json:"secret_id"`
	}
	// A reference that does not parse names no row.
	_ = json.Unmarshal(value, &ref)
	exists := false
	if uuid.Validate(ref.SecretID) == nil {
		err := q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_secrets WHERE id = $1)", ref.SecretID).Scan(&exists)
		if err != nil {
			return "", fmt.Errorf("failed to read a setting secret: %w", err)
		}
	}
	if !exists {
		return "", nil
	}
	return ref.SecretID, nil
}

// clusterProjectID returns the project a cluster belongs to, or "" when the cluster is unknown.
func clusterProjectID(q *reform.Querier, clusterID string) (string, error) {
	cluster := &OmCluster{}
	err := q.SelectOneTo(cluster, "WHERE id = $1", clusterID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("failed to read cluster project: %w", err)
	}
	return cluster.ProjectID, nil
}

// settingRows reads the stored values for one scope keyed by setting key.
func settingRows(q *reform.Querier, target OmSettingTarget) (map[string]json.RawMessage, error) {
	var rows *sql.Rows
	var err error
	switch target.scope {
	case OmSettingProject:
		rows, err = q.Query("SELECT key, value FROM om_settings WHERE project_id = $1", *target.projectID)
	case OmSettingCluster:
		rows, err = q.Query("SELECT key, value FROM om_settings WHERE cluster_id = $1", *target.clusterID)
	default:
		rows, err = q.Query("SELECT key, value FROM om_settings WHERE cluster_id IS NULL AND project_id IS NULL")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read settings: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var key string
		var value []byte
		err = rows.Scan(&key, &value)
		if err != nil {
			return nil, fmt.Errorf("failed to scan setting: %w", err)
		}
		out[key] = value
	}
	return out, rows.Err()
}

// UpdateOmSettings validates the whole batch, then stores each value and writes one
// settings_change operation in a single transaction; a secret value is stored encrypted by reference.
func UpdateOmSettings(
	ctx context.Context, db *reform.DB, reg *OmSettingsRegistry, target OmSettingTarget,
	principal json.RawMessage, who string, values map[string]json.RawMessage,
) error {
	if len(values) == 0 {
		return NewInvalidArgumentError("at least one value is required")
	}
	keys, err := reg.validateValues(target.scope, values)
	if err != nil {
		return err
	}
	for _, key := range keys {
		err = refuseConvergingKey(reg, key)
		if err != nil {
			return err
		}
	}

	return db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := writeSettingValues(tx.Querier, reg, target, who, keys, values)
		if err != nil {
			return err
		}
		return recordSettingsChange(tx.Querier, target, principal, who, "update", keys, nil)
	})
}

// ApplyOmSettingsChange sets the values the scope does not already hold, always writing a sent secret, and removes
// overrides at one scope in the caller's transaction, recording one settings_change when a row changed.
func ApplyOmSettingsChange(
	tx *reform.TX, reg *OmSettingsRegistry, target OmSettingTarget, principal json.RawMessage, who string,
	values map[string]json.RawMessage, removals []string,
) error {
	if len(values) == 0 && len(removals) == 0 {
		return NewInvalidArgumentError("at least one value or removal is required")
	}
	keys, err := reg.validateValues(target.scope, values)
	if err != nil {
		return err
	}
	removals = slices.Sorted(slices.Values(removals))
	removals = slices.Compact(removals)
	for _, key := range removals {
		_, ok := reg.Def(key)
		if !ok {
			return fmt.Errorf("settings: unknown key '%s'", key)
		}
		_, set := values[key]
		if set {
			return NewInvalidArgumentError("setting %s is both set and removed", key)
		}
	}

	stored, err := settingRows(tx.Querier, target)
	if err != nil {
		return err
	}
	keys = slices.DeleteFunc(keys, func(key string) bool {
		def, _ := reg.Def(key)
		return !def.Secret && sameJSON(stored[key], values[key])
	})
	err = writeSettingValues(tx.Querier, reg, target, who, keys, values)
	if err != nil {
		return err
	}
	removed := make([]string, 0, len(removals))
	for _, key := range removals {
		ok, err := removeSettingOverride(tx.Querier, reg, target, key)
		if err != nil {
			return err
		}
		if ok {
			removed = append(removed, key)
		}
	}
	switch {
	case len(keys) > 0:
		return recordSettingsChange(tx.Querier, target, principal, who, "update", keys, removed)
	case len(removed) > 0:
		return recordSettingsChange(tx.Querier, target, principal, who, "delete", removed, nil)
	default:
		return nil
	}
}

// sameJSON reports whether a stored value holds the same JSON as a new one.
func sameJSON(stored, value json.RawMessage) bool {
	if stored == nil {
		return false
	}
	var a, b any
	if json.Unmarshal(stored, &a) != nil || json.Unmarshal(value, &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// refuseConvergingKey refuses a key that only its operation changes.
func refuseConvergingKey(reg *OmSettingsRegistry, key string) error {
	def, _ := reg.Def(key)
	if def.ConvergesOntoHosts {
		return fmt.Errorf("setting %s changes only through its operation", key)
	}
	return nil
}

// writeSettingValues stores validated values at one scope, a secret value encrypted by reference.
func writeSettingValues(
	q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, who string, keys []string, values map[string]json.RawMessage,
) error {
	for _, key := range keys {
		def, _ := reg.Def(key)
		stored := values[key]
		if def.Secret {
			ref, err := storeSettingSecret(q, target, key, values[key])
			if err != nil {
				return err
			}
			stored = ref
		}
		err := upsertSetting(q, target, key, stored, who)
		if err != nil {
			return err
		}
	}
	return nil
}

// removeSettingOverride deletes one scope's override and its secret, reporting whether an override was there.
func removeSettingOverride(q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, key string) (bool, error) {
	res, err := deleteSettingRow(q, target, key)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	def, _ := reg.Def(key)
	if def.Secret {
		err = deleteSettingSecret(q, target, key)
		if err != nil {
			return false, err
		}
	}
	return n > 0, nil
}

// DeleteOmSettingOverride removes one scope's override. A delete of an absent override is a no-op
// that records nothing. Returns whether an override was removed.
func DeleteOmSettingOverride(
	ctx context.Context, db *reform.DB, reg *OmSettingsRegistry, target OmSettingTarget,
	who string, principal json.RawMessage, key string,
) (bool, error) {
	_, ok := reg.Def(key)
	if !ok {
		return false, fmt.Errorf("settings: unknown key '%s'", key)
	}
	err := refuseConvergingKey(reg, key)
	if err != nil {
		return false, err
	}
	removed := false
	err = db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		removed, err = removeSettingOverride(tx.Querier, reg, target, key)
		if err != nil || !removed {
			return err
		}
		return recordSettingsChange(tx.Querier, target, principal, who, "delete", []string{key}, nil)
	})
	return removed, err
}

// storeSettingSecret deletes the scope's previous setting secret and stores the new value encrypted,
// returning the {"secret_id": ...} reference for om_settings.value.
func storeSettingSecret(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage) (json.RawMessage, error) {
	err := deleteSettingSecret(q, target, key)
	if err != nil {
		return nil, err
	}
	discriminator := key
	secret := &OmSecret{
		Purpose: "setting", Discriminator: &discriminator, ClusterID: target.clusterID, ProjectID: target.projectID,
		Generation: OmSecretCurrent, Payload: OmSecretPayload(value),
	}
	err = CreateOmSecret(q, secret)
	if err != nil {
		return nil, err
	}
	ref, err := json.Marshal(map[string]string{"secret_id": secret.ID})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal secret reference: %w", err)
	}
	return ref, nil
}

// deleteSettingSecret deletes every generation of a scope's setting secret for a key that no operation holds,
// so no superseded value stays stored.
func deleteSettingSecret(q *reform.Querier, target OmSettingTarget, key string) error {
	query := "DELETE FROM om_secrets WHERE purpose = 'setting' AND discriminator = $1 AND operation_id IS NULL"
	var err error
	switch target.scope {
	case OmSettingProject:
		_, err = q.Exec(query+" AND cluster_id IS NULL AND project_id = $2", key, *target.projectID)
	case OmSettingCluster:
		_, err = q.Exec(query+" AND cluster_id = $2 AND replica_set_ref IS NULL", key, *target.clusterID)
	default:
		_, err = q.Exec(query+" AND cluster_id IS NULL AND project_id IS NULL", key)
	}
	if err != nil {
		return fmt.Errorf("failed to delete setting secret: %w", err)
	}
	return nil
}

// upsertSetting writes a scope's stored value for one key.
func upsertSetting(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage, who string) error {
	res, err := settingUpdate(q, target, key, value, who)
	if err != nil {
		return fmt.Errorf("failed to update setting: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	row := &OmSetting{Key: key, ClusterID: target.clusterID, ProjectID: target.projectID, Value: value, UpdatedBy: who}
	err = q.Insert(row)
	if err != nil {
		return fmt.Errorf("failed to insert setting: %w", err)
	}
	return nil
}

func settingUpdate(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage, who string) (sql.Result, error) {
	switch target.scope {
	case OmSettingProject:
		return q.Exec(
			"UPDATE om_settings SET value = $1, updated_by = $2, updated_at = now() WHERE key = $3 AND project_id = $4",
			[]byte(value), who, key, *target.projectID,
		)
	case OmSettingCluster:
		return q.Exec(
			"UPDATE om_settings SET value = $1, updated_by = $2, updated_at = now() WHERE key = $3 AND cluster_id = $4",
			[]byte(value), who, key, *target.clusterID,
		)
	default:
		return q.Exec(
			"UPDATE om_settings SET value = $1, updated_by = $2, updated_at = now() WHERE key = $3 AND cluster_id IS NULL AND project_id IS NULL",
			[]byte(value), who, key,
		)
	}
}

func deleteSettingRow(q *reform.Querier, target OmSettingTarget, key string) (sql.Result, error) {
	switch target.scope {
	case OmSettingProject:
		return q.Exec("DELETE FROM om_settings WHERE key = $1 AND project_id = $2", key, *target.projectID)
	case OmSettingCluster:
		return q.Exec("DELETE FROM om_settings WHERE key = $1 AND cluster_id = $2", key, *target.clusterID)
	default:
		return q.Exec("DELETE FROM om_settings WHERE key = $1 AND cluster_id IS NULL AND project_id IS NULL", key)
	}
}

// recordSettingsChange writes one succeeded settings_change operation, with params holding the verb,
// keys, removed keys and scope and never a value.
func recordSettingsChange(
	q *reform.Querier, target OmSettingTarget, principal json.RawMessage, who, verb string, keys, removedKeys []string,
) error {
	paramsMap := map[string]any{"verb": verb, "keys": keys, "scope": target.scope}
	if len(removedKeys) > 0 {
		paramsMap["removed_keys"] = removedKeys
	}
	if target.projectID != nil {
		paramsMap["project_id"] = *target.projectID
	}
	if target.clusterID != nil {
		paramsMap["cluster_id"] = *target.clusterID
	}
	params, err := json.Marshal(paramsMap)
	if err != nil {
		return fmt.Errorf("failed to marshal settings_change params: %w", err)
	}
	if principal == nil {
		p, merr := json.Marshal(map[string]string{"kind": "user", "login": who})
		if merr != nil {
			return fmt.Errorf("failed to marshal principal: %w", merr)
		}
		principal = p
	}
	now := Now()
	op := &OmOperation{
		ID: uuid.New().String(), Kind: "settings_change", KindVersion: 1, ClusterID: target.clusterID,
		Status: OmOperationSucceeded, Trigger: OmTriggerUser, Principal: principal, Params: params,
		FinishedAt: &now,
	}
	err = q.Insert(op)
	if err != nil {
		return fmt.Errorf("failed to record settings_change: %w", err)
	}
	return nil
}

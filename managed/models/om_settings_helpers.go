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
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

// ClusterID returns the target's cluster, or "" for a project or the global scope.
func (t OmSettingTarget) ClusterID() string {
	if t.clusterID == nil {
		return ""
	}
	return *t.clusterID
}

// ProjectID returns the target's project, or "" for a cluster or the global scope.
func (t OmSettingTarget) ProjectID() string {
	if t.projectID == nil {
		return ""
	}
	return *t.projectID
}

// GetOmSettings resolves each registered key for a target as cluster > project > global > default,
// consulting a layer only when the key allows that scope; a secret reads set only while its stored row exists.
func GetOmSettings(q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget) ([]OmEffectiveSetting, error) {
	global, err := settingRows(q, GlobalSettingTarget())
	if err != nil {
		return nil, err
	}
	var project, cluster map[string]json.RawMessage
	projectTarget := target
	switch target.scope {
	case OmSettingCluster:
		projectID, perr := clusterProjectID(q, *target.clusterID)
		if perr != nil {
			return nil, perr
		}
		if projectID != "" {
			projectTarget = ProjectSettingTarget(projectID)
			project, err = settingRows(q, projectTarget)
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
				source := GlobalSettingTarget()
				switch eff.Source {
				case OmSettingSourceCluster:
					source = target
				case OmSettingSourceProject:
					source = projectTarget
				case OmSettingSourceGlobal, OmSettingSourceDefault:
				}
				secretID, err := settingSecretID(q, source, key, eff.Value)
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

// settingSecretWhere selects a key's current setting secret by id at exactly one scope, bound to no operation,
// replica set or owner; its placeholders are the id, the key, the cluster and the project.
const settingSecretWhere = "id = $1 AND purpose = 'setting' AND discriminator = $2 AND operation_id IS NULL " +
	"AND replica_set_ref IS NULL AND owner_kind IS NULL AND generation = 'current' " +
	"AND cluster_id IS NOT DISTINCT FROM $3 AND project_id IS NOT DISTINCT FROM $4"

// settingSecretID returns the id a secret setting's stored reference names, or "" when no current setting secret of
// that key and scope has it.
func settingSecretID(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage) (string, error) {
	var ref struct {
		SecretID string `json:"secret_id"`
	}
	// A reference that does not parse names no row.
	_ = json.Unmarshal(value, &ref)
	if !IsUUID(ref.SecretID) {
		return "", nil
	}
	var exists bool
	err := q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_secrets WHERE "+settingSecretWhere+")",
		ref.SecretID, key, target.clusterID, target.projectID).Scan(&exists)
	if err != nil {
		return "", fmt.Errorf("failed to read a setting secret: %w", err)
	}
	if !exists {
		return "", nil
	}
	return ref.SecretID, nil
}

// IsUUID reports whether s is a UUID in its canonical form, so a query on a UUID column never fails on it.
func IsUUID(s string) bool {
	return len(s) == 36 && uuid.Validate(s) == nil
}

// OmScopeSecretID returns the secret id a secret key holds at exactly one scope, or "" when it holds none.
func OmScopeSecretID(q *reform.Querier, target OmSettingTarget, key string) (string, error) {
	value, err := OmStoredSetting(q, target, key)
	if err != nil || value == nil {
		return "", err
	}
	return settingSecretID(q, target, key, value)
}

// OmScopeSecretRef returns the secret id a secret key's stored reference names at one scope, or "" when no current
// setting secret of that key and scope has it.
func OmScopeSecretRef(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage) (string, error) {
	if value == nil {
		return "", nil
	}
	return settingSecretID(q, target, key, value)
}

// OmStoredSetting returns a key's stored value at exactly one scope, or nil when that scope does not set it.
func OmStoredSetting(q *reform.Querier, target OmSettingTarget, key string) (json.RawMessage, error) {
	rows, err := settingRows(q, target)
	if err != nil {
		return nil, err
	}
	return rows[key], nil
}

// OmStoredSettings returns every value one scope stores, by key, read in one statement.
func OmStoredSettings(q *reform.Querier, target OmSettingTarget) (map[string]json.RawMessage, error) {
	return settingRows(q, target)
}

// OmSourceTarget returns the scope a cluster's setting resolved from, or false when it resolved to its default.
func OmSourceTarget(q *reform.Querier, clusterID string, source OmSettingSource) (OmSettingTarget, bool, error) {
	switch source {
	case OmSettingSourceCluster:
		return ClusterSettingTarget(clusterID), true, nil
	case OmSettingSourceProject:
		projectID, err := clusterProjectID(q, clusterID)
		if err != nil || projectID == "" {
			return OmSettingTarget{}, false, err
		}
		return ProjectSettingTarget(projectID), true, nil
	case OmSettingSourceGlobal:
		return GlobalSettingTarget(), true, nil
	default:
		return OmSettingTarget{}, false, nil
	}
}

// ErrOmSettingSecretScope ends the error about a secret that is there but is not the setting of the scope it was asked for.
var ErrOmSettingSecretScope = errors.New("setting of this scope")

// FindOmSettingSecret returns a key's current setting secret at one scope by its id; a row of another purpose, key,
// scope, generation or holder is never read.
func FindOmSettingSecret(q *reform.Querier, target OmSettingTarget, key, secretID string) (*OmSecret, error) {
	if !IsUUID(secretID) {
		return nil, ErrNotFound
	}
	secret := &OmSecret{}
	err := q.SelectOneTo(secret, "WHERE "+settingSecretWhere, secretID, key, target.clusterID, target.projectID)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("failed to select OM secret: %w", err)
	}
	var exists bool
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_secrets WHERE id = $1)", secretID).Scan(&exists)
	if err != nil {
		return nil, fmt.Errorf("failed to select OM secret: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("secret %s is not the %s %w", secretID, key, ErrOmSettingSecretScope)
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
		err := LockOmSettingWrites(tx.Querier, target)
		if err != nil {
			return err
		}
		err = writeSettingValues(tx.Querier, reg, target, who, keys, values)
		if err != nil {
			return err
		}
		return recordSettingsChange(tx.Querier, reg, target, principal, who, "update", keys, nil)
	})
}

// OmSecretValue is a secret setting value that never prints or marshals its payload and hands it only to the secret
// write.
type OmSecretValue interface {
	fmt.Formatter
	json.Marshaler
	SecretPayload() (json.RawMessage, error)
}

// OmSettingsChange is what ApplyOmSettingsChange writes at one scope.
type OmSettingsChange struct {
	// Values are new values of keys that are not secret.
	Values map[string]json.RawMessage
	// Secrets are secret values whose payload is read only when it is stored.
	Secrets map[string]OmSecretValue
	// Removals are registered keys whose override is removed.
	Removals []string
	// Dropped are keys the caller already deleted at the scope, recorded with the removals.
	Dropped []string
	// Promoted are secret keys whose pending value at a cluster scope becomes the current one, keeping its id.
	Promoted map[string]OmPendingSettingSecret
}

// OmPendingSettingSecret names a pending setting secret and the operation that holds it.
type OmPendingSettingSecret struct {
	ID          string
	OperationID string
}

// StoreOmPendingSettingSecret stores a proposed value of a secret setting at a cluster scope as a pending row the
// operation holds, invisible to every reader of the setting until the operation promotes it, and returns its id.
func StoreOmPendingSettingSecret(
	q *reform.Querier, reg *OmSettingsRegistry, clusterID, operationID, key string, value OmSecretValue,
) (string, error) {
	def, ok := reg.Def(key)
	if !ok || !def.Secret {
		return "", NewInvalidArgumentError("setting %s is not secret", key)
	}
	payload, err := value.SecretPayload()
	if err != nil {
		return "", fmt.Errorf("failed to read the value of setting %s: %w", key, err)
	}
	_, err = reg.validateValue(key, OmSettingCluster, payload)
	if err != nil {
		return "", err
	}
	secret := &OmSecret{
		Purpose: "setting", Discriminator: &key, ClusterID: &clusterID, OperationID: &operationID,
		Generation: OmSecretPending, Payload: OmSecretPayload(payload),
	}
	err = CreateOmSecret(q, secret)
	if err != nil {
		return "", err
	}
	return secret.ID, nil
}

// DeleteOmPendingSettingSecrets deletes the pending setting secrets an operation holds.
func DeleteOmPendingSettingSecrets(q *reform.Querier, operationID string) error {
	_, err := q.Exec("DELETE FROM om_secrets WHERE purpose = 'setting' AND generation = 'pending' AND operation_id = $1", operationID)
	if err != nil {
		return fmt.Errorf("failed to delete pending setting secrets: %w", err)
	}
	return nil
}

// ApplyOmSettingsChange sets the values the scope does not already hold, always writing a sent secret, and removes
// overrides at one scope in the caller's transaction, recording one settings_change when a row changed.
func ApplyOmSettingsChange(
	tx *reform.TX, reg *OmSettingsRegistry, target OmSettingTarget, principal json.RawMessage, who string,
	change OmSettingsChange,
) error {
	values := change.Values
	if len(values) == 0 && len(change.Secrets) == 0 && len(change.Removals) == 0 && len(change.Dropped) == 0 &&
		len(change.Promoted) == 0 {
		return NewInvalidArgumentError("at least one value or removal is required")
	}
	keys, err := reg.validateValues(target.scope, values)
	if err != nil {
		return err
	}
	for _, key := range keys {
		def, _ := reg.Def(key)
		if def.Secret {
			return NewInvalidArgumentError("setting %s is secret; pass it in Secrets", key)
		}
	}
	secretKeys := slices.Sorted(maps.Keys(change.Secrets))
	removals, err := checkSettingRemovals(reg, change)
	if err != nil {
		return err
	}
	promotedKeys, err := checkSettingPromotions(reg, target, change)
	if err != nil {
		return err
	}

	stored, err := settingRows(tx.Querier, target)
	if err != nil {
		return err
	}
	keys = slices.DeleteFunc(keys, func(key string) bool {
		return sameJSON(stored[key], values[key])
	})
	err = writeSettingValues(tx.Querier, reg, target, who, keys, values)
	if err != nil {
		return err
	}
	err = writeSettingSecrets(tx.Querier, reg, target, who, change.Secrets)
	if err != nil {
		return err
	}
	for _, key := range promotedKeys {
		err = promoteSettingSecret(tx.Querier, target, key, change.Promoted[key], who)
		if err != nil {
			return err
		}
	}
	keys = slices.Sorted(slices.Values(append(append(keys, secretKeys...), promotedKeys...)))
	removed := make([]string, 0, len(removals)+len(change.Dropped))
	for _, key := range removals {
		ok, err := removeSettingOverride(tx.Querier, reg, target, key)
		if err != nil {
			return err
		}
		if ok {
			removed = append(removed, key)
		}
	}
	removed = append(removed, change.Dropped...)
	switch {
	case len(keys) > 0:
		return recordSettingsChange(tx.Querier, reg, target, principal, who, "update", keys, removed)
	case len(removed) > 0:
		return recordSettingsChange(tx.Querier, reg, target, principal, who, "delete", removed, nil)
	default:
		return nil
	}
}

// checkSettingRemovals returns a change's removals, sorted once each, refusing an unknown key or one the change also
// sets.
func checkSettingRemovals(reg *OmSettingsRegistry, change OmSettingsChange) ([]string, error) {
	removals := slices.Compact(slices.Sorted(slices.Values(change.Removals)))
	for _, key := range removals {
		_, ok := reg.Def(key)
		if !ok {
			return nil, fmt.Errorf("settings: unknown key '%s'", key)
		}
		_, set := change.Values[key]
		_, secret := change.Secrets[key]
		_, promoted := change.Promoted[key]
		if set || secret || promoted {
			return nil, NewInvalidArgumentError("setting %s is both set and removed", key)
		}
	}
	return removals, nil
}

// checkSettingPromotions returns a change's promoted keys, sorted, refusing a key that is not secret, is also sent, or
// is promoted at a scope other than a cluster.
func checkSettingPromotions(reg *OmSettingsRegistry, target OmSettingTarget, change OmSettingsChange) ([]string, error) {
	keys := slices.Sorted(maps.Keys(change.Promoted))
	for _, key := range keys {
		def, ok := reg.Def(key)
		if !ok || !def.Secret {
			return nil, NewInvalidArgumentError("setting %s is not secret", key)
		}
		if _, sent := change.Secrets[key]; sent {
			return nil, NewInvalidArgumentError("setting %s is both sent and promoted", key)
		}
		if target.scope != OmSettingCluster {
			return nil, NewInvalidArgumentError("setting %s is promoted at a cluster scope only", key)
		}
	}
	return keys, nil
}

// writeSettingSecrets validates and stores secret values at one scope; it is the only reader of their payloads.
func writeSettingSecrets(
	q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, who string, secrets map[string]OmSecretValue,
) error {
	for _, key := range slices.Sorted(maps.Keys(secrets)) {
		def, ok := reg.Def(key)
		if !ok || !def.Secret {
			return NewInvalidArgumentError("setting %s is not secret", key)
		}
		payload, err := secrets[key].SecretPayload()
		if err != nil {
			return fmt.Errorf("failed to read the value of setting %s: %w", key, err)
		}
		_, err = reg.validateValue(key, target.scope, payload)
		if err != nil {
			return err
		}
		err = writeSecretSetting(q, target, key, payload, who)
		if err != nil {
			return err
		}
	}
	return nil
}

// promoteSettingSecret makes the pending row an operation holds for a key at a cluster scope that scope's current
// secret, keeping its id, after deleting the current one; a row of any other kind is refused.
func promoteSettingSecret(q *reform.Querier, target OmSettingTarget, key string, pending OmPendingSettingSecret, who string) error {
	if !IsUUID(pending.ID) || !IsUUID(pending.OperationID) {
		return fmt.Errorf("pending secret %s is not the %s proposal of operation %s", pending.ID, key, pending.OperationID)
	}
	err := deleteSettingSecret(q, target, key)
	if err != nil {
		return err
	}
	res, err := q.Exec("UPDATE om_secrets SET generation = 'current', operation_id = NULL, rotated_at = $1 "+
		"WHERE id = $2 AND purpose = 'setting' AND discriminator = $3 AND cluster_id = $4 AND project_id IS NULL "+
		"AND replica_set_ref IS NULL AND owner_kind IS NULL AND generation = 'pending' AND operation_id = $5",
		Now(), pending.ID, key, *target.clusterID, pending.OperationID)
	if err != nil {
		return fmt.Errorf("failed to promote setting secret: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to promote setting secret: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("pending secret %s is not the %s proposal of operation %s", pending.ID, key, pending.OperationID)
	}
	ref, err := json.Marshal(map[string]string{"secret_id": pending.ID})
	if err != nil {
		return fmt.Errorf("failed to marshal secret reference: %w", err)
	}
	return upsertSetting(q, target, key, ref, who)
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

// writeSettingValues checks validated values against the database and stores them at one scope, a secret value encrypted
// by reference.
func writeSettingValues(
	q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, who string, keys []string, values map[string]json.RawMessage,
) error {
	for _, key := range keys {
		def, _ := reg.Def(key)
		if def.Check == nil {
			continue
		}
		err := def.Check(q, values[key])
		var refused *InvalidArgumentError
		switch {
		case errors.As(err, &refused):
			return fmt.Errorf("settings: value for '%s' is invalid: %s", key, refused.Details)
		case err != nil:
			return status.Errorf(codes.Internal, "failed to check the value of setting %s: %s", key, err)
		}
	}
	for _, key := range keys {
		def, _ := reg.Def(key)
		var err error
		if def.Secret {
			err = writeSecretSetting(q, target, key, values[key], who)
		} else {
			err = upsertSetting(q, target, key, values[key], who)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// writeSecretSetting stores a secret value encrypted and points the scope's setting at it.
func writeSecretSetting(q *reform.Querier, target OmSettingTarget, key string, value json.RawMessage, who string) error {
	ref, err := storeSettingSecret(q, target, key, value)
	if err != nil {
		return err
	}
	return upsertSetting(q, target, key, ref, who)
}

// removeSettingOverride deletes one scope's override and, for a secret key, its secret, reporting whether an override
// was there.
func removeSettingOverride(q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, key string) (bool, error) {
	def, _ := reg.Def(key)
	return dropSetting(q, target, key, def.Secret)
}

// DropOmSettingOverride deletes one scope's stored value for a key and the key's setting secret, whether or not the
// key is registered, reporting whether a value was stored.
func DropOmSettingOverride(q *reform.Querier, target OmSettingTarget, key string) (bool, error) {
	return dropSetting(q, target, key, true)
}

// dropSetting deletes one scope's stored value for a key and, when secret is set, the key's setting secret.
func dropSetting(q *reform.Querier, target OmSettingTarget, key string, secret bool) (bool, error) {
	res, err := deleteSettingRow(q, target, key)
	if err != nil {
		return false, fmt.Errorf("failed to delete setting: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to delete setting: %w", err)
	}
	if secret {
		err = deleteSettingSecret(q, target, key)
		if err != nil {
			return false, err
		}
	}
	return n > 0, nil
}

// omSettingScopeLockClass is the advisory lock class of settings scopes.
const omSettingScopeLockClass = 0x4f4d5354

// LockOmSettingWrites locks scopes for a settings write in the order every other writer uses: the clusters and projects
// first, then the scopes, a cluster before a project before the global one.
func LockOmSettingWrites(q *reform.Querier, targets ...OmSettingTarget) error {
	sorted := slices.Clone(targets)
	order := []OmSettingScope{OmSettingCluster, OmSettingProject, OmSettingGlobal}
	slices.SortFunc(sorted, func(a, b OmSettingTarget) int {
		return cmp.Or(slices.Index(order, a.scope)-slices.Index(order, b.scope),
			cmp.Compare(a.ClusterID(), b.ClusterID()), cmp.Compare(a.ProjectID(), b.ProjectID()))
	})
	for _, target := range sorted {
		err := lockSettingOwner(q, target)
		if err != nil {
			return err
		}
	}
	for _, target := range sorted {
		err := LockOmSettingScope(q, target)
		if err != nil {
			return err
		}
	}
	return nil
}

// lockSettingOwner keeps the project or cluster of a scope until the transaction ends.
func lockSettingOwner(q *reform.Querier, target OmSettingTarget) error {
	switch target.scope {
	case OmSettingProject:
		live, err := ShareLiveOmProject(q, *target.projectID)
		if err != nil {
			return err
		}
		if !live {
			return NewInvalidArgumentError("project '%s' is not a live project", *target.projectID)
		}
	case OmSettingCluster:
		_, err := q.Exec("SELECT 1 FROM om_clusters WHERE id = $1 FOR KEY SHARE", *target.clusterID)
		if err != nil {
			return fmt.Errorf("failed to lock cluster %s: %w", *target.clusterID, err)
		}
	case OmSettingGlobal:
	}
	return nil
}

// LockOmSettingScope takes a transaction-scoped advisory lock on one settings scope, which serializes the changes at
// that scope.
func LockOmSettingScope(q *reform.Querier, target OmSettingTarget) error {
	var key string
	switch target.scope {
	case OmSettingProject:
		key = "project:" + *target.projectID
	case OmSettingCluster:
		key = "cluster:" + *target.clusterID
	case OmSettingGlobal:
		key = "global"
	}
	_, err := q.Exec("SELECT pg_advisory_xact_lock($1, hashtext($2))", omSettingScopeLockClass, key)
	if err != nil {
		return fmt.Errorf("failed to lock the settings scope: %w", err)
	}
	return nil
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
		err := LockOmSettingWrites(tx.Querier, target)
		if err != nil {
			return err
		}
		removed, err = removeSettingOverride(tx.Querier, reg, target, key)
		if err != nil || !removed {
			return err
		}
		return recordSettingsChange(tx.Querier, reg, target, principal, who, "delete", []string{key}, nil)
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

// recordSettingsChange ends a settings write: it writes one succeeded settings_change operation, with params holding the
// verb, keys, removed keys and scope and never a value, then runs what the registry has for a change.
func recordSettingsChange(
	q *reform.Querier, reg *OmSettingsRegistry, target OmSettingTarget, principal json.RawMessage, who, verb string, keys, removedKeys []string,
) error {
	err := insertSettingsChange(q, target, principal, who, verb, keys, removedKeys)
	if err != nil {
		return err
	}
	return reg.runChanged(q, slices.Concat(keys, removedKeys))
}

// insertSettingsChange writes the settings_change operation of a write at one scope.
func insertSettingsChange(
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

// OmScopedSetting is a new value of one setting at one scope, or nil to remove what the scope sets.
type OmScopedSetting struct {
	Target OmSettingTarget
	Value  json.RawMessage
}

// SetOmSettingAtScopes writes one setting that is not secret at several scopes that the caller locked, records each scope
// that changed, and runs what the registry has for a change once, when all are written; it returns whether one changed.
func SetOmSettingAtScopes(q *reform.Querier, reg *OmSettingsRegistry, who, key string, changes []OmScopedSetting) (bool, error) {
	err := refuseConvergingKey(reg, key)
	if err != nil {
		return false, err
	}
	keys := []string{key}
	changed := false
	for _, change := range changes {
		stored, err := OmStoredSetting(q, change.Target, key)
		if err != nil {
			return false, err
		}
		verb := "update"
		switch {
		case change.Value == nil && stored == nil, change.Value != nil && sameJSON(stored, change.Value):
			continue
		case change.Value == nil:
			verb = "delete"
			_, err = removeSettingOverride(q, reg, change.Target, key)
		default:
			values := map[string]json.RawMessage{key: change.Value}
			_, err = reg.validateValues(change.Target.scope, values)
			if err != nil {
				return false, err
			}
			err = writeSettingValues(q, reg, change.Target, who, keys, values)
		}
		if err != nil {
			return false, err
		}
		err = insertSettingsChange(q, change.Target, nil, who, verb, keys, nil)
		if err != nil {
			return false, err
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	return true, reg.runChanged(q, keys)
}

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

package om

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// storageKeyItemPurpose is the purpose of the owned items that say where a typed storage key may be, which a release,
// an uninstall and an abandoned operation leave open, as only a step on the host shows that a key is gone.
const storageKeyItemPurpose = "pbm_storage_key"

// The owned items of a member with a typed storage key, by natural key.
const (
	storageKeyItemCredential = "credential"
	storageKeyItemVariables  = "variables"
	storageKeyItemDropIn     = "drop_in"
	// The replaced key, which a member keeps until the new one is proven.
	storageKeyItemPrevious = "previous"
)

// storageKeyItemsInUse are the items a put makes, all of which name the key in place.
var storageKeyItemsInUse = []string{storageKeyItemCredential, storageKeyItemVariables, storageKeyItemDropIn}

// pbmHostItemPurposes are the purposes of what a backup operation leaves on a member's host.
var pbmHostItemPurposes = []string{pbmItemPurpose, storageKeyItemPurpose}

// placedStorageKey is a typed key that is or may be on a host, by the id of its om_secrets row, which it outlives.
type placedStorageKey struct {
	KeyRef    string                 `json:"key_ref"`
	Scope     models.OmSettingSource `json:"scope,omitempty"`
	StorageID string                 `json:"storage_id,omitempty"`
	// ProjectID and ProjectName are the project a key of that scope was typed for.
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
}

// storageKeyItemSpec is the spec of a storage key item.
type storageKeyItemSpec struct {
	Host   string `json:"host"`
	NodeID string `json:"node_id"`
	// Key is the key the last step that told found in place.
	Key *placedStorageKey `json:"key,omitempty"`
	// Pending are the keys of the steps sent since, any of which may be in place instead.
	Pending []placedStorageKey `json:"pending,omitempty"`
	// ProvenRef is the key pbm-agent was last proven to run with.
	ProvenRef string `json:"proven_ref,omitempty"`
}

// keys returns every key the item names, the one found in place first.
func (s storageKeyItemSpec) keys() []placedStorageKey {
	var keys []placedStorageKey
	if s.Key != nil {
		keys = append(keys, *s.Key)
	}
	return append(keys, s.Pending...)
}

// with returns the spec with the item naming the keys as well.
func (s storageKeyItemSpec) with(keys ...placedStorageKey) storageKeyItemSpec {
	for _, key := range keys {
		_, named := findStorageKey(s.keys(), key.KeyRef)
		switch {
		case named:
		case s.Key == nil:
			s.Key = &key
		default:
			s.Pending = append(slices.Clone(s.Pending), key)
		}
	}
	return s
}

// findStorageKey returns the first of the keys with the id.
func findStorageKey(keys []placedStorageKey, keyRef string) (placedStorageKey, bool) {
	i := slices.IndexFunc(keys, func(key placedStorageKey) bool { return key.KeyRef == keyRef })
	if i < 0 {
		return placedStorageKey{}, false
	}
	return keys[i], true
}

// storageKeyItem is a member's live storage key item, or a new one when row is nil.
type storageKeyItem struct {
	row  *models.OmOwnedItem
	spec storageKeyItemSpec
}

// memberStorageKeyItems returns a member's live storage key items by natural key, locked.
func memberStorageKeyItems(tx *reform.TX, clusterID, memberID string) (map[string]storageKeyItem, error) {
	rows, err := tx.SelectAllFrom(models.OmOwnedItemTable,
		"WHERE cluster_id = $1 AND member_id = $2 AND purpose = $3 AND state <> $4 FOR UPDATE",
		clusterID, memberID, storageKeyItemPurpose, models.OmOwnedRemoved)
	if err != nil {
		return nil, fmt.Errorf("failed to read the storage key items of member %s: %w", memberID, err)
	}
	members, err := decodeStorageKeyItems(rows)
	if err != nil {
		return nil, err
	}
	return members[memberID], nil
}

// decodeStorageKeyItems returns the storage key items of the rows by member id and natural key.
func decodeStorageKeyItems(rows []reform.Struct) (map[string]map[string]storageKeyItem, error) {
	members := map[string]map[string]storageKeyItem{}
	for _, r := range rows {
		item, err := decodeStorageKeyItem(r)
		if err != nil {
			return nil, err
		}
		memberID := *item.row.MemberID
		if members[memberID] == nil {
			members[memberID] = map[string]storageKeyItem{}
		}
		members[memberID][item.row.NaturalKey] = item
	}
	return members, nil
}

// decodeStorageKeyItem returns the storage key item of the row.
func decodeStorageKeyItem(row reform.Struct) (storageKeyItem, error) {
	item := storageKeyItem{row: row.(*models.OmOwnedItem)} //nolint:forcetypeassert
	err := json.Unmarshal(item.row.Spec, &item.spec)
	if err != nil {
		return item, fmt.Errorf("failed to decode the storage key item %s: %w", item.row.ID, err)
	}
	return item, nil
}

// storageKeyOwner returns the scope and the project a typed storage key belongs to, or nil when PMM does not have the key any more.
func storageKeyOwner(q *reform.Querier, keyRef string) (*placedStorageKey, error) {
	key := placedStorageKey{KeyRef: keyRef}
	err := q.QueryRow("SELECT CASE WHEN s.cluster_id IS NOT NULL THEN $2 WHEN s.project_id IS NOT NULL THEN $3 ELSE $4 END, "+
		"COALESCE(p.id::text, ''), COALESCE(p.name, '') FROM om_secrets s LEFT JOIN om_projects p ON p.id = s.project_id WHERE s.id = $1",
		keyRef, models.OmSettingSourceCluster, models.OmSettingSourceProject, models.OmSettingSourceGlobal).
		Scan(&key.Scope, &key.ProjectID, &key.ProjectName)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the scope of storage key %s: %w", keyRef, err)
	}
	return &key, nil
}

// setAsideStorageKeyItems gives a member's items of another host a name of their own, so that they stay open for that host.
func setAsideStorageKeyItems(tx *reform.TX, items map[string]storageKeyItem, nodeID string) error {
	for naturalKey, item := range items {
		if item.spec.NodeID == nodeID {
			continue
		}
		delete(items, naturalKey)
		if strings.Contains(naturalKey, "@") {
			continue
		}
		item.row.NaturalKey = naturalKey + "@" + item.row.ID
		err := tx.Update(item.row)
		if err != nil {
			return fmt.Errorf("failed to set the storage key item %s aside: %w", item.row.ID, err)
		}
	}
	return nil
}

// storeStorageKeyItem writes a member's storage key item in the given state.
func storeStorageKeyItem(
	tx *reform.TX, op *models.OmOperation, clusterID string, member pbmMember, naturalKey string, item storageKeyItem, state models.OmOwnedItemState,
) error {
	item.spec.Host, item.spec.NodeID = member.Host, member.NodeID
	spec := encodeJSON(item.spec)
	var err error
	if item.row != nil {
		item.row.State, item.row.Spec = state, spec
		err = tx.Update(item.row)
	} else {
		kind := "file"
		if naturalKey == storageKeyItemDropIn {
			kind = "unit_dropin"
		}
		err = tx.Insert(&models.OmOwnedItem{
			ID: uuid.NewString(), ClusterID: clusterID, MemberID: &member.MemberID, Kind: kind, NaturalKey: naturalKey,
			Action: models.OmOwnedCreated, Purpose: storageKeyItemPurpose, State: state, Spec: spec,
			OnRelease: models.OmOnReleaseAsk, CreatedByOperation: op.ID,
		})
	}
	if err != nil {
		return fmt.Errorf("failed to record the storage key item %s of member %s: %w", naturalKey, member.MemberID, err)
	}
	return nil
}

// planStorageKeyItems records, before a storage key step is sent, what it may leave on the member, and returns the key the member
// was last proven to use for the plan's storage, if any.
func planStorageKeyItems(tx *reform.TX, op *models.OmOperation, params pbmParams, member pbmMember) (string, error) {
	items, err := memberStorageKeyItems(tx, params.ClusterID, member.MemberID)
	if err != nil {
		return "", err
	}
	err = setAsideStorageKeyItems(tx, items, member.NodeID)
	if err != nil {
		return "", err
	}
	plan := params.Keys
	credential, previous := items[storageKeyItemCredential].spec, items[storageKeyItemPrevious]
	proven, found := findStorageKey(append(credential.keys(), previous.spec.keys()...), credential.ProvenRef)
	if plan.Action == storageKeyTidy {
		if proven.StorageID != plan.StorageID {
			return "", nil
		}
		return proven.KeyRef, nil
	}
	key := placedStorageKey{KeyRef: plan.KeyRef, Scope: plan.Scope, StorageID: plan.StorageID}
	if plan.Action == storageKeyPut {
		owner, err := storageKeyOwner(tx.Querier, plan.KeyRef)
		if err != nil {
			return "", err
		}
		if owner != nil {
			key.ProjectID, key.ProjectName = owner.ProjectID, owner.ProjectName
			err = keepStorageKeyID(tx.Querier, plan.KeyRef)
			if err != nil {
				return "", err
			}
		}
	}
	for _, naturalKey := range storageKeyItemsInUse {
		item, ok := items[naturalKey]
		if plan.Action == storageKeyRemove && !ok {
			continue
		}
		if plan.Action == storageKeyPut {
			// A key of the same id for another storage takes the place of what was known of it.
			item.spec.Pending = append(slices.DeleteFunc(item.spec.Pending, func(k placedStorageKey) bool { return k.KeyRef == key.KeyRef }), key)
		}
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, naturalKey, item, models.OmOwnedPlanned)
		if err != nil {
			return "", err
		}
	}
	if !found || proven.StorageID != plan.StorageID {
		return "", nil
	}
	if plan.Check && proven.KeyRef != plan.KeyRef {
		previous.spec = previous.spec.with(proven)
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, storageKeyItemPrevious, previous, models.OmOwnedPlanned)
	}
	return proven.KeyRef, err
}

// settleStorageKeyItems records what a finished storage key step says is on the member, done meaning that the plan's
// action is, and leaves the items as they were planned when it says nothing PMM can rely on.
func settleStorageKeyItems(
	tx *reform.TX, op *models.OmOperation, params pbmParams, member pbmMember, result *storageKeyResult, reason string, done bool,
) error {
	if !done && !storageKeyResultCounts(result, reason) {
		return nil
	}
	if done && params.Keys.Action == storageKeyRemove {
		return recordStorageKeyRemoval(tx, op, params.ClusterID, member)
	}
	items, err := memberStorageKeyItems(tx, params.ClusterID, member.MemberID)
	if err != nil {
		return err
	}
	previous, kept := items[storageKeyItemPrevious]
	if done && params.Keys.Action == storageKeyTidy && kept {
		// It says nothing of whether the key in place works.
		previous.row.RemovedByOperation = &op.ID
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, storageKeyItemPrevious, previous, models.OmOwnedRemoved)
	}
	if err != nil || (done && params.Keys.Action == storageKeyTidy && result.Previous == previousKeyNone) {
		return err
	}
	credential := items[storageKeyItemCredential].spec
	// The last one sent says which storage a key is for.
	inPlace, known := findStorageKey(append(slices.Clone(credential.Pending), append(credential.keys(), previous.spec.keys()...)...), result.KeyRef)
	if !known {
		return nil
	}
	returned := result.Previous == previousKeyRestored || result.Previous == previousKeyRestoredRefused
	replaced := slices.DeleteFunc(credential.keys(), func(key placedStorageKey) bool { return key.KeyRef == result.KeyRef })
	switch {
	case done:
	case returned && kept:
		previous.row.RemovedByOperation = &op.ID
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, storageKeyItemPrevious, previous, models.OmOwnedRemoved)
	case !returned && len(replaced) > 0:
		// Nothing says that the host is free of the keys the one in place followed.
		previous.spec = previous.spec.with(replaced...)
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, storageKeyItemPrevious, previous, models.OmOwnedPlanned)
	}
	if err != nil {
		return err
	}
	for _, naturalKey := range storageKeyItemsInUse {
		item := items[naturalKey]
		item.spec.Key, item.spec.Pending = &inPlace, nil
		if (done && params.Keys.Action != storageKeyTidy) || (reason == pbmReasonKeyLeftover && params.Keys.Action == storageKeyPut) {
			item.spec.ProvenRef = result.KeyRef
		}
		err = storeStorageKeyItem(tx, op, params.ClusterID, member, naturalKey, item, models.OmOwnedPresent)
		if err != nil {
			return err
		}
	}
	if !done || params.Keys.Action == storageKeyTidy {
		return nil
	}
	return closeStorageKeyItems(tx, op, params.ClusterID, member.NodeID, member.MemberID)
}

// storageKeyResultCounts reports whether a failed storage key step says what is on the member.
func storageKeyResultCounts(result *storageKeyResult, reason string) bool {
	return result != nil && reason != "" && reason != pbmReasonInvalidResult && reason != pbmReasonNoOutcome &&
		slices.Contains([]string{previousKeyNone, previousKeyRestored, previousKeyRestoredRefused}, result.Previous)
}

// recordStorageKeyRemoval marks the storage key items of a member's host removed, and records the removal when there were none, as
// a scan from before it can still show the key.
func recordStorageKeyRemoval(tx *reform.TX, op *models.OmOperation, clusterID string, member pbmMember) error {
	var recorded bool
	err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_owned_items WHERE purpose = $1 AND state <> $2 AND spec->>'node_id' = $3)",
		storageKeyItemPurpose, models.OmOwnedRemoved, member.NodeID).Scan(&recorded)
	if err != nil {
		return fmt.Errorf("failed to read the storage key items of node %s: %w", member.NodeID, err)
	}
	if recorded {
		return closeStorageKeyItems(tx, op, clusterID, member.NodeID, "")
	}
	err = tx.Insert(&models.OmOwnedItem{
		ID: uuid.NewString(), ClusterID: clusterID, MemberID: &member.MemberID, Kind: "file", NaturalKey: storageKeyItemCredential,
		Action: models.OmOwnedCreated, Purpose: storageKeyItemPurpose, State: models.OmOwnedRemoved,
		Spec:      encodeJSON(storageKeyItemSpec{Host: member.Host, NodeID: member.NodeID}),
		OnRelease: models.OmOnReleaseAsk, CreatedByOperation: op.ID, RemovedByOperation: &op.ID,
	})
	if err != nil {
		return fmt.Errorf("failed to record that the storage key was removed from member %s: %w", member.MemberID, err)
	}
	return nil
}

// closeStorageKeyItems marks the storage key items of a host removed, whichever cluster recorded them, as a host has one backup
// agent; those of the key in use on the member inUseBy stay.
func closeStorageKeyItems(tx *reform.TX, op *models.OmOperation, clusterID, nodeID, inUseBy string) error {
	// An operation is named only on the items of its own cluster.
	_, err := tx.Exec(
		"UPDATE om_owned_items SET state = $1, removed_by_operation = CASE WHEN cluster_id = $2 THEN $3::uuid END, updated_at = now() "+
			"WHERE purpose = $4 AND state <> $1 AND spec->>'node_id' = $5 "+
			"AND NOT (cluster_id = $2 AND member_id::text = $6 AND natural_key = ANY($7))",
		models.OmOwnedRemoved, clusterID, op.ID, storageKeyItemPurpose, nodeID, inUseBy, pq.Array(storageKeyItemsInUse))
	if err != nil {
		return fmt.Errorf("failed to mark the storage key items of node %s removed: %w", nodeID, err)
	}
	return nil
}

// storageKeyMayBeOn reports whether a typed storage key may be on one of the given members' hosts.
func storageKeyMayBeOn(q *reform.Querier, clusterID string, members []pbmMember) (bool, error) {
	records, err := readStorageKeyRecords(q, clusterID)
	return slices.ContainsFunc(members, func(m pbmMember) bool { return m.HostStep && len(records.items[m.MemberID]) > 0 }), err
}

// storageKeyUse is which typed keys the members of a storage key plan have, by PMM's records.
type storageKeyUse struct {
	// onNew counts the members proven to use the plan's key alone.
	onNew int
	// allOnFormer says that every member is proven to use the same other key alone.
	allOnFormer bool
	// former says that a member may have another key than the plan's.
	former bool
}

// readStorageKeyUse reads what the members of an operation's storage key plan have.
func readStorageKeyUse(q *reform.Querier, params pbmParams) (storageKeyUse, error) {
	var use storageKeyUse
	rows, err := q.SelectAllFrom(models.OmOwnedItemTable, "WHERE cluster_id = $1 AND purpose = $2 AND state <> $3",
		params.ClusterID, storageKeyItemPurpose, models.OmOwnedRemoved)
	if err != nil {
		return use, fmt.Errorf("failed to read the storage key items of cluster %s: %w", params.ClusterID, err)
	}
	members, err := decodeStorageKeyItems(rows)
	if err != nil {
		return use, err
	}
	alone := map[string]int{}
	for _, memberID := range params.Keys.Members {
		refs := map[string]bool{}
		for _, item := range members[memberID] {
			for _, key := range item.spec.keys() {
				refs[key.KeyRef] = true
				use.former = use.former || key.KeyRef != params.Keys.KeyRef
			}
		}
		credential := members[memberID][storageKeyItemCredential]
		if len(refs) == 1 && credential.spec.Key != nil && credential.spec.ProvenRef == credential.spec.Key.KeyRef &&
			credential.row.State == models.OmOwnedPresent {
			alone[credential.spec.ProvenRef]++
		}
	}
	use.onNew = alone[params.Keys.KeyRef]
	use.allOnFormer = use.onNew == 0 && len(alone) == 1 && slices.Contains(slices.Collect(maps.Values(alone)), len(params.Keys.Members))
	return use, nil
}

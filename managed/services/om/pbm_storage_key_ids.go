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
	"io"
	"maps"
	"slices"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

var errNoAccessKeyID = errors.New("the stored storage key has no readable access key id")

// accessKeyIDOf returns the access key id of a stored storage key; its error quotes nothing of the key.
func accessKeyIDOf(payload models.OmSecretPayload) (models.OmStorageAccessKeyID, error) {
	var key struct {
		AccessKeyID models.OmStorageAccessKeyID `json:"access_key_id"`
	}
	err := json.Unmarshal([]byte(payload), &key)
	if err != nil || key.AccessKeyID == "" {
		return "", errNoAccessKeyID
	}
	return key.AccessKeyID, nil
}

// keepStorageKeyID keeps the access key id of a stored key that is about to be sent to a host, encrypted, so that PMM can tell
// whether another key is the same one after it deleted this one.
func keepStorageKeyID(q *reform.Querier, keyRef string) error {
	secret, err := models.FindOmSecretByID(q, keyRef)
	if err != nil {
		return fmt.Errorf("failed to read storage key %s: %w", keyRef, err)
	}
	id, err := accessKeyIDOf(secret.Payload)
	if err != nil {
		return fmt.Errorf("failed to read storage key %s: %w", keyRef, err)
	}
	_, err = q.Exec("INSERT INTO om_storage_key_ids (key_ref, access_key_id) VALUES ($1, $2) ON CONFLICT DO NOTHING", keyRef, id)
	if err != nil {
		return fmt.Errorf("failed to keep the id of storage key %s: %w", keyRef, err)
	}
	return nil
}

// dropStorageKeyIDs deletes the access key ids of keys that a person said are replaced and that no record of a host names.
func dropStorageKeyIDs(q *reform.Querier) error {
	_, err := q.Exec("DELETE FROM om_storage_key_ids k WHERE EXISTS (SELECT 1 FROM om_storage_key_answers a WHERE a.key_ref = k.key_ref) "+
		"AND NOT EXISTS (SELECT 1 FROM om_owned_items i WHERE i.purpose = $1 AND i.state <> $2 AND (i.spec #>> '{key,key_ref}' = k.key_ref::text "+
		"OR i.spec->'pending' @> jsonb_build_array(jsonb_build_object('key_ref', k.key_ref::text))))",
		storageKeyItemPurpose, models.OmOwnedRemoved)
	if err != nil {
		return fmt.Errorf("failed to delete the ids of replaced storage keys: %w", err)
	}
	return nil
}

// storageKeyIDs are the access key ids PMM can compare storage keys by, for use inside PMM only.
type storageKeyIDs struct {
	// stored are the keys PMM has, also proposed ones.
	stored map[string]bool
	// access are the access key ids by the id PMM gave the key, without those that cannot be read.
	access map[string]models.OmStorageAccessKeyID
}

// Format implements fmt.Formatter, so no verb prints the access key ids.
func (storageKeyIDs) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedCredentials)
}

// readStorageKeyIDs reads the access key ids of the keys PMM has and of those it sent to hosts.
func readStorageKeyIDs(q *reform.Querier, l *logrus.Entry) (storageKeyIDs, error) {
	ids := storageKeyIDs{stored: map[string]bool{}, access: map[string]models.OmStorageAccessKeyID{}}
	var payload models.OmSecretPayload
	err := eachStorageKey(q, &payload, func(ref string, err error) {
		ids.stored[ref] = true
		var id models.OmStorageAccessKeyID
		if err == nil {
			id, err = accessKeyIDOf(payload)
		}
		if err != nil {
			l.WithField("key_ref", ref).Warn("cannot compare a stored storage key with the others")
			return
		}
		ids.access[ref] = id
	}, "SELECT id, payload FROM om_secrets WHERE purpose = 'setting' AND discriminator = $1", backupCredentialsKey)
	if err != nil {
		return ids, err
	}
	var kept models.OmStorageAccessKeyID
	err = eachStorageKey(q, &kept, func(ref string, err error) {
		if err != nil {
			l.WithField("key_ref", ref).Warn("cannot compare a storage key on hosts with the others")
			return
		}
		ids.access[ref] = kept
	}, "SELECT key_ref, access_key_id FROM om_storage_key_ids")
	return ids, err
}

// eachStorageKey calls fn for each key of a query, with its encrypted value in dst or the error of reading that one.
func eachStorageKey(q *reform.Querier, dst any, fn func(ref string, err error), query string, args ...any) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return fmt.Errorf("failed to read the storage key ids: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var ref string
		err = rows.Scan(&ref, dst)
		fn(ref, err)
	}
	err = rows.Err()
	if err != nil {
		return fmt.Errorf("failed to read the storage key ids: %w", err)
	}
	return nil
}

// addTo adds to each placed key that PMM does not have any more which others are the same key, and which may be.
func (ids storageKeyIDs) addTo(placed map[string]*placedKey) {
	refs := map[string]bool{}
	maps.Copy(refs, ids.stored)
	for ref := range placed {
		refs[ref] = true
	}
	for ref, key := range placed {
		if key.exists {
			continue
		}
		own, known := ids.access[ref]
		for _, other := range slices.Sorted(maps.Keys(refs)) {
			id, otherKnown := ids.access[other]
			switch {
			case other == ref:
			case known && otherKnown:
				if id == own {
					key.same = append(key.same, other)
					key.sameStored = key.sameStored || ids.stored[other]
				}
			case ids.stored[other]:
				key.maybeStored = true
			case placed[other].answeredBy == nil:
				key.maybeSame = append(key.maybeSame, other)
			}
		}
	}
}

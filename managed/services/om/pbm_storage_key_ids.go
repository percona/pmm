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
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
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

// storageKeyIdentity is what tells one key at a storage provider from another, for use inside PMM only.
type storageKeyIdentity struct {
	accessKeyID models.OmStorageAccessKeyID
	// endpoint is the provider's address, empty for AWS and nil when PMM does not know it.
	endpoint *string
}

// Format implements fmt.Formatter, so no verb prints the access key id.
func (storageKeyIdentity) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedCredentials)
}

// mayBe reports whether two keys can be the same one, and is whether they are: another provider can use the same access key id.
func (k storageKeyIdentity) mayBe(other storageKeyIdentity) (bool, bool) {
	if k.accessKeyID != other.accessKeyID {
		return false, false
	}
	return true, k.endpoint != nil && other.endpoint != nil && *k.endpoint == *other.endpoint
}

// The providers of the AWS partitions whose keys are none of the other AWS regions.
const (
	awsChina  = "amazonaws.com.cn"
	awsEurope = "amazonaws.eu"
)

// awsDomains are the domains of AWS endpoints, with the provider each is.
var awsDomains = map[string]string{
	".amazonaws.com": "", ".api.aws": "", ".amazonaws.com.cn": awsChina, ".api.amazonwebservices.com.cn": awsChina,
	".amazonaws.eu": awsEurope, ".api.amazonwebservices.eu": awsEurope,
}

// isAWS reports whether a provider is one of AWS.
func isAWS(provider string) bool {
	return provider == "" || provider == awsChina || provider == awsEurope
}

// storageKeyProvider returns the address that tells one storage provider from another, empty for AWS and nil when it cannot be read.
func storageKeyProvider(endpoint string) *string {
	if endpoint == "" {
		return new("")
	}
	address, err := url.Parse(endpoint)
	if err != nil {
		return nil
	}
	host, port := strings.TrimSuffix(strings.ToLower(address.Hostname()), "."), address.Port()
	for domain, provider := range awsDomains {
		if strings.HasSuffix(host, domain) {
			return new(provider)
		}
	}
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[strings.ToLower(address.Scheme)]
	}
	if host == "" || port == "" {
		return nil
	}
	return new(net.JoinHostPort(host, port))
}

// storedStorageKeys selects the storage keys PMM has with their endpoint, which is of the storage a proposed key came with or of the
// storage of the key's scope, and whether that storage is known.
const storedStorageKeys = "SELECT s.id, s.payload, COALESCE(v.storage #>> '{s3,endpoint}', ''), v.storage IS NOT NULL FROM om_secrets s " +
	"LEFT JOIN om_operations o ON o.id = s.operation_id " +
	"LEFT JOIN om_settings t ON t.key = $1 AND t.cluster_id IS NOT DISTINCT FROM COALESCE(s.cluster_id, o.cluster_id) " +
	"AND t.project_id IS NOT DISTINCT FROM s.project_id " +
	"CROSS JOIN LATERAL (SELECT COALESCE(o.params #> '{configure,proposal,storage}', t.value) AS storage) v " +
	"WHERE s.purpose = 'setting' AND s.discriminator = $2"

// keepStorageKeyID keeps the access key id of a stored key that hosts are to get, encrypted, and its provider, so that PMM can tell
// whether another key is the same one after it deleted this one.
func keepStorageKeyID(q *reform.Querier, keyRef string) error {
	var identity storageKeyIdentity
	unread := models.ErrNotFound
	err := eachStorageKey(q, scanStoredKey, func(_ string, key storageKeyIdentity, err error) {
		identity, unread = key, err
	}, storedStorageKeys+" AND s.id = $3", backupStorageKey, backupCredentialsKey, keyRef)
	err = cmp.Or(err, unread)
	if err != nil {
		return fmt.Errorf("failed to read storage key %s: %w", keyRef, err)
	}
	_, err = q.Exec("INSERT INTO om_storage_key_ids (key_ref, access_key_id, endpoint) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		keyRef, identity.accessKeyID, identity.endpoint)
	if err != nil {
		return fmt.Errorf("failed to keep the id of storage key %s: %w", keyRef, err)
	}
	return nil
}

// dropStorageKeyIDs deletes the access key ids of keys that no record of a host names and that a person said are replaced, or that
// PMM deleted before a step put them anywhere.
func dropStorageKeyIDs(q *reform.Querier) error {
	_, err := q.Exec("DELETE FROM om_storage_key_ids k WHERE (EXISTS (SELECT 1 FROM om_storage_key_answers a WHERE a.key_ref = k.key_ref) "+
		"OR NOT EXISTS (SELECT 1 FROM om_secrets s WHERE s.id = k.key_ref) AND NOT EXISTS (SELECT 1 FROM om_operations o "+
		"JOIN om_operation_steps s ON s.operation_id = o.id AND s.step = $3 WHERE o.kind = $4 AND o.params #>> '{keys,key_ref}' = k.key_ref::text)) "+
		"AND NOT EXISTS (SELECT 1 FROM om_owned_items i WHERE i.purpose = $1 AND i.state <> $2 AND (i.spec #>> '{key,key_ref}' = k.key_ref::text "+
		"OR i.spec->'pending' @> jsonb_build_array(jsonb_build_object('key_ref', k.key_ref::text))))",
		storageKeyItemPurpose, models.OmOwnedRemoved, pbmStorageKeyStep, pbmConfigureKind)
	if err != nil {
		return fmt.Errorf("failed to delete the ids of replaced storage keys: %w", err)
	}
	return nil
}

// storageKeyIDs are what PMM can compare storage keys by, for use inside PMM only.
type storageKeyIDs struct {
	// stored are the keys PMM has, also proposed ones.
	stored map[string]bool
	// known are the identities by the id PMM gave the key, without those that cannot be read.
	known map[string]storageKeyIdentity
}

// Format implements fmt.Formatter, so no verb prints the access key ids.
func (storageKeyIDs) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedCredentials)
}

// readStorageKeyIDs reads the identities of the keys PMM has and of those it sent to hosts.
func readStorageKeyIDs(q *reform.Querier, l *logrus.Entry) (storageKeyIDs, error) {
	ids := storageKeyIDs{stored: map[string]bool{}, known: map[string]storageKeyIdentity{}}
	add := func(ref string, key storageKeyIdentity, err error) {
		if err != nil {
			l.WithField("key_ref", ref).Warn("cannot compare a storage key with the others")
			return
		}
		ids.known[ref] = key
	}
	err := eachStorageKey(q, scanKeptKey, add, "SELECT key_ref, access_key_id, endpoint FROM om_storage_key_ids")
	if err != nil {
		return ids, err
	}
	err = eachStorageKey(q, scanStoredKey, func(ref string, key storageKeyIdentity, err error) {
		ids.stored[ref] = true
		add(ref, key, err)
	}, storedStorageKeys, backupStorageKey, backupCredentialsKey)
	return ids, err
}

// eachStorageKey calls fn for each key of a query, with its identity or the error of reading that one.
func eachStorageKey(
	q *reform.Querier, scan func(*sql.Rows) (string, storageKeyIdentity, error), fn func(string, storageKeyIdentity, error), query string, args ...any,
) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return fmt.Errorf("failed to read the storage key ids: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		fn(scan(rows))
	}
	err = rows.Err()
	if err != nil {
		return fmt.Errorf("failed to read the storage key ids: %w", err)
	}
	return nil
}

// scanStoredKey reads a row of storedStorageKeys.
func scanStoredKey(rows *sql.Rows) (string, storageKeyIdentity, error) {
	var ref, endpoint string
	var payload models.OmSecretPayload
	var known bool
	err := rows.Scan(&ref, &payload, &endpoint, &known)
	if err != nil {
		return ref, storageKeyIdentity{}, err
	}
	var key storageKeyIdentity
	key.accessKeyID, err = accessKeyIDOf(payload)
	if known {
		key.endpoint = storageKeyProvider(endpoint)
	}
	return ref, key, err
}

// scanKeptKey reads a row of om_storage_key_ids; a value whose encryption key was given up reads as the envelope it is stored in.
func scanKeptKey(rows *sql.Rows) (string, storageKeyIdentity, error) {
	var ref string
	var key storageKeyIdentity
	err := rows.Scan(&ref, &key.accessKeyID, &key.endpoint)
	if err == nil && (key.accessKeyID == "" || encryption.HasEnvelopePrefix(key.accessKeyID.Reveal())) {
		err = errNoAccessKeyID
	}
	return ref, key, err
}

// addTo adds to each placed key whether PMM has it and, when not, which others are the same key and which may be; one that a person
// said is replaced counts only while a host may have it with the same secret.
func (ids storageKeyIDs) addTo(placed map[string]*placedKey) {
	refs := map[string]bool{}
	maps.Copy(refs, ids.stored)
	for ref, key := range placed {
		if key.answeredBy == nil || (len(key.items) > 0 && !key.secretChanged) {
			refs[ref] = true
		}
	}
	for ref, key := range placed {
		key.exists = ids.stored[ref]
		if key.exists {
			continue
		}
		own, known := ids.known[ref]
		key.secretCanChange = known && own.endpoint != nil && !isAWS(*own.endpoint)
		for _, other := range slices.Sorted(maps.Keys(refs)) {
			if other == ref {
				continue
			}
			may, is := true, false
			identity, otherKnown := ids.known[other]
			if known && otherKnown {
				may, is = own.mayBe(identity)
			}
			switch {
			case is:
				key.same = append(key.same, other)
				key.sameStored = key.sameStored || ids.stored[other]
			case may && ids.stored[other]:
				key.maybeStored = true
			case may:
				key.maybeSame = append(key.maybeSame, other)
			}
		}
	}
}

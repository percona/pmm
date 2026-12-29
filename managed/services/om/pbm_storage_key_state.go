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
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// factPbmHostStorageKeyRunning is the typed storage key pbm-agent runs with, from a scan.
const factPbmHostStorageKeyRunning = "pbm.host.storage_key_ref_running"

// pbmKeyRefAbsent is the id a scan gives where no typed storage key is named.
const pbmKeyRefAbsent = "absent"

// Reasons a configure state has for a storage key that is not on the members as PMM applied it.
const (
	pbmReasonKeyChangeUnfinished = "storage_change_unfinished"
	pbmReasonKeyReplaced         = "storage_key_replaced"
	pbmReasonKeyMissing          = "storage_key_missing"
	pbmReasonKeyNotRunning       = "storage_key_not_running"
)

// The texts of the reasons that name no host, as a viewer is not told which hosts may hold another key.
const (
	pbmKeyChangeUnfinishedText = "a change of the storage key did not finish on every member; apply the backup settings again, for which " +
		"every member has to be connected"
	pbmKeyReplacedText = "the storage key was replaced in PMM, but the members still have the one before; apply the backup settings, and do " +
		"not revoke the old key yet"
)

// storageKeyScanMargin is how much later than PMM's last record of a host a scan must be to change it, since the clock of the PMM
// Extensions server dates the start of the scan and a step can still run after it is recorded.
const storageKeyScanMargin = 2 * pbmStorageKeyStepLimit

// storageKeyLateWindow is how long after PMM recorded that a storage key was removed a step sent before that can still have put one.
const storageKeyLateWindow = 24 * time.Hour

// storageKeyReadsPerTick limits the hosts whose storage key records one tick compares to their scans.
const storageKeyReadsPerTick = 20

// hostStorageKey is what the last scan found of a typed storage key on a member's host.
type hostStorageKey struct {
	// known says that the scan could tell which files are there.
	known bool
	// files are the owned items the host has files of, by natural key.
	files []string
	// stored and running are the ids of the keys the files and pbm-agent name, empty when that is none or not known.
	stored  string
	running string
	// runsUnnamed says that pbm-agent runs with a typed key whose id is none.
	runsUnnamed bool
	// idle says that pbm-agent runs without a typed key, or does not run.
	idle bool
	// unread says that the scan could not be read.
	unread bool
	// ownFile says that the host has a storage key file a person made.
	ownFile   bool
	scannedAt time.Time
}

// hostStorageKeyOf reads what a member's scan says of the typed storage key.
func hostStorageKeyOf(facts map[string]any, scannedAt time.Time) hostStorageKey {
	keyRef := func(fact string) string {
		ref := factString(facts, fact)
		if !models.IsUUID(ref) {
			return ""
		}
		return ref
	}
	host := hostStorageKey{
		stored: keyRef(factPbmHostStorageKeyRef), running: keyRef(factPbmHostStorageKeyRunning), scannedAt: scannedAt,
		ownFile: factString(facts, factPbmHostStorageKeyFile) == pbmKeyFileOk,
	}
	unit, running := factString(facts, factPbmHostUnitActive), factString(facts, factPbmHostStorageKeyRunning)
	host.runsUnnamed = running != "" && running != pbmKeyRefAbsent && host.running == ""
	host.idle = running == pbmKeyRefAbsent || (running == "" && unit != "" && unit != "active")
	files, known := facts[factPbmHostStorageKeyItems].([]any)
	host.known = known
	for _, file := range files {
		name, _ := file.(string)
		host.files = append(host.files, name)
	}
	return host
}

// runsKey reports whether pbm-agent was seen to run with a typed storage key, which it keeps until it restarts.
func (h hostStorageKey) runsKey() bool {
	return h.running != "" || h.runsUnnamed
}

// memberStorageKey is how the storage key on a data-bearing member compares to the one PMM applied.
type memberStorageKey struct {
	member *models.OmClusterMember
	state  omv1.MemberStorageKeyState
	// ownFileIgnored says that a storage key file a person made is on the host while PMM's key is used.
	ownFileIgnored bool
	// replacedLeft says that a key that was replaced may still be on the host too.
	replacedLeft bool
	// noDropIn says that the unit drop-in that gives pbm-agent the key is not on the host, by the scan.
	noDropIn bool
	// unknownSince is when the host was last read, when that is long ago or the read could not tell; nil when PMM has no such time.
	unknownSince *time.Time
}

// steppable reports whether a configure has a step for the member, which needs its MongoDB service.
func (m memberStorageKey) steppable() bool {
	return m.member.ServiceID != nil
}

// clusterStorageKey is where the storage key of a managed cluster is, by PMM's records and the last scans.
type clusterStorageKey struct {
	// want is the key PMM applied, empty when the members are to have none.
	want    string
	records storageKeyRecords
	members []memberStorageKey
}

// readClusterStorageKey compares the storage key on each member to the one PMM applied, given the scans by member id; the newer of
// a scan and PMM's own record of the host counts.
func readClusterStorageKey(
	q *reform.Querier, store storageKeyStore, clusterID string, applied *models.AcceptedBackupConfig, scans map[string]hostStorageKey, now time.Time,
) (clusterStorageKey, error) {
	var key clusterStorageKey
	if applied != nil {
		key.want = applied.KeyRef
	}
	var err error
	key.records, err = store.recordsOf(q, clusterID)
	if err != nil {
		return key, err
	}
	for _, member := range key.records.members {
		if member.IsArbiter {
			continue
		}
		items, scan := key.records.items[member.ID], scans[member.ID]
		recordedAt := store.recordedAt[memberNode(member)]
		found := memberStorageKey{member: member, ownFileIgnored: scan.ownFile && key.want != ""}
		if scan.unread {
			found.state = omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
			if !recordedAt.IsZero() {
				found.unknownSince = &recordedAt
			}
			found.replacedLeft = slices.ContainsFunc(items, func(item storageKeyItem) bool { return !item.inUse() })
			key.members = append(key.members, found)
			continue
		}
		if scan.known && scan.scannedAt.After(recordedAt) {
			found.state = scan.stateFor(key.want)
			found.replacedLeft = slices.Contains(scan.files, storageKeyItemPrevious)
			found.noDropIn = !slices.Contains(scan.files, storageKeyItemDropIn)
		} else {
			found.state = recordedKeyState(key.want, items, !recordedAt.IsZero())
			found.replacedLeft = slices.ContainsFunc(items, func(item storageKeyItem) bool { return !item.inUse() })
		}
		if !scan.scannedAt.IsZero() && (!scan.known || now.Sub(scan.scannedAt) > pbmStaleAfter) {
			found.unknownSince = &scan.scannedAt
		}
		key.members = append(key.members, found)
	}
	return key, nil
}

// storageKeyStore is every live storage key item PMM has, of all clusters, and what tells which of them count on a host.
type storageKeyStore struct {
	items []storageKeyItem
	// managedNodes are the nodes of the live members of managed clusters that the items name, by member id.
	managedNodes map[string]string
	// recordedAt is when PMM last recorded something of the storage keys on a node, a removal too.
	recordedAt map[string]time.Time
}

// readStorageKeyStore reads what PMM has recorded of the storage keys on all hosts.
func readStorageKeyStore(q *reform.Querier) (storageKeyStore, error) {
	store := storageKeyStore{recordedAt: map[string]time.Time{}}
	rows, err := q.SelectAllFrom(models.OmOwnedItemTable, "WHERE purpose = $1 AND state <> $2 ORDER BY id", storageKeyItemPurpose, models.OmOwnedRemoved)
	if err != nil {
		return store, fmt.Errorf("failed to read the storage key items: %w", err)
	}
	for _, row := range rows {
		item, err := decodeStorageKeyItem(row)
		if err != nil {
			return store, err
		}
		store.items = append(store.items, item)
	}
	store.managedNodes, err = managedMemberNodes(q, store.items)
	if err != nil {
		return store, err
	}
	recorded, err := q.Query("SELECT spec->>'node_id', max(updated_at) FROM om_owned_items WHERE purpose = $1 GROUP BY 1", storageKeyItemPurpose)
	if err != nil {
		return store, fmt.Errorf("failed to read when the storage keys were recorded: %w", err)
	}
	defer recorded.Close() //nolint:errcheck
	for recorded.Next() {
		var nodeID string
		var at time.Time
		err = recorded.Scan(&nodeID, &at)
		if err != nil {
			return store, fmt.Errorf("failed to read when the storage keys were recorded: %w", err)
		}
		store.recordedAt[nodeID] = at
	}
	return store, recorded.Err()
}

// inUse reports whether the item is one of the key in place, not of a replaced one.
func (i storageKeyItem) inUse() bool {
	return i.kindOfFile() != storageKeyItemPrevious
}

// kindOfFile returns the natural key the item was made with, also after it was set aside.
func (i storageKeyItem) kindOfFile() string {
	name, _, _ := strings.Cut(i.row.NaturalKey, "@")
	return name
}

// stateFor returns how the host's storage key compares to the wanted one, by the scan.
func (h hostStorageKey) stateFor(want string) omv1.MemberStorageKeyState {
	inPlace := slices.Contains(h.files, storageKeyItemCredential)
	switch {
	case want == "" && len(h.files) == 0 && !h.runsKey() && !h.idle:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
	case want == "" && len(h.files) == 0 && !h.runsKey():
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_UNSPECIFIED
	case want == "":
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY
	case !inPlace:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_MISSING
	case h.stored != want:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY
	case h.running == want:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE
	case h.runsKey() || h.idle:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OVERRIDDEN
	default:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
	}
}

// recordedKeyState returns how a member's storage key compares to the wanted one, by PMM's live items of its host; seen says that
// PMM has a record of the host, also of a removed key.
func recordedKeyState(want string, items []storageKeyItem, seen bool) omv1.MemberStorageKeyState {
	var credential *storageKeyItem
	for _, item := range items {
		if slices.ContainsFunc(item.spec.keys(), func(key placedStorageKey) bool { return item.inUse() && key.KeyRef != want }) {
			return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY
		}
		if item.kindOfFile() == storageKeyItemCredential {
			credential = &item
		}
	}
	switch {
	case !seen:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
	case want == "":
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_UNSPECIFIED
	case credential == nil:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_MISSING
	case credential.spec.Key != nil && len(credential.spec.Pending) == 0 && credential.spec.ProvenRef == want &&
		credential.row.State == models.OmOwnedPresent:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE
	default:
		return omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_NOT_KNOWN
	}
}

// changeUnfinished reports whether PMM's records say that a member a configure reaches may have another key in place than the
// applied one.
func (c clusterStorageKey) changeUnfinished() bool {
	return slices.ContainsFunc(c.members, func(m memberStorageKey) bool {
		return m.steppable() && slices.ContainsFunc(c.records.items[m.member.ID], func(item storageKeyItem) bool {
			return item.inUse() && slices.ContainsFunc(item.spec.keys(), func(key placedStorageKey) bool { return key.KeyRef != c.want })
		})
	})
}

// hostsIn returns the sorted hosts of the members in one of the states that a configure reaches.
func (c clusterStorageKey) hostsIn(states ...omv1.MemberStorageKeyState) []string {
	var hosts []string
	for _, m := range c.members {
		if m.steppable() && slices.Contains(states, m.state) {
			hosts = append(hosts, m.member.Host)
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// gap returns why the applied key is not used by each member, or empty when that is not known to be so.
func (c clusterStorageKey) gap() (string, string) {
	if c.want == "" {
		return "", ""
	}
	missing := c.hostsIn(omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_MISSING, omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY)
	if len(missing) > 0 {
		return pbmReasonKeyMissing, fmt.Sprintf("the storage key PMM applied is missing on %s; apply the backup settings again", pbmNamedHosts(missing))
	}
	idle := c.hostsIn(omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OVERRIDDEN)
	if len(idle) > 0 {
		return pbmReasonKeyNotRunning, fmt.Sprintf("the storage key is stored on %s, but pbm-agent does not run with it; check pbm-agent there, "+
			"then apply the backup settings again", pbmNamedHosts(idle))
	}
	return "", ""
}

// storageKeyExists reports whether PMM still has the typed key with the id.
func storageKeyExists(q *reform.Querier, keyRef string) (bool, error) {
	owner, err := storageKeyOwner(q, keyRef)
	return owner != nil, err
}

// pbmConfigHasKeys reports whether a reduced configuration read from PBM names a storage key as set.
func pbmConfigHasKeys(facts map[string]any) bool {
	config, _ := facts[factPbmClusterConfig].(map[string]any)
	storage, _ := config["storage"].(map[string]any)
	secrets, _ := storage["secrets"].(map[string]any)
	return slices.Contains(slices.Collect(maps.Values(secrets)), any(pbmSecretSet))
}

// reconcileStorageKeys closes PMM's records of typed storage keys that a later scan shows to be gone from a host, whichever
// cluster recorded them, and opens one again whose key came back; what a scan cannot tell changes nothing.
func (s *ScanScheduler) reconcileStorageKeys(ctx context.Context) {
	if s.reader == nil {
		return
	}
	members, err := storageKeyMembersToRead(s.db.Querier, time.Now().Add(-storageKeyScanMargin), s.keysReconciled, s.keyReadsPerTick)
	if err != nil {
		s.l.WithError(err).Warn("failed to list the hosts with a storage key")
		return
	}
	s.keysReconciled = ""
	if len(members) == s.keyReadsPerTick {
		s.keysReconciled = members[len(members)-1].ID
	}
	for _, member := range members {
		if ctx.Err() != nil {
			return
		}
		l := s.l.WithFields(logrus.Fields{"cluster_id": member.ClusterID, "host": member.Host})
		facts, scannedAt, err := s.reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil {
			l.WithError(err).Warn("failed to read the storage key files of a member")
			continue
		}
		err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			return reconcileHostStorageKeys(tx, *member.NodeID, hostStorageKeyOf(facts, scannedAt))
		})
		if err != nil {
			l.WithError(err).Warn("failed to reconcile the storage key records of a member")
		}
	}
	err = dropStorageKeyIDs(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to clean up the storage key ids")
	}
}

// storageKeyMembersToRead returns, in the order of their ids and from after one, a number of live members of managed clusters on
// whose nodes PMM's records have a storage key since before the time, or had one until shortly before it.
func storageKeyMembersToRead(q *reform.Querier, before time.Time, after string, limit int) ([]*models.OmClusterMember, error) {
	rows, err := q.SelectAllFrom(models.OmClusterMemberTable,
		"WHERE removed_at IS NULL AND process = $1 AND cluster_id IN (SELECT id FROM om_clusters WHERE status = $2 AND removed_at IS NULL) "+
			"AND node_id IN (SELECT spec->>'node_id' FROM om_owned_items WHERE purpose = $3 AND updated_at < $5 "+
			"AND (state <> $4 OR updated_at > $6)) AND id::text > $7 ORDER BY id::text LIMIT $8",
		models.OmMemberMongod, models.OmClusterManaged, storageKeyItemPurpose, models.OmOwnedRemoved, before, before.Add(-storageKeyLateWindow),
		after, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to read the members with a storage key: %w", err)
	}
	members := make([]*models.OmClusterMember, len(rows))
	for i, row := range rows {
		members[i] = row.(*models.OmClusterMember) //nolint:forcetypeassert
	}
	return members, nil
}

// storageKeyChangesOn reports whether an operation that may change the storage key on the node runs, on any cluster with a live
// member or a storage key item there.
func storageKeyChangesOn(tx *reform.TX, nodeID string) (bool, error) {
	var changes bool
	err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations o WHERE o.kind = ANY($1) AND o.status IN ($2, $3) AND ("+
		"EXISTS (SELECT 1 FROM om_cluster_members m WHERE m.cluster_id = o.cluster_id AND m.removed_at IS NULL AND m.node_id = $4) OR "+
		"EXISTS (SELECT 1 FROM om_owned_items i WHERE i.cluster_id = o.cluster_id AND i.purpose = $5 AND i.state <> $6 AND i.spec->>'node_id' = $4)))",
		pq.Array([]string{pbmConfigureKind, pbmInstallKind, pbmUninstallKind, releaseKind}), models.OmOperationRunning, models.OmOperationCancelling,
		nodeID, storageKeyItemPurpose, models.OmOwnedRemoved).Scan(&changes)
	if err != nil {
		return false, fmt.Errorf("failed to look for operations that change the storage key on node %s: %w", nodeID, err)
	}
	return changes, nil
}

// reconcileHostStorageKeys closes the live storage key items of a node that the scan shows to be gone, or opens one when none is
// live and the scan shows a key PMM sent there, unless an operation may change the key there.
func reconcileHostStorageKeys(tx *reform.TX, nodeID string, host hostStorageKey) error {
	if !host.known {
		return nil
	}
	rows, err := tx.SelectAllFrom(models.OmOwnedItemTable, "WHERE purpose = $1 AND state <> $2 AND spec->>'node_id' = $3 ORDER BY id FOR UPDATE",
		storageKeyItemPurpose, models.OmOwnedRemoved, nodeID)
	if err != nil {
		return fmt.Errorf("failed to read the storage key items of node %s: %w", nodeID, err)
	}
	changes, err := storageKeyChangesOn(tx, nodeID)
	if err != nil || changes {
		return err
	}
	if len(rows) == 0 {
		return reopenStorageKeyItem(tx, nodeID, host)
	}
	for _, row := range rows {
		item, err := decodeStorageKeyItem(row)
		if err != nil {
			return err
		}
		if host.scannedAt.Before(item.row.UpdatedAt.Add(storageKeyScanMargin)) {
			continue
		}
		item, changed := item.settledByScan(host)
		if !changed {
			continue
		}
		item.row.Spec = encodeJSON(item.spec)
		err = tx.Update(item.row)
		if err != nil {
			return fmt.Errorf("failed to update the storage key item %s: %w", item.row.ID, err)
		}
	}
	return nil
}

// reopenStorageKeyItem opens the last record of the key that a scan later than every record of the node shows there, as a step
// that was thought lost can still put its key; a key PMM did not send is the host's own.
func reopenStorageKeyItem(tx *reform.TX, nodeID string, host hostStorageKey) error {
	ref := cmp.Or(host.stored, host.running)
	if ref == "" || (len(host.files) == 0 && !host.runsKey()) {
		return nil
	}
	rows, err := tx.SelectAllFrom(models.OmOwnedItemTable,
		"WHERE purpose = $1 AND spec->>'node_id' = $2 AND NOT EXISTS (SELECT 1 FROM om_owned_items l WHERE l.cluster_id = om_owned_items.cluster_id "+
			"AND l.member_id = om_owned_items.member_id AND l.kind = om_owned_items.kind AND l.natural_key = om_owned_items.natural_key AND l.state <> $3) "+
			"ORDER BY updated_at DESC, id FOR UPDATE",
		storageKeyItemPurpose, nodeID, models.OmOwnedRemoved)
	if err != nil {
		return fmt.Errorf("failed to read the removed storage key items of node %s: %w", nodeID, err)
	}
	for i, row := range rows {
		item, err := decodeStorageKeyItem(row)
		if err != nil {
			return err
		}
		if i == 0 && host.scannedAt.Before(item.row.UpdatedAt.Add(storageKeyScanMargin)) {
			return nil
		}
		key, sent := findStorageKey(item.spec.keys(), ref)
		if !sent || item.kindOfFile() != storageKeyItemCredential {
			continue
		}
		item.spec.Key, item.spec.Pending, item.spec.ProvenRef = &key, nil, ""
		item.row.State, item.row.RemovedByOperation, item.row.Spec = models.OmOwnedPlanned, nil, encodeJSON(item.spec)
		err = tx.Update(item.row)
		if err != nil {
			return fmt.Errorf("failed to update the storage key item %s: %w", item.row.ID, err)
		}
		return nil
	}
	return nil
}

// settledByScan returns the item as a scan later than it shows it, and whether that is a change; a key sent after the one the scan
// names stays, as a step writes a key before its id, and so does every key while pbm-agent may run with one that is not stored.
func (i storageKeyItem) settledByScan(host hostStorageKey) (storageKeyItem, bool) {
	onlyStored := host.idle || (host.running != "" && host.running == host.stored)
	if !slices.Contains(host.files, i.kindOfFile()) {
		if !host.idle && (i.inUse() || !onlyStored) {
			return i, false
		}
		i.row.State = models.OmOwnedRemoved
		return i, true
	}
	keys := i.spec.keys()
	at := slices.IndexFunc(keys, func(key placedStorageKey) bool { return key.KeyRef == host.stored })
	if at < 0 || !i.inUse() || !onlyStored || slices.Contains(host.files, storageKeyItemPrevious) {
		return i, false
	}
	if at == 0 && (len(keys) > 1 || i.row.State == models.OmOwnedPresent) {
		return i, false
	}
	i.spec.Key, i.spec.Pending = &keys[at], keys[at+1:]
	if len(i.spec.Pending) == 0 {
		i.row.State = models.OmOwnedPresent
	}
	return i, true
}

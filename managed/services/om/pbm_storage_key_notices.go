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
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// placedKey is a typed storage key that PMM ever put on hosts, with where it is or may be still.
type placedKey struct {
	key placedStorageKey
	// exists says that PMM has the key and may put it on hosts.
	exists bool
	// answeredBy and answeredAt say who said that the key is replaced at the storage provider, and when.
	answeredBy *string
	answeredAt *time.Time
	// same are the other ids of the same key at the storage provider, for a key PMM does not have under this one, and sameStored
	// says that PMM has it under one of them.
	same       []string
	sameStored bool
	// maybeSame and maybeStored are the same for keys that may be the same one, as far as PMM can compare them.
	maybeSame   []string
	maybeStored bool
	// secretChanged says that the person who answered said so of the key's secret alone.
	secretChanged bool
	// secretCanChange says that the key's provider is not AWS, where a key never gets another secret.
	secretCanChange bool
	// clusterIDs are the clusters whose hosts got the key.
	clusterIDs map[string]bool
	items      map[string][]storageKeyItem
}

// status returns what can be done with the key, given the clusters it is of concern to; a key that a release was to keep as the
// one in use is not known to be that where it is the replaced one.
func (p *placedKey) status(clusters []*omv1.StorageKeyCluster) omv1.StorageKeyStatus {
	replaced := func(item storageKeyItem) bool { return !item.inUse() }
	switch {
	case len(clusters) == 0:
		return omv1.StorageKeyStatus_STORAGE_KEY_STATUS_REVOKE
	case slices.ContainsFunc(clusters, func(c *omv1.StorageKeyCluster) bool {
		return c.KeptAt == nil || slices.ContainsFunc(p.items[c.ClusterId], replaced)
	}):
		return omv1.StorageKeyStatus_STORAGE_KEY_STATUS_DO_NOT_REVOKE
	default:
		return omv1.StorageKeyStatus_STORAGE_KEY_STATUS_KEPT
	}
}

// placedStorageKeys returns every typed storage key a live record names, and those PMM put on hosts and does not have any more.
func placedStorageKeys(q *reform.Querier, l *logrus.Entry, store storageKeyStore) (map[string]*placedKey, error) {
	placed := map[string]*placedKey{}
	add := func(clusterID string, key placedStorageKey) *placedKey {
		found := placed[key.KeyRef]
		if found == nil {
			found = &placedKey{clusterIDs: map[string]bool{}, items: map[string][]storageKeyItem{}}
			placed[key.KeyRef] = found
		}
		if found.key.Scope == "" || found.key.ProjectID == "" {
			found.key = key
		}
		found.clusterIDs[clusterID] = true
		return found
	}
	for _, item := range store.items {
		for _, key := range item.spec.keys() {
			found := add(item.row.ClusterID, key)
			found.items[item.row.ClusterID] = append(found.items[item.row.ClusterID], item)
		}
	}
	sent, err := q.Query(
		"SELECT DISTINCT o.cluster_id, o.params #>> '{keys,key_ref}', COALESCE(o.params #>> '{keys,scope}', ''), COALESCE(p.id::text, ''), "+
			"COALESCE(p.name, '') FROM om_operations o JOIN om_clusters c ON c.id = o.cluster_id "+
			"LEFT JOIN om_projects p ON p.id = c.project_id AND o.params #>> '{keys,scope}' = $4 "+
			"WHERE o.kind = $1 AND o.params #>> '{keys,action}' = $2 "+
			"AND EXISTS (SELECT 1 FROM om_operation_steps s WHERE s.operation_id = o.id AND s.step = $3) "+
			"AND NOT EXISTS (SELECT 1 FROM om_secrets s WHERE s.id::text = o.params #>> '{keys,key_ref}')",
		pbmConfigureKind, storageKeyPut, pbmStorageKeyStep, models.OmSettingSourceProject)
	if err != nil {
		return nil, fmt.Errorf("failed to read the storage keys PMM put on hosts: %w", err)
	}
	defer sent.Close() //nolint:errcheck
	for sent.Next() {
		var clusterID string
		var key placedStorageKey
		err = sent.Scan(&clusterID, &key.KeyRef, &key.Scope, &key.ProjectID, &key.ProjectName)
		if err != nil {
			return nil, fmt.Errorf("failed to read the storage keys PMM put on hosts: %w", err)
		}
		add(clusterID, key)
	}
	err = sent.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read the storage keys PMM put on hosts: %w", err)
	}
	err = readStorageKeyAnswers(q, placed)
	if err != nil {
		return nil, err
	}
	ids, err := readStorageKeyIDs(q, l)
	if err != nil {
		return nil, err
	}
	ids.addTo(placed)
	return placed, nil
}

// readStorageKeyAnswers adds to each key who said that it is replaced.
func readStorageKeyAnswers(q *reform.Querier, placed map[string]*placedKey) error {
	refs := slices.Collect(maps.Keys(placed))
	rows, err := q.Query(
		"SELECT key_ref, answered_by, answered_at, secret_changed FROM om_storage_key_answers WHERE key_ref::text = ANY($1)", pq.Array(refs))
	if err != nil {
		return fmt.Errorf("failed to read what is known of the storage keys: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var ref string
		var by *string
		var at *time.Time
		var secretChanged bool
		err = rows.Scan(&ref, &by, &at, &secretChanged)
		if err != nil {
			return fmt.Errorf("failed to read what is known of the storage keys: %w", err)
		}
		placed[ref].answeredBy, placed[ref].answeredAt, placed[ref].secretChanged = by, at, secretChanged
	}
	return rows.Err()
}

// keyCluster is a cluster that got a typed storage key.
type keyCluster struct {
	row *models.OmCluster
	// applied is the backup configuration PMM applied last, if any.
	applied *models.AcceptedBackupConfig
	// key is where its storage key stands, for a managed cluster.
	key clusterStorageKey
	// effective is the key its settings give, and open says that a backup-agent operation is open on it.
	effective string
	open      bool
	// canCleanUp says that a clean-up can remove what an earlier change of the key left.
	canCleanUp bool
	// kept is the release that left the key on the hosts, if any.
	kept *models.OmOperation
}

// managed reports whether PMM manages the cluster.
func (c *keyCluster) managed() bool {
	return c.row.Status == models.OmClusterManaged && c.row.RemovedAt == nil
}

// readKeyCluster reads where the storage key of a cluster stands, by PMM's records alone or by the last scans too.
func (s *Service) readKeyCluster(ctx context.Context, store storageKeyStore, clusterID string, withScans bool, now time.Time) (*keyCluster, error) {
	q := s.db.Querier
	row, err := q.SelectOneFrom(models.OmClusterTable, "WHERE id = $1", clusterID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "cluster not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read cluster %s: %w", clusterID, err)
	}
	cluster := &keyCluster{row: row.(*models.OmCluster)} //nolint:forcetypeassert
	if !cluster.managed() {
		cluster.kept, err = keptKeyRelease(q, clusterID)
		return cluster, err
	}
	state, err := currentAcceptedState(q, clusterID)
	if err != nil {
		return nil, err
	}
	if state != nil && state.Backup.Owner == backupOwnerOperations {
		cluster.applied = state.Backup.Config
	}
	var scans map[string]hostStorageKey
	if withScans {
		scans, err = s.memberKeyScans(ctx, store, clusterID)
		if err != nil {
			return nil, err
		}
	}
	cluster.key, err = readClusterStorageKey(q, store, clusterID, cluster.applied, scans, now)
	if err != nil {
		return nil, err
	}
	res, err := resolveBackupStorage(q, s.settingsRegistry, clusterID, withoutScopeLock)
	if err != nil {
		return nil, err
	}
	cluster.effective = res.credentialsSecretID
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations WHERE cluster_id = $1 AND kind = ANY($2) "+
		"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external'))", clusterID, pq.Array(pbmKinds)).Scan(&cluster.open)
	if err != nil {
		return nil, fmt.Errorf("failed to look for an open backup-agent operation: %w", err)
	}
	if !cluster.open && len(cluster.key.withReplacedKey()) > 0 {
		cluster.canCleanUp, err = s.keySettled(q, cluster)
	}
	return cluster, err
}

// keySettled reports whether a clean-up is all that the storage key of a cluster needs, as its trigger requires.
func (s *Service) keySettled(q *reform.Querier, cluster *keyCluster) (bool, error) {
	unsettled, err := unsettledConfigs(q, cluster.row.ID, cluster.applied, nil)
	if err != nil {
		return false, err
	}
	locations, err := readBackupLocations(q)
	if err != nil {
		return false, err
	}
	version, _, err := pbmEffectiveVersion(q, s.settingsRegistry, cluster.row.ID, locations)
	return err == nil && cluster.key.settled(cluster.applied, version, unsettled), err
}

// settled reports whether the members have the storage key of the settings with the version, as PMM applied them last, and
// nothing may have changed that since.
func (c clusterStorageKey) settled(applied *models.AcceptedBackupConfig, version string, unsettled []models.AcceptedBackupConfig) bool {
	return c.want != "" && applied.Version == version && len(unsettled) == 0 && !c.changeUnfinished()
}

// memberKeyScans returns what the last scan found of a typed storage key on each member's host, by member id, where PMM has a
// record of one or the cluster is to have one; a scan that cannot be read is marked as unread.
func (s *Service) memberKeyScans(ctx context.Context, store storageKeyStore, clusterID string) (map[string]hostStorageKey, error) {
	scans := map[string]hostStorageKey{}
	if s.pbmFactReader == nil {
		return scans, nil
	}
	q := s.db.Querier
	members, err := pbmCandidateMembers(q, clusterID)
	if err != nil {
		return nil, err
	}
	state, err := currentAcceptedState(q, clusterID)
	if err != nil {
		return nil, err
	}
	wanted := state != nil && state.Backup.Config != nil && state.Backup.Config.KeyRef != ""
	for _, member := range members {
		_, recorded := store.recordedAt[memberNode(member)]
		if !wanted && !recorded {
			continue
		}
		facts, scannedAt, err := s.pbmFactReader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil {
			s.l.WithFields(logrus.Fields{"cluster_id": clusterID, "host": member.Host}).WithError(err).Warn("failed to read the storage key files of a member")
			scans[member.ID] = hostStorageKey{unread: true}
			continue
		}
		if len(facts) > 0 {
			scans[member.ID] = hostStorageKeyOf(facts, scannedAt)
		}
	}
	return scans, nil
}

// keysInPbmConfig reports whether PBM's configuration, read after PMM applied it last, is known to hold a storage key.
func (s *Service) keysInPbmConfig(ctx context.Context, cluster *keyCluster) bool {
	if s.pbmFactReader == nil || cluster.applied == nil || cluster.applied.AppliedAt == nil {
		return false
	}
	facts, _, err := s.pbmFactReader.Observation(ctx, subjectKindCluster, cluster.row.ID, scanProfileManaged)
	if err != nil {
		s.l.WithField("cluster_id", cluster.row.ID).WithError(err).Warn("failed to read PBM's configuration")
		return false
	}
	readAt, read := factTime(facts, factPbmClusterReadAt)
	return read && readAt.After(*cluster.applied.AppliedAt) && pbmConfigHasKeys(facts)
}

// keptKeyRelease returns the release that ended PMM's management of a cluster when its storage key was to stay, or nil.
func keptKeyRelease(q *reform.Querier, clusterID string) (*models.OmOperation, error) {
	row, err := q.SelectOneFrom(models.OmOperationTable, "WHERE cluster_id = $1 AND kind = $2 AND status = $3 ORDER BY finished_at DESC LIMIT 1",
		clusterID, releaseKind, models.OmOperationSucceeded)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the release of cluster %s: %w", clusterID, err)
	}
	op := row.(*models.OmOperation) //nolint:forcetypeassert
	if !releaseParamsOf(op).KeepStorageKey {
		return nil, nil //nolint:nilnil
	}
	return op, nil
}

// withReplacedKey returns the ids of the members that a configure reaches on whose hosts a replaced key may be left.
func (c clusterStorageKey) withReplacedKey() []string {
	var ids []string
	for _, m := range c.members {
		if m.replacedLeft && m.steppable() {
			ids = append(ids, m.member.ID)
		}
	}
	return ids
}

// concernOf returns the cluster with its hosts that keep the key from being revoked, or nil when none does.
func (c *keyCluster) concernOf(placed *placedKey) *omv1.StorageKeyCluster {
	keyRef := placed.key.KeyRef
	settling := c.open || keyRef == c.effective || keyRef == c.key.want
	hosts := map[string]*time.Time{}
	for _, item := range placed.items[c.row.ID] {
		if c.managed() && placed.exists && settling && (item.inUse() || c.open) {
			continue
		}
		recordedAt := item.row.UpdatedAt
		hosts[item.spec.Host] = &recordedAt
	}
	if !c.managed() {
		return c.toProto(hosts)
	}
	for _, m := range c.key.members {
		_, listed := hosts[m.member.Host]
		onNew := c.key.want != keyRef && !m.replacedLeft && (m.state == omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_IN_PLACE ||
			(c.key.want == "" && m.state == omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_UNSPECIFIED))
		if listed || (!placed.exists && !onNew) {
			hosts[m.member.Host] = m.unknownSince
		}
	}
	return c.toProto(hosts)
}

// toProto maps the cluster and its hosts, each with when it was last known, to their wire form, or nil without a host.
func (c *keyCluster) toProto(hosts map[string]*time.Time) *omv1.StorageKeyCluster {
	if len(hosts) == 0 {
		return nil
	}
	out := &omv1.StorageKeyCluster{ClusterId: c.row.ID, Name: c.row.Name, Managed: c.managed()}
	if c.kept != nil {
		out.KeptBy, out.KeptAt = c.kept.ConfirmedBy, optTimestamp(c.kept.FinishedAt)
	}
	for _, host := range slices.Sorted(maps.Keys(hosts)) {
		out.Hosts = append(out.Hosts, &omv1.StorageKeyHost{Host: host, NotKnownSince: optTimestamp(hosts[host])})
	}
	return out
}

// usersOf returns the cluster with its hosts that have or may have the key, in use or replaced, or nil when there are none.
func (c *keyCluster) usersOf(placed *placedKey) *omv1.StorageKeyCluster {
	users := c.concernOf(placed)
	for _, item := range placed.items[c.row.ID] {
		users = withKeyHosts(users, c.toProto(map[string]*time.Time{item.spec.Host: nil}))
	}
	return users
}

// withKeyHosts returns the cluster with the hosts of the other one that it does not name.
func withKeyHosts(cluster, other *omv1.StorageKeyCluster) *omv1.StorageKeyCluster {
	if cluster == nil {
		return other
	}
	for _, host := range other.GetHosts() {
		if !slices.ContainsFunc(cluster.Hosts, func(h *omv1.StorageKeyHost) bool { return h.Host == host.Host }) {
			cluster.Hosts = append(cluster.Hosts, host)
		}
	}
	slices.SortFunc(cluster.Hosts, func(a, b *omv1.StorageKeyHost) int { return cmp.Compare(a.Host, b.Host) })
	return cluster
}

// clustersUsing returns the clusters with hosts that have or may have one of the keys.
func clustersUsing(refs []string, placed map[string]*placedKey, readCluster func(string) (*keyCluster, error)) ([]*omv1.StorageKeyCluster, error) {
	var using []*omv1.StorageKeyCluster
	for _, ref := range refs {
		key := placed[ref]
		if key == nil {
			continue
		}
		for clusterID := range key.clusterIDs {
			cluster, err := readCluster(clusterID)
			if err != nil {
				return nil, err
			}
			users := cluster.usersOf(key)
			if users != nil {
				using = addKeyCluster(using, users)
			}
		}
	}
	return using, nil
}

// addKeyCluster adds a cluster to those that a notice names, or its hosts to the one that is named.
func addKeyCluster(clusters []*omv1.StorageKeyCluster, cluster *omv1.StorageKeyCluster) []*omv1.StorageKeyCluster {
	i := slices.IndexFunc(clusters, func(c *omv1.StorageKeyCluster) bool { return c.ClusterId == cluster.ClusterId })
	if i < 0 {
		return append(clusters, cluster)
	}
	clusters[i] = withKeyHosts(clusters[i], cluster)
	return clusters
}

// onlyRenamed reports whether every cluster that got the key is to use it under another id.
func (p *placedKey) onlyRenamed(readCluster func(string) (*keyCluster, error)) (bool, error) {
	for clusterID := range p.clusterIDs {
		cluster, err := readCluster(clusterID)
		if err != nil {
			return false, err
		}
		if !slices.Contains(p.same, cluster.effective) {
			return false, nil
		}
	}
	return true, nil
}

// toldByAnother reports whether PMM has the same key under another id, or a host has or may have it under one without an answer.
func (p *placedKey) toldByAnother(placed map[string]*placedKey, readCluster func(string) (*keyCluster, error)) (bool, error) {
	unanswered := slices.DeleteFunc(slices.Clone(p.same), func(ref string) bool { return placed[ref] == nil || placed[ref].answeredBy != nil })
	using, err := clustersUsing(unanswered, placed, readCluster)
	return p.sameStored || len(using) > 0, err
}

// addSameKey changes the notice of a key PMM does not have under this id for what is known of its other ids, and returns nil when
// the key only got another id.
func (p *placedKey) addSameKey(
	notice *omv1.StorageKeyNotice, placed map[string]*placedKey, readCluster func(string) (*keyCluster, error),
) (*omv1.StorageKeyNotice, error) {
	using, err := clustersUsing(p.same, placed, readCluster)
	if err != nil {
		return nil, err
	}
	if p.sameStored || len(using) > 0 {
		if len(notice.Clusters) == 0 {
			renamed, err := p.onlyRenamed(readCluster)
			if err != nil || renamed {
				return nil, err
			}
		}
		for _, cluster := range using {
			notice.Clusters = addKeyCluster(notice.Clusters, cluster)
		}
		notice.SameKeyInUse, notice.Status = true, omv1.StorageKeyStatus_STORAGE_KEY_STATUS_DO_NOT_REVOKE
		notice.SecretCanChange = p.secretCanChange
		return notice, nil
	}
	if notice.Status != omv1.StorageKeyStatus_STORAGE_KEY_STATUS_REVOKE {
		return notice, nil
	}
	maybe, err := clustersUsing(p.maybeSame, placed, readCluster)
	if err != nil {
		return nil, err
	}
	if p.maybeStored || len(maybe) > 0 {
		notice.Status = omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL
	}
	return notice, nil
}

// notice returns what a person should know about the key, or nil when there is nothing; with onlyUnmanaged not of a key that only
// hosts of managed clusters may have, or that none has under this id while another id of it tells where it is.
func (p *placedKey) notice(
	placed map[string]*placedKey, readCluster func(string) (*keyCluster, error), onlyUnmanaged bool,
) (*omv1.StorageKeyNotice, error) {
	notice := &omv1.StorageKeyNotice{
		KeyRef: p.key.KeyRef, Scope: sourceToProto(p.key.Scope), ProjectName: p.key.ProjectName, InUse: p.exists,
		AnsweredBy: p.answeredBy, AnsweredAt: optTimestamp(p.answeredAt),
	}
	for clusterID := range p.clusterIDs {
		cluster, err := readCluster(clusterID)
		if err != nil {
			return nil, err
		}
		concern := cluster.concernOf(p)
		if concern != nil {
			notice.Clusters = append(notice.Clusters, concern)
		}
	}
	if len(notice.Clusters) == 0 && (p.exists || p.answeredBy != nil) {
		return nil, nil //nolint:nilnil
	}
	if onlyUnmanaged && len(notice.Clusters) > 0 && !slices.ContainsFunc(notice.Clusters, func(c *omv1.StorageKeyCluster) bool { return !c.Managed }) {
		return nil, nil //nolint:nilnil
	}
	notice.Status = p.status(notice.Clusters)
	if !p.exists && p.answeredBy == nil {
		gone := len(notice.Clusters) == 0
		var err error
		notice, err = p.addSameKey(notice, placed, readCluster)
		if err != nil || notice == nil {
			return nil, err
		}
		if onlyUnmanaged && gone {
			told, err := p.toldByAnother(placed, readCluster)
			if err != nil || told {
				return nil, err
			}
		}
	}
	slices.SortFunc(notice.Clusters, func(a, b *omv1.StorageKeyCluster) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ClusterId, b.ClusterId))
	})
	return notice, nil
}

// oneNoticePerKey returns the notices in the order of their ids, with one for the unanswered ids of a key that PMM says the same of.
func oneNoticePerKey(notices []*omv1.StorageKeyNotice, placed map[string]*placedKey) []*omv1.StorageKeyNotice {
	slices.SortFunc(notices, func(a, b *omv1.StorageKeyNotice) int { return cmp.Compare(a.KeyRef, b.KeyRef) })
	var out []*omv1.StorageKeyNotice
	for _, notice := range notices {
		if !slices.ContainsFunc(out, func(other *omv1.StorageKeyNotice) bool {
			return !notice.InUse && notice.Status == other.Status && notice.AnsweredBy == nil && other.AnsweredBy == nil &&
				slices.Contains(placed[other.KeyRef].same, notice.KeyRef)
		}) {
			out = append(out, notice)
		}
	}
	return out
}

// keyClusterReader returns a function that reads each cluster once.
func (s *Service) keyClusterReader(ctx context.Context, store storageKeyStore, withScans bool, now time.Time) func(string) (*keyCluster, error) {
	clusters := map[string]*keyCluster{}
	return func(clusterID string) (*keyCluster, error) {
		if clusters[clusterID] == nil {
			cluster, err := s.readKeyCluster(ctx, store, clusterID, withScans, now)
			if err != nil {
				return nil, enactError(err)
			}
			clusters[clusterID] = cluster
		}
		return clusters[clusterID], nil
	}
}

// ListStorageKeys returns where the typed storage keys are that a person should know about, to admins only.
func (s *Service) ListStorageKeys(ctx context.Context, req *omv1.ListStorageKeysRequest) (*omv1.ListStorageKeysResponse, error) {
	store, err := readStorageKeyStore(s.db.Querier)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	placed, err := placedStorageKeys(s.db.Querier, s.l, store)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	managed, err := managedClusterIDs(s.db.Querier)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	unmanaged := func(clusterID string) bool { return !slices.Contains(managed, clusterID) }
	now := time.Now()
	readScanned := s.keyClusterReader(ctx, store, true, now)
	readCluster := readScanned
	if req.GetOnlyUnmanaged() {
		readCluster = s.keyClusterReader(ctx, store, false, now)
	}
	resp := &omv1.ListStorageKeysResponse{}
	for _, key := range placed {
		if (req.ClusterId != nil && !key.clusterIDs[req.GetClusterId()]) || (req.ProjectId != nil && key.key.ProjectID != req.GetProjectId()) {
			continue
		}
		if req.GetOnlyUnmanaged() && !slices.ContainsFunc(slices.Collect(maps.Keys(key.clusterIDs)), unmanaged) {
			continue
		}
		notice, err := key.notice(placed, readCluster, req.GetOnlyUnmanaged())
		if err == nil && req.GetOnlyUnmanaged() && (notice.GetStatus() == omv1.StorageKeyStatus_STORAGE_KEY_STATUS_REVOKE ||
			notice.GetStatus() == omv1.StorageKeyStatus_STORAGE_KEY_STATUS_CANNOT_TELL) {
			// The records alone do not tell that no host has a key.
			notice, err = key.notice(placed, readScanned, true)
		}
		if err != nil {
			return nil, err
		}
		if notice != nil {
			resp.Notices = append(resp.Notices, notice)
		}
	}
	resp.Notices = oneNoticePerKey(resp.Notices, placed)
	if req.ClusterId == nil {
		return resp, nil
	}
	cluster, err := readCluster(req.GetClusterId())
	if err != nil {
		return nil, err
	}
	resp.CanCleanUp = cluster.canCleanUp
	resp.KeysInPbmConfig = s.keysInPbmConfig(ctx, cluster)
	for _, m := range cluster.key.members {
		if cluster.key.want == "" && len(cluster.key.records.all) == 0 && m.state != omv1.MemberStorageKeyState_MEMBER_STORAGE_KEY_STATE_OTHER_KEY {
			continue
		}
		resp.Members = append(resp.Members, &omv1.MemberStorageKey{
			MemberId: m.member.ID, Host: m.member.Host, State: m.state, ReplacedKeyLeft: m.replacedLeft, HostKeyFileIgnored: m.ownFileIgnored,
		})
	}
	return resp, nil
}

// ConfirmStorageKeyReplaced records that a key PMM does not have any more is replaced at the storage provider, under every id it
// had unless only its secret changed; the records of the hosts that may hold it stay as they are.
func (s *Service) ConfirmStorageKeyReplaced(
	ctx context.Context, req *omv1.ConfirmStorageKeyReplacedRequest,
) (*omv1.ConfirmStorageKeyReplacedResponse, error) {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		store, err := readStorageKeyStore(tx.Querier)
		if err != nil {
			return err
		}
		placed, err := placedStorageKeys(tx.Querier, s.l, store)
		if err != nil {
			return err
		}
		key := placed[req.GetKeyRef()]
		switch {
		case key == nil:
			return status.Error(codes.NotFound, "storage key not found")
		case key.exists:
			return status.Error(codes.FailedPrecondition, "PMM still uses this storage key; type another one in the backup settings first")
		case req.GetSecretChanged() && !key.secretCanChange:
			return status.Error(codes.FailedPrecondition, "the secret of this storage key cannot have changed as far as PMM knows; replace the key")
		}
		refs := []string{req.GetKeyRef()}
		for _, ref := range key.same {
			if !req.GetSecretChanged() && placed[ref] != nil && !placed[ref].exists {
				refs = append(refs, ref)
			}
		}
		for _, ref := range refs {
			err = refuseKeyStillApplied(tx.Querier, ref, placed[ref])
			if err != nil {
				return err
			}
		}
		if key.sameStored && !req.GetSecretChanged() {
			return status.Error(codes.FailedPrecondition, "PMM still has the same storage key in its backup settings; type another one there first")
		}
		_, err = tx.Exec("INSERT INTO om_storage_key_answers (key_ref, answered_by, answered_at, secret_changed) SELECT r.ref::uuid, $2, $3, $4 "+
			"FROM unnest($1::text[]) AS r(ref) ON CONFLICT DO NOTHING", pq.Array(refs), operationPrincipal, models.Now(), req.GetSecretChanged())
		if err != nil {
			return fmt.Errorf("failed to record that the storage key is replaced: %w", err)
		}
		return dropStorageKeyIDs(tx.Querier)
	})
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.ConfirmStorageKeyReplacedResponse{}, nil
}

// refuseKeyStillApplied refuses to take a key as replaced while a managed cluster of those that got it is to use it, a configure is
// open there, or a member that a configure reaches may use it.
func refuseKeyStillApplied(q *reform.Querier, keyRef string, key *placedKey) error {
	rows, err := q.SelectAllFrom(models.OmClusterTable, "WHERE id::text = ANY($1) AND status = $2 AND removed_at IS NULL ORDER BY name, id",
		pq.Array(slices.Sorted(maps.Keys(key.clusterIDs))), models.OmClusterManaged)
	if err != nil {
		return fmt.Errorf("failed to read the clusters of a storage key: %w", err)
	}
	for _, row := range rows {
		cluster := row.(*models.OmCluster) //nolint:forcetypeassert
		state, err := currentAcceptedState(q, cluster.ID)
		if err != nil {
			return err
		}
		if state != nil && state.Backup.Config != nil && state.Backup.Config.KeyRef == keyRef {
			return status.Errorf(codes.FailedPrecondition, "cluster %s still uses this storage key; apply its backup settings first", cluster.Name)
		}
		var open bool
		err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations WHERE cluster_id = $1 AND kind = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external'))", cluster.ID, pbmConfigureKind).Scan(&open)
		if err != nil {
			return fmt.Errorf("failed to look for an open configure operation: %w", err)
		}
		if open {
			return status.Errorf(codes.FailedPrecondition, "the backup settings of cluster %s are being changed; finish or cancel that first", cluster.Name)
		}
		hosts, err := hostsInReachUsing(q, cluster.ID, key.items[cluster.ID])
		if err != nil {
			return err
		}
		if len(hosts) > 0 {
			return status.Errorf(codes.FailedPrecondition, "%s of cluster %s may still use this storage key; apply its backup settings again, or "+
				"remove the MongoDB service of a host that is gone for good from PMM", pbmNamedHosts(hosts), cluster.Name)
		}
	}
	return nil
}

// hostsInReachUsing returns the hosts of a cluster's members that a configure reaches and that one of the items has in use.
func hostsInReachUsing(q *reform.Querier, clusterID string, items []storageKeyItem) ([]string, error) {
	members, err := pbmCandidateMembers(q, clusterID)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, member := range members {
		if slices.ContainsFunc(items, func(item storageKeyItem) bool { return item.inUse() && item.spec.NodeID == memberNode(member) }) {
			hosts = append(hosts, member.Host)
		}
	}
	return hosts, nil
}

// refuseKeyLeftBehind refuses to end PMM's management of a managed cluster while a typed storage key PMM gave it may be on a host,
// unless an admin said that the key is replaced at the storage provider.
func refuseKeyLeftBehind(q *reform.Querier, clusterID string) error {
	records, err := readStorageKeyRecords(q, clusterID)
	if err != nil {
		return err
	}
	own := slices.DeleteFunc(records.all, func(item storageKeyItem) bool { return item.row.ClusterID != clusterID })
	placed := map[string]*placedKey{}
	for _, item := range own {
		for _, key := range item.spec.keys() {
			placed[key.KeyRef] = &placedKey{}
		}
	}
	err = readStorageKeyAnswers(q, placed)
	if err != nil {
		return err
	}
	var hosts []string
	for _, item := range own {
		if slices.ContainsFunc(item.spec.keys(), func(key placedStorageKey) bool { return placed[key.KeyRef].answeredBy == nil }) {
			hosts = append(hosts, item.spec.Host)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	slices.Sort(hosts)
	return status.Errorf(codes.FailedPrecondition, "a storage key PMM placed may still be on %s; uninstall PBM first, or replace the key at the "+
		"storage provider and confirm that in the backup settings", pbmNamedHosts(slices.Compact(hosts)))
}

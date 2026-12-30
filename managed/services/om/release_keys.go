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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// The storage key files a member's host has and the key they name, from a scan.
const (
	factPbmHostStorageKeyItems = "pbm.host.storage_key_items"
	factPbmHostStorageKeyRef   = "pbm.host.storage_key_ref"
)

// Reasons a release that is to remove the storage key ends with: a host may still hold it, or no member runs any more on one that may.
const (
	releaseReasonKeyLeft  = "storage_key_left"
	releaseReasonHostGone = "storage_key_host_gone"
)

// releaseTidyPatience is how long a release that keeps the storage key goes on when PMM Extensions gives errors as it tidies up.
const releaseTidyPatience = 2 * time.Minute

// releaseKeys is the typed storage key a release removes from the members or leaves there, by who may use it, never the key.
type releaseKeys struct {
	// Scope is the widest scope of the keys, empty when PMM does not know it of one of them.
	Scope        models.OmSettingSource `json:"scope,omitempty"`
	ProjectNames []string               `json:"project_names,omitempty"`
	// OnEveryMember says that each data-bearing member is known to use the key PMM put there.
	OnEveryMember bool `json:"on_every_member,omitempty"`
	// Holders are the members that hold the key or may hold it, the primary last; one PMM cannot reach has no executor host.
	Holders []pbmMember `json:"holders"`
	// Elsewhere are the hosts that may hold the key and that no member of the cluster runs on any more.
	Elsewhere []formerKeyHost `json:"elsewhere,omitempty"`
	// StorageID and Check let a release that keeps the key find out which of two works.
	StorageID   string `json:"storage_id,omitempty"`
	Check       bool   `json:"check,omitempty"`
	PbmSecretID string `json:"pbm_secret_id,omitempty"`
}

// formerKeyHost is a host a storage key was put on for a member that is not there any more.
type formerKeyHost struct {
	Host   string `json:"host"`
	NodeID string `json:"node_id"`
}

// hosts returns every host that holds the key or may hold it.
func (k *releaseKeys) hosts() []string {
	if k == nil {
		return nil
	}
	hosts := formerHostNames(k.Elsewhere)
	for _, holder := range k.Holders {
		hosts = append(hosts, holder.Host)
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// formerHostNames returns the names of the hosts.
func formerHostNames(hosts []formerKeyHost) []string {
	names := make([]string, len(hosts))
	for i, host := range hosts {
		names[i] = host.Host
	}
	return names
}

// sameAs reports whether both plans are about the same key on the same members, whatever the way to their hosts.
func (k *releaseKeys) sameAs(other *releaseKeys) bool {
	if k == nil || other == nil {
		return k == nil && other == nil
	}
	if len(k.Holders) != len(other.Holders) || k.Scope != other.Scope || !slices.Equal(k.ProjectNames, other.ProjectNames) ||
		!slices.Equal(k.Elsewhere, other.Elsewhere) || k.OnEveryMember != other.OnEveryMember ||
		k.StorageID != other.StorageID || k.Check != other.Check || k.PbmSecretID != other.PbmSecretID {
		return false
	}
	return !slices.ContainsFunc(k.Holders, func(holder pbmMember) bool {
		return !slices.ContainsFunc(other.Holders, func(o pbmMember) bool { return o.MemberID == holder.MemberID && o.NodeID == holder.NodeID })
	})
}

// memberNode returns the PMM node a member is on, or empty when it is on none.
func memberNode(member *models.OmClusterMember) string {
	if member.NodeID == nil {
		return ""
	}
	return *member.NodeID
}

// keyScan is what the last scan found of a typed storage key on a member's host.
type keyScan struct {
	// ref is the key the files name, or pbm-agent runs with, empty when none is named.
	ref         string
	collectedAt time.Time
}

// scanStorageKeys returns the members on whose hosts the last scan found a typed storage key.
func (s *Service) scanStorageKeys(ctx context.Context, q *reform.Querier, clusterID string) (map[string]keyScan, error) {
	records, err := readStorageKeyRecords(q, clusterID)
	if err != nil || s.pbmFactReader == nil {
		return nil, err
	}
	scans := map[string]keyScan{}
	for _, member := range records.members {
		if member.NodeID == nil || records.others[*member.NodeID] {
			continue
		}
		facts, collectedAt, err := s.pbmFactReader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil {
			return nil, fmt.Errorf("failed to read the last scan of member %s: %w", member.Host, err)
		}
		host := hostStorageKeyOf(facts, collectedAt)
		if len(host.files) > 0 || host.runsKey() {
			scans[member.ID] = keyScan{ref: cmp.Or(host.stored, host.running), collectedAt: collectedAt}
		}
	}
	return scans, nil
}

// heldStorageKeys returns the typed storage keys on a cluster's hosts from PMM's records and the scans, or nil when there are
// none, without the way to the hosts; a scan that is older than the last removal on the host does not count.
func heldStorageKeys(q *reform.Querier, clusterID string, scans map[string]keyScan) (*releaseKeys, error) {
	records, err := readStorageKeyRecords(q, clusterID)
	if err != nil {
		return nil, err
	}
	keys := &releaseKeys{Elsewhere: records.elsewhere, OnEveryMember: records.onEveryMember()}
	var placed []placedStorageKey
	for _, item := range records.all {
		placed = append(placed, item.spec.keys()...)
	}
	for _, member := range records.members {
		holder := pbmMember{MemberID: member.ID, Host: member.Host, NodeID: memberNode(member), HostStep: true}
		if member.ServiceID != nil {
			holder.ServiceID = *member.ServiceID
		}
		if len(records.items[member.ID]) > 0 {
			keys.Holders = append(keys.Holders, holder)
			continue
		}
		scan, found := scans[member.ID]
		sameHost := func(h pbmMember) bool { return h.NodeID == holder.NodeID }
		if !found || slices.ContainsFunc(keys.Holders, sameHost) {
			continue
		}
		removed, err := storageKeyRemovedSince(q, holder, scan.collectedAt)
		if err != nil {
			return nil, err
		}
		if removed {
			continue
		}
		placed = append(placed, placedStorageKey{KeyRef: scan.ref})
		keys.Holders = append(keys.Holders, holder)
	}
	if len(keys.Holders) == 0 && len(keys.Elsewhere) == 0 {
		return nil, nil //nolint:nilnil
	}
	err = keys.addUse(q, clusterID, placed)
	if err != nil {
		return nil, err
	}
	return keys, keys.addStorage(q, clusterID)
}

// storageKeyRemovedSince reports whether a step removed the storage key from the member's host since the time.
func storageKeyRemovedSince(q *reform.Querier, member pbmMember, since time.Time) (bool, error) {
	var removed bool
	err := q.QueryRow(
		"SELECT EXISTS (SELECT 1 FROM om_owned_items WHERE purpose = $1 AND state = $2 AND spec->>'node_id' = $3 AND updated_at >= $4)",
		storageKeyItemPurpose, models.OmOwnedRemoved, member.NodeID, since).Scan(&removed)
	if err != nil {
		return false, fmt.Errorf("failed to read when the storage key was removed from member %s: %w", member.Host, err)
	}
	return removed, nil
}

// storageKeyRecords is what PMM's records say of the typed storage keys on the hosts of a cluster.
type storageKeyRecords struct {
	// members are the cluster's live mongod members, arbiters too.
	members []*models.OmClusterMember
	// items are the live items by the member on whose host they are, one member a host, and all those of every host.
	items map[string][]storageKeyItem
	all   []storageKeyItem
	// elsewhere are the hosts of the cluster's items that no member runs on.
	elsewhere []formerKeyHost
	// others are the nodes on which another managed cluster has a storage key in use.
	others map[string]bool
}

// readStorageKeyRecords reads a cluster's live storage key items and those any cluster left on its members' hosts.
func readStorageKeyRecords(q *reform.Querier, clusterID string) (storageKeyRecords, error) {
	store, err := readStorageKeyStore(q)
	if err != nil {
		return storageKeyRecords{}, err
	}
	return store.recordsOf(q, clusterID)
}

// recordsOf returns a cluster's live storage key items and those any cluster left on its members' hosts.
func (s storageKeyStore) recordsOf(q *reform.Querier, clusterID string) (storageKeyRecords, error) {
	records := storageKeyRecords{items: map[string][]storageKeyItem{}, others: map[string]bool{}}
	rows, err := q.SelectAllFrom(models.OmClusterMemberTable,
		"WHERE cluster_id = $1 AND removed_at IS NULL AND process = $2 ORDER BY id", clusterID, models.OmMemberMongod)
	if err != nil {
		return records, fmt.Errorf("failed to list the members of cluster %s: %w", clusterID, err)
	}
	onNode := map[string]string{}
	for _, row := range rows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		records.members = append(records.members, member)
		if _, taken := onNode[memberNode(member)]; member.NodeID != nil && !taken {
			onNode[*member.NodeID] = member.ID
		}
	}
	for _, item := range s.items {
		_, onHost := onNode[item.spec.NodeID]
		if item.row.ClusterID != clusterID && !onHost {
			continue
		}
		if item.row.ClusterID != clusterID && s.managedNodes[*item.row.MemberID] == item.spec.NodeID {
			records.others[item.spec.NodeID] = true
			continue
		}
		records.all = append(records.all, item)
		memberID, here := onNode[item.spec.NodeID]
		former := formerKeyHost{Host: item.spec.Host, NodeID: item.spec.NodeID}
		switch {
		case here:
			records.items[memberID] = append(records.items[memberID], item)
		case !slices.Contains(records.elsewhere, former):
			records.elsewhere = append(records.elsewhere, former)
		}
	}
	slices.SortFunc(records.elsewhere, func(a, b formerKeyHost) int {
		return cmp.Or(strings.Compare(a.Host, b.Host), strings.Compare(a.NodeID, b.NodeID))
	})
	return records, nil
}

// managedMemberNodes returns the nodes of the live members of managed clusters that the items name, by member id.
func managedMemberNodes(q *reform.Querier, items []storageKeyItem) (map[string]string, error) {
	nodes := map[string]string{}
	if len(items) == 0 {
		return nodes, nil
	}
	memberIDs := make([]string, len(items))
	for i, item := range items {
		memberIDs[i] = *item.row.MemberID
	}
	rows, err := q.SelectAllFrom(models.OmClusterMemberTable,
		"WHERE id = ANY($1) AND removed_at IS NULL AND cluster_id IN (SELECT id FROM om_clusters WHERE status = $2 AND removed_at IS NULL)",
		pq.Array(memberIDs), models.OmClusterManaged)
	if err != nil {
		return nil, fmt.Errorf("failed to read the managed clusters with a storage key: %w", err)
	}
	for _, row := range rows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		nodes[member.ID] = memberNode(member)
	}
	return nodes, nil
}

// hosts returns the hosts that hold a typed storage key or may, by PMM's records.
func (r storageKeyRecords) hosts() []string {
	hosts := formerHostNames(r.elsewhere)
	for _, member := range r.members {
		if len(r.items[member.ID]) > 0 {
			hosts = append(hosts, member.Host)
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// onEveryMember reports whether each data-bearing member is proven to use the one key PMM's records name for it.
func (r storageKeyRecords) onEveryMember() bool {
	proven := func(item storageKeyItem) bool {
		return item.row.NaturalKey == storageKeyItemCredential && item.row.State == models.OmOwnedPresent &&
			item.spec.Key != nil && len(item.spec.Pending) == 0 && item.spec.ProvenRef == item.spec.Key.KeyRef
	}
	return !slices.ContainsFunc(r.members, func(member *models.OmClusterMember) bool {
		return !member.IsArbiter && !slices.ContainsFunc(r.items[member.ID], proven)
	})
}

// addUse adds the widest scope the keys were typed for, none when it is not known of one, the projects among them and the
// storage they are for.
func (k *releaseKeys) addUse(q *reform.Querier, clusterID string, placed []placedStorageKey) error {
	widest := []models.OmSettingSource{models.OmSettingSourceCluster, models.OmSettingSourceProject, "", models.OmSettingSourceGlobal}
	reach := 0
	for _, key := range placed {
		if k.StorageID == "" {
			k.StorageID = key.StorageID
		}
		if key.KeyRef != "" {
			known, err := storageKeyOwner(q, key.KeyRef)
			if err != nil {
				return fmt.Errorf("failed to read whose storage key is on cluster %s: %w", clusterID, err)
			}
			if known != nil {
				key = *known
			}
		}
		reach = max(reach, slices.Index(widest, key.Scope))
		if key.ProjectID == "" {
			continue
		}
		name := key.ProjectName
		err := q.QueryRow("SELECT name FROM om_projects WHERE id = $1", key.ProjectID).Scan(&name)
		if err != nil && !errors.Is(err, reform.ErrNoRows) {
			return fmt.Errorf("failed to read a project whose storage key is on cluster %s: %w", clusterID, err)
		}
		if !slices.Contains(k.ProjectNames, name) {
			k.ProjectNames = append(k.ProjectNames, name)
		}
	}
	slices.Sort(k.ProjectNames)
	k.Scope = widest[reach]
	return nil
}

// addStorage adds the storage PBM was last configured for, whether PBM is known to use the members' own keys for it, and the secret
// of the backup agent's user.
func (k *releaseKeys) addStorage(q *reform.Querier, clusterID string) error {
	state, err := currentAcceptedState(q, clusterID)
	if err != nil {
		return err
	}
	if state != nil && state.Backup.Config != nil && pbmLeaf(state.Backup.Config.Document, "storage.type") == storageTypeS3 {
		applied := state.Backup.Config
		unsettled, err := unsettledConfigs(q, clusterID, applied, nil)
		if err != nil {
			return err
		}
		k.StorageID = pbmStorageID(applied.Document)
		k.Check = len(applied.SecretIDs) == 0 && len(unsettled) == 0
	}
	err = q.QueryRow("SELECT id FROM om_secrets WHERE purpose = $1 AND cluster_id = $2 AND generation = $3 ORDER BY created_at DESC LIMIT 1",
		pbmSecretPurpose, clusterID, models.OmSecretCurrent).Scan(&k.PbmSecretID)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return fmt.Errorf("failed to read the backup agent's secret: %w", err)
	}
	return nil
}

// releaseKeysOf returns what a release does with the typed storage keys on a cluster's members, or nil when there are none.
func (s *Service) releaseKeysOf(ctx context.Context, clusterID string) (*releaseKeys, error) {
	scans, err := s.scanStorageKeys(ctx, s.db.Querier, clusterID)
	if err != nil {
		return nil, err
	}
	keys, err := heldStorageKeys(s.db.Querier, clusterID, scans)
	if err != nil || keys == nil {
		return nil, err
	}
	for i := range keys.Holders {
		err = s.findWayTo(ctx, &keys.Holders[i])
		if err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// findWayTo adds the executor and the system of a member's host, or neither when PMM has no way to run a step there.
func (s *Service) findWayTo(ctx context.Context, member *pbmMember) error {
	if member.NodeID == "" {
		return nil
	}
	probe, err := s.inventoryProbe()
	if err != nil {
		return err
	}
	host := extensionsHost{}
	err = probe.call(ctx, inventoryCall{method: http.MethodGet, path: inventoryPath("hosts", member.NodeID)}, &host)
	if status.Code(err) == codes.NotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read the host of member %s: %w", member.Host, err)
	}
	osID, _ := host.Observed["os_id"].(string)
	if host.ExecutorHost != nil && osID != "" {
		member.ExecutorHost, member.OS = *host.ExecutorHost, osID
	}
	return nil
}

// replanRelease returns the release's plan with the members that hold a typed storage key, or nil when it is unchanged.
func (s *Service) replanRelease(ctx context.Context, op *models.OmOperation) ([]byte, error) {
	ctx = asService(ctx)
	params := releaseParamsOf(op)
	keys, err := s.releaseKeysOf(ctx, params.ClusterID)
	if err != nil {
		return nil, err
	}
	if keys != nil {
		primary := s.primaryMember(ctx, params.ClusterID)
		i := slices.IndexFunc(keys.Holders, func(holder pbmMember) bool { return holder.MemberID == primary })
		if i >= 0 {
			last := keys.Holders[i]
			keys.Holders = append(slices.Delete(keys.Holders, i, i+1), last)
		}
	}
	if params.Keys.sameAs(keys) && (keys == nil || !slices.ContainsFunc(params.Keys.Holders, func(holder pbmMember) bool {
		return !slices.Contains(keys.Holders, holder)
	})) {
		return nil, nil
	}
	params.Keys = keys
	return encodeJSON(params), nil
}

// releasePlanStale reports whether other members hold a storage key than the plan says, on the locked cluster; a configure can
// end while a release waits for its confirmation.
func (s *Service) releasePlanStale(ctx context.Context, tx *reform.TX, op *models.OmOperation) (bool, error) {
	params := releaseParamsOf(op)
	scans, err := s.scanStorageKeys(ctx, tx.Querier, params.ClusterID)
	if err != nil {
		return false, err
	}
	err = lockReleasedCluster(tx, params.ClusterID)
	if err != nil {
		return false, err
	}
	keys, err := heldStorageKeys(tx.Querier, params.ClusterID, scans)
	if err != nil {
		return false, err
	}
	return !keys.sameAs(params.Keys), nil
}

// removesKeys reports whether the release removes a storage key from the members.
func (p releaseParams) removesKeys() bool {
	return p.Keys != nil && !p.KeepStorageKey
}

// keyParams returns the plan as the storage key steps take it.
func (p releaseParams) keyParams() pbmParams {
	params := pbmParams{ClusterID: p.ClusterID, ClusterName: p.ClusterName, ReplicaSetID: p.ReplicaSetID, ReplicaSetName: p.ReplicaSetName}
	if p.Keys == nil {
		return params
	}
	params.Members, params.PbmSecretID = p.Keys.Holders, p.Keys.PbmSecretID
	params.Keys = &pbmKeyPlan{Action: storageKeyRemove}
	if p.KeepStorageKey {
		params.Keys = &pbmKeyPlan{Action: storageKeyTidy, StorageID: p.Keys.StorageID, Check: p.Keys.Check}
	}
	for _, holder := range p.Keys.Holders {
		if !p.KeepStorageKey || (holder.ExecutorHost != "" && p.Keys.StorageID != "") {
			params.Keys.Members = append(params.Keys.Members, holder.MemberID)
		}
	}
	return params
}

// releaseCheckSet blocks a release that removes a storage key unless a member runs on each host that holds it, where pmm-agent can
// become root.
func releaseCheckSet(op *models.OmOperation) CheckSet {
	params := releaseParamsOf(op)
	if !params.removesKeys() {
		return CheckSet{}
	}
	if len(params.Keys.Elsewhere) > 0 {
		gone := RuleResult{Blocked: true, Reason: releaseReasonHostGone}
		return CheckSet{Rules: []BlockingRule{func(CheckContext) RuleResult { return gone }}}
	}
	return CheckSet{
		Facts: []CheckFact{{Name: factAgentElevation, MaxAge: pbmFactMaxAge}},
		Rules: []BlockingRule{pbmElevationRule(params.keyParams())},
	}
}

// releaseSubjects returns the members a release removes a storage key from.
func releaseSubjects(op *models.OmOperation) []CheckSubject {
	params := releaseParamsOf(op)
	if !params.removesKeys() {
		return nil
	}
	subjects := make([]CheckSubject, len(params.Keys.Holders))
	for i, holder := range params.Keys.Holders {
		subjects[i] = CheckSubject{Kind: subjectKindMember, Key: holder.MemberID}
	}
	return subjects
}

// releaseAgentNodes returns the nodes a release removes a storage key on, by the member's id; one without a way to it names none.
func releaseAgentNodes(op *models.OmOperation) map[string]string {
	params := releaseParamsOf(op)
	nodes := map[string]string{}
	if !params.removesKeys() {
		return nodes
	}
	for _, holder := range params.Keys.Holders {
		nodes[holder.MemberID] = ""
		if holder.ExecutorHost != "" {
			nodes[holder.MemberID] = holder.NodeID
		}
	}
	return nodes
}

// releaseDeadlineOf returns how long a release may run, with the time its storage key steps can take.
func releaseDeadlineOf(op *models.OmOperation) time.Duration {
	params := releaseParamsOf(op).keyParams()
	if params.Keys == nil {
		return releaseDeadline
	}
	return releaseDeadline + time.Duration(len(params.Keys.Members))*pbmStorageKeyStepLimit
}

// runKeyStep removes the storage key from one member, or tidies up there when it stays, which stops no release when it fails.
func (e *releaseStepExecutor) runKeyStep(ctx context.Context, plan StepPlan, idempotencyKey string) (StepResultKind, []byte, error) {
	params := releaseParamsOf(e.op)
	step, ref, err := e.keys.readDispatch(idempotencyKey)
	if err != nil {
		return "", nil, err
	}
	kind, encoded, err := e.keys.runMemberStorageKeyStep(ctx, step, params.keyParams(), plan.TargetID, ref)
	if !params.KeepStorageKey {
		return kind, encoded, err
	}
	if err != nil {
		return e.countTidyError(ctx, ref, err)
	}
	if kind == StepResultFailed || kind == StepResultBlocked {
		kind = StepResultOk
	}
	return kind, encoded, nil
}

// countTidyError lets a failed call of a tidy step be tried again, and ends the step without a clean-up once they fail for long.
func (e *releaseStepExecutor) countTidyError(ctx context.Context, ref pbmStepRef, err error) (StepResultKind, []byte, error) {
	if ctx.Err() != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	if ref.FailingSince == nil {
		ref.FailingSince = &now
	}
	ref.FailedReads++
	if ref.FailedReads < backupMaxFailedReads || now.Sub(*ref.FailingSince) < releaseTidyPatience {
		e.l.WithError(err).Debug("failed to tidy up a storage key; it is tried again")
		return pbmStepResult(StepResultTimedOut, ref)
	}
	e.l.WithError(err).Warn("failed to tidy up a storage key that stays on a released host")
	ref.Reason = pbmReasonNoOutcome
	return pbmStepResult(StepResultOk, ref)
}

// runKeyCheckStep fails a release that removes the storage key while PMM's records still have one on a host.
func (e *releaseStepExecutor) runKeyCheckStep() (StepResultKind, []byte, error) {
	records, err := readStorageKeyRecords(e.db.Querier, releaseParamsOf(e.op).ClusterID)
	if err != nil {
		return "", nil, fmt.Errorf("release %s: %w", e.op.ID, err)
	}
	hosts := records.hosts()
	if len(hosts) > 0 {
		return pbmStepResult(StepResultFailed, pbmStepRef{Reason: releaseReasonKeyLeft, Nodes: hosts})
	}
	return pbmStepResult(StepResultOk, pbmStepRef{})
}

// releaseKeyTexts are what failed in a release's storage key step, by reason, for those whose own text names the host or says how
// to go on with a change of the key.
var releaseKeyTexts = map[string]string{
	pbmReasonExtensionsTooOld: "PMM Extensions is older than this PMM; update it",
	pbmReasonStepRunning:      "another step still works on the storage key there",
	pbmReasonSuperseded: "a later change of the storage key already ran there, or the clock of the PMM Extensions server or of the host is wrong; " +
		"check both clocks",
	pbmReasonClusterUnreadable:  "PMM could not reach the cluster's primary; check that mongod runs on the members",
	restoreFindingNoPrimary:     "the replica set has no primary; check that mongod runs on the members",
	pbmReasonPbmBusy:            "PBM is running another operation on the cluster",
	pbmReasonPutBackFailed:      "PMM could not put the previous storage key back there",
	pbmReasonKeyLeftover:        "a copy of a storage key could not be removed there",
	pbmReasonRestoreWaiting:     "PBM still holds a restore command that a backup agent may take when it starts; restart pbm-agent on every member",
	pbmReasonNoCredentials:      "systemd could not load the storage key as a unit credential there",
	pbmReasonStorageUnreachable: "pbm-agent could not reach the storage there",
	pbmReasonKeyRefused:         "the storage refused the key or role the host has of its own",
}

// releaseFailureOf returns why a release failed, without the hosts that may still hold the storage key, as viewers read it, or an
// empty cause when PMM has no more to say than its code.
func releaseFailureOf(q *reform.Querier, l *logrus.Entry, op *models.OmOperation) pbmFailureCause {
	params := releaseParamsOf(op)
	wait := checkTimeoutWait(op)
	if op.Status == models.OmOperationFailed && !params.removesKeys() && wait != nil {
		return pbmFailureCause{reason: *op.ErrorCode, detail: new("The check before the release did not end in time: PMM could not work out " +
			"what to do on the hosts. Check that PMM Extensions runs, then resume, or abandon this release.")}
	}
	if op.Status != models.OmOperationFailed || op.ErrorCode == nil || !params.removesKeys() {
		return pbmFailureCause{}
	}
	cause := pbmFailureCause{reason: *op.ErrorCode}
	if op.StartedAt == nil {
		cause.detail = new(releaseCheckFailure(*op.ErrorCode, wait))
		return cause
	}
	steps, err := releaseKeyStepsOf(q, op.ID)
	if err != nil {
		l.WithField("operation_id", op.ID).WithError(err).Warn("failed to read how far the removal of the storage key got")
		return cause
	}
	if steps[params.ReplicaSetID].status == models.OmStepFailed {
		cause.reason = releaseReasonKeyLeft
		cause.detail = new("The storage key may still be on a host. Abandon this release, then start it again.")
		return cause
	}
	for _, holder := range params.Keys.Holders {
		step := steps[holder.MemberID]
		if step.status != models.OmStepFailed {
			continue
		}
		cause.detail = new(releaseStepFailure(step.ref, params.keyParams()))
		if pbmKnownReason(step.ref.Reason) {
			cause.reason = step.ref.Reason
		}
	}
	return cause
}

// releaseStepFailure returns why the storage key step of a release that removes the key failed.
func releaseStepFailure(ref pbmStepRef, params pbmParams) string {
	if ref.KeyGone {
		return "The storage key was removed from a host, but pbm-agent does not run there. Start it, then resume."
	}
	advice := "Resume, or abandon this release and start again with the key kept."
	if ref.Reason == pbmReasonSuperseded {
		advice = "Abandon this release, then start it again."
	}
	what, ok := releaseKeyTexts[ref.Reason]
	if !ok {
		what = pbmReasonDetail(pbmStepRef{Reason: ref.Reason}, releaseKind, params)
	}
	return "The storage key may still be on a host: " + what + ". " + advice
}

// releaseCheckFailure returns why the check before a release stopped it.
func releaseCheckFailure(code string, wait *operationWait) string {
	const keep = ", or abandon this release and start again with the key kept."
	switch code {
	case releaseReasonHostGone:
		return "Cannot remove the storage key from a host: no member of the cluster runs there any more. Abandon this release and start again " +
			"with the key kept."
	case hostStepRefusalTargetUnavailable, pbmReasonNoAgentConnected:
		return "Cannot remove the storage key from a host: it is not connected. Bring it back and resume" + keep
	case reasonOperationTimedOut:
		if wait == nil {
			wait = &operationWait{}
		}
		return releaseTimeoutText(wait.Reason) + keep
	case elevationReasonCannotElevate, elevationReasonSudoLimited, elevationReasonNoNewPrivileges:
		return "Cannot remove the storage key from a host: pmm-agent cannot run commands as root there. Correct that and resume" + keep
	default:
		return "The check before the release did not pass. Resume to check again" + keep
	}
}

// releaseUnread returns what checkUnread finds for the members that hold the storage key a release removes, beside the
// cluster's other members.
func releaseUnread(ctx context.Context, reader factObservationReader, op *models.OmOperation, now time.Time) ([]string, bool, error) {
	params := releaseParamsOf(op)
	if !params.removesKeys() {
		return nil, true, nil
	}
	others := make([]string, 0, len(params.Members))
	for _, member := range params.Members {
		if !slices.ContainsFunc(params.Keys.Holders, func(holder pbmMember) bool { return holder.MemberID == member.MemberID }) {
			others = append(others, member.MemberID)
		}
	}
	return checkUnread(ctx, reader, op, params.Keys.Holders, others, now)
}

// releaseUnreadAt returns the time as of which to read which hosts a release's check waits for, or did when it ended, and whether to.
func releaseUnreadAt(op *models.OmOperation, now time.Time) (time.Time, bool) {
	switch {
	case op.Status == models.OmOperationChecking:
		return now, checkWaitsLong(op, now)
	case op.FinishedAt == nil:
		return time.Time{}, false
	case op.Status == models.OmOperationFailed:
		return *op.FinishedAt, op.ErrorCode != nil && *op.ErrorCode == reasonOperationTimedOut
	case op.Status == models.OmOperationCancelled:
		// An answer counts however old it is: a release can wait long for its confirmation before it is cancelled.
		return checkingSince(op), checkWaitsLong(op, *op.FinishedAt)
	}
	return time.Time{}, false
}

// releaseWaitingOf returns what a release's check waits for, without the hosts that hold the storage key.
func releaseWaitingOf(ctx context.Context, reader factObservationReader, op *models.OmOperation, now time.Time) (operationWait, error) {
	hosts, answered, err := releaseUnread(ctx, reader, op, now)
	switch {
	case err != nil:
		return operationWait{Reason: waitReasonReadFailed}, err
	case !answered:
		return operationWait{Reason: waitReasonUnanswered}, nil
	case len(hosts) > 0:
		return operationWait{Reason: pbmReasonMembersUnread}, nil
	default:
		return operationWait{Reason: waitReasonPlanPending}, nil
	}
}

// releaseWaitingText says what a release's check waits for, as viewers read it.
func releaseWaitingText(reason string) string {
	switch reason {
	case waitReasonReadFailed:
		return "PMM cannot find out yet what this release has to do on the hosts, and keeps trying. Check that PMM Extensions runs " +
			"and that PMM Server can reach it."
	case waitReasonUnanswered:
		return checkUnanswered + ", or cancel this release and start again with the key kept."
	case pbmReasonMembersUnread:
		return "Cannot remove the storage key yet: a member has not answered. Bring its host back, or cancel this release and start " +
			"again with the key kept."
	case waitReasonPlanPending:
		return "PMM is still working out what to do on the hosts. If this lasts, check that PMM Extensions runs."
	}
	return ""
}

// releaseTimeoutText says why the check before a release that removes a storage key ran out of time, as viewers read it.
func releaseTimeoutText(reason string) string {
	const ended = "The check before the release did not end in time"
	switch reason {
	case waitReasonReadFailed:
		return ended + ": PMM could not read what the members answered. Check that PMM Extensions runs and that PMM Server can reach it, then resume"
	case waitReasonUnanswered:
		return ended + ": no data-bearing member answered. Check that their pmm-agents are connected, then resume"
	case pbmReasonMembersUnread:
		return ended + ": a member did not answer. Bring its host back and resume"
	}
	return ended + ". Resume to check again"
}

// releaseCheckHosts returns the hosts for which the check before a release stopped it: the one it names, or all when no pmm-agent is connected.
func releaseCheckHosts(op *models.OmOperation, keys *releaseKeys) ([]string, error) {
	if *op.ErrorCode == releaseReasonHostGone {
		return formerHostNames(keys.Elsewhere), nil
	}
	var fields checkFailureFields
	err := json.Unmarshal(op.ErrorFields, &fields)
	if err != nil {
		return nil, fmt.Errorf("failed to read why the check of release %s failed: %w", op.ID, err)
	}
	allAway := *op.ErrorCode == pbmReasonNoAgentConnected
	var hosts []string
	for _, holder := range keys.Holders {
		if allAway || holder.MemberID == fields.Path {
			hosts = append(hosts, holder.Host)
		}
	}
	return hosts, nil
}

// releaseKeyStep is the newest attempt of a storage key step.
type releaseKeyStep struct {
	status models.OmStepStatus
	ref    pbmStepRef
}

// releaseKeyStepsOf returns the newest storage key step of each target of a release: a member's, and the replica set's check of all.
func releaseKeyStepsOf(q *reform.Querier, operationID string) (map[string]releaseKeyStep, error) {
	rows, err := q.SelectAllFrom(models.OmOperationStepTable, "WHERE operation_id = $1 AND step IN ($2, $3) ORDER BY attempt",
		operationID, pbmStorageKeyStep, releaseKeyCheckStep)
	if err != nil {
		return nil, fmt.Errorf("failed to read the storage key steps of operation %s: %w", operationID, err)
	}
	steps := make(map[string]releaseKeyStep, len(rows))
	for _, row := range rows {
		step := row.(*models.OmOperationStep) //nolint:forcetypeassert
		found := releaseKeyStep{status: step.Status}
		if len(step.Result) > 0 {
			err = json.Unmarshal(step.Result, &found.ref)
			if err != nil {
				return nil, fmt.Errorf("failed to read the reference of step %s: %w", step.ID, err)
			}
		}
		steps[step.TargetID] = found
	}
	return steps, nil
}

// GetReleasePlan returns the storage key a person has to decide about before a release starts, and the cluster's open release.
func (s *Service) GetReleasePlan(ctx context.Context, req *omv1.GetReleasePlanRequest) (*omv1.GetReleasePlanResponse, error) {
	resp := &omv1.GetReleasePlanResponse{}
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := findReleasableCluster(tx, req.GetClusterId())
		if err != nil {
			return err
		}
		open, err := openReleaseOperation(tx, req.GetClusterId())
		if err != nil {
			return err
		}
		if open != nil {
			resp.OperationId = &open.ID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	scans, err := s.scanStorageKeys(ctx, s.db.Querier, req.GetClusterId())
	if err != nil {
		return nil, releaseKeyError(err)
	}
	keys, err := heldStorageKeys(s.db.Querier, req.GetClusterId(), scans)
	if err != nil {
		return nil, releaseKeyError(err)
	}
	resp.StorageKey = keys.toProto()
	return resp, nil
}

// GetReleaseReport returns what a release does, or did, with the storage key on the members.
func (s *Service) GetReleaseReport(ctx context.Context, req *omv1.GetReleaseReportRequest) (*omv1.GetReleaseReportResponse, error) {
	if !models.IsUUID(req.GetOperationId()) {
		return nil, status.Error(codes.NotFound, "release not found")
	}
	op, _, err := getOperation(s.db.Querier, req.GetOperationId())
	if err != nil {
		return nil, operationReadError(err)
	}
	if op.Kind != releaseKind {
		return nil, status.Error(codes.NotFound, "release not found")
	}
	params := releaseParamsOf(op)
	resp := &omv1.GetReleaseReportResponse{
		OperationId: op.ID, ClusterId: params.ClusterID, KeepStorageKey: params.KeepStorageKey, StorageKey: params.Keys.toProto(),
	}
	if params.Keys == nil {
		return resp, nil
	}
	if op.StartedAt == nil {
		if op.Status == models.OmOperationFailed && op.ErrorCode != nil && params.removesKeys() {
			resp.FailedHosts, err = releaseCheckHosts(op, params.Keys)
			if err != nil {
				return nil, status.Error(codes.Internal, err.Error())
			}
			slices.Sort(resp.FailedHosts)
			resp.FailedHosts = slices.Compact(resp.FailedHosts)
		}
		now := time.Now()
		at, ask := releaseUnreadAt(op, now)
		if ask && s.pbmFactReader != nil {
			readCtx, cancel := context.WithTimeout(ctx, pbmWaitingReadWait)
			defer cancel()
			resp.UnreadHosts, _, err = releaseUnread(readCtx, s.pbmFactReader, op, at)
			if err != nil {
				s.l.WithField("operation_id", op.ID).WithError(err).Debug("failed to read which hosts the release waits for")
			}
			resp.UnreadHosts = s.unreadHosts.settle(op.ID, resp.UnreadHosts, len(resp.UnreadHosts) == 0, err, now)
		}
		return resp, nil
	}
	steps, err := releaseKeyStepsOf(s.db.Querier, op.ID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if params.KeepStorageKey {
		resp.UncleanedHosts = formerHostNames(params.Keys.Elsewhere)
	}
	if check := steps[params.ReplicaSetID]; check.status == models.OmStepFailed {
		resp.FailedHosts = check.ref.Nodes
	}
	for _, holder := range params.Keys.Holders {
		step, ran := steps[holder.MemberID]
		switch {
		case params.KeepStorageKey && op.Status == models.OmOperationSucceeded && (!ran || step.ref.Reason != ""):
			resp.UncleanedHosts = append(resp.UncleanedHosts, holder.Host)
		case !params.KeepStorageKey && (step.status == models.OmStepSucceeded || step.ref.KeyGone):
			resp.RemovedHosts = append(resp.RemovedHosts, holder.Host)
		case step.status == models.OmStepFailed && !params.KeepStorageKey:
			resp.FailedHosts = append(resp.FailedHosts, holder.Host)
		}
	}
	slices.Sort(resp.UncleanedHosts)
	slices.Sort(resp.RemovedHosts)
	slices.Sort(resp.FailedHosts)
	return resp, nil
}

// toProto maps the key to its wire form, or nil when there is none.
func (k *releaseKeys) toProto() *omv1.ReleaseStorageKey {
	if k == nil {
		return nil
	}
	return &omv1.ReleaseStorageKey{
		Hosts: k.hosts(), Scope: sourceToProto(k.Scope), ProjectNames: k.ProjectNames, OnEveryMember: k.OnEveryMember,
	}
}

// releaseKeyError maps an error of finding the storage keys to a client error.
func releaseKeyError(err error) error {
	if _, ok := status.FromError(err); ok {
		return err
	}
	return status.Error(codes.Internal, err.Error())
}

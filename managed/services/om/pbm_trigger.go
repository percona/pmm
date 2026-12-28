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
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// pbmTarget is what a member's host step needs from the inventory host it runs on.
type pbmTarget struct {
	executorHost string
	observed     map[string]any
}

// InstallPbm records a checking operation that installs Percona Backup for MongoDB on a managed replica set's
// data-bearing members, converging what an unfinished install left, or returns the one already open; it is admin-only.
func (s *Service) InstallPbm(ctx context.Context, req *omv1.InstallPbmRequest) (*omv1.InstallPbmResponse, error) {
	clusterID := req.GetClusterId()
	if clusterID == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}
	version := cmp.Or(req.GetPbmVersion(), defaultPBMVersion)
	if !pbmInstallable(version) {
		return nil, status.Errorf(codes.InvalidArgument,
			"PBM %s is older than %s, the oldest release PMM installs", version, pbmOldestRestorable)
	}
	existing, err := s.openPbmTrigger(ctx, clusterID, pbmInstallKind)
	if err != nil || existing != "" {
		return &omv1.InstallPbmResponse{OperationId: existing}, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, false)
	if err != nil {
		return nil, err
	}
	support := s.readInstallSupport(ctx)
	if support.err != nil {
		return nil, support.err
	}
	operationID, err := s.triggerPbm(ctx, clusterID, pbmInstallKind, func(tx *reform.TX, params *pbmParams) error {
		owner, err := acceptedBackupOwner(tx.Querier, clusterID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		if owner == backupOwnerOperations {
			return status.Errorf(codes.FailedPrecondition,
				"PMM already installed Percona Backup for MongoDB on cluster %s; to install it again, uninstall it first, then "+
					"install it and configure it once more; the backup settings and the backups are kept", clusterID)
		}
		err = sealPbmMembers(tx, params, targets, nil)
		if err != nil {
			return err
		}
		leftovers, err := pbmItemMembers(tx.Querier, clusterID, pbmItemPurpose)
		if err != nil {
			return err
		}
		for i, member := range params.Members {
			params.Members[i].PmmItems = leftovers[member.MemberID]
			reason, _ := support.releaseReason(targets[member.NodeID].observed)
			if reason != "" {
				return status.Errorf(codes.FailedPrecondition, "member %s cannot take the backup agent: %s", member.Host, reason)
			}
		}
		params.PbmVersion = version
		params.PbmSecretID, err = ensurePbmSecret(tx, clusterID, params.ReplicaSetID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &omv1.InstallPbmResponse{OperationId: operationID}, nil
}

// UninstallPbm records a checking operation that, once confirmed, removes the Percona Backup for MongoDB that PMM
// installed on a managed cluster, or returns the one already open; it is admin-only.
func (s *Service) UninstallPbm(ctx context.Context, req *omv1.UninstallPbmRequest) (*omv1.UninstallPbmResponse, error) {
	clusterID := req.GetClusterId()
	if clusterID == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}
	existing, err := s.openPbmTrigger(ctx, clusterID, pbmUninstallKind)
	if err != nil || existing != "" {
		return &omv1.UninstallPbmResponse{OperationId: existing}, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return nil, err
	}
	operationID, err := s.triggerPbm(ctx, clusterID, pbmUninstallKind, func(tx *reform.TX, params *pbmParams) error {
		// Its user lifts the block.
		err := refuseWriteBlocked(tx, clusterID)
		if err != nil {
			return err
		}
		live, err := livePbmItems(tx.Querier, clusterID, pbmHostItemPurposes...)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		if live == 0 {
			return status.Errorf(codes.FailedPrecondition,
				"PMM did not install Percona Backup for MongoDB on cluster %s, so it does not uninstall it", clusterID)
		}
		withItems, err := pbmItemMembers(tx.Querier, clusterID, pbmHostItemPurposes...)
		if err != nil {
			return err
		}
		params.PbmSecretID, err = currentPbmSecret(tx, clusterID, params.ReplicaSetID)
		if err != nil {
			return err
		}
		err = sealPbmMembers(tx, params, targets, withItems)
		if err != nil {
			return err
		}
		return refuseUnsteppedPbmItems(tx, params, withItems)
	})
	if err != nil {
		return nil, err
	}
	return &omv1.UninstallPbmResponse{OperationId: operationID}, nil
}

// openPbmTrigger returns the cluster's open operation of the kind before any host is read, so a repeated trigger
// reaches an operation whose host went away.
func (s *Service) openPbmTrigger(ctx context.Context, clusterID, kind string) (string, error) {
	var existing string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		_, err := findPbmCluster(tx, clusterID)
		if err != nil {
			return err
		}
		existing, err = openPbmOperation(tx, clusterID, kind)
		return err
	})
	if err != nil {
		return "", err
	}
	return existing, nil
}

// triggerPbm returns the open operation of the kind for the cluster, or seals a new plan and records it checking on a
// scan requested as it begins.
func (s *Service) triggerPbm(
	ctx context.Context, clusterID, kind string, seal func(tx *reform.TX, params *pbmParams) error,
) (string, error) {
	var operationID string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, err := findPbmCluster(tx, clusterID)
		if err != nil {
			return err
		}
		existing, err := openPbmOperation(tx, clusterID, kind)
		if err != nil || existing != "" {
			operationID = existing
			return err
		}
		err = refusePbmBusyCluster(tx, clusterID)
		if err != nil {
			return err
		}
		params := pbmParams{ClusterID: cluster.ID, ClusterName: cluster.Name}
		params.ReplicaSetID, params.ReplicaSetName, err = clusterLiveReplicaSet(tx, clusterID)
		if err != nil {
			return err
		}
		params.AutomationUsername, params.AutomationSecretID, _, err = clusterAutomationUser(tx, clusterID)
		if err != nil {
			return err
		}
		if params.AutomationSecretID == "" {
			return status.Errorf(codes.FailedPrecondition, "cluster %s has no PMM automation user to manage the backup agent's user with", clusterID)
		}
		err = seal(tx, &params)
		if err != nil {
			return err
		}
		operationID, err = recordPbmOperation(tx, kind, models.OmTriggerUser, params, pbmDeadline)
		return err
	})
	if err != nil {
		return "", err
	}
	return operationID, nil
}

// recordPbmOperation records a checking operation with the sealed plan, on a scan requested as it begins.
func recordPbmOperation(
	tx *reform.TX, kind string, trigger models.OmOperationTrigger, params pbmParams, deadline time.Duration,
) (string, error) {
	encoded, err := json.Marshal(params)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to seal the backup-agent plan: %s", err)
	}
	actor := operationPrincipal
	if trigger != models.OmTriggerUser {
		actor = string(trigger)
	}
	operationID := uuid.New().String()
	now := models.Now()
	err = tx.Insert(&models.OmOperation{
		ID:                operationID,
		Kind:              kind,
		KindVersion:       1,
		ClusterID:         &params.ClusterID,
		Status:            models.OmOperationChecking,
		DeadlineAt:        deadlineFromNow(deadline),
		Version:           1,
		ParamsRevision:    1,
		Trigger:           trigger,
		Principal:         encodeJSON(map[string]string{"actor": actor}),
		Params:            encoded,
		ErrorFields:       []byte("{}"),
		CreatedAt:         now,
		RescanRequestedAt: new(now),
	})
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to record the backup-agent operation: %s", err)
	}
	return operationID, nil
}

// pbmTargets reads the inventory host of each data-bearing member a step may run on, by node id; with itemsOnly set, only the
// members PMM installed the backup agent on have to have one.
func (s *Service) pbmTargets(ctx context.Context, clusterID string, itemsOnly bool) (map[string]pbmTarget, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}
	if s.backup == nil || s.dbops == nil {
		return nil, status.Error(codes.FailedPrecondition, extensionsNotConfigured)
	}
	members, err := pbmCandidateMembers(s.db.Querier, clusterID)
	if err != nil {
		return nil, err
	}
	withItems, err := pbmItemMembers(s.db.Querier, clusterID, pbmHostItemPurposes...)
	if err != nil {
		return nil, err
	}
	targets := make(map[string]pbmTarget, len(members))
	for _, member := range members {
		if member.NodeID == nil {
			continue
		}
		host := extensionsHost{}
		err = probe.call(ctx, inventoryCall{method: http.MethodGet, path: inventoryPath("hosts", *member.NodeID)}, &host)
		if err != nil && (!itemsOnly || withItems[member.ID]) {
			return nil, err
		}
		if err != nil || host.ExecutorHost == nil || *host.ExecutorHost == "" {
			if itemsOnly && !withItems[member.ID] {
				continue
			}
			return nil, status.Errorf(codes.FailedPrecondition, "the node of member %s has no pmm-agent to run the backup agent's steps", member.Host)
		}
		targets[*member.NodeID] = pbmTarget{executorHost: *host.ExecutorHost, observed: host.Observed}
	}
	return targets, nil
}

// sealPbmMembers seals the cluster's data-bearing members, marking for a host step every member when withItems is
// nil, else the members it names; a member to step on needs a node of its own, an executor and a known OS.
func sealPbmMembers(tx *reform.TX, params *pbmParams, targets map[string]pbmTarget, withItems map[string]bool) error {
	members, err := pbmCandidateMembers(tx.Querier, params.ClusterID)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return status.Errorf(codes.FailedPrecondition, "cluster %s has no data-bearing member with a monitored service", params.ClusterID)
	}
	hostOfNode := make(map[string]string, len(members))
	for _, member := range members {
		sealed := pbmMember{MemberID: member.ID, Host: member.Host, ServiceID: *member.ServiceID}
		sealed.HostStep = withItems == nil || withItems[member.ID]
		if sealed.HostStep {
			if member.NodeID == nil {
				return status.Errorf(codes.FailedPrecondition, "member %s is not linked to a PMM node", member.Host)
			}
			other, shared := hostOfNode[*member.NodeID]
			if shared {
				return status.Errorf(codes.FailedPrecondition,
					"members %s and %s run on one node, which runs one backup agent", other, member.Host)
			}
			hostOfNode[*member.NodeID] = member.Host
			target, ok := targets[*member.NodeID]
			if !ok {
				return status.Errorf(codes.Aborted, "the members of cluster %s changed while the request was read; retry", params.ClusterID)
			}
			sealed.NodeID = *member.NodeID
			sealed.ExecutorHost = target.executorHost
			osID, _ := target.observed["os_id"].(string)
			if osID == "" {
				return status.Errorf(codes.FailedPrecondition, "no scan has reported the operating system of member %s yet", member.Host)
			}
			sealed.OS = osID
		} else if member.NodeID != nil {
			target := targets[*member.NodeID]
			osID, _ := target.observed["os_id"].(string)
			if target.executorHost != "" && osID != "" {
				sealed.NodeID, sealed.ExecutorHost, sealed.OS = *member.NodeID, target.executorHost, osID
			}
		}
		params.Members = append(params.Members, sealed)
	}
	return nil
}

// refuseUnsteppedPbmItems refuses an uninstall that would leave backup-agent items on a member it cannot step on.
func refuseUnsteppedPbmItems(tx *reform.TX, params *pbmParams, withItems map[string]bool) error {
	stepped := make(map[string]bool, len(params.Members))
	for _, member := range params.Members {
		stepped[member.MemberID] = member.HostStep
	}
	for _, memberID := range slices.Sorted(maps.Keys(withItems)) {
		if stepped[memberID] {
			continue
		}
		var host string
		err := tx.QueryRow("SELECT host FROM om_cluster_members WHERE id = $1", memberID).Scan(&host)
		if err != nil {
			return status.Errorf(codes.Internal, "failed to read member %s: %s", memberID, err)
		}
		return status.Errorf(codes.FailedPrecondition,
			"member %s has backup-agent items but no monitored service to remove them through", host)
	}
	return nil
}

// pbmCandidateMembers returns the cluster's live data-bearing members that have a monitored service, in id order.
func pbmCandidateMembers(q *reform.Querier, clusterID string) ([]*models.OmClusterMember, error) {
	rows, err := q.SelectAllFrom(models.OmClusterMemberTable,
		"WHERE cluster_id = $1 AND removed_at IS NULL AND process = $2 AND NOT is_arbiter AND service_id IS NOT NULL ORDER BY id",
		clusterID, models.OmMemberMongod)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list the cluster members: %s", err)
	}
	members := make([]*models.OmClusterMember, 0, len(rows))
	for _, row := range rows {
		members = append(members, row.(*models.OmClusterMember)) //nolint:forcetypeassert
	}
	return members, nil
}

// pbmItemMembers returns the members that carry live items of the given purposes.
func pbmItemMembers(q *reform.Querier, clusterID string, purposes ...string) (map[string]bool, error) {
	rows, err := q.Query(
		"SELECT DISTINCT member_id FROM om_owned_items WHERE cluster_id = $1 AND purpose = ANY($2) AND state <> $3 AND member_id IS NOT NULL",
		clusterID, pq.Array(purposes), models.OmOwnedRemoved)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read the backup agent's items: %s", err)
	}
	defer rows.Close() //nolint:errcheck
	members := make(map[string]bool)
	for rows.Next() {
		var memberID string
		err = rows.Scan(&memberID)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to read the backup agent's items: %s", err)
		}
		members[memberID] = true
	}
	err = rows.Err()
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read the backup agent's items: %s", err)
	}
	return members, nil
}

// findPbmCluster loads and row-locks a cluster, so concurrent triggers serialize, and refuses one a backup-agent
// operation does not apply to: only a managed replica set.
func findPbmCluster(tx *reform.TX, clusterID string) (*models.OmCluster, error) {
	notFound := status.Errorf(codes.NotFound, "managed cluster %s was not found", clusterID)
	if !models.IsUUID(clusterID) {
		return nil, notFound
	}
	row, err := tx.SelectOneFrom(models.OmClusterTable, "WHERE id = $1 FOR UPDATE", clusterID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, notFound
		}
		return nil, status.Errorf(codes.Internal, "failed to load the cluster: %s", err)
	}
	cluster := row.(*models.OmCluster) //nolint:forcetypeassert
	if cluster.Kind != models.OmClusterReplicaSet {
		return nil, status.Errorf(codes.FailedPrecondition, "the backup agent is managed on a replica-set cluster only, not a %s cluster", cluster.Kind)
	}
	if cluster.Status != models.OmClusterManaged {
		return nil, status.Errorf(codes.FailedPrecondition, "cluster %s is %s, not a managed cluster", clusterID, cluster.Status)
	}
	return cluster, nil
}

// openPbmOperation returns the open operation of the kind for the cluster so a repeated trigger returns it, and
// refuses while a backup-agent operation of another kind is open.
func openPbmOperation(tx *reform.TX, clusterID, kind string) (string, error) {
	var id, openKind string
	var openStatus models.OmOperationStatus
	err := tx.QueryRow(
		"SELECT id, kind, status FROM om_operations "+
			"WHERE kind = ANY($1) AND cluster_id = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1",
		pq.Array(pbmKinds), clusterID).Scan(&id, &openKind, &openStatus)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", nil
		}
		return "", status.Errorf(codes.Internal, "failed to check for an open backup-agent operation: %s", err)
	}
	if openKind != kind {
		return "", busyClusterError(clusterID, openKind+" operation", id, openStatus)
	}
	return id, nil
}

// refusePbmBusyCluster refuses while another operation holds the cluster's backup lock or the cluster exclusively.
func refusePbmBusyCluster(tx *reform.TX, clusterID string, but ...string) error {
	var holder string
	var holderStatus models.OmOperationStatus
	err := tx.QueryRow(
		"SELECT o.id, o.status FROM om_locks l JOIN om_operations o ON o.id = l.operation_id WHERE l.resource_id = $1 "+
			"AND (l.resource_kind = 'pbm_op' OR (l.resource_kind = 'cluster' AND l.mode = $2)) "+
			"AND NOT (l.operation_id::text = ANY($3)) LIMIT 1",
		clusterID, models.OmLockExclusive, pq.Array(append([]string{}, but...))).Scan(&holder, &holderStatus)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil
		}
		return status.Errorf(codes.Internal, "failed to check the cluster's locks: %s", err)
	}
	return busyClusterError(clusterID, "operation", holder, holderStatus)
}

// busyClusterError refuses while the operation is open on the cluster; a failed one stays so until an admin ends it.
func busyClusterError(clusterID, operation, id string, opStatus models.OmOperationStatus) error {
	if opStatus == models.OmOperationFailed {
		return status.Errorf(codes.FailedPrecondition, "cluster %s: %s %s failed and is still open; end it first", clusterID, operation, id)
	}
	return status.Errorf(codes.FailedPrecondition, "cluster %s is busy with %s %s", clusterID, operation, id)
}

// currentPbmSecret returns the id of the replica set's current backup-agent user secret, or empty when there is none.
func currentPbmSecret(tx *reform.TX, clusterID, replicaSetID string) (string, error) {
	var id string
	err := tx.QueryRow(
		"SELECT id FROM om_secrets WHERE purpose = $1 AND cluster_id = $2 AND replica_set_ref = $3 AND generation = $4",
		pbmSecretPurpose, clusterID, replicaSetID, models.OmSecretCurrent).Scan(&id)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", status.Errorf(codes.Internal, "failed to read the backup agent's secret: %s", err)
	}
	return id, nil
}

// ensurePbmSecret returns the replica set's current backup-agent user secret, generating a password when there
// is none; an earlier install that did not finish left the one its user may already have.
func ensurePbmSecret(tx *reform.TX, clusterID, replicaSetID string) (string, error) {
	id, err := currentPbmSecret(tx, clusterID, replicaSetID)
	if err != nil || id != "" {
		return id, err
	}
	password, err := newRandomPassword(pbmPasswordBytes)
	if err != nil {
		return "", status.Error(codes.Internal, err.Error())
	}
	secret := &models.OmSecret{
		Purpose:       pbmSecretPurpose,
		ClusterID:     &clusterID,
		ReplicaSetRef: &replicaSetID,
		Generation:    models.OmSecretCurrent,
		Username:      new(pbmUsername),
		Payload:       models.OmSecretPayload(password),
	}
	err = models.CreateOmSecret(tx.Querier, secret)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to record the backup agent's secret: %s", err)
	}
	return secret.ID, nil
}

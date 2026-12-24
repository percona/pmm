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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Import secret purposes, written operation-scoped during checking and swapped to cluster-scoped copies at
// confirm; the administrator secret is deleted on any terminal state.
const (
	importSecretAdministrator = "administrator"
	importSecretTLSCA         = "tls_ca"
	importSecretTLSClient     = "tls_client"
)

// TriggerImport records a checking import operation that adopts the replica set a seed MongoDB service
// belongs to; it stores the connection secrets operation-scoped and is idempotent per seed, admin-only.
func (s *Service) TriggerImport(ctx context.Context, req *omv1.TriggerImportRequest) (*omv1.TriggerImportResponse, error) { //nolint:gocognit
	seedServiceID := req.GetSeedServiceId()
	if seedServiceID == "" {
		return nil, status.Error(codes.InvalidArgument, "seed_service_id is required")
	}
	route := importRouteShowCommand
	if req.GetAdminUsername() != "" {
		route = importRouteAdminCreds
	}

	// Arbiters PMM does not monitor have no service, so read them from the config the monitored members
	// export; best-effort and queried outside the transaction so no VM call is held inside it.
	arbiters := s.discoverUnmonitoredArbiters(ctx, seedServiceID)

	var operationID string
	var showCommand string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		origin, boundClusterID, txErr := classifyImportSeed(tx, seedServiceID)
		if txErr != nil {
			return txErr
		}
		seedHost, txErr := resolveSeedHost(tx, seedServiceID)
		if txErr != nil {
			return txErr
		}
		existing, txErr := openImportOperation(tx, seedServiceID)
		if txErr != nil {
			return txErr
		}
		if existing != "" {
			operationID = existing
			return nil
		}

		members, replicaSetName, txErr := discoverReplicaSetMembers(tx, seedServiceID)
		if txErr != nil {
			return txErr
		}
		for i := range arbiters {
			arbiters[i].RSMemberID = int32(len(members)) //nolint:gosec
			members = append(members, arbiters[i])
		}
		clusterID, replicaSetID := boundClusterID, ""
		if clusterID == "" {
			clusterID, replicaSetID = uuid.New().String(), uuid.New().String()
		} else {
			replicaSetID, txErr = bindRecordedCluster(tx, clusterID, members)
			if txErr != nil {
				return txErr
			}
		}

		operationID = uuid.New().String()
		params := importParams{
			SeedServiceID:  seedServiceID,
			SeedHost:       seedHost,
			AuthSource:     req.GetAuthSource(),
			Mechanism:      req.GetMechanism(),
			ProjectID:      req.GetProjectId(),
			Route:          route,
			Origin:         origin,
			ClusterID:      clusterID,
			ReplicaSetID:   replicaSetID,
			ReplicaSetName: replicaSetName,
			Members:        members,
		}
		initial, marshalErr := json.Marshal(params)
		if marshalErr != nil {
			return status.Errorf(codes.Internal, "failed to seal the import plan: %s", marshalErr)
		}
		op := &models.OmOperation{
			ID:             operationID,
			Kind:           importKind,
			KindVersion:    1,
			ClusterID:      nil,
			Status:         models.OmOperationChecking,
			Version:        1,
			ParamsRevision: 1,
			Trigger:        models.OmTriggerUser,
			Principal:      []byte(`{"actor":"operator"}`),
			Params:         initial,
			ErrorFields:    []byte("{}"),
		}
		insertErr := tx.Insert(op)
		if insertErr != nil {
			return status.Errorf(codes.Internal, "failed to record the import operation: %s", insertErr)
		}

		if route == importRouteAdminCreds {
			secretID, secretErr := storeImportSecret(tx, operationID, importSecretAdministrator,
				req.GetAdminUsername(), req.GetAdminPassword(), true)
			if secretErr != nil {
				return secretErr
			}
			params.AdminSecretID = secretID
		}
		if req.GetTlsCa() != "" {
			ref, secretErr := storeImportSecret(tx, operationID, importSecretTLSCA, "", req.GetTlsCa(), false)
			if secretErr != nil {
				return secretErr
			}
			params.TLSCARef = ref
		}
		if req.GetTlsClient() != "" {
			ref, secretErr := storeImportSecret(tx, operationID, importSecretTLSClient, "", req.GetTlsClient(), false)
			if secretErr != nil {
				return secretErr
			}
			params.TLSClientRef = ref
		}
		if route == importRouteShowCommand {
			automationPassword, pwErr := newRandomPassword()
			if pwErr != nil {
				return status.Errorf(codes.Internal, "failed to generate the automation password: %s", pwErr)
			}
			secretErr := storeImportAutomationSecret(tx, operationID, automationPassword)
			if secretErr != nil {
				return secretErr
			}
			showCommand = buildCreateUserCommand(automationUsername, automationPassword, automationUserRoles)
		}

		encoded, marshalErr := json.Marshal(params)
		if marshalErr != nil {
			return status.Errorf(codes.Internal, "failed to seal the import plan: %s", marshalErr)
		}
		op.Params = encoded
		updateErr := tx.Update(op)
		if updateErr != nil {
			return status.Errorf(codes.Internal, "failed to seal the import plan: %s", updateErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	resp := &omv1.TriggerImportResponse{OperationId: operationID}
	if showCommand != "" {
		resp.ShowCommand = &showCommand
	}
	return resp, nil
}

// storeImportAutomationSecret stores the automation user's generated password operation-scoped and
// pending at trigger, so the show-a-command route can display the password and the confirm reuse it.
func storeImportAutomationSecret(tx *reform.TX, operationID, password string) error {
	username := automationUsername
	secret := &models.OmSecret{
		Purpose:     importSecretAutomation,
		OperationID: &operationID,
		Generation:  models.OmSecretPending,
		Username:    &username,
		Payload:     models.OmSecretPayload(password),
	}
	err := models.CreateOmSecret(tx.Querier, secret)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to store the import automation secret: %s", err)
	}
	return nil
}

// buildCreateUserCommand renders the show-a-command mongosh command: it creates PMM's automation user, or
// resets its password and roles when one lingers, so a re-run always installs this operation's generated password.
func buildCreateUserCommand(username, password string, roles []extensionsRoleSpec) string {
	parts := make([]string, 0, len(roles))
	for _, role := range roles {
		parts = append(parts, fmt.Sprintf("{role: %q, db: %q}", role.Role, role.DB))
	}
	rolesJS := fmt.Sprintf("[%s]", strings.Join(parts, ", "))
	return fmt.Sprintf(`(function(){const admin=db.getSiblingDB("admin");const user=%q;const pwd=%q;const roles=%s;`+
		`admin.getUser(user)?admin.updateUser(user,{pwd:pwd,roles:roles}):admin.createUser({user:user,pwd:pwd,roles:roles})})()`,
		username, password, rolesJS)
}

// classifyImportSeed validates the seed is a MongoDB service and decides the import's origin: a managed
// cluster is refused, a monitored installed cluster is a reuse, and a service with no record is an import.
func classifyImportSeed(tx *reform.TX, seedServiceID string) (string, string, error) {
	service, err := models.FindServiceByID(tx.Querier, seedServiceID)
	if err != nil {
		return "", "", status.Errorf(codes.NotFound, "seed service %s was not found", seedServiceID)
	}
	if service.ServiceType != models.MongoDBServiceType {
		return "", "", status.Errorf(codes.FailedPrecondition, "seed service %s is not a MongoDB service", seedServiceID)
	}

	var clusterID string
	err = tx.QueryRow(
		"SELECT c.id FROM om_cluster_members m JOIN om_clusters c ON c.id = m.cluster_id "+
			"WHERE m.service_id = $1 AND m.removed_at IS NULL AND c.removed_at IS NULL LIMIT 1",
		seedServiceID).Scan(&clusterID)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return importOriginImported, "", nil
		}
		return "", "", status.Errorf(codes.Internal, "failed to check the seed's cluster: %s", err)
	}

	row, err := tx.FindByPrimaryKeyFrom(models.OmClusterTable, clusterID)
	if err != nil {
		return "", "", status.Errorf(codes.Internal, "failed to load the seed's cluster: %s", err)
	}
	cluster := row.(*models.OmCluster) //nolint:forcetypeassert
	if cluster.Status == models.OmClusterManaged {
		return "", "", status.Errorf(codes.FailedPrecondition, "the seed's cluster %s is already managed", clusterID)
	}
	if cluster.Origin == models.OmClusterInstalled && cluster.Status == models.OmClusterMonitored {
		return importOriginInstalled, clusterID, nil
	}
	return "", "", status.Errorf(codes.FailedPrecondition,
		"the seed's cluster %s is %s/%s, which import does not adopt", clusterID, cluster.Origin, cluster.Status)
}

// resolveSeedHost returns the host the seed connects to: the service's own address, or its node's address
// when the service carries none.
func resolveSeedHost(tx *reform.TX, seedServiceID string) (string, error) {
	service, err := models.FindServiceByID(tx.Querier, seedServiceID)
	if err != nil {
		return "", status.Errorf(codes.NotFound, "seed service %s was not found", seedServiceID)
	}
	return serviceHost(tx, service)
}

// serviceHost returns the host a service runs on: its own address, or its node's when it carries none.
func serviceHost(tx *reform.TX, service *models.Service) (string, error) {
	if service.Address != nil && *service.Address != "" {
		return *service.Address, nil
	}
	node, err := models.FindNodeByID(tx.Querier, service.NodeID)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to resolve the host of service %s: %s", service.ServiceID, err)
	}
	if node.Address == "" {
		return "", status.Errorf(codes.FailedPrecondition, "service %s has no reachable address", service.ServiceID)
	}
	return node.Address, nil
}

// memberExecutorHost returns the host a drop-user/create-user step dispatches to for a member: the node's
// own address, which names the executor client, not the service's bind address, which is often 127.0.0.1.
func memberExecutorHost(tx *reform.TX, service *models.Service) (string, error) {
	node, err := models.FindNodeByID(tx.Querier, service.NodeID)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to resolve the host of service %s: %s", service.ServiceID, err)
	}
	if node.Address != "" {
		return node.Address, nil
	}
	if node.NodeName != "" {
		return node.NodeName, nil
	}
	return "", status.Errorf(codes.FailedPrecondition, "node %s has no address", service.NodeID)
}

// discoverReplicaSetMembers enumerates the seed's replica set from the inventory PMM already has -- every
// monitored MongoDB service sharing the seed's cluster and replication set -- as a preallocated member each.
func discoverReplicaSetMembers(tx *reform.TX, seedServiceID string) ([]importMember, string, error) {
	seed, err := models.FindServiceByID(tx.Querier, seedServiceID)
	if err != nil {
		return nil, "", status.Errorf(codes.NotFound, "seed service %s was not found", seedServiceID)
	}
	if seed.ReplicationSet == "" {
		return nil, "", status.Errorf(codes.FailedPrecondition,
			"seed service %s is not labelled with a replica set, so its members cannot be discovered", seedServiceID)
	}
	mongodb := models.MongoDBServiceType
	services, err := models.FindServices(tx.Querier, models.ServiceFilters{ServiceType: &mongodb})
	if err != nil {
		return nil, "", status.Errorf(codes.Internal, "failed to list the monitored MongoDB services: %s", err)
	}
	members := make([]importMember, 0, len(services))
	for _, service := range services {
		if service.ReplicationSet != seed.ReplicationSet || service.Cluster != seed.Cluster {
			continue
		}
		host, hostErr := memberExecutorHost(tx, service)
		if hostErr != nil {
			return nil, "", hostErr
		}
		nodeID := service.NodeID
		serviceID := service.ServiceID
		members = append(members, importMember{
			MemberID: uuid.New().String(), Host: host, RSMemberID: int32(len(members)), //nolint:gosec
			NodeID: &nodeID, ServiceID: &serviceID,
		})
	}
	if len(members) == 0 {
		return nil, "", status.Errorf(codes.FailedPrecondition,
			"no monitored MongoDB members were found for the seed's replica set")
	}
	return members, seed.ReplicationSet, nil
}

// bindRecordedCluster gives the members the ids a reused cluster already records and returns its replica set's
// id, refusing a member the cluster does not record.
func bindRecordedCluster(tx *reform.TX, clusterID string, members []importMember) (string, error) {
	replicaSetID, err := clusterReplicaSetID(tx.Querier, clusterID)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to bind the recorded cluster: %s", err)
	}
	rows, err := tx.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL", clusterID)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to load the recorded cluster's members: %s", err)
	}
	byService := make(map[string]*models.OmClusterMember, len(rows))
	byHost := make(map[string]*models.OmClusterMember, len(rows))
	for _, row := range rows {
		recorded := row.(*models.OmClusterMember) //nolint:forcetypeassert
		if recorded.ServiceID != nil {
			byService[*recorded.ServiceID] = recorded
			continue
		}
		byHost[recorded.Host] = recorded
	}
	for i := range members {
		var recorded *models.OmClusterMember
		if members[i].ServiceID != nil {
			recorded = byService[*members[i].ServiceID]
		}
		if recorded == nil {
			recorded = byHost[members[i].Host]
		}
		if recorded == nil {
			return "", status.Errorf(codes.FailedPrecondition,
				"member %s is not recorded in the cluster PMM installed", members[i].Host)
		}
		members[i].MemberID = recorded.ID
		if recorded.RSMemberID != nil {
			members[i].RSMemberID = *recorded.RSMemberID
		}
	}
	return replicaSetID, nil
}

// openImportOperation returns the id of a non-terminal import already open for the seed service so a
// repeated trigger returns it, or an empty string when none is open.
func openImportOperation(tx *reform.TX, seedServiceID string) (string, error) {
	var id string
	err := tx.QueryRow(
		"SELECT id FROM om_operations "+
			"WHERE kind = $1 AND params->>'seed_service_id' = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') "+
			"ORDER BY created_at DESC LIMIT 1",
		importKind, seedServiceID).Scan(&id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return "", nil
		}
		return "", status.Errorf(codes.Internal, "failed to check for an open import: %s", err)
	}
	return id, nil
}

// storeImportSecret writes one operation-scoped import secret through the encrypting writer and returns
// its id; an administrator secret is given a short expiry (D9), after which the import is cancelled.
func storeImportSecret(tx *reform.TX, operationID, purpose, username, payload string, expiring bool) (string, error) {
	secret := &models.OmSecret{
		Purpose:     purpose,
		OperationID: &operationID,
		Generation:  models.OmSecretCurrent,
		Payload:     models.OmSecretPayload(payload),
	}
	if username != "" {
		secret.Username = &username
	}
	if expiring {
		expiresAt := time.Now().Add(importAdminSecretTTL)
		secret.ExpiresAt = &expiresAt
	}
	err := models.CreateOmSecret(tx.Querier, secret)
	if err != nil {
		return "", status.Errorf(codes.Internal, "failed to store the import %s secret: %s", purpose, err)
	}
	return secret.ID, nil
}

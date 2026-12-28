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
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// pbmHostBody is the inventory host every member's node resolves to: an Ubuntu release Operations supports.
const pbmHostBody = `{"node_id": "n", "executor_host": "exec-1", "observed": {"os_id": "ubuntu", "os_version_id": "22.04"}}`

// pbmCluster is a managed cluster whose two data-bearing members are linked to a PMM node and service.
type pbmCluster struct {
	managedCluster

	nodeIDs []string
}

func newPbmCluster(t *testing.T, db *reform.DB) pbmCluster {
	t.Helper()
	fixture := newManagedCluster(t, db, models.OmClusterImported)
	nodeIDs := make([]string, 0, len(fixture.memberIDs))
	for i, memberID := range fixture.memberIDs {
		service := addMongoDBMember(t, db, fmt.Sprintf("pbm-%d", i), fmt.Sprintf("10.0.1.%d", i+1), "c1", "rs0")
		_, err := db.Exec("UPDATE services SET port = 27018 WHERE service_id = $1", service.ServiceID)
		require.NoError(t, err)
		_, err = db.Exec("UPDATE om_cluster_members SET node_id = $1, service_id = $2 WHERE id = $3",
			service.NodeID, service.ServiceID, memberID)
		require.NoError(t, err)
		nodeIDs = append(nodeIDs, service.NodeID)
	}
	return pbmCluster{managedCluster: fixture, nodeIDs: nodeIDs}
}

// pbmTriggerService serves PMM Extensions from a stub answering every host read with body.
func pbmTriggerService(t *testing.T, db *reform.DB, body string) (*Service, *extensionsStub) {
	t.Helper()
	stub := newSEPStub(t, http.StatusOK, body)
	svc := stub.service(t)
	svc.db = db
	return svc, stub
}

// insertPbmItem records a live backup-agent item, replica-set scoped when memberID is empty.
func insertPbmItem(t *testing.T, db *reform.DB, fixture pbmCluster, kind, key, memberID string, state models.OmOwnedItemState) {
	t.Helper()
	item := &models.OmOwnedItem{
		ID: uuid.New().String(), ClusterID: fixture.clusterID, Kind: kind, NaturalKey: key,
		Action: models.OmOwnedCreated, Purpose: pbmItemPurpose, State: state, OnRelease: models.OmOnReleaseKeep,
		CreatedByOperation: fixture.creatorID(t, db),
	}
	if memberID == "" {
		item.ReplicaSetRef = &fixture.replicaSetID
	} else {
		item.MemberID = &memberID
	}
	require.NoError(t, db.Insert(item))
}

func (c managedCluster) creatorID(t *testing.T, db *reform.DB) string {
	t.Helper()
	var id string
	require.NoError(t, db.QueryRow("SELECT created_by FROM om_clusters WHERE id = $1", c.clusterID).Scan(&id))
	return id
}

// pbmHostsInOrder returns the fixture members' hosts in the id order the trigger reads them in.
func pbmHostsInOrder(t *testing.T, db *reform.DB, fixture pbmCluster) []string {
	t.Helper()
	rows, err := db.Query("SELECT host FROM om_cluster_members WHERE cluster_id = $1 AND service_id IS NOT NULL ORDER BY id", fixture.clusterID)
	require.NoError(t, err)
	defer rows.Close()
	var hosts []string
	for rows.Next() {
		var host string
		require.NoError(t, rows.Scan(&host))
		hosts = append(hosts, host)
	}
	require.NoError(t, rows.Err())
	return hosts
}

func TestInstallPbmSealsThePlanAndTheSecret(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc, stub := pbmTriggerService(t, db, pbmHostBody)

	resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)

	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	assert.Equal(t, pbmInstallKind, op.Kind)
	assert.Equal(t, models.OmOperationChecking, op.Status)
	require.NotNil(t, op.ClusterID)
	assert.Equal(t, fixture.clusterID, *op.ClusterID)

	params := pbmParamsOf(op)
	assert.Equal(t, defaultPBMVersion, params.PbmVersion, "an unset version installs the release PMM ships")
	assert.Equal(t, fixture.replicaSetID, params.ReplicaSetID)
	assert.Equal(t, automationUsername, params.AutomationUsername)
	assert.Equal(t, fixture.secretID, params.AutomationSecretID)
	require.Len(t, params.Members, 2)
	for _, member := range params.Members {
		assert.True(t, member.HostStep)
		assert.Equal(t, "exec-1", member.ExecutorHost)
		assert.Equal(t, "ubuntu", member.OS)
		assert.Contains(t, fixture.nodeIDs, member.NodeID)
	}
	paths := []string{stub.calls[0].path, stub.calls[1].path}
	for _, nodeID := range fixture.nodeIDs {
		assert.Contains(t, paths, "/api/apps/om_inventory/hosts/"+nodeID)
	}

	secret, err := models.FindOmSecretByID(db.Querier, params.PbmSecretID)
	require.NoError(t, err)
	assert.Equal(t, pbmSecretPurpose, secret.Purpose)
	assert.Equal(t, models.OmSecretCurrent, secret.Generation)
	assert.Equal(t, pbmUsername, *secret.Username)
	assert.Equal(t, fixture.replicaSetID, *secret.ReplicaSetRef)
	assert.Nil(t, secret.OwnerKind, "the secret is settled with the cluster's own secrets")
	assert.Len(t, string(secret.Payload), 43, "32 random bytes, URL-safe base64 without padding")
	assert.NotContains(t, string(op.Params), string(secret.Payload), "the plan names the secret by id only")
}

func TestInstallPbmIsIdempotent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	version := "2.19.0"

	first, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID, PbmVersion: &version})
	require.NoError(t, err)
	second, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	assert.Equal(t, first.OperationId, second.OperationId, "a repeated install returns the open operation")

	op, _, err := getOperation(db.Querier, first.OperationId)
	require.NoError(t, err)
	assert.Equal(t, "2.19.0", pbmParamsOf(op).PbmVersion)
	var secrets int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = $1", pbmSecretPurpose).Scan(&secrets))
	assert.Equal(t, 1, secrets)
}

func TestInstallPbmReusesALeftoverSecret(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	var leftover string
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		leftover, err = ensurePbmSecret(tx, fixture.clusterID, fixture.replicaSetID)
		return err
	}))

	resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	assert.Equal(t, leftover, pbmParamsOf(op).PbmSecretID, "the password an unfinished install may have set is kept")
}

func TestPbmTriggerReturnsTheOpenOperationFirst(t *testing.T) {
	t.Parallel()
	noAgent := `{"node_id": "n", "observed": {"os_id": "ubuntu", "os_version_id": "22.04"}}`

	t.Run("an install whose host lost its pmm-agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, stub := pbmTriggerService(t, db, noAgent)
		open := insertPbmOp(t, db, fixture, pbmInstallKind, models.OmOperationFailed)

		resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assert.Equal(t, open.ID, resp.OperationId)
		assert.Empty(t, stub.calls, "no host is read for a repeated trigger")
	})

	t.Run("an uninstall whose host lost its pmm-agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, stub := pbmTriggerService(t, db, noAgent)
		insertPbmItem(t, db, fixture, "package", pbmPackageName, fixture.memberIDs[0], models.OmOwnedPresent)
		open := insertPbmOp(t, db, fixture, pbmUninstallKind, models.OmOperationFailed)

		resp, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assert.Equal(t, open.ID, resp.OperationId)
		assert.Empty(t, stub.calls, "no host is read for a repeated trigger")
	})
}

func TestSealPbmMembersRefusals(t *testing.T) {
	t.Parallel()
	seal := func(t *testing.T, db *reform.DB, fixture pbmCluster, targets map[string]pbmTarget) error {
		t.Helper()
		return db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return sealPbmMembers(tx, &pbmParams{ClusterID: fixture.clusterID}, targets, nil)
		})
	}
	readTargets := func(fixture pbmCluster, observed map[string]any) map[string]pbmTarget {
		targets := make(map[string]pbmTarget, len(fixture.nodeIDs))
		for _, nodeID := range fixture.nodeIDs {
			targets[nodeID] = pbmTarget{executorHost: "exec", observed: observed}
		}
		return targets
	}
	ubuntu := map[string]any{"os_id": "ubuntu"}

	t.Run("a cluster with no data-bearing member", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		_, err := db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE cluster_id = $1", fixture.clusterID)
		require.NoError(t, err)

		err = seal(t, db, fixture, readTargets(fixture, ubuntu))
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+fixture.clusterID+" has no data-bearing member with a monitored service")
	})

	t.Run("a member not linked to a node", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		hosts := pbmHostsInOrder(t, db, fixture)
		_, err := db.Exec("UPDATE om_cluster_members SET node_id = NULL WHERE cluster_id = $1 AND host = $2", fixture.clusterID, hosts[0])
		require.NoError(t, err)

		err = seal(t, db, fixture, readTargets(fixture, ubuntu))
		assertStatus(t, err, codes.FailedPrecondition, "member "+hosts[0]+" is not linked to a PMM node")
	})

	t.Run("a member whose host was not read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)

		err := seal(t, db, fixture, map[string]pbmTarget{})
		assertStatus(t, err, codes.Aborted, "the members of cluster "+fixture.clusterID+" changed while the request was read; retry")
	})

	t.Run("a member no scan reported the OS of", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)

		err := seal(t, db, fixture, readTargets(fixture, map[string]any{}))
		assertStatus(t, err, codes.FailedPrecondition, "no scan has reported the operating system of member "+pbmHostsInOrder(t, db, fixture)[0]+" yet")
	})
}

func TestRefuseUnsteppedPbmItemsReadError(t *testing.T) {
	t.Parallel()
	tx, mock := mockTx(t)
	failNextQuery(mock, "SELECT host FROM om_cluster_members")

	err := refuseUnsteppedPbmItems(tx, &pbmParams{}, map[string]bool{"m-1": true})
	assertStatus(t, err, codes.Internal, "failed to read member m-1: connection reset")
}

func TestSealPbmMembersSharedNodeOnlyWhereStepped(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	_, err := db.Exec("UPDATE om_cluster_members SET node_id = $1 WHERE cluster_id = $2 AND node_id IS NOT NULL", fixture.nodeIDs[0], fixture.clusterID)
	require.NoError(t, err)
	targets := map[string]pbmTarget{fixture.nodeIDs[0]: {executorHost: "exec", observed: map[string]any{"os_id": "ubuntu"}}}
	stepped := slices.Min(fixture.memberIDs)
	params := &pbmParams{ClusterID: fixture.clusterID}

	err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return sealPbmMembers(tx, params, targets, map[string]bool{stepped: true})
	})
	require.NoError(t, err, "an uninstall that steps on one of two members sharing a node is not refused")
	require.Len(t, params.Members, 2)
	assert.Equal(t, stepped, params.Members[0].MemberID)
	assert.True(t, params.Members[0].HostStep)
	assert.False(t, params.Members[1].HostStep)
}

func TestInstallPbmConvergesAnUnfinishedInstall(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	appendAcceptedState(t, db, fixture, "")
	insertPbmItem(t, db, fixture, "user", pbmUserKey, "", models.OmOwnedPresent)
	insertPbmItem(t, db, fixture, "package", pbmPackageName, fixture.memberIDs[0], models.OmOwnedPlanned)
	var leftover string
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		leftover, err = ensurePbmSecret(tx, fixture.clusterID, fixture.replicaSetID)
		return err
	}))

	resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	params := pbmParamsOf(op)
	assert.Equal(t, leftover, params.PbmSecretID)
	leftovers := make(map[string]bool, len(params.Members))
	for _, member := range params.Members {
		assert.True(t, member.HostStep)
		leftovers[member.MemberID] = member.PmmItems
	}
	assert.Equal(t, map[string]bool{fixture.memberIDs[0]: true, fixture.memberIDs[1]: false}, leftovers)
}

func TestInstallPbmRefusals(t *testing.T) {
	t.Parallel()
	t.Run("a cluster that is not managed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		_, err := db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", models.OmClusterMonitored, fixture.clusterID)
		require.NoError(t, err)

		_, err = svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+fixture.clusterID+" is monitored, not a managed cluster")
	})

	t.Run("a cluster that does not exist", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		clusterID := uuid.New().String()

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: clusterID})
		assertStatus(t, err, codes.NotFound, "managed cluster "+clusterID+" was not found")
	})

	t.Run("an id that is not a UUID", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)

		for _, clusterID := range []string{"not-a-uuid", "urn:uuid:" + uuid.New().String(), strings.Repeat("z", 36)} {
			_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: clusterID})
			assertStatus(t, err, codes.NotFound, "managed cluster "+clusterID+" was not found")
			_, err = svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: clusterID})
			assertStatus(t, err, codes.NotFound, "managed cluster "+clusterID+" was not found")
		}
	})

	t.Run("a cluster PMM already installed the agent on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		appendAcceptedState(t, db, fixture, backupOwnerOperations)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition,
			"PMM already installed Percona Backup for MongoDB on cluster "+fixture.clusterID+"; to install it again, uninstall it first, then install it "+
				"and configure it once more; the backup settings and the backups are kept")
	})

	t.Run("a release older than PMM restores with, even while an install is open", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, stub := pbmTriggerService(t, db, pbmHostBody)
		insertPbmOp(t, db, fixture, pbmInstallKind, models.OmOperationFailed)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID, PbmVersion: new("2.17.0")})
		assertStatus(t, err, codes.InvalidArgument, "PBM 2.17.0 is older than 2.18.0, the oldest release PMM installs")
		assert.Empty(t, stub.calls)
	})

	t.Run("an open uninstall", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		open := insertPbmOp(t, db, fixture, pbmUninstallKind, models.OmOperationAwaitingConfirmation)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+fixture.clusterID+" is busy with pbm.uninstall operation "+open.ID)
	})

	for _, lock := range []struct {
		kind string
		mode models.OmLockMode
	}{
		{"pbm_op", models.OmLockExclusive},
		{"cluster", models.OmLockExclusive},
	} {
		t.Run("a held "+lock.kind+" lock", func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			fixture := newPbmCluster(t, db)
			svc, _ := pbmTriggerService(t, db, pbmHostBody)
			holder := insertReleaseOp(t, db, models.OmClusterImported, fixture.clusterID)
			require.NoError(t, acquireLocks(db.Querier, holder.ID, []LockResource{{Kind: lock.kind, ID: fixture.clusterID, Mode: lock.mode}}))

			_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
			assertStatus(t, err, codes.FailedPrecondition, "cluster "+fixture.clusterID+" is busy with operation "+holder.ID)
		})
	}

	t.Run("a member on an OS Operations does not install onto", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db,
			`{"node_id": "n", "executor_host": "exec-1", "observed": {"os_id": "debian", "os_version_id": "12"}}`)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition,
			"member "+pbmHostsInOrder(t, db, fixture)[0]+" cannot take the backup agent: this node runs debian 12, which Operations cannot install onto (supported: Ubuntu 22.04, 24.04; Rocky Linux 8, 9, 10)")
	})

	t.Run("a member whose node has no pmm-agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, `{"node_id": "n", "observed": {"os_id": "ubuntu", "os_version_id": "22.04"}}`)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition,
			"the node of member "+pbmHostsInOrder(t, db, fixture)[0]+" has no pmm-agent to run the backup agent's steps")
	})

	t.Run("a cluster that is not a replica set", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		_, err := db.Exec("UPDATE om_clusters SET kind = $1 WHERE id = $2", models.OmClusterSharded, fixture.clusterID)
		require.NoError(t, err)

		_, err = svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, "the backup agent is managed on a replica-set cluster only, not a sharded cluster")
	})

	t.Run("members that share a node", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		_, err := db.Exec("UPDATE om_cluster_members SET node_id = $1 WHERE cluster_id = $2 AND node_id IS NOT NULL", fixture.nodeIDs[0], fixture.clusterID)
		require.NoError(t, err)

		_, err = svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		hosts := pbmHostsInOrder(t, db, fixture)
		assertStatus(t, err, codes.FailedPrecondition, "members "+hosts[0]+" and "+hosts[1]+" run on one node, which runs one backup agent")
	})

	t.Run("a cluster with no automation user", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		_, err := db.Exec("UPDATE om_owned_items SET state = $1 WHERE id = $2", models.OmOwnedRemoved, fixture.itemID)
		require.NoError(t, err)

		_, err = svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition,
			"cluster "+fixture.clusterID+" has no PMM automation user to manage the backup agent's user with")
	})

	t.Run("no secret or operation is written on a refusal", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db,
			`{"node_id": "n", "executor_host": "exec-1", "observed": {"os_id": "debian", "os_version_id": "12"}}`)

		_, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		require.Error(t, err)
		var secrets, ops int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_secrets WHERE purpose = $1", pbmSecretPurpose).Scan(&secrets))
		require.NoError(t, db.QueryRow("SELECT count(*) FROM om_operations WHERE kind = $1", pbmInstallKind).Scan(&ops))
		assert.Zero(t, secrets)
		assert.Zero(t, ops)
	})
}

func TestUninstallPbmRefusesItemsItCannotReach(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc, _ := pbmTriggerService(t, db, pbmHostBody)
	insertPbmItem(t, db, fixture, "package", pbmPackageName, fixture.memberIDs[1], models.OmOwnedPresent)
	_, err := db.Exec("UPDATE om_cluster_members SET service_id = NULL WHERE id = $1", fixture.memberIDs[1])
	require.NoError(t, err)

	_, err = svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
	assertStatus(t, err, codes.FailedPrecondition, "member node-b has backup-agent items but no monitored service to remove them through")
}

func TestPbmTriggerBeginsOnAFreshScan(t *testing.T) {
	t.Parallel()
	t.Run("install", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)

		resp, err := svc.InstallPbm(callerContext(t), &omv1.InstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assertPbmCheckWaitsForFreshScan(t, db, resp.OperationId, PbmInstallKind())
	})

	t.Run("uninstall", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, _ := pbmTriggerService(t, db, pbmHostBody)
		insertPbmItem(t, db, fixture, "user", pbmUserKey, "", models.OmOwnedPresent)
		insertPbmItem(t, db, fixture, "package", pbmPackageName, fixture.memberIDs[1], models.OmOwnedPresent)

		resp, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assertPbmCheckWaitsForFreshScan(t, db, resp.OperationId, PbmUninstallKind())
	})
}

// assertPbmCheckWaitsForFreshScan drives a triggered backup-agent check on a blocking reading taken before it began, then after.
func assertPbmCheckWaitsForFreshScan(t *testing.T, db *reform.DB, operationID string, kind OperationKind) {
	t.Helper()
	op, _, err := getOperation(db.Querier, operationID)
	require.NoError(t, err)
	require.NotNil(t, op.RescanRequestedAt, "a backup-agent operation begins on a scan of its own")
	assert.Equal(t, op.CreatedAt, *op.RescanRequestedAt)

	facts := map[string]any{factAgentElevation: elevationNone, factPbmHostInstalled: false}
	subjectFacts := make(map[string]map[string]any)
	for _, member := range pbmParamsOf(op).Members {
		subjectFacts[member.MemberID] = facts
	}
	checkSet := kind.CheckSet(op)
	require.NotEmpty(t, checkSet.Facts)
	earlier := map[string]time.Duration{factAgentElevation: time.Minute, factPbmHostInstalled: time.Minute}
	fake := &fakeScanRequester{}
	outcome, err := driveChecking(t.Context(), db, op, kind, checkSet, facts, earlier, subjectFacts, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckRescanRequested, outcome, "member facts an earlier check read are not judged")
	assert.Len(t, fake.requests, 1)

	fresh := map[string]time.Duration{factAgentElevation: 0, factPbmHostInstalled: 0}
	outcome, err = driveChecking(t.Context(), db, op, kind, checkSet, facts, fresh, subjectFacts, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckFailed, outcome, "member facts read after the operation began are judged")
	op, _, err = getOperation(db.Querier, operationID)
	require.NoError(t, err)
	require.NotNil(t, op.ErrorCode)
	assert.Equal(t, elevationReasonCannotElevate, *op.ErrorCode)
}

func TestUninstallPbm(t *testing.T) {
	t.Parallel()
	t.Run("refuses a cluster PMM did not install the agent on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, stub := pbmTriggerService(t, db, pbmHostBody)

		_, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
		assertStatus(t, err, codes.FailedPrecondition,
			"PMM did not install Percona Backup for MongoDB on cluster "+fixture.clusterID+", so it does not uninstall it")
		assert.Empty(t, stub.calls, "no host is read for a member without the agent")
	})

	t.Run("steps only on the members PMM installed the agent on", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		fixture := newPbmCluster(t, db)
		svc, stub := pbmTriggerService(t, db, pbmHostBody)
		insertPbmItem(t, db, fixture, "user", pbmUserKey, "", models.OmOwnedPresent)
		insertPbmItem(t, db, fixture, "package", pbmPackageName, fixture.memberIDs[1], models.OmOwnedPresent)
		var secretID string
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			var err error
			secretID, err = ensurePbmSecret(tx, fixture.clusterID, fixture.replicaSetID)
			return err
		}))

		resp, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)

		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)
		assert.Equal(t, pbmUninstallKind, op.Kind)
		params := pbmParamsOf(op)
		assert.Equal(t, secretID, params.PbmSecretID, "the steps scrub the agent's password from what they return")
		require.Len(t, params.Members, 2, "every data-bearing member stays a primary candidate for the drop")
		for _, member := range params.Members {
			assert.Equal(t, member.MemberID == fixture.memberIDs[1], member.HostStep)
		}
		require.Len(t, stub.calls, 1)
		assert.True(t, strings.HasSuffix(stub.calls[0].path, "/hosts/"+fixture.nodeIDs[1]))

		again, err := svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assert.Equal(t, resp.OperationId, again.OperationId)
	})
}

// insertPbmOp records a backup-agent operation for the cluster in the given status.
func insertPbmOp(t *testing.T, db *reform.DB, fixture pbmCluster, kind string, st models.OmOperationStatus) *models.OmOperation {
	t.Helper()
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: kind, KindVersion: 1, ClusterID: &fixture.clusterID,
		Status: st, Version: 1, ParamsRevision: 1, Trigger: models.OmTriggerUser,
		Principal: []byte(`{}`), Params: []byte(`{"cluster_id":"` + fixture.clusterID + `"}`), ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func assertStatus(t *testing.T, err error, code codes.Code, message string) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, code, status.Code(err))
	assert.Equal(t, message, status.Convert(err).Message())
}

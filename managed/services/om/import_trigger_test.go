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
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func TestBuildCreateUserCommandIsIdempotent(t *testing.T) {
	cmd := buildCreateUserCommand("pmm_automation", "s3cr3t-pwd", []extensionsRoleSpec{{Role: "root", DB: "admin"}})
	assert.Contains(t, cmd, "getUser(user)", "the command checks for an existing user")
	assert.Contains(t, cmd, "updateUser", "a lingering automation user has its password reset, not a silent no-op")
	assert.Contains(t, cmd, "createUser", "a missing automation user is created")
	assert.Contains(t, cmd, `"pmm_automation"`)
	assert.Contains(t, cmd, `"s3cr3t-pwd"`)
	assert.Contains(t, cmd, `{role: "root", db: "admin"}`)
}

func addMongoDBMember(t *testing.T, db *reform.DB, name, host, cluster, replicaSet string) *models.Service {
	t.Helper()
	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: name + "-node", Address: host})
	require.NoError(t, err)
	bind := "127.0.0.1"
	port := uint16(27017)
	service, err := models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: name, NodeID: node.NodeID, Address: &bind, Port: &port,
		Cluster: cluster, ReplicationSet: replicaSet,
	})
	require.NoError(t, err)
	return service
}

func TestDiscoverReplicaSetMembers(t *testing.T) {
	db := lockTestDB(t)
	seed := addMongoDBMember(t, db, "mongo-0", "10.0.0.1", "c1", "rs0")
	addMongoDBMember(t, db, "mongo-1", "10.0.0.2", "c1", "rs0")
	addMongoDBMember(t, db, "mongo-2", "10.0.0.3", "c1", "rs0")
	addMongoDBMember(t, db, "other", "10.0.0.9", "c1", "rs1")

	var members []importMember
	var replicaSetName string
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		var err error
		members, replicaSetName, err = discoverReplicaSetMembers(tx, seed.ServiceID)
		return err
	}))

	assert.Equal(t, "rs0", replicaSetName)
	require.Len(t, members, 3, "the three members of the seed's replica set, not the member of the other set")
	hosts := make([]string, 0, len(members))
	memberIDs := make([]int32, 0, len(members))
	for _, member := range members {
		hosts = append(hosts, member.Host)
		memberIDs = append(memberIDs, member.RSMemberID)
		require.NotNil(t, member.ServiceID)
		require.NotNil(t, member.NodeID)
		assert.NotEmpty(t, member.MemberID)
	}
	assert.ElementsMatch(t, []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"}, hosts)
	assert.ElementsMatch(t, []int32{0, 1, 2}, memberIDs,
		"each member needs a distinct rs_member_id, or the live-member unique index rejects the second insert")
}

func TestDiscoverReplicaSetMembersRefusesAnUnlabelledSeed(t *testing.T) {
	db := lockTestDB(t)
	seed := addMongoDBMember(t, db, "lonely", "10.0.0.1", "", "")

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, _, discoverErr := discoverReplicaSetMembers(tx, seed.ServiceID)
		return discoverErr
	})
	require.Error(t, err, "a seed with no replica-set label cannot be expanded into members")
}

func TestImportReusesTheRecordedClusterRows(t *testing.T) {
	type releasedCluster struct {
		svc          *Service
		seedID       string
		replicaSetID string
		memberIDs    []string
	}
	setup := func(t *testing.T) releasedCluster {
		t.Helper()
		db := lockTestDB(t)
		clusterID := uuid.New().String()
		insertReusedCluster(t, db, clusterID)
		replicaSetID, err := clusterReplicaSetID(db.Querier, clusterID)
		require.NoError(t, err)
		installID := lockOperation(t, db.Querier, clusterID)
		seed := addMongoDBMember(t, db, "mongo-0", "node-a", "c1", "rs0")
		addMongoDBMember(t, db, "mongo-1", "node-b", "c1", "rs0")
		cluster := releasedCluster{
			svc:    &Service{db: db, vmClient: stubVM{}, l: logrus.WithField("test", t.Name())},
			seedID: seed.ServiceID, replicaSetID: replicaSetID,
		}
		// The second member is not linked to its service, so only its host matches it.
		for i, serviceID := range []*string{&seed.ServiceID, nil} {
			member := &models.OmClusterMember{
				ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &replicaSetID,
				Process: models.OmMemberMongod, Host: []string{"node-a", "node-b"}[i], RSMemberID: new(int32(i + 5)),
				State: models.OmMemberAccepted, ServiceID: serviceID, AddedByOperation: installID,
			}
			require.NoError(t, db.Insert(member))
			cluster.memberIDs = append(cluster.memberIDs, member.ID)
		}
		return cluster
	}

	t.Run("the confirm locks the recorded members and the step targets the recorded replica set", func(t *testing.T) {
		cluster := setup(t)
		db := cluster.svc.db
		resp, err := cluster.svc.TriggerImport(t.Context(), &omv1.TriggerImportRequest{SeedServiceId: cluster.seedID, AdminUsername: "admin"})
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, resp.OperationId)
		require.NoError(t, err)

		kind := ImportKind()
		notStale := func(*reform.TX) (bool, error) { return false, nil }
		outcome, err := startGate(t.Context(), db, op, models.OmOperationChecking, 1, nil, kind, nil, notStale)
		require.NoError(t, err)
		assert.Equal(t, StartedRunning, outcome)

		recorded := make(map[string]int32)
		for _, member := range importParamsOf(op).Members {
			recorded[member.MemberID] = member.RSMemberID
		}
		assert.Equal(t, map[string]int32{cluster.memberIDs[0]: 5, cluster.memberIDs[1]: 6}, recorded)

		plans := kind.Steps(op)
		require.Len(t, plans, 1)
		assert.Equal(t, cluster.replicaSetID, plans[0].TargetID)
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: op.ID, TargetKind: plans[0].TargetKind, TargetID: plans[0].TargetID,
			Phase: plans[0].Phase, Step: plans[0].Step, Attempt: 1, IdempotencyKey: uuid.New().String(),
			Status: models.OmStepPlanned,
		}))
	})

	t.Run("facts collected before the import are not judged", func(t *testing.T) {
		cluster := setup(t)
		db := cluster.svc.db
		resp, err := cluster.svc.TriggerImport(t.Context(), &omv1.TriggerImportRequest{SeedServiceId: cluster.seedID, AdminUsername: "admin"})
		require.NoError(t, err)

		facts := map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot, factImportIsArbiter: false},
			"node-b": {factAgentElevation: elevationNone, factImportIsArbiter: true},
		}
		kind := ImportKind()
		scans := &fakeScanRequester{}
		drive := func(collectedAt time.Time) StartOutcome {
			op, _, err := getOperation(db.Querier, resp.OperationId)
			require.NoError(t, err)
			checks := newFactCheckProvider(&fakeFactReader{
				facts: facts, at: map[string]time.Time{"node-a": collectedAt, "node-b": collectedAt},
			})
			set, values, ages, subjects, err := checks.CheckInputs(t.Context(), op, kind)
			require.NoError(t, err)
			outcome, err := driveChecking(t.Context(), db, op, kind, set, values, ages, subjects, scans, checks, nil)
			require.NoError(t, err)
			return outcome
		}

		nodeB := func() importMember {
			op, _, err := getOperation(db.Querier, resp.OperationId)
			require.NoError(t, err)
			members := importParamsOf(op).Members
			return members[slices.IndexFunc(members, func(m importMember) bool { return m.Host == "node-b" })]
		}

		assert.Equal(t, CheckRescanRequested, drive(time.Now().Add(-time.Minute)))
		assert.Len(t, scans.requests, 1, "the import asks for a scan of its own")
		assert.False(t, nodeB().IsArbiter, "an earlier scan of the host does not set the role")
		assert.Empty(t, nodeB().AgentElevation)

		facts["node-b"] = map[string]any{factAgentElevation: elevationNone, factImportIsArbiter: false}
		assert.Equal(t, CheckRescanRequested, drive(time.Now()), "the import's scan seals the plan")
		assert.Equal(t, CheckFailed, drive(time.Now()), "the data member goes through the elevation gate")
	})

	t.Run("a member the cluster does not record refuses the import", func(t *testing.T) {
		cluster := setup(t)
		addMongoDBMember(t, cluster.svc.db, "mongo-2", "node-c", "c1", "rs0")
		_, err := cluster.svc.TriggerImport(t.Context(), &omv1.TriggerImportRequest{SeedServiceId: cluster.seedID, AdminUsername: "admin"})
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t, "member node-c is not recorded in the cluster PMM installed", status.Convert(err).Message())
	})
}

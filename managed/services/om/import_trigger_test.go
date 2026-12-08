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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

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

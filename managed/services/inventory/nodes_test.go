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

package inventory

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/percona/pmm/api/common"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/tests"
)

// boundedCtx matches the context of the Grafana cleanup, which has to carry a deadline.
var boundedCtx = mock.MatchedBy(func(ctx context.Context) bool {
	_, ok := ctx.Deadline()
	return ok
})

func TestNodes(t *testing.T) {
	t.Run("Basic", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		actualNodes, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, actualNodes, 1) // PMM Server Node

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName: "test-bm",
				},
			},
		})
		require.NoError(t, err)
		expectedNode := &inventoryv1.GenericNode{
			NodeId:   "00000000-0000-4000-8000-000000000005",
			NodeName: "test-bm",
		}
		assert.Equal(t, expectedNode, addNodeResponse.GetGeneric())

		getNodeResponse, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: "00000000-0000-4000-8000-000000000005"})
		require.NoError(t, err)
		assert.Equal(t, expectedNode, getNodeResponse)

		nodesResponse, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, nodesResponse, 2)
		assert.Equal(t, expectedNode, nodesResponse[0])

		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).Return("", nil)
		_, err = ns.Remove(ctx, "00000000-0000-4000-8000-000000000005", false)
		require.NoError(t, err)
		getNodeResponse, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: "00000000-0000-4000-8000-000000000005"})
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Node with ID "00000000-0000-4000-8000-000000000005" not found.`), err)
		assert.Nil(t, getNodeResponse)
	})

	t.Run("GetEmptyID", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		getNodeResponse, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: ""})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Node ID.`), err)
		assert.Nil(t, getNodeResponse)
	})

	t.Run("AddNameEmpty", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: ""},
			},
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Node name.`), err)
	})

	t.Run("AddNameNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName: "test",
					Address:  "test",
				},
			},
		})
		require.NoError(t, err)

		_, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Remote{
				Remote: &inventoryv1.AddRemoteNodeParams{
					NodeName: "test",
				},
			},
		})
		tests.AssertGRPCError(t, status.New(codes.AlreadyExists, `Node with name test already exists.`), err)
	})

	t.Run("AddHostnameNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName: "test1",
					Address:  "test",
				},
			},
		})
		require.NoError(t, err)

		_, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName: "test2",
					Address:  "test",
				},
			},
		})
		require.NoError(t, err)
	})

	t.Run("AddRemoteRDSNodeInstanceIDFromBareAddress", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// Clients from before 3.4.0 send the DB instance identifier as the address and no
		// instance_id. A bare address is the identifier, so they keep working.
		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test-db"})
		require.NoError(t, err)
		assert.Equal(t, "test-db", node.InstanceId)
	})

	t.Run("AddRemoteRDSNodeInstanceIDTrimmed", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test1", InstanceId: " test-db "})
		require.NoError(t, err)
		assert.Equal(t, "test-db", node.InstanceId)

		// A blank identifier is not stored: it counts as omitted, so a bare address is used.
		node, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test2", Region: "test-region", Address: "other-db", InstanceId: " "})
		require.NoError(t, err)
		assert.Equal(t, "other-db", node.InstanceId)

		// With an endpoint address there is nothing to fall back to.
		_, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{
			NodeName: "test3", Region: "test-region", Address: "test.abcdef.eu-north-1.rds.amazonaws.com", InstanceId: " ",
		})
		expected := status.New(codes.InvalidArgument, "DB instance identifier is required when the address is an endpoint.")
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddRemoteRDSNodeEndpointWithoutInstanceID", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// The first label of an endpoint is the identifier only for a standard instance
		// endpoint, so an endpoint address needs an explicit instance_id.
		_, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{
			NodeName: "test1", Region: "test-region", Address: "test.abcdef.eu-north-1.rds.amazonaws.com",
		})
		expected := status.New(codes.InvalidArgument, "DB instance identifier is required when the address is an endpoint.")
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddRemoteRDSNodeEmptyInstanceID", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// Without an address there is nothing to derive the identifier from either.
		_, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region"})
		expected := status.New(codes.InvalidArgument, "Empty DB instance identifier.")
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddRemoteRDSNodeInstanceIDWithDots", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// A DB instance identifier is never an endpoint; endpoints contain dots.
		_, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{
			NodeName: "test1", Region: "test-region", Address: "test",
			InstanceId: "test.eu-north-1.rds.amazonaws.com",
		})
		expected := status.New(codes.InvalidArgument, "DB instance identifier should not contain dots.")
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddRemoteRDSNodeNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test", InstanceId: "test-instance-1"})
		require.NoError(t, err)

		_, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test2", Region: "test-region", Address: "test", InstanceId: "test-instance-2"})
		expected := status.New(codes.AlreadyExists, `Node with address "test" and region "test-region" already exists.`)
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddRemoteRDSNodeInstanceIDNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test1", InstanceId: "test-instance"})
		require.NoError(t, err)

		// The same DB instance reached through another address is still the same instance.
		_, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test2", Region: "test-region", Address: "test2", InstanceId: "test-instance"})
		expected := status.New(codes.AlreadyExists, `Node with DB instance identifier test-instance and region test-region already exists.`)
		tests.AssertGRPCError(t, expected, err)

		// DB instance identifiers are unique per region, not globally.
		_, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test3", Region: "other-region", Address: "test3", InstanceId: "test-instance"})
		require.NoError(t, err)
	})

	t.Run("AddRemoteRDSNodeInstanceIDLowercased", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		// AWS stores DB instance identifiers in lowercase and rds_exporter matches them
		// exactly, so a mixed-case identifier would never scrape anything.
		node, err := ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test1", InstanceId: "MyDB"})
		require.NoError(t, err)
		assert.Equal(t, "mydb", node.InstanceId)

		// The uniqueness check sees the same identifier whatever the case.
		_, err = ns.AddRemoteRDSNode(ctx, &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test2", Region: "test-region", Address: "test2", InstanceId: "mydb"})
		expected := status.New(codes.AlreadyExists, `Node with DB instance identifier mydb and region test-region already exists.`)
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("RemoveNotFound", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		defer teardown(t)

		_, err := ns.Remove(ctx, "no-such-id", false)
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Node with ID "no-such-id" not found.`), err)
	})

	t.Run("RemovePMMServerNode", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		defer teardown(t)

		expected := status.New(codes.PermissionDenied, `PMM Server node can't be removed.`)
		_, err := ns.Remove(ctx, models.PMMServerNodeID, false)
		tests.AssertGRPCError(t, expected, err)
		_, err = ns.Remove(ctx, models.PMMServerNodeID, true)
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("RemoveWithoutServiceAccount", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		// A Node which pmm-agent never registered has no service account, and its removal still succeeds.
		// The error has to be the sentinel: any other failure leaves a live token behind, and this test
		// would pass for that too if it only asserted that some error is tolerated.
		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).
			Return("", fmt.Errorf("%w: pmm-agent-sa-test-bm", services.ErrServiceAccountNotFound))
		_, err = ns.Remove(ctx, nodeID, false)
		require.NoError(t, err)

		_, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf("Node with ID %q not found.", nodeID)), err)
	})

	t.Run("RemoveReportsAServiceAccountWhichCouldNotBeDeleted", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		// The account is deleted after the removal is committed, because deleting it is not reversible
		// while the removal still is. A Grafana which cannot be reached is therefore reported, not
		// returned as an error: the Node is gone either way, and an error would say it is not.
		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).
			Return("", errors.New("connection refused"))
		warning, err := ns.Remove(ctx, nodeID, false)
		require.NoError(t, err)
		assert.Contains(t, warning, "connection refused")
		assert.Contains(t, warning, "still live")

		_, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf("Node with ID %q not found.", nodeID)), err)
	})

	t.Run("RemoveDoesNotAskGrafanaAboutANodeWhichCannotHaveAnAccount", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Remote{
				Remote: &inventoryv1.AddRemoteNodeParams{NodeName: "test-remote"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetRemote().NodeId

		// Only RegisterNode creates an account, and it takes Generic and Container alone, so a remote Node
		// never has one. Its removal must not depend on Grafana being up to delete what cannot exist - the
		// mock has no expectation, so any call fails the test.
		warning, err := ns.Remove(ctx, nodeID, false)
		require.NoError(t, err)
		assert.Empty(t, warning)
		ns.grafanaClient.(*mockGrafanaClient).AssertNotCalled(t, "DeleteServiceAccount")
	})

	t.Run("RemoveKeepsForeignServiceAccountTokens", func(t *testing.T) {
		_, _, ns, teardown, ctx, vmdb := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		// Removing a Node with everything on it does not ask for tokens nobody here created to go with it,
		// so the cascade flag must not reach Grafana as its own force. What Grafana kept has to reach the
		// caller, not only the log: a credential outliving its Node is not something to find out later.
		vmdb.Mock.On("RequestConfigurationUpdate").Once().Return()
		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).
			Return("the account is kept", nil)
		warning, err := ns.Remove(ctx, nodeID, true)
		require.NoError(t, err)
		assert.Equal(t, "the account is kept", warning)
	})

	t.Run("RemoveReportsNothingWhenTheAccountIsGone", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		// Nothing was left behind, so there is nothing to warn about.
		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).Return("", nil)
		warning, err := ns.Remove(ctx, nodeID, false)
		require.NoError(t, err)
		assert.Empty(t, warning)
	})

	t.Run("Change", func(t *testing.T) {
		_, as, ns, teardown, ctx, vmdb := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName:     "test-bm",
					NodeModel:    "m5",
					CustomLabels: map[string]string{"team": "db"},
				},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000006").Return(true)
		pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{RunsOnNodeId: nodeID})
		require.NoError(t, err)
		pmmAgentID := pmmAgent.GetPmmAgent().AgentId

		// The labels are on the metrics of the Node: the scrape configuration and the pmm-agent on the
		// Node have to pick the change up.
		vmdb.On("RequestConfigurationUpdate").Once().Return()
		ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
		node, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{
			NodeId:       nodeID,
			Environment:  new("prod"),
			CustomLabels: &commonv1.StringMap{Values: map[string]string{"tier": "1"}},
		})
		require.NoError(t, err)
		assert.Equal(t, &inventoryv1.GenericNode{
			NodeId:       nodeID,
			NodeName:     "test-bm",
			NodeModel:    "m5",
			CustomLabels: map[string]string{"tier": "1"},
			Environment:  "prod",
		}, node)

		// An empty map removes the custom labels, and the fields left out keep their values.
		vmdb.On("RequestConfigurationUpdate").Once().Return()
		ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
		node, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{
			NodeId:       nodeID,
			CustomLabels: &commonv1.StringMap{},
		})
		require.NoError(t, err)
		assert.Equal(t, &inventoryv1.GenericNode{
			NodeId:      nodeID,
			NodeName:    "test-bm",
			NodeModel:   "m5",
			Environment: "prod",
		}, node)
	})

	t.Run("ChangeNotFound", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		node, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: "no-such-node", Environment: new("prod")})
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Node with ID no-such-node not found.`), err)
		assert.Nil(t, node)
	})

	t.Run("ChangeDryRun", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
			},
		})
		require.NoError(t, err)
		nodeID := addNodeResponse.GetGeneric().NodeId

		// A dry run returns the Node as it would be, and neither stores it nor asks anybody to pick it up:
		// no expectations are set on the scrape configuration or the pmm-agents.
		node, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, Environment: new("prod"), DryRun: true})
		require.NoError(t, err)
		assert.Equal(t, "prod", node.(*inventoryv1.GenericNode).Environment)

		stored, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
		require.NoError(t, err)
		assert.Empty(t, stored.(*inventoryv1.GenericNode).Environment)

		// A dry run still validates the change.
		_, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{
			NodeId:       nodeID,
			CustomLabels: &commonv1.StringMap{Values: map[string]string{"__name__": "x"}},
			DryRun:       true,
		})
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Invalid label name "__name__".`), err)
	})

	t.Run("ChangeName", func(t *testing.T) {
		// newNode returns a Generic Node named test-bm with a connected pmm-agent.
		newNode := func(t *testing.T) (*NodesService, context.Context, *mockPrometheusService, string, string) {
			t.Helper()

			_, as, ns, teardown, ctx, vmdb := setup(t)
			t.Cleanup(func() { teardown(t) })

			addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
				Node: &inventoryv1.AddNodeRequest_Generic{
					Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm"},
				},
			})
			require.NoError(t, err)
			nodeID := addNodeResponse.GetGeneric().NodeId

			as.r.(*mockAgentsRegistry).On("IsConnected", "00000000-0000-4000-8000-000000000006").Return(true)
			pmmAgent, err := as.AddPMMAgent(ctx, &inventoryv1.AddPMMAgentParams{RunsOnNodeId: nodeID})
			require.NoError(t, err)

			return ns, ctx, vmdb, nodeID, pmmAgent.GetPmmAgent().AgentId
		}

		storedName := func(t *testing.T, ns *NodesService, ctx context.Context, nodeID string) string {
			t.Helper()

			node, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
			require.NoError(t, err)
			return node.(*inventoryv1.GenericNode).NodeName
		}

		t.Run("renames the Node and its service account", func(t *testing.T) {
			ns, ctx, vmdb, nodeID, pmmAgentID := newNode(t)

			// node_name is on the metrics of the Node, and removing the Node later finds its account by the name.
			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "test-bm", "db1").Return(nil).Once()
			vmdb.On("RequestConfigurationUpdate").Once().Return()
			ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
			node, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1")})
			require.NoError(t, err)
			assert.Equal(t, "db1", node.(*inventoryv1.GenericNode).NodeName)
			assert.Equal(t, "db1", storedName(t, ns, ctx, nodeID))
		})

		t.Run("renames a Node without a service account", func(t *testing.T) {
			ns, ctx, vmdb, nodeID, pmmAgentID := newNode(t)

			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "test-bm", "db1").
				Return(fmt.Errorf("%w: pmm-agent-sa-test-bm", services.ErrServiceAccountNotFound)).Once()
			vmdb.On("RequestConfigurationUpdate").Once().Return()
			ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
			_, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1")})
			require.NoError(t, err)
			assert.Equal(t, "db1", storedName(t, ns, ctx, nodeID))
		})

		// A rename that timed out may still have been applied, so the account is renamed back.
		t.Run("keeps the name and renames the account back when Grafana fails", func(t *testing.T) {
			ns, ctx, _, nodeID, _ := newNode(t)

			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "test-bm", "db1").
				Return(errors.New("connection refused")).Once()
			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "db1", "test-bm").Return(nil).Once()
			_, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1")})
			require.EqualError(t, err, "failed to rename the Grafana service account of Node test-bm: connection refused")
			assert.Equal(t, "test-bm", storedName(t, ns, ctx, nodeID))
		})

		t.Run("keeps the name when Grafana has an account under the new one", func(t *testing.T) {
			ns, ctx, _, nodeID, _ := newNode(t)

			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "test-bm", "db1").
				Return(fmt.Errorf("%w: pmm-agent-sa-db1", services.ErrServiceAccountNameTaken)).Once()
			_, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1")})
			tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "Grafana already has a service account named after Node 'db1'. "+
				"Delete or rename it in Grafana, then rename the Node again."), err)
			assert.Equal(t, "test-bm", storedName(t, ns, ctx, nodeID))
		})

		t.Run("renames the service account back when the commit fails", func(t *testing.T) {
			ns, ctx, _, nodeID, _ := newNode(t)

			_, err := ns.db.Exec(`CREATE FUNCTION refuse_commit() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION 'commit refused'; END $$`)
			require.NoError(t, err)
			_, err = ns.db.Exec(`CREATE CONSTRAINT TRIGGER refuse_commit AFTER UPDATE ON nodes
				DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_commit()`)
			require.NoError(t, err)

			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "test-bm", "db1").Return(nil).Once()
			ns.grafanaClient.(*mockGrafanaClient).On("RenameServiceAccount", boundedCtx, "db1", "test-bm").Return(nil).Once()
			_, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1")})
			require.ErrorContains(t, err, "commit refused")
			assert.Equal(t, "test-bm", storedName(t, ns, ctx, nodeID))
		})

		t.Run("doesn't ask Grafana about a dry run, a Node keeping its name or a Remote Node", func(t *testing.T) {
			ns, ctx, vmdb, nodeID, pmmAgentID := newNode(t)

			// The mock has no expectation, so any call to Grafana fails the test.
			node, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1"), DryRun: true})
			require.NoError(t, err)
			assert.Equal(t, "db1", node.(*inventoryv1.GenericNode).NodeName)
			assert.Equal(t, "test-bm", storedName(t, ns, ctx, nodeID))

			vmdb.On("RequestConfigurationUpdate").Once().Return()
			ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
			_, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("test-bm")})
			require.NoError(t, err)

			addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
				Node: &inventoryv1.AddNodeRequest_Remote{
					Remote: &inventoryv1.AddRemoteNodeParams{NodeName: "test-remote"},
				},
			})
			require.NoError(t, err)
			vmdb.On("RequestConfigurationUpdate").Once().Return()
			node, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{
				NodeId:   addNodeResponse.GetRemote().NodeId,
				NodeName: new("remote1"),
			})
			require.NoError(t, err)
			assert.Equal(t, "remote1", node.(*inventoryv1.RemoteNode).NodeName)
		})

		// The deployment recognizes the Nodes it provisions by their name prefixes, connected or not.
		t.Run("refuses a Node the deployment manages", func(t *testing.T) {
			ns, ctx, vmdb, nodeID, pmmAgentID := newNode(t)
			ns.protectedNodePrefixes = []string{"pmm-ha-client-", "test-"}

			_, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("db1"), DryRun: true})
			tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, "Node 'test-bm' is managed by this PMM deployment and can't be renamed."), err)

			// Its labels can still be changed.
			vmdb.On("RequestConfigurationUpdate").Once().Return()
			ns.state.(*mockAgentsStateUpdater).On("RequestStateUpdate", ctx, pmmAgentID).Once().Return()
			_, err = ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeModel: new("m5")})
			require.NoError(t, err)
		})

		t.Run("refuses a name the deployment reserves", func(t *testing.T) {
			ns, ctx, _, nodeID, _ := newNode(t)
			ns.protectedNodePrefixes = []string{"pmm-ha-client-"}

			_, err := ns.ChangeNode(ctx, &inventoryv1.ChangeNodeRequest{NodeId: nodeID, NodeName: new("pmm-ha-client-1"), DryRun: true})
			tests.AssertGRPCError(t, status.New(codes.FailedPrecondition,
				"Node names starting with 'pmm-ha-client-' are reserved for the Nodes this PMM deployment manages."), err)
		})
	})

	t.Run("RemoveProtectedNode", func(t *testing.T) {
		const nodeName = "pmm-pmm-ha-client-0"

		newProtectedNode := func(t *testing.T) (*NodesService, *AgentsService, context.Context, *mockPrometheusService, string, string) {
			t.Helper()

			_, as, ns, teardown, ctx, vmdb := setup(t)
			t.Cleanup(func() { teardown(t) })
			ns.protectedNodePrefixes = []string{"pmm-pmm-ha-client-"}
			as.protectedNodePrefixes = ns.protectedNodePrefixes

			addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
				Node: &inventoryv1.AddNodeRequest_Container{
					Container: &inventoryv1.AddContainerNodeParams{NodeName: nodeName},
				},
			})
			require.NoError(t, err)
			nodeID := addNodeResponse.GetContainer().NodeId
			pmmAgent, err := models.CreatePMMAgent(ns.db.Querier, nodeID, nil)
			require.NoError(t, err)

			return ns, as, ctx, vmdb, nodeID, pmmAgent.AgentID
		}

		// The Inventory page always removes with force, which would take every Service on the Node with it.
		t.Run("is rejected while its pmm-agent is connected", func(t *testing.T) {
			ns, _, ctx, _, nodeID, pmmAgentID := newProtectedNode(t)

			ns.r.(*mockAgentsRegistry).On("IsConnected", pmmAgentID).Return(true)
			expected := status.New(codes.FailedPrecondition, "Node '"+nodeName+"' is managed by this PMM deployment "+
				"and cannot be removed while its pmm-agent is connected. Scale the deployment down to remove it.")
			for _, force := range []bool{false, true} {
				_, err := ns.Remove(ctx, nodeID, force)
				tests.AssertGRPCError(t, expected, err)
			}

			_, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
			require.NoError(t, err)
		})

		// Removing the pmm-agent strands the pod the same way, and would leave the Node unprotected.
		t.Run("keeps its pmm-agent while connected", func(t *testing.T) {
			_, as, ctx, _, _, pmmAgentID := newProtectedNode(t)

			as.r.(*mockAgentsRegistry).On("IsConnected", pmmAgentID).Return(true)
			err := as.Remove(ctx, pmmAgentID, true)
			assert.Equal(t, codes.FailedPrecondition, status.Code(err), err)

			_, err = as.Get(ctx, pmmAgentID)
			require.NoError(t, err)
		})

		t.Run("is removed once its pmm-agent is gone", func(t *testing.T) {
			ns, _, ctx, vmdb, nodeID, pmmAgentID := newProtectedNode(t)

			ns.r.(*mockAgentsRegistry).On("IsConnected", pmmAgentID).Return(false)
			ns.r.(*mockAgentsRegistry).On("Kick", ctx, pmmAgentID).Once()
			vmdb.Mock.On("RequestConfigurationUpdate").Once().Return()
			ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, nodeName, false).Return("", nil)
			_, err := ns.Remove(ctx, nodeID, true)
			require.NoError(t, err)

			_, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
			tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf("Node with ID %q not found.", nodeID)), err)
		})
	})
}

func TestAddNode(t *testing.T) {
	t.Run("BasicGeneric", func(t *testing.T) {
		const nodeID = "00000000-0000-4000-8000-000000000005"
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		actualNodes, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, actualNodes, 1) // PMM Server Node

		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test-bm", Region: "test-region", Address: "test"},
			},
		})
		require.NoError(t, err)

		expectedNode := &inventoryv1.GenericNode{
			NodeId:   nodeID,
			NodeName: "test-bm",
			Region:   "test-region",
			Address:  "test",
		}
		assert.Equal(t, expectedNode, addNodeResponse.GetGeneric())

		getNodeResponse, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
		require.NoError(t, err)
		assert.Equal(t, expectedNode, getNodeResponse)

		nodesResponse, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, nodesResponse, 2)
		assert.Equal(t, expectedNode, nodesResponse[0])

		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-bm", false).Return("", nil)
		_, err = ns.Remove(ctx, nodeID, false)
		require.NoError(t, err)
		getNodeResponse, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf("Node with ID %q not found.", nodeID)), err)
		assert.Nil(t, getNodeResponse)
	})

	t.Run("AddAllNodeTypes", func(t *testing.T) {
		const (
			nodeID1 = "00000000-0000-4000-8000-000000000005"
			nodeID2 = "00000000-0000-4000-8000-000000000006"
			nodeID3 = "00000000-0000-4000-8000-000000000007"
			nodeID4 = "00000000-0000-4000-8000-000000000008"
			nodeID5 = "00000000-0000-4000-8000-000000000009"
		)
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		actualNodes, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, actualNodes, 1) // PMM Server Node

		expectedNode1 := &inventoryv1.GenericNode{
			NodeId:   nodeID1,
			NodeName: "test-name1",
			Region:   "test-region",
			Address:  "test1",
		}
		addNodeResponse, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{
					NodeName: "test-name1",
					Region:   "test-region",
					Address:  "test1",
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, expectedNode1, addNodeResponse.GetGeneric())

		expectedNode2 := &inventoryv1.ContainerNode{
			NodeId:   nodeID2,
			NodeName: "test-name2",
			Region:   "test-region",
			Address:  "test2",
		}
		addNodeResponse, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Container{
				Container: &inventoryv1.AddContainerNodeParams{
					NodeName: "test-name2",
					Region:   "test-region",
					Address:  "test2",
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, expectedNode2, addNodeResponse.GetContainer())

		expectedNode3 := &inventoryv1.RemoteNode{
			NodeId:   nodeID3,
			NodeName: "test-name3",
			Region:   "test-region",
			Address:  "test3",
			CustomLabels: map[string]string{
				"testkey": "test-value",
				"region":  "test-region",
			},
		}
		addNodeResponse, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Remote{
				Remote: &inventoryv1.AddRemoteNodeParams{
					NodeName: "test-name3",
					Region:   "test-region",
					Address:  "test3",
					CustomLabels: map[string]string{
						"testkey": "test-value",
						"region":  "test-region",
					},
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, expectedNode3, addNodeResponse.GetRemote())

		expectedNode4 := &inventoryv1.RemoteAzureDatabaseNode{
			NodeId:   nodeID4,
			NodeName: "test-name4",
			Region:   "test-region",
			Az:       "test-region-az",
			Address:  "test4",
		}
		addNodeResponse, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_RemoteAzure{
				RemoteAzure: &inventoryv1.AddRemoteAzureNodeParams{
					NodeName: "test-name4",
					Region:   "test-region",
					Az:       "test-region-az",
					Address:  "test4",
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, expectedNode4, addNodeResponse.GetRemoteAzureDatabase())

		expectedNode5 := &inventoryv1.RemoteRDSNode{
			NodeId:     nodeID5,
			NodeName:   "test-name5",
			Region:     "test-region",
			Az:         "test-region-az",
			Address:    "test5",
			InstanceId: "test-instance5",
		}
		addNodeResponse, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_RemoteRds{
				RemoteRds: &inventoryv1.AddRemoteRDSNodeParams{
					NodeName:   "test-name5",
					Region:     "test-region",
					Az:         "test-region-az",
					Address:    "test5",
					InstanceId: "test-instance5",
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, expectedNode5, addNodeResponse.GetRemoteRds())

		getNodeResponse, err := ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID1})
		require.NoError(t, err)
		assert.Equal(t, expectedNode1, getNodeResponse)

		nodesResponse, err := ns.List(ctx, models.NodeFilters{})
		require.NoError(t, err)
		require.Len(t, nodesResponse, 6)
		assert.Equal(t, expectedNode1, nodesResponse[0])

		ns.grafanaClient.(*mockGrafanaClient).On("DeleteServiceAccount", boundedCtx, "test-name1", false).Return("", nil)
		_, err = ns.Remove(ctx, nodeID1, false)
		require.NoError(t, err)
		getNodeResponse, err = ns.Get(ctx, &inventoryv1.GetNodeRequest{NodeId: nodeID1})
		tests.AssertGRPCError(t, status.New(codes.NotFound, fmt.Sprintf("Node with ID %q not found.", nodeID1)), err)
		assert.Nil(t, getNodeResponse)
	})

	t.Run("AddRemoteRDSNodeNonUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_RemoteRds{
				RemoteRds: &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test1", Region: "test-region", Address: "test", InstanceId: "test-instance-1"},
			},
		})
		require.NoError(t, err)

		_, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_RemoteRds{
				RemoteRds: &inventoryv1.AddRemoteRDSNodeParams{NodeName: "test2", Region: "test-region", Address: "test", InstanceId: "test-instance-2"},
			},
		})
		expected := status.New(codes.AlreadyExists, `Node with address "test" and region "test-region" already exists.`)
		tests.AssertGRPCError(t, expected, err)
	})

	t.Run("AddHostnameNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test1", Address: "test"},
			},
		})
		require.NoError(t, err)

		_, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test2", Address: "test"},
			},
		})
		require.NoError(t, err)
	})

	t.Run("AddNameEmpty", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(
			ctx,
			&inventoryv1.AddNodeRequest{
				Node: &inventoryv1.AddNodeRequest_Generic{
					Generic: &inventoryv1.AddGenericNodeParams{NodeName: ""},
				},
			},
		)
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Node name.`), err)
	})

	t.Run("AddNameNotUnique", func(t *testing.T) {
		_, _, ns, teardown, ctx, _ := setup(t)
		t.Cleanup(func() { teardown(t) })

		_, err := ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Generic{
				Generic: &inventoryv1.AddGenericNodeParams{NodeName: "test", Address: "test"},
			},
		})
		require.NoError(t, err)

		_, err = ns.AddNode(ctx, &inventoryv1.AddNodeRequest{
			Node: &inventoryv1.AddNodeRequest_Remote{
				Remote: &inventoryv1.AddRemoteNodeParams{NodeName: "test"},
			},
		})
		tests.AssertGRPCError(t, status.New(codes.AlreadyExists, `Node with name test already exists.`), err)
	})
}

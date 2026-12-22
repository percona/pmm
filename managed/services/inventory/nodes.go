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
	"maps"
	"strings"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/utils/logger"
)

// NodesService works with inventory API Nodes.
type NodesService struct {
	db            *reform.DB
	r             agentsRegistry
	state         agentsStateUpdater
	vmdb          prometheusService
	grafanaClient grafanaClient

	// protectedNodePrefixes holds the Node name prefixes of the Nodes this PMM deployment
	// provisioned for itself, which users cannot remove, see services.CheckNodeRemovable.
	protectedNodePrefixes []string
}

// NewNodesService returns Inventory API handler for managing Nodes.
func NewNodesService(
	db *reform.DB,
	r agentsRegistry,
	state agentsStateUpdater,
	vmdb prometheusService,
	gc grafanaClient,
	protectedNodePrefixes []string,
) *NodesService {
	return &NodesService{
		db:                    db,
		r:                     r,
		state:                 state,
		vmdb:                  vmdb,
		grafanaClient:         gc,
		protectedNodePrefixes: protectedNodePrefixes,
	}
}

// List returns a list of all Nodes.
func (s *NodesService) List(ctx context.Context, filters models.NodeFilters) ([]inventoryv1.Node, error) {
	var nodes []*models.Node
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		nodes, err = models.FindNodes(tx.Querier, filters)
		return err
	})
	if e != nil {
		return nil, e
	}

	res := make([]inventoryv1.Node, len(nodes))
	for i, n := range nodes {
		res[i], e = services.ToAPINode(n)
		if e != nil {
			return nil, e
		}
	}
	return res, nil
}

// Get returns a single Node by ID.
func (s *NodesService) Get(ctx context.Context, req *inventoryv1.GetNodeRequest) (inventoryv1.Node, error) { //nolint:ireturn
	modelNode := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		modelNode, err = models.FindNodeByID(tx.Querier, req.NodeId)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	node, err := services.ToAPINode(modelNode)
	if err != nil {
		return nil, err
	}

	return node, nil
}

// errDryRun rolls back the transaction of a dry run.
var errDryRun = errors.New("dry run")

// ChangeNode changes the name and labels of a Node, or with dry_run returns the Node as it would be without changing it.
func (s *NodesService) ChangeNode(ctx context.Context, req *inventoryv1.ChangeNodeRequest) (inventoryv1.Node, error) { //nolint:ireturn
	params := &models.ChangeNodeParams{
		NodeName:    req.NodeName,
		Environment: req.Environment,
		NodeModel:   req.NodeModel,
		Region:      req.Region,
		AZ:          req.Az,
	}
	if req.CustomLabels != nil {
		params.CustomLabels = req.GetCustomLabels().GetValues()
		if params.CustomLabels == nil {
			params.CustomLabels = map[string]string{}
		}
	}

	var node *models.Node
	var notify agentsToNotify
	var renamedFrom string
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		oldName, err := s.checkRename(tx.Querier, req)
		if err != nil {
			return err
		}

		node, err = models.ChangeNode(tx.Querier, req.NodeId, params)
		if err != nil {
			return err
		}

		if req.DryRun {
			return errDryRun
		}

		notify, err = agentsAffectedBy(tx.Querier, node.NodeID)
		if err != nil {
			return err
		}

		// Last, so that only the commit can fail after Grafana has the new name.
		if oldName != "" {
			var mayHaveRenamed bool
			mayHaveRenamed, err = s.renameServiceAccount(ctx, node, oldName, node.NodeName)
			if mayHaveRenamed {
				renamedFrom = oldName
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
	if e != nil && renamedFrom != "" {
		// The Node keeps its name, so its account has to keep it too.
		_, err := s.renameServiceAccount(context.WithoutCancel(ctx), node, node.NodeName, renamedFrom)
		if err != nil {
			logger.Get(ctx).WithField("node_id", node.NodeID).WithField("node_name", renamedFrom).
				Errorf("Failed to rename the Grafana service account back from %s: %s", node.NodeName, err)
		}
	}
	if e != nil && !errors.Is(e, errDryRun) {
		return nil, e
	}

	if req.DryRun {
		return services.ToAPINode(node)
	}

	// The labels of a Node are on the metrics of the Node and of every Service on it. Pull mode takes
	// them from the scrape configuration, push mode from the vmagent configuration of each pmm-agent.
	s.vmdb.RequestConfigurationUpdate()
	maps.Copy(notify.setState, notify.kick)
	for id := range notify.setState {
		s.state.RequestStateUpdate(ctx, id)
	}

	return services.ToAPINode(node)
}

// checkRename returns the current name of a Node the request renames, or an empty string when it doesn't rename it.
func (s *NodesService) checkRename(q *reform.Querier, req *inventoryv1.ChangeNodeRequest) (string, error) {
	if req.NodeName == nil {
		return "", nil
	}

	node, err := models.FindNodeByIDForUpdate(q, req.NodeId)
	if err != nil {
		return "", err
	}
	if node.NodeName == req.GetNodeName() {
		return "", nil
	}

	// The deployment recognizes the Nodes it provisions by their name prefixes.
	if s.reservedNodeNamePrefix(node.NodeName) != "" {
		return "", status.Errorf(codes.FailedPrecondition, "Node '%s' is managed by this PMM deployment and can't be renamed.", node.NodeName)
	}
	prefix := s.reservedNodeNamePrefix(req.GetNodeName())
	if prefix != "" {
		return "", status.Errorf(codes.FailedPrecondition,
			"Node names starting with '%s' are reserved for the Nodes this PMM deployment manages.", prefix)
	}

	return node.NodeName, nil
}

// reservedNodeNamePrefix returns the prefix of the name that this deployment reserves for the Nodes it provisions, if any.
func (s *NodesService) reservedNodeNamePrefix(name string) string {
	for _, prefix := range s.protectedNodePrefixes {
		if strings.HasPrefix(name, prefix) {
			return prefix
		}
	}

	return ""
}

// renameServiceAccount renames the Grafana service account that pmm-agent authenticates with, named after the
// Node, and reports whether Grafana may have the new name, which a failed rename may have too.
func (s *NodesService) renameServiceAccount(ctx context.Context, node *models.Node, oldName, newName string) (bool, error) {
	// See removeServiceAccount.
	if node.NodeType != models.GenericNodeType && node.NodeType != models.ContainerNodeType {
		return false, nil
	}

	err := services.RenameNodeServiceAccount(ctx, s.grafanaClient, oldName, newName)
	switch {
	case errors.Is(err, services.ErrServiceAccountNotFound):
		return false, nil
	case errors.Is(err, services.ErrServiceAccountNameTaken):
		return false, status.Errorf(codes.FailedPrecondition,
			"Grafana already has a service account named after Node '%s'. Delete or rename it in Grafana, then rename the Node again.", newName)
	case err != nil:
		// A request that timed out may still have been applied.
		return true, fmt.Errorf("failed to rename the Grafana service account of Node %s: %w", oldName, err)
	}

	return true, nil
}

// AddNode adds any type of Node.
func (s *NodesService) AddNode(ctx context.Context, req *inventoryv1.AddNodeRequest) (*inventoryv1.AddNodeResponse, error) {
	res := &inventoryv1.AddNodeResponse{}

	switch req.Node.(type) {
	case *inventoryv1.AddNodeRequest_Generic:
		node, err := s.addGenericNode(ctx, req.GetGeneric())
		if err != nil {
			return nil, err
		}
		res.Node = &inventoryv1.AddNodeResponse_Generic{Generic: node}
	case *inventoryv1.AddNodeRequest_Container:
		node, err := s.addContainerNode(ctx, req.GetContainer())
		if err != nil {
			return nil, err
		}
		res.Node = &inventoryv1.AddNodeResponse_Container{Container: node}
	case *inventoryv1.AddNodeRequest_Remote:
		node, err := s.addRemoteNode(ctx, req.GetRemote())
		if err != nil {
			return nil, err
		}
		res.Node = &inventoryv1.AddNodeResponse_Remote{Remote: node}
	case *inventoryv1.AddNodeRequest_RemoteRds:
		node, err := s.AddRemoteRDSNode(ctx, req.GetRemoteRds())
		if err != nil {
			return nil, err
		}
		res.Node = &inventoryv1.AddNodeResponse_RemoteRds{RemoteRds: node}
	case *inventoryv1.AddNodeRequest_RemoteAzure:
		node, err := s.AddRemoteAzureDatabaseNode(ctx, req.GetRemoteAzure())
		if err != nil {
			return nil, err
		}
		res.Node = &inventoryv1.AddNodeResponse_RemoteAzureDatabase{RemoteAzureDatabase: node}
	default:
		return nil, fmt.Errorf("invalid request %v", req.GetNode())
	}

	return res, nil
}

// AddGenericNode adds Generic Node.
func (s *NodesService) addGenericNode(ctx context.Context, req *inventoryv1.AddGenericNodeParams) (*inventoryv1.GenericNode, error) {
	params := &models.CreateNodeParams{
		NodeName:     req.NodeName,
		Address:      req.Address,
		MachineID:    pointer.ToStringOrNil(req.MachineId),
		Distro:       req.Distro,
		NodeModel:    req.NodeModel,
		Region:       pointer.ToStringOrNil(req.Region),
		AZ:           req.Az,
		CustomLabels: req.CustomLabels,
	}

	node := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		node, err = models.CreateNode(tx.Querier, models.GenericNodeType, params)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	invNode, err := services.ToAPINode(node)
	if err != nil {
		return nil, err
	}

	return invNode.(*inventoryv1.GenericNode), nil //nolint:forcetypeassert
}

// AddContainerNode adds Container Node.
func (s *NodesService) addContainerNode(ctx context.Context, req *inventoryv1.AddContainerNodeParams) (*inventoryv1.ContainerNode, error) {
	params := &models.CreateNodeParams{
		NodeName:      req.NodeName,
		Address:       req.Address,
		MachineID:     pointer.ToStringOrNil(req.MachineId),
		ContainerID:   pointer.ToStringOrNil(req.ContainerId),
		ContainerName: pointer.ToStringOrNil(req.ContainerName),
		NodeModel:     req.NodeModel,
		Region:        pointer.ToStringOrNil(req.Region),
		AZ:            req.Az,
		CustomLabels:  req.CustomLabels,
	}

	node := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		node, err = models.CreateNode(tx.Querier, models.ContainerNodeType, params)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	invNode, err := services.ToAPINode(node)
	if err != nil {
		return nil, err
	}

	return invNode.(*inventoryv1.ContainerNode), nil //nolint:forcetypeassert
}

// AddRemoteNode adds Remote Node.
func (s *NodesService) addRemoteNode(ctx context.Context, req *inventoryv1.AddRemoteNodeParams) (*inventoryv1.RemoteNode, error) {
	params := &models.CreateNodeParams{
		NodeName:     req.NodeName,
		Address:      req.Address,
		NodeModel:    req.NodeModel,
		Region:       pointer.ToStringOrNil(req.Region),
		AZ:           req.Az,
		CustomLabels: req.CustomLabels,
	}

	node := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		node, err = models.CreateNode(tx.Querier, models.RemoteNodeType, params)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	invNode, err := services.ToAPINode(node)
	if err != nil {
		return nil, err
	}

	return invNode.(*inventoryv1.RemoteNode), nil //nolint:forcetypeassert
}

// AddRemoteRDSNode adds a new RDS node.
func (s *NodesService) AddRemoteRDSNode(ctx context.Context, req *inventoryv1.AddRemoteRDSNodeParams) (*inventoryv1.RemoteRDSNode, error) {
	params := &models.CreateNodeParams{
		NodeName:     req.NodeName,
		Address:      req.Address,
		InstanceID:   req.InstanceId,
		NodeModel:    req.NodeModel,
		Region:       pointer.ToStringOrNil(req.Region),
		AZ:           req.Az,
		CustomLabels: req.CustomLabels,
	}

	node := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		node, err = models.CreateNode(tx.Querier, models.RemoteRDSNodeType, params)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	invNode, err := services.ToAPINode(node)
	if err != nil {
		return nil, err
	}

	return invNode.(*inventoryv1.RemoteRDSNode), nil //nolint:forcetypeassert
}

// AddRemoteAzureDatabaseNode adds a new Azure database node
//
//nolint:dupl
func (s *NodesService) AddRemoteAzureDatabaseNode(ctx context.Context, req *inventoryv1.AddRemoteAzureNodeParams) (*inventoryv1.RemoteAzureDatabaseNode, error) {
	params := &models.CreateNodeParams{
		NodeName:     req.NodeName,
		Address:      req.Address,
		NodeModel:    req.NodeModel,
		Region:       pointer.ToStringOrNil(req.Region),
		AZ:           req.Az,
		CustomLabels: req.CustomLabels,
	}

	node := &models.Node{}
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		node, err = models.CreateNode(tx.Querier, models.RemoteAzureDatabaseNodeType, params)
		if err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return nil, e
	}

	invNode, err := services.ToAPINode(node)
	if err != nil {
		return nil, err
	}

	return invNode.(*inventoryv1.RemoteAzureDatabaseNode), nil //nolint:forcetypeassert
}

// removeServiceAccount deletes the Grafana service account of a Node which has been removed, and returns
// what the caller is to be told about it. Pmm-agent authenticates with a token of the account named after
// the Node, so the account goes with the Node.
//
// The Node is already gone by the time this runs, so a Grafana which cannot be reached is reported rather
// than returned as an error: refusing here would only leave the caller with a removal which did happen
// and an error which says it did not.
//
// Force is deliberately not taken: removing a Node means "the Node with everything on it", while
// DeleteServiceAccount reads its own force as "delete the account even when it holds tokens nobody here
// created", which removing a Node does not ask for. Grafana keeps such an account, deletes only
// pmm-agent's own token, and says so in the warning returned here.
func (s *NodesService) removeServiceAccount(ctx context.Context, node *models.Node) string {
	// Only a Node which pmm-agent registered has an account, and RegisterNode takes Generic and Container
	// alone. Asking Grafana about the rest would make their removal depend on it to delete an account
	// which cannot exist.
	if node.NodeType != models.GenericNodeType && node.NodeType != models.ContainerNodeType {
		return ""
	}

	warning, err := services.RemoveNodeServiceAccount(ctx, s.grafanaClient, node.NodeName, false)
	switch {
	case errors.Is(err, services.ErrServiceAccountNotFound):
		// A Node no pmm-agent ever registered, one added through the inventory API among them, has none.
		logger.Get(ctx).Debugf("Node %s had no service account to delete.", node.NodeName)
		return ""
	case err != nil:
		logger.Get(ctx).Warnf("Failed to delete the service account of node %s: %s", node.NodeName, err)
		return fmt.Sprintf("Node %s was removed, but its Grafana service account was not deleted, so the"+
			" token of its pmm-agent is still live: %s", node.NodeName, err)
	case warning != "":
		// Also on the record here: the response reaches one caller, who may discard it, while a credential
		// outliving its Node is worth being able to find afterwards.
		logger.Get(ctx).Warnf("Service account of node %s: %s", node.NodeName, warning)
	}

	return warning
}

// agentsToNotify names the pmm-agents which have to hear about a Node removal: those running on the
// Node, which go with it, and those whose state changes because something they monitor did.
type agentsToNotify struct {
	kick     map[string]struct{}
	setState map[string]struct{}
}

// agentsAffectedBy collects the pmm-agents a cascading removal of the given Node reaches.
func agentsAffectedBy(q *reform.Querier, nodeID string) (agentsToNotify, error) {
	notify := agentsToNotify{
		kick:     make(map[string]struct{}),
		setState: make(map[string]struct{}),
	}

	agents, err := models.FindPMMAgentsRunningOnNode(q, nodeID)
	if err != nil {
		return notify, fmt.Errorf("failed to get pmm-agents running on node %s: %w", nodeID, err)
	}
	for _, a := range agents {
		notify.kick[a.AgentID] = struct{}{}
	}

	agents, err = models.FindAgents(q, models.AgentFilters{NodeID: nodeID})
	if err != nil {
		return notify, fmt.Errorf("failed to get agents on node %s: %w", nodeID, err)
	}
	for _, a := range agents {
		if a.PMMAgentID != nil {
			notify.setState[pointer.GetString(a.PMMAgentID)] = struct{}{}
		}
	}

	agents, err = models.FindPMMAgentsForServicesOnNode(q, nodeID)
	if err != nil {
		return notify, fmt.Errorf("failed to get pmm-agents for services on node %s: %w", nodeID, err)
	}
	for _, a := range agents {
		notify.setState[a.AgentID] = struct{}{}
	}

	return notify, nil
}

// Remove removes Node without any Agents and Services.
// Removes Node with the Agents and Services if force == true.
// Returns an error if force == false and Node has Agents or Services.
// The returned warning names what the removal left behind on purpose, which is the Grafana service
// account when it holds tokens pmm-agent did not create.
func (s *NodesService) Remove(ctx context.Context, id string, force bool) (string, error) {
	node, err := models.FindNodeByID(s.db.Querier, id)
	if err != nil {
		return "", err
	}

	var notify agentsToNotify

	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := services.CheckNodeRemovable(tx.Querier, s.r, node, s.protectedNodePrefixes)
		if err != nil {
			return err
		}

		mode := models.RemoveRestrict
		if force {
			mode = models.RemoveCascade

			notify, err = agentsAffectedBy(tx.Querier, id)
			if err != nil {
				return err
			}
		}

		return models.RemoveNode(tx.Querier, id, mode)
	})
	if e != nil {
		return "", e
	}

	for id := range notify.setState {
		s.state.RequestStateUpdate(ctx, id)
	}
	for id := range notify.kick {
		s.r.Kick(ctx, id)
	}

	if force {
		// It's required to regenerate victoriametrics config file for the agents which aren't run by pmm-agent.
		s.vmdb.RequestConfigurationUpdate()
	}

	// After the commit, because deleting the account is not reversible while the removal still is: run
	// inside the transaction, a commit which fails after Grafana answered would restore the Node, its
	// Agents and its Services around a token which is permanently gone, leaving a pmm-agent which can
	// never authenticate again and no path back but a --force re-registration. WithoutCancel for the
	// mirror of the same reason UnregisterNode has it: the Node is gone, so a client which gave up must
	// not leave the account behind.
	warning := s.removeServiceAccount(context.WithoutCancel(ctx), node)

	return warning, nil
}

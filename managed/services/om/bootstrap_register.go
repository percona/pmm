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
	"errors"
	"fmt"
	"math"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// pushMetricsFor mirrors AddService's default metrics mode: push, except for pmm-agent on PMM Server.
// Pull would need PMM Server to reach the host's ephemeral exporter port.
func pushMetricsFor(pmmAgentID string) bool {
	return pmmAgentID != models.PMMServerAgentID
}

// errInstalledClusterRemoved reports that the cluster a run installed is being uninstalled or is gone.
var errInstalledClusterRemoved = errors.New("the installed cluster is uninstalled")

// registeredMongod identifies the PMM inventory records a bootstrap host registration produced.
type registeredMongod struct {
	nodeID          string
	serviceID       string
	exporterAgentID string
}

// registerBootstrapHost idempotently registers a host's mongod and links it to the host's member of clusterID,
// which is empty for a run without a managed cluster.
func (s *Service) registerBootstrapHost(
	ctx context.Context, clusterID, nodeID, host, replicaSetName string, port uint32, environment, cluster, username, password string,
) error {
	if port == 0 || port > math.MaxUint16 {
		return fmt.Errorf("the run reports an invalid port %d; cannot register the mongod on node %s", port, nodeID)
	}
	servicePort := uint16(port)

	var pmmAgentID string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// The row lock makes an uninstall wait to start until this registration commits.
		if clusterID != "" {
			clusterStatus, err := models.LockOmClusterStatus(tx, clusterID)
			if err != nil {
				return err
			}
			if clusterStatus == models.OmClusterRemoving || clusterStatus == models.OmClusterRemoved {
				return errInstalledClusterRemoved
			}
		}

		agents, err := models.FindPMMAgentsRunningOnNode(tx.Querier, nodeID)
		if err != nil {
			return fmt.Errorf("failed to find a pmm-agent on node %s: %w", nodeID, err)
		}
		if len(agents) == 0 {
			return fmt.Errorf("no pmm-agent runs on node %s; cannot register its mongod", nodeID)
		}
		pmmAgentID = agents[0].AgentID

		existing, err := models.FindServices(tx.Querier, models.ServiceFilters{NodeID: nodeID, ServiceType: new(models.MongoDBServiceType)})
		if err != nil {
			return fmt.Errorf("failed to check for an existing MongoDB service on node %s: %w", nodeID, err)
		}
		var refs registeredMongod
		if len(existing) > 0 {
			refs, err = mongodRefs(tx.Querier, nodeID, existing[0].ServiceID)
		} else {
			refs, err = addMongod(tx.Querier, pmmAgentID, &models.AddDBMSServiceParams{
				// Named by host: names are unique across PMM and every member shares the replica set name.
				ServiceName:    host + "-mongod",
				NodeID:         nodeID,
				Environment:    environment,
				Cluster:        cluster,
				ReplicationSet: replicaSetName,
				Port:           &servicePort,
			}, username, password)
		}
		if err != nil {
			return err
		}
		if clusterID == "" {
			return nil
		}
		return models.LinkInstalledMember(tx.Querier, clusterID, host, refs.nodeID, refs.serviceID, refs.exporterAgentID)
	})
	if err != nil {
		return err
	}
	// Requested for an existing service too: pmm-agent starts the exporter only on a state update, and an
	// earlier registration may have missed it.
	if s.stateUpdater != nil {
		s.stateUpdater.RequestStateUpdate(ctx, pmmAgentID)
	}
	return nil
}

// addMongod adds a mongod service at its node's address, with the exporter that monitors it.
func addMongod(q *reform.Querier, pmmAgentID string, params *models.AddDBMSServiceParams, username, password string) (registeredMongod, error) {
	address := params.NodeID
	node, err := models.FindNodeByID(q, params.NodeID)
	if err == nil && node.Address != "" {
		address = node.Address
	}
	params.Address = &address

	service, err := models.AddNewService(q, models.MongoDBServiceType, params)
	if err != nil {
		return registeredMongod{}, fmt.Errorf("failed to add the MongoDB service: %w", err)
	}
	agent, err := models.CreateAgent(q, models.MongoDBExporterType, &models.CreateAgentParams{
		PMMAgentID:          pmmAgentID,
		ServiceID:           service.ServiceID,
		Username:            username,
		Password:            password,
		MongoDBOptions:      models.MongoDBOptions{},
		SkipConnectionCheck: true,
		ExporterOptions: models.ExporterOptions{
			PushMetrics: pushMetricsFor(pmmAgentID),
		},
	})
	if err != nil {
		return registeredMongod{}, fmt.Errorf("failed to create the mongodb_exporter agent: %w", err)
	}
	return registeredMongod{nodeID: params.NodeID, serviceID: service.ServiceID, exporterAgentID: agent.AgentID}, nil
}

// mongodRefs returns the ids to link a member to for a mongod service that already exists on the node.
func mongodRefs(q *reform.Querier, nodeID, serviceID string) (registeredMongod, error) {
	exporters, err := models.FindAgents(q, models.AgentFilters{ServiceID: serviceID, AgentType: new(models.MongoDBExporterType)})
	if err != nil {
		return registeredMongod{}, fmt.Errorf("failed to find the mongodb_exporter on service %s: %w", serviceID, err)
	}
	refs := registeredMongod{nodeID: nodeID, serviceID: serviceID}
	if len(exporters) > 0 {
		refs.exporterAgentID = exporters[0].AgentID
	}
	return refs, nil
}

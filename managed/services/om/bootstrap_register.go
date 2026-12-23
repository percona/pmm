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
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// pushMetricsFor mirrors AddService's default metrics mode: push, except for pmm-agent on PMM Server.
// Pull would need PMM Server to reach the host's ephemeral exporter port.
func pushMetricsFor(pmmAgentID string) bool {
	return pmmAgentID != models.PMMServerAgentID
}

// bootstrapServiceName names an install's service after its host, since every member shares the replica set name.
func bootstrapServiceName(host string) string {
	return host + "-mongod"
}

// isBootstrapService reports whether a PMM service is the one an install registers on the node and port.
func isBootstrapService(service *models.Service, nodeID string, port uint32) bool {
	return service.NodeID == nodeID && service.ServiceType == models.MongoDBServiceType &&
		service.Port != nil && uint32(*service.Port) == port
}

// hasBootstrapService reports whether PMM holds the install's service on the host and the inventory app lists it.
func hasBootstrapService(q *reform.Querier, host extensionsHost, executorHost string, port uint32) bool {
	name := bootstrapServiceName(executorHost)
	listed := slices.ContainsFunc(host.Services, func(listed extensionsService) bool {
		return listed.Name == name && listed.Port != nil && int64(*listed.Port) == int64(port)
	})
	if !listed {
		return false
	}
	service, err := models.FindServiceByName(q, name)
	return err == nil && isBootstrapService(service, host.NodeID, port)
}

// registerBootstrapHost is idempotent: it adds the install's service unless it exists, then its exporter unless it has one.
func (s *Service) registerBootstrapHost(
	ctx context.Context, nodeID, host, replicaSetName string, port uint32, environment, cluster, username, password string,
) error {
	if port == 0 || port > math.MaxUint16 {
		return fmt.Errorf("the run reports an invalid port %d; cannot register the mongod on node %s", port, nodeID)
	}
	servicePort := uint16(port)

	agents, err := models.FindPMMAgentsRunningOnNode(s.db.Querier, nodeID)
	if err != nil {
		return fmt.Errorf("failed to find a pmm-agent on node %s: %w", nodeID, err)
	}
	if len(agents) == 0 {
		return fmt.Errorf("no pmm-agent runs on node %s; cannot register its mongod", nodeID)
	}
	pmmAgentID := agents[0].AgentID

	name := bootstrapServiceName(host)
	e := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var serviceID string
		existing, err := models.FindServiceByName(tx.Querier, name)
		switch {
		case status.Code(err) == codes.NotFound:
			address := nodeID
			node, findErr := models.FindNodeByID(tx.Querier, nodeID)
			if findErr == nil && node.Address != "" {
				address = node.Address
			}
			service, err := models.AddNewService(tx.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
				ServiceName:    name,
				NodeID:         nodeID,
				Environment:    environment,
				Cluster:        cluster,
				ReplicationSet: replicaSetName,
				Address:        &address,
				Port:           &servicePort,
			})
			if err != nil {
				return fmt.Errorf("failed to add the MongoDB service: %w", err)
			}
			serviceID = service.ServiceID
		case err != nil:
			return fmt.Errorf("failed to look up service %s: %w", name, err)
		case !isBootstrapService(existing, nodeID, port):
			endpoint := "port " + strconv.Itoa(int(pointer.GetUint16(existing.Port)))
			if existing.Port == nil && existing.Socket != nil {
				endpoint = "socket " + *existing.Socket
			}
			return fmt.Errorf("service %s already exists as a %s service on node %s, %s; this install's mongod is on node %s, port %d",
				name, existing.ServiceType, bootstrapNodeName(tx.Querier, existing.NodeID), endpoint,
				bootstrapNodeName(tx.Querier, nodeID), servicePort)
		default:
			serviceID = existing.ServiceID
		}

		exporters, err := models.FindAgents(tx.Querier, models.AgentFilters{ServiceID: serviceID, AgentType: new(models.MongoDBExporterType)})
		if err != nil {
			return fmt.Errorf("failed to look up the mongodb_exporter of service %s: %w", serviceID, err)
		}
		if len(exporters) > 0 {
			return nil
		}
		_, err = models.CreateAgent(tx.Querier, models.MongoDBExporterType, &models.CreateAgentParams{
			PMMAgentID:          pmmAgentID,
			ServiceID:           serviceID,
			Username:            username,
			Password:            password,
			MongoDBOptions:      models.MongoDBOptions{},
			SkipConnectionCheck: true,
			ExporterOptions: models.ExporterOptions{
				PushMetrics: pushMetricsFor(pmmAgentID),
			},
		})
		if err != nil {
			return fmt.Errorf("failed to create the mongodb_exporter agent: %w", err)
		}
		return nil
	})
	if e != nil {
		return e
	}
	// pmm-agent starts an exporter only on a state update, and an earlier registration may have missed it.
	if s.stateUpdater != nil {
		s.stateUpdater.RequestStateUpdate(ctx, pmmAgentID)
	}
	return nil
}

// bootstrapNodeName returns the node's name, or its ID when the node cannot be read.
func bootstrapNodeName(q *reform.Querier, nodeID string) string {
	node, err := models.FindNodeByID(q, nodeID)
	if err != nil {
		return nodeID
	}
	return node.NodeName
}

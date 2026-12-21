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

package management

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/prometheus/common/model"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/auth"
)

// ManagementService allows to interact with services.
type ManagementService struct { //nolint:revive
	managementv1.UnimplementedManagementServiceServer

	db            *reform.DB
	r             agentsRegistry
	state         agentsStateUpdater
	cc            connectionChecker
	sib           serviceInfoBroker
	vmdb          prometheusService
	vc            versionCache
	grafanaClient grafanaClient
	vmClient      victoriaMetricsClient
	stm           scheduledTasksRemover
	l             *logrus.Entry

	// internalNodePrefixes holds the Node name prefixes reserved for the internal
	// infrastructure of this PMM deployment, e.g. its HA persistence layer.
	internalNodePrefixes []string
	// protectedNodePrefixes holds the Node name prefixes of the Nodes this PMM deployment
	// provisioned for itself, which users cannot remove, see services.CheckNodeRemovable.
	protectedNodePrefixes []string
	// haEnabled indicates whether this PMM Server is a node of an HA cluster.
	haEnabled bool
}

// upMetricSelectors match the per-service-type "up" metrics that back the service status.
var upMetricSelectors = []string{
	`pg_up{collector="exporter",job=~".*_hr$"}`,
	`mysql_up{job=~".*_hr$"}`,
	`mongodb_up{job=~".*_hr$"}`,
	`proxysql_up{job=~".*_hr$"}`,
	`haproxy_backend_status{state="UP"}`,
	`redis_up{job=~".*_hr$"}`,
	`up{service_type='external'}`,
}

// staleStatusWindow bounds how old an "up" sample may be to still derive a service status
// when no fresh sample exists. Vmagents replay buffered data oldest-first after an outage,
// so the newest sample VM has can be as old as the outage plus the replay backlog; the window
// must comfortably cover both. It only applies while the service's pmm-agent is connected,
// so a wide window does not keep dead clients' statuses alive.
const staleStatusWindow = "24h"

// NewManagementService creates a ManagementService instance.
func NewManagementService(
	db *reform.DB,
	r agentsRegistry,
	state agentsStateUpdater,
	cc connectionChecker,
	sib serviceInfoBroker,
	vmdb prometheusService,
	vc versionCache,
	grafanaClient grafanaClient,
	vmClient victoriaMetricsClient,
	stm scheduledTasksRemover,
	internalNodePrefixes []string,
	protectedNodePrefixes []string,
	haEnabled bool,
) *ManagementService {
	return &ManagementService{
		db:                    db,
		r:                     r,
		state:                 state,
		cc:                    cc,
		sib:                   sib,
		vmdb:                  vmdb,
		vc:                    vc,
		grafanaClient:         grafanaClient,
		vmClient:              vmClient,
		stm:                   stm,
		l:                     logrus.WithField("service", "management"),
		internalNodePrefixes:  internalNodePrefixes,
		protectedNodePrefixes: protectedNodePrefixes,
		haEnabled:             haEnabled,
	}
}

// isInternalNode reports whether the Node belongs to the internal infrastructure of this
// PMM deployment and therefore must not host user monitoring workloads.
//
// In an HA deployment that covers the PMM Server Nodes themselves: they are expected to spend
// their resources on serving PMM, and a Client is pre-provisioned to carry the monitoring instead.
// A single-node deployment keeps its Node available, as it is the only one there is.
func (s *ManagementService) isInternalNode(node *models.Node) bool {
	if s.haEnabled && node.IsPMMServerNode {
		return true
	}

	for _, prefix := range s.internalNodePrefixes {
		if strings.HasPrefix(node.NodeName, prefix) {
			return true
		}
	}

	return false
}

// isProtectedNode reports whether users cannot remove the Node, see services.IsNodeProtected.
func (s *ManagementService) isProtectedNode(ctx context.Context, node *models.Node) (bool, error) {
	return services.IsNodeProtected(s.db.WithContext(ctx), s.r, node, s.protectedNodePrefixes)
}

// A map to check if the service is supported.
// NOTE: known external services appear to match the vendor names,
// (e.g. "mysql", "mongodb", "postgresql", "valkey", "proxysql", "haproxy"),
// which is why ServiceType_EXTERNAL_SERVICE is not part of this map.
var supportedServices = map[string]inventoryv1.ServiceType{
	string(models.MySQLServiceType):      inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
	string(models.MongoDBServiceType):    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
	string(models.PostgreSQLServiceType): inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
	string(models.ValkeyServiceType):     inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
	string(models.ProxySQLServiceType):   inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
	string(models.HAProxyServiceType):    inventoryv1.ServiceType_SERVICE_TYPE_HAPROXY_SERVICE,
}

// nodeIDForAddService returns the Node the requested Service would be attached to.
// RDS and Azure create their own remote node, so they carry no node ID of their own.
func nodeIDForAddService(req *managementv1.AddServiceRequest) string {
	switch req.Service.(type) {
	case *managementv1.AddServiceRequest_Mysql:
		return req.GetMysql().NodeId
	case *managementv1.AddServiceRequest_Mongodb:
		return req.GetMongodb().NodeId
	case *managementv1.AddServiceRequest_Postgresql:
		return req.GetPostgresql().NodeId
	case *managementv1.AddServiceRequest_Proxysql:
		return req.GetProxysql().NodeId
	case *managementv1.AddServiceRequest_Haproxy:
		return req.GetHaproxy().NodeId
	case *managementv1.AddServiceRequest_External:
		return req.GetExternal().NodeId
	case *managementv1.AddServiceRequest_Valkey:
		return req.GetValkey().NodeId
	default:
		return ""
	}
}

// localAddresses resolve to the Node an Agent runs on. Monitoring them delegates no work to
// that Node beyond what it already does for itself.
var localAddresses = map[string]struct{}{"": {}, "localhost": {}, "127.0.0.1": {}, "::1": {}}

// checkNodeIsEligible rejects requests which delegate monitoring of a remote address to an
// Agent running on a Node reserved for the internal infrastructure of this PMM deployment.
// Those Nodes still monitor the services inside their own pod, hence the address check.
func (s *ManagementService) checkNodeIsEligible(ctx context.Context, pmmAgentID, address string) error {
	if pmmAgentID == "" || (len(s.internalNodePrefixes) == 0 && !s.haEnabled) {
		return nil
	}
	_, isLocal := localAddresses[address]
	if isLocal {
		return nil
	}

	agent, err := models.FindAgentByID(s.db.WithContext(ctx), pmmAgentID)
	if err != nil {
		return err
	}
	nodeID := pointer.GetString(agent.RunsOnNodeID)
	if nodeID == "" {
		return nil
	}

	node, err := models.FindNodeByID(s.db.WithContext(ctx), nodeID)
	if err != nil {
		return err
	}
	if !s.isInternalNode(node) {
		return nil
	}

	return status.Errorf(codes.FailedPrecondition,
		"Node '%s' is a part of the internal infrastructure of this PMM deployment and cannot monitor other services.", node.NodeName)
}

// addServiceTarget returns the pmm-agent which is to run the Service's Agents together with the
// address it is to monitor, for the Service types which delegate monitoring to an existing Node.
func addServiceTarget(req *managementv1.AddServiceRequest) (string, string) {
	switch req.Service.(type) {
	case *managementv1.AddServiceRequest_Mysql:
		return req.GetMysql().GetPmmAgentId(), req.GetMysql().GetAddress()
	case *managementv1.AddServiceRequest_Mongodb:
		return req.GetMongodb().GetPmmAgentId(), req.GetMongodb().GetAddress()
	case *managementv1.AddServiceRequest_Postgresql:
		return req.GetPostgresql().GetPmmAgentId(), req.GetPostgresql().GetAddress()
	case *managementv1.AddServiceRequest_Proxysql:
		return req.GetProxysql().GetPmmAgentId(), req.GetProxysql().GetAddress()
	case *managementv1.AddServiceRequest_Valkey:
		return req.GetValkey().GetPmmAgentId(), req.GetValkey().GetAddress()
	case *managementv1.AddServiceRequest_Rds:
		return req.GetRds().GetPmmAgentId(), req.GetRds().GetAddress()
	default:
		// External and HAProxy Services are scraped on the Node their exporter runs on,
		// so they cannot offload work onto it.
		return "", ""
	}
}

// AddService add a Service and its Agents.
func (s *ManagementService) AddService(ctx context.Context, req *managementv1.AddServiceRequest) (*managementv1.AddServiceResponse, error) {
	// A node's own token may only add services to that node. RDS and Azure provision a new
	// remote node, which is beyond what a client token is for, so they are refused outright.
	if _, scoped := auth.NodeScope(ctx); scoped {
		nodeID := nodeIDForAddService(req)
		if nodeID == "" {
			return nil, status.Error(codes.PermissionDenied, "This token may only add services to its own node.")
		}
		err := auth.CheckNodeScope(ctx, nodeID)
		if err != nil {
			return nil, err
		}
	}

	pmmAgentID, address := addServiceTarget(req)
	err := s.checkNodeIsEligible(ctx, pmmAgentID, address)
	if err != nil {
		return nil, err
	}

	switch req.Service.(type) {
	case *managementv1.AddServiceRequest_Mysql:
		return s.addMySQL(ctx, req.GetMysql())
	case *managementv1.AddServiceRequest_Mongodb:
		return s.addMongoDB(ctx, req.GetMongodb())
	case *managementv1.AddServiceRequest_Postgresql:
		return s.addPostgreSQL(ctx, req.GetPostgresql())
	case *managementv1.AddServiceRequest_Proxysql:
		return s.addProxySQL(ctx, req.GetProxysql())
	case *managementv1.AddServiceRequest_Haproxy:
		return s.addHAProxy(ctx, req.GetHaproxy())
	case *managementv1.AddServiceRequest_External:
		return s.addExternal(ctx, req.GetExternal())
	case *managementv1.AddServiceRequest_Rds:
		return s.addRDS(ctx, req.GetRds())
	case *managementv1.AddServiceRequest_Valkey:
		return s.addValkey(ctx, req.GetValkey())
	default:
		return nil, status.Error(codes.InvalidArgument, "invalid service type")
	}
}

// ListServices returns a filtered list of Services with some attributes from Agents and Nodes.
func (s *ManagementService) ListServices(ctx context.Context, req *managementv1.ListServicesRequest) (*managementv1.ListServicesResponse, error) { //nolint:gocognit
	filters := models.ServiceFilters{
		NodeID:        req.NodeId,
		ServiceType:   services.ProtoToModelServiceType(req.ServiceType),
		ExternalGroup: req.ExternalGroup,
	}

	// A node's own token only sees its own node's services.
	if scoped, ok := auth.NodeScope(ctx); ok {
		if filters.NodeID != "" && filters.NodeID != scoped {
			return nil, status.Error(codes.PermissionDenied, "This token may only list its own node's services.")
		}
		filters.NodeID = scoped
	}

	metrics, err := s.queryUpMetrics(ctx, false)
	if err != nil {
		return nil, err
	}

	var (
		services []*models.Service
		agents   []*models.Agent
		nodes    []*models.Node
	)

	errTX := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		services, err = models.FindServices(tx.Querier, filters)
		if err != nil {
			return err
		}

		agentFilters := models.AgentFilters{}

		settings, err := models.GetSettings(tx)
		if err != nil {
			return err
		}
		agentFilters.IgnoreNomad = !settings.IsNomadEnabled()

		agents, err = models.FindAgents(tx.Querier, agentFilters)
		if err != nil {
			return err
		}

		nodes, err = models.FindNodes(tx.Querier, models.NodeFilters{})
		if err != nil {
			return err
		}

		return nil
	})

	if errTX != nil {
		return nil, errTX
	}

	// vmagents replay buffered samples oldest-first after a disconnect, so during a fleet-wide
	// reconnect VM can lag behind by many minutes while services are actually fine. For supported
	// services without a fresh sample, fall back to the last sample within staleStatusWindow —
	// gated below on the service's pmm-agent being connected, so a dead client stays UNKNOWN.
	staleMetrics := map[string]int{}
	for _, service := range services {
		_, hasFresh := metrics[service.ServiceID]
		_, isSupported := supportedServices[string(service.ServiceType)]
		if !hasFresh && isSupported {
			staleMetrics, err = s.queryUpMetrics(ctx, true)
			if err != nil {
				return nil, err
			}
			break
		}
	}
	connectedCache := make(map[string]bool)

	nodeMap := make(map[string]string, len(nodes))
	for _, node := range nodes {
		nodeMap[node.NodeID] = node.NodeName
	}

	resultSvc := make([]*managementv1.UniversalService, len(services))
	for i, service := range services {
		var serviceAgents []*models.Agent
		for _, agent := range agents {
			if IsNodeAgent(agent, service) || IsVMAgent(agent, service) || IsServiceAgent(agent, service) {
				serviceAgents = append(serviceAgents, agent)
			}
		}

		svc, err := s.universalService(service, nodeMap[service.NodeID], serviceAgents)
		if err != nil {
			return nil, err
		}

		_, isSupported := supportedServices[string(service.ServiceType)]
		freshUp, hasFresh := metrics[service.ServiceID]
		staleUp, hasStale := staleMetrics[service.ServiceID]
		switch {
		case hasFresh:
			svc.Status = serviceStatusFromUp(freshUp)
		case !isSupported:
			svc.Status = managementv1.UniversalService_STATUS_UNSPECIFIED
		case hasStale && s.hasConnectedPMMAgent(agents, service, connectedCache):
			svc.Status = serviceStatusFromUp(staleUp)
		default:
			svc.Status = managementv1.UniversalService_STATUS_UNKNOWN
		}

		resultSvc[i] = svc
	}

	return &managementv1.ListServicesResponse{Services: resultSvc}, nil
}

// universalService converts a Service and the given Agents to the API representation, leaving the status unspecified.
func (s *ManagementService) universalService(service *models.Service, nodeName string, agents []*models.Agent) (*managementv1.UniversalService, error) {
	labels, err := service.GetCustomLabels()
	if err != nil {
		return nil, err
	}

	svc := &managementv1.UniversalService{
		Address:        pointer.GetString(service.Address),
		Cluster:        service.Cluster,
		CreatedAt:      timestamppb.New(service.CreatedAt),
		CustomLabels:   labels,
		DatabaseName:   service.DatabaseName,
		Environment:    service.Environment,
		ExternalGroup:  service.ExternalGroup,
		NodeId:         service.NodeID,
		NodeName:       nodeName,
		Port:           uint32(pointer.GetUint16(service.Port)),
		ReplicationSet: service.ReplicationSet,
		ServiceId:      service.ServiceID,
		ServiceType:    string(service.ServiceType),
		ServiceName:    service.ServiceName,
		Socket:         pointer.GetString(service.Socket),
		UpdatedAt:      timestamppb.New(service.UpdatedAt),
		Version:        pointer.GetString(service.Version),
	}

	for _, agent := range agents {
		ag, err := s.agentToAPI(agent)
		if err != nil {
			return nil, err
		}
		svc.Agents = append(svc.Agents, ag)
	}

	return svc, nil
}

// queryUpMetrics returns the values of the per-service "up" metrics keyed by service ID.
// With stale=true it returns the most recent sample within staleStatusWindow instead of
// only fresh (non-stale) samples.
func (s *ManagementService) queryUpMetrics(ctx context.Context, stale bool) (map[string]int, error) {
	selectors := make([]string, len(upMetricSelectors))
	for i, sel := range upMetricSelectors {
		if stale {
			sel = fmt.Sprintf("last_over_time(%s[%s])", sel, staleStatusWindow)
		}
		selectors[i] = sel
	}

	result, _, _, err := s.vmClient.Query(ctx, strings.Join(selectors, " or "), time.Now())
	if err != nil {
		return nil, fmt.Errorf("failed to execute an instant VM query: %w", err)
	}

	vector, ok := result.(model.Vector)
	if !ok {
		return nil, fmt.Errorf("unexpected VM query result type %T", result)
	}
	metrics := make(map[string]int, len(vector))
	for _, v := range vector {
		metrics[string(v.Metric[model.LabelName("service_id")])] = int(v.Value)
	}
	return metrics, nil
}

// serviceStatusFromUp converts an "up" metric value to a service status.
func serviceStatusFromUp(up int) managementv1.UniversalService_Status {
	// We assume there can only be values of either 1(UP) or 0(DOWN).
	switch up {
	case 0:
		return managementv1.UniversalService_STATUS_DOWN
	case 1:
		return managementv1.UniversalService_STATUS_UP
	default:
		return managementv1.UniversalService_STATUS_UNKNOWN
	}
}

// hasConnectedPMMAgent reports whether a pmm-agent that runs this service's exporters
// is currently connected. The connectedCache map memoizes registry lookups within one request.
func (s *ManagementService) hasConnectedPMMAgent(agents []*models.Agent, service *models.Service, connectedCache map[string]bool) bool {
	for _, agent := range agents {
		if !IsServiceAgent(agent, service) {
			continue
		}
		pmmAgentID := pointer.GetString(agent.PMMAgentID)
		if pmmAgentID == "" {
			continue
		}
		connected, ok := connectedCache[pmmAgentID]
		if !ok {
			connected = s.r.IsConnected(pmmAgentID)
			connectedCache[pmmAgentID] = connected
		}
		if connected {
			return true
		}
	}
	return false
}

// RemoveService removes a Service along with its Agents.
func (s *ManagementService) RemoveService(ctx context.Context, req *managementv1.RemoveServiceRequest) (*managementv1.RemoveServiceResponse, error) { //nolint:gocognit
	err := s.validateRequest(req)
	if err != nil {
		return nil, err
	}
	pmmAgentIDs := make(map[string]struct{})
	var reloadPrometheusConfig bool

	errTX := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var service *models.Service
		var err error

		if LooksLikeID(req.ServiceId) {
			service, err = models.FindServiceByID(tx.Querier, req.ServiceId)
		} else {
			// if it's not a service ID, it is a service name then
			service, err = models.FindServiceByName(tx.Querier, req.ServiceId)
		}
		if err != nil {
			return err
		}

		err = auth.CheckNodeScope(ctx, service.NodeID)
		if err != nil {
			return err
		}

		if req.ServiceType != inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED {
			err := s.checkServiceType(service, req.ServiceType)
			if err != nil {
				return err
			}
		}

		// Locked before its Agents, in the order that changing a Service and its Agents locks them, so they cannot deadlock.
		_, err = models.FindServiceByIDForUpdate(tx.Querier, service.ServiceID)
		if err != nil {
			return err
		}

		agents, err := models.FindAgents(tx.Querier, models.AgentFilters{ServiceID: service.ServiceID})
		if err != nil {
			return err
		}
		for _, agent := range agents {
			_, err := models.RemoveAgent(tx.Querier, agent.AgentID, models.RemoveRestrict)
			if err != nil {
				return err
			}
			if agent.PMMAgentID != nil {
				pmmAgentIDs[pointer.GetString(agent.PMMAgentID)] = struct{}{}
			} else {
				reloadPrometheusConfig = true
			}
		}

		err = models.RemoveService(tx.Querier, service.ServiceID, models.RemoveCascade)
		if err != nil {
			return err
		}

		node, err := models.FindNodeByID(s.db.Querier, service.NodeID)
		if err != nil {
			return err
		}

		// For RDS and Azure we also want to remove the node.
		if node.NodeType == models.RemoteRDSNodeType || node.NodeType == models.RemoteAzureDatabaseNodeType {
			agents, err = models.FindAgents(tx.Querier, models.AgentFilters{NodeID: node.NodeID})
			if err != nil {
				return err
			}
			for _, a := range agents {
				_, err := models.RemoveAgent(s.db.Querier, a.AgentID, models.RemoveRestrict)
				if err != nil {
					return err
				}
				if a.PMMAgentID != nil {
					pmmAgentIDs[pointer.GetString(a.PMMAgentID)] = struct{}{}
				}
			}

			if len(pmmAgentIDs) <= 1 {
				err = models.RemoveNode(tx.Querier, node.NodeID, models.RemoveCascade)
				if err != nil {
					return err
				}
			}
		}

		return nil
	})

	if errTX != nil {
		return nil, errTX
	}

	for agentID := range pmmAgentIDs {
		s.state.RequestStateUpdate(ctx, agentID)
	}
	if reloadPrometheusConfig {
		// It's required to regenerate victoriametrics config file for the agents which aren't run by pmm-agent.
		s.vmdb.RequestConfigurationUpdate()
	}
	return &managementv1.RemoveServiceResponse{}, nil
}

func (s *ManagementService) checkServiceType(service *models.Service, serviceType inventoryv1.ServiceType) error {
	if expected, ok := services.ServiceTypes[serviceType]; ok && expected == service.ServiceType {
		return nil
	}
	return status.Error(codes.InvalidArgument, "wrong service type")
}

func (s *ManagementService) validateRequest(request *managementv1.RemoveServiceRequest) error {
	if request.ServiceId == "" {
		return status.Error(codes.InvalidArgument, "service_id or service_name expected")
	}
	return nil
}

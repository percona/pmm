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

// Package realtimeanalytics provides service for managing Real-Time Analytics.
package realtimeanalytics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/utils/logger"
)

// Service provides API for managing Real-Time Analytics.
type Service struct {
	rtav1.UnimplementedRealtimeAnalyticsServiceServer
	rtav1.UnimplementedCollectorServiceServer

	db           *reform.DB
	registry     agentsRegistry
	stateUpdater agentsStateUpdater
	store        *Store
}

// NewService creates a new Real-Time Analytics service.
func NewService(db *reform.DB, registry agentsRegistry, stateUpdater agentsStateUpdater, store *Store) *Service {
	return &Service{
		db:           db,
		registry:     registry,
		stateUpdater: stateUpdater,
		store:        store,
	}
}

// ListServices returns a list of Services that support Real-Time Analytics filtered by type (gRPC handler).
func (s *Service) ListServices(ctx context.Context, req *rtav1.ListServicesRequest) (*rtav1.ListServicesResponse, error) {
	var serviceList []*models.Service

	dbWithCtx := s.db.WithContext(ctx)

	access, err := newAccessFilter(ctx)
	if err != nil {
		return nil, err
	}

	requestedFilterModelServiceType := services.ProtoToModelServiceType(req.GetServiceType())
	if requestedFilterModelServiceType != nil {
		// Request is filtered by service type - validate that the service type
		// is supported for RTA and apply the filter.
		_, err := getRTAAgentTypeForServiceType(*requestedFilterModelServiceType)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument,
				"Service type %s does not support Real-Time Analytics", *requestedFilterModelServiceType)
		}

		// Lookup for services of the requested type.
		serviceList, err = models.FindServices(dbWithCtx, models.ServiceFilters{
			ServiceType: requestedFilterModelServiceType,
		})
		if err != nil {
			return nil, err
		}
	} else {
		// No service type filter specified - return all services that support RTA.
		for _, modelServiceType := range services.ServiceTypes {
			_, err := getRTAAgentTypeForServiceType(modelServiceType)
			if err != nil {
				// Service type is not supported for RTA - skip it.
				continue
			}

			tmpServiceList, err := models.FindServices(dbWithCtx, models.ServiceFilters{
				ServiceType: &modelServiceType,
			})
			if err != nil {
				return nil, err
			}

			serviceList = append(serviceList, tmpServiceList...)
		}
	}

	res := &rtav1.ListServicesResponse{}

	for _, svc := range serviceList {
		// models.FindPMMAgentsForService is expensive operation (3 queries to DB).
		// In the systems with big services number(1k for example) the whole list processing
		// becomes time-consuming.
		// We need to check context cancellation before calling it to avoid unnecessary
		// work and load on DB if the request is already canceled.
		select {
		case <-ctx.Done():
			return nil, status.Error(codes.Canceled, "request canceled")
		default:
		}

		offered, err := access.offers(dbWithCtx, svc)
		if err != nil {
			return nil, err
		}
		if !offered {
			continue
		}

		// Check that service has pmm-agent with version supporting RTA.
		pmmAgents, err := models.FindPMMAgentsForService(dbWithCtx, svc.ServiceID)
		if err != nil {
			return nil, fmt.Errorf("failed to find pmm-agent for service with ID %s: %w", svc.ServiceID, err)
		}

		if len(pmmAgents) == 0 {
			continue // skip services without pmm-agent
		}

		// PMM Agent that is linked to the requested service may be outdated and doesn't support RTA.
		// In this case we cannot start RTA session for this service and should return an error.
		if !models.IsRTASupported(pointer.GetString(pmmAgents[0].Version), svc.ServiceType) {
			continue // skip services with unsupported pmm-agent version
		}

		// Convert service to API format to be returned in the response.
		apiSvc, svcErr := services.ToAPIService(svc)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to convert service with ID %s to API format: %w", svc.ServiceID, svcErr)
		}

		switch apiSvc := apiSvc.(type) {
		case *inventoryv1.MongoDBService:
			res.Mongodb = append(res.Mongodb, apiSvc)
		case *inventoryv1.MySQLService:
			res.Mysql = append(res.Mysql, apiSvc)
		case *inventoryv1.PostgreSQLService:
			res.Postgresql = append(res.Postgresql, apiSvc)
		// Add other service types once RTA is supported for them
		default:
			return nil, fmt.Errorf("unhandled inventory Service type %T", apiSvc)
		}
	}

	slices.SortStableFunc(res.Mongodb, func(a, b *inventoryv1.MongoDBService) int {
		return strings.Compare(a.ServiceName, b.ServiceName)
	})

	slices.SortStableFunc(res.Mysql, func(a, b *inventoryv1.MySQLService) int {
		return strings.Compare(a.ServiceName, b.ServiceName)
	})

	slices.SortStableFunc(res.Postgresql, func(a, b *inventoryv1.PostgreSQLService) int {
		return strings.Compare(a.ServiceName, b.ServiceName)
	})

	return res, nil
}

// ListSessions returns the list of currently running Real-Time Analytics Sessions (gRPC handler).
func (s *Service) ListSessions(ctx context.Context, req *rtav1.ListSessionsRequest) (*rtav1.ListSessionsResponse, error) {
	response := &rtav1.ListSessionsResponse{
		Sessions: []*rtav1.Session{},
	}

	dbWithCtx := s.db.WithContext(ctx)

	access, err := newAccessFilter(ctx)
	if err != nil {
		return nil, err
	}

	for _, at := range models.GetRTAAgentTypes() {
		// Fetch all RTA agents of this type
		agents, err := models.FindAgents(dbWithCtx, models.AgentFilters{
			AgentType: &at,
			Disabled:  new(false), // fetch enabled only
		})
		if err != nil {
			return nil, err
		}

		for _, agent := range agents {
			// Skip agents not linked to a service
			if agent.ServiceID == nil {
				continue
			}

			// At scale (when there are many RTA agents for many services and types of services)
			// processing the whole list of agents can be time-consuming,
			// especially considering that for each agent we need to query DB.
			// We need to check context cancellation before calling it to avoid unnecessary
			// work and load on DB if the request is already canceled.
			select {
			case <-ctx.Done():
				return nil, status.Error(codes.Canceled, "request canceled")
			default:
			}

			service, err := models.FindServiceByID(dbWithCtx, *agent.ServiceID)
			if err != nil {
				return nil, err
			}

			listed, err := access.listsSession(dbWithCtx, service, req.ClusterName)
			if err != nil {
				return nil, err
			}
			if !listed {
				continue
			}

			session := s.convertAgentToSession(agent, service)
			err = markUnsupported(dbWithCtx, session, agent, service)
			if err != nil {
				return nil, err
			}

			response.Sessions = append(response.Sessions, session)
		}
	}

	slices.SortStableFunc(response.Sessions, func(a, b *rtav1.Session) int {
		return strings.Compare(a.ServiceName, b.ServiceName)
	})

	return response, nil
}

// markUnsupported marks the session as failed when its pmm-agent has no collector for the service type: an RTA agent
// added through the inventory API before its pmm-agent reported a version can sit on one, which never reports a status.
func markUnsupported(q *reform.Querier, session *rtav1.Session, agent *models.Agent, service *models.Service) error {
	if agent.PMMAgentID == nil {
		return nil
	}

	pmmAgent, err := models.FindAgentByID(q, *agent.PMMAgentID)
	if err != nil {
		return err
	}

	pmmAgentVersion := pointer.GetString(pmmAgent.Version)
	if pmmAgentVersion != "" && !models.IsRTASupported(pmmAgentVersion, service.ServiceType) {
		session.Status = rtav1.SessionStatus_SESSION_STATUS_ERROR
		session.StatusMessage = models.RTANotSupportedMessage(service.ServiceName, service.ServiceID, pmmAgentVersion, service.ServiceType)
	}

	return nil
}

// StartSession starts Real-Time Analytics Session for a specified service (gRPC handler).
func (s *Service) StartSession(ctx context.Context, req *rtav1.StartSessionRequest) (*rtav1.StartSessionResponse, error) {
	var (
		service  *models.Service
		rtaAgent *models.Agent
		// Contains pmm-agent IDs to be updated after the change with RTA agents.
		pmmAgentIDsToUpdate []string
	)

	// Before the transaction, as the registry can read the database on a connection of its own.
	connected, err := s.connectedPMMAgents(ctx, req.ServiceId)
	if err != nil {
		return nil, err
	}

	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// Concurrent starts for the Service wait for each other, so only one creates an Agent.
		err := models.LockRTASessions(tx.Querier, req.ServiceId)
		if err != nil {
			return err
		}

		service, err = models.FindServiceByID(tx.Querier, req.ServiceId)
		if err != nil {
			return err
		}

		rtaAgentType, err := getRTAAgentTypeForService(service)
		if err != nil {
			return err
		}

		existingRTAAgents, err := models.FindAgents(tx.Querier, models.AgentFilters{
			ServiceID: req.ServiceId,
			AgentType: &rtaAgentType,
		})
		if err != nil {
			return status.Errorf(codes.Internal, "Failed to find Real-Time Analytics agents for service %s: %v", req.ServiceId, err)
		}

		if len(existingRTAAgents) != 0 {
			rtaAgent, pmmAgentIDsToUpdate, err = keepOneRTAAgent(tx.Querier, service, existingRTAAgents, connected)
			return err
		}

		rtaAgent, err = createRTAAgent(tx.Querier, service, rtaAgentType)
		if err != nil {
			return err
		}

		pmmAgentIDsToUpdate = []string{*rtaAgent.PMMAgentID}
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, pmmAgentID := range pmmAgentIDsToUpdate {
		// Request state update to pmm-agent
		s.stateUpdater.RequestStateUpdate(ctx, pmmAgentID)
	}

	return &rtav1.StartSessionResponse{Session: s.convertAgentToSession(rtaAgent, service)}, nil
}

// connectedPMMAgents returns the IDs of the connected pmm-agents of the service's RTA agents, or nil when there is no choice between several.
func (s *Service) connectedPMMAgents(ctx context.Context, serviceID string) ([]string, error) {
	agents, err := models.FindAgents(s.db.WithContext(ctx), models.AgentFilters{ServiceID: serviceID})
	if err != nil {
		return nil, err
	}

	agents = slices.DeleteFunc(agents, func(agent *models.Agent) bool {
		return !slices.Contains(models.GetRTAAgentTypes(), agent.AgentType)
	})
	if len(agents) < 2 { //nolint:mnd
		return nil, nil
	}

	var connected []string
	for _, agent := range agents {
		if s.registry.IsConnected(pointer.GetString(agent.PMMAgentID)) {
			connected = append(connected, *agent.PMMAgentID)
		}
	}

	return connected, nil
}

// keepOneRTAAgent enables the best of the service's RTA agents, disables the others, and returns it with the IDs of the pmm-agents to update.
func keepOneRTAAgent(
	q *reform.Querier, service *models.Service, rtaAgents []*models.Agent, connectedPMMAgentIDs []string,
) (*models.Agent, []string, error) {
	rank := func(agent *models.Agent) int {
		return rtaAgentRank(agent, slices.Contains(connectedPMMAgentIDs, pointer.GetString(agent.PMMAgentID)))
	}
	kept := slices.MinFunc(rtaAgents, func(a, b *models.Agent) int {
		return cmp.Compare(rank(a), rank(b))
	})

	enabledOn, err := enableRTAAgent(q, service, kept)
	if err != nil {
		return nil, nil, err
	}

	pmmAgentIDs, err := disableRTAAgents(q, slices.DeleteFunc(rtaAgents, func(agent *models.Agent) bool {
		return agent.Disabled || agent.AgentID == kept.AgentID
	}))
	if err != nil {
		return nil, nil, err
	}

	if enabledOn != "" && !slices.Contains(pmmAgentIDs, enabledOn) {
		pmmAgentIDs = append(pmmAgentIDs, enabledOn)
	}

	return kept, pmmAgentIDs, nil
}

// rtaAgentRank orders the RTA agents of a service by which one a session should use, the lowest first.
func rtaAgentRank(agent *models.Agent, connected bool) int {
	var rank int

	switch {
	case agent.Disabled:
		rank = 2
	case agent.Status != inventoryv1.AgentStatus_AGENT_STATUS_RUNNING.String():
		rank = 1
	}

	// The status of an agent stays as it was when its pmm-agent disconnects, so any agent on a connected one goes first.
	if !connected {
		rank += 3
	}

	return rank
}

// enableRTAAgent enables the existing RTA agent and returns the ID of the pmm-agent to update, or "" if it was enabled.
func enableRTAAgent(q *reform.Querier, service *models.Service, rtaAgent *models.Agent) (string, error) {
	// An inventory-created agent may sit on a pmm-agent too old for RTA on this service type.
	pmmAgent, err := models.FindAgentByID(q, pointer.GetString(rtaAgent.PMMAgentID))
	if err != nil {
		return "", err
	}
	if !models.IsRTASupported(pointer.GetString(pmmAgent.Version), service.ServiceType) {
		return "", models.RTANotSupportedError(service.ServiceName, service.ServiceID, pointer.GetString(pmmAgent.Version), service.ServiceType)
	}

	if !rtaAgent.Disabled {
		return "", nil
	}

	rtaAgent.Disabled = false
	// Need to update CreatedAt to reflect the new session start time.
	rtaAgent.CreatedAt = time.Now()

	// Only the columns of the session, so that the credentials a concurrent change of the Service set stay.
	err = q.UpdateColumns(rtaAgent, "disabled", "created_at", "updated_at")
	if err != nil {
		return "", status.Errorf(codes.Internal, "Failed to update Real-Time Analytics agent %s: %v", rtaAgent.AgentID, err)
	}

	return *rtaAgent.PMMAgentID, nil
}

// disableRTAAgents disables the RTA agents and returns the IDs of the pmm-agents to update.
func disableRTAAgents(q *reform.Querier, rtaAgents []*models.Agent) ([]string, error) {
	var pmmAgentIDs []string

	for _, rtaAgent := range rtaAgents {
		rtaAgent.Disabled = true

		// Only the columns of the session, which BeforeUpdate sets the status of, so a concurrent change of the agent stays.
		err := q.UpdateColumns(rtaAgent, "disabled", "status", "updated_at")
		if err != nil {
			return nil, status.Errorf(codes.Internal, "Failed to update Real-Time Analytics agent %s: %v", rtaAgent.AgentID, err)
		}

		if !slices.Contains(pmmAgentIDs, *rtaAgent.PMMAgentID) {
			pmmAgentIDs = append(pmmAgentIDs, *rtaAgent.PMMAgentID)
		}
	}

	return pmmAgentIDs, nil
}

// errNoCredentialsAgent means that the service has no exporter or QAN agent on a pmm-agent.
var errNoCredentialsAgent = errors.New("no exporter or QAN agent")

// findCredentialsAgent returns the exporter or QAN agent of the service whose credentials and pmm-agent RTA uses.
func findCredentialsAgent(q *reform.Querier, service *models.Service) (*models.Agent, error) {
	var agentTypes []models.AgentType

	switch service.ServiceType {
	case models.MongoDBServiceType:
		agentTypes = []models.AgentType{
			models.MongoDBExporterType,
			models.QANMongoDBProfilerAgentType,
			models.QANMongoDBMongologAgentType,
		}
	case models.MySQLServiceType:
		agentTypes = []models.AgentType{
			models.MySQLdExporterType,
			models.QANMySQLPerfSchemaAgentType,
			models.QANMySQLSlowlogAgentType,
		}
	case models.PostgreSQLServiceType:
		agentTypes = []models.AgentType{
			models.PostgresExporterType,
			models.QANPostgreSQLPgStatementsAgentType,
			models.QANPostgreSQLPgStatMonitorAgentType,
		}
		// Add other service types once RTA is supported for them
	default:
		return nil, status.Errorf(codes.InvalidArgument,
			"Service %s of type %s does not support Real-Time Analytics",
			service.ServiceID, service.ServiceType)
	}

	for _, agentType := range agentTypes {
		agents, err := models.FindAgents(q, models.AgentFilters{
			ServiceID: service.ServiceID,
			AgentType: &agentType,
		})
		if err != nil {
			return nil, err
		}

		if len(agents) != 0 && agents[0].PMMAgentID != nil {
			return agents[0], nil
		}
	}

	return nil, errNoCredentialsAgent
}

// createRTAAgent creates the RTA agent of the service with the credentials and pmm-agent of its other agents.
func createRTAAgent(q *reform.Querier, service *models.Service, rtaAgentType models.AgentType) (*models.Agent, error) {
	existingAgent, err := findCredentialsAgent(q, service)
	if errors.Is(err, errNoCredentialsAgent) {
		return nil, status.Errorf(codes.FailedPrecondition,
			"Service %s of type %s doesn't have agents to retrieve credentials and pmm-agent ID",
			service.ServiceID, service.ServiceType)
	}
	if err != nil {
		return nil, err
	}

	pmmAgent, err := models.FindAgentByID(q, *existingAgent.PMMAgentID)
	if err != nil {
		return nil, err
	}

	// PMM Agent that is linked to the requested service may be outdated and doesn't support RTA.
	// In this case we cannot start RTA session for this service and should return an error.
	if !models.IsRTASupported(pointer.GetString(pmmAgent.Version), service.ServiceType) {
		return nil, models.RTANotSupportedError(service.ServiceName, service.ServiceID, pointer.GetString(pmmAgent.Version), service.ServiceType)
	}

	rtaAgent, err := models.CreateAgent(q, rtaAgentType, &models.CreateAgentParams{
		PMMAgentID:        pmmAgent.AgentID,
		ServiceID:         service.ServiceID,
		Username:          existingAgent.Username.Reveal(),
		Password:          existingAgent.Password.Reveal(),
		TLS:               existingAgent.TLS,
		TLSSkipVerify:     existingAgent.TLSSkipVerify,
		MongoDBOptions:    existingAgent.MongoDBOptions,
		MySQLOptions:      existingAgent.MySQLOptions,
		PostgreSQLOptions: existingAgent.PostgreSQLOptions,
		ValkeyOptions:     existingAgent.ValkeyOptions,
		LogLevel:          services.SpecifyLogLevel(inventoryv1.LogLevel_LOG_LEVEL_UNSPECIFIED, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		Disabled:          false,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to create Real-Time Analytics agent for service %s: %v", service.ServiceID, err)
	}

	return rtaAgent, nil
}

// StopSession stops Real-Time Analytics Session for a specified service (gRPC handler).
func (s *Service) StopSession(ctx context.Context, req *rtav1.StopSessionRequest) (*rtav1.StopSessionResponse, error) {
	// Contains pmm-agent IDs to be updated after the change with RTA agents.
	var pmmAgentIDsToUpdate []string

	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// Waits for a concurrent start for the Service, so the Agent it creates is stopped too.
		err := models.LockRTASessions(tx.Querier, req.ServiceId)
		if err != nil {
			return err
		}

		service, err := models.FindServiceByID(tx.Querier, req.ServiceId)
		if err != nil {
			return err
		}

		// Check that service type supports RTA
		agentType, err := getRTAAgentTypeForServiceType(service.ServiceType)
		if err != nil {
			return status.Errorf(codes.InvalidArgument,
				"Service %s of type %s does not support Real-Time Analytics",
				req.ServiceId, service.ServiceType)
		}

		// Find existing RTA agents for this service
		existingRTAAgents, err := models.FindAgents(tx.Querier, models.AgentFilters{
			ServiceID: req.ServiceId,
			AgentType: &agentType,
			Disabled:  new(false), // fetch enabled only
		})
		if err != nil {
			return status.Errorf(codes.Internal, "Failed to find Real-Time Analytics agents for service %s: %v", req.ServiceId, err)
		}

		pmmAgentIDsToUpdate, err = disableRTAAgents(tx.Querier, existingRTAAgents)
		return err
	})
	if err != nil {
		return nil, err
	}

	for _, pmmAgentID := range pmmAgentIDsToUpdate {
		// Request state update to pmm-agent
		s.stateUpdater.RequestStateUpdate(ctx, pmmAgentID)
	}

	if len(pmmAgentIDsToUpdate) != 0 {
		// Clear query data from store
		s.store.Clear(req.ServiceId)
	}

	return &rtav1.StopSessionResponse{}, nil
}

// SearchQueries returns the list of currently running Database Queries for specified services. (gRPC handler).
func (s *Service) SearchQueries(ctx context.Context, req *rtav1.SearchQueriesRequest) (*rtav1.SearchQueriesResponse, error) {
	access, err := newAccessFilter(ctx)
	if err != nil {
		return nil, err
	}

	// A removed service is skipped, so it does not stop the view of the others; the store may still hold its queries.
	dbWithCtx := s.db.WithContext(ctx)
	existingServices, err := models.FindServicesByIDs(dbWithCtx, req.ServiceIds)
	if err != nil {
		return nil, err
	}

	headers := metadata.Pairs("Cache-Control", "no-store")

	err = grpc.SetHeader(ctx, headers)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to set response headers: %v", err)
	}

	resp := &rtav1.SearchQueriesResponse{
		Queries: []*rtav1.QueryData{},
	}

	for _, serviceID := range req.ServiceIds {
		service := existingServices[serviceID]
		if service == nil {
			continue
		}

		visible, err := access.allows(dbWithCtx, service)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}

		stopped, err := collectionStopped(dbWithCtx, service)
		if err != nil {
			return nil, err
		}
		if stopped {
			continue
		}

		// Queries for a particular service requested
		resp.Queries = append(resp.Queries, s.store.Get(serviceID)...)
	}

	// Sort queries by query_execution_duration in descending order.
	slices.SortStableFunc(resp.Queries, func(a, b *rtav1.QueryData) int {
		var aD, bD int64
		if a.QueryExecutionDuration != nil {
			aD = a.QueryExecutionDuration.AsDuration().Nanoseconds()
		}

		if b.QueryExecutionDuration != nil {
			bD = b.QueryExecutionDuration.AsDuration().Nanoseconds()
		}

		if aD < bD {
			return 1
		} else if aD > bD {
			return -1
		}

		return 0
	})

	// Apply limit if specified to final list of queries after filtering by service and sorting.
	if req.Limit > 0 && int64(len(resp.Queries)) > req.Limit {
		resp.Queries = resp.Queries[:req.Limit]
	}

	return resp, nil
}

// Collect handles incoming streaming RTA query data from agents (gRPC handler).
func (s *Service) Collect(stream grpc.ClientStreamingServer[rtav1.CollectRequest, rtav1.CollectResponse]) error {
	streamCtx := stream.Context()
	l := logger.Get(streamCtx)

	agentMD, err := agentv1.ReceiveAgentConnectMetadata(stream)
	if err != nil {
		l.Warnf("Disconnecting client: authentication failed: %v", err)
		return status.Error(codes.Unauthenticated, "Failed to receive agent metadata")
	}

	// Validate that the pmm-agent exists
	agent, err := models.FindAgentByID(s.db.Querier, agentMD.ID)
	if err != nil {
		l.Warnf("Disconnecting client: agent validation failed: %v", err)
		return status.Error(codes.InvalidArgument, "Invalid Agent ID: "+agentMD.ID)
	}

	if agent.AgentType != models.PMMAgentType {
		return status.Errorf(codes.InvalidArgument, "Agent with ID %s is not a pmm-agent", agentMD.ID)
	}

	for {
		// Check if context is canceled before receiving
		select {
		case <-streamCtx.Done():
			return status.Error(codes.Canceled, "client disconnected")
		default:
		}

		msg, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				// client has closed it's side of stream.
				// just exit the loop and close our side.
				l.Info("Client closed the stream, closing our side.")
				return stream.SendAndClose(&rtav1.CollectResponse{})
			}

			return err // stream error
		}

		if l.Logger.IsLevelEnabled(logrus.DebugLevel) {
			// do not use default compact representation for large/complex messages
			if size := proto.Size(msg); size < 100 { //nolint:mnd
				l.Debugf("Received message (%d bytes): %s.", size, logger.RedactMessage(msg))
			} else {
				l.Debugf("Received message (%d bytes):\n%s\n", proto.Size(msg), prototext.Format(logger.RedactMessage(msg)))
			}
		}

		if len(msg.Queries) == 0 || msg.Queries[0].ServiceId == "" {
			continue
		}

		// Store received queries into the in-memory storage.
		// All queries in the message belong to the same service.
		s.store.Set(msg.Queries[0].ServiceId, msg.Queries)
	}
}

// Helpers.

func convertAgentStatusToSessionStatus(status inventoryv1.AgentStatus) rtav1.SessionStatus {
	switch status {
	case inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
		inventoryv1.AgentStatus_AGENT_STATUS_RUNNING:
		return rtav1.SessionStatus_SESSION_STATUS_RUNNING
	case inventoryv1.AgentStatus_AGENT_STATUS_DONE,
		inventoryv1.AgentStatus_AGENT_STATUS_STOPPING:
		return rtav1.SessionStatus_SESSION_STATUS_DOWN
	case inventoryv1.AgentStatus_AGENT_STATUS_INITIALIZATION_ERROR,
		inventoryv1.AgentStatus_AGENT_STATUS_WAITING:
		return rtav1.SessionStatus_SESSION_STATUS_ERROR
	default:
		return rtav1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	}
}

func (s *Service) convertAgentToSession(agent *models.Agent, service *models.Service) *rtav1.Session {
	var sessionStatus rtav1.SessionStatus
	if agent.PMMAgentID == nil || !s.registry.IsConnected(*agent.PMMAgentID) {
		sessionStatus = rtav1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	} else {
		sessionStatus = convertAgentStatusToSessionStatus(inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]))
	}

	// The interval is only persisted when a request carried one; nil means the collector's default.
	var collectInterval *durationpb.Duration
	if agent.RTAOptions.CollectInterval != nil {
		collectInterval = durationpb.New(*agent.RTAOptions.CollectInterval)
	}

	// A disconnected or stopped agent's last status message would be stale.
	var statusMessage string
	if sessionStatus == rtav1.SessionStatus_SESSION_STATUS_RUNNING || sessionStatus == rtav1.SessionStatus_SESSION_STATUS_ERROR {
		statusMessage = pointer.GetString(agent.StatusMessage)
	}

	return &rtav1.Session{
		ServiceId:       service.ServiceID,
		ServiceName:     service.ServiceName,
		ServiceType:     getProtoServiceType(service.ServiceType),
		ClusterName:     service.Cluster,
		StartTime:       timestamppb.New(agent.CreatedAt),
		CollectInterval: collectInterval,
		Status:          sessionStatus,
		StatusMessage:   statusMessage,
	}
}

// collectionStopped reports whether the RTA agents of the service stopped collecting, so that the queries of their last
// collection, which stay in the store until they expire, no longer run.
func collectionStopped(q *reform.Querier, service *models.Service) (bool, error) {
	agents, err := models.FindAgents(q, models.AgentFilters{ServiceID: service.ServiceID})
	if status.Code(err) == codes.NotFound {
		// Removed since it was looked up, as a removed Service is skipped.
		return true, nil
	}
	if err != nil {
		return false, err
	}

	agents = slices.DeleteFunc(agents, func(agent *models.Agent) bool {
		return !slices.Contains(models.GetRTAAgentTypes(), agent.AgentType)
	})
	for _, agent := range agents {
		if agent.Disabled {
			continue
		}

		switch inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]) {
		case inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
			inventoryv1.AgentStatus_AGENT_STATUS_INITIALIZATION_ERROR,
			inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
			inventoryv1.AgentStatus_AGENT_STATUS_DONE:
		default:
			return false, nil
		}
	}

	return len(agents) != 0, nil
}

func getProtoServiceType(serviceType models.ServiceType) inventoryv1.ServiceType {
	switch serviceType {
	case models.MongoDBServiceType:
		return inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE
	case models.MySQLServiceType:
		return inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE
	case models.PostgreSQLServiceType:
		return inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE
	default:
		return inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED
	}
}

// getRTAAgentTypeForService returns the RTA agent type for the service, or InvalidArgument when RTA cannot run for it.
func getRTAAgentTypeForService(service *models.Service) (models.AgentType, error) {
	// PMM Server's own database holds PMM's sessions and queries, not the user's.
	if service.ServiceName == models.PMMServerPostgreSQLServiceName {
		return "", status.Errorf(codes.InvalidArgument,
			"Service %s is PMM Server's own database. Real-Time Analytics isn't available for it.", service.ServiceID)
	}

	agentType, err := getRTAAgentTypeForServiceType(service.ServiceType)
	if err != nil {
		return "", status.Errorf(codes.InvalidArgument,
			"Service %s of type %s does not support Real-Time Analytics", service.ServiceID, service.ServiceType)
	}

	return agentType, nil
}

func getRTAAgentTypeForServiceType(serviceType models.ServiceType) (models.AgentType, error) {
	switch serviceType {
	case models.MongoDBServiceType:
		return models.RTAMongoDBAgentType, nil
	case models.MySQLServiceType:
		return models.RTAMySQLAgentType, nil
	case models.PostgreSQLServiceType:
		return models.RTAPostgreSQLAgentType, nil
	default:
		return "", fmt.Errorf("service of type %s does not support Real-Time Analytics", serviceType)
	}
}

// check interfaces.
var (
	_ rtav1.RealtimeAnalyticsServiceServer = (*Service)(nil)
	_ rtav1.CollectorServiceServer         = (*Service)(nil)
)

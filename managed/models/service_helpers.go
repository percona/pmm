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

package models

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
)

// ErrInvalidServiceType is returned when unsupported service type is provided.
var ErrInvalidServiceType = errors.New("provided service type not defined")

func checkServiceUniqueID(q *reform.Querier, id string) error {
	if id == "" {
		panic("empty Service ID")
	}

	row := &Service{ServiceID: id}
	err := q.Reload(row)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil
		}
		return err
	}

	return status.Errorf(codes.AlreadyExists, "Service with ID %q already exists.", id)
}

func checkServiceUniqueName(q *reform.Querier, name string) error {
	_, err := q.FindOneFrom(ServiceTable, "service_name", name)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil
		}
		return err
	}

	return status.Errorf(codes.AlreadyExists, "Service with name %q already exists.", name)
}

func validateDBConnectionOptions(socket, host *string, port *uint16) error {
	if host == nil && socket == nil {
		return status.Error(codes.InvalidArgument, "Neither socket nor address passed.")
	}

	if host != nil {
		if socket != nil {
			return status.Error(codes.InvalidArgument, "Socket and address cannot be specified together.")
		}

		if port == nil {
			return status.Errorf(codes.InvalidArgument, "Port is expected to be passed along with the host address.")
		}
	}

	if socket != nil && port != nil {
		return status.Error(codes.InvalidArgument, "Socket and port cannot be specified together.")
	}
	return nil
}

// ServiceFilters represents filters for services list.
type ServiceFilters struct {
	// Return only Services runs on that Node.
	NodeID string
	// Return only Services with provided type.
	ServiceType *ServiceType
	// Return only Services with given external group.
	ExternalGroup string
	// Return only Services in the given cluster
	Cluster string
}

// FindServices returns Services by filters.
func FindServices(q *reform.Querier, filters ServiceFilters) ([]*Service, error) {
	var conditions []string
	var args []any
	idx := 1
	if filters.NodeID != "" {
		conditions = append(conditions, "node_id = "+q.Placeholder(idx))
		args = append(args, filters.NodeID)
		idx++
	}
	if filters.ExternalGroup != "" {
		conditions = append(conditions, "external_group = "+q.Placeholder(idx))
		args = append(args, filters.ExternalGroup)
		idx++
	}
	if filters.ServiceType != nil {
		conditions = append(conditions, "service_type = "+q.Placeholder(idx))
		args = append(args, filters.ServiceType)
		idx++
	}
	if filters.Cluster != "" {
		conditions = append(conditions, "cluster = "+q.Placeholder(idx))
		args = append(args, filters.Cluster)
	}
	var whereClause string
	if len(conditions) != 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}
	structs, err := q.SelectAllFrom(ServiceTable, whereClause+" ORDER BY service_id", args...)
	if err != nil {
		return nil, err
	}

	services := make([]*Service, len(structs))
	for i, s := range structs {
		services[i] = s.(*Service) //nolint:forcetypeassert
	}

	return services, nil
}

// FindActiveServiceTypes returns all active Service Types.
func FindActiveServiceTypes(q *reform.Querier) ([]ServiceType, error) {
	query := "SELECT DISTINCT service_type FROM " + ServiceTable.s.SQLName
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}

	defer func() {
		rowsErr := rows.Close()
		if rowsErr != nil {
			logrus.Debug(rowsErr)
		}
	}()

	var res []ServiceType
	for rows.Next() {
		var serviceType ServiceType
		err = rows.Scan(&serviceType)
		if err != nil {
			return nil, err
		}

		res = append(res, serviceType)
	}

	return res, nil
}

// FindActiveUserServiceTypes returns all active Service Types, excluding pmm-server-postgresql service.
func FindActiveUserServiceTypes(q *reform.Querier) ([]ServiceType, error) {
	query := fmt.Sprintf(`SELECT DISTINCT service_type FROM %s WHERE service_name != $1`, ServiceTable.s.SQLName)
	rows, err := q.Query(query, PMMServerPostgreSQLServiceName)
	if err != nil {
		return nil, err
	}

	defer func() {
		rowsErr := rows.Close()
		if rowsErr != nil {
			logrus.Debug(rowsErr)
		}
	}()

	var res []ServiceType
	for rows.Next() {
		var serviceType ServiceType
		err = rows.Scan(&serviceType)
		if err != nil {
			return nil, err
		}

		res = append(res, serviceType)
	}

	return res, nil
}

// FindServiceByID searches Service by ID.
func FindServiceByID(q *reform.Querier, id string) (*Service, error) {
	if id == "" {
		return nil, status.Error(codes.InvalidArgument, "Empty Service ID.")
	}

	row := &Service{ServiceID: id}
	err := q.Reload(row)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "Service with ID %q not found.", id)
		}
		return nil, err
	}

	return row, nil
}

// FindServiceByIDForUpdate searches Service by ID and locks its row until the end of the transaction.
func FindServiceByIDForUpdate(q *reform.Querier, id string) (*Service, error) {
	if id == "" {
		return nil, status.Error(codes.InvalidArgument, "Empty Service ID.")
	}

	row, err := q.SelectOneFrom(ServiceTable, "WHERE service_id = $1 FOR UPDATE", id)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "Service with ID %s not found.", id)
		}
		return nil, err
	}

	return row.(*Service), nil //nolint:forcetypeassert
}

// FindServicesByIDs finds Services by IDs.
func FindServicesByIDs(q *reform.Querier, ids []string) (map[string]*Service, error) {
	if len(ids) == 0 {
		return make(map[string]*Service), nil
	}

	p := strings.Join(q.Placeholders(1, len(ids)), ", ")
	tail := fmt.Sprintf("WHERE service_id IN (%s) ORDER BY service_id", p)
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}

	all, err := q.SelectAllFrom(ServiceTable, tail, args...)
	if err != nil {
		return nil, err
	}

	services := make(map[string]*Service, len(all))
	for _, s := range all {
		service := s.(*Service) //nolint:forcetypeassert
		services[service.ServiceID] = service
	}

	return services, nil
}

// FindServicesByNodeIDs finds the Services running on the given Nodes, grouped by Node ID.
func FindServicesByNodeIDs(q *reform.Querier, nodeIDs []string) (map[string][]*Service, error) {
	if len(nodeIDs) == 0 {
		return make(map[string][]*Service), nil
	}

	p := strings.Join(q.Placeholders(1, len(nodeIDs)), ", ")
	tail := fmt.Sprintf("WHERE node_id IN (%s) ORDER BY service_id", p)
	args := make([]any, len(nodeIDs))
	for i, id := range nodeIDs {
		args[i] = id
	}

	all, err := q.SelectAllFrom(ServiceTable, tail, args...)
	if err != nil {
		return nil, err
	}

	services := make(map[string][]*Service, len(nodeIDs))
	for _, s := range all {
		service := s.(*Service) //nolint:forcetypeassert
		services[service.NodeID] = append(services[service.NodeID], service)
	}

	return services, nil
}

// FindServiceByName finds Service by Name.
func FindServiceByName(q *reform.Querier, name string) (*Service, error) {
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "Empty Service Name.")
	}

	var service Service
	err := q.FindOneTo(&service, "service_name", name)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "Service with name %q not found.", name)
		}
		return nil, err
	}

	return &service, nil
}

// AddDBMSServiceParams contains parameters for adding DBMS (MySQL, PostgreSQL, MongoDB, External, and Valkey) Services.
type AddDBMSServiceParams struct {
	ServiceName    string
	NodeID         string
	Environment    string
	Cluster        string
	ReplicationSet string
	CustomLabels   map[string]string
	ExternalGroup  string
	Database       string
	Address        *string
	Port           *uint16
	Socket         *string
}

// AddNewService adds new service to storage.
// Must be performed in transaction.
func AddNewService(q *reform.Querier, serviceType ServiceType, params *AddDBMSServiceParams) (*Service, error) {
	switch serviceType {
	case MySQLServiceType, MongoDBServiceType, PostgreSQLServiceType, ProxySQLServiceType, ValkeyServiceType:
		err := validateDBConnectionOptions(params.Socket, params.Address, params.Port)
		if err != nil {
			return nil, err
		}
		if params.ExternalGroup != "" {
			return nil, status.Errorf(codes.InvalidArgument, "The external group is not allowed for service type: %q.", serviceType)
		}
	case HAProxyServiceType:
		if params.ExternalGroup != "" {
			return nil, status.Errorf(codes.InvalidArgument, "The external group is not allowed for service type: %q.", serviceType)
		}
	case ExternalServiceType:
		if params.ExternalGroup == "" {
			// Set default value for backward compatibility with an old pmm-admin.
			params.ExternalGroup = "external"
		}
	default:
		return nil, status.Errorf(codes.InvalidArgument, "Unknown service type: %q.", serviceType)
	}

	id := uuid.New().String()
	err := checkServiceUniqueID(q, id)
	if err != nil {
		return nil, err
	}
	err = checkServiceUniqueName(q, params.ServiceName)
	if err != nil {
		return nil, err
	}

	_, err = FindNodeByID(q, params.NodeID)
	if err != nil {
		return nil, err
	}

	databaseName := ""
	if serviceType == PostgreSQLServiceType {
		if params.Database == "" {
			databaseName = "postgres"
		} else {
			databaseName = params.Database
		}
	}
	row := &Service{
		ServiceID:      id,
		ServiceType:    serviceType,
		ServiceName:    params.ServiceName,
		DatabaseName:   databaseName,
		NodeID:         params.NodeID,
		Environment:    params.Environment,
		Cluster:        params.Cluster,
		ReplicationSet: params.ReplicationSet,
		Address:        params.Address,
		Port:           params.Port,
		Socket:         params.Socket,
		ExternalGroup:  params.ExternalGroup,
	}
	err = row.SetCustomLabels(params.CustomLabels)
	if err != nil {
		return nil, err
	}
	err = q.Insert(row)
	if err != nil {
		return nil, err
	}

	err = initSoftwareVersions(q, id, serviceType)
	if err != nil {
		return nil, err
	}

	return row, nil
}

// RemoveService removes single Service.
// If associated service software versions entry exists it is removed by the ON DELETE CASCADE option.
func RemoveService(q *reform.Querier, id string, mode RemoveMode) error { //nolint:gocognit
	s, err := FindServiceByID(q, id)
	if err != nil {
		return err
	}
	// find agents and artifacts
	agents, err := FindAgents(q, AgentFilters{ServiceID: id})
	if err != nil {
		return fmt.Errorf("failed to select Agent IDs: %w", err)
	}

	artifacts, err := FindArtifacts(q, ArtifactFilters{ServiceID: id})
	if err != nil {
		return fmt.Errorf("failed to select artifacts: %w", err)
	}

	restoreItems, err := FindRestoreHistoryItems(q, RestoreHistoryItemFilters{ServiceID: id})
	if err != nil {
		return fmt.Errorf("failed to select restore history items: %w", err)
	}

	tasks, err := FindScheduledTasks(q, ScheduledTasksFilter{ServiceID: id})
	if err != nil {
		return fmt.Errorf("failed to select scheduled tasks: %w", err)
	}

	switch mode {
	case RemoveRestrict:
		if len(agents) != 0 {
			return status.Errorf(codes.FailedPrecondition, "Service with ID %q has agents.", id)
		}

		if len(artifacts) != 0 {
			return status.Errorf(codes.FailedPrecondition, "Service with ID %q has artifacts.", id)
		}

		if len(restoreItems) != 0 {
			return status.Errorf(codes.FailedPrecondition, "Service with ID %q has restore history items.", id)
		}

		if len(tasks) != 0 {
			return status.Errorf(codes.FailedPrecondition, "Service with ID %q has scheduled tasks.", id)
		}
	case RemoveCascade:
		for _, a := range agents {
			_, err = RemoveAgent(q, a.AgentID, RemoveCascade)
			if err != nil {
				return err
			}
		}
		for _, a := range artifacts {
			_, err = UpdateArtifact(q, a.ID, UpdateArtifactParams{
				ServiceID: new(""),
			})
			if err != nil {
				return err
			}
		}
		for _, i := range restoreItems {
			err = RemoveRestoreHistoryItem(q, i.ID)
			if err != nil {
				return err
			}
		}
		for _, t := range tasks {
			err = RemoveScheduledTask(q, t.ID)
			if err != nil {
				return err
			}
		}
	default:
		panic(fmt.Errorf("unhandled RemoveMode %v", mode))
	}

	// See RemoveNode: override rows are not reachable by cascade, so they go here.
	err = DeleteThresholdOverridesForTarget(q, ThresholdScopeService, id)
	if err != nil {
		return err
	}

	err = q.Delete(s)
	if err != nil {
		return fmt.Errorf("failed to delete Service: %w", err)
	}
	return nil
}

// ValidateServiceType checks argument value is in the list of supported types.
func ValidateServiceType(serviceType ServiceType) error {
	switch serviceType {
	case MySQLServiceType,
		MongoDBServiceType,
		PostgreSQLServiceType,
		ProxySQLServiceType,
		HAProxyServiceType,
		ExternalServiceType:
		return nil
	default:
		return fmt.Errorf("unknown service type '%s': %w", serviceType, ErrInvalidServiceType)
	}
}

// ChangeStandardLabelsParams contains parameters for changing standard labels for a service.
type ChangeStandardLabelsParams struct {
	ServiceID      string
	Cluster        *string
	Environment    *string
	ReplicationSet *string
	ExternalGroup  *string
}

// ChangeStandardLabels changes standard labels for a service.
func ChangeStandardLabels(q *reform.Querier, serviceID string, labels ServiceStandardLabelsParams) error {
	s, err := FindServiceByID(q, serviceID)
	if err != nil {
		return err
	}

	columns := []string{}

	if labels.Cluster != nil {
		columns = append(columns, "cluster")
		s.Cluster = *labels.Cluster
	}

	if labels.Environment != nil {
		columns = append(columns, "environment")
		s.Environment = *labels.Environment
	}

	if labels.ReplicationSet != nil {
		columns = append(columns, "replication_set")
		s.ReplicationSet = *labels.ReplicationSet
	}

	if labels.ExternalGroup != nil {
		columns = append(columns, "external_group")
		s.ExternalGroup = *labels.ExternalGroup
	}

	// to avoid "reform: nothing to update" error
	if len(columns) == 0 {
		return nil
	}

	err = q.UpdateColumns(s, columns...)
	if err != nil {
		return err
	}

	return nil
}

// ChangeServiceParams contains Service fields that can be changed; nil means no change.
type ChangeServiceParams struct {
	Environment    *string
	Cluster        *string
	ReplicationSet *string
	ExternalGroup  *string
	// empty map - remove all custom labels, non-empty - change, nil - no change
	CustomLabels *map[string]string
	Database     *string
	// An address or port replaces the socket, and a socket replaces the address and port.
	Address *string
	Port    *uint16
	Socket  *string
}

// IsEndpointChange reports whether the change moves the Service to another address, port, socket or database.
func (p *ChangeServiceParams) IsEndpointChange() bool {
	return p.Address != nil || p.Port != nil || p.Socket != nil || p.Database != nil
}

// ApplyServiceChange changes the Service fields set in params and stores the Service.
// Must be performed in transaction.
func ApplyServiceChange(q *reform.Querier, row *Service, params *ChangeServiceParams) (*Service, error) {
	// Applied to a copy, so the caller's row is left as it was if the change is rejected.
	rowCopy := *row
	row = &rowCopy

	if params.Environment != nil {
		row.Environment = *params.Environment
	}
	if params.Cluster != nil {
		row.Cluster = *params.Cluster
	}
	if params.ReplicationSet != nil {
		row.ReplicationSet = *params.ReplicationSet
	}
	if params.ExternalGroup != nil {
		row.ExternalGroup = *params.ExternalGroup
		if row.ExternalGroup == "" {
			row.ExternalGroup = "external"
		}
	}
	if params.Database != nil {
		row.DatabaseName = *params.Database
		if row.DatabaseName == "" {
			row.DatabaseName = "postgres"
		}
	}
	if params.CustomLabels != nil {
		err := row.SetCustomLabels(*params.CustomLabels)
		if err != nil {
			return nil, err
		}
	}

	if params.Address != nil {
		row.Address = pointer.ToStringOrNil(*params.Address)
	}
	if params.Port != nil {
		row.Port = pointer.ToUint16OrNil(*params.Port)
	}
	if params.Socket != nil {
		row.Socket = pointer.ToStringOrNil(*params.Socket)
	}
	switch {
	case (params.Address != nil || params.Port != nil) && params.Socket == nil:
		row.Socket = nil
	case params.Socket != nil && params.Address == nil && params.Port == nil:
		row.Address = nil
		row.Port = nil
	}

	switch row.ServiceType {
	case MySQLServiceType, MongoDBServiceType, PostgreSQLServiceType, ProxySQLServiceType, ValkeyServiceType:
		err := validateDBConnectionOptions(row.Socket, row.Address, row.Port)
		if err != nil {
			return nil, err
		}
	default:
		// HAProxy and External Services are scraped through their exporter, not their own address.
	}

	err := q.Update(row)
	if err != nil {
		return nil, err
	}

	return row, nil
}

func initSoftwareVersions(q *reform.Querier, serviceID string, serviceType ServiceType) error {
	switch serviceType {
	case MySQLServiceType:
		fallthrough
	case MongoDBServiceType:
		_, err := CreateServiceSoftwareVersions(q, CreateServiceSoftwareVersionsParams{
			ServiceID:        serviceID,
			ServiceType:      serviceType,
			SoftwareVersions: []SoftwareVersion{},
			NextCheckAt:      time.Now(),
		})
		if err != nil {
			return fmt.Errorf("couldn't initialize software versions for service %s: %w", serviceID, err)
		}
	default:
		return nil
	}
	return nil
}

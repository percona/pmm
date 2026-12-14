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

// Package services implements business logic of pmm-managed.
package services

import (
	"fmt"
	"strings"

	"github.com/AlekSi/pointer"
	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/types/known/durationpb"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/api/common"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
)

// convertersL logs rows this package has to convert around rather than reject. These converters are
// pure functions with no request-scoped entry to thread in — ToAPIAgent alone has 25 call sites — so
// they use a component-scoped entry, the same shape the rest of pmm-managed names its loggers with.
var convertersL = logrus.WithField("component", "converters")

// ToAPINode converts Node database model to API model.
func ToAPINode(node *models.Node) (inventoryv1.Node, error) { //nolint:ireturn
	labels, err := node.GetCustomLabels()
	if err != nil {
		return nil, err
	}

	switch node.NodeType {
	case models.GenericNodeType:
		return &inventoryv1.GenericNode{
			NodeId:          node.NodeID,
			NodeName:        node.NodeName,
			MachineId:       pointer.GetString(node.MachineID),
			Distro:          node.Distro,
			NodeModel:       node.NodeModel,
			Region:          pointer.GetString(node.Region),
			Az:              node.AZ,
			CustomLabels:    labels,
			Address:         node.Address,
			IsPmmServerNode: node.IsPMMServerNode,
		}, nil

	case models.ContainerNodeType:
		return &inventoryv1.ContainerNode{
			NodeId:          node.NodeID,
			NodeName:        node.NodeName,
			MachineId:       pointer.GetString(node.MachineID),
			ContainerId:     pointer.GetString(node.ContainerID),
			ContainerName:   pointer.GetString(node.ContainerName),
			NodeModel:       node.NodeModel,
			Region:          pointer.GetString(node.Region),
			Az:              node.AZ,
			CustomLabels:    labels,
			Address:         node.Address,
			IsPmmServerNode: node.IsPMMServerNode,
		}, nil

	case models.RemoteNodeType:
		return &inventoryv1.RemoteNode{
			NodeId:       node.NodeID,
			NodeName:     node.NodeName,
			NodeModel:    node.NodeModel,
			Region:       pointer.GetString(node.Region),
			Az:           node.AZ,
			CustomLabels: labels,
			Address:      node.Address,
		}, nil

	case models.RemoteRDSNodeType:
		return &inventoryv1.RemoteRDSNode{
			NodeId:       node.NodeID,
			NodeName:     node.NodeName,
			NodeModel:    node.NodeModel,
			Region:       pointer.GetString(node.Region),
			Az:           node.AZ,
			CustomLabels: labels,
			Address:      node.Address,
			InstanceId:   node.InstanceID,
		}, nil

	case models.RemoteAzureDatabaseNodeType:
		return &inventoryv1.RemoteAzureDatabaseNode{
			NodeId:       node.NodeID,
			NodeName:     node.NodeName,
			NodeModel:    node.NodeModel,
			Region:       pointer.GetString(node.Region),
			Az:           node.AZ,
			CustomLabels: labels,
			Address:      node.Address,
		}, nil

	default:
		panic(fmt.Errorf("unhandled Node type %s", node.NodeType))
	}
}

// ToAPIService converts Service database model to API model.
func ToAPIService(service *models.Service) (inventoryv1.Service, error) { //nolint:ireturn
	labels, err := service.GetCustomLabels()
	if err != nil {
		return nil, err
	}

	switch service.ServiceType {
	case models.MySQLServiceType:
		return &inventoryv1.MySQLService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Address:        pointer.GetString(service.Address),
			Port:           uint32(pointer.GetUint16(service.Port)),
			Socket:         pointer.GetString(service.Socket),
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.MongoDBServiceType:
		return &inventoryv1.MongoDBService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Address:        pointer.GetString(service.Address),
			Port:           uint32(pointer.GetUint16(service.Port)),
			Socket:         pointer.GetString(service.Socket),
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.PostgreSQLServiceType:
		return &inventoryv1.PostgreSQLService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			DatabaseName:   service.DatabaseName,
			NodeId:         service.NodeID,
			Address:        pointer.GetString(service.Address),
			Port:           uint32(pointer.GetUint16(service.Port)),
			Socket:         pointer.GetString(service.Socket),
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.ValkeyServiceType:
		return &inventoryv1.ValkeyService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Address:        pointer.GetString(service.Address),
			Port:           uint32(pointer.GetUint16(service.Port)),
			Socket:         pointer.GetString(service.Socket),
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.ProxySQLServiceType:
		return &inventoryv1.ProxySQLService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Address:        pointer.GetString(service.Address),
			Port:           uint32(pointer.GetUint16(service.Port)),
			Socket:         pointer.GetString(service.Socket),
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.HAProxyServiceType:
		return &inventoryv1.HAProxyService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
		}, nil

	case models.ExternalServiceType:
		var address string
		if service.Address != nil {
			address = *service.Address
		}

		var port uint32
		if service.Port != nil {
			port = uint32(*service.Port)
		}

		return &inventoryv1.ExternalService{
			ServiceId:      service.ServiceID,
			ServiceName:    service.ServiceName,
			NodeId:         service.NodeID,
			Environment:    service.Environment,
			Cluster:        service.Cluster,
			ReplicationSet: service.ReplicationSet,
			CustomLabels:   labels,
			Group:          service.ExternalGroup,
			Address:        address,
			Port:           port,
		}, nil

	default:
		panic(fmt.Errorf("unhandled Service type %s", service.ServiceType))
	}
}

// ToAPIAgent converts Agent database model to API model.
func ToAPIAgent(q *reform.Querier, agent *models.Agent) (inventoryv1.Agent, error) { //nolint:ireturn,maintidx
	labels, err := agent.GetCustomLabels()
	if err != nil {
		return nil, err
	}

	var nodeID, serviceID string
	if agent.NodeID != nil {
		node, err := models.FindNodeByID(q, *agent.NodeID)
		if err != nil {
			return nil, err
		}
		nodeID = node.NodeID
	}
	if agent.ServiceID != nil {
		service, err := models.FindServiceByID(q, *agent.ServiceID)
		if err != nil {
			return nil, err
		}
		serviceID = service.ServiceID
	}

	processExecPath := pointer.GetString(agent.ProcessExecPath)
	switch agent.AgentType {
	case models.PMMAgentType:
		return &inventoryv1.PMMAgent{
			AgentId:         agent.AgentID,
			RunsOnNodeId:    pointer.GetString(agent.RunsOnNodeID),
			CustomLabels:    labels,
			ProcessExecPath: processExecPath,
		}, nil

	case models.NodeExporterType:
		exporter := &inventoryv1.NodeExporter{
			AgentId:            agent.AgentID,
			PmmAgentId:         pointer.GetString(agent.PMMAgentID),
			Disabled:           agent.Disabled,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			DisabledCollectors: agent.ExporterOptions.DisabledCollectors,
			ProcessExecPath:    processExecPath,
			LogLevel:           inventoryv1.LogLevelAPIValue(agent.LogLevel),
			ExposeExporter:     agent.ExporterOptions.ExposeExporter,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		return exporter, nil

	case models.MySQLdExporterType:
		exporter := &inventoryv1.MySQLdExporter{
			AgentId:                   agent.AgentID,
			PmmAgentId:                pointer.GetString(agent.PMMAgentID),
			ServiceId:                 serviceID,
			Username:                  agent.Username.Reveal(),
			VaultPath:                 pointer.GetString(agent.VaultPath),
			Disabled:                  agent.Disabled,
			Status:                    inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:                uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:              labels,
			Tls:                       agent.TLS,
			TlsSkipVerify:             agent.TLSSkipVerify,
			TablestatsGroupTableLimit: agent.MySQLOptions.TableCountTablestatsGroupLimit,
			TablestatsGroupDisabled:   !agent.IsMySQLTablestatsGroupEnabled(),
			TableCount:                pointer.GetInt32(agent.MySQLOptions.TableCount),
			PushMetricsEnabled:        agent.ExporterOptions.PushMetrics,
			DisabledCollectors:        agent.ExporterOptions.DisabledCollectors,
			ProcessExecPath:           processExecPath,
			LogLevel:                  inventoryv1.LogLevelAPIValue(agent.LogLevel),
			ExposeExporter:            agent.ExporterOptions.ExposeExporter,
			MetricsResolutions:        ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
			ExtraDsnParams:            agent.MySQLOptions.ExtraDSNParams,
		}
		if agent.ExporterOptions.ConnectionTimeout != nil {
			exporter.ConnectionTimeout = durationpb.New(*agent.ExporterOptions.ConnectionTimeout)
		}
		return exporter, nil

	case models.MongoDBExporterType:
		exporter := &inventoryv1.MongoDBExporter{
			AgentId:            agent.AgentID,
			PmmAgentId:         pointer.GetString(agent.PMMAgentID),
			ServiceId:          serviceID,
			Username:           agent.Username.Reveal(),
			VaultPath:          pointer.GetString(agent.VaultPath),
			Disabled:           agent.Disabled,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			Tls:                agent.TLS,
			TlsSkipVerify:      agent.TLSSkipVerify,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			DisabledCollectors: agent.ExporterOptions.DisabledCollectors,
			ProcessExecPath:    processExecPath,
			LogLevel:           inventoryv1.LogLevelAPIValue(agent.LogLevel),
			ExposeExporter:     agent.ExporterOptions.ExposeExporter,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		if agent.ExporterOptions.ConnectionTimeout != nil {
			exporter.ConnectionTimeout = durationpb.New(*agent.ExporterOptions.ConnectionTimeout)
		}
		exporter.StatsCollections = agent.MongoDBOptions.StatsCollections
		exporter.CollectionsLimit = agent.MongoDBOptions.CollectionsLimit
		exporter.EnableAllCollectors = agent.MongoDBOptions.EnableAllCollectors
		exporter.EnableDiagnosticDataHistograms = agent.MongoDBOptions.EnableDiagnosticDataHistograms

		// A stored value that cannot be decoded (hand-edited row, failed migration, an older
		// writer) must not fail the conversion: ListAgents calls ToAPIAgent once per row, so
		// propagating the error would drop the entire inventory listing because of one unrelated
		// column on one agent. Report the field as empty and log instead; sending a new list
		// repairs the row.
		envVarNames, err := agent.GetEnvironmentVariableNames()
		if err != nil {
			convertersL.WithField("agent_id", agent.AgentID).Warnf("Ignoring undecodable environment variable names: %s.", err)
		}
		exporter.EnvironmentVariableNames = envVarNames

		return exporter, nil

	case models.PostgresExporterType:
		exporter := &inventoryv1.PostgresExporter{
			AgentId:            agent.AgentID,
			PmmAgentId:         pointer.GetString(agent.PMMAgentID),
			ServiceId:          serviceID,
			Username:           agent.Username.Reveal(),
			VaultPath:          pointer.GetString(agent.VaultPath),
			Disabled:           agent.Disabled,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			Tls:                agent.TLS,
			TlsSkipVerify:      agent.TLSSkipVerify,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			DisabledCollectors: agent.ExporterOptions.DisabledCollectors,
			EnabledCollectors:  agent.ExporterOptions.EnabledCollectors,
			ProcessExecPath:    processExecPath,
			LogLevel:           inventoryv1.LogLevelAPIValue(agent.LogLevel),
			ExposeExporter:     agent.ExporterOptions.ExposeExporter,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		if agent.ExporterOptions.ConnectionTimeout != nil {
			exporter.ConnectionTimeout = durationpb.New(*agent.ExporterOptions.ConnectionTimeout)
		}
		exporter.AutoDiscoveryLimit = pointer.GetInt32(agent.PostgreSQLOptions.AutoDiscoveryLimit)
		exporter.MaxExporterConnections = agent.PostgreSQLOptions.MaxExporterConnections

		return exporter, nil

	case models.QANMySQLPerfSchemaAgentType:
		return &inventoryv1.QANMySQLPerfSchemaAgent{
			AgentId:                agent.AgentID,
			PmmAgentId:             pointer.GetString(agent.PMMAgentID),
			ServiceId:              serviceID,
			Username:               agent.Username.Reveal(),
			VaultPath:              pointer.GetString(agent.VaultPath),
			Disabled:               agent.Disabled,
			Status:                 inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:           labels,
			Tls:                    agent.TLS,
			TlsSkipVerify:          agent.TLSSkipVerify,
			MaxQueryLength:         agent.QANOptions.MaxQueryLength,
			QueryExamplesDisabled:  agent.QANOptions.QueryExamplesDisabled,
			DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
			ProcessExecPath:        processExecPath,
			LogLevel:               inventoryv1.LogLevelAPIValue(agent.LogLevel),
		}, nil

	case models.QANMySQLSlowlogAgentType:
		return &inventoryv1.QANMySQLSlowlogAgent{
			AgentId:                agent.AgentID,
			PmmAgentId:             pointer.GetString(agent.PMMAgentID),
			ServiceId:              serviceID,
			Username:               agent.Username.Reveal(),
			VaultPath:              pointer.GetString(agent.VaultPath),
			Disabled:               agent.Disabled,
			Status:                 inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:           labels,
			Tls:                    agent.TLS,
			TlsSkipVerify:          agent.TLSSkipVerify,
			MaxQueryLength:         agent.QANOptions.MaxQueryLength,
			QueryExamplesDisabled:  agent.QANOptions.QueryExamplesDisabled,
			DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
			MaxSlowlogFileSize:     agent.QANOptions.MaxQueryLogSize,
			ProcessExecPath:        processExecPath,
			LogLevel:               inventoryv1.LogLevelAPIValue(agent.LogLevel),
		}, nil

	case models.QANMongoDBProfilerAgentType:
		return &inventoryv1.QANMongoDBProfilerAgent{
			AgentId:         agent.AgentID,
			PmmAgentId:      pointer.GetString(agent.PMMAgentID),
			ServiceId:       serviceID,
			Username:        agent.Username.Reveal(),
			VaultPath:       pointer.GetString(agent.VaultPath),
			Disabled:        agent.Disabled,
			Status:          inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:    labels,
			Tls:             agent.TLS,
			TlsSkipVerify:   agent.TLSSkipVerify,
			MaxQueryLength:  agent.QANOptions.MaxQueryLength,
			ProcessExecPath: processExecPath,
			LogLevel:        inventoryv1.LogLevelAPIValue(agent.LogLevel),
			// TODO QueryExamplesDisabled https://jira.percona.com/browse/PMM-4650
		}, nil

	case models.QANMongoDBMongologAgentType:
		return &inventoryv1.QANMongoDBMongologAgent{
			AgentId:         agent.AgentID,
			PmmAgentId:      pointer.GetString(agent.PMMAgentID),
			ServiceId:       serviceID,
			Username:        agent.Username.Reveal(),
			VaultPath:       pointer.GetString(agent.VaultPath),
			Disabled:        agent.Disabled,
			Status:          inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:    labels,
			Tls:             agent.TLS,
			TlsSkipVerify:   agent.TLSSkipVerify,
			MaxQueryLength:  agent.QANOptions.MaxQueryLength,
			ProcessExecPath: processExecPath,
			LogLevel:        inventoryv1.LogLevelAPIValue(agent.LogLevel),
			// TODO QueryExamplesDisabled https://jira.percona.com/browse/PMM-4650
		}, nil

	case models.ProxySQLExporterType:
		exporter := &inventoryv1.ProxySQLExporter{
			AgentId:            agent.AgentID,
			PmmAgentId:         pointer.GetString(agent.PMMAgentID),
			ServiceId:          serviceID,
			Username:           agent.Username.Reveal(),
			VaultPath:          pointer.GetString(agent.VaultPath),
			Disabled:           agent.Disabled,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			Tls:                agent.TLS,
			TlsSkipVerify:      agent.TLSSkipVerify,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			DisabledCollectors: agent.ExporterOptions.DisabledCollectors,
			ProcessExecPath:    processExecPath,
			LogLevel:           inventoryv1.LogLevelAPIValue(agent.LogLevel),
			ExposeExporter:     agent.ExporterOptions.ExposeExporter,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		if agent.ExporterOptions.ConnectionTimeout != nil {
			exporter.ConnectionTimeout = durationpb.New(*agent.ExporterOptions.ConnectionTimeout)
		}
		return exporter, nil

	case models.QANPostgreSQLPgStatementsAgentType:
		return &inventoryv1.QANPostgreSQLPgStatementsAgent{
			AgentId:                agent.AgentID,
			PmmAgentId:             pointer.GetString(agent.PMMAgentID),
			ServiceId:              serviceID,
			Username:               agent.Username.Reveal(),
			VaultPath:              pointer.GetString(agent.VaultPath),
			Disabled:               agent.Disabled,
			Status:                 inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:           labels,
			MaxQueryLength:         agent.QANOptions.MaxQueryLength,
			DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
			Tls:                    agent.TLS,
			TlsSkipVerify:          agent.TLSSkipVerify,
			ProcessExecPath:        processExecPath,
			LogLevel:               inventoryv1.LogLevelAPIValue(agent.LogLevel),
		}, nil

	case models.QANPostgreSQLPgStatMonitorAgentType:
		return &inventoryv1.QANPostgreSQLPgStatMonitorAgent{
			AgentId:                agent.AgentID,
			PmmAgentId:             pointer.GetString(agent.PMMAgentID),
			ServiceId:              serviceID,
			Username:               agent.Username.Reveal(),
			VaultPath:              pointer.GetString(agent.VaultPath),
			Disabled:               agent.Disabled,
			Status:                 inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:           labels,
			MaxQueryLength:         agent.QANOptions.MaxQueryLength,
			Tls:                    agent.TLS,
			TlsSkipVerify:          agent.TLSSkipVerify,
			QueryExamplesDisabled:  agent.QANOptions.QueryExamplesDisabled,
			DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
			ProcessExecPath:        processExecPath,
			LogLevel:               inventoryv1.LogLevelAPIValue(agent.LogLevel),
		}, nil

	case models.RDSExporterType:
		exporter := &inventoryv1.RDSExporter{
			AgentId:                 agent.AgentID,
			PmmAgentId:              pointer.GetString(agent.PMMAgentID),
			NodeId:                  nodeID,
			Disabled:                agent.Disabled,
			AwsAccessKey:            agent.AWSOptions.AWSAccessKey,
			AwsRoleArn:              agent.AWSOptions.AWSRoleARN,
			Status:                  inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:              uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:            labels,
			BasicMetricsDisabled:    agent.AWSOptions.RDSBasicMetricsDisabled,
			EnhancedMetricsDisabled: agent.AWSOptions.RDSEnhancedMetricsDisabled,
			PushMetricsEnabled:      agent.ExporterOptions.PushMetrics,
			ProcessExecPath:         processExecPath,
			LogLevel:                inventoryv1.LogLevelAPIValue(agent.LogLevel),
			MetricsResolutions:      ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		return exporter, nil

	case models.ExternalExporterType:
		if agent.RunsOnNodeID == nil && agent.PMMAgentID != nil {
			pmmAgent, err := models.FindAgentByID(q, *agent.PMMAgentID)
			if err != nil {
				return nil, fmt.Errorf("cannot find pmm_agent by id %s, for external_exporter id %s without node_id: %w", *agent.PMMAgentID, agent.AgentID, err)
			}
			agent.RunsOnNodeID = pmmAgent.RunsOnNodeID
		}
		ext := &inventoryv1.ExternalExporter{
			AgentId:            agent.AgentID,
			RunsOnNodeId:       pointer.GetString(agent.RunsOnNodeID),
			ServiceId:          pointer.GetString(agent.ServiceID),
			Username:           agent.Username.Reveal(),
			Disabled:           agent.Disabled,
			Scheme:             agent.ExporterOptions.MetricsScheme,
			MetricsPath:        agent.ExporterOptions.MetricsPath,
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			ProcessExecPath:    processExecPath,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
			TlsSkipVerify:      agent.TLSSkipVerify,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
		}
		return ext, nil

	case models.AzureDatabaseExporterType:
		exporter := &inventoryv1.AzureDatabaseExporter{
			AgentId:                     agent.AgentID,
			PmmAgentId:                  pointer.GetString(agent.PMMAgentID),
			NodeId:                      nodeID,
			Disabled:                    agent.Disabled,
			AzureDatabaseSubscriptionId: agent.AzureOptions.SubscriptionID,
			Status:                      inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:                  uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:                labels,
			PushMetricsEnabled:          agent.ExporterOptions.PushMetrics,
			ProcessExecPath:             processExecPath,
			LogLevel:                    inventoryv1.LogLevelAPIValue(agent.LogLevel),
			MetricsResolutions:          ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		return exporter, nil

	case models.VMAgentType:
		return &inventoryv1.VMAgent{
			AgentId:         agent.AgentID,
			PmmAgentId:      pointer.GetString(agent.PMMAgentID),
			Status:          inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ProcessExecPath: processExecPath,
			ListenPort:      uint32(pointer.GetUint16(agent.ListenPort)),
		}, nil

	case models.NomadAgentType:
		return &inventoryv1.NomadAgent{
			AgentId:         agent.AgentID,
			PmmAgentId:      pointer.GetString(agent.PMMAgentID),
			Disabled:        agent.Disabled,
			Status:          inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ProcessExecPath: processExecPath,
			ListenPort:      uint32(pointer.GetUint16(agent.ListenPort)),
		}, nil

	case models.ValkeyExporterType:
		exporter := &inventoryv1.ValkeyExporter{
			AgentId:            agent.AgentID,
			PmmAgentId:         pointer.GetString(agent.PMMAgentID),
			ServiceId:          serviceID,
			Username:           agent.Username.Reveal(),
			VaultPath:          pointer.GetString(agent.VaultPath),
			Disabled:           agent.Disabled,
			Status:             inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			ListenPort:         uint32(pointer.GetUint16(agent.ListenPort)),
			CustomLabels:       labels,
			Tls:                agent.TLS,
			TlsSkipVerify:      agent.TLSSkipVerify,
			PushMetricsEnabled: agent.ExporterOptions.PushMetrics,
			DisabledCollectors: agent.ExporterOptions.DisabledCollectors,
			ProcessExecPath:    processExecPath,
			ExposeExporter:     agent.ExporterOptions.ExposeExporter,
			MetricsResolutions: ConvertMetricsResolutions(agent.ExporterOptions.MetricsResolutions),
		}
		if agent.ExporterOptions.ConnectionTimeout != nil {
			exporter.ConnectionTimeout = durationpb.New(*agent.ExporterOptions.ConnectionTimeout)
		}
		return exporter, nil

	case models.RTAMongoDBAgentType:
		return &inventoryv1.RTAMongoDBAgent{
			AgentId:       agent.AgentID,
			PmmAgentId:    pointer.GetString(agent.PMMAgentID),
			ServiceId:     serviceID,
			Username:      agent.Username.Reveal(),
			VaultPath:     pointer.GetString(agent.VaultPath),
			Disabled:      agent.Disabled,
			Status:        inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:  labels,
			Tls:           agent.TLS,
			TlsSkipVerify: agent.TLSSkipVerify,
			LogLevel:      inventoryv1.LogLevelAPIValue(agent.LogLevel),
			RtaOptions:    ToAPIRTAOptions(&agent.RTAOptions),
		}, nil

	case models.RTAPostgreSQLAgentType:
		return &inventoryv1.RTAPostgreSQLAgent{
			AgentId:       agent.AgentID,
			PmmAgentId:    pointer.GetString(agent.PMMAgentID),
			ServiceId:     serviceID,
			Username:      agent.Username.Reveal(),
			VaultPath:     pointer.GetString(agent.VaultPath),
			Disabled:      agent.Disabled,
			Status:        inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:  labels,
			Tls:           agent.TLS,
			TlsSkipVerify: agent.TLSSkipVerify,
			LogLevel:      inventoryv1.LogLevelAPIValue(agent.LogLevel),
			RtaOptions:    ToAPIRTAOptions(&agent.RTAOptions),
		}, nil

	case models.RTAMySQLAgentType:
		return &inventoryv1.RTAMySQLAgent{
			AgentId:       agent.AgentID,
			PmmAgentId:    pointer.GetString(agent.PMMAgentID),
			ServiceId:     serviceID,
			Username:      agent.Username.Reveal(),
			VaultPath:     pointer.GetString(agent.VaultPath),
			Disabled:      agent.Disabled,
			Status:        inventoryv1.AgentStatus(inventoryv1.AgentStatus_value[agent.Status]),
			CustomLabels:  labels,
			Tls:           agent.TLS,
			TlsSkipVerify: agent.TLSSkipVerify,
			LogLevel:      inventoryv1.LogLevelAPIValue(agent.LogLevel),
			RtaOptions:    ToAPIRTAOptions(&agent.RTAOptions),
		}, nil

	default:
		panic(fmt.Errorf("cannot convert unknown agent type %s", agent.AgentType))
	}
}

// ToAPIRTAOptions converts RTAOptions database model to API model.
func ToAPIRTAOptions(rtaOptions *models.RTAOptions) *inventoryv1.RTAOptions {
	if pointer.Get(rtaOptions).IsEmpty() {
		return nil
	}

	apiRTAOptions := &inventoryv1.RTAOptions{}
	if rtaOptions.CollectInterval != nil {
		apiRTAOptions.CollectInterval = durationpb.New(*rtaOptions.CollectInterval)
	}
	// Add more fields here when RTAOptions gets extended.
	return apiRTAOptions
}

// ConvertMetricsResolutions converts MetricsResolutions from model to API.
func ConvertMetricsResolutions(resolutions *models.MetricsResolutions) *common.MetricsResolutions {
	if resolutions == nil {
		return nil
	}
	var res common.MetricsResolutions
	if resolutions.HR != 0 {
		res.Hr = durationpb.New(resolutions.HR)
	}
	if resolutions.MR != 0 {
		res.Mr = durationpb.New(resolutions.MR)
	}
	if resolutions.LR != 0 {
		res.Lr = durationpb.New(resolutions.LR)
	}
	return &res
}

// SpecifyLogLevel - convert proto enum to string
// mysqld_exporter, node_exporter and postgres_exporter don't support --log.level=fatal.
func SpecifyLogLevel(variant, minLogLevel inventoryv1.LogLevel) string {
	if variant == inventoryv1.LogLevel_LOG_LEVEL_UNSPECIFIED {
		return ""
	}

	// downgrade instead of return API error
	if variant < minLogLevel {
		variant = minLogLevel
	}

	return strings.ToLower(strings.TrimPrefix(variant.String(), "LOG_LEVEL_"))
}

// nodeTypes maps protobuf types to their string types.
var nodeTypes = map[inventoryv1.NodeType]models.NodeType{
	inventoryv1.NodeType_NODE_TYPE_GENERIC_NODE:               models.GenericNodeType,
	inventoryv1.NodeType_NODE_TYPE_CONTAINER_NODE:             models.ContainerNodeType,
	inventoryv1.NodeType_NODE_TYPE_REMOTE_NODE:                models.RemoteNodeType,
	inventoryv1.NodeType_NODE_TYPE_REMOTE_RDS_NODE:            models.RemoteRDSNodeType,
	inventoryv1.NodeType_NODE_TYPE_REMOTE_AZURE_DATABASE_NODE: models.RemoteAzureDatabaseNodeType,
}

// ProtoToModelNodeType converts a NodeType from protobuf to model.
func ProtoToModelNodeType(nodeType inventoryv1.NodeType) *models.NodeType {
	if nodeType == inventoryv1.NodeType_NODE_TYPE_UNSPECIFIED {
		return nil
	}
	return new(nodeTypes[nodeType])
}

// ServiceTypes maps protobuf types to their string types.
var ServiceTypes = map[inventoryv1.ServiceType]models.ServiceType{
	inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE:      models.MySQLServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE:    models.MongoDBServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE: models.PostgreSQLServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE:   models.ProxySQLServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_HAPROXY_SERVICE:    models.HAProxyServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_EXTERNAL_SERVICE:   models.ExternalServiceType,
	inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE:     models.ValkeyServiceType,
}

// ProtoToModelServiceType converts a ServiceType from protobuf to model.
func ProtoToModelServiceType(serviceType inventoryv1.ServiceType) *models.ServiceType {
	if serviceType == inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED {
		return nil
	}
	return new(ServiceTypes[serviceType])
}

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

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/collectors"
	"github.com/percona/pmm/managed/utils/duration"
	"github.com/percona/pmm/version"
)

// AddPostgreSQL adds "PostgreSQL Service", "PostgreSQL Exporter Agent" and "QAN PostgreSQL PerfSchema Agent".
func (s *ManagementService) addPostgreSQL(ctx context.Context, req *managementv1.AddPostgreSQLServiceParams) (*managementv1.AddServiceResponse, error) { //nolint:gocognit
	vaultSecrets := takeVaultSecrets(req.VaultPath, req.Username, &req.Password, map[string]*string{
		models.VaultTLSCaKey:   &req.TlsCa,
		models.VaultTLSCertKey: &req.TlsCert,
		models.VaultTLSKeyKey:  &req.TlsKey,
	})
	err := services.RequireUsername("AddPostgreSQLServiceParams", req.Username, req.VaultPath)
	if err != nil {
		return nil, err
	}

	postgres := &managementv1.PostgreSQLServiceResult{}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		nodeID, err := nodeID(tx, req.NodeId, req.NodeName, req.AddNode, req.Address)
		if err != nil {
			return err
		}

		service, err := models.AddNewService(tx.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
			ServiceName:    req.ServiceName,
			NodeID:         nodeID,
			Database:       req.Database,
			Environment:    req.Environment,
			Cluster:        req.Cluster,
			ReplicationSet: req.ReplicationSet,
			Address:        pointer.ToStringOrNil(req.Address),
			Port:           pointer.ToUint16OrNil(uint16(req.Port)), //nolint:gosec // port is uint16
			Socket:         pointer.ToStringOrNil(req.Socket),
			CustomLabels:   req.CustomLabels,
		})
		if err != nil {
			return err
		}

		invService, err := services.ToAPIService(service)
		if err != nil {
			return err
		}
		postgres.Service = invService.(*inventoryv1.PostgreSQLService) //nolint:forcetypeassert

		req.MetricsMode, err = supportedMetricsMode(req.MetricsMode, req.PmmAgentId)
		if err != nil {
			return err
		}

		err = validateEnabledCollectors(tx.Querier, req.PmmAgentId, req.EnableCollectors, req.DisableCollectors)
		if err != nil {
			return err
		}

		row, err := models.CreateAgent(tx.Querier, models.PostgresExporterType, &models.CreateAgentParams{
			PMMAgentID:    req.PmmAgentId,
			ServiceID:     service.ServiceID,
			Username:      req.Username,
			Password:      req.Password,
			VaultPath:     req.VaultPath,
			AgentPassword: req.AgentPassword,
			TLS:           req.Tls,
			TLSSkipVerify: req.TlsSkipVerify,
			ExporterOptions: models.ExporterOptions{
				ExposeExporter:     req.ExposeExporter,
				PushMetrics:        isPushMode(req.MetricsMode),
				DisabledCollectors: req.DisableCollectors,
				EnabledCollectors:  req.EnableCollectors,
				ConnectionTimeout:  duration.OptionalFromProto(req.ConnectionTimeout),
			},
			PostgreSQLOptions: models.PostgreSQLOptionsFromRequest(req),
			LogLevel:          services.SpecifyLogLevel(req.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_ERROR),
		})
		if err != nil {
			return err
		}
		err = s.storeInVault(ctx, tx.Querier, row, vaultSecrets, req.SkipConnectionCheck)
		if err != nil {
			return err
		}

		if !req.SkipConnectionCheck {
			err = s.cc.CheckConnectionToService(ctx, tx.Querier, service, row)
			if err != nil {
				return err
			}

			err = s.sib.GetInfoFromService(ctx, tx.Querier, service, row)
			if err != nil {
				return err
			}

			// In case of not available PGSM extension it is switch to PGSS.
			if req.QanPostgresqlPgstatmonitorAgent && row.PostgreSQLOptions.PGSMVersion != nil && *row.PostgreSQLOptions.PGSMVersion == "" {
				postgres.Warning = "Could not to detect the pg_stat_monitor extension on your system. Falling back to the pg_stat_statements."
				req.QanPostgresqlPgstatementsAgent = true
				req.QanPostgresqlPgstatmonitorAgent = false
			}
		}

		agent, err := services.ToAPIAgent(tx.Querier, row)
		if err != nil {
			return err
		}
		postgres.PostgresExporter = agent.(*inventoryv1.PostgresExporter) //nolint:forcetypeassert

		if req.QanPostgresqlPgstatementsAgent {
			row, err = models.CreateAgent(tx.Querier, models.QANPostgreSQLPgStatementsAgentType, &models.CreateAgentParams{
				PMMAgentID: req.PmmAgentId,
				ServiceID:  service.ServiceID,
				Username:   req.Username,
				Password:   req.Password,
				VaultPath:  req.VaultPath,
				QANOptions: models.QANOptions{
					MaxQueryLength:          req.MaxQueryLength,
					QueryExamplesDisabled:   req.DisableQueryExamples,
					CommentsParsingDisabled: req.DisableCommentsParsing,
				},
				TLS:               req.Tls,
				TLSSkipVerify:     req.TlsSkipVerify,
				PostgreSQLOptions: models.PostgreSQLOptionsFromRequest(req),
				LogLevel:          services.SpecifyLogLevel(req.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
			})
			if err != nil {
				return err
			}

			agent, err = services.ToAPIAgent(tx.Querier, row)
			if err != nil {
				return err
			}
			postgres.QanPostgresqlPgstatementsAgent = agent.(*inventoryv1.QANPostgreSQLPgStatementsAgent) //nolint:forcetypeassert
		}

		if req.QanPostgresqlPgstatmonitorAgent {
			row, err = models.CreateAgent(tx.Querier, models.QANPostgreSQLPgStatMonitorAgentType, &models.CreateAgentParams{
				PMMAgentID:    req.PmmAgentId,
				ServiceID:     service.ServiceID,
				Username:      req.Username,
				Password:      req.Password,
				VaultPath:     req.VaultPath,
				TLS:           req.Tls,
				TLSSkipVerify: req.TlsSkipVerify,
				QANOptions: models.QANOptions{
					MaxQueryLength:          req.MaxQueryLength,
					QueryExamplesDisabled:   req.DisableQueryExamples,
					CommentsParsingDisabled: req.DisableCommentsParsing,
				},
				PostgreSQLOptions: models.PostgreSQLOptionsFromRequest(req),
				LogLevel:          services.SpecifyLogLevel(req.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
			})
			if err != nil {
				return err
			}

			agent, err = services.ToAPIAgent(tx.Querier, row)
			if err != nil {
				return err
			}
			postgres.QanPostgresqlPgstatmonitorAgent = agent.(*inventoryv1.QANPostgreSQLPgStatMonitorAgent) //nolint:forcetypeassert
		}

		return nil
	})

	if errTx != nil {
		return nil, errTx
	}

	s.state.RequestStateUpdate(ctx, req.PmmAgentId)

	res := &managementv1.AddServiceResponse{
		Service: &managementv1.AddServiceResponse_Postgresql{
			Postgresql: postgres,
		},
	}

	return res, nil
}

// validateEnabledCollectors checks the postgres_exporter collectors to enable and, when pmmAgentID is set and that
// pmm-agent has reported its version, that its exporter has them.
func validateEnabledCollectors(q *reform.Querier, pmmAgentID string, enabled, disabled []string) error {
	if len(enabled) == 0 {
		return nil
	}

	var pmmAgentVersion *version.Parsed
	if pmmAgentID != "" {
		pmmAgent, err := models.FindAgentByID(q, pmmAgentID)
		if err != nil {
			return err
		}

		if pmmAgent.Version != nil {
			pmmAgentVersion, _ = version.Parse(*pmmAgent.Version)
		}
	}

	err := collectors.ValidatePostgresExporterCollectors(enabled, disabled, pmmAgentVersion)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	return nil
}

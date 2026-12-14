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
	"gopkg.in/reform.v1"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/duration"
)

// addValkey adds a new Valkey service and an accompanying "Valkey Exporter agent".
func (s *ManagementService) addValkey(ctx context.Context, req *managementv1.AddValkeyServiceParams) (*managementv1.AddServiceResponse, error) {
	vaultSecrets := takeVaultSecrets(req.VaultPath, req.Username, &req.Password, map[string]*string{
		models.VaultTLSCaKey:   &req.TlsCa,
		models.VaultTLSCertKey: &req.TlsCert,
		models.VaultTLSKeyKey:  &req.TlsKey,
	})
	valkey := &managementv1.ValkeyServiceResult{}

	errTx := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		nodeID, err := nodeID(tx, req.NodeId, req.NodeName, req.AddNode, req.Address)
		if err != nil {
			return err
		}

		service, err := models.AddNewService(tx.Querier, models.ValkeyServiceType, &models.AddDBMSServiceParams{
			ServiceName:    req.ServiceName,
			NodeID:         nodeID,
			Environment:    req.Environment,
			Cluster:        req.Cluster,
			ReplicationSet: req.ReplicationSet,
			Address:        pointer.ToStringOrNil(req.Address),
			Port:           pointer.ToUint16OrNil(uint16(req.Port)), //nolint:gosec
			Socket:         pointer.ToStringOrNil(req.Socket),
			CustomLabels:   req.CustomLabels,
		})
		if err != nil {
			return err
		}

		inventoryService, err := services.ToAPIService(service)
		if err != nil {
			return err
		}
		valkey.Service = inventoryService.(*inventoryv1.ValkeyService) //nolint:forcetypeassert

		req.MetricsMode, err = supportedMetricsMode(req.MetricsMode, req.PmmAgentId)
		if err != nil {
			return err
		}

		row, err := models.CreateAgent(tx.Querier, models.ValkeyExporterType, &models.CreateAgentParams{
			PMMAgentID:    req.PmmAgentId,
			ServiceID:     service.ServiceID,
			Username:      req.Username,
			Password:      req.Password,
			AgentPassword: req.AgentPassword,
			VaultPath:     req.VaultPath,
			TLS:           req.Tls,
			TLSSkipVerify: req.TlsSkipVerify,
			ExporterOptions: models.ExporterOptions{
				ExposeExporter:    req.ExposeExporter,
				PushMetrics:       isPushMode(req.MetricsMode),
				ConnectionTimeout: duration.OptionalFromProto(req.ConnectionTimeout),
			},
			ValkeyOptions: models.ValkeyOptionsFromRequest(req),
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
		}

		agent, err := services.ToAPIAgent(tx.Querier, row)
		if err != nil {
			return err
		}
		valkey.ValkeyExporter = agent.(*inventoryv1.ValkeyExporter) //nolint:forcetypeassert
		return nil
	})
	if errTx != nil {
		return nil, errTx
	}

	s.state.RequestStateUpdate(ctx, req.PmmAgentId)
	res := &managementv1.AddServiceResponse{
		Service: &managementv1.AddServiceResponse_Valkey{
			Valkey: valkey,
		},
	}
	return res, nil
}

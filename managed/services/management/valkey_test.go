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
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/utils/logger"
)

func TestAddValkeySocketTLS(t *testing.T) {
	s := &ManagementService{}
	_, err := s.addValkey(t.Context(), &managementv1.AddValkeyServiceParams{
		Socket: "/tmp/valkey.sock",
		Tls:    true,
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestAddValkeyAgentPassword(t *testing.T) {
	ctx := logger.Set(t.Context(), t.Name())
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	state := newMockAgentsStateUpdater(t)
	state.On("RequestStateUpdate", ctx, models.PMMServerAgentID).Once()

	s := NewManagementService(db, newMockAgentsRegistry(t), state, newMockConnectionChecker(t), newMockServiceInfoBroker(t),
		newMockPrometheusService(t), newMockVersionCache(t), newMockGrafanaClient(t), newMockVictoriaMetricsClient(t), nil, nil, nil, false)

	resp, err := s.AddService(ctx, &managementv1.AddServiceRequest{
		Service: &managementv1.AddServiceRequest_Valkey{
			Valkey: &managementv1.AddValkeyServiceParams{
				NodeId:              models.PMMServerNodeID,
				ServiceName:         "valkey-agent-password",
				Address:             "127.0.0.1",
				Port:                6379,
				PmmAgentId:          models.PMMServerAgentID,
				AgentPassword:       "agent-secret",
				SkipConnectionCheck: true,
				MetricsMode:         managementv1.MetricsMode_METRICS_MODE_PULL,
			},
		},
	})
	require.NoError(t, err)

	agent, err := models.FindAgentByID(db.Querier, resp.GetValkey().GetValkeyExporter().GetAgentId())
	require.NoError(t, err)
	require.Equal(t, "agent-secret", agent.AgentPassword.Reveal())
}

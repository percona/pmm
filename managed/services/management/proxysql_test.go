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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/tests"
)

// setPMMServerAgentVersion sets the version the pmm-agent of PMM Server reports.
func setPMMServerAgentVersion(t *testing.T, s *ManagementService, v string) {
	t.Helper()

	pmmAgent, err := models.FindAgentByID(s.db.Querier, models.PMMServerAgentID)
	require.NoError(t, err)
	pmmAgent.Version = new(v)
	require.NoError(t, s.db.Update(pmmAgent))
}

func TestAddProxySQLTLSFiles(t *testing.T) {
	req := func(name string) *managementv1.AddServiceRequest {
		return &managementv1.AddServiceRequest{
			Service: &managementv1.AddServiceRequest_Proxysql{
				Proxysql: &managementv1.AddProxySQLServiceParams{
					NodeId:              models.PMMServerNodeID,
					PmmAgentId:          models.PMMServerAgentID,
					ServiceName:         name,
					Address:             "127.0.0.1",
					Port:                6032,
					Username:            "admin",
					Password:            "admin",
					Tls:                 true,
					TlsCa:               "ca",
					TlsCert:             "cert",
					TlsKey:              "key",
					SkipConnectionCheck: true,
				},
			},
		}
	}

	t.Run("stores the files", func(t *testing.T) {
		ctx, s, m := setupUpdateService(t)
		setPMMServerAgentVersion(t, s, "3.13.0")

		m.state.On("RequestStateUpdate", ctx, models.PMMServerAgentID).Once()
		resp, err := s.AddService(ctx, req("proxysql-tls"))
		require.NoError(t, err)

		exporter := serviceAgents(t, s.db.Querier, resp.GetProxysql().Service.ServiceId)[models.ProxySQLExporterType]
		assert.Equal(t, models.MySQLOptions{TLSCa: "ca", TLSCert: "cert", TLSKey: "key"}, exporter.MySQLOptions)
	})

	t.Run("refuses the files for an older pmm-agent", func(t *testing.T) {
		ctx, s, _ := setupUpdateService(t)
		setPMMServerAgentVersion(t, s, "3.12.0")

		_, err := s.AddService(ctx, req("proxysql-tls"))
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, `'ProxySQL TLS CA, certificate and key files' functionality `+
			`is not supported by pmm-agent "pmm-server" version "3.12.0". Required minimum version is "3.13.0-0"`), err)
	})
}

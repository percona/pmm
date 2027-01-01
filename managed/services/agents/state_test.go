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

package agents

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/secrets"
	"github.com/percona/pmm/version"
)

func TestGroupRDSExporters(t *testing.T) {
	t.Parallel()

	rdsExporter := func(id, accessKey, roleARN string) (*models.Node, *models.Agent) {
		node := &models.Node{NodeID: "node-" + id, NodeType: models.RemoteRDSNodeType}
		agent := &models.Agent{
			AgentID:   "agent-" + id,
			AgentType: models.RDSExporterType,
			NodeID:    &node.NodeID,
			AWSOptions: models.AWSOptions{
				AWSAccessKey: accessKey,
				AWSRoleARN:   roleARN,
			},
		}
		return node, agent
	}

	t.Run("two roles in one region are not merged", func(t *testing.T) {
		t.Parallel()

		nodeA, agentA := rdsExporter("a", "", "arn:aws:iam::111111111111:role/pmm")
		nodeB, agentB := rdsExporter("b", "", "arn:aws:iam::222222222222:role/pmm")

		grouped := groupRDSExporters(map[*models.Node]*models.Agent{nodeA: agentA, nodeB: agentB})

		require.Len(t, grouped, 2)
		assert.Equal(t,
			map[*models.Node]*models.Agent{nodeA: agentA},
			grouped[agentA.AWSOptions.CredentialsKey()])
		assert.Equal(t,
			map[*models.Node]*models.Agent{nodeB: agentB},
			grouped[agentB.AWSOptions.CredentialsKey()])
	})

	t.Run("same role shares one group", func(t *testing.T) {
		t.Parallel()

		const roleARN = "arn:aws:iam::111111111111:role/pmm"
		nodeA, agentA := rdsExporter("a", "", roleARN)
		nodeB, agentB := rdsExporter("b", "", roleARN)

		grouped := groupRDSExporters(map[*models.Node]*models.Agent{nodeA: agentA, nodeB: agentB})

		require.Len(t, grouped, 1)
		assert.Len(t, grouped[agentA.AWSOptions.CredentialsKey()], 2)
	})

	t.Run("static keys group by access key", func(t *testing.T) {
		t.Parallel()

		nodeA, agentA := rdsExporter("a", "AKIAONE", "")
		nodeB, agentB := rdsExporter("b", "AKIATWO", "")

		grouped := groupRDSExporters(map[*models.Node]*models.Agent{nodeA: agentA, nodeB: agentB})

		require.Len(t, grouped, 2)
		assert.Contains(t, grouped, "AKIAONE")
		assert.Contains(t, grouped, "AKIATWO")
	})

	t.Run("ambient credentials share the empty key", func(t *testing.T) {
		t.Parallel()

		nodeA, agentA := rdsExporter("a", "", "")
		nodeB, agentB := rdsExporter("b", "", "")

		grouped := groupRDSExporters(map[*models.Node]*models.Agent{nodeA: agentA, nodeB: agentB})

		require.Len(t, grouped, 1)
		assert.Len(t, grouped[""], 2)
	})
}

func TestStateUpdaterVMAgentDeployment(t *testing.T) {
	const clientAgentID = "00000000-0000-4000-8000-000000000001"
	passwordFile := secrets.Path(secrets.VMPassword)
	testCases := []struct {
		name       string
		haEnabled  bool
		fileExists bool
		agentID    string
		want       vmAgentDeployment
	}{
		{name: "standalone, client agent", agentID: clientAgentID},
		{name: "standalone, server agent", agentID: models.PMMServerAgentID, want: vmAgentDeployment{isServerAgent: true}},
		{name: "HA, client agent", haEnabled: true, agentID: clientAgentID, want: vmAgentDeployment{haEnabled: true}},
		{name: "HA, server agent", haEnabled: true, agentID: models.PMMServerAgentID, want: vmAgentDeployment{haEnabled: true, isServerAgent: true}},
		{
			name: "HA, server agent, password file", haEnabled: true, fileExists: true, agentID: models.PMMServerAgentID,
			want: vmAgentDeployment{haEnabled: true, isServerAgent: true, passwordFile: passwordFile},
		},
		{
			name: "HA, client agent, password file", haEnabled: true, fileExists: true, agentID: clientAgentID,
			want: vmAgentDeployment{haEnabled: true},
		},
		{
			name: "standalone, client agent, password file", fileExists: true, agentID: clientAgentID,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			u := &StateUpdater{
				r:            &Registry{haService: haServiceStub{params: &models.HAParams{Enabled: tc.haEnabled}}},
				secretExists: func(name secrets.Name) bool { return tc.fileExists && name == secrets.VMPassword },
			}
			assert.Equal(t, tc.want, u.vmAgentDeployment(tc.agentID))
		})
	}
}

func TestCheckVaultSupported(t *testing.T) {
	t.Parallel()

	oldAgent := &models.Agent{AgentID: "old", AgentType: models.PMMAgentType, Version: new("3.9.1")}
	newAgent := &models.Agent{AgentID: "new", AgentType: models.PMMAgentType, Version: new("3.11.0")}
	withVault := &models.Agent{AgentType: models.MySQLdExporterType, VaultPath: new("secret/data/pmm")}
	withoutVault := &models.Agent{AgentType: models.MySQLdExporterType, Password: new(models.AgentPassword("p"))}

	require.NoError(t, checkVaultSupported(oldAgent, withoutVault))
	require.NoError(t, checkVaultSupported(newAgent, withVault))
	require.ErrorAs(t, checkVaultSupported(oldAgent, withVault), new(models.AgentNotSupportedError))
}

func TestRTAAgentRunnable(t *testing.T) {
	mysql := &models.Service{ServiceType: models.MySQLServiceType}
	mongo := &models.Service{ServiceType: models.MongoDBServiceType}
	postgres := &models.Service{ServiceType: models.PostgreSQLServiceType}
	rtaMySQL := &models.Agent{AgentType: models.RTAMySQLAgentType}
	rtaMongo := &models.Agent{AgentType: models.RTAMongoDBAgentType}
	rtaPostgres := &models.Agent{AgentType: models.RTAPostgreSQLAgentType}
	exporter := &models.Agent{AgentType: models.MySQLdExporterType}

	for _, tc := range []struct {
		name    string
		row     *models.Agent
		service *models.Service
		version string
		want    bool
	}{
		{name: "MySQL RTA on 3.10.1 is withheld", row: rtaMySQL, service: mysql, version: "3.10.1"},
		{name: "MySQL RTA on 3.11.0 is withheld", row: rtaMySQL, service: mysql, version: "3.11.0"},
		{name: "MySQL RTA on 3.12.0-rc is sent", row: rtaMySQL, service: mysql, version: "3.12.0-rc", want: true},
		{name: "MySQL RTA on 3.12.0 is sent", row: rtaMySQL, service: mysql, version: "3.12.0", want: true},
		{name: "MongoDB RTA on 3.6.0 is withheld", row: rtaMongo, service: mongo, version: "3.6.0"},
		{name: "MongoDB RTA on 3.9.1 is sent", row: rtaMongo, service: mongo, version: "3.9.1", want: true},
		{name: "PostgreSQL RTA on 3.10.1 is withheld", row: rtaPostgres, service: postgres, version: "3.10.1"},
		{name: "PostgreSQL RTA on 3.11.0 is withheld", row: rtaPostgres, service: postgres, version: "3.11.0"},
		{name: "PostgreSQL RTA on 3.12.0-rc is sent", row: rtaPostgres, service: postgres, version: "3.12.0-rc", want: true},
		{name: "other agents on 3.9.1 are sent", row: exporter, service: mysql, version: "3.9.1", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, rtaAgentRunnable(tc.row, tc.service, tc.version))
		})
	}
}

func TestRTAAgentConfigChangesWithSession(t *testing.T) {
	t.Parallel()

	// A stop and a start within one state update batch reach pmm-agent as a single SetState; the
	// session start time is what tells it to restart the agent, so that it reports a fresh status.
	mysql := &models.Service{ServiceID: "service-mysql", ServiceType: models.MySQLServiceType, Address: new("127.0.0.1"), Port: new(uint16(3306))}
	mongo := &models.Service{ServiceID: "service-mongo", ServiceType: models.MongoDBServiceType, Address: new("127.0.0.1"), Port: new(uint16(27017))}
	postgres := &models.Service{ServiceID: "service-postgres", ServiceType: models.PostgreSQLServiceType, Address: new("127.0.0.1"), Port: new(uint16(5432))}
	pmmAgentVersion := version.MustParse("3.12.0")
	firstStart := time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC)
	restart := firstStart.Add(500 * time.Millisecond)

	for _, tc := range []struct {
		name    string
		service *models.Service
		config  func(*models.Service, *models.Agent, *version.Parsed) *agentv1.SetStateRequest_BuiltinAgent
		typ     models.AgentType
	}{
		{name: "MySQL", service: mysql, config: rtaMySQLAgentConfig, typ: models.RTAMySQLAgentType},
		{name: "MongoDB", service: mongo, config: rtaMongoDBAgentConfig, typ: models.RTAMongoDBAgentType},
		{name: "PostgreSQL", service: postgres, config: rtaPostgreSQLAgentConfig, typ: models.RTAPostgreSQLAgentType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			row := &models.Agent{AgentID: "rta-1", AgentType: tc.typ, Username: new(models.AgentUsername("user")), CreatedAt: firstStart}
			before := tc.config(tc.service, row, pmmAgentVersion)

			row.CreatedAt = restart
			after := tc.config(tc.service, row, pmmAgentVersion)

			assert.Equal(t, timestamppb.New(restart), after.RtaSessionStartTime)
			assert.False(t, proto.Equal(before, after), "a new session must change the built-in agent parameters")
		})
	}
}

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

package victoriametrics

import (
	"slices"
	"strings"
	"testing"
	"time"

	config "github.com/percona/promconfig"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestAddScrapeConfigsExternalExporterOnPMMServerNode(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	q := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)).Querier

	// Each HA replica registers its PMM Server Node on the loopback address.
	exporters := make(map[string]string)
	for _, node := range []*models.Node{
		{NodeID: "ha-1", NodeType: models.ContainerNodeType, NodeName: "pmm-ha-1", Address: models.LocalhostAddr, IsPMMServerNode: true},
		{NodeID: "ha-2", NodeType: models.ContainerNodeType, NodeName: "pmm-ha-2", Address: models.LocalhostAddr, IsPMMServerNode: true},
		{NodeID: "client", NodeType: models.GenericNodeType, NodeName: "client", Address: "10.0.0.1"},
	} {
		require.NoError(t, q.Insert(node))

		service, err := models.AddNewService(q, models.ExternalServiceType, &models.AddDBMSServiceParams{
			ServiceName:   "external-" + node.NodeID,
			NodeID:        node.NodeID,
			ExternalGroup: "external",
		})
		require.NoError(t, err)

		exporter, err := models.CreateExternalExporter(q, &models.CreateExternalExporterParams{
			RunsOnNodeID: node.NodeID,
			ServiceID:    service.ServiceID,
			ListenPort:   9100,
		})
		require.NoError(t, err)
		exporters[node.NodeID] = exporter.AgentID
	}

	restore := models.PMMServerNodeID
	models.PMMServerNodeID = "ha-1"
	t.Cleanup(func() {
		models.PMMServerNodeID = restore
	})

	resolutions := &models.MetricsResolutions{HR: 5 * time.Second, MR: 10 * time.Second, LR: time.Minute}
	for _, leader := range []bool{true, false} {
		var cfg config.Config
		err := AddScrapeConfigs(logrus.WithField("test", t.Name()), &cfg, q, resolutions, nil, false, !leader)
		require.NoError(t, err)

		// Only the replica on a PMM Server Node reaches an exporter on that Node's loopback address.
		for nodeID, expected := range map[string]bool{
			"ha-1":   true,
			"ha-2":   false,
			"client": true,
		} {
			scraped := slices.ContainsFunc(cfg.ScrapeConfigs, func(sc *config.ScrapeConfig) bool {
				return strings.Contains(sc.JobName, exporters[nodeID])
			})
			assert.Equal(t, expected, scraped, "leader=%t node=%s", leader, nodeID)
		}
	}
}

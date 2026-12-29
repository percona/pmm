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

package server

import (
	"archive/zip"
	"bytes"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pmmapitests "github.com/percona/pmm/api-tests"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	"github.com/percona/pmm/api/server/v1/json/client/server_service"
)

func TestDownloadLogs(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	res, err := serverClient.Default.ServerService.Logs(&server_service.LogsParams{
		Context: pmmapitests.Context,
	}, &buf)
	require.NoError(t, err)
	require.NotNil(t, res)

	r := bytes.NewReader(buf.Bytes())
	zipR, err := zip.NewReader(r, r.Size())
	require.NoError(t, err)

	expected := []string{
		"clickhouse-server.log",
		"client/list.txt",
		"client/pmm-admin-version.txt",
		"client/pmm-agent-config.yaml",
		"client/pmm-agent-version.txt",
		"client/pmm-agent/pmm-agent.log",
		"client/status.json",
		"grafana.log",
		"installed.json",
		"nginx.conf",
		"nginx.log",
		"pmm-agent.log",
		"pmm-agent.yaml",
		"pmm-init.log",
		"pmm-managed.log",
		"pmm-ssl.conf",
		"pmm-version.txt",
		"pmm.conf",
		"pmm.ini",
		"postgresql.log",
		"prometheus.base.yml",
		"qan-api2.ini",
		"qan-api2.log",
		"supervisorctl_status.log",
		"supervisord.conf",
		"supervisord.log",
		"victoriametrics-promscrape.yml",
		"victoriametrics.ini",
		"victoriametrics.log",
		"victoriametrics_targets.json",
		"vmalert.ini",
		"vmalert.log",
		"vmproxy.ini",
		"vmproxy.log",
	}

	actual := make([]string, 0, len(zipR.File))
	for _, file := range zipR.File {
		// skip with dynamic IDs now @TODO use regex to match ~ "client/pmm-agent/NODE_EXPORTER 297b465c-a767-4bc5-809d-d394a83c7086.log"
		if strings.Contains(file.Name, "client/pmm-agent/") && file.Name != "client/pmm-agent/pmm-agent.log" {
			continue
		}

		// Present only once the collector ran.
		if file.Name == "otel-collector.log" {
			continue
		}

		actual = append(actual, file.Name)
	}

	sort.Strings(actual)
	assert.Equal(t, expected, actual)
}

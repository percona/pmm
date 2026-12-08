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

package main

import "os"

const (
	modeDir       os.FileMode = 0o755
	modeFile      os.FileMode = 0o644
	modeGroupFile os.FileMode = 0o664
	modeOwnerDir  os.FileMode = 0o700
	modeOwnerFile os.FileMode = 0o600
	// The setgid bit makes what is created in a shared directory take its group; Go does not read it from 0o2000.
	modeSharedDir = os.ModeSetgid | 0o770
)

type dirSpec struct {
	path string
	mode os.FileMode
}

// dataDirectories mirrors what the Docker image and its entrypoint expect to find under /srv.
var dataDirectories = []dirSpec{
	{dataDir, 0o775},
	{dataDir + "/backup", 0o775},
	{dataDir + "/clickhouse", 0o775},
	{dataDir + "/grafana", 0o775},
	{dataDir + "/grafana/plugins", 0o775},
	{dataDir + "/logs", 0o775},
	{dataDir + "/nginx", 0o775},
	{dataDir + "/prometheus", 0o775},
	{dataDir + "/prometheus/rules", 0o775},
	{dataDir + "/victoriametrics", 0o775},
	{dataDir + "/victoriametrics/data", 0o775},
	{dataDir + "/tmp", 0o775},
	{dataDir + "/pmm-agent", 0o775},
	{dataDir + "/extensions", modeSharedDir},
	{"/etc/supervisord.d", 0o775},
	{"/etc/nginx/conf.d", 0o775},
	{"/etc/nginx/extensions.d", 0o775},
	{"/etc/nginx/ssl", 0o775},
	{"/etc/grafana", 0o755},
	{"/usr/share/pmm-server/static", 0o775},
	{"/usr/share/pmm-server/maintenance", 0o775},
	{"/var/lib/grafana", 0o755},
	{"/var/lib/clickhouse", 0o755},
	{"/var/log/clickhouse-server", 0o755},
	{"/var/log/nginx", 0o755},
	{"/etc/clickhouse-server", 0o775},
	{"/etc/clickhouse-client", 0o755},
}

// ownedPaths are handed to the service user recursively. /srv is not among them: it can hold the whole
// monitoring history, and everything in it already belongs to the service user.
var ownedPaths = []string{
	"/etc/supervisord.d",
	"/etc/nginx",
	"/etc/grafana",
	"/etc/clickhouse-server",
	"/etc/clickhouse-client",
	"/etc/victoriametrics-promscrape.yml",
	"/usr/share/pmm-server",
	"/usr/share/pmm-ui",
	"/usr/share/percona-dashboards",
	"/usr/share/grafana",
	"/usr/share/licenses/percona-grafana",
	"/usr/share/doc/percona-grafana",
	"/var/lib/grafana",
	"/var/lib/clickhouse",
	"/var/log/clickhouse-server",
	"/var/log/nginx",
	"/usr/local/percona",
	"/usr/sbin/grafana",
	"/usr/sbin/grafana-server",
	"/usr/bin/grafana-cli",
}

// linkedBinaries are the bundled programs that load shared libraries from the host.
var linkedBinaries = []string{
	"/usr/sbin/nginx",
	"/usr/pgsql-18/bin/postgres",
	"/usr/pgsql-18/bin/initdb",
	"/usr/pgsql-18/bin/psql",
	"/usr/pgsql-18/bin/pg_ctl",
}

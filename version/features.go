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

package version

// FeatureVersion represents a minimum version feature being supported.
type FeatureVersion *Parsed

// Features list.
var (
	NodeExporterNewTLSConfig      FeatureVersion = MustParse("3.0.0-0")
	MysqlExporterV0_17_2          FeatureVersion = MustParse("3.2.0-0")
	MysqlExporterPluginCollector  FeatureVersion = MustParse("2.36.0-0")
	NomadAgentSupportVersion      FeatureVersion = MustParse("3.2.0-0")
	MongoDBRtaAgentSupportVersion FeatureVersion = MustParse("3.7.0-0")
	// MySQLRtaAgentSupportVersion is the first pmm-agent release with the MySQL RTA collector.
	MySQLRtaAgentSupportVersion FeatureVersion = MustParse("3.12.0-0")
	// PostgreSQLRtaAgentSupportVersion is the first release that ships the PostgreSQL RTA collector.
	PostgreSQLRtaAgentSupportVersion FeatureVersion = MustParse("3.12.0-0")

	// NodeExporterV1_8 is the first pmm-agent shipping node_exporter 1.8, the oldest build that knows
	// every collector we may have to disable explicitly. In pmm-agent 2.x, which ships 1.4.0, flags
	// such as "--no-collector.watchdog" do not exist and would make the exporter exit.
	NodeExporterV1_8 FeatureVersion = MustParse("3.0.0-0")
	// NodeExporterV1_13 is the first pmm-agent shipping node_exporter 1.13, which enables bcachefs, dmmultipath
	// and kernel_hung on its own. Older builds do not know "--no-collector." flags for them and would exit.
	NodeExporterV1_13 FeatureVersion = MustParse("3.13.0-0")
)

// IsFeatureSupported checks if the feature is supported by the version.
func (p *Parsed) IsFeatureSupported(f FeatureVersion) bool {
	return !p.Less(f)
}

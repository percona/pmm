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
	"sort"

	"github.com/AlekSi/pointer"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/version"
)

// valkeyExporterConfig returns the desired configuration of the valkey_exporter process.
func valkeyExporterConfig(node *models.Node, service *models.Service, exporter *models.Agent, redactMode redactMode,
	pmmAgentVersion *version.Parsed,
) *agentv1.SetStateRequest_AgentProcess {
	listenAddress := getExporterListenAddress(node, exporter)
	tdp := exporter.TemplateDelimiters(service)
	args := []string{
		"--web.listen-address=" + listenAddress + ":" + tdp.Left + " .listen_port " + tdp.Right,
		"--include-config-metrics",
		"--include-system-metrics",
	}

	if exporter.ExporterOptions.MetricsPath != "" {
		args = append(args, "--web.telemetry-path="+exporter.ExporterOptions.MetricsPath)
	}

	textFiles := exporter.Files()
	if exporter.TLS {
		if exporter.TLSSkipVerify {
			args = append(args, "--skip-tls-verification")
		}

		// The flag names come from oliver006/redis_exporter, shipped as valkey_exporter;
		// all four have been stable since v1.72.1, the build the first Valkey release used.
		if _, ok := textFiles[models.TLSCaFileName]; ok {
			args = append(args, "--tls-ca-cert-file="+textFileRef(tdp, models.TLSCaFileName))
		}

		// The exporter's validateTLSClientConfig calls log.Fatal on half a pair, so neither
		// flag is emitted unless both files were actually shipped.
		_, hasCert := textFiles[models.TLSCertFileName]
		_, hasKey := textFiles[models.TLSKeyFileName]

		if hasCert && hasKey {
			args = append(args,
				"--tls-client-cert-file="+textFileRef(tdp, models.TLSCertFileName),
				"--tls-client-key-file="+textFileRef(tdp, models.TLSKeyFileName))
		}
	}

	dsnParams := models.DSNParams{}
	connectionTimeout := exporter.EffectiveDialTimeout()

	addr := exporter.DSN(service, dsnParams, tdp, pmmAgentVersion)
	// Env rather than --basic-auth-password keeps the password out of the process list.
	env := []string{
		"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
		"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=" + exporter.GetAgentPassword(),
	}
	if socket := pointer.GetString(service.Socket); socket != "" {
		// valkey_exporter dials a unix:// address as a bare path, so credentials go through its environment.
		addr = "unix://" + socket
		env = append(env,
			"REDIS_USER="+exporter.Username.Reveal(),
			"REDIS_PASSWORD="+exporter.Password.Reveal(),
		)
	}

	args = append(args, "--redis.addr="+addr)
	args = append(args, "--connection-timeout="+connectionTimeout.String())
	// valkey_exporter parses flags with the stdlib flag package, which rejects --log.level
	// and has no fatal level.
	args = withLogLevelFlag(args, "--log-level", exporter.LogLevel, pmmAgentVersion, false)
	sort.Strings(args)

	res := &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_VALKEY_EXPORTER,
		TemplateLeftDelim:  tdp.Left,
		TemplateRightDelim: tdp.Right,
		Args:               args,
		Env:                env,
		TextFiles:          textFiles,
	}
	if redactMode != exposeSecrets {
		res.RedactWords = redactWords(exporter)
	}
	return res
}

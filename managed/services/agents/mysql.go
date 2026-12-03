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
	"bytes"
	"fmt"
	"math"
	"sort"
	"text/template"
	"time"

	"github.com/AlekSi/pointer"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/collectors"
	"github.com/percona/pmm/version"
)

const cloudDialTimeout = 5 * time.Second

// mysqldExporterConfig returns desired configuration of mysqld_exporter process.
// The node argument is the pmm-agent's Node, serviceNode is the monitored Service's Node.
func mysqldExporterConfig(
	node *models.Node,
	serviceNode *models.Node,
	service *models.Service,
	exporter *models.Agent,
	redactMode redactMode,
	pmmAgentVersion *version.Parsed,
) (*agentv1.SetStateRequest_AgentProcess, error) {
	listenAddress := getExporterListenAddress(node, exporter)
	tdp := exporter.TemplateDelimiters(service)

	args := []string{
		// LR
		"--collect.binlog_size",
		"--collect.engine_tokudb_status",
		"--collect.global_variables",
		"--collect.heartbeat",
		"--collect.info_schema.clientstats",
		"--collect.info_schema.userstats",
		"--collect.perf_schema.eventsstatements",
		"--collect.perf_schema.memory_events",
		"--collect.custom_query.lr",

		// MR
		"--collect.engine_innodb_status",
		"--collect.info_schema.innodb_cmp",
		"--collect.info_schema.innodb_cmpmem",
		"--collect.info_schema.processlist",
		"--collect.info_schema.query_response_time",
		"--collect.perf_schema.eventswaits",
		"--collect.perf_schema.file_events",
		"--collect.slave_status",
		"--collect.custom_query.mr",

		// HR
		"--collect.global_status",
		"--collect.info_schema.innodb_metrics",
		"--collect.custom_query.hr",
		"--collect.standard.go",
		"--collect.standard.process",

		"--collect.custom_query.lr.directory=" + pathsBase(pmmAgentVersion, tdp.Left, tdp.Right) + "/collectors/custom-queries/mysql/low-resolution",
		"--collect.custom_query.mr.directory=" + pathsBase(pmmAgentVersion, tdp.Left, tdp.Right) + "/collectors/custom-queries/mysql/medium-resolution",
		"--collect.custom_query.hr.directory=" + pathsBase(pmmAgentVersion, tdp.Left, tdp.Right) + "/collectors/custom-queries/mysql/high-resolution",

		"--exporter.max-idle-conns=3",
		"--exporter.max-open-conns=3",
		"--exporter.conn-max-lifetime=55s",
		"--web.listen-address=" + listenAddress + ":" + tdp.Left + " .listen_port " + tdp.Right,
	}

	if pmmAgentVersion.IsFeatureSupported(version.MysqlExporterPluginCollector) {
		args = append(args, "--collect.plugins")
	}

	if !pmmAgentVersion.IsFeatureSupported(version.MysqlExporterV0_17_2) {
		args = append(args, "--exporter.global-conn-pool")
	}

	if exporter.IsMySQLTablestatsGroupEnabled() {
		// keep in sync with Prometheus scrape configs generator
		tablestatsGroup := []string{
			// LR
			"--collect.info_schema.innodb_tablespaces",
			"--collect.auto_increment.columns",
			"--collect.info_schema.tables",
			"--collect.info_schema.tablestats",
			"--collect.perf_schema.indexiowaits",
			"--collect.perf_schema.tableiowaits",
			"--collect.perf_schema.file_instances",

			// MR
			"--collect.perf_schema.tablelocks",
		}
		args = append(args, tablestatsGroup...)
	}

	args = collectors.FilterOutCollectors("--collect.", args, exporter.ExporterOptions.DisabledCollectors)

	if exporter.ExporterOptions.MetricsPath != "" {
		args = append(args, "--web.telemetry-path="+exporter.ExporterOptions.MetricsPath)
	}

	textFiles := exporter.Files()
	if textFiles != nil && !pmmAgentVersion.IsFeatureSupported(version.MysqlExporterV0_17_2) {
		for k := range textFiles {
			switch k {
			case models.TLSCaFileName:
				args = append(args, "--mysql.ssl-ca-file="+textFileRef(tdp, models.TLSCaFileName))
			case models.TLSCertFileName:
				args = append(args, "--mysql.ssl-cert-file="+textFileRef(tdp, models.TLSCertFileName))
			case models.TLSKeyFileName:
				args = append(args, "--mysql.ssl-key-file="+textFileRef(tdp, models.TLSKeyFileName))
			default:
				continue
			}
		}
	}

	// Only pass the skip-verify flag when TLS is actually enabled.
	if exporter.TLS && exporter.TLSSkipVerify {
		if pmmAgentVersion.IsFeatureSupported(version.MysqlExporterV0_17_2) {
			args = append(args, "--tls.insecure-skip-verify")
		} else {
			args = append(args, "--mysql.ssl-skip-verify")
		}
	}

	args = withLogLevel(args, exporter.LogLevel, pmmAgentVersion, false)

	sort.Strings(args)

	res := &agentv1.SetStateRequest_AgentProcess{
		Type:               inventoryv1.AgentType_AGENT_TYPE_MYSQLD_EXPORTER,
		TemplateLeftDelim:  tdp.Left,
		TemplateRightDelim: tdp.Right,
		Args:               args,
		TextFiles:          textFiles,
	}

	connectionTimeout := dbExporterDialTimeout(serviceNode, exporter)

	if pmmAgentVersion.IsFeatureSupported(version.MysqlExporterV0_17_2) {
		if textFiles == nil {
			textFiles = make(map[string]string)
		}
		res.TextFiles = textFiles

		cfg, err := buildMyCnfConfig(service, exporter, textFiles, connectionTimeout, pmmAgentVersion)
		if err != nil {
			return nil, err
		}
		res.TextFiles["myCnf"] = cfg
		res.Args = append(res.Args, "--config.my-cnf="+tdp.Left+" .TextFiles.myCnf "+tdp.Right)

		err = ensureAuthParams(exporter, res, pmmAgentVersion, version.MysqlExporterV0_17_2, true)
		if err != nil {
			return nil, err
		}
	} else {
		env := []string{
			"DATA_SOURCE_NAME=" + exporter.DSN(service, models.DSNParams{DialTimeout: connectionTimeout, Database: "", MySQLTimeZone: true}, nil, pmmAgentVersion),
			"HTTP_AUTH=pmm:" + exporter.GetAgentPassword(),
		}
		res.Env = env
	}

	if redactMode != exposeSecrets {
		res.RedactWords = redactWords(exporter)
	}
	return res, nil
}

// dbExporterDialTimeout returns the dial timeout of mysqld_exporter and postgres_exporter, used by both the
// exporter process and its connection check. An explicit timeout wins; otherwise Services on RDS and Azure Nodes
// get cloudDialTimeout, and all others (or a nil serviceNode) the regular default. The result is rounded up to
// whole seconds.
func dbExporterDialTimeout(serviceNode *models.Node, exporter *models.Agent) time.Duration {
	timeout := exporter.EffectiveDialTimeout()
	if exporter.ExporterOptions.ConnectionTimeout == nil && serviceNode != nil &&
		(serviceNode.NodeType == models.RemoteRDSNodeType || serviceNode.NodeType == models.RemoteAzureDatabaseNodeType) {
		timeout = cloudDialTimeout
	}

	return roundUpToSecond(timeout)
}

func roundUpToSecond(timeout time.Duration) time.Duration {
	return time.Second * time.Duration(max(1, int(math.Ceil(timeout.Seconds()))))
}

// qanMySQLPerfSchemaAgentConfig returns desired configuration of qan-mysql-perfschema built-in agent.
func qanMySQLPerfSchemaAgentConfig(service *models.Service, agent *models.Agent, pmmAgentVersion *version.Parsed) *agentv1.SetStateRequest_BuiltinAgent {
	tdp := agent.TemplateDelimiters(service)

	return &agentv1.SetStateRequest_BuiltinAgent{
		Type:                   inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_PERFSCHEMA_AGENT,
		Dsn:                    agent.DSN(service, models.DSNParams{DialTimeout: time.Second, Database: ""}, nil, pmmAgentVersion),
		MaxQueryLength:         agent.QANOptions.MaxQueryLength,
		DisableQueryExamples:   agent.QANOptions.QueryExamplesDisabled,
		DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
		TextFiles: &agentv1.TextFiles{
			Files:              agent.Files(),
			TemplateLeftDelim:  tdp.Left,
			TemplateRightDelim: tdp.Right,
		},
		TlsSkipVerify: agent.TLSSkipVerify,
	}
}

// qanMySQLSlowlogAgentConfig returns desired configuration of qan-mysql-slowlog built-in agent.
func qanMySQLSlowlogAgentConfig(service *models.Service, agent *models.Agent, pmmAgentVersion *version.Parsed) *agentv1.SetStateRequest_BuiltinAgent {
	tdp := agent.TemplateDelimiters(service)

	return &agentv1.SetStateRequest_BuiltinAgent{
		Type:                   inventoryv1.AgentType_AGENT_TYPE_QAN_MYSQL_SLOWLOG_AGENT,
		Dsn:                    agent.DSN(service, models.DSNParams{DialTimeout: time.Second, Database: ""}, nil, pmmAgentVersion),
		MaxQueryLength:         agent.QANOptions.MaxQueryLength,
		DisableQueryExamples:   agent.QANOptions.QueryExamplesDisabled,
		DisableCommentsParsing: agent.QANOptions.CommentsParsingDisabled,
		MaxQueryLogSize:        agent.QANOptions.MaxQueryLogSize,
		TextFiles: &agentv1.TextFiles{
			Files:              agent.Files(),
			TemplateLeftDelim:  tdp.Left,
			TemplateRightDelim: tdp.Right,
		},
		TlsSkipVerify: agent.TLSSkipVerify,
	}
}

// rtaMySQLAgentConfig returns desired configuration of rta-mysql-agent RTA agent.
func rtaMySQLAgentConfig(service *models.Service, agent *models.Agent, pmmAgentVersion *version.Parsed) *agentv1.SetStateRequest_BuiltinAgent {
	tdp := agent.TemplateDelimiters(service)

	apiRTAOptions := &inventoryv1.RTAOptions{}
	if agent.RTAOptions.CollectInterval != nil {
		apiRTAOptions.CollectInterval = durationpb.New(*agent.RTAOptions.CollectInterval)
	}

	return &agentv1.SetStateRequest_BuiltinAgent{
		Type:                inventoryv1.AgentType_AGENT_TYPE_RTA_MYSQL_AGENT,
		Dsn:                 agent.DSN(service, models.DSNParams{DialTimeout: time.Second, Database: ""}, nil, pmmAgentVersion),
		RtaOptions:          apiRTAOptions,
		ServiceId:           service.ServiceID,
		ServiceName:         service.ServiceName,
		RtaSessionStartTime: timestamppb.New(agent.CreatedAt),
		TextFiles: &agentv1.TextFiles{
			Files:              agent.Files(),
			TemplateLeftDelim:  tdp.Left,
			TemplateRightDelim: tdp.Right,
		},
		TlsSkipVerify: agent.TLSSkipVerify,
	}
}

// https://dev.mysql.com/doc/refman/8.4/en/mysql-command-options.html
// https://dev.mysql.com/doc/refman/8.4/en/connection-options.html#encrypted-connection-options
const myCnfTemplate = `[client]
{{if .Host}}host={{ .Host }}{{end}}
{{if .Port}}port={{ .Port }}{{end}}
{{if .User}}user={{ .User }}{{end}}
{{if .Password}}password={{ .Password }}{{end}}
{{if .Socket}}socket={{ .Socket }}{{end}}
{{if .ConnectTimeout}}connect_timeout={{ .ConnectTimeout }}{{end}}
{{if .CaFile}}ssl-ca={{ .CaFile }}{{end}}
{{if .CertFile}}ssl-cert={{ .CertFile }}{{end}}
{{if .KeyFile}}ssl-key={{ .KeyFile }}{{end}}
{{if .EnableClearTextPassword}}enable-cleartext-plugin{{end}}
{{if .TimeZone}}time_zone={{ .TimeZone }}{{end}}
`

// buildMyCnfConfig builds my.cnf configuration for MySQL connection.
func buildMyCnfConfig(
	service *models.Service,
	agent *models.Agent,
	files map[string]string,
	connectTimeout time.Duration,
	pmmAgentVersion *version.Parsed,
) (string, error) {
	tmpl, err := template.New("myCnf").Parse(myCnfTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse myCnf template: %w", err)
	}
	tdp := agent.TemplateDelimiters(service)

	var configBuffer bytes.Buffer
	myCnfParams := struct {
		User                    string
		Password                string
		Socket                  string
		Host                    string
		Port                    int
		ConnectTimeout          int
		CaFile                  string
		CertFile                string
		KeyFile                 string
		EnableClearTextPassword bool
		TimeZone                string
		MyCnfPath               string
	}{
		User:           agent.Username.Reveal(),
		Password:       agent.Password.Reveal(),
		Host:           pointer.GetString(service.Address),
		Port:           int(pointer.GetUint16(service.Port)),
		ConnectTimeout: max(1, int(connectTimeout.Seconds())),
	}

	if files[models.TLSCaFileName] != "" {
		myCnfParams.CaFile = textFileRef(tdp, models.TLSCaFileName)
	}
	if files[models.TLSCertFileName] != "" {
		myCnfParams.CertFile = textFileRef(tdp, models.TLSCertFileName)
	}
	if files[models.TLSKeyFileName] != "" {
		myCnfParams.KeyFile = textFileRef(tdp, models.TLSKeyFileName)
	}

	if service.Socket != nil {
		myCnfParams.Socket = *service.Socket
	}

	if agent.MySQLOptions.ExtraDSNParams != nil {
		if val, ok := agent.MySQLOptions.ExtraDSNParams["allowCleartextPasswords"]; ok && (val == "1" || val == "true") {
			myCnfParams.EnableClearTextPassword = true
		}
		if tz, ok := agent.MySQLOptions.ExtraDSNParams["time_zone"]; ok && tz != "" &&
			pmmAgentVersion.IsFeatureSupported(version.MysqlExporterTimeZone) {
			// Only emit the key for exporters that recognize it; older ones on the
			// my.cnf path drop it silently (go-ini), so writing it would be a no-op.
			// Double-quote the value so the exporter's go-ini my.cnf parser
			// strips only the outer quotes and keeps the inner ones the
			// driver needs for SET time_zone='...'.
			myCnfParams.TimeZone = fmt.Sprintf(`"%s"`, tz)
		}
	}
	err = tmpl.Execute(&configBuffer, myCnfParams)
	if err != nil {
		return "", fmt.Errorf("failed to execute myCnf template: %w", err)
	}

	return configBuffer.String(), nil
}

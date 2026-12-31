// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package management

import (
	"fmt"
	"time"

	"github.com/percona/pmm/admin/agentlocal"
	"github.com/percona/pmm/admin/commands"
	"github.com/percona/pmm/admin/pkg/flags"
	"github.com/percona/pmm/api/management/v1/json/client"
	mservice "github.com/percona/pmm/api/management/v1/json/client/management_service"
)

var addProxySQLResultT = commands.ParseTemplate(`
ProxySQL Service added.
Service ID  : {{ .Service.ServiceID }}
Service name: {{ .Service.ServiceName }}
`)

type addProxySQLResult struct {
	Service *mservice.AddServiceOKBodyProxysqlService `json:"service"`
}

func (res *addProxySQLResult) Result() {}

func (res *addProxySQLResult) String() string {
	return commands.RenderTemplate(addProxySQLResultT, res)
}

// AddProxySQLCommand is used by Kong for CLI flags and commands.
type AddProxySQLCommand struct {
	AddCommonFlags
	flags.MetricsModeFlags
	flags.LogLevelFatalFlags

	ServiceName         string            `name:"name" arg:"" default:"${hostname}-proxysql" help:"Service name (autodetected default: ${hostname}-proxysql)"`
	Address             string            `arg:"" optional:"" help:"ProxySQL address and port (default: 127.0.0.1:6032)"`
	Socket              string            `help:"Path to ProxySQL socket"`
	NodeID              string            `help:"Node ID (default is autodetected)"`
	PMMAgentID          string            `help:"The pmm-agent identifier which runs this instance (default is autodetected)"`
	Username            string            `default:"admin" help:"ProxySQL username"`
	Password            string            `default:"admin" help:"ProxySQL password"`
	AgentPassword       string            `help:"Custom password for /metrics endpoint"`
	CredentialsSource   string            `type:"existingfile" help:"Credentials provider"`
	Environment         string            `help:"Environment name"`
	Cluster             string            `help:"Cluster name"`
	ReplicationSet      string            `help:"Replication set name"`
	CustomLabels        map[string]string `mapsep:"," help:"Custom user-assigned labels"`
	SkipConnectionCheck bool              `help:"Skip connection check"`
	TLS                 bool              `negatable:"" help:"Use TLS to connect to the database"`
	TLSSkipVerify       bool              `negatable:"" help:"Skip TLS certificate verification"`
	TLSCaFile           string            `name:"tls-ca" help:"Path to certificate authority certificate file"`
	TLSCertFile         string            `name:"tls-cert" help:"Path to client certificate file"`
	TLSKeyFile          string            `name:"tls-key" help:"Path to client key file"`
	DisableCollectors   []string          `help:"Comma-separated list of collector names to exclude from exporter"`
	ExposeExporter      bool              `negatable:"" name:"expose-exporter" help:"Optionally expose the address of the exporter publicly on 0.0.0.0"`
	ConnectionTimeout   *time.Duration    `placeholder:"DURATION" help:"Connection timeout to use for exporter (e.g. 1s, 1.5s)"`
}

// GetServiceName returns the service name for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) GetServiceName() string {
	return cmd.ServiceName
}

// GetAddress returns the address for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) GetAddress() string {
	return cmd.Address
}

// GetDefaultAddress returns the default address for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) GetDefaultAddress() string {
	return "127.0.0.1:6032"
}

// GetSocket returns the socket for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) GetSocket() string {
	return cmd.Socket
}

// GetCredentials returns the credentials for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) GetCredentials() error {
	creds, err := commands.ReadFromSource(cmd.CredentialsSource)
	if err != nil {
		return fmt.Errorf("%w", err)
	}

	cmd.AgentPassword = creds.AgentPassword
	cmd.Password = creds.Password
	cmd.Username = creds.Username

	return nil
}

// RunCmd runs the command for AddProxySQLCommand.
func (cmd *AddProxySQLCommand) RunCmd() (commands.Result, error) {
	customLabels := commands.ParseKeyValuePair(&cmd.CustomLabels)

	var (
		err                    error
		tlsCa, tlsCert, tlsKey string
	)
	if cmd.TLS {
		tlsCa, err = commands.ReadFile(cmd.TLSCaFile)
		if err != nil {
			return nil, err
		}

		tlsCert, err = commands.ReadFile(cmd.TLSCertFile)
		if err != nil {
			return nil, err
		}

		tlsKey, err = commands.ReadFile(cmd.TLSKeyFile)
		if err != nil {
			return nil, err
		}
	}

	if cmd.PMMAgentID == "" || cmd.NodeID == "" {
		status, err := agentlocal.GetStatus(agentlocal.DoNotRequestNetworkInfo)
		if err != nil {
			return nil, err
		}
		if cmd.PMMAgentID == "" {
			cmd.PMMAgentID = status.AgentID
		}
		if cmd.NodeID == "" {
			cmd.NodeID = status.NodeID
		}
	}

	serviceName, socket, host, port, err := processGlobalAddFlagsWithSocket(cmd, cmd.AddCommonFlags)
	if err != nil {
		return nil, err
	}

	if cmd.CredentialsSource != "" {
		err := cmd.GetCredentials()
		if err != nil {
			return nil, fmt.Errorf("failed to retrieve credentials from %s: %w", cmd.CredentialsSource, err)
		}
	}

	params := &mservice.AddServiceParams{
		Body: mservice.AddServiceBody{
			Proxysql: &mservice.AddServiceParamsBodyProxysql{
				NodeID:         cmd.NodeID,
				ServiceName:    serviceName,
				Address:        host,
				Socket:         socket,
				Port:           int64(port),
				ExposeExporter: cmd.ExposeExporter,
				PMMAgentID:     cmd.PMMAgentID,
				Environment:    cmd.Environment,
				Cluster:        cmd.Cluster,
				ReplicationSet: cmd.ReplicationSet,
				Username:       cmd.Username,
				Password:       cmd.Password,
				AgentPassword:  cmd.AgentPassword,

				CustomLabels:        *customLabels,
				SkipConnectionCheck: cmd.SkipConnectionCheck,
				TLS:                 cmd.TLS,
				TLSSkipVerify:       cmd.TLSSkipVerify,
				TLSCa:               tlsCa,
				TLSCert:             tlsCert,
				TLSKey:              tlsKey,
				MetricsMode:         cmd.MetricsMode.EnumValue(),
				DisableCollectors:   commands.ParseDisableCollectors(cmd.DisableCollectors),
				LogLevel:            cmd.LogLevel.EnumValue(),
				ConnectionTimeout:   commands.DurationString(cmd.ConnectionTimeout),
			},
		},
		Context: commands.Ctx,
	}
	resp, err := client.Default.ManagementService.AddService(params)
	if err != nil {
		return nil, err
	}

	return &addProxySQLResult{
		Service: resp.Payload.Proxysql.Service,
	}, nil
}

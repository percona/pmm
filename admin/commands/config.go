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

package commands

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/admin/pkg/flags"
)

type configResult struct {
	Warning string `json:"warning"`
	Output  string `json:"output"`
}

func (res *configResult) Result() {}

func (res *configResult) String() string {
	s := res.Output
	if res.Warning != "" {
		s = res.Warning + "\n" + s
	}
	return s
}

// ConfigCommand is used by Kong for CLI flags and commands.
type ConfigCommand struct {
	flags.MetricsModeFlags
	flags.LogLevelFatalFlags

	NodeAddress       string   `arg:"" default:"${nodeIp}" help:"Node address (autodetected, default: ${nodeIp})"`
	NodeType          string   `arg:"" enum:"generic,container" default:"${nodeTypeDefault}" help:"Node type. One of: [${enum}]. Default: ${default}"`
	NodeName          string   `arg:"" default:"${hostname}" help:"Node name (autodetected, default: ${hostname})"`
	NodeModel         string   `help:"Node model"`
	Region            string   `help:"Node region"`
	Az                string   `help:"Node availability zone"`
	AgentPassword     string   `help:"Custom password for /metrics endpoint"`
	Force             bool     `help:"Register the Node even if this pmm-agent is registered, removing any existing Node with that name and its Services and Agents"`
	DisableCollectors []string `help:"Comma-separated list of collector names to exclude from exporter"`
	CustomLabels      string   `placeholder:"KEY=VALUE,KEY=VALUE,..." help:"Custom user-assigned labels"`
	BasePath          string   `name:"paths-base" help:"Base path where all binaries, tools and collectors of PMM client are located"`
	LogLinesCount     uint     `help:"Take and return N most recent log lines in logs.zip for each: server, every configured exporters and agents" default:"1024"`

	// Forwarded to `pmm-agent setup`, which has to read the configuration file to tell whether this Node
	// is already registered. Without the key an encrypted file reads exactly like a damaged one.
	ConfigFileKeyFile     string `help:"Path to the key file used to encrypt/decrypt the pmm-agent configuration file" env:"PMM_AGENT_CONFIG_FILE_KEY_FILE"`
	ConfigFileKeyPassword string `help:"Password for the key file (if required)" env:"PMM_AGENT_CONFIG_FILE_KEY_PASSWORD"`
}

func (cmd *ConfigCommand) args(globals *flags.GlobalFlags) ([]string, bool) {
	port := globals.ServerURL.Port()
	if port == "" {
		port = "443"
	}

	var switchedToTLS bool
	var res []string

	if globals.ServerURL.Scheme == "http" {
		port = "443"
		switchedToTLS = true
		globals.SkipTLSCertificateCheck = true
	}

	res = append(res, fmt.Sprintf("--server-address=%s:%s", globals.ServerURL.Hostname(), port))

	if globals.ServerURL.User != nil {
		res = append(res, "--server-username="+globals.ServerURL.User.Username())
		password, ok := globals.ServerURL.User.Password()
		if ok {
			res = append(res, "--server-password="+password)
		}
	}

	if globals.PMMAgentListenPort != 0 {
		res = append(res, fmt.Sprintf("--listen-port=%d", globals.PMMAgentListenPort))
	}

	if globals.SkipTLSCertificateCheck {
		res = append(res, "--server-insecure-tls")
	}

	if cmd.LogLevel != "" {
		res = append(res, fmt.Sprintf("--log-level=%s", cmd.LogLevel))
	}
	if globals.EnableDebug {
		res = append(res, "--debug")
	}
	if globals.EnableTrace {
		res = append(res, "--trace")
	}

	if cmd.LogLinesCount > 0 {
		res = append(res, fmt.Sprintf("--log-lines-count=%d", cmd.LogLinesCount))
	}

	// Before `setup`: this is pmm-agent's own flag, not the subcommand's. The key file password is not
	// passed here - RunCmd hands it over in the environment, out of the argv every local user can read.
	if cmd.ConfigFileKeyFile != "" {
		res = append(res, "--config-file-key-file="+cmd.ConfigFileKeyFile)
	}

	res = append(res, "setup")
	if cmd.NodeModel != "" {
		res = append(res, "--node-model="+cmd.NodeModel)
	}
	if cmd.Region != "" {
		res = append(res, "--region="+cmd.Region)
	}
	if cmd.Az != "" {
		res = append(res, "--az="+cmd.Az)
	}
	if cmd.Force {
		res = append(res, "--force")
	}

	if cmd.MetricsMode != "" {
		res = append(res, fmt.Sprintf("--metrics-mode=%s", cmd.MetricsMode))
	}

	if len(cmd.DisableCollectors) != 0 {
		res = append(res, "--disable-collectors="+strings.Join(cmd.DisableCollectors, ","))
	}

	if cmd.CustomLabels != "" {
		res = append(res, "--custom-labels="+cmd.CustomLabels)
	}

	if cmd.BasePath != "" {
		res = append(res, "--paths-base="+cmd.BasePath)
	}

	if cmd.AgentPassword != "" {
		res = append(res, "--agent-password="+cmd.AgentPassword)
	}

	res = append(res, cmd.NodeAddress, cmd.NodeType, cmd.NodeName)

	return res, switchedToTLS
}

// redactPasswords returns a copy of a pmm-agent command line that is safe to log.
func redactPasswords(args []string) []string {
	res := slices.Clone(args)
	for i, arg := range res {
		for _, flag := range []string{"--server-password=", "--agent-password="} {
			if strings.HasPrefix(arg, flag) {
				res[i] = flag + "***"
			}
		}
	}

	return res
}

// RunCmd runs config command.
func (cmd *ConfigCommand) RunCmd(globals *flags.GlobalFlags) (Result, error) {
	args, switchedToTLS := cmd.args(globals)
	c := exec.Command("pmm-agent", args...) //nolint:gosec
	// The environment, rather than the argv `ps` shows to every local user and the line below logs.
	if cmd.ConfigFileKeyPassword != "" {
		c.Env = append(os.Environ(), "PMM_AGENT_CONFIG_FILE_KEY_PASSWORD="+cmd.ConfigFileKeyPassword)
	}
	logrus.Debugf("Running: %s", strings.Join(redactPasswords(c.Args), " "))
	b, err := c.Output() // hide pmm-agent's stderr logging
	res := &configResult{
		Output: strings.TrimSpace(string(b)),
	}
	if switchedToTLS {
		res.Warning = `Warning: PMM Server requires TLS communications with client.`
	}
	return res, err
}

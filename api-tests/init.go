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

// Package apitests contains PMM Server API tests.
package apitests

import (
	"context"
	"flag"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v6"
	"github.com/go-openapi/runtime"
	httptransport "github.com/go-openapi/runtime/client"
	"github.com/sirupsen/logrus"
	"golang.org/x/sys/unix"

	accesscontrolClient "github.com/percona/pmm/api/accesscontrol/v1beta1/json/client"
	actionsClient "github.com/percona/pmm/api/actions/v1/json/client"
	advisorClient "github.com/percona/pmm/api/advisors/v1/json/client"
	alertingClient "github.com/percona/pmm/api/alerting/v1/json/client"
	backupsClient "github.com/percona/pmm/api/backup/v1/json/client"
	inventoryClient "github.com/percona/pmm/api/inventory/v1/json/client"
	logsClient "github.com/percona/pmm/api/logs/v1/json/client"
	managementClient "github.com/percona/pmm/api/management/v1/json/client"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	userClient "github.com/percona/pmm/api/user/v1/json/client"
	"github.com/percona/pmm/utils/apitransport"
	"github.com/percona/pmm/utils/servererror"
)

//nolint:gochecknoglobals
var (
	// Context is canceled on SIGTERM or SIGINT. Tests should cleanup and exit.
	Context context.Context

	// BaseURL contains PMM Server base URL like https://admin:admin@127.0.0.1:8443/.
	BaseURL *url.URL

	// ServerInsecureTLS indicates whether TLS cert verification shall be skipped when connecting to PMM Server.
	ServerInsecureTLS bool

	// HTTPClient is a plain HTTP client for PMM Server that honours ServerInsecureTLS, unlike http.DefaultClient.
	HTTPClient *http.Client

	// Hostname contains local hostname that is used for generating test data.
	Hostname string

	// Debug is true if -debug or -trace flag is passed.
	Debug bool

	// RunUpdateTest is true if PMM Server update should be tested.
	RunUpdateTest bool

	// RunAdvisorTests is true if Advisor tests should be run.
	RunAdvisorTests bool

	// RunMCPWorkloadTests is true if MCP tests that need a known QAN workload should be run.
	RunMCPWorkloadTests bool

	// RunMCPAccessRoleTests is true if the MCP tests that need Access Roles and a known QAN workload on two MySQL and two PostgreSQL services should be run.
	RunMCPAccessRoleTests bool
)

// Transport returns configured Swagger transport for given URL.
func Transport(baseURL *url.URL, insecureTLS bool) *httptransport.Runtime {
	transport := httptransport.New(baseURL.Host, baseURL.Path, []string{baseURL.Scheme})
	apitransport.SetAuth(transport, baseURL.User)
	transport.SetLogger(logrus.WithField("component", "client"))
	transport.SetDebug(logrus.GetLevel() >= logrus.DebugLevel)

	// set error handlers for nginx responses if pmm-managed is down
	transport.Consumers = servererror.Consumers(nil)

	// disable HTTP/2, set TLS config
	apitransport.Configure(transport, baseURL.Scheme, baseURL.Hostname(), insecureTLS)

	return transport
}

//nolint:gochecknoinits
func init() {
	seed := time.Now().UnixNano()
	gofakeit.SetGlobalFaker(gofakeit.New(seed))

	flag.BoolVar(&Debug, "pmm.debug", false, "Enable debug output [PMM_DEBUG].")
	traceF := flag.Bool("pmm.trace", false, "Enable trace output [PMM_TRACE].")
	serverURLF := flag.String("pmm.server-url", "https://admin:admin@localhost/", "PMM Server URL [PMM_SERVER_URL].")
	flag.BoolVar(&ServerInsecureTLS, "pmm.server-insecure-tls", false, "Skip PMM Server TLS certificate validation [PMM_SERVER_INSECURE_TLS].")
	flag.BoolVar(&RunUpdateTest, "pmm.run-update-test", false, "Run PMM Server update test [PMM_RUN_UPDATE_TEST].")

	// FIXME we should rethink it once https://jira.percona.com/browse/PMM-5106 is implemented
	flag.BoolVar(&RunAdvisorTests, "pmm.run-advisor-tests", false, "Run Advisor tests that require connected clients [PMM_RUN_ADVISOR_TESTS].")
	flag.BoolVar(&RunMCPWorkloadTests, "pmm.run-mcp-workload-tests", false,
		"Run MCP tests that require a known QAN workload on a MySQL service [PMM_RUN_MCP_WORKLOAD_TESTS].")
	flag.BoolVar(&RunMCPAccessRoleTests, "pmm.run-mcp-access-role-tests", false,
		"Run MCP tests that need Access Roles and a known QAN workload on two MySQL and two PostgreSQL services [PMM_RUN_MCP_ACCESS_ROLE_TESTS].")

	testing.Init()
	flag.Parse()

	for envVar, f := range map[string]*flag.Flag{
		"PMM_DEBUG":                     flag.Lookup("pmm.debug"),
		"PMM_TRACE":                     flag.Lookup("pmm.trace"),
		"PMM_SERVER_URL":                flag.Lookup("pmm.server-url"),
		"PMM_SERVER_INSECURE_TLS":       flag.Lookup("pmm.server-insecure-tls"),
		"PMM_RUN_UPDATE_TEST":           flag.Lookup("pmm.run-update-test"),
		"PMM_RUN_ADVISOR_TESTS":         flag.Lookup("pmm.run-advisor-tests"),
		"PMM_RUN_MCP_WORKLOAD_TESTS":    flag.Lookup("pmm.run-mcp-workload-tests"),
		"PMM_RUN_MCP_ACCESS_ROLE_TESTS": flag.Lookup("pmm.run-mcp-access-role-tests"),
	} {
		env, ok := os.LookupEnv(envVar)
		if ok {
			err := f.Value.Set(env)
			if err != nil {
				logrus.Fatalf("Invalid ENV variable %s: %s", envVar, env)
			}
		}
	}

	if Debug {
		logrus.SetLevel(logrus.DebugLevel)
	}
	if *traceF {
		logrus.SetLevel(logrus.TraceLevel)
		logrus.SetReportCaller(true)
	}
	Debug = Debug || *traceF

	var cancel context.CancelFunc
	Context, cancel = context.WithCancel(context.Background())

	// handle termination signals
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		s := <-signals
		signal.Stop(signals)
		logrus.Warnf("Got %s, shutting down...", unix.SignalName(s.(syscall.Signal))) //nolint:forcetypeassert
		cancel()
	}()

	var err error
	BaseURL, err = url.Parse(*serverURLF)
	if err != nil {
		logrus.Fatalf("Failed to parse PMM Server URL: %s.", err)
	}
	if BaseURL.Host == "" || BaseURL.Scheme == "" {
		logrus.Fatalf("Invalid PMM Server URL: %s", BaseURL.String())
	}
	if BaseURL.Path == "" {
		BaseURL.Path = "/"
	}
	logrus.Debugf("PMM Server URL: %s.", BaseURL)

	Hostname, err = os.Hostname()
	if err != nil {
		logrus.Fatalf("Failed to detect hostname: %s", err)
	}

	transport := Transport(BaseURL, ServerInsecureTLS)
	transport.Consumers["application/zip"] = runtime.ByteStreamConsumer()
	inventoryClient.Default = inventoryClient.New(transport, nil)
	managementClient.Default = managementClient.New(transport, nil)
	serverClient.Default = serverClient.New(transport, nil)
	backupsClient.Default = backupsClient.New(transport, nil)
	alertingClient.Default = alertingClient.New(transport, nil)
	advisorClient.Default = advisorClient.New(transport, nil)
	actionsClient.Default = actionsClient.New(transport, nil)
	userClient.Default = userClient.New(transport, nil)
	logsClient.Default = logsClient.New(transport, nil)
	accesscontrolClient.Default = accesscontrolClient.New(transport, nil)
	HTTPClient = &http.Client{Transport: transport.Transport}

	// do not run tests if server is not available
	logrus.Info("Checking PMM Server availability...")
	serverReadyErr := WaitServerReady(Context)

	if serverReadyErr != nil {
		logrus.Fatalf("PMM Server is not ready: %s", serverReadyErr)
	}

	logrus.Info("PMM Server is ready.")
}

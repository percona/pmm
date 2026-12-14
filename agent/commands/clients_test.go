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
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-openapi/runtime"
	httptransport "github.com/go-openapi/runtime/client"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	agentlocalClient "github.com/percona/pmm/api/agentlocal/v1/json/client"
	inventoryClient "github.com/percona/pmm/api/inventory/v1/json/client"
	managementClient "github.com/percona/pmm/api/management/v1/json/client"
)

// keepTransports puts the transports of the package level API clients back when the test ends.
func keepTransports(t *testing.T) {
	t.Helper()

	management := managementClient.Default.Transport
	inventory := inventoryClient.Default.Transport
	local := agentlocalClient.Default.Transport
	t.Cleanup(func() {
		managementClient.Default.SetTransport(management)
		inventoryClient.Default.SetTransport(inventory)
		agentlocalClient.Default.SetTransport(local)
	})
}

// The subtests share the package level API clients, so they cannot run in parallel.
func TestServerNodeOfAgent(t *testing.T) {
	keepTransports(t)

	const (
		agentID     = "5a2b8a4b-2b9d-4a5f-9a11-2b6a3f6f9a11"
		nodeID      = "8c1e0d3a-6f2b-4c8e-9a0d-3b7f2e1c5d44"
		nodeName    = "test-node"
		nodeAddress = "10.20.30.40"
	)

	for _, tc := range []struct {
		name        string
		agentStatus int
		agentCode   codes.Code
		agentBody   string
		nodeStatus  int
		nodeCode    codes.Code
		nodeBody    string
		// contentType is what the answer is served as. Empty means PMM Server's own application/json;
		// anything else stands for a proxy answering with a page of its own, which is the case the
		// consumers of setServerTransport handle apart.
		contentType string
		hangs       bool
		boundedOnce bool
		node        serverNode
		err         error
		unknowable  bool
		// refused marks the answers which are grounds for asking again with other credentials
		refused bool
	}{
		{
			name:        "PMM Server knows the Agent",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusOK,
			node:        serverNode{Name: nodeName, Type: "generic", Address: nodeAddress},
		},
		{
			name:        "the ID belongs to another kind of Agent",
			agentStatus: http.StatusOK,
			agentBody:   `{"node_exporter": {"agent_id": "` + agentID + `"}}`,
			err:         errAgentNotFound,
		},
		{
			name:        "PMM Server does not know the Agent",
			agentStatus: http.StatusNotFound,
			agentCode:   codes.NotFound,
			err:         errAgentNotFound,
		},
		{
			name:        "PMM Server rejects the Agent ID",
			agentStatus: http.StatusBadRequest,
			agentCode:   codes.InvalidArgument,
			err:         errAgentNotFound,
		},
		{
			// Also the answer to a service token PMM Server no longer accepts, such as one of a disabled service account.
			name:        "PMM Server does not accept the credentials",
			agentStatus: http.StatusUnauthorized,
			agentCode:   codes.Unauthenticated,
			err:         errCredentialsRejected,
		},
		{
			// A service account below the admin role holds credentials PMM Server accepts, so registering
			// the Node again over this would only add a second one.
			name:        "the credentials are not allowed to read the inventory",
			agentStatus: http.StatusForbidden,
			agentCode:   codes.PermissionDenied,
			unknowable:  true,
		},
		{
			// PMM Server answers 401 for a failure of its own, a Grafana restart among them.
			name:        "PMM Server did not accept the credentials",
			agentStatus: http.StatusUnauthorized,
			agentCode:   codes.Internal,
			unknowable:  true,
			refused:     true,
		},
		{
			// A proxy in front of PMM Server demanding credentials of its own answers this, as an HTML
			// page rather than as the JSON PMM Server sends. Served as JSON the case proves nothing:
			// no proxy sets that on its own error page.
			name:        "the 401 is not PMM Server's",
			agentStatus: http.StatusUnauthorized,
			contentType: "text/html",
			unknowable:  true,
			refused:     true,
		},
		{
			// A Content-Type which is absent rather than another type falls to the JSON consumer, where
			// the HTML fails to parse and the answer is lost with the status it carried. Go sets one by
			// sniffing and nginx sends text/html, so this takes something deliberate to produce - it is
			// here to say that the status survives a proxy's page, not every answer without a type.
			name:        "the 401 carries no content type",
			agentStatus: http.StatusUnauthorized,
			contentType: "none",
			unknowable:  true,
		},
		{
			// A proxy whose path rules predate this call answers the same status with a body of its own.
			name:        "the 404 is not PMM Server's",
			agentStatus: http.StatusNotFound,
			contentType: "text/html",
			unknowable:  true,
		},
		{
			name:        "PMM Server cannot answer",
			agentStatus: http.StatusServiceUnavailable,
			agentCode:   codes.Unavailable,
			unknowable:  true,
		},
		{
			name:        "PMM Server does not know the Node",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusNotFound,
			nodeCode:    codes.NotFound,
			err:         errAgentNotFound,
		},
		{
			name:        "PMM Server does not accept the credentials for the Node",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusUnauthorized,
			nodeCode:    codes.Unauthenticated,
			err:         errCredentialsRejected,
		},
		{
			name:        "the credentials are not allowed to read the Node",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusForbidden,
			nodeCode:    codes.PermissionDenied,
			unknowable:  true,
		},
		{
			name:        "PMM Server cannot answer about the Node",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusServiceUnavailable,
			nodeCode:    codes.Unavailable,
			unknowable:  true,
		},
		{
			// A newer PMM Server may hold the Agent on a Node type this pmm-agent has never heard of.
			name:        "the Node has a type this pmm-agent does not know",
			agentStatus: http.StatusOK,
			nodeStatus:  http.StatusOK,
			nodeBody:    `{"remote_valkey": {"node_id": "` + nodeID + `", "node_name": "` + nodeName + `"}}`,
			unknowable:  true,
		},
		{
			name:       "PMM Server hangs",
			hangs:      true,
			unknowable: true,
		},
		{
			// One lookup, two requests: the deadline the caller sets covers both, not each on its own.
			name:        "PMM Server hangs for longer than the lookup is allowed",
			hangs:       true,
			boundedOnce: true,
			unknowable:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.hangs {
				// The request has to give up long before the default 30 seconds.
				defaultTimeout := httptransport.DefaultTimeout
				httptransport.DefaultTimeout = 100 * time.Millisecond
				t.Cleanup(func() { httptransport.DefaultTimeout = defaultTimeout })
			}
			if tc.boundedOnce {
				// Leave the per-request timeout long, so that only the deadline on the lookup can end this.
				// Without it the two requests would run to the per-request timeout one after another.
				httptransport.DefaultTimeout = time.Minute
				checkTimeout := registrationCheckTimeout
				registrationCheckTimeout = 100 * time.Millisecond
				t.Cleanup(func() { registrationCheckTimeout = checkTimeout })
			}

			started := time.Now()
			t.Cleanup(func() {
				if tc.hangs {
					assert.Less(t, time.Since(started), 30*time.Second, "the check has to give up on a hung PMM Server")
				}
			})

			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				if tc.hangs {
					<-req.Context().Done()
					return
				}
				switch tc.contentType {
				case "":
					rw.Header().Set("Content-Type", "application/json")
				case "none":
					// Left unset, so Go does not sniff one either.
					rw.Header()["Content-Type"] = nil
				default:
					rw.Header().Set("Content-Type", tc.contentType)
				}
				// A failure of PMM Server's own carries the gRPC code, which is what the client reads.
				// codes.OK stands for an answer from something else on the path, which carries none -
				// and something else on the path does not answer in JSON either.
				failure := func(code codes.Code) {
					if tc.contentType != "" {
						_, _ = fmt.Fprintf(rw, "<html><body><h1>%s</h1></body></html>", tc.name)
						return
					}
					if code == codes.OK {
						_, _ = rw.Write([]byte(`{"message": "` + tc.name + `"}`))
						return
					}
					_, _ = fmt.Fprintf(rw, `{"code": %d, "message": %q}`, code, tc.name)
				}

				switch {
				case strings.HasPrefix(req.URL.Path, "/v1/inventory/agents/"):
					rw.WriteHeader(tc.agentStatus)
					if tc.agentStatus == http.StatusOK {
						body := tc.agentBody
						if body == "" {
							body = `{"pmm_agent": {"agent_id": "` + agentID + `", "runs_on_node_id": "` + nodeID + `"}}`
						}
						_, _ = rw.Write([]byte(body))
						return
					}
					failure(tc.agentCode)
				case strings.HasPrefix(req.URL.Path, "/v1/inventory/nodes/"):
					rw.WriteHeader(tc.nodeStatus)
					if tc.nodeStatus == http.StatusOK {
						body := tc.nodeBody
						if body == "" {
							body = `{"generic": {"node_id": "` + nodeID + `", "node_name": "` + nodeName +
								`", "address": "` + nodeAddress + `"}}`
						}
						_, _ = rw.Write([]byte(body))
						return
					}
					failure(tc.nodeCode)
				default:
					rw.WriteHeader(http.StatusNotFound)
					failure(codes.OK)
				}
			}))
			t.Cleanup(server.Close)

			u, err := url.Parse(server.URL)
			require.NoError(t, err)
			setServerTransport(u, true, logrus.WithField("test", t.Name()))

			// The caller owns the deadline, so the test supplies the one checkRegistrationOnServer would.
			ctx, cancel := context.WithTimeout(t.Context(), registrationCheckTimeout)
			defer cancel()

			node, err := serverNodeOfAgent(ctx, agentID)
			switch {
			case tc.err != nil:
				require.ErrorIs(t, err, tc.err)
			case tc.unknowable:
				require.Error(t, err)
				require.NotErrorIs(t, err, errAgentNotFound)
				require.NotErrorIs(t, err, errCredentialsRejected)
			default:
				require.NoError(t, err)
			}
			assert.Equal(t, tc.refused, serverRefused(err), "whether to ask again with other credentials")
			assert.Equal(t, tc.node, node)
		})
	}
}

// TestTransportsIgnoreTheDebugEnvironment checks that the variables which switch on go-openapi's own
// dump, which is not redacted, do not do so, at any log level.
func TestTransportsIgnoreTheDebugEnvironment(t *testing.T) {
	// Not parallel: the subtests configure the package level API clients.
	keepTransports(t)

	for _, env := range []string{"DEBUG", "SWAGGER_DEBUG"} {
		for _, level := range []logrus.Level{logrus.InfoLevel, logrus.DebugLevel} {
			t.Run(env+" at "+level.String()+" level", func(t *testing.T) {
				t.Setenv(env, "1")
				l, _ := logrustest.NewNullLogger()
				l.SetLevel(level)

				setServerTransport(&url.URL{Scheme: "https", Host: "pmm-server:8443"}, true, logrus.NewEntry(l))
				setLocalTransport("127.0.0.1", 7777, logrus.NewEntry(l))

				for name, transport := range map[string]runtime.ClientTransport{
					"PMM Server API":      inventoryClient.Default.Transport,
					"pmm-agent local API": agentlocalClient.Default.Transport,
				} {
					rt, ok := transport.(*httptransport.Runtime)
					require.True(t, ok, "expected the client of the %s to use a go-openapi runtime", name)
					assert.False(t, rt.Debug, name)
				}
			})
		}
	}
}

// TestDebugLogRedactsServerCredentials checks that the requests and responses logged at debug
// level do not carry the PMM Server credentials.
func TestDebugLogRedactsServerCredentials(t *testing.T) {
	// Not parallel: the subtests configure the package level API clients.
	keepTransports(t)

	const serverPassword = "Dummy-SrvPw-42"

	debugLogger := func() (*logrus.Entry, func() string) {
		l, hook := logrustest.NewNullLogger()
		l.SetLevel(logrus.DebugLevel)

		return logrus.NewEntry(l), func() string {
			var b strings.Builder
			for _, entry := range hook.AllEntries() {
				b.WriteString(entry.Message)
				b.WriteByte('\n')
			}

			return b.String()
		}
	}

	t.Run("PMM Server API", func(t *testing.T) {
		basicAuth := base64.StdEncoding.EncodeToString([]byte("admin:" + serverPassword))

		server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			if strings.HasPrefix(req.URL.Path, "/v1/inventory/agents/") {
				_, _ = rw.Write([]byte(`{"pmm_agent": {"agent_id": "agent-1", "runs_on_node_id": "node-1"}}`))
				return
			}
			_, _ = rw.Write([]byte(`{"generic": {"node_id": "node-1", "node_name": "test-node", "address": "10.20.30.40"}}`))
		}))
		t.Cleanup(server.Close)

		u, err := url.Parse(server.URL)
		require.NoError(t, err)
		u.User = url.UserPassword("admin", serverPassword)

		l, logged := debugLogger()
		setServerTransport(u, true, l)

		node, err := serverNodeOfAgent(t.Context(), "agent-1")
		require.NoError(t, err)
		assert.Equal(t, "test-node", node.Name, "logging must not consume the response")

		log := logged()
		assert.Contains(t, log, "GET /v1/inventory/agents/agent-1", "the request has to stay in the debug log")
		assert.Contains(t, log, "Authorization: Basic ***")
		assert.NotContains(t, log, basicAuth)
	})

	t.Run("pmm-agent local API", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{
				"config_filepath": "/usr/local/percona/pmm/config/pmm-agent.yaml",
				"server_info": {"url": "https://admin:` + serverPassword + `@pmm-server:8443/"}
			}`))
		}))
		t.Cleanup(server.Close)

		u, err := url.Parse(server.URL)
		require.NoError(t, err)
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		require.NoError(t, err)

		l, logged := debugLogger()
		setLocalTransport(u.Hostname(), uint16(port), l)

		status, err := localStatus()
		require.NoError(t, err)
		assert.Equal(t, "/usr/local/percona/pmm/config/pmm-agent.yaml", status.ConfigFilepath, "logging must not consume the response")

		log := logged()
		assert.Contains(t, log, "POST /local/Status", "the request has to stay in the debug log")
		assert.Contains(t, log, `"url": "https://admin:***@pmm-server:8443/"`)
		assert.NotContains(t, log, serverPassword)
	})
}

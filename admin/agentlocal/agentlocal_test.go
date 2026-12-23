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

package agentlocal

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/admin/pkg/clienttest"
	"github.com/percona/pmm/api/agentlocal/v1/json/client"
)

// TestSetTransportDebugRedactsServerCredentials checks that the PMM Server URL reported by
// pmm-agent is logged without its password.
func TestSetTransportDebugRedactsServerCredentials(t *testing.T) {
	// Not parallel: SetTransport configures the package-level API client, and the log is
	// captured from the global logger.
	const serverPassword = "Dummy-SrvPw-42"

	original := client.Default.Transport
	t.Cleanup(func() { client.Default.SetTransport(original) })

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{
			"agent_id": "agent-1",
			"runs_on_node_id": "node-1",
			"server_info": {"url": "https://admin:` + serverPassword + `@pmm-server:8443/", "connected": true}
		}`))
	}))
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	port, err := strconv.ParseUint(u.Port(), 10, 32)
	require.NoError(t, err)

	logged := clienttest.CaptureDebugLog(t)
	SetTransport(true, uint32(port))

	status, err := GetStatus(DoNotRequestNetworkInfo)
	require.NoError(t, err)
	assert.Equal(t, "https://admin:"+serverPassword+"@pmm-server:8443/", status.ServerURL, "logging must not change the response")

	log := logged()
	assert.Contains(t, log, "POST /local/Status", "the request has to stay in the debug log")
	assert.Contains(t, log, `"url": "https://admin:***@pmm-server:8443/"`)
	assert.NotContains(t, log, serverPassword)
}

// TestSetTransportIgnoresTheDebugEnvironment checks that the variables which switch on go-openapi's
// own dump, which is not redacted, do not do so, with and without --debug.
func TestSetTransportIgnoresTheDebugEnvironment(t *testing.T) {
	// Not parallel: SetTransport configures the package-level API client.
	original := client.Default.Transport
	t.Cleanup(func() { client.Default.SetTransport(original) })

	for _, env := range []string{"DEBUG", "SWAGGER_DEBUG"} {
		for _, debug := range []bool{false, true} {
			t.Run(env+" with debug "+strconv.FormatBool(debug), func(t *testing.T) {
				t.Setenv(env, "1")

				SetTransport(debug, 7777)

				rt, ok := client.Default.Transport.(*httptransport.Runtime)
				require.True(t, ok, "expected the client to use a go-openapi runtime")
				assert.False(t, rt.Debug)
			})
		}
	}
}

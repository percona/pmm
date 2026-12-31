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
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/api/management/v1/json/client"
)

// runAddProxySQL runs cmd against a fake server and returns the ProxySQL parameters it sent.
func runAddProxySQL(t *testing.T, cmd *AddProxySQLCommand) string {
	t.Helper()

	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		body = string(b)

		w.Header().Set("Content-Type", "application/json")
		_, err = w.Write([]byte(`{"proxysql": {"service": {"service_id": "service-id", "service_name": "proxysql"}}}`))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	originalClient := client.Default
	client.Default = client.New(httptransport.New(serverURL.Host, serverURL.Path, []string{serverURL.Scheme}), nil)
	t.Cleanup(func() { client.Default = originalClient })

	cmd.ServiceName = "proxysql"
	cmd.Address = "127.0.0.1:6032"
	cmd.NodeID = "node-id"
	cmd.PMMAgentID = "pmm-agent-id"
	_, err = cmd.RunCmd()
	require.NoError(t, err)

	return body
}

func TestAddProxySQLTLSFiles(t *testing.T) {
	dir := t.TempDir()
	ca, cert, key := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	require.NoError(t, os.WriteFile(ca, []byte("CA"), 0o600))
	require.NoError(t, os.WriteFile(cert, []byte("CERT"), 0o600))
	require.NoError(t, os.WriteFile(key, []byte("KEY"), 0o600))

	t.Run("sends the files with TLS", func(t *testing.T) {
		body := runAddProxySQL(t, &AddProxySQLCommand{TLS: true, TLSCaFile: ca, TLSCertFile: cert, TLSKeyFile: key})
		assert.JSONEq(t, `{"proxysql": {
			"node_id": "node-id",
			"service_name": "proxysql",
			"address": "127.0.0.1",
			"port": 6032,
			"pmm_agent_id": "pmm-agent-id",
			"disable_collectors": null,
			"log_level": "",
			"metrics_mode": "",
			"tls": true,
			"tls_ca": "CA",
			"tls_cert": "CERT",
			"tls_key": "KEY"
		}}`, body)
	})

	t.Run("ignores the files without TLS", func(t *testing.T) {
		missing := filepath.Join(dir, "missing.pem")
		body := runAddProxySQL(t, &AddProxySQLCommand{TLSCaFile: missing, TLSCertFile: missing, TLSKeyFile: missing})
		assert.NotContains(t, body, "tls_ca")
	})

	t.Run("refuses a missing file", func(t *testing.T) {
		missing := filepath.Join(dir, "missing.pem")
		cmd := &AddProxySQLCommand{TLS: true, TLSCaFile: missing}
		_, err := cmd.RunCmd()
		require.EqualError(t, err, `cannot load file in path "`+missing+`": open `+missing+`: no such file or directory`)
	})
}

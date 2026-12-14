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

package base

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/admin/agentlocal"
	"github.com/percona/pmm/admin/pkg/clienttest"
	"github.com/percona/pmm/admin/pkg/flags"
	agentconfig "github.com/percona/pmm/agent/config"
	inventoryClient "github.com/percona/pmm/api/inventory/v1/json/client"
)

func TestApplyAgentServerParams(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		flagInsecureTLS  bool
		agentInsecureTLS bool
		expected         bool
	}{
		"both secure":                  {false, false, false},
		"agent configured as insecure": {false, true, true},
		// PMM-15186: --server-insecure-tls is opt-in only, so it must survive the
		// parameters read from a pmm-agent which validates certificates.
		"flag wins over secure agent": {true, false, true},
		"both insecure":               {true, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			globals := &flags.GlobalFlags{SkipTLSCertificateCheck: tc.flagInsecureTLS} //nolint:exhaustruct
			status := &agentlocal.Status{                                              //nolint:exhaustruct
				ServerURL:         "https://admin:admin@pmm-server:8443/",
				ServerInsecureTLS: tc.agentInsecureTLS,
			}

			require.NoError(t, applyAgentServerParams(globals, status))

			assert.Equal(t, tc.expected, globals.SkipTLSCertificateCheck)
			require.NotNil(t, globals.ServerURL)
			assert.Equal(t, "https://admin:admin@pmm-server:8443/", globals.ServerURL.String())
		})
	}
}

// TestApplyAgentServerParamsInvalidURL checks that an unparseable URL is reported instead of
// silently leaving ServerURL nil for SetupClients to dereference.
func TestApplyAgentServerParamsInvalidURL(t *testing.T) {
	t.Parallel()

	globals := &flags.GlobalFlags{}                                        //nolint:exhaustruct
	status := &agentlocal.Status{ServerURL: "https://pmm-server:8443/%zz"} //nolint:exhaustruct

	require.Error(t, applyAgentServerParams(globals, status))
	assert.Nil(t, globals.ServerURL)
}

// TestApplyAgentServerParamsUnusableURL covers the URLs url.Parse accepts but the API clients
// cannot be built from. They must be reported here rather than turned into an opaque dial
// failure once SetupClients has gone on to use them.
func TestApplyAgentServerParamsUnusableURL(t *testing.T) {
	t.Parallel()

	for name, serverURL := range map[string]string{
		"empty":          "",
		"missing scheme": "pmm-server:8443",
		"missing host":   "https:///v1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			globals := &flags.GlobalFlags{}                    //nolint:exhaustruct
			status := &agentlocal.Status{ServerURL: serverURL} //nolint:exhaustruct

			require.Error(t, applyAgentServerParams(globals, status))
			assert.Nil(t, globals.ServerURL)
		})
	}
}

// TestApplyAgentServerParamsAddsTrailingPath checks that the URL reported by the local
// pmm-agent is completed the same way a --server-url is: go-openapi requires a base path.
func TestApplyAgentServerParamsAddsTrailingPath(t *testing.T) {
	t.Parallel()

	globals := &flags.GlobalFlags{}                                    //nolint:exhaustruct
	status := &agentlocal.Status{ServerURL: "https://pmm-server:8443"} //nolint:exhaustruct

	require.NoError(t, applyAgentServerParams(globals, status))
	require.NotNil(t, globals.ServerURL)
	assert.Equal(t, "/", globals.ServerURL.Path)
}

// TestRedactedServerURL checks that a password never survives into the string SetupClients
// logs a bad PMM Server URL with, whether or not the URL could be parsed at all.
func TestRedactedServerURL(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		raw           string
		wantSubstring string
		// want, when set, is the exact expected output: the cases below which carry it
		// are about what redaction must leave alone, not about what it must hide.
		want string
	}{
		"host missing, credentials present": {
			// url.URL.Redacted handles this shape directly: a well-formed "scheme://user:pass@host".
			raw:           "https://admin:hunter2@/v1",
			wantSubstring: "admin:xxxxx@",
		},
		"scheme missing, credentials present": {
			// No "//" means url.Parse reads this as scheme "admin" with an opaque body
			// carrying the password in cleartext - Redacted alone would miss it.
			raw:           "admin:hunter2@pmm-server:8443",
			wantSubstring: "admin:xxxxx@pmm-server:8443",
		},
		"unparseable, credentials present": {
			// Bad percent-encoding fails url.Parse itself, before Redacted is reachable at all.
			raw:           "https://admin:hunter2@pmm-server:8443/%zz",
			wantSubstring: "admin:xxxxx@pmm-server:8443",
		},
		"scheme missing, password contains a slash": {
			// A "/" in the password used to make credentialPattern's own fallback miss it too,
			// leaving the password in cleartext even after the opaque-URL case above was handled.
			raw:           "admin:hunter2/2@pmm-server:8443",
			wantSubstring: "admin:xxxxx@pmm-server:8443",
		},
		"no credentials, @ in the path": {
			// An "@" is legal in a path. The redaction fallback used to treat this one as a
			// userinfo terminator and rewrite the host, port and path of the very URL the
			// user is being asked to fix.
			raw:  "https://pmm-server:8443/v1/x@y",
			want: "https://pmm-server:8443/v1/x@y",
		},
		"credentials and an @ in the path": {
			// Redacted already handles the userinfo here; the fallback used to run on top of
			// its output and substitute a second, bogus "user:xxxxx@" over the path.
			raw:  "https://admin:hunter2@pmm-server:8443/a@b",
			want: "https://admin:xxxxx@pmm-server:8443/a@b",
		},
		"one slash after the scheme, credentials present": {
			// A single slash parses cleanly, but as a path: the credentials end up in
			// url.URL.Path with User nil, so Redacted has nothing to redact and returns
			// the password unchanged.
			raw:           "https:/admin:hunter2@pmm-server:8443",
			wantSubstring: "admin:xxxxx@pmm-server:8443",
		},
		"three slashes after the scheme, credentials present": {
			// Same shape as the single-slash typo: an empty authority, and the credentials
			// sitting in the path where Redacted never looks.
			raw:           "https:///admin:hunter2@pmm-server:8443",
			wantSubstring: "admin:xxxxx@pmm-server:8443",
		},
		"leading whitespace, credentials present": {
			// A stray space defeats url.Parse and credentialPattern alike - the first
			// segment then looks like a path with a colon in it, and the pattern is
			// anchored - so redaction has to fall closed rather than pass the URL through.
			raw:  " https://admin:hunter2@pmm-server:8443",
			want: redactedURLPlaceholder,
		},
		"whitespace inside the userinfo": {
			// url.Parse rejects the userinfo outright, and the pattern excludes whitespace
			// from the user half, so this is the other shape that has to fail closed.
			raw:  "https://ad min:hunter2@pmm-server:8443",
			want: redactedURLPlaceholder,
		},
		"whitespace inside the password": {
			// The password half excludes whitespace too, for the same reason.
			raw:  "https://admin:hun ter2@pmm-server:8443",
			want: redactedURLPlaceholder,
		},
		"host invalid because of a slash in the password": {
			// The slash makes url.Parse itself misread the URL ("hunter2" ends up looking like
			// an invalid port), so this exercises the raw-string fallback path, not Redacted.
			raw:           "https://admin:hunter2/2@pmm-server:8443/v1",
			wantSubstring: "admin:xxxxx@",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := redactedServerURL(tc.raw)

			assert.NotContains(t, got, "hunter2")
			assert.NotContains(t, got, "ter2")
			if tc.want != "" {
				assert.Equal(t, tc.want, got)

				return
			}
			assert.Contains(t, got, tc.wantSubstring)
		})
	}
}

// TestSanitizeURLError checks that the password embedded in url.Parse's own error text - it
// quotes the exact input it failed on - never reaches the log SetupClients writes to.
func TestSanitizeURLError(t *testing.T) {
	t.Parallel()

	t.Run("url.Error strips the raw URL", func(t *testing.T) {
		t.Parallel()

		// *url.Error.Error() embeds the exact input it failed on - built directly here,
		// since what is under test is what sanitizeURLError does with that, not how
		// url.Parse happens to phrase its own message.
		err := &url.Error{Op: "parse", URL: "https://admin:hunter2@pmm-server:8443/", Err: errors.New("invalid URL escape")}
		require.Contains(t, err.Error(), "hunter2", "url.Error is expected to quote its input")

		assert.NotContains(t, sanitizeURLError(err), "hunter2")
	})

	t.Run("other errors pass through", func(t *testing.T) {
		t.Parallel()

		err := errors.New("host is missing")
		assert.Equal(t, "host is missing", sanitizeURLError(err))
	})
}

// serverTransport returns the HTTP transport the PMM Server API clients were set up with.
func serverTransport(t *testing.T) *http.Transport {
	t.Helper()

	runtime, ok := inventoryClient.Default.Transport.(*httptransport.Runtime)
	require.True(t, ok, "expected the inventory client to use a go-openapi runtime")

	retry, ok := runtime.Transport.(*retryTransport)
	require.True(t, ok, "expected PMM Server requests to be retried while it is unavailable")

	transport, ok := retry.next.(*http.Transport)
	require.True(t, ok, "expected an *http.Transport")

	return transport
}

// TestSetupClientsServerURL covers PMM-15186: a --server-url pointing at a host the PMM
// Server certificate was not issued for must be reachable with --server-insecure-tls, and
// must keep validating certificates without it.
func TestSetupClientsServerURL(t *testing.T) {
	// Not parallel: SetupClients configures the package-level API clients.
	clienttest.RestoreDefaults(t)

	for name, tc := range map[string]struct {
		serverURL   string
		insecureTLS bool

		expectedInsecure   bool
		expectedServerName string
		expectedAuth       bool
	}{
		"https with insecure tls": {
			serverURL:          "https://admin:admin@pmm-server-second:8443/",
			insecureTLS:        true,
			expectedInsecure:   true,
			expectedServerName: "pmm-server-second",
			expectedAuth:       true,
		},
		"https validating certificates": {
			serverURL:          "https://admin:admin@pmm-server-second:8443/",
			insecureTLS:        false,
			expectedInsecure:   false,
			expectedServerName: "pmm-server-second",
			expectedAuth:       true,
		},
		"https without credentials": {
			serverURL:          "https://pmm-server-second:8443/",
			insecureTLS:        true,
			expectedInsecure:   true,
			expectedServerName: "pmm-server-second",
			expectedAuth:       false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			u, err := url.Parse(tc.serverURL)
			require.NoError(t, err)

			globals := &flags.GlobalFlags{ //nolint:exhaustruct
				ServerURL:               u,
				SkipTLSCertificateCheck: tc.insecureTLS,
			}

			SetupClients(globals)

			transport := serverTransport(t)
			require.NotNil(t, transport.TLSClientConfig)
			assert.Equal(t, tc.expectedInsecure, transport.TLSClientConfig.InsecureSkipVerify)
			// ServerName is taken from the URL host, which is what makes the
			// certificate mismatch reported in PMM-15186 detectable at all.
			assert.Equal(t, tc.expectedServerName, transport.TLSClientConfig.ServerName)
			// HTTP/2 must stay disabled.
			assert.NotNil(t, transport.TLSNextProto)
			assert.Empty(t, transport.TLSNextProto)

			runtime, ok := inventoryClient.Default.Transport.(*httptransport.Runtime)
			require.True(t, ok)
			if tc.expectedAuth {
				assert.NotNil(t, runtime.DefaultAuthentication, "credentials from --server-url must be sent")
			} else {
				assert.Nil(t, runtime.DefaultAuthentication)
			}
		})
	}
}

// TestSetupClientsAddsTrailingPath documents that a --server-url without a path is usable:
// go-openapi requires a base path.
func TestSetupClientsAddsTrailingPath(t *testing.T) {
	// Not parallel: SetupClients configures the package-level API clients.
	u, err := url.Parse("https://admin:admin@pmm-server-second:8443")
	require.NoError(t, err)

	clienttest.RestoreDefaults(t)

	globals := &flags.GlobalFlags{ServerURL: u, SkipTLSCertificateCheck: true} //nolint:exhaustruct
	SetupClients(globals)

	assert.Equal(t, "/", globals.ServerURL.Path)
}

// TestSetupClientsClonesTransport guards against reconfiguring TLS on http.DefaultTransport.
// Because go-openapi hands that global out, mutating it in place would leak PMM's TLS settings
// into every other HTTP client in the process - and, in tests, into every later test in the binary.
func TestSetupClientsClonesTransport(t *testing.T) {
	// Not parallel: SetupClients configures the package-level API clients.
	clienttest.RestoreDefaults(t)

	def, ok := http.DefaultTransport.(*http.Transport)
	require.True(t, ok)

	u, err := url.Parse("https://admin:admin@pmm-server-second:8443/")
	require.NoError(t, err)

	globals := &flags.GlobalFlags{ServerURL: u, SkipTLSCertificateCheck: true} //nolint:exhaustruct
	SetupClients(globals)

	assert.NotSame(t, def, serverTransport(t), "SetupClients must configure a clone of http.DefaultTransport")

	// The HTTP/2 machinery may install an empty TLS config on the global, but none of PMM's
	// settings may end up there.
	if c := def.TLSClientConfig; c != nil {
		assert.Empty(t, c.ServerName)
		assert.False(t, c.InsecureSkipVerify)
	}
}

func writeAgentConfig(t *testing.T, cfg *agentconfig.Config) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pmm-agent.yaml")
	require.NoError(t, agentconfig.SaveToFile(path, cfg, t.Name()))
	return path
}

func writeRSAKey(t *testing.T) string {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	path := filepath.Join(t.TempDir(), "key.pem")
	require.NoError(t, os.WriteFile(path, keyPEM, 0o600))
	return path
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

func assertCreds(t *testing.T, u *url.URL, wantUser, wantPassword string) {
	t.Helper()
	require.NotNil(t, u.User)
	assert.Equal(t, wantUser, u.User.Username())
	gotPassword, _ := u.User.Password()
	assert.Equal(t, wantPassword, gotPassword)
}

func TestMergeCredsFromAgentConfig(t *testing.T) {
	t.Run("short-circuits when URL already has full credentials", func(t *testing.T) {
		// Pass a non-existent config path; if the function tried to read it, the URL would
		// remain unchanged, but we additionally assert nothing about the URL was rewritten.
		gf := &flags.GlobalFlags{
			ServerURL:       mustParseURL(t, "https://user:secret@host:8443/"),
			AgentConfigFile: "/does/not/exist.yaml",
		}
		mergeCredsFromAgentConfig(gf, "/also/missing.yaml")
		assertCreds(t, gf.ServerURL, "user", "secret")
	})

	t.Run("no config file path leaves URL unchanged", func(t *testing.T) {
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user:***@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, "")
		assertCreds(t, gf.ServerURL, "user", "***")
	})

	t.Run("plaintext config from status path merges credentials", func(t *testing.T) {
		path := writeAgentConfig(t, &agentconfig.Config{
			ID: "agent-id",
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "real-user",
				Password: "real-secret",
			},
		})
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user:***@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, path)
		assertCreds(t, gf.ServerURL, "real-user", "real-secret")
	})

	t.Run("AgentConfigFile flag overrides status path", func(t *testing.T) {
		flagPath := writeAgentConfig(t, &agentconfig.Config{
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "from-flag",
				Password: "flag-secret",
			},
		})
		statusPath := writeAgentConfig(t, &agentconfig.Config{
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "from-status",
				Password: "status-secret",
			},
		})
		gf := &flags.GlobalFlags{
			ServerURL:       mustParseURL(t, "https://user:***@host:8443/"),
			AgentConfigFile: flagPath,
		}
		mergeCredsFromAgentConfig(gf, statusPath)
		assertCreds(t, gf.ServerURL, "from-flag", "flag-secret")
	})

	t.Run("config read error leaves URL unchanged", func(t *testing.T) {
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user:***@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, "/no/such/file.yaml")
		assertCreds(t, gf.ServerURL, "user", "***")
	})

	t.Run("config without server address leaves URL unchanged", func(t *testing.T) {
		path := writeAgentConfig(t, &agentconfig.Config{ID: "agent-id"})
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user:***@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, path)
		assertCreds(t, gf.ServerURL, "user", "***")
	})

	t.Run("encrypted config with matching key merges credentials", func(t *testing.T) {
		keyPath := writeRSAKey(t)
		path := writeAgentConfig(t, &agentconfig.Config{
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "real-user",
				Password: "real-secret",
			},
			Encryption: agentconfig.Encryption{KeyFile: keyPath},
		})
		gf := &flags.GlobalFlags{
			ServerURL:          mustParseURL(t, "https://user:***@host:8443/"),
			AgentConfigKeyFile: keyPath,
		}
		mergeCredsFromAgentConfig(gf, path)
		assertCreds(t, gf.ServerURL, "real-user", "real-secret")
	})

	t.Run("encrypted config without key leaves URL unchanged", func(t *testing.T) {
		keyPath := writeRSAKey(t)
		path := writeAgentConfig(t, &agentconfig.Config{
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "real-user",
				Password: "real-secret",
			},
			Encryption: agentconfig.Encryption{KeyFile: keyPath},
		})
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user:***@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, path)
		assertCreds(t, gf.ServerURL, "user", "***")
	})

	t.Run("URL with username only still reads config", func(t *testing.T) {
		path := writeAgentConfig(t, &agentconfig.Config{
			Server: agentconfig.Server{
				Address:  "host:8443",
				Username: "real-user",
				Password: "real-secret",
			},
		})
		gf := &flags.GlobalFlags{
			ServerURL: mustParseURL(t, "https://user@host:8443/"),
		}
		mergeCredsFromAgentConfig(gf, path)
		assertCreds(t, gf.ServerURL, "real-user", "real-secret")
	})
}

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
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/version"
)

func requireNoCertificateArgs(t *testing.T, args []string) {
	t.Helper()
	for _, arg := range args {
		require.False(t, strings.HasPrefix(arg, "--tls-"), "unexpected argument '%s'", arg)
	}
}

func requireNoTLSArgs(t *testing.T, args []string) {
	t.Helper()
	requireNoCertificateArgs(t, args)
	require.NotContains(t, args, "--skip-tls-verification")
}

func TestValkeyExporterConfig(t *testing.T) {
	t.Parallel()

	pmmAgentVersion := version.MustParse("2.44.0")
	node := &models.Node{Address: "1.2.3.4"}
	service := &models.Service{
		ServiceType: models.ValkeyServiceType,
		Address:     new("1.2.3.4"),
		Port:        new(uint16(6379)),
	}

	t.Run("DefaultTimeoutUsesFlag", func(t *testing.T) {
		t.Parallel()
		exporter := &models.Agent{
			AgentID:   "agent-id",
			AgentType: models.ValkeyExporterType,
			Username:  new(models.AgentUsername("username")),
			Password:  new(models.AgentPassword("secret")),
		}
		actual := valkeyExporterConfig(node, service, exporter, redactSecrets, pmmAgentVersion)
		expected := &agentv1.SetStateRequest_AgentProcess{
			Type:               inventoryv1.AgentType_AGENT_TYPE_VALKEY_EXPORTER,
			TemplateLeftDelim:  "{{",
			TemplateRightDelim: "}}",
			Args: []string{
				"--connection-timeout=3s",
				"--include-config-metrics",
				"--include-system-metrics",
				"--redis.addr=redis://username:secret@1.2.3.4:6379",
				"--web.listen-address=0.0.0.0:{{ .listen_port }}",
			},
			Env: []string{
				"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
				"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
			},
			RedactWords: []string{"secret"},
		}
		require.Equal(t, expected, actual)
	})

	t.Run("CustomTimeoutUsesFlag", func(t *testing.T) {
		t.Parallel()
		exporter := &models.Agent{
			AgentID:   "agent-id",
			AgentType: models.ValkeyExporterType,
			Username:  new(models.AgentUsername("username")),
			Password:  new(models.AgentPassword("secret")),
		}
		exporter.ExporterOptions.ConnectionTimeout = new(1500 * time.Millisecond)

		actual := valkeyExporterConfig(node, service, exporter, redactSecrets, pmmAgentVersion)
		require.Contains(t, actual.Args, "--connection-timeout=1.5s")
		require.Contains(t, actual.Args, "--redis.addr=redis://username:secret@1.2.3.4:6379")
	})

	// valkey_exporter checks basic auth only when both variables are set and serves every
	// request otherwise.
	t.Run("BasicAuth", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			agentPassword *models.AgentAgentPassword
			expected      string
			redacted      bool
		}{
			"DefaultIsAgentID": {nil, "agent-id", false},
			"CustomPassword":   {new(models.AgentAgentPassword("agent-secret")), "agent-secret", true},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				exporter := &models.Agent{
					AgentID:       "agent-id",
					AgentType:     models.ValkeyExporterType,
					AgentPassword: tc.agentPassword,
				}

				actual := valkeyExporterConfig(node, service, exporter, redactSecrets, pmmAgentVersion)
				require.Equal(t, []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=" + tc.expected,
				}, actual.Env)
				require.NotContains(t, strings.Join(actual.Args, " "), tc.expected)
				if tc.redacted {
					require.Contains(t, actual.RedactWords, tc.expected)
				} else {
					require.NotContains(t, actual.RedactWords, tc.expected)
				}
			})
		}

		// pmm-agent renders Env as a template, so the delimiters have to avoid the password.
		t.Run("DelimitersAvoidPassword", func(t *testing.T) {
			t.Parallel()

			exporter := &models.Agent{
				AgentID:       "agent-id",
				AgentType:     models.ValkeyExporterType,
				AgentPassword: new(models.AgentAgentPassword("agent {{ secret")),
			}

			actual := valkeyExporterConfig(node, service, exporter, redactSecrets, pmmAgentVersion)
			require.Equal(t, "[[", actual.TemplateLeftDelim)
			require.Equal(t, "]]", actual.TemplateRightDelim)
			require.Contains(t, actual.Env, "REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent {{ secret")
			require.Contains(t, actual.Args, "--web.listen-address=0.0.0.0:[[ .listen_port ]]")
		})
	})

	// valkey_exporter only knows --log-level. Passing --log.level made it print
	// its usage, exit with code 2 and land the agent in the DONE state.
	t.Run("LogLevel", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			logLevel string
			expected string
		}{
			"info": {"info", "--log-level=info"},
			// valkey_exporter has no fatal level and silently falls back to info.
			"fatal": {"fatal", "--log-level=error"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				exporter := &models.Agent{
					AgentID:   "agent-id",
					AgentType: models.ValkeyExporterType,
					LogLevel:  new(tc.logLevel),
				}

				actual := valkeyExporterConfig(node, service, exporter, redactSecrets, pmmAgentVersion)
				require.Contains(t, actual.Args, tc.expected)
				require.NotContains(t, strings.Join(actual.Args, " "), "--log.level")
			})
		}
	})

	t.Run("TLS", func(t *testing.T) {
		t.Parallel()

		// ValkeyOptions.TLS is deliberately left unset: the exporter arguments and the DSN scheme
		// both key off Agent.TLS, and the two flags must not drift apart.
		type exporterFixture struct {
			tls        bool
			skipVerify bool
			valkey     models.ValkeyOptions
		}

		newExporter := func(f exporterFixture) *models.Agent {
			return &models.Agent{
				AgentID:       "agent-id",
				AgentType:     models.ValkeyExporterType,
				Username:      new(models.AgentUsername("username")),
				Password:      new(models.AgentPassword("secret")),
				TLS:           f.tls,
				TLSSkipVerify: f.skipVerify,
				ValkeyOptions: f.valkey,
			}
		}

		allCertificates := models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"}

		t.Run("MutualTLS", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: allCertificates}), redactSecrets, pmmAgentVersion)
			expected := &agentv1.SetStateRequest_AgentProcess{
				Type:               inventoryv1.AgentType_AGENT_TYPE_VALKEY_EXPORTER,
				TemplateLeftDelim:  "{{",
				TemplateRightDelim: "}}",
				Args: []string{
					"--connection-timeout=3s",
					"--include-config-metrics",
					"--include-system-metrics",
					"--redis.addr=rediss://username:secret@1.2.3.4:6379",
					"--tls-ca-cert-file={{ .TextFiles.tlsCa }}",
					"--tls-client-cert-file={{ .TextFiles.tlsCert }}",
					"--tls-client-key-file={{ .TextFiles.tlsKey }}",
					"--web.listen-address=0.0.0.0:{{ .listen_port }}",
				},
				Env: []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
				},
				TextFiles: map[string]string{
					"tlsCa":   "ca-pem",
					"tlsCert": "cert-pem",
					"tlsKey":  "key-pem",
				},
				RedactWords: []string{"secret", "key-pem"},
			}
			requireNoDuplicateFlags(t, actual.Args)
			require.Equal(t, expected, actual)
		})

		t.Run("SkipVerifyWithoutCertificates", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, skipVerify: true}), redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--skip-tls-verification")
			require.Contains(t, actual.Args, "--redis.addr=rediss://username:secret@1.2.3.4:6379")
			require.Nil(t, actual.TextFiles)
			requireNoCertificateArgs(t, actual.Args)
		})

		t.Run("SkipVerifyWithCertificates", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, skipVerify: true, valkey: allCertificates}), redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--skip-tls-verification")
			require.Contains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.Contains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.Contains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
		})

		t.Run("CertificateAuthorityOnly", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: models.ValkeyOptions{SSLCa: "ca-pem"}}), redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.NotContains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.NotContains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
			require.Equal(t, map[string]string{"tlsCa": "ca-pem"}, actual.TextFiles)
		})

		t.Run("ClientCertificateWithoutCertificateAuthority", func(t *testing.T) {
			t.Parallel()

			options := models.ValkeyOptions{SSLCert: "cert-pem", SSLKey: "key-pem"}
			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: options}), redactSecrets, pmmAgentVersion)
			require.NotContains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.Contains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.Contains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
		})

		// Registration rejects a half client key pair; these cover rows stored before that
		// validation existed. The exporter calls log.Fatal on one, so neither flag is emitted.
		t.Run("ClientCertificateWithoutKey", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: models.ValkeyOptions{SSLCert: "cert-pem"}}), redactSecrets, pmmAgentVersion)
			require.NotContains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.NotContains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
			require.Nil(t, actual.TextFiles)
		})

		t.Run("PrivateKeyWithoutCertificate", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: models.ValkeyOptions{SSLKey: "key-pem"}}), redactSecrets, pmmAgentVersion)
			require.NotContains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
			require.NotContains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.Nil(t, actual.TextFiles)
		})

		// A CA-only setup still gets the CA flag; only the client pair is withheld.
		t.Run("CertificateAuthorityWithIncompleteKeyPair", func(t *testing.T) {
			t.Parallel()

			options := models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem"}
			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: options}), redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.NotContains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.NotContains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
			require.Equal(t, map[string]string{"tlsCa": "ca-pem"}, actual.TextFiles)
		})

		// Over a plaintext link the material is neither referenced nor shipped to the host.
		t.Run("CertificatesIgnoredWhenTLSDisabled", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{valkey: allCertificates}), redactSecrets, pmmAgentVersion)
			requireNoTLSArgs(t, actual.Args)
			require.Contains(t, actual.Args, "--redis.addr=redis://username:secret@1.2.3.4:6379")
			require.Nil(t, actual.TextFiles)
		})

		t.Run("SkipVerifyIgnoredWhenTLSDisabled", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{skipVerify: true, valkey: allCertificates}), redactSecrets, pmmAgentVersion)
			requireNoTLSArgs(t, actual.Args)
			require.Contains(t, actual.Args, "--redis.addr=redis://username:secret@1.2.3.4:6379")
		})

		t.Run("NoTLSArgumentsByDefault", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{}), redactSecrets, pmmAgentVersion)
			requireNoTLSArgs(t, actual.Args)
			require.Nil(t, actual.TextFiles)
		})

		t.Run("SocketConnection", func(t *testing.T) {
			t.Parallel()

			socketService := &models.Service{
				ServiceType: models.ValkeyServiceType,
				Socket:      new("/tmp/valkey.sock"),
			}

			actual := valkeyExporterConfig(node, socketService, newExporter(exporterFixture{tls: true, valkey: allCertificates}), redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.Contains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.Contains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
			require.Contains(t, actual.Args, "--redis.addr=unix:///tmp/valkey.sock")
			require.Contains(t, actual.Env, "REDIS_USER=username")
			require.Contains(t, actual.Env, "REDIS_PASSWORD=secret")
		})

		t.Run("SocketConnectionWithoutCredentials", func(t *testing.T) {
			t.Parallel()

			socketService := &models.Service{
				ServiceType: models.ValkeyServiceType,
				Socket:      new("/tmp/valkey.sock"),
			}
			exp := newExporter(exporterFixture{})
			exp.Username = nil
			exp.Password = nil

			actual := valkeyExporterConfig(node, socketService, exp, redactSecrets, pmmAgentVersion)
			require.Contains(t, actual.Args, "--redis.addr=unix:///tmp/valkey.sock")
			require.NotContains(t, actual.Env, "REDIS_USER=")
			require.NotContains(t, actual.Env, "REDIS_PASSWORD=")
		})

		// No feature gate applies: every flag exists in the exporter shipped since Valkey support landed.
		t.Run("UnknownAgentVersion", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, skipVerify: true, valkey: allCertificates}), redactSecrets, nil)
			require.Contains(t, actual.Args, "--skip-tls-verification")
			require.Contains(t, actual.Args, "--tls-ca-cert-file={{ .TextFiles.tlsCa }}")
			require.Contains(t, actual.Args, "--tls-client-cert-file={{ .TextFiles.tlsCert }}")
			require.Contains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
		})

		// The redaction list itself travels to the agent host, so the key may only appear
		// there when it is already being shipped as a text file.
		t.Run("PrivateKeyIsRedacted", func(t *testing.T) {
			t.Parallel()

			for name, tc := range map[string]struct {
				fixture  exporterFixture
				redacted bool
			}{
				"MutualTLS":                    {exporterFixture{tls: true, valkey: allCertificates}, true},
				"TLSDisabled":                  {exporterFixture{valkey: allCertificates}, false},
				"PrivateKeyWithoutCertificate": {exporterFixture{tls: true, valkey: models.ValkeyOptions{SSLCa: "ca-pem", SSLKey: "key-pem"}}, false},
				"ClientCertificateWithoutKey":  {exporterFixture{tls: true, valkey: models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem"}}, false},
			} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					actual := valkeyExporterConfig(node, service, newExporter(tc.fixture), redactSecrets, pmmAgentVersion)
					if tc.redacted {
						require.Contains(t, actual.RedactWords, "key-pem")
					} else {
						require.NotContains(t, actual.RedactWords, "key-pem")
					}
					require.NotContains(t, actual.RedactWords, "ca-pem")
					require.NotContains(t, actual.RedactWords, "cert-pem")
				})
			}
		})

		// Exposing secrets drops the redaction list only; the exporter still needs the material.
		t.Run("SecretsExposedOnRequest", func(t *testing.T) {
			t.Parallel()

			actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: allCertificates}), exposeSecrets, pmmAgentVersion)
			require.Nil(t, actual.RedactWords)
			require.Equal(t, "key-pem", actual.TextFiles["tlsKey"])
			require.Contains(t, actual.Args, "--tls-client-key-file={{ .TextFiles.tlsKey }}")
		})

		// pmm-agent renders the certificate contents as templates, so the delimiters have to
		// avoid anything the certificates themselves contain.
		t.Run("DelimitersAvoidCertificateContent", func(t *testing.T) {
			t.Parallel()

			for name, tc := range map[string]struct {
				options  models.ValkeyOptions
				expected string
			}{
				"ca": {models.ValkeyOptions{SSLCa: "ca {{ pem"}, "--tls-ca-cert-file=[[ .TextFiles.tlsCa ]]"},
				// The key pair travels as a unit, so each half needs its counterpart present
				// for the flag under test to be emitted at all.
				"cert": {models.ValkeyOptions{SSLCert: "cert {{ pem", SSLKey: "key-pem"}, "--tls-client-cert-file=[[ .TextFiles.tlsCert ]]"},
				"key":  {models.ValkeyOptions{SSLCert: "cert-pem", SSLKey: "key {{ pem"}, "--tls-client-key-file=[[ .TextFiles.tlsKey ]]"},
			} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					actual := valkeyExporterConfig(node, service, newExporter(exporterFixture{tls: true, valkey: tc.options}), redactSecrets, pmmAgentVersion)
					require.Equal(t, "[[", actual.TemplateLeftDelim)
					require.Equal(t, "]]", actual.TemplateRightDelim)
					require.Contains(t, actual.Args, tc.expected)
					require.Contains(t, actual.Args, "--web.listen-address=0.0.0.0:[[ .listen_port ]]")
					require.NotContains(t, strings.Join(actual.Args, " "), "{{")
				})
			}
		})

		t.Run("ArgumentsAreDeterministic", func(t *testing.T) {
			t.Parallel()

			fixture := exporterFixture{tls: true, skipVerify: true, valkey: allCertificates}

			first := valkeyExporterConfig(node, service, newExporter(fixture), redactSecrets, pmmAgentVersion)
			for range 10 {
				require.Equal(t, first.Args, valkeyExporterConfig(node, service, newExporter(fixture), redactSecrets, pmmAgentVersion).Args)
			}
		})
	})

	t.Run("UnixSocket", func(t *testing.T) {
		t.Parallel()

		socketService := &models.Service{
			ServiceType: models.ValkeyServiceType,
			Socket:      new("/var/opt/gitlab/redis/redis.socket"),
		}

		for name, tc := range map[string]struct {
			username    *models.AgentUsername
			password    *models.AgentPassword
			expectedEnv []string
		}{
			"WithoutCredentials": {
				expectedEnv: []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
				},
			},
			"UsernameAndPassword": {
				username: new(models.AgentUsername("valkey-user")),
				password: new(models.AgentPassword("valkey-pass")),
				expectedEnv: []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
					"REDIS_USER=valkey-user",
					"REDIS_PASSWORD=valkey-pass",
				},
			},
			"PasswordOnly": {
				password: new(models.AgentPassword("valkey-pass")),
				expectedEnv: []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
					"REDIS_PASSWORD=valkey-pass",
				},
			},
			"UsernameOnlyAsPassword": {
				username: new(models.AgentUsername("valkey-pass")),
				expectedEnv: []string{
					"REDIS_EXPORTER_BASIC_AUTH_USERNAME=pmm",
					"REDIS_EXPORTER_BASIC_AUTH_PASSWORD=agent-id",
					"REDIS_PASSWORD=valkey-pass",
				},
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				exporter := &models.Agent{
					AgentID:   "agent-id",
					AgentType: models.ValkeyExporterType,
					Username:  tc.username,
					Password:  tc.password,
				}

				actual := valkeyExporterConfig(node, socketService, exporter, redactSecrets, pmmAgentVersion)
				require.Contains(t, actual.Args, "--redis.addr=unix:///var/opt/gitlab/redis/redis.socket")
				require.Equal(t, tc.expectedEnv, actual.Env)
			})
		}
	})
}

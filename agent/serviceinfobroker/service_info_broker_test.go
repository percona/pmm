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

package serviceinfobroker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/percona/pmm/agent/config"
	"github.com/percona/pmm/agent/utils/tests"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

func TestServiceInfoBroker(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		req         *agentv1.ServiceInfoRequest
		expectedErr string
		panic       bool
	}{
		{
			name: "MySQL",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MySQL wrong params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "pmm-agent:pmm-agent-wrong-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `Error 1045 \(28000\): Access denied for user 'pmm-agent'@'.+' \(using password: YES\)`,
		},
		{
			name: "MySQL timeout",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},

		{
			name: "PostgreSQL",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-password@127.0.0.1:5432/postgres?connect_timeout=1&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "PostgreSQL wrong params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-wrong-password@127.0.0.1:5432/postgres?connect_timeout=1&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `pq: password authentication failed for user "pmm-agent"( \(\w+\))?`,
		},
		{
			name: "PostgreSQL timeout",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-password@127.0.0.1:5432/postgres?connect_timeout=10&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},

		// Use MySQL for ProxySQL tests for now.
		// TODO https://jira.percona.com/browse/PMM-4930
		// NOTE the above will also fix the error `Error 1193 (HY000): Unknown system variable 'admin-version'`
		{
			name: "ProxySQL/MySQL",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `Error 1193 \(HY000\): Unknown system variable 'admin-version'`,
		},
		{
			name: "ProxySQL/MySQL wrong params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "pmm-agent:pmm-agent-wrong-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `Error 1045 \(28000\): Access denied for user 'pmm-agent'@'.+' \(using password: YES\)`,
		},
		{
			name: "ProxySQL/MySQL timeout",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},
		{
			name: "Invalid service type",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `unknown service type: SERVICE_TYPE_UNSPECIFIED`,
			panic:       true,
		},
		{
			name: "Unknown service type",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType(12345),
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `unknown service type: 12345`,
			panic:       true,
		},
		{
			name: "Valkey",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "redis://default:pmm-agent_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "Valkey wrong params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "redis://default:pmm-agent_wrong_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `WRONGPASS invalid username-password pair or user is disabled.`,
		},
		{
			name: "Valkey timeout",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "redis://default:pmm-agent_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `dial tcp 127.0.0.1:6379: i/o timeout`,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfgStorage := config.NewStorage(&config.Config{
				Paths: config.Paths{TempDir: t.TempDir()},
			})
			c := New(cfgStorage)

			if tt.panic {
				require.PanicsWithValue(t, tt.expectedErr, func() {
					c.GetInfoFromService(context.Background(), tt.req, 0)
				})
				return
			}

			resp := c.GetInfoFromService(context.Background(), tt.req, 0)
			require.NotNil(t, resp)
			if tt.expectedErr == "" {
				assert.Empty(t, resp.Error)
			} else {
				require.NotEmpty(t, resp.Error)
				assert.Regexp(t, `^`+tt.expectedErr+`$`, resp.Error)
			}
		})
	}

	t.Run("TableCount", func(t *testing.T) {
		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})
		c := New(cfgStorage)
		resp := c.GetInfoFromService(context.Background(), &agentv1.ServiceInfoRequest{
			Dsn:  "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
			Type: inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
		}, 0)
		require.NotNil(t, resp)
		assert.InDelta(t, 250, resp.TableCount, 150)
	})

	t.Run("PostgreSQLOptions", func(t *testing.T) {
		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})
		c := New(cfgStorage)
		resp := c.GetInfoFromService(context.Background(), &agentv1.ServiceInfoRequest{
			Dsn:  tests.GetTestPostgreSQLDSN(t),
			Type: inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
		}, 0)
		require.NotNil(t, resp)
		assert.Equal(t, []string{"postgres", "pmm-agent"}, resp.DatabaseList)
		assert.Empty(t, *resp.PgsmVersion)
	})
}

func TestServiceInfoBrokerMongoDB(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		req         *agentv1.ServiceInfoRequest
		expectedErr string
		panic       bool
	}{
		{
			name: "MongoDB with no auth",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://127.0.0.1:27019/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MongoDB with no auth with params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27019/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `.*auth error: (sasl conversation error: )?unable to authenticate using mechanism "[\w-]+": ` +
				`\(AuthenticationFailed\) Authentication failed.`,
		},
		{
			name: "MongoDB",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MongoDB wrong params",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://root:root-password-wrong@127.0.0.1:27017/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `.*auth error: (sasl conversation error: )?unable to authenticate using mechanism "[\w-]+": ` +
				`\(AuthenticationFailed\) Authentication failed.`,
		},
		{
			name: "MongoDB timeout",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017/admin?connectTimeoutMS=10000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `.*context deadline exceeded.*`,
		},
		{
			name: "MongoDB no database",
			req: &agentv1.ServiceInfoRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `error parsing uri: must have a / before the query \?`,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfgStorage := config.NewStorage(&config.Config{
				Paths: config.Paths{TempDir: t.TempDir()},
			})
			c := New(cfgStorage)

			if tt.panic {
				require.PanicsWithValue(t, tt.expectedErr, func() {
					c.GetInfoFromService(context.Background(), tt.req, 0)
				})
				return
			}

			resp := c.GetInfoFromService(context.Background(), tt.req, 0)
			require.NotNil(t, resp)
			if tt.expectedErr == "" {
				assert.Empty(t, resp.Error)
			} else {
				require.NotEmpty(t, resp.Error)
				assert.Regexp(t, `^`+tt.expectedErr+`$`, resp.Error)
			}
		})
	}

	t.Run("MongoDB no params", func(t *testing.T) {
		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})
		c := New(cfgStorage)

		req := &agentv1.ServiceInfoRequest{
			Dsn:     "mongodb://127.0.0.1:27017/admin?connectTimeoutMS=1000",
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}

		resp := c.GetInfoFromService(context.Background(), req, 0)
		require.NotNil(t, resp)

		if resp.Error != "" {
			// MongoDB 8.2.0 introduced mandatory authentication even for localhost connections
			ttErr := `\(Unauthorized\) Command buildInfo requires authentication`
			require.NotEmpty(t, resp.Error)
			assert.Regexp(t, `^`+ttErr+`$`, resp.Error)
		}
	})

	t.Run("MongoDBWithSSL", func(t *testing.T) {
		mongoDBDSNWithSSL, mongoDBTextFiles := tests.GetTestMongoDBWithSSLDSN(t, "../")

		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})

		c := New(cfgStorage)
		resp := c.GetInfoFromService(context.Background(), &agentv1.ServiceInfoRequest{
			Dsn:       mongoDBDSNWithSSL,
			Type:      inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
			Timeout:   durationpb.New(30 * time.Second),
			TextFiles: mongoDBTextFiles,
		}, rand.Uint32())
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
	})
}

func TestExtractValkeyVersion(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name            string
		input           string
		expectedVersion string
		expectedError   string
	}

	cases := []testCase{
		{
			name: "Valid Valkey version",
			input: `# Server
redis_version:7.2.4
server_name:valkey
valkey_version:8.1.1
valkey_release_stage:ga
redis_git_sha1:00000000
redis_git_dirty:0
redis_build_id:5beb99de11516a6b
server_mode:standalone
os:Linux 6.13.7-orbstack-00283-g9d1400e7e9c6 aarch64
arch_bits:64
monotonic_clock:POSIX clock_gettime
multiplexing_api:epoll
gcc_version:12.2.0
process_id:1
process_supervised:no
run_id:db51448e49fb73ce02ccbab88ff56f6eddef6a90
tcp_port:6379
`,
			expectedVersion: "8.1.1",
		},
		{
			name: "No Valkey version, but Redis version present",
			input: `# Server
redis_version:7.2.4
server_name:valkey
valkey_release_stage:ga
redis_git_sha1:00000000
redis_git_dirty:0
redis_build_id:5beb99de11516a6b
server_mode:standalone
os:Linux 6.13.7-orbstack-00283-g9d1400e7e9c6 aarch64
arch_bits:64
monotonic_clock:POSIX clock_gettime
multiplexing_api:epoll
gcc_version:12.2.0
process_id:1
process_supervised:no
run_id:db51448e49fb73ce02ccbab88ff56f6eddef6a90
tcp_port:6379
`,
			expectedVersion: "7.2.4",
		},
		{
			name:          "Empty INFO string",
			input:         "",
			expectedError: "failed to get Valkey version",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			extractedVersion, err := extractValkeyVersion(tc.input)
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedError)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.expectedVersion, extractedVersion)
			}
		})
	}
}

func TestGetValkeyInfoUnixSocket(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "valkey.sock")
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", sockPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	const infoPayload = "# Server\nvalkey_version:8.0.1\n"

	var (
		mu       sync.Mutex
		authCmds [][]string
	)
	resetAuth := func() {
		mu.Lock()
		authCmds = nil
		mu.Unlock()
	}
	getAuth := func() [][]string {
		mu.Lock()
		defer mu.Unlock()
		out := make([][]string, len(authCmds))
		copy(out, authCmds)
		return out
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if !strings.HasPrefix(line, "*") {
						continue
					}
					count, err := strconv.Atoi(strings.TrimSpace(line[1:]))
					if err != nil {
						return
					}
					args := make([]string, 0, count)
					for range count {
						lenLine, err := r.ReadString('\n')
						if err != nil {
							return
						}
						argLen, err := strconv.Atoi(strings.TrimSpace(lenLine[1:]))
						if err != nil {
							return
						}
						buf := make([]byte, argLen+2)
						_, err = io.ReadFull(r, buf)
						if err != nil {
							return
						}
						args = append(args, string(buf[:argLen]))
					}
					if len(args) == 0 {
						continue
					}
					switch strings.ToUpper(args[0]) {
					case "AUTH":
						mu.Lock()
						authCmds = append(authCmds, args)
						mu.Unlock()
						_, _ = c.Write([]byte("+OK\r\n"))
					case "INFO":
						_, _ = fmt.Fprintf(c, "$%d\r\n%s\r\n", len(infoPayload), infoPayload)
					}
				}
			}(conn)
		}
	}()

	cfgStorage := config.NewStorage(&config.Config{
		Paths: config.Paths{TempDir: t.TempDir()},
	})
	sib := New(cfgStorage)

	t.Run("without credentials", func(t *testing.T) {
		resetAuth()
		resp := sib.GetInfoFromService(t.Context(), &agentv1.ServiceInfoRequest{
			Dsn:     "unix://" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 1)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, "8.0.1", resp.Version)
		assert.Empty(t, getAuth())
	})

	t.Run("with credentials", func(t *testing.T) {
		resetAuth()
		resp := sib.GetInfoFromService(t.Context(), &agentv1.ServiceInfoRequest{
			Dsn:     "unix://default:secret@" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 2)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, "8.0.1", resp.Version)
		assert.Equal(t, [][]string{{"AUTH", "default", "secret"}}, getAuth())
	})

	t.Run("with password only", func(t *testing.T) {
		resetAuth()
		resp := sib.GetInfoFromService(t.Context(), &agentv1.ServiceInfoRequest{
			Dsn:     "unix://secret@" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 3)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, "8.0.1", resp.Version)
		assert.Equal(t, [][]string{{"AUTH", "secret"}}, getAuth())
	})

	t.Run("with tls enabled", func(t *testing.T) {
		resetAuth()
		resp := sib.GetInfoFromService(t.Context(), &agentv1.ServiceInfoRequest{
			Dsn:     "unix://" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
			Tls:     true,
		}, 4)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, "8.0.1", resp.Version)
		assert.Empty(t, getAuth())
	})
}

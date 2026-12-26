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

package connectionchecker

import (
	"bufio"
	"context"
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

func TestConnectionChecker(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		req         *agentv1.CheckConnectionRequest
		expectedErr string
		panic       bool
	}{
		{
			name: "MySQL",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MySQL wrong params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "pmm-agent:pmm-agent-wrong-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `Error 1045 \(28000\): Access denied for user 'pmm-agent'@'.+' \(using password: YES\)`,
		},
		{
			name: "MySQL timeout",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},

		{
			name: "MongoDB with no auth",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://127.0.0.1:27019/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MongoDB with no auth with params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27019/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `.*auth error: (sasl conversation error: )?unable to authenticate using mechanism "[\w-]+": ` +
				`\(AuthenticationFailed\) Authentication failed.`,
		},
		{
			name: "MongoDB",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "MongoDB no params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://127.0.0.1:27017/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `\(Unauthorized\) (?:command getDiagnosticData requires authentication|` +
				`there are no users authenticated|` +
				`not authorized on admin to execute command \{ getDiagnosticData\: 1 \})`,
		},
		{
			name: "MongoDB wrong params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://root:root-password-wrong@127.0.0.1:27017/admin?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `.*auth error: (sasl conversation error: )?unable to authenticate using mechanism "[\w-]+": ` +
				`\(AuthenticationFailed\) Authentication failed.`,
		},
		{
			name: "MongoDB timeout",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017/admin?connectTimeoutMS=10000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `.*context deadline exceeded.*`,
		},
		{
			name: "MongoDB no database",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://root:root-password@127.0.0.1:27017?connectTimeoutMS=1000",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `error parsing uri: must have a / before the query \?`,
		},
		{
			// An arbiter stores no users, so it is added without credentials even with authentication enabled.
			name: "MongoDB arbiter",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "mongodb://127.0.0.1:27025/admin?connectTimeoutMS=1000&directConnection=true",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},

		{
			name: "PostgreSQL",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-password@127.0.0.1:5432/postgres?connect_timeout=1&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "PostgreSQL wrong params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-wrong-password@127.0.0.1:5432/postgres?connect_timeout=1&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `pq: password authentication failed for user "pmm-agent"( \(\w+\))?`,
		},
		{
			name: "PostgreSQL timeout",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "postgres://pmm-agent:pmm-agent-password@127.0.0.1:5432/postgres?connect_timeout=10&sslmode=disable",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_POSTGRESQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},
		{
			name: "Valkey",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "redis://default:pmm-agent_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "Valkey wrong params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "redis://default:pmm-agent_wrong_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `WRONGPASS invalid username-password pair or user is disabled.`,
		},
		{
			name: "Valkey timeout",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "redis://default:pmm-agent_password@127.0.0.1:6379",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `dial tcp 127.0.0.1:6379: i/o timeout`,
		},

		// Use MySQL for ProxySQL tests for now.
		// TODO https://jira.percona.com/browse/PMM-4930
		{
			name: "ProxySQL/MySQL",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
		},
		{
			name: "ProxySQL/MySQL wrong params",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "pmm-agent:pmm-agent-wrong-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(3 * time.Second),
			},
			expectedErr: `Error 1045 \(28000\): Access denied for user 'pmm-agent'@'.+' \(using password: YES\)`,
		},
		{
			name: "ProxySQL/MySQL timeout",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_PROXYSQL_SERVICE,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `context deadline exceeded`,
		},
		{
			name: "Invalid service type",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType_SERVICE_TYPE_UNSPECIFIED,
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `unknown service type: SERVICE_TYPE_UNSPECIFIED`,
			panic:       true,
		},
		{
			name: "Unknown service type",
			req: &agentv1.CheckConnectionRequest{
				Dsn:     "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=10s",
				Type:    inventoryv1.ServiceType(12345),
				Timeout: durationpb.New(time.Nanosecond),
			},
			expectedErr: `unknown service type: 12345`,
			panic:       true,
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
					c.Check(context.Background(), tt.req, 0)
				})
				return
			}

			resp := c.Check(context.Background(), tt.req, 0)
			require.NotNil(t, resp)
			if tt.expectedErr == "" {
				assert.Empty(t, resp.Error)
			} else {
				require.NotEmpty(t, resp.Error)
				assert.Regexp(t, `(?i)^`+tt.expectedErr+`$`, resp.Error)
			}
		})
	}

	t.Run("Stats should be empty", func(t *testing.T) {
		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})
		c := New(cfgStorage)
		resp := c.Check(context.Background(), &agentv1.CheckConnectionRequest{
			Dsn:  "root:root-password@tcp(127.0.0.1:3306)/?clientFoundRows=true&parseTime=true&timeout=1s",
			Type: inventoryv1.ServiceType_SERVICE_TYPE_MYSQL_SERVICE,
		}, 0)
		require.NotNil(t, resp)
	})

	t.Run("MongoDBWithSSL", func(t *testing.T) {
		mongoDBDSNWithSSL, mongoDBTextFiles := tests.GetTestMongoDBWithSSLDSN(t, "../")

		cfgStorage := config.NewStorage(&config.Config{
			Paths: config.Paths{TempDir: t.TempDir()},
		})

		c := New(cfgStorage)
		resp := c.Check(context.Background(), &agentv1.CheckConnectionRequest{
			Dsn:       mongoDBDSNWithSSL,
			Type:      inventoryv1.ServiceType_SERVICE_TYPE_MONGODB_SERVICE,
			Timeout:   durationpb.New(30 * time.Second),
			TextFiles: mongoDBTextFiles,
		}, rand.Uint32())
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
	})
}

func TestCheckValkeyConnectionUnixSocket(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "valkey.sock")
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", sockPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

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
					if strings.EqualFold(args[0], "AUTH") {
						mu.Lock()
						authCmds = append(authCmds, args)
						mu.Unlock()
					}
					_, _ = c.Write([]byte("+OK\r\n"))
				}
			}(conn)
		}
	}()

	cfgStorage := config.NewStorage(&config.Config{
		Paths: config.Paths{TempDir: t.TempDir()},
	})
	cc := New(cfgStorage)

	t.Run("without credentials", func(t *testing.T) {
		resetAuth()
		resp := cc.Check(t.Context(), &agentv1.CheckConnectionRequest{
			Dsn:     "unix://" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 1)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Empty(t, getAuth())
	})

	t.Run("with credentials", func(t *testing.T) {
		resetAuth()
		resp := cc.Check(t.Context(), &agentv1.CheckConnectionRequest{
			Dsn:     "unix://default:secret@" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 2)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, [][]string{{"AUTH", "default", "secret"}}, getAuth())
	})

	t.Run("with password only", func(t *testing.T) {
		resetAuth()
		resp := cc.Check(t.Context(), &agentv1.CheckConnectionRequest{
			Dsn:     "unix://secret@" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
		}, 3)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Equal(t, [][]string{{"AUTH", "secret"}}, getAuth())
	})

	t.Run("with tls enabled", func(t *testing.T) {
		resetAuth()
		resp := cc.Check(t.Context(), &agentv1.CheckConnectionRequest{
			Dsn:     "unix://" + sockPath,
			Type:    inventoryv1.ServiceType_SERVICE_TYPE_VALKEY_SERVICE,
			Timeout: durationpb.New(3 * time.Second),
			Tls:     true,
		}, 4)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Error)
		assert.Empty(t, getAuth())
	})
}

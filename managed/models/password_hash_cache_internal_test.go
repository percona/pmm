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

package models

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

type webConfigYAML struct {
	BasicAuthUsers map[string]string `yaml:"basic_auth_users"`
}

func TestPasswordHashCache(t *testing.T) {
	t.Parallel()

	t.Run("cache hit computes once", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(8)
		var calls atomic.Int32
		compute := func(password, salt string) (string, error) {
			calls.Add(1)
			return "hash:" + password + ":" + salt, nil
		}

		first, err := cache.getOrCompute("secret", "salt-123456789012", compute)
		require.NoError(t, err)
		second, err := cache.getOrCompute("secret", "salt-123456789012", compute)
		require.NoError(t, err)

		require.Equal(t, "hash:secret:salt-123456789012", first)
		require.Equal(t, first, second)
		require.Equal(t, int32(1), calls.Load())
	})

	t.Run("distinct keys and length-prefixed boundary isolation", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(8)
		var calls atomic.Int32
		compute := func(password, salt string) (string, error) {
			calls.Add(1)
			return "pw=" + password + "|salt=" + salt, nil
		}

		// Boundary split ("ab", "c") vs ("a", "bc") must produce distinct keys.
		h1, err := cache.getOrCompute("ab", "c", compute)
		require.NoError(t, err)
		h2, err := cache.getOrCompute("a", "bc", compute)
		require.NoError(t, err)
		h3, err := cache.getOrCompute("ab", "d", compute)
		require.NoError(t, err)
		h4, err := cache.getOrCompute("xy", "c", compute)
		require.NoError(t, err)

		require.Equal(t, "pw=ab|salt=c", h1)
		require.Equal(t, "pw=a|salt=bc", h2)
		require.Equal(t, "pw=ab|salt=d", h3)
		require.Equal(t, "pw=xy|salt=c", h4)
		require.Equal(t, int32(4), calls.Load())
	})

	t.Run("errors are not cached", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(8)
		var calls atomic.Int32
		expectedErr := errors.New("bcrypt failure")

		_, err := cache.getOrCompute("secret", "salt", func(_, _ string) (string, error) {
			calls.Add(1)
			return "", expectedErr
		})
		require.ErrorIs(t, err, expectedErr)

		hash, err := cache.getOrCompute("secret", "salt", func(_, _ string) (string, error) {
			calls.Add(1)
			return "recovered-hash", nil
		})
		require.NoError(t, err)
		require.Equal(t, "recovered-hash", hash)
		require.Equal(t, int32(2), calls.Load())

		// Subsequent call hits the cached recovered value.
		hash2, err := cache.getOrCompute("secret", "salt", func(_, _ string) (string, error) {
			calls.Add(1)
			return "should-not-run", nil
		})
		require.NoError(t, err)
		require.Equal(t, "recovered-hash", hash2)
		require.Equal(t, int32(2), calls.Load())
	})

	t.Run("LRU eviction removes least recently used entry", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(2)
		var calls atomic.Int32
		compute := func(password, salt string) (string, error) {
			calls.Add(1)
			return password + ":" + salt, nil
		}

		// Populate A and B.
		_, err := cache.getOrCompute("A", "s", compute)
		require.NoError(t, err)
		_, err = cache.getOrCompute("B", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(2), calls.Load())

		// Touch A so B becomes least recently used.
		_, err = cache.getOrCompute("A", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(2), calls.Load())

		// Insert C: should evict B and keep A.
		_, err = cache.getOrCompute("C", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(3), calls.Load())

		// A is still cached; B must be recomputed.
		_, err = cache.getOrCompute("A", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(3), calls.Load())

		_, err = cache.getOrCompute("B", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(4), calls.Load())
	})

	t.Run("non-positive capacity bypasses caching", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(0)
		var calls atomic.Int32
		compute := func(password, salt string) (string, error) {
			calls.Add(1)
			return password + ":" + salt, nil
		}

		_, err := cache.getOrCompute("A", "s", compute)
		require.NoError(t, err)
		_, err = cache.getOrCompute("A", "s", compute)
		require.NoError(t, err)
		require.Equal(t, int32(2), calls.Load())
	})

	t.Run("concurrent singleflight deduplicates same key without blocking other keys", func(t *testing.T) {
		t.Parallel()

		cache := newPasswordHashCache(16)
		const goroutines = 32

		var sameKeyCalls atomic.Int32
		started := make(chan struct{})
		release := make(chan struct{})

		var wg sync.WaitGroup
		results := make([]string, goroutines)
		errs := make([]error, goroutines)

		for i := range goroutines {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				results[idx], errs[idx] = cache.getOrCompute("same-pw", "same-salt", func(_, _ string) (string, error) {
					if sameKeyCalls.Add(1) == 1 {
						close(started)
					}
					<-release
					return "shared-hash", nil
				})
			}(i)
		}

		// Wait until the single compute for ("same-pw", "same-salt") is in flight.
		<-started

		// While ("same-pw", "same-salt") is blocked in compute, a different key must complete immediately.
		otherHash, err := cache.getOrCompute("other-pw", "other-salt", func(pw, salt string) (string, error) {
			return pw + ":" + salt, nil
		})
		require.NoError(t, err)
		require.Equal(t, "other-pw:other-salt", otherHash)

		close(release)
		wg.Wait()

		require.Equal(t, int32(1), sameKeyCalls.Load())
		for i := range goroutines {
			require.NoError(t, errs[i])
			require.Equal(t, "shared-hash", results[i])
		}
	})
}

func TestAgentBuildWebConfigFile(t *testing.T) {
	t.Run("repeated calls produce identical valid bcrypt hash", func(t *testing.T) {
		agent := &Agent{
			AgentID: "/agent_id/01234567-89ab-cdef-0123-456789abcdef",
		}

		first, err := agent.BuildWebConfigFile()
		require.NoError(t, err)

		second, err := agent.BuildWebConfigFile()
		require.NoError(t, err)
		require.Equal(t, first, second)

		var cfg webConfigYAML
		require.NoError(t, yaml.Unmarshal([]byte(first), &cfg))
		hash := cfg.BasicAuthUsers["pmm"]
		require.NotEmpty(t, hash)
		require.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte(agent.GetAgentPassword())))
	})

	t.Run("password or agent ID change produces distinct valid hash", func(t *testing.T) {
		pw1 := AgentAgentPassword("first-password")
		pw2 := AgentAgentPassword("second-password")

		agent1 := &Agent{
			AgentID:       "/agent_id/01234567-89ab-cdef-0123-456789abcdef",
			AgentPassword: &pw1,
		}
		agent2 := &Agent{
			AgentID:       "/agent_id/01234567-89ab-cdef-0123-456789abcdef",
			AgentPassword: &pw2,
		}
		agent3 := &Agent{
			AgentID:       "/agent_id/fedcba98-7654-3210-fedc-ba9876543210",
			AgentPassword: &pw1,
		}

		cfg1, err := agent1.BuildWebConfigFile()
		require.NoError(t, err)
		cfg2, err := agent2.BuildWebConfigFile()
		require.NoError(t, err)
		cfg3, err := agent3.BuildWebConfigFile()
		require.NoError(t, err)

		require.NotEqual(t, cfg1, cfg2)
		require.NotEqual(t, cfg1, cfg3)

		for _, tc := range []struct {
			raw      string
			password string
		}{
			{raw: cfg1, password: string(pw1)},
			{raw: cfg2, password: string(pw2)},
			{raw: cfg3, password: string(pw1)},
		} {
			var parsed webConfigYAML
			require.NoError(t, yaml.Unmarshal([]byte(tc.raw), &parsed))
			require.NoError(t, bcrypt.CompareHashAndPassword([]byte(parsed.BasicAuthUsers["pmm"]), []byte(tc.password)))
		}
	})

	t.Run("HashPassword override bypasses default cache", func(t *testing.T) {
		origHashPassword := HashPassword
		t.Cleanup(func() {
			HashPassword = origHashPassword
		})

		calls := 0
		HashPassword = func(password, _ string) (string, error) {
			calls++
			return "stub-" + password, nil
		}

		agent := &Agent{AgentID: "/agent_id/override-test-agent"}
		out1, err := agent.BuildWebConfigFile()
		require.NoError(t, err)
		out2, err := agent.BuildWebConfigFile()
		require.NoError(t, err)

		require.Equal(t, 2, calls)
		require.Equal(t, "basic_auth_users:\n    pmm: stub-/agent_id/override-test-agent\n", out1)
		require.Equal(t, out1, out2)
	})
}

func BenchmarkAgentBuildWebConfigFile(b *testing.B) {
	agent := &Agent{
		AgentID: "/agent_id/01234567-89ab-cdef-0123-456789abcdef",
	}

	// Warm up once to measure steady-state SetState rebuilds for an existing exporter.
	_, err := agent.BuildWebConfigFile()
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, err = agent.BuildWebConfigFile()
		if err != nil {
			b.Fatal(err)
		}
	}
}

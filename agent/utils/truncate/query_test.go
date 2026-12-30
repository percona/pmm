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

package truncate

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestQuery(t *testing.T) {
	for q, expected := range map[string]struct {
		query     string
		truncated bool
	}{
		"abcd":    {"abcd", false},
		"абвг":    {"абвг", true}, // 8 runes
		"abcde":   {"abcde", false},
		"абвгд":   {"абвгд", true}, // 10 runes
		"абвгде":  {"а ...", true},
		"абвгдеё": {"а ...", true},

		// Unicode replacement characters
		"\xff\xff\xff\xff\xff":     {"\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD", false},
		"\xff\xff\xff\xff\xff\xff": {"\uFFFD ...", true},
	} {
		query, truncated := Query(q, 5, GetDefaultMaxQueryLength())
		assert.Equal(t, expected.query, query)
		assert.Equal(t, expected.truncated, truncated)
	}
}

func TestQueryLimits(t *testing.T) {
	for _, tc := range []struct {
		name      string
		q         string
		limit     int32
		query     string
		truncated bool
	}{
		{"no limit", "abcdef", -1, "abcdef", false},
		{"no limit, non-ASCII", "абвгде", -1, "абвгде", false},
		{"no limit, dots at the end", "abc...", -1, "abc...", false},
		{"no limit, invalid bytes", "a\xff\xfeb", -1, "a\uFFFD\uFFFDb", false},

		{"default limit reached", strings.Repeat("a", 2048), 0, strings.Repeat("a", 2048), false},
		{"default limit exceeded", strings.Repeat("a", 2049), 0, strings.Repeat("a", 2044) + " ...", true},

		{"empty", "", 1, "", false},
		{"limit 1 reached", "a", 1, "a", false},
		{"limit 1 exceeded", "ab", 1, " ...", true},
		{"limit 3 reached", "abc", 3, "abc", false},
		{"limit 3 exceeded", "abcd", 3, " ...", true},
		{"limit 4 reached", "abcd", 4, "abcd", false},
		{"limit 4 exceeded", "abcde", 4, " ...", true},
		{"limit 5 exceeded", "abcdef", 5, "a ...", true},

		{"dots at the end", "ab...", 5, "ab...", true},
		{"non-ASCII below the limit", "аб", 5, "аб", true},

		{"invalid byte before the cut", "\xffbcdefg", 6, "\uFFFDb ...", true},
		{"invalid byte at the cut", "ab\xffdefg", 6, "ab ...", true},
		{"invalid byte after the cut", "abcdef\xff", 6, "ab ...", true},
		{"character split at the end", "ab\xd0", 5, "ab\uFFFD", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query, truncated := Query(tc.q, tc.limit, GetDefaultMaxQueryLength())
			assert.Equal(t, tc.query, query)
			assert.Equal(t, tc.truncated, truncated)
		})
	}
}

// TestQueryAllocations is the regression test for PMM-15544: the memory used must depend on what is kept of the query,
// not on its size.
func TestQueryAllocations(t *testing.T) { //nolint:paralleltest // it measures the allocations of the whole process
	const (
		size     = 10 * 1024 * 1024
		maxAlloc = 1024 * 1024
	)

	for _, tc := range []struct {
		name  string
		q     string
		limit int32
	}{
		{"default limit", strings.Repeat("A", size), 0},
		{"default limit, invalid bytes", strings.Repeat("\xff", size), 0},
		{"no limit", strings.Repeat("A", size), -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			query, _ := Query(tc.q, tc.limit, GetDefaultMaxQueryLength())
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(query)

			assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(maxAlloc))
		})
	}
}

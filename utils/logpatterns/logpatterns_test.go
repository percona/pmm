// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package logpatterns

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExprWrapsEveryRule(t *testing.T) {
	t.Parallel()

	expr := Expr("Body")
	assert.True(t, strings.HasPrefix(expr, "substringUTF8("), expr)
	assert.True(t, strings.HasSuffix(expr, ", 1, 200)"), expr)
	assert.Len(t, rules, 12)
	assert.Equal(t, len(rules), strings.Count(expr, "replaceRegexpAll("))
	assert.Contains(t, expr, "replaceRegexpAll(substringUTF8(Body, 1, 1024), ", "the first rule reads the cut line")
	assert.Equal(t, "cityHash64("+expr+")", HashExpr("Body"))
}

func TestExprQuotesColons(t *testing.T) {
	t.Parallel()

	assert.NotContains(t, Expr("Body"), ":")
	assert.Contains(t, Expr("Body"), `\x3A`)
}

func TestRulesCompile(t *testing.T) {
	t.Parallel()

	// ClickHouse and Go both use the RE2 syntax.
	for _, r := range rules {
		_, err := regexp.Compile(r[0])
		require.NoError(t, err, r[0])
	}
}

func TestRulesMaskQuotedValues(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]string{
		"Can't open file: './shop/orders.ibd' (errno: 2)": "Can't open file: '?' (errno: ?)",
		"Can't find record in 'users'":                    "Can't find record in '?'",
		`Couldn't read "a b" or "c"`:                      "Couldn't read '?' or '?'",
		"the servers' table 'x' isn't there":              "the servers' table '?' isn't there",
		"'root'@'10.0.0.1' denied":                        "'?'@'?' denied",
		"IN ('a','b', 'c')":                               "IN ('?')",
		"name='it''s', x=\"y\"'z'":                        "name='?', x='?'",
		"N'Smith, J.' AND p = 'hunter two'":               "N'?' AND p = '?'",
		"(E'al''ice', _binary'a b.', X'1F', b'101')":      "(E'?', _binary'?', X'?', b'?')",
		`_utf8mb4"a b" isn't L"c d"`:                      "_utf8mb4'?' isn't L'?'",
		"Can't find _id for 'users'":                      "Can't find _id for '?'",
	} {
		got := line
		for _, r := range rules {
			got = regexp.MustCompile(r[0]).ReplaceAllString(got, strings.ReplaceAll(r[1], `\1`, "${1}"))
		}
		assert.Equal(t, want, got, line)
	}
}

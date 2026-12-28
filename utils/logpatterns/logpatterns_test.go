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

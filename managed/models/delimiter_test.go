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

package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestTemplateDelimsPair(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		str      []string
		expected models.DelimiterPair
	}{
		"no strings":     {expected: models.DelimiterPair{Left: "{{", Right: "}}"}},
		"no collision":   {str: []string{"password"}, expected: models.DelimiterPair{Left: "{{", Right: "}}"}},
		"curly braces":   {str: []string{"pa{{ss"}, expected: models.DelimiterPair{Left: "[[", Right: "]]"}},
		"right only":     {str: []string{"pa}}ss"}, expected: models.DelimiterPair{Left: "[[", Right: "]]"}},
		"all pairs used": {str: []string{"{{[[((<<<%"}, expected: models.DelimiterPair{Left: "{{{", Right: "}}}"}},
		"all pairs and triple braces used": {
			str:      []string{"{{{[[((<<<%"},
			expected: models.DelimiterPair{Left: "[[[", Right: "]]]"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.expected, models.TemplateDelimsPair(tc.str...))
		})
	}

	t.Run("never panics and never collides", func(t *testing.T) {
		t.Parallel()

		var sb strings.Builder
		for _, n := range []int{2, 3, 5, 10} {
			for _, b := range []string{"{", "}", "[", "]", "(", ")", "<", ">", "%"} {
				sb.WriteString(strings.Repeat(b, n))
			}
		}
		s := sb.String()

		var p models.DelimiterPair
		require.NotPanics(t, func() { p = models.TemplateDelimsPair(s, "{{", "<%") })
		assert.NotContains(t, s, p.Left)
		assert.NotContains(t, s, p.Right)
		assert.NotEmpty(t, p.Left)
		assert.NotEmpty(t, p.Right)
	})
}

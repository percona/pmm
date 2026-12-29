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

package stringsafe

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEscape(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		in   string
		want string
	}{
		"plain":             {in: "node-abc", want: "node-abc"},
		"printable unicode": {in: "café 日本", want: "café 日本"},
		"empty":             {in: "", want: ""},
		"newline":           {in: "node-1\nWARN forged", want: `node-1\nWARN forged`},
		"carriage return":   {in: "a\rb", want: `a\rb`},
		"tab":               {in: "tab\there", want: `tab\there`},
		"escape sequence":   {in: "abc\x1b[31m", want: `abc\x1b[31m`},
		"nul":               {in: "a\x00b", want: `a\x00b`},
		"backslash":         {in: `a\nb`, want: `a\\nb`},
		"quote kept":        {in: `say "hi"`, want: `say "hi"`},
		"line separator":    {in: "x\u2028y", want: `x\u2028y`},
		"zero width space":  {in: "zero\u200bwidth", want: `zero\u200bwidth`},
		"c1 control":        {in: "a\u0085b", want: `a\x85b`},
		"invalid utf8":      {in: "a\xffb", want: `a\xffb`},
		"supplementary":     {in: "a\U000e0001b", want: `a\U000e0001b`},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, Escape(tc.in))
		})
	}
}

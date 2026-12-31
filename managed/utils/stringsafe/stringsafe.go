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

// Package stringsafe escapes backslashes, control and non-printable characters, and invalid UTF-8 so strings print on one line.
package stringsafe

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLatin1 = 0xff
	maxBMP    = 0xffff
)

// Escape returns s with backslashes and non-printable characters replaced by escapes.
func Escape(s string) string {
	var b strings.Builder

	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size

		switch {
		// Bytes that are not valid UTF-8 are written as two hex digits.
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i-1])
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		// Runes up to U+00FF are written as two hex digits.
		case r <= maxLatin1:
			fmt.Fprintf(&b, `\x%02x`, r)
		// Runes up to U+FFFF are written as four hex digits.
		case r <= maxBMP:
			fmt.Fprintf(&b, `\u%04x`, r)
		// Runes above U+FFFF are written as eight hex digits.
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}

	return b.String()
}

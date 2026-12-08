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

import "strings"

// DelimiterPair contains a pair of safe template delimiters.
type DelimiterPair struct {
	Left  string
	Right string
}

var pairs = []DelimiterPair{
	{Left: "{{", Right: "}}"},
	{Left: "[[", Right: "]]"},
	{Left: "((", Right: "))"},
	{Left: "<<", Right: ">>"},
	{Left: "<%", Right: "%>"},
}

// TemplateDelimsPair returns a pair of safe template delimiters that are not present in any given string.
// It prefers the predefined pairs; if all of them collide with the given strings, it falls back to
// longer delimiters built by repeating the brackets of a predefined pair (e.g. "{{{" and "}}}").
// A run longer than every given string cannot be present in any of them, so this always succeeds.
func TemplateDelimsPair(str ...string) DelimiterPair {
	for _, p := range pairs {
		if !delimsPresent(p, str) {
			return p
		}
	}

	var maxLen int
	for _, s := range str {
		maxLen = max(maxLen, len(s))
	}

	for n := 3; n <= maxLen+1; n++ {
		for _, p := range pairs {
			candidate := DelimiterPair{
				Left:  strings.Repeat(p.Left[:1], n),
				Right: strings.Repeat(p.Right[len(p.Right)-1:], n),
			}
			if !delimsPresent(candidate, str) {
				return candidate
			}
		}
	}

	// Unreachable: delimiters of length maxLen+1 cannot be contained in any of the given strings.
	return DelimiterPair{Left: strings.Repeat("{", maxLen+1), Right: strings.Repeat("}", maxLen+1)}
}

// delimsPresent reports whether either delimiter of the pair is present in any of the given strings.
func delimsPresent(p DelimiterPair, str []string) bool {
	for _, s := range str {
		if strings.Contains(s, p.Left) || strings.Contains(s, p.Right) {
			return true
		}
	}
	return false
}

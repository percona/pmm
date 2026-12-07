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

// Package redact hides secrets in the text of PostgreSQL statements.
package redact

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// connPasswordRE matches the password keys of a libpq connection string, such as dblink and CREATE SUBSCRIPTION take.
var connPasswordRE = regexp.MustCompile(`(?i)\b(?:ssl)?password\s*=\s*`)

// connURIPasswordRE matches the password of a libpq connection URI.
var connURIPasswordRE = regexp.MustCompile(`(?i)(\bpostgres(?:ql)?://[^:/@\s']*:)[^@\s']*@`)

// maxDepth bounds how deep Passwords looks into nested string constants: a DO body that holds a connection string is
// two deep, and each level costs a pass over the text.
const maxDepth = 3

// dollarTagRE matches the opening tag of a dollar-quoted string constant.
var dollarTagRE = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z_0-9]*)?\$`)

// Passwords hides the passwords in a PostgreSQL statement, which pg_stat_activity and the QAN extensions show as it
// was sent: the string constant after PASSWORD, and the password of a connection string inside a string constant.
func Passwords(query string) string {
	return passwords(query, 0)
}

func passwords(query string, depth int) string {
	if !mayHavePassword(query) {
		return query
	}

	var res strings.Builder
	// afterPassword is set after the word PASSWORD, which a comment, white space or = can follow before the password.
	var afterPassword, afterEquals bool
	for i := 0; i < len(query); {
		rest := query[i:]
		n := commentLength(rest)
		switch {
		case n > 0:
			res.WriteString(rest[:n])
		case isSpace(rest[0]), afterPassword && rest[0] == '=':
			n = 1
			res.WriteByte(rest[0])
			afterEquals = afterEquals || rest[0] == '='
		default:
			n = literalLength(rest)
			if n > 0 {
				if afterPassword {
					// Inside a string constant, password='...' is a connection string value, which a backslash escapes in.
					if depth > 0 && afterEquals && rest[0] == '\'' {
						n = quotedLength(rest, len("'"), '\'', true)
					}
					res.WriteString("'***'")
				} else {
					res.WriteString(literal(rest[:n], depth+1))
				}
				afterPassword = false
				break
			}

			n = wordLength(rest)
			word := strings.Trim(rest[:n], `"`)
			res.WriteString(rest[:n])
			afterPassword = strings.EqualFold(word, "password") || strings.EqualFold(word, "sslpassword")
			afterEquals = false
		}

		i += n
	}

	return res.String()
}

// literal hides the passwords in a string constant, whose content can be a statement of its own, as the body of DO or of
// a function is, or a connection string.
func literal(constant string, depth int) string {
	if depth > maxDepth || !mayHavePassword(constant) {
		return constant
	}

	var prefix, content, suffix string
	if tag := dollarTagRE.FindString(constant); tag != "" {
		prefix, content = tag, constant[len(tag):]
		if len(content) >= len(tag) && strings.HasSuffix(content, tag) {
			content, suffix = content[:len(content)-len(tag)], tag
		}

		redacted := connString(passwords(content, depth))
		if redacted == content {
			return constant
		}

		return prefix + redacted + suffix
	}

	quote := strings.IndexByte(constant, '\'')
	prefix, content = constant[:quote+1], constant[quote+1:]
	if len(content) > 0 && strings.HasSuffix(content, "'") {
		content, suffix = content[:len(content)-1], "'"
	}

	escapeString := prefix == "E'" || prefix == "e'"
	unquoted := unquote(content, escapeString)

	redacted := connString(passwords(unquoted, depth))
	if redacted == unquoted {
		return constant
	}

	if escapeString {
		redacted = strings.ReplaceAll(redacted, `\`, `\\`)
	}

	return prefix + strings.ReplaceAll(redacted, "'", "''") + suffix
}

// unquote turns the doubled quotes of a string constant's content, and in an escape string its backslash-escaped quotes
// and backslashes, into the characters they stand for; any other backslash escape stays as it is.
func unquote(content string, backslashEscapes bool) string {
	var res strings.Builder
	for i := 0; i < len(content); i++ {
		switch {
		case backslashEscapes && content[i] == '\\' && i+1 < len(content):
			if content[i+1] == '\'' || content[i+1] == '\\' {
				res.WriteByte(content[i+1])
			} else {
				res.WriteString(content[i : i+2])
			}
			i++
		case content[i] == '\'' && i+1 < len(content) && content[i+1] == '\'':
			res.WriteByte('\'')
			i++
		default:
			res.WriteByte(content[i])
		}
	}

	return res.String()
}

// connString hides the unquoted password values of a connection string; Passwords hides the quoted ones.
func connString(s string) string {
	s = connURIPasswordRE.ReplaceAllString(s, "${1}***@")

	var res strings.Builder
	for {
		loc := connPasswordRE.FindStringIndex(s)
		if loc == nil {
			res.WriteString(s)
			return res.String()
		}

		res.WriteString(s[:loc[1]])
		s = s[loc[1]:]

		n := strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\'' })
		if n < 0 {
			n = len(s)
		}
		if n > 0 {
			res.WriteString("***")
			s = s[n:]
		}
	}
}

// mayHavePassword reports whether s can hold a password that Passwords hides.
func mayHavePassword(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "password") || strings.Contains(lower, "://")
}

// commentLength returns the length of the comment that s starts with, or 0.
func commentLength(s string) int {
	switch {
	case strings.HasPrefix(s, "--"):
		end := strings.IndexByte(s, '\n')
		if end < 0 {
			return len(s)
		}
		return end + 1
	case strings.HasPrefix(s, "/*"):
		end := strings.Index(s[len("/*"):], "*/")
		if end < 0 {
			return len(s)
		}
		return len("/*") + end + len("*/")
	default:
		return 0
	}
}

// literalLength returns the length of the string constant that s starts with, or 0; one that
// track_activity_query_size cut short runs to the end of s.
func literalLength(s string) int {
	switch {
	case strings.HasPrefix(s, "'"):
		return quotedLength(s, len("'"), '\'', false)
	case strings.HasPrefix(s, "E'"), strings.HasPrefix(s, "e'"):
		return quotedLength(s, len("E'"), '\'', true)
	case strings.HasPrefix(s, "U&'"), strings.HasPrefix(s, "u&'"):
		return quotedLength(s, len("U&'"), '\'', false)
	}

	tag := dollarTagRE.FindString(s)
	if tag == "" {
		return 0
	}

	end := strings.Index(s[len(tag):], tag)
	if end < 0 {
		return len(s)
	}

	return len(tag) + end + len(tag)
}

// wordLength returns the length of the identifier, keyword or quoted identifier that s starts with, or 1 for any other
// character.
func wordLength(s string) int {
	if s[0] == '"' {
		return quotedLength(s, len(`"`), '"', false)
	}

	n := strings.IndexFunc(s, func(r rune) bool { return r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	switch {
	case n < 0:
		return len(s)
	case n == 0:
		_, size := utf8.DecodeRuneInString(s)
		return size
	default:
		return n
	}
}

// quotedLength returns the length of the quoted text in s whose content starts at start; a doubled quote is part of it.
func quotedLength(s string, start int, quote byte, backslashEscapes bool) int {
	for i := start; i < len(s); i++ {
		switch {
		case backslashEscapes && s[i] == '\\':
			i++
		case s[i] != quote:
		case i+1 < len(s) && s[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}

	return len(s)
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

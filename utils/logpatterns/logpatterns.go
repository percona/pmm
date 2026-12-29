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

// Package logpatterns turns a log line into its pattern, the line without its variable parts, in ClickHouse.
package logpatterns

import "strings"

// rules replace the variable parts of a line, in order: they unquote logfmt msg values (also one nested, escaped
// level) so the message text stays, then mask quoted strings, timestamps, UUIDs, hex IDs, IPv4 addresses,
// underscore-joined numbers, numbers with a unit and whole numbers, and collapse lists of masked values.
// A single quote after a letter or digit is an apostrophe (can't) or closes a string. It opens one only after the prefix
// of an SQL literal, such as N'…' or _binary'…'.
// A number inside a word (md5, rs103) is part of the word. Replacements use ClickHouse's \1 back-references.
//
// The table otel.logs stores the hash of the pattern, so a changed rule needs a new migration in qan-api2/migrations/otel.
var rules = [][2]string{
	{`\bmsg="((?:[^"\\]|\\.)*)"`, `msg=\1`},
	{`\bmsg=\\"((?:[^"\\]|\\[^"])*)\\"`, `msg=\1`},
	{`((?:^|\W)(?:[BENXbenx]|_\w+)?)(?:'[^']*'|"[^"]*")+|"[^"]*"`, `\1'?'`},
	{`\b[0-9]{4}[-/.][0-9]{2}[-/.][0-9]{2}[T ][0-9]{2}:[0-9]{2}(:[0-9]{2}(\.[0-9]+)?)?(Z|[+-][0-9]{2}:?[0-9]{2})?`, `?`},
	{`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`, `?`},
	{`\b[0-9a-fA-F]{8,}\b`, `?`},
	{`\b[0-9]{1,3}(\.[0-9]{1,3}){3}\b`, `?`},
	{`\b[0-9]+(_[0-9]+)+\b`, `?`},
	{`\b[0-9]+(\.[0-9]+)?[a-zA-Z]{1,3}\b`, `?`},
	{`\b[0-9]+(\.[0-9]+)?\b`, `?`},
	{`'\?'(\s*,\s*'\?')+`, `'?'`},
	{`\?(\s*,\s*\?)+`, `?`},
}

// Expr returns the ClickHouse expression that turns column into its pattern. It reads the first 1024 characters, so a
// long line costs no more than a short one.
func Expr(column string) string {
	expr := "substringUTF8(" + column + ", 1, 1024)"
	for _, r := range rules {
		expr = "replaceRegexpAll(" + expr + ", " + sqlString(r[0]) + ", " + sqlString(r[1]) + ")"
	}
	return "substringUTF8(" + expr + ", 1, 200)"
}

// HashExpr returns the ClickHouse expression of the PatternHash column of otel.logs.
func HashExpr(column string) string {
	return "cityHash64(" + Expr(column) + ")"
}

// sqlString quotes a constant as a ClickHouse string literal. A colon is written as \x3A: clickhouse-go reads
// any {…:…} in a query as a {name:Type} parameter and then rejects positional arguments.
func sqlString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, `:`, `\x3A`).Replace(s) + "'"
}

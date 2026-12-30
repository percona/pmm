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

// Package truncate privides strings truncation utilities.
package truncate

import "strings"

const (
	defaultMaxQueryLength        = int32(2048)
	defaultMongoDBMaxQueryLength = int32(4096)

	// The ending of a truncated query. It counts towards the length, as in MySQL.
	truncatedSuffix = " ..."
)

// Query truncate query to specific length of chars, if needed. -1: No limit, 0: Default (2048, Mongo 4096).
// Also truncate all invalid UTF-8 chars.
func Query(q string, maxQueryLength, defaultMaxQueryLength int32) (string, bool) {
	if maxQueryLength < 0 {
		return replaceInvalidUTF8(q), false
	}

	if maxQueryLength == 0 {
		maxQueryLength = defaultMaxQueryLength
	}

	// Count the characters without converting the query: it can be many times larger than the part that is kept.
	limit := int(maxQueryLength)
	var count, end int // end is the position in bytes of the cut; it stays 0 if there is only room for the suffix
	for i := range q {
		if count == limit {
			return replaceInvalidUTF8(q[:end]) + truncatedSuffix, true
		}
		if count == limit-len(truncatedSuffix) {
			end = i
		}
		count++
	}

	return replaceInvalidUTF8(q), strings.HasSuffix(q, "...") || count != len(q)
}

// replaceInvalidUTF8 replaces each invalid byte with U+FFFD; strings.ToValidUTF8 would replace a run of them with one.
// It does not copy a valid string.
func replaceInvalidUTF8(s string) string {
	return strings.Map(func(r rune) rune { return r }, s)
}

// GetDefaultMaxQueryLength returns default decimal value for query length.
func GetDefaultMaxQueryLength() int32 {
	return defaultMaxQueryLength
}

// GetMongoDBDefaultMaxQueryLength returns default decimal value for MongoDB query length.
func GetMongoDBDefaultMaxQueryLength() int32 {
	return defaultMongoDBMaxQueryLength
}

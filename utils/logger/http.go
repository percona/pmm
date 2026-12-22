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

package logger

import (
	"bytes"
	"slices"
	"strings"
)

// credentialHeaders are the headers RedactHTTPDump hides.
var credentialHeaders = []string{"Authorization", "Cookie", "Set-Cookie"}

// RedactHTTPDump hides the values of credential headers in a request or response dump from net/http/httputil.
func RedactHTTPDump(dump []byte) []byte {
	head, body, found := bytes.Cut(dump, []byte("\r\n\r\n"))

	lines := bytes.Split(head, []byte("\r\n"))
	for i, line := range lines {
		name, _, ok := bytes.Cut(line, []byte(":"))
		if ok && slices.ContainsFunc(credentialHeaders, func(h string) bool { return strings.EqualFold(h, string(name)) }) {
			lines[i] = []byte(string(name) + ": " + maskedString)
		}
	}

	res := bytes.Join(lines, []byte("\r\n"))
	if !found {
		return res
	}

	return slices.Concat(res, []byte("\r\n\r\n"), body)
}

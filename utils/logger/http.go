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
	"regexp"
	"slices"
)

var credentialHeaderRE = regexp.MustCompile(`(?im)^((?:proxy-)?authorization|cookie|set-cookie):[^\r\n]*`)

// RedactHTTPDump hides the credential headers of an HTTP request or response dumped by net/http/httputil, leaving its body as is.
func RedactHTTPDump(dump []byte) []byte {
	separator := []byte("\r\n\r\n")
	head, body, hasBody := bytes.Cut(dump, separator)
	head = credentialHeaderRE.ReplaceAll(head, []byte("$1: "+maskedString))
	if !hasBody {
		return head
	}
	return slices.Concat(head, separator, body)
}

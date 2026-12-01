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

// Package agents contains PMM agents implementations.
package agents

import (
	"context"
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
)

// RTAQueryTag is the first column of every MySQL Real-Time Analytics polling query, an identifier
// because perfschema digests strip comments and are cut at max_digest_length.
const RTAQueryTag = "pmm_agent_rta"

// RTAQueryHead and RTAStraightJoinQueryHead start every MySQL Real-Time Analytics polling query;
// IsRTAQuery recognizes the queries by them.
const (
	RTAQueryHead             = "SELECT /* pmm-agent:rta */\n    NULL AS " + RTAQueryTag + ","
	RTAStraightJoinQueryHead = "SELECT /* pmm-agent:rta */ STRAIGHT_JOIN\n    NULL AS " + RTAQueryTag + ","
)

var rtaQueryHeads = []string{
	queryShape(RTAQueryHead, len(RTAQueryHead)),
	queryShape(RTAStraightJoinQueryHead, len(RTAStraightJoinQueryHead)),
}

// IsRTAQuery reports whether a perfschema digest text or a slowlog query fingerprint starts like a
// MySQL Real-Time Analytics polling query, so an application query that merely mentions
// RTAQueryTag is not taken for one.
func IsRTAQuery(query string) bool {
	shape := queryShape(query, len(RTAStraightJoinQueryHead))
	for _, head := range rtaQueryHeads {
		if strings.HasPrefix(shape, head) {
			return true
		}
	}

	return false
}

// queryShape reduces the start of a query, a digest text or a fingerprint to the same form, until
// it is at least limit bytes long: comments, whitespace and identifier quotes dropped, words
// lowercased and separated by one space, NULL replaced by "?" as digests and fingerprints do.
func queryShape(query string, limit int) string {
	var shape strings.Builder
	lastWasWord := false

	for i := 0; i < len(query) && shape.Len() < limit; {
		c := query[i]
		switch {
		case strings.HasPrefix(query[i:], "/*"):
			end := strings.Index(query[i+len("/*"):], "*/")
			if end < 0 {
				return shape.String()
			}
			i += len("/*") + end + len("*/")
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '`':
			i++
		case isWordByte(c):
			start := i
			for i < len(query) && isWordByte(query[i]) {
				i++
			}

			word := strings.ToLower(query[start:i])
			if word == "null" {
				shape.WriteByte('?')
				lastWasWord = false

				continue
			}

			if lastWasWord {
				shape.WriteByte(' ')
			}
			shape.WriteString(word)
			lastWasWord = true
		default:
			shape.WriteByte(c)
			lastWasWord = false
			i++
		}
	}

	return shape.String()
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || c >= 0x80
}

// Change represents built-in Agent status change and/or QAN collect request.
type Change struct {
	Status           inventoryv1.AgentStatus
	MetricsBucket    []*agentv1.MetricsBucket
	RTAQueriesBucket []*rtav1.QueryData

	// StatusMessage optionally explains Status to the user, e.g. why initialization failed.
	StatusMessage string
}

// BuiltinAgent is a common interface for all built-in Agents.
type BuiltinAgent interface {
	// Run extracts stats data and sends it to the channel until ctx is canceled.
	Run(ctx context.Context)

	// Changes returns channel that should be read until it is closed.
	Changes() <-chan Change

	// Collector added to use BuiltinAgent as Prometheus collector
	prometheus.Collector
}

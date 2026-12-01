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

// The MySQL Real-Time Analytics polling queries start with these heads; each names the first real
// column too, so an application query that only aliases a value as RTAQueryTag does not match.
const (
	rtaSelect                = "SELECT /* pmm-agent:rta */\n    NULL AS " + RTAQueryTag + ",\n    "
	rtaStraightJoinSelect    = "SELECT /* pmm-agent:rta */ STRAIGHT_JOIN\n    NULL AS " + RTAQueryTag + ",\n    "
	RTAProcesslistQueryHead  = rtaSelect + "pps.THREAD_ID AS thd_id,"
	RTARowLockQueryHead      = rtaStraightJoinSelect + "r.trx_mysql_thread_id AS waiting_conn_id,"
	RTAMetadataLockQueryHead = rtaStraightJoinSelect + "tw.PROCESSLIST_ID AS waiting_conn_id,"
)

// rtaQueryHead is a head's shape and the shortest prefix of it a cut digest text must keep.
type rtaQueryHead struct {
	shape     string
	minLength int
}

var rtaQueryHeads = []rtaQueryHead{
	newRTAQueryHead(rtaSelect, RTAProcesslistQueryHead),
	newRTAQueryHead(rtaStraightJoinSelect, RTARowLockQueryHead),
	newRTAQueryHead(rtaStraightJoinSelect, RTAMetadataLockQueryHead),
}

func newRTAQueryHead(prefix, head string) rtaQueryHead {
	return rtaQueryHead{
		shape:     queryShape(head, len(head)),
		minLength: len(queryShape(prefix, len(prefix))),
	}
}

// IsRTAQuery reports whether a perfschema digest text or a slowlog query fingerprint starts like a
// MySQL Real-Time Analytics polling query.
func IsRTAQuery(query string) bool {
	shape := queryShape(query, len(RTARowLockQueryHead))
	for _, head := range rtaQueryHeads {
		if strings.HasPrefix(shape, head.shape) {
			return true
		}

		// DIGEST_TEXT cut at max_digest_length carries no marker; a text ending inside a head, past
		// the comma after RTAQueryTag and between tokens, cannot be a whole valid statement.
		if len(shape) >= head.minLength && strings.HasPrefix(head.shape, shape) &&
			(!isWordByte(shape[len(shape)-1]) || !isWordByte(head.shape[len(shape)])) {
			return true
		}
	}

	return false
}

// queryShape reduces the start of a query, digest text or fingerprint to one form of at least limit
// bytes: no comments, whitespace or identifier quotes, lowercased words one space apart, NULL as "?".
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

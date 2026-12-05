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

// rtaQueryPrefixes start the perfschema digest texts and slowlog fingerprints of the polling queries.
var rtaQueryPrefixes = []string{
	"SELECT ? AS `" + RTAQueryTag + "`",
	"SELECT STRAIGHT_JOIN ? AS `" + RTAQueryTag + "`",
	"select ? as " + RTAQueryTag,
	"select straight_join ? as " + RTAQueryTag,
}

// IsRTAQuery reports whether a perfschema digest text or a slowlog query fingerprint is a MySQL
// Real-Time Analytics polling query.
func IsRTAQuery(query string) bool {
	for _, prefix := range rtaQueryPrefixes {
		if len(query) >= len(prefix) && strings.EqualFold(query[:len(prefix)], prefix) {
			return true
		}
	}

	return false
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

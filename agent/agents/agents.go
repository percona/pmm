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
	"time"

	"github.com/prometheus/client_golang/prometheus"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
)

// RTAQueryTag is the first column of every MySQL Real-Time Analytics polling query, an identifier
// because perfschema digests strip comments and are cut at max_digest_length.
const RTAQueryTag = "pmm_agent_rta"

// IsRTAQuery reports whether a query or digest text is a MySQL Real-Time Analytics polling query.
func IsRTAQuery(query string) bool {
	return strings.Contains(query, RTAQueryTag)
}

// RTABatch is what one Real-Time Analytics collection found for a service.
type RTABatch struct {
	ServiceID string
	// CollectTime orders batches whose collections finish out of order.
	CollectTime time.Time
	// Empty when nothing runs, so that PMM Server stops listing the previous batch's queries.
	Queries []*rtav1.QueryData
}

// Change represents built-in Agent status change and/or QAN collect request.
type Change struct {
	Status        inventoryv1.AgentStatus
	MetricsBucket []*agentv1.MetricsBucket
	RTABatch      *RTABatch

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

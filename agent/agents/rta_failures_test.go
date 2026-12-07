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

package agents

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

func TestRTAFailures(t *testing.T) {
	t.Parallel()

	changes := make(chan Change, 10)
	var f RTAFailures
	assert.False(t, f.Succeeded(t.Context(), changes, "warning"), "a success after successes changes nothing")

	assert.True(t, f.Failed(t.Context(), changes, "Cannot collect operations from MongoDB: connection refused"))
	assert.False(t, f.Failed(t.Context(), changes, "Cannot collect operations from MongoDB: connection refused"), "a failure is reported once")
	assert.True(t, f.Succeeded(t.Context(), changes, "warning"))
	assert.False(t, f.Succeeded(t.Context(), changes, "warning"))

	require.Len(t, changes, 2)
	assert.Equal(t, Change{
		Status:        inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
		StatusMessage: "Cannot collect operations from MongoDB: connection refused",
	}, <-changes)
	assert.Equal(t, Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: "warning"}, <-changes)
}

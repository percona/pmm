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

	var f RTAFailures
	assert.Nil(t, f.Succeeded("warning"), "a success after successes changes nothing")

	failed := f.Failed("Cannot collect operations from MongoDB: connection refused")
	require.NotNil(t, failed)
	assert.Equal(t, inventoryv1.AgentStatus_AGENT_STATUS_WAITING, failed.Status)
	assert.Equal(t, "Cannot collect operations from MongoDB: connection refused", failed.StatusMessage)
	assert.Nil(t, f.Failed("Cannot collect operations from MongoDB: connection refused"), "a failure is reported once")

	recovered := f.Succeeded("warning")
	require.NotNil(t, recovered)
	assert.Equal(t, inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, recovered.Status)
	assert.Equal(t, "warning", recovered.StatusMessage)
	assert.Nil(t, f.Succeeded("warning"))
}

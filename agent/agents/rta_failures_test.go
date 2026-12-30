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
	"context"
	"errors"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

func TestRTAFailures(t *testing.T) {
	t.Parallel()

	changes := make(chan Change, 10)
	l := logrus.NewEntry(logrus.New())
	failure := errors.New("connection refused")
	var f RTAFailures

	assert.True(t, f.Report(t.Context(), changes, l, nil, "Cannot collect operations from MongoDB", "warning"))
	assert.False(t, f.Report(t.Context(), changes, l, failure, "Cannot collect operations from MongoDB", "warning"))
	assert.False(t, f.Report(t.Context(), changes, l, failure, "Cannot collect operations from MongoDB", "warning"))
	assert.True(t, f.Report(t.Context(), changes, l, nil, "Cannot collect operations from MongoDB", "warning"))
	assert.True(t, f.Report(t.Context(), changes, l, nil, "Cannot collect operations from MongoDB", "warning"))

	// One change when collections start failing, one when they work again.
	require.Len(t, changes, 2)
	assert.Equal(t, Change{
		Status:        inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
		StatusMessage: "Cannot collect operations from MongoDB: connection refused",
	}, <-changes)
	assert.Equal(t, Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: "warning"}, <-changes)

	// A collection that failed because the agent stops is not a failure.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.False(t, f.Report(ctx, changes, l, failure, "Cannot collect operations from MongoDB", "warning"))
	assert.Empty(t, changes)
}

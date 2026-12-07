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
	"sync/atomic"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

// RTAFailures reports a Real-Time Analytics agent whose collections fail as WAITING once, and RUNNING after the next
// one that succeeds, so that a session that stopped collecting does not look healthy; collections may overlap.
type RTAFailures struct {
	failing atomic.Bool
}

// Failed returns the change to send for a failed collection, or nil if the failure is already reported.
func (f *RTAFailures) Failed(message string) *Change {
	if !f.failing.CompareAndSwap(false, true) {
		return nil
	}

	return &Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_WAITING, StatusMessage: message}
}

// Succeeded returns the change to send for a successful collection, with the RUNNING status message, or nil if the
// collections did not fail.
func (f *RTAFailures) Succeeded(message string) *Change {
	if !f.failing.CompareAndSwap(true, false) {
		return nil
	}

	return &Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: message}
}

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
	"fmt"
	"sync"

	"github.com/sirupsen/logrus"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

// RTAFailures reports a Real-Time Analytics agent whose collections fail as WAITING once, and RUNNING after the next
// one that succeeds, so that a session that stopped collecting does not look healthy; collections may overlap.
type RTAFailures struct {
	// Held while a status is sent, so that overlapping collections send them in the order they change.
	m       sync.Mutex
	failing bool
}

// Report reports the outcome of a collection, and whether it succeeded: when collections start failing, WAITING with
// the failure and err, and when they work again, RUNNING with the running message. A failure because ctx ended is not one.
func (f *RTAFailures) Report(ctx context.Context, changes chan<- Change, l *logrus.Entry, err error, failure, running string) bool {
	if err == nil {
		if f.report(ctx, changes, false, Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: running}) {
			l.Info("Collection works again.")
		}
		return true
	}

	if ctx.Err() != nil {
		return false
	}

	message := fmt.Sprintf("%s: %v", failure, err)
	if f.report(ctx, changes, true, Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_WAITING, StatusMessage: message}) {
		l.Warn(message)
	}

	return false
}

func (f *RTAFailures) report(ctx context.Context, changes chan<- Change, failing bool, change Change) bool {
	f.m.Lock()
	defer f.m.Unlock()

	if f.failing == failing {
		return false
	}

	f.failing = failing
	select {
	case <-ctx.Done():
	case changes <- change:
	}

	return true
}

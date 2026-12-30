// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package om

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// pbmWaitingReadWait bounds how long a request waits for the scans that say what an operation waits for or does to the members.
const pbmWaitingReadWait = 3 * time.Second

// lastReadKept is how long the last thing read of an operation stands in for one that cannot be read.
const lastReadKept = 30 * time.Second

// lastReads keeps what was last read of each operation, so that one failed read does not take it off the screen.
type lastReads[T any] struct {
	mu   sync.Mutex
	last map[string]lastRead[T]
}

// lastRead is what was read of one operation, and when.
type lastRead[T any] struct {
	value T
	at    time.Time
}

// settle returns what to show after a read: the value read, kept unless empty, or the last one kept when the read failed.
func (r *lastReads[T]) settle(operationID string, value T, empty bool, readErr error, now time.Time) T { //nolint:ireturn
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.last, func(_ string, last lastRead[T]) bool { return now.Sub(last.at) >= lastReadKept })
	if readErr != nil {
		last, ok := r.last[operationID]
		if ok {
			return last.value
		}
		return value
	}
	if empty {
		delete(r.last, operationID)
		return value
	}
	if r.last == nil {
		r.last = map[string]lastRead[T]{}
	}
	r.last[operationID] = lastRead[T]{value: value, at: now}
	return value
}

// The reasons a check waits for beside pbmReasonMembersUnread; the API reports them with a text only.
const (
	waitReasonUnanswered  = "members_unanswered"
	waitReasonReadFailed  = "scans_unread"
	waitReasonPlanPending = "plan_pending"
)

// operationWait is what an unfinished operation waits for: its reason, empty for nothing, and the hosts, never a release's.
type operationWait struct {
	Reason string   `json:"reason"`
	Hosts  []string `json:"hosts,omitempty"`
}

// checkUnanswered is what a check waits for while none of several members has answered it, so its scan may still run.
const checkUnanswered = "No data-bearing member has answered PMM's check yet. If this lasts more than a few minutes, check that their pmm-agents are connected"

// pbmWaitingOf returns what an unfinished backup-agent operation or release waits for; it reads nothing before a check waits for
// long.
func pbmWaitingOf(ctx context.Context, q *reform.Querier, reader factObservationReader, op *models.OmOperation, now time.Time) (operationWait, error) {
	switch {
	case op.Status == models.OmOperationChecking && (reader == nil || !checkWaitsLong(op, now)):
		return operationWait{}, nil
	case op.Status == models.OmOperationChecking && op.Kind == releaseKind:
		return releaseWaitingOf(ctx, reader, op, now)
	case op.Status == models.OmOperationChecking && slices.Contains(pbmAgentKinds, op.Kind):
		hosts, answered, err := pbmCheckUnread(ctx, reader, op, now)
		if err != nil {
			return operationWait{Reason: waitReasonReadFailed}, err
		}
		if !answered {
			return operationWait{Reason: waitReasonUnanswered}, nil
		}
		if len(hosts) > 0 {
			return operationWait{Reason: pbmReasonMembersUnread, Hosts: hosts}, nil
		}
	case op.Status == models.OmOperationRunning && op.Kind == pbmConfigureKind:
		nodes, err := pbmRefreshWaitsFor(q, op, now)
		if err != nil {
			return operationWait{}, err
		}
		if len(nodes) > 0 {
			return operationWait{Reason: pbmReasonAgentsNotOk, Hosts: nodes}, nil
		}
	}
	return operationWait{}, nil
}

// text says what an unfinished operation of the kind waits for and what to do about it, empty when it waits for nothing.
func (w operationWait) text(kind string) string {
	if kind == releaseKind {
		return releaseWaitingText(w.Reason)
	}
	switch w.Reason {
	case waitReasonUnanswered:
		return checkUnanswered + "."
	case pbmReasonMembersUnread:
		return fmt.Sprintf("PMM has not read the members on %s yet; check that their pmm-agents are connected", pbmNamedHosts(w.Hosts))
	case pbmReasonAgentsNotOk:
		return pbmAgentsNotOkText(w.Hosts)
	}
	return ""
}

// pbmCheckTimeoutText says why the check of a backup-agent operation ran out of time.
func (w operationWait) pbmCheckTimeoutText() string {
	const ended = "the check did not end in time"
	switch w.Reason {
	case waitReasonUnanswered:
		return ended + ": no data-bearing member answered; check that their pmm-agents are connected, then try again"
	case pbmReasonMembersUnread:
		return fmt.Sprintf("%s: PMM could not read the members on %s; check that their pmm-agents are connected, then try again",
			ended, pbmNamedHosts(w.Hosts))
	case waitReasonReadFailed:
		return ended + ": PMM could not read what the members answered; check that PMM Extensions runs and that PMM Server can reach it, then try again"
	}
	return ended + "; try again"
}

// checkTimeoutWait returns what an operation's check last waited for when it ran out of time, nil for any other operation.
func checkTimeoutWait(op *models.OmOperation) *operationWait {
	if op.ErrorCode == nil || *op.ErrorCode != reasonOperationTimedOut || op.StartedAt != nil {
		return nil
	}
	var fields checkFailureFields
	err := json.Unmarshal(op.ErrorFields, &fields)
	if err != nil {
		return nil
	}
	return fields.Wait
}

// waitingFor returns what an unfinished operation waits for, or what it last did when that cannot be read.
func (s *Service) waitingFor(ctx context.Context, op *models.OmOperation) operationWait {
	readCtx, cancel := context.WithTimeout(ctx, pbmWaitingReadWait)
	defer cancel()
	now := time.Now()
	wait, err := pbmWaitingOf(readCtx, s.db.Querier, s.pbmFactReader, op, now)
	if err != nil {
		s.l.WithField("operation_id", op.ID).WithError(err).Debug("failed to read what the operation waits for")
	}
	return s.waiting.settle(op.ID, wait, wait.Reason == "", err, now)
}

// pbmRefreshWaitsFor returns the nodes whose backup agents were not ok in the last read of a configure's refresh, once the
// refresh has waited longer than an agent takes to come back after a restart.
func pbmRefreshWaitsFor(q *reform.Querier, op *models.OmOperation, now time.Time) ([]string, error) {
	stepStatus, ref, err := pbmLatestRefresh(q, op)
	if err != nil {
		return nil, err
	}
	ended := stepStatus == models.OmStepSucceeded || stepStatus == models.OmStepFailed
	if ended || ref.RequestedAt == nil || now.Sub(*ref.RequestedAt) < pbmStorageCheckWait {
		return nil, nil
	}
	return ref.Nodes, nil
}

// pbmNotOkNodes returns the nodes a configure's unfinished refresh step was waiting for, by the step's result.
func pbmNotOkNodes(op *models.OmOperation, result []byte) []string {
	var ref pbmStepRef
	if op.Kind != pbmConfigureKind || len(result) == 0 || json.Unmarshal(result, &ref) != nil || ref.Reason != "" {
		return nil
	}
	return ref.Nodes
}

// pbmAgentsNotOkText names the nodes whose backup agents PBM last reported as not ok and says what to do about them.
func pbmAgentsNotOkText(nodes []string) string {
	return fmt.Sprintf("PBM last reported that pbm-agent is not ok on %s; check that mongod and pbm-agent run there or, if a host is gone for good, "+
		"remove that host from the replica set", pbmNamedHosts(nodes))
}

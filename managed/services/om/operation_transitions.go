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
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// clearOperationFailed resolves the cluster's operation_failed attention when an operation leaves
// failed; the row is kept as a watermark (E0-T1), so a cleared row never blocks the gate again.
func clearOperationFailed(q *reform.Querier, clusterID string) error {
	// The attention is one row per cluster, shared by every failed operation on it, so keep it
	// raised while any other failed operation remains; the caller has already left the failed state.
	var remaining int
	err := q.QueryRow(
		"SELECT count(*) FROM om_operations WHERE cluster_id = $1 AND status = 'failed'",
		clusterID).Scan(&remaining)
	if err != nil {
		return fmt.Errorf("failed to count failed operations: %w", err)
	}
	if remaining > 0 {
		return nil
	}
	_, err = q.Exec(
		"SELECT om_attention_clear($1::uuid, 'operation_failed', 'cluster', $1::uuid, '', now())",
		clusterID)
	if err != nil {
		return fmt.Errorf("failed to clear operation_failed attention: %w", err)
	}
	return nil
}

// errResumeNotMoved undoes what a kind's hook wrote for a resume that moved no operation.
var errResumeNotMoved = errors.New("resume moved no operation")

// resumeOperation moves a resumable failed operation back to running when it holds its locks or to checking when it
// holds none, reopens the steps its kind names and clears the operation_failed it raised.
func resumeOperation(ctx context.Context, db *reform.DB, op *models.OmOperation, seenVersion int32, kind OperationKind) (bool, error) {
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := kind.beforeResolve(tx, op, ResolveResume)
		if err != nil {
			return err
		}
		// A failure before the start gate holds no locks, so resume it back to checking to re-acquire
		// them through the gate; a running failure already holds its locks and resumes in place.
		var held int
		err = tx.QueryRow("SELECT count(*) FROM om_locks WHERE operation_id = $1", op.ID).Scan(&held)
		if err != nil {
			return err
		}
		target := models.OmOperationRunning
		if held == 0 {
			target = models.OmOperationChecking
		}
		moved, err := advanceStatus(tx.Querier, op.ID, models.OmOperationFailed, target, seenVersion)
		if err != nil {
			return err
		}
		if !moved {
			return errResumeNotMoved
		}
		// Re-stamp the deadline from now so a resume after a timeout is not re-failed on the next tick
		// by the deadline sweep reading the old, already-past deadline.
		_, err = tx.Exec("UPDATE om_operations SET deadline_at = $1 WHERE id = $2",
			deadlineFromNow(kind.deadline(op)), op.ID)
		if err != nil {
			return err
		}
		// A resume drops the stale failure reason whatever the target: the operation runs again, so
		// a later success does not keep it; a later failure re-sets it.
		query := "UPDATE om_operations SET error_code = NULL WHERE id = $1"
		if target == models.OmOperationChecking {
			// An explicit resume re-scans the members and judges only on a reading collected after it,
			// so an agent's elevation fixed since the failure is read afresh, not left over from before.
			query = "UPDATE om_operations SET rescan_requested_at = now(), error_code = NULL WHERE id = $1"
		}
		_, err = tx.Exec(query, op.ID)
		if err != nil {
			return err
		}
		err = restampInFlightSteps(tx.Querier, op.ID)
		if err != nil {
			return err
		}
		err = reopenSteps(tx, op, kind)
		if err != nil {
			return err
		}
		if op.ClusterID != nil {
			return clearOperationFailed(tx.Querier, *op.ClusterID)
		}
		return nil
	})
	if errors.Is(err, errResumeNotMoved) {
		return false, nil
	}
	return err == nil, err
}

// abandonOperation moves a failed operation to abandoned on an admin's explicit resolution, releasing
// its locks and clearing the operation_failed it raised. It reports whether it abandoned.
func abandonOperation(ctx context.Context, db *reform.DB, op *models.OmOperation, seenVersion int32, kind OperationKind) (bool, error) {
	abandoned := false
	err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		abandoned, err = abandonOperationIn(tx, op, seenVersion, kind)
		return err
	})
	return abandoned, err
}

// abandonOperationIn does what abandonOperation does in the caller's transaction.
func abandonOperationIn(tx *reform.TX, op *models.OmOperation, seenVersion int32, kind OperationKind) (bool, error) {
	err := kind.beforeResolve(tx, op, ResolveAbandon)
	if err != nil {
		return false, err
	}
	moved, err := advanceStatus(tx.Querier, op.ID, models.OmOperationFailed, models.OmOperationAbandoned, seenVersion)
	if err != nil || !moved {
		return false, err
	}
	err = finalizeTerminal(tx.Querier, op.ID)
	if err != nil {
		return false, err
	}
	if op.ClusterID != nil {
		err = clearOperationFailed(tx.Querier, *op.ClusterID)
		if err != nil {
			return false, err
		}
	}
	if kind.OnTerminal != nil {
		err = kind.OnTerminal(tx, op)
	}
	return err == nil, err
}

// restampInFlightSteps gives an operation's in-flight steps the current leader epoch, on a resume and on each
// dispatch, so a step re-sent later is not refused as stale once the run's epoch rose in PMM Extensions.
func restampInFlightSteps(q *reform.Querier, operationID string) error {
	_, err := q.Exec("UPDATE om_operation_steps s SET epoch = l.epoch FROM om_leader_lease l "+
		"WHERE l.singleton AND s.operation_id = $1 AND s.status IN ($2, $3, $4) AND s.epoch < l.epoch",
		operationID, models.OmStepDispatching, models.OmStepRunning, models.OmStepUnknown)
	if err != nil {
		return fmt.Errorf("failed to stamp the in-flight steps with the leader epoch: %w", err)
	}
	return nil
}

// reopenSteps inserts a planned next attempt, under the current leader epoch, for each step the kind reopens on a
// resume whose newest attempt succeeded, so the driver runs it again.
func reopenSteps(tx *reform.TX, op *models.OmOperation, kind OperationKind) error {
	if kind.ReopenOnResume == nil {
		return nil
	}
	keys, err := kind.ReopenOnResume(tx.Querier, op)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	_, steps, err := getOperation(tx.Querier, op.ID)
	if err != nil {
		return err
	}
	var epoch int64
	err = tx.QueryRow("SELECT epoch FROM om_leader_lease WHERE singleton").Scan(&epoch)
	if err != nil {
		return fmt.Errorf("failed to read leader lease: %w", err)
	}
	latest := latestSteps(steps)
	for _, key := range keys {
		step := latest[key]
		if step == nil || step.Status != models.OmStepSucceeded {
			continue
		}
		plan := StepPlan{Phase: key.Phase, Step: key.Step, TargetKind: key.TargetKind, TargetID: key.TargetID}
		attempt := step.Attempt + 1
		err = tx.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: op.ID, TargetKind: key.TargetKind, TargetID: key.TargetID,
			Phase: key.Phase, Step: key.Step, Attempt: attempt, IdempotencyKey: plan.idempotencyKey(op.ID, attempt),
			Epoch: epoch, Status: models.OmStepPlanned,
		})
		if err != nil {
			return fmt.Errorf("failed to reopen step %s: %w", key.Step, err)
		}
	}
	return nil
}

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
	"slices"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// restoreBeginWithin is how long each step before the send of a restore may take, its repeats included.
const restoreBeginWithin = 10 * time.Minute

// restoreInventoryWithin is the same for a step that reads the inventory, which one member may do for half of it.
const restoreInventoryWithin = 20 * time.Minute

// beginWithin returns how long a step before the send of a restore may take, its repeats included.
func beginWithin(step string) time.Duration {
	if step == restoreInventoryStep || step == restoreStartStep {
		return restoreInventoryWithin
	}
	return restoreBeginWithin
}

// How long a member may take over a host step of a restore: what PMM Extensions gives the step to run, and a minute for the way.
const (
	inventoryWithin    = 11 * time.Minute
	namespacesWithin   = 6 * time.Minute
	agentWithin        = 4 * time.Minute
	otherAnswersWithin = 3 * time.Minute
)

// answerWithin returns how long a member may take over a host step of a restore.
func answerWithin(req extensionsPbmHostStepRequest) time.Duration {
	switch {
	case req.StepKind == pbmHostStepInventory:
		return inventoryWithin
	case req.StepKind == pbmHostStepDescribeBackup && req.Params.WithNamespaces:
		return namespacesWithin
	case req.StepKind == pbmHostStepAgentRestart:
		return agentWithin
	}
	return otherAnswersWithin
}

// notConnectedAfter is how long a pmm-agent may be away before PMM names its host.
const notConnectedAfter = time.Minute

// unansweredHost returns the member whose answer is overdue or whose pmm-agent is not connected, and since when, or empty.
func unansweredHost(params pbmParams, ref pbmStepRef) (string, *time.Time) {
	member, at := ref.NotConnected, ref.NotConnectedAt
	refused := ref.Reason == hostStepRefusalTargetUnavailable || ref.Reason == pbmReasonNoAgentConnected
	if at == nil && ref.SubmissionID == "" && refused && ref.Refused >= len(ref.Targets) {
		member, at = ref.MemberIndex, ref.RefusedAt
	}
	overdue := ref.SubmissionID != "" && ref.AnswerDue != nil && !time.Now().Before(*ref.AnswerDue)
	if overdue {
		member, at = ref.MemberIndex, ref.SubmittedAt
	}
	if (!overdue && since(at) < notConnectedAfter) || member >= len(params.Members) {
		return "", nil
	}
	return params.Members[member].Host, at
}

// runBeforeRestore runs a step of a restore's repeated check in the time it may take; a restore.check has only its own deadline.
func (e *pbmStepExecutor) runBeforeRestore(
	ctx context.Context, step, stepID string, params pbmParams, ref pbmStepRef, run func(pbmStepRef) (StepResultKind, []byte, error),
) (StepResultKind, []byte, error) {
	if e.op.Kind != restoreRunKind {
		return run(ref)
	}
	if ref.BegunAt == nil {
		ref.BegunAt = new(time.Now().UTC())
		err := e.recordStepRef(e.db.Querier, stepID, ref)
		if err != nil {
			return "", nil, err
		}
	}
	if since(ref.BegunAt) < beginWithin(step) {
		return run(ref)
	}
	if ref.SubmissionID != "" {
		// The answer may be there, as when PMM itself was away.
		kind, result, err := run(ref)
		if ctx.Err() != nil {
			return kind, result, err
		}
		after := pbmStepRef{}
		if err == nil {
			err = json.Unmarshal(result, &after)
		}
		if err == nil && after.SubmissionID != ref.SubmissionID {
			return kind, result, nil
		}
		e.logLastLook(step, err)
	}
	ref.Unanswered, _ = unansweredHost(params, ref)
	ref.Reason = restoreReasonTooSlow
	return pbmStepResult(StepResultFailed, ref)
}

// logLastLook logs why a last look for an answer failed, if it did.
func (e *pbmStepExecutor) logLastLook(step string, err error) {
	if err != nil {
		e.l.WithField("operation_id", e.op.ID).WithError(err).Warnf("failed to look for the last answer of %s", step)
	}
}

// mustBegin reports whether the step is still before the send of the restore, and waits for a host.
func (r *restoreRun) mustBegin(step string) bool {
	switch step {
	case restoreGuardOnStep:
		return r.p.Phase != phaseAgents
	case restoreStartStep:
		return r.row.State == models.OmRestorePlanned &&
			slices.Contains([]string{phaseRead, phaseAgents, phaseDatabases, phaseClock}, r.p.Phase)
	}
	return false
}

// runInTime does one tick of a step, and gives the step up when it took too long to get to the send of the restore.
func (r *restoreRun) runInTime(ctx context.Context, step string) (StepResultKind, error) {
	if !r.mustBegin(step) || since(r.p.AttemptAt) < beginWithin(step) {
		return r.run(ctx, step)
	}
	open := r.ref.SubmissionID
	if open != "" {
		// The answer may be there, as when PMM itself was away; that of a switch tells whether the block is on.
		kind, err := r.run(ctx, step)
		if ctx.Err() != nil || (err == nil && r.ref.SubmissionID != open) {
			return kind, err
		}
		r.logLastLook(step, err)
	}
	err := r.noteWriteBlock()
	if err != nil {
		return "", err
	}
	// A switch that was planned may have been sent; SwitchSent stays, so the record of the block stays until it cannot arrive.
	r.ref.MayBlock = step == restoreGuardOnStep && r.p.Phase == phaseSwitch
	return r.fail(restoreReasonTooSlow)
}

// restoreTooSlowDetail says that a restore was given up before it was sent, whom PMM waited for and how writes stand.
func restoreTooSlowDetail(step string, ref pbmStepRef) string {
	minutes := int(beginWithin(step).Minutes())
	text := fmt.Sprintf("a step before the restore did not end within %d minutes", minutes)
	advice := "Restore again, or abandon this restore"
	if ref.Unanswered != "" {
		text = fmt.Sprintf("PMM got no answer from %s and gave up after %d minutes", ref.Unanswered, minutes)
		advice = "Restore again once that member answers, or abandon this restore"
	}
	return text + ". The restore was not started; nothing was restored. " + restoreBlockText(ref) + advice
}

// restoreWaitsFor returns the member a running restore waits for an answer from and since when, or empty.
func restoreWaitsFor(q *reform.Querier, op *models.OmOperation) (string, *time.Time, error) {
	if op.Status != models.OmOperationRunning {
		return "", nil, nil
	}
	rows, err := q.SelectAllFrom(models.OmOperationStepTable, "WHERE operation_id = $1 AND status IN ('dispatching', 'running', 'unknown')", op.ID)
	if err != nil {
		return "", nil, fmt.Errorf("failed to read the running step of restore %s: %w", op.ID, err)
	}
	for _, row := range rows {
		ref := pbmStepRef{}
		result := row.(*models.OmOperationStep).Result //nolint:forcetypeassert
		if len(result) == 0 {
			continue
		}
		err = json.Unmarshal(result, &ref)
		if err != nil {
			return "", nil, fmt.Errorf("failed to decode the running step of restore %s: %w", op.ID, err)
		}
		host, at := unansweredHost(pbmParamsOf(op), ref)
		if host != "" {
			return host, at, nil
		}
	}
	return "", nil, nil
}

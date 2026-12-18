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
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// releaseRunRef is stored as the drop-user step's result so a re-probe reaches the dispatch it created
// and the member it targeted.
type releaseRunRef struct {
	RunID       string `json:"run_id"`
	MemberIndex int    `json:"member_index"`
	Dispatch    int    `json:"dispatch"`
}

// dropRunner is the subset of the om_dbops client the drop-user step uses, so a test can fake it.
type dropRunner interface {
	triggerDrop(ctx context.Context, req extensionsTriggerDropUserRequest) (*extensionsDbopsRun, error)
	getRun(ctx context.Context, runID string) (*extensionsDbopsRun, error)
}

// releaseStepExecutor runs a release's drop-user step, dispatching the automation user's removal to a
// candidate member and advancing to the next when a target was not the primary.
type releaseStepExecutor struct {
	db    *reform.DB
	dbops dropRunner
	op    *models.OmOperation
	l     *logrus.Entry
}

// Run maps om_dbops's outcome onto the step: dropped or already-absent is ok, unauthorized blocks, a
// non-primary target advances to the next member, a vanished dispatch re-sends, a running run is pending.
func (e *releaseStepExecutor) Run(ctx context.Context, _ StepPlan, idempotencyKey string) (StepResultKind, []byte, error) {
	ctx = asService(ctx)
	candidates := releaseCandidateMembers(releaseParamsOf(e.op))
	if len(candidates) == 0 {
		return StepResultOk, nil, nil
	}
	ref, err := e.refFromStep(idempotencyKey)
	if err != nil {
		return "", nil, err
	}
	if ref.RunID == "" {
		return e.dispatchMember(ctx, idempotencyKey, candidates, ref.MemberIndex, ref.Dispatch)
	}
	run, err := e.dbops.getRun(ctx, ref.RunID)
	if err != nil {
		return "", nil, err
	}
	if run.Status == dbopsRunRunning {
		return releaseStepResult(StepResultTimedOut, ref)
	}
	kind := ""
	if run.ResultKind != nil {
		kind = *run.ResultKind
	}
	switch kind {
	case dbopsResultOK:
		return releaseStepResult(StepResultOk, ref)
	case dbopsResultBlocked:
		return releaseStepResult(StepResultBlocked, ref)
	case dbopsResultTimedOut:
		next := ref.MemberIndex + 1
		if next >= len(candidates) {
			return releaseStepResult(StepResultFailed, ref)
		}
		return e.dispatchMember(ctx, idempotencyKey, candidates, next, 0)
	case dbopsResultUnknown:
		return e.dispatchMember(ctx, idempotencyKey, candidates, ref.MemberIndex, ref.Dispatch+1)
	default:
		return releaseStepResult(StepResultFailed, ref)
	}
}

// dispatchMember triggers one dropUser against the indexed candidate member, authenticated as the
// automation user whose password the operation holds, and records the run.
func (e *releaseStepExecutor) dispatchMember(
	ctx context.Context,
	idempotencyKey string,
	candidates []releaseMember,
	index, dispatch int,
) (StepResultKind, []byte, error) {
	params := releaseParamsOf(e.op)
	automationPassword, err := e.automationPassword(params)
	if err != nil {
		return "", nil, err
	}
	member := candidates[index]
	run, err := e.dbops.triggerDrop(ctx, extensionsTriggerDropUserRequest{
		IdempotencyKey:     dbopsIdempotencyKey(idempotencyKey, index, dispatch),
		ReplicaSetName:     params.ReplicaSetName,
		TargetHost:         member.Host,
		Port:               uint32(e.memberPort(member)),
		AutomationUsername: params.AutomationUsername,
		AutomationPassword: automationPassword,
	})
	if err != nil {
		return "", nil, err
	}
	ref := releaseRunRef{RunID: run.ID, MemberIndex: index, Dispatch: dispatch}
	return releaseStepResult(StepResultTimedOut, ref)
}

// automationPassword returns the automation user's password from the cluster-scoped secret the plan
// sealed, decrypted on read, so the drop authenticates as the user it removes.
func (e *releaseStepExecutor) automationPassword(params releaseParams) (string, error) {
	if params.AutomationSecretID == "" {
		return "", fmt.Errorf("release %s: the automation secret is not set", e.op.ID)
	}
	secret, err := models.FindOmSecretByID(e.db.Querier, params.AutomationSecretID)
	if err != nil {
		return "", fmt.Errorf("release %s: failed to read the automation secret: %w", e.op.ID, err)
	}
	return string(secret.Payload), nil
}

// memberPort returns the port the member's registered service listens on, or the default when the
// service carries none or cannot be resolved.
func (e *releaseStepExecutor) memberPort(member releaseMember) uint16 {
	if member.ServiceID == nil {
		return importDefaultMongoDBPort
	}
	service, err := models.FindServiceByID(e.db.Querier, *member.ServiceID)
	if err != nil || service.Port == nil {
		e.l.WithField("service_id", *member.ServiceID).Warn("failed to resolve the member service port; using the default")
		return importDefaultMongoDBPort
	}
	return *service.Port
}

// refFromStep returns the om_dbops dispatch a prior probe recorded on the step, or an empty reference
// when the first probe has not dispatched one yet.
func (e *releaseStepExecutor) refFromStep(idempotencyKey string) (releaseRunRef, error) {
	row, err := e.db.SelectOneFrom(models.OmOperationStepTable, "WHERE idempotency_key = $1", idempotencyKey)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return releaseRunRef{}, nil
		}
		return releaseRunRef{}, fmt.Errorf("failed to read the release step: %w", err)
	}
	step := row.(*models.OmOperationStep) //nolint:forcetypeassert
	if len(step.Result) == 0 {
		return releaseRunRef{}, nil
	}
	ref := releaseRunRef{}
	err = json.Unmarshal(step.Result, &ref)
	if err != nil {
		return releaseRunRef{}, fmt.Errorf("failed to read the release run reference: %w", err)
	}
	return ref, nil
}

// releaseCandidateMembers returns the members a drop-user may target: every member with a resolved host,
// in plan order, so a non-primary dispatch advances to the next until one is the primary.
func releaseCandidateMembers(params releaseParams) []releaseMember {
	candidates := make([]releaseMember, 0, len(params.Members))
	for _, member := range params.Members {
		if member.IsArbiter || member.Host == "" {
			continue
		}
		candidates = append(candidates, member)
	}
	return candidates
}

// releaseStepResult pairs a typed result with the dispatch reference stored on the step so a re-probe
// reaches the run and the member it recorded.
func releaseStepResult(kind StepResultKind, ref releaseRunRef) (StepResultKind, []byte, error) {
	encoded, err := json.Marshal(ref)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode the release run reference: %w", err)
	}
	return kind, encoded, nil
}

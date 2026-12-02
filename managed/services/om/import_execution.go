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
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// importCreateUserPhase and importCreateUserStep name the one run-level step an admin-creds import
// dispatches: it creates PMM's automation user on the imported replica set's primary.
const (
	importCreateUserPhase = "run"
	importCreateUserStep  = "create_automation_user"
)

// importSecretAutomation is the purpose of the automation user's generated password, stored
// operation-scoped and reused across the step's dispatches so a retry sets the same password.
const importSecretAutomation = "automation"

// automationUsername is the fixed name of the user PMM creates to manage the imported cluster.
const automationUsername = "pmm_automation"

// importDefaultMongoDBPort is the port a createUser dispatch connects on when the member's service does
// not record one.
const importDefaultMongoDBPort = uint16(27017)

// automationUserRoles is the fixed role set PMM grants its automation user, chosen by pmm-managed and
// never taken from the caller.
var automationUserRoles = []extensionsRoleSpec{{Role: "root", DB: "admin"}}

// importRunRef is stored as the createUser step's result so a re-probe reaches the dispatch it created,
// the member it targeted, and the automation secret it generated so the password stays the same.
type importRunRef struct {
	RunID              string `json:"run_id"`
	MemberIndex        int    `json:"member_index"`
	Dispatch           int    `json:"dispatch"`
	AutomationSecretID string `json:"automation_secret_id"`
}

// dbopsRunner is the subset of the om_dbops client the createUser step uses, so a test can fake it.
type dbopsRunner interface {
	triggerRun(ctx context.Context, req extensionsTriggerDbopsRunRequest) (*extensionsDbopsRun, error)
	getRun(ctx context.Context, runID string) (*extensionsDbopsRun, error)
}

// importStepExecutor runs an import's createUser step, dispatching the automation user's creation to a
// candidate member and advancing to the next when a target was not the primary.
type importStepExecutor struct {
	db    *reform.DB
	dbops dbopsRunner
	op    *models.OmOperation
	l     *logrus.Entry
}

// Run maps om_dbops's outcome onto the step: created or updated is ok, unauthorized blocks, a non-primary
// target advances to the next member, a vanished dispatch re-sends, and a running run is inconclusive.
func (e *importStepExecutor) Run(ctx context.Context, _ StepPlan, idempotencyKey string) (StepResultKind, []byte, error) {
	ctx = asService(ctx)
	candidates := importCandidateMembers(importParamsOf(e.op))
	if len(candidates) == 0 {
		return StepResultFailed, nil, nil
	}
	ref, err := e.refFromStep(idempotencyKey)
	if err != nil {
		return "", nil, err
	}
	if ref.RunID == "" {
		return e.dispatchMember(ctx, idempotencyKey, candidates, ref.MemberIndex, ref.Dispatch, ref.AutomationSecretID)
	}
	run, err := e.dbops.getRun(ctx, ref.RunID)
	if err != nil {
		return "", nil, err
	}
	if run.Status == dbopsRunRunning {
		return importStepResult(StepResultTimedOut, ref)
	}
	kind := ""
	if run.ResultKind != nil {
		kind = *run.ResultKind
	}
	switch kind {
	case dbopsResultOK:
		return importStepResult(StepResultOk, ref)
	case dbopsResultBlocked:
		return importStepResult(StepResultBlocked, ref)
	case dbopsResultTimedOut:
		next := ref.MemberIndex + 1
		if next >= len(candidates) {
			return importStepResult(StepResultFailed, ref)
		}
		return e.dispatchMember(ctx, idempotencyKey, candidates, next, 0, ref.AutomationSecretID)
	case dbopsResultUnknown:
		return e.dispatchMember(ctx, idempotencyKey, candidates, ref.MemberIndex, ref.Dispatch+1, ref.AutomationSecretID)
	default:
		return importStepResult(StepResultFailed, ref)
	}
}

// dispatchMember triggers one createUser against the indexed candidate member, resolving the
// administrator credential and generating the automation one, and records the run on the step.
func (e *importStepExecutor) dispatchMember(ctx context.Context, idempotencyKey string, candidates []importMember, index, dispatch int, automationSecretID string) (StepResultKind, []byte, error) {
	params := importParamsOf(e.op)
	adminUsername, adminPassword, err := e.resolveAdminCredentials(params)
	if err != nil {
		return "", nil, err
	}
	automationPassword, automationSecretID, err := e.resolveAutomationCredentials(automationSecretID)
	if err != nil {
		return "", nil, err
	}
	member := candidates[index]
	run, err := e.dbops.triggerRun(ctx, extensionsTriggerDbopsRunRequest{
		IdempotencyKey:     dbopsIdempotencyKey(idempotencyKey, index, dispatch),
		ReplicaSetName:     params.ReplicaSetName,
		TargetHost:         member.Host,
		Port:               uint32(e.memberPort(member)),
		AdminUsername:      adminUsername,
		AdminPassword:      adminPassword,
		AutomationUsername: automationUsername,
		AutomationPassword: automationPassword,
		Roles:              automationUserRoles,
	})
	if err != nil {
		return "", nil, err
	}
	ref := importRunRef{RunID: run.ID, MemberIndex: index, Dispatch: dispatch, AutomationSecretID: automationSecretID}
	return importStepResult(StepResultTimedOut, ref)
}

// resolveAdminCredentials reads the operator's administrator credential from the operation-scoped secret
// the trigger stored; the password is decrypted on read and reaches only the dispatched script.
func (e *importStepExecutor) resolveAdminCredentials(params importParams) (string, string, error) {
	if params.AdminSecretID == "" {
		return "", "", fmt.Errorf("import %s: the administrator secret is not set", e.op.ID)
	}
	secret, err := models.FindOmSecretByID(e.db.Querier, params.AdminSecretID)
	if err != nil {
		return "", "", fmt.Errorf("import %s: failed to read the administrator secret: %w", e.op.ID, err)
	}
	username := ""
	if secret.Username != nil {
		username = *secret.Username
	}
	return username, string(secret.Payload), nil
}

// resolveAutomationCredentials returns the automation user's password, reading a secret already generated
// on a prior dispatch or generating and storing one, so every dispatch of the step sets the same password.
func (e *importStepExecutor) resolveAutomationCredentials(secretID string) (string, string, error) {
	if secretID != "" {
		secret, err := models.FindOmSecretByID(e.db.Querier, secretID)
		if err != nil {
			return "", "", fmt.Errorf("import %s: failed to read the automation secret: %w", e.op.ID, err)
		}
		return secret.Payload, secretID, nil
	}
	password, err := newRandomPassword()
	if err != nil {
		return "", "", fmt.Errorf("import %s: failed to generate the automation password: %w", e.op.ID, err)
	}
	operationID := e.op.ID
	username := automationUsername
	secret := &models.OmSecret{
		Purpose:     importSecretAutomation,
		OperationID: &operationID,
		Username:    &username,
		Payload:     password,
		Generation:  models.OmSecretCurrent,
	}
	err = models.CreateOmSecret(e.db.Querier, secret)
	if err != nil {
		return "", "", fmt.Errorf("import %s: failed to store the automation secret: %w", e.op.ID, err)
	}
	return password, secret.ID, nil
}

// memberPort returns the port the member's registered service listens on, or the default when the
// service carries none or cannot be resolved.
func (e *importStepExecutor) memberPort(member importMember) uint16 {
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
func (e *importStepExecutor) refFromStep(idempotencyKey string) (importRunRef, error) {
	row, err := e.db.SelectOneFrom(models.OmOperationStepTable, "WHERE idempotency_key = $1", idempotencyKey)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return importRunRef{}, nil
		}
		return importRunRef{}, fmt.Errorf("failed to read the import step: %w", err)
	}
	step := row.(*models.OmOperationStep) //nolint:forcetypeassert
	if len(step.Result) == 0 {
		return importRunRef{}, nil
	}
	ref := importRunRef{}
	err = json.Unmarshal(step.Result, &ref)
	if err != nil {
		return importRunRef{}, fmt.Errorf("failed to read the import run reference: %w", err)
	}
	return ref, nil
}

// importCandidateMembers returns the members a createUser may target: every data-bearing member with a
// resolved host, in plan order, so a non-primary dispatch advances to the next until one is the primary.
func importCandidateMembers(params importParams) []importMember {
	candidates := make([]importMember, 0, len(params.Members))
	for _, member := range params.Members {
		if member.IsArbiter || member.Host == "" {
			continue
		}
		candidates = append(candidates, member)
	}
	return candidates
}

// dbopsIdempotencyKey keys one om_dbops dispatch by the step, the member it targets and the re-send
// count, so a new member or a re-send is a fresh run rather than the deduplicated prior one.
func dbopsIdempotencyKey(stepKey string, index, dispatch int) string {
	return fmt.Sprintf("%s/%d/%d", stepKey, index, dispatch)
}

// importStepResult pairs a typed result with the dispatch reference stored on the step so a re-probe
// reaches the run, the member and the automation secret it recorded.
func importStepResult(kind StepResultKind, ref importRunRef) (StepResultKind, []byte, error) {
	encoded, err := json.Marshal(ref)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode the import run reference: %w", err)
	}
	return kind, encoded, nil
}

// newRandomPassword returns a URL-safe random password for the automation user.
func newRandomPassword() (string, error) {
	buf := make([]byte, 24)
	_, err := rand.Read(buf)
	if err != nil {
		return "", fmt.Errorf("failed to read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

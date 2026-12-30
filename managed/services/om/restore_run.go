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
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Steps of a restore after those it shares with a check, each on the replica set.
const (
	restoreReadyStep    = "restore_ready"
	restoreGuardOnStep  = "restore_guard_on"
	restoreStartStep    = "restore_start"
	restoreObserveStep  = "restore_observe"
	restoreUsersStep    = "restore_users"
	restoreVerifyStep   = "restore_verify"
	restoreGuardOffStep = "restore_guard_off"
)

// restoreDeadline is how long a confirmed restore may take; PBM may go on after it.
const restoreDeadline = 24 * time.Hour

// restoreApprovalWindow is how long a restore waits for its confirmation, as what it shows ages.
const restoreApprovalWindow = time.Hour

// restoreCheckMaxAge is the oldest check a restore is started from.
const restoreCheckMaxAge = time.Hour

// restoreRunParams is what the admin agrees to: the databases a restore drops, by the check they were shown in.
type restoreRunParams struct {
	CheckID   string              `json:"check_id"`
	Databases []inventoryDatabase `json:"databases"`
	// WriteBlock is what the check says when PMM cannot block all writes, or may not be able to; nil when it can.
	WriteBlock *restoreFinding `json:"write_block,omitempty"`
	// Expire is what the check says of documents that MongoDB deletes soon after the restore; nil when it knows of none.
	Expire *restoreFinding `json:"expire,omitempty"`
}

// RestoreRunKind returns the kind that restores a backup to its cluster under the cluster's lock; one that fails keeps its
// locks until it is resumed or an admin ends it, as the cluster may be only partly restored.
func RestoreRunKind(reg *models.OmSettingsRegistry) OperationKind {
	return OperationKind{
		Kind:           restoreRunKind,
		Resumable:      true,
		Deadline:       restoreDeadline,
		ApprovalWindow: restoreApprovalWindow,
		Attention:      AttentionPolicy{ExemptAll: true},
		AuthMethods:    []string{"admin"},
		ConfirmsFor:    func(models.OmOperationTrigger) bool { return true },
		ConfirmPhrase:  restorePhrase,
		LockSet: func(op *models.OmOperation) []LockResource {
			return append([]LockResource{{Kind: "cluster", ID: pbmParamsOf(op).ClusterID, Mode: models.OmLockExclusive}}, pbmLockSet(op)...)
		},
		Steps:       restoreRunSteps,
		CheckSet:    func(op *models.OmOperation) CheckSet { return pbmConfigureCheckSet(pbmParamsOf(op)) },
		Subjects:    pbmSubjects,
		AgentNodes:  pbmAgentNodes,
		BeforeLocks: restoreRunBeforeLocks,
		OnEnterRunning: func(tx *reform.TX, op *models.OmOperation) error {
			err := restoreRunOnEnterRunning(tx, op)
			if err != nil {
				return err
			}
			return syncBackupSchedules(tx.Querier, reg, models.Now)
		},
		BeforeResolve: restoreRunBeforeResolve,
		OnSucceeded: func(tx *reform.TX, op *models.OmOperation) error {
			err := restoreRunOnSucceeded(tx, op)
			if err != nil {
				return err
			}
			return resumeSchedulesAfter(tx, reg, op)
		},
		OnFailed: restoreRunOnFailed,
	}
}

// restorePhrase is what an admin types to confirm a restore and to abandon one.
func restorePhrase(op *models.OmOperation) string {
	return fmt.Sprintf("RESTORE %s %.8s", pbmParamsOf(op).ClusterName, op.ID)
}

// restoreRunSteps repeats the check, guards the cluster, restores it, lets PMM and the applications in again, then reads the
// backup state again, which no write block waits for.
func restoreRunSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	steps := []string{
		restoreInventoryStep, restorePreflightStep, restoreReadyStep, restoreGuardOnStep, restoreStartStep, restoreObserveStep,
		restoreUsersStep, restoreVerifyStep, restoreGuardOffStep, pbmRefreshStep,
	}
	plans := make([]StepPlan, 0, len(steps))
	for _, step := range steps {
		plans = append(plans, pbmRunStep(params, step))
	}
	return plans
}

// restoreRunOnEnterRunning gives the restore its whole time, settles the attention on a write block it needs, and puts the
// scheduled backups of the cluster on hold.
func restoreRunOnEnterRunning(tx *reform.TX, op *models.OmOperation) error {
	err := restartDeadline(tx, op.ID, restoreDeadline)
	if err != nil {
		return err
	}
	clusterID := pbmParamsOf(op).ClusterID
	err = clearOnCluster(tx.Querier, clusterID, AttentionWritesBlocked)
	if err != nil {
		return err
	}
	return models.HoldOmBackupSchedules(tx, clusterID, op.ID)
}

// restoreRunBeforeResolve holds the cluster's row while a person decides on a restore, and refuses while other work counts on
// the restore, and a resume of one that never started or that PBM has ended.
func restoreRunBeforeResolve(tx *reform.TX, op *models.OmOperation, action ResolveAction) error {
	if action == ResolveCancel {
		if op.Status == models.OmOperationFailed && op.StartedAt != nil {
			return status.Errorf(codes.FailedPrecondition, "restore %s has begun; abandon it instead", op.ID)
		}
		return nil
	}
	err := lockBackupRecords(tx, pbmParamsOf(op).ClusterID)
	if err != nil {
		return err
	}
	err = refuseOtherWork(tx, op, action)
	if err != nil || action != ResolveResume {
		return err
	}
	err = refuseEndedRestore(tx.Querier, op)
	if err != nil {
		return err
	}
	err = clearOnCluster(tx.Querier, pbmParamsOf(op).ClusterID, AttentionWritesBlocked)
	if err != nil {
		return err
	}
	return recordResumed(tx, op.ID)
}

// recordResumed records that a person resumed a restore, after which it is not sent any more.
func recordResumed(tx *reform.TX, operationID string) error {
	restore := &models.OmRestore{}
	err := tx.SelectOneTo(restore, "WHERE operation_id = $1 FOR UPDATE", operationID)
	if err != nil {
		return fmt.Errorf("failed to read restore %s: %w", operationID, err)
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return err
	}
	progress.Resumed = true
	restore.Progress = encodeJSON(progress)
	err = tx.Update(restore)
	if err != nil {
		return fmt.Errorf("failed to record that restore %s was resumed: %w", operationID, err)
	}
	return nil
}

// refuseEndedRestore refuses to resume a restore that would have to be sent, as that needs a new check and confirmation: PMM may
// have let applications write since.
func refuseEndedRestore(q *reform.Querier, op *models.OmOperation) error {
	restore, err := findRestore(q, op.ID)
	if err != nil {
		return err
	}
	switch restore.State {
	case models.OmRestorePlanned, models.OmRestoreNotStarted:
		return status.Errorf(codes.FailedPrecondition, "restore %s never started and cannot be resumed; restore again, or abandon it", op.ID)
	case models.OmRestoreFailed, models.OmRestoreLost:
		return status.Errorf(codes.FailedPrecondition, "restore %s ended and cannot go on; restore again, or abandon it", op.ID)
	case models.OmRestoreSending, models.OmRestoreRunning, models.OmRestoreDone, models.OmRestoreUnfenced, models.OmRestoreUnknown:
	}
	return nil
}

// canResume reports whether ResumeOperation takes a restore, by the rules that it refuses one with.
func (s *Service) canResume(ctx context.Context, op *models.OmOperation) (bool, error) {
	if op.Status != models.OmOperationFailed {
		return false, nil
	}
	_, err := s.resumableKind(op)
	if err == nil {
		err = s.db.InTransactionContext(ctx, &sql.TxOptions{ReadOnly: true}, func(tx *reform.TX) error {
			err := refuseOtherWork(tx, op, ResolveResume)
			if err != nil {
				return err
			}
			return refuseEndedRestore(tx.Querier, op)
		})
	}
	if status.Code(err) == codes.FailedPrecondition {
		return false, nil
	}
	return err == nil, err
}

// restoreRunOnFailed raises writes_blocked at once for a write block that PMM saw on.
func restoreRunOnFailed(tx *reform.TX, op *models.OmOperation) error {
	block, err := findWriteBlock(tx.Querier, pbmParamsOf(op).ClusterID)
	if err != nil || block == nil || block.OnSince == nil {
		return err
	}
	return raiseOnCluster(tx.Querier, block.ClusterID, AttentionWritesBlocked, *block.OnSince)
}

// restoreRunOnSucceeded settles that the cluster was only partly restored and drops what the restore read.
func restoreRunOnSucceeded(tx *reform.TX, op *models.OmOperation) error {
	err := clearOnCluster(tx.Querier, pbmParamsOf(op).ClusterID, AttentionRestoreIncomplete)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE om_restore_checks SET reading = NULL WHERE operation_id = $1", op.ID)
	if err != nil {
		return fmt.Errorf("%s %s: failed to drop its reading: %w", op.Kind, op.ID, err)
	}
	return nil
}

// findRestore returns an operation's restore.
func findRestore(q *reform.Querier, operationID string) (*models.OmRestore, error) {
	restore := &models.OmRestore{}
	err := q.FindByPrimaryKeyTo(restore, operationID)
	if err != nil {
		return nil, fmt.Errorf("failed to read restore %s: %w", operationID, err)
	}
	return restore, nil
}

// RunRestore records an operation that, once confirmed, replaces a cluster's data with a backup's; it is admin-only.
func (s *Service) RunRestore(ctx context.Context, req *omv1.RunRestoreRequest) (*omv1.RunRestoreResponse, error) {
	var clusterID string
	var refusal error
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, backup, _, err := findRestorable(tx, req.GetBackupId())
		if err != nil {
			return err
		}
		clusterID = cluster.ID
		refusal = refuseUnrestorable(tx, backup)
		if refusal == nil {
			_, refusal = checkedPlan(tx.Querier, backup.ID, req.GetCheckOperationId())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if refusal != nil {
		return nil, enactError(refusal)
	}
	err = s.refuseUnreadyRestore(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return nil, err
	}
	var operationID string
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, backup, _, err := findRestorable(tx, req.GetBackupId())
		if err != nil {
			return err
		}
		err = refuseUnrestorable(tx, backup)
		if err != nil {
			return err
		}
		plan, err := checkedPlan(tx.Querier, backup.ID, req.GetCheckOperationId())
		if err != nil {
			return err
		}
		params, err := sealRestore(tx, cluster, targets)
		if err != nil {
			return err
		}
		params.Check = &restoreCheckParams{BackupID: backup.ID, Name: backup.Name}
		params.Restore = plan
		operationID, err = recordPbmOperation(tx, restoreRunKind, models.OmTriggerUser, params, pbmDeadline)
		if err != nil {
			return err
		}
		err = tx.Insert(&models.OmRestore{
			OperationID: operationID, ClusterID: cluster.ID, BackupID: backup.ID, BackupName: backup.Name, State: models.OmRestorePlanned,
		})
		if err != nil {
			return fmt.Errorf("failed to record the restore: %w", err)
		}
		return tx.Insert(&models.OmRestoreCheck{OperationID: operationID, BackupID: backup.ID, ClusterID: cluster.ID})
	})
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.RunRestoreResponse{OperationId: operationID}, nil
}

// sealRestore returns the plan of a restore on every data-bearing member, each of which must run PMM's backup agent, as one
// that does not could not be restarted.
func sealRestore(tx *reform.TX, cluster *models.OmCluster, targets map[string]pbmTarget) (pbmParams, error) {
	params, err := sealPbmAgents(tx, cluster, targets, restoreNotOursError())
	if err != nil {
		return params, err
	}
	for _, member := range params.Members {
		if !member.HostStep {
			return params, status.Errorf(codes.FailedPrecondition,
				"member %s has no backup agent installed by PMM; install PBM again from PMM", member.Host)
		}
	}
	params.AutomationUsername, params.AutomationSecretID, _, err = clusterAutomationUser(tx, cluster.ID)
	return params, err
}

// checkedPlan returns what a recent check showed a person of a restore of the backup, and refuses a check that is
// not this backup's, has not ended, is old or found something that blocks a restore.
func checkedPlan(q *reform.Querier, backupID, checkID string) (*restoreRunParams, error) {
	notFound := status.Errorf(codes.NotFound, "restore check %s of the backup was not found", checkID)
	if !models.IsUUID(checkID) {
		return nil, notFound
	}
	check := &models.OmRestoreCheck{}
	err := q.FindByPrimaryKeyTo(check, checkID)
	if errors.Is(err, reform.ErrNoRows) || (err == nil && check.BackupID != backupID) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the restore check: %w", err)
	}
	if check.Report == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "restore check %s has not finished", checkID)
	}
	report := &omv1.GetRestoreCheckResponse{}
	err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(check.Report, report)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the restore check: %w", err)
	}
	if !report.Restorable || report.Comparison == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "restore check %s found something that blocks a restore", checkID)
	}
	if time.Since(check.CapturedAt) > restoreCheckMaxAge {
		return nil, status.Errorf(codes.FailedPrecondition, "restore check %s is older than %g hours; check again", checkID, restoreCheckMaxAge.Hours())
	}
	plan := &restoreRunParams{CheckID: checkID, Databases: make([]inventoryDatabase, 0, len(report.Comparison.DatabasesDropped))}
	for _, database := range report.Comparison.DatabasesDropped {
		plan.Databases = append(plan.Databases, inventoryDatabase{Name: database.Name, Size: database.SizeBytes})
	}
	for _, finding := range report.Findings {
		if slices.Contains(restoreWriteBlockFindings, finding.Code) {
			plan.WriteBlock = &restoreFinding{Code: finding.Code, Text: finding.Text}
		}
		if finding.Code == restoreFindingExpire {
			plan.Expire = &restoreFinding{Code: finding.Code, Text: finding.Text}
		}
	}
	return plan, nil
}

// restoreNotices are what an admin is told before every restore.
var restoreNotices = []restoreFinding{
	{Code: "stop_applications", Text: "Stop every application that uses this cluster before you go on. PBM does not stop them. Anything they " +
		"write during the restore can stay in the cluster, and PMM cannot always detect it."},
	{Code: "users_go_back", Text: "All users and roles go back to the time of the backup. Users created since then are removed. Users " +
		"deleted since then can log in again. Passwords changed since then are the old ones again. This includes the cluster's admin " +
		"user. Check them before applications start."},
}

// restoreStates maps the states of a restore to the API's.
var restoreStates = map[models.OmRestoreState]omv1.RestoreState{
	models.OmRestorePlanned:    omv1.RestoreState_RESTORE_STATE_PLANNED,
	models.OmRestoreSending:    omv1.RestoreState_RESTORE_STATE_SENDING,
	models.OmRestoreRunning:    omv1.RestoreState_RESTORE_STATE_RUNNING,
	models.OmRestoreDone:       omv1.RestoreState_RESTORE_STATE_DONE,
	models.OmRestoreFailed:     omv1.RestoreState_RESTORE_STATE_FAILED,
	models.OmRestoreLost:       omv1.RestoreState_RESTORE_STATE_LOST,
	models.OmRestoreUnfenced:   omv1.RestoreState_RESTORE_STATE_UNFENCED,
	models.OmRestoreNotStarted: omv1.RestoreState_RESTORE_STATE_NOT_STARTED,
	models.OmRestoreUnknown:    omv1.RestoreState_RESTORE_STATE_UNKNOWN,
}

// GetRestore returns what a restore drops, how it stands and what it found; it is admin-only, since it names databases, users
// and clients.
func (s *Service) GetRestore(ctx context.Context, req *omv1.GetRestoreRequest) (*omv1.GetRestoreResponse, error) {
	operationID := req.GetOperationId()
	notFound := status.Errorf(codes.NotFound, "restore %s was not found", operationID)
	if !models.IsUUID(operationID) {
		return nil, notFound
	}
	q := s.db.WithContext(ctx)
	restore, err := findRestore(q, operationID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	op, _, err := getOperation(q, operationID)
	if err != nil {
		return nil, operationReadError(err)
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	warnings := progress.Warnings
	if len(progress.LeftOut) > 0 {
		names, err := monitoringUsernames(q, progress.LeftOut)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		warnings = append(warnings, restoreFinding{Code: "monitoring_user_left_out", Text: fmt.Sprintf("PMM did not bring back these monitoring "+
			"users, as it could log in as them before the restore with no password it has, or they have none in the admin database: %s; "+
			"check that they can log in",
			strings.Join(names, ", "))})
	}
	params := pbmParamsOf(op)
	notices := slices.Clone(restoreNotices)
	if params.Restore != nil && params.Restore.WriteBlock != nil {
		notices = append(notices, *params.Restore.WriteBlock)
	}
	if params.Restore != nil && params.Restore.Expire != nil {
		notices = append(notices, *params.Restore.Expire)
	}
	risks, err := findBackupRisks(q, restore.BackupID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	notices = append(notices, risks.findings()...)
	resp := &omv1.GetRestoreResponse{
		OperationId: restore.OperationID, ClusterId: restore.ClusterID, BackupId: restore.BackupID, BackupName: restore.BackupName,
		State: restoreStates[restore.State], PbmName: restore.PbmName, PbmStatus: progress.Status, ConfirmPhrase: op.ConfirmPhrase,
		Notices: restoreFindings(notices), Warnings: restoreFindings(warnings), Clients: restoreClients(progress.writers()),
		DataDropped: restore.DataDropped, Silent: progress.Silent, WaitsFor: progress.WaitsFor, ErrorNamespace: progress.ErrorNamespace,
		StartedAt: optTimestamp(restore.StartedAt), FinishedAt: optTimestamp(restore.FinishedAt), UpdatedAt: optTimestamp(&restore.UpdatedAt),
		SentAt: optTimestamp(progress.SentAt), ResumeBackupSchedules: restore.ResumeSchedules,
		MayBeWriting: !restore.Settled(), CanRestoreAgain: op.Status == models.OmOperationFailed && restore.Settled(),
	}
	host, waitedSince, err := restoreWaitsFor(q, op)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp.UnansweredHost, resp.UnansweredSince = host, optTimestamp(waitedSince)
	block, err := findWriteBlock(q, restore.ClusterID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp.WriteBlock = writeBlockState(block)
	if block != nil && block.OperationID == op.ID && op.Status == models.OmOperationFailed {
		resp.WriteBlockStaysReason, err = writeBlockStays(s.db.Querier, restore)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		resp.AbandonAllowsWrites = resp.WriteBlockStaysReason == ""
	}
	resp.CanResume, err = s.canResume(ctx, op)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if params.Restore != nil {
		resp.CheckOperationId = params.Restore.CheckID
		for _, database := range params.Restore.Databases {
			resp.Databases = append(resp.Databases, &omv1.RestoreDatabase{Name: database.Name, SizeBytes: database.Size})
		}
	}
	if restore.Comparison != nil {
		resp.Comparison = &omv1.RestoreComparison{}
		err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(restore.Comparison, resp.Comparison)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to decode the comparison of the restore: %s", err)
		}
	}
	return resp, nil
}

// restoreFindings returns findings as the API shows them.
func restoreFindings(findings []restoreFinding) []*omv1.RestoreFinding {
	out := make([]*omv1.RestoreFinding, 0, len(findings))
	for _, finding := range findings {
		out = append(out, &omv1.RestoreFinding{Code: finding.Code, Blocking: finding.Blocking, Text: finding.Text})
	}
	return out
}

// restoreClients returns connected clients as the API shows them.
func restoreClients(clients []inventoryClient) []*omv1.RestoreClient {
	out := make([]*omv1.RestoreClient, 0, len(clients))
	for _, client := range clients {
		out = append(out, &omv1.RestoreClient{
			Application: client.Application, User: client.User, Connections: client.Connections, Active: client.Active,
		})
	}
	return out
}

// restoreProgress is what a restore's steps keep between their runs and across a resume; it names clients and namespaces,
// which only admins read.
type restoreProgress struct {
	// Ref is the step's reference as of this progress; the copy on the step is only shown, as it is stored later.
	Ref pbmStepRef `json:"ref"`
	// Attempt is the step's attempt the phase belongs to, and Verdict the reason it failed with.
	Attempt    string     `json:"attempt,omitempty"`
	Phase      string     `json:"phase,omitempty"`
	PhaseSince *time.Time `json:"phase_since,omitempty"`
	Verdict    string     `json:"verdict,omitempty"`
	// Member is the member a phase that visits each one is at, and Primary the one last seen as primary.
	Member  int `json:"member,omitempty"`
	Primary int `json:"primary,omitempty"`

	// Seen are the commands that were there before PMM sent its own, SeenRecords the names of the records, and Settled the
	// commands no agent can take.
	Seen        []string        `json:"seen,omitempty"`
	SeenRecords []string        `json:"seen_records,omitempty"`
	Settled     []string        `json:"settled,omitempty"`
	Agents      []*agentProcess `json:"agents,omitempty"`
	// SendBefore is when the host stops to send the current start, by its own clock, and ReadyAt when PMM had that time.
	SendBefore int64      `json:"send_before,omitempty"`
	ReadyAt    *time.Time `json:"ready_at,omitempty"`
	// DatabasesAt is when PMM asked for the databases that it last compared with the confirmed ones.
	DatabasesAt *time.Time `json:"databases_at,omitempty"`
	// ReadLate says that a lookup's next reading begins after the last moment the host can have sent the start.
	ReadLate bool `json:"read_late,omitempty"`
	// Send numbers the sends that surely differ, SentAt is when the current one began, and Submits how often it left PMM.
	Send    int        `json:"send,omitempty"`
	SentAt  *time.Time `json:"sent_at,omitempty"`
	Submits int        `json:"submits,omitempty"`
	// AttemptAt is when the attempt of the step began.
	AttemptAt *time.Time `json:"attempt_at,omitempty"`
	// Resumed says that a person resumed the restore, after which PMM only looks for what was sent.
	Resumed bool `json:"resumed,omitempty"`
	// SentSettled are the settled commands of the current send, as a repeat under its key must say the same.
	SentSettled []string `json:"sent_settled,omitempty"`
	Retries     int      `json:"retries,omitempty"`
	// From and Until are when the host ran the only submission of the start, by its clock.
	From  *int64 `json:"from,omitempty"`
	Until *int64 `json:"until,omitempty"`
	// Undeletable says that this MongoDB cannot take PMM's command back.
	Undeletable bool `json:"undeletable,omitempty"`
	// OwnCommand is the id of that command, which its lock has too, and LockBeat the lock's last heartbeat before the restarts.
	OwnCommand string `json:"own_command,omitempty"`
	LockBeat   *int64 `json:"lock_beat,omitempty"`

	Status      string     `json:"status,omitempty"`
	StatusSince *time.Time `json:"status_since,omitempty"`
	Silent      bool       `json:"silent,omitempty"`
	WaitsFor    string     `json:"waits_for,omitempty"`
	ClusterTime int64      `json:"cluster_time,omitempty"`
	DeadReads   int        `json:"dead_reads,omitempty"`
	// GoneReads is how many reads in a row had no record of the restore any more.
	GoneReads int `json:"gone_reads,omitempty"`
	// Fence are the members whose agents are restarted before the restore counts as over.
	Fence []int `json:"fence,omitempty"`
	// ForeignAgent says that one of them also runs an agent of another user, which PMM did not restart.
	ForeignAgent bool `json:"foreign_agent,omitempty"`
	// Restarted says that the restore ended after every agent that may have run it was restarted.
	Restarted      bool   `json:"restarted,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
	ErrorNamespace string `json:"error_namespace,omitempty"`
	// Failure is the reason to fail with once PMM's users are back.
	Failure string `json:"failure,omitempty"`

	// User numbers the users in turn, UserID is an id of the current one and UsersDone are those of the ones before.
	User        int      `json:"user,omitempty"`
	UserID      string   `json:"user_id,omitempty"`
	UsersDone   []string `json:"users_done,omitempty"`
	UserFails   int      `json:"user_fails,omitempty"`
	FindPrimary bool     `json:"find_primary,omitempty"`
	// LoggedIn are the agents whose users could log in before a restore, and Refused says that the current user cannot after it.
	LoggedIn []string `json:"logged_in,omitempty"`
	Refused  bool     `json:"refused,omitempty"`
	// LeftOut are agents whose users were not brought back.
	LeftOut []string `json:"left_out,omitempty"`
	// Inherited says that LoggedIn also names those who could before an earlier restore, which may have taken their login.
	Inherited bool `json:"inherited,omitempty"`
	// KeepBlock says that only a person lifts the write block, as this restore or one before it ended with the block kept.
	KeepBlock bool `json:"keep_block,omitempty"`
	// SwitchSent says that this restore may have sent a switch of the write block that has no answer.
	SwitchSent bool `json:"switch_sent,omitempty"`
	// PendingSwitchUntil is until when the last switch of the restore before this one can arrive, which had no answer.
	PendingSwitchUntil *time.Time `json:"pending_switch_until,omitempty"`
	// LateSwitchUntil is until when any other switch of the write block that got no answer can still turn it on.
	LateSwitchUntil *time.Time `json:"late_switch_until,omitempty"`
	// BlockHeld says that PMM's write block is on since before the restore was sent, as far as PMM knows.
	BlockHeld bool              `json:"block_held,omitempty"`
	Clients   []inventoryClient `json:"clients,omitempty"`
	Warnings  []restoreFinding  `json:"warnings,omitempty"`
}

// restoreProgressOf decodes what a restore's steps kept.
func restoreProgressOf(restore *models.OmRestore) (*restoreProgress, error) {
	progress := &restoreProgress{}
	if restore.Progress == nil {
		return progress, nil
	}
	err := json.Unmarshal(restore.Progress, progress)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the progress of restore %s: %w", restore.OperationID, err)
	}
	return progress, nil
}

// warn keeps a warning unless one of its code is there.
func (p *restoreProgress) warn(code, text string) {
	if !slices.ContainsFunc(p.Warnings, func(finding restoreFinding) bool { return finding.Code == code }) {
		p.Warnings = append(p.Warnings, restoreFinding{Code: code, Text: text})
	}
}

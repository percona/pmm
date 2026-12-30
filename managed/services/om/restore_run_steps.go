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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Actions of the pbm_agent_restart host step.
const (
	agentActionRead    = "read"
	agentActionRestart = "restart"
)

// writeBlockOn blocks the writes of every user that may not bypass it.
const writeBlockOn = "on"

// Limits of a restore's steps.
const (
	restoreConfirmEvery = 5 * time.Second
	// A record follows the command within seconds, unless no agent takes it.
	restoreConfirmFor = 2 * time.Minute
	// An agent that took a command before its restart shows within this time.
	restoreSettleFor = 30 * time.Second
	// The host sends no restore later than this after its clock was read.
	restoreSendWithin = 5 * time.Minute
	// A list of the databases that was asked for longer ago is read again before the send, which leaves time for the longest read.
	restoreDatabasesFor = 15 * time.Minute
	// A lost start is looked for this long after that reading: until the host stops to send, plus the time the step may run.
	restoreLookupFor = 10 * time.Minute
	// A start is sent again, under its first key, only while PMM Extensions surely remembers the key.
	restoreResendFor = 10 * time.Minute
	restoreQuietFor  = 10 * time.Minute
	restoreHangsFor  = 10 * time.Minute

	restoreMaxRetries   = 3
	restoreKeptClients  = 50
	restoreMaxUserFails = 5
)

// Phases of a restore's steps.
const (
	phaseRead      = "read"
	phaseDatabases = "databases"
	phaseClock     = "clock"
	phaseSwitch    = "switch"
	phaseAgents    = "agents"
	phaseSend      = "send"
	phaseLookup    = "lookup"
	phaseConfirm   = "confirm"
	phaseWithdraw  = "withdraw"
	phaseRestart   = "restart"
	phaseSettle    = "settle"
	phaseWatch     = "watch"
	phaseFence     = "fence"
	phaseReread    = "reread"
	phaseQuiet     = "quiet"
	phaseUsers     = "users"
	phaseLifted    = "lifted"
)

// Reasons a restore's steps end with, some named by om_backup and some by pmm-managed.
const (
	restoreReasonNotReady         = "restore_not_ready"
	restoreReasonDatabasesChanged = "databases_changed"
	restoreReasonBackupDoubtful   = "backup_doubtful"
	restoreReasonWaiting          = "restore_waiting"
	restoreReasonAgentNotReady    = "agent_not_ready"
	restoreReasonRefused          = "restore_refused"
	restoreReasonNotStarted       = "restore_not_started"
	restoreReasonStartUnknown     = "start_unknown"
	restoreReasonFailed           = "restore_failed"
	restoreReasonLost             = "restore_lost"
	restoreReasonRecordGone       = "restore_record_gone"
	restoreReasonCheckFailed      = "restore_check_failed"
	restoreReasonUsersNotRestored = "users_not_restored"
	restoreReasonNotRecorded      = "start_not_recorded"
	restoreReasonTooLate          = "start_too_late"
	restoreReasonUnconfirmed      = "start_unconfirmed"
	restoreReasonStarted          = "restore_started"
	restoreReasonNoWithdraw       = "withdraw_unsupported"
	restoreReasonBusyElsewhere    = "pbm_busy_elsewhere"
	restoreReasonNotPrimary       = "not_primary"
	restoreReasonTooSlow          = "not_ready_in_time"
)

// restoreUnsentReasons are the reasons a start ends with when it surely sent nothing.
var restoreUnsentReasons = []string{
	restoreReasonNotPrimary, restoreFindingNoPrimary, pbmReasonLoginFailed, pbmReasonClusterUnreadable, pbmReasonNoConnection, "no_mongosh",
	"no_tmpfs", restoreReasonAgentNotReady, restoreReasonWaiting, pbmReasonPbmBusy, pbmReasonNotConfigured, backupReasonMissing,
	pbmReasonResyncStalled, pbmReasonDeleteStalled, pbmReasonRestoreStalled,
	restoreReasonRefused, restoreReasonNotRecorded, restoreReasonTooLate,
}

// restoreRun is one run of a restore's step: the step's reference, and the restore's record and progress, which outlive it.
type restoreRun struct {
	*pbmStepExecutor

	key    string
	epoch  int64
	params pbmParams
	ref    pbmStepRef
	row    *models.OmRestore
	p      *restoreProgress
}

// runRestoreRunStep runs one of the steps that only a restore has, and stores its progress before its result, so that a step
// that is run again goes on where it was and fails for the same reason.
func (e *pbmStepExecutor) runRestoreRunStep(
	ctx context.Context, step, idempotencyKey string, epoch int64, params pbmParams,
) (StepResultKind, []byte, error) {
	if params.Check == nil || params.Restore == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	row, err := findRestore(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	progress, err := restoreProgressOf(row)
	if err != nil {
		return "", nil, err
	}
	r := &restoreRun{pbmStepExecutor: e, key: idempotencyKey, epoch: epoch, params: params, ref: progress.Ref, row: row, p: progress}
	if r.p.Attempt != idempotencyKey {
		r.ref = pbmStepRef{}
		r.begin(step)
		// The time the step may take counts from here, whatever becomes of its first run.
		err = r.fenced(ctx, r.save)
		if err != nil {
			return "", nil, err
		}
	}
	r.ref.Backup = params.Check.Name
	kind := StepResultFailed
	if r.p.Verdict == "" {
		kind, err = r.runInTime(ctx, step)
		if err != nil {
			return "", nil, err
		}
	} else {
		r.ref.Reason = r.p.Verdict
		r.describeFailure()
	}
	if (kind == StepResultFailed || kind == StepResultBlocked) && slices.Contains([]string{restoreStartStep, restoreObserveStep}, step) {
		// The restore's state has moved on already, so the step must not be judged anew.
		r.p.Verdict = r.ref.Reason
	}
	err = r.fenced(ctx, r.save)
	if err != nil {
		return "", nil, err
	}
	return pbmStepResult(kind, r.ref)
}

// begin sets the phase an attempt of a step starts in.
func (r *restoreRun) begin(step string) {
	r.p.Attempt, r.p.AttemptAt, r.p.Verdict, r.p.Failure, r.p.Retries, r.p.UserFails = r.key, new(time.Now().UTC()), "", "", 0, 0
	phase := phaseRead
	switch step {
	case restoreStartStep:
		switch {
		case r.row.PbmName != nil:
			phase = phaseConfirm
		case r.row.State != models.OmRestorePlanned:
			phase = phaseLookup
		}
	case restoreObserveStep:
		switch r.row.State {
		case models.OmRestoreDone:
			phase = phaseQuiet
		case models.OmRestoreUnfenced:
			phase = phaseFence
		default:
			phase = phaseWatch
		}
	case restoreUsersStep:
		phase = phaseAgents
		r.firstUser()
	case restoreGuardOnStep:
		phase, r.p.FindPrimary = phaseUsers, true
		r.firstUser()
	case restoreGuardOffStep:
		phase = phaseAgents
	}
	r.enter(phase)
}

// run does one tick of a step.
func (r *restoreRun) run(ctx context.Context, step string) (StepResultKind, error) {
	switch step {
	case restoreReadyStep:
		return r.ready(ctx)
	case restoreGuardOnStep:
		return r.guardOn(ctx)
	case restoreStartStep:
		return r.start(ctx)
	case restoreObserveStep:
		return r.observeRestore(ctx)
	case restoreUsersStep:
		return r.users(ctx)
	case restoreVerifyStep:
		return r.verify(ctx)
	case restoreGuardOffStep:
		return r.guardOff(ctx)
	}
	return "", fmt.Errorf("%s %s: unknown step %s", r.op.Kind, r.op.ID, step)
}

// fenced runs a transaction that commits only while this PMM leads, by the epoch it leads in.
func (r *restoreRun) fenced(ctx context.Context, fn func(tx *reform.TX) error) error {
	epoch, ok := leaderEpochOf(ctx)
	if !ok {
		return fmt.Errorf("%s %s: no leader epoch to store the progress under", r.op.Kind, r.op.ID)
	}
	return r.inTransaction(ctx, func(tx *reform.TX) error {
		var leads int
		err := tx.QueryRow("SELECT 1 FROM om_leader_lease WHERE epoch = $1 FOR SHARE", epoch).Scan(&leads)
		if errors.Is(err, reform.ErrNoRows) {
			return fmt.Errorf("%s %s: another PMM leads", r.op.Kind, r.op.ID)
		}
		if err != nil {
			return fmt.Errorf("%s %s: failed to read the leader epoch: %w", r.op.Kind, r.op.ID, err)
		}
		return fn(tx)
	})
}

// save stores the restore's record with its progress and the step's reference, which count only together.
func (r *restoreRun) save(tx *reform.TX) error {
	r.p.Ref = r.ref
	encoded, err := json.Marshal(r.p)
	if err != nil {
		return fmt.Errorf("%s %s: failed to encode the progress: %w", r.op.Kind, r.op.ID, err)
	}
	r.row.Progress = encoded
	err = tx.Update(r.row)
	if err != nil {
		return fmt.Errorf("%s %s: failed to store the progress: %w", r.op.Kind, r.op.ID, err)
	}
	return nil
}

// enter moves the step to a phase, at its first member.
func (r *restoreRun) enter(phase string) {
	r.p.Phase, r.p.PhaseSince, r.p.Member = phase, new(time.Now().UTC()), 0
	r.fresh()
}

// next moves the phase to the next member.
func (r *restoreRun) next() {
	r.p.Member++
	r.fresh()
}

// fresh forgets the reads so far; the count of dispatches stays, as keys are made of it.
func (r *restoreRun) fresh() {
	r.ref = pbmStepRef{Dispatch: r.ref.Dispatch, Backup: r.ref.Backup}
}

// fail ends the step for a reason.
func (r *restoreRun) fail(reason string) (StepResultKind, error) {
	r.ref.Unanswered, _ = unansweredHost(r.params, r.ref)
	r.ref.Reason = reason
	r.describeFailure()
	return StepResultFailed, nil
}

// failWaiting ends the step over restores that wait in PBM, naming the members that could not be read when only they keep
// PMM from ruling those out; read is how the reading of the waiting ones ended.
func (r *restoreRun) failWaiting(read StepResultKind, waiting []restoreCommand) (StepResultKind, error) {
	kind, err := r.fail(restoreReasonWaiting)
	if err != nil || read != StepResultOk {
		return kind, err
	}
	var unread []string
	var known []*agentProcess
	for i, agent := range r.p.Agents {
		if agent == nil {
			unread = append(unread, r.params.Members[i].Host)
			continue
		}
		known = append(known, agent)
	}
	_, open := settledCommands(waiting, known)
	if len(unread) == 0 || (len(known) > 0 && len(open) > 0) {
		return kind, nil
	}
	r.ref.Unread = unread
	return kind, r.noteWriteBlock()
}

// noteWriteBlock notes for the text of a failure whether PMM's write block is on and whether it stays.
func (r *restoreRun) noteWriteBlock() error {
	block, err := findWriteBlock(r.db.Querier, r.params.ClusterID)
	if err != nil {
		return err
	}
	stays, err := writeBlockStays(r.db.Querier, r.row)
	if err != nil {
		return err
	}
	r.ref.WritesBlocked, r.ref.BlockStays = block != nil && block.OnSince != nil, stays != ""
	return nil
}

// restoreUnreadDetail says that members that could not be read keep PMM from ruling out a waiting restore, how writes stand and
// how to go on.
func restoreUnreadDetail(step string, ref pbmStepRef) string {
	hosts := pbmNamedHosts(ref.Unread)
	if step == restoreObserveStep {
		text := fmt.Sprintf("PBM finished the restore, but PMM could not read pbm-agent on %s, so it cannot rule out that another restore, which "+
			"waits in PBM, still replaces the data. ", hosts)
		if ref.WritesBlocked {
			text += "PMM's write block stays on meanwhile. "
		}
		return text + "Resume once PMM can read every member again"
	}
	text := fmt.Sprintf("PMM could not read pbm-agent on %s, so it cannot rule out that a restore that waits in PBM still runs. This restore was "+
		"not started; nothing was restored. ", hosts)
	return text + restoreBlockText(ref) + "Restore again once PMM can read every member"
}

// restoreBlockText says what becomes of PMM's write block after a restore that was not started, or nothing when it is off.
func restoreBlockText(ref pbmStepRef) string {
	switch {
	case ref.WritesBlocked && ref.BlockStays:
		return "PMM's write block stays on until a restore succeeds or somebody allows writes. "
	case ref.WritesBlocked:
		return "PMM allows writes again by itself. "
	case ref.MayBlock && ref.BlockStays:
		return "Writes may be blocked; they stay so until somebody allows writes. "
	case ref.MayBlock:
		return "Writes may be blocked; PMM allows them again by itself. "
	}
	return ""
}

// describeFailure adds what the text of a failure needs to the step's reference, which viewers read: no namespace or client.
func (r *restoreRun) describeFailure() {
	r.ref.Dropped, r.ref.ErrorCode, r.ref.Nodes = r.row.DataDropped, r.p.ErrorCode, nil
	if r.row.State != models.OmRestoreUnfenced {
		return
	}
	for _, member := range r.p.Fence[min(r.p.Member, len(r.p.Fence)):] {
		r.ref.Nodes = append(r.ref.Nodes, r.params.Members[member].Host)
	}
}

// send runs a host step on one of the members given, or any, and returns its result once it ended.
func (r *restoreRun) send(
	ctx context.Context, req extensionsPbmHostStepRequest, interval time.Duration, targets ...int,
) (StepResultKind, *pbmHostStepResult, error) {
	if len(targets) > 0 {
		r.ref.Targets = targets
	}
	// A phase and member of its own key each, so that no answer is taken for that of another member.
	key := fmt.Sprintf("%s/%s/%d", r.key, r.p.Phase, r.p.Member)
	return r.readBackup(ctx, key, r.epoch, r.params, &r.ref, req, interval, 0)
}

// readState reads PBM's restores from the primary, through one of the members given or any, and keeps which member that is.
func (r *restoreRun) readState(ctx context.Context, interval time.Duration, targets ...int) (StepResultKind, *restoreState, error) {
	req := extensionsPbmHostStepRequest{StepKind: pbmHostStepRestoreState}
	if r.row.PbmName != nil {
		req.Params.Name = *r.row.PbmName
	}
	kind, found, err := r.send(ctx, req, interval, targets...)
	if err != nil || found == nil {
		return kind, nil, err
	}
	state := found.RestoreState
	primary := r.memberIndex(state.Member)
	if primary >= 0 {
		r.p.Primary = primary
	}
	clients, err := r.withoutMonitoring(r.params, state.Clients)
	if err != nil {
		return "", nil, err
	}
	r.p.keepClients(clients)
	return kind, state, r.keepRecorded(state)
}

// recordedCommands returns the ids of the cluster's restore commands that PMM saw recorded, by this restore or an earlier one.
func (r *restoreRun) recordedCommands() ([]string, error) {
	row := &models.OmRestoreCommands{}
	err := r.db.FindByPrimaryKeyTo(row, r.params.ClusterID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the recorded restore commands: %w", r.op.Kind, r.op.ID, err)
	}
	var ids []string
	err = json.Unmarshal(row.Recorded, &ids)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to decode the recorded restore commands: %w", r.op.Kind, r.op.ID, err)
	}
	return ids, nil
}

// keepRecorded stores which commands PBM has recorded before anything is concluded from the reading, as a resync deletes the
// records and leaves the commands.
func (r *restoreRun) keepRecorded(state *restoreState) error {
	before, err := r.recordedCommands()
	if err != nil {
		return err
	}
	after := state.recorded(before)
	if slices.Equal(before, after) {
		return nil
	}
	_, err = r.db.Exec("INSERT INTO om_restore_commands (cluster_id, recorded) VALUES ($1, $2) "+
		"ON CONFLICT (cluster_id) DO UPDATE SET recorded = EXCLUDED.recorded", r.params.ClusterID, encodeJSON(after))
	if err != nil {
		return fmt.Errorf("%s %s: failed to store the recorded restore commands: %w", r.op.Kind, r.op.ID, err)
	}
	return nil
}

// settledIDs returns every command that no agent takes any more: those PBM has recorded and those older than every agent.
func (r *restoreRun) settledIDs() ([]string, error) {
	ids, err := r.recordedCommands()
	if err != nil {
		return nil, err
	}
	for _, id := range r.p.Settled {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// memberIndex returns the sealed member of a host PBM or MongoDB names, or -1.
func (r *restoreRun) memberIndex(host string) int {
	i := slices.IndexFunc(r.params.Members, func(member pbmMember) bool { return strings.EqualFold(member.Host, host) })
	if i >= 0 {
		return i
	}
	return slices.IndexFunc(r.params.Members, func(member pbmMember) bool { return pbmHostKey(member.Host) == pbmHostKey(host) })
}

// allMembers returns the index of every member.
func (r *restoreRun) allMembers() []int {
	all := make([]int, len(r.params.Members))
	for i := range all {
		all[i] = i
	}
	return all
}

// keepClients adds the clients seen connected while the restore ran; one with a user takes the place of one without when there
// are too many, as only the block of writes holds the others back.
func (p *restoreProgress) keepClients(clients []inventoryClient) {
	for _, client := range clients {
		client.Application = strings.ReplaceAll(client.Application, "\x00", "")
		client.User = strings.ReplaceAll(client.User, "\x00", "")
		known := slices.ContainsFunc(p.Clients, func(other inventoryClient) bool {
			return other.Application == client.Application && other.User == client.User
		})
		if known {
			continue
		}
		if len(p.Clients) < restoreKeptClients {
			p.Clients = append(p.Clients, client)
			continue
		}
		nameless := slices.IndexFunc(p.Clients, func(other inventoryClient) bool { return other.User == "" })
		if client.User != "" && nameless >= 0 {
			p.Clients = append(slices.Delete(p.Clients, nameless, nameless+1), client)
		}
	}
}

// writers returns the clients seen that may have written: under PMM's write block, one without a user cannot, and PBM's own
// connections can be such clients.
func (p *restoreProgress) writers() []inventoryClient {
	return slices.DeleteFunc(slices.Clone(p.Clients), func(client inventoryClient) bool { return p.BlockHeld && client.User == "" })
}

// warnOfClients replaces the warning of the clients that may have written while the restore ran.
func (p *restoreProgress) warnOfClients() {
	p.Warnings = slices.DeleteFunc(p.Warnings, func(finding restoreFinding) bool { return finding.Code == restoreWarningClients })
	if len(p.writers()) > 0 {
		p.warn(restoreWarningClients, "clients were connected while the restore ran, and what they wrote can be in the cluster; PMM does not "+
			"compare documents")
	}
}

// warnOfPartialBlock says whom the write block may let through, by what the step that found it on or switched it on says.
func (p *restoreProgress) warnOfPartialBlock(found writeBlockResult) {
	switch {
	case found.partial():
		p.warn(restoreFindingWriteBlockPartial, "the cluster does not enforce authentication, so PMM blocked the writes of clients that did not "+
			"log in, but a client that logged in may still have written; what it wrote during the restore can be in the cluster")
	case found.authUnread():
		p.warn(restoreFindingWriteBlockUnread, "PMM blocked the writes of applications, but could not find out whether that held every client "+
			"back; on a cluster that does not enforce authentication, what a client that logged in wrote during the restore can be in it")
	}
}

// ready ends the restore before it changes anything when the check it repeats finds something that blocks one, or a database
// that nobody agreed to drop.
func (r *restoreRun) ready(ctx context.Context) (StepResultKind, error) {
	check, reading, err := loadRestoreCheck(r.db.Querier, r.op.ID)
	if err != nil {
		return "", err
	}
	report, err := r.restoreReport(ctx, r.params, reading)
	if err != nil {
		return "", err
	}
	err = r.storeReport(check, report)
	if err != nil {
		return "", err
	}
	r.ref.Names = nil
	for _, finding := range report.Findings {
		if finding.Blocking {
			r.ref.Names = append(r.ref.Names, finding.Code)
		}
	}
	if !report.Restorable {
		return r.fail(restoreReasonNotReady)
	}
	if !r.agreedToDrop(reading.Inventory) {
		return r.fail(restoreReasonDatabasesChanged)
	}
	return StepResultOk, nil
}

// storeReport stores a report made just before the start, which says why the restore did not start.
func (r *restoreRun) storeReport(check *models.OmRestoreCheck, report *omv1.GetRestoreCheckResponse) error {
	var err error
	check.Report, err = protojson.Marshal(report)
	if err != nil {
		return fmt.Errorf("%s %s: failed to encode the report: %w", r.op.Kind, r.op.ID, err)
	}
	check.CapturedAt = report.CapturedAt.AsTime()
	err = r.db.Update(check)
	if err != nil {
		return fmt.Errorf("%s %s: failed to store the report: %w", r.op.Kind, r.op.ID, err)
	}
	return nil
}

// agreedToDrop reports whether the person who confirmed the restore saw every database the cluster has, which a list that is cut
// cannot show.
func (r *restoreRun) agreedToDrop(inventory *clusterInventory) bool {
	return !inventory.databasesCut() && !slices.ContainsFunc(inventory.Databases, func(database inventoryDatabase) bool {
		return !slices.ContainsFunc(r.params.Restore.Databases, func(agreed inventoryDatabase) bool { return agreed.Name == database.Name })
	})
}

// guardOn tries the monitoring users, blocks the writes of applications, unless MongoDB cannot or someone else does already, and
// turns off the monitoring that logs in to the cluster.
func (r *restoreRun) guardOn(ctx context.Context) (StepResultKind, error) {
	switch r.p.Phase {
	case phaseUsers:
		return r.tryLogins(ctx)
	case phaseRead:
		kind, found, err := r.writeBlock(ctx, r.key+"/"+r.p.Phase, r.epoch, r.params, &r.ref, writeBlockRead)
		if err != nil || found == nil {
			return kind, err
		}
		on, err := r.planWriteBlock(ctx, *found)
		if err != nil {
			return "", err
		}
		r.enter(phaseAgents)
		if on {
			r.enter(phaseSwitch)
		}
		return StepResultTimedOut, nil
	case phaseSwitch:
		kind, found, err := r.writeBlock(ctx, r.key+"/"+r.p.Phase, r.epoch, r.params, &r.ref, writeBlockOn)
		if err != nil {
			return "", err
		}
		if found == nil {
			stays, err := writeBlockStays(r.db.Querier, r.row)
			r.ref.BlockStays = stays != ""
			return kind, err
		}
		err = r.recordWriteBlock(ctx)
		if err != nil {
			return "", err
		}
		if r.ref.MayBlock {
			r.p.LateSwitchUntil = new(models.Now().Add(writeBlockSettleFor))
		}
		r.p.SwitchSent, r.p.BlockHeld = false, blocksNow(found.Mode)
		r.p.warnOfPartialBlock(*found)
		r.enter(phaseAgents)
		return StepResultTimedOut, nil
	}
	return StepResultOk, r.pauseMonitoring(ctx)
}

// recordWriteBlock records that PMM's write block is on, whether its row is still there or not, as only the row tells that the
// block is PMM's.
func (r *restoreRun) recordWriteBlock(ctx context.Context) error {
	err := r.fenced(ctx, func(tx *reform.TX) error {
		err := lockBackupRecords(tx, r.params.ClusterID)
		if err != nil {
			return err
		}
		now := models.Now()
		return tx.Save(&models.OmWriteBlock{ClusterID: r.params.ClusterID, OperationID: r.op.ID, IntendedAt: now, OnSince: &now})
	})
	if err != nil {
		return fmt.Errorf("%s %s: failed to record the write block: %w", r.op.Kind, r.op.ID, err)
	}
	return nil
}

// planWriteBlock decides from the mode it found whether PMM switches the write block on, and commits that it will before it does,
// so that a block is known as PMM's whatever happens to the answer.
func (r *restoreRun) planWriteBlock(ctx context.Context, found writeBlockResult) (bool, error) {
	on := false
	err := r.fenced(ctx, func(tx *reform.TX) error {
		err := lockBackupRecords(tx, r.params.ClusterID)
		if err != nil {
			return err
		}
		block, err := findWriteBlock(tx.Querier, r.params.ClusterID)
		if err != nil {
			return err
		}
		switch {
		case found.Mode == nil || !found.CanSwitch:
			r.p.warn(writeBlockReasonUnavailable, "PMM could not block the writes of applications on this cluster, so whatever they wrote during "+
				"the restore can be in it")
			return nil
		case *found.Mode != writeBlockModeOff && block == nil:
			r.p.warn("write_block_not_ours", "a write block was on before the restore, not PMM's, so PMM leaves it on")
			return nil
		}
		on = *found.Mode == writeBlockModeOff
		if !on {
			r.p.BlockHeld = true
			r.p.warnOfPartialBlock(found)
		}
		now := models.Now()
		// More than one switch can be without an answer, so a block that is on does not say that the last one arrived.
		r.p.LateSwitchUntil = later(r.p.LateSwitchUntil, r.p.PendingSwitchUntil)
		if r.p.SwitchSent {
			r.p.LateSwitchUntil = new(now.Add(writeBlockSettleFor))
		}
		r.p.SwitchSent, r.p.PendingSwitchUntil = on, nil
		err = r.save(tx)
		if err != nil {
			return err
		}
		if block == nil {
			return tx.Insert(&models.OmWriteBlock{ClusterID: r.params.ClusterID, OperationID: r.op.ID})
		}
		block.OperationID = r.op.ID
		switch {
		case on:
			block.IntendedAt, block.OnSince = now, nil
		case block.OnSince == nil:
			block.OnSince = &now
		}
		return tx.Update(block)
	})
	if err != nil {
		return false, fmt.Errorf("%s %s: failed to plan the write block: %w", r.op.Kind, r.op.ID, err)
	}
	return on, nil
}

// pauseMonitoring turns the monitoring that logs in to the cluster off.
func (r *restoreRun) pauseMonitoring(ctx context.Context) error {
	var tell []string
	err := r.fenced(ctx, func(tx *reform.TX) error {
		var err error
		tell, err = monitoringOff(tx, r.params, r.row)
		if err != nil {
			return err
		}
		return r.save(tx)
	})
	if err != nil {
		return err
	}
	tellAgents(ctx, r.stateUpdater, tell)
	return nil
}

// start sends the restore once and waits until PBM has a record of it, which alone proves that it started.
func (r *restoreRun) start(ctx context.Context) (StepResultKind, error) {
	if r.row.State == models.OmRestoreRunning {
		return StepResultOk, nil
	}
	switch r.p.Phase {
	case phaseRead:
		return r.startRead(ctx)
	case phaseAgents:
		return r.startAgents(ctx)
	case phaseDatabases:
		return r.startDatabases(ctx)
	case phaseClock:
		return r.startClock(ctx)
	case phaseSend:
		return r.startSend(ctx)
	case phaseLookup:
		return r.startLookup(ctx)
	case phaseConfirm:
		return r.startConfirm(ctx)
	case phaseWithdraw:
		return r.startWithdraw(ctx)
	case phaseRestart:
		return r.startRestart(ctx)
	}
	return r.startSettle(ctx)
}

// startRead finds the primary, and the commands that an agent may still take.
func (r *restoreRun) startRead(ctx context.Context) (StepResultKind, error) {
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil || state == nil {
		return kind, err
	}
	if state.busy() {
		return r.fail(pbmReasonPbmBusy)
	}
	stalled, err := r.stalledWork(state)
	if err != nil {
		return "", err
	}
	if stalled != "" {
		return r.fail(stalled)
	}
	if r.memberIndex(state.Member) < 0 {
		return r.fail(restoreReasonNotPrimary)
	}
	r.p.Settled = nil
	recorded, err := r.recordedCommands()
	if err != nil {
		return "", err
	}
	if len(state.waiting(recorded)) == 0 {
		r.enter(phaseDatabases)
		return StepResultTimedOut, nil
	}
	r.p.Agents = nil
	r.enter(phaseAgents)
	return StepResultTimedOut, nil
}

// startAgents finds out whether an agent can still take a command that waits, and sends nothing when one can.
func (r *restoreRun) startAgents(ctx context.Context) (StepResultKind, error) {
	settled, waiting, kind, err := r.settle(ctx)
	if err != nil || kind == StepResultTimedOut {
		return kind, err
	}
	if len(waiting) > 0 {
		return r.failWaiting(kind, waiting)
	}
	r.p.Settled = settled
	r.enter(phaseDatabases)
	return StepResultTimedOut, nil
}

// startDatabases reads the databases again once writes are blocked, or as late as it can where they are not, and ends the restore
// when nobody agreed to drop one of them.
func (r *restoreRun) startDatabases(ctx context.Context) (StepResultKind, error) {
	kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{StepKind: pbmHostStepInventory}, backupReadSoon)
	if err != nil || found == nil {
		return kind, err
	}
	if r.agreedToDrop(found.Inventory) {
		r.p.DatabasesAt = r.ref.SubmittedAt
		r.enter(phaseClock)
		return StepResultTimedOut, nil
	}
	check, reading, err := loadRestoreCheck(r.db.Querier, r.op.ID)
	if err != nil {
		return "", err
	}
	reading.Inventory = found.Inventory
	err = r.leaveOutMonitoring(r.params, reading.Inventory)
	if err != nil {
		return "", err
	}
	report, err := r.restoreReport(ctx, r.params, reading)
	if err != nil {
		return "", err
	}
	err = r.storeReport(check, report)
	if err != nil {
		return "", err
	}
	if found.Inventory.databasesCut() {
		return r.fail(compareDatabasesCut)
	}
	return r.fail(restoreReasonDatabasesChanged)
}

// startClock reads the restores again, on the host the start will run on: its clock says until when it may send, and a command
// that is there later is known as new.
func (r *restoreRun) startClock(ctx context.Context) (StepResultKind, error) {
	host := r.p.Primary
	kind, state, err := r.readState(ctx, restoreConfirmEvery, host)
	if err != nil || state == nil {
		return kind, err
	}
	if r.memberIndex(state.Member) != host {
		return r.readAgain(restoreReasonNotPrimary)
	}
	if state.busy() {
		return r.fail(pbmReasonPbmBusy)
	}
	stalled, err := r.stalledWork(state)
	if err != nil {
		return "", err
	}
	if stalled != "" {
		return r.fail(stalled)
	}
	settled, err := r.settledIDs()
	if err != nil {
		return "", err
	}
	if len(state.waiting(settled)) > 0 {
		return r.fail(restoreReasonWaiting)
	}
	r.p.Seen, r.p.SeenRecords, r.p.ReadLate = nil, nil, false
	for _, command := range state.Commands {
		r.p.Seen = append(r.p.Seen, command.ID)
	}
	for _, record := range state.Records {
		r.p.SeenRecords = append(r.p.SeenRecords, record.Name)
	}
	r.p.SendBefore, r.p.ReadyAt = state.ReadAt+int64(restoreSendWithin.Seconds()), new(time.Now().UTC())
	r.enter(phaseSend)
	return StepResultTimedOut, nil
}

// readAgain goes back to finding the primary, a few times at most.
func (r *restoreRun) readAgain(reason string) (StepResultKind, error) {
	if r.p.Retries >= restoreMaxRetries {
		return r.fail(reason)
	}
	r.p.Retries++
	r.enter(phaseRead)
	return StepResultTimedOut, nil
}

// settle reads since when each member's agent runs, then the commands that wait, and tells those no agent can take from the
// others; a member that cannot be read counts as one that can take any.
func (r *restoreRun) settle(ctx context.Context) ([]string, []restoreCommand, StepResultKind, error) {
	if r.p.Member < len(r.params.Members) {
		kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{
			StepKind: pbmHostStepAgentRestart, Params: extensionsPbmHostStepParams{Action: agentActionRead},
		}, restoreConfirmEvery, r.p.Member)
		if err != nil || kind == StepResultTimedOut {
			return nil, nil, kind, err
		}
		var agent *agentProcess
		if found != nil {
			agent = found.AgentProcess
			r.noteForeign(r.p.Member, agent)
		}
		r.p.Agents = append(r.p.Agents, agent)
		r.next()
		return nil, nil, StepResultTimedOut, nil
	}
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil || kind == StepResultTimedOut {
		return nil, nil, kind, err
	}
	if state == nil {
		return nil, []restoreCommand{{}}, kind, nil
	}
	known, err := r.settledIDs()
	if err != nil {
		return nil, nil, "", err
	}
	settled, waiting := settledCommands(state.waiting(known), r.p.Agents)
	return append(settled, r.p.Settled...), waiting, StepResultOk, nil
}

// noteForeign warns of pbm-agent processes that PMM neither counts nor restarts.
func (r *restoreRun) noteForeign(member int, agent *agentProcess) {
	if agent == nil || agent.ForeignProcesses == 0 {
		return
	}
	r.p.warn(restoreWarningForeignAgents, fmt.Sprintf("pbm-agent also runs on %s as a user PMM does not manage, and PMM does not restart that one; if it "+
		"belongs to this cluster, stop it, as it can take a restore", r.params.Members[member].Host))
}

// noteRestarted keeps whether a member restarted in this phase also runs an agent of another user.
func (r *restoreRun) noteRestarted(member int, agent *agentProcess) {
	r.noteForeign(member, agent)
	foreign := agent == nil || agent.ForeignProcesses > 0
	r.p.ForeignAgent = foreign || (r.p.Member > 0 && r.p.ForeignAgent)
}

// startSend sends the restore under one key, after it committed that it may have been sent, and not any more after a resume.
func (r *restoreRun) startSend(ctx context.Context) (StepResultKind, error) {
	if r.ref.SubmissionID != "" {
		return r.startAnswer(ctx)
	}
	if r.p.Submits > 0 && (r.p.Resumed || since(r.p.SentAt) > restoreResendFor) {
		r.enter(phaseLookup)
		return StepResultTimedOut, nil
	}
	tooOld := since(r.p.ReadyAt) >= restoreSendWithin || r.p.DatabasesAt == nil || since(r.p.DatabasesAt) >= restoreDatabasesFor
	if r.p.Submits == 0 && tooOld {
		// Nothing was sent, and the host would refuse to by its clock or the databases can have changed.
		r.p.Send++
		r.enter(phaseRead)
		return StepResultTimedOut, nil
	}
	if r.p.Submits == 0 {
		doubtful, err := r.backupDoubtful()
		if err != nil {
			return "", err
		}
		if doubtful {
			return r.fail(restoreReasonBackupDoubtful)
		}
	}
	if r.row.State == models.OmRestorePlanned {
		r.row.State, r.p.SentAt = models.OmRestoreSending, new(time.Now().UTC())
		r.p.From, r.p.Until = nil, nil
	}
	r.p.Submits++
	if r.p.Submits == 1 {
		settled, err := r.settledIDs()
		if err != nil {
			return "", err
		}
		if len(settled) > restoreSettledLimit {
			return r.notSent(restoreReasonWaiting)
		}
		r.p.SentSettled = settled
	}
	err := r.fenced(ctx, r.save)
	if err != nil {
		return "", err
	}
	sending := r.ref
	sending.Targets, sending.Dispatch = []int{r.p.Primary}, 0
	kind, err := r.submitBackupStep(ctx, fmt.Sprintf("%s/%s/%d", r.op.ID, restoreStartStep, r.p.Send), r.epoch, r.params, &sending,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepRestoreStart, Params: extensionsPbmHostStepParams{
			Name: r.params.Check.Name, SettledCommands: r.p.SentSettled, SendBefore: r.p.SendBefore,
		}})
	if err != nil {
		_, unsent := errors.AsType[*unsentError](err)
		if unsent {
			r.unsubmitted()
			err = errors.Join(err, r.fenced(ctx, r.save))
		}
		return "", err
	}
	sending.Dispatch = r.ref.Dispatch
	r.ref = sending
	if r.ref.SubmissionID != "" {
		return kind, nil
	}
	conflict := r.ref.Reason == pbmReasonDispatchRefused
	if conflict && kind == StepResultTimedOut {
		return kind, nil
	}
	if (r.p.Submits > 1 || conflict) && kind != StepResultTimedOut {
		// This try or an earlier one under this key may have come through.
		r.enter(phaseLookup)
		return StepResultTimedOut, nil
	}
	r.unsubmitted()
	if kind == StepResultTimedOut {
		return kind, nil
	}
	return r.notSent(r.ref.Reason)
}

// backupDoubtful reports whether PMM does not know that all files of the backup are there.
func (r *restoreRun) backupDoubtful() (bool, error) {
	backup, err := models.FindOmBackupByID(r.db.Querier, r.params.Check.BackupID)
	if err != nil {
		return false, fmt.Errorf("%s %s: failed to read the backup's record: %w", r.op.Kind, r.op.ID, err)
	}
	warnings, err := backup.WarningCodes()
	return slices.Contains(warnings, backupWarningDeleteSent), err
}

// unsubmitted takes back that a submit may have come through.
func (r *restoreRun) unsubmitted() {
	r.p.Submits--
	if r.p.Submits == 0 {
		r.row.State = models.OmRestorePlanned
	}
}

// startAnswer reads how the start ended on the host.
func (r *restoreRun) startAnswer(ctx context.Context) (StepResultKind, error) {
	secret, err := r.scrubPassword(r.params)
	if err != nil {
		return "", err
	}
	kind, reason, obs, err := r.readSubmission(ctx, r.ref.SubmissionID, secret)
	if err != nil || kind == StepResultTimedOut {
		return kind, err
	}
	name := ""
	if obs.Result != nil && obs.Result.Kind == pbmHostStepRestoreStart {
		name = obs.Result.Name
	}
	if r.p.Submits == 1 {
		if name == "" && slices.Contains(restoreUnsentReasons, reason) {
			return r.notSent(reason)
		}
		if reason != restoreReasonUnconfirmed {
			// Else the host refused to send twice, and the times can be of the run that sent nothing.
			r.p.From, r.p.Until = obs.CommandStartedAt, obs.CommandEndedAt
		}
	}
	if name == "" {
		r.enter(phaseLookup)
		return StepResultTimedOut, nil
	}
	r.row.PbmName = &name
	r.enter(phaseConfirm)
	return StepResultTimedOut, nil
}

// notSent goes back to before the send, and starts over when only the primary or the time was wrong and nobody resumed it.
func (r *restoreRun) notSent(reason string) (StepResultKind, error) {
	r.row.State, r.p.SentAt, r.p.Submits = models.OmRestorePlanned, nil, 0
	r.p.Send++
	if !r.p.Resumed && (reason == restoreReasonNotPrimary || reason == restoreReasonTooLate) {
		return r.readAgain(reason)
	}
	return r.fail(reason)
}

// startLookup looks for the command of a start whose answer was lost, and concludes that there is none only from a reading that
// began after the host can have sent it.
func (r *restoreRun) startLookup(ctx context.Context) (StepResultKind, error) {
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil {
		return "", err
	}
	if state == nil {
		return r.unknownOnFailure(kind)
	}
	own := ownCommands(state, r.params.Check.Name, r.p.Seen, r.p.From, r.p.Until)
	switch {
	case len(own) > 1 || state.CommandsTruncated:
		r.row.State = models.OmRestoreUnknown
		return r.fail(backupReasonStartAmbiguous)
	case len(own) == 1:
		r.row.PbmName = &own[0].Name
		r.enter(phaseConfirm)
		return StepResultTimedOut, nil
	case r.p.ReadyAt == nil:
		return r.startUnknown()
	case since(r.p.ReadyAt) < restoreLookupFor:
		return StepResultTimedOut, nil
	case !r.p.ReadLate:
		r.p.ReadLate = true
		return StepResultTimedOut, nil
	case state.newSince(r.p.Seen, r.p.SeenRecords):
		return r.startUnknown()
	}
	r.row.State = models.OmRestoreNotStarted
	return r.fail(restoreReasonNotStarted)
}

// unknownOnFailure turns a read that failed for good into a start PMM cannot tell of.
func (r *restoreRun) unknownOnFailure(kind StepResultKind) (StepResultKind, error) {
	if kind == StepResultTimedOut {
		return kind, nil
	}
	return r.startUnknown()
}

// startUnknown ends the step without knowing whether the restore will still start.
func (r *restoreRun) startUnknown() (StepResultKind, error) {
	r.row.State = models.OmRestoreUnknown
	return r.fail(restoreReasonStartUnknown)
}

// startConfirm waits for PBM's record of the restore, and takes the command back when none comes.
func (r *restoreRun) startConfirm(ctx context.Context) (StepResultKind, error) {
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil {
		return "", err
	}
	if state == nil {
		return r.unknownOnFailure(kind)
	}
	if state.record(*r.row.PbmName) != nil {
		r.row.State, r.row.StartedAt = models.OmRestoreRunning, new(models.Now())
		return StepResultOk, nil
	}
	r.noteOwn(state)
	if since(r.p.PhaseSince) >= restoreConfirmFor {
		r.p.Undeletable = false
		r.enter(phaseWithdraw)
	}
	return StepResultTimedOut, nil
}

// noteOwn keeps the id of PMM's command, which can be gone later, and the last heartbeat of its lock.
func (r *restoreRun) noteOwn(state *restoreState) {
	for _, command := range state.Commands {
		if command.Name == *r.row.PbmName {
			r.p.OwnCommand = command.ID
		}
	}
	r.p.LockBeat = nil
	for _, lock := range state.Locks {
		if r.owns(lock) {
			r.p.LockBeat = lock.HeartbeatAt
		}
	}
}

// owns reports whether a lock is the one of PMM's command.
func (r *restoreRun) owns(lock restoreLock) bool {
	return lock.Type == pbmLockRestore && r.p.OwnCommand != "" && lock.ID == r.p.OwnCommand
}

// startWithdraw deletes PMM's own command, before the agents are restarted, as one that has read it already is not stopped by that.
func (r *restoreRun) startWithdraw(ctx context.Context) (StepResultKind, error) {
	kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepRestoreWithdraw, Params: extensionsPbmHostStepParams{Name: *r.row.PbmName},
	}, restoreConfirmEvery)
	if err != nil {
		return "", err
	}
	switch {
	case found != nil:
	case r.ref.Reason == restoreReasonStarted && r.ref.SubmissionID == "":
		return r.confirmAgain()
	case r.ref.Reason == restoreReasonNoWithdraw && r.ref.SubmissionID == "":
		r.p.Undeletable = true
	default:
		return r.unknownOnFailure(kind)
	}
	r.enter(phaseRestart)
	return StepResultTimedOut, nil
}

// confirmAgain goes back to waiting for the record, a few times at most.
func (r *restoreRun) confirmAgain() (StepResultKind, error) {
	if r.p.Retries >= restoreMaxRetries {
		return r.startUnknown()
	}
	r.p.Retries++
	r.enter(phaseConfirm)
	return StepResultTimedOut, nil
}

// startRestart restarts the backup agent of every member, as one that read the command before it was deleted may still run it.
func (r *restoreRun) startRestart(ctx context.Context) (StepResultKind, error) {
	if r.p.Member >= len(r.params.Members) {
		r.enter(phaseSettle)
		return StepResultTimedOut, nil
	}
	settled, err := r.settledIDs()
	if err != nil {
		return "", err
	}
	if r.p.Undeletable {
		// The command stays there, and an agent that starts later than it does not take it.
		id, kind, err := r.ownCommandID(ctx)
		if err != nil || kind == StepResultTimedOut {
			return kind, err
		}
		if kind != StepResultOk {
			return r.startUnknown()
		}
		settled = append(settled, id)
	}
	kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepAgentRestart, Params: extensionsPbmHostStepParams{Action: agentActionRestart, SettledCommands: settled},
	}, restoreConfirmEvery, r.p.Member)
	if err != nil {
		return "", err
	}
	if found != nil {
		r.noteRestarted(r.p.Member, found.AgentProcess)
		r.next()
		return StepResultTimedOut, nil
	}
	if r.ref.SubmissionID == "" && r.ref.Reason == restoreReasonBusyElsewhere {
		// PBM works on something, which may be this restore.
		return r.confirmAgain()
	}
	return r.unknownOnFailure(kind)
}

// ownCommandID returns the id of PMM's command, which it reads once.
func (r *restoreRun) ownCommandID(ctx context.Context) (string, StepResultKind, error) {
	if r.p.OwnCommand != "" {
		return r.p.OwnCommand, StepResultOk, nil
	}
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil || state == nil {
		return "", kind, err
	}
	for _, command := range state.Commands {
		if command.Name == *r.row.PbmName {
			r.p.OwnCommand = command.ID
		}
	}
	r.fresh()
	if r.p.OwnCommand == "" {
		return "", StepResultFailed, nil
	}
	return "", StepResultTimedOut, nil
}

// startSettle concludes, some time after the restarts, that the restore did not start and will not.
func (r *restoreRun) startSettle(ctx context.Context) (StepResultKind, error) {
	if since(r.p.PhaseSince) < restoreSettleFor {
		return StepResultTimedOut, nil
	}
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil {
		return "", err
	}
	if state == nil {
		return r.unknownOnFailure(kind)
	}
	if state.record(*r.row.PbmName) != nil {
		return r.confirmAgain()
	}
	command := slices.ContainsFunc(state.Commands, func(command restoreCommand) bool { return command.Name == *r.row.PbmName })
	earlier, err := ownDeadRestore(r.db.Querier, r.params.ClusterID, r.op.ID)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", r.op.Kind, r.op.ID, err)
	}
	locked := slices.ContainsFunc(state.Locks, func(lock restoreLock) bool {
		return lock.Type == pbmLockRestore && !earlier.holds(state, lock) && !r.diedUnrecorded(state, lock)
	})
	if locked || (command && !r.p.Undeletable) {
		return r.startUnknown()
	}
	r.row.State, r.p.Restarted = models.OmRestoreNotStarted, slices.ContainsFunc(state.Locks, r.owns)
	r.ref.LockLeft = r.p.Restarted
	return r.fail(restoreReasonNotStarted)
}

// diedUnrecorded reports whether a lock is what is left of PMM's restore, whose agent on a restarted member ended before PBM had
// a record of it: PBM writes the record before it drops anything, and an agent that is gone cannot go on.
func (r *restoreRun) diedUnrecorded(state *restoreState, lock restoreLock) bool {
	unmoved := r.p.LockBeat != nil && lock.HeartbeatAt != nil && *r.p.LockBeat == *lock.HeartbeatAt
	restarted := r.memberIndex(lock.Node) >= 0
	return r.owns(lock) && restarted && unmoved && !r.p.ForeignAgent && !state.fresh(lock.HeartbeatAt, restoreSilentAfter)
}

// observeRestore watches the restore until PBM ended it or it is surely over.
func (r *restoreRun) observeRestore(ctx context.Context) (StepResultKind, error) {
	switch r.p.Phase {
	case phaseFence:
		return r.fence(ctx)
	case phaseQuiet, phaseAgents:
		return r.quiet(ctx)
	case phaseUsers:
		kind, err := r.restoreUsers(ctx)
		if err != nil || kind == StepResultTimedOut {
			return kind, err
		}
		if kind != StepResultOk {
			r.p.warn(restoreReasonUsersNotRestored, "the restore ended early, and PMM could not bring back the users it logs in as")
		}
		r.fresh()
		return r.fail(r.p.Failure)
	}
	return r.watch(ctx)
}

// watch reads how the restore stands; a primary that cannot be read says nothing of the restore and ends nothing.
func (r *restoreRun) watch(ctx context.Context) (StepResultKind, error) {
	kind, state, err := r.readState(ctx, backupReadSoon)
	if err != nil {
		return "", err
	}
	if state == nil {
		if r.ref.FailedReads > 0 {
			r.p.DeadReads, r.p.GoneReads = 0, 0
		}
		if kind != StepResultTimedOut {
			r.fresh()
			r.ref.ReadAt = new(time.Now().UTC())
		}
		return StepResultTimedOut, nil
	}
	verdict, dead := judgeRestore(state, *r.row.PbmName, r.p.DeadReads)
	if dead > r.p.DeadReads && state.ClusterTime <= r.p.ClusterTime {
		// The same reading again, or a clock that stands still, is no further sign.
		verdict, dead = restoreVerdictSilent, r.p.DeadReads
	}
	record := state.record(*r.row.PbmName)
	if record == nil {
		return r.recordGone(ctx, state)
	}
	r.p.DeadReads, r.p.GoneReads, r.p.ClusterTime = dead, 0, state.ClusterTime
	err = r.noteRecord(ctx, state, *record)
	if err != nil {
		return "", err
	}
	r.p.Silent = verdict == restoreVerdictSilent || verdict == restoreVerdictDead
	switch verdict {
	case restoreVerdictDone:
		return r.done()
	case restoreVerdictFailed:
		if r.p.ErrorCode == restoreErrorAgentLost && r.p.Phase != phaseReread {
			// PBM gave up on the agent, which may go on nevertheless.
			r.p.Fence = r.fenceFor(state, *record)
			r.enter(phaseFence)
			return StepResultTimedOut, nil
		}
		return r.over(models.OmRestoreFailed, restoreReasonFailed)
	case restoreVerdictUnknown, restoreVerdictRunning, restoreVerdictSilent, restoreVerdictDead:
	}
	if r.p.Phase == phaseReread && verdict != restoreVerdictRunning {
		return r.over(models.OmRestoreLost, restoreReasonLost)
	}
	if r.p.Phase == phaseReread {
		// Another agent goes on with it.
		r.enter(phaseWatch)
		r.ref.ReadAt = new(time.Now().UTC())
	}
	if verdict == restoreVerdictDead {
		r.p.Fence = r.fenceFor(state, *record)
		r.enter(phaseFence)
	}
	return StepResultTimedOut, nil
}

// recordGone ends a restore whose record PBM lost, as a resync by hand does: without it nothing tells how the restore ends, so
// its agent is restarted and the cluster counts as partly restored.
func (r *restoreRun) recordGone(ctx context.Context, state *restoreState) (StepResultKind, error) {
	alive := func(lock restoreLock) bool {
		return lock.Type == pbmLockRestore && state.fresh(lock.HeartbeatAt, restoreDeadAfter)
	}
	if slices.ContainsFunc(state.Locks, alive) {
		r.p.GoneReads, r.p.ClusterTime = 0, state.ClusterTime
		if r.p.Phase == phaseReread {
			r.row.State = models.OmRestoreRunning
			r.enter(phaseWatch)
			r.ref.ReadAt = new(time.Now().UTC())
		}
		return StepResultTimedOut, nil
	}
	if r.p.Phase == phaseReread {
		err := r.markDropped(ctx)
		if err != nil {
			return "", err
		}
		return r.over(models.OmRestoreLost, restoreReasonRecordGone)
	}
	if state.ClusterTime > r.p.ClusterTime {
		r.p.GoneReads++
	}
	r.p.ClusterTime, r.p.Silent = state.ClusterTime, true
	if r.p.GoneReads >= restoreDeadReads {
		r.p.Fence = r.fenceFor(state, restoreRecord{Name: *r.row.PbmName})
		r.enter(phaseFence)
	}
	return StepResultTimedOut, nil
}

// noteRecord keeps what PBM's record says, and marks the cluster as only partly restored as soon as PBM began to drop its data.
func (r *restoreRun) noteRecord(ctx context.Context, state *restoreState, record restoreRecord) error {
	if r.p.Status != record.Status || r.p.StatusSince == nil {
		r.p.Status, r.p.StatusSince = record.Status, new(time.Now().UTC())
	}
	r.p.WaitsFor, r.p.ErrorCode, r.p.ErrorNamespace = "", "", ""
	if !record.ended() && since(r.p.StatusSince) >= restoreHangsFor {
		r.p.WaitsFor = state.memberDown()
	}
	if record.ErrorCode != nil {
		r.p.ErrorCode = *record.ErrorCode
	}
	if record.ErrorNamespace != nil {
		r.p.ErrorNamespace = strings.ReplaceAll(*record.ErrorNamespace, "\x00", "")
	}
	if !record.DataDropped {
		return nil
	}
	return r.markDropped(ctx)
}

// markDropped marks the cluster as only partly restored.
func (r *restoreRun) markDropped(ctx context.Context) error {
	if r.row.DataDropped {
		return nil
	}
	r.row.DataDropped = true
	err := r.fenced(ctx, func(tx *reform.TX) error {
		err := lockBackupRecords(tx, r.params.ClusterID)
		if err != nil {
			return err
		}
		err = raiseOnCluster(tx.Querier, r.params.ClusterID, AttentionRestoreIncomplete, models.Now())
		if err != nil {
			return err
		}
		return r.save(tx)
	})
	if err != nil {
		return fmt.Errorf("%s %s: failed to mark the cluster as partly restored: %w", r.op.Kind, r.op.ID, err)
	}
	return nil
}

// fenceFor returns the member whose agent holds the restore's lock, or every member when none is known to.
func (r *restoreRun) fenceFor(state *restoreState, record restoreRecord) []int {
	lock := state.lockOf(record)
	if lock != nil {
		member := r.memberIndex(agentNode(lock.Node))
		if member >= 0 {
			return []int{member}
		}
	}
	return r.allMembers()
}

// fence restarts the agents that may still run the restore, without which it does not count as over.
func (r *restoreRun) fence(ctx context.Context) (StepResultKind, error) {
	if len(r.p.Fence) == 0 {
		r.p.Fence = r.allMembers()
	}
	settled, err := r.settledIDs()
	if err != nil {
		return "", err
	}
	if r.p.Member >= len(r.p.Fence) {
		r.enter(phaseReread)
		return StepResultTimedOut, nil
	}
	kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepAgentRestart, Params: extensionsPbmHostStepParams{Action: agentActionRestart, SettledCommands: settled},
	}, backupReadSoon, r.p.Fence[r.p.Member])
	if err != nil {
		return "", err
	}
	switch {
	case found != nil:
		r.noteRestarted(r.p.Fence[r.p.Member], found.AgentProcess)
		r.next()
		return StepResultTimedOut, nil
	case r.ref.SubmissionID == "" && r.ref.Reason == restoreReasonBusyElsewhere:
		// A lock came to life again, which may be the restore's.
		r.p.DeadReads, r.p.GoneReads, r.row.State = 0, 0, models.OmRestoreRunning
		r.enter(phaseWatch)
		r.ref.ReadAt = new(time.Now().UTC())
		return StepResultTimedOut, nil
	case kind == StepResultTimedOut:
		return kind, nil
	}
	r.row.State = models.OmRestoreUnfenced
	r.fresh()
	return r.fail(restoreReasonLost)
}

// over ends a restore that did not finish; PMM's users are brought back first when PBM had begun to drop data, as they can be gone.
func (r *restoreRun) over(state models.OmRestoreState, reason string) (StepResultKind, error) {
	r.row.State, r.row.FinishedAt, r.p.Silent, r.p.WaitsFor = state, new(models.Now()), false, ""
	r.p.Restarted = r.p.Phase == phaseReread && !r.p.ForeignAgent
	if !r.row.DataDropped {
		return r.fail(reason)
	}
	r.p.Failure = reason
	r.firstUser()
	r.enter(phaseUsers)
	return StepResultTimedOut, nil
}

// done records that PBM finished, and goes on to see that nothing else waits to run after it.
func (r *restoreRun) done() (StepResultKind, error) {
	r.row.State, r.row.FinishedAt, r.p.Silent, r.p.WaitsFor = models.OmRestoreDone, new(models.Now()), false, ""
	r.enter(phaseQuiet)
	return StepResultTimedOut, nil
}

// quiet ends the watch once PBM works on nothing and no restore that an agent could take waits, as that one would replace what
// this one restored.
func (r *restoreRun) quiet(ctx context.Context) (StepResultKind, error) {
	if r.p.Phase == phaseAgents {
		settled, waiting, kind, err := r.settle(ctx)
		if err != nil || kind == StepResultTimedOut {
			return kind, err
		}
		if kind != StepResultOk || len(waiting) > 0 {
			return r.failWaiting(kind, waiting)
		}
		r.p.Settled = settled
		r.enter(phaseQuiet)
		return StepResultTimedOut, nil
	}
	kind, state, err := r.readState(ctx, backupReadSoon)
	if err != nil || state == nil {
		return kind, err
	}
	settled, err := r.settledIDs()
	if err != nil {
		return "", err
	}
	if len(state.waiting(settled)) > 0 {
		r.p.Agents = nil
		r.enter(phaseAgents)
		return StepResultTimedOut, nil
	}
	if !state.busy() {
		return StepResultOk, nil
	}
	if since(r.p.PhaseSince) >= restoreQuietFor {
		return r.fail(pbmReasonPbmBusy)
	}
	return StepResultTimedOut, nil
}

// users brings back the users PMM logs in as, whose passwords went back to the backup's or who are gone.
func (r *restoreRun) users(ctx context.Context) (StepResultKind, error) {
	if r.p.Phase == phaseAgents {
		// Monitoring came on again if the operation had failed, and only a new process logs in anew.
		err := r.pauseMonitoring(ctx)
		if err != nil {
			return "", err
		}
		r.enter(phaseUsers)
		return StepResultTimedOut, nil
	}
	return r.restoreUsers(ctx)
}

// tryLogins finds out which monitoring users can log in, as only those are brought back after the restore.
func (r *restoreRun) tryLogins(ctx context.Context) (StepResultKind, error) {
	users, _, err := r.restoredUsers(r.params)
	if err != nil {
		return "", err
	}
	users = slices.DeleteFunc(users, func(user restoredUser) bool { return !user.monitors() })
	user := r.currentUser(users)
	if user == nil {
		r.enter(phaseRead)
		return StepResultTimedOut, nil
	}
	if r.p.FindPrimary {
		return r.findPrimary(ctx, "")
	}
	kind, found, err := r.sendUser(ctx, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepUserLogin, Secret: &user.password, Params: extensionsPbmHostStepParams{Username: user.name},
	})
	switch {
	case err != nil:
		return "", err
	case found == nil:
		return r.userFailed(kind, r.ref.Reason)
	case !r.answered(*user, found):
		return r.askAgain(pbmReasonClusterUnreadable)
	case *found.LoggedIn:
		r.keepLogin(users, *user)
	case !r.p.Inherited:
		r.forgetLogin(*user)
	}
	r.nextUser()
	return StepResultTimedOut, nil
}

// restoreUsers creates or changes on the primary one user after the other who cannot log in, and leaves the monitoring users
// alone who could not before the restore either.
func (r *restoreRun) restoreUsers(ctx context.Context) (StepResultKind, error) {
	users, elsewhere, err := r.restoredUsers(r.params)
	if err != nil {
		return "", err
	}
	var brought []string
	var rejected []restoredUser
	users = slices.DeleteFunc(users, func(user restoredUser) bool {
		if r.bringsBack(user) && !slices.Contains(brought, user.name) {
			brought = append(brought, user.name)
			return false
		}
		rejected = append(rejected, user)
		return true
	})
	// A user that came back with another password is not left out, but its namesake in another database is.
	rejected = slices.DeleteFunc(rejected, func(user restoredUser) bool { return slices.Contains(brought, user.name) })
	r.p.LeftOut = nil
	for _, user := range slices.Concat(elsewhere, rejected) {
		r.p.LeftOut = append(r.p.LeftOut, user.ids[0])
	}
	user := r.currentUser(users)
	if user == nil {
		return StepResultOk, nil
	}
	if r.p.FindPrimary {
		return r.findPrimary(ctx, restoreReasonUsersNotRestored)
	}
	req := extensionsPbmHostStepRequest{
		StepKind: pbmHostStepUsersUpsert, Secret: &user.password,
		Params: extensionsPbmHostStepParams{Username: user.name, Roles: user.roles, RolesMode: user.rolesMode},
	}
	if user.monitors() && !r.p.Refused {
		req.StepKind, req.Params = pbmHostStepUserLogin, extensionsPbmHostStepParams{Username: user.name}
	}
	kind, found, err := r.sendUser(ctx, req)
	switch {
	case err != nil:
		return "", err
	case found == nil:
		return r.userFailed(kind, restoreReasonUsersNotRestored)
	case !r.answered(*user, found):
		return r.askAgain(restoreReasonUsersNotRestored)
	case found.LoggedIn != nil && !*found.LoggedIn:
		r.p.Refused, r.p.UserFails = true, 0
	default:
		r.nextUser()
	}
	return StepResultTimedOut, nil
}

// bringsBack reports whether a restore brings a user back: PMM's own, and one that could log in before.
func (r *restoreRun) bringsBack(user restoredUser) bool {
	return !user.monitors() || slices.ContainsFunc(user.ids, func(id string) bool { return slices.Contains(r.p.LoggedIn, id) })
}

// keepLogin records that a user could log in, with the only one of its passwords that is right.
func (r *restoreRun) keepLogin(users []restoredUser, user restoredUser) {
	for _, other := range users {
		if other.name != user.name {
			continue
		}
		// After a restore that dropped data the backup's password works, not the one from before it.
		if r.p.Inherited && other.password != user.password && r.bringsBack(other) {
			return
		}
		r.forgetLogin(other)
	}
	r.p.LoggedIn = append(r.p.LoggedIn, user.ids...)
}

// forgetLogin takes a user off those that could log in.
func (r *restoreRun) forgetLogin(user restoredUser) {
	r.p.LoggedIn = slices.DeleteFunc(r.p.LoggedIn, func(id string) bool { return slices.Contains(user.ids, id) })
}

// answered reports whether an answer is of the user and, for a login, of the primary; an agent that has another user by then
// says nothing of that one's login.
func (r *restoreRun) answered(user restoredUser, found *pbmHostStepResult) bool {
	if found.Username != user.name {
		r.forgetLogin(user)
		return false
	}
	return found.LoggedIn == nil || *found.Primary
}

// firstUser starts over with the users.
func (r *restoreRun) firstUser() {
	r.p.User, r.p.UserID, r.p.UsersDone, r.p.UserFails, r.p.Refused = 0, "", nil, 0, false
}

// currentUser returns the user whose turn it is, or nil when all had theirs; the list is read anew each time, so a user is
// known by the ids of its agents and not by its place.
func (r *restoreRun) currentUser(users []restoredUser) *restoredUser {
	if r.p.UserID != "" {
		i := slices.IndexFunc(users, func(user restoredUser) bool { return slices.Contains(user.ids, r.p.UserID) })
		if i >= 0 {
			return &users[i]
		}
		r.nextUser()
	}
	i := slices.IndexFunc(users, func(user restoredUser) bool {
		return !slices.ContainsFunc(user.ids, func(id string) bool { return slices.Contains(r.p.UsersDone, id) })
	})
	if i < 0 {
		return nil
	}
	r.p.UserID = users[i].ids[0]
	return &users[i]
}

// sendUser runs a step for the current user on the primary.
func (r *restoreRun) sendUser(ctx context.Context, req extensionsPbmHostStepRequest) (StepResultKind, *pbmHostStepResult, error) {
	r.p.Member = r.p.User
	kind, found, err := r.send(ctx, req, backupReadSoon, r.p.Primary)
	if r.ref.SubmissionID != "" || r.p.Primary != r.ref.NotConnected {
		r.ref.NotConnected, r.ref.NotConnectedAt = 0, nil
	}
	return kind, found, err
}

// nextUser moves on to the next user.
func (r *restoreRun) nextUser() {
	r.p.User++
	r.p.UsersDone = append(r.p.UsersDone, r.p.UserID)
	r.p.UserID, r.p.UserFails, r.p.Refused = "", 0, false
	r.next()
}

// userFailed repeats a step for a user that ended without a result.
func (r *restoreRun) userFailed(kind StepResultKind, reason string) (StepResultKind, error) {
	if r.ref.SubmissionID != "" || r.ref.Reason == "" {
		return kind, nil
	}
	if r.ref.FailedReads == 0 && kind == StepResultTimedOut {
		return kind, nil
	}
	return r.askAgain(reason)
}

// askAgain looks for the primary and repeats the step for the current user, and fails for the reason after too many times.
func (r *restoreRun) askAgain(reason string) (StepResultKind, error) {
	r.p.UserFails++
	if r.p.UserFails >= restoreMaxUserFails {
		return r.fail(reason)
	}
	r.p.FindPrimary = true
	away, at := r.ref.NotConnected, r.ref.NotConnectedAt
	if r.ref.Reason == hostStepRefusalTargetUnavailable && (at == nil || away != r.ref.MemberIndex) {
		away, at = r.ref.MemberIndex, r.ref.RefusedAt
	}
	r.fresh()
	r.ref.NotConnected, r.ref.NotConnectedAt, r.ref.ReadAt = away, at, new(time.Now().UTC())
	return StepResultTimedOut, nil
}

// findPrimary looks for the primary before a step for a user, and fails for the reason given or that of the reading.
func (r *restoreRun) findPrimary(ctx context.Context, reason string) (StepResultKind, error) {
	kind, state, err := r.readState(ctx, restoreConfirmEvery)
	if err != nil || kind == StepResultTimedOut {
		return kind, err
	}
	if state == nil {
		return r.fail(cmp.Or(reason, r.ref.Reason))
	}
	r.p.FindPrimary = false
	away, at := r.ref.NotConnected, r.ref.NotConnectedAt
	r.fresh()
	r.ref.NotConnected, r.ref.NotConnectedAt = away, at
	return StepResultTimedOut, nil
}

// printable replaces what a name can hold and a text cannot show.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(name, "?"))
}

// verify compares the cluster with what PMM recorded of the backup; only a difference that the record cannot explain fails it.
func (r *restoreRun) verify(ctx context.Context) (StepResultKind, error) {
	kind, found, err := r.send(ctx, extensionsPbmHostStepRequest{StepKind: pbmHostStepInventory}, backupReadSoon)
	if err != nil || found == nil {
		return kind, err
	}
	_, reading, err := loadRestoreCheck(r.db.Querier, r.op.ID)
	if err != nil {
		return "", err
	}
	contents, err := r.restoredContents(r.params, &reading)
	if err != nil {
		return "", err
	}
	inventory := *found.Inventory
	err = r.leaveOutOwn(contents, &inventory)
	if err != nil {
		return "", err
	}
	comparison := compareWithBackup(contents, inventory)
	comparison.DatabasesDropped = nil
	r.row.Comparison, err = protojson.Marshal(restoreComparisonProto(comparison, nil))
	if err != nil {
		return "", fmt.Errorf("%s %s: failed to encode the comparison: %w", r.op.Kind, r.op.ID, err)
	}
	r.p.Warnings = slices.DeleteFunc(r.p.Warnings, func(finding restoreFinding) bool { return slices.Contains(restoreVerifyWarnings, finding.Code) })
	block, err := findWriteBlock(r.db.Querier, r.params.ClusterID)
	if err != nil {
		return "", err
	}
	r.p.BlockHeld = r.p.BlockHeld && block != nil
	r.p.warnOfClients()
	r.p.warn(restoreWarningAccounts, "only the names of users and roles were compared, not passwords or rights")
	risks, err := findBackupRisks(r.db.Querier, r.params.Check.BackupID)
	if err != nil {
		return "", err
	}
	switch {
	case risks.AtRisk == nil:
		r.p.warn(restoreFindingRenamesUnknown, "PMM could not tell whether collections were renamed while the backup ran, so it could not "+
			"confirm that their data is complete")
	case len(*risks.AtRisk) > 0:
		r.p.warn(restoreWarningUnconfirmed, fmt.Sprintf("the data of %s could not be confirmed, as collections were renamed while the "+
			"backup ran; check that it is complete", pbmNamedHosts(*risks.AtRisk)))
	}
	expiring := expiringNamespaces(contents)
	if len(expiring) > 0 {
		r.p.warn(restoreFindingExpire, restoreExpireText(expiring))
	}
	unexplained := comparison.unexplained()
	switch {
	case unexplained.differs():
		r.ref.Names = unexplained.counts()
		return r.fail(restoreReasonCheckFailed)
	case comparison.differs():
		r.p.warn(restoreWarningUncertain, fmt.Sprintf("the cluster differs from PMM's record of the backup (%s), but in this the record may not be "+
			"what the backup holds, so PMM cannot tell whether the restore is complete; look at the differences",
			strings.Join(comparison.counts(), ", ")))
	case comparison.result() == comparisonIncomplete:
		r.p.warn(restoreWarningIncomplete, "PMM could not compare all of the cluster with the backup")
	}
	return StepResultOk, nil
}

// restoreWarningForeignAgents warns of a backup agent that is not PMM's.
const restoreWarningForeignAgents = "foreign_pbm_agents"

// Warnings that come of the comparison after a restore.
const (
	restoreWarningClients     = "clients_during_restore"
	restoreWarningAccounts    = "accounts_not_compared"
	restoreWarningUncertain   = "comparison_uncertain"
	restoreWarningIncomplete  = "comparison_incomplete"
	restoreWarningUnconfirmed = "data_not_confirmed"
)

// restoreVerifyWarnings are the warnings a repeated comparison replaces.
var restoreVerifyWarnings = []string{
	restoreWarningAccounts, restoreWarningUncertain, restoreWarningIncomplete, restoreWarningUnconfirmed, restoreFindingRenamesUnknown,
	restoreFindingExpire,
}

// leaveOutOwn takes the users and roles that PMM itself keeps there out of both sides.
func (r *restoreRun) leaveOutOwn(contents *backupContents, inventory *clusterInventory) error {
	users, _, err := r.restoredUsers(r.params)
	if err != nil {
		return err
	}
	own := []string{pbmUserKey}
	for _, user := range users {
		if r.bringsBack(user) {
			own = append(own, "admin."+user.name)
		}
	}
	without := func(names, left []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(left, name) })
	}
	inventory.Users, inventory.Roles = without(inventory.Users, own), without(inventory.Roles, []string{pbmRoleKey})
	if contents != nil && contents.Users != nil {
		contents.Users = new(without(*contents.Users, own))
	}
	if contents != nil && contents.Roles != nil {
		contents.Roles = new(without(*contents.Roles, []string{pbmRoleKey}))
	}
	return nil
}

// counts says how much of each kind differs, without a name.
func (c *backupComparison) counts() []string {
	var counts []string
	for _, kind := range []struct {
		count     int
		one, many string
	}{
		{len(c.DatabasesNotInBackup), "1 extra database", "extra databases"},
		{len(c.NamespacesMissing), "1 missing namespace", "missing namespaces"},
		{len(c.NamespacesExtra), "1 extra namespace", "extra namespaces"},
		{len(c.OptionsDiffer), "1 namespace with other options", "namespaces with other options"},
		{len(c.IndexesMissing), "1 missing index", "missing indexes"},
		{len(c.IndexesExtra), "1 extra index", "extra indexes"},
		{len(c.IndexesDiffer), "1 index that differs", "indexes that differ"},
		{len(c.UsersRemoved), "1 extra user", "extra users"},
		{len(c.UsersReturning), "1 missing user", "missing users"},
		{len(c.RolesRemoved), "1 extra role", "extra roles"},
		{len(c.RolesReturning), "1 missing role", "missing roles"},
	} {
		switch kind.count {
		case 0:
		case 1:
			counts = append(counts, kind.one)
		default:
			counts = append(counts, fmt.Sprintf("%d %s", kind.count, kind.many))
		}
	}
	return counts
}

// guardOff turns monitoring on again, then lets applications write if PMM is who stopped them.
func (r *restoreRun) guardOff(ctx context.Context) (StepResultKind, error) {
	if r.p.Phase == phaseAgents {
		var tell []string
		err := r.fenced(ctx, func(tx *reform.TX) error {
			var err error
			tell, err = monitoringOn(tx, r.row)
			if err != nil {
				return err
			}
			return r.save(tx)
		})
		if err != nil {
			return "", err
		}
		tellAgents(ctx, r.stateUpdater, tell)
		r.enter(phaseSwitch)
		return StepResultTimedOut, nil
	}
	if r.p.Phase == phaseLifted {
		return StepResultOk, nil
	}
	block, err := findWriteBlock(r.db.Querier, r.params.ClusterID)
	if err != nil {
		return "", err
	}
	if block == nil {
		// Without the row nothing says since when the block is off.
		r.p.BlockHeld = false
		r.p.warnOfClients()
		return StepResultOk, nil
	}
	kind, found, err := r.writeBlock(ctx, r.key+"/"+r.p.Phase, r.epoch, r.params, &r.ref, writeBlockOff)
	if err != nil || found == nil {
		return kind, err
	}
	r.p.KeepBlock = false
	if !blocksNow(found.ModeBefore) {
		// Somebody else lifted the block, and nothing says when.
		r.p.BlockHeld = false
		r.p.warnOfClients()
	}
	r.enter(phaseLifted)
	return StepResultOk, r.fenced(ctx, func(tx *reform.TX) error {
		err := forgetLiftedBlock(tx, r.params.ClusterID)
		if err != nil {
			return err
		}
		return r.save(tx)
	})
}

// restoreErrorTexts says what each code of PBM's error of a restore means.
var restoreErrorTexts = map[string]string{
	"primary_changed":     "The primary changed during the restore",
	"storage_lost":        "PBM lost the storage during the restore",
	"backup_unreadable":   "PBM could not read the backup's files",
	"namespace_failed":    "The restore stopped on an error in one namespace, which the restore's report names",
	restoreErrorAgentLost: "PBM lost the agent that ran the restore",
}

// restoreNothingSentReasons is the text of each reason a start ends with that sent nothing.
var restoreNothingSentReasons = map[string]string{
	restoreReasonNotPrimary:    "the primary kept changing, or it is a member without PMM's backup agent",
	restoreFindingNoPrimary:    "the replica set has no primary",
	pbmReasonLoginFailed:       "the backup agent's user could not log in to the cluster",
	pbmReasonClusterUnreadable: "PMM could not reach the primary",
	restoreReasonAgentNotReady: "the backup agent on the primary is not ready",
	restoreReasonWaiting: "a restore waits in PBM that was sent outside PMM or whose record is gone, and it may still run; restarting " +
		"pbm-agent on every member settles it",
	pbmReasonPbmBusy:                 "PBM is running another operation on the cluster",
	pbmReasonNotConfigured:           "PBM on the cluster has no storage configured",
	restoreReasonNotRecorded:         "the host could not note the start on its disk, which may be full or read-only",
	restoreReasonTooLate:             "the start reached the host too late every time, by that host's clock",
	restoreReasonRefused:             "PBM refused to start the restore",
	restoreReasonInventoryUnreadable: "PMM could not read which databases the cluster has",
	restoreReasonInventoryTimedOut:   "reading which databases the cluster has took too long",
	pbmReasonDispatchRefused:         "PMM Extensions did not take the step",
}

// restoreAbandonFirstReasons are solved by applying the backup settings or installing PBM, which PMM refuses while a restore is open.
var restoreAbandonFirstReasons = []string{
	pbmReasonNotConfigured, pbmReasonStorageNotInitialized, restoreFindingStorage, restoreReasonTooOld, restoreReasonVersionsDiffer,
	pbmReasonResyncStalled, pbmReasonDeleteStalled, pbmReasonRestoreStalled, pbmReasonOtherStalled,
}

// restoreAgainAdvice says what to do after a restore that found any of the reasons and changed nothing.
func restoreAgainAdvice(reasons ...string) string {
	if slices.ContainsFunc(reasons, func(reason string) bool { return slices.Contains(restoreAbandonFirstReasons, reason) }) {
		return "Abandon this restore first, as PMM does not install PBM or apply backup settings while it is open. Then solve that and restore again"
	}
	return "Restore again once that is solved"
}

// restoreUnreadTexts says why PMM could not see how the cluster is after a restore.
var restoreUnreadTexts = map[string]string{
	pbmReasonLoginFailed:             "the backup agent's user could not log in to the cluster",
	pbmReasonClusterUnreadable:       "PMM could not reach the primary",
	restoreFindingNoPrimary:          "the replica set has no primary",
	restoreReasonInventoryUnreadable: "PMM could not read what the cluster holds",
	restoreReasonInventoryTimedOut:   "reading what the cluster holds took too long",
	pbmReasonDispatchRefused:         "PMM Extensions did not take a step after it",
}

// restoreGuardDetail is the text for the reason a step that switches the write block ended with, or empty for another one.
func restoreGuardDetail(step string, ref pbmStepRef) string {
	text := map[string]string{
		writeBlockReasonFailed:      "MongoDB did not switch the write block",
		writeBlockReasonUnavailable: "PMM may not switch the write block",
		pbmReasonLoginFailed:        "PMM could not log in to the cluster",
		pbmReasonClusterUnreadable:  "PMM could not reach the primary",
		restoreFindingNoPrimary:     "the replica set has no primary",

		hostStepRefusalTargetUnavailable: pbmReasonTexts[hostStepRefusalTargetUnavailable],
		pbmReasonNoAgentConnected:        pbmReasonTexts[pbmReasonNoAgentConnected],
		pbmReasonDispatchRefused:         restoreNothingSentReasons[pbmReasonDispatchRefused],
	}[ref.Reason]
	mayBlock := step == restoreGuardOnStep && ref.MayBlock
	if text == "" && mayBlock {
		text = "PMM does not know whether MongoDB switched the write block"
	}
	if text != "" {
		text += restoreUnansweredText(ref)
	}
	switch {
	case text == "":
		return ""
	case mayBlock:
		lifts := "PMM allows them again by itself"
		if ref.BlockStays {
			lifts = "they stay so until somebody allows writes"
		}
		return text + ", so the restore was not started, but writes may be blocked; " + lifts + ". Restore again, or abandon this restore"
	case step == restoreGuardOnStep:
		return text + ", so the restore was not started; nothing was changed. Restore again, or abandon this restore"
	}
	return text + "; the data was restored, but applications may not be able to write. Resume to try again"
}

// restoreUnansweredText names the member that gave no answer when a step failed, or nothing.
func restoreUnansweredText(ref pbmStepRef) string {
	if ref.Unanswered == "" {
		return ""
	}
	return fmt.Sprintf(" (no answer from %s)", ref.Unanswered)
}

// restoreReasonDetail is pmm-managed's text for the reason a restore's step ended with, or empty for one of another step.
func restoreReasonDetail(step string, ref pbmStepRef) string {
	if ref.Reason == restoreReasonWaiting && len(ref.Unread) > 0 {
		return restoreUnreadDetail(step, ref)
	}
	switch ref.Reason {
	case restoreReasonTooSlow:
		return restoreTooSlowDetail(step, ref)
	case restoreReasonNotReady:
		return fmt.Sprintf("the cluster or the backup is not ready for a restore (%s), so nothing was changed; the restore's check says more. %s",
			strings.Join(ref.Names, ", "), restoreAgainAdvice(ref.Names...))
	case restoreReasonBackupDoubtful:
		return "PMM no longer knows whether all files of the backup are there; the list of backups says why. Nothing was restored. Abandon this " +
			"restore and choose another backup"
	case restoreReasonDatabasesChanged:
		return "the cluster has a database that was not there when the restore was checked, so the restore was not started; " +
			"nothing was restored. Restore again: the new check shows it"
	case compareDatabasesCut:
		return restoreDatabasesCutText + "; nothing was restored. Restore again once it has fewer, or abandon this restore"
	case restoreReasonNotStarted:
		text := "PBM did not start the restore. Nothing was changed. Restore again, or abandon this restore"
		if ref.LockLeft {
			text += "; if you abandon it, apply the cluster's backup settings again before the next backup, even if they are unchanged"
		}
		return text
	case restoreReasonStartUnknown:
		return "PMM cannot tell whether the restore will still start. Check pbm-agent on every member, then resume"
	case backupReasonStartAmbiguous:
		if step == restoreStartStep {
			return "more than one restore of the backup was sent to PBM, and PMM cannot tell which one is its own. Check pbm-agent on every member, " +
				"then resume"
		}
		return ""
	case restoreReasonFailed:
		cause := cmp.Or(restoreErrorTexts[ref.ErrorCode], "The restore failed; see the log of pbm-agent on the host") + ". "
		if !ref.Dropped {
			return cause + "PBM had not begun to drop data. Restore again, or abandon this restore"
		}
		return cause + "The cluster is only partly restored. Restore this or another backup to repair it"
	case restoreReasonLost:
		text := "The restore stopped without an end"
		if ref.Dropped {
			text += " and the cluster is only partly restored"
		}
		if len(ref.Nodes) > 0 {
			return fmt.Sprintf("%s. The host of the restore cannot be reached or its pbm-agent could not be restarted (%s), so the restore may go on. "+
				"Resume once the host is back", text, pbmNamedHosts(ref.Nodes))
		}
		return text + ". Restore this or another backup to repair it"
	case restoreReasonRecordGone:
		return "PBM no longer has a record of the restore, as after a resync by hand, so PMM cannot tell how it ended. Treat the cluster as only " +
			"partly restored. Restore this or another backup to repair it"
	case restoreReasonCheckFailed:
		return "PBM finished, but the cluster does not match the backup: " + strings.Join(ref.Names, ", ")
	case restoreReasonUsersNotRestored:
		return "The data was restored, but PMM cannot log in to the cluster yet" + restoreUnansweredText(ref) + ". Resume to try again"
	}
	return restoreStepDetail(step, ref)
}

// restoreStepDetail is the text for a reason that means something else in each step, or empty for one of another step.
func restoreStepDetail(step string, ref pbmStepRef) string {
	switch step {
	case restoreStartStep:
		if pbmStalledProblems[ref.Reason] != "" {
			return "The restore was not started, and nothing was restored: " + pbmStalledText(ref.Reason, "abandon this restore, then ")
		}
		text := restoreNothingSentReasons[ref.Reason]
		if text != "" {
			return text + ", so the restore was not started; nothing was restored. " + restoreAgainAdvice(ref.Reason)
		}
	case restoreObserveStep:
		switch ref.Reason {
		case restoreReasonWaiting:
			return "PBM finished the restore, but another one waits that was sent outside PMM or whose record is gone, and it may still replace the data; " +
				"restart pbm-agent on every member to settle it, then resume"
		case pbmReasonPbmBusy:
			return "PBM finished the restore and is running another operation on the cluster; resume once it has ended"
		}
	case restoreGuardOnStep, restoreGuardOffStep:
		return restoreGuardDetail(step, ref)
	}
	text := restoreUnreadTexts[ref.Reason]
	if text != "" && (step == restoreObserveStep || step == restoreVerifyStep) {
		return "PBM finished the restore, but " + text + "; resume to go on"
	}
	return ""
}

// restoreTimeoutDetail says what a restore that ran out of time may still do.
func restoreTimeoutDetail(q *reform.Querier, operationID string) *string {
	restore, err := findRestore(q, operationID)
	if err != nil {
		return nil
	}
	switch {
	case restore.State == models.OmRestorePlanned:
		return new("the restore did not start in time; nothing was restored")
	case restore.State == models.OmRestoreDone:
		return new("the restore ended, but the work after it took too long; resume to go on")
	case restore.Settled():
		return new("the restore did not finish, and the work after it took too long; restore again, or abandon this restore")
	}
	return new("the restore did not end in time; PBM may still be restoring. Resume to watch it again")
}

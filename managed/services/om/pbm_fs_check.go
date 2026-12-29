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
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Host-step kinds of the shared-directory check a configure runs before it applies a filesystem storage.
const (
	pbmHostStepFsCheckWrite   = "pbm_fs_check_write"
	pbmHostStepFsCheckRead    = "pbm_fs_check_read"
	pbmHostStepFsCheckCleanup = "pbm_fs_check_cleanup"
)

// Reasons om_backup ends a shared-directory check step with.
const (
	pbmReasonAgentNotRunning         = "agent_not_running"
	pbmReasonAgentContextUnsupported = "agent_context_unsupported"
	pbmReasonStorageDirMissing       = "storage_dir_missing"
	pbmReasonStorageDirNotWritable   = "storage_dir_not_writable"
	pbmReasonStorageMarkerExists     = "storage_marker_exists"
	pbmReasonStorageNotShared        = "storage_not_shared"
	pbmReasonStorageNotReadable      = "storage_not_readable"
	pbmReasonStorageCheckFailed      = "storage_check_failed"
	pbmReasonStorageOwnerMismatch    = "storage_owner_mismatch"
	pbmReasonStorageCheckTimedOut    = "storage_check_timed_out"
)

// Reasons pmm-managed names for a shared-directory check.
const (
	pbmReasonStorageCheckMixed         = "storage_check_mixed"
	pbmReasonStorageMembersUnchecked   = "storage_members_unchecked"
	pbmReasonStorageDirectoryNotSealed = "storage_directory_not_sealed"
	pbmReasonStorageAgentUnmatched     = "storage_agent_unmatched"
)

// pbmFsCheckReasons are the codes a failed shared-directory check ends with that pmm-managed has a text for.
var pbmFsCheckReasons = []string{
	pbmReasonAgentNotRunning, pbmReasonAgentContextUnsupported, pbmReasonStorageDirMissing, pbmReasonStorageDirNotWritable,
	pbmReasonStorageMarkerExists, pbmReasonStorageNotShared, pbmReasonStorageNotReadable, pbmReasonStorageCheckFailed,
	pbmReasonStorageOwnerMismatch, pbmReasonStorageCheckTimedOut,
	pbmReasonStorageCheckMixed, pbmReasonStorageMembersUnchecked, pbmReasonStorageDirectoryNotSealed,
	pbmReasonStorageAgentUnmatched,
}

// Outcomes of one member's step in a shared-directory check.
const (
	pbmFsCheckOk     = "ok"
	pbmFsCheckFailed = "failed"
)

// pbmFsCheckRemoval names a check's last cleanups in their keys, which the writer's first cleanup must not share.
const pbmFsCheckRemoval = pbmHostStepFsCheckCleanup + "_last"

// pbmFsCheckResend names in their keys the cleanups a resume sends again for the attempt before it.
const pbmFsCheckResend = pbmHostStepFsCheckCleanup + "_again"

// pbmFsCheckResendLimit bounds all of those sends together, as a new attempt waits for them.
const pbmFsCheckResendLimit = 5 * time.Second

// pbmFsCheckRandomBytes is the size of a check's random id, and of its token.
const pbmFsCheckRandomBytes = 16

// pbmFsCheckRandomDraw is how many random bytes a check draws: its id's, then its token's.
const pbmFsCheckRandomDraw = 2 * pbmFsCheckRandomBytes

// pbmFsCheckTexts says what went wrong on the members a check failed on for a reason, and what to do.
var pbmFsCheckTexts = map[string]string{
	pbmReasonAgentNotRunning: "pbm-agent is not running as its service sets (the unit is not active and running, its main " +
		"process is not /usr/bin/pbm-agent or could not be read, or that process runs with other users, groups, umask or " +
		"capabilities than the unit and the account database give, as after a change without a restart), so the storage " +
		"directory could not be checked; starting or restarting pbm-agent on that member may fix it, then resume",
	pbmReasonAgentContextUnsupported: "pbm-agent's service sees another directory at the storage path than the host does, or " +
		"none (as PrivateTmp or a bind mount can make it), a link on the storage path could not be read or followed, its " +
		"unit sets what the check cannot reproduce (a dynamic user, its own user namespace, a root directory or image, " +
		"ambient capabilities, or for root fewer capabilities or secure bits), or the unit or its user could not be " +
		"looked up; use a storage path the host and the service see the same and whose links pbm-agent's user can " +
		"follow, remove that setting from the service, or make its user and groups resolve, then resume",
	pbmReasonStorageDirMissing: "pbm-agent's user does not find the storage directory (it is missing, is not a " +
		"directory, or a parent directory bars that user); create or mount it there, then resume",
	pbmReasonStorageDirNotWritable: "pbm-agent's user cannot create and remove a file in the storage directory (a " +
		"read-only mount, its mode or owner, or a full disk); let that user write there, then resume",
	pbmReasonStorageMarkerExists: "something already had the name of the check's file or directory in the storage " +
		"directory and was left in place; resume to check again under a new name",
	pbmReasonStorageCheckFailed: "the check could not run as pbm-agent's user, or pbm-agent restarted during it; resume to " +
		"check again",
	pbmReasonStorageCheckTimedOut: "the storage directory did not answer in time, as when the server of a network mount is " +
		"down or slow; make it answer there, then resume",
	pbmReasonNoOutcome: "the check ended without a result: pmm-agent may have stopped on that member, or its storage " +
		"directory did not answer; check that pmm-agent runs there and that the directory can be listed, then resume",
}

// pbmFsCheck is one attempt of a configure's shared-directory check: its id and token, the operation's deadline when
// it began, when the first step lost in a row of attempts was sent, whether a resume restarts it, and each step.
type pbmFsCheck struct {
	CheckID    string             `json:"check_id"`
	Token      string             `json:"token"`
	DeadlineAt *time.Time         `json:"deadline_at,omitempty"`
	LostSince  *time.Time         `json:"lost_since,omitempty"`
	Restart    bool               `json:"restart,omitempty"`
	Write      pbmFsCheckMember   `json:"write"`
	Reads      []pbmFsCheckMember `json:"reads,omitempty"`
	Cleanup    pbmFsCheckMember   `json:"cleanup"`
	Removals   []pbmFsCheckMember `json:"removals,omitempty"`
}

// pbmFsCheckMember is one member's step in a shared-directory check: the member's number in the check, its submission,
// the refusals of a pmm-agent not connected since the first of the window, how it ended and the numbers it named.
type pbmFsCheckMember struct {
	MemberIndex  int        `json:"member_index"`
	Number       int        `json:"number,omitempty"`
	SubmissionID string     `json:"submission_id,omitempty"`
	SentAt       *time.Time `json:"sent_at,omitempty"`
	RefusedAt    *time.Time `json:"refused_at,omitempty"`
	LastRefusal  *time.Time `json:"last_refusal,omitempty"`
	Outcome      string     `json:"outcome,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	Barred       []int      `json:"barred,omitempty"`
}

// lost reports whether om_backup accepted the step and it then ended without an outcome of its own.
func (m pbmFsCheckMember) lost() bool {
	return m.SubmissionID != "" && slices.Contains([]string{pbmReasonNoOutcome, pbmReasonStepLost}, m.Reason)
}

// pbmDirectoryNotSeenText is what went wrong when the writer does not see a directory another member made.
const pbmDirectoryNotSeenText = "a directory another member's pbm-agent user made in the storage directory did not appear, " +
	"though that member saw the file written here (a mount that caches directories for over 60 s, as acdirmax or actimeo " +
	"can set, can cause this); mount the storage directory with a shorter cache time, then resume"

// pbmDirectoryNotSealedText is the detail of a filesystem configure stored without the directory to check.
const pbmDirectoryNotSealedText = "this configure holds no storage directory to check, so it cannot apply a filesystem " +
	"storage; abandon it and configure PBM again"

// runFsCheckStep checks that the stepped members' backup agents share and can all write a filesystem storage's
// directory, repeating an attempt that failed only on lost steps for pbmRefusalWindow after the first was sent.
func (e *pbmStepExecutor) runFsCheckStep(
	ctx context.Context, stepID, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Configure == nil || params.Configure.StorageDirectory == "" {
		ref.Reason = pbmReasonStorageDirectoryNotSealed
		return pbmStepResult(StepResultFailed, ref)
	}
	unchecked := pbmUncheckedMembers(params)
	if len(unchecked) > 0 {
		ref.Reason, ref.Nodes = pbmReasonStorageMembersUnchecked, unchecked
		return pbmStepResult(StepResultFailed, ref)
	}
	if ref.Check == nil {
		e.resendFsCheckRemovals(ctx, idempotencyKey, epoch, params)
		err := e.startFsCheck(ctx, stepID, params, &ref, nil)
		if err != nil {
			return "", nil, err
		}
	}
	check := ref.Check
	if !sameInstant(check.DeadlineAt, e.op.DeadlineAt) {
		check.Restart = true
	}
	stop, now := check.Restart, time.Now().UTC()
	err := e.advanceFsCheck(ctx, idempotencyKey, epoch, params, check, stop, now)
	if err != nil {
		return "", nil, errors.Join(err, e.recordStepRef(e.db.Querier, stepID, ref))
	}
	if !check.ended(stop) {
		return pbmStepResult(StepResultTimedOut, ref)
	}
	if !check.Restart && len(check.failures()) == 0 {
		return pbmStepResult(StepResultOk, ref)
	}
	lostSince := check.lostSince()
	if check.Restart || (lostSince != nil && now.Sub(*lostSince) < pbmRefusalWindow) {
		err = e.startFsCheck(ctx, stepID, params, &ref, lostSince)
		if err != nil {
			return "", nil, err
		}
		return e.runFsCheckStep(ctx, stepID, idempotencyKey, epoch, params, ref)
	}
	check.nameDisconnected()
	ref.Reason = check.reason()
	return pbmStepResult(StepResultFailed, ref)
}

// resendFsCheckRemovals sends the cleanups that failed in the step's previous attempt once more, as after a storage
// outage a resume followed; it reads no outcome, and an error only leaves the files to a later check's sweep.
func (e *pbmStepExecutor) resendFsCheckRemovals(ctx context.Context, idempotencyKey string, epoch int64, params pbmParams) {
	l := e.l.WithField("operation_id", e.op.ID)
	previous, err := e.previousFsCheck()
	if err != nil {
		l.WithError(err).Warn("failed to read the previous storage check; its files may stay for a later check")
		return
	}
	if previous == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pbmFsCheckResendLimit)
	defer cancel()
	now := time.Now().UTC()
	for _, step := range previous.failedRemovals() {
		key := strings.Join([]string{idempotencyKey, previous.CheckID, pbmFsCheckResend}, "/")
		err = e.advanceFsCheckMember(ctx, previous.request(pbmHostStepFsCheckCleanup, params, &step, nil), key, epoch, params, &step, now)
		if err != nil {
			l.WithError(err).Warn("failed to send a previous storage check's cleanup again; its files may stay for a later check")
		}
	}
}

// previousFsCheck returns the check the step's newest attempt with a result recorded, or nil when none has one.
func (e *pbmStepExecutor) previousFsCheck() (*pbmFsCheck, error) {
	var result []byte
	err := e.db.QueryRow("SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 "+
		"AND result IS NOT NULL ORDER BY attempt DESC LIMIT 1", e.op.ID, pbmFsCheckStep).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the previous check: %w", err)
	}
	var ref pbmStepRef
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the previous check: %w", err)
	}
	return ref.Check, nil
}

// startFsCheck draws a new check attempt, which carries when the first step lost before it was sent, and records it on
// the step before anything of it is sent.
func (e *pbmStepExecutor) startFsCheck(ctx context.Context, stepID string, params pbmParams, ref *pbmStepRef, lostSince *time.Time) error {
	check, err := e.newFsCheck(ctx, params)
	if err != nil {
		return err
	}
	check.LostSince = lostSince
	ref.Check = check
	return e.recordStepRef(e.db.Querier, stepID, *ref)
}

// newFsCheck starts a check attempt with a fresh id and token, written from the member the apply would choose at its
// start and read from every other stepped member.
func (e *pbmStepExecutor) newFsCheck(ctx context.Context, params pbmParams) (*pbmFsCheck, error) {
	targets, _, err := e.applyTargets(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s %s: no member to check the storage directory from", e.op.Kind, e.op.ID)
	}
	random := make([]byte, pbmFsCheckRandomDraw)
	_, err = io.ReadFull(e.random, random)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read random bytes: %w", e.op.Kind, e.op.ID, err)
	}
	writer := targets[0]
	check := &pbmFsCheck{
		CheckID:    hex.EncodeToString(random[:pbmFsCheckRandomBytes]),
		Token:      hex.EncodeToString(random[pbmFsCheckRandomBytes:]),
		DeadlineAt: e.op.DeadlineAt,
		Write:      pbmFsCheckMember{MemberIndex: writer},
		Cleanup:    pbmFsCheckMember{MemberIndex: writer},
	}
	for i, member := range params.Members {
		if member.HostStep && i != writer {
			check.Reads = append(check.Reads, pbmFsCheckMember{MemberIndex: i, Number: len(check.Reads) + 1})
		}
	}
	return check, nil
}

// advanceFsCheck moves every member's check step on by one dispatch or read, whatever another's error: the reads once
// the write succeeded unless the check stops, the writer's cleanup once those ended, then the removals of what is left.
func (e *pbmStepExecutor) advanceFsCheck(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, check *pbmFsCheck, stop bool, now time.Time,
) error {
	var errs []error
	advance := func(stepKind, round string, peers []int, step *pbmFsCheckMember) {
		key := strings.Join([]string{idempotencyKey, check.CheckID, round}, "/")
		errs = append(errs, e.advanceFsCheckMember(ctx, check.request(stepKind, params, step, peers), key, epoch, params, step, now))
	}
	advance(pbmHostStepFsCheckWrite, pbmHostStepFsCheckWrite, nil, &check.Write)
	for i := range check.Reads {
		read := &check.Reads[i]
		if read.SubmissionID == "" && (check.Write.Outcome != pbmFsCheckOk || stop) {
			continue
		}
		advance(pbmHostStepFsCheckRead, pbmHostStepFsCheckRead, nil, read)
	}
	if check.Write.SubmissionID == "" || check.Write.Outcome == "" || !check.readsEnded(stop) {
		return errors.Join(errs...)
	}
	if check.Cleanup.Outcome == "" {
		advance(pbmHostStepFsCheckCleanup, pbmHostStepFsCheckCleanup, check.peers(), &check.Cleanup)
		check.markBarred()
	}
	if check.Cleanup.Outcome == "" || (!stop && len(check.failures()) == 0) {
		return errors.Join(errs...)
	}
	if check.Removals == nil {
		check.Removals = check.removals()
	}
	for i := range check.Removals {
		advance(pbmHostStepFsCheckCleanup, pbmFsCheckRemoval, nil, &check.Removals[i])
	}
	return errors.Join(errs...)
}

// advanceFsCheckMember sends one member's check step under a key of its own, or reads its outcome once sent, until it
// has ended; a refusal ends it, unless it is for a pmm-agent that is not connected and pbmRefusalWindow is not over.
func (e *pbmStepExecutor) advanceFsCheckMember(
	ctx context.Context, req extensionsPbmHostStepRequest, key string, epoch int64, params pbmParams,
	step *pbmFsCheckMember, now time.Time,
) error {
	if step.Outcome != "" {
		return nil
	}
	if step.SubmissionID != "" {
		obs, err := e.backup.observeHostStep(ctx, step.SubmissionID)
		if err != nil {
			return err
		}
		if obs.Status == hostStepObserveInFlight {
			return nil
		}
		step.Outcome = pbmFsCheckFailed
		if obs.Result != nil {
			step.Barred = obs.Result.Members
		}
		switch obs.Status {
		case hostStepObserveOk:
			step.Outcome = pbmFsCheckOk
		case hostStepObserveGone:
			step.Reason = cmp.Or(reasonCode(obs.Reason), pbmReasonStepLost)
		default:
			step.Reason = cmp.Or(reasonCode(obs.Reason), reasonCode(&obs.Status), pbmFsCheckFailed)
		}
		return nil
	}
	if step.MemberIndex < 0 || step.MemberIndex >= len(params.Members) {
		return fmt.Errorf("%s %s: no sealed member %d to check the storage directory on", e.op.Kind, e.op.ID, step.MemberIndex)
	}
	member := params.Members[step.MemberIndex]
	req.Params.OS = member.OS
	resp, err := e.sendHostStep(ctx, req, key+"/"+member.MemberID, epoch, member)
	conflict := status.Code(err) == codes.Aborted
	if err != nil && !conflict {
		return err
	}
	switch {
	case conflict || (resp.Refusal != nil && resp.Refusal.Reason == hostStepRefusalTargetUnavailable):
		if step.LastRefusal == nil || now.Sub(*step.LastRefusal) > pbmRefusalGap {
			step.RefusedAt = &now
		}
		step.LastRefusal = &now
		if now.Sub(*step.RefusedAt) >= pbmRefusalWindow {
			step.Outcome, step.Reason = pbmFsCheckFailed, hostStepRefusalTargetUnavailable
			if conflict {
				step.Reason = pbmReasonDispatchRefused
			}
		}
	case resp.Refusal != nil:
		step.Outcome = pbmFsCheckFailed
		step.Reason = cmp.Or(reasonCode(&resp.Refusal.Reason), reasonCode(&resp.Refusal.Kind), pbmFsCheckFailed)
	case resp.SubmissionID != nil:
		step.SubmissionID, step.SentAt = *resp.SubmissionID, &now
	}
	return nil
}

// pbmUncheckedMembers returns the hosts of the sealed members a shared-directory check cannot step on.
func pbmUncheckedMembers(params pbmParams) []string {
	var hosts []string
	for _, member := range params.Members {
		if !member.HostStep {
			hosts = append(hosts, member.Host)
		}
	}
	return hosts
}

// pbmMembersUncheckedText says that no step of the configure reaches the hosts, so their backup agents go unchecked.
func pbmMembersUncheckedText(hosts []string) string {
	return "no step of this configure reaches " + strings.Join(hosts, ", ") + ", so PMM cannot check that a backup " +
		"agent there sees the shared storage directory; abandon this operation, then stop the backup agent there or " +
		"remove that member from the replica set, and configure PBM again"
}

// pbmAgentsUnmatchedText says that PMM could not tell whether the backup agents on the hosts run on members it checks.
func pbmAgentsUnmatchedText(hosts []string) string {
	return "PMM could not match the backup agent on " + strings.Join(hosts, ", ") + " to a member it checks, as its " +
		"exporter metrics do not give every data-bearing member's name in the replica set; check that PMM's MongoDB " +
		"exporter reports from every data-bearing member, then resume"
}

// request is the check's step of the kind for one member; peers go only with the writer's first cleanup.
func (c *pbmFsCheck) request(stepKind string, params pbmParams, step *pbmFsCheckMember, peers []int) extensionsPbmHostStepRequest {
	return extensionsPbmHostStepRequest{StepKind: stepKind, Params: extensionsPbmHostStepParams{
		StoragePath: params.Configure.StorageDirectory, CheckID: c.CheckID, Token: c.Token, MemberNo: &step.Number, Peers: peers,
	}}
}

// readsEnded reports whether no read of the check is running or still to be sent.
func (c *pbmFsCheck) readsEnded(stop bool) bool {
	for _, read := range c.Reads {
		if read.Outcome == "" && (read.SubmissionID != "" || (c.Write.Outcome == pbmFsCheckOk && !stop)) {
			return false
		}
	}
	return true
}

// ended reports whether the check's write and every read sent have ended, and once the write was sent its cleanup and
// every removal too.
func (c *pbmFsCheck) ended(stop bool) bool {
	if c.Write.Outcome == "" || !c.readsEnded(stop) {
		return false
	}
	if c.Write.SubmissionID == "" {
		return true
	}
	return c.Cleanup.Outcome != "" && !slices.ContainsFunc(c.Removals, func(step pbmFsCheckMember) bool { return step.Outcome == "" })
}

// peers returns the numbers of the members whose read succeeded, whose directories the writer must be able to write in.
func (c *pbmFsCheck) peers() []int {
	var peers []int
	for _, read := range c.Reads {
		if read.Outcome == pbmFsCheckOk {
			peers = append(peers, read.Number)
		}
	}
	return peers
}

// markBarred fails the read of every member whose directory the writer's cleanup could not write in, or the cleanup
// itself when it names no member or one it was not given.
func (c *pbmFsCheck) markBarred() {
	if c.Cleanup.Outcome != pbmFsCheckFailed || c.Cleanup.Reason != pbmReasonStorageOwnerMismatch {
		return
	}
	peers := c.peers()
	if len(c.Cleanup.Barred) == 0 || slices.ContainsFunc(c.Cleanup.Barred, func(n int) bool { return !slices.Contains(peers, n) }) {
		c.Cleanup.Reason = pbmReasonInvalidResult
		return
	}
	for i := range c.Reads {
		if slices.Contains(c.Cleanup.Barred, c.Reads[i].Number) {
			c.Reads[i].Outcome, c.Reads[i].Reason = pbmFsCheckFailed, pbmReasonStorageOwnerMismatch
		}
	}
}

// removals returns a last cleanup for every member whose read was sent, and for the writer when its own cleanup was
// sent and failed.
func (c *pbmFsCheck) removals() []pbmFsCheckMember {
	var removals []pbmFsCheckMember
	for _, step := range append([]pbmFsCheckMember{c.Cleanup}, c.Reads...) {
		if step.SubmissionID != "" && (step.Number != c.Cleanup.Number || step.Outcome == pbmFsCheckFailed) {
			removals = append(removals, pbmFsCheckMember{MemberIndex: step.MemberIndex, Number: step.Number})
		}
	}
	return removals
}

// failedRemovals returns a fresh cleanup for every member whose last one failed or was refused.
func (c *pbmFsCheck) failedRemovals() []pbmFsCheckMember {
	last := c.Removals
	if c.Write.SubmissionID != "" && !slices.ContainsFunc(last, func(step pbmFsCheckMember) bool { return step.Number == c.Cleanup.Number }) {
		last = append([]pbmFsCheckMember{c.Cleanup}, last...)
	}
	var failed []pbmFsCheckMember
	for _, step := range last {
		if step.Outcome == pbmFsCheckFailed {
			failed = append(failed, pbmFsCheckMember{MemberIndex: step.MemberIndex, Number: step.Number})
		}
	}
	return failed
}

// cleanupFailed reports whether the writer's cleanup alone failed, after a write and reads that all succeeded.
func (c *pbmFsCheck) cleanupFailed() bool {
	return c.Cleanup.Outcome == pbmFsCheckFailed && c.Write.Outcome == pbmFsCheckOk && len(c.peers()) == len(c.Reads)
}

// failures returns the check's write and reads that failed, the write first, or its cleanup when only that failed.
func (c *pbmFsCheck) failures() []pbmFsCheckMember {
	if c.cleanupFailed() {
		return []pbmFsCheckMember{c.Cleanup}
	}
	var failed []pbmFsCheckMember
	for _, step := range append([]pbmFsCheckMember{c.Write}, c.Reads...) {
		if step.Outcome == pbmFsCheckFailed {
			failed = append(failed, step)
		}
	}
	return failed
}

// lostSince returns when the first lost step of this attempt, or of the lost ones before it, was sent; nil when a step
// failed otherwise or the attempt restarts.
func (c *pbmFsCheck) lostSince() *time.Time {
	if c.Restart {
		return nil
	}
	since := c.LostSince
	for _, step := range c.failures() {
		if !step.lost() || step.SentAt == nil {
			return nil
		}
		if since == nil || step.SentAt.Before(*since) {
			since = step.SentAt
		}
	}
	return since
}

// nameDisconnected gives a lost step the reason target_unavailable when its member's cleanup found no connected pmm-agent.
func (c *pbmFsCheck) nameDisconnected() {
	disconnected := make(map[int]bool)
	for _, step := range append([]pbmFsCheckMember{c.Cleanup}, c.Removals...) {
		if step.Reason == hostStepRefusalTargetUnavailable {
			disconnected[step.Number] = true
		}
	}
	name := func(step *pbmFsCheckMember) {
		if step.lost() && disconnected[step.Number] {
			step.Reason = hostStepRefusalTargetUnavailable
		}
	}
	name(&c.Write)
	name(&c.Cleanup)
	for i := range c.Reads {
		name(&c.Reads[i])
	}
}

// reason returns the code a failed check ends with: the reason its failed steps share, else storage_check_mixed.
func (c *pbmFsCheck) reason() string {
	failed := c.failures()
	if len(failed) == 0 {
		return ""
	}
	for _, step := range failed[1:] {
		if step.Reason != failed[0].Reason {
			return pbmReasonStorageCheckMixed
		}
	}
	return failed[0].Reason
}

// pbmFsCheckDetail names each member a shared-directory check failed on and what went wrong there, members that
// failed the same way together, the writer first.
func pbmFsCheckDetail(check pbmFsCheck, params pbmParams) string {
	writer := pbmFsCheckHost(params, check.Write.MemberIndex)
	var reasons []string
	hosts := make(map[string][]string)
	for _, step := range check.failures() {
		if !slices.Contains(reasons, step.Reason) {
			reasons = append(reasons, step.Reason)
		}
		hosts[step.Reason] = append(hosts[step.Reason], pbmFsCheckHost(params, step.MemberIndex))
	}
	parts := make([]string, 0, len(reasons)+1)
	for _, reason := range reasons {
		text := pbmFsCheckText(reason, writer)
		if reason == pbmReasonStorageNotShared && check.cleanupFailed() {
			text = pbmDirectoryNotSeenText
		}
		parts = append(parts, fmt.Sprintf("on %s, %s", strings.Join(hosts[reason], ", "), text))
	}
	if check.Write.Outcome == pbmFsCheckFailed && len(check.Reads) > 0 {
		parts = append(parts, "the other members were not checked")
	}
	return strings.Join(parts, "; ")
}

// pbmFsCheckText says what went wrong on the members a check failed on for the reason and what to do, naming the
// member that wrote the check's file where it matters.
func pbmFsCheckText(reason, writer string) string {
	switch reason {
	case pbmReasonStorageNotShared:
		return "the file written on " + writer + " did not appear in the storage directory, so those members do not seem " +
			"to share " + writer + "'s directory (a mount that caches directories for over 60 s, as acdirmax or actimeo can " +
			"set, can cause this too); mount the directory " + writer + " uses at that path on them, then resume"
	case pbmReasonStorageOwnerMismatch:
		return "the storage sees pbm-agent there and on " + writer + " as different users, so one cannot write in the " +
			"directories the other creates for backups; run pbm-agent with the same numeric user id on every member, or " +
			"have the storage server map all users to one, give the directories already in the storage to that user, then resume"
	case pbmReasonStorageNotReadable:
		return "pbm-agent's user sees the file written on " + writer + " but cannot read it, so the backup agents could " +
			"not read each other's backups; run pbm-agent with the same uid and gid on every member and a umask that " +
			"lets the others read its files, then resume"
	}
	text, ok := pbmFsCheckTexts[reason]
	if ok {
		return text
	}
	return cmp.Or(pbmReasonTexts[reason], "the check step failed or timed out") +
		", so the storage directory could not be checked there; resume to check again once that is fixed"
}

// pbmFsCheckHost returns the host of the sealed member at the index, or "a member" when there is none.
func pbmFsCheckHost(params pbmParams, index int) string {
	if index < 0 || index >= len(params.Members) {
		return "a member"
	}
	return params.Members[index].Host
}

// sameInstant reports whether two optional times are both unset or the same instant.
func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

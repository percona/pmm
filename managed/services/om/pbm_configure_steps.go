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

	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// Reasons a configure's apply step ends with: om_backup names the first three, pmm-managed the others.
const (
	pbmReasonPbmBusy         = "pbm_busy"
	pbmReasonConfigRefused   = "config_refused"
	pbmReasonMaskedValue     = "masked_value"
	pbmReasonSettingsChanged = "settings_changed"
)

// Reasons a configure's refresh step ends with when PBM does not settle on the configuration.
const (
	pbmReasonStorageUnreachable = "storage_unreachable"
	pbmReasonResyncNotFinished  = "resync_not_finished"
	pbmReasonConfigNotApplied   = "config_not_applied"
)

// pbmSettleDelay is how long after the apply the first scan waits, a little over PBM's 15 s storage check.
const pbmSettleDelay = 20 * time.Second

// pbmStorageCheckWait is how long an agent's storage error must last across reads before the configure fails on it.
const pbmStorageCheckWait = time.Minute

// pbmSettleWait bounds how long a configure's refresh step waits for PBM to settle on the configuration.
const pbmSettleWait = 10 * time.Minute

// pbmUnreachableNodes is how many hosts a text names.
const pbmUnreachableNodes = 5

// pbmStorageNotInitializedText is the storage_unreachable text when PBM reports its storage is not initialized.
const pbmStorageNotInitializedText = "PBM could not initialize the storage (the bucket may be missing or not writable); " +
	"fix the storage, then resume"

// pbmDirectoryNotInitializedText is pbmStorageNotInitializedText for filesystem storage.
const pbmDirectoryNotInitializedText = "PBM could not initialize the storage (the directory may be missing or not " +
	"writable); fix the storage, then resume"

// pbmRunningResync is the running operation type PBM reports while it reads the storage.
const pbmRunningResync = "resync"

// runApplyStep fills the configuration the operation sealed under the scope lock and applies it through one member,
// a secondary first, moving on while om_backup finds a member's pmm-agent not connected, until one accepts it.
func (e *pbmStepExecutor) runApplyStep(
	ctx context.Context, stepID, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Configure == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed configuration", e.op.Kind, e.op.ID)
	}
	scrub, err := e.scrubPassword(params)
	if err != nil {
		return "", nil, err
	}
	if ref.SubmissionID != "" {
		result, encoded, _, err := e.observe(ctx, ref, scrub)
		if err != nil {
			return "", nil, e.withoutKeys(ctx, params, err)
		}
		return result, encoded, nil
	}
	if len(ref.Targets) == 0 {
		ref.Targets, ref.Sealed, err = e.applyTargets(ctx, params)
		if err != nil {
			return "", nil, err
		}
	}
	if len(ref.Targets) == 0 {
		return "", nil, fmt.Errorf("%s %s: no member to apply the configuration through", e.op.Kind, e.op.ID)
	}
	ref.MemberIndex = ref.Targets[ref.Dispatch%len(ref.Targets)]
	document, keys, reason, err := e.fillApplyDocument(ctx, params)
	if err != nil {
		return "", nil, withoutSecrets(err, append(keys, scrub)...)
	}
	if reason != "" {
		ref.Reason = reason
		return pbmStepResult(StepResultFailed, ref)
	}
	if ref.Reason != pbmReasonDispatchRefused {
		// The time a step is tried again after conflicts runs on.
		ref.Reason = ""
	}
	ref.SendLost = ref.SendLost || ref.MayHaveReached
	member := params.Members[ref.MemberIndex]
	measured, err := e.measuredElevation(ctx, member.MemberID)
	if err != nil {
		return "", nil, err
	}
	// Only the stored reference counts this send, so a refusal of it keeps what is known of the sends before.
	sending := ref
	sending.MayHaveReached = true
	err = e.recordStepRef(e.db.Querier, stepID, sending)
	if err != nil {
		return "", nil, err
	}
	req := extensionsPbmHostStepRequest{
		StepKind: pbmHostStepConfigApply,
		Measured: measured,
		Params:   extensionsPbmHostStepParams{OS: member.OS, ConfigVersion: params.Configure.Desired.Version},
		Secret:   &document,
	}
	key := fmt.Sprintf("%s/%d", idempotencyKey, ref.Dispatch)
	kind, encoded, err := e.submit(ctx, req, key, epoch, member, ref, len(ref.Targets), append(keys, document, scrub)...)
	if err != nil {
		return "", nil, e.forgetUnsent(stepID, sending, ref, err)
	}
	return kind, encoded, nil
}

// forgetUnsent returns the error of a send, after storing the reference from before it when the send never left PMM and
// the step still holds what was stored for it, which it does not once another leader sent the step.
func (e *pbmStepExecutor) forgetUnsent(stepID string, sending, before pbmStepRef, err error) error {
	_, unsent := errors.AsType[*unsentError](err)
	if !unsent {
		return err
	}
	stored, encodeErr := json.Marshal(sending)
	encoded, beforeErr := json.Marshal(before)
	encodeErr = errors.Join(encodeErr, beforeErr)
	if encodeErr != nil {
		return errors.Join(err, fmt.Errorf("%s %s: failed to encode the step reference: %w", e.op.Kind, e.op.ID, encodeErr))
	}
	_, recordErr := e.db.Exec("UPDATE om_operation_steps SET result = $1 WHERE id = $2 AND result = $3", encoded, stepID, stored)
	if recordErr != nil {
		return errors.Join(err, fmt.Errorf("%s %s: failed to record the step reference: %w", e.op.Kind, e.op.ID, recordErr))
	}
	return err
}

// recordStepRef stores a step's reference on it before a dispatch is sent, so a dispatch whose outcome is lost is sent
// again with what it carried and still names the member it may have reached.
func (e *pbmStepExecutor) recordStepRef(q *reform.Querier, stepID string, ref pbmStepRef) error {
	encoded, err := json.Marshal(ref)
	if err != nil {
		return fmt.Errorf("%s %s: failed to encode the step reference: %w", e.op.Kind, e.op.ID, err)
	}
	_, err = q.Exec("UPDATE om_operation_steps SET result = $1 WHERE id = $2", encoded, stepID)
	if err != nil {
		return fmt.Errorf("%s %s: failed to record the step reference: %w", e.op.Kind, e.op.ID, err)
	}
	return nil
}

// applyTargets returns the indexes of the members the apply may run through, and whether they are sealed: the member
// an earlier attempt's dispatch may have reached, else each stepped member with the primary last.
func (e *pbmStepExecutor) applyTargets(ctx context.Context, params pbmParams) ([]int, bool, error) {
	sealed, err := e.sealedApplyMember()
	if err != nil {
		return nil, false, err
	}
	if sealed >= 0 && sealed < len(params.Members) {
		return []int{sealed}, true, nil
	}
	return e.stepTargets(ctx, params), false, nil
}

// stepTargets returns the indexes of the stepped members, the primary last.
func (e *pbmStepExecutor) stepTargets(ctx context.Context, params pbmParams) []int {
	primary := e.primaryIndex(ctx, params)
	targets := make([]int, 0, len(params.Members))
	for i, member := range params.Members {
		if member.HostStep && i != primary {
			targets = append(targets, i)
		}
	}
	if primary < len(params.Members) && params.Members[primary].HostStep {
		targets = append(targets, primary)
	}
	return targets
}

// sealedApplyMember returns the member the apply must stay on, which an earlier dispatch of the step was accepted for or
// lost its outcome on, or -1 when it may run through any.
func (e *pbmStepExecutor) sealedApplyMember() (int, error) {
	var result []byte
	err := e.db.QueryRow(
		"SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 AND (result->>'submission_id' <> '' "+
			"OR result->>'may_have_reached' = 'true') ORDER BY attempt LIMIT 1",
		e.op.ID, pbmConfigApplyStep).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return -1, nil
	}
	if err != nil {
		return -1, fmt.Errorf("%s %s: failed to read the apply step: %w", e.op.Kind, e.op.ID, err)
	}
	var ref pbmStepRef
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return -1, fmt.Errorf("%s %s: failed to read the apply step: %w", e.op.Kind, e.op.ID, err)
	}
	return ref.MemberIndex, nil
}

// fillApplyDocument renders and fills the configuration from one storage resolution under its scope's lock, returning
// the keys to scrub, or the reason to fail with when the settings give another configuration than the sealed one.
func (e *pbmStepExecutor) fillApplyDocument(ctx context.Context, params pbmParams) (string, []string, string, error) {
	var document, reason string
	var keys []string
	err := e.inTransaction(ctx, func(tx *reform.TX) error {
		rendered, res, err := pbmRenderProposed(tx.Querier, e.settings, params, nil, withScopeLock)
		if refusal, refused := errors.AsType[*pbmRefusalError](err); refused {
			reason = pbmReasonSettingsChanged
			if refusal.reason == backupTypedKeysClosed || refusal.reason == pbmReasonLocationShared {
				reason = refusal.reason
			}
			return nil
		}
		if err != nil {
			return err
		}
		version, err := rendered.version()
		if err != nil {
			return err
		}
		if version != params.Configure.Desired.Version {
			reason = pbmReasonSettingsChanged
			return nil
		}
		document, err = fillPbmConfigDocument(rendered, func(secretID string) (backupStorageCredentials, error) {
			creds, err := readBackupStorageCredentials(tx.Querier, e.settings, res.credentialsTarget, secretID)
			values := creds.keyValues()
			keys = append(keys, values.accessKeyID, values.secretAccessKey)
			return creds, err
		})
		switch {
		case errors.Is(err, errStoredKeysClosed):
			reason = backupTypedKeysClosed
			return nil
		case errors.Is(err, errMaskedValue):
			reason = pbmReasonMaskedValue
			return nil
		}
		return err
	})
	if err != nil || reason != "" {
		return "", keys, reason, err
	}
	return document, keys, "", nil
}

// withoutKeys scrubs the sealed configuration's storage keys from an error, or drops its text when they cannot be read.
func (e *pbmStepExecutor) withoutKeys(ctx context.Context, params pbmParams, err error) error {
	var keys []string
	readErr := e.inTransaction(ctx, func(tx *reform.TX) error {
		res, err := resolveBackupStorage(tx.Querier, e.settings, params.ClusterID, withoutScopeLock)
		if err != nil {
			return err
		}
		for _, secretID := range params.Configure.Desired.SecretIDs {
			creds, err := readBackupStorageCredentials(tx.Querier, e.settings, res.credentialsTarget, secretID)
			if err != nil {
				return err
			}
			values := creds.keyValues()
			keys = append(keys, values.accessKeyID, values.secretAccessKey)
		}
		return nil
	})
	if readErr != nil {
		return status.Errorf(status.Code(err), "%s %s: the apply step could not be observed", e.op.Kind, e.op.ID)
	}
	return withoutSecrets(err, keys...)
}

// pbmStorageUnreachable names the nodes whose backup agents cannot reach the storage.
func pbmStorageUnreachable(nodes []string) string {
	if len(nodes) == 0 {
		return "the backup agents cannot reach the storage"
	}
	return fmt.Sprintf("the backup agents on %s cannot reach the storage", pbmNamedHosts(nodes))
}

// pbmNamedHosts lists at most pbmUnreachableNodes hosts and counts the rest.
func pbmNamedHosts(hosts []string) string {
	named := strings.Join(hosts[:min(len(hosts), pbmUnreachableNodes)], ", ")
	if len(hosts) > pbmUnreachableNodes {
		named = fmt.Sprintf("%s and %d more", named, len(hosts)-pbmUnreachableNodes)
	}
	return named
}

// applyFinished returns the host of the member the apply step ran through and when it succeeded, or zero values
// when it has not.
func (e *pbmStepExecutor) applyFinished(params pbmParams) (string, time.Time, error) {
	var result []byte
	var finishedAt *time.Time
	err := e.db.QueryRow(
		"SELECT result, finished_at FROM om_operation_steps WHERE operation_id = $1 AND step = $2 AND status = $3 "+
			"ORDER BY attempt DESC LIMIT 1",
		e.op.ID, pbmConfigApplyStep, models.OmStepSucceeded).Scan(&result, &finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%s %s: failed to read the apply step: %w", e.op.Kind, e.op.ID, err)
	}
	var applied time.Time
	if finishedAt != nil {
		applied = *finishedAt
	}
	var ref pbmStepRef
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%s %s: failed to read the apply step: %w", e.op.Kind, e.op.ID, err)
	}
	if ref.MemberIndex < 0 || ref.MemberIndex >= len(params.Members) {
		return "", applied, nil
	}
	return params.Members[ref.MemberIndex].Host, applied, nil
}

// pbmConfigureReading is what a configure's refresh scan read: the cluster through the reader, nil unless collected
// since the scan started, whether the reader's member was read, and the stepped members the scan did not read.
type pbmConfigureReading struct {
	cluster    map[string]any
	readerRead bool
	unread     []string
	ended      bool
}

// pbmSettlement is what a configure's refresh scan says of the configuration PMM applied.
type pbmSettlement struct {
	settled              bool
	mismatch             bool
	resync               bool
	storageNodes         []string
	storageError         bool
	notInitialized       bool
	initializationUnread bool
	unread               []string
}

// pbmConfigureSettled is the one rule a configure's refresh succeeds by: a fresh cluster read shows PBM settled on the
// configuration and the reader's member was read; a member the ended scan did not read is named, not waited for.
func pbmConfigureSettled(reading pbmConfigureReading, applied models.AcceptedBackupConfig) pbmSettlement {
	if reading.cluster == nil {
		return pbmSettlement{}
	}
	out := pbmSettled(reading.cluster, applied)
	out.settled = out.settled && reading.readerRead && (len(reading.unread) == 0 || reading.ended)
	if out.settled {
		out.unread = reading.unread
	}
	return out
}

// pbmIsArbiter reports whether a role PBM's status gives an agent is an arbiter's, which PBM always shows as not ok.
func pbmIsArbiter(role string) bool {
	return role == "A"
}

// pbmSettled judges a cluster read against the applied configuration: PBM read it, runs no resync, every agent but an
// arbiter's is ok with no storage error, its storage is initialized, and its configuration reduces to the one applied.
func pbmSettled(facts map[string]any, applied models.AcceptedBackupConfig) pbmSettlement {
	if factString(facts, factPbmClusterState) != pbmStateRead {
		return pbmSettlement{}
	}
	reduced, ok := facts[factPbmClusterConfig].(map[string]any)
	if !ok {
		return pbmSettlement{}
	}
	observed, err := pbmObservedDigest(pbmConfigCatalogue(applied), reduced)
	if err != nil || observed != applied.Observable {
		return pbmSettlement{mismatch: true}
	}
	if running, ok := facts[factPbmClusterRunning].(map[string]any); ok && factString(running, "type") == pbmRunningResync {
		return pbmSettlement{resync: true}
	}
	var out pbmSettlement
	healthy, counted := true, false
	for _, agent := range pbmAgents(facts) {
		if pbmIsArbiter(agent.Role) {
			continue
		}
		counted = true
		if agent.StorageError {
			out.storageError = true
			if node := agentNode(agent.Host); node != "" {
				out.storageNodes = append(out.storageNodes, node)
			}
		}
		healthy = healthy && agent.Ok && !agent.StorageError
	}
	notInitialized, reported := facts[factPbmClusterStorageNotInitialized]
	out.initializationUnread = reported && notInitialized == nil
	if factBool(facts, factPbmClusterStorageNotInitialized) {
		out.storageError, out.notInitialized = true, true
	}
	out.settled = healthy && !out.notInitialized && !out.initializationUnread && counted
	return out
}

// settle decides a configure's refresh once its scan ended or the wait is over: it succeeds by pbmConfigureSettled, fails
// on a mismatch or a storage error lasting pbmStorageCheckWait, and otherwise scans again.
func (e *pbmStepExecutor) settle(
	ctx context.Context, params pbmParams, ref pbmStepRef, ended, waited bool, now time.Time,
) (StepResultKind, []byte, error) {
	reading, err := e.configureReading(ctx, params, ref.Reader, *ref.ScanStartedAt)
	if err != nil {
		return e.refreshPending(ref, waited, err)
	}
	reading.ended = ended
	why := pbmConfigureSettled(reading, params.Configure.Desired)
	switch {
	case why.settled:
		ref.Unread = pbmHostsOf(params, why.unread)
		return pbmStepResult(StepResultOk, ref)
	case why.mismatch:
		ref.Reason = pbmReasonConfigNotApplied
		return pbmStepResult(StepResultFailed, ref)
	case why.storageError:
		if ref.StorageErrorAt == nil {
			ref.StorageErrorAt = &now
		}
		since := slices.MaxFunc([]time.Time{*ref.StorageErrorAt, *ref.AppliedAt, *ref.RequestedAt}, time.Time.Compare)
		if now.Sub(since) >= pbmStorageCheckWait {
			ref.Reason, ref.Nodes, ref.NotInitialized = pbmReasonStorageUnreachable, why.storageNodes, why.notInitialized
			return pbmStepResult(StepResultFailed, ref)
		}
	case reading.cluster != nil && !why.resync && !why.initializationUnread:
		ref.StorageErrorAt = nil
	}
	ref.Resync = why.resync
	if waited {
		return e.refreshFailed(ref, errors.New("PBM has not settled on the configuration"))
	}
	if ended && (ref.ScanRequestedAt == nil || now.Sub(*ref.ScanRequestedAt) >= checkScanFloor) {
		ref.Dispatch++
		ref.RunID, ref.ScanStartedAt, ref.ScanRequestedAt = "", nil, nil
	}
	return pbmStepResult(StepResultTimedOut, ref)
}

// configureReading reads what a configure's refresh scan collected since it started: the cluster through the reader
// and each stepped member, noting the reader's member when it was read and every other member that was not.
func (e *pbmStepExecutor) configureReading(
	ctx context.Context, params pbmParams, reader string, since time.Time,
) (pbmConfigureReading, error) {
	var reading pbmConfigureReading
	cluster, collectedAt, err := e.reader.Observation(ctx, subjectKindCluster, params.ClusterID, scanProfileManaged)
	if err != nil {
		return reading, err
	}
	if len(cluster) > 0 && !collectedAt.Before(since) {
		reading.cluster = cluster
	}
	for _, member := range params.Members {
		if !member.HostStep {
			continue
		}
		fresh, err := e.collectedSince(ctx, []CheckSubject{{Kind: subjectKindMember, Key: member.MemberID}}, since)
		if err != nil {
			return reading, err
		}
		switch {
		case !fresh:
			reading.unread = append(reading.unread, member.MemberID)
		case member.Host == reader:
			reading.readerRead = true
		}
	}
	return reading, nil
}

// pbmHostsOf returns the hosts of the sealed members with the given ids, in plan order.
func pbmHostsOf(params pbmParams, memberIDs []string) []string {
	var hosts []string
	for _, member := range params.Members {
		if slices.Contains(memberIDs, member.MemberID) {
			hosts = append(hosts, member.Host)
		}
	}
	return hosts
}

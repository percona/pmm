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
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// Intervals between two reads of a running backup, by how long PMM has watched it.
const (
	backupReadSoon   = 15 * time.Second
	backupReadLater  = time.Minute
	backupReadSeldom = 5 * time.Minute

	backupSoonFor  = 2 * time.Minute
	backupLaterFor = 30 * time.Minute
)

// backupMaxFailedReads is how many reads of PBM in a row may fail before the step does.
const backupMaxFailedReads = 5

// backupWatchPatience is how long the reads of a running backup must have failed before the watch of it does.
const backupWatchPatience = 10 * time.Minute

// A backup counts as stalled, and a delete as over, once this many status reads in a row, over this long, showed it so.
const (
	backupStalledReads = 3
	backupStalledFor   = 5 * time.Minute
)

// backupNamedLimit is how many backups a step's reference names at most.
const backupNamedLimit = 5

// backupListedLimit is how many of the newest backups the preflight keeps the names of.
const backupListedLimit = 100

// backupMissingGrace is how long PBM may not know a backup it just started, a little under twice its own 33 s wait.
const backupMissingGrace = time.Minute

// backupStartTimeout is the time om_backup gives the start step on the host.
const backupStartTimeout = 2 * time.Minute

// backupClockSkew is how far the clock of the host that names a backup may be from PMM's.
const backupClockSkew = 2 * time.Minute

// Reasons a backup step ends with, some named by om_backup and some by pmm-managed from what the step read.
const (
	pbmReasonNotConfigured         = "not_configured"
	pbmReasonStorageError          = "storage_error"
	pbmReasonStorageNotInitialized = "storage_not_initialized"
	pbmReasonPbmUnread             = "pbm_unread"
	backupReasonRefused            = "backup_refused"
	backupReasonNotStarted         = "backup_not_started"
	backupReasonStartAmbiguous     = "start_ambiguous"
	backupReasonFailed             = "backup_failed"
	backupReasonCancelled          = "backup_cancelled"
	backupReasonMissing            = "backup_missing"
	backupReasonManifestUnreadable = "manifest_unreadable"
	backupReasonNamespacesMissing  = "namespaces_missing"
	backupReasonStalled            = "backup_stalled"
)

// Codes of why PBM's status shows a backup in error.
const (
	backupErrorStalled      = "stalled"
	backupErrorIncompatible = "incompatible"
)

// backupNotStartedReasons are the reasons a start fails with when PBM started no backup for it.
var backupNotStartedReasons = []string{
	pbmReasonPbmBusy, backupReasonRefused, pbmReasonNotConfigured, "no_connection", "no_tmpfs",
}

// backupFinalReasons are the reasons a read fails with that reading again does not change, or not before the deadline.
var backupFinalReasons = []string{
	pbmReasonNotConfigured, backupReasonMissing, backupReasonManifestUnreadable, restoreReasonInventoryTimedOut, writeBlockReasonUnavailable,
	pbmReasonKeysLeft,
}

// backupReasonTexts is pmm-managed's text for each reason, by the backup step that ends with it.
var backupReasonTexts = map[string]map[string]string{
	backupPreflightStep: {
		pbmReasonPbmBusy: "PBM was running another operation on the cluster, so the backup did not start; resume once it has ended",
		pbmReasonStorageNotInitialized: "PBM has not initialized the storage; check that the bucket exists, then apply the " +
			"backup settings again",
	},
	backupStartStep: {
		pbmReasonPbmBusy:       "PBM started another operation first, so the backup did not start; resume once it has ended",
		backupReasonRefused:    "PBM refused to start the backup",
		backupReasonNotStarted: "PBM shows no backup that this operation started",
	},
	backupObserveStep: {
		backupReasonFailed:    "PBM reports that the backup failed",
		backupReasonCancelled: "the backup was cancelled outside PMM",
		backupReasonStalled:   "PBM reports that the backup stopped making progress",
		pbmReasonPbmUnread:    "PBM's answer could not be read",
	},
	backupManifestStep: {
		backupReasonManifestUnreadable: "the backup finished, but its namespaces and indexes could not be read",
	},
	restorePreflightStep: {
		pbmReasonPbmUnread: "PBM's answer could not be read; check pbm-agent on the members, then try again",
	},
	restoreInventoryStep: {
		restoreReasonInventoryUnreadable: "PMM could not reach the primary, log in to it or read all of it; check that the primary " +
			"answers, then try again",
		restoreReasonInventoryTimedOut: "reading what the primary has took too long, as on one under load; try again later",
	},
	pbmRecordsCheckStep: {
		pbmReasonPbmBusy:          "PBM is running an operation on the cluster, so nothing was removed; resume once it has ended",
		pbmReasonExtensionsTooOld: extensionsTooOldText + ". Nothing was removed",
	},
	pbmRecordsCleanStep: {
		pbmReasonPbmBusy: "a backup agent still works on the cluster, so the keys in PBM's records were not removed; stop every " +
			"pbm-agent that PMM did not install, then resume",
		pbmReasonKeysLeft: "PBM's records in the cluster's database still hold storage or encryption keys; resume to remove them",
	},
	allowWritesStep: {
		writeBlockReasonFailed: "MongoDB did not lift the write block; try again, or run " + writeBlockByHand + " on the primary as a " +
			"user with the root role",
		writeBlockReasonUnavailable: "neither the backup agent's user nor PMM's automation user may lift the write block; run " +
			writeBlockByHand + " on the primary as a user with the root role",
		pbmReasonLoginFailed:       "PMM could not log in to the cluster; run " + writeBlockByHand + " on the primary as a user with the root role",
		pbmReasonClusterUnreadable: "PMM could not reach the primary; check that it answers, then try again",
		restoreFindingNoPrimary:    "the replica set has no primary; check the members, then try again",
	},
	backupDeleteCheckStep: {
		pbmReasonPbmBusy:             "PBM was running another operation on the cluster, so the backup was not deleted; resume once it has ended",
		backupReasonNotDeletableType: "PBM lists the backup as another type than PMM deletes",
		backupReasonNewerGone:        "PBM no longer lists a newer good backup for which the policy lets this one go, so PMM kept it",
	},
	backupDeleteStep: {
		pbmReasonPbmBusy:          "PBM was running another operation on the cluster and did not delete the backup",
		backupReasonStillRunning:  "the backup is still running",
		backupReasonPitrBase:      "PBM keeps this backup as the base of point-in-time recovery",
		backupReasonDeleteRefused: "PBM refused to delete the backup",
		backupReasonRecordChanged: "the backup or the member to delete it through is no longer this cluster's",
		backupReasonKept:          "the backup policy keeps the backup now, so PMM did not delete it",
		pbmReasonLocationShared: "PMM cannot tell which cluster the backup belongs to, as the storage path overlaps a path of " +
			"another cluster; delete it with the pbm CLI if it is this cluster's",
	},
	backupDeleteVerifyStep: {
		backupReasonNotDeleted: "PBM still lists the backup; the delete may not have reached PBM or may not have finished. Resume to " +
			"check the backup and send the delete again",
		backupReasonDeleteRunning: "PBM no longer lists the backup but is still running a delete, so PMM has not recorded the backup " +
			"as deleted; resume once that delete has ended, or abandon the operation; the next scan then shows the backup as missing",
		backupReasonRecordChanged: "the backup or every member to read PBM through is no longer this cluster's, so PMM cannot tell " +
			"whether PBM deleted it; abandon the operation, and the next scan shows whether PBM still lists the backup",
	},
}

// backupStatusWord matches a status as PBM words it.
var backupStatusWord = regexp.MustCompile(`^[A-Za-z]{1,20}$`)

// backupPbmDone is PBM's status of a finished backup whose files it found.
const backupPbmDone = "done"

// backupStatusUnknown stands for a status PBM has not given or words in another form.
const backupStatusUnknown = "unknown"

// backupStepResult is what a backup step read, tagged by the step's kind; no field names the storage location.
type backupStepResult struct {
	Kind                  string           `json:"kind,omitempty"`
	StorageNotInitialized *bool            `json:"storage_not_initialized,omitempty"`
	Running               *backupRunning   `json:"running,omitempty"`
	Snapshots             []backupSnapshot `json:"snapshots,omitempty"`

	Name           string          `json:"name,omitempty"`
	Status         string          `json:"status,omitempty"`
	PbmStatus      string          `json:"pbm_status,omitempty"`
	Size           *int64          `json:"size,omitempty"`
	Start          *int64          `json:"start,omitempty"`
	Finish         *int64          `json:"finish,omitempty"`
	LastWrite      *int64          `json:"last_write,omitempty"`
	MongodbVersion string          `json:"mongodb_version,omitempty"`
	FCV            string          `json:"fcv,omitempty"`
	PbmVersion     string          `json:"pbm_version,omitempty"`
	Selective      *bool           `json:"selective,omitempty"`
	Replsets       []backupReplset `json:"replsets,omitempty"`

	NamespacesSource  models.OmBackupNamespacesSource `json:"namespaces_source,omitempty"`
	Namespaces        []backupNamespace               `json:"namespaces,omitempty"`
	NamespaceCount    int32                           `json:"namespace_count,omitempty"`
	IndexCount        int32                           `json:"index_count,omitempty"`
	MissingNamespaces []string                        `json:"missing_namespaces,omitempty"`
	// StructureChangesAfter and AccountChangesAfter are nil when the step could not count the changes after the backup.
	StructureChangesAfter *int32 `json:"structure_changes_after,omitempty"`
	AccountChangesAfter   *int32 `json:"account_changes_after,omitempty"`
	// The namespaces that came, went or may have done either while the backup ran; nil when the step could not tell.
	NamespacesCreated   *[]string `json:"namespaces_created,omitempty"`
	NamespacesRemoved   *[]string `json:"namespaces_removed,omitempty"`
	NamespacesUnsettled *[]string `json:"namespaces_unsettled,omitempty"`
	// The namespaces of which the backup may lack data and those that can stop a restore halfway; nil when not known.
	NamespacesAtRisk *[]string `json:"namespaces_at_risk,omitempty"`
	RestoreMayStop   *[]string `json:"restore_may_stop,omitempty"`
	Warnings         []string  `json:"warnings,omitempty"`
	Truncated        bool      `json:"truncated,omitempty"`
	// Users and Roles are the names of all users and roles the cluster had, or nil when they were not recorded.
	Users *[]string `json:"users,omitempty"`
	Roles *[]string `json:"roles,omitempty"`
}

// backupRunning is the operation PBM names as running; Stalled says that its agents gave no sign of life for a while.
type backupRunning struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Stalled bool   `json:"stalled,omitempty"`
}

// backupSnapshot is one backup PBM lists, whether it holds some namespaces only, when that is known, and why PBM shows
// it in error.
type backupSnapshot struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Status    string `json:"status,omitempty"`
	Selective *bool  `json:"selective,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

// backupReplset is one replica set's part of a backup and the node that dumped it.
type backupReplset struct {
	Name string `json:"name"`
	Node string `json:"node"`
}

// backupNamespace is one namespace a backup holds, with facts of its options and indexes but no validator, view pipeline
// or filter.
type backupNamespace struct {
	Namespace string         `json:"ns"`
	Type      string         `json:"type"`
	Options   *backupOptions `json:"options,omitempty"`
	Indexes   []backupIndex  `json:"indexes"`
}

// backupOptions is what is recorded of the options a collection was created with.
type backupOptions struct {
	Timeseries         *backupTimeseries `json:"timeseries,omitempty"`
	ExpireAfterSeconds *int64            `json:"expire_after_seconds,omitempty"`
	Capped             bool              `json:"capped"`
	Clustered          bool              `json:"clustered"`
	HasValidator       bool              `json:"has_validator"`
	HasCollation       bool              `json:"has_collation"`
	// OtherOptions names the options that are set and not described whole; nil when that was not recorded.
	OtherOptions *[]string `json:"other_options"`
}

// backupTimeseries is a time series collection's buckets.
type backupTimeseries struct {
	TimeField             string `json:"time_field"`
	MetaField             string `json:"meta_field,omitempty"`
	Granularity           string `json:"granularity,omitempty"`
	BucketMaxSpanSeconds  *int64 `json:"bucket_max_span_seconds,omitempty"`
	BucketRoundingSeconds *int64 `json:"bucket_rounding_seconds,omitempty"`
}

// backupIndex is one index the cluster had on a namespace.
type backupIndex struct {
	Name                string             `json:"name"`
	Key                 []backupIndexField `json:"key"`
	Unique              bool               `json:"unique"`
	Sparse              bool               `json:"sparse"`
	Hidden              bool               `json:"hidden"`
	Partial             bool               `json:"partial"`
	PartialFilterFields []string           `json:"partial_filter_fields,omitempty"`
	ExpireAfterSeconds  *int64             `json:"expire_after_seconds,omitempty"`
	HasCollation        bool               `json:"has_collation"`
	// OtherOptions names the options that are set and not described whole; nil when that was not recorded.
	OtherOptions *[]string `json:"other_options"`
	// Collation is what the host step sent, which is not recorded.
	Collation any `json:"collation,omitempty"`
}

// backupIndexField is one field of an index's key, listed in the key's order.
type backupIndexField struct {
	Field string `json:"field"`
	Order any    `json:"order"`
}

// backupSendRef tracks a step that may have reached PBM: when it was first sent and how often, when its outcome was
// lost and with what reason, and whether an earlier attempt of the step left it unresolved.
type backupSendRef struct {
	SentAt  time.Time  `json:"sent_at"`
	Sends   int        `json:"sends"`
	LostAt  *time.Time `json:"lost_at,omitempty"`
	Reason  string     `json:"reason,omitempty"`
	Earlier bool       `json:"earlier,omitempty"`
	// Name is the backup PBM named for the start without confirming it.
	Name string `json:"name,omitempty"`
	// From and Until are when the host ran the command, by the clock that names the backup; unset when that is unknown.
	From  *time.Time `json:"from,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	// Adopted says that the backup was found in PBM's list, as the start did not confirm it.
	Adopted bool `json:"adopted,omitempty"`
}

// backupReadInterval returns how long to wait between reads of a backup watched for age.
func backupReadInterval(age time.Duration) time.Duration {
	switch {
	case age < backupSoonFor:
		return backupReadSoon
	case age < backupLaterFor:
		return backupReadLater
	default:
		return backupReadSeldom
	}
}

// readBackup sends a read step to a member, a secondary first, and returns what it found once it ended; without a
// result the returned kind is the step's, pending while the read runs, waits its interval or is to be tried again.
func (e *pbmStepExecutor) readBackup(
	ctx context.Context, key string, epoch int64, params pbmParams, ref *pbmStepRef, req extensionsPbmHostStepRequest,
	interval, patience time.Duration,
) (StepResultKind, *pbmHostStepResult, error) {
	now := time.Now().UTC()
	if ref.SubmissionID == "" {
		switch {
		case ref.FailedReads >= backupMaxFailedReads:
			interval = backupReadLater
		case ref.FailedReads > 0:
			interval = backupReadSoon
		}
		if (ref.ReadAt != nil && now.Sub(*ref.ReadAt) < interval) || now.Before(ref.refusedUntil()) {
			return StepResultTimedOut, nil, nil
		}
		number := ref.Dispatch
		kind, err := e.submitBackupStep(ctx, key, epoch, params, ref, req)
		if err != nil || ref.SubmissionID != "" {
			return kind, nil, err
		}
		if ref.Reason == pbmReasonDispatchRefused {
			// The key may be that of another step for ever; these steps may run twice, so the next try has its own.
			ref.failedFor(req, pbmReasonDispatchRefused)
			return failedRead(ref, StepResultFailed, patience, now), nil, nil
		}
		if kind != StepResultTimedOut && patience > 0 && ref.Reason != pbmReasonNoAgentConnected {
			return failedRead(ref, kind, patience, now), nil, nil
		}
		// PMM Extensions keep the key of a step they refused, and the next one may be another step.
		ref.Dispatch = number + 1
		if ref.Reason == pbmReasonNoAgentConnected && now.Sub(*ref.RefusedAt) < patience {
			kind = StepResultTimedOut
		}
		return kind, nil, nil
	}
	secret, err := e.scrubPassword(params)
	if err != nil {
		return "", nil, err
	}
	secrets := []string{secret}
	if req.Secret != nil {
		secrets = append(secrets, *req.Secret)
	}
	kind, reason, result, err := e.observeSubmission(ctx, ref.SubmissionID, secrets...)
	if err != nil || kind == StepResultTimedOut {
		return kind, nil, err
	}
	ref.SubmissionID = ""
	if kind == StepResultOk && !backupResultFits(result, req.StepKind) {
		kind, reason = StepResultFailed, pbmReasonInvalidResult
		if req.StepKind == pbmHostStepInventory {
			reason = restoreReasonInventoryUnreadable
		}
	}
	if kind == StepResultOk {
		ref.Dispatch++
		ref.ReadAt, ref.FailedReads, ref.FailingSince, ref.Blocked, ref.Reason = &now, 0, nil, nil, ""
		err = e.leaveOutOwn(result, params.ClusterID, ref)
		return kind, result, err
	}
	ref.failedFor(req, reason)
	return failedRead(ref, kind, patience, now), nil, nil
}

// refusedUntil returns when a read is tried again after no member had a connected pmm-agent, as PMM Extensions store every try: after
// backupReadSoon, but not after the end of pbmRefusalWindow.
func (ref *pbmStepRef) refusedUntil() time.Time {
	away := ref.Reason == hostStepRefusalTargetUnavailable || ref.Reason == pbmReasonNoAgentConnected
	if !away || ref.LastRefusal == nil || ref.RefusedAt == nil || ref.Refused%max(1, len(ref.Targets)) != 0 {
		return time.Time{}
	}
	until, ends := ref.LastRefusal.Add(backupReadSoon), ref.RefusedAt.Add(pbmRefusalWindow)
	if ref.LastRefusal.Before(ends) && ends.Before(until) {
		return ends
	}
	return until
}

// failedFor keeps why a step ended without its result, and that a switch of the write block may have worked all the same.
func (ref *pbmStepRef) failedFor(req extensionsPbmHostStepRequest, reason string) {
	ref.Reason = reason
	if req.Params.Action == writeBlockOn && !slices.Contains(writeBlockUntouchedReasons, reason) {
		ref.MayBlock = true
	}
}

// failedRead counts a failed read, moves on to the next member and returns how the step stands: with patience it fails
// once the reads failed for that long and is blocked once every member is, without it on the fifth in a row.
func failedRead(ref *pbmStepRef, kind StepResultKind, patience time.Duration, now time.Time) StepResultKind {
	if kind == StepResultBlocked && len(ref.Targets) > 0 {
		member := ref.Targets[ref.Dispatch%len(ref.Targets)]
		if !slices.Contains(ref.Blocked, member) {
			ref.Blocked = append(ref.Blocked, member)
		}
	}
	ref.ReadAt = &now
	ref.Dispatch++
	ref.FailedReads++
	if ref.FailingSince == nil {
		ref.FailingSince = &now
	}
	if patience == 0 {
		final := slices.Contains(backupFinalReasons, ref.Reason) || (ref.Reason == restoreFindingNoPrimary && lacksPrimary(ref))
		if kind == StepResultBlocked || final {
			return kind
		}
		if ref.FailedReads >= backupMaxFailedReads {
			if len(ref.NoPrimary) > 0 {
				ref.Reason = restoreFindingNoPrimary
			}
			return kind
		}
		return StepResultTimedOut
	}
	switch {
	case ref.Reason == backupReasonMissing:
		return StepResultFailed
	case kind == StepResultBlocked && len(ref.Blocked) >= len(ref.Targets):
		return kind
	case ref.FailedReads >= max(backupMaxFailedReads, len(ref.Targets)) && now.Sub(*ref.FailingSince) >= patience:
		return StepResultFailed
	}
	return StepResultTimedOut
}

// lacksPrimary counts a member's answer that the replica set has no primary, and reports whether a second one bears it out: a
// member cut off from the others, or asked while the primary changes, says so too.
func lacksPrimary(ref *pbmStepRef) bool {
	ref.NoPrimary = append(ref.NoPrimary, ref.MemberIndex)
	others := slices.ContainsFunc(ref.NoPrimary, func(member int) bool { return member != ref.MemberIndex })
	return others || (len(ref.NoPrimary) > 1 && ref.FailedReads > len(ref.Targets))
}

// backupResultFits reports whether a result is the step kind's; a status without its list of backups proves nothing of
// any backup.
func backupResultFits(result *pbmHostStepResult, stepKind string) bool {
	switch {
	case result == nil || result.Kind != stepKind:
		return false
	case stepKind == pbmHostStepStatus:
		return result.Snapshots != nil
	case stepKind == pbmHostStepManifest:
		return result.Namespaces != nil
	case stepKind == pbmHostStepInventory:
		return result.Inventory.readable()
	case stepKind == pbmHostStepWriteBlock:
		return result.WriteBlock != nil
	case stepKind == pbmHostStepRestoreState:
		return result.RestoreState.readable()
	case stepKind == pbmHostStepAgentRestart:
		return result.AgentProcess != nil && result.AgentProcess.ReadAt > 0
	case stepKind == pbmHostStepUserLogin:
		return result.Username != "" && result.LoggedIn != nil && result.Primary != nil
	case stepKind == pbmHostStepCleanRecords:
		return result.Records != nil && result.Records.complete()
	case stepKind == pbmHostStepUsersUpsert:
		return result.Username != ""
	}
	return true
}

// submitBackupStep sends a backup step to the member the reference's dispatch count picks, under a key of that dispatch.
func (e *pbmStepExecutor) submitBackupStep(
	ctx context.Context, key string, epoch int64, params pbmParams, ref *pbmStepRef, req extensionsPbmHostStepRequest,
) (StepResultKind, error) {
	if len(ref.Targets) == 0 {
		ref.Targets = e.stepTargets(ctx, params)
	}
	if len(ref.Targets) == 0 {
		return "", fmt.Errorf("%s %s: no member to run %s on", e.op.Kind, e.op.ID, req.StepKind)
	}
	secret, err := e.scrubPassword(params)
	if err != nil {
		return "", &unsentError{err: err}
	}
	ref.MemberIndex = ref.Targets[ref.Dispatch%len(ref.Targets)]
	member := params.Members[ref.MemberIndex]
	if req.Measured == "" {
		req.Measured, err = e.measuredElevation(ctx, member.MemberID)
		if err != nil {
			return "", &unsentError{err: err}
		}
	}
	req.Params.OS = member.OS
	secrets := []string{secret}
	if req.Secret != nil {
		secrets = append(secrets, *req.Secret)
	}
	if req.Params.Login != nil {
		req.Params.Login.MongodPort = memberServicePort(e.db.Querier, e.l, &member.ServiceID)
	}
	kind, encoded, err := e.submit(ctx, req, fmt.Sprintf("%s/%d", key, ref.Dispatch), epoch, member, *ref, len(ref.Targets), secrets...)
	if err != nil {
		return "", err
	}
	next := pbmStepRef{}
	err = json.Unmarshal(encoded, &next)
	if err != nil {
		return "", fmt.Errorf("%s %s: failed to read the step reference: %w", e.op.Kind, e.op.ID, err)
	}
	*ref = next
	if ref.SubmissionID != "" {
		now := time.Now().UTC()
		ref.SubmittedAt, ref.AnswerDue = &now, new(now.Add(answerWithin(req)))
	}
	return kind, nil
}

// runBackupPreflightStep reads PBM's state once and fails when it cannot take a backup now.
func (e *pbmStepExecutor) runBackupPreflightStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if found != nil {
		ref.Names = newestBackups(found.Snapshots)
		ref.Reason, ref.Nodes = backupNotReady(found)
		if ref.Reason != "" {
			kind = StepResultFailed
		}
	}
	return pbmStepResult(kind, ref)
}

// newestBackups returns the newest names of the backups PBM lists.
func newestBackups(snapshots []backupSnapshot) []string {
	names := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		_, named := models.OmBackupNameTime(snapshot.Name)
		if named {
			names = append(names, snapshot.Name)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(b, a) })
	return names[:min(len(names), backupListedLimit)]
}

// backupNotReady returns why PBM cannot take a backup, with the nodes at fault, or no reason when it can; an arbiter
// runs no backup agent, and an unread storage state is not held against the backup.
func backupNotReady(found *pbmHostStepResult) (string, []string) {
	var storage, unready []string
	storageError, notReady, agents := false, false, 0
	for _, agent := range found.Agents {
		if pbmIsArbiter(agent.Role) {
			continue
		}
		agents++
		node := agentNode(agent.Node)
		if agent.StorageError {
			storageError = true
			storage = appendNode(storage, node)
		}
		if !agent.Ok {
			notReady = true
			unready = appendNode(unready, node)
		}
	}
	switch {
	case !found.Configured:
		return pbmReasonNotConfigured, nil
	case backupPbmBusy(found) != "":
		return backupPbmBusy(found), nil
	case storageError:
		return pbmReasonStorageError, storage
	case found.StorageNotInitialized != nil && *found.StorageNotInitialized:
		return pbmReasonStorageNotInitialized, nil
	case notReady || agents == 0:
		return pbmReasonAgentsNotReady, unready
	}
	return "", nil
}

// backupPbmBusy returns the reason for which an operation PBM names as running holds up other work, or empty; a backup whose
// agent died holds up nothing.
func backupPbmBusy(found *pbmHostStepResult) string {
	switch {
	case found.Running == nil || (found.Running.Name != "" && backupIsStalled(found, found.Running.Name)):
		return ""
	case found.Running.Stalled:
		return pbmStalledReason(found.Running.Type)
	}
	return pbmReasonPbmBusy
}

// backupIsStalled reports whether PBM's status shows the backup without a sign of its agent.
func backupIsStalled(found *pbmHostStepResult, name string) bool {
	return slices.ContainsFunc(found.Snapshots, func(snapshot backupSnapshot) bool {
		return snapshot.Name == name && snapshot.ErrorCode == backupErrorStalled
	})
}

// countStall counts the status reads in a row that show no sign of an agent at work, and reports whether they have for long
// enough that it is not merely slow.
func countStall(ref *pbmStepRef, stalled bool) bool {
	if !stalled {
		ref.StalledAt, ref.StalledReads = nil, 0
		return false
	}
	if ref.StalledAt == nil {
		ref.StalledAt = new(time.Now().UTC())
	}
	ref.StalledReads++
	return ref.StalledReads >= backupStalledReads && time.Since(*ref.StalledAt) >= backupStalledFor
}

// appendNode adds a node that has a name to a list.
func appendNode(nodes []string, node string) []string {
	if node == "" {
		return nodes
	}
	return append(nodes, node)
}

// runBackupStartStep starts one backup and records it; a start whose outcome was lost is looked for in PBM's own list,
// never sent under another key, so an operation takes at most one backup.
func (e *pbmStepExecutor) runBackupStartStep(
	ctx context.Context, stepID, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Run == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	now := time.Now().UTC()
	if len(ref.Targets) == 0 {
		start, err := e.unresolvedStart()
		if err != nil {
			return "", nil, err
		}
		ref.Targets, ref.Sent = e.stepTargets(ctx, params), start
	}
	if ref.Sent != nil && ref.Sent.LostAt != nil {
		kind, err := e.resolveLostStart(ctx, idempotencyKey+"/resolve", epoch, params, &ref)
		if err != nil {
			return "", nil, err
		}
		return e.endStart(ctx, params, kind, ref)
	}
	if ref.SubmissionID != "" {
		kind, err := e.observeStart(ctx, params, &ref)
		if err != nil {
			return "", nil, err
		}
		return e.endStart(ctx, params, kind, ref)
	}
	before, sent := ref, backupSendRef{SentAt: now}
	if ref.Sent != nil {
		sent = *ref.Sent
	}
	sent.Sends++
	ref.Sent = &sent
	err := e.inTransaction(ctx, func(tx *reform.TX) error {
		if ref.Sent.Sends == 1 {
			err := lockBackupLocations(tx.Querier)
			if err != nil {
				return err
			}
			err = refuseSharedLocations(tx.Querier, params.ClusterID)
			if err != nil {
				return err
			}
		}
		return e.recordStepRef(tx.Querier, stepID, ref)
	})
	if refusal, refused := errors.AsType[*pbmRefusalError](err); refused {
		ref.Sent, ref.Reason = nil, refusal.reason
		return pbmStepResult(StepResultFailed, ref)
	}
	if err != nil {
		return "", nil, err
	}
	sending := ref
	kind, err := e.submitBackupStep(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{StepKind: pbmHostStepBackupStart})
	if err != nil {
		return "", nil, e.forgetUnsent(stepID, sending, before, err)
	}
	conflict := ref.Reason == pbmReasonDispatchRefused
	switch {
	case ref.SubmissionID != "" || (conflict && kind == StepResultTimedOut):
	case ref.Sent.Sends > 1 || conflict:
		ref.Sent.LostAt, ref.Sent.Reason, kind = &now, ref.Reason, StepResultTimedOut
	default:
		ref.Sent = nil
	}
	return pbmStepResult(kind, ref)
}

// endStart records the backup a start step ended with, or returns how the step stands.
func (e *pbmStepExecutor) endStart(
	ctx context.Context, params pbmParams, kind StepResultKind, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if kind == StepResultOk {
		err := e.inTransaction(ctx, func(tx *reform.TX) error {
			err := recordStartedBackup(tx, e.op, params, ref.Backup, ref.Sent != nil && ref.Sent.Adopted)
			if err != nil {
				return err
			}
			return fixBackupPrefix(tx, params.ClusterID, models.AcceptedBackupPrefix{
				Value: params.Run.Prefix, FixedAt: time.Now().UTC(), OperationID: e.op.ID, BackupName: ref.Backup,
			})
		})
		if err != nil {
			return "", nil, err
		}
	}
	return pbmStepResult(kind, ref)
}

// observeStart reads the outcome of a start om_backup accepted: the backup PBM named, a refusal that started none, or a
// lost outcome, which every other end is, a busy PBM included when the start was sent more than once.
func (e *pbmStepExecutor) observeStart(ctx context.Context, params pbmParams, ref *pbmStepRef) (StepResultKind, error) {
	secret, err := e.scrubPassword(params)
	if err != nil {
		return "", err
	}
	kind, reason, obs, err := e.readSubmission(ctx, ref.SubmissionID, secret)
	if err != nil || kind == StepResultTimedOut {
		return kind, err
	}
	now := time.Now().UTC()
	ref.SubmissionID = ""
	ref.Dispatch++
	named := obs.Result != nil && obs.Result.Kind == pbmHostStepBackupStart && obs.Result.Name != ""
	if !named && ref.Sent.Sends <= 1 && (kind == StepResultBlocked || slices.Contains(backupNotStartedReasons, reason)) {
		ref.Sent, ref.Reason = nil, reason
		return kind, nil
	}
	ref.Sent.LostAt, ref.Sent.Reason = &now, reason
	resentBusy := ref.Sent.Sends > 1 && reason == pbmReasonPbmBusy
	from, until := unixTime(obs.CommandStartedAt), unixTime(obs.CommandEndedAt)
	if from != nil && !resentBusy {
		// A command that was killed as it ran had no more than the step's time.
		until = cmp.Or(until, new(from.Add(backupStartTimeout)))
		ran := until.Sub(*from)
		if ran >= 0 && ran <= now.Sub(ref.Sent.SentAt)+backupClockSkew {
			ref.Sent.From, ref.Sent.Until = from, until
		}
	}
	if !named {
		if kind == StepResultOk {
			ref.Sent.Reason = pbmReasonInvalidResult
		}
		return StepResultTimedOut, nil
	}
	fits, err := e.startedBackups(params, []string{obs.Result.Name}, *ref.Sent)
	if err != nil {
		return "", err
	}
	if len(fits) == 0 {
		ref.Sent.Reason, ref.Sent.From, ref.Sent.Until = pbmReasonInvalidResult, nil, nil
		return StepResultTimedOut, nil
	}
	if kind == StepResultOk {
		ref.Sent.LostAt, ref.Sent.Reason = nil, ""
		ref.Backup = obs.Result.Name
		return kind, nil
	}
	ref.Sent.Name = obs.Result.Name
	return StepResultTimedOut, nil
}

// resolveLostStart looks for a lost start's backup, the one PBM named or the one full logical backup of the time the host
// ran the command, and fails with the candidates when none is certain, or on none once the time is over.
func (e *pbmStepExecutor) resolveLostStart(
	ctx context.Context, key string, epoch int64, params pbmParams, ref *pbmStepRef,
) (StepResultKind, error) {
	kind, found, err := e.readBackup(ctx, key, epoch, params, ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, backupReadSoon, 0)
	if err != nil || found == nil {
		return kind, err
	}
	if !found.Configured {
		ref.Reason = pbmReasonNotConfigured
		return StepResultFailed, nil
	}
	if backupListChanging(found) {
		return StepResultTimedOut, nil
	}
	listed, unproven := lostStartCandidates(found, ref.Sent.Name)
	names, err := e.startedBackups(params, listed, *ref.Sent)
	if err != nil {
		return "", err
	}
	certain := ref.Sent.Name != "" || (ref.Sent.From != nil && !slices.ContainsFunc(names, func(name string) bool {
		return slices.Contains(unproven, name)
	}))
	switch {
	case len(names) == 1 && certain:
		ref.Backup, ref.Sent.Adopted = names[0], true
		return StepResultOk, nil
	case len(names) > 0 && found.Running != nil && found.Running.Name != "" && slices.Contains(unproven, found.Running.Name) &&
		time.Now().Before(lostStartUntil(*ref.Sent)):
		// PBM lists a running backup, and with it what it holds, a little after it starts.
		return StepResultTimedOut, nil
	case len(names) > 0:
		ref.Reason, ref.Names = backupReasonStartAmbiguous, names[:min(len(names), backupNamedLimit)]
		return StepResultFailed, nil
	case time.Now().Before(lostStartUntil(*ref.Sent)):
		return StepResultTimedOut, nil
	case ref.Sent.Earlier:
		ref.Sent, ref.ReadAt = nil, nil
		return StepResultTimedOut, nil
	}
	ref.Reason = backupReasonNotStarted
	if slices.Contains(backupNotStartedReasons, ref.Sent.Reason) {
		ref.Reason = ref.Sent.Reason
	}
	return StepResultFailed, nil
}

// lostStartUntil returns until when PBM may still come to list the backup of a lost start.
func lostStartUntil(sent backupSendRef) time.Time {
	return sent.LostAt.Add(backupStartTimeout + backupClockSkew)
}

// lostStartCandidates returns the names of the backups that can be a lost start's, and the ones among them not known to
// be a full logical backup: only the named one when PBM named it, else none known to be of another kind.
func lostStartCandidates(found *pbmHostStepResult, named string) ([]string, []string) {
	var listed, unproven []string
	for _, snapshot := range found.Snapshots {
		switch {
		case named != "" && snapshot.Name != named:
		case named != "":
			listed = append(listed, snapshot.Name)
		case cmp.Or(snapshot.Type, backupTypeLogical) != backupTypeLogical || (snapshot.Selective != nil && *snapshot.Selective):
		default:
			listed = append(listed, snapshot.Name)
			if snapshot.Type == "" || snapshot.Selective == nil {
				unproven = append(unproven, snapshot.Name)
			}
		}
	}
	running := found.Running
	if running != nil && running.Type == "backup" && (named == "" || running.Name == named) &&
		!slices.ContainsFunc(found.Snapshots, func(snapshot backupSnapshot) bool { return snapshot.Name == running.Name }) {
		listed, unproven = append(listed, running.Name), append(unproven, running.Name)
	}
	return listed, unproven
}

// backupListChanging reports whether PBM is reading its storage anew or stalled at that, while its list lacks backups the
// storage holds.
func backupListChanging(found *pbmHostStepResult) bool {
	return found.Running != nil && found.Running.Type == pbmRunningResync
}

// startedBackups returns, sorted, the names a start can have given: of the time the host ran it, or about that of the send
// when it is unknown, and of no backup that the preflight listed, another operation took or PMM deleted or knew before.
func (e *pbmStepExecutor) startedBackups(params pbmParams, listed []string, sent backupSendRef) ([]string, error) {
	from, until := sent.SentAt.Add(-backupClockSkew).Truncate(time.Second), time.Now().Add(backupClockSkew)
	if sent.LostAt != nil {
		until = lostStartUntil(sent)
	}
	if sent.From != nil {
		from, until = *sent.From, *sent.Until
	}
	preflight, err := e.endedStepRef(backupPreflightStep, models.OmStepSucceeded)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range listed {
		at, named := models.OmBackupNameTime(name)
		if named && !at.Before(from) && !at.After(until) && !slices.Contains(preflight.Names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	rows, err := e.db.Query("SELECT name FROM om_backups WHERE cluster_id = $1 AND name = ANY($2) AND (deleted_at IS NOT NULL "+
		"OR (operation_id IS DISTINCT FROM $3 AND (origin <> $4 OR first_seen_at < $5)))",
		params.ClusterID, pq.Array(names), e.op.ID, models.OmBackupFound, sent.SentAt)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the known backups: %w", e.op.Kind, e.op.ID, err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var known string
		err = rows.Scan(&known)
		if err != nil {
			return nil, fmt.Errorf("%s %s: failed to read the known backups: %w", e.op.Kind, e.op.ID, err)
		}
		names = slices.DeleteFunc(names, func(name string) bool { return name == known })
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the known backups: %w", e.op.Kind, e.op.ID, err)
	}
	return names, nil
}

// unresolvedStart returns the start the newest ended attempt of the step left unresolved, or nil.
func (e *pbmStepExecutor) unresolvedStart() (*backupSendRef, error) {
	ref, err := e.endedStepRef(backupStartStep, models.OmStepFailed)
	if err != nil || ref.Sent == nil {
		return nil, err
	}
	start := *ref.Sent
	start.Earlier = true
	return &start, nil
}

// endedStepRef returns the reference of the operation's newest attempt of a step that ended with the status, empty when
// there is none.
func (e *pbmStepExecutor) endedStepRef(step string, ended models.OmStepStatus) (pbmStepRef, error) {
	ref := pbmStepRef{}
	var result []byte
	err := e.db.QueryRow("SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 AND status = $3 "+
		"ORDER BY attempt DESC LIMIT 1", e.op.ID, step, ended).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(result) == 0) {
		return ref, nil
	}
	if err != nil {
		return ref, fmt.Errorf("%s %s: failed to read step %s: %w", e.op.Kind, e.op.ID, step, err)
	}
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return ref, fmt.Errorf("%s %s: failed to read step %s: %w", e.op.Kind, e.op.ID, step, err)
	}
	return ref, nil
}

// runBackupObserveStep reads the backup until PBM ends it, keeping its record in step, and fails unless it is done; a
// read that fails says nothing of the backup, so the watch outlasts such reads for backupWatchPatience.
func (e *pbmStepExecutor) runBackupObserveStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if ref.Since == nil {
		started, err := e.endedStepRef(backupStartStep, models.OmStepSucceeded)
		if err != nil {
			return "", nil, err
		}
		ref.Backup, ref.Since = started.Backup, new(time.Now().UTC())
	}
	if ref.ReadStatus {
		return e.watchBackupProgress(ctx, idempotencyKey, epoch, params, ref)
	}
	age := time.Since(*ref.Since)
	interval := backupReadInterval(age)
	if ref.StalledAt != nil {
		interval = min(interval, backupReadLater)
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepDescribeBackup, Params: extensionsPbmHostStepParams{Name: ref.Backup},
	}, interval, backupWatchPatience)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		if kind != StepResultFailed || ref.Reason != backupReasonMissing {
			return pbmStepResult(kind, ref)
		}
		if age < backupMissingGrace {
			return pbmStepResult(StepResultTimedOut, ref)
		}
		err = e.inTransaction(ctx, func(tx *reform.TX) error {
			return recordMissingBackup(tx, params.ClusterID, ref.Backup)
		})
		if err != nil {
			return "", nil, err
		}
		return pbmStepResult(kind, ref)
	}
	err = e.inTransaction(ctx, func(tx *reform.TX) error {
		return recordObservedBackup(tx, params.ClusterID, ref.Backup, found)
	})
	if err != nil {
		return "", nil, err
	}
	switch backupRecordStatus(found.Status) {
	case models.OmBackupDone:
		for _, replset := range found.Replsets {
			ref.Nodes = appendNode(ref.Nodes, agentNode(replset.Node))
		}
	case models.OmBackupFailed:
		kind, ref.Reason = StepResultFailed, backupReasonFailed
	case models.OmBackupCancelled:
		kind, ref.Reason = StepResultFailed, backupReasonCancelled
	default:
		kind, ref.ReadStatus = StepResultTimedOut, age >= backupSoonFor
	}
	return pbmStepResult(kind, ref)
}

// watchBackupProgress reads PBM's status of a running backup, which alone shows that its agent died, and fails once it
// has shown the backup stalled for long enough; a status it cannot read changes nothing.
func (e *pbmStepExecutor) watchBackupProgress(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, 0, backupWatchPatience)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		ref.ReadStatus = ref.SubmissionID != "" || ref.LastRefusal != nil
		return pbmStepResult(kind, ref)
	}
	ref.ReadStatus = false
	if !countStall(&ref, backupIsStalled(found, ref.Backup)) {
		return pbmStepResult(StepResultTimedOut, ref)
	}
	err = e.inTransaction(ctx, func(tx *reform.TX) error {
		return recordStalledBackup(tx, params.ClusterID, ref.Backup)
	})
	if err != nil {
		return "", nil, err
	}
	ref.Reason = backupReasonStalled
	return pbmStepResult(StepResultFailed, ref)
}

// runBackupManifestStep records the namespaces the backup holds and their indexes, read through the member that dumped
// it first, and fails when the backup lacks a namespace it should hold.
func (e *pbmStepExecutor) runBackupManifestStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if ref.Backup == "" {
		observed, err := e.endedStepRef(backupObserveStep, models.OmStepSucceeded)
		if err != nil {
			return "", nil, err
		}
		ref.Backup, ref.Targets = observed.Backup, e.dumpedFirst(ctx, params, observed.Nodes)
	}
	backup, err := models.FindOmBackupByName(e.db.Querier, params.ClusterID, ref.Backup)
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: failed to read the backup's record: %w", e.op.Kind, e.op.ID, err)
	}
	if backup.StartedAt == nil || backup.RestoreTo == nil {
		ref.Reason = backupReasonManifestUnreadable
		return pbmStepResult(StepResultFailed, ref)
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepManifest, Params: extensionsPbmHostStepParams{
			Name: ref.Backup, StartTS: backup.StartedAt.Unix(), LastWriteTS: backup.RestoreTo.Unix(),
		},
	}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return pbmStepResult(kind, ref)
	}
	err = e.inTransaction(ctx, func(tx *reform.TX) error {
		return recordBackupManifest(tx, params.ClusterID, ref.Backup, found)
	})
	if err != nil {
		return "", nil, err
	}
	if backupLacksNamespaces(found) {
		ref.Reason, ref.Missing, ref.Names = backupReasonNamespacesMissing, len(found.MissingNamespaces), nil
		for _, ns := range found.MissingNamespaces {
			if len(ref.Names) < backupNamedLimit && backupNamespaceName.MatchString(ns) {
				ref.Names = append(ref.Names, ns)
			}
		}
		kind = StepResultFailed
	}
	return pbmStepResult(kind, ref)
}

// backupNamespaceName matches the name of a namespace, a database and a collection in it.
var backupNamespaceName = regexp.MustCompile(`^[^\s\p{C}/\\."$]{1,63}\.[^\p{C}$]{1,192}$`)

// backupWarningNamespacesCut says that om_backup could not list all of a member's namespaces.
const backupWarningNamespacesCut = "namespaces_truncated"

// backupListCapped reports whether a manifest was cut or names fewer namespaces than it counts, so it proves none missing.
func backupListCapped(found *pbmHostStepResult) bool {
	return len(found.Namespaces) < int(found.NamespaceCount) || slices.Contains(found.Warnings, backupWarningNamespacesCut)
}

// backupLacksNamespaces reports whether a manifest proves that the backup lacks a namespace it should hold.
func backupLacksNamespaces(found *pbmHostStepResult) bool {
	return len(found.MissingNamespaces) > 0 && !backupListCapped(found)
}

// dumpedFirst returns the indexes of the stepped members with the ones on the nodes first.
func (e *pbmStepExecutor) dumpedFirst(ctx context.Context, params pbmParams, nodes []string) []int {
	names := make([]pbmKnownName, 0, len(params.Members))
	for _, member := range params.Members {
		names = append(names, pbmKnownName{host: member.Host, serviceID: member.ServiceID})
	}
	endpoints := e.memberEndpoints(ctx, names)
	dumped := func(index int) bool {
		member := params.Members[index]
		return slices.ContainsFunc(nodes, func(node string) bool {
			return strings.EqualFold(endpoints[member.ServiceID], node) || pbmHostKey(member.Host) == pbmHostKey(node)
		})
	}
	targets := e.stepTargets(ctx, params)
	slices.SortStableFunc(targets, func(a, b int) int {
		switch {
		case dumped(a) == dumped(b):
			return 0
		case dumped(a):
			return -1
		default:
			return 1
		}
	})
	return targets
}

// backupReasonDetail returns pmm-managed's text for a backup step's reason, or empty when only the texts every
// backup-agent step shares may have one.
func backupReasonDetail(step string, ref pbmStepRef) string {
	restoreDetail := restoreReasonDetail(step, ref)
	if restoreDetail != "" {
		return restoreDetail
	}
	texts, ok := backupReasonTexts[step]
	if !ok {
		return ""
	}
	if pbmStalledProblems[ref.Reason] != "" {
		return pbmStalledText(ref.Reason, "abandon this operation, then ")
	}
	switch ref.Reason {
	case pbmReasonNotConfigured:
		return "PBM on the cluster has no storage configured"
	case pbmReasonPbmUnread:
		return cmp.Or(texts[ref.Reason], "PBM's answer could not be read; resume to read it again")
	case pbmReasonStorageError:
		return pbmStorageUnreachable(ref.Nodes)
	case pbmReasonAgentsNotReady:
		if len(ref.Nodes) == 0 {
			return "the backup agents are not ready"
		}
		return fmt.Sprintf("the backup agents on %s are not ready", pbmNamedHosts(ref.Nodes))
	case backupReasonStartAmbiguous:
		return fmt.Sprintf("the backup's start was not confirmed, and PMM cannot tell whether it is one that PBM lists: %s; "+
			"abandon this operation, and take another backup if none of them will do", strings.Join(ref.Names, ", "))
	case backupReasonMissing:
		return "PBM no longer knows backup " + ref.Backup
	case backupReasonNamespacesMissing:
		if ref.Missing == 1 {
			return "the backup lacks 1 namespace that existed when it ended"
		}
		return fmt.Sprintf("the backup lacks %d namespaces that existed when it ended", ref.Missing)
	}
	return texts[ref.Reason]
}

// backupObserveDetail returns the text of a failed watch, which says that PBM may still be running the backup unless PBM
// itself ended it, and what to do next.
func backupObserveDetail(reason, detail string) string {
	if reason == backupReasonFailed || reason == backupReasonCancelled {
		return detail
	}
	next := "Resume to keep watching it"
	switch reason {
	case backupReasonMissing:
		next = "Resume to look again, or abandon this operation"
	case backupReasonStalled:
		next = "Resume to look again, or abandon this operation; the backup can then be deleted"
	}
	return cmp.Or(detail, "PMM could not read the backup's state") + "; PBM may still be running the backup. " + next
}

// backupTimeoutFailure returns the text for a backup that outlived its deadline while PMM started or watched it; nil
// when it timed out in another step or the steps cannot be read.
func backupTimeoutFailure(q *reform.Querier, l *logrus.Entry, op *models.OmOperation) *string {
	var step string
	var stepStatus models.OmStepStatus
	err := q.QueryRow("SELECT step, status FROM om_operation_steps WHERE operation_id = $1 AND step IN ($2, $3) "+
		"ORDER BY (step = $3) DESC, attempt DESC LIMIT 1", op.ID, backupStartStep, backupObserveStep).Scan(&step, &stepStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		l.WithField("operation_id", op.ID).WithError(err).Warn("failed to read the steps of a timed-out backup")
		return nil
	}
	hours := int(backupRunDeadline.Hours())
	switch {
	case stepStatus == models.OmStepSucceeded:
		return nil
	case step == backupStartStep:
		return new(fmt.Sprintf("PMM could not confirm within %d hours whether the backup started; PBM may be running it. "+
			"Resume to look for it", hours))
	}
	return new(fmt.Sprintf("the backup did not end within %d hours; PBM may still be running it. Resume to keep watching it", hours))
}

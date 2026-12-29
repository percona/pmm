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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const backupAppModule = "om_backup"

// Host-step kinds om_backup runs on a member's host, as root.
const (
	pbmHostStepInstall     = "pbm_install_member"
	pbmHostStepUninstall   = "pbm_uninstall_member"
	pbmHostStepAgents      = "pbm_agents"
	pbmHostStepConfigApply = "pbm_config_apply"
	pbmHostStepStorageKey  = "pbm_storage_key"
	// It counts or clears the keys in PBM's records, as PMM's automation user.
	pbmHostStepCleanRecords = "clean_pbm_records"

	pbmHostStepStatus         = "pbm_status"
	pbmHostStepBackupStart    = "pbm_backup_start"
	pbmHostStepDescribeBackup = "pbm_describe_backup"
	pbmHostStepManifest       = "backup_manifest"
	pbmHostStepDeleteBackup   = "pbm_delete_backup"
	pbmHostStepInventory      = "cluster_inventory"
	pbmHostStepWriteBlock     = "write_block"

	pbmHostStepRestoreStart    = "pbm_restore_start"
	pbmHostStepRestoreState    = "restore_state"
	pbmHostStepRestoreWithdraw = "pbm_restore_withdraw"
	pbmHostStepAgentRestart    = "pbm_agent_restart"
	pbmHostStepUsersUpsert     = "users_upsert"
	pbmHostStepUserLogin       = "user_login"
)

// pbmAnyMemberSteps are the host steps any member with a connected pmm-agent can run.
var pbmAnyMemberSteps = []string{
	pbmHostStepAgents, pbmHostStepStatus, pbmHostStepBackupStart, pbmHostStepDescribeBackup, pbmHostStepManifest,
	pbmHostStepDeleteBackup, pbmHostStepInventory, pbmHostStepWriteBlock, pbmHostStepRestoreState, pbmHostStepRestoreWithdraw,
	pbmHostStepCleanRecords,
}

// hostStepRefusalTargetUnavailable is the refusal reason om_backup gives when the member's pmm-agent is not connected.
const hostStepRefusalTargetUnavailable = "target_unavailable"

// memberStatePrimary is the member_state the exporter reports for a replica set's primary.
const memberStatePrimary = "PRIMARY"

// pbmVerifyMaxReads bounds how many agent reads the verify step takes while the agents come up.
const pbmVerifyMaxReads = 15

// pbmRefusalWindow is how long a step re-probes while om_backup refuses it for a pmm-agent that is not connected.
const pbmRefusalWindow = 3 * time.Minute

// pbmRefusalGap is the longest pause between two refusals of one window; a longer one is downtime and restarts it.
const pbmRefusalGap = time.Minute

// pbmAgentMaxHeartbeatAge is the oldest heartbeat, in seconds, that counts an agent as up.
const pbmAgentMaxHeartbeatAge = 60

// Reasons the verify step ends with, named by pmm-managed from the agents it read.
const (
	pbmReasonAgentsNotReady   = "agents_not_ready"
	pbmReasonAgentStale       = "agent_stale"
	pbmReasonAgentUnconnected = "agent_unconnected"
	pbmReasonAgentVersion     = "agent_version"
	pbmReasonAgentsMissing    = "agents_missing"
)

// Reasons pmm-managed names for a host step om_backup gave none for.
const (
	pbmReasonDispatchRefused  = "dispatch_refused"
	pbmReasonNoAgentConnected = "no_agent_connected"
	pbmReasonStepLost         = "step_lost"
	pbmReasonNoOutcome        = "no_outcome"
	pbmReasonInvalidResult    = "invalid_result"
	pbmReasonExtensionsTooOld = "extensions_too_old"
)

// extensionsTooOldText is the text of a step that PMM Extensions does not know.
const extensionsTooOldText = "PMM Extensions is older than this PMM; update it, then resume"

// pbmReasonTexts is pmm-managed's own text for each reason a backup-agent step ends with that names no field.
var pbmReasonTexts = map[string]string{
	"version_unavailable":            "the package repository has no package of the requested PBM release",
	"downgrade":                      "a newer PBM release is installed on the member",
	"agent_inactive":                 "pbm-agent did not become and stay active",
	"no_connection":                  "the member holds no readable PBM connection string stored by PMM",
	"no_tmpfs":                       "the member has no tmpfs at /run for the step's temporary files",
	"no_mongosh":                     "mongosh is not installed on the member",
	"agents_unread":                  "mongosh could not read the backup agents on the member",
	pbmReasonNoCredentials:           "systemd on the member did not load the connection string as a unit credential",
	pbmReasonNoOutcome:               "the step ended without reporting an outcome",
	pbmReasonInvalidResult:           "the step reported a result that is not in the expected form",
	pbmReasonExtensionsTooOld:        extensionsTooOldText,
	"privilege":                      "pmm-agent cannot run the step as root",
	hostStepRefusalTargetUnavailable: "pmm-agent is not connected",
	"not_primary":                    "no member was the primary when the step ran",
	pbmReasonClusterUnreadable:       "PMM could not reach the cluster's primary; check that mongod runs on the members, then resume",
	restoreFindingNoPrimary:          "the replica set has no primary; check that mongod runs on the members, then resume",
	pbmReasonLoginFailed:             "the backup agent's user could not log in to the cluster",
	"unauthorized":                   "the automation user lacks the privilege to manage users",
	pbmReasonAgentsNotReady:          "not every backup agent reported healthy",
	pbmReasonNoAgentConnected:        "no member's pmm-agent is connected",
	pbmReasonStepLost:                "the step's task record was lost",
	pbmReasonDispatchRefused:         "PMM Extensions did not take the step; resume, or start the operation again",
	pbmReasonPbmBusy:                 "PBM was running another operation on the cluster and refused the new configuration or the storage resync after it",
	pbmReasonConfigRefused:           "PBM refused the configuration",
	pbmReasonMaskedValue:             "the configuration held a masked value and was not applied",
	"resync_refused":                 "PBM took the configuration but refused to read the storage again; resume to apply it again",
	"resync_unknown":                 "PBM took the configuration, but whether it was asked to read the storage again is unknown; resume to apply it again",
	pbmReasonSettingsChanged:         "the backup settings changed after this was approved; abandon this operation, then configure PBM again",
	backupTypedKeysClosed:            "typed storage keys are not available yet",
	pbmReasonKeyRefMissing:           "the storage key confirmed for this change is no longer in PMM; abandon the change and configure again",
	pbmReasonKeyInvalid:              "the storage key in PMM is not in a form pbm-agent takes; abandon the change and type the key again",
	pbmReasonKeyRefused:              "the storage refused the key",
	pbmReasonKeyOverridden: "a systemd setting on the member that PMM did not make gives pbm-agent another storage key; remove it, " +
		"then resume",
	pbmReasonKeyLeftover:    "the new key works, but an older copy of a storage key could not be removed from the member; resume to remove it",
	pbmReasonPutBackFailed:  "PMM could not put the previous storage key back on the member; resume to try again",
	pbmReasonWriteFailed:    "PMM could not write the storage key's files on the member",
	pbmReasonSystemdTooOld:  pbmSystemdTooOldText,
	pbmReasonRestoreWaiting: "PBM still holds a restore command that a backup agent may take when it starts; restart pbm-agent on every member, then resume",
	pbmReasonStepRunning:    "another step still works on the member's storage key, so this one changed nothing; resume to try again",
	pbmReasonSuperseded: "a later change of the storage key already ran on the member, or the clock of the PMM Extensions server or of the " +
		"member is wrong, so this one changed nothing; check both clocks, abandon this operation, then configure PBM again",
	pbmReasonKeyUnproven:       "PMM cannot tell which storage key pbm-agent runs with on the member, so it removed nothing there",
	pbmReasonKeyUndecided:      "PMM cannot tell which of two storage keys on the member works; make the storage reachable, or type a key again",
	pbmReasonAgentNotNew:       "systemd did not start a new pbm-agent on the member",
	pbmReasonLocationShared:    "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses",
	pbmReasonResyncNotFinished: "PBM did not finish reading the storage within 10 minutes",
	pbmReasonConfigNotApplied:  "PBM's configuration on the cluster does not match what PMM applied",
	pbmReasonAgentMissing:      "a member has no running backup agent installed by PMM",
	pbmReasonVersionMismatch:   "a member runs another PBM release than the one PMM installed",
}

// pbmReasonCode matches a reason code, a bare lowercase identifier that carries no host output.
var pbmReasonCode = regexp.MustCompile(`^[a-z_]{1,40}$`)

// pbmAgentNode matches the host:port an agent document names, the one value of a read a reason keeps.
var pbmAgentNode = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.-]{1,253}):[0-9]{1,5}$`)

// extensionsPbmHostStepParams is the per-member plan om_backup composes a backup-agent host step from.
type extensionsPbmHostStepParams struct {
	OS            string `json:"os"`
	PbmVersion    string `json:"pbm_version,omitempty"`
	MongodPort    uint16 `json:"mongod_port,omitempty"`
	ConfigVersion string `json:"config_version,omitempty"`
	StoragePath   string `json:"storage_path,omitempty"`
	CheckID       string `json:"check_id,omitempty"`
	Token         string `json:"token,omitempty"`
	MemberNo      *int   `json:"member_no,omitempty"`
	Peers         []int  `json:"peers,omitempty"`
	Name          string `json:"name,omitempty"`
	StartTS       int64  `json:"start_ts,omitempty"`
	LastWriteTS   int64  `json:"last_write_ts,omitempty"`
	// WithNamespaces asks a describe step for the names the backup's files hold too.
	WithNamespaces bool `json:"with_namespaces,omitempty"`
	// Action is what a write_block or an agent step does, and Login who the former logs in as instead of the agent's user.
	Action string           `json:"action,omitempty"`
	Login  *writeBlockLogin `json:"login,omitempty"`
	// SettledCommands are the restore commands that wait in PBM and that no agent can take any more.
	SettledCommands []string `json:"settled_commands,omitempty"`
	// KeyRef, StorageID, ExpectedRef, OperationID and Check are a storage key step's: the key to put, the storage it is for, the
	// key last proven on the member, the operation that asks and whether pbm-agent's access is checked as it starts.
	KeyRef      string `json:"key_ref,omitempty"`
	StorageID   string `json:"storage_id,omitempty"`
	ExpectedRef string `json:"expected_ref,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
	Check       bool   `json:"check,omitempty"`
	// StorageKeysOnMembers says that an apply's configuration holds no storage key, so one that does is refused.
	StorageKeysOnMembers bool `json:"storage_keys_on_members,omitempty"`
	// SendBefore is the time from which on a restore's start sends nothing, by the clock of the host it runs on.
	SendBefore int64 `json:"send_before,omitempty"`
	// Username is the user a users_upsert step writes or a user_login step tries, whose password is the request's secret.
	Username  string               `json:"username,omitempty"`
	Roles     []extensionsRoleSpec `json:"roles,omitempty"`
	RolesMode string               `json:"roles_mode,omitempty"`
}

// extensionsPbmHostStepRequest submits one backup-agent host step; the secret, which om_backup never echoes or logs, is the
// agent user's password to an install step, the configuration to an apply step and the typed key to a storage key step.
type extensionsPbmHostStepRequest struct {
	RunID            string                      `json:"run_id"`
	Kind             string                      `json:"kind"`
	CatalogueVersion int32                       `json:"catalogue_version"`
	IdempotencyKey   string                      `json:"idempotency_key"`
	Epoch            int64                       `json:"epoch"`
	NodeID           string                      `json:"node_id"`
	Target           string                      `json:"target"`
	Measured         string                      `json:"measured"`
	StepKind         string                      `json:"step_kind"`
	Params           extensionsPbmHostStepParams `json:"params"`
	Secret           *string                     `json:"secret,omitempty"`
}

// extensionsPbmHostStepObservation is om_backup's reconciled outcome for a submitted host step.
type extensionsPbmHostStepObservation struct {
	Status        string             `json:"status"`
	Reason        *string            `json:"reason"`
	TaskHistoryID *int64             `json:"task_history_id"`
	Result        *pbmHostStepResult `json:"result"`
	// CommandStartedAt and CommandEndedAt are when the host ran a backup start, in Unix seconds of its own clock.
	CommandStartedAt *int64 `json:"command_started_at"`
	CommandEndedAt   *int64 `json:"command_ended_at"`
}

// pbmHostStepResult is a finished step's non-secret result: the agents an agents read saw, the connection file form
// and path an install wrote, the numbers of the members a check's cleanup names, or what a backup step read.
type pbmHostStepResult struct {
	backupStepResult

	Agents     []pbmAgent `json:"agents,omitempty"`
	Configured bool       `json:"configured,omitempty"`
	Form       string     `json:"form,omitempty"`
	Path       string     `json:"path,omitempty"`
	Members    []int      `json:"members,omitempty"`

	// Inventory is what a cluster_inventory step read, whose fields have names other results use too.
	Inventory *clusterInventory `json:"-"`
	// WriteBlock is what a write_block step found and left.
	WriteBlock *writeBlockResult `json:"-"`
	// RestoreState is what a restore_state step read, and AgentProcess what an agent step found or started.
	RestoreState *restoreState `json:"-"`
	AgentProcess *agentProcess `json:"-"`

	// StorageKey is what a pbm_storage_key step did.
	StorageKey *storageKeyResult `json:"-"`
	// Records is what a clean_pbm_records step counted.
	Records *cleanedRecords `json:"-"`

	// Username is the user of a users_upsert or user_login step.
	Username string `json:"username,omitempty"`
	// LoggedIn says whether MongoDB let the user of a user_login step in, and Primary whether the member was the primary then.
	LoggedIn *bool `json:"logged_in,omitempty"`
	Primary  *bool `json:"primary,omitempty"`
}

// UnmarshalJSON decodes a result by the step kind it names.
func (r *pbmHostStepResult) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind string `json:"kind"`
	}
	err := json.Unmarshal(data, &tag)
	if err != nil {
		return err
	}
	switch tag.Kind {
	case pbmHostStepInventory:
		r.Kind, r.Inventory = tag.Kind, &clusterInventory{}
		return json.Unmarshal(data, r.Inventory)
	case pbmHostStepWriteBlock:
		r.Kind, r.WriteBlock = tag.Kind, &writeBlockResult{}
		return json.Unmarshal(data, r.WriteBlock)
	case pbmHostStepRestoreState:
		r.Kind, r.RestoreState = tag.Kind, &restoreState{}
		return json.Unmarshal(data, r.RestoreState)
	case pbmHostStepAgentRestart:
		r.Kind, r.AgentProcess = tag.Kind, &agentProcess{}
		return json.Unmarshal(data, r.AgentProcess)
	case pbmHostStepStorageKey:
		r.Kind, r.StorageKey = tag.Kind, &storageKeyResult{}
		return json.Unmarshal(data, r.StorageKey)
	case pbmHostStepCleanRecords:
		r.Kind, r.Records = tag.Kind, &cleanedRecords{}
		return json.Unmarshal(data, r.Records)
	}
	type plain pbmHostStepResult
	return json.Unmarshal(data, (*plain)(r))
}

// pbmAgent is one backup agent a step read: from its heartbeat document in an agents read, or as PBM's status lists it,
// with its role, whether it is ok and whether it failed to reach the storage.
type pbmAgent struct {
	Node         string  `json:"node"`
	ReplicaSet   string  `json:"replica_set"`
	Version      string  `json:"version"`
	HeartbeatAge float64 `json:"heartbeat_age_s"`
	PbmsOK       bool    `json:"pbms_ok"`
	NodesOK      bool    `json:"nodes_ok"`
	StorageOK    bool    `json:"storage_ok"`
	Role         string  `json:"role"`
	Ok           bool    `json:"ok"`
	StorageError bool    `json:"storage_error"`
}

// backupClient calls PMM Extensions' om_backup app.
type backupClient struct {
	app extensionsApp
}

// dispatchHostStep submits one backup-agent host step, idempotent on the request's key.
func (c *backupClient) dispatchHostStep(ctx context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	resp := &extensionsHostStepResponse{}
	err := c.app.call(ctx, inventoryCall{method: http.MethodPost, path: "host-steps", body: req}, resp)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// observeHostStep reads om_backup's reconciled outcome for a submitted host step.
func (c *backupClient) observeHostStep(ctx context.Context, submissionID string) (*extensionsPbmHostStepObservation, error) {
	obs := &extensionsPbmHostStepObservation{}
	err := c.app.call(ctx, inventoryCall{method: http.MethodGet, path: inventoryPath("host-steps", submissionID)}, obs)
	if err != nil {
		return nil, err
	}
	return obs, nil
}

// pbmStepRef is a step's stored result: the om_dbops run, om_backup submission, om_inventory scan or shared-directory
// check a re-probe reaches, what bounds the step, the refusals since its last accepted dispatch, and its end reason.
type pbmStepRef struct {
	RunID           string      `json:"run_id,omitempty"`
	SubmissionID    string      `json:"submission_id,omitempty"`
	SubmittedAt     *time.Time  `json:"submitted_at,omitempty"`
	MemberIndex     int         `json:"member_index,omitempty"`
	Tried           int         `json:"tried,omitempty"`
	Dispatch        int         `json:"dispatch,omitempty"`
	Reads           int         `json:"reads,omitempty"`
	Refused         int         `json:"refused,omitempty"`
	RefusedAt       *time.Time  `json:"refused_at,omitempty"`
	LastRefusal     *time.Time  `json:"last_refusal,omitempty"`
	Reason          string      `json:"reason,omitempty"`
	Agent           string      `json:"agent,omitempty"`
	Reported        int         `json:"reported,omitempty"`
	Expected        int         `json:"expected,omitempty"`
	ScanStartedAt   *time.Time  `json:"scan_started_at,omitempty"`
	ScanRequestedAt *time.Time  `json:"scan_requested_at,omitempty"`
	RequestedAt     *time.Time  `json:"requested_at,omitempty"`
	Resync          bool        `json:"resync,omitempty"`
	Nodes           []string    `json:"nodes,omitempty"`
	AppliedAt       *time.Time  `json:"applied_at,omitempty"`
	Reader          string      `json:"reader,omitempty"`
	StorageErrorAt  *time.Time  `json:"storage_error_at,omitempty"`
	NotInitialized  bool        `json:"not_initialized,omitempty"`
	Unread          []string    `json:"unread,omitempty"`
	Targets         []int       `json:"targets,omitempty"`
	Sealed          bool        `json:"sealed,omitempty"`
	Check           *pbmFsCheck `json:"check,omitempty"`
	// MayHaveReached says that PBM may have got the configuration an apply step sent through the member it names.
	MayHaveReached bool `json:"may_have_reached,omitempty"`
	// SendLost says that the answer to an earlier send of an apply, or of a delete under an earlier key, was lost, whatever
	// came of later sends.
	SendLost bool `json:"send_lost,omitempty"`
	// PreviousKey is what became of the storage key a failed storage key step was to replace.
	PreviousKey string `json:"previous_key,omitempty"`
	// KeyGone says that a failed removal of a storage key deleted its files and that pbm-agent does not run after it.
	KeyGone bool `json:"key_gone,omitempty"`
	// Backup is the backup a backup step started or adopted, Names the backups its failure names or its read listed, and
	// Missing how many namespaces the backup lacks.
	Backup  string   `json:"backup,omitempty"`
	Names   []string `json:"names,omitempty"`
	Missing int      `json:"missing,omitempty"`
	// Since is when a watch began, ReadAt when its last read ended, FailedReads how many reads failed in a row,
	// FailingSince when they began to and Blocked the members they were blocked on.
	Since        *time.Time `json:"since,omitempty"`
	ReadAt       *time.Time `json:"read_at,omitempty"`
	FailedReads  int        `json:"failed_reads,omitempty"`
	FailingSince *time.Time `json:"failing_since,omitempty"`
	Blocked      []int      `json:"blocked,omitempty"`
	// NoPrimary are the members that answered that the replica set has no primary.
	NoPrimary []int `json:"no_primary,omitempty"`
	// ReadStatus says that a watch's next read is of PBM's status; StalledAt and StalledReads are since when, and in how
	// many reads, that status has shown the backup stalled.
	ReadStatus   bool       `json:"read_status,omitempty"`
	StalledAt    *time.Time `json:"stalled_at,omitempty"`
	StalledReads int        `json:"stalled_reads,omitempty"`
	// Sent tracks a backup start or delete that may have reached PBM.
	Sent *backupSendRef `json:"sent,omitempty"`
	// Gone says that PBM no longer lists the backup an earlier send of the delete may have removed.
	Gone bool `json:"gone,omitempty"`
	// Listed says that PBM lists the backup a restore check describes next.
	Listed bool `json:"listed,omitempty"`
	// LockLeft says that a restore that did not start left its lock in PBM, which holds up backups.
	LockLeft bool `json:"lock_left,omitempty"`
	// StalledDelete says that PBM still named a delete PMM sent whose agent gave no sign of life.
	StalledDelete bool `json:"stalled_delete,omitempty"`
	// DeleteOver says that PBM named no delete any more some time after PMM sent one, so its lock is gone.
	DeleteOver bool `json:"delete_over,omitempty"`
	// Automation says that the write_block step logs in as PMM's automation user.
	Automation bool `json:"automation,omitempty"`
	// MayBlock says that a switch of the write block may have worked, and BlockStays that only a person lifts it then.
	MayBlock   bool `json:"may_block,omitempty"`
	BlockStays bool `json:"block_stays,omitempty"`
	// Unanswered is the member that had not answered when a step of a restore failed, and BegunAt when its step began.
	Unanswered string     `json:"unanswered,omitempty"`
	BegunAt    *time.Time `json:"begun_at,omitempty"`
	// NotConnected is the member a step for a user was refused for, and NotConnectedAt since when, while PMM looks for the primary.
	NotConnected   int        `json:"not_connected,omitempty"`
	NotConnectedAt *time.Time `json:"not_connected_at,omitempty"`
	// AnswerDue is when a healthy member has answered the host step in flight.
	AnswerDue *time.Time `json:"answer_due,omitempty"`
	// WritesBlocked says that PMM's write block was on when the step failed.
	WritesBlocked bool `json:"writes_blocked,omitempty"`
	// Dropped says that a failed restore had begun to drop data, and ErrorCode is PBM's error of it.
	Dropped   bool   `json:"dropped,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

// pbmFailureCause is why a backup-agent operation failed: the code its text is for, the text and the member's host.
type pbmFailureCause struct {
	reason string
	detail *string
	host   *string
}

// pbmFailureOf returns why a backup-agent operation failed, one of a kind that then ends by itself included: its failed step's
// reason and text, or its error code when pmm-managed has no text for the reason; empty for any other operation.
func pbmFailureOf(q *reform.Querier, l *logrus.Entry, op *models.OmOperation) pbmFailureCause {
	// A restore that was abandoned stays readable, and with it why it failed.
	ended := op.Status == models.OmOperationAbandoned && (slices.Contains(pbmEndedKinds, op.Kind) || op.Kind == restoreRunKind)
	failed := op.Status == models.OmOperationFailed || ended
	if !slices.Contains(pbmKinds, op.Kind) || !failed || op.ErrorCode == nil {
		return pbmFailureCause{}
	}
	cause := pbmFailureCause{reason: *op.ErrorCode}
	params := pbmParamsOf(op)
	if slices.Contains(pbmAgentKinds, op.Kind) && slices.Contains(pbmConfigureCheckReasons, *op.ErrorCode) {
		detail := pbmCheckFailureDetail(op, params)
		cause.detail = &detail
		return cause
	}
	if *op.ErrorCode == pbmReasonVersionTooOld {
		detail := pbmReasonDetail(pbmStepRef{Reason: pbmReasonVersionTooOld}, op.Kind, params)
		cause.detail = &detail
		return cause
	}
	wait := checkTimeoutWait(op)
	if wait != nil && slices.Contains(pbmAgentKinds, op.Kind) {
		detail := wait.pbmCheckTimeoutText()
		if op.Kind == restoreRunKind {
			detail = "nothing was restored: " + detail
		}
		cause.detail = &detail
		return cause
	}
	if *op.ErrorCode == reasonOperationTimedOut && op.Kind == backupRunKind {
		cause.detail = backupTimeoutFailure(q, l, op)
		return cause
	}
	if *op.ErrorCode == reasonOperationTimedOut && op.Kind == restoreRunKind {
		cause.detail = restoreTimeoutDetail(q, op.ID)
		return cause
	}
	if *op.ErrorCode == reasonOperationTimedOut {
		reason, detail := pbmTimeoutFailure(q, l, op)
		if detail != nil {
			cause.reason, cause.detail = reason, detail
		}
		return cause
	}
	if *op.ErrorCode != string(StepResultFailed) && *op.ErrorCode != string(StepResultBlocked) {
		return cause
	}
	var targetKind, targetID, step string
	var result []byte
	err := q.QueryRow(
		"SELECT target_kind, target_id, step, result FROM om_operation_steps WHERE operation_id = $1 AND status = $2 "+
			"ORDER BY finished_at DESC NULLS LAST LIMIT 1",
		op.ID, models.OmStepFailed).Scan(&targetKind, &targetID, &step, &result)
	if err != nil {
		return cause
	}
	var ref pbmStepRef
	err = json.Unmarshal(result, &ref)
	if err != nil {
		return cause
	}
	backupDetail := backupReasonDetail(step, ref)
	detail := cmp.Or(backupDetail, pbmReasonDetail(ref, op.Kind, params))
	if step == pbmStorageKeyStep {
		if params.Keys == nil {
			return cause
		}
		use, err := readStorageKeyUse(q, params)
		if err != nil {
			l.WithField("operation_id", op.ID).WithError(err).Warn("failed to read which storage key the members use")
			return cause
		}
		member, _ := pbmMemberByID(params, targetID)
		detail = storageKeyFailure(ref, op.Kind, params, member.Host, use)
	}
	if step == backupObserveStep {
		detail = backupObserveDetail(ref.Reason, detail)
	}
	if detail == "" {
		return cause
	}
	cause.detail = &detail
	if backupDetail != "" || pbmKnownReason(ref.Reason) {
		cause.reason = ref.Reason
	}
	if targetKind != string(models.OmStepTargetMember) {
		return cause
	}
	member, ok := pbmMemberByID(params, targetID)
	if ok {
		cause.host = &member.Host
	}
	return cause
}

// pbmEndedKinds are the kinds whose failed operations end by themselves.
var pbmEndedKinds = []string{restoreCheckKind, allowWritesKind}

// pbmAgentKinds are the kinds whose readiness check reads the state of the backup agents PMM installed.
var pbmAgentKinds = []string{pbmConfigureKind, backupRunKind, backupDeleteKind, restoreCheckKind, restoreRunKind}

// pbmConfigureCheckReasons are the readiness blocks of those kinds that pmm-managed has a text for.
var pbmConfigureCheckReasons = []string{
	pbmReasonAgentMissing, pbmReasonVersionMismatch, pbmReasonKeyFileTooOpen, pbmReasonNoAgentConnected, hostStepRefusalTargetUnavailable,
	pbmReasonSystemdTooOld, pbmReasonSystemdUnknown,
}

// pbmCheckFailureDetail returns the text of such a readiness block, naming the member it is about.
func pbmCheckFailureDetail(op *models.OmOperation, params pbmParams) string {
	var fields checkFailureFields
	err := json.Unmarshal(op.ErrorFields, &fields)
	if err != nil {
		fields = checkFailureFields{}
	}
	switch *op.ErrorCode {
	case pbmReasonAgentMissing, pbmReasonKeyFileTooOpen, hostStepRefusalTargetUnavailable, pbmReasonSystemdTooOld, pbmReasonSystemdUnknown:
	case pbmReasonVersionMismatch:
		return pbmVersionMismatchDetail(params, fields.Versions)
	case pbmReasonNoAgentConnected:
		return pbmReasonTexts[pbmReasonNoAgentConnected] + "; check that pmm-agent runs on the members and reaches PMM, then try again"
	default:
		return pbmReasonTexts[*op.ErrorCode]
	}
	where := "a member"
	member, ok := pbmMemberByID(params, fields.Path)
	if ok {
		where = member.Host
	}
	if *op.ErrorCode == pbmReasonAgentMissing {
		if !ok {
			return pbmReasonTexts[pbmReasonAgentMissing]
		}
		return fmt.Sprintf("the member on %s has no running backup agent installed by PMM; start pbm-agent there, then try again", where)
	}
	if *op.ErrorCode == pbmReasonSystemdTooOld {
		return "on " + where + ", " + pbmSystemdTooOldText
	}
	if *op.ErrorCode == pbmReasonSystemdUnknown {
		return "on " + where + ", " + pbmSystemdUnknownText
	}
	if *op.ErrorCode == hostStepRefusalTargetUnavailable {
		return fmt.Sprintf("the pmm-agent of %s is not connected; check that it runs and reaches PMM, then try again", where)
	}
	return fmt.Sprintf("on %s, %s must be a directory (not a link) owned by root that only root can write, and the storage key "+
		"file %s in it, if present, a regular file (not a link) owned by root with mode 0600",
		where, path.Dir(pbmStorageKeyFile), path.Base(pbmStorageKeyFile))
}

// pbmVersionMismatchDetail names each member that runs another PBM release than the sealed one, with the version found there.
func pbmVersionMismatchDetail(params pbmParams, versions map[string]string) string {
	var found []string
	for _, member := range params.Members {
		version, other := versions[member.MemberID]
		if other {
			found = append(found, member.Host+" runs "+cmp.Or(version, "an unknown version"))
		}
	}
	if len(found) == 0 {
		return pbmReasonTexts[pbmReasonVersionMismatch]
	}
	return fmt.Sprintf("every member must run PBM %s, the release PMM installed, but %s; install PBM %s there, then try again",
		params.PbmVersion, strings.Join(found, ", "), params.PbmVersion)
}

// pbmKnownReason reports whether pmm-managed has a text of its own for a step's reason.
func pbmKnownReason(reason string) bool {
	_, ok := pbmReasonTexts[reason]
	return ok || slices.Contains(pbmFsCheckReasons, reason) || slices.Contains([]string{
		pbmReasonAgentStale, pbmReasonAgentUnconnected, pbmReasonAgentVersion, pbmReasonAgentsMissing,
		pbmReasonStateNotRefreshed, pbmReasonStorageUnreachable, pbmReasonVersionTooOld, pbmReasonAgentsNotOk,
	}, reason)
}

// pbmTimeoutFailure returns the refresh step's reason and text for an operation that timed out while that step had not
// succeeded after the newest step that changes PBM's settings did; no text when it timed out in an earlier step or the steps cannot be read.
func pbmTimeoutFailure(q *reform.Querier, l *logrus.Entry, op *models.OmOperation) (string, *string) {
	var refresh, apply sql.NullString
	var result []byte
	err := q.QueryRow(
		"SELECT (SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1), "+
			"(SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1), "+
			"(SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $3 ORDER BY dispatched_at DESC NULLS LAST, attempt DESC LIMIT 1)",
		op.ID, pbmRefreshStep, pbmChangeStep(pbmParamsOf(op))).Scan(&refresh, &result, &apply)
	if err != nil {
		l.WithField("operation_id", op.ID).WithError(err).Warn("failed to read the refresh step of a timed-out operation")
		return "", nil
	}
	if !refresh.Valid || refresh.String == string(models.OmStepSucceeded) {
		return "", nil
	}
	if apply.Valid && apply.String != string(models.OmStepSucceeded) {
		return "", nil
	}
	ref := pbmStepRef{Reason: pbmReasonStateNotRefreshed}
	nodes := pbmNotOkNodes(op, result)
	if len(nodes) > 0 {
		ref = pbmStepRef{Reason: pbmReasonAgentsNotOk, Nodes: nodes}
	}
	detail := pbmReasonDetail(ref, op.Kind, pbmParams{})
	return ref.Reason, &detail
}

// pbmReasonDetail returns pmm-managed's text for a step's reason, naming only the fields the reason carries and the
// sealed plan's release and hosts, or empty when the step has none.
func pbmReasonDetail(ref pbmStepRef, kind string, params pbmParams) string {
	if ref.Check != nil {
		return pbmFsCheckDetail(*ref.Check, params)
	}
	agent := "a backup agent"
	if ref.Agent != "" {
		agent = "the backup agent on " + ref.Agent
	}
	switch ref.Reason {
	case "":
		return ""
	case pbmReasonAgentStale:
		return fmt.Sprintf("%s has not reported in the last %d s", agent, pbmAgentMaxHeartbeatAge)
	case pbmReasonAgentUnconnected:
		return agent + " reports a failed connection check"
	case pbmReasonVersionTooOld:
		return fmt.Sprintf("this install is for PBM %s, but the oldest release PMM installs is %s; abandon it, then install PBM again",
			params.PbmVersion, pbmOldestRestorable)
	case pbmReasonAgentVersion:
		return agent + " does not run PBM " + params.PbmVersion
	case pbmReasonAgentsMissing:
		return fmt.Sprintf("%d of %d backup agents reported", ref.Reported, ref.Expected)
	case pbmReasonStateNotRefreshed:
		switch kind {
		case pbmUninstallKind:
			return "PBM was removed and its user dropped, but the backup state could not be refreshed"
		case pbmConfigureKind:
			return "PBM was configured, but the backup state could not be refreshed"
		}
		return "PBM was installed and verified, but the backup state could not be refreshed"
	case pbmReasonStorageUnreachable:
		if ref.NotInitialized && len(ref.Nodes) == 0 {
			if pbmFilesystemPlan(params) {
				return pbmDirectoryNotInitializedText
			}
			return pbmStorageNotInitializedText
		}
		return pbmStorageUnreachable(ref.Nodes)
	case pbmReasonAgentsNotOk:
		return "PBM was configured, but " + pbmAgentsNotOkText(ref.Nodes) + ", then resume"
	case pbmReasonConfigNotApplied:
		if !pbmAppliesConfig(params) {
			return "PBM's configuration on the cluster is not the one PMM applied, and a change of the storage key alone does not write it; " +
				"abandon this operation, then configure PBM again"
		}
	case pbmReasonStorageMembersUnchecked:
		return pbmMembersUncheckedText(ref.Nodes)
	case pbmReasonStorageAgentUnmatched:
		return pbmAgentsUnmatchedText(ref.Nodes)
	case pbmReasonStorageDirectoryNotSealed:
		return pbmDirectoryNotSealedText
	case hostStepRefusalTargetUnavailable:
		if ref.Sealed && ref.MemberIndex >= 0 && ref.MemberIndex < len(params.Members) {
			return fmt.Sprintf("the pmm-agent on %s, which may have received the configuration, is not connected; "+
				"start it and resume, or abandon this operation and configure PBM again", params.Members[ref.MemberIndex].Host)
		}
	}
	text, ok := pbmReasonTexts[ref.Reason]
	if ok {
		return text
	}
	return "the step failed"
}

// reasonCode returns the reason PMM Extensions reported when it is a code, else empty.
func reasonCode(reason *string) string {
	if reason == nil || !pbmReasonCode.MatchString(*reason) {
		return ""
	}
	return *reason
}

// pbmStepExecutor runs the backup-agent kinds' steps: the user steps through om_dbops, the host steps through om_backup.
type pbmStepExecutor struct {
	db           *reform.DB
	settings     *models.OmSettingsRegistry
	dbops        serviceUserRunner
	backup       pbmHostStepRunner
	scans        backupStateScanner
	reader       factObservationReader
	metrics      metricsFactReader
	random       io.Reader
	op           *models.OmOperation
	l            *logrus.Entry
	stateUpdater agentStateUpdater
}

// Run dispatches the step on its first probe and reconciles the dispatch on each later one.
func (e *pbmStepExecutor) Run(ctx context.Context, plan StepPlan, idempotencyKey string) (StepResultKind, []byte, error) {
	ctx = asService(ctx)
	params := pbmParamsOf(e.op)
	step, ref, err := e.readDispatch(idempotencyKey)
	if err != nil {
		return "", nil, err
	}
	if pbmPutsKey(params) && ref.SubmissionID == "" && slices.Contains([]string{pbmVerifyStep, pbmConfigApplyStep}, plan.Step) {
		_, reason, err := e.confirmedStorageKey(ctx, params)
		if err != nil {
			return "", nil, fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
		}
		if reason != "" {
			ref.Reason = reason
			return pbmStepResult(StepResultFailed, ref)
		}
	}
	switch plan.Step {
	case pbmCreateUserStep, pbmDropUserStep:
		if len(step.Result) == 0 {
			ref, err = e.startUserStep(ctx, plan.Step, step.ID, params)
			if err != nil {
				return "", nil, err
			}
		}
		return e.runUserStep(ctx, plan.Step, idempotencyKey, params, ref)
	case pbmInstallStep, pbmUninstallStep:
		member, ok := pbmMemberByID(params, plan.TargetID)
		if !ok {
			return "", nil, fmt.Errorf("%s %s: no sealed plan for member %s", e.op.Kind, e.op.ID, plan.TargetID)
		}
		return e.runMemberStep(ctx, plan.Step, step, params, member, ref)
	case pbmStorageKeyStep:
		return e.runMemberStorageKeyStep(ctx, step, params, plan.TargetID, ref)
	case pbmRecordsCheckStep, pbmRecordsCleanStep:
		return e.runRecordsStep(ctx, plan.Step, idempotencyKey, step.Epoch, params, ref)
	case pbmVerifyStep:
		return e.runVerifyStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case pbmFsCheckStep:
		return e.runFsCheckStep(ctx, step.ID, idempotencyKey, step.Epoch, params, ref)
	case pbmConfigApplyStep:
		return e.runApplyStep(ctx, step.ID, idempotencyKey, step.Epoch, params, ref)
	case pbmRefreshStep:
		if slices.Contains(pbmSummaryRefreshKinds, e.op.Kind) {
			return e.runSummaryRefresh(ctx, idempotencyKey, params, ref)
		}
		return e.runRefreshStep(ctx, idempotencyKey, params, ref)
	case backupPreflightStep:
		return e.runBackupPreflightStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case backupStartStep:
		return e.runBackupStartStep(ctx, step.ID, idempotencyKey, step.Epoch, params, ref)
	case backupObserveStep:
		return e.runBackupObserveStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case backupManifestStep:
		return e.runBackupManifestStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case restorePreflightStep:
		return e.runBeforeRestore(ctx, plan.Step, step.ID, params, ref, func(ref pbmStepRef) (StepResultKind, []byte, error) {
			return e.runRestorePreflightStep(ctx, idempotencyKey, step.Epoch, params, ref)
		})
	case restoreInventoryStep:
		return e.runBeforeRestore(ctx, plan.Step, step.ID, params, ref, func(ref pbmStepRef) (StepResultKind, []byte, error) {
			return e.runRestoreInventoryStep(ctx, idempotencyKey, step.Epoch, params, ref)
		})
	case restoreWriteBlockStep:
		return e.runRestoreWriteBlockStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case restoreCompareStep:
		return e.runRestoreCompareStep(ctx, params, ref)
	case restoreReadyStep, restoreGuardOnStep, restoreStartStep, restoreObserveStep, restoreUsersStep, restoreVerifyStep, restoreGuardOffStep:
		return e.runRestoreRunStep(ctx, plan.Step, idempotencyKey, step.Epoch, params)
	case allowWritesStep:
		return e.runAllowWritesStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case backupDeleteCheckStep:
		return e.runBackupDeleteCheckStep(ctx, idempotencyKey, step.Epoch, params, ref)
	case backupDeleteStep:
		return e.runBackupDeleteStep(ctx, step.ID, idempotencyKey, step.Epoch, params, ref)
	case backupDeleteVerifyStep:
		return e.runBackupDeleteVerifyStep(ctx, idempotencyKey, step.Epoch, params, ref)
	}
	return "", nil, fmt.Errorf("%s %s: unknown step %s", e.op.Kind, e.op.ID, plan.Step)
}

// startUserStep picks the member a user step first dispatches to and records it on the step, with the create step's
// planned items, so a lost dispatch is re-sent to the same member under the same key.
func (e *pbmStepExecutor) startUserStep(ctx context.Context, stepName, stepID string, params pbmParams) (pbmStepRef, error) {
	ref := pbmStepRef{MemberIndex: e.primaryIndex(ctx, params)}
	encoded, err := json.Marshal(ref)
	if err != nil {
		return pbmStepRef{}, fmt.Errorf("failed to encode the step reference: %w", err)
	}
	err = e.inTransaction(ctx, func(tx *reform.TX) error {
		if stepName == pbmCreateUserStep {
			err := recordPbmItems(tx, e.op, params, models.OmOwnedPlanned, pbmUserItems(params))
			if err != nil {
				return err
			}
		}
		return recordUserStepTarget(tx, stepID, encoded)
	})
	if err != nil {
		return pbmStepRef{}, err
	}
	return ref, nil
}

// recordUserStepTarget stores a user step's first target as its result, once.
func recordUserStepTarget(tx *reform.TX, stepID string, encoded []byte) error {
	_, err := tx.Exec("UPDATE om_operation_steps SET result = $1 WHERE id = $2 AND result IS NULL", encoded, stepID)
	if err != nil {
		return fmt.Errorf("failed to record the user step's target: %w", err)
	}
	return nil
}

// runUserStep creates or drops the agent's user on the primary, advancing through the members until one is it.
func (e *pbmStepExecutor) runUserStep(ctx context.Context, stepName, idempotencyKey string, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	if ref.RunID == "" {
		return e.dispatchUser(ctx, stepName, idempotencyKey, params, ref)
	}
	run, err := e.dbops.getRun(ctx, ref.RunID)
	if err != nil {
		return "", nil, withoutSecrets(err)
	}
	if run.Status == dbopsRunRunning {
		return pbmStepResult(StepResultTimedOut, ref)
	}
	kind := ""
	if run.ResultKind != nil {
		kind = *run.ResultKind
	}
	switch kind {
	case dbopsResultOK:
		err = e.inTransaction(ctx, func(tx *reform.TX) error {
			if stepName == pbmCreateUserStep {
				return markPbmItemsPresent(tx, params, pbmUserItems(params))
			}
			// The drop is an uninstall's last change on the cluster, so the secret and the owner settle with it
			// and an uninstall abandoned in a later step leaves the cluster ready for an install.
			err := removePbmItems(tx, e.op, params.ClusterID, "", true)
			if err != nil {
				return err
			}
			err = deletePbmSecrets(tx, params.ClusterID)
			if err != nil {
				return err
			}
			err = setBackupOwner(tx, params.ClusterID, "", e.op.ID)
			if err != nil {
				return err
			}
			return deleteClusterStorageKey(tx, params.ClusterID)
		})
		if err != nil {
			return "", nil, err
		}
		return pbmStepResult(StepResultOk, ref)
	case dbopsResultBlocked:
		return endUserStep(StepResultBlocked, run, ref)
	case dbopsResultTimedOut:
		if ref.Tried+1 >= len(params.Members) {
			return endUserStep(StepResultFailed, run, ref)
		}
		next := pbmStepRef{MemberIndex: (ref.MemberIndex + 1) % len(params.Members), Tried: ref.Tried + 1}
		return e.dispatchUser(ctx, stepName, idempotencyKey, params, next)
	case dbopsResultUnknown:
		next := pbmStepRef{MemberIndex: ref.MemberIndex, Tried: ref.Tried, Dispatch: ref.Dispatch + 1}
		return e.dispatchUser(ctx, stepName, idempotencyKey, params, next)
	default:
		return endUserStep(StepResultFailed, run, ref)
	}
}

// endUserStep ends a user step that did not succeed with the reason its run reported.
func endUserStep(kind StepResultKind, run *extensionsDbopsRun, ref pbmStepRef) (StepResultKind, []byte, error) {
	ref.Reason = reasonCode(run.ResultReason)
	return pbmStepResult(kind, ref)
}

// primaryIndex returns the member the exporter metrics report as primary, else the first, so the user steps
// start at the primary and walk the others only when the metrics are stale.
func (e *pbmStepExecutor) primaryIndex(ctx context.Context, params pbmParams) int {
	if e.metrics == nil {
		return 0
	}
	serviceIDs := make([]string, 0, len(params.Members))
	for _, member := range params.Members {
		serviceIDs = append(serviceIDs, member.ServiceID)
	}
	facts, err := e.metrics.ServiceMetricsFacts(ctx, serviceIDs)
	if err != nil {
		e.l.WithField("operation_id", e.op.ID).WithError(err).Warn("failed to read the members' states; trying them in order")
		return 0
	}
	for i, member := range params.Members {
		state, _ := facts[member.ServiceID][fieldState].(string)
		if state == memberStatePrimary {
			return i
		}
	}
	return 0
}

// dispatchUser triggers the user step against the member the reference indexes, authenticated as the automation user.
func (e *pbmStepExecutor) dispatchUser(
	ctx context.Context, stepName, idempotencyKey string, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	index, dispatch := ref.MemberIndex, ref.Dispatch
	if index >= len(params.Members) {
		return "", nil, fmt.Errorf("%s %s: no member to run %s on", e.op.Kind, e.op.ID, stepName)
	}
	automationPassword, err := e.automationPassword(params)
	if err != nil {
		return "", nil, err
	}
	member := params.Members[index]
	key := dbopsIdempotencyKey(idempotencyKey, index, dispatch)
	port := uint32(memberServicePort(e.db.Querier, e.l, &member.ServiceID))
	var run *extensionsDbopsRun
	if stepName == pbmCreateUserStep {
		password, secretErr := e.pbmUserPassword(params)
		if secretErr != nil {
			return "", nil, secretErr
		}
		run, err = e.dbops.triggerServiceUserRun(ctx, extensionsServiceUserRunRequest{
			IdempotencyKey: key, ReplicaSetName: params.ReplicaSetName, TargetHost: member.Host, Port: port,
			AutomationUsername: params.AutomationUsername, AutomationPassword: automationPassword,
			Username: pbmUsername, Password: password, Roles: pbmUserRoles, CustomRoles: []string{pbmCustomRole},
		})
		err = withoutSecrets(err, automationPassword, password)
	} else {
		run, err = e.dbops.triggerServiceUserDropRun(ctx, extensionsServiceUserDropRunRequest{
			IdempotencyKey: key, ReplicaSetName: params.ReplicaSetName, TargetHost: member.Host, Port: port,
			AutomationUsername: params.AutomationUsername, AutomationPassword: automationPassword,
			Username: pbmUsername, CustomRoles: []string{pbmCustomRole},
		})
		err = withoutSecrets(err, automationPassword)
	}
	if err != nil {
		return "", nil, err
	}
	ref.RunID = run.ID
	return pbmStepResult(StepResultTimedOut, ref)
}

// runMemberStep installs or removes the agent on one member's host, recording the items it puts there.
func (e *pbmStepExecutor) runMemberStep(
	ctx context.Context, stepName string, step *models.OmOperationStep, params pbmParams, member pbmMember, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	install := stepName == pbmInstallStep
	var secret string
	var err error
	if install {
		secret, err = e.pbmUserPassword(params)
	} else {
		secret, err = e.scrubPassword(params)
	}
	if err != nil {
		return "", nil, err
	}
	if ref.SubmissionID != "" {
		result, encoded, finished, err := e.observe(ctx, ref, secret)
		if err != nil || result != StepResultOk {
			return result, encoded, err
		}
		err = e.inLiveStep(ctx, step, func(tx *reform.TX) error {
			if !install {
				err := removePbmItems(tx, e.op, params.ClusterID, member.MemberID, false)
				if err != nil {
					return err
				}
				// The step removes every file a typed storage key may be in.
				err = closeStorageKeyItems(tx, e.op, params.ClusterID, member.NodeID, "")
				if err != nil {
					return err
				}
				return dropStorageKeyIDs(tx.Querier)
			}
			err := markPbmItemsPresent(tx, params, pbmMemberItems(member.MemberID))
			if err != nil || finished == nil {
				return err
			}
			return recordPbmConnectionFile(tx, e.op, params, member.MemberID, *finished)
		})
		if err != nil {
			return "", nil, err
		}
		return result, encoded, nil
	}
	if install && !pbmInstallable(params.PbmVersion) {
		return pbmStepResult(StepResultFailed, pbmStepRef{Reason: pbmReasonVersionTooOld})
	}
	req := extensionsPbmHostStepRequest{
		StepKind: pbmHostStepUninstall,
		Params:   extensionsPbmHostStepParams{OS: member.OS},
	}
	if install && ref.Refused == 0 {
		err = e.inTransaction(ctx, func(tx *reform.TX) error {
			return recordPbmItems(tx, e.op, params, models.OmOwnedPlanned, pbmMemberItems(member.MemberID))
		})
		if err != nil {
			return "", nil, err
		}
	}
	if install {
		req.StepKind = pbmHostStepInstall
		req.Params.PbmVersion = params.PbmVersion
		req.Params.MongodPort = memberServicePort(e.db.Querier, e.l, &member.ServiceID)
		req.Secret = &secret
	}
	return e.submit(ctx, req, step.IdempotencyKey, step.Epoch, member, ref, 1, secret)
}

// runVerifyStep reads the agents' heartbeats through one member at a time, a secondary first, and succeeds once
// every installed agent is up at the installed version, reading again up to a cap while they come up.
func (e *pbmStepExecutor) runVerifyStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	members := make([]pbmMember, 0, len(params.Members))
	for _, member := range params.Members {
		if member.HostStep {
			members = append(members, member)
		}
	}
	if len(members) == 0 {
		return StepResultOk, nil, nil
	}
	secret, err := e.scrubPassword(params)
	if err != nil {
		return "", nil, err
	}
	if ref.SubmissionID != "" {
		result, encoded, finished, err := e.observe(ctx, ref, secret)
		if err != nil || result == StepResultTimedOut || result == StepResultBlocked {
			return result, encoded, err
		}
		why := verifyNotReady(result, encoded, finished, params, len(members), e.oldestAgentDocument())
		if why.Reason == "" && pbmFilesystemPlan(params) {
			why, err = e.uncheckedAgents(ctx, params, finished.Agents)
			if err != nil {
				return "", nil, err
			}
		}
		if why.Reason == "" {
			return result, encoded, nil
		}
		if ref.Reads+1 >= pbmVerifyMaxReads {
			why.SubmissionID, why.Dispatch, why.Reads = ref.SubmissionID, ref.Dispatch, ref.Reads
			return pbmStepResult(StepResultFailed, why)
		}
		ref = pbmStepRef{Dispatch: ref.Dispatch + 1, Reads: ref.Reads + 1}
	}
	targets, err := e.verifyTargets(params, members)
	if err != nil {
		return "", nil, err
	}
	target := targets[ref.Dispatch%len(targets)]
	req := extensionsPbmHostStepRequest{StepKind: pbmHostStepAgents, Params: extensionsPbmHostStepParams{OS: target.OS}}
	return e.submit(ctx, req, fmt.Sprintf("%s/%d", idempotencyKey, ref.Dispatch), epoch, target, ref, len(targets), secret)
}

// uncheckedAgents names, for a filesystem storage, the replica set's current backup agents that match neither a
// stepped member nor a known arbiter, or the agents it cannot match while a member's replica-set name is unknown.
func (e *pbmStepExecutor) uncheckedAgents(ctx context.Context, params pbmParams, agents []pbmAgent) (pbmStepRef, error) {
	names := make([]pbmKnownName, 0, len(params.Members))
	for _, member := range params.Members {
		if member.HostStep {
			names = append(names, pbmKnownName{host: member.Host, serviceID: member.ServiceID})
		}
	}
	rows, err := e.db.Query("SELECT c.origin, COALESCE(m.host, ''), COALESCE(m.service_id, '') FROM om_clusters c "+
		"LEFT JOIN om_cluster_members m ON m.cluster_id = c.id AND m.removed_at IS NULL AND m.is_arbiter WHERE c.id = $1",
		params.ClusterID)
	if err != nil {
		return pbmStepRef{}, fmt.Errorf("%s %s: failed to read the cluster's arbiters: %w", e.op.Kind, e.op.ID, err)
	}
	defer rows.Close() //nolint:errcheck
	var origin models.OmClusterOrigin
	for rows.Next() {
		arbiter := pbmKnownName{arbiter: true}
		err = rows.Scan(&origin, &arbiter.host, &arbiter.serviceID)
		if err != nil {
			return pbmStepRef{}, fmt.Errorf("%s %s: failed to read the cluster's arbiters: %w", e.op.Kind, e.op.ID, err)
		}
		if arbiter.host != "" {
			names = append(names, arbiter)
		}
	}
	err = rows.Err()
	if err != nil {
		return pbmStepRef{}, fmt.Errorf("%s %s: failed to read the cluster's arbiters: %w", e.op.Kind, e.op.ID, err)
	}
	endpoints := e.memberEndpoints(ctx, names)
	exact, hosts := make(map[string]bool), make(map[string]bool)
	inexact := false
	for _, name := range names {
		switch {
		case endpoints[name.serviceID] != "":
			exact[strings.ToLower(endpoints[name.serviceID])] = true
		case hostWithoutPort(name.host) != name.host:
			exact[strings.ToLower(name.host)] = true
		case name.arbiter || origin == models.OmClusterInstalled:
			hosts[pbmHostKey(name.host)] = true
		default:
			inexact = true
		}
	}
	oldest := e.oldestAgentDocument()
	var nodes []string
	for _, agent := range agents {
		if agent.ReplicaSet != params.ReplicaSetName || agent.HeartbeatAge > oldest ||
			exact[strings.ToLower(agent.Node)] || hosts[pbmHostKey(agent.Node)] {
			continue
		}
		node := cmp.Or(agentNode(agent.Node), "a host PMM cannot name")
		if !slices.Contains(nodes, node) {
			nodes = append(nodes, node)
		}
	}
	switch {
	case len(nodes) == 0:
		return pbmStepRef{}, nil
	case inexact:
		return pbmStepRef{Reason: pbmReasonStorageAgentUnmatched, Nodes: nodes}, nil
	default:
		return pbmStepRef{Reason: pbmReasonStorageMembersUnchecked, Nodes: nodes}, nil
	}
}

// pbmKnownName is a member PMM checks or a known arbiter: the host PMM stores for it and its service, if any.
type pbmKnownName struct {
	host      string
	serviceID string
	arbiter   bool
}

// memberEndpoints returns the host:port each service's exporter reports the replica set knows its member by, keyed
// by service id; a service without that metric is left out.
func (e *pbmStepExecutor) memberEndpoints(ctx context.Context, names []pbmKnownName) map[string]string {
	endpoints := make(map[string]string)
	serviceIDs := make([]string, 0, len(names))
	for _, name := range names {
		if name.serviceID != "" {
			serviceIDs = append(serviceIDs, name.serviceID)
		}
	}
	if e.metrics == nil || len(serviceIDs) == 0 {
		return endpoints
	}
	facts, err := e.metrics.ServiceMetricsFacts(ctx, serviceIDs)
	if err != nil {
		return endpoints
	}
	for serviceID, fields := range facts {
		endpoint, _ := fields[fieldEndpoint].(string)
		if hostWithoutPort(endpoint) != endpoint {
			endpoints[serviceID] = endpoint
		}
	}
	return endpoints
}

// pbmHostKey returns the host of a member or agent name, without its port or IPv6 brackets, lowercased.
func pbmHostKey(name string) string {
	return strings.ToLower(strings.Trim(hostWithoutPort(name), "[]"))
}

// oldestAgentDocument returns the heartbeat age, in seconds, past which an agent document predates the operation,
// with the heartbeat limit as slack for the clocks.
func (e *pbmStepExecutor) oldestAgentDocument() float64 {
	if e.op.StartedAt == nil {
		return math.MaxFloat64
	}
	return time.Since(*e.op.StartedAt).Seconds() + pbmAgentMaxHeartbeatAge
}

// verifyTargets orders the members agent reads rotate over with the primary the user step reached last, so a
// read prefers a secondary.
func (e *pbmStepExecutor) verifyTargets(params pbmParams, members []pbmMember) ([]pbmMember, error) {
	var result []byte
	err := e.db.QueryRow(
		"SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 AND status = $3 ORDER BY attempt DESC LIMIT 1",
		e.op.ID, pbmCreateUserStep, models.OmStepSucceeded).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return members, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the user step: %w", e.op.Kind, e.op.ID, err)
	}
	if len(result) == 0 {
		return members, nil
	}
	var userRef pbmStepRef
	err = json.Unmarshal(result, &userRef)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the user step's reference: %w", e.op.Kind, e.op.ID, err)
	}
	if userRef.MemberIndex >= len(params.Members) {
		return members, nil
	}
	primary := params.Members[userRef.MemberIndex].MemberID
	ordered := make([]pbmMember, 0, len(members))
	for _, member := range members {
		if member.MemberID != primary {
			ordered = append(ordered, member)
		}
	}
	for _, member := range members {
		if member.MemberID == primary {
			ordered = append(ordered, member)
		}
	}
	return ordered, nil
}

// verifyNotReady returns why a finished agents read does not pass verify, with no reason when it does.
func verifyNotReady(
	result StepResultKind, encoded []byte, finished *pbmHostStepResult, params pbmParams, expected int, oldest float64,
) pbmStepRef {
	if result != StepResultOk {
		var failed pbmStepRef
		_ = json.Unmarshal(encoded, &failed)
		if failed.Reason == "" {
			return pbmStepRef{Reason: pbmReasonAgentsNotReady}
		}
		return pbmStepRef{Reason: failed.Reason}
	}
	var agents []pbmAgent
	if finished != nil {
		agents = finished.Agents
	}
	return agentsNotReady(agents, params.ReplicaSetName, expected, params.PbmVersion, oldest)
}

// agentsNotReady returns why the replica set's agents fall short of expected or are not all up at the version, or
// no reason when they pass, reading only documents no older than oldest seconds.
func agentsNotReady(agents []pbmAgent, replicaSet string, expected int, version string, oldest float64) pbmStepRef {
	counted := 0
	for _, agent := range agents {
		// A document older than the operation is a former agent's: pbm.uninstall leaves one per agent.
		if agent.ReplicaSet != replicaSet || agent.HeartbeatAge > oldest {
			continue
		}
		counted++
		reason := ""
		switch {
		case agent.HeartbeatAge > pbmAgentMaxHeartbeatAge:
			reason = pbmReasonAgentStale
		case !agent.PbmsOK || !agent.NodesOK:
			reason = pbmReasonAgentUnconnected
		case agent.Version != version:
			reason = pbmReasonAgentVersion
		}
		if reason != "" {
			return pbmStepRef{Reason: reason, Agent: agentNode(agent.Node)}
		}
	}
	if counted < expected {
		return pbmStepRef{Reason: pbmReasonAgentsMissing, Reported: counted, Expected: expected}
	}
	return pbmStepRef{}
}

// agentNode returns the host:port an agent document names when it has that form, else empty.
func agentNode(node string) string {
	if !pbmAgentNode.MatchString(node) {
		return ""
	}
	return node
}

// submit sends a host step for the member and keeps the submission as the step reference.
func (e *pbmStepExecutor) submit(
	ctx context.Context, req extensionsPbmHostStepRequest, idempotencyKey string, epoch int64, member pbmMember, ref pbmStepRef,
	targets int, secrets ...string,
) (StepResultKind, []byte, error) {
	resp, err := e.sendHostStep(ctx, req, idempotencyKey, epoch, member)
	if status.Code(err) == codes.Aborted {
		ref.MayHaveReached = ref.MayHaveReached || req.StepKind == pbmHostStepConfigApply
		kind, first := ref.conflicted(time.Now().UTC())
		if first {
			e.l.WithField("operation_id", e.op.ID).WithError(withoutSecrets(err, secrets...)).Warnf("PMM Extensions did not take %s", req.StepKind)
		}
		return pbmStepResult(kind, ref)
	}
	if err != nil {
		return "", nil, withoutSecrets(err, secrets...)
	}
	if resp.Refusal != nil && resp.Refusal.Reason == hostStepRefusalTargetUnavailable {
		// Another member may take the step; SendLost still tells of an earlier send.
		ref.MayHaveReached = false
		anyMember := slices.Contains(pbmAnyMemberSteps, req.StepKind) || (req.StepKind == pbmHostStepConfigApply && !ref.Sealed)
		return refusedTarget(ref, targets, anyMember, time.Now().UTC())
	}
	if resp.Refusal != nil {
		ref.Reason = reasonCode(&resp.Refusal.Reason)
		return pbmStepResult(refusalResult(resp.Refusal.Kind), ref)
	}
	if resp.SubmissionID != nil {
		ref.SubmissionID = *resp.SubmissionID
	}
	ref.MayHaveReached = req.StepKind == pbmHostStepConfigApply
	ref.Refused, ref.RefusedAt, ref.LastRefusal, ref.Reason = 0, nil, nil, ""
	return pbmStepResult(StepResultTimedOut, ref)
}

// sendHostStep sends a host step to the member with its measured elevation, read here unless the request has it.
func (e *pbmStepExecutor) sendHostStep(
	ctx context.Context, req extensionsPbmHostStepRequest, idempotencyKey string, epoch int64, member pbmMember,
) (*extensionsHostStepResponse, error) {
	if req.Measured == "" {
		measured, err := e.measuredElevation(ctx, member.MemberID)
		if err != nil {
			return nil, err
		}
		req.Measured = measured
	}
	req.RunID = e.op.ID
	req.Kind = e.op.Kind
	req.CatalogueVersion = e.op.KindVersion
	req.IdempotencyKey = idempotencyKey
	req.Epoch = epoch
	req.NodeID = member.NodeID
	req.Target = member.ExecutorHost
	return e.backup.dispatchHostStep(ctx, req)
}

// conflicted counts a send that PMM Extensions answered with a conflict, which may have come after they submitted it, and reports whether
// it is the first: it is tried again for pbmRefusalWindow, as a new leader may be taking over, then the step is blocked.
func (ref *pbmStepRef) conflicted(now time.Time) (StepResultKind, bool) {
	first := ref.Reason != pbmReasonDispatchRefused || ref.LastRefusal == nil || now.Sub(*ref.LastRefusal) > pbmRefusalGap
	if first {
		ref.Refused, ref.RefusedAt = 0, &now
	}
	ref.Refused++
	ref.LastRefusal, ref.Reason = &now, pbmReasonDispatchRefused
	if now.Sub(*ref.RefusedAt) >= pbmRefusalWindow {
		return StepResultBlocked, first
	}
	return StepResultTimedOut, first
}

// refusedTarget re-probes a step om_backup refused for a pmm-agent that is not connected, moving a read on to its
// next target, and blocks it once each target refused and the refusals have lasted pbmRefusalWindow without a gap.
func refusedTarget(ref pbmStepRef, targets int, anyMember bool, now time.Time) (StepResultKind, []byte, error) {
	if ref.Reason == pbmReasonDispatchRefused || ref.LastRefusal == nil || now.Sub(*ref.LastRefusal) > pbmRefusalGap {
		ref.Refused, ref.RefusedAt = 0, &now
	}
	ref.Refused++
	ref.LastRefusal = &now
	ref.Reason = hostStepRefusalTargetUnavailable
	if ref.Refused >= targets && now.Sub(*ref.RefusedAt) >= pbmRefusalWindow {
		if anyMember {
			ref.Reason = pbmReasonNoAgentConnected
		}
		return pbmStepResult(StepResultBlocked, ref)
	}
	if targets > 1 {
		ref.Dispatch++
	}
	return pbmStepResult(StepResultTimedOut, ref)
}

// observe reads a submission's outcome and maps it: ok succeeds, blocked blocks, in-flight re-probes, and failed
// or gone fails; it also returns the step's finished result, when om_backup sent one.
func (e *pbmStepExecutor) observe(ctx context.Context, ref pbmStepRef, secrets ...string) (StepResultKind, []byte, *pbmHostStepResult, error) {
	result, reason, finished, err := e.observeSubmission(ctx, ref.SubmissionID, secrets...)
	if err != nil {
		return "", nil, nil, err
	}
	ref.Reason = reason
	kind, encoded, err := pbmStepResult(result, ref)
	return kind, encoded, finished, err
}

// observeSubmission reads a submission's outcome, its reason and its finished result, when om_backup sent one.
func (e *pbmStepExecutor) observeSubmission(
	ctx context.Context, submissionID string, secrets ...string,
) (StepResultKind, string, *pbmHostStepResult, error) {
	kind, reason, obs, err := e.readSubmission(ctx, submissionID, secrets...)
	if err != nil {
		return "", "", nil, err
	}
	return kind, reason, obs.Result, nil
}

// readSubmission reads a submission's outcome, its reason and all that om_backup says of it.
func (e *pbmStepExecutor) readSubmission(
	ctx context.Context, submissionID string, secrets ...string,
) (StepResultKind, string, *extensionsPbmHostStepObservation, error) {
	obs, err := e.backup.observeHostStep(ctx, submissionID)
	if err != nil {
		return "", "", nil, withoutSecrets(err, secrets...)
	}
	reason := reasonCode(obs.Reason)
	switch obs.Status {
	case hostStepObserveOk:
		return StepResultOk, reason, obs, nil
	case hostStepObserveBlocked:
		return StepResultBlocked, reason, obs, nil
	case hostStepObserveInFlight:
		return StepResultTimedOut, reason, obs, nil
	case hostStepObserveGone:
		reason = cmp.Or(reason, pbmReasonStepLost)
	}
	return StepResultFailed, reason, obs, nil
}

// pbmStepResult pairs a typed result with the dispatch reference stored on the step.
func pbmStepResult(kind StepResultKind, ref pbmStepRef) (StepResultKind, []byte, error) {
	encoded, err := json.Marshal(ref)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode the step reference: %w", err)
	}
	return kind, encoded, nil
}

// readDispatch returns this dispatch's step row and the reference in it.
func (e *pbmStepExecutor) readDispatch(idempotencyKey string) (*models.OmOperationStep, pbmStepRef, error) {
	var ref pbmStepRef
	step, err := e.dispatchStep(idempotencyKey)
	if err != nil || len(step.Result) == 0 {
		return step, ref, err
	}
	err = json.Unmarshal(step.Result, &ref)
	if err != nil {
		return nil, ref, fmt.Errorf("%s %s: failed to read the step reference: %w", e.op.Kind, e.op.ID, err)
	}
	return step, ref, nil
}

// dispatchStep reads this dispatch's step row, which holds the leader epoch and the reference a prior probe stored.
func (e *pbmStepExecutor) dispatchStep(idempotencyKey string) (*models.OmOperationStep, error) {
	row, err := e.db.SelectOneFrom(models.OmOperationStepTable, "WHERE idempotency_key = $1", idempotencyKey)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the dispatch step: %w", e.op.Kind, e.op.ID, err)
	}
	return row.(*models.OmOperationStep), nil //nolint:forcetypeassert
}

// automationPassword returns the automation user's password, which every user step authenticates with.
func (e *pbmStepExecutor) automationPassword(params pbmParams) (string, error) {
	return e.secretPayload(params.AutomationSecretID)
}

// pbmUserPassword returns the agent user's password, which the create-user step sets and the install step writes
// into the connection file.
func (e *pbmStepExecutor) pbmUserPassword(params pbmParams) (string, error) {
	return e.secretPayload(params.PbmSecretID)
}

// scrubPassword returns the agent user's password to scrub from what a step returns, or empty once it is gone.
func (e *pbmStepExecutor) scrubPassword(params pbmParams) (string, error) {
	if params.PbmSecretID == "" {
		return "", nil
	}
	password, err := e.secretPayload(params.PbmSecretID)
	if errors.Is(err, models.ErrNotFound) {
		return "", nil
	}
	return password, err
}

// secretPayload returns a cluster secret the plan names, decrypted on read.
func (e *pbmStepExecutor) secretPayload(secretID string) (string, error) {
	if secretID == "" {
		return "", fmt.Errorf("%s %s: a secret the plan needs is not set", e.op.Kind, e.op.ID)
	}
	secret, err := models.FindOmSecretByID(e.db.Querier, secretID)
	if err != nil {
		return "", fmt.Errorf("%s %s: failed to read a secret the plan needs: %w", e.op.Kind, e.op.ID, err)
	}
	return string(secret.Payload), nil
}

// measuredElevation reads the member's current elevation from the operation's readiness scan, or none when no
// fact is present, so om_backup's privilege gate refuses rather than assumes root.
func (e *pbmStepExecutor) measuredElevation(ctx context.Context, memberID string) (string, error) {
	profile := checkProfile(e.op)
	if e.op.Kind == pbmUninstallKind {
		// The check covers the members the uninstall steps on, while PBM's records are cleaned through any.
		member, _ := pbmMemberByID(pbmParamsOf(e.op), memberID)
		if !member.HostStep {
			profile = scanProfileManaged
		}
	}
	facts, _, err := e.reader.Observation(ctx, subjectKindMember, memberID, profile)
	if err != nil {
		return "", fmt.Errorf("%s %s: failed to read the elevation of member %s: %w", e.op.Kind, e.op.ID, memberID, err)
	}
	elevation, ok := facts[factAgentElevation].(string)
	if !ok || elevation == "" {
		return elevationNone, nil
	}
	return elevation, nil
}

// inTransaction runs fn in its own transaction, for the item writes around a dispatch.
func (e *pbmStepExecutor) inTransaction(ctx context.Context, fn func(tx *reform.TX) error) error {
	return e.db.InTransactionContext(ctx, nil, fn)
}

// pbmMemberByID finds a sealed member by its member id.
func pbmMemberByID(params pbmParams, memberID string) (pbmMember, bool) {
	for _, member := range params.Members {
		if member.MemberID == memberID {
			return member, true
		}
	}
	return pbmMember{}, false
}

// connectionStringCredentials matches the user and password part of a MongoDB connection string.
var connectionStringCredentials = regexp.MustCompile(`(?i)(mongodb(?:\+srv)?://)[^@/\s]*@`)

// truncatedConnectionString matches a connection string the text ends in before its user part closes.
var truncatedConnectionString = regexp.MustCompile(`(?i)(mongodb(?:\+srv)?://)[^@/\s]*$`)

// scrubSecrets removes the given secrets, as written, as JSON escapes them and in base64, and any connection-string credentials
// from text a host step returned.
func scrubSecrets(text string, secrets ...string) string {
	forms := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret != "" {
			forms = append(forms, secretForms(secret)...)
		}
	}
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	for _, form := range forms {
		text = strings.ReplaceAll(text, form, "[redacted]")
	}
	text = connectionStringCredentials.ReplaceAllString(text, "${1}[redacted]@")
	return truncatedConnectionString.ReplaceAllString(text, "${1}[redacted]")
}

// secretForms returns a secret as written, in base64 and as JSON encoders escape it: with or without HTML and non-ASCII
// escapes, an escaped slash, and lower or upper case hex.
func secretForms(secret string) []string {
	choices, hexes := []bool{false, true}, []string{`\u%04x`, `\u%04X`}
	forms := make([]string, 0, 1+len(choices)*len(choices)*len(choices)*len(hexes))
	forms = append(forms, secret)
	forms = append(forms, base64Forms(secret)...)
	for _, html := range choices {
		for _, ascii := range choices {
			for _, slash := range choices {
				for _, hex := range hexes {
					forms = append(forms, jsonEscaped(secret, html, ascii, slash, hex))
				}
			}
		}
	}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// base64Forms returns what base64 of any text that holds the secret has of it, whichever of the three positions it starts at;
// the characters shared with its neighbors are left out, and a secret too short to be told from other text has no form.
func base64Forms(secret string) []string {
	const shortest = 8
	if len(secret) < shortest {
		return nil
	}
	var forms []string
	for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		for offset, first := range []int{0, 2, 3} {
			encoded := encoding.EncodeToString(append(make([]byte, offset), secret...))
			// From the first character that only the secret decides to the last one.
			forms = append(forms, encoded[first:(offset+len(secret))*8/6])
		}
	}
	return forms
}

// jsonEscaped returns s as it reads inside a JSON string with the given escapes.
func jsonEscaped(s string, html, ascii, slash bool, hex string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || (slash && r == '/'):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < ' ' || r == '\u2028' || r == '\u2029' || (html && strings.ContainsRune("<>&", r)) || (ascii && r >= utf8.RuneSelf):
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, hex, unit)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// withoutSecrets returns err with the secrets scrubbed from its message, keeping its gRPC code.
func withoutSecrets(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	st := status.Convert(err)
	scrubbed := status.Error(st.Code(), scrubSecrets(st.Message(), secrets...))
	if _, unsent := errors.AsType[*unsentError](err); unsent {
		return &unsentError{err: scrubbed}
	}
	return scrubbed
}

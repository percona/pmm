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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// What a pbm_storage_key step does with the typed storage key on a member's host.
const (
	storageKeyPut    = "put"
	storageKeyRemove = "remove"
	// It removes all but the key in use.
	storageKeyTidy = "tidy"
)

// What a pbm_storage_key step did.
const (
	storageKeyStored    = "stored"
	storageKeyUnchanged = "unchanged"
	storageKeyRemoved   = "removed"
	storageKeyTidied    = "tidied"
)

// What became of the key a pbm_storage_key step replaced, when it did not succeed.
const (
	previousKeyNone            = "none"
	previousKeyRestored        = "restored"
	previousKeyRestoredRefused = "restored_refused"
	previousKeyNotRestored     = "not_restored"
)

// previousKeyStates are the states of a replaced key that a failure names.
var previousKeyStates = []string{previousKeyRestored, previousKeyRestoredRefused, previousKeyNotRestored}

// Reasons a pbm_storage_key step ends with: om_backup names all but the last two, which pmm-managed names before a dispatch.
const (
	pbmReasonKeyRefused     = "storage_key_refused"
	pbmReasonKeyOverridden  = "storage_key_overridden"
	pbmReasonKeyUnproven    = "storage_key_unproven"
	pbmReasonKeyUndecided   = "storage_key_undecided"
	pbmReasonKeyLeftover    = "storage_key_leftover"
	pbmReasonPutBackFailed  = "put_back_failed"
	pbmReasonWriteFailed    = "write_failed"
	pbmReasonSystemdTooOld  = "systemd_too_old"
	pbmReasonRestoreWaiting = "restore_waiting"
	pbmReasonAgentNotNew    = "agent_not_restarted"
	pbmReasonNoCredentials  = "no_credentials"
	pbmReasonStepRunning    = "step_running"
	pbmReasonSuperseded     = "superseded"
	pbmReasonKeyRefMissing  = "key_ref_missing"
	pbmReasonKeyInvalid     = "storage_key_invalid"
)

// pbmReasonSystemdUnknown refuses a typed key for a member whose systemd version PMM could not read.
const pbmReasonSystemdUnknown = "systemd_unknown"

// pbmOldestSystemd is the oldest systemd that gives pbm-agent a copy of the storage key of its own.
const pbmOldestSystemd = 247

// pbmStorageKeyStepLimit is how long om_backup lets a storage key step run, the return to the previous key included.
const pbmStorageKeyStepLimit = 10 * time.Minute

// pbmSystemdTooOldText is the text of pbmReasonSystemdTooOld.
const pbmSystemdTooOldText = "systemd is too old for storage keys typed in PMM; give the host its own keys or a role"

// pbmSystemdUnknownText is the text of pbmReasonSystemdUnknown.
const pbmSystemdUnknownText = "PMM could not read the systemd version, which must be 247 or newer for storage keys typed in PMM; " +
	"check that systemd runs there, then try again"

// pbmKeyPlan is what an operation does with the storage key on the members, one after the other; it names the key by the id
// of its om_secrets row only.
type pbmKeyPlan struct {
	Action string `json:"action"`
	KeyRef string `json:"key_ref,omitempty"`
	// Scope is where the key was typed, the only scope it is read from.
	Scope     models.OmSettingSource `json:"scope,omitempty"`
	StorageID string                 `json:"storage_id,omitempty"`
	// Check says that PBM's applied configuration already names this storage without a key, so the configuration stays as it is
	// and each member's agent proves its access as it starts.
	Check bool `json:"check,omitempty"`
	// Members are the ids of the stepped members, the primary last.
	Members []string `json:"members"`
}

// pbmConfigureReads is what a configure's trigger read before it seals its plan: PBM's configuration on the cluster, unknown
// when nil, whether PBM needs to read the storage again, and the member the replica set had as its primary, if any.
type pbmConfigureReads struct {
	config        map[string]any
	resync        bool
	primaryMember string
	// cleanUp says that the configure only removes what an earlier change of the storage key left, where scans, by member id, or
	// PMM's records show it.
	cleanUp bool
	scans   map[string]hostStorageKey
}

// storageKeyResult is what a pbm_storage_key step did, the key in place after it and what became of the one before.
type storageKeyResult struct {
	Result   string `json:"result"`
	KeyRef   string `json:"key_ref"`
	Previous string `json:"previous"`
	// NoKeyFiles says that the step looked for every file of a key as its last act and found none.
	NoKeyFiles bool `json:"no_key_files"`
}

// pbmPutsKey reports whether an operation puts a typed storage key on its members.
func pbmPutsKey(params pbmParams) bool {
	return params.Keys != nil && params.Keys.Action == storageKeyPut
}

// pbmCleansUpKeys reports whether an operation only removes what an earlier change of the storage key left on its members.
func pbmCleansUpKeys(params pbmParams) bool {
	return params.Keys != nil && params.Keys.Action == storageKeyTidy
}

// pbmAppliesConfig reports whether a configure writes PBM's configuration; a change of the key alone does not, as that makes
// PBM read the storage again, which clears its records of logical restores.
func pbmAppliesConfig(params pbmParams) bool {
	return params.Keys == nil || !params.Keys.Check
}

// pbmChangeStep returns the step a configure's last change to PBM's settings is made by.
func pbmChangeStep(params pbmParams) string {
	if pbmAppliesConfig(params) {
		return pbmConfigApplyStep
	}
	return pbmStorageKeyStep
}

// pbmKeySteps returns the storage key step of each member in the plan's order.
func pbmKeySteps(params pbmParams) []StepPlan {
	if params.Keys == nil {
		return nil
	}
	plans := make([]StepPlan, 0, len(params.Keys.Members))
	for _, memberID := range params.Keys.Members {
		plans = append(plans, StepPlan{
			Phase: pbmMemberPhase, Step: pbmStorageKeyStep, TargetKind: models.OmStepTargetMember, TargetID: memberID,
		})
	}
	return plans
}

// pbmStorageID names an S3 storage by a hash of the fields that place it, so a host can tell the same storage from another.
func pbmStorageID(document map[string]any) string {
	place := map[string]any{}
	for _, key := range []string{
		"storage.type", "storage.s3.endpointUrl", "storage.s3.region", "storage.s3.bucket", "storage.s3.prefix", "storage.s3.forcePathStyle",
	} {
		place[key] = pbmLeaf(document, key)
	}
	sum := sha256.Sum256(encodeJSON(place))
	return hex.EncodeToString(sum[:])
}

// planStorageKeys returns what a configure of the rendered configuration does with the storage keys on the members, or nil when
// it has nothing to do with them.
func planStorageKeys(
	tx *reform.TX, params pbmParams, rendered pbmRendered, scope models.OmSettingSource, reads pbmConfigureReads,
) (*pbmKeyPlan, error) {
	state, err := currentAcceptedState(tx.Querier, params.ClusterID)
	if err != nil {
		return nil, err
	}
	var applied *models.AcceptedBackupConfig
	if state != nil {
		applied = state.Backup.Config
	}
	unsettled, err := unsettledConfigs(tx.Querier, params.ClusterID, applied, nil)
	if err != nil {
		return nil, err
	}
	if reads.cleanUp {
		return planStorageKeyCleanUp(tx.Querier, params, rendered, applied, unsettled, reads)
	}
	plan := &pbmKeyPlan{Action: storageKeyPut, KeyRef: rendered.KeyRef, Scope: scope}
	if rendered.KeyRef == "" {
		placed, err := storageKeyMayBeOn(tx.Querier, params.ClusterID, params.Members)
		if err != nil || !placed {
			return nil, err
		}
		plan = &pbmKeyPlan{Action: storageKeyRemove}
	}
	if plan.Action == storageKeyPut {
		held, err := pbmConfigHeldKey(tx.Querier, params.ClusterID, rendered.KeyRef)
		if err != nil {
			return nil, err
		}
		if held {
			return nil, status.Error(codes.FailedPrecondition, "PBM's configuration in the cluster's database holds this storage key; "+
				"create a new key at the storage provider and type it in PMM")
		}
	}
	inS3 := pbmLeaf(rendered.Document, "storage.type") == storageTypeS3
	// A configure that changes nothing has PBM read the storage again, which also ends an operation of PBM's that stalled.
	unchanged := applied != nil && plan.Action == storageKeyPut && plan.KeyRef == applied.KeyRef
	if inS3 && !unchanged && !reads.resync {
		plan.Check, err = pbmConfigInPlace(applied, unsettled, rendered, reads.config)
		if err != nil {
			return nil, err
		}
	}
	if inS3 && (plan.Action == storageKeyPut || plan.Check) {
		plan.StorageID = pbmStorageID(rendered.Document)
	}
	plan.Members = stepMembersPrimaryLast(params, reads.primaryMember)
	return plan, nil
}

// stepMembersPrimaryLast returns the ids of the members whose host step runs, the primary last.
func stepMembersPrimaryLast(params pbmParams, primaryMember string) []string {
	var ids []string
	for _, member := range params.Members {
		if member.HostStep && member.MemberID != primaryMember {
			ids = append(ids, member.MemberID)
		}
	}
	primary, ok := pbmMemberByID(params, primaryMember)
	if ok && primary.HostStep {
		ids = append(ids, primary.MemberID)
	}
	return ids
}

// planStorageKeyCleanUp returns the plan that removes a replaced storage key from the members that still have one, which needs the
// key in use to be the one the applied settings name.
func planStorageKeyCleanUp(
	q *reform.Querier, params pbmParams, rendered pbmRendered, applied *models.AcceptedBackupConfig, unsettled []models.AcceptedBackupConfig,
	reads pbmConfigureReads,
) (*pbmKeyPlan, error) {
	version, err := rendered.version()
	if err != nil {
		return nil, err
	}
	store, err := readStorageKeyStore(q)
	if err != nil {
		return nil, err
	}
	key, err := readClusterStorageKey(q, store, params.ClusterID, applied, reads.scans, time.Now())
	if err != nil {
		return nil, err
	}
	if !key.settled(applied, version, unsettled) {
		return nil, status.Error(codes.FailedPrecondition, "a replaced storage key can be removed only once the backup settings are applied; "+
			"apply them, which removes it too")
	}
	left := key.withReplacedKey()
	plan := &pbmKeyPlan{Action: storageKeyTidy, StorageID: pbmStorageID(rendered.Document), Check: true}
	for _, memberID := range stepMembersPrimaryLast(params, reads.primaryMember) {
		if slices.Contains(left, memberID) {
			plan.Members = append(plan.Members, memberID)
		}
	}
	if len(plan.Members) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "no member has a replaced storage key that PMM can remove")
	}
	return plan, nil
}

// pbmConfigHeldKey reports whether a configuration PMM ever sent to PBM on the cluster held the key, since what PBM stored stays in
// the cluster's database and its backups.
func pbmConfigHeldKey(q *reform.Querier, clusterID, keyRef string) (bool, error) {
	var held bool
	err := q.QueryRow(
		"SELECT EXISTS (SELECT 1 FROM om_cluster_states s WHERE s.cluster_id = $3 "+
			"AND jsonb_path_exists(s.document, '$.backup.config.secret_ids.* ? (@ == $key)', jsonb_build_object('key', $4::text))) "+
			"OR EXISTS (SELECT 1 FROM om_operations o WHERE o.cluster_id = $3 AND o.kind = $1 "+
			"AND jsonb_path_exists(o.params, '$.configure.desired.secret_ids.* ? (@ == $key)', jsonb_build_object('key', $4::text)) "+
			"AND "+configureMayHaveReached+")",
		pbmConfigureKind, pbmConfigApplyStep, clusterID, keyRef).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("failed to read the storage keys PBM's configuration held: %w", err)
	}
	return held, nil
}

// pbmNeedsResync reports whether a cluster read names a running or stalled operation of PBM's or a storage that PBM is not known
// to have initialized.
func pbmNeedsResync(facts map[string]any) bool {
	notInitialized, reported := facts[factPbmClusterStorageNotInitialized]
	return facts[factPbmClusterRunning] != nil || (reported && notInitialized != false)
}

// pbmConfigInPlace reports whether PBM is known to have the rendered configuration: PMM applied it last, without storage keys,
// nothing since may have changed it and the last read shows it.
func pbmConfigInPlace(
	applied *models.AcceptedBackupConfig, unsettled []models.AcceptedBackupConfig, rendered pbmRendered, config map[string]any,
) (bool, error) {
	if applied == nil || len(applied.SecretIDs) > 0 || len(unsettled) > 0 || config == nil {
		return false, nil
	}
	want, err := rendered.observable()
	if err != nil || applied.Observable != want {
		return false, err
	}
	observed, err := pbmObservedDigest(rendered.Catalogue, config)
	return observed == want, err
}

// readPbmConfigure reads what a configure's plan depends on beside the database; a failed read leaves its part unknown, and
// the plan then writes the configuration or takes the members in their order.
func (s *Service) readPbmConfigure(ctx context.Context, clusterID string) pbmConfigureReads {
	var reads pbmConfigureReads
	l := s.l.WithField("cluster_id", clusterID)
	if s.pbmFactReader != nil {
		facts, _, err := s.pbmFactReader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
		if err != nil {
			l.WithError(err).Warn("failed to read PBM's configuration; the configure applies it again")
		}
		if factString(facts, factPbmClusterState) == pbmStateRead {
			reads.config, _ = facts[factPbmClusterConfig].(map[string]any)
			reads.resync = pbmNeedsResync(facts)
		}
	}
	reads.primaryMember = s.primaryMember(ctx, clusterID)
	return reads
}

// primaryMember returns the member the replica set had as its primary, or empty when that is not known.
func (s *Service) primaryMember(ctx context.Context, clusterID string) string {
	members, err := pbmCandidateMembers(s.db.Querier, clusterID)
	if err != nil || s.vmClient == nil {
		return ""
	}
	serviceIDs := make([]string, 0, len(members))
	for _, member := range members {
		serviceIDs = append(serviceIDs, *member.ServiceID)
	}
	states, err := s.ServiceMetricsFacts(ctx, serviceIDs)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read the members' states; the members are taken in order")
		return ""
	}
	for _, member := range members {
		if state, _ := states[*member.ServiceID][fieldState].(string); state == memberStatePrimary {
			return member.ID
		}
	}
	return ""
}

// confirmedStorageKey reads the key a plan puts on the members by the id that was confirmed, or returns why it cannot; it never
// takes the scope's current key in its place.
func (e *pbmStepExecutor) confirmedStorageKey(ctx context.Context, params pbmParams) (storageKeys, string, error) {
	var keys storageKeys
	var reason string
	err := e.inTransaction(ctx, func(tx *reform.TX) error {
		target, ok, err := models.OmSourceTarget(tx.Querier, params.ClusterID, params.Keys.Scope)
		if err != nil {
			return err
		}
		if !ok {
			reason = pbmReasonKeyRefMissing
			return nil
		}
		err = models.LockOmSettingScope(tx.Querier, target)
		if err != nil {
			return err
		}
		creds, err := readBackupStorageCredentials(tx.Querier, e.settings, target, params.Keys.KeyRef)
		switch {
		case errors.Is(err, errStoredKeysClosed):
			reason = backupTypedKeysClosed
			return nil
		case errors.Is(err, errStoredKeysInvalid):
			reason = pbmReasonKeyInvalid
			return nil
		case errors.Is(err, models.ErrNotFound), errors.Is(err, models.ErrOmSettingSecretScope):
			reason = pbmReasonKeyRefMissing
			return nil
		case err != nil:
			return err
		}
		keys = creds.keyValues()
		return nil
	})
	return keys, reason, err
}

// runMemberStorageKeyStep runs the storage key step of the plan's member with the id.
func (e *pbmStepExecutor) runMemberStorageKeyStep(
	ctx context.Context, step *models.OmOperationStep, params pbmParams, memberID string, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	member, ok := pbmMemberByID(params, memberID)
	if !ok || params.Keys == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed storage key plan for member %s", e.op.Kind, e.op.ID, memberID)
	}
	return e.runStorageKeyStep(ctx, step, params, member, ref)
}

// runStorageKeyStep puts the confirmed key on one member's host, removes PMM's key from it or tidies up beside the key in
// use, and has pbm-agent restarted there.
func (e *pbmStepExecutor) runStorageKeyStep(
	ctx context.Context, step *models.OmOperationStep, params pbmParams, member pbmMember, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	password, err := e.scrubPassword(params)
	if err != nil {
		return "", nil, err
	}
	secrets := []string{password}
	var secret *string
	if params.Keys.Action == storageKeyPut {
		keys, reason, err := e.confirmedStorageKey(ctx, params)
		if err != nil {
			return "", nil, fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
		}
		switch {
		case reason != "" && ref.SubmissionID == "":
			ref.Reason = reason
			return pbmStepResult(StepResultFailed, ref)
		case reason != "":
			// The key of the step in flight is gone, so no text can be cleared of it.
			return e.finishStorageKeyStep(ctx, step, params, member, ref, true, secrets)
		}
		encoded := string(encodeJSON(backupCredentialsPayload{AccessKeyID: keys.accessKeyID, SecretAccessKey: keys.secretAccessKey}))
		secret, secrets = &encoded, append(secrets, encoded, keys.accessKeyID, keys.secretAccessKey)
	}
	if ref.SubmissionID != "" {
		return e.finishStorageKeyStep(ctx, step, params, member, ref, false, secrets)
	}
	settled, err := settledRestoreCommands(e.db.Querier, params.ClusterID)
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
	}
	var proven string
	err = e.inLiveStep(ctx, step, func(tx *reform.TX) error {
		proven, err = planStorageKeyItems(tx, e.op, params, member)
		return err
	})
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
	}
	ref.MemberIndex = slices.IndexFunc(params.Members, func(m pbmMember) bool { return m.MemberID == member.MemberID })
	req := extensionsPbmHostStepRequest{
		StepKind: pbmHostStepStorageKey,
		Params: extensionsPbmHostStepParams{
			OS: member.OS, Action: params.Keys.Action, KeyRef: params.Keys.KeyRef, StorageID: params.Keys.StorageID,
			ExpectedRef: proven, OperationID: e.op.ID, Check: params.Keys.Check, SettledCommands: settled,
		},
		Secret: secret,
	}
	kind, encoded, err := e.submit(ctx, req, fmt.Sprintf("%s/%d", step.IdempotencyKey, ref.Dispatch), step.Epoch, member, ref, 1, secrets...)
	if isUnknownStep(err) {
		ref.Reason = pbmReasonExtensionsTooOld
		return pbmStepResult(StepResultFailed, ref)
	}
	return kind, encoded, err
}

// inLiveStep runs a transaction that holds the step, unless another attempt or another leader has taken over, when what is known
// here may be older than what is recorded.
func (e *pbmStepExecutor) inLiveStep(ctx context.Context, step *models.OmOperationStep, fn func(tx *reform.TX) error) error {
	return e.inTransaction(ctx, func(tx *reform.TX) error {
		var live bool
		err := tx.QueryRow(
			"SELECT s.epoch = $2 AND s.status = ANY($3) AND NOT EXISTS (SELECT 1 FROM om_operation_steps n WHERE n.operation_id = s.operation_id "+
				"AND n.target_id = s.target_id AND n.phase = s.phase AND n.step = s.step AND n.attempt > s.attempt) "+
				"FROM om_operation_steps s WHERE s.id = $1 FOR UPDATE OF s",
			step.ID, step.Epoch, pq.Array([]models.OmStepStatus{models.OmStepDispatching, models.OmStepRunning, models.OmStepUnknown})).Scan(&live)
		if err != nil {
			return fmt.Errorf("failed to lock step %s: %w", step.ID, err)
		}
		if !live {
			return fmt.Errorf("step %s is no longer the one in flight", step.ID)
		}
		return fn(tx)
	})
}

// finishStorageKeyStep reads the outcome of a member's storage key step; a success that does not name the key asked for is none.
func (e *pbmStepExecutor) finishStorageKeyStep(
	ctx context.Context, step *models.OmOperationStep, params pbmParams, member pbmMember, ref pbmStepRef, keyGone bool, secrets []string,
) (StepResultKind, []byte, error) {
	kind, reason, finished, err := e.observeSubmission(ctx, ref.SubmissionID, secrets...)
	if err != nil && keyGone {
		return "", nil, status.Errorf(status.Code(err), "%s %s: the storage key step could not be observed", e.op.Kind, e.op.ID)
	}
	if err != nil {
		return "", nil, err
	}
	var result *storageKeyResult
	if finished != nil {
		result = finished.StorageKey
	}
	done := kind == StepResultOk && storageKeyDone(params.Keys, result)
	ref.KeyGone = kind == StepResultFailed && storageKeyGone(params.Keys, result, reason)
	if done || kind == StepResultFailed {
		err = e.inLiveStep(ctx, step, func(tx *reform.TX) error {
			err := settleStorageKeyItems(tx, e.op, params, member, result, reason, done || ref.KeyGone)
			if err != nil {
				return err
			}
			return dropStorageKeyIDs(tx.Querier)
		})
		if err != nil {
			return "", nil, fmt.Errorf("%s %s: %w", e.op.Kind, e.op.ID, err)
		}
	}
	if kind == StepResultOk && !done {
		kind, reason = StepResultFailed, pbmReasonInvalidResult
	}
	ref.Reason = reason
	if result != nil && slices.Contains(previousKeyStates, result.Previous) {
		ref.PreviousKey = result.Previous
	}
	return pbmStepResult(kind, ref)
}

// storageKeyDone reports whether a result says that the plan's action is done on the member.
func storageKeyDone(plan *pbmKeyPlan, result *storageKeyResult) bool {
	if result != nil && plan.Action == storageKeyTidy {
		return result.Result == storageKeyTidied && (result.Previous == previousKeyNone || result.Previous == previousKeyRestored)
	}
	if result == nil || result.Previous != previousKeyNone {
		return false
	}
	if plan.Action == storageKeyRemove {
		return result.Result == storageKeyRemoved && result.KeyRef == ""
	}
	return (result.Result == storageKeyStored || result.Result == storageKeyUnchanged) && result.KeyRef == plan.KeyRef
}

// storageKeyGone reports whether a failed removal deleted the key's files and only pbm-agent did not start after it.
func storageKeyGone(plan *pbmKeyPlan, result *storageKeyResult, reason string) bool {
	return plan.Action == storageKeyRemove && !plan.Check && reason == pbmReasonAgentNotNew &&
		result != nil && result.NoKeyFiles && result.KeyRef == "" && result.Previous == previousKeyNone
}

// settledRestoreCommands returns the ids of the cluster's restore commands that no backup agent takes any more: those PBM has
// recorded and those a restore found older than every agent, the latest first.
func settledRestoreCommands(q *reform.Querier, clusterID string) ([]string, error) {
	var encoded []byte
	err := q.QueryRow(
		"SELECT COALESCE(json_agg(id ORDER BY id DESC), '[]') FROM ("+
			"SELECT jsonb_array_elements_text(recorded) AS id FROM om_restore_commands WHERE cluster_id = $1 UNION "+
			"SELECT jsonb_array_elements_text(progress->'settled') FROM om_restores "+
			"WHERE cluster_id = $1 AND jsonb_typeof(progress->'settled') = 'array') settled",
		clusterID).Scan(&encoded)
	if err != nil {
		return nil, fmt.Errorf("failed to read the settled restore commands: %w", err)
	}
	var ids []string
	err = json.Unmarshal(encoded, &ids)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the settled restore commands: %w", err)
	}
	return ids[:min(len(ids), restoreSettledLimit)], nil
}

// storageKeyFailure returns why a storage key step failed on a member and which key the members use after it.
func storageKeyFailure(ref pbmStepRef, kind string, params pbmParams, host string, use storageKeyUse) string {
	put := params.Keys.Action == storageKeyPut
	text := pbmReasonDetail(ref, kind, params)
	switch ref.Reason {
	case pbmReasonKeyRefused:
		text = "the storage refused the new key on " + host
		if !put {
			text = "the storage refused the key or role " + host + " has of its own"
		}
	case pbmReasonStorageUnreachable:
		text = "pbm-agent on " + host + " could not reach the storage"
	case pbmReasonPbmBusy:
		text = "PBM is running another operation on the cluster, so the storage key on " + host + " stays as it is; resume once it has ended"
	case pbmReasonNoCredentials:
		text = "systemd on " + host + " could not load the storage key as a unit credential"
	case pbmReasonAgentNotNew:
		if ref.KeyGone {
			text = "the storage key was removed from " + host + ", but pbm-agent does not run there"
		}
	}
	switch ref.PreviousKey {
	case previousKeyRestored:
		if put && use.allOnFormer {
			return text + "; all members still use the previous key"
		}
		text += "; " + host + " uses the previous key again"
	case previousKeyRestoredRefused:
		text += "; " + host + " has the previous key again, which the storage refuses too"
	case previousKeyNotRestored:
		text += "; pbm-agent on " + host + " has no proven storage key"
	}
	if put && use.onNew > 0 {
		text += fmt.Sprintf("; %d of %d members use the new key", use.onNew, len(params.Keys.Members))
	}
	if put && use.former {
		text += "; do not revoke the old key yet"
	}
	return text
}

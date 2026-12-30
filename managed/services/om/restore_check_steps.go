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
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	goversion "github.com/hashicorp/go-version"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Codes of the findings of a restore check that no other step names.
const (
	restoreFindingGone              = "backup_gone"
	restoreFindingNotRestorable     = "backup_not_restorable"
	restoreFindingIncompatible      = "backup_incompatible"
	restoreFindingPbmError          = "backup_in_error"
	restoreFindingFCV               = "fcv_differs"
	restoreFindingMajor             = "mongodb_major_differs"
	restoreFindingReplicaSet        = "replica_set_missing"
	restoreFindingNoPrimary         = "no_primary"
	restoreFindingMemberDown        = "member_down"
	restoreFindingStorage           = "storage_differs"
	restoreFindingStorageUnread     = "storage_unchecked"
	restoreFindingVersionsUnread    = "versions_unknown"
	restoreFindingWriteBlockUnread  = "write_block_unknown"
	restoreFindingWriteBlockPartial = "write_block_partial"
	restoreFindingSelective         = "selective_unknown"
	restoreFindingTruncated         = "truncated"
	restoreFindingNoManifest        = "no_manifest"
	restoreFindingClients           = "clients_connected"
	restoreFindingClientsUnread     = "clients_unknown"
	restoreFindingNothingNewer      = "restores_nothing_newer"
	restoreFindingFCVChanging       = "fcv_changing"
	restoreFindingNotRead           = "reading_incomplete"
	restoreFindingUnsettled         = "earlier_restore_unsettled"
	restoreFindingExpire            = "documents_expire"
)

// Reasons om_backup could not read what the cluster holds.
const (
	restoreReasonInventoryUnreadable = "inventory_unreadable"
	restoreReasonInventoryTimedOut   = "inventory_timed_out"
)

// restoreListedDifferences bounds how many names of one kind of difference a report lists; it always counts all.
const restoreListedDifferences = 1000

// restoreClientNameLimit is how much of the name a client gives itself a finding shows.
const restoreClientNameLimit = 64

// restoreDatabasesCutText says why a cluster whose list of databases is not complete is not restored.
const restoreDatabasesCutText = "this cluster has more databases than PMM can read, so PMM cannot say which ones the restore would delete"

// restoreMemberState matches a member state as MongoDB names it.
var restoreMemberState = regexp.MustCompile(`^[A-Z0-9_]{1,20}$`)

// restoreMemberStates are the states of a data-bearing member a restore can run on.
var restoreMemberStates = []string{memberStatePrimary, "SECONDARY"}

// restoreNotComparedTexts says, by code, what a comparison leaves open and why.
var restoreNotComparedTexts = map[string]string{
	compareBackupUnknown: "PMM has no record of what the backup holds, so it cannot tell what a restore brings back or drops for good",
	compareBackupNotRead: "PMM recorded the names from the cluster after the backup, not from the backup's files, and cannot tell that " +
		"they are those the backup holds",
	compareBackupNamesCut: "the record of the backup does not list all of its namespaces, so PMM cannot tell which ones of the " +
		"cluster the backup lacks",
	compareClusterNamesCut:   "the cluster has more namespaces than PMM reads, so PMM cannot tell which ones of the backup it lacks",
	compareDatabasesCut:      "the cluster has more databases than PMM can read, so those it lists are not all of them",
	compareOptionsAndIndexes: "only the names of namespaces were compared, not their options and indexes",
	compareSomeOptions:       "the options and indexes of some namespaces are not known, so only their names were compared",
	compareUnsettled:         "PMM cannot tell from the changes made while the backup ran whether a restore leaves some namespaces",
	compareDuringUnknown: "PMM does not know which namespaces were created or removed while the backup ran; a restore brings back one created " +
		"then, so an extra one of the cluster may not be lost, and does not leave one removed then",
	compareCollations:       "whether there is a collation was compared, not which one",
	comparePartialFilters:   "the fields of partial index filters were compared, not the filters",
	compareValidators:       "whether there is a validator was compared, not the validator",
	compareViews:            "the names of views were compared, not what they show",
	compareUsersNotRecorded: "the users in the backup are not recorded; a restore replaces the cluster's users with them",
	compareRolesNotRecorded: "the roles in the backup are not recorded; a restore replaces the cluster's roles with them",
	compareClusterUsersCut:  "the cluster has more users than PMM reads, so PMM cannot tell which ones of the backup it lacks",
	compareDDLDuringBackup: "collections or indexes were changed while the backup ran, so a restore may bring back something else than " +
		"its record says",
	compareDDLUnknown: "PMM could not tell whether collections or indexes were changed while the backup ran, so its record may not " +
		"be what a restore brings back",
	compareStructureChanged: "collections or indexes may have been changed after the backup and before PMM recorded what it holds, so a " +
		"difference in them may come from that",
	compareStructureUnknown: "PMM could not tell whether collections or indexes were changed after the backup and before it recorded " +
		"what the backup holds, so a difference in them may come from that",
	compareAccountsChanged: "users or roles may have been changed after the backup and before PMM recorded them, so a difference in them " +
		"may come from that",
	compareAccountsUnknown: "PMM could not tell whether users or roles were changed after the backup and before it recorded them, so a " +
		"difference in them may come from that",
	compareOtherOptions: "that these options are set was compared, not their values",
	compareOtherNotRecorded: "the record of the backup is from before PMM noted which options it does not describe, so some may " +
		"differ",
	compareKeyOrder: "the order of the fields in the keys of some indexes could not be told",
	compareClusterChanged: "collections were created, dropped or renamed while PMM read the cluster, so PMM cannot tell which ones of " +
		"the backup it lacks",
	compareClusterRolesCut: "the cluster has more roles than PMM reads, so PMM cannot tell which ones of the backup it lacks",
	compareNamesFromCluster: "the names are those the cluster had at the backup's last write; PMM did not read them from the backup's " +
		"files, so it cannot tell whether the backup lacks any of them",
	compareAccountDetails: "only the names of users and roles were compared, not passwords, the roles of users or the privileges of " +
		"roles; a restore brings back those of the backup",
}

// restoreChangesAfterTexts says what each code of a change after a backup means for a restore.
var restoreChangesAfterTexts = map[string]string{
	compareStructureChanged: "collections or indexes may have been changed right after the backup, so PMM's record of the backup may show " +
		"them as they were later; a restore brings back what the backup holds",
	compareStructureUnknown: "PMM could not tell whether collections or indexes were changed right after the backup; if they were, its " +
		"record of the backup may show them as they were later",
	compareAccountsChanged: "users or roles may have been changed right after the backup, so PMM's record of the backup may show them as " +
		"they were later; a restore brings back what the backup holds",
	compareAccountsUnknown: "PMM could not tell whether users or roles were changed right after the backup; if they were, its record of " +
		"the backup may show them as they were later",
}

// runRestorePreflightStep reads PBM's status and then what it says of the backup, and keeps what blocks a restore; it
// fails only when PBM cannot be read and nothing it found blocks one.
func (e *pbmStepExecutor) runRestorePreflightStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if params.Check == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	ref.Backup = params.Check.Name
	if ref.Listed {
		return e.describeRestored(ctx, idempotencyKey, epoch, params, ref)
	}
	_, reading, err := loadRestoreCheck(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	if reading.has(restoreFindingNoPrimary) {
		// PBM answers through the primary, so there is nothing to read.
		return pbmStepResult(StepResultOk, ref)
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepStatus}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return pbmStepResult(kind, ref)
	}
	ref.Listed = reading.addStatus(found, params)
	err = saveRestoreReading(e.db.Querier, e.op.ID, reading)
	if err != nil {
		return "", nil, err
	}
	if ref.Listed {
		// Another member may answer the next read, which need not wait.
		ref.ReadAt, kind = nil, StepResultTimedOut
	}
	return pbmStepResult(kind, ref)
}

// describeRestored reads what PBM says of the backup, with the names its files hold when PMM has no manifest of it.
func (e *pbmStepExecutor) describeRestored(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	err := e.db.FindByPrimaryKeyTo(&models.OmBackupManifest{}, params.Check.BackupID)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", nil, fmt.Errorf("%s %s: failed to look for the backup's manifest: %w", e.op.Kind, e.op.ID, err)
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepDescribeBackup, Params: extensionsPbmHostStepParams{Name: ref.Backup, WithNamespaces: err != nil},
	}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	if kind == StepResultTimedOut {
		return pbmStepResult(kind, ref)
	}
	_, reading, err := loadRestoreCheck(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	switch {
	case found != nil:
		reading.addDescribed(found, ref.Backup)
	case ref.Reason == backupReasonMissing:
		reading.addGone(ref.Backup)
	case !reading.blocked():
		return pbmStepResult(kind, ref)
	}
	ref.Reason = ""
	err = saveRestoreReading(e.db.Querier, e.op.ID, reading)
	if err != nil {
		return "", nil, err
	}
	return pbmStepResult(StepResultOk, ref)
}

// addGone records that PBM does not know the backup.
func (r *restoreReading) addGone(name string) {
	r.add(true, restoreFindingGone, fmt.Sprintf("PBM does not list backup %s in the cluster's storage, so there is nothing to restore", name))
}

// addStatus records what PBM's status says against a restore and reports whether it lists the backup.
func (r *restoreReading) addStatus(found *pbmHostStepResult, params pbmParams) bool {
	reason, nodes := backupNotReady(found)
	switch reason {
	case pbmReasonNotConfigured:
		r.add(true, reason, "PBM on the cluster has no storage configured; apply the backup settings, then check again")
	case pbmReasonPbmBusy:
		r.add(true, reason, "PBM is running another operation on the cluster; check again once it has ended")
	case pbmReasonResyncStalled, pbmReasonDeleteStalled, pbmReasonRestoreStalled, pbmReasonOtherStalled:
		r.add(true, reason, pbmStalledText(reason, ""))
	case pbmReasonStorageError:
		r.add(true, reason, pbmStorageUnreachable(nodes)+"; restore their access, then check again")
	case pbmReasonStorageNotInitialized:
		r.add(true, reason, "PBM has not initialized the storage; check that it exists, then apply the backup settings again")
	case pbmReasonAgentsNotReady:
		where := ""
		if len(nodes) > 0 {
			where = " on " + pbmNamedHosts(nodes)
		}
		r.add(true, reason, fmt.Sprintf("the backup agents%s are not ready; check that pbm-agent runs, then check again", where))
	}
	var agents []restoreAgent
	for _, agent := range found.Agents {
		// Of an agent that is not ready PBM may know no release.
		if !pbmIsArbiter(agent.Role) && (agent.Ok || agent.Version != "") {
			agents = append(agents, restoreAgent{
				host: cmp.Or(agentNode(agent.Node), "a host PMM cannot name"), version: agent.Version, installed: params.PbmVersion,
			})
		}
	}
	refusal := restoreReleaseRefusal(agents)
	if refusal != nil {
		r.add(true, refusal.reason, refusal.text)
	}
	differ := restoreVersionsDiffer(agents)
	if differ != nil {
		r.add(true, differ.reason, differ.text)
	}
	if !found.Configured {
		return false
	}
	name := params.Check.Name
	i := slices.IndexFunc(found.Snapshots, func(snapshot backupSnapshot) bool { return snapshot.Name == name })
	if i < 0 {
		if !backupListChanging(found) {
			r.addGone(name)
		}
		return false
	}
	snapshot := found.Snapshots[i]
	switch {
	case snapshot.ErrorCode == backupErrorIncompatible:
		r.add(true, restoreFindingIncompatible, fmt.Sprintf("PBM lists backup %s as one it cannot restore to this cluster", name))
	case backupRecordStatus(snapshot.Status) == models.OmBackupFailed:
		r.add(true, restoreFindingPbmError, fmt.Sprintf("PBM shows backup %s with an error, for example because files of "+
			"it are missing; choose another backup", name))
	}
	r.addType(name, cmp.Or(snapshot.Type, backupTypeLogical), snapshot.Selective)
	return true
}

// addType records that PMM does not restore a backup of the type, or of some namespaces only.
func (r *restoreReading) addType(name, backupType string, selective *bool) {
	if !pbmReasonCode.MatchString(backupType) {
		backupType = "of an unknown type"
	}
	err := refuseRestoreType(name, backupType, selective != nil && *selective)
	if err != nil {
		r.add(true, restoreReasonTypeUnsupported, err.Error())
	}
}

// addDescribed records what PBM says of the backup.
func (r *restoreReading) addDescribed(found *pbmHostStepResult, name string) {
	status := backupRecordStatus(found.Status)
	inError := status == models.OmBackupFailed && r.has(restoreFindingPbmError)
	if status != models.OmBackupDone && !inError {
		r.add(true, restoreFindingNotRestorable, fmt.Sprintf("backup %s is %s; only a finished backup can be restored", name, status))
	}
	r.addType(name, backupTypeLogical, found.Selective)
	r.Backup = &restoreBackup{
		FCV: found.FCV, MongodbVersion: found.MongodbVersion, LastWrite: found.LastWrite, Selective: found.Selective,
	}
	for _, replset := range found.Replsets {
		r.Backup.ReplicaSets = append(r.Backup.ReplicaSets, replset.Name)
	}
	if found.Namespaces != nil {
		r.Backup.Contents = &backupContents{Namespaces: found.Namespaces, NamesOnly: true, NamesCut: found.Truncated || backupListCapped(found)}
	}
}

// runRestoreInventoryStep reads what the cluster holds; a replica set without a primary blocks a restore and ends the
// step well, as it is the check's answer.
func (e *pbmStepExecutor) runRestoreInventoryStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	if len(ref.Targets) == 0 {
		// The members but the last known primary may be the ones that went down.
		ref.Targets = e.stepTargets(ctx, params)
		slices.Reverse(ref.Targets)
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref,
		extensionsPbmHostStepRequest{StepKind: pbmHostStepInventory}, backupReadSoon, 0)
	if err != nil {
		return "", nil, err
	}
	noPrimary := kind == StepResultFailed && ref.Reason == restoreFindingNoPrimary
	if found == nil && !noPrimary {
		return pbmStepResult(kind, ref)
	}
	_, reading, err := loadRestoreCheck(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	if noPrimary {
		reading.add(true, restoreFindingNoPrimary, "the replica set has no primary, or it keeps changing; a restore needs one. "+
			"Check the members, then check again")
		ref.Reason = ""
	} else {
		reading.Inventory = found.Inventory
		err = e.leaveOutMonitoring(params, reading.Inventory)
		if err != nil {
			return "", nil, err
		}
	}
	err = saveRestoreReading(e.db.Querier, e.op.ID, reading)
	if err != nil {
		return "", nil, err
	}
	return pbmStepResult(StepResultOk, ref)
}

// runRestoreWriteBlockStep reads whether PMM can block writes, as the restore does before it blocks them; an answer it cannot get,
// as from a PMM Extensions that does not know the request, only leaves that unknown.
func (e *pbmStepExecutor) runRestoreWriteBlockStep(
	ctx context.Context, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	_, reading, err := loadRestoreCheck(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	if reading.Inventory == nil || reading.blocksNoWrites() {
		return pbmStepResult(StepResultOk, ref)
	}
	kind, found, err := e.writeBlock(ctx, idempotencyKey, epoch, params, &ref, writeBlockRead)
	if status.Code(err) == codes.InvalidArgument {
		return pbmStepResult(StepResultOk, ref)
	}
	if err != nil {
		return "", nil, err
	}
	if kind == StepResultTimedOut {
		return pbmStepResult(kind, ref)
	}
	if found != nil {
		reading.CanBlockWrites = new(found.Mode != nil && found.CanSwitch)
		reading.PartialBlock, reading.AuthUnread = found.partial(), found.authUnread()
		err = saveRestoreReading(e.db.Querier, e.op.ID, reading)
		if err != nil {
			return "", nil, err
		}
	}
	ref.Reason = ""
	return pbmStepResult(StepResultOk, ref)
}

// runRestoreCompareStep makes the check's report of what the steps before it read, once.
func (e *pbmStepExecutor) runRestoreCompareStep(ctx context.Context, params pbmParams, ref pbmStepRef) (StepResultKind, []byte, error) {
	if params.Check == nil {
		return "", nil, fmt.Errorf("%s %s: no sealed backup", e.op.Kind, e.op.ID)
	}
	check, reading, err := loadRestoreCheck(e.db.Querier, e.op.ID)
	if err != nil {
		return "", nil, err
	}
	if check.Report != nil {
		return pbmStepResult(StepResultOk, ref)
	}
	report, err := e.restoreReport(ctx, params, reading)
	if err != nil {
		return "", nil, err
	}
	encoded, err := protojson.Marshal(report)
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: failed to encode the report: %w", e.op.Kind, e.op.ID, err)
	}
	check.Report, check.Reading, check.CapturedAt = encoded, nil, report.CapturedAt.AsTime()
	err = e.db.Update(check)
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: failed to store the report: %w", e.op.Kind, e.op.ID, err)
	}
	return pbmStepResult(StepResultOk, ref)
}

// restoreReport compares the backup with the cluster and lists what blocks a restore before what only warns.
func (e *pbmStepExecutor) restoreReport(ctx context.Context, params pbmParams, reading restoreReading) (*omv1.GetRestoreCheckResponse, error) {
	report := &omv1.GetRestoreCheckResponse{
		OperationId: e.op.ID, BackupId: params.Check.BackupID, ClusterId: params.ClusterID, BackupName: params.Check.Name,
		CapturedAt: timestamppb.New(models.Now()),
	}
	readAt, err := e.addStorage(ctx, params, &reading)
	if err != nil {
		return nil, err
	}
	report.StorageReadAt = optTimestamp(readAt)
	contents, err := e.restoredContents(params, &reading)
	if err != nil {
		return nil, err
	}
	if reading.Backup != nil {
		report.RestoreTo = optTimestamp(unixTime(reading.Backup.LastWrite))
	}
	if reading.Inventory != nil {
		inventory := *reading.Inventory
		reading.addCluster(params)
		comparison := compareWithBackup(contents, inventory)
		report.Comparison = restoreComparisonProto(comparison, inventory.Databases)
		if slices.ContainsFunc(comparison.NotCompared, func(n notCompared) bool { return n.Code == compareOptionsAndIndexes }) {
			reading.add(false, restoreFindingTruncated, "only the names of namespaces could be compared, not their options and indexes")
		}
		if inventory.ChangedDuringRead > 0 {
			reading.add(false, compareClusterChanged, "collections were created, dropped or renamed while PMM read the cluster, so the "+
				"comparison may miss some; check again")
		}
		for _, client := range inventory.Clients {
			report.Clients = append(report.Clients, &omv1.RestoreClient{
				Application: client.Application, User: client.User, Connections: client.Connections, Active: client.Active,
			})
		}
		report.ClientConnections, report.ClientsTruncated = inventory.ClientConnections, inventory.ClientsTruncated
		report.LastWrite = optTimestamp(unixTime(inventory.LastWrite))
	}
	unsettled, err := abandonedUnsettled(e.db.Querier, params.ClusterID)
	if err != nil {
		return nil, err
	}
	if unsettled != "" {
		reading.add(false, restoreFindingUnsettled, fmt.Sprintf("restore %s was abandoned before PMM could tell that it was over, so it may still "+
			"run or start and replace what the next one restores; restart pbm-agent on every member before you go on", unsettled))
	}
	if (reading.Backup == nil || reading.Inventory == nil) && !reading.blocked() {
		reading.add(true, restoreFindingNotRead, "PMM could not read all that a restore depends on; check again")
	}
	for _, blocking := range []bool{true, false} {
		for _, finding := range reading.Findings {
			if finding.Blocking == blocking {
				report.Findings = append(report.Findings, &omv1.RestoreFinding{Code: finding.Code, Blocking: blocking, Text: finding.Text})
			}
		}
	}
	report.Restorable = !reading.blocked()
	return report, nil
}

// restoredContents returns what PMM knows the backup holds: its manifest, else the names PBM gave, else nil.
func (e *pbmStepExecutor) restoredContents(params pbmParams, reading *restoreReading) (*backupContents, error) {
	backup, err := models.FindOmBackupByID(e.db.Querier, params.Check.BackupID)
	if err != nil && !errors.Is(err, models.ErrNotFound) {
		return nil, fmt.Errorf("%s %s: failed to read the backup's record: %w", e.op.Kind, e.op.ID, err)
	}
	var warnings []string
	manifest := &models.OmBackupManifest{}
	if err == nil {
		warnings, err = backup.WarningCodes()
		if err != nil {
			return nil, err
		}
		err = e.db.FindByPrimaryKeyTo(manifest, backup.ID)
		if err != nil && !errors.Is(err, reform.ErrNoRows) {
			return nil, fmt.Errorf("%s %s: failed to read the backup's manifest: %w", e.op.Kind, e.op.ID, err)
		}
	}
	if slices.Contains(warnings, backupWarningNamespacesMissing) {
		reading.add(false, backupWarningNamespacesMissing, "the backup lacks namespaces that the cluster had when the backup ended; "+
			"a restore does not bring them back")
	}
	if slices.Contains(warnings, backupWarningPartlyRestored) {
		reading.add(false, backupWarningPartlyRestored, "the backup was taken while the cluster was, or may have been, only partly restored, so its data may "+
			"not be whole; prefer another backup")
	}
	switch {
	case slices.Contains(warnings, backupWarningDDL):
		reading.add(false, backupWarningDDL, "collections or indexes were changed while the backup ran, so the backup may not restore "+
			"correctly; prefer another backup")
	case slices.Contains(warnings, backupWarningDDLUnknown):
		reading.add(false, backupWarningDDLUnknown, "PMM could not tell whether collections or indexes were changed while the backup ran; "+
			"if they were, the backup may not restore correctly")
	}
	var selective *bool
	if reading.Backup != nil {
		selective = reading.Backup.Selective
	}
	contents, err := manifestContents(manifest, warnings, selective)
	if err != nil {
		return nil, err
	}
	risks, err := risksOf(manifest)
	if err != nil {
		return nil, err
	}
	const noManifest = "PMM has no record of what the backup holds"
	switch {
	case contents.Namespaces != nil:
		for _, code := range contents.ChangesAfter {
			reading.add(false, code, restoreChangesAfterTexts[code])
		}
	case reading.Backup != nil && reading.Backup.Contents != nil:
		reading.add(false, restoreFindingNoManifest, noManifest+"; only the names PBM lists were compared, not options and indexes")
		contents = reading.Backup.Contents
	default:
		reading.add(false, restoreFindingNoManifest, noManifest+", so it cannot tell what a restore brings back")
		contents = nil
	}
	reading.Findings = append(reading.Findings, risks.findings()...)
	expiring := expiringNamespaces(contents)
	if len(expiring) > 0 {
		reading.add(false, restoreFindingExpire, restoreExpireText(expiring)+"; to keep them, turn off MongoDB's TTL monitor before the restore")
	}
	return contents, nil
}

// expiringNamespaces returns the namespaces known to have documents that MongoDB deletes once they expire.
func expiringNamespaces(contents *backupContents) []string {
	if contents == nil {
		return nil
	}
	var names []string
	for _, namespace := range contents.Namespaces {
		if (namespace.Options != nil && namespace.Options.ExpireAfterSeconds != nil) ||
			slices.ContainsFunc(namespace.Indexes, func(index backupIndex) bool { return index.ExpireAfterSeconds != nil }) {
			names = append(names, printable(namespace.Namespace))
		}
	}
	return names
}

// restoreExpireText says what happens to the expired documents that a restore brings back.
func restoreExpireText(namespaces []string) string {
	return fmt.Sprintf("documents in %s expire; MongoDB deletes the ones that expired since the backup, usually within about a minute "+
		"after writes are allowed again, or already during the restore where they are not blocked", pbmNamedHosts(namespaces))
}

// changesAfter adds to the codes the one of a count of changes after a backup, none for zero.
func changesAfter(codes []string, count *int32, changed, unknown string) []string {
	switch {
	case count == nil:
		return append(codes, unknown)
	case *count > 0:
		return append(codes, changed)
	}
	return codes
}

// manifestContents returns what a recorded manifest says a backup holds; selective is nil when PBM does not say.
func manifestContents(manifest *models.OmBackupManifest, warnings []string, selective *bool) (*backupContents, error) {
	live := manifest.NamespacesSource == models.OmBackupNamespacesLive
	contents := &backupContents{NamesOnly: manifest.Truncated}
	for _, column := range []struct {
		encoded []byte
		into    any
	}{
		{manifest.Manifest, &contents.Namespaces},
		{manifest.Users, &contents.Users},
		{manifest.Roles, &contents.Roles},
		{manifest.ChangedDuring, &contents.During},
	} {
		if column.encoded == nil {
			continue
		}
		err := json.Unmarshal(column.encoded, column.into)
		if err != nil {
			return nil, fmt.Errorf("failed to decode the manifest of backup %s: %w", manifest.BackupID, err)
		}
	}
	if live {
		// The cluster's names already have what came and went.
		contents.During = nil
	}
	// The warning is of the names the cluster had, which say nothing of a list read from the backup's files.
	contents.NamesCut = len(contents.Namespaces) < int(manifest.NamespaceCount) ||
		(live && slices.Contains(warnings, backupWarningNamespacesCut))
	for _, code := range []string{backupWarningDDLUnknown, backupWarningDDL} {
		if slices.Contains(warnings, code) {
			contents.DDL = code
		}
	}
	// The changes are counted after the names were read, so none since the backup's last write means that they are its names.
	unchanged := manifest.StructureChangesAfter != nil && *manifest.StructureChangesAfter == 0 && contents.DDL == ""
	contents.NotRead = live && (!unchanged || contents.NamesCut || selective == nil || *selective)
	contents.FromCluster = live && !contents.NotRead
	contents.ChangesAfter = changesAfter(contents.ChangesAfter, manifest.StructureChangesAfter, compareStructureChanged, compareStructureUnknown)
	if contents.Users != nil || contents.Roles != nil {
		contents.ChangesAfter = changesAfter(contents.ChangesAfter, manifest.AccountChangesAfter, compareAccountsChanged, compareAccountsUnknown)
	}
	return contents, nil
}

// addCluster records what of the cluster's reading blocks a restore or is to be known before one.
func (r *restoreReading) addCluster(params pbmParams) {
	inventory := r.Inventory
	var down []string
	for _, member := range inventory.Members {
		state := member.State
		if !restoreMemberState.MatchString(state) {
			state = "UNKNOWN"
		}
		if member.Arbiter || (member.Healthy && slices.Contains(restoreMemberStates, state)) {
			continue
		}
		host := cmp.Or(agentNode(member.Host), "a host PMM cannot name")
		if member.Healthy {
			down = append(down, fmt.Sprintf("%s is %s", host, state))
		} else {
			down = append(down, host+" does not answer")
		}
	}
	if len(down) > 0 {
		r.add(true, restoreFindingMemberDown, fmt.Sprintf("%s; a restore needs every data-bearing member as PRIMARY or SECONDARY. "+
			"Repair the member, then check again", pbmNamedHosts(down)))
	}
	if inventory.databasesCut() {
		r.add(true, compareDatabasesCut, restoreDatabasesCutText+"; check again once it has fewer")
	}
	switch {
	case inventory.Clients == nil:
		r.add(false, restoreFindingClientsUnread, "PMM could not read which clients are connected to the primary; stop the applications "+
			"before a restore, as it drops what they use and does not keep what they write meanwhile")
	case inventory.ClientConnections > 0:
		who := restoreClientNames(inventory.Clients)
		if who != "" {
			who = ": " + who
		}
		if inventory.ClientsTruncated {
			who += ", of a list that is not complete"
		}
		r.add(false, restoreFindingClients, fmt.Sprintf("clients hold %d connections to the primary%s; stop the applications before a "+
			"restore, as it drops what they use and does not keep what they write meanwhile", inventory.ClientConnections, who))
	}
	if params.Restore == nil {
		// A restore finds that out when it blocks them.
		r.addWriteBlock()
	}
	if r.Backup == nil {
		return
	}
	if !slices.Contains(r.Backup.ReplicaSets, inventory.ReplicaSet) {
		r.add(true, restoreFindingReplicaSet, fmt.Sprintf("the backup has no data of replica set %s, so a restore would change nothing",
			params.ReplicaSetName))
	}
	r.addVersions()
	if r.Backup.Selective == nil {
		r.add(false, restoreFindingSelective, "PBM does not say whether the backup holds all databases or only some")
	}
	if inventory.LastWrite != nil && r.Backup.LastWrite != nil && *inventory.LastWrite < *r.Backup.LastWrite {
		r.add(false, restoreFindingNothingNewer, "the cluster was last written to before the time the backup restores to")
	}
}

// restoreClientNames names the applications with their connections, those of a driver that are not logged in among them;
// the name is what the client gave, so it is quoted, cut and shown without control characters.
func restoreClientNames(clients []inventoryClient) string {
	var names []string
	connections := map[string]int32{}
	for _, client := range clients {
		name := "unnamed clients"
		if client.Application != "" {
			shown := []rune(strings.Map(func(r rune) rune {
				if unicode.IsPrint(r) {
					return r
				}
				return -1
			}, client.Application))
			name = "'" + string(shown[:min(len(shown), restoreClientNameLimit)]) + "'"
		}
		if _, ok := connections[name]; !ok {
			names = append(names, name)
		}
		connections[name] += client.Connections
	}
	for i, name := range names {
		names[i] = fmt.Sprintf("%s (%d)", name, connections[name])
	}
	return pbmNamedHosts(names)
}

// writeBlockOldestFCV is the oldest feature compatibility version at which MongoDB can block the writes of users.
const writeBlockOldestFCV = "6.0"

// restoreWriteBlockFindings are the codes of the findings that PMM may not hold every application back.
var restoreWriteBlockFindings = []string{writeBlockReasonUnavailable, restoreFindingWriteBlockPartial, restoreFindingWriteBlockUnread}

// restoreWithoutBlock is what a person has to do when PMM does not block writes.
const restoreWithoutBlock = "Stop every application before you go on, as whatever they write meanwhile can stay in the cluster"

// blocksNoWrites reports whether the cluster's feature compatibility version is known to be too old to block writes.
func (r *restoreReading) blocksNoWrites() bool {
	fcv := releaseSeries(r.Inventory.FCV)
	return fcv != "" && goversion.Must(goversion.NewVersion(fcv)).LessThan(goversion.Must(goversion.NewVersion(writeBlockOldestFCV)))
}

// addWriteBlock records that PMM cannot block all writes, or that it does not know whether it can.
func (r *restoreReading) addWriteBlock() {
	fcv := releaseSeries(r.Inventory.FCV)
	switch {
	case r.blocksNoWrites():
		r.add(false, writeBlockReasonUnavailable, fmt.Sprintf("PMM cannot block the writes of applications during the restore: that needs feature "+
			"compatibility version %s, and the cluster is at %s. %s", writeBlockOldestFCV, fcv, restoreWithoutBlock))
	case r.CanBlockWrites == nil:
		r.add(false, restoreFindingWriteBlockUnread, fmt.Sprintf("PMM could not find out whether it can block the writes of applications during the "+
			"restore: that needs feature compatibility version %s and a right of the user it logs in as. If it cannot, the restore goes on without a "+
			"block. %s", writeBlockOldestFCV, restoreWithoutBlock))
	case *r.CanBlockWrites && r.PartialBlock:
		r.add(false, restoreFindingWriteBlockPartial, "the cluster does not enforce authentication, so PMM blocks the writes of clients that did not "+
			"log in, but a client that logs in may still write. "+restoreWithoutBlock)
	case *r.CanBlockWrites && r.AuthUnread:
		r.add(false, restoreFindingWriteBlockUnread, "PMM blocks the writes of applications during the restore, but could not find out whether that "+
			"holds every client back: on a cluster that does not enforce authentication, a client that logs in may still write. "+restoreWithoutBlock)
	case *r.CanBlockWrites:
	case fcv == "":
		r.add(false, writeBlockReasonUnavailable, fmt.Sprintf("PMM cannot block the writes of applications during the restore: that needs feature "+
			"compatibility version %s and a right of the user it logs in as, and one of them is missing. %s", writeBlockOldestFCV, restoreWithoutBlock))
	default:
		r.add(false, writeBlockReasonUnavailable, "PMM cannot block the writes of applications during the restore: the user it logs in as has no right "+
			"to do that on this cluster. "+restoreWithoutBlock)
	}
}

// addVersions compares the MongoDB release and the feature compatibility version of the backup and the cluster.
func (r *restoreReading) addVersions() {
	var unknown []string
	backupFCV, clusterFCV := releaseSeries(r.Backup.FCV), releaseSeries(r.Inventory.FCV)
	switch {
	case r.Inventory.FCVTarget != nil:
		r.add(true, restoreFindingFCVChanging, fmt.Sprintf("the cluster's feature compatibility version is changing to %s; wait for the "+
			"change to end, or repeat it if it stopped halfway, then check again", cmp.Or(releaseSeries(*r.Inventory.FCVTarget), "another one")))
	case backupFCV == "" || clusterFCV == "":
		unknown = append(unknown, "feature compatibility versions")
	case backupFCV != clusterFCV:
		r.add(true, restoreFindingFCV, fmt.Sprintf("the backup was taken at feature compatibility version %s, and the cluster is at %s; "+
			"PMM restores only to the same one", backupFCV, clusterFCV))
	}
	backupMajor, clusterMajor := releaseSeries(r.Backup.MongodbVersion), releaseSeries(r.Inventory.MongodbVersion)
	switch {
	case backupMajor == "" || clusterMajor == "":
		unknown = append(unknown, "MongoDB versions")
	case backupMajor != clusterMajor && (backupFCV == "" || clusterFCV == ""):
		r.add(true, restoreFindingMajor, fmt.Sprintf("the backup was taken from MongoDB %s, and the cluster runs %s, and PMM does not know "+
			"whether both are at the same feature compatibility version, to which alone it restores", backupMajor, clusterMajor))
	case backupMajor != clusterMajor:
		r.add(false, restoreFindingMajor, fmt.Sprintf("the backup was taken from MongoDB %s, and the cluster runs %s; a restore to the "+
			"same major version is safer", backupMajor, clusterMajor))
	}
	if len(unknown) > 0 {
		r.add(false, restoreFindingVersionsUnread, fmt.Sprintf("PMM could not compare the %s of the backup and the cluster; "+
			"PMM restores only to the same feature compatibility version", strings.Join(unknown, " and the ")))
	}
}

// releaseSeries returns the first two numbers of a version, as MongoDB names its major releases, or empty for none.
func releaseSeries(version string) string {
	parsed, err := goversion.NewVersion(version)
	if err != nil {
		return ""
	}
	segments := parsed.Segments()
	return fmt.Sprintf("%d.%d", segments[0], segments[1])
}

// addStorage compares the storage a scan last read from PBM with the one PMM applied, as PBM restores from its own, and
// returns when the scan read it, nil when none did.
func (e *pbmStepExecutor) addStorage(ctx context.Context, params pbmParams, reading *restoreReading) (*time.Time, error) {
	state, err := currentAcceptedState(e.db.Querier, params.ClusterID)
	if err != nil {
		return nil, err
	}
	configuredAt, err := pbmConfiguredAt(e.db.Querier, params.ClusterID)
	if err != nil {
		return nil, err
	}
	facts, _, err := e.reader.Observation(ctx, subjectKindCluster, params.ClusterID, scanProfileManaged)
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the cluster's backup facts: %w", e.op.Kind, e.op.ID, err)
	}
	readAt, read := factTime(facts, factPbmClusterReadAt)
	reduced, known := facts[factPbmClusterConfig].(map[string]any)
	unread := ""
	switch {
	case !read || !known:
		unread = "PMM's last scan could not read which storage PBM uses"
	case configuredAt == nil:
		unread = "PMM has no record of when it applied the storage"
	case !readAt.After(*configuredAt):
		unread = "PMM has not read which storage PBM uses since it applied the backup settings"
	case time.Since(readAt) > pbmStaleAfter:
		unread = "PMM last read which storage PBM uses at " + restoreTime(readAt)
	}
	if unread != "" {
		reading.add(false, restoreFindingStorageUnread, unread+", so it cannot tell whether that is the one PMM applied; a restore reads "+
			"the backup from the storage PBM uses")
		if !read {
			return nil, nil //nolint:nilnil
		}
		return &readAt, nil
	}
	same, err := sameStorage(*state.Backup.Config, reduced)
	if err != nil {
		return nil, err
	}
	if !same {
		reading.add(true, restoreFindingStorage, "PBM on the cluster uses another storage than PMM applied, so a restore could read another "+
			"backup; apply the backup settings again, then check again")
	}
	return &readAt, nil
}

// restoreTime returns a time as the restore texts show it.
func restoreTime(at time.Time) string {
	return at.UTC().Format("2006-01-02 15:04 UTC")
}

// sameStorage reports whether a scan's reduced configuration has the storage of the applied one.
func sameStorage(applied models.AcceptedBackupConfig, reduced map[string]any) (bool, error) {
	want := pbmRendered{Document: applied.Document}
	for path := range applied.SecretIDs {
		want.Refs = append(want.Refs, pbmSecretRef{Path: path})
	}
	storage, _ := reduced["storage"].(map[string]any)
	storageType, _ := storage["type"].(string)
	fields, _ := storage["fields"].(map[string]any)
	for _, key := range pbmConfigCatalogue(applied) {
		if strings.HasPrefix(key, "storage.") {
			want.Catalogue = append(want.Catalogue, key)
		}
	}
	// A key that places the storage and that only PBM has counts too, save the region, which PBM fills in.
	for _, key := range pbmLocationKeys {
		value, _ := fields[strings.TrimPrefix(key, "storage."+storageType+".")].(string)
		if value != "" && key != "storage.s3.region" && !slices.Contains(want.Catalogue, key) {
			want.Catalogue = append(want.Catalogue, key)
		}
	}
	expected, err := want.observable()
	if err != nil {
		return false, err
	}
	observed, err := pbmObservedDigest(want.Catalogue, reduced)
	return expected == observed, err
}

// comparisonResults are the API's words for what a comparison says.
var comparisonResults = map[comparisonResult]omv1.RestoreComparisonResult{
	comparisonDiffers:         omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_DIFFERS,
	comparisonIncomplete:      omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE,
	comparisonMatchesCompared: omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED,
}

// restoreComparisonProto returns a comparison as a report shows it, with its lists cut but counted.
func restoreComparisonProto(comparison backupComparison, databases []inventoryDatabase) *omv1.RestoreComparison {
	out := &omv1.RestoreComparison{
		Result:               comparisonResults[comparison.result()],
		DatabasesNotInBackup: restoreNames(comparison.DatabasesNotInBackup),
		NamespacesMissing:    restoreNames(comparison.NamespacesMissing),
		NamespacesExtra:      restoreNames(comparison.NamespacesExtra),
		NamespacesKept:       restoreNames(comparison.NamespacesKept),
		OptionsDiffer: restoreDifferences(comparison.OptionsDiffer, func(d namespaceDifference) *omv1.RestoreDifference {
			return &omv1.RestoreDifference{Name: d.Namespace, Fields: d.Fields}
		}),
		IndexesMissing: restoreDifferences(comparison.IndexesMissing, restoreIndex),
		IndexesExtra:   restoreDifferences(comparison.IndexesExtra, restoreIndex),
		IndexesDiffer:  restoreDifferences(comparison.IndexesDiffer, restoreIndex),
		UsersRemoved:   restoreNames(comparison.UsersRemoved),
		UsersReturning: restoreNames(comparison.UsersReturning),
		RolesRemoved:   restoreNames(comparison.RolesRemoved),
		RolesReturning: restoreNames(comparison.RolesReturning),
	}
	for _, database := range databases {
		out.DatabasesDropped = append(out.DatabasesDropped, &omv1.RestoreDatabase{Name: database.Name, SizeBytes: database.Size})
	}
	for _, open := range comparison.NotCompared {
		out.NotCompared = append(out.NotCompared, &omv1.RestoreNotCompared{
			Code: open.Code, Text: restoreNotComparedTexts[open.Code], Unknown: open.unknown(), Items: restoreDifferences(open.Names, restoreIndex),
		})
	}
	return out
}

// restoreNames returns a difference that is names only.
func restoreNames(names []string) *omv1.RestoreDifferences {
	return restoreDifferences(names, func(name string) *omv1.RestoreDifference { return &omv1.RestoreDifference{Name: name} })
}

// restoreIndex returns a difference of one index.
func restoreIndex(index namespaceIndex) *omv1.RestoreDifference {
	return &omv1.RestoreDifference{Name: index.Namespace, Index: index.Index, Fields: index.Fields}
}

// restoreDifferences returns one kind of difference, or nil when there is none.
func restoreDifferences[T any](found []T, one func(T) *omv1.RestoreDifference) *omv1.RestoreDifferences {
	if len(found) == 0 {
		return nil
	}
	out := &omv1.RestoreDifferences{Total: int32(len(found))} //nolint:gosec
	for _, difference := range found[:min(len(found), restoreListedDifferences)] {
		out.Items = append(out.Items, one(difference))
	}
	return out
}

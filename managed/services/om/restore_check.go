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
	"slices"
	"strings"
	"time"

	goversion "github.com/hashicorp/go-version"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// restoreCheckKind compares a backup with its cluster and changes nothing.
const restoreCheckKind = "restore.check"

// Steps of a restore check, each on the replica set.
const (
	restorePreflightStep = "restore_preflight"
	restoreInventoryStep = "restore_inventory"
	// It reads whether PMM can block the writes of users, and never fails for that.
	restoreWriteBlockStep = "restore_write_block"
	restoreCompareStep    = "restore_compare"
)

// Reasons a restore is refused for the PBM releases of the cluster's agents.
const (
	restoreReasonAgentOutdated  = "pbm_agent_outdated"
	restoreReasonTooOld         = "pbm_too_old"
	restoreReasonVersionUnknown = "pbm_version_unknown"
	restoreReasonVersionsDiffer = "pbm_versions_differ"
)

// restoreCheckParams is a restore check's sealed plan: the record and the name PBM knows the backup by.
type restoreCheckParams struct {
	BackupID string `json:"backup_id"`
	Name     string `json:"name"`
	// AfterFailed says that the check prepares a restore after one that failed.
	AfterFailed bool `json:"after_failed,omitempty"`
}

// restoreCheckLockSet is empty for a check after a failed restore, which holds the cluster's locks until the next one starts.
func restoreCheckLockSet(op *models.OmOperation) []LockResource {
	check := pbmParamsOf(op).Check
	if check != nil && check.AfterFailed {
		return nil
	}
	return pbmLockSet(op)
}

// RestoreCheckKind returns the kind that reads PBM and the cluster and reports what a restore of one backup would change,
// holding only the cluster's backup lock; one that fails ends, as there is nothing to resume.
func RestoreCheckKind() OperationKind {
	return OperationKind{
		Kind:             restoreCheckKind,
		AbandonOnFailure: true,
		Deadline:         pbmDeadline,
		Attention:        AttentionPolicy{ExemptAll: true},
		AuthMethods:      []string{"admin"},
		LockSet:          restoreCheckLockSet,
		Steps:            restoreCheckSteps,
		CheckSet:         func(op *models.OmOperation) CheckSet { return pbmConfigureCheckSet(pbmParamsOf(op)) },
		Subjects:         pbmSubjects,
		AgentNodes:       pbmAgentNodes,
		OnTerminal:       restoreCheckOnTerminal,
	}
}

// restoreCheckSteps reads what the cluster holds, then what PBM, which needs a primary to answer, says of it and the
// backup, and compares them.
func restoreCheckSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	return []StepPlan{
		pbmRunStep(params, restoreInventoryStep), pbmRunStep(params, restoreWriteBlockStep), pbmRunStep(params, restorePreflightStep),
		pbmRunStep(params, restoreCompareStep),
	}
}

// restoreCheckOnTerminal drops what a check read when it ended without a report.
func restoreCheckOnTerminal(tx *reform.TX, op *models.OmOperation) error {
	_, err := tx.Exec("DELETE FROM om_restore_checks WHERE operation_id = $1 AND report IS NULL", op.ID)
	if err != nil {
		return fmt.Errorf("%s %s: failed to drop its reading: %w", op.Kind, op.ID, err)
	}
	return nil
}

// deleteClusterRestoreChecks drops every restore check and restore of a cluster but one that still has monitoring to turn on.
func deleteClusterRestoreChecks(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("DELETE FROM om_restore_checks WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to delete the restore checks of cluster %s: %w", clusterID, err)
	}
	_, err = tx.Exec("DELETE FROM om_restores WHERE cluster_id = $1 AND agents_off IS NULL", clusterID)
	if err != nil {
		return fmt.Errorf("failed to delete the restores of cluster %s: %w", clusterID, err)
	}
	_, err = tx.Exec("DELETE FROM om_restore_commands WHERE cluster_id = $1", clusterID)
	if err != nil {
		return fmt.Errorf("failed to delete the restore commands of cluster %s: %w", clusterID, err)
	}
	return nil
}

// dropOrphanedRestoreChecks drops the reports of a cluster's backups that PMM lists no more.
func dropOrphanedRestoreChecks(tx *reform.TX, clusterID string) error {
	_, err := tx.Exec("DELETE FROM om_restore_checks c WHERE c.cluster_id = $1 AND c.report IS NOT NULL "+
		"AND c.operation_id NOT IN (SELECT operation_id FROM om_restores) "+
		"AND NOT EXISTS (SELECT 1 FROM om_backups b WHERE b.id = c.backup_id AND b.status <> $2)", clusterID, models.OmBackupDeleted)
	if err != nil {
		return fmt.Errorf("failed to drop the restore checks of the backups cluster %s no longer has: %w", clusterID, err)
	}
	return nil
}

// CheckRestore records a checking operation that reports what a restore of a backup to its cluster would change, or
// returns the one already open for it; it is admin-only.
func (s *Service) CheckRestore(ctx context.Context, req *omv1.CheckRestoreRequest) (*omv1.CheckRestoreResponse, error) {
	var existing, clusterID string
	var refusal error
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, backup, open, err := findRestorable(tx, req.GetBackupId())
		if err != nil {
			return err
		}
		existing, clusterID = open, cluster.ID
		if existing == "" {
			refusal = refuseUnrestorable(tx, backup)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return &omv1.CheckRestoreResponse{OperationId: existing}, nil
	}
	err = s.refuseUnreadyRestore(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if refusal != nil {
		return nil, enactError(refusal)
	}
	targets, err := s.pbmTargets(ctx, clusterID, true)
	if err != nil {
		return nil, err
	}
	var operationID string
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, backup, open, err := findRestorable(tx, req.GetBackupId())
		if err != nil {
			return err
		}
		if open != "" {
			operationID = open
			return nil
		}
		err = refuseUnrestorable(tx, backup)
		if err != nil {
			return err
		}
		params, err := sealPbmAgents(tx, cluster, targets, restoreNotOursError())
		if err != nil {
			return err
		}
		params.AutomationUsername, params.AutomationSecretID, _, err = clusterAutomationUser(tx, cluster.ID)
		if err != nil {
			return err
		}
		replaced, err := replaceableRestores(tx, cluster.ID, "")
		if err != nil {
			return err
		}
		params.Check = &restoreCheckParams{BackupID: backup.ID, Name: backup.Name, AfterFailed: len(replaced) > 0}
		operationID, err = recordPbmOperation(tx, restoreCheckKind, models.OmTriggerUser, params, pbmDeadline)
		if err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM om_restore_checks WHERE backup_id = $1 AND report IS NOT NULL "+
			"AND operation_id NOT IN (SELECT operation_id FROM om_restores)", backup.ID)
		if err != nil {
			return fmt.Errorf("failed to drop the older restore checks of backup %s: %w", backup.Name, err)
		}
		return tx.Insert(&models.OmRestoreCheck{OperationID: operationID, BackupID: backup.ID, ClusterID: cluster.ID})
	})
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.CheckRestoreResponse{OperationId: operationID}, nil
}

// GetRestoreCheck returns the report of a restore check; it is admin-only, since it names users, databases and clients.
func (s *Service) GetRestoreCheck(ctx context.Context, req *omv1.GetRestoreCheckRequest) (*omv1.GetRestoreCheckResponse, error) {
	operationID := req.GetOperationId()
	notFound := status.Errorf(codes.NotFound, "restore check %s was not found", operationID)
	if !models.IsUUID(operationID) {
		return nil, notFound
	}
	check := &models.OmRestoreCheck{}
	err := s.db.WithContext(ctx).FindByPrimaryKeyTo(check, operationID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read the restore check: %s", err)
	}
	if check.Report == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "restore check %s has not finished", operationID)
	}
	resp := &omv1.GetRestoreCheckResponse{}
	err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(check.Report, resp)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to decode the restore check: %s", err)
	}
	return resp, nil
}

// findRestorable locks the backup's cluster and returns both with the id of the open check of the backup, if any, and
// refuses a cluster whose backup agent is not PMM's; a restore stays possible while backup is switched off.
func findRestorable(tx *reform.TX, backupID string) (*models.OmCluster, *models.OmBackup, string, error) {
	backup, err := findListedBackup(tx.Querier, backupID)
	if err != nil {
		return nil, nil, "", err
	}
	cluster, err := findPbmCluster(tx, backup.ClusterID)
	if err != nil {
		return nil, nil, "", err
	}
	// Read again under the cluster's lock, which every writer of its records holds.
	backup, err = findListedBackup(tx.Querier, backupID)
	if err != nil {
		return nil, nil, "", err
	}
	err = refuseBackupNotOwned(tx.Querier, cluster.ID, restoreNotOursError())
	if err != nil {
		return nil, nil, "", err
	}
	var open string
	err = tx.QueryRow("SELECT o.id FROM om_restore_checks c JOIN om_operations o ON o.id = c.operation_id WHERE c.backup_id = $1 "+
		"AND o.kind = $2 AND o.status IN ('checking', 'running') ORDER BY o.created_at DESC LIMIT 1",
		backup.ID, restoreCheckKind).Scan(&open)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return nil, nil, "", status.Errorf(codes.Internal, "failed to look for an open restore check: %s", err)
	}
	return cluster, backup, open, nil
}

// refuseUnrestorable refuses a backup PMM's record rules out, and any while another operation works on the cluster.
func refuseUnrestorable(tx *reform.TX, backup *models.OmBackup) error {
	if backup.Status == models.OmBackupMissing && backup.MissingSince != nil {
		return status.Errorf(codes.FailedPrecondition, "backup %s is missing: PMM's scan at %s did not find it in the cluster's storage; if "+
			"it is back, the next scan shows it", backup.Name, restoreTime(*backup.MissingSince))
	}
	if backup.Status != models.OmBackupDone {
		return status.Errorf(codes.FailedPrecondition,
			"backup %s is %s; only a finished backup can be restored", backup.Name, backup.Status)
	}
	warnings, err := backup.WarningCodes()
	if err != nil {
		return err
	}
	if slices.Contains(warnings, backupWarningDeleteSent) {
		return status.Errorf(codes.FailedPrecondition, "a delete of backup %s may have reached PBM and did not finish, so PMM does not know whether "+
			"all of its files are still there; delete it again, or choose another backup", backup.Name)
	}
	err = refuseRestoreType(backup.Name, backup.BackupType, slices.Contains(warnings, backupWarningSelective))
	if err != nil {
		return err
	}
	err = refuseSharedFoundBackup(tx, backup, "does not restore it")
	if err != nil {
		return err
	}
	replaced, err := replaceableRestores(tx, backup.ClusterID, "")
	if err != nil {
		return err
	}
	return refusePbmBusyCluster(tx, backup.ClusterID, replaced...)
}

// refuseUnreadyRestore refuses while the cluster's backup settings are not applied; the agents' releases are left to the
// check, which reads them itself.
func (s *Service) refuseUnreadyRestore(ctx context.Context, clusterID string) error {
	if s.pbmFactReader == nil {
		return status.Error(codes.Unavailable, "the backup fact reader is not wired")
	}
	_, reads, err := buildPbmSummary(ctx, s.pbmFactReader, s.db.Querier, clusterID, time.Now())
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	return s.refuseUnappliedSettings(ctx, clusterID, reads, "restored")
}

// restoreAgent is a data-bearing member's backup agent: the release it reports and the one PMM installed.
type restoreAgent struct {
	host, version, installed string
}

// restoreReleaseRefusal returns why the agents' releases cannot restore, or nil when each runs one that can and that is
// the one installed.
func restoreReleaseRefusal(agents []restoreAgent) *pbmRefusalError {
	oldest := goversion.Must(goversion.NewVersion(pbmOldestRestorable))
	agents = slices.SortedFunc(slices.Values(agents), func(a, b restoreAgent) int { return strings.Compare(a.host, b.host) })
	var outdated, old, unknown []string
	for _, agent := range agents {
		running, err := goversion.NewVersion(agent.version)
		if err != nil {
			unknown = append(unknown, agent.host)
			continue
		}
		runs := fmt.Sprintf("%s runs %s", agent.host, running.Core())
		installed, err := goversion.NewVersion(agent.installed)
		switch {
		case err == nil && running.Core().LessThan(installed.Core()):
			outdated = append(outdated, runs)
		case running.Core().LessThan(oldest):
			old = append(old, runs)
		}
	}
	switch {
	case len(outdated) > 0:
		return &pbmRefusalError{reason: restoreReasonAgentOutdated, text: fmt.Sprintf("a newer PBM is installed than the backup agent "+
			"runs: %s. Restart pbm-agent there, then check again", pbmNamedHosts(outdated))}
	case len(old) > 0:
		return &pbmRefusalError{reason: restoreReasonTooOld, text: fmt.Sprintf("restore needs PBM %s or newer on every data-bearing "+
			"member; %s. Uninstall PBM and install it again from PMM, then apply the backup settings; the settings and backups are kept",
			pbmOldestRestorable, pbmNamedHosts(old))}
	case len(unknown) > 0:
		return &pbmRefusalError{reason: restoreReasonVersionUnknown, text: fmt.Sprintf("PMM does not know the PBM version of %s; check again",
			pbmNamedHosts(unknown))}
	}
	return nil
}

// restoreVersionsDiffer returns why agents of more than one known release cannot restore, or nil.
func restoreVersionsDiffer(agents []restoreAgent) *pbmRefusalError {
	byVersion := map[string][]string{}
	var versions []*goversion.Version
	for _, agent := range agents {
		running, err := goversion.NewVersion(agent.version)
		if err != nil {
			continue
		}
		version := running.Core().String()
		if byVersion[version] == nil {
			versions = append(versions, running.Core())
		}
		byVersion[version] = append(byVersion[version], agent.host)
	}
	if len(versions) <= 1 {
		return nil
	}
	slices.SortFunc(versions, func(a, b *goversion.Version) int { return a.Compare(b) })
	run := make([]string, 0, len(versions))
	for _, version := range versions {
		hosts := byVersion[version.String()]
		slices.Sort(hosts)
		run = append(run, fmt.Sprintf("%s on %s", version, pbmNamedHosts(hosts)))
	}
	return &pbmRefusalError{reason: restoreReasonVersionsDiffer, text: fmt.Sprintf("restore needs one PBM version on all data-bearing "+
		"members; they run %s. If a restart of pbm-agent does not bring them to one, uninstall PBM and install it again from PMM, then "+
		"apply the backup settings; the settings and backups are kept", strings.Join(run, "; "))}
}

// restoreReasonTypeUnsupported is why PMM does not restore a physical, incremental, external or selective backup.
const restoreReasonTypeUnsupported = "backup_type_unsupported"

// refuseRestoreType refuses, with a pbmRefusalError, a backup that is not a full logical one.
func refuseRestoreType(name, backupType string, selective bool) error {
	is := backupType
	switch {
	case backupType != backupTypeLogical:
	case selective:
		is = "selective"
	default:
		return nil
	}
	return &pbmRefusalError{reason: restoreReasonTypeUnsupported, text: fmt.Sprintf(
		"PMM restores full logical backups only; backup %s is %s", name, is)}
}

// restoreNotOursError refuses a restore on a cluster PMM has not installed the backup agent on.
func restoreNotOursError() error {
	return status.Error(codes.FailedPrecondition, "PMM did not install Percona Backup for MongoDB on this cluster, so it cannot "+
		"restore it. Remove it, install it from PMM and set the backup storage")
}

// restoreReading is what a check's steps have read so far.
type restoreReading struct {
	Findings  []restoreFinding  `json:"findings"`
	Backup    *restoreBackup    `json:"backup,omitempty"`
	Inventory *clusterInventory `json:"inventory,omitempty"`
	// CanBlockWrites is nil when PMM could not read it.
	CanBlockWrites *bool `json:"can_block_writes,omitempty"`
	// PartialBlock says that the cluster does not enforce authentication, and AuthUnread that PMM could not find out whether it does.
	PartialBlock bool `json:"partial_block,omitempty"`
	AuthUnread   bool `json:"auth_unread,omitempty"`
}

// restoreFinding is one thing to know before a restore and whether it blocks one.
type restoreFinding struct {
	Code     string `json:"code"`
	Blocking bool   `json:"blocking"`
	Text     string `json:"text"`
}

// restoreBackup is what PBM says of the backup.
type restoreBackup struct {
	FCV            string          `json:"fcv"`
	MongodbVersion string          `json:"mongodb_version"`
	ReplicaSets    []string        `json:"replica_sets"`
	LastWrite      *int64          `json:"last_write"`
	Selective      *bool           `json:"selective"`
	Contents       *backupContents `json:"contents,omitempty"`
}

// add records a finding unless one of its code is there.
func (r *restoreReading) add(blocking bool, code, text string) {
	if r.has(code) {
		return
	}
	r.Findings = append(r.Findings, restoreFinding{Code: code, Blocking: blocking, Text: text})
}

// has reports whether there is a finding of a code.
func (r *restoreReading) has(code string) bool {
	return slices.ContainsFunc(r.Findings, func(finding restoreFinding) bool { return finding.Code == code })
}

// blocked reports whether a finding blocks a restore.
func (r *restoreReading) blocked() bool {
	for _, finding := range r.Findings {
		if finding.Blocking {
			return true
		}
	}
	return false
}

// loadRestoreCheck returns an operation's check and what it has read so far.
func loadRestoreCheck(q *reform.Querier, operationID string) (*models.OmRestoreCheck, restoreReading, error) {
	check, reading := &models.OmRestoreCheck{}, restoreReading{}
	err := q.FindByPrimaryKeyTo(check, operationID)
	if err != nil {
		return nil, reading, fmt.Errorf("failed to read restore check %s: %w", operationID, err)
	}
	if check.Reading == nil {
		return check, reading, nil
	}
	err = json.Unmarshal(check.Reading, &reading)
	if err != nil {
		return nil, reading, fmt.Errorf("failed to decode the reading of restore check %s: %w", operationID, err)
	}
	return check, reading, nil
}

// saveRestoreReading stores what a check has read so far.
func saveRestoreReading(q *reform.Querier, operationID string, reading restoreReading) error {
	if reading.Inventory != nil {
		for i, client := range reading.Inventory.Clients {
			// A client names itself, and JSONB takes no null character.
			reading.Inventory.Clients[i].Application = strings.ReplaceAll(client.Application, "\x00", "")
			reading.Inventory.Clients[i].User = strings.ReplaceAll(client.User, "\x00", "")
		}
	}
	encoded, err := json.Marshal(reading)
	if err != nil {
		return fmt.Errorf("failed to encode the reading of restore check %s: %w", operationID, err)
	}
	_, err = q.Exec("UPDATE om_restore_checks SET reading = $1 WHERE operation_id = $2", encoded, operationID)
	if err != nil {
		return fmt.Errorf("failed to store the reading of restore check %s: %w", operationID, err)
	}
	return nil
}

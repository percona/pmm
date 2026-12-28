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
	"encoding/json"
	"time"

	goversion "github.com/hashicorp/go-version"

	"github.com/percona/pmm/managed/models"
)

// Kinds that install Percona Backup for MongoDB on a managed replica set and remove the one PMM installed.
const (
	pbmInstallKind   = "pbm.install"
	pbmUninstallKind = "pbm.uninstall"
	pbmConfigureKind = "pbm.configure"
)

// pbmKinds are the kinds that work through a cluster's Percona Backup for MongoDB, of which one is open at a time.
var pbmKinds = []string{pbmInstallKind, pbmUninstallKind, pbmConfigureKind, backupRunKind, backupDeleteKind, restoreCheckKind, restoreRunKind, allowWritesKind}

// pbmOldestRestorable is the oldest PBM release PMM restores with, so it installs no older one.
const pbmOldestRestorable = "2.18.0"

// defaultPBMVersion is the Percona Backup for MongoDB release an install sets up when the caller names none.
const defaultPBMVersion = pbmOldestRestorable

// pbmDeadline bounds a backup-agent operation's checking and running; an uninstall's restarts when confirmed.
const pbmDeadline = 30 * time.Minute

// pbmFactMaxAge bounds how old a member's readiness fact may be before it reads as missing.
const pbmFactMaxAge = 5 * time.Minute

// pbmCheckSilentWait is how long a configure's check waits with no member read since it began, resumed or returned to
// checking before it names its unread members whether or not a scan ended.
const pbmCheckSilentWait = 2 * time.Minute

// Step phases and names; run steps target the replica set, member steps one data-bearing member.
const (
	pbmRunPhase        = "run"
	pbmMemberPhase     = "member"
	pbmCreateUserStep  = "create_pbm_user"
	pbmInstallStep     = "pbm_install"
	pbmVerifyStep      = "pbm_verify"
	pbmUninstallStep   = "pbm_uninstall"
	pbmDropUserStep    = "drop_pbm_user"
	pbmRefreshStep     = "refresh_backup_state"
	pbmFsCheckStep     = "pbm_fs_check"
	pbmConfigApplyStep = "pbm_config_apply"
	pbmStorageKeyStep  = "pbm_storage_key"

	pbmRecordsCheckStep = "pbm_records_check"
	pbmRecordsCleanStep = "pbm_records_clean"
)

// pbmReasonAgentPresent is the error code an install blocks with when a member runs a backup agent PMM did not install.
const pbmReasonAgentPresent = "pbm_agent_present"

// pbmReasonVersionTooOld is why an install recorded for a release older than PMM installs goes no further.
const pbmReasonVersionTooOld = "pbm_version_too_old"

// Error codes a configure blocks with when a target member's backup agent is not PMM's running release, or its storage
// key file can be read by others than root.
const (
	pbmReasonAgentMissing    = "pbm_agent_missing"
	pbmReasonVersionMismatch = "pbm_version_mismatch"
	pbmReasonKeyFileTooOpen  = "pbm_key_file_too_open"
)

// pbmUnitActive is the systemd state of a running backup agent.
const pbmUnitActive = "active"

// pbmStorageKeyFile is the optional root-only file the backup agent reads storage keys from.
const pbmStorageKeyFile = "/etc/pbm-agent/storage.env"

// pbmKeyFileTooOpen is the storage key file state when its directory is a link, not a directory, not root's or writable
// by others, file or not, or the file is a link, not a regular file, not owned by root or open to its group or others.
const pbmKeyFileTooOpen = "too_open"

// pbmKeyFileOk is the state of a storage key file only root can read.
const pbmKeyFileOk = "ok"

// pbmMember is one data-bearing member with a service: a primary candidate for the user steps and, when
// HostStep is set, a target of the member's host step.
type pbmMember struct {
	MemberID     string `json:"member_id"`
	Host         string `json:"host"`
	ServiceID    string `json:"service_id"`
	NodeID       string `json:"node_id,omitempty"`
	ExecutorHost string `json:"executor_host,omitempty"`
	OS           string `json:"os,omitempty"`
	HostStep     bool   `json:"host_step,omitempty"`
	// PmmItems marks a member an earlier install left items on, so a backup agent there is PMM's to converge.
	PmmItems bool `json:"pmm_items,omitempty"`
}

// pbmParams is a backup-agent operation's sealed plan; it names the secrets it uses by id only.
type pbmParams struct {
	ClusterID          string      `json:"cluster_id"`
	ClusterName        string      `json:"cluster_name"`
	ReplicaSetID       string      `json:"replica_set_id"`
	ReplicaSetName     string      `json:"replica_set_name"`
	PbmVersion         string      `json:"pbm_version,omitempty"`
	AutomationUsername string      `json:"automation_username"`
	AutomationSecretID string      `json:"automation_secret_id"`
	PbmSecretID        string      `json:"pbm_secret_id,omitempty"`
	Members            []pbmMember `json:"members"`
	// Configure is a configure's change and configuration, which name the storage location.
	Configure *pbmConfigureParams `json:"configure,omitempty"`
	// Keys is what the operation does with the storage keys on the members.
	Keys *pbmKeyPlan `json:"keys,omitempty"`
	// Run is a backup's plan.
	Run *backupRunParams `json:"run,omitempty"`
	// Delete is the backup a delete removes.
	Delete *backupDeleteParams `json:"delete,omitempty"`
	// Check is the backup a restore check compares.
	Check *restoreCheckParams `json:"check,omitempty"`
	// Restore is what a restore of that backup was agreed to drop.
	Restore *restoreRunParams `json:"restore,omitempty"`
}

// pbmParamsOf reads a backup-agent operation's params, returning an empty value when they are unset or malformed.
func pbmParamsOf(op *models.OmOperation) pbmParams {
	params := pbmParams{}
	if len(op.Params) > 0 {
		_ = json.Unmarshal(op.Params, &params)
	}
	return params
}

// PbmInstallKind returns the kind that creates the backup agent's user, installs it on each data-bearing member,
// checks every agent reports and refreshes the backup state, holding only the cluster's backup lock.
func PbmInstallKind() OperationKind {
	return OperationKind{
		Kind:        pbmInstallKind,
		Resumable:   true,
		Deadline:    pbmDeadline,
		Attention:   AttentionPolicy{ExemptAll: true},
		AuthMethods: []string{"admin"},
		LockSet:     pbmLockSet,
		Steps:       pbmInstallSteps,
		CheckSet:    func(op *models.OmOperation) CheckSet { return pbmInstallCheckSet(pbmParamsOf(op)) },
		Subjects:    pbmSubjects,
		OnSucceeded: pbmInstallOnSucceeded,
		OnTerminal:  pbmInstallOnTerminal,
	}
}

// PbmUninstallKind returns the kind that, once confirmed, removes the agent PMM installed, drops its user and
// refreshes the backup state, holding only the cluster's backup lock.
func PbmUninstallKind() OperationKind {
	return OperationKind{
		Kind:           pbmUninstallKind,
		Resumable:      true,
		Deadline:       pbmDeadline,
		Attention:      AttentionPolicy{ExemptAll: true},
		AuthMethods:    []string{"admin"},
		ConfirmsFor:    func(models.OmOperationTrigger) bool { return true },
		LockSet:        pbmLockSet,
		Steps:          pbmUninstallSteps,
		CheckSet:       func(op *models.OmOperation) CheckSet { return pbmUninstallCheckSet(pbmParamsOf(op)) },
		Subjects:       pbmSubjects,
		OnEnterRunning: pbmUninstallOnEnterRunning,
		OnSucceeded:    pbmUninstallOnSucceeded,
	}
}

// pbmLockSet takes the cluster's exclusive backup lock, which every backup-agent and backup operation shares.
func pbmLockSet(op *models.OmOperation) []LockResource {
	return []LockResource{{Kind: "pbm_op", ID: pbmParamsOf(op).ClusterID, Mode: models.OmLockExclusive}}
}

// pbmSubjects returns the members whose host step runs, the subjects the readiness scan reads.
func pbmSubjects(op *models.OmOperation) []CheckSubject {
	params := pbmParamsOf(op)
	subjects := make([]CheckSubject, 0, len(params.Members))
	for _, member := range params.Members {
		if member.HostStep {
			subjects = append(subjects, CheckSubject{Kind: subjectKindMember, Key: member.MemberID})
		}
	}
	return subjects
}

// pbmAgentNodes returns the nodes of the members a backup-agent operation runs host steps on, by the member's id.
func pbmAgentNodes(op *models.OmOperation) map[string]string {
	nodes := make(map[string]string)
	for _, member := range pbmParamsOf(op).Members {
		if member.HostStep && member.NodeID != "" {
			nodes[member.MemberID] = member.NodeID
		}
	}
	return nodes
}

// pbmInstallSteps creates the user on the replica set, installs the agent on each member, verifies it, then
// refreshes the backup state.
func pbmInstallSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	plans := []StepPlan{pbmRunStep(params, pbmCreateUserStep)}
	plans = append(plans, pbmMemberSteps(params, pbmInstallStep)...)
	return append(plans, pbmRunStep(params, pbmVerifyStep), pbmRunStep(params, pbmRefreshStep))
}

// pbmUninstallSteps finds out that PBM is idle, removes the agent from each member PMM installed it on, clears the keys from PBM's
// records, drops the user, then refreshes the backup state.
func pbmUninstallSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	plans := append([]StepPlan{pbmRunStep(params, pbmRecordsCheckStep)}, pbmMemberSteps(params, pbmUninstallStep)...)
	return append(plans, pbmRunStep(params, pbmRecordsCleanStep), pbmRunStep(params, pbmDropUserStep), pbmRunStep(params, pbmRefreshStep))
}

// pbmConfigureSteps verifies the agents, checks that every member shares a filesystem storage's directory, changes the storage key
// on each member, applies the configuration through one unless PBM has it, then waits until PBM has read the storage.
func pbmConfigureSteps(op *models.OmOperation) []StepPlan {
	params := pbmParamsOf(op)
	plans := []StepPlan{pbmRunStep(params, pbmVerifyStep)}
	if pbmFilesystemPlan(params) {
		plans = append(plans, pbmRunStep(params, pbmFsCheckStep))
	}
	plans = append(plans, pbmKeySteps(params)...)
	if pbmAppliesConfig(params) {
		plans = append(plans, pbmRunStep(params, pbmConfigApplyStep))
	}
	return append(plans, pbmRunStep(params, pbmRefreshStep))
}

// pbmFilesystemPlan reports whether a configure applies a filesystem storage.
func pbmFilesystemPlan(params pbmParams) bool {
	return params.Configure != nil && pbmLeaf(params.Configure.Desired.Document, "storage.type") == storageTypeFilesystem
}

// pbmRunStep returns the named step on the replica set.
func pbmRunStep(params pbmParams, step string) StepPlan {
	return StepPlan{Phase: pbmRunPhase, Step: step, TargetKind: models.OmStepTargetReplicaSet, TargetID: params.ReplicaSetID}
}

// pbmMemberSteps returns the named member step for each member whose host step runs, in plan order.
func pbmMemberSteps(params pbmParams, step string) []StepPlan {
	plans := make([]StepPlan, 0, len(params.Members))
	for _, member := range params.Members {
		if member.HostStep {
			plans = append(plans, StepPlan{Phase: pbmMemberPhase, Step: step, TargetKind: models.OmStepTargetMember, TargetID: member.MemberID})
		}
	}
	return plans
}

// pbmInstallCheckSet blocks an install of a release older than PMM installs, or when a target member's agent cannot become
// root or already runs a backup agent.
func pbmInstallCheckSet(params pbmParams) CheckSet {
	return CheckSet{
		Facts: []CheckFact{
			{Name: factAgentElevation, MaxAge: pbmFactMaxAge},
			{Name: factPbmHostInstalled, MaxAge: pbmFactMaxAge},
		},
		Rules: []BlockingRule{pbmReleaseRule(params), pbmElevationRule(params), pbmAgentAbsentRule(params)},
	}
}

// pbmReleaseRule blocks an install of a release PMM does not install.
func pbmReleaseRule(params pbmParams) BlockingRule {
	return func(CheckContext) RuleResult {
		if pbmInstallable(params.PbmVersion) {
			return RuleResult{}
		}
		return RuleResult{Blocked: true, Reason: pbmReasonVersionTooOld}
	}
}

// pbmInstallable reports whether PMM installs a PBM release: the oldest one it restores with, or newer.
func pbmInstallable(release string) bool {
	version, err := goversion.NewVersion(release)
	return err == nil && !version.LessThan(goversion.Must(goversion.NewVersion(pbmOldestRestorable)))
}

// pbmUninstallCheckSet blocks an uninstall when a target member's agent cannot become root; a plan with no
// member step checks nothing.
func pbmUninstallCheckSet(params pbmParams) CheckSet {
	if len(pbmMemberSteps(params, pbmUninstallStep)) == 0 {
		return CheckSet{}
	}
	return CheckSet{
		Facts: []CheckFact{{Name: factAgentElevation, MaxAge: pbmFactMaxAge}},
		Rules: []BlockingRule{pbmElevationRule(params)},
	}
}

// pbmConfigureCheckSet blocks a configure or a backup operation unless each target member's agent can become root and runs PMM's
// release of the backup agent, with a storage key file only root reads and a systemd that can take a typed key it is to get.
func pbmConfigureCheckSet(params pbmParams) CheckSet {
	return CheckSet{
		Facts: []CheckFact{
			{Name: factAgentElevation, MaxAge: pbmFactMaxAge},
			{Name: factPbmHostInstalled, MaxAge: pbmFactMaxAge},
		},
		Rules:    []BlockingRule{pbmElevationRule(params), pbmAgentsRule(params), pbmKeyFileRule(params), pbmSystemdRule(params)},
		Digested: []string{factPbmHostUnitActive, factPbmHostPackageVersion, factPbmHostStorageKeyFile, factPbmHostSystemdVersion},
	}
}

// pbmKeyFileRule blocks when a target member reports its storage key file too open; a missing directory or a root-only
// one with no file passes, since the keys may come from an instance role, and so does a member reporting no state.
func pbmKeyFileRule(params pbmParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		for _, member := range params.Members {
			if member.HostStep && factString(ctx.SubjectFacts[member.MemberID], factPbmHostStorageKeyFile) == pbmKeyFileTooOpen {
				return RuleResult{Blocked: true, Reason: pbmReasonKeyFileTooOpen, Path: member.MemberID}
			}
		}
		return RuleResult{}
	}
}

// pbmSystemdRule blocks when a member that is to get a typed key reports a systemd too old for one, or none.
func pbmSystemdRule(params pbmParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		if !pbmPutsKey(params) {
			return RuleResult{}
		}
		for _, memberID := range params.Keys.Members {
			version := factOptionalInt32(ctx.SubjectFacts[memberID], factPbmHostSystemdVersion)
			if version == nil {
				return RuleResult{Blocked: true, Reason: pbmReasonSystemdUnknown, Path: memberID}
			}
			if *version < pbmOldestSystemd {
				return RuleResult{Blocked: true, Reason: pbmReasonSystemdTooOld, Path: memberID}
			}
		}
		return RuleResult{}
	}
}

// pbmAgentsRule blocks when a target member's backup agent is not installed and active, or runs another release than
// the one PMM installed, naming every member that does.
func pbmAgentsRule(params pbmParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		other := RuleResult{Blocked: true, Reason: pbmReasonVersionMismatch, Versions: map[string]string{}}
		for _, member := range params.Members {
			if !member.HostStep {
				continue
			}
			facts := ctx.SubjectFacts[member.MemberID]
			installed, _ := facts[factPbmHostInstalled].(bool)
			if !installed || factString(facts, factPbmHostUnitActive) != pbmUnitActive {
				return RuleResult{Blocked: true, Reason: pbmReasonAgentMissing, Path: member.MemberID}
			}
			version := factString(facts, factPbmHostPackageVersion)
			if pbmSameRelease(version, params.PbmVersion) {
				continue
			}
			if !backupVersion.MatchString(version) {
				version = ""
			}
			other.Path = cmp.Or(other.Path, member.MemberID)
			other.Versions[member.MemberID] = version
		}
		if len(other.Versions) > 0 {
			return other
		}
		return RuleResult{}
	}
}

// pbmElevationRule applies the shared elevation gate to the members whose host step runs as root.
func pbmElevationRule(params pbmParams) BlockingRule {
	subjects := make([]elevationSubject, 0, len(params.Members))
	for _, member := range params.Members {
		subjects = append(subjects, elevationSubject{Key: member.MemberID, Skip: !member.HostStep})
	}
	return func(ctx CheckContext) RuleResult {
		return blockOnElevation(ctx, subjects)
	}
}

// pbmAgentAbsentRule blocks when a target member reports a backup agent PMM did not leave, or has not reported.
func pbmAgentAbsentRule(params pbmParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		for _, member := range params.Members {
			if !member.HostStep {
				continue
			}
			installed, ok := ctx.SubjectFacts[member.MemberID][factPbmHostInstalled].(bool)
			if !ok || (installed && !member.PmmItems) {
				return RuleResult{Blocked: true, Reason: pbmReasonAgentPresent, Path: member.MemberID}
			}
		}
		return RuleResult{}
	}
}

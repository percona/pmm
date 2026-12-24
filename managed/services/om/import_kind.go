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
	"encoding/json"
	"time"

	"github.com/percona/pmm/managed/models"
)

// importKind is the operation kind that adopts an already-running replica set as a managed cluster,
// without restarting a member. Its scan profile is derived as importKind+"_check".
const importKind = "import"

// Import origins, stored in importParams.Origin: a fresh adoption creates the cluster record, a reuse
// binds a pre-epic install that was migrated to monitored (S1 D2) and creates no new rows.
const (
	importOriginImported  = "imported"
	importOriginInstalled = "installed"
)

// Import credential routes, stored in importParams.Route: with admin credentials PMM creates the
// automation user itself; with show-command PMM shows a createUser command and verifies the result.
const (
	importRouteAdminCreds  = "admin_creds"
	importRouteShowCommand = "show_command"
)

// subjectKindImportCandidate labels a replica-set member (or the seed, before members are known) as an
// import subject, the key its import_check facts are read under (the host).
const subjectKindImportCandidate = "import_candidate"

// Import discovery facts the import_check scan stores for the seed subject: the replica set's name and
// its members, from replSetGetConfig; SealPlan expands the plan from them.
const (
	factReplSetName     = "import.replset_name"
	factReplSetConfig   = "import.replset_config"
	factImportIsArbiter = "import.is_arbiter"
)

// Import eligibility reason-codes stored in om_operations.error_code when the elevation gate refuses an
// import whose member runs a pmm-agent that cannot escalate to manage its mongod.
const (
	importReasonCannotElevate   = "agent_cannot_elevate"
	importReasonSudoLimited     = "agent_sudo_limited"
	importReasonNoNewPrivileges = "agent_no_new_privileges"
)

// importFactMaxAge bounds how old an import-readiness fact may be before it reads as missing.
const (
	importFactMaxAge = 5 * time.Minute
	// An import still queued or running after importDeadline is timed out.
	importDeadline = 30 * time.Minute
)

// importAdminSecretTTL bounds how long the operation-scoped administrator secret lives before the import
// is cancelled and the secret deleted (D9); it is never longer than one hour.
const importAdminSecretTTL = time.Hour

// importMember is a preallocated member in the sealed plan: its UUID is the row the confirm transaction
// locks and inserts, bound to the host the scan resolved and the PMM node that host maps to.
type importMember struct {
	MemberID       string  `json:"member_id"`
	Host           string  `json:"host"`
	RSMemberID     int32   `json:"rs_member_id"`
	NodeID         *string `json:"node_id,omitempty"`
	ServiceID      *string `json:"service_id,omitempty"`
	IsArbiter      bool    `json:"is_arbiter,omitempty"`
	AgentElevation string  `json:"agent_elevation,omitempty"`
	AgentUser      *string `json:"agent_user,omitempty"`
}

// importParams is an import operation's sealed, non-secret plan in om_operations.params: the connection
// inputs the trigger seals and the cluster and member UUIDs the report preallocates, never a password.
type importParams struct {
	SeedServiceID  string         `json:"seed_service_id"`
	SeedHost       string         `json:"seed_host,omitempty"`
	AuthSource     string         `json:"auth_source,omitempty"`
	Mechanism      string         `json:"mechanism,omitempty"`
	AdminSecretID  string         `json:"admin_secret_id,omitempty"`
	TLSCARef       string         `json:"tls_ca_ref,omitempty"`
	TLSClientRef   string         `json:"tls_client_ref,omitempty"`
	ProjectID      string         `json:"project_id,omitempty"`
	Route          string         `json:"route"`
	Origin         string         `json:"origin"`
	ClusterID      string         `json:"cluster_id,omitempty"`
	ReplicaSetID   string         `json:"replica_set_id,omitempty"`
	ReplicaSetName string         `json:"replica_set_name,omitempty"`
	Members        []importMember `json:"members,omitempty"`
}

// importParamsOf reads an import operation's params, returning an empty value when they are unset or
// malformed; the trigger validates the connection inputs before the row is written.
func importParamsOf(op *models.OmOperation) importParams {
	params := importParams{}
	if len(op.Params) > 0 {
		_ = json.Unmarshal(op.Params, &params)
	}
	return params
}

// ImportKind returns the import kind: cluster-less until confirm creates the record, confirmable,
// resumable, and locking the preallocated member rows its sealed plan carries.
func ImportKind() OperationKind {
	return OperationKind{
		Kind:        importKind,
		ClusterLess: true,
		Resumable:   true,
		Deadline:    importDeadline,
		Attention:   AttentionPolicy{ExemptAll: true},
		AuthMethods: []string{"admin"},
		ConfirmsFor: func(models.OmOperationTrigger) bool { return true },
		LockSet: func(op *models.OmOperation) []LockResource {
			params := importParamsOf(op)
			resources := make([]LockResource, 0, len(params.Members))
			for _, member := range params.Members {
				resources = append(resources, LockResource{Kind: "member", ID: member.MemberID, Mode: models.OmLockExclusive})
			}
			return resources
		},
		Steps:           importSteps,
		OnVerifyPending: importMintAutomationSecret,
		OnEnterRunning:  importOnEnterRunning,
		OnSucceeded:     importOnSucceeded,
		OnTerminal:      importOnTerminal,
		CheckSet:        importCheckSet,
		SealPlan:        importSealPlan,
		Subjects:        importSubjects,
		RequiresVerify:  importRequiresVerify,
	}
}

// importRequiresVerify gates the show-command route on a credentialed check that the operator created the
// automation user; the admin-credential route creates it itself and needs no gate.
func importRequiresVerify(op *models.OmOperation) bool {
	params := importParamsOf(op)
	return params.Route == importRouteShowCommand && len(params.Members) > 0
}

// importSubjects yields the seed host alone until SealPlan has expanded the plan, then one subject per
// discovered member; its facts are read under the host key.
func importSubjects(op *models.OmOperation) []CheckSubject {
	params := importParamsOf(op)
	if len(params.Members) == 0 {
		if params.SeedHost == "" {
			return nil
		}
		return []CheckSubject{{Kind: subjectKindImportCandidate, Key: params.SeedHost}}
	}
	subjects := make([]CheckSubject, 0, len(params.Members))
	for _, member := range params.Members {
		if member.IsArbiter && member.ServiceID == nil {
			continue
		}
		subjects = append(subjects, CheckSubject{Kind: subjectKindImportCandidate, Key: member.Host})
	}
	return subjects
}

// importCheckSet declares import readiness's rules over the scanned replica set, which read the seed's
// subject-scoped facts; it declares the members' elevation with a max age so a stale measurement re-scans.
func importCheckSet(op *models.OmOperation) CheckSet {
	params := importParamsOf(op)
	facts := []CheckFact{}
	if len(params.Members) > 0 {
		facts = append(facts, CheckFact{Name: factAgentElevation, MaxAge: importFactMaxAge})
		facts = append(facts, CheckFact{Name: factImportIsArbiter, MaxAge: importFactMaxAge})
	}
	return CheckSet{
		Facts: facts,
		Rules: []BlockingRule{
			seedConfigReadableRule(params),
			importElevationRule(params),
		},
	}
}

// importElevationRule refuses an import whose data member reports a pmm-agent that cannot become root to
// manage its mongod; an arbiter is skipped, and a member with a missing or unreadable fact fails closed.
func importElevationRule(params importParams) BlockingRule {
	sharedHosts := membersSharingHost(params.Members)
	return func(ctx CheckContext) RuleResult {
		for _, member := range params.Members {
			if member.IsArbiter || (!sharedHosts[member.Host] && subjectReportsArbiter(ctx.SubjectFacts[member.Host])) {
				continue
			}
			if res := elevationResult(ctx.SubjectFacts[member.Host], member.Host); res.Blocked {
				return res
			}
		}
		return RuleResult{}
	}
}

// elevationResult blocks when a subject's agent elevation cannot manage its mongod, failing closed on a
// missing or unreadable fact; a check set's MaxAge keeps a truly unmeasured subject in checking instead.
func elevationResult(facts map[string]any, path string) RuleResult {
	elevation, _ := facts[factAgentElevation].(string)
	if reason := importElevationReason(elevation); reason != "" {
		return RuleResult{Blocked: true, Reason: reason, Path: path}
	}
	return RuleResult{}
}

// subjectReportsArbiter reports whether a member's own import_check facts mark it an arbiter, which its
// credential-free hello reveals before discovery has recorded the role.
func subjectReportsArbiter(facts map[string]any) bool {
	arbiter, _ := facts[factImportIsArbiter].(bool)
	return arbiter
}

// membersSharingHost reports the member hosts more than one member shares, where a per-service arbiter fact
// keyed by host cannot tell those members apart, so the scan-reported role is not trusted for them.
func membersSharingHost(members []importMember) map[string]bool {
	count := make(map[string]int, len(members))
	for _, member := range members {
		count[member.Host]++
	}
	shared := make(map[string]bool)
	for host, n := range count {
		if n > 1 {
			shared[host] = true
		}
	}
	return shared
}

// importElevationReason returns the reason a measured elevation blocks an import, or empty when the
// agent runs as root or full sudo and so can manage the member; an unrecognised value fails closed.
func importElevationReason(elevation string) string {
	if elevationManages(elevation) {
		return ""
	}
	switch elevation {
	case elevationNoNewPrivileges:
		return importReasonNoNewPrivileges
	case elevationSudoLimited:
		return importReasonSudoLimited
	default:
		return importReasonCannotElevate
	}
}

// seedConfigReadableRule blocks when the seed's scanned replica-set configuration is present but yields no
// members, unless the plan already holds its members and so never reads that configuration.
func seedConfigReadableRule(params importParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		if len(params.Members) > 0 {
			return RuleResult{}
		}
		facts, ok := ctx.SubjectFacts[params.SeedHost]
		if !ok {
			return RuleResult{}
		}
		raw, ok := facts[factReplSetConfig]
		if !ok {
			return RuleResult{}
		}
		if len(buildImportMembers(raw)) == 0 {
			return RuleResult{Blocked: true, Reason: "the seed's replica-set configuration could not be read", Path: factReplSetConfig}
		}
		return RuleResult{}
	}
}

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

// releaseKind is the operation kind that stops PMM managing a cluster and hands it back to monitored,
// undoing what PMM created to manage it, without restarting a member or changing data.
const releaseKind = "release"

// Release step phase and name: one run-level step drops PMM's automation user from the replica set.
const (
	releaseRunPhase     = "run"
	releaseDropUserStep = "drop_automation_user"
)

// releaseDeadline bounds how long a release may stay queued and running before it is timed out.
const releaseDeadline = 30 * time.Minute

// releaseFactMaxAge bounds how old a release-readiness elevation fact may be before it reads as missing.
const releaseFactMaxAge = 5 * time.Minute

// releaseMember is one member a release may target to drop the automation user; the step connects to the
// primary, so every data-bearing member is a candidate the executor advances through until one is primary.
type releaseMember struct {
	MemberID  string  `json:"member_id"`
	Host      string  `json:"host"`
	ServiceID *string `json:"service_id,omitempty"`
	IsArbiter bool    `json:"is_arbiter,omitempty"`
}

// releaseParams is a release operation's sealed plan in om_operations.params: the cluster it releases, its
// live replica set and members, and the automation user, secret and owned item the run undoes.
type releaseParams struct {
	ClusterID          string          `json:"cluster_id"`
	ClusterName        string          `json:"cluster_name"`
	Origin             string          `json:"origin"`
	ReplicaSetID       string          `json:"replica_set_id"`
	ReplicaSetName     string          `json:"replica_set_name"`
	AutomationUsername string          `json:"automation_username,omitempty"`
	AutomationSecretID string          `json:"automation_secret_id,omitempty"`
	AutomationItemID   string          `json:"automation_item_id,omitempty"`
	Members            []releaseMember `json:"members,omitempty"`
}

// releaseParamsOf reads a release operation's params, returning an empty value when they are unset or
// malformed; the trigger seals them before the row is written.
func releaseParamsOf(op *models.OmOperation) releaseParams {
	params := releaseParams{}
	if len(op.Params) > 0 {
		_ = json.Unmarshal(op.Params, &params)
	}
	return params
}

// ReleaseKind returns the release kind: it locks the cluster and its members, exempts attention, confirms
// before anything is removed, resumes a failed run, and gates on each data member's agent being able to elevate.
func ReleaseKind() OperationKind {
	return OperationKind{
		Kind:        releaseKind,
		Resumable:   true,
		Deadline:    releaseDeadline,
		Attention:   AttentionPolicy{ExemptAll: true},
		AuthMethods: []string{"admin"},
		ConfirmsFor: func(models.OmOperationTrigger) bool { return true },
		LockSet: func(op *models.OmOperation) []LockResource {
			params := releaseParamsOf(op)
			resources := make([]LockResource, 0, len(params.Members)+1)
			resources = append(resources, LockResource{Kind: "cluster", ID: params.ClusterID, Mode: models.OmLockExclusive})
			for _, member := range params.Members {
				resources = append(resources, LockResource{Kind: "member", ID: member.MemberID, Mode: models.OmLockExclusive})
			}
			return resources
		},
		Steps:       releaseSteps,
		OnSucceeded: releaseOnSucceeded,
		CheckSet:    func(op *models.OmOperation) CheckSet { return releaseCheckSet(releaseParamsOf(op)) },
		Subjects: func(op *models.OmOperation) []CheckSubject {
			params := releaseParamsOf(op)
			subjects := make([]CheckSubject, 0, len(params.Members))
			for _, member := range params.Members {
				if member.IsArbiter || member.ServiceID == nil {
					continue
				}
				subjects = append(subjects, CheckSubject{Kind: subjectKindMember, Key: member.MemberID})
			}
			return subjects
		},
	}
}

// releaseCheckSet gates a release on every data-bearing member's pmm-agent being able to become root to drop
// the automation user; it applies only while that user exists, and ages the elevation fact so a stale one re-scans.
func releaseCheckSet(params releaseParams) CheckSet {
	if params.AutomationSecretID == "" {
		return CheckSet{}
	}
	hasDataMember := false
	for _, member := range params.Members {
		if !member.IsArbiter && member.ServiceID != nil {
			hasDataMember = true
			break
		}
	}
	if !hasDataMember {
		return CheckSet{}
	}
	return CheckSet{
		Facts: []CheckFact{{Name: factAgentElevation, MaxAge: releaseFactMaxAge}},
		Rules: []BlockingRule{releaseElevationRule(params)},
	}
}

// releaseElevationRule refuses a release whose data-bearing member runs a pmm-agent that cannot become root
// to drop the automation user; a member with no elevation fact is left for a later scan, an arbiter skipped.
func releaseElevationRule(params releaseParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		for _, member := range params.Members {
			if member.IsArbiter || member.ServiceID == nil {
				continue
			}
			elevation, ok := ctx.SubjectFacts[member.MemberID][factAgentElevation].(string)
			if !ok || elevation == "" {
				continue
			}
			if reason := importElevationReason(elevation); reason != "" {
				return RuleResult{Blocked: true, Reason: reason, Path: member.MemberID}
			}
		}
		return RuleResult{}
	}
}

// releaseSteps returns the release's one run-level step when the cluster has a PMM automation user to drop;
// a cluster whose automation secret is already gone dispatches none and finalises on an empty step set.
func releaseSteps(op *models.OmOperation) []StepPlan {
	params := releaseParamsOf(op)
	if params.AutomationSecretID == "" {
		return nil
	}
	return []StepPlan{{
		Phase:      releaseRunPhase,
		Step:       releaseDropUserStep,
		TargetKind: models.OmStepTargetReplicaSet,
		TargetID:   params.ReplicaSetID,
	}}
}

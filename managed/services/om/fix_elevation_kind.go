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

// fixElevationKind is the check-only operation kind that verifies a managed cluster's members can elevate.
const fixElevationKind = "fix_elevation"

// fixElevationDeadline bounds how long a fix-elevation operation may stay queued and running.
const fixElevationDeadline = 30 * time.Minute

// fixElevationFactMaxAge bounds how old a member's elevation fact may be before it reads as missing.
const fixElevationFactMaxAge = 5 * time.Minute

// fixElevationMember is one member a fix-elevation operation checks the pmm-agent elevation of; an arbiter
// or a member with no monitored service carries no elevation fact and is skipped.
type fixElevationMember struct {
	MemberID  string  `json:"member_id"`
	Host      string  `json:"host"`
	ServiceID *string `json:"service_id,omitempty"`
	IsArbiter bool    `json:"is_arbiter,omitempty"`
}

// fixElevationParams is a fix-elevation operation's sealed plan: the cluster it checks and the members it
// targets, all of the cluster's data members for a cluster-wide fix or a single member for a per-member one.
type fixElevationParams struct {
	ClusterID   string               `json:"cluster_id"`
	ClusterName string               `json:"cluster_name"`
	Members     []fixElevationMember `json:"members,omitempty"`
}

// fixElevationParamsOf reads a fix-elevation operation's params, returning an empty value when they are
// unset or malformed; the trigger seals them before the row is written.
func fixElevationParamsOf(op *models.OmOperation) fixElevationParams {
	params := fixElevationParams{}
	if len(op.Params) > 0 {
		_ = json.Unmarshal(op.Params, &params)
	}
	return params
}

// FixElevationKind returns the check-only fix-elevation kind: it shares the cluster and member locks, exempts
// attention, resumes on re-check, and blocks when a target member's pmm-agent cannot become root.
func FixElevationKind() OperationKind {
	return OperationKind{
		Kind:        fixElevationKind,
		Resumable:   true,
		Deadline:    fixElevationDeadline,
		Attention:   AttentionPolicy{ExemptAll: true},
		AuthMethods: []string{"admin"},
		LockSet: func(op *models.OmOperation) []LockResource {
			params := fixElevationParamsOf(op)
			resources := make([]LockResource, 0, len(params.Members)+1)
			resources = append(resources, LockResource{Kind: "cluster", ID: params.ClusterID, Mode: models.OmLockShared})
			for _, member := range params.Members {
				resources = append(resources, LockResource{Kind: "member", ID: member.MemberID, Mode: models.OmLockShared})
			}
			return resources
		},
		Steps:    fixElevationSteps,
		CheckSet: func(op *models.OmOperation) CheckSet { return fixElevationCheckSet(fixElevationParamsOf(op)) },
		Subjects: func(op *models.OmOperation) []CheckSubject {
			params := fixElevationParamsOf(op)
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

// fixElevationSteps returns no step: a fix-elevation operation only checks elevation, so it finalises on an
// empty step set once the check set passes.
func fixElevationSteps(*models.OmOperation) []StepPlan {
	return nil
}

// fixElevationCheckSet declares the agent-elevation fact for each target member and the rule that blocks when
// one cannot become root; a plan with no data-bearing member checks nothing and the operation succeeds at once.
func fixElevationCheckSet(params fixElevationParams) CheckSet {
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
		Facts: []CheckFact{{Name: factAgentElevation, MaxAge: fixElevationFactMaxAge}},
		Rules: []BlockingRule{fixElevationRule(params)},
	}
}

// fixElevationRule blocks when a target data-bearing member runs a pmm-agent that cannot become root; a member
// with no elevation fact yet is left for a later scan, and an arbiter is skipped.
func fixElevationRule(params fixElevationParams) BlockingRule {
	return func(ctx CheckContext) RuleResult {
		for _, member := range params.Members {
			if member.IsArbiter || member.ServiceID == nil {
				continue
			}
			elevation, ok := ctx.SubjectFacts[member.MemberID][factAgentElevation].(string)
			if !ok || elevation == "" {
				continue
			}
			if reason := agentElevationBlockReason(elevation); reason != "" {
				return RuleResult{Blocked: true, Reason: reason, Path: member.MemberID}
			}
		}
		return RuleResult{}
	}
}

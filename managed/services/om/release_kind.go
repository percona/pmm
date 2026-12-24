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
// before anything is removed, resumes a failed run, and needs no scan (its report is PMM's own records).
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
		Steps:          releaseSteps,
		OnEnterRunning: releaseOnEnterRunning,
		OnSucceeded:    releaseOnSucceeded,
		// Release needs no agent elevation today; a day-2 step that needs root (e.g. PBM removal) re-requires it here
		// with factAgentElevation and a rule over the members via blockOnElevation, dispatched via a sudo interpreter.
		CheckSet: func(*models.OmOperation) CheckSet { return CheckSet{} },
		Subjects: func(*models.OmOperation) []CheckSubject { return nil },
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

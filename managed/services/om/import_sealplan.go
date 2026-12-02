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

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/percona/pmm/managed/models"
)

// importSealPlan expands an import's plan from the seed's replSetGetConfig facts, preallocating a member
// per replica-set member plus the cluster and set ids, exactly once (the fixpoint: Changed false after).
func importSealPlan(op *models.OmOperation, _ map[string]any, subjectFacts map[string]map[string]any) (SealOutcome, error) {
	params := importParamsOf(op)
	if len(params.Members) > 0 {
		// The plan is sealed; the show-a-command route stays checking until PMM has verified the operator
		// created the automation user, so an unverified import can never reach confirmation.
		if params.Route == importRouteShowCommand && !importAutomationVerified(params.SeedHost, subjectFacts) {
			return SealOutcome{Pending: true}, nil
		}
		return SealOutcome{}, nil
	}
	seedFacts, ok := subjectFacts[params.SeedHost]
	if !ok {
		return SealOutcome{Pending: true}, nil
	}
	rawConfig, ok := seedFacts[factReplSetConfig]
	if !ok {
		return SealOutcome{Pending: true}, nil
	}
	members := buildImportMembers(rawConfig)
	if len(members) == 0 {
		return SealOutcome{}, nil
	}

	params.ClusterID = uuid.New().String()
	params.ReplicaSetID = uuid.New().String()
	params.Members = members
	if name, ok := seedFacts[factReplSetName].(string); ok {
		params.ReplicaSetName = name
	}
	sealed, err := json.Marshal(params)
	if err != nil {
		return SealOutcome{}, status.Errorf(codes.Internal, "failed to seal the import plan: %s", err)
	}
	return SealOutcome{Params: sealed, Changed: true}, nil
}

// importAutomationVerified reports whether the import_check scan has confirmed the operator created PMM's
// automation user, read from the seed subject's facts; absent or false keeps the import checking.
func importAutomationVerified(seedHost string, subjectFacts map[string]map[string]any) bool {
	facts, ok := subjectFacts[seedHost]
	if !ok {
		return false
	}
	verified, _ := facts[factAutomationVerified].(bool)
	return verified
}

// buildImportMembers turns the seed's replSetGetConfig member list into preallocated import members, each
// with a fresh id; a config that is not a readable member list yields none, which the check set blocks.
func buildImportMembers(raw any) []importMember {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	members := make([]importMember, 0, len(list))
	for _, entry := range list {
		fields, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		host, _ := fields["host"].(string)
		if host == "" {
			continue
		}
		member := importMember{MemberID: uuid.New().String(), Host: host}
		if id, ok := fields["rs_member_id"].(float64); ok {
			member.RSMemberID = int32(id)
		}
		if arbiter, ok := fields["arbiter"].(bool); ok {
			member.IsArbiter = arbiter
		}
		members = append(members, member)
	}
	return members
}

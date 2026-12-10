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

// importSealPlan expands an import's plan from the seed's replSetGetConfig facts and annotates each member's
// measured agent elevation; a pre-sealed plan pends until the import_check scan observes a member first.
func importSealPlan(op *models.OmOperation, _ map[string]any, subjectFacts map[string]map[string]any) (SealOutcome, error) {
	params := importParamsOf(op)
	changed := false
	if len(params.Members) == 0 {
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
		changed = true
	} else if !membersScanned(params.Members, subjectFacts) {
		return SealOutcome{Pending: true}, nil
	}
	if annotateMemberElevation(params.Members, subjectFacts) {
		changed = true
	}
	if !changed {
		return SealOutcome{}, nil
	}
	sealed, err := json.Marshal(params)
	if err != nil {
		return SealOutcome{}, status.Errorf(codes.Internal, "failed to seal the import plan: %s", err)
	}
	return SealOutcome{Params: sealed, Changed: true}, nil
}

// annotateMemberElevation copies each member's measured agent elevation, user and arbiter role from the
// subject facts keyed by member host, reporting whether any value was newly set so the seal converges.
func annotateMemberElevation(members []importMember, subjectFacts map[string]map[string]any) bool {
	sharedHosts := membersSharingHost(members)
	changed := false
	for i := range members {
		facts, ok := subjectFacts[members[i].Host]
		if !ok {
			continue
		}
		if elevation, ok := facts[factAgentElevation].(string); ok && members[i].AgentElevation != elevation {
			members[i].AgentElevation = elevation
			changed = true
		}
		user, ok := facts[factAgentUser].(string)
		if ok && validAgentUser(user) && (members[i].AgentUser == nil || *members[i].AgentUser != user) {
			value := user
			members[i].AgentUser = &value
			changed = true
		}
		if arbiter, ok := facts[factImportIsArbiter].(bool); ok && arbiter && !sharedHosts[members[i].Host] && !members[i].IsArbiter {
			members[i].IsArbiter = true
			changed = true
		}
	}
	return changed
}

// membersScanned reports whether the import_check scan has observed any member; the scan commits all its
// subjects together and keys them by member host, so one present member means the gate may read elevation.
func membersScanned(members []importMember, subjectFacts map[string]map[string]any) bool {
	for i := range members {
		if _, ok := subjectFacts[members[i].Host]; ok {
			return true
		}
	}
	return false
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

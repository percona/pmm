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

// Agent-elevation reason-codes stored in om_operations.error_code; the string values are a wire contract
// the UI maps, so they must not change.
const (
	elevationReasonCannotElevate   = "agent_cannot_elevate"
	elevationReasonSudoLimited     = "agent_sudo_limited"
	elevationReasonNoNewPrivileges = "agent_no_new_privileges"
)

// elevationSubject names one subject an elevation gate checks by its SubjectFacts key, Skip set for a member
// whose agent need not elevate (an arbiter or service-less member runs no managed mongod).
type elevationSubject struct {
	Key  string
	Skip bool
}

// blockOnElevation blocks when any non-skipped subject's pmm-agent cannot become root to manage its mongod,
// failing closed on a missing or unreadable fact.
func blockOnElevation(ctx CheckContext, subjects []elevationSubject) RuleResult {
	for _, subject := range subjects {
		if subject.Skip {
			continue
		}
		elevation, _ := ctx.SubjectFacts[subject.Key][factAgentElevation].(string)
		if reason := agentElevationBlockReason(elevation); reason != "" {
			return RuleResult{Blocked: true, Reason: reason, Path: subject.Key}
		}
	}
	return RuleResult{}
}

// agentElevationBlockReason returns the reason a measured elevation blocks an operation that needs root, or
// empty when the agent is root or full sudo; an unrecognised value fails closed.
func agentElevationBlockReason(elevation string) string {
	if elevationManages(elevation) {
		return ""
	}
	switch elevation {
	case elevationNoNewPrivileges:
		return elevationReasonNoNewPrivileges
	case elevationSudoLimited:
		return elevationReasonSudoLimited
	default:
		return elevationReasonCannotElevate
	}
}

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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// GetImportReport returns an import operation's review report: the replica set PMM discovered and will
// adopt, its members and whether PMM already monitors each, redacted of the operation's params and credentials.
func (s *Service) GetImportReport(ctx context.Context, req *omv1.GetImportReportRequest) (*omv1.GetImportReportResponse, error) {
	op, _, err := getOperation(s.db.Querier, req.GetOperationId())
	if err != nil {
		return nil, operationReadError(err)
	}
	if op.Kind != importKind {
		return nil, status.Errorf(codes.FailedPrecondition, "operation '%s' is not an import", op.ID)
	}
	params := importParamsOf(op)
	report := &omv1.ImportReport{
		OperationId:    op.ID,
		ReplicaSetName: params.ReplicaSetName,
		Route:          params.Route,
		Origin:         params.Origin,
		ReportDigest:   op.ReportDigest,
		Ready:          op.Status == models.OmOperationAwaitingConfirmation,
	}
	if params.ClusterID != "" {
		clusterID := params.ClusterID
		report.ClusterId = &clusterID
	}
	factsByHost := s.importPbmFacts(ctx, params.Members)
	report.Members = make([]*omv1.ImportReportMember, 0, len(params.Members))
	for _, member := range params.Members {
		protoMember := importReportMember(member)
		if facts := factsByHost[member.Host]; len(facts) > 0 {
			applyPbmImportFacts(protoMember, facts)
		}
		report.Members = append(report.Members, protoMember)
	}
	report.PbmAdvisories = pbmImportAdvisories(params.Members, factsByHost)
	if params.Route == importRouteShowCommand && importMayHaveOrphanedUser(op.Status) {
		command := buildDropUserCommand(automationUsername)
		report.ManualRemovalCommand = &command
	}
	return &omv1.GetImportReportResponse{Report: report}, nil
}

// importMayHaveOrphanedUser reports whether a terminal show-command import could have left the operator's
// hand-created automation user behind, so the report can offer its removal command.
func importMayHaveOrphanedUser(opStatus models.OmOperationStatus) bool {
	return IsTerminalStatus(opStatus) && opStatus != models.OmOperationSucceeded
}

// RevealImportCommand returns a show-a-command import's createUser command, with the generated automation
// password, so a viewer reading the review report never sees the credential.
func (s *Service) RevealImportCommand(_ context.Context, req *omv1.RevealImportCommandRequest) (*omv1.RevealImportCommandResponse, error) {
	op, _, err := getOperation(s.db.Querier, req.GetOperationId())
	if err != nil {
		return nil, operationReadError(err)
	}
	params := importParamsOf(op)
	if op.Kind != importKind || params.Route != importRouteShowCommand {
		return nil, status.Errorf(codes.FailedPrecondition, "operation '%s' has no show-a-command import credential", op.ID)
	}
	if op.Status != models.OmOperationVerifyPending {
		return nil, status.Error(codes.FailedPrecondition, "the import command is available only while the operation is verify_pending")
	}
	password, err := operationScopedAutomationPassword(s.db.Querier, op.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read the import automation secret: %s", err)
	}
	command := buildCreateUserCommand(automationUsername, password, automationUserRoles)
	return &omv1.RevealImportCommandResponse{Command: command}, nil
}

// importPbmFacts reads each candidate member's import-check observation, keyed by host, so the report
// can fold in the members' backup-agent host facts; a member with none is simply absent from the map.
func (s *Service) importPbmFacts(ctx context.Context, members []importMember) map[string]map[string]any {
	factsByHost := make(map[string]map[string]any, len(members))
	if s.pbmFactReader == nil {
		return factsByHost
	}
	for _, member := range members {
		facts, _, err := s.pbmFactReader.Observation(ctx, subjectKindImportCandidate, member.Host, scanProfileImportCheck)
		if err != nil {
			s.l.WithField("host", member.Host).WithError(err).Warn("failed to read a member's backup host facts for the import report")
			continue
		}
		if len(facts) > 0 {
			factsByHost[member.Host] = facts
		}
	}
	return factsByHost
}

// importReportMember maps a sealed member plan to the report's wire form: the discovered topology and
// whether PMM already monitors the member, never a credential.
func importReportMember(member importMember) *omv1.ImportReportMember {
	return &omv1.ImportReportMember{
		MemberId:       member.MemberID,
		Host:           member.Host,
		RsMemberId:     member.RSMemberID,
		IsArbiter:      member.IsArbiter,
		Monitored:      member.NodeID != nil && member.ServiceID != nil,
		NodeId:         member.NodeID,
		ServiceId:      member.ServiceID,
		AgentElevation: agentElevationToProto(member.AgentElevation),
		AgentUser:      member.AgentUser,
	}
}

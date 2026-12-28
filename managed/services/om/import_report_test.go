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
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func importReportService(t *testing.T, db *reform.DB) *Service {
	t.Helper()
	return &Service{db: db, l: logrus.WithField("test", t.Name())}
}

func insertImportOpForReport(t *testing.T, db *reform.DB, st models.OmOperationStatus, members []importMember) *models.OmOperation {
	t.Helper()
	digest := "digest-1"
	params, err := json.Marshal(importParams{
		Route: importRouteAdminCreds, Origin: importOriginImported,
		ReplicaSetName: "rs0", ReplicaSetID: uuid.New().String(),
		ClusterID: uuid.New().String(), Members: members,
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: importKind, KindVersion: 1,
		Status: st, Version: 1, ParamsRevision: 1, ReportDigest: &digest,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func TestGetImportReportDescribesTheDiscoveredReplicaSet(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)
	nodeID := "node-1"
	serviceID := "svc-1"
	op := insertImportOpForReport(t, db, models.OmOperationAwaitingConfirmation, []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0, NodeID: &nodeID, ServiceID: &serviceID},
		{MemberID: uuid.New().String(), Host: "arb", RSMemberID: 1, IsArbiter: true},
	})

	resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
	require.NoError(t, err)
	report := resp.Report
	assert.Equal(t, "rs0", report.ReplicaSetName)
	assert.Equal(t, importRouteAdminCreds, report.Route)
	assert.Equal(t, importOriginImported, report.Origin)
	assert.True(t, report.Ready, "an awaiting-confirmation import is ready to confirm")
	require.NotNil(t, report.ReportDigest)
	assert.Equal(t, "digest-1", *report.ReportDigest)

	require.Len(t, report.Members, 2)
	assert.Equal(t, "node-a", report.Members[0].Host)
	assert.True(t, report.Members[0].Monitored, "a member with a node and service is monitored")
	assert.False(t, report.Members[0].IsArbiter)
	assert.Equal(t, "arb", report.Members[1].Host)
	assert.True(t, report.Members[1].IsArbiter)
	assert.False(t, report.Members[1].Monitored, "a member with no node or service is not monitored")
}

func TestGetImportReportSurfacesMemberElevation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)
	user := "mongod"
	op := insertImportOpForReport(t, db, models.OmOperationFailed, []importMember{
		{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0, AgentElevation: elevationNone, AgentUser: &user},
		{MemberID: uuid.New().String(), Host: "node-b", RSMemberID: 1, AgentElevation: elevationRoot},
	})

	resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
	require.NoError(t, err)
	require.Len(t, resp.Report.Members, 2)
	assert.Equal(t, omv1.AgentElevation_AGENT_ELEVATION_NONE, resp.Report.Members[0].AgentElevation)
	require.NotNil(t, resp.Report.Members[0].AgentUser)
	assert.Equal(t, "mongod", *resp.Report.Members[0].AgentUser)
	assert.Equal(t, omv1.AgentElevation_AGENT_ELEVATION_ROOT, resp.Report.Members[1].AgentElevation)
	assert.Nil(t, resp.Report.Members[1].AgentUser, "an unmeasured user stays unset")
}

func TestGetImportReportIsNotReadyWhileChecking(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)
	op := insertImportOpForReport(t, db, models.OmOperationChecking,
		[]importMember{{MemberID: uuid.New().String(), Host: "node-a"}})

	resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
	require.NoError(t, err)
	assert.False(t, resp.Report.Ready, "a checking import is not yet ready to confirm")
}

func insertShowCommandImportOp(t *testing.T, db *reform.DB, st models.OmOperationStatus) *models.OmOperation {
	t.Helper()
	params, err := json.Marshal(importParams{
		Route: importRouteShowCommand, Origin: importOriginImported,
		ReplicaSetName: "rs0", ReplicaSetID: uuid.New().String(), ClusterID: uuid.New().String(),
		Members: []importMember{{MemberID: uuid.New().String(), Host: "node-a", RSMemberID: 0}},
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: importKind, KindVersion: 1,
		Status: st, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func TestRevealImportCommand(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)

	t.Run("verify_pending reveals the minted createUser command", func(t *testing.T) {
		op := insertShowCommandImportOp(t, db, models.OmOperationVerifyPending)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return importMintAutomationSecret(tx, op)
		}))

		resp, err := svc.RevealImportCommand(t.Context(), &omv1.RevealImportCommandRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Contains(t, resp.Command, automationUsername)
		assert.Contains(t, resp.Command, "createUser")
	})

	t.Run("a non-verify_pending import reveals nothing", func(t *testing.T) {
		op := insertShowCommandImportOp(t, db, models.OmOperationAwaitingConfirmation)
		_, err := svc.RevealImportCommand(t.Context(), &omv1.RevealImportCommandRequest{OperationId: op.ID})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t, "the import command is available only while the operation is verify_pending", status.Convert(err).Message())
	})

	t.Run("an admin-credentials import has no command to reveal", func(t *testing.T) {
		op := insertImportOpForReport(t, db, models.OmOperationVerifyPending,
			[]importMember{{MemberID: uuid.New().String(), Host: "node-a"}})
		_, err := svc.RevealImportCommand(t.Context(), &omv1.RevealImportCommandRequest{OperationId: op.ID})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t, fmt.Sprintf("operation '%s' has no show-a-command import credential", op.ID), status.Convert(err).Message())
	})

	t.Run("a missing operation is not found", func(t *testing.T) {
		_, err := svc.RevealImportCommand(t.Context(), &omv1.RevealImportCommandRequest{OperationId: uuid.New().String()})
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
		assert.Equal(t, "operation not found", status.Convert(err).Message())
	})
}

func TestGetImportReportCarriesNoCredentialButFlagsAnOrphanRisk(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)

	t.Run("a verify_pending report carries neither the command nor a removal hint", func(t *testing.T) {
		op := insertShowCommandImportOp(t, db, models.OmOperationVerifyPending)
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return importMintAutomationSecret(tx, op)
		}))

		resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Nil(t, resp.Report.ManualRemovalCommand)
	})

	t.Run("a cancelled show-command import offers the manual removal command", func(t *testing.T) {
		op := insertShowCommandImportOp(t, db, models.OmOperationCancelled)
		resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		require.NotNil(t, resp.Report.ManualRemovalCommand)
		assert.Contains(t, *resp.Report.ManualRemovalCommand, automationUsername)
		assert.Contains(t, *resp.Report.ManualRemovalCommand, "dropUser")
	})

	t.Run("a failed show-command import offers no removal command while it can still resume", func(t *testing.T) {
		op := insertShowCommandImportOp(t, db, models.OmOperationFailed)
		resp, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
		require.NoError(t, err)
		assert.Nil(t, resp.Report.ManualRemovalCommand, "failed awaits Resume or Abandon, so the removal command waits for a terminal state")
	})
}

func TestImportMintAutomationSecretIsIdempotent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := insertShowCommandImportOp(t, db, models.OmOperationVerifyPending)
	mint := func() {
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return importMintAutomationSecret(tx, op)
		}))
	}
	mint()
	mint()

	var secrets int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM om_secrets WHERE operation_id = $1 AND purpose = $2 AND generation = $3",
		op.ID, importSecretAutomation, models.OmSecretPending).Scan(&secrets))
	assert.Equal(t, 1, secrets, "a resume back through verify_pending mints no second secret")
}

func TestGetImportReportRefusesANonImportOperation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := importReportService(t, db)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: uninstallKind, KindVersion: 1,
		Status: models.OmOperationChecking, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: []byte(`{}`), ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))

	_, err := svc.GetImportReport(t.Context(), &omv1.GetImportReportRequest{OperationId: op.ID})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

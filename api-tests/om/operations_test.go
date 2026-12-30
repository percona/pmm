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

// Package om contains PMM Server Operations for MongoDB API tests.
package om

import (
	"testing"

	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	omClient "github.com/percona/pmm/api/om/v1/json/client"
	omservice "github.com/percona/pmm/api/om/v1/json/client/om_service"
)

// The suite runs without PMM Extensions, so every OmService route is gated off: the service
// answers each call with a FailedPrecondition that names itself disabled, before the handler runs.

const omDisabled = "Service om.v1.OmService is disabled."

func TestRevealImportCommand(t *testing.T) {
	t.Parallel()

	params := &omservice.RevealImportCommandParams{
		OperationID: "00000000-0000-0000-0000-000000000000",
		Context:     pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.RevealImportCommand(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestListOperations(t *testing.T) {
	t.Parallel()

	clusterID := pmmapitests.TestString(t, "no-such-cluster")
	params := &omservice.ListOperationsParams{
		ClusterID: &clusterID,
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.ListOperations(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestInstallPbm(t *testing.T) {
	t.Parallel()

	version := "2.18.0"
	params := &omservice.InstallPbmParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      omservice.InstallPbmBody{PbmVersion: &version},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.InstallPbm(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestUninstallPbm(t *testing.T) {
	t.Parallel()

	params := &omservice.UninstallPbmParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      struct{}{},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.UninstallPbm(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestConfigurePbm(t *testing.T) {
	t.Parallel()

	params := &omservice.ConfigurePbmParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      omservice.ConfigurePbmBody{},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.ConfigurePbm(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetBackupConfigurePlan(t *testing.T) {
	t.Parallel()

	params := &omservice.GetBackupConfigurePlanParams{
		OperationID: "00000000-0000-0000-0000-000000000000",
		Context:     pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetBackupConfigurePlan(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestRunBackup(t *testing.T) {
	t.Parallel()

	params := &omservice.RunBackupParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      omservice.RunBackupBody{},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.RunBackup(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestListBackups(t *testing.T) {
	t.Parallel()

	params := &omservice.ListBackupsParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.ListBackups(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetBackupSchedule(t *testing.T) {
	t.Parallel()

	params := &omservice.GetBackupScheduleParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetBackupSchedule(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestListScheduledBackups(t *testing.T) {
	t.Parallel()

	params := &omservice.ListScheduledBackupsParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.ListScheduledBackups(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestDeleteBackup(t *testing.T) {
	t.Parallel()

	params := &omservice.DeleteBackupParams{
		BackupID: "00000000-0000-0000-0000-000000000000",
		Context:  pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.DeleteBackup(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestCheckRestore(t *testing.T) {
	t.Parallel()

	params := &omservice.CheckRestoreParams{
		BackupID: "00000000-0000-0000-0000-000000000000",
		Body:     struct{}{},
		Context:  pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.CheckRestore(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetRestoreCheck(t *testing.T) {
	t.Parallel()

	params := &omservice.GetRestoreCheckParams{
		OperationID: "00000000-0000-0000-0000-000000000000",
		Context:     pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetRestoreCheck(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetReleasePlan(t *testing.T) {
	t.Parallel()

	params := &omservice.GetReleasePlanParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetReleasePlan(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetReleaseReport(t *testing.T) {
	t.Parallel()

	params := &omservice.GetReleaseReportParams{
		OperationID: "00000000-0000-0000-0000-000000000000",
		Context:     pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetReleaseReport(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestListStorageKeys(t *testing.T) {
	t.Parallel()

	_, err := omClient.Default.OMService.ListStorageKeys(&omservice.ListStorageKeysParams{Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestConfirmStorageKeyReplaced(t *testing.T) {
	t.Parallel()

	params := &omservice.ConfirmStorageKeyReplacedParams{
		KeyRef:  "00000000-0000-0000-0000-000000000000",
		Body:    omservice.ConfirmStorageKeyReplacedBody{},
		Context: pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.ConfirmStorageKeyReplaced(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetBackupRisks(t *testing.T) {
	t.Parallel()

	params := &omservice.GetBackupRisksParams{
		BackupID: "00000000-0000-0000-0000-000000000000",
		Context:  pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.GetBackupRisks(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestAllowWrites(t *testing.T) {
	t.Parallel()

	params := &omservice.AllowWritesParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      struct{}{},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.AllowWrites(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestMarkClusterRepaired(t *testing.T) {
	t.Parallel()

	params := &omservice.MarkClusterRepairedParams{
		ClusterID: "00000000-0000-0000-0000-000000000000",
		Body:      omservice.MarkClusterRepairedBody{ConfirmPhrase: "REPAIRED"},
		Context:   pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.MarkClusterRepaired(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestRunRestore(t *testing.T) {
	t.Parallel()

	params := &omservice.RunRestoreParams{
		BackupID: "00000000-0000-0000-0000-000000000000",
		Body:     omservice.RunRestoreBody{CheckOperationID: "00000000-0000-0000-0000-000000000000"},
		Context:  pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.RunRestore(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestGetRestore(t *testing.T) {
	t.Parallel()

	params := &omservice.GetRestoreParams{OperationID: "00000000-0000-0000-0000-000000000000", Context: pmmapitests.Context}
	_, err := omClient.Default.OMService.GetRestore(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

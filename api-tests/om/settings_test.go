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
	"testing"

	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	omClient "github.com/percona/pmm/api/om/v1/json/client"
	omservice "github.com/percona/pmm/api/om/v1/json/client/om_service"
)

func TestGetAdminSettings(t *testing.T) {
	t.Parallel()

	params := &omservice.GetAdminSettingsParams{Context: pmmapitests.Context}
	_, err := omClient.Default.OMService.GetAdminSettings(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestUpdateBackupStorage(t *testing.T) {
	t.Parallel()

	params := &omservice.UpdateBackupStorageParams{
		Body:    omservice.UpdateBackupStorageBody{InheritStorage: true},
		Context: pmmapitests.Context,
	}
	_, err := omClient.Default.OMService.UpdateBackupStorage(params)
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

func TestBackupPolicies(t *testing.T) {
	t.Parallel()

	const policyID = "00000000-0000-0000-0000-000000000000"
	keepLast := int32(7)

	_, err := omClient.Default.OMService.ListBackupPolicies(&omservice.ListBackupPoliciesParams{Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.GetBackupPolicy(&omservice.GetBackupPolicyParams{PolicyID: policyID, Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.CreateBackupPolicy(&omservice.CreateBackupPolicyParams{
		Body: omservice.CreateBackupPolicyBody{
			Name:   "nightly",
			Rules:  []*omservice.CreateBackupPolicyParamsBodyRulesItems0{{Name: "daily", Cron: "0 2 * * *", TimeZone: "UTC", KeepLast: &keepLast}},
			Scopes: []*omservice.CreateBackupPolicyParamsBodyScopesItems0{{Use: true}},
		},
		Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.UpdateBackupPolicy(&omservice.UpdateBackupPolicyParams{
		PolicyID: policyID,
		Body: omservice.UpdateBackupPolicyBody{
			Version: "1",
			Rules:   []*omservice.UpdateBackupPolicyParamsBodyRulesItems0{{Name: "daily", Cron: "0 2 * * *", TimeZone: "UTC", KeepLast: &keepLast}},
			Scopes:  []*omservice.UpdateBackupPolicyParamsBodyScopesItems0{{ClusterID: new(policyID), Previous: "none"}},
		},
		Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.PreviewBackupPolicyUpdate(&omservice.PreviewBackupPolicyUpdateParams{
		UpdatePolicyID: policyID,
		Body: omservice.PreviewBackupPolicyUpdateBody{Update: &omservice.PreviewBackupPolicyUpdateParamsBodyUpdate{
			Version: "1",
			Rules:   []*omservice.PreviewBackupPolicyUpdateParamsBodyUpdateRulesItems0{{Name: "daily", Cron: "0 2 * * *", TimeZone: "UTC", KeepLast: &keepLast}},
		}},
		Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.ConfirmBackupDeletions(&omservice.ConfirmBackupDeletionsParams{
		ClusterID: policyID, Body: omservice.ConfirmBackupDeletionsBody{Digest: "d"}, Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.ResumeBackupSchedules(&omservice.ResumeBackupSchedulesParams{
		ClusterID: policyID, Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)

	_, err = omClient.Default.OMService.DeleteBackupPolicy(&omservice.DeleteBackupPolicyParams{PolicyID: policyID, Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.FailedPrecondition, omDisabled)
}

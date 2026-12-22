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

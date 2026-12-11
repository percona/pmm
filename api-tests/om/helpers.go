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

// Package om contains Operations for MongoDB API tests.
package om

import (
	"testing"

	"github.com/stretchr/testify/require"

	pmmapitests "github.com/percona/pmm/api-tests"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	server "github.com/percona/pmm/api/server/v1/json/client/server_service"
)

// operationsOff is how every Operations for MongoDB endpoint answers while the service is off.
const operationsOff = "Service om.v1.OmService is disabled."

// skipIfOperationsOn skips a test that needs Operations for MongoDB off, as it is without PMM Extensions.
func skipIfOperationsOn(t *testing.T) {
	t.Helper()

	res, err := serverClient.Default.ServerService.GetSettings(&server.GetSettingsParams{Context: pmmapitests.Context})
	require.NoError(t, err)
	if res.Payload.Settings.OMEnabled {
		t.Skip("Operations for MongoDB is on, so its endpoints no longer answer as disabled")
	}
}

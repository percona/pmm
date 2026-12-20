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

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
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	omClient "github.com/percona/pmm/api/om/v1/json/client"
	om "github.com/percona/pmm/api/om/v1/json/client/om_service"
)

func TestBootstrapRunsWithOperationsOff(t *testing.T) {
	t.Parallel()
	skipIfOperationsOn(t)

	t.Run("GetBootstrapRun", func(t *testing.T) {
		t.Parallel()

		_, err := omClient.Default.OMService.GetBootstrapRun(&om.GetBootstrapRunParams{
			RunID:   "run-missing",
			Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.FailedPrecondition, operationsOff)
	})

	t.Run("ListBootstrapRuns", func(t *testing.T) {
		t.Parallel()

		_, err := omClient.Default.OMService.ListBootstrapRuns(&om.ListBootstrapRunsParams{Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.FailedPrecondition, operationsOff)
	})

	t.Run("CancelBootstrapRun", func(t *testing.T) {
		t.Parallel()

		_, err := omClient.Default.OMService.CancelBootstrapRun(&om.CancelBootstrapRunParams{
			RunID:   "run-missing",
			Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.FailedPrecondition, operationsOff)
	})
}

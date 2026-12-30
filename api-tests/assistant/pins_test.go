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

package assistant

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

func TestPins(t *testing.T) {
	admin := newClient(pmmapitests.BaseURL)
	owner := newClient(newViewer(t, "assistant-pins"))

	const block = `{"type":"stat","title":"QPS","expr":"sum(rate(mysql_global_status_queries[5m]))","period_from":"now-6h"}`
	create := func(title, block string) (string, error) {
		res, err := owner.CreatePin(&assistantService.CreatePinParams{
			Body: assistantService.CreatePinBody{Title: title, Block: block}, Context: pmmapitests.Context,
		})
		if err != nil {
			return "", err
		}
		return res.Payload.Pin.PinID, nil
	}
	titles := func(t *testing.T, client assistantService.ClientService) []string {
		t.Helper()

		res, err := client.ListPins(&assistantService.ListPinsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		titles := make([]string, 0, len(res.Payload.Pins))
		for _, p := range res.Payload.Pins {
			titles = append(titles, p.Title)
		}
		return titles
	}

	first, err := create("First", block)
	require.NoError(t, err)
	second, err := create("Second", block)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := owner.DeletePin(&assistantService.DeletePinParams{PinID: second, Context: pmmapitests.Context})
		assert.NoError(t, err)
	})

	res, err := owner.ListPins(&assistantService.ListPinsParams{Context: pmmapitests.Context})
	require.NoError(t, err)
	require.Len(t, res.Payload.Pins, 2)
	assert.JSONEq(t, block, res.Payload.Pins[0].Block)

	_, err = create("Bad", `["not an object"]`)
	pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "The block must be a JSON object.")

	// Administrators have no access to the pins of others.
	_, err = admin.RenamePin(&assistantService.RenamePinParams{
		PinID: first, Body: assistantService.RenamePinBody{Title: "Mine"}, Context: pmmapitests.Context,
	})
	pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Pin not found.")
	_, err = admin.DeletePin(&assistantService.DeletePinParams{PinID: first, Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, http.StatusNotFound, codes.NotFound, "Pin not found.")
	adminTitles := titles(t, admin)
	assert.NotContains(t, adminTitles, "First")
	assert.NotContains(t, adminTitles, "Second")

	reorder := func(ids ...string) error {
		_, err := owner.ReorderPins(&assistantService.ReorderPinsParams{
			Body: assistantService.ReorderPinsBody{PinIds: ids}, Context: pmmapitests.Context,
		})
		return err
	}
	require.NoError(t, reorder(second, first))
	assert.Equal(t, []string{"Second", "First"}, titles(t, owner))
	pmmapitests.AssertAPIErrorf(t, reorder(first), http.StatusConflict, codes.Aborted, "Your pins changed somewhere else. Refresh the page.")

	_, err = owner.RenamePin(&assistantService.RenamePinParams{
		PinID: second, Body: assistantService.RenamePinBody{Title: "Renamed"}, Context: pmmapitests.Context,
	})
	require.NoError(t, err)
	_, err = owner.DeletePin(&assistantService.DeletePinParams{PinID: first, Context: pmmapitests.Context})
	require.NoError(t, err)
	assert.Equal(t, []string{"Renamed"}, titles(t, owner))
}

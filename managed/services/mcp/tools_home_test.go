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

package mcp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/home/view"
)

const homeViewsPath = "/v1/home/views"

// pinArgs is a valid pmm_pin_view call.
func pinArgs() map[string]any {
	return map[string]any{
		"title": "Up services",
		"blocks": []map[string]any{{
			"id": "up", "type": "stat", "title": "Up", "unit": "short",
			"query": map[string]any{"expr": "sum(up)", "legend": "up"},
		}},
	}
}

func pinnedView() view.View {
	return view.View{
		Title: "Up services",
		Blocks: []view.Block{{
			ID: "up", Type: view.TypeStat, Title: "Up", Unit: "short",
			Query: &view.Query{Expr: "sum(up)", Legend: "up"},
		}},
	}
}

func TestPinView_SendsCheckData(t *testing.T) {
	t.Parallel()

	api := newMockPmmAPI(t)
	api.On("PinHomeView", mock.Anything, callerAuthFromHeader(http.Header{"Authorization": {testToken}}), pinViewRequest{Spec: pinnedView(), CheckData: true}).
		Return(&pinViewResult{ID: "a1", HomeURL: "/pmm-ui/home"}, nil).Once()
	s, err := New(Params{
		API:     api,
		Enabled: func() bool { return true },
		PublicAddress: func(context.Context) string {
			return "pmm.example.com"
		},
	})
	require.NoError(t, err)

	res, text, isError := callAs[pinViewResult](t, s, "pmm_pin_view", pinArgs())
	require.False(t, isError, text)

	assert.Equal(t, "a1", res.ID)
	assert.Equal(t, "/pmm-ui/home", res.HomeURL)
	assert.Equal(t, "Pinned \"Up services\" to your Home. [Open the Home ↗](https://pmm.example.com/pmm-ui/home)", text)
}

func TestPinView_InvalidInput(t *testing.T) {
	t.Parallel()

	for name, status := range map[string]int{
		"Format": http.StatusBadRequest,
		"Full":   http.StatusConflict,
		"NoData": http.StatusUnprocessableEntity,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := newFakePMM(t, map[string]fixture{"POST " + homeViewsPath: {body: []byte(`{"error":"query up returned no data"}`), status: status}})
			text, isError := callText(t, connect(t, newTestService(t, fake)), "pmm_pin_view", pinArgs())

			require.True(t, isError, text)
			assertToolError(t, text, codeInvalidInput, "query up returned no data")
		})
	}
}

func TestPinView_Request(t *testing.T) {
	t.Parallel()

	fake := newFakePMM(t, map[string]fixture{"POST " + homeViewsPath: {body: []byte(`{"id":"a1","home_url":"/pmm-ui/home"}`)}})
	_, text, isError := callAs[pinViewResult](t, newTestService(t, fake), "pmm_pin_view", pinArgs())
	require.False(t, isError, text)

	reqs := fake.requestsTo(homeViewsPath)
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].method)
	assert.Equal(t, testToken, reqs[0].header.Get("Authorization"))
	assert.JSONEq(t, `{
		"spec": {"title": "Up services", "blocks": [{"id": "up", "type": "stat", "title": "Up", "unit": "short", "query": {"expr": "sum(up)", "legend": "up"}}]},
		"check_data": true
	}`, string(reqs[0].body))
}

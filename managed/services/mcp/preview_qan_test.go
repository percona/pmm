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
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const reportRoute = "POST /v1/qan/metrics:getReport"

func TestCountTopQueries(t *testing.T) {
	t.Parallel()

	body := []byte(`{"total_rows":3,"rows":[{"dimension":""},{"dimension":"q1"},{"dimension":"q2"}]}`)
	fake := newFakePMM(t, withRoutes(qanRoutes(), map[string]fixture{reportRoute: {body: body}}))
	from := testNow.Add(-time.Hour)

	n, err := newQANService(t, fake, false).CountTopQueries(t.Context(), http.Header{}, "db0", from, testNow)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	reqs := fake.requestsTo("/v1/qan/metrics:getReport")
	require.Len(t, reqs, 1)
	var got map[string]any
	require.NoError(t, json.Unmarshal(reqs[0].body, &got))
	assert.Equal(t, from.UTC().Format("2006-01-02T15:04:05.000Z"), got["period_start_from"])
	assert.Equal(t, testNow.UTC().Format("2006-01-02T15:04:05.000Z"), got["period_start_to"])
	assert.Equal(t, "queryid", got["group_by"])
	assert.Equal(t, []any{map[string]any{"key": "service_name", "value": []any{"db0"}}}, got["labels"])
}

func TestQueryExists_Missing(t *testing.T) {
	t.Parallel()

	body := []byte(`{"total_rows":1,"rows":[{"dimension":""}]}`)
	fake := newFakePMM(t, withRoutes(qanRoutes(), map[string]fixture{reportRoute: {body: body}}))

	err := newQANService(t, fake, false).QueryExists(t.Context(), http.Header{}, "db0", "QID-X", testNow.Add(-time.Hour), testNow)
	require.ErrorIs(t, err, ErrNoData)
}

func TestQueryExists_Found(t *testing.T) {
	t.Parallel()

	body := []byte(`{"total_rows":2,"rows":[{"dimension":""},{"dimension":"QID-X"}]}`)
	fake := newFakePMM(t, withRoutes(qanRoutes(), map[string]fixture{reportRoute: {body: body}}))

	err := newQANService(t, fake, false).QueryExists(t.Context(), http.Header{}, "db0", "QID-X", testNow.Add(-time.Hour), testNow)
	require.NoError(t, err)

	reqs := fake.requestsTo("/v1/qan/metrics:getReport")
	require.Len(t, reqs, 1)
	assert.Contains(t, string(reqs[0].body), `"QID-X"`)
}

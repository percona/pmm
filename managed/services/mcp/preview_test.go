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
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreviewQuery(t *testing.T) {
	t.Parallel()

	t.Run("Series", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, metricsRoutes(map[string]fixture{vmQuery: {body: vectorBody(5)}}))
		got, err := newQANService(t, fake, false).PreviewQuery(t.Context(), http.Header{}, "up", testNow)
		require.NoError(t, err)

		assert.Equal(t, "metrics-uid", got.DatasourceUID)
		assert.Equal(t, 5, got.Series)
		require.Len(t, got.Sample, 3)
		assert.Equal(t, "db0", got.Sample[0].Labels["service_name"])
		assert.InDelta(t, 2, got.Sample[2].Value, 0)
		assert.Equal(t, "up", queryOf(t, fake.requestsTo(vmAPI + "query")[0]).Get("query"))
	})

	t.Run("NoData", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, metricsRoutes(map[string]fixture{vmQuery: {body: vectorBody(0)}}))
		_, err := newQANService(t, fake, false).PreviewQuery(t.Context(), http.Header{}, "nope", testNow)

		require.ErrorIs(t, err, ErrNoData)
		assert.NotErrorIs(t, err, ErrBadQuery)
	})

	t.Run("BadQuery", func(t *testing.T) {
		t.Parallel()

		fake := newFakePMM(t, metricsRoutes(map[string]fixture{vmQuery: {status: http.StatusUnprocessableEntity, body: []byte("cannot parse query\n")}}))
		_, err := newQANService(t, fake, false).PreviewQuery(t.Context(), http.Header{}, "up{", testNow)

		require.ErrorIs(t, err, ErrBadQuery)
		assert.Contains(t, err.Error(), "cannot parse query")
	})
}

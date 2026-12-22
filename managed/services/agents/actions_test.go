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

package agents

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	qanv1 "github.com/percona/pmm/api/qan/v1"
)

func TestExplainSchema(t *testing.T) {
	t.Parallel()

	t.Run("RequestedDatabase", func(t *testing.T) {
		t.Parallel()

		// The mock fails the test on any call, so QAN's own pick is not read.
		s := NewActionsService(newMockQanClient(t), nil)
		schema, err := s.explainSchema(t.Context(), "service-id", "query-id", "tenant_b")
		require.NoError(t, err)
		assert.Equal(t, "tenant_b", schema)
	})

	t.Run("RecordedSchema", func(t *testing.T) {
		t.Parallel()

		qan := newMockQanClient(t)
		qan.On("SchemaByQueryID", mock.Anything, "service-id", "query-id").
			Return(&qanv1.SchemaByQueryIDResponse{Schema: "tenant_a"}, nil).Once()
		s := NewActionsService(qan, nil)
		schema, err := s.explainSchema(t.Context(), "service-id", "query-id", "")
		require.NoError(t, err)
		assert.Equal(t, "tenant_a", schema)
	})
}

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

package aiagents

import (
	"testing"

	"github.com/stretchr/testify/assert"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/services/agents"
)

var _ Actions = (*agents.ActionsService)(nil)

func TestCell(t *testing.T) {
	t.Parallel()
	res := &agentv1.PostgreSQLExecuteResult{Rows: [][]any{{3.0, "x"}}}
	assert.InDelta(t, 3.0, cell(res, 0, 0), 0)
	assert.Zero(t, cell(res, 0, 1))
	assert.Zero(t, cell(res, 1, 0))
	assert.Zero(t, cell(res, 0, 5))
}

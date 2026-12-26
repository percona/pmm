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

package models_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestOmWriteBlock(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "restore.run", KindVersion: 1, ClusterID: &clusterID, Status: models.OmOperationRunning,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}
	require.NoError(t, db.Insert(op))
	block := &models.OmWriteBlock{ClusterID: clusterID, OperationID: op.ID}
	require.NoError(t, db.Insert(block))
	assert.False(t, block.IntendedAt.IsZero())
	block.OnSince = new(models.Now())
	require.NoError(t, db.Update(block))
	reloaded := &models.OmWriteBlock{ClusterID: clusterID}
	require.NoError(t, db.Reload(reloaded))
	assert.Equal(t, block, reloaded)
}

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

func TestOmRestore(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "restore.run", KindVersion: 1, ClusterID: &clusterID, Status: models.OmOperationRunning,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}
	require.NoError(t, db.Insert(op))
	settled := map[models.OmRestoreState]bool{
		models.OmRestorePlanned: true, models.OmRestoreSending: false, models.OmRestoreRunning: false, models.OmRestoreDone: true,
		models.OmRestoreFailed: true, models.OmRestoreLost: true, models.OmRestoreUnfenced: false, models.OmRestoreNotStarted: true,
		models.OmRestoreUnknown: false,
	}
	restore := &models.OmRestore{
		OperationID: op.ID, ClusterID: clusterID, BackupID: uuid.New().String(), BackupName: "2026-12-10T13:47:28Z", State: models.OmRestorePlanned,
	}
	require.NoError(t, db.Insert(restore))
	for state, want := range settled {
		restore.State, restore.StartedAt = state, new(models.Now())
		require.NoError(t, db.Update(restore), "the schema takes state %s", state)
		assert.Equal(t, want, restore.Settled(), state)
		reloaded := &models.OmRestore{OperationID: op.ID}
		require.NoError(t, db.Reload(reloaded))
		assert.Equal(t, restore, reloaded)
	}
	restore.State = "other"
	require.ErrorContains(t, db.Update(restore), "om_restores_state_check")
}

func TestOmRestoreUntouched(t *testing.T) {
	for state, want := range map[models.OmRestoreState]bool{
		models.OmRestorePlanned: true, models.OmRestoreSending: false, models.OmRestoreRunning: false, models.OmRestoreDone: false,
		models.OmRestoreFailed: true, models.OmRestoreLost: true, models.OmRestoreUnfenced: false, models.OmRestoreNotStarted: true,
		models.OmRestoreUnknown: false,
	} {
		t.Run(string(state), func(t *testing.T) {
			assert.Equal(t, want, (&models.OmRestore{State: state}).Untouched())
			assert.False(t, (&models.OmRestore{State: state, DataDropped: true}).Untouched())
		})
	}
}

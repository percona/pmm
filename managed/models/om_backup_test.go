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
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func newBackup(clusterID, name string) *models.OmBackup {
	return &models.OmBackup{
		ID: uuid.New().String(), ClusterID: clusterID, Name: name, BackupType: "logical",
		Origin: models.OmBackupFound, Status: models.OmBackupDone, PbmStatus: "done",
	}
}

func TestOmBackupRoundTrip(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)
	start := time.Date(2026, 12, 9, 13, 47, 28, 0, time.UTC)

	backup := newBackup(clusterID, "2026-12-09T13:47:28Z")
	backup.Origin = models.OmBackupOnDemand
	backup.OperationID = &opID
	backup.SizeBytes = new(int64(95351))
	backup.StartedAt = &start
	backup.FinishedAt = new(start.Add(5 * time.Second))
	backup.RestoreTo = new(start.Add(4 * time.Second))
	backup.PbmVersion = new("2.17.0")
	backup.MongodbVersion = new("7.0.48-25")
	backup.Warnings = []byte(`["ddl_during_backup"]`)
	backup.LastSeenAt = new(start.Add(time.Minute))
	require.NoError(t, db.Insert(backup))

	found, err := models.FindOmBackupByName(db.Querier, clusterID, "2026-12-09T13:47:28Z")
	require.NoError(t, err)
	assert.Equal(t, backup, found)
	codes, err := found.WarningCodes()
	require.NoError(t, err)
	assert.Equal(t, []string{"ddl_during_backup"}, codes)
	found, err = models.FindOmBackupByID(db.Querier, backup.ID)
	require.NoError(t, err)
	assert.Equal(t, backup, found)
	_, err = models.FindOmBackupByID(db.Querier, clusterID)
	require.ErrorIs(t, err, models.ErrNotFound)

	manifest := &models.OmBackupManifest{
		BackupID: backup.ID, NamespacesSource: models.OmBackupNamespacesArchive, Manifest: []byte(`[{"ns": "shop.orders"}]`),
		NamespaceCount: 1, IndexCount: 2, Truncated: true, Users: []byte(`["admin.app"]`), StructureChangesAfter: new(int32(2)),
	}
	require.NoError(t, db.Insert(manifest))
	reloaded := &models.OmBackupManifest{BackupID: backup.ID}
	require.NoError(t, db.Reload(reloaded))
	assert.Equal(t, manifest, reloaded)
}

func TestOmBackupDefaults(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	backup := newBackup(clusterID, "2026-12-09T13:47:28Z")
	require.NoError(t, db.Insert(backup))
	require.NoError(t, db.Reload(backup))

	assert.Equal(t, backup.CreatedAt, backup.FirstSeenAt)
	codes, err := backup.WarningCodes()
	require.NoError(t, err)
	assert.Empty(t, codes)
}

func TestOmBackupConstraints(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	otherID := newCluster(t, db.Querier)
	require.NoError(t, db.Insert(newBackup(clusterID, "2026-12-09T13:47:28Z")))
	require.NoError(t, db.Insert(newBackup(otherID, "2026-12-09T13:47:28Z")))

	for name, tc := range map[string]struct {
		change     func(*models.OmBackup)
		constraint string
	}{
		"same name on a cluster": {func(b *models.OmBackup) { b.Name = "2026-12-09T13:47:28Z" }, "om_backups_cluster_name"},
		"name of another form":   {func(b *models.OmBackup) { b.Name = "2026-12-09 13:47:28" }, "om_backups_name_check"},
		"unknown type":           {func(b *models.OmBackup) { b.BackupType = "selective" }, "om_backups_backup_type_check"},
		"unknown origin":         {func(b *models.OmBackup) { b.Origin = "policy" }, "om_backups_origin_check"},
		"unknown status":         {func(b *models.OmBackup) { b.Status = "error" }, "om_backups_status_check"},
		"unknown cluster":        {func(b *models.OmBackup) { b.ClusterID = uuid.New().String() }, "om_backups_cluster_id_fkey"},
	} {
		t.Run(name, func(t *testing.T) {
			backup := newBackup(clusterID, "2026-12-10T13:47:28Z")
			tc.change(backup)
			var pqErr *pq.Error
			require.ErrorAs(t, db.Insert(backup), &pqErr)
			assert.Equal(t, tc.constraint, pqErr.Constraint)
		})
	}

	t.Run("unknown namespaces source", func(t *testing.T) {
		backup, err := models.FindOmBackupByName(db.Querier, clusterID, "2026-12-09T13:47:28Z")
		require.NoError(t, err)
		var pqErr *pq.Error
		err = db.Insert(&models.OmBackupManifest{BackupID: backup.ID, NamespacesSource: "list", Manifest: []byte(`[]`)})
		require.ErrorAs(t, err, &pqErr)
		assert.Equal(t, "om_backup_manifests_namespaces_source_check", pqErr.Constraint)
	})
}

func TestListOmBackups(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	otherID := newCluster(t, db.Querier)
	insert := func(clusterID, name string, deleted bool) {
		backup := newBackup(clusterID, name)
		start, ok := models.OmBackupNameTime(name)
		require.True(t, ok)
		backup.StartedAt = &start
		if deleted {
			backup.Status, backup.DeletedAt = models.OmBackupDeleted, new(models.Now())
		}
		require.NoError(t, db.Insert(backup))
	}
	insert(clusterID, "2026-12-09T13:47:28Z", false)
	insert(clusterID, "2026-12-11T13:47:28Z", false)
	insert(clusterID, "2026-12-10T13:47:28Z", true)
	insert(otherID, "2026-12-12T13:47:28Z", false)

	for name, tc := range map[string]struct {
		pageIndex, pageSize int
		want                []string
	}{
		"every backup, newest first": {want: []string{"2026-12-11T13:47:28Z", "2026-12-09T13:47:28Z"}},
		"the first page":             {pageSize: 1, want: []string{"2026-12-11T13:47:28Z"}},
		"the last page":              {pageIndex: 1, pageSize: 1, want: []string{"2026-12-09T13:47:28Z"}},
		"a page past the end":        {pageIndex: 2, pageSize: 1, want: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			backups, total, err := models.ListOmBackups(db.Querier, clusterID, tc.pageIndex, tc.pageSize)
			require.NoError(t, err)
			names := make([]string, len(backups))
			for i, backup := range backups {
				names[i] = backup.Name
			}
			assert.Equal(t, tc.want, names)
			assert.Equal(t, 2, total)
		})
	}
}

func TestFindOmBackupByNameUnknown(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)

	_, err := models.FindOmBackupByName(db.Querier, clusterID, "2026-12-09T13:47:28Z")
	require.ErrorIs(t, err, models.ErrNotFound)
}

func TestOmBackupNameTime(t *testing.T) {
	t.Parallel()

	start, ok := models.OmBackupNameTime("2026-12-09T13:47:28Z")
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 12, 9, 13, 47, 28, 0, time.UTC), start)

	for _, name := range []string{
		"2014-12-31T23:59:59Z", time.Now().UTC().Add(24*time.Hour + time.Minute).Format("2006-01-02T15:04:05Z"), "9999-12-09T13:47:28Z",
		"", "2026-12-09", "2026-13-09T13:47:28Z", "2026-12-09T13:47:28.5Z", "2026-12-09T13:47:28+01:00", "2026-12-09T13:47:28Z\n",
	} {
		_, ok = models.OmBackupNameTime(name)
		assert.False(t, ok, name)
	}
	for _, name := range []string{"2015-01-01T00:00:00Z", time.Now().UTC().Add(23 * time.Hour).Format("2006-01-02T15:04:05Z")} {
		_, ok = models.OmBackupNameTime(name)
		assert.True(t, ok, name)
	}
}

func TestOmBackupStaysWithItsOperation(t *testing.T) {
	db := omTestDB(t)
	clusterID := newCluster(t, db.Querier)
	opID := newOperation(t, db.Querier, &clusterID)
	backup := newBackup(clusterID, "2026-12-09T13:47:28Z")
	backup.OperationID = &opID
	require.NoError(t, db.Insert(backup))

	err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, execErr := tx.Exec("DELETE FROM om_operations WHERE id = $1", opID)
		return execErr
	})
	var pqErr *pq.Error
	require.ErrorAs(t, err, &pqErr)
	assert.Equal(t, "om_backups_operation_id_fkey", pqErr.Constraint)
}

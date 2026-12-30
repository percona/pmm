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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// insertBackup records a done logical backup found in the cluster's storage, with the changes made to it.
func insertBackup(t *testing.T, db *reform.DB, clusterID, name string, change func(*models.OmBackup)) *models.OmBackup {
	t.Helper()
	start, ok := models.OmBackupNameTime(name)
	require.True(t, ok)
	backup := &models.OmBackup{
		ID: uuid.NewString(), ClusterID: clusterID, Name: name, BackupType: "logical", Origin: models.OmBackupFound,
		Status: models.OmBackupDone, PbmStatus: "done", StartedAt: &start,
	}
	if change != nil {
		change(backup)
	}
	require.NoError(t, db.Insert(backup))
	return backup
}

func TestListBackups(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	fixture := newPbmCluster(t, db)
	svc := &Service{db: db}
	list := func(t *testing.T) []*omv1.Backup {
		t.Helper()
		resp, err := svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		return resp.Backups
	}
	assert.Empty(t, list(t))

	operationID := fixture.creatorID(t, db)
	at := time.Date(2026, 12, 9, 13, 47, 33, 0, time.UTC)
	taken := insertBackup(t, db, fixture.clusterID, testBackupName, func(b *models.OmBackup) {
		b.Origin, b.OperationID, b.DeleteOperationID = models.OmBackupOnDemand, &operationID, &operationID
		b.SizeBytes, b.FinishedAt, b.RestoreTo, b.LastSeenAt = new(int64(95351)), &at, new(at.Add(-time.Second)), new(at.Add(time.Minute))
		b.PbmVersion, b.Warnings = new("2.17.0"), []byte(`["ddl_during_backup"]`)
	})
	found := insertBackup(t, db, fixture.clusterID, "2026-12-10T00:00:00Z", func(b *models.OmBackup) {
		b.Status, b.MissingSince = models.OmBackupMissing, &at
	})
	insertBackup(t, db, fixture.clusterID, "2026-12-11T00:00:00Z", func(b *models.OmBackup) {
		b.Status, b.DeletedAt = models.OmBackupDeleted, &at
	})

	want := []*omv1.Backup{
		{
			BackupId: found.ID, ClusterId: fixture.clusterID, Name: found.Name, Type: "logical",
			Status: omv1.BackupStatus_BACKUP_STATUS_MISSING, Origin: omv1.BackupOrigin_BACKUP_ORIGIN_FOUND,
			StartedAt: timestamppb.New(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)), MissingSince: timestamppb.New(at),
		},
		{
			BackupId: taken.ID, ClusterId: fixture.clusterID, Name: testBackupName, Type: "logical",
			Status: omv1.BackupStatus_BACKUP_STATUS_DONE, Origin: omv1.BackupOrigin_BACKUP_ORIGIN_ON_DEMAND, OperationId: operationID,
			SizeBytes: new(int64(95351)), StartedAt: timestamppb.New(time.Date(2026, 12, 9, 13, 47, 28, 0, time.UTC)),
			FinishedAt: timestamppb.New(at), RestoreTo: timestamppb.New(at.Add(-time.Second)), PbmVersion: "2.17.0",
			Warnings: []string{"ddl_during_backup"}, LastSeenAt: timestamppb.New(at.Add(time.Minute)), OpenOperationId: operationID,
		},
	}
	got := list(t)
	require.Len(t, got, len(want))
	for i := range want {
		assert.True(t, proto.Equal(want[i], got[i]), "want %s, got %s", want[i], got[i])
	}

	t.Run("a page", func(t *testing.T) {
		resp, err := svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{
			ClusterId: fixture.clusterID, PageSize: new(int32(1)), PageIndex: new(int32(1)),
		})
		require.NoError(t, err)
		require.Len(t, resp.Backups, 1)
		assert.Equal(t, taken.ID, resp.Backups[0].BackupId)
		assert.Equal(t, int32(2), resp.TotalItems)
		assert.Equal(t, int32(2), resp.TotalPages)
		resp, err = svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: fixture.clusterID})
		require.NoError(t, err)
		assert.Equal(t, int32(2), resp.TotalItems)
		assert.Equal(t, int32(1), resp.TotalPages)
	})

	t.Run("a cluster PMM does not manage lists nothing", func(t *testing.T) {
		_, err := db.Exec("UPDATE om_clusters SET status = 'removed', removed_at = now() WHERE id = $1", fixture.clusterID)
		require.NoError(t, err)
		for _, id := range []string{fixture.clusterID, uuid.NewString(), "not-a-uuid"} {
			_, err := svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: id})
			assertStatus(t, err, codes.NotFound, "managed cluster "+id+" was not found")
		}
	})
}

func TestListBackupsErrors(t *testing.T) {
	t.Parallel()
	clusterID := uuid.NewString()

	t.Run("the cluster cannot be read", func(t *testing.T) {
		_, err := (&Service{db: closedOmDB(t)}).ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: clusterID})
		assertStatus(t, err, codes.Internal, "failed to read cluster "+clusterID+": sql: database is closed")
	})

	t.Run("the backups cannot be read", func(t *testing.T) {
		db, mock := mockDB(t)
		mock.ExpectQuery("SELECT EXISTS").WithArgs(clusterID, models.OmClusterManaged).
			WillReturnRows(mock.NewRows([]string{"exists"}).AddRow(true))
		mock.ExpectQuery("SELECT COUNT").WithArgs(clusterID).WillReturnRows(mock.NewRows([]string{"count"}).AddRow(1))
		failNextQuery(mock, `FROM "om_backups" WHERE`)
		_, err := (&Service{db: db}).ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: clusterID})
		assertStatus(t, err, codes.Internal, "failed to list the backups of cluster "+clusterID+": connection reset")
	})

	t.Run("the backups cannot be counted", func(t *testing.T) {
		db, mock := mockDB(t)
		mock.ExpectQuery("SELECT EXISTS").WithArgs(clusterID, models.OmClusterManaged).
			WillReturnRows(mock.NewRows([]string{"exists"}).AddRow(true))
		failNextQuery(mock, "SELECT COUNT")
		_, err := (&Service{db: db}).ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: clusterID})
		assertStatus(t, err, codes.Internal, "failed to count the backups of cluster "+clusterID+": connection reset")
	})

	t.Run("a record's warnings cannot be read", func(t *testing.T) {
		_, err := backupToProto(&models.OmBackup{ID: "b", Warnings: []byte(`{}`)})
		require.EqualError(t, err, "failed to read the warnings of backup b: json: cannot unmarshal object into Go value of type []string")
	})
}

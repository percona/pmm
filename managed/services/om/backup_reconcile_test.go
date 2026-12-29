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
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// backupScan is a cluster whose backup reads a test feeds to the scan scheduler.
type backupScan struct {
	pbmCluster

	db        *reform.DB
	scheduler *ScanScheduler
	reader    *fakeFactReader
}

func newBackupScan(t *testing.T) backupScan {
	t.Helper()
	db := parallelTestDB(t)
	scan := backupScan{pbmCluster: newPbmCluster(t, db), db: db, reader: &fakeFactReader{facts: map[string]map[string]any{}}}
	scan.scheduler = NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{}).WithReader(scan.reader)
	return scan
}

// read gives the cluster a read made at a time, changed by the facts, and runs one tick.
func (s backupScan) read(t *testing.T, at time.Time, snapshots any, facts map[string]any) {
	t.Helper()
	all := map[string]any{
		factPbmClusterState: pbmStateRead, factPbmClusterReadAt: at.UTC().Format(time.RFC3339Nano), factPbmClusterSnapshots: snapshots,
	}
	maps.Copy(all, facts)
	s.reader.facts[s.clusterID] = all
	s.scheduler.Tick(t.Context())
}

func (s backupScan) backup(t *testing.T, name string) *models.OmBackup {
	t.Helper()
	backup, err := models.FindOmBackupByName(s.db.Querier, s.clusterID, name)
	require.NoError(t, err)
	return backup
}

func snapshot(name, status string) map[string]any {
	return map[string]any{
		"name": name, "type": "logical", "status": status, "size": float64(95351), "restore_to": float64(1796824055), "pbm_version": "2.17.0",
	}
}

func TestReconcileBackups(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Microsecond)
	// old records a backup PMM learned of well before the reads.
	old := func(t *testing.T, scan backupScan, change func(*models.OmBackup)) *models.OmBackup {
		t.Helper()
		return insertBackup(t, scan.db, scan.clusterID, testBackupName, func(backup *models.OmBackup) {
			backup.FirstSeenAt = now.Add(-time.Hour)
			if change != nil {
				change(backup)
			}
		})
	}

	t.Run("records the backups PMM does not know, with a size and an end only once done", func(t *testing.T) {
		scan := newBackupScan(t)
		physical := snapshot("2026-12-10T13:47:28Z", "dumpDone")
		physical["type"] = "physical"
		selective := snapshot("2026-12-11T13:47:28Z", "done")
		selective["type"] = "selective"
		scan.read(t, now, []any{snapshot(testBackupName, "done"), physical, selective, snapshot("nightly", "done")}, nil)

		backup := scan.backup(t, testBackupName)
		startedAt, _ := models.OmBackupNameTime(testBackupName)
		assert.Equal(t, models.OmBackupFound, backup.Origin)
		assert.Nil(t, backup.OperationID)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Equal(t, "done", backup.PbmStatus)
		assert.Equal(t, int64(95351), *backup.SizeBytes)
		assert.Equal(t, time.Unix(1796824055, 0).UTC(), *backup.RestoreTo)
		assert.Equal(t, startedAt, *backup.StartedAt)
		assert.Equal(t, "2.17.0", *backup.PbmVersion)
		assert.Equal(t, now, *backup.LastSeenAt)
		running := scan.backup(t, "2026-12-10T13:47:28Z")
		assert.Equal(t, "physical", running.BackupType)
		assert.Equal(t, models.OmBackupRunning, running.Status)
		assert.Equal(t, "dumpDone", running.PbmStatus)
		assert.Nil(t, running.SizeBytes)
		assert.Nil(t, running.RestoreTo)
		listed, _, err := models.ListOmBackups(scan.db.Querier, scan.clusterID, 0, 0)
		require.NoError(t, err)
		assert.Len(t, listed, 2)
	})

	t.Run("updates a record from a newer read only", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, func(backup *models.OmBackup) {
			backup.Status, backup.LastSeenAt = models.OmBackupRunning, new(now.Add(-time.Minute))
		})
		scan.read(t, now.Add(-time.Minute), []any{snapshot(testBackupName, "error")}, nil)
		assert.Equal(t, models.OmBackupRunning, scan.backup(t, testBackupName).Status)
		scan.read(t, now, []any{snapshot(testBackupName, "canceled")}, nil)
		assert.Equal(t, models.OmBackupCancelled, scan.backup(t, testBackupName).Status)
	})

	t.Run("reconciles a read once", func(t *testing.T) {
		scan := newBackupScan(t)
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		scan.read(t, now, []any{snapshot(testBackupName, "done"), snapshot("2026-12-10T13:47:28Z", "done")}, nil)
		listed, _, err := models.ListOmBackups(scan.db.Querier, scan.clusterID, 0, 0)
		require.NoError(t, err)
		assert.Len(t, listed, 1)
	})

	t.Run("marks a backup missing and takes it back", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, nil)
		scan.read(t, now, []any{}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupMissing, backup.Status)
		require.NotNil(t, backup.MissingSince)
		since := *backup.MissingSince
		scan.read(t, now.Add(time.Second), []any{}, nil)
		assert.Equal(t, since, *scan.backup(t, testBackupName).MissingSince)

		scan.read(t, now.Add(time.Minute), []any{snapshot(testBackupName, "done")}, nil)
		backup = scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Nil(t, backup.MissingSince)
	})

	for name, tc := range map[string]struct {
		change    func(*models.OmBackup)
		snapshots any
		facts     map[string]any
	}{
		"a cut list":             {snapshots: []any{}, facts: map[string]any{factPbmClusterBackupsTruncated: true}},
		"a list being read anew": {snapshots: []any{}, facts: map[string]any{factPbmClusterRunning: map[string]any{"type": "resync"}}},
		"a list whose read stalled": {snapshots: []any{}, facts: map[string]any{
			factPbmClusterRunning: map[string]any{"type": "resync", "name": nil, "status": nil, "stalled": true},
		}},
		"a list not read": {},
		"a failed read":   {snapshots: []any{}, facts: map[string]any{factPbmClusterState: pbmStateUnreadable}},
		"a read before the backup was seen last": {
			snapshots: []any{}, change: func(backup *models.OmBackup) { backup.LastSeenAt = new(now.Add(time.Second)) },
		},
		"a read just after PMM learned of the backup": {
			snapshots: []any{}, change: func(backup *models.OmBackup) { backup.FirstSeenAt = now.Add(-2 * time.Minute) },
		},
	} {
		t.Run("marks nothing missing on "+name, func(t *testing.T) {
			scan := newBackupScan(t)
			old(t, scan, tc.change)
			scan.read(t, now, tc.snapshots, tc.facts)
			assert.Equal(t, models.OmBackupDone, scan.backup(t, testBackupName).Status)
		})
	}

	t.Run("leaves a record a delete holds alone", func(t *testing.T) {
		scan := newBackupScan(t)
		op := insertPbmOp(t, scan.db, scan.pbmCluster, backupDeleteKind, models.OmOperationRunning)
		old(t, scan, func(backup *models.OmBackup) { backup.DeleteOperationID = &op.ID })
		before := scan.backup(t, testBackupName)
		scan.read(t, now, []any{snapshot(testBackupName, "error")}, nil)
		scan.read(t, now.Add(time.Minute), []any{}, nil)
		assert.Equal(t, before, scan.backup(t, testBackupName))
	})

	// deleted records a backup PMM deleted an hour before the reads.
	deleted := func(t *testing.T, scan backupScan) *models.OmBackup {
		t.Helper()
		op := insertPbmOp(t, scan.db, scan.pbmCluster, backupDeleteKind, models.OmOperationSucceeded)
		old(t, scan, func(backup *models.OmBackup) {
			backup.Status, backup.DeleteOperationID, backup.DeletedAt = models.OmBackupDeleted, &op.ID, new(now.Add(-time.Hour))
		})
		return scan.backup(t, testBackupName)
	}
	for name, tc := range map[string]struct {
		at        time.Time
		snapshots []any
		facts     map[string]any
	}{
		"that is no longer listed":       {at: now, snapshots: []any{}},
		"listed right after the delete":  {at: now.Add(-time.Hour + 2*time.Minute), snapshots: []any{snapshot(testBackupName, "done")}},
		"listed by a read that is cut":   {at: now, snapshots: []any{snapshot(testBackupName, "done")}, facts: map[string]any{factPbmClusterBackupsTruncated: true}},
		"listed while PBM reads it anew": {at: now, snapshots: []any{snapshot(testBackupName, "done")}, facts: map[string]any{factPbmClusterRunning: map[string]any{"type": "resync"}}},
	} {
		t.Run("leaves a deleted backup "+name+" deleted", func(t *testing.T) {
			scan := newBackupScan(t)
			before := deleted(t, scan)
			scan.read(t, tc.at, tc.snapshots, tc.facts)
			assert.Equal(t, before, scan.backup(t, testBackupName))
		})
	}

	t.Run("shows a deleted backup again once PBM still lists it", func(t *testing.T) {
		scan := newBackupScan(t)
		before := deleted(t, scan)
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, before.ID, backup.ID)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Nil(t, backup.DeletedAt)
		assert.Nil(t, backup.DeleteOperationID)
		assert.Equal(t, now, *backup.LastSeenAt)
	})

	t.Run("takes the warning off once PBM shows the backup as done again", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, func(backup *models.OmBackup) { backup.Warnings = []byte(`["pbm_error"]`) })
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		assert.JSONEq(t, `[]`, string(scan.backup(t, testBackupName).Warnings))
	})

	inError := func(code string) map[string]any {
		entry := snapshot(testBackupName, "error")
		entry["error_code"] = code
		return entry
	}
	for name, tc := range map[string]struct {
		before   models.OmBackupStatus
		restored bool
		code     string
		want     models.OmBackupStatus
		warnings string
	}{
		"keeps a done backup done":                     {before: models.OmBackupDone, want: models.OmBackupDone, warnings: `["pbm_error"]`},
		"keeps a done backup done and marks it":        {before: models.OmBackupDone, code: "incompatible", want: models.OmBackupDone, warnings: `["incompatible"]`},
		"keeps a done backup that was missing done":    {before: models.OmBackupMissing, restored: true, want: models.OmBackupDone, warnings: `["pbm_error"]`},
		"takes a backup that ended for done":           {before: models.OmBackupRunning, code: "incompatible", want: models.OmBackupDone, warnings: `["incompatible"]`},
		"marks a backup that stalled":                  {before: models.OmBackupRunning, code: "stalled", want: models.OmBackupFailed, warnings: `["stalled"]`},
		"keeps a done backup it calls stalled done":    {before: models.OmBackupDone, code: "stalled", want: models.OmBackupDone, warnings: `["pbm_error"]`},
		"fails a backup PBM gives an unknown code for": {before: models.OmBackupRunning, code: "new", want: models.OmBackupFailed, warnings: `[]`},
	} {
		t.Run(name+" when PBM lists it in error", func(t *testing.T) {
			scan := newBackupScan(t)
			old(t, scan, func(backup *models.OmBackup) {
				backup.Status = tc.before
				if tc.restored {
					backup.RestoreTo = new(now.Add(-time.Hour))
				}
			})
			scan.read(t, now, []any{inError(tc.code)}, nil)
			backup := scan.backup(t, testBackupName)
			assert.Equal(t, tc.want, backup.Status)
			assert.Equal(t, "error", backup.PbmStatus)
			assert.JSONEq(t, tc.warnings, string(backup.Warnings))
		})
	}

	marked := func(backup *models.OmBackup) { backup.Warnings = []byte(`["delete_sent"]`) }
	t.Run("keeps the mark of a delete that may have reached PBM", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, marked)
		for i, snapshots := range [][]any{{snapshot(testBackupName, "done")}, {}, {inError("failed")}, {snapshot(testBackupName, "done")}} {
			scan.read(t, now.Add(time.Duration(i)*time.Hour), snapshots, nil)
			assert.Contains(t, string(scan.backup(t, testBackupName).Warnings), `"delete_sent"`)
		}
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.JSONEq(t, `["delete_sent"]`, string(backup.Warnings))
	})

	t.Run("keeps the mark of a deleted backup that PBM lists again", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, func(backup *models.OmBackup) {
			marked(backup)
			backup.Status, backup.DeletedAt = models.OmBackupDeleted, new(now.Add(-time.Hour))
		})
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.JSONEq(t, `["delete_sent"]`, string(backup.Warnings))
	})

	t.Run("keeps the mark of a backup that lacks a namespace after its operation is abandoned", func(t *testing.T) {
		scan := newBackupScan(t)
		op := insertPbmOp(t, scan.db, scan.pbmCluster, backupRunKind, models.OmOperationAbandoned)
		old(t, scan, func(backup *models.OmBackup) { backup.Origin, backup.OperationID = models.OmBackupOnDemand, &op.ID })
		require.NoError(t, scan.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			return recordBackupManifest(tx, scan.clusterID, testBackupName, &pbmHostStepResult{
				NamespacesSource: models.OmBackupNamespacesArchive, MissingNamespaces: []string{"shop.orders"},
			})
		}))
		for i, snapshots := range [][]any{{snapshot(testBackupName, "done")}, {}, {inError("stalled")}, {snapshot(testBackupName, "done")}} {
			scan.read(t, now.Add(time.Duration(i)*time.Hour), snapshots, nil)
			assert.Contains(t, string(scan.backup(t, testBackupName).Warnings), `"namespaces_missing"`)
		}
		assert.JSONEq(t, `["namespaces_missing"]`, string(scan.backup(t, testBackupName).Warnings))
		assert.Equal(t, models.OmBackupDone, scan.backup(t, testBackupName).Status)
	})

	// otherwise are the reads that show a stalled backup another way.
	otherwise := map[string]struct {
		snapshots []any
		want      models.OmBackupStatus
		warnings  string
	}{
		"runs":       {snapshots: []any{snapshot(testBackupName, "running")}, want: models.OmBackupRunning, warnings: `[]`},
		"is done":    {snapshots: []any{snapshot(testBackupName, "done")}, want: models.OmBackupDone, warnings: `[]`},
		"failed":     {snapshots: []any{inError("failed")}, want: models.OmBackupFailed, warnings: `[]`},
		"cancelled":  {snapshots: []any{snapshot(testBackupName, "canceled")}, want: models.OmBackupCancelled, warnings: `[]`},
		"ended":      {snapshots: []any{inError("incompatible")}, want: models.OmBackupDone, warnings: `["incompatible"]`},
		"is missing": {snapshots: []any{}, want: models.OmBackupMissing, warnings: `[]`},
	}
	for name, tc := range otherwise {
		t.Run("shows a found backup as stalled until PBM shows that it "+name, func(t *testing.T) {
			scan := newBackupScan(t)
			scan.read(t, now, []any{inError("stalled")}, nil)
			backup := scan.backup(t, testBackupName)
			assert.Equal(t, models.OmBackupFound, backup.Origin)
			assert.Equal(t, models.OmBackupFailed, backup.Status)
			assert.JSONEq(t, `["stalled"]`, string(backup.Warnings))
			scan.read(t, now.Add(time.Hour), tc.snapshots, nil)
			backup = scan.backup(t, testBackupName)
			assert.Equal(t, tc.want, backup.Status)
			assert.JSONEq(t, tc.warnings, string(backup.Warnings))
		})

		t.Run("shows the backup of an abandoned operation as stalled until PBM shows that it "+name, func(t *testing.T) {
			scan := newBackupScan(t)
			op := insertPbmOp(t, scan.db, scan.pbmCluster, backupRunKind, models.OmOperationAbandoned)
			old(t, scan, func(backup *models.OmBackup) {
				backup.Origin, backup.OperationID, backup.Status = models.OmBackupOnDemand, &op.ID, models.OmBackupRunning
			})
			require.NoError(t, scan.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return recordStalledBackup(tx, scan.clusterID, testBackupName)
			}))
			scan.read(t, now, []any{inError("stalled")}, nil)
			backup := scan.backup(t, testBackupName)
			assert.Equal(t, models.OmBackupFailed, backup.Status)
			assert.JSONEq(t, `["stalled"]`, string(backup.Warnings))
			scan.read(t, now.Add(time.Hour), tc.snapshots, nil)
			backup = scan.backup(t, testBackupName)
			assert.Equal(t, tc.want, backup.Status)
			assert.JSONEq(t, tc.warnings, string(backup.Warnings))
		})
	}

	t.Run("records a done backup that no longer fits the cluster as done, until it fits again", func(t *testing.T) {
		scan := newBackupScan(t)
		scan.read(t, now, []any{inError("incompatible")}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.NotNil(t, backup.RestoreTo)
		assert.JSONEq(t, `["incompatible"]`, string(backup.Warnings))
		scan.read(t, now.Add(time.Minute), []any{snapshot(testBackupName, "done")}, nil)
		assert.JSONEq(t, `[]`, string(scan.backup(t, testBackupName).Warnings))
	})

	t.Run("records whether a backup holds some namespaces only, and the type PBM gives it now", func(t *testing.T) {
		scan := newBackupScan(t)
		entry := snapshot(testBackupName, "done")
		entry["selective"] = true
		scan.read(t, now, []any{entry}, nil)
		assert.JSONEq(t, `["selective"]`, string(scan.backup(t, testBackupName).Warnings))
		entry["selective"], entry["type"] = nil, "incremental"
		scan.read(t, now.Add(time.Minute), []any{entry}, nil)
		backup := scan.backup(t, testBackupName)
		assert.JSONEq(t, `["selective"]`, string(backup.Warnings), "PBM may leave it out")
		assert.Equal(t, "incremental", backup.BackupType)
		entry["selective"] = false
		scan.read(t, now.Add(2*time.Minute), []any{entry}, nil)
		assert.JSONEq(t, `[]`, string(scan.backup(t, testBackupName).Warnings))
	})

	t.Run("leaves out values no backup has and takes them from a later read", func(t *testing.T) {
		scan := newBackupScan(t)
		odd := snapshot(testBackupName, "done")
		odd["size"], odd["restore_to"], odd["pbm_version"] = float64(-1), 1e300, "2.17.0; drop"
		scan.read(t, now, []any{
			"no backup", map[string]any{"name": 7}, snapshot("9999-12-10T13:47:28Z", "done"), snapshot("1999-12-10T13:47:28Z", "done"), odd,
		}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Nil(t, backup.SizeBytes)
		assert.Nil(t, backup.RestoreTo)
		assert.Nil(t, backup.PbmVersion)
		_, total, err := models.ListOmBackups(scan.db.Querier, scan.clusterID, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, total)

		scan.read(t, now.Add(time.Minute), []any{snapshot(testBackupName, "done")}, nil)
		backup = scan.backup(t, testBackupName)
		assert.Equal(t, int64(95351), *backup.SizeBytes)
		assert.Equal(t, time.Unix(1796824055, 0).UTC(), *backup.RestoreTo)
		assert.Equal(t, "2.17.0", *backup.PbmVersion)
		scan.read(t, now.Add(2*time.Minute), []any{odd}, nil)
		assert.Equal(t, int64(95351), *scan.backup(t, testBackupName).SizeBytes)
	})

	t.Run("records no found backup named minutes ahead, but follows one it knows", func(t *testing.T) {
		scan := newBackupScan(t)
		// The reconciliation compares the names with the clock.
		now := time.Now().UTC().Truncate(time.Microsecond)
		known, early := backupNameAt(now.Add(time.Hour)), backupNameAt(now.Add(backupFoundAhead-time.Minute))
		insertBackup(t, scan.db, scan.clusterID, known, func(backup *models.OmBackup) {
			backup.Status, backup.FirstSeenAt = models.OmBackupRunning, now.Add(-time.Hour)
		})
		scan.read(t, now, []any{
			snapshot(known, "done"), snapshot(early, "done"), snapshot(backupNameAt(now.Add(backupFoundAhead+time.Minute)), "done"),
		}, nil)
		_, total, err := models.ListOmBackups(scan.db.Querier, scan.clusterID, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		assert.Equal(t, models.OmBackupDone, scan.backup(t, known).Status)
		assert.Equal(t, models.OmBackupDone, scan.backup(t, early).Status)
	})

	t.Run("does not call a listed backup of an unknown type missing", func(t *testing.T) {
		scan := newBackupScan(t)
		old(t, scan, nil)
		entry := snapshot(testBackupName, "done")
		entry["type"] = "new"
		scan.read(t, now, []any{entry}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupDone, backup.Status)
		assert.Equal(t, "logical", backup.BackupType)
		assert.Equal(t, now, *backup.LastSeenAt)
	})

	t.Run("saves a record only when the read changes it", func(t *testing.T) {
		scan := newBackupScan(t)
		both := []any{snapshot(testBackupName, "done"), snapshot("2026-12-10T13:47:28Z", "done")}
		scan.read(t, now, both, nil)
		_, err := scan.db.Exec(`CREATE TABLE saves (name TEXT);
			CREATE FUNCTION count_save() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO saves VALUES (NEW.name); RETURN NEW; END $$;
			CREATE TRIGGER count_saves AFTER UPDATE ON om_backups FOR EACH ROW EXECUTE FUNCTION count_save()`)
		require.NoError(t, err)
		saves := func() int {
			var count int
			require.NoError(t, scan.db.QueryRow("SELECT count(*) FROM saves").Scan(&count))
			return count
		}
		scan.read(t, now.Add(time.Minute), both, nil)
		assert.Equal(t, 2, saves(), "one update of when both were seen")
		both[0] = inError("incompatible")
		scan.read(t, now.Add(2*time.Minute), both, nil)
		assert.Equal(t, 5, saves())
	})

	t.Run("forgets found backups past the bounds, and no others", func(t *testing.T) {
		scan := newBackupScan(t)
		op := insertPbmOp(t, scan.db, scan.pbmCluster, backupRunKind, models.OmOperationSucceeded)
		insert := func(day int, change func(*models.OmBackup)) string {
			name := backupNameAt(time.Date(2020, 1, day, 0, 0, 0, 0, time.UTC))
			insertBackup(t, scan.db, scan.clusterID, name, func(backup *models.OmBackup) {
				backup.Status, backup.FirstSeenAt = models.OmBackupMissing, now.Add(-time.Hour)
				change(backup)
			})
			return name
		}
		longAgo := new(now.Add(-31 * 24 * time.Hour))
		deleteSent := []byte(`["delete_sent"]`)
		insert(1, func(backup *models.OmBackup) { backup.MissingSince = longAgo })
		kept := []string{
			insert(3, func(backup *models.OmBackup) {
				backup.MissingSince, backup.Origin, backup.OperationID = longAgo, models.OmBackupOnDemand, &op.ID
			}),
			insert(2, func(backup *models.OmBackup) { backup.MissingSince, backup.DeleteOperationID = longAgo, &op.ID }),
			insert(7, func(backup *models.OmBackup) {
				backup.Status, backup.Warnings = models.OmBackupDone, deleteSent
				backup.StartedAt = new(time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC))
			}),
			insert(6, func(backup *models.OmBackup) { backup.MissingSince, backup.Warnings = longAgo, deleteSent }),
		}
		insert(4, func(backup *models.OmBackup) { backup.MissingSince = new(now.Add(-time.Hour)) })
		insert(5, func(backup *models.OmBackup) { backup.Status = models.OmBackupDone })
		held := backupNameAt(time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC))
		insertBackup(t, scan.db, scan.clusterID, held, func(backup *models.OmBackup) { backup.DeleteOperationID = &op.ID })
		_, err := scan.db.Exec("INSERT INTO om_backups (id, cluster_id, name, backup_type, origin, status, pbm_status, warnings, started_at, first_seen_at, "+
			"cleanup_unconfirmed, created_at, updated_at) "+
			"SELECT gen_random_uuid(), $1, to_char(at, 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"'), 'logical', 'found', 'done', 'done', '[]', at, now() - interval '1 hour', "+
			"false, now(), now() "+
			"FROM (SELECT timestamp '2021-01-01' + n * interval '1 minute' AS at FROM generate_series(1, 2000) n) s", scan.clusterID)
		require.NoError(t, err)
		scan.read(t, now, []any{}, map[string]any{factPbmClusterBackupsTruncated: true})
		listed, total, err := models.ListOmBackups(scan.db.Querier, scan.clusterID, 0, 0)
		require.NoError(t, err)
		require.Equal(t, 2005, total, "one a delete holds or may have damaged takes no other's place")
		assert.Equal(t, []string{kept[2], held}, []string{listed[0].Name, listed[1].Name})
		for i, name := range []string{kept[3], kept[0], kept[1]} {
			assert.Equal(t, name, listed[2002+i].Name)
		}
	})

	t.Run("leaves the backup an open operation watches to it, but for when it was seen", func(t *testing.T) {
		scan := newBackupScan(t)
		op := insertPbmOp(t, scan.db, scan.pbmCluster, backupRunKind, models.OmOperationRunning)
		old(t, scan, func(backup *models.OmBackup) {
			backup.Origin, backup.OperationID, backup.Status = models.OmBackupOnDemand, &op.ID, models.OmBackupRunning
		})
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		backup := scan.backup(t, testBackupName)
		assert.Equal(t, models.OmBackupRunning, backup.Status)
		assert.Equal(t, now, *backup.LastSeenAt)
		scan.read(t, now.Add(time.Minute), []any{}, nil)
		assert.Equal(t, models.OmBackupRunning, scan.backup(t, testBackupName).Status)

		_, err := scan.db.Exec("UPDATE om_operations SET status = 'failed' WHERE id = $1", op.ID)
		require.NoError(t, err)
		scan.read(t, now.Add(2*time.Minute), []any{snapshot(testBackupName, "done")}, nil)
		assert.Equal(t, models.OmBackupDone, scan.backup(t, testBackupName).Status)
	})

	t.Run("tries a read again after it could not record it", func(t *testing.T) {
		scan := newBackupScan(t)
		scan.read(t, now, "not a list", nil)
		scan.read(t, now, []any{snapshot(testBackupName, "done")}, nil)
		assert.Equal(t, models.OmBackupDone, scan.backup(t, testBackupName).Status)
	})

	t.Run("touches no other cluster's record", func(t *testing.T) {
		scan := newBackupScan(t)
		otherID := uuid.NewString()
		require.NoError(t, scan.db.Insert(&models.OmCluster{
			ID: otherID, Name: "other", Kind: models.OmClusterReplicaSet, Origin: models.OmClusterInstalled, Status: models.OmClusterManaged,
		}))
		insertBackup(t, scan.db, otherID, testBackupName, func(backup *models.OmBackup) { backup.FirstSeenAt = now.Add(-time.Hour) })
		scan.read(t, now, []any{}, nil)
		other, err := models.FindOmBackupByName(scan.db.Querier, otherID, testBackupName)
		require.NoError(t, err)
		assert.Equal(t, models.OmBackupDone, other.Status)
	})
}

func TestReconcileBackupsFailsOnDatabaseErrors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		refuse string
		text   string
	}{
		"the open backup": {
			refuse: "ALTER TABLE om_operations RENAME TO elsewhere",
			text:   `failed to read the open backup: pq: relation "om_operations" does not exist at column 16 (42P01)`,
		},
		"when backups were seen": {
			refuse: "CREATE TRIGGER refuse BEFORE UPDATE ON om_backups EXECUTE FUNCTION refuse()",
			text:   "failed to record when backups were seen: pq: refused by the test (P0001)",
		},
		"dropping old records": {
			refuse: "CREATE TRIGGER refuse BEFORE DELETE ON om_backups EXECUTE FUNCTION refuse()",
			text:   "failed to drop old backup records: pq: refused by the test (P0001)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scan := newBackupScan(t)
			_, err := scan.db.Exec("CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS " +
				"$$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$")
			require.NoError(t, err)
			_, err = scan.db.Exec(tc.refuse)
			require.NoError(t, err)
			err = scan.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				return recordScannedBackups(tx, scan.clusterID, &scannedBackups{at: time.Now()})
			})
			require.EqualError(t, err, tc.text)
		})
	}
}

func TestReconcileBackupsForgetsClusters(t *testing.T) {
	t.Parallel()
	scan := newBackupScan(t)
	scan.read(t, time.Now(), []any{}, nil)
	assert.Equal(t, []string{scan.clusterID}, slices.Collect(maps.Keys(scan.scheduler.backupsReconciled)))
	_, err := scan.db.Exec("UPDATE om_clusters SET status = 'removed', removed_at = now() WHERE id = $1", scan.clusterID)
	require.NoError(t, err)
	scan.scheduler.Tick(t.Context())
	assert.Empty(t, scan.scheduler.backupsReconciled)
}

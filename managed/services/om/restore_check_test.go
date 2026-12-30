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
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func (f configureFixture) checkRestore(t *testing.T, backupID string) (string, error) {
	t.Helper()
	resp, err := f.svc.CheckRestore(callerContext(t), &omv1.CheckRestoreRequest{BackupId: backupID})
	return resp.GetOperationId(), err
}

// readyRestore is readyFixture with the release each agent reports, named by its host.
func readyRestore(t *testing.T, db *reform.DB, versions ...string) (configureFixture, map[string]any) {
	t.Helper()
	f, facts := readyFixture(t, db)
	agents := make([]any, 0, len(versions)+1)
	agents = append(agents, map[string]any{"host": "node-c:27018", "role": "A", "ok": false})
	for i, version := range versions {
		agents = append(agents, map[string]any{"host": pbmTestHosts[i] + ":27018", "ok": true, "version": version, "role": "S"})
	}
	facts[factPbmClusterAgents] = agents
	return f, facts
}

func TestCheckRestore(t *testing.T) {
	t.Parallel()
	current := "v" + defaultPBMVersion

	t.Run("seals the backup and returns the open check, with backups switched off for the cluster", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, "2.18.0-1")
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.ClusterSettingTarget(f.clusterID), map[string]string{backupEnabledKey: "false"})
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		other := insertSeenBackup(t, db, f.clusterID, "2026-12-10T13:47:28Z", nil)
		operationID, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)

		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.Equal(t, "restore.check", op.Kind)
		assert.NotEmpty(t, pbmParamsOf(op).AutomationSecretID)
		assert.Equal(t, models.OmOperationChecking, op.Status)
		assert.WithinDuration(t, time.Now().Add(30*time.Minute), *op.DeadlineAt, time.Minute)
		params := pbmParamsOf(op)
		assert.Equal(t, &restoreCheckParams{BackupID: backup.ID, Name: testBackupName}, params.Check)
		assert.Len(t, params.Members, 2)
		check := &models.OmRestoreCheck{}
		require.NoError(t, db.FindByPrimaryKeyTo(check, operationID))
		assert.Equal(t, backup.ID, check.BackupID)
		assert.Equal(t, f.clusterID, check.ClusterID)
		assert.Nil(t, check.Report)

		again, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)
		assert.Equal(t, operationID, again)
		_, err = f.checkRestore(t, other.ID)
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with restore.check operation "+operationID)
		_, err = f.deleteBackup(t, other.ID)
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with restore.check operation "+operationID)
		assertPbmCheckWaitsForFreshScan(t, db, operationID, RestoreCheckKind())
	})

	for name, tc := range map[string]struct {
		versions []string
		change   func(*models.OmBackup)
		facts    func(map[string]any)
		text     string
	}{
		"a failed backup": {
			versions: []string{current, current},
			change:   func(backup *models.OmBackup) { backup.Status = models.OmBackupFailed },
			text:     "backup " + testBackupName + " is failed; only a finished backup can be restored",
		},
		"a missing backup": {
			versions: []string{current, current},
			change: func(backup *models.OmBackup) {
				backup.Status, backup.MissingSince = models.OmBackupMissing, new(time.Date(2026, 12, 26, 7, 9, 29, 0, time.UTC))
			},
			text: "backup " + testBackupName + " is missing: PMM's scan at 2026-12-26 07:09 UTC did not find it in the cluster's storage; if it " +
				"is back, the next scan shows it",
		},
		"a missing backup of an unknown time": {
			versions: []string{current, current},
			change:   func(backup *models.OmBackup) { backup.Status = models.OmBackupMissing },
			text:     "backup " + testBackupName + " is missing; only a finished backup can be restored",
		},
		"a physical backup": {
			versions: []string{current, current},
			change:   func(backup *models.OmBackup) { backup.BackupType = "physical" },
			text:     "PMM restores full logical backups only; backup " + testBackupName + " is physical",
		},
		"a selective backup": {
			versions: []string{current, current},
			change:   func(backup *models.OmBackup) { backup.Warnings = []byte(`["selective"]`) },
			text:     "PMM restores full logical backups only; backup " + testBackupName + " is selective",
		},
		"a backup that a delete was sent for": {
			versions: []string{current, current},
			change:   func(backup *models.OmBackup) { backup.Warnings = []byte(`["delete_sent"]`) },
			text: "a delete of backup " + testBackupName + " may have reached PBM and did not finish, so PMM does not know whether all of its files " +
				"are still there; delete it again, or choose another backup",
		},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, facts := readyRestore(t, db, tc.versions...)
			if tc.facts != nil {
				tc.facts(facts)
			}
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, tc.change)
			_, err := f.checkRestore(t, backup.ID)
			assertStatus(t, err, codes.FailedPrecondition, tc.text)
			var recorded int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM om_restore_checks").Scan(&recorded))
			assert.Zero(t, recorded)
		})
	}

	for name, tc := range map[string]struct {
		versions []string
		change   func(facts map[string]any)
	}{
		"a scan just read an old one":    {versions: []string{"v2.17.0", current}, change: func(map[string]any) {}},
		"a scan just read only old ones": {versions: []string{"2.9.1", "2.9.1"}, change: func(map[string]any) {}},
		"a release is not known":         {versions: []string{current, ""}, change: func(map[string]any) {}},
		"no scan has read agents":        {change: func(facts map[string]any) { delete(facts, factPbmClusterState) }},
	} {
		t.Run("leaves the releases to the check when "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, facts := readyRestore(t, db, tc.versions...)
			tc.change(facts)
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
			_, err := f.checkRestore(t, backup.ID)
			require.NoError(t, err)
		})
	}

	t.Run("a restore stays possible while backup is switched off for this PMM", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		operationID, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)
		again, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)
		assert.Equal(t, operationID, again)
	})

	t.Run("a new check replaces the finished ones of its backup", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		other := insertSeenBackup(t, db, f.clusterID, "2026-12-10T13:47:28Z", nil)
		old, kept := insertReport(t, db, f.clusterID, backup.ID), insertReport(t, db, f.clusterID, other.ID)
		operationID, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{kept, operationID}, restoreCheckIDs(t, db))
		assert.NotContains(t, restoreCheckIDs(t, db), old)
	})

	t.Run("refuses while the backup settings are not applied", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		f.setStorage(t, fsStorageProto)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		_, err := f.checkRestore(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "the backup settings of cluster "+f.clusterID+" are not applied to PBM yet; apply them first")
	})

	t.Run("refuses a cluster whose backup agent is not PMM's", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
		appendAcceptedState(t, db, f.pbmCluster, "")
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		_, err := f.checkRestore(t, backup.ID)
		assertStatus(t, err, codes.FailedPrecondition, "PMM did not install Percona Backup for MongoDB on this cluster, so it cannot restore "+
			"it. Remove it, install it from PMM and set the backup storage")
	})

	t.Run("refuses a found backup while the path overlaps another cluster's", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		err := db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refuseUnrestorable(tx, backup) })
		require.NoError(t, err)
		otherID := newOtherCluster(t, db, "orders", models.OmClusterManaged)
		recordLocation(t, db, otherID, s3Location(hostStorageProto.S3.Bucket, ""), false)
		err = db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refuseUnrestorable(tx, backup) })
		require.EqualError(t, err, "PMM cannot tell which cluster backup "+testBackupName+" belongs to, as the storage path of cluster "+
			f.clusterID+" overlaps a path of cluster 'orders' ("+otherID+"), so PMM does not restore it")
	})

	t.Run("does not find an unknown backup", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		_, err := f.checkRestore(t, "nothing")
		assertStatus(t, err, codes.NotFound, "backup nothing was not found")
	})
}

func TestRestoreReleaseRefusal(t *testing.T) {
	agents := func(versions ...string) []restoreAgent {
		out := make([]restoreAgent, 0, len(versions)/2)
		for i := 0; i < len(versions); i += 2 {
			out = append(out, restoreAgent{host: "n" + strconv.Itoa(i/2), version: versions[i], installed: versions[i+1]})
		}
		return out
	}
	for name, tc := range map[string]struct {
		agents []restoreAgent
		reason string
		text   string
	}{
		"the oldest release":                    {agents: agents("v2.18.0", "2.18.0-1.jammy")},
		"a newer one, installed release unread": {agents: agents("2.20.1", "")},
		"a two-digit major":                     {agents: agents("10.0.0", "10.0.0")},
		"a package newer than the agent": {
			agents: agents("2.17.0", "2.18.0-1", "2.18.0", "2.18.0-1"), reason: "pbm_agent_outdated",
			text: "a newer PBM is installed than the backup agent runs: n0 runs 2.17.0. Restart pbm-agent there, then check again",
		},
		"an old release and an unknown one": {
			agents: agents("2.17.0", "2.17.0", "", ""), reason: "pbm_too_old",
			text: "restore needs PBM 2.18.0 or newer on every data-bearing member; n0 runs 2.17.0. Uninstall PBM and install it again from " +
				"PMM, then apply the backup settings; the settings and backups are kept",
		},
		"a release of another form": {
			agents: agents("latest", "2.18.0"), reason: "pbm_version_unknown",
			text: "PMM does not know the PBM version of n0; check again",
		},
	} {
		t.Run(name, func(t *testing.T) {
			refusal := restoreReleaseRefusal(tc.agents)
			if tc.reason == "" {
				assert.Nil(t, refusal)
				return
			}
			assert.Equal(t, &pbmRefusalError{reason: tc.reason, text: tc.text}, refusal)
		})
	}
}

func TestRestoreVersionsDiffer(t *testing.T) {
	agent := func(host, version string) restoreAgent { return restoreAgent{host: host, version: version} }
	assert.Nil(t, restoreVersionsDiffer(nil))
	assert.Nil(t, restoreVersionsDiffer([]restoreAgent{agent("a", "v2.18.0"), agent("b", "2.18.0-1.jammy"), agent("c", "")}))
	refusal := restoreVersionsDiffer([]restoreAgent{agent("c", "2.18.10"), agent("b", "v2.18.9"), agent("a", "2.18.9"), agent("d", "")})
	require.NotNil(t, refusal)
	assert.Equal(t, "pbm_versions_differ", refusal.reason)
	assert.Equal(t, "restore needs one PBM version on all data-bearing members; they run 2.18.9 on a, b; 2.18.10 on c. If a restart "+
		"of pbm-agent does not bring them to one, uninstall PBM and install it again from PMM, then apply the backup settings; the settings and backups are kept", refusal.text)
}

func TestGetRestoreCheck(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newRestoreCheckOn(t, db)
	svc := &Service{db: db}
	get := func(operationID string) (*omv1.GetRestoreCheckResponse, error) {
		return svc.GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: operationID})
	}

	_, err := get("nothing")
	assertStatus(t, err, codes.NotFound, "restore check nothing was not found")
	unknown := uuid.NewString()
	_, err = get(unknown)
	assertStatus(t, err, codes.NotFound, "restore check "+unknown+" was not found")
	_, err = get(run.op.ID)
	assertStatus(t, err, codes.FailedPrecondition, "restore check "+run.op.ID+" has not finished")

	_, err = db.Exec("UPDATE om_restore_checks SET report = $1 WHERE operation_id = $2",
		[]byte(`{"backupName": "b", "restorable": true, "laterField": 1}`), run.op.ID)
	require.NoError(t, err)
	resp, err := get(run.op.ID)
	require.NoError(t, err)
	assert.Equal(t, "b", resp.BackupName)
	assert.True(t, resp.Restorable)

	_, err = (&Service{db: closedOmDB(t)}).GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: unknown})
	assertStatus(t, err, codes.Internal, "failed to read the restore check: sql: database is closed")
}

// insertReport stores the report of an ended check of a backup and returns the check's id.
func insertReport(t *testing.T, db *reform.DB, clusterID, backupID string) string {
	t.Helper()
	op := &models.OmOperation{
		ID: uuid.NewString(), Kind: restoreCheckKind, KindVersion: 1, ClusterID: &clusterID, Status: models.OmOperationSucceeded,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}
	require.NoError(t, db.Insert(op))
	require.NoError(t, db.Insert(&models.OmRestoreCheck{OperationID: op.ID, BackupID: backupID, ClusterID: clusterID, Report: []byte(`{}`)}))
	return op.ID
}

// restoreCheckIDs returns the checks PMM keeps.
func restoreCheckIDs(t *testing.T, db *reform.DB) []string {
	t.Helper()
	rows, err := db.SelectAllFrom(models.OmRestoreCheckTable, "")
	require.NoError(t, err)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.(*models.OmRestoreCheck).OperationID)
	}
	return ids
}

func TestReportsGoWithTheirBackup(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newRestoreCheckOn(t, db)
	in := func(work func(tx *reform.TX) error) {
		require.NoError(t, db.InTransactionContext(t.Context(), nil, work))
	}
	kept := insertReport(t, db, run.clusterID, run.record(t, testBackupName).ID)
	deleted := insertBackup(t, db, run.clusterID, "2026-11-01T13:47:28Z", func(backup *models.OmBackup) {
		backup.Status, backup.DeletedAt = models.OmBackupDeleted, new(models.Now())
	})
	insertReport(t, db, run.clusterID, deleted.ID)
	insertReport(t, db, run.clusterID, uuid.NewString())
	in(func(tx *reform.TX) error { return dropFoundBackups(tx, run.clusterID) })
	assert.ElementsMatch(t, []string{run.op.ID, kept}, restoreCheckIDs(t, db))

	params := pbmParamsOf(run.op)
	params.Delete = &backupDeleteParams{BackupID: run.record(t, testBackupName).ID, Name: testBackupName}
	in(func(tx *reform.TX) error {
		return backupDeleteOnSucceeded(tx, &models.OmOperation{ID: run.op.ID, Kind: backupDeleteKind, Params: encodeJSON(params)})
	})
	assert.Equal(t, []string{run.op.ID}, restoreCheckIDs(t, db), "a check that is open keeps what it read")

	in(func(tx *reform.TX) error { return deleteClusterRestoreChecks(tx, uuid.NewString()) })
	assert.Len(t, restoreCheckIDs(t, db), 1)
	in(func(tx *reform.TX) error { return settleClusterRecords(tx, run.op, run.clusterID) })
	assert.Empty(t, restoreCheckIDs(t, db), "nothing stays of a removed cluster")
}

func newRestoreCheckOn(t *testing.T, db *reform.DB) backupRun {
	t.Helper()
	run := backupRun{pbmRun: newPbmRun(t, db, restoreCheckKind), db: db}
	appendAcceptedState(t, db, run.pbmCluster, backupOwnerOperations)
	backup := insertBackup(t, db, run.clusterID, testBackupName, nil)
	params := pbmParamsOf(run.op)
	params.Check = &restoreCheckParams{BackupID: backup.ID, Name: backup.Name}
	run.op.Params = encodeJSON(params)
	require.NoError(t, db.Insert(&models.OmRestoreCheck{OperationID: run.op.ID, BackupID: backup.ID, ClusterID: run.clusterID}))
	return run
}

func newRestoreCheck(t *testing.T) backupRun {
	t.Helper()
	return newRestoreCheckOn(t, parallelTestDB(t))
}

// readingOf returns what the check has stored.
func (r backupRun) readingOf(t *testing.T) restoreReading {
	t.Helper()
	_, reading, err := loadRestoreCheck(r.db.Querier, r.op.ID)
	require.NoError(t, err)
	return reading
}

// findingCodes returns the codes of findings, a blocking one with an exclamation mark.
func findingCodes(findings []restoreFinding) []string {
	found := make([]string, 0, len(findings))
	for _, finding := range findings {
		mark := ""
		if finding.Blocking {
			mark = "!"
		}
		found = append(found, mark+finding.Code)
	}
	return found
}

// describedBackup is what PBM says of a finished backup of the test cluster.
func describedBackup() *pbmHostStepResult {
	result := describeResult("done", "done")
	result.LastWrite, result.FCV, result.MongodbVersion = new(int64(1796824055)), "8.0", "8.0.4-1"
	result.Selective, result.Replsets = new(false), []backupReplset{{Name: "rs0", Node: "node-b:27018"}}
	return result
}

func TestRestorePreflightStep(t *testing.T) {
	t.Parallel()
	named := extensionsPbmHostStepParams{Name: testBackupName, WithNamespaces: true}

	t.Run("reads the status, then the backup, without a wait between", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		require.NoError(t, saveRestoreReading(run.db.Querier, run.op.ID, restoreReading{Inventory: testInventory(t)}))
		key := run.begin(t, restorePreflightStep)
		kind, ref := run.reads(t, restorePreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(testBackupName))
		require.Equal(t, StepResultTimedOut, kind)
		assert.True(t, ref.Listed)
		kind, _ = run.reads(t, restorePreflightStep, key, key+"/1", named, describedBackup())
		require.Equal(t, StepResultOk, kind)
		reading := run.readingOf(t)
		assert.Empty(t, reading.Findings)
		assert.Equal(t, "rs0", reading.Inventory.ReplicaSet, "what the step before it read stays")
		assert.Equal(t, &restoreBackup{
			FCV: "8.0", MongodbVersion: "8.0.4-1", ReplicaSets: []string{"rs0"}, LastWrite: new(int64(1796824055)), Selective: new(false),
		}, reading.Backup)
	})

	t.Run("does not ask for the names of a backup PMM has a manifest of", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.recordTestManifest(t, nil)
		key := run.begin(t, restorePreflightStep)
		run.reads(t, restorePreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, listing(testBackupName))
		kind, _ := run.reads(t, restorePreflightStep, key, key+"/1", extensionsPbmHostStepParams{Name: testBackupName}, describedBackup())
		require.Equal(t, StepResultOk, kind)
	})

	for name, tc := range map[string]struct {
		change   func(result *pbmHostStepResult)
		describe bool
		want     []string
		text     string
	}{
		"PBM without a storage": {
			change: func(result *pbmHostStepResult) { result.Configured = false }, want: []string{"!not_configured"},
			text: "PBM on the cluster has no storage configured; apply the backup settings, then check again",
		},
		"a backup PBM does not list": {
			change: func(result *pbmHostStepResult) { result.Snapshots = []backupSnapshot{} }, want: []string{"!backup_gone"},
			text: "PBM does not list backup " + testBackupName + " in the cluster's storage, so there is nothing to restore",
		},
		"a list PBM is reading anew": {
			change: func(result *pbmHostStepResult) {
				result.Snapshots, result.Running = []backupSnapshot{}, &backupRunning{Type: pbmRunningResync}
			},
			want: []string{"!pbm_busy"}, text: "PBM is running another operation on the cluster; check again once it has ended",
		},
		"a list that PBM stopped reading anew": {
			change: func(result *pbmHostStepResult) {
				result.Snapshots, result.Running = []backupSnapshot{}, &backupRunning{Type: pbmRunningResync, Stalled: true}
			},
			want: []string{"!pbm_resync_stalled"}, text: resyncStalledText + abandonOpenText + applyAgainText,
		},
		"a delete that PMM did not send": {
			change:   func(result *pbmHostStepResult) { result.Running = &backupRunning{Type: "delete", Stalled: true} },
			describe: true, want: []string{"!pbm_delete_stalled"}, text: deleteStalledText + abandonOpenText + applyAgainText,
		},
		"an old and a down agent": {
			change: func(result *pbmHostStepResult) {
				result.Agents[0].Version = "v2.17.0"
				result.Agents[1].Version, result.Agents[1].Ok = "", false
			},
			describe: true, want: []string{"!agents_not_ready", "!pbm_agent_outdated"},
			text: "the backup agents on node-b:27018 are not ready; check that pbm-agent runs, then check again",
		},
		"agents of two releases": {
			change:   func(result *pbmHostStepResult) { result.Agents[1].Version = "v2.18.1" },
			describe: true, want: []string{"!pbm_versions_differ"},
			text: "restore needs one PBM version on all data-bearing members; they run 2.18.0 on node-a:27018; 2.18.1 on node-b:27018. " +
				"If a restart of pbm-agent does not bring them to one, uninstall PBM and install it again from PMM, then apply the backup settings; the settings and backups are kept",
		},
		"two releases, one of them older than PMM installed": {
			change:   func(result *pbmHostStepResult) { result.Agents[1].Version = "2.17.0" },
			describe: true, want: []string{"!pbm_agent_outdated", "!pbm_versions_differ"},
			text: "a newer PBM is installed than the backup agent runs: node-b:27018 runs 2.17.0. Restart pbm-agent there, then check again",
		},
		"two releases and an unknown one": {
			change: func(result *pbmHostStepResult) {
				result.Agents[1].Version = "2.18.1"
				unknown := result.Agents[1]
				unknown.Node, unknown.Version = "node-c:27018", ""
				result.Agents = append(result.Agents, unknown)
			},
			describe: true, want: []string{"!pbm_version_unknown", "!pbm_versions_differ"},
			text: "PMM does not know the PBM version of node-c:27018; check again",
		},
		"an agent of an unknown release, which is no difference": {
			change:   func(result *pbmHostStepResult) { result.Agents[1].Version = "" },
			describe: true, want: []string{"!pbm_version_unknown"},
			text: "PMM does not know the PBM version of node-b:27018; check again",
		},
		"a storage an agent cannot reach": {
			change:   func(result *pbmHostStepResult) { result.Agents[1].StorageError = true },
			describe: true, want: []string{"!storage_error"},
			text: "the backup agents on node-b:27018 cannot reach the storage; restore their access, then check again",
		},
		"a storage that is not initialized": {
			change:   func(result *pbmHostStepResult) { result.StorageNotInitialized = new(true) },
			describe: true, want: []string{"!storage_not_initialized"},
			text: "PBM has not initialized the storage; check that it exists, then apply the backup settings again",
		},
		"a backup PBM will not restore": {
			change:   func(result *pbmHostStepResult) { result.Snapshots[0].ErrorCode = "incompatible" },
			describe: true, want: []string{"!backup_incompatible"},
			text: "PBM lists backup " + testBackupName + " as one it cannot restore to this cluster",
		},
		"a backup that PBM shows with an error": {
			change: func(result *pbmHostStepResult) {
				result.Snapshots[0].Status, result.Snapshots[0].ErrorCode = "error", "failed"
			},
			describe: true, want: []string{"!backup_in_error"},
			text: "PBM shows backup " + testBackupName + " with an error, for example because files of it are missing; choose another backup",
		},
		"a selective physical backup": {
			change: func(result *pbmHostStepResult) {
				result.Snapshots[0].Type, result.Snapshots[0].Selective = "physical", new(true)
			},
			describe: true, want: []string{"!backup_type_unsupported"},
			text: "PMM restores full logical backups only; backup " + testBackupName + " is physical",
		},
	} {
		t.Run("finds "+name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			key := run.begin(t, restorePreflightStep)
			status := listing(testBackupName)
			tc.change(status)
			kind, _ := run.reads(t, restorePreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, status)
			if tc.describe {
				require.Equal(t, StepResultTimedOut, kind)
				kind, _ = run.reads(t, restorePreflightStep, key, key+"/1", named, describedBackup())
			}
			require.Equal(t, StepResultOk, kind)
			findings := run.readingOf(t).Findings
			assert.Equal(t, tc.want, findingCodes(findings))
			assert.Equal(t, tc.text, findings[0].Text)
		})
	}

	// listed runs the step until it describes the backup and returns the describe's submission.
	listed := func(t *testing.T, run backupRun, key string, status *pbmHostStepResult) {
		t.Helper()
		run.reads(t, restorePreflightStep, key, key+"/0", extensionsPbmHostStepParams{}, status)
		run.sends(key+"/1", run.memberAt(t, key), pbmHostStepDescribeBackup, named, accepted("sub-describe"))
		run.tick(t, restorePreflightStep, key)
	}

	t.Run("finds a backup that PBM shows with an error in its list and in its description once", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restorePreflightStep)
		status := listing(testBackupName)
		status.Snapshots[0].Status, status.Snapshots[0].ErrorCode = "error", "failed"
		listed(t, run, key, status)
		found := describedBackup()
		found.Status = "error"
		run.ends("sub-describe", hostStepObserveOk, "", found)
		kind, _ := run.tick(t, restorePreflightStep, key)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, []string{"!backup_in_error"}, findingCodes(run.readingOf(t).Findings))
	})

	t.Run("finds an unfinished selective backup", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restorePreflightStep)
		listed(t, run, key, listing(testBackupName))
		found := describedBackup()
		found.Status, found.Selective = "running", new(true)
		run.ends("sub-describe", hostStepObserveOk, "", found)
		kind, _ := run.tick(t, restorePreflightStep, key)
		require.Equal(t, StepResultOk, kind)
		findings := run.readingOf(t).Findings
		assert.Equal(t, []string{"!backup_not_restorable", "!backup_type_unsupported"}, findingCodes(findings))
		assert.Equal(t, "backup "+testBackupName+" is running; only a finished backup can be restored", findings[0].Text)
	})

	t.Run("finds a backup that goes away between the two reads", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restorePreflightStep)
		listed(t, run, key, listing(testBackupName))
		run.ends("sub-describe", hostStepObserveFailed, backupReasonMissing, nil)
		kind, ref := run.tick(t, restorePreflightStep, key)
		require.Equal(t, StepResultOk, kind)
		assert.Empty(t, ref.Reason)
		assert.Equal(t, []string{"!backup_gone"}, findingCodes(run.readingOf(t).Findings))
	})

	t.Run("goes on without the backup's details once something blocks a restore", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restorePreflightStep)
		status := listing(testBackupName)
		status.Agents[1].StorageError = true
		listed(t, run, key, status)
		run.ends("sub-describe", hostStepObserveFailed, pbmReasonNotConfigured, nil)
		kind, _ := run.tick(t, restorePreflightStep, key)
		require.Equal(t, StepResultOk, kind)
		reading := run.readingOf(t)
		assert.Equal(t, []string{"!storage_error"}, findingCodes(reading.Findings))
		assert.Nil(t, reading.Backup)
	})

	t.Run("fails when PBM's answers cannot be read", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restorePreflightStep)
		var kind StepResultKind
		var ref pbmStepRef
		for i := range backupMaxFailedReads {
			sendKey := key + "/" + strconv.Itoa(i)
			run.sends(sendKey, run.memberAt(t, key), pbmHostStepStatus, extensionsPbmHostStepParams{}, accepted(sendKey))
			run.tick(t, restorePreflightStep, key)
			run.ends(sendKey, hostStepObserveFailed, pbmReasonPbmUnread, nil)
			kind, ref = run.tick(t, restorePreflightStep, key)
			run.readNow(t, key)
		}
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PBM's answer could not be read; check pbm-agent on the members, then try again",
			run.failure(t, restorePreflightStep, ref))
	})
}

// testInventory is what a healthy cluster of the test backup's namespaces holds.
func testInventory(t *testing.T) *clusterInventory {
	t.Helper()
	_, inventory := comparedPair(t)
	inventory.Member, inventory.ReplicaSet, inventory.FCV, inventory.MongodbVersion = "node-a:27018", "rs0", "8.0", "8.0.13-4"
	inventory.LastWrite, inventory.Clients = new(int64(1796900000)), []inventoryClient{}
	inventory.Members = []inventoryMember{
		{Host: "node-a:27018", State: "PRIMARY", Healthy: true},
		{Host: "node-b:27018", State: "SECONDARY", Healthy: true},
		{Host: "node-c:27018", State: "DOWN", Arbiter: true},
	}
	return inventory
}

func inventoryResult(inventory *clusterInventory) *pbmHostStepResult {
	result := &pbmHostStepResult{Inventory: inventory}
	result.Kind = pbmHostStepInventory
	return result
}

func TestFailedReadsWithoutAPrimary(t *testing.T) {
	const unreadable = "inventory_unreadable"
	for name, tc := range map[string]struct {
		reasons []string
		want    string
	}{
		"one member that says so counts once the reads are used up": {
			reasons: []string{unreadable, "no_primary", unreadable, unreadable, unreadable}, want: "no_primary",
		},
		"no member says so": {reasons: []string{unreadable, unreadable, unreadable, unreadable, unreadable}, want: unreadable},
		"a reason that reading again does not change goes first": {
			reasons: []string{"no_primary", "inventory_timed_out"}, want: "inventory_timed_out",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ref := &pbmStepRef{Targets: []int{0, 1, 2, 3, 4}}
			for i, reason := range tc.reasons {
				ref.MemberIndex, ref.Reason = ref.Targets[i], reason
				want := StepResultTimedOut
				if i == len(tc.reasons)-1 {
					want = StepResultFailed
				}
				require.Equal(t, want, failedRead(ref, StepResultFailed, 0, time.Now()), "read %d", i)
			}
			assert.Equal(t, tc.want, ref.Reason)
		})
	}
}

func TestRestoreInventoryStep(t *testing.T) {
	t.Parallel()
	t.Run("keeps the reading out of the step's reference", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		require.NoError(t, saveRestoreReading(run.db.Querier, run.op.ID, restoreReading{Backup: &restoreBackup{FCV: "8.0"}}))
		key := run.begin(t, restoreInventoryStep)
		inventory := testInventory(t)
		inventory.Clients = []inventoryClient{{Application: "or\x00ders", User: "shop.app", Connections: 1}}
		kind, ref := run.reads(t, restoreInventoryStep, key, key+"/0", extensionsPbmHostStepParams{}, inventoryResult(inventory))
		require.Equal(t, StepResultOk, kind)
		assert.NotContains(t, string(encodeJSON(ref)), "shop")
		reading := run.readingOf(t)
		assert.Equal(t, "8.0", reading.Backup.FCV)
		assert.Equal(t, "rs0", reading.Inventory.ReplicaSet)
		assert.Equal(t, "orders", reading.Inventory.Clients[0].Application)
		assert.Len(t, reading.Inventory.Namespaces, 4)
	})

	fails := func(t *testing.T, reason string) (backupRun, StepResultKind, pbmStepRef) {
		t.Helper()
		run := newRestoreCheck(t)
		key := run.begin(t, restoreInventoryStep)
		var kind StepResultKind
		var ref pbmStepRef
		for i := range backupMaxFailedReads {
			sendKey := key + "/" + strconv.Itoa(i)
			run.sends(sendKey, run.memberAt(t, key), pbmHostStepInventory, extensionsPbmHostStepParams{}, accepted(sendKey))
			run.tick(t, restoreInventoryStep, key)
			run.ends(sendKey, hostStepObserveFailed, reason, nil)
			kind, ref = run.tick(t, restoreInventoryStep, key)
			run.readNow(t, key)
		}
		return run, kind, ref
	}

	noPrimary := []restoreFinding{{Code: "no_primary", Blocking: true, Text: "the replica set has no primary, or it keeps changing; " +
		"a restore needs one. Check the members, then check again"}}
	// answers ends the check's reads of the cluster with the reasons in order, an empty one with the cluster, and returns the
	// members asked.
	answers := func(t *testing.T, run backupRun, key string, reasons ...string) ([]int, StepResultKind) {
		t.Helper()
		asked := make([]int, 0, len(reasons))
		kind := StepResultTimedOut
		for i, reason := range reasons {
			require.Equal(t, StepResultTimedOut, kind, "the read before did not end the step")
			sendKey := key + "/" + strconv.Itoa(i)
			member := run.memberAt(t, key)
			asked = append(asked, member)
			run.sends(sendKey, member, pbmHostStepInventory, extensionsPbmHostStepParams{}, accepted(sendKey))
			run.tick(t, restoreInventoryStep, key)
			if reason == "" {
				run.ends(sendKey, hostStepObserveOk, "", inventoryResult(testInventory(t)))
			} else {
				run.ends(sendKey, hostStepObserveFailed, reason, nil)
			}
			kind, _ = run.tick(t, restoreInventoryStep, key)
			run.readNow(t, key)
		}
		return asked, kind
	}

	t.Run("the last known primary is asked first", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.executor.metrics = &fakeMetricsFactReader{facts: map[string]map[string]any{
			pbmParamsOf(run.op).Members[1].ServiceID: {fieldState: memberStatePrimary},
		}}
		key := run.begin(t, restoreInventoryStep)
		run.sends(key+"/0", 1, pbmHostStepInventory, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, restoreInventoryStep, key)
	})

	t.Run("a replica set two members know no primary of has none, and nothing asks PBM", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		asked, kind := answers(t, run, run.begin(t, restoreInventoryStep), "no_primary", "no_primary")
		require.Equal(t, StepResultOk, kind)
		assert.NotEqual(t, asked[0], asked[1])
		assert.Equal(t, noPrimary, run.readingOf(t).Findings)
		assert.Nil(t, run.readingOf(t).Inventory)

		kind, _ = run.tick(t, restorePreflightStep, run.begin(t, restorePreflightStep))
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, noPrimary, run.readingOf(t).Findings)
	})

	t.Run("a member that is cut off, or asked while the primary changes, does not settle it", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		_, kind := answers(t, run, run.begin(t, restoreInventoryStep), "no_primary", "")
		require.Equal(t, StepResultOk, kind)
		assert.Empty(t, run.readingOf(t).Findings)
		assert.NotNil(t, run.readingOf(t).Inventory)
	})

	t.Run("a member that says so twice counts once every other one was asked in vain", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		_, kind := answers(t, run, run.begin(t, restoreInventoryStep), "no_primary", "inventory_unreadable", "no_primary")
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, noPrimary, run.readingOf(t).Findings)
	})

	t.Run("the only data-bearing member is asked twice", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		params := pbmParamsOf(run.op)
		params.Members = params.Members[:1]
		run.op.Params = encodeJSON(params)
		asked, kind := answers(t, run, run.begin(t, restoreInventoryStep), "no_primary", "no_primary")
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, []int{0, 0}, asked)
		assert.Equal(t, noPrimary, run.readingOf(t).Findings)
	})

	t.Run("an answer without a list is not an empty cluster", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restoreInventoryStep)
		inventory := testInventory(t)
		inventory.Users = nil
		_, ref := run.reads(t, restoreInventoryStep, key, key+"/0", extensionsPbmHostStepParams{}, inventoryResult(inventory))
		assert.Equal(t, "inventory_unreadable", ref.Reason)
		assert.Equal(t, 1, ref.FailedReads)
		assert.Nil(t, run.readingOf(t).Inventory)
	})

	t.Run("a cluster that takes too long to read fails the check", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		key := run.begin(t, restoreInventoryStep)
		run.sends(key+"/0", run.memberAt(t, key), pbmHostStepInventory, extensionsPbmHostStepParams{}, accepted("sub-1"))
		run.tick(t, restoreInventoryStep, key)
		run.ends("sub-1", hostStepObserveFailed, "inventory_timed_out", nil)
		kind, ref := run.tick(t, restoreInventoryStep, key)
		require.Equal(t, StepResultFailed, kind, "another read as long as this one may not end before the deadline")
		assert.Equal(t, "reading what the primary has took too long, as on one under load; try again later",
			run.failure(t, restoreInventoryStep, ref))
	})

	t.Run("a cluster that cannot be read is not", func(t *testing.T) {
		t.Parallel()
		run, kind, ref := fails(t, "inventory_unreadable")
		require.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "PMM could not reach the primary, log in to it or read all of it; check that the primary answers, then try again",
			run.failure(t, restoreInventoryStep, ref))
	})
}

func TestRestoreWriteBlockStep(t *testing.T) {
	t.Parallel()
	read := extensionsPbmHostStepParams{Action: "read"}
	// with is a check that has read a cluster at the feature compatibility version.
	with := func(t *testing.T, fcv string) backupRun {
		t.Helper()
		run := newRestoreCheck(t)
		inventory := testInventory(t)
		inventory.FCV = fcv
		require.NoError(t, saveRestoreReading(run.db.Querier, run.op.ID, restoreReading{Inventory: inventory}))
		return run
	}
	noMode := &pbmHostStepResult{Kind: pbmHostStepWriteBlock, WriteBlock: &writeBlockResult{CanSwitch: true}}

	for name, tc := range map[string]struct {
		result *pbmHostStepResult
		want   bool
	}{
		"a user that may block writes":      {result: writesAre(1, 1, true), want: true},
		"a user that may not":               {result: writesAre(1, 1, false)},
		"a MongoDB that has no write block": {result: noMode},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := with(t, "8.0")
			key := run.begin(t, restoreWriteBlockStep)
			kind, _ := run.reads(t, restoreWriteBlockStep, key, key+"/0", read, tc.result)
			require.Equal(t, StepResultOk, kind)
			reading := run.readingOf(t)
			assert.Equal(t, &tc.want, reading.CanBlockWrites)
			assert.Equal(t, "rs0", reading.Inventory.ReplicaSet, "what the step before it read stays")
		})
	}

	for enforced, want := range map[string][2]bool{"true": {}, "false": {true, false}, "null": {false, true}} {
		t.Run("keeps that authentication is enforced: "+enforced, func(t *testing.T) {
			t.Parallel()
			run := with(t, "8.0")
			key := run.begin(t, restoreWriteBlockStep)
			kind, _ := run.reads(t, restoreWriteBlockStep, key, key+"/0", read, writesAreWithAuth(1, 1, true, enforced))
			require.Equal(t, StepResultOk, kind)
			reading := run.readingOf(t)
			assert.Equal(t, want, [2]bool{reading.PartialBlock, reading.AuthUnread})
			assert.Equal(t, new(true), reading.CanBlockWrites)
		})
	}

	t.Run("a feature compatibility version that is too old, or no reading of the cluster, asks nothing", func(t *testing.T) {
		t.Parallel()
		run := with(t, "5.0")
		for _, inventory := range []*clusterInventory{run.readingOf(t).Inventory, nil} {
			require.NoError(t, saveRestoreReading(run.db.Querier, run.op.ID, restoreReading{Inventory: inventory}))
			kind, _, err := run.executor.runRestoreWriteBlockStep(t.Context(), "key", 1, pbmParamsOf(run.op), pbmStepRef{})
			require.NoError(t, err)
			assert.Equal(t, StepResultOk, kind)
			assert.Nil(t, run.readingOf(t).CanBlockWrites)
		}
	})

	t.Run("asks as the automation user when the agent's user cannot log in", func(t *testing.T) {
		t.Parallel()
		run := with(t, "8.0")
		key := run.begin(t, restoreWriteBlockStep)
		run.sends(key+"/0", 1, pbmHostStepWriteBlock, read, accepted("sub-1"))
		run.tick(t, restoreWriteBlockStep, key)
		run.ends("sub-1", hostStepObserveFailed, "login_failed", nil)
		kind, _ := run.tick(t, restoreWriteBlockStep, key)
		require.Equal(t, StepResultTimedOut, kind)
		params := extensionsPbmHostStepParams{OS: "ubuntu", Action: "read", Login: &writeBlockLogin{Username: automationUsername, MongodPort: 27018}}
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 0, pbmHostStepWriteBlock, params, new("automation-pw"))).
			Return(accepted("sub-2"), nil).Once()
		run.tick(t, restoreWriteBlockStep, key)
		run.ends("sub-2", hostStepObserveOk, "", writesAre(1, 1, true))
		kind, _ = run.tick(t, restoreWriteBlockStep, key)
		require.Equal(t, StepResultOk, kind)
		assert.Equal(t, new(true), run.readingOf(t).CanBlockWrites)
	})

	t.Run("one that cannot be read stays unknown and does not fail the check", func(t *testing.T) {
		t.Parallel()
		run := with(t, "8.0")
		key := run.begin(t, restoreWriteBlockStep)
		var kind StepResultKind
		var ref pbmStepRef
		for i := range backupMaxFailedReads {
			require.NotEqual(t, StepResultOk, kind)
			sendKey := key + "/" + strconv.Itoa(i)
			run.sends(sendKey, run.memberAt(t, key), pbmHostStepWriteBlock, read, accepted(sendKey))
			run.tick(t, restoreWriteBlockStep, key)
			run.ends(sendKey, hostStepObserveFailed, "cluster_unreadable", nil)
			kind, ref = run.tick(t, restoreWriteBlockStep, key)
			run.readNow(t, key)
		}
		assert.Equal(t, StepResultOk, kind)
		assert.Empty(t, ref.Reason)
		assert.Nil(t, run.readingOf(t).CanBlockWrites)
	})

	for name, tc := range map[string]struct {
		code codes.Code
		kind StepResultKind
		err  string
	}{
		"a PMM Extensions that does not know the request leaves it unknown": {code: codes.InvalidArgument, kind: StepResultOk},
		"a PMM Extensions that does not answer is asked again": {
			code: codes.Unavailable, err: "rpc error: code = Unavailable desc = refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := with(t, "8.0")
			key := run.begin(t, restoreWriteBlockStep)
			params := read
			params.OS = "ubuntu"
			run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/0", 1, pbmHostStepWriteBlock, params, nil)).
				Return(nil, status.Error(tc.code, "refused")).Once()
			kind, _, err := run.executor.Run(t.Context(), run.runPlan(-1, restoreWriteBlockStep), key)
			assert.Equal(t, tc.kind, kind)
			if tc.err == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, tc.err)
			}
			assert.Nil(t, run.readingOf(t).CanBlockWrites)
		})
	}
}

func TestInventoryResultDecodes(t *testing.T) {
	t.Parallel()
	var obs extensionsPbmHostStepObservation
	require.NoError(t, json.Unmarshal([]byte(`{"status": "ok", "reason": null, "result": {"kind": "cluster_inventory", "member": "node00:27017",
		"replica_set": "rs9", "read_started_at": 1798238868, "read_ended_at": 1798238869, "mongodb_version": "7.0.50-26", "fcv": "7.0",
		"fcv_target": "7.0", "changed_during_read": 2,
		"databases": [{"name": "shop", "size": 208896}, {"name": "new", "size": null}], "database_count": 2, "databases_truncated": false,
		"namespace_count": 1, "namespaces_truncated": false, "index_count": 1, "truncated": false, "users": ["admin.app.ro"],
		"users_truncated": false, "roles": [], "roles_truncated": false, "clients": [{"application": null, "user": null, "connections": 4,
		"active": 2, "name_cut": false}], "clients_truncated": false, "client_connections": 4, "members": [{"host": "node00:27017",
		"state": "PRIMARY", "arbiter": false, "healthy": true}], "last_write": null, "namespaces": [{"ns": "shop.orders", "type": "collection",
		"options": {"timeseries": null, "expire_after_seconds": null, "capped": false, "clustered": false, "has_validator": false,
		"has_collation": false, "other_options": ["max"]}, "indexes": [{"name": "_id_", "other_options": [], "key": [{"field": "_id", "order": 1}],
		"unique": false, "sparse": false,
		"hidden": false, "partial": false, "partial_filter_fields": [], "expire_after_seconds": null, "collation": null}]}]}}`), &obs))
	require.True(t, backupResultFits(obs.Result, pbmHostStepInventory))
	assert.Equal(t, &clusterInventory{
		Member: "node00:27017", ReplicaSet: "rs9", ReadStartedAt: 1798238868, ReadEndedAt: 1798238869, MongodbVersion: "7.0.50-26", FCV: "7.0",
		FCVTarget: new("7.0"), ChangedDuringRead: 2,
		Databases: []inventoryDatabase{{Name: "shop", Size: new(int64(208896))}, {Name: "new"}}, DatabaseCount: 2,
		Namespaces: []backupNamespace{{
			Namespace: "shop.orders", Type: "collection", Options: &backupOptions{OtherOptions: &[]string{"max"}},
			Indexes: []backupIndex{{
				Name: "_id_", OtherOptions: &[]string{}, Key: []backupIndexField{{Field: "_id", Order: float64(1)}}, PartialFilterFields: []string{},
			}},
		}},
		NamespaceCount: 1, IndexCount: 1, Users: []string{"admin.app.ro"}, Roles: []string{},
		Clients: []inventoryClient{{Connections: 4, Active: 2}}, ClientConnections: 4,
		Members: []inventoryMember{{Host: "node00:27017", State: "PRIMARY", Healthy: true}},
	}, obs.Result.Inventory)

	require.NoError(t, json.Unmarshal([]byte(`{"result": {"kind": "pbm_fs_check", "members": [1, 2]}}`), &obs))
	assert.Equal(t, []int{1, 2}, obs.Result.Members)
	assert.False(t, backupResultFits(obs.Result, pbmHostStepInventory))
	assert.False(t, backupResultFits(inventoryResult(nil), pbmHostStepInventory))
	for name, change := range map[string]func(*clusterInventory){
		"databases": func(i *clusterInventory) { i.Databases = nil }, "namespaces": func(i *clusterInventory) { i.Namespaces = nil },
		"users": func(i *clusterInventory) { i.Users = nil }, "roles": func(i *clusterInventory) { i.Roles = nil },
		"members": func(i *clusterInventory) { i.Members = nil }, "replica set": func(i *clusterInventory) { i.ReplicaSet = "" },
	} {
		inventory := testInventory(t)
		require.True(t, inventory.readable())
		change(inventory)
		assert.False(t, inventory.readable(), "without %s", name)
	}
	require.Error(t, json.Unmarshal([]byte(`{"result": []}`), &obs))
	assert.False(t, backupResultFits(&pbmHostStepResult{Kind: pbmHostStepManifest}, pbmHostStepManifest))
	assert.True(t, backupResultFits(&pbmHostStepResult{Kind: pbmHostStepManifest, Namespaces: []backupNamespace{}}, pbmHostStepManifest))
}

// recordTestManifest records what the test backup holds, as a manifest step does.
func (r backupRun) recordTestManifest(t *testing.T, change func(*models.OmBackupManifest)) {
	t.Helper()
	backup := r.record(t, testBackupName)
	manifest := &models.OmBackupManifest{
		BackupID: backup.ID, NamespacesSource: models.OmBackupNamespacesArchive, Manifest: []byte(comparedNamespaces), NamespaceCount: 4,
		Users: []byte(`["admin.pmm", "shop.app.rw"]`), Roles: []byte(`["shop.clerk"]`),
		StructureChangesAfter: new(int32(0)), AccountChangesAfter: new(int32(0)),
		ChangedDuring:    []byte(`{"created":[],"removed":[],"unsettled":[]}`),
		NamespacesAtRisk: []byte(`[]`), RestoreMayStop: []byte(`[]`),
	}
	if change != nil {
		change(manifest)
	}
	require.NoError(t, r.db.Insert(manifest))
}

// applyTestStorage records the storage of pbmObservedConfig as applied and the scan that read it from PBM.
func (r backupRun) applyTestStorage(t *testing.T) map[string]any {
	t.Helper()
	return r.applyTestStorageAt(t, time.Now().Add(-time.Minute))
}

// applyTestStorageAt is applyTestStorage with the time PMM applied the storage at.
func (r backupRun) applyTestStorageAt(t *testing.T, appliedAt time.Time) map[string]any {
	t.Helper()
	rendered, err := renderPbmConfig(pbmVectors(t, "v2_s3_compatible_host.json")[0].input(t))
	require.NoError(t, err)
	config, err := pbmConfigOf(rendered)
	require.NoError(t, err)
	config.AppliedAt = new(appliedAt.UTC())
	state, err := currentAcceptedState(r.db.Querier, r.clusterID)
	require.NoError(t, err)
	state.Backup.Config = &config
	document, err := models.MarshalAcceptedState(state)
	require.NoError(t, err)
	require.NoError(t, r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		_, err := models.AppendClusterState(tx, r.clusterID, models.AcceptedStateSchemaVersion, document, r.op.ID)
		return err
	}))
	var reduced map[string]any
	require.NoError(t, json.Unmarshal([]byte(pbmObservedConfig), &reduced))
	r.reader.facts[r.clusterID] = map[string]any{
		factPbmClusterConfig: reduced, factPbmClusterReadAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	return reduced
}

func TestRestoreCompareStep(t *testing.T) {
	t.Parallel()
	// compare runs the step over what the steps before it read and returns the report.
	compare := func(t *testing.T, run backupRun, reading restoreReading) *omv1.GetRestoreCheckResponse {
		t.Helper()
		require.NoError(t, saveRestoreReading(run.db.Querier, run.op.ID, reading))
		key := run.begin(t, restoreCompareStep)
		kind, _ := run.tick(t, restoreCompareStep, key)
		require.Equal(t, StepResultOk, kind)
		resp, err := (&Service{db: run.db}).GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: run.op.ID})
		require.NoError(t, err)
		return resp
	}
	read := func(t *testing.T) restoreReading {
		t.Helper()
		reading := restoreReading{Inventory: testInventory(t), CanBlockWrites: new(true)}
		reading.addDescribed(describedBackup(), testBackupName)
		return reading
	}
	codesOf := func(report *omv1.GetRestoreCheckResponse) []string {
		findings := make([]restoreFinding, 0, len(report.Findings))
		for _, finding := range report.Findings {
			findings = append(findings, restoreFinding{Code: finding.Code, Blocking: finding.Blocking})
		}
		return findingCodes(findings)
	}

	t.Run("reports an unchanged cluster as matching, once", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		report := compare(t, run, read(t))
		assert.Equal(t, run.op.ID, report.OperationId)
		assert.Equal(t, run.clusterID, report.ClusterId)
		assert.Equal(t, run.record(t, testBackupName).ID, report.BackupId)
		assert.Equal(t, testBackupName, report.BackupName)
		assert.True(t, report.Restorable)
		assert.Empty(t, report.Findings)
		assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED, report.Comparison.Result)
		require.Len(t, report.Comparison.NotCompared, 1)
		assert.Equal(t, "account_details", report.Comparison.NotCompared[0].Code)
		assert.False(t, report.Comparison.NotCompared[0].Unknown)
		assert.Equal(t, "only the names of users and roles were compared, not passwords, the roles of users or the privileges of roles; a "+
			"restore brings back those of the backup", report.Comparison.NotCompared[0].Text)
		assert.Len(t, report.Comparison.DatabasesDropped, 2)
		assert.Nil(t, report.Comparison.NamespacesMissing)
		assert.Equal(t, int64(1796824055), report.RestoreTo.Seconds)
		assert.Equal(t, int64(1796900000), report.LastWrite.Seconds)

		check, reading, err := loadRestoreCheck(run.db.Querier, run.op.ID)
		require.NoError(t, err)
		assert.Nil(t, check.Reading)
		assert.Equal(t, restoreReading{}, reading)
		kind, _, err := run.executor.runRestoreCompareStep(t.Context(), pbmParamsOf(run.op), pbmStepRef{})
		require.NoError(t, err)
		require.Equal(t, StepResultOk, kind)
		again, _, err := loadRestoreCheck(run.db.Querier, run.op.ID)
		require.NoError(t, err)
		assert.Equal(t, check, again, "a step run again keeps the report")
	})

	for name, cut := range map[string]func(*clusterInventory){
		"cut":                    func(i *clusterInventory) { i.DatabasesTruncated = true },
		"shorter than the count": func(i *clusterInventory) { i.DatabaseCount++ },
	} {
		t.Run("a list of the databases that is "+name+" blocks", func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, nil)
			reading := read(t)
			cut(reading.Inventory)
			report := compare(t, run, reading)
			assert.False(t, report.Restorable)
			assert.Equal(t, []string{"!cluster_databases_cut"}, codesOf(report))
			assert.Equal(t, "this cluster has more databases than PMM can read, so PMM cannot say which ones the restore would delete; "+
				"check again once it has fewer", report.Findings[0].Text)
			_, err := checkedPlan(run.db.Querier, report.BackupId, run.op.ID)
			assertStatus(t, err, codes.FailedPrecondition, "restore check "+run.op.ID+" found something that blocks a restore")
		})
	}

	t.Run("reports differences, clients and what was not compared", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, func(manifest *models.OmBackupManifest) { manifest.Users = nil })
		reading := read(t)
		orders(t, reading.Inventory.Namespaces).Indexes[1].Unique = true
		reading.Inventory.Databases[0].Size = new(int64(208896))
		reading.Inventory.Clients = []inventoryClient{{Application: "orders-api", User: "shop.app", Connections: 3, Active: 1}}
		reading.Inventory.ClientConnections, reading.Inventory.LastWrite = 5, new(int64(1796824054))
		report := compare(t, run, reading)
		assert.True(t, report.Restorable)
		assert.Equal(t, []string{"clients_connected", "restores_nothing_newer"}, codesOf(report))
		assert.Equal(t, "clients hold 5 connections to the primary: 'orders-api' (3); stop the applications before a restore, as it drops what "+
			"they use and does not keep what they write meanwhile", report.Findings[0].Text)
		assert.Equal(t, "orders-api", report.Clients[0].Application)
		assert.Equal(t, int32(5), report.ClientConnections)
		assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_DIFFERS, report.Comparison.Result)
		assert.Equal(t, int64(208896), report.Comparison.DatabasesDropped[0].GetSizeBytes())
		assert.Equal(t, int32(1), report.Comparison.IndexesDiffer.Total)
		assert.Equal(t, "customer_1_at_-1", report.Comparison.IndexesDiffer.Items[0].Index)
		assert.Equal(t, []string{"unique"}, report.Comparison.IndexesDiffer.Items[0].Fields)
		assert.Equal(t, "users_not_recorded", report.Comparison.NotCompared[0].Code)
		assert.Equal(t, "the users in the backup are not recorded; a restore replaces the cluster's users with them",
			report.Comparison.NotCompared[0].Text)
	})

	t.Run("says nothing of the write block from the oldest version on that has one", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		reading := read(t)
		reading.Backup.FCV, reading.Inventory.FCV = "6.0", "6.0"
		assert.Empty(t, codesOf(compare(t, run, reading)))
	})

	t.Run("a write in the second the backup restores to may be newer", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		reading := read(t)
		reading.Inventory.LastWrite = reading.Backup.LastWrite
		assert.Empty(t, codesOf(compare(t, run, reading)))
	})

	for name, tc := range map[string]struct {
		change func(reading *restoreReading)
		want   []string
		text   string
	}{
		"another feature compatibility version": {
			change: func(reading *restoreReading) { reading.Backup.FCV = "7.0" }, want: []string{"!fcv_differs"},
			text: "the backup was taken at feature compatibility version 7.0, and the cluster is at 8.0; PMM restores only to the same one",
		},
		"a cluster that cannot block writes": {
			change: func(reading *restoreReading) { reading.Backup.FCV, reading.Inventory.FCV = "5.0", "5.0" }, want: []string{"write_block_unavailable"},
			text: "PMM cannot block the writes of applications during the restore: that needs feature compatibility version 6.0, and the cluster is " +
				"at 5.0. Stop every application before you go on, as whatever they write meanwhile can stay in the cluster",
		},
		"users that may not block writes": {
			change: func(reading *restoreReading) { reading.CanBlockWrites = new(false) }, want: []string{"write_block_unavailable"},
			text: "PMM cannot block the writes of applications during the restore: the user it logs in as has no right to do that on this cluster. " +
				"Stop every application before you go on, as whatever they write meanwhile can stay in the cluster",
		},
		"a write block that could not be read": {
			change: func(reading *restoreReading) { reading.CanBlockWrites = nil }, want: []string{"write_block_unknown"},
			text: "PMM could not find out whether it can block the writes of applications during the restore: that needs feature compatibility " +
				"version 6.0 and a right of the user it logs in as. If it cannot, the restore goes on without a block. Stop every application before " +
				"you go on, as whatever they write meanwhile can stay in the cluster",
		},
		"a cluster that does not enforce authentication": {
			change: func(reading *restoreReading) { reading.PartialBlock = true }, want: []string{"write_block_partial"},
			text: "the cluster does not enforce authentication, so PMM blocks the writes of clients that did not log in, but a client that " +
				"logs in may still write. Stop every application before you go on, as whatever they write meanwhile can stay in the cluster",
		},
		"a cluster of which it is not known whether it enforces authentication": {
			change: func(reading *restoreReading) { reading.AuthUnread = true }, want: []string{"write_block_unknown"},
			text: "PMM blocks the writes of applications during the restore, but could not find out whether that holds every client back: on a " +
				"cluster that does not enforce authentication, a client that logs in may still write. Stop every application before you go on, as " +
				"whatever they write meanwhile can stay in the cluster",
		},
		"users that may not block writes where authentication is not enforced": {
			change: func(reading *restoreReading) { reading.CanBlockWrites, reading.PartialBlock = new(false), true },
			want:   []string{"write_block_unavailable"},
			text: "PMM cannot block the writes of applications during the restore: the user it logs in as has no right to do that on this cluster. " +
				"Stop every application before you go on, as whatever they write meanwhile can stay in the cluster",
		},
		"another major version": {
			change: func(reading *restoreReading) { reading.Inventory.MongodbVersion = "8.2.1" }, want: []string{"mongodb_major_differs"},
			text: "the backup was taken from MongoDB 8.0, and the cluster runs 8.2; a restore to the same major version is safer",
		},
		"another major version and an unknown feature compatibility version": {
			change: func(reading *restoreReading) {
				reading.Inventory.MongodbVersion, reading.Backup.FCV = "8.2.1", ""
			},
			want: []string{"!mongodb_major_differs", "versions_unknown"},
			text: "the backup was taken from MongoDB 8.0, and the cluster runs 8.2, and PMM does not know whether both are at the same feature " +
				"compatibility version, to which alone it restores",
		},
		"a feature compatibility version that is changing": {
			change: func(reading *restoreReading) { reading.Inventory.FCVTarget = new("8.0") }, want: []string{"!fcv_changing"},
			text: "the cluster's feature compatibility version is changing to 8.0; wait for the change to end, or repeat it if it stopped halfway, " +
				"then check again",
		},
		"a cluster that changed while it was read": {
			change: func(reading *restoreReading) { reading.Inventory.ChangedDuringRead = 1 }, want: []string{"cluster_changed_during_read"},
			text: "collections were created, dropped or renamed while PMM read the cluster, so the comparison may miss some; check again",
		},
		"a last write from before the backup's end": {
			change: func(reading *restoreReading) { reading.Inventory.LastWrite = new(int64(1796824054)) }, want: []string{"restores_nothing_newer"},
			text: "the cluster was last written to before the time the backup restores to",
		},
		"versions PBM does not say": {
			change: func(reading *restoreReading) { reading.Backup.FCV, reading.Backup.MongodbVersion = "", "" }, want: []string{"versions_unknown"},
			text: "PMM could not compare the feature compatibility versions and the MongoDB versions of the backup and the cluster; PMM restores " +
				"only to the same feature compatibility version",
		},
		"another replica set": {
			change: func(reading *restoreReading) { reading.Backup.ReplicaSets = []string{"rs1"} }, want: []string{"!replica_set_missing"},
			text: "the backup has no data of replica set rs0, so a restore would change nothing",
		},
		"members that are down": {
			change: func(reading *restoreReading) {
				reading.Inventory.Members[0].State, reading.Inventory.Members[1].Healthy = "RECOVERING", false
			},
			want: []string{"!member_down"},
			text: "node-a:27018 is RECOVERING, node-b:27018 does not answer; a restore needs every data-bearing member as PRIMARY or SECONDARY. " +
				"Repair the member, then check again",
		},
		"a backup that may be selective": {
			change: func(reading *restoreReading) { reading.Backup.Selective = nil }, want: []string{"selective_unknown"},
			text: "PBM does not say whether the backup holds all databases or only some",
		},
		"clients that could not be read": {
			change: func(reading *restoreReading) { reading.Inventory.Clients = nil }, want: []string{"clients_unknown"},
			text: "PMM could not read which clients are connected to the primary; stop the applications before a restore, as it drops what they " +
				"use and does not keep what they write meanwhile",
		},
		"a cut inventory": {
			change: func(reading *restoreReading) { reading.Inventory.Truncated = true }, want: []string{"truncated"},
			text: "only the names of namespaces could be compared, not their options and indexes",
		},
	} {
		t.Run("finds "+name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, nil)
			reading := read(t)
			tc.change(&reading)
			report := compare(t, run, reading)
			assert.Equal(t, tc.want, codesOf(report))
			assert.Equal(t, tc.text, report.Findings[0].Text)
			assert.Equal(t, !strings.HasPrefix(tc.want[0], "!"), report.Restorable)
		})
	}

	t.Run("lists what blocks before what warns, and compares nothing without a reading of the cluster", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		reading := restoreReading{}
		reading.add(true, restoreFindingNoPrimary, "no primary")
		report := compare(t, run, reading)
		assert.Equal(t, []string{"!no_primary", "storage_unchecked", "no_manifest", "renames_unknown", "restore_may_stop_unknown"}, codesOf(report))
		assert.Nil(t, report.Comparison)
		assert.False(t, report.Restorable)
	})

	t.Run("a reading that is not whole never allows a restore", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		report := compare(t, run, restoreReading{Inventory: testInventory(t), CanBlockWrites: new(true)})
		assert.Equal(t, []string{"!reading_incomplete"}, codesOf(report))
		assert.Equal(t, "PMM could not read all that a restore depends on; check again", report.Findings[0].Text)
		assert.False(t, report.Restorable)
	})

	for code, text := range map[string]string{
		"ddl_during_backup": "collections or indexes were changed while the backup ran, so the backup may not restore correctly; prefer another backup",
		"ddl_unknown": "PMM could not tell whether collections or indexes were changed while the backup ran; if they were, the backup may " +
			"not restore correctly",
	} {
		t.Run("a backup with the warning "+code, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, nil)
			_, err := run.db.Exec("UPDATE om_backups SET warnings = $1", encodeJSON([]string{code}))
			require.NoError(t, err)
			report := compare(t, run, read(t))
			assert.True(t, report.Restorable)
			assert.Equal(t, []string{code}, codesOf(report))
			assert.Equal(t, text, report.Findings[0].Text)
			assert.Equal(t, code, report.Comparison.NotCompared[0].Code)
			assert.True(t, report.Comparison.NotCompared[0].Unknown)
			assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE, report.Comparison.Result)
		})
	}

	for name, tc := range map[string]struct {
		change     func(*models.OmBackupManifest)
		code, text string
	}{
		"collections renamed while the backup ran": {
			change: func(manifest *models.OmBackupManifest) { manifest.NamespacesAtRisk = []byte(`["shop.a", "shop.b"]`) },
			code:   "namespaces_at_risk",
			text:   "collections were renamed while the backup ran, so it may lack data of shop.a, shop.b; prefer another backup, or take a new one",
		},
		"collections that can stop the restore": {
			change: func(manifest *models.OmBackupManifest) { manifest.RestoreMayStop = []byte(`["shop.a"]`) },
			code:   "restore_may_stop",
			text: "collections were renamed or dropped while the backup ran (shop.a), so the restore can fail after the current data is deleted; " +
				"choose another backup",
		},
		"documents that expire": {
			change: func(manifest *models.OmBackupManifest) {
				manifest.Manifest = []byte(strings.NewReplacer(`"bucket_max_span_seconds": 3600}`, `"bucket_max_span_seconds": 3600}, "expire_after_seconds": 0`,
					`{"name": "loc",`, `{"name": "loc", "expire_after_seconds": 60,`).Replace(comparedNamespaces))
			},
			code: "documents_expire",
			text: "documents in shop.metrics, zażółć.a.b.c expire; MongoDB deletes the ones that expired since the backup, usually within about a " +
				"minute after writes are allowed again, or already during the restore where they are not blocked; to keep them, turn off " +
				"MongoDB's TTL monitor before the restore",
		},
		"renames that are not known": {
			change: func(manifest *models.OmBackupManifest) { manifest.NamespacesAtRisk = nil },
			code:   "renames_unknown",
			text: "PMM could not tell whether collections were renamed while the backup ran; if they were, the backup may lack data " +
				"of them",
		},
		"what can stop the restore is not known": {
			change: func(manifest *models.OmBackupManifest) { manifest.RestoreMayStop = nil },
			code:   "restore_may_stop_unknown",
			text: "PMM could not tell whether a collection that was renamed or dropped while the backup ran can stop the restore; if one can, " +
				"the restore fails after the current data is deleted",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, tc.change)
			report := compare(t, run, read(t))
			assert.True(t, report.Restorable)
			require.Equal(t, []string{tc.code}, codesOf(report))
			assert.Equal(t, tc.text, report.Findings[0].Text)
		})
	}

	for name, tc := range map[string]struct {
		change func(*models.OmBackupManifest)
		codes  []string
		text   string
	}{
		"collections or indexes changed after the backup": {
			change: func(manifest *models.OmBackupManifest) { manifest.StructureChangesAfter = new(int32(1)) },
			codes:  []string{"structure_changes_after"},
			text: "collections or indexes may have been changed right after the backup, so PMM's record of the backup may show them as they were " +
				"later; a restore brings back what the backup holds",
		},
		"changes of collections that are not known": {
			change: func(manifest *models.OmBackupManifest) { manifest.StructureChangesAfter = nil },
			codes:  []string{"structure_changes_unknown"},
			text: "PMM could not tell whether collections or indexes were changed right after the backup; if they were, its record of the " +
				"backup may show them as they were later",
		},
		"users changed after the backup": {
			change: func(manifest *models.OmBackupManifest) { manifest.AccountChangesAfter = new(int32(3)) },
			codes:  []string{"account_changes_after"},
			text: "users or roles may have been changed right after the backup, so PMM's record of the backup may show them as they were later; a " +
				"restore brings back what the backup holds",
		},
		"changes of users that are not known": {
			change: func(manifest *models.OmBackupManifest) { manifest.AccountChangesAfter = nil },
			codes:  []string{"account_changes_unknown"},
			text: "PMM could not tell whether users or roles were changed right after the backup; if they were, its record of the backup " +
				"may show them as they were later",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, tc.change)
			report := compare(t, run, read(t))
			assert.True(t, report.Restorable)
			assert.Equal(t, tc.codes, codesOf(report))
			assert.Equal(t, tc.text, report.Findings[0].Text)
			assert.Equal(t, tc.codes[0], report.Comparison.NotCompared[0].Code)
			assert.True(t, report.Comparison.NotCompared[0].Unknown)
			assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE, report.Comparison.Result)
		})
	}

	t.Run("users that were not recorded have no changes to tell", func(t *testing.T) {
		contents, err := manifestContents(&models.OmBackupManifest{Manifest: []byte(`[]`), StructureChangesAfter: new(int32(0))}, nil, nil)
		require.NoError(t, err)
		assert.Empty(t, contents.ChangesAfter)
	})

	for name, tc := range map[string]struct {
		selective *bool
		want      omv1.RestoreComparisonResult
		codes     []string
		text      string
	}{
		"a record made from the unchanged cluster is the backup's": {
			new(false),
			omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED,
			[]string{"names_from_cluster", "account_details"},
			"the names are those the cluster had at the backup's last write; PMM did not read them from the backup's files, so it cannot tell " +
				"whether the backup lacks any of them",
		},
		"a record made from the cluster of a backup that may be selective is not": {
			nil,
			omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE,
			[]string{"backup_not_read", "account_details"},
			"PMM recorded the names from the cluster after the backup, not from the backup's files, and cannot tell that they are those the " +
				"backup holds",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, func(manifest *models.OmBackupManifest) { manifest.NamespacesSource = models.OmBackupNamespacesLive })
			reading := read(t)
			reading.Backup.Selective = tc.selective
			report := compare(t, run, reading)
			assert.Equal(t, tc.want, report.Comparison.Result)
			codes := make([]string, 0, len(report.Comparison.NotCompared))
			for _, open := range report.Comparison.NotCompared {
				codes = append(codes, open.Code)
			}
			assert.Equal(t, tc.codes, codes)
			assert.Equal(t, tc.text, report.Comparison.NotCompared[0].Text)
			assert.Equal(t, tc.selective == nil, report.Comparison.NotCompared[0].Unknown)
		})
	}

	t.Run("a cluster with a view and a validator matches as far as PMM compares, and names them", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		var namespaces []backupNamespace
		run.recordTestManifest(t, func(manifest *models.OmBackupManifest) {
			require.NoError(t, json.Unmarshal(manifest.Manifest, &namespaces))
			orders(t, namespaces).Options.HasValidator = true
			manifest.Manifest = encodeJSON(namespaces)
		})
		reading := read(t)
		orders(t, reading.Inventory.Namespaces).Options.HasValidator = true
		report := compare(t, run, reading)
		assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED, report.Comparison.Result)
		require.Len(t, report.Comparison.NotCompared, 2)
		assert.False(t, report.Comparison.NotCompared[0].Unknown)
		assert.Equal(t, "validators", report.Comparison.NotCompared[0].Code)
		assert.Equal(t, "shop.orders", report.Comparison.NotCompared[0].Items.Items[0].Name)
	})

	t.Run("says that the list of clients is cut", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		reading := read(t)
		reading.Inventory.Clients = []inventoryClient{{Application: "orders-api", Connections: 3}}
		reading.Inventory.ClientConnections, reading.Inventory.ClientsTruncated = 9, true
		report := compare(t, run, reading)
		assert.True(t, report.ClientsTruncated)
		assert.Equal(t, "clients hold 9 connections to the primary: 'orders-api' (3), of a list that is not complete; stop the applications "+
			"before a restore, as it drops what they use and does not keep what they write meanwhile", report.Findings[0].Text)
	})

	t.Run("a backup without a manifest", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		report := compare(t, run, read(t))
		assert.Equal(t, []string{"no_manifest", "renames_unknown", "restore_may_stop_unknown"}, codesOf(report))
		assert.Equal(t, "PMM has no record of what the backup holds, so it cannot tell what a restore brings back", report.Findings[0].Text)
		assert.Len(t, report.Comparison.DatabasesDropped, 2)
		assert.Equal(t, "backup_contents_unknown", report.Comparison.NotCompared[0].Code)
	})

	for name, tc := range map[string]struct {
		source  models.OmBackupNamespacesSource
		during  string
		kept    bool
		extra   int32
		result  omv1.RestoreComparisonResult
		unknown bool
	}{
		"a collection created while the backup ran is not one a restore drops for good": {
			source: models.OmBackupNamespacesArchive, during: `{"created":["shop.new"],"removed":[],"unsettled":[]}`,
			result: omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE,
		},
		"a manifest that does not tell what came and went says so beside a difference": {
			source: models.OmBackupNamespacesArchive, extra: 1, unknown: true,
			result: omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_DIFFERS,
		},
		"a manifest that does not tell what came and went proves no match": {
			source: models.OmBackupNamespacesArchive, kept: true, unknown: true,
			result: omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_INCOMPLETE,
		},
		"the cluster's own names are complete already": {
			source: models.OmBackupNamespacesLive, during: `{"created":["shop.new"],"removed":[],"unsettled":[]}`, extra: 1,
			result: omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_DIFFERS,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			run.applyTestStorage(t)
			run.recordTestManifest(t, func(manifest *models.OmBackupManifest) {
				manifest.NamespacesSource = tc.source
				manifest.ChangedDuring = nil
				if tc.during != "" {
					manifest.ChangedDuring = []byte(tc.during)
				}
			})
			reading := read(t)
			if !tc.kept {
				reading.Inventory.Namespaces = append(reading.Inventory.Namespaces, backupNamespace{Namespace: "shop.new"})
				reading.Inventory.NamespaceCount++
			}
			report := compare(t, run, reading)
			assert.Equal(t, tc.extra, report.Comparison.NamespacesExtra.GetTotal())
			assert.Equal(t, tc.result, report.Comparison.Result)
			i := slices.IndexFunc(report.Comparison.NotCompared, func(n *omv1.RestoreNotCompared) bool { return n.Code == "namespaces_during_unknown" })
			require.Equal(t, tc.unknown, i >= 0)
			if tc.unknown {
				assert.True(t, report.Comparison.NotCompared[i].Unknown)
				assert.Equal(t, "PMM does not know which namespaces were created or removed while the backup ran; a restore brings back one "+
					"created then, so an extra one of the cluster may not be lost, and does not leave one removed then",
					report.Comparison.NotCompared[i].Text)
			}
		})
	}

	t.Run("a manifest that holds null is none", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, func(manifest *models.OmBackupManifest) {
			manifest.Manifest, manifest.NamespaceCount = []byte(`null`), 0
		})
		assert.Equal(t, []string{"no_manifest"}, codesOf(compare(t, run, read(t))))
	})

	t.Run("a backup of which PBM lists the names", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		described := describedBackup()
		described.Namespaces = []backupNamespace{{Namespace: "shop.gone"}}
		reading := restoreReading{Inventory: testInventory(t), CanBlockWrites: new(true)}
		reading.addDescribed(described, testBackupName)
		report := compare(t, run, reading)
		assert.Equal(t, []string{"no_manifest", "renames_unknown", "restore_may_stop_unknown", "truncated"}, codesOf(report))
		assert.Equal(t, "shop.gone", report.Comparison.NamespacesMissing.Items[0].Name)
		assert.Equal(t, int32(3), report.Comparison.NamespacesExtra.Total)
	})

	t.Run("a backup that lacks namespaces, and a manifest that lists too few", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, func(manifest *models.OmBackupManifest) { manifest.NamespaceCount, manifest.Truncated = 9, true })
		_, err := run.db.Exec(`UPDATE om_backups SET warnings = '["namespaces_missing"]'`)
		require.NoError(t, err)
		report := compare(t, run, read(t))
		assert.Equal(t, []string{"namespaces_missing", "truncated"}, codesOf(report))
		assert.Equal(t, "backup_namespaces_cut", report.Comparison.NotCompared[0].Code)
	})

	t.Run("a backup whose record is gone", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		_, err := run.db.Exec("DELETE FROM om_backups")
		require.NoError(t, err)
		assert.Equal(t, []string{"no_manifest", "renames_unknown", "restore_may_stop_unknown"}, codesOf(compare(t, run, read(t))))
	})

	differs := "PBM on the cluster uses another storage than PMM applied, so a restore could read another backup; apply the backup settings " +
		"again, then check again"
	cannotTell := ", so it cannot tell whether that is the one PMM applied; a restore reads the backup from the storage PBM uses"
	readAt := func(run backupRun, at time.Time) {
		run.reader.facts[run.clusterID][factPbmClusterReadAt] = at.UTC().Format(time.RFC3339Nano)
	}
	for name, tc := range map[string]struct {
		change func(run backupRun, reduced map[string]any)
		want   string
		text   string
	}{
		"another bucket": {
			change: func(_ backupRun, reduced map[string]any) { storageFields(reduced)["bucket"] = "elsewhere" }, want: "!storage_differs", text: differs,
		},
		"another path": {
			change: func(_ backupRun, reduced map[string]any) { storageFields(reduced)["prefix"] = "elsewhere" }, want: "!storage_differs", text: differs,
		},
		"another kind of storage": {
			change: func(_ backupRun, reduced map[string]any) {
				reduced["storage"] = map[string]any{"type": "filesystem", "fields": map[string]any{"path": "/backups"}}
			},
			want: "!storage_differs", text: differs,
		},
		"a reading older than the settings": {
			change: func(run backupRun, _ map[string]any) { readAt(run, time.Now().Add(-2*time.Minute)) }, want: "storage_unchecked",
			text: "PMM has not read which storage PBM uses since it applied the backup settings" + cannotTell,
		},
		"a reading of long ago": {
			change: func(run backupRun, _ map[string]any) {
				run.applyTestStorageAt(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
				readAt(run, time.Date(2026, 12, 2, 7, 9, 29, 0, time.UTC))
			},
			want: "storage_unchecked", text: "PMM last read which storage PBM uses at 2026-12-02 07:09 UTC" + cannotTell,
		},
		"no reading of PBM's settings": {
			change: func(run backupRun, _ map[string]any) { delete(run.reader.facts[run.clusterID], factPbmClusterConfig) },
			want:   "storage_unchecked", text: "PMM's last scan could not read which storage PBM uses" + cannotTell,
		},
	} {
		t.Run("finds "+name, func(t *testing.T) {
			t.Parallel()
			run := newRestoreCheck(t)
			reduced := run.applyTestStorage(t)
			run.recordTestManifest(t, nil)
			tc.change(run, reduced)
			readAt, known := factTime(run.reader.facts[run.clusterID], factPbmClusterReadAt)
			require.True(t, known)
			report := compare(t, run, read(t))
			assert.Equal(t, []string{tc.want}, codesOf(report))
			assert.Equal(t, tc.text, report.Findings[0].Text)
			assert.WithinDuration(t, readAt, report.StorageReadAt.AsTime(), time.Millisecond)
		})
	}

	t.Run("a change of PBM's settings beside the storage does not count", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		reduced := run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		reduced["backup.compression"] = "gzip"
		assert.Empty(t, codesOf(compare(t, run, read(t))))
	})

	t.Run("fails when the cluster's facts cannot be read", func(t *testing.T) {
		t.Parallel()
		run := newRestoreCheck(t)
		run.reader.errs = map[string]error{run.clusterID: errors.New("no answer")}
		_, _, err := run.executor.runRestoreCompareStep(t.Context(), pbmParamsOf(run.op), pbmStepRef{})
		require.EqualError(t, err, "restore.check "+run.op.ID+": failed to read the cluster's backup facts: no answer")
	})
}

// storageFields returns the settings of a reduced configuration's storage.
func storageFields(reduced map[string]any) map[string]any {
	storage, _ := reduced["storage"].(map[string]any)
	fields, _ := storage["fields"].(map[string]any)
	return fields
}

func TestSameStorageCountsAnEndpointOnlyPbmHas(t *testing.T) {
	applied := models.AcceptedBackupConfig{Document: map[string]any{"storage": s3Location("backups", "path")}}
	reduced := pbmRendered{Document: applied.Document}.reduced()
	same, err := sameStorage(applied, reduced)
	require.NoError(t, err)
	assert.True(t, same)
	storageFields(reduced)["region"] = "us-east-1"
	same, err = sameStorage(applied, reduced)
	require.NoError(t, err)
	assert.True(t, same, "PBM fills in the region")
	storageFields(reduced)["endpointUrl"] = "http://elsewhere:9000"
	same, err = sameStorage(applied, reduced)
	require.NoError(t, err)
	assert.False(t, same)
}

func TestSameStorageOfAConfigurationAppliedWithKeys(t *testing.T) {
	keys := map[string]string{"storage.s3.credentials.access-key-id": "id", "storage.s3.credentials.secret-access-key": "id"}
	applied := models.AcceptedBackupConfig{Document: map[string]any{"storage": s3Location("backups", "path")}, SecretIDs: keys}
	for name, tc := range map[string]struct {
		set  []string
		want bool
	}{
		"PBM holds the keys":     {set: slices.Collect(maps.Keys(keys)), want: true},
		"PBM holds one of them":  {set: []string{"storage.s3.credentials.access-key-id"}},
		"PBM holds none of them": {},
	} {
		same, err := sameStorage(applied, pbmRendered{Document: applied.Document, SetSecrets: tc.set}.reduced())
		require.NoError(t, err)
		assert.Equal(t, tc.want, same, name)
	}
}

func TestRestoreDifferencesAreCutButCounted(t *testing.T) {
	assert.Nil(t, restoreNames(nil))
	names := make([]string, restoreListedDifferences+5)
	for i := range names {
		names[i] = "db.c" + strconv.Itoa(i)
	}
	cut := restoreNames(names)
	assert.Len(t, cut.Items, 1000)
	assert.Equal(t, int32(1005), cut.Total)
}

func TestEveryCodeNotComparedHasAText(t *testing.T) {
	for _, code := range []string{
		compareBackupUnknown, compareBackupNotRead, compareBackupNamesCut, compareClusterNamesCut, compareDatabasesCut, compareOptionsAndIndexes,
		compareSomeOptions, compareCollations, comparePartialFilters, compareValidators, compareViews, compareUsersNotRecorded,
		compareRolesNotRecorded, compareClusterUsersCut, compareClusterRolesCut, compareDDLDuringBackup, compareDDLUnknown,
		compareClusterChanged, compareOtherOptions, compareOtherNotRecorded, compareKeyOrder,
		compareStructureChanged, compareStructureUnknown, compareAccountsChanged, compareAccountsUnknown, compareAccountDetails,
		compareNamesFromCluster, compareUnsettled, compareDuringUnknown,
	} {
		assert.NotEmpty(t, restoreNotComparedTexts[code], code)
	}
}

func TestRestoreCheckDriven(t *testing.T) {
	t.Parallel()
	ok := func(result *pbmHostStepResult) extensionsPbmHostStepObservation {
		return extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: result}
	}
	// start puts a check at its beginning and returns what ticks it until it has the status.
	start := func(t *testing.T, script map[string][]extensionsPbmHostStepObservation, checks CheckProvider) (backupRun, *scriptedHostSteps, func(models.OmOperationStatus) *omv1.Operation) {
		t.Helper()
		run := newRestoreCheck(t)
		run.applyTestStorage(t)
		run.recordTestManifest(t, nil)
		_, err := run.db.Exec("UPDATE om_operations SET status = 'checking', params = $1 WHERE id = $2", run.op.Params, run.op.ID)
		require.NoError(t, err)
		hosts := &scriptedHostSteps{kinds: map[string]string{}, script: script}
		run.executor.backup = hosts
		registry := NewOperationRegistry()
		require.NoError(t, registry.Register(RestoreCheckKind()))
		runner := NewRunner(run.db, run.executor.l, registry, checks, pbmExecutorOf{run.executor}, &fakeScanRequester{}, nil)
		svc := &Service{db: run.db, operationRegistry: registry, l: run.executor.l}
		return run, hosts, func(want models.OmOperationStatus) *omv1.Operation {
			for range 40 {
				runner.Tick(t.Context())
				resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
				require.NoError(t, err)
				require.NotEqual(t, string(models.OmOperationFailed), resp.Operation.Status, "a failed check ends in the same tick")
				if resp.Operation.Status == string(want) {
					return resp.Operation
				}
				_, err = run.db.Exec("UPDATE om_operation_steps SET result = result - 'read_at' WHERE operation_id = $1", run.op.ID)
				require.NoError(t, err)
			}
			require.Fail(t, "the operation did not become "+string(want))
			return nil
		}
	}
	// endedFree checks that an ended check without a report holds nothing and lets another operation in.
	endedFree := func(t *testing.T, run backupRun) {
		t.Helper()
		assert.Equal(t, 0, heldLocks(t, run.db, run.op.ID))
		var checks int
		require.NoError(t, run.db.QueryRow("SELECT count(*) FROM om_restore_checks").Scan(&checks))
		assert.Zero(t, checks)
		require.NoError(t, run.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refusePbmWork(tx, run.clusterID) }))
	}

	t.Run("reads PBM, the backup and the cluster, and reports", func(t *testing.T) {
		t.Parallel()
		run, hosts, drive := start(t, map[string][]extensionsPbmHostStepObservation{
			pbmHostStepStatus:         {ok(listing(testBackupName))},
			pbmHostStepDescribeBackup: {ok(describedBackup())},
			pbmHostStepInventory:      {ok(inventoryResult(testInventory(t)))},
			pbmHostStepWriteBlock:     {ok(writesAre(1, 1, true))},
		}, fakeCheckProvider{})
		done := drive(models.OmOperationSucceeded)
		assert.Nil(t, done.FailureReason)
		assert.Equal(t, []string{pbmHostStepInventory, pbmHostStepWriteBlock, pbmHostStepStatus, pbmHostStepDescribeBackup}, hosts.sent)
		assert.Equal(t, 0, heldLocks(t, run.db, run.op.ID))
		check := &models.OmRestoreCheck{}
		require.NoError(t, run.db.FindByPrimaryKeyTo(check, run.op.ID))
		report := &omv1.GetRestoreCheckResponse{}
		require.NoError(t, protojson.Unmarshal(check.Report, report))
		assert.True(t, report.Restorable)
		assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED, report.Comparison.Result)
		var results string
		require.NoError(t, run.db.QueryRow("SELECT string_agg(result::text, '') FROM om_operation_steps WHERE operation_id = $1", run.op.ID).Scan(&results))
		assert.NotContains(t, results, "shop", "the steps, which viewers read, name nothing of the cluster")
	})

	t.Run("a check that fails while running ends by itself and holds nothing", func(t *testing.T) {
		t.Parallel()
		unread := extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: new("inventory_unreadable")}
		run, _, drive := start(t, map[string][]extensionsPbmHostStepObservation{
			pbmHostStepStatus:         {ok(listing(testBackupName))},
			pbmHostStepDescribeBackup: {ok(describedBackup())},
			pbmHostStepInventory:      slices.Repeat([]extensionsPbmHostStepObservation{unread}, backupMaxFailedReads),
		}, fakeCheckProvider{})
		ended := drive(models.OmOperationAbandoned)
		assert.Equal(t, "inventory_unreadable", ended.GetFailureReason())
		assert.Equal(t, "PMM could not reach the primary, log in to it or read all of it; check that the primary answers, then try again",
			ended.GetErrorDetail())
		endedFree(t, run)
		assert.True(t, operationFailedResolved(t, run.db, run.clusterID))
	})

	t.Run("a check that runs out of time ends by itself and holds nothing", func(t *testing.T) {
		t.Parallel()
		run, _, drive := start(t, map[string][]extensionsPbmHostStepObservation{
			pbmHostStepStatus: slices.Repeat([]extensionsPbmHostStepObservation{{Status: hostStepObserveInFlight}}, 40),
		}, fakeCheckProvider{})
		_, err := run.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", run.op.ID)
		require.NoError(t, err)
		ended := drive(models.OmOperationAbandoned)
		assert.Equal(t, "operation_timed_out", ended.GetFailureReason())
		endedFree(t, run)
	})

	t.Run("a check without a primary reports it and asks PBM nothing", func(t *testing.T) {
		t.Parallel()
		run, hosts, drive := start(t, map[string][]extensionsPbmHostStepObservation{
			pbmHostStepInventory: {
				{Status: hostStepObserveFailed, Reason: new("no_primary")}, {Status: hostStepObserveFailed, Reason: new("no_primary")},
			},
		}, fakeCheckProvider{})
		drive(models.OmOperationSucceeded)
		assert.Equal(t, []string{pbmHostStepInventory, pbmHostStepInventory}, hosts.sent)
		resp, err := (&Service{db: run.db}).GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: run.op.ID})
		require.NoError(t, err)
		assert.False(t, resp.Restorable)
		assert.Equal(t, "no_primary", resp.Findings[0].Code)
	})

	t.Run("a check whose readiness is blocked ends by itself and holds nothing", func(t *testing.T) {
		t.Parallel()
		blocked := fakeCheckProvider{set: CheckSet{Rules: []BlockingRule{func(CheckContext) RuleResult {
			return RuleResult{Blocked: true, Reason: pbmReasonAgentMissing}
		}}}}
		run, hosts, drive := start(t, nil, blocked)
		ended := drive(models.OmOperationAbandoned)
		assert.Equal(t, "pbm_agent_missing", ended.GetFailureReason())
		assert.Equal(t, "a member has no running backup agent installed by PMM", ended.GetErrorDetail())
		assert.Empty(t, hosts.sent)
		endedFree(t, run)
	})
}

func TestRunnerEndsOnlyTheFailuresOfKindsThatAskForIt(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	kept := failedOp(t, db.Querier, clusterID, 1)
	ended := failedOp(t, db.Querier, clusterID, 1)
	_, err := db.Exec("UPDATE om_operations SET kind = 'ending' WHERE id = $1", ended.ID)
	require.NoError(t, err)
	raiseAttention(t, db.Querier, clusterID, AttentionOperationFailed, "")
	reg := runnerRegistry(t)
	require.NoError(t, reg.Register(OperationKind{Kind: "ending", AbandonOnFailure: true}))
	newTestRunner(t, db, reg, fakeCheckProvider{}, fakeExecutorProvider{}).Tick(t.Context())

	require.NoError(t, db.Reload(kept))
	require.NoError(t, db.Reload(ended))
	assert.Equal(t, models.OmOperationFailed, kept.Status)
	assert.Equal(t, models.OmOperationAbandoned, ended.Status)
	assert.False(t, operationFailedResolved(t, db, clusterID), "the other failure still needs attention")
}

func TestManifestContentsCut(t *testing.T) {
	cut := []string{backupWarningNamespacesCut}
	for name, tc := range map[string]struct {
		source   models.OmBackupNamespacesSource
		count    int32
		warnings []string
		cut      bool
	}{
		"the files list all":                         {source: models.OmBackupNamespacesArchive, count: 4},
		"the files list all, the cluster's list not": {source: models.OmBackupNamespacesArchive, count: 4, warnings: cut},
		"the files list too few":                     {source: models.OmBackupNamespacesArchive, count: 5, cut: true},
		"the cluster's list is cut":                  {source: models.OmBackupNamespacesLive, count: 4, warnings: cut, cut: true},
	} {
		contents, err := manifestContents(&models.OmBackupManifest{
			Manifest: []byte(comparedNamespaces), NamespacesSource: tc.source, NamespaceCount: tc.count,
		}, tc.warnings, new(false))
		require.NoError(t, err)
		assert.Equal(t, tc.cut, contents.NamesCut, name)
	}
	_, err := manifestContents(&models.OmBackupManifest{BackupID: "b", Users: []byte(`{}`)}, nil, nil)
	require.EqualError(t, err, "failed to decode the manifest of backup b: json: cannot unmarshal object into Go value of type []string")
}

func TestManifestContentsOfTheLiveCluster(t *testing.T) {
	none, one := new(int32(0)), new(int32(1))
	for name, tc := range map[string]struct {
		source    models.OmBackupNamespacesSource
		structure *int32
		accounts  *int32
		count     int32
		warnings  []string
		selective *bool
		notRead   bool
	}{
		"nothing changed since the backup's last write":        {structure: none, accounts: none, selective: new(false)},
		"accounts changed, which has a code of its own":        {structure: none, accounts: one, selective: new(false)},
		"changes of accounts not known, which has one too":     {structure: none, selective: new(false)},
		"collections or indexes changed":                       {structure: one, accounts: none, selective: new(false), notRead: true},
		"a record without the count":                           {accounts: none, selective: new(false), notRead: true},
		"a change while the backup ran":                        {structure: none, accounts: none, selective: new(false), warnings: []string{backupWarningDDL}, notRead: true},
		"changes while the backup ran not known":               {structure: none, accounts: none, selective: new(false), warnings: []string{backupWarningDDLUnknown}, notRead: true},
		"a selective backup":                                   {structure: none, accounts: none, selective: new(true), notRead: true},
		"a backup that may be selective":                       {structure: none, accounts: none, notRead: true},
		"a list the host step cut":                             {structure: none, accounts: none, selective: new(false), warnings: []string{backupWarningNamespacesCut}, notRead: true},
		"a record that lists fewer than there were":            {structure: none, accounts: none, selective: new(false), count: 9, notRead: true},
		"the backup's files, whatever changed after they were": {source: models.OmBackupNamespacesArchive, structure: one},
	} {
		t.Run(name, func(t *testing.T) {
			manifest := &models.OmBackupManifest{
				Manifest: []byte(comparedNamespaces), Users: []byte(`[]`), NamespaceCount: max(tc.count, 4),
				NamespacesSource:      models.OmBackupNamespacesLive,
				StructureChangesAfter: tc.structure, AccountChangesAfter: tc.accounts,
			}
			if tc.source != "" {
				manifest.NamespacesSource = tc.source
			}
			contents, err := manifestContents(manifest, tc.warnings, tc.selective)
			require.NoError(t, err)
			assert.Equal(t, tc.notRead, contents.NotRead)
			assert.Equal(t, tc.source == "" && !tc.notRead, contents.FromCluster)
		})
	}
}

func TestRestoreCheckErrors(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newRestoreCheckOn(t, db)
	id := run.op.ID
	_, err := db.Exec(`UPDATE om_restore_checks SET reading = '[]' WHERE operation_id = $1`, id)
	require.NoError(t, err)
	_, _, err = loadRestoreCheck(db.Querier, id)
	require.EqualError(t, err, "failed to decode the reading of restore check "+id+": json: cannot unmarshal array into Go value of type om.restoreReading")
	_, _, err = run.executor.runRestoreCompareStep(t.Context(), pbmParamsOf(run.op), pbmStepRef{})
	require.ErrorContains(t, err, "failed to decode the reading of restore check "+id)
	missing := uuid.NewString()
	_, _, err = loadRestoreCheck(db.Querier, missing)
	require.EqualError(t, err, "failed to read restore check "+missing+": "+reform.ErrNoRows.Error())

	_, err = db.Exec(`UPDATE om_restore_checks SET report = '[]' WHERE operation_id = $1`, id)
	require.NoError(t, err)
	_, err = (&Service{db: db}).GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: id})
	require.Equal(t, codes.Internal, status.Code(err))
	require.ErrorContains(t, err, "failed to decode the restore check: ")

	closed := closedOmDB(t)
	require.EqualError(t, saveRestoreReading(closed.Querier, id, restoreReading{}),
		"failed to store the reading of restore check "+id+": sql: database is closed")
	run.op.Params = encodeJSON(pbmParams{})
	_, _, err = run.executor.runRestoreCompareStep(t.Context(), pbmParams{}, pbmStepRef{})
	require.EqualError(t, err, "restore.check "+id+": no sealed backup")
}

func TestRestoreClientNames(t *testing.T) {
	assert.Empty(t, restoreClientNames(nil))
	assert.Equal(t, "'orders-api' (6), unnamed clients (1)", restoreClientNames([]inventoryClient{
		{Application: "orders-api", Connections: 4}, {User: "admin.app", Connections: 1}, {Application: "orders-api", User: "shop.app", Connections: 2},
	}), "a driver's connections that are not logged in belong to its application")
	assert.Equal(t, "'a b' (1)", restoreClientNames([]inventoryClient{{Application: "a\n b", Connections: 1}}))
	many := make([]inventoryClient, 0, 7)
	for i := range int32(7) {
		many = append(many, inventoryClient{Application: strconv.Itoa(int(i)) + strings.Repeat("x", 80), Connections: 1})
	}
	assert.Contains(t, restoreClientNames(many), " and 2 more")
}

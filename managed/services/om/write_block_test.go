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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// writesAre is the result of a write_block step that found one mode and left another on a cluster that enforces authentication.
func writesAre(before, after int, canSwitch bool) *pbmHostStepResult {
	result := &pbmHostStepResult{WriteBlock: &writeBlockResult{ModeBefore: &before, Mode: &after, CanSwitch: canSwitch, AuthEnforced: json.RawMessage("true")}}
	result.Kind = pbmHostStepWriteBlock
	return result
}

// writesAreWithAuth is writesAre with what the step says of whether the cluster enforces authentication, in JSON.
func writesAreWithAuth(before, after int, canSwitch bool, enforced string) *pbmHostStepResult {
	result := writesAre(before, after, canSwitch)
	result.WriteBlock.AuthEnforced = json.RawMessage(enforced)
	return result
}

func TestWriteBlockResultDecodes(t *testing.T) {
	for sent, want := range map[string][2]bool{
		`{"can_switch": true}`:                         {false, true},
		`{"can_switch": true, "auth_enforced": true}`:  {false, false},
		`{"can_switch": true, "auth_enforced": false}`: {true, false},
		`{"can_switch": true, "auth_enforced": null}`:  {false, true},
	} {
		var result writeBlockResult
		require.NoError(t, json.Unmarshal([]byte(sent), &result))
		assert.Equal(t, want, [2]bool{result.partial(), result.authUnread()}, sent)
	}
}

// blockWrites records PMM's write block on a cluster for a restore, one that failed unless it is recorded otherwise.
func blockWrites(t *testing.T, db *reform.DB, clusterID, operationID string, since time.Time) {
	t.Helper()
	require.NoError(t, db.Insert(&models.OmWriteBlock{ClusterID: clusterID, OperationID: operationID, IntendedAt: since, OnSince: &since}))
	_, err := db.Exec("INSERT INTO om_restores (operation_id, cluster_id, backup_id, backup_name, state, data_dropped, resume_schedules, updated_at) "+
		"VALUES ($1, $2, $1, 'backup', 'failed', TRUE, FALSE, now()) ON CONFLICT DO NOTHING", operationID, clusterID)
	require.NoError(t, err)
}

// attentionUp reports whether an attention on the whole cluster is up.
func attentionUp(t *testing.T, db *reform.DB, clusterID, reason string) bool {
	t.Helper()
	since, err := clusterAttentionSince(db.Querier, clusterID, reason)
	require.NoError(t, err)
	return since != nil
}

func newAllowWrites(t *testing.T) backupRun {
	t.Helper()
	run := newBackupOperation(t, allowWritesKind)
	restore := insertPbmOp(t, run.db, run.pbmCluster, restoreRunKind, models.OmOperationFailed)
	blockWrites(t, run.db, run.clusterID, restore.ID, time.Now().UTC().Add(-time.Hour))
	require.NoError(t, raiseOnCluster(run.db.Querier, run.clusterID, AttentionWritesBlocked, time.Now()))
	return run
}

func TestAllowWritesStep(t *testing.T) {
	t.Parallel()
	off := extensionsPbmHostStepParams{Action: "off"}

	t.Run("lifts the block, forgets it and settles the attention", func(t *testing.T) {
		t.Parallel()
		run := newAllowWrites(t)
		key := run.begin(t, allowWritesStep)
		kind, _ := run.reads(t, allowWritesStep, key, key+"/0", off, writesAre(2, 1, true))
		assert.Equal(t, StepResultOk, kind)
		block, err := findWriteBlock(run.db.Querier, run.clusterID)
		require.NoError(t, err)
		assert.Nil(t, block)
		assert.False(t, attentionUp(t, run.db, run.clusterID, AttentionWritesBlocked))
	})

	t.Run("does nothing once the block is gone", func(t *testing.T) {
		t.Parallel()
		run := newBackupOperation(t, allowWritesKind)
		kind, _ := run.tick(t, allowWritesStep, run.begin(t, allowWritesStep))
		assert.Equal(t, StepResultOk, kind)
	})

	t.Run("logs in as the automation user when the agent's user cannot", func(t *testing.T) {
		t.Parallel()
		run := newAllowWrites(t)
		key := run.begin(t, allowWritesStep)
		run.sends(key+"/0", 1, pbmHostStepWriteBlock, off, accepted("sub-1"))
		run.tick(t, allowWritesStep, key)
		run.ends("sub-1", hostStepObserveFailed, "login_failed", nil)
		kind, ref := run.tick(t, allowWritesStep, key)
		assert.Equal(t, StepResultTimedOut, kind)
		assert.True(t, ref.Automation)

		params := extensionsPbmHostStepParams{OS: "ubuntu", Action: "off", Login: &writeBlockLogin{Username: automationUsername, MongodPort: 27018}}
		run.backup.On("dispatchHostStep", mock.Anything, run.hostStep(key+"/1", 0, pbmHostStepWriteBlock, params, new("automation-pw"))).
			Return(accepted("sub-2"), nil).Once()
		_, ref = run.tick(t, allowWritesStep, key)
		assert.NotContains(t, string(encodeJSON(ref)), "automation-pw")
		run.ends("sub-2", hostStepObserveFailed, writeBlockReasonUnavailable, nil)
		kind, ref = run.tick(t, allowWritesStep, key)
		assert.Equal(t, StepResultFailed, kind)
		assert.Equal(t, "neither the backup agent's user nor PMM's automation user may lift the write block; run "+
			"db.adminCommand({ setUserWriteBlockMode: 1, global: false }) on the primary as a user with the root role",
			run.failure(t, allowWritesStep, ref))
		block, err := findWriteBlock(run.db.Querier, run.clusterID)
		require.NoError(t, err)
		assert.NotNil(t, block)
	})

	t.Run("keeps the automation password out of an error", func(t *testing.T) {
		t.Parallel()
		run := newAllowWrites(t)
		key := run.begin(t, allowWritesStep)
		storeResult(t, run.db, key, encodeJSON(pbmStepRef{Automation: true}))
		run.backup.On("dispatchHostStep", mock.Anything, mock.Anything).Return(nil, errors.New("refused automation-pw")).Once()
		_, _, err := run.executor.Run(t.Context(), run.runPlan(-1, allowWritesStep), key)
		require.EqualError(t, err, "rpc error: code = Unknown desc = refused [redacted]")
	})
}

func TestAllowWrites(t *testing.T) {
	t.Parallel()
	allow := func(t *testing.T, f configureFixture) (string, error) {
		t.Helper()
		resp, err := f.svc.AllowWrites(callerContext(t), &omv1.AllowWritesRequest{ClusterId: f.clusterID})
		return resp.GetOperationId(), err
	}

	t.Run("takes the plan of the failed restore and awaits a confirmation without a lock", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationFailed)
		blockWrites(t, db, f.clusterID, restore.ID, time.Now())
		operationID, err := allow(t, f)
		require.NoError(t, err)
		again, err := allow(t, f)
		require.NoError(t, err)
		assert.Equal(t, operationID, again)

		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.JSONEq(t, string(encodeJSON(pbmParamsOf(restore))), string(op.Params))
		kind := AllowWritesKind()
		assert.Empty(t, kind.LockSet(op))
		assert.True(t, kind.Confirms(models.OmTriggerUser))
		assert.False(t, kind.Confirms(models.OmTriggerPolicy))
	})

	t.Run("refuses without a block of PMM's", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		_, err := allow(t, f)
		assertStatus(t, err, codes.FailedPrecondition, "PMM does not block writes on cluster "+f.clusterID)
		_, err = f.svc.AllowWrites(t.Context(), &omv1.AllowWritesRequest{ClusterId: "nothing"})
		assertStatus(t, err, codes.NotFound, "managed cluster nothing was not found")
	})

	for _, st := range []models.OmOperationStatus{
		models.OmOperationChecking, models.OmOperationAwaitingConfirmation, models.OmOperationRunning,
	} {
		t.Run("refuses while a restore is "+string(st), func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyFixture(t, db)
			failed := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationFailed)
			restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, st)
			blockWrites(t, db, f.clusterID, failed.ID, time.Now())
			_, err := allow(t, f)
			assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with restore.run operation "+restore.ID)
		})
	}

	t.Run("a cluster with PMM's block is neither released nor rid of its backup agent", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationAbandoned)
		blockWrites(t, db, f.clusterID, restore.ID, time.Now())
		text := "PMM's write block is on for cluster " + f.clusterID + " since a restore; allow writes first"
		_, err := f.svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, text)
		_, err = f.svc.UninstallPbm(callerContext(t), &omv1.UninstallPbmRequest{ClusterId: f.clusterID})
		assertStatus(t, err, codes.FailedPrecondition, text)
	})
}

func TestRefuseLateSwitch(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	f, _ := readyFixture(t, db)
	restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationFailed)
	blockWrites(t, db, f.clusterID, restore.ID, time.Now())
	_, err := db.Exec("UPDATE om_write_blocks SET on_since = NULL")
	require.NoError(t, err)
	refused := func(t *testing.T, text string) {
		t.Helper()
		err := db.InTransaction(func(tx *reform.TX) error { return refuseWriteBlocked(tx, f.clusterID) })
		assertStatus(t, err, codes.FailedPrecondition, text)
	}
	waits := "restore " + restore.ID + " was about to block the writes of applications on cluster " + f.clusterID +
		", and the block can still take effect late; PMM waits for that until "
	refused(t, waits+"20 minutes after the restore ends; resume or abandon the failed restore first")

	ended := time.Now().UTC().Truncate(time.Second)
	step := &models.OmOperationStep{
		ID: uuid.NewString(), OperationID: restore.ID, TargetKind: models.OmStepTargetRun, TargetID: restore.ID, Phase: "restore",
		Step: restoreGuardOnStep, Attempt: 1, IdempotencyKey: uuid.NewString(), Status: models.OmStepFailed, FinishedAt: &ended,
	}
	require.NoError(t, db.Insert(step))
	until := ended.Add(20 * time.Minute).Format(time.RFC3339)
	refused(t, waits+until+"; resume or abandon the failed restore first")
	_, err = db.Exec("UPDATE om_operations SET status = 'abandoned' WHERE id = $1", restore.ID)
	require.NoError(t, err)
	refused(t, waits+until)

	step.FinishedAt = new(ended.Add(-21 * time.Minute))
	require.NoError(t, db.Update(step))
	refused(t, "PMM's write block is on for cluster "+f.clusterID+" since a restore; allow writes first")
}

// TestReconcileWriteBlocks runs its cases one after the other, as they share one reading of the clock.
func TestReconcileWriteBlocks(t *testing.T) { //nolint:tparallel
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Microsecond)
	for name, tc := range map[string]struct {
		mode    any
		read    time.Time
		restore models.OmOperationStatus
		// unseen says that PMM meant to switch the block on and never saw it on, ended how long ago the restore's last step
		// ended, and step how it did.
		unseen bool
		ended  time.Duration
		step   models.OmStepStatus
		kept   bool
		raised bool
	}{
		"raises the attention for a block that is on":        {mode: float64(2), read: now, restore: models.OmOperationFailed, kept: true, raised: true},
		"forgets a block a person lifted":                    {mode: float64(1), read: now, restore: models.OmOperationAbandoned},
		"shows a block of PMM's whose mode it cannot read":   {mode: nil, read: now, restore: models.OmOperationFailed, kept: true, raised: true},
		"hides one it never saw on and cannot read":          {mode: nil, read: now, restore: models.OmOperationFailed, unseen: true, kept: true},
		"shows one it finds on that it never saw on":         {mode: float64(2), read: now, restore: models.OmOperationFailed, unseen: true, kept: true, raised: true},
		"keeps one never seen on while a restore runs":       {mode: float64(1), read: now, restore: models.OmOperationRunning, unseen: true, kept: true},
		"keeps one that a late switch can still turn on":     {mode: float64(1), read: now, restore: models.OmOperationFailed, unseen: true, ended: 19 * time.Minute, step: models.OmStepFailed, kept: true},
		"forgets one that no switch can turn on any more":    {mode: float64(1), read: now, restore: models.OmOperationFailed, unseen: true, ended: 21 * time.Minute, step: models.OmStepFailed},
		"keeps one whose restore has an open step":           {mode: float64(1), read: now, restore: models.OmOperationFailed, unseen: true, ended: 21 * time.Minute, step: models.OmStepUnknown, kept: true},
		"keeps one whose restore has no end":                 {mode: float64(1), read: now, restore: models.OmOperationChecking, unseen: true, kept: true},
		"concludes nothing from a read older than the block": {mode: float64(1), read: now.Add(-time.Hour), restore: models.OmOperationFailed, kept: true},
		"leaves the block of a running restore":              {mode: float64(2), read: now, restore: models.OmOperationRunning, kept: true},
		"keeps a running restore's block when it reads none": {mode: float64(1), read: now, restore: models.OmOperationRunning, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			scan := newBackupScan(t)
			restore := insertPbmOp(t, scan.db, scan.pbmCluster, restoreRunKind, tc.restore)
			since := now.Add(-time.Minute)
			blockWrites(t, scan.db, scan.clusterID, restore.ID, since)
			if tc.ended > 0 {
				require.NoError(t, scan.db.Insert(&models.OmOperationStep{
					ID: uuid.NewString(), OperationID: restore.ID, TargetKind: models.OmStepTargetRun, TargetID: restore.ID, Phase: "restore",
					Step: restoreGuardOnStep, Attempt: 1, IdempotencyKey: uuid.NewString(), Status: tc.step, FinishedAt: new(now.Add(-tc.ended)),
				}))
			}
			if tc.unseen {
				_, err := scan.db.Exec("UPDATE om_write_blocks SET on_since = NULL, intended_at = $1", now.Add(-time.Hour))
				require.NoError(t, err)
			}
			scan.read(t, now, nil, map[string]any{
				factPbmClusterWriteBlockMode: tc.mode, factPbmClusterAttemptedAt: tc.read.Format(time.RFC3339Nano),
			})
			block, err := findWriteBlock(scan.db.Querier, scan.clusterID)
			require.NoError(t, err)
			assert.Equal(t, tc.kept, block != nil)
			raised, err := clusterAttentionSince(scan.db.Querier, scan.clusterID, AttentionWritesBlocked)
			require.NoError(t, err)
			require.Equal(t, tc.raised, raised != nil)
			if tc.raised && !tc.unseen {
				assert.Equal(t, since, raised.AsTime())
			}
			if tc.raised && tc.unseen {
				assert.Equal(t, now, raised.AsTime())
				assert.Equal(t, now, *block.OnSince)
			}
		})
	}
}

// TestWritesBlockedElsewhere runs its cases one after the other, as they share one reading of the clock.
func TestWritesBlockedElsewhere(t *testing.T) { //nolint:tparallel
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Microsecond)
	for name, tc := range map[string]struct {
		mode any
		read time.Duration
		// kind and status are of an operation on the cluster that ended at a time, or not at all.
		kind   string
		status models.OmOperationStatus
		ended  time.Duration
		own    bool
		want   bool
	}{
		"nobody's restore":                   {mode: float64(2), want: true},
		"writes that are not blocked":        {mode: float64(1)},
		"a mode that was not read":           {mode: nil},
		"a scan that is stale":               {mode: float64(2), read: -16 * time.Minute},
		"PMM's own block":                    {mode: float64(2), own: true, kind: restoreRunKind, status: models.OmOperationFailed, ended: -time.Hour},
		"a restore that runs":                {mode: float64(2), kind: restoreRunKind, status: models.OmOperationRunning},
		"a restore that failed before":       {mode: float64(2), kind: restoreRunKind, status: models.OmOperationFailed, ended: -2 * time.Minute, want: true},
		"a restore nobody confirmed":         {mode: float64(2), kind: restoreRunKind, status: models.OmOperationAwaitingConfirmation, want: true},
		"a scan from before a restore's end": {mode: float64(2), kind: restoreRunKind, status: models.OmOperationSucceeded, ended: -30 * time.Second},
		"a lift that runs":                   {mode: float64(2), kind: allowWritesKind, status: models.OmOperationRunning},
		"a scan from before a lift's end":    {mode: float64(2), kind: allowWritesKind, status: models.OmOperationSucceeded, ended: -30 * time.Second},
		"a lift that ended before the scan":  {mode: float64(2), kind: allowWritesKind, status: models.OmOperationSucceeded, ended: -2 * time.Minute, want: true},
		"a backup that ended after the scan": {mode: float64(2), kind: backupRunKind, status: models.OmOperationSucceeded, ended: -30 * time.Second, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			scan := newBackupScan(t)
			if tc.kind != "" {
				op := insertPbmOp(t, scan.db, scan.pbmCluster, tc.kind, tc.status)
				if tc.ended != 0 {
					_, err := scan.db.Exec("UPDATE om_operations SET finished_at = $1 WHERE id = $2", now.Add(tc.ended), op.ID)
					require.NoError(t, err)
				}
				if tc.own {
					blockWrites(t, scan.db, scan.clusterID, op.ID, now.Add(-2*time.Hour))
				}
			}
			scan.reader.facts[scan.clusterID] = map[string]any{
				factPbmClusterWriteBlockMode: tc.mode, factPbmClusterAttemptedAt: now.Add(tc.read - time.Minute).Format(time.RFC3339Nano),
			}
			summary, _, err := buildPbmSummary(t.Context(), scan.reader, scan.db.Querier, scan.clusterID, now)
			require.NoError(t, err)
			assert.Equal(t, tc.want, summary.WritesBlockedElsewhere)
		})
	}
}

func TestPartlyRestoredCluster(t *testing.T) {
	t.Parallel()
	repair := func(t *testing.T, f configureFixture, phrase string) (string, error) {
		t.Helper()
		resp, err := f.svc.MarkClusterRepaired(t.Context(), &omv1.MarkClusterRepairedRequest{ClusterId: f.clusterID, ConfirmPhrase: phrase})
		return resp.GetOperationId(), err
	}

	t.Run("takes no backup until an admin marks it as repaired", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		_, err := repair(t, f, "REPAIRED rs0")
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is not partly restored")
		require.NoError(t, raiseOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete, time.Now()))
		_, err = f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "The cluster is only partly restored. Restore a backup, or mark it as repaired")

		restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationFailed)
		_, err = repair(t, f, "REPAIRED rs0")
		assertStatus(t, err, codes.FailedPrecondition,
			"cluster "+f.clusterID+": restore.run operation "+restore.ID+" failed and is still open; end it first")
		_, err = db.Exec("UPDATE om_operations SET status = 'abandoned' WHERE id = $1", restore.ID)
		require.NoError(t, err)
		var name string
		require.NoError(t, db.QueryRow("SELECT name FROM om_clusters WHERE id = $1", f.clusterID).Scan(&name))
		require.NoError(t, db.Insert(&models.OmRestore{
			OperationID: restore.ID, ClusterID: f.clusterID, BackupID: restore.ID, BackupName: testBackupName, State: models.OmRestoreFailed, DataDropped: true,
		}))
		phrase := "REPAIRED " + name + " " + restore.ID[:8]
		_, err = repair(t, f, "REPAIRED "+name)
		assertStatus(t, err, codes.InvalidArgument, "to mark the cluster as repaired, confirm with '"+phrase+"'")
		resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
		require.NoError(t, err)
		assert.Equal(t, phrase, resp.Summaries[0].GetMarkRepairedPhrase(), "the summary gives the phrase to type")
		operationID, err := repair(t, f, phrase)
		require.NoError(t, err)

		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.Equal(t, "cluster.mark_repaired", op.Kind)
		assert.Equal(t, models.OmOperationSucceeded, op.Status)
		assert.Equal(t, "operator", *op.ConfirmedBy)
		assert.False(t, attentionUp(t, db, f.clusterID, AttentionRestoreIncomplete))
		_, err = f.runBackup(t)
		require.NoError(t, err)
	})

	t.Run("says when PMM only cannot rule it out", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		summary := func() *omv1.PbmSummary {
			resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
			require.NoError(t, err)
			return resp.Summaries[0]
		}
		first := time.Now().UTC().Add(-time.Hour)
		uncertain := clusterAttentionDetail{Since: first, Uncertain: true}
		require.NoError(t, raiseOnClusterWith(db.Querier, f.clusterID, AttentionRestoreIncomplete, uncertain))
		assert.True(t, summary().PartlyRestoredUncertain)
		_, err := f.runBackup(t)
		assertStatus(t, err, codes.FailedPrecondition, "The cluster may be only partly restored. Restore a backup, or mark it as repaired")

		require.NoError(t, raiseOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete, time.Now()))
		assert.False(t, summary().PartlyRestoredUncertain)
		assert.Equal(t, first, summary().PartlyRestoredSince.AsTime())
		require.NoError(t, raiseOnClusterWith(db.Querier, f.clusterID, AttentionRestoreIncomplete, uncertain))
		assert.False(t, summary().PartlyRestoredUncertain, "what PMM saw stays certain")
		require.NoError(t, clearOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete))
		assert.False(t, summary().PartlyRestoredUncertain)
	})

	t.Run("shows since when, anew each time", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyFixture(t, db)
		first, second := time.Now().UTC().Add(-2*time.Hour), time.Now().UTC().Add(-time.Hour)
		since := func() *omv1.PbmSummary {
			resp, err := f.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &f.clusterID})
			require.NoError(t, err)
			return resp.Summaries[0]
		}
		assert.Nil(t, since().PartlyRestoredSince)
		require.NoError(t, raiseOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete, first))
		require.NoError(t, raiseOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete, second))
		assert.Equal(t, first, since().PartlyRestoredSince.AsTime(), "a second restore that fails does not make it newer")
		require.NoError(t, clearOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete))
		assert.Nil(t, since().PartlyRestoredSince)
		require.NoError(t, raiseOnCluster(db.Querier, f.clusterID, AttentionRestoreIncomplete, second))
		assert.Equal(t, second, since().PartlyRestoredSince.AsTime())
		assert.Nil(t, since().WritesBlockedSince)
	})

	t.Run("marks the backups others took meanwhile", func(t *testing.T) {
		t.Parallel()
		scan := newBackupScan(t)
		now := time.Now().UTC().Truncate(time.Second)
		require.NoError(t, raiseOnCluster(scan.db.Querier, scan.clusterID, AttentionRestoreIncomplete, now.Add(-time.Hour)))
		before, during := backupNameAt(now.Add(-2*time.Hour)), backupNameAt(now.Add(-30*time.Minute))
		scan.read(t, now, []any{snapshot(before, "done"), snapshot(during, "done")}, nil)
		warnings, err := scan.backup(t, before).WarningCodes()
		require.NoError(t, err)
		assert.Empty(t, warnings)
		warnings, err = scan.backup(t, during).WarningCodes()
		require.NoError(t, err)
		assert.Equal(t, []string{"cluster_partly_restored"}, warnings)

		require.NoError(t, clearOnCluster(scan.db.Querier, scan.clusterID, AttentionRestoreIncomplete))
		after := backupNameAt(now.Add(time.Minute))
		scan.read(t, now.Add(time.Second), []any{snapshot(after, "done")}, nil)
		warnings, err = scan.backup(t, after).WarningCodes()
		require.NoError(t, err)
		assert.Empty(t, warnings)
	})

	t.Run("fails on a database error", func(t *testing.T) {
		q := closedOmDB(t).Querier
		clusterID := uuid.NewString()
		for _, work := range []func() error{
			func() error { return raiseOnCluster(q, clusterID, AttentionWritesBlocked, time.Now()) },
			func() error { return clearOnCluster(q, clusterID, AttentionWritesBlocked) },
		} {
			require.EqualError(t, work(), "failed to read writes_blocked of cluster "+clusterID+": sql: database is closed")
		}
	})
}

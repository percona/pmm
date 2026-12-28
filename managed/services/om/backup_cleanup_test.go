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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const day = 24 * time.Hour

func TestNotKept(t *testing.T) {
	newest := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	done := func(name string, age time.Duration, warnings ...string) ruleBackup {
		at := newest.Add(-age)
		return ruleBackup{
			OmBackup: &models.OmBackup{Name: name, Status: models.OmBackupDone, PbmStatus: "done", StartedAt: &at, FirstSeenAt: at},
			manifest: true, seen: true, warnings: warnings,
		}
	}
	ended := func(name string, age time.Duration, to models.OmBackupStatus, warnings ...string) ruleBackup {
		backup := done(name, age, warnings...)
		backup.Status, backup.PbmStatus = to, "error"
		return backup
	}
	but := func(backup ruleBackup, change func(*ruleBackup)) ruleBackup {
		change(&backup)
		return backup
	}
	pbmError := func(b *ruleBackup) { b.PbmStatus = "error" }
	unread := func(b *ruleBackup) { b.manifest = false }
	unseen := func(b *ruleBackup) { b.seen = false }
	last := func(n int) *models.OmBackupPolicyRule { return &models.OmBackupPolicyRule{KeepLast: &n} }
	days := func(n int) *models.OmBackupPolicyRule { return &models.OmBackupPolicyRule{KeepDays: &n} }

	for name, tc := range map[string]struct {
		rule    *models.OmBackupPolicyRule
		backups []ruleBackup
		// expired are the names of what goes, each with the names it relies on.
		expired []string
	}{
		"the oldest beyond the number go, the oldest first": {
			rule:    last(2),
			backups: []ruleBackup{done("c", 3*day), done("a", day), done("d", 4*day), done("b", 2*day)},
			expired: []string{"d for [a b]", "c for [a b]"},
		},
		"as many as are kept": {rule: last(2), backups: []ruleBackup{done("a", day), done("b", 2*day)}},
		"failed ones do not count and go once there is a newer good one": {
			rule: last(2),
			backups: []ruleBackup{
				ended("a", day, models.OmBackupFailed), done("b", 2*day), ended("c", 3*day, models.OmBackupCancelled), done("d", 4*day), done("e", 5*day),
			},
			expired: []string{"e for [b d]", "c for [b]"},
		},
		"incomplete ones do not count either": {
			rule:    last(1),
			backups: []ruleBackup{done("a", day, backupWarningNamespacesMissing), done("b", 2*day), done("c", 3*day, backupWarningNamespacesMissing)},
			expired: []string{"c for [b]"},
		},
		"only failed ones": {rule: last(1), backups: []ruleBackup{ended("a", day, models.OmBackupFailed), ended("b", 2*day, models.OmBackupFailed)}},
		"one that may still run is left alone": {
			rule:    last(1),
			backups: []ruleBackup{done("a", day), ended("b", 2*day, models.OmBackupFailed, backupWarningStalled)},
		},
		"nor do ones that a delete may have left half": {
			rule:    last(1),
			backups: []ruleBackup{done("a", day, "delete_sent"), done("b", 2*day), but(done("c", 3*day, "delete_sent"), pbmError)},
			expired: []string{"c for [b]"},
		},
		"one that no longer fits the cluster does not stand in for one that does": {
			rule: last(1),
			backups: []ruleBackup{
				but(done("a", day, backupWarningIncompatible), pbmError), done("b", 2*day), but(done("c", 3*day, backupWarningIncompatible), pbmError),
			},
			expired: []string{"c for [b]"},
		},
		"nor does one of a partly restored cluster": {
			rule:    last(1),
			backups: []ruleBackup{done("a", day, backupWarningPartlyRestored), done("b", 2*day), done("c", 3*day)},
			expired: []string{"c for [b]"},
		},
		"nor one of which PMM did not read what it holds, which goes when a good one would": {
			rule:    last(1),
			backups: []ruleBackup{but(done("a", day), unread), done("b", 2*day), but(done("c", 3*day), unread)},
			expired: []string{"c for [b]"},
		},
		"one that lost its files is neither counted nor deleted": {
			rule:    last(1),
			backups: []ruleBackup{but(done("a", day), pbmError), done("b", 2*day), but(done("c", 3*day), pbmError)},
		},
		"running, missing, deleted and unlisted ones are neither counted nor deleted": {
			rule: last(1),
			backups: []ruleBackup{
				ended("a", day, models.OmBackupRunning), ended("b", 2*day, models.OmBackupMissing), ended("c", 3*day, models.OmBackupDeleted),
				but(done("d", 4*day), unseen), done("e", 5*day), but(ended("f", 6*day, models.OmBackupFailed), unseen),
			},
		},
		"the ones older than the days before the newest good one go": {
			rule:    days(2),
			backups: []ruleBackup{ended("x", 0, models.OmBackupFailed), done("a", day), done("b", 3*day), done("c", 3*day+time.Second)},
			expired: []string{"c for [a]"},
		},
		"the newest good one stays whatever its age": {
			rule:    days(2),
			backups: []ruleBackup{ended("a", day, models.OmBackupFailed), done("b", 30*day), done("c", 33*day)},
			expired: []string{"c for [b]"},
		},
		"both a number and days keep a backup": {
			rule:    &models.OmBackupPolicyRule{KeepLast: new(2), KeepDays: new(2)},
			backups: []ruleBackup{done("a", day), done("b", 2*day), done("c", 3*day), done("d", 4*day)},
			expired: []string{"d for [a b]"},
		},
		"one that PMM saw first after the newer ones stays": {
			rule: last(1),
			backups: []ruleBackup{
				done("a", day), but(done("b", 2*day), func(b *ruleBackup) { b.FirstSeenAt = newest }), done("c", 3*day),
			},
			expired: []string{"c for [a]"},
		},
		"without a start time, when PMM first saw it counts": {
			rule: last(1),
			backups: []ruleBackup{
				but(done("a", 2*day), func(b *ruleBackup) { b.StartedAt = nil }), done("b", day),
			},
			expired: []string{"a for [b]"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var names []string
			for _, backup := range notKept(tc.rule, tc.backups, func(b ruleBackup) bool { return b.worth() == backupGood }) {
				names = append(names, fmt.Sprintf("%s for %v", backup.Name, backup.reliesOn))
			}
			assert.Equal(t, tc.expired, names)
		})
	}
}

// newCleanupTest returns a cluster whose rule applies, is not due soon and keeps its newest backup.
func newCleanupTest(t *testing.T) *clockTest {
	t.Helper()
	c := newClockTest(t)
	c.set(t, backupPolicyKey, c.policy.GetPolicyId())
	c.keepLast(t, 1)
	c.facts[factPbmClusterSnapshots] = []any{}
	c.judged(t)
	return c
}

// judged has the first choice of every rule made.
func (c *clockTest) judged(t *testing.T) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET judged_at = $1", models.Now().Add(time.Second))
	require.NoError(t, err)
}

// unconfirmed returns the names of the backups that are marked as waiting for a confirmation, the oldest first.
func (c *clockTest) unconfirmed(t *testing.T) []string {
	t.Helper()
	backups, err := c.svc.db.SelectAllFrom(models.OmBackupTable, "WHERE cleanup_unconfirmed AND deleted_at IS NULL")
	require.NoError(t, err)
	names := make([]string, len(backups))
	for i, backup := range backups {
		names[i] = backup.(*models.OmBackup).Name
	}
	slices.Sort(names)
	return names
}

// judgeAgain has the first choice of every rule made at the next pass.
func (c *clockTest) judgeAgain(t *testing.T) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET judged_at = NULL")
	require.NoError(t, err)
}

// changeBackups sets columns of the backups that an SQL condition selects.
func (c *clockTest) changeBackups(t *testing.T, set, where string, args ...any) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backups SET "+set+" WHERE "+where, args...)
	require.NoError(t, err)
}

func (c *clockTest) keepDays(t *testing.T, n int) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET keep_last = NULL, keep_days = $1", n)
	require.NoError(t, err)
}

// listed returns the backups that ListBackups has, by name.
func (c *clockTest) listed(t *testing.T) map[string]*omv1.Backup {
	t.Helper()
	resp, err := c.svc.ListBackups(t.Context(), &omv1.ListBackupsRequest{ClusterId: c.clusterID})
	require.NoError(t, err)
	backups := make(map[string]*omv1.Backup, len(resp.GetBackups()))
	for _, backup := range resp.GetBackups() {
		backups[backup.GetName()] = backup
	}
	return backups
}

func (c *clockTest) confirmDeletions(t *testing.T, digest string) error {
	t.Helper()
	_, err := c.svc.ConfirmBackupDeletions(t.Context(), &omv1.ConfirmBackupDeletionsRequest{ClusterId: c.clusterID, Digest: digest})
	return err
}

func (c *clockTest) schedule(t *testing.T) *omv1.GetBackupScheduleResponse {
	t.Helper()
	resp, err := c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: c.clusterID})
	require.NoError(t, err)
	return resp
}

// deleted ends a delete as one that succeeded.
func (c *clockTest) deleted(t *testing.T, op *models.OmOperation) {
	t.Helper()
	c.setStatus(t, op.ID, models.OmOperationSucceeded)
	_, err := c.svc.db.Exec("DELETE FROM om_locks")
	require.NoError(t, err)
	_, err = c.svc.db.Exec("UPDATE om_backups SET status = 'deleted', deleted_at = now(), delete_operation_id = NULL WHERE id = $1",
		pbmParamsOf(op).Delete.BackupID)
	require.NoError(t, err)
}

func (c *clockTest) keepLast(t *testing.T, n int) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET keep_last = $1", n)
	require.NoError(t, err)
}

// taken records a backup of the rule, which PBM lists.
func (c *clockTest) taken(t *testing.T, age time.Duration, change func(*models.OmBackup)) *models.OmBackup {
	t.Helper()
	backup := insertSeenBackup(t, c.svc.db, c.clusterID, time.Now().UTC().Add(-age).Format(time.RFC3339), func(backup *models.OmBackup) {
		backup.RuleID, backup.FirstSeenAt = &c.ruleID, *backup.StartedAt
		if change != nil {
			change(backup)
		}
	})
	require.NoError(t, c.svc.db.Insert(&models.OmBackupManifest{
		BackupID: backup.ID, NamespacesSource: models.OmBackupNamespacesLive, Manifest: []byte(`[]`), CapturedAt: time.Now(),
	}))
	listed, _ := c.facts[factPbmClusterSnapshots].([]any)
	c.facts[factPbmClusterSnapshots] = append(listed, map[string]any{"name": backup.Name, "type": backup.BackupType, "status": "done"})
	c.readAt(time.Now())
	return backup
}

// deletes returns the operations that delete backups, the oldest first.
func (c *clockTest) deletes(t *testing.T) []*models.OmOperation {
	t.Helper()
	rows, err := c.svc.db.SelectAllFrom(models.OmOperationTable, "WHERE kind = $1 ORDER BY created_at", backupDeleteKind)
	require.NoError(t, err)
	ops := make([]*models.OmOperation, len(rows))
	for i, row := range rows {
		ops[i] = row.(*models.OmOperation)
	}
	return ops
}

// failDelete ends an operation as failed, as long ago as age.
func (c *clockTest) failDelete(t *testing.T, op *models.OmOperation, age time.Duration) {
	t.Helper()
	_, err := c.svc.db.Exec("UPDATE om_operations SET status = $1, error_code = $2, created_at = $3 WHERE id = $4",
		models.OmOperationFailed, string(StepResultFailed), time.Now().Add(-age), op.ID)
	require.NoError(t, err)
}

func TestBackupClockDeletesOldBackups(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	newest := c.taken(t, day, nil)
	second := c.taken(t, 2*day, nil)
	oldest := c.taken(t, 3*day, nil)
	c.taken(t, 4*day, func(backup *models.OmBackup) { backup.RuleID = nil })
	c.pass(t, time.Now())
	deletes := c.deletes(t)
	require.Len(t, deletes, 1)
	assert.Equal(t, oldest.ID, pbmParamsOf(deletes[0]).Delete.BackupID)
	assert.Equal(t, models.OmTriggerPolicy, deletes[0].Trigger)
	assert.JSONEq(t, `{"actor":"policy"}`, string(deletes[0].Principal))
	assert.Equal(t, []string{newest.Name}, pbmParamsOf(deletes[0]).Delete.ReliesOn)

	c.pass(t, time.Now())
	assert.Len(t, c.deletes(t), 1, "one at a time")

	c.deleted(t, deletes[0])
	c.pass(t, time.Now())
	deletes = c.deletes(t)
	require.Len(t, deletes, 2)
	assert.Equal(t, second.ID, pbmParamsOf(deletes[1]).Delete.BackupID)
}

func TestBackupClockDeletesNothing(t *testing.T) {
	t.Parallel()
	policyChange := func(change func(*omv1.UpdateBackupPolicyRequest)) func(*testing.T, *clockTest, *models.OmBackup) {
		return func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			rule := ruleInput(c.policy.GetRules()[0])
			rule.KeepLast = new(int32(1))
			req := &omv1.UpdateBackupPolicyRequest{PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{rule}}
			change(req)
			_, err := c.svc.UpdateBackupPolicy(t.Context(), req)
			require.NoError(t, err)
		}
	}
	setting := func(key string, value any) func(*testing.T, *clockTest, *models.OmBackup) {
		return func(t *testing.T, c *clockTest, _ *models.OmBackup) { t.Helper(); c.set(t, key, value) }
	}
	fact := func(key string, value any) func(*testing.T, *clockTest, *models.OmBackup) {
		return func(t *testing.T, c *clockTest, _ *models.OmBackup) { t.Helper(); c.facts[key] = value }
	}
	for name, change := range map[string]func(t *testing.T, c *clockTest, expired *models.OmBackup){
		"the policy is off":        policyChange(func(req *omv1.UpdateBackupPolicyRequest) { req.Enabled = new(false) }),
		"the rule is off":          policyChange(func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].Enabled = new(false) }),
		"the rule was replaced":    policyChange(func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].RuleId = "" }),
		"no policy applies":        setting(backupPolicyKey, backupPolicyNone),
		"the schedules are paused": setting(backupPausedKey, true),
		"backup is off":            setting(backupEnabledKey, false),
		"the list is cut":          fact(factPbmClusterBackupsTruncated, true),
		"PBM reads its storage":    fact(factPbmClusterRunning, map[string]any{"type": pbmRunningResync}),
		"PBM stalled at that":      fact(factPbmClusterRunning, map[string]any{"type": pbmRunningResync, "stalled": true}),
		"a delete by hand stalled": fact(factPbmClusterRunning, map[string]any{"type": "delete", "stalled": true}),
		"a restore stalled":        fact(factPbmClusterRunning, map[string]any{"type": "restore", "stalled": true}),
		"PBM is busy":              fact(factPbmClusterRunning, map[string]any{"type": "backup", "name": testBackupName}),
		"PBM was not read":         fact(factPbmClusterState, "unread"),
		"the list lacks it": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			c.facts[factPbmClusterSnapshots] = c.facts[factPbmClusterSnapshots].([]any)[:1]
		},
		"PBM was configured after the read": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			c.readAt(time.Now().Add(-time.Minute))
		},
		"a delete of the newer one did not finish": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			_, err := c.svc.db.Exec("UPDATE om_backups SET warnings = '[\"delete_sent\"]' WHERE started_at = (SELECT max(started_at) FROM om_backups)")
			require.NoError(t, err)
		},
		"the list lacks the newer one": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			c.facts[factPbmClusterSnapshots] = c.facts[factPbmClusterSnapshots].([]any)[1:]
		},
		"another cluster has the storage path too": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			_, err := c.svc.db.Exec("UPDATE om_backups SET origin = 'scheduled'")
			require.NoError(t, err)
			recordLocation(t, c.svc.db, c.clusterID, s3Location("backups", "shared"), false)
			recordLocation(t, c.svc.db, newOtherCluster(t, c.svc.db, "other", models.OmClusterRemoved), s3Location("backups", "shared"), false)
		},
		"it was not seen since PBM was configured": func(t *testing.T, c *clockTest, expired *models.OmBackup) {
			t.Helper()
			expired.LastSeenAt = new(time.Now().Add(-time.Hour))
			require.NoError(t, c.svc.db.Update(expired))
		},
		"a scheduled backup waits": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			// Its last try was a moment ago, so this pass does not try it again.
			failed := insertPbmOp(t, c.svc.db, c.pbmCluster, backupRunKind, models.OmOperationAbandoned)
			_, err := c.svc.db.Exec("UPDATE om_operations SET superseded_by = id WHERE id = $1", failed.ID)
			require.NoError(t, err)
			require.NoError(t, c.svc.db.Insert(&models.OmBackupScheduleRun{
				ID: uuid.NewString(), ClusterID: c.clusterID, RuleID: c.ruleID, State: models.OmBackupRunWaiting, Reason: backupRunNotReady,
				DueAt: time.Now(), StartBy: time.Now().Add(time.Hour), OperationID: &failed.ID,
			}))
		},
		"the cluster is partly restored": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			require.NoError(t, raiseOnCluster(c.svc.db.Querier, c.clusterID, AttentionRestoreIncomplete, time.Now()))
		},
		"a restore failed": func(t *testing.T, c *clockTest, _ *models.OmBackup) {
			t.Helper()
			insertPbmOp(t, c.svc.db, c.pbmCluster, restoreRunKind, models.OmOperationFailed)
		},
		"its restore was just checked": func(t *testing.T, c *clockTest, expired *models.OmBackup) {
			t.Helper()
			op := insertPbmOp(t, c.svc.db, c.pbmCluster, restoreCheckKind, models.OmOperationSucceeded)
			require.NoError(t, c.svc.db.Insert(&models.OmRestoreCheck{
				OperationID: op.ID, BackupID: expired.ID, ClusterID: c.clusterID, CapturedAt: time.Now().Add(-59 * time.Minute), Report: []byte(`{}`),
			}))
		},
	} {
		t.Run("while "+name, func(t *testing.T) {
			t.Parallel()
			c := newCleanupTest(t)
			c.taken(t, day, nil)
			change(t, c, c.taken(t, 2*day, nil))
			c.pass(t, time.Now())
			assert.Empty(t, c.deletes(t))
		})
	}

	t.Run("but goes on past a delete from PMM that stalled", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.taken(t, day, nil)
		c.taken(t, 2*day, nil)
		op := sentDelete(t, c.svc.db, c.pbmCluster, models.OmOperationAbandoned)
		_, err := c.svc.db.Exec("UPDATE om_operation_steps SET finished_at = now() WHERE operation_id = $1", op.ID)
		require.NoError(t, err, "the delete came after the last configure")
		c.facts[factPbmClusterRunning] = map[string]any{"type": "delete", "stalled": true}
		c.pass(t, time.Now())
		assert.Len(t, c.deletes(t), 2, "the one that stalled and the next")
	})

	t.Run("and records the operation that stalled as what refuses it", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.taken(t, day, nil)
		c.taken(t, 2*day, nil)
		c.facts[factPbmClusterRunning] = map[string]any{"type": "restore", "stalled": true}
		c.pass(t, time.Now())
		stops, err := models.ListOmBackupCleanupStops(c.svc.db.Querier, c.clusterID)
		require.NoError(t, err)
		require.Contains(t, stops, c.clusterID)
		assert.Equal(t, "cluster "+c.clusterID+": a restore gave no sign of life in PBM, so the cluster may be only partly restored; "+
			abandonOpenText+lookYourselfText, stops[c.clusterID].Detail)
		_, err = c.svc.db.Exec("UPDATE om_backup_cleanup_stops SET since = since - interval '1 hour'")
		require.NoError(t, err)
		assert.Equal(t, stops[c.clusterID].Detail, c.schedule(t).GetCleanupStoppedDetail())
	})

	t.Run("while the read is stale", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.taken(t, day, nil)
		c.taken(t, 2*day, nil)
		c.pass(t, time.Now().Add(pbmStaleAfter+time.Minute))
		assert.Empty(t, c.deletes(t))
	})

	for name, change := range map[string]func(t *testing.T, c *clockTest){
		"the rule keeps more":      func(t *testing.T, c *clockTest) { t.Helper(); c.keepLast(t, 2) },
		"the schedules are paused": func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPausedKey, true) },
	} {
		t.Run("when "+name+" by the time the cluster is locked", func(t *testing.T) {
			t.Parallel()
			c := newCleanupTest(t)
			c.taken(t, day, nil)
			expired := c.taken(t, 2*day, nil)
			read, _, err := scannedBackupsOf(c.facts)
			require.NoError(t, err)
			start := func() error {
				_, err := c.svc.startDelete(asService(t.Context()), expired.ID, models.OmTriggerPolicy, func(tx *reform.TX) ([]string, error) {
					return stillToDelete(tx, expired, read, time.Now())
				})
				return err
			}
			change(t, c)
			require.ErrorIs(t, start(), errCleanupOver)
			assert.Empty(t, c.deletes(t))
			c.keepLast(t, 1)
			c.set(t, backupPausedKey, false)
			c.judged(t)
			require.NoError(t, start())
			assert.Len(t, c.deletes(t), 1)
		})
	}
}

func TestBackupClockTriesADeleteAgain(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	stuck := c.taken(t, 3*day, nil)
	listed := func() *omv1.Backup { return c.listed(t)[stuck.Name] }
	undeletable := func() int32 {
		resp, err := c.svc.GetBackupSchedule(t.Context(), &omv1.GetBackupScheduleRequest{ClusterId: c.clusterID})
		require.NoError(t, err)
		return resp.GetUndeletableBackups()
	}
	for n := range backupCleanupTriesShown {
		c.pass(t, time.Now())
		deletes := c.deletes(t)
		require.Len(t, deletes, n+1)
		op := deletes[n]
		assert.Equal(t, stuck.ID, pbmParamsOf(op).Delete.BackupID)
		assert.Equal(t, int32(n), listed().GetCleanupTries())
		assert.Zero(t, undeletable())

		c.failDelete(t, op, time.Minute)
		c.reached(t, op.ID, backupDeleteStep)
		c.readAt(time.Now().Add(-time.Second))
		c.pass(t, time.Now())
		assert.Equal(t, models.OmOperationFailed, c.status(t, op.ID), "PBM was not seen idle since")
		c.readAt(time.Now().Add(time.Second))
		c.pass(t, time.Now())
		assert.Equal(t, models.OmOperationAbandoned, c.status(t, op.ID), "it blocks nobody")
		assert.Equal(t, "failed", listed().GetCleanupError(), "the reason stays")
		require.Len(t, c.deletes(t), n+1, "the next try is an hour after the last")
		_, err := c.svc.db.Exec("UPDATE om_operations SET created_at = created_at - interval '1 hour' WHERE kind = $1", backupDeleteKind)
		require.NoError(t, err)
	}
	other := c.taken(t, 2*day, nil)
	assert.Equal(t, int32(3), listed().GetCleanupTries())
	assert.Equal(t, "failed", listed().GetCleanupError())
	assert.Equal(t, int32(1), undeletable())
	c.keepLast(t, 3)
	assert.Zero(t, undeletable(), "its rule keeps it again")
	c.keepLast(t, 1)

	c.pass(t, time.Now())
	deletes := c.deletes(t)
	require.Len(t, deletes, 4)
	assert.Equal(t, other.ID, pbmParamsOf(deletes[3]).Delete.BackupID, "it does not hold up the others")

	c.deleted(t, deletes[3])
	c.pass(t, time.Now())
	require.Len(t, c.deletes(t), 4)
	_, err := c.svc.db.Exec("UPDATE om_operations SET created_at = created_at - interval '1 day' WHERE kind = $1", backupDeleteKind)
	require.NoError(t, err)
	newer := c.taken(t, 30*time.Hour, nil)
	c.pass(t, time.Now())
	deletes = c.deletes(t)
	require.Len(t, deletes, 5)
	assert.Equal(t, newer.ID, pbmParamsOf(deletes[4]).Delete.BackupID, "it goes after the others also a day later")
	c.deleted(t, deletes[4])
	c.pass(t, time.Now())
	deletes = c.deletes(t)
	require.Len(t, deletes, 6)
	assert.Equal(t, stuck.ID, pbmParamsOf(deletes[5]).Delete.BackupID)
}

func (c *clockTest) status(t *testing.T, operationID string) models.OmOperationStatus {
	t.Helper()
	op, _, err := getOperation(c.svc.db.Querier, operationID)
	require.NoError(t, err)
	return op.Status
}

func TestBackupClockCountsAPersonsAbandon(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	backup := c.taken(t, 2*day, nil)
	c.pass(t, time.Now())
	op := c.deletes(t)[0]
	c.failDelete(t, op, 0)
	_, err := c.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{OperationId: op.ID, Version: op.Version})
	require.NoError(t, err)
	tries, err := backupCleanupTries(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	assert.Equal(t, 1, tries[backup.ID].count)
	c.pass(t, time.Now())
	assert.Len(t, c.deletes(t), 1, "it is not answered with a new delete")

	other := newOtherCluster(t, c.svc.db, "orders", models.OmClusterManaged)
	c.changeBackups(t, "cluster_id = $2", "id = $1", backup.ID, other)
	tries, err = backupCleanupTries(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	assert.Empty(t, tries, "a delete counts for a backup of its own cluster only")
	c.changeBackups(t, "cluster_id = $2", "id = $1", backup.ID, c.clusterID)

	insertStepResult(t, c.svc.db, op, backupDeleteStep, models.OmStepFailed, pbmStepRef{Reason: "backup_kept"})
	tries, err = backupCleanupTries(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	assert.Empty(t, tries, "a backup that was to stay is no failure")
}

// configuredLongAgo makes the last configure of PBM older than every backup of a test.
func (c *clockTest) configuredLongAgo(t *testing.T) {
	t.Helper()
	require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		// The accepted states take no change otherwise.
		_, err := tx.Exec("SET LOCAL session_replication_role = replica")
		require.NoError(t, err)
		_, err = tx.Exec("UPDATE om_cluster_states SET document = jsonb_set(document, '{backup,config,applied_at}', '\"2026-01-01T00:00:00Z\"') " +
			"WHERE document#>>'{backup,config,applied_at}' <> ''")
		return err
	}))
}

// passes makes everything so far older; no due time of the rule is made up for.
func (c *clockTest) passes(t *testing.T, d time.Duration) {
	t.Helper()
	for _, query := range []string{
		"UPDATE om_backup_schedules SET judged_at = judged_at - $1 * interval '1 second'",
		"UPDATE om_backup_policy_rules SET schedule_since = schedule_since - $1 * interval '1 second'",
		"UPDATE om_backups SET started_at = started_at - $1 * interval '1 second', first_seen_at = first_seen_at - $1 * interval '1 second'",
	} {
		_, err := c.svc.db.Exec(query, d.Seconds())
		require.NoError(t, err)
	}
	c.configuredLongAgo(t)
}

// TestWhenAPersonIsAsked follows a rule that keeps 7 days to its next good backup, with and without a confirmation before it.
func TestWhenAPersonIsAsked(t *testing.T) {
	t.Parallel()
	const daily, weekly = "0 2 * * *", "0 2 * * 0"
	unfit := func(backup *models.OmBackup) { backup.Warnings = encodeJSON([]string{backupWarningIncompatible}) }
	for name, tc := range map[string]struct {
		cron     string
		keepDays int
		keepLast bool
		// olds are the ages of the backups, change alters them, and happens is what comes after them.
		olds    []time.Duration
		change  func(*models.OmBackup)
		happens func(*testing.T, *clockTest)
		// fails is how long the rule then gets no good backup.
		fails time.Duration
		// before and after are how many backups PMM asks about before the next good one, and because of it.
		before, after int32
		// kept says that the rule keeps them all.
		kept bool
	}{
		"in daily use":                                 {olds: []time.Duration{8*day - time.Minute, 6 * day, day}},
		"one backup missed":                            {olds: []time.Duration{9*day - time.Minute, 2 * day}},
		"a long interval in time":                      {cron: weekly, keepDays: 1, olds: []time.Duration{7 * day}},
		"a long interval, one backup missed":           {cron: weekly, keepDays: 1, olds: []time.Duration{14*day - time.Minute}},
		"a long interval, failing":                     {cron: weekly, keepDays: 1, olds: []time.Duration{29 * day}, after: 1},
		"a long failure":                               {olds: []time.Duration{62 * day, 61 * day, 60 * day}, after: 3},
		"a long failure of a rule that keeps a number": {keepLast: true, olds: []time.Duration{60 * day}},
		"the older ones no longer fit the cluster":     {olds: []time.Duration{10 * day, 9 * day, day}, change: unfit, after: 2},
		"the older ones no longer fit, but are kept":   {olds: []time.Duration{6 * day, day}, change: unfit, kept: true},
		"a rule just begun": {
			olds:    []time.Duration{40 * day, 20 * day, day},
			happens: func(t *testing.T, c *clockTest) { t.Helper(); c.judgeAgain(t) }, before: 2,
		},
		"a rule just begun over ones that do not fit": {
			olds: []time.Duration{40 * day, 20 * day, day}, change: unfit,
			happens: func(t *testing.T, c *clockTest) { t.Helper(); c.judgeAgain(t) }, before: 2,
		},
		"a rule just begun that then fails for a day": {
			olds:    []time.Duration{40 * day, 20 * day},
			happens: func(t *testing.T, c *clockTest) { t.Helper(); c.judgeAgain(t) }, fails: day, before: 2,
		},
		"a rule just begun that then fails for long": {
			olds:    []time.Duration{40 * day, 20 * day},
			happens: func(t *testing.T, c *clockTest) { t.Helper(); c.judgeAgain(t) }, fails: 30 * day, before: 2, after: 2,
		},
		"a long pause": {
			olds: []time.Duration{day},
			happens: func(t *testing.T, c *clockTest) {
				t.Helper()
				c.set(t, backupPausedKey, true)
				c.passes(t, 60*day)
				c.set(t, backupPausedKey, false)
			}, before: 1,
		},
		"a long hold": {
			olds: []time.Duration{day},
			happens: func(t *testing.T, c *clockTest) {
				t.Helper()
				c.hold(t, models.OmOperationSucceeded)
				c.passes(t, 60*day)
				require.NoError(t, c.resumeSchedules(t))
			}, before: 1,
		},
		"a changed schedule": {
			olds: []time.Duration{60 * day},
			happens: func(t *testing.T, c *clockTest) {
				t.Helper()
				_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = now()")
				require.NoError(t, err)
			}, before: 1,
		},
		"a changed storage": {
			olds: []time.Duration{60 * day},
			happens: func(t *testing.T, c *clockTest) {
				t.Helper()
				kind, _ := c.svc.operationRegistry.Kind(pbmConfigureKind)
				runHook(t, c.svc.db, kind.OnSucceeded, insertPbmOp(t, c.svc.db, c.pbmCluster, pbmConfigureKind, models.OmOperationSucceeded))
			}, before: 1,
		},
	} {
		for _, confirms := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, confirmed %t", name, confirms), func(t *testing.T) {
				t.Parallel()
				c := newCleanupTest(t)
				_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET cron = $1", cmp.Or(tc.cron, daily))
				require.NoError(t, err)
				if !tc.keepLast {
					c.keepDays(t, cmp.Or(tc.keepDays, 7))
				}
				c.passes(t, 100*day)
				for _, age := range tc.olds {
					c.taken(t, age, tc.change)
				}
				if tc.happens != nil {
					tc.happens(t, c)
				}
				answer := func(asked int32) {
					if asked > 0 && confirms {
						require.NoError(t, c.confirmDeletions(t, c.schedule(t).GetUnconfirmedDigest()))
					}
				}

				c.pass(t, time.Now())
				assert.Empty(t, c.deletes(t))
				require.Equal(t, tc.before, c.schedule(t).GetUnconfirmedBackups())
				answer(tc.before)
				c.passes(t, tc.fails)

				c.taken(t, -5*time.Second, nil)
				later := time.Now().Add(10 * time.Second)
				c.pass(t, later)
				waits := tc.before > 0 && !confirms
				if tc.after > 0 {
					assert.Empty(t, c.deletes(t))
					assert.Equal(t, tc.after, c.schedule(t).GetUnconfirmedBackups())
					assert.Equal(t, tc.after, c.schedule(t).GetUnconfirmedNow())
					c.pass(t, later)
					assert.Empty(t, c.deletes(t), "it asks once and waits")
					answer(tc.after)
					c.pass(t, later)
					waits = !confirms
				} else if !waits {
					assert.Zero(t, c.schedule(t).GetUnconfirmedBackups(), "nobody is asked again")
				}
				assert.Equal(t, waits || tc.kept, len(c.deletes(t)) == 0)
			})
		}
	}
}

func TestBackupClockKeepsDays(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET keep_last = NULL, keep_days = 2")
	require.NoError(t, err)
	c.taken(t, 10*day, nil)
	c.taken(t, 12*day-time.Minute, nil)
	c.pass(t, time.Now())
	assert.Empty(t, c.deletes(t), "the days count from the newest good one")
	old := c.taken(t, 12*day+time.Minute, nil)
	c.pass(t, time.Now())
	deletes := c.deletes(t)
	require.Len(t, deletes, 1)
	assert.Equal(t, old.ID, pbmParamsOf(deletes[0]).Delete.BackupID)
}

func TestBackupClockCleansTwoRules(t *testing.T) {
	t.Parallel()
	c := newClockTest(t)
	resp, err := c.svc.CreateBackupPolicy(t.Context(), &omv1.CreateBackupPolicyRequest{Name: "two", Rules: []*omv1.BackupPolicyRuleInput{
		{Name: "daily", Cron: cronAt(c.due), TimeZone: "UTC", KeepLast: new(int32(1))},
		{Name: "monthly", Cron: "0 3 1 * *", TimeZone: "UTC", KeepLast: new(int32(2))},
	}})
	require.NoError(t, err)
	c.set(t, backupPolicyKey, resp.GetPolicy().GetPolicyId())
	c.judged(t)
	c.facts[factPbmClusterSnapshots] = []any{}
	of := func(rule int) func(*models.OmBackup) {
		id := resp.GetPolicy().GetRules()[rule].GetRuleId()
		return func(backup *models.OmBackup) { backup.RuleID = &id }
	}
	c.taken(t, day, of(0))
	c.taken(t, 5*day, of(1))
	c.taken(t, 6*day, of(1))
	expired := c.taken(t, 2*day, of(0))
	c.pass(t, time.Now())
	deletes := c.deletes(t)
	require.Len(t, deletes, 1)
	assert.Equal(t, expired.ID, pbmParamsOf(deletes[0]).Delete.BackupID, "each rule counts its own")
	c.deleted(t, deletes[0])
	c.pass(t, time.Now())
	assert.Len(t, c.deletes(t), 1)
}

func TestBackupClockLogsALastingRefusalOnce(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	c.taken(t, 2*day, nil)
	insertPbmOp(t, c.svc.db, c.pbmCluster, restoreRunKind, models.OmOperationFailed)
	clock := newBackupClock(c.svc)
	start := models.Now()
	at := func(minutes int) error {
		clock.now = func() time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
		c.readAt(clock.now())
		return clock.cleanUp(t.Context())
	}
	require.NoError(t, at(0))
	require.NoError(t, at(59))
	require.ErrorContains(t, at(60), "cluster "+c.clusterID+": old backups have not been deleted for an hour: ")
	require.NoError(t, at(61))
	require.NoError(t, at(200))
}

func TestGetBackupScheduleSaysWhyOldBackupsStay(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	c.taken(t, 2*day, nil)
	restore := insertPbmOp(t, c.svc.db, c.pbmCluster, restoreRunKind, models.OmOperationFailed)
	lasted := func(t *testing.T) *omv1.GetBackupScheduleResponse {
		t.Helper()
		_, err := c.svc.db.Exec("UPDATE om_backup_cleanup_stops SET since = since - interval '1 hour'")
		require.NoError(t, err)
		return c.schedule(t)
	}

	c.pass(t, time.Now())
	assert.Empty(t, c.schedule(t).GetCleanupStoppedDetail(), "it may pass")
	assert.Nil(t, c.schedule(t).GetCleanupStoppedSince())
	schedule := lasted(t)
	assert.Equal(t, "cluster "+c.clusterID+": restore.run operation "+restore.ID+" failed and is still open; end it first",
		schedule.GetCleanupStoppedDetail())
	assert.WithinDuration(t, time.Now().Add(-time.Hour), schedule.GetCleanupStoppedSince().AsTime(), time.Minute)
	summaries, err := c.svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{ClusterId: &c.clusterID})
	require.NoError(t, err)
	assert.Equal(t, schedule.GetCleanupStoppedSince().AsTime(), summaries.GetSummaries()[0].GetSchedule().GetCleanupStoppedSince().AsTime())
	c.pass(t, time.Now())
	assert.Equal(t, schedule.GetCleanupStoppedSince(), c.schedule(t).GetCleanupStoppedSince(), "a restart does not count anew")
	c.facts[factPbmClusterRunning] = map[string]any{"type": "backup", "name": testBackupName}
	c.pass(t, time.Now())
	assert.Equal(t, schedule.GetCleanupStoppedSince(), c.schedule(t).GetCleanupStoppedSince(), "nor does a pass that did not try")
	delete(c.facts, factPbmClusterRunning)

	c.setStatus(t, restore.ID, models.OmOperationAbandoned)
	recordLocation(t, c.svc.db, newOtherCluster(t, c.svc.db, "orders", models.OmClusterManaged), s3Location(hostStorageProto.S3.Bucket, ""), false)
	c.pass(t, time.Now())
	assert.Empty(t, c.schedule(t).GetCleanupStoppedDetail(), "another reason counts anew")
	assert.Equal(t, "the storage path overlaps a path of another cluster; choose a storage path no other cluster uses",
		lasted(t).GetCleanupStoppedDetail())
	assert.Empty(t, c.deletes(t))

	c.keepLast(t, 2)
	c.pass(t, time.Now())
	assert.Empty(t, c.schedule(t).GetCleanupStoppedDetail(), "nothing is to be deleted")
}

func TestCleanupStopEndsWithTheSchedule(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	require.NoError(t, models.SaveOmBackupCleanupStop(c.svc.db.Querier,
		&models.OmBackupCleanupStop{ClusterID: c.clusterID, Detail: "busy", Since: time.Now().Add(-day)}))
	c.set(t, backupPausedKey, true)
	c.pass(t, time.Now())
	stops, err := models.ListOmBackupCleanupStops(c.svc.db.Querier, c.clusterID)
	require.NoError(t, err)
	assert.Empty(t, stops)
}

func TestFirstCleanupIsConfirmed(t *testing.T) {
	t.Parallel()
	// kept is a cluster whose rule applies, was judged and has two backups too many, and one that the next lets go.
	kept := func(t *testing.T) (*clockTest, []string) {
		t.Helper()
		c := newCleanupTest(t)
		return c, []string{c.taken(t, 3*day, nil).Name, c.taken(t, 2*day, nil).Name, c.taken(t, day, nil).Name}
	}
	again := func(key string, off, on any) func(*testing.T, *clockTest) {
		return func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, key, off); c.set(t, key, on) }
	}
	for name, change := range map[string]func(*testing.T, *clockTest){
		"an old policy given back": func(t *testing.T, c *clockTest) {
			t.Helper()
			c.set(t, backupPolicyKey, backupPolicyNone)
			c.pass(t, time.Now())
			c.set(t, backupPolicyKey, c.policy.GetPolicyId())
		},
		"a global value that changed": func(t *testing.T, c *clockTest) {
			t.Helper()
			_, err := c.svc.db.Exec("DELETE FROM om_settings WHERE key = $1", backupPolicyKey)
			require.NoError(t, err)
			require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupPolicyKey, backupPolicyNone))
			require.NoError(t, setSetting(t.Context(), c.svc, nil, nil, backupPolicyKey, c.policy.GetPolicyId()))
		},
		"the end of a pause":       again(backupPausedKey, true, false),
		"backup switched on again": again(backupEnabledKey, false, true),
		"a policy switched on": func(t *testing.T, c *clockTest) {
			t.Helper()
			for i, on := range []bool{false, true} {
				rule := ruleInput(c.policy.GetRules()[0])
				rule.KeepLast = new(int32(1))
				_, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
					PolicyId: c.policy.GetPolicyId(), Version: int64(i + 1), Enabled: &on, Rules: []*omv1.BackupPolicyRuleInput{rule},
				})
				require.NoError(t, err)
			}
		},
		"a schedule that moved": func(t *testing.T, c *clockTest) {
			t.Helper()
			_, err := c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = $1", models.Now().Add(2*time.Second))
			require.NoError(t, err)
		},
		"a configure": func(t *testing.T, c *clockTest) {
			t.Helper()
			_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET judged_at = now() - interval '1 hour'")
			require.NoError(t, err)
			_, err = c.svc.db.Exec("UPDATE om_backup_policy_rules SET schedule_since = schedule_since - interval '2 hours'")
			require.NoError(t, err)
		},
	} {
		t.Run("after "+name, func(t *testing.T) {
			t.Parallel()
			c, expired := kept(t)
			change(t, c)
			c.pass(t, time.Now().Add(3*time.Second))
			assert.Empty(t, c.deletes(t))
			assert.Equal(t, expired, c.unconfirmed(t))
			schedule := c.schedule(t)
			assert.Equal(t, int32(3), schedule.GetUnconfirmedBackups())
			assert.Zero(t, schedule.GetUnjudgedBackups())
			assert.Equal(t, int32(2), schedule.GetUnconfirmedNow(), "the newest one goes after the next good backup")
			listed := c.listed(t)
			assert.Equal(t, listed[expired[0]].GetStartedAt().AsTime(), schedule.GetUnconfirmedOldestAt().AsTime())
			assert.Equal(t, listed[expired[2]].GetStartedAt().AsTime(), schedule.GetUnconfirmedNewestAt().AsTime())

			require.NoError(t, c.confirmDeletions(t, schedule.GetUnconfirmedDigest()))
			assert.Zero(t, c.schedule(t).GetUnconfirmedBackups())
			assert.Empty(t, c.schedule(t).GetUnconfirmedDigest())
			c.pass(t, time.Now().Add(4*time.Second))
			deletes := c.deletes(t)
			require.Len(t, deletes, 1)
			assert.Equal(t, expired[0], pbmParamsOf(deletes[0]).Delete.Name)
		})
	}

	marked := func(t *testing.T) (*clockTest, []string) {
		t.Helper()
		c, expired := kept(t)
		c.judgeAgain(t)
		c.pass(t, time.Now())
		require.Equal(t, expired, c.unconfirmed(t))
		c.judged(t)
		return c, expired
	}

	t.Run("a restart marks nothing, and what ages out later goes", func(t *testing.T) {
		t.Parallel()
		c, expired := marked(t)
		older := c.taken(t, 2*time.Hour, nil)
		c.taken(t, time.Hour, nil)
		c.pass(t, time.Now())
		deletes := c.deletes(t)
		require.Len(t, deletes, 1, "each pass has a new clock")
		assert.Equal(t, older.Name, pbmParamsOf(deletes[0]).Delete.Name)
		assert.Equal(t, expired, c.unconfirmed(t))
	})

	t.Run("nothing is marked by a list that is not complete", func(t *testing.T) {
		t.Parallel()
		c, _ := kept(t)
		c.judgeAgain(t)
		c.facts[factPbmClusterBackupsTruncated] = true
		c.pass(t, time.Now())
		assert.Empty(t, c.unconfirmed(t))
		assert.Empty(t, c.deletes(t))
	})

	t.Run("the confirmation names the exact backups", func(t *testing.T) {
		t.Parallel()
		c, expired := marked(t)
		digest := c.schedule(t).GetUnconfirmedDigest()
		_, err := c.svc.db.Exec("UPDATE om_backups SET cleanup_unconfirmed = name <> $1 AND cleanup_unconfirmed", expired[0])
		require.NoError(t, err)
		third := c.taken(t, 4*day, func(backup *models.OmBackup) { backup.CleanupUnconfirmed = true })
		assertStatus(t, c.confirmDeletions(t, digest), codes.FailedPrecondition, "the backups that wait for a confirmation changed; read them again")
		assert.Equal(t, []string{third.Name, expired[1], expired[2]}, c.unconfirmed(t))
	})

	t.Run("one that the rule keeps again waits no longer", func(t *testing.T) {
		t.Parallel()
		c, expired := marked(t)
		c.keepLast(t, 2)
		c.pass(t, time.Now())
		assert.Equal(t, expired[:2], c.unconfirmed(t))
	})

	t.Run("one that a delete may have left half does not stand in for a good one", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.keepLast(t, 2)
		oldest := c.taken(t, 4*day, nil)
		c.taken(t, 3*day, nil)
		half := c.taken(t, 2*day, func(backup *models.OmBackup) { backup.Warnings = encodeJSON([]string{backupWarningDeleteSent}) })
		c.judgeAgain(t)
		c.pass(t, time.Now())
		assert.Equal(t, []string{oldest.Name, half.Name}, c.unconfirmed(t), "the good one between them stays after the next good one")
	})

	t.Run("one that cannot be judged is not asked about until it can", func(t *testing.T) {
		t.Parallel()
		c, expired := kept(t)
		c.judgeAgain(t)
		c.changeBackups(t, "pbm_status = 'error'", "true")
		c.pass(t, time.Now())
		assert.Equal(t, expired, c.unconfirmed(t))
		schedule := c.schedule(t)
		assert.Zero(t, schedule.GetUnconfirmedBackups())
		assert.Empty(t, schedule.GetUnconfirmedDigest())
		assert.Equal(t, int32(3), schedule.GetUnjudgedBackups())
		listed := c.listed(t)
		assert.True(t, listed[expired[0]].GetCleanupUnjudged())
		assert.False(t, listed[expired[0]].GetCleanupUnconfirmed())

		c.changeBackups(t, "pbm_status = 'done'", "name = $1", expired[0])
		schedule = c.schedule(t)
		assert.Equal(t, int32(1), schedule.GetUnconfirmedBackups())
		assert.Equal(t, int32(2), schedule.GetUnjudgedBackups())
		listed = c.listed(t)
		assert.False(t, listed[expired[0]].GetCleanupUnjudged())
		assert.True(t, listed[expired[0]].GetCleanupUnconfirmed())
		require.NoError(t, c.confirmDeletions(t, schedule.GetUnconfirmedDigest()))
		assert.Equal(t, expired[1:], c.unconfirmed(t), "the confirmation is for what it showed")

		c.changeBackups(t, "pbm_status = 'done'", "true")
		c.keepLast(t, 2)
		c.pass(t, time.Now())
		assert.Equal(t, expired[1:2], c.unconfirmed(t))
	})

	t.Run("one is not shown as impossible to judge before PBM is read again", func(t *testing.T) {
		t.Parallel()
		c, _ := marked(t)
		c.changeBackups(t, "last_seen_at = now() - interval '1 hour'", "true")
		schedule := c.schedule(t)
		assert.Zero(t, schedule.GetUnjudgedBackups())
		assert.Zero(t, schedule.GetUnconfirmedBackups())
	})

	t.Run("one waits on while a newer one is only gone for now", func(t *testing.T) {
		t.Parallel()
		c, expired := marked(t)
		newer := c.taken(t, time.Hour, nil)
		c.changeBackups(t, "pbm_status = 'error'", "name = $1", newer.Name)
		c.keepLast(t, 2)
		c.pass(t, time.Now())
		assert.Equal(t, expired, c.unconfirmed(t))
	})

	t.Run("one that is gone or whose rule does not apply is not shown", func(t *testing.T) {
		t.Parallel()
		c, expired := marked(t)
		c.changeBackups(t, "status = 'missing'", "name = $1", expired[0])
		assert.Equal(t, int32(2), c.schedule(t).GetUnconfirmedBackups())
		assert.Zero(t, c.schedule(t).GetUnjudgedBackups())
		c.set(t, backupPausedKey, true)
		assert.Zero(t, c.schedule(t).GetUnconfirmedBackups())
	})

	for name, tc := range map[string]struct {
		change func(*testing.T, *clockTest)
		later  func(*testing.T, *clockTest)
	}{
		"the newest is old": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				c.keepDays(t, 7)
				c.changeBackups(t, "started_at = started_at - interval '60 days'", "true")
			},
		},
		"none is good": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				_, err := c.svc.db.Exec("DELETE FROM om_backup_manifests")
				require.NoError(t, err)
			},
		},
		"the newest has an error that goes later": {
			change: func(t *testing.T, c *clockTest) {
				t.Helper()
				c.changeBackups(t, "pbm_status = 'error'", "name = (SELECT max(name) FROM om_backups)")
			},
			later: func(t *testing.T, c *clockTest) { t.Helper(); c.changeBackups(t, "pbm_status = 'done'", "true") },
		},
	} {
		t.Run("what the next good one lets go is asked about when "+name, func(t *testing.T) {
			t.Parallel()
			c, expired := kept(t)
			tc.change(t, c)
			c.judgeAgain(t)
			c.pass(t, time.Now())
			c.judged(t)
			if tc.later != nil {
				tc.later(t, c)
			}
			c.taken(t, 0, nil)
			c.pass(t, time.Now())
			assert.Empty(t, c.deletes(t))
			assert.Equal(t, int32(3), c.schedule(t).GetUnconfirmedBackups())
			assert.Equal(t, expired, c.unconfirmed(t))
		})
	}

	for name, tc := range map[string]struct {
		keep  func(*clockTest)
		taken int
		asked int
	}{
		"few backups by number":  {keep: func(c *clockTest) { c.keepLast(t, 7) }, taken: 6},
		"a full number":          {keep: func(c *clockTest) { c.keepLast(t, 7) }, taken: 7, asked: 1},
		"few backups by days":    {keep: func(c *clockTest) { c.keepDays(t, 7) }, taken: 5},
		"backups for all days":   {keep: func(c *clockTest) { c.keepDays(t, 7) }, taken: 8, asked: 1},
		"a backup that is ahead": {keep: func(c *clockTest) { c.taken(t, -time.Hour, nil) }, taken: 1, asked: 2},
	} {
		t.Run("a daily rule asks only about what goes next with "+name, func(t *testing.T) {
			t.Parallel()
			c := newCleanupTest(t)
			for n := range tc.taken {
				c.taken(t, time.Duration(n)*day+12*time.Hour, nil)
			}
			tc.keep(c)
			c.judgeAgain(t)
			c.pass(t, time.Now())
			assert.Len(t, c.unconfirmed(t), tc.asked)
			assert.Empty(t, c.deletes(t))
		})
	}
}

// TestBackupsAreJudgedAgain has the first choice made again by the change itself, whatever the clocks say.
func TestBackupsAreJudgedAgain(t *testing.T) {
	t.Parallel()
	newTest := func(t *testing.T) *clockTest {
		t.Helper()
		c := newCleanupTest(t)
		_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET judged_at = now() + interval '1 day'")
		require.NoError(t, err)
		return c
	}
	judgedAt := func(t *testing.T, c *clockTest) *time.Time {
		t.Helper()
		schedules, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
		require.NoError(t, err)
		require.Contains(t, schedules, c.ruleID)
		return schedules[c.ruleID].JudgedAt
	}

	t.Run("a configure that succeeds", func(t *testing.T) {
		t.Parallel()
		c := newTest(t)
		kind, _ := c.svc.operationRegistry.Kind(pbmConfigureKind)
		op := insertPbmOp(t, c.svc.db, c.pbmCluster, pbmConfigureKind, models.OmOperationRunning)
		runHook(t, c.svc.db, kind.OnSucceeded, op)
		assert.Nil(t, judgedAt(t, c))
	})

	t.Run("a change of the schedule", func(t *testing.T) {
		t.Parallel()
		c := newTest(t)
		c.reschedule(t)
		assert.Nil(t, judgedAt(t, c))
	})

	t.Run("not another change of the policy", func(t *testing.T) {
		t.Parallel()
		c := newTest(t)
		rule := ruleInput(c.policy.GetRules()[0])
		rule.Name = "nightly"
		_, err := c.svc.UpdateBackupPolicy(t.Context(), &omv1.UpdateBackupPolicyRequest{
			PolicyId: c.policy.GetPolicyId(), Version: c.policy.GetVersion(), Rules: []*omv1.BackupPolicyRuleInput{rule},
		})
		require.NoError(t, err)
		assert.NotNil(t, judgedAt(t, c))
	})
}

func TestRefuseKeptBackup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*testing.T, *clockTest)
		kept   bool
	}{
		"nothing changed":     {change: func(*testing.T, *clockTest) {}},
		"the rule keeps more": {change: func(t *testing.T, c *clockTest) { t.Helper(); c.keepLast(t, 2) }, kept: true},
		"a pause":             {change: func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPausedKey, true) }, kept: true},
		"another policy":      {change: func(t *testing.T, c *clockTest) { t.Helper(); c.set(t, backupPolicyKey, backupPolicyNone) }, kept: true},
		"a pause that is over": {change: func(t *testing.T, c *clockTest) {
			t.Helper()
			c.set(t, backupPausedKey, true)
			c.set(t, backupPausedKey, false)
		}, kept: true},
		"a newer one was lost": {change: func(t *testing.T, c *clockTest) {
			t.Helper()
			_, err := c.svc.db.Exec("UPDATE om_backups SET pbm_status = 'error' WHERE delete_operation_id IS NULL")
			require.NoError(t, err)
		}, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCleanupTest(t)
			c.taken(t, day, nil)
			expired := c.taken(t, 2*day, nil)
			c.pass(t, time.Now())
			require.Len(t, c.deletes(t), 1)
			tc.change(t, c)
			err := c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refuseKeptBackup(tx, expired) })
			if !tc.kept {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*pbmRefusalError](err)
			require.True(t, ok, err)
			assert.Equal(t, "backup_kept", refusal.reason)
		})
	}
}

func TestStillToDeleteHoldsTheRule(t *testing.T) { //nolint:tparallel
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	expired := c.taken(t, 2*day, nil)
	read, _, err := scannedBackupsOf(c.facts)
	require.NoError(t, err)
	for name, query := range map[string]string{
		"the policy":   "SELECT 1 FROM om_backup_policies FOR UPDATE NOWAIT",
		"the schedule": "SELECT 1 FROM om_backup_schedules FOR UPDATE NOWAIT",
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
				_, err := stillToDelete(tx, expired, read, time.Now())
				require.NoError(t, err)
				_, err = c.svc.db.Exec(query)
				assert.ErrorContains(t, err, "could not obtain lock")
				return nil
			}))
		})
	}

	t.Run("and refuses while another cluster has the storage path too", func(t *testing.T) {
		recordLocation(t, c.svc.db, c.clusterID, s3Location("backups", "shared"), false)
		recordLocation(t, c.svc.db, newOtherCluster(t, c.svc.db, "other", models.OmClusterRemoved), s3Location("backups", "shared"), false)
		require.NoError(t, c.svc.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, err := stillToDelete(tx, expired, read, time.Now())
			assert.ErrorContains(t, err, "two clusters cannot share one")
			return nil
		}))
	})
}

func TestBackupClockEndsAFailedDeleteNobodyNeeds(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	c.taken(t, day, nil)
	c.taken(t, 2*day, nil)
	c.pass(t, time.Now())
	deletes := c.deletes(t)
	require.Len(t, deletes, 1)
	c.failDelete(t, deletes[0], 0)
	c.set(t, backupPolicyKey, backupPolicyNone)
	c.pass(t, time.Now())
	op, _, err := getOperation(c.svc.db.Querier, deletes[0].ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationAbandoned, op.Status)
	assert.Len(t, c.deletes(t), 1)

	c.set(t, backupPolicyKey, c.policy.GetPolicyId())
	byHand := c.failed(t, backupDeleteKind)
	_, err = c.svc.db.Exec("UPDATE om_operations SET created_at = now() - interval '2 hours' WHERE id = $1", byHand.ID)
	require.NoError(t, err)
	c.pass(t, time.Now())
	op, _, err = getOperation(c.svc.db.Querier, byHand.ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationFailed, op.Status, "a person's delete stays theirs")
}

// newCleanupClusters returns clusters that each have one backup too many and no backup due.
func newCleanupClusters(t *testing.T, n int) (*clockTest, *fakeFactReader) {
	t.Helper()
	c, reader := newClockClusters(t, n)
	c.keepLast(t, 1)
	_, err := c.svc.db.Exec("UPDATE om_backup_schedules SET active_since = now() + interval '1 minute'")
	require.NoError(t, err)
	rows, err := c.svc.db.SelectAllFrom(models.OmBackupPolicyRuleTable, "")
	require.NoError(t, err)
	c.ruleID = rows[0].(*models.OmBackupPolicyRule).ID
	for clusterID, facts := range reader.facts {
		facts[factPbmClusterState] = pbmStateRead
		one := *c
		one.clusterID, one.facts = clusterID, facts
		one.taken(t, day, nil)
		one.taken(t, 2*day, nil)
	}
	return c, reader
}

func TestBackupClockCleansManyClusters(t *testing.T) {
	t.Parallel()
	t.Run("at most five deletes begin at once", func(t *testing.T) {
		t.Parallel()
		c, _ := newCleanupClusters(t, backupCleanupsPerPass+1)
		c.pass(t, time.Now())
		assert.Len(t, c.deletes(t), 5)
		c.pass(t, time.Now())
		assert.Len(t, c.deletes(t), 6)
	})

	t.Run("one cluster without answers does not hold up the others", func(t *testing.T) {
		t.Parallel()
		c, reader := newCleanupClusters(t, 3)
		var first string
		asked := 0
		c.svc.pbmFactReader = hookedReader{reader, func(_ context.Context, key string) error {
			if first == "" {
				first = key
			}
			asked++
			if key == first {
				return status.Error(codes.Unavailable, "no answer")
			}
			return nil
		}}
		clock := newBackupClock(c.svc)
		clock.pass(t.Context())
		assert.Equal(t, 1, asked)
		assert.Empty(t, c.deletes(t))
		clock.pass(t.Context())
		assert.Len(t, c.deletes(t), 2)
	})

	t.Run("it stops when it no longer leads", func(t *testing.T) {
		t.Parallel()
		c, reader := newCleanupClusters(t, 2)
		leads := true
		c.svc.pbmFactReader = hookedReader{reader, func(context.Context, string) error {
			leads = false
			return nil
		}}
		clock := newBackupClock(c.svc)
		clock.leads = func() bool { return leads }
		clock.pass(t.Context())
		assert.Len(t, c.deletes(t), 1)
	})
}

// goes returns the backups on the cluster that go without a question now.
func (c *clockTest) goes(t *testing.T) []expiredBackup {
	t.Helper()
	judged, err := judgeBackups(c.svc.db.Querier, c.clusterID, nil, models.Now())
	require.NoError(t, err)
	return toDelete(judged)
}

func TestKeepsLess(t *testing.T) {
	for name, tc := range map[string]struct {
		lastBefore, daysBefore, last, days *int
		less                               bool
	}{
		"the same":                         {lastBefore: new(3), daysBefore: new(7), last: new(3), days: new(7)},
		"more of both":                     {lastBefore: new(3), daysBefore: new(7), last: new(4), days: new(8)},
		"fewer backups":                    {lastBefore: new(3), last: new(2), less: true},
		"fewer days":                       {daysBefore: new(7), days: new(6), less: true},
		"more backups for fewer days":      {lastBefore: new(3), daysBefore: new(7), last: new(9), days: new(1), less: true},
		"no days any more":                 {lastBefore: new(3), daysBefore: new(7), last: new(3), less: true},
		"no number any more":               {lastBefore: new(3), daysBefore: new(7), days: new(7), less: true},
		"days in place of the last one":    {lastBefore: new(1), days: new(7)},
		"days in place of the last two":    {lastBefore: new(2), days: new(7), less: true},
		"days as well as the last backups": {lastBefore: new(3), last: new(3), days: new(7)},
	} {
		t.Run(name, func(t *testing.T) {
			before := &models.OmBackupPolicyRule{KeepLast: tc.lastBefore, KeepDays: tc.daysBefore}
			assert.Equal(t, tc.less, keepsLess(&models.OmBackupPolicyRule{KeepLast: tc.last, KeepDays: tc.days}, before))
		})
	}
}

func TestPreviewBackupPolicyUpdate(t *testing.T) {
	t.Parallel()
	newTest := func(t *testing.T) (*clockTest, *omv1.UpdateBackupPolicyRequest) {
		t.Helper()
		c := newCleanupTest(t)
		c.keepLast(t, 4)
		for n := range 5 {
			c.taken(t, time.Duration(n+1)*day, nil)
		}
		rule := ruleInput(c.policy.GetRules()[0])
		rule.KeepLast = new(int32(2))
		return c, &omv1.UpdateBackupPolicyRequest{PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{rule}}
	}
	preview := func(t *testing.T, c *clockTest, update *omv1.UpdateBackupPolicyRequest) *omv1.PreviewBackupPolicyUpdateResponse {
		t.Helper()
		resp, err := c.svc.PreviewBackupPolicyUpdate(t.Context(), &omv1.PreviewBackupPolicyUpdateRequest{Update: update})
		require.NoError(t, err)
		return resp
	}

	t.Run("it counts what only the new rules delete, and changes nothing", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		before, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
		require.NoError(t, err)
		resp := preview(t, c, update)
		assert.Equal(t, int32(3), resp.GetTotalBackups(), "two now, and one more after the next good backup")
		require.Len(t, resp.GetClusters(), 1)
		assert.Equal(t, c.clusterID, resp.GetClusters()[0].GetClusterId())
		assert.NotEmpty(t, resp.GetClusters()[0].GetClusterName())
		assert.Equal(t, int32(3), resp.GetClusters()[0].GetBackups())
		assert.Equal(t, int32(2), resp.GetClusters()[0].GetBackupsNow(), "the newest one goes after the next good backup")
		assert.WithinDuration(t, time.Now().Add(-4*day), resp.GetClusters()[0].GetOldestAt().AsTime(), time.Minute)
		assert.WithinDuration(t, time.Now().Add(-2*day), resp.GetClusters()[0].GetNewestAt().AsTime(), time.Minute)
		after, err := c.svc.GetBackupPolicy(t.Context(), &omv1.GetBackupPolicyRequest{PolicyId: c.policy.GetPolicyId()})
		require.NoError(t, err)
		assert.Equal(t, before.String(), after.String())
	})

	t.Run("the change needs the same backups", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		_, err := c.svc.UpdateBackupPolicy(t.Context(), update)
		assertStatus(t, err, codes.FailedPrecondition, "this change deletes 3 backups, now or after the next good one, and not the ones confirmed; preview it again")
		update.ConfirmedDigest = preview(t, c, update).GetDigest()
		_, err = c.svc.db.Exec("UPDATE om_backups SET status = 'deleted', deleted_at = now() WHERE name = (SELECT max(name) FROM om_backups)")
		require.NoError(t, err)
		c.taken(t, 6*day, nil)
		c.keepLast(t, 5)
		_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
		assertStatus(t, err, codes.FailedPrecondition, "this change deletes 4 backups, now or after the next good one, and not the ones confirmed; preview it again")
		update.ConfirmedDigest = preview(t, c, update).GetDigest()
		resp, err := c.svc.UpdateBackupPolicy(t.Context(), update)
		require.NoError(t, err)
		assert.Equal(t, int32(2), resp.GetPolicy().GetRules()[0].GetKeepLast())
	})

	for name, change := range map[string]string{
		"has not seen since PBM was configured": "last_seen_at = now() - interval '1 hour'",
		"sees without its files":                "pbm_status = 'error'",
		"does not see":                          "status = 'missing'",
	} {
		t.Run("with a backup that PMM "+name+", the cluster asks instead of the change", func(t *testing.T) {
			t.Parallel()
			c, update := newTest(t)
			_, err := c.svc.db.Exec("UPDATE om_backups SET " + change + " WHERE name = (SELECT min(name) FROM om_backups)")
			require.NoError(t, err)
			c.pass(t, time.Now())
			require.Empty(t, c.deletes(t))
			assert.Empty(t, preview(t, c, update).GetDigest())
			_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
			require.NoError(t, err)
			c.pass(t, time.Now())
			assert.Empty(t, c.deletes(t))
			_, err = c.svc.db.Exec("UPDATE om_backups SET status = 'done', pbm_status = 'done', last_seen_at = $1", models.Now().Add(time.Second))
			require.NoError(t, err)
			c.pass(t, time.Now())
			assert.Empty(t, c.deletes(t), "nor when the backup is back")
			assert.Len(t, c.unconfirmed(t), 4)
		})
	}

	t.Run("one that keeps as much as before asks nobody", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		_, err := c.svc.db.Exec("UPDATE om_backups SET status = 'missing' WHERE name = (SELECT min(name) FROM om_backups)")
		require.NoError(t, err)
		update.Rules[0].KeepLast = new(int32(4))
		_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
		require.NoError(t, err)
		schedules, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
		require.NoError(t, err)
		assert.NotNil(t, schedules[c.ruleID].JudgedAt)
	})

	t.Run("with an old newest good backup, it names what goes after the next one", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.keepDays(t, 90)
		for _, age := range []int{60, 70, 80, 100, 155} {
			c.taken(t, time.Duration(age)*day, nil)
		}
		// This one goes with the old rule too.
		require.Len(t, c.goes(t), 1)
		rule := ruleInput(c.policy.GetRules()[0])
		rule.KeepLast, rule.KeepDays = nil, new(int32(75))
		update := &omv1.UpdateBackupPolicyRequest{PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{rule}}
		resp := preview(t, c, update)
		assert.Equal(t, int32(2), resp.GetTotalBackups())
		_, err := c.svc.UpdateBackupPolicy(t.Context(), update)
		assertStatus(t, err, codes.FailedPrecondition,
			"this change deletes 2 backups, now or after the next good one, and not the ones confirmed; preview it again")
		update.ConfirmedDigest = resp.GetDigest()
		_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
		require.NoError(t, err)
		assert.Len(t, c.goes(t), 1, "nothing more goes before the next good backup")
		c.taken(t, 0, nil)
		assert.Len(t, c.goes(t), 3)
	})

	t.Run("one whose manifest was not read counts as good", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		_, err := c.svc.db.Exec("DELETE FROM om_backup_manifests WHERE backup_id = (SELECT id FROM om_backups ORDER BY started_at DESC LIMIT 1)")
		require.NoError(t, err)
		assert.Equal(t, int32(4), preview(t, c, update).GetTotalBackups())
	})

	t.Run("what waits for a confirmation is not named", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		_, err := c.svc.db.Exec("UPDATE om_backups SET cleanup_unconfirmed = true WHERE name = (SELECT min(name) FROM om_backups)")
		require.NoError(t, err)
		assert.Equal(t, int32(3), preview(t, c, update).GetTotalBackups())
	})

	t.Run("one that keeps more asks nobody after an old good backup", func(t *testing.T) {
		t.Parallel()
		c := newCleanupTest(t)
		c.keepDays(t, 7)
		for _, age := range []int{60, 61, 62} {
			c.taken(t, time.Duration(age)*day, nil)
		}
		rule := ruleInput(c.policy.GetRules()[0])
		rule.KeepLast, rule.KeepDays = nil, new(int32(8))
		update := &omv1.UpdateBackupPolicyRequest{PolicyId: c.policy.GetPolicyId(), Version: 1, Rules: []*omv1.BackupPolicyRuleInput{rule}}
		assert.Zero(t, preview(t, c, update).GetTotalBackups())
		_, err := c.svc.UpdateBackupPolicy(t.Context(), update)
		require.NoError(t, err)
	})

	t.Run("a paused cluster is asked at the end of the pause", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		c.set(t, backupPausedKey, true)
		assert.Zero(t, preview(t, c, update).GetTotalBackups())
	})

	t.Run("a cluster with another policy does not", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		c.set(t, backupPolicyKey, backupPolicyNone)
		resp := preview(t, c, update)
		assert.Zero(t, resp.GetTotalBackups())
		assert.Empty(t, resp.GetClusters())
	})

	t.Run("a policy that is switched on asks later", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		_, err := c.svc.db.Exec("WITH off AS (DELETE FROM om_backup_schedules) UPDATE om_backup_policies SET enabled = false")
		require.NoError(t, err)
		update.Enabled = new(true)
		assert.Zero(t, preview(t, c, update).GetTotalBackups())
	})

	t.Run("a rule that goes deletes nothing", func(t *testing.T) {
		t.Parallel()
		c, update := newTest(t)
		update.Rules[0].RuleId = ""
		assert.Zero(t, preview(t, c, update).GetTotalBackups())
	})

	for name, tc := range map[string]struct {
		change func(*omv1.UpdateBackupPolicyRequest)
		err    error
	}{
		"a rule of another policy": {
			change: func(req *omv1.UpdateBackupPolicyRequest) { req.Rules[0].RuleId = uuid.NewString() },
			err:    status.Error(codes.InvalidArgument, "rule 'daily': rule_id is not a rule of this policy"),
		},
		"an older version": {
			change: func(req *omv1.UpdateBackupPolicyRequest) { req.Version = 7 },
			err:    status.Error(codes.Aborted, "the backup policy changed since it was read; read it again and repeat the change"),
		},
	} {
		t.Run("it refuses "+name+" as the change does", func(t *testing.T) {
			t.Parallel()
			c, update := newTest(t)
			tc.change(update)
			_, err := c.svc.PreviewBackupPolicyUpdate(t.Context(), &omv1.PreviewBackupPolicyUpdateRequest{Update: update})
			assert.Equal(t, tc.err, err)
			_, err = c.svc.UpdateBackupPolicy(t.Context(), update)
			assert.Equal(t, tc.err, err)
		})
	}
}

func TestOnlyAnAppliedConfigurationHasBackupsJudgedAgain(t *testing.T) {
	t.Parallel()
	c := newCleanupTest(t)
	judged := func() bool {
		schedules, err := models.ListOmBackupSchedulesOf(c.svc.db.Querier, c.clusterID)
		require.NoError(t, err)
		return schedules[c.ruleID].JudgedAt != nil
	}
	op := insertPbmOp(t, c.svc.db, c.pbmCluster, pbmConfigureKind, models.OmOperationRunning)
	configured := func(keys *pbmKeyPlan) {
		t.Helper()
		op.Params = encodeJSON(pbmParams{ClusterID: c.clusterID, Configure: &pbmConfigureParams{}, Keys: keys})
		runHook(t, c.svc.db, PbmConfigureKind(c.svc.settingsRegistry).OnSucceeded, op)
	}
	require.True(t, judged())
	configured(&pbmKeyPlan{Action: storageKeyPut, Check: true})
	assert.True(t, judged(), "a new key for the same storage")
	configured(&pbmKeyPlan{Action: storageKeyPut})
	assert.False(t, judged())
}

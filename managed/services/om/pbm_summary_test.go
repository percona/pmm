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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func TestBuildPbmSummaryReadMapsTheClusterRead(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberID := scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	clusterFacts := map[string]any{
		factPbmClusterState:       pbmStateRead,
		factPbmClusterStorageType: "s3",
		factPbmClusterBackupCount: float64(3),
		factPbmClusterReadAt:      now.Add(-time.Minute).Format(time.RFC3339Nano),
		factPbmClusterAgents: []any{
			map[string]any{"host": "host-a", "version": "2.17.0", "role": "primary", "ok": true},
		},
		factPbmClusterRunning:    map[string]any{"type": "backup", "status": "running", "name": "2026-12-09T13:47:28Z"},
		factPbmClusterPitr:       map[string]any{"conf": true, "run": false},
		factPbmClusterLastBackup: map[string]any{"name": "2026-12-10T00:00:00Z", "type": "logical", "status": "done"},
	}
	memberFacts := map[string]any{factPbmHostInstalled: true, factPbmHostPackageVersion: "2.17.0", factPbmHostUnitActive: "active"}
	reader := &fakeFactReader{
		facts: map[string]map[string]any{clusterID: clusterFacts, memberID: memberFacts},
		at:    map[string]time.Time{memberID: now.Add(-time.Minute)},
	}

	summary, reads, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Equal(t, []string{memberID}, reads.memberIDs, "the data members read")
	assert.Equal(t, map[string]time.Time{memberID: now.Add(-time.Minute)}, reads.readAt, "when each member was read")
	assert.Equal(t, pbmStateRead, summary.State)
	assert.Equal(t, "s3", summary.StorageType)
	assert.Equal(t, int32(3), summary.BackupCount)
	assert.False(t, summary.Stale)
	require.NotNil(t, summary.ReadAt)
	require.Len(t, summary.Agents, 1)
	assert.Equal(t, "primary", summary.Agents[0].Role)
	require.NotNil(t, summary.Running)
	assert.Equal(t, "backup", summary.Running.Type)
	assert.Equal(t, "2026-12-09T13:47:28Z", summary.Running.Name)
	require.NotNil(t, summary.Pitr)
	assert.True(t, summary.Pitr.Configured)
	require.NotNil(t, summary.LastBackup)
	assert.Equal(t, "done", summary.LastBackup.Status)
	require.Len(t, summary.Members, 1)
	assert.Equal(t, memberID, summary.Members[0].MemberId)
	assert.True(t, summary.Members[0].Installed)
	assert.True(t, summary.Members[0].Seen)
}

func TestBuildPbmSummaryMarksAStaleRead(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	clusterFacts := map[string]any{
		factPbmClusterState:  pbmStateRead,
		factPbmClusterReadAt: now.Add(-pbmStaleAfter - time.Minute).Format(time.RFC3339Nano),
	}
	reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: clusterFacts}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Equal(t, pbmStateRead, summary.State)
	assert.True(t, summary.Stale, "a read older than pbmStaleAfter is stale")
}

func TestBuildPbmSummaryLeavesOutWhatEndedAfterTheRead(t *testing.T) {
	t.Parallel()
	readAt := time.Now().UTC().Add(-3 * time.Minute)
	before, after := readAt.Add(-time.Second), readAt.Add(time.Second)
	stalled := encodeJSON([]string{backupWarningStalled})
	backup := map[string]any{"type": "backup", "name": testBackupName}
	deleting := map[string]any{"type": "delete"}
	listed := map[string]any{factPbmClusterSnapshots: []any{map[string]any{"name": "2026-12-10T13:47:28Z"}, map[string]any{"name": testBackupName}}}
	unlisted := map[string]any{factPbmClusterSnapshots: []any{map[string]any{"name": "2026-12-10T13:47:28Z"}}}
	cut := map[string]any{factPbmClusterSnapshots: listed[factPbmClusterSnapshots], factPbmClusterBackupsTruncated: true}
	for name, tc := range map[string]struct {
		running map[string]any
		record  models.OmBackup
		ended   bool
		list    map[string]any
	}{
		"a backup seen done after the read":          {backup, models.OmBackup{Status: models.OmBackupDone, LastSeenAt: &after}, true, nil},
		"a backup seen failed after the read":        {backup, models.OmBackup{Status: models.OmBackupFailed, LastSeenAt: &after}, true, nil},
		"a backup seen cancelled after the read":     {backup, models.OmBackup{Status: models.OmBackupCancelled, LastSeenAt: &after}, true, nil},
		"a backup deleted after the read":            {backup, models.OmBackup{Status: models.OmBackupDeleted, LastSeenAt: &before, DeletedAt: &after}, true, nil},
		"a delete of a backup the scan still listed": {deleting, models.OmBackup{Status: models.OmBackupDeleted, DeletedAt: &after}, true, listed},
		"a delete that began after PMM's ended while the scan ran": {
			deleting, models.OmBackup{Status: models.OmBackupDeleted, DeletedAt: &after}, false, unlisted,
		},
		"a delete with a list that was not read":       {deleting, models.OmBackup{Status: models.OmBackupDeleted, DeletedAt: &after}, false, nil},
		"a delete with a list that was cut":            {deleting, models.OmBackup{Status: models.OmBackupDeleted, DeletedAt: &after}, false, cut},
		"a backup seen done before the read":           {backup, models.OmBackup{Status: models.OmBackupDone, LastSeenAt: &before}, false, nil},
		"a backup last seen running":                   {backup, models.OmBackup{Status: models.OmBackupRunning, LastSeenAt: &after}, false, nil},
		"a backup PBM did not list":                    {backup, models.OmBackup{Status: models.OmBackupMissing, LastSeenAt: &after}, false, nil},
		"a stalled backup, which PBM may still finish": {backup, models.OmBackup{Status: models.OmBackupFailed, LastSeenAt: &after, Warnings: stalled}, false, nil},
		"another backup than the one seen done": {
			map[string]any{"type": "backup", "name": "2026-12-10T13:47:28Z"}, models.OmBackup{Status: models.OmBackupDone, LastSeenAt: &after}, false, nil,
		},
		"a backup PBM did not name": {map[string]any{"type": "backup"}, models.OmBackup{Status: models.OmBackupDone, LastSeenAt: &after}, false, nil},
		"a restore of a backup seen done": {
			map[string]any{"type": "restore", "name": testBackupName}, models.OmBackup{Status: models.OmBackupDone, LastSeenAt: &after}, false, nil,
		},
		"a delete that began after the last one ended": {
			deleting, models.OmBackup{Status: models.OmBackupDeleted, DeletedAt: &before}, false, listed,
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := parallelTestDB(t)
			clusterID := lockCluster(t, db.Querier)
			tc.record.ID, tc.record.ClusterID, tc.record.Name = uuid.NewString(), clusterID, testBackupName
			tc.record.BackupType, tc.record.Origin = backupTypeLogical, models.OmBackupFound
			require.NoError(t, db.Insert(&tc.record))
			facts := map[string]any{
				factPbmClusterState: pbmStateRead, factPbmClusterReadAt: readAt.Format(time.RFC3339Nano), factPbmClusterRunning: tc.running,
			}
			maps.Copy(facts, tc.list)
			reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: facts}}
			summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, time.Now())
			require.NoError(t, err)
			assert.Equal(t, tc.ended, summary.Running == nil)
		})
	}

	t.Run("counts no backup of another cluster", func(t *testing.T) {
		db := parallelTestDB(t)
		clusterID := lockCluster(t, db.Querier)
		require.NoError(t, db.Insert(&models.OmBackup{
			ID: uuid.NewString(), ClusterID: newOtherCluster(t, db, "other", models.OmClusterManaged), Name: testBackupName,
			BackupType: backupTypeLogical, Origin: models.OmBackupFound, Status: models.OmBackupDone, LastSeenAt: &after,
		}))
		ended, err := pbmRunningEnded(db.Querier, &omv1.PbmSummary{
			ClusterId: clusterID, ReadAt: timestamppb.New(readAt), Running: &omv1.PbmRunningOp{Type: "backup", Name: testBackupName},
		}, nil)
		require.NoError(t, err)
		assert.False(t, ended)
	})

	t.Run("fails when the records cannot be read", func(t *testing.T) {
		_, err := pbmRunningEnded(closedOmDB(t).Querier, &omv1.PbmSummary{
			ClusterId: "cluster-1", ReadAt: timestamppb.New(readAt), Running: &omv1.PbmRunningOp{Type: "backup", Name: testBackupName},
		}, nil)
		require.EqualError(t, err, "failed to read whether what PBM ran on cluster 'cluster-1' has ended: sql: database is closed")
	})
}

func TestPbmReasonSafe(t *testing.T) {
	assert.Equal(t, "auth_failed", pbmReasonSafe("auth_failed"))
	assert.Equal(t, "no_connection_string", pbmReasonSafe("no_connection_string"))
	assert.Empty(t, pbmReasonSafe(""))
	assert.Empty(t, pbmReasonSafe("cannot reach s3://prod-backups @ https://minio:9000"),
		"raw text that could quote a storage location is withheld")
	assert.Empty(t, pbmReasonSafe("https://minio:9000/bucket"))
	assert.Empty(t, pbmReasonSafe("Auth Failed"), "only bare lowercase identifiers pass")
}

func TestBuildPbmSummaryWithholdsUnsafeReasons(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberID := scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	leak := "cannot reach s3://prod-backups @ https://minio:9000"
	clusterFacts := map[string]any{factPbmClusterState: pbmStateUnreadable, factPbmClusterReason: leak}
	memberFacts := map[string]any{factPbmHostInstalled: true, factPbmHostReadReason: leak}
	reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: clusterFacts, memberID: memberFacts}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Empty(t, summary.Reason, "a cluster reason that is not a bare code is withheld")
	require.Len(t, summary.Members, 1)
	assert.Nil(t, summary.Members[0].ReadReason, "an unsafe host read reason is withheld")
}

func TestBuildPbmSummaryUnreadableCarriesTheReason(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	clusterFacts := map[string]any{factPbmClusterState: pbmStateUnreadable, factPbmClusterReason: "no_connection_string"}
	reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: clusterFacts}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Equal(t, pbmStateUnreadable, summary.State)
	assert.Equal(t, "no_connection_string", summary.Reason)
	assert.Empty(t, summary.StorageType, "an unreadable cluster exposes no read fields")
}

func TestBuildPbmSummaryNotInstalledWhenNoMemberHasTheAgent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberA := scanMember(t, db, clusterID, uuid.New().String())
	memberB := scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	notInstalled := map[string]any{factPbmHostInstalled: false}
	reader := &fakeFactReader{facts: map[string]map[string]any{memberA: notInstalled, memberB: notInstalled}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Equal(t, pbmStateNotInstalled, summary.State)
}

func TestBuildPbmSummaryNotInstalledOverAnOlderRead(t *testing.T) {
	t.Parallel()
	for _, clusterFacts := range []map[string]any{
		{factPbmClusterState: pbmStateNotConfigured},
		{factPbmClusterState: pbmStateUnreadable, factPbmClusterReason: "no_connection_string"},
		{factPbmClusterState: pbmStateRead, factPbmClusterStorageType: "filesystem"},
	} {
		t.Run(factString(clusterFacts, factPbmClusterState), func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			clusterID := lockCluster(t, db.Querier)
			memberA := scanMember(t, db, clusterID, uuid.New().String())
			memberB := scanMember(t, db, clusterID, uuid.New().String())

			notInstalled := map[string]any{factPbmHostInstalled: false}
			reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: clusterFacts, memberA: notInstalled, memberB: notInstalled}}

			summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, time.Now())
			require.NoError(t, err)
			assert.Equal(t, pbmStateNotInstalled, summary.State, "a read cannot be current once no member runs the agent")
			assert.Empty(t, summary.Reason)
			assert.Empty(t, summary.StorageType)
		})
	}
}

func TestBuildPbmSummaryNeedsEveryMemberToReportNoAgent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		clusterFacts map[string]any
		want         string
	}{
		{name: "a cluster read stands", clusterFacts: map[string]any{factPbmClusterState: pbmStateRead}, want: pbmStateRead},
		{name: "without a read the state is unknown", want: pbmStateUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			clusterID := lockCluster(t, db.Querier)
			unreported := scanMember(t, db, clusterID, uuid.New().String())
			memberB := scanMember(t, db, clusterID, uuid.New().String())
			memberC := scanMember(t, db, clusterID, uuid.New().String())

			notInstalled := map[string]any{factPbmHostInstalled: false}
			reader := &fakeFactReader{facts: map[string]map[string]any{
				unreported: {factPbmHostUnitActive: "inactive"}, memberB: notInstalled, memberC: notInstalled,
			}}
			if tc.clusterFacts != nil {
				reader.facts[clusterID] = tc.clusterFacts
			}

			summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, time.Now())
			require.NoError(t, err)
			assert.Equal(t, tc.want, summary.State, "a member whose facts lack the agent fact has not reported no agent")
		})
	}
}

func TestBuildPbmSummaryKeepsTheReadWithoutDataMembers(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	arbiter := scanMember(t, db, clusterID, uuid.New().String())
	_, err := db.Exec("UPDATE om_cluster_members SET is_arbiter = true WHERE id = $1", arbiter)
	require.NoError(t, err)

	reader := &fakeFactReader{facts: map[string]map[string]any{clusterID: {factPbmClusterState: pbmStateRead}}}

	summary, reads, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, time.Now())
	require.NoError(t, err)
	assert.Equal(t, pbmStateRead, summary.State, "an arbiter-only cluster is not read as having no agent")
	assert.Empty(t, reads.memberIDs, "an arbiter is not a data member")
}

func TestBuildPbmSummaryUnknownWhenAMemberLacksFacts(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberA := scanMember(t, db, clusterID, uuid.New().String())
	scanMember(t, db, clusterID, uuid.New().String())
	now := time.Now()

	reader := &fakeFactReader{facts: map[string]map[string]any{memberA: {factPbmHostInstalled: false}}}

	summary, _, err := buildPbmSummary(t.Context(), reader, db.Querier, clusterID, now)
	require.NoError(t, err)
	assert.Equal(t, pbmStateUnknown, summary.State, "a member with no facts leaves the state unknown")
}

func TestListClusterPbmSummariesCoversManagedClusters(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	l := logrus.WithField("test", t.Name())
	managed := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	memberID := scanMember(t, db, managed, uuid.New().String())

	clusterFacts := map[string]any{factPbmClusterState: pbmStateNotConfigured}
	memberFacts := map[string]any{factPbmHostInstalled: true, factPbmHostUnitActive: "active"}
	reader := &fakeFactReader{facts: map[string]map[string]any{managed: clusterFacts, memberID: memberFacts}}

	svc := New(db, nil, nil, l)
	svc.pbmFactReader = reader

	resp, err := svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{})
	require.NoError(t, err)
	require.Len(t, resp.Summaries, 1)
	assert.Equal(t, managed, resp.Summaries[0].ClusterId)
	assert.Equal(t, pbmStateNotConfigured, resp.Summaries[0].State)
}

func TestListClusterPbmSummariesIsolatesAFailedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	l := logrus.WithField("test", t.Name())
	good := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	bad := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	scanMember(t, db, good, uuid.New().String())
	scanMember(t, db, bad, uuid.New().String())

	reader := &fakeFactReader{
		facts: map[string]map[string]any{good: {factPbmClusterState: pbmStateNotConfigured}},
		errs:  map[string]error{bad: assert.AnError},
	}
	svc := New(db, nil, nil, l)
	svc.pbmFactReader = reader

	resp, err := svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{})
	require.NoError(t, err, "one cluster's read failure does not fail the whole fleet")
	require.Len(t, resp.Summaries, 2)
	states := map[string]string{}
	for _, summary := range resp.Summaries {
		states[summary.ClusterId] = summary.State
	}
	assert.Equal(t, pbmStateNotConfigured, states[good])
	assert.Equal(t, pbmStateUnknown, states[bad], "a failed read degrades to unknown, not a whole-list error")
}

func TestListClusterPbmSummariesWithoutAReaderFails(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	l := logrus.WithField("test", t.Name())
	svc := New(db, nil, nil, l)

	_, err := svc.ListClusterPbmSummaries(t.Context(), &omv1.ListClusterPbmSummariesRequest{})
	require.ErrorContains(t, err, "the backup fact reader is not wired")
}

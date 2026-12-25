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
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeClusterScanRequester struct {
	clusters   []string
	profile    string
	pbmReaders map[string]string
	err        error
}

func (f *fakeClusterScanRequester) RequestClusterScan(_ context.Context, clusterID, profile, _, pbmReader string) error {
	f.clusters = append(f.clusters, clusterID)
	f.profile = profile
	if pbmReader != "" {
		if f.pbmReaders == nil {
			f.pbmReaders = map[string]string{}
		}
		f.pbmReaders[clusterID] = pbmReader
	}
	return f.err
}

func clusterWithStatus(t *testing.T, q *reform.Querier, status models.OmClusterStatus) string {
	t.Helper()
	c := &models.OmCluster{
		ID: uuid.New().String(), Name: "rs0", Kind: models.OmClusterReplicaSet,
		Origin: models.OmClusterInstalled, Status: status, CreatedBy: "t",
	}
	require.NoError(t, q.Insert(c))
	return c.ID
}

func TestWithScanSchedulerComposition(t *testing.T) {
	db := lockTestDB(t)
	l := logrus.WithField("test", t.Name())

	off := New(db, nil, nil, l).WithScanScheduler("", "")
	assert.Nil(t, off.scanScheduler, "an empty Extensions URL leaves managed scans off")
	off.RunScanScheduler(t.Context())

	on := New(db, nil, nil, l).WithScanScheduler("http://extensions.test", "token")
	require.NotNil(t, on.scanScheduler, "a configured Extensions URL composes the scheduler")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	on.RunScanScheduler(ctx)
}

func TestScanSchedulerRequestsManagedClustersOnly(t *testing.T) {
	db := lockTestDB(t)
	managedA := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	managedB := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	clusterWithStatus(t, db.Querier, models.OmClusterMonitored)

	fake := &fakeClusterScanRequester{}
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), fake)
	scheduler.Tick(t.Context())

	assert.ElementsMatch(t, []string{managedA, managedB}, fake.clusters)
	assert.Equal(t, scanProfileManaged, fake.profile)
}

func TestReconcileMemberArbiters(t *testing.T) {
	db := lockTestDB(t)
	clusterID := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	opID := uuid.New().String()
	require.NoError(t, db.Insert(&models.OmOperation{
		ID: opID, Kind: importKind, KindVersion: 1, ClusterID: &clusterID,
		Status: models.OmOperationSucceeded, Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
	}))
	rs := &models.OmReplicaSet{ID: uuid.New().String(), ClusterID: clusterID, Name: "rs0", Role: models.OmReplicaSetRolePlain}
	require.NoError(t, db.Insert(rs))

	data := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rs.ID, Process: models.OmMemberMongod,
		Host: "node00", RSMemberID: new(int32), State: models.OmMemberAccepted, AddedByOperation: opID,
	}
	arbiterMemberID := int32(1)
	arbiter := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rs.ID, Process: models.OmMemberMongod,
		Host: "node01", RSMemberID: &arbiterMemberID, State: models.OmMemberAccepted, AddedByOperation: opID,
	}
	require.NoError(t, db.Insert(data))
	require.NoError(t, db.Insert(arbiter))

	reader := &fakeFactReader{facts: map[string]map[string]any{
		data.ID:    {"database.is_arbiter": false},
		arbiter.ID: {"database.is_arbiter": true},
	}}
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{}).WithReader(reader)

	scheduler.Tick(t.Context())

	var isArbiter bool
	require.NoError(t, db.QueryRow("SELECT is_arbiter FROM om_cluster_members WHERE id = $1", arbiter.ID).Scan(&isArbiter))
	assert.True(t, isArbiter, "the arbiter member is flagged from its managed-scan facts")
	require.NoError(t, db.QueryRow("SELECT is_arbiter FROM om_cluster_members WHERE id = $1", data.ID).Scan(&isArbiter))
	assert.False(t, isArbiter, "a data-bearing member is not flagged")
}

// cappedScanRequester accepts a scan only while fewer than slots are open, as PMM Extensions does.
type cappedScanRequester struct {
	slots int
	open  []string
	// stuck are clusters whose own scans never end, so they are refused whatever is open.
	stuck    []string
	accepted []string
	asked    int
	keys     []string
	onAccept func()
}

func (c *cappedScanRequester) RequestClusterScan(_ context.Context, clusterID, _, key, _ string) error {
	c.asked++
	c.keys = append(c.keys, key)
	if slices.Contains(c.stuck, clusterID) || len(c.open) >= c.slots {
		return fmt.Errorf("failed to request managed scan: %w", status.Error(codes.Aborted, "2 scans are open"))
	}
	c.open = append(c.open, clusterID)
	c.accepted = append(c.accepted, clusterID)
	if c.onAccept != nil {
		c.onAccept()
	}
	return nil
}

func TestScanSchedulerScansEveryClusterInTurn(t *testing.T) {
	db := lockTestDB(t)
	clusters := make([]string, 0, 6)
	for range 6 {
		clusters = append(clusters, clusterWithStatus(t, db.Querier, models.OmClusterManaged))
	}
	capped := &cappedScanRequester{slots: 2}
	l := logrus.WithField("test", t.Name())

	t.Run("a third of the clusters each tick", func(t *testing.T) {
		scheduler := NewScanScheduler(db, l, capped)
		for range 6 {
			capped.open = nil
			scheduler.Tick(t.Context())
		}
		require.Len(t, capped.accepted, 12)
		assert.ElementsMatch(t, clusters, capped.accepted[:6], "every cluster is scanned once in three ticks")
		assert.Equal(t, capped.accepted[:6], capped.accepted[6:], "the turns repeat in the same order")
	})

	t.Run("a new leader reaches every cluster too", func(t *testing.T) {
		capped.accepted = nil
		scheduler := NewScanScheduler(db, l, capped)
		for range 3 {
			capped.open = nil
			scheduler.Tick(t.Context())
		}
		assert.ElementsMatch(t, clusters, capped.accepted)
	})
}

func TestScanSchedulerRetriesRefusedScans(t *testing.T) {
	setup := func(t *testing.T, count int) (*ScanScheduler, *cappedScanRequester, []string) {
		t.Helper()
		db := lockTestDB(t)
		clusters := make([]string, 0, count)
		for range count {
			clusters = append(clusters, clusterWithStatus(t, db.Querier, models.OmClusterManaged))
		}
		capped := &cappedScanRequester{slots: 1}
		return NewScanScheduler(db, logrus.WithField("test", t.Name()), capped), capped, clusters
	}

	t.Run("in order, up to the second refusal, once per window", func(t *testing.T) {
		scheduler, capped, clusters := setup(t, 4)
		scheduler.Tick(t.Context())
		require.Len(t, capped.accepted, 1)
		waiting := slices.Clone(scheduler.refused)
		require.Len(t, waiting, 3)

		capped.asked = 0
		scheduler.retryRefused(t.Context())
		assert.Equal(t, 2, capped.asked, "a busy PMM Extensions is asked twice")
		waiting = []string{waiting[0], waiting[2], waiting[1]}
		assert.Equal(t, waiting, scheduler.refused, "the longest unscanned stays first, the other one asked for goes last")

		for range 3 {
			capped.open = nil
			scheduler.retryRefused(t.Context())
		}
		assert.Equal(t, waiting[0], capped.accepted[1])
		assert.ElementsMatch(t, clusters, capped.accepted)
		assert.Empty(t, scheduler.refused)
		for _, key := range capped.keys {
			assert.True(t, strings.HasSuffix(key, fmt.Sprintf(":%d", scheduler.window)), "a retry is keyed to the tick's window")
		}
	})

	t.Run("past clusters whose own scans are still open", func(t *testing.T) {
		scheduler, capped, clusters := setup(t, 6)
		capped.slots = 0
		scheduler.Tick(t.Context())
		require.Len(t, scheduler.refused, 6)

		capped.slots, capped.stuck = 6, slices.Clone(scheduler.refused[:3])
		for range 3 {
			scheduler.retryRefused(t.Context())
		}
		others := slices.DeleteFunc(slices.Clone(clusters), func(id string) bool { return slices.Contains(capped.stuck, id) })
		assert.ElementsMatch(t, others, capped.accepted)
		assert.ElementsMatch(t, capped.stuck, scheduler.refused)
	})

	t.Run("not for a cluster no longer managed", func(t *testing.T) {
		scheduler, capped, _ := setup(t, 2)
		scheduler.Tick(t.Context())
		_, err := scheduler.db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", string(models.OmClusterMonitored), scheduler.refused[0])
		require.NoError(t, err)
		capped.open, capped.asked = nil, 0
		scheduler.retryRefused(t.Context())
		assert.Zero(t, capped.asked)
		assert.Empty(t, scheduler.refused)
	})

	t.Run("not after losing the leadership", func(t *testing.T) {
		scheduler, capped, _ := setup(t, 2)
		scheduler.Tick(t.Context())
		scheduler.WithLeader(fakeHA{leader: false})
		capped.open, capped.asked = nil, 0
		scheduler.retryRefused(t.Context())
		assert.Zero(t, capped.asked)
		assert.Empty(t, scheduler.refused)
		assert.Empty(t, scheduler.turns, "a wait counted under an earlier leadership is forgotten")
	})

	t.Run("nor on a tick after losing it", func(t *testing.T) {
		scheduler, _, _ := setup(t, 2)
		scheduler.Tick(t.Context())
		require.NotEmpty(t, scheduler.turns)
		scheduler.WithLeader(fakeHA{leader: false})
		scheduler.Tick(t.Context())
		assert.Empty(t, scheduler.turns)
	})

	t.Run("from the loop, sooner than the next tick", func(t *testing.T) {
		scheduler, capped, clusters := setup(t, 2)
		scheduler.WithInterval(time.Hour)
		scheduler.retry = time.Millisecond
		scheduler.Tick(t.Context())
		capped.open = nil
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		done := make(chan struct{})
		capped.onAccept = cancel
		go func() {
			defer close(done)
			scheduler.Run(ctx)
		}()
		<-done
		assert.ElementsMatch(t, clusters, capped.accepted)
	})
}

func TestScanSchedulerKeepsTheChosenReaderForARetry(t *testing.T) {
	db := lockTestDB(t)
	clusterID := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	svc := uuid.New().String()
	memberID := scanMember(t, db, clusterID, svc)
	reader := &fakeFactReader{facts: map[string]map[string]any{memberID: {factPbmHostInstalled: true}}}
	requester := &fakeClusterScanRequester{err: status.Error(codes.Aborted, "refused")}
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), requester).WithReader(reader)
	scheduler.Tick(t.Context())

	reader.facts = nil
	requester.pbmReaders, requester.err = nil, nil
	scheduler.retryRefused(t.Context())
	assert.Equal(t, memberHost(svc), requester.pbmReaders[clusterID], "the retry reads through the member the tick chose")
	assert.Contains(t, scheduler.pbmReserved, clusterID)
}

func TestScanSchedulerWarnsOnceAboutAnOverdueCluster(t *testing.T) {
	db := lockTestDB(t)
	clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	logger, hook := logrustest.NewNullLogger()
	fake := &fakeClusterScanRequester{err: status.Error(codes.Aborted, "refused")}
	now := time.Now()
	scheduler := NewScanScheduler(db, logrus.NewEntry(logger), fake)
	scheduler.now = func() time.Time { return now }

	scheduler.Tick(t.Context())
	now = now.Add(overdueIntervals*defaultScanInterval - time.Second)
	scheduler.Tick(t.Context())
	assert.Empty(t, hook.AllEntries())

	now = now.Add(time.Second)
	scheduler.Tick(t.Context())
	scheduler.Tick(t.Context())
	require.Len(t, hook.AllEntries(), 1)
	assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
	assert.Equal(t, "managed cluster has waited long for a scan; its facts are out of date", hook.LastEntry().Message)

	fake.err = nil
	scheduler.Tick(t.Context())
	fake.err = status.Error(codes.Aborted, "refused")
	scheduler.Tick(t.Context())
	assert.Len(t, hook.AllEntries(), 1, "an accepted scan starts the wait again")
}

func TestScanSchedulerAllowsALongerWaitOnALargeEstate(t *testing.T) {
	const clusters = 24
	db := lockTestDB(t)
	for range clusters {
		clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	}
	logger, hook := logrustest.NewNullLogger()
	now := time.Now()
	scheduler := NewScanScheduler(db, logrus.NewEntry(logger), &fakeClusterScanRequester{err: status.Error(codes.Aborted, "refused")})
	scheduler.now = func() time.Time { return now }

	scheduler.Tick(t.Context())
	now = now.Add(clusters*overdueIntervalsPerCluster*defaultScanInterval - time.Second)
	scheduler.Tick(t.Context())
	assert.Empty(t, hook.AllEntries())

	now = now.Add(time.Second)
	scheduler.Tick(t.Context())
	assert.Len(t, hook.AllEntries(), clusters)
}

func TestScanSchedulerForgetsUnmanagedClusters(t *testing.T) {
	db := lockTestDB(t)
	kept := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	released := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{})
	scheduler.Tick(t.Context())
	require.Contains(t, scheduler.turns, released)

	_, err := db.Exec("UPDATE om_clusters SET status = $1 WHERE id = $2", string(models.OmClusterMonitored), released)
	require.NoError(t, err)
	scheduler.Tick(t.Context())

	assert.Contains(t, scheduler.turns, kept)
	assert.NotContains(t, scheduler.turns, released)
}

func TestScanSchedulerLogsARefusedScan(t *testing.T) {
	for name, tc := range map[string]struct {
		code    codes.Code
		level   logrus.Level
		message string
	}{
		"yielding":    {codes.Aborted, logrus.DebugLevel, "managed scan yields to the open ones"},
		"unavailable": {codes.Unavailable, logrus.WarnLevel, "failed to request managed scan"},
	} {
		t.Run(name, func(t *testing.T) {
			db := lockTestDB(t)
			clusterID := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
			logger, hook := logrustest.NewNullLogger()
			logger.SetLevel(logrus.DebugLevel)
			fake := &fakeClusterScanRequester{err: status.Error(tc.code, "refused")}

			scheduler := NewScanScheduler(db, logrus.NewEntry(logger), fake)
			scheduler.Tick(t.Context())

			require.Len(t, hook.AllEntries(), 1)
			assert.Equal(t, tc.level, hook.LastEntry().Level)
			assert.Equal(t, tc.message, hook.LastEntry().Message)
			assert.Equal(t, clusterID, hook.LastEntry().Data["cluster_id"])
			assert.Zero(t, scheduler.turns[clusterID].accepted)
		})
	}
}

func TestScanSchedulerNonLeaderDoesNothing(t *testing.T) {
	db := lockTestDB(t)
	clusterWithStatus(t, db.Querier, models.OmClusterManaged)

	fake := &fakeClusterScanRequester{}
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), fake).
		WithLeader(fakeHA{leader: false, leaderID: "node-b"})
	scheduler.Tick(t.Context())

	assert.Empty(t, fake.clusters)
}

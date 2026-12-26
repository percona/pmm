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
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	marked := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &rs.ID, Process: models.OmMemberMongod,
		Host: "node02", RSMemberID: new(int32(2)), IsArbiter: true, State: models.OmMemberAccepted, AddedByOperation: opID,
	}
	require.NoError(t, db.Insert(marked))

	reader := &fakeFactReader{facts: map[string]map[string]any{
		data.ID:    {"database.is_arbiter": nil, "database.set_name": "rs0"},
		arbiter.ID: {"database.is_arbiter": true, "database.set_name": "rs0"},
		marked.ID:  {"database.is_arbiter": nil, "database.set_name": "rs0"},
	}}
	scheduler := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{}).WithReader(reader)

	scheduler.Tick(t.Context())

	var isArbiter bool
	require.NoError(t, db.QueryRow("SELECT is_arbiter FROM om_cluster_members WHERE id = $1", arbiter.ID).Scan(&isArbiter))
	assert.True(t, isArbiter, "the arbiter member is flagged from its managed-scan facts")
	require.NoError(t, db.QueryRow("SELECT is_arbiter FROM om_cluster_members WHERE id = $1", data.ID).Scan(&isArbiter))
	assert.False(t, isArbiter, "a data-bearing member is not flagged")
	require.NoError(t, db.QueryRow("SELECT is_arbiter FROM om_cluster_members WHERE id = $1", marked.ID).Scan(&isArbiter))
	assert.False(t, isArbiter, "a data-bearing member recorded as an arbiter is corrected")
}

func TestReportedArbiter(t *testing.T) {
	for name, tc := range map[string]struct {
		facts   map[string]any
		arbiter bool
		known   bool
	}{
		"an arbiter":                    {map[string]any{"database.is_arbiter": true, "database.set_name": "rs0"}, true, true},
		"a data member":                 {map[string]any{"database.is_arbiter": nil, "database.set_name": "rs0"}, false, true},
		"an unanswered hello":           {map[string]any{"database.is_arbiter": nil, "database.set_name": nil}, false, false},
		"a host read without a service": {map[string]any{factAgentElevation: elevationRoot}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			arbiter, known := reportedArbiter(tc.facts)
			assert.Equal(t, tc.arbiter, arbiter)
			assert.Equal(t, tc.known, known)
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

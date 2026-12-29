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

	"github.com/percona/pmm/managed/models"
)

func memberHost(serviceID string) string {
	return "host-" + serviceID
}

// tickReader runs a tick after which the next read is due again, and returns the reader the tick asked, if any.
func (r *pbmReaderTest) tickReader(t *testing.T) string {
	t.Helper()
	r.requester.pbmReaders = nil
	r.scheduler.Tick(t.Context())
	if ask := r.scheduler.pbmAsked[r.clusterID]; ask != nil {
		ask.at = ask.at.Add(-pbmReadInterval)
	}
	return r.requester.pbmReaders[r.clusterID]
}

// answers stores the facts of a scan at a time that these members answered.
func (r *pbmReaderTest) answers(at time.Time, members ...int) {
	for _, i := range members {
		r.facts.facts[r.members[i]] = map[string]any{factPbmHostInstalled: true}
		r.facts.at[r.members[i]] = at
	}
}

// read stores a read of the cluster's backup state by a member.
func (r *pbmReaderTest) read(at time.Time, state string, member int) {
	r.facts.facts[r.clusterID] = map[string]any{
		factPbmClusterState: state, factPbmClusterReader: r.hosts[member], factPbmClusterAttemptedAt: at.UTC().Format(time.RFC3339Nano),
	}
}

type pbmReaderTest struct {
	scheduler *ScanScheduler
	requester *fakeClusterScanRequester
	facts     *fakeFactReader
	clusterID string
	// members and hosts are the cluster's members in the order the scheduler goes through them.
	members, hosts []string
}

func newPbmReaderTest(t *testing.T) *pbmReaderTest {
	t.Helper()
	db := parallelTestDB(t)
	r := &pbmReaderTest{
		clusterID: clusterWithStatus(t, db.Querier, models.OmClusterManaged),
		facts:     &fakeFactReader{facts: map[string]map[string]any{}, at: map[string]time.Time{}},
		requester: &fakeClusterScanRequester{},
	}
	hosts := make(map[string]string)
	for range 3 {
		service := uuid.New().String()
		member := scanMember(t, db, r.clusterID, service)
		hosts[member] = memberHost(service)
	}
	r.members = slices.Sorted(maps.Keys(hosts))
	for _, member := range r.members {
		r.hosts = append(r.hosts, hosts[member])
	}
	r.scheduler = NewScanScheduler(db, logrus.WithField("test", t.Name()), r.requester).WithReader(r.facts)
	return r
}

func TestPbmReaderIsAMemberThatCanRead(t *testing.T) {
	t.Parallel()
	r := newPbmReaderTest(t)
	assert.Empty(t, r.tickReader(t), "no member has facts")
	r.answers(time.Now(), 0, 1, 2)
	r.facts.facts[r.members[0]][factPbmHostInstalled] = false
	r.facts.facts[r.members[1]][factPbmHostReadReason] = "no_connection_string"
	assert.Equal(t, r.hosts[2], r.tickReader(t))
}

func TestPbmReaderStaysWhileItReads(t *testing.T) {
	t.Parallel()
	r := newPbmReaderTest(t)
	at := time.Now()
	r.answers(at, 0, 1, 2)
	r.read(at, pbmStateRead, 1)
	assert.Equal(t, r.hosts[1], r.tickReader(t))
	r.answers(at.Add(time.Minute), 0, 1, 2)
	r.read(at.Add(time.Minute), pbmStateRead, 1)
	assert.Equal(t, r.hosts[1], r.tickReader(t))
}

func TestPbmReaderYields(t *testing.T) {
	t.Parallel()
	at := time.Now()
	next := at.Add(time.Minute)
	for name, tc := range map[string]struct {
		// change is what happens after the first member was asked.
		change func(*pbmReaderTest)
		want   int
	}{
		"to the next one after a read that failed": {
			change: func(r *pbmReaderTest) { r.answers(next, 0, 1, 2); r.read(next, pbmStateUnreadable, 0) }, want: 1,
		},
		"to one that is there when it is absent":        {change: func(r *pbmReaderTest) { r.answers(next, 2) }, want: 2},
		"when it answers scans but never brings a read": {change: func(r *pbmReaderTest) { r.answers(next, 0, 1, 2) }, want: 1},
		"not while no member answers":                   {change: func(*pbmReaderTest) {}, want: 0},
		"not when it is the only one there after a read that failed": {
			change: func(r *pbmReaderTest) { r.answers(next, 0); r.read(next, pbmStateUnreadable, 0) }, want: 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newPbmReaderTest(t)
			r.answers(at, 0, 1, 2)
			r.read(at, pbmStateRead, 0)
			assert.Equal(t, r.hosts[0], r.tickReader(t))
			tc.change(r)
			assert.Equal(t, r.hosts[tc.want], r.tickReader(t))
			assert.Equal(t, r.hosts[tc.want], r.tickReader(t), "it stays there while nothing else happens")
		})
	}
}

func TestPbmReaderAfterARestart(t *testing.T) {
	t.Parallel()
	r := newPbmReaderTest(t)
	at := time.Now()
	r.answers(at, 0, 1, 2)
	r.read(at, pbmStateRead, 0)
	r.answers(at.Add(time.Minute), 1, 2)
	assert.Equal(t, r.hosts[1], r.tickReader(t), "the member that read last missed the last scan")
}

func TestPbmReaderIsAskedOncePerInterval(t *testing.T) {
	t.Parallel()
	r := newPbmReaderTest(t)
	r.answers(time.Now(), 0, 1, 2)
	r.requester.err = assert.AnError
	r.scheduler.Tick(t.Context())
	assert.Equal(t, r.hosts[0], r.requester.pbmReaders[r.clusterID])
	assert.Empty(t, r.scheduler.pbmAsked, "a request that failed asked nobody")

	r.requester.err, r.requester.pbmReaders = nil, nil
	r.scheduler.Tick(t.Context())
	assert.Equal(t, r.hosts[0], r.requester.pbmReaders[r.clusterID])
	r.requester.pbmReaders = nil
	r.scheduler.Tick(t.Context())
	assert.Empty(t, r.requester.pbmReaders[r.clusterID])

	r.scheduler.pbmAsked["no longer managed"] = &pbmAsk{}
	r.scheduler.Tick(t.Context())
	assert.NotContains(t, r.scheduler.pbmAsked, "no longer managed")
	assert.Contains(t, r.scheduler.pbmAsked, r.clusterID)
}

func TestPbmReaderOffWithoutFacts(t *testing.T) {
	t.Parallel()
	r := newPbmReaderTest(t)
	r.scheduler.reader = nil
	assert.Empty(t, r.tickReader(t))
}

func TestPbmReaderIsAskedAtOnceAfterAFailure(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		kind   string
		status models.OmStepStatus
		ago    time.Duration
		want   bool
	}{
		"of a backup":               {kind: backupRunKind, status: models.OmStepFailed, want: true},
		"of a delete":               {kind: backupDeleteKind, status: models.OmStepFailed, want: true},
		"of a restore":              {kind: restoreRunKind, status: models.OmStepFailed, want: true},
		"not before the last read":  {kind: backupRunKind, status: models.OmStepFailed, ago: time.Minute},
		"not after one that worked": {kind: backupRunKind, status: models.OmStepSucceeded},
		"not of an install":         {kind: pbmInstallKind, status: models.OmStepFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newPbmReaderTest(t)
			r.answers(time.Now(), 0, 1, 2)
			asked := func() string {
				r.requester.pbmReaders = nil
				r.scheduler.Tick(t.Context())
				return r.requester.pbmReaders[r.clusterID]
			}
			require.NotEmpty(t, asked())
			for _, clusterID := range []string{lockCluster(t, r.scheduler.db.Querier), r.clusterID} {
				replicaSet := &models.OmReplicaSet{ID: uuid.NewString(), ClusterID: clusterID, Name: "backed-up", Role: models.OmReplicaSetRolePlain}
				require.NoError(t, r.scheduler.db.Insert(replicaSet))
				op := &models.OmOperation{
					ID: uuid.NewString(), Kind: tc.kind, KindVersion: 1, ClusterID: &clusterID, Status: models.OmOperationFailed, Version: 1,
					ParamsRevision: 1, Trigger: models.OmTriggerUser, Principal: []byte(`{}`),
					Params: encodeJSON(pbmParams{ReplicaSetID: replicaSet.ID}), ErrorFields: []byte("{}"),
				}
				require.NoError(t, r.scheduler.db.Insert(op))
				require.Empty(t, asked(), "nothing ended on the cluster yet")
				step := insertStepResult(t, r.scheduler.db, op, backupObserveStep, tc.status, pbmStepRef{})
				_, err := r.scheduler.db.Exec("UPDATE om_operation_steps SET finished_at = $1 WHERE id = $2", time.Now().Add(-tc.ago), step)
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, asked() != "")
			assert.Empty(t, asked(), "one read is enough")
		})
	}
}

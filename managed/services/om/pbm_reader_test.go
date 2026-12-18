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
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func schedulerWithReader(t *testing.T, db *reform.DB, reader factObservationReader) *ScanScheduler {
	t.Helper()
	s := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{})
	return s.WithReader(reader)
}

func memberHost(serviceID string) string {
	return "host-" + serviceID
}

func TestChoosePbmReaderPrefersAnEligibleMember(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	svcA := uuid.New().String()
	memberA := scanMember(t, db, clusterID, svcA)
	memberB := scanMember(t, db, clusterID, uuid.New().String())

	reader := &fakeFactReader{facts: map[string]map[string]any{
		memberA: {factPbmHostInstalled: true},
		memberB: {factPbmHostInstalled: true, factPbmHostReadReason: "no_connection_string"},
	}}
	s := schedulerWithReader(t, db, reader)

	assert.Equal(t, memberHost(svcA), s.choosePbmReader(t.Context(), clusterID), "a member with a read reason is not eligible")
}

func TestChoosePbmReaderEmptyWhenNoneEligible(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberA := scanMember(t, db, clusterID, uuid.New().String())

	reader := &fakeFactReader{facts: map[string]map[string]any{memberA: {factPbmHostInstalled: false}}}
	s := schedulerWithReader(t, db, reader)

	assert.Empty(t, s.choosePbmReader(t.Context(), clusterID))
}

func TestChoosePbmReaderRotatesAfterAFailedRead(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	svcA := uuid.New().String()
	svcB := uuid.New().String()
	memberA := scanMember(t, db, clusterID, svcA)
	memberB := scanMember(t, db, clusterID, svcB)

	reader := &fakeFactReader{facts: map[string]map[string]any{
		memberA: {factPbmHostInstalled: true},
		memberB: {factPbmHostInstalled: true},
		clusterID: {
			factPbmClusterState:  pbmStateUnreadable,
			factPbmClusterReader: memberHost(svcA),
		},
	}}
	s := schedulerWithReader(t, db, reader)

	got := s.choosePbmReader(t.Context(), clusterID)
	assert.NotEqual(t, memberHost(svcA), got, "a failed read rotates off the last reader")
	assert.Contains(t, []string{memberHost(svcA), memberHost(svcB)}, got)
}

func TestPbmReaderForReservesTheCluster(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	svcA := uuid.New().String()
	memberA := scanMember(t, db, clusterID, svcA)

	reader := &fakeFactReader{facts: map[string]map[string]any{memberA: {factPbmHostInstalled: true}}}
	s := schedulerWithReader(t, db, reader)

	assert.Equal(t, memberHost(svcA), s.pbmReaderFor(t.Context(), clusterID), "the first read picks the reader")
	assert.Empty(t, s.pbmReaderFor(t.Context(), clusterID), "a reserved cluster is not read again within the interval")

	s.pbmReservedMu.Lock()
	s.pbmReserved[clusterID] = time.Now().Add(-pbmReadInterval - time.Second)
	s.pbmReservedMu.Unlock()
	assert.Equal(t, memberHost(svcA), s.pbmReaderFor(t.Context(), clusterID), "the reservation lapses after the interval")
}

func TestPbmReaderForOffWithoutAReader(t *testing.T) {
	db := lockTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	s := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{})
	assert.Empty(t, s.pbmReaderFor(t.Context(), clusterID), "no fact reader leaves the backup read off")
}

func TestTickReleasesTheReservationWhenTheRequestFails(t *testing.T) {
	db := lockTestDB(t)
	clusterID := clusterWithStatus(t, db.Querier, models.OmClusterManaged)
	svc := uuid.New().String()
	memberA := scanMember(t, db, clusterID, svc)

	reader := &fakeFactReader{facts: map[string]map[string]any{memberA: {factPbmHostInstalled: true}}}
	requester := &fakeClusterScanRequester{err: assert.AnError}
	s := NewScanScheduler(db, logrus.WithField("test", t.Name()), requester).WithReader(reader)

	s.Tick(t.Context())

	assert.Equal(t, memberHost(svc), requester.pbmReaders[clusterID], "the failed request carried a chosen reader")
	s.pbmReservedMu.Lock()
	_, reserved := s.pbmReserved[clusterID]
	s.pbmReservedMu.Unlock()
	assert.False(t, reserved, "a failed scan request releases the reservation so the next tick retries the read")
}

func TestPruneReservationsDropsRemovedClusters(t *testing.T) {
	db := lockTestDB(t)
	s := NewScanScheduler(db, logrus.WithField("test", t.Name()), &fakeClusterScanRequester{})
	s.pbmReservedMu.Lock()
	s.pbmReserved["kept"] = time.Now()
	s.pbmReserved["removed"] = time.Now()
	s.pbmReservedMu.Unlock()

	s.pruneReservations([]string{"kept"})

	s.pbmReservedMu.Lock()
	defer s.pbmReservedMu.Unlock()
	_, keptOK := s.pbmReserved["kept"]
	_, removedOK := s.pbmReserved["removed"]
	assert.True(t, keptOK, "a managed cluster keeps its reservation")
	assert.False(t, removedOK, "a cluster no longer managed loses its reservation")
}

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
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// defaultScanInterval is the managed-scan cadence when WithInterval does not override it.
const defaultScanInterval = 30 * time.Second

// refusedRetryInterval is how soon the clusters whose scan was refused are asked for again.
const refusedRetryInterval = 5 * time.Second

// overdueIntervals and overdueIntervalsPerCluster are how many scan intervals a cluster's scan may be refused for
// before it is logged as overdue, the larger of the two: the clusters take turns, so each waits for all the others.
const (
	overdueIntervals           = 20
	overdueIntervalsPerCluster = 2
)

// clusterScanRequester requests a scan of one managed cluster, or fails with codes.Aborted when the scan
// has to yield to open ones; inventoryScanRequester implements it.
type clusterScanRequester interface {
	RequestClusterScan(ctx context.Context, clusterID, profile, idempotencyKey, pbmReader string) error
}

// metricsFactReader reads the current exporter-metric facts for services, keyed by service id, so the
// accepted state baselines fcv and replica-set config from metrics rather than a privileged scan.
type metricsFactReader interface {
	ServiceMetricsFacts(ctx context.Context, serviceIDs []string) (map[string]map[string]any, error)
}

// scanTurn is where one cluster stands in the order its scans are asked for.
type scanTurn struct {
	// accepted is when a scan of the cluster was last accepted, zero when none was.
	accepted time.Time
	// refusedSince is when its scan was first refused after that, zero when it was not.
	refusedSince time.Time
	// overdue is set once the wait since refusedSince is logged.
	overdue bool
}

// ScanScheduler asks PMM Extensions, on the leader and on a fixed cadence, to scan every managed
// cluster under the managed profile; the monitored sweep keeps its own path and is untouched.
type ScanScheduler struct {
	db       *reform.DB
	l        *logrus.Entry
	scans    clusterScanRequester
	ha       haChecker
	interval time.Duration
	retry    time.Duration
	now      func() time.Time
	reader   factObservationReader
	metrics  metricsFactReader

	// pbmReserved throttles cluster backup reads per cluster, so a failed read is retried no sooner
	// than the next pbmReadInterval; guarded by pbmReservedMu.
	pbmReserved   map[string]time.Time
	pbmReservedMu sync.Mutex

	// The fields below belong to the loop that calls Tick and retryRefused.

	// turns holds each managed cluster's turn, for the order Tick asks in.
	turns map[string]scanTurn
	// overdueAfter is how long a cluster's scan may be refused for before it is logged as overdue.
	overdueAfter time.Duration
	// refused lists the clusters still waiting for a scan in the current window, in the order to ask for them.
	refused []string
	// window is the start of the cadence window Tick last opened, which every request in it is keyed to.
	window int64
	// chosenReaders keeps the backup readers chosen in the current window, so a retry does not choose again.
	chosenReaders map[string]string
}

// NewScanScheduler builds a scheduler that requests managed scans on a default thirty-second cadence.
func NewScanScheduler(db *reform.DB, l *logrus.Entry, scans clusterScanRequester) *ScanScheduler {
	return &ScanScheduler{
		db: db, l: l, scans: scans, interval: defaultScanInterval, retry: refusedRetryInterval, now: time.Now,
		pbmReserved: map[string]time.Time{}, turns: map[string]scanTurn{}, chosenReaders: map[string]string{},
	}
}

// WithLeader gates ticks on an HA leadership check; without one the scheduler treats itself as leader.
func (s *ScanScheduler) WithLeader(ha haChecker) *ScanScheduler {
	s.ha = ha
	return s
}

// WithInterval sets the managed-scan cadence.
func (s *ScanScheduler) WithInterval(interval time.Duration) *ScanScheduler {
	s.interval = interval
	return s
}

// WithReader attaches the fact reader the accepted-state reconcile reads managed-scan facts through;
// without one the reconcile is off and the scheduler only requests scans.
func (s *ScanScheduler) WithReader(reader factObservationReader) *ScanScheduler {
	s.reader = reader
	return s
}

// WithMetricsReader attaches the reader the accepted-state reconcile baselines fcv and replica-set
// config from; without one the reconcile is off, like a missing scan reader.
func (s *ScanScheduler) WithMetricsReader(metrics metricsFactReader) *ScanScheduler {
	s.metrics = metrics
	return s
}

// Run requests managed scans on the configured cadence, and the refused ones sooner, until the context is cancelled.
func (s *ScanScheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		// A nil channel never fires, so nothing is retried while no scan is refused.
		var retry <-chan time.Time
		if len(s.refused) > 0 {
			retry = time.After(s.retry)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(ctx)
		case <-retry:
			s.retryRefused(ctx)
		}
	}
}

// Tick requests one managed scan per managed cluster, the longest unscanned first and keyed to this
// cadence window so a repeat folds into one; it is exported so a test can drive one pass.
func (s *ScanScheduler) Tick(ctx context.Context) {
	s.refused = nil
	if s.ha != nil && !s.ha.IsLeader() {
		clear(s.turns)
		return
	}
	clusterIDs, err := managedClusterIDs(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to list managed clusters")
		return
	}
	s.overdueAfter = time.Duration(max(overdueIntervals, overdueIntervalsPerCluster*len(clusterIDs))) * s.interval
	s.window = s.now().Truncate(s.interval).Unix()
	clear(s.chosenReaders)
	maps.DeleteFunc(s.turns, func(clusterID string, _ scanTurn) bool { return !slices.Contains(clusterIDs, clusterID) })
	// PMM Extensions caps the open scans, so a fixed order would leave the last clusters unscanned.
	slices.SortStableFunc(clusterIDs, func(a, b string) int { return s.turns[a].accepted.Compare(s.turns[b].accepted) })
	for _, clusterID := range clusterIDs {
		if ctx.Err() != nil {
			return
		}
		if s.requestScan(ctx, clusterID) {
			s.refused = append(s.refused, clusterID)
		}
	}
	s.pruneReservations(clusterIDs)
	s.reconcileAcceptedStates(ctx)
	s.reconcileMemberArbiters(ctx)
}

// retryRefused asks again for the refused scans, the longest unscanned first, up to the second one refused again, which
// goes last, so clusters whose own scans are still open do not hold up the others.
func (s *ScanScheduler) retryRefused(ctx context.Context) {
	waiting := s.refused
	s.refused = nil
	if s.ha != nil && !s.ha.IsLeader() {
		clear(s.turns)
		return
	}
	clusterIDs, err := managedClusterIDs(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to list managed clusters")
		return
	}
	for i, clusterID := range waiting {
		if ctx.Err() != nil {
			return
		}
		if !slices.Contains(clusterIDs, clusterID) || !s.requestScan(ctx, clusterID) {
			continue
		}
		if len(s.refused) > 0 {
			s.refused = slices.Concat(s.refused, waiting[i+1:], []string{clusterID})
			return
		}
		s.refused = []string{clusterID}
	}
}

// requestScan asks for one cluster's scan in the current window and reports whether it was refused for the open ones.
func (s *ScanScheduler) requestScan(ctx context.Context, clusterID string) bool {
	key := fmt.Sprintf("%s:%s:%d", clusterID, scanProfileManaged, s.window)
	pbmReader := s.pbmReaderFor(ctx, clusterID)
	err := s.scans.RequestClusterScan(ctx, clusterID, scanProfileManaged, key, pbmReader)
	if err == nil {
		s.turns[clusterID] = scanTurn{accepted: s.now()}
		return false
	}
	if pbmReader != "" {
		s.releaseReservation(clusterID)
	}
	l := s.l.WithField("cluster_id", clusterID).WithError(err)
	if status.Code(err) != codes.Aborted {
		l.Warn("failed to request managed scan")
		return false
	}
	l.Debug("managed scan yields to the open ones")
	turn := s.turns[clusterID]
	if turn.refusedSince.IsZero() {
		turn.refusedSince = s.now()
	}
	if !turn.overdue && s.now().Sub(turn.refusedSince) >= s.overdueAfter {
		turn.overdue = true
		l.WithField("refused_since", turn.refusedSince).Warn("managed cluster has waited long for a scan; its facts are out of date")
	}
	s.turns[clusterID] = turn
	return true
}

// pbmReaderFor picks a member to read a cluster's backup state through, or "" when no read is due or no
// member is eligible; a chosen reader reserves the cluster for the next pbmReadInterval.
func (s *ScanScheduler) pbmReaderFor(ctx context.Context, clusterID string) string {
	if s.reader == nil {
		return ""
	}
	s.pbmReservedMu.Lock()
	last, reserved := s.pbmReserved[clusterID]
	due := !reserved || time.Since(last) >= pbmReadInterval
	s.pbmReservedMu.Unlock()
	if !due {
		return ""
	}
	reader, chosen := s.chosenReaders[clusterID]
	if !chosen {
		reader = s.choosePbmReader(ctx, clusterID)
		s.chosenReaders[clusterID] = reader
	}
	if reader == "" {
		return ""
	}
	s.pbmReservedMu.Lock()
	s.pbmReserved[clusterID] = time.Now()
	s.pbmReservedMu.Unlock()
	return reader
}

// releaseReservation drops a cluster's backup-read reservation, so a failed scan request retries the
// read on the next request instead of waiting out the interval.
func (s *ScanScheduler) releaseReservation(clusterID string) {
	s.pbmReservedMu.Lock()
	delete(s.pbmReserved, clusterID)
	s.pbmReservedMu.Unlock()
}

// pruneReservations drops backup-read reservations for unmanaged clusters, so a long-lived
// leader does not accumulate entries for clusters dropped from the managed set.
func (s *ScanScheduler) pruneReservations(clusterIDs []string) {
	managed := make(map[string]struct{}, len(clusterIDs))
	for _, clusterID := range clusterIDs {
		managed[clusterID] = struct{}{}
	}
	s.pbmReservedMu.Lock()
	defer s.pbmReservedMu.Unlock()
	for clusterID := range s.pbmReserved {
		if _, ok := managed[clusterID]; !ok {
			delete(s.pbmReserved, clusterID)
		}
	}
}

// choosePbmReader returns an eligible member's host to read the cluster's backup state through: a
// data-bearing member whose last facts show the agent installed and a connection string resolvable.
func (s *ScanScheduler) choosePbmReader(ctx context.Context, clusterID string) string {
	rows, err := s.db.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY id", clusterID)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read members to choose a backup reader")
		return ""
	}
	eligible := make([]string, 0, len(rows))
	for _, row := range rows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		if member.IsArbiter || member.ServiceID == nil {
			continue
		}
		facts, _, obsErr := s.reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if obsErr != nil || len(facts) == 0 {
			continue
		}
		if !factBool(facts, factPbmHostInstalled) || factString(facts, factPbmHostReadReason) != "" {
			continue
		}
		eligible = append(eligible, member.Host)
	}
	if len(eligible) == 0 {
		return ""
	}
	return s.rotatePbmReader(ctx, clusterID, eligible)
}

// rotatePbmReader returns the first eligible member, or the one after the last reader when the last
// read failed, so a repeatedly failing member yields to the next.
func (s *ScanScheduler) rotatePbmReader(ctx context.Context, clusterID string, eligible []string) string {
	clusterFacts, _, err := s.reader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil || factString(clusterFacts, factPbmClusterState) != pbmStateUnreadable {
		return eligible[0]
	}
	lastReader := factString(clusterFacts, factPbmClusterReader)
	for i, host := range eligible {
		if host == lastReader {
			return eligible[(i+1)%len(eligible)]
		}
	}
	return eligible[0]
}

// reconcileMemberArbiters records each managed member's arbiter role from its managed-scan facts, so an
// arbiter is told apart from a data-bearing mongod once the cluster has been scanned.
func (s *ScanScheduler) reconcileMemberArbiters(ctx context.Context) {
	if s.reader == nil {
		return
	}
	clusterIDs, err := managedClusterIDs(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to list managed clusters for arbiter reconciliation")
		return
	}
	for _, clusterID := range clusterIDs {
		if ctx.Err() != nil {
			return
		}
		s.reconcileClusterArbiters(ctx, clusterID)
	}
}

// reconcileClusterArbiters updates one cluster's members' arbiter role from each member's managed-scan
// facts, leaving a member whose facts are not in yet for a later tick.
func (s *ScanScheduler) reconcileClusterArbiters(ctx context.Context, clusterID string) {
	rows, err := s.db.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL", clusterID)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read members for arbiter reconciliation")
		return
	}
	for _, row := range rows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		facts, _, obsErr := s.reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if obsErr != nil || len(facts) == 0 {
			continue
		}
		arbiter, ok := facts["database.is_arbiter"].(bool)
		if !ok || arbiter == member.IsArbiter {
			continue
		}
		_, execErr := s.db.Exec("UPDATE om_cluster_members SET is_arbiter = $1 WHERE id = $2 AND removed_at IS NULL", arbiter, member.ID)
		if execErr != nil {
			s.l.WithField("member_id", member.ID).WithError(execErr).Warn("failed to record a member's arbiter role")
		}
	}
}

// managedClusterIDs returns the ids of the live managed clusters a managed scan runs for.
func managedClusterIDs(q *reform.Querier) ([]string, error) {
	rows, err := q.SelectAllFrom(models.OmClusterTable, "WHERE status = $1 AND removed_at IS NULL ORDER BY id", string(models.OmClusterManaged))
	if err != nil {
		return nil, fmt.Errorf("failed to select managed clusters: %w", err)
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.(*models.OmCluster).ID //nolint:forcetypeassert
	}
	return ids, nil
}

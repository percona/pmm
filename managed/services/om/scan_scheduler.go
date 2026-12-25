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
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// defaultScanInterval is the managed-scan cadence when WithInterval does not override it.
const defaultScanInterval = 30 * time.Second

// clusterScanRequester requests a scan of one managed cluster; inventoryScanRequester implements it.
type clusterScanRequester interface {
	RequestClusterScan(ctx context.Context, clusterID, profile, idempotencyKey, pbmReader string) error
}

// metricsFactReader reads the current exporter-metric facts for services, keyed by service id, so the
// accepted state baselines fcv and replica-set config from metrics rather than a privileged scan.
type metricsFactReader interface {
	ServiceMetricsFacts(ctx context.Context, serviceIDs []string) (map[string]map[string]any, error)
}

// ScanScheduler asks PMM Extensions, on the leader and on a fixed cadence, to scan every managed
// cluster under the managed profile; the monitored sweep keeps its own path and is untouched.
type ScanScheduler struct {
	db       *reform.DB
	l        *logrus.Entry
	scans    clusterScanRequester
	ha       haChecker
	interval time.Duration
	reader   factObservationReader
	metrics  metricsFactReader

	// pbmReserved throttles cluster backup reads per cluster, so a failed read is retried no sooner
	// than the next pbmReadInterval; guarded by pbmReservedMu.
	pbmReserved   map[string]time.Time
	pbmReservedMu sync.Mutex
}

// NewScanScheduler builds a scheduler that requests managed scans on a default thirty-second cadence.
func NewScanScheduler(db *reform.DB, l *logrus.Entry, scans clusterScanRequester) *ScanScheduler {
	return &ScanScheduler{db: db, l: l, scans: scans, interval: defaultScanInterval, pbmReserved: map[string]time.Time{}}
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

// Run requests managed scans on the configured cadence until the context is cancelled.
func (s *ScanScheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(ctx)
		}
	}
}

// Tick requests one managed scan per managed cluster, keyed to this cadence window so a repeat folds
// into one fulfilment; it is exported so a test can drive one pass without the ticker.
func (s *ScanScheduler) Tick(ctx context.Context) {
	if s.ha != nil && !s.ha.IsLeader() {
		return
	}
	clusterIDs, err := managedClusterIDs(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to list managed clusters")
		return
	}
	window := time.Now().Truncate(s.interval).Unix()
	for _, clusterID := range clusterIDs {
		if ctx.Err() != nil {
			return
		}
		key := fmt.Sprintf("%s:%s:%d", clusterID, scanProfileManaged, window)
		pbmReader := s.pbmReaderFor(ctx, clusterID)
		err := s.scans.RequestClusterScan(ctx, clusterID, scanProfileManaged, key, pbmReader)
		if err != nil {
			if pbmReader != "" {
				s.releaseReservation(clusterID)
			}
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to request managed scan")
		}
	}
	s.pruneReservations(clusterIDs)
	// The accepted state is written once and leaves arbiters out, so the roles are corrected before it.
	s.reconcileMemberArbiters(ctx)
	s.reconcileAcceptedStates(ctx)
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
	reader := s.choosePbmReader(ctx, clusterID)
	if reader == "" {
		return ""
	}
	s.pbmReservedMu.Lock()
	s.pbmReserved[clusterID] = time.Now()
	s.pbmReservedMu.Unlock()
	return reader
}

// releaseReservation drops a cluster's backup-read reservation, so a failed scan request retries the
// read on the next tick instead of waiting out the interval.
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
		arbiter, ok := reportedArbiter(facts)
		if !ok || arbiter == member.IsArbiter {
			continue
		}
		_, execErr := s.db.Exec("UPDATE om_cluster_members SET is_arbiter = $1 WHERE id = $2 AND removed_at IS NULL", arbiter, member.ID)
		if execErr != nil {
			s.l.WithField("member_id", member.ID).WithError(execErr).Warn("failed to record a member's arbiter role")
		}
	}
}

// reportedArbiter returns the arbiter role a member's managed-scan facts report, and whether they report one.
func reportedArbiter(facts map[string]any) (bool, bool) {
	arbiter, ok := facts["database.is_arbiter"].(bool)
	// Only an arbiter reports the role, so a member that names its replica set without it holds data.
	return arbiter, ok || factString(facts, "database.set_name") != ""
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

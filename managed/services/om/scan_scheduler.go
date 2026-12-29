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
	"time"

	"github.com/lib/pq"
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

// pbmWorkEndedUnreadQuery finds an operation that pbmWorkEndedUnread looks for; one that failed has no end until it is abandoned,
// and one that timed out leaves its step unknown.
const pbmWorkEndedUnreadQuery = "SELECT EXISTS (SELECT 1 FROM om_operations o " +
	"LEFT JOIN om_operation_steps s ON s.operation_id = o.id AND s.finished_at > $3 " +
	"AND (s.status = $5 OR (s.status = $6 AND s.step = $7 AND s.result->>'reason' = $8)) " +
	"WHERE o.cluster_id = $1 AND o.kind = ANY($2) AND (o.finished_at IS NULL OR o.finished_at > $3) " +
	"AND (s.id IS NOT NULL OR (o.error_code = $4 AND o.deadline_at > $3)))"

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

	stateUpdater agentStateUpdater

	// pbmAsked holds the last read of each cluster's backup state that was asked for; the next one waits for
	// pbmReadInterval or for a backup operation that ends without a reading; only Tick uses it.
	pbmAsked map[string]*pbmAsk

	// backupsReconciled is the time of the backup read each cluster's records were last reconciled with; only Tick uses it.
	backupsReconciled map[string]time.Time

	// keysReconciled is the last member whose storage key records were compared to its scan while more are left; only Tick uses it.
	keysReconciled string
	// keyReadsPerTick limits the hosts whose storage key records one tick compares to their scans.
	keyReadsPerTick int
}

// pbmAsk is a read of a cluster's backup state that a member was asked for.
type pbmAsk struct {
	reader string
	at     time.Time
	// attemptedAt is the last read PMM had then, and membersAt when a member had last answered a scan.
	attemptedAt, membersAt time.Time
}

// NewScanScheduler builds a scheduler that requests managed scans on a default thirty-second cadence.
func NewScanScheduler(db *reform.DB, l *logrus.Entry, scans clusterScanRequester) *ScanScheduler {
	return &ScanScheduler{
		db: db, l: l, scans: scans, interval: defaultScanInterval, pbmAsked: map[string]*pbmAsk{}, keyReadsPerTick: storageKeyReadsPerTick,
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
		pbmReader := ""
		ask := s.nextPbmAsk(ctx, clusterID)
		if ask != nil {
			pbmReader = ask.reader
		}
		err := s.scans.RequestClusterScan(ctx, clusterID, scanProfileManaged, key, pbmReader)
		if err != nil {
			s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to request managed scan")
			continue
		}
		if ask != nil {
			s.pbmAsked[clusterID] = ask
		}
	}
	maps.DeleteFunc(s.pbmAsked, func(clusterID string, _ *pbmAsk) bool { return !slices.Contains(clusterIDs, clusterID) })
	s.reconcileAcceptedStates(ctx)
	s.reconcileMemberArbiters(ctx)
	s.reconcileBackups(ctx, clusterIDs)
	s.reconcileStorageKeys(ctx)
	s.reconcileWriteBlocks(ctx)
	s.reconcileRestores(ctx)
}

// nextPbmAsk returns the read of a cluster's backup state to ask for now, or nil when none is due or no member can read it.
func (s *ScanScheduler) nextPbmAsk(ctx context.Context, clusterID string) *pbmAsk {
	last := s.pbmAsked[clusterID]
	if s.reader == nil || (last != nil && time.Since(last.at) < pbmReadInterval && !s.pbmWorkEndedUnread(clusterID, last.at)) {
		return nil
	}
	return s.choosePbmReader(ctx, clusterID, last)
}

// pbmWorkEndedUnread reports whether a backup, delete or restore of a cluster ended after a time without a new reading of the
// backup state: a step failed, the operation timed out, or its last step got none.
func (s *ScanScheduler) pbmWorkEndedUnread(clusterID string, after time.Time) bool {
	var unread bool
	err := s.db.QueryRow(pbmWorkEndedUnreadQuery, clusterID, pq.Array(pbmSummaryRefreshKinds), after, reasonOperationTimedOut,
		models.OmStepFailed, models.OmStepSucceeded, pbmRefreshStep, pbmReasonStateNotRefreshed).Scan(&unread)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read whether a backup operation ended without a new reading")
		return false
	}
	return unread
}

// pbmReaderMember is a member that can read its cluster's backup state, and when it last answered a scan.
type pbmReaderMember struct {
	host       string
	answeredAt time.Time
}

// choosePbmReader picks a member's host to read the cluster's backup state through, given the last read asked for: a
// data-bearing member whose last facts show the agent installed and a connection string resolvable.
func (s *ScanScheduler) choosePbmReader(ctx context.Context, clusterID string, last *pbmAsk) *pbmAsk {
	rows, err := s.db.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY id", clusterID)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read members to choose a backup reader")
		return nil
	}
	eligible := make([]pbmReaderMember, 0, len(rows))
	for _, row := range rows {
		member := row.(*models.OmClusterMember) //nolint:forcetypeassert
		if member.IsArbiter || member.ServiceID == nil {
			continue
		}
		facts, answeredAt, obsErr := s.reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if obsErr != nil || len(facts) == 0 {
			continue
		}
		if !factBool(facts, factPbmHostInstalled) || factString(facts, factPbmHostReadReason) != "" {
			continue
		}
		eligible = append(eligible, pbmReaderMember{host: member.Host, answeredAt: answeredAt})
	}
	if len(eligible) == 0 {
		return nil
	}
	clusterFacts, _, err := s.reader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		clusterFacts = nil
	}
	attemptedAt, _ := factTime(clusterFacts, factPbmClusterAttemptedAt)
	ask := &pbmAsk{at: time.Now(), attemptedAt: attemptedAt}
	for _, member := range eligible {
		if member.answeredAt.After(ask.membersAt) {
			ask.membersAt = member.answeredAt
		}
	}
	reader, failed := factString(clusterFacts, factPbmClusterReader), factString(clusterFacts, factPbmClusterState) == pbmStateUnreadable
	if last != nil && attemptedAt.Equal(last.attemptedAt) {
		// The last reader brought no answer, which says nothing about it unless a member answered since.
		reader, failed = last.reader, ask.membersAt.After(last.membersAt)
	}
	ask.reader = nextPbmReader(eligible, ask.membersAt, reader, failed)
	return ask
}

// nextPbmReader keeps the reader unless it failed or missed the scan that others answered last, at answeredAt; the next
// member that answered that scan takes over then, so with all of them away the reader stays.
func nextPbmReader(eligible []pbmReaderMember, answeredAt time.Time, reader string, failed bool) string {
	last := slices.IndexFunc(eligible, func(member pbmReaderMember) bool { return member.host == reader })
	if last >= 0 && !failed && eligible[last].answeredAt.Equal(answeredAt) {
		return reader
	}
	for i := 1; i <= len(eligible); i++ {
		next := eligible[(last+i)%len(eligible)]
		if next.answeredAt.Equal(answeredAt) {
			return next.host
		}
	}
	return reader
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

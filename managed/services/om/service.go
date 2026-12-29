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

// Package om implements the OpenManager topology and health API: it groups PMM's MongoDB services
// by cluster label and folds in reachability and load from VictoriaMetrics.
package om

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	refreshInterval = 30 * time.Second
	staleAfter      = 5 * time.Minute
	runHistory      = 100
	defaultRunLimit = 25
	maxRunLimit     = runHistory
)

// Run statuses as the run row stores them; runStatusToProto maps them to the wire enum.
const (
	runStatusSuccess = "success"
	runStatusPartial = "partial"
	runStatusFailed  = "failed"
)

// Service provides the OM topology API.
type Service struct {
	omv1.UnimplementedOmServiceServer

	db       *reform.DB
	vmClient victoriaMetricsClient
	l        *logrus.Entry

	// settingsRegistry holds the Operations policy keys; empty this epic, populated by features.
	settingsRegistry *models.OmSettingsRegistry

	// operationRegistry holds the known operation kinds; empty this epic, populated by features.
	operationRegistry *OperationRegistry

	// checks re-reads readiness under the start-gate lock at confirm time; nil until the driver is wired.
	checks CheckProvider

	// ha is nil in most tests, which means this node is the leader.
	ha haChecker

	probe *probeSource

	// scanScheduler requests managed-cluster scans on a cadence; nil leaves managed scans off.
	scanScheduler *ScanScheduler

	// operationRunner drives registered operation kinds on a cadence; nil leaves the driver off.
	operationRunner *Runner

	// uninstallFactReader reads a member's live facts for ConfirmUninstallLivePlan; nil leaves the driver off.
	uninstallFactReader factObservationReader

	// pbmFactReader reads a cluster's and members' backup facts for ListClusterPbmSummaries; nil leaves the read off.
	pbmFactReader factObservationReader

	// waiting keeps what an operation was last found to wait for, and unreadHosts the hosts a release's check last did.
	waiting     lastReads[operationWait]
	unreadHosts lastReads[[]string]

	// tick overrides refreshInterval; only tests set it.
	tick time.Duration

	bootstrap    *bootstrapClient
	dbops        *dbopsClient
	backup       *backupClient
	agents       agentConnectionChecker
	stateUpdater agentStateUpdater
	actions      mongoActionStarter

	// syncRequested debounces triggerInventorySync globally: one pull covers every run finishing in the same window.
	syncRequested   time.Time
	syncRequestedMu sync.Mutex

	// refreshRequested debounces triggerScopedInventoryRefresh per node; refreshDue prunes it.
	refreshRequested   map[string]time.Time
	refreshRequestedMu sync.Mutex

	restored sync.Once

	// running serialises collection.
	running sync.Mutex

	// syncMu orders ENABLED syncs, each reading PMM's switch and writing it as one step.
	syncMu sync.Mutex
	// writeOwed makes syncs write without comparing until a write succeeds, asking for a sweep while the switch is on;
	// guarded by syncMu.
	writeOwed bool

	mu     sync.Mutex
	latest *omv1.GetTopologyResponse

	runsSuccess atomic.Int64
	runsPartial atomic.Int64
	runsFailed  atomic.Int64
}

// New returns a new OM service.
func New(db *reform.DB, vmClient victoriaMetricsClient, ha haChecker, l *logrus.Entry) *Service {
	return &Service{
		db:                db,
		vmClient:          vmClient,
		ha:                ha,
		l:                 l,
		settingsRegistry:  models.NewOmSettingsRegistry(),
		operationRegistry: NewOperationRegistry(),
	}
}

// WithSettingsRegistry sets the Operations settings registry, letting features register their keys.
func (s *Service) WithSettingsRegistry(reg *models.OmSettingsRegistry) *Service {
	s.settingsRegistry = reg
	return s
}

// WithOperationRegistry sets the operation-kind registry, letting features register their kinds.
func (s *Service) WithOperationRegistry(reg *OperationRegistry) *Service {
	s.operationRegistry = reg
	return s
}

// WithProbeSource attaches PMM Extensions' om_inventory app as a fact source; an empty URL leaves it off.
func (s *Service) WithProbeSource(extensionsURL, token string) *Service {
	if extensionsURL == "" {
		s.l.Info("PMM Extensions is not configured; on-host facts will be absent")
		return s
	}
	client := newExtensionsClient(extensionsURL, token)
	probe := &probeSource{
		app: client.app(probeAppModule),
		l:   s.l.WithField("source", sourceProbe),
	}
	s.probe = probe
	s.l.Infof("om_inventory estate at %s", probe.app.endpoint(""))
	return s
}

// WithScanScheduler composes the managed-scan scheduler against PMM Extensions' om_inventory app,
// leader-gated on this node; an empty URL leaves managed scans off.
func (s *Service) WithScanScheduler(extensionsURL, token string) *Service {
	if extensionsURL == "" {
		return s
	}
	client := newExtensionsClient(extensionsURL, token)
	l := s.l.WithField("component", "om-scans")
	requester := newInventoryScanRequester(s.db, l, client)
	s.scanScheduler = NewScanScheduler(s.db, l, requester).
		WithLeader(s.ha).WithReader(newFactReader(client)).WithMetricsReader(s).WithStateUpdater(s.stateUpdater)
	return s
}

// RunScanScheduler runs the managed-scan scheduler until the context is cancelled, or returns at once
// when WithScanScheduler left it off.
func (s *Service) RunScanScheduler(ctx context.Context) {
	if s.scanScheduler == nil {
		return
	}
	s.scanScheduler.Run(ctx)
}

// ServiceMetricsFacts returns the current exporter-metric facts for the given services, keyed by
// service id, so the accepted state baselines cluster facts from metrics rather than a scan.
func (s *Service) ServiceMetricsFacts(ctx context.Context, serviceIDs []string) (map[string]map[string]any, error) {
	if len(serviceIDs) == 0 {
		return map[string]map[string]any{}, nil
	}
	services := make([]*models.Service, 0, len(serviceIDs))
	for _, id := range serviceIDs {
		services = append(services, &models.Service{ServiceID: id})
	}
	result := metricsSource{vm: s.vmClient, l: s.l, now: time.Now()}.collect(ctx, services)
	if result.Status == SourceFailed {
		return nil, fmt.Errorf("failed to read metrics facts for %d service(s)", len(serviceIDs))
	}
	merged := mergeFacts([]SourceResult{result}, defaultPrecedence)
	out := make(map[string]map[string]any, len(merged))
	for serviceID, fields := range merged {
		facts := make(map[string]any, len(fields))
		for field, held := range fields {
			facts[field] = held.Value
		}
		out[serviceID] = facts
	}
	return out, nil
}

// WithOperationRunner registers the operation kinds and composes a leader-gated driver that reads their
// readiness facts from PMM Extensions' om_inventory; an empty URL leaves the driver off.
func (s *Service) WithOperationRunner(extensionsURL, token string) *Service {
	if extensionsURL == "" {
		return s
	}
	err := s.operationRegistry.Register(InstallKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the install operation kind")
		return s
	}
	err = s.operationRegistry.Register(UninstallKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the uninstall operation kind")
		return s
	}
	err = s.operationRegistry.Register(ImportKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the import operation kind")
		return s
	}
	err = s.operationRegistry.Register(ReleaseKind(s))
	if err != nil {
		s.l.WithError(err).Error("failed to register the release operation kind")
		return s
	}
	err = s.operationRegistry.Register(FixElevationKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the fix-elevation operation kind")
		return s
	}
	err = s.operationRegistry.Register(PbmInstallKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup-agent install operation kind")
		return s
	}
	err = s.operationRegistry.Register(PbmUninstallKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup-agent uninstall operation kind")
		return s
	}
	err = s.operationRegistry.Register(PbmConfigureKind(s.settingsRegistry))
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup-agent configure operation kind")
		return s
	}
	err = s.operationRegistry.Register(BackupRunKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup operation kind")
		return s
	}
	err = s.operationRegistry.Register(BackupDeleteKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup delete operation kind")
		return s
	}
	err = s.operationRegistry.Register(RestoreCheckKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the restore check operation kind")
		return s
	}
	err = s.operationRegistry.Register(RestoreRunKind(s.settingsRegistry))
	if err != nil {
		s.l.WithError(err).Error("failed to register the restore operation kind")
		return s
	}
	err = s.operationRegistry.Register(AllowWritesKind())
	if err != nil {
		s.l.WithError(err).Error("failed to register the allow writes operation kind")
		return s
	}
	client := newExtensionsClient(extensionsURL, token)
	l := s.l.WithField("component", "om-operations")
	checks := newFactCheckProvider(newFactReader(client))
	s.checks = checks
	requester := newInventoryScanRequester(s.db, l, client)
	forgetter := inventoryForgetter{app: client.app(probeAppModule)}
	executors := installStepExecutorProvider{
		db: s.db, settings: s.settingsRegistry, bootstrap: s.bootstrap, dbops: s.dbops, backup: s.backup, scans: requester,
		forgetter: forgetter, nudger: s, reader: newFactReader(client), metrics: s,
		stateUpdater: s.stateUpdater, l: s.l,
	}
	s.operationRunner = NewRunner(
		s.db, l, s.operationRegistry,
		checks, executors, newCheckScans(requester), s,
	).WithLeader(s.ha, "").WithVerifier(newImportVerifier(s.db, s.actions)).WithWaits(s.waitingFor)
	if s.agents != nil {
		s.operationRunner.WithAgents(s.pmmAgentConnectedByNode)
	}
	s.uninstallFactReader = newFactReader(client)
	s.pbmFactReader = newFactReader(client)
	return s
}

// RunOperationRunner drives registered operations until the context is cancelled, or returns at once
// when WithOperationRunner left the driver off.
func (s *Service) RunOperationRunner(ctx context.Context) {
	if s.operationRunner == nil {
		return
	}
	s.operationRunner.Run(ctx)
}

// Enabled returns true if OpenManager is enabled.
func (s *Service) Enabled() bool {
	enabled, err := s.storedSwitch()
	if err != nil {
		s.l.WithError(err).Error("can't get settings")
	}
	return enabled
}

// storedSwitch reads PMM's OpenManager switch, reporting a failed read that Enabled hides as off.
func (s *Service) storedSwitch() (bool, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return false, fmt.Errorf("failed to read settings: %w", err)
	}
	return settings.IsOMEnabled(), nil
}

// CheckAvailable returns why PMM Extensions' om_inventory app cannot be used, or nil when it can.
func (s *Service) CheckAvailable(ctx context.Context) error {
	probe, err := s.inventoryProbe()
	if err != nil {
		return err
	}
	var page extensionsPage[probeService]
	err = probe.call(asService(ctx), inventoryCall{method: http.MethodGet, path: probeServicesPath, query: url.Values{"limit": {"1"}}}, &page)
	if status.Code(err) == codes.NotFound {
		return status.Errorf(codes.FailedPrecondition, "PMM Extensions does not serve the om_inventory app: %s", status.Convert(err).Message())
	}
	return err
}

// SyncInventoryEnabled writes PMM's stored switch to om_inventory's ENABLED flag, asking for a sweep when it is on;
// Run retries a failed write.
func (s *Service) SyncInventoryEnabled(ctx context.Context) {
	s.syncSwitch(ctx, true)
}

// syncSwitch writes PMM's stored switch to om_inventory while a forced write is owed or the app holds another value,
// asking for a sweep only with an owed write of an on switch.
func (s *Service) syncSwitch(ctx context.Context, force bool) {
	if s.probe == nil || s.probe.app.client == nil {
		return
	}
	ctx = asService(ctx)
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	if force {
		s.writeOwed = true
	}
	var current bool
	if !s.writeOwed {
		var err error
		current, err = s.probe.app.readEnabled(ctx)
		if err != nil {
			level := logrus.WarnLevel
			if status.Code(err) == codes.Unavailable {
				level = logrus.DebugLevel
			}
			s.l.WithError(err).Log(level, "can't read om_inventory's on/off state to compare it with OpenManager's switch")
			return
		}
	}
	// Read after the app and under syncMu, so the switch's latest saved state is the one compared and written.
	stored, err := s.storedSwitch()
	if err != nil {
		s.l.WithError(err).Warn("can't read the OpenManager switch to sync it to PMM Extensions")
		return
	}
	if !s.writeOwed && current == stored {
		return
	}

	err = s.probe.app.setEnabled(ctx, stored, stored && s.writeOwed)
	if err != nil {
		s.l.WithError(err).WithField("enabled", stored).
			Warn("failed to sync OpenManager's on/off state to PMM Extensions' om_inventory app")
		return
	}
	s.writeOwed = false
}

// WithBootstrapSource attaches PMM Extensions' om_bootstrap, om_dbops and om_backup apps for the operations that run on hosts.
func (s *Service) WithBootstrapSource(extensionsURL, token string) *Service {
	if extensionsURL == "" {
		s.l.Info("PMM Extensions is not configured; MongoDB bootstrap will be unavailable")
		return s
	}
	client := newExtensionsClient(extensionsURL, token)
	// Sharing the probe's client shares its cache of bearers exchanged for users' sessions.
	if s.probe != nil && s.probe.app.client.baseURL == extensionsURL && s.probe.app.client.token == token {
		client = s.probe.app.client
	}
	s.bootstrap = &bootstrapClient{app: client.app(bootstrapAppModule)}
	s.dbops = &dbopsClient{app: client.app(dbopsAppModule)}
	s.backup = &backupClient{app: client.app(backupAppModule)}
	return s
}

// WithAgentRegistry attaches the pmm-agent connectivity checker ListInventoryHosts uses for automation eligibility.
// Without it, every host reads as not connected.
func (s *Service) WithAgentRegistry(r agentConnectionChecker) *Service {
	s.agents = r
	return s
}

// WithStateUpdater attaches the pmm-agent state pusher registerBootstrapHost uses to start a new mongodb_exporter.
// Without it, a bootstrapped host's exporter row exists but pmm-agent is never told to start it.
func (s *Service) WithStateUpdater(u agentStateUpdater) *Service {
	s.stateUpdater = u
	return s
}

// WithActions attaches the pmm-agent action starter the import show-command route verifies the automation
// user through. Without it, a show-command import cannot leave checking.
func (s *Service) WithActions(a mongoActionStarter) *Service {
	s.actions = a
	return s
}

// GetTopology returns the whole MongoDB estate as one document, from memory or the stored snapshot.
// It never collects: collection is leader-only.
func (s *Service) GetTopology(ctx context.Context, _ *omv1.GetTopologyRequest) (*omv1.GetTopologyResponse, error) { //nolint:unparam
	s.restoreOnce(ctx)
	if cached := s.snapshot(); cached != nil {
		return withFreshStale(cached), nil
	}
	return emptyTopologyResponse(), nil
}

// ListTopologyRuns returns the recorded runs, newest first.
func (s *Service) ListTopologyRuns(ctx context.Context, req *omv1.ListTopologyRunsRequest) (*omv1.ListTopologyRunsResponse, error) {
	limit := int(req.GetLimit())
	switch {
	case limit <= 0:
		limit = defaultRunLimit
	case limit > maxRunLimit:
		limit = maxRunLimit
	}

	runs, err := s.listRuns(ctx, limit)
	if err != nil {
		return nil, err
	}
	return &omv1.ListTopologyRunsResponse{Runs: runs}, nil
}

// GetTopologyRun returns one recorded run.
func (s *Service) GetTopologyRun(ctx context.Context, req *omv1.GetTopologyRunRequest) (*omv1.GetTopologyRunResponse, error) {
	run, err := s.getRun(ctx, req.GetRunId())
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "Run %s not found.", req.GetRunId())
		}
		return nil, err
	}
	return &omv1.GetTopologyRunResponse{Run: run}, nil
}

// TriggerTopologyCollection rebuilds the topology document now and records the run.
//
//nolint:unparam
func (s *Service) TriggerTopologyCollection(ctx context.Context, _ *omv1.TriggerTopologyCollectionRequest) (*omv1.TriggerTopologyCollectionResponse, error) {
	if s.ha != nil && !s.ha.IsLeader() {
		if leader := s.ha.LeaderID(); leader != "" {
			return nil, status.Errorf(codes.FailedPrecondition,
				"This node is not the HA leader; %s is. Only the leader collects.", leader)
		}
		return nil, status.Error(codes.FailedPrecondition,
			"This node is not the HA leader. Only the leader collects.")
	}

	if !s.running.TryLock() {
		// Aborted maps to 409 Conflict, which the UI's Sync button treats as an expected outcome.
		return nil, status.Error(codes.Aborted, "A collection run is already in flight.")
	}
	defer s.running.Unlock()

	_, run, err := s.collect(ctx)
	if err != nil {
		return nil, err
	}
	return &omv1.TriggerTopologyCollectionResponse{
		RunId:     run.RunId,
		Status:    run.Status,
		StartTime: run.StartTime,
	}, nil
}

// Run refreshes the document on a timer until ctx is cancelled, keeping om_inventory's ENABLED flag on PMM's switch.
func (s *Service) Run(ctx context.Context) {
	ctx = asService(ctx)
	// Forced, so retried until it lands: a server that starts enabled sees no ChangeSettings transition,
	// and this write is what asks the app for its sweep after a restart.
	s.syncSwitch(ctx, true)

	interval := s.tick
	if interval == 0 {
		interval = refreshInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Before the Enabled() gate: syncing an off switch is how PMM Extensions is told to stop sweeping.
			s.syncSwitch(ctx, false)
			if !s.Enabled() {
				continue
			}
			_, err := s.discover(ctx)
			if err != nil && ctx.Err() == nil {
				s.l.Warnf("scheduled collection failed: %s", err)
			}
		}
	}
}

// discover collects, or if a collection is already in flight, waits for it and serves what it published.
func (s *Service) discover(ctx context.Context) (*omv1.GetTopologyResponse, error) {
	if !s.running.TryLock() {
		s.running.Lock()
		s.running.Unlock() //nolint:staticcheck // waiting out the in-flight run, not guarding
		if cached := s.snapshot(); cached != nil {
			return cached, nil
		}
		return nil, status.Error(codes.Unavailable, "A collection is in flight and no document is available yet.")
	}
	defer s.running.Unlock()

	response, _, err := s.collect(ctx)
	return response, err
}

// collect builds the document from every source and records the run. The caller must hold s.running.
func (s *Service) collect(ctx context.Context) (*omv1.GetTopologyResponse, *omv1.TopologyRun, error) {
	// Collection publishes one snapshot for everyone, whoever pressed Sync.
	ctx = asService(ctx)
	startedAt := time.Now()
	runID := uuid.New().String()

	services, nodes, originNode, maxAge, err := s.readInventory(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read inventory: %w", err)
	}

	sources := s.sources(nodes, startedAt)
	results := make([]SourceResult, 0, len(sources))
	for _, source := range sources {
		results = append(results, source.collect(ctx, services))
	}

	merged := mergeFacts(results, defaultPrecedence)
	generatedAt := time.Now()
	managedServices, err := models.ManagedMemberClusters(s.db.Querier)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read managed services: %w", err)
	}
	doc := applyHealth(buildDocument(services, merged, generatedAt, maxAge, managedServices))

	response := &omv1.GetTopologyResponse{
		Snapshot: &omv1.Snapshot{
			GeneratedAt:   timestamppb.New(generatedAt),
			ObservedAt:    observedAt(doc),
			Stale:         isStale(doc, generatedAt),
			SchemaVersion: schemaVersion,
			RunId:         runID,
		},
		OriginNode:    optional(originNode),
		SourceQueries: sourceQueries,
		Summary:       doc.summary,
		Environments:  doc.environments,
	}
	run := buildRun(runID, startedAt, generatedAt, services, merged, doc, results)
	s.recordRunOutcome(run.Status)

	s.mu.Lock()
	s.latest = response
	s.mu.Unlock()

	err = s.persist(ctx, response, run, originNode)
	if err != nil {
		s.l.Warnf("run %s: failed to record: %s", runID, err)
	}

	s.l.Infof("run %s: %d service(s), %d up, %d cluster(s), %d stale, %s max age, status %s",
		runID, doc.summary.TotalServices, doc.summary.UpServices, doc.summary.Clusters,
		doc.staleServices, maxAge, run.Status)

	return response, run, nil
}

func (s *Service) sources(nodes map[string]*models.Node, startedAt time.Time) []factSource {
	sources := []factSource{
		inventorySource{nodes: nodes},
		metricsSource{vm: s.vmClient, l: s.l, now: startedAt},
	}
	if s.probe != nil {
		sources = append(sources, *s.probe)
	}
	return sources
}

func (s *Service) restoreOnce(ctx context.Context) {
	s.restored.Do(func() {
		response, generatedAt, err := s.restore(ctx)
		if err != nil {
			s.l.Warnf("failed to restore the stored topology: %s", err)
			return
		}
		if response == nil {
			return
		}
		s.mu.Lock()
		if s.latest == nil {
			s.latest = response
		}
		s.mu.Unlock()
		s.l.Infof("restored the topology document generated at %s (%s ago)",
			generatedAt.Format(time.RFC3339), time.Since(generatedAt).Truncate(time.Second))
	})
}

func (s *Service) snapshot() *omv1.GetTopologyResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latest
}

// withFreshStale returns a shallow copy of response with Snapshot.Stale recomputed against the current time.
// It must not mutate response, which concurrent readers share.
func withFreshStale(response *omv1.GetTopologyResponse) *omv1.GetTopologyResponse {
	if response == nil || response.Snapshot == nil {
		return response
	}
	// Built field by field: copying a proto message by value copies its internal mutex (go vet copylocks).
	snapshot := &omv1.Snapshot{
		GeneratedAt:   response.Snapshot.GeneratedAt,
		ObservedAt:    response.Snapshot.ObservedAt,
		Stale:         snapshotStale(response.Snapshot.ObservedAt),
		SchemaVersion: response.Snapshot.SchemaVersion,
		RunId:         response.Snapshot.RunId,
	}
	return &omv1.GetTopologyResponse{
		Snapshot:      snapshot,
		OriginNode:    response.OriginNode,
		SourceQueries: response.SourceQueries,
		Summary:       response.Summary,
		Environments:  response.Environments,
	}
}

// emptyTopologyResponse is served before any document exists. Stale is true so the UI shows "no data yet"
// rather than what looks like an empty estate.
func emptyTopologyResponse() *omv1.GetTopologyResponse {
	return &omv1.GetTopologyResponse{
		Snapshot: &omv1.Snapshot{
			Stale:         true,
			SchemaVersion: schemaVersion,
		},
		SourceQueries: sourceQueries,
		Summary:       &omv1.Summary{ProcessRoleCounts: map[string]int32{}},
		Environments:  []*omv1.Environment{},
	}
}

// readInventory returns every MongoDB service, all nodes by ID, the PMM Server node name, and how old a volatile
// observation may be.
func (s *Service) readInventory(ctx context.Context) ([]*models.Service, map[string]*models.Node, string, time.Duration, error) {
	var (
		services   []*models.Service
		nodesByID  map[string]*models.Node
		originNode string
		maxAge     time.Duration
	)

	serviceType := models.MongoDBServiceType
	errTX := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		services, err = models.FindServices(tx.Querier, models.ServiceFilters{ServiceType: &serviceType})
		if err != nil {
			return err
		}

		settings, err := models.GetSettings(tx)
		if err != nil {
			return err
		}
		maxAge = max(settings.MetricsResolutions.HR*volatileMaxAgeFactor, minVolatileMaxAge)

		nodes, err := models.FindNodes(tx.Querier, models.NodeFilters{})
		if err != nil {
			return err
		}
		nodesByID = make(map[string]*models.Node, len(nodes))
		for _, node := range nodes {
			nodesByID[node.NodeID] = node
			if node.IsPMMServerNode {
				originNode = node.NodeName
			}
		}
		return nil
	})
	if errTX != nil {
		return nil, nil, "", 0, errTX
	}
	return services, nodesByID, originNode, maxAge, nil
}

func buildRun(
	runID string, startedAt, finishedAt time.Time,
	services []*models.Service, merged map[string]map[string]MergedField,
	doc document, results []SourceResult,
) *omv1.TopologyRun {
	counts := &omv1.TopologyRunCounts{TotalServices: int32(len(services))} //nolint:gosec
	for _, service := range services {
		if len(merged[service.ServiceID]) == 0 {
			counts.OrphanedServices++
			continue
		}
		counts.ResolvedServices++
	}
	counts.SuccessfulProbes = doc.summary.UpServices
	counts.StaleServices = int32(doc.staleServices) //nolint:gosec

	run := &omv1.TopologyRun{
		RunId:     runID,
		Status:    omv1.RunStatus_RUN_STATUS_SUCCESS,
		StartTime: timestamppb.New(startedAt),
		EndTime:   timestamppb.New(finishedAt),
		Counts:    counts,
		Sources:   make([]*omv1.SourceReport, 0, len(results)),
		Errors:    []*omv1.TopologyRunError{},
	}

	failed := 0
	for _, result := range results {
		run.Sources = append(run.Sources, &omv1.SourceReport{
			Source: result.Source,
			Status: sourceStatusToProto(result.Status),
			Facts:  int32(len(result.Facts)), //nolint:gosec
			Detail: detailStrings(result.Detail),
		})
		for _, e := range result.Errors {
			run.Errors = append(run.Errors, &omv1.TopologyRunError{
				Scope:       e.Scope,
				ServiceName: optional(e.ServiceName),
				Code:        e.Code,
				Message:     e.Message,
			})
		}
		if result.Status == SourceFailed {
			failed++
		}
	}

	switch {
	case failed > 0 && failed == len(results):
		run.Status = omv1.RunStatus_RUN_STATUS_FAILED
	case len(run.Errors) > 0 || failed > 0:
		run.Status = omv1.RunStatus_RUN_STATUS_PARTIAL
	}
	return run
}

func (s *Service) recordRunOutcome(status omv1.RunStatus) {
	switch status {
	case omv1.RunStatus_RUN_STATUS_SUCCESS:
		s.runsSuccess.Add(1)
	case omv1.RunStatus_RUN_STATUS_PARTIAL:
		s.runsPartial.Add(1)
	case omv1.RunStatus_RUN_STATUS_FAILED:
		s.runsFailed.Add(1)
	default:
		// buildRun only ever sets one of the three above.
	}
}

func detailStrings(detail map[string]any) map[string]string {
	out := make(map[string]string, len(detail))
	for key, value := range detail {
		out[key] = fmt.Sprint(value)
	}
	return out
}

func observedAt(doc document) *timestamppb.Timestamp {
	if doc.observedAt.IsZero() {
		return nil
	}
	return timestamppb.New(doc.observedAt)
}

func isStale(doc document, generatedAt time.Time) bool {
	if doc.observedAt.IsZero() {
		return false
	}
	return generatedAt.Sub(doc.observedAt) > staleAfter
}

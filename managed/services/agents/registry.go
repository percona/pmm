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

// Package agents contains business logic for working with pmm-agent.
package agents

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/AlekSi/pointer"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/agents/channel"
	"github.com/percona/pmm/managed/utils/auth"
	"github.com/percona/pmm/utils/logger"
	"github.com/percona/pmm/version"
)

const (
	prometheusNamespace = "pmm_managed"
	prometheusSubsystem = "agents"
	// ConnectionCacheTTL is the duration for which agent connection status is cached in HA mode.
	connectionCacheTTL = 10 * time.Second
	// How long to wait for a pong when telling a still-alive connection apart from a stale one,
	// on registration of an agent whose ID is already registered. It must stay well below
	// pmm-agent's dial timeout (5s), otherwise the reconnecting agent gives up before we are
	// done probing and can never take over. See PMM-15310.
	staleConnectionProbeTimeout = 2 * time.Second

	// Bounds persisting that a pmm-agent disconnected in HA mode.
	connectionStatusTimeout = 5 * time.Second
)

var (
	mSentDesc = prom.NewDesc(
		prom.BuildFQName(prometheusNamespace, prometheusSubsystem, "messages_sent_total"),
		"A total number of messages sent to pmm-agent.",
		[]string{"agent_id"},
		nil,
	)
	mRecvDesc = prom.NewDesc(
		prom.BuildFQName(prometheusNamespace, prometheusSubsystem, "messages_received_total"),
		"A total number of messages received from pmm-agent.",
		[]string{"agent_id"},
		nil,
	)
	mResponsesDesc = prom.NewDesc(
		prom.BuildFQName(prometheusNamespace, prometheusSubsystem, "messages_response_queue_length"),
		"The current length of the response queue.",
		[]string{"agent_id"},
		nil,
	)
	mRequestsDesc = prom.NewDesc(
		prom.BuildFQName(prometheusNamespace, prometheusSubsystem, "messages_request_queue_length"),
		"The current length of the request queue.",
		[]string{"agent_id"},
		nil,
	)
)

type pmmAgentInfo struct {
	channel         *channel.Channel
	id              string
	stateChangeChan chan struct{}
	kickChan        chan struct{}
	// connectionID is persisted with the connection status in HA mode, see models.Agent.ConnectionID.
	connectionID string
}

// haService is a subset of methods from ha.Service used by Registry.
type haService interface {
	Params() *models.HAParams
	IsMember(nodeID string) bool
}

// connectionCacheEntry is a pmm-agent connection as cached in HA mode.
type connectionCacheEntry struct {
	// owner is the PMM_HA_NODE_ID of the replica holding the connection, "" when the connection ID
	// names none.
	owner        string
	connectionID string
}

// Registry keeps track of all connected pmm-agents.
type Registry struct {
	db *reform.DB

	rw     sync.RWMutex
	agents map[string]*pmmAgentInfo // id -> info

	roster *roster

	haService haService

	// Cache for connection status in HA mode, by pmm-agent ID.
	connectionCache    map[string]connectionCacheEntry
	connectionCacheTTL time.Time
	cacheMu            sync.RWMutex
	rebuildMu          sync.Mutex

	mConnects    prom.Counter
	mDisconnects *prom.CounterVec
	mRoundTrip   prom.Summary
	mClockDrift  prom.Summary
	mAgents      prom.GaugeFunc

	isExternalVM bool
}

// NewRegistry creates a new registry with given database connection.
func NewRegistry(db *reform.DB, vmParams victoriaMetricsParams, ha haService) *Registry {
	agents := make(map[string]*pmmAgentInfo)
	r := &Registry{
		db: db,

		agents: agents,

		roster: newRoster(db),

		haService: ha,

		connectionCache: make(map[string]connectionCacheEntry),

		mConnects: prom.NewCounter(prom.CounterOpts{
			Namespace: prometheusNamespace,
			Subsystem: prometheusSubsystem,
			Name:      "connects_total",
			Help:      "A total number of pmm-agent connects.",
		}),
		mDisconnects: prom.NewCounterVec(prom.CounterOpts{
			Namespace: prometheusNamespace,
			Subsystem: prometheusSubsystem,
			Name:      "disconnects_total",
			Help:      "A total number of pmm-agent disconnects.",
		}, []string{"reason"}),
		mRoundTrip: prom.NewSummary(prom.SummaryOpts{
			Namespace:  prometheusNamespace,
			Subsystem:  prometheusSubsystem,
			Name:       "round_trip_seconds",
			Help:       "Round-trip time.",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001}, //nolint:mnd
		}),
		mClockDrift: prom.NewSummary(prom.SummaryOpts{
			Namespace:  prometheusNamespace,
			Subsystem:  prometheusSubsystem,
			Name:       "clock_drift_seconds",
			Help:       "Clock drift.",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001}, //nolint:mnd
		}),

		isExternalVM: vmParams.ExternalVM(),
	}

	r.mAgents = prom.NewGaugeFunc(prom.GaugeOpts{
		Namespace: prometheusNamespace,
		Subsystem: prometheusSubsystem,
		Name:      "connected",
		Help:      "The current number of connected pmm-agents.",
	}, func() float64 {
		r.rw.Lock()
		defer r.rw.Unlock()

		return float64(len(agents))
	})

	// initialize metrics with labels
	r.mDisconnects.WithLabelValues("unknown")

	return r
}

// IsConnected returns true if pmm-agent is currently connected, false otherwise.
// In HA mode, this queries the database (with 10-second caching) to support distributed environments.
// In non-HA mode, this checks the in-memory registry for better performance.
func (r *Registry) IsConnected(pmmAgentID string) bool {
	if !r.haService.Params().Enabled {
		// Non-HA mode: check in-memory registry
		_, err := r.get(pmmAgentID)
		return err == nil
	}

	_, connected := r.connectionOwner(pmmAgentID)
	return connected
}

func (r *Registry) connectionCacheExpired() bool {
	r.cacheMu.RLock()
	defer r.cacheMu.RUnlock()

	return time.Now().After(r.connectionCacheTTL)
}

// rebuildConnectionCache fetches all agent connection statuses from the database
// and caches them for 10 seconds.
//
// A connection counts only while the replica holding it is a member of the cluster: one that is lost
// with its Kubernetes node, or scaled away after crashing, never persists the disconnects of its
// agents. A connection ID naming no owner predates this and is counted.
func (r *Registry) rebuildConnectionCache() {
	newCache := make(map[string]connectionCacheEntry)

	// Asked once per replica: it copies the member list under the HA service lock.
	members := make(map[string]bool)
	isMember := func(owner string) bool {
		member, ok := members[owner]
		if !ok {
			member = r.haService.IsMember(owner)
			members[owner] = member
		}
		return member
	}

	err := r.db.InTransaction(func(tx *reform.TX) error {
		agents, err := models.FindAgents(tx.Querier, models.AgentFilters{AgentType: new(models.PMMAgentType)})
		if err != nil {
			return err
		}

		for _, agent := range agents {
			if !agent.IsConnected {
				continue
			}
			var entry connectionCacheEntry
			if agent.ConnectionID != nil {
				entry.connectionID = *agent.ConnectionID
				if o, ok := models.ConnectionIDOwner(*agent.ConnectionID); ok {
					if !isMember(o) {
						continue
					}
					entry.owner = o
				}
			}
			newCache[agent.AgentID] = entry
		}

		return nil
	})
	if err != nil {
		logrus.WithField("component", "agents/registry").Errorf("Failed to rebuild the connection cache: %v", err)
	}

	r.cacheMu.Lock()
	// On error, keep the last snapshot and still wait for the TTL, so a failing database is not queried on every call.
	if err == nil {
		r.connectionCache = newCache
	}
	r.connectionCacheTTL = time.Now().Add(connectionCacheTTL)
	r.cacheMu.Unlock()
}

func (r *Registry) register(stream agentv1.AgentService_ConnectServer) (*pmmAgentInfo, error) {
	ctx := stream.Context()
	l := logger.Get(ctx)
	r.mConnects.Inc()

	agentMD, err := agentv1.ReceiveAgentConnectMetadata(stream)
	if err != nil {
		return nil, err
	}
	var node *models.Node
	err = r.db.InTransaction(func(tx *reform.TX) error {
		node, err = r.authenticate(ctx, agentMD, tx.Querier)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		l.Warnf("Failed to authenticate connected pmm-agent %+v.", agentMD)
		return nil, err
	}
	l.Infof("Connected pmm-agent: %+v.", agentMD)

	serverMD := agentv1.ServerConnectMetadata{
		AgentRunsOnNodeID: node.NodeID,
		NodeName:          node.NodeName,
		ServerVersion:     version.Version,
	}
	l.Debugf("Sending metadata: %+v.", serverMD)
	err = agentv1.SendServerConnectMetadata(stream, &serverMD)
	if err != nil {
		return nil, err
	}

	currentAgent, err := r.get(agentMD.ID)
	if err == nil {
		// pmm-agent with the same ID can still be connected in two cases:
		//   1. Someone uses the same ID by mistake, glitch, or malicious intent.
		//   2. pmm-agent detects broken connection and reconnects,
		//      but pmm-managed still thinks that the previous connection is okay.
		// If agent respond with pong (no error) new connection is not established,
		// so we return AlreadyExists error. Otherwise we kick the previous connection
		// and proceed with the new one.
		//
		// The ping is bounded: a silently dropped connection never produces a pong, and waiting
		// for one would block this registration until the kernel's TCP retransmission timeout
		// expires (~15 minutes), rejecting every reconnect attempt in the meantime (PMM-15310).
		pingCtx, cancelPing := context.WithTimeout(ctx, staleConnectionProbeTimeout)
		err := r.ping(pingCtx, currentAgent)
		cancelPing()
		if err == nil {
			return nil, status.Errorf(codes.AlreadyExists, "pmm-agent with ID %q is already connected.", agentMD.ID)
		}

		l.Warningf("Failed to ping pmm-agent with ID %q: %v", agentMD.ID, err)
		r.kickConn(ctx, currentAgent)
		l.Warningf("pmm-agent with ID %q is kicked.", agentMD.ID)
	}
	r.rw.Lock()
	defer r.rw.Unlock()

	if _, ok := r.agents[agentMD.ID]; ok {
		// Another connection for the same ID finished registering while we were probing, so it is
		// newer than the one we probed. It wins: overwriting it here would leave its handler
		// running and its stream alive with no registry entry, which is the state that makes
		// pmm-managed report a connected agent as disconnected (PMM-15310).
		return nil, status.Errorf(codes.AlreadyExists, "pmm-agent with ID %q is already connected.", agentMD.ID)
	}

	agent := &pmmAgentInfo{
		channel:         channel.New(ctx, stream),
		id:              agentMD.ID,
		stateChangeChan: make(chan struct{}, 1),
		kickChan:        make(chan struct{}),
		connectionID:    models.NewConnectionID(r.haService.Params().NodeID),
	}
	r.agents[agentMD.ID] = agent

	// Only persist is_connected to database when HA is enabled
	if r.haService.Params().Enabled {
		err = r.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			a, err := models.FindAgentByID(tx.Querier, agentMD.ID)
			if err != nil {
				return fmt.Errorf("failed to find agent: %w", err)
			}
			a.IsConnected = true
			a.ConnectionID = &agent.connectionID
			err = tx.UpdateColumns(a, "is_connected", "connection_id", "updated_at")
			if err != nil {
				return fmt.Errorf("failed to update agent: %w", err)
			}
			return nil
		})
		if err != nil {
			delete(r.agents, agentMD.ID)
			return nil, fmt.Errorf("failed to persist the connection status for agent %s: %w", agentMD.ID, err)
		}

		r.cacheMu.Lock()
		r.connectionCache[agentMD.ID] = connectionCacheEntry{owner: r.haService.Params().NodeID, connectionID: agent.connectionID}
		r.cacheMu.Unlock()
	}

	return agent, nil
}

func (r *Registry) authenticate(ctx context.Context, md *agentv1.AgentConnectMetadata, q *reform.Querier) (*models.Node, error) {
	if md.ID == "" {
		return nil, status.Error(codes.PermissionDenied, "Empty Agent ID.")
	}

	// Get agent ID
	agent, err := models.FindAgentByID(q, md.ID)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, status.Errorf(codes.PermissionDenied, "No Agent with ID %q.", md.ID)
		}
		return nil, fmt.Errorf("failed to find agent: %w", err)
	}

	if agent.AgentType != models.PMMAgentType {
		return nil, status.Errorf(codes.PermissionDenied, "No pmm-agent with ID %q.", md.ID)
	}

	runsOnNodeID := pointer.GetString(agent.RunsOnNodeID)
	if runsOnNodeID == "" {
		return nil, status.Errorf(codes.PermissionDenied, "Can't get 'runs_on_node_id' for pmm-agent with ID %q.", md.ID)
	}

	err = r.checkAgentIdentity(ctx, q, md.ID, runsOnNodeID)
	if err != nil {
		return nil, err
	}

	// Get agent version
	agentVersion, err := version.Parse(md.Version)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Can't parse 'version' for pmm-agent with ID %q.", md.ID)
	}

	err = r.addOrRemoveVMAgent(q, md.ID, runsOnNodeID)
	if err != nil {
		return nil, err
	}

	err = r.addNomadAgentToPMMAgent(q, md.ID, runsOnNodeID, agentVersion)
	if err != nil {
		return nil, err
	}

	agent.Version = &md.Version
	err = q.UpdateColumns(agent, "version", "updated_at")
	if err != nil {
		return nil, fmt.Errorf("failed to update agent: %w", err)
	}

	node, err := models.FindNodeByID(q, runsOnNodeID)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Can't retrieve node ID for pmm-agent with ID %q.", md.ID)
	}

	return node, nil
}

// unregister removes pmm-agent with given ID from the registry.
//
// If conn is not nil, the agent is removed only while it is still the registered connection.
// A connection that took a long time to die must not evict the one that already replaced it,
// or the agent stays connected while pmm-managed reports it as disconnected forever (PMM-15310).
func (r *Registry) unregister(ctx context.Context, pmmAgentID, disconnectReason string, conn *pmmAgentInfo) *pmmAgentInfo {
	agent := r.removeConn(ctx, pmmAgentID, disconnectReason, conn)
	if agent != nil && r.haService.Params().Enabled {
		r.persistDisconnect(ctx, agent)
	}

	return agent
}

// removeConn removes the connection of pmm-agent with given ID from the registry, see unregister.
func (r *Registry) removeConn(ctx context.Context, pmmAgentID, disconnectReason string, conn *pmmAgentInfo) *pmmAgentInfo {
	r.rw.Lock()
	defer r.rw.Unlock()

	// We do not check that pmmAgentID is in fact ID of existing pmm-agent because
	// it may be already deleted from the database, that's why we unregister it.

	agent := r.agents[pmmAgentID]
	if agent == nil {
		return nil
	}
	if conn != nil && agent != conn {
		logger.Get(ctx).Debugf("Skipping unregistration of a superseded connection for agent %s.", pmmAgentID)
		return nil
	}

	// Counted only once the connection is actually being unregistered: the guards above are
	// routine when connections race, and counting them inflates the metric (PMM-15310).
	r.mDisconnects.WithLabelValues(disconnectReason).Inc()

	delete(r.agents, pmmAgentID)
	r.roster.clear(pmmAgentID)

	return agent
}

// persistDisconnect records in HA mode that the given connection of a pmm-agent is gone.
//
// The write happens outside the registry lock, so a slow database does not hold up every other
// agent. It only applies to the connection it is made for: by the time it lands, the agent may
// have connected again, to this PMM Server or another one, and that newer status must stay.
func (r *Registry) persistDisconnect(ctx context.Context, conn *pmmAgentInfo) {
	// By now the stream the pmm-agent was connected over is usually done, and so is its context.
	// The disconnect is persisted regardless: IsConnected reads it back from the database in HA
	// mode, so a failed update keeps reporting the agent as connected until it connects again.
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectionStatusTimeout)
	defer cancel()

	_, err := r.db.WithContext(dbCtx).Exec(
		"UPDATE agents SET is_connected = false, updated_at = $1 WHERE agent_id = $2 AND connection_id = $3",
		models.Now(), conn.id, conn.connectionID,
	)
	if err != nil {
		// Log but don't fail - agent is already disconnected from the registry
		logger.Get(ctx).Errorf("Failed to update the connection status for agent %s: %v", conn.id, err)
	}

	// A newer connection may have registered on this replica during the write, and must stay cached.
	r.cacheMu.Lock()
	if r.connectionCache[conn.id].connectionID == conn.connectionID {
		delete(r.connectionCache, conn.id)
	}
	r.cacheMu.Unlock()
}

// ping sends Ping message to given Agent, waits for Pong and observes round-trip time and clock drift.
// It gives up when ctx is done, so callers are expected to pass a context with a deadline.
func (r *Registry) ping(ctx context.Context, agent *pmmAgentInfo) error {
	l := logger.Get(ctx)
	start := time.Now()
	resp, err := agent.channel.SendAndWaitResponse(ctx, &agentv1.Ping{})
	if err != nil {
		return err
	}
	if resp == nil {
		return errors.New("pong is not received, response is nil")
	}
	roundtrip := time.Since(start)
	agentTime := resp.(*agentv1.Pong).CurrentTime.AsTime() //nolint:forcetypeassert
	clockDrift := agentTime.Sub(start) - roundtrip/2       //nolint:mnd
	if clockDrift < 0 {
		clockDrift = -clockDrift
	}
	l.Debugf("Round-trip time: %s. Estimated clock drift: %s.", roundtrip, clockDrift)
	r.mRoundTrip.Observe(roundtrip.Seconds())
	r.mClockDrift.Observe(clockDrift.Seconds())
	return nil
}

// addOrRemoveVMAgent - creates vmAgent agentType if pmm-agent's version supports it and agent does not exist yet,
// otherwise ensures that vmAgent does not start for pmm-agent when pmm-agent's agents don't have push_metrics mode,
// removes it if needed.
func (r *Registry) addOrRemoveVMAgent(q *reform.Querier, pmmAgentID, runsOnNodeID string) error {
	return r.addVMAgentToPMMAgent(q, pmmAgentID, runsOnNodeID)
}

func (r *Registry) addVMAgentToPMMAgent(q *reform.Querier, pmmAgentID, runsOnNodeID string) error {
	if runsOnNodeID == models.PMMServerNodeID && !r.isExternalVM {
		return nil
	}
	vmAgent, err := models.FindAgents(q, models.AgentFilters{PMMAgentID: pmmAgentID, AgentType: new(models.VMAgentType)})
	if err != nil {
		return status.Errorf(codes.Internal, "Can't get 'vmAgent' for pmm-agent with ID %q", pmmAgentID)
	}
	if len(vmAgent) == 0 {
		_, err = models.CreateAgent(q, models.VMAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgentID,
			NodeID:     runsOnNodeID,
			ExporterOptions: models.ExporterOptions{
				PushMetrics: true,
			},
		})
		if err != nil {
			return fmt.Errorf("can't create 'vmAgent' for pmm-agent with ID %q: %w", pmmAgentID, err)
		}
	}
	return nil
}

func (r *Registry) addNomadAgentToPMMAgent(q *reform.Querier, pmmAgentID, runsOnNodeID string, pmmAgentVersion *version.Parsed) error {
	if !pmmAgentVersion.IsFeatureSupported(version.NomadAgentSupportVersion) {
		return nil
	}
	nomadClient, err := models.FindAgents(q, models.AgentFilters{PMMAgentID: pmmAgentID, AgentType: new(models.NomadAgentType)})
	if err != nil {
		return status.Errorf(codes.Internal, "Can't get 'nomadClient' for pmm-agent with ID %q", pmmAgentID)
	}
	if len(nomadClient) == 0 {
		_, err = models.CreateAgent(q, models.NomadAgentType, &models.CreateAgentParams{
			PMMAgentID: pmmAgentID,
			NodeID:     runsOnNodeID,
		})
		if err != nil {
			return fmt.Errorf("can't create 'nomadClient' for pmm-agent with ID %q: %w", pmmAgentID, err)
		}
	}
	return nil
}

// Kick unregisters and forcefully disconnects pmm-agent with given ID, whichever connection is
// registered for it. Use it for explicit, forced kicks.
func (r *Registry) Kick(ctx context.Context, pmmAgentID string) {
	r.kick(ctx, pmmAgentID, nil)
}

// kickConn unregisters and forcefully disconnects the given connection, but only while it is
// still the registered one. Concurrent registrations can probe the same stale connection, and
// the one that loses the race must not disconnect the connection that replaced it (PMM-15310).
func (r *Registry) kickConn(ctx context.Context, conn *pmmAgentInfo) {
	r.kick(ctx, conn.id, conn)
}

func (r *Registry) kick(ctx context.Context, pmmAgentID string, conn *pmmAgentInfo) {
	// unregister returns the connection only to the caller that actually removed it,
	// so kickChan is closed exactly once.
	agent := r.unregister(ctx, pmmAgentID, "kick", conn)
	if agent == nil {
		return
	}

	l := logger.Get(ctx)
	l.Debugf("pmm-agent with ID %s will be kicked in a moment.", pmmAgentID)

	// see Run method
	close(agent.kickChan)

	// Do not close agent.stateChangeChan to avoid breaking RequestStateUpdate;
	// closing agent.kickChan is enough to exit runStateChangeHandler goroutine.
}

func (r *Registry) get(pmmAgentID string) (*pmmAgentInfo, error) {
	r.rw.RLock()
	pmmAgent := r.agents[pmmAgentID]
	r.rw.RUnlock()
	if pmmAgent != nil {
		return pmmAgent, nil
	}

	// In HA mode a replica reaches only the pmm-agents connected to it, and the leader serves the API (PMM-15684).
	if ha := r.haService.Params(); ha.Enabled {
		if owner, ok := r.connectionOwner(pmmAgentID); ok && owner != ha.NodeID {
			replica := "another PMM Server replica"
			if owner != "" {
				replica = "PMM Server replica " + owner
			}
			return nil, status.Errorf(codes.FailedPrecondition,
				"pmm-agent with ID %s is connected to %s, not to %s; in HA mode, a PMM Server replica can reach only the pmm-agents connected to it",
				pmmAgentID, replica, ha.NodeID)
		}
	}

	return nil, status.Errorf(codes.FailedPrecondition, "pmm-agent with ID %s is not currently connected", pmmAgentID)
}

// connectionOwner returns the replica holding the pmm-agent's connection as cached in HA mode. A fresh
// cache answers misses too, otherwise every exporter ID costs a query.
func (r *Registry) connectionOwner(pmmAgentID string) (string, bool) {
	if r.connectionCacheExpired() {
		r.rebuildMu.Lock()
		// Concurrent callers share a single rebuild.
		if r.connectionCacheExpired() {
			r.rebuildConnectionCache()
		}
		r.rebuildMu.Unlock()
	}

	r.cacheMu.RLock()
	defer r.cacheMu.RUnlock()
	entry, ok := r.connectionCache[pmmAgentID]
	return entry.owner, ok
}

// Describe implements prometheus.Collector.
func (r *Registry) Describe(ch chan<- *prom.Desc) {
	r.mConnects.Describe(ch)
	r.mDisconnects.Describe(ch)
	r.mRoundTrip.Describe(ch)
	r.mClockDrift.Describe(ch)
	r.mAgents.Describe(ch)
}

// Collect implement prometheus.Collector.
func (r *Registry) Collect(ch chan<- prom.Metric) {
	r.rw.RLock()

	for _, agent := range r.agents {
		m := agent.channel.Metrics()

		ch <- prom.MustNewConstMetric(mSentDesc, prom.CounterValue, m.Sent, agent.id)
		ch <- prom.MustNewConstMetric(mRecvDesc, prom.CounterValue, m.Recv, agent.id)
		ch <- prom.MustNewConstMetric(mResponsesDesc, prom.GaugeValue, m.Responses, agent.id)
		ch <- prom.MustNewConstMetric(mRequestsDesc, prom.GaugeValue, m.Requests, agent.id)
	}
	r.rw.RUnlock()

	r.mAgents.Collect(ch)
	r.mConnects.Collect(ch)
	r.mDisconnects.Collect(ch)
	r.mRoundTrip.Collect(ch)
	r.mClockDrift.Collect(ch)
}

// KickAll sends a signal to all registered agents in the registry to perform a kick action.
func (r *Registry) KickAll(ctx context.Context) {
	for _, agentInfo := range r.agents {
		r.Kick(ctx, agentInfo.id)
	}
}

// check interfaces.
var (
	_ prom.Collector = (*Registry)(nil)
)

// checkAgentIdentity confirms that whoever opened this stream is entitled to act as this
// agent. Until PMM issued agent tokens of its own there was nothing to check an agent
// against: the ID is asserted by the caller, so any credential that got past the auth layer
// could act as any agent.
//
// Two rules, matching the two ways a connection can arrive:
//
//   - With a PMM-issued token: the token resolves to a node, and that node must be the one
//     the agent runs on. A node's token can therefore only ever act as its own agents.
//   - With no credential at all: the connection was admitted by the loopback exception for
//     PMM Server's built-in agent, which holds no credentials. Confine it to an agent
//     running on the PMM Server node so that exception cannot be used to impersonate a
//     remote node's agent.
//
// Agents registered before PMM issued its own tokens present a Grafana service token. Those
// are resolved by the auth layer against Grafana and are left alone here, so upgrading a
// server does not disconnect the fleet.
func (r *Registry) checkAgentIdentity(ctx context.Context, q *reform.Querier, agentID, runsOnNodeID string) error {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		// No credentials: only PMM Server's own agent may connect this way.
		node, err := models.FindNodeByID(q, runsOnNodeID)
		if err != nil {
			return err
		}
		if !node.IsPMMServerNode {
			return status.Errorf(codes.PermissionDenied, "Agent with ID %s must authenticate.", agentID)
		}

		return nil
	}

	token := auth.GetTokenFromHeaders(authHeaders)
	if !models.IsAgentToken(token) {
		// A Grafana service token, already resolved by the auth layer.
		return nil
	}

	tokenNodeID, err := models.FindNodeIDByAgentToken(q, token)
	if err != nil {
		return status.Errorf(codes.PermissionDenied, "Agent with ID %s presented an unknown token.", agentID)
	}
	if tokenNodeID != runsOnNodeID {
		return status.Errorf(codes.PermissionDenied, "Agent with ID %s does not belong to this token's node.", agentID)
	}

	return nil
}

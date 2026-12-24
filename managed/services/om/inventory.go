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
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/xdg-go/stringprep"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
)

// maxInventoryRunLimit matches ListInventoryRunsRequest.limit's lte: 100 and the app's le=100,
// since the limit is forwarded to PMM Extensions verbatim.
const (
	defaultInventoryRunLimit = 20
	maxInventoryRunLimit     = 100

	extensionsNotConfigured = "PMM Extensions is not configured, set PMM_ENABLE_EXTENSIONS=1 on PMM Server"
)

func (s *Service) inventoryProbe() (extensionsApp, error) {
	if s.probe == nil {
		return extensionsApp{}, status.Error(codes.FailedPrecondition, extensionsNotConfigured)
	}
	return s.probe.app, nil
}

// ListInventoryHosts returns every host the inventory app has a row for.
func (s *Service) ListInventoryHosts(ctx context.Context, req *omv1.ListInventoryHostsRequest) (*omv1.ListInventoryHostsResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	if req.HasService != nil {
		query.Set("has_service", strconv.FormatBool(req.GetHasService()))
	}
	if req.Failing != nil {
		query.Set("failing", strconv.FormatBool(req.GetFailing()))
	}
	if req.Executor != nil {
		query.Set("executor", strconv.FormatBool(req.GetExecutor()))
	}

	hosts, err := fetchAllPages(func(offset, limit int) (extensionsPage[extensionsHost], error) {
		pageQuery := url.Values{}
		maps.Copy(pageQuery, query)
		pageQuery.Set("offset", strconv.Itoa(offset))
		pageQuery.Set("limit", strconv.Itoa(limit))
		page := extensionsPage[extensionsHost]{}
		call := inventoryCall{method: http.MethodGet, path: "hosts", query: pageQuery}
		err := probe.call(ctx, call, &page)
		return page, err
	})
	if err != nil {
		return nil, err
	}

	inventory, err := s.readPMMInventory()
	if err != nil {
		return nil, err
	}

	support := s.readInstallSupport(ctx)
	now := time.Now()
	response := &omv1.ListInventoryHostsResponse{Hosts: make([]*omv1.InventoryHost, 0, len(hosts))}
	for _, host := range hosts {
		proto := inventoryHostToProto(host, inventory.node(host.NodeID, host.Services), support, now)
		if req.AutomationEligible != nil && proto.AutomationEligible != req.GetAutomationEligible() {
			continue
		}
		response.Hosts = append(response.Hosts, proto)
	}
	return response, nil
}

// pmmNodeFacts is what PMM's own inventory says about one node.
type pmmNodeFacts struct {
	pmmAgentConnected bool
	isPMMServer       bool
	hasMongoDBService bool
}

// pmmInventory is PMM's own inventory of the nodes Operations may install onto, fresher than PMM Extensions' synced copy.
type pmmInventory struct {
	connected    map[string]bool
	servers      map[string]bool
	mongoDBNodes map[string]bool
	mongoDBIDs   map[string]bool
}

// node counts a service PMM Extensions attached to the node only while PMM still has it, since PMM
// Extensions also attaches services by address and keeps ones PMM has deleted.
func (i pmmInventory) node(nodeID string, attached []extensionsService) pmmNodeFacts {
	return pmmNodeFacts{
		pmmAgentConnected: i.connected[nodeID],
		isPMMServer:       i.servers[nodeID],
		hasMongoDBService: i.mongoDBNodes[nodeID] || slices.ContainsFunc(attached,
			func(service extensionsService) bool { return i.mongoDBIDs[service.ServiceID] }),
	}
}

func (s *Service) readPMMInventory() (pmmInventory, error) {
	connected, err := s.pmmAgentConnectedByNode()
	if err != nil {
		return pmmInventory{}, err
	}
	servers, err := s.pmmServerNodeIDs()
	if err != nil {
		return pmmInventory{}, err
	}
	mongoDBServices, err := s.mongoDBServices()
	if err != nil {
		return pmmInventory{}, err
	}
	mongoDBNodes := make(map[string]bool, len(mongoDBServices))
	mongoDBIDs := make(map[string]bool, len(mongoDBServices))
	for _, service := range mongoDBServices {
		mongoDBNodes[service.NodeID] = true
		mongoDBIDs[service.ServiceID] = true
	}
	return pmmInventory{
		connected:    connected,
		servers:      servers,
		mongoDBNodes: mongoDBNodes,
		mongoDBIDs:   mongoDBIDs,
	}, nil
}

func (s *Service) mongoDBServices() ([]*models.Service, error) {
	if s.db == nil {
		return nil, nil
	}
	services, err := models.FindServices(s.db.Querier, models.ServiceFilters{ServiceType: new(models.MongoDBServiceType)})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list MongoDB services: %s", err)
	}
	return services, nil
}

func (s *Service) pmmAgentConnectedByNode() (map[string]bool, error) {
	if s.agents == nil {
		return nil, nil //nolint:nilnil // absent registry: every lookup below reads as not connected
	}
	agentType := models.PMMAgentType
	pmmAgents, err := models.FindAgents(s.db.Querier, models.AgentFilters{AgentType: &agentType})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list pmm-agents: %s", err)
	}
	connected := make(map[string]bool, len(pmmAgents))
	for _, agent := range pmmAgents {
		if agent.RunsOnNodeID == nil {
			continue
		}
		connected[*agent.RunsOnNodeID] = s.agents.IsConnected(agent.AgentID)
	}
	return connected, nil
}

func (s *Service) pmmServerNodeIDs() (map[string]bool, error) {
	if s.db == nil {
		return nil, nil //nolint:nilnil // absent store: every lookup below reads as "not the server"
	}
	nodes, err := models.FindNodes(s.db.Querier, models.NodeFilters{})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list nodes: %s", err)
	}
	servers := make(map[string]bool, 1)
	for _, node := range nodes {
		if node.IsPMMServerNode {
			servers[node.NodeID] = true
		}
	}
	return servers, nil
}

// GetInventoryHost returns one host.
func (s *Service) GetInventoryHost(ctx context.Context, req *omv1.GetInventoryHostRequest) (*omv1.GetInventoryHostResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	host := extensionsHost{}
	call := inventoryCall{method: http.MethodGet, path: inventoryPath("hosts", req.GetNodeId())}
	err = probe.call(ctx, call, &host)
	if err != nil {
		return nil, err
	}

	inventory, err := s.readPMMInventory()
	if err != nil {
		return nil, err
	}
	support := s.readInstallSupport(ctx)
	return &omv1.GetInventoryHostResponse{
		Host: inventoryHostToProto(host, inventory.node(host.NodeID, host.Services), support, time.Now()),
	}, nil
}

// DeleteInventoryHost forgets a host and the services on it.
// It is not suppression: a host PMM still knows about returns on the next refresh.
func (s *Service) DeleteInventoryHost(ctx context.Context, req *omv1.DeleteInventoryHostRequest) (*omv1.DeleteInventoryHostResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	call := inventoryCall{method: http.MethodDelete, path: inventoryPath("hosts", req.GetNodeId())}
	err = probe.call(ctx, call, nil)
	if err != nil {
		return nil, err
	}
	return &omv1.DeleteInventoryHostResponse{}, nil
}

// ListInventoryServices returns every service the inventory app has a row for.
func (s *Service) ListInventoryServices(ctx context.Context, req *omv1.ListInventoryServicesRequest) (*omv1.ListInventoryServicesResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	if nodeID := req.GetNodeId(); nodeID != "" {
		query.Set("node_id", nodeID)
	}
	if req.Failing != nil {
		query.Set("failing", strconv.FormatBool(req.GetFailing()))
	}

	services, err := fetchAllPages(func(offset, limit int) (extensionsPage[extensionsService], error) {
		pageQuery := url.Values{}
		maps.Copy(pageQuery, query)
		pageQuery.Set("offset", strconv.Itoa(offset))
		pageQuery.Set("limit", strconv.Itoa(limit))
		page := extensionsPage[extensionsService]{}
		call := inventoryCall{method: http.MethodGet, path: "services", query: pageQuery}
		err := probe.call(ctx, call, &page)
		return page, err
	})
	if err != nil {
		return nil, err
	}

	response := &omv1.ListInventoryServicesResponse{Services: make([]*omv1.InventoryService, 0, len(services))}
	for _, service := range services {
		response.Services = append(response.Services, inventoryServiceToProto(service))
	}
	return response, nil
}

// GetInventoryService returns one service.
func (s *Service) GetInventoryService(ctx context.Context, req *omv1.GetInventoryServiceRequest) (*omv1.GetInventoryServiceResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	service := extensionsService{}
	call := inventoryCall{method: http.MethodGet, path: inventoryPath("services", req.GetServiceId())}
	err = probe.call(ctx, call, &service)
	if err != nil {
		return nil, err
	}
	return &omv1.GetInventoryServiceResponse{Service: inventoryServiceToProto(service)}, nil
}

// DeleteInventoryService forgets one service.
func (s *Service) DeleteInventoryService(ctx context.Context, req *omv1.DeleteInventoryServiceRequest) (*omv1.DeleteInventoryServiceResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	call := inventoryCall{method: http.MethodDelete, path: inventoryPath("services", req.GetServiceId())}
	err = probe.call(ctx, call, nil)
	if err != nil {
		return nil, err
	}
	return &omv1.DeleteInventoryServiceResponse{}, nil
}

// ListInventoryRuns returns the inventory app's refresh history.
func (s *Service) ListInventoryRuns(ctx context.Context, req *omv1.ListInventoryRunsRequest) (*omv1.ListInventoryRunsResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	since, until := req.GetSince(), req.GetUntil()
	if since != nil && until != nil && until.AsTime().Before(since.AsTime()) {
		return nil, status.Error(codes.InvalidArgument, "until must not be before since")
	}

	limit := req.GetLimit()
	switch {
	case limit <= 0:
		limit = defaultInventoryRunLimit
	case limit > maxInventoryRunLimit:
		limit = maxInventoryRunLimit
	}
	query := url.Values{"limit": []string{strconv.FormatInt(int64(limit), 10)}}
	if since != nil {
		query.Set("since", since.AsTime().UTC().Format(time.RFC3339Nano))
	}
	if until != nil {
		query.Set("until", until.AsTime().UTC().Format(time.RFC3339Nano))
	}

	runs := []extensionsRun{}
	call := inventoryCall{method: http.MethodGet, path: "runs", query: query}
	err = probe.call(ctx, call, &runs)
	if err != nil {
		return nil, err
	}

	response := &omv1.ListInventoryRunsResponse{Runs: make([]*omv1.InventoryRun, 0, len(runs))}
	for _, run := range runs {
		response.Runs = append(response.Runs, inventoryRunToProto(run))
	}
	return response, nil
}

// GetInventoryRun returns one refresh.
func (s *Service) GetInventoryRun(ctx context.Context, req *omv1.GetInventoryRunRequest) (*omv1.GetInventoryRunResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	run := extensionsRun{}
	call := inventoryCall{method: http.MethodGet, path: inventoryPath("runs", req.GetRunId())}
	err = probe.call(ctx, call, &run)
	if err != nil {
		return nil, err
	}
	return &omv1.GetInventoryRunResponse{
		Run:      inventoryRunToProto(run),
		Entities: inventoryRunEntitiesToProto(run.Nodes),
	}, nil
}

// TriggerInventoryRefresh probes the estate, or the named hosts within it.
// It returns once the refresh is accepted; the app judges conflicts per host.
func (s *Service) TriggerInventoryRefresh(ctx context.Context, req *omv1.TriggerInventoryRefreshRequest) (*omv1.TriggerInventoryRefreshResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	// A nil slice marshals as JSON null, which the app rejects; an empty list means the whole estate.
	nodeIDs := req.GetNodeIds()
	if nodeIDs == nil {
		nodeIDs = []string{}
	}
	body := map[string]any{"node_ids": nodeIDs}

	accepted := struct {
		RunID     string   `json:"run_id"`
		Status    string   `json:"status"`
		StartedAt *string  `json:"started_at"`
		Scope     []string `json:"scope"`
	}{}
	call := inventoryCall{method: http.MethodPost, path: "runs", body: body}
	err = probe.call(ctx, call, &accepted)
	if err != nil {
		return nil, err
	}

	response := &omv1.TriggerInventoryRefreshResponse{
		RunId:  accepted.RunID,
		Status: extensionsRunStatusToProto(accepted.Status),
		Scope:  accepted.Scope,
	}
	if accepted.StartedAt != nil {
		if parsed := parseSepTime(*accepted.StartedAt); parsed != nil {
			response.StartTime = parsed
		}
	}
	return response, nil
}

// memberConfigViolations lists the member settings that break the member and election rules an install
// needs, and any set for a host outside node_ids.
func memberConfigViolations(nodeIDs, names []string, memberConfigs map[string]*omv1.BootstrapMemberConfig) []string {
	var violations []string
	for _, nodeID := range slices.Sorted(maps.Keys(memberConfigs)) {
		member := memberConfigs[nodeID]
		i := slices.Index(nodeIDs, nodeID)
		if i < 0 {
			violations = append(violations, fmt.Sprintf(
				"member_configs names host %s, which is not in node_ids", nodeID,
			))
			continue
		}
		// MongoDB requires a delayed member to have priority 0, and PMM Extensions requires it not to vote. Unset
		// counts as wrong, since unset means MongoDB's defaults of priority 1 and a vote.
		if member.GetDelaySecs() > 0 && (member.Priority == nil || *member.Priority != 0 || member.Votes == nil || *member.Votes) {
			violations = append(violations, fmt.Sprintf(
				"host %s: a delayed member (delay_secs > 0) must also set priority 0 and votes off", names[i],
			))
		}
		// MongoDB refuses a hidden member that can be elected; unset priority means the default of 1.
		if member.GetHidden() && (member.Priority == nil || *member.Priority > 0) {
			violations = append(violations, fmt.Sprintf(
				"host %s: a hidden member must also set priority 0, since MongoDB will not elect a member that clients cannot see", names[i],
			))
		}
	}

	// Counted over node_ids: a host absent from member_configs keeps MongoDB's defaults, so it both
	// votes and can be elected.
	voters, electable := 0, 0
	for _, nodeID := range nodeIDs {
		member, named := memberConfigs[nodeID]
		if !named || member.Votes == nil || *member.Votes {
			voters++
		}
		if !named || member.Priority == nil || *member.Priority > 0 {
			electable++
		}
	}
	if voters == 0 {
		violations = append(violations,
			"member_configs leaves no host with a vote; a replica set needs at least one voting member")
	}
	if electable == 0 {
		violations = append(violations,
			"member_configs leaves every host with priority 0; a replica set needs at least one member that can become primary")
	}
	return violations
}

// runIgnoredSettings names the requested settings the accepted run does not echo back, or "".
// An om_bootstrap older than these fields accepts the request but silently ignores them.
func runIgnoredSettings(planned extensionsTriggerBootstrapRunRequest, accepted *extensionsBootstrapRun) string {
	var ignored []string
	if planned.DataPath != "" && accepted.DataPath != planned.DataPath {
		ignored = append(ignored, "the data path")
	}
	if planned.LogPath != "" && accepted.LogPath != planned.LogPath {
		ignored = append(ignored, "the log path")
	}
	if planned.Port != 0 && accepted.Port != planned.Port {
		ignored = append(ignored, "the port")
	}
	if planned.BindIP != "" && accepted.BindIP != planned.BindIP {
		ignored = append(ignored, "the bind address")
	}
	for host, member := range planned.MemberConfigs {
		got, ok := accepted.MemberConfigs[host]
		if !ok || !sameMemberConfig(got, member) {
			ignored = append(ignored, "the per-member replica-set settings")
			break
		}
	}
	if planned.CreateAdminUser && !accepted.CreateAdminUser {
		ignored = append(ignored, "the administrator user")
	}
	return strings.Join(ignored, ", ")
}

// sameMemberConfig compares requested and accepted settings for one host. Optional fields left unset
// are skipped, since the app echoes back its own default for them.
func sameMemberConfig(accepted, planned extensionsMemberConfig) bool {
	if pointer.GetUint32(planned.Priority) != pointer.GetUint32(accepted.Priority) && planned.Priority != nil {
		return false
	}
	if planned.Votes != nil && pointer.GetBool(planned.Votes) != pointer.GetBool(accepted.Votes) {
		return false
	}
	if planned.BindIP != nil && pointer.GetString(planned.BindIP) != pointer.GetString(accepted.BindIP) {
		return false
	}
	return planned.Hidden == accepted.Hidden && planned.DelaySecs == accepted.DelaySecs
}

// abandonRun cancels a run PMM cannot carry through, best-effort.
func (s *Service) abandonRun(ctx context.Context, runID, reason string) {
	s.l.Warnf("bootstrap run %s: cancelling it: %s", runID, reason)
	_, err := s.bootstrap.cancelRun(ctx, runID)
	if err != nil {
		s.l.Warnf("bootstrap run %s: failed to cancel it: %s", runID, err)
	}
}

// newAdminSecret returns a secret for the named administrator (nil if none) and any password PMM generated.
func newAdminSecret(req *omv1.TriggerHostBootstrapRequest) (*models.OmBootstrapSecret, string, error) {
	username, password := req.GetAdminUsername(), req.GetAdminPassword()
	if username == "" {
		if password != "" {
			return nil, "", status.Error(codes.InvalidArgument, "admin_password needs admin_username")
		}
		return nil, "", nil
	}
	if username == bootstrapMongoDBUsername {
		return nil, "", status.Errorf(codes.InvalidArgument,
			"admin_username %s is reserved for PMM's monitoring user", bootstrapMongoDBUsername)
	}
	generated := ""
	if password == "" {
		generated = rand.Text()
		password = generated
	}
	// mongod runs a SCRAM-SHA-256 password through SASLprep, so one it rejects would fail every createUser attempt.
	_, err := stringprep.SASLprep.Prepare(password)
	if err != nil {
		return nil, "", status.Errorf(codes.InvalidArgument,
			"admin_password has characters MongoDB does not accept in a password: %s", err)
	}

	secret, err := newBootstrapSecret(false)
	if err != nil {
		return nil, "", status.Errorf(codes.Internal, "failed to generate the run's credentials: %s", err)
	}
	secret.AdminUsername, secret.AdminPassword = models.OmAdminUsername(username), models.OmAdminPassword(password)
	return secret, generated, nil
}

// executorReason says why nothing can be dispatched to this host, or "" when its automation agent can run jobs.
func executorReason(host extensionsHost, executor *omv1.InventoryExecutor) string {
	// These strings are shown on the Nodes page and in the install wizard, so they do not name the scheduler.
	if host.ExecutorHost == nil || *host.ExecutorHost == "" || executor == nil || !executor.GetReachable() {
		return "this node has no automation agent that answers"
	}
	if !executor.GetDriverHealthy() {
		return "this node's automation agent cannot run jobs"
	}
	return ""
}

// hostNotReadyReasons returns why an install on this node would fail, and whether those reasons are properties of the node.
func hostNotReadyReasons(
	host extensionsHost,
	node pmmNodeFacts,
	executor *omv1.InventoryExecutor,
	support installSupport,
	now time.Time,
) ([]string, bool) {
	var reasons []string
	if !node.pmmAgentConnected {
		reasons = append(reasons, "PMM Client is not installed or not connected")
	}
	unusable := executorReason(host, executor)
	if unusable != "" {
		reasons = append(reasons, unusable)
	}
	if host.FailingSince != nil {
		reason := "the scans of this node have been failing for " + services.FormatAge(now.Sub(*host.FailingSince))
		if host.LastError != nil && *host.LastError != "" {
			reason += ": " + *host.LastError
		}
		reasons = append(reasons, reason)
	}
	releaseReason, byDesign := support.releaseReason(host.Observed)
	if releaseReason != "" {
		reasons = append(reasons, releaseReason)
	}
	repo, _ := host.Observed["repo"].(map[string]any)
	reachable := observedBool(repo, "reachable")
	if reachable != nil && !*reachable {
		reason := "the last scan could not reach Percona's repository"
		detail := observedString(repo, "error")
		if detail != nil {
			reason += ": " + *detail
		}
		reasons = append(reasons, reason)
	}
	// A scan leaves out a fact it found nothing for, so one that reported the OS and no package manager found none.
	_, hasPackageManager := host.Observed["package_manager"]
	if observedString(host.Observed, "os_id") != nil && !hasPackageManager {
		reasons = append(reasons, "the last scan found no package manager on this node")
	}
	if host.Address == nil || *host.Address == "" {
		reasons = append(reasons, "PMM has no address for this node")
	}
	return reasons, byDesign
}

// refuseBootstrapProblems rejects the request with every problem PMM can see before a run exists, and
// otherwise returns the one OS the selected nodes share.
func (s *Service) refuseBootstrapProblems(
	ctx context.Context,
	req *omv1.TriggerHostBootstrapRequest,
	hosts []extensionsHost,
	support installSupport,
) (string, error) {
	inventory, err := s.readPMMInventory()
	if err != nil {
		return "", err
	}
	nodeIDs := req.GetNodeIds()
	names := make([]string, len(hosts))
	for i, host := range hosts {
		names[i] = cmp.Or(host.Name, nodeIDs[i])
	}

	var problems []string
	violations := memberConfigViolations(nodeIDs, names, req.GetMemberConfigs())
	if len(violations) > 0 {
		problems = append(problems, strings.Join(violations, "; "))
	}

	now := time.Now()
	var notTargets, notReady, targetNames []string
	var targets []extensionsHost
	osIDs := make(map[string][]string)
	for i, host := range hosts {
		node := inventory.node(nodeIDs[i], host.Services)
		// The PMM Server's own node is refused on its own, and its OS is not a choice to compare.
		osID := observedString(host.Observed, "os_id")
		if osID != nil && !node.isPMMServer {
			osIDs[*osID] = append(osIDs[*osID], names[i])
		}
		reasons := hostNotATargetReasons(node, host)
		if len(reasons) > 0 {
			notTargets = append(notTargets, names[i]+": "+strings.Join(reasons, "; "))
			continue
		}
		targetNames, targets = append(targetNames, names[i]), append(targets, host)
		reasons, _ = hostNotReadyReasons(host, node, executorToProto(host.Observed), support, now)
		if len(reasons) > 0 {
			notReady = append(notReady, names[i]+": "+strings.Join(reasons, "; "))
		}
	}
	if len(notTargets) > 0 {
		problems = append(problems, fmt.Sprintf(
			"Operations does not install onto %d of the selected node(s) -- %s. Remove them from the selection.",
			len(notTargets), strings.Join(notTargets, "; ")))
	}
	if len(notReady) > 0 {
		problems = append(problems, fmt.Sprintf(
			"%d of the selected node(s) cannot be installed onto -- %s. Each has to be fixed on the node itself; "+
				"its newest scan on the Nodes page says what failed.",
			len(notReady), strings.Join(notReady, "; ")))
	}
	if len(osIDs) > 1 {
		groups := make([]string, 0, len(osIDs))
		for osID, osNames := range osIDs {
			groups = append(groups, fmt.Sprintf("%s on %s", osID, strings.Join(osNames, ", ")))
		}
		slices.Sort(groups)
		problems = append(problems, fmt.Sprintf(
			"The selected nodes do not all run the same operating system (%s); a mixed-OS replica set is out of "+
				"phase-1 scope, so select nodes that run one of them.",
			strings.Join(groups, "; ")))
	}
	unsupported := support.unsupportedMongoDBVersion(req.GetMongodbVersion(), targetNames, targets)
	if unsupported != "" {
		problems = append(problems, unsupported)
	}
	inUse, err := s.replicaSetNameInUse(ctx, req.GetEnvironment(), req.GetCluster(), req.GetReplicaSetName())
	if err != nil {
		inUse = fmt.Sprintf("PMM could not check whether replica set name %s is already used: %s",
			req.GetReplicaSetName(), status.Convert(err).Message())
	}
	if inUse != "" {
		problems = append(problems, inUse)
	}

	if len(problems) > 0 {
		code := codes.InvalidArgument
		if len(notTargets) > 0 || len(notReady) > 0 || inUse != "" {
			code = codes.FailedPrecondition
		}
		// One line per kind of problem, which the wizard lists apart; a scan error can span several.
		for i, problem := range problems {
			problems[i] = strings.Join(strings.Fields(problem), " ")
		}
		return "", status.Error(code, strings.Join(problems, "\n"))
	}
	for osID := range osIDs {
		return osID, nil
	}
	return "", status.Error(codes.InvalidArgument, "node_ids is empty")
}

// replicaSetNameInUse says why an install cannot use a replica set name in an environment and cluster, or "" when it can.
func (s *Service) replicaSetNameInUse(ctx context.Context, environment, cluster, name string) (string, error) {
	// A blank cluster stands for the replica set name, as the wizard sends it and Fleet groups by it.
	cluster = cmp.Or(cluster, name)
	var runs []extensionsBootstrapRun
	for _, runStatus := range []string{bootstrapRunRunning, bootstrapRunSucceeded} {
		listed, err := s.bootstrap.listRuns(ctx, runStatus, name, maxBootstrapRunLimit)
		if err != nil {
			return "", err
		}
		runs = append(runs, listed...)
	}
	now := time.Now()
	for _, run := range runs {
		// Checked here too: an om_bootstrap older than the name filter ignores it.
		if run.ReplicaSetName != name {
			continue
		}
		config := &models.OmBootstrapRunConfig{}
		if s.db != nil {
			found, err := models.FindOmBootstrapRunConfigByRunID(s.db.Querier, run.ID)
			if err != nil && !errors.Is(err, models.ErrNotFound) {
				return "", status.Errorf(codes.Internal, "failed to read bootstrap run %s: %s", run.ID, err)
			}
			if err == nil {
				config = found
			}
		}
		if config.RegisteredAt != nil || config.Environment != environment || cmp.Or(config.Cluster, name) != cluster {
			continue
		}
		// A finished run holds its name only while PMM registers it, so a member PMM cannot register does not hold it for good.
		if run.Status == bootstrapRunSucceeded && config.RegistrationStartedAt != nil &&
			now.Sub(*config.RegistrationStartedAt) >= bootstrapInventoryRefreshWindow {
			continue
		}
		state := "is still running"
		switch {
		case run.Status == bootstrapRunSucceeded:
			state = "has finished, but PMM has not registered its members yet"
		case runIsRollingBack(run):
			state = "is being rolled back"
		}
		return fmt.Sprintf("Replica set name %s is already used in this environment and cluster by an install "+
			"that %s. Choose another name.", name, state), nil
	}

	// Read after the runs, so an install registered in between already has its services in PMM.
	mongoDBServices, err := s.mongoDBServices()
	if err != nil {
		return "", err
	}
	var holders []string
	for _, service := range mongoDBServices {
		if service.ReplicationSet == name && service.Environment == environment &&
			cmp.Or(service.Cluster, service.ReplicationSet) == cluster {
			holders = append(holders, service.ServiceName)
		}
	}
	if len(holders) > 0 {
		return fmt.Sprintf("Replica set name %s is already used in this environment and cluster by the MongoDB "+
			"service(s) %s. Choose another name.", name, strings.Join(holders, ", ")), nil
	}
	return "", nil
}

// takeTriggerSlot waits for the trigger slot until ctx ends, so a request whose client gave up stops waiting.
func (s *Service) takeTriggerSlot(ctx context.Context) error {
	s.triggerSlotOnce.Do(func() { s.triggerSlot = make(chan struct{}, 1) })
	select {
	case s.triggerSlot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	}
}

func (s *Service) releaseTriggerSlot() {
	<-s.triggerSlot
}

// CheckReplicaSetName says why TriggerHostBootstrap would refuse a replica set name, so the wizard can say it first.
func (s *Service) CheckReplicaSetName(ctx context.Context, req *omv1.CheckReplicaSetNameRequest) (*omv1.CheckReplicaSetNameResponse, error) {
	if s.bootstrap == nil {
		return nil, status.Error(codes.FailedPrecondition, extensionsNotConfigured)
	}
	inUse, err := s.replicaSetNameInUse(ctx, req.GetEnvironment(), req.GetCluster(), req.GetReplicaSetName())
	if err != nil {
		return nil, err
	}
	response := &omv1.CheckReplicaSetNameResponse{}
	if inUse != "" {
		response.InUse = &inUse
	}
	return response, nil
}

// TriggerHostBootstrap plans installing MongoDB on one or three hosts and initializing them as one replica set.
// The om_bootstrap app keys hosts by executor host name rather than node ID, since that is the name Nomad knows.
func (s *Service) TriggerHostBootstrap(ctx context.Context, req *omv1.TriggerHostBootstrapRequest) (*omv1.TriggerHostBootstrapResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}
	if s.bootstrap == nil {
		return nil, status.Error(codes.FailedPrecondition, extensionsNotConfigured)
	}
	nodeIDs := req.GetNodeIds()
	if len(nodeIDs) != 1 && len(nodeIDs) != 3 {
		return nil, status.Errorf(codes.InvalidArgument,
			"node_ids must have exactly one or three entries, got %d", len(nodeIDs))
	}

	secret, generatedPassword, err := newAdminSecret(req)
	if err != nil {
		return nil, err
	}

	hosts := make([]extensionsHost, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		host := extensionsHost{}
		call := inventoryCall{method: http.MethodGet, path: inventoryPath("hosts", nodeID)}
		err = probe.call(ctx, call, &host)
		if err != nil {
			return nil, err
		}
		hosts = append(hosts, host)
	}

	support := s.readInstallSupport(ctx)
	if support.err != nil {
		return nil, support.err
	}
	// Held until the run's labels are stored, so a concurrent trigger's name check sees this run.
	err = s.takeTriggerSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer s.releaseTriggerSlot()

	// Enforced here, not only in the UI: automation_eligible is advisory, can be minutes stale,
	// and a direct API call never reads it.
	osID, err := s.refuseBootstrapProblems(ctx, req, hosts, support)
	if err != nil {
		return nil, err
	}

	// Nothing below can fail: every node has been judged, so this only assembles.
	executorHosts := make([]string, 0, len(nodeIDs))
	memberConfigs := make(map[string]extensionsMemberConfig, len(req.GetMemberConfigs()))
	for i, nodeID := range nodeIDs {
		executorHost := *hosts[i].ExecutorHost
		executorHosts = append(executorHosts, executorHost)
		if member, ok := req.GetMemberConfigs()[nodeID]; ok {
			memberConfigs[executorHost] = extensionsMemberConfig{
				Priority:  member.Priority,
				Votes:     member.Votes,
				Hidden:    member.GetHidden(),
				DelaySecs: member.GetDelaySecs(),
				BindIP:    member.BindIp,
			}
		}
	}

	planned := extensionsTriggerBootstrapRunRequest{
		Hosts:           executorHosts,
		InstallMethod:   "packages",
		OS:              osID,
		MongoDBVersion:  req.GetMongodbVersion(),
		ReplicaSetName:  req.GetReplicaSetName(),
		DataPath:        req.GetDataPath(),
		LogPath:         req.GetLogPath(),
		Port:            req.GetPort(),
		BindIP:          req.GetBindIp(),
		MemberConfigs:   memberConfigs,
		CreateAdminUser: secret != nil,
	}
	run, err := s.bootstrap.triggerRun(ctx, planned)
	if err != nil {
		return nil, err
	}

	_, initiates := runStep(*run, initiateReplicaSetStep)
	if !initiates {
		s.abandonRun(ctx, run.ID, olderPlanReason)
		return nil, status.Error(codes.FailedPrecondition,
			"PMM Extensions planned the install without the step that initiates the replica set and creates its "+
				"users; its om_bootstrap app is older than this PMM. The run has been cancelled")
	}

	ignored := runIgnoredSettings(planned, run)
	if ignored != "" {
		s.abandonRun(ctx, run.ID, "PMM Extensions did not apply "+ignored)
		return nil, status.Errorf(codes.FailedPrecondition,
			"PMM Extensions accepted the run but did not apply %s, so it would come up on its own defaults "+
				"instead of the settings you chose; its om_bootstrap app is older than this PMM. "+
				"The run has been cancelled", ignored)
	}

	if secret != nil {
		secret.RunID = run.ID
		err = models.CreateOmBootstrapSecret(s.db.Querier, secret)
		if err != nil {
			s.abandonRun(ctx, run.ID, fmt.Sprintf("failed to store its credentials: %s", err))
			return nil, status.Errorf(codes.Internal,
				"failed to store the run's credentials, so the run has been cancelled: %s", err)
		}
	}

	if environment, cluster := req.GetEnvironment(), req.GetCluster(); environment != "" || cluster != "" {
		config := &models.OmBootstrapRunConfig{RunID: run.ID, Environment: environment, Cluster: cluster}
		err = models.CreateOmBootstrapRunConfig(s.db.Querier, config)
		if err != nil {
			s.abandonRun(ctx, run.ID, fmt.Sprintf("failed to store its environment and cluster: %s", err))
			return nil, status.Errorf(codes.Internal,
				"failed to store the run's environment and cluster, so the run has been cancelled: %s", err)
		}
	}

	return &omv1.TriggerHostBootstrapResponse{RunId: run.ID, GeneratedAdminPassword: generatedPassword}, nil
}

// inventoryHostsByExecutor returns every inventory host that has an executor, keyed by executor host name.
func (s *Service) inventoryHostsByExecutor(ctx context.Context) (map[string]extensionsHost, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}
	hosts, err := fetchAllPages(func(offset, limit int) (extensionsPage[extensionsHost], error) {
		query := url.Values{}
		query.Set("offset", strconv.Itoa(offset))
		query.Set("limit", strconv.Itoa(limit))
		page := extensionsPage[extensionsHost]{}
		call := inventoryCall{method: http.MethodGet, path: "hosts", query: query}
		err := probe.call(ctx, call, &page)
		return page, err
	})
	if err != nil {
		return nil, err
	}
	byExecutor := make(map[string]extensionsHost, len(hosts))
	for _, host := range hosts {
		if host.ExecutorHost != nil {
			byExecutor[*host.ExecutorHost] = host
		}
	}
	return byExecutor, nil
}

// inventorySyncAppModule is where PMM Extensions mounts the app PMMSyncer belongs to.
const inventorySyncAppModule = "inventory"

// pmmSyncerName limits the sync to PMMSyncer, keeping other syncers' cost off the bootstrap completion path.
const pmmSyncerName = "app.extensions.sync.syncers.pmm.PMMSyncer"

// inventorySyncDebounce coalesces sync requests: the sync is global, and each 15s tick holding a finished
// run would otherwise trigger a full inventory pull.
const inventorySyncDebounce = 45 * time.Second

// inventoryRefreshDebounce is shorter than inventorySyncDebounce so a re-probe can observe a completed sync,
// and longer than the 15s tick because what the probe reads cannot change faster than the sync feeds it.
const inventoryRefreshDebounce = 30 * time.Second

// triggerInventorySync asks PMM Extensions to pull PMM's services now, best-effort, so a re-probe of a
// just-registered host finds its service without waiting for PMMSyncer's schedule.
func (s *Service) triggerInventorySync(ctx context.Context) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return
	}

	stamped := time.Now()
	s.syncRequestedMu.Lock()
	if stamped.Sub(s.syncRequested) < inventorySyncDebounce {
		s.syncRequestedMu.Unlock()
		return
	}
	previous := s.syncRequested
	s.syncRequested = stamped
	s.syncRequestedMu.Unlock()

	err = s.postInventorySync(ctx, probe)
	if err != nil {
		// The pull never started, so hand the debounce window back rather than standing down for nothing.
		s.syncRequestedMu.Lock()
		if s.syncRequested.Equal(stamped) {
			s.syncRequested = previous
		}
		s.syncRequestedMu.Unlock()
		s.l.Warnf("failed to trigger an inventory sync after a bootstrap: %s", err)
	}
}

// postInventorySync asks the inventory app to run PMMSyncer, falling back to every configured syncer
// when an app older than the syncer's package rename rejects the name.
func (s *Service) postInventorySync(ctx context.Context, probe extensionsApp) error {
	app := probe.client.app(inventorySyncAppModule)
	// Trailing slash: the app answers 307 without it, and redirects are refused (see refuseRedirect).
	call := inventoryCall{
		method: http.MethodPost,
		path:   "sync/",
		body:   map[string]any{"syncer": pmmSyncerName},
	}
	err := app.call(ctx, call, nil)
	if status.Code(err) != codes.InvalidArgument {
		return err
	}

	s.l.Warnf("the inventory app does not know syncer %s, so asking it to run every configured syncer instead: %s",
		pmmSyncerName, err)
	// Without a syncer name the route runs every configured syncer.
	call.body = map[string]any{}
	return app.call(ctx, call, nil)
}

// triggerScopedInventoryRefresh asks the app to re-probe nodeIDs now; best-effort and debounced per node.
// A 409 (Aborted) means another refresh holds one of the hosts, which is expected while a sweep runs.
func (s *Service) triggerScopedInventoryRefresh(ctx context.Context, nodeIDs []string) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return
	}
	due := s.refreshDue(nodeIDs, time.Now())
	if len(due) == 0 {
		return
	}

	call := inventoryCall{method: http.MethodPost, path: "runs", body: map[string]any{"node_ids": due}}
	err = probe.call(ctx, call, nil)
	if err != nil && status.Code(err) != codes.Aborted {
		s.l.Warnf("failed to trigger a scoped inventory refresh for %v: %s", due, err)
		return
	}
	s.markRefreshed(due, time.Now())
}

func (s *Service) refreshDue(nodeIDs []string, now time.Time) []string {
	s.refreshRequestedMu.Lock()
	defer s.refreshRequestedMu.Unlock()

	// Pruning only bounds memory; each node's own stamp decides whether it is due.
	for nodeID, at := range s.refreshRequested {
		if now.Sub(at) >= inventoryRefreshDebounce {
			delete(s.refreshRequested, nodeID)
		}
	}
	due := make([]string, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		at, held := s.refreshRequested[nodeID]
		if !held || now.Sub(at) >= inventoryRefreshDebounce {
			due = append(due, nodeID)
		}
	}
	return due
}

// markRefreshed opens the debounce window for nodeIDs. Callers stamp after the request, so one that never
// reached the app does not hold off the next.
func (s *Service) markRefreshed(nodeIDs []string, now time.Time) {
	s.refreshRequestedMu.Lock()
	defer s.refreshRequestedMu.Unlock()

	if s.refreshRequested == nil {
		s.refreshRequested = make(map[string]time.Time, len(nodeIDs))
	}
	for _, nodeID := range nodeIDs {
		s.refreshRequested[nodeID] = now
	}
}

func (s *Service) nodeIDForExecutorHost(ctx context.Context, executorHost string) (string, error) {
	hosts, err := s.inventoryHostsByExecutor(ctx)
	if err != nil {
		return "", err
	}
	host, ok := hosts[executorHost]
	if !ok {
		return "", status.Errorf(codes.NotFound,
			"no host in the inventory has executor %s", executorHost)
	}
	return host.NodeID, nil
}

func (s *Service) bootstrapProbe() (*bootstrapClient, error) {
	if s.bootstrap == nil {
		return nil, status.Error(codes.FailedPrecondition, extensionsNotConfigured)
	}
	return s.bootstrap, nil
}

// maxBootstrapRunLimit matches ListBootstrapRunsRequest.limit's validation and om_bootstrap's le=100.
const (
	defaultBootstrapRunLimit = 20
	maxBootstrapRunLimit     = 100
)

// GetBootstrapRun returns one bootstrap run's current progress.
func (s *Service) GetBootstrapRun(ctx context.Context, req *omv1.GetBootstrapRunRequest) (*omv1.GetBootstrapRunResponse, error) {
	bootstrap, err := s.bootstrapProbe()
	if err != nil {
		return nil, err
	}

	run, err := bootstrap.getRun(ctx, req.GetRunId())
	if err != nil {
		return nil, err
	}

	return s.bootstrapRunResponse(ctx, run)
}

// CancelBootstrapRun asks PMM Extensions once to cancel a run, refusing a run that is already rolling back.
func (s *Service) CancelBootstrapRun(ctx context.Context, req *omv1.CancelBootstrapRunRequest) (*omv1.CancelBootstrapRunResponse, error) {
	bootstrap, err := s.bootstrapProbe()
	if err != nil {
		return nil, err
	}

	run, err := bootstrap.getRun(ctx, req.GetRunId())
	if err != nil {
		return nil, err
	}
	config, err := s.bootstrapRunConfig(run.ID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	// PMM Extensions stops every running step on each cancel, rollback steps included, so only the first one reaches it.
	if !run.CancelRequested {
		if run.Status == bootstrapRunRunning && runIsRollingBack(*run) {
			return nil, status.Errorf(codes.FailedPrecondition, "bootstrap run %s is rolling back and can no longer be aborted", run.ID)
		}
		run, err = bootstrap.cancelRun(ctx, run.ID)
		if err != nil {
			return nil, err
		}
	}

	hostsByExecutor := s.confirmMonitoringLookup(ctx, confirmsAgainstInventory(run, config))
	return &omv1.CancelBootstrapRunResponse{Run: s.bootstrapRunToProto(run, config, hostsByExecutor)}, nil
}

// ListBootstrapRuns returns the bootstrap run history in every status, newest first.
func (s *Service) ListBootstrapRuns(ctx context.Context, req *omv1.ListBootstrapRunsRequest) (*omv1.ListBootstrapRunsResponse, error) {
	bootstrap, err := s.bootstrapProbe()
	if err != nil {
		return nil, err
	}

	limit := int(req.GetLimit())
	switch {
	case limit <= 0:
		limit = defaultBootstrapRunLimit
	case limit > maxBootstrapRunLimit:
		limit = maxBootstrapRunLimit
	}

	runs, err := bootstrap.listRuns(ctx, "", "", limit)
	if err != nil {
		return nil, err
	}

	configs := make([]models.OmBootstrapRunConfig, len(runs))
	var unconfirmed bool
	for i := range runs {
		configs[i], err = s.bootstrapRunConfig(runs[i].ID)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		unconfirmed = unconfirmed || confirmsAgainstInventory(&runs[i], configs[i])
	}
	hostsByExecutor := s.confirmMonitoringLookup(ctx, unconfirmed)

	proto := make([]*omv1.GetBootstrapRunResponse, 0, len(runs))
	for i := range runs {
		proto = append(proto, s.bootstrapRunToProto(&runs[i], configs[i], hostsByExecutor))
	}
	return &omv1.ListBootstrapRunsResponse{Runs: proto}, nil
}

func (s *Service) bootstrapRunResponse(ctx context.Context, run *extensionsBootstrapRun) (*omv1.GetBootstrapRunResponse, error) {
	config, err := s.bootstrapRunConfig(run.ID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	hostsByExecutor := s.confirmMonitoringLookup(ctx, confirmsAgainstInventory(run, config))
	return s.bootstrapRunToProto(run, config, hostsByExecutor), nil
}

// bootstrapRunConfig returns the run's stored configuration, or an empty one if PMM holds none.
func (s *Service) bootstrapRunConfig(runID string) (models.OmBootstrapRunConfig, error) {
	if s.db == nil {
		return models.OmBootstrapRunConfig{}, nil
	}
	config, err := models.FindOmBootstrapRunConfigByRunID(s.db.Querier, runID)
	if errors.Is(err, models.ErrNotFound) {
		return models.OmBootstrapRunConfig{}, nil
	}
	if err != nil {
		return models.OmBootstrapRunConfig{}, fmt.Errorf("failed to load the stored configuration of bootstrap run %s: %w", runID, err)
	}
	return *config, nil
}

// confirmsAgainstInventory reports whether a run's confirm_monitoring steps depend on the inventory app.
func confirmsAgainstInventory(run *extensionsBootstrapRun, config models.OmBootstrapRunConfig) bool {
	return run.Status == bootstrapRunSucceeded && (config.RegisteredAt == nil || len(config.RegistrationErrors) > 0)
}

// confirmMonitoringLookup returns nil when not needed or on failure, which reads every host as unconfirmed.
func (s *Service) confirmMonitoringLookup(ctx context.Context, needed bool) map[string]extensionsHost {
	if !needed {
		return nil
	}
	hosts, err := s.inventoryHostsByExecutor(ctx)
	if err != nil {
		s.l.Warnf("failed to confirm bootstrap monitoring against the inventory app: %s", err)
		return nil
	}
	return hosts
}

// confirmMonitoringStepName is a PMM-only step, never dispatched by om_bootstrap, confirming the inventory
// has noticed the registered service. It is appended to finalize_steps so it renders wherever steps do.
const confirmMonitoringStepName = "confirm_monitoring"

// confirmMonitoringStep reads the stepper's recorded outcome before the live inventory.
func (s *Service) confirmMonitoringStep(
	run *extensionsBootstrapRun, config models.OmBootstrapRunConfig, executorHost string, hostsByExecutor map[string]extensionsHost,
) *omv1.BootstrapStep {
	step := &omv1.BootstrapStep{Name: confirmMonitoringStepName, Status: bootstrapStepPending}
	reason, gaveUp := config.RegistrationErrors[executorHost]
	switch {
	case run.Status != bootstrapRunSucceeded:
	case config.RegisteredAt != nil && !gaveUp,
		hasBootstrapService(s.db.Querier, hostsByExecutor[executorHost], executorHost, run.Port):
		step.Status = bootstrapStepSucceeded
	case config.RegisteredAt != nil:
		step.Status = bootstrapStepFailed
		step.Detail = &reason
	default:
		step.Status = bootstrapStepRunning
	}
	return step
}

func (s *Service) bootstrapRunToProto(
	run *extensionsBootstrapRun, config models.OmBootstrapRunConfig, hostsByExecutor map[string]extensionsHost,
) *omv1.GetBootstrapRunResponse {
	hosts := make([]*omv1.BootstrapHost, 0, len(run.Hosts))
	for _, host := range run.Hosts {
		finalizeSteps := bootstrapStepsToProto(host.FinalizeSteps)
		finalizeSteps = append(finalizeSteps,
			s.confirmMonitoringStep(run, config, host.Host, hostsByExecutor))
		hosts = append(hosts, &omv1.BootstrapHost{
			Host:          host.Host,
			Steps:         bootstrapStepsToProto(host.Steps),
			RollbackSteps: bootstrapStepsToProto(host.RollbackSteps),
			FinalizeSteps: finalizeSteps,
		})
	}
	return &omv1.GetBootstrapRunResponse{
		RunId:           run.ID,
		Status:          run.Status,
		Hosts:           hosts,
		RunSteps:        bootstrapStepsToProto(run.RunSteps),
		Error:           run.Error,
		ReplicaSetName:  run.ReplicaSetName,
		MongodbVersion:  run.MongoDBVersion,
		StartedAt:       timestamppb.New(run.StartedAt),
		FinishedAt:      optionalTimestamp(run.FinishedAt),
		Environment:     optional(config.Environment),
		Cluster:         optional(config.Cluster),
		CancelRequested: run.CancelRequested,
	}
}

func bootstrapStepsToProto(steps []extensionsBootstrapStep) []*omv1.BootstrapStep {
	proto := make([]*omv1.BootstrapStep, 0, len(steps))
	for _, step := range steps {
		proto = append(proto, &omv1.BootstrapStep{
			Name:         step.Name,
			Status:       step.Status,
			Detail:       step.Detail,
			AttemptCount: int32(step.AttemptCount), //nolint:gosec // an attempt count never approaches int32's range
		})
	}
	return proto
}

// inventorySettingsClass is om_inventory's settings class on PMM Extensions' admin settings router.
const inventorySettingsClass = "OmInventorySettings"

// inventorySwitchKey is om_inventory's ENABLED flag, which follows PMM's Operations for MongoDB switch.
const inventorySwitchKey = "ENABLED"

// errInventorySwitchKey refuses a change Run would undo on its next tick.
var errInventorySwitchKey = status.Error(codes.InvalidArgument,
	"ENABLED follows PMM's Operations for MongoDB switch; turn Operations for MongoDB on or off in PMM Settings instead")

// GetInventoryConfig returns the inventory app's configuration.
func (s *Service) GetInventoryConfig(ctx context.Context, _ *omv1.GetInventoryConfigRequest) (*omv1.GetInventoryConfigResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}

	settings := []extensionsSetting{}
	call := inventoryCall{method: http.MethodGet, path: "config"}
	err = probe.call(ctx, call, &settings)
	if err != nil {
		return nil, err
	}
	return &omv1.GetInventoryConfigResponse{Settings: inventorySettingsToProto(settings)}, nil
}

// maxConfigFields and maxConfigDepth bound an update batch's shape, which neither gRPC nor protojson
// bounds usefully; deep nesting would exceed the Python app's recursion limit.
const (
	maxConfigFields = 100
	maxConfigDepth  = 10
)

func validateConfigValues(values *structpb.Struct) error {
	fields := values.GetFields()
	_, switchKey := fields[inventorySwitchKey]
	switch {
	case switchKey:
		return errInventorySwitchKey
	case len(fields) == 0:
		return status.Error(codes.InvalidArgument, "values must name at least one field to change")
	case len(fields) > maxConfigFields:
		return status.Errorf(codes.InvalidArgument,
			"values names %d fields, at most %d may change in one call", len(fields), maxConfigFields)
	}
	for key, value := range fields {
		if exceedsDepth(value, maxConfigDepth-1) {
			return status.Errorf(codes.InvalidArgument,
				"values.%s nests deeper than %d levels", key, maxConfigDepth)
		}
	}
	return nil
}

// exceedsDepth stops at limit rather than measuring the true depth, so its recursion stays bounded.
func exceedsDepth(value *structpb.Value, limit int) bool {
	if limit <= 0 {
		return value.GetStructValue() != nil || value.GetListValue() != nil
	}
	for _, field := range value.GetStructValue().GetFields() {
		if exceedsDepth(field, limit-1) {
			return true
		}
	}
	for _, element := range value.GetListValue().GetValues() {
		if exceedsDepth(element, limit-1) {
			return true
		}
	}
	return false
}

// UpdateInventoryConfig applies a batch of configuration changes, all or nothing, as validated by the app.
// It is PUT per PMM's API guidelines; the app's generic settings router uses PATCH.
func (s *Service) UpdateInventoryConfig(ctx context.Context, req *omv1.UpdateInventoryConfigRequest) (*omv1.UpdateInventoryConfigResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}
	err = validateConfigValues(req.GetValues())
	if err != nil {
		return nil, err
	}

	applied := []extensionsSetting{}
	call := inventoryCall{method: http.MethodPatch, path: inventorySettingsClass, body: req.GetValues().AsMap()}
	err = probe.client.settings().call(ctx, call, &applied)
	if err != nil {
		return nil, err
	}

	// Read the configuration back rather than return the echo: the app echoes only the keys named in the
	// request, which misses children whose effective value a nested write changed.
	current := []extensionsSetting{}
	read := inventoryCall{method: http.MethodGet, path: "config"}
	err = probe.call(ctx, read, &current)
	if err != nil {
		// The write landed, so an error would invite a retry; fall back to the rows the app echoed.
		s.l.Warnf("inventory config updated, but reading it back failed: %s", err)
		return &omv1.UpdateInventoryConfigResponse{Settings: inventorySettingsToProto(applied)}, nil
	}
	return &omv1.UpdateInventoryConfigResponse{Settings: inventorySettingsToProto(current)}, nil
}

// DeleteInventoryConfigOverride reverts one field to its deployed value.
func (s *Service) DeleteInventoryConfigOverride(
	ctx context.Context, req *omv1.DeleteInventoryConfigOverrideRequest,
) (*omv1.DeleteInventoryConfigOverrideResponse, error) {
	probe, err := s.inventoryProbe()
	if err != nil {
		return nil, err
	}
	if req.GetKey() == inventorySwitchKey {
		return nil, errInventorySwitchKey
	}

	call := inventoryCall{method: http.MethodDelete, path: inventoryPath(inventorySettingsClass, req.GetKey())}
	err = probe.client.settings().call(ctx, call, nil)
	if err != nil {
		return nil, err
	}
	return &omv1.DeleteInventoryConfigOverrideResponse{}, nil
}

func inventoryHostToProto(host extensionsHost, node pmmNodeFacts, support installSupport, now time.Time) *omv1.InventoryHost {
	executor := executorToProto(host.Observed)
	eligible, reasons, byDesign := automationEligibility(executor, node, host, support, now)
	out := &omv1.InventoryHost{
		NodeId:                    host.NodeID,
		Name:                      host.Name,
		Address:                   optionalString(host.Address),
		ExecutorHost:              optionalString(host.ExecutorHost),
		Os:                        observedString(host.Observed, "os"),
		Kernel:                    observedString(host.Observed, "kernel"),
		Executor:                  executor,
		UnregisteredMongods:       unregisteredMongodsToProto(host.Observed),
		Observed:                  observedToStruct(host.Observed),
		Freshness:                 freshnessToProto(host.extensionsFreshness),
		Services:                  make([]*omv1.InventoryService, 0, len(host.Services)),
		PmmAgentConnected:         node.pmmAgentConnected,
		AutomationEligible:        eligible,
		AutomationBlockedReasons:  reasons,
		AutomationBlockedByDesign: byDesign,
		IsPmmServerNode:           node.isPMMServer,
		SupportedMongodbVersions:  support.release(host.Observed).versions,
	}
	for _, service := range host.Services {
		out.Services = append(out.Services, inventoryServiceToProto(service))
	}
	return out
}

// hostNotATargetReasons returns why Operations must never install onto this node. TriggerHostBootstrap
// enforces these too, since eligibility is advisory and can be stale.
func hostNotATargetReasons(node pmmNodeFacts, host extensionsHost) []string {
	if node.isPMMServer {
		return []string{
			"this is the node PMM Server itself runs on, which Operations never installs onto",
		}
	}
	if node.hasMongoDBService {
		return []string{"a MongoDB service is already registered on this node"}
	}
	if unregisteredMongodCount(host.Observed) > 0 {
		return []string{"a scan found a mongod running here that PMM has no service for"}
	}
	// Installed but not running: the install's pre_check misses a binary outside sudo's secure_path,
	// while the scan finds it wherever PATH does.
	if version := observedString(host.Observed, "installed_version"); version != nil {
		return []string{fmt.Sprintf("a scan found MongoDB %s already installed on this node", *version)}
	}
	return nil
}

// automationEligibility decides whether OM automation can run on a host and names every unmet condition.
// The last result reports whether the host is blocked by design rather than by a fault.
func automationEligibility(
	executor *omv1.InventoryExecutor,
	node pmmNodeFacts,
	host extensionsHost,
	support installSupport,
	now time.Time,
) (bool, []string, bool) {
	reasons := hostNotATargetReasons(node, host)
	byDesign := len(reasons) > 0
	if node.isPMMServer {
		// The PMM Server reason stands alone: its image reports os_id "ol", and an unsupported-OS reason
		// would invite reinstalling the machine PMM runs on.
		return false, reasons, true
	}
	notReady, releaseByDesign := hostNotReadyReasons(host, node, executor, support, now)
	reasons = append(reasons, notReady...)
	eligible := len(reasons) == 0
	return eligible, reasons, !eligible && (byDesign || releaseByDesign)
}

func unregisteredMongodCount(observed map[string]any) int {
	entries, ok := observed["unregistered_mongods"].([]any)
	if !ok {
		return 0
	}
	return len(entries)
}

func inventoryServiceToProto(service extensionsService) *omv1.InventoryService {
	return &omv1.InventoryService{
		ServiceId:        service.ServiceID,
		NodeId:           service.NodeID,
		Name:             service.Name,
		Port:             optionalInt32(service.Port),
		Role:             optionalString(service.Role),
		InstalledVersion: observedString(service.Observed, "installed_version"),
		RunningVersion:   observedString(service.Observed, "version"),
		ConfigPath:       observedString(service.Observed, "config_path"),
		Argv:             observedString(service.Observed, "argv"),
		ProbeStatus:      observedString(service.Observed, "probe_status"),
		ServerRunning:    observedBool(service.Observed, "server_running"),
		UptimeSeconds:    observedDouble(service.Observed, "uptime_seconds"),
		ReplicationSet:   observedString(service.Observed, "replication_set"),
		Observed:         observedToStruct(service.Observed),
		Freshness:        freshnessToProto(service.extensionsFreshness),
	}
}

func inventoryRunToProto(run extensionsRun) *omv1.InventoryRun {
	return &omv1.InventoryRun{
		RunId:     run.RunID,
		Status:    extensionsRunStatusToProto(run.Status),
		StartTime: optionalTimestamp(run.StartedAt),
		EndTime:   optionalTimestamp(run.FinishedAt),
		Counts: &omv1.InventoryRunCounts{
			TotalServices:    run.Counts.ServicesTotal,
			ResolvedServices: run.Counts.ServicesResolved,
			OrphanedServices: run.Counts.ServicesOrphaned,
			AnsweredServices: run.Counts.ServicesAnswered,
			TotalHosts:       run.Counts.HostsTotal,
			ProbeableHosts:   run.Counts.HostsProbeable,
			AnsweredHosts:    run.Counts.HostsAnswered,
			FinishedHosts:    run.Counts.HostsFinished,
		},
		Scope:        run.Scope,
		Error:        optionalString(run.Error),
		FailingNodes: failingNodesToProto(run.FailingNodes),
	}
}

// failingNodesToProto keeps PMM Extensions' order, which is by name.
func failingNodesToProto(nodes []extensionsRunFailingNode) []*omv1.InventoryRunFailingNode {
	out := make([]*omv1.InventoryRunFailingNode, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, &omv1.InventoryRunFailingNode{NodeId: node.NodeID, Name: pointer.GetString(node.Name)})
	}
	return out
}

func inventoryRunEntitiesToProto(nodes []extensionsRunNode) []*omv1.InventoryRunEntity {
	entities := make([]*omv1.InventoryRunEntity, 0, len(nodes))
	for _, node := range nodes {
		services := make([]*omv1.InventoryRunEntityService, 0, len(node.Services))
		for _, service := range node.Services {
			services = append(services, &omv1.InventoryRunEntityService{
				ServiceId:   optionalString(service.ServiceID),
				ServiceName: optionalString(service.ServiceName),
				Answered:    service.Answered,
				Error:       optionalString(service.Error),
			})
		}
		entities = append(entities, &omv1.InventoryRunEntity{
			NodeId:          node.NodeID,
			HostName:        optionalString(node.HostName),
			ExecutorHost:    optionalString(node.ExecutorHost),
			Resolution:      extensionsResolutionToProto(node.Resolution),
			Answered:        node.Answered,
			DurationSeconds: optionalDouble(node.Duration),
			TaskHistoryId:   node.TaskHistoryID,
			Error:           optionalString(node.Error),
			Services:        services,
		})
	}
	return entities
}

func inventorySettingsToProto(settings []extensionsSetting) []*omv1.InventorySetting {
	out := make([]*omv1.InventorySetting, 0, len(settings))
	for _, setting := range settings {
		reload := extensionsReloadToProto(setting.Reload)
		// Read as fixed, matching the refusal of a change to it.
		if setting.Key == inventorySwitchKey {
			reload = omv1.SettingReload_SETTING_RELOAD_NOT_OVERRIDABLE
		}
		out = append(out, &omv1.InventorySetting{
			Key:          setting.Key,
			Value:        anyToValue(setting.Value),
			DefaultValue: anyToValue(setting.DefaultValue),
			Type:         setting.Type,
			Reload:       reload,
			HasOverride:  setting.HasOverride,
			IsAdvanced:   setting.IsAdvanced,
			Description:  optionalString(setting.Description),
			Constraints:  constraintsToProto(setting.Constraints),
		})
	}
	return out
}

func constraintsToProto(constraints *extensionsConstraints) *omv1.InventorySettingConstraints {
	if constraints == nil {
		return nil
	}
	return &omv1.InventorySettingConstraints{
		Ge:         optionalValue(constraints.Ge),
		Gt:         optionalValue(constraints.Gt),
		Le:         optionalValue(constraints.Le),
		Lt:         optionalValue(constraints.Lt),
		MultipleOf: optionalValue(constraints.MultipleOf),
		MinLength:  constraints.MinLength,
		MaxLength:  constraints.MaxLength,
		Pattern:    constraints.Pattern,
	}
}

func freshnessToProto(f extensionsFreshness) *omv1.InventoryFreshness {
	return &omv1.InventoryFreshness{
		FirstSeenAt:         optionalTimestamp(f.FirstSeenAt),
		LastAttemptAt:       optionalTimestamp(f.LastAttemptAt),
		LastSuccessAt:       optionalTimestamp(f.LastSuccessAt),
		FailingSince:        optionalTimestamp(f.FailingSince),
		ConsecutiveFailures: clampInt32(f.ConsecutiveFailures),
		LastError:           optionalString(f.LastError),
		LastErrorCode:       optionalString(f.LastErrorCode),
		LastRunId:           optionalString(f.LastRunID),
	}
}

// executorToProto returns nil when the app reported no executor block, which differs from all flags false.
func executorToProto(observed map[string]any) *omv1.InventoryExecutor {
	nested, ok := observed["executor"].(map[string]any)
	if !ok {
		return nil
	}
	out := &omv1.InventoryExecutor{}
	if value, ok := nested["registered"].(bool); ok {
		out.Registered = value
	}
	if value, ok := nested["reachable"].(bool); ok {
		out.Reachable = value
	}
	if value, ok := nested["driver_healthy"].(bool); ok {
		out.DriverHealthy = value
	}
	if value, ok := nested["detail"].(string); ok && value != "" {
		out.Detail = &value
	}
	return out
}

func unregisteredMongodsToProto(observed map[string]any) []*omv1.UnregisteredMongod {
	entries, ok := observed["unregistered_mongods"].([]any)
	if !ok {
		return nil
	}
	out := make([]*omv1.UnregisteredMongod, 0, len(entries))
	for _, entry := range entries {
		fields, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, &omv1.UnregisteredMongod{
			Port:       observedInt32(fields, "port"),
			ConfigPath: observedString(fields, "config_path"),
			Argv:       observedString(fields, "argv"),
			Program:    observedString(fields, "program"),
			Pid:        observedInt32(fields, "pid"),
		})
	}
	return out
}

// observedToStruct passes the observed document through untyped, so a newly collected attribute needs no
// proto change. The collected_at field is dropped: the freshness block carries the same instant.
func observedToStruct(observed map[string]any) *structpb.Struct {
	if len(observed) == 0 {
		return nil
	}
	filtered := make(map[string]any, len(observed))
	for key, value := range observed {
		if key == observedCollectedAt {
			continue
		}
		filtered[key] = value
	}
	encoded, err := structpb.NewStruct(filtered)
	if err != nil {
		// Losing the detail panel beats failing the whole listing over one unrepresentable value.
		return nil
	}
	return encoded
}

func anyToValue(value any) *structpb.Value {
	encoded, err := structpb.NewValue(value)
	if err != nil {
		return nil
	}
	return encoded
}

// optionalValue leaves a JSON null unset, where anyToValue keeps it as a null value.
func optionalValue(value any) *structpb.Value {
	if value == nil {
		return nil
	}
	return anyToValue(value)
}

func observedString(observed map[string]any, key string) *string {
	value, ok := observed[key].(string)
	if !ok || value == "" {
		return nil
	}
	return &value
}

// clampInt32 saturates rather than wraps, so a huge count never reads as negative.
func clampInt32(value int) int32 {
	switch {
	case value > math.MaxInt32:
		return math.MaxInt32
	case value < math.MinInt32:
		return math.MinInt32
	}
	return int32(value)
}

func observedBool(observed map[string]any, key string) *bool {
	value, ok := observed[key].(bool)
	if !ok {
		return nil
	}
	return &value
}

func observedDouble(observed map[string]any, key string) *float64 {
	value, ok := observed[key].(float64)
	if !ok {
		return nil
	}
	return &value
}

// observedInt32 drops a value that does not fit int32 rather than wrap it into a plausible port or PID.
func observedInt32(observed map[string]any, key string) *int32 {
	value, ok := observed[key].(float64)
	if !ok {
		return nil
	}
	if math.IsNaN(value) || value < math.MinInt32 || value > math.MaxInt32 {
		return nil
	}
	narrowed := int32(value)
	return &narrowed
}

func optionalString(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return value
}

func optionalInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	return value
}

func optionalTimestamp(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamppb.New(*value)
}

func parseSepTime(stamp string) *timestamppb.Timestamp {
	parsed, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return nil
	}
	return timestamppb.New(parsed)
}

func extensionsRunStatusToProto(status string) omv1.RunStatus {
	switch status {
	case "running":
		return omv1.RunStatus_RUN_STATUS_RUNNING
	case "success":
		return omv1.RunStatus_RUN_STATUS_SUCCESS
	case "partial":
		return omv1.RunStatus_RUN_STATUS_PARTIAL
	case "failed":
		return omv1.RunStatus_RUN_STATUS_FAILED
	case "skipped":
		return omv1.RunStatus_RUN_STATUS_SKIPPED
	default:
		return omv1.RunStatus_RUN_STATUS_UNSPECIFIED
	}
}

func extensionsResolutionToProto(resolution string) omv1.ExecutorResolution {
	switch resolution {
	case "name":
		return omv1.ExecutorResolution_EXECUTOR_RESOLUTION_NAME
	case "address":
		return omv1.ExecutorResolution_EXECUTOR_RESOLUTION_ADDRESS
	case "orphaned":
		return omv1.ExecutorResolution_EXECUTOR_RESOLUTION_ORPHANED
	default:
		return omv1.ExecutorResolution_EXECUTOR_RESOLUTION_UNSPECIFIED
	}
}

func extensionsReloadToProto(reload string) omv1.SettingReload {
	switch reload {
	case "hot":
		return omv1.SettingReload_SETTING_RELOAD_HOT
	case "nested_only":
		return omv1.SettingReload_SETTING_RELOAD_NESTED_ONLY
	case "not_overridable":
		return omv1.SettingReload_SETTING_RELOAD_NOT_OVERRIDABLE
	default:
		return omv1.SettingReload_SETTING_RELOAD_UNSPECIFIED
	}
}

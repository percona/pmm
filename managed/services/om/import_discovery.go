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
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/common/model"

	"github.com/percona/pmm/managed/models"
)

// member_idx is the host:port the replica set knows a member by; member_state is its state, ARBITER for an
// arbiter. Both are labels on the per-member mongodb_members_configVersion series every data member exports.
const (
	labelMemberIdx     = "member_idx"
	labelMemberState   = "member_state"
	memberStateArbiter = "ARBITER"
)

// discoverUnmonitoredArbiters returns import members for the seed replica set's arbiters that PMM does not
// monitor, read from the config the monitored members export; best-effort, yielding none on a metrics miss.
func (s *Service) discoverUnmonitoredArbiters(ctx context.Context, seedServiceID string) []importMember {
	seed, err := models.FindServiceByID(s.db.Querier, seedServiceID)
	if err != nil || seed.ReplicationSet == "" {
		return nil
	}
	mongodb := models.MongoDBServiceType
	services, err := models.FindServices(s.db.Querier, models.ServiceFilters{ServiceType: &mongodb})
	if err != nil {
		s.l.Warnf("import arbiter discovery: failed to list MongoDB services: %s", err)
		return nil
	}
	ids := make([]string, 0, len(services))
	covered := make(map[string]struct{})
	for _, service := range services {
		if service.ReplicationSet != seed.ReplicationSet || service.Cluster != seed.Cluster {
			continue
		}
		ids = append(ids, service.ServiceID)
		for _, key := range s.serviceCoverageKeys(service) {
			covered[key] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return nil
	}

	matcher := fmt.Sprintf(`service_id=~%q,%s`, strings.Join(ids, "|"), highResolutionJob)
	arbiterHosts := configArbiterHosts(s.vmVector(ctx,
		fmt.Sprintf("last_over_time(%s{%s}[%s])", metricRSConfigVersion, matcher, metricsLookback)))
	if len(arbiterHosts) == 0 {
		return nil
	}
	monitored := monitoredArbiterCount(s.vmVector(ctx,
		fmt.Sprintf(`last_over_time(%s{%s,cluster_role=%q}[%s])`, metricUp, matcher, nodeTypeArbiter, metricsLookback)))
	return unmonitoredArbiterMembers(arbiterHosts, covered, monitored)
}

// serviceCoverageKeys returns the host strings a monitored member can be matched by: its own and its node's
// addresses and name, bare and as host:port, so a config member_idx is recognised as already monitored.
func (s *Service) serviceCoverageKeys(service *models.Service) []string {
	hosts := make([]string, 0, 3) //nolint:mnd
	if service.Address != nil && *service.Address != "" {
		hosts = append(hosts, *service.Address)
	}
	node, err := models.FindNodeByID(s.db.Querier, service.NodeID)
	if err == nil {
		if node.Address != "" {
			hosts = append(hosts, node.Address)
		}
		if node.NodeName != "" {
			hosts = append(hosts, node.NodeName)
		}
	}
	port := importDefaultMongoDBPort
	if service.Port != nil && *service.Port != 0 {
		port = *service.Port
	}
	keys := make([]string, 0, len(hosts)*2) //nolint:mnd
	for _, host := range hosts {
		keys = append(keys, host, net.JoinHostPort(host, strconv.Itoa(int(port))))
	}
	return keys
}

// vmVector runs one instant query and returns its vector, reporting a failure as no series rather than an
// error so discovery stays best-effort.
func (s *Service) vmVector(ctx context.Context, query string) model.Vector {
	value, warnings, _, err := s.vmClient.Query(ctx, query, time.Now())
	if err != nil {
		s.l.Warnf("import arbiter discovery: query '%s' failed: %s", query, err)
		return nil
	}
	for _, w := range warnings {
		s.l.Warnf("import arbiter discovery: query '%s': %s", query, w)
	}
	vector, ok := value.(model.Vector)
	if !ok {
		return nil
	}
	return vector
}

// configArbiterHosts returns the distinct member_idx a mongodb_members_configVersion vector reports as
// arbiters, sorted; every monitored member reports the whole config, so one arbiter is returned once.
func configArbiterHosts(vector model.Vector) []string {
	arbiter := make(map[string]struct{})
	for _, sample := range vector {
		idx := string(sample.Metric[labelMemberIdx])
		if idx == "" {
			continue
		}
		if strings.EqualFold(string(sample.Metric[labelMemberState]), memberStateArbiter) {
			arbiter[idx] = struct{}{}
		}
	}
	hosts := make([]string, 0, len(arbiter))
	for idx := range arbiter {
		hosts = append(hosts, idx)
	}
	slices.Sort(hosts)
	return hosts
}

// monitoredArbiterCount counts the monitored arbiter services in a mongodb_up{cluster_role="arbiter"} vector
// by distinct service id, the only coverage signal an arbiter gives since it reports no replica-set series.
func monitoredArbiterCount(vector model.Vector) int {
	ids := make(map[string]struct{})
	for _, sample := range vector {
		if id := string(sample.Metric["service_id"]); id != "" {
			ids[id] = struct{}{}
		}
	}
	return len(ids)
}

// unmonitoredArbiterMembers returns import members for the config arbiters no monitored member covers, capped
// at the config's arbiter count minus the monitored arbiters so a host-match miss never duplicates one.
func unmonitoredArbiterMembers(arbiterHosts []string, covered map[string]struct{}, monitoredArbiters int) []importMember {
	candidates := make([]string, 0, len(arbiterHosts))
	for _, idx := range arbiterHosts {
		if _, ok := covered[idx]; ok {
			continue
		}
		if _, ok := covered[hostWithoutPort(idx)]; ok {
			continue
		}
		candidates = append(candidates, idx)
	}
	limit := max(len(arbiterHosts)-monitoredArbiters, 0)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	members := make([]importMember, 0, len(candidates))
	for _, idx := range candidates {
		host := hostWithoutPort(idx)
		if host == "" {
			continue
		}
		members = append(members, importMember{MemberID: uuid.New().String(), Host: host, IsArbiter: true})
	}
	return members
}

// hostWithoutPort drops the port from a host:port, leaving an unported value unchanged.
func hostWithoutPort(hostPort string) string {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		return hostPort
	}
	return host
}

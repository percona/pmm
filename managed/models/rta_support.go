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

package models

import (
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/version"
)

// RTAMinAgentVersion returns the first pmm-agent release with the Real-Time Analytics collector for
// the given service type, and false if that type has no RTA.
func RTAMinAgentVersion(serviceType ServiceType) (version.FeatureVersion, bool) {
	switch serviceType {
	case MongoDBServiceType:
		return version.MongoDBRtaAgentSupportVersion, true
	case MySQLServiceType:
		return version.MySQLRtaAgentSupportVersion, true
	case PostgreSQLServiceType:
		return version.PostgreSQLRtaAgentSupportVersion, true
	default:
		return nil, false
	}
}

// IsRTASupported reports whether a pmm-agent of the given version can run RTA for the service type.
func IsRTASupported(pmmAgentVersion string, serviceType ServiceType) bool {
	minVersion, ok := RTAMinAgentVersion(serviceType)
	if !ok {
		return false
	}

	parsed, err := version.Parse(pmmAgentVersion)
	if err != nil {
		return false
	}

	return parsed.IsFeatureSupported(minVersion)
}

// RTANotSupportedMessage explains why a service's pmm-agent cannot run Real-Time Analytics.
func RTANotSupportedMessage(serviceName, serviceID, pmmAgentVersion string, serviceType ServiceType) string {
	if pmmAgentVersion == "" {
		pmmAgentVersion = "unknown"
	}

	minVersion, ok := RTAMinAgentVersion(serviceType)
	if !ok {
		return fmt.Sprintf("Service %s (id %s) of type %s does not support Real-Time Analytics.", serviceName, serviceID, serviceType)
	}

	return fmt.Sprintf("Service %s (id %s) has pmm-agent with version %s not supporting Real-Time Analytics; "+
		"pmm-agent %d.%d.%d or later is required.", serviceName, serviceID, pmmAgentVersion, minVersion.Major, minVersion.Minor, minVersion.Patch)
}

// RTANotSupportedError is the FailedPrecondition error for RTANotSupportedMessage.
func RTANotSupportedError(serviceName, serviceID, pmmAgentVersion string, serviceType ServiceType) error {
	return status.Error(codes.FailedPrecondition, RTANotSupportedMessage(serviceName, serviceID, pmmAgentVersion, serviceType))
}

// rtaSessionsLockClass is the first key of the advisory locks that LockRTASessions takes, "RTA" in ASCII.
const rtaSessionsLockClass = 0x525441

// LockRTASessions makes the changes to the Real-Time Analytics agents of the Service wait for each other until the
// transaction ends; unlike a lock on a row, it cannot deadlock with removing the Service or its Node.
func LockRTASessions(q *reform.Querier, serviceID string) error {
	_, err := q.Exec("SELECT pg_advisory_xact_lock($1, hashtext($2))", rtaSessionsLockClass, serviceID)
	if err != nil {
		return fmt.Errorf("failed to lock the Real-Time Analytics agents of service %s: %w", serviceID, err)
	}

	return nil
}

// checkNoRTAAgent refuses a second RTA agent for the Service: it would poll the database twice.
func checkNoRTAAgent(q *reform.Querier, service *Service, agentType AgentType) error {
	err := LockRTASessions(q, service.ServiceID)
	if err != nil {
		return err
	}

	agents, err := FindAgents(q, AgentFilters{ServiceID: service.ServiceID, AgentType: &agentType})
	if err != nil {
		return err
	}
	if len(agents) == 0 {
		return nil
	}

	return status.Errorf(codes.AlreadyExists, "Service %s (id %s) already has Real-Time Analytics agent %s. Change or enable it instead of adding another.",
		service.ServiceName, service.ServiceID, agents[0].AgentID)
}

// CheckNoEnabledRTAAgent refuses to enable the RTA agent while its Service has another enabled one; call it under LockRTASessions.
func CheckNoEnabledRTAAgent(q *reform.Querier, agent *Agent) error {
	agents, err := FindAgents(q, AgentFilters{ServiceID: *agent.ServiceID, AgentType: &agent.AgentType, Disabled: new(false)})
	if err != nil {
		return err
	}

	for _, other := range agents {
		if other.AgentID != agent.AgentID {
			return status.Errorf(codes.FailedPrecondition, "Service %s already has enabled Real-Time Analytics agent %s. Disable or remove it before enabling agent %s.",
				*agent.ServiceID, other.AgentID, agent.AgentID)
		}
	}

	return nil
}

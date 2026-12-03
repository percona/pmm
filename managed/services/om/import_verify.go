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
	"net/url"
	"strconv"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// verifyPollInterval and verifyTimeout bound how long one verification waits for the pmm-agent action to
// return before the gate reports the automation user unverified and the import stays checking.
const (
	verifyPollInterval = 1 * time.Second
	verifyTimeout      = 15 * time.Second
)

// importVerifier fulfils VerifyProvider for the import kind: it confirms the operator created PMM's
// automation user by authenticating as it through the seed member's pmm-agent.
type importVerifier struct {
	db      *reform.DB
	actions mongoActionStarter
}

// newImportVerifier builds the import verification gate over the given pmm-agent action starter.
func newImportVerifier(db *reform.DB, actions mongoActionStarter) importVerifier {
	return importVerifier{db: db, actions: actions}
}

// Verify reports whether the import's automation user authenticates; the admin-credential route creates
// the user itself and always passes, and a member that cannot authenticate yet reports not-verified.
func (v importVerifier) Verify(ctx context.Context, op *models.OmOperation) (bool, error) {
	params := importParamsOf(op)
	if params.Route != importRouteShowCommand {
		return true, nil
	}
	password, err := operationScopedAutomationPassword(v.db.Querier, op.ID)
	if err != nil {
		return false, err
	}
	return v.verifyAutomationUser(ctx, params.SeedServiceID, password)
}

// verifyAutomationUser authenticates as the automation user on one service through its pmm-agent by
// running replSetGetStatus; a result with no error proves the user exists with adequate privilege.
func (v importVerifier) verifyAutomationUser(ctx context.Context, serviceID, password string) (bool, error) {
	service, err := models.FindServiceByID(v.db.Querier, serviceID)
	if err != nil {
		return false, fmt.Errorf("failed to read the verification target service: %w", err)
	}
	agentID, err := v.agentForService(serviceID)
	if err != nil {
		return false, err
	}
	return v.runReplSetGetStatus(ctx, agentID, automationDSN(service, password))
}

// agentForService returns the pmm-agent that runs actions for a service.
func (v importVerifier) agentForService(serviceID string) (string, error) {
	agents, err := models.FindPMMAgentsForService(v.db.Querier, serviceID)
	if err != nil {
		return "", fmt.Errorf("failed to find a pmm-agent for service %s: %w", serviceID, err)
	}
	agentID, err := models.FindPmmAgentIDToRunActionOrJob("", agents)
	if err != nil {
		return "", fmt.Errorf("failed to pick a pmm-agent for service %s: %w", serviceID, err)
	}
	return agentID, nil
}

// runReplSetGetStatus dispatches the credentialed action and waits for its result; a result with no error
// is a verified authentication, an error reads as unverified, and a timeout stays unverified.
func (v importVerifier) runReplSetGetStatus(ctx context.Context, agentID, dsn string) (bool, error) {
	result, err := models.CreateActionResult(v.db.Querier, agentID)
	if err != nil {
		return false, fmt.Errorf("failed to record the verification action: %w", err)
	}
	delimiters := models.TemplateDelimsPair(dsn)
	err = v.actions.StartMongoDBQueryReplSetGetStatusAction(ctx, result.ID, agentID, dsn, nil, &delimiters)
	if err != nil {
		return false, fmt.Errorf("failed to start the verification action: %w", err)
	}
	return v.awaitActionResult(ctx, result.ID)
}

// awaitActionResult polls the action result until it completes or the verification window elapses; a
// completed result carrying an error reads as unverified rather than as a gate failure.
func (v importVerifier) awaitActionResult(ctx context.Context, resultID string) (bool, error) {
	deadline := time.Now().Add(verifyTimeout)
	ticker := time.NewTicker(verifyPollInterval)
	defer ticker.Stop()
	for {
		result, err := models.FindActionResultByID(v.db.Querier, resultID)
		if err != nil {
			return false, fmt.Errorf("failed to read the verification result: %w", err)
		}
		if result.Done {
			return result.Error == "", nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
		}
	}
}

// automationDSN builds a direct-connection MongoDB URI that authenticates as the automation user against
// a service's own bind address, the host the service's pmm-agent reaches locally.
func automationDSN(service *models.Service, password string) string {
	host := "127.0.0.1"
	if service.Address != nil && *service.Address != "" {
		host = *service.Address
	}
	port := strconv.Itoa(int(importDefaultMongoDBPort))
	if service.Port != nil && *service.Port != 0 {
		port = strconv.Itoa(int(*service.Port))
	}
	uri := url.URL{
		Scheme:   "mongodb",
		User:     url.UserPassword(automationUsername, password),
		Host:     net.JoinHostPort(host, port),
		Path:     "/",
		RawQuery: "authSource=admin&directConnection=true",
	}
	return uri.String()
}

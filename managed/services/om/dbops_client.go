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
	"net/http"
	"time"
)

const dbopsAppModule = "om_dbops"

// dbopsRequestTimeout is short because a trigger returns once the dispatch is accepted and a read
// reconciles against one in-flight dispatch.
const dbopsRequestTimeout = 15 * time.Second

type extensionsDbopsRun struct {
	ID             string     `json:"id"`
	Status         string     `json:"status"`
	ResultKind     *string    `json:"result_kind"`
	ResultDetail   *string    `json:"result_detail"`
	ResultReason   *string    `json:"result_reason"`
	ReplicaSetName string     `json:"replica_set_name"`
	TargetHost     string     `json:"target_host"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
}

type extensionsRoleSpec struct {
	Role string `json:"role"`
	DB   string `json:"db"`
}

// extensionsTriggerDbopsRunRequest carries both credentials transiently; om_dbops renders them into the
// dispatched script and never persists them.
type extensionsTriggerDbopsRunRequest struct {
	IdempotencyKey     string               `json:"idempotency_key"`
	ReplicaSetName     string               `json:"replica_set_name"`
	TargetHost         string               `json:"target_host"`
	Port               uint32               `json:"port"`
	AdminUsername      string               `json:"admin_username"`
	AdminPassword      string               `json:"admin_password"`
	AutomationUsername string               `json:"automation_username"`
	AutomationPassword string               `json:"automation_password"`
	Roles              []extensionsRoleSpec `json:"roles"`
}

// extensionsTriggerDropUserRequest carries the automation credential transiently; om_dbops authenticates
// the drop as that user and never persists it.
type extensionsTriggerDropUserRequest struct {
	IdempotencyKey     string `json:"idempotency_key"`
	ReplicaSetName     string `json:"replica_set_name"`
	TargetHost         string `json:"target_host"`
	Port               uint32 `json:"port"`
	AutomationUsername string `json:"automation_username"`
	AutomationPassword string `json:"automation_password"`
}

// extensionsServiceUserRunRequest creates or updates a service user and its named custom roles, authenticated
// as the automation user; both passwords are transient and om_dbops never persists them.
type extensionsServiceUserRunRequest struct {
	IdempotencyKey     string               `json:"idempotency_key"`
	ReplicaSetName     string               `json:"replica_set_name"`
	TargetHost         string               `json:"target_host"`
	Port               uint32               `json:"port"`
	AutomationUsername string               `json:"automation_username"`
	AutomationPassword string               `json:"automation_password"`
	Username           string               `json:"username"`
	Password           string               `json:"password"`
	Roles              []extensionsRoleSpec `json:"roles"`
	CustomRoles        []string             `json:"custom_roles"`
}

// extensionsServiceUserDropRunRequest drops a service user and its named custom roles, authenticated as the
// automation user; an absent user or role is success.
type extensionsServiceUserDropRunRequest struct {
	IdempotencyKey     string   `json:"idempotency_key"`
	ReplicaSetName     string   `json:"replica_set_name"`
	TargetHost         string   `json:"target_host"`
	Port               uint32   `json:"port"`
	AutomationUsername string   `json:"automation_username"`
	AutomationPassword string   `json:"automation_password"`
	Username           string   `json:"username"`
	CustomRoles        []string `json:"custom_roles"`
}

// Dbops run statuses, matching om_dbops's DbopsRunStatus values.
const (
	dbopsRunRunning = "running"
	dbopsRunDone    = "done"
)

// Step result kinds, matching om_dbops's StepResultKind values.
const (
	dbopsResultOK       = "ok"
	dbopsResultBlocked  = "blocked"
	dbopsResultFailed   = "failed"
	dbopsResultTimedOut = "timed_out"
	dbopsResultUnknown  = "unknown"
)

type dbopsClient struct {
	app extensionsApp
}

// triggerRun dispatches one createUser against the resolved primary, idempotent on the request's key.
func (c *dbopsClient) triggerRun(ctx context.Context, req extensionsTriggerDbopsRunRequest) (*extensionsDbopsRun, error) {
	return c.post(ctx, "runs", req)
}

// triggerDrop dispatches one dropUser against the resolved primary, idempotent on the request's key.
func (c *dbopsClient) triggerDrop(ctx context.Context, req extensionsTriggerDropUserRequest) (*extensionsDbopsRun, error) {
	return c.post(ctx, "drop-runs", req)
}

// triggerServiceUserRun dispatches one service-user create or update against the resolved primary,
// idempotent on the request's key.
func (c *dbopsClient) triggerServiceUserRun(ctx context.Context, req extensionsServiceUserRunRequest) (*extensionsDbopsRun, error) {
	return c.post(ctx, "service-user-runs", req)
}

// triggerServiceUserDropRun dispatches one service-user drop against the resolved primary, idempotent on
// the request's key.
func (c *dbopsClient) triggerServiceUserDropRun(ctx context.Context, req extensionsServiceUserDropRunRequest) (*extensionsDbopsRun, error) {
	return c.post(ctx, "service-user-drop-runs", req)
}

// post sends one run request to om_dbops and returns the run it created or already holds for the key.
func (c *dbopsClient) post(ctx context.Context, path string, body any) (*extensionsDbopsRun, error) {
	ctx, cancel := context.WithTimeout(ctx, dbopsRequestTimeout)
	defer cancel()

	run := &extensionsDbopsRun{}
	err := c.app.call(ctx, inventoryCall{method: http.MethodPost, path: path, body: body}, run)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// getRun returns the run as om_dbops reconciles it against its in-flight dispatch.
func (c *dbopsClient) getRun(ctx context.Context, runID string) (*extensionsDbopsRun, error) {
	ctx, cancel := context.WithTimeout(ctx, dbopsRequestTimeout)
	defer cancel()

	run := &extensionsDbopsRun{}
	call := inventoryCall{method: http.MethodGet, path: inventoryPath("runs", runID)}
	err := c.app.call(ctx, call, run)
	if err != nil {
		return nil, err
	}
	return run, nil
}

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
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"

	"github.com/percona/pmm/managed/models"
)

// victoriaMetricsClient is a subset of methods of prometheus' API used by this package.
type victoriaMetricsClient interface {
	Query(ctx context.Context, query string, ts time.Time, opts ...v1.Option) (model.Value, v1.Warnings, v1.Infos, error)
}

// haChecker reports HA leadership so a write-triggering RPC can refuse on a follower.
// A Service built without one treats every node as the leader.
type haChecker interface {
	IsLeader() bool
	LeaderID() string
}

// agentConnectionChecker reports whether a pmm-agent is currently connected.
// A Service built without one treats every host as disconnected, failing closed on automation eligibility.
type agentConnectionChecker interface {
	IsConnected(pmmAgentID string) bool
}

// agentStateUpdater tells a pmm-agent to refresh its state. It must follow any direct Agent row insert,
// since pmm-agent only starts a new exporter in response to this push.
type agentStateUpdater interface {
	RequestStateUpdate(ctx context.Context, pmmAgentID string)
}

// OperationEffects runs an operation's post-commit side effects, which touch pmm-agent and the
// inventory app and so cannot run inside the finalize transaction. The Service implements it.
type OperationEffects interface {
	SettleRemovedNodes(ctx context.Context, nodeIDs []string)
}

// CheckProvider supplies a checking operation's declared check set and the current facts the driver
// evaluates it against. E0-T4's health projection implements it; a fake stands in for tests.
type CheckProvider interface {
	CheckInputs(ctx context.Context, op *models.OmOperation, kind OperationKind) (CheckSet, map[string]any, map[string]time.Duration, map[string]map[string]any, error)
}

// StepExecutorProvider supplies the executor that runs a running operation's steps on the host.
// E0-T3 implements it; a fake stands in for tests.
type StepExecutorProvider interface {
	Executor(op *models.OmOperation, kind OperationKind) (StepExecutor, error)
}

// VerifyProvider confirms an operation's out-of-band prerequisite is in place before it may await
// confirmation; the import show-command route uses it to check the operator created the automation user.
type VerifyProvider interface {
	Verify(ctx context.Context, op *models.OmOperation) (bool, error)
}

// mongoActionStarter starts a credentialed MongoDB query action on a pmm-agent, its result landing in
// an action_results row the caller polls; ActionsService fulfils it.
type mongoActionStarter interface {
	StartMongoDBQueryReplSetGetStatusAction(ctx context.Context, id, pmmAgentID, dsn string, files map[string]string, tdp *models.DelimiterPair) error
}

// pbmHostStepRunner is the subset of the om_backup client the backup-agent steps use.
type pbmHostStepRunner interface {
	dispatchHostStep(ctx context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error)
	observeHostStep(ctx context.Context, submissionID string) (*extensionsPbmHostStepObservation, error)
}

// serviceUserRunner is the subset of the om_dbops client the backup agent's user steps use.
type serviceUserRunner interface {
	triggerServiceUserRun(ctx context.Context, req extensionsServiceUserRunRequest) (*extensionsDbopsRun, error)
	triggerServiceUserDropRun(ctx context.Context, req extensionsServiceUserDropRunRequest) (*extensionsDbopsRun, error)
	getRun(ctx context.Context, runID string) (*extensionsDbopsRun, error)
}

// backupStateScanner is the subset of the om_inventory scan client the backup-agent refresh step uses.
type backupStateScanner interface {
	startClusterScan(ctx context.Context, clusterID, profile, idempotencyKey, pbmReader string) (*scanRun, error)
	startPbmScan(ctx context.Context, clusterID, idempotencyKey, reader string) (*scanRun, error)
	getScanRun(ctx context.Context, runID string) (*scanRun, error)
}

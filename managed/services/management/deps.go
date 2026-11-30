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

package management

import (
	"context"
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/pi/check"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/services"
)

// agentsRegistry is a subset of methods of agents.Registry used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type agentsRegistry interface {
	IsConnected(pmmAgentID string) bool
	Kick(ctx context.Context, pmmAgentID string)
	StoreSecret(ctx context.Context, q *reform.Querier, pmmAgentID, path string, data map[string]string) error
}

// agentsStateUpdater is subset of methods of agents.StateUpdater used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type agentsStateUpdater interface {
	RequestStateUpdate(ctx context.Context, pmmAgentID string)
}

// prometheusService is a subset of methods of victoriametrics.Service used by this package.
// We use it instead of real type to avoid dependency cycle.
//
// FIXME Rename to victoriaMetrics.Service, update tests.
type prometheusService interface {
	RequestConfigurationUpdate()
	// ForceConfigurationUpdate triggers immediate synchronous configuration update,
	// bypassing the batch delay. Use this for critical updates like port changes.
	ForceConfigurationUpdate(ctx context.Context) error
}

// checksService is a subset of methods of checks.Service used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type checksService interface { //nolint:interfacebloat
	StartChecks(ctx context.Context, checkNames, serviceIDs []string) (string, error)
	GetChecks() (map[string]check.Check, error)
	GetInsights(ctx context.Context, filters models.InsightFilters, pageIndex, pageSize int) ([]*models.Insight, int, error)
	GetRuns(ctx context.Context, filters models.AdvisorRunFilters, pageIndex, pageSize int) ([]*models.AdvisorRun, int, error)
	GetInsightsFilterValues(ctx context.Context) ([]string, []string, error)
	GetDisabledChecks(ctx context.Context) ([]string, error)
	GetDisabledServicesForChecks(ctx context.Context) (map[string][]string, error)
	DisableChecks(ctx context.Context, checkNames []string) error
	EnableChecks(ctx context.Context, checkNames []string) error
	DisableChecksForServices(ctx context.Context, checkName string, serviceIDs []string) error
	EnableChecksForServices(ctx context.Context, checkName string, serviceIDs []string) error
	CreateAdvisorCheck(ctx context.Context, c check.Check) error
	UpdateAdvisorCheck(ctx context.Context, c check.Check) error
	DeleteAdvisorCheck(ctx context.Context, name string) error
	TestAdvisorCheck(ctx context.Context, c check.Check, serviceID string) ([]services.CheckResult, string, error)
	ListTestTargets(ctx context.Context, technology check.Technology) ([]services.Target, error)
	ListServices(ctx context.Context) ([]services.Target, error)
	GetSettings(ctx context.Context) (*models.Settings, error)
	SendTestNotification(recipients []string, severities []common.Severity) error
	EmailInsights(ctx context.Context, filters models.InsightFilters, recipients []string) (int, error)
	GetRunsWaitedFor(ctx context.Context, runs []*models.AdvisorRun) (map[string]*models.AdvisorRun, error)
	GetSchedules(ctx context.Context) ([]*models.AdvisorSchedule, error)
	GetLastScheduleRuns(ctx context.Context) (map[string]*models.AdvisorRun, error)
	CreateSchedule(ctx context.Context, sc *models.AdvisorSchedule) error
	UpdateSchedule(ctx context.Context, sc *models.AdvisorSchedule) error
	DeleteSchedule(ctx context.Context, id string) error
	RunSchedule(ctx context.Context, scheduleID string) (string, error)
}

// grafanaClient is a subset of methods of grafana.Client used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type grafanaClient interface {
	CreateAnnotation(ctx context.Context, tags []string, time time.Time, text string, user string) (string, error)
	CreateServiceAccount(ctx context.Context, noneName string, reregister bool) (int, string, error)
	DeleteServiceAccount(ctx context.Context, noneName string, force bool) (string, error)
}

// jobsService is a subset of methods of agents.JobsService used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type jobsService interface { //nolint:unused
	StopJob(jobID string) error
}

// connectionChecker is a subset of methods of agents.ConnectionCheck.
// We use it instead of real type for testing and to avoid dependency cycle.
type connectionChecker interface {
	CheckConnectionToService(ctx context.Context, q *reform.Querier, service *models.Service, agent *models.Agent) error
}

// serviceInfoBroker is a subset of methods of serviceinfobroker.ServiceInfoBroker used by this package.
type serviceInfoBroker interface {
	GetInfoFromService(ctx context.Context, q *reform.Querier, service *models.Service, agent *models.Agent) error
}

// versionCache is a subset of methods of versioncache.Service used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type versionCache interface {
	RequestSoftwareVersionsUpdate()
}

// victoriaMetricsClient is a subset of methods of prometheus' API used by this package.
// We use it instead of real type for testing and to avoid dependency cycle.
type victoriaMetricsClient interface {
	Query(ctx context.Context, query string, ts time.Time, opts ...v1.Option) (model.Value, v1.Warnings, v1.Infos, error)
}

// scheduledTasksRemover is a subset of methods of common.MgmtServices used by this package.
// We use it instead of real type for testing.
type scheduledTasksRemover interface {
	RemoveScheduledTasks(ctx context.Context, db *reform.DB, params *models.ChangeStandardLabelsParams) error
	CheckClusterUnlocked(ctx context.Context, db *reform.DB, params *models.ChangeStandardLabelsParams) error
}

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

// Package inventory contains inventory API implementation.
package inventory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/api/common"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	mgmtcommon "github.com/percona/pmm/managed/services/management/common"
	"github.com/percona/pmm/managed/utils/duration"
	"github.com/percona/pmm/managed/utils/env"
	"github.com/percona/pmm/utils/logger"
	"github.com/percona/pmm/utils/vault"
)

// AgentsService works with inventory API Agents.
type AgentsService struct {
	r     agentsRegistry
	a     agentService
	state agentsStateUpdater
	vmdb  prometheusService
	db    *reform.DB
	cc    connectionChecker
	sib   serviceInfoBroker

	// protectedNodePrefixes holds the Node name prefixes of the Nodes this PMM deployment
	// provisioned for itself, whose pmm-agents users cannot remove, see services.CheckPMMAgentRemovable.
	protectedNodePrefixes []string
}

// NewAgentsService creates new AgentsService.
func NewAgentsService(
	db *reform.DB,
	r agentsRegistry,
	state agentsStateUpdater,
	vmdb prometheusService,
	cc connectionChecker,
	sib serviceInfoBroker,
	a agentService,
	protectedNodePrefixes []string,
) *AgentsService {
	return &AgentsService{
		r:                     r,
		a:                     a,
		state:                 state,
		vmdb:                  vmdb,
		db:                    db,
		cc:                    cc,
		sib:                   sib,
		protectedNodePrefixes: protectedNodePrefixes,
	}
}

func toInventoryAgent(q *reform.Querier, row *models.Agent, registry agentsRegistry) (inventoryv1.Agent, error) { //nolint:ireturn
	agent, err := services.ToAPIAgent(q, row)
	if err != nil {
		return nil, err
	}

	if row.AgentType == models.PMMAgentType {
		pmmAgent, ok := agent.(*inventoryv1.PMMAgent)
		if !ok {
			return nil, unexpectedAgentTypeError(agent)
		}
		pmmAgent.Connected = registry.IsConnected(row.AgentID)
	}
	return agent, nil
}

// List selects all Agents in a stable order for a given service.
func (as *AgentsService) List(ctx context.Context, filters models.AgentFilters) ([]inventoryv1.Agent, error) {
	var res []inventoryv1.Agent
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		got := 0
		if filters.PMMAgentID != "" {
			got++
		}
		if filters.NodeID != "" {
			got++
		}
		if filters.ServiceID != "" {
			got++
		}
		if got > 1 {
			return status.Errorf(codes.InvalidArgument, "expected at most one param: pmm_agent_id, node_id or service_id")
		}
		settings, err := models.GetSettings(tx)
		if err != nil {
			return err
		}
		filters.IgnoreNomad = !settings.IsNomadEnabled()

		agents, err := models.FindAgents(tx.Querier, filters)
		if err != nil {
			return err
		}

		// TODO That loop makes len(agents) SELECTs, that can be slow. Optimize when needed.
		res = make([]inventoryv1.Agent, len(agents))
		for i, a := range agents {
			res[i], err = toInventoryAgent(tx.Querier, a, as.r)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return res, e
}

// Get selects a single Agent by ID.
func (as *AgentsService) Get(ctx context.Context, id string) (inventoryv1.Agent, error) { //nolint:ireturn
	var res inventoryv1.Agent
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		row, err := models.FindAgentByID(tx.Querier, id)
		if err != nil {
			return err
		}

		res, err = toInventoryAgent(tx.Querier, row, as.r)
		return err
	})
	return res, e
}

// Logs by Agent ID.
func (as *AgentsService) Logs(ctx context.Context, id string, limit uint32) ([]string, uint32, error) {
	agent, err := models.FindAgentByID(as.db.Querier, id)
	if err != nil {
		return nil, 0, err
	}

	pmmAgentID := models.ExtractPmmAgentID(agent)
	return as.a.Logs(ctx, pmmAgentID, id, limit)
}

// AddPMMAgent inserts pmm-agent Agent with given parameters.
func (as *AgentsService) AddPMMAgent(ctx context.Context, p *inventoryv1.AddPMMAgentParams) (*inventoryv1.AddAgentResponse, error) {
	var agent *inventoryv1.PMMAgent
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		row, err := models.CreatePMMAgent(tx.Querier, p.RunsOnNodeId, p.CustomLabels)
		if err != nil {
			return err
		}

		aa, err := toInventoryAgent(tx.Querier, row, as.r)
		if err != nil {
			return err
		}
		pmmAgent, ok := aa.(*inventoryv1.PMMAgent)
		if !ok {
			return unexpectedAgentTypeError(aa)
		}
		agent = pmmAgent
		return nil
	})

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_PmmAgent{
			PmmAgent: agent,
		},
	}

	return res, e
}

// AddNodeExporter inserts node_exporter Agent with given parameters.
func (as *AgentsService) AddNodeExporter(ctx context.Context, p *inventoryv1.AddNodeExporterParams) (*inventoryv1.AddAgentResponse, error) {
	var agent *inventoryv1.NodeExporter
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		row, err := models.CreateNodeExporter(tx.Querier, p.PmmAgentId, p.CustomLabels, p.PushMetrics, p.ExposeExporter,
			p.DisableCollectors, nil, services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_ERROR))
		if err != nil {
			return err
		}

		aa, err := services.ToAPIAgent(tx.Querier, row)
		if err != nil {
			return err
		}
		nodeExporter, ok := aa.(*inventoryv1.NodeExporter)
		if !ok {
			return unexpectedAgentTypeError(aa)
		}
		agent = nodeExporter
		return nil
	})
	if e != nil {
		return nil, e
	}

	as.state.RequestStateUpdate(ctx, p.PmmAgentId)
	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_NodeExporter{
			NodeExporter: agent,
		},
	}

	return res, nil
}

// hasNewDisabledCollectors reports whether next disables a collector that current does not.
func hasNewDisabledCollectors(current, next []string) bool {
	for _, collector := range next {
		if !slices.Contains(current, collector) {
			return true
		}
	}

	return false
}

// disabledCollectorsUnion returns, without duplicates, every collector disabled either before or
// after the change.
func disabledCollectorsUnion(current, next []string) []string {
	union := make([]string, 0, len(current)+len(next))
	for _, collector := range slices.Concat(current, next) {
		if !slices.Contains(union, collector) {
			union = append(union, collector)
		}
	}

	return union
}

// widenDisabledCollectors stores an intermediate disabled-collector set and rebuilds the
// VictoriaMetrics configuration from it synchronously, the same way port changes are handled in
// agents.Handler.stateChanged (PMM-14267). The set is a superset of what the running exporter has
// disabled and of what it will have disabled after the restart, so the resulting collect[] names
// only collectors that both processes know.
//
// It returns the set the agent had before, which the caller restores if the change it makes next
// fails, or nil when next disables nothing new and no widening was needed.
//
// The read of the stored set and the write of the union share a transaction, so two concurrent
// changes to the same agent cannot both widen from the same snapshot. They are still not
// serialized against each other end to end: the union is committed before the rebuild reads it,
// so a change that starts after this one commits and finishes before it applies the requested list
// can still widen from a set that is about to be replaced. Full serialization is deferred to the
// follow-up that serializes ForceConfigurationUpdate against victoriametrics.Service.reloadCh.
//
// The union is committed rather than staged, and it has to be - ForceConfigurationUpdate reads the
// inventory through its own querier, so nothing uncommitted reaches the rebuild. That makes the
// intermediate state durable rather than transient: if pmm-managed dies between this commit and
// the caller's own change, or is killed during the forced rebuild, the agent keeps the union
// - collectors the user never asked to disable stay disabled - until the next ChangeNodeExporter
// call for that agent. Reconciling it on startup is deferred to the same follow-up.
func (as *AgentsService) widenDisabledCollectors(ctx context.Context, agentID string, next []string) ([]string, error) {
	var widenedFrom []string

	err := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		widenedFrom = nil

		current, err := models.FindAgentByID(tx.Querier, agentID)
		if err != nil {
			return err
		}

		// Leave another agent type untouched: executeAgentChange rejects the request next, and nothing
		// may be committed before it does.
		if current.AgentType != models.NodeExporterType {
			return nil
		}

		// empty but non-nil, so that restoring it reads as "nothing disabled" rather than as
		// "no change" in models.ChangeExporterOptions
		previous := append([]string{}, current.ExporterOptions.DisabledCollectors...)
		if !hasNewDisabledCollectors(previous, next) {
			// nothing leaves the scrape config, so the asynchronous update keeps the right order
			return nil
		}

		params := &models.ChangeAgentParams{
			ExporterOptions: &models.ChangeExporterOptions{
				DisabledCollectors: disabledCollectorsUnion(previous, next),
			},
		}

		_, err = models.ApplyAgentChange(tx.Querier, current, params)
		if err != nil {
			return err
		}

		widenedFrom = previous

		return nil
	})
	if err != nil {
		return nil, err
	}

	if widenedFrom == nil {
		return nil, nil
	}

	err = as.vmdb.ForceConfigurationUpdate(ctx)
	if err != nil {
		// The requested list is applied by the caller, so the asynchronous update still converges on
		// it; scrapes may answer with HTTP 400 until it does.
		logger.Get(ctx).Warnf("Failed to force VictoriaMetrics configuration update: %s.", err)
		as.vmdb.RequestConfigurationUpdate()
	}

	return widenedFrom, nil
}

// ChangeNodeExporter updates node_exporter Agent with given parameters.
func (as *AgentsService) ChangeNodeExporter(ctx context.Context, agentID string, p *inventoryv1.ChangeNodeExporterParams) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:      p.Enable,
		CustomLabels: convertCustomLabels(p.CustomLabels),
		LogLevel:     convertLogLevel(p.LogLevel),
		// Always skip the connection check for node_exporter
		SkipConnectionCheck: true,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	// node_exporter answers the whole resolution endpoint with HTTP 400 when collect[] names a
	// collector it does not know, so a collector being disabled has to leave the scrape config before
	// the exporter restarts without it, while a collector being re-enabled may only enter the config
	// after that restart. A single request can do both at once, so the configuration is first rebuilt
	// from the union of the two sets - the collectors that stay enabled whichever process answers the
	// scrape - and the requested list is applied afterwards. What the union holds back is picked up by
	// the asynchronous update that agents.Handler.stateChanged triggers once the exporter is back up.
	var widenedFrom []string
	if p.DisableCollectors != nil {
		var err error

		widenedFrom, err = as.widenDisabledCollectors(ctx, agentID, p.DisableCollectors)
		if err != nil {
			return nil, err
		}
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.NodeExporterType, params)
	if err != nil {
		if widenedFrom != nil {
			// The widened set is already committed, so put the agent back the way the caller found it.
			// This is best-effort: the error the caller gets is the one from the change it asked for,
			// and a failed restore leaves the agent on the union - the same state a crash here would
			// leave behind, and one that the next successful change of this agent clears.
			restore := &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					DisabledCollectors: widenedFrom,
				},
			}

			current, restoreErr := models.FindAgentByID(as.db.Querier, agentID)
			if restoreErr == nil {
				_, restoreErr = models.ApplyAgentChange(as.db.Querier, current, restore)
			}
			if restoreErr != nil {
				logger.Get(ctx).Errorf("Failed to restore disabled collectors of agent %s: %s.", agentID, restoreErr)
			}

			as.vmdb.RequestConfigurationUpdate()
		}

		return nil, err
	}

	nodeExporter, ok := agent.(*inventoryv1.NodeExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}

	as.state.RequestStateUpdate(ctx, nodeExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_NodeExporter{
			NodeExporter: nodeExporter,
		},
	}

	return res, nil
}

// AddMySQLdExporter inserts mysqld_exporter Agent with given parameters and returns it and an actual table count.
func (as *AgentsService) AddMySQLdExporter(ctx context.Context, p *inventoryv1.AddMySQLdExporterParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddMySQLdExporterParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	mysqlOptions, err := models.MySQLOptionsFromRequest(p)
	if err != nil {
		return nil, err
	}
	mysqlOptions.TableCountTablestatsGroupLimit = p.TablestatsGroupTableLimit

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		AgentPassword: p.AgentPassword,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		ExporterOptions: models.ExporterOptions{
			PushMetrics:        p.PushMetrics,
			DisabledCollectors: p.DisableCollectors,
			ExposeExporter:     p.ExposeExporter,
			ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
		},
		MySQLOptions:        mysqlOptions,
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_ERROR),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.MySQLdExporterType, params, true)
	if err != nil {
		return nil, err
	}

	mysqldExporter, ok := agent.(*inventoryv1.MySQLdExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_MysqldExporter{
			MysqldExporter: mysqldExporter,
		},
	}

	return res, nil
}

// ChangeMySQLdExporter updates mysqld_exporter Agent with given parameters.
func (as *AgentsService) ChangeMySQLdExporter(ctx context.Context, agentID string, p *inventoryv1.ChangeMySQLdExporterParams) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		AgentPassword:       p.AgentPassword,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set MySQLOptions
	params.MySQLOptions = &models.ChangeMySQLOptions{
		TLSCa:                          p.TlsCa,
		TLSCert:                        p.TlsCert,
		TLSKey:                         p.TlsKey,
		TableCountTablestatsGroupLimit: p.TablestatsGroupTableLimit,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
		ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.MySQLdExporterType, params)
	if err != nil {
		return nil, err
	}

	mysqldExporter, ok := agent.(*inventoryv1.MySQLdExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, mysqldExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_MysqldExporter{
			MysqldExporter: mysqldExporter,
		},
	}

	return res, nil
}

// AddMongoDBExporter inserts mongodb_exporter Agent with given parameters.
func (as *AgentsService) AddMongoDBExporter(ctx context.Context, p *inventoryv1.AddMongoDBExporterParams) (*inventoryv1.AddAgentResponse, error) {
	// No existing agent to grandfather: this is a new agent, so any reserved name is rejected outright.
	err := mgmtcommon.ValidateMongoDBExporterEnvVarNames(p.GetEnvironmentVariableNames(), nil)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:               p.PmmAgentId,
		ServiceID:                p.ServiceId,
		Username:                 p.Username,
		Password:                 p.Password,
		VaultPath:                p.VaultPath,
		AgentPassword:            p.AgentPassword,
		CustomLabels:             p.CustomLabels,
		EnvironmentVariableNames: p.GetEnvironmentVariableNames(),
		TLS:                      p.Tls,
		TLSSkipVerify:            p.TlsSkipVerify,
		MongoDBOptions:           models.MongoDBOptionsFromRequest(p),
		ExporterOptions: models.ExporterOptions{
			PushMetrics:        p.PushMetrics,
			DisabledCollectors: p.DisableCollectors,
			ExposeExporter:     p.ExposeExporter,
			ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
		},
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.MongoDBExporterType, params, true)
	if err != nil {
		return nil, err
	}

	mongodbExporter, ok := agent.(*inventoryv1.MongoDBExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_MongodbExporter{
			MongodbExporter: mongodbExporter,
		},
	}

	return res, nil
}

// ChangeMongoDBExporter updates mongo_exporter Agent with given parameters.
func (as *AgentsService) ChangeMongoDBExporter(
	ctx context.Context,
	agentID string,
	p *inventoryv1.ChangeMongoDBExporterParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// EnvironmentVariableNames is a full-replace field: nil means "leave unchanged" and an empty
	// list means "remove all". Neither can carry a reserved name, so in both cases there is nothing
	// to validate and no reason to look up (and lock) the agent's currently-stored names.
	var checkEnvVarNames func(current *models.Agent) error
	if names := p.GetEnvironmentVariableNames().GetValues(); len(names) > 0 {
		checkEnvVarNames = func(current *models.Agent) error {
			return mgmtcommon.ValidateMongoDBExporterEnvVarNames(names, current.GrandfatheredEnvironmentVariableNames())
		}
	}

	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:                  p.Enable,
		Username:                 p.Username,
		Password:                 p.Password,
		VaultPath:                p.VaultPath,
		TLS:                      p.Tls,
		TLSSkipVerify:            p.TlsSkipVerify,
		AgentPassword:            p.AgentPassword,
		CustomLabels:             convertCustomLabels(p.CustomLabels),
		EnvironmentVariableNames: convertEnvironmentVariableNames(p.EnvironmentVariableNames),
		LogLevel:                 convertLogLevel(p.LogLevel),
		SkipConnectionCheck:      p.GetSkipConnectionCheck(),
	}

	// Set MongoDBOptions
	params.MongoDBOptions = &models.ChangeMongoDBOptions{
		TLSCertificateKey:              p.TlsCertificateKey,
		TLSCertificateKeyFilePassword:  p.TlsCertificateKeyFilePassword,
		TLSCa:                          p.TlsCa,
		AuthenticationMechanism:        p.AuthenticationMechanism,
		AuthenticationDatabase:         p.AuthenticationDatabase,
		StatsCollections:               p.StatsCollections,
		CollectionsLimit:               p.CollectionsLimit,
		EnableAllCollectors:            p.EnableAllCollectors,
		EnableDiagnosticDataHistograms: p.EnableDiagnosticDataHistograms,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
		ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
	}

	agent, err := as.executeAgentChangeChecked(ctx, agentID, models.MongoDBExporterType, params, checkEnvVarNames)
	if err != nil {
		return nil, err
	}

	mongodbExporter, ok := agent.(*inventoryv1.MongoDBExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, mongodbExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_MongodbExporter{
			MongodbExporter: mongodbExporter,
		},
	}

	return res, nil
}

// AddQANMySQLPerfSchemaAgent adds MySQL PerfSchema QAN Agent.
func (as *AgentsService) AddQANMySQLPerfSchemaAgent(ctx context.Context, p *inventoryv1.AddQANMySQLPerfSchemaAgentParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddQANMySQLPerfSchemaAgentParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	mysqlOptions, err := models.MySQLOptionsFromRequest(p)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength:          p.MaxQueryLength,
			QueryExamplesDisabled:   p.DisableQueryExamples,
			CommentsParsingDisabled: p.DisableCommentsParsing,
		},
		MySQLOptions:        mysqlOptions,
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANMySQLPerfSchemaAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMySQLPerfSchemaAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanMysqlPerfschemaAgent{
			QanMysqlPerfschemaAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANMySQLPerfSchemaAgent updates MySQL PerfSchema QAN Agent with given parameters.
func (as *AgentsService) ChangeQANMySQLPerfSchemaAgent(
	ctx context.Context,
	agentID string,
	p *inventoryv1.ChangeQANMySQLPerfSchemaAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength:          p.MaxQueryLength,
		QueryExamplesDisabled:   p.DisableQueryExamples,
		CommentsParsingDisabled: p.DisableCommentsParsing,
	}

	// Set MySQLOptions
	params.MySQLOptions = &models.ChangeMySQLOptions{
		TLSCa:   p.TlsCa,
		TLSCert: p.TlsCert,
		TLSKey:  p.TlsKey,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANMySQLPerfSchemaAgentType, params)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMySQLPerfSchemaAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, qanAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanMysqlPerfschemaAgent{
			QanMysqlPerfschemaAgent: qanAgent,
		},
	}
	return res, nil
}

// AddQANMySQLSlowlogAgent adds MySQL Slowlog QAN Agent.
func (as *AgentsService) AddQANMySQLSlowlogAgent(ctx context.Context, p *inventoryv1.AddQANMySQLSlowlogAgentParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddQANMySQLSlowlogAgentParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	mysqlOptions, err := models.MySQLOptionsFromRequest(p)
	if err != nil {
		return nil, err
	}

	// tweak according to API docs
	maxSlowlogFileSize := max(p.MaxSlowlogFileSize, 0)

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength:          p.MaxQueryLength,
			QueryExamplesDisabled:   p.DisableQueryExamples,
			CommentsParsingDisabled: p.DisableCommentsParsing,
			MaxQueryLogSize:         maxSlowlogFileSize,
		},
		MySQLOptions:        mysqlOptions,
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANMySQLSlowlogAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMySQLSlowlogAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanMysqlSlowlogAgent{
			QanMysqlSlowlogAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANMySQLSlowlogAgent updates MySQL Slowlog QAN Agent with given parameters.
func (as *AgentsService) ChangeQANMySQLSlowlogAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeQANMySQLSlowlogAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength:          p.MaxQueryLength,
		QueryExamplesDisabled:   p.DisableQueryExamples,
		CommentsParsingDisabled: p.DisableCommentsParsing,
		MaxQueryLogSize:         p.MaxSlowlogFileSize,
	}

	// Set MySQLOptions
	params.MySQLOptions = &models.ChangeMySQLOptions{
		TLSCa:   p.TlsCa,
		TLSCert: p.TlsCert,
		TLSKey:  p.TlsKey,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANMySQLSlowlogAgentType, params)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMySQLSlowlogAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, qanAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanMysqlSlowlogAgent{
			QanMysqlSlowlogAgent: qanAgent,
		},
	}
	return res, nil
}

// AddPostgresExporter inserts postgres_exporter Agent with given parameters.
func (as *AgentsService) AddPostgresExporter(ctx context.Context, p *inventoryv1.AddPostgresExporterParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddPostgresExporterParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		AgentPassword: p.AgentPassword,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		ExporterOptions: models.ExporterOptions{
			PushMetrics:        p.PushMetrics,
			DisabledCollectors: p.DisableCollectors,
			ExposeExporter:     p.ExposeExporter,
			ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
		},
		PostgreSQLOptions:   models.PostgreSQLOptionsFromRequest(p),
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_ERROR),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.PostgresExporterType, params, true)
	if err != nil {
		return nil, err
	}

	postgresExporter, ok := agent.(*inventoryv1.PostgresExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_PostgresExporter{
			PostgresExporter: postgresExporter,
		},
	}

	return res, nil
}

// ChangePostgresExporter updates postgres_exporter Agent with given parameters.
func (as *AgentsService) ChangePostgresExporter(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangePostgresExporterParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		AgentPassword:       p.AgentPassword,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set PostgreSQLOptions
	params.PostgreSQLOptions = &models.ChangePostgreSQLOptions{
		MaxExporterConnections: p.MaxExporterConnections,
		AutoDiscoveryLimit:     p.AutoDiscoveryLimit,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
		ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.PostgresExporterType, params)
	if err != nil {
		return nil, err
	}

	postgresExporter, ok := agent.(*inventoryv1.PostgresExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, postgresExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_PostgresExporter{
			PostgresExporter: postgresExporter,
		},
	}
	return res, nil
}

// AddValkeyExporter adds a valkey exporter with the given parameters.
func (as *AgentsService) AddValkeyExporter(ctx context.Context, p *inventoryv1.AddValkeyExporterParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddValkeyExporterParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		AgentPassword: p.AgentPassword,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		LogLevel:      services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_ERROR),
		ExporterOptions: models.ExporterOptions{
			PushMetrics:       p.PushMetrics,
			ExposeExporter:    p.ExposeExporter,
			ConnectionTimeout: duration.OptionalFromProto(p.ConnectionTimeout),
		},
		ValkeyOptions:       models.ValkeyOptionsFromRequest(p),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.ValkeyExporterType, params, true)
	if err != nil {
		return nil, err
	}

	valkeyExporter, ok := agent.(*inventoryv1.ValkeyExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_ValkeyExporter{
			ValkeyExporter: valkeyExporter,
		},
	}

	return res, nil
}

// ChangeValkeyExporter updates valkey_exporter Agent with given parameters.
func (as *AgentsService) ChangeValkeyExporter(ctx context.Context, agentID string, p *inventoryv1.ChangeValkeyExporterParams) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		AgentPassword:       p.AgentPassword,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set ValkeyOptions
	params.ValkeyOptions = &models.ChangeValkeyOptions{
		SSLCa:   p.TlsCa,
		SSLCert: p.TlsCert,
		SSLKey:  p.TlsKey,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
		ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.ValkeyExporterType, params)
	if err != nil {
		return nil, err
	}

	valkeyExporter, ok := agent.(*inventoryv1.ValkeyExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, valkeyExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_ValkeyExporter{
			ValkeyExporter: valkeyExporter,
		},
	}
	return res, nil
}

// AddQANMongoDBProfilerAgent adds MongoDB Profiler QAN Agent.
func (as *AgentsService) AddQANMongoDBProfilerAgent(ctx context.Context, p *inventoryv1.AddQANMongoDBProfilerAgentParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength: p.MaxQueryLength,
			// TODO QueryExamplesDisabled https://jira.percona.com/browse/PMM-4650 - done, but not included in params.
		},
		MongoDBOptions:      models.MongoDBOptionsFromRequest(p),
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANMongoDBProfilerAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMongoDBProfilerAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanMongodbProfilerAgent{
			QanMongodbProfilerAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANMongoDBProfilerAgent updates MongoDB Profiler QAN Agent with given parameters.
//
//nolint:dupl
func (as *AgentsService) ChangeQANMongoDBProfilerAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeQANMongoDBProfilerAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength: p.MaxQueryLength,
	}

	// Set MongoDBOptions
	params.MongoDBOptions = &models.ChangeMongoDBOptions{
		TLSCertificateKey:             p.TlsCertificateKey,
		TLSCertificateKeyFilePassword: p.TlsCertificateKeyFilePassword,
		TLSCa:                         p.TlsCa,
		AuthenticationMechanism:       p.AuthenticationMechanism,
		AuthenticationDatabase:        p.AuthenticationDatabase,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANMongoDBProfilerAgentType, params)
	if err != nil {
		return nil, err
	}

	mongodbProfilerAgent, ok := agent.(*inventoryv1.QANMongoDBProfilerAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, mongodbProfilerAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanMongodbProfilerAgent{
			QanMongodbProfilerAgent: mongodbProfilerAgent,
		},
	}
	return res, nil
}

// AddQANMongoDBMongologAgent adds MongoDB Mongolog QAN Agent.
func (as *AgentsService) AddQANMongoDBMongologAgent(ctx context.Context, p *inventoryv1.AddQANMongoDBMongologAgentParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength: p.MaxQueryLength,
			// TODO QueryExamplesDisabled https://jira.percona.com/browse/PMM-4650 - done, but not included in params.
		},
		MongoDBOptions:      models.MongoDBOptionsFromRequest(p),
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANMongoDBMongologAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANMongoDBMongologAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanMongodbMongologAgent{
			QanMongodbMongologAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANMongoDBMongologAgent updates MongoDB Mongolog QAN Agent with given parameters.
//
//nolint:dupl
func (as *AgentsService) ChangeQANMongoDBMongologAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeQANMongoDBMongologAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength: p.MaxQueryLength,
	}

	// Set MongoDBOptions
	params.MongoDBOptions = &models.ChangeMongoDBOptions{
		TLSCertificateKey:             p.TlsCertificateKey,
		TLSCertificateKeyFilePassword: p.TlsCertificateKeyFilePassword,
		TLSCa:                         p.TlsCa,
		AuthenticationMechanism:       p.AuthenticationMechanism,
		AuthenticationDatabase:        p.AuthenticationDatabase,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANMongoDBMongologAgentType, params)
	if err != nil {
		return nil, err
	}

	mongodbMongologAgent, ok := agent.(*inventoryv1.QANMongoDBMongologAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, mongodbMongologAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanMongodbMongologAgent{
			QanMongodbMongologAgent: mongodbMongologAgent,
		},
	}
	return res, nil
}

// AddProxySQLExporter inserts proxysql_exporter Agent with given parameters.
func (as *AgentsService) AddProxySQLExporter(ctx context.Context, p *inventoryv1.AddProxySQLExporterParams) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddProxySQLExporterParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		AgentPassword: p.AgentPassword,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		ExporterOptions: models.ExporterOptions{
			PushMetrics:        p.PushMetrics,
			DisabledCollectors: p.DisableCollectors,
			ExposeExporter:     p.ExposeExporter,
			ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
		},
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.ProxySQLExporterType, params, true)
	if err != nil {
		return nil, err
	}

	proxysqlExporter, ok := agent.(*inventoryv1.ProxySQLExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_ProxysqlExporter{
			ProxysqlExporter: proxysqlExporter,
		},
	}

	return res, nil
}

// ChangeProxySQLExporter updates proxysql_exporter Agent with given parameters.
func (as *AgentsService) ChangeProxySQLExporter(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeProxySQLExporterParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		AgentPassword:       p.AgentPassword,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		DisabledCollectors: p.DisableCollectors,
		ExposeExporter:     p.ExposeExporter,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
		ConnectionTimeout:  duration.OptionalFromProto(p.ConnectionTimeout),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.ProxySQLExporterType, params)
	if err != nil {
		return nil, err
	}

	proxysqlExporter, ok := agent.(*inventoryv1.ProxySQLExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, proxysqlExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_ProxysqlExporter{
			ProxysqlExporter: proxysqlExporter,
		},
	}
	return res, nil
}

// AddQANPostgreSQLPgStatementsAgent adds PostgreSQL Pg stat statements QAN Agent.
func (as *AgentsService) AddQANPostgreSQLPgStatementsAgent(
	ctx context.Context,
	p *inventoryv1.AddQANPostgreSQLPgStatementsAgentParams,
) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddQANPostgreSQLPgStatementsAgentParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength:          p.MaxQueryLength,
			CommentsParsingDisabled: p.DisableCommentsParsing,
		},
		PostgreSQLOptions:   models.PostgreSQLOptionsFromRequest(p),
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANPostgreSQLPgStatementsAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANPostgreSQLPgStatementsAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanPostgresqlPgstatementsAgent{
			QanPostgresqlPgstatementsAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANPostgreSQLPgStatementsAgent updates PostgreSQL Pg stat statements QAN Agent with given parameters.
func (as *AgentsService) ChangeQANPostgreSQLPgStatementsAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeQANPostgreSQLPgStatementsAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength:          p.MaxQueryLength,
		CommentsParsingDisabled: p.DisableCommentsParsing,
	}

	// Set PostgreSQLOptions
	params.PostgreSQLOptions = &models.ChangePostgreSQLOptions{
		SSLCa:   p.TlsCa,
		SSLCert: p.TlsCert,
		SSLKey:  p.TlsKey,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANPostgreSQLPgStatementsAgentType, params)
	if err != nil {
		return nil, err
	}

	pgStatementsAgent, ok := agent.(*inventoryv1.QANPostgreSQLPgStatementsAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, pgStatementsAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanPostgresqlPgstatementsAgent{
			QanPostgresqlPgstatementsAgent: pgStatementsAgent,
		},
	}
	return res, nil
}

// AddQANPostgreSQLPgStatMonitorAgent adds PostgreSQL Pg stat monitor QAN Agent.
func (as *AgentsService) AddQANPostgreSQLPgStatMonitorAgent(
	ctx context.Context,
	p *inventoryv1.AddQANPostgreSQLPgStatMonitorAgentParams,
) (*inventoryv1.AddAgentResponse, error) {
	err := services.RequireUsername("AddQANPostgreSQLPgStatMonitorAgentParams", p.Username, p.VaultPath)
	if err != nil {
		return nil, err
	}

	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		QANOptions: models.QANOptions{
			MaxQueryLength:          p.MaxQueryLength,
			QueryExamplesDisabled:   p.DisableQueryExamples,
			CommentsParsingDisabled: p.DisableCommentsParsing,
		},
		PostgreSQLOptions:   models.PostgreSQLOptionsFromRequest(p),
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	agent, err := as.executeAgentAdd(ctx, models.QANPostgreSQLPgStatMonitorAgentType, params, false)
	if err != nil {
		return nil, err
	}

	qanAgent, ok := agent.(*inventoryv1.QANPostgreSQLPgStatMonitorAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_QanPostgresqlPgstatmonitorAgent{
			QanPostgresqlPgstatmonitorAgent: qanAgent,
		},
	}

	return res, nil
}

// ChangeQANPostgreSQLPgStatMonitorAgent updates PostgreSQL Pg stat monitor QAN Agent with given parameters.
func (as *AgentsService) ChangeQANPostgreSQLPgStatMonitorAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeQANPostgreSQLPgStatMonitorAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		Password:            p.Password,
		VaultPath:           p.VaultPath,
		TLS:                 p.Tls,
		TLSSkipVerify:       p.TlsSkipVerify,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		LogLevel:            convertLogLevel(p.LogLevel),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set QANOptions
	params.QANOptions = &models.ChangeQANOptions{
		MaxQueryLength:          p.MaxQueryLength,
		QueryExamplesDisabled:   p.DisableQueryExamples,
		CommentsParsingDisabled: p.DisableCommentsParsing,
	}

	// Set PostgreSQLOptions
	params.PostgreSQLOptions = &models.ChangePostgreSQLOptions{
		SSLCa:   p.TlsCa,
		SSLCert: p.TlsCert,
		SSLKey:  p.TlsKey,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.QANPostgreSQLPgStatMonitorAgentType, params)
	if err != nil {
		return nil, err
	}

	pgStatMonitorAgent, ok := agent.(*inventoryv1.QANPostgreSQLPgStatMonitorAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, pgStatMonitorAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_QanPostgresqlPgstatmonitorAgent{
			QanPostgresqlPgstatmonitorAgent: pgStatMonitorAgent,
		},
	}
	return res, nil
}

// AddRDSExporter inserts rds_exporter Agent with given parameters.
func (as *AgentsService) AddRDSExporter(ctx context.Context, p *inventoryv1.AddRDSExporterParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:   p.PmmAgentId,
		NodeID:       p.NodeId,
		CustomLabels: p.CustomLabels,
		ExporterOptions: models.ExporterOptions{
			PushMetrics: p.PushMetrics,
		},
		AWSOptions: models.AWSOptions{
			AWSAccessKey:               p.AwsAccessKey,
			AWSSecretKey:               p.AwsSecretKey,
			AWSRoleARN:                 p.AwsRoleArn,
			RDSBasicMetricsDisabled:    p.DisableBasicMetrics,
			RDSEnhancedMetricsDisabled: p.DisableEnhancedMetrics,
		},
		LogLevel: services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		// Always skip the connection check for RDS (it uses a NodeID, not a ServiceID).
		// TODO check connection to AWS: https://jira.percona.com/browse/PMM-5024
		SkipConnectionCheck: true,
	}

	agent, err := as.executeAgentAdd(ctx, models.RDSExporterType, params, false)
	if err != nil {
		return nil, err
	}

	rdsExporter, ok := agent.(*inventoryv1.RDSExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_RdsExporter{
			RdsExporter: rdsExporter,
		},
	}

	return res, nil
}

// ChangeRDSExporter updates rds_exporter Agent with given parameters.
func (as *AgentsService) ChangeRDSExporter(ctx context.Context, agentID string, p *inventoryv1.ChangeRDSExporterParams) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:      p.Enable,
		CustomLabels: convertCustomLabels(p.CustomLabels),
		LogLevel:     convertLogLevel(p.LogLevel),
		// Always skip the connection check for RDS
		SkipConnectionCheck: true,
	}

	// Set AWSOptions
	params.AWSOptions = &models.ChangeAWSOptions{
		AWSAccessKey:               p.AwsAccessKey,
		AWSSecretKey:               p.AwsSecretKey,
		AWSRoleARN:                 p.AwsRoleArn,
		RDSBasicMetricsDisabled:    p.DisableBasicMetrics,
		RDSEnhancedMetricsDisabled: p.DisableEnhancedMetrics,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.RDSExporterType, params)
	if err != nil {
		return nil, err
	}

	rdsExporter, ok := agent.(*inventoryv1.RDSExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}

	// If the change left the exporter with neither a role ARN nor an access key, it now uses the
	// pmm-agent host's ambient AWS credentials. Warn so this identity change is not silent.
	if p.AwsRoleArn != nil && *p.AwsRoleArn == "" && rdsExporter.AwsRoleArn == "" && rdsExporter.AwsAccessKey == "" {
		logger.Get(ctx).Warnf("rds_exporter %s has no role ARN or access key after this change; "+
			"it will use the pmm-agent host's ambient AWS credentials.", agentID)
	}

	as.state.RequestStateUpdate(ctx, rdsExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_RdsExporter{
			RdsExporter: rdsExporter,
		},
	}
	return res, nil
}

// AddExternalExporter inserts external-exporter Agent with given parameters.
func (as *AgentsService) AddExternalExporter(ctx context.Context, p *inventoryv1.AddExternalExporterParams) (*inventoryv1.AddAgentResponse, error) {
	var (
		agent      *inventoryv1.ExternalExporter
		PMMAgentID *string
	)
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		params := &models.CreateExternalExporterParams{
			RunsOnNodeID:  p.RunsOnNodeId,
			ServiceID:     p.ServiceId,
			Username:      p.Username,
			Password:      p.Password,
			Scheme:        p.Scheme,
			MetricsPath:   p.MetricsPath,
			ListenPort:    p.ListenPort,
			CustomLabels:  p.CustomLabels,
			PushMetrics:   p.PushMetrics,
			TLSSkipVerify: p.TlsSkipVerify,
		}
		row, err := models.CreateExternalExporter(tx.Querier, params)
		if err != nil {
			return err
		}

		aa, err := services.ToAPIAgent(tx.Querier, row)
		if err != nil {
			return err
		}
		externalExporter, ok := aa.(*inventoryv1.ExternalExporter)
		if !ok {
			return unexpectedAgentTypeError(aa)
		}
		agent = externalExporter
		PMMAgentID = row.PMMAgentID
		return nil
	})
	if e != nil {
		return nil, e
	}

	if PMMAgentID != nil {
		as.state.RequestStateUpdate(ctx, *PMMAgentID)
	} else {
		// It's required to regenerate victoriametrics config file.
		as.vmdb.RequestConfigurationUpdate()
	}

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_ExternalExporter{
			ExternalExporter: agent,
		},
	}

	return res, nil
}

// ChangeExternalExporter updates external-exporter Agent with given parameters.
func (as *AgentsService) ChangeExternalExporter(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeExternalExporterParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:             p.Enable,
		Username:            p.Username,
		ListenPort:          p.ListenPort,
		CustomLabels:        convertCustomLabels(p.CustomLabels),
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsScheme:      p.Scheme,
		MetricsPath:        p.MetricsPath,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.ExternalExporterType, params)
	if err != nil {
		return nil, err
	}

	// It's required to regenerate victoriametrics config file.
	as.vmdb.RequestConfigurationUpdate()

	externalExporter, ok := agent.(*inventoryv1.ExternalExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, externalExporter.RunsOnNodeId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_ExternalExporter{
			ExternalExporter: externalExporter,
		},
	}
	return res, nil
}

// AddAzureDatabaseExporter inserts azure_exporter Agent with given parameters.
func (as *AgentsService) AddAzureDatabaseExporter(ctx context.Context, p *inventoryv1.AddAzureDatabaseExporterParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:   p.PmmAgentId,
		NodeID:       p.NodeId,
		CustomLabels: p.CustomLabels,
		ExporterOptions: models.ExporterOptions{
			PushMetrics: p.PushMetrics,
		},
		AzureOptions: models.AzureOptionsFromRequest(p),
		LogLevel:     services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		// Always skip the connection check for Azure
		SkipConnectionCheck: true,
	}

	agent, err := as.executeAgentAdd(ctx, models.AzureDatabaseExporterType, params, false)
	if err != nil {
		return nil, err
	}

	azureDatabaseExporter, ok := agent.(*inventoryv1.AzureDatabaseExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_AzureDatabaseExporter{
			AzureDatabaseExporter: azureDatabaseExporter,
		},
	}

	return res, nil
}

// ChangeAzureDatabaseExporter updates azure_exporter Agent with given parameters.
func (as *AgentsService) ChangeAzureDatabaseExporter(
	ctx context.Context,
	agentID string,
	p *inventoryv1.ChangeAzureDatabaseExporterParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	params := &models.ChangeAgentParams{
		Enabled:      p.Enable,
		CustomLabels: convertCustomLabels(p.CustomLabels),
		LogLevel:     convertLogLevel(p.LogLevel),
		// Always skip the connection check for Azure
		SkipConnectionCheck: true,
	}

	// Set AzureOptions
	params.AzureOptions = &models.ChangeAzureOptions{
		SubscriptionID: p.AzureSubscriptionId,
		ClientID:       p.AzureClientId,
		ClientSecret:   p.AzureClientSecret,
		TenantID:       p.AzureTenantId,
		ResourceGroup:  p.AzureResourceGroup,
	}

	// Set ExporterOptions
	params.ExporterOptions = &models.ChangeExporterOptions{
		PushMetrics:        p.EnablePushMetrics,
		MetricsResolutions: convertMetricsResolutions(p.MetricsResolutions),
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.AzureDatabaseExporterType, params)
	if err != nil {
		return nil, err
	}

	azureDatabaseExporter, ok := agent.(*inventoryv1.AzureDatabaseExporter)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, azureDatabaseExporter.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_AzureDatabaseExporter{
			AzureDatabaseExporter: azureDatabaseExporter,
		},
	}
	return res, nil
}

// ChangeNomadAgent updates Nomad Agent with given parameters.
func (as *AgentsService) ChangeNomadAgent(ctx context.Context, agentID string, params *inventoryv1.ChangeNomadAgentParams) (*inventoryv1.ChangeAgentResponse, error) {
	// Convert protobuf parameters to model parameters
	changeParams := &models.ChangeAgentParams{
		Enabled: params.Enable,
		// Always skip the connection check for Nomad
		SkipConnectionCheck: true,
	}

	agent, err := as.executeAgentChange(ctx, agentID, models.NomadAgentType, changeParams)
	if err != nil {
		return nil, err
	}

	nomadAgent, ok := agent.(*inventoryv1.NomadAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, nomadAgent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_NomadAgent{
			NomadAgent: nomadAgent,
		},
	}
	return res, nil
}

// AddRTAMongoDBAgent adds MongoDB Real-Time Analytics Agent.
func (as *AgentsService) AddRTAMongoDBAgent(ctx context.Context, p *inventoryv1.AddRTAMongoDBAgentParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		MongoDBOptions: models.MongoDBOptions{
			TLSCertificateKey:             p.GetTlsCertificateKey(),
			TLSCertificateKeyFilePassword: p.GetTlsCertificateKeyFilePassword(),
			TLSCa:                         p.GetTlsCa(),
			AuthenticationMechanism:       p.GetAuthenticationMechanism(),
		},
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	// Set RTA options if provided
	if p.RtaOptions != nil {
		params.RTAOptions = *models.RTAOptionsFromRequest(p.RtaOptions)
	}

	err := as.checkRTASupported(ctx, p.PmmAgentId, p.ServiceId, models.MongoDBServiceType)
	if err != nil {
		return nil, err
	}

	agent, err := as.executeAgentAdd(ctx, models.RTAMongoDBAgentType, params, true)
	if err != nil {
		return nil, err
	}

	rtaMongoDBAgent, ok := agent.(*inventoryv1.RTAMongoDBAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_RtaMongodbAgent{
			RtaMongodbAgent: rtaMongoDBAgent,
		},
	}

	return res, nil
}

// checkRTASupported refuses an RTA agent whose pmm-agent version has no collector for the service
// type; a pmm-agent that has not reported its version yet is accepted.
func (as *AgentsService) checkRTASupported(ctx context.Context, pmmAgentID, serviceID string, serviceType models.ServiceType) error {
	pmmAgent, err := models.FindAgentByID(as.db.WithContext(ctx), pmmAgentID)
	if err != nil {
		return err
	}

	pmmAgentVersion := pointer.GetString(pmmAgent.Version)
	if pmmAgentVersion == "" || models.IsRTASupported(pmmAgentVersion, serviceType) {
		return nil
	}

	service, err := models.FindServiceByID(as.db.WithContext(ctx), serviceID)
	if err != nil {
		return err
	}

	return models.RTANotSupportedError(service.ServiceName, serviceID, pmmAgentVersion, serviceType)
}

// ChangeRTAMongoDBAgent updates MongoDB Real-Time Analytics Agent with given parameters.
func (as *AgentsService) ChangeRTAMongoDBAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeRTAMongoDBAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	changeParams := &models.ChangeAgentParams{
		Enabled:       p.Enable,
		Username:      p.Username,
		Password:      p.Password,
		VaultPath:     p.VaultPath,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		LogLevel:      convertLogLevel(p.LogLevel),
		CustomLabels:  convertCustomLabels(p.CustomLabels),
		MongoDBOptions: &models.ChangeMongoDBOptions{
			TLSCertificateKey:             p.TlsCertificateKey,
			TLSCertificateKeyFilePassword: p.TlsCertificateKeyFilePassword,
			TLSCa:                         p.TlsCa,
			AuthenticationMechanism:       p.AuthenticationMechanism,
		},
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	// Set RTA options if provided
	if p.RtaOptions != nil {
		changeParams.RTAOptions = models.RTAOptionsFromRequest(p.RtaOptions)
	}

	ag, err := as.executeAgentChange(ctx, agentID, models.RTAMongoDBAgentType, changeParams)
	if err != nil {
		return nil, err
	}

	agent, ok := ag.(*inventoryv1.RTAMongoDBAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(ag)
	}
	as.state.RequestStateUpdate(ctx, agent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_RtaMongodbAgent{
			RtaMongodbAgent: agent,
		},
	}

	return res, nil
}

// AddRTAMySQLAgent adds MySQL Real-Time Analytics Agent.
func (as *AgentsService) AddRTAMySQLAgent(ctx context.Context, p *inventoryv1.AddRTAMySQLAgentParams) (*inventoryv1.AddAgentResponse, error) {
	params := &models.CreateAgentParams{
		PMMAgentID:    p.PmmAgentId,
		ServiceID:     p.ServiceId,
		Username:      p.Username,
		Password:      p.Password,
		CustomLabels:  p.CustomLabels,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		MySQLOptions: models.MySQLOptions{
			TLSCa:   p.GetTlsCa(),
			TLSCert: p.GetTlsCert(),
			TLSKey:  p.GetTlsKey(),
		},
		LogLevel:            services.SpecifyLogLevel(p.LogLevel, inventoryv1.LogLevel_LOG_LEVEL_FATAL),
		SkipConnectionCheck: p.SkipConnectionCheck,
	}

	if p.RtaOptions != nil {
		params.RTAOptions = *models.RTAOptionsFromRequest(p.RtaOptions)
	}

	err := as.checkRTASupported(ctx, p.PmmAgentId, p.ServiceId, models.MySQLServiceType)
	if err != nil {
		return nil, err
	}

	agent, err := as.executeAgentAdd(ctx, models.RTAMySQLAgentType, params, true)
	if err != nil {
		return nil, err
	}

	rtaMySQLAgent, ok := agent.(*inventoryv1.RTAMySQLAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(agent)
	}
	as.state.RequestStateUpdate(ctx, p.PmmAgentId)

	res := &inventoryv1.AddAgentResponse{
		Agent: &inventoryv1.AddAgentResponse_RtaMysqlAgent{
			RtaMysqlAgent: rtaMySQLAgent,
		},
	}

	return res, nil
}

// ChangeRTAMySQLAgent updates MySQL Real-Time Analytics Agent with given parameters.
func (as *AgentsService) ChangeRTAMySQLAgent(
	ctx context.Context, agentID string,
	p *inventoryv1.ChangeRTAMySQLAgentParams,
) (*inventoryv1.ChangeAgentResponse, error) {
	changeParams := &models.ChangeAgentParams{
		Enabled:       p.Enable,
		Username:      p.Username,
		Password:      p.Password,
		TLS:           p.Tls,
		TLSSkipVerify: p.TlsSkipVerify,
		LogLevel:      convertLogLevel(p.LogLevel),
		CustomLabels:  convertCustomLabels(p.CustomLabels),
		MySQLOptions: &models.ChangeMySQLOptions{
			TLSCa:   p.TlsCa,
			TLSCert: p.TlsCert,
			TLSKey:  p.TlsKey,
		},
		SkipConnectionCheck: p.GetSkipConnectionCheck(),
	}

	if p.RtaOptions != nil {
		changeParams.RTAOptions = models.RTAOptionsFromRequest(p.RtaOptions)
	}

	ag, err := as.executeAgentChange(ctx, agentID, models.RTAMySQLAgentType, changeParams)
	if err != nil {
		return nil, err
	}

	agent, ok := ag.(*inventoryv1.RTAMySQLAgent)
	if !ok {
		return nil, unexpectedAgentTypeError(ag)
	}
	as.state.RequestStateUpdate(ctx, agent.PmmAgentId)

	res := &inventoryv1.ChangeAgentResponse{
		Agent: &inventoryv1.ChangeAgentResponse_RtaMysqlAgent{
			RtaMysqlAgent: agent,
		},
	}

	return res, nil
}

// Remove removes Agent, and sends state update to pmm-agent, or kicks it.
func (as *AgentsService) Remove(ctx context.Context, id string, force bool) error {
	var removedAgent *models.Agent
	e := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		agent, err := models.FindAgentByID(tx.Querier, id)
		if err != nil {
			return err
		}
		err = services.CheckPMMAgentRemovable(tx.Querier, as.r, agent, as.protectedNodePrefixes)
		if err != nil {
			return err
		}

		mode := models.RemoveRestrict
		if force {
			mode = models.RemoveCascade
		}
		removedAgent, err = models.RemoveAgent(tx.Querier, id, mode)
		return err
	})
	if e != nil {
		return e
	}

	if pmmAgentID := pointer.GetString(removedAgent.PMMAgentID); pmmAgentID != "" {
		as.state.RequestStateUpdate(ctx, pmmAgentID)
	} else {
		// It's required to regenerate victoriametrics config file for the agents which aren't run by pmm-agent.
		as.vmdb.RequestConfigurationUpdate()
	}

	if removedAgent.AgentType == models.PMMAgentType {
		logger.Get(ctx).Infof("pmm-agent with ID %s will be kicked because it was removed.", id)
		as.r.Kick(ctx, id)
	}

	return nil
}

// unexpectedAgentTypeError returns error for when a type assertion on the agent fails.
func unexpectedAgentTypeError(agent inventoryv1.Agent) error {
	return status.Errorf(codes.Internal, "unexpected agent type %T", agent)
}

// checkInternalPgQANEnvOverride rejects a request that would flip the enabled state of the QAN agent
// of PMM's internal PostgreSQL server away from the state pinned by the PMM_ENABLE_INTERNAL_PG_QAN
// environment variable.
//
// The agent argument is the stored row, before the requested change is applied.
//
// The guard deliberately stays in the service layer rather than moving into
// models.ApplyAgentChange: Server.handleInternalQANToggle is the legitimate actor for this exact
// state and calls ApplyAgentChange directly, so a guard down there would make the settings API trip
// over its own pin.
func checkInternalPgQANEnvOverride(q *reform.Querier, agent *models.Agent, enable *bool) error {
	// Only a request that actually flips the enabled state can contradict the variable.
	if enable == nil || *enable == !agent.Disabled {
		return nil
	}

	// Read before IsInternalPgQANAgent, which costs a query: with the variable unset -- the default
	// -- nothing is pinned and there is nothing to check.
	enabledByEnv, lookupErr := env.LookupBool(env.EnableInternalPgQAN)
	if enabledByEnv == nil && lookupErr == nil {
		return nil
	}

	internal, err := models.IsInternalPgQANAgent(q, agent)
	if err != nil || !internal {
		return err
	}

	if lookupErr != nil {
		// pmm-managed-init rejects an unparsable value before PMM Server starts, so reaching here
		// means that validation was bypassed. The intent to pin is clear even though the value is
		// not, so refuse rather than silently unpin.
		return status.Errorf(codes.FailedPrecondition, "QAN for PMM's internal PostgreSQL server is configured via an environment variable: %s.", lookupErr)
	}
	if *enable == *enabledByEnv {
		return nil
	}

	return status.Errorf(
		codes.FailedPrecondition,
		"QAN for PMM's internal PostgreSQL server is set to %t via an environment variable.",
		*enabledByEnv,
	)
}

// Helper function to convert custom labels from protobuf to model format.
func convertCustomLabels(customLabels *common.StringMap) *map[string]string {
	if customLabels != nil {
		return &customLabels.Values
	}

	return nil
}

// Helper function to convert environment variable names from protobuf to model format.
func convertEnvironmentVariableNames(envVarNames *common.StringArray) *[]string {
	if envVarNames != nil {
		return &envVarNames.Values
	}

	return nil
}

// Helper function to convert log level from protobuf to model format.
func convertLogLevel(logLevel *inventoryv1.LogLevel) *string {
	if logLevel != nil {
		// Convert from "LOG_LEVEL_DEBUG" to "debug"
		fullName := logLevel.String()
		if after, ok := strings.CutPrefix(fullName, "LOG_LEVEL_"); ok {
			return new(strings.ToLower(after))
		}

		return &fullName
	}

	return nil
}

// Helper function to convert metrics resolutions from protobuf to model format.
func convertMetricsResolutions(mrs *common.MetricsResolutions) *models.ChangeMetricsResolutionsParams {
	if mrs == nil {
		return nil
	}

	result := &models.ChangeMetricsResolutionsParams{}
	if hr := mrs.GetHr(); hr != nil {
		result.HR = new(hr.AsDuration())
	}

	if mr := mrs.GetMr(); mr != nil {
		result.MR = new(mr.AsDuration())
	}
	if lr := mrs.GetLr(); lr != nil {
		result.LR = new(lr.AsDuration())
	}

	return result
}

// Helper function to execute agent change and build response.
//
// The expectedType argument is the agent type that the calling Change*Agent method knows how to
// convert. The inventory API picks that method from the request payload and not from the type of the
// agent being changed, so a request can name an agent of any type. Checking the type here, inside
// the transaction, turns that into a rejected request; without it the change is committed and only
// then fails the type assertion in the caller, leaving the agent modified, pmm-agent not notified
// and the client with an internal error.
//
// The expectedType argument restates what the caller's own type assertion on the result already says, and the
// compiler cannot tie the two together: keep them in sync, or a valid request becomes InvalidArgument.
func (as *AgentsService) executeAgentChange(ctx context.Context, agentID string, expectedType models.AgentType, params *models.ChangeAgentParams) (inventoryv1.Agent, error) { //nolint:ireturn,lll
	return as.executeAgentChangeChecked(ctx, agentID, expectedType, params, nil)
}

// lockForCredentialsChange takes the locks that a change of the agent's credentials needs before its row: a credentials
// change can reach the RTA agents of its Service, so their lock comes first, then the Service row, in the order that
// starting a session, and updating and removing the Service take them.
func lockForCredentialsChange(q *reform.Querier, agentID string, params *models.ChangeAgentParams) error {
	if params.Username == nil && params.Password == nil {
		return nil
	}

	agent, err := models.FindAgentByID(q, agentID)
	if err != nil {
		return err
	}

	if agent.ServiceID == nil {
		return nil
	}

	err = models.LockRTASessions(q, *agent.ServiceID)
	if err != nil {
		return err
	}

	_, err = models.FindServiceByIDForUpdate(q, *agent.ServiceID)
	return err
}

// changeRTACredentials gives the new username and password of the agent to the RTA agents of its service that use its
// old ones, which starting a session copied; an RTA agent added with credentials of its own keeps them.
func changeRTACredentials(q *reform.Querier, agent *models.Agent, oldUsername, oldPassword string, params *models.ChangeAgentParams) error {
	// An external exporter's credentials are for its HTTP endpoint, not for the database.
	if (params.Username == nil && params.Password == nil) || agent.ServiceID == nil ||
		agent.AgentType == models.ExternalExporterType || slices.Contains(models.GetRTAAgentTypes(), agent.AgentType) {
		return nil
	}

	agents, err := models.FindAgents(q, models.AgentFilters{ServiceID: *agent.ServiceID})
	if err != nil {
		return err
	}

	for _, rtaAgent := range agents {
		if !slices.Contains(models.GetRTAAgentTypes(), rtaAgent.AgentType) ||
			rtaAgent.Username.Reveal() != oldUsername || rtaAgent.Password.Reveal() != oldPassword {
			continue
		}

		_, err = models.ApplyAgentChange(q, rtaAgent, &models.ChangeAgentParams{Username: params.Username, Password: params.Password})
		if err != nil {
			return fmt.Errorf("failed to change the credentials of Real-Time Analytics agent %s: %w", rtaAgent.AgentID, err)
		}
	}

	return nil
}

// executeAgentChangeChecked behaves like executeAgentChange, but if check is non-nil, it is called
// with the agent's current row, locked (SELECT ... FOR UPDATE) for the rest of the transaction,
// before the change is applied. Use this when a check's outcome depends on the row's current state
// and must not be decided from a read taken outside this transaction: a concurrent change could
// otherwise commit in between that read and this write, making the decision stale by the time it
// takes effect.
func (as *AgentsService) executeAgentChangeChecked( //nolint:ireturn
	ctx context.Context,
	agentID string,
	expectedType models.AgentType,
	params *models.ChangeAgentParams,
	check func(current *models.Agent) error,
) (inventoryv1.Agent, error) {
	var agent inventoryv1.Agent

	err := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := lockForCredentialsChange(tx.Querier, agentID, params)
		if err != nil {
			return err
		}

		findAgent := models.FindAgentByID
		if check != nil {
			findAgent = models.FindAgentByIDForUpdate
		}

		// Returning an error rolls the transaction back, so a rejected request leaves the agent untouched.
		currentAgent, err := findAgent(tx.Querier, agentID)
		if err != nil {
			return err
		}

		if currentAgent.AgentType != expectedType {
			return status.Errorf(codes.InvalidArgument, "Agent with ID %s has type %s, expected %s.", agentID, currentAgent.AgentType, expectedType)
		}

		err = checkInternalPgQANEnvOverride(tx.Querier, currentAgent, params.Enabled)
		if err != nil {
			return err
		}

		if check != nil {
			err = check(currentAgent)
			if err != nil {
				return err
			}
		}

		oldUsername, oldPassword := currentAgent.Username.Reveal(), currentAgent.Password.Reveal()

		changeParams, vaultSecrets := vaultChange(currentAgent, params)
		// The querier carries ctx, and ApplyAgentChange reads Vault with it.
		updatedAgent, err := models.ApplyAgentChange(tx.Querier, currentAgent, changeParams) //nolint:contextcheck
		if err != nil {
			return err
		}

		// Checked with the new secrets before they are stored, so the check below would only repeat it.
		stored, err := services.StoreCredentialsInVault(ctx, tx.Querier, as.r, as.cc, updatedAgent,
			vaultSecrets, params.SkipConnectionCheck)
		if err != nil {
			return err
		}

		// The secrets that went to Vault are off changeParams, and agents that share the Vault path read them there.
		err = changeRTACredentials(tx.Querier, updatedAgent, oldUsername, oldPassword, changeParams) //nolint:contextcheck
		if err != nil {
			return err
		}

		if !stored && !params.SkipConnectionCheck && params.AffectsConnection() && updatedAgent.ServiceID != nil {
			service, err := models.FindServiceByID(tx.Querier, pointer.GetString(updatedAgent.ServiceID))
			if err != nil {
				return err
			}

			err = as.cc.CheckConnectionToService(ctx, tx.Querier, service, updatedAgent)
			if err != nil {
				return err
			}
		}

		agent, err = toInventoryAgent(tx.Querier, updatedAgent, as.r)

		return err
	})

	return agent, err
}

// vaultChange takes the secrets that go to Vault off a change of an Agent that reads its credentials from
// Vault, or is moved to Vault by the change, and returns them by key: a username, password or TLS option
// given for it replaces the one in its Vault secret, unless the change takes it off Vault with an empty
// Vault path. The username is kept in PMM Server too, as the fallback for a secret that has none, and the
// TLS options are left with references to the keys of the secret.
func vaultChange(current *models.Agent, params *models.ChangeAgentParams) (*models.ChangeAgentParams, map[string]string) {
	path := pointer.GetString(current.VaultPath)
	if params.VaultPath != nil {
		path = *params.VaultPath
	}
	if path == "" {
		return params, nil
	}

	changed := *params
	secrets := make(map[string]string)
	if username := pointer.GetString(params.Username); username != "" {
		secrets[models.VaultUsernameKey] = username
	}
	// A reference to another secret replaces the Vault path rather than goes to it.
	if password := pointer.GetString(params.Password); vault.ToStore(password) {
		secrets[models.VaultPasswordKey] = password
		changed.Password = nil
	}
	changed.TakeVaultTLSSecrets(path, secrets)

	if len(secrets) == 0 {
		return params, nil
	}
	return &changed, secrets
}

// executeAgentAdd creates an agent and returns the agent.
func (as *AgentsService) executeAgentAdd(ctx context.Context, agentType models.AgentType, params *models.CreateAgentParams, getServiceInfo bool) (inventoryv1.Agent, error) { //nolint:ireturn,lll
	var agent inventoryv1.Agent

	// The secrets given with a Vault path go to Vault, never to PMM Server.
	vaultSecrets := params.TakeVaultSecrets()

	err := as.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		row, err := models.CreateAgent(tx.Querier, agentType, params)
		if err != nil {
			return err
		}

		if vaultSecrets != nil {
			_, err = services.StoreCredentialsInVault(ctx, tx.Querier, as.r, as.cc, row, vaultSecrets, params.SkipConnectionCheck)
			if err != nil {
				return err
			}
		}

		if !params.SkipConnectionCheck && params.ServiceID != "" {
			service, err := models.FindServiceByID(tx.Querier, params.ServiceID)
			if err != nil {
				return err
			}

			err = as.cc.CheckConnectionToService(ctx, tx.Querier, service, row)
			if err != nil {
				return err
			}

			if getServiceInfo {
				err = as.sib.GetInfoFromService(ctx, tx.Querier, service, row)
				if err != nil {
					return err
				}
			}
		}

		agent, err = services.ToAPIAgent(tx.Querier, row)

		return err
	})

	return agent, err
}

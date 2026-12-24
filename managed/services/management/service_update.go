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
	"errors"
	"slices"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/services/management/common"
)

// errDryRun rolls back the transaction of a dry run.
var errDryRun = errors.New("dry run")

// qanAgentTypes lists the QAN Agent types of each Service type.
var qanAgentTypes = map[models.ServiceType][]models.AgentType{
	models.MySQLServiceType:      {models.QANMySQLPerfSchemaAgentType, models.QANMySQLSlowlogAgentType},
	models.MongoDBServiceType:    {models.QANMongoDBProfilerAgentType, models.QANMongoDBMongologAgentType},
	models.PostgreSQLServiceType: {models.QANPostgreSQLPgStatementsAgentType, models.QANPostgreSQLPgStatMonitorAgentType},
}

// UpdateService changes the settings of a Service and its Agents in place, keeping their IDs.
func (s *ManagementService) UpdateService(ctx context.Context, req *managementv1.UpdateServiceRequest) (*managementv1.UpdateServiceResponse, error) {
	c, err := newServiceChange(req)
	if err != nil {
		return nil, err
	}

	current, err := s.findService(s.db.Querier, req.ServiceId)
	if err != nil {
		return nil, err
	}

	res := &managementv1.UpdateServiceResponse{}
	var pmmAgentIDs []string
	var connectionChanged bool

	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		u := &serviceUpdate{s: s, q: tx.Querier, c: c}

		err := u.run(ctx, current.ServiceID)
		if err != nil {
			return err
		}

		res.Before, res.After, res.Warning = u.before, u.after, u.warning
		pmmAgentIDs, connectionChanged = u.pmmAgentIDs, u.connectionChanged

		// Scheduled backups depend on the cluster. A cluster change is refused while a backup or restore runs in
		// the old or the new cluster, and removes the schedules only once every check has passed.
		clusterChange := c.service.Cluster != nil && *c.service.Cluster != u.before.Cluster
		labels := &models.ChangeStandardLabelsParams{ServiceID: current.ServiceID, Cluster: c.service.Cluster}

		if req.DryRun {
			if clusterChange {
				err = s.stm.CheckClusterUnlocked(ctx, s.db, labels)
				if err != nil {
					return err
				}
			}

			return errDryRun
		}

		if clusterChange {
			return s.stm.RemoveScheduledTasks(ctx, s.db, labels)
		}

		return nil
	})
	if errors.Is(err, common.ErrClusterLocked) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil && !errors.Is(err, errDryRun) {
		return nil, err
	}

	if req.DryRun {
		return res, nil
	}

	for _, id := range pmmAgentIDs {
		s.state.RequestStateUpdate(ctx, id)
	}
	s.vmdb.RequestConfigurationUpdate()

	// The software versions are kept for MySQL and MongoDB only, as when the Service is added.
	versioned := current.ServiceType == models.MySQLServiceType || current.ServiceType == models.MongoDBServiceType
	if connectionChanged && versioned {
		s.vc.RequestSoftwareVersionsUpdate()
	}

	return res, nil
}

// findService finds a Service by ID or, if there is no Service with that ID, by name.
func (s *ManagementService) findService(q *reform.Querier, idOrName string) (*models.Service, error) {
	if !LooksLikeID(idOrName) {
		return models.FindServiceByName(q, idOrName)
	}

	service, err := models.FindServiceByID(q, idOrName)
	if status.Code(err) != codes.NotFound {
		return service, err
	}

	// A Service name can end with an ID, too.
	service, nameErr := models.FindServiceByName(q, idOrName)
	if status.Code(nameErr) == codes.NotFound {
		return nil, err
	}

	return service, nameErr
}

// serviceUpdate applies a serviceChange to a Service and its Agents within one transaction.
type serviceUpdate struct {
	s *ManagementService
	q *reform.Querier
	c *serviceChange

	service  *models.Service
	agents   []*models.Agent
	exporter *models.Agent

	before            *managementv1.UniversalService
	after             *managementv1.UniversalService
	warning           string
	pmmAgentIDs       []string
	connectionChanged bool
}

func (u *serviceUpdate) run(ctx context.Context, serviceID string) error {
	// Before the Service row, as starting a session takes only this lock: a session started meanwhile gets the new credentials.
	err := models.LockRTASessions(u.q, serviceID)
	if err != nil {
		return err
	}

	u.service, err = models.FindServiceByIDForUpdate(u.q, serviceID)
	if err != nil {
		return err
	}

	if u.service.ServiceType != u.c.serviceType {
		return status.Errorf(codes.InvalidArgument, "Service %s is a %s Service, not %s.",
			u.service.ServiceName, u.service.ServiceType, u.c.serviceType)
	}

	err = u.loadAgents()
	if err != nil {
		return err
	}

	u.before, err = u.universalService()
	if err != nil {
		return err
	}

	if u.c.service.Address != nil && u.service.ServiceType != models.ExternalServiceType {
		err = u.s.checkNodeIsEligible(ctx, pointer.GetString(u.exporter.PMMAgentID), *u.c.service.Address)
		if err != nil {
			return err
		}
	}

	u.service, err = models.ApplyServiceChange(u.q, u.service, &u.c.service)
	if err != nil {
		return err
	}

	err = u.changeAgents()
	if err != nil {
		return err
	}

	err = u.changeQANAgents(ctx)
	if err != nil {
		return err
	}

	err = u.loadAgents()
	if err != nil {
		return err
	}

	u.after, err = u.universalService()

	return err
}

// loadAgents loads and locks the Agents of the Service, so that the update doesn't write back stale values, and
// finds its exporter.
func (u *serviceUpdate) loadAgents() error {
	agents, err := models.FindAgents(u.q, models.AgentFilters{ServiceID: u.service.ServiceID, ForUpdate: true})
	if err != nil {
		return err
	}

	u.agents = agents
	u.exporter = nil
	for _, agent := range agents {
		if agent.AgentType == u.c.exporterType {
			u.exporter = agent
		}

		pmmAgentID := pointer.GetString(agent.PMMAgentID)
		if pmmAgentID != "" && !slices.Contains(u.pmmAgentIDs, pmmAgentID) {
			u.pmmAgentIDs = append(u.pmmAgentIDs, pmmAgentID)
		}
	}

	if u.exporter == nil {
		return status.Errorf(codes.FailedPrecondition, "Service %s has no %s.", u.service.ServiceName, u.c.exporterType)
	}

	return nil
}

func (u *serviceUpdate) universalService() (*managementv1.UniversalService, error) {
	node, err := models.FindNodeByID(u.q, u.service.NodeID)
	if err != nil {
		return nil, err
	}

	return u.s.universalService(u.service, node.NodeName, u.agents)
}

// changeAgents applies the change to the existing Agents and checks the connection to the Service when it is affected.
func (u *serviceUpdate) changeAgents() error {
	exporterParams := u.c.agentParams(u.exporter)
	if u.c.metricsMode != nil {
		push, err := pushMetrics(u.q, u.exporter, *u.c.metricsMode)
		if err != nil {
			return err
		}
		exporterParams.ExporterOptions.PushMetrics = &push
	}

	if u.c.envVarNames != nil && len(*u.c.envVarNames) != 0 {
		err := common.ValidateMongoDBExporterEnvVarNames(*u.c.envVarNames, u.exporter.GrandfatheredEnvironmentVariableNames())
		if err != nil {
			return err
		}
	}

	oldUsername, oldPassword := u.exporter.Username.Reveal(), u.exporter.Password.Reveal()

	exporter, err := models.ApplyAgentChange(u.q, u.exporter, exporterParams)
	if err != nil {
		return err
	}
	u.exporter = exporter

	// Both lists are checked as stored after a change of either, so no collector ends up both enabled and disabled; the
	// pmm-agent's version is checked only for a new enable list, as the exporter config skips collectors it doesn't have.
	if exporter.AgentType == models.PostgresExporterType &&
		(u.c.exporter.EnabledCollectors != nil || u.c.exporter.DisabledCollectors != nil) {
		var pmmAgentID string
		if u.c.exporter.EnabledCollectors != nil {
			pmmAgentID = pointer.GetString(exporter.PMMAgentID)
		}

		err = validateEnabledCollectors(u.q, pmmAgentID,
			exporter.ExporterOptions.EnabledCollectors, exporter.ExporterOptions.DisabledCollectors)
		if err != nil {
			return err
		}
	}

	for _, agent := range u.agents {
		if agent.AgentID == u.exporter.AgentID {
			continue
		}

		params := u.c.agentParams(agent)
		if params == nil {
			continue
		}

		// An RTA agent added with credentials of its own keeps them; starting a session copied the exporter's otherwise.
		if slices.Contains(models.GetRTAAgentTypes(), agent.AgentType) &&
			(agent.Username.Reveal() != oldUsername || agent.Password.Reveal() != oldPassword) {
			params.Username, params.Password = nil, nil
		}

		_, err = models.ApplyAgentChange(u.q, agent, params)
		if err != nil {
			return err
		}
	}

	u.connectionChanged = u.c.service.IsEndpointChange() || exporterParams.AffectsConnection()

	return nil
}

// qanAgentChanges returns the QAN Agent types the request adds to and removes from the Service.
func (u *serviceUpdate) qanAgentChanges() ([]models.AgentType, []models.AgentType) {
	var add, remove []models.AgentType
	for _, agentType := range qanAgentTypes[u.service.ServiceType] {
		requested, ok := u.c.qanAgents[agentType]
		if !ok {
			continue
		}

		exists := u.hasAgent(agentType)
		switch {
		case requested && !exists:
			add = append(add, agentType)
		case !requested && exists:
			remove = append(remove, agentType)
		}
	}

	return add, remove
}

// changeQANAgents adds and removes QAN Agents as requested, checking the connection to the Service first
// when the change affects it or adds an Agent, as adding the Service does.
func (u *serviceUpdate) changeQANAgents(ctx context.Context) error {
	add, remove := u.qanAgentChanges()

	// Settings toggles the pg_stat_statements Agent of this Service, pinned by PMM_ENABLE_INTERNAL_PG_QAN.
	if u.service.ServiceName == models.PMMServerPostgreSQLServiceName && (len(add) != 0 || len(remove) != 0) {
		return status.Error(codes.FailedPrecondition,
			"The query source of PMM's internal PostgreSQL server cannot be changed; QAN for it is turned on and off in Settings.")
	}

	err := u.checkQANAgentsSupported(add)
	if err != nil {
		return err
	}

	checked := !u.c.skipConnectionCheck && (u.connectionChanged || len(add) != 0)
	if checked {
		err = u.s.cc.CheckConnectionToService(ctx, u.q, u.service, u.exporter)
		if err != nil {
			return err
		}

		err = u.s.sib.GetInfoFromService(ctx, u.q, u.service, u.exporter)
		if err != nil {
			return err
		}
	}

	// Without the pg_stat_monitor extension pg_stat_statements is used instead, as when the Service is added; only
	// a connection check in this update tells whether the server has it.
	keepsMonitor, ok := u.c.qanAgents[models.QANPostgreSQLPgStatMonitorAgentType]
	if !ok {
		keepsMonitor = u.hasAgent(models.QANPostgreSQLPgStatMonitorAgentType)
	}

	if checked && keepsMonitor {
		pgsmVersion := u.exporter.PostgreSQLOptions.PGSMVersion
		if pgsmVersion != nil && *pgsmVersion == "" {
			add, remove = u.pgStatStatementsFallback(add, remove)
		}
	}

	template := u.qanTemplate()

	for _, agent := range u.agents {
		if !slices.Contains(remove, agent.AgentType) {
			continue
		}

		_, err := models.RemoveAgent(u.q, agent.AgentID, models.RemoveRestrict)
		if err != nil {
			return err
		}
	}

	for _, agentType := range add {
		_, err := models.CreateAgent(u.q, agentType, u.qanAgentParams(agentType, template))
		if err != nil {
			return err
		}
	}

	return nil
}

// pgStatStatementsFallback replaces the pg_stat_monitor Agent that the Service gets or keeps with a pg_stat_statements one.
func (u *serviceUpdate) pgStatStatementsFallback(add, remove []models.AgentType) ([]models.AgentType, []models.AgentType) {
	u.warning = "Could not to detect the pg_stat_monitor extension on your system. Falling back to the pg_stat_statements."

	monitor, statements := models.QANPostgreSQLPgStatMonitorAgentType, models.QANPostgreSQLPgStatementsAgentType

	add = slices.DeleteFunc(add, func(t models.AgentType) bool { return t == monitor })
	if u.hasAgent(monitor) {
		remove = append(remove, monitor)
	}

	remove = slices.DeleteFunc(remove, func(t models.AgentType) bool { return t == statements })
	if !u.hasAgent(statements) && !slices.Contains(add, statements) {
		add = append(add, statements)
	}

	return add, remove
}

// hasAgent reports whether the Service has an Agent of the given type.
func (u *serviceUpdate) hasAgent(agentType models.AgentType) bool {
	return slices.ContainsFunc(u.agents, func(a *models.Agent) bool { return a.AgentType == agentType })
}

// cloudQANAgentTypes are the only QAN Agent types that adding a Service on a remote RDS or Azure Node creates. They
// read query statistics over the connection; pmm-server's pmm-agent, which runs them, can't read a cloud instance's
// slow log, and pg_stat_monitor is not used there.
var cloudQANAgentTypes = []models.AgentType{models.QANMySQLPerfSchemaAgentType, models.QANPostgreSQLPgStatementsAgentType}

// checkQANAgentsSupported refuses QAN Agent types that adding the Service does not create for the type of its Node.
func (u *serviceUpdate) checkQANAgentsSupported(add []models.AgentType) error {
	if len(add) == 0 {
		return nil
	}

	node, err := models.FindNodeByID(u.q, u.service.NodeID)
	if err != nil {
		return err
	}

	if node.NodeType != models.RemoteRDSNodeType && node.NodeType != models.RemoteAzureDatabaseNodeType {
		return nil
	}

	for _, agentType := range add {
		if !slices.Contains(cloudQANAgentTypes, agentType) {
			return status.Errorf(codes.InvalidArgument, "%s is not supported for a Service on a %s Node.", agentType, node.NodeType)
		}
	}

	return nil
}

// qanTemplate returns an existing QAN Agent whose QAN settings a new QAN Agent takes over, if any.
func (u *serviceUpdate) qanTemplate() *models.Agent {
	for _, agent := range u.agents {
		if slices.Contains(qanAgentTypes[u.service.ServiceType], agent.AgentType) {
			return agent
		}
	}

	return nil
}

// qanAgentParams returns the parameters of a new QAN Agent, which connects to the Service the way its exporter does.
func (u *serviceUpdate) qanAgentParams(agentType models.AgentType, template *models.Agent) *models.CreateAgentParams {
	e := u.exporter
	params := &models.CreateAgentParams{
		PMMAgentID:    pointer.GetString(e.PMMAgentID),
		ServiceID:     u.service.ServiceID,
		Username:      e.Username.Reveal(),
		Password:      e.Password.Reveal(),
		TLS:           e.TLS,
		TLSSkipVerify: e.TLSSkipVerify,
		LogLevel:      pointer.GetString(e.LogLevel),
		MySQLOptions: models.MySQLOptions{
			TLSCa:          e.MySQLOptions.TLSCa,
			TLSCert:        e.MySQLOptions.TLSCert,
			TLSKey:         e.MySQLOptions.TLSKey,
			ExtraDSNParams: e.MySQLOptions.ExtraDSNParams,
		},
		MongoDBOptions: models.MongoDBOptions{
			TLSCertificateKey:             e.MongoDBOptions.TLSCertificateKey,
			TLSCertificateKeyFilePassword: e.MongoDBOptions.TLSCertificateKeyFilePassword,
			TLSCa:                         e.MongoDBOptions.TLSCa,
			AuthenticationMechanism:       e.MongoDBOptions.AuthenticationMechanism,
			AuthenticationDatabase:        e.MongoDBOptions.AuthenticationDatabase,
		},
		PostgreSQLOptions: models.PostgreSQLOptions{
			SSLCa:   e.PostgreSQLOptions.SSLCa,
			SSLCert: e.PostgreSQLOptions.SSLCert,
			SSLKey:  e.PostgreSQLOptions.SSLKey,
		},
	}

	switch {
	case template != nil:
		params.LogLevel = pointer.GetString(template.LogLevel)
		params.QANOptions = models.QANOptions{
			MaxQueryLength:          template.QANOptions.MaxQueryLength,
			QueryExamplesDisabled:   template.QANOptions.QueryExamplesDisabled,
			CommentsParsingDisabled: template.QANOptions.CommentsParsingDisabled,
		}
	case u.service.ServiceType == models.MySQLServiceType || u.service.ServiceType == models.PostgreSQLServiceType:
		// With no QAN Agent to take the settings from, comments parsing is off, as pmm-admin add leaves it.
		params.QANOptions.CommentsParsingDisabled = true
	}

	if agentType == models.QANMySQLSlowlogAgentType {
		params.QANOptions.MaxQueryLogSize = defaultMaxSlowlogFileSize
	}

	if u.c.logLevel != nil {
		params.LogLevel = services.SpecifyLogLevel(*u.c.logLevel, minLogLevel(agentType))
	}

	q := u.c.qan
	if q.MaxQueryLength != nil {
		params.QANOptions.MaxQueryLength = *q.MaxQueryLength
	}
	if q.QueryExamplesDisabled != nil {
		params.QANOptions.QueryExamplesDisabled = *q.QueryExamplesDisabled
	}
	if q.CommentsParsingDisabled != nil {
		params.QANOptions.CommentsParsingDisabled = *q.CommentsParsingDisabled
	}
	if q.MaxQueryLogSize != nil && agentType == models.QANMySQLSlowlogAgentType {
		params.QANOptions.MaxQueryLogSize = *q.MaxQueryLogSize
	}

	return params
}

// agentParams returns the part of the change that applies to the given Agent, or nil if none does.
func (c *serviceChange) agentParams(agent *models.Agent) *models.ChangeAgentParams {
	isExporter := agent.AgentType == c.exporterType
	isQAN := slices.Contains(qanAgentTypes[c.serviceType], agent.AgentType)
	if !isExporter && !isQAN && !slices.Contains(models.GetRTAAgentTypes(), agent.AgentType) {
		return nil
	}

	params := &models.ChangeAgentParams{
		Username:      c.username,
		Password:      c.password,
		TLS:           c.tls,
		TLSSkipVerify: c.tlsSkipVerify,
	}
	if c.logLevel != nil {
		params.LogLevel = new(services.SpecifyLogLevel(*c.logLevel, minLogLevel(agent.AgentType)))
	}

	switch c.serviceType {
	case models.MySQLServiceType:
		params.MySQLOptions = &models.ChangeMySQLOptions{
			TLSCa:          c.mysql.TLSCa,
			TLSCert:        c.mysql.TLSCert,
			TLSKey:         c.mysql.TLSKey,
			ExtraDSNParams: c.mysql.ExtraDSNParams,
		}
	case models.MongoDBServiceType:
		params.MongoDBOptions = &models.ChangeMongoDBOptions{
			TLSCertificateKey:             c.mongodb.TLSCertificateKey,
			TLSCertificateKeyFilePassword: c.mongodb.TLSCertificateKeyFilePassword,
			TLSCa:                         c.mongodb.TLSCa,
			AuthenticationMechanism:       c.mongodb.AuthenticationMechanism,
			AuthenticationDatabase:        c.mongodb.AuthenticationDatabase,
		}
	case models.PostgreSQLServiceType:
		params.PostgreSQLOptions = &models.ChangePostgreSQLOptions{
			SSLCa:   c.postgresql.SSLCa,
			SSLCert: c.postgresql.SSLCert,
			SSLKey:  c.postgresql.SSLKey,
		}
	case models.ValkeyServiceType:
		params.ValkeyOptions = &models.ChangeValkeyOptions{
			SSLCa:   c.valkey.SSLCa,
			SSLCert: c.valkey.SSLCert,
			SSLKey:  c.valkey.SSLKey,
		}
	default:
		// ProxySQL, HAProxy and External Agents have no options of their own type.
	}

	if isQAN {
		qan := c.qan
		if agent.AgentType != models.QANMySQLSlowlogAgentType {
			qan.MaxQueryLogSize = nil
		}
		params.QANOptions = &qan
	}

	if !isExporter {
		return params
	}

	exporter := c.exporter
	params.ExporterOptions = &exporter
	params.AgentPassword = c.agentPassword
	params.EnvironmentVariableNames = c.envVarNames
	params.ListenPort = c.listenPort

	switch c.serviceType {
	case models.MySQLServiceType:
		params.MySQLOptions.TableCountTablestatsGroupLimit = c.mysql.TableCountTablestatsGroupLimit
	case models.MongoDBServiceType:
		params.MongoDBOptions.StatsCollections = c.mongodb.StatsCollections
		params.MongoDBOptions.CollectionsLimit = c.mongodb.CollectionsLimit
		params.MongoDBOptions.EnableAllCollectors = c.mongodb.EnableAllCollectors
		params.MongoDBOptions.EnableDiagnosticDataHistograms = c.mongodb.EnableDiagnosticDataHistograms
	case models.PostgreSQLServiceType:
		params.PostgreSQLOptions.AutoDiscoveryLimit = c.postgresql.AutoDiscoveryLimit
		params.PostgreSQLOptions.MaxExporterConnections = c.postgresql.MaxExporterConnections
	case models.HAProxyServiceType, models.ExternalServiceType:
		// The exporter carries the Service labels, as when the Service is added.
		params.CustomLabels = c.service.CustomLabels
	default:
		// ProxySQL and Valkey exporters have no exporter-only options.
	}

	return params
}

// minLogLevel returns the lowest log level the Agent supports; a lower requested level is raised to it.
func minLogLevel(agentType models.AgentType) inventoryv1.LogLevel {
	switch agentType {
	case models.MySQLdExporterType, models.PostgresExporterType, models.ValkeyExporterType:
		return inventoryv1.LogLevel_LOG_LEVEL_ERROR
	default:
		return inventoryv1.LogLevel_LOG_LEVEL_FATAL
	}
}

// pushMetrics resolves the requested metrics mode of the exporter the way adding the Service does.
func pushMetrics(q *reform.Querier, exporter *models.Agent, mode managementv1.MetricsMode) (bool, error) {
	pmmAgentID := pointer.GetString(exporter.PMMAgentID)

	// An external exporter scraped by the Server has no pmm-agent; the one on its Node pushes for it.
	if exporter.AgentType == models.ExternalExporterType && pmmAgentID == "" {
		agents, err := models.FindPMMAgentsRunningOnNode(q, pointer.GetString(exporter.RunsOnNodeID))
		if err != nil {
			return false, err
		}

		if len(agents) != 1 {
			if mode == managementv1.MetricsMode_METRICS_MODE_PUSH {
				return false, status.Error(codes.FailedPrecondition, "Push metrics mode requires exactly one pmm-agent on the Node.")
			}

			return false, nil
		}

		pmmAgentID = agents[0].AgentID
	}

	mode, err := supportedMetricsMode(mode, pmmAgentID)
	if err != nil {
		return false, err
	}

	return isPushMode(mode), nil
}

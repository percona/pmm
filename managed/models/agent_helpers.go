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
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/utils/envvars"
	"github.com/percona/pmm/utils/vault"
	"github.com/percona/pmm/version"
)

const (
	pushMetricsTrue  = "((exporter_options ? 'push_metrics') AND (exporter_options->>'push_metrics')::boolean = true)"
	pushMetricsFalse = "(NOT (exporter_options ? 'push_metrics') OR (exporter_options->>'push_metrics')::boolean = false)"
)

// environmentVariableNamesError maps a SetEnvironmentVariableNames failure onto a gRPC status. Only
// a name the caller actually sent is the caller's fault; anything else is a server-side failure and
// must not be returned as InvalidArgument, which would have the caller retry different names
// forever without ever succeeding. The wrapped error is preserved in that case so errors.Is and
// errors.As keep matching upstream.
func environmentVariableNamesError(err error) error {
	_, ok := errors.AsType[*envvars.InvalidNameError](err)
	if ok {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	return err
}

// MySQLOptionsParams contains methods to create MySQLOptions object.
type MySQLOptionsParams interface {
	GetTlsCa() string
	GetTlsCert() string
	GetTlsKey() string
	GetExtraDsnParams() map[string]string
}

// ValidateMySQLExtraDSNParams fails on extra DSN parameters that are not supported, so they never reach the MySQL config.
func ValidateMySQLExtraDSNParams(params map[string]string) error {
	for k := range params {
		switch k {
		case "allowCleartextPasswords":
			continue
		default:
			return status.Errorf(codes.InvalidArgument, "Unsupported DSN parameter: %s", k)
		}
	}

	return nil
}

// MySQLOptionsFromRequest creates MySQLOptions object from request.
func MySQLOptionsFromRequest(params MySQLOptionsParams) (MySQLOptions, error) {
	err := ValidateMySQLExtraDSNParams(params.GetExtraDsnParams())
	if err != nil {
		return MySQLOptions{}, err
	}

	return MySQLOptions{
		TLSCa:          params.GetTlsCa(),
		TLSCert:        params.GetTlsCert(),
		TLSKey:         params.GetTlsKey(),
		ExtraDSNParams: params.GetExtraDsnParams(),
	}, nil
}

// PostgreSQLOptionsParams contains methods to create PostgreSQLOptions object.
type PostgreSQLOptionsParams interface {
	GetTlsCa() string
	GetTlsCert() string
	GetTlsKey() string
}

// PostgreSQLExtendedOptionsParams contains extended parameters for PostgreSQL exporter.
type PostgreSQLExtendedOptionsParams interface {
	GetAutoDiscoveryLimit() int32
	GetMaxExporterConnections() int32
}

// PostgreSQLOptionsFromRequest creates PostgreSQLOptions object from request.
func PostgreSQLOptionsFromRequest(params PostgreSQLOptionsParams) PostgreSQLOptions {
	res := PostgreSQLOptions{}
	res.SSLCa = params.GetTlsCa()
	res.SSLCert = params.GetTlsCert()
	res.SSLKey = params.GetTlsKey()

	// PostgreSQL exporter has these parameters but they are not needed for QAN agent.
	if extendedOptions, ok := params.(PostgreSQLExtendedOptionsParams); ok && extendedOptions != nil {
		res.AutoDiscoveryLimit = new(extendedOptions.GetAutoDiscoveryLimit())
		res.MaxExporterConnections = extendedOptions.GetMaxExporterConnections()
	}

	return res
}

// ValkeyOptionsParams contains methods to create a ValkeyOptions object.
type ValkeyOptionsParams interface {
	GetTls() bool
	GetTlsCa() string
	GetTlsCert() string
	GetTlsKey() string
}

// ValkeyOptionsFromRequest creates ValkeyOptions object from request.
func ValkeyOptionsFromRequest(params ValkeyOptionsParams) ValkeyOptions {
	res := ValkeyOptions{}
	res.TLS = params.GetTls()
	res.SSLCa = params.GetTlsCa()
	res.SSLCert = params.GetTlsCert()
	res.SSLKey = params.GetTlsKey()

	return res
}

// Validate rejects a half TLS client key pair. The exporter calls log.Fatal when given one
// half without the other, and the connection check cannot use one either, so the service
// would otherwise be registered only to monitor with weaker authentication than was asked for.
func (c ValkeyOptions) Validate() error {
	if c.clientKeyPairIncomplete() {
		return status.Error(codes.InvalidArgument, "TLS certificate and key must both be provided.")
	}

	return nil
}

// MongoDBOptionsParams contains methods to create MongoDBOptions object.
type MongoDBOptionsParams interface {
	GetTlsCertificateKey() string
	GetTlsCertificateKeyFilePassword() string
	GetTlsCa() string
	GetAuthenticationMechanism() string
	GetAuthenticationDatabase() string
}

// MongoDBExtendedOptionsParams contains extended parameters for MongoDB exporter.
type MongoDBExtendedOptionsParams interface {
	GetStatsCollections() []string
	GetCollectionsLimit() int32
	GetEnableAllCollectors() bool
	GetEnableDiagnosticDataHistograms() bool
}

// MongoDBOptionsFromRequest creates MongoDBOptionsParams object from request.
func MongoDBOptionsFromRequest(params MongoDBOptionsParams) MongoDBOptions {
	mdbOptions := MongoDBOptions{}

	mdbOptions.TLSCertificateKey = params.GetTlsCertificateKey()
	mdbOptions.TLSCertificateKeyFilePassword = params.GetTlsCertificateKeyFilePassword()
	mdbOptions.TLSCa = params.GetTlsCa()

	mdbOptions.AuthenticationMechanism = params.GetAuthenticationMechanism()
	mdbOptions.AuthenticationDatabase = params.GetAuthenticationDatabase()

	// MongoDB exporter has these parameters but they are not needed for QAN agent.
	if extendedOptions, ok := params.(MongoDBExtendedOptionsParams); ok {
		if extendedOptions != nil {
			mdbOptions.StatsCollections = extendedOptions.GetStatsCollections()
			mdbOptions.CollectionsLimit = extendedOptions.GetCollectionsLimit()
			mdbOptions.EnableAllCollectors = extendedOptions.GetEnableAllCollectors()
			mdbOptions.EnableDiagnosticDataHistograms = extendedOptions.GetEnableDiagnosticDataHistograms()
		}
	}

	return mdbOptions
}

// AzureOptionsParams contains methods to create AzureOptions object.
type AzureOptionsParams interface {
	GetAzureSubscriptionId() string
	GetAzureClientId() string
	GetAzureClientSecret() string
	GetAzureTenantId() string
	GetAzureResourceGroup() string
}

// AzureOptionsFromRequest creates AzureOptions object from request.
func AzureOptionsFromRequest(params AzureOptionsParams) AzureOptions {
	if params.GetAzureSubscriptionId() != "" || params.GetAzureClientId() != "" || params.GetAzureClientSecret() != "" ||
		params.GetAzureTenantId() != "" || params.GetAzureResourceGroup() != "" {
		return AzureOptions{
			SubscriptionID: params.GetAzureSubscriptionId(),
			ClientID:       params.GetAzureClientId(),
			ClientSecret:   params.GetAzureClientSecret(),
			TenantID:       params.GetAzureTenantId(),
			ResourceGroup:  params.GetAzureResourceGroup(),
		}
	}
	return AzureOptions{}
}

// RTAOptionsParams contains parameters for Real-Time Analytics Agent.
type RTAOptionsParams interface {
	GetCollectInterval() *durationpb.Duration
}

// RTAOptionsFromRequest creates RTAOptions object from request.
func RTAOptionsFromRequest(params RTAOptionsParams) *RTAOptions {
	rtaOptions := &RTAOptions{}

	if params.GetCollectInterval() != nil {
		rtaOptions.CollectInterval = new(params.GetCollectInterval().AsDuration())
	}

	return rtaOptions
}

func checkUniqueAgentID(q *reform.Querier, id string) error {
	if id == "" {
		panic("empty Agent ID")
	}

	agent := &Agent{AgentID: id}
	err := q.Reload(agent)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil
		}
		return err
	}

	return status.Errorf(codes.AlreadyExists, "Agent with ID %s already exists.", id)
}

// AgentFilters represents filters for agents list.
type AgentFilters struct {
	// Return only Agents started by this pmm-agent.
	PMMAgentID string
	// Return only Agents started by any of these pmm-agents. An empty slice is not a filter.
	PMMAgentIDs []string
	// Return only Agents that provide insights for that Node.
	NodeID string
	// Return only Agents attached to or running on that Node: node-level exporters, the pmm-agents
	// themselves, and external exporters in pull mode.
	OnNodeID string
	// Return only Agents that provide insights for that Service.
	ServiceID string
	// Return Agents with provided type.
	AgentType *AgentType
	// IgnoreNomad is used to ignore Nomad agents.
	IgnoreNomad bool
	// Disabled indicates whether to filter by disabled status.
	Disabled *bool
}

// FindAgents returns Agents by filters.
//
// An empty PMMAgentIDs matches every Agent, not none. An unknown PMMAgentID fails with NotFound; an
// unknown ID in PMMAgentIDs returns an empty result.
func FindAgents(q *reform.Querier, filters AgentFilters) ([]*Agent, error) {
	var conditions []string
	var args []any
	idx := 1
	if filters.PMMAgentID != "" {
		_, err := FindAgentByID(q, filters.PMMAgentID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, "pmm_agent_id = "+q.Placeholder(idx))
		args = append(args, filters.PMMAgentID)
		idx++
	}
	if len(filters.PMMAgentIDs) != 0 {
		p := strings.Join(q.Placeholders(idx, len(filters.PMMAgentIDs)), ", ")
		conditions = append(conditions, "pmm_agent_id IN ("+p+")")
		for _, id := range filters.PMMAgentIDs {
			args = append(args, id)
		}
		idx += len(filters.PMMAgentIDs)
	}
	if filters.NodeID != "" {
		_, err := FindNodeByID(q, filters.NodeID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, "node_id = "+q.Placeholder(idx))
		args = append(args, filters.NodeID)
		idx++
	}
	if filters.OnNodeID != "" {
		// No existence check: the callers tolerate a Node that another actor has just removed.
		conditions = append(conditions, fmt.Sprintf("(runs_on_node_id = %s OR node_id = %s)", q.Placeholder(idx), q.Placeholder(idx+1)))
		args = append(args, filters.OnNodeID, filters.OnNodeID)
		idx += 2
	}
	if filters.ServiceID != "" {
		_, err := FindServiceByID(q, filters.ServiceID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, "service_id = "+q.Placeholder(idx))
		args = append(args, filters.ServiceID)
		idx++
	}
	if filters.AgentType != nil {
		conditions = append(conditions, "agent_type = "+q.Placeholder(idx))
		args = append(args, *filters.AgentType)
		idx++
	}
	if filters.IgnoreNomad {
		conditions = append(conditions, "agent_type != "+q.Placeholder(idx))
		args = append(args, NomadAgentType)
		idx++
	}

	if filters.Disabled != nil {
		conditions = append(conditions, "disabled = "+q.Placeholder(idx))
		args = append(args, pointer.Get(filters.Disabled))
	}

	var whereClause string
	if len(conditions) != 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}
	structs, err := q.SelectAllFrom(AgentTable, whereClause+" ORDER BY agent_id", args...)
	if err != nil {
		return nil, err
	}

	// Decryption is not free; skip it when the caller has already gone away.
	err = q.Context().Err()
	if err != nil {
		return nil, err
	}

	agents := make([]*Agent, len(structs))
	for i, s := range structs {
		agents[i] = s.(*Agent) //nolint:forcetypeassert
	}

	return agents, nil
}

// IsInternalPgQANAgent reports whether the Agent is the QAN Agent of PMM Server's own PostgreSQL
// Service.
//
// Keyed on the Service alone, not the pmm-agent: Service names are unique, so the name already
// excludes a remote instance's QAN Agent (RDS/Azure discovery attaches those to PMM Server's own
// pmm-agent too). Adding pmm_agent_id == PMMServerAgentID would also be wrong, because
// PMMServerAgentID is a mutable process global, reassigned in HA setup and from the pmm-agent
// config file.
func IsInternalPgQANAgent(q *reform.Querier, agent *Agent) (bool, error) {
	if agent.AgentType != QANPostgreSQLPgStatementsAgentType {
		return false, nil
	}

	serviceID := pointer.GetString(agent.ServiceID)
	if serviceID == "" {
		return false, nil
	}

	service, err := FindServiceByID(q, serviceID)
	if err != nil {
		return false, err
	}

	return service.ServiceName == PMMServerPostgreSQLServiceName, nil
}

// FindInternalPgQANAgent returns the QAN Agent of PMM Server's own PostgreSQL Service.
//
// It returns NotFound when PMM Server has no such Service, which is the normal state in HA mode
// where PMM Server runs against an external PostgreSQL and the fixtures do not create it.
func FindInternalPgQANAgent(q *reform.Querier) (*Agent, error) {
	// One statement: the Service is matched by name in a subquery rather than fetched first, so
	// this costs the same single round trip as the pmm_agent_id lookup it replaced. A subquery
	// rather than a JOIN because reform selects unqualified columns, and service_id and node_id
	// exist on both tables.
	row := &Agent{}
	tail := "WHERE agent_type = $1 AND service_id = (SELECT service_id FROM services WHERE service_name = $2) " +
		"ORDER BY agent_id LIMIT 1"

	err := q.SelectOneTo(row, tail, QANPostgreSQLPgStatementsAgentType, PMMServerPostgreSQLServiceName)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			// Also the HA case, where PMM Server runs against an external PostgreSQL and the
			// fixtures never create this Service.
			return nil, status.Errorf(codes.NotFound, "QAN Agent for the '%s' Service not found.", PMMServerPostgreSQLServiceName)
		}
		return nil, err
	}

	return row, nil
}

// FindAgentByID finds Agent by ID.
func FindAgentByID(q *reform.Querier, id string) (*Agent, error) {
	if id == "" {
		return nil, status.Error(codes.InvalidArgument, "Empty Agent ID.")
	}

	agent := &Agent{AgentID: id}
	err := q.Reload(agent)
	if err != nil {
		return nil, agentLookupError(err, id)
	}
	return agent, nil
}

// FindAgentByIDForUpdate finds Agent by ID and locks its row (SELECT ... FOR UPDATE) for the
// duration of the caller's transaction. Use this instead of FindAgentByID when the caller reads
// the row to decide whether a subsequent write in the same transaction is allowed: without the
// lock, a concurrent transaction could commit a conflicting write in between, so the decision
// would be based on data that is no longer current by the time it is acted on.
//
// It cannot reuse FindAgentByID's q.Reload: Reload builds the whole statement itself and leaves
// nowhere to append FOR UPDATE, so the locking read needs its own SelectOneFrom.
func FindAgentByIDForUpdate(q *reform.Querier, id string) (*Agent, error) {
	if id == "" {
		return nil, status.Error(codes.InvalidArgument, "Empty Agent ID.")
	}

	row, err := q.SelectOneFrom(AgentTable, "WHERE agent_id = $1 FOR UPDATE", id)
	if err != nil {
		return nil, agentLookupError(err, id)
	}

	return row.(*Agent), nil //nolint:forcetypeassert
}

// agentLookupError maps a failed single-agent lookup to the error both finders above return, so
// the not-found status stays defined in one place.
func agentLookupError(err error, id string) error {
	if errors.Is(err, reform.ErrNoRows) {
		return status.Errorf(codes.NotFound, "Agent with ID %s not found.", id)
	}

	return err
}

// FindAgentsByIDs finds Agents by IDs.
func FindAgentsByIDs(q *reform.Querier, ids []string) ([]*Agent, error) {
	if len(ids) == 0 {
		return []*Agent{}, nil
	}

	p := strings.Join(q.Placeholders(1, len(ids)), ", ")
	tail := fmt.Sprintf("WHERE agent_id IN (%s) ORDER BY agent_id", p)
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	structs, err := q.SelectAllFrom(AgentTable, tail, args...)
	if err != nil {
		return nil, err
	}

	res := make([]*Agent, len(structs))
	for i, s := range structs {
		res[i] = s.(*Agent) //nolint:forcetypeassert
	}
	return res, nil
}

// FindDBConfigForService find DB config from agents running on service specified by serviceID.
func FindDBConfigForService(q *reform.Querier, serviceID string) (*DBConfig, error) {
	svc, err := FindServiceByID(q, serviceID)
	if err != nil {
		return nil, err
	}
	var agentTypes []AgentType
	switch svc.ServiceType {
	case MySQLServiceType:
		agentTypes = []AgentType{
			MySQLdExporterType,
			QANMySQLSlowlogAgentType,
			QANMySQLPerfSchemaAgentType,
			RTAMySQLAgentType,
		}
	case PostgreSQLServiceType:
		agentTypes = []AgentType{
			PostgresExporterType,
			QANPostgreSQLPgStatementsAgentType,
			QANPostgreSQLPgStatMonitorAgentType,
			RTAPostgreSQLAgentType,
		}
	case MongoDBServiceType:
		agentTypes = []AgentType{
			MongoDBExporterType,
			QANMongoDBProfilerAgentType,
			RTAMongoDBAgentType,
		}
	case ExternalServiceType, HAProxyServiceType, ProxySQLServiceType:
		fallthrough
	default:
		return nil, status.Error(codes.FailedPrecondition, "Unsupported service.")
	}
	p := strings.Join(q.Placeholders(2, len(agentTypes)), ", ") //nolint:mnd
	tail := fmt.Sprintf("WHERE service_id = $1 AND agent_type IN (%s) ORDER BY agent_id", p)

	args := make([]any, len(agentTypes)+1)
	args[0] = serviceID
	for i, agentType := range agentTypes {
		args[i+1] = agentType
	}

	structs, err := q.SelectAllFrom(AgentTable, tail, args...)
	if err != nil {
		return nil, err
	}

	res := make([]*Agent, len(structs))
	for i, s := range structs {
		res[i] = s.(*Agent) //nolint:forcetypeassert
	}

	if len(res) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "No agents available.")
	}

	// Find config with specified user.
	for _, agent := range res {
		cfg := agent.DBConfig(svc)
		if cfg.Valid() {
			return cfg, nil
		}
	}

	return nil, status.Error(codes.FailedPrecondition, "No DB config found.")
}

// FindPMMAgentsRunningOnNode gets pmm-agents for node where it runs.
func FindPMMAgentsRunningOnNode(q *reform.Querier, nodeID string) ([]*Agent, error) {
	structs, err := q.SelectAllFrom(AgentTable, "WHERE runs_on_node_id = $1 AND agent_type = $2", nodeID, PMMAgentType)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Couldn't get agents by runs_on_node_id, %s", nodeID)
	}

	res := make([]*Agent, 0, len(structs))
	for _, str := range structs {
		res = append(res, str.(*Agent)) //nolint:forcetypeassert
	}

	return res, nil
}

// FindPMMAgentsForService gets pmm-agents for service.
func FindPMMAgentsForService(q *reform.Querier, serviceID string) ([]*Agent, error) {
	_, err := q.SelectOneFrom(ServiceTable, "WHERE service_id = $1", serviceID)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Couldn't get services by service_id, %s", serviceID)
	}

	// First, find agents with serviceID.
	allAgents, err := q.SelectAllFrom(AgentTable, "WHERE service_id = $1", serviceID)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Couldn't get all agents for service %s", serviceID)
	}
	pmmAgentIDs := make([]any, len(allAgents))
	for _, str := range allAgents {
		row := str.(*Agent) //nolint:forcetypeassert
		if row.PMMAgentID != nil {
			for _, a := range pmmAgentIDs {
				if a == *row.PMMAgentID {
					break
				}
				pmmAgentIDs = append(pmmAgentIDs, *row.PMMAgentID) //nolint:makezero
			}
		}
	}

	if len(pmmAgentIDs) == 0 {
		return []*Agent{}, nil
	}

	// Last, find all pmm-agents.
	ph := strings.Join(q.Placeholders(1, len(pmmAgentIDs)), ", ")
	atail := fmt.Sprintf("WHERE agent_id IN (%s) AND agent_type = '%s' ORDER BY agent_id", ph, PMMAgentType)
	pmmAgentRecords, err := q.SelectAllFrom(AgentTable, atail, pmmAgentIDs...)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Couldn't get pmm-agents for service %s", serviceID)
	}
	res := make([]*Agent, 0, len(pmmAgentRecords))
	for _, str := range pmmAgentRecords {
		res = append(res, str.(*Agent)) //nolint:forcetypeassert
	}

	return res, nil
}

// FindPMMAgentsForServicesOnNode gets pmm-agents for Services running on Node.
func FindPMMAgentsForServicesOnNode(q *reform.Querier, nodeID string) ([]*Agent, error) {
	structs, err := q.FindAllFrom(ServiceTable, "node_id", nodeID)
	if err != nil {
		return nil, fmt.Errorf("failed to select Service IDs: %w", err)
	}

	allAgents := make([]*Agent, 0, len(structs))
	for _, str := range structs {
		serviceID := str.(*Service).ServiceID //nolint:forcetypeassert
		agents, err := FindPMMAgentsForService(q, serviceID)
		if err != nil {
			return nil, err
		}

		allAgents = append(allAgents, agents...)
	}

	return allAgents, nil
}

// FindPMMAgentsForVersion selects pmm-agents with version >= minPMMAgentVersion.
func FindPMMAgentsForVersion(logger *logrus.Entry, agents []*Agent, minPMMAgentVersion *version.Parsed) []*Agent {
	if len(agents) == 0 {
		return nil
	}

	if minPMMAgentVersion == nil {
		return agents
	}
	result := make([]*Agent, 0, len(agents))

	for _, a := range agents {
		v, err := version.Parse(pointer.GetString(a.Version))
		if err != nil {
			logger.Warnf("Failed to parse pmm-agent version: %s.", err)
			continue
		}

		if v.Less(minPMMAgentVersion) {
			continue
		}

		result = append(result, a)
	}

	return result
}

// FindAgentsForScrapeConfig returns Agents for scrape config generation by pmm_agent_id and push_metrics value.
func FindAgentsForScrapeConfig(q *reform.Querier, pmmAgentID *string, pushMetrics bool) ([]*Agent, error) {
	var (
		args       []any
		conditions []string
	)
	if pmmAgentID != nil {
		conditions = append(conditions, "pmm_agent_id = "+q.Placeholder(1))
		args = append(args, pointer.GetString(pmmAgentID))
	}

	if pushMetrics {
		conditions = append(conditions, pushMetricsTrue)
	} else {
		conditions = append(conditions, pushMetricsFalse)
	}

	conditions = append(conditions, "NOT disabled", "listen_port IS NOT NULL")
	whereClause := fmt.Sprintf("WHERE %s ORDER BY agent_type, agent_id ", strings.Join(conditions, " AND "))
	allAgents, err := q.SelectAllFrom(AgentTable, whereClause, args...)
	if err != nil {
		return nil, err
	}

	res := make([]*Agent, len(allAgents))
	for i, s := range allAgents {
		res[i] = s.(*Agent) //nolint:forcetypeassert
	}
	return res, nil
}

// FindAllPMMAgentsIDs returns pmm-agents-ids with agents.
func FindAllPMMAgentsIDs(q *reform.Querier) ([]string, error) {
	structs, err := q.SelectAllFrom(AgentTable, "WHERE agent_type = $1 ORDER BY agent_id", PMMAgentType)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, "Couldn't get agents")
	}

	res := make([]string, 0, len(structs))
	for _, str := range structs {
		row := str.(*Agent).AgentID //nolint:forcetypeassert
		res = append(res, row)
	}

	return res, nil
}

// FindPmmAgentIDToRunActionOrJob finds pmm-agent-id to run action.
func FindPmmAgentIDToRunActionOrJob(pmmAgentID string, agents []*Agent) (string, error) {
	// no explicit ID is given, and there is only one
	if pmmAgentID == "" && len(agents) == 1 {
		return agents[0].AgentID, nil
	}

	// no explicit ID is given, and there are zero or several
	if pmmAgentID == "" {
		return "", status.Errorf(codes.InvalidArgument, "Couldn't find pmm-agent-id to run action")
	}

	// check that explicit agent id is correct
	for _, a := range agents {
		if a.AgentID == pmmAgentID {
			return a.AgentID, nil
		}
	}
	return "", status.Errorf(codes.FailedPrecondition, "Couldn't find pmm-agent-id to run action")
}

// UpdateAgent updates the Agent in the database.
func UpdateAgent(q *reform.Querier, agent *Agent) error {
	err := q.Update(agent)
	if err != nil {
		return fmt.Errorf("failed to update Agent: %w", err)
	}

	return nil
}

// ExtractPmmAgentVersionFromAgent extract PMM agent version from Agent by pmm-agent-id.
func ExtractPmmAgentVersionFromAgent(q *reform.Querier, agent *Agent) *version.Parsed {
	pmmAgentID := ExtractPmmAgentID(agent)
	pmmAgent, err := FindAgentByID(q, pmmAgentID)
	if err != nil {
		return nil
	}
	version, err := version.Parse(pointer.GetString(pmmAgent.Version))
	if err != nil {
		return nil
	}

	return version
}

// ExtractPmmAgentID extract pmm-agent-id from Agent by type.
func ExtractPmmAgentID(agent *Agent) string {
	switch agent.AgentType {
	case PMMAgentType:
		return agent.AgentID
	default:
		return pointer.GetString(agent.PMMAgentID)
	}
}

// createPMMAgentWithID creates PMMAgent with given ID.
func createPMMAgentWithID(q *reform.Querier, id, runsOnNodeID string, customLabels map[string]string) (*Agent, error) {
	err := checkUniqueAgentID(q, id)
	if err != nil {
		return nil, err
	}

	_, err = FindNodeByID(q, runsOnNodeID)
	if err != nil {
		return nil, err
	}

	// TODO https://jira.percona.com/browse/PMM-4496
	// Check that Node is not remote.

	agent := &Agent{
		AgentID:      id,
		AgentType:    PMMAgentType,
		RunsOnNodeID: &runsOnNodeID,
	}
	err = agent.SetCustomLabels(customLabels)
	if err != nil {
		return nil, err
	}

	err = q.Insert(agent)
	if err != nil {
		return nil, err
	}

	return agent, nil
}

// CreatePMMAgent creates PMMAgent.
func CreatePMMAgent(q *reform.Querier, runsOnNodeID string, customLabels map[string]string) (*Agent, error) {
	id := uuid.New().String()
	return createPMMAgentWithID(q, id, runsOnNodeID, customLabels)
}

// CreateNodeExporter creates NodeExporter.
//
//nolint:unparam
func CreateNodeExporter(q *reform.Querier,
	pmmAgentID string,
	customLabels map[string]string,
	pushMetrics bool,
	exposeExporter bool,
	disableCollectors []string,
	agentPassword *string,
	logLevel string,
) (*Agent, error) {
	// TODO merge into CreateAgent

	id := uuid.New().String()
	err := checkUniqueAgentID(q, id)
	if err != nil {
		return nil, err
	}

	pmmAgent, err := FindAgentByID(q, pmmAgentID)
	if err != nil {
		return nil, err
	}
	row := &Agent{
		AgentID:       id,
		AgentType:     NodeExporterType,
		PMMAgentID:    &pmmAgentID,
		NodeID:        pmmAgent.RunsOnNodeID,
		AgentPassword: EncryptedStringOrNil[AgentAgentPassword](pointer.GetString(agentPassword)),
		ExporterOptions: ExporterOptions{
			ExposeExporter:     exposeExporter,
			PushMetrics:        pushMetrics,
			DisabledCollectors: disableCollectors,
		},
		LogLevel: pointer.ToStringOrNil(logLevel),
	}
	err = row.SetCustomLabels(customLabels)
	if err != nil {
		return nil, err
	}
	err = row.validateVaultRefs(q.Context())
	if err != nil {
		return nil, err
	}

	err = q.Insert(row)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// CreateExternalExporterParams params for add external exporter.
type CreateExternalExporterParams struct {
	RunsOnNodeID  string
	ServiceID     string
	Username      string
	Password      string
	Scheme        string
	MetricsPath   string
	ListenPort    uint32
	CustomLabels  map[string]string
	PushMetrics   bool
	TLSSkipVerify bool
}

// CreateExternalExporter creates ExternalExporter.
func CreateExternalExporter(q *reform.Querier, params *CreateExternalExporterParams) (*Agent, error) {
	if params.ListenPort <= 0 || params.ListenPort >= 65536 {
		return nil, status.Errorf(codes.InvalidArgument, "Listen port should be between 1 and 65535.")
	}
	var pmmAgentID *string
	runsOnNodeID := new(params.RunsOnNodeID)
	id := uuid.New().String()
	err := checkUniqueAgentID(q, id)
	if err != nil {
		return nil, err
	}
	// with push metrics we have to detect pmm_agent_id for external exporter.
	if params.PushMetrics {
		agentIDs, err := FindPMMAgentsRunningOnNode(q, params.RunsOnNodeID)
		if err != nil {
			return nil, fmt.Errorf("cannot find pmm_agent for external exporter with push_metrics: %w", err)
		}
		switch len(agentIDs) {
		case 0:
			return nil, status.Errorf(codes.NotFound, "cannot find any pmm-agent by NodeID")
		case 1:
		default:
			return nil, fmt.Errorf("exactly one pmm_agent expected for external exporter, but "+
				"(%d) found at node: %s", len(agentIDs), params.RunsOnNodeID)
		}
		pmmAgentID = new(agentIDs[0].AgentID)
		runsOnNodeID = nil
	}

	_, err = FindNodeByID(q, params.RunsOnNodeID)
	if err != nil {
		return nil, err
	}
	_, err = FindServiceByID(q, params.ServiceID)
	if err != nil {
		return nil, err
	}

	scheme := params.Scheme
	if scheme == "" {
		scheme = "http"
	}
	metricsPath := params.MetricsPath
	if metricsPath == "" {
		metricsPath = "/metrics"
	}
	row := &Agent{
		PMMAgentID:   pmmAgentID,
		AgentID:      id,
		AgentType:    ExternalExporterType,
		RunsOnNodeID: runsOnNodeID,
		ServiceID:    pointer.ToStringOrNil(params.ServiceID),
		Username:     EncryptedStringOrNil[AgentUsername](params.Username),
		Password:     EncryptedStringOrNil[AgentPassword](params.Password),
		ListenPort:   new(uint16(params.ListenPort)),
		ExporterOptions: ExporterOptions{
			PushMetrics:   params.PushMetrics,
			MetricsPath:   metricsPath,
			MetricsScheme: scheme,
		},
		TLSSkipVerify: params.TLSSkipVerify,
	}
	err = row.SetCustomLabels(params.CustomLabels)
	if err != nil {
		return nil, err
	}
	err = row.validateVaultRefs(q.Context())
	if err != nil {
		return nil, err
	}

	err = q.Insert(row)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// CreateAgentParams params for add common exporter.
type CreateAgentParams struct {
	PMMAgentID               string
	NodeID                   string
	ServiceID                string
	Username                 string
	Password                 string
	VaultPath                string
	AgentPassword            string
	CustomLabels             map[string]string
	EnvironmentVariableNames []string
	TLS                      bool
	TLSSkipVerify            bool
	LogLevel                 string
	Disabled                 bool
	ExporterOptions          ExporterOptions
	QANOptions               QANOptions
	RTAOptions               RTAOptions
	AWSOptions               AWSOptions
	AzureOptions             AzureOptions
	MongoDBOptions           MongoDBOptions
	MySQLOptions             MySQLOptions
	PostgreSQLOptions        PostgreSQLOptions
	ValkeyOptions            ValkeyOptions

	// SkipConnectionCheck is a request-scoped flag, not an agent attribute.
	SkipConnectionCheck bool
}

func compatibleNodeAndAgent(nodeType NodeType, agentType AgentType) bool {
	// rds_exporter scrapes CloudWatch for the Node's region and DB instance identifier,
	// so it only makes sense on a remote RDS Node, whatever else the Node type allows.
	if agentType == RDSExporterType {
		return nodeType == RemoteRDSNodeType
	}

	const allowAll = "allow_all"
	allow := map[NodeType]AgentType{
		GenericNodeType:             allowAll,
		ContainerNodeType:           allowAll,
		RemoteNodeType:              ExternalExporterType,
		RemoteRDSNodeType:           RDSExporterType,
		RemoteAzureDatabaseNodeType: AzureDatabaseExporterType,
	}

	allowed, ok := allow[nodeType]
	if !ok {
		return false
	}

	if allowed == allowAll {
		return true
	}

	return allowed == agentType
}

func compatibleServiceAndAgent(serviceType ServiceType, agentType AgentType) bool {
	allow := map[AgentType][]ServiceType{
		MySQLdExporterType: {
			MySQLServiceType,
		},
		QANMySQLSlowlogAgentType: {
			MySQLServiceType,
		},
		QANMySQLPerfSchemaAgentType: {
			MySQLServiceType,
		},
		MongoDBExporterType: {
			MongoDBServiceType,
		},
		ValkeyExporterType: {
			ValkeyServiceType,
		},
		QANMongoDBProfilerAgentType: {
			MongoDBServiceType,
		},
		QANMongoDBMongologAgentType: {
			MongoDBServiceType,
		},
		RTAMongoDBAgentType: {
			MongoDBServiceType,
		},
		RTAMySQLAgentType: {
			MySQLServiceType,
		},
		RTAPostgreSQLAgentType: {
			PostgreSQLServiceType,
		},
		PostgresExporterType: {
			PostgreSQLServiceType,
		},
		ProxySQLExporterType: {
			ProxySQLServiceType,
		},
		AzureDatabaseExporterType: {
			PostgreSQLServiceType,
			MySQLServiceType,
		},
		RDSExporterType: {
			PostgreSQLServiceType,
			MySQLServiceType,
		},
		QANPostgreSQLPgStatMonitorAgentType: {
			PostgreSQLServiceType,
		},
		QANPostgreSQLPgStatementsAgentType: {
			PostgreSQLServiceType,
		},
		ExternalExporterType: {
			ExternalServiceType,
		},
	}

	allowed, ok := allow[agentType]
	if !ok {
		return false
	}

	return slices.Contains(allowed, serviceType)
}

// CreateAgent creates Agent with given type.
func CreateAgent(q *reform.Querier, agentType AgentType, params *CreateAgentParams) (*Agent, error) { //nolint:unparam
	id := uuid.New().String()
	err := checkUniqueAgentID(q, id)
	if err != nil {
		return nil, err
	}

	pmmAgent, err := FindAgentByID(q, params.PMMAgentID)
	if err != nil {
		return nil, err
	}

	if params.NodeID != "" {
		node, err := FindNodeByID(q, params.NodeID)
		if err != nil {
			return nil, err
		}

		if !compatibleNodeAndAgent(node.NodeType, agentType) {
			return nil, status.Errorf(codes.FailedPrecondition, "invalid combination of node type %s and agent type %s", node.NodeType, agentType)
		}

		// An rds_exporter uses the Node's DB instance identifier as the CloudWatch
		// DBInstanceIdentifier dimension. Without it the exporter starts, reports RUNNING
		// and silently scrapes nothing, so refuse rather than create a dead agent.
		if agentType == RDSExporterType && node.InstanceID == "" {
			return nil, status.Errorf(codes.FailedPrecondition,
				"node %s has no DB instance identifier; rds_exporter would have nothing to scrape", node.NodeID)
		}
	}

	if params.ServiceID != "" {
		svc, err := FindServiceByID(q, params.ServiceID)
		if err != nil {
			return nil, err
		}

		if !compatibleServiceAndAgent(svc.ServiceType, agentType) {
			return nil, status.Errorf(codes.FailedPrecondition, "invalid combination of service type %s and agent type %s", svc.ServiceType, agentType)
		}
	}

	err = params.ValkeyOptions.Validate()
	if err != nil {
		return nil, err
	}

	err = validateVaultPath(params.VaultPath, params.Password)
	if err != nil {
		return nil, err
	}

	exporterOptions := params.ExporterOptions
	if pointer.Get(exporterOptions.ConnectionTimeout) == 0 {
		exporterOptions.ConnectionTimeout = nil
	}

	row := &Agent{
		AgentID:           id,
		AgentType:         agentType,
		PMMAgentID:        &params.PMMAgentID,
		ServiceID:         pointer.ToStringOrNil(params.ServiceID),
		NodeID:            pointer.ToStringOrNil(params.NodeID),
		Username:          EncryptedStringOrNil[AgentUsername](params.Username),
		Password:          EncryptedStringOrNil[AgentPassword](params.Password),
		VaultPath:         pointer.ToStringOrNil(strings.Trim(params.VaultPath, "/")),
		AgentPassword:     EncryptedStringOrNil[AgentAgentPassword](params.AgentPassword),
		TLS:               params.TLS,
		TLSSkipVerify:     params.TLSSkipVerify,
		ExporterOptions:   exporterOptions,
		QANOptions:        params.QANOptions,
		AWSOptions:        params.AWSOptions,
		AzureOptions:      params.AzureOptions,
		MongoDBOptions:    params.MongoDBOptions,
		MySQLOptions:      params.MySQLOptions,
		PostgreSQLOptions: params.PostgreSQLOptions,
		ValkeyOptions:     params.ValkeyOptions,
		LogLevel:          pointer.ToStringOrNil(params.LogLevel),
		Disabled:          params.Disabled,
	}

	err = row.SetCustomLabels(params.CustomLabels)
	if err != nil {
		return nil, err
	}
	err = row.SetEnvironmentVariableNames(params.EnvironmentVariableNames)
	if err != nil {
		return nil, environmentVariableNamesError(err)
	}

	switch agentType {
	// RTA agents collect currently running queries on a fixed interval.
	case RTAMongoDBAgentType, RTAMySQLAgentType, RTAPostgreSQLAgentType:
		row.RTAOptions = RTAOptions{
			// default value
			CollectInterval: new(2 * time.Second), //nolint:mnd
		}
		// RTA options
		row.RTAOptions.Merge(&params.RTAOptions)
	default:
		// do nothing
	}

	err = row.AWSOptions.Validate()
	if err != nil {
		return nil, err
	}

	if row.AWSOptions.AWSRoleARN != "" {
		// Refuse unless the pmm-agent is known to be new enough, including when it has not
		// reported a version yet. An older agent would accept the config, report RUNNING and
		// scrape nothing. The state updater withholds a role-based exporter from such an agent,
		// but refusing here tells the user up front instead of storing an exporter that never starts.
		err = IsAgentSupported(pmmAgent, "AWS IAM role assumption", PMMAgentMinVersionForAWSRoleARN)
		if err != nil {
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		}
	}

	err = row.validateVaultRefs(q.Context())
	if err != nil {
		return nil, err
	}
	if row.UsesVault() {
		err = IsAgentSupported(pmmAgent, VaultFunctionality, PMMAgentMinVersionForVault)
		if err != nil {
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		}
	}

	trimmedAgent := trimUnicodeNilsInCertFiles(*row)
	err = q.Insert(&trimmedAgent)
	if err != nil {
		return nil, err
	}
	return &trimmedAgent, nil
}

// VaultFunctionality names reading credentials stored in Vault in version errors.
const VaultFunctionality = "Credentials stored in Vault"

// TakeVaultSecrets moves the secrets that params gives in plain text for an Agent with a Vault path out
// of params, and returns them by the key of the Vault secret they are to be stored under: with a Vault
// path, PMM Server keeps none of them. The TLS options are left with references to the keys, so that the
// client key and the certificates that go with it are rotated together. The username goes along with a
// password, and stays in params as the fallback for a secret that has none.
func (p *CreateAgentParams) TakeVaultSecrets() map[string]string {
	if strings.Trim(p.VaultPath, "/") == "" {
		return nil
	}

	secrets := make(map[string]string)
	if vault.ToStore(p.Password) {
		secrets[VaultPasswordKey] = p.Password
		if p.Username != "" {
			secrets[VaultUsernameKey] = p.Username
		}
		p.Password = ""
	}

	for _, f := range tlsFields(&p.MySQLOptions, &p.MongoDBOptions, &p.PostgreSQLOptions, &p.ValkeyOptions) {
		if vault.ToStore(*f.value) {
			secrets[f.key] = *f.value
			*f.value = VaultRef(p.VaultPath, f.key)
		}
	}

	if len(secrets) == 0 {
		return nil
	}
	return secrets
}

// changeTLSFields is tlsFields for a change, with the fields it leaves unchanged left out.
func (p *ChangeAgentParams) changeTLSFields() []changeSecretField {
	var res []changeSecretField
	add := func(key string, value **string) {
		if *value != nil {
			res = append(res, changeSecretField{key: key, value: value})
		}
	}
	if o := p.MySQLOptions; o != nil {
		add(VaultTLSCaKey, &o.TLSCa)
		add(VaultTLSCertKey, &o.TLSCert)
		add(VaultTLSKeyKey, &o.TLSKey)
	}
	if o := p.MongoDBOptions; o != nil {
		add(VaultTLSCaKey, &o.TLSCa)
		add(VaultTLSCertificateKeyKey, &o.TLSCertificateKey)
		add(VaultTLSCertificateKeyFilePasswordKey, &o.TLSCertificateKeyFilePassword)
	}
	if o := p.PostgreSQLOptions; o != nil {
		add(VaultTLSCaKey, &o.SSLCa)
		add(VaultTLSCertKey, &o.SSLCert)
		add(VaultTLSKeyKey, &o.SSLKey)
	}
	if o := p.ValkeyOptions; o != nil {
		add(VaultTLSCaKey, &o.SSLCa)
		add(VaultTLSCertKey, &o.SSLCert)
		add(VaultTLSKeyKey, &o.SSLKey)
	}
	return res
}

// changeSecretField is a secretField that a change sets.
type changeSecretField struct {
	key   string
	value **string
}

// TakeVaultTLSSecrets is CreateAgentParams.TakeVaultSecrets for the TLS options of a change of an Agent
// whose credentials are in the Vault secret at path: it adds them to secrets, and leaves references to
// their keys in a copy of the options. The options of p are copied before, so that the caller's are kept.
func (p *ChangeAgentParams) TakeVaultTLSSecrets(path string, secrets map[string]string) {
	if strings.Trim(path, "/") == "" {
		return
	}

	if p.MySQLOptions != nil {
		p.MySQLOptions = new(*p.MySQLOptions)
	}
	if p.MongoDBOptions != nil {
		p.MongoDBOptions = new(*p.MongoDBOptions)
	}
	if p.PostgreSQLOptions != nil {
		p.PostgreSQLOptions = new(*p.PostgreSQLOptions)
	}
	if p.ValkeyOptions != nil {
		p.ValkeyOptions = new(*p.ValkeyOptions)
	}

	for _, f := range p.changeTLSFields() {
		if v := **f.value; vault.ToStore(v) {
			secrets[f.key] = v
			*f.value = new(VaultRef(path, f.key))
		}
	}
}

// setsVaultRefs reports whether the change sets a TLS option or the password to a Vault reference.
func (p *ChangeAgentParams) setsVaultRefs() bool {
	if p.Password != nil && vault.IsRef(*p.Password) {
		return true
	}
	for _, f := range p.changeTLSFields() {
		if vault.IsRef(**f.value) {
			return true
		}
	}
	return false
}

// validateVaultPath returns an error if vaultPath is set but invalid, or set together with password.
func validateVaultPath(vaultPath, password string) error {
	if vaultPath == "" {
		return nil
	}

	err := vault.ValidatePath(vaultPath)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if password != "" {
		return status.Error(codes.InvalidArgument, "Password and Vault path are mutually exclusive: the password is read from Vault.")
	}
	return nil
}

func trimUnicodeNilsInCertFiles(agent Agent) Agent {
	const unicodeNil = "\u0000"

	agent.MongoDBOptions.TLSCa = strings.ReplaceAll(agent.MongoDBOptions.TLSCa, unicodeNil, "")
	agent.MongoDBOptions.TLSCertificateKey = strings.ReplaceAll(agent.MongoDBOptions.TLSCertificateKey, unicodeNil, "")
	agent.MongoDBOptions.TLSCertificateKeyFilePassword = strings.ReplaceAll(agent.MongoDBOptions.TLSCertificateKeyFilePassword, unicodeNil, "")

	agent.MySQLOptions.TLSCa = strings.ReplaceAll(agent.MySQLOptions.TLSCa, unicodeNil, "")
	agent.MySQLOptions.TLSCert = strings.ReplaceAll(agent.MySQLOptions.TLSCert, unicodeNil, "")
	agent.MySQLOptions.TLSKey = strings.ReplaceAll(agent.MySQLOptions.TLSKey, unicodeNil, "")

	agent.PostgreSQLOptions.SSLCa = strings.ReplaceAll(agent.PostgreSQLOptions.SSLCa, unicodeNil, "")
	agent.PostgreSQLOptions.SSLCert = strings.ReplaceAll(agent.PostgreSQLOptions.SSLCert, unicodeNil, "")
	agent.PostgreSQLOptions.SSLKey = strings.ReplaceAll(agent.PostgreSQLOptions.SSLKey, unicodeNil, "")

	return agent
}

// ChangeMetricsResolutionsParams contains metrics resolutions for change.
type ChangeMetricsResolutionsParams struct {
	HR *time.Duration
	MR *time.Duration
	LR *time.Duration
}

// ChangeExporterOptions contains ExporterOptions fields that can be changed.
type ChangeExporterOptions struct {
	PushMetrics *bool
	// nil = no change, empty = clear, populated = set
	DisabledCollectors []string
	// nil = no change, empty = clear, populated = set
	EnabledCollectors  []string
	ExposeExporter     *bool
	MetricsScheme      *string
	MetricsPath        *string
	MetricsResolutions *ChangeMetricsResolutionsParams
	// nil = no change, zero = default, positive = set
	ConnectionTimeout *time.Duration
}

// ChangeQANOptions contains QANOptions fields that can be changed.
type ChangeQANOptions struct {
	MaxQueryLength          *int32
	QueryExamplesDisabled   *bool
	CommentsParsingDisabled *bool
	MaxQueryLogSize         *int64
}

// ChangeAWSOptions contains AWSOptions fields that can be changed.
type ChangeAWSOptions struct {
	AWSAccessKey               *string
	AWSSecretKey               *string
	AWSRoleARN                 *string
	RDSBasicMetricsDisabled    *bool
	RDSEnhancedMetricsDisabled *bool
}

// ChangeAzureOptions contains AzureOptions fields that can be changed.
type ChangeAzureOptions struct {
	SubscriptionID *string
	ClientID       *string
	ClientSecret   *string
	TenantID       *string
	ResourceGroup  *string
}

// ChangeMongoDBOptions contains MongoDBOptions fields that can be changed.
type ChangeMongoDBOptions struct {
	TLSCertificateKey              *string
	TLSCertificateKeyFilePassword  *string
	TLSCa                          *string
	AuthenticationMechanism        *string
	AuthenticationDatabase         *string
	StatsCollections               []string // nil = no change, empty = clear, populated = set
	CollectionsLimit               *int32
	EnableAllCollectors            *bool
	EnableDiagnosticDataHistograms *bool
}

// ChangeMySQLOptions contains MySQLOptions fields that can be changed.
type ChangeMySQLOptions struct {
	TLSCa                          *string
	TLSCert                        *string
	TLSKey                         *string
	TableCountTablestatsGroupLimit *int32
	// nil = no change, empty = clear, populated = set
	ExtraDSNParams *map[string]string
}

// ChangePostgreSQLOptions contains PostgreSQLOptions fields that can be changed.
type ChangePostgreSQLOptions struct {
	SSLCa                  *string
	SSLCert                *string
	SSLKey                 *string
	AutoDiscoveryLimit     *int32
	MaxExporterConnections *int32
}

// ChangeValkeyOptions contains ValkeyOptions fields that can be changed.
type ChangeValkeyOptions struct {
	SSLCa   *string
	SSLCert *string
	SSLKey  *string
}

// ChangeAgentParams contains parameters that can be changed for all Agent types.
type ChangeAgentParams struct {
	// Common fields for all agents
	Enabled      *bool              // true - enable, false - disable, nil - no change
	CustomLabels *map[string]string // empty map - remove all custom labels, non-empty - change, nil - no change
	// empty slice - remove all environment variable names, non-empty - change, nil - no change
	EnvironmentVariableNames *[]string

	// Database connection fields
	Username *string
	// Password set to a non-empty value replaces the credentials stored in Vault, if any.
	Password *string
	// VaultPath set to a non-empty value replaces the stored password, and set to an empty one removes the Vault path.
	VaultPath     *string
	AgentPassword *string

	// Structured change options
	ExporterOptions   *ChangeExporterOptions
	QANOptions        *ChangeQANOptions
	AWSOptions        *ChangeAWSOptions
	AzureOptions      *ChangeAzureOptions
	MongoDBOptions    *ChangeMongoDBOptions
	MySQLOptions      *ChangeMySQLOptions
	PostgreSQLOptions *ChangePostgreSQLOptions
	ValkeyOptions     *ChangeValkeyOptions
	RTAOptions        *RTAOptions

	// Simple fields that don't fit into options structs
	LogLevel      *string
	TLS           *bool
	TLSSkipVerify *bool
	ListenPort    *uint32 // for external exporter

	// SkipConnectionCheck is a request-scoped flag, not an agent attribute
	SkipConnectionCheck bool
}

// AffectsConnection returns true if the change modifies parameters used to connect
// to the service (credentials, TLS options, endpoint), i.e. changes that should be
// validated with a connection check before they are applied.
func (p *ChangeAgentParams) AffectsConnection() bool {
	if p.Username != nil || p.Password != nil || p.VaultPath != nil || p.TLS != nil || p.TLSSkipVerify != nil || p.ListenPort != nil {
		return true
	}

	if o := p.MySQLOptions; o != nil {
		if o.TLSCa != nil || o.TLSCert != nil || o.TLSKey != nil || o.ExtraDSNParams != nil {
			return true
		}
	}

	if o := p.PostgreSQLOptions; o != nil {
		if o.SSLCa != nil || o.SSLCert != nil || o.SSLKey != nil {
			return true
		}
	}

	if o := p.MongoDBOptions; o != nil {
		if o.TLSCertificateKey != nil || o.TLSCertificateKeyFilePassword != nil || o.TLSCa != nil ||
			o.AuthenticationMechanism != nil || o.AuthenticationDatabase != nil {
			return true
		}
	}

	if o := p.ValkeyOptions; o != nil {
		if o.SSLCa != nil || o.SSLCert != nil || o.SSLKey != nil {
			return true
		}
	}

	if o := p.ExporterOptions; o != nil {
		// Scheme and path define the external exporter's metrics endpoint.
		if o.MetricsScheme != nil || o.MetricsPath != nil {
			return true
		}
	}

	return false
}

// ApplyAgentChange changes agent parameters on an already-loaded Agent row, based on agent type.
//
// Callers that already had to load the row to inspect it before changing it (e.g. to check its
// type or a precondition) pass it here directly, so the row is not fetched twice.
func ApplyAgentChange(q *reform.Querier, row *Agent, params *ChangeAgentParams) (*Agent, error) { //nolint:cyclop,gocognit,maintidx
	// Applied to a copy: the caller's row must not end up carrying the requested values when the
	// change does not become durable, e.g. when a connection check later in the same transaction
	// fails and rolls it back.
	//
	// The *Options fields are value structs, so copying the Agent copies them too, and the
	// reference-typed fields inside them (DisabledCollectors, EnabledCollectors, StatsCollections,
	// ConnectionTimeout) are replaced wholesale rather than written into. MetricsResolutions is
	// the exception: it is a pointer, and the block below assigns to its HR/MR/LR fields, so it
	// needs a copy of its own or those writes would reach the caller's row.
	rowCopy := *row
	row = &rowCopy
	if row.ExporterOptions.MetricsResolutions != nil {
		resolutions := *row.ExporterOptions.MetricsResolutions
		row.ExporterOptions.MetricsResolutions = &resolutions
	}

	var err error

	// Handle common fields first
	if params.Enabled != nil {
		row.Disabled = !(*params.Enabled)
	}

	if params.CustomLabels != nil {
		if len(*params.CustomLabels) == 0 {
			err = row.SetCustomLabels(nil)
			if err != nil {
				return nil, err
			}
		} else {
			err = row.SetCustomLabels(*params.CustomLabels)
			if err != nil {
				return nil, err
			}
		}
	}

	// An empty slice removes all environment variable names, SetEnvironmentVariableNames treats it the same as nil.
	if params.EnvironmentVariableNames != nil {
		err = row.SetEnvironmentVariableNames(*params.EnvironmentVariableNames)
		if err != nil {
			return nil, environmentVariableNamesError(err)
		}
	}

	if row.ExporterOptions.MetricsResolutions == nil {
		row.ExporterOptions.MetricsResolutions = &MetricsResolutions{}
	}
	if params.ExporterOptions != nil && params.ExporterOptions.MetricsResolutions != nil {
		if params.ExporterOptions.MetricsResolutions.LR != nil {
			row.ExporterOptions.MetricsResolutions.LR = *params.ExporterOptions.MetricsResolutions.LR
		}
		if params.ExporterOptions.MetricsResolutions.MR != nil {
			row.ExporterOptions.MetricsResolutions.MR = *params.ExporterOptions.MetricsResolutions.MR
		}

		if params.ExporterOptions.MetricsResolutions.HR != nil {
			row.ExporterOptions.MetricsResolutions.HR = *params.ExporterOptions.MetricsResolutions.HR
		}
	}

	// If all resolutions are empty, then drop whole MetricsResolution field.
	if row.ExporterOptions.MetricsResolutions.HR == 0 && row.ExporterOptions.MetricsResolutions.MR == 0 && row.ExporterOptions.MetricsResolutions.LR == 0 {
		row.ExporterOptions.MetricsResolutions = nil
	}

	// Update ExporterOptions fields
	if params.ExporterOptions != nil { //nolint:nestif
		if params.ExporterOptions.PushMetrics != nil {
			row.ExporterOptions.PushMetrics = *params.ExporterOptions.PushMetrics
			if row.AgentType == ExternalExporterType {
				err := updateExternalExporterParams(q, row)
				if err != nil {
					return nil, fmt.Errorf("failed to update External exporterParams for PushMetrics: %w", err)
				}
			}
		}
		if params.ExporterOptions.DisabledCollectors != nil {
			row.ExporterOptions.DisabledCollectors = params.ExporterOptions.DisabledCollectors
		}
		if params.ExporterOptions.EnabledCollectors != nil {
			row.ExporterOptions.EnabledCollectors = params.ExporterOptions.EnabledCollectors
		}
		if params.ExporterOptions.ExposeExporter != nil {
			row.ExporterOptions.ExposeExporter = *params.ExporterOptions.ExposeExporter
		}
		if params.ExporterOptions.MetricsScheme != nil {
			row.ExporterOptions.MetricsScheme = *params.ExporterOptions.MetricsScheme
		}
		if params.ExporterOptions.MetricsPath != nil {
			row.ExporterOptions.MetricsPath = *params.ExporterOptions.MetricsPath
		}

		if params.ExporterOptions.ConnectionTimeout != nil {
			if *params.ExporterOptions.ConnectionTimeout == 0 {
				row.ExporterOptions.ConnectionTimeout = nil
			} else {
				row.ExporterOptions.ConnectionTimeout = params.ExporterOptions.ConnectionTimeout
			}
		}
	}

	// Update database connection fields
	if params.Username != nil {
		row.Username = EncryptedStringOrNil[AgentUsername](*params.Username)
	}
	err = validateVaultPath(pointer.GetString(params.VaultPath), pointer.GetString(params.Password))
	if err != nil {
		return nil, err
	}
	if params.Password != nil {
		row.Password = EncryptedStringOrNil[AgentPassword](*params.Password)
		if *params.Password != "" {
			row.VaultPath = nil
		}
	}
	if params.VaultPath != nil {
		row.VaultPath = pointer.ToStringOrNil(strings.Trim(*params.VaultPath, "/"))
		if row.VaultPath != nil {
			row.Password = nil
		}
	}
	if params.AgentPassword != nil {
		row.AgentPassword = EncryptedStringOrNil[AgentAgentPassword](*params.AgentPassword)
	}

	// Update ValkeyOptions fields
	if params.ValkeyOptions != nil {
		if params.ValkeyOptions.SSLCa != nil {
			row.ValkeyOptions.SSLCa = *params.ValkeyOptions.SSLCa
		}

		if params.ValkeyOptions.SSLCert != nil {
			row.ValkeyOptions.SSLCert = *params.ValkeyOptions.SSLCert
		}
		if params.ValkeyOptions.SSLKey != nil {
			row.ValkeyOptions.SSLKey = *params.ValkeyOptions.SSLKey
		}

		// Only the change that touches the key pair is validated: rows stored before this
		// validation existed may already hold half a pair, and validating the merged row on
		// every call would make them permanently un-editable, including back into a valid shape.
		if params.ValkeyOptions.SSLCert != nil || params.ValkeyOptions.SSLKey != nil {
			err = row.ValkeyOptions.Validate()
			if err != nil {
				return nil, err
			}
		}
	}

	// Update QANOptions fields
	if params.QANOptions != nil {
		if params.QANOptions.MaxQueryLength != nil {
			row.QANOptions.MaxQueryLength = *params.QANOptions.MaxQueryLength
		}

		if params.QANOptions.QueryExamplesDisabled != nil {
			row.QANOptions.QueryExamplesDisabled = *params.QANOptions.QueryExamplesDisabled
		}
		if params.QANOptions.CommentsParsingDisabled != nil {
			row.QANOptions.CommentsParsingDisabled = *params.QANOptions.CommentsParsingDisabled
		}
		if params.QANOptions.MaxQueryLogSize != nil {
			row.QANOptions.MaxQueryLogSize = *params.QANOptions.MaxQueryLogSize
		}
	}

	// Update AWSOptions fields
	if params.AWSOptions != nil {
		if params.AWSOptions.AWSAccessKey != nil {
			row.AWSOptions.AWSAccessKey = *params.AWSOptions.AWSAccessKey
		}
		if params.AWSOptions.AWSSecretKey != nil {
			row.AWSOptions.AWSSecretKey = *params.AWSOptions.AWSSecretKey
		}
		if params.AWSOptions.AWSRoleARN != nil {
			row.AWSOptions.AWSRoleARN = *params.AWSOptions.AWSRoleARN
		}
		if params.AWSOptions.RDSBasicMetricsDisabled != nil {
			row.AWSOptions.RDSBasicMetricsDisabled = *params.AWSOptions.RDSBasicMetricsDisabled
		}

		if params.AWSOptions.RDSEnhancedMetricsDisabled != nil {
			row.AWSOptions.RDSEnhancedMetricsDisabled = *params.AWSOptions.RDSEnhancedMetricsDisabled
		}
	}

	// Update AzureOptions fields
	if params.AzureOptions != nil {
		if params.AzureOptions.SubscriptionID != nil {
			row.AzureOptions.SubscriptionID = *params.AzureOptions.SubscriptionID
		}
		if params.AzureOptions.ClientID != nil {
			row.AzureOptions.ClientID = *params.AzureOptions.ClientID
		}

		if params.AzureOptions.ClientSecret != nil {
			row.AzureOptions.ClientSecret = *params.AzureOptions.ClientSecret
		}
		if params.AzureOptions.TenantID != nil {
			row.AzureOptions.TenantID = *params.AzureOptions.TenantID
		}
		if params.AzureOptions.ResourceGroup != nil {
			row.AzureOptions.ResourceGroup = *params.AzureOptions.ResourceGroup
		}
	}

	// Update MySQLOptions fields
	if params.MySQLOptions != nil {
		if params.MySQLOptions.TLSCa != nil {
			row.MySQLOptions.TLSCa = *params.MySQLOptions.TLSCa
		}

		if params.MySQLOptions.TLSCert != nil {
			row.MySQLOptions.TLSCert = *params.MySQLOptions.TLSCert
		}

		if params.MySQLOptions.TLSKey != nil {
			row.MySQLOptions.TLSKey = *params.MySQLOptions.TLSKey
		}
		if params.MySQLOptions.TableCountTablestatsGroupLimit != nil {
			row.MySQLOptions.TableCountTablestatsGroupLimit = *params.MySQLOptions.TableCountTablestatsGroupLimit
		}
		if params.MySQLOptions.ExtraDSNParams != nil {
			err = ValidateMySQLExtraDSNParams(*params.MySQLOptions.ExtraDSNParams)
			if err != nil {
				return nil, err
			}

			row.MySQLOptions.ExtraDSNParams = nil
			if len(*params.MySQLOptions.ExtraDSNParams) != 0 {
				row.MySQLOptions.ExtraDSNParams = *params.MySQLOptions.ExtraDSNParams
			}
		}
	}

	// Update PostgreSQLOptions fields
	if params.PostgreSQLOptions != nil {
		if params.PostgreSQLOptions.SSLCa != nil {
			row.PostgreSQLOptions.SSLCa = *params.PostgreSQLOptions.SSLCa
		}
		if params.PostgreSQLOptions.SSLCert != nil {
			row.PostgreSQLOptions.SSLCert = *params.PostgreSQLOptions.SSLCert
		}

		if params.PostgreSQLOptions.SSLKey != nil {
			row.PostgreSQLOptions.SSLKey = *params.PostgreSQLOptions.SSLKey
		}
		if params.PostgreSQLOptions.AutoDiscoveryLimit != nil {
			row.PostgreSQLOptions.AutoDiscoveryLimit = params.PostgreSQLOptions.AutoDiscoveryLimit
		}
		if params.PostgreSQLOptions.MaxExporterConnections != nil {
			row.PostgreSQLOptions.MaxExporterConnections = *params.PostgreSQLOptions.MaxExporterConnections
		}
	}

	// Update MongoDBOptions fields
	if params.MongoDBOptions != nil { //nolint:nestif
		if params.MongoDBOptions.TLSCertificateKey != nil {
			row.MongoDBOptions.TLSCertificateKey = *params.MongoDBOptions.TLSCertificateKey
		}
		if params.MongoDBOptions.TLSCertificateKeyFilePassword != nil {
			row.MongoDBOptions.TLSCertificateKeyFilePassword = *params.MongoDBOptions.TLSCertificateKeyFilePassword
		}
		if params.MongoDBOptions.TLSCa != nil {
			row.MongoDBOptions.TLSCa = *params.MongoDBOptions.TLSCa
		}

		if params.MongoDBOptions.AuthenticationMechanism != nil {
			row.MongoDBOptions.AuthenticationMechanism = *params.MongoDBOptions.AuthenticationMechanism
		}
		if params.MongoDBOptions.AuthenticationDatabase != nil {
			row.MongoDBOptions.AuthenticationDatabase = *params.MongoDBOptions.AuthenticationDatabase
		}

		if params.MongoDBOptions.StatsCollections != nil {
			row.MongoDBOptions.StatsCollections = params.MongoDBOptions.StatsCollections
		}

		if params.MongoDBOptions.CollectionsLimit != nil {
			row.MongoDBOptions.CollectionsLimit = *params.MongoDBOptions.CollectionsLimit
		}
		if params.MongoDBOptions.EnableAllCollectors != nil {
			row.MongoDBOptions.EnableAllCollectors = *params.MongoDBOptions.EnableAllCollectors
		}
		if params.MongoDBOptions.EnableDiagnosticDataHistograms != nil {
			row.MongoDBOptions.EnableDiagnosticDataHistograms = *params.MongoDBOptions.EnableDiagnosticDataHistograms
		}
	}

	// Update TLS fields
	if params.TLS != nil {
		row.TLS = *params.TLS
	}
	if params.TLSSkipVerify != nil {
		row.TLSSkipVerify = *params.TLSSkipVerify
	}

	// Update ListenPort for external exporter
	if params.ListenPort != nil {
		port := uint16(*params.ListenPort) //nolint:gosec
		row.ListenPort = &port
	}

	// Update LogLevel
	if params.LogLevel != nil {
		row.LogLevel = params.LogLevel
	}

	// RTA options
	row.RTAOptions.Merge(params.RTAOptions)

	err = row.AWSOptions.Validate()
	if err != nil {
		return nil, err
	}

	// Same gate as in CreateAgent, but only when this request sets a role ARN. An exporter saved
	// with a role before its pmm-agent was downgraded is withheld from the agent by the state
	// updater, and unrelated changes (disable, log level, labels) must still work on it.
	if params.AWSOptions != nil && pointer.GetString(params.AWSOptions.AWSRoleARN) != "" {
		err = PMMAgentSupported(q, pointer.GetString(row.PMMAgentID), "AWS IAM role assumption", PMMAgentMinVersionForAWSRoleARN)
		if err != nil {
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		}
	}

	err = row.validateVaultRefs(q.Context())
	if err != nil {
		return nil, err
	}
	if row.UsesVault() && (pointer.GetString(params.VaultPath) != "" || params.setsVaultRefs()) {
		err = PMMAgentSupported(q, pointer.GetString(row.PMMAgentID), VaultFunctionality, PMMAgentMinVersionForVault)
		if err != nil {
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		}
	}

	err = q.Update(row)
	if err != nil {
		return nil, err
	}

	return row, nil
}

// RemoveAgent removes Agent by ID.
func RemoveAgent(q *reform.Querier, id string, mode RemoveMode) (*Agent, error) { //nolint:unparam
	a, err := FindAgentByID(q, id)
	if err != nil {
		return nil, err
	}

	if id == PMMServerAgentID {
		return nil, status.Error(codes.PermissionDenied, "pmm-agent on PMM Server can't be removed.")
	}

	structs, err := q.SelectAllFrom(AgentTable, "WHERE pmm_agent_id = $1", id)
	if err != nil {
		return nil, fmt.Errorf("failed to select Agents: %w", err)
	}
	if len(structs) != 0 {
		switch mode {
		case RemoveRestrict:
			return nil, status.Errorf(codes.FailedPrecondition, "pmm-agent with ID %s has agents.", id)
		case RemoveCascade:
			for _, str := range structs {
				agentID := str.(*Agent).AgentID //nolint:forcetypeassert
				_, err = RemoveAgent(q, agentID, RemoveRestrict)
				if err != nil {
					return nil, err
				}
			}
		default:
			panic(fmt.Errorf("unhandled RemoveMode %v", mode))
		}
	}

	err = q.Delete(a)
	if err != nil {
		return nil, fmt.Errorf("failed to delete Agent: %w", err)
	}

	return a, nil
}

// updateExternalExporterParams updates RunsOnNodeID and PMMAgentID params
// for external exporter, is needed for push_metrics mode.
func updateExternalExporterParams(q *reform.Querier, row *Agent) error {
	// with push metrics, external exporter must have PMMAgent id without RunsOnNodeID
	if row.ExporterOptions.PushMetrics && row.PMMAgentID == nil {
		pmmAgent, err := FindPMMAgentsRunningOnNode(q, pointer.GetString(row.RunsOnNodeID))
		if err != nil {
			return err
		}
		switch len(pmmAgent) {
		case 0:
			return status.Errorf(codes.NotFound, "cannot find any pmm-agent by NodeID")
		case 1:
		default:
			return fmt.Errorf("exactly one pmm agent expected, but (%d) found", len(pmmAgent))
		}

		row.RunsOnNodeID = nil
		row.PMMAgentID = new(pmmAgent[0].AgentID)
	}
	// without push metrics, external exporter must have RunsOnNodeID without PMMAgentID
	if !row.ExporterOptions.PushMetrics && row.RunsOnNodeID == nil {
		pmmAgent, err := FindAgentByID(q, pointer.GetString(row.PMMAgentID))
		if err != nil {
			return err
		}
		row.RunsOnNodeID = pmmAgent.RunsOnNodeID
		row.PMMAgentID = nil
	}
	return nil
}

// NewConnectionID returns the ID a pmm-agent connection is persisted with in HA mode, see
// Agent.ConnectionID. It starts with the PMM_HA_NODE_ID of the replica holding the connection, so
// that a replica can tell which persisted connections are its own.
func NewConnectionID(haNodeID string) string {
	return haNodeID + "/" + uuid.NewString()
}

// ConnectionIDOwner returns the PMM_HA_NODE_ID of the replica a connection ID was made by. An ID
// made without one, by an earlier version, has no owner that can be told.
func ConnectionIDOwner(connectionID string) (string, bool) {
	owner, _, found := strings.Cut(connectionID, "/")
	return owner, found
}

// ResetHANodeConnections persists as disconnected the pmm-agent connections held by the replica
// with given PMM_HA_NODE_ID, and returns how many there were. The replica calls it when it starts,
// holding none yet: stopping without unregistering its agents, being OOM-killed or losing its
// Kubernetes node, leaves them persisted as connected, and IsConnected counts the connections of a
// replica that is a member of the cluster again.
func ResetHANodeConnections(q *reform.Querier, haNodeID string) (int64, error) {
	res, err := q.Exec(
		"UPDATE agents SET is_connected = false WHERE is_connected AND split_part(connection_id, '/', 1) = $1", haNodeID,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to reset the connections of HA node %s: %w", haNodeID, err)
	}

	return res.RowsAffected()
}

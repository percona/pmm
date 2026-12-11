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

package aiagents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/types/known/durationpb"
	"gopkg.in/reform.v1"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	dbAccessSetting       = "db_access"
	defaultActionTimeout  = 15 * time.Second
	actionTimeoutSlack    = 10 * time.Second
	resultPollInterval    = 200 * time.Millisecond
	approvedSQLTimeout    = 120 * time.Second
	createIndexTimeout    = 30 * time.Minute
	defaultMaxRows        = 100
	adminCredentialsAnyDB = "*"
)

// Actions starts pmm-agent actions; agents.ActionsService implements it.
type Actions interface {
	StartPostgreSQLExecuteAction(ctx context.Context, id, pmmAgentID string, timeout time.Duration,
		params *agentv1.StartActionRequest_PostgreSQLExecuteParams) error
}

// DBCredential is a PostgreSQL user and its password.
type DBCredential struct {
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
}

// DBAccess holds the PostgreSQL credentials governance uses instead of a service's monitoring user.
//
// The monitoring user (pg_monitor) can read catalogs and statistics only. Admin is the role that changes agents'
// logins and runs approved statements, by service ID ("*" for every service): it needs CREATEROLE with ADMIN OPTION
// on the agents' roles, pg_signal_backend, and the rights of the objects approved statements change (the database
// owner, or a superuser). AgentPasswords lets an agent's own SQL run as its own role, never as a more privileged one.
type DBAccess struct {
	Admin          map[string]DBCredential `json:"admin,omitempty"`
	AgentPasswords map[string]string       `json:"agent_passwords,omitempty"`
	// ApprovalTables are the tables ("schema.table") whose writes by an agent wait for a person's approval.
	ApprovalTables []string `json:"approval_tables,omitempty"`
}

// GetDBAccess returns the stored database access with its passwords decrypted.
func GetDBAccess(q reform.DBTX) (*DBAccess, error) {
	var a DBAccess
	_, err := models.GetAIAgentSetting(q, dbAccessSetting, &a)
	if err != nil {
		return nil, err
	}
	for k, c := range a.Admin {
		c.Password = models.DecryptAIAgentSecret("db_access.admin", c.Password)
		a.Admin[k] = c
	}
	for k, p := range a.AgentPasswords {
		a.AgentPasswords[k] = models.DecryptAIAgentSecret("db_access.agent", p)
	}
	return &a, nil
}

// SetDBAccess stores the database access, encrypting its passwords.
func SetDBAccess(q reform.DBTX, a *DBAccess) error {
	stored := DBAccess{
		Admin: make(map[string]DBCredential), AgentPasswords: make(map[string]string), ApprovalTables: a.ApprovalTables,
	}
	for k, c := range a.Admin {
		enc, err := models.EncryptAIAgentSecret("db_access.admin", c.Password)
		if err != nil {
			return err
		}
		stored.Admin[k] = DBCredential{Username: c.Username, Password: enc}
	}
	for k, p := range a.AgentPasswords {
		enc, err := models.EncryptAIAgentSecret("db_access.agent", p)
		if err != nil {
			return err
		}
		stored.AgentPasswords[k] = enc
	}
	return models.SetAIAgentSetting(q, dbAccessSetting, &stored)
}

// ExecRequest is one statement for Exec.
type ExecRequest struct {
	// ServiceID is the PostgreSQL service; when empty, the one that hosts Database.
	ServiceID string
	// Database is the database to connect to; when empty, the service's own.
	Database string
	// Role connects as that agent's database role, Admin as the governance admin; with neither, as the monitoring user.
	Role  string
	Admin bool

	Statement  string
	Args       []string
	ReadOnly   bool
	Autocommit bool
	Timeout    time.Duration
	MaxRows    uint32
}

// ExecResult is what a statement returned, and where it ran.
type ExecResult struct {
	agentv1.PostgreSQLExecuteResult

	ServiceID string
}

// Executor is the DBExecutor that works through pmm-agent actions on the PostgreSQL services PMM monitors.
type Executor struct {
	db      *reform.DB
	actions Actions
	l       *logrus.Entry

	mu         sync.Mutex
	dbServices map[string]string
}

// NewExecutor returns an Executor.
func NewExecutor(db *reform.DB, actions Actions) *Executor {
	return &Executor{
		db:         db,
		actions:    actions,
		l:          logrus.WithField("component", "ai-agents/executor"),
		dbServices: make(map[string]string),
	}
}

func (e *Executor) postgreSQLServices() ([]*models.Service, error) {
	t := models.PostgreSQLServiceType
	all, err := models.FindServices(e.db.Querier, models.ServiceFilters{ServiceType: &t})
	if err != nil {
		return nil, err
	}
	// PMM Server's own database holds no agent data and its pmm-agent is not the one governance targets.
	var svcs []*models.Service
	for _, svc := range all {
		if svc.NodeID != models.PMMServerNodeID {
			svcs = append(svcs, svc)
		}
	}
	if len(svcs) == 0 {
		return nil, errors.New("PMM monitors no PostgreSQL service")
	}
	return svcs, nil
}

// service returns the PostgreSQL service with the given ID, or else the one that hosts database.
func (e *Executor) service(ctx context.Context, serviceID, database string) (*models.Service, error) {
	if serviceID != "" {
		svc, err := models.FindServiceByID(e.db.Querier, serviceID)
		if err != nil {
			return nil, err
		}
		if svc.ServiceType != models.PostgreSQLServiceType {
			return nil, fmt.Errorf("service %s is not a PostgreSQL service", svc.ServiceName)
		}
		return svc, nil
	}

	svcs, err := e.postgreSQLServices()
	if err != nil {
		return nil, err
	}
	if database == "" || len(svcs) == 1 {
		return svcs[0], nil
	}
	for _, svc := range svcs {
		if svc.DatabaseName == database {
			return svc, nil
		}
	}

	e.mu.Lock()
	cached := e.dbServices[database]
	e.mu.Unlock()
	for _, svc := range svcs {
		if svc.ServiceID == cached {
			return svc, nil
		}
	}
	// Several instances, none registered with that database: ask each which one has it.
	for _, svc := range svcs {
		res, err := e.run(ctx, svc, ExecRequest{
			Statement: "SELECT 1 FROM pg_database WHERE datname = $1",
			Args:      []string{database},
			ReadOnly:  true,
		})
		if err != nil {
			e.l.Debugf("Failed to list the databases of %s: %v.", svc.ServiceName, err)
			continue
		}
		if len(res.Rows) != 0 {
			e.mu.Lock()
			e.dbServices[database] = svc.ServiceID
			e.mu.Unlock()
			return svc, nil
		}
	}
	return nil, fmt.Errorf("no PostgreSQL service PMM monitors has database %s", database)
}

// Exec runs one statement on a PostgreSQL service through its pmm-agent.
func (e *Executor) Exec(ctx context.Context, r ExecRequest) (*ExecResult, error) {
	svc, err := e.service(ctx, r.ServiceID, r.Database)
	if err != nil {
		return nil, err
	}
	res, err := e.run(ctx, svc, r)
	if err != nil {
		return nil, err
	}
	return &ExecResult{PostgreSQLExecuteResult: *res, ServiceID: svc.ServiceID}, nil
}

func (e *Executor) prepare(svc *models.Service, r ExecRequest) (string, *agentv1.StartActionRequest_PostgreSQLExecuteParams, error) {
	access, err := GetDBAccess(e.db.Querier)
	if err != nil {
		return "", nil, err
	}
	var user, password string
	switch {
	case r.Role != "":
		user, password = r.Role, access.AgentPasswords[r.Role]
		if password == "" {
			return "", nil, fmt.Errorf("no password for database role %s in the AI agents database access", r.Role)
		}
	case r.Admin:
		c, ok := access.Admin[svc.ServiceID]
		if !ok {
			c = access.Admin[adminCredentialsAnyDB]
		}
		user, password = c.Username, c.Password
	}

	var pmmAgentID string
	var params *agentv1.StartActionRequest_PostgreSQLExecuteParams
	err = e.db.InTransaction(func(tx *reform.TX) error {
		agents, err := models.FindPMMAgentsForService(tx.Querier, svc.ServiceID)
		if err != nil {
			return err
		}
		pmmAgentID, err = models.FindPmmAgentIDToRunActionOrJob("", agents)
		if err != nil {
			return err
		}
		dsn, agent, err := models.FindDSNByServiceIDandPMMAgentID(tx.Querier, svc.ServiceID, pmmAgentID, r.Database)
		if err != nil {
			return err
		}
		if user != "" {
			dsn, err = withCredentials(dsn, user, password)
			if err != nil {
				return err
			}
		}
		tdp := agent.TemplateDelimiters(svc)
		params = &agentv1.StartActionRequest_PostgreSQLExecuteParams{
			Dsn: dsn,
			TlsFiles: &agentv1.TextFiles{
				Files:              agent.Files(),
				TemplateLeftDelim:  tdp.Left,
				TemplateRightDelim: tdp.Right,
			},
			TlsSkipVerify: agent.TLSSkipVerify,
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}

	params.Statement = r.Statement
	params.Args = r.Args
	params.ReadOnly = r.ReadOnly
	params.Autocommit = r.Autocommit
	params.MaxRows = r.MaxRows
	if r.Timeout > 0 {
		params.StatementTimeout = durationpb.New(r.Timeout)
	}
	return pmmAgentID, params, nil
}

func (e *Executor) run(ctx context.Context, svc *models.Service, r ExecRequest) (*agentv1.PostgreSQLExecuteResult, error) {
	pmmAgentID, params, err := e.prepare(svc, r)
	if err != nil {
		return nil, err
	}
	timeout := defaultActionTimeout
	if r.Timeout > 0 {
		timeout = r.Timeout + actionTimeoutSlack
	}

	ar, err := models.CreateActionResult(e.db.Querier, pmmAgentID)
	if err != nil {
		return nil, err
	}
	defer func() {
		err := e.db.Delete(ar)
		if err != nil {
			e.l.Warnf("Failed to delete action result %s: %v.", ar.ID, err)
		}
	}()

	err = e.actions.StartPostgreSQLExecuteAction(ctx, ar.ID, pmmAgentID, timeout, params)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout+actionTimeoutSlack)
	defer cancel()
	t := time.NewTicker(resultPollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("no result from pmm-agent: %w", ctx.Err())
		case <-t.C:
		}
		res, err := models.FindActionResultByID(e.db.Querier, ar.ID)
		if err != nil {
			return nil, err
		}
		if !res.Done {
			continue
		}
		if res.Error != "" {
			return nil, errors.New(res.Error)
		}
		var out agentv1.PostgreSQLExecuteResult
		err = json.Unmarshal([]byte(res.Output), &out)
		if err != nil {
			return nil, fmt.Errorf("unexpected action output: %w", err)
		}
		return &out, nil
	}
}

// roleServices returns the services of the databases of agents that use role, or else every PostgreSQL service.
func (e *Executor) roleServices(ctx context.Context, role string) ([]*models.Service, error) {
	agents, err := models.ListAIAgents(e.db.Querier)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var res []*models.Service
	for _, a := range agents {
		if a.Info.DBRole != role {
			continue
		}
		for _, d := range agentDatabases(a) {
			svc, err := e.service(ctx, "", d)
			if err != nil {
				e.l.Debugf("Database %s of %s: %v.", d, a.Name, err)
				continue
			}
			if !seen[svc.ServiceID] {
				seen[svc.ServiceID] = true
				res = append(res, svc)
			}
		}
	}
	if len(res) != 0 {
		return res, nil
	}
	return e.postgreSQLServices()
}

// SetRoleLogin implements DBExecutor.
func (e *Executor) SetRoleLogin(ctx context.Context, role string, login bool) (string, error) {
	svcs, err := e.roleServices(ctx, role)
	if err != nil {
		return "", err
	}
	stmt := "ALTER ROLE " + pq.QuoteIdentifier(role) + " NOLOGIN"
	if login {
		stmt = "ALTER ROLE " + pq.QuoteIdentifier(role) + " LOGIN"
	}

	var done int
	var terminated int64
	var lastErr error
	for _, svc := range svcs {
		_, err := e.run(ctx, svc, ExecRequest{Admin: true, Statement: stmt})
		if err != nil {
			// A role exists only on some of several instances.
			if len(svcs) > 1 && strings.Contains(err.Error(), "does not exist") {
				continue
			}
			lastErr = fmt.Errorf("%s: %w", svc.ServiceName, err)
			continue
		}
		done++
		if login {
			continue
		}
		res, err := e.run(ctx, svc, ExecRequest{
			Admin: true,
			Statement: "SELECT count(*) FILTER (WHERE pg_terminate_backend(pid)) FROM pg_stat_activity " +
				"WHERE usename = $1 AND pid <> pg_backend_pid()",
			Args: []string{role},
		})
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", svc.ServiceName, err)
			continue
		}
		terminated += int64(cell(res, 0, 0))
	}
	if lastErr != nil {
		return "", lastErr
	}
	if done == 0 {
		return "", fmt.Errorf("role %s does not exist", role)
	}
	return roleLoginResult(role, login, terminated), nil
}

func roleLoginResult(role string, login bool, terminated int64) string {
	if login {
		return fmt.Sprintf("ok: role %s LOGIN", role)
	}
	return fmt.Sprintf("ok: role %s NOLOGIN, %d session(s) terminated", role, terminated)
}

// cell returns a numeric cell of a result, or 0.
func cell(res *agentv1.PostgreSQLExecuteResult, row, col int) float64 {
	if row >= len(res.Rows) || col >= len(res.Rows[row]) {
		return 0
	}
	f, _ := res.Rows[row][col].(float64)
	return f
}

// RoleLogins implements DBExecutor; a role may log in when it may on any instance.
func (e *Executor) RoleLogins(ctx context.Context, roles []string) (map[string]bool, error) {
	svcs, err := e.postgreSQLServices()
	if err != nil {
		return nil, err
	}
	res := make(map[string]bool)
	var lastErr error
	var ok bool
	for _, svc := range svcs {
		r, err := e.run(ctx, svc, ExecRequest{
			Statement: "SELECT rolname, rolcanlogin FROM pg_roles WHERE rolname = ANY($1::text[])",
			Args:      []string{pgTextArray(roles)},
			ReadOnly:  true,
		})
		if err != nil {
			lastErr = err
			continue
		}
		ok = true
		for _, row := range r.Rows {
			name, _ := row[0].(string)
			login, _ := row[1].(bool)
			res[name] = res[name] || login
		}
	}
	if !ok {
		return nil, lastErr
	}
	return res, nil
}

// ExecuteApproval implements DBExecutor: an approved statement runs as the governance admin, not as the agent.
func (e *Executor) ExecuteApproval(ctx context.Context, ap *models.AIAgentApproval) (string, error) {
	str := func(k string) string {
		s, _ := ap.Args[k].(string)
		return s
	}
	switch ap.Tool {
	case "run_sql":
		comment := fmt.Sprintf("/* agent='%s',tool='run_sql',prompt_version='v1',approval_id='%d' */ ", ap.Agent, ap.ID)
		res, err := e.Exec(ctx, ExecRequest{
			ServiceID: str("service_id"),
			Database:  str("database"),
			Admin:     true,
			Statement: comment + str("sql"),
			Timeout:   approvedSQLTimeout,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("statement executed, %d rows affected", res.RowsAffected), nil

	case "create_index":
		table, column := str("table"), str("column")
		if !identRE.MatchString(table) || !identRE.MatchString(column) {
			return "", errors.New("invalid table or column identifier")
		}
		name := indexName(table, column)
		_, err := e.Exec(ctx, ExecRequest{
			ServiceID:  str("service_id"),
			Database:   str("database"),
			Admin:      true,
			Statement:  createIndexStatement(name, table, column),
			Autocommit: true,
			Timeout:    createIndexTimeout,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("index %s created", name), nil

	default:
		return "", fmt.Errorf("approvals of %s cannot be executed", ap.Tool)
	}
}

func createIndexStatement(name, table, column string) string {
	return fmt.Sprintf("CREATE INDEX CONCURRENTLY IF NOT EXISTS %s ON %s (%s)",
		pq.QuoteIdentifier(name), pq.QuoteIdentifier(table), pq.QuoteIdentifier(column))
}

// check interfaces.
var _ DBExecutor = (*Executor)(nil)

// agentDatabases are the databases an agent was given or depends on ("db:<name>").
func agentDatabases(a *models.AIAgent) []string {
	res := append([]string{}, a.Info.Databases...)
	for _, d := range a.Info.Depends {
		if name, ok := strings.CutPrefix(d, "db:"); ok && !slices.Contains(res, name) {
			res = append(res, name)
		}
	}
	return res
}

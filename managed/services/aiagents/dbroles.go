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
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/percona/pmm/managed/models"
)

const (
	severityCritical = "critical"
	severityWarning  = "warning"
	severityInfo     = "info"

	roleUsageDays     = 7
	maxRoleStatements = 20
	ownedListed       = 5
)

// RoleGrant is a privilege set the role holds on an object: a table, "schema <name>" or "role <name>" (membership).
type RoleGrant struct {
	Object     string   `json:"object"`
	Privileges []string `json:"privileges"`
}

// RoleUse is what the agent's SQL did to an object.
type RoleUse struct {
	Object   string   `json:"object"`
	Commands []string `json:"commands"`
}

// RoleFinding is something to fix in an agent's role, with the statement that fixes it when PMM may run one.
type RoleFinding struct {
	Severity string `json:"severity"`
	Text     string `json:"text"`
	FixSQL   string `json:"fix_sql"`
}

// RoleFacts is what PostgreSQL says about an agent's role.
type RoleFacts struct {
	ServiceName string
	Exists      bool
	CanLogin    bool
	Superuser   bool
	BypassRLS   bool
	CreateRole  bool
	CreateDB    bool
	Grants      []RoleGrant
	Owned       []string
}

// roleInspector is what the database roles view needs from the DBExecutor.
type roleInspector interface {
	InspectRole(ctx context.Context, role, database string) (*RoleFacts, error)
	ApplyRoleStatements(ctx context.Context, role, database string, statements []string) ([]string, error)
}

// Privileges that let an agent change data or schema; unused, they are a warning rather than a note.
var writePrivileges = []string{"INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"}

// Predefined roles whose membership grants far more than one agent needs.
var riskyMemberships = map[string]string{
	"pg_write_all_data":         severityCritical,
	"pg_execute_server_program": severityCritical,
	"pg_write_server_files":     severityCritical,
	"pg_read_server_files":      severityCritical,
	"pg_read_all_data":          severityWarning,
	"pg_signal_backend":         severityWarning,
}

// systemCatalog tells PostgreSQL's catalogs and views from the tables an agent is granted.
func systemCatalog(table string) bool {
	t := strings.ToLower(table)
	schema, name, ok := strings.Cut(t, ".")
	if !ok {
		name = t
	}
	return schema == "information_schema" || schema == "pg_catalog" || strings.HasPrefix(schema, "pg_") ||
		strings.HasPrefix(name, "pg_")
}

// usedObjects reads which tables statements touched and how, for comparing with the role's grants.
func usedObjects(statements []string) []RoleUse {
	byObject := map[string][]string{}
	for _, st := range statements {
		for _, u := range sqlTables(st) {
			if systemCatalog(u.Table) {
				continue
			}
			byObject[u.Table] = addUnique(byObject[u.Table], u.Command)
		}
	}
	res := make([]RoleUse, 0, len(byObject))
	for obj, cmds := range byObject {
		sort.Strings(cmds)
		res = append(res, RoleUse{Object: obj, Commands: cmds})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Object < res[j].Object })
	return res
}

// usedOn returns the commands used on a granted table; an unqualified use matches any schema's table of that name.
func usedOn(used []RoleUse, object string) []string {
	var res []string
	for _, u := range used {
		if tableMatches(u.Object, object) {
			res = addUnique(res, u.Commands...)
		}
	}
	return res
}

func quoteObject(object string) string {
	parts := strings.Split(object, ".")
	for i, p := range parts {
		parts[i] = pq.QuoteIdentifier(p)
	}
	return strings.Join(parts, ".")
}

// roleFindings compares what the role may do with what the agent did in the last week.
func roleFindings(role string, f *RoleFacts, used []RoleUse, blocked bool) []RoleFinding {
	res := []RoleFinding{}
	q := pq.QuoteIdentifier(role)
	if f.Superuser {
		res = append(res, RoleFinding{severityCritical, "The role is a superuser: it can read, change and drop anything.", "ALTER ROLE " + q + " NOSUPERUSER"})
	}
	if f.BypassRLS {
		res = append(res, RoleFinding{severityCritical, "The role bypasses row-level security.", "ALTER ROLE " + q + " NOBYPASSRLS"})
	}
	if blocked && f.CanLogin {
		res = append(res, RoleFinding{severityWarning, "The agent is blocked, but its role can still log in.", "ALTER ROLE " + q + " NOLOGIN"})
	}
	if f.CreateRole {
		res = append(res, RoleFinding{Severity: severityWarning, Text: "The role can create roles (CREATEROLE); remove it with ALTER ROLE ... NOCREATEROLE."})
	}
	if f.CreateDB {
		res = append(res, RoleFinding{Severity: severityInfo, Text: "The role can create databases (CREATEDB)."})
	}
	if len(f.Owned) > 0 {
		owned := strings.Join(first(f.Owned, ownedListed), ", ")
		res = append(res, RoleFinding{
			Severity: severityWarning,
			Text:     fmt.Sprintf("The role owns %d table(s) (%s), so it can alter or drop them whatever it is granted.", len(f.Owned), owned),
		})
	}
	for _, g := range f.Grants {
		switch {
		case strings.HasPrefix(g.Object, "role "):
			member := strings.TrimPrefix(g.Object, "role ")
			sev, risky := riskyMemberships[member]
			if !risky {
				sev = severityInfo
			}
			res = append(res, RoleFinding{
				sev, fmt.Sprintf("The role is a member of %s and has all of its privileges.", member),
				"REVOKE " + pq.QuoteIdentifier(member) + " FROM " + q,
			})
		case strings.HasPrefix(g.Object, "schema "):
			schema := strings.TrimPrefix(g.Object, "schema ")
			if slices.Contains(g.Privileges, "CREATE") {
				res = append(res, RoleFinding{
					severityWarning, fmt.Sprintf("The role can create objects in schema %s.", schema),
					"REVOKE CREATE ON SCHEMA " + pq.QuoteIdentifier(schema) + " FROM " + q,
				})
			}
		default:
			usedCmds := usedOn(used, g.Object)
			var unused []string
			sev := severityInfo
			for _, p := range g.Privileges {
				if slices.Contains(usedCmds, p) {
					continue
				}
				unused = append(unused, p)
				if slices.Contains(writePrivileges, p) {
					sev = severityWarning
				}
			}
			if len(unused) == 0 {
				continue
			}
			res = append(res, RoleFinding{
				sev,
				fmt.Sprintf("%s on %s is granted but was not used in the last %d days.", strings.Join(unused, ", "), g.Object, roleUsageDays),
				"REVOKE " + strings.Join(unused, ", ") + " ON " + quoteObject(g.Object) + " FROM " + q,
			})
		}
	}
	order := map[string]int{severityCritical: 0, severityWarning: 1, severityInfo: 2} //nolint:mnd
	sort.SliceStable(res, func(i, j int) bool { return order[res[i].Severity] < order[res[j].Severity] })
	return res
}

func first(l []string, n int) []string {
	if len(l) > n {
		return l[:n]
	}
	return l
}

const sqlIdent = `(?:"[^"]{1,63}"|[A-Za-z_][A-Za-z0-9_$]{0,62})`

const tablePrivilege = `(?:SELECT|INSERT|UPDATE|DELETE|TRUNCATE|REFERENCES|TRIGGER)`

var (
	revokeTableRE = regexp.MustCompile(`(?i)^REVOKE\s+(ALL(?:\s+PRIVILEGES)?|` + tablePrivilege + `(?:\s*,\s*` + tablePrivilege + `)*)\s+ON\s+(?:TABLE\s+)?` +
		sqlIdent + `(?:\.` + sqlIdent + `)?\s+FROM\s+(` + sqlIdent + `)$`)
	revokeSchemaRE = regexp.MustCompile(`(?i)^REVOKE\s+(?:ALL(?:\s+PRIVILEGES)?|CREATE|USAGE|CREATE\s*,\s*USAGE|USAGE\s*,\s*CREATE)\s+ON\s+SCHEMA\s+` +
		sqlIdent + `\s+FROM\s+(` + sqlIdent + `)$`)
	revokeRoleRE = regexp.MustCompile(`(?i)^REVOKE\s+` + sqlIdent + `\s+FROM\s+(` + sqlIdent + `)$`)
	alterRoleRE  = regexp.MustCompile(`(?i)^ALTER\s+ROLE\s+(` + sqlIdent + `)\s+(?:WITH\s+)?(?:NOLOGIN|NOSUPERUSER|NOBYPASSRLS)$`)
)

func unquoteIdent(s string) string {
	if strings.HasPrefix(s, `"`) {
		return strings.Trim(s, `"`)
	}
	return strings.ToLower(s)
}

// allowedRoleStatement checks that a statement only takes privileges away from the agent's own role: REVOKE on its
// tables, schemas or memberships, or ALTER ROLE ... NOLOGIN, NOSUPERUSER or NOBYPASSRLS. It returns the statement
// without surrounding space and a final semicolon.
func allowedRoleStatement(statement, role string) (string, error) {
	st := strings.TrimSpace(statement)
	st = strings.TrimSpace(strings.TrimSuffix(st, ";"))
	if strings.ContainsAny(st, ";\x00") || strings.Contains(st, "--") || strings.Contains(st, "/*") {
		return "", errors.New("only one statement, without comments")
	}
	st = strings.Join(strings.Fields(st), " ")
	for _, re := range []*regexp.Regexp{revokeTableRE, revokeSchemaRE, revokeRoleRE, alterRoleRE} {
		m := re.FindStringSubmatch(st)
		if m == nil {
			continue
		}
		if unquoteIdent(m[len(m)-1]) != role {
			return "", fmt.Errorf("the statement must change role %s only", role)
		}
		return st, nil
	}
	return "", errors.New("only REVOKE ... FROM the agent's role and ALTER ROLE ... NOLOGIN, NOSUPERUSER or NOBYPASSRLS are allowed")
}

// DBRole is the database roles view of one agent.
type DBRole struct {
	Agent       string        `json:"agent"`
	Role        string        `json:"role"`
	Database    string        `json:"database"`
	ServiceName string        `json:"service_name"`
	CanLogin    bool          `json:"can_login"`
	Superuser   bool          `json:"superuser"`
	BypassRLS   bool          `json:"bypass_rls"`
	Grants      []RoleGrant   `json:"grants"`
	Used        []RoleUse     `json:"used"`
	Findings    []RoleFinding `json:"findings"`
	CheckedAt   string        `json:"checked_at"`
	Error       *string       `json:"error"`
}

const qanAgentStatementsSQL = `
SELECT labels.value[indexOf(labels.key, 'agent')] AS agent, any(fingerprint) AS statement
FROM pmm.metrics
WHERE period_start >= fromUnixTimestamp({from}) AND has(labels.key, 'agent')
GROUP BY agent, queryid
LIMIT 20000`

// agentStatements returns the SQL each agent ran in the last days: QAN fingerprints and what PMM's tools ran.
func (s *Service) agentStatements(ctx context.Context, days int) map[string][]string {
	from := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	res := map[string][]string{}
	rows, err := queryClickHouse(ctx, s.qan, strings.ReplaceAll(qanAgentStatementsSQL, "{from}", strconv.FormatInt(from.Unix(), 10)))
	if err != nil {
		s.l.Warnf("Role usage without QAN: %v.", err)
	}
	for _, r := range rows {
		agent := unquoteValue(r.str("agent"))
		res[agent] = append(res[agent], r.str("statement"))
	}
	for _, e := range s.auditSince(from) {
		if e.Action == "mcp.call" && e.Tool == "run_sql" && e.Result == "ok" {
			if a, ok := dataActionFromAudit(e, nil); ok {
				res[e.Agent] = append(res[e.Agent], a.Statement)
			}
		}
	}
	return res
}

func (s *Service) roleInspector() (roleInspector, error) { //nolint:ireturn
	ri, ok := s.dbExecutor().(roleInspector)
	if !ok {
		return nil, errors.New("no database executor is set up")
	}
	return ri, nil
}

// DBRoles reviews the database role of every registered agent that has one.
func (s *Service) DBRoles(ctx context.Context) ([]DBRole, error) {
	agents, err := models.ListAIAgents(s.db.Querier)
	if err != nil {
		return nil, err
	}
	statements := s.agentStatements(ctx, roleUsageDays)
	ri, riErr := s.roleInspector()
	out := []DBRole{}
	for _, a := range agents {
		if a.Info.DBRole == "" {
			continue
		}
		used := usedObjects(statements[a.Name])
		v := DBRole{
			Agent: a.Name, Role: a.Info.DBRole, Database: agentDatabase(a), Grants: []RoleGrant{},
			Used: qualifyUses(used, nil), Findings: []RoleFinding{}, CheckedAt: rfc3339(time.Now()),
		}
		var f *RoleFacts
		err := riErr
		if err == nil {
			f, err = ri.InspectRole(ctx, a.Info.DBRole, v.Database)
		}
		switch {
		case err != nil:
			msg := truncate(firstLine(err.Error()), errorDetailMax)
			v.Error = &msg
		case !f.Exists:
			msg := "role " + a.Info.DBRole + " does not exist"
			v.Error = &msg
			v.ServiceName = f.ServiceName
		default:
			v.ServiceName, v.CanLogin, v.Superuser, v.BypassRLS = f.ServiceName, f.CanLogin, f.Superuser, f.BypassRLS
			v.Used = qualifyUses(used, f)
			if f.Grants != nil {
				v.Grants = f.Grants
			}
			v.Findings = roleFindings(a.Info.DBRole, f, v.Used, a.Blocked)
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) dbRoles(w http.ResponseWriter, r *http.Request, _ []string) {
	res, err := s.DBRoles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": res})
}

// applyDBRole runs reviewed fixes on an agent's role; every statement must pass the allow-list before any runs.
func (s *Service) applyDBRole(w http.ResponseWriter, r *http.Request, p []string) {
	a := s.agentOr404(w, p[0])
	if a == nil {
		return
	}
	if a.Info.DBRole == "" {
		writeError(w, http.StatusConflict, "agent "+a.Name+" has no database role")
		return
	}
	var body struct {
		Statements []string `json:"statements"`
	}
	err := readJSON(r, &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(body.Statements) == 0 || len(body.Statements) > maxRoleStatements {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("statements: 1 to %d statements", maxRoleStatements))
		return
	}
	stmts := make([]string, 0, len(body.Statements))
	for i, st := range body.Statements {
		ok, err := allowedRoleStatement(st, a.Info.DBRole)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("statements[%d]: %v", i, err))
			return
		}
		stmts = append(stmts, ok)
	}
	actor := s.actor(r)
	ri, err := s.roleInspector()
	applied := []string{}
	if err == nil {
		applied, err = ri.ApplyRoleStatements(r.Context(), a.Info.DBRole, agentDatabase(a), stmts)
	}
	detail := map[string]any{"role": a.Info.DBRole, "statements": stmts, "applied": applied}
	if err != nil {
		detail["error"] = truncate(firstLine(err.Error()), errorDetailMax)
		s.audit(actor, a.Name, "dbrole.change", "", "failed", detail) //nolint:contextcheck
		writeJSON(w, http.StatusBadGateway, map[string]any{"applied": nonNilList(applied), "detail": detail["error"]})
		return
	}
	s.audit(actor, a.Name, "dbrole.change", "", "ok", detail) //nolint:contextcheck
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})
}

const roleFactsSQL = `SELECT rolcanlogin, rolsuper, rolbypassrls, rolcreaterole, rolcreatedb FROM pg_roles WHERE rolname = $1`

const roleGrantsSQL = `WITH r AS (SELECT oid FROM pg_roles WHERE rolname = $1)
SELECT n.nspname || '.' || c.relname AS object, string_agg(DISTINCT a.privilege_type, ',' ORDER BY a.privilege_type)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace CROSS JOIN LATERAL aclexplode(c.relacl) a
WHERE a.grantee = (SELECT oid FROM r) AND c.relkind IN ('r', 'v', 'm', 'p', 'f')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
GROUP BY 1
UNION ALL
SELECT 'schema ' || n.nspname, string_agg(DISTINCT a.privilege_type, ',' ORDER BY a.privilege_type)
FROM pg_namespace n CROSS JOIN LATERAL aclexplode(n.nspacl) a
WHERE a.grantee = (SELECT oid FROM r) AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
GROUP BY 1
UNION ALL
SELECT 'role ' || g.rolname, 'MEMBER' FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid
WHERE m.member = (SELECT oid FROM r)
ORDER BY 1`

const roleOwnedSQL = `SELECT n.nspname || '.' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relowner = (SELECT oid FROM pg_roles WHERE rolname = $1) AND c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema') ORDER BY 1 LIMIT 100`

func cellBool(row []any, i int) bool {
	if i >= len(row) {
		return false
	}
	b, _ := row[i].(bool)
	return b
}

func cellStr(row []any, i int) string {
	if i >= len(row) {
		return ""
	}
	s, _ := row[i].(string)
	return s
}

// InspectRole implements roleInspector: catalogs are readable by the monitoring user, so no admin is needed.
func (e *Executor) InspectRole(ctx context.Context, role, database string) (*RoleFacts, error) {
	svc, err := e.service(ctx, "", database)
	if err != nil {
		return nil, err
	}
	access, err := GetDBAccess(e.db.Querier)
	if err != nil {
		return nil, err
	}
	_, admin := access.Admin[svc.ServiceID]
	if !admin {
		_, admin = access.Admin[adminCredentialsAnyDB]
	}
	f := &RoleFacts{ServiceName: svc.ServiceName}
	run := func(stmt string) (*ExecResult, error) {
		return e.Exec(ctx, ExecRequest{
			ServiceID: svc.ServiceID, Database: database, Statement: stmt, Args: []string{role}, ReadOnly: true, Admin: admin,
		})
	}
	res, err := run(roleFactsSQL)
	if err != nil {
		return nil, inspectError(err, admin, svc.ServiceName, svc.ServiceID, database)
	}
	if len(res.Rows) == 0 {
		return f, nil
	}
	row := res.Rows[0]
	f.Exists = true
	f.CanLogin, f.Superuser, f.BypassRLS, f.CreateRole, f.CreateDB = cellBool(row, 0), cellBool(row, 1), cellBool(row, 2), cellBool(row, 3), cellBool(row, 4) //nolint:mnd
	res, err = run(roleGrantsSQL)
	if err != nil {
		return nil, err
	}
	for _, row := range res.Rows {
		f.Grants = append(f.Grants, RoleGrant{Object: cellStr(row, 0), Privileges: strings.Split(cellStr(row, 1), ",")})
	}
	res, err = run(roleOwnedSQL)
	if err != nil {
		return nil, err
	}
	for _, row := range res.Rows {
		f.Owned = append(f.Owned, cellStr(row, 0))
	}
	return f, nil
}

// inspectError says which connection to add when the monitoring user may not read the agent's database.
func inspectError(err error, admin bool, serviceName, serviceID, database string) error {
	if admin || !strings.Contains(err.Error(), "permission denied") {
		return err
	}
	return fmt.Errorf("PMM's monitoring user of %s may not connect to database %s, and no admin connection is set for "+
		"that service: add one for service %s (or *) in AI > Settings > Database access: %w", serviceName, database, serviceID, err)
}

// qualifyUses names each table the agent used with its schema: the one of the role's grants or owned tables with that
// name, else public, PostgreSQL's default.
func qualifyUses(used []RoleUse, f *RoleFacts) []RoleUse {
	known := map[string][]string{}
	add := func(object string) {
		if schema, table, ok := strings.Cut(object, "."); ok && !strings.Contains(object, " ") {
			known[strings.ToLower(table)] = addUnique(known[strings.ToLower(table)], schema+"."+table)
		}
	}
	if f != nil {
		for _, g := range f.Grants {
			add(g.Object)
		}
		for _, o := range f.Owned {
			add(o)
		}
	}
	byObject := map[string][]string{}
	for _, u := range used {
		obj := u.Object
		if !strings.Contains(obj, ".") {
			if k := known[strings.ToLower(obj)]; len(k) == 1 {
				obj = k[0]
			} else {
				obj = "public." + obj
			}
		}
		byObject[obj] = addUnique(byObject[obj], u.Commands...)
	}
	res := make([]RoleUse, 0, len(byObject))
	for obj, cmds := range byObject {
		sort.Strings(cmds)
		res = append(res, RoleUse{Object: obj, Commands: cmds})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Object < res[j].Object })
	return res
}

// ApplyRoleStatements implements roleInspector: it runs the statements as the governance admin, stopping at the first
// that fails, and returns those that ran.
func (e *Executor) ApplyRoleStatements(ctx context.Context, _, database string, statements []string) ([]string, error) {
	applied := []string{}
	for _, st := range statements {
		_, err := e.Exec(ctx, ExecRequest{Database: database, Admin: true, Statement: st})
		if err != nil {
			return applied, fmt.Errorf("%s: %w", st, err)
		}
		applied = append(applied, st)
	}
	return applied, nil
}

var _ roleInspector = (*Executor)(nil)

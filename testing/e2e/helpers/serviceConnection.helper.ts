import { FrameworkService, frameworkServices, mongo, mysql, psql } from '@helpers/frameworkServices.helper';
import Credentials from '@helpers/credentials.helper';

export interface DatabaseUser {
  database?: string;
  password: string;
  username: string;
}

export const testDatabase = 'pmm_connection_test';
export const testUser = {
  agentPassword: 'Pmm9Agent_Test4',
  database: testDatabase,
  password: 'Pmm9Conn_Test4',
  username: 'pmm_connection_test',
};

interface DatabaseConnection extends FrameworkService {
  createUser: (container: string, credentials: Credentials, user?: DatabaseUser) => string;
  dropUser: (container: string, credentials: Credentials, user?: DatabaseUser) => string;
  hasDatabase?: boolean;
  original: (credentials: Credentials) => { agentPassword?: string; password: string; username: string };
}

// ProxySQL keeps its admin users in one variable, which SQLite-backed admin SQL edits in place.
const proxysqlAdmin = (container: string, { proxysql }: Credentials, sql: string) =>
  `docker exec -e MYSQL_PWD='${proxysql.password}' ${container} mysql -u${proxysql.username} -h127.0.0.1 -P6032 -e "UPDATE global_variables SET ${sql} WHERE variable_name = 'admin-admin_credentials'; LOAD ADMIN VARIABLES TO RUNTIME;"`;
const proxysqlUser = ({ password, username }: DatabaseUser) => `;${username}:${password}`;
const valkeyCli = (container: string, { valkey }: Credentials, command: string) =>
  `docker exec ${container} valkey-cli -a '${valkey.password}' --no-auth-warning ${command}`;
export const serviceConnections: DatabaseConnection[] = [
  {
    ...frameworkServices.pdpgsql,
    createUser: (container, _credentials, { database, password, username } = testUser) =>
      psql(
        container,
        `CREATE ROLE ${username} LOGIN PASSWORD '${password}' IN ROLE pg_monitor`,
        ...(database ? [`CREATE DATABASE ${database}`] : []),
      ),
    dropUser: (container, _credentials, { database, username } = testUser) =>
      psql(
        container,
        ...(database ? [`DROP DATABASE IF EXISTS ${database} WITH (FORCE)`] : []),
        `DROP ROLE IF EXISTS ${username}`,
      ),
    hasDatabase: true,
    original: ({ pdpgsql }) => pdpgsql,
  },
  {
    ...frameworkServices.ps,
    createUser: (container, credentials, { password, username } = testUser) =>
      mysql(
        container,
        credentials,
        `CREATE USER IF NOT EXISTS '${username}'@'%' IDENTIFIED BY '${password}'; GRANT SELECT, PROCESS, REPLICATION CLIENT, RELOAD, BACKUP_ADMIN ON *.* TO '${username}'@'%';`,
      ),
    dropUser: (container, credentials, { username } = testUser) =>
      mysql(container, credentials, `DROP USER IF EXISTS '${username}'@'%';`),
    original: ({ perconaServer }) => perconaServer.ps_84,
  },
  {
    ...frameworkServices.psmdb,
    createUser: (container, credentials, { password, username } = testUser) =>
      mongo(
        container,
        credentials,
        `db.getSiblingDB("admin").createUser({ user: "${username}", pwd: "${password}", roles: [{ role: "clusterMonitor", db: "admin" }, { role: "read", db: "local" }] })`,
      ),
    dropUser: (container, credentials, { username } = testUser) =>
      mongo(
        container,
        credentials,
        `const admin = db.getSiblingDB("admin"); if (admin.getUser("${username}")) admin.dropUser("${username}")`,
      ),
    original: ({ psmdb }) => psmdb,
  },
  {
    ...frameworkServices.valkey,
    createUser: (container, credentials, { password, username } = testUser) =>
      valkeyCli(container, credentials, `ACL SETUSER ${username} on '>${password}' '~*' '&*' '+@all'`),
    dropUser: (container, credentials, { username } = testUser) =>
      valkeyCli(container, credentials, `ACL DELUSER ${username}`),
    original: ({ valkey }) => valkey,
  },
  {
    ...frameworkServices.proxysql,
    createUser: (container, credentials, user = testUser) =>
      proxysqlAdmin(container, credentials, `variable_value = variable_value || '${proxysqlUser(user)}'`),
    dropUser: (container, credentials, user = testUser) =>
      proxysqlAdmin(
        container,
        credentials,
        `variable_value = replace(variable_value, '${proxysqlUser(user)}', '')`,
      ),
    original: ({ proxysql }) => proxysql,
  },
];

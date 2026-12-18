import { type Dump, DumpStatus } from 'types/dump.types';
import {
  BlockedStatus,
  QueryData,
  RawQueryData,
  RealtimeSession,
  RealtimeSessionStatus,
} from 'types/rta.types';
import {
  BaseService,
  ListServicesResponse,
  ManagedService,
  ManagedServicesResponse,
  ManagedServiceType,
  MySqlService,
  ServiceType,
  ServiceStatus,
  VersionedService,
} from 'types/services.types';
import { OrgRole, User } from 'types/user.types';

export const TEST_USER_ADMIN: User = {
  id: 1,
  login: 'admin',
  name: 'admin',
  isAuthorized: true,
  isViewer: true,
  isEditor: true,
  isPMMAdmin: true,
  orgId: 1,
  orgRole: OrgRole.Admin,
  orgs: [],
  preferences: { timezone: 'UTC' },
  info: {
    userId: 0,
    productTourCompleted: false,
    alertingTourCompleted: false,
    snoozedAt: null,
    snoozeCount: 0,
    snoozedPmmVersion: '',
  },
};

export const TEST_USER_EDITOR: User = {
  ...TEST_USER_ADMIN,
  id: 2,
  login: 'editor',
  name: 'editor',
  isPMMAdmin: false,
  orgId: 1,
  orgRole: OrgRole.Editor,
  info: {
    ...TEST_USER_ADMIN.info,
    userId: 2,
  },
};

export const TEST_USER_VIEWER: User = {
  ...TEST_USER_ADMIN,
  id: 3,
  login: 'viewer',
  name: 'viewer',
  isEditor: false,
  isPMMAdmin: false,
  orgRole: OrgRole.Viewer,
  info: {
    ...TEST_USER_ADMIN.info,
    userId: 3,
  },
};

// A Grafana server admin whose org role is lower: pmm-managed accepts them as admins.
export const TEST_USER_GRAFANA_ADMIN: User = {
  ...TEST_USER_EDITOR,
  id: 4,
  login: 'grafana-admin',
  name: 'grafana-admin',
  orgRole: OrgRole.Viewer,
  isPMMAdmin: true,
  info: {
    ...TEST_USER_EDITOR.info,
    userId: 4,
  },
};

export const TEST_SERVICE: BaseService = {
  serviceId: 'service-1',
  serviceName: 'Service 1',
  nodeId: 'node-1',
  environment: 'production',
  cluster: 'cluster-1',
  replicationSet: 'replication-set-1',
  customLabels: {},
};

// Managed services response format (from /v1/management/services API)
export const TEST_MANAGED_SERVICES: ManagedServicesResponse = {
  services: [],
};

export const TEST_MANAGED_SERVICE: ManagedService = {
  serviceId: 'service-1',
  serviceType: ManagedServiceType.mysql,
  serviceName: 'Service 1',
  databaseName: '',
  nodeId: 'node-1',
  nodeName: 'Node 1',
  environment: 'production',
  cluster: 'cluster-1',
  replicationSet: 'replication-set-1',
  customLabels: {},
  externalGroup: '',
  address: '127.0.0.1',
  port: 3306,
  socket: '',
  version: '8.0.0',
  status: ServiceStatus.up,
  agents: [],
  labels: {},
};

export const TEST_VERSIONED_MONGO_SERVICE: VersionedService = {
  serviceId: 'service-1',
  serviceName: 'Service 1',
  nodeId: 'node-1',
  environment: 'production',
  cluster: 'cluster-1',
  replicationSet: 'replication-set-1',
  customLabels: {},
  address: '127.0.0.1',
  port: 27017,
  socket: '',
  version: '8.0.0',
};

export const TEST_MANAGED_SERVICES_WITH_ONE_MYSQL: ManagedServicesResponse = {
  services: [TEST_MANAGED_SERVICE],
};

// Inventory services response format (from /v1/inventory/services API)
export const TEST_SERVICES: ListServicesResponse = {
  mysql: [],
  mongodb: [],
  postgresql: [],
  proxysql: [],
  haproxy: [],
  external: [],
  valkey: [],
};

export const TEST_SERVICES_WITH_ONE_MYSQL: ListServicesResponse = {
  ...TEST_SERVICES,
  mysql: [TEST_SERVICE as MySqlService],
};

export const TEST_VERSIONED_MYSQL_SERVICE: VersionedService = {
  ...TEST_VERSIONED_MONGO_SERVICE,
  serviceId: 'service-2',
  serviceName: 'Service 2',
  cluster: 'cluster-2',
  port: 3306,
  version: '8.0.42',
};

export const TEST_REAL_TIME_SESSION: RealtimeSession = {
  serviceId: 'service-1',
  serviceName: 'Service 1',
  serviceType: ServiceType.mongodb,
  clusterName: 'cluster-1',
  startTime: '2021-01-01T00:00:00Z',
  status: RealtimeSessionStatus.unspecified,
};

export const TEST_REAL_TIME_SESSION_2: RealtimeSession = {
  serviceId: 'service-2',
  serviceName: 'Service 2',
  serviceType: ServiceType.mongodb,
  clusterName: 'cluster-2',
  startTime: '2021-01-01T00:00:00Z',
  status: RealtimeSessionStatus.unspecified,
};

export const TEST_REAL_TIME_SESSION_MYSQL: RealtimeSession = {
  serviceId: 'service-3',
  serviceName: 'Service 3',
  serviceType: ServiceType.mysql,
  clusterName: 'cluster-3',
  startTime: '2021-01-01T00:00:00Z',
  status: RealtimeSessionStatus.unspecified,
};

export const TEST_MONGO_DB_QUERY_DATA: QueryData = {
  serviceId: 'service-1',
  serviceName: 'Service 1',
  queryId: 'query-1',
  queryText: '{ find: "mycollection", filter: { status: "active" } }',
  queryCollectTime: '2021-01-01T00:00:00Z',
  clientAddress: '127.0.0.1',
  queryRawJson: '{ find: "mycollection", filter: { status: "active" } }',
  mongoDbPayload: {
    dbInstanceAddress: '127.0.0.1',
    clientAppName: 'client-app-name',
    databaseName: 'database-name',
    operationStartTime: '2021-01-01T00:00:00Z',
    planSummary: 'plan-summary',
    operation: 'operation',
    username: 'username',
  },
};

// Same service as TEST_REAL_TIME_SESSION_MYSQL, which the overview tests select.
export const TEST_MYSQL_QUERY_DATA: QueryData = {
  serviceId: 'service-3',
  serviceName: 'Service 3',
  queryId: 'query-2',
  queryText: 'SELECT * FROM my_table WHERE status = "active"',
  queryCollectTime: '2021-01-01T00:00:00Z',
  clientAddress: '127.0.0.1',
  queryRawJson: '{"current_statement": "SELECT * FROM my_table"}',
  mySqlPayload: {
    dbInstanceAddress: '127.0.0.1',
    programName: 'mysql',
    databaseName: 'database-name',
    command: 'Query',
    state: 'Sending data',
    username: 'username',
    blockedStatus: BlockedStatus.notBlocked,
    rowsExamined: 100,
    rowsSent: 10,
    fullScan: true,
  },
};

// A PostgreSQL session waiting on a row held by an idle-in-transaction session (pid 41).
export const TEST_POSTGRESQL_QUERY_DATA: QueryData = {
  serviceId: 'service-4',
  serviceName: 'Service 4',
  queryId: '42',
  queryText: "UPDATE rta_demo SET v = 'b1' WHERE id = 1",
  queryCollectTime: '2021-01-01T00:00:00Z',
  clientAddress: '127.0.0.1:50000',
  queryRawJson: '{"pid": 42}',
  postgresqlPayload: {
    dbInstanceAddress: 'pg-1:5432',
    databaseName: 'postgres-database',
    username: 'postgres-user',
    applicationName: 'psql',
    state: 'active',
    waitEventType: 'Lock',
    waitEvent: 'transactionid',
    pid: 42,
    queryId: '7063673311987853849',
    queryStartTime: '2021-01-01T00:00:00Z',
    transactionStartTime: '2021-01-01T00:00:00Z',
    blockedStatus: BlockedStatus.blocked,
    blockedBy: [
      {
        blockingConnId: '41',
        blockingQuery: 'UPDATE rta_demo SET v = now()::text WHERE id = 1',
        blockingCommand: 'idle in transaction',
        blockingUsername: 'postgres',
        waitDuration: '8s',
        blockerTransactionDuration: '20s',
        root: true,
      },
    ],
  },
};

// Shape the API returns, before useRealtimeQueries parses the duration.
export const TEST_RAW_MONGO_DB_QUERY_DATA: RawQueryData = {
  ...TEST_MONGO_DB_QUERY_DATA,
  queryExecutionDuration: '10s',
};

// Differs from the MongoDB stub so the wrong payload cannot satisfy a test.
export const TEST_RAW_MYSQL_QUERY_DATA: RawQueryData = {
  ...TEST_MYSQL_QUERY_DATA,
  queryExecutionDuration: '10s',
  mySqlPayload: {
    ...TEST_MYSQL_QUERY_DATA.mySqlPayload!,
    databaseName: 'mysql-database',
    username: 'mysql-user',
  },
};

export const TEST_DUMP: Dump = {
  dumpId: 'dump-1',
  status: DumpStatus.Success,
  serviceNames: ['mysql-1', 'pg-1'],
  startTime: '2026-10-26T18:39:00Z',
  endTime: '2026-10-27T06:39:00Z',
  createdAt: '2026-10-27T06:40:00Z',
  encrypted: false,
};

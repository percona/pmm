import { AddRemoteInstance, RemoteUpgradeInstance } from '@api/remoteInstance.api';
import Credentials from '@helpers/credentials.helper';
import { services } from '@testdata/externalServices';

const [mysqlService] = services.filter(({ serviceType }) => serviceType === 'mysql');
const [mongodbService] = services.filter(({ serviceType }) => serviceType === 'mongodb');
const [pgsqlService] = services.filter(({ serviceType }) => serviceType === 'postgresql');

export const inventoryServices: Record<RemoteUpgradeInstance['serviceType'], RemoteUpgradeInstance> = {
  mongodb: mongodbService,
  mysql: mysqlService,
  postgresql: { ...pgsqlService, connection: { ...pgsqlService.connection, address: 'pdpgsql_pmm_17_1' } },
};

export const awsCredentials = {
  accessKey: process.env.PMM_QA_AWS_ACCESS_KEY_ID ?? '',
  secretKey: process.env.PMM_QA_AWS_ACCESS_KEY ?? '',
};

export const remoteDatabases = [
  {
    cluster: 'remote-mysql-cluster',
    environment: 'remote-mysql',
    host: 'mysql',
    password: 'pmm%*&agent-password',
    port: '3306',
    serviceName: 'mysql_remote_new',
    type: 'mysql',
    username: 'pmm-agent',
  },
  {
    cluster: 'remote-mongodb-cluster',
    environment: 'remote-mongodb',
    host: 'mongo',
    password: 'root-!@#%^password',
    replicationSet: 'remote-mongodb-replica',
    serviceName: 'mongodb_remote_new',
    type: 'mongodb',
    username: 'root',
  },
  {
    cluster: 'remote-postgres-cluster',
    environment: 'remote-postgres',
    host: 'postgres',
    password: 'pmm-^*&@agent-password',
    port: '5432',
    serviceName: 'postgresql_remote_new',
    type: 'postgresql',
    username: 'postgres',
  },
  {
    cluster: 'proxy_clstr',
    environment: 'proxy_env',
    host: 'proxysql',
    password: 'yxZq!4SGv0A1',
    serviceName: 'proxysql_remote_new',
    type: 'proxysql',
    username: 'proxyadmin',
  },
] as const;

export const externalExporter = {
  cluster: 'remote-external-cluster',
  environment: 'remote-external-service',
  host: 'external_pmm',
  metricsPath: '/metrics',
  port: '42200',
  serviceName: 'external_service_new',
};

export const haproxy = { host: 'haproxy_pmm', port: '42100', serviceName: 'haproxy_remote' };

export const rdsMysql57 = {
  address: process.env.REMOTE_AWS_MYSQL57_HOST ?? '',
  cluster: 'rds57-cluster',
  environment: 'RDS MySQL 5.7',
  password: process.env.REMOTE_AWS_MYSQL_PASSWORD ?? '',
  replicationSet: 'rds57-replication',
  serviceName: 'pmm-qa-rds-mysql-5-7-39',
  username: process.env.REMOTE_AWS_MYSQL_USER ?? '',
};

export const rdsMysql80 = {
  address: process.env.REMOTE_AWS_MYSQL80_HOST ?? '',
  cluster: 'rds80-cluster',
  environment: 'RDS MySQL 8.0',
  password: process.env.REMOTE_AWS_MYSQL80_PASSWORD ?? '',
  replicationSet: 'rds80-replication',
  serviceName: 'pmm-qa-mysql-8-0-30',
  username: process.env.REMOTE_AWS_MYSQL80_USER ?? '',
};

export const rdsMysql84 = {
  ...new Credentials().rdsMysql84,
  cluster: 'rds84-cluster',
  environment: 'RDS MySQL 8.4',
  replicationSet: 'rds84-replication',
  serviceName: 'pmm-qa-rds-mysql-8-4',
};

export const rdsPostgresqlInstances = (
  [
    ['14', 'pmm-qa-rds-pgsql-14'],
    ['15', 'pmm-qa-postgres-15-10'],
    ['16', 'pmm-qa-pgsql-16'],
    ['17', 'pmm-qa-rds-pgsql-17-1'],
  ] as const
).map(([version, serviceName]) => ({
  address: process.env[`PMM_QA_RDS_PGSQL${version}_HOST`] ?? '',
  cluster: `rdsPostgres${version}-cluster`,
  environment: `RDS Postgres${version}`,
  password: process.env[`PMM_QA_RDS_PGSQL${version}_PASSWORD`] ?? '',
  replicationSet: `rdsPostgres${version}-replication`,
  serviceName,
  tls: Number(version) >= 16,
  username: process.env[`PMM_QA_RDS_PGSQL${version}_USER`] ?? '',
}));

export const azureCredentials = {
  clientId: process.env.AZURE_CLIENT_ID ?? '',
  clientSecret: process.env.AZURE_CLIENT_SECRET ?? '',
  subscriptionId: process.env.AZURE_SUBSCRIPTION_ID ?? '',
  tenantId: process.env.AZURE_TENNANT_ID ?? '',
};

export const azureDatabases = [
  {
    cluster: 'Azure MySQL cluster',
    environment: 'Azure MySQL environment',
    instanceToMonitor: 'pmm2-qa-mysql',
    password: process.env.AZURE_MYSQL_PASS ?? '',
    replicationSet: 'Azure MySQL replica',
    serviceName: 'azure-MySQL',
    username: process.env.AZURE_MYSQL_USER ?? '',
  },
  {
    cluster: 'Azure PostgreSQL cluster',
    environment: 'Azure PostgreSQL environment',
    instanceToMonitor: 'pmm2-qa-postgresql',
    password: process.env.AZURE_POSTGRES_PASS ?? '',
    replicationSet: 'Azure PostgreSQL replica',
    serviceName: 'azure-PostgreSQL',
    username: process.env.AZURE_POSTGRES_USER ?? '',
  },
] as const;

export const auroraInstanceId = 'pmm-qa-aurora3-mysql-instance-1';
export const auroraClusterId = 'pmm-qa-aurora3-mysql';
export const auroraRegion = 'us-east-2';

export const auroraMysql = {
  rds: {
    add_node: { node_name: auroraInstanceId, node_type: 'NODE_TYPE_REMOTE_NODE' },
    address: process.env.PMM_QA_AURORA3_MYSQL_HOST ?? '',
    aws_access_key: awsCredentials.accessKey,
    aws_secret_key: awsCredentials.secretKey,
    az: 'us-east-2a',
    cluster: 'mysqlaws_aurora3',
    disable_basic_metrics: false,
    disable_enhanced_metrics: false,
    engine: 'DISCOVER_RDS_ENGINE_MYSQL',
    instance_id: auroraInstanceId,
    isRDS: true,
    password: process.env.PMM_QA_AURORA3_MYSQL_PASSWORD ?? '',
    pmm_agent_id: 'pmm-server',
    port: '42001',
    qan_mysql_perfschema: true,
    rds_exporter: true,
    region: auroraRegion,
    replication_set: 'rds_mysql_repl',
    service_name: auroraInstanceId,
    tls_skip_verify: true,
    username: 'pmm',
  },
} satisfies AddRemoteInstance;

export const auroraPostgresqlInstances = (
  [
    ['15', 'pmm-qa-rds-aurora-15-instance-1'],
    ['16', 'pmm-qa-aurora-postgres-16-6-instance-1'],
  ] as const
).map(([version, instanceId]) => ({
  cluster: `auroraPostgres${version}-cluster`,
  environment: `Aurora Postgres${version}`,
  instanceId,
  password: process.env[`PMM_QA_RDS_AURORA_PGSQL${version}_PASSWORD`] ?? '',
  replicationSet: `auroraPostgres${version}-replication`,
  serviceName: `aurora-postgres${version}-t2010`,
  tls: version === '16',
  username: process.env[`PMM_QA_RDS_AURORA_PGSQL${version}_USER`] ?? '',
}));

export const auroraPostgresqlInstanceId = 'pmm-qa-rds-aurora-15-instance-1';

export const auroraPostgresql: AddRemoteInstance = {
  rds: {
    add_node: { node_name: auroraPostgresqlInstanceId, node_type: 'NODE_TYPE_REMOTE_NODE' },
    address: process.env.PMM_QA_RDS_AURORA_PGSQL15_HOST ?? '',
    aws_access_key: awsCredentials.accessKey,
    aws_secret_key: awsCredentials.secretKey,
    az: 'us-east-2b',
    cluster: 'postgres15aws_aurora',
    disable_basic_metrics: false,
    disable_enhanced_metrics: false,
    engine: 'DISCOVER_RDS_ENGINE_POSTGRESQL',
    instance_id: auroraPostgresqlInstanceId,
    isRDS: true,
    password: process.env.PMM_QA_RDS_AURORA_PGSQL15_PASSWORD ?? '',
    pmm_agent_id: 'pmm-server',
    port: '5432',
    qan_postgresql_pgstatements: true,
    rds_exporter: true,
    region: auroraRegion,
    service_name: auroraPostgresqlInstanceId,
    tls_skip_verify: true,
    username: process.env.PMM_QA_RDS_AURORA_PGSQL15_USER ?? '',
  },
};

export const editedLabels = (
  serviceName: string,
  labels: { cluster?: string; environment?: string; replicationSet?: string },
) => ({
  cluster: `${labels.cluster ?? `${serviceName} cluster`} edited`,
  environment: `${labels.environment ?? `${serviceName} environment`} edited`,
  replicationSet: `${labels.replicationSet ?? `${serviceName} replicationSet`} edited`,
});

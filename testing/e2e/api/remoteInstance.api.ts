import { APIRequestContext, expect } from '@playwright/test';
import apiEndpoints from '../helpers/apiEndpoints';
import GrafanaHelper from '../helpers/grafana.helper';
import InventoryApi from './inventory.api';

type Headers = Record<string, string>;

export interface AddRemoteInstance {
  mongodb?: RemoteInstanceBody;
  external?: RemoteInstanceBody;
  mysql?: RemoteInstanceBody;
  postgresql?: RemoteInstanceBody;
  rds?: RemoteInstanceBody &
    Required<Pick<RemoteInstanceBody, 'instance_id' | 'port' | 'region' | 'username'>>;
}

export interface RemoteUpgradeInstance {
  connection: {
    address: string;
    cluster: string;
    password: string;
    port: string;
    username: string;
  };
  metric: string;
  name: string;
  serviceType: 'mysql' | 'postgresql' | 'mongodb';
  upgradeService: string;
}

interface DiscoveredRdsInstance {
  address: string;
  az: string;
  engine: 'DISCOVER_RDS_ENGINE_MYSQL' | 'DISCOVER_RDS_ENGINE_POSTGRESQL';
  instance_id: string;
  port: number;
  region: string;
}

export interface QanRemoteInstance {
  cluster: string;
  database?: string;
  environment: string;
  host: string;
  password: string;
  port?: string;
  serviceName: string;
  type: 'mongodb' | 'mysql' | 'postgresql';
  username: string;
}

interface RemoteInstanceBody {
  metricsParameters?: string;
  schema?: 'https' | 'http';
  pmm_agent_id?: string;
  port?: string;
  cluster?: string;
  database?: string;
  environment?: string;
  group?: string;
  listen_port?: string;
  metrics_path?: string;
  address: string;
  username?: string;
  password?: string;
  skip_connection_check?: boolean;
  service_name: string;
  add_node: {
    node_name: string;
    node_type: 'NODE_TYPE_REMOTE_NODE';
  };
  node_name?: string;
  metrics_mode?: number;
  tls?: boolean;
  tls_certificate_file_password?: string;
  tls_ca?: string;
  tls_certificate_key?: string;
  tls_skip_verify?: boolean;
  authentication_mechanism?: string;
  engine?: 'DISCOVER_RDS_ENGINE_MYSQL' | 'DISCOVER_RDS_ENGINE_POSTGRESQL';
  aws_access_key?: string;
  aws_secret_key?: string;
  az?: string;
  disable_basic_metrics?: boolean;
  disable_enhanced_metrics?: boolean;
  instance_id?: string;
  isRDS?: boolean;
  rds_exporter?: boolean;
  region?: string;
  replication_set?: string;
  qan_mysql_perfschema?: boolean;
  qan_postgresql_pgstatmonitor_agent?: boolean;
  qan_postgresql_pgstatements?: boolean;
  qan_mongodb_profiler?: boolean;
}

export default class RemoteInstanceApi {
  constructor(private request: APIRequestContext) {}

  addRemoteInstance = async (remoteInstance: AddRemoteInstance, headers?: Headers) => {
    const authHeaders = headers ? headers : GrafanaHelper.getAuthHeader();
    const response = await this.request.post(apiEndpoints.management.services, {
      data: remoteInstance,
      headers: authHeaders,
    });

    expect(response.status()).toEqual(200);
  };

  addRemoteService = async (instance: RemoteUpgradeInstance) =>
    this.addRemoteInstance(this.buildRemoteInstanceDataBody(instance));

  buildRemoteInstanceDataBody = (instance: RemoteUpgradeInstance): AddRemoteInstance => {
    const body = {
      add_node: { node_name: instance.name, node_type: 'NODE_TYPE_REMOTE_NODE' as const },
      pmm_agent_id: 'pmm-server',
      service_name: instance.name,
      ...instance.connection,
    };

    switch (instance.serviceType) {
      case 'mysql':
        return { mysql: { ...body, engine: 'DISCOVER_RDS_ENGINE_MYSQL', qan_mysql_perfschema: true } };
      case 'postgresql':
        return { postgresql: { ...body, qan_postgresql_pgstatmonitor_agent: true, tls_skip_verify: true } };
      case 'mongodb':
        return { mongodb: { ...body, qan_mongodb_profiler: true, tls_skip_verify: true } };
      default:
        throw new Error(`Unknown remote instance type: ${instance.serviceType}`);
    }
  };

  discoverRdsInstance = async (credentials: { accessKey: string; secretKey: string }, instanceId: string) => {
    const response = await this.request.post(apiEndpoints.management.discoverRds, {
      data: { aws_access_key: credentials.accessKey, aws_secret_key: credentials.secretKey },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status()).toEqual(200);

    const { rds_instances }: { rds_instances: DiscoveredRdsInstance[] } = await response.json();
    const instance = rds_instances.find(({ instance_id }) => instance_id === instanceId);

    if (!instance) throw new Error(`RDS discovery did not return instance ${instanceId}`);

    return instance;
  };

  ensureRemoteInstance = async (serviceName: string, remoteInstance: AddRemoteInstance) => {
    const { services } = await new InventoryApi(this.request).getServices();

    if (services.some(({ service_name }) => service_name === serviceName)) return;

    await this.addRemoteInstance(remoteInstance);
  };

  ensureRemoteService = async (instance: QanRemoteInstance) => {
    const body = {
      add_node: { node_name: instance.serviceName, node_type: 'NODE_TYPE_REMOTE_NODE' as const },
      address: instance.host,
      cluster: instance.cluster,
      environment: instance.environment,
      password: instance.password,
      pmm_agent_id: 'pmm-server',
      port: instance.port ?? (instance.type === 'postgresql' ? '5432' : '27017'),
      service_name: instance.serviceName,
      tls_skip_verify: true,
      username: instance.username,
    };

    await this.ensureRemoteInstance(
      instance.serviceName,
      {
        mongodb: { mongodb: { ...body, qan_mongodb_profiler: true } },
        mysql: { mysql: { ...body, qan_mysql_perfschema: true } },
        postgresql: {
          postgresql: { ...body, database: instance.database, qan_postgresql_pgstatmonitor_agent: true },
        },
      }[instance.type],
    );
  };
}

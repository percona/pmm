import { APIRequestContext, expect } from '@playwright/test';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import apiEndpoints from '@helpers/apiEndpoints';
import InventoryApi from '@api/inventory.api';
import { AddRdsParameters, AddRdsResponse, AddServiceResponse, RdsExporter } from '@interfaces/inventory';

// The Percona QA RDS instances listen on a non-default port, all in one region.
export const rdsPort = 42_001;
const rdsRegion = 'us-east-2';

export default class ManagementApi {
  constructor(private request: APIRequestContext) {}

  addRds = async (parameters: AddRdsParameters): Promise<AddRdsResponse> => {
    const response = await this.request.post(apiEndpoints.management.services, {
      data: {
        rds: {
          address: parameters.address,
          aws_access_key: parameters.awsAccessKey,
          aws_secret_key: parameters.awsSecretKey,
          cluster: parameters.cluster,
          engine:
            parameters.engine === 'postgresql'
              ? 'DISCOVER_RDS_ENGINE_POSTGRESQL'
              : 'DISCOVER_RDS_ENGINE_MYSQL',
          environment: parameters.environment,
          instance_id: parameters.instanceId,
          node_name: parameters.serviceName,
          password: parameters.password,
          port: rdsPort,
          qan_mysql_perfschema: parameters.engine !== 'postgresql',
          qan_postgresql_pgstatements: parameters.engine === 'postgresql',
          rds_exporter: !!parameters.rdsExporter,
          region: rdsRegion,
          replication_set: parameters.replicationSet,
          service_name: parameters.serviceName,
          tls: parameters.tls,
          tls_skip_verify: true,
          username: parameters.username,
        },
      },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(
      response.status(),
      `Adding RDS service "${parameters.serviceName}" failed: ${await response.text()}`,
    ).toEqual(200);

    return (await response.json()) as AddRdsResponse;
  };

  // PMM connects to the database before adding it, so this retries until the database accepts connections.
  addRemoteDatabase = async (
    type: keyof AddServiceResponse,
    name: string,
    port: number,
    credentials: Record<string, unknown> = {},
  ): Promise<{ node_id: string; service_id: string }> => {
    let service = { node_id: '', service_id: '' };

    await expect(async () => {
      const response = await this.addService({
        [type]: {
          add_node: { node_name: name, node_type: 'NODE_TYPE_REMOTE_NODE' },
          address: name,
          pmm_agent_id: 'pmm-server',
          port,
          service_name: name,
          ...credentials,
        },
      });

      service = response[type]?.service ?? service;
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });

    return service;
  };

  addRemoteValkeyTls = async (
    serviceName: string,
    address: string,
    tls: { ca: string; cert: string; key: string },
    { skipConnectionCheck = false }: { skipConnectionCheck?: boolean } = {},
  ) => {
    const { valkey } = await this.addService({
      valkey: {
        add_node: { node_name: serviceName, node_type: 'NODE_TYPE_REMOTE_NODE' },
        address,
        pmm_agent_id: 'pmm-server',
        port: 6_379,
        service_name: serviceName,
        skip_connection_check: skipConnectionCheck,
        tls: true,
        tls_ca: tls.ca,
        tls_cert: tls.cert,
        tls_key: tls.key,
      },
    });

    if (!valkey) throw new Error(`Adding Valkey service "${serviceName}" returned no service`);

    return valkey.service;
  };

  addService = async (service: object): Promise<AddServiceResponse> => {
    const response = await this.request.post(apiEndpoints.management.services, {
      data: service,
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), `Adding service failed: ${await response.text()}`).toEqual(200);

    return (await response.json()) as AddServiceResponse;
  };

  // A MySQL service on a port nothing listens on, on its own remote node: every query to it fails,
  // while checks that only read metrics still run on it.
  addUnreachableMysql = async (
    name: string,
    topology: Record<string, unknown> = {},
    node: Record<string, unknown> = {},
  ): Promise<{ node_id: string; service_id: string }> => {
    const { mysql } = await this.addService({
      mysql: {
        add_node: { node_name: name, node_type: 'NODE_TYPE_REMOTE_NODE', ...node },
        address: '127.0.0.1',
        password: 'qa',
        pmm_agent_id: 'pmm-server',
        port: 1,
        service_name: name,
        skip_connection_check: true,
        username: 'qa',
        ...topology,
      },
    });

    return mysql?.service as { node_id: string; service_id: string };
  };

  ensureRds = async (
    instance: Omit<AddRdsParameters, 'awsAccessKey' | 'awsSecretKey' | 'instanceId' | 'rdsExporter'>,
    awsCredentials: { accessKey: string; secretKey: string },
  ) => {
    const { services } = await new InventoryApi(this.request).getServices();

    if (services.some(({ service_name }) => service_name === instance.serviceName)) return;

    await this.addRds({
      ...instance,
      awsAccessKey: awsCredentials.accessKey,
      awsSecretKey: awsCredentials.secretKey,
      instanceId: instance.serviceName,
      rdsExporter: true,
    });
  };

  getRdsExporter = async (nodeId: string): Promise<RdsExporter> => {
    const response = await this.request.get(apiEndpoints.management.agents, {
      headers: GrafanaHelper.getAuthHeader(),
      params: { node_id: nodeId },
    });

    expect(response.status(), `Listing agents of node "${nodeId}" failed: ${await response.text()}`).toEqual(
      200,
    );

    const { agents } = (await response.json()) as { agents: RdsExporter[] };
    const exporter = agents.find(({ agent_type }) => agent_type === 'rds_exporter');

    if (!exporter) throw new Error(`Node ${nodeId} has no RDS exporter`);

    return exporter;
  };

  removeService = async (serviceId: string): Promise<void> => {
    const response = await this.request.delete(`${apiEndpoints.management.services}/${serviceId}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), `Removing service "${serviceId}" failed: ${await response.text()}`).toEqual(
      200,
    );
  };
}

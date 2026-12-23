import { APIRequestContext, APIResponse, expect } from '@playwright/test';
import GrafanaHelper from '@helpers/grafana.helper';
import {
  AgentStatus,
  ConnectedPmmAgent,
  GetAgents,
  GetNode,
  GetService,
  GetServices,
  QanAgentType,
  ServiceType,
  UpdateServiceResponse,
} from '@interfaces/inventory';
import apiEndpoints from '@helpers/apiEndpoints';
import { Timeouts } from '@helpers/timeouts';

export default class InventoryApi {
  constructor(private request: APIRequestContext) {}

  addGenericNode = async (nodeName: string, address = '127.0.0.1'): Promise<string> => {
    const response = await this.request.post(apiEndpoints.inventory.nodes, {
      data: { generic: { address, node_name: nodeName } },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    return ((await response.json()) as { generic: { node_id: string } }).generic.node_id;
  };

  changeAgent = async (agentId: string, change: object) => {
    const response = await this.request.put(`${apiEndpoints.inventory.agents}/${agentId}`, {
      data: change,
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);
  };

  deleteNode = async (nodeId: string, force: boolean): Promise<void> => {
    const response = await this.requestNodeUnregistration(nodeId, force);

    expect(
      response.status(),
      `Delete node API call returned status code: ${response.status()} with error message: ${response.statusText()}`,
    ).toEqual(200);
  };

  getAgents = async (): Promise<GetAgents> => {
    const response = await this.request.get(apiEndpoints.inventory.agents, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(
      response.status(),
      `Get agents API call returned status code: ${response.status()} with error message: ${response.statusText()}`,
    ).toEqual(200);

    return (await response.json()) as GetAgents;
  };

  getAllNodes = async (): Promise<GetNode[]> => {
    const response = await this.request.get(apiEndpoints.management.nodes, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(
      response.status(),
      `Get nodes API call returned status code: ${response.status()} with error message: ${response.statusText()}`,
    ).toEqual(200);

    return ((await response.json()) as { nodes?: GetNode[] }).nodes ?? [];
  };

  getAllServiceDetailsByRegex = async (regexString: string): Promise<GetService[]> => {
    const services = await this.getServices();
    const regex = new RegExp(regexString);
    const service = services.services.filter((service: GetService) => regex.test(service.service_name));

    if (!service || service.length === 0) throw new Error(`Service matching regex: ${regex} is not present`);

    return service;
  };

  getAllServicesByReplicationSet = async (cluster: string, replicationSet: string): Promise<GetService[]> => {
    const services = (await this.getServices()).services.filter(
      (service: GetService) => service.cluster === cluster && service.replication_set === replicationSet,
    );

    if (services.length === 0) {
      throw new Error(`No service of cluster ${cluster} in replication set ${replicationSet} is present`);
    }

    return services;
  };

  getAllServicesDetailsByPartialName = async (partialServiceName: string): Promise<GetService[]> => {
    const services = await this.getServices();
    const filteredServices = services.services.filter((service: GetService) =>
      service.service_name.includes(partialServiceName),
    );

    if (!filteredServices || filteredServices.length === 0) {
      throw new Error(`Service with name ${partialServiceName} is not present`);
    }

    return filteredServices;
  };

  getNodeAddress = async (nodeId: string): Promise<string> => {
    const node = (await this.getAllNodes()).find(({ node_id }) => node_id === nodeId);

    if (!node?.address) throw new Error(`Node ${nodeId} has no address`);

    return node.address;
  };

  getNodeWithMysqlService = async (nodeName: string) => {
    const nodes = (await this.getAllNodes()).filter((node) => node.node_name === nodeName);

    expect(nodes, `Node ${nodeName} must be registered exactly once`).toHaveLength(1);

    const services = (await this.getServices()).services.filter(
      (service) => service.node_id === nodes[0].node_id && service.service_type === ServiceType.mysql,
    );

    expect(services, `Node ${nodeName} must have exactly one MySQL service`).toHaveLength(1);

    return {
      nodeId: nodes[0].node_id,
      serviceId: services[0].service_id,
      serviceName: services[0].service_name,
    };
  };

  getQanService = async (agentType: QanAgentType): Promise<GetService> => {
    const service = (await this.getServices()).services.find(({ agents }) =>
      agents?.some((agent) => agent.agent_type === agentType && !agent.disabled),
    );

    if (!service) throw new Error(`No service has an enabled ${agentType}`);

    return service;
  };

  getServiceAgent = async (serviceType: ServiceType, partialServiceName: string, agentType: string) => {
    const { agents } = await this.getServiceDetailsByTypeAndPartialName(serviceType, partialServiceName);
    const agent = agents.find((serviceAgent) => serviceAgent.agent_type === agentType);

    if (!agent) throw new Error(`Agent ${agentType} of service ${partialServiceName} is not present`);

    return agent;
  };

  getServiceAgents = async (serviceId: string) =>
    Object.values(await this.getAgents())
      .flat()
      .filter((agent) => agent.service_id === serviceId);

  getServiceById = async (serviceId: string): Promise<GetService> => {
    const service = (await this.getServices()).services.find(({ service_id }) => service_id === serviceId);

    if (!service) throw new Error(`Service ${serviceId} is not present`);

    return service;
  };

  getServiceDetailsByPartialName = async (partialServiceName: string): Promise<GetService> => {
    const services = await this.getServices();
    const service = services.services.find((service: GetService) =>
      service.service_name.includes(partialServiceName),
    );

    if (!service) throw new Error(`Service with name ${partialServiceName} is not present`);

    return service;
  };

  getServiceDetailsByRegex = async (regexString: string): Promise<GetService> =>
    (await this.getAllServiceDetailsByRegex(regexString))[0];

  getServiceDetailsByRegexAndParameters = async (
    regexString: string,
    parameters: object,
  ): Promise<GetService> => {
    const services = await this.getServices();
    const regex = new RegExp(regexString);
    let filteredServices = services.services.filter((service: GetService) =>
      regex.test(service.service_name),
    );

    Object.entries(parameters).forEach(([key, value]) => {
      filteredServices = filteredServices.filter(
        (service: GetService) => service[key as keyof GetService] === value,
      );
    });

    expect(filteredServices.length, `Service matching regex: ${regex} is not present`).toBeGreaterThan(0);

    return filteredServices[0];
  };

  getServiceDetailsByTypeAndPartialName = async (
    serviceType: ServiceType,
    partialServiceName: string,
  ): Promise<GetService> => {
    const services = (await this.getServicesByType(serviceType)).filter((service: GetService) =>
      service.service_name.includes(partialServiceName),
    );
    const service = services.at(0);

    if (!service) {
      throw new Error(`Service ${partialServiceName} of type ${serviceType} is not present`);
    }

    return service;
  };

  getServiceExporter = async (serviceId: string, exporterType: string) => {
    const exporter = (await this.getServiceById(serviceId)).agents.find(
      ({ agent_type }) => agent_type === exporterType,
    );

    if (!exporter) throw new Error(`${exporterType} of service ${serviceId} is not present`);

    return exporter;
  };

  getServiceNamesByRegex = async (regexString: string): Promise<string[]> =>
    (await this.getAllServiceDetailsByRegex(regexString)).map((service) => service.service_name).sort();

  getServices = async (): Promise<GetServices> => {
    const authToken = GrafanaHelper.getToken();
    const services = await this.request.get(apiEndpoints.management.services, {
      headers: {
        Authorization: `Basic ${authToken}`,
      },
    });

    expect(
      services.status(),
      `Get services API call returned status code: ${services.status()} with error message: ${services.statusText()}`,
    ).toEqual(200);

    return (await services.json()) as GetServices;
  };

  getServicesByType = async (serviceType: ServiceType) => {
    const serviceList = await this.getServices();

    if (serviceType === ServiceType.postgresql) {
      serviceList.services = serviceList.services.filter(
        (service: GetService) => service.service_name !== 'pmm-server-postgresql',
      );
    }

    const service = serviceList.services.filter(
      (service: GetService) => service.service_type === serviceType,
    );

    expect(service.length, `Service type ${serviceType} is not present`).toBeGreaterThan(0);

    return service;
  };

  isExporterRunning = async (serviceId: string, exporterType: string) =>
    (await this.getServiceExporter(serviceId, exporterType)).status === AgentStatus.running;

  removeNodesByName = async (names: string[]): Promise<void> => {
    for (const { node_id } of (await this.getAllNodes()).filter(({ node_name }) =>
      names.includes(node_name),
    )) {
      await this.deleteNode(node_id, true);
    }
  };

  // PMM re-registers a finished Operations install's service for five minutes (PMM-15921), so remove until none is left.
  removeServicesOfReplicationSet = async (replicationSet: string) => {
    await expect(async () => {
      const { services } = await this.getServices();
      const registered = services.filter((service) => service.replication_set === replicationSet);

      for (const service of registered) {
        const response = await this.request.delete(
          `${apiEndpoints.management.services}/${service.service_id}`,
          {
            headers: GrafanaHelper.getAuthHeader(),
          },
        );

        expect(response.status(), await response.text()).toEqual(200);
      }

      expect(registered, `services of ${replicationSet} still registered`).toHaveLength(0);
    }).toPass({ intervals: [Timeouts.THIRTY_SECONDS], timeout: Timeouts.TEN_MINUTES });
  };

  requestAgentRemoval = (agentId: string, force: boolean): Promise<APIResponse> =>
    this.request.delete(`${apiEndpoints.inventory.agents}/${agentId}?force=${force}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

  requestNodeRemoval = (nodeId: string, force: boolean): Promise<APIResponse> =>
    this.request.delete(`${apiEndpoints.inventory.nodes}/${nodeId}?force=${force}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

  requestNodeUnregistration = (nodeId: string, force: boolean): Promise<APIResponse> =>
    this.request.delete(`${apiEndpoints.management.nodes}/${nodeId}?force=${force}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

  requestServiceUpdate = (
    serviceId: string,
    serviceType: string,
    changes: Record<string, unknown>,
    headers = GrafanaHelper.getAuthHeader(),
  ) =>
    this.request.put(`${apiEndpoints.management.services}/${serviceId}`, {
      data: { [serviceType]: changes },
      headers,
    });

  updateService = async (
    serviceId: string,
    serviceType: string,
    changes: Record<string, unknown>,
  ): Promise<UpdateServiceResponse> => {
    const response = await this.requestServiceUpdate(serviceId, serviceType, changes);

    expect(response.status(), await response.text()).toEqual(200);

    return (await response.json()) as UpdateServiceResponse;
  };

  verifyAgentsAreRunning = async (serviceName: string) =>
    this.getServiceDetailsByPartialName(serviceName)
      .then((service) =>
        service.agents
          .filter((agent) => agent.agent_type !== 'pmm-agent')
          .every((agent) => agent.status === AgentStatus.running),
      )
      .catch(() => false);

  verifyRequestRefused = async (
    response: APIResponse,
    expectedStatus: number,
    message: string,
  ): Promise<void> => {
    const body = await response.text();

    expect(response.status(), body).toEqual(expectedStatus);
    expect(body).toContain(message);
  };

  verifyServiceAgentsStatus = async (service: GetService, expectedStatus: AgentStatus) => {
    const agents = service.agents.filter((agent) => agent.agent_type !== 'pmm-agent');

    for (const agent of agents) {
      expect.soft(agent.status, `Wrong status for agent: ${agent.agent_type}`).toEqual(expectedStatus);
    }
  };

  waitForExporterRunning = async (serviceId: string, exporterType: string) => {
    await expect
      .poll(() => this.isExporterRunning(serviceId, exporterType), {
        intervals: [Timeouts.FIVE_SECONDS],
        message: `${exporterType} of service ${serviceId} must be running`,
        timeout: Timeouts.FIVE_MINUTES,
      })
      .toBe(true);
  };

  waitForPmmAgentsConnected = async (
    nodeNames: string[],
    timeout: Timeouts = Timeouts.TWO_MINUTES,
  ): Promise<ConnectedPmmAgent[]> => {
    let connected: ConnectedPmmAgent[] = [];

    await expect(async () => {
      const nodes = await this.getAllNodes();

      connected = nodeNames.map((nodeName) => {
        const node = nodes.find(({ node_name }) => node_name === nodeName);
        const pmmAgent = node?.agents?.find(({ agent_type }) => agent_type === 'pmm-agent');

        if (!node || !pmmAgent?.is_connected) {
          throw new Error(`The pmm-agent of Node "${nodeName}" is not connected`);
        }

        return { nodeId: node.node_id, nodeName, pmmAgentId: pmmAgent.agent_id };
      });
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout });

    return connected;
  };
}

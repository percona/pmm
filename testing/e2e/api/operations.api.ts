import { APIRequestContext, expect } from '@playwright/test';
import apiEndpoints from '@helpers/apiEndpoints';
import { Timeouts } from '@helpers/timeouts';
import { GetNode, GetService, ServiceType } from '@interfaces/inventory';
import { OperationsCluster, OperationsMemberRole, OperationsStack } from '@interfaces/operations';
import { PrometheusSample } from '@interfaces/prometheus';

interface BootstrapRun {
  cancel_requested?: boolean;
  hosts?: { finalize_steps?: { name: string; status: string }[] }[];
  replica_set_name: string;
  run_id: string;
  status: string;
}

interface InventorySetting {
  default_value: unknown;
  has_override: boolean;
  key: string;
}

interface InventoryHost {
  automation_eligible: boolean;
  executor_host?: string | null;
  node_id: string;
  observed?: { os_id?: string };
  services?: { service_id: string }[];
  unregistered_mongods?: { port?: number }[];
}

interface TopologyService {
  process_role?: string;
  service_id?: string;
  state?: string;
}

interface TopologyCluster {
  name: string;
  services?: TopologyService[];
  type?: string;
}

export const operationsNodeLabels = { fault: 'operations_e2e_fault', installTarget: 'operations_e2e_target' };

const pmmInventorySyncer = 'app.extensions.sync.syncers.pmm.PMMSyncer';
const clusterKinds: Record<string, OperationsCluster['kind']> = {
  CLUSTER_TYPE_REPLICA_SET: 'replicaset',
  CLUSTER_TYPE_SHARDED: 'sharded',
  CLUSTER_TYPE_STANDALONE: 'standalone',
};
const finishedScanStatuses = [
  'RUN_STATUS_FAILED',
  'RUN_STATUS_PARTIAL',
  'RUN_STATUS_SKIPPED',
  'RUN_STATUS_SUCCESS',
];
const memberStates = new Set<string>([
  'arbiter',
  'down',
  'primary',
  'recovering',
  'rollback',
  'secondary',
  'startup',
  'startup2',
]);
// PMM names a cluster after its replica set when the services carry no cluster label.
const clusterName = (service: GetService) => service.cluster || service.replication_set;

const memberRole = (
  service: TopologyService,
  kind: OperationsCluster['kind'],
  reportedState?: string,
): OperationsMemberRole => {
  if (service.process_role === 'PROCESS_ROLE_MONGOS') return 'mongos';
  if (service.process_role === 'PROCESS_ROLE_CONFIGSVR') return 'configsvr';

  const state = (reportedState ?? service.state ?? '').toLowerCase();

  if (memberStates.has(state)) return state as OperationsMemberRole;

  return kind === 'standalone' ? 'standalone' : 'unknown';
};

// PMM Extensions refuses Basic auth, so this client needs a login session.
export default class OperationsApi {
  constructor(private request: APIRequestContext) {}

  abortInstalls = async (replicaSetPrefix: string) => {
    for (const run of await this.runningInstalls(replicaSetPrefix)) {
      if (!run.cancel_requested) {
        const response = await this.request.post(
          `${apiEndpoints.operations.bootstrapRuns}/${run.run_id}:cancel`,
        );

        expect(response.status(), await response.text()).toEqual(200);
      }
    }

    await expect(async () => {
      expect(
        await this.runningInstalls(replicaSetPrefix),
        `installs of ${replicaSetPrefix}* still running after the abort`,
      ).toHaveLength(0);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TEN_MINUTES });
  };

  // Each call PMM keeps for an admin, sent as the signed-in user against ids nothing has.
  adminOnlyCallStatuses = async () => {
    const { bootstrapRuns, config, hosts, scans, services } = apiEndpoints.operations;
    const calls = {
      'abort an install': () => this.request.post(`${bootstrapRuns}/absent:cancel`),
      'change the settings': () => this.request.put(config, { data: {} }),
      'forget a node': () => this.request.delete(`${hosts}/absent`),
      'forget a service': () => this.request.delete(`${services}/absent`),
      'install MongoDB': () => this.request.post(`${hosts}:bootstrap`, { data: {} }),
      'scan nodes': () => this.request.post(`${scans}:trigger`, { data: { node_ids: [] } }),
    };

    return Object.fromEntries(
      await Promise.all(Object.entries(calls).map(async ([call, send]) => [call, (await send()).status()])),
    ) as Record<keyof typeof calls, number>;
  };

  // PMM Extensions takes a bearer token on its own API, not the login session.
  extensionsHeaders = async () => {
    const exchange = await this.request.post(apiEndpoints.extensions.sessionExchange);

    expect(exchange.status(), 'PMM Extensions gives the signed-in user a token').toEqual(200);

    const { access_token: token } = (await exchange.json()) as { access_token: string };

    return { Authorization: `Bearer ${token}` };
  };

  // PMM Extensions keeps a removed service until two of its pulls of PMM's inventory miss it, so each try asks for one.
  forgetServices = async (nodeIds: string[], inventoryToken: string) => {
    let hosts = await Promise.all(nodeIds.map(async (nodeId) => await this.getHost(nodeId)));

    await expect(async () => {
      const pull = await this.request.post(apiEndpoints.operations.inventorySync, {
        data: { syncer: pmmInventorySyncer },
        headers: { Authorization: `Bearer ${inventoryToken}` },
      });

      expect(pull.status(), `PMM Extensions takes the pull: ${await pull.text()}`).toEqual(202);

      for (const service of hosts.flatMap((host) => host.services ?? [])) {
        const response = await this.request.delete(
          `${apiEndpoints.operations.services}/${service.service_id}`,
        );

        expect([200, 404], `forgetting ${service.service_id}: ${await response.text()}`).toContain(
          response.status(),
        );
      }

      hosts = await this.rescanHosts(nodeIds);
      expect(
        hosts.flatMap((host) => host.services ?? []),
        `services the scan of ${nodeIds.join(', ')} still finds`,
      ).toHaveLength(0);
    }).toPass({ intervals: [Timeouts.THIRTY_SECONDS], timeout: Timeouts.TEN_MINUTES });

    return hosts;
  };

  getHost = async (nodeId: string) => {
    const response = await this.request.get(`${apiEndpoints.operations.hosts}/${nodeId}`);

    expect(response.status(), await response.text()).toEqual(200);

    return ((await response.json()) as { host: InventoryHost }).host;
  };

  getJson = async <T>(url: string) => {
    const response = await this.request.get(url);

    expect(response.status(), `GET ${url}: ${await response.text()}`).toEqual(200);

    return (await response.json()) as T;
  };

  getSetting = async (key: string) => {
    const response = await this.request.get(apiEndpoints.operations.config);

    expect(response.status(), await response.text()).toEqual(200);

    const { settings } = (await response.json()) as { settings: InventorySetting[] };
    const setting = settings.find((candidate) => candidate.key === key);

    expect(setting, `the setting ${key}`).toBeDefined();

    return setting as InventorySetting;
  };

  installs = async (replicaSetPrefix: string) => {
    const response = await this.request.get(apiEndpoints.operations.bootstrapRuns, {
      params: { limit: 100 },
    });

    expect(response.status(), await response.text()).toEqual(200);

    const { runs = [] } = (await response.json()) as { runs?: BootstrapRun[] };

    return runs.filter((run) => run.replica_set_name.startsWith(replicaSetPrefix));
  };

  // PMM Extensions can accept a scan, then skip it because another one holds the nodes.
  rescanHosts = async (nodeIds: string[]) => {
    await expect(async () => {
      const scanId = await this.triggerScan(nodeIds);

      expect(await this.waitForScan(scanId), `scan ${scanId}`).not.toEqual('RUN_STATUS_SKIPPED');
    }).toPass({ intervals: [Timeouts.FIFTEEN_SECONDS], timeout: Timeouts.TEN_MINUTES });

    return await Promise.all(nodeIds.map(async (nodeId) => await this.getHost(nodeId)));
  };

  resetSetting = async (key: string) => {
    const response = await this.request.delete(`${apiEndpoints.operations.config}/overrides/${key}`);

    expect(response.status(), await response.text()).toEqual(200);

    return await this.getSetting(key);
  };

  // A removed host comes back with the next full scan while PMM still has its node.
  restoreHost = async (nodeId: string) => {
    const response = await this.request.get(`${apiEndpoints.operations.hosts}/${nodeId}`);

    if (response.status() === 404) await this.rescanHosts([]);

    return await this.getHost(nodeId);
  };

  runningInstalls = async (replicaSetPrefix: string) =>
    (await this.installs(replicaSetPrefix)).filter((run) => run.status === 'running');

  // The clusters PMM's inventory names, without the fault nodes' own. A member's state and endpoint are what
  // its replica set reports (mongodb_members_self), not what Fleet renders, falling back to the topology's state.
  stack = async (
    nodes: GetNode[],
    services: GetService[],
    membersSelf: PrometheusSample[],
  ): Promise<OperationsStack> => {
    const reported = new Map(membersSelf.map(({ metric }) => [metric.service_id, metric] as const));
    const { hosts = [] } = await this.getJson<{ hosts?: InventoryHost[] }>(apiEndpoints.operations.hosts);
    const mongodb = services.filter((service) => service.service_type === ServiceType.mongodb);
    let topology = new Map<string, { cluster: TopologyCluster; service: TopologyService }>();

    // pmm-managed rebuilds the topology every 30 seconds, so a service added just now is not in it yet.
    await expect(async () => {
      const { environments = [] } = await this.getJson<{ environments?: { clusters?: TopologyCluster[] }[] }>(
        apiEndpoints.operations.topology,
      );

      topology = new Map(
        environments
          .flatMap((environment) => environment.clusters ?? [])
          .flatMap((cluster) =>
            (cluster.services ?? []).map(
              (service) => [String(service.service_id), { cluster, service }] as const,
            ),
          ),
      );
      expect(
        mongodb.filter((service) => !topology.has(service.service_id)).map((service) => service.service_name),
        'MongoDB services missing from the Operations topology',
      ).toEqual([]);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });

    const faultNodes = nodes
      .filter((node) => node.custom_labels?.[operationsNodeLabels.fault])
      .map((node) => ({
        fault: String(node.custom_labels?.[operationsNodeLabels.fault]),
        nodeId: node.node_id,
        nodeName: node.node_name,
        serviceName: mongodb.find((service) => service.node_id === node.node_id)?.service_name ?? null,
      }));
    const faultNodeIds = new Set(faultNodes.map(({ nodeId }) => nodeId));
    const installTargets = nodes
      .filter(
        (node) =>
          node.custom_labels?.[operationsNodeLabels.installTarget] === 'install' &&
          !faultNodeIds.has(node.node_id),
      )
      .map((node) => ({
        empty: !mongodb.some((service) => service.node_id === node.node_id),
        nodeId: node.node_id,
        nodeName: node.node_name,
        os: hosts.find((host) => host.node_id === node.node_id)?.observed?.os_id ?? null,
      }));
    const clusters = [...new Set(mongodb.map((service) => clusterName(service)))]
      .map((name) => {
        const clusterServices = mongodb.filter((service) => clusterName(service) === name);
        const seen = clusterServices.map((service) => topology.get(service.service_id));
        const kind = clusterKinds[String(seen[0]?.cluster.type)];

        return {
          kind,
          members: clusterServices.map((service, index) => ({
            endpoint: reported.get(service.service_id)?.member_idx ?? null,
            mongodbVersion: service.version || null,
            nodeId: service.node_id,
            nodeName: service.node_name,
            port: service.port,
            replicaSet: service.replication_set || null,
            role: memberRole(
              seen[index]?.service ?? {},
              kind,
              reported.get(service.service_id)?.member_state,
            ),
            serviceId: service.service_id,
            serviceName: service.service_name,
          })),
          name,
        };
      })
      .filter((cluster) => cluster.members.every(({ nodeId }) => !faultNodeIds.has(nodeId)));

    return { clusters, faultNodes, installTargets };
  };

  // The task history rows of the steps the newest install of the replica set ran.
  stepHistory = async (replicaSetName: string) => {
    const [{ run_id: runId }] = await this.installs(replicaSetName);
    const response = await this.request.get(apiEndpoints.extensions.taskHistory, {
      headers: await this.extensionsHeaders(),
      params: { limit: 200, task_names: 'exec-artifact' },
    });

    expect(response.status(), await response.text()).toEqual(200);

    const { items } = (await response.json()) as {
      items: { execution_request: { meta?: Record<string, unknown> } }[];
    };

    return items
      .map(({ execution_request: { meta } }) => meta ?? {})
      .filter(({ _snippet_filename: script }) => String(script).startsWith(`${runId}_`));
  };

  // An install request with no nodes, which PMM Extensions refuses before it starts anything.
  submitInvalidInstall = async (replicaSetName: string) =>
    await this.request.post(apiEndpoints.extensions.installRuns, {
      data: { replica_set_name: [replicaSetName] },
      headers: await this.extensionsHeaders(),
    });

  triggerScan = async (nodeIds: string[]) => {
    let scanId = '';

    await expect(async () => {
      const response = await this.request.post(`${apiEndpoints.operations.scans}:trigger`, {
        data: { node_ids: nodeIds },
      });

      expect(response.status(), `a scan already holds a node: ${await response.text()}`).toEqual(200);
      scanId = ((await response.json()) as { run_id: string }).run_id;
    }).toPass({ intervals: [Timeouts.FIFTEEN_SECONDS], timeout: Timeouts.TEN_MINUTES });

    return scanId;
  };

  unconfirmedInstalls = async (replicaSetPrefix: string) =>
    (await this.installs(replicaSetPrefix)).filter((run) =>
      run.hosts?.some((host) =>
        host.finalize_steps?.some(
          (step) => step.name === 'confirm_monitoring' && ['pending', 'running'].includes(step.status),
        ),
      ),
    );

  waitForScan = async (scanId: string) => {
    let status = '';

    await expect(async () => {
      const response = await this.request.get(`${apiEndpoints.operations.scans}/${scanId}`);

      expect(response.status(), await response.text()).toEqual(200);
      ({ status } = ((await response.json()) as { run: { status: string } }).run);
      expect(finishedScanStatuses, `scan ${scanId}`).toContain(status);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TEN_MINUTES });

    return status;
  };
}

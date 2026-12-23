import CliHelper from '@helpers/cli.helper';
import K8sHelper from '@helpers/k8s.helper';
import GrafanaDatabaseHelper, {
  grafanaExited,
  supervisordLog,
  supervisordStarted,
} from '@helpers/grafanaDatabase.helper';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
// Type-only: keeps this helper free of a runtime dependency on the api layer.
import type HaApi from '@api/ha.api';
import type Api from '@api/api';
import { AgentStatus } from '@interfaces/inventory';
import apiEndpoints from '@helpers/apiEndpoints';
import { HaNodesResponse, HaPmmAgentConnection, HaStatusResponse } from '@interfaces/ha';
import { expect } from '@playwright/test';
import pmmTest from '@fixtures/pmmTest';

const leaderLogLine = 'I am the leader!';
const pmmManagedLog = '/srv/logs/pmm-managed.log';
const pmmServerPort = 8_443;

export const pmmServerPodSelector = 'app.kubernetes.io/component=pmm-server';
export const pmmClientPodSelector = 'app.kubernetes.io/component=pmm-client';
export const pgDbPodSelector = 'postgres-operator.crunchydata.com/data=postgres';
/** The `pmm-ha` chart default. */
export const defaultReplicas = 3;
/** The `pmm-ha` chart default for `clickhouse.keeper.replicasCount`. */
export const clickHouseKeeperReplicas = 3;
// /v1/version needs credentials even from inside the pod.
const adminPassword = (): string => process.env.ADMIN_PASSWORD || 'admin';
const curlCredentials = (): string => CliHelper.shellQuote(`admin:${adminPassword()}`);

/** The `version` field, or undefined when the body is not the JSON we expect. */
const parseVersion = (body: string): unknown => {
  try {
    return (JSON.parse(body) as { version?: unknown }).version;
  } catch {
    return undefined;
  }
};

/**
 * PMM HA leadership asked of each pod directly, so tests can assert the UI and
 * the aggregated APIs against an independent source.
 */
export default class HaClusterHelper {
  constructor(private k8sHelper: K8sHelper = new K8sHelper()) {}

  /** The chart registers each PMM Client pod as the Node `<namespace>-<pod name>`. */
  clientNodeName = (podName: string): string => `${this.k8sHelper.namespace}-${podName}`;

  clientNodeNames = (): string[] => this.clientPodNames().map(this.clientNodeName);

  clientPodNames = (): string[] => this.k8sHelper.getPodNames(pmmClientPodSelector).sort();

  /** Lines of `file` in the pod matching `pattern`, after the last line matching `startPattern` when one is given. */
  countLogLines = (podName: string, file: string, pattern: string, startPattern?: string): number =>
    Number(
      this.k8sHelper
        .execInPod(podName, GrafanaDatabaseHelper.countLines(file, pattern, startPattern), { silent: true })
        .assertSuccess()
        .stdout.trim(),
    );

  /**
   * The chart's `dataRetentionDays`, read from what it rendered rather than from the settings API:
   * `PMM_DATA_RETENTION` on every pod and `retentionPeriod` on the VMCluster must agree on it.
   */
  dataRetentionDaysFromChart = (): number => {
    const fromPods = this.podNames().map((podName) => {
      const { stdout } = this.k8sHelper.execInPod(podName, 'printenv PMM_DATA_RETENTION', { silent: true });

      return { podName, value: stdout.trim() };
    });
    const hours = /^(\d+)h$/.exec(fromPods[0].value)?.[1];

    if (!hours || Number(hours) % 24 !== 0 || fromPods.some(({ value }) => value !== fromPods[0].value)) {
      throw new Error(
        `Expected every pod to export the same whole-day PMM_DATA_RETENTION, got: ${fromPods
          .map(({ podName, value }) => `${podName}=${value || '(unset)'}`)
          .join(', ')}`,
      );
    }

    const days = Number(hours) / 24;
    const vmRetention = this.k8sHelper
      .exec(`get vmcluster -o jsonpath='{.items[*].spec.retentionPeriod}'`)
      .assertSuccess()
      .stdout.trim();

    if (vmRetention !== `${days}d`) {
      throw new Error(`PMM_DATA_RETENTION is ${days} days but VMCluster retentionPeriod is "${vmRetention}"`);
    }

    return days;
  };

  /**
   * Moves leadership onto one of `podNames` by restarting whoever leads until it
   * lands there. Only the leader removes departing members from the Raft
   * configuration, so a scale-down that evicts the leader leaves the survivors
   * in a configuration they can never reach quorum in again.
   */
  ensureLeaderAmong = async (podNames: string[]): Promise<string> => {
    // Each failover is a coin flip between the followers, so allow plenty.
    for (let attempt = 0; attempt < 8; attempt++) {
      const leader = this.leaderFromPods();

      if (podNames.includes(leader)) return leader;

      const replicas = this.podNames().length;

      this.k8sHelper.deletePod(leader).assertSuccess();
      await this.waitForLeaderChange(leader);
      await this.waitForReadyPods(replicas);
    }

    throw new Error(`Leadership never landed on one of: ${podNames.join(', ')}`);
  };

  /**
   * A pg-db sidecar adds its services once, and an attempt made while PMM's own pg-db switches primaries fails for
   * good (PMM-15794). Running its prerun script again adds them through the pmm-agent already connected.
   */
  ensurePgDbMonitored = async (api: Api): Promise<void> => {
    const podNames = this.k8sHelper.getPodNames(pgDbPodSelector);

    expect(podNames.length, `Pods matching "${pgDbPodSelector}"`).toBeGreaterThan(0);

    const serviceNames = (podName: string): string[] => [
      `${this.k8sHelper.namespace}-${podName}`,
      `${this.k8sHelper.namespace}-${podName}-patroni-external`,
    ];

    // By service_id: a removed service's up series stays queryable for minutes under the same name.
    const silentServices = async (): Promise<Map<string, (string | undefined)[]>> => {
      const serviceIds = new Map(
        (await api.inventoryApi.getServices()).services.map(({ service_id, service_name }) => [
          service_name,
          service_id,
        ]),
      );
      // A range, not an instant query: that one still returns a series for minutes after its exporter stopped.
      const reporting = new Set(
        (
          await api.prometheusApi.instantQuery(
            `max by (service_id) (max_over_time(up{service_name=~".+-pg-db-.+"}[90s])) == 1`,
            { nocache: '1' },
          )
        ).map(({ metric }) => metric.service_id),
      );
      const silent = new Map<string, (string | undefined)[]>();

      for (const podName of podNames) {
        const ids = serviceNames(podName)
          .map((name) => serviceIds.get(name))
          .filter((id) => !id || !reporting.has(id));

        if (ids.length > 0) silent.set(podName, ids);
      }

      return silent;
    };

    let silent: Map<string, (string | undefined)[]> | undefined;
    let lastError: unknown;

    await expect(async () => {
      silent = await silentServices();

      expect([...silent.keys()]).toEqual([]);
    })
      .toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.TWO_MINUTES })
      .catch((error: unknown) => {
        lastError = error;
      });

    if (!silent) throw new Error(`Could not read the pg-db services from PMM: ${String(lastError)}`);
    if (silent.size === 0) return;

    console.log(
      `PMM-15794: adding the services of ${[...silent.keys()].join(', ')} again, PMM does not monitor them`,
    );

    for (const [podName, ids] of silent) {
      for (const id of ids) if (id) await api.managementApi.removeService(id);

      // Each step of the script runs even when the one before it fails, so the service PMM kept only reports it exists.
      this.k8sHelper.execInPod(podName, `sh -c 'sh -c "$PMM_AGENT_PRERUN_SCRIPT"'`, {
        container: 'pmm-client',
      });
    }

    await expect(async () => {
      expect(
        [...(await silentServices()).keys()],
        'Every pg-db pod reports through both of its services',
      ).toEqual([]);
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.FIVE_MINUTES });
  };

  /**
   * Brings the cluster back to `replicas` ready and *reachable* nodes. A run
   * killed mid-scale-down never reaches its cleanup, so the next one repairs.
   */
  ensureServing = async (haApi: HaApi, replicas: number = defaultReplicas): Promise<void> => {
    this.k8sHelper.assertReachable();

    const statefulSet = this.statefulSetName();

    if (this.k8sHelper.getStatefulSetReplicas(statefulSet) !== replicas) {
      this.k8sHelper.scaleStatefulSet(statefulSet, replicas).assertSuccess();
    }

    await this.waitForReadyPods(replicas);

    await this.waitForApiServing(haApi);
  };

  /** Restarts `leader`, a leader read earlier, and returns the pod that leads after it, once the API serves again. */
  failoverFrom = async (
    haApi: HaApi,
    leader: string,
    timeout: Timeouts = Timeouts.FIVE_MINUTES,
  ): Promise<string> => {
    this.k8sHelper.deletePod(leader).assertSuccess();

    const newLeader = await this.waitForLeaderChange(leader, timeout);

    await this.waitForApiServing(haApi, timeout);

    return newLeader;
  };

  /** Restarts the current leader and returns the pod that takes over, once the API serves again. */
  failoverLeader = async (haApi: HaApi, timeout: Timeouts = Timeouts.FIVE_MINUTES): Promise<string> =>
    await this.failoverFrom(haApi, await this.waitForLeaderChange(undefined, timeout), timeout);

  /** How Grafana itself reaches the shared PostgreSQL, read from the pod rather than from the API under test. */
  grafanaDatabaseEnv = (podName: string): Record<string, string> => {
    const { stdout } = this.k8sHelper.execInPod(podName, 'env', { silent: true });
    const variables = stdout
      .split('\n')
      .map((line) => /^(GF_DATABASE_[A-Z_]+)=(.*)$/.exec(line))
      .filter((match) => match !== null)
      .map((match) => [match[1], match[2].trim()]);

    if (variables.length === 0) {
      throw new Error(`Pod "${podName}" exports no GF_DATABASE_* variables`);
    }

    return Object.fromEntries(variables);
  };

  /** HA status as the pod itself reports it; HAProxy would only ever answer for the leader. */
  haStatusFromPod = (podName: string): string => {
    const { stdout } = this.k8sHelper.execInPod(
      podName,
      `curl -sk -u ${curlCredentials()} https://127.0.0.1:${pmmServerPort}${apiEndpoints.ha.status}`,
      { silent: true },
    );

    return (JSON.parse(stdout) as HaStatusResponse).status;
  };

  /**
   * Epoch millis of the pod's last promotion on its own clock, 0 if it never
   * led. This is history, not current state - use {@link leaderFromPods} to ask
   * who leads now.
   */
  lastPromotionTime = (podName: string): number => {
    const line = this.k8sHelper
      .execInPod(podName, `sh -c "grep -a '${leaderLogLine}' ${pmmManagedLog} | tail -1"`, { silent: true })
      .stdout.trim();
    const timestamp = /time="([^"]+)"/.exec(line)?.[1];

    return timestamp ? Date.parse(timestamp) : 0;
  };

  /** The pod answering 200 on the leader health check; followers answer 400. */
  leaderFromPods = (podNames: string[] = this.podNames()): string => {
    const leaders = podNames.filter((podName) => this.isLeader(podName));

    if (leaders.length !== 1) {
      throw new Error(
        `Expected exactly one pod to answer ${apiEndpoints.server.leaderHealthCheck} with 200, got: ${
          leaders.length ? leaders.join(', ') : 'none'
        }`,
      );
    }

    return leaders[0];
  };

  /**
   * `/v1/ha/nodes` asked of one pod directly. Every external request goes
   * through HAProxy, which only ever routes to the leader, so this is the only
   * way to see what an individual follower believes about the cluster.
   */
  nodesFromPod = (podName: string): HaNodesResponse => {
    const stdout = this.k8sHelper
      .execInPod(
        podName,
        `curl -sk -H "Authorization: Basic ${GrafanaHelper.getToken()}" https://127.0.0.1:${pmmServerPort}${apiEndpoints.ha.nodes}`,
        { silent: true },
      )
      .assertSuccess()
      .stdout.trim();
    let parsed: Partial<HaNodesResponse> | null;

    try {
      parsed = JSON.parse(stdout) as Partial<HaNodesResponse> | null;
    } catch {
      throw new Error(`"${podName}" did not answer ${apiEndpoints.ha.nodes} with JSON, got: ${stdout}`);
    }

    // `curl -sk` exits 0 on a 401 or a 500, whose body is valid JSON too.
    if (!Array.isArray(parsed?.nodes) || typeof parsed.expected_nodes !== 'number') {
      throw new Error(`"${podName}" answered ${apiEndpoints.ha.nodes} with an invalid body, got: ${stdout}`);
    }

    return parsed as HaNodesResponse;
  };

  /** Connected pmm-agents and their replica: a PMM Server pod's own, a PMM Client pod's the leader (via HAProxy). */
  pmmAgentConnections = async (
    api: Api,
    leader: string,
    serverPodNames: string[],
    timeout: Timeouts = Timeouts.TWO_MINUTES,
  ): Promise<HaPmmAgentConnection[]> => {
    const [clientPod] = this.clientPodNames();

    if (!clientPod) throw new Error('The pmm-ha chart runs no PMM Client pods');

    const clientNode = this.clientNodeName(clientPod);
    const connected = await api.inventoryApi.waitForPmmAgentsConnected(
      [...serverPodNames, clientNode],
      timeout,
    );

    return connected.map((agent) =>
      agent.nodeName === clientNode
        ? { ...agent, hostname: clientPod, replica: leader }
        : { ...agent, hostname: agent.nodeName, replica: agent.nodeName },
    );
  };

  podNames = (): string[] => this.k8sHelper.getPodNames(pmmServerPodSelector).sort();

  /** The chart defaults `k8sClusterId` to it and names its pg-db cluster after it. */
  releaseName = (): string =>
    this.k8sHelper
      .execSilent(
        `get statefulset ${this.statefulSetName()} '--output=jsonpath={.metadata.labels.app\\.kubernetes\\.io/instance}'`,
      )
      .assertSuccess()
      .stdout.trim();

  /** Like {@link nodesFromPod}, for any call: the pod itself answers, not the leader HAProxy routes to. */
  requestFromPod = (
    podName: string,
    method: 'GET' | 'POST',
    endpoint: string,
    body?: object,
  ): { body: string; status: number } => {
    const data = body
      ? ` -H 'Content-Type: application/json' -d ${CliHelper.shellQuote(JSON.stringify(body))}`
      : '';
    const lines = this.k8sHelper
      .execInPod(
        podName,
        `curl -sk -X ${method} -w '\\n%{http_code}' -H "Authorization: Basic ${GrafanaHelper.getToken()}"${data} https://127.0.0.1:${pmmServerPort}${endpoint}`,
        { silent: true },
      )
      .assertSuccess()
      .stdout.trimEnd()
      .split('\n');

    return { body: lines.slice(0, -1).join('\n'), status: Number(lines.at(-1)) };
  };

  /** @param since server-clock epoch seconds, as `prometheusApi.waitForServerTime()` returns */
  servicesRunningAndReporting = async (api: Api, since: number): Promise<string[]> => {
    const running = await this.servicesRunning(api);
    const reporting = await this.servicesReporting(api, since);

    return running.filter((serviceName) => reporting.includes(serviceName)).sort();
  };

  /** Looked up by label, not hardcoded: the name is the Helm release name. */
  statefulSetName = (): string => {
    const names = this.k8sHelper.getStatefulSetNames(pmmServerPodSelector);

    if (names.length !== 1) {
      throw new Error(
        `Expected exactly one StatefulSet matching "${pmmServerPodSelector}", got: ${
          names.length ? names.join(', ') : 'none'
        }`,
      );
    }

    return names[0];
  };

  /** Fails when the pod logged no supervisord start, or Grafana exited since the last one. */
  verifyGrafanaDidNotExit = (podName: string) => {
    expect(
      this.countLogLines(podName, supervisordLog, supervisordStarted),
      `${podName} must have logged a supervisord start`,
    ).toBeGreaterThan(0);
    expect(
      this.countLogLines(podName, supervisordLog, grafanaExited, supervisordStarted),
      `Grafana exits on ${podName}`,
    ).toEqual(0);
  };

  verifyHaEnabled = async (haApi: HaApi): Promise<void> =>
    await pmmTest.step('Verify HA mode is enabled', async () => {
      expect(await haApi.getStatus()).toEqual('Enabled');
    });

  verifyServicesReportAgain = async (api: Api, services: string[]): Promise<void> =>
    await pmmTest.step(`Verify the ${services.length} monitored services run and report again`, async () => {
      const since = await api.prometheusApi.waitForServerTime();

      await expect(async () => {
        const reporting = await this.servicesRunningAndReporting(api, since);

        expect(
          services.filter((serviceName) => !reporting.includes(serviceName)),
          'Every service that reported before must run and report again',
        ).toEqual([]);
      }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.FIVE_MINUTES });
    });

  /**
   * One leader, agreed on by all three sources: the per-pod health check, the
   * `pmm_ha_leader_status` sum and `/v1/ha/nodes`.
   *
   * @param   podNames  every pod that must be in the cluster
   * @returns the pod that leads
   */
  verifySingleLeader = async (haApi: HaApi, podNames: string[]): Promise<string> =>
    await pmmTest.step('Verify the cluster has exactly one leader', async () => {
      const leader = await this.waitForLeaderChange(undefined, Timeouts.FIVE_MINUTES);

      await haApi.waitForLeaderStatusSum(1, Timeouts.TWO_MINUTES);
      expect(await haApi.getNodeNames(), 'Every pod must be in the HA cluster').toEqual(podNames);
      expect(
        (await haApi.getLeaderNode())?.node_name,
        `${apiEndpoints.ha.nodes} must name the pod that answers the leader health check`,
      ).toEqual(leader);

      return leader;
    });

  /**
   * Asked of the pod itself rather than through HAProxy, which only ever answers
   * from the leader - so this is what each replica actually serves.
   */
  versionFromPod = (podName: string): string => {
    // --fail, because without it curl exits 0 on a 401 or 503 whose body is still
    // JSON: `version` then comes back undefined and the caller reports a version
    // mismatch instead of a pod that refused the request.
    const result = this.k8sHelper.execInPod(
      podName,
      `curl -sk --fail -u ${curlCredentials()} https://127.0.0.1:${pmmServerPort}${apiEndpoints.server.version}`,
      { silent: true },
    );
    const body = result.stdout.trim();
    const version = parseVersion(body);

    if (typeof version !== 'string') {
      throw new Error(
        `Pod "${podName}" did not serve ${apiEndpoints.server.version}: curl exited ${result.code}, ` +
          `body ${body || '(empty)'}${result.stderr.trim() ? `, stderr ${result.stderr.trim()}` : ''}`,
      );
    }

    return version;
  };

  /**
   * Ready pods, and even an elected leader, are not yet reachable: HAProxy has to
   * re-run its health check and re-point first.
   */
  waitForApiServing = async (haApi: HaApi, timeout: Timeouts = Timeouts.TWO_MINUTES): Promise<void> => {
    await expect(async () => {
      expect(await haApi.getStatus()).toEqual('Enabled');
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout });
  };

  /**
   * `toPass`, not `expect.poll`: {@link leaderFromPods} throws mid-election, when
   * no pod answers 200 and the restarting pod cannot be `exec`ed into at all.
   *
   * @param   previousLeader  leader to wait away from; omit to accept any leader
   */
  waitForLeaderChange = async (
    previousLeader?: string,
    timeout: Timeouts = Timeouts.FIVE_MINUTES,
  ): Promise<string> => {
    let leader = '';

    await expect(async () => {
      leader = this.leaderFromPods();

      expect(leader, `Leadership must move off "${previousLeader}"`).not.toEqual(previousLeader);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout });

    return leader;
  };

  /**
   * `kubectl wait` fails outright on pods the StatefulSet has not recreated yet.
   * The pods are OrderedReady, so they come up one at a time: 0 -> 3 is the slow
   * path at roughly two minutes.
   */
  waitForReadyPods = async (replicas: number, timeout: Timeouts = Timeouts.FIVE_MINUTES): Promise<void> => {
    await expect
      .poll(() => this.k8sHelper.getPods(pmmServerPodSelector).filter((pod) => pod.ready).length, {
        message: `The HA cluster must have ${replicas} ready pods`,
        timeout,
      })
      .toEqual(replicas);
  };

  /**
   * @param   since server-clock epoch seconds, as `prometheusApi.waitForServerTime()` returns
   * @returns every running service, once each of them reports
   */
  waitForRunningServicesReporting = async (api: Api, since: number): Promise<string[]> => {
    let services: string[] = [];

    await expect(async () => {
      const running = await this.servicesRunning(api);
      const reporting = await this.servicesReporting(api, since);

      expect(running.length, 'At least one service must be monitored').toBeGreaterThan(0);
      expect(
        running.filter((serviceName) => !reporting.includes(serviceName)),
        'Every running service must report',
      ).toEqual([]);
      services = [...running].sort();
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.TEN_MINUTES });

    return services;
  };

  // Hits the pod directly rather than through HAProxy, which only ever routes
  // to whichever pod passes this same check.
  private isLeader = (podName: string): boolean =>
    this.k8sHelper
      .execInPod(
        podName,
        `curl -sk -o /dev/null -w "%{http_code}" https://127.0.0.1:${pmmServerPort}${apiEndpoints.server.leaderHealthCheck}`,
        { silent: true },
      )
      .stdout.trim() === '200';

  private servicesReporting = async (api: Api, since: number): Promise<string[]> =>
    (
      await api.prometheusApi.instantQuery('max by (service_name) (timestamp(up{service_name!=""} == 1))', {
        nocache: '1',
      })
    )
      .filter((sample) => Number(sample.value[1]) > since)
      .map((sample) => sample.metric.service_name);

  private servicesRunning = async (api: Api): Promise<string[]> =>
    (await api.inventoryApi.getServices()).services
      .filter((service) => {
        const agents = service.agents.filter((agent) => agent.agent_type !== 'pmm-agent');

        return agents.length > 0 && agents.every((agent) => agent.status === AgentStatus.running);
      })
      .map((service) => service.service_name);
}

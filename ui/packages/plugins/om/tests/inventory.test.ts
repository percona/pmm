/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { describe, expect, it } from 'vitest';
import { SCAN_ERROR_KIND, SERVICE_SCAN_ERROR_KIND } from '../src/constants';
import {
  ageSeconds,
  databaseState,
  describeScanFailure,
  describeServiceScanFailure,
  expectedScanSeconds,
  groupRuns,
  isBoundedPeriod,
  isFailing,
  isRunPeriod,
  isScanHeld,
  joinServiceInventory,
  keepGroupIds,
  notRunningScanAt,
  periodSince,
  processReadAt,
  repoReachability,
  scanErrorCode,
  scopesOverlap,
  serverRunning,
  toHostRows,
  importableServicesOf,
  releasableClustersOf,
  uninstallableClustersOf,
} from '../src/inventory';
import type {
  OmInventoryFreshness,
  OmInventoryHost,
  OmInventoryRun,
  OmTopologyRunStatus,
  OmInventoryService,
  OmServiceRow,
  OmUnregisteredMongod,
} from '../src/types';

const freshness = (
  overrides: Partial<OmInventoryFreshness> = {}
): OmInventoryFreshness => ({
  first_seen_at: '2026-08-17T09:00:00Z',
  last_attempt_at: '2026-08-18T09:00:00Z',
  last_success_at: '2026-08-18T09:00:00Z',
  failing_since: null,
  consecutive_failures: 0,
  last_error: null,
  ...overrides,
});

const mongod = (
  overrides: Partial<OmUnregisteredMongod> = {}
): OmUnregisteredMongod => ({
  port: 27018,
  config_path: '/etc/mongod-node.conf',
  argv: '/usr/bin/mongod --config /etc/mongod-node.conf',
  program: 'mongod',
  pid: 10,
  ...overrides,
});

const service = (
  overrides: Partial<OmInventoryService> = {}
): OmInventoryService => ({
  service_id: 'svc-1',
  node_id: 'node-1',
  name: 'db00',
  port: 27017,
  role: null,
  installed_version: '7.0.39-21',
  running_version: '7.0.39-21',
  config_path: '/etc/mongod-node.conf',
  argv: '/usr/bin/mongod',
  probe_status: 'ok',
  server_running: true,
  uptime_seconds: 100,
  replication_set: 'rs0',
  observed: {},
  freshness: freshness(),
  ...overrides,
});

const host = (overrides: Partial<OmInventoryHost> = {}): OmInventoryHost => ({
  node_id: 'node-1',
  name: 'db00',
  address: '10.0.0.1',
  executor_host: 'db00',
  os: 'Ubuntu 24.04.3 LTS',
  kernel: '6.17.0-35-generic',
  executor: {
    registered: true,
    reachable: true,
    driver_healthy: true,
    detail: null,
  },
  unregistered_mongods: [],
  observed: {},
  freshness: freshness(),
  services: [],
  pmm_agent_connected: true,
  automation_eligible: true,
  automation_blocked_reasons: [],
  automation_blocked_by_design: false,
  is_pmm_server_node: false,
  supported_mongodb_versions: ['7.0', '8.0'],
  uninstalling: false,
  ...overrides,
});

const snapshotService = (overrides: Partial<OmServiceRow> = {}): OmServiceRow =>
  ({
    service_id: 'svc-1',
    service_name: 'db00',
    host: 'node00',
    version: '7.0.39-21',
    env_name: 'prod',
    cluster_name: 'rs0',
    ...overrides,
  }) as OmServiceRow;

describe('databaseState', () => {
  it('reports a host with a registered service as having one', () => {
    expect(databaseState(host({ services: [service()] }))).toBe('has_service');
  });

  it('reports a host with nothing on it as installable', () => {
    expect(databaseState(host())).toBe('installable');
  });

  /**
   * The case the whole three-state column exists for.
   *
   * An arbiter that was not added to PMM leaves the host looking identical to a bare
   * pmm-client in PMM's own inventory: same node type, same agents, no services.
   * Calling it installable would invite someone to put a database on a port already
   * in use.
   */
  it('does not call a host with an unregistered mongod installable', () => {
    const arbiter = host({ unregistered_mongods: [mongod()] });

    expect(databaseState(arbiter)).toBe('unregistered_only');
  });

  it('prefers a registered service when a host has both', () => {
    const both = host({
      services: [service()],
      unregistered_mongods: [mongod({ port: 27018 })],
    });

    // The arbiter still shows in its own column; the state answers "is there a
    // database PMM knows about", and here there is.
    expect(databaseState(both)).toBe('has_service');
  });
});

describe('repoReachability', () => {
  it('reads the record the probe stored', () => {
    const withRepo = host({
      observed: {
        repo: {
          url: 'https://repo.percona.com/percona/yum/PERCONA-PACKAGING-KEY',
          reachable: true,
          status_code: 200,
          latency_ms: 141,
          proxy: null,
          error: null,
        },
      },
    });

    expect(repoReachability(withRepo)).toEqual({
      url: 'https://repo.percona.com/percona/yum/PERCONA-PACKAGING-KEY',
      reachable: true,
      status_code: 200,
      latency_ms: 141,
      proxy: null,
      error: null,
    });
  });

  it('carries the proxy and the reason when the fetch failed', () => {
    const blocked = host({
      observed: {
        repo: {
          reachable: false,
          proxy: 'http://proxy.internal:3128',
          error: 'HTTP 403: Forbidden',
        },
      },
    });

    const repo = repoReachability(blocked);

    expect(repo?.reachable).toBe(false);
    expect(repo?.proxy).toBe('http://proxy.internal:3128');
    expect(repo?.error).toBe('HTTP 403: Forbidden');
  });

  /**
   * `observed` is an untyped bag by design, so nothing upstream promises this key
   * exists or that it is an object. A host probed before the check was added has no
   * `repo` at all, and that must read as "not known" rather than "unreachable" - the
   * difference between a host nobody has asked and a host that answered no.
   */
  it('returns null when the host has never reported one', () => {
    expect(repoReachability(host())).toBeNull();
    expect(repoReachability(host({ observed: { repo: null } }))).toBeNull();
    expect(repoReachability(host({ observed: { repo: 'yes' } }))).toBeNull();
    expect(repoReachability(host({ observed: { repo: [] } }))).toBeNull();
  });

  it('treats a missing reachable flag as not reachable', () => {
    const partial = host({ observed: { repo: { url: 'https://x' } } });

    expect(repoReachability(partial)?.reachable).toBe(false);
  });
});

describe('toHostRows', () => {
  it('derives the state, the count and the repository per host', () => {
    const rows = toHostRows([
      host({ services: [service(), service({ service_id: 'svc-2' })] }),
      host({ node_id: 'node-2', name: 'pmm-client-node00' }),
    ]);

    expect(rows[0].database_state).toBe('has_service');
    expect(rows[0].service_count).toBe(2);
    expect(rows[1].database_state).toBe('installable');
    expect(rows[1].repo).toBeNull();
  });

  it('returns nothing while the estate is still loading', () => {
    expect(toHostRows(undefined)).toEqual([]);
  });
});

describe('uninstallableClustersOf', () => {
  const installed = (overrides: Partial<OmInventoryService> = {}) =>
    service({
      om_cluster_id: 'cluster-a',
      cluster_origin: 'installed',
      cluster_kind: 'replica_set',
      replication_set: 'rs-a',
      ...overrides,
    });

  it('offers one entry per installed replica-set cluster the host carries', () => {
    const clusters = uninstallableClustersOf({
      services: [installed(), installed({ service_id: 'svc-2' })],
    });
    expect(clusters).toEqual([{ cluster_id: 'cluster-a', name: 'rs-a' }]);
  });

  it('offers one item per distinct cluster on a host with several', () => {
    const clusters = uninstallableClustersOf({
      services: [
        installed(),
        installed({
          service_id: 'svc-b',
          om_cluster_id: 'cluster-b',
          replication_set: 'rs-b',
        }),
      ],
    });
    expect(clusters.map((entry) => entry.cluster_id)).toEqual([
      'cluster-a',
      'cluster-b',
    ]);
  });

  it('excludes imported, sharded and unmanaged services', () => {
    expect(
      uninstallableClustersOf({
        services: [
          installed({ cluster_origin: 'imported' }),
          installed({ service_id: 's2', cluster_kind: 'sharded' }),
          service({ service_id: 's3' }),
        ],
      })
    ).toEqual([]);
  });

  it('falls back to the cluster id when a member carries no replica-set label', () => {
    expect(
      uninstallableClustersOf({
        services: [installed({ replication_set: null })],
      })
    ).toEqual([{ cluster_id: 'cluster-a', name: 'cluster-a' }]);
  });
});

describe('releasableClustersOf', () => {
  const managed = (overrides: Partial<OmInventoryService> = {}) =>
    service({
      om_cluster_id: 'cluster-a',
      cluster_origin: 'imported',
      cluster_kind: 'replica_set',
      cluster_status: 'managed',
      replication_set: 'rs-a',
      ...overrides,
    });

  it('offers one entry per managed replica-set cluster, of either origin', () => {
    const clusters = releasableClustersOf({
      services: [
        managed(),
        managed({ service_id: 'svc-2', cluster_origin: 'installed' }),
      ],
    });
    expect(clusters).toEqual([{ cluster_id: 'cluster-a', name: 'rs-a' }]);
  });

  it('excludes monitored, importing, sharded and unmanaged services', () => {
    expect(
      releasableClustersOf({
        services: [
          managed({ cluster_status: 'monitored' }),
          managed({ service_id: 's2', cluster_status: 'importing' }),
          managed({ service_id: 's3', cluster_kind: 'sharded' }),
          service({ service_id: 's4' }),
        ],
      })
    ).toEqual([]);
  });

  it('falls back to the cluster id when a member carries no replica-set label', () => {
    expect(
      releasableClustersOf({
        services: [managed({ replication_set: null })],
      })
    ).toEqual([{ cluster_id: 'cluster-a', name: 'cluster-a' }]);
  });
});

describe('importableServicesOf', () => {
  it('offers a seed per monitored replica set, with no managed record', () => {
    expect(
      importableServicesOf({
        services: [service({ service_id: 'svc-1', replication_set: 'rs-a' })],
      })
    ).toEqual([{ service_id: 'svc-1', name: 'rs-a' }]);
  });

  it('offers a PMM-installed cluster still only monitored', () => {
    expect(
      importableServicesOf({
        services: [
          service({
            service_id: 'svc-1',
            replication_set: 'rs-a',
            om_cluster_id: 'cluster-a',
            cluster_origin: 'installed',
            cluster_kind: 'replica_set',
            cluster_status: 'monitored',
          }),
        ],
      })
    ).toEqual([{ service_id: 'svc-1', name: 'rs-a' }]);
  });

  it('excludes managed, importing, sharded and standalone services', () => {
    expect(
      importableServicesOf({
        services: [
          service({
            service_id: 's1',
            replication_set: 'rs-a',
            om_cluster_id: 'c1',
            cluster_kind: 'replica_set',
            cluster_status: 'managed',
          }),
          service({
            service_id: 's2',
            replication_set: 'rs-b',
            om_cluster_id: 'c2',
            cluster_kind: 'replica_set',
            cluster_status: 'importing',
          }),
          service({
            service_id: 's3',
            replication_set: 'rs-c',
            cluster_kind: 'sharded',
            cluster_status: 'monitored',
          }),
          service({ service_id: 's4', replication_set: null }),
        ],
      })
    ).toEqual([]);
  });

  it('offers one seed per replica set on a host carrying several members', () => {
    expect(
      importableServicesOf({
        services: [
          service({ service_id: 'svc-1', replication_set: 'rs-a' }),
          service({ service_id: 'svc-2', replication_set: 'rs-a' }),
        ],
      }).map((seed) => seed.name)
    ).toEqual(['rs-a']);
  });
});

describe('joinServiceInventory', () => {
  it('joins on the service id with no matching rule', () => {
    const rows = joinServiceInventory(
      [snapshotService()],
      [service({ service_id: 'svc-1', installed_version: '7.0.40-22' })]
    );

    expect(rows[0].inventory?.installed_version).toBe('7.0.40-22');
  });

  /**
   * Rows come from the snapshot, so a service PMM has registered since the last sweep
   * still appears - with its probe columns unavailable rather than the row missing.
   * Dropping it would make the Services page quietly narrower than PMM's own
   * inventory, which is the opposite of what joining a second source is for.
   */
  it('keeps a service the estate has never probed', () => {
    const rows = joinServiceInventory([snapshotService()], []);

    expect(rows).toHaveLength(1);
    expect(rows[0].inventory).toBeNull();
  });

  /**
   * The mirror image: the estate keeps rows for services PMM no longer has, because a
   * `setup --force` re-registration mints new ids and nothing prunes the old ones.
   * Those belong behind the Hosts page's delete action, not silently added to a table
   * of what PMM currently monitors.
   */
  it('does not invent a row for an estate entry PMM no longer has', () => {
    const rows = joinServiceInventory(
      [snapshotService()],
      [service({ service_id: 'svc-1' }), service({ service_id: 'svc-gone' })]
    );

    expect(rows.map((row) => row.service_id)).toEqual(['svc-1']);
  });

  it('survives an estate that has not loaded yet', () => {
    expect(joinServiceInventory([snapshotService()], undefined)).toHaveLength(
      1
    );
  });
});

describe('ageSeconds', () => {
  const now = Date.parse('2026-08-18T12:00:00Z');

  it('measures back from now', () => {
    expect(ageSeconds('2026-08-18T11:59:00Z', now)).toBe(60);
  });

  it('reports null for a row that has never answered', () => {
    expect(ageSeconds(null, now)).toBeNull();
    expect(ageSeconds(undefined, now)).toBeNull();
    expect(ageSeconds('not a date', now)).toBeNull();
  });

  /**
   * A host clock a few seconds ahead of the browser's is ordinary. Reporting "in -4
   * seconds" would read as a bug in this page rather than as the clock skew it is.
   */
  it('clamps a timestamp in the future to zero', () => {
    expect(ageSeconds('2026-08-18T12:00:04Z', now)).toBe(0);
  });
});

describe('isFailing', () => {
  it('is true while a row has not succeeded since its first failure', () => {
    const failing = host({
      freshness: freshness({
        failing_since: '2026-08-15T09:00:00Z',
        consecutive_failures: 37,
        last_success_at: null,
      }),
    });

    expect(isFailing(failing)).toBe(true);
  });

  it('is false for a healthy row', () => {
    expect(isFailing(host())).toBe(false);
  });

  /**
   * Reads `failing_since` rather than the counter. They are reset together, so the
   * counter looks like an equivalent test - but only the timestamp answers "since
   * when", and a row that has failed exactly once is still failing.
   */
  it('is true after a single failure, before any count builds up', () => {
    const once = host({
      freshness: freshness({
        failing_since: '2026-08-18T11:00:00Z',
        consecutive_failures: 1,
      }),
    });

    expect(isFailing(once)).toBe(true);
  });
});

describe('periodSince', () => {
  const now = new Date('2026-08-25T12:34:56.000Z');

  it('returns fifteen minutes back', () => {
    expect(periodSince('15m', now)).toBe('2026-08-25T12:19:56.000Z');
  });

  it('returns thirty minutes back', () => {
    expect(periodSince('30m', now)).toBe('2026-08-25T12:04:56.000Z');
  });

  it('returns one hour back', () => {
    expect(periodSince('1h', now)).toBe('2026-08-25T11:34:56.000Z');
  });

  it('returns four hours back', () => {
    expect(periodSince('4h', now)).toBe('2026-08-25T08:34:56.000Z');
  });

  it('returns eight hours back', () => {
    expect(periodSince('8h', now)).toBe('2026-08-25T04:34:56.000Z');
  });

  it("returns today's local midnight, not a rolling twenty-four hours", () => {
    const midnight = new Date(now);
    midnight.setHours(0, 0, 0, 0);
    expect(periodSince('today', now)).toBe(midnight.toISOString());
  });

  it('returns seven days back for last week', () => {
    expect(periodSince('week', now)).toBe('2026-08-18T12:34:56.000Z');
  });

  it('returns thirty days back for last month', () => {
    expect(periodSince('month', now)).toBe('2026-07-26T12:34:56.000Z');
  });

  it('omits the bound for all', () => {
    expect(periodSince('all', now)).toBeUndefined();
  });

  it('recognises the configured windows and nothing else', () => {
    expect(isRunPeriod('week')).toBe(true);
    expect(isRunPeriod('15m')).toBe(true);
    expect(isRunPeriod('today')).toBe(true);
    expect(isRunPeriod('year')).toBe(false);
    expect(isRunPeriod(null)).toBe(false);
  });

  it('is bounded for every period except all', () => {
    expect(isBoundedPeriod('15m')).toBe(true);
    expect(isBoundedPeriod('today')).toBe(true);
    expect(isBoundedPeriod('week')).toBe(true);
    expect(isBoundedPeriod('all')).toBe(false);
  });
});

describe('scanErrorCode', () => {
  it('passes a known code through', () => {
    expect(scanErrorCode('environment_setup_failed')).toBe(
      'environment_setup_failed'
    );
  });

  // A newer server's code and an older server's silence read the same: raw error,
  // no advice.
  it.each([['something_new'], [null], [undefined], ['toString']])(
    'reads %s as unknown',
    (code) => {
      expect(scanErrorCode(code)).toBe('unknown');
    }
  );
});

describe('describeScanFailure', () => {
  const now = Date.parse('2026-10-07T10:24:05Z');

  it('is null for a row that is not failing, whatever its last error says', () => {
    expect(
      describeScanFailure(freshness({ last_error: 'stale' }), now)
    ).toBeNull();
  });

  // Keyed on failing_since, not last_success_at: the never-succeeded node is the one
  // that most needs this.
  it('describes a node that has never succeeded', () => {
    const failure = describeScanFailure(
      freshness({
        last_success_at: null,
        failing_since: '2026-10-07T08:24:05Z',
        consecutive_failures: 4,
        last_error: 'scan failed: boom\nTraceback ...',
        last_error_code: 'scan_crashed',
        last_run_id: 'run-1',
      }),
      now
    );

    expect(failure).toMatchObject({
      code: 'scan_crashed',
      label: 'Scan crashed',
      shortReason: 'Scan crashed',
      error: 'scan failed: boom\nTraceback ...',
      failingForSeconds: 7200,
      consecutiveFailures: 4,
      runId: 'run-1',
    });
    expect(failure?.hint).toMatch(/crashed on the node/);
  });

  it('falls back to the first line of the raw error, cut short, with no hint', () => {
    const long = 'x'.repeat(200);
    const failure = describeScanFailure(
      freshness({
        failing_since: '2026-10-07T08:24:05Z',
        consecutive_failures: 1,
        last_error: `${long}\nsecond line`,
      }),
      now
    );

    expect(failure?.code).toBe('unknown');
    expect(failure?.hint).toBeNull();
    expect(failure?.runId).toBeNull();
    expect(failure?.shortReason.length).toBe(80);
    expect(failure?.shortReason.endsWith('…')).toBe(true);
    expect(failure?.error).toBe(`${long}\nsecond line`);
  });
});

describe('describeServiceScanFailure', () => {
  const now = Date.parse('2026-10-07T10:24:05Z');

  it.each(Object.keys(SERVICE_SCAN_ERROR_KIND))(
    'words %s for the service, with a hint',
    (code) => {
      const failure = describeServiceScanFailure(
        freshness({
          failing_since: '2026-10-07T08:24:05Z',
          consecutive_failures: 1,
          last_error: 'raw detail',
          last_error_code: code,
        }),
        now
      );

      expect(failure?.code).toBe(code);
      expect(failure?.hint).toBeTruthy();
      expect(failure?.hint).not.toMatch(/\bthis node\b/);
      // The raw error can be blank, so no hint may point at it.
      expect(failure?.hint).not.toMatch(/\babove\b/);
      // A router row reads the same hint, and a router runs mongos.
      expect(failure?.hint).not.toMatch(/\bmongod\b(?! or mongos)/);
    }
  );

  // The node's no_output hint says "nothing about this node"; a service row
  // reading it would send the reader to the node when the service is what is missing.
  it('does not reuse the node hint for no_output', () => {
    const failure = describeServiceScanFailure(
      freshness({
        failing_since: '2026-10-07T08:24:05Z',
        consecutive_failures: 1,
        last_error_code: 'no_output',
      }),
      now
    );

    expect(failure?.hint).not.toBe(SCAN_ERROR_KIND.no_output.hint);
    expect(failure?.hint).toMatch(/this service/);
  });
});

describe('processReadAt, serverRunning and notRunningScanAt', () => {
  const inventory = (
    overrides: Partial<OmInventoryService> = {},
    fresh: Partial<OmInventoryFreshness> = {}
  ): OmInventoryService => ({
    service_id: 's1',
    node_id: 'n1',
    observed: {},
    server_running: false,
    freshness: freshness({
      last_attempt_at: '2026-10-07T10:00:00Z',
      last_success_at: '2026-10-07T09:00:00Z',
      ...fresh,
    }),
    ...overrides,
  });
  const failing = (code: string) => ({
    failing_since: '2026-10-07T10:00:00Z',
    consecutive_failures: 1,
    last_error_code: code,
  });

  it('dates a healthy scan by its success', () => {
    expect(processReadAt(inventory())).toBe('2026-10-07T09:00:00Z');
  });

  it.each([
    ['database_unreachable'],
    ['database_auth_failed'],
    ['database_error'],
  ])('dates a %s failure by the attempt, which read the process', (code) => {
    expect(processReadAt(inventory({}, failing(code)))).toBe(
      '2026-10-07T10:00:00Z'
    );
  });

  it('trusts not running from a scan that could not reach the server', () => {
    const unreachable = inventory({}, failing('database_unreachable'));

    expect(serverRunning(unreachable)).toBe(false);
    expect(notRunningScanAt(unreachable)).toBe('2026-10-07T10:00:00Z');
  });

  // A server answered these scans, so a false is an unmatched process, not a stopped one.
  it.each([
    ['healthy', {}],
    ['database_auth_failed', failing('database_auth_failed')],
    ['database_error', failing('database_error')],
  ])(
    'ignores not running from a %s scan that reached the server',
    (_, fresh) => {
      expect(serverRunning(inventory({}, fresh))).toBeNull();
      expect(notRunningScanAt(inventory({}, fresh))).toBeNull();
    }
  );

  // These never reached the service, so the stored reading is an older scan's.
  it.each([
    ['timed_out'],
    ['no_output'],
    ['scan_crashed'],
    ['environment_setup_failed'],
    ['unknown'],
  ])('cannot date the reading after a %s failure', (code) => {
    expect(processReadAt(inventory({}, failing(code)))).toBeNull();
    expect(notRunningScanAt(inventory({}, failing(code)))).toBeNull();
  });

  it.each([[true], [null], [undefined]])(
    'says nothing for server_running %s',
    (running) => {
      expect(
        notRunningScanAt(inventory({ server_running: running }))
      ).toBeNull();
    }
  );

  it('says nothing without a scan row', () => {
    expect(notRunningScanAt(null)).toBeNull();
  });
});

/** A finished scan that failed on `failing`, over `scope`. */
const scan = (
  run_id: string,
  status: OmTopologyRunStatus = 'RUN_STATUS_PARTIAL',
  failing: string[] = ['n2'],
  scope: string[] = []
): OmInventoryRun => ({
  run_id,
  status,
  start_time: '2026-10-07T12:00:00Z',
  end_time: '2026-10-07T12:00:30Z',
  scope,
  counts: {
    total_hosts: 3,
    probeable_hosts: 3,
    answered_hosts: 3 - failing.length,
    finished_hosts: 3,
    total_services: 0,
    resolved_services: 0,
    answered_services: 0,
    orphaned_services: 0,
  },
  failing_nodes: failing.map((node_id) => ({ node_id, name: node_id })),
});

describe('groupRuns', () => {
  const ids = (runs: OmInventoryRun[]) =>
    groupRuns(runs).map((group) => group.runs.map((run) => run.run_id));

  it('collapses consecutive scans that failed on the same nodes', () => {
    expect(ids([scan('c'), scan('b'), scan('a')])).toEqual([['c', 'b', 'a']]);
  });

  it('splits where the failing nodes change', () => {
    expect(
      ids([scan('c', undefined, ['n2', 'n3']), scan('b'), scan('a')])
    ).toEqual([['c'], ['b', 'a']]);
  });

  it('keeps one row when a rename reorders the same failing nodes', () => {
    expect(
      ids([
        scan('b', undefined, ['n3', 'n2']),
        scan('a', undefined, ['n2', 'n3']),
      ])
    ).toEqual([['b', 'a']]);
  });

  it('keeps a recovery between two failures as its own row', () => {
    expect(
      ids([scan('c'), scan('b', 'RUN_STATUS_SUCCESS', []), scan('a')])
    ).toEqual([['c'], ['b'], ['a']]);
  });

  it('starts a new row when a scan finds more nodes or services', () => {
    const found = (run_id: string, nodes: number, services: number) => {
      const base = scan(run_id, 'RUN_STATUS_SUCCESS', []);
      return {
        ...base,
        counts: {
          ...base.counts,
          total_hosts: nodes,
          probeable_hosts: nodes,
          answered_hosts: nodes,
          total_services: services,
        },
      };
    };

    expect(
      ids([
        found('d', 14, 3),
        found('c', 14, 3),
        found('b', 14, 2),
        found('a', 10, 2),
      ])
    ).toEqual([['d', 'c'], ['b'], ['a']]);
  });

  it('never folds a one-node scan into full ones', () => {
    expect(ids([scan('b', undefined, ['n2'], ['n2']), scan('a')])).toEqual([
      ['b'],
      ['a'],
    ]);
  });

  it('leaves a running scan on its own', () => {
    expect(
      ids([
        scan('b', 'RUN_STATUS_RUNNING', []),
        scan('a', 'RUN_STATUS_RUNNING', []),
      ])
    ).toEqual([['b'], ['a']]);
  });

  it('collapses clean scans too, and keys each group by its newest', () => {
    const groups = groupRuns([
      scan('b', 'RUN_STATUS_SUCCESS', []),
      scan('a', 'RUN_STATUS_SUCCESS', []),
    ]);
    expect(groups.map((group) => group.id)).toEqual(['b']);
  });
});

describe('keepGroupIds', () => {
  const group = (...ids: string[]) => ({
    id: ids[0],
    runs: ids.map((id) => scan(id)),
  });

  it('keeps the id of the group a new scan joins, after its oldest scan leaves', () => {
    expect(
      keepGroupIds([group('d', 'c', 'b')], [group('c', 'b', 'a')])
    ).toEqual([{ ...group('d', 'c', 'b'), id: 'c' }]);
  });

  it("keeps the older group's id when a scan seen running joins a one-scan group", () => {
    expect(
      keepGroupIds([group('r', 'c')], [group('r'), group('c')])[0].id
    ).toBe('c');
  });

  it("keeps the bigger group's id when a finished scan joins it", () => {
    expect(
      keepGroupIds([group('r', 'c', 'b')], [group('r'), group('c', 'b')])[0].id
    ).toBe('c');
  });

  it('gives a group with no earlier scans its own id, and two groups never one id', () => {
    const kept = keepGroupIds([group('e'), group('d', 'c')], [group('c', 'b')]);

    expect(kept.map((g) => g.id)).toEqual(['e', 'c']);
  });

  it('leaves a group its own id when an older cached page splits the group that kept it', () => {
    // On the cached page r was still running, so it had not joined c yet.
    const earlier = [{ ...group('r', 'c'), id: 'c' }];

    expect(
      keepGroupIds([group('r'), group('c')], earlier).map((g) => g.id)
    ).toEqual(['r', 'c']);
  });
});

describe('isScanHeld', () => {
  const running = (scope: string[]) =>
    scan(scope.join(','), 'RUN_STATUS_RUNNING', [], scope);

  it('holds the nodes a running scan covers, and none a finished one did', () => {
    const runs = [
      running(['n1']),
      scan('done', 'RUN_STATUS_SUCCESS', [], ['n2']),
    ];

    expect(isScanHeld(runs, ['n1'])).toBe(true);
    expect(isScanHeld(runs, ['n2'])).toBe(false);
    expect(isScanHeld(runs, ['n2', 'n1'])).toBe(true);
  });

  it('holds every node during a scan of every node, and all of them during any scan', () => {
    expect(isScanHeld([running([])], ['n1'])).toBe(true);
    expect(isScanHeld([running(['n1'])], [])).toBe(true);
    expect(isScanHeld([], [])).toBe(false);
  });

  it('holds every node while a request is still being sent', () => {
    expect(isScanHeld([], ['n1'], true)).toBe(true);
  });

  it('collides when either scan is a full one or they share a node', () => {
    expect(scopesOverlap(['n1', 'n2'], ['n2'])).toBe(true);
    expect(scopesOverlap(['n1'], ['n2'])).toBe(false);
  });
});

describe('expectedScanSeconds', () => {
  const scan = (
    seconds: number | null,
    status: OmTopologyRunStatus = 'RUN_STATUS_SUCCESS',
    scope: string[] = []
  ): OmInventoryRun => ({
    run_id: `r${seconds}`,
    status,
    start_time: '2026-10-07T12:00:00Z',
    end_time:
      seconds == null
        ? null
        : new Date(
            Date.parse('2026-10-07T12:00:00Z') + seconds * 1000
          ).toISOString(),
    scope,
    counts: {
      total_hosts: 3,
      probeable_hosts: 3,
      answered_hosts: 3,
      finished_hosts: 3,
      total_services: 0,
      resolved_services: 0,
      answered_services: 0,
      orphaned_services: 0,
    },
  });

  it('takes the middle of the recent scans over the same nodes', () => {
    expect(expectedScanSeconds([scan(40), scan(300), scan(50)], [])).toBe(50);
    expect(expectedScanSeconds([scan(40), scan(60)], [])).toBe(50);
  });

  it('leaves out failed and unfinished scans, and other scopes', () => {
    expect(
      expectedScanSeconds(
        [
          scan(null, 'RUN_STATUS_RUNNING'),
          scan(5, 'RUN_STATUS_FAILED'),
          scan(8, 'RUN_STATUS_SUCCESS', ['node-1']),
          scan(45, 'RUN_STATUS_PARTIAL'),
        ],
        []
      )
    ).toBe(45);
  });

  it('reads only the five most recent', () => {
    expect(
      expectedScanSeconds(
        [
          scan(10),
          scan(10),
          scan(10),
          scan(10),
          scan(10),
          scan(900),
          scan(900),
        ],
        []
      )
    ).toBe(10);
  });

  it('has nothing to say with nothing to go on', () => {
    expect(expectedScanSeconds([], [])).toBeNull();
  });
});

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
import { toClusterRows } from '../topology';
import type {
  OmGetBootstrapRunResponse,
  OmInventoryRun,
  OmInventoryService,
} from '../types';
import {
  inventoryService as inventory,
  replicaSetCluster,
  service,
  topology,
} from '../../tests/fixtures';
import { clusterEvents, pendingRestarts } from './clusterEvents';
import {
  inventoryById,
  memberInventory,
  servicesByNode,
  sharedNodes,
} from './members';

const NOW = Date.parse('2026-11-30T12:00:00Z');

const rs = (overrides = {}) =>
  toClusterRows(
    topology([
      { env_name: 'production', clusters: [replicaSetCluster(overrides)] },
    ])
  )[0];

const members = (inventoryServices: OmInventoryService[], cluster = rs()) =>
  memberInventory(cluster, inventoryById(inventoryServices));

const events = ({
  cluster = rs(),
  inventoryServices = [],
  ...overrides
}: Partial<Parameters<typeof clusterEvents>[0]> & {
  inventoryServices?: OmInventoryService[];
} = {}) =>
  clusterEvents({
    cluster,
    members: members(inventoryServices, cluster),
    sharedNodes: sharedNodes(
      members(inventoryServices, cluster),
      servicesByNode(inventoryServices)
    ),
    installs: [],
    scans: [],
    now: NOW,
    ...overrides,
  });

describe('clusterEvents', () => {
  const run = (
    overrides: Partial<OmGetBootstrapRunResponse>
  ): OmGetBootstrapRunResponse =>
    ({
      run_id: 'run',
      status: 'succeeded',
      replica_set_name: 'rs-reporting',
      mongodb_version: '8.0',
      started_at: '2026-11-29T08:00:00Z',
      finished_at: '2026-11-29T08:20:00Z',
      cluster: 'reporting',
      environment: 'production',
      hosts: [],
      ...overrides,
    }) as OmGetBootstrapRunResponse;

  it('lists this week’s alerts, installs, outages and backup, newest first', () => {
    const cluster = rs({
      services: [
        ...replicaSetCluster().services,
        service({
          service_name: 'rpt-4',
          endpoint: 'rpt-4.eu:27017',
          status: 'SERVICE_STATUS_DOWN',
          last_up_at: '2026-11-30T11:00:00Z',
        }),
      ],
    });

    const listed = events({
      cluster,
      alerts: [
        {
          id: 'lag',
          startsAt: '2026-11-30T10:00:00Z',
          entity: 'rpt-3',
          title: 'Replication lag is high',
        },
      ],
      installs: [
        run({}),
        run({ run_id: 'other', cluster: 'billing' }),
        run({ run_id: 'old', finished_at: '2026-11-01T00:00:00Z' }),
      ],
      lastBackupAt: '2026-11-30T06:00:00Z',
    });

    expect(
      listed.map((event) => [
        event.category,
        event.entity,
        event.text,
        event.source,
      ])
    ).toEqual([
      [
        'stateChange',
        'rpt-4.eu:27017',
        'Stopped reporting; last seen up',
        'Monitoring',
      ],
      ['alert', 'rpt-3', 'Replication lag is high', 'Alerting'],
      ['backup', 'reporting', 'Backup completed', 'PBM'],
      [
        'operation',
        'rs-reporting',
        'MongoDB 8.0 install succeeded',
        'Operations',
      ],
    ]);
  });

  it('names an install as the Automations page does, in this environment only', () => {
    const listed = events({
      installs: [
        run({
          hosts: [
            {
              finalize_steps: [
                { name: 'confirm_monitoring', status: 'running' },
              ],
            },
          ] as unknown as OmGetBootstrapRunResponse['hosts'],
        }),
        run({ run_id: 'staging', environment: 'staging' }),
      ],
    });

    expect(listed.map((event) => event.text)).toEqual([
      'MongoDB 8.0 install running',
    ]);
  });

  it('matches an install without a cluster label by its replica set', () => {
    const listed = events({
      cluster: rs({ name: 'rs-reporting' }),
      installs: [
        run({ cluster: null }),
        run({ run_id: 'labelled', cluster: 'billing' }),
      ],
    });

    expect(listed.map((event) => event.text)).toEqual([
      'MongoDB 8.0 install succeeded',
    ]);
  });

  describe('failed inventory scans', () => {
    const scan = (
      hour: number,
      overrides: Partial<OmInventoryRun> = {}
    ): OmInventoryRun =>
      ({
        run_id: `scan-${hour}`,
        status: 'RUN_STATUS_SUCCESS',
        start_time: `2026-11-30T${String(hour).padStart(2, '0')}:00:00Z`,
        end_time: `2026-11-30T${String(hour).padStart(2, '0')}:05:00Z`,
        scope: [],
        failing_nodes: [],
        ...overrides,
      }) as OmInventoryRun;
    const failingOn = (...nodeIds: string[]) => ({
      status: 'RUN_STATUS_PARTIAL' as const,
      failing_nodes: nodeIds.map((node_id) => ({
        node_id,
        name: `${node_id}-name`,
      })),
    });
    const failingNow = {
      first_seen_at: '2026-11-01T00:00:00Z',
      last_success_at: '2026-11-30T05:05:00Z',
      failing_since: '2026-11-30T06:05:00Z',
      consecutive_failures: 1,
      last_error_code: 'timed_out',
    };
    const inventoryServices = [
      inventory({
        service_id: 'rpt-1-id',
        node_id: 'n1',
        freshness: failingNow,
      }),
      inventory({ service_id: 'rpt-2-id', node_id: 'n2' }),
      inventory({ service_id: 'billing-id', node_id: 'n9' }),
    ];
    const scanEvents = (scans: OmInventoryRun[]) =>
      events({ scans, inventoryServices }).map((event) => [
        event.at,
        event.text,
      ]);

    it('folds consecutive failures on a member’s node into one event, and says why the ongoing one fails', () => {
      expect(
        scanEvents([
          scan(11, { status: 'RUN_STATUS_RUNNING' }),
          scan(10, failingOn('n1')),
          scan(9, { scope: ['n9'] }),
          scan(8, { status: 'RUN_STATUS_SKIPPED' }),
          scan(7, { status: 'RUN_STATUS_FAILED', error: 'nomad down' }),
          scan(6, failingOn('n1', 'n9')),
          scan(5),
          scan(4, failingOn('n1')),
        ])
      ).toEqual([
        [
          '2026-11-30T10:05:00Z',
          'Inventory scan failed 2 times in a row: Scan timed out',
        ],
        ['2026-11-30T04:05:00Z', 'Inventory scan failed'],
      ]);
    });

    it('names the failing node', () => {
      expect(
        events({ scans: [scan(10, failingOn('n1'))], inventoryServices }).map(
          (event) => [event.entity, event.source]
        )
      ).toEqual([['n1-name', 'Inventory']]);
    });

    it('keeps an ongoing failure on a node only this cluster uses', () => {
      expect(
        events({
          scans: [scan(10, failingOn('n1'))],
          inventoryServices: [
            inventory({ service_id: 'rpt-1-id', node_id: 'n1' }),
          ],
        }).map((event) => [event.at, event.text])
      ).toEqual([['2026-11-30T10:05:00Z', 'Inventory scan failed']]);
    });

    it('on a shared node, keeps only an ongoing failure of a member’s own', () => {
      const failures = (memberFreshness = {}) =>
        events({
          scans: [scan(10, failingOn('n1')), scan(5), scan(4, failingOn('n1'))],
          inventoryServices: [
            inventory({
              service_id: 'rpt-1-id',
              node_id: 'n1',
              ...memberFreshness,
            }),
            inventory({ service_id: 'billing-id', node_id: 'n1' }),
          ],
        }).map((event) => [event.at, event.text]);

      expect(failures()).toEqual([]);
      expect(failures({ freshness: failingNow })).toEqual([
        ['2026-11-30T10:05:00Z', 'Inventory scan failed: Scan timed out'],
      ]);
    });

    it('keeps a streak ongoing past a newer failed run that never reached the node', () => {
      expect(
        events({
          scans: [
            scan(11, { status: 'RUN_STATUS_FAILED', error: 'nomad down' }),
            scan(10, failingOn('n1')),
          ],
          inventoryServices: [
            inventory({
              service_id: 'rpt-1-id',
              node_id: 'n1',
              freshness: failingNow,
            }),
            inventory({ service_id: 'billing-id', node_id: 'n1' }),
          ],
        }).map((event) => [event.at, event.text])
      ).toEqual([
        ['2026-11-30T10:05:00Z', 'Inventory scan failed: Scan timed out'],
      ]);
    });

    it('drops a finished streak on a node that runs another cluster’s service', () => {
      expect(
        events({
          scans: [scan(10), scan(9, failingOn('n1'))],
          inventoryServices: [
            inventory({ service_id: 'rpt-1-id', node_id: 'n1' }),
            inventory({ service_id: 'billing-id', node_id: 'n1' }),
          ],
        })
      ).toEqual([]);
    });

    it('leaves out other clusters’ nodes and scans older than a week', () => {
      expect(
        scanEvents([
          scan(10, failingOn('n9')),
          scan(9, {
            ...failingOn('n2'),
            start_time: '2026-11-01T09:00:00Z',
            end_time: '2026-11-01T09:05:00Z',
          }),
        ])
      ).toEqual([]);
    });
  });

  describe('restarts', () => {
    const restarted = (overrides: Partial<OmInventoryService>) =>
      events({
        inventoryServices: [
          inventory({
            server_running: true,
            uptime_seconds: 3600,
            running_version: '8.0.4',
            ...overrides,
          }),
        ],
      }).map((event) => [event.at, event.category, event.entity, event.text]);

    it('dates a restart from the uptime the last scan read', () => {
      expect(restarted({})).toEqual([
        [
          '2026-11-30T10:00:00.000Z',
          'stateChange',
          'rpt-1.eu:27017',
          'mongod restarted, running 8.0.4',
        ],
      ]);
    });

    it('names a router’s process mongos', () => {
      const cluster = rs({
        services: [
          service({
            service_name: 'mongos-1',
            service_id: 'rpt-1-id',
            endpoint: 'mongos-1:27017',
            process_role: 'PROCESS_ROLE_MONGOS',
          }),
        ],
      });

      expect(
        events({
          cluster,
          inventoryServices: [
            inventory({
              server_running: true,
              uptime_seconds: 3600,
              running_version: '8.0.4',
            }),
          ],
        }).map((event) => [event.entity, event.text])
      ).toEqual([['mongos-1:27017', 'mongos restarted, running 8.0.4']]);
    });

    it('skips the first start, a stopped server and a missing uptime', () => {
      expect(
        restarted({
          freshness: {
            first_seen_at: '2026-11-30T10:30:00Z',
            last_success_at: '2026-11-30T11:00:00Z',
            consecutive_failures: 0,
          },
        })
      ).toEqual([]);
      expect(restarted({ server_running: null })).toEqual([]);
      expect(restarted({ uptime_seconds: null })).toEqual([]);
    });

    it('drops a restart older than a week', () => {
      expect(restarted({ uptime_seconds: 8 * 24 * 3600 })).toEqual([]);
    });
  });
});

describe('pendingRestarts', () => {
  const pending = (...inventories: Partial<OmInventoryService>[]) =>
    pendingRestarts(
      members(
        inventories.map((overrides) =>
          inventory({ server_running: true, ...overrides })
        )
      )
    ).map((member) => [
      member.service_id,
      member.installed_version,
      member.running_version,
    ]);

  it('lists members running an older version than the one installed', () => {
    expect(
      pending({ installed_version: '8.0.4-1', running_version: '8.0.3-1' })
    ).toEqual([['rpt-1-id', '8.0.4-1', '8.0.3-1']]);
  });

  it('lists a newer build of the same version', () => {
    expect(
      pending({ installed_version: '8.0.4-2.el9', running_version: '8.0.4-1' })
    ).toEqual([['rpt-1-id', '8.0.4-2.el9', '8.0.4-1']]);
  });

  it('ignores a Debian epoch on the installed package', () => {
    expect(
      pending({
        installed_version: '1:8.0.4-1.noble',
        running_version: '8.0.4-1',
      })
    ).toEqual([]);
  });

  it('ignores a package suffix, a stopped server and other clusters', () => {
    expect(
      pending(
        { installed_version: '8.0.4-1.el9', running_version: '8.0.4-1' },
        {
          service_id: 'rpt-3-id',
          installed_version: '7.0.14-1.el9',
          running_version: '7.0.14',
        },
        {
          service_id: 'rpt-2-id',
          installed_version: '8.0.4',
          running_version: '8.0.3',
          server_running: null,
        },
        {
          service_id: 'billing-id',
          installed_version: '8.0.4',
          running_version: '8.0.3',
        }
      )
    ).toEqual([]);
  });
});

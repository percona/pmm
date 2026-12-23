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
import { toClusterRows } from '../../../topology';
import type {
  OmGetBootstrapRunResponse,
  OmInventoryRun,
  OmInventoryService,
} from '../../../types';
import {
  cluster,
  inventoryService,
  replicaSetCluster,
  service,
  topology,
} from '../../../../tests/fixtures';
import { summarizeFleetEvents } from './FleetEventsCard.utils';

const NOW = Date.parse('2026-11-30T12:00:00Z');

const ROWS = toClusterRows(
  topology([
    {
      env_name: 'production',
      clusters: [
        replicaSetCluster(),
        cluster({
          name: 'billing',
          services: [
            service({
              service_name: 'bill-1',
              service_id: 'bill-1-id',
              host: 'bill-1.eu',
            }),
          ],
        }),
        cluster({
          name: 'quiet',
          services: [service({ service_name: 'q-1', service_id: 'q-1-id' })],
        }),
      ],
    },
  ])
);

const inventory = (
  service_id: string,
  node_id: string,
  overrides: Partial<OmInventoryService> = {}
) => inventoryService({ service_id, node_id, ...overrides });

const FAILING = {
  first_seen_at: '2026-11-01T00:00:00Z',
  last_success_at: '2026-11-30T07:00:00Z',
  failing_since: '2026-11-30T08:05:00Z',
  consecutive_failures: 1,
};

const INVENTORY = [
  inventory('rpt-1-id', 'n1', {
    server_running: true,
    uptime_seconds: 3600,
    running_version: '8.0.3-1',
    installed_version: '8.0.4-1',
  }),
  inventory('rpt-2-id', 'n1', { freshness: FAILING }),
  inventory('bill-1-id', 'n9', { freshness: FAILING }),
  inventory('q-1-id', 'n5'),
];

const SCANS: OmInventoryRun[] = [
  {
    run_id: 'scan',
    status: 'RUN_STATUS_PARTIAL',
    start_time: '2026-11-30T08:00:00Z',
    end_time: '2026-11-30T08:05:00Z',
    scope: [],
    failing_nodes: [{ node_id: 'n9', name: 'bill-node' }],
  } as unknown as OmInventoryRun,
];

/** 100 install runs, newest first, one every `hours` hours. */
const installRuns = (hours: number) =>
  Array.from(
    { length: 100 },
    (_, i) =>
      ({
        run_id: `install-${i}`,
        status: 'succeeded',
        replica_set_name: 'rs-other',
        mongodb_version: '8.0',
        started_at: new Date(NOW - (i + 1) * hours * 3600e3).toISOString(),
        hosts: [],
      }) as unknown as OmGetBootstrapRunResponse
  );

const summarize = (overrides = {}) =>
  summarizeFleetEvents(ROWS, {
    scans: SCANS,
    inventoryServices: INVENTORY,
    installs: [],
    now: NOW,
    ...overrides,
  });

describe('summarizeFleetEvents', () => {
  it('counts the events, the clusters they are on, and each category', () => {
    const summary = summarize();

    expect(summary.events).toBe(2);
    expect(summary.clusters).toBe(2);
    expect(summary.byCategory).toEqual({ operation: 1, stateChange: 1 });
  });

  it('picks the newest event across clusters', () => {
    expect(summarize().latest).toMatchObject({
      at: '2026-11-30T10:00:00.000Z',
      category: 'stateChange',
      text: 'mongod restarted, running 8.0.3-1',
      cluster: 'reporting in production',
    });
  });

  it('counts a finished failure on a node whose other inventory row is stale', () => {
    const summary = summarize({
      scans: [
        {
          ...SCANS[0],
          run_id: 'passed',
          status: 'RUN_STATUS_SUCCESS',
          failing_nodes: [],
          start_time: '2026-11-30T09:00:00Z',
          end_time: '2026-11-30T09:05:00Z',
        },
        SCANS[0],
      ],
      inventoryServices: [...INVENTORY, inventory('gone-id', 'n9')],
    });

    expect(summary.byCategory.operation).toBe(1);
  });

  it('counts the members failing their own scans, and pending restarts', () => {
    const summary = summarize();

    expect(summary.failingMembers).toBe(2);
    expect(summary.pendingRestart).toBe(1);
  });

  it('says how far back installs were read when the run limit cuts the week short', () => {
    expect(summarize({ installs: installRuns(1) }).installsCutShortAt).toBe(
      '2026-11-26T08:00:00.000Z'
    );
    expect(
      summarize({ installs: installRuns(2) }).installsCutShortAt
    ).toBeUndefined();
  });

  it('reads an empty fleet, and members PMM Extensions has not probed', () => {
    expect(summarize({ scans: [], inventoryServices: [] })).toEqual({
      events: 0,
      clusters: 0,
      byCategory: {},
      failingMembers: 0,
      pendingRestart: 0,
    });
  });
});

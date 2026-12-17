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
import {
  anyOf,
  historyQueries,
  liveQueries,
  slowQueries,
  toClusterHistory,
  toClusterMetrics,
  toClusterWorkload,
  workloadQueries,
} from './ClusterDetails.queries';

const series = (value: number, labels: Record<string, string> = {}) => ({
  labels,
  value,
});

describe('cluster queries', () => {
  it('matches the services exactly, escaping what PromQL would read as regex', () => {
    expect(anyOf(['a.b', 'c|d', 'e"f'])).toBe('a\\\\.b|c\\\\|d|e\\"f');
  });

  it('scopes every service reading to the cluster’s services', () => {
    const queries = [
      ...Object.values(slowQueries(['s1', 's2'])),
      ...Object.values(historyQueries(['s1', 's2'])),
      ...Object.values(workloadQueries(['s1', 's2'])),
      ...Object.entries(liveQueries(['s1', 's2'], ['n1']))
        .filter(([key]) => key !== 'memory' && key !== 'network')
        .map(([, expr]) => expr),
    ];
    for (const expr of queries) {
      expect(expr).toContain('service_id=~"s1|s2"');
    }
  });

  it('takes the worst oplog window and lag within each 15-minute step', () => {
    const { oplogWindow, replicationLag } = historyQueries(['s1']);
    expect(oplogWindow).toMatch(/^min\(min_over_time\(.*\[900s:1m\]\)\)$/);
    expect(replicationLag).toMatch(/^max\(max_over_time\(.*\[900s\]\)\)$/);
  });

  it('counts client reads as queries, not the secondaries’ oplog getmores', () => {
    expect(workloadQueries(['s1']).reads).toContain('type=~"query"');
  });

  it('scopes node readings to the members’ nodes, and skips them until known', () => {
    const { memory, network } = liveQueries(['s1'], ['n1', 'n2']);
    expect(memory).toContain('node_id=~"n1|n2"');
    expect(network).toContain('node_id=~"n1|n2"');
    expect(liveQueries(['s1'], [])).not.toHaveProperty('memory');
  });
});

describe('toClusterMetrics', () => {
  it('reads each member’s values, joining node readings through its node', () => {
    const { members } = toClusterMetrics(
      ['s1', 's2'],
      {
        ops: [
          series(150, { service_id: 's1', type: 'query' }),
          series(10, { service_id: 's1', type: 'command' }),
          series(40, { service_id: 's1', type: 'getmore' }),
          series(0, { service_id: 's2', type: 'query' }),
        ],
        asserts: [series(2, { service_id: 's1' })],
        connections: [series(340, { service_id: 's1' })],
        diskUsed: [series(25, { service_id: 's1' })],
        diskTotal: [series(100, { service_id: 's1' })],
        memory: [series(0.5, { node_id: 'n1' })],
      },
      { placement: [series(1, { service_id: 's1', node_id: 'n1' })] }
    );

    expect(members.s1).toMatchObject({
      opsPerSecond: 150,
      errorRatio: 0.01,
      connections: 340,
      diskUsedRatio: 0.25,
      diskFreeBytes: 75,
      memoryRatio: 0.5,
    });
    expect(members.s2.opsPerSecond).toBe(0);
    expect(members.s2.errorRatio).toBeUndefined();
  });

  it('counts no errors for an idle member that reports its assertions', () => {
    const { members } = toClusterMetrics(
      ['s1'],
      {
        ops: [series(0, { service_id: 's1', type: 'query' })],
        asserts: [series(0, { service_id: 's1' })],
      },
      undefined
    );

    expect(members.s1.errorRatio).toBe(0);
  });

  it('estimates the days of free disk left only while use grows', () => {
    const day = 24 * 60 * 60;
    const { members } = toClusterMetrics(
      ['s1', 's2'],
      {
        diskUsed: [
          series(0, { service_id: 's1' }),
          series(0, { service_id: 's2' }),
        ],
        diskTotal: [
          series(100, { service_id: 's1' }),
          series(100, { service_id: 's2' }),
        ],
      },
      {
        diskUsedTrend: [
          series(10 / day, { service_id: 's1' }),
          series(-5, { service_id: 's2' }),
        ],
      }
    );

    expect(members.s1.diskDaysLeft).toBeCloseTo(10);
    expect(members.s2.diskDaysLeft).toBeUndefined();
  });

  it('reads the cluster-wide values', () => {
    const metrics = toClusterMetrics(
      ['s1'],
      {
        fcv: [series(7)],
        writeLatency: [series(31_000)],
        backups: [
          series(1, { name: '2026-11-26T10:00:00Z' }),
          series(1, { name: '2026-11-26T16:30:00Z' }),
          series(1, { name: 'not-a-time' }),
        ],
        pitr: [series(1)],
      },
      {
        placement: [series(1, { service_id: 's1', region: 'eu-central-1' })],
        writeLatencyBaseline: [series(18_000)],
      }
    );

    expect(metrics).toMatchObject({
      region: 'eu-central-1',
      fcv: 7,
      writeLatencyMs: 31,
      writeLatencyBaselineMs: 18,
      lastBackupAt: '2026-11-26T16:30:00.000Z',
      pitrEnabled: true,
    });
  });

  it('takes idle writes from the counter the latency divides by', () => {
    // Background writes (TTL, sessions) keep the opcounters above 0.
    const ops = [series(0.005, { service_id: 's1', type: 'update' })];
    expect(
      toClusterMetrics(['s1'], { ops, writeOps: [series(0)] }, undefined)
    ).toMatchObject({ writeLatencyMs: undefined, writesIdle: true });
    expect(
      toClusterMetrics(['s1'], { writeOps: [series(4)] }, undefined).writesIdle
    ).toBe(false);
  });

  it('leaves out what was not collected', () => {
    const metrics = toClusterMetrics(['s1'], {}, undefined);

    expect(metrics.members.s1).toEqual({});
    expect(metrics.lastBackupAt).toBeNull();
    expect(metrics.pitrEnabled).toBeUndefined();
    expect(metrics.writesIdle).toBe(false);
  });
});

describe('toClusterHistory', () => {
  it('reads the newest oplog window and lag series', () => {
    expect(
      toClusterHistory({
        oplogWindow: [
          { labels: {}, points: [{ timestamp: 1000, value: 5400 }] },
        ],
        replicationLag: [
          { labels: {}, points: [{ timestamp: 1000, value: 2 }] },
        ],
      })
    ).toEqual({
      oplogWindowSeconds: [{ timestamp: 1000, value: 5400 }],
      replicationLagSeconds: [{ timestamp: 1000, value: 2 }],
    });
  });

  it('has no points when nothing was collected', () => {
    expect(toClusterHistory({})).toEqual({
      oplogWindowSeconds: [],
      replicationLagSeconds: [],
    });
  });
});

describe('toClusterWorkload', () => {
  it('splits reads by member and reads the cluster’s rates', () => {
    expect(
      toClusterWorkload({
        reads: [
          series(30, { service_id: 's1' }),
          series(10, { service_id: 's2' }),
        ],
        writes: [series(5)],
        examined: [series(380)],
        returned: [series(10)],
        transactions: [series(200)],
        aborted: [series(1)],
        readLatency: [series(24_000)],
        readLatencyBaseline: [series(15_000)],
        writeConflicts: [series(4)],
      })
    ).toEqual({
      readsByMember: { s1: 30, s2: 10 },
      readsIdle: false,
      operationsPerSecond: 45,
      readsPerSecond: 40,
      writesPerSecond: 5,
      examinedPerSecond: 380,
      returnedPerSecond: 10,
      transactionsPerSecond: 200,
      abortedRatio: 0.005,
      readLatencyMs: 24,
      readLatencyBaselineMs: 15,
      writeConflictsPerSecond: 4,
    });
  });

  it('tells an idle cluster from one whose reads were not collected', () => {
    expect(
      toClusterWorkload({
        reads: [series(0.01, { service_id: 's1' })],
        readOps: [series(0)],
      })
    ).toMatchObject({ readsIdle: true, readLatencyMs: undefined });
    expect(toClusterWorkload({ readOps: [series(3)] }).readsIdle).toBe(false);
    expect(toClusterWorkload({}).readsIdle).toBe(false);
  });

  it('leaves out what was not collected, and the aborted share without transactions', () => {
    expect(
      toClusterWorkload({ transactions: [series(0)], aborted: [series(0)] })
    ).toEqual({
      readsByMember: {},
      readsIdle: false,
      operationsPerSecond: undefined,
      readsPerSecond: undefined,
      writesPerSecond: undefined,
      examinedPerSecond: undefined,
      returnedPerSecond: undefined,
      transactionsPerSecond: 0,
      abortedRatio: undefined,
      readLatencyMs: undefined,
      readLatencyBaselineMs: undefined,
      writeConflictsPerSecond: undefined,
    });
  });
});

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
  shardedLiveQueries,
  shardedSlowQueries,
  shardedWorkloadQueries,
  slowQueries,
  toClusterHistory,
  toClusterMetrics,
  toClusterWorkload,
  toShardedMetrics,
  toShardedWorkload,
  workloadQueries,
} from './ClusterDetails.queries';

const shardedQueries = (serviceIds: string[]) => ({
  ...shardedLiveQueries(serviceIds),
  ...shardedSlowQueries(serviceIds),
});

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

  it('counts reads by their commands, not by opcounters that vary by version', () => {
    const readCommands =
      '{__name__=~"mongodb_ss_metrics_commands_(find|aggregate|count|distinct)_total",service_id=~"s1"}';
    expect(liveQueries(['s1'], []).reads).toBe(
      `sum by (service_id) (rate((max by (__name__, service_id, replication_set, type) (${readCommands}))[5m:30s]))`
    );
    expect(workloadQueries(['s1']).reads).toBe(
      `sum by (service_id) (rate((max by (__name__, service_id, replication_set, type) (${readCommands}))[1h:30s]))`
    );
  });

  it('merges a member’s series across a failover before taking any rate that adds series up', () => {
    const { ops, asserts } = liveQueries(['s1'], []);
    const {
      writes,
      examined,
      returned,
      transactions,
      aborted,
      writeConflicts,
    } = workloadQueries(['s1']);
    for (const expr of [ops, asserts]) {
      expect(expr).toMatch(
        /\(rate\(\(max by \(__name__, service_id, replication_set, type\) \(mongodb_\w+\{.*\}\)\)\[5m:30s\]\)\)$/
      );
    }
    for (const expr of [
      writes,
      examined,
      returned,
      transactions,
      aborted,
      writeConflicts,
    ]) {
      expect(expr).toMatch(
        /^sum\(rate\(\(max by \(__name__, service_id, replication_set, type\) \(mongodb_\w+\{.*\}\)\)\[1h:30s\]\)\)$/
      );
    }
  });

  it('leaves out the whole-cluster write latency for a sharded cluster, which reads it per member', () => {
    expect(liveQueries(['s1'], [], true)).not.toHaveProperty('writeLatency');
    expect(liveQueries(['s1'], [], true)).not.toHaveProperty('writeOps');
    expect(slowQueries(['s1'], true)).not.toHaveProperty(
      'writeLatencyBaseline'
    );
    expect(liveQueries(['s1'], [])).toHaveProperty('writeLatency');
    expect(slowQueries(['s1'])).toHaveProperty('writeLatencyBaseline');
  });

  it('reads each member’s latency for a sharded cluster, grouped by service', () => {
    expect(shardedLiveQueries(['s1']).readLatency).toMatch(
      /^max by \(service_id\) \(rate\(mongodb_ss_opLatencies_latency/
    );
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
        reads: [
          series(120, { service_id: 's1' }),
          series(0, { service_id: 's2' }),
        ],
        ops: [
          series(110, { service_id: 's1', type: 'query' }),
          series(30, { service_id: 's1', type: 'insert' }),
          series(20, { service_id: 's1', type: 'command' }),
          series(40, { service_id: 's1', type: 'getmore' }),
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
          series(1, { name: '2026-11-26T10:00:00Z', type: 'physical' }),
          series(1, { name: '2026-11-26T16:30:00Z', type: 'logical' }),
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
      lastBackupType: 'logical',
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

  it('leaves out what was not collected, and the aborted share without transactions', () => {
    expect(
      toClusterWorkload({ transactions: [series(0)], aborted: [series(0)] })
    ).toEqual({
      readsByMember: {},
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

describe('sharded queries', () => {
  it('scopes every reading to the cluster’s services', () => {
    for (const expr of Object.values(shardedQueries(['s1', 's2']))) {
      expect(expr).toContain('service_id=~"s1|s2"');
    }
  });

  it('sizes each shard by its primary’s user data and indexes', () => {
    const { dataSize, indexSize } = shardedQueries(['s1']);
    for (const expr of [dataSize, indexSize]) {
      expect(expr).toMatch(/^sum by \(replication_set\)/);
      expect(expr).toContain('cl_role="shardsvr",rs_state="1"');
      expect(expr).toContain('database!~"admin|config|local"');
    }
  });

  it('counts each shard’s client commands over the last hour, not its own operations', () => {
    const { writes, reads } = shardedQueries(['s1']);
    expect(writes).toBe(
      'sum by (replication_set) (rate((max by (__name__, service_id, replication_set, type) ({__name__=~"mongodb_ss_metrics_commands_(insert|update|delete|findAndModify|bulkWrite)_total",service_id=~"s1",cl_role="shardsvr"}))[1h:30s]))'
    );
    expect(reads).toBe(
      'sum by (replication_set) (rate((max by (__name__, service_id, replication_set, type) ({__name__=~"mongodb_ss_metrics_commands_(find|aggregate|count|distinct)_total",service_id=~"s1",cl_role="shardsvr"}))[1h:30s]))'
    );
  });

  it('counts migrations on every shard member, so a failover splits no count', () => {
    const { migrationsCommitted, migrationsAborted } = shardedQueries(['s1']);
    for (const expr of [migrationsCommitted, migrationsAborted]) {
      expect(expr).toMatch(
        /^sum\(increase\(\(max by \(service_id\) \(.+cl_role="shardsvr"}\)\)\[24h:5m]\)\)$/
      );
      expect(expr).not.toContain('rs_state');
    }
  });

  it('reads the routers’ peak connections and when they peaked over 24 hours', () => {
    const { routerPeak, routerPeakAt } = shardedQueries(['s1']);
    expect(routerPeak).toContain('max_over_time(');
    expect(routerPeakAt).toContain('tmax_over_time(');
    expect(routerPeakAt).toContain('cl_role="mongos",state="current"}[24h]');
  });

  it('takes client operations from the routers and write latency from the data members', () => {
    const { reads, writes, writeLatency } = shardedWorkloadQueries(
      ['r1'],
      ['d1', 'd2'],
      180
    );
    expect(reads).toBe(
      'sum(rate({__name__=~"mongodb_ss_metrics_commands_(find|aggregate|count|distinct)_total",service_id=~"r1"}[180s]))'
    );
    expect(writes).toContain(
      'service_id=~"r1",type=~"insert|update|delete"}[180s]'
    );
    expect(writeLatency).toContain(
      'service_id=~"d1|d2",op_type="writes"}[180s]'
    );
    expect(writeLatency).not.toContain('r1');
  });

  it('leaves out the routers’ or the data members’ readings when there are none', () => {
    expect(Object.keys(shardedWorkloadQueries([], ['d1'], 180))).toEqual([
      'writeLatency',
    ]);
    expect(Object.keys(shardedWorkloadQueries(['r1'], [], 180))).toEqual([
      'reads',
      'writes',
    ]);
  });
});

describe('toShardedMetrics', () => {
  it('joins each shard’s readings by replica set, adding indexes to the data', () => {
    const metrics = toShardedMetrics({
      dataSize: [
        series(100, { replication_set: 'rs-a' }),
        series(50, { replication_set: 'rs-b' }),
      ],
      indexSize: [series(20, { replication_set: 'rs-a' })],
      writes: [series(12, { replication_set: 'rs-a' })],
      reads: [series(3, { replication_set: 'rs-b' })],
      majorityLag: [series(120, { replication_set: 'configRS' })],
    });

    expect(metrics.shards).toEqual({
      'rs-a': {
        sizeBytes: 120,
        writesPerSecond: 12,
        readsPerSecond: undefined,
        majorityLagMs: undefined,
      },
      'rs-b': {
        sizeBytes: 50,
        writesPerSecond: undefined,
        readsPerSecond: 3,
        majorityLagMs: undefined,
      },
      configRS: {
        sizeBytes: undefined,
        writesPerSecond: undefined,
        readsPerSecond: undefined,
        majorityLagMs: 120,
      },
    });
  });

  it('reads member latencies in milliseconds and the routers’ peaks as times', () => {
    const metrics = toShardedMetrics({
      readLatency: [series(2500, { service_id: 's1' })],
      writeLatency: [series(9000, { service_id: 's2' })],
      routerPeak: [
        series(290, { service_id: 'r1' }),
        series(12, { service_id: 'r2' }),
      ],
      routerPeakAt: [series(1_797_507_000, { service_id: 'r1' })],
    });

    expect(metrics.readLatencyMs).toEqual({ s1: 2.5 });
    expect(metrics.writeLatencyMs).toEqual({ s2: 9 });
    expect(metrics.routerPeaks).toEqual({
      r1: { connections: 290, at: 1_797_507_000_000 },
    });
  });

  it('reads the balancer, migrations and flow control, leaving out what is missing', () => {
    expect(
      toShardedMetrics({
        balancerEnabled: [series(1)],
        migrationsCommitted: [series(17)],
        migrationsAborted: [series(1)],
        flowControl: [series(0)],
      })
    ).toMatchObject({
      balancerEnabled: true,
      migrationsCommitted: 17,
      migrationsAborted: 1,
      flowControlLagged: false,
    });
    expect(toShardedMetrics({})).toMatchObject({
      balancerEnabled: undefined,
      migrationsCommitted: undefined,
      flowControlLagged: undefined,
    });
  });
});

describe('toShardedWorkload', () => {
  it('takes each series’ points, write latency in milliseconds', () => {
    const point = (value: number) => ({ timestamp: 1, value });
    expect(
      toShardedWorkload({
        reads: [{ labels: {}, points: [point(5)] }],
        writes: [{ labels: {}, points: [point(70)] }],
        writeLatency: [{ labels: {}, points: [point(9000)] }],
      })
    ).toEqual({
      readsPerSecond: [point(5)],
      writesPerSecond: [point(70)],
      writeLatencyMs: [point(9)],
    });
    expect(toShardedWorkload({})).toEqual({
      readsPerSecond: [],
      writesPerSecond: [],
      writeLatencyMs: [],
    });
  });
});

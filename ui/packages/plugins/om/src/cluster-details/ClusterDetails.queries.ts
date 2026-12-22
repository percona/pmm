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

import type { RangeSeries, Series } from '../metrics/grafanaQuery';
import {
  HISTORY_STEP_SECONDS,
  SECONDS_PER_DAY,
} from './ClusterDetails.constants';
import type {
  ClusterHistory,
  ClusterMetrics,
  ClusterWorkload,
  MemberMetrics,
  ShardedMetrics,
  ShardedWorkload,
  ShardMetrics,
} from './ClusterDetails.types';

/** getMore is left out: on a sync source it counts the secondaries' oplog fetches. */
const READ_COMMANDS = ['find', 'aggregate', 'count', 'distinct'];
const WRITE_OPS = ['insert', 'update', 'delete'];
const WRITE_COMMANDS = [
  'insert',
  'update',
  'delete',
  'findAndModify',
  'bulkWrite',
];

/** A PromQL regex, inside a double-quoted string, that matches exactly these values. */
export const anyOf = (values: string[]) =>
  values
    .map((value) =>
      value.replace(/[.*+?^${}()|[\]\\]/g, '\\\\$&').replace(/"/g, '\\"')
    )
    .join('|');

const serviceScope = (serviceIds: string[]) =>
  `service_id=~"${anyOf(serviceIds)}"`;

/** Each command's counter. Opcounters also count a member's own writes, and aggregations only on some versions. */
const commandCounters = (commands: string[], scope: string) =>
  `{__name__=~"mongodb_ss_metrics_commands_(${anyOf(commands)})_total",${scope}}`;

/**
 * Each member's rate of the counters, merged across the rs_state series a failover splits:
 * rate() gives each series its full rate, so adding them would count the member twice.
 */
const memberRate = (counters: string, window: string) =>
  `rate((max by (__name__, service_id, replication_set, type) (${counters}))[${window}:30s])`;

/** Each member's reads per second. */
const readRate = (scope: string, window: string) =>
  `sum by (service_id) (${memberRate(commandCounters(READ_COMMANDS, scope), window)})`;

type OpType = 'reads' | 'writes';

/** Each member's operations per second, as the latency counters count them. */
const opRate = (scope: string, opType: OpType, window: string) =>
  `rate(mongodb_ss_opLatencies_ops{${scope},op_type="${opType}"}[${window}])`;

/** The slowest member's average latency in microseconds, or each member's when grouped by service_id. */
const opLatency = (
  scope: string,
  opType: OpType,
  window: string,
  by?: string
) =>
  `max${by ? ` by (${by}) ` : ''}(rate(mongodb_ss_opLatencies_latency{${scope},op_type="${opType}"}[${window}]) / (${opRate(scope, opType, window)} > 0))`;

/** Readings that change slowly, among them the nodes the members run on; a sharded cluster reads latency per member instead. */
export const slowQueries = (serviceIds: string[], sharded = false) => {
  const scope = serviceScope(serviceIds);
  return {
    placement: `max by (service_id, node_id, region) (mongodb_up{${scope}})`,
    diskUsedTrend: `max by (service_id) (deriv(mongodb_dbstats_fsUsedSize{${scope}}[6h]))`,
    ...(!sharded && {
      writeLatencyBaseline: opLatency(scope, 'writes', '7d'),
    }),
  };
};

/** Readings refreshed with the snapshot; node ones are scoped to the members' nodes. */
export const liveQueries = (
  serviceIds: string[],
  nodeIds: string[],
  sharded = false
) => {
  const scope = serviceScope(serviceIds);
  const nodes = `node_id=~"${anyOf(nodeIds)}"`;
  return {
    reads: readRate(scope, '5m'),
    ops: `sum by (service_id, type) (${memberRate(`mongodb_op_counters_total{${scope}}`, '5m')})`,
    asserts: `sum by (service_id) (${memberRate(`mongodb_asserts_total{${scope},type=~"regular|user"}`, '5m')})`,
    connections: `max by (service_id) (mongodb_connections{${scope},state="current"})`,
    diskUsed: `max by (service_id) (mongodb_dbstats_fsUsedSize{${scope}})`,
    diskTotal: `max by (service_id) (mongodb_dbstats_fsTotalSize{${scope}})`,
    fcv: `min(mongodb_fcv_feature_compatibility_version{${scope}})`,
    ...(!sharded && {
      writeLatency: opLatency(scope, 'writes', '5m'),
      writeOps: `sum(${opRate(scope, 'writes', '5m')})`,
    }),
    backups: `max by (name, type) (mongodb_pbm_backup_size_bytes{${scope},status="done"})`,
    pitr: `max(mongodb_pbm_cluster_pitr_backup_enabled{${scope}})`,
    ...(nodeIds.length > 0 && {
      memory: `1 - max by (node_id) (node_memory_MemAvailable_bytes{${nodes}}) / max by (node_id) (node_memory_MemTotal_bytes{${nodes}})`,
      network: `sum by (node_id) (rate(node_network_receive_bytes_total{${nodes},device!="lo"}[5m]) + rate(node_network_transmit_bytes_total{${nodes},device!="lo"}[5m]))`,
    }),
  };
};

/** The worst oplog window and replication lag within each history step. */
export const historyQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const step = `${HISTORY_STEP_SECONDS}s`;
  return {
    // VictoriaMetrics' default subquery resolution is the range step, which would leave one sample.
    oplogWindow: `min(min_over_time((mongodb_mongod_replset_oplog_head_timestamp{${scope}} - mongodb_mongod_replset_oplog_tail_timestamp{${scope}})[${step}:1m]))`,
    replicationLag: `max(max_over_time(mongodb_mongod_replset_member_replication_lag{${scope}}[${step}]))`,
  };
};

const SYSTEM_DATABASES = ['admin', 'config', 'local'];

/** A sharded cluster's readings that move by the minute: latency, commit lag, flow control and whether the balancer is enabled. */
export const shardedLiveQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const primaries = `${scope},rs_state="1"`;
  return {
    majorityLag: `max by (replication_set) (mongodb_ss_repl_lastWrite_lastWriteDate{${primaries}} - mongodb_ss_repl_lastWrite_majorityWriteDate{${primaries}})`,
    flowControl: `max(mongodb_ss_flowControl_isLagged{${scope}})`,
    readLatency: opLatency(scope, 'reads', '5m', 'service_id'),
    writeLatency: opLatency(scope, 'writes', '5m', 'service_id'),
    balancerEnabled: `max(mongodb_mongos_sharding_balancer_enabled{${scope}})`,
  };
};

/** A sharded cluster's readings over the last hour or day: shard sizes and load, router peaks and migrations. */
export const shardedSlowQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const shards = `${scope},cl_role="shardsvr"`;
  const shardPrimaries = `${shards},rs_state="1"`;
  const userData = `${shardPrimaries},database!~"${anyOf(SYSTEM_DATABASES)}"`;
  const routerConnections = `mongodb_connections{${scope},cl_role="mongos",state="current"}`;
  const shardRate = (commands: string[]) =>
    `sum by (replication_set) (${memberRate(commandCounters(commands, shards), '1h')})`;
  // Every member, since only the donor's counter moves, merged across the rs_state series a failover
  // splits: increase() can take a new series' first value as growth.
  const migrations = (outcome: 'Committed' | 'Aborted') =>
    `sum(increase((max by (service_id) (mongodb_ss_shardingStatistics_countDonorMoveChunk${outcome}{${shards}}))[24h:5m]))`;
  return {
    dataSize: `sum by (replication_set) (mongodb_dbstats_dataSize{${userData}})`,
    indexSize: `sum by (replication_set) (mongodb_dbstats_indexSize{${userData}})`,
    writes: shardRate(WRITE_COMMANDS),
    reads: shardRate(READ_COMMANDS),
    routerPeak: `max by (service_id) (max_over_time(${routerConnections}[24h]))`,
    // VictoriaMetrics' tmax_over_time: when, in epoch seconds, the series peaked.
    routerPeakAt: `max by (service_id) (tmax_over_time(${routerConnections}[24h]))`,
    migrationsCommitted: migrations('Committed'),
    migrationsAborted: migrations('Aborted'),
  };
};

/** Client reads and writes through the routers, and the slowest data member's write latency; each only with members to read. */
export const shardedWorkloadQueries = (
  routerIds: string[],
  dataMemberIds: string[],
  windowSeconds: number
) => {
  const routers = serviceScope(routerIds);
  const window = `${windowSeconds}s`;
  return {
    ...(routerIds.length > 0 && {
      reads: `sum(rate(${commandCounters(READ_COMMANDS, routers)}[${window}]))`,
      writes: `sum(rate(mongodb_op_counters_total{${routers},type=~"${anyOf(WRITE_OPS)}"}[${window}]))`,
    }),
    ...(dataMemberIds.length > 0 && {
      // opLatencies carries no cl_role, and a router's latency is the whole round trip.
      writeLatency: opLatency(serviceScope(dataMemberIds), 'writes', window),
    }),
  };
};

/** The last hour's workload; the read latency baseline is the last 7 days'. */
export const workloadQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const perSecond = (metric: string, filter = '') =>
    `sum(${memberRate(`${metric}{${scope}${filter}}`, '1h')})`;
  return {
    reads: readRate(scope, '1h'),
    writes: perSecond(
      'mongodb_op_counters_total',
      `,type=~"${anyOf(WRITE_OPS)}"`
    ),
    examined: perSecond('mongodb_ss_metrics_queryExecutor_scannedObjects'),
    returned: perSecond(
      'mongodb_ss_metrics_document',
      ',doc_op_type="returned"'
    ),
    transactions: perSecond('mongodb_ss_transactions_totalStarted'),
    aborted: perSecond('mongodb_ss_transactions_totalAborted'),
    readLatency: opLatency(scope, 'reads', '1h'),
    readLatencyBaseline: opLatency(scope, 'reads', '7d'),
    writeConflicts: perSecond('mongodb_ss_metrics_operation_writeConflicts'),
  };
};

type Results<Queries> = Partial<Record<keyof Queries, Series[]>>;
export type LiveResults = Results<ReturnType<typeof liveQueries>>;
export type SlowResults = Results<ReturnType<typeof slowQueries>>;
export type HistoryResults = Partial<
  Record<keyof ReturnType<typeof historyQueries>, RangeSeries[]>
>;
export type WorkloadResults = Results<ReturnType<typeof workloadQueries>>;
export type ShardedResults = Results<
  ReturnType<typeof shardedLiveQueries> & ReturnType<typeof shardedSlowQueries>
>;
export type ShardedWorkloadResults = Partial<
  Record<keyof ReturnType<typeof shardedWorkloadQueries>, RangeSeries[]>
>;

/** Each member's node, as `mongodb_up` reports it. */
export const memberNodes = (slow: SlowResults | undefined) =>
  new Map(
    (slow?.placement ?? []).map((entry) => [
      entry.labels.service_id,
      entry.labels.node_id,
    ])
  );

const valueWhere = (
  series: Series[] | undefined,
  label: string,
  value: string | undefined
) => series?.find((entry) => entry.labels[label] === value)?.value;

/** The newest PBM backup, whose name is the time it was taken. */
const lastBackup = (series: Series[] = []) => {
  let newest: { time: number; type?: string } | null = null;
  for (const entry of series) {
    const time = Date.parse(entry.labels.name ?? '');
    if (!Number.isNaN(time) && (!newest || time > newest.time)) {
      newest = { time, type: entry.labels.type || undefined };
    }
  }
  return newest;
};

const microsToMillis = (series: Series[] | undefined) =>
  series?.[0] ? series[0].value / 1000 : undefined;

/** The value of a query that answers with one series. */
const only = (series: Series[] | undefined) => series?.[0]?.value;

const flag = (series: Series[] | undefined) => {
  const value = only(series);
  return value === undefined ? undefined : value > 0;
};

const sumOf = (series: Series[]) =>
  series.length
    ? series.reduce((total, entry) => total + entry.value, 0)
    : undefined;

export const toClusterMetrics = (
  serviceIds: string[],
  live: LiveResults,
  slow: SlowResults | undefined
): ClusterMetrics => {
  const nodes = memberNodes(slow);
  const members: Record<string, MemberMetrics> = {};
  for (const id of serviceIds) {
    const opsByType = (live.ops ?? []).filter(
      (entry) => entry.labels.service_id === id
    );
    const allOps = sumOf(opsByType);
    const asserts = valueWhere(live.asserts, 'service_id', id);
    const used = valueWhere(live.diskUsed, 'service_id', id);
    const total = valueWhere(live.diskTotal, 'service_id', id);
    const free =
      used !== undefined && total !== undefined ? total - used : undefined;
    const growth = valueWhere(slow?.diskUsedTrend, 'service_id', id);
    const node = nodes.get(id);
    members[id] = {
      opsPerSecond: sumOf([
        ...(live.reads ?? []).filter((entry) => entry.labels.service_id === id),
        ...opsByType.filter((entry) => WRITE_OPS.includes(entry.labels.type)),
      ]),
      // Assertions come from commands as much as from reads and writes.
      errorRatio:
        allOps === undefined || asserts === undefined
          ? undefined
          : allOps > 0
            ? asserts / allOps
            : 0,
      connections: valueWhere(live.connections, 'service_id', id),
      memoryRatio: valueWhere(live.memory, 'node_id', node),
      networkBytesPerSecond: valueWhere(live.network, 'node_id', node),
      diskUsedRatio: used !== undefined && total ? used / total : undefined,
      diskFreeBytes: free,
      diskDaysLeft:
        free !== undefined && growth !== undefined && growth > 0
          ? free / (growth * SECONDS_PER_DAY)
          : undefined,
    };
  }

  const backup = lastBackup(live.backups);
  return {
    members,
    region: slow?.placement?.find((entry) => entry.labels.region)?.labels
      .region,
    fcv: only(live.fcv),
    writeLatencyMs: microsToMillis(live.writeLatency),
    writeLatencyBaselineMs: microsToMillis(slow?.writeLatencyBaseline),
    writesIdle: only(live.writeOps) === 0,
    lastBackupAt: backup ? new Date(backup.time).toISOString() : null,
    lastBackupType: backup?.type,
    pitrEnabled: flag(live.pitr),
  };
};

export const toClusterHistory = (history: HistoryResults): ClusterHistory => ({
  oplogWindowSeconds: history.oplogWindow?.[0]?.points ?? [],
  replicationLagSeconds: history.replicationLag?.[0]?.points ?? [],
});

export const toClusterWorkload = (
  workload: WorkloadResults
): ClusterWorkload => {
  const reads = workload.reads ?? [];
  const transactions = only(workload.transactions);
  const aborted = only(workload.aborted);
  return {
    readsByMember: Object.fromEntries(
      reads.map((entry) => [entry.labels.service_id, entry.value])
    ),
    operationsPerSecond: sumOf([...reads, ...(workload.writes ?? [])]),
    readsPerSecond: sumOf(reads),
    writesPerSecond: only(workload.writes),
    examinedPerSecond: only(workload.examined),
    returnedPerSecond: only(workload.returned),
    transactionsPerSecond: transactions,
    abortedRatio:
      transactions && aborted !== undefined
        ? aborted / transactions
        : undefined,
    readLatencyMs: microsToMillis(workload.readLatency),
    readLatencyBaselineMs: microsToMillis(workload.readLatencyBaseline),
    writeConflictsPerSecond: only(workload.writeConflicts),
  };
};

const byLabel = (series: Series[] | undefined, label: string) =>
  Object.fromEntries(
    (series ?? [])
      .filter((entry) => entry.labels[label])
      .map((entry) => [entry.labels[label], entry.value])
  );

export const toShardedMetrics = (results: ShardedResults): ShardedMetrics => {
  const dataSize = byLabel(results.dataSize, 'replication_set');
  const indexSize = byLabel(results.indexSize, 'replication_set');
  const writes = byLabel(results.writes, 'replication_set');
  const reads = byLabel(results.reads, 'replication_set');
  const majorityLag = byLabel(results.majorityLag, 'replication_set');
  const names = new Set([
    ...Object.keys(dataSize),
    ...Object.keys(writes),
    ...Object.keys(reads),
    ...Object.keys(majorityLag),
  ]);
  const shards: Record<string, ShardMetrics> = {};
  for (const name of names) {
    shards[name] = {
      sizeBytes:
        dataSize[name] === undefined
          ? undefined
          : dataSize[name] + (indexSize[name] ?? 0),
      writesPerSecond: writes[name],
      readsPerSecond: reads[name],
      majorityLagMs: majorityLag[name],
    };
  }
  const toMillis = (series: Series[] | undefined) =>
    Object.fromEntries(
      Object.entries(byLabel(series, 'service_id')).map(([id, micros]) => [
        id,
        micros / 1000,
      ])
    );
  const peakAt = byLabel(results.routerPeakAt, 'service_id');
  return {
    shards,
    readLatencyMs: toMillis(results.readLatency),
    writeLatencyMs: toMillis(results.writeLatency),
    routerPeaks: Object.fromEntries(
      Object.entries(byLabel(results.routerPeak, 'service_id'))
        .filter(([id]) => peakAt[id] !== undefined)
        .map(([id, connections]) => [
          id,
          { connections, at: peakAt[id] * 1000 },
        ])
    ),
    migrationsCommitted: only(results.migrationsCommitted),
    migrationsAborted: only(results.migrationsAborted),
    balancerEnabled: flag(results.balancerEnabled),
    flowControlLagged: flag(results.flowControl),
  };
};

export const toShardedWorkload = (
  results: ShardedWorkloadResults
): ShardedWorkload => ({
  readsPerSecond: results.reads?.[0]?.points ?? [],
  writesPerSecond: results.writes?.[0]?.points ?? [],
  writeLatencyMs: (results.writeLatency?.[0]?.points ?? []).map((point) => ({
    ...point,
    value: point.value / 1000,
  })),
});

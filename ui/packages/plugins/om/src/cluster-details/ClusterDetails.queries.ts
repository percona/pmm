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
} from './ClusterDetails.types';

/** getMore is left out: on a sync source it counts the secondaries' oplog fetches. */
const READ_COMMANDS = ['find', 'aggregate', 'count', 'distinct'];
const WRITE_OPS = ['insert', 'update', 'delete'];

/** A PromQL regex, inside a double-quoted string, that matches exactly these values. */
export const anyOf = (values: string[]) =>
  values
    .map((value) =>
      value.replace(/[.*+?^${}()|[\]\\]/g, '\\\\$&').replace(/"/g, '\\"')
    )
    .join('|');

const serviceScope = (serviceIds: string[]) =>
  `service_id=~"${anyOf(serviceIds)}"`;

/** Each member's reads per second; whether `opcounters.query` has aggregations varies by MongoDB version. */
const readRate = (scope: string, window: string) =>
  `sum by (service_id) (rate({__name__=~"mongodb_ss_metrics_commands_(${anyOf(READ_COMMANDS)})_total",${scope}}[${window}]))`;

type OpType = 'reads' | 'writes';

/** Each member's operations per second, as the latency counters count them. */
const opRate = (scope: string, opType: OpType, window: string) =>
  `rate(mongodb_ss_opLatencies_ops{${scope},op_type="${opType}"}[${window}])`;

/** The slowest member's average latency, in microseconds. */
const opLatency = (scope: string, opType: OpType, window: string) =>
  `max(rate(mongodb_ss_opLatencies_latency{${scope},op_type="${opType}"}[${window}]) / (${opRate(scope, opType, window)} > 0))`;

/** Readings that change slowly, among them the nodes the members run on. */
export const slowQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  return {
    placement: `max by (service_id, node_id, region) (mongodb_up{${scope}})`,
    diskUsedTrend: `max by (service_id) (deriv(mongodb_dbstats_fsUsedSize{${scope}}[6h]))`,
    writeLatencyBaseline: opLatency(scope, 'writes', '7d'),
  };
};

/** Readings refreshed with the snapshot; node ones are scoped to the members' nodes. */
export const liveQueries = (serviceIds: string[], nodeIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const nodes = `node_id=~"${anyOf(nodeIds)}"`;
  return {
    reads: readRate(scope, '5m'),
    ops: `sum by (service_id, type) (rate(mongodb_op_counters_total{${scope}}[5m]))`,
    asserts: `sum by (service_id) (rate(mongodb_asserts_total{${scope},type=~"regular|user"}[5m]))`,
    connections: `max by (service_id) (mongodb_connections{${scope},state="current"})`,
    diskUsed: `max by (service_id) (mongodb_dbstats_fsUsedSize{${scope}})`,
    diskTotal: `max by (service_id) (mongodb_dbstats_fsTotalSize{${scope}})`,
    fcv: `min(mongodb_fcv_feature_compatibility_version{${scope}})`,
    writeLatency: opLatency(scope, 'writes', '5m'),
    writeOps: `sum(${opRate(scope, 'writes', '5m')})`,
    backups: `max by (name) (mongodb_pbm_backup_size_bytes{${scope},status="done"})`,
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

/** The last hour's workload; the read latency baseline is the last 7 days'. */
export const workloadQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const perSecond = (metric: string, filter = '') =>
    `sum(rate(${metric}{${scope}${filter}}[1h]))`;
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
const lastBackupAt = (series: Series[] = []) => {
  const times = series
    .map((entry) => Date.parse(entry.labels.name ?? ''))
    .filter((time) => !Number.isNaN(time));
  return times.length ? new Date(Math.max(...times)).toISOString() : null;
};

const microsToMillis = (series: Series[] | undefined) =>
  series?.[0] ? series[0].value / 1000 : undefined;

/** The value of a query that answers with one series. */
const only = (series: Series[] | undefined) => series?.[0]?.value;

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

  const pitr = only(live.pitr);
  return {
    members,
    region: slow?.placement?.find((entry) => entry.labels.region)?.labels
      .region,
    fcv: only(live.fcv),
    writeLatencyMs: microsToMillis(live.writeLatency),
    writeLatencyBaselineMs: microsToMillis(slow?.writeLatencyBaseline),
    writesIdle: only(live.writeOps) === 0,
    lastBackupAt: lastBackupAt(live.backups),
    pitrEnabled: pitr === undefined ? undefined : pitr > 0,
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

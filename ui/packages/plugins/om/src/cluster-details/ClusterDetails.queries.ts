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

import type { Series } from '../metrics/grafanaQuery';
import type { ClusterMetrics, MemberMetrics } from './ClusterDetails.types';

const SECONDS_PER_DAY = 24 * 60 * 60;

/** A PromQL regex, inside a double-quoted string, that matches exactly these values. */
export const anyOf = (values: string[]) =>
  values
    .map((value) =>
      value.replace(/[.*+?^${}()|[\]\\]/g, '\\\\$&').replace(/"/g, '\\"')
    )
    .join('|');

const serviceScope = (serviceIds: string[]) =>
  `service_id=~"${anyOf(serviceIds)}"`;

const writeLatency = (scope: string, window: string) =>
  `max(rate(mongodb_ss_opLatencies_latency{${scope},op_type="writes"}[${window}]) / (rate(mongodb_ss_opLatencies_ops{${scope},op_type="writes"}[${window}]) > 0))`;

/** Readings that change slowly, among them the nodes the members run on. */
export const slowQueries = (serviceIds: string[]) => {
  const scope = serviceScope(serviceIds);
  return {
    placement: `max by (service_id, node_id, region) (mongodb_up{${scope}})`,
    diskUsedTrend: `max by (service_id) (deriv(mongodb_dbstats_fsUsedSize{${scope}}[6h]))`,
    writeLatencyBaseline: writeLatency(scope, '7d'),
  };
};

/** Readings refreshed with the snapshot; node ones are scoped to the members' nodes. */
export const liveQueries = (serviceIds: string[], nodeIds: string[]) => {
  const scope = serviceScope(serviceIds);
  const nodes = `node_id=~"${anyOf(nodeIds)}"`;
  return {
    ops: `sum by (service_id, type) (rate(mongodb_op_counters_total{${scope}}[5m]))`,
    asserts: `sum by (service_id) (rate(mongodb_asserts_total{${scope},type=~"regular|user"}[5m]))`,
    connections: `max by (service_id) (mongodb_connections{${scope},state="current"})`,
    diskUsed: `max by (service_id) (mongodb_dbstats_fsUsedSize{${scope}})`,
    diskTotal: `max by (service_id) (mongodb_dbstats_fsTotalSize{${scope}})`,
    fcv: `min(mongodb_fcv_feature_compatibility_version{${scope}})`,
    writeLatency: writeLatency(scope, '5m'),
    backups: `max by (name) (mongodb_pbm_backup_size_bytes{${scope},status="done"})`,
    pitr: `max(mongodb_pbm_cluster_pitr_backup_enabled{${scope}})`,
    ...(nodeIds.length > 0 && {
      memory: `1 - max by (node_id) (node_memory_MemAvailable_bytes{${nodes}}) / max by (node_id) (node_memory_MemTotal_bytes{${nodes}})`,
      network: `sum by (node_id) (rate(node_network_receive_bytes_total{${nodes},device!="lo"}[5m]) + rate(node_network_transmit_bytes_total{${nodes},device!="lo"}[5m]))`,
    }),
  };
};

type Results<Queries> = Partial<Record<keyof Queries, Series[]>>;
export type LiveResults = Results<ReturnType<typeof liveQueries>>;
export type SlowResults = Results<ReturnType<typeof slowQueries>>;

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
      opsPerSecond: sumOf(
        opsByType.filter((entry) => entry.labels.type !== 'command')
      ),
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

  const microsToMillis = (series: Series[] | undefined) =>
    series?.[0] ? series[0].value / 1000 : undefined;

  return {
    members,
    region: slow?.placement?.find((entry) => entry.labels.region)?.labels
      .region,
    fcv: live.fcv?.[0]?.value,
    writeLatencyMs: microsToMillis(live.writeLatency),
    writeLatencyBaselineMs: microsToMillis(slow?.writeLatencyBaseline),
    lastBackupAt: lastBackupAt(live.backups),
    pitrEnabled: live.pitr?.[0] ? live.pitr[0].value > 0 : undefined,
  };
};

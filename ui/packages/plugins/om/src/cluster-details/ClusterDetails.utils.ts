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

import { memberHost } from '../cluster-events';
import { serviceDashboardPath } from '../components/ServiceLink';
import { clusterDisplayName } from '../fleet-clusters-tab/FleetClustersTab.utils';
import { isArbiter, isRouter } from '../topology';
import type { OmClusterRow, OmService } from '../types';
import {
  CLUSTER_DASHBOARD,
  QAN_PATH,
  ROLE_RANK,
} from './ClusterDetails.constants';
import { Messages } from './ClusterDetails.messages';
import type {
  MemberGroup,
  MemberMetrics,
  MemberRole,
  MetricsStatus,
  ShardedMetrics,
} from './ClusterDetails.types';

/** A replica set's name; null for any other type, or when its members disagree. */
export const singleReplicaSet = (cluster: OmClusterRow): string | null => {
  if (cluster.type !== 'CLUSTER_TYPE_REPLICA_SET') {
    return null;
  }
  const names = new Set(
    cluster.services.map((service) => service.replication_set).filter(Boolean)
  );
  return names.size === 1 ? ([...names][0] ?? null) : null;
};

/** What the page is called: the cluster's name, or the replica set's when it is one of `parent`'s. */
export const detailsTitle = (cluster: OmClusterRow, parent?: OmClusterRow) =>
  (parent && singleReplicaSet(cluster)) || clusterDisplayName(cluster);

/** The shard a member belongs to; null for a router or a config server. */
const shardName = (service: OmService) =>
  isRouter(service) || service.process_role === 'PROCESS_ROLE_CONFIGSVR'
    ? null
    : service.replication_set || null;

/** The cluster's shards by replica set name, in name order. */
export const shardNames = (cluster: OmClusterRow) =>
  [
    ...new Set(
      cluster.services.map(shardName).filter((name): name is string => !!name)
    ),
  ].sort((a, b) => a.localeCompare(b));

export const shardCount = (cluster: OmClusterRow) => shardNames(cluster).length;

/** A sharded cluster's replica sets: its shards in name order, then its config servers. */
export const replicaSetNames = (cluster: OmClusterRow) => [
  ...shardNames(cluster),
  ...new Set(
    cluster.services
      .filter((service) => service.process_role === 'PROCESS_ROLE_CONFIGSVR')
      .map((service) => service.replication_set)
      .filter((name): name is string => !!name)
  ),
];

/** The replica set a member belongs to, which for a sharded cluster names its shard. */
export const memberReplicaSet = (service: OmService) =>
  isRouter(service) ? undefined : service.replication_set || undefined;

/** The dashboards' environment, cluster and, when given, replica set variables. */
const dashboardParams = (cluster: OmClusterRow, replicaSet?: string | null) => {
  const params = new URLSearchParams();
  if (cluster.env_name) {
    params.set('var-environment', cluster.env_name);
  }
  if (cluster.cluster_name) {
    params.set('var-cluster', cluster.cluster_name);
  }
  if (replicaSet) {
    params.set('var-rs_nm', replicaSet);
  }
  return params.toString();
};

/** A member's PMM dashboard: Router Summary for a router, Instance Summary for any other. */
export const memberDashboardPath = (
  cluster: OmClusterRow,
  service: OmService
): string => {
  if (!isRouter(service)) {
    return serviceDashboardPath(service.service_name);
  }
  // Router Summary has no "All" environment or cluster, so both must be set.
  const params = new URLSearchParams(dashboardParams(cluster));
  params.set('var-service_name', service.service_name);
  return `${CLUSTER_DASHBOARD.router}?${params.toString()}`;
};

/** The members' seed list; credentials and TLS options are left to the reader. */
export const buildConnectionString = (cluster: OmClusterRow): string | null => {
  const seeds =
    cluster.type === 'CLUSTER_TYPE_SHARDED'
      ? cluster.services.filter(isRouter)
      : cluster.services.filter((service) => !isArbiter(service));
  const hosts = [
    ...new Set(seeds.map((service) => service.endpoint).filter(Boolean)),
  ];
  if (!hosts.length) {
    return null;
  }
  const replicaSet = singleReplicaSet(cluster);
  const query = replicaSet
    ? `?replicaSet=${encodeURIComponent(replicaSet)}`
    : '';
  return `mongodb://${hosts.join(',')}/${query}`;
};

/** The cluster's PMM dashboard; a standalone has only its instance's. */
export const clusterDashboardPath = (cluster: OmClusterRow): string => {
  if (cluster.type === 'CLUSTER_TYPE_STANDALONE' && cluster.services[0]) {
    return serviceDashboardPath(cluster.services[0].service_name);
  }
  const dashboard =
    cluster.type === 'CLUSTER_TYPE_SHARDED'
      ? CLUSTER_DASHBOARD.sharded
      : CLUSTER_DASHBOARD.replicaSet;
  const query = dashboardParams(cluster, singleReplicaSet(cluster));
  return query ? `${dashboard}?${query}` : dashboard;
};

/** Query Analytics over the last hour, filtered to the cluster's members. */
export const qanPath = (cluster: OmClusterRow) => {
  const params = new URLSearchParams({ from: 'now-1h', to: 'now' });
  for (const service of cluster.services) {
    params.append('var-service_name', service.service_name);
  }
  return `${QAN_PATH}?${params.toString()}`;
};

/** The members' service ids, sorted so a query keyed on them stays stable. */
export const memberServiceIds = (services: OmService[]) =>
  services
    .map((service) => service.service_id)
    .filter((id): id is string => !!id)
    .sort();

export const memberRole = (service: OmService): MemberRole | null => {
  if (isRouter(service)) {
    return 'router';
  }
  if (isArbiter(service)) {
    return 'arbiter';
  }
  switch (service.state) {
    case 'PRIMARY':
      return 'primary';
    case 'SECONDARY':
      return 'secondary';
    default:
      return null;
  }
};

/** A primary is what the others lag behind, so it has no lag of its own. */
export const memberLag = (service: OmService) =>
  memberRole(service) === 'primary'
    ? null
    : (service.replication_lag_seconds ?? null);

/** A sharded cluster's member in its group: routers, then config servers, then each shard. */
export const memberGroup = (service: OmService): MemberGroup => {
  const { groups } = Messages.members;
  if (isRouter(service)) {
    return { key: '0', label: groups.routers, kind: 'routers' };
  }
  if (service.process_role === 'PROCESS_ROLE_CONFIGSVR') {
    return {
      key: `1:${service.replication_set ?? ''}`,
      label: groups.configServers,
      kind: 'config',
      replicaSet: service.replication_set || undefined,
    };
  }
  const shard = shardName(service);
  return shard
    ? { key: `2:${shard}`, label: shard, kind: 'shard', replicaSet: shard }
    : { key: '3', label: groups.ungrouped, kind: 'other' };
};

export const roleRank = (service: OmService) => {
  const role = memberRole(service);
  return role ? ROLE_RANK[role] : Object.keys(ROLE_RANK).length;
};

/** Primary first, then secondaries, arbiters, routers and the rest, each by host. */
export const compareMembers = (a: OmService, b: OmService) =>
  roleRank(a) - roleRank(b) || memberHost(a).localeCompare(memberHost(b));

/**
 * The secondaries that could take over, least behind first. Without each member's
 * priority this is an estimate: MongoDB elects the highest priority among those
 * caught up.
 */
export const failoverCandidates = (cluster: OmClusterRow) =>
  cluster.services
    .filter(
      (service) =>
        memberRole(service) === 'secondary' &&
        service.status === 'SERVICE_STATUS_UP'
    )
    .sort(
      (a, b) =>
        (memberLag(a) ?? Infinity) - (memberLag(b) ?? Infinity) ||
        memberHost(a).localeCompare(memberHost(b))
    );

/** Members up against the majority an election needs, counting every member as voting. */
export const memberQuorum = (cluster: OmClusterRow) => {
  const members = cluster.services.filter((service) => !isRouter(service));
  const up = members.filter(
    (service) => service.status === 'SERVICE_STATUS_UP'
  ).length;
  const majority = Math.floor(members.length / 2) + 1;
  return {
    up,
    total: members.length,
    majority,
    tolerates: Math.max(0, up - majority),
  };
};

export const memberMetrics = (
  service: OmService,
  metrics: Record<string, MemberMetrics> | undefined
) => (service.service_id ? metrics?.[service.service_id] : undefined);

/** The member with the least free space on its data directory's filesystem. */
export const lowestFreeDisk = (
  cluster: OmClusterRow,
  metrics: Record<string, MemberMetrics> | undefined
) => {
  let min: { bytes: number; service: OmService; daysLeft?: number } | null =
    null;
  for (const service of cluster.services) {
    const reading = memberMetrics(service, metrics);
    const bytes = reading?.diskFreeBytes;
    if (bytes !== undefined && (!min || bytes < min.bytes)) {
      min = { bytes, service, daysLeft: reading?.diskDaysLeft };
    }
  }
  return min;
};

export const lowestOplogMember = (cluster: OmClusterRow) => {
  let min: OmService | null = null;
  for (const service of cluster.services) {
    const seconds = service.oplog_window_seconds;
    if (
      seconds != null &&
      (min?.oplog_window_seconds == null || seconds < min.oplog_window_seconds)
    ) {
      min = service;
    }
  }
  return min;
};

/** The data-bearing member with the highest reading; routers' latency is the whole round trip. */
export const slowestMember = (
  cluster: OmClusterRow,
  latencyMs: Record<string, number> | undefined
) => {
  let max: { ms: number; service: OmService } | null = null;
  for (const service of cluster.services) {
    const ms = service.service_id ? latencyMs?.[service.service_id] : undefined;
    if (!isRouter(service) && ms !== undefined && (!max || ms > max.ms)) {
      max = { ms, service };
    }
  }
  return max;
};

/** The shard whose majority commit trails furthest, and the most any other trails. */
export const worstMajorityLag = (
  cluster: OmClusterRow,
  shards: ShardedMetrics['shards'] | undefined
) => {
  const lags = shardNames(cluster)
    .map((name) => ({ name, ms: shards?.[name]?.majorityLagMs }))
    .filter((entry): entry is { name: string; ms: number } =>
      Number.isFinite(entry.ms)
    )
    .sort((a, b) => b.ms - a.ms || a.name.localeCompare(b.name));
  const [worst, next] = lags;
  return worst ? { shard: worst.name, ms: worst.ms, othersMs: next?.ms } : null;
};

/** The router with the most client connections now, and its peak over the last 24 hours. */
export const busiestRouter = (
  cluster: OmClusterRow,
  metrics: Record<string, MemberMetrics> | undefined,
  peaks: ShardedMetrics['routerPeaks'] | undefined
) => {
  let max: {
    connections: number;
    service: OmService;
    peak?: { connections: number; at: number };
  } | null = null;
  for (const service of cluster.services.filter(isRouter)) {
    const connections = memberMetrics(service, metrics)?.connections;
    if (
      connections !== undefined &&
      (!max ||
        connections > max.connections ||
        (connections === max.connections &&
          memberHost(service).localeCompare(memberHost(max.service)) < 0))
    ) {
      max = {
        connections,
        service,
        peak: service.service_id ? peaks?.[service.service_id] : undefined,
      };
    }
  }
  return max;
};

/** The page a table can show: a page index from the URL can outlive the rows it pointed into. */
export const clampPage = (
  pagination: { pageIndex: number; pageSize: number },
  rowCount: number
) => {
  const lastPage = Math.max(0, Math.ceil(rowCount / pagination.pageSize) - 1);
  return pagination.pageIndex > lastPage
    ? { ...pagination, pageIndex: lastPage }
    : pagination;
};

/** Why a reading is missing once the readings have stopped loading. */
export const missingReason = (status: MetricsStatus) =>
  status === 'unavailable' ? 'metrics_unavailable' : 'metric_not_collected';

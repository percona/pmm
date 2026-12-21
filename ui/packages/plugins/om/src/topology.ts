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

/** Turning the topology document into rows as plain functions, the counterpart to inventory.ts, split out of the hooks so the roll-ups are testable without rendering. */

import type {
  OmCluster,
  OmClusterHealth,
  OmClusterRow,
  OmEnvironmentSection,
  OmProcessRole,
  OmService,
  OmServiceRow,
  OmServiceStatus,
  OmTopologyResponse,
  OmVersionSet,
} from './types';
import { UNMEASURED } from './constants';

/** Worst first: the order a reader looking for trouble wants services in. */
const SERVICE_STATUS_RANK: Record<OmServiceStatus, number> = {
  SERVICE_STATUS_DOWN: 0,
  SERVICE_STATUS_UNSPECIFIED: 1,
  SERVICE_STATUS_UP: 2,
};

/** Rank of a status for sorting, worst first. An unrecognised value sorts as unknown. */
export function serviceStatusRank(status: OmServiceStatus): number {
  return (
    SERVICE_STATUS_RANK[status] ??
    SERVICE_STATUS_RANK.SERVICE_STATUS_UNSPECIFIED
  );
}

/** A cluster's members with the down ones first, otherwise in the document's order. */
export function downFirst<T extends Pick<OmService, 'status'>>(
  services: T[]
): T[] {
  // Array.prototype.sort is stable, so members of equal status keep their order.
  return [...services].sort(
    (a, b) => serviceStatusRank(a.status) - serviceStatusRank(b.status)
  );
}

/** Worst first, as {@link SERVICE_STATUS_RANK} is. */
const CLUSTER_HEALTH_RANK: Record<OmClusterHealth, number> = {
  critical: 0,
  unknown: 1,
  healthy: 2,
};

/** Rank of a cluster's health for sorting, worst first. */
export function clusterHealthRank(health: OmClusterHealth): number {
  return CLUSTER_HEALTH_RANK[health] ?? CLUSTER_HEALTH_RANK.unknown;
}

// Any member down makes a cluster critical; healthy needs every member up, so an
// unreported member holds it at unknown rather than letting it read as fine.
export function clusterHealth(
  total: number,
  up: number,
  down: number
): OmClusterHealth {
  if (total === 0) {
    return 'unknown';
  }
  if (down > 0) {
    return 'critical';
  }
  return up === total ? 'healthy' : 'unknown';
}

/** Flatten the tree into one row per service with its grouping keys, so the table can sort and filter across the whole fleet while the nesting survives as columns. */
export function toServiceRows(
  topology: OmTopologyResponse | undefined
): OmServiceRow[] {
  if (!topology) {
    return [];
  }
  return topology.environments.flatMap((environment) =>
    environment.clusters.flatMap((cluster) =>
      cluster.services.map((service) => ({
        ...service,
        env_name: environment.env_name,
        cluster_name: cluster.name,
        cluster_id: cluster.id,
      }))
    )
  );
}

/** Order two MongoDB versions numerically including build suffix, with a text part like rc0 sorting as a pre-release before a number or none (8.0.0-rc0 < 8.0.0 < 8.0.0-1). */
export function compareVersions(a: string, b: string): number {
  const left = a.split(/[.-]/);
  const right = b.split(/[.-]/);
  for (let i = 0; i < Math.max(left.length, right.length); i++) {
    if (left[i] === undefined || right[i] === undefined) {
      const shorter = left[i] === undefined ? -1 : 1;
      const suffix = left[i] ?? right[i];
      return Number.isNaN(Number(suffix)) ? -shorter : shorter;
    }
    const x = Number(left[i]);
    const y = Number(right[i]);
    const order =
      Number.isNaN(x) && Number.isNaN(y)
        ? left[i].localeCompare(right[i], undefined, { numeric: true })
        : Number.isNaN(x)
          ? -1
          : Number.isNaN(y)
            ? 1
            : x - y;
    if (order !== 0) {
      return order;
    }
  }
  return 0;
}

const sortedVersions = (versions: Iterable<string>) =>
  [...versions].sort(compareVersions);

export const isRouter = (service: Pick<OmService, 'process_role'>) =>
  service.process_role === 'PROCESS_ROLE_MONGOS';

/** An arbiter reads `ARBITER` only while up, so its role is checked too. */
export const isArbiter = (service: Pick<OmService, 'process_role' | 'state'>) =>
  service.process_role === 'PROCESS_ROLE_ARBITER' ||
  service.state === 'ARBITER';

/** A member that holds data, which a router and an arbiter do not, so neither can drift a replica set off its version. */
const isDataBearing = (service: OmService) =>
  !isRouter(service) && !isArbiter(service);

/** Each replica set's versions among its data-bearing members, so a sharded cluster drifts only when one set runs two versions rather than when its shards each run their own. */
function versionSets(services: OmService[]): OmVersionSet[] {
  const sets = new Map<string, Set<string>>();
  for (const service of services) {
    if (
      !service.replication_set ||
      !service.version ||
      !isDataBearing(service)
    ) {
      continue;
    }
    const versions = sets.get(service.replication_set) ?? new Set<string>();
    versions.add(service.version);
    sets.set(service.replication_set, versions);
  }
  return [...sets]
    .map(([replicationSet, versions]) => ({
      replication_set: replicationSet,
      versions: sortedVersions(versions),
    }))
    .sort((a, b) => a.replication_set.localeCompare(b.replication_set));
}

/** A percentage reading, with the worker's not-measured `-1` as null. */
const measured = (value: number | null | undefined) =>
  value == null || value === UNMEASURED ? null : value;

// Roll one cluster into a row: lag is the worst (maximum) member, the oplog window the
// tightest (minimum), and a member reporting neither is skipped, so all-absent keeps null.
function rollUpCluster(
  cluster: OmCluster,
  envName: string | null | undefined
): OmClusterRow {
  const byProcessRole: Partial<Record<OmProcessRole, number>> = {};
  const byState: Record<string, number> = {};
  const versions = new Set<string>();
  let maxLag: number | null = null;
  let minWindow: number | null = null;
  let maxCpu: number | null = null;
  let minConnectionsFree: number | null = null;
  let lastSeen: { at: string; time: number } | null = null;

  for (const service of cluster.services) {
    byProcessRole[service.process_role] =
      (byProcessRole[service.process_role] ?? 0) + 1;
    if (service.state) {
      byState[service.state] = (byState[service.state] ?? 0) + 1;
    }
    if (service.version) {
      versions.add(service.version);
    }
    // `!= null`, not `!== null`: these proto3 optional scalars arrive as undefined when
    // absent, which a `!== null` guard would admit into Math.max and report NaN.
    if (service.replication_lag_seconds != null) {
      maxLag =
        maxLag == null
          ? service.replication_lag_seconds
          : Math.max(maxLag, service.replication_lag_seconds);
    }
    if (service.oplog_window_seconds != null) {
      minWindow =
        minWindow == null
          ? service.oplog_window_seconds
          : Math.min(minWindow, service.oplog_window_seconds);
    }
    const cpu = measured(service.cpu_usage_percent);
    if (cpu != null) {
      maxCpu = maxCpu == null ? cpu : Math.max(maxCpu, cpu);
    }
    const connectionsFree = measured(service.connections_free_percent);
    if (connectionsFree != null) {
      minConnectionsFree =
        minConnectionsFree == null
          ? connectionsFree
          : Math.min(minConnectionsFree, connectionsFree);
    }
    const observed = service.observed_at
      ? Date.parse(service.observed_at)
      : NaN;
    if (!Number.isNaN(observed) && (!lastSeen || observed < lastSeen.time)) {
      lastSeen = { at: service.observed_at as string, time: observed };
    }
  }
  const sets = versionSets(cluster.services);

  const total = cluster.services.length;
  const up = cluster.services.filter(
    (service) => service.status === 'SERVICE_STATUS_UP'
  ).length;
  const down = cluster.services.filter(
    (service) => service.status === 'SERVICE_STATUS_DOWN'
  ).length;

  return {
    env_name: envName,
    cluster_name: cluster.name,
    id: cluster.id,
    services: cluster.services,
    total_services: total,
    up_services: up,
    down_services: down,
    health: clusterHealth(total, up, down),
    by_process_role: byProcessRole,
    by_state: byState,
    type: cluster.type,
    managed: cluster.managed,
    project_id: cluster.project_id ?? undefined,
    om_cluster_id: cluster.om_cluster_id ?? undefined,
    versions: sortedVersions(versions),
    version_sets: sets,
    version_drift: sets.some((set) => set.versions.length > 1),
    last_seen_at: lastSeen?.at ?? null,
    max_cpu_percent: maxCpu,
    min_connections_free_percent: minConnectionsFree,
    max_replication_lag_seconds: maxLag,
    min_oplog_window_seconds: minWindow,
  };
}

/** Roll the tree up to one row per cluster, keeping its environment, derived from the one fleet document so the overview and the topology table never drift apart. */
export function toClusterRows(
  topology: OmTopologyResponse | undefined
): OmClusterRow[] {
  if (!topology) {
    return [];
  }
  return topology.environments.flatMap((environment) =>
    environment.clusters.map((cluster) =>
      rollUpCluster(cluster, environment.env_name)
    )
  );
}

/** The same roll-up kept under its environment, with per-environment counts summed from the cluster rows since `summary` is fleet-wide. */
export function toEnvironmentSections(
  topology: OmTopologyResponse | undefined
): OmEnvironmentSection[] {
  if (!topology) {
    return [];
  }
  return topology.environments.map((environment) => {
    const clusters = environment.clusters.map((cluster) =>
      rollUpCluster(cluster, environment.env_name)
    );
    return {
      env_name: environment.env_name,
      clusters,
      total_services: clusters.reduce(
        (total, cluster) => total + cluster.total_services,
        0
      ),
      up_services: clusters.reduce(
        (total, cluster) => total + cluster.up_services,
        0
      ),
      down_services: clusters.reduce(
        (total, cluster) => total + cluster.down_services,
        0
      ),
    };
  });
}

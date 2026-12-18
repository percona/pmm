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

import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { fetchJson } from '../api';
import { queryInstant, queryRange } from '../metrics/grafanaQuery';
import { isRouter } from '../topology';
import type { OmClusterRow } from '../types';
import {
  MIN_RATE_WINDOW_SECONDS,
  SHARDED_REFRESH_MS,
  SLOW_REFRESH_MS,
  WORKLOAD_POINTS,
  WORKLOAD_RANGES,
  type WorkloadRangeId,
} from './ClusterDetails.constants';
import {
  QAN_REPORT_PATH,
  type QanReport,
  topQueryRequest,
  toTopQuery,
} from './ClusterDetails.qan';
import {
  shardedLiveQueries,
  shardedSlowQueries,
  shardedWorkloadQueries,
  toShardedMetrics,
  toShardedWorkload,
} from './ClusterDetails.queries';
import type { ShardedWorkload } from './ClusterDetails.types';
import { memberServiceIds } from './ClusterDetails.utils';
import { metricsState, useMetricsScope } from './useMetricsScope';

const NO_WORKLOAD: ShardedWorkload = {
  readsPerSecond: [],
  writesPerSecond: [],
  writeLatencyMs: [],
};

/** The shards', routers' and balancer's readings; idle for other cluster types. */
export const useShardedMetrics = (cluster: OmClusterRow) => {
  const scope = useMetricsScope(cluster);
  const { serviceIds, uid } = scope;
  const enabled = scope.enabled && cluster.type === 'CLUSTER_TYPE_SHARDED';
  const live = useQuery({
    queryKey: ['om', 'cluster-metrics', 'sharded-live', uid, serviceIds],
    queryFn: () => queryInstant(uid, shardedLiveQueries(serviceIds)),
    enabled,
    staleTime: SHARDED_REFRESH_MS,
    refetchInterval: SHARDED_REFRESH_MS,
  });
  const slow = useQuery({
    queryKey: ['om', 'cluster-metrics', 'sharded-slow', uid, serviceIds],
    queryFn: () => queryInstant(uid, shardedSlowQueries(serviceIds)),
    enabled,
    staleTime: SLOW_REFRESH_MS,
    refetchInterval: SLOW_REFRESH_MS,
  });
  // Either query's readings show without the other's, so one failed query blanks only its own.
  const data = useMemo(
    () =>
      live.data || slow.data
        ? toShardedMetrics({ ...live.data, ...slow.data })
        : undefined,
    [live.data, slow.data]
  );
  const state = metricsState(scope, { data, error: live.error ?? slow.error });
  const loading =
    enabled && ((!live.data && !live.error) || (!slow.data && !slow.error));
  return {
    ...state,
    status: state.status === 'ready' && loading ? 'pending' : state.status,
  };
};

export type ShardedMetricsState = ReturnType<typeof useShardedMetrics>;

/** Reads and writes through the routers, and write latency, over the chosen period. */
export const useShardedWorkload = (
  cluster: OmClusterRow,
  rangeId: WorkloadRangeId
) => {
  const scope = useMetricsScope(cluster);
  const { uid, enabled } = scope;
  const [routerIds, dataMemberIds] = useMemo(
    () => [
      memberServiceIds(cluster.services.filter(isRouter)),
      memberServiceIds(
        cluster.services.filter((service) => !isRouter(service))
      ),
    ],
    [cluster.services]
  );
  const rangeSeconds = WORKLOAD_RANGES[rangeId];
  const stepSeconds = rangeSeconds / WORKLOAD_POINTS;
  // A refresh sooner than one step would draw the same points again.
  const refreshMs = Math.max(SHARDED_REFRESH_MS, stepSeconds * 1000);
  const query = useQuery({
    queryKey: [
      'om',
      'cluster-metrics',
      'sharded-workload',
      uid,
      routerIds,
      dataMemberIds,
      rangeId,
    ],
    queryFn: async () =>
      toShardedWorkload(
        await queryRange(
          uid,
          shardedWorkloadQueries(
            routerIds,
            dataMemberIds,
            Math.max(stepSeconds, MIN_RATE_WINDOW_SECONDS)
          ),
          { from: `now-${rangeSeconds}s`, stepSeconds }
        )
      ),
    enabled: enabled && routerIds.length > 0 && dataMemberIds.length > 0,
    staleTime: refreshMs,
    refetchInterval: refreshMs,
  });
  // Without monitored routers there are no client operations to read, rather than a read still running.
  const noRouters = routerIds.length === 0;
  return {
    ...metricsState(scope, {
      data: noRouters ? NO_WORKLOAD : query.data,
      error: query.error,
    }),
    fetchedAt: query.dataUpdatedAt || Date.now(),
    rangeMs: rangeSeconds * 1000,
    stepMs: stepSeconds * 1000,
  };
};

/** The cluster's query with the most load in QAN over the last hour, read by its services' names. */
export const useTopQuery = (cluster: OmClusterRow) => {
  const serviceNames = useMemo(
    () => cluster.services.map((service) => service.service_name).sort(),
    [cluster.services]
  );
  return useQuery({
    queryKey: ['om', 'qan', 'top-query', cluster.id, serviceNames],
    queryFn: async () =>
      toTopQuery(
        await fetchJson<QanReport>(QAN_REPORT_PATH, {
          method: 'POST',
          body: JSON.stringify(topQueryRequest(serviceNames, Date.now())),
        })
      ),
    enabled: serviceNames.length > 0,
    staleTime: SLOW_REFRESH_MS,
    refetchInterval: SLOW_REFRESH_MS,
  });
};

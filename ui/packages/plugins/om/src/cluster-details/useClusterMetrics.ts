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
import { queryInstant } from '../metrics/grafanaQuery';
import type { OmClusterRow } from '../types';
import {
  liveQueries,
  memberNodes,
  slowQueries,
  toClusterMetrics,
} from './ClusterDetails.queries';
import { SLOW_REFRESH_MS } from './ClusterDetails.constants';
import { metricsState, useMetricsScope } from './useMetricsScope';

const LIVE_REFRESH_MS = 30_000;

/** The cluster's readings from VictoriaMetrics, refreshed with the snapshot. */
export const useClusterMetrics = (cluster: OmClusterRow) => {
  const scope = useMetricsScope(cluster);
  const { serviceIds, uid, enabled } = scope;
  const sharded = cluster.type === 'CLUSTER_TYPE_SHARDED';

  const slow = useQuery({
    queryKey: ['om', 'cluster-metrics', 'slow', uid, serviceIds],
    queryFn: () => queryInstant(uid, slowQueries(serviceIds, sharded)),
    enabled,
    staleTime: SLOW_REFRESH_MS,
    refetchInterval: SLOW_REFRESH_MS,
  });
  const nodeIds = useMemo(
    () => [...new Set(memberNodes(slow.data).values())].filter(Boolean).sort(),
    [slow.data]
  );
  const live = useQuery({
    queryKey: ['om', 'cluster-metrics', 'live', uid, serviceIds, nodeIds],
    queryFn: () => queryInstant(uid, liveQueries(serviceIds, nodeIds, sharded)),
    // Waits for the nodes so its node readings are scoped to this cluster's.
    enabled: enabled && !slow.isPending,
    refetchInterval: LIVE_REFRESH_MS,
  });

  const data = useMemo(
    () =>
      live.data
        ? toClusterMetrics(serviceIds, live.data, slow.data)
        : undefined,
    [serviceIds, live.data, slow.data]
  );
  return metricsState(scope, { data, error: live.error ?? slow.error });
};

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

import { useQuery } from '@tanstack/react-query';
import { queryInstant, queryRange } from '../metrics/grafanaQuery';
import type { OmClusterRow } from '../types';
import {
  HISTORY_DAYS,
  HISTORY_STEP_SECONDS,
  SLOW_REFRESH_MS,
} from './ClusterDetails.constants';
import {
  historyQueries,
  toClusterHistory,
  toClusterWorkload,
  workloadQueries,
} from './ClusterDetails.queries';
import { metricsState, useMetricsScope } from './useMetricsScope';

const HISTORY_FROM = `now-${HISTORY_DAYS}d`;

/** The cluster's last 7 days of oplog window and lag. */
export const useClusterHistory = (cluster: OmClusterRow) => {
  const scope = useMetricsScope(cluster);
  const { serviceIds, uid, enabled } = scope;
  const history = useQuery({
    queryKey: ['om', 'cluster-metrics', 'history', uid, serviceIds],
    queryFn: async () =>
      toClusterHistory(
        await queryRange(uid, historyQueries(serviceIds), {
          from: HISTORY_FROM,
          stepSeconds: HISTORY_STEP_SECONDS,
        })
      ),
    enabled,
    staleTime: SLOW_REFRESH_MS,
    refetchInterval: SLOW_REFRESH_MS,
  });
  return { ...metricsState(scope, history), fetchedAt: history.dataUpdatedAt };
};

/** The cluster's last 7 days of oplog window and lag, and its last hour's workload. */
export const useClusterTrends = (cluster: OmClusterRow) => {
  const scope = useMetricsScope(cluster);
  const { serviceIds, uid, enabled } = scope;
  const history = useClusterHistory(cluster);
  const workload = useQuery({
    queryKey: ['om', 'cluster-metrics', 'workload', uid, serviceIds],
    queryFn: async () =>
      toClusterWorkload(await queryInstant(uid, workloadQueries(serviceIds))),
    enabled,
    staleTime: SLOW_REFRESH_MS,
    refetchInterval: SLOW_REFRESH_MS,
  });

  return { history, workload: metricsState(scope, workload) };
};

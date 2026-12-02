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
import { queryInstant, queryRange } from '../metrics/grafanaQuery';
import { useMetricsDatasourceUid } from '../metrics/useMetricsDatasourceUid';
import type { OmClusterRow } from '../types';
import {
  historyQueries,
  toClusterHistory,
  toClusterWorkload,
  workloadQueries,
} from './ClusterDetails.queries';
import { memberServiceIds } from './ClusterDetails.utils';

/** Hourly points and hour-long rates barely move between reads. */
const TRENDS_REFRESH_MS = 5 * 60_000;
const HISTORY_FROM = 'now-7d';
const HISTORY_STEP_SECONDS = 60 * 60;

/** The cluster's last 7 days of oplog window and lag, and its last hour's workload. */
export const useClusterTrends = (cluster: OmClusterRow, enabled = true) => {
  const serviceIds = useMemo(
    () => memberServiceIds(cluster.services),
    [cluster.services]
  );
  const datasource = useMetricsDatasourceUid();
  const uid = datasource.data ?? '';
  const ready = enabled && !!uid && serviceIds.length > 0;

  const history = useQuery({
    queryKey: ['om', 'cluster-metrics', 'history', uid, serviceIds],
    queryFn: async () =>
      toClusterHistory(
        await queryRange(uid, historyQueries(serviceIds), {
          from: HISTORY_FROM,
          stepSeconds: HISTORY_STEP_SECONDS,
        })
      ),
    enabled: ready,
    staleTime: TRENDS_REFRESH_MS,
    refetchInterval: TRENDS_REFRESH_MS,
  });
  const workload = useQuery({
    queryKey: ['om', 'cluster-metrics', 'workload', uid, serviceIds],
    queryFn: async () =>
      toClusterWorkload(await queryInstant(uid, workloadQueries(serviceIds))),
    enabled: ready,
    staleTime: TRENDS_REFRESH_MS,
    refetchInterval: TRENDS_REFRESH_MS,
  });

  const state = <T>(query: { data?: T; error: Error | null }) => {
    const error = datasource.error ?? query.error;
    return {
      data: query.data,
      error,
      isPending: !error && !query.data && (datasource.isPending || ready),
    };
  };
  return { history: state(history), workload: state(workload) };
};

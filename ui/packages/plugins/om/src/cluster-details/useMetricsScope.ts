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
import { useMetricsDatasourceUid } from '../metrics/useMetricsDatasourceUid';
import type { OmClusterRow } from '../types';
import type { MetricsStatus } from './ClusterDetails.types';
import { memberServiceIds } from './ClusterDetails.utils';

/** What every cluster metrics query is scoped to, and whether it can run yet. */
export const useMetricsScope = (cluster: OmClusterRow) => {
  const serviceIds = useMemo(
    () => memberServiceIds(cluster.services),
    [cluster.services]
  );
  const datasource = useMetricsDatasourceUid();
  const uid = datasource.data ?? '';
  return {
    serviceIds,
    uid,
    datasource,
    enabled: !!uid && serviceIds.length > 0,
  };
};

export type MetricsScope = ReturnType<typeof useMetricsScope>;

/** A query's state as the sections show it; `data` is its answer, if any. */
export const metricsState = <T>(
  scope: MetricsScope,
  query: { data?: T; error: Error | null }
) => {
  const error = scope.datasource.error ?? query.error;
  const status: MetricsStatus = error
    ? 'unavailable'
    : scope.datasource.isPending || (scope.enabled && !query.data)
      ? 'pending'
      : 'ready';
  return { data: query.data, status, error };
};

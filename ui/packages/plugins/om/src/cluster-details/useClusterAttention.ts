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
import { useQueries } from '@tanstack/react-query';
import { useAuth } from '@pmm-extensions/api';
import { useOmFiringAlerts } from '../alertHooks';
import { OmApiError, fetchJson } from '../api';
import { periodSince } from '../inventory';
import type { OmClusterRow } from '../types';
import {
  type AdvisorInsight,
  checksNotRun,
  clusterAlerts,
  currentRecommendations,
} from './ClusterDetails.attention';
import { memberServiceIds } from './ClusterDetails.utils';

const INSIGHTS_REFRESH_MS = 5 * 60_000;
/** Enough for one result of every check, whatever its interval. */
const INSIGHTS_PAGE_SIZE = 500;

/** Alerts firing for the cluster's services or its cluster label, worst first. */
export const useClusterAlerts = (cluster: OmClusterRow) => {
  const { data, isPending, error } = useOmFiringAlerts();
  return {
    data: useMemo(() => data && clusterAlerts(cluster, data), [cluster, data]),
    isPending,
    error,
  };
};

const fetchInsights = async (serviceId: string) => {
  const params = new URLSearchParams({
    service_id: serviceId,
    from: periodSince('week') ?? '',
    page_size: String(INSIGHTS_PAGE_SIZE),
  });
  const { results } = await fetchJson<{ results?: AdvisorInsight[] }>(
    `/v1/advisors/insights?${params.toString()}`
  );
  return results ?? [];
};

const combineInsights = (
  results: {
    data?: AdvisorInsight[];
    isPending: boolean;
    error: Error | null;
  }[]
) => {
  const error = results.find((result) => result.error)?.error;
  const insights = results.flatMap((result) => result.data ?? []);
  return {
    data: currentRecommendations(insights),
    notRun: checksNotRun(insights),
    isPending: results.some((result) => result.isPending),
    forbidden: error instanceof OmApiError && error.status === 403,
    error,
  };
};

const FORBIDDEN = {
  data: [],
  notRun: 0,
  isPending: false,
  forbidden: true,
  error: undefined,
};

/**
 * Failed advisor checks on the cluster's members. Advisors need the Editor role, so a
 * Viewer gets `forbidden` without asking, as does anyone the server refuses.
 */
export const useClusterRecommendations = (cluster: OmClusterRow) => {
  const { isEditor } = useAuth();
  const recommendations = useQueries({
    queries: memberServiceIds(cluster.services).map((serviceId) => ({
      queryKey: ['om', 'advisor-insights', serviceId],
      queryFn: () => fetchInsights(serviceId),
      refetchInterval: INSIGHTS_REFRESH_MS,
      enabled: isEditor,
    })),
    combine: combineInsights,
  });
  return isEditor ? recommendations : FORBIDDEN;
};

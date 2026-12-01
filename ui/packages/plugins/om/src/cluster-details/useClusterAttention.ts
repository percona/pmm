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

import { useCallback } from 'react';
import { useQueries, useQuery } from '@tanstack/react-query';
import { OmApiError, fetchJson } from '../api';
import type { OmClusterRow } from '../types';
import {
  type AdvisorInsight,
  type AlertmanagerAlert,
  EVENTS_WINDOW_DAYS,
  clusterAlerts,
  currentRecommendations,
} from './ClusterDetails.attention';

const ALERTS_REFRESH_MS = 30_000;
const INSIGHTS_REFRESH_MS = 5 * 60_000;
/** Enough for one result of every check, whatever its interval. */
const INSIGHTS_PAGE_SIZE = 500;

const FIRING_ALERTS =
  '/graph/api/alertmanager/grafana/api/v2/alerts?active=true&silenced=false&inhibited=false';

/** Alerts firing for the cluster's services or its cluster label, worst first. */
export const useClusterAlerts = (cluster: OmClusterRow) =>
  useQuery({
    queryKey: ['om', 'alerts', 'firing'],
    queryFn: () => fetchJson<AlertmanagerAlert[]>(FIRING_ALERTS),
    refetchInterval: ALERTS_REFRESH_MS,
    select: useCallback(
      (alerts: AlertmanagerAlert[]) => clusterAlerts(cluster, alerts),
      [cluster]
    ),
  });

const fetchInsights = async (serviceId: string) => {
  const params = new URLSearchParams({
    service_id: serviceId,
    from: new Date(
      Date.now() - EVENTS_WINDOW_DAYS * 24 * 60 * 60 * 1000
    ).toISOString(),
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
  return {
    data: currentRecommendations(
      results.flatMap((result) => result.data ?? [])
    ),
    isPending: results.some((result) => result.isPending),
    forbidden: error instanceof OmApiError && error.status === 403,
    error,
  };
};

/**
 * Failed advisor checks on the cluster's members. Advisors need the Editor role,
 * so for a Viewer this is `forbidden` rather than an error.
 */
export const useClusterRecommendations = (cluster: OmClusterRow) =>
  useQueries({
    queries: cluster.services
      .map((service) => service.service_id)
      .filter((id): id is string => !!id)
      .map((serviceId) => ({
        queryKey: ['om', 'advisor-insights', serviceId],
        queryFn: () => fetchInsights(serviceId),
        refetchInterval: INSIGHTS_REFRESH_MS,
      })),
    combine: combineInsights,
  });

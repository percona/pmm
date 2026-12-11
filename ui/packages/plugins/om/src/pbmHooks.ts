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

import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { request } from './api';
import type { OmListClusterPbmSummariesResponse, OmPbmSummary } from './types';

const PBM_KEY = ['om:pbm-summaries'];

/** Aligned with the topology snapshot: the backup read moves no faster than a scan. */
const PBM_POLL_MS = 30000;

/**
 * Every managed cluster's backup state in one request, so the Clusters tab reads the whole
 * fleet's posture and joins each row by OmClusterRow.om_cluster_id.
 */
export function useClusterPbmSummaries() {
  return useQuery<OmPbmSummary[]>({
    queryKey: PBM_KEY,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const { summaries } = await request<OmListClusterPbmSummariesResponse>(
        '/clusters/pbmSummaries'
      );
      return summaries ?? [];
    },
    refetchInterval: PBM_POLL_MS,
    refetchIntervalInBackground: true,
  });
}

/** Index summaries by cluster id so a cluster row looks its own up in constant time. */
export function pbmByClusterId(
  summaries: OmPbmSummary[] | undefined
): Map<string, OmPbmSummary> {
  return new Map(
    (summaries ?? []).map((summary) => [summary.cluster_id, summary])
  );
}

/** A row's PBM summary, or undefined for a monitored cluster (no managed id). */
export function pbmSummaryOf(
  omClusterId: string | null | undefined,
  byCluster: Map<string, OmPbmSummary>
): OmPbmSummary | undefined {
  return omClusterId ? byCluster.get(omClusterId) : undefined;
}

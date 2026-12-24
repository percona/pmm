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

import { useEffect, useRef } from 'react';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
  type QueryKey,
} from '@tanstack/react-query';
import { request } from './api';
import { isOperationTerminal } from './operationHooks';
import type {
  OmListClusterPbmSummariesResponse,
  OmOperation,
  OmPbmConfigureState,
  OmPbmMemberHost,
  OmPbmSummary,
} from './types';

export const PBM_KEY = ['om:pbm-summaries'];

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

const PBM_KEYS: readonly QueryKey[] = [PBM_KEY];

/** Re-read the backup summaries, or the keys given, each time a backup-agent operation settles, keyed by its version so a resumed one that settles again re-reads them. */
export function useRefreshPbmAfterOperation(
  operation: OmOperation | undefined,
  keys: readonly QueryKey[] = PBM_KEYS
) {
  const queryClient = useQueryClient();
  const refreshedFor = useRef<string | null>(null);
  const settled =
    operation && isOperationTerminal(operation)
      ? `${operation.id}:${operation.version}`
      : null;
  useEffect(() => {
    if (!settled || refreshedFor.current === settled) {
      return;
    }
    refreshedFor.current = settled;
    keys.forEach((queryKey) => queryClient.invalidateQueries({ queryKey }));
  }, [settled, queryClient, keys]);
}

/** Why a cluster's configure state is what it is, in the server's words, or empty; never a bare reason code. */
export const pbmConfigureReason = (
  configure: OmPbmConfigureState | null | undefined
): string => configure?.detail || '';

const OPEN_CONFIGURE_STATES = new Set([
  'checking',
  'awaiting_approval',
  'applying',
  'failed',
]);

/** The configure operation still open on a cluster, or null when none is. */
export const openConfigureOf = (
  configure: OmPbmConfigureState | null | undefined
): string | null =>
  configure && OPEN_CONFIGURE_STATES.has(configure.state)
    ? configure.operation_id || null
    : null;

/** The members whose connection file keeps the agent's password unencrypted, so the UI can warn about them. */
export function unencryptedPbmMembers(
  summary: OmPbmSummary | undefined
): OmPbmMemberHost[] {
  return (summary?.members ?? []).filter(
    (member) => member.connection_form && member.connection_form !== 'encrypted'
  );
}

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

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { asViewer } from '../../tests/auth';
import { replicaSetCluster, topology } from '../../tests/fixtures';
import { useOmFiringAlerts } from '../alertHooks';
import { toClusterRows } from '../topology';
import {
  useClusterAlerts,
  useClusterRecommendations,
} from './useClusterAttention';

const client = new QueryClient({
  defaultOptions: { queries: { retry: false } },
});
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={client}>{children}</QueryClientProvider>
);

const clusterRow = () =>
  toClusterRows(
    topology([{ env_name: 'prod', clusters: [replicaSetCluster()] }])
  )[0];

const firing = (serviceId: string) => ({
  fingerprint: serviceId,
  startsAt: '2026-12-15T10:00:00Z',
  labels: { alertname: 'down', severity: 'critical', service_id: serviceId },
});

describe('useClusterAlerts', () => {
  afterEach(() => {
    client.clear();
    vi.restoreAllMocks();
  });

  it('keeps the cluster’s alerts from the same request as the Fleet page', async () => {
    const fetchStub = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        new Response(JSON.stringify([firing('rpt-1-id'), firing('other')]))
      );

    const { result } = renderHook(
      () => ({
        cluster: useClusterAlerts(clusterRow()),
        fleet: useOmFiringAlerts(),
      }),
      { wrapper }
    );

    await waitFor(() => expect(result.current.cluster.data).toHaveLength(1));
    expect(result.current.fleet.data).toHaveLength(2);
    expect(fetchStub).toHaveBeenCalledTimes(1);
  });
});

describe('useClusterRecommendations', () => {
  afterEach(() => {
    client.clear();
    vi.restoreAllMocks();
  });

  it('asks nothing for a Viewer, who may not read advisor results', () => {
    asViewer();
    const fetchStub = vi.spyOn(globalThis, 'fetch');
    const cluster = clusterRow();

    const { result } = renderHook(() => useClusterRecommendations(cluster), {
      wrapper,
    });

    expect(result.current).toMatchObject({ forbidden: true, isPending: false });
    expect(fetchStub).not.toHaveBeenCalled();
  });

  it('counts the checks that could not run beside the failures', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(
      async () =>
        new Response(
          JSON.stringify({
            results: [
              {
                id: 'e',
                check_name: 'mongodb_xfs_ftype',
                service_id: 'rpt-1-id',
                service_name: 'rpt-1',
                status: 'ADVISOR_CHECK_RESULT_STATUS_ERROR',
                summary: 'xfs',
                description: '',
                severity: 'SEVERITY_INFO',
                checked_at: '2026-12-18T06:00:00Z',
              },
            ],
          })
        )
    );
    const cluster = clusterRow();

    const { result } = renderHook(() => useClusterRecommendations(cluster), {
      wrapper,
    });

    await waitFor(() => expect(result.current.isPending).toBe(false));
    expect(result.current).toMatchObject({
      data: [],
      notRun: 1,
      forbidden: false,
    });
  });
});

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
import { describe, expect, it, vi } from 'vitest';
import { replicaSetCluster, topology } from '../../tests/fixtures';
import { toClusterRows } from '../topology';
import { useClusterMetrics } from './useClusterMetrics';

const { queryInstant } = vi.hoisted(() => ({ queryInstant: vi.fn() }));

vi.mock('../metrics/grafanaQuery', () => ({
  queryInstant,
  fetchMetricsDatasourceUid: () => Promise.resolve('metrics'),
}));

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider
    client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
  >
    {children}
  </QueryClientProvider>
);

const clusterRow = () =>
  toClusterRows(
    topology([{ env_name: 'prod', clusters: [replicaSetCluster()] }])
  )[0];

describe('useClusterMetrics', () => {
  it('reports the readings unavailable when the slow batch fails', async () => {
    const failure = new Error('Request failed with 400');
    queryInstant.mockImplementation((_uid: string, queries: object) =>
      'placement' in queries ? Promise.reject(failure) : Promise.resolve({})
    );

    const { result } = renderHook(() => useClusterMetrics(clusterRow()), {
      wrapper,
    });

    await waitFor(() => expect(result.current.status).toBe('unavailable'));
    expect(result.current.error).toBe(failure);
  });
});

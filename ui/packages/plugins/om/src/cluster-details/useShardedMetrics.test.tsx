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
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  replicaSetCluster,
  shardedCluster,
  topology,
} from '../../tests/fixtures';
import { toClusterRows } from '../topology';
import type { OmCluster } from '../types';
import {
  useShardedMetrics,
  useShardedWorkload,
  useTopQuery,
} from './useShardedMetrics';

const { queryInstant, queryRange, fetchJson } = vi.hoisted(() => ({
  queryInstant: vi.fn(),
  queryRange: vi.fn(),
  fetchJson: vi.fn(),
}));

vi.mock('../metrics/grafanaQuery', () => ({
  queryInstant,
  queryRange,
  fetchMetricsDatasourceUid: () => Promise.resolve('metrics'),
}));
vi.mock('../api', () => ({ fetchJson }));

let queryClient: QueryClient;

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
);

beforeEach(() => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
});

const row = (cluster: OmCluster) =>
  toClusterRows(topology([{ env_name: 'prod', clusters: [cluster] }]))[0];

const series = (value: number, labels: Record<string, string>) => ({
  labels,
  value,
});

describe('useShardedMetrics', () => {
  beforeEach(() => {
    queryInstant.mockReset();
  });

  it('keeps the per-minute readings when the slow batch fails', async () => {
    const failure = new Error('Request failed with 422');
    queryInstant.mockImplementation((_uid: string, queries: object) =>
      'dataSize' in queries
        ? Promise.reject(failure)
        : Promise.resolve({
            readLatency: [series(2500, { service_id: 'shard-a-1-id' })],
          })
    );

    const cluster = row(shardedCluster());
    const { result } = renderHook(() => useShardedMetrics(cluster), {
      wrapper,
    });

    await waitFor(() => expect(result.current.status).toBe('unavailable'));
    expect(result.current.error).toBe(failure);
    expect(result.current.data?.readLatencyMs).toEqual({
      'shard-a-1-id': 2.5,
    });
  });

  it('stays pending until both batches answer', async () => {
    let answerSlow: (value: object) => void = () => undefined;
    queryInstant.mockImplementation((_uid: string, queries: object) =>
      'dataSize' in queries
        ? new Promise((resolve) => {
            answerSlow = resolve;
          })
        : Promise.resolve({})
    );

    const cluster = row(shardedCluster());
    const { result } = renderHook(() => useShardedMetrics(cluster), {
      wrapper,
    });

    await waitFor(() => expect(result.current.data).toBeDefined());
    expect(result.current.status).toBe('pending');
    answerSlow({});
    await waitFor(() => expect(result.current.status).toBe('ready'));
  });

  it('reads nothing for a replica set', async () => {
    const cluster = row(replicaSetCluster());
    const { result } = renderHook(() => useShardedMetrics(cluster), {
      wrapper,
    });

    await waitFor(() => expect(result.current.data).toBeUndefined());
    expect(queryInstant).not.toHaveBeenCalled();
  });
});

describe('useShardedWorkload', () => {
  const point = { timestamp: 1000, value: 9000 };
  const withRoles = (keep: (isRouter: boolean) => boolean) =>
    row(
      shardedCluster({
        services: shardedCluster().services.filter((member) =>
          keep(member.process_role === 'PROCESS_ROLE_MONGOS')
        ),
      })
    );

  beforeEach(() => {
    queryRange.mockReset();
  });

  it('charts the data members’ write latency when no router is monitored', async () => {
    queryRange.mockResolvedValue({
      writeLatency: [{ labels: {}, points: [point] }],
    });
    const cluster = withRoles((isRouter) => !isRouter);
    const { result } = renderHook(() => useShardedWorkload(cluster, '6h'), {
      wrapper,
    });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.data).toEqual({
      readsPerSecond: [],
      writesPerSecond: [],
      writeLatencyMs: [{ timestamp: 1000, value: 9 }],
    });
    expect(Object.keys(queryRange.mock.calls[0][1])).toEqual(['writeLatency']);
  });

  it('charts the routers’ operations when no data member is monitored', async () => {
    queryRange.mockResolvedValue({ reads: [{ labels: {}, points: [point] }] });
    const cluster = withRoles((isRouter) => isRouter);
    const { result } = renderHook(() => useShardedWorkload(cluster, '6h'), {
      wrapper,
    });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.data?.readsPerSecond).toEqual([point]);
    expect(Object.keys(queryRange.mock.calls[0][1])).toEqual([
      'reads',
      'writes',
    ]);
  });

  it('has nothing to chart without members, rather than loading forever', async () => {
    const cluster = withRoles(() => false);
    const { result } = renderHook(() => useShardedWorkload(cluster, '6h'), {
      wrapper,
    });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.data).toBeUndefined();
    expect(queryRange).not.toHaveBeenCalled();
  });
});

describe('useTopQuery', () => {
  it('asks QAN about the cluster’s own services, not its shareable name', async () => {
    fetchJson.mockResolvedValue({ rows: [] });

    const cluster = row(shardedCluster());
    const { result } = renderHook(() => useTopQuery(cluster), {
      wrapper,
    });

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    const [, init] = fetchJson.mock.calls[0];
    expect(JSON.parse(init.body).labels).toEqual([
      {
        key: 'service_name',
        value: ['cfg-1', 'mongos-1', 'mongos-2', 'shard-a-1', 'shard-b-1'],
      },
    ]);
  });
});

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

import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useOmOperation } from '../src/operationHooks';

let status: string;
let version: number;

const fetchMock = vi.fn(
  async (_input: RequestInfo | URL, _init?: RequestInit) =>
    new Response(
      JSON.stringify({
        operation: { id: 'op-1', kind: 'pbm.configure', status, version },
        steps: [],
      }),
      { status: 200 }
    )
);

let queryClient: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
);

// Query hands a read to its observers on a timer of its own, one tick after the read.
const settle = async (ms: number) => {
  await act(() => vi.advanceTimersByTimeAsync(ms));
  await act(() => vi.advanceTimersByTimeAsync(1));
};

beforeEach(() => {
  vi.useFakeTimers();
  status = 'awaiting_confirmation';
  version = 3;
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  queryClient.clear();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('useOmOperation', () => {
  it.each([
    ['confirmed', 'running'],
    ['cancelled', 'cancelled'],
    ['sent back to checking', 'checking'],
  ])(
    'with pollAwaiting, sees an operation awaiting approval %s elsewhere',
    async (_how, next) => {
      const { result } = renderHook(
        () => useOmOperation('op-1', { pollAwaiting: true }),
        { wrapper }
      );
      await settle(0);
      expect(result.current.data?.operation.status).toBe(
        'awaiting_confirmation'
      );

      status = next;
      version = 4;
      await settle(10_000);
      expect(result.current.data?.operation).toMatchObject({
        status: next,
        version: 4,
      });
    }
  );

  it('without pollAwaiting, leaves an operation awaiting approval to the confirm', async () => {
    const { result } = renderHook(() => useOmOperation('op-1'), { wrapper });
    await settle(0);

    status = 'running';
    await settle(60_000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(result.current.data?.operation.status).toBe('awaiting_confirmation');
  });

  it('stops polling once a polled wait ends in a settled state', async () => {
    renderHook(() => useOmOperation('op-1', { pollAwaiting: true }), {
      wrapper,
    });
    await settle(0);
    status = 'cancelled';
    await settle(10_000);
    const reads = fetchMock.mock.calls.length;

    await settle(60_000);
    expect(fetchMock).toHaveBeenCalledTimes(reads);
  });
});

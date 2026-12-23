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
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  ADMIN_SETTINGS_KEY,
  SETTINGS_KEY,
  useOmAdminSettings,
  useOmSettings,
  useUpdateBackupStorage,
} from '../src/settingsHooks';
import { PBM_KEY } from '../src/pbmHooks';

const fetchMock = vi.fn(
  async (_input: RequestInfo | URL, _init?: RequestInit) =>
    new Response(JSON.stringify({ settings: [] }), { status: 200 })
);

let queryClient: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
);

beforeEach(() => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const urls = () => fetchMock.mock.calls.map((call) => String(call[0]));

describe('settings reads', () => {
  it('keys each read by its scope alone and puts only the scope in the URL', async () => {
    const { result } = renderHook(() => useOmSettings({ project_id: 'p-1' }), {
      wrapper,
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(urls()).toEqual(['/v1/om/settings?project_id=p-1']);
    expect(queryClient.getQueryCache().getAll()[0].queryKey).toEqual([
      SETTINGS_KEY,
      { project_id: 'p-1' },
    ]);
  });

  it('reads the global scope with no query string', async () => {
    const { result } = renderHook(() => useOmSettings({}), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(urls()).toEqual(['/v1/om/settings']);
  });

  it('never requests the admin settings while disabled', async () => {
    renderHook(
      () => useOmAdminSettings({ cluster_id: 'c-1' }, { enabled: false }),
      { wrapper }
    );
    await act(async () => {});
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('requests the admin settings for an admin', async () => {
    const { result } = renderHook(
      () => useOmAdminSettings({ cluster_id: 'c-1' }, { enabled: true }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(urls()).toEqual(['/v1/om/adminSettings?cluster_id=c-1']);
    expect(queryClient.getQueryCache().getAll()[0].queryKey[0]).toBe(
      ADMIN_SETTINGS_KEY
    );
  });
});

describe('useUpdateBackupStorage', () => {
  it('returns the configure a cluster change became and re-reads the backup summaries', async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ settings: [], operation_id: 'op-cfg' }), {
        status: 200,
      })
    );
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
    const { result } = renderHook(() => useUpdateBackupStorage(), { wrapper });
    const write = await act(() =>
      result.current.mutateAsync({ cluster_id: 'c-1', inherit_storage: true })
    );

    expect(write).toEqual({ settings: [], operationId: 'op-cfg' });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: PBM_KEY });
  });

  it('returns no configure for a write that opened none', async () => {
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
    const { result } = renderHook(() => useUpdateBackupStorage(), { wrapper });
    const write = await act(() =>
      result.current.mutateAsync({ inherit_storage: true })
    );

    expect(write).toEqual({ settings: [], operationId: null });
    expect(invalidate).not.toHaveBeenCalledWith({ queryKey: PBM_KEY });
  });

  it('drops the request, keys included, from the cache once reset', async () => {
    const { result } = renderHook(() => useUpdateBackupStorage(), { wrapper });
    await act(() =>
      result.current.mutateAsync({
        cluster_id: 'c-1',
        credentials: { access_key_id: 'id-x', secret_access_key: 'secret-x' },
      })
    );
    act(() => result.current.reset());

    await waitFor(() =>
      expect(queryClient.getMutationCache().getAll()).toEqual([])
    );
  });
});

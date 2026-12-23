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
import { useOmAlertRules, useOmFiringAlerts } from './alertHooks';

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider
    client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
  >
    {children}
  </QueryClientProvider>
);

const stubFetch = (body: unknown) =>
  vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify(body), { status: 200 }));

describe('alertHooks', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('asks Alertmanager for active alerts that are not silenced or inhibited', async () => {
    const fetchStub = stubFetch([]);

    const { result } = renderHook(() => useOmFiringAlerts(), { wrapper });

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(fetchStub).toHaveBeenCalledWith(
      '/graph/api/alertmanager/grafana/api/v2/alerts?active=true&silenced=false&inhibited=false',
      {
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
      }
    );
  });

  it('fetches the rules only when enabled, and unwraps their groups', async () => {
    const fetchStub = stubFetch({ data: { groups: [{ rules: [] }] } });

    const { result, rerender } = renderHook(
      ({ enabled }) => useOmAlertRules(enabled),
      { wrapper, initialProps: { enabled: false } }
    );
    expect(fetchStub).not.toHaveBeenCalled();

    rerender({ enabled: true });

    await waitFor(() => expect(result.current.data).toEqual([{ rules: [] }]));
    expect(fetchStub).toHaveBeenCalledWith(
      '/graph/api/prometheus/grafana/api/v1/rules',
      {
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
      }
    );
  });
});

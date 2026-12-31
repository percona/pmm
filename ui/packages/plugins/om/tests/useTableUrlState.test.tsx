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

import { act, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { useTableUrlState } from '../src/useTableUrlState';

const SORT_BY_NAME = [{ id: 'name', desc: true }];

const renderWithRouter = () => {
  const latest: { result?: ReturnType<typeof useTableUrlState> } = {};
  const Probe = () => {
    latest.result = useTableUrlState({ paramPrefix: 'clusters' });
    return null;
  };
  const router = createMemoryRouter([{ path: '/', element: <Probe /> }]);
  render(<RouterProvider router={router} />);
  const tableProps = () => {
    if (!latest.result) {
      throw new Error('useTableUrlState has not rendered');
    }
    return latest.result;
  };
  return { router, tableProps };
};

describe('useTableUrlState with React Router', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it.each(['/', '/#details'])(
    'keeps search text waiting on its debounce through a navigation to %s',
    async (to) => {
      const { router, tableProps } = renderWithRouter();
      vi.useFakeTimers();

      await act(async () => {
        tableProps().onGlobalFilterChange('abc');
      });
      await act(async () => {
        await router.navigate(to, { state: { from: 'test' } });
      });
      expect(tableProps().state.globalFilter).toBe('abc');

      await act(async () => {
        vi.advanceTimersByTime(300);
      });
      expect(router.state.location.search).toBe('?clusters.q=abc');
    }
  );

  it('writes a sort again after the router skipped it and stayed on the same URL', async () => {
    const { router, tableProps } = renderWithRouter();

    await act(async () => {
      tableProps().onSortingChange(SORT_BY_NAME);
      tableProps().onSortingChange([]);
    });
    expect(router.state.location.search).toBe('');

    await act(async () => {
      tableProps().onSortingChange(SORT_BY_NAME);
    });
    expect(
      new URLSearchParams(router.state.location.search).get('clusters.sort')
    ).toBe('name:desc');
    expect(tableProps().state.sorting).toEqual(SORT_BY_NAME);
  });
});

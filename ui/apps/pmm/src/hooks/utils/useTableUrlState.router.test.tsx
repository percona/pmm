import { act, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import {
  useTableUrlState,
  type UseTableUrlStateResult,
} from './useTableUrlState';

const SORT_BY_QUERY = [{ id: 'queryText', desc: true }];

const renderWithRouter = () => {
  const latest: { result?: UseTableUrlStateResult } = {};
  const Probe = () => {
    latest.result = useTableUrlState({ paramPrefix: 'overview' });
    return null;
  };
  const router = createMemoryRouter([{ path: '/', element: <Probe /> }]);
  render(<RouterProvider router={router} />);
  const tableProps = () => {
    if (!latest.result) {
      throw new Error('useTableUrlState has not rendered');
    }
    return latest.result.tableProps;
  };
  return { router, tableProps };
};

describe('useTableUrlState with React Router', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    ['the same URL', '/?overview.sort=queryText%3Adesc'],
    ['a hash', '/?overview.sort=queryText%3Adesc#details'],
  ])(
    'keeps search text waiting on its debounce through a navigation to %s',
    async (_, to) => {
      const { router, tableProps } = renderWithRouter();
      await act(async () => {
        tableProps().onSortingChange(SORT_BY_QUERY);
      });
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
      const search = new URLSearchParams(router.state.location.search);
      expect(search.get('overview.q')).toBe('abc');
      expect(search.get('overview.sort')).toBe('queryText:desc');
      expect(tableProps().state.sorting).toEqual(SORT_BY_QUERY);
    }
  );

  it('writes a sort again after the router skipped it and stayed on the same URL', async () => {
    const { router, tableProps } = renderWithRouter();

    await act(async () => {
      tableProps().onSortingChange(SORT_BY_QUERY);
      tableProps().onSortingChange([]);
    });
    expect(router.state.location.search).toBe('');

    await act(async () => {
      tableProps().onSortingChange(SORT_BY_QUERY);
    });
    expect(router.state.location.search).toContain('overview.sort=');
    expect(tableProps().state.sorting).toEqual(SORT_BY_QUERY);
  });

  it('follows a navigation to a URL it wrote but the router skipped', async () => {
    const { router, tableProps } = renderWithRouter();

    await act(async () => {
      tableProps().onSortingChange(SORT_BY_QUERY);
      tableProps().onSortingChange([]);
    });
    await act(async () => {
      await router.navigate('/?overview.sort=queryText%3Adesc');
    });

    expect(tableProps().state.sorting).toEqual(SORT_BY_QUERY);
  });
});

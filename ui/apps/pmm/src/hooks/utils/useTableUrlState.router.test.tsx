import { act, render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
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

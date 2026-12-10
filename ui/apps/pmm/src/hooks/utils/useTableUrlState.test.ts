import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useLocation, useSearchParams, type Location } from 'react-router-dom';
import { useTableUrlState } from './useTableUrlState';

const { usePerconaTableUrlState } = vi.hoisted(() => ({
  usePerconaTableUrlState: vi.fn(),
}));

// react-router-dom v7 is ESM-only (frozen namespace) — can't vi.spyOn its exports,
// so mock the module instead.
vi.mock('react-router-dom', async (importOriginal) => {
  const actual = await importOriginal<typeof import('react-router-dom')>();
  return { ...actual, useLocation: vi.fn(), useSearchParams: vi.fn() };
});

vi.mock('@percona/peak-ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@percona/peak-ui')>();
  return {
    ...actual,
    usePerconaTableUrlState,
  };
});

const setup = (params: string) => {
  const setSearchParams = vi.fn();

  vi.mocked(useLocation).mockReturnValue({ search: `?${params}` } as Location);
  vi.mocked(useSearchParams).mockReturnValue([
    new URLSearchParams(),
    setSearchParams,
  ]);
  vi.mocked(usePerconaTableUrlState).mockReturnValue({
    tableState: {
      state: {
        columnFilters: [],
        globalFilter: '',
        sorting: [],
        pagination: { pageIndex: 0, pageSize: 10 },
      },
      onColumnFiltersChange: vi.fn(),
      onGlobalFilterChange: vi.fn(),
      onSortingChange: vi.fn(),
      onPaginationChange: vi.fn(),
    },
    tableProps: {
      state: {
        columnFilters: [],
        globalFilter: '',
        sorting: [],
        pagination: { pageIndex: 0, pageSize: 10 },
        showColumnFilters: false,
        showGlobalFilter: false,
      },
      onColumnFiltersChange: vi.fn(),
      onGlobalFilterChange: vi.fn(),
      onSortingChange: vi.fn(),
      onPaginationChange: vi.fn(),
      onShowColumnFiltersChange: vi.fn(),
      onShowGlobalFilterChange: vi.fn(),
    },
  });

  return { setSearchParams };
};

const passedSearchParams = () =>
  vi.mocked(usePerconaTableUrlState).mock.lastCall?.[0].searchParams.toString();

describe('useTableUrlState', () => {
  it('passes react-router search params to percona useTableUrlState', () => {
    const { setSearchParams } = setup(
      'serviceIds=123&overview.sort=queryText:desc'
    );

    renderHook(() =>
      useTableUrlState({
        paramPrefix: 'overview',
      })
    );

    expect(usePerconaTableUrlState).toHaveBeenCalledWith({
      searchParams: expect.any(URLSearchParams),
      setSearchParams,
      paramPrefix: 'overview',
    });
    expect(passedSearchParams()).toBe(
      'serviceIds=123&overview.sort=queryText%3Adesc'
    );
  });

  it('forwards optional hook configuration', () => {
    const { setSearchParams } = setup('');

    renderHook(() =>
      useTableUrlState({
        paramPrefix: 'sessions',
        debounceMs: 500,
        replace: false,
        sync: { pagination: false },
      })
    );

    expect(usePerconaTableUrlState).toHaveBeenCalledWith({
      searchParams: expect.any(URLSearchParams),
      setSearchParams,
      paramPrefix: 'sessions',
      debounceMs: 500,
      replace: false,
      sync: { pagination: false },
    });
  });
});

import { ReactNode } from 'react';
import { renderHook, waitFor } from '@testing-library/react';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { useInstantQuery, useRangeQueries, useRangeQuery } from './useMetrics';

const { getMetricsDatasourceUid, queryInstant, queryRange } = vi.hoisted(
  () => ({
    getMetricsDatasourceUid: vi.fn(),
    queryInstant: vi.fn(),
    queryRange: vi.fn(),
  })
);

vi.mock('api/metrics', () => ({
  getMetricsDatasourceUid,
  queryInstant,
  queryRange,
}));

const to = new Date('2026-01-01T12:00:00Z');
const w = { from: new Date(to.getTime() - 3600000), to };

const wrapper = ({ children }: { children: ReactNode }) =>
  wrapWithQueryProvider(children);

const renderAll = () =>
  renderHook(
    () => ({
      instant: useInstantQuery('up', to),
      range: useRangeQuery('up', w),
      ranges: useRangeQueries(['up'], w),
    }),
    { wrapper }
  );

describe('metrics queries', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('are loading while the datasource UID is', () => {
    getMetricsDatasourceUid.mockReturnValue(new Promise(() => {}));

    const { result } = renderAll();

    expect(result.current.instant).toEqual({
      data: undefined,
      isLoading: true,
      error: null,
    });
    expect(result.current.range.isLoading).toBe(true);
    expect(result.current.ranges[0].isLoading).toBe(true);
    expect(queryInstant).not.toHaveBeenCalled();
  });

  it('fail with the error of the datasource UID lookup', async () => {
    getMetricsDatasourceUid.mockRejectedValue(
      new Error("Datasource 'Metrics' not found")
    );

    const { result } = renderAll();

    await waitFor(() => expect(result.current.instant.isLoading).toBe(false));
    expect(result.current.instant.error?.message).toBe(
      "Datasource 'Metrics' not found"
    );
    expect(result.current.range.error?.message).toBe(
      "Datasource 'Metrics' not found"
    );
    expect(result.current.ranges[0].error?.message).toBe(
      "Datasource 'Metrics' not found"
    );
    expect(queryInstant).not.toHaveBeenCalled();
  });

  it('run once the datasource UID is known', async () => {
    getMetricsDatasourceUid.mockResolvedValue('uid-1');
    queryInstant.mockResolvedValue([{ labels: {}, value: 1 }]);
    queryRange.mockResolvedValue([]);

    const { result } = renderAll();

    await waitFor(() =>
      expect(result.current.instant.data).toEqual([{ labels: {}, value: 1 }])
    );
    expect(queryInstant).toHaveBeenCalledWith('uid-1', 'up', to);
    expect(result.current.instant.error).toBeNull();
  });

  it('do not run a disabled instant query', async () => {
    getMetricsDatasourceUid.mockResolvedValue('uid-1');

    const { result } = renderHook(() => useInstantQuery('', to, false), {
      wrapper,
    });

    await waitFor(() => expect(getMetricsDatasourceUid).toHaveBeenCalled());
    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(queryInstant).not.toHaveBeenCalled();
  });
});

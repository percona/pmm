import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';
import { getQueryDetail } from './qan';

const w = { from: new Date(0), to: new Date(60000) };

const mockApi = (
  plan: () => Promise<unknown>,
  example: () => Promise<unknown>
) => {
  vi.spyOn(api, 'post').mockImplementation((url: string) => {
    if (url === '/qan:getMetrics') {
      return Promise.resolve({
        data: {
          fingerprint: 'SELECT 1',
          metrics: {
            queryTime: { avg: 0.5, cnt: 7 },
            rowsExamined: { avg: 100 },
            rowsSent: { avg: 3 },
          },
        },
      });
    }
    return example() as never;
  });
  vi.spyOn(api, 'get').mockImplementation(() => plan() as never);
};

describe('getQueryDetail', () => {
  afterEach(() => vi.restoreAllMocks());

  it('maps the example, plan and rows', async () => {
    mockApi(
      () => Promise.resolve({ data: { queryPlan: 'Seq Scan' } }),
      () =>
        Promise.resolve({
          data: {
            queryExamples: [{ example: 'SELECT 1 /*x*/', serviceId: 's1' }],
          },
        })
    );

    const detail = await getQueryDetail('svc', 'q1', w);

    expect(detail).toEqual({
      fingerprint: 'SELECT 1',
      avgLatency: 0.5,
      count: 7,
      load: 0,
      example: 'SELECT 1 /*x*/',
      rowsExamined: 100,
      rowsSent: 3,
      plan: 'Seq Scan',
    });
    expect(api.get).toHaveBeenCalledWith(
      '/qan/query/q1/plan',
      expect.objectContaining({ params: { serviceId: 's1' } })
    );
  });

  it('leaves the plan undefined when the plan call fails', async () => {
    mockApi(
      () => Promise.reject(new Error('nope')),
      () =>
        Promise.resolve({
          data: { queryExamples: [{ example: 'E', serviceId: 's1' }] },
        })
    );

    const detail = await getQueryDetail('svc', 'q1', w);

    expect(detail.plan).toBeUndefined();
    expect(detail.example).toBe('E');
  });

  it('keeps the metrics when the example call fails', async () => {
    mockApi(
      () => Promise.resolve({ data: { queryPlan: 'x' } }),
      () => Promise.reject(new Error('nope'))
    );

    const detail = await getQueryDetail('svc', 'q1', w);

    expect(detail.example).toBeUndefined();
    expect(detail.plan).toBeUndefined();
    expect(detail.count).toBe(7);
    expect(api.get).not.toHaveBeenCalled();
  });
});

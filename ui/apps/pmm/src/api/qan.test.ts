import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';
import { getQueryDetail, getTopQueries } from './qan';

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

describe('getTopQueries', () => {
  afterEach(() => vi.restoreAllMocks());

  it('asks QAN for the limit and drops the total row', async () => {
    // QAN answers with the total row followed by up to `limit` rows.
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        rows: [
          { dimension: '', load: 3 },
          { dimension: 'q1', fingerprint: 'SELECT 1', load: 2, numQueries: 5 },
          { dimension: 'q2', fingerprint: 'SELECT 2', load: 1, numQueries: 4 },
        ],
      },
    });

    const rows = await getTopQueries('svc', 'load', 2, w);

    expect(post).toHaveBeenCalledWith(
      '/qan/metrics:getReport',
      expect.objectContaining({ limit: 2, orderBy: '-load' }),
      expect.anything()
    );
    expect(rows.map((r) => r.queryid)).toEqual(['q1', 'q2']);
  });
});

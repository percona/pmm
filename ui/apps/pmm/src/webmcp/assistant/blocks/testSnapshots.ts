import type { BlockSnapshot } from './blocks.types';

// One block of each type, with data, for the tests.
export const NOW = new Date('2026-12-30T14:20:00Z');
const END = Date.parse('2026-12-30T14:05:00Z') / 1000;
const base = {
  title: 'The title',
  from: '2026-12-30T08:05:00.000Z',
  to: '2026-12-30T14:05:00.000Z',
  fetchedAt: '2026-12-30T14:05:01.000Z',
};
export const LONG_QUERY = '<img src=x onerror=alert(1)> SELECT * FROM t';

export const timeseries: BlockSnapshot<'timeseries'> = {
  ...base,
  type: 'timeseries',
  queries: [{ expr: 'rate(x[5m])' }],
  unit: 'ops',
  data: {
    series: [
      {
        name: '<b>db1</b>',
        points: [
          [END - 60, 1],
          [END, 2],
        ],
      },
      {
        name: 'db2',
        points: [
          [END - 60, 3],
          [END, 4],
        ],
      },
    ],
    leftOut: 16,
    step: 60,
    threshold: { value: 3, label: 'Limit' },
  },
};
export const stat: BlockSnapshot<'stat'> = {
  ...base,
  type: 'stat',
  query: 'up',
  unit: 'percent',
  data: {
    value: 51.5,
    points: [
      [END - 60, 50],
      [END, 51.5],
    ],
    step: 60,
  },
};
export const bars: BlockSnapshot<'bars'> = {
  ...base,
  type: 'bars',
  query: 'topk(5, x)',
  labelName: 'command',
  limit: 10,
  data: {
    bars: [
      { label: 'select', value: 145 },
      { label: 'commit', value: 0 },
    ],
    leftOut: 5,
  },
};
export const topQueries: BlockSnapshot<'top_queries'> = {
  ...base,
  type: 'top_queries',
  serviceName: 'db1',
  orderBy: 'latency',
  limit: 10,
  data: {
    queries: [
      {
        queryid: 'Q1',
        fingerprint: LONG_QUERY,
        load: 0.5,
        count: 1200,
        latency: 2.274,
      },
      { queryid: 'Q2', fingerprint: '', load: 2, count: 5, latency: 0.01 },
    ],
    total: 131,
  },
};
export const query: BlockSnapshot<'query'> = {
  ...base,
  type: 'query',
  serviceName: 'db1',
  queryid: 'Q1',
  data: {
    fingerprint: LONG_QUERY,
    load: 0.5,
    count: 1200,
    latency: 2.274,
    rowsSent: 3,
  },
};

export const problems: BlockSnapshot<'problems'> = {
  ...base,
  type: 'problems',
  serviceName: undefined,
  from: base.to,
  fetchedAt: base.to,
  limit: 1,
  data: {
    problems: [
      { severity: 'error', source: 'alert', what: 'Down', serviceName: 'db1' },
    ],
    total: 4,
    skipped: [{ source: 'query', reason: 'it failed' }],
  },
};
